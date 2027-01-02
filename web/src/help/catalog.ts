// The helper's catalog (docs/HELPER_DESIGN.md §11): what each side of the app
// has, where it is and how to do it, from GET /api/v1/help/catalog?side=,
// which also says whether the platform has the helper on for that side and
// which look it has. Kept in the browser (localStorage) with its ETag, so the
// helper answers at once and offline; asked again once in a while.
import { has, shown, t } from '../i18n'
import { featureOff } from '../features'
import type { Reachable } from './reach'
import type { Holiday, Limits, Tip } from './idle'

// Text: written in the catalog (zh, en, perhaps more), or the key of a text
// of the app (web/src/help/catalogStrings.ts), whose every language comes
// with the catalog in texts
export type Text = Record<string, string> | string
export interface Step { anchor: string; label?: string; text?: Text; wait?: boolean }
export interface Entry extends Reachable {
  id: string
  kind: 'page' | 'place' | 'howto' | 'faq' | 'none'
  label?: string
  title?: Text
  words: Record<string, string[]>
  query?: Record<string, string>
  hash?: string
  nav?: string[]
  steps?: Step[]
  say?: Text
  hq?: string
  member?: boolean
  note?: Text
  related?: string[]
  on?: string[]
  own?: boolean
}
// an order learned: in a question that says the phrase, the entries found
// among these go in this order, in the places they had
export interface Order { lang: string; phrase: string; entries: string[] }
export interface Catalog {
  on: boolean
  look: 'pet' | 'plain'
  side: string
  version: string
  entries: Entry[]
  // "刚才问的是这个吗？" may be asked (docs/HELPER_GROW_DESIGN.md ZS53)
  teach?: boolean
  // what people chose first when a phrase finds several (ZS58), learned
  order?: Order[]
  // the hippo's tips on this side and how often it may say them (§12)
  tips?: Tip[]
  tip_limits?: Limits
  holidays?: Holiday[]
  texts: Record<string, Record<string, string>>
}

const KEY = 'hm.fh.cat.'
const AGAIN = 30 * 60 * 1000 // ask again after half an hour
// in memory by side and language: the catalog comes with the texts of the
// page's language only (docs/MERCHANT_PERF_DESIGN.md SD6)
const mem: Record<string, { cat: Catalog; at: number } | undefined> = {}
const asking: Record<string, Promise<Catalog | null> | undefined> = {}

interface Stored { etag: string; cat: Catalog; lang?: string }
function stored(side: string): Stored | null {
  try { return JSON.parse(localStorage.getItem(KEY + side) ?? 'null') } catch { return null }
}

// catalog is the side's catalog: from memory, else the browser's copy while
// the server is asked, else the server. null when there is none to be had.
export function catalog(side: string, fresh = false): Promise<Catalog | null> {
  const lang = shown.value, at = side + '.' + lang, m = mem[at]
  if (m && !fresh && Date.now() - m.at < AGAIN) return Promise.resolve(m.cat)
  return asking[at] ??= ask(side, lang).finally(() => { asking[at] = undefined })
}

async function ask(side: string, lang: string): Promise<Catalog | null> {
  // the browser's copy, of this language; of another one only when the
  // server cannot be asked: what is missing in it shows in English
  const kept = stored(side), old = kept?.lang === lang ? kept : null
  try {
    const r = await fetch(`/api/v1/help/catalog?side=${encodeURIComponent(side)}&lang=${lang}`, {
      credentials: 'same-origin',
      headers: { 'X-Requested-With': 'waimai-web', ...(old?.etag ? { 'If-None-Match': old.etag } : {}) },
    })
    if (r.status === 304 && old) return keep(side, lang, old.cat, old.etag)
    if (!r.ok) return old?.cat ?? null
    const cat = await r.json() as Catalog
    return keep(side, lang, cat, r.headers.get('ETag') ?? '')
  } catch {
    return old?.cat ?? mem[side + '.' + lang]?.cat ?? kept?.cat ?? null
  }
}

function keep(side: string, lang: string, cat: Catalog, etag: string): Catalog {
  mem[side + '.' + lang] = { cat, at: Date.now() }
  try { localStorage.setItem(KEY + side, JSON.stringify({ etag, cat, lang })) } catch { /* full: memory will do */ }
  return cat
}

// txt is a text of the catalog in the page's language: Traditional Chinese
// reads the Chinese when it has none of its own, every other language English.
export function txt(x?: Text, cat: Catalog | null = null): string {
  if (!x) return ''
  if (typeof x === 'string') return fill(cat, named(cat, x))
  const l = shown.value
  return fill(cat, x[l] ?? (l === 'zh-Hant' ? x.zh : undefined) ?? x.en ?? x.zh ?? '')
}

// fill: the texts a text names, as the screen says them: {@mx.restore} is a
// button, in quotes (「恢复供应」); {@settings>stations} is where something is
// in the side menu (设置 › 后厨工作台). internal/help serves them with the catalog.
export function fill(cat: Catalog | null, s: string): string {
  return s.includes('{@') ? s.replace(/\{@([\w.>-]+)\}/g, (_, p: string) => {
    const ks = p.split('>')
    return ks.length > 1 ? ks.map(k => named(cat, k)).join(' › ') : quoted(named(cat, p))
  }) : s
}

// named is a text of the app the catalog names by key, as the screen says it:
// the page's own text when it is loaded (with the back office's corrections),
// otherwise the copy that came with the catalog.
export function named(cat: Catalog | null, key: string): string {
  const l = shown.value
  if (has(key) && (l === 'zh' || l === 'en')) return t(key)
  const c = cat?.texts[key]
  if (c?.[l]) return c[l]
  if (has(key)) return t(key)
  return c ? txt(c) : key
}

export const titleOf = (cat: Catalog | null, e: Entry) => e.label ? named(cat, e.label) : txt(e.title, cat)
// quoted: a button's name in the quotes of the language
export function quoted(x: string): string {
  const l = shown.value
  if (l === 'zh' || l === 'zh-Hant' || l === 'ja') return `「${x}」`
  if (l === 'fr') return `«\u00a0${x}\u00a0»`
  if (l === 'ar' || l === 'ru' || l === 'es' || l === 'km') return `«${x}»`
  return `“${x}”`
}
// stepWords: what a step says, its button named as the screen does
// (「保存」); a step with a button and nothing to say says "点「保存」"
export function stepWords(cat: Catalog | null, s: Step): string {
  const b = s.label ? quoted(named(cat, s.label)) : ''
  const x = txt(s.text, cat)
  if (!x) return b ? t('fh.s.tap', { b }) : ''
  return x.replace('{b}', b)
}
// where an entry is, by the side menu: 商品管理 › 选项模板
export const pathOf = (cat: Catalog | null, e: Entry) => navOf(e).map(k => named(cat, k)).filter((x, i, a) => a.indexOf(x) === i)
// the dine-in desk without 堂食下单 (docs/MERCHANT_FEATURES_DESIGN.md §22.2) has
// no menu item of its own: it is opened from 桌台
const DESK = '/merchant/order/dine'
const deskMoved = (page?: string) => page === DESK && featureOff('dine_orders')
export const navOf = (e: Entry) => deskMoved(e.page) ? ['tables'] : e.nav ?? []
export const menuPage = (page: string) => deskMoved(page) ? '/merchant/tables' : page
