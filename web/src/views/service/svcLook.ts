// What a service store's page works out to show (docs/SERVICE_STORE_STYLE_DESIGN.md):
// one card for a service sold in several lengths (FD4), what a search finds
// (FD11), what was picked and how the booking page is told of it. Pure: no
// words, no requests. Nothing here changes a price or what is booked: a card
// of several lengths still books the one item its length stands for.
import type { Item, OptionGroup } from '../../types'

// ---- one service in several lengths (FD4) ----

// A length at the start or the end of a name: "60 分钟", "1.5 小时", "60-minute",
// "(90 min)", "de 60 minutos", "มิน" and the other languages the pages speak.
// Burmese may write the unit first.
const UNIT = '(?:分钟|分鐘|分間|分|个小时|個小時|小时|小時|時間|minutes?|minutos?|mins?|min|hours?|horas?|heures?|hrs?|hr|h|phút|giờ|tiếng|นาที|ชั่วโมง|ชม\\.?|នាទី|ម៉ោង|မိနစ်|နာရီ|минут[аы]?|мин\\.?|час(?:а|ов)?|ч\\.?|دقيقة|دقائق|ساعات|ساعة)'
const NUM = '\\p{Nd}+(?:[.,]\\p{Nd}+)?'
const ONE = `(?:${NUM}[\\s-]*${UNIT}|(?:မိနစ်|နာရီ)\\s*${NUM})`
const LEN = `${ONE}(?:\\s*${ONE})?`
const WORD = '(?:(?:de|of|for|por|durante|trong|на|за|لمدة)\\s+)?'
const TAIL = new RegExp(`[\\s·・,，、/|\\-–—]*[(（\\[【]?\\s*${WORD}${LEN}\\s*[)）\\]】]?\\s*$`, 'iu')
const HEAD = new RegExp(`^\\s*[(（\\[【]?\\s*${LEN}(?![\\p{L}])\\s*[)）\\]】]?[\\s·・,，、/|\\-–—]*`, 'iu')
// Chinese and its like run on after the unit: "60分钟全身推拿"
const HEAD_RUN = new RegExp(`^\\s*[(（\\[【]?\\s*${NUM}\\s*(?:分钟|分鐘|个小时|個小時|小时|小時|分間|時間)\\s*[)）\\]】]?[\\s·・,，、/|\\-–—]*`, 'u')

// bareName is a name without the length written in it, '' when it has none
// (or is nothing else).
export function bareName(name: string): string {
  const s = name.trim()
  for (const r of [TAIL, HEAD_RUN, HEAD]) {
    const cut = s.replace(r, '').trim()
    if (cut !== s && cut) return cut
  }
  return ''
}

// saidIn is how many minutes the name itself says: "60 分钟" 60, "1.5 小时" 90;
// 0 when it says none, or in digits that are not read here
const HOUR = /小时|小時|時間|^h|heure|hora|giờ|tiếng|ชั่วโมง|ชม|ម៉ោង|နာရီ|час|ч|ساع/iu
function saidIn(name: string): number {
  const part = name.trim().slice(-40).match(TAIL)?.[0] ?? name.trim().match(HEAD)?.[0] ?? name.trim().match(HEAD_RUN)?.[0] ?? ''
  let n = 0
  for (const m of part.matchAll(/(\d+(?:[.,]\d+)?)[\s-]*([^\d\s()（）]*)|(မိနစ်|နာရီ)\s*(\d+)/gu)) n += Number((m[1] ?? m[4]).replace(',', '.')) * (HOUR.test(m[2] ?? m[3] ?? '') ? 60 : 1)
  return Math.round(n)
}
// cardName is a single service's name on its card, where a chip says its
// length: without the length when the two say the same.
export const cardName = (name: string, minutes: number) => saidIn(name) === minutes ? bareName(name) || name : name

// SvcCard is a card of the page: one service, or one sold in several lengths,
// the shortest first. key is the first's id.
export interface SvcCard { key: number; name: string; items: Item[]; sold: number }

// cardsOf puts a category's services on cards: those whose own names (as the
// store wrote them) are the same but for the length, done the same way, and
// of different lengths. name is the name in the page's language: where the
// lengths cannot be taken out of those, or they come out different, each
// keeps its own card.
export function cardsOf(items: Item[], name: (i: Item) => string, minutes: (i: Item) => number): SvcCard[] {
  const like = (i: Item) => {
    const b = bareName(i.name)
    return b && i.service ? [b.toLowerCase(), i.service.where || 'visit', i.service.book_shape || 'slot', i.service.staff_need].join('|') : ''
  }
  const groups = new Map<string, Item[]>()
  for (const i of items) { const k = like(i); if (k) groups.set(k, [...(groups.get(k) ?? []), i]) }
  const out: SvcCard[] = [], done = new Set<number>()
  for (const i of items) {
    if (done.has(i.id)) continue
    const all = groups.get(like(i)) ?? []
    const shown = new Set(all.map(x => bareName(name(x))))
    const one = all.length > 1 && shown.size === 1 && !shown.has('') && new Set(all.map(minutes)).size === all.length
    const list = one ? [...all].sort((a, b) => minutes(a) - minutes(b)) : [i]
    for (const x of list) done.add(x.id)
    out.push({ key: list[0].id, name: one ? [...shown][0] : cardName(name(i), minutes(i)), items: list, sold: list.reduce((n, x) => n + (x.sold ?? 0), 0) })
  }
  // two that would read the same say their lengths in their names after all
  const same = (c: SvcCard) => out.filter(x => x.name === c.name).length > 1
  const again = out.filter(c => c.items.length === 1 && same(c))
  for (const c of again) c.name = name(c.items[0])
  return out
}

// lengthGroup is the choice a service makes its length with (the option
// template 时长: 60 / 90 / 120 分钟): one must be picked, and every choice's
// name is a length, the one the service then takes. null for none.
export function lengthGroup(it: Item): OptionGroup | null {
  const s = it.service
  if (!s) return null
  const base = s.dur_do + s.dur_wait + s.dur_do2
  return it.groups.find(g => g.min_select === 1 && g.max_select === 1 && g.options.length > 1
    && g.options.every(o => !bareName(o.name) && saidIn(o.name) === base + (o.extra_min ?? 0))) ?? null
}
// Len is a length a card offers: an item of its own, or a choice of one (opt).
export interface Len { item: Item; opt: number }
export function lensOf(items: Item[]): Len[] {
  const g = items.length === 1 ? lengthGroup(items[0]) : null
  return g ? g.options.filter(o => !o.sold_out).map(o => ({ item: items[0], opt: o.id })) : items.map(item => ({ item, opt: 0 }))
}
// withLen puts the length into a service's choices, the others kept.
export function withLen(l: Len, ids: number[]): number[] {
  const g = l.opt ? lengthGroup(l.item) : null
  return g ? [...ids.filter(id => !g.options.some(o => o.id === id)), l.opt] : ids
}

// topCard is the one booked most ("最多人约"): at least ten times, and more
// than any other; 0 for none.
export function topCard(cards: SvcCard[]): number {
  const s = [...cards].sort((a, b) => b.sold - a.sold)
  return s.length > 1 && s[0].sold >= 10 && s[0].sold > s[1].sold ? s[0].key : 0
}

// ---- search (FD11) ----

// finds says whether every word of q is in one of the texts.
export function finds(q: string, texts: (string | undefined)[]): boolean {
  const all = texts.filter(Boolean).join(' ').toLowerCase()
  return q.trim().toLowerCase().split(/\s+/).every(w => all.includes(w))
}
export const itemTexts = (i: Item) => [i.name, i.name_en, i.name_tr, i.description, i.description_tr]

// ---- what was picked ----

// guest: whose it is, 1 for the one who books
export interface PickedLine { item_id: number; option_ids: number[]; guest?: number }
// addr: the guest's address, for a store that only comes to homes (0: not chosen)
export interface BookPick { lines: PickedLine[]; staff: number; day: string; time: string; addr: number }
export const emptyPick = (): BookPick => ({ lines: [], staff: 0, day: '', time: '', addr: 0 })

// pickOf is what was picked at a store, kept until it is booked or the page
// is read anew: going back from the booking page to add something finds it.
const kept = new Map<string, BookPick>()
export function pickOf(slug: string): BookPick {
  if (!kept.has(slug)) kept.set(slug, emptyPick())
  return kept.get(slug)!
}
export const dropPick = (slug: string) => { kept.delete(slug) }

// linesText writes services and their choices into the booking page's
// address: "12:33.34,15:" (?s=), each guest's after a "~"; readLines reads it
// back, a plain list of ids too (a booking card in the chat), with null where
// no choices are said: the service's own first choices then, while "15:" is
// none of them.
export function linesText(l: PickedLine[]): string {
  const n = Math.max(1, ...l.map(x => x.guest ?? 1))
  return Array.from({ length: n }, (_, i) => l.filter(x => (x.guest ?? 1) === i + 1).map(x => x.item_id + ':' + x.option_ids.join('.')).join(',')).join('~')
}
export function readLines(s: string): { guest: number; item_id: number; option_ids: number[] | null }[] {
  const all = s.split('~').map(g => g.split(',').map(x => {
    const [id, opts] = x.split(':')
    return { item_id: Number(id), option_ids: opts === undefined ? null : opts.split('.').map(Number).filter(n => n > 0) }
  }).filter(x => x.item_id > 0)).filter(g => g.length)
  return all.flatMap((g, i) => g.map(x => ({ guest: i + 1, ...x })))
}
// eachText writes one thing of each guest (who, which room): "5~0~7", '' for none at all
export const eachText = (l: (string | number | undefined)[]) => l.some(Boolean) ? l.map(x => x || 0).join('~') : ''
export const readEach = (s: string) => s.split('~').map(x => x === '0' ? '' : x)

// pickQuery is what the booking page is opened with; more: one more guest joins.
export function pickQuery(p: BookPick, more = false): Record<string, string> {
  const q: Record<string, string> = {}
  if (p.lines.length) q.s = linesText(p.lines)
  if (p.staff) q.staff = String(p.staff)
  if (p.day) q.day = p.day
  if (p.day && p.time) q.t = p.time
  if (p.addr) { q.where = 'home'; q.addr = String(p.addr) }
  if (more && p.lines.length) q.more = '1'
  return q
}

// ---- the free times ----

// PersonSlot is the first time a person (0: anyone) could take a guest, "2027-01-02 17:15", '' for none
export interface PersonSlot { guest: number; id: number; next: string }
export const nextTimes = (l: PersonSlot[]) => new Map(l.map(p => [p.guest + '.' + p.id, p.next]))

// partsOf puts a day's times under 上午、下午、晚上 (and the hours before six,
// for a store open all night)
export type DayPart = 'night' | 'am' | 'pm' | 'eve'
export function partsOf(times: string[]): { part: DayPart; times: string[] }[] {
  const of = (x: string): DayPart => x < '06:00' ? 'night' : x < '12:00' ? 'am' : x < '18:00' ? 'pm' : 'eve'
  return (['night', 'am', 'pm', 'eve'] as const).map(part => ({ part, times: times.filter(x => of(x) === part) })).filter(p => p.times.length)
}
// few: so few times left that day that the page says so in red
export const few = (n: number) => n > 0 && n <= 3

// ---- how far ----

// metres between two points on the ground
export function metres(a: { lat: number; lng: number }, b: { lat: number; lng: number }): number {
  const rad = Math.PI / 180, dLat = (b.lat - a.lat) * rad, dLng = (b.lng - a.lng) * rad
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(a.lat * rad) * Math.cos(b.lat * rad) * Math.sin(dLng / 2) ** 2
  return 2 * 6371000 * Math.asin(Math.sqrt(h))
}
