import { onBeforeUnmount, onMounted, ref } from 'vue'

const moveTolerance = 7
const scrollEdge = 48

interface Press {
  list: HTMLElement
  scrollContainer: Element | null
  slot: HTMLElement
  row: HTMLElement
  key: number
  pointerId: number
  startX: number
  startY: number
  x: number
  y: number
  grabY: number
  moved: boolean
}

interface DropHint { key: number; after: boolean }

// Where a list is grabbed: the rows that move (slot, with data-line-key), the part lifted (row), a handle when
// only that part starts a drag, and how long a press holds first (none on a handle, which is only for this).
export interface ReorderParts { slot: string; row: string; handle?: string; holdMs: number }
const orderLines: ReorderParts = { slot: '.order-line[data-line-key]', row: '.line-row', holdMs: 320 }

/**
 * What scrolls the list up and down while a line is dragged to its edge: the list itself when it scrolls, else the
 * nearest thing around it that does (a dialog, a sheet), else the page. A list in a dialog that scrolls took the
 * page, so the page behind the dialog moved and the lines out of sight could not be reached (review 21f1e0c F14-9).
 */
export function scrollerOf(list: HTMLElement): Element | null {
  if (getComputedStyle(list).overflowY !== 'visible') return list
  for (let el = list.parentElement; el && el !== document.body && el !== document.documentElement; el = el.parentElement) {
    const o = getComputedStyle(el).overflowY
    if (o === 'auto' || o === 'scroll' || o === 'overlay') return el
  }
  return document.scrollingElement
}

export function useLineReorder(move: (key: number, target: number, after: boolean) => void, parts: ReorderParts = orderLines) {
  const lineSelector = parts.slot
  const liftedKey = ref(0)
  const dropHint = ref<DropHint | null>(null)
  let press: Press | null = null
  let holdTimer = 0
  let frame = 0

  function cancel() {
    window.clearTimeout(holdTimer)
    window.cancelAnimationFrame(frame)
    const old = press
    press = null
    liftedKey.value = 0
    dropHint.value = null
    if (!old) return
    old.row.style.removeProperty('--line-drag-y')
    if (old.list.hasPointerCapture(old.pointerId)) old.list.releasePointerCapture(old.pointerId)
  }

  function findDrop(p: Press): DropHint | null {
    if (!p.moved) return null
    const listBounds = p.list.getBoundingClientRect()
    if (p.x < listBounds.left || p.x > listBounds.right || p.y < listBounds.top || p.y > listBounds.bottom) return null

    // Only editable rows are drop targets. The lifted row's slot stays in the layout.
    const slots = Array.from(p.list.querySelectorAll<HTMLElement>(lineSelector))
    const from = slots.indexOf(p.slot)
    if (from < 0) return null
    const before = slots.findIndex(slot => {
      const bounds = slot.getBoundingClientRect()
      return p.y < bounds.top + bounds.height / 2
    })
    const boundary = before < 0 ? slots.length : before
    if (boundary === from || boundary === from + 1) return null
    const after = boundary > from
    return { key: Number(slots[after ? boundary - 1 : boundary].dataset.lineKey), after }
  }

  function trackLift() {
    const p = press
    if (!p || !p.list.contains(p.slot)) { cancel(); return }
    const bounds = p.list.getBoundingClientRect()
    if (p.moved && p.x >= bounds.left && p.x <= bounds.right) {
      // what of the list shows: inside the window, and inside the dialog or sheet that scrolls it
      const view = p.scrollContainer && p.scrollContainer !== p.list && p.scrollContainer !== document.scrollingElement
        ? p.scrollContainer.getBoundingClientRect() : null
      const top = Math.max(0, bounds.top, view?.top ?? 0)
      const bottom = Math.min(window.innerHeight, bounds.bottom, view?.bottom ?? Infinity)
      const dy = p.y < top + scrollEdge ? -12 : p.y > bottom - scrollEdge ? 12 : 0
      if (dy) p.scrollContainer?.scrollBy(0, dy)
    }

    const next = findDrop(p)
    if (next?.key !== dropHint.value?.key || next?.after !== dropHint.value?.after) dropHint.value = next
    p.row.style.setProperty('--line-drag-y', `${p.y - p.grabY - p.slot.getBoundingClientRect().top}px`)
    frame = window.requestAnimationFrame(trackLift)
  }

  function begin(event: PointerEvent) {
    if (press || !event.isPrimary || event.button !== 0 || !(event.target instanceof Element)) return
    if (event.target.closest('button, a, input, select, textarea, [contenteditable]')) return
    if (parts.handle && !event.target.closest(parts.handle)) return
    const list = event.currentTarget as HTMLElement
    const row = event.target.closest<HTMLElement>(parts.row)
    const slot = row?.closest<HTMLElement>(lineSelector)
    if (!row || !slot) return
    const p: Press = {
      list, scrollContainer: scrollerOf(list),
      row, slot, key: Number(slot.dataset.lineKey), pointerId: event.pointerId,
      startX: event.clientX, startY: event.clientY, x: event.clientX, y: event.clientY, grabY: 0, moved: false,
    }
    press = p
    const lift = () => {
      if (!list.contains(slot)) { cancel(); return }
      try { list.setPointerCapture(p.pointerId) } catch { cancel(); return }
      p.grabY = p.y - row.getBoundingClientRect().top
      liftedKey.value = p.key
      trackLift()
    }
    if (parts.holdMs > 0) holdTimer = window.setTimeout(lift, parts.holdMs)
    else { event.preventDefault(); lift() }
  }

  function follow(event: PointerEvent) {
    if (!press || press.pointerId !== event.pointerId) return
    if (Math.hypot(event.clientX - press.startX, event.clientY - press.startY) > moveTolerance) {
      if (!liftedKey.value) { cancel(); return }
      press.moved = true
    }
    press.x = event.clientX
    press.y = event.clientY
  }

  function finish(event: PointerEvent) {
    const p = press
    if (!p || p.pointerId !== event.pointerId) return
    p.x = event.clientX
    p.y = event.clientY
    const target = liftedKey.value ? findDrop(p) : null
    cancel()
    if (target) move(p.key, target.key, target.after)
  }

  function cancelPointer(event: PointerEvent) {
    if (press?.pointerId !== event.pointerId) return
    // Touch initially captures on the pressed child, then transfers to the list.
    if (event.type !== 'lostpointercapture' || event.target === press.list) cancel()
  }

  function leave(event: PointerEvent) {
    if (!liftedKey.value) cancelPointer(event)
  }

  function preventPan(event: TouchEvent) {
    // A swipe before the hold still scrolls the page normally.
    if (liftedKey.value && event.cancelable) event.preventDefault()
  }

  function preventMenu(event: MouseEvent) {
    if (press) event.preventDefault()
  }

  function escape(event: KeyboardEvent) {
    if (event.key === 'Escape' && press) { event.preventDefault(); cancel() }
  }

  onMounted(() => {
    window.addEventListener('blur', cancel)
    window.addEventListener('keydown', escape)
  })
  onBeforeUnmount(() => {
    cancel()
    window.removeEventListener('blur', cancel)
    window.removeEventListener('keydown', escape)
  })

  return { liftedKey, dropHint, begin, follow, finish, cancelPointer, leave, preventPan, preventMenu }
}
