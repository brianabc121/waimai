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
import { nextWait, turnedDown } from './reconnect'
import { born as pageBorn, quiet, told } from './seenCore'

export { leaveUnread } from './seenCore'

export interface SeenOpts {
  every?: number // the least time between two reports, in milliseconds
  // after the first report each waits `every`, for a request that goes
  // anyway to take it along (take): a group's (docs/IM_PERF_DESIGN.md LT10)
  lazy?: boolean
}

// a message still on its way carries a stand-in number near
// Number.MAX_SAFE_INTEGER (it sorts last): it is nobody's to read
const real = (n: number) => n > 0 && n < 2 ** 50

// in front, and on a computer the window in front or the mouse over it.
// In the messages window over a page (imPop.ts) this page is a frame: the
// window counts, the frame need not have been clicked into.
export const focused = () => { try { return (window.top ?? window).document.hasFocus() } catch { return document.hasFocus() } }

// report: tells the server "read up to this one". When it answers a promise
// that fails, the number is not taken as told and is reported again.
export function useSeen(box: Ref<HTMLElement | null>, report: (to: number) => unknown, opts: SeenOpts = {}) {
  const every = opts.every ?? 1000
  // the bubbles on screen enough. Their numbers are read as they are when
  // asked: a picture that joins an album on screen changes the bubble's
  // number and nothing else (the number kept from when it came on screen
  // was the first picture's, and the later ones were never read; review
  // 21f1e0c F10a-1)
  const shown = new Set<HTMLElement>()
  const sent = told()
  // noted: seen by somebody who looked, for a lazy page that is put away before its turn
  let noted = 0
  let last = 0, timer = 0, again = 0, waited = 0, hover = false, born = pageBorn(), closed = false
  let io: IntersectionObserver | null = null, mo: MutationObserver | null = null, cur: HTMLElement | null = null

  const attentive = () => document.visibilityState === 'visible' && (hover || focused())

  function best(): number {
    if (!io) {
      let n = 0
      cur?.querySelectorAll<HTMLElement>('[data-seq]').forEach(e => { const v = Number(e.dataset.seq) || 0; if (real(v)) n = Math.max(n, v) })
      return n
    }
    let n = 0
    for (const e of shown) {
      if (!e.isConnected) { shown.delete(e); continue }
      const v = Number(e.dataset.seq) || 0
      if (real(v) && v > n) n = v
    }
    return n
  }
  function flush() {
    timer = 0
    if (attentive()) tell(best())
  }
  function tell(n: number) {
    if (quiet(born)) return
    const back = sent.claim(n)
    if (!back) return
    last = Date.now()
    let p: unknown
    try { p = report(n) } catch (e) { p = Promise.reject(e) }
    if (p && typeof (p as Promise<unknown>).then === 'function') {
      (p as Promise<unknown>).then(() => { waited = 0 }, e => {
        // The server said no (left the group, no right to the chat): asked
        // again it says the same, so only a newer message is reported. It
        // was asked every 5 seconds for as long as the page stayed open
        // (review d70f746 F10a-7).
        waited = nextWait(waited, turnedDown((e as { status?: number } | null)?.status ?? 0))
        if (!waited) return
        // not told after all: again at the next look, and by itself in a while
        back()
        if (closed) return
        clearTimeout(again)
        again = window.setTimeout(poke, waited)
      })
    }
  }
  // poke: something may have come on screen; reported at most once in `every`
  function poke() {
    if (opts.lazy && attentive()) noted = Math.max(noted, best())
    if (timer) return
    timer = window.setTimeout(flush, opts.lazy && last ? every : Math.max(0, last + every - Date.now()))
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
    if (typeof IntersectionObserver === 'undefined') {
      mo = new MutationObserver(poke)
      mo.observe(el, { childList: true, subtree: true, attributes: true, attributeFilter: ['data-seq'] })
      poke()
      return
    }
    io = new IntersectionObserver(entries => {
      for (const x of entries) {
        const seq = Number((x.target as HTMLElement).dataset.seq) || 0
        const root = x.rootBounds?.height ?? 0
        const enough = x.isIntersecting && (x.intersectionRatio >= 0.5 || (root > 0 && x.intersectionRect.height >= root / 2))
        if (enough && real(seq)) shown.add(x.target as HTMLElement); else shown.delete(x.target as HTMLElement)
      }
      poke()
    }, { root: el, threshold: [0, 0.1, 0.2, 0.3, 0.4, 0.5, 0.6, 0.8, 1] })
    // bubbles that come later: watched as they come; one on screen that
    // takes another number (an album's next picture) is looked at again
    mo = new MutationObserver(ms => { watchAll(); if (ms.some(m => m.type === 'attributes')) poke() })
    mo.observe(el, { childList: true, subtree: true, attributes: true, attributeFilter: ['data-seq'] })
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
  const back = () => {
    if (opts.lazy && timer && document.visibilityState !== 'visible') { clearTimeout(timer); timer = 0; tell(noted) } else poke()
  }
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
    closed = true
    stop(); clearTimeout(timer); clearTimeout(again)
    document.removeEventListener('visibilitychange', back)
    window.removeEventListener('focus', back)
    if (top !== window) top.removeEventListener('focus', back)
  })
  return {
    // reset: another conversation, nothing reported in it yet
    reset() { sent.reset(); born = pageBorn(); last = noted = 0; clearTimeout(timer); clearTimeout(again); timer = 0; start() },
    // take: what was seen and is not told yet, for a request that goes now
    // and tells it; back() when that request failed
    take(): { to: number; back: () => void } | null {
      const n = attentive() && !quiet(born) ? best() : 0, undo = n ? sent.claim(n) : null
      if (!undo) return null
      clearTimeout(timer); timer = 0; last = Date.now()
      return { to: n, back: () => { undo(); poke() } }
    },
    // check: look again now (a message came, the list was read)
    check: poke,
  }
}
