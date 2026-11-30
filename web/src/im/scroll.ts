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
