import { onBeforeUnmount, onMounted, ref } from 'vue'
import { apiScope } from './api'

// useLive keeps a screen in sync: an SSE stream delivers "refresh" hints and
// the screen re-reads its snapshot. Hints can be lost, so it also polls slowly,
// and quickly while the stream is down.
export function useLive(url: () => string | null, refresh: () => Promise<void> | void) {
  const online = ref(true)
  const lastSync = ref<Date | null>(null)
  // what the latest read failed with; empty after a good one
  const error = ref('')
  let es: EventSource | null = null
  let timer: number | undefined
  let running = false
  let again = false
  let stopped = false

  async function run() {
    if (running) { again = true; return } // coalesce bursts; never run two reads at once
    running = true
    try {
      await refresh()
      lastSync.value = new Date()
      error.value = ''
    } catch (e) {
      // keep the last confirmed snapshot on screen, and let the screen say that it is old
      error.value = (e as Error)?.message || 'error'
    }
    running = false
    if (again) { again = false; void run() }
  }

  function schedule() {
    window.clearTimeout(timer)
    if (stopped) return
    timer = window.setTimeout(() => { void run(); schedule() }, online.value ? 30000 : 5000)
  }

  function connect() {
    const u = url()
    if (!u || stopped || es) return
    es = new EventSource('/api/v1' + u + (apiScope.admin ? (u.includes('?') ? '&' : '?') + 'as=admin' : ''), { withCredentials: true })
    es.addEventListener('ready', () => { online.value = true; void run(); schedule() })
    // the hint is also passed on to whatever else on the page counts things (the unread chats in the navigation)
    es.addEventListener('refresh', () => { void run(); window.dispatchEvent(new Event('live-refresh')) })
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
