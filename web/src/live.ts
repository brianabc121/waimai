import { onBeforeUnmount, onMounted, onScopeDispose, ref } from 'vue'
import { apiScope } from './api'
import { carriedBy, notCarried, pageName, streamOpen } from './here'

const inView = () => typeof document === 'undefined' || document.visibilityState === 'visible'

// what a refresh and a heartbeat carry: how much this page was told so far;
// the orders, or a customer's conversations, that changed, when nothing else
// did; whether hints arrive at all
function told(e: Event): { n: number; orders?: number[]; convs?: string[]; hears?: boolean } {
  try { return { n: 0, ...JSON.parse((e as MessageEvent).data) } } catch { return { n: 0 } }
}

// useEvery runs fn every `ms` milliseconds for as long as the component is
// there. In a tab nobody sees it does not run; back in view it runs at once
// when a turn was missed (docs/PERFORMANCE_DESIGN.md P15).
export function useEvery(ms: number, fn: () => unknown) {
  let missed = false
  const run = () => { if (inView()) { missed = false; void fn() } else missed = true }
  const back = () => { if (missed && inView()) run() }
  const timer = window.setInterval(run, ms)
  document.addEventListener('visibilitychange', back)
  onScopeDispose(() => { window.clearInterval(timer); document.removeEventListener('visibilitychange', back) })
}

// The server's heartbeat comes every 20 s (internal/httpapi/sse.go): without
// one for BEATS nobody counts on having missed nothing, and after SILENT the
// stream is opened again.
const BEATS = 45_000, SILENT = 65_000
// more orders at once than MOST, and the whole list is read
const MOST = 20
// A screen whose stream says that it missed nothing reads everything again
// this often all the same: for what only the clock changes, and for a change
// nobody told of.
export const WHOLE = 5 * 60_000

// The page's own streams that told of the chats and are well: online, with a
// fresh heartbeat that says hints arrive. While there is one, nothing asks
// for new messages by the clock (docs/IM_PERF_DESIGN.md LT7). In a tab the
// browser put to sleep nothing is fresh, and everything is asked again.
// `by`: that stream, for what it alone tells of (a rider's call).
const wells = new Map<object, () => string>()
export const chatsTold = (by = '') => [...wells.values()].some(well => by ? well() === by : !!well())
// 'live-behind' is dispatched when this page may have missed a hint: the
// heartbeat counted more than came, or the stream was away
const behind = () => window.dispatchEvent(new Event('live-behind'))

// what a 'live-refresh' was about: the orders or the customer's
// or the store's conversations it named ("deal:12"), and the stream it came by
export interface LiveHint { orders?: number[]; convs?: string[]; from: string }

// aboutSome says that a 'live-refresh' was only about some orders or
// conversations: nothing changed in the person's rights or the store
export const aboutSome = (e: Event) => { const d = (e as CustomEvent<LiveHint>).detail; return !!(d?.orders?.length || d?.convs?.length) }

// useLive keeps a screen in sync: an SSE stream delivers "refresh" hints and
// the screen re-reads its snapshot. Hints can be lost, so it also polls slowly,
// and quickly while the stream is down.
// A screen that rings (new orders, rush, failures) goes on in a tab nobody
// sees; one that never does passes quiet: it reads nothing there, and at once
// when the tab is back in view. `every`: how often it polls, half a minute
// unless something changes that no hint tells of. `orders`: a hint about some
// orders reads just those (docs/PERFORMANCE_DESIGN.md P14); what the person
// does on the page, the poll (then every minute) and a stream opened again
// still read everything, so that a hint lost or naming too few is made good.
// `told`: every change of what this screen shows is told of (each write behind
// it notifies the store, docs/RECOMPUTE_DESIGN.md §6.3). The slow poll then
// reads only when the heartbeat says that a hint was missed, and every five
// minutes. As a function: whether that holds of what it shows now. Leave it
// out when not sure: the screen polls as before. Such a screen also reads
// nothing when its tab is back in view and it was told of everything
// meanwhile (docs/MERCHANT_PERF_DESIGN.md SD20); a quiet one reads what it
// left unread there: some orders, or everything.
// `aside`: the screen shows nothing of the orders (messages, checklists): a
// hint that names only orders is passed on and reads nothing here
// (docs/MERCHANT_PERF_DESIGN.md SD15). `hint`: the name of a hint of its own
// it also reads again at, one the store's other pages do not hear of.
// A hint that names conversations, the customer's or the store's ("deal:12",
// "store:7"), says that nothing else changed, and most screens read nothing
// for it. `convs`: they are given to this screen, which lists them; `about`:
// it reads everything again when one of them is one it shows
// (docs/IM_PERF_DESIGN.md LT8, LT9). `whole`: how often a told screen reads
// everything all the same.
export function useLive(url: () => string | null, refresh: () => Promise<void> | void,
  opt: { quiet?: boolean; every?: number; orders?: (ids: number[]) => Promise<void>; told?: boolean | (() => boolean); aside?: boolean; hint?: string;
    convs?: (keys: string[]) => void; about?: (conv: string) => boolean; whole?: number } = {}) {
  const online = ref(true)
  const lastSync = ref<Date | null>(null)
  // what the latest read failed with; empty after a good one
  const error = ref('')
  let es: EventSource | null = null
  let timer: number | undefined
  let running = false
  // asked for while a read was running: another of everything, or of some orders
  let again = false
  const more = new Set<number>()
  let stopped = false
  // when the stream last said anything, once the server is known to send beats
  let heard = 0
  // when the latest read began, and whether the stream's opening relied on it
  let began = 0, relied = false
  // the latest read of everything failed: what is on the screen may lack an
  // order, however well one of a few orders goes after it (review bea0966 F11b…-1)
  let owed = false
  // what this page was told so far, and whether the last heartbeat said that hints arrive
  let seen = 0, hears = false, chats = false
  // the stream says for the page that it is in view (here.ts); when it last said anything
  let page = false, spoke = 0
  // the stream is there and hints come by it
  const well = () => online.value && hears && Date.now() - heard < BEATS
  const upToDate = () => (typeof opt.told === 'function' ? opt.told() : opt.told) && well() && !error.value && Date.now() - began < (opt.whole ?? WHOLE)
  const me = {}

  // what a quiet screen was told of in a tab nobody saw, and did not read
  const left = new Set<number>()
  let leftAll = false

  async function hinted(ids?: number[]) {
    if (!opt.quiet || inView()) await run(ids)
    else if (ids) ids.forEach(id => left.add(id))
    else leftAll = true
  }

  async function run(ids?: number[]) {
    if (running) { // coalesce bursts; never run two reads at once
      if (ids) ids.forEach(id => more.add(id)); else again = true
      return
    }
    running = true
    if (owed || !opt.orders) ids = undefined
    if (!ids) { began = Date.now(); leftAll = false; left.clear() }
    try {
      if (ids) await opt.orders!(ids)
      else { await refresh(); owed = false }
      lastSync.value = new Date()
      error.value = ''
    } catch (e) {
      // keep the last confirmed snapshot on screen, and let the screen say that it is old
      error.value = (e as Error)?.message || 'error'
      if (!ids) owed = true
      if (relied || ids) again = true
    }
    running = relied = false
    const next = [...more]
    more.clear()
    if (again || next.length > MOST) { again = false; void run() } else if (next.length) void run(next)
  }

  function schedule() {
    window.clearTimeout(timer)
    if (stopped) return
    timer = window.setTimeout(() => {
      // a stream that went silent without the browser noticing: open it again
      if (online.value && heard && Date.now() - heard > SILENT) { online.value = false; heard = 0; reconnect() }
      if (!upToDate()) void hinted()
      if (chats && !online.value) behind()
      schedule()
    }, online.value ? opt.every ?? (opt.orders ? 60000 : 30000) : 5000)
  }

  function connect() {
    const u = url()
    if (!u || stopped || es) return
    es = new EventSource('/api/v1' + u + (u.includes('?') ? '&' : '?') + 'page=' + pageName + (apiScope.admin ? '&as=admin' : ''), { withCredentials: true })
    // The read and the stream start together, and something may change in
    // between: so the stream's opening reads again, unless the server says
    // that nothing changed since before the read began
    // (docs/PERFORMANCE_DESIGN.md P16).
    es.addEventListener('ready', e => {
      online.value = true
      seen = 0
      hears = false
      let s = 0
      try {
        const d = JSON.parse((e as MessageEvent).data)
        s = d.unchanged_s ?? 0; chats = !!d.chats; page = !!d.page
      } catch { /* read again */ }
      spoke = Date.now()
      if (page) streamOpen()
      if ((running || !error.value) && began && Date.now() - began < s * 1000) relied = running
      else { void hinted(); if (chats) behind() }
      schedule()
    })
    // the hint is also passed on to whatever else on the page counts things (the unread chats in the navigation)
    es.addEventListener('refresh', e => {
      if (heard) heard = Date.now()
      const { n, orders, convs } = told(e)
      // the one before did not arrive: everything
      const next = n === seen + 1
      const ids = next && orders?.length ? orders : undefined, keys = next && convs?.length ? convs : undefined
      seen = n
      if (!ids && !keys) void hinted()
      if (ids && !opt.aside) void hinted(opt.orders && ids)
      if (keys && opt.convs && (!opt.quiet || inView())) opt.convs(keys)
      else if (keys && (opt.convs || opt.about && keys.some(opt.about))) void hinted()
      window.dispatchEvent(new CustomEvent<LiveHint>('live-refresh', { detail: { orders: ids, convs: keys, from: u } }))
    })
    // the heartbeat: a hint that did not arrive is made up for now
    es.addEventListener('beat', e => {
      const b = told(e)
      heard = spoke = Date.now()
      hears = !!b.hears
      if (b.n === seen) return
      seen = b.n
      void hinted()
      if (chats) behind()
    })
    if (opt.hint) es.addEventListener(opt.hint, () => { void hinted() })
    // "正在输入…" carries its data and needs no read (im/typing.ts)
    es.addEventListener('typing', e => {
      try { window.dispatchEvent(new CustomEvent('live-typing', { detail: JSON.parse((e as MessageEvent).data) })) } catch { /* only a hint */ }
    })
    // a conversation has new messages or was read, with this system as the chat engine (chat.ts)
    es.addEventListener('chat', e => {
      try { window.dispatchEvent(new CustomEvent('live-chat', { detail: JSON.parse((e as MessageEvent).data) })) } catch { /* only a hint */ }
    })
    es.onerror = () => {
      // the quick reads start when the stream goes down; a stream failing
      // every few seconds does not put them off each time (review 58fcf7d M30)
      if (online.value) { online.value = false; schedule() }
      // EventSource retries by itself unless the server closed it for good.
      if (es && es.readyState === EventSource.CLOSED) {
        es = null
        window.setTimeout(connect, 5000)
      }
    }
  }

  // For screens whose stream is refused until they hold a credential
  // (a table tablet before pairing): try again now instead of waiting.
  function reconnect() { es?.close(); es = null; connect() }

  const onVisible = () => {
    if (!inView()) return
    const ids = [...left]
    if (leftAll || ids.length > MOST || !upToDate()) void run()
    else if (ids.length) { left.clear(); void run(ids) }
  }

  // the signal is back, and the latest read had failed without it
  const onSignal = () => { if (error.value) void hinted() }

  onMounted(() => {
    wells.set(me, () => chats && well() ? url() ?? '' : '')
    carriedBy(me, () => page && online.value && Date.now() - spoke < BEATS)
    void run()
    connect()
    schedule()
    document.addEventListener('visibilitychange', onVisible)
    window.addEventListener('online', onSignal)
  })
  onBeforeUnmount(() => {
    stopped = true
    wells.delete(me); notCarried(me)
    es?.close()
    window.clearTimeout(timer)
    document.removeEventListener('visibilitychange', onVisible)
    window.removeEventListener('online', onSignal)
  })
  return { online, lastSync, error, refreshNow: () => run(), reconnect }
}
