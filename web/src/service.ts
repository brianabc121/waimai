// Service orders and bookings (docs/BOOKING_DESIGN.md, docs/SERVICE_DESIGN.md,
// docs/ORDER_KIND_DESIGN.md): the shapes the server sends, and small helpers
// the back office, the customer's booking pages and the workbench share.
// Every amount comes from the server; nothing here works out money.
import type { AppliedCoupon, CouponChoice, Item, LineOption, Order, OrderItem, Totals } from './types'
import { pick, t } from './i18n'
import './views/service/svcStrings'

export type Span = [number, number]
export interface StaffLevel { id: number; name: string; name_en: string; sort: number }
export interface ServiceStaff {
  id: number; user_id: number | null; user_name?: string; name: string; photo: string; level_id: number | null; level_name: string
  bio: string; tags: string[]; gender: '' | 'f' | 'm'; online: boolean; color: string; sort: number; active: boolean
  // the hours of each day of the week, Sunday first
  week: Span[][]
}
export interface Resource { id: number; kind_id: number; name: string; fee: number | null; online: boolean; active: boolean; color: string; sort: number }
export interface ResourceKind { id: number; name: string; name_en: string; capacity: number; tidy_min: number; fee: number; sort: number; resources: Resource[] }
export interface BookingSettings {
  confirm: boolean; slot_min: number; lead_min: number; ahead_days: number; change_min: number; max_future: number; no_shows: number
  staff_word: string; staff_word_en: string; chosen_fee: number; gender_pick: boolean; room_pick: boolean; notice: string; remind_off: boolean
}
export interface ServiceIndustry { key: string; staff_word: string; gender_pick: boolean; room_pick: boolean; rooms: boolean; levels: string[]; room_kinds: string[]; services: string[] }
export interface BookingSetup { settings: BookingSettings; service_fee: boolean; industry: ServiceIndustry | null }

// what a store's booking pages read
export interface PublicStaff { id: number; name: string; photo: string; level_id: number | null; level_name: string; bio: string; tags: string[]; gender?: '' | 'f' | 'm' }
export interface PublicRoom { id: number; name: string; name_en: string; capacity: number; fee: number }
export interface StoreBooking {
  staff_word: string; timezone: string; staff: PublicStaff[]; levels: StaffLevel[]; room_kinds: PublicRoom[]
  settings: { confirm: boolean; slot_min: number; lead_min: number; ahead_days: number; change_min: number; chosen_fee: number; gender_pick: boolean; room_pick: boolean; notice: string }
}
export interface SlotDay { day: string; times: string[]; full: boolean }
export interface ServiceLineInput {
  guest: number; guest_name?: string; item_id: number; option_ids: number[]; note_tag_ids?: number[]; note?: string
  // 0 = anyone; gender narrows anyone (f, m); a kind of room, or a room (staff only)
  staff_id: number; staff2_id?: number; gender?: '' | 'f' | 'm'; room_kind_id?: number; resource_id?: number
}
export interface EstimateLine {
  kind: 'service' | 'fee' | 'goods'; item_id: number; name: string; name_en: string; name_tr?: string; options: LineOption[]
  unit_price: number; line_total: number; guest: number; staff_id: number; staff_name: string; chosen: boolean; room: string
  starts_at: string; ends_at: string
}
export interface BookingEstimate {
  start: string; end: string; lines: EstimateLine[]; totals: Totals; status: 'booked' | 'pending'; notice: string
  dish_discounts: { promotion_id: number; name: string; name_en: string; amount: number }[]; change: { minutes: number }
}
export interface BookedOrder { order_id: number; public_no: string; access_token: string; status: string }

// the back office
export interface ServiceDay { day: string; timezone: string; orders: Order[]; counts: Record<string, number>; waiting: number }
export interface BoardStaff { id: number; name: string; photo: string; level_name: string; color: string; gender: string; online: boolean; hours: Span[]; note: string; own: boolean }
export interface BoardBusy { id: number; staff_id: number | null; resource_id: number | null; from: string; to: string; kind: 'do' | 'stay' | 'tidy' | 'lock'; order_id: number | null; line_id: number | null; forced: boolean; note: string }
export interface ServiceBoard { day: string; timezone: string; open: Span[]; staff: BoardStaff[]; rooms: ResourceKind[]; busy: BoardBusy[]; orders: Order[]; staff_word: string }
export interface MyServiceDay { day: string; staff_ids: number[]; orders: Order[] }
export interface ServiceCheckout { totals: Totals; coupons: CouponChoice[]; applied: AppliedCoupon[] }

export const SVC_STATUSES = ['pending', 'booked', 'arrived', 'in_service', 'to_pay', 'done', 'cancelled', 'no_show'] as const
export type SvcStatus = typeof SVC_STATUSES[number]
// the tone of a status pill (office.css ox-pill)
export const svcTone = (s: string) => ({ pending: 'warn', booked: 'info', arrived: 'ok', in_service: 'brand', to_pay: 'warn', done: '', cancelled: 'bad', no_show: 'bad' } as Record<string, string>)[s] ?? ''
export const svcStatusText = (s: string) => t('bk.st.' + s)
export const closedSvc = (s: string) => s === 'cancelled' || s === 'no_show'

// ---- time ----

// The parts of an instant on a store's clock.
function parts(d: Date, tz: string) {
  const f = new Intl.DateTimeFormat('en-US', { timeZone: tz || undefined, hourCycle: 'h23', year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', weekday: 'short' })
  const o: Record<string, string> = {}
  for (const p of f.formatToParts(d)) o[p.type] = p.value
  return { day: `${o.year}-${o.month}-${o.day}`, hm: `${o.hour === '24' ? '00' : o.hour}:${o.minute}`, weekday: o.weekday }
}
// hm is an instant's time on the store's clock, "15:30".
export const hm = (iso: string | null | undefined, tz: string) => iso ? parts(new Date(iso), tz).hm : ''
// dayOf is an instant's day on the store's clock, "2026-12-04".
export const dayOf = (iso: string | Date, tz: string) => parts(typeof iso === 'string' ? new Date(iso) : iso, tz).day
export const todayIn = (tz: string) => parts(new Date(), tz).day
// minOfDay is an instant's minutes from midnight on the store's clock.
export function minOfDay(iso: string, tz: string) { const [h, m] = hm(iso, tz).split(':').map(Number); return h * 60 + m }
// atZone is the instant of a day and a time on the store's clock, as the server reads it.
export function atZone(day: string, time: string, tz: string): string {
  const [y, mo, d] = day.split('-').map(Number), [h, mi] = time.split(':').map(Number)
  const guess = Date.UTC(y, mo - 1, d, h, mi)
  // what the store's clock shows at the guess, and how far that is off
  let at = guess
  for (let i = 0; i < 2; i++) {
    const p = parts(new Date(at), tz)
    const [py, pmo, pd] = p.day.split('-').map(Number), [ph, pmi] = p.hm.split(':').map(Number)
    at += guess - Date.UTC(py, pmo - 1, pd, ph, pmi)
  }
  return new Date(at).toISOString()
}
// addDays is a day n days on.
export function addDays(day: string, n: number) {
  const [y, m, d] = day.split('-').map(Number)
  return new Date(Date.UTC(y, m - 1, d + n)).toISOString().slice(0, 10)
}
// dayLabel is "12月4日 周五" in the page's language.
export function dayLabel(day: string) {
  const [y, m, d] = day.split('-').map(Number)
  const dt = new Date(Date.UTC(y, m - 1, d, 12))
  return dt.toLocaleDateString(undefined, { timeZone: 'UTC', month: 'short', day: 'numeric', weekday: 'short' })
}
export const spanText = (s: Span) => `${clockOf(s[0])}–${clockOf(s[1])}`
export const clockOf = (m: number) => `${String(Math.floor(m / 60) % 24 + (m === 1440 ? 24 : 0)).padStart(2, '0')}:${String(m % 60).padStart(2, '0')}`
// parseSpans reads "10:00-14:00, 15:00-19:00" (an empty text is a day off).
export function parseSpans(s: string): Span[] | null {
  const out: Span[] = []
  for (const part of s.split(/[,，;；\s]+/).filter(Boolean)) {
    const m = /^(\d{1,2})[:：.]?(\d{2})?[-–~至到](\d{1,2})[:：.]?(\d{2})?$/.exec(part)
    if (!m) return null
    const a = +m[1] * 60 + +(m[2] ?? 0), b = +m[3] * 60 + +(m[4] ?? 0)
    if (a >= b || b > 1440) return null
    out.push([a, b])
  }
  return out
}

// ---- lines ----

export const serviceLines = (o: Order) => o.items.filter(i => i.line_kind === 'service' && i.prep_status !== 'cancelled')
export const feeLines = (o: Order) => o.items.filter(i => i.line_kind === 'fee' && i.prep_status !== 'cancelled')
export const goodsLines = (o: Order) => o.items.filter(i => (i.line_kind ?? 'goods') === 'goods' && i.prep_status !== 'cancelled')
// the specs and add-ons of a line, without what the store adds itself
export const optText = (it: OrderItem | EstimateLine) => it.options.filter(x => !x.system).map(x => pick(x.name, x.name_en)).join(' · ')
// people serving an order, in order, each once
export const staffOf = (o: Order) => [...new Set(serviceLines(o).map(i => i.svc?.staff_name).filter(Boolean) as string[])]
export const lineName = (it: { name: string; name_en: string; name_tr?: string }) => it.name_tr || pick(it.name, it.name_en)
// 指定 / 店里安排
export const chosenText = (chosen: boolean) => t(chosen ? 'bk.chosen' : 'bk.store_pick')

// ---- choosing a service ----

// presetOptions are the choices a service starts with: the ones marked to
// start with, else the first of each group that needs one.
export function presetOptions(it: Item): number[] {
  const out: number[] = []
  for (const g of it.groups) {
    const pre = g.options.filter(o => o.preset && !o.sold_out).map(o => o.id)
    if (pre.length) out.push(...pre.slice(0, g.max_select || pre.length))
    else if (g.min_select > 0) { const first = g.options.find(o => !o.sold_out); if (first) out.push(first.id) }
  }
  return out
}
// toggleOption picks or drops a choice: a group of one choice swaps it.
export function toggleOption(it: Item, ids: number[], groupId: number, optId: number): number[] {
  const g = it.groups.find(x => x.id === groupId)
  if (!g) return ids
  const mine = new Set(g.options.map(o => o.id))
  if (ids.includes(optId)) {
    const left = ids.filter(x => x !== optId)
    return left.filter(x => mine.has(x)).length < g.min_select ? ids : left
  }
  if (g.max_select === 1) return [...ids.filter(x => !mine.has(x)), optId]
  if (g.max_select && ids.filter(x => mine.has(x)).length >= g.max_select) return ids
  return [...ids, optId]
}
// minutes a guest is served with the choices (the store adds tidying)
export function serviceMinutes(it: Item, ids: number[]) {
  const s = it.service
  if (!s) return 0
  const extra = it.groups.flatMap(g => g.options).filter(o => ids.includes(o.id)).reduce((n, o) => n + (o.extra_min ?? 0), 0)
  return s.dur_do + s.dur_wait + s.dur_do2 + extra
}
// canServe says whether a person does the service (everyone when nobody is named)
export const canServe = (it: Item, staffId: number) => !it.service?.staff_ids.length || it.service.staff_ids.includes(staffId)
// listPrice is the price a person's level asks for the service, as the menu
// lists it (the bill comes from the server).
export function listPrice(it: Item, levelId: number | null | undefined) {
  return it.service?.level_prices.find(l => l.level_id === levelId)?.price ?? it.price
}
