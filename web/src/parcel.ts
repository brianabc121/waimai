// Parcels (集运, docs/PARCEL_DESIGN.md): what the pages of the store and of
// the customer share: the shapes the server answers, the store's path, and
// the words of statuses, steps, goods and problems. The server works out
// every price (pricing.Freight); the pages only show it.
import { has, pick, t } from './i18n'
import { currentRole, session } from './session'
import { staffPhoto } from './staffPhoto'
import type { StoredBalance } from './stored'
import type { AppliedCoupon, CouponChoice, PayChannel, ReviewSummary, Totals } from './types'
import './views/parcel/parcelStrings'
import './views/parcel/parcelMarket'
import './views/parcel/parcelAftersale'
import './views/parcel/parcelTools'
import './views/parcel/parcelMore'

export interface Tier { upto_g: number; per_kg: number }
export interface LinePlan {
  calc: 'first_extra' | 'tiers' | 'volume' | ''; divisor: number; step_g: number; min_g: number
  first_g: number; first_price: number; extra_g: number; extra_price: number; tiers: Tier[]
  cbm_price: number; min_cc: number; over_g: number; over_cm: number; over_fee: number; max_g: number; max_cm: number
}
export interface Box { weight_g: number; l: number; w: number; h: number }
export interface BoxCharge { cc: number; volume_g: number; charge_g: number; over: boolean; too_big: boolean }
export interface FreightResult { boxes: BoxCharge[]; charge_g: number; cc: number; tier?: number; freight: number; over_boxes: number; surcharge: number; too_big: boolean }
export interface FreightTrial extends FreightResult { dips: number[] }

export interface ParcelSettings { free_days: number; per_day: number; max_days: number; quote_days: number; cny_rate: number; cod: boolean; min_parcels: number; min_weight_g: number
  // after sale (§4.9, §5.7): a problem nobody decided on is dispose(d) or ship(ped); sending one back costs return_fee a parcel; claims within claim_days
  problem_default: 'dispose' | 'ship'; return_fee: number; claim_days: number
  // labels (§19): the paper (width x height, mm) and whether the customer's name is printed
  label_size: string; label_name: boolean
  // member levels (会员等级价, JY13): up to three, each with its share of the freight (9700 = 97%)
  levels: ParcelLevel[] }
export interface ParcelLevel { no: number; name: string; rate_bp: number }
// 9700 → "97", 9750 → "97.5", 9000 → "9": the Chinese way of saying a discount (97折)
export const levelRate = (bp: number) => bp % 1000 === 0 ? String(bp / 1000) : String(bp / 100)
export const levelText = (l: ParcelLevel) => t('jy.lv.badge', { name: l.name, rate: levelRate(l.rate_bp), off: String((10000 - l.rate_bp) / 100) })
export interface ParcelWarehouse { id: number; name: string; contact: string; phone: string; phone_ext?: string; region: string; address: string; postcode: string; timezone: string; active: boolean; sort: number }
export interface ParcelLine {
  id: number; warehouse_id: number; warehouse_name: string; name: string; name_en: string; mode: string
  days_min: number; days_max: number; depart_days: number[]; cutoff_days: number; cutoff_time: string; tax_included: boolean
  customs: string; needs_id: boolean; goods: string[]; plan: LinePlan; fixed_fee: number; fixed_name: string
  insure_bp: number; insure_min: number; lost_times: number; active: boolean; sort: number; version: number; dips: number[]
  // what customers see (§4.1, §4.2): the real times, the next departure, a few reference prices
  stats?: LineStats; next?: Departure; refs?: LineRef[]
}
// LineStats: shipments of the last 90 days; median days and on time (%) only from 20 shipments
export interface LineStats { count: number; median?: number; on_time?: number }
export interface Departure { on: string; pay_by: string }
export interface LineRef { g?: number; cc?: number; total: number }
export interface ParcelRuleItem { name: string; name_en?: string; note: string; note_en?: string; goods?: string }
export interface ParcelRuleSet { ban: ParcelRuleItem[]; limit: ParcelRuleItem[]; store: ParcelRuleItem[] }
export interface ParcelRule { id: number; country_code: string; kind: 'ban' | 'limit'; goods: string; name: string; name_en: string; note: string; note_en: string; sort: number; active: boolean }
export interface StoreParcelRule { id: number; name: string; note: string; sort: number }
export interface ShipPoint { name: string; address: string; hours: string; distance_m: number | null }
// with the whole estimate (LineQuote): the price and how the box was counted, as on the store's own page
export interface ShipOffer extends LineQuote {
  slug: string; store: string; logo: string; currency: string; rating: number; reviews: number; checked: boolean; new: boolean; shipped_90: number
  line: ParcelLine
  // from: a line by volume and no size given: total is the line's least, not an estimate of this parcel
  from?: boolean
  door: { fee_from: number } | null; covers?: boolean; point: ShipPoint | null
}
// modes: what each way of sending offers, before one is picked; price: the least any of its lines costs, none when nothing can be estimated
export interface ShipMode { mode: string; lines: number; days_min: number; days_max: number; price?: number; currency?: string }
export interface ShipList extends QuotedBox { country: string; offers: ShipOffer[]; rules: ParcelRuleSet; modes: ShipMode[]; countries: { code: string; stores: number }[] }
export interface ParcelExtra { id: number; name: string; name_en: string; price: number; per: 'order' | 'box' | 'parcel'; line_ids: number[]; active: boolean; sort: number }
export interface ParcelPoint { id: number; name: string; address: string; lat: number | null; lng: number | null; hours: string; phone: string; phone_ext?: string; keep_days: number; active: boolean; sort: number }

// phone: the number with its extension after it, as written at the seller's
export interface ParcelAddress { warehouse_id: number; name: string; contact: string; phone: string; phone_ext?: string; region: string; address: string; postcode: string; full: string }
export interface ParcelMe { mark: string; no: number; cod: boolean; addresses: ParcelAddress[]; level: ParcelLevel | null }
export interface ParcelStoreInfo {
  slug: string; name: string; currency: string; free_days: number; per_day: number; max_days: number; quote_days: number
  insurable: boolean; min_parcels: number; min_weight_g: number; lines: ParcelLine[]; extras: ParcelExtra[]; points: ParcelPoint[]; me: ParcelMe | null
  problem_default?: 'dispose' | 'ship'; return_fee?: number; claim_days?: number
  // the store's page (§4.2): checked by the platform, what may not be sent, shipments of 90 days, the door, the reviews
  checked?: boolean; rules?: ParcelRuleSet; shipped_90?: number; door?: { fee_from: number } | null; reviews?: ReviewSummary | null
}
export interface ParcelPhotoRef { id: number; kind: string }
export interface ParcelView {
  id: number; warehouse_id: number; warehouse_name: string; courier: string; tracking: string; status: string; problem: string; problem_note: string
  goods: string; goods_en: string; qty: number; goods_type: string; value_cny: number; note: string; want_photo: boolean
  forecast_at: string | null; stored_at: string | null; weight_g: number | null; l: number | null; w: number | null; h: number | null
  days: number | null; free_left: number | null; shipment_id: number | null; shipment_no: string; photos: ParcelPhotoRef[]
  shelf?: string; member_id?: number; mark?: string; customer_name?: string; customer_phone?: string; claim_mark?: string; claim_at?: string
  // a photo kept on a partner warehouse's own site (imported, 第四批)
  photo_link?: string
  // a problem parcel: when the store's default comes if nobody decides (§4.9)
  decide_by?: string
}
export interface ParcelMine { store: ParcelStoreInfo; parcels: ParcelView[] }
// no photos: the outside of a parcel mostly shows its label (SEC-4)
export interface UnknownParcel { id: number; stored_at: string; courier: string; last4: string; weight_g: number; claimed: boolean }
// a store's lines priced for a parcel the customer describes on its page (GET /stores/:slug/parcel/quote)
// volume_g: the box's volume weight on the line; by: which of the two weights counts ("volume", "weight"); least: the line's least raised it
export interface LineQuote { line_id: number; charge_g: number; cc?: number; box_cc?: number; volume_g?: number; by?: string; least?: boolean
  freight: number; fixed: number; total: number; too_big?: boolean }
// sized: the customer gave the three sides (without them a line by volume has no estimate of the parcel); weight_g, l, w, h, cc: the box as priced
export interface QuotedBox { assumed: boolean; sized: boolean; weight_g: number; l?: number; w?: number; h?: number; cc?: number }
export interface StoreQuote extends QuotedBox { quotes: LineQuote[] }
export interface ParcelEstimate { line_id: number; charge_g: number; freight: number; surcharge: number; fixed: number; storage: number; total: number; takes: boolean; problem?: string }
export interface ParcelStoreBrief { slug: string; name: string; mark: string; counts: Record<string, number>; shipments: number }
export interface ForecastInput { tracking: string; courier: string; goods: string; qty: number; goods_type: string; value_cny: number; note: string; want_photo: boolean }

export interface LineSnap { line_id: number; version: number; name: string; name_en: string; mode: string; days_min: number; days_max: number; tax_included: boolean
  customs: string; plan: LinePlan; fixed_fee: number; fixed_name: string; insure_bp: number; insure_min: number; lost_times: number }
export interface PickedExtra { id: number; name: string; name_en: string; price: number; per: string; done: boolean }
export interface ParcelBox { id: number; no: number; code: string; weight_g: number; l: number; w: number; h: number; volume_g: number; charge_g: number; over: boolean
  loaded_at: string | null; arrived_at: string | null; shelf?: string; photos: number[] }
export interface ParcelEvent { node: string; at: string; note: string }
export interface ParcelPayClaim { channel_id: number; method: string; ref: string; amount: number; at: string }
// ParcelInfo is a parcel order's shipment (order.parcel).
export interface ParcelInfo {
  // kind return: a parcel going back to its seller (退回卖家, no line, no boxes)
  kind: 'ship' | 'return'; return_to: ReturnTo | null; return_courier: string; return_tracking: string
  status: 'requested' | 'quoted' | 'ready' | 'departed' | 'arrived' | 'returned' | 'cancelled'; expired: boolean; mark: string; line_id: number
  line: LineSnap | null; point: ParcelPoint | null; extras: PickedExtra[]; insure: boolean; declared_cny: number; note: string
  requested_at: string; storage_to: string; quoted_at: string | null; quote_until: string | null; committed_at: string | null
  pay_claim: ParcelPayClaim | null; packed_at: string | null; departed_at: string | null; arrived_at: string | null
  batch_id: number; batch_no: string; pickup_code: string; last_mile: string; last_mile_url: string
  // the last mile's courier through 17TRACK (§20): its status (rejected: cannot be followed), its steps newest first
  track_status: string; track_events: TrackEvent[]; track_checked_at: string | null
  boxes: ParcelBox[]; parcels: ParcelView[]; events: ParcelEvent[]; cod: boolean
  // the claim being handled or paid, else the last decided; claim_open: one may be asked for now
  claim: ParcelClaim | null; claim_open: boolean
  // the receiver's ID was given (read apart by the store), or deleted
  has_id: boolean; id_deleted: boolean
  // the store's member (the store only); the number of their member level now (0: none)
  member_id?: number; level: number
}
export interface TrackEvent { at: string; text: string; place?: string }
// a courier's status from 17TRACK in words, or the code itself
export const trackStatusText = (s: string) => has('jy.tr.s.' + s) ? t('jy.tr.s.' + s) : s
export interface ReturnTo { name: string; phone: string; address: string }
export interface ReceiverID { name: string; no: string }
// ParcelClaim is a claim (理赔, §5.7): suggested by JY12, paid into the balance or outside the system, or refused
export interface ParcelClaim {
  id: number; order_id: number; public_no: string; kind: 'lost' | 'damaged' | 'missing'; parcel_ids: number[]; note: string; asked: number
  suggested: number; suggest_calc: { insured: boolean; declared_cny: number; cny_rate: number; declared: number; freight: number; times: number }
  currency: string; status: 'open' | 'paid' | 'refused' | 'withdrawn'; amount: number; method: '' | 'balance' | 'offline'; offline_way: string
  reason: string; revoked: number; created_at: string; decided_at: string | null; photos: ParcelPhotoRef[]
  customer_name?: string; customer_phone?: string; mark?: string; can_balance: boolean
}
// the platform's watch of its parcel stores (§6.3)
export interface WatchLine { id: number; name: string; days_max: number; count: number; median: number; on_time: number; active: boolean }
export interface ParcelWatchRow {
  branch_id: number; name: string; country: string; currency: string; checked: boolean; balances: number; stored: number; long_stored: number
  problems: number; stale_claims: number; stale_asks: number; stale_returns: number; shipped: number; lost: number
  slow_lines: WatchLine[]; flags: string[]; noted: string | null
}
export interface ParcelCheckout { totals: Totals; coupons: CouponChoice[]; applied: AppliedCoupon[]; balance: StoredBalance; cod: boolean; channels: PayChannel[] }

export interface BatchOrder { order_id: number; public_no: string; mark: string; name: string; how: string; boxes: ParcelBox[] }
export interface ParcelBatch {
  id: number; line_id: number; line_name: string; no: string; depart_on: string; carrier: string; status: 'loading' | 'departed' | 'arrived'
  created_at: string; departed_at: string | null; arrived_at: string | null; shipments: number; boxes: number; loaded: number; arrived: number
  orders?: BatchOrder[]; events?: ParcelEvent[]
}
export interface MarkHint { member_id: number; mark: string; name: string; phone4: string }
// AI read an unclaimed parcel's label (§20): what it copied, the members it may be (why: mark, phone, name), or why it could not
export interface LabelRead { kind: 'label' | 'not_label' | 'unreadable'; name: string; phone: string; mark: string; tracking: string; courier: string; model?: string }
export interface LabelResult { photo_id: number; read: LabelRead | null; matches: (MarkHint & { why: string[] })[]; failed?: 'off' | 'limit' | 'service' | 'refused' }

// the store's parcel API
export const parcelBase = () => `/merchant/branches/${session.branchId}/parcel`
// the one warehouse someone from the warehouse post is kept to (合作仓账号, 第四批), 0: any
export const myWarehouse = () => {
  const r = currentRole()
  return r?.role === 'staff' ? r.posts.find(p => p.kind === 'warehouse')?.warehouse_id ?? 0 : 0
}
// a photo of a parcel or a box, for the store or for its customer: its small
// copy, or (full) the photo itself
export const parcelPhoto = (id: number, full = false) => staffPhoto(`${parcelBase()}/photos/${id}`, full)
export const myPhoto = (id: number, full = false) => `/api/v1/me/parcel-photos/${id}${full ? '' : '?small=1'}`

export const GOODS = ['general', 'battery', 'liquid', 'powder', 'food', 'bulky', 'brand', 'medicine'] as const
export const PROBLEMS = ['banned', 'damaged', 'missing', 'mismatch', 'confirm'] as const
export const MODES = ['air', 'sea', 'land', 'express'] as const
export const NODES = ['flight', 'sailed', 'port', 'customs', 'cleared', 'dest', 'note'] as const

// kg is a weight in grams as kilograms: 1,250 g → "1.25 kg"
export const kg = (g: number | null | undefined) => g == null ? '—' : `${(g / 1000).toLocaleString(undefined, { maximumFractionDigits: 2 })} kg`
export const sides = (x: { l: number | null; w: number | null; h: number | null }) => x.l ? `${x.l}×${x.w}×${x.h} cm` : ''
export const cbm = (cc: number) => `${(cc / 1_000_000).toLocaleString(undefined, { maximumFractionDigits: 3 })} m³`
export const lineName = (l: { name: string; name_en: string } | null | undefined) => l ? pick(l.name, l.name_en || l.name) : ''
export const extraName = (x: { name: string; name_en: string }) => pick(x.name, x.name_en || x.name)
export const goodsText = (g: string) => g ? t('jy.g.' + g) : ''
export const parcelStateText = (p: ParcelView) => p.status === 'problem' && p.problem ? t('jy.pb.' + p.problem) : t('jy.ps.' + p.status)
export const shipStateText = (s: string) => t('jy.ss.' + s)
// a step's name; going out for delivery and cancelling are steps too
export const nodeText = (n: string) => n === 'delivering' ? t('jy.c.o.h.delivering') : n === 'cancelled' ? t('jy.ss.cancelled') : t('jy.node.' + n)
export const perText = (per: string) => t('jy.per.' + per)
export const days = (l: { days_min: number; days_max: number }) => l.days_min === l.days_max ? t('jy.days_n', { n: l.days_min }) : t('jy.days', { a: l.days_min, b: l.days_max })
// the days of the week a line leaves on
export const departText = (d: number[]) => d.length ? d.map(x => t('jy.wd.' + x)).join(' ') : t('jy.depart_any')
export const pillTone = (s: string) => s === 'problem' || s === 'cancelled' ? 'bad' : s === 'stored' || s === 'ready' || s === 'arrived' ? 'ok' : s === 'forecast' || s === 'quoted' || s === 'requested' ? 'warn' : ''

// the steps a shipment has been through, for its track (§4.8): what the
// server wrote down, and the times it keeps for a step it did not write
export function trackOf(p: ParcelInfo): { node: string; at: string; note: string }[] {
  // asking to send a parcel back is its own step, not asking to pack
  const out = p.events.map(e => e.node === 'requested' && e.note === 'return' ? { node: 'return_asked', at: e.at, note: '' }
    : { node: e.node, at: e.at, note: trackNote(e.node, e.note) })
  const add = (node: string, at: string | null | undefined, note = '', also = '') => {
    if (at && !out.some(e => e.node === node || e.node === also)) out.push({ node, at, note })
  }
  add('requested', p.requested_at, '', 'return_asked')
  add('packed', p.packed_at)
  add('paid', p.committed_at)
  add('departed', p.departed_at)
  add('arrived', p.arrived_at, '', 'at_point')
  for (const e of out) if (e.node === 'departed' && !e.note && p.batch_no) e.note = t('jy.o.batch', { no: p.batch_no })
  return out.sort((a, b) => a.at.localeCompare(b.at))
}

// trackNote is a step's note in words: the server writes a few as codes
function trackNote(node: string, note: string): string {
  if (node === 'packed' && /^\d+$/.test(note)) return t('jy.boxes_n', { n: Number(note) })
  if (node === 'paid') return note === 'cod' ? t('jy.c.o.cod') : ''
  if (node === 'cancelled' && (note === 'cancelled' || note === 'customer_cancelled')) return ''
  if (note === 'requoted') return t('jy.o.requote')
  if (note === 'transfer_not_seen') return t('jy.o.claim_no')
  if (note.startsWith('line:')) return `${t('jy.o.change_line')} · ${note.slice(5)}`
  if (node === 'claim') return note.startsWith('asked:') ? `${t('jy.cl.ask')} · ${t('jy.cl.k.' + note.slice(6))}` : has('jy.cl.s.' + note) ? t('jy.cl.s.' + note) : note
  return note
}

// statsText is a line's real times: "中位 8 天 · 准时 92%", or "新线路" under 20 shipments
export const statsText = (s: LineStats | undefined) => s?.median != null ? t('jy.st.median', { n: Math.round(s.median * 10) / 10, pct: s.on_time ?? 0 }) : t('jy.st.new')
// departDay, payBy: the day a departure leaves and the time to pay by, on the
// warehouse's clock as the server wrote it; whose clock that is, is said
// only to a reader whose own shows another time (docs/MALL_LISTS_DESIGN.md §4.3)
const weekdayOf = (ymd: string) => t('jy.wd.' + new Date(ymd.slice(0, 10) + 'T00:00:00Z').getUTCDay())
export const departDay = (d: Departure) => weekdayOf(d.on)
export function payBy(d: Departure): string {
  const zone = /([+-])(\d\d):(\d\d)$/.exec(d.pay_by)
  const there = zone ? (zone[1] === '-' ? -1 : 1) * (Number(zone[2]) * 60 + Number(zone[3])) : 0
  const same = -new Date(d.pay_by).getTimezoneOffset() === there
  return `${weekdayOf(d.pay_by)} ${d.pay_by.slice(11, 16)}${same ? '' : there === 480 ? t('jy.st.beijing') : ` (UTC${zone?.[0] ?? ''})`}`
}
// paid: a text with such a time in it; after a full-width bracket there is no space ("周一 18:00（北京时间）前付款")
export const paid = (key: string, args: Record<string, string>) => t(key, args).replace('） ', '）')
// nextText: "周二出发，周一 18:00 前付款"
export const nextText = (d: Departure | undefined): string => d ? paid('jy.st.next', { on: departDay(d), by: payBy(d) }) : ''
// tierText: "≤10 kg ₱95/kg · ≤30 kg ₱85/kg · >30 kg ₱75/kg"
export const tierText = (tiers: Tier[], m: (v: number) => string) =>
  tiers.map((x, i) => `${x.upto_g ? '≤' + kg(x.upto_g) : '>' + kg(tiers[i - 1]?.upto_g ?? 0)} ${m(x.per_kg)}/kg`).join(' · ')
// planHead is a line's price list in one go: the first weight, the cheapest tier, or by volume
export function planHead(p: LinePlan, m: (v: number) => string): string {
  if (p.calc === 'first_extra') return t('jy.h.first', { price: m(p.first_price), kg: kg(p.first_g) })
  if (p.calc === 'tiers') return t('jy.h.per_kg_from', { price: m(Math.min(...p.tiers.map(x => x.per_kg))) })
  return `${m(p.cbm_price)}/m³`
}
// planText is the whole price list in a line, for a computer's table
export function planText(p: LinePlan, m: (v: number) => string): string {
  const out = [planHead(p, m)]
  if (p.calc === 'first_extra') out.push(t('jy.h.extra', { kg: kg(p.extra_g), price: m(p.extra_price) }))
  else if (p.calc === 'tiers') {
    out.length = 0
    if (p.min_g) out.push(t('jy.h.min', { kg: kg(p.min_g) }))
    out.push(tierText(p.tiers, m))
  } else if (p.min_cc) out.push(t('jy.h.min', { kg: cbm(p.min_cc) }))
  return out.join(' · ')
}
// refLabel: a reference price's box, "2 kg" or "0.5 m³"
export const refLabel = (r: LineRef) => r.cc ? cbm(r.cc) : kg(r.g)
export const ruleName = (r: ParcelRuleItem) => pick(r.name, r.name_en || r.name)
export const ruleNote = (r: ParcelRuleItem) => pick(r.note, r.note_en || r.note)
// distance in metres, as "1.2 km" or "800 m"
export const distText = (m: number | null | undefined) => m == null ? '' : m < 1000 ? `${m} m` : `${(m / 1000).toFixed(1)} km`

// parcelErr is a refusal of the server in the reader's language where we have its words
export function parcelErr(e: unknown): string {
  const x = e as { code?: string; message?: string }
  if (x.code && has('jy.err.' + x.code)) return t('jy.err.' + x.code)
  return x.message ?? String(e)
}

// emptyPlan is a line's prices before anything is filled in
export const emptyPlan = (): LinePlan => ({ calc: 'first_extra', divisor: 6000, step_g: 500, min_g: 0, first_g: 1000, first_price: 0, extra_g: 500, extra_price: 0,
  tiers: [], cbm_price: 0, min_cc: 0, over_g: 0, over_cm: 0, over_fee: 0, max_g: 0, max_cm: 0 })
