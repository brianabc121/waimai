// 房屋 (docs/HOMES_DESIGN.md): what the channel, a home's page, listing one
// and 我的房源 read and send, and their texts. Texts are [zh, en]; the other
// languages are in locales/. The prefix is fy.; the platform's tab is
// views/admin/community/homesAdmin.ts (ad.fy.). Asking about a home
// (聊一聊) is a conversation of the second-hand ones (/me/deals/:id).
// The prices, deposits and 入住先付 are only shown: the platform takes no
// money (§17.7), and the server sums them (HouseUpfront, per_sqm).
import { ApiError, del, get, newKey, post, put } from './api'
import { SQFT } from './homeSize'
import { extend, intlTag, locale, t } from './i18n'
import { LANGS } from './langs'
import { mall } from './mall'
import { money } from './moneyFmt'
import { communityError, type PostFace, type PostMedia } from './posts'
import type { PostPhoto } from './plaza'
import type { HouseMode } from './homesNav'
import type { HouseSeen, HouseViewing } from './homesMore'
import type { HousePlace, HousePlaceKm, HouseSame } from './homesMap'
import './homesNav'
import type { ListingAd } from './tgAd'

export type { HouseMode }
export type HouseDeal = 'rent' | 'sale' | 'biz'
export type HousePhase = 'open' | 'talking' | 'done' | 'off' | 'expired'
// a number as a home's page shows it (FY56, FY58): what the country calls
// it (PRC REB), the number, the day the platform checked it, where to look it up
export interface HouseLicense { name: string; number: string; checked_at?: string; url?: string }
// a store's (FY54, FY56): who handles the home, the store's number
export interface HouseLister { kind: string; role: string; face: PostFace; joined?: string; listed?: number
  agent?: { name: string; no?: HouseLicense }; store_no?: HouseLicense }
export interface HouseCard {
  code: string; deal: HouseDeal; kind: string; title: string; price: number; currency: string; was_price?: number
  per_sqm?: number; upfront?: number; advance_months?: number; deposit_months?: number
  beds: number; baths: number; size_sqm: number; floor_band?: string; building?: string; tower?: string; area?: string
  cover?: PostPhoto; photos: number; plans?: boolean; video_secs?: number; tags: string[]; lister: HouseLister
  phase: HousePhase; move_in?: string; first_at: string; updated_at: string; distance_km?: number; fav?: boolean
  // sqft where its country shows square feet (FY72)
  area_unit?: string
  // a shop's or an office's (FY17): rented, sold or 转让, and what is handed over costs
  biz_deal?: string; transfer_fee?: number
  // people said it is rented or sold (FY50): the yellow bar
  said_gone?: boolean
  // a store pays for it to be here (docs/LISTING_ADS_DESIGN.md TG69)
  ad?: ListingAd
  // its building's page, /homes/b/<code> (FY75)
  building_code?: string
  // the platform looked at its papers (产权已核验, FY59)
  papers?: HousePapers
}
// a home's mark (FY59): the title (title), a sublet's lease (lease), a store's mandate (mandate)
export interface HousePapers { kind: 'title' | 'lease' | 'mandate'; at: string; until: string }
// from: the place the distances are from (离公司, FY78)
export interface HousePage { homes: HouseCard[]; more: boolean; next?: number; mode: HouseMode;
  // how many are out; over: more than that. Of a search with the first page only
  total: number; over?: boolean; currency?: string; from?: HousePlace }
export interface HousesHome { mode: HouseMode; country?: string; currency?: string; rent: number; sale: number; biz: number }
export interface HouseFee { how: string; amount?: number }
export interface HouseAgentFee { how: string; tenths?: number; amount?: number; note?: string }
export interface HouseFees { assoc: HouseFee; utilities: HouseFee; internet: HouseFee; parking: HouseFee; agent_fee: HouseAgentFee }
export interface HouseRoommates { people: number; gender: 'any' | 'female' | 'male'; bath: 'own' | 'shared' }
export interface HouseUpfront { advance: number; deposit: number; agent_fee: number; total: number }
export interface HouseMine { status: string; flags: string[]; expires_at: string; talking_until?: string; views: number; favs: number; chats: number; reveals: number
  post_id?: number } // its post in the feed, once sent there (FY29)
export interface HouseDetail extends HouseCard {
  role: string; intro: string; lang?: string; floor?: number; street?: string; furnish: string; items: string[]; amenities: string[]
  cook: string; pets: string; roommates?: HouseRoommates; fees: HouseFees; upfront_of?: HouseUpfront
  title_type?: string; foreign_ok?: string; loan?: string; finish?: string; built_year?: number; tax_note?: string; sale_note?: string
  min_months?: number; view_times?: string; langs: string[]; photos_list: PostPhoto[]; plans_list: PostPhoto[]; videos: PostMedia[]
  point: { lat: number; lng: number; circle_m: number }; prices: { price: number; at: string }[]
  phone: boolean; messengers: string[]; published_at?: string; ended?: string; my_thread?: number; mine?: HouseMine
  card_id: number // what its card in a chat goes by (FY18)
  area_unit: string; mode: HouseMode
  // a home not built yet (FY16, FY58): the month it is handed over, its license, what it will look like
  handover?: string; presale_no?: HouseLicense; renders: PostPhoto[]
  frontage?: boolean; food_ok?: boolean
  // 看过的人说 (FY40), the lister missed visits of late (FY38), when people said it is gone (FY50),
  // what the reader said of it, the reader's visit (homesMore.ts)
  seen?: HouseSeen | null; lister_missed?: boolean; said_gone_at?: string; my_gone?: string; my_viewing?: HouseViewing
  // what the same kind asks in its building (FY77), how far from the reader's places (FY78; homesMap.ts)
  same?: HouseSame; places?: HousePlaceKm[]
}
export interface HouseNumber { phone: string; messengers: Record<string, string>; left?: number }
export interface MyHouse extends HouseCard { status: string; flags: string[]; expires_at: string; views: number; favs: number; chats: number; reveals: number; unread: number; check?: HouseCheckStatus }
// where a home's papers are (homesCheck.ts)
export type HouseCheckStatus = 'draft' | 'pending' | 'ok' | 'refused'
export interface HouseVideo { id: number; name: 'tour' | 'estate' | 'area' }
export interface HouseIn {
  deal: HouseDeal; kind: string; role: string
  building: string; tower: string; floor_band: string; floor: number | null; street: string; area: string; lat: number; lng: number
  beds: number; baths: number; size_sqm: number; furnish: string; items: string[]; amenities: string[]; cook: string; pets: string
  roommates: HouseRoommates | null; price: number; currency?: string; advance_months: number | null; deposit_months: number | null; fees: HouseFees
  title_type: string; foreign_ok: string; loan: string; finish: string; built_year: number | null; tax_note: string
  min_months: number | null; move_in: string; view_times: string; langs: string[]; title: string; intro: string; lang: string
  photos: PostPhoto[]; plans: PostPhoto[]; videos: HouseVideo[]; phone: string; messengers: Record<string, string>; show_phone: boolean; notes_ok: boolean
}
export interface HouseForm {
  country: string; mode: HouseMode; currency: string; area_unit: string
  advance_max: number; deposit_max: number; rent_line: number; line_advance: number; line_deposit: number
  sale_note: Record<string, string>; items: string[]; amenities: string[]
  photos_min: number; photos_max: number; plans_max: number; videos_max: number
  // what to do first: age, rules, name, avatar, notes, stopped
  need: string[]; age_min: number; stopped_until?: string; live: number; live_max: number; today: number; today_max: number; held: boolean
  new?: boolean // the account is new: live_max is a new one's
}
export interface SavedHouse { id: number; code: string; status: 'pending' | 'published'; flags: string[]; papers_gone?: boolean }
export interface HouseAsk {
  plaza?: number; far?: boolean; tab?: HouseDeal; kind?: string; min_price?: number; max_price?: number; beds?: string
  furnish?: string; pets?: boolean; cook?: boolean; short?: boolean; move?: string; video?: boolean; foreign?: boolean; checked?: boolean
  q?: string; sort?: string; offset?: number; biz_deal?: string
  // ads by the default order (TG63); seen: the ads' codes of the pages before (TG67)
  ads?: boolean; seen?: string
  // a part of the map, "s,w,n,e" (搜这一片, FY8); the place distances are from, 1 or 2 (FY78)
  box?: string; from?: number
}

export const HOUSE_TABS: HouseDeal[] = ['rent', 'sale', 'biz']
export const HOUSE_RENT_KINDS = ['whole', 'room', 'bed'] as const
export const HOUSE_ROLES = ['owner', 'family', 'sublet', 'roommate'] as const
// what only a store lists (FY17, FY58), and how it lists (FY54)
export const HOUSE_SALE_KINDS = ['ready', 'presale'] as const
export const HOUSE_BIZ_KINDS = ['shop', 'office', 'warehouse'] as const
export const HOUSE_BIZ_DEALS = ['rent', 'sale', 'transfer'] as const
export const HOUSE_STORE_ROLES = ['agent', 'developer', 'property', 'own'] as const
export const HOUSE_SORTS = ['new', 'near', 'price_asc', 'price_desc'] as const
export const HOUSE_BEDS = [0, 1, 2, 3] as const
// a city's homes for search engines and those who come from them (§23.9):
// /homes/rent/ph/makati, /homes/sale/ph/makati/2br; the bedrooms a slug names (3: three and more)
export const HOUSE_BED_SLUGS = ['studio', '1br', '2br', '3br'] as const
export const houseBedsOfSlug = (s?: string) => (HOUSE_BED_SLUGS as readonly string[]).indexOf(s ?? '')
export const homesCityPath = (deal: HouseDeal, c: { country: string; slug?: string }, beds = -1) =>
  !c.slug ? (deal === 'rent' ? '/homes' : '/homes/' + deal)
    : `/homes/${deal}/${c.country.toLowerCase()}/${c.slug}` + (beds >= 0 && beds <= 3 && deal !== 'biz' ? '/' + HOUSE_BED_SLUGS[beds] : '')
export const HOUSE_FURNISH = ['full', 'half', 'none'] as const
export const HOUSE_MESSENGERS = ['whatsapp', 'viber', 'wechat', 'line', 'telegram'] as const
export const HOUSE_VIDEO_NAMES = ['tour', 'estate', 'area'] as const
export const HOUSE_REPORTS = ['fake', 'fee', 'untrue', 'impersonate', 'sold', 'banned', 'discrim', 'harass', 'privacy', 'other'] as const
export const HOUSE_TITLE_MAX = 40
export const HOUSE_INTRO_MAX = 1000
// what each cost may be (FY12): '' is "没写"
const hows = (s: string) => s.split(' ')
export const HOUSE_FEE_HOWS: Record<'assoc' | 'utilities' | 'internet' | 'parking', string[]> = {
  assoc: hows('in extra'), utilities: hows('meter in fixed'), internet: hows('has own in'), parking: hows('in extra none'),
}

function query(a: Record<string, unknown>): string {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(a)) {
    if (v === undefined || v === null || v === '' || v === false) continue
    p.set(k, v === true ? '1' : String(v))
  }
  const s = p.toString()
  return s ? '?' + s : ''
}
const at = () => {
  const l = mall.loc
  return l && l.lat != null && l.lng != null ? { lat: l.lat, lng: l.lng } : {}
}
const one = (code: string) => '/homes/one/' + encodeURIComponent(code)
const C = '/customer/homes'
export const housesHome = (plaza?: number) => get<HousesHome>('/homes/home' + query({ plaza: plaza || undefined, ...at() }))
export const houseList = (a: HouseAsk) => get<HousePage>('/homes/list' + query({ ...at(), ...a, offset: a.offset || undefined }))
export const housePage = (code: string) => get<HouseDetail>(one(code) + query(at()))
export const revealHouse = (code: string) => post<HouseNumber>(one(code) + '/reveal', {})
export const chatHouse = (code: string, body: string, clientId: string) =>
  post<{ id: number }>(one(code) + '/chat', { body, client_id: clientId, lang: locale.value }, { 'Idempotency-Key': newKey() })
// what was done to a home since the page was opened: its heart, its phase, deleted.
// A list kept meanwhile shows it on the way back (HomesHome.vue)
type Done = { fav?: boolean; phase?: HousePhase; gone?: boolean }
export const houseDone = new Map<string, Done>()
const done = (code: string, d: Done) => { houseDone.set(code, { ...houseDone.get(code), ...d }) }
// homesFresh: a kept list's homes with what was done to them, without those taken off
export const homesOff = (h: HouseCard) => { const d = houseDone.get(h.code); return !!d?.gone || d?.phase === 'off' }
export function homesFresh(list: HouseCard[]): HouseCard[] {
  for (const h of list) { const d = houseDone.get(h.code); h.fav = d?.fav ?? h.fav; h.phase = d?.phase ?? h.phase }
  return list.filter(h => !homesOff(h))
}
// when one was last listed or rewritten: a list left before that is read again
let houseMadeAt = -1
export const houseMadeSince = (t: number) => houseMadeAt >= t
const made = <T>(r: T) => { houseMadeAt = performance.now(); return r }
export const favHouse = async (code: string, on: boolean) => { await put(one(code) + '/fav', { on }); done(code, { fav: on }) }
export const reportHouse = (code: string, reason: string, note: string) => post(one(code) + '/report', { reason, note })
// a store's page (FY55): its brand's homes out, and its license number
// seen: the brand's visits of 90 days and what those who went said (FY40)
// how many homes, "1000+" when a search has more than are counted (Q2 of docs/PLAZA_CHANNELS_PERF_DESIGN.md)
export const homesTotal = (p: { total: number; over?: boolean }) => t('fy.total', { n: p.over ? `${p.total}+` : p.total })
export interface BrandHomes { homes: HouseCard[]; more: boolean; total: number; store_no?: HouseLicense; seen?: { viewings: number; said: number; same_pct: number } }
export const brandHomes = (id: number, offset = 0) => get<BrandHomes>(`/homes/brands/${id}` + query({ ...at(), offset: offset || undefined }))
// where: the home's point once it has one, whose country says the currency and the caps
export const houseForm = (where?: [number, number] | null) => get<HouseForm>(`${C}/form` + query(where ? { lat: where[0], lng: where[1] } : at()))
export const myHouses = (tab: string) => get<{ homes: MyHouse[] }>(`${C}?tab=${tab}`).then(r => r.homes)
export const myHouseFavs = () => get<{ homes: HouseCard[] }>(`${C}/favs`).then(r => r.homes)
export const createHouse = (h: HouseIn, key: string) => post<SavedHouse>(C, h, { 'Idempotency-Key': key }).then(made)
export const myHouse = (code: string) => get<HouseIn>(`${C}/${encodeURIComponent(code)}`)
export const editHouse = (code: string, h: HouseIn) => put<SavedHouse>(`${C}/${encodeURIComponent(code)}`, h).then(made)
export const deleteHouse = async (code: string) => { await del(`${C}/${encodeURIComponent(code)}`); done(code, { gone: true }) }
export const setHousePhase = async (code: string, phase: 'open' | 'talking' | 'done' | 'off') => {
  await post(`${C}/${encodeURIComponent(code)}/phase`, { phase })
  done(code, { phase })
}
export const renewHouse = (code: string) => post(`${C}/${encodeURIComponent(code)}/renew`, {})
// 同时发到动态 (FY29): once a home, with a line of one's own or none
// what the feed answered: posted, waiting for the home itself, or looked at first
export const fedText = (status: string) => t(status === 'published' ? 'fy.feed.done' : status === 'waiting' ? 'fy.feed.waiting' : 'fy.feed.checking')
export const houseToFeed = (code: string, words = '') =>
  post<{ post_id: number; status: string }>(`${C}/${encodeURIComponent(code)}/feed`, { words, lang: locale.value })

// ---- how things are said ----

export const houseMoney = (n: number, currency: string) => money(n, currency)
// a month's rent: to rent, and a shop rented or handed over (转让)
export const monthly = (h: { deal: string; biz_deal?: string }) => h.deal === 'rent' || h.deal === 'biz' && h.biz_deal !== 'sale'
// the price: "₱38,000/月", "₱18,500,000"; a shop handed over adds what that costs
export const housePrice = (h: Pick<HouseCard, 'deal' | 'price' | 'currency' | 'biz_deal' | 'transfer_fee'>) =>
  (monthly(h) ? t('fy.per_month', { p: money(h.price, h.currency) }) : money(h.price, h.currency)) +
  (h.biz_deal === 'transfer' && h.transfer_fee ? ' · ' + t('fy.transfer_fee', { p: money(h.transfer_fee, h.currency) }) : '')
// a square metre in square feet, and a size as its country shows it (FY72):
// "52㎡", "560 ft²"; the price of one of them
export const houseSize = (h: { size_sqm: number; area_unit?: string }) =>
  h.area_unit === 'sqft' ? t('fy.sqft', { n: Math.round(h.size_sqm * SQFT) }) : t('fy.sqm', { n: +h.size_sqm.toFixed(1) })
export const housePerUnit = (h: Pick<HouseCard, 'per_sqm' | 'currency' | 'area_unit'>) => !h.per_sqm ? ''
  : h.area_unit === 'sqft' ? t('fy.per_sqft', { p: money(Math.round(h.per_sqm / SQFT), h.currency) }) : t('fy.per_sqm', { p: money(h.per_sqm, h.currency) })
// "1 房 1 卫 · 52㎡ · 高层"; a studio "单间"; a room or bed its kind
export function houseShape(h: Pick<HouseCard, 'kind' | 'beds' | 'baths' | 'size_sqm' | 'area_unit' | 'floor_band'>): string {
  const rooms = (HOUSE_BIZ_KINDS as readonly string[]).includes(h.kind) || h.kind === 'room' || h.kind === 'bed' ? t('fy.kind.' + h.kind)
    : h.beds ? t('fy.beds_baths', { b: h.beds, w: h.baths }) : t('fy.studio')
  return [rooms, houseSize(h), h.floor_band ? t('fy.band.' + h.floor_band) : ''].filter(Boolean).join(' · ')
}
// where: "Palm Grove Tower · Makati · 0.8 公里"; from a place one often
// goes, "离公司 2.3 公里" (FY78)
export function houseWhere(h: Pick<HouseCard, 'building' | 'tower' | 'area' | 'distance_km'>, from = ''): string {
  const d = h.distance_km
  let km = d == null ? '' : d < 1 ? t('fy.m', { n: Math.max(100, Math.round(d * 10) * 100) }) : t('fy.km', { n: d < 10 ? d.toFixed(1) : Math.round(d) })
  if (km && from) km = t('fy.pl.km', { name: from, km })
  return [[h.building, h.tower].filter(Boolean).join(' '), h.area, km].filter(Boolean).join(' · ')
}
// 入住先付 on a card: "入住先付 ₱114,000（预付 1 + 押金 2）", with the
// agent's fee named when it is in the sum
export function houseUpfrontLine(h: Pick<HouseCard, 'price' | 'upfront' | 'advance_months' | 'deposit_months' | 'currency'>): string {
  if (!h.upfront) return ''
  const fee = h.upfront > h.price * ((h.advance_months ?? 0) + (h.deposit_months ?? 0))
  const parts = [h.advance_months ? t('fy.adv_n', { n: h.advance_months }) : '', h.deposit_months ? t('fy.dep_n', { n: h.deposit_months }) : '', fee ? t('fy.upfront_agent') : ''].filter(Boolean)
  return t('fy.upfront', { p: money(h.upfront, h.currency) }) + (parts.length ? t('fy.paren', { s: parts.join(' + ') }) : '')
}
// who listed it: 个人房东, 转租, 找室友 …
export const roleName = (r: string) => t('fy.role.' + r)
export const phaseName = (h: Pick<HouseCard, 'phase' | 'deal' | 'biz_deal'>) =>
  h.phase === 'open' || h.phase === 'done' ? t(`fy.ph.${h.phase}_${h.deal === 'biz' ? (h.biz_deal === 'sale' ? 'sale' : 'rent') : h.deal}`) : t('fy.ph.' + h.phase)
// "PRC REB No. 0012345"
export const licenseText = (l: HouseLicense) => t('fy.no', { name: l.name, n: l.number })
// the platform found it in the official list within a year (FY56)
export const papersText = (p: HousePapers) => t('fy.pp.on', { k: t('fy.pp.' + p.kind), d: houseDay(p.at) })
// the label of a lister's way to the papers of a home, by where they are
export const checkLabel = (s?: HouseCheckStatus, p?: HousePapers) =>
  s === 'ok' && p ? t('fy.pp.' + p.kind) : t('fy.ck.btn' + (s && s !== 'ok' ? '.' + s : ''))
export const licenseChecked = (l: HouseLicense) => !!l.checked_at && Date.now() - new Date(l.checked_at).getTime() < 365 * 86400000
const days = (iso: string) => Math.max(0, Math.floor((Date.now() - new Date(iso).getTime()) / 86400000))
// "3 天前更新", "今天更新"
export const updatedText = (iso: string) => { const n = days(iso); return n ? t('fy.updated_n', { n }) : t('fy.updated_today') }
export const houseDay = (iso: string) => new Date(iso.length === 10 ? iso + 'T12:00:00' : iso).toLocaleDateString(intlTag(), { month: 'short', day: 'numeric' })
export const houseDate = (iso: string) => new Date(iso).toLocaleDateString(intlTag(), { year: 'numeric', month: 'long', day: 'numeric' })
// "1 月 5 日可住", "现在能住": a day, wherever it is read (it comes as
// midnight in UTC, the day before west of there)
export function moveText(iso?: string): string {
  const day = iso?.slice(0, 10)
  return !day || new Date(day + 'T00:00:00').getTime() <= Date.now() ? t('fy.move_now') : t('fy.move_on', { d: houseDay(day) })
}
export const videoClock = (s: number) => `${Math.floor(s / 60)}:${String(Math.floor(s % 60)).padStart(2, '0')}`
// a cost of the home (FY12): what was written, else "没写"; one for sale has
// no rent for it to be in
export function feeText(name: 'assoc' | 'utilities' | 'internet' | 'parking', f: HouseFee, currency: string, sale = false): string {
  if (!f.how) return ''
  if (sale && f.how === 'in') return t('fy.fee.in_price')
  return t(`fy.fee.${name}.${f.how}`, { p: f.amount ? money(f.amount, currency) : '' })
}
// the languages one speaks at a viewing, by their own names
export const HOUSE_LANGS = LANGS.map(l => l.code) as string[]
export const langLabel = (l: string) => LANGS.find(x => x.code === l)?.name ?? l
export function houseCode(e: unknown): string { return e instanceof ApiError ? e.code : '' }

export function homesError(e: unknown): string {
  if (!(e instanceof ApiError)) return (e as Error)?.message ?? String(e)
  const d = (e.details ?? {}) as Record<string, any>
  const when = (v: unknown) => v ? new Date(String(v)).toLocaleString(intlTag()) : ''
  const words = Array.isArray(d.words) ? d.words.join('、') : ''
  switch (e.code) {
    case 'HOUSE_NOT_FOUND': case 'NOT_FOUND': return t('fy.e.gone')
    case 'HOUSE_VIEW_ONLY': return t('fy.view_only')
    case 'HOUSE_OFF': return t('fy.off')
    case 'HOUSE_NO_PLACE': return t('fy.e.no_place')
    case 'HOUSE_FOLDED': return t('fy.e.folded')
    case 'HOUSE_ENDED': return t('fy.e.ended')
    case 'HOUSE_NOTES': return t('fy.e.notes')
    case 'HOUSE_STOPPED': return d.forever ? t('fy.e.stopped_forever') : t('fy.e.stopped', { day: when(d.until) })
    case 'HOUSE_PRESALE_STORE': return t('fy.e.presale')
    case 'HOUSE_PHOTOS': return t('fy.e.photos', { n: d.min ?? 3 })
    case 'HOUSE_BANNED': return t('fy.e.banned', { w: words })
    case 'HOUSE_DISCRIM': return t('fy.e.discrim', { w: words })
    case 'HOUSE_GENDER': return t('fy.e.gender', { w: words })
    case 'CONTACT_FOUND': return t('fy.e.contact')
    case 'HOUSE_CAPS': return t('fy.e.caps', { a: d.advance_max ?? 0, d: d.deposit_max ?? 0 })
    case 'HOUSE_CURRENCY': return t('fy.e.currency', { cur: d.currency ?? '' })
    case 'HOUSE_REPEAT': return t('fy.e.repeat')
    case 'HOUSE_PRICE_UP': return t('fy.e.price_up', { day: when(d.after) })
    case 'HOUSE_TOO_MANY': return d.agent ? t('fy.e.too_many', { n: d.max ?? 5 }) : t('fy.e.too_many_new', { n: d.max ?? 1 })
    case 'HOUSE_REVEAL_LIMIT': return t('fy.e.reveal_limit', { n: d.max ?? 30 })
    case 'HOUSE_REVEAL_STOP': return t('fy.e.reveal_stop', { day: when(d.until) })
    case 'TOO_EARLY': return t('fy.e.too_early')
    case 'COMMUNITY_GATE': return Array.isArray(d.need) && d.need.length === 1 && d.need[0] === 'avatar' ? t('fy.f.need_avatar') : t('fy.e.gate')
    case 'VIDEO_FAILED': return t('fy.e.video_failed')
    case 'HOUSE_FED': return t('fy.e.fed')
    case 'HOUSE_NO_PLAZA': return t('fy.e.no_plaza')
    case 'DAILY_LIMIT':
      if (d.what === 'homes') return t('fy.e.daily', { n: d.limit ?? 3 })
      if (d.what === 'house_chats') return t('fy.e.chats', { n: d.limit ?? 0 })
      break
  }
  return communityError(e)
}

extend({
  // the channel (FY1–FY10)
  'fy.title': ['{city} 附近的房子', 'Homes near {city}'], 'fy.title_here': ['附近的房子', 'Homes nearby'],
  'fy.search_ph': ['搜楼盘、区、街道', 'Search buildings, areas, streets'],
  'fy.tab.rent': ['租房', 'Rent'], 'fy.tab.sale': ['买房', 'Buy'], 'fy.tab.biz': ['商铺写字楼', 'Shops & offices'],
  // the fourth tab (HomesWanted.vue) and 有新房源提醒我 (FY9; the rest in homesMore.ts)
  'fy.tab.want': ['求租求购', 'Wanted'], 'fy.tab.want_short': ['求租', 'Wanted'], 'fy.al.keep': ['有新房源提醒我', 'Tell me of new homes'],
  'fy.al.kept': ['存好了：有新的符合条件的房源会告诉你', 'Kept: we will tell you of new homes like these'], 'fy.al.no_city': ['先选一个城市', 'Pick a city first'],
  'fy.al.from': ['找房提醒：{name}', 'Saved search: {name}'],
  'fy.fl.biz_deal': ['怎么交易', 'Deal'], 'fy.fl.sale_kind': ['现房期房', 'Built or not'], 'fy.fl.biz_kind': ['类型', 'Type'],
  'fy.sort.new': ['最新发布', 'Newest'], 'fy.sort.near': ['离我近', 'Nearest'], 'fy.sort.price_asc': ['价钱低到高', 'Price: low to high'], 'fy.sort.price_desc': ['价钱高到低', 'Price: high to low'],
  'fy.filters': ['筛选', 'Filters'], 'fy.fl.reset': ['重设', 'Reset'], 'fy.fl.show': ['看 {n} 套', 'Show {n}'], 'fy.fl.done': ['好了', 'Done'],
  'fy.fl.kind': ['怎么租', 'Type'], 'fy.fl.any': ['不限', 'Any'], 'fy.fl.price_rent': ['月租', 'Rent a month'], 'fy.fl.price_sale': ['总价', 'Price'],
  'fy.fl.min': ['最低', 'Min'], 'fy.fl.max': ['最高', 'Max'], 'fy.fl.beds': ['户型', 'Bedrooms'], 'fy.fl.furnish': ['家具', 'Furniture'],
  'fy.fl.more': ['要求', 'Needs'], 'fy.fl.move': ['什么时候能住', 'Move in'],
  'fy.fl.move.now': ['现在', 'Now'], 'fy.fl.move.month': ['这个月', 'This month'], 'fy.fl.move.next': ['下个月以前', 'By next month'],
  'fy.fl.pets': ['能养宠物', 'Pets allowed'], 'fy.fl.cook': ['能做饭', 'Cooking allowed'], 'fy.fl.short': ['半年以内也能租', 'Six months or less'],
  'fy.fl.video': ['有视频', 'With video'], 'fy.fl.checked': ['已核验', 'Verified'], 'fy.fl.checked_d': ['产权、执照或看过的人', 'Title, licence or visitors'], 'fy.fl.foreign': ['外国人能买', 'Foreigners may buy'],
  'fy.beds.0': ['单间', 'Studio'], 'fy.beds.1': ['1 房', '1 bed'], 'fy.beds.2': ['2 房', '2 beds'], 'fy.beds.3': ['3 房以上', '3+ beds'],
  'fy.total': ['{n} 套', '{n} homes'],
  'fy.more': ['加载更多', 'Load more'], 'fy.far': ['再看远一点的', 'Further away'], 'fy.far_h': ['更远的', 'Further away'],
  'fy.none': ['这里还没有人发，发第一套吧', 'Nothing listed here yet. List the first one'],
  'fy.none_filtered': ['没有符合条件的房子', 'No home matches'], 'fy.none_q': ['没搜到“{q}”', 'Nothing found for “{q}”'],
  'fy.off': ['你所在的国家暂时没有开放房屋', 'Homes are not open in your country yet'],
  'fy.view_only': ['这里的房屋暂时只能看，不能发布', 'Homes here are read-only for now'],
  'fy.safety_h': ['租房防骗', 'Avoid scams'],
  'fy.safety': ['看房前、签约前别付任何钱（定金、预约费、看房费都不行）。说人在国外、要把钥匙寄给你的都是骗子。价钱低得离谱、催你马上定的要小心。平台不经手任何钱。',
    'Pay nothing before you see the home and sign: no deposit, booking or viewing fee. Anyone abroad who will post you the keys is a scammer. Be careful with a price far too low, or someone who rushes you. The platform handles no money.'],
  'fy.mine_side': ['在租在售 {n} 套', '{n} up now'],
  // a card (FY4)
  'fy.per_month': ['{p}/月', '{p}/mo'], 'fy.per_sqm': ['{p}/㎡', '{p}/m²'], 'fy.per_sqft': ['{p}/平方英尺', '{p}/ft²'], 'fy.sqft': ['{n} 平方英尺', '{n} ft²'],
  'fy.beds_baths': ['{b} 房 {w} 卫', '{b} bed {w} bath'],
  'fy.band.low': ['低层', 'Low floor'], 'fy.band.mid': ['中层', 'Mid floor'], 'fy.band.high': ['高层', 'High floor'],
  'fy.km': ['{n} 公里', '{n} km'], 'fy.m': ['{n} 米', '{n} m'],
  'fy.photos_n': ['{n} 张', '{n}'], 'fy.plans': ['户型图', 'Floor plan'],
  'fy.upfront': ['入住先付 {p}', 'Move-in cost {p}'], 'fy.adv_n': ['预付 {n}', '{n} ahead'], 'fy.dep_n': ['押金 {n}', '{n} deposit'], 'fy.paren': ['（{s}）', ' ({s})'],
  'fy.cut': ['降 {p}', '{p} off'],
  'fy.tag.furnished': ['全配家具', 'Furnished'], 'fy.tag.pets': ['能养宠物', 'Pets OK'], 'fy.tag.cook': ['能做饭', 'Cooking OK'],
  'fy.tag.move_now': ['现在能住', 'Ready now'], 'fy.tag.zh': ['房东说中文', 'Speaks Chinese'],
  'fy.tag.seen_same': ['看过的人说一样', 'Visitors: as listed'], 'fy.tag.said_gone': ['有人说可能已经租出或卖了', 'People say it may be gone'], 'fy.tag.frontage': ['临街', 'Street front'], 'fy.tag.food': ['可做餐饮', 'Food allowed'], 'fy.tag.zh_store': ['能说中文', 'Speaks Chinese'],
  'fy.role.agent': ['中介', 'Agent'], 'fy.role.developer': ['开发商', 'Developer'], 'fy.role.property': ['物业', 'Property manager'], 'fy.role.own': ['商家自有', 'The business\'s own'],
  'fy.role.owner': ['个人房东', 'Owner'], 'fy.role.family': ['家人代发', 'For family'], 'fy.role.sublet': ['转租 · 房东同意', 'Sublet · owner agrees'], 'fy.role.roommate': ['找室友', 'Roommate wanted'],
  'fy.unchecked': ['未核验', 'Not verified'],
  // the marks (FY59–FY61): what each says was checked, and what not
  'fy.pp.title': ['产权已核验', 'Title checked'], 'fy.pp.lease': ['转租已核验', 'Sublet checked'], 'fy.pp.mandate': ['委托已核验', 'Mandate checked'],
  'fy.pp.on': ['{k} · {d}', '{k} · {d}'], 'fy.pp.h': ['核验', 'Checks'], 'fy.pp.license': ['执照已核对', 'Licence checked'],
  'fy.pp.title_d': ['平台看过产权证和房东证件，人名、地址和这套房对得上', 'We saw the title and the owner\'s ID: the name and the address match this home'],
  'fy.pp.lease_d': ['平台看过租约和房东同意转租的书面同意', 'We saw the lease and the owner\'s written yes to the sublet'],
  'fy.pp.mandate_d': ['平台看过业主签给这家中介的独家委托书', 'We saw the owner\'s exclusive mandate to this agency'],
  'fy.pp.license_d': ['平台在官方名单上查到了这个执照号', 'We found this licence number in the official list'],
  'fy.pp.seen_d': ['约看过的人说和房源一样', 'People who came to see it said it is as listed'],
  'fy.pp.none_d': ['平台没有看过这套房的产权证或租约，也没有核对执照', 'We have not seen this home\'s title or lease, nor checked a licence'],
  'fy.pp.not': ['标记不代表平台担保，签约前请自己看房、看产权证、见房东本人', 'A mark is no guarantee: before you sign, see the home, the title and the owner yourself'],
  'fy.ck.btn': ['交资料核验', 'Get it verified'], 'fy.ck.btn.draft': ['核验资料没交完', 'Papers not sent'], 'fy.ck.btn.pending': ['核验中', 'Being verified'],
  'fy.ck.btn.refused': ['核验没通过', 'Not verified'],
  'fy.ck.moved': ['改好了。房子的位置变了，之前交的核验资料和核验标记作废，要重新交', 'Saved. The home is somewhere else now: the papers sent and the mark no longer count, send them again'],
  'fy.updated_n': ['{n} 天前更新', 'Updated {n}d ago'], 'fy.updated_today': ['今天更新', 'Updated today'],
  'fy.move_now': ['现在能住', 'Ready now'], 'fy.move_on': ['{d} 可住', 'From {d}'],
  'fy.biz.rent': ['出租', 'For rent'], 'fy.biz.sale': ['出售', 'For sale'], 'fy.biz.transfer': ['转让', 'Lease handover'],
  'fy.transfer_fee': ['转让费 {p}', 'Handover {p}'],
  'fy.ph.open_rent': ['在租', 'For rent'], 'fy.ph.open_sale': ['在售', 'For sale'], 'fy.ph.talking': ['有人在谈', 'Under offer'],
  'fy.ph.done_rent': ['已租出', 'Rented'], 'fy.ph.done_sale': ['已卖', 'Sold'], 'fy.ph.off': ['已下架', 'Taken off'], 'fy.ph.expired': ['已过期', 'Expired'],
  'fy.fav': ['收藏', 'Save'], 'fy.faved': ['已收藏', 'Saved'],
  // a home's page (FY11–FY19)
  'fy.page': ['房源', 'Home'], 'fy.video': ['视频', 'Video'], 'fy.photos': ['照片', 'Photos'],
  'fy.vname.tour': ['看房', 'Tour'], 'fy.vname.estate': ['小区', 'Building'], 'fy.vname.area': ['周边', 'Around'],
  'fy.need_h': ['签之前要知道的', 'Before you sign'], 'fy.not_said': ['没写，签之前问清楚', 'Not given: ask before signing'],
  'fy.n.rent': ['月租', 'Rent'], 'fy.n.price': ['总价', 'Price'], 'fy.n.per_sqm': ['每平米', 'Per m²'], 'fy.n.per_sqft': ['每平方英尺', 'Per ft²'],
  'fy.n.deposit': ['押金', 'Deposit'], 'fy.n.advance': ['预付', 'Paid ahead'], 'fy.months': ['{n} 个月', '{n} months'],
  'fy.n.assoc': ['物业费', 'Association dues'], 'fy.n.utilities': ['水电', 'Water and power'], 'fy.n.internet': ['网络', 'Internet'],
  'fy.n.parking': ['车位', 'Parking'], 'fy.n.agent': ['中介费', 'Agent fee'], 'fy.agent_none': ['没有（个人发布）', 'None (listed by a person)'],
  'fy.n.min': ['最短租期', 'Shortest stay'], 'fy.n.move': ['什么时候能住', 'Move in'], 'fy.n.furnish': ['家具', 'Furniture'],
  'fy.n.pets': ['宠物', 'Pets'], 'fy.n.cook': ['做饭', 'Cooking'], 'fy.n.mates': ['同住', 'Living there'], 'fy.n.bath': ['卫生间', 'Bathroom'],
  'fy.n.title': ['产权', 'Title'], 'fy.n.foreign': ['外国人能不能买', 'Foreign buyers'], 'fy.n.loan': ['贷款', 'Loan'],
  'fy.n.finish': ['装修', 'Finish'], 'fy.n.built': ['建成年份', 'Built'], 'fy.n.tax': ['过户税费', 'Transfer taxes'],
  'fy.fee.in_price': ['含在总价里', 'Included in the price'], 'fy.fee.assoc.in': ['含在租金里', 'Included'], 'fy.fee.assoc.extra': ['另付 {p}/月', '{p} a month extra'],
  'fy.fee.utilities.meter': ['按表自己交', 'Paid by meter'], 'fy.fee.utilities.in': ['含在租金里', 'Included'], 'fy.fee.utilities.fixed': ['每月固定 {p}', 'A fixed {p} a month'],
  'fy.fee.internet.has': ['已经装了', 'Installed'], 'fy.fee.internet.own': ['自己装', 'Set up your own'], 'fy.fee.internet.in': ['含在租金里', 'Included'],
  'fy.fee.parking.in': ['含在租金里', 'Included'], 'fy.fee.parking.extra': ['另租 {p}/月', '{p} a month extra'], 'fy.fee.parking.none': ['没有车位', 'No parking'],
  'fy.furnish.full': ['全配家具', 'Fully furnished'], 'fy.furnish.half': ['半配', 'Part furnished'], 'fy.furnish.none': ['空房', 'Unfurnished'],
  'fy.pets.yes': ['能养', 'Allowed'], 'fy.pets.no': ['不能养', 'Not allowed'], 'fy.pets.ask': ['可以商量', 'Ask'],
  'fy.cook.fire': ['能用明火', 'Gas stove OK'], 'fy.cook.electric': ['只能用电磁炉', 'Electric only'], 'fy.cook.no': ['不能做饭', 'No cooking'],
  'fy.mates': ['同住 {n} 人', '{n} living there'], 'fy.gender.any': ['不限男女', 'Anyone'], 'fy.gender.female': ['限女生', 'Women only'], 'fy.gender.male': ['限男生', 'Men only'],
  'fy.bath.own': ['独立卫生间', 'Own bathroom'], 'fy.bath.shared': ['共用卫生间', 'Shared bathroom'],
  'fy.title.cct': ['公寓产权（CCT）', 'Condominium title (CCT)'], 'fy.title.tct': ['土地产权（TCT）', 'Land title (TCT)'],
  'fy.title.contract': ['买卖合同', 'Contract to sell'], 'fy.title.other': ['其他，问发布人', 'Other: ask'],
  'fy.foreign.yes': ['外国人能买', 'Foreigners may buy'], 'fy.foreign.no': ['外国人不能买', 'Not for foreigners'], 'fy.foreign.unsure': ['不确定', 'Not sure'],
  'fy.loan.yes': ['能贷款', 'Loans OK'], 'fy.loan.cash': ['只收全款', 'Cash only'], 'fy.loan.mortgaged': ['还在贷款中，要先结清', 'Still mortgaged'],
  'fy.finish.fitted': ['精装', 'Fitted'], 'fy.finish.basic': ['简装', 'Basic'], 'fy.finish.bare': ['毛坯', 'Bare'],
  'fy.upfront_h': ['入住先付', 'Paid on moving in'],
  'fy.upfront_adv': ['预付 {n} 个月', '{n} months ahead'], 'fy.upfront_dep': ['押金 {n} 个月', '{n} months deposit'], 'fy.upfront_agent': ['中介费', 'Agent fee'],
  'fy.upfront_sum': ['合计', 'Total'], 'fy.upfront_note': ['押金退房时退回；平台不经手这些钱', 'The deposit comes back when you leave; the platform handles none of this money'],
  'fy.items_h': ['家里有', 'In the home'], 'fy.amen_h': ['楼里有', 'In the building'],
  'fy.item.bed': ['床', 'Bed'], 'fy.item.aircon': ['空调', 'Air-con'], 'fy.item.fridge': ['冰箱', 'Fridge'], 'fy.item.washer': ['洗衣机', 'Washer'],
  'fy.item.heater': ['热水器', 'Water heater'], 'fy.item.stove': ['炉灶', 'Stove'], 'fy.item.tv': ['电视', 'TV'], 'fy.item.sofa': ['沙发', 'Sofa'],
  'fy.item.wardrobe': ['衣柜', 'Wardrobe'], 'fy.item.desk': ['桌椅', 'Desk'], 'fy.item.wifi': ['网络', 'Wi-Fi'], 'fy.item.microwave': ['微波炉', 'Microwave'],
  'fy.item.pool': ['泳池', 'Pool'], 'fy.item.gym': ['健身房', 'Gym'], 'fy.item.security': ['24 小时保安', '24h security'], 'fy.item.lift': ['电梯', 'Lift'],
  'fy.item.generator': ['停电有发电机', 'Back-up power'], 'fy.item.access': ['门禁', 'Key card'], 'fy.item.parking': ['停车场', 'Car park'],
  'fy.item.playground': ['儿童乐园', 'Playground'], 'fy.item.laundry': ['洗衣房', 'Laundry'], 'fy.item.near_train': ['近地铁', 'Near the train'],
  'fy.intro_h': ['介绍', 'About'], 'fy.where_h': ['位置', 'Location'],
  'fy.where_circle': ['地图上画的是附近 500 米，具体门牌约看房时发布人在聊天里给', 'The map shows 500 m around; the lister gives the address in the chat when you arrange a viewing'],
  'fy.where_building': ['只写楼盘和栋，不写房号', 'The building and tower only, never the unit'],
  'fy.floor': ['{n} 楼', 'Floor {n}'], 'fy.view_times': ['可以看房的时间', 'Viewing times'], 'fy.langs': ['会说', 'Speaks'],
  'fy.prices_h': ['价钱记录', 'Price history'],
  // a store's home (FY54, FY56, FY58)
  'fy.agent_h': ['负责的经纪人', 'Handled by'], 'fy.no': ['{name} No. {n}', '{name} No. {n}'], 'fy.no_check': ['怎么核对', 'How to check'],
  'fy.lts_checked': ['平台查过 · {d}', 'Looked up by us · {d}'], 'fy.lts_note': ['平台没有替你查过这个号，签之前自己去官方查一下', 'We have not looked this number up: check it with the authority before you sign'],
  'fy.no_checked': ['平台核对过', 'Checked by us'], 'fy.store_homes': ['这家店在租在售的房', 'More homes from this business'],
  // a real estate agent's page (FY55)
  'fy.st_badge': ['房产中介', 'Real estate agency'], 'fy.st_phone': ['手机号已验证', 'Phone checked'], 'fy.st_map': ['地址在地图上', 'On the map'],
  'fy.st_mapl': ['地图', 'Map'], 'fy.no_waiting': ['平台还没核对', 'Not checked by us yet'], 'fy.st_none': ['现在没有在租在售的房', 'No homes up right now'],
  'fy.st_more': ['更多', 'More'],
  'fy.st_note': ['平台核对执照号，不经手房款和中介费。签约、付钱之前请先看房，核对产权和执照。', 'We check license numbers and never hold rent, prices or fees. Before you sign or pay, see the home and check the title and the license.'],
  'fy.agent_free': ['不收中介费', 'No agent fee'], 'fy.agent_months': ['{n} 个月租金', '{n} months\' rent'],
  'fy.n.biz': ['交易', 'Deal'], 'fy.n.transfer': ['转让费', 'Handover fee'], 'fy.n.frontage': ['临街', 'On the street'], 'fy.n.food': ['能做餐饮', 'Food allowed'],
  'fy.n.handover': ['交房', 'Handover'], 'fy.n.presale_no': ['预售许可', 'License to sell'], 'fy.handover_on': ['{d} 交房', 'Handover {d}'],
  'fy.yn.yes': ['是', 'Yes'], 'fy.yn.no': ['否', 'No'], 'fy.renders': ['效果图', 'Renderings'],
  'fy.lister_h': ['发布人', 'Listed by'], 'fy.joined': ['{d} 注册', 'Joined {d}'], 'fy.listed_n': ['发过 {n} 套', '{n} listed before'],
  'fy.chat': ['聊一聊', 'Message'], 'fy.chat_open': ['继续聊', 'Open chat'], 'fy.chat_ph': ['问问房东…', 'Ask the lister…'],
  'fy.q.1': ['还在租吗？', 'Is it still available?'], 'fy.q.2': ['能约看房吗？', 'Can I see it?'], 'fy.q.3': ['能养猫吗？', 'Can I keep a cat?'], 'fy.q.4': ['最短租多久？', 'What is the shortest stay?'],
  'fy.q.sale_1': ['还在卖吗？', 'Is it still for sale?'], 'fy.q.sale_2': ['产权证在手上吗？', 'Do you hold the title?'],
  'fy.send': ['发送', 'Send'],
  'fy.reveal': ['看电话', 'Show number'], 'fy.reveal_login': ['登录后看电话', 'Sign in to see the number'],
  'fy.call': ['拨打', 'Call'], 'fy.copy': ['复制', 'Copy'], 'fy.copied': ['已复制', 'Copied'], 'fy.left': ['今天还能看 {n} 套', '{n} more today'],
  'fy.no_phone': ['发布人没公开电话，聊一聊吧', 'No public number: send a message'],
  'fy.msg.whatsapp': ['WhatsApp', 'WhatsApp'], 'fy.msg.viber': ['Viber', 'Viber'], 'fy.msg.wechat': ['微信', 'WeChat'], 'fy.msg.line': ['LINE', 'LINE'], 'fy.msg.telegram': ['Telegram', 'Telegram'],
  'fy.no_pay': ['看房前、签约前别付任何钱', 'Pay nothing before you see it and sign'],
  'fy.menu': ['更多', 'More'], 'fy.share': ['复制链接', 'Copy link'], 'fy.report': ['举报', 'Report'],
  // 分享 (FY18): its link, QR, a poster, its card to a chat or one's group
  'fy.sh.menu': ['分享', 'Share'], 'fy.sh.title': ['分享这套房', 'Share this home'], 'fy.sh.copy': ['复制链接', 'Copy link'],
  'fy.sh.note': ['打开链接就能看；看电话、聊一聊要登录。', 'Anyone with the link can look; the number and messages need signing in.'],
  'fy.sh.qr': ['这套房的二维码', 'QR code of this home'], 'fy.sh.system': ['用手机分享', 'Share from your phone'],
  'fy.sh.poster': ['保存海报', 'Save a poster'], 'fy.sh.group': ['发到群聊', 'Send to a group'], 'fy.sh.card': ['复制卡片', 'Copy card'],
  'fy.sh.scan': ['扫码看这套房', 'Scan to see this home'], 'fy.sh.card_words': ['房源：{title} {price}', 'Home: {title} {price}'],
  'fy.sh.personal': ['个人房源', 'Listed by its owner'],
  // 同时发到动态 (FY29)
  'fy.feed.check': ['同时发到动态', 'Also post it in the feed'],
  'fy.feed.check_sub': ['大家在广场动态里能看到、点赞、评论；算你今天的一条动态。', 'People see it in the plaza feed, like and comment; it counts as your post of the day.'],
  'fy.feed.check_store': ['算店铺今天的一条广场动态。', 'It counts as the store’s plaza post of the day.'],
  'fy.feed.send': ['发到动态', 'Post in the feed'], 'fy.feed.words_ph': ['说一句（可以不写）', 'Say something (optional)'],
  'fy.feed.go': ['发出去', 'Post'], 'fy.feed.done': ['已发到动态', 'Posted in the feed'], 'fy.feed.see': ['已发到动态 ›', 'In the feed ›'],
  'fy.feed.waiting': ['发到动态了，房源审核通过后大家就能看到', 'Posted; people see it once the home is approved'],
  'fy.feed.checking': ['已提交，平台看过以后大家就能在动态里看到', 'Sent: people see it in the feed once the platform has looked at it'],
  'fy.feed.failed': ['这次没发到动态，可以在下面点“发到动态”再试', 'It did not go to the feed this time; tap “Post in the feed” below to try again'],
  // the brand's page (FY40)
  'fy.brand_seen': ['最近 90 天约看 {n} 次，{p}% 看过的人说和房源一样', '{n} viewings in 90 days; {p}% of visitors said it was as listed'],
  'fy.e.fed': ['这套房已经发到动态了', 'This home is in the feed already'],
  'fy.e.no_plaza': ['这套房所在的城市还没开广场动态', 'The plaza feed is not open in this home’s city yet'],
  'fy.brand_seen_none': ['最近 90 天约看 {n} 次', '{n} viewings in 90 days'],
  'fy.edit': ['编辑', 'Edit'], 'fy.talking': ['有人在谈', 'Under offer'], 'fy.reopen_rent': ['回到在租', 'Back to for rent'], 'fy.reopen_sale': ['回到在售', 'Back to for sale'],
  'fy.done_rent': ['已租出', 'Rented'], 'fy.done_sale': ['已卖了', 'Sold'], 'fy.renew': ['续期', 'Renew'], 'fy.relist': ['再上架', 'Put up again'],
  'fy.take_off': ['下架', 'Take off'], 'fy.delete': ['删除', 'Delete'],
  'fy.done_confirm': ['标成已租出（已卖）以后不能再改回来，聊天会在几天后关闭。确定？', 'Once rented (or sold) it cannot change back, and its chats close in a few days. Sure?'],
  'fy.off_confirm': ['下架以后不能再上架，要再发得重新发布。确定？', 'Once taken off it cannot go back up; you would list it again. Sure?'],
  'fy.del_confirm': ['删除这一套？', 'Delete this home?'],
  'fy.mine_stats': ['{v} 次浏览 · {f} 人收藏 · {c} 人聊过 · {r} 人看了电话', '{v} views · {f} saved · {c} chats · {r} saw the number'],
  'fy.ends_on': ['{d} 到期', 'Ends {d}'], 'fy.talking_until': ['有人在谈，{d} 自动回到在租', 'Under offer until {d}'],
  'fy.ended.done_rent': ['这套已经租出了', 'This home was rented'], 'fy.ended.done_sale': ['这套已经卖了', 'This home was sold'],
  'fy.ended.expired': ['这套已经过期了', 'This listing expired'], 'fy.ended.off': ['发布人下架了这一套', 'The lister took this home off'],
  'fy.ended.folded': ['这一套暂时收起来了，等平台看', 'This home is put away until the platform looks'],
  'fy.ended.removed': ['这一套被平台拿掉了', 'The platform took this home down'],
  'fy.see_like': ['看看别的房子', 'See other homes'],
  'fy.st.pending': ['审核中，一般 2 小时内', 'Being checked, usually within 2 hours'], 'fy.st.published': ['已发布', 'Live'],
  'fy.st.folded': ['收起来了，等平台看', 'Put away until the platform looks'], 'fy.st.removed': ['被平台拿掉了', 'Taken down by the platform'],
  'fy.posted_on': ['发布于 {d}', 'Listed {d}'], 'fy.code': ['编号 {c}', 'Ref {c}'],
  'fy.gone': ['这一套不存在或已删除', 'This home does not exist or was deleted'],
  // reporting (FY63)
  'fy.rp.h': ['为什么举报', 'Why report'], 'fy.rp.fake': ['房子不存在、照片不是这套', 'Not real, or not these photos'],
  'fy.rp.fee': ['要先付钱（定金、看房费）', 'Asks money first'], 'fy.rp.untrue': ['价钱是假的', 'False price'],
  'fy.rp.impersonate': ['中介冒充个人', 'An agent posing as an owner'], 'fy.rp.sold': ['已经租出、卖了还挂着', 'Already rented or sold'],
  'fy.rp.banned': ['不能发的', 'Not allowed here'], 'fy.rp.discrim': ['歧视写法', 'Discriminating'], 'fy.rp.harass': ['骚扰', 'Harassment'],
  'fy.rp.privacy': ['泄露个人信息', 'Leaks private details'], 'fy.rp.other': ['其他', 'Other'],
  'fy.rp.note': ['补充说明（选填）', 'More details (optional)'],
  'fy.rp.rule': ['30 天内 3 个不同的人说房子不存在、要先付钱或中介冒充，这一套先收起来等平台看。', 'When 3 people say it is not real, asks money first or is an agent posing as an owner within 30 days, it is put away until the platform looks.'],
  'fy.rp.go': ['提交举报', 'Send report'], 'fy.rp.done': ['收到了，平台会尽快看', 'Thanks, the platform will look soon'],
  // listing one (FY20–FY32)
  'fy.f.title_new': ['发布房源', 'List a home'], 'fy.f.title_edit': ['改房源', 'Edit home'],
  'fy.f.step1': ['出租还是出售', 'Rent or sell'], 'fy.f.step2': ['照片和视频', 'Photos and videos'], 'fy.f.step3': ['位置和房子', 'Place and home'], 'fy.f.step4': ['价钱和联系', 'Price and contact'],
  'fy.f.rent': ['出租', 'Rent out'], 'fy.f.sale': ['出售', 'Sell'], 'fy.f.sale_sub': ['现房', 'Built and ready'],
  'fy.f.kind.whole': ['整套出租', 'The whole home'], 'fy.f.kind.room': ['合租：套里的一间', 'A room in a shared home'], 'fy.f.kind.bed': ['床位', 'A bed in a room'],
  'fy.f.role': ['你是', 'You are'],
  'fy.f.role.owner': ['房东本人', 'The owner'], 'fy.f.role.family': ['帮家人朋友发（房东同意）', 'Listing for family or friends (owner agrees)'],
  'fy.f.role.sublet': ['转租（房东同意）', 'Subletting (owner agrees)'], 'fy.f.role.roommate': ['找室友', 'Looking for a roommate'],
  'fy.f.agent_note': ['中介、开发商、物业请开一家“房产中介”门店，用门店发布', 'Agents, developers and property managers open a real estate store and list from it'],
  'fy.f.agent_go': ['开房产中介门店', 'Open a real estate store'],
  'fy.f.photos': ['房间照片（{min}–{max} 张）', 'Photos of the home ({min}–{max})'], 'fy.f.photos_hint': ['第一张要是房间实拍（客厅或卧室），不能是户型图、效果图或广告；照片上别有电话、二维码、门牌号', 'The first must be a real room (living room or bedroom), not a plan, a render or an advert; no numbers, QR codes or door numbers on the photos'],
  'fy.f.plans': ['户型图（选填，最多 {n} 张）', 'Floor plans (optional, up to {n})'],
  'fy.f.add_photo': ['加照片', 'Add photos'], 'fy.f.add_plan': ['加户型图', 'Add a plan'], 'fy.f.cover': ['第一张', 'First'],
  'fy.f.photo_err': ['照片没传上，换一张试试', 'That photo did not upload; try another'], 'fy.f.photo_over': ['最多 {n} 张，多出来的没加上', '{n} at most: the rest were not added'], 'fy.f.uploading': ['正在上传…', 'Uploading…'],
  'fy.f.videos': ['视频（选填，最多 {n} 段）', 'Videos (optional, up to {n})'], 'fy.f.add_video': ['加一段视频', 'Add a video'],
  'fy.f.video_wait': ['等上一段传完再加', 'Wait for the last one to finish'], 'fy.f.video_had': ['视频 {n}', 'Video {n}'],
  'fy.f.video_note': ['视频排在照片前面；没处理完也能先发出去，好了自动出现', 'Videos come before the photos; you can publish before they are ready'],
  'fy.f.building': ['楼盘名（公寓、写字楼）', 'Building (condominium, office)'], 'fy.f.building_ph': ['比如 Palm Grove Tower', 'Like Palm Grove Tower'],
  'fy.f.tower': ['栋（选填）', 'Tower (optional)'], 'fy.f.street': ['街道或小区（没有楼盘名就写这个）', 'Street or village (when there is no building)'],
  'fy.f.area': ['区', 'Area'], 'fy.f.area_ph': ['比如 Makati', 'Like Makati'],
  'fy.f.band': ['楼层', 'Floor'], 'fy.f.floor_n': ['具体几楼（选填）', 'Which floor (optional)'],
  'fy.f.pick': ['在地图上选位置', 'Pick on the map'], 'fy.f.picked': ['已选位置', 'Place picked'],
  'fy.f.place_note': ['有楼盘名的显示楼盘的点；没有的只画附近 500 米的圈，不标门口', 'A building shows at its own point; a house only as a 500 m circle, never its door'],
  'fy.f.home': ['房子', 'The home'], 'fy.f.beds': ['卧室', 'Bedrooms'], 'fy.f.baths': ['卫生间', 'Bathrooms'], 'fy.f.size': ['面积（平方米）', 'Floor area (m²)'], 'fy.f.size_ft': ['面积（平方英尺）', 'Floor area (ft²)'],
  'fy.f.furnish': ['家具', 'Furniture'], 'fy.f.items': ['家里有（选填）', 'In the home (optional)'], 'fy.f.amenities': ['楼里有（选填）', 'In the building (optional)'],
  'fy.f.cook': ['做饭', 'Cooking'], 'fy.f.pets': ['宠物', 'Pets'], 'fy.f.unsaid': ['不写', 'Not given'],
  'fy.f.mates': ['同住几人', 'People living there'], 'fy.f.gender': ['男女', 'Women or men'], 'fy.f.bath': ['卫生间', 'Bathroom'],
  'fy.f.price_rent': ['月租', 'Rent a month'], 'fy.f.price_sale': ['总价', 'Price'],
  'fy.f.cur_changed': ['这套房的价钱按 {cur} 写，重新看一下填的数', 'This home is priced in {cur}: look at the price again'],
  'fy.f.capped': ['按这个月租，预付最多 {a} 个月、押金最多 {d} 个月，已经改成这样了', 'At this rent it is at most {a} months ahead and {d} of deposit: yours were changed'],
  'fy.f.price_note': ['价钱必填，不能写“面议”', 'A price always; never “negotiable”'],
  'fy.f.advance': ['预付几个月', 'Months ahead'], 'fy.f.deposit': ['押金几个月', 'Months of deposit'],
  'fy.f.caps': ['这里的规定：预付最多 {a} 个月、押金最多 {d} 个月', 'Here the law allows {a} months ahead and {d} of deposit at most'],
  'fy.f.caps_line': ['月租 {line} 以下：预付最多 {a} 个月、押金最多 {d} 个月', 'Rent up to {line}: at most {a} months ahead and {d} of deposit'],
  'fy.f.upfront': ['入住先付 {p}', 'Move-in cost {p}'],
  'fy.f.amount': ['每月多少', 'How much a month'],
  'fy.f.min': ['最短租几个月（选填）', 'Shortest stay in months (optional)'], 'fy.f.move': ['什么时候能住（选填，不填就是现在）', 'Move-in date (optional; empty is now)'],
  'fy.f.title_t': ['标题', 'Title'], 'fy.f.title_ph': ['楼盘 + 户型 + 卖点，比如“Palm Grove 高层 1 房 全配”', 'Building, size and best point, like “Palm Grove high floor 1 bed furnished”'],
  'fy.f.intro': ['介绍（选填）', 'About (optional)'], 'fy.f.intro_ph': ['房子怎么样、周边、对租客的要求；电话和微信填在下面联系一栏', 'The home, around it, what you ask of a tenant; numbers go in the contact below'],
  'fy.f.view_times': ['可以看房的时间（选填）', 'Viewing times (optional)'], 'fy.f.view_ph': ['比如“工作日晚上、周末”', 'Like “weekday evenings, weekends”'],
  'fy.f.langs': ['会说的语言', 'Languages you speak'],
  'fy.f.show_phone': ['公开电话', 'Show a number'], 'fy.f.show_phone_sub': ['登录的人点“看电话”才看到；关掉就只能聊一聊', 'People signed in tap “Show number”; off: messages only'],
  'fy.f.phone': ['电话（带国家区号）', 'Number (with country code)'], 'fy.f.phone_ph': ['+63 917 555 0142', '+63 917 555 0142'],
  'fy.f.messengers': ['社交账号（选填）', 'Messaging apps (optional)'], 'fy.f.msg_ph': ['号码或账号', 'Number or account'],
  'fy.f.sale_h': ['出售要写清楚的', 'For a sale'], 'fy.f.title_type': ['产权', 'Title'], 'fy.f.foreign': ['外国人能不能买', 'Foreign buyers'],
  'fy.f.loan': ['贷款（选填）', 'Loan (optional)'], 'fy.f.finish': ['装修（选填）', 'Finish (optional)'], 'fy.f.built': ['建成年份（选填）', 'Year built (optional)'],
  'fy.f.tax': ['过户税费怎么分（选填）', 'Who pays the transfer taxes (optional)'],
  'fy.f.preview': ['大家看到的样子', 'What people see'],
  'fy.f.notes': ['发布须知', 'Before you list'],
  'fy.notes.1': ['只发真实存在、能租能卖的房；租出、卖了马上标。', 'Only real homes you can let or sell; mark them as soon as they go.'],
  'fy.notes.2': ['个人只发自己的房，中介请开房产中介门店。', 'A person lists their own home; agents list as a store.'],
  'fy.notes.3': ['照片要是这套房，第一张是实拍。', 'Photos of this home; the first one a real room.'],
  'fy.notes.4': ['价钱和费用写实，不能收看房费、定金。', 'True prices and costs; no viewing fees or deposits up front.'],
  'fy.notes.5': ['不能写限国籍、民族、宗教；只有合租和床位能限男女。', 'Never limit by nationality, people or faith; only a room or a bed may be for women or men.'],
  'fy.notes.6': ['违规会被收起来和停用发布。', 'Breaking the rules gets the home put away and you stopped.'],
  'fy.f.notes_ok': ['我看过了，会照着做', 'I have read it and will keep to it'],
  'fy.f.held': ['你的账号还新，这一套先审核再出现，一般 2 小时内', 'Your account is new: this home is checked first, usually within 2 hours'],
  'fy.f.count': ['在架 {live}/{max} 套 · 今天发了 {today}/{day} 套', 'Up {live}/{max} · listed today {today}/{day}'],
  'fy.f.back': ['上一步', 'Back'], 'fy.f.next': ['下一步', 'Next'], 'fy.f.publish': ['发布', 'Publish'], 'fy.f.save': ['保存', 'Save'],
  'fy.f.saved_review': ['已提交，审核通过后大家就看得到', 'Sent; it shows once checked'], 'fy.f.saved': ['已发布', 'Published'],
  'fy.f.need_h': ['发房源之前', 'Before you list'],
  'fy.f.need_avatar': ['发房源要有自己的头像（真人或能认出你的图），租客才放心', 'A home needs a picture of you, so tenants can trust you'],
  'fy.f.set_avatar': ['选一张头像', 'Pick a picture'],
  'fy.f.stopped': ['你暂时不能发房源', 'You cannot list homes for now'],
  // 我的房源
  'fy.mine_intro': ['自己发的房子：在租在售、审核中、结束的，和收藏的', 'Homes you listed, and the ones you saved'],
  'fy.mt.live': ['在租在售', 'Up'], 'fy.mt.pending': ['审核中', 'Being checked'], 'fy.mt.ended': ['结束的', 'Ended'], 'fy.mt.favs': ['收藏的', 'Saved'],
  'fy.mine_none': ['还没有发过房子', 'No homes yet'], 'fy.favs_none': ['还没有收藏', 'Nothing saved yet'],
  'fy.unread': ['{n} 条新消息', '{n} new messages'],
  // errors
  'fy.e.gate': ['先填社区昵称、确认年龄和社区规范', 'Set your community name, your age and the rules first'],
  'fy.e.gone': ['这一套不存在或已删除', 'This home does not exist or was deleted'],
  'fy.e.no_place': ['这个位置不在平台开放的城市里', 'This place is not in a city of the platform'],
  'fy.e.folded': ['这一套收起来了，等平台看完才能改', 'This home is put away until the platform looks'],
  'fy.e.ended': ['这一套已经结束了', 'This home has ended'],
  'fy.e.notes': ['先看一下发布须知', 'Read the notes first'],
  'fy.e.stopped': ['{day} 前不能发房源', 'You cannot list homes before {day}'], 'fy.e.stopped_forever': ['你已被停用房屋', 'You can no longer list homes'],
  'fy.e.presale': ['期房只能由开发商或中介用门店发布', 'A home not yet built is listed by its developer or an agent'],
  'fy.e.photos': ['至少要 {n} 张房间照片', 'At least {n} photos of the home'],
  'fy.e.banned': ['“{w}”这一类不能在房屋里发', '“{w}” cannot be listed here'],
  'fy.e.discrim': ['不能写限国籍、民族、宗教（“{w}”）', 'Never limit by nationality, people or faith (“{w}”)'],
  'fy.e.gender': ['只有合租和床位能限男女（“{w}”）', 'Only a room or a bed may be for women or men (“{w}”)'],
  'fy.e.contact': ['介绍里不能放电话、微信号和链接，填在联系一栏', 'No numbers, accounts or links in the text: use the contact fields'],
  'fy.e.currency': ['这套房的价钱要按 {cur} 写，重新看一下填的数再发', 'This home is priced in {cur}: look at the price, then send it again'],
  'fy.e.caps': ['预付最多 {a} 个月、押金最多 {d} 个月', 'At most {a} months ahead and {d} of deposit'],
  'fy.e.repeat': ['你已经发过这一套了，去改那一条', 'You listed this home already: edit that one'],
  'fy.e.price_up': ['价钱 7 天里只能降，{day} 以后才能涨', 'A price only goes down within 7 days; it can go up after {day}'],
  'fy.e.too_many': ['个人同时最多 {n} 套。房子多的像是中介，请开一家房产中介门店', 'A person has {n} up at most. That many is an agent\'s: open a real estate store'],
  'fy.e.too_many_new': ['新号同时只能发 {n} 套', 'A new account lists {n} at once'],
  'fy.e.reveal_limit': ['每人每天看 {n} 套的电话，明天再看', '{n} numbers a day; more tomorrow'],
  'fy.e.reveal_stop': ['一下子看了太多号码，{day} 后再看', 'Too many numbers too fast; try after {day}'],
  'fy.e.too_early': ['到期前 3 天才能续期', 'You can renew in the last 3 days'],
  'fy.e.video_failed': ['有一段视频没处理成功，拿掉换一段', 'A video did not come out: take it off and pick another'],
  'fy.e.daily': ['每天最多发 {n} 套', 'Up to {n} homes a day'],
  'fy.e.chats': ['今天问的房子太多了，明天再问', 'You asked about many homes today; try tomorrow'],
})
