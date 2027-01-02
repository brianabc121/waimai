// Service orders and bookings (docs/BOOKING_DESIGN.md, docs/SERVICE_DESIGN.md,
// docs/ORDER_KIND_DESIGN.md): the shapes the server sends, and small helpers
// the back office, the customer's booking pages and the workbench share.
// Every amount comes from the server; nothing here works out money.
import type { AppliedCoupon, CouponChoice, Item, LineOption, Order, OrderItem, Promotion, Totals } from './types'
import type { PackChoice } from './packs'
import { pick, t } from './i18n'
import './views/service/svcStrings'

export type Span = [number, number]
export interface StaffLevel { id: number; name: string; name_en: string; sort: number }
export interface ServiceStaff {
  id: number; user_id: number | null; user_name?: string; name: string; photo: string; level_id: number | null; level_name: string
  bio: string; tags: string[]; gender: '' | 'f' | 'm'; online: boolean; color: string; sort: number; active: boolean
  certs: string[]
  // the hours of each day of the week, Sunday first
  week: Span[][]
  // goes to homes (§5.9; needs an account to sign in with on the day)
  home_ok: boolean
}
export interface Resource { id: number; kind_id: number; name: string; fee: number | null; online: boolean; active: boolean; color: string; sort: number }
export interface ResourceKind { id: number; name: string; name_en: string; capacity: number; tidy_min: number; fee: number; sort: number; resources: Resource[]
  // tables charged by the time used (G6); null for rooms booked with a service
  timed: TimedPlan | null }
// how a kind of table is charged (G6): blocks of block_min minutes at price, peak_price when a
// block starts in peak hours; a last short block of at most grace_min is free; at least min_blocks
export interface PeakSpan { days: number[]; from: string; to: string }
export interface TimedPlan { block_min: number; price: number; peak_price: number; peaks: PeakSpan[]; grace_min: number; min_blocks: number; label: string; label_en: string }
export interface BookingSettings {
  confirm: boolean; slot_min: number; lead_min: number; ahead_days: number; change_min: number; max_future: number; no_shows: number
  staff_word: string; staff_word_en: string; chosen_fee: number; gender_pick: boolean; room_pick: boolean; notice: string; remind_off: boolean
  // who gets a guest nobody asked for (轮钟): free_longest, fewest_any, fixed, off; '' the industry's
  rotation: string; chosen_counts: boolean; minors_parent: boolean; expired_card: '' | 'block'
  // "time for your next visit" (docs/BOOKING_DESIGN.md §13): weeks after a visit, 0 never
  comeback_weeks: number
  // a late guest's table time starts at the booking ('') or on arrival
  timed_late: '' | 'arrival'
  // home visits (§5.9): minutes kept for the way before and after, how soon one can be booked
  home_trip: number; home_lead_min: number
  // classes (§5.11): the waitlist moves up until wait minutes before; a seat given up from late minutes
  // before is a late cancel; deduct takes a use of the guest's card for a late cancel or a miss
  class_wait_min: number; class_late_min: number; class_deduct: boolean
}
export interface ServiceIndustry { key: string; staff_word: string; gender_pick: boolean; room_pick: boolean; rooms: boolean; levels: string[]; room_kinds: string[]; services: string[]
  // the industry comes to homes (家政, 维修): a new store sells that way
  home?: boolean }
export interface BookingSetup { settings: BookingSettings; service_fee: boolean; industry: ServiceIndustry | null }

// what a store's booking pages read
export interface PublicStaff { id: number; name: string; photo: string; level_id: number | null; level_name: string; bio: string; tags: string[]; gender?: '' | 'f' | 'm'
  // 持证; stars once they have five reviews (0 before)
  certified: boolean; stars: number; reviews: number
  // goes to homes (§5.9)
  home_ok?: boolean }
export interface PublicRoom { id: number; name: string; name_en: string; capacity: number; fee: number }
export interface StoreBooking {
  staff_word: string; timezone: string; staff: PublicStaff[]; levels: StaffLevel[]; room_kinds: PublicRoom[]
  settings: { confirm: boolean; slot_min: number; lead_min: number; ahead_days: number; change_min: number; chosen_fee: number; gender_pick: boolean; room_pick: boolean; notice: string; minors_parent: boolean
    // where the guest can book (§5.9): at the store, at home; the way kept, how soon a home visit
    visit: boolean; home: boolean; home_trip: number; home_lead_min: number }
  // the licences the platform checked; what each service is for when the store keeps cards about pets or cars
  licensed: string[]; card_for: '' | 'pet' | 'car'
  // the store's offers on bookings, running now
  promotions?: Promotion[]
}
// the first free times before anything is picked (docs/SERVICE_STORE_STYLE_DESIGN.md FD3, FD7): each
// day's first for the store's shortest service (item_id; 0 none), each person's "2027-01-02 17:15"
export interface BookingSoon { item_id: number; days: { day: string; first: string; full: boolean }[]; staff: { id: number; next: string }[] }
export interface SlotDay { day: string; times: string[]; full: boolean }
export interface ServiceLineInput {
  guest: number; guest_name?: string; item_id: number; option_ids: number[]; note_tag_ids?: number[]; note?: string
  // 0 = anyone; gender narrows anyone (f, m); a kind of room, or a room (staff only)
  staff_id: number; staff2_id?: number; gender?: '' | 'f' | 'm'; room_kind_id?: number; resource_id?: number
  // the pet or car it is for: a card of the guest's, or a new one by its name
  card_id?: number; card_name?: string
}
export interface EstimateLine {
  kind: 'service' | 'fee' | 'goods'; item_id: number; name: string; name_en: string; name_tr?: string; options: LineOption[]
  unit_price: number; line_total: number; guest: number; staff_id: number; staff_name: string; chosen: boolean; room: string
  starts_at: string; ends_at: string
}
export interface BookingEstimate {
  start: string; end: string; lines: EstimateLine[]; totals: Totals; status: 'booked' | 'pending'; notice: string
  dish_discounts: { promotion_id: number; name: string; name_en: string; amount: number }[]; change: { minutes: number }
  warnings: BookingWarning[]
  // a home visit: the address and the fee for coming (G7); the minutes kept for the way
  home?: HomeAt; trip?: number
}
export interface HomeAt { line: string; unit: string; note: string; fee: number }
// expired_card: a card's date ran out (a vaccine); block: the store refuses the booking
export interface BookingWarning { code: string; names?: string[]; block?: boolean }
// order_id only for the store's staff; a guest gets the order number (docs/ORDER_NO_DESIGN.md §5.2)
export interface BookedOrder { order_id?: number; order_no: string; public_no: string; access_token: string; status: string }

// the back office
export interface ServiceDay { day: string; timezone: string; orders: Order[]; counts: Record<string, number>; waiting: number }
export interface BoardStaff { id: number; name: string; photo: string; level_name: string; color: string; gender: string; online: boolean; hours: Span[]; note: string; own: boolean }
export interface BoardBusy { id: number; staff_id: number | null; resource_id: number | null; from: string; to: string; kind: 'do' | 'stay' | 'tidy' | 'lock' | 'trip' | 'class' | 'leave'; order_id: number | null; line_id: number | null; forced: boolean; note: string
  class_id?: number
  // an approved leave of the person (docs/STAFF_REQUEST_DESIGN.md §6.5): its request
  request_id?: number; leave_code?: string }
export interface ServiceBoard { day: string; timezone: string; open: Span[]; staff: BoardStaff[]; rooms: ResourceKind[]; busy: BoardBusy[]; orders: Order[]; staff_word: string }
export interface MyServiceDay { day: string; staff_ids: number[]; orders: Order[]; guests: Record<string, GuestNotes>
  // the classes the person teaches that day, with their rosters (§5.11)
  classes?: import('./classes').ClassSession[] }
export interface ServiceCheckout { totals: Totals; coupons: CouponChoice[]; applied: AppliedCoupon[]; packs: PackChoice[] }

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
  const at = Date.UTC(y, m - 1, d + n)
  // not a date yet (the page still loading): it stays (review 5b80f72 F03-16)
  return Number.isNaN(at) ? day : new Date(at).toISOString().slice(0, 10)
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

// ---- the desk (排钟板, docs/SERVICE_DESIGN.md §5.7) ----
export interface DeskNext { at: string; guest: string; service: string; order_id: number }
export type DeskStaffState = 'free' | 'serving' | 'held' | 'break' | 'later' | 'off'
export interface DeskStaff {
  id: number; name: string; photo: string; level_name: string; color: string; gender: string; state: DeskStaffState
  since?: string; until?: string; guest?: string; room?: string; order_id?: number; line_id?: number; note?: string; next?: DeskNext
  // today's guests nobody asked for, guests who asked for them, more time; skips this month; place in the rotation
  any: number; chosen: number; ext: number; skips: number; turn: number; user_id?: number
}
export interface DeskRoom {
  id: number; name: string; kind_id: number; kind_name: string; color: string; state: 'free' | 'serving' | 'held' | 'tidy' | 'soon' | 'off'
  until?: string; staff?: string; guest?: string; order_id?: number; note?: string; next?: DeskNext
}
export interface DeskSuggest { staff_id: number; staff_name: string; resource_id: number; room_name: string; rotation: boolean; free_at?: string }
export interface DeskWait {
  kind: 'order' | 'ticket'; order_id?: number; line_id?: number; ticket_id?: number; number: string; guest: string; phone4?: string
  item_id: number; service: string; minutes: number; staff_id?: number; staff_name?: string; chosen: boolean; gender?: string; people: number
  status: 'arrived' | 'due' | 'waiting' | 'called'; since: string; due?: string; called_to?: string; est_minutes: number
  suggest?: DeskSuggest; alerts?: string[]
}
export interface DeskItem { id: number; name: string; minutes: number; price: number; from: boolean; staff_ids: number[]; rooms: boolean }
export interface ServiceDesk {
  now: string; timezone: string; rotation: string; staff_word: string; staff: DeskStaff[]; rooms: DeskRoom[]; waiting: DeskWait[]
  queue: boolean; items: DeskItem[]
}
export interface SkipCount { staff_id: number; name: string; count: number; reasons: Record<string, number> }

// ---- cards and questionnaires (资料卡, §5.8) ----
export interface FormOption { text: string; text_en: string; alert: boolean }
export type FormType = 'text' | 'single' | 'multi' | 'date' | 'bool'
export interface FormQuestion { id: string; text: string; text_en: string; type: FormType; options: FormOption[]; alert: boolean; expiry: boolean; required: boolean }
export type CardSubject = 'person' | 'pet' | 'car'
export interface ProfileForm { subject: CardSubject; version: number; questions: FormQuestion[]; consent: string; ask: boolean; on: boolean }
export type Answer = string | string[] | boolean
export interface ProfileCard {
  id: number; subject: CardSubject; name: string; answers: Record<string, Answer>; alerts: string[]
  expires_on: string | null; expired: boolean; consent_at: string | null; filled_by: string; updated_at: string
  form?: ProfileForm; store_name?: string; store_slug?: string
}
export interface CardInput { subject: CardSubject; name: string; answers: Record<string, Answer>; consent: boolean }
export interface StoreCards { forms: ProfileForm[]; cards: ProfileCard[] }
export interface OrderCardLine { line_id: number; name: string; guest: number; card_id: number | null; subject: CardSubject }
export interface OrderCards { forms: ProfileForm[]; lines: OrderCardLine[]; cards: ProfileCard[]; slug: string }

// ---- records of services (服务档案) ----
export interface RecordPhoto { id: number; stage: 'before' | 'after' }
export interface ServiceRecord {
  id: number; line_id: number; order_id: number; public_no: string; service: string; staff_id: number | null; staff: string
  note: string; photo_consent: boolean; photos: RecordPhoto[]; at: string; updated_at: string
}
export interface OrderRecords { lines: ServiceRecord[]; last: ServiceRecord | null }
export interface GuestNotes { alerts: string[]; cards: string[]; last: ServiceRecord | null; records: ServiceRecord[] }
export interface MemberBooking { order_id: number; public_no: string; status: string; starts_at: string; services: string[]; staff: string[]; total: number }
export interface MemberService { bookings: MemberBooking[]; records: ServiceRecord[]; cards: StoreCards }

// ---- licences (§9) ----
export interface LicenceField { key: string; label: string; label_en: string }
export interface LicenceRule {
  id: number; country_code: string; industry: string; name: string; name_en: string; fields: LicenceField[]; photo: boolean
  open_from: number | null; open_to: number | null; active: boolean
}
export interface BranchLicence {
  id: number; rule_id: number; answers: Record<string, string>; has_photo: boolean; status: 'pending' | 'verified' | 'rejected'
  note: string; submitted_at: string; reviewed_at: string | null
  branch_id?: number; store_name?: string; store_slug?: string; merchant?: string; rule?: LicenceRule; industry?: string; store_city?: string; reviewed_by?: string
}
export interface LicenceNeed { rule: LicenceRule; licence: BranchLicence | null }

// ---- the marketplace's 到店服务 ----
export interface MallService {
  slug: string; name: string; name_en: string; name_tr?: string; logo_url: string; cover_url: string; tagline: string; industry: string
  city: string; district: string; currency: string; distance_m: number | null; rating: number | null; rating_default?: boolean; reviews: number
  from_price: number; staff: number; next_free: string; next_day: string; today: boolean; licensed: string[]
  home: boolean; visit: boolean
  // a card at a place for ads (docs/MALL_ADS_DESIGN.md §18.4 point 6)
  ad?: { token: string; kind?: 'services'; term?: string }
}

// the answer a card question has, as text
export function answerText(q: FormQuestion, a: Answer | undefined): string {
  if (a === undefined || a === '' || (Array.isArray(a) && !a.length)) return ''
  if (q.type === 'bool') return t(a === true ? 'bk.yes' : 'bk.no')
  const opt = (v: string) => { const o = q.options.find(x => x.text === v); return o ? pick(o.text, o.text_en) : v }
  return Array.isArray(a) ? a.map(opt).join('、') : typeof a === 'string' ? opt(a) : ''
}

// the tables page (场地状态, docs/SERVICE_DESIGN.md §5.10): each table free, running (timed now)
// or paused (kept for its guests), the order on it billed as if it stopped now, the next booking
export interface VenueBlock { start: string; peak: boolean; price: number }
export interface VenueSegment { table: string; start: string; end: string | null; minutes: number; reason: '' | 'pause' | 'switch' | 'end'; state: string }
export interface VenueQuoteLine { name: string; name_en: string; unit_price: number; qty: number; line_total: number }
export interface VenueOrder {
  id: number; public_no: string; customer: string; guests: number; status: string; version: number; since: string
  minutes: number; blocks: VenueBlock[]; live: VenueQuoteLine[]; goods: number; totals: Totals; segments: VenueSegment[]
}
export interface VenueNext { order_id: number; public_no: string; customer: string; guests: number; start: string; status: string }
export interface VenueTable { id: number; name: string; color: string; active: boolean; state: 'free' | 'running' | 'paused'; order?: VenueOrder; next?: VenueNext }
export interface VenueKind { id: number; name: string; name_en: string; plan: TimedPlan; tables: VenueTable[] }
export interface VenueBoard { now: string; timezone: string; kinds: VenueKind[] }

// ---- home visits (上门服务, docs/SERVICE_DESIGN.md §5.9) ----
export interface TripInfo { staff_id: number; staff_name: string; departed_at: string | null; arrived_at: string | null; arrived_m?: number }
export interface HelpCall {
  id: number; order_id: number; public_no: string; branch_id: number; store: string; side: 'staff' | 'customer'; staff_name: string
  customer: string; address: string; lat: number | null; lng: number | null; note: string; created_at: string
  handled_at: string | null; handled_by: '' | 'store' | 'platform'; handle_note: string; timezone: string
}
export interface HomeDay { day: string; trip: number; orders: Order[]; help: HelpCall[] }
export interface HomeCountry { country_code: string; enabled: boolean; note: string }
export interface HomeReviewStore { branch_id: number; name: string; country_code: string; city: string; industry: string; review: string; note: string; asked_at: string | null; reviewed_at: string | null; licensed: boolean }
export interface HomeAdmin { countries: HomeCountry[]; stores: HomeReviewStore[]; help: HelpCall[] }
// a service is done there: at the store (visit) or at the customer's home
export const doneAt = (it: { service?: { where?: string } | null }, where: 'visit' | 'home') => {
  const w = it.service?.where || 'visit'
  return w === 'both' || w === where
}
// a map link to a point, or to words
export const mapLink = (lat: number | null | undefined, lng: number | null | undefined, words = '') =>
  lat != null && lng != null ? `https://www.google.com/maps/search/?api=1&query=${lat},${lng}`
    : words ? 'https://www.google.com/maps/search/?api=1&query=' + encodeURIComponent(words) : ''
