// 求职招聘 (docs/SECONDHAND_JOBS_DESIGN.md §7): what the channel's pages
// read and send, the conversation of an application, and the texts of the
// customer's pages. The store's side is in hiring.ts.
import { reactive, ref, watch } from 'vue'
import { customer } from './customer'
import type { Presence } from './presence'
import { ApiError, get, newKey, post, put } from './api'
import { brandName, statusName } from './im/rowTalk' // and its words: the lines of the inbox
import { extend, has, intlTag, isZh, money, pick, shown, t } from './i18n'
import type { PostFace, PostMedia } from './posts'
import type { ListingAd } from './tgAd'
import { dayRuns, presetOf, startsNow } from './seekerCard'
import { langName } from './langNames'
export { langName }
import { metresText } from './metres'
import { chipsOf, dateRuns, gigHours, gigTotal, type Chip, type ChipTone, type JobFit, type JobReach } from './jobFit'
import './plazaNav' // the channel's name

export interface JobLang { code: string; level: 'speak' | 'fluent' }
export interface JobShift { name: string; start: string; end: string }
export interface JobStore {
  brand: PostFace; name: string; rating?: number; reviews: number; days: number; orders: number; new: boolean
  address?: string; district?: string; city?: string; lat?: number; lng?: number
  // a merchant who only hires (docs/OPEN_HIRING_DESIGN.md §5.3): "商家", the
  // people it hired here, its industry, its page
  hire_only?: boolean; hires?: number; industry?: string; slug?: string
  // a person posting for their home or a one-off job (docs/OPEN_HIRING_DESIGN.md §8):
  // "个人发布 · 手机号已验证 · 在平台 1 年 · 招过 1 次人"; district: the area of the place of work
  person?: boolean
  // how many days ago they last had their messages open, 0 today, 31 that long
  // or longer, left out when not known; within how many hours they mostly
  // answer, left out when slower or too few to say (docs/JOBS_RESEARCH_DESIGN.md §3)
  came_days?: number; answer_h?: number
}
// a one-off job's day (§6.2)
export interface GigDate { date: string; start: string; end: string }
export interface JobCard {
  id: number; category: string; title: string; kind: string; headcount: number
  pay_min: number; pay_max: number; pay_unit: string; currency: string; pay_note?: string
  perks: string[]; langs: JobLang[]; experience: string; permit: string; at: string; phase: string
  store: JobStore; distance_m?: number; status?: string
  gig_dates?: GigDate[]; gig_hours?: number
  // store or person; live_in: living in the employer's home (§6.2)
  poster?: string; live_in?: boolean
  // an ad (广告 ⓘ, docs/LISTING_ADS_DESIGN.md TG69): a store's plan or the person's 推一推
  ad?: ListingAd
  // what matches the reader's job card, and whether they keep the job (docs/JOBS_RESEARCH_DESIGN.md §3)
  fit?: JobFit; fav?: boolean
}
export interface JobDetail extends JobCard {
  shifts: JobShift[]; hours_note?: string; days_week?: number; hours_week?: number; body: string; lang: string
  photos: PostMedia[]; expires_at: string; applied?: { id: number; status: string; thread_id: number }
  has_card: boolean; apply_age: number
  // how far it is for a reader with a job card
  reach?: JobReach
  // what they asked without applying (先问一句)
  asked?: JobAsked
}
export const JOB_ASKS = ['open', 'start', 'live'] as const
export type JobAskQ = typeof JOB_ASKS[number]
export interface JobAsked { id: number; thread_id: number; qs: string[]; answered: boolean }
export interface JobPage { jobs: JobCard[]; more: boolean; on: boolean; cats: string[]
  // where the next page starts: an ad from further down makes a page longer (TG66)
  next?: number
  // the industries with jobs where the page looks, the most first (§5.2)
  inds?: JobInd[]
  // how many one-off jobs are in the calendar
  gigs?: number
  // the order the list is in ("fit" without a card is "near"), and how many
  // match all of the reader's card, and all but one thing
  sort?: string; fits?: { all: number; near: number } }
export interface JobInd { code: string; n: number }
// a store on the map with its jobs, or a person's job in a circle (internal/app/hire_map.go)
export interface JobPin {
  lat: number; lng: number; n: number; ids: number[]; title: string
  pay_min: number; pay_max: number; pay_unit: string; currency: string; fit?: boolean; area_m?: number
}
export interface JobMapOut { pins: JobPin[]; jobs: number; cut?: boolean }
// the industries and their kinds of job (docs/OPEN_HIRING_DESIGN.md §5.1):
// who may post each (a merchant, a person), whether each job of it waits for
// the platform; names: what the platform calls it ({zh, en})
export interface HireIndustry { code: string; sort: number; active: boolean; icon: string; names: Record<string, string> }
export interface HireCategory {
  code: string; sort: number; active: boolean; role: string; post_kind: string; industry: string; who: string[]; prereview: boolean
  names: Record<string, string>
}
export interface HireTree { industries: HireIndustry[]; cats: HireCategory[] }
export interface SeekerExp { cat: string; span: string; note?: string }
export interface SeekerCard {
  name: string; wants: string[]; kinds: string[]; days: number[]; parts: string[]; start_on: string
  area: string; lat?: number; lng?: number; langs: JobLang[]; experience: SeekerExp[]; intro: string
  age_ok: boolean; updated_at?: string
  // told of new jobs that match all of it
  alerts?: boolean
}
// place: a person's interview is at the place of work, a place to meet or
// a public place (docs/OPEN_HIRING_DESIGN.md §8); name: the place's name
export interface Interview {
  at: string; who: string; bring: string; address: string; lat?: number; lng?: number; reply: '' | 'ok' | 'change' | 'meet'
  place?: string; name?: string; spot?: number
}
export interface DealMessage {
  id: number; sender: 'customer' | 'other' | 'system'; mine: boolean; kind: string; body: string
  data: Record<string, any>; risk?: string[]; lang?: string; at: string; removed?: boolean; by?: string
  // the message it quotes, whether its sender took it back, the reactions, w being the side (docs/IM_UX_DESIGN.md §6.7–§6.9)
  reply?: DealQuote; recalled?: boolean; reacts?: { e: string; w: string; n?: boolean }[] // n: new to the message's writer (docs/READ_RECEIPT_DESIGN.md §9)
  // a video sent before the reader ever wrote here: covered until tapped (docs/CHAT_VIDEO_DESIGN.md §11)
  blur?: boolean
}
export interface DealQuote { id: number; sender: string; kind: string; text?: string; recalled?: boolean }
export interface DealView {
  id: number; kind: string; open: boolean; closes_at?: string; blocked: boolean; blocked_me: boolean
  messages: DealMessage[]; other_read_id: number
  me?: 'customer' | 'other' // the reader's side
  presence?: Presence // the other side (docs/IM_UX_DESIGN.md §6.18)
  video?: boolean // this server makes the chats' videos (docs/CHAT_VIDEO_DESIGN.md)
}
export interface MyApplication {
  id: number; status: string; job: JobCard; thread_id: number; unread: number; last_text: string; last_at: string
  interview?: Interview; at: string; phone_sent: boolean; note?: string
}
export interface MyApplicationView extends MyApplication { card: SeekerCard | null; deal: DealView | null; ask?: JobAsked }
// sent, and not taken back: one who only asked has not applied
export const hasApplied = (status: string) => status !== 'withdrawn' && status !== 'asking'
export interface ApplyIn { card: SeekerCard; age_ok: boolean; permit_ok: boolean; share_phone: boolean; note: string }

// the kinds of job the platform seeds (hire_categories); the platform can turn some off
export const HIRE_CATS = ['waiter', 'cashier', 'cook', 'kitchen_help', 'dishwasher', 'packer', 'rider', 'drinks', 'manager', 'other'] as const
export const JOB_KINDS = ['full', 'part', 'hourly', 'gig'] as const
// by the job: a one-off job's only (§6.2)
export const PAY_UNITS = ['hour', 'day', 'month', 'job'] as const
// the industries the platform seeds, in its order (hire_industries)
export const HIRE_INDS = ['food', 'retail', 'domestic', 'care', 'education', 'beauty', 'repair', 'transport', 'factory', 'office', 'sales', 'hotel', 'tech', 'gig'] as const
export const EXPERIENCE = ['any', '1y', '3y'] as const
export const SEEKER_PARTS = ['morning', 'noon', 'evening'] as const
export const SEEKER_SPANS = ['m3', 'm6', 'y1', 'y2', 'y3', 'y5'] as const
export const HIRE_LANGS = ['zh', 'yue', 'nan', 'hak', 'en', 'tl', 'th', 'vi', 'ms', 'id', 'km', 'my', 'ja', 'ko'] as const
// the perks the channel's filter offers (every country has them)
export const FILTER_PERKS = ['meals', 'housing', 'transport', 'tips'] as const
export const JOB_REPORT_REASONS = ['fee', 'place', 'pay', 'discrim', 'harass', 'scam', 'impersonate', 'filled', 'other'] as const
export const DEAL_REPORT_REASONS = ['scam', 'harass', 'sexual', 'privacy', 'video', 'other'] as const

// ---- anyone ----
export interface JobAsk { lat?: number; lng?: number; cat?: string; ind?: string; poster?: string; q?: string; sort?: string; kind?: string; perks?: string[]; lang?: string; min_pay?: number; min_unit?: string; km?: number; offset?: number
  // the plaza's city (docs/PLAZA_RADIUS_DESIGN.md §6.5); far: past its circle
  plaza?: number; far?: 1
  // ads by 附近 in the city (docs/LISTING_ADS_DESIGN.md TG63), and the ads of the pages before (TG67)
  ads?: 1; seen?: string
  // a part of the map: south, west, north, east
  box?: string }
function query(a: Record<string, unknown>): string {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(a)) {
    if (v === undefined || v === null || v === '' || (Array.isArray(v) && !v.length)) continue
    p.set(k, Array.isArray(v) ? v.join(',') : String(v))
  }
  const s = p.toString()
  return s ? '?' + s : ''
}
export const jobs = (a: JobAsk) => get<JobPage>('/jobs' + query({ ...a }))
export const jobDetail = (id: number, lat?: number, lng?: number) => get<JobDetail>(`/jobs/${id}` + query({ lat, lng }))
// what is out on the map, in the city or in the part of it shown (box)
export const jobMap = (a: JobAsk) => get<JobMapOut>('/jobs/map' + query({ ...a }))
// the one-off jobs with a day to come; today: the date where they are
export const jobGigs = (a: JobAsk) => get<{ today: string; jobs: JobCard[] }>('/jobs/gigs' + query({ ...a }))
// the cards of a pin's jobs
export const jobCards = (ids: number[], lat?: number, lng?: number) => get<{ jobs: JobCard[] }>('/jobs/cards' + query({ ids, lat, lng })).then(r => r.jobs)
// merchant: what the page of a merchant who only hires says of it (§4.3); null for a store that sells
export interface HireMerchant { days: number; hires: number; industry: string; jobs: number }
export const storeJobs = (slug: string) => get<{ jobs: JobCard[]; merchant: HireMerchant | null }>(`/stores/${encodeURIComponent(slug)}/jobs`)

// the industries and kinds of job on offer, read once a page needs them
export const hireTree = ref<HireTree | null>(null)
let treeAsked: Promise<HireTree> | null = null
export function loadHireTree(fresh = false): Promise<HireTree> {
  if (!treeAsked || fresh) {
    treeAsked = get<HireTree>('/jobs/industries').then(tr => { hireTree.value = tr; return tr })
    treeAsked.catch(() => { treeAsked = null })
  }
  return treeAsked
}
export const reportJob = (id: number, reason: string, note: string) => post(`/jobs/${id}/report`, { reason, note })

// ---- the applicant ----
// the kinds of job on offer, in the platform's order, as the card's page last
// read them (the tiles of "想做的岗位"); the seeded ones until then
export const jobCats = ref<string[]>([...HIRE_CATS])
export async function mySeekerCard() {
  const r = await get<{ card: SeekerCard | null; cats?: string[]; tree?: HireTree }>('/customer/seeker-card')
  // an empty list too: no kind of job is on offer now (review 2e50bcc L03)
  if (r.cats) jobCats.value = r.cats
  if (r.tree) hireTree.value = r.tree
  return r
}
// told of new jobs that match all of one's card, in a city of the plaza
export const setJobAlerts = (on: boolean, plaza: number) => put<{ on: boolean }>('/customer/seeker-card/alerts', { on, plaza }).then(r => r.on)
// ♡: the jobs one keeps. favs holds what was tapped on any page, over what
// the lists had when they were read
const favs = reactive(new Map<number, boolean>())
watch(() => customer.phone, () => favs.clear()) // someone else's now
export const isKept = (j: JobCard) => favs.get(j.id) ?? !!j.fav
export async function favJob(j: JobCard, on: boolean) {
  await put(`/customer/jobs/${j.id}/fav`, { on })
  favs.set(j.id, on)
}
export const jobFavs = () => get<{ jobs: JobCard[] }>('/customer/job-favs').then(r => r.jobs)
// create: the first card, from the three quick steps; it never writes over
// one made meanwhile (CARD_EXISTS, review 2e50bcc M11)
export const saveSeekerCard = (c: SeekerCard, create = false) => put<{ card: SeekerCard }>('/customer/seeker-card' + (create ? '?create=1' : ''), c)
// what was put into "投递" for each job, kept while the customer goes to the
// card page and back (review 2e50bcc L02): gone once sent or closed
export interface ApplyDraft { age: boolean; permit: boolean; phone: boolean; note: string; key: string }
export const applyDrafts = new Map<number, ApplyDraft>()
export const askJob = (id: number, q: JobAskQ, key = newKey()) => post<{ id: number; thread_id: number }>(`/customer/jobs/${id}/ask`, { q }, { 'Idempotency-Key': key })
export const applyJob = (id: number, a: ApplyIn, key = newKey()) => post<{ id: number; thread_id: number }>(`/customer/jobs/${id}/apply`, a, { 'Idempotency-Key': key })
export const myApplications = () => get<{ applications: MyApplication[] }>('/customer/job-applications')
const mine = (id: number) => `/customer/job-applications/${id}`
export const myApplication = (id: number) => get<MyApplicationView>(mine(id))
export const withdraw = (id: number) => post(mine(id) + '/withdraw')
export const replyInterview = (id: number, reply: 'ok' | 'change' | 'meet', note = '') => post(mine(id) + '/interview-reply', { reply, note })
export const sharePhone = (id: number) => post(mine(id) + '/share-phone')
export const dealUnread = () => get<{ unread: number }>('/customer/deals/unread')

// The conversation of an application, from either side: the customer's
// paths, or the store's (hiring.ts gives the store's base).
export interface DealSide { base: string }
export const customerDeal = (id: number): DealSide => ({ base: mine(id) })
export const sendDeal = (s: DealSide, body: string, clientId: string, lang = '', reply = 0) =>
  post<{ id: number; tips: string[] }>(s.base + '/messages', { body, client_id: clientId, lang, reply: reply || undefined })
// taking back one's words or photo within 15 minutes, and one's reaction ("" takes it back)
export const recallDeal = (s: DealSide, id: number) => post(`${s.base}/messages/${id}/recall`)
export const reactDeal = (s: DealSide, id: number, emoji: string) => put(`${s.base}/messages/${id}/reaction`, { emoji })
// read up to message to, the last one on screen (docs/READ_RECEIPT_DESIGN.md §4)
export const readDeal = (s: DealSide, to?: number) => post(s.base + '/read', to ? { to } : {})
// when the other side read a message, at a store who of them read (§5.2)
export const dealReceipt = (s: DealSide, id: number) => get<{ mine: boolean; sent_at: string; read: boolean; at?: string; by?: string }>(s.base + `/messages/${id}/receipt`)
// the reactions to my messages ids were seen (docs/READ_RECEIPT_DESIGN.md §9)
export const dealReactsSeen = (s: DealSide, ids: number[]) => post(s.base + '/reacts-seen', { ids })
export const blockDeal = (s: DealSide, on: boolean) => post(s.base + '/block', { on })
export const reportDeal = (s: DealSide, messageId: number, reason: string, note: string) => post(s.base + '/report', { message_id: messageId, reason, note })

export const emptyCard = (): SeekerCard => ({
  name: '', wants: [], kinds: [], days: [], parts: [], start_on: '', area: '', langs: [], experience: [], intro: '', age_ok: false,
})

// ---- words ----
// treeName: what the platform calls an industry or a kind of job in Chinese
// or English, else the pages' text, else its other name, else the code
export function treeName(key: string, names: Record<string, string> | undefined, code: string): string {
  const own = isZh() ? names?.zh : shown.value === 'en' ? names?.en : ''
  if (own) return own
  if (has(key)) return t(key)
  return names?.en || names?.zh || code
}
export const catName = (c: string) => treeName('jb.cat.' + c, hireTree.value?.cats.find(x => x.code === c)?.names, c)
export const indName = (i: string) => treeName('jb.ind.' + i, hireTree.value?.industries.find(x => x.code === i)?.names, i)
// the industry of a kind of job ('' while the tree is not read)
export const catIndustry = (c: string) => hireTree.value?.cats.find(x => x.code === c)?.industry ?? (HIRE_CATS.includes(c as any) ? 'food' : '')
export const perkName = (p: string) => t('jb.perk.' + p)
export const kindName = (k: string) => t('jb.kind.' + k)
export { brandName, statusName }

// The card's lines in words (docs/SEEKER_CARD_DESIGN.md §7): "周一至周六",
// "中班、晚班", "马上能上岗" or "12月7日起", "厨师 6 年（茶餐厅）".
export function weekText(days: number[]): string {
  const p = presetOf(days)
  if (p) return t('jb.sc.p.' + p)
  const name = (d: number) => t('jb.sc.dn.' + d)
  return dayRuns(days).map(r => r.length === 2 ? t('jb.sc.range', { a: name(r[0]), b: name(r[1]) }) : name(r[0])).join(t('jb.sc.sep'))
}
// dayDot: a day in a small circle: the short name when it is short (一, Mon,
// Пн), else the narrowest the language has (Arabic and Burmese names are long)
export function dayDot(d: number): string {
  const s = t('jb.day.' + d)
  return [...s].length <= 3 ? s : new Date(2024, 0, d).toLocaleDateString(intlTag(), { weekday: 'narrow' })
}
export const partsText = (parts: string[]) => SEEKER_PARTS.filter(p => parts.includes(p)).map(p => t('jb.part.' + p)).join(t('jb.sc.sep'))
export const dayShort = (ymd: string) => new Date(ymd + 'T12:00:00').toLocaleDateString(intlTag(), { month: 'short', day: 'numeric' })
export const startText = (startOn: string) => !startOn ? '' : startsNow(startOn) ? t('jb.sc.now') : t('jb.sc.from_day', { day: dayShort(startOn) })
export const whenText = (c: SeekerCard) => [weekText(c.days), partsText(c.parts)].filter(Boolean).join(' · ')
export const expText = (e: SeekerExp) => `${catName(e.cat)} ${t('jb.span.' + e.span)}` + (e.note ? `（${e.note}）` : '')
export const langText = (l: JobLang) => langName(l.code) + (l.level === 'fluent' ? `（${t('jb.level.fluent')}）` : '')

// ---- pictures ----
// the industries' and the kinds of job's pictures (24×24 strokes); a kind
// without its own takes its industry's, else a briefcase
export const PLAIN_ICON = 'M4 8h16v11H4zM9 8V6a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v2M4 13h16'
export const IND_ICONS: Record<string, string> = {
  food: 'M7 3v8a2 2 0 0 0 2 2v8M5 3v5M9 3v5M16 3c-1.7 1.5-2.5 3.5-2.5 6s1 3 2.5 3v9', retail: 'M3 4h2l2.4 11h10.2L20 7H6.2M9 20a1 1 0 1 0 0-.01M17 20a1 1 0 1 0 0-.01',
  domestic: 'M4 11l8-7 8 7v9H4zM10 20v-5h4v5', care: 'M12 20s-7-4.4-7-10a4 4 0 0 1 7-2.6A4 4 0 0 1 19 10c0 5.6-7 10-7 10z',
  education: 'M2 9l10-5 10 5-10 5zM6 11v5c3 2 9 2 12 0v-5', beauty: 'M6 4l12 12M18 4L6 16M6 20a2 2 0 1 0 0-4 2 2 0 0 0 0 4zM18 20a2 2 0 1 0 0-4 2 2 0 0 0 0 4z',
  repair: 'M14.5 6.5a4 4 0 0 0 5 5L12 19a2.1 2.1 0 0 1-3-3l7.5-7.5a4 4 0 0 0-2-2zM5 5l3 3', transport: 'M3 7h11v9H3zM14 10h4l3 3v3h-7M7 19a2 2 0 1 0 0-4 2 2 0 0 0 0 4zM17 19a2 2 0 1 0 0-4 2 2 0 0 0 0 4z',
  factory: 'M3 21V10l6 3V10l6 3V6h6v15zM7 17h2M13 17h2', office: 'M4 5h16v11H4zM9 20h6M12 16v4',
  sales: 'M4 10v4h3l6 4V6L7 10zM17 9a4 4 0 0 1 0 6', hotel: 'M3 18V7M3 14h18v4M21 14v-3a3 3 0 0 0-3-3h-7v6M7 11a1.5 1.5 0 1 0 0-.01',
  tech: 'M8 9l-4 3 4 3M16 9l4 3-4 3M13.5 6l-3 12', gig: 'M13 3L5 14h6l-1 7 8-11h-6z',
}
export const CAT_ICONS: Record<string, string> = {
  waiter: 'M4 17h16M6 17a6 6 0 0 1 12 0M12 9V7M10 7h4M3 20h18', cashier: 'M6 3h12v18l-3-2-3 2-3-2-3 2zM9 8h6M9 12h6M9 16h3',
  cook: 'M7 14a4 4 0 1 1 1.5-7.7 4 4 0 0 1 7 0A4 4 0 1 1 17 14v6H7zM7 17h10', kitchen_help: 'M3 21l9-9M12 12l7.5-7.5a1.5 1.5 0 0 1 2 2C19 10 16 13 13 13z',
  dishwasher: 'M12 3s6 6.5 6 11a6 6 0 0 1-12 0c0-4.5 6-11 6-11zM9.5 14.5a2.5 2.5 0 0 0 2.5 2.5', packer: 'M5 8h14l-1 12H6zM9 8V6a3 3 0 0 1 6 0v2',
  rider: 'M5.5 19a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5zM18.5 19a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5zM8 16.5h7l2.5-7H14M12 9.5l-1-3H8.5M17.5 9.5H20',
  drinks: 'M7 8h10l-1.5 12h-7zM6 8h12M12 8l2.5-5H17', manager: 'M12 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM4 21a8 8 0 0 1 16 0M12 13.5l-1.2 3 1.2 2 1.2-2z',
  other: 'M6 12h.01M12 12h.01M18 12h.01', gig_other: 'M6 12h.01M12 12h.01M18 12h.01',
  checkout: 'M6 3h12v18l-3-2-3 2-3-2-3 2zM9 8h6M9 12h6M9 16h3', store_manager: 'M12 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM4 21a8 8 0 0 1 16 0M12 13.5l-1.2 3 1.2 2 1.2-2z',
  childcare: 'M12 8a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM7 22v-6l-2-4 7-2 7 2-2 4v6', elder_care: 'M11 8a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM8 22l1.5-7L7 12l4-2 3 3h3M17 13v9',
  tutor: 'M4 19V5a2 2 0 0 1 2-2h12v16H6a2 2 0 0 0-2 2zM8 7h6', private_driver: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM12 14a2 2 0 1 0 0-4 2 2 0 0 0 0 4zM3.5 10h6.5M14 10h6.5M12 14v7',
  photographer: 'M4 8h3l2-3h6l2 3h3v11H4zM12 17a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7z', pet_care: 'M8 9a2 2 0 1 0 0-.01M16 9a2 2 0 1 0 0-.01M5 14a2 2 0 1 0 0-.01M19 14a2 2 0 1 0 0-.01M12 20c-3 0-4.5-1.5-4.5-3S10 12 12 12s4.5 3.5 4.5 5-1.5 3-4.5 3z',
}
export function catIcon(c: string): string {
  if (CAT_ICONS[c]) return CAT_ICONS[c]
  const ind = catIndustry(c)
  return (ind && IND_ICONS[indIconOf(ind)]) || PLAIN_ICON
}
// an industry's picture: the one the platform named, else its own
export const indIconOf = (i: string) => hireTree.value?.industries.find(x => x.code === i)?.icon || i
export const indIcon = (i: string) => IND_ICONS[indIconOf(i)] ?? PLAIN_ICON

// payText: "₱700–850/天"
export function payText(j: { pay_min: number; pay_max: number; pay_unit: string; currency: string }): string {
  return payRange(j.pay_min, j.pay_max, j.currency) + t('jb.per.' + j.pay_unit)
}
// payRange: "₱3,600–4,400"
export const payRange = (min: number, max: number, currency: string) =>
  money(min, currency) + (max > min ? '–' + money(max, currency).replace(/^[^\d]+/, '') : '')

// gigText: a one-off job's days, "12月6日 9:00–13:00" or "12月10日–14日 · 5 天"
export function gigText(dates: GigDate[] | undefined): string {
  if (!dates?.length) return ''
  if (dates.length === 1) return `${dayShort(dates[0].date)} ${dates[0].start}–${dates[0].end}`
  return t('jb.gig_days', { from: dayShort(dates[0].date), to: dayShort(dates[dates.length - 1].date), n: dates.length })
}

// spanOf: from one day to another, "1月9日–17日": the month once
function spanOf(a: string, b: string): string {
  const from = dayShort(a)
  if (a === b) return from
  const fmt = new Intl.DateTimeFormat(intlTag(), { month: 'short', day: 'numeric' }) as Intl.DateTimeFormat & { formatRange?(a: Date, b: Date): string } // newer than our TypeScript lib
  // Intl's own range is "1/9 – 1/17" in Chinese
  return /^\d+月/.test(from) ? `${from}–${a.slice(0, 7) === b.slice(0, 7) ? dayShort(b).replace(/^\d+月/, '') : dayShort(b)}`
    : (fmt.formatRange?.(new Date(a + 'T12:00:00'), new Date(b + 'T12:00:00')) ?? `${from}–${dayShort(b)}`)
}
// gigShort: the days of a one-off job in a few words, "1月9日–17日 · 4 天"
function gigShort(dates: GigDate[] | undefined): string {
  if (!dates || dates.length < 2) return gigText(dates)
  return `${spanOf(dates[0].date, dates[dates.length - 1].date)} · ${t('jb.days', { n: dates.length })}`
}
// gigWhen: in the calendar, "09:00–17:00 · 1月9日–10日、1月16日–17日", "09:00–13:00 · 约 4 小时"
export function gigWhen(j: JobCard): string {
  const dates = j.gig_dates ?? []
  const times = [...new Set(dates.map(d => `${d.start}–${d.end}`))]
  const days = dates.length === 1 ? t('jb.gig_hours', { n: j.gig_hours || gigHours(dates[0]) })
    : dateRuns(dates.map(d => d.date)).map(([a, b]) => spanOf(a, b)).join(t('jb.sc.sep'))
  return [times.slice(0, 2).join(' / '), days].filter(Boolean).join(' · ')
}
// gigSum: what a one-off job of several days comes to, "4 天一共 ₱3,600–4,400";
// not paid by the day, only how long it is: "做 3 天"
export function gigSum(j: JobCard): string {
  const n = j.kind === 'gig' ? j.gig_dates?.length ?? 0 : 0, sum = gigTotal(j)
  return sum ? t('jb.sum', { n, pay: payRange(sum.min, sum.max, j.currency) }) : n > 1 ? t('jb.do_days', { n }) : ''
}

// jobChips: the marks of a job's card in words (jobFit.ts chipsOf)
export function jobChips(j: JobCard): { text: string; tone: ChipTone }[] {
  const say = (c: Chip): string => {
    switch (c.k) {
      case 'cat': return catName(c.v!)
      case 'kind': return c.v === 'gig' ? t('jb.gig_short') : kindName(c.v!)
      case 'part': return t('jb.part.' + c.v)
      // how many days stands beside the pay
      case 'dates': return j.gig_dates!.length > 1 ? spanOf(j.gig_dates![0].date, j.gig_dates![j.gig_dates!.length - 1].date) : gigText(j.gig_dates)
      case 'langs': return j.langs.slice(0, 2).map(l => langName(l.code)).join('/')
      case 'time': return t('jb.fit.time')
      case 'perk': return perkName(c.v!)
      case 'live_in': return t('jb.p.live_in')
      case 'exp': return t('jb.exp.' + c.v)
    }
  }
  return chipsOf(j).map(c => ({ text: say(c), tone: c.tone }))
}

// cameText: how lately who hires had their messages open; '' when not known
export function cameText(s: JobStore): string {
  const d = s.came_days
  return d === undefined ? '' : d === 0 ? t('jb.came.today') : d === 1 ? t('jb.came.yesterday') : d > 30 ? t('jb.came.long') : t('jb.came.days', { n: d })
}
// answering within half a working day is "回复快" on a card
export const answersFast = (s: JobStore) => !!s.answer_h && s.answer_h <= 4
// answerText: "一般 2 小时内回", "一般 2 天内回"
export const answerText = (s: JobStore) => !s.answer_h ? '' : s.answer_h <= 24 ? t('jb.ans.h', { n: s.answer_h }) : t('jb.ans.d', { n: Math.ceil(s.answer_h / 24) })

// tagsOf: the line of tags of a job card; meals and housing stand out.
// short: beside the pay on the card of a list, where a job that asks for no
// experience does not say so (docs/JOBS_PAGE_DESIGN.md §3)
export function tagsOf(j: JobCard, short = false): { text: string; hot?: boolean; gig?: boolean }[] {
  if (j.kind === 'gig') {
    const out: { text: string; hot?: boolean; gig?: boolean }[] = [{ text: short ? t('jb.gig_short') : kindName(j.kind), gig: true }]
    const days = short ? gigShort(j.gig_dates) : gigText(j.gig_dates)
    if (days) out.push({ text: days, gig: true })
    if (j.gig_hours && !short) out.push({ text: t('jb.gig_hours', { n: j.gig_hours }) })
    for (const p of j.perks) if (p === 'meals' || p === 'housing') out.push({ text: perkName(p), hot: true })
    return out
  }
  const out: { text: string; hot?: boolean; gig?: boolean }[] = [{ text: kindName(j.kind) }]
  if (j.live_in) out.push({ text: t('jb.p.live_in'), hot: true })
  for (const p of j.perks) if (p === 'meals' || p === 'housing') out.push({ text: perkName(p), hot: true })
  if (j.langs.length) out.push({ text: j.langs.slice(0, 2).map(l => langName(l.code)).join(short ? '/' : ' / ') })
  if (!short || j.experience !== 'any') out.push({ text: t('jb.exp.' + j.experience) })
  return out
}

// storeTrust: "认证门店：在平台真实营业 2 年，完成 1.2 万单", "新店 · 开业 12 天",
// or of a merchant who only hires "只招人 · 开店 2 个月 · 招过 4 次人" (§8)
export function storeTrust(s: JobStore): string {
  if (s.person) return personLine(s.days, s.hires ?? 0)
  if (s.hire_only) return hireOnlyLine(s.days, s.hires ?? 0)
  if (s.new) return t('jb.new_store', { n: s.days })
  return t('jb.cert_long', { time: spanText(s.days), orders: countText(s.orders) })
}
export const spanText = (days: number) => days >= 365 ? t('jb.years', { n: Math.floor(days / 365) }) : days >= 30 ? t('jb.months', { n: Math.floor(days / 30) }) : t('jb.days', { n: days })
export const hireOnlyLine = (days: number, hires: number) =>
  [t('jb.ho.only'), days < 1 ? t('jb.ho.today') : t('jb.ho.since', { time: spanText(days) }), hires ? t('jb.ho.hires', { n: hires }) : t('jb.ho.no_hires')].join(' · ')
// personLine: "手机号已验证 · 在平台 1 年 · 招过 1 次人" (§8)
export const personLine = (days: number, hires: number) =>
  [t('jb.ho.phone_ok'), days < 1 ? t('jb.p.today') : t('jb.p.since', { time: spanText(days) }), hires ? t('jb.ho.hires', { n: hires }) : t('jb.ho.no_hires')].join(' · ')
// promiseText: the platform's promise, by who posted the job (§8)
export const promiseText = (s: JobStore) => s.person ? t('jb.p.promise') : s.hire_only ? t('jb.ho.promise') : t('jb.promise_text')
// the person's place: "San Lorenzo, Makati 一带"
export const personArea = (s: JobStore) => {
  // the city only when the area does not already name it ("Makati · San Lorenzo", Makati)
  const area = s.district && s.city && s.district.toLowerCase().includes(s.city.toLowerCase()) ? s.district : [s.district, s.city].filter(Boolean).join(', ')
  return t('jb.p.area', { area })
}
// workPlace: where a store's job is, with the city when the address does not name it
export function workPlace(s: JobStore): string {
  const a = s.address || s.district || ''
  if (!a) return s.city ?? ''
  return s.city && !a.toLowerCase().includes(s.city.toLowerCase()) ? `${a}, ${s.city}` : a
}
export const countText = (n: number) => new Intl.NumberFormat(intlTag(), { notation: n >= 10000 ? 'compact' : 'standard', maximumFractionDigits: 1 }).format(n)
export const distText = (m?: number) => m === undefined ? '' : metresText(m)

const daysAgo = (iso: string, now: Date) => Math.round((new Date(now.toDateString()).getTime() - new Date(new Date(iso).toDateString()).getTime()) / 86400000)
// dayAgo: "今天", "昨天", "3 天前"
export function dayAgo(iso: string, now = new Date()): string {
  const days = daysAgo(iso, now)
  if (days <= 0) return t('jb.today')
  if (days === 1) return t('jb.yesterday')
  return t('jb.days_ago', { n: days })
}
// postedAgo: "今天发布", "3 天前发布"
export function postedAgo(iso: string, now = new Date()): string {
  const days = daysAgo(iso, now)
  return days <= 0 ? t('jb.posted_today') : days === 1 ? t('jb.posted_yesterday') : t('jb.posted_days', { n: days })
}
export const timeText = (iso: string) => new Date(iso).toLocaleString(intlTag(), { month: 'short', day: 'numeric', weekday: 'short', hour: '2-digit', minute: '2-digit' })

// riskText says what a warning in a conversation is about
export const riskText = (tag: string) => t('dl.risk.' + tag)

// jobError says plainly what stopped it (never "system error")
export function jobError(e: unknown): string {
  if (!(e instanceof ApiError)) return (e as Error)?.message ?? String(e)
  const d = (e.details ?? {}) as Record<string, any>
  switch (e.code) {
    case 'CONTACT_FOUND': return t('jb.e.contact', { found: String(d.found ?? '') })
    case 'WORDS_BLOCKED': return t('jb.e.words')
    case 'LINK_BLOCKED': return t('dl.e.link')
    case 'TOO_SOON': return t('dl.e.soon')
    case 'DAILY_LIMIT': return t(d.what === 'reports' ? 'jb.e.reports' : 'jb.e.applies', { n: d.limit ?? 0 })
    case 'NEED_CARD': return t('jb.e.need_card')
    case 'NEED_WANTS': return t('jb.sc.need_wants')
    case 'CARD_EXISTS': return t('jb.qs.had')
    case 'AGE_NEEDED': return t('jb.e.age', { n: d.age ?? 18 })
    case 'PERMIT_OK_NEEDED': return t('jb.e.permit')
    case 'APPLIED': return t('jb.e.applied')
    case 'ASKED': return t('jb.e.asked')
    case 'ASK_WAIT': return t('jb.e.ask_wait')
    case 'ONLY_ASKED': return t('jb.e.only_asked')
    case 'JOB_CLOSED': case 'JOB_EXPIRED': return t('jb.e.closed')
    case 'JOB_NOT_FOUND': case 'APPLICATION_NOT_FOUND': case 'NOT_FOUND': return t('jb.e.gone')
    case 'JOBS_OFF': return t('jb.e.off')
    case 'DEAL_CLOSED': case 'APPLICATION_ENDED': return t('dl.e.closed')
    case 'DEAL_BLOCKED': return t('dl.e.blocked')
    case 'DEAL_YOU_BLOCKED': return t('dl.e.you_blocked')
    case 'NO_INTERVIEW': return t('jb.e.no_interview')
    case 'PHONE_GIVEN': return t('jb.e.phone_given')
    case 'PHONE_NOT_VERIFIED': return t('fd.e_login')
    case 'GIG_DATES': return t('jb.e.gig_dates')
    case 'CATEGORY_NOT_MERCHANT': return t('jb.e.cat_person')
    case 'OWN_JOB': return t('jb.e.own_job')
    case 'JOB_FAVS_FULL': return t('jb.e.favs_full', { n: d.limit ?? 0 })
  }
  return e.message
}

extend({
  // the mall's channels (§5)
  'jb.title': ['求职招聘', 'Jobs'], 'jb.ch_food': ['外卖', 'Food'],
  'jb.home_n': ['附近 {stores} 家店在招', '{stores} stores hiring near you'],
  'jb.home_none': ['附近暂时没有职位', 'No jobs near you yet'],
  'jb.home_top': ['最高 {pay}', 'Up to {pay}'],
  // the channel (§7.3)
  'jb.near': ['附近', 'Near'],
  'jb.search_ph': ['搜职位、店名', 'Search jobs or stores'],
  'jb.sort.near': ['附近', 'Nearest'], 'jb.sort.new': ['最新', 'Newest'], 'jb.sort.pay': ['工资高', 'Best paid'],
  'jb.f.kind': ['类型', 'Type'], 'jb.f.min_pay': ['工资不低于', 'Pay at least'],
  'jb.f.pay_hint': ['按每月 26 天、每天 8 小时换算比较', 'Compared at 8 hours a day, 26 days a month'],
  'jb.f.perks': ['福利', 'Perks'], 'jb.f.lang': ['我会的语言', 'A language I speak'], 'jb.f.km': ['距离', 'Distance'],
  'jb.f.show': ['看职位', 'Show jobs'],
  'jb.f.ind': ['行业', 'Industry'], 'jb.f.cat': ['岗位', 'Role'], 'jb.f.more': ['更多条件', 'More filters'],
  'jb.inds_more': ['更多', 'More'],
  'jb.card_go': ['去填写', 'Fill in'],
  'jb.none': ['附近暂时没有职位', 'No jobs here yet'], 'jb.none_filtered': ['没有符合条件的职位', 'No jobs match'],
  'jb.end_near': ['附近 {km} km 就这些了', 'That is all within {km} km'],
  'jb.off': ['你所在的国家暂时没有开放求职招聘', 'Jobs are not open in your country yet'],
  'jb.no_loc': ['先选一个位置，才能看到附近的职位', 'Choose a place to see jobs near it'],
  'jb.cert': ['认证门店', 'Verified store'], 'jb.applied': ['已投递', 'Applied'], 'jb.full': ['已招满', 'Filled'], 'jb.closed': ['已关闭', 'Closed'],
  'jb.gig_short': ['临时', 'One-off'], 'jb.new_short': ['新店', 'New store'],
  'jb.posted_today': ['今天发布', 'Posted today'], 'jb.posted_yesterday': ['昨天发布', 'Posted yesterday'], 'jb.posted_days': ['{n} 天前发布', 'Posted {n} days ago'],
  'jb.today': ['今天', 'Today'], 'jb.yesterday': ['昨天', 'Yesterday'], 'jb.days_ago': ['{n} 天前', '{n} days ago'],
  'jb.new_store': ['新店 · 开业 {n} 天', 'New store · open {n} days'],
  'jb.cert_long': ['认证门店：在平台真实营业 {time}，完成 {orders} 单', 'Verified store: on the platform {time}, {orders} orders done'],
  'jb.per.hour': ['/时', '/hr'], 'jb.per.day': ['/天', '/day'], 'jb.per.month': ['/月', '/mo'],
  'jb.unit.hour': ['每时', 'Hourly'], 'jb.unit.day': ['每天', 'Daily'], 'jb.unit.month': ['每月', 'Monthly'],
  'jb.kind.full': ['全职', 'Full time'], 'jb.kind.part': ['兼职', 'Part time'], 'jb.kind.hourly': ['小时工', 'By the hour'],
  'jb.exp.any': ['不限经验', 'No experience needed'], 'jb.exp.1y': ['1 年以上', '1 year+'], 'jb.exp.3y': ['3 年以上', '3 years+'],
  'jb.cat.waiter': ['服务员', 'Waiter'], 'jb.cat.cashier': ['收银', 'Cashier'], 'jb.cat.cook': ['厨师', 'Cook'],
  'jb.cat.kitchen_help': ['帮厨', 'Kitchen help'], 'jb.cat.dishwasher': ['洗碗 / 清洁', 'Dishwasher / cleaner'], 'jb.cat.packer': ['打包', 'Packer'],
  'jb.cat.rider': ['骑手', 'Rider'], 'jb.cat.drinks': ['饮品 / 奶茶', 'Drinks / tea'], 'jb.cat.manager': ['店长 / 经理', 'Manager'], 'jb.cat.other': ['其他', 'Other'],
  'jb.perk.meals': ['包吃', 'Meals'], 'jb.perk.housing': ['包住', 'Housing'], 'jb.perk.transport': ['交通补贴', 'Transport'],
  'jb.perk.tips': ['小费', 'Tips'], 'jb.perk.commission': ['提成', 'Commission'], 'jb.perk.paid_leave': ['带薪假', 'Paid leave'],
  'jb.perk.insurance': ['按当地法律缴社保', 'Social insurance by law'],
  'jb.perk.sss': ['SSS', 'SSS'], 'jb.perk.philhealth': ['PhilHealth', 'PhilHealth'], 'jb.perk.pagibig': ['Pag-IBIG', 'Pag-IBIG'],
  'jb.perk.cpf': ['CPF', 'CPF'], 'jb.perk.epf': ['EPF', 'EPF'], 'jb.perk.socso': ['SOCSO', 'SOCSO'], 'jb.perk.super': ['养老金 Super', 'Super'], 'jb.perk.mpf': ['强积金 MPF', 'MPF'],
  'jb.level.speak': ['会说', 'Speaks'], 'jb.level.fluent': ['流利', 'Fluent'],
  // a job (§7.3)
  'jb.detail': ['职位详情', 'Job'], 'jb.headcount': ['招 {n} 人', 'Hiring {n}'],
  'jb.place': ['工作地点', 'Where'], 'jb.away': ['离你 {d}', '{d} from you'], 'jb.map': ['在地图上看', 'Open the map'],
  'jb.hours': ['工作时间', 'Hours'], 'jb.hours_week': ['每周约 {n} 小时', 'About {n} hours a week'],
  'jb.about_hours': ['约 {n} 小时', 'About {n} hours'],
  'jb.also': ['这家还在招', 'Also hiring here'], 'jb.also_all': ['看全部 {n} 个', 'See all {n}'],
  'jb.pay': ['工资', 'Pay'], 'jb.langs': ['语言', 'Languages'],
  'jb.permit': ['工作身份', 'Right to work'],
  'jb.permit.have': ['需要已有当地合法工作身份', 'You need the right to work here already'],
  'jb.permit.help': ['可以协助办理工作许可，费用店家承担', 'The store helps get a work permit and pays for it'],
  'jb.body': ['做什么', 'About the job'], 'jb.photos': ['照片', 'Pictures'],
  'jb.promise': ['平台承诺', 'Our promise'],
  'jb.promise_text': ['工作地点就是这家店 · 店家不能向你收任何费用 · 面试在店里 · 不要交出护照和证件原件 · 遇到收费、换地点、要验证码，马上举报',
    'You work at this store · The store may not ask you for any money · Interviews are at the store · Never hand over your passport or original papers · If anyone asks for a fee, another place or a code, report it'],
  'jb.report': ['举报', 'Report'], 'jb.share': ['分享', 'Share'], 'jb.apply': ['投递', 'Apply'],
  'jb.applied_go': ['已投递 · 查看进度', 'Applied · See progress'], 'jb.copied': ['链接已复制', 'Link copied'],
  'jb.expires': ['有效期到 {day}', 'Open until {day}'], 'jb.store_page': ['进店看看', 'Visit the store'],
  'jb.store_jobs': ['本店在招', 'We are hiring'], 'jb.store_jobs_n': ['{n} 个职位', '{n} jobs'],
  // applying (§7.4)
  'jb.apply_title': ['投递 {title}', 'Apply: {title}'], 'jb.your_card': ['你的求职名片', 'Your job card'], 'jb.edit_card': ['修改', 'Edit'],
  'jb.age_ok': ['我已年满 {n} 岁，同意求职招聘规范', 'I am {n} or older and take the rules of the channel'],
  'jb.permit_ok': ['我符合这个岗位的工作身份要求', 'I have the right to work this job asks for'],
  'jb.share_phone': ['同时把手机号给这家店', 'Give this store my phone number too'],
  'jb.share_phone_hint': ['默认不给，店家只能在应聘会话里找你', 'Off by default: the store can only write to you here'],
  'jb.note': ['留言（选填）', 'A note (optional)'], 'jb.note_ph': ['想说的话，最多 200 字，不能写联系方式', 'Up to 200 characters; no contacts'],
  'jb.apply_go': ['确认投递', 'Send'], 'jb.apply_done': ['已投递，店家看了会通知你', 'Sent. You will hear when the store reads it'],
  'jb.snapshot': ['店家拿到的是名片现在的样子，之后改名片不影响这次投递', 'The store gets your card as it is now; changing it later does not change this application'],
  // the job card (§7.4)
  'jb.card_none': ['还没有名片', 'No card yet'],
  'jb.c.name': ['称呼', 'Name'], 'jb.c.name_ph': ['例如“小林”，不用真名', 'For example "Lin"; not your full name'],
  'jb.c.kinds': ['全职 / 兼职', 'Full or part time'], 'jb.c.start_on': ['哪天起能上岗', 'From'],
  'jb.c.area': ['想在哪一带', 'Where'], 'jb.c.area_ph': ['例如 Makati、马尼拉中国城', 'For example Makati, Binondo'],
  'jb.c.langs': ['会的语言', 'Languages'],
  'jb.c.intro': ['一句话介绍', 'About you'], 'jb.c.intro_ph': ['最多 200 字，不能写联系方式', 'Up to 200 characters; no contacts'],
  'jb.c.remove': ['删掉', 'Remove'],
  'jb.day.1': ['一', 'Mon'], 'jb.day.2': ['二', 'Tue'], 'jb.day.3': ['三', 'Wed'], 'jb.day.4': ['四', 'Thu'], 'jb.day.5': ['五', 'Fri'], 'jb.day.6': ['六', 'Sat'], 'jb.day.7': ['日', 'Sun'],
  'jb.part.morning': ['早班', 'Morning'], 'jb.part.noon': ['中班', 'Midday'], 'jb.part.evening': ['晚班', 'Evening'],
  'jb.span.m3': ['3 个月', '3 months'], 'jb.span.m6': ['半年', '6 months'], 'jb.span.y1': ['1 年', '1 year'],
  'jb.span.y2': ['2 年', '2 years'], 'jb.span.y3': ['3 年', '3 years'], 'jb.span.y5': ['5 年以上', '5 years+'],
  'jb.weekly': ['周{days}', '{days}'],
  // the card as a card (docs/SEEKER_CARD_DESIGN.md §4–§8)
  'jb.sc.sec_want': ['求职意向', 'What you want'], 'jb.sc.sec_time': ['上班时间', 'When you can work'],
  'jb.sc.sec_skill': ['语言和经验', 'Languages and jobs done'],
  'jb.sc.wants_title': ['想做的岗位', 'Jobs you want'], 'jb.sc.want': ['想做', 'Jobs'], 'jb.sc.days': ['哪几天', 'Days'], 'jb.sc.from': ['哪天起', 'Start'],
  'jb.sc.langs': ['语言', 'Languages'], 'jb.sc.exp': ['经验', 'Jobs done'],
  'jb.sc.area_hint': ['只显示区名，不给店家看准确位置', 'Only the area shows; stores never see where exactly'],
  'jb.sc.now': ['马上能上岗', 'Can start now'], 'jb.sc.from_day': ['{day}起', 'From {day}'],
  'jb.sc.add_exp': ['加一段（最多 5 段）', 'Add one (up to 5)'],
  'jb.sc.done_n': ['名片完成 {n} / {total}', 'Card {n} of {total} done'],
  'jb.sc.next1': ['再填{a}，店家回得更快', 'Add {a} and stores answer sooner'],
  'jb.sc.next2': ['再填{a}和{b}，店家最先看这两项', 'Add {a} and {b}: stores look at them first'],
  'jb.sc.m.name': ['称呼', 'your name'], 'jb.sc.m.wants': ['想做的岗位', 'the jobs you want'], 'jb.sc.m.kinds': ['全职 / 兼职', 'full or part time'],
  'jb.sc.m.time': ['上班时间', 'when you can work'], 'jb.sc.m.area': ['在哪一带', 'where'], 'jb.sc.m.langs': ['会的语言', 'your languages'],
  'jb.sc.m.intro': ['一句话介绍', 'a line about you'],
  'jb.sc.e.wants': ['选想做的岗位', 'Choose the jobs you want'], 'jb.sc.e.time': ['哪几天、哪个班能上', 'Which days and shifts'],
  'jb.sc.e.langs': ['加上会的语言', 'Add the languages you speak'], 'jb.sc.e.exp': ['做过的岗位，没做过也可以不填', 'Jobs you did; leave it if none'],
  'jb.sc.e.intro': ['一句话说说自己，点选常用句就行', 'A line about you: tap ready phrases'], 'jb.sc.e.area': ['想在哪一带上班', 'Where you want to work'],
  'jb.sc.first': ['店家最先看', 'Stores look first'], 'jb.sc.often': ['店家常看', 'Stores look'],
  'jb.sc.privacy': ['名片只给你投递的店看，店家看不到你投了别的哪些店。不收生日、年龄、性别、照片、证件和签证。',
    'Only the stores you apply to see your card, and no store sees where else you applied. We never ask your birthday, age, sex, photo, papers or visa.'],
  'jb.sc.see_store': ['看看店家收到的样子', 'See what a store gets'], 'jb.sc.saved': ['已保存', 'Saved'],
  'jb.sc.back_apply': ['回去投递', 'Back to applying'],
  'jb.sc.use_here': ['用我的位置：{place}', 'Use where I am: {place}'],
  'jb.sc.use_here_hint': ['商城定位在这一带，点一下就填上', 'The marketplace has you here: tap to fill it in'],
  'jb.sc.chosen': ['已选 {n} / {max}', '{n} of {max}'], 'jb.sc.multi': ['可多选', 'Choose any'],
  'jb.sc.wants_sub': ['最多选 3 个。想换一个，先点掉一个已选的', 'Up to 3. To change one, tap a chosen one off first'],
  'jb.sc.wants_full': ['已经选满 3 个，其他岗位先变灰', '3 chosen: the others wait'],
  'jb.sc.sees': ['店家会看到：{text}', 'Stores see: {text}'],
  'jb.sc.kh.full': ['每周 5–6 天', '5–6 days a week'], 'jb.sc.kh.part': ['每周几天或几个班', 'Some days or shifts a week'],
  'jb.sc.kh.hourly': ['按小时，临时顶班', 'By the hour, filling in'],
  'jb.sc.p.all': ['每天', 'Every day'], 'jb.sc.p.work': ['工作日', 'Weekdays'], 'jb.sc.p.end': ['周末', 'Weekends'],
  'jb.sc.shift': ['哪个班', 'Shifts'],
  'jb.sc.ph.morning': ['上午', 'Mornings'], 'jb.sc.ph.noon': ['中午到下午', 'Midday to afternoon'], 'jb.sc.ph.evening': ['晚上', 'Evenings'],
  'jb.sc.start_now': ['马上', 'Now'], 'jb.sc.start_mon': ['下周一（{day}）', 'Next Monday ({day})'], 'jb.sc.start_pick': ['选日期', 'Pick a date'],
  'jb.sc.langs_add': ['再加一种', 'Add one'], 'jb.sc.langs_add_sub': ['常用的排在前面', 'Common ones first'], 'jb.sc.langs_more': ['更多 {n} 种', '{n} more'],
  'jb.sc.exp_add': ['加一段经验', 'Add a job you did'], 'jb.sc.exp_edit': ['改这一段经验', 'Change this job'],
  'jb.sc.exp_n': ['第 {n} 段 · 最多 5 段', 'No. {n} · up to 5'], 'jb.sc.exp_cat': ['做的什么岗位', 'What job'], 'jb.sc.exp_span': ['做了多久', 'How long'],
  'jb.sc.exp_where': ['在哪做的', 'Where'], 'jb.sc.optional': ['选填', 'optional'],
  'jb.sc.exp_where_ph': ['店名或店的类型，例如 茶餐厅、奶茶店', 'A store or its kind, e.g. a tea house'],
  'jb.sc.exp_save': ['保存这一段', 'Save this one'], 'jb.sc.exp_del': ['删掉这一段', 'Remove this one'],
  'jb.sc.intro_tap': ['点一下加进去', 'Tap to add'], 'jb.sc.intro_for': ['按你想做的岗位推荐', 'For the jobs you want'],
  'jb.sc.no_contact': ['不能写电话、微信、WhatsApp，店家会在应聘会话里找你', 'No phone, WeChat or WhatsApp: the store writes to you here'],
  'jb.sc.name_sub': ['店家会这样叫你。不用真名，例如“小林”“Kenji”', 'What stores call you. Not your full name: "Lin", "Kenji"'],
  'jb.sc.use_nick': ['用“我的”里的昵称：{name}', 'Use my nickname: {name}'],
  'jb.sc.pv_title': ['店家收到的名片', 'The card a store gets'],
  'jb.sc.pv_sub': ['投递时店家拿到的是名片当时的样子，之后再改不影响已经投出去的', 'A store gets the card as it is when you apply; changing it later does not change what was sent'],
  'jb.sc.pv_who': ['只有你投递的那家店、有“招聘”权限的店员能看到。手机号默认不给，投递时你自己勾了才给',
    'Only the store you apply to, and only its staff who hire, can see it. Your phone stays yours unless you give it when you apply'],
  'jb.sc.got_it': ['知道了', 'Got it'],
  'jb.sc.f.when': ['上班', 'Works'], 'jb.sc.f.area': ['在', 'Area'], 'jb.sc.f.intro': ['介绍', 'About'],
  'jb.sc.dn.1': ['周一', 'Mon'], 'jb.sc.dn.2': ['周二', 'Tue'], 'jb.sc.dn.3': ['周三', 'Wed'], 'jb.sc.dn.4': ['周四', 'Thu'],
  'jb.sc.dn.5': ['周五', 'Fri'], 'jb.sc.dn.6': ['周六', 'Sat'], 'jb.sc.dn.7': ['周日', 'Sun'],
  'jb.sc.range': ['{a}至{b}', '{a}–{b}'], 'jb.sc.sep': ['、', ', '], 'jb.sc.intro_sep': ['，', ', '],

  'jb.sc.changed': ['{day}改过 · 只给你投递的店看，已经投出去的不受影响', 'Changed {day} · only stores you apply to see it; what was sent stays as it was'],
  'jb.sc.apply_sub': ['店家拿到的是现在这张', 'The store gets it as it is now'],
  'jb.sc.need_wants': ['先在名片里选想做的岗位', 'Choose the jobs you want on your card first'],
  // ready phrases of "about you"
  'jb.ph.fast': ['出餐快', 'Works fast'], 'jb.ph.hard': ['能吃苦', 'Hard-working'], 'jb.ph.night': ['能上夜班', 'Can work nights'],
  'jb.ph.heat': ['会看火候', 'Knows the heat'], 'jb.ph.long': ['能长期做', 'Here to stay'], 'jb.ph.room': ['想找包住的', 'Looking for a room'],
  'jb.ph.meals': ['想找包吃的', 'Looking for meals'], 'jb.ph.smile': ['爱笑、有耐心', 'Friendly and patient'], 'jb.ph.cash': ['算账细心', 'Careful with money'],
  'jb.ph.weekend': ['周末都可以', 'Weekends are fine'], 'jb.ph.clean': ['爱干净', 'Tidy'], 'jb.ph.road': ['熟悉附近的路', 'Knows the streets'],
  'jb.ph.bike': ['有自己的摩托', 'Has a motorbike'], 'jb.ph.drinks': ['会做奶茶咖啡', 'Makes milk tea and coffee'], 'jb.ph.lead': ['带过团队', 'Has led a team'],
  'jb.ph.langs': ['会说几种语言', 'Speaks several languages'], 'jb.ph.learn': ['学得快', 'Learns fast'], 'jb.ph.cook': ['会做家常小炒', 'Cooks home-style stir-fries'],
  // the first time: three steps (§6)
  'jb.qs.step': ['第 {n} 步', 'Step {n}'], 'jb.qs.q1': ['你想做什么工作？', 'What work do you want?'], 'jb.qs.s1': ['最多选 3 个，以后随时能改', 'Up to 3; change it any time'],
  'jb.qs.q2': ['什么时候能上班？', 'When can you work?'], 'jb.qs.s2': ['店家最先看这一项', 'Stores look at this first'],
  'jb.qs.q3': ['店家怎么称呼你？', 'What should stores call you?'], 'jb.qs.langs': ['会说哪些话', 'Languages you speak'], 'jb.qs.langs_sub': ['可以先不选', 'You can skip this'],
  'jb.qs.next': ['下一步', 'Next'], 'jb.qs.prev': ['上一步', 'Back'], 'jb.qs.make': ['做好名片', 'Make my card'],
  'jb.qs.done': ['名片做好了', 'Your card is ready'], 'jb.qs.done_sub': ['这是店家会看到的样子', 'This is what stores see'],
  'jb.qs.had': ['你已经有一张名片了（可能刚在别的页面做好），这里显示的是原来那张，刚才填的没有覆盖它', 'You already have a card (perhaps just made on another page). This is that card: what you just filled in did not replace it'],
  'jb.qs.more_tip': ['再补经验和一句话介绍，店家回得更快。也可以以后在“我的求职”里补', 'Add jobs you did and a line about you, and stores answer sooner. You can do it later in My jobs'],
  'jb.qs.go_apply': ['继续投递“{title}”', 'Go on applying: {title}'], 'jb.qs.more': ['再补两项', 'Add those two'],
  // my applications (§7.4)
  'jb.my_apps': ['我的投递', 'My applications'], 'jb.no_apps': ['还没有投递过。去看看附近的职位吧。', 'No applications yet. Have a look at jobs near you.'],
  'jb.go_jobs': ['看看职位', 'See jobs'],
  'jb.steps': ['已投递,已查看,沟通中,约面试,已录用', 'Sent,Read,Talking,Interview,Hired'],
  'jb.withdraw': ['撤回投递', 'Withdraw'], 'jb.withdraw_confirm': ['撤回后店家那边显示“已撤回”，名片副本删除。确定撤回？', 'The store will see it withdrawn and your card copy is deleted. Withdraw?'],
  'jb.share_phone_now': ['把手机号给店家', 'Give the store my phone'], 'jb.phone_shared': ['手机号已给店家', 'The store has your phone'],
  'jb.share_phone_now_p': ['把手机号给发布人', 'Give the poster my phone'], 'jb.phone_shared_p': ['手机号已给发布人', 'The poster has your phone'],
  'jb.share_phone_p': ['同时把手机号给发布人', 'Give the poster my phone number too'],
  'jb.share_phone_hint_p': ['默认不给，发布人只能在应聘会话里找你', 'Off by default: the poster can only write to you here'],
  'jb.view_job': ['看职位', 'See the job'],
  // the conversation (§6.4, §7.5, §8.4)
  'dl.ph': ['写消息…', 'Write a message…'], 'dl.send': ['发送', 'Send'],
  'dl.closed': ['会话已关闭，不能再发消息', 'This conversation is closed'],
  'dl.closes': ['会话会在 {day} 关闭', 'The conversation closes on {day}'],
  'dl.blocked': ['你已屏蔽对方', 'You blocked them'], 'dl.blocked_me': ['对方已不再接收你的消息', 'They no longer take your messages'],
  'dl.block': ['屏蔽', 'Block'], 'dl.unblock': ['取消屏蔽', 'Unblock'], 'dl.block_confirm': ['屏蔽后对方不能再给你发消息。确定？', 'They will not be able to write to you. Block?'],
  'dl.report': ['举报这条', 'Report this'], 'dl.removed': ['这条消息违反规范，已被平台删除', 'This message broke the rules and was taken down'],
  'dl.read': ['已读', 'Read'], 'dl.store': ['店家', 'Store'], 'dl.you': ['你', 'You'],
  // a chat with an account of the platform (opsChat.ts, docs/OPS_API_DESIGN.md YY50, YY55): a model's first words, someone asked for
  'dl.ev.ops_ai': ['我是河马的 AI 助手，回答不对可以随时说“转人工”。', 'I am Hippo’s AI assistant. If my answer is not right, say “talk to a person” any time.'],
  'dl.ev.ops_human': ['已经转给平台的工作人员，请稍等。', 'Passed on to someone from the platform. They will answer shortly.'],
  'dl.ai': ['AI 回复', 'AI reply'],
  'dl.ev.applied': ['投递了“{title}”', 'Applied to "{title}"'], 'dl.ev.withdrawn': ['已撤回投递', 'The application was withdrawn'],
  'dl.ev.seen': ['店家已查看你的名片', 'The store read your card'], 'dl.ev.closed': ['职位已关闭', 'The job closed'],
  'dl.ev.interview_ok': ['确认参加面试', 'Will come to the interview'], 'dl.ev.interview_change': ['想改面试时间', 'Asked for another time'],
  'dl.iv.title': ['面试邀请', 'Interview'], 'dl.iv.at': ['时间', 'When'], 'dl.iv.where': ['地点', 'Where'], 'dl.iv.who': ['找谁', 'Ask for'],
  'dl.iv.bring': ['带什么', 'Bring'], 'dl.iv.nav': ['导航', 'Directions'], 'dl.iv.ok': ['确认参加', 'I will come'], 'dl.iv.change': ['想改时间', 'Another time'],
  'dl.iv.change_ph': ['方便的时间（选填）', 'When suits you (optional)'],
  'dl.iv.replied_ok': ['已确认参加', 'Confirmed'], 'dl.iv.replied_change': ['已请店家改时间', 'Asked for another time'],
  'dl.iv.note': ['面试只在店里。不要交钱，不要交出护照和证件原件。', 'Interviews are only at the store. Never pay, never hand over your passport or papers.'],
  'dl.phone_ask': ['店家想要你的手机号', 'The store asks for your phone number'], 'dl.phone_ask_store': ['已请对方给手机号', 'You asked for their phone number'],
  'dl.phone_give': ['给手机号', 'Give my number'], 'dl.phone': ['手机号：{phone}', 'Phone: {phone}'], 'dl.phone_given': ['已给店家手机号', 'You gave your phone number'],
  'dl.hired': ['恭喜，你被录用了！店家会当面给你员工账号。', 'You are hired! The store will give you your staff account in person.'],
  'dl.hired_store': ['已录用', 'Hired'],
  'dl.rejected': ['谢谢你的投递。这次的岗位和你不太合适，祝你早日找到满意的工作。', 'Thank you for applying. This job is not a match this time; good luck with your search.'],
  'dl.rejected_store': ['已标记不合适，系统发了一句客气话', 'Marked not a match; a polite note was sent'],
  'dl.tip': ['提醒', 'Watch out'],
  'dl.risk.contact': ['对方在消息里给了站外联系方式。平台建议在这里沟通，留着记录。', 'They gave a contact outside the platform. Keep talking here, where there is a record.'],
  'dl.risk.otp': ['不要把手机收到的验证码告诉任何人，这是盗号。', 'Never tell anyone a code sent to your phone: it is how accounts are stolen.'],
  'dl.risk.money': ['不要先转账或交定金、押金。', 'Do not pay first or send a deposit.'],
  'dl.risk.fee': ['店家不能向求职者收任何费用：培训费、服装费、体检费都不行。遇到请举报。', 'A store may not ask an applicant for any fee: no training, uniform or medical fees. Report it.'],
  'dl.risk.papers': ['不要交出护照或证件原件。', 'Never hand over your passport or original papers.'],
  'dl.risk.place': ['面试和工作都只在这家店。换地方、出国、包机票的要警惕。', 'Interviews and work are at this store only. Watch out for another place, going abroad or free flights.'],
  'dl.tip_sent': ['对方收到了一条平台提醒：{tips}', 'They got a warning from the platform: {tips}'],
  // reports (§8.5)
  'jb.r.title': ['举报', 'Report'], 'jb.r.note_ph': ['补充说明（选填）', 'Anything to add (optional)'], 'jb.r.send': ['提交举报', 'Send'],
  'jb.r.done': ['已收到举报，平台会尽快处理', 'Thank you. We will look at it soon'],
  'jb.r.fee': ['向我收费', 'Asked me for money'], 'jb.r.place': ['工作地点不符', 'Not at this store'], 'jb.r.pay': ['工资和写的不一样', 'Pay is not as written'],
  'jb.r.discrim': ['歧视', 'Discrimination'], 'jb.r.harass': ['骚扰', 'Harassment'], 'jb.r.scam': ['可能是传销或诈骗', 'Looks like a scam'],
  'jb.r.filled': ['已招满还挂着', 'Already filled'], 'jb.r.other': ['其他', 'Other'], 'jb.r.sexual': ['色情低俗', 'Sexual content'], 'jb.r.privacy': ['泄露隐私', 'Privacy'], 'jb.r.video': ['视频内容不当', 'The video is not fit to send'],
  // errors
  'jb.e.contact': ['不能写联系方式（{found}），店家和你在应聘会话里沟通', 'No contacts ({found}): the store talks to you in the application'],
  'jb.e.applies': ['今天最多投递 {n} 次，明天再投', 'You can apply {n} times a day; try again tomorrow'],
  'jb.e.need_card': ['先填好求职名片', 'Fill in your job card first'], 'jb.e.age': ['需要年满 {n} 岁才能投递', 'You need to be {n} or older to apply'],
  'jb.e.permit': ['这个岗位需要已有工作身份，请确认后再投', 'This job needs the right to work; tick it to apply'],
  'jb.e.applied': ['你已经投过这个职位了', 'You applied to this job already'], 'jb.e.closed': ['职位已关闭或招满', 'The job is closed or filled'],
  'jb.e.gone': ['没有找到，可能已删除', 'Not found; it may have been removed'], 'jb.e.off': ['这里暂时没有开放求职招聘', 'Jobs are not open here yet'],
  'jb.e.no_interview': ['还没有面试邀请', 'There is no interview yet'], 'jb.e.phone_given': ['已经给过手机号了', 'You gave your phone already'],
  // "my messages" and "me"
  'mm.kind_jobs': ['求职', 'Jobs'],

  // open to every industry (docs/OPEN_HIRING_DESIGN.md §5)
  'jb.ind.food': ['餐饮', 'Food & drink'], 'jb.ind.retail': ['零售超市', 'Retail'], 'jb.ind.domestic': ['家政保洁', 'Home help'],
  'jb.ind.care': ['育儿照护', 'Child & elder care'], 'jb.ind.education': ['教育培训', 'Education'], 'jb.ind.beauty': ['美容美发', 'Beauty & hair'],
  'jb.ind.repair': ['装修维修', 'Repairs & building'], 'jb.ind.transport': ['司机物流', 'Driving & delivery'], 'jb.ind.factory': ['仓储工厂', 'Warehouse & factory'],
  'jb.ind.office': ['办公室', 'Office'], 'jb.ind.sales': ['销售客服', 'Sales & service'], 'jb.ind.hotel': ['酒店旅游', 'Hotels & travel'],
  'jb.ind.tech': ['技术设计', 'Tech & design'], 'jb.ind.gig': ['临时帮工', 'Odd jobs'],
  'jb.cat.shop_assistant': ['店员 / 导购', 'Shop assistant'], 'jb.cat.checkout': ['收银员', 'Checkout'], 'jb.cat.shelf': ['理货 / 补货', 'Shelf stacker'],
  'jb.cat.stock_keeper': ['仓管', 'Stock keeper'], 'jb.cat.store_manager': ['店长', 'Store manager'],
  'jb.cat.housekeeper': ['钟点工 / 保洁', 'Cleaner'], 'jb.cat.live_in': ['住家保姆', 'Live-in helper'], 'jb.cat.home_cook': ['做饭阿姨', 'Home cook'],
  'jb.cat.pet_care': ['宠物照顾', 'Pet care'],
  'jb.cat.childcare': ['育儿嫂', 'Nanny'], 'jb.cat.confinement': ['月嫂', 'Confinement nanny'], 'jb.cat.elder_care': ['照顾老人', 'Elder care'],
  'jb.cat.caregiver': ['护工 / 陪护', 'Caregiver'],
  'jb.cat.tutor': ['家教', 'Tutor'], 'jb.cat.chinese_teacher': ['中文老师', 'Chinese teacher'], 'jb.cat.preschool': ['幼教 / 托管', 'Preschool teacher'],
  'jb.cat.class_teacher': ['兴趣班老师', 'Class teacher'], 'jb.cat.teaching_aide': ['助教', 'Teaching aide'],
  'jb.cat.hairdresser': ['美发师', 'Hairdresser'], 'jb.cat.nail_tech': ['美甲师', 'Nail technician'], 'jb.cat.beautician': ['美容师', 'Beautician'],
  'jb.cat.massage': ['按摩推拿（正规门店）', 'Massage (licensed shop)'], 'jb.cat.apprentice': ['学徒', 'Apprentice'],
  'jb.cat.renovator': ['装修工', 'Renovator'], 'jb.cat.electrician': ['水电工', 'Electrician & plumber'], 'jb.cat.carpenter': ['木工', 'Carpenter'],
  'jb.cat.painter': ['油漆工', 'Painter'], 'jb.cat.appliance_fix': ['空调 / 电器维修', 'Aircon & appliance repair'], 'jb.cat.handyman': ['杂工', 'Handyman'],
  'jb.cat.private_driver': ['私人司机', 'Private driver'], 'jb.cat.truck_driver': ['货车司机', 'Truck driver'], 'jb.cat.courier': ['快递 / 配送员', 'Courier'],
  'jb.cat.mover': ['搬运工', 'Mover'],
  'jb.cat.warehouse': ['仓库 / 分拣', 'Warehouse & sorting'], 'jb.cat.general_worker': ['普工', 'General worker'], 'jb.cat.packaging': ['包装', 'Packaging'],
  'jb.cat.qc': ['质检', 'Quality check'],
  'jb.cat.clerk': ['文员 / 行政', 'Clerk'], 'jb.cat.accountant': ['会计 / 出纳', 'Accountant'], 'jb.cat.receptionist': ['前台', 'Receptionist'],
  'jb.cat.translator': ['翻译', 'Translator'], 'jb.cat.hr': ['人事', 'HR'],
  'jb.cat.salesperson': ['销售 / 业务', 'Salesperson'], 'jb.cat.service_rep': ['门店客服', 'Customer service'], 'jb.cat.promoter': ['地推', 'Promoter'],
  'jb.cat.front_desk': ['酒店前台', 'Hotel front desk'], 'jb.cat.room_attendant': ['客房服务', 'Room attendant'], 'jb.cat.tour_guide': ['导游', 'Tour guide'],
  'jb.cat.it_support': ['电脑 / 网络', 'IT support'], 'jb.cat.designer': ['设计', 'Designer'], 'jb.cat.photographer': ['摄影摄像', 'Photographer'],
  'jb.cat.ecommerce': ['网店运营', 'Online shop'],
  'jb.cat.moving_help': ['搬家帮手', 'Moving help'], 'jb.cat.event_help': ['活动帮工', 'Event help'], 'jb.cat.loading_help': ['临时搬货', 'Loading help'],
  'jb.cat.gig_other': ['其他临时', 'Other odd job'],
  'jb.all_inds': ['全部行业', 'All industries'], 'jb.all_inds_sub': ['数字是这里在招的职位', 'The numbers are jobs open here'], 'jb.ind_n': ['{n} 个', '{n}'],
  'jb.kind.gig': ['临时（一次性）', 'One-off'], 'jb.per.job': ['/次', '/job'], 'jb.unit.job': ['每次', 'Per job'],
  'jb.gig_days': ['{from}–{to} · {n} 天', '{from}–{to} · {n} days'], 'jb.gig_hours': ['约 {n} 小时', 'About {n} h'],
  'jb.gig_when': ['哪天', 'When'], 'jb.sc.common': ['常用', 'Common'],
  // a merchant who only hires (§4.3, §5.3, §8)
  'jb.ho.badge': ['商家', 'Business'], 'jb.ho.only': ['只招人', 'Hiring only'], 'jb.ho.since': ['加入 {time}', 'Joined {time} ago'], 'jb.ho.today': ['今天加入', 'Joined today'],
  'jb.ho.hires': ['招过 {n} 次人', 'Hired {n} times'], 'jb.ho.no_hires': ['还没招过人', 'No hires yet'],
  'jb.ho.promise': ['工作地点就是这家商家标的地址，面试也在这里 · 商家不能向你收任何费用 · 不要交出护照和证件原件',
    'You work at the address this business marked, and the interview is there too · A business may not ask you for any money · Never hand over your passport or original papers'],
  'jb.ho.note': ['商家是自己免费注册的，平台没看营业执照；看的是手机号、地图上的地址和它在平台上的记录',
    'Businesses sign up themselves for free and we do not check a licence: we go by the phone, the address on the map and what they did here'],
  'jb.ho.page': ['看看这家商家', 'See this business'], 'jb.ho.hiring_n': ['在招 {n} 个', '{n} open jobs'], 'jb.ho.none': ['现在没有在招的职位', 'No open jobs right now'],
  'jb.ho.phone_ok': ['手机号已验证', 'Phone verified'], 'jb.ho.on_map': ['地址在地图上', 'Address on the map'], 'jb.ho.interview_here': ['面试就在这里', 'Interviews are here'],
  'jb.ho.record': ['没有被处理过的职位', 'No job taken down'],
  'jb.ho.report_note': ['商家是自己免费注册的，平台没看营业执照。遇到收费、借卡、地址对不上，点右上角举报。',
    'Businesses sign up themselves for free and we do not check a licence. If anyone asks for money or your bank card, or the address is wrong, report it (top right).'],
  // posting a job (§6.1)
  'jb.post': ['发招聘', 'Post a job'], 'jb.post_title': ['你要怎么招人？', 'Who is hiring?'],
  'jb.post.store': ['我已经在平台开店', 'I have a store here'], 'jb.post.store_sub': ['去商家后台发，职位上显示你的店名', 'Post it in your back office, under your store name'],
  'jb.post.company': ['公司或店铺招人', 'A company or shop is hiring'],
  'jb.post.company_sub': ['店不在平台上也行：免费注册成商家，选“只招人”，不要营业执照', 'Not on the platform yet? Sign up free as a business, pick "Hiring only"; no licence needed'],
  'jb.post.no_agent': ['替别人招人（中介、代招）不能在这里发', 'Agencies and hiring for others may not post here'],
  'jb.e.gig_dates': ['临时工要写哪几天（最多 14 天）、几点到几点，还有大约几个小时', 'A one-off job needs its days (up to 14), the times and about how many hours'],
  'jb.e.cat_person': ['这个岗位商家不能发，换一个岗位', 'Businesses cannot post this kind of job; choose another'],
  // a person posting (docs/OPEN_HIRING_DESIGN.md §6.1, §8)
  'jb.post.person': ['家里或个人请人', 'For my home or a one-off job'],
  'jb.post.person_sub': ['请保姆、钟点工、家教、司机、师傅、临时帮手；用你的顾客账号发', 'A helper, cleaner, tutor, driver, handyman or a hand for a day; post from your customer account'],
  'jb.p.badge': ['个人发布', 'Posted by a person'], 'jb.p.since': ['在平台 {time}', 'Here {time}'], 'jb.p.today': ['今天加入', 'Joined today'],
  'jb.p.area': ['{area} 一带', 'Around {area}'],
  'jb.p.area_note': ['这是个人发布的职位：对外只显示大概位置，约面试时才给准确地址', 'Posted by a person: only the area shows; the exact address comes with the interview'],
  'jb.p.promise': ['发布人不能向你收任何费用 · 准确地址约面试时才给你 · 第一次见面可以选见面点 · 不要交出护照和证件原件 · 遇到收费、刷单、借卡，马上举报',
    'The poster may not ask you for any money · The exact address comes with the interview · You can meet first at a meeting point · Never hand over your passport or papers · Report anyone asking for money, fake orders or your bank card'],
  'jb.p.note': ['个人发布：平台验证过对方的手机号，没核对身份', 'Posted by a person: we checked their phone, not who they are'],
  'jb.p.apply_note': ['这是个人发布的职位。平台验证过对方的手机号，没核对身份。第一次见面可以约在见面点，不要交押金和证件。',
    'This job was posted by a person. We checked their phone, not who they are. You can meet first at a meeting point; never pay a deposit or hand over papers.'],
  'jb.p.live_in': ['住家', 'Live-in'],
  // 适合我的, 收藏, 地图, 短工日历, 对一对 (docs/JOBS_RESEARCH_DESIGN.md §3)
  'jb.sort.fit': ['适合我的', 'For me'],
  'jb.fit.all': ['都对得上', 'All of it matches'], 'jb.fit.near': ['差一项，也看看', 'One thing off'],
  'jb.fit.none': ['现在没有和你的求职名片对得上的职位', 'No jobs match your job card right now'],
  'jb.fit.end': ['差得多的没有列出来', 'Jobs further off are not listed here'], 'jb.fit.rest': ['看附近全部', 'See all nearby'],
  'jb.fit.time': ['时间对不上', 'Hours differ'],
  'jb.want': ['你在找：{what}', 'Looking for: {what}'], 'jb.want_none': ['还没选岗位', 'no role chosen yet'],
  'jb.card_fit': ['填好求职名片，就看得到哪些适合你', 'Fill in your job card to see which jobs suit you'],
  'jb.alert': ['有新的告诉我', 'Tell me of new ones'],
  'jb.alert_on': ['有都对得上的新职位，就发消息告诉你', 'You will get a message when a new job matches your card'],
  'jb.alert_off': ['不再提醒新职位', 'You will not be told of new jobs'],
  'jb.fav': ['收藏', 'Save'], 'jb.faved': ['已收藏', 'Saved'], 'jb.fav_done': ['已收藏，在“我的求职”里看', 'Saved. Find it in "My jobs"'], 'jb.fav_off': ['已取消收藏', 'Removed from saved'],
  'jb.favs': ['收藏的职位', 'Saved jobs'], 'jb.no_favs': ['点职位右上角的心，就收在这里', 'Tap the heart on a job to keep it here'],
  'jb.e.favs_full': ['最多收藏 {n} 个，先去掉几个不用的', 'You can save up to {n} jobs: remove some first'],
  'jb.came.today': ['今天来过', 'Here today'], 'jb.came.yesterday': ['昨天来过', 'Here yesterday'], 'jb.came.days': ['{n} 天前来过', 'Here {n} days ago'], 'jb.came.long': ['一个多月没来', 'Away for over a month'],
  'jb.ans.fast': ['回复快', 'Replies fast'], 'jb.ans.h': ['一般 {n} 小时内回', 'Usually replies within {n} h'], 'jb.ans.d': ['一般 {n} 天内回', 'Usually replies within {n} days'],
  'jb.sum': ['{n} 天一共 {pay}', '{pay} for {n} days'], 'jb.do_days': ['做 {n} 天', '{n} days of work'],
  'jb.tile.hours': ['几点上班', 'Hours'], 'jb.tile.week': ['一周几天', 'Days a week'], 'jb.tile.days': ['做几天', 'How many days'], 'jb.tile.perks': ['包什么', 'What you get'], 'jb.tile.asks': ['要求', 'What they ask'],
  'jb.unsaid': ['没写，可以问', 'Not said: ask'],
  'jb.m.title': ['和你的求职名片对一对', 'Against your job card'], 'jb.m.n': ['{total} 项对上 {n} 项', '{n} of {total} match'], 'jb.m.time': ['时间', 'Time'],
  'jb.m.cat.yes': ['{what}，你想做的', '{what}: you want this'], 'jb.m.cat.no': ['{what}，不在你想做的里', '{what}: not among what you want'], 'jb.m.cat.ask': ['{what}，你的名片还没选岗位', '{what}: your card names no role yet'],
  'jb.m.kind.yes': ['{what}，你能做', '{what}: fine with you'], 'jb.m.kind.no': ['{what}，你的名片没选', '{what}: not on your card'], 'jb.m.kind.ask': ['{what}，你的名片没写', '{what}: your card does not say'],
  'jb.m.lang.yes': ['要会{what}，你会', '{what}: you speak it'], 'jb.m.lang.no': ['要会{what}，你的名片上没有', '{what}: not on your card'], 'jb.m.lang.ask': ['要会{what}，你的名片没写语言', '{what}: your card names no languages'],
  'jb.m.lang.none': ['不要求语言', 'No language asked for'],
  'jb.m.time.yes': ['你能来的时间对得上', 'Fits when you can work'], 'jb.m.time.part': ['{what}，你能上', '{what}: you can'], 'jb.m.time.no_days': ['有的日子你来不了', 'Some days you cannot work'],
  'jb.m.time.no_part': ['上班的时段你来不了', 'At hours you cannot work'], 'jb.m.time.ask': ['没写几点上班，可以问', 'No hours given: ask'],
  'jb.m.far_card': ['离你填的地方 {d}', '{d} from the place on your card'], 'jb.m.permit': ['要有当地合法工作身份，自己确认', 'You need the right to work here: check yours'],
  'jb.here': ['上班在这里', 'You would work here'], 'jb.way': ['怎么去', 'Directions'],
  'jb.step.title': ['投递以后', 'After you apply'], 'jb.step.1': ['你投递', 'You apply'], 'jb.step.2': ['对方看名片', 'They read it'], 'jb.step.3': ['聊、约面试', 'Chat, interview'], 'jb.step.4': ['定下来', 'Settled'],
  'jb.step.note': ['每走一步都发消息告诉你', 'You get a message at every step'],
  'jb.apply_line': ['投递就是把求职名片发给对方，手机号默认不给', 'Applying sends your job card, not your phone number'], 'jb.more_act': ['更多', 'More'],
  // 先问一句: the questions say what sys.jobs.ask.* does
  'jb.ask': ['先问一句', 'Ask first'], 'jb.q.open': ['还招人吗？', 'Are you still hiring?'], 'jb.q.start': ['哪天能开始？', 'When could I start?'], 'jb.q.live': ['包住吗？', 'Is housing included?'],
  'jb.ask_tip': ['不投递也能问，对方回了就能接着聊', 'Ask without applying. Once they answer, you can chat'],
  'jb.asked_wait': ['已经问了，对方回了会告诉你', 'Asked. We will tell you when they answer'], 'jb.asked_ok': ['对方已经回你了', 'They have answered you'], 'jb.ask_chat': ['看对话', 'Open chat'],
  'jb.asking_wait': ['对方回了，你们就能接着聊；想快一点，可以直接投递。', 'You can chat once they answer. To be quicker, apply now.'],
  'jb.asking_ok': ['聊着合适，就把求职名片投过去。', 'If it suits you, apply with your job card.'],
  'jb.e.asked': ['这一句已经问过了', 'You have asked this already'], 'jb.e.ask_wait': ['对方还没回，先等一等，或者直接投递', 'They have not answered yet. Wait a little, or apply'],
  'jb.e.only_asked': ['对方只是先问一句，还没有投递', 'They only asked, and have not applied'],
  'jb.map.show': ['地图', 'Map'], 'jb.map.list': ['列表', 'List'], 'jb.map.only': ['只看地图这一片', 'This part of the map only'],
  'jb.map.cut': ['这一片职位太多，只画了 {n} 个，放大地图看全部', 'Too many jobs here: {n} drawn, zoom in to see them all'], 'jb.map.none': ['这一片没有职位', 'No jobs in this part'],
  'jb.map.other': ['其他职位', 'Other jobs'], 'jb.map.circle': ['个人发的只画大概一圈', 'Posted by a person: only the area'], 'jb.map.see': ['看详情', 'See the job'],
  'jb.map.from': ['{pay}起', 'from {pay}'], 'jb.map.prev': ['上一个', 'Previous'], 'jb.map.next': ['下一个', 'Next'],
  'jb.cal': ['短工日历', 'Day jobs'], 'jb.cal.n': ['{n} 个', '{n}'], 'jb.cal.all': ['看所有日子', 'All days'],
  'jb.cal.also': ['还有 {n} 个前几天开始的，这天也要人', '{n} more that began earlier also need people this day'], 'jb.cal.none': ['现在没有短工', 'No day jobs right now'],
  'jb.f.poster': ['发布人', 'Posted by'], 'jb.f.poster_merchant': ['商家', 'Businesses'], 'jb.f.poster_person': ['个人', 'People'],
  'jb.r.impersonate': ['冒充别的公司或别人', 'Pretends to be another company or person'],
  'jb.e.own_job': ['这是你自己发的职位', 'This is your own job'],
  'dl.ev.person_job': ['这是个人发布的职位。平台验证过对方的手机号，没核对身份。第一次见面可以约在见面点，不要交押金和证件。',
    'This job was posted by a person. We checked their phone, not who they are. You can meet first at a meeting point; never pay a deposit or hand over papers.'],
  'dl.ev.seen_p': ['发布人已查看你的名片', 'The poster read your card'],
  'dl.ev.interview_meet': ['想先在见面点见', 'Would like to meet first at a meeting point'],
  'dl.iv.meet': ['想先在见面点见', 'Meet at a meeting point first'],
  'dl.iv.replied_meet': ['已请对方改在见面点', 'Asked to meet at a meeting point'],
  'dl.iv.replied_change_p': ['已请发布人改时间', 'Asked for another time'],
  'dl.iv.note_p': ['第一次见面可以选见面点。不要交钱，不要交出护照和证件原件。', 'You can meet first at a meeting point. Never pay, never hand over your passport or papers.'],
  'dl.iv.place.work': ['工作地点', 'Place of work'], 'dl.iv.place.meet': ['见面点', 'Meeting point'], 'dl.iv.place.public': ['公共场所', 'Public place'],
  'dl.phone_ask_p': ['发布人想要你的手机号', 'The poster asks for your phone number'],
  'dl.phone_given_p': ['已给发布人手机号', 'You gave your phone number'],
  'dl.hired_p': ['恭喜，你被录用了！上班的时间和细节请和发布人在这里确认。', 'You are hired! Settle the start and the details with the poster here.'],
  'dl.hired_live_in': ['住家岗位按当地法律要签书面合同，介绍费不能向你收。', 'A live-in job needs a written contract under local law, and no one may charge you a placement fee.'],
  'dl.hired_live_in_PH': ['按菲律宾《家政工人法》（Kasambahay Law）要签书面合同，介绍费不能向你收。', 'Under the Philippine Kasambahay Law you get a written contract, and no one may charge you a placement fee.'],
})
