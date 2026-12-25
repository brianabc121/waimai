// The helper's catalog (docs/HELPER_DESIGN.md §11): what each side of the app
// has, where it is and how to do it, from GET /api/v1/help/catalog?side=,
// which also says whether the platform has the helper on for that side and
// which look it has. Kept in the browser (localStorage) with its ETag, so the
// helper answers at once and offline; asked again once in a while.
import { has, shown, t } from '../i18n'
import type { Reachable } from './reach'

export type Text = Record<string, string>
export interface Step { anchor: string; label?: string; text: Text; wait?: boolean }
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
export interface Catalog {
  on: boolean
  look: 'pet' | 'plain'
  side: string
  version: string
  entries: Entry[]
  texts: Record<string, Text>
}

const KEY = 'hm.fh.cat.'
const AGAIN = 30 * 60 * 1000 // ask again after half an hour
const mem: Record<string, { cat: Catalog; at: number } | undefined> = {}
const asking: Record<string, Promise<Catalog | null> | undefined> = {}

function stored(side: string): { etag: string; cat: Catalog } | null {
  try { return JSON.parse(localStorage.getItem(KEY + side) ?? 'null') } catch { return null }
}

// catalog is the side's catalog: from memory, else the browser's copy while
// the server is asked, else the server. null when there is none to be had.
export function catalog(side: string, fresh = false): Promise<Catalog | null> {
  const m = mem[side]
  if (m && !fresh && Date.now() - m.at < AGAIN) return Promise.resolve(m.cat)
  return asking[side] ??= ask(side).finally(() => { asking[side] = undefined })
}

async function ask(side: string): Promise<Catalog | null> {
  const old = stored(side)
  try {
    const r = await fetch('/api/v1/help/catalog?side=' + encodeURIComponent(side), {
      credentials: 'same-origin',
      headers: { 'X-Requested-With': 'waimai-web', ...(old?.etag ? { 'If-None-Match': old.etag } : {}) },
    })
    if (r.status === 304 && old) return keep(side, old.cat, old.etag)
    if (!r.ok) return old?.cat ?? null
    const cat = await r.json() as Catalog
    return keep(side, cat, r.headers.get('ETag') ?? '')
  } catch {
    return old?.cat ?? mem[side]?.cat ?? null
  }
}

function keep(side: string, cat: Catalog, etag: string): Catalog {
  mem[side] = { cat, at: Date.now() }
  try { localStorage.setItem(KEY + side, JSON.stringify({ etag, cat })) } catch { /* full: memory will do */ }
  return cat
}

// txt is a text of the catalog in the page's language: Traditional Chinese
// reads the Chinese when it has none of its own, every other language English.
export function txt(x?: Text): string {
  if (!x) return ''
  const l = shown.value
  return x[l] ?? (l === 'zh-Hant' ? x.zh : undefined) ?? x.en ?? x.zh ?? ''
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

export const titleOf = (cat: Catalog | null, e: Entry) => e.label ? named(cat, e.label) : txt(e.title)
// where an entry is, by the side menu: 商品管理 › 选项模板
export const pathOf = (cat: Catalog | null, e: Entry) => (e.nav ?? []).map(k => named(cat, k)).filter((x, i, a) => a.indexOf(x) === i)
