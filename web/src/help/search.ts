// The helper's search (docs/HELPER_DESIGN.md ZS11): in the browser, on every
// key, over the catalog's titles and what people call each entry in every
// language, so that a word in another language than the page's still finds
// it. Chinese, Thai, Khmer and Burmese, written without spaces, match by
// pairs of characters; the other languages by words. Nothing here loads Vue:
// tests/helpersearch.test.mjs runs it as it is.
import type { Catalog, Entry, Order } from './catalog'

export interface Hit { e: Entry; score: number }
export type Group = 'page' | 'howto' | 'faq'
export const groupOf = (e: Entry): Group => e.kind === 'page' || e.kind === 'place' ? 'page' : e.kind === 'howto' ? 'howto' : 'faq'

// norm: lower case, no punctuation, and a Latin word apart from the Chinese
// around it ("grab上的价格" is "grab 上的价格")
export const norm = (s: string) => s.normalize('NFKC').toLowerCase().replace(/[\s\p{P}\p{S}]+/gu, ' ')
  .replace(/([\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}])(?=[a-z\d])|([a-z\d])(?=[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}])/gu, '$1$2 ').trim()

// what a question says around what it asks for
// (in both ways of writing Chinese), and what English says around it, short
// forms ("I'm", "won't") included
const FILL_ZH = /怎么样|怎麼樣|怎么|怎麼|怎样|怎樣|如何|在哪里|在哪裡|在哪儿|在哪兒|在哪|哪里|哪裡|哪儿|哪兒|我想要|我想|我要|想要|能不能|可不可以|可以|能否|请问|請問|一下|一个|這個|这个|那个|那個|为什么|為什麼|是什么|是什麼|什么|什麼|吗|嗎|呢|吧|啊|呀|的|了|得/g
// Japanese: the endings and the little words between (を, の, に)
const FILL_JA = /してほしい|したいです|したい|ほしい|ください|どうやって|どうすれば|どこで|どこ|ですか|ますか|です|ます|する|には|では|を|が|は|の|に|で|と|へ|も/g
const FILL_EN = new Set(['how', 'do', 'does', 'i', 'to', 'where', 'is', 'are', 'the', 'a', 'an', 'can', 'my', 'what', 'why', 'want', 'please', 'find', 'of', 'in', 'on', 'for', 'me', 'it',
  'this', 'that', 'there', 'with', 'at', 'be', 'am', 'im', 'was', 'will', 'would', 'should', 'could', 'get', 'got', 's', 't', 'm', 'll', 'd', 've', 're', 'didn', 'don', 'doesn', 'won', 'isn', 'wasn', 'aren', 'cannot', 'when',
  // French, Spanish, Russian, Vietnamese and Arabic: articles, "my", "how", "where", "I want"
  'le', 'la', 'les', 'l', 'un', 'une', 'des', 'de', 'du', 'ma', 'mon', 'mes', 'je', 'j', 'comment', 'où', 'est', 'pour', 'à', 'au', 'aux', 'en', 'que', 'qu', 'veux',
  'el', 'los', 'las', 'una', 'unos', 'unas', 'del', 'mi', 'mis', 'tu', 'su', 'yo', 'como', 'cómo', 'donde', 'dónde', 'quiero', 'para', 'por', 'qué', 'y', 'al', 'lo',
  'мой', 'моя', 'мои', 'как', 'где', 'я', 'мне', 'хочу', 'можно', 'ли', 'это', 'в', 'на', 'и', 'с', 'к', 'по',
  'tôi', 'của', 'sao', 'thế', 'nào', 'ở', 'đâu', 'muốn', 'cách', 'này', 'đó',
  'كيف', 'أين', 'أريد', 'من', 'في', 'على', 'إلى', 'عن', 'هل', 'ما', 'ماذا', 'لي'])
// a word without what it starts with that every word can start with (Arabic "al-")
const bare = (w: string) => /^[\p{Script=Arabic}]+$/u.test(w) && [...w].length > 3 ? w.replace(/^(وال|ال)/u, '') : w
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
// (a number in it is what the person has, not what they ask for: "20份", "table 5")
const plain = (q: string) => q.replace(FILL_ZH, '').replace(FILL_JA, '').split(' ')
  .filter(w => w && !FILL_EN.has(w) && !/^\d+$/.test(w)).map(bare).join(' ')

// near: a word of the phrase that the query's word is the start of, or the
// other way round ("order" and "orders")
const near = (g: string, has: Iterable<string>) => {
  if (!SPACED.test(g) || g.length < 3) return false
  for (const x of has) if (x.startsWith(g) || g.startsWith(x) && x.length >= 3) return true
  return false
}

// cover: how much of the query the grams in has explain, 0 to 1. A letter of
// Chinese, Thai, Khmer or Burmese counts once if any pair it is in is there
// (so the pair across two words, "单下" in "订单下错", costs nothing); a word
// of the other languages counts once.
function cover(p: string, has: Set<string>): number {
  let all = 0, got = 0
  for (const w of p.split(' ')) {
    if (!w) continue
    if (SPACED.test(w)) {
      if (FILL_EN.has(w)) continue
      all++
      got += has.has(w) ? 1 : near(w, has) ? 0.8 : 0
      continue
    }
    const cs = [...w]
    all += cs.length
    if (cs.length === 1) { if (has.has(w)) got++; continue }
    const on = cs.map(() => false)
    for (let i = 0; i + 1 < cs.length; i++) if (has.has(cs[i] + cs[i + 1])) on[i] = on[i + 1] = true
    got += on.filter(Boolean).length
  }
  return all ? got / all : 0
}

// fit: how well a phrase answers a query, 0 to 1 (both norm()ed)
export function fit(q: string, w: string): number {
  if (!q || !w) return 0
  if (q === w) return 1
  const ql = [...q].length, wl = [...w].length
  if (ql >= 2 && w.startsWith(q)) return 0.7 + 0.25 * ql / wl
  if (ql >= 2 && w.includes(q)) return 0.6 + 0.25 * ql / wl
  // what both say once the question words are gone ("卖完了" in "今天鱼卖完了")
  const p = plain(q) || q, pw = plain(w) || w, pwl = [...pw].length
  const pl = [...p].length
  if (p === pw) return 0.95
  if (pl >= 2 && pw.includes(p)) return 0.6 + 0.25 * pl / pwl
  if (pwl >= 2 && p.includes(pw)) return 0.55 + 0.4 * pwl / pl
  const wg = grams(pw)
  if (!wg.length) return 0
  const has = new Set(wg), qg = grams(p)
  let got = 0
  for (const g of qg) if (has.has(g) || near(g, has)) got++
  const tight = got / wg.length // how little else the phrase says
  return 0.6 * cover(p, has) + 0.15 * Math.min(tight, 1)
}

// matches: a route of the catalog ("/mall/s/:slug") and a path
export function matches(route: string, path: string): boolean {
  if (route === path) return true
  const a = route.split('/'), b = path.split('/')
  return a.length === b.length && a.every((x, i) => x.startsWith(':') ? !!b[i] : x === b[i])
}

// SAME: words that mean the same to the person asking, whichever the catalog
// says ("菜" and "商品", "driver" and "rider"): each phrase is also there with
// the others in its place
const SAME: string[][] = [
  ['商品', '菜品', '菜'], ['图片', '照片'], ['顾客', '客人', '客户'], ['店铺', '门店'], ['删除', '删掉'],
  ['修改', '更改', '改'], ['手机号', '电话号码', '电话'], ['昵称', '名字', '名称'], ['物流', '快递'],
  ['优惠券', '券', '红包'], ['取消', '撤销'], ['设置', '设定'], ['关闭', '关掉'],
  ['item', 'dish', 'product'], ['store', 'shop', 'restaurant'], ['rider', 'driver', 'courier'],
  ['coupon', 'voucher', 'promo code'], ['picture', 'photo', 'image'], ['support', 'customer service'],
  ['outlet', 'branch'], ['name', 'nickname'], ['phone', 'mobile'],
]
const LATIN = /^[a-z ]+$/
function alike(w: string): string[] {
  const out: string[] = []
  for (const group of SAME) for (const a of group) {
    const at = LATIN.test(a) ? ` ${w} `.indexOf(` ${a} `) : w.indexOf(a)
    if (at < 0) continue
    for (const b of group) if (b !== a) out.push(w.slice(0, at) + b + w.slice(at + a.length))
  }
  return out
}

// each phrase of an entry with the languages that have it: which of them the
// page is in is asked at each search, as it may change (review bea0966 F31-25)
const entryPhrases = new WeakMap<Entry, Map<string, string[]>>()
function phrases(cat: Catalog, e: Entry): Map<string, string[]> {
  let ps = entryPhrases.get(e)
  if (!ps) {
    const all = ps = new Map<string, string[]>()
    const add = (l: string, s?: string) => {
      if (!s) return
      const w = norm(s)
      for (const x of [w, ...alike(w)]) {
        const ls = all.get(x)
        if (!ls) all.set(x, [l]); else if (!ls.includes(l)) ls.push(l)
      }
    }
    const named = e.label ? cat.texts[e.label] : e.title
    for (const [l, s] of Object.entries(named ?? {})) add(l, s)
    for (const [l, list] of Object.entries(e.words ?? {})) for (const s of list) add(l, s)
    entryPhrases.set(e, ps)
  }
  return ps
}

// all: the pairs and words of all that an entry is called, in every language
const entryAll = new WeakMap<Entry, Set<string>>()
function allOf(cat: Catalog, e: Entry): Set<string> {
  let set = entryAll.get(e)
  if (!set) {
    set = new Set()
    for (const w of phrases(cat, e).keys()) for (const g of grams(plain(w) || w)) set.add(g)
    entryAll.set(e, set)
  }
  return set
}

const MIN = 0.45

// search: the entries that answer q, best first, at most max of them. path:
// the page the person is on (its entries come first on a tie).
export function search(cat: Catalog, query: string, opt: { lang: string; path?: string; max?: number }): Hit[] {
  const q = norm(query)
  if (!q) return []
  const p = plain(q) || q
  const hits: Hit[] = []
  for (const e of cat.entries) {
    let best = 0
    for (const [w, langs] of phrases(cat, e)) {
      const f = fit(q, w) * (langs.includes(opt.lang) ? 1 : 0.92)
      if (f > best) best = f
    }
    // a question that says what two of its words say, each in part
    // ("订单下错了想取消": "取消订单" and "下错单了")
    const both = 0.57 * cover(p, allOf(cat, e))
    if (both > best) best = both
    if (best < MIN) continue
    if (opt.path && e.on?.some(r => matches(r, opt.path!))) best += 0.08
    if (e.kind === 'howto' || e.kind === 'faq') best += 0.02
    hits.push({ e, score: best })
  }
  hits.sort((a, b) => b.score - a.score || order(a.e) - order(b.e))
  ordered(hits, q, cat.order)
  return hits.slice(0, opt.max ?? 8)
}

// said: what a question (or a phrase learned) says, as the server's
// help.SaidOf reads it: the words of a spaced script one by one, what is
// between the little words of the others together ("退款的记录" is 退款记录, as
// the phrase "退款 记录" taken out of it; review 1184f67 B57c-5)
const WIDE = /[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Thai}\p{Script=Myanmar}\p{Script=Khmer}]/u
const MORE_FILL = new Set(['and', 'or', 'we'])
interface Bit { s: string; wide: boolean }
function saidOf(s: string): Bit[] {
  const out: Bit[] = []
  for (const w of plain(norm(s)).split(' ')) {
    if (!w || MORE_FILL.has(w)) continue
    let inW = false
    for (const c of w) {
      const wide = WIDE.test(c), last = out[out.length - 1]
      if (last && last.wide === wide && (wide || inW)) last.s += c
      else out.push({ s: c, wide })
      inW = true
    }
  }
  return out
}
// one or many of a thing are the same word (fees, fee); of a script whose
// endings change more it may have two letters more
const one = (w: string) => w.length < 4 || !/s$/.test(w) || /(ss|us|is)$/.test(w) ? w
  : /..ies$/.test(w) ? w.slice(0, -3) + 'y' : /(sses|xes|zes|ches|shes)$/.test(w) ? w.slice(0, -2) : w.slice(0, -1)
const sameWord = (a: string, b: string) => a === b
  || (/^\p{Script=Latin}/u.test(a) ? one(a) === one(b) : [...a].length >= 3 && b.startsWith(a) && [...b].length - [...a].length <= 2)
// says: whether a question says a phrase: a word is a whole word of it
// ("tip" is not in "multiple"; B57c-6), the others anywhere in a run
export function says(q: string, phrase: string): boolean { return has(saidOf(q), saidOf(phrase)) }
function has(q: Bit[], p: Bit[]): boolean {
  if (!p.length) return false
  for (let i = 0; i + p.length <= q.length; i++) {
    if (p.every((a, k) => {
      const b = q[i + k]
      if (a.wide !== b.wide) return false
      if (!a.wide) return sameWord(a.s, b.s)
      return p.length === 1 ? b.s.includes(a.s) : k === 0 ? b.s.endsWith(a.s) : k === p.length - 1 ? b.s.startsWith(a.s) : a.s === b.s
    })) return true
  }
  return false
}

// ordered: of what was found, the entries an order learned for a phrase of
// the question names go in its order, in the places they had: nothing comes
// up that was not found (docs/HELPER_GROW_DESIGN.md ZS58; the server's
// help.FindIn does the same)
export function ordered(hits: Hit[], q: string, orders?: Order[]) {
  if (!orders?.length || hits.length < 2) return
  const said = saidOf(q)
  for (const o of orders) {
    if (!has(said, saidOf(o.phrase))) continue
    const at: number[] = []
    const es: Entry[] = []
    hits.forEach((h, i) => { if (o.entries.includes(h.e.id)) { at.push(i); es.push(h.e) } })
    if (at.length < 2) continue
    es.sort((a, b) => o.entries.indexOf(a.id) - o.entries.indexOf(b.id))
    at.forEach((i, k) => { hits[i] = { e: es[k], score: hits[i].score } })
  }
}
const order = (e: Entry) => ({ page: 0, place: 1, howto: 2, faq: 3, none: 4 })[e.kind] ?? 5

// onPage: what is often asked on this page (ZS10), before there are numbers
export const onPage = (cat: Catalog, path: string, max = 4) =>
  cat.entries.filter(e => e.on?.some(r => matches(r, path))).slice(0, max)

// a question rather than words to look up (§7.3): it goes to the model even
// when the search found something
const QUESTION = /[?？]\s*$|为什么|怎么办|能不能|可不可以|是不是|吗\s*$|為什麼|怎麼辦|\b(why|how come|can i|can't|cannot|doesn't|won't|what if|is it possible)\b|なぜ|どうして|pourquoi|por qué|почему|tại sao|ทำไม|لماذا|ဘာကြောင့်|ហេតុអ្វី/i
// a phone's keyboard writes can’t with ’
export const isQuestion = (q: string) => QUESTION.test(q.trim().replace(/[’ʼ]/g, "'"))

// sure: the first hit is called just so (a title or one of its words, near
// enough) and the second is far behind; and it is not a question
export function sure(hits: Hit[], q: string): boolean {
  if (!hits.length || isQuestion(q)) return false
  const [a, b] = hits
  return a.score >= 0.85 && (!b || a.score - b.score >= 0.15)
}
