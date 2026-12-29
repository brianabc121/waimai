// Card messages (docs/CARD_MESSAGE_DESIGN.md): a message that is a row of
// products, offers, coupons, a store, an order or a customer's own coupon.
// The message carries kinds and numbers only; whoever opens it asks the
// server what they are now, in their own language.
import { get, post } from './api'
import { extend, money, t } from './i18n'
import { bookPath, offersPath, ownSite, ownSlug, storePath } from './site'
import type { SlotDay } from './service'
import type { MeetupCard } from './meetups'
import type { YpCard } from './yp'
import type { HouseCardBit } from './homesNav'
import type { PerkRun } from './groups'
import type { GOrderCard } from './groupOrders'

import { CARD_MAX, cardKey, cardKinds, readRefs, type CardKind, type CardRef } from './cardRefs'
import './locations' // [位置] in the lists
import type { ChatLoc } from './locations'
export { CARD_MAX, cardKey, cardKinds, readRefs, type CardKind, type CardRef }
export const NOTE_MAX = 200

// One card as the person looking at it sees it now (internal/app/cards.go).
export interface CardView {
  k: CardKind; id: number; n?: string; b?: number; d?: string
  // groups: a meetup for some groups only, which the one looking is not in (HZ33)
  state: 'ok' | 'off' | 'sold_out' | 'paused' | 'early' | 'ended' | 'gone' | 'used' | 'expired' | 'invalid' | 'full' | 'groups'
  name?: string; pic?: string; price?: number; from?: boolean; currency?: string; tag?: string; text?: string
  for?: 'both' | 'delivery' | 'pickup'; hours?: string; starts_at?: string; expires_at?: string
  coupon_kind?: string; value?: number; threshold?: number; valid_days?: number; left?: number; claimed?: boolean; mine_id?: number; issuer?: string
  pay?: number; bonus?: number
  logo?: string; cover?: string; rating?: number; reviews?: number; open?: boolean; open_time?: string; pickup?: boolean; delivery?: boolean; book?: boolean
  public_no?: string; status?: string; created_at?: string; total?: number; token?: string
  slug?: string; store?: string; brand_color?: string
  where?: string // where a platform coupon works; a listing's area, a job's district
  members?: number; code?: string // a customer group: who is in it, the code that joins it
  loc?: ChatLoc // a customer's location; gone once cleared
  // a listing (status: its phase) and a job (price to value a unit)
  free?: boolean; unit?: string; job_kind?: string
  // a service order (order_kind service, starts_at, name its services); a booking card (staff, minutes, its next free times)
  order_kind?: string; staff?: string; minutes?: number; slots?: SlotDay[]
  class?: boolean // a booking card of a class: its slots are sessions with places
  meetup?: MeetupCard // a meetup as it is now (docs/MEETUP_DESIGN.md HZ31)
  // a group order on a post in the plaza (docs/MERCHANT_GROUP_ORDER_DESIGN.md GC7): a 商家拼单 as
  // the fan groups' card shows it, a 顾客拼单 (code: its link, while it lets people in)
  run?: PerkRun; gorder?: GOrderCard; store_no?: number
  yp?: YpCard // an entry of the directory as it is now, code its page (docs/YELLOW_PAGES_DESIGN.md HY16)
  // a question of the helper (name its words, where its page, text the cards it gave): how the
  // model answered, 👍👎 and what was wrong; status what came of it
  answer?: '' | 'answer' | 'choose' | 'none'; vote?: '' | 'up' | 'down'; note?: string
  // the platform's own: what was wrong, found after, its support's answer (docs/HELPER_GROW_DESIGN.md ZS53–ZS55)
  helper?: HelperBit
  house?: HouseCardBit // a home: to rent or sell, its rooms; code its page, unit 'month' a rent (docs/HOMES_DESIGN.md FY18)
}
// What a card message has beside its cards: the prices it was sent with, and
// for the store that sent it, what the customer did (Q15).
// promo: one of the store's offers, with "no more" under it for the customer (cardSends.ts)
export interface CardMsg { promo?: boolean; sent?: CardRef[]; opened?: CardRef[]; claimed?: CardRef[] }
export interface CardPick { card: CardRef; view: CardView; group?: 'mentioned' | 'recent' | 'all'; category?: string; code?: string; why?: string
  staff?: { id: number; name: string }[] } // a service's people (the booking tab)
export interface PasteTarget { kind: 'store' | 'support'; slug?: string; new?: boolean; name?: string }
export interface Unfurled { card: CardRef; view: CardView }

// ---- the API ----
// Where a page looks its cards up: the customer, the store's chats, the
// store's conversation with the platform, or the platform.
export type CardSide = { kind: 'customer' } | { kind: 'store'; bid: number; support?: boolean } | { kind: 'platform' }
const lookPath = (s: CardSide) => s.kind === 'customer' ? '/customer/chat-cards' : s.kind === 'platform' ? '/admin/chat-cards'
  : s.support ? `/merchant/branches/${s.bid}/support/cards` : `/merchant/branches/${s.bid}/chat-cards`
const unfurlPath = (s: CardSide) => s.kind === 'customer' ? '/customer/chat-unfurl' : s.kind === 'platform' ? '/admin/chat-unfurl'
  : `/merchant/branches/${s.bid}/chat-unfurl`
// a meetup's card goes with the code of its link (n), which lets one see it
export const lookCards = (s: CardSide, cards: CardRef[], msgs: string[]) =>
  post<{ cards: CardView[]; msgs: Record<string, CardMsg> }>(lookPath(s), {
    cards: cards.map(({ k, id, b, d, n }) => (k === 'meetup' && n ? { k, id, n } : d ? { k, id, b, d } : { k, id, b })), msgs,
  })
export const unfurl = (s: CardSide, url: string) => get<Unfurled>(`${unfurlPath(s)}?url=${encodeURIComponent(url)}`)
export const cardOpened = (chat: 'chat' | 'support', slug: string, msg: string, c: CardRef) =>
  post('/customer/chat-cards/open', { chat, slug, msg, k: c.k, id: c.id })
export const pasteTargets = (c: CardRef) => post<{ targets: PasteTarget[] }>('/customer/chat-paste-targets', { k: c.k, id: c.id, b: c.b })
export const cardPicks = (bid: number, tab: 'item' | 'offer' | 'store' | 'group' | 'job' | 'svc', customer: number, brand?: number) =>
  get<{ picks: CardPick[] }>(`/merchant/branches/${bid}/card-picks?tab=${tab}&customer=${customer || ''}${brand ? '&brand=' + brand : ''}`)
// the platform's drawer (§7.4): any store, a store's products and offers, the manual platform batches
export const adminCardPicks = (tab: 'store' | 'item' | 'offer' | 'pcoupon' | 'job', brand = 0, q = '') =>
  get<{ picks: CardPick[] }>(`/admin/card-picks?tab=${tab}${brand ? '&brand=' + brand : ''}${q ? '&q=' + encodeURIComponent(q) : ''}`)
// a platform coupon goes into the customer's account first ("手工发"); the card only says so
export const giveSupportCoupon = (party: string, batch: number) =>
  post<{ card: CardRef }>(`/admin/support/${party}/platform-coupons`, { batch })
// claim takes the coupon of a card, as the store's page does; the store
// sees under its message that it was claimed
export const claimFromCard = (slug: string, batch: number, chat: 'chat' | 'support', msg: string) =>
  post(`/stores/${slug}/coupons/${batch}/claim?chat=${chat}&msg=${encodeURIComponent(msg)}`)

// HelperBit: what the platform sees more of a helper question taken to its
// support (docs/HELPER_GROW_DESIGN.md ZS55)
export interface HelperBit {
  side: string; wrong?: string; taught?: 'yes' | 'no' | 'seen'; taught_entry?: { id: string; title: string }
  support_as?: '' | 'entries' | 'none' | 'bug'; support: { id: string; title: string }[]
}

// ---- where a card leads (the customer) ----
const storeAt = (slug: string) => ownSite() && slug !== ownSlug() ? `/mall/s/${slug}` : storePath(slug)
export function cardLink(v: CardView): string {
  const slug = v.slug ?? ''
  switch (v.k) {
    case 'item': return slug ? `${storeAt(slug)}?item=${v.id}` : ''
    case 'promo': case 'store': return slug ? storeAt(slug) : ''
    case 'coupon': return slug ? `${offersPath(slug)}?coupon=${v.id}` : ''
    case 'tier': return slug ? offersPath(slug) : ''
    case 'order': return v.token ? `/o/${v.token}` : ''
    case 'mycoupon': return `/me/coupons?c=${v.id}`
    case 'pcoupon': return v.mine_id ? `/me/coupons?c=${v.mine_id}` : '/me/coupons'
    case 'group': return v.claimed ? `/groups/${v.id}` : v.code ? `/g/${v.code}?from=invite` : ''
    case 'listing': return `/market/${v.id}`
    case 'job': return `/jobs/${v.id}`
    case 'news': return `/news/${v.id}`
    case 'svc': return slug ? bookLink(slug, v) : ''
    case 'meetup': return v.meetup ? `/events/${v.meetup.code}` : v.n ? `/events/${v.n}` : ''
    case 'yp': return v.code ? `/directory/${v.code}` : ''
    case 'house': return v.code ? `/homes/${v.code}` : ''
    case 'fx': return v.n ? `/rates/${v.n.toLowerCase()}` : ''
    // its page, as the fan groups' card opens it (GC8)
    case 'run': return v.run?.code ? `/go/${v.run.code}` : ''
    case 'gorder': return v.code ? `/go/${v.code}` : v.gorder?.starter || v.gorder?.mine ? `/group-orders/${v.id}` : ''
  }
  return ''
}
// a booking card opens the booking page with its service and person, and the time tapped
const bookAt = (slug: string) => ownSite() && slug !== ownSlug() ? `/mall/s/${slug}/book` : bookPath(slug)
export function bookLink(slug: string, v: CardView, day = '', time = ''): string {
  // a class is booked on the store's timetable, on the day tapped
  if (v.class) return `${storeAt(slug)}?tab=classes${day || v.d ? '&day=' + (day || v.d || '').slice(0, 10) : ''}`
  const q = new URLSearchParams({ s: String(v.id) })
  if (v.b) q.set('staff', String(v.b))
  if (day && time) { q.set('day', day); q.set('t', time) }
  return `${bookAt(slug)}?${q}`
}

// keepChatLocation keeps "my location" for a store's chat (§9.1); the card that follows names it.
export const keepChatLocation = (slug: string, loc: ChatLoc) =>
  post<{ id: number; card: CardRef }>('/customer/chat-locations', { slug, ...loc })

// what a conversation list shows for a card message: "[商品] 椰香鸡饭"
export function cardLine(kind: string, text: string): string {
  const k = kind.startsWith('card:') ? kind.slice(5) : ''
  const label = t('cm.kind_' + (cardKinds.includes(k as CardKind) ? k : 'card'))
  return text ? `${label} ${text}` : label
}

// a job's pay: "₱700–850 / 天"
export function payWords(v: CardView): string {
  const cur = v.currency ?? ''
  const range = (v.value ?? 0) > (v.price ?? 0) ? `${money(v.price ?? 0, cur)}–${money(v.value ?? 0, cur)}` : money(v.price ?? 0, cur)
  return v.unit ? `${range} / ${t('cm.per_' + v.unit)}` : range
}

// the coupon in the pages' words: "满 ₱200 减 ₱20"
export function couponWords(v: CardView): string {
  if (v.text) return v.text
  const cur = v.currency ?? ''
  if ((v.threshold ?? 0) > 0) return t('cm.coupon_threshold', { min: money(v.threshold ?? 0, cur), off: money(v.value ?? 0, cur) })
  return t('cm.coupon_off', { off: money(v.value ?? 0, cur) })
}

extend({
  'cm.kind_item': ['[商品]', '[Product]'], 'cm.kind_promo': ['[优惠]', '[Offer]'], 'cm.kind_coupon': ['[领券]', '[Coupon]'],
  'cm.kind_tier': ['[充值送]', '[Top-up]'], 'cm.kind_store': ['[店铺]', '[Store]'], 'cm.kind_order': ['[订单]', '[Order]'],
  'cm.kind_mycoupon': ['[我的券]', '[My coupon]'], 'cm.kind_card': ['[卡片]', '[Card]'], 'cm.kind_pcoupon': ['[平台券]', '[Platform coupon]'],
  'cm.kind_group': ['[粉丝群]', '[Group]'], 'cm.tab_group': ['粉丝群', 'Groups'],
  'cm.group_invite': ['邀请你加入粉丝群', 'Join our customer group'], 'cm.group_mark': ['群', 'G'],
  'cm.group_members': ['{n} 人在群里', '{n} members'], 'cm.group_join': ['加入', 'Join'], 'cm.group_open': ['进群聊聊', 'Open'],
  'cm.kind_listing': ['[闲置]', '[Second-hand]'], 'cm.kind_job': ['[职位]', '[Job]'],
  'cm.kind_news': ['[新闻]', '[News]'], 'cm.kind_svc': ['[预约]', '[Booking]'], 'cm.kind_meetup': ['[活动]', '[Event]'],
  'cm.state_groups': ['这是群里的活动，你看不到', 'For some groups only'],
  'cm.kind_yp': ['[黄页]', '[Directory]'], 'cm.see_yp': ['看看', 'Have a look'],
  'cm.kind_house': ['[房源]', '[Home]'], 'cm.see_house': ['看房源', 'See the home'], 'cm.state_house_ended': ['已租出或卖出', 'Rented or sold'],
  'cm.kind_fx': ['[汇率]', '[Rates]'], 'cm.see_fx': ['看汇率', 'See the rate'], 'cm.fx_sub': ['今天的参考价和走势', 'Today’s reference rate and the chart'],
  'cm.kind_run': ['[拼单]', '[Group order]'], 'cm.kind_gorder': ['[拼单]', '[Group order]'],
  'cm.kind_helper': ['[功能助手]', '[Feature helper]'], 'cm.helper_from': ['来自功能助手', 'From the feature helper'],
  'cm.helper_where': ['在「{p}」问的', 'Asked on “{p}”'], 'cm.helper_gave': ['助手给了：{e}', 'The helper gave: {e}'],
  'cm.helper_none': ['助手没找到能做这件事的地方', 'The helper found nothing that does this'],
  'cm.helper_up': ['点了 👍', 'Marked 👍'], 'cm.helper_down': ['点了 👎', 'Marked 👎'],
  'cm.helper_gone': ['这次提问已过 30 天，问句已清空', 'Over 30 days old: the question was cleared'],
  'cm.svc_staff': ['找 {name}', 'With {name}'], 'cm.svc_free': ['最近有空', 'Next free times'], 'cm.svc_full': ['这几天约满了，点开看更多时间', 'Fully booked for now; open it for more times'],
  'cm.book': ['可预约', 'Bookings'],
  'cm.svc_class_free': ['有名额的课', 'Classes with places'], 'cm.svc_class_full': ['这几天的课满了，点开看课程表', 'Classes full for now; open the timetable'],
  'cm.svc_class_book': ['看课程表', 'See the timetable'],
  'cm.svc_book': ['去预约', 'Book'], 'cm.tab_svc': ['预约', 'Booking'], 'cm.svc_who': ['找谁', 'Who'], 'cm.svc_anyone': ['不指定人', 'Anyone'], 'cm.svc_order': ['预约 #{no}', 'Booking #{no}'], 'cm.read_news': ['看全文', 'Read'],
  'cm.tab_job': ['招聘', 'Jobs'], 'cm.per_hour': ['小时', 'hour'], 'cm.per_day': ['天', 'day'], 'cm.per_month': ['月', 'month'],
  'cm.job_part': ['兼职', 'Part-time'], 'cm.job_full': ['全职', 'Full-time'], 'cm.job_hourly': ['小时工', 'Hourly'],
  'cm.free': ['免费送', 'Free'], 'cm.see_listing': ['看看', 'View'], 'cm.apply': ['看职位', 'View job'],
  'cm.state_listing_ended': ['已卖出', 'Sold'], 'cm.state_job_gone': ['已招满', 'Filled'],
  'cm.in_account': ['已放入你的账户', 'Added to your account'], 'cm.pc_where': ['限{where}的店铺使用', 'At stores in {where}'],
  'cm.coupon_threshold': ['满 {min} 减 {off}', '{off} off {min}+'], 'cm.coupon_off': ['立减 {off}', '{off} off'],
  // the cards
  'cm.gone': ['这张卡片已失效', 'This card is no longer available'], 'cm.from': ['起', 'from'],
  'cm.was': ['发送时 {p}，已更新', 'Was {p} when sent, now updated'], 'cm.look': ['去看看', 'View'],
  'cm.badge_promo': ['优惠', 'Offer'], 'cm.until': ['{d} 截止', 'Until {d}'], 'cm.order': ['去下单', 'Order'],
  'cm.min': ['满 {min} 可用', 'On {min}+'], 'cm.no_min': ['无门槛', 'No minimum'], 'cm.my_coupon': ['我的券', 'My coupon'],
  'cm.valid_days': ['领取后 {n} 天内有效', 'Valid {n} days after claiming'], 'cm.left': ['剩 {n} 张', '{n} left'],
  'cm.expires': ['{d} 到期', 'Until {d}'], 'cm.platform': ['平台券', 'Platform coupon'],
  'cm.claim': ['领取', 'Claim'], 'cm.claimed': ['已领', 'Claimed'], 'cm.use': ['去使用', 'Use'],
  'cm.tier': ['充 {pay} 送 {bonus}', 'Top up {pay}, get {bonus}'], 'cm.tier_note': ['赠送金只在本店使用', 'The bonus is for this store only'],
  'cm.top_up': ['去充值', 'Top up'], 'cm.open': ['营业中', 'Open'], 'cm.closed': ['休息中', 'Closed'],
  'cm.delivery': ['外卖', 'Delivery'], 'cm.pickup': ['自取', 'Pickup'], 'cm.visit': ['进店看看', 'Visit'],
  'cm.opened': ['顾客已点开', 'Opened by the customer'], 'cm.claimed_by': ['顾客已领取', 'Claimed by the customer'],
  'cm.for_both': ['外卖和自取', 'Delivery and pickup'], 'cm.for_delivery': ['只限外卖', 'Delivery only'], 'cm.for_pickup': ['只限自取', 'Pickup only'],
  'cm.state_off': ['已下架', 'Unavailable'], 'cm.state_sold_out': ['已售完', 'Sold out'], 'cm.state_paused': ['暂停中', 'Paused'],
  'cm.state_early': ['还没开始', 'Not started'], 'cm.state_ended': ['已结束', 'Ended'], 'cm.state_gone': ['已领完', 'All claimed'],
  'cm.state_used': ['已使用', 'Used'], 'cm.state_expired': ['已过期', 'Expired'], 'cm.state_invalid': ['已失效', 'Unavailable'],
  // the "+" panel and the drawer
  'cm.plus': ['更多', 'More'], 'cm.p_order': ['订单', 'Orders'], 'cm.p_item': ['商品', 'Products'], 'cm.p_offer': ['优惠', 'Offers'],
  'cm.p_store': ['店铺', 'Store'], 'cm.p_paste': ['粘贴卡片', 'Paste card'],
  'cm.pick_title': ['发卡片', 'Send a card'], 'cm.tab_item': ['商品', 'Products'], 'cm.tab_offer': ['优惠', 'Offers'], 'cm.tab_store': ['店铺', 'Store'],
  'cm.search': ['搜索', 'Search'], 'cm.search_code': ['搜索名字或编号', 'Search by name or code'], 'cm.all': ['全部', 'All'],
  'cm.none': ['没有可以发的', 'Nothing to send'], 'cm.note': ['加一句话…', 'Add a note…'], 'cm.chosen': ['已选 {n}/{max}', '{n}/{max} chosen'],
  'cm.g_cart': ['购物车里的', 'In your cart'], 'cm.g_seen': ['最近看过的', 'Recently viewed'], 'cm.g_named': ['顾客刚提到的', 'Just mentioned'],
  'cm.g_sent': ['最近发过的', 'Sent lately'], 'cm.g_all': ['全部商品', 'All products'],
  'cm.why_off': ['已下架', 'Unavailable'], 'cm.why_sold_out': ['已售完', 'Sold out'], 'cm.why_dine_in': ['只限堂食，外卖顾客用不了', 'Dine-in only, not for delivery customers'],
  'cm.why_paused': ['暂停中', 'Paused'], 'cm.why_early': ['还没开始', 'Not started yet'], 'cm.why_ended': ['已结束', 'Ended'],
  'cm.why_gone': ['已领完', 'All claimed'], 'cm.why_used': ['已使用', 'Used'], 'cm.why_expired': ['已过期', 'Expired'], 'cm.why_invalid': ['已失效', 'Unavailable'],
  // pasting
  'cm.paste_hint': ['粘贴刚复制的卡片？', 'Paste the card you copied?'], 'cm.paste': ['粘贴', 'Paste'],
  'cm.link_is': ['这是 {what}，发成卡片？', 'This is {what}. Send it as a card?'], 'cm.as_card': ['发卡片', 'Send as card'], 'cm.as_text': ['按文字发', 'Send as text'],
  'cm.only_store': ['这张卡片是{store}的，只能发给{store}或平台客服', 'This card is from {store}. It can only go to {store} or platform support'],
  'cm.only_support': ['这张卡片只能发给平台客服', 'This card can only go to platform support'],
  'cm.go_store': ['去{store}', 'Go to {store}'], 'cm.go_support': ['去平台客服', 'Go to support'],
})
