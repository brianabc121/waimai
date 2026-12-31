// A chat page's heading says things no message tells of: whether the other
// side is online, whether a store is open, the order under way, whether
// writing is still allowed. It was read every six seconds, which was most of
// what an open chat asked the server (docs/IM_PERF_DESIGN.md LT6). Now it is
// read when something may have changed it: the page's stream missed a hint,
// or told of a notice (an order moved on); and by the clock every two
// minutes, every minute with an order under way.
import { onBeforeUnmount, onMounted } from 'vue'
import { useEvery, type LiveHint } from '../live'

const TURN = 60_000

// untold runs read by the clock while the page is in front: every minute
// while `often` says so, else every second one. The returned call says that
// it was just read anyway.
export function useUntold(read: () => unknown, often: () => boolean): () => void {
  let at = Date.now()
  useEvery(TURN, () => { if (often() || Date.now() - at > 1.8 * TURN) { at = Date.now(); void read() } })
  return () => { at = Date.now() }
}

// useHeading: `soon` reads it in a moment, several asks being one.
export function useHeading(read: () => Promise<unknown>, underWay: () => boolean) {
  let timer = 0, owed = false
  const fresh = useUntold(() => read(), underWay)
  function soon(ms = 1500) {
    window.clearTimeout(timer)
    timer = window.setTimeout(() => {
      if (document.visibilityState !== 'visible') { owed = true; return } // when somebody looks again
      fresh(); void read()
    }, ms)
  }
  const missed = () => soon(300)
  const told = (e: Event) => { if ((e as CustomEvent<LiveHint>).detail?.convs?.includes('notices')) soon(600) }
  const back = () => { if (owed && document.visibilityState === 'visible') { owed = false; soon(0) } }
  onMounted(() => {
    window.addEventListener('live-behind', missed)
    window.addEventListener('live-refresh', told)
    document.addEventListener('visibilitychange', back)
  })
  onBeforeUnmount(() => {
    window.clearTimeout(timer)
    window.removeEventListener('live-behind', missed)
    window.removeEventListener('live-refresh', told)
    document.removeEventListener('visibilitychange', back)
  })
  return { soon }
}
