// 求职招聘 (docs/SECONDHAND_JOBS_DESIGN.md §7): what the channel's pages
// read and send, the conversation of an application, and the texts of the
// customer's pages. The store's side is in hiring.ts.
import { ApiError, get, newKey, post, put } from './api'
import { extend, intlTag, money, pick, t } from './i18n'
import type { PostFace, PostMedia } from './posts'

export interface JobLang { code: string; level: 'speak' | 'fluent' }
export interface JobShift { name: string; start: string; end: string }
export interface JobStore {
  brand: PostFace; name: string; rating?: number; reviews: number; days: number; orders: number; new: boolean
  address?: string; district?: string; city?: string; lat?: number; lng?: number
}
export interface JobCard {
  id: number; category: string; title: string; kind: string; headcount: number
  pay_min: number; pay_max: number; pay_unit: string; currency: string; pay_note?: string
  perks: string[]; langs: JobLang[]; experience: string; permit: string; at: string; phase: string
  store: JobStore; distance_m?: number; status?: string
}
export interface JobDetail extends JobCard {
  shifts: JobShift[]; hours_note?: string; days_week?: number; hours_week?: number; body: string; lang: string
  photos: PostMedia[]; expires_at: string; applied?: { id: number; status: string; thread_id: number }
  has_card: boolean; apply_age: number
}
export interface JobPage { jobs: JobCard[]; more: boolean; on: boolean; cats: string[] }
export interface JobsHome { on: boolean; stores: number; jobs: number; cats: string[]; top?: JobCard }
export interface SeekerExp { cat: string; span: string; note?: string }
export interface SeekerCard {
  name: string; wants: string[]; kinds: string[]; days: number[]; parts: string[]; start_on: string
  area: string; lat?: number; lng?: number; langs: JobLang[]; experience: SeekerExp[]; intro: string
  age_ok: boolean; updated_at?: string
}
export interface Interview { at: string; who: string; bring: string; address: string; lat?: number; lng?: number; reply: '' | 'ok' | 'change' }
export interface DealMessage {
  id: number; sender: 'customer' | 'other' | 'system'; mine: boolean; kind: string; body: string
  data: Record<string, any>; risk?: string[]; lang?: string; at: string; removed?: boolean; by?: string
  // the message it quotes, whether its sender took it back, the reactions, w being the side (docs/IM_UX_DESIGN.md §6.7–§6.9)
  reply?: DealQuote; recalled?: boolean; reacts?: { e: string; w: string }[]
}
export interface DealQuote { id: number; sender: string; kind: string; text?: string; recalled?: boolean }
export interface DealView {
  id: number; kind: string; open: boolean; closes_at?: string; blocked: boolean; blocked_me: boolean
  messages: DealMessage[]; other_read_id: number
  me?: 'customer' | 'other' // the reader's side
}
export interface MyApplication {
  id: number; status: string; job: JobCard; thread_id: number; unread: number; last_text: string; last_at: string
  interview?: Interview; at: string; phone_sent: boolean; note?: string
}
export interface MyApplicationView extends MyApplication { card: SeekerCard | null; deal: DealView | null }
export interface ApplyIn { card: SeekerCard; age_ok: boolean; permit_ok: boolean; share_phone: boolean; note: string }

// the kinds of job the platform seeds (hire_categories); the platform can turn some off
export const HIRE_CATS = ['waiter', 'cashier', 'cook', 'kitchen_help', 'dishwasher', 'packer', 'rider', 'drinks', 'manager', 'other'] as const
export const JOB_KINDS = ['full', 'part', 'hourly'] as const
export const PAY_UNITS = ['hour', 'day', 'month'] as const
export const EXPERIENCE = ['any', '1y', '3y'] as const
export const SEEKER_PARTS = ['morning', 'noon', 'evening'] as const
export const SEEKER_SPANS = ['m3', 'm6', 'y1', 'y2', 'y3', 'y5'] as const
export const HIRE_LANGS = ['zh', 'yue', 'nan', 'hak', 'en', 'tl', 'th', 'vi', 'ms', 'id', 'km', 'my', 'ja', 'ko'] as const
// the perks the channel's filter offers (every country has them)
export const FILTER_PERKS = ['meals', 'housing', 'transport', 'tips'] as const
export const JOB_REPORT_REASONS = ['fee', 'place', 'pay', 'discrim', 'harass', 'scam', 'filled', 'other'] as const
export const DEAL_REPORT_REASONS = ['scam', 'harass', 'sexual', 'privacy', 'other'] as const

// ---- anyone ----
export interface JobAsk { lat?: number; lng?: number; cat?: string; q?: string; sort?: string; kind?: string; perks?: string[]; lang?: string; min_pay?: number; min_unit?: string; km?: number; offset?: number }
function query(a: Record<string, unknown>): string {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(a)) {
    if (v === undefined || v === null || v === '' || (Array.isArray(v) && !v.length)) continue
    p.set(k, Array.isArray(v) ? v.join(',') : String(v))
  }
  const s = p.toString()
  return s ? '?' + s : ''
}
export const jobsHome = (lat?: number, lng?: number, country?: string) => get<JobsHome>('/jobs/home' + query({ lat, lng, country }))
export const jobs = (a: JobAsk) => get<JobPage>('/jobs' + query({ ...a }))
export const jobDetail = (id: number, lat?: number, lng?: number) => get<JobDetail>(`/jobs/${id}` + query({ lat, lng }))
export const storeJobs = (slug: string) => get<{ jobs: JobCard[] }>(`/stores/${encodeURIComponent(slug)}/jobs`)
export const reportJob = (id: number, reason: string, note: string) => post(`/jobs/${id}/report`, { reason, note })

// ---- the applicant ----
export const mySeekerCard = () => get<{ card: SeekerCard | null }>('/customer/seeker-card')
export const saveSeekerCard = (c: SeekerCard) => put<{ card: SeekerCard }>('/customer/seeker-card', c)
export const applyJob = (id: number, a: ApplyIn, key = newKey()) => post<{ id: number; thread_id: number }>(`/customer/jobs/${id}/apply`, a, { 'Idempotency-Key': key })
export const myApplications = () => get<{ applications: MyApplication[] }>('/customer/job-applications')
const mine = (id: number) => `/customer/job-applications/${id}`
export const myApplication = (id: number) => get<MyApplicationView>(mine(id))
export const withdraw = (id: number) => post(mine(id) + '/withdraw')
export const replyInterview = (id: number, reply: 'ok' | 'change', note = '') => post(mine(id) + '/interview-reply', { reply, note })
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
export const readDeal = (s: DealSide) => post(s.base + '/read')
export const blockDeal = (s: DealSide, on: boolean) => post(s.base + '/block', { on })
export const reportDeal = (s: DealSide, messageId: number, reason: string, note: string) => post(s.base + '/report', { message_id: messageId, reason, note })

export const emptyCard = (): SeekerCard => ({
  name: '', wants: [], kinds: [], days: [], parts: [], start_on: '', area: '', langs: [], experience: [], intro: '', age_ok: false,
})

// ---- words ----
export const catName = (c: string) => t('jb.cat.' + c)
export const perkName = (p: string) => t('jb.perk.' + p)
export const langName = (l: string) => t('jb.lang.' + l)
export const kindName = (k: string) => t('jb.kind.' + k)
export const statusName = (s: string) => t('jb.st.' + s)
export const brandName = (f: PostFace) => pick(f.name, f.name_en || f.name)

// payText: "₱700–850/天"
export function payText(j: { pay_min: number; pay_max: number; pay_unit: string; currency: string }): string {
  const lo = money(j.pay_min, j.currency)
  if (j.pay_max <= j.pay_min) return lo + t('jb.per.' + j.pay_unit)
  const hi = money(j.pay_max, j.currency).replace(/^[^\d]+/, '')
  return `${lo}–${hi}${t('jb.per.' + j.pay_unit)}`
}

// tagsOf: the line of tags of a job card; meals and housing stand out
export function tagsOf(j: JobCard): { text: string; hot?: boolean }[] {
  const out: { text: string; hot?: boolean }[] = [{ text: kindName(j.kind) }]
  for (const p of j.perks) if (p === 'meals' || p === 'housing') out.push({ text: perkName(p), hot: true })
  if (j.langs.length) out.push({ text: j.langs.slice(0, 2).map(l => langName(l.code)).join(' / ') })
  out.push({ text: t('jb.exp.' + j.experience) })
  return out
}

// storeTrust: "认证门店：在平台真实营业 2 年，完成 1.2 万单" or "新店 · 开业 12 天"
export function storeTrust(s: JobStore): string {
  if (s.new) return t('jb.new_store', { n: s.days })
  const time = s.days >= 365 ? t('jb.years', { n: Math.floor(s.days / 365) }) : s.days >= 30 ? t('jb.months', { n: Math.floor(s.days / 30) }) : t('jb.days', { n: s.days })
  return t('jb.cert_long', { time, orders: countText(s.orders) })
}
export const countText = (n: number) => new Intl.NumberFormat(intlTag(), { notation: n >= 10000 ? 'compact' : 'standard', maximumFractionDigits: 1 }).format(n)
export const distText = (m?: number) => m === undefined ? '' : m < 1000 ? `${Math.max(10, Math.round(m / 10) * 10)} m` : `${(m / 1000).toFixed(1)} km`

// dayAgo: "今天", "昨天", "3 天前"
export function dayAgo(iso: string, now = new Date()): string {
  const d = new Date(iso)
  const days = Math.round((new Date(now.toDateString()).getTime() - new Date(d.toDateString()).getTime()) / 86400000)
  if (days <= 0) return t('jb.today')
  if (days === 1) return t('jb.yesterday')
  return t('jb.days_ago', { n: days })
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
    case 'AGE_NEEDED': return t('jb.e.age', { n: d.age ?? 18 })
    case 'PERMIT_OK_NEEDED': return t('jb.e.permit')
    case 'APPLIED': return t('jb.e.applied')
    case 'JOB_CLOSED': case 'JOB_EXPIRED': return t('jb.e.closed')
    case 'JOB_NOT_FOUND': case 'APPLICATION_NOT_FOUND': case 'NOT_FOUND': return t('jb.e.gone')
    case 'JOBS_OFF': return t('jb.e.off')
    case 'DEAL_CLOSED': case 'APPLICATION_ENDED': return t('dl.e.closed')
    case 'DEAL_BLOCKED': return t('dl.e.blocked')
    case 'DEAL_YOU_BLOCKED': return t('dl.e.you_blocked')
    case 'NO_INTERVIEW': return t('jb.e.no_interview')
    case 'PHONE_GIVEN': return t('jb.e.phone_given')
    case 'PHONE_NOT_VERIFIED': return t('fd.e_login')
  }
  return e.message
}

extend({
  // the mall's channels (§5)
  'jb.title': ['求职招聘', 'Jobs'], 'jb.nav': ['求职招聘', 'Jobs'], 'jb.ch_food': ['外卖', 'Food'],
  'jb.home_n': ['附近 {stores} 家店在招', '{stores} stores hiring near you'],
  'jb.home_none': ['附近暂时没有职位', 'No jobs near you yet'],
  'jb.home_top': ['最高 {pay}', 'Up to {pay}'],
  // the channel (§7.3)
  'jb.mine': ['我的求职', 'My jobs'],
  'jb.near': ['附近', 'Near'], 'jb.range': ['范围 {km} km', 'Within {km} km'], 'jb.city': ['全城', 'Whole city'],
  'jb.search_ph': ['搜职位、店名', 'Search jobs or stores'],
  'jb.all': ['全部', 'All'],
  'jb.sort.near': ['附近', 'Nearest'], 'jb.sort.new': ['最新', 'Newest'], 'jb.sort.pay': ['工资高', 'Best paid'],
  'jb.filter': ['筛选', 'Filter'], 'jb.f.kind': ['类型', 'Type'], 'jb.f.min_pay': ['工资不低于', 'Pay at least'],
  'jb.f.pay_hint': ['按每月 26 天、每天 8 小时换算比较', 'Compared at 8 hours a day, 26 days a month'],
  'jb.f.perks': ['福利', 'Perks'], 'jb.f.lang': ['我会的语言', 'A language I speak'], 'jb.f.km': ['距离', 'Distance'],
  'jb.f.reset': ['重置', 'Reset'], 'jb.f.show': ['看职位', 'Show jobs'],
  'jb.card_prompt': ['填好求职名片', 'Fill in your job card'], 'jb.card_prompt_sub': ['投递只要点一下，手机号默认不给店家', 'Apply with one tap; your phone stays private unless you share it'],
  'jb.card_go': ['去填写', 'Fill in'],
  'jb.none': ['附近暂时没有职位', 'No jobs here yet'], 'jb.none_filtered': ['没有符合条件的职位', 'No jobs match'],
  'jb.end_near': ['附近 {km} km 就这些了', 'That is all within {km} km'], 'jb.see_city': ['看看全城', 'See the whole city'],
  'jb.more': ['加载更多', 'Load more'], 'jb.off': ['你所在的国家暂时没有开放求职招聘', 'Jobs are not open in your country yet'],
  'jb.no_loc': ['先选一个位置，才能看到附近的职位', 'Choose a place to see jobs near it'], 'jb.choose_loc': ['选择位置', 'Choose a place'],
  'jb.cert': ['认证门店', 'Verified store'], 'jb.applied': ['已投递', 'Applied'], 'jb.full': ['已招满', 'Filled'], 'jb.closed': ['已关闭', 'Closed'],
  'jb.today': ['今天', 'Today'], 'jb.yesterday': ['昨天', 'Yesterday'], 'jb.days_ago': ['{n} 天前', '{n} days ago'],
  'jb.new_store': ['新店 · 开业 {n} 天', 'New store · open {n} days'],
  'jb.cert_long': ['认证门店：在平台真实营业 {time}，完成 {orders} 单', 'Verified store: on the platform {time}, {orders} orders done'],
  'jb.years': ['{n} 年', '{n} years'], 'jb.months': ['{n} 个月', '{n} months'], 'jb.days': ['{n} 天', '{n} days'],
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
  'jb.lang.zh': ['普通话', 'Mandarin'], 'jb.lang.yue': ['粤语', 'Cantonese'], 'jb.lang.nan': ['闽南话', 'Hokkien'], 'jb.lang.hak': ['客家话', 'Hakka'],
  'jb.lang.en': ['英语', 'English'], 'jb.lang.tl': ['他加禄语', 'Tagalog'], 'jb.lang.th': ['泰语', 'Thai'], 'jb.lang.vi': ['越南语', 'Vietnamese'],
  'jb.lang.ms': ['马来语', 'Malay'], 'jb.lang.id': ['印尼语', 'Indonesian'], 'jb.lang.km': ['高棉语', 'Khmer'], 'jb.lang.my': ['缅甸语', 'Burmese'],
  'jb.lang.ja': ['日语', 'Japanese'], 'jb.lang.ko': ['韩语', 'Korean'],
  'jb.level.speak': ['会说', 'Speaks'], 'jb.level.fluent': ['流利', 'Fluent'],
  // a job (§7.3)
  'jb.detail': ['职位详情', 'Job'], 'jb.headcount': ['招 {n} 人', 'Hiring {n}'],
  'jb.place': ['工作地点', 'Where'], 'jb.away': ['离你 {d}', '{d} from you'], 'jb.map': ['在地图上看', 'Open the map'],
  'jb.hours': ['工作时间', 'Hours'], 'jb.days_week': ['每周 {n} 天', '{n} days a week'], 'jb.hours_week': ['每周约 {n} 小时', 'About {n} hours a week'],
  'jb.pay': ['工资', 'Pay'], 'jb.perks': ['福利', 'Perks'], 'jb.langs': ['语言', 'Languages'], 'jb.experience': ['经验', 'Experience'],
  'jb.permit': ['工作身份', 'Right to work'],
  'jb.permit.have': ['需要已有当地合法工作身份', 'You need the right to work here already'],
  'jb.permit.help': ['可以协助办理工作许可，费用店家承担', 'The store helps get a work permit and pays for it'],
  'jb.body': ['职位描述', 'About the job'], 'jb.photos': ['照片', 'Pictures'],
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
  'jb.card': ['求职名片', 'Job card'], 'jb.card_none': ['还没有名片', 'No card yet'],
  'jb.card_intro': ['店家只看得到你投给它的名片。不收生日、年龄、性别、照片、证件和签证状态。', 'A store sees only the card you sent it. We never ask your birthday, age, sex, photo, papers or visa.'],
  'jb.c.name': ['称呼', 'Name'], 'jb.c.name_ph': ['例如“小林”，不用真名', 'For example "Lin"; not your full name'],
  'jb.c.wants': ['想做的岗位（最多 3 个）', 'Jobs you want (up to 3)'], 'jb.c.kinds': ['全职 / 兼职', 'Full or part time'],
  'jb.c.when': ['什么时候能上班', 'When you can work'], 'jb.c.start_on': ['哪天起能上岗', 'From'],
  'jb.c.area': ['想在哪一带', 'Where'], 'jb.c.area_ph': ['例如 Makati、马尼拉中国城', 'For example Makati, Binondo'],
  'jb.c.langs': ['会的语言', 'Languages'], 'jb.c.exp': ['经验（最多 5 段）', 'Jobs you did (up to 5)'],
  'jb.c.add_exp': ['加一段', 'Add one'], 'jb.c.exp_note_ph': ['店名（可不写）', 'The store (optional)'],
  'jb.c.intro': ['一句话介绍', 'About you'], 'jb.c.intro_ph': ['最多 200 字，不能写联系方式', 'Up to 200 characters; no contacts'],
  'jb.c.save': ['保存名片', 'Save the card'], 'jb.c.saved': ['名片已保存', 'Card saved'],
  'jb.c.remove': ['删掉', 'Remove'],
  'jb.day.1': ['一', 'Mon'], 'jb.day.2': ['二', 'Tue'], 'jb.day.3': ['三', 'Wed'], 'jb.day.4': ['四', 'Thu'], 'jb.day.5': ['五', 'Fri'], 'jb.day.6': ['六', 'Sat'], 'jb.day.7': ['日', 'Sun'],
  'jb.part.morning': ['早', 'Morning'], 'jb.part.noon': ['中', 'Midday'], 'jb.part.evening': ['晚', 'Evening'],
  'jb.span.m3': ['3 个月', '3 months'], 'jb.span.m6': ['半年', '6 months'], 'jb.span.y1': ['1 年', '1 year'],
  'jb.span.y2': ['2 年', '2 years'], 'jb.span.y3': ['3 年', '3 years'], 'jb.span.y5': ['5 年以上', '5 years+'],
  'jb.weekly': ['周{days}', '{days}'],
  // my applications (§7.4)
  'jb.my_apps': ['我的投递', 'My applications'], 'jb.no_apps': ['还没有投递过。去看看附近的职位吧。', 'No applications yet. Have a look at jobs near you.'],
  'jb.go_jobs': ['看看职位', 'See jobs'],
  'jb.st.new': ['已投递', 'Sent'], 'jb.st.seen': ['已查看', 'Read'], 'jb.st.talking': ['沟通中', 'Talking'], 'jb.st.interview': ['约面试', 'Interview'],
  'jb.st.hired': ['已录用', 'Hired'], 'jb.st.rejected': ['不合适', 'Not a match'], 'jb.st.withdrawn': ['已撤回', 'Withdrawn'], 'jb.st.closed': ['职位已关闭', 'Job closed'],
  'jb.steps': ['已投递,已查看,沟通中,约面试,已录用', 'Sent,Read,Talking,Interview,Hired'],
  'jb.withdraw': ['撤回投递', 'Withdraw'], 'jb.withdraw_confirm': ['撤回后店家那边显示“已撤回”，名片副本删除。确定撤回？', 'The store will see it withdrawn and your card copy is deleted. Withdraw?'],
  'jb.share_phone_now': ['把手机号给店家', 'Give the store my phone'], 'jb.phone_shared': ['手机号已给店家', 'The store has your phone'],
  'jb.view_job': ['看职位', 'See the job'],
  // the conversation (§6.4, §7.5, §8.4)
  'dl.ph': ['写消息…', 'Write a message…'], 'dl.send': ['发送', 'Send'],
  'dl.closed': ['会话已关闭，不能再发消息', 'This conversation is closed'],
  'dl.closes': ['会话会在 {day} 关闭', 'The conversation closes on {day}'],
  'dl.blocked': ['你已屏蔽对方', 'You blocked them'], 'dl.blocked_me': ['对方已不再接收你的消息', 'They no longer take your messages'],
  'dl.block': ['屏蔽', 'Block'], 'dl.unblock': ['取消屏蔽', 'Unblock'], 'dl.block_confirm': ['屏蔽后对方不能再给你发消息。确定？', 'They will not be able to write to you. Block?'],
  'dl.report': ['举报这条', 'Report this'], 'dl.removed': ['这条消息违反规范，已被平台删除', 'This message broke the rules and was taken down'],
  'dl.read': ['已读', 'Read'], 'dl.store': ['店家', 'Store'], 'dl.you': ['你', 'You'],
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
  'dl.e.link': ['不能发链接', 'Links cannot be sent'], 'dl.e.soon': ['发得太快了，稍等一下再发', 'Too fast; wait a moment'],
  'dl.e.closed': ['会话已关闭', 'The conversation is closed'], 'dl.e.blocked': ['对方已不再接收你的消息', 'They no longer take your messages'],
  'dl.e.you_blocked': ['你屏蔽了对方，先取消屏蔽', 'You blocked them; unblock first'],
  // reports (§8.5)
  'jb.r.title': ['举报', 'Report'], 'jb.r.note_ph': ['补充说明（选填）', 'Anything to add (optional)'], 'jb.r.send': ['提交举报', 'Send'],
  'jb.r.done': ['已收到举报，平台会尽快处理', 'Thank you. We will look at it soon'],
  'jb.r.fee': ['向我收费', 'Asked me for money'], 'jb.r.place': ['工作地点不符', 'Not at this store'], 'jb.r.pay': ['工资和写的不一样', 'Pay is not as written'],
  'jb.r.discrim': ['歧视', 'Discrimination'], 'jb.r.harass': ['骚扰', 'Harassment'], 'jb.r.scam': ['可能是传销或诈骗', 'Looks like a scam'],
  'jb.r.filled': ['已招满还挂着', 'Already filled'], 'jb.r.other': ['其他', 'Other'], 'jb.r.sexual': ['色情低俗', 'Sexual content'], 'jb.r.privacy': ['泄露隐私', 'Privacy'],
  // errors
  'jb.e.contact': ['不能写联系方式（{found}），店家和你在应聘会话里沟通', 'No contacts ({found}): the store talks to you in the application'],
  'jb.e.words': ['有不允许的内容，请改一下', 'Something there is not allowed; please change it'],
  'jb.e.reports': ['今天举报太多了，明天再来', 'Too many reports today; try tomorrow'],
  'jb.e.applies': ['今天最多投递 {n} 次，明天再投', 'You can apply {n} times a day; try again tomorrow'],
  'jb.e.need_card': ['先填好求职名片', 'Fill in your job card first'], 'jb.e.age': ['需要年满 {n} 岁才能投递', 'You need to be {n} or older to apply'],
  'jb.e.permit': ['这个岗位需要已有工作身份，请确认后再投', 'This job needs the right to work; tick it to apply'],
  'jb.e.applied': ['你已经投过这个职位了', 'You applied to this job already'], 'jb.e.closed': ['职位已关闭或招满', 'The job is closed or filled'],
  'jb.e.gone': ['没有找到，可能已删除', 'Not found; it may have been removed'], 'jb.e.off': ['这里暂时没有开放求职招聘', 'Jobs are not open here yet'],
  'jb.e.no_interview': ['还没有面试邀请', 'There is no interview yet'], 'jb.e.phone_given': ['已经给过手机号了', 'You gave your phone already'],
  // "my messages" and "me"
  'mm.kind_jobs': ['求职', 'Jobs'], 'dl.apps': ['应聘', 'Applications'],
})
