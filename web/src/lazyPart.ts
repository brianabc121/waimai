// A part of a page that comes down when it is first shown: a tab of the
// stock pages, a dialog of the order desk (docs/MERCHANT_PERF_DESIGN.md SD5).
//
//   const RefundSheet = lazyPart(() => import('./RefundSheet.vue'))
//
// It is used in the template like any other component. While it is on its way
// grey blocks stand in its place (LazyWait.vue): a tab's and a card's in the
// page, a dialog's in a small box that does not cover what is under it;
// nothing for a 'quiet' part, which the page does not miss. A download that
// fails is tried again by itself; a file that is gone, because a newer
// version is out, loads the page again (stale.ts).
import { defineAsyncComponent, h, onBeforeUnmount, onMounted, ref, type AsyncComponentLoader, type Component, type ComponentPublicInstance } from 'vue'
import { brought } from './bring'
import LazyWait from './LazyWait.vue'
import { reloadOnce, replaced } from './stale'

const loaders = new WeakMap<object, () => Promise<unknown>>()
const AGAIN = [500, 1500, 3000, 5000]

export function lazyPart<T extends Component = { new (): ComponentPublicInstance }>(load: AsyncComponentLoader<T>, as: 'sheet' | 'tab' | 'card' | 'quiet' = 'sheet'): T {
  const get = brought(load)
  const failed = ref(0)
  // How many of it the page is waiting for now. Nobody waits once the dialog
  // is closed or another page is open: it is not asked for again, nor the
  // page loaded again under somebody's hands, till somebody opens it (review
  // 1184f67 F33-6).
  let waiting = 0, held: (() => void) | null = null
  const part = defineAsyncComponent<T>({
    loader: get,
    delay: 150,
    loadingComponent: {
      setup() {
        onMounted(() => { waiting++; const go = held; held = null; go?.() })
        onBeforeUnmount(() => { waiting-- })
        return () => as === 'quiet' ? null : h(LazyWait, { as, failed: failed.value })
      },
    },
    onError(_e, again, _fail, n) {
      failed.value = n
      setTimeout(() => {
        if (!waiting) { held = again; return }
        // someone may be in the middle of something: the page is loaded again
        // only when a newer version is out, not for a bad connection
        if (n < 3 || n % 5 === 0) void replaced().then(yes => { if (yes && waiting) reloadOnce() })
        again()
      }, AGAIN[Math.min(n, AGAIN.length) - 1])
    },
  })
  loaders.set(part, get)
  return part
}

// soon brings parts down before they are asked for, one after another, once
// the page has nothing else to do: on a computer, where pressing 退款 should
// not have to wait, and not where the visitor saves data.
export function soon(...parts: Component[]) {
  const nav = navigator as Navigator & { connection?: { saveData?: boolean } }
  if (nav.connection?.saveData || !matchMedia('(min-width: 1024px)').matches) return
  const idle = window.requestIdleCallback ?? ((f: () => void) => setTimeout(f, 1500))
  const next = () => {
    const p = parts.shift()
    // one that did not come does not hold up the rest (review 1184f67 F33-8)
    if (p) idle(() => { void loaders.get(p)?.().then(next, next) })
  }
  if (document.readyState === 'complete') setTimeout(next, 2000)
  else addEventListener('load', () => setTimeout(next, 2000), { once: true })
}
