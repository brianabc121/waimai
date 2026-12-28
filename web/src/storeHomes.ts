// 房源 in a store's back office (docs/HOMES_DESIGN.md §11, FY51–FY57, 效果图
// 07): the store's homes by how they stand, listing one in a brand's name
// with who handles it, the numbers the country asks for, the conversations
// and the last 7 or 30 days. Texts are [zh, en] (fy.sm.); the other languages
// are in locales/. The menu's name and number are storeHomesNav.ts. Nothing
// here takes money: the prices, the agent's fee and a transfer's are only
// shown (§17.7).
import { ApiError, del, get, post, put } from './api'
import { extend, intlTag, t } from './i18n'
import { homesError, type HouseCard, type HouseCheckStatus, type HouseForm, type HouseIn, type HouseLicense, type SavedHouse } from './homes'
import type { DealView } from './jobs'
import type { HousePin } from './market'
import type { ModAction, PostFace } from './posts'
import type { PostPhoto } from './plaza'
import './storeHomesNav'

export interface HouseAgentRow { id: number; name: string; role: string; no?: string }
export interface HouseBrandRow { id: number; face: PostFace; no?: string }
export interface StoreHouseForm extends HouseForm {
  brands: HouseBrandRow[]; agents: HouseAgentRow[]; me: number; renders_max: number
  agent_no_name: string; staff_no_name: string; agent_no_required: boolean; agent_check_url: string
  presale_no_name: string; presale_no_required: boolean; presale_check_url: string; homes_only: boolean
}
// a store's: the brand, who handles it, a shop's deal and one not built yet's
export interface StoreHouseIn extends HouseIn {
  brand_id: number; agent_id: number; biz_deal: string; transfer_fee: number | null; frontage: boolean | null; food_ok: boolean | null
  handover: string; license_no: string; renders: PostPhoto[]
}
export interface HouseStats { views: number; favs: number; chats: number; reveals: number }
export interface StoreHouse extends HouseCard {
  status: string; flags: string[]; expires_at: string; agent_id: number; agent_name: string; week: HouseStats; unread: number; missing: string[]
  post_id?: number // its post in the feed, once sent there (FY29)
  check?: HouseCheckStatus // where its papers are (homesCheck.ts)
}
export interface StoreHouseList {
  homes: StoreHouse[]; more: boolean; tabs: Record<string, number>; agents: HouseAgentRow[]; brands: HouseBrandRow[]
  limits: { live: number; live_max: number; today: number; today_max: number }
}
export interface StoreHouseStats {
  days: number; total: HouseStats
  by_agent: (HouseStats & { id: number; name: string; homes: number })[]
  // status, phase: how it stands now (one that ran out: expired)
  by_home: (HouseStats & { code: string; title: string; agent: string; status: string; phase: string })[]
}
export interface StoreHouseLicenses { brands: HouseBrandRow[]; agents: HouseAgentRow[]; agent_no_name: string; staff_no_name: string; required: boolean; check_url: string }
export interface StoreHouseTalk {
  id: number; house: HousePin; agent: string; customer: PostFace; last_text: string; last_sender: string; last_at: string
  unread: number; marked: boolean; open: boolean; blocked: boolean
}
export interface StoreHouseTalkView extends DealView { house: HousePin; customer: PostFace; agent: string }

export const STORE_HOUSE_TABS = ['live', 'talking', 'done', 'pending', 'ended', 'all'] as const
export const HOUSE_MISSING = ['video', 'photos', 'assoc', 'move_in', 'plans'] as const

const b = (bid: number) => `/merchant/branches/${bid}/homes`
const one = (bid: number, code: string) => `${b(bid)}/one/${encodeURIComponent(code)}`
export const storeHomeForm = (bid: number) => get<StoreHouseForm>(b(bid) + '/form')
export const storeHomes = (bid: number, a: { tab: string; agent?: number; q?: string; offset?: number }) => {
  const q = new URLSearchParams({ tab: a.tab })
  if (a.agent) q.set('agent', String(a.agent))
  if (a.q) q.set('q', a.q)
  if (a.offset) q.set('offset', String(a.offset))
  return get<StoreHouseList>(`${b(bid)}?${q}`)
}
export const createStoreHome = (bid: number, h: StoreHouseIn, key: string) => post<SavedHouse>(b(bid), h, { 'Idempotency-Key': key })
export const storeHome = (bid: number, code: string) => get<StoreHouseIn>(one(bid, code))
export const editStoreHome = (bid: number, code: string, h: StoreHouseIn) => put<SavedHouse>(one(bid, code), h)
export const deleteStoreHome = (bid: number, code: string) => del(one(bid, code))
// 同时发到动态 (FY29): as the brand's post of the day, once a home
export const storeHomeToFeed = (bid: number, code: string, words = '') => post<{ post_id: number; status: string }>(one(bid, code) + '/feed', { words })
export const storeHomePhase = (bid: number, code: string, phase: 'open' | 'talking' | 'done' | 'off' | 'renew') => post(one(bid, code) + '/phase', { phase })
export const bulkStoreHomes = (bid: number, codes: string[], action: 'renew' | 'off') =>
  post<{ done: string[]; failed: Record<string, string> }>(b(bid) + '/bulk', { codes, action })
export const storeHomeStats = (bid: number, days: number) => get<StoreHouseStats>(`${b(bid)}/stats?days=${days}`)
export const storeHomeLicenses = (bid: number) => get<StoreHouseLicenses>(b(bid) + '/licenses')
export const saveStoreHomeLicense = (bid: number, x: { brand_id?: number; user_id?: number; number: string }) => put(b(bid) + '/licenses', x)
export const storeHomeActions = (bid: number) => get<{ actions: ModAction[] }>(b(bid) + '/actions')
export const storeHomeAppeal = (bid: number, id: number, text: string) => post(`${b(bid)}/actions/${id}/appeal`, { text })
export const storeHomeTalks = (bid: number, a: { code?: string; agent?: number } = {}) => {
  const q = new URLSearchParams()
  if (a.code) q.set('code', a.code)
  if (a.agent) q.set('agent', String(a.agent))
  return get<{ talks: StoreHouseTalk[] }>(`${b(bid)}/talks${q.size ? '?' + q : ''}`).then(r => r.talks)
}
export const storeHomeTalk = (bid: number, id: number) => get<StoreHouseTalkView>(`${b(bid)}/talks/${id}`)
export const storeTalkSide = (bid: number, id: number) => ({ base: `${b(bid)}/talks/${id}` })
export const markStoreHomeTalk = (bid: number, id: number, unread: boolean) => put(`${b(bid)}/talks/${id}/mark`, { unread })
export const readAllStoreHomeTalks = (bid: number) => post<{ read: number }>(`${b(bid)}/talks/read-all`, {})

// the platform stopped the store listing (FY68): until when, or for ever
export const offUntil = (iso?: string) => !iso ? '' : new Date(iso).getFullYear() >= 9000 ? t('fy.e.stopped_forever')
  : t('fy.e.stopped', { day: new Date(iso).toLocaleDateString(intlTag()) })

export function storeHomesError(e: unknown): string {
  if (!(e instanceof ApiError)) return homesError(e)
  const d = (e.details ?? {}) as Record<string, any>
  switch (e.code) {
    case 'STORE_SUSPENDED': return t('fy.sm.e.suspended')
    case 'HOUSE_STORE_OFF': return d.forever ? t('fy.sm.e.off_forever') : t('fy.sm.e.off', { day: d.until ? new Date(String(d.until)).toLocaleDateString(intlTag()) : '' })
    case 'HOUSE_STORE_COUNTRY': return t('fy.sm.e.country')
    case 'HOUSE_AGENT': return t('fy.sm.e.agent')
    case 'HOUSE_AGENT_NO': return t('fy.sm.e.agent_no', { name: d.name || t('fy.sm.lic') })
    case 'HOUSE_STAFF_NO': return t('fy.sm.e.staff_no', { name: d.name || t('fy.sm.lic') })
    case 'HOUSE_PRESALE_NO': return t('fy.sm.e.presale_no', { name: d.name || t('fy.n.presale_no') })
    case 'BRAND_UNKNOWN': return t('fy.sm.e.brand')
    case 'HOUSE_TOO_MANY': return t('fy.sm.e.too_many', { n: d.max ?? 200 })
    case 'DAILY_LIMIT': if (d.what === 'store_homes' || d.what === 'homes') return t('fy.sm.e.daily', { n: d.limit ?? 30 }); break
  }
  return homesError(e)
}
// a license number, or "没填"
export const noOrNone = (n?: string) => n || t('fy.sm.lic_none')
export const licenseOf = (name: string, n: string): HouseLicense => ({ name, number: n })

extend({
  'fy.sm.title': ['房源', 'Homes'],
  'fy.sm.new': ['发布房源', 'List a home'],
  'fy.sm.import': ['批量导入', 'Import'], 'fy.sm.export': ['导出 Excel', 'Export to Excel'], 'fy.sm.copy': ['复制一套', 'Copy'],
  'fy.sm.copied': ['复制了“{t}”：照片和户型图留着，视频没带过来。改成另一套的楼层、面积、价钱再发布。', 'Copied “{t}”: the photos and plans are kept, not the videos. Make it the other home (floor, size, price), then list it.'],
  'fy.sm.list_h': ['房源列表', 'Homes'], 'fy.sm.list_hint': ['一行一套，“缺什么”提醒补全', 'One a row; “Missing” says what to add'],
  'fy.sm.tab.live': ['在租在售', 'Up'], 'fy.sm.tab.talking': ['有人在谈', 'Under offer'], 'fy.sm.tab.done': ['已租出已卖', 'Rented or sold'],
  'fy.sm.tab.pending': ['审核中', 'In review'], 'fy.sm.tab.ended': ['已过期下架', 'Ended'], 'fy.sm.tab.all': ['全部', 'All'],
  'fy.sm.col.home': ['房源', 'Home'], 'fy.sm.col.agent': ['经纪人', 'Agent'], 'fy.sm.col.status': ['状态', 'Status'], 'fy.sm.col.days': ['发布', 'Listed'],
  'fy.sm.col.week': ['这周 看 / 藏 / 聊 / 电话', 'This week views / saves / chats / numbers'], 'fy.sm.col.missing': ['缺什么', 'Missing'],
  'fy.sm.days': ['{n} 天', '{n}d'], 'fy.sm.today': ['今天', 'Today'], 'fy.sm.ends': ['{d} 到期', 'Ends {d}'],
  'fy.sm.all_agents': ['所有经纪人', 'All agents'], 'fy.sm.search': ['搜标题、楼盘', 'Search titles, buildings'],
  'fy.sm.miss.video': ['没视频', 'No video'], 'fy.sm.miss.photos': ['照片少于 8 张', 'Under 8 photos'], 'fy.sm.miss.assoc': ['没写物业费', 'No dues given'],
  'fy.sm.miss.move_in': ['没写入住日期', 'No move-in date'], 'fy.sm.miss.plans': ['没户型图', 'No floor plan'], 'fy.sm.miss.none': ['齐了', 'Complete'],
  'fy.sm.bulk_renew': ['批量续期', 'Renew'], 'fy.sm.bulk_off': ['批量下架', 'Take off'], 'fy.sm.picked': ['选了 {n} 套', '{n} picked'],
  'fy.sm.bulk_some': ['{done} 套已处理，{n} 套没成：{why}', '{done} done, {n} not: {why}'],
  'fy.sm.bulk_done': ['{n} 套已处理', '{n} done'],
  'fy.sm.off_q': ['下架后不能再上架，确定吗？', 'Taken off, they cannot be put back up. Sure?'],
  'fy.sm.feed_q': ['发到广场动态？算店铺今天的一条广场动态，只能发一次。', 'Post it in the plaza feed? It counts as the store’s plaza post of the day, once a home.'],
  'fy.sm.unfed': ['房源存好了，但这次没发到动态，可以在列表里点“发到动态”再试', 'The home is saved but did not go to the feed; tap “Post in the feed” in the list to try again'],
  'fy.sm.edit': ['改', 'Edit'], 'fy.sm.view': ['看', 'View'], 'fy.sm.more': ['更多', 'More'], 'fy.sm.none': ['还没有房源，发第一套吧', 'No homes yet. List the first one'],
  'fy.sm.none_tab': ['这里没有房源', 'Nothing here'], 'fy.sm.limits': ['在架 {live}/{max} 套 · 今天发了 {today}/{day} 套', '{live}/{max} up · {today}/{day} listed today'],
  'fy.sm.unread': ['{n} 条没读', '{n} unread'],
  'fy.sm.stopped': ['平台停了本店发房源', 'The platform stopped this store listing homes'],
  // the side panels: numbers and licenses (FY56, FY57)
  'fy.sm.lic_h': ['执照号', 'License numbers'], 'fy.sm.lic_hint': ['显示在房源和店铺页上', 'Shown on your homes and your page'],
  'fy.sm.lic': ['执照号', 'License number'], 'fy.sm.lic_store': ['门店', 'Store'], 'fy.sm.lic_none': ['没填', 'Not given'],
  'fy.sm.lic_note': ['平台对照官方公开名单核对，旁边有“怎么核对”的链接；国家要求中介填号时，没填的发不了房源。', 'We check them against the official public list, with a “How to check” link beside them; where the country asks agents for numbers, a home cannot be listed without them.'],
  'fy.sm.lic_edit': ['改', 'Edit'], 'fy.sm.lic_save': ['保存', 'Save'], 'fy.sm.lic_saved': ['已保存', 'Saved'], 'fy.sm.lic_ph': ['例如 0012345', 'e.g. 0012345'],
  'fy.sm.lic_check': ['去官方查询页', 'Official lookup'],
  'fy.sm.stats_h': ['这 {n} 天', 'The last {n} days'], 'fy.sm.stats_hint': ['发布免费；推广自愿，推广的位置都标着“广告”', 'Listing is free. Promotion is your choice, and every promoted spot says “Ad”'],
  'fy.sm.st.views': ['看过', 'Views'], 'fy.sm.st.favs': ['收藏', 'Saves'], 'fy.sm.st.chats': ['聊一聊', 'Chats'], 'fy.sm.st.reveals': ['看电话', 'Numbers'],
  'fy.sm.st.homes': ['房源', 'Homes'], 'fy.sm.st.by_agent': ['按经纪人', 'By agent'], 'fy.sm.st.by_home': ['按房源', 'By home'],
  'fy.sm.st.d7': ['7 天', '7 days'], 'fy.sm.st.d30': ['30 天', '30 days'], 'fy.sm.st.none': ['还没有数据', 'No numbers yet'],
  // the platform's decisions (FY68)
  'fy.sm.act_h': ['平台的处理', 'The platform\'s decisions'], 'fy.sm.act.house': ['拿掉了房源', 'Took a home down'],
  'fy.sm.act.deal': ['拿掉了会话里的消息', 'Took a message down'],
  // the form (FY54, FY58, FY17)
  'fy.sm.f.title_new': ['发布房源', 'List a home'], 'fy.sm.f.title_edit': ['改房源', 'Edit the home'],
  'fy.sm.f.brand': ['用哪个品牌的名义', 'In the name of'], 'fy.sm.f.agent': ['负责的经纪人', 'Handled by'],
  'fy.sm.f.agent_hint': ['房源上显示他的名字和执照号，会话推给他', 'The home shows their name and number; its conversations go to them'],
  'fy.sm.f.role': ['发布人身份', 'Listed as'], 'fy.sm.f.biz': ['商铺写字楼', 'Shop or office'], 'fy.sm.f.biz_deal': ['怎么交易', 'Deal'],
  'fy.sm.f.transfer_fee': ['转让费', 'Handover fee'], 'fy.sm.f.transfer_hint': ['要上传原租约，先审', 'Upload the lease; it is reviewed first'],
  'fy.sm.f.frontage': ['临街', 'On the street'], 'fy.sm.f.food': ['能做餐饮', 'Food allowed'], 'fy.sm.f.handover': ['交房年月', 'Handover month'],
  'fy.sm.f.license': ['预售许可号', 'License to sell'], 'fy.sm.f.license_hint': ['只能门店发，平台核对后才出现', 'Stores only; shown once we check it'],
  'fy.sm.f.renders': ['效果图（最多 {n} 张）', 'Renderings (up to {n})'], 'fy.sm.f.add_render': ['加效果图', 'Add'],
  'fy.sm.f.agent_fee': ['中介费', 'Agent fee'],
  'fy.sm.f.fee.none': ['不收', 'None'], 'fy.sm.f.fee.months': ['按月租', 'Months of rent'], 'fy.sm.f.fee.amount': ['一口价', 'A sum'], 'fy.sm.f.fee.other': ['其他', 'Other'],
  'fy.sm.f.fee_months': ['几个月', 'Months'], 'fy.sm.f.fee_note': ['写清楚', 'Say how'],
  'fy.sm.f.section_who': ['谁发的', 'Who lists it'],
  'fy.sm.f.held': ['本店刚开始发的几套、期房、转让和比附近低一半的，平台看过才上线，一般 2 小时内。', 'The store\'s first few, homes not built yet, handovers and ones at half the price near are checked before they go up, usually within 2 hours.'],
  'fy.sm.f.saved_review': ['已提交，平台看过就上线', 'Sent: it goes up once we have looked'], 'fy.sm.f.saved': ['已发布', 'Listed'],
  // talks (FY54)
  'fy.sm.t.title': ['房源会话', 'Conversations'], 'fy.sm.t.none': ['还没有人来聊', 'Nobody has asked yet'], 'fy.sm.t.pick': ['选一个会话', 'Pick a conversation'],
  'fy.sm.t.agent': ['经纪人 {n}', 'Agent {n}'], 'fy.sm.t.closed': ['已结束', 'Ended'], 'fy.sm.t.blocked': ['已拉黑', 'Blocked'],
  'fy.sm.t.read_all': ['全部标为已读', 'Mark all read'], 'fy.sm.t.read_all_q': ['把本店所有房源会话标为已读？', 'Mark all the store\'s conversations of homes read?'],
  'fy.sm.t.read_n': ['{n} 个已读', '{n} read'], 'fy.sm.t.mark_unread': ['标为未读', 'Mark unread'], 'fy.sm.t.mark_read': ['标为已读', 'Mark read'],
  'fy.sm.t.open_home': ['看房源', 'See the home'], 'fy.sm.t.all_homes': ['所有房源', 'All homes'],
  // errors
  'fy.sm.e.suspended': ['店铺停用了，不能发房源', 'The store is suspended: it lists no homes'],
  'fy.sm.e.off': ['平台停了本店发房源，到 {day}', 'The platform stopped this store listing homes until {day}'],
  'fy.sm.e.off_forever': ['平台永久停了本店发房源', 'The platform stopped this store listing homes for good'],
  'fy.sm.e.country': ['只能发门店所在国家的房子', 'A store lists homes in its own country'],
  'fy.sm.e.agent': ['负责的经纪人要是本店在职的员工', 'Who handles it works at the store'],
  'fy.sm.e.agent_no': ['先填门店的{name}', 'Put the store\'s {name} first'],
  'fy.sm.e.staff_no': ['先填负责的经纪人自己的{name}', 'Put the {name} of who handles it first'],
  'fy.sm.e.presale_no': ['期房要填{name}', 'A home not built yet needs its {name}'],
  'fy.sm.e.brand': ['没有这个品牌', 'No such brand'],
  'fy.sm.e.too_many': ['每家店同时最多 {n} 套', 'A store has {n} up at most'],
  'fy.sm.e.daily': ['每家店每天最多发 {n} 套', 'A store lists {n} a day at most'],
})
