// What counts as read (docs/READ_RECEIPT_DESIGN.md §4): a message is read
// when the page is in front, on a computer the window has the focus (or the
// mouse is over the conversation), and at least half of its bubble is on
// screen; a bubble taller than the screen is read once it covers half of it.
// The page reports the number of the last such message, at most once a
// second (a fan group's every 10 seconds), and the server keeps it as "read
// up to this one": earlier ones are read too, later ones are not.
//
// The bubbles carry their number in data-seq. Without IntersectionObserver
// (old browsers, tests) everything in the list counts as on screen.
import { onBeforeUnmount, onMounted, watch, type Ref } from 'vue'

export interface SeenOpts {
  every?: number // the least time between two reports, in milliseconds
}

// a message still on its way carries a stand-in number near
// Number.MAX_SAFE_INTEGER (it sorts last): it is nobody's to read
const real = (n: number) => n > 0 && n < 2 ** 50

// in front, and on a computer the window in front or the mouse over it.
// In the messages window over a page (imPop.ts) this page is a frame: the
// window counts, the frame need not have been clicked into.
export const focused = () => { try { return (window.top ?? window).document.hasFocus() } catch { return document.hasFocus() } }

// leaveUnread: the open conversation was just marked unread and is left.
// What its page saw and has not told yet is not told, now nor as it closes,
// or reading it would take the mark away at once (docs/READ_RECEIPT_DESIGN.md §6.3).
// Pages opened after it (the same conversation opened again) report as usual.
let quietFrom = 0
export function leaveUnread() { quietFrom = Date.now() }
const quiet = (born: number) => born <= quietFrom && Date.now() < quietFrom + 1500

export function useSeen(box: Ref<HTMLElement | null>, report: (to: number) => void, opts: SeenOpts = {}) {
  const every = opts.every ?? 1000
  const shown = new Map<Element, number>() // the bubbles on screen enough, with their numbers
  let reported = 0, last = 0, timer = 0, hover = false, born = Date.now()
  let io: IntersectionObserver | null = null, mo: MutationObserver | null = null, cur: HTMLElement | null = null

  const attentive = () => document.visibilityState === 'visible' && (hover || focused())

  function best(): number {
    if (!io) {
      let n = 0
      cur?.querySelectorAll<HTMLElement>('[data-seq]').forEach(e => { const v = Number(e.dataset.seq) || 0; if (real(v)) n = Math.max(n, v) })
      return n
    }
    let n = 0
    for (const [e, s] of shown) { if (!e.isConnected) shown.delete(e); else if (s > n) n = s }
    return n
  }
  function flush() {
    timer = 0
    if (!attentive() || quiet(born)) return
    const n = best()
    if (n <= reported) return
    reported = n; last = Date.now()
    report(n)
  }
  // poke: something may have come on screen; reported at most once in `every`
  function poke() {
    if (timer) return
    timer = window.setTimeout(flush, Math.max(0, last + every - Date.now()))
  }

  function watchAll() {
    if (cur && io) cur.querySelectorAll('[data-seq]').forEach(e => io!.observe(e))
  }
  function start() {
    stop()
    const el = cur = box.value
    if (!el) return
    el.addEventListener('pointerenter', enter)
    el.addEventListener('pointerleave', leave)
    el.addEventListener('pointerdown', enter)
    if (typeof IntersectionObserver === 'undefined') { mo = new MutationObserver(poke); mo.observe(el, { childList: true, subtree: true }); poke(); return }
    io = new IntersectionObserver(entries => {
      for (const x of entries) {
        const seq = Number((x.target as HTMLElement).dataset.seq) || 0
        const root = x.rootBounds?.height ?? 0
        const enough = x.isIntersecting && (x.intersectionRatio >= 0.5 || (root > 0 && x.intersectionRect.height >= root / 2))
        if (enough && real(seq)) shown.set(x.target, seq); else shown.delete(x.target)
      }
      poke()
    }, { root: el, threshold: [0, 0.1, 0.2, 0.3, 0.4, 0.5, 0.6, 0.8, 1] })
    // bubbles that come later: watched as they come
    mo = new MutationObserver(watchAll)
    mo.observe(el, { childList: true, subtree: true })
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
  // the window that gets the focus: this one, or the page this frame is in
  let top: Window = window
  try { if (window.top && window.top !== window && window.top.document) top = window.top } catch { /* another site's frame */ }

  onMounted(() => {
    start()
    document.addEventListener('visibilitychange', back)
    window.addEventListener('focus', back)
    if (top !== window) top.addEventListener('focus', back)
  })
  watch(box, () => start())
  onBeforeUnmount(() => {
    // what was seen and waits for its turn goes now: the page is closing
    if (timer) { clearTimeout(timer); flush() }
    stop(); clearTimeout(timer)
    document.removeEventListener('visibilitychange', back)
    window.removeEventListener('focus', back)
    if (top !== window) top.removeEventListener('focus', back)
  })
  return {
    // reset: another conversation, nothing reported in it yet
    reset() { reported = 0; born = Date.now(); clearTimeout(timer); timer = 0; start() },
    // check: look again now (a message came, the list was read)
    check: poke,
  }
}
