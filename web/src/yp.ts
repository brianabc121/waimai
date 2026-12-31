// 黄页 (docs/YELLOW_PAGES_DESIGN.md): what the channel 黄页, a category's
// list, an entry's page, listing one and 我的黄页 read and send, and their
// texts. Texts are [zh, en]; the other languages are in locales/. The prefix
// is yp.; the platform's tab is views/admin/community/ypAdmin.ts (ad.yp.).
// An entry's recommendations (likes), comments and reports are its post's,
// through posts.ts by its post_id.
import { ApiError, get, newKey, post, put, del } from './api'
import { extend, has, intlTag, locale, t } from './i18n'
import { communityError, type FeedPost, type PostFace, type PostMedia } from './posts'
import type { PostPhoto } from './plaza'
import { mall } from './mall'
import { jobError, type DealSide, type DealView } from './jobs'
import { dealLast, type ListingPhoto } from './market'
import { isPhoneCheck, phoneApiText } from './phoneMsg'
import { deviceID } from './postStats'
import type { ListingAd } from './tgAd'
import type { OpsSrc } from './ops'

export type YpKind = 'business' | 'person' | 'org'
export type YpPlace = 'shop' | 'visit' | 'online'
export type YpMark = 'store' | 'phone' | 'claimed' | 'platform'
export type YpMode = 'open' | 'view' | 'off'
// where one the platform put in is from (YY63): its own visit, or the source's name, and the month
export function ypOpsFrom(s: OpsSrc): string {
  const name = s.kind === 'own' ? t('yp.ops_own') : s.name
  return s.date ? t('yp.ops_from_d', { name, date: s.date }) : t('yp.ops_from', { name })
}
export type YpState = 'live' | 'review' | 'paused' | 'folded' | 'removed'
export interface YpCatRef { slug: string; names: Record<string, string>; icon?: string; top?: string }
// state: open, closed, rest (休息到 until), ask (要预约), none (not said); h24 round the clock
// paused: a store's, its orders paused (暂停营业, HY37)
export interface YpOpen { state: 'open' | 'closed' | 'rest' | 'ask' | 'none' | 'paused'; h24?: boolean; until?: string }
export interface YpCard {
  code: string; kind: YpKind; name: string; tagline?: string; category: YpCatRef | null; area?: string
  place_mode: YpPlace; distance_km?: number; visit_km?: number; open: YpOpen; langs: string[]
  recs: number; comments: number; marks: YpMark[]; stale?: boolean; photo?: string; post_id: number
  // it has numbers to show (看电话); none when a person keeps them back; unclaimed: 网友登记 · 未认领
  phones: boolean; unclaimed?: boolean
  // accounts: a WeChat, WhatsApp… to show with them, or alone (one the platform put in may have no phone)
  accounts?: boolean
  // a store's: its brand's page (在线点单, HY14); hire: one that only hires, its page its jobs (看职位, HY48);
  // homes: a real estate agent, its page its homes (看房源)
  store?: string; hire?: boolean; homes?: boolean
  // numbers_held: hidden while the platform checks a complaint (号码核对中, HY34); flag: the yellow bar's reason (HY33)
  numbers_held?: boolean; flag?: YpFlagReason
  // pin: where it is on the list's map (a shop at its address; one who goes to people a round of area_m
  // about where they start, never their door); ask: 咨询 on its line, its keeper takes messages (HY5, HY13)
  pin?: YpPin; ask?: boolean
  // a store pays for it to be here (docs/LISTING_ADS_DESIGN.md TG69)
  ad?: ListingAd
  // ops: put in by the platform, where it is from (平台整理 · 待商家确认 until the platform checks it, then 平台核实), until its owner claims it (YY63, YY66)
  ops?: OpsSrc
}
export interface YpPin { lat: number; lng: number; area_m?: number }
// its post in the plaza's feed (同时发到动态, HY26): '' never sent, in, held (the platform looks first), out
export type YpFeed = '' | 'in' | 'held' | 'out'
export interface YpCategory {
  id: number; parent_id?: number; slug: string; names: Record<string, string>
  mode: 'open' | 'held' | 'platform' | 'banned'; kinds: YpKind[]; icon?: string; sort: number; hidden?: boolean; count: number; subs?: YpCategory[]
}
export interface YpHome { mode: YpMode; country?: string; categories: YpCategory[]; total: number; new: YpCard[]; top: YpCard[]; new_days: number; hotlines: YpHotline[] }
// 常用电话 (HY60): the platform keeps them for a country, or one city of it; checked_at the day an editor checked it
export interface YpHotline { id: number; country: string; plaza_id?: number; names: Record<string, string>; notes: Record<string, string>; phone: string; sort: number; checked_at: string }
export interface YpList { entries: YpCard[]; more: boolean; next?: number; mode: YpMode; category?: YpCatRef }
// days: Monday first, each day up to three spans ["08:00", "20:00"]
export interface YpHours { mode: 'week' | '24h' | 'ask' | 'none'; days?: [string, string][][] }
// left: how many more entries' numbers today, of day in all
export interface YpNumbers { phones: string[]; messengers: Record<string, string>; left?: number; day?: number; held?: boolean }
// whether there is anything in them to show
export const hasNumbers = (n: YpNumbers | null | undefined) => !!n && (n.phones.length > 0 || Object.keys(n.messengers ?? {}).length > 0)
// 报错 (HY33): the reasons; the first three, said by enough people, hang the yellow bar
export type YpFlagReason = 'dead_number' | 'closed' | 'moved' | 'wrong_address' | 'wrong_hours' | 'duplicate' | 'other'
export interface YpFlagFix { address?: string; hours?: YpHours }
export interface YpFlag { id: number; reason: YpFlagReason; note?: string; fix?: YpFlagFix; at: string }
// what its keeper is told: the yellow bar until when and the days it was said, the rest still open, time to say it is still there
export interface YpFlags { bar?: YpFlagReason; bar_until?: string; bar_days?: string[]; open: YpFlag[]; ask?: boolean }
// one of an entry's numbers but the last digits, and whether it takes a text (to claim it, HY39; to say it is one's own, HY34)
export interface YpMasked { masked: string; texts: boolean }
export interface YpPhone { n: string; ok: string | null }
export interface YpPage extends YpCard {
  extra: YpCatRef[]; intro?: string; price_note?: string; photos: PostMedia[]; address?: string; lat?: number; lng?: number
  hours: YpHours; rest_until?: string; tz: string; website?: string; country: string; plaza_id?: number
  confirmed_at: string; created_at: string; by_others?: boolean; messengers: string[]
  // listed and kept by the platform (HY61)
  by_platform?: boolean
  phones_shown: boolean; numbers?: YpNumbers; recommended?: boolean; post?: FeedPost; state: YpState; logo?: string
  mine?: {
    fold_why?: string; phones: YpPhone[]; reveals: number; views: number
    category: string; extra: string[]; messengers: Record<string, string>; visit_km: number; at?: [number, number]
    flags?: YpFlags
  }
  // claim: not claimed, its owner may (HY39); appeal: claimed by someone else (HY43); asked: the reader's claim waiting (photos, appeal)
  claim?: boolean; appeal?: boolean; asked?: 'photos' | 'appeal'; masked?: YpMasked[]
  // 站内咨询 (HY13): its keeper takes messages here; ask_id the reader's conversation of it, to open again
  ask?: boolean; ask_id?: number
  id: number // names it in a card sent in a chat (分享, HY16)
}
export interface YpMineCard extends YpCard {
  state: YpState; fold_why?: string; own: boolean; reveals: number; views: number; created_at: string
  // ask: time to say it is still there (HY35); flags: what people said is wrong, open; flag_until: the yellow bar's end (HY33)
  ask?: boolean; confirmed_at: string; flags?: number; flag_until?: string
  // feed: its post in the feed; feedable: theirs to send there now, once (HY26)
  feed: YpFeed; feedable?: boolean
}
export interface YpQuota {
  // why one cannot list now: gate, muted, off, paused, closed, blocked, limit
  why?: string; gate?: string[]; blocked_until?: string
  own: number; max: number; newbie: boolean; adds_today: number; adds_day: number; adds: number; adds_max: number
  today: number; new_day: number; need_notes: boolean; mode: YpMode
  phone_max: number // how many entries one number may be on (HY20)
}
// hidden: one that is not out: only that it is there; deleted: the reader's own, deleted not long ago: listed again it is looked at first
export interface YpSame { code: string; name: string; kind: YpKind; area: string; claimed: boolean; mine?: boolean; why: 'phone' | 'name'; hidden?: boolean; deleted?: boolean }
export interface YpIn {
  kind: YpKind; own: boolean; category: string; extra: string[]; name: string; tagline: string; intro: string; photos: PostPhoto[]
  phones: string[]; phones_shown: boolean; messengers: Record<string, string>; website: string
  place_mode: YpPlace; address: string; at: [number, number] | null; visit_km: number; plaza: number
  hours: YpHours; rest_until: string; langs: string[]; price_note: string; not_same: boolean; notes_ok: boolean; lang: string
  to_feed?: boolean
}
// feed: where its post went in the feed when sent there too (full: a store's post of the day is out already)
export interface YpSaved { id: number; code: string; status: 'review' | 'live' | 'folded' | 'removed'; post_id: number; feed?: 'in' | 'held' | 'full' | 'out' }
export interface YpAsk {
  plaza?: number; lat?: number; lng?: number; cat?: string; sort?: string; q?: string
  zh?: boolean; open?: boolean; visit?: boolean; online?: boolean; marked?: boolean; kind?: string; offset?: number
  // ads by 离我近 (docs/LISTING_ADS_DESIGN.md TG63); seen: the ads' codes of the pages before (TG67)
  ads?: boolean; seen?: string
}

export const YP_KINDS: YpKind[] = ['business', 'person', 'org']
export const YP_SORTS = ['near', 'rec', 'new'] as const
export const YP_MARKS: YpMark[] = ['store', 'phone', 'claimed', 'platform']
export const YP_MESSENGERS = ['whatsapp', 'viber', 'wechat', 'line', 'telegram'] as const
export const YP_VISIT_KMS = [5, 10, 20, 50, 0]
export const YP_PHOTOS_MAX = 9
export const YP_NAME_MAX = 40
export const YP_TAGLINE_MAX = 30
export const YP_PRICE_MAX = 100
export const YP_INTRO_MAX = 1000
export const YP_LANGS_MAX = 6
// "大家常搜" on the first page: categories many look for
export const YP_POPULAR = ['movers', 'aircon', 'translation', 'chinese-grocery', 'airport-transfer', 'dentist', 'cleaning', 'driving-school']
// the report's reasons (HY32), each one of a post's (posts.ts REPORT_REASONS)
export const YP_REPORTS: Record<string, string> = {
  scam: 'scam', impersonate: 'fake', banned: 'illegal', sexual: 'sexual', false_info: 'fake', paid_recs: 'spam',
  harass: 'harass', privacy: 'privacy', spam: 'spam', other: 'other',
}

// a text the platform wrote in a few languages, in the reader's
export function langText(m: Record<string, string> | null | undefined): string {
  const n = m ?? {}
  return n[locale.value] || (locale.value.startsWith('zh') ? n.zh : n.en) || n.zh || n.en || ''
}
// a number as dialled: digits and a plus
export const telOf = (phone: string) => 'tel:' + phone.replace(/[^\d+]/g, '')

function query(a: Record<string, unknown>): string {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(a)) {
    if (v === undefined || v === null || v === '' || v === false || v === 0) continue
    p.set(k, v === true ? '1' : String(v))
  }
  const s = p.toString()
  return s ? '?' + s : ''
}
const C = '/customer/yp'
const at = () => {
  const l = mall.loc
  return l && l.lat != null && l.lng != null ? { lat: l.lat, lng: l.lng } : {}
}
export const ypHome = (plaza?: number) => get<YpHome>('/yp/home' + query({ plaza, ...at() }))
export const ypCategories = () => get<{ categories: YpCategory[] }>('/yp/categories').then(r => r.categories)
export const ypList = (a: YpAsk) => get<YpList>((a.q ? '/yp/search' : '/yp/list') + query({ ...at(), ...a }))
// edit: to be changed by who keeps it, the pictures' addresses as they are saved back
export const ypPage = (code: string, edit = false) => get<YpPage>(`/yp/entries/${encodeURIComponent(code)}` + query({ ...at(), edit: edit ? 1 : undefined }))
export const ypReveal = (code: string) => post<YpNumbers>(`/yp/entries/${encodeURIComponent(code)}/reveal`, {})
export const ypQuota = (country = '') => get<YpQuota>(`${C}/quota` + query({ country }))
export const myYp = (country = '') => get<{ entries: YpMineCard[]; quota: YpQuota }>(`${C}/mine` + query({ country }))
export const createYp = (e: YpIn, key = newKey()) => post<YpSaved>(C, e, { 'Idempotency-Key': key })
export const editYp = (code: string, e: YpIn) => put<YpSaved>(`${C}/${encodeURIComponent(code)}`, e)
export const ypSame = (a: { name: string; phones: string[]; at: [number, number] | null; country: string; except?: string }) =>
  post<{ entries: YpSame[] }>(`${C}/check`, a).then(r => r.entries)
export const ypPhoneCode = (phone: string, country: string) => post<{ sent: boolean; dev_code?: string }>(`${C}/phone-code`, { phone, country })
export const ypPhoneCheck = (phone: string, country: string, code: string) => post<{ phone: string }>(`${C}/phone-check`, { phone, country, code }).then(r => r.phone)
export const pauseYp = (code: string, on: boolean) => put(`${C}/${encodeURIComponent(code)}/pause`, { on })
export const deleteYp = (code: string) => del(`${C}/${encodeURIComponent(code)}`)
export const foldYpComment = (id: number, on: boolean) => put(`${C}/comments/${id}/fold`, { on })
// keeping them true (HY33–HY36, HY39–HY43)
const E = (code: string) => `/yp/entries/${encodeURIComponent(code)}`
export interface YpFlagIn { reason: YpFlagReason; note?: string; address?: string; hours?: YpHours }
export const flagYp = (code: string, f: YpFlagIn) => post(`${E(code)}/flag`, f)
export const ypFlags = (code: string) => get<YpFlags>(`${C}/${encodeURIComponent(code)}/flags`)
export const confirmYp = (code: string) => put(`${C}/${encodeURIComponent(code)}/confirm`, {})
// 发到动态 after it was listed, once (HY26)
export const ypToFeed = (code: string) => post<{ feed: 'in' | 'held' }>(`${C}/${encodeURIComponent(code)}/feed`, {})
export const settleYpFlag = (code: string, id: number, adopt: boolean) => put(`${C}/${encodeURIComponent(code)}/flags/${id}`, { adopt })
export type YpRole = 'owner' | 'manager'
export const ypClaimCode = (code: string, phone: number) => post<{ sent: boolean; dev_code?: string }>(`${E(code)}/claim-code`, { phone })
export const claimYp = (code: string, a: { role: YpRole; phone: number; code: string }) => post<YpSaved>(`${E(code)}/claim`, a)
export const askYpClaim = (code: string, a: { kind: 'photos' | 'appeal'; role: YpRole; phone?: string; country?: string; note?: string }) =>
  post<{ id: number }>(`${E(code)}/claim-ask`, a)
export const ypNumberCode = (code: string, phone: number) => post<{ sent: boolean; dev_code?: string }>(`${E(code)}/number-code`, { phone })
export const complainYpNumber = (code: string, phone: number, otp: string) => post(`${E(code)}/number`, { phone, code: otp })

// 站内咨询 (HY13, §22.5): a conversation of an entry, the asker's and its
// keeper's, as a listing's (jobs/DealChat.vue). The first message opens it.
// side: asker (who asks), keeper (whose entry it is); gone: the entry was
// deleted or taken down; moved: another keeps it now than the one asked: the
// conversation only read
export interface YpChatView extends DealView { side: 'asker' | 'keeper'; entry: YpCard; other: PostFace; gone?: boolean; moved?: boolean }
export interface YpChatRow {
  id: number; side: 'asker' | 'keeper'; code: string; name: string; other: PostFace
  last_text: string; last_sender: 'me' | 'them' | ''; last_at: string; unread: number; open: boolean; blocked: boolean
}
const YC = '/customer/yp-asks'
export const ypChatPath = (id: number) => `/me/yp-chats/${id}`
export const ypChatSide = (id: number): DealSide => ({ base: `${YC}/${id}` })
export const startYpChat = (code: string, body: string, clientId: string) =>
  post<{ id: number }>(`${E(code)}/ask`, { body, client_id: clientId }, { 'Idempotency-Key': newKey() })
export const ypChatOf = (id: number, before = 0) => get<YpChatView>(`${YC}/${id}` + (before ? `?before=${before}` : ''))
export const sendYpChatPhoto = (id: number, photo: ListingPhoto, clientId: string) =>
  post<{ id: number }>(`${YC}/${id}/photo`, { photo, client_id: clientId }, { 'Idempotency-Key': newKey() })
// the line of the inbox: the last message
export function ypChatLast(r: YpChatRow): string {
  if (r.last_text === '[recalled]') return t(r.last_sender === 'me' ? 'ix.recalled_me' : 'ix.recalled_them')
  return (r.last_sender === 'me' ? t('ch.you') : '') + dealLast(r.last_text)
}
export function ypChatError(e: unknown): string {
  if (e instanceof ApiError) {
    const d = (e.details ?? {}) as Record<string, any>
    switch (e.code) {
      case 'YP_NO_ASK': return t('yp.chat.e.no_ask')
      case 'YP_NOT_FOUND': return t('yp.e.gone')
      case 'DAILY_LIMIT': if (d.what === 'yp_asks') return t('yp.chat.e.daily', { n: d.limit ?? 0 }); break
      case 'MUTED': case 'COMMUNITY_OFF': case 'COMMUNITY_PAUSED': case 'WORDS_BLOCKED': return communityError(e)
    }
  }
  return jobError(e)
}
export const YP_FLAG_REASONS: YpFlagReason[] = ['dead_number', 'closed', 'moved', 'wrong_address', 'wrong_hours', 'duplicate', 'other']
export const YP_BAR_REASONS: YpFlagReason[] = ['dead_number', 'closed', 'moved']
// the days a yellow bar's flags came, "12-20、12-22"
export const ypBarDays = (days: string[] = []) => days.join(t('yp.list_sep'))
// a better week's hours a flag brought, as one line
export function hoursText(h: YpHours | undefined): string {
  if (!h) return ''
  if (h.mode !== 'week') return t('yp.hours.' + h.mode)
  return hoursLines(h).map(l => `${l.day} ${l.text}`).join(t('yp.list_sep'))
}
// what someone did on an entry's page (HY47): asked the way, asked the store; once a person a day, never a word back
export function ypHit(code: string, k: 'nav' | 'ask') {
  void post(`/yp/entries/${encodeURIComponent(code)}/hit`, { k, device: deviceID() }).catch(() => null)
}

// ---- how things are said ----

// a category's name: the page's own words for the platform's categories,
// else what the platform wrote for one it added
export function catName(c: { slug: string; names?: Record<string, string> } | null | undefined): string {
  if (!c) return ''
  const k = 'yp.cat.' + c.slug
  if (has(k)) return t(k)
  const n = c.names ?? {}
  return n[locale.value] || (locale.value.startsWith('zh') ? n.zh : n.en) || n.zh || n.en || c.slug
}
// a category's tile: its top category's colour and emoji
const TONES: Record<string, string> = {
  food: '#b8562f', shopping: '#3f7d58', services: '#3d6fa3', renovation: '#8a6236', auto: '#a33d32', housing: '#6c5a91',
  education: '#2f7c84', health: '#3b8b6e', beauty: '#b0477a', business: '#5b5f6b', community: '#9b2c22', leisure: '#7a4fa0',
}
export const ypTone = (c: YpCatRef | null | undefined) => TONES[c?.top || c?.slug || ''] ?? '#8a6d4f'
export const ypIcon = (c: YpCatRef | null | undefined) => c?.icon || '📒'
// where it is, on a list: "Makati · 1.2 公里", "上门 · 10 公里内", "线上"
export function whereText(e: Pick<YpCard, 'place_mode' | 'visit_km' | 'distance_km' | 'area'>): string {
  if (e.place_mode === 'online') return t('yp.online')
  if (e.place_mode === 'visit') return e.visit_km ? t('yp.visit_km', { n: e.visit_km }) : t('yp.visit_city')
  const d = e.distance_km
  const km = d == null ? '' : d < 1 ? t('yp.m', { n: Math.max(50, Math.round(d * 1000 / 50) * 50) }) : t('yp.km', { n: d < 10 ? d.toFixed(1) : Math.round(d) })
  return [e.area, km].filter(Boolean).join(' · ')
}
const dayShort = (iso: string) => {
  const d = new Date(iso + 'T00:00:00')
  return isNaN(d.getTime()) ? iso : d.toLocaleDateString(intlTag(), { month: 'numeric', day: 'numeric' })
}
// open now: "营业中", "已休息", "休息到 1/3", "要预约", "24 小时"
export function openText(o: YpOpen): string {
  if (o.state === 'open') return o.h24 ? t('yp.open.h24') : t('yp.open.open')
  if (o.state === 'rest') return o.until ? t('yp.open.rest', { d: dayShort(o.until) }) : t('yp.open.closed')
  return t('yp.open.' + o.state)
}
export const langNameYp = (l: string) => t('jb.lang.' + l)
export const ypDate = (iso: string) => new Date(iso).toLocaleDateString(intlTag(), { year: 'numeric', month: 'long', day: 'numeric' })
// a list of a city: /directory/ph/makati/movers; without a city's address,
// /directory/search?cat=movers. more: the rest of its query (q, sort)
export function ypListTo(city: { country: string; slug?: string } | null | undefined, cat = '', more: Record<string, string | undefined> = {}) {
  if (city?.slug) return { path: `/directory/${city.country.toLowerCase()}/${city.slug}` + (cat ? '/' + cat : ''), query: more }
  return { path: '/directory/search', query: { cat: cat || undefined, ...more } }
}
// what a week's hours say: "每天 08:00–20:00", else day by day
export function hoursLines(h: YpHours): { day: string; text: string }[] {
  if (h.mode !== 'week' || !h.days) return []
  const txt = (d: [string, string][]) => d.length ? d.map(s => `${s[0]}–${s[1]}`).join(', ') : t('yp.closed_day')
  const all = h.days.map(txt)
  if (all.every(x => x === all[0])) return [{ day: t('yp.every_day'), text: all[0] }]
  return all.map((text, i) => ({ day: t('yp.day.' + i), text }))
}

export function ypError(e: unknown): string {
  if (!(e instanceof ApiError)) return (e as Error)?.message ?? String(e)
  const d = (e.details ?? {}) as Record<string, any>
  const day = (v: unknown) => v ? new Date(String(v)).toLocaleString(intlTag()) : ''
  if (isPhoneCheck(e.code)) return phoneApiText(e)
  switch (e.code) {
    case 'YP_NOT_FOUND': case 'NOT_FOUND': return t('yp.e.gone')
    case 'YP_CATEGORY': return t('yp.e.category')
    case 'YP_OFF': return t('yp.e.off')
    case 'YP_SAME': return t('yp.e.same')
    case 'YP_PERSONAL_NUMBER': return t('yp.e.personal_number')
    case 'YP_NUMBER_TRIES': return t('yp.e.number_tries')
    case 'YP_PHONE_UNCHECKED': return t('yp.e.phone_unchecked')
    case 'YP_PHONE_FULL': return t('yp.e.phone_full', { n: d.max ?? 3 })
    case 'YP_LIMIT': return t(d.newbie ? 'yp.e.limit_new' : 'yp.e.limit', { n: d.max ?? 0 })
    case 'YP_ADDS_LIMIT': return t('yp.e.adds_limit', { day: d.day ?? 0, max: d.max ?? 0 })
    case 'YP_NOTES': return t('yp.e.notes')
    case 'YP_BLOCKED': return d.until ? t('yp.e.blocked_until', { day: day(d.until) }) : t('yp.e.blocked')
    case 'YP_BANNED': return t('yp.e.banned', { word: String(d.word ?? '') })
    case 'YP_RESERVED_NAME': return t('yp.e.reserved', { word: String(d.word ?? '') })
    case 'YP_PLATFORM_ONLY': return t('yp.e.platform_only')
    case 'YP_KIND_CATEGORY': return t('yp.e.kind_category')
    case 'YP_CATEGORY_BANNED': return t('yp.e.category_banned')
    case 'YP_LINK': return t('yp.e.link')
    case 'YP_GO_HOMES': return t('yp.e.go_homes', { word: String(d.word ?? '') })
    case 'YP_PERSON_OWN': return t('yp.e.person_own')
    case 'YP_REVEAL_LIMIT': return t('yp.e.reveal_limit', { n: d.max ?? 30 })
    case 'YP_REVEAL_STOP': return t('yp.e.reveal_stop', { day: day(d.until) })
    case 'YP_OWN_REC': return t('yp.e.own_rec')
    case 'YP_COMMENT_FOLD': return t('yp.e.comment_fold')
    case 'YP_POST': return t('yp.e.post')
    case 'YP_MERGED': return t('yp.e.gone')
    case 'YP_STORE_NOT_OPEN': return t('yp.e.store_not_open')
    case 'YP_STORE_EXTRAS': return t('yp.e.store_extras', { n: d.max ?? 3 })
    case 'YP_STORE_SAME_CATEGORY': return t('yp.e.store_same_category')
    case 'YP_STORE_OWN': return t('yp.e.store_own')
    case 'YP_CLAIM_NOT_SHOP': return t('yp.e.claim_not_shop')
    case 'YP_OWN_FLAG': return t('yp.e.own_flag')
    case 'YP_FLAGGED': return t('yp.e.flagged')
    case 'YP_FLAG_NOT_FOUND': return t('yp.e.flag_gone')
    case 'YP_FLAG_NO_FIX': return t('yp.e.flag_no_fix')
    case 'YP_STORE_SYNCED': return t('yp.e.store_synced')
    case 'YP_NOT_CLAIMABLE': return t('yp.e.not_claimable')
    case 'YP_NO_TEXTS': return t('yp.e.no_texts')
    case 'YP_CLAIM_PENDING': return t('yp.e.claim_pending')
    case 'YP_CLAIMS_OPEN': return t('yp.e.claims_open')
    case 'YP_FED': return t('yp.e.fed')
    case 'YP_NOT_LIVE': return t('yp.e.not_live')
    case 'YP_FEED_FULL': return t('yp.e.feed_full')
    case 'YP_FEED_OUT': return t('yp.e.feed_out')
    case 'OTP_INVALID': return t('yp.e.code')
    case 'OTP_WAIT': return t('yp.e.code_wait')
    case 'OTP_DAILY_LIMIT': return t('yp.e.code_limit')
    case 'YP_CODES_DAY': return t('yp.e.codes_day')
    case 'DAILY_LIMIT':
      if (d.what === 'yp') return t('yp.e.daily', { n: d.limit ?? 0 })
      if (d.what === 'yp_flag') return t('yp.e.flag_daily', { n: d.limit ?? 0 })
      break
  }
  return communityError(e)
}

extend({
  // the channel (HY1–HY9)
  'yp.nav': ['黄页', 'Directory'], 'yp.page': ['黄页', 'Directory'], 'yp.mine': ['我的黄页', 'My listings'],
  'yp.title': ['{city} 附近的商家、服务和机构', 'Businesses, services and organisations near {city}'],
  'yp.title_here': ['附近的商家、服务和机构', 'Businesses, services and organisations nearby'],
  'yp.total': ['圈里 {n} 条', '{n} in this area'],
  'yp.search_ph': ['搜商家、服务、电话', 'Search businesses, services, phone numbers'],
  'yp.search_in': ['在“{cat}”里搜', 'Search in {cat}'],
  'yp.search': ['搜索', 'Search'], 'yp.cats_all': ['全部分类', 'All categories'],
  'yp.new': ['登记一条', 'List a business'], 'yp.add': ['推荐一家', 'Recommend one'],
  'yp.popular': ['大家常搜', 'Popular'],
  'yp.new_h': ['附近新登记', 'New nearby'], 'yp.new_sub': ['{n} 天内', 'Last {n} days'],
  'yp.top_h': ['大家推荐多的', 'Most recommended'], 'yp.top_sub': ['圈里最近一年推荐最多', 'Most recommended here in the last year'],
  'yp.all': ['全部', 'All'],
  'yp.not_found': ['没找到要的？', 'Can\'t find it?'],
  'yp.own_sub': ['你自己的店或接的活', 'Your own business or the work you do'],
  'yp.add_sub': ['别人家的店，老板以后来认领', 'Someone else\'s shop; the owner can claim it later'],
  'yp.off': ['你所在的国家暂时没有开放黄页', 'The directory is not open in your country yet'],
  'yp.view_only': ['这里的黄页暂时只能看，不能登记', 'The directory here is read-only for now'],
  'yp.empty': ['这里还没有人登记，登记第一条吧', 'Nothing listed here yet. List the first one'],
  'yp.safety_h': ['用黄页的安全提示', 'Staying safe'],
  'yp.safety': ['平台不经手钱，也不担保服务。上门服务先问清价钱，别提前转账给没见过的人；医疗、签证、法律请核对对方的执照。标记点开都写清楚验证了什么。',
    'The platform handles no money and vouches for no service. Agree the price first, and never pay ahead to someone you have not met; check the licence of a doctor, a visa agent or a lawyer. Each mark says what was checked.'],
  // a list (HY5–HY8)
  'yp.sort.near': ['离我近', 'Nearest'], 'yp.sort.rec': ['推荐多', 'Most recommended'], 'yp.sort.new': ['最新登记', 'Newest'],
  'yp.f.zh': ['会说中文', 'Speaks Chinese'], 'yp.f.open': ['现在营业', 'Open now'], 'yp.f.visit': ['能上门', 'Comes to you'],
  'yp.f.online': ['线上办', 'Online'], 'yp.f.marked': ['已核实', 'Verified'], 'yp.f.kind': ['商家 · 个人 · 机构', 'Business · person · organisation'],
  'yp.f.title': ['筛选', 'Filters'], 'yp.f.reset': ['重设', 'Reset'], 'yp.f.done': ['好了', 'Done'],
  'yp.kind.business': ['商家', 'Business'], 'yp.kind.person': ['个人服务', 'Personal service'], 'yp.kind.org': ['机构和社团', 'Organisation'],
  'yp.kind.all': ['不限', 'Any'],
  'yp.kind_sub.business': ['店和公司', 'Shops and companies'], 'yp.kind_sub.person': ['只能本人登', 'Only by the person'],
  'yp.kind_sub.org': ['同乡会、商会、社团', 'Associations, chambers, clubs'],
  'yp.crumb': ['黄页', 'Directory'],
  'yp.more': ['加载更多', 'Load more'],
  'yp.none': ['附近这一类还没有，推荐一家或登记一条吧', 'None here yet. Recommend one or list your own'],
  'yp.none_q': ['没搜到“{q}”', 'Nothing found for “{q}”'],
  'yp.none_filtered': ['没有符合条件的', 'Nothing matches'],
  'yp.ask_plaza': ['去广场问问', 'Ask the plaza'],
  'yp.ask_plaza_note': ['“去广场问问”会带着搜的词发一条动态，邻居在评论里告诉你。', '“Ask the plaza” starts a post with what you searched; neighbours answer in the comments.'],
  'yp.ask_plaza_body': ['有没有人知道附近哪里有“{q}”？', 'Does anyone know where to find “{q}” around here?'],
  'yp.phone_hit': ['这个号码是', 'This number is'],
  'yp.phone_note': ['按号码只查得到商家和机构。个人服务的号码查不到（个人号码不给反查）。', 'A number finds businesses and organisations only; a person\'s number is never looked up.'],
  'yp.scam_tip': ['接到自称“使馆”“移民局”的电话？先挂断，在这里搜官方电话打回去核实。', 'A call from the “embassy” or “immigration”? Hang up, find their official number here and call back.'],
  // an entry on a list
  'yp.km': ['{n} 公里', '{n} km'], 'yp.m': ['{n} 米', '{n} m'],
  'yp.visit_km': ['上门 · {n} 公里内', 'Comes to you · within {n} km'], 'yp.visit_city': ['上门 · 整个城市圈', 'Comes to you · whole area'],
  'yp.online': ['线上', 'Online'],
  'yp.open.open': ['营业中', 'Open'], 'yp.open.closed': ['已休息', 'Closed'], 'yp.open.rest': ['休息到 {d}', 'Closed until {d}'],
  'yp.open.ask': ['要预约', 'By appointment'], 'yp.open.none': ['营业时间没写', 'Hours not given'], 'yp.open.h24': ['24 小时', '24 hours'],
  'yp.open.paused': ['暂停营业', 'Paused'],
  'yp.recs': ['{n} 推荐', '{n} recommend'], 'yp.comments_n': ['{n} 评论', '{n} comments'],
  'yp.mark.store': ['平台商家', 'On the platform'], 'yp.mark.phone': ['电话已验证', 'Phone checked'],
  'yp.mark.claimed': ['已认领', 'Claimed'], 'yp.mark.platform': ['平台核实', 'Verified by us'],
  'yp.mark_d.store': ['在本平台开店营业，资料跟店铺同步', 'Runs a store on this platform; the details follow the store'],
  'yp.mark_d.phone': ['这个号码收过我们的验证码', 'This number received our code'],
  'yp.mark_d.claimed': ['老板本人在管这一条', 'The owner keeps this listing'],
  'yp.mark_d.platform': ['平台人工核对过地址和电话', 'We checked the address and number by hand'],
  'yp.marks_h': ['标记验证了什么', 'What the marks mean'],
  'yp.mark_note': ['标记不代表平台担保服务质量', 'A mark does not vouch for the service'],
  'yp.unclaimed': ['网友登记 · 未认领', 'Added by a neighbour · unclaimed'],
  // put in by the platform (docs/OPS_API_DESIGN.md YY63, YY66)
  'yp.ops': ['平台整理 · 待商家确认', 'Put together by us · owner to confirm'],
  'yp.ops_from': ['资料来源：{name}', 'Source: {name}'], 'yp.ops_from_d': ['资料来源：{name}（{date}）', 'Source: {name} ({date})'],
  'yp.ops_own': ['平台实地采集', 'Gathered on the spot by us'],
  'yp.ops_link': ['看来源', 'See the source'],
  'yp.ops_unchecked': ['还没有人核实过，电话和营业时间可能有变化。', 'Nobody has checked it yet; the number and hours may have changed.'],
  'yp.ops_checked': ['平台的人核实过名称、地址和电话。', 'Our team checked the name, address and number.'],
  'yp.ops_claim_d': ['这一条是平台整理的，还没人认领。认领以后由你来管资料，“平台整理”的标就去掉了。', 'We put this together and nobody has claimed it. Claim it to look after the details yourself; the “Put together by us” label then goes.'],
  'yp.stale': ['半年多没确认', 'Not confirmed in six months'],
  'yp.reveal': ['看电话', 'Show number'], 'yp.reveal_acct': ['看联系方式', 'Show contact'], 'yp.reveal_login': ['登录后看电话', 'Sign in to see the number'],
  'yp.call': ['拨打', 'Call'], 'yp.copy': ['复制', 'Copy'], 'yp.copied': ['已复制', 'Copied'],
  'yp.left': ['今天还能看 {n} 个', '{n} more today'],
  'yp.reveal_note': ['登录后才看得到号码。每人每天看 {n} 个，防止有人整批抄号码。登记人只看得到有多少人看了电话，看不到是谁。',
    'Numbers show to people signed in, {n} a day each, so nobody copies them in bulk. The lister sees how many looked, never who.'],
  'yp.no_phones': ['这一条不公开电话', 'This listing keeps its number private'],
  'yp.contact_h': ['联系{name}', 'Contact {name}'],
  'yp.msg.whatsapp': ['WhatsApp', 'WhatsApp'], 'yp.msg.viber': ['Viber', 'Viber'], 'yp.msg.wechat': ['微信', 'WeChat'],
  'yp.msg.line': ['LINE', 'LINE'], 'yp.msg.telegram': ['Telegram', 'Telegram'],
  'yp.no_pay_ahead': ['对方让你先付定金、押金？平台不经手钱，见到人、谈好价再付。', 'Asked for a deposit first? The platform handles no money: pay once you meet and agree the price.'],
  // an entry's page (HY10–HY16)
  'yp.navigate': ['导航', 'Directions'], 'yp.address': ['地址', 'Address'],
  'yp.visit_area': ['上门服务范围：中心 {n} 公里内', 'Comes to you within {n} km'],
  'yp.visit_area_city': ['上门服务范围：整个城市圈', 'Comes to you anywhere in the area'],
  'yp.online_area': ['线上办，本国都能找', 'Works online, anywhere in the country'],
  'yp.no_home': ['上门的不显示住址，地图上不标点', 'No home address or pin for one who comes to you'],
  'yp.hours': ['营业时间', 'Hours'], 'yp.every_day': ['每天', 'Every day'], 'yp.closed_day': ['休息', 'Closed'],
  'yp.day.0': ['周一', 'Mon'], 'yp.day.1': ['周二', 'Tue'], 'yp.day.2': ['周三', 'Wed'], 'yp.day.3': ['周四', 'Thu'],
  'yp.day.4': ['周五', 'Fri'], 'yp.day.5': ['周六', 'Sat'], 'yp.day.6': ['周日', 'Sun'],
  'yp.hours.24h': ['每天 24 小时', 'Open 24 hours'], 'yp.hours.ask': ['要预约', 'By appointment'], 'yp.hours.none': ['没写营业时间', 'Hours not given'],
  'yp.rest_until': ['临时休息到 {d}', 'Closed until {d}'],
  'yp.langs': ['会说', 'Speaks'], 'yp.price': ['价钱', 'Prices'],
  'yp.price_note': ['价钱是登记人写的说明，平台不收、不算', 'Prices are the lister\'s own words; the platform takes and counts no money'],
  'yp.intro': ['介绍', 'About'], 'yp.website': ['网站', 'Website'], 'yp.also_in': ['也在', 'Also in'],
  'yp.confirmed': ['{d} 确认过还在营业', 'Confirmed still open on {d}'],
  'yp.listed_on': ['{d} 登记', 'Listed on {d}'],
  'yp.by_others': ['网友推荐的，老板还没认领', 'Recommended by a neighbour; the owner has not claimed it'],
  'yp.by_platform': ['平台登记，照官方网站核对', 'Listed by the platform, checked against the official site'],
  'yp.hot_h': ['常用电话', 'Useful numbers'],
  'yp.hot_by': ['平台编 · {d} 核对过', 'By the platform · checked {d}'],
  'yp.hot_call': ['拨打 {n}', 'Call {n}'],
  'yp.hot_note': ['平台照官方网站编写、定期核对。使馆、警察和领保热线不会打电话让你转账，接到这样的电话先挂断，再打这里的号码核实。',
    'Kept by the platform from the official sites and checked again and again. Embassies, the police and consular hotlines never call you to transfer money: hang up and call the number here.'],
  'yp.recommend': ['推荐', 'Recommend'], 'yp.recommended': ['已推荐', 'Recommended'],
  'yp.recs_people': ['{n} 人推荐', '{n} recommend'], 'yp.recs_none': ['还没有人推荐', 'No recommendations yet'],
  'yp.talk': ['评论', 'Comments'], 'yp.talk_all': ['全部评论', 'All comments'], 'yp.talk_none': ['还没有评论', 'No comments yet'],
  'yp.talk_ph': ['说说你的体验…', 'Share how it went…'], 'yp.send': ['发送', 'Send'],
  'yp.talk_held': ['评论已提交，审核后大家才看得到', 'Sent; it shows once checked'],
  'yp.folded_n': ['有 {n} 条评论被登记人折叠', '{n} comments folded by the lister'],
  'yp.fold': ['折叠', 'Fold'], 'yp.unfold': ['取消折叠', 'Unfold'], 'yp.lister': ['登记人', 'Lister'],
  'yp.safe': ['平台不经手钱。上门服务先问清价钱，别提前转账给没见过的人', 'The platform handles no money. Agree the price first, and never pay ahead to someone you have not met'],
  'yp.safe_cert': ['请核对对方的执照或资质', 'Check their licence or credentials'],
  'yp.menu': ['更多', 'More'], 'yp.share': ['复制链接', 'Copy link'], 'yp.report': ['举报', 'Report'],
  'yp.edit': ['编辑', 'Edit'], 'yp.pause': ['暂停', 'Pause'], 'yp.resume': ['恢复', 'Resume'], 'yp.delete': ['删除', 'Delete'],
  'yp.del_confirm': ['删除后这条黄页和它的推荐、评论都看不到了，确定删除？', 'Delete this listing? Its recommendations and comments go with it.'],
  'yp.st.folded': ['这一条暂时收起来了', 'This listing is put away for now'],
  'yp.st.paused': ['你暂停了这一条，大家暂时看不到', 'You paused this listing; nobody sees it for now'],
  'yp.st.review': ['审核中，通过后大家才看得到', 'Being checked; it shows once approved'],
  'yp.st.removed': ['这一条被平台拿掉了', 'The platform took this listing down'],
  'yp.st.live': ['已发布', 'Live'],
  'yp.fold_why.stale': ['很久没确认还在营业', 'Not confirmed for a long time'], 'yp.fold_why.flags': ['好几个人说已经关门了', 'Several people said it closed'],
  'yp.fold_why.unkept': ['没人维护', 'Nobody keeps it'], 'yp.fold_why.platform': ['平台收起来了', 'Put away by the platform'],
  'yp.fold_why.store': ['门店关掉了', 'Turned off by the store'],
  'yp.mine_stats': ['近 7 天 {r} 人看了电话 · 共 {v} 次浏览', '{r} saw the number in 7 days · {v} views'],
  'yp.gone': ['这一条不存在或已删除', 'This listing does not exist or was deleted'],
  // reporting (HY32)
  'yp.rp.h': ['为什么举报', 'Why report'], 'yp.rp.sub': ['违规，交平台', 'A broken rule, for the platform'],
  'yp.rp.scam': ['诈骗、要先转账', 'Scam, asks to pay first'], 'yp.rp.impersonate': ['冒充别人或机构', 'Pretends to be someone else'],
  'yp.rp.banned': ['不能登的服务', 'Not allowed here'], 'yp.rp.sexual': ['色情擦边', 'Sexual'], 'yp.rp.false_info': ['信息虚假', 'False information'],
  'yp.rp.paid_recs': ['拿好处换推荐', 'Buys recommendations'], 'yp.rp.harass': ['骚扰', 'Harassment'], 'yp.rp.privacy': ['泄露个人信息', 'Leaks private details'],
  'yp.rp.spam': ['广告刷屏', 'Spam'], 'yp.rp.other': ['其他', 'Other'],
  'yp.rp.note': ['补充说明（选填）', 'More details (optional)'],
  'yp.rp.rule': ['30 天内 3 个不同的人举报诈骗、冒充或不能登的服务，这一条先收起来等平台看。', 'When 3 people report a scam, an impersonation or a banned service within 30 days, it is put away until the platform looks.'],
  'yp.rp.go': ['提交举报', 'Send report'], 'yp.rp.done': ['收到了，平台会尽快看', 'Thanks, the platform will look soon'],
  // listing one (HY17–HY27)
  'yp.f.title_new': ['登记一条', 'List a business'], 'yp.f.title_add': ['推荐一家', 'Recommend one'], 'yp.f.title_edit': ['改资料', 'Edit listing'],
  'yp.f.step1': ['是谁', 'Who'], 'yp.f.step2': ['资料', 'Details'], 'yp.f.step3': ['发出', 'Publish'],
  'yp.f.own': ['登我自己的', 'My own'], 'yp.f.own_sub': ['我的店、我接的活', 'My shop, the work I do'],
  'yp.f.adds': ['推荐一家', 'Recommend one'], 'yp.f.adds_sub': ['别人家的店或社团', 'Someone else\'s shop or club'],
  'yp.f.category': ['分类', 'Category'], 'yp.f.cat_top': ['选大类', 'Pick a group'], 'yp.f.cat_sub': ['选小类', 'Pick a category'],
  'yp.f.extra': ['副分类（选填，最多 2 个）', 'More categories (optional, up to 2)'],
  'yp.f.cat_held': ['先审', 'Checked first'], 'yp.f.cat_platform': ['只能平台登', 'Platform only'],
  'yp.f.name': ['名称', 'Name'], 'yp.f.name_hint': ['招牌上的名字，不加广告语、电话、地点', 'The name on the sign; no slogans, numbers or places'],
  'yp.f.name_hint_person': ['写“称呼 · 做什么”，比如“陈师傅 · 空调清洗维修”', 'Write “name · what you do”, like “Mr Chen · aircon cleaning”'],
  'yp.f.phone': ['电话', 'Phone'], 'yp.f.phone2': ['第二个电话（选填）', 'Second number (optional)'],
  'yp.f.phone_ph': ['本国号码，比如 0917 555 0142', 'A local number, like 0917 555 0142'],
  'yp.f.same_h': ['这家可能已经登过了', 'This may be listed already'],
  'yp.f.same_hidden': ['已经有人登过一条，现在没有公开', 'Someone listed one already; it is not public now'],
  'yp.f.same_phone': ['同一个电话', 'Same number'], 'yp.f.same_name': ['名称相近、离得很近', 'Similar name, very close by'],
  'yp.f.same_yes': ['就是这家，去看看', 'That\'s it, take a look'], 'yp.f.same_no': ['不是，继续登', 'No, go on'],
  'yp.f.same_note': ['同一个电话最多出现在 {n} 条。', 'A number can be on {n} listings at most.'],
  'yp.f.same_mine': ['这是你登的', 'You listed this'],
  'yp.f.same_deleted': ['你最近删掉的', 'You deleted it not long ago'],
  'yp.f.same_deleted_d': ['刚删掉又重登的，平台先看过才公开。', 'One listed again soon after it was deleted is checked before it shows.'],
  'yp.f.same_new': ['又找到可能是同一家的，请先看一下', 'Another that may be the same was found: look at it first'],
  'yp.f.tagline': ['一句话', 'One line'], 'yp.f.tagline_ph': ['比如“挂机、吸顶机清洗加氟，修好再收钱”', 'Like “Wall and ceiling units, cleaned and refilled”'],
  'yp.f.verify': ['验证', 'Check'], 'yp.f.verified': ['已验证', 'Checked'], 'yp.f.verify_need': ['个人服务必须验证电话', 'A personal service must check its number'],
  'yp.f.verify_hint': ['验证过的电话挂“电话已验证”', 'A checked number shows “Phone checked”'],
  'yp.code_again': ['重新发送', 'Send again'], 'yp.code_again_in': ['{n} 秒后可重新发送', 'Send again in {n}s'], 'yp.code_other': ['换个号码', 'Use another number'],
  'yp.f.span_add': ['加一个时段', 'Add hours'], 'yp.f.span_del': ['删掉这个时段', 'Remove these hours'],
  'yp.f.saved_before': ['刚才那一次已经登记上了，不用再登。先到“我的黄页”看看，要改就在那里改。', 'The last try was listed after all, no need to list it again. See it in your listings, and change it there.'],
  'yp.f.code_sent': ['验证码已发到 {n}', 'Code sent to {n}'], 'yp.f.code_ph': ['6 位验证码', '6-digit code'], 'yp.f.code_go': ['确认', 'Confirm'],
  'yp.f.shown': ['公开电话', 'Show my number'], 'yp.f.shown_sub': ['关掉就只能站内咨询', 'Off: people reach you here only'],
  'yp.f.messengers': ['社交账号（选填）', 'Messaging apps (optional)'],
  'yp.f.msg_ph': ['号码或账号', 'Number or account'],
  'yp.f.where': ['在哪', 'Where'],
  'yp.f.pm.shop': ['有地址', 'Has an address'], 'yp.f.pm.shop_sub': ['到店', 'Visit them'],
  'yp.f.pm.visit': ['上门', 'Comes to you'], 'yp.f.pm.visit_sub': ['不露住址', 'No home address'],
  'yp.f.pm.online': ['线上', 'Online'], 'yp.f.pm.online_sub': ['本国都能找', 'Whole country'],
  'yp.f.pick_map': ['在地图上选位置', 'Pick on the map'], 'yp.f.picked': ['已选位置', 'Place picked'],
  'yp.f.address_ph': ['地址（大家看得到）', 'Address (shown to all)'],
  'yp.f.visit_from': ['从哪里出发（选填，不公开）', 'Where you start from (optional, never shown)'],
  'yp.f.visit_note': ['从你的位置往外 {n} 公里，地图上只画范围，不标点。', 'Up to {n} km from where you are; only the range shows, never a pin.'],
  'yp.f.visit_note_city': ['整个城市圈都去，地图上不标点。', 'Anywhere in the area; never a pin.'],
  'yp.f.km': ['{n} 公里', '{n} km'], 'yp.f.km_city': ['整个城市圈', 'Whole area'],
  'yp.f.hours': ['营业时间', 'Hours'],
  'yp.f.hm.week': ['按星期', 'Weekly'], 'yp.f.hm.24h': ['24 小时', '24 hours'], 'yp.f.hm.ask': ['要预约', 'Appointment'], 'yp.f.hm.none': ['不写', 'Not given'],
  'yp.f.same_all': ['每天一样', 'Same every day'], 'yp.f.rest': ['临时休息到（选填）', 'Closed until (optional)'],
  'yp.f.langs': ['会说的语言（最多 6 种）', 'Languages spoken (up to 6)'],
  'yp.f.price': ['价钱说明（选填）', 'Prices (optional)'], 'yp.f.price_ph': ['比如“小搬 ₱1,500 起，按楼层加价”', 'Like “Small moves from ₱1,500, more for stairs”'],
  'yp.f.intro': ['介绍（选填）', 'About (optional)'], 'yp.f.intro_ph': ['做什么、多久了、怎么约', 'What you do, for how long, how to book'],
  'yp.f.photos': ['照片（选填，最多 9 张）', 'Photos (optional, up to 9)'], 'yp.f.photo_add': ['加照片', 'Add'],
  'yp.f.photo_err': ['照片没传上，换一张试试', 'That photo did not upload; try another'],
  'yp.f.website': ['网站（选填）', 'Website (optional)'], 'yp.f.website_ph': ['https://…', 'https://…'],
  'yp.f.preview': ['大家看到的样子', 'What people see'],
  'yp.f.notes': ['登记须知', 'Before you list'], 'yp.f.notes_sub': ['第一次登记看一次', 'Once, the first time'],
  'yp.notes.1': ['写真实信息；名称只写招牌上的名字或“称呼 · 做什么”。', 'Real details only; the name on the sign, or “name · what you do”.'],
  'yp.notes.2': ['个人号码只能本人登；别人的店可以推荐，号码不能是别人的私人号码。', 'A personal number is listed by its owner only; you may recommend a shop, never with someone\'s private number.'],
  'yp.notes.3': ['平台不经手钱，也不担保服务；不能拿好处换推荐。', 'The platform handles no money and vouches for no service; never trade favours for recommendations.'],
  'yp.notes.4': ['换汇、贷款、博彩、代孕、色情擦边、假证、代办使馆证件这些不能登。', 'No money changing, loans, gambling, surrogacy, sexual services, fake papers or embassy-paper agents.'],
  'yp.notes.5': ['信息变了要更新；违规会被收起来和停用。', 'Keep it up to date; breaking the rules gets it put away and you stopped.'],
  'yp.f.notes_ok': ['我知道了', 'Understood'],
  'yp.f.held': ['你注册不久、还没完成过订单，先审核再出现，一般 1 小时内。签证、医疗、法律这些分类也会先审。', 'Your account is new and has no order yet, so this is checked first, usually within an hour. Visas, health and legal categories are checked first too.'],
  'yp.f.held_cat': ['这个分类先审核再出现，一般 1 小时内。', 'This category is checked first, usually within an hour.'],
  'yp.f.back': ['上一步', 'Back'], 'yp.f.next': ['下一步', 'Next'], 'yp.f.publish': ['登记', 'List it'], 'yp.f.save': ['保存', 'Save'],
  'yp.f.quota': ['自己的 {own}/{max} 条 · 今天推荐了 {adds}/{day} 家', 'Your own {own}/{max} · recommended today {adds}/{day}'],
  'yp.f.saved_review': ['已提交，审核通过后大家就看得到', 'Sent; it shows once checked'],
  'yp.why.muted': ['你在社区被限制了，暂时不能登记', 'You are restricted in the community and cannot list for now'],
  'yp.why.off': ['你关掉了社区，打开后才能登记', 'You turned the community off; turn it on to list'],
  'yp.why.paused': ['社区暂时停用，稍后再来', 'The community is paused; come back later'],
  'yp.why.closed': ['你所在的国家暂时不能登记黄页', 'Listing is not open in your country yet'],
  'yp.why.blocked': ['你暂时不能登记和修改黄页', 'You cannot list or edit for now'],
  'yp.why.limit': ['自己的黄页同时最多 {n} 条', 'Up to {n} of your own at once'],
  // 我的黄页
  'yp.mine_intro': ['自己登的和推荐的黄页，看电话和浏览的人数', 'What you listed and recommended, and how many looked'],
  'yp.mine_own': ['自己的', 'My own'], 'yp.mine_added': ['推荐的', 'Recommended'],
  'yp.mine_none': ['还没有登记过，登记你的店或接的活吧', 'Nothing yet. List your business or the work you do'],
  // errors
  'yp.e.gone': ['这一条不存在或已删除', 'This listing does not exist or was deleted'],
  'yp.e.category': ['没有这个分类', 'No such category'],
  'yp.e.off': ['这里暂时不能登记黄页', 'Listing is not open here yet'],
  'yp.e.same': ['这家可能已经登过了，先看看下面这几条', 'This may be listed already; look at these first'],
  'yp.e.personal_number': ['这个号码像是个人号码，要本人来登', 'This looks like a personal number; its owner lists it'],
  'yp.e.number_tries': ['今天填了好几个别人的个人号码，明天再来登', 'You entered several other people’s personal numbers today; try again tomorrow'],
  'yp.e.phone_unchecked': ['个人服务的电话要先收验证码验证', 'Check a personal service\'s number with the code first'],
  'yp.e.phone_full': ['这个电话已经在 {n} 条黄页上了', 'This number is on {n} listings already'],
  'yp.e.limit': ['自己的黄页同时最多 {n} 条', 'Up to {n} of your own at once'],
  'yp.e.limit_new': ['新号同时只能登 {n} 条', 'A new account lists {n} at once'],
  'yp.e.adds_limit': ['推荐一家每天最多 {day} 家、一共 {max} 家', 'Recommend up to {day} a day and {max} in all'],
  'yp.e.notes': ['先看一下登记须知', 'Read the notes first'],
  'yp.e.blocked': ['你暂时不能登记和修改黄页', 'You cannot list or edit for now'],
  'yp.e.blocked_until': ['{day} 前不能登记和修改黄页', 'You cannot list or edit before {day}'],
  'yp.e.banned': ['“{word}”这一类不能在黄页登', '“{word}” cannot be listed here'],
  'yp.e.reserved': ['名称里有“{word}”，只能平台登记或认领后核实', 'A name with “{word}” is listed by the platform, or claimed and verified'],
  'yp.e.platform_only': ['这一类只能平台登记', 'Only the platform lists these'],
  'yp.e.kind_category': ['这个分类不收这一种', 'This category does not take this type'],
  'yp.e.category_banned': ['这一类不能在黄页登', 'This cannot be listed here'],
  'yp.e.link': ['介绍里不能放链接，网址填在“网站”一栏', 'No links in the text; put it in “Website”'],
  'yp.e.go_homes': ['出租、出售房子请发到“房屋”（写了“{word}”），黄页只登房产中介这样的门店', 'Homes to rent or sell go in Homes (it says “{word}”); the directory takes agencies only'],
  'yp.go_homes': ['去发房源', 'List a home'],
  'yp.e.person_own': ['个人服务只能本人登', 'A personal service is listed by the person'],
  'yp.e.reveal_limit': ['每人每天看 {n} 个号码，明天再看', '{n} numbers a day; more tomorrow'],
  'yp.e.reveal_stop': ['一下子看了太多号码，{day} 后再看', 'Too many numbers too fast; try after {day}'],
  'yp.e.own_rec': ['不能推荐自己登的', 'You cannot recommend your own listing'],
  'yp.e.comment_fold': ['登记人不能删评论，只能折叠', 'A lister folds comments, never deletes them'],
  'yp.e.post': ['这条帖子跟着黄页走，去黄页里改', 'This post follows its listing; change the listing'],
  'yp.e.store_not_open': ['门店开始营业以后才在黄页里', 'Your store is in the directory once it opens'],
  'yp.e.store_extras': ['每个品牌另外最多登 {n} 条', 'Up to {n} more listings a brand'],
  'yp.e.store_same_category': ['这个品牌已经有这个分类的一条了，换一个分类', 'This brand already has a listing in this category; pick another'],
  'yp.e.store_own': ['自动的那一条不能删，可以关掉', 'Your automatic listing cannot be deleted; turn it off instead'],
  'yp.e.claim_not_shop': ['这一条看起来不是你们店的：在那一条的页面上点“这是我的店？认领”', 'This does not look like your store: use “Is this yours? Claim it” on its page'],
  // a store's (HY14, HY46, HY48)
  'yp.order': ['在线点单', 'Order online'], 'yp.jobs': ['看职位', 'See jobs'], 'yp.homes': ['看房源', 'See homes'], 'yp.ask_store': ['咨询', 'Message'],
  'yp.store_paused': ['店家暂停营业了，暂时不能点单', 'The store has paused orders for now'],
  'yp.rec_bar': ['来过、用过觉得好？推荐一下，邻居就知道了', 'Been here and liked it? Recommend it so neighbours know'],
  'yp.rec_bar_go': ['推荐这家', 'Recommend'], 'yp.rec_bar_done': ['谢谢你的推荐', 'Thanks for recommending'],
  'yp.e.code': ['验证码不对或过期了', 'Wrong or expired code'],
  'yp.e.code_wait': ['验证码刚发过，等一分钟再发', 'A code was just sent; wait a minute'],
  'yp.e.code_limit': ['这个号码今天收的验证码太多了，明天再试', 'Too many codes to this number today; try tomorrow'],
  'yp.e.codes_day': ['你今天要的验证码太多了，明天再试', 'You asked for too many codes today; try tomorrow'],
  'yp.e.daily': ['每天最多新登 {n} 条', 'Up to {n} new listings a day'],
  // the platform's categories (HY4); one the platform adds says its own name
  'yp.cat.food': ['餐饮美食', 'Food & drink'], 'yp.cat.chinese-restaurant': ['中餐馆', 'Chinese restaurants'], 'yp.cat.hotpot-bbq': ['火锅烧烤', 'Hotpot & BBQ'],
  'yp.cat.tea-coffee': ['奶茶咖啡', 'Tea & coffee'], 'yp.cat.bakery': ['面包甜品', 'Bakery & desserts'], 'yp.cat.snacks': ['小吃快餐', 'Snacks & fast food'],
  'yp.cat.catering': ['宴会和外烩', 'Banquets & catering'], 'yp.cat.food-wholesale': ['食材批发', 'Food wholesale'],
  'yp.cat.shopping': ['超市购物', 'Shopping'], 'yp.cat.chinese-grocery': ['中国超市', 'Chinese groceries'], 'yp.cat.convenience': ['便利店', 'Convenience stores'],
  'yp.cat.phones-digital': ['手机数码', 'Phones & electronics'], 'yp.cat.furniture': ['家电家具', 'Appliances & furniture'],
  'yp.cat.clothes-baby': ['服装母婴', 'Clothes & baby'], 'yp.cat.gifts-flowers': ['礼品鲜花', 'Gifts & flowers'],
  'yp.cat.services': ['生活服务', 'Home services'], 'yp.cat.cleaning': ['家政保洁', 'Cleaning'], 'yp.cat.nanny': ['月嫂保姆', 'Nannies & maternity care'],
  'yp.cat.movers': ['搬家货运', 'Movers'], 'yp.cat.appliance-repair': ['家电维修', 'Appliance repair'], 'yp.cat.aircon': ['空调清洗维修', 'Aircon cleaning & repair'],
  'yp.cat.plumbing-electric': ['水电维修', 'Plumbing & electrical'], 'yp.cat.locksmith': ['开锁换锁', 'Locksmiths'], 'yp.cat.drain': ['管道疏通', 'Drain cleaning'],
  'yp.cat.laundry': ['洗衣', 'Laundry'], 'yp.cat.pets': ['宠物', 'Pets'], 'yp.cat.photo': ['摄影摄像', 'Photo & video'], 'yp.cat.wedding': ['婚庆', 'Weddings'],
  'yp.cat.renovation': ['装修建材', 'Renovation'], 'yp.cat.interior': ['装修设计', 'Renovation & design'], 'yp.cat.rewiring': ['水电改造', 'Rewiring & pipes'],
  'yp.cat.custom-furniture': ['家具定制', 'Custom furniture'], 'yp.cat.hardware': ['建材五金', 'Building materials'], 'yp.cat.curtains-lights': ['窗帘灯具', 'Curtains & lights'],
  'yp.cat.auto': ['汽车出行', 'Cars & transport'], 'yp.cat.airport-transfer': ['接送机和包车', 'Airport transfers & charters'], 'yp.cat.car-rental': ['租车', 'Car rental'],
  'yp.cat.car-repair': ['汽车维修保养', 'Car repair'], 'yp.cat.driving-school': ['驾照驾校', 'Driving schools'], 'yp.cat.motorbike': ['摩托车', 'Motorbikes'],
  'yp.cat.housing': ['房产住宿', 'Property & stays'], 'yp.cat.real-estate': ['房产中介', 'Real estate agents'], 'yp.cat.hotels': ['酒店民宿', 'Hotels & stays'],
  'yp.cat.property-mgmt': ['物业管理', 'Property management'],
  'yp.cat.education': ['教育培训', 'Education'], 'yp.cat.chinese-school': ['中文学校', 'Chinese schools'], 'yp.cat.intl-school': ['国际学校', 'International schools'],
  'yp.cat.tutoring': ['补习家教', 'Tutoring'], 'yp.cat.language': ['英语和菲语', 'English & Filipino lessons'], 'yp.cat.arts': ['才艺兴趣', 'Arts & hobbies'],
  'yp.cat.study-abroad': ['留学咨询', 'Study abroad'],
  'yp.cat.health': ['医疗健康', 'Health'], 'yp.cat.clinic': ['医院诊所', 'Hospitals & clinics'], 'yp.cat.dentist': ['牙科', 'Dentists'],
  'yp.cat.tcm': ['中医针灸推拿', 'Chinese medicine'], 'yp.cat.pharmacy': ['药房', 'Pharmacies'], 'yp.cat.checkup': ['体检化验', 'Check-ups & labs'],
  'yp.cat.counselling': ['心理咨询', 'Counselling'],
  'yp.cat.beauty': ['美容美发', 'Beauty'], 'yp.cat.hair': ['理发', 'Hair'], 'yp.cat.nails': ['美甲美睫', 'Nails & lashes'], 'yp.cat.skincare': ['美容护肤', 'Skincare'],
  'yp.cat.massage': ['按摩足疗', 'Massage'], 'yp.cat.fitness': ['健身瑜伽', 'Fitness & yoga'],
  'yp.cat.business': ['商务服务', 'Business services'], 'yp.cat.visa': ['签证移民', 'Visas & immigration'], 'yp.cat.translation': ['翻译公证', 'Translation & notary'],
  'yp.cat.accounting': ['会计报税', 'Accounting & tax'], 'yp.cat.company-setup': ['公司注册', 'Company registration'], 'yp.cat.lawyer': ['律师', 'Lawyers'],
  'yp.cat.printing': ['广告印刷', 'Printing & signs'], 'yp.cat.courier': ['物流快递', 'Couriers'], 'yp.cat.forwarding': ['集运', 'Parcel forwarding'],
  'yp.cat.insurance': ['保险', 'Insurance'], 'yp.cat.remittance': ['汇款', 'Remittance'],
  'yp.cat.community': ['华人社团和机构', 'Community & institutions'], 'yp.cat.embassy': ['使领馆', 'Embassies & consulates'],
  'yp.cat.government': ['政府机构', 'Government offices'], 'yp.cat.hometown': ['同乡会', 'Hometown associations'], 'yp.cat.chamber': ['商会', 'Chambers of commerce'],
  'yp.cat.association': ['华人社团', 'Chinese associations'], 'yp.cat.religion': ['宗教场所', 'Places of worship'], 'yp.cat.media': ['华文媒体', 'Chinese media'],
  'yp.cat.leisure': ['休闲娱乐', 'Leisure'], 'yp.cat.ktv': ['KTV', 'KTV'], 'yp.cat.sports-venue': ['球馆场地', 'Courts & venues'],
  'yp.cat.travel': ['旅行社', 'Travel agents'], 'yp.cat.outdoor': ['户外运动', 'Outdoors'], 'yp.cat.board-games': ['棋牌桌游', 'Board games'],
})

// 第二批② (docs/YELLOW_PAGES_DESIGN.md §22.4): the yellow bar, 报错, 还在营业, 认领, 号码投诉
extend({
  'yp.list_sep': ['、', ', '],
  // the yellow bar and the numbers held (HY33, HY34)
  'yp.bar.dead_number': ['有人说这家的电话打不通了', 'People say its number no longer answers'],
  'yp.bar.closed': ['有人说这家可能已经关门了', 'People say this place may have closed'],
  'yp.bar.moved': ['有人说这家可能已经搬走了', 'People say this place may have moved'],
  'yp.bar_sub': ['登记人正在核对，去之前先打个电话确认。', 'Its lister is checking: call before you go.'],
  'yp.held': ['号码核对中', 'Numbers being checked'],
  'yp.held_d': ['有人说这里的号码是他的私人号码，平台核对完之前先不显示。', 'Someone says a number here is their private one. It is hidden until the platform has checked.'],
  // 报错 (HY33)
  'yp.flag': ['报错', 'Something is wrong'],
  'yp.flag_h': ['这一条哪里不对？', 'What is wrong with it?'],
  'yp.flag_sub': ['报错交给登记人改，不会告诉他是谁报的；违规的请用“举报”。', 'This goes to its lister to fix, never who sent it. For breaking the rules, use Report.'],
  'yp.fr.dead_number': ['电话打不通', 'The number does not answer'],
  'yp.fr.closed': ['已经关门', 'It has closed'],
  'yp.fr.moved': ['搬走了', 'It has moved'],
  'yp.fr.wrong_address': ['地址不对', 'The address is wrong'],
  'yp.fr.wrong_hours': ['营业时间不对', 'The hours are wrong'],
  'yp.fr.duplicate': ['和另一条重复', 'It is listed twice'],
  'yp.fr.other': ['其他', 'Something else'],
  'yp.flag_note': ['正确的应该是…（可以不填）', 'What is right… (optional)'],
  'yp.flag_note_need': ['说说哪里不对', 'Say what is wrong'],
  'yp.flag_addr': ['正确的地址（可以不填）', 'The right address (optional)'],
  'yp.flag_hours_need': ['营业时间要填开门和关门两个时间，才能一起告诉登记人', 'Give both the opening and the closing time, so the lister gets them'],
  'yp.flag_hours': ['正确的营业时间（可以不填）', 'The right hours (optional)'],
  'yp.flag_days': ['哪几天开', 'Open on'],
  'yp.flag_go': ['提交', 'Send'],
  'yp.flag_done': ['谢谢，已经告诉登记人', 'Thank you: its lister is told'],
  // 认领 (HY39–HY43)
  'yp.claim_h': ['这是你的店？', 'Is this your place?'],
  'yp.claim_d': ['这一条是网友推荐的，还没人认领。认领以后由你来管，挂“已认领”。', 'Someone recommended this and nobody has claimed it. Claim it to look after it yourself, marked “Claimed”.'],
  'yp.claim_go': ['认领', 'Claim it'],
  'yp.claim_title': ['认领{name}', 'Claim {name}'],
  'yp.role.owner': ['我是老板', 'I am the owner'],
  'yp.role.manager': ['我是店长', 'I am the manager'],
  'yp.claim_to': ['验证码发到条目上的电话 {n}', 'The code goes to its number {n}'],
  'yp.claim_pick': ['发到哪个号码', 'Send it to'],
  'yp.no_texts': ['收不到短信', 'takes no texts'],
  'yp.send_code': ['发验证码', 'Send a code'],
  'yp.code_ph': ['验证码', 'The code'],
  'yp.claim_photos_q': ['号码换了、是座机收不到？', 'Number changed, or a landline?'],
  'yp.claim_photos_go': ['交照片给平台', 'Send photos to the platform'],
  'yp.claim_photos_d': ['招牌、店内、营业执照或名片任两样，3 个工作日内看。', 'Any two of: its sign, inside, a business permit or a card. We look within 3 working days.'],
  'yp.claim_after': ['认领后：推荐和评论都留着，你能回复、折叠，不能删；推荐的人会收到“被老板认领了，谢谢你”。', 'Once claimed, its recommendations and comments stay: you answer and fold them, never delete. Whoever recommended it is thanked.'],
  'yp.claim_done': ['认领好了，现在由你来管', 'Claimed: it is yours to look after now'],
  'yp.ask_photos_h': ['交照片认领', 'Claim with photos'],
  'yp.ask_phone': ['店里现在的电话', 'The number it has now'],
  'yp.ask_phone_d': ['通过后换上这个号码，你再收一次验证码就挂“电话已验证”。', 'Once agreed this number goes on; take a code to it to have it marked checked.'],
  'yp.ask_note': ['想对平台说的（可以不填）', 'Anything for the platform (optional)'],
  'yp.ask_send': ['提交，再去发照片', 'Send, then the photos'],
  'yp.ask_done': ['已提交。请在平台客服里发照片，3 个工作日内回复你。', 'Sent. Send the photos to Support: we answer within 3 working days.'],
  'yp.to_support': ['去平台客服发照片', 'Send the photos to Support'],
  'yp.ok': ['好的', 'OK'],
  'yp.appeal': ['这是我的店，被别人认领了', 'This is mine: someone else claimed it'],
  'yp.appeal_h': ['申诉：这是我的店', 'Appeal: this place is mine'],
  'yp.appeal_d': ['提交后，把能证明是你的店的材料（营业执照、你和招牌的合照、租约）发给平台客服，核实后转给你。', 'Then send proof it is yours (a business permit, you by its sign, the lease) to Support. Once checked it moves to you.'],
  'yp.appeal_phone': ['店里的电话（可以不填，通过后换上）', 'Its number (optional, put on once agreed)'],
  'yp.asked.photos': ['你的认领申请平台正在看', 'The platform is looking at your claim'],
  'yp.asked.appeal': ['你的申诉平台正在看', 'The platform is looking at your appeal'],
  // 这是我的私人号码 (HY34)
  'yp.my_number': ['这是我的私人号码', 'This is my private number'],
  'yp.num_d': ['用这个号码收验证码证明是你的；证明了马上藏起来，平台核对后拿掉。', 'Prove it with the code we text it: it is hidden at once and the platform takes it off.'],
  'yp.num_pick': ['哪一个号码是你的', 'Which number is yours'],
  'yp.num_go': ['藏起来', 'Hide it'],
  'yp.num_done': ['号码已经藏起来，平台核对后告诉你', 'It is hidden. The platform will tell you once it has checked'],
  // its keeper (HY33, HY35, HY49)
  'yp.bar_mine': ['有人报“{what}”（{days}），大家现在看到“{bar}”。{d}前不处理，这一条会先收起来。', 'People said “{what}” ({days}), and everyone sees “{bar}” now. Answer by {d}, or it is folded.'],
  'yp.bar_folded_mine': ['有人报“{what}”没有处理，这一条先收起来了。点“还在营业”马上恢复。', 'People said “{what}” and nobody answered, so it was folded. Tap “Still open” to bring it back.'],
  'yp.still_q': ['还在营业吗？', 'Still open?'],
  'yp.still': ['还在营业', 'Still open'],
  'yp.still_code': ['还在营业（重新收一次验证码）', 'Still open (take a code again)'],
  'yp.still_last': ['上次确认是 {d}。不确认会排到后面，再久会先收起来。', 'Last said open on {d}. Unanswered it goes to the end, and later it is folded.'],
  'yp.still_done': ['好的，已经确认还在营业', 'Done: it is said to be open'],
  'yp.change_phone': ['电话换了，改电话', 'Number changed: change it'],
  'yp.closed_now': ['我们已经关门了', 'We have closed'],
  'yp.closed_confirm': ['关门了就删掉这一条？推荐和评论一起删掉。', 'Closed for good? This entry goes, with its recommendations and comments.'],
  'yp.flagged_x': ['有人说{what}', 'Someone said: {what}'],
  'yp.fix_addr': ['正确的地址：{v}', 'The right address: {v}'],
  'yp.fix_hours': ['正确的时间：{v}', 'The right hours: {v}'],
  'yp.adopt': ['一键采纳', 'Take it in'],
  'yp.ignore': ['不对，忽略', 'Not right: ignore'],
  'yp.flags_note': ['报错只有登记人看得到（不知道是谁报的）；违规的举报直接交平台，不在这里。', 'Only you see these, never who sent them. Reports of breaking the rules go to the platform, not here.'],
  'yp.code_h': ['收一次验证码', 'Take a code'],
  'yp.code_go': ['确认', 'Confirm'],
  // 我的黄页
  'yp.mine_ask': ['还在营业吗？点一下“还在营业”', 'Still open? Tap “Still open”'],
  'yp.mine_flags': ['{n} 条报错等你看', '{n} flags to look at'],
  'yp.mine_bar': ['有人说可能关门了：{d}前点“还在营业”', 'People say it may have closed: tap “Still open” by {d}'],
  // errors
  'yp.e.own_flag': ['这是你登的，直接改资料就好', 'You keep this one: change it instead'],
  'yp.e.flagged': ['你 30 天内已经报过这个问题了', 'You said this of it in the last 30 days'],
  'yp.e.flag_gone': ['这条报错已经处理过了', 'That flag was dealt with already'],
  'yp.e.flag_no_fix': ['这条报错没有附正确信息，不能一键采纳', 'Nothing came with it to take in'],
  'yp.e.store_synced': ['门店的地址和营业时间跟着店铺设置，请去店铺设置里改', 'A store’s address and hours follow its shop: change them in its settings'],
  'yp.e.not_claimable': ['这一条不能认领', 'This one cannot be claimed'],
  'yp.e.no_texts': ['这个号码收不到短信，请交照片给平台', 'This number takes no texts: send photos to the platform instead'],
  'yp.e.claim_pending': ['你的申请平台正在看，请耐心等等', 'The platform is looking at your claim already'],
  'yp.e.claims_open': ['你有好几条申请在等平台看，处理完再提交', 'The platform is looking at enough of your claims: wait for those first'],
  'yp.e.flag_daily': ['今天报错已经 {n} 次了，明天再来', 'You flagged {n} times today: come back tomorrow'],
})

// 第二批③ (docs/YELLOW_PAGES_DESIGN.md §22.5): 站内咨询, the entry's card and 分享
extend({
  'yp.chat': ['咨询', 'Message'],
  'yp.chat_h': ['咨询 {name}', 'Message {name}'],
  'yp.chat_sub': ['消息发给登记这一条的人。不要提前转账，不要把验证码告诉别人。', 'It goes to whoever keeps this entry. Never pay ahead, never pass on a code you were sent.'],
  'yp.chat_ph': ['想问什么？比如：周六上午能上门吗', 'What would you like to ask? e.g. Can you come on Saturday morning?'],
  'yp.chat_send': ['发送', 'Send'],
  'yp.chat_open': ['继续咨询', 'Open the chat'],
  // 同时发到动态 (HY26) and the list's map (效果图 02)
  'yp.f.feed': ['同时发到广场动态', 'Also post it to the plaza feed'],
  'yp.f.feed_sub': ['大家在动态里也能看到，在那里点赞、评论和这条黄页是同一份。算你今天在广场的一条发言。', 'People see it in the feed too; likes and comments there are the same as on the listing. It counts as one of your posts today.'],
  'yp.to_feed': ['发到动态', 'Post to feed'],
  'yp.feed_confirm': ['发到广场动态？算你今天的一条发言，每条黄页只能发一次。', 'Post it to the plaza feed? It counts as one of your posts today, and each listing goes once.'],
  'yp.feed_done': ['已发到广场动态', 'Posted to the plaza feed'],
  'yp.feed_held': ['这个城市的动态要先审核，审核通过就出现在动态里', 'Posts in this city are checked first; it shows in the feed once checked'],
  'yp.fed.in': ['已发到动态', 'In the feed'],
  'yp.fed.held': ['动态审核中', 'Feed: being checked'],
  'yp.e.fed': ['这一条已经发过动态了', 'This one went to the feed already'],
  'yp.e.not_live': ['这一条现在没有发布，发布后才能发到动态', 'This one is not out now; it goes to the feed once it is'],
  'yp.e.feed_full': ['店铺今天的广场动态已经发过了，明天再发', 'The store posted to the plaza today already; post it tomorrow'],
  'yp.e.feed_out': ['店铺现在上不了广场（被暂停了，或店铺没有地图位置）', 'The store cannot post to the plaza now (paused, or the store has no place on the map)'],
  'yp.map_follows': ['跟着列表', 'Follows the list'],
  'yp.map_area': ['上门的不标点，只画服务范围', 'Those who come to you: only the area they cover, never a point'],
  'yp.map_none': ['这一页没有能标在地图上的', 'Nothing on this page goes on the map'],
  'yp.chat.title': ['黄页咨询', 'Directory chat'],
  'yp.chat.tag': ['黄页咨询', 'Directory'],
  'yp.chat.asker': ['你在咨询这一条', 'You are asking about this listing'],
  'yp.chat.keeper': ['有人在咨询你登记的这一条', 'Someone is asking about your listing'],
  'yp.chat.moved': ['这一条黄页换了登记人：这个聊天只能看不能发，再咨询请到它的页面。', 'Someone else keeps this listing now: this chat can only be read. Ask again on its page.'],
  'yp.chat.gone': ['这一条黄页已经删除或下架了，聊天只能看不能发。', 'This listing was deleted or taken down: the chat can only be read.'],
  'yp.chat.safety': ['链接不会发出去。见面交易、上门服务前先核对对方身份，不要提前转账。', 'Links are not sent. Check who they are before you meet or let them in, and never pay ahead.'],
  'yp.chat.hello_asker': ['说说你想问什么，对方回复了会通知你。', 'Say what you would like to know: you will hear when they answer.'],
  'yp.chat.photo': ['图片', 'Photo'],
  'yp.chat.e.no_ask': ['这一条不接受站内咨询，请打电话联系', 'This listing takes no messages here: call instead'],
  'yp.chat.e.daily': ['今天已经咨询了 {n} 家，明天再来', 'You messaged {n} listings today: come back tomorrow'],
  'yp.chat.e.photo': ['图片没传上去，再试一次', 'The photo did not go: try again'],
  // 分享 (HY16)
  'yp.share_open': ['分享', 'Share'],
  'yp.share_h': ['分享这一条黄页', 'Share this listing'],
  'yp.share_note': ['朋友打开链接就能看到这一条，看电话要先登录。', 'Anyone with the link sees it; numbers show once they sign in.'],
  'yp.share_qr': ['二维码', 'QR code'],
  'yp.share_system': ['用手机分享', 'Share from your phone'],
  'yp.share_group': ['发到我的群', 'Send to my group'],
})
