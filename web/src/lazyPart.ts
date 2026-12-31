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
import { defineAsyncComponent, h, ref, type AsyncComponentLoader, type Component, type ComponentPublicInstance } from 'vue'
import LazyWait from './LazyWait.vue'

const loaders = new WeakMap<object, () => Promise<unknown>>()
const AGAIN = [500, 1500, 3000, 5000]

export function lazyPart<T extends Component = { new (): ComponentPublicInstance }>(load: AsyncComponentLoader<T>, as: 'sheet' | 'tab' | 'card' | 'quiet' = 'sheet'): T {
  const failed = ref(0)
  const part = defineAsyncComponent<T>({
    loader: load,
    delay: 150,
    loadingComponent: { render: () => as === 'quiet' ? null : h(LazyWait, { as, failed: failed.value }) },
    onError(_e, again, _fail, n) {
      failed.value = n
      setTimeout(again, AGAIN[Math.min(n, AGAIN.length) - 1])
    },
  })
  loaders.set(part, load)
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
    if (p) idle(() => { void loaders.get(p)?.().then(next, () => {}) })
  }
  if (document.readyState === 'complete') setTimeout(next, 2000)
  else addEventListener('load', () => setTimeout(next, 2000), { once: true })
}
