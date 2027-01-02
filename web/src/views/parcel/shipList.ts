// 寄快递's comparison (docs/MALL_LISTS_DESIGN.md §4–§6): what is asked, as
// the page's address says it; one card a store; which line is the cheapest
// and which the quickest; and how a price was counted. Every number is the
// server's (ShipCompare): nothing here works out money or a weight (LB1), it
// compares and picks. No imports that run, so node runs the tests on it
// (web/tests/shiplist.test.mjs).
import type { ShipOffer } from '../../parcel'
import { MAX_KG, MAX_SIDE, WEIGHTS } from './parcelPick.ts'

// ---- what is asked ----

export const SHIP_GOODS = ['general', 'battery', 'liquid', 'food', 'bulky']
export const SHIP_SORTS = ['', 'price', 'days', 'rating']
export const SHIP_ONLY = ['tax', 'door', 'pickup'] as const
// the page opens with 5 kg, as a store's own page does (Q4)
export const SHIP_KG = '5'

// ParcelBox is the parcel: kg always, the three sides in cm or none of them.
export interface ParcelBox { kg: string; l: string; w: string; h: string }
export interface ShipAsk extends ParcelBox { goods: string[]; mode: string; sort: string; tax: boolean; door: boolean; pickup: boolean }

type Query = Record<string, unknown>
const text = (q: Query, k: string) => typeof q[k] === 'string' ? (q[k] as string).trim() : ''
const num = (s: string, max: number) => Number(s) > 0 && Math.ceil(Number(s)) <= max ? String(Number(s)) : ''

// readBox: the parcel an address speaks of, null when it speaks of none. A
// link somebody changed by hand gives what of it can be priced.
export function readBox(q: Query): ParcelBox | null {
  const kg = num(text(q, 'kg'), MAX_KG), s = [num(text(q, 'l'), MAX_SIDE), num(text(q, 'w'), MAX_SIDE), num(text(q, 'h'), MAX_SIDE)]
  const sized = s.every(Boolean)
  if (!kg && !sized) return null
  return { kg: kg || SHIP_KG, l: sized ? s[0] : '', w: sized ? s[1] : '', h: sized ? s[2] : '' }
}
export const readGoods = (q: Query) => text(q, 'goods').split(',').filter((g, i, all) => SHIP_GOODS.includes(g) && all.indexOf(g) === i)

export function readAsk(q: Query): ShipAsk {
  const goods = readGoods(q), sort = text(q, 'sort'), mode = text(q, 'mode')
  return { ...(readBox(q) ?? { kg: SHIP_KG, l: '', w: '', h: '' }), goods: goods.length ? goods : ['general'],
    mode: /^[a-z]{1,12}$/.test(mode) ? mode : '', sort: SHIP_SORTS.includes(sort) ? sort : '',
    tax: q.tax === '1', door: q.door === '1', pickup: q.pickup === '1' }
}
// the parcel in an address, whole: for the server and for a store's page
export const boxQuery = (b: ParcelBox): Record<string, string> => b.l ? { kg: b.kg, l: b.l, w: b.w, h: b.h } : { kg: b.kg }
// askQuery: what is asked, for the address and the server alike
export function askQuery(a: ShipAsk): Record<string, string> {
  const q: Record<string, string> = { ...boxQuery(a), goods: a.goods.join(',') }
  if (a.mode) q.mode = a.mode
  if (a.sort) q.sort = a.sort
  for (const k of SHIP_ONLY) if (a[k]) q[k] = '1'
  return q
}
// storeQuery: a store's page opened with the same parcel, and the line tapped
export const storeQuery = (a: ShipAsk, line?: number): Record<string, string> =>
  ({ ...boxQuery(a), goods: a.goods.join(','), ...(line ? { line: String(line) } : {}) })
export const sameBox = (a: ParcelBox, b: ParcelBox) => a.kg === b.kg && a.l === b.l && a.w === b.w && a.h === b.h
// one of the weights a customer taps, and no size: nothing typed
export const tappedKg = (b: ParcelBox) => !b.l && WEIGHTS.includes(Number(b.kg) * 1000)

// Words run long outside Chinese and Japanese: what stands on one line there
// goes one under the other
export const longWords = (locale: string) => !/^(zh|ja)/.test(locale)
// a number with its unit, or a name, kept together in a right-to-left sentence
export const apart = (s: string, locale: string) => locale === 'ar' ? `\u2068${s}\u2069` : s

// ---- the list ----

// one store with its lines; a store stands where its best placed line does
export interface ShipGroup { slug: string; o: ShipOffer; lines: ShipOffer[] }
export function groupOffers(offers: ShipOffer[]): ShipGroup[] {
  const by = new Map<string, ShipGroup>()
  for (const o of offers) {
    const g = by.get(o.slug)
    if (g) g.lines.push(o)
    else by.set(o.slug, { slug: o.slug, o, lines: [o] })
  }
  return [...by.values()]
}

// ShipMarks: one line of the whole list is the cheapest, one the quickest (0:
// none). A cheapest line that leaves the duties to the customer may cost more
// in the end, so the cheapest is looked for among the lines with the duties
// in, and says so (taxOnly) when one without is cheaper (Q6). A line that
// only says from what price is no price to compare (LB8).
export interface ShipMarks { cheapest: number; taxOnly: boolean; fastest: number }
export function shipMarks(offers: ShipOffer[]): ShipMarks {
  const priced = offers.filter(o => !o.from && !o.too_big), taxed = priced.filter(o => o.line.tax_included)
  const out: ShipMarks = { cheapest: 0, taxOnly: false, fastest: 0 }
  if (taxed.length) {
    const low = Math.min(...taxed.map(o => o.total))
    out.taxOnly = priced.some(o => o.total < low)
    // the cheapest of what: there is a dearer one to compare with
    if ((out.taxOnly ? taxed : priced).some(o => o.total > low)) out.cheapest = taxed.find(o => o.total === low)!.line.id
    else out.taxOnly = false
  }
  // the fewest days at most, then at least, as on a store's own page (pickRows)
  const key = (o: ShipOffer) => o.line.days_max * 1000 + o.line.days_min
  const fast = Math.min(...priced.map(key))
  if (priced.some(o => key(o) > fast)) out.fastest = priced.find(o => key(o) === fast)!.line.id
  return out
}

// counted: what a price was counted as, when that is not the weight given
// (null): the volume weight, the line's least, a weight rounded up, or the
// volume. v is grams, or cubic centimetres for cc and cc_least.
export interface Counted { k: 'vol' | 'vol_up' | 'least' | 'up' | 'cc' | 'cc_least'; v: number }
export function counted(o: ShipOffer, weightG: number): Counted | null {
  if (o.from || o.too_big) return null
  if (o.line.plan.calc === 'volume') {
    const cc = o.cc ?? 0
    return cc ? { k: (o.box_cc ?? cc) < cc && cc === o.line.plan.min_cc ? 'cc_least' : 'cc', v: cc } : null
  }
  if (o.least) return { k: 'least', v: o.charge_g }
  if (o.by === 'volume') return { k: o.volume_g === o.charge_g ? 'vol' : 'vol_up', v: o.charge_g }
  return o.charge_g === weightG ? null : { k: 'up', v: o.charge_g }
}

// nextOf: the departure to pay for first among a store's lines, and whether
// every line that has one waits for the same payment time.
export function nextOf(lines: ShipOffer[]): { o: ShipOffer; all: boolean } | null {
  const at = (o: ShipOffer) => Date.parse(o.line.next!.pay_by)
  const of = lines.filter(o => o.line.next && !o.too_big)
  if (!of.length) return null
  const o = of.reduce((a, b) => at(b) < at(a) ? b : a)
  return { o, all: of.every(x => at(x) === at(o) && x.line.next!.on === o.line.next!.on) }
}
