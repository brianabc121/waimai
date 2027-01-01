// How a conversation scrolls (docs/IM_UX_DESIGN.md §6.4): it opens at the
// first new message or at the bottom; a message that comes while one reads
// further up does not pull the page down but counts on the round "↓" button;
// reaching the top reads the earlier ones without a jump; the day of what is
// on screen floats at the top while scrolling.
import { nextTick, onBeforeUnmount, ref, watch, type Ref } from 'vue'

export interface ScrollOpts {
  // read the earlier messages; the page keeps its place while they come in
  older?: () => Promise<unknown> | unknown
  hasOlder?: () => boolean
}

// useGrown says when a line of a conversation got taller. A card has its
// height only once its code is down, and another one once what is on it was
// read: opened at the bottom, half of the last one stood below the screen
// (review 1184f67 F06…-4).
export function useGrown(box: Ref<HTMLElement | null>, grew: () => void) {
  if (typeof ResizeObserver === 'undefined') return
  const tall = new WeakMap<Element, number>()
  const sizes = new ResizeObserver(es => {
    let more = false
    for (const e of es) {
      const was = tall.get(e.target), now = e.contentRect.height
      tall.set(e.target, now)
      if (was !== undefined && now > was + 1) more = true // its first time is its coming in
    }
    if (more) grew()
  })
  const lines = new MutationObserver(ms => {
    for (const m of ms) {
      for (const n of m.removedNodes) if (n instanceof Element) sizes.unobserve(n)
      for (const n of m.addedNodes) if (n instanceof Element) sizes.observe(n)
    }
  })
  const end = () => { lines.disconnect(); sizes.disconnect() }
  watch(box, el => {
    end()
    if (!el) return
    for (const n of el.children) sizes.observe(n)
    lines.observe(el, { childList: true })
  }, { immediate: true })
  onBeforeUnmount(end)
}

export function useChatScroll(box: Ref<HTMLElement | null>, opts: ScrollOpts = {}) {
  const atBottom = ref(true)
  const unseen = ref(0)       // messages of the other side that came while scrolled up
  const floatDay = ref('')    // the day of the top of the screen, while scrolling
  let loadingOlder = false, hideFloat = 0, frame = 0

  const near = (el: HTMLElement) => el.scrollHeight - el.scrollTop - el.clientHeight < 80

  function measure() {
    const el = box.value
    if (!el) return
    atBottom.value = near(el)
    if (atBottom.value) unseen.value = 0
    // the label of the last day line above the top of the screen
    const top = el.getBoundingClientRect().top
    let label = ''
    for (const d of el.querySelectorAll<HTMLElement>('[data-day]')) {
      if (d.getBoundingClientRect().top - top > 4) break
      label = d.dataset.day ?? ''
    }
    floatDay.value = el.scrollTop > 40 ? label : ''
    clearTimeout(hideFloat)
    hideFloat = window.setTimeout(() => { floatDay.value = '' }, 2000)
    if (el.scrollTop < 160 && opts.older && (opts.hasOlder?.() ?? true) && !loadingOlder) void older()
  }
  function onScroll() {
    cancelAnimationFrame(frame)
    frame = requestAnimationFrame(measure)
  }

  // older reads earlier messages and keeps what was on screen where it was
  async function older() {
    const el = box.value
    if (!el || !opts.older || loadingOlder) return
    loadingOlder = true
    const from = el.scrollHeight, top = el.scrollTop
    try { await opts.older() } finally {
      await nextTick()
      if (box.value) box.value.scrollTop = box.value.scrollHeight - from + top
      loadingOlder = false
    }
  }

  function toBottom(smooth = false) {
    void nextTick(() => {
      const el = box.value
      if (!el) return
      if (smooth) el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' })
      else el.scrollTop = el.scrollHeight
      unseen.value = 0; atBottom.value = true
    })
  }
  // arrived: a message was added at the end. Mine, or the reader at the
  // bottom: show it; else count it on the button.
  function arrived(mine: boolean, count = 1) {
    if (mine || atBottom.value) toBottom()
    else unseen.value += count
  }
  // grew: something at the end got taller (a picture loaded)
  function grew() { if (atBottom.value) toBottom() }
  useGrown(box, grew)

  // openAt shows a conversation when it opens: at the element (the first new
  // message), else at the bottom
  function openAt(sel?: string) {
    void nextTick(() => {
      const el = box.value
      if (!el) return
      const at = sel ? el.querySelector<HTMLElement>(sel) : null
      if (at) {
        el.scrollTop = Math.max(0, at.offsetTop - el.offsetTop - 56)
        atBottom.value = near(el)
      } else toBottom()
    })
  }
  // reveal scrolls a message into the middle, and lets it flash (a message found)
  function reveal(sel: string, flash = false): boolean {
    const at = box.value?.querySelector<HTMLElement>(sel)
    if (!at) return false
    at.scrollIntoView({ block: 'center', behavior: 'smooth' })
    if (flash) { at.classList.add('ix-flash'); window.setTimeout(() => at.classList.remove('ix-flash'), 2600) }
    return true
  }

  watch(box, (el, was) => {
    was?.removeEventListener('scroll', onScroll)
    el?.addEventListener('scroll', onScroll, { passive: true })
  }, { immediate: true })
  onBeforeUnmount(() => { box.value?.removeEventListener('scroll', onScroll); clearTimeout(hideFloat); cancelAnimationFrame(frame) })

  return { atBottom, unseen, floatDay, toBottom, arrived, grew, openAt, reveal, older }
}
