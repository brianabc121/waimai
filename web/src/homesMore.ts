// 房屋第二批② (docs/HOMES_DESIGN.md FY9, FY35–FY45, FY49, FY50, §23.5):
// 求租求购 and "我有合适的房", 约看房 and 看完问一句, 看过的人说, 有人说已经租出了
// and 还在租, 找房提醒. What they read and send, and their texts ([zh, en];
// the other languages in locales/). Kept apart from homes.ts so the channel's
// first page does not carry them. The card of a visit in a conversation is
// in homesNav.ts (the conversation page loads it).
import { ApiError, del, get, newKey, post, put } from './api'
import { freshen, reading, reads } from './visits'
import { extend, intlTag, locale, t } from './i18n'
import { HOUSE_RENT_KINDS, HOUSE_SALE_KINDS, homesError, houseMoney, type HouseCard, type HouseDeal } from './homes'
import type { ViewingDo } from './homesNav'
import type { PostFace } from './posts'
import type { PostPhoto } from './plaza'

export type { ViewingDo }

export type WantDeal = 'rent' | 'sale'
export interface HouseWant {
  code: string; deal: WantDeal; kinds: string[]; places: string[]; budget: number; currency: string
  beds?: number; move_in?: string; months?: number; people?: number; pets?: string; furnish?: string
  foreign_name?: boolean; pay?: string; note?: string; agents_ok: boolean; face: PostFace; phase: 'open' | 'found' | 'expired'
  created_at: string; expires_at: string
  // the reader's own; the homes of theirs it was answered with
  mine?: boolean; answered?: string[]
  // its owner's: its status, how many answered
  status?: string; answers?: number; plaza_id?: number
}
export interface HouseWantIn {
  deal: WantDeal; kinds: string[]; places: string[]; plaza_id: number; budget: number; beds: number | null; move_in: string
  months: number | null; people: number | null; pets: string; furnish: string; foreign_name: boolean | null; pay: string; note: string
  lang: string; agents_ok: boolean
}
export interface HouseWantPage { wants: HouseWant[]; more: boolean; mode: string }
export interface HousePin { code: string; deal: HouseDeal; biz_deal?: string; kind: string; title: string; price: number; currency: string; phase: string; cover?: PostPhoto; gone?: boolean }
export interface HouseSaid { answer: string; differs?: string[]; missed?: string; note?: string; reply?: string; at: string; who?: string }
export interface HouseSeen { total: number; same: number; said: HouseSaid[] }
export type ViewingState = 'asked' | 'offered' | 'confirmed' | 'declined' | 'cancelled'
export interface HouseViewing {
  id: number; house: HousePin; thread_id: number; at: string; people: number; note?: string; state: ViewingState
  cancel_by?: string; cancel_note?: string; came?: string; asked?: boolean; feedback?: HouseSaid; who: PostFace; mine: boolean; agent?: string
}
export interface HouseAlertQuery {
  tab?: HouseDeal; biz_deal?: string; kinds?: string[]; min_price?: number; max_price?: number; beds?: number[]; furnish?: string
  pets?: boolean; cook?: boolean; short?: boolean; move_by?: string; video?: boolean; foreign_ok?: boolean; checked?: boolean; q?: string
}
export interface HouseAlert { id: number; plaza_id: number; city: string; query: HouseAlertQuery; name: string; seen_at: string; created_at: string; new: number }

export const WANT_KINDS: Record<WantDeal, readonly string[]> = { rent: HOUSE_RENT_KINDS, sale: HOUSE_SALE_KINDS }
export const WANT_REPORTS = ['fake', 'contact', 'banned', 'discrim', 'harass', 'other'] as const
export const SAID_ANSWERS = ['same', 'differs', 'fake', 'pay_first', 'missed'] as const
export const SAID_DIFFERS = ['older', 'size', 'furniture', 'price', 'other'] as const
export const SAID_MISSED = ['they', 'me', 'moved'] as const

const W = '/homes/wanted', C = '/customer/homes'
const enc = encodeURIComponent
const store = (bid: number) => `/merchant/branches/${bid}/homes`
const q = (o: Record<string, unknown>) => {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(o)) if (v !== undefined && v !== '' && v !== false && v !== 0) p.set(k, String(v === true ? 1 : v))
  const s = p.toString()
  return s ? '?' + s : ''
}

// 求租求购
export const houseWants = (plaza: number, deal = '', offset = 0, far = false) => get<HouseWantPage>(W + q({ plaza, deal, offset, far }))
export const houseWant = (code: string) => reading(wantReads, code, get<HouseWant>(`${W}/${enc(code)}`))
// what its page read of it, for the list kept meanwhile (HomesWanted.vue): answered now, or found and off it
export const wantReads = reads<HouseWant>()
export const wantsFresh = (list: HouseWant[], t: number) =>
  freshen(list, wantReads, t, ['answered'], w => w.phase !== 'open' || !!w.status && w.status !== 'published')
const made = <T>(r: T) => { wantReads.made(); return r }
const answering = new Map<string, string>()
export async function answerWant(code: string, home: string, body: string, bid = 0) {
  // one message however many times it is sent: the same words with the same
  // home keep their id until the server answers (review bea0966 F26b-19)
  const what = JSON.stringify([bid, code, home, body])
  const id = answering.get(what) ?? newKey()
  answering.set(what, id)
  const r = await post<{ id: number }>(bid ? `${store(bid)}/wanted/${enc(code)}/answer` : `${W}/${enc(code)}/answer`, { home, body, lang: locale.value, client_id: id })
  answering.delete(what)
  return r
}
export const reportWant = (code: string, reason: string, note: string) => post(`${W}/${enc(code)}/report`, { reason, note })
export const myWants = () => get<{ wants: HouseWant[] }>(`${C}/wants`).then(r => r.wants)
export const createWant = (w: HouseWantIn) => post<HouseWant>(`${C}/wants`, w).then(made)
export const editWant = (code: string, w: HouseWantIn) => put<HouseWant>(`${C}/wants/${enc(code)}`, w).then(made)
export const wantPhase = async (code: string, to: 'found' | 'renew' | 'delete') => {
  await post(`${C}/wants/${enc(code)}/phase`, { to })
  if (to === 'delete') wantReads.put(code, null)
}
export const wantFit = (code: string) => get<{ homes: HouseCard[] }>(`${C}/wants/${enc(code)}/fit`).then(r => r.homes)
export const wantsForHome = (code: string, bid = 0) =>
  get<{ wants: HouseWant[] }>(bid ? `${store(bid)}/one/${enc(code)}/wants` : `${C}/${enc(code)}/wants`).then(r => r.wants)

// 约看房, 看完问一句
export const askViewing = (code: string, at: string, people: number, note: string, clientId: string) =>
  post<{ id: number }>(`/homes/one/${enc(code)}/viewing`, { at, people, note, client_id: clientId })
export const myViewings = () => get<{ viewings: HouseViewing[] }>(`${C}/viewings`).then(r => r.viewings)
export const storeViewings = (bid: number, agent = 0) => get<{ viewings: HouseViewing[] }>(`${store(bid)}/viewings` + q({ agent })).then(r => r.viewings)
export const answerViewing = (id: number, what: ViewingDo, at?: string, note = '', bid = 0) =>
  post(bid ? `${store(bid)}/viewings/${id}` : `${C}/viewings/${id}`, { do: what, at, note })
export const sayViewing = (id: number, s: { answer: string; differs?: string[]; missed?: string; note?: string }) => post(`${C}/viewings/${id}/said`, s)
export const replySaid = (id: number, reply: string, bid = 0) => post(bid ? `${store(bid)}/viewings/${id}/reply` : `${C}/viewings/${id}/reply`, { reply })
export const viewingCame = (id: number, came: boolean, bid = 0) => post(bid ? `${store(bid)}/viewings/${id}/came` : `${C}/viewings/${id}/came`, { came })

// 有人说已经租出了, 还在租
export const sayGone = (code: string, what: 'done' | 'gone') => post(`/homes/one/${enc(code)}/gone`, { what })
export const keepCode = (code: string) => post<{ sent: boolean; dev_code?: string }>(`${C}/${enc(code)}/keep-code`, {})
export const keepHouse = (code: string, otp: string, bid = 0) => post(bid ? `${store(bid)}/one/${enc(code)}/keep` : `${C}/${enc(code)}/keep`, { code: otp })

// 找房提醒
export const houseAlerts = () => get<{ alerts: HouseAlert[] }>(`${C}/alerts`).then(r => r.alerts)
export const keepAlert = (plaza: number, query: HouseAlertQuery, name = '') => post<HouseAlert>(`${C}/alerts`, { plaza_id: plaza, query, name })
export const seeAlert = (id: number) => post(`${C}/alerts/${id}/seen`, {})
export const dropAlert = (id: number) => del(`${C}/alerts/${id}`)

// ---- words ----

export const wantBudget = (w: Pick<HouseWant, 'deal' | 'budget' | 'currency'>) =>
  t(w.deal === 'rent' ? 'fy.w.budget_rent' : 'fy.w.budget_sale', { p: houseMoney(w.budget, w.currency) })
export function wantShape(w: HouseWant): string {
  const parts = [w.kinds.length ? w.kinds.map(k => t('fy.kind.' + k)).join(' / ') : '', w.beds != null ? t('fy.w.beds', { n: w.beds }) : '',
    w.move_in ? t('fy.w.move', { d: new Date(w.move_in.slice(0, 10) + 'T12:00:00').toLocaleDateString(intlTag(), { month: 'short', day: 'numeric' }) }) : '',
    w.months ? t('fy.w.months', { n: w.months }) : '', w.people ? t('fy.w.people', { n: w.people }) : '', w.pets === 'yes' ? t('fy.w.pets') : '',
    w.furnish ? t('fy.furnish.' + w.furnish) : '', w.pay ? t('fy.wf.pay.' + w.pay) : '', w.foreign_name ? t('fy.w.foreign') : '']
  return parts.filter(Boolean).join(' · ')
}
export const daysAgo = (iso: string) => {
  const n = Math.floor((Date.now() - new Date(iso).getTime()) / 86400000)
  return n <= 0 ? t('fy.w.today') : t('fy.w.days_ago', { n })
}
export const whenText = (iso: string) => new Date(iso).toLocaleString(intlTag(), { month: 'short', day: 'numeric', weekday: 'short', hour: '2-digit', minute: '2-digit' })
// a datetime-local value an hour or more from now
export function localInput(d: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}
export const saidText = (s: HouseSaid) => s.answer === 'differs'
  ? t('fy.seen.differs', { d: (s.differs ?? []).map(d => t('fy.s.d.' + d)).join('、') }) : t('fy.s.' + s.answer)

export function moreError(e: unknown): string {
  if (!(e instanceof ApiError)) return homesError(e)
  const d = (e.details ?? {}) as Record<string, any>
  const when = (v: unknown) => v ? new Date(String(v)).toLocaleString(intlTag()) : ''
  switch (e.code) {
    case 'HOUSE_WANT_NOT_FOUND': return t('fy.we.gone')
    case 'HOUSE_WANT_ENDED': return t('fy.we.ended')
    case 'HOUSE_WANT_ONE': return t('fy.we.one')
    case 'HOUSE_WANT_NO_AGENTS': return t('fy.we.no_agents')
    case 'HOUSE_WANT_BUSY': return t('fy.we.busy')
    case 'HOUSE_WANT_DEAL': return t('fy.we.deal')
    case 'HOUSE_WANT_PLACE': return t('fy.we.place')
    case 'HOUSE_RENEW_EARLY': return t('fy.we.early')
    case 'HOUSE_VIEWING_OPEN': return t('fy.ve.open')
    case 'HOUSE_VIEWING_STOP': return t('fy.ve.stop', { day: when(d.until) })
    case 'HOUSE_VIEWING_ANSWERED': return t('fy.ve.answered')
    case 'HOUSE_VIEWING_PAST': return t('fy.ve.past')
    case 'HOUSE_VIEWING_NOT_YET': return t('fy.ve.not_yet')
    case 'HOUSE_VIEWING_NOT_FOUND': return t('fy.ve.gone')
    case 'HOUSE_SAID': return t('fy.ve.said')
    case 'HOUSE_ALERTS_FULL': return t('fy.al.full', { n: d.limit ?? 5 })
    case 'HOUSE_ALERT_NOT_FOUND': return t('fy.al.gone')
    case 'OTP_INVALID': return t('fy.g.bad_code')
    case 'DAILY_LIMIT':
      if (d.what === 'house_want_answers') return t('fy.we.daily', { n: d.limit ?? 10 })
      if (d.what === 'house_viewings') return t('fy.ve.open_max', { n: d.limit ?? 5 })
      break
  }
  return homesError(e)
}

extend({
  // 求租求购 (FY41–FY45)
  'fy.w.new': ['发求租求购', 'Post what you look for'],
  'fy.w.rent': ['求租', 'To rent'], 'fy.w.sale': ['求购', 'To buy'], 'fy.w.all': ['全部', 'All'],
  'fy.w.budget_rent': ['月租 {p} 以内', 'Up to {p} a month'], 'fy.w.budget_sale': ['总价 {p} 以内', 'Up to {p}'],
  'fy.w.places': ['想住：{p}', 'Where: {p}'], 'fy.w.beds': ['至少 {n} 室', '{n}+ bedrooms'], 'fy.w.move': ['{d} 入住', 'Move in {d}'],
  'fy.w.months': ['住 {n} 个月', '{n} months'], 'fy.w.people': ['{n} 个人', '{n} people'], 'fy.w.pets': ['有宠物', 'Has pets'],
  'fy.w.foreign': ['外国人名下', 'In a foreigner\'s name'], 'fy.w.today': ['今天发', 'Today'], 'fy.w.days_ago': ['{n} 天前发', '{n} days ago'],
  'fy.w.no_agents': ['不要中介联系', 'No agents, please'], 'fy.w.answer': ['我有合适的房', 'I have a home for this'],
  'fy.w.answered': ['你发过房源了', 'You sent a home'], 'fy.w.pick_h': ['选一套你在架的房源发过去', 'Pick one of your homes listed now'],
  'fy.w.pick_none': ['你现在没有在架的房源。先发一套，才能回应求租求购。', 'You have no home listed now. List one first.'],
  'fy.w.body_ph': ['说一句（可以不写）', 'A line (optional)'], 'fy.w.send': ['发过去', 'Send'],
  'fy.w.default_body': ['你好，看到你的求租求购，我这套可能合适，可以看看。', 'Hello, I saw what you look for: this home may suit you.'],
  'fy.w.none': ['这里还没有求租求购', 'No one is looking here yet'], 'fy.w.none_deal': ['还没有人{d}', 'No one wants {d} yet'],
  'fy.w.no_phone': ['求租求购不显示电话：房东和中介只能拿自己在架的房源来回应，你在会话里看房源再决定。', 'No numbers here: landlords and agents can only answer with a home they list, and you decide in the chat.'],
  'fy.w.mine': ['我的求租求购', 'What I look for'], 'fy.w.answers': ['{n} 人发了房源给你', '{n} sent you a home'],
  'fy.w.found': ['找到了', 'Found one'], 'fy.w.renew': ['续期 30 天', 'Renew for 30 days'], 'fy.w.delete': ['删除', 'Delete'], 'fy.w.edit': ['修改', 'Edit'],
  'fy.w.expires': ['{d} 到期', 'Ends {d}'], 'fy.w.ph.open': ['在找', 'Looking'], 'fy.w.ph.found': ['已找到', 'Found'], 'fy.w.ph.expired': ['已到期', 'Ended'],
  'fy.w.st.folded': ['被举报，平台在看', 'Reported, being looked at'], 'fy.w.st.removed': ['被平台拿掉了', 'Taken down'],
  'fy.w.fit_h': ['符合的房源', 'Homes that fit'], 'fy.w.fit_none': ['现在还没有符合的房源，有新的会告诉你', 'None fit yet: we will tell you of new ones'],
  'fy.w.found_confirm': ['找到了就下架这条，确定吗？', 'Found one? This takes it down.'], 'fy.w.del_confirm': ['删除这条求租求购？', 'Delete this?'],
  'fy.w.page': ['求租求购', 'Looking for a home'], 'fy.w.chats': ['看回应的会话', 'See the chats'], 'fy.w.sent': ['发过去了', 'Sent'],
  'fy.w.report': ['举报这条', 'Report this'], 'fy.wr.fake': ['假的，不是真的在找', 'Not real'], 'fy.wr.contact': ['写了电话或链接', 'Has a number or a link'],
  'fy.wr.banned': ['违禁内容', 'Not allowed'], 'fy.wr.discrim': ['有歧视', 'Discriminates'], 'fy.wr.harass': ['骚扰', 'Harassment'], 'fy.wr.other': ['其他', 'Other'],
  // the form
  'fy.wf.h_new': ['发求租求购', 'What you look for'], 'fy.wf.h_edit': ['修改求租求购', 'Edit what you look for'], 'fy.wf.deal': ['租还是买', 'Rent or buy'],
  'fy.wf.kinds': ['想要的（可不选）', 'Kind (optional)'], 'fy.wf.places': ['想住哪（1–3 个区或楼盘）', 'Where (1–3 areas or buildings)'],
  'fy.wf.place_ph': ['例如 Legazpi Village', 'e.g. Legazpi Village'], 'fy.wf.add_place': ['再加一个', 'Add one'],
  'fy.wf.budget_rent': ['月租最多', 'Rent a month, at most'], 'fy.wf.budget_sale': ['总价最多', 'Price, at most'],
  'fy.wf.beds': ['至少几室（可不写）', 'Bedrooms, at least (optional)'], 'fy.wf.move': ['什么时候住（可不写）', 'Move in (optional)'],
  'fy.wf.months': ['住多久（月）', 'How long (months)'], 'fy.wf.people': ['几个人', 'People'], 'fy.wf.pets': ['有宠物', 'Pets'],
  'fy.wf.furnish': ['家具', 'Furniture'], 'fy.wf.furnish_any': ['都行', 'Any'], 'fy.wf.foreign': ['外国人名下买', 'In a foreigner\'s name'],
  'fy.wf.pay': ['怎么付', 'How you pay'], 'fy.wf.pay.cash': ['全款', 'Cash'], 'fy.wf.pay.loan': ['贷款', 'A loan'], 'fy.wf.pay.any': ['还没定', 'Not sure'],
  'fy.wf.note': ['一句话（100 字以内）', 'A line (100 characters)'], 'fy.wf.note_ph': ['例如：一家三口，想长租一年', 'e.g. a family of three, for a year'],
  'fy.wf.agents': ['可以让中介联系我', 'Agents may contact me'], 'fy.wf.city': ['城市', 'City'],
  'fy.wf.rules': ['不写电话、链接，不写国籍、民族、宗教的要求。30 天到期，出租、出售各一条。', 'No numbers or links, nothing about nationality, race or faith. It ends in 30 days; one to rent and one to buy.'],
  'fy.wf.move_past': ['原来写的入住日期已经过了，需要的话重新选', 'The day you gave has passed: pick another if you need one'], 'fy.wf.save': ['发布', 'Post'], 'fy.wf.saved': ['已保存', 'Saved'], 'fy.wf.no_city': ['先在房屋频道选城市', 'Pick a city in Homes first'],
  // 找房提醒 (FY9)
  'fy.al.full': ['最多存 {n} 个找房提醒，先删掉一个', 'At most {n} searches: delete one first'], 'fy.al.gone': ['这个找房提醒不在了', 'That search is gone'],
  'fy.al.none': ['还没有找房提醒：在房屋频道筛好后点“有新房源提醒我”。', 'None yet: filter Homes, then tap “Tell me of new homes”.'],
  'fy.al.new': ['{n} 套新的', '{n} new'], 'fy.al.drop': ['删除', 'Delete'], 'fy.al.open': ['看看', 'See'],
  'fy.al.rule': ['每个提醒每天最多告诉你 3 次，晚上 10 点到早上 8 点不发。', 'Each tells you 3 times a day at most, never 10 pm to 8 am.'],
  // 约看房 (FY35)
  'fy.v.ask': ['约看房', 'Ask to view'], 'fy.v.h': ['约看房', 'Ask to view'], 'fy.v.at': ['什么时候', 'When'], 'fy.v.people': ['几个人', 'People'],
  'fy.v.note': ['留一句话（可以不写）', 'A line (optional)'], 'fy.v.send': ['发给对方', 'Send'], 'fy.v.times': ['对方写的看房时间：{t}', 'When they show it: {t}'],
  'fy.v.rule': ['对方确认后，会在会话里告诉你具体地址。到了先看房、见本人，签之前别付钱。', 'Once they confirm they give the address in the chat. See it and meet them first; pay nothing before you sign.'],
  'fy.v.mine.asked': ['你约了 {d} 看房，等对方确认', 'You asked to view on {d}; waiting for them'],
  'fy.v.mine.offered': ['对方提议改到 {d}，去会话里答复', 'They offered {d}: answer in the chat'],
  'fy.v.mine.confirmed': ['已约好 {d} 看房', 'Viewing on {d}'], 'fy.v.mine.how': ['看了吗？说一句房子和房源上一样不一样', 'Did you see it? Say whether it was as listed'],
  'fy.v.go_chat': ['去会话', 'Open the chat'],
  // 看完问一句 (FY37)
  'fy.s.h': ['看了吗？房子和房源上一样吗？', 'Did you see it? Was it as listed?'], 'fy.s.same': ['一样', 'As listed'], 'fy.s.differs': ['有点不一样', 'A bit different'],
  'fy.s.fake': ['根本不是这套，或房子不存在', 'Not this home, or no such home'], 'fy.s.pay_first': ['到了要我先付钱', 'They asked me to pay first'], 'fy.s.missed': ['没去成', 'It did not happen'],
  'fy.s.d.older': ['比照片旧', 'Older than the photos'], 'fy.s.d.size': ['面积不对', 'The size is wrong'], 'fy.s.d.furniture': ['家具不一样', 'Other furniture'],
  'fy.s.d.price': ['价钱不一样', 'Another price'], 'fy.s.d.other': ['其他', 'Something else'],
  'fy.s.m.they': ['对方没来', 'They did not come'], 'fy.s.m.me': ['我没去', 'I did not go'], 'fy.s.m.moved': ['改期了', 'We moved it'],
  'fy.s.note': ['能写一句（可以不写）', 'A line (optional)'], 'fy.s.send': ['提交', 'Send'], 'fy.s.done': ['谢谢，你的话会帮到后来的人', 'Thanks: it helps those who come after'],
  'fy.s.platform': ['这条会直接交给平台处理', 'This goes to the platform'],
  // 看过的人说 (FY40)
  'fy.seen.h': ['看过的人说', 'What visitors said'], 'fy.seen.sum': ['约看过的 {t} 人：{s} 人说和房源一样', '{t} visited: {s} said it is as listed'],
  'fy.seen.reply': ['发布人回复：{r}', 'The lister: {r}'],
  'fy.seen.differs': ['有点不一样：{d}', 'A bit different: {d}'],
  'fy.seen.note': ['标记不代表平台担保，签约前请自己看房、看产权证、见房东本人。', 'Marks are not a guarantee: see the home, the papers and the owner before you sign.'],
  'fy.missed': ['发布人最近爽约过', 'The lister missed viewings lately'],
  // 有人说已经租出了 (FY50)
  'fy.g.say': ['说已经租出了', 'Say it is rented'], 'fy.g.say_sale': ['说已经卖了', 'Say it is sold'], 'fy.g.h': ['这套怎么了？', 'What about it?'],
  'fy.g.done': ['已经租出或卖了', 'Rented or sold'], 'fy.g.gone': ['房子不存在', 'No such home'], 'fy.g.thanks': ['谢谢：3 个人这么说，房源就会挂提示', 'Thanks: when 3 say so, the home shows a warning'],
  'fy.g.said': ['你说过这套已经不在了', 'You said it is gone'], 'fy.g.bar': ['有人说这套可能已经租出或卖了，问之前先确认', 'People say it may be gone: check before you go'],
  'fy.g.bar_mine': ['有人说这套已经租出或卖了。还在的话点“{k}”，不点几天后会先收起来。', 'People say it is gone. Still there? Tap “{k}”, or it will be put away.'],
  'fy.g.keep_rent': ['还在租', 'Still for rent'], 'fy.g.keep_sale': ['还在卖', 'Still for sale'], 'fy.g.code_h': ['验证一下是你本人', 'Check it is you'],
  'fy.g.code_sent': ['验证码发到了你登录用的手机', 'A code was sent to your phone'], 'fy.g.code_ph': ['验证码', 'Code'], 'fy.g.send_code': ['发验证码', 'Send a code'],
  'fy.g.kept': ['好的，提示撤掉了', 'Done: the warning is gone'], 'fy.g.bad_code': ['验证码不对或过期了', 'The code is wrong or expired'], 'fy.g.ok': ['确定', 'OK'],
  // 来了没有, 回一句 (FY38)
  'fy.c.h': ['对方来了吗？', 'Did they come?'], 'fy.c.yes': ['来了', 'Yes'], 'fy.c.no': ['没来', 'No'], 'fy.c.done': ['记下了', 'Noted'],
  'fy.r.h': ['回一句说明（只能回一次）', 'Answer once'], 'fy.r.ph': ['例如：厨房上个月刚翻新过', 'e.g. the kitchen was redone last month'], 'fy.r.send': ['回复', 'Answer'],
  // 我的看房
  'fy.mv.title': ['我的看房', 'My viewings'], 'fy.mv.intro': ['你约的看房、别人约你的看房都在这里', 'Viewings you asked for, and those of your homes'],
  'fy.mv.none': ['还没有约看房', 'No viewings yet'], 'fy.mv.mine': ['我约的', 'I asked'], 'fy.mv.theirs': ['约我的', 'Of my homes'],
  'fy.mv.with': ['和 {who}', 'With {who}'], 'fy.mv.by': ['{who} 约你', '{who} asked you'], 'fy.mv.say': ['说一句', 'Say how it was'],
  'fy.mv.said': ['你说过：{a}', 'You said: {a}'], 'fy.mv.cancel_by': ['{who}取消了', 'Called off by {who}'], 'fy.mv.you': ['你', 'you'], 'fy.mv.they': ['对方', 'they'],
  'fy.mv.came.yes': ['对方来了', 'They came'], 'fy.mv.came.no': ['对方没来', 'They did not come'], 'fy.mv.st.asked': ['等确认', 'Waiting'],
  'fy.mv.st.offered': ['提议了新时间', 'New time offered'], 'fy.mv.st.confirmed': ['已约好', 'Confirmed'], 'fy.mv.st.declined': ['婉拒了', 'Declined'],
  'fy.mv.st.cancelled': ['已取消', 'Called off'], 'fy.mv.past': ['已过', 'Past'], 'fy.mv.agent': ['经纪人 {n}', 'Agent {n}'],
  // a home that fits wants (FY44)
  'fy.fit.n': ['附近有 {n} 条求租求购符合这套', '{n} people look for a home like this'], 'fy.fit.h': ['符合这套的求租求购', 'Who looks for a home like this'],
  'fy.fit.send': ['发这套过去', 'Send this home'],
  // 我的房源's two tabs, and the store's 看房 (FY35, FY44, FY50)
  'fy.mt.wants': ['我的求租求购', 'What I look for'], 'fy.mt.alerts': ['找房提醒', 'Saved searches'],
  'fy.sm.v.title': ['看房', 'Viewings'], 'fy.sm.v.intro': ['约看房在会话里的卡片上确认、改时间或婉拒；看完在这里记对方来了没有，回复看过的人说的话。', 'Viewings are confirmed, moved or declined on their card in the chat; here say whether they came, and answer what visitors said.'],
  'fy.sm.v.coming': ['要来的', 'Coming'], 'fy.sm.v.past': ['过去的', 'Past'], 'fy.sm.v.us': ['我们', 'we'],
  'fy.sm.said_gone': ['有人说已经租出或卖了', 'People say it is gone'], 'fy.sm.fits': ['找求租求购', 'Who wants this'],
  'fy.sm.fits_none': ['附近现在没有符合这套的求租求购', 'No one nearby looks for a home like this now'],
  // errors
  'fy.we.gone': ['这条求租求购不在了', 'This is gone'], 'fy.we.ended': ['已经找到或到期了', 'Found already, or ended'],
  'fy.we.one': ['你已经有一条在找的了，先改那条', 'You have one already: edit that one'], 'fy.we.no_agents': ['对方说了不要中介联系', 'They asked agents not to contact them'],
  'fy.we.busy': ['今天联系的人多，明天再来', 'Many answered today: come back tomorrow'], 'fy.we.deal': ['求租要拿出租的房源回，求购拿出售的', 'Answer one to rent with a home to rent, one to buy with one for sale'], 'fy.we.place': ['只能用同一个国家的房源回应', 'Answer with a home in the same country'],
  'fy.we.early': ['最后 3 天才能续期', 'Renew in its last 3 days'], 'fy.we.daily': ['今天回应求租求购的次数用完了（{n} 条）', 'That is all for today ({n})'],
  'fy.ve.open': ['这套房已经有一个约看房在等了', 'A viewing of this home is waiting already'], 'fy.ve.open_max': ['同时最多约 {n} 个看房', 'At most {n} viewings at a time'],
  'fy.ve.stop': ['最近约了看房没去，{day} 前不能再约', 'You missed viewings lately: ask again after {day}'], 'fy.ve.answered': ['这个约看房已经答复过了', 'This was answered already'],
  'fy.ve.past': ['时间已经过了', 'That time has passed'], 'fy.ve.not_yet': ['看房的时间过了才能说', 'Say after the viewing'],
  'fy.ve.gone': ['这个约看房不在了', 'That viewing is gone'], 'fy.ve.said': ['你已经说过了', 'You said already'],
})
