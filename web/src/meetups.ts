// 活动召集 (docs/MEETUP_DESIGN.md): what the channel 活动, a meetup's page,
// starting one, signing up and one's own meetups read and send, and their
// texts. Texts are [zh, en]; the other languages are in locales/. The prefix
// is hz.; the messages they bring are msg.meetup.* (views/me/messageStrings.ts).
// A meetup's times are its place's (meetupWhen.ts).
import { ApiError, get, newKey, patch, post, put } from './api'
import { extend, intlTag, t } from './i18n'
import { money } from './moneyFmt'
import { clockOf, dayOf, localDay, minutesBetween, progressOf, soonOf } from './meetupWhen'
import { ownError, type OwnRequest } from './ownGroups'
import { plazaError } from './plaza'
import type { CardView } from './cards'
import { classErr } from './classes'
import type { FeedPost, PostFace, PostMedia } from './posts'

export type MeetupPhase = 'review' | 'signing' | 'full' | 'closed' | 'started' | 'done' | 'cancelled' | 'removed' | 'folded'
// mine: the one looking hosts it, or their place in it
export type MeetupMine = 'host' | 'going' | 'pending' | 'wait' | 'interested' | 'left' | 'declined' | 'removed' | 'missed'
export interface MeetupCard {
  id: number; code: string; title: string; cover?: string; category: string; starts_at: string; ends_at: string; tz: string
  place_kind: 'public' | 'store' | 'private'; place_name: string; area: string; distance_km?: number
  fee_kind: 'free' | 'aa' | 'pay' | 'class'; fee_text?: string; min_people?: number; max_people: number
  going: number; interested: number; waiting: number; phase: MeetupPhase; on: boolean; closes_at: string; approve: boolean
  audience: 'public' | 'groups' | 'link'; faces: PostFace[]; host_kind: 'customer' | 'brand'; host: PostFace; host_held: number
  mine?: MeetupMine
  // once over (HZ31): how many went, its photos
  went?: number; shot_count?: number
  // on the channel's map (HZ29): a private place only an area area_m round
  pin?: MeetupPin
  // a store's class whose seats are its sign-ups (HZ51): the price, the seats left
  class?: MeetupClass
}
export interface MeetupClass { session_id: number; name: string; price: number; currency: string; left: number; wait_open: boolean; cancelled?: boolean }
// the coupon checking in gives (HZ47); given: the one looking got it
export interface MeetupCoupon { name: string; kind: string; value: number; threshold: number; currency: string; valid_days: number; given?: boolean }
export interface MeetupPin { lat: number; lng: number; area_m?: number }
// a meetup as the map draws it; its card is asked for when its pin is tapped
export interface MeetupDot { id: number; code: string; category: string; phase: MeetupPhase; pin: MeetupPin }
export interface MeetupFace extends PostFace { plus: number; hidden?: boolean }
export interface MeetupStore { branch_id: number; brand_id: number; slug: string; name: string; logo?: string }
export interface MeetupPage extends MeetupCard {
  intro: string; photos: PostMedia[]; place_line?: string; at: [number, number]; store?: MeetupStore; plus_max: number; questions: string[]
  list_shown: boolean; end_why?: string; end_note?: string; extended: boolean; moves: number
  plus: number; hidden: boolean; moved_ok?: boolean; people: MeetupFace[]
  host_stats?: { held: number; people: number; late_cancels: number }
  post?: FeedPost; groups?: { id: number; name: string }[]; taken?: boolean; lang?: string; in_feed?: boolean
  // the day and after (HZ34–HZ37)
  checkin: boolean; checkin_open: boolean; noshow_open?: boolean; pass?: string; arrived_at?: string
  noshow?: { at: string; state: '' | 'said' | 'kept' | 'lifted'; note?: string; say_until: string }
  shots: MeetupShot[]; may_shoot: boolean; shot_to_feed?: boolean
  // again and its group (HZ38–HZ42): group_id when the one looking is in its group; series for its host;
  // again_off: held again by its host, and one not its host said no more of theirs
  group_on: boolean; group_id?: number; series_no?: number; weeks?: number; series?: MeetupSeries; again_off?: boolean
  // the group before signing up (docs/MEETUP_GROUP_DESIGN.md HZ76–HZ88): its host's asking and hours; how many in it,
  // how many not signed up, full of those; the one looking: in it, in it not signed up (until when), asking, let go;
  // to its host, how many ask
  group_ask?: boolean; group_hours?: number; group_live?: boolean; group_members?: number; group_pre?: number; group_full?: boolean
  my_group?: 'in' | 'pre' | 'asked' | 'out'; group_until?: string; group_asks?: number
  // a group order hung on it (HZ53), /go/<code>
  go_code?: string
  // a store's (§9): its goods (HZ46), the coupon of checking in (HZ47), its fans' group with the brand's code for
  // those going (HZ43); to the store, what it set
  items?: CardView[]; coupon?: MeetupCoupon; fan_group?: boolean; fan_code?: string
  item_ids?: number[]; coupon_batch?: number; class_id?: number; brand_id?: number
  // to its host: the fewest they asked for, before "就这些人，去！" made it those going (HZ21)
  min_own?: number
}
// a meetup held every week (HZ39), as its host sees it: the next week, not made yet, and whether it is skipped
export interface MeetupSeries { no: number; weeks: number; next?: string; next_no?: number; skipped?: boolean; stopped?: boolean }

export interface MeetupShot {
  post_id: number; face: PostFace; body: string; media: PostMedia[]; at: string; status: string
  in_feed?: boolean; folded?: boolean; mine?: boolean
}
export interface MeetupCheckinCode { token: string; path: string; left: number; arrived: number; going: number }
export interface MeetupList { meetups: MeetupCard[]; pins?: MeetupDot[]; more: boolean; mode: 'open' | 'stores' | 'off' }
export interface MeetupQuota {
  why?: '' | 'gate' | 'muted' | 'off' | 'paused' | 'closed' | 'blocked' | 'limit'; gate?: string[]; blocked_until?: string
  open: number; max: number; newbie: boolean; max_people: number; need_notes: boolean
  // what one hosting or signing up says they are at least (HZ59)
  age_min: number
}
export interface MeetupPhoto { url: string; w: number; h: number }
export interface MeetupIn {
  title: string; intro: string; category: string; photos: MeetupPhoto[]; starts_at: string; minutes: number
  place_kind: 'public' | 'store' | 'private'; place_name: string; place_line: string; at: [number, number] | null; store_brand: number; store_slug: string
  min_people: number | null; max_people: number; plus_max: number; close_minutes: number; approve: boolean; questions: string[]
  fee_kind: 'free' | 'aa' | 'pay' | 'class'; fee_text: string; audience: 'public' | 'groups' | 'link'; groups: number[]; list_shown: boolean
  to_feed: boolean; words: string; lang: string; notes_ok: boolean; anyway: boolean; checkin: boolean
  // its group (HZ40); held again from one over (HZ38); every week for so many weeks (HZ39), on starting only
  group?: boolean; again_of?: number; weeks?: number
  // its group's asking and hours for those not signed up (HZ76)
  group_ask?: boolean; group_hours?: number
  // a group order's link to hang on it (HZ53)
  go_code?: string
  // a store's (§9): the brand holding it, a class's session (fee class), the coupon of checking in, goods shown, "进店铺粉丝群"
  brand_id?: number; class_id?: number; coupon_batch?: number; items?: number[]; fan_group?: boolean
}
// feed: where a store's post went when it was sent there (HZ13)
export interface SavedMeetup { id: number; code: string; status: string; post_id: number; feed?: MeetupFeed }
export type MeetupFeed = 'in' | 'held' | 'out'
export interface MeetupPerson extends PostFace {
  status: 'going' | 'pending' | 'wait' | 'interested' | 'left' | 'declined' | 'removed' | 'missed'
  // asked: the questions as they were when answered; the host may change them after (F20-19)
  plus: number; answers: string[]; asked?: string[]; hidden: boolean; asked_at: string; late_leave?: boolean; moved_ok?: boolean
  arrived_at?: string; arrived_how?: 'scan' | 'pass' | 'list' | 'class'; noshow_at?: string; noshow_done?: boolean; noshows?: number
}
// those in a meetup's group not signed up, to its host (HZ77)
export interface MeetupGroupPerson { who: { kind: string; handle?: string; name: string; avatar?: string }; joined_at: string; until?: string }
export interface MeetupGroupPeople { group_id: number; signed: number; pre: MeetupGroupPerson[]; asks: number }
export interface MeetupGroupJoined { group_id?: number; until?: string; asked?: boolean }
export interface MeetupAsk {
  lat?: number; lng?: number; plaza?: number; sort?: string; day?: string; cat?: string; free?: boolean; who?: string; open?: boolean
  past?: boolean; q?: string; offset?: number; country?: string
  // the map's (HZ29): the pins of the first 150 at once; codes: the cards of only these
  map?: boolean; codes?: string
}

// HZ4; 商家活动 is a store's only (§9)
export const MEETUP_CATS = ['food', 'sport', 'outdoor', 'hobby', 'family', 'learn', 'festival', 'charity', 'hometown', 'other'] as const
export const STORE_MEETUP_CATS = ['store', ...MEETUP_CATS] as const
// a store's meetup shows so many of its goods (HZ46)
export const MEETUP_ITEMS_MAX = 6
export const MEETUP_SORTS = ['soon', 'rec', 'near'] as const
export const MEETUP_DAYS = ['', 'today', 'tomorrow', 'weekend'] as const
export const MY_MEETUP_TABS = ['going', 'interested', 'hosting', 'been'] as const
export const MEETUP_PHOTOS_MAX = 10
export const MEETUP_QUESTIONS_MAX = 3
export const MEETUP_WEEKS = [0, 2, 3, 4, 6, 8, 12] as const
// hours one not signed up stays in its group (HZ76)
export const MEETUP_GROUP_HOURS = [2, 6, 12, 24, 48, 72] as const

function query(a: Record<string, unknown>): string {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(a)) {
    if (v === undefined || v === null || v === '' || v === false) continue
    p.set(k, v === true ? '1' : String(v))
  }
  const s = p.toString()
  return s ? '?' + s : ''
}

const C = '/customer/meetups'
// its host's: the customer's, or a store's back office (bid, docs/MEETUP_DESIGN.md §9)
const H = (bid = 0) => bid ? `/merchant/branches/${bid}/meetups` : C
export const meetupList = (a: MeetupAsk) => get<MeetupList>('/meetups' + query({ ...a }))
export const meetupPage = (code: string, lat?: number, lng?: number) => get<MeetupPage>(`/meetups/${encodeURIComponent(code)}` + query({ lat, lng }))
export const meetupQuota = (country = '') => get<MeetupQuota>(`${C}/quota` + query({ country }))
export const myMeetups = (tab: string, offset = 0) => get<MeetupList>('/customer/my-meetups' + query({ tab, offset }))
export const createMeetup = (m: MeetupIn, key = newKey()) => post<SavedMeetup>(C, m, { 'Idempotency-Key': key })
export const ownMeetup = (id: number, bid = 0) => get<MeetupPage>(`${H(bid)}/${id}`)
export const editMeetup = (id: number, m: MeetupIn) => patch(`${C}/${id}`, m)
export const cancelMeetup = (id: number, note: string, bid = 0) => post(`${H(bid)}/${id}/cancel`, { note }, { 'Idempotency-Key': newKey() })
export const goAnyway = (id: number, bid = 0) => post(`${H(bid)}/${id}/go`, {}, { 'Idempotency-Key': newKey() })
export const extendMeetup = (id: number, closesAt: string, bid = 0) => post(`${H(bid)}/${id}/extend`, { closes_at: closesAt }, { 'Idempotency-Key': newKey() })
export const newMeetupLink = (id: number, bid = 0) => post<{ code: string }>(`${H(bid)}/${id}/link`, {}, { 'Idempotency-Key': newKey() })
// a class's (HZ51): name the seat is booked in, wait on its waitlist when full; seat the booking and its order
export const joinMeetup = (id: number, j: { code: string; plus: number; answers: string[]; hidden: boolean; no_group?: boolean; name?: string; wait?: boolean }) =>
  post<{ status: MeetupMine; seat?: { seat_id: number; status: string; wait_pos?: number; order?: { order_id?: number; order_no: string; public_no: string; access_token: string; status: string } } }>(`${C}/${id}/join`, j, { 'Idempotency-Key': newKey() })
export const meetupInterest = (id: number, on: boolean, code: string) => put(`${C}/${id}/interest`, { on, code })
export const leaveMeetup = (id: number) => post(`${C}/${id}/leave`, {}, { 'Idempotency-Key': newKey() })
export const answerMove = (id: number, stay: boolean) => post(`${C}/${id}/move`, { stay }, { 'Idempotency-Key': newKey() })
export const meetupHidden = (id: number, hidden: boolean) => put(`${C}/${id}/hidden`, { hidden })
export const meetupPeople = (id: number, bid = 0) => get<{ people: MeetupPerson[] }>(`${H(bid)}/${id}/people`)
export const meetupDecide = (id: number, handle: string, what: 'approve' | 'decline' | 'remove' | 'arrived' | 'noshow' | 'clear', bid = 0) =>
  post(`${H(bid)}/${id}/people/${encodeURIComponent(handle)}/${what}`, {}, { 'Idempotency-Key': newKey() })
// the day and after (HZ34–HZ37)
export const checkinCode = (id: number, bid = 0) => get<MeetupCheckinCode>(`${H(bid)}/${id}/checkin-code`)
export const checkIn = (id: number, token: string) => post(`${C}/${id}/checkin`, { token }, { 'Idempotency-Key': newKey() })
export const checkInPass = (id: number, pass: string, bid = 0) => post<PostFace & { plus: number }>(`${H(bid)}/${id}/pass`, { pass }, { 'Idempotency-Key': newKey() })
export const sayNoShow = (id: number, note: string) => post(`${C}/${id}/noshow-note`, { note }, { 'Idempotency-Key': newKey() })
export const shootMeetup = (id: number, s: { body: string; photos: MeetupPhoto[]; to_feed: boolean; lang: string; anyway?: boolean }, key = newKey()) =>
  post<{ id: number; status: string }>(`${C}/${id}/shots`, s, { 'Idempotency-Key': key })
export const foldShot = (id: number, postID: number, folded: boolean, bid = 0) => put(`${H(bid)}/${id}/shots/${postID}/fold`, { folded })
// again and its group (HZ38–HZ42)
export const setMeetupGroup = (id: number, on: boolean, how: { ask?: boolean; hours?: number } = {}) =>
  post(`${C}/${id}/group`, { on, ...how }, { 'Idempotency-Key': newKey() })
// check-in turned on or off after (HZ69)
export const setMeetupCheckin = (id: number, on: boolean, bid = 0) => put(`${H(bid)}/${id}/checkin-on`, { on })
// the group before signing up (HZ78–HZ80)
export const joinMeetupGroup = (id: number, code: string, note = '') =>
  post<MeetupGroupJoined>(`${C}/${id}/group/join`, { code, note }, { 'Idempotency-Key': newKey() })
export const withdrawMeetupGroupAsk = (id: number) => post(`${C}/${id}/group/ask/withdraw`, {}, { 'Idempotency-Key': newKey() })
export const meetupGroupAsks = (id: number) => get<{ asks: OwnRequest[] }>(`${C}/${id}/group/asks`)
export const decideMeetupGroupAsk = (id: number, rid: number, approve: boolean) =>
  post(`${C}/${id}/group/asks/${rid}/${approve ? 'approve' : 'decline'}`, {}, { 'Idempotency-Key': newKey() })
export const meetupGroupPeople = (id: number) => get<MeetupGroupPeople>(`${C}/${id}/group/people`)
export const keepMeetupGroup = (id: number) => post(`${C}/${id}/group/keep`, {}, { 'Idempotency-Key': newKey() })
export const stayInMeetupGroup = (groupID: number, stay: boolean) => post(`/customer/own-groups/${groupID}/meetup-stay`, { stay }, { 'Idempotency-Key': newKey() })
export const setAgainOff = (id: number, off: boolean) => put(`${C}/${id}/again-off`, { off })
export const meetupSeriesDo = (id: number, what: 'skip' | 'unskip' | 'stop') => post(`${C}/${id}/series`, { do: what }, { 'Idempotency-Key': newKey() })

// ---- in words ----
export const catName = (c: string) => t('hz.cat.' + c)
// a meetup without a cover shows its kind's colour and mark (HZ3)
// each category's colour and sign, "colour sign" (not [a, b]: scripts/i18n.mjs reads those as texts)
const LOOK: Record<string, string> = {
  food: '#c4623a 🍜', sport: '#2f7d5b 🏸', outdoor: '#3f7fa8 ⛰️', hobby: '#7a5aa8 🎲', family: '#d0838a 🧸',
  learn: '#a8772f 📚', festival: '#b33a3a 🎉', charity: '#4f8a6b 🤝', hometown: '#a14a2a 🏮', store: '#c9962b 🏪',
  other: '#6b6b8a ✨',
}
export function catLook(c: string): { bg: string; icon: string } {
  const [bg, icon] = (LOOK[c] ?? LOOK.other).split(' ')
  return { bg: `linear-gradient(135deg, ${bg}, ${bg}cc)`, icon }
}
// a kind's colour alone, for a pin on the map
export const catTint = (c: string) => (LOOK[c] ?? LOOK.other).split(' ')[0]
export const meetupPath = (m: { code: string }) => `/events/${m.code}`
// a city's page of meetups (HZ68): /events/ph/makati
export const eventsCityPath = (c: { country: string; slug?: string }) => c.slug ? `/events/${c.country.toLowerCase()}/${c.slug}` : '/events'
// "每周一次 · 第 2/4 场"
export const seriesText = (m: { series_no?: number; weeks?: number }) => m.series_no && m.weeks ? t('hz.series', { no: m.series_no, weeks: m.weeks }) : ''
// "12月26日 周六 15:00"
export const whenText = (m: { starts_at: string; tz: string }) => `${dayOf(m.starts_at, m.tz, intlTag())} ${clockOf(m.starts_at, m.tz, intlTag())}`
// "12月26日 周六 15:00–17:00", the end's day too when it ends another day
export function spanText(m: { starts_at: string; ends_at: string; tz: string }): string {
  const tag = intlTag()
  const same = localDay(m.starts_at, m.tz) === localDay(m.ends_at, m.tz)
  return `${whenText(m)}–${same ? '' : dayOf(m.ends_at, m.tz, tag) + ' '}${clockOf(m.ends_at, m.tz, tag)}`
}
// "还有 2 天", "今天", "明天", from the one looking's today on the meetup's
// clock; "进行中" for one that began on a day before
export function soonText(m: { starts_at: string; tz: string }): string {
  const s = soonOf(m)
  switch (s.k) {
    case 'on': return t('hz.ph.started')
    case 'today': return t('hz.today')
    case 'tomorrow': return t('hz.tomorrow')
    default: return t('hz.in_days', { n: s.n })
  }
}
// the place on a card: "BGC 羽毛球馆 3 号场 · Taguig · 3.2 公里"; a private place is its area
export function placeText(m: MeetupCard): string {
  const km = m.distance_km != null ? kmText(m.distance_km) : ''
  return [m.place_kind === 'private' ? t('hz.private_at', { area: m.area }) : m.place_name, m.place_kind === 'private' ? '' : m.area, km].filter(Boolean).join(' · ')
}
export const kmText = (km: number) => km < 1 ? t('hz.m', { n: Math.max(100, Math.round(km * 10) * 100) }) : t('hz.km', { n: km < 10 ? km.toFixed(1) : Math.round(km) })
// "AA 约 ₱250", "到场付 ₱450 含饮料", "免费"
// a class's (HZ51): "₱800 · 剩 3 个名额"
export function feeText(m: { fee_kind: string; fee_text?: string; class?: MeetupClass }): string {
  if (m.fee_kind === 'free') return t('hz.fee.free')
  if (m.class) return classFeeText(m.class)
  return `${t('hz.fee.' + m.fee_kind)} ${m.fee_text ?? ''}`.trim()
}
// a coupon's worth: "满 ₱300 减 ₱50", "立减 ₱20", "配送费减 ₱49"
export function couponText(c: { kind: string; value: number; threshold: number; currency: string }): string {
  const off = money(c.value, c.currency)
  if (c.kind === 'store_delivery') return t('hz.coupon.delivery', { off })
  return c.threshold > 0 ? t('hz.coupon.threshold', { min: money(c.threshold, c.currency), off }) : t('hz.coupon.off', { off })
}
export const classFeeText = (c: MeetupClass) => c.left > 0 ? t('hz.class.fee_left', { price: money(c.price, c.currency), n: c.left }) : t('hz.class.fee_full', { price: money(c.price, c.currency) })
// "6/10 人", and how far it got
export const countText = (m: MeetupCard) => t('hz.count', { n: m.going, max: m.max_people })
export function progressText(m: MeetupCard): string {
  const p = progressOf(m)
  return p.k === 'none' ? '' : t('hz.pg.' + p.k, { n: p.n })
}
// what the card says when it is not taking sign-ups
export function phaseText(m: MeetupCard): string {
  switch (m.phase) {
    case 'signing': case 'full': return ''
    default: return t('hz.ph.' + m.phase)
  }
}
// once over (HZ31): "已结束 · 去了 18 人 · 看照片"
export function doneText(m: MeetupCard): string {
  if (m.phase !== 'done') return ''
  return [t('hz.ph.done'), m.went ? t('hz.went', { n: m.went }) : '', m.shot_count ? t('hz.see_shots') : ''].filter(Boolean).join(' · ')
}
// the one looking's place in it
export const mineText = (m: MeetupCard) => m.mine ? t('hz.mine.' + m.mine) : ''
export const hostName = (m: MeetupCard) => m.host?.name ?? ''
// the deadline: "周六 13:00 报名截止"
export const closesText = (m: MeetupCard) => t('hz.closes', { when: whenText({ starts_at: m.closes_at, tz: m.tz }) })
export const lastsMinutes = (m: { starts_at: string; ends_at: string }) => minutesBetween(m.starts_at, m.ends_at)
// how long one not signed up stays in its group: "还有 18 小时", under an hour "还有 40 分钟" (HZ85)
export function leftText(until?: string): string {
  if (!until) return ''
  const mins = Math.max(0, Math.round((Date.parse(until) - Date.now()) / 60e3))
  return mins < 60 ? t('hz.pg.left_m', { n: Math.max(mins, 1) }) : t('hz.pg.left_h', { n: Math.round(mins / 60) })
}
// one coming into its group now stays until the host's hours, or the close if sooner (HZ81)
export function preUntilOf(m: Pick<MeetupPage, 'closes_at' | 'group_hours'>): { at: string; close: boolean } {
  const u = Date.now() + (m.group_hours || 24) * 3600e3, c = Date.parse(m.closes_at)
  return c < u ? { at: m.closes_at, close: true } : { at: new Date(u).toISOString(), close: false }
}

export { widerThan } from './meetupWide'

// one kept from meetups "for good" has a day no calendar reaches
const forEver = (until: string) => new Date(until).getFullYear() > 9000
export const blockedText = (until?: string) => !until ? t('hz.why.blocked')
  : forEver(until) ? t('hz.e.blocked') : t('hz.e.blocked_until', { day: new Date(until).toLocaleDateString(intlTag()) })
// asked again before it is out: a hand to send it all the same
export const askedAgain = (e: unknown) => e instanceof ApiError && ['MEETUP_ASK_CONTACT', 'KINDNESS', 'MEETUP_PROMO'].includes(e.code)
// the age the gate asks: the server's for meetups, which may be above the community's (F20-6)
export const gateAge = (e: unknown) => e instanceof ApiError && Number((e.details as { age_min?: number } | undefined)?.age_min) || 16

export function meetupError(e: unknown): string {
  if (!(e instanceof ApiError)) return (e as Error)?.message ?? String(e)
  const d = (e.details ?? {}) as Record<string, any>
  switch (e.code) {
    case 'MEETUP_NOT_FOUND': case 'NOT_FOUND': return t('hz.e.gone')
    case 'MEETUP_GROUPS_ONLY': return t('hz.e.groups')
    case 'MEETUP_NOT_HOST': return t('hz.e.not_host')
    case 'MEETUP_OVER': return t('hz.e.over')
    case 'MEETUP_CLOSED': return t('hz.e.closed')
    case 'MEETUP_STARTED': return t('hz.e.started')
    case 'MEETUP_NOTES': return t('hz.e.notes')
    case 'MEETUP_OFF': return t('hz.e.off')
    case 'MEETUP_ASK_CONTACT': return t('hz.e.ask')
    case 'MEETUP_LIMIT': return t(d.newbie ? 'hz.e.limit_new' : 'hz.e.limit', { n: d.max ?? 0 })
    case 'MEETUP_BLOCKED': return d.until ? blockedText(String(d.until)) : t('hz.e.blocked')
    case 'KINDNESS': return t('fd.kind_title')
    case 'MEETUP_FORBIDDEN': return t('hz.e.forbidden', { word: String(d.word ?? '') })
    case 'MEETUP_STORE': return t('hz.e.store')
    case 'MEETUP_HOST': return t('hz.e.host')
    case 'MEETUP_NOT_LET_IN': return t('hz.e.not_let_in')
    case 'MEETUP_ANSWERS': return t('hz.e.answers')
    case 'MEETUP_PERSON': return t('hz.e.person')
    case 'MEETUP_FULL': return t('hz.e.full')
    case 'MEETUP_FIXED': return t('hz.e.fixed')
    case 'MEETUP_NARROWER': return t('hz.e.narrower')
    case 'MEETUP_FEWER': return t('hz.e.fewer')
    case 'MEETUP_MORE_NEEDED': return t('hz.e.more_needed')
    case 'MEETUP_EARLIER': return t('hz.e.earlier')
    case 'MEETUP_TOO_LATE': return t('hz.e.too_late')
    case 'MEETUP_MOVES': return t('hz.e.moves')
    case 'MEETUP_ON': return t('hz.e.on')
    case 'MEETUP_TOO_FEW': return t('hz.e.too_few')
    case 'MEETUP_EXTENDED': return t('hz.e.extended')
    case 'MEETUP_NOT_LINK': return t('hz.e.not_link')
    case 'MEETUP_POST': return t('hz.e.post')
    case 'MEETUP_CHECKIN_SHUT': return t('hz.e.checkin_shut')
    case 'MEETUP_CHECKIN_OFF': return t('hz.e.checkin_off')
    case 'MEETUP_CHECKIN_CODE': return t('hz.e.checkin_code')
    case 'MEETUP_NOT_GOING': return t('hz.e.not_going')
    case 'MEETUP_NOSHOW_SHUT': return t('hz.e.noshow_shut')
    case 'MEETUP_ARRIVED': return t('hz.e.arrived')
    case 'MEETUP_PASS': return t('hz.e.pass')
    case 'MEETUP_NOSHOW_DONE': return t('hz.e.noshow_done')
    case 'MEETUP_NOSHOW_SAID': return t('hz.e.noshow_said')
    case 'MEETUP_SHOTS': return t('hz.e.shots', { n: d.max ?? 0 })
    case 'MEETUP_NO_SHOT': return t('hz.e.no_shot')
    case 'MEETUP_AGAIN': return t('hz.e.again')
    case 'MEETUP_SERIES_DONE': return t('hz.e.series_done')
    case 'MEETUP_GROUP_STORE': return t('hz.e.group_store')
    case 'MEETUP_GROUP_LINK': case 'MEETUP_GROUP_OWNER': return t('hz.e.group_fixed')
    case 'MEETUP_GROUP_KEEP': return t('hz.e.group_keep')
    case 'MEETUP_GROUP_NONE': return t('hz.e.group_none')
    case 'MEETUP_PRE_OUT': return t('hz.e.pre_out')
    case 'MEETUP_PRE_FULL': return t('hz.e.pre_full')
    case 'MEETUP_PRE_MANY': return t('hz.e.pre_many', { n: d.limit ?? 0 })
    case 'MEETUP_CHECKIN_TAKEN': return t('hz.e.checkin_taken')
    case 'MEETUP_COUPON_CHECKIN': return t('hz.e.coupon_checkin')
    case 'JOIN_WAIT': case 'GROUP_BANNED': case 'NOT_MEMBER': return ownError(e)
    case 'OWN_GROUP_LIMIT': case 'GROUPS_CLOSED': case 'GROUP_BLOCKED': return ownError(e)
    case 'DAILY_LIMIT': if (d.what === 'meetups') return t('hz.e.daily', { n: d.limit ?? 0 }); break
    // a store's (§9)
    case 'MEETUP_PROMO': return t('hz.e.promo')
    case 'MEETUP_STORE_PLACE': return t('hz.e.store_place')
    case 'MEETUP_GOODS': return t('hz.e.goods')
    case 'MEETUP_COUPON': return t('hz.e.coupon')
    case 'MEETUP_GO_CODE': return t('hz.e.go_code')
    case 'MEETUP_NO_FANS': return t('hz.e.no_fans')
    case 'MEETUP_CLASS': return t('hz.e.class_fixed')
    case 'MEETUP_CLASS_HERE': return t('hz.e.class_here')
    case 'MEETUP_CLASS_TAKEN': return t('hz.e.class_taken')
    case 'MEETUP_CLASS_UNKNOWN': return t('hz.e.class_unknown')
    case 'MEETUP_CLASS_OFF': return t('hz.e.class_off')
    case 'MEETUP_CLASS_DESK': return t('hz.e.class_desk')
    case 'CHECKIN_CLASS': return t('hz.e.checkin_class')
    case 'BRAND_UNKNOWN': return t('hz.e.brand')
  }
  // a class's seat (HZ51): the class's own words
  if (e.code.startsWith('CLASS_') || e.code === 'ITEM_UNAVAILABLE' || e.code === 'TOO_MANY_BOOKINGS' || e.code === 'TOO_FAR') return classErr(e)
  return plazaError(e)
}

extend({
  // the channel (HZ25–HZ28)
  'hz.nav': ['活动', 'Events'], 'hz.title': ['附近活动', 'Events nearby'], 'hz.mine_nav': ['我的活动', 'My events'],
  'hz.new': ['发起活动', 'Start an event'], 'hz.search_ph': ['搜活动，例如 羽毛球、读书会', 'Search, for example badminton, book club'],
  'hz.sort.soon': ['最近开始', 'Soonest'], 'hz.sort.rec': ['推荐', 'For you'], 'hz.sort.near': ['离我近', 'Nearest'],
  'hz.day.all': ['全部', 'All'], 'hz.day.today': ['今天', 'Today'], 'hz.day.tomorrow': ['明天', 'Tomorrow'], 'hz.day.weekend': ['本周末', 'This weekend'],
  'hz.f.free': ['免费', 'Free'], 'hz.f.open': ['还能报名', 'Still open'], 'hz.f.cat': ['分类', 'Kind'], 'hz.f.who': ['谁办的', 'Hosted by'],
  'hz.who.all': ['不限', 'Anyone'], 'hz.who.store': ['商家办的', 'Stores'], 'hz.who.people': ['大家发起的', 'People'],
  'hz.past': ['往期', 'Past'], 'hz.upcoming': ['即将开始', 'Coming up'],
  'hz.none': ['附近还没有活动，发起第一个吧', 'No events near yet. Start the first one'],
  'hz.none_filtered': ['没有符合条件的活动', 'No events match'], 'hz.none_past': ['还没有结束的活动', 'No past events yet'],
  'hz.off': ['你所在的国家暂时没有开放活动召集', 'Events are not open in your country yet'],
  'hz.stores_only': ['这里暂时只有商家能发起活动', 'Only stores can start events here for now'],
  'hz.more': ['加载更多', 'Load more'],
  // the map (HZ29)
  'hz.to_map': ['地图', 'Map'], 'hz.to_list': ['列表', 'List'],
  'hz.map.area': ['圆圈是大概的位置，报名后才看到地址', 'Circles are rough areas; the address shows once you sign up'],
  'hz.map.none': ['这里还没有能标在地图上的活动', 'No events to show on the map here'],
  'hz.map.here': ['这里有 {n} 个活动', '{n} events here'],
  'hz.today': ['今天', 'Today'], 'hz.tomorrow': ['明天', 'Tomorrow'], 'hz.in_days': ['还有 {n} 天', 'In {n} days'],
  'hz.km': ['{n} 公里', '{n} km'], 'hz.m': ['{n} 米', '{n} m'], 'hz.private_at': ['{area}（私人地点）', '{area} (private place)'],
  'hz.count': ['{n}/{max} 人', '{n}/{max} going'],
  'hz.pg.need': ['还差 {n} 人成行', '{n} more needed'], 'hz.pg.on': ['已成行', 'It is on'],
  'hz.pg.full': ['已满 · 候补 {n}', 'Full · {n} waiting'], 'hz.pg.left': ['剩 {n} 个名额', '{n} places left'],
  'hz.ph.signing': ['报名中', 'Signing up'], 'hz.ph.full': ['已满', 'Full'],
  'hz.ph.review': ['审核中', 'Being checked'], 'hz.ph.closed': ['报名已截止', 'Sign-ups closed'], 'hz.ph.started': ['进行中', 'Happening now'],
  'hz.ph.done': ['已结束', 'Over'], 'hz.ph.cancelled': ['已取消', 'Called off'], 'hz.ph.removed': ['已被平台下架', 'Taken down'],
  'hz.ph.folded': ['被举报，暂时隐藏', 'Hidden after reports'],
  'hz.mine.host': ['我发起的', 'Hosting'], 'hz.mine.going': ['已报名', 'Going'], 'hz.mine.pending': ['等发起人同意', 'Waiting for the host'],
  'hz.mine.wait': ['候补中', 'On the waiting list'], 'hz.mine.interested': ['感兴趣', 'Interested'], 'hz.mine.left': ['已退出', 'Left'],
  'hz.mine.declined': ['没通过', 'Not let in'], 'hz.mine.removed': ['被移出', 'Removed'], 'hz.mine.missed': ['没补上', 'No place came up'],
  'hz.fee.free': ['免费', 'Free'], 'hz.fee.aa': ['AA', 'Split'], 'hz.fee.pay': ['到场付', 'Pay there'], 'hz.fee.class': ['报名就是约名额', 'Booking a place'],
  'hz.store_mark': ['商家', 'Store'], 'hz.held_n': ['办过 {n} 次', 'Hosted {n}'],
  'hz.closes': ['{when} 报名截止', 'Sign-ups close {when}'],
  'hz.cat.food': ['美食饭局', 'Food & drinks'], 'hz.cat.sport': ['运动健身', 'Sports'], 'hz.cat.outdoor': ['户外出游', 'Outdoors'],
  'hz.cat.hobby': ['兴趣', 'Hobbies'], 'hz.cat.family': ['亲子', 'Family'], 'hz.cat.learn': ['讲座学习', 'Talks & learning'],
  'hz.cat.festival': ['节日聚会', 'Parties'], 'hz.cat.charity': ['公益志愿', 'Volunteering'], 'hz.cat.hometown': ['同乡老乡', 'Hometown'],
  'hz.cat.store': ['商家活动', 'Store events'], 'hz.cat.other': ['其他', 'Other'],
  // a meetup's page (HZ15–HZ17, HZ60)
  'hz.page': ['活动', 'Event'], 'hz.navigate': ['导航', 'Directions'], 'hz.going_n': ['{n} 人报名', '{n} going'],
  'hz.interested_n': ['{n} 人感兴趣', '{n} interested'], 'hz.at_least': ['至少 {n} 人成行', 'On with {n} or more'],
  'hz.no_money': ['平台不经手钱，别提前转账给不认识的人', 'We never handle the money. Do not pay strangers in advance'],
  'hz.stats': ['办过 {held} 次 · 去过的人 {people} · 临时取消 {late}', 'Hosted {held} · {people} went · {late} late call-offs'],
  'hz.host_store': ['这家店办的活动', 'An event of this store'],
  'hz.about': ['介绍', 'About'], 'hz.people': ['谁去', 'Who is going'], 'hz.people_hidden': ['发起人只显示人数', 'The host shows only how many'],
  'hz.plus_n': ['+{n}', '+{n}'], 'hz.talk': ['讨论', 'Talk'], 'hz.talk_all': ['全部', 'All'], 'hz.talk_none': ['还没有人说话，问问发起人吧', 'Nothing yet. Ask the host'],
  'hz.talk_go': ['去讨论', 'Join the talk'], 'hz.address': ['详细地址', 'Address'], 'hz.address_later': ['报名通过后能看到详细地址', 'You see the address once you are in'],
  'hz.private': ['私人地点', 'Private place'], 'hz.store_page': ['看店铺', 'See the store'],
  'hz.join': ['报名', 'Sign up'], 'hz.ask_join': ['申请报名', 'Ask to join'], 'hz.wait_join': ['候补', 'Join the waiting list'],
  'hz.interest': ['感兴趣', 'Interested'], 'hz.interest_on': ['已感兴趣', 'Interested'],
  'hz.closed_btn': ['报名已截止', 'Sign-ups closed'], 'hz.manage': ['管理', 'Manage'], 'hz.edit': ['修改', 'Edit'],
  'hz.leave': ['退出', 'Leave'], 'hz.leave_ok': ['确定退出这个活动？名额会给候补的人。', 'Leave this event? Your place goes to the waiting list.'],
  'hz.leave_late': ['现在退出算“临时退出”，会记一次。确定退出？', 'Leaving now counts as a late leave. Leave anyway?'],
  'hz.left': ['已退出', 'You left'], 'hz.share': ['分享', 'Share'],
  'hz.you_going': ['已报名', 'You are going'], 'hz.you_going_plus': ['已报名 · 你 + {n} 个朋友', 'Going · you + {n}'],
  'hz.you_pending': ['已申请，等发起人同意', 'Asked. Waiting for the host'], 'hz.you_wait': ['候补中，有人退出会自动补上', 'On the waiting list. You move up when someone leaves'],
  'hz.you_host': ['这是你发起的活动', 'You host this event'], 'hz.you_review': ['平台审核通过后大家才看得到', 'Others see it once the platform checked it'],
  'hz.next': ['接下来', 'What comes next'], 'hz.next.joined': ['报名成功', 'Signed up'], 'hz.next.close': ['报名截止，判断成行', 'Sign-ups close; is it on?'],
  'hz.next.close_sub': ['不够 {n} 人会自动取消，也会通知你', 'Called off if fewer than {n}; you are told'],
  'hz.next.eve': ['前一天晚上提醒', 'A reminder the evening before'], 'hz.next.soon': ['开始前 2 小时提醒', 'A reminder 2 hours before'],
  'hz.hide_me': ['不在名单上显示我', 'Keep me off the list'],
  'hz.moved': ['活动改到 {when}，还去吗？', 'The event moved to {when}. Still going?'], 'hz.still_go': ['还去', 'Still going'], 'hz.not_go': ['不去了', 'Not going'],
  'hz.ended': ['活动已结束', 'This event is over'], 'hz.cancelled': ['活动已取消', 'This event was called off'],
  'hz.why.host': ['发起人取消了：{note}', 'The host called it off: {note}'], 'hz.why.few': ['截止时人数不够，自动取消了', 'Not enough people by the deadline'],
  'hz.why.nobody': ['截止时没有人报名，自动取消了', 'Nobody signed up by the deadline'], 'hz.why.platform': ['违反社区规则，被平台下架', 'Taken down for breaking the rules'],
  'hz.why.review': ['平台没来得及看完，自动取消了', 'The platform did not look at it in time; it was called off'],
  'hz.groups_only': ['这是群里的活动，你看不到', 'This event is for some groups only'],
  'hz.sign_in': ['登录后报名', 'Sign in to sign up'],
  // the sheet to sign up (HZ16)
  'hz.j.title': ['报名 · {title}', 'Sign up · {title}'], 'hz.j.asks': ['{name} 问：{q}', '{name} asks: {q}'],
  'hz.j.answer_ph': ['你的回答', 'Your answer'], 'hz.j.answers_note': ['回答只有发起人看得到', 'Only the host sees your answers'],
  'hz.j.plus': ['带几个朋友', 'Friends you bring'], 'hz.j.plus_note': ['最多 {n} 个，占名额', 'Up to {n}; they take places'],
  'hz.j.fee': ['费用：{fee}。平台不经手钱，别提前转账给不认识的人。', 'Cost: {fee}. We never handle the money; do not pay strangers in advance.'],
  'hz.j.promise': ['我会准时到，来不了会提前退出', 'I will be on time, or leave in good time'],
  'hz.j.go': ['确认报名', 'Sign up'], 'hz.j.go_plus': ['确认报名（我 + {n} 个朋友）', 'Sign up (me + {n})'], 'hz.j.ask': ['发送申请', 'Send'],
  'hz.j.wait': ['加入候补', 'Join the waiting list'],
  'hz.j.done.going': ['报名成功', 'You are in'], 'hz.j.done.pending': ['已申请，等发起人同意', 'Asked. The host decides'],
  'hz.j.done.wait': ['已加入候补', 'You are on the waiting list'],
  // starting one (HZ1–HZ14)
  'hz.f.title_new': ['发起活动', 'Start an event'], 'hz.f.title_edit': ['修改活动', 'Edit the event'],
  'hz.f.step1': ['写清楚是什么', 'What it is'], 'hz.f.step2': ['时间、地点、人数', 'When, where, how many'], 'hz.f.step3': ['费用和谁能看到', 'Cost and who sees it'],
  'hz.f.next': ['下一步', 'Next'], 'hz.f.back': ['上一步', 'Back'], 'hz.f.publish': ['发出活动', 'Publish'], 'hz.f.save': ['保存修改', 'Save'],
  'hz.f.category': ['分类', 'Kind'], 'hz.f.cat_note': ['投资理财、招商、陪玩约会这类活动不能办', 'No investing, recruiting or paid dates'],
  'hz.f.cover': ['封面和图片', 'Cover and pictures'], 'hz.f.cover_note': ['第一张是封面；不传就用分类的插画', 'The first is the cover; without one the kind\'s picture is used'],
  'hz.f.photo_add': ['加图片', 'Add'], 'hz.f.photo_err': ['图片没传上，再试一次', 'The picture did not go up. Try again'],
  'hz.f.title': ['标题', 'Title'], 'hz.f.title_ph': ['例如 周六下午 BGC 羽毛球双打', 'For example Saturday badminton doubles'],
  'hz.f.intro': ['介绍', 'About'], 'hz.f.intro_ph': ['做什么、适合谁、要带什么', 'What you do, who it suits, what to bring'],
  'hz.f.when': ['开始时间', 'Starts'], 'hz.f.long': ['时长', 'Lasts'], 'hz.f.mins': ['{n} 分钟', '{n} min'], 'hz.f.hours': ['{n} 小时', '{n} h'],
  'hz.f.days': ['{n} 天', '{n} days'], 'hz.f.when_note': ['1 小时以后、90 天以内', 'From an hour on, within 90 days'],
  'hz.f.place': ['地点', 'Place'], 'hz.f.pk.public': ['公共地点', 'Public place'], 'hz.f.pk.store': ['一家店', 'A store'],
  'hz.f.pk.private': ['私人地点', 'Private place'], 'hz.f.pk.private_sub': ['通过才给地址', 'Address once let in'],
  'hz.f.pick_map': ['在地图上选点', 'Pick on the map'], 'hz.f.picked': ['已选点', 'Picked'], 'hz.f.place_name': ['地点名', 'Place name'],
  'hz.f.place_name_ph': ['大家看到的地点名，例如 BGC 羽毛球馆 3 号场', 'The name people see, for example BGC Court 3'],
  'hz.f.place_name_in': ['地点名，报名通过的人才看得到，例如 3 号楼 12B', 'The place\'s name, seen only by those let in, for example Unit 12B'],
  'hz.f.place_line': ['详细地址', 'Address'], 'hz.f.place_line_ph': ['报名通过的人才看得到', 'Only those let in see it'],
  'hz.f.store_q': ['搜店名', 'Search stores'], 'hz.f.store_none': ['附近没有找到这家店', 'No such store near'], 'hz.f.store_change': ['换一家', 'Change'],
  'hz.f.people': ['人数', 'People'], 'hz.f.max': ['最多', 'At most'], 'hz.f.max_note': ['含你自己，最多 {n}', 'You included; up to {n}'],
  'hz.f.min': ['至少几人成行', 'At least, or it is off'], 'hz.f.min_note': ['截止时不够就自动取消；不填就不限', 'Called off at the deadline if fewer; blank for no minimum'],
  'hz.f.plus': ['每人能带朋友', 'Friends each may bring'], 'hz.f.plus_note': ['朋友占名额', 'Friends take places'],
  'hz.f.close': ['报名截止', 'Sign-ups close'], 'hz.f.close_at': ['开始前 {n}', '{n} before'],
  'hz.f.fee': ['费用', 'Cost'], 'hz.f.fee_ph.aa': ['约 ₱250 / 人（场地费和球）', 'About ₱250 each (court and balls)'],
  'hz.f.fee_ph.pay': ['₱450 含饮料', '₱450 with a drink'],
  'hz.f.fee_note': ['只是说明，平台不收钱、不经手。活动上会写“别提前转账给不认识的人”。', 'Only words: we take and handle no money. The event says not to pay strangers in advance.'],
  'hz.f.approve': ['报名方式', 'How people sign up'], 'hz.f.direct': ['直接报名', 'Anyone signs up'], 'hz.f.ask': ['报名要我同意', 'I let people in'],
  'hz.f.questions': ['报名问题（选填）', 'Questions (optional)'], 'hz.f.question_ph': ['例如 你的水平？新手 / 会打 / 常打', 'For example your level?'],
  'hz.f.q_add': ['加一个问题', 'Add a question'], 'hz.f.q_note': ['不要问电话、微信、证件、住址', 'Do not ask for numbers, IDs or addresses'],
  'hz.f.audience': ['谁能看到', 'Who sees it'], 'hz.f.au.public': ['公开', 'Everyone'], 'hz.f.au.public_sub': ['广场能找到', 'In the plaza'],
  'hz.f.au.groups': ['只发到群里', 'My groups'], 'hz.f.au.link': ['拿到链接的人', 'Those with the link'],
  'hz.f.au_note': ['发出后只能放宽（链接 → 公开），不能收窄', 'Later it can only get wider (link → everyone)'],
  'hz.f.groups_none': ['你还没有自己的群', 'You have no groups of your own yet'],
  'hz.f.to_feed': ['同时发到动态', 'Post it in the feed too'], 'hz.f.to_feed_sub': ['动态里大家能看到、评论，卡片上直接报名', 'People see it, comment and sign up from its card'],
  'hz.f.words': ['发到动态时说一句（选填）', 'A line on the post (optional)'],
  'hz.f.list_shown': ['报名的人互相看得到', 'People going see each other'], 'hz.f.list_shown_sub': ['关掉就只显示人数', 'Off: only how many'],
  'hz.f.quota': ['你现在有 {open} 个还没结束的活动，最多 {max} 个', 'You have {open} events to come, {max} at most'],
  'hz.f.newbie': ['新号最多 {n} 人，发出后先审核再出现', 'A new account: {n} people at most, checked before it shows'],
  'hz.f.fixed': ['已经有人报名：分类、地点类型、带朋友不能改；时间地点最多改 2 次', 'People signed up: the kind, the kind of place and friends stay; time and place move twice at most'],
  'hz.f.ask_anyway': ['照样发出', 'Publish anyway'],
  'hz.f.need': ['先填好：{what}', 'Fill in first: {what}'],
  'hz.why.gate': ['先完成社区资料（昵称、年满 16 岁、同意社区规则）', 'Finish your community profile first'],
  'hz.why.muted': ['你现在被禁言，不能发起活动', 'You are muted and cannot start events'],
  'hz.why.off': ['你关掉了社区，不能发起活动', 'You turned the community off'],
  'hz.why.paused': ['社区暂停发言', 'The community is paused'], 'hz.why.closed': ['这里暂时不能发起活动', 'Events cannot be started here for now'],
  'hz.why.blocked': ['平台暂停了你发起活动', 'The platform keeps you from hosting events for now'],
  'hz.why.limit': ['你已经有 {n} 个还没结束的活动', 'You already have {n} events to come'],
  // the host's notes (HZ54)
  'hz.notes.title': ['发起人须知', 'Before you host'],
  'hz.notes.1': ['你对活动的真实性和现场安全负责；地点选公共场所更好', 'You answer for the event and its safety; a public place is best'],
  'hz.notes.2': ['不能借活动卖东西、拉人投资、招商，不能办陪玩约会', 'No selling, investing, recruiting or paid dates'],
  'hz.notes.3': ['费用只能写说明，不要让人提前转账给你', 'Write the cost only; never ask for money in advance'],
  'hz.notes.4': ['来不了要尽早取消；开始前 24 小时内取消会记一次“临时取消”', 'Call it off early; within 24 hours it counts as a late call-off'],
  'hz.notes.ok': ['我知道了', 'I understand'],
  // the host's page (HZ18–HZ22)
  'hz.m.title': ['管理活动', 'Manage the event'], 'hz.m.going': ['已报名', 'Going'], 'hz.m.pending': ['待同意', 'To let in'], 'hz.m.wait': ['候补', 'Waiting'],
  'hz.m.out': ['退出和没通过', 'Left and not let in'], 'hz.m.none': ['还没有人', 'Nobody yet'],
  'hz.m.approve': ['同意', 'Let in'], 'hz.m.decline': ['不同意', 'Decline'], 'hz.m.remove': ['移出', 'Remove'],
  'hz.m.remove_ok': ['把 {name} 移出这个活动？', 'Remove {name} from this event?'],
  'hz.m.late_leave': ['临时退出', 'Late leave'], 'hz.m.said_no': ['改时间后不去了', 'Not going after the move'],
  'hz.m.answers': ['回答', 'Answers'], 'hz.m.hidden': ['不在名单上显示', 'Off the list'],
  'hz.m.go': ['就这些人，去！', 'Go with these people'], 'hz.m.go_ok': ['把“至少几人”改成现在的 {n} 人，马上成行？', 'Make it on now with the {n} going?'],
  'hz.m.extend': ['延长截止', 'Put off the deadline'], 'hz.m.extend_to': ['延长到', 'Put off to'], 'hz.m.extend_note': ['只能延长一次，最晚开始前 30 分钟', 'Once, to half an hour before the start at most'],
  'hz.m.link': ['换链接', 'New link'], 'hz.m.link_ok': ['换了以后旧链接马上不能用，确定？', 'The old link stops working at once. Go on?'],
  'hz.m.link_done': ['链接已换', 'The link changed'],
  'hz.m.cancel': ['取消活动', 'Call it off'], 'hz.m.cancel_note': ['告诉大家为什么取消', 'Tell everyone why'],
  'hz.m.cancel_late': ['开始前 24 小时内取消会记一次“临时取消”', 'Within 24 hours of the start it counts as a late call-off'],
  'hz.m.cancel_go': ['确定取消', 'Call it off'], 'hz.m.done': ['好了', 'Done'],
  // sharing (HZ32)
  'hz.s.title': ['分享活动', 'Share the event'], 'hz.s.copy': ['复制链接', 'Copy link'], 'hz.s.copied': ['链接已复制', 'Link copied'],
  'hz.s.system': ['更多分享方式', 'More ways'], 'hz.s.qr': ['二维码', 'QR code'], 'hz.s.poster': ['保存海报', 'Save poster'],
  'hz.s.group': ['发到我的群聊', 'Send to my group'], 'hz.s.scan': ['扫码看活动、报名', 'Scan to see and sign up'],
  'hz.s.link_note': ['拿到链接的人登录就能报名，不用进群', 'Anyone with the link signs in and signs up; no group needed'],
  // one's own (HZ30)
  'hz.my.going': ['要参加', 'Going'], 'hz.my.interested': ['感兴趣', 'Interested'], 'hz.my.hosting': ['我发起的', 'Hosting'], 'hz.my.been': ['去过的', 'Been'],
  'hz.my.none': ['这里还没有活动', 'Nothing here yet'], 'hz.my.find': ['去看看附近的活动', 'See events near you'],
  'hz.my.intro': ['报名、感兴趣、你发起的和去过的活动都在这里', 'Events you go to, like, host and went to'],
  // the card in chats and posts (HZ31, HZ33)
  'hz.card.see': ['看活动', 'See event'],
  'hz.e.gone': ['活动不存在或已删除', 'No such event'], 'hz.e.groups': ['这是群里的活动，你看不到', 'This event is for some groups only'],
  'hz.e.not_host': ['只有发起人能这么做', 'Only its host can do this'], 'hz.e.over': ['活动已结束或已取消', 'The event is over or called off'],
  'hz.e.closed': ['报名已截止', 'Sign-ups are closed'], 'hz.e.started': ['活动已经开始了', 'It has started'],
  'hz.e.notes': ['先看一遍发起人须知', 'Read “Before you host” first'], 'hz.e.off': ['这里暂时不能发起活动', 'Events cannot be started here'],
  'hz.e.ask': ['报名问题不要问联系方式和证件', 'Do not ask for numbers or ID papers'],
  'hz.e.limit': ['同时最多 {n} 个还没结束的活动', 'At most {n} events to come at once'],
  'hz.e.limit_new': ['新号同时最多 {n} 个活动', 'A new account hosts {n} event at a time'],
  'hz.e.blocked': ['平台暂停了你发起活动', 'The platform keeps you from hosting events'],
  'hz.e.blocked_until': ['平台暂停了你发起活动，到 {day}', 'The platform keeps you from hosting events until {day}'],
  'hz.e.forbidden': ['这类活动不能在这里办（{word}）', 'This kind of event may not be held here ({word})'],
  'hz.e.store': ['这家店不能选', 'That store cannot be picked'], 'hz.e.host': ['你是发起人', 'You host it'],
  'hz.e.not_let_in': ['发起人没有通过你的报名', 'The host did not let you in'], 'hz.e.answers': ['先回答发起人的问题', 'Answer the host\'s questions first'],
  'hz.e.person': ['这个人不在活动里', 'They are not in this event'], 'hz.e.full': ['人满了，先把人数加大', 'It is full; take more people first'],
  'hz.e.fixed': ['有人报名以后，分类、地点类型、带朋友不能改', 'With people signed up, the kind, the kind of place and friends stay'],
  'hz.e.narrower': ['谁能看到只能放宽', 'Who sees it can only get wider'], 'hz.e.fewer': ['最多几人只能加大', 'It can only take more people'],
  'hz.e.more_needed': ['至少几人只能减小', 'It can only need fewer people'], 'hz.e.earlier': ['截止时间只能延后', 'The deadline can only be put off'],
  'hz.e.too_late': ['开始前 2 小时内不能改时间地点', 'Time and place stay within 2 hours of the start'],
  'hz.e.moves': ['时间地点已经改过 2 次', 'Time and place were changed twice already'],
  'hz.e.on': ['已经成行了', 'It is on already'], 'hz.e.too_few': ['至少要 3 人', 'An event is for 3 people at least'],
  'hz.e.extended': ['截止时间已经延长过一次', 'The deadline was put off once already'],
  'hz.e.not_link': ['只有“拿到链接的人”的活动能换链接', 'Only an event for those with its link gets a new link'],
  'hz.e.post': ['活动帖跟着活动走，要改就改活动', 'The event\'s post goes with it; change the event'],
  'hz.e.daily': ['今天发起的活动到上限了（{n} 个）', 'You started {n} events today, the most'],
  'hz.e.checkin_shut': ['签到时间是开始前 1 小时到结束后 24 小时', 'Check-in is from an hour before the start to a day after the end'],
  'hz.e.checkin_off': ['这个活动没开签到', 'This event has no check-in'],
  'hz.e.checkin_code': ['签到码过期了，再扫一次发起人的码', 'The code is old. Scan the host\'s code again'],
  'hz.e.not_going': ['只有已报名的人能签到', 'Only people going can check in'],
  'hz.e.noshow_shut': ['结束后 24 小时内才能标“没来”', 'No-shows are marked within a day after the end'],
  'hz.e.arrived': ['这个人已经签到了', 'They checked in'], 'hz.e.pass': ['没有人是这个签到码', 'Nobody going has this code'],
  'hz.e.noshow_said': ['已经说明过了，或者超过了 7 天', 'Said already, or 7 days went by'],
  'hz.e.noshow_done': ['平台已经处理过这一条“没来”了，不能再改', 'The platform has already looked at this no-show; it stays as decided'],
  'hz.e.shots': ['一场活动每人最多发 {n} 条照片，先删掉一条再发', 'One person shares at most {n} photo posts of an event. Delete one first'],
  'hz.e.no_shot': ['去了的人和发起人才能晒，结束后 30 天内', 'Those who went and the host share photos, within 30 days of the end'],
  // the day and after (HZ24, HZ34–HZ37, HZ60)
  'hz.first_host': ['第一次发起', 'First event'],
  'hz.went': ['去了 {n} 人', '{n} went'], 'hz.see_shots': ['看照片', 'See photos'],
  'hz.cal': ['加到日历', 'Add to calendar'], 'hz.cal.ics': ['日历文件（苹果、Outlook 等）', 'Calendar file (Apple, Outlook and others)'],
  'hz.cal.google': ['Google 日历', 'Google Calendar'],
  'hz.cal.note': ['改了时间以后再加一次，日历里的会跟着更新', 'Add it again after a change and your calendar updates'],
  'hz.ci.my': ['我的签到码', 'My check-in code'],
  'hz.ci.my_note': ['到了扫{name}的签到码，或者给{name}扫这个', 'When you get there, scan {name}\'s code or let {name} scan this'],
  'hz.ci.from': ['{when} 起能签到', 'Check-in opens {when}'], 'hz.ci.here': ['已签到 {time}', 'Checked in {time}'],
  'hz.ci.im_here': ['我到了', 'I am here'], 'hz.ci.done': ['签到成功', 'Checked in'],
  'hz.ci.scanned': ['你扫了发起人的签到码', 'You scanned the host\'s code'],
  'hz.ci.not_going': ['你没有报名这个活动，不能签到', 'You are not going, so you cannot check in'],
  'hz.ci.sign_in': ['登录后签到', 'Sign in to check in'],
  'hz.ci.open': ['签到', 'Check-in'], 'hz.ci.title': ['签到 · 已到 {n} / {all}', 'Check-in · {n} of {all} here'],
  'hz.ci.code': ['签到码', 'Check-in code'], 'hz.ci.left': ['{s} 秒后换一个码', 'A new code in {s}s'],
  'hz.ci.code_note': ['到了的人用手机相机扫这个码，点“我到了”。每 60 秒换一次，拍照转发没用。', 'People scan this with their phone camera and tap “I am here”. It changes every 60 seconds, so a photo of it is no use.'],
  'hz.ci.list': ['名单', 'List'], 'hz.ci.counts': ['已到 {n} · 没到 {m}', '{n} here · {m} not yet'],
  'hz.ci.scan': ['扫大家的码', 'Scan their codes'], 'hz.ci.pass_ph': ['输入 4 位签到码', 'Type a 4-digit code'], 'hz.ci.take': ['签到', 'Check in'],
  'hz.ci.mark': ['到了', 'Here'], 'hz.ci.not_yet': ['还没到', 'Not here yet'], 'hz.ci.undo': ['撤销', 'Undo'],
  'hz.ci.how.scan': ['{time} 扫码', '{time} scanned'], 'hz.ci.how.pass': ['{time} 签到码', '{time} by code'], 'hz.ci.how.list': ['{time} 点了到了', '{time} ticked'],
  'hz.ci.passed': ['{name} 签到了', '{name} checked in'], 'hz.ci.no_camera': ['打不开相机，输入签到码吧', 'No camera. Type the code instead'],
  'hz.ci.shut': ['签到时间：开始前 1 小时到结束后 24 小时', 'Check-in: from an hour before the start to a day after the end'],
  'hz.ci.off_note': ['这个活动没开签到', 'This event has no check-in'],
  'hz.ns.mark': ['没来', 'No-show'], 'hz.ns.marked': ['已标没来', 'Marked no-show'],
  'hz.ns.ok': ['把 {name} 标成“没来”？会通知 TA，TA 可以说明。', 'Mark {name} as a no-show? They are told and may say why.'],
  'hz.ns.tip': ['结束后 24 小时内，可以把“报名了、没签到、也没退出”的人标“没来”。最近多次没来的人，之后一段时间报名都要发起人同意。', 'Within a day after the end you may mark people who signed up, did not check in and did not leave as no-shows. Those who miss often must be let in by hosts for a while.'],
  'hz.ns.noshows': ['近期没来 {n} 次', '{n} recent no-shows'],
  'hz.ns.you': ['发起人标了你“没来”', 'The host marked you as a no-show'],
  'hz.ns.say_ph': ['比如：我到了，发起人没看到我', 'For example: I was there; the host did not see me'],
  'hz.ns.say_go': ['提交说明', 'Send'], 'hz.ns.say_until': ['{day} 前可以说明，平台会看', 'You may say why until {day}; the platform reads it'],
  'hz.ns.said': ['已提交说明，等平台处理', 'Sent. The platform will look at it'],
  'hz.ns.lifted': ['平台看了你的说明，撤销了“没来”', 'The platform read it and took the no-show back'],
  'hz.ns.kept': ['平台看了你的说明，“没来”保留', 'The platform read it; the no-show stays'],
  'hz.ns.late': ['说明的时间已经过了', 'The time to say why is over'],
  'hz.sh.title': ['活动照片', 'Photos'], 'hz.sh.none': ['还没有照片', 'No photos yet'], 'hz.sh.go': ['晒一晒', 'Share photos'],
  'hz.sh.sheet': ['晒一晒 · {title}', 'Share photos · {title}'], 'hz.sh.body_ph': ['说一句（选填）', 'Say something (optional)'],
  'hz.sh.feed': ['同时发到动态', 'Post in the feed too'], 'hz.sh.feed_sub': ['带活动卡，算今天的一条发言', 'With the event\'s card; counts as one of today\'s posts'],
  'hz.sh.send': ['发出', 'Share'], 'hz.sh.sent': ['已发出', 'Shared'], 'hz.sh.checking': ['审核中', 'Being checked'],
  'hz.sh.fold': ['折叠', 'Fold'], 'hz.sh.unfold': ['展开', 'Show'], 'hz.sh.folded': ['已折叠，只有你和作者看得到', 'Folded: only you and its writer see it'],
  'hz.sh.who': ['去了的人和发起人能晒照片', 'Those who went and the host share photos'],
  'hz.sh.badge': ['活动照片 · {title}', 'Event photos · {title}'],
  'hz.f.checkin': ['当天签到', 'Check-in on the day'],
  'hz.f.checkin_sub': ['到场的人扫你的签到码点“我到了”。开了能知道谁真的来了、能送签到券', 'People who come scan your code and tap "I am here". With it you know who really came, and can give a coupon for coming'],
  'hz.f.checkin_sub_lv': ['到场的人扫你的签到码点“我到了”。开了能知道谁真的来了、能送签到券，去过的人和你才会涨成长值', 'People who come scan your code and tap "I am here". With it you know who really came, can give a coupon for coming, and those who came and you grow in level'],
  // again and its group (HZ38–HZ42)
  'hz.f.weeks': ['每周重复', 'Every week'],
  'hz.f.weeks_none': ['不重复', 'Just once'],
  'hz.f.weeks_n': ['每周一次，共 {n} 周', 'Weekly, for {n} weeks'],
  'hz.f.weeks_note': ['每一场都是单独的活动、单独报名。每场开始前 7 天自动开下一场的报名，你可以跳过某一周或停掉', 'Each week is its own event with its own sign-ups. The next one opens 7 days before it starts; you may skip a week or stop'],
  'hz.f.group': ['开活动群', 'Event group'],
  'hz.f.group_sub': ['报名的人自动进；想来的人也能先进群问问', 'Those going are in it; those who want to come may join first and ask'],
  'hz.f.title_again': ['再办一次', 'Hold it again'],
  'hz.f.again_note': ['照上次的填好了，选个新时间就行。发出后，上次去的人会收到通知', 'Filled in from last time: pick a new time. Those who went last time will hear of it'],
  'hz.series': ['每周一次 · 第 {no}/{weeks} 场', 'Weekly · {no} of {weeks}'],
  'hz.group_go': ['进活动群', 'Open the event group'],
  'hz.group_note': ['报名的人会自动进活动群', 'Those going are in its group'],
  'hz.again_tell': ['{name} 再办活动时通知我', 'Tell me when {name} holds one again'],
  'hz.j.group': ['进活动群', 'Join the event group'],
  'hz.j.group_note': ['报名去了就进群，退出活动就退出群', 'In once you are going; leaving the event leaves the group'],
  'hz.m.again': ['再办一次', 'Hold it again'],
  'hz.m.group': ['活动群', 'Event group'],
  'hz.m.group_note': ['报名的人自动进群；想来的人也能先进群问问，到点没报名自动移出。活动结束 7 天后群自动解散，在那之前你可以留下这个群', 'Those going are in it; those who want to come may join first, and are let go if they have not signed up in time. It closes 7 days after the event; before then you may keep it'],
  'hz.m.group_on': ['开活动群', 'Open a group'],
  'hz.m.group_off': ['关掉活动群', 'Close the group'],
  'hz.m.group_off_ok': ['关掉活动群？群会马上解散，群里的人不能再发言', 'Close the group? It closes at once and nobody can speak in it'],
  'hz.m.group_open': ['进群', 'Open it'],
  'hz.m.group_keep_ok': ['留下这个群？群友会被问要不要留下，没点“留下”的到时候退出。留下以后它是普通的群，算在你建的群数里', 'Keep the group? Members are asked whether they stay, and who does not leaves in time. It then is an ordinary group, one of yours'],
  'hz.m.series': ['每周重复 · 第 {no}/{weeks} 场', 'Every week · {no} of {weeks}'],
  'hz.m.series_next': ['第 {no} 场 {when}，开始前 7 天自动开报名', 'Week {no}, {when}: sign-ups open 7 days before'],
  'hz.m.series_skipped': ['第 {no} 场（{when}）会跳过', 'Week {no} ({when}) is skipped'],
  'hz.m.skip': ['跳过这一场', 'Skip it'],
  'hz.m.unskip': ['不跳过了', 'Hold it after all'],
  'hz.m.stop': ['停掉每周重复', 'Stop the weekly events'],
  'hz.m.stop_ok': ['停掉每周重复？以后不再自动开新的一场，已经开了报名的照常', 'Stop? No more weeks will open; those already open go on'],
  'hz.m.stopped': ['每周重复已停', 'The weekly events are stopped'],
  'hz.m.series_done': ['每周重复的场次都开完了', 'All the weeks are out'],
  'hz.e.again': ['只能再办一次自己发起的、已经结束或取消的活动', 'Only one of yours that is over or called off can be held again'],
  'hz.e.series_done': ['每周重复的场次都开完了', 'All the weeks are out'],
  'hz.e.group_store': ['活动群只给这场活动用：不能设成默认群，也没有群码', "An event group is the event's alone: it cannot be the default and has no group code"],
  'hz.e.group_fixed': ['活动群不能发邀请链接，也不能转让', 'An event group has no invite links and is not handed over'],
  'hz.e.group_keep': ['活动结束后、群解散前才能留下这个群', 'The group is kept after the event and before it closes'],
  'hz.e.group_none': ['这个活动没有活动群', 'This event has no group'],
})

// a store's (docs/MEETUP_DESIGN.md §9): a class's places, its goods, the coupon of checking in, its fans' group, a group order
extend({
  'hz.store_soon': ['近期活动', 'Coming up'],
  'hz.class.fee_left': ['{price} · 剩 {n} 个名额', '{price} · {n} places left'], 'hz.class.fee_full': ['{price} · 名额满了，可以排候补', '{price} · full, the waitlist is open'],
  'hz.class.join': ['报名 {price}', 'Sign up · {price}'], 'hz.class.wait': ['排候补', 'Join the waitlist'],
  'hz.class.note': ['报名就是约这节课的名额：生成服务订单，到店签到后结账，取消照课程的规则', 'Signing up books a place in the class: a service order, paid at the store after checking in; cancelling goes by the class'],
  'hz.class.booked': ['约好了，到店签到后结账', 'Booked. Pay at the store after checking in'],
  'hz.class.waiting': ['已排上候补，有名额会自动补上并通知你', 'On the waitlist: a place that comes up is yours, and we tell you'],
  'hz.class.leave_ok': ['退出就是取消这节课的名额，照课程的取消规则（太晚取消可能扣次卡）。确定退出？', 'Leaving gives up your place in the class, by its rules (a late cancel may use a visit of your card). Leave?'],
  'hz.class.name': ['用谁的名字约', 'Name for the booking'], 'hz.class.name_ph': ['不填就用社区昵称', 'Your community name if empty'],
  'hz.class.wait_ok': ['名额满了，我愿意排候补（补上时才建订单）', 'Full: put me on the waitlist (the order is made when a place comes up)'],
  'hz.class.order': ['看订单', 'View the order'],
  'hz.coupon.threshold': ['满 {min} 减 {off}', '{off} off {min}+'], 'hz.coupon.off': ['立减 {off}', '{off} off'], 'hz.coupon.delivery': ['配送费减 {off}', '{off} off delivery'],
  'hz.coupon.days': ['{n} 天有效', 'good for {n} days'],
  'hz.coupon.at_checkin': ['签到送券：{what}', 'Check in for a coupon: {what}'], 'hz.coupon.given': ['已领到，在“我的优惠”里', 'Got it, in My offers'],
  'hz.fans_go': ['进店铺粉丝群', 'Join the store\'s fan group'],
  'hz.go_order': ['一起点吃的：拼单', 'Order together: group order'], 'hz.go_order_sub': ['点进去照拼单的规矩加商品、下单', 'Add what you want and order, by the group order\'s rules'],
  'hz.items': ['本店推荐', 'From the store'],
  'hz.f.go': ['挂拼单（选填）', 'A group order (optional)'], 'hz.f.go_ph': ['粘贴你开的拼单链接', 'Paste the link of a group order you started'],
  'hz.f.go_note': ['报名的人在活动页点进拼单一起点外卖，比如送到公园', 'Those going order together from the event\'s page, say to the park'],
  'hz.f.go_bad': ['这不像拼单链接（…/go/xxxx）', 'That does not look like a group order link (…/go/xxxx)'],
  'hz.ci.how.class': ['{time} 课程签到', '{time} at the class desk'],
  'hz.e.promo': ['这看起来是优惠，请到“优惠活动”里发', 'This looks like an offer: post it in Offers'],
  'hz.e.store_place': ['商家的活动只能在本店或公共地点', 'A store\'s event is at the store or a public place'],
  'hz.e.goods': ['只能挂本品牌在卖的商品，最多 6 件', 'Only goods the brand sells, 6 at most'],
  'hz.e.coupon': ['这张券不能用：只能选本品牌进行中的领券或粉丝群券', 'Pick a coupon of the brand still being given out'],
  'hz.e.go_code': ['这个拼单不能挂：只能挂自己开着的拼单', 'Only an open group order of your own'],
  'hz.e.no_fans': ['本品牌还没有粉丝群', 'The brand has no fan group'],
  'hz.e.class_fixed': ['课程活动的名额到开课前都占着，不能提前成行或延长截止', 'A class\'s places stay taken until it starts'],
  'hz.e.class_taken': ['这节课已经挂在另一个活动上了', 'This session is on another event already'],
  'hz.e.class_unknown': ['找不到这节课程场次', 'No such session'],
  'hz.e.class_here': ['你已经到店签到了，要取消名额请找店员', 'You are checked in at the store already: ask its staff to give the seat up'],
  'hz.e.class_off': ['课程活动要在课表里取消那一节，活动会跟着取消', 'Cancel the session in the timetable; the event follows'],
  'hz.e.class_desk': ['课程活动的名单在“服务 → 课程”里管', 'A class\'s people are managed in Services → Classes'],
  'hz.e.checkin_class': ['课程活动在前台给课程签到', 'A class\'s check-in is at the class desk'],
  'hz.e.brand': ['这个品牌不能发活动', 'This brand cannot hold events'],
})

// v0.2 (docs/MEETUP_GROUP_DESIGN.md): check-in the host's choice (HZ69–HZ75), the group before signing up (HZ76–HZ91)
extend({
  // the form (HZ69, HZ76)
  'hz.f.group_card': ['活动群', 'Event group'], 'hz.f.optional': ['选填', 'optional'],
  'hz.f.group_ask': ['进群要我同意', 'I let people in'],
  'hz.f.group_ask_sub': ['报名的人不用同意，直接进', 'Those who sign up come in without asking'],
  'hz.f.group_hours': ['几小时内没报名就移出', 'Hours to sign up before being let go'],
  'hz.f.group_hour': ['{n} 小时', '{n} h'],
  'hz.f.group_note': ['先进群的人到点没报名会自动移出，报名截止时没报名的也一起移出。在家里办的、报名要同意的活动，“进群要我同意”默认打开。', 'Those who join first and do not sign up in time are let go, and all not signed up go when sign-ups close. For an event at home or one you approve, "I let people in" is on unless you turn it off.'],
  // the page (HZ78–HZ85)
  'hz.pg.group': ['活动群 · {n} 人在聊', 'Event group · {n} talking'],
  'hz.pg.group_sub': ['{signed} 人已报名 · 想来的人能先进群问问，{hours} 小时内报名就能留下', '{signed} going · join first and ask; sign up within {hours} h to stay'],
  'hz.pg.group_join': ['先进群聊聊', 'Join the chat first'], 'hz.pg.group_ask': ['申请进群', 'Ask to join'],
  'hz.pg.group_asked': ['已申请，等{name}同意 · 也可以直接报名', 'Asked; {name} decides · or just sign up'],
  'hz.pg.group_withdraw': ['撤回', 'Take back'],
  'hz.pg.group_out': ['报名后自动进群', 'Sign up and you are in it'],
  'hz.pg.group_full': ['群里人满了，报名就能进群', 'The group is full: sign up to come in'],
  'hz.pg.group_pre': ['你在活动群里，还没报名 · {left}', 'In the event group, not signed up · {left}'],
  'hz.pg.group_pre_go': ['去群里', 'Open it'],
  'hz.pg.left_h': ['还有 {n} 小时', '{n} h left'], 'hz.pg.left_m': ['还有 {n} 分钟', '{n} min left'],
  'hz.gs.who': ['活动群 · {n} 人（{signed} 人已报名）· 群主 {name}', 'Event group · {n} people ({signed} going) · host {name}'],
  'hz.gs.time': ['进群 {hours} 小时内报名，就能留在群里（到{until}）；不然会自动移出。报名截止（{closes}）时没报名的也会移出。', 'Sign up within {hours} h of joining to stay (until {until}); else you are let go. All not signed up go when sign-ups close ({closes}).'],
  'hz.gs.time_close': ['报名截止（{closes}）前报名，就能留在群里；不然截止时会自动移出。', 'Sign up before sign-ups close ({closes}) to stay; else you are let go then.'],
  'hz.gs.talk': ['能看进群以后的聊天、能说话；报名以后才能私聊群友。', 'You read what is said after you join and may speak; private chats with members come once you sign up.'],
  'hz.gs.seen': ['群友看得到你“还没报名”，看不到你的手机号。', 'Members see you have not signed up, never your number.'],
  'hz.gs.safe': ['这是顾客自己发起的活动群，不是平台的群。不要在群里转账，AA 的钱到了现场再给。', 'This group is a customer\'s, not the platform\'s. Never send money in it: split costs on the day.'],
  'hz.gs.ask': ['这个群进群要{name}同意。同意以后 {hours} 小时内报名就能留下。', '{name} lets people into this group. Once in, sign up within {hours} h to stay.'],
  'hz.gs.note': ['写一句话，让{name}知道你是谁（50 字内，选填）', 'A line so {name} knows who you are (50 characters, optional)'],
  'hz.gs.go': ['进群', 'Join'], 'hz.gs.ask_go': ['申请进群', 'Ask to join'],
  'hz.gs.direct': ['不想等？直接报名', 'Rather not wait? Sign up'],
  'hz.gs.direct_sub': ['报名就算“报了名”，以后自动进群，不用再申请', 'Signed up, you are in the group without asking'],
  'hz.gs.asked': ['已申请，等发起人同意', 'Asked. The host decides'],
  // the host's page (HZ70, HZ72, HZ77, HZ79)
  'hz.m.ci_off': ['当天签到 · 没开', 'Check-in · off'], 'hz.m.ci_on': ['打开', 'Turn on'],
  'hz.m.ci_stop': ['关掉签到', 'Turn check-in off'], 'hz.m.ci_stop_ok': ['关掉签到？报名的人不会收到通知', 'Turn check-in off? Nobody is told'],
  'hz.m.ci_coupon': ['送券要签到，去掉券才能关', 'The coupon needs check-in: take the coupon off to turn it off'],
  'hz.ns.tip_free': ['没开签到：结束后 24 小时内，在名单里把报了名却没来的人标“没来”（默认大家都算去了）。最近多次没来的人，之后一段时间报名都要发起人同意。', 'No check-in: within a day after the end, mark those who signed up and did not come as no-shows (everyone else counts as there). Those who miss often must be let in by hosts for a while.'],
  'hz.m.g.signed': ['已报名', 'Going'], 'hz.m.g.pre': ['还没报名', 'Not signed up'], 'hz.m.g.asks': ['进群申请', 'Asking'],
  'hz.m.g.ask': ['进群要我同意', 'I let people in'],
  'hz.m.g.hours': ['几小时内没报名就移出', 'Hours to sign up'], 'hz.m.g.hours_sub': ['改了只管以后进群的人', 'A change counts for those who join after it'],
  'hz.m.g.pre_sub': ['只有你和他自己看得到剩多少时间', 'Only you and they see the time left'],
  'hz.m.g.joined': ['{when} 进群', 'joined {when}'],
  'hz.m.g.remove': ['移出', 'Remove'],
  'hz.m.g.remove_ok': ['把 {name} 移出活动群？这个活动 TA 不能再先进群，报名了会自动回来', 'Remove {name}? They cannot join this event\'s group first again; signing up brings them back'],
  'hz.m.g.asks_sub': ['48 小时或报名截止没处理自动作废', 'Lapses after 48 hours or when sign-ups close'],
  'hz.m.g.approve': ['同意', 'Let in'], 'hz.m.g.decline': ['不同意', 'Decline'],
  'hz.m.g.ask_note': ['同意以后 TA 进群，从那一刻起 {hours} 小时内要报名。不同意不告诉原因，7 天内不能再申请这个群。TA 也可以不等你，直接报名：报名的人自动进群，不用申请。', 'Let in, they have {hours} h from then to sign up. A no is not explained, and they cannot ask again for 7 days. They may also just sign up: those going are in it without asking.'],
  'hz.m.g.none': ['群里的人都报名了', 'Everyone in the group is going'],
  'hz.e.pre_out': ['你被移出过这个活动群，报名后会自动进群', 'You were let go from this group: sign up and you are in it'],
  'hz.e.pre_full': ['群里还没报名的人满了，报名就能进群', 'The group has as many not signed up as it takes: sign up to come in'],
  'hz.e.pre_many': ['你已经在 {n} 个活动群里还没报名，先报名或退出别的活动群', 'You are in {n} event groups without signing up: sign up or leave one first'],
  'hz.e.checkin_taken': ['已经有人签到了，签到不能关', 'People checked in already: check-in stays on'],
  'hz.e.coupon_checkin': ['送券要签到，先去掉签到送券才能关', 'The coupon is given at check-in: take the coupon off first'],
})
