// The "❤" button (docs/READ_RECEIPT_DESIGN.md §9): the other side reacted to
// one's own message and one has not seen it yet. Such bubbles carry
// data-react-new (the message's key); once half of one was on screen while
// the page had one's attention (as reading, seen.ts), it is seen: the page
// clears it here and tells the server, a few together. The button goes to
// the first one on the page, then, that one seen, the next. Not unread in
// red, nothing pushed (IM_UX §6.8).
import { onBeforeUnmount, onMounted, watch, type Ref } from 'vue'
import { focused } from './seen'

export function useReactsNew(box: Ref<HTMLElement | null>, seen: (keys: string[]) => void) {
  // the bubbles half on screen, with a new reaction or (that one seen) not
  // any more: one stays here while it stays on screen, so that the next
  // reaction to it is seen as it comes. Kept only while it carried a new
  // one, it was forgotten once seen, and nothing told the page it was
  // still in front of the person (review 21f1e0c F10a-8)
  const shown = new Set<Element>()
  let io: IntersectionObserver | null = null, mo: MutationObserver | null = null, cur: HTMLElement | null = null
  let timer = 0, hover = false
  const attentive = () => document.visibilityState === 'visible' && (hover || focused())

  function flush() {
    timer = 0
    if (!attentive()) return
    const keys: string[] = []
    for (const e of shown) {
      const k = (e as HTMLElement).dataset.reactNew
      if (!e.isConnected) shown.delete(e)
      else if (k) keys.push(k)
    }
    if (keys.length) seen(keys)
  }
  // a moment on screen, not a scroll past
  function poke() { if (!timer && shown.size) timer = window.setTimeout(flush, 700) }

  function watchAll() {
    if (!cur || !io) return
    cur.querySelectorAll('[data-react-new]').forEach(e => io!.observe(e))
  }
  function start() {
    stop()
    const el = cur = box.value
    if (!el || typeof IntersectionObserver === 'undefined') return
    el.addEventListener('pointerenter', enter)
    el.addEventListener('pointerleave', leave)
    el.addEventListener('pointerdown', enter)
    io = new IntersectionObserver(entries => {
      for (const x of entries) {
        const root = x.rootBounds?.height ?? 0
        const enough = x.isIntersecting && (x.intersectionRatio >= 0.5 || (root > 0 && x.intersectionRect.height >= root / 2))
        if (enough) shown.add(x.target); else shown.delete(x.target)
      }
      poke()
    }, { root: el, threshold: [0, 0.25, 0.5, 0.75, 1] })
    // a reaction that comes while the bubble is on screen: watched as it comes
    // (and counted a moment later when its bubble is one already on screen)
    mo = new MutationObserver(() => { watchAll(); poke() })
    mo.observe(el, { childList: true, subtree: true, attributes: true, attributeFilter: ['data-react-new'] })
    watchAll()
  }
  function stop() {
    io?.disconnect(); io = null
    mo?.disconnect(); mo = null
    shown.clear()
    cur?.removeEventListener('pointerenter', enter)
    cur?.removeEventListener('pointerleave', leave)
    cur?.removeEventListener('pointerdown', enter)
    cur = null; hover = false
  }
  function enter() { hover = true; poke() }
  function leave() { hover = false }
  const back = () => poke()

  // go: to the first bubble with a new reaction on the page, in the middle, lit a moment
  function go() {
    const el = box.value?.querySelector<HTMLElement>('[data-react-new]')
    if (!el) return
    el.scrollIntoView({ block: 'center', behavior: 'smooth' })
    el.classList.remove('ix-flash'); void el.offsetWidth; el.classList.add('ix-flash')
    window.setTimeout(() => el.classList.remove('ix-flash'), 2400)
    // (the tap gave the window the person's attention; the pointer is not
    // said to be over the list, which nothing would take back when it never
    // was: every later reaction was then seen with the person in another
    // application; review 21f1e0c F10a-18)
    poke()
  }

  onMounted(() => {
    start()
    document.addEventListener('visibilitychange', back)
    window.addEventListener('focus', back)
  })
  watch(box, () => start())
  onBeforeUnmount(() => {
    clearTimeout(timer); stop()
    document.removeEventListener('visibilitychange', back)
    window.removeEventListener('focus', back)
  })
  return { go, reset: start }
}

// later batches the keys seen into one call to the server a moment later.
export function later(send: (keys: string[]) => Promise<unknown>, wait = 800) {
  let keys = new Set<string>(), timer = 0
  return (more: string[]) => {
    more.forEach(k => keys.add(k))
    if (timer) return
    timer = window.setTimeout(() => {
      const all = [...keys]; keys = new Set(); timer = 0
      if (all.length) void send(all).catch(() => { /* seen here; another time there */ })
    }, wait)
  }
}
