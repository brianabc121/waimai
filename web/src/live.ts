import { onBeforeUnmount, onMounted, onScopeDispose, ref } from 'vue'
import { apiScope } from './api'

const inView = () => typeof document === 'undefined' || document.visibilityState === 'visible'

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

// useLive keeps a screen in sync: an SSE stream delivers "refresh" hints and
// the screen re-reads its snapshot. Hints can be lost, so it also polls slowly,
// and quickly while the stream is down.
// A screen that rings (new orders, rush, failures) goes on in a tab nobody
// sees; one that never does passes quiet: it reads nothing there, and at once
// when the tab is back in view. `every`: how often it polls, half a minute
// unless something changes that no hint tells of.
export function useLive(url: () => string | null, refresh: () => Promise<void> | void, opt: { quiet?: boolean; every?: number } = {}) {
  const online = ref(true)
  const lastSync = ref<Date | null>(null)
  // what the latest read failed with; empty after a good one
  const error = ref('')
  let es: EventSource | null = null
  let timer: number | undefined
  let running = false
  let again = false
  let stopped = false
  // when the latest read began, and whether the stream's opening relied on it
  let began = 0, relied = false

  async function hinted() { if (!opt.quiet || inView()) await run() }

  async function run() {
    if (running) { again = true; return } // coalesce bursts; never run two reads at once
    running = true
    began = Date.now()
    try {
      await refresh()
      lastSync.value = new Date()
      error.value = ''
    } catch (e) {
      // keep the last confirmed snapshot on screen, and let the screen say that it is old
      error.value = (e as Error)?.message || 'error'
      if (relied) again = true
    }
    running = relied = false
    if (again) { again = false; void run() }
  }

  function schedule() {
    window.clearTimeout(timer)
    if (stopped) return
    timer = window.setTimeout(() => { void hinted(); schedule() }, online.value ? opt.every ?? 30000 : 5000)
  }

  function connect() {
    const u = url()
    if (!u || stopped || es) return
    es = new EventSource('/api/v1' + u + (apiScope.admin ? (u.includes('?') ? '&' : '?') + 'as=admin' : ''), { withCredentials: true })
    // The read and the stream start together, and something may change in
    // between: so the stream's opening reads again, unless the server says
    // that nothing changed since before the read began
    // (docs/PERFORMANCE_DESIGN.md P16).
    es.addEventListener('ready', e => {
      online.value = true
      let s = 0
      try { s = JSON.parse((e as MessageEvent).data).unchanged_s ?? 0 } catch { /* read again */ }
      if ((running || !error.value) && began && Date.now() - began < s * 1000) relied = running
      else void hinted()
      schedule()
    })
    // the hint is also passed on to whatever else on the page counts things (the unread chats in the navigation)
    es.addEventListener('refresh', () => { void hinted(); window.dispatchEvent(new Event('live-refresh')) })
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

  const onVisible = () => { if (document.visibilityState === 'visible') void run() }

  onMounted(() => {
    void run()
    connect()
    schedule()
    document.addEventListener('visibilitychange', onVisible)
  })
  onBeforeUnmount(() => {
    stopped = true
    es?.close()
    window.clearTimeout(timer)
    document.removeEventListener('visibilitychange', onVisible)
  })
  return { online, lastSync, error, refreshNow: run, reconnect }
}
