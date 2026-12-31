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
import { reloadOnce, replaced } from './stale'

const loaders = new WeakMap<object, () => Promise<unknown>>()
const AGAIN = [500, 1500, 3000, 5000]

// bring downloads the files of a part, each till it has come once, before
// import() is asked for them: what import() failed to get, many browsers do
// not ask for again (scripts/parts.mjs, which calls this).
const here = new Set<string>()
const loaded = (file: string) => performance.getEntriesByName(new URL(file, location.href).href)
  .some(e => (e as PerformanceResourceTiming).decodedBodySize > 0)
async function bring(files: string[]) {
  await Promise.all([...new Set(files)].map(async f => {
    if (here.has(f) || f.endsWith('/core.js') || loaded(f)) return // core.js: the page itself runs on it
    const r = await fetch(f)
    if (!r.ok) throw new Error(`${r.status} for ${f}`)
    await r.arrayBuffer()
    here.add(f)
  }))
}
const w = window as Window & { __bringPart?: typeof bring }
const brought = <T>(load: () => T) => () => {
  w.__bringPart = bring // for the import() in load, which is called before load returns
  try { return load() } finally { w.__bringPart = undefined }
}

export function lazyPart<T extends Component = { new (): ComponentPublicInstance }>(load: AsyncComponentLoader<T>, as: 'sheet' | 'tab' | 'card' | 'quiet' = 'sheet'): T {
  const get = brought(load)
  const failed = ref(0)
  const part = defineAsyncComponent<T>({
    loader: get,
    delay: 150,
    loadingComponent: { render: () => as === 'quiet' ? null : h(LazyWait, { as, failed: failed.value }) },
    onError(_e, again, _fail, n) {
      failed.value = n
      // someone may be in the middle of something: the page is loaded again
      // only when a newer version is out, not for a bad connection
      void replaced().then(yes => { if (yes) reloadOnce() })
      setTimeout(again, AGAIN[Math.min(n, AGAIN.length) - 1])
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
    if (p) idle(() => { void loaders.get(p)?.().then(next, () => {}) })
  }
  if (document.readyState === 'complete') setTimeout(next, 2000)
  else addEventListener('load', () => setTimeout(next, 2000), { once: true })
}
