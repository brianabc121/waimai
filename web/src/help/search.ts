// The helper's search (docs/HELPER_DESIGN.md ZS11): in the browser, on every
// key, over the catalog's titles and what people call each entry in every
// language, so that a word in another language than the page's still finds
// it. Chinese, Thai, Khmer and Burmese, written without spaces, match by
// pairs of characters; the other languages by words. Nothing here loads Vue:
// tests/helpersearch.test.mjs runs it as it is.
import type { Catalog, Entry } from './catalog'

export interface Hit { e: Entry; score: number }
export type Group = 'page' | 'howto' | 'faq'
export const groupOf = (e: Entry): Group => e.kind === 'page' || e.kind === 'place' ? 'page' : e.kind === 'howto' ? 'howto' : 'faq'

export const norm = (s: string) => s.normalize('NFKC').toLowerCase().replace(/[\s\p{P}\p{S}]+/gu, ' ').trim()

// what a question says around what it asks for
const FILL_ZH = /怎么样|怎么|怎样|如何|在哪里|在哪儿|在哪|哪里|哪儿|我想要|我想|我要|想要|能不能|可不可以|可以|能否|请问|一下|为什么|是什么|什么|吗|呢|吧|啊|呀|的|了|得/g
const FILL_EN = new Set(['how', 'do', 'does', 'i', 'to', 'where', 'is', 'are', 'the', 'a', 'an', 'can', 'my', 'what', 'why', 'want', 'please', 'find', 'of', 'in', 'on', 'for', 'me', 'it'])
const SPACED = /^[\p{Script=Latin}\p{Script=Cyrillic}\p{Script=Arabic}\p{Script=Greek}\d ]+$/u

function grams(s: string): string[] {
  const out: string[] = []
  for (const w of s.split(' ')) {
    if (!w) continue
    if (SPACED.test(w)) { if (!FILL_EN.has(w)) out.push(w); continue }
    const cs = [...w]
    if (cs.length === 1) out.push(w)
    for (let i = 0; i + 1 < cs.length; i++) out.push(cs[i] + cs[i + 1])
  }
  return out
}

// plain: the query without what every question says
const plain = (q: string) => q.replace(FILL_ZH, ' ').split(' ').filter(w => w && !FILL_EN.has(w)).join(' ')

// fit: how well a phrase answers a query, 0 to 1 (both norm()ed)
export function fit(q: string, w: string): number {
  if (!q || !w) return 0
  if (q === w) return 1
  const ql = [...q].length, wl = [...w].length
  if (ql >= 2 && w.startsWith(q)) return 0.7 + 0.25 * ql / wl
  if (ql >= 2 && w.includes(q)) return 0.6 + 0.25 * ql / wl
  const p = plain(q)
  if (p && p === w) return 0.95
  if (wl >= 2 && (p || q).includes(w)) return 0.55 + 0.4 * wl / [...(p || q)].length
  const qg = grams(p || q), wg = grams(w)
  if (!qg.length || !wg.length) return 0
  let got = 0
  for (const g of qg) {
    if (wg.includes(g)) got++
    else if (SPACED.test(g) && g.length >= 3 && wg.some(x => x.startsWith(g) || g.startsWith(x) && x.length >= 3)) got += 0.8
  }
  const cover = got / qg.length // how much of the question it has
  const tight = got / Math.max(wg.length, 1) // and how little else
  return 0.6 * cover + 0.15 * Math.min(tight, 1)
}

// matches: a route of the catalog ("/mall/s/:slug") and a path
export function matches(route: string, path: string): boolean {
  if (route === path) return true
  const a = route.split('/'), b = path.split('/')
  return a.length === b.length && a.every((x, i) => x.startsWith(':') ? !!b[i] : x === b[i])
}

const entryPhrases = new WeakMap<Entry, [string, boolean][]>()
function phrases(cat: Catalog, e: Entry, lang: string): [string, boolean][] {
  let ps = entryPhrases.get(e)
  if (!ps) {
    ps = []
    const add = (l: string, s?: string) => { if (s) ps!.push([norm(s), l === lang]) }
    const named = e.label ? cat.texts[e.label] : e.title
    for (const [l, s] of Object.entries(named ?? {})) add(l, s)
    for (const [l, list] of Object.entries(e.words ?? {})) for (const s of list) add(l, s)
    entryPhrases.set(e, ps)
  }
  return ps
}

const MIN = 0.45

// search: the entries that answer q, best first, at most max of them. path:
// the page the person is on (its entries come first on a tie).
export function search(cat: Catalog, query: string, opt: { lang: string; path?: string; max?: number }): Hit[] {
  const q = norm(query)
  if (!q) return []
  const hits: Hit[] = []
  for (const e of cat.entries) {
    let best = 0
    for (const [w, mine] of phrases(cat, e, opt.lang)) {
      const f = fit(q, w) * (mine ? 1 : 0.92)
      if (f > best) best = f
    }
    if (best < MIN) continue
    if (opt.path && e.on?.some(r => matches(r, opt.path!))) best += 0.08
    if (e.kind === 'howto' || e.kind === 'faq') best += 0.02
    hits.push({ e, score: best })
  }
  hits.sort((a, b) => b.score - a.score || order(a.e) - order(b.e))
  return hits.slice(0, opt.max ?? 8)
}
const order = (e: Entry) => ({ page: 0, place: 1, howto: 2, faq: 3, none: 4 })[e.kind] ?? 5

// onPage: what is often asked on this page (ZS10), before there are numbers
export const onPage = (cat: Catalog, path: string, max = 4) =>
  cat.entries.filter(e => e.on?.some(r => matches(r, path))).slice(0, max)
