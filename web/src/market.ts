// 二手闲置 (docs/SECONDHAND_JOBS_DESIGN.md §6): what the channel's pages read
// and send, the conversation of a listing, and their texts. Texts are [zh, en];
// the other languages are in locales/. The prefix is xz. (mk. was taken).
import { ApiError, del, get, newKey, post, put } from './api'
import { dealMark } from './dealMark'
import { extend, intlTag, locale, money, t } from './i18n'
import './im/msgs' // "已撤回"
import type { PostFace } from './posts'
import type { DealMessage, DealView } from './jobs'
import type { ListingAd } from './tgAd'

export interface ListingPhoto { url: string; w: number; h: number }
export interface ListingCard {
  id: number; title: string; category: string; condition: string; price: number; currency: string; free: boolean; haggle: boolean
  deliver: boolean; cover?: ListingPhoto; photos: number; area: string; distance_km?: number; phase: string; leaving_on?: string
  seller: PostFace; at: string; wants: number
  // an ad: the seller's own 推一推 (docs/LISTING_ADS_DESIGN.md TG69)
  ad?: ListingAd
}
export interface SellerCard extends PostFace {
  real: boolean; joined_at: string; selling: number; sold: number; reply_mins?: number; leaving_on?: string
  // what buyers said (§6.7)
  reviews: number; good: number; recent: ReviewLine[]
}
export type Rating = 'good' | 'ok' | 'bad'
export interface ReviewLine { id: number; rating: Rating; body: string; at: string; title?: string; from?: PostFace }
export interface DealReview { can: boolean; until?: string; mine?: ReviewLine; theirs?: ReviewLine }
export interface BuyerRecord { bought: number; good: number; ok: number; bad: number }
export interface MeetSpot { id: number; name: string; address: string; slug: string; lat: number; lng: number; km?: number }
export interface ListingDraft { category: string; title: string; condition: string; body: string }
export interface ListingDetail extends ListingCard {
  photo_list: ListingPhoto[]; body: string; lang: string; deliver_note?: string; lat: number; lng: number
  updated_at: string; expires_at: string; seller_card: SellerCard; mine: boolean; wanted: boolean
  status?: string; flags?: string[]; views?: number; deals?: number; thread_id?: number; market: string; sold_to_you?: boolean
  // where to meet, what it cost new, the month it was bought (docs/LISTING_ADS_DESIGN.md TG84)
  meet_note?: string; orig_price?: number; bought_on?: string
}
// next: where the next page starts (an ad from further down makes a page longer, TG66)
export interface ListingPage { listings: ListingCard[]; more: boolean; cats: string[]; market: string; next?: number }
export interface MarketHome { on: boolean; market: string; count: number; free: number; covers: ListingPhoto[] }
export interface MarketForm {
  categories: string[]; conditions: string[]; currency: string; country: string; market: string
  need: string[]; age_min: number; phone_prefix?: string; stopped_until?: string; level: string
  live: number; live_max: number; today: number; today_max: number; held: boolean; fill?: boolean
}
export interface ListingIn {
  category: string; title: string; body: string; lang?: string; condition: string; price: number; free: boolean; haggle: boolean
  deliver: boolean; deliver_note: string; leaving_on: string; photos: ListingPhoto[]; lat: number; lng: number; area: string
  meet_note?: string; orig_price?: number; bought_on?: string
}
export interface SavedListing { id: number; status: string; flags: string[] }
export interface MyListing extends ListingCard { status: string; flags: string[]; views: number; deals: number; unread: number; expires_at: string }
export interface ListingPin { id: number; title: string; price: number; currency: string; free: boolean; phase: string; cover?: ListingPhoto; gone?: boolean; sold_to_me?: boolean }
// a conversation of a home is one of these too (docs/HOMES_DESIGN.md FY33): kind house, house its pin
export interface HousePin { code: string; deal: 'rent' | 'sale' | 'biz'; kind: string; title: string; price: number; currency: string; phase: string; cover?: ListingPhoto; gone?: boolean }
export interface ListingDealView extends DealView { side: 'buyer' | 'seller'; listing: ListingPin; house?: HousePin; other: PostFace; review?: DealReview; buyer?: BuyerRecord }
export interface DealRow {
  id: number; side: 'buyer' | 'seller'; listing: ListingPin; kind?: 'listing' | 'house'; house?: HousePin; other: PostFace; last_text: string; last_sender: string; last_at: string
  unread: number; open: boolean; blocked: boolean
}
export interface MeetCard { at: string; place: string; state: 'asked' | 'ok' | 'no' | 'replaced'; by: string; reminded?: boolean; spot?: MeetSpot }
export type { DealMessage }

export const LISTING_TABS = ['near', 'new', 'free'] as const
export const MY_TABS = ['selling', 'reserved', 'sold', 'off'] as const
export const LISTING_KMS = [1, 3, 5, 10, 0] as const
export const LISTING_REPORT_REASONS = ['banned', 'fake', 'untrue', 'sold', 'scam', 'harass', 'other'] as const
export const LISTING_DEAL_REPORT_REASONS = ['scam', 'harass', 'sexual', 'privacy', 'video', 'other'] as const
export const REVIEW_REPORT_REASONS = ['untrue', 'harass', 'privacy', 'other'] as const
export const RATINGS: Rating[] = ['good', 'ok', 'bad']
export const LISTING_PHOTOS_MAX = 9

function query(a: Record<string, unknown>): string {
  const p = new URLSearchParams()
  for (const [k, v] of Object.entries(a)) if (v !== undefined && v !== null && v !== '' && v !== false) p.set(k, v === true ? '1' : String(v))
  const s = p.toString()
  return s ? '?' + s : ''
}

// ---- anyone ----
export interface ListingAsk {
  lat?: number; lng?: number; cat?: string; q?: string; tab?: string; condition?: string; min_price?: number; max_price?: number
  km?: number; deliver?: boolean; leaving?: boolean; offset?: number
  // the plaza's city (docs/PLAZA_RADIUS_DESIGN.md §6.5); far: past its circle
  plaza?: number; far?: 1
  // ads by 附近 in the city (docs/LISTING_ADS_DESIGN.md TG63), and the ads of the pages before (TG67)
  ads?: 1; seen?: string
}
export const marketHome = (lat?: number, lng?: number, country?: string) => get<MarketHome>('/market/home' + query({ lat, lng, country }))
export const listings = (a: ListingAsk) => get<ListingPage>('/market/listings' + query({ ...a }))
export const listingDetail = (id: number, lat?: number, lng?: number) => get<ListingDetail>(`/market/listings/${id}` + query({ lat, lng }))
export const reportListing = (id: number, reason: string, note: string) => post(`/market/listings/${id}/report`, { reason, note })
export const personListings = (handle: string, lat?: number, lng?: number) =>
  get<{ listings: ListingCard[] }>(`/people/${encodeURIComponent(handle)}/listings` + query({ lat, lng }))

// ---- the seller ----
const C = '/customer/market'
export const marketForm = (lat?: number, lng?: number) => get<MarketForm>(C + '/form' + query({ lat, lng }))
export const myListings = (tab: string) => get<{ listings: MyListing[] }>(`${C}/listings?tab=${tab}`)
export const createListing = (l: ListingIn, key = newKey()) => post<SavedListing>(C + '/listings', l, { 'Idempotency-Key': key })
export const myListing = (id: number) => get<ListingIn>(`${C}/listings/${id}`)
export const editListing = (id: number, l: ListingIn) => put<SavedListing>(`${C}/listings/${id}`, l)
export const deleteListing = (id: number) => del(`${C}/listings/${id}`)
export const setPhase = (id: number, phase: string, soldTo = 0) => post(`${C}/listings/${id}/phase`, { phase, sold_to_thread: soldTo }, { 'Idempotency-Key': newKey() })
export const renewListing = (id: number) => post(`${C}/listings/${id}/renew`, undefined, { 'Idempotency-Key': newKey() })
export const listingDeals = (id: number) => get<{ deals: DealRow[] }>(`${C}/listings/${id}/deals`)
export const takeAllOff = () => post<{ n: number }>(C + '/take-all-off', undefined, { 'Idempotency-Key': newKey() })
export const wantListing = (id: number, on: boolean) => put<{ wanted: boolean; wants: number }>(`/market/listings/${id}/want`, { on })
export const myWants = (lat?: number, lng?: number) => get<{ listings: ListingCard[] }>(C + '/wants' + query({ lat, lng }))

// ---- the conversations ----
const D = '/customer/deals'
export const startDeal = (id: number, body: string, clientId: string, lang = '') =>
  post<{ id: number; tips: string[] }>(`/market/listings/${id}/deal`, { body, client_id: clientId, lang }, { 'Idempotency-Key': newKey() })
export const myDeals = () => get<{ deals: DealRow[] }>(D)
export const listingDeal = (id: number, before = 0) => get<ListingDealView>(`${D}/${id}` + query({ before: before || undefined }))
export const dealSide = (id: number) => ({ base: `${D}/${id}` })
export const sendDealPhoto = (id: number, photo: ListingPhoto, clientId: string) =>
  post<{ id: number; tips: string[] }>(`${D}/${id}/photo`, { photo, client_id: clientId }, { 'Idempotency-Key': newKey() })
export const proposeMeet = (id: number, at: string, place: string, clientId: string, spot = 0) =>
  post<{ id: number; tips: string[] }>(`${D}/${id}/meet`, { at, place, client_id: clientId, spot }, { 'Idempotency-Key': newKey() })
// the stores near the listing that are a place to meet (§6.5)
export const meetSpots = (id: number) => get<{ spots: MeetSpot[] }>(`${D}/${id}/meet-spots`)
export const reviewDeal = (id: number, rating: Rating, body: string) => post<DealReview>(`${D}/${id}/review`, { rating, body }, { 'Idempotency-Key': newKey() })
export const reportReview = (id: number, reason: string, note: string) => post(`/market/reviews/${id}/report`, { reason, note })
// 帮我填 (§6.3): a draft from the first picture
export const fillListing = (photo: string) => post<ListingDraft>(C + '/fill', { photo, lang: locale.value })
export const replyMeet = (id: number, msg: number, ok: boolean) => post(`${D}/${id}/meet/${msg}`, { ok }, { 'Idempotency-Key': newKey() })

// ---- words ----
export const catName = (c: string) => t('xz.cat.' + c)
export const condName = (c: string) => t('xz.cond.' + c)
export const phaseName = (p: string) => t('xz.ph.' + p)
export const priceText = (l: { free: boolean; price: number; currency: string }) => l.free ? t('xz.free') : money(l.price, l.currency)
export const kmText = (km?: number) => km === undefined ? '' : `${km.toFixed(1)} km`
export const dayText = (day: string) => new Date(day + 'T12:00:00').toLocaleDateString(intlTag(), { month: 'short', day: 'numeric' })
export const leavingText = (day: string) => t('xz.leaving_on', { day: dayText(day) })
// sinceText: "注册 8 个月"
export function sinceText(iso: string): string {
  const days = Math.max(0, Math.floor((Date.now() - new Date(iso).getTime()) / 86400000))
  if (days >= 365) return t('xz.joined', { time: t('jb.years', { n: Math.floor(days / 365) }) })
  if (days >= 30) return t('xz.joined', { time: t('jb.months', { n: Math.floor(days / 30) }) })
  return t('xz.joined', { time: t('jb.days', { n: Math.max(1, days) }) })
}
export function replyText(mins?: number): string {
  if (mins === undefined) return ''
  if (mins < 60) return t('xz.reply_mins', { n: Math.max(1, mins) })
  return t('xz.reply_hours', { n: Math.round(mins / 60) })
}
// dealLast: the last line of a conversation in a list ("[photo]" is a picture)
// The server writes "[kind]" for a message that is not words; only those kinds
// are markers. Anything else in brackets ("[OK]") is what someone wrote (F11b-15).
// (which they are: dealMark.ts)
export function dealLast(text: string): string {
  switch (dealMark(text)) {
    case 'photo': return t('dl.photo')
    case 'video': return t('dl.video')
    case 'meet': return t('dl.meet')
    case 'viewing': return t('dl.viewing')
    case 'recalled': return t('ix.recalled_tag')
    case 'quiet': return ''
    default: return text
  }
}
// the cover keeps its shape, at most 4:5 tall
export const coverRatio = (p?: ListingPhoto) => p && p.w && p.h ? Math.max(p.w / p.h, 0.8) : 1

// marketError says plainly what stopped it
export function marketError(e: unknown): string {
  if (!(e instanceof ApiError)) return (e as Error)?.message ?? String(e)
  const d = (e.details ?? {}) as Record<string, any>
  switch (e.code) {
    case 'LISTING_BANNED': return t('xz.e.banned', { n: d.kind ?? 0, words: (d.words ?? []).join('、') })
    case 'LISTING_REPEAT': return t('xz.e.repeat')
    case 'LISTING_ENDED': return t('xz.e.ended')
    case 'LISTING_FOLDED': return t('xz.e.folded')
    case 'LISTING_NOT_FOUND': case 'NOT_FOUND': case 'DEAL_NOT_FOUND': return t('xz.e.gone')
    case 'MARKET_NO_PLACE': return t('xz.e.no_place')
    case 'MARKET_OFF': return t('xz.e.off')
    case 'MARKET_VIEW_ONLY': return t('xz.e.view')
    case 'MARKET_PHONE': return t('xz.e.phone', { prefix: String(d.prefix ?? '') })
    case 'MARKET_STOPPED': return d.forever ? t('xz.e.stopped_forever') : t('xz.e.stopped', { day: d.until ? new Date(d.until).toLocaleDateString(intlTag()) : '' })
    case 'NEED_ORDER': return t('xz.e.need_order')
    case 'DEAL_PAUSED': return t('xz.e.paused')
    case 'MEET_ANSWERED': return t('xz.e.meet_answered')
    case 'MEET_SPOT_NO_PLACE': return t('xz.e.meet_spot_place')
    case 'REVIEW_CLOSED': return t('xz.e.review_closed')
    case 'REVIEWED': return t('xz.e.reviewed')
    case 'AI_FILL_OFF': case 'AI_FILL_FAILED': case 'AI_WRITE_FAILED': return t('xz.e.fill_off')
    case 'AI_FILL_LIMIT': return t('xz.e.fill_limit')
    case 'AI_FILL_UNSURE': return t('xz.e.fill_unsure')
    case 'MEET_PAST': return t('xz.e.meet_past')
    case 'TOO_EARLY': return t('xz.e.too_early')
    case 'DAILY_LIMIT': return t(d.what === 'listings_live' ? 'xz.e.live' : d.what === 'deals' ? 'xz.e.deals' : d.what === 'reports' ? 'jb.e.reports' : 'xz.e.today', { n: d.limit ?? 0 })
    case 'CONTACT_FOUND': return t('xz.e.contact', { found: String(d.found ?? '') })
    case 'LINK_BLOCKED': return t('dl.e.link')
    case 'TOO_SOON': return t('dl.e.soon')
    case 'WORDS_BLOCKED': case 'BLOCKED_WORDS': return t('jb.e.words')
    case 'DEAL_CLOSED': return t('dl.e.closed')
    case 'DEAL_BLOCKED': return t('dl.e.blocked')
    case 'DEAL_YOU_BLOCKED': return t('dl.e.you_blocked')
    case 'COMMUNITY_OFF': case 'MUTED': return t('xz.e.muted')
    case 'COMMUNITY_PAUSED': return t('xz.e.paused_all')
  }
  return e.message
}

extend({
  // the mall's card and channel (§5, §6.1)
  'xz.title': ['二手闲置', 'Second-hand'], 'xz.nav': ['二手闲置', 'Second-hand'],
  'xz.home_n': ['附近 {n} 件在卖', '{n} things near you'], 'xz.home_free': ['免费送 {n} 件', '{n} free'],
  'xz.home_none': ['发第一件闲置', 'List the first thing'],
  'xz.mine': ['我的闲置', 'My listings'], 'xz.near': ['附近', 'Near'],
  'xz.search_ph': ['搜闲置，例如 沙发、婴儿车', 'Search, for example sofa, pram'],
  'xz.tab.near': ['附近', 'Nearest'], 'xz.tab.new': ['最新', 'Newest'], 'xz.tab.free': ['免费送', 'Free'],
  'xz.f.price': ['价格（{cur}）', 'Price ({cur})'], 'xz.f.min': ['最低', 'Min'], 'xz.f.max': ['最高', 'Max'],
  'xz.f.cond': ['成色', 'Condition'], 'xz.f.km': ['距离', 'Distance'], 'xz.f.deliver': ['只看可送上门', 'Delivered only'],
  'xz.f.leaving': ['只看回国清仓', 'Moving away only'], 'xz.f.show': ['看闲置', 'Show'],
  'xz.post': ['发闲置', 'Sell'], 'xz.none': ['附近还没有闲置，发第一件吧', 'Nothing near yet. List the first thing'],
  'xz.none_filtered': ['没有符合条件的闲置', 'Nothing matches'], 'xz.end_near': ['附近 {km} km 就这些了', 'That is all within {km} km'],
  'xz.off': ['你所在的国家暂时没有开放二手闲置', 'Second-hand is not open in your country yet'],
  'xz.view_only': ['这里暂时只能看，还不能发闲置', 'You can look here, but not list things yet'],
  'xz.free': ['免费送', 'Free'], 'xz.haggle': ['可小刀', 'Negotiable'], 'xz.deliver': ['可送上门', 'Can deliver'],
  'xz.leaving': ['回国清仓', 'Moving away'], 'xz.leaving_on': ['{day} 回国，清仓中', 'Moving away on {day}'],
  'xz.real': ['真实顾客', 'Real customer'],
  'xz.cat.furniture': ['家具', 'Furniture'], 'xz.cat.appliances': ['家电', 'Appliances'], 'xz.cat.phones': ['手机数码', 'Phones & gadgets'],
  'xz.cat.computers': ['电脑办公', 'Computers'], 'xz.cat.baby': ['母婴童装', 'Baby & kids'], 'xz.cat.clothes': ['衣服鞋包', 'Clothes & bags'],
  'xz.cat.books': ['图书教材', 'Books'], 'xz.cat.kitchen': ['厨房用品', 'Kitchen'], 'xz.cat.sports': ['运动户外', 'Sports & outdoors'],
  'xz.cat.home': ['生活杂物', 'Household'],
  'xz.cond.new': ['全新未拆封', 'New, unopened'], 'xz.cond.like_new': ['几乎全新', 'Like new'], 'xz.cond.light': ['轻微使用痕迹', 'Lightly used'],
  'xz.cond.worn': ['明显使用痕迹', 'Well used'], 'xz.cond.broken': ['有瑕疵或要修', 'Flawed or needs fixing'],
  'xz.ph.selling': ['在卖', 'For sale'], 'xz.ph.reserved': ['已预订', 'Reserved'], 'xz.ph.sold': ['已卖出', 'Sold'],
  'xz.ph.off': ['已下架', 'Taken off'], 'xz.ph.expired': ['已过期', 'Expired'], 'xz.ph.pending': ['审核中', 'Being checked'],
  'xz.ph.removed': ['已被平台删除', 'Taken down'], 'xz.ph.folded': ['被举报，暂时隐藏', 'Hidden after reports'],
  // a listing (§6.2)
  'xz.detail': ['闲置详情', 'Listing'], 'xz.wants': ['{n} 人想要', '{n} want it'],
  'xz.posted': ['{day}发布', 'Listed {day}'], 'xz.updated': ['{day}更新', 'updated {day}'],
  'xz.where': ['大约位置', 'Roughly where'], 'xz.where_near': ['{area} 附近', 'Near {area}'],
  'xz.away': ['离你约 {d}，具体地点聊好再定', 'About {d} from you; settle the place in the chat'],
  'xz.circle': ['只显示大约范围（500 米）', 'Only the rough area (500 m)'],
  'xz.how': ['交易方式', 'How'], 'xz.face': ['当面交易', 'Meet in person'], 'xz.deliver_to': ['可送到 {to}，见面付款', 'Can deliver to {to}; pay on meeting'],
  'xz.deliver_any': ['可送上门，见面付款', 'Can deliver; pay on meeting'], 'xz.seller_all': ['TA 在卖', 'Their listings'],
  'xz.selling_n': ['在卖 {n} 件', '{n} for sale'], 'xz.sold_n': ['卖出 {n} 件', '{n} sold'],
  'xz.joined': ['注册 {time}', 'Joined {time} ago'],
  'xz.reply_mins': ['平均 {n} 分钟回复', 'Replies in about {n} min'], 'xz.reply_hours': ['平均 {n} 小时回复', 'Replies in about {n} h'],
  'xz.safety': ['交易提醒', 'Stay safe'],
  'xz.safety_text': ['见面验货再付钱 · 不要先付定金 · 平台不会向你要验证码 · 对方急着加微信或 WhatsApp 要小心 · 约在公共场所',
    'See it before you pay · Never pay a deposit first · We never ask for your code · Be careful when someone rushes you to WeChat or WhatsApp · Meet in a public place'],
  'xz.alone': ['个人之间的买卖，平台不参与交易、不担保。遇到问题点右上角“…”举报', 'A sale between people: the platform does not take part or guarantee it. Use "…" at the top to report a problem'],
  'xz.want': ['想要', 'Want'], 'xz.share': ['分享', 'Share'], 'xz.chat': ['聊一聊', 'Chat'], 'xz.chat_go': ['继续聊', 'Open the chat'],
  'xz.report': ['举报', 'Report'], 'xz.block': ['不看这个人', 'Hide this person'], 'xz.copy': ['复制链接', 'Copy the link'],
  'xz.copied': ['链接已复制', 'Link copied'], 'xz.block_confirm': ['以后互相看不到对方的闲置，也不能再聊。确定？', 'You will not see each other\'s listings or chat again. Hide?'],
  'xz.blocked': ['已屏蔽', 'Hidden'],
  'xz.edit': ['编辑', 'Edit'], 'xz.reserve': ['标记已预订', 'Mark reserved'], 'xz.unreserve': ['改回在卖', 'Back on sale'],
  'xz.sold': ['标记已卖出', 'Mark sold'], 'xz.take_off': ['下架', 'Take off'], 'xz.delete': ['删除', 'Delete'], 'xz.renew': ['续期', 'Renew'],
  'xz.delete_confirm': ['删除后不能恢复，聊过的人还能看到聊天记录。确定删除？', 'This cannot be undone; people who chatted keep the chat. Delete?'],
  'xz.off_confirm': ['下架后别人看不到，聊过的会话过一段时间关闭。确定下架？', 'Nobody will see it, and its chats close after a while. Take it off?'],
  'xz.sold_you': ['卖家标记卖给了你', 'The seller marked it sold to you'],
  'xz.held': ['审核中，通过后别人才看得到', 'Being checked; others see it once it passes'],
  'xz.stats': ['看过 {views} · 想要 {wants} · 会话 {deals}', '{views} views · {wants} want · {deals} chats'],
  'xz.expires_in': ['{n} 天后过期', 'Expires in {n} days'],
  // the first message (§6.4)
  'xz.first_ph': ['问问卖家，例如“还在吗？”', 'Ask the seller, for example "Is it still available?"'],
  'xz.open1': ['你好，还在吗？', 'Hi, is it still available?'], 'xz.open2': ['可以小刀吗？', 'Is the price negotiable?'],
  'xz.open3': ['什么时候方便看看？', 'When can I see it?'], 'xz.first_send': ['发送', 'Send'],
  'xz.first_hint': ['只能在这里聊。不要先付钱，见面验货再付。', 'Chat only here. Never pay first; pay when you see it.'],
  // the form (§6.3)
  'xz.new': ['发闲置', 'Sell something'], 'xz.edit_title': ['编辑闲置', 'Edit listing'], 'xz.publish': ['发布', 'Publish'], 'xz.save': ['保存', 'Save'],
  'xz.gate': ['第一次发闲置', 'Your first listing'], 'xz.gate_sub': ['和在广场发言一样，先补齐这几项', 'As in the plaza, a few things first'],
  'xz.g.login': ['已登录', 'Signed in'], 'xz.g.name': ['昵称', 'A nickname'], 'xz.g.age': ['我已年满 {n} 岁', 'I am {n} or older'],
  'xz.g.age_sub': ['不收生日，只要你确认', 'No birthday asked; just say so'],
  'xz.g.rules': ['同意社区规范和禁售清单', 'I take the rules and the banned list'], 'xz.g.order': ['至少 1 张完成的订单', 'At least one finished order'],
  'xz.g.go': ['确认，去发闲置', 'Confirm and list'],
  'xz.g.no_order': ['还没下过单？下过一单就能发闲置啦，去商城逛逛', 'No order yet? After your first order you can sell here. Visit the mall'],
  'xz.g.phone': ['这里只能用 {prefix} 开头的手机号发闲置', 'Only {prefix} phone numbers can list here'],
  'xz.photos_hint': ['照片里的拍摄位置会自动去掉', 'The place a picture was taken is taken out'],
  'xz.photos_n': ['{n} / {max}', '{n} / {max}'],
  'xz.f_title': ['标题', 'Title'], 'xz.f_title_ph': ['品牌、型号、尺寸，最多 30 字', 'Brand, model, size; up to 30 characters'],
  'xz.f_cat': ['分类', 'Category'], 'xz.f_cond': ['成色', 'Condition'], 'xz.f_price': ['价格', 'Price'],
  'xz.f_free': ['免费送', 'Give away'], 'xz.f_haggle': ['可小刀', 'Negotiable'],
  'xz.f_body': ['描述', 'Description'], 'xz.f_body_ph': ['买了多久、用了多少、有没有毛病。不能写手机号、微信、链接，联系一律走“聊一聊”',
    'How old, how used, any flaws. No phone, WeChat or links: buyers write to you in the chat'],
  'xz.f_how': ['交易方式', 'How'], 'xz.f_deliver': ['我可以送上门，见面付款', 'I can deliver; pay on meeting'],
  'xz.f_deliver_ph': ['送到哪一带，例如 Makati、BGC', 'Where to, for example Makati, BGC'],
  'xz.f_where': ['大约位置', 'Roughly where'], 'xz.f_where_hint': ['别人只看到区名和大约距离', 'Others see only the area and a rough distance'],
  'xz.f_area': ['区名或小区名', 'Area or neighbourhood'], 'xz.f_here': ['用商城当前位置', 'Use the mall\'s place'],
  'xz.f_pick': ['在地图上点', 'Pick on the map'], 'xz.f_leaving': ['回国清仓', 'Moving away'], 'xz.f_leaving_on': ['哪天走', 'Leaving on'],
  'xz.f_leaving_need': ['选好哪天走才能发布', 'Pick the day you leave to post it'],
  'xz.f_banned': ['看禁售清单', 'The banned list'],
  'xz.banned_list': ['不能卖：违法的东西 · 药品、酒、烟和电子烟 · 活体动物 · 证件、银行卡、手机卡、电话号码和各种账号 · 礼品卡、充值卡、购物券、门票、车票机票 · 换汇、虚拟货币、代购代付、签证移民中介、贷款 · 服务、租房、二手车、店铺转让 · 自己做的食物、开过封的食品 · 假货 · 成人用品和二手内衣',
    'Not allowed: anything illegal · medicine, alcohol, tobacco and vapes · live animals · IDs, bank and SIM cards, phone numbers, accounts · gift and top-up cards, vouchers, tickets · money exchange, crypto, buying for others, visa agents, loans · services, rentals, cars, shops · home-made or opened food · fakes · adult goods and used underwear'],
  'xz.f_level': ['今天还能发 {n} 件', '{n} more today'],
  'xz.saved': ['已保存', 'Saved'],
  // mine (§6.8)
  'xz.my.selling': ['在卖', 'For sale'], 'xz.my.reserved': ['已预订', 'Reserved'], 'xz.my.sold': ['已卖出', 'Sold'], 'xz.my.off': ['已下架', 'Off'],
  'xz.my.wants': ['我想要的', 'Wanted'], 'xz.my.none': ['这里还没有', 'Nothing here'], 'xz.my.none_wants': ['还没有想要的闲置', 'Nothing wanted yet'],
  'xz.all_off': ['一键全部下架', 'Take all off'], 'xz.all_off_confirm': ['把在卖和已预订的闲置全部下架？', 'Take every listing on sale or reserved off?'],
  'xz.all_off_done': ['已下架 {n} 件', '{n} taken off'],
  'xz.sold_to': ['卖给了谁？', 'Who bought it?'], 'xz.sold_to_sub': ['从和你聊过的人里选', 'Pick from those who chatted with you'],
  'xz.sold_else': ['不是在这里卖的', 'Sold elsewhere'], 'xz.unread': ['{n} 条新消息', '{n} new'],
  // the conversation (§6.4)
  'xz.deal': ['买卖会话', 'Chat'], 'xz.you_seller': ['你是卖家', 'You are the seller'],
  'xz.gone': ['这件闲置已经没有了', 'This listing is gone'], 'xz.photo': ['照片', 'Picture'], 'xz.meet': ['约见面', 'Meet'],
  'xz.m.title': ['约见面', 'Meet'], 'xz.m.at': ['时间', 'When'], 'xz.m.place': ['地点', 'Where'],
  'xz.m.place_ph': ['公共场所的名字，例如一家店、商场门口', 'A public place, for example a shop or a mall entrance'],
  'xz.m.send': ['发给对方', 'Send'], 'xz.m.ok': ['好的', 'OK'], 'xz.m.no': ['换个时间', 'Another time'],
  'xz.m.asked': ['等对方确认', 'Waiting for them'], 'xz.m.state_ok': ['已确认 · 见面前 1 小时提醒双方', 'Confirmed · both get a reminder an hour before'],
  'xz.m.state_no': ['对方想换个时间', 'They want another time'], 'xz.m.state_replaced': ['已经换了新的时间', 'A newer time was sent'],
  'xz.m.note': ['约在公共、明亮、有人的地方。不做实时位置共享。', 'Meet somewhere public, bright and busy. We never share live locations.'],
  'xz.deals': ['买卖', 'Second-hand'],
  'dl.ev.sold': ['卖家标记这件已卖出', 'The seller marked it sold'], 'dl.ev.sold_you': ['卖家标记卖给了你', 'The seller marked it sold to you'],
  'dl.ev.off': ['卖家下架了这件闲置', 'The seller took it off'], 'dl.ev.meet_ok': ['确认了见面', 'Confirmed the meeting'],
  'dl.ev.meet_no': ['想换个见面时间', 'Asked for another time to meet'], 'dl.ev.expired': ['这件闲置已过期', 'This listing expired'],
  'dl.risk.fakebuyer': ['这是常见的假买家骗局：平台没有担保付款，也不会发收款链接；任何人要验证码都不要给。', 'A common fake-buyer scam: the platform holds no payments and sends no payment links; never give anyone a code.'],
  'dl.photo': ['[照片]', '[Picture]'], 'dl.video': ['[视频]', '[Video]'], 'dl.meet': ['[约见面]', '[Meet]'], 'dl.viewing': ['[约看房]', '[Viewing]'], 'dl.them': ['对方', 'They'],
  // reports (§8.5)
  'xz.r.banned': ['禁售品（药、烟酒、证件、卡、动物……）', 'Not allowed (medicine, alcohol, IDs, cards, animals…)'],
  'xz.r.fake': ['假货', 'Fake'], 'xz.r.untrue': ['价格或描述不实', 'Price or description untrue'], 'xz.r.sold': ['已经卖了还挂着', 'Already sold'],
  'xz.r.scam': ['诈骗（要定金、发链接、要验证码）', 'Scam (deposit, links, codes)'], 'xz.r.harass': ['骚扰', 'Harassment'], 'xz.r.other': ['其他', 'Other'],
  'xz.r.after': ['结果会在“我的 → 消息”告诉你，不会告诉卖家是谁举报的', 'You will hear back in Me → Messages; the seller never learns who reported'],
  // errors
  'xz.e.banned': ['这个不能在二手里卖（社区规范第 {n} 条）：{words}', 'This cannot be sold here (rule {n}): {words}'],
  'xz.e.repeat': ['24 小时内发过一样的闲置了', 'You listed the same thing in the last 24 hours'],
  'xz.e.ended': ['这件闲置已经卖出或下架了', 'This listing has ended'], 'xz.e.folded': ['被举报，平台处理前暂时隐藏', 'Hidden after reports until the platform decides'],
  'xz.e.bought': ['购买时间请写成“年-月”，例如 {m}，不能晚于这个月', 'Write when you bought it as year-month, like {m}, not after this month'],
  'xz.e.gone': ['没有找到，可能已删除', 'Not found; it may have been removed'],
  'xz.e.no_place': ['这个位置不在平台的城市里', 'This place is not in a city of the platform'],
  'xz.e.off': ['这个国家暂时没有开放二手闲置', 'Second-hand is not open in this country'], 'xz.e.view': ['这里暂时只能看，还不能发', 'You can look here but not list yet'],
  'xz.e.phone': ['这里只能用 {prefix} 开头的手机号', 'Only {prefix} numbers can do this here'],
  'xz.e.stopped': ['你暂时不能发闲置和发起会话，到 {day}', 'You cannot list or start chats until {day}'],
  'xz.e.stopped_forever': ['你已不能使用二手闲置', 'You can no longer use second-hand'],
  'xz.e.need_order': ['下过一单就能发闲置啦', 'After your first order you can sell here'],
  'xz.e.paused': ['你的账号在等平台检查，暂时不能发起新会话', 'Your account waits for a check; no new chats for now'],
  'xz.e.meet_answered': ['这张卡已经回复过，或者有新的时间了', 'This card was answered, or a newer time came'],
  'xz.e.meet_past': ['这个时间已经过了', 'That time has passed'], 'xz.e.too_early': ['最后 3 天才能续期', 'You can renew in the last 3 days'],
  'xz.e.live': ['在卖的闲置最多 {n} 件，先下架几件', 'At most {n} on sale at once; take some off first'],
  'xz.e.today': ['今天最多发 {n} 件，明天再发', 'At most {n} a day; try tomorrow'],
  'xz.e.deals': ['今天最多发起 {n} 个会话', 'At most {n} new chats a day'],
  'xz.e.contact': ['不能写联系方式（{found}），买家会在“聊一聊”里找你', 'No contacts ({found}): buyers write to you in the chat'],
  'xz.e.muted': ['你暂时不能发言', 'You cannot write for now'], 'xz.e.paused_all': ['社区暂停发言中', 'Writing is paused for now'],
  'xz.e.photo': ['照片传不上去，换一张试试', 'The picture did not upload; try another'],
  // 第三批: places to meet (§6.5), reviews (§6.7), filling in (§6.3), cheaper (§6.6)
  'xz.ms.title': ['二手交易见面点', 'A place to meet for second-hand sales'], 'xz.ms.on': ['已开启', 'On'], 'xz.ms.off': ['未开启', 'Off'],
  'xz.ms.hint': ['开启后，附近顾客在二手闲置约见面时，可以选本店门口做见面点。', 'When on, neighbours setting up a second-hand handover nearby can choose your door as the place to meet.'],
  'xz.ms.p1': ['本店不参与交易，不收钱，不保管东西', 'The store takes no part in the sale: no money, nothing to keep'],
  'xz.ms.p2': ['顾客看到的是店名和地址，见面会带来进店的人', 'People see the store name and address; meeting here brings people to your door'],
  'xz.ms.p3': ['店铺要先在地图上定好位置，随时可以关掉', 'The store must be placed on the map first; turn it off at any time'],
  'xz.e.meet_spot_place': ['请先在店铺设置里把门店定位到地图上', 'Place the store on the map in the settings first'],
  'xz.spot.is': ['二手交易见面点', 'A place to meet'], 'xz.spot.map': ['地图', 'Map'],
  'xz.spot.near': ['附近的见面点', 'Places to meet nearby'], 'xz.spot.hint': ['这些店自愿做见面点：公共、明亮、有人在。店家不参与交易', 'These stores offer to be a place to meet: public, bright and busy. They take no part in the sale'],
  'xz.spot.km': ['{km} km', '{km} km'],
  'xz.rv.title': ['评价这次交易', 'Review this sale'], 'xz.rv.of_seller': ['评价卖家', 'Review the seller'], 'xz.rv.of_buyer': ['评价买家', 'Review the buyer'],
  'xz.rv.good': ['好评', 'Good'], 'xz.rv.ok': ['一般', 'OK'], 'xz.rv.bad': ['差评', 'Bad'],
  'xz.rv.ph': ['说一句（选填，最多 100 字）', 'A few words (optional, up to 100)'], 'xz.rv.send': ['提交评价', 'Send'],
  'xz.rv.until': ['{day} 前可以评价，提交后不能修改', 'Until {day}; it cannot be changed once sent'],
  'xz.rv.mine': ['你的评价', 'Your review'], 'xz.rv.theirs': ['对方对你的评价', 'Their review of you'],
  'xz.rv.buyer_note': ['买家的评价只给卖家看', 'Reviews of buyers are shown to sellers only'],
  'xz.rv.record': ['TA 在二手买过 {n} 件 · 卖家评价：好评 {good} · 一般 {ok} · 差评 {bad}', 'Bought {n} here · sellers said: good {good} · OK {ok} · bad {bad}'],
  'xz.rv.record_none': ['TA 第一次在二手买东西', 'Their first buy here'],
  'xz.rv.report': ['举报这条评价', 'Report this review'], 'xz.rv.reported': ['已举报，平台会尽快处理', 'Reported; the platform will look at it'],
  'xz.rv.r.untrue': ['不是事实', 'Not true'], 'xz.rv.r.harass': ['辱骂或骚扰', 'Abuse or harassment'], 'xz.rv.r.privacy': ['泄露隐私', 'Private details'], 'xz.rv.r.other': ['其他', 'Other'],
  'xz.clip': ['二手闲置：{title}', 'Second-hand: {title}'],
  'xz.good_n': ['好评 {n}', '{n} good'], 'xz.rv.recent': ['买家评价', 'What buyers said'],
  'xz.f_meet': ['见面点（可不填）', 'Where to meet (optional)'], 'xz.f_meet_ph': ['如 SM 北门星巴克', 'e.g. the café by the north gate'],
  'xz.f_orig': ['原价（可不填）', 'Price new (optional)'], 'xz.f_bought': ['购买时间（可不填）', 'Bought in (optional)'],
  'xz.f_more_hint': ['填了信息更完整，推一推时排得更前', 'The more you fill in, the better it ranks when promoted'],
  'xz.orig': ['原价 {v}', 'New: {v}'], 'xz.bought': ['{d} 买的', 'Bought {d}'], 'xz.meet_at': ['见面：{s}', 'Meet: {s}'],
  'xz.fill': ['帮我填', 'Fill in for me'], 'xz.fill_hint': ['AI 看第一张照片填分类、标题、成色和描述，你改好再发布；不给价格', 'AI reads the first picture for the kind, title, condition and description; check them before you publish. No price is suggested'],
  'xz.fill_replace': ['用 AI 写的描述替换你已经写的？', 'Replace what you wrote with the AI description?'],
  'xz.filling': ['正在看照片…', 'Looking at the picture…'], 'xz.filled': ['已填好草稿，请检查后再发布', 'Draft filled in. Check it before you publish'],
  'xz.e.review_closed': ['只有成交的买卖双方，在成交后 14 天内可以评价', 'Only the buyer and seller of a sale can review it, within 14 days'],
  'xz.e.reviewed': ['你已经评价过了', 'You reviewed this already'],
  'xz.e.fill_off': ['暂时用不了，请自己填写', 'Not available now; fill it in yourself'], 'xz.e.fill_limit': ['今天的次数用完了，明天再试', 'Used up for today; try tomorrow'],
  'xz.e.fill_unsure': ['看不出是什么，请自己填写', 'Could not tell what it is; fill it in yourself'],
  'dl.ev.reviewed': ['评价了你', 'reviewed you'],
})
