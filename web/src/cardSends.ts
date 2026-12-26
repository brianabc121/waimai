// Sending cards to customers (docs/CARD_MESSAGE_DESIGN.md §7, §8): "send
// to…" a few customers, sending to customers picked by conditions, the
// store's "sent" page, and the customer saying no to a store's offers.
import { del, get, newKey, post, put } from './api'
import { extend } from './i18n'
import type { CardRef } from './cards'

export interface CardRecipient {
  customer_id: number; name: string; phone_tail: string; last_at?: string; said_at?: string; in_window: boolean
  // what ticking them does: '' an answer, 'promo' one of the store's offers, else why they are left out
  would: string
}
export interface CardFilters { order_days?: number; chat_days?: number; min_orders?: number; stored?: boolean; expiring?: boolean }
export interface CardWho { customer_id?: number; name: string; phone_tail: string }
export interface CardQuota { limit: number; used: number; left: number }
export interface CardPause { until: string; by: 'brake' | 'platform'; note?: string }
export interface CardSendResult { customer_id: number; name: string; status: 'sent' | 'skipped' | 'failed' | 'pending'; reason?: string; promo?: boolean }
export interface CardSendOut {
  id?: number; matched: number; send: number; skipped: Record<string, number>; who?: Record<string, CardWho[]>
  quota?: CardQuota; pause?: CardPause; status?: string; results?: CardSendResult[]; rules?: CardRules
}
// the platform's settings the pages put in words
export interface CardRules { reach_days: number; quiet_from: number; quiet_to: number }
export const defaultRules: CardRules = { reach_days: 90, quiet_from: 21, quiet_to: 9 }
export const quietText = (r?: CardRules) => { const x = r ?? defaultRules; return { from: x.quiet_from, to: x.quiet_to } }
export interface CardSendIn {
  mode: 'pick' | 'target'; cards: CardRef[]; note?: string; customers?: number[]; filters?: CardFilters; brand?: number; dry_run?: boolean
}
export interface CardSendRow {
  id: number; branch_id?: number; store?: string; mode: 'pick' | 'target'; cards: CardRef[]; preview: string; note: string; by: string; brand?: string
  filters: CardFilters; status: 'sending' | 'paused' | 'stopped' | 'done'; paused_by?: string; created_at: string; finished_at?: string
  matched: number; sent: number; pending: number; skipped: Record<string, number>; opened: number; claimed: number
  orders: number; order_total: number; currency: string; opted_out: number; reported: number
}
export interface CardSendTarget {
  customer_id: number; name: string; phone_tail: string; status: string; reason?: string; promo?: boolean; sent_at?: string; opened: boolean; claimed: boolean
}

export const PICK_MAX = 20
// the reasons a customer is left out, in the order the pages list them
export const skipOrder = ['no_account', 'no_chat', 'blocked', 'muted', 'promo_off', 'opted_out', 'week', 'day', 'quota', 'closed', 'card', 'send', 'stopped']

export const cardRecipients = (bid: number, q: string, promo: boolean) =>
  get<{ recipients: CardRecipient[] }>(`/merchant/branches/${bid}/card-recipients?q=${encodeURIComponent(q)}&promo=${promo ? 1 : 0}`)
// a dry run says what a sending would do; the real one carries a key, so a second tap makes nothing more
export const sendCards = (bid: number, body: CardSendIn, key = '') =>
  post<CardSendOut>(`/merchant/branches/${bid}/card-sends`, body, body.dry_run ? undefined : { 'Idempotency-Key': key || newKey() })
export const cardSends = (bid: number) => get<{ sends: CardSendRow[]; state: { pause?: CardPause; quota: CardQuota; rules?: CardRules } }>(`/merchant/branches/${bid}/card-sends`)
export const cardSend = (bid: number, id: number) => get<{ send: CardSendRow; targets: CardSendTarget[] }>(`/merchant/branches/${bid}/card-sends/${id}`)
export const setCardSend = (bid: number, id: number, action: 'pause' | 'resume' | 'stop') => post(`/merchant/branches/${bid}/card-sends/${id}/${action}`)

// the customer (§8.3)
// fans_push, star_push: the two pushes of following (docs/FOLLOW_DESIGN.md GS65)
export interface MessageSettings { promo_on: boolean; push_preview: boolean; show_online: boolean; fans_push: boolean; star_push: boolean; optouts: { brand_id: number; store: string; slug: string; at: string }[] }
export const cardOptOut = (slug: string, msg: string) => post<{ store: string }>('/customer/card-optout', { slug, msg })
export const messageSettings = () => get<MessageSettings>('/customer/message-settings')
export const setPromoOn = (on: boolean) => put<MessageSettings>('/customer/message-settings', { promo_on: on })
// the reminders show the first words of a message, or only who wrote (docs/IM_UX_DESIGN.md §7.2)
export const setPushPreview = (on: boolean) => put<MessageSettings>('/customer/message-settings', { push_preview: on })
// others in a chat see whether the customer is here and when last (docs/IM_UX_DESIGN.md §6.18)
export const setShowOnline = (on: boolean) => put<MessageSettings>('/customer/message-settings', { show_online: on })
export const setFollowPush = (which: 'fans' | 'star', on: boolean) => put<MessageSettings>('/customer/message-settings', { [which + '_push']: on })
export const cardOptIn = (brand: number) => del(`/customer/card-optouts/${brand}`)

// "2 days without a word": how long since the customer wrote
export function silentDays(at?: string): number {
  if (!at) return 0
  return Math.max(1, Math.floor((Date.now() - new Date(at).getTime()) / 86400000))
}

extend({
  // the store: "send to…" (§7.1)
  'sd.send_to': ['发给顾客', 'Send to customers'],
  'sd.title': ['发给谁', 'Send to'],
  'sd.preview': ['要发的卡片', 'The card to send'],
  'sd.note_ph': ['加一句话（可不填）', 'Add a sentence (optional)'],
  'sd.tab_recent': ['最近聊过', 'Recent chats'],
  'sd.tab_search': ['搜索', 'Search'],
  'sd.tab_target': ['按条件挑', 'By conditions'],
  'sd.search_ph': ['名字、手机尾号、会员号、订单号', 'Name, last digits of phone, member no. or order no.'],
  'sd.none': ['没有找到顾客', 'No customers found'],
  'sd.in_window': ['可以直接发', 'Can send now'],
  'sd.silent': ['这位顾客 {n} 天没说话了，算一次店铺优惠，本周还没收过', 'Quiet for {n} days: this counts as one of your offers. None this week yet.'],
  'sd.silent_new': ['还没聊过，算一次店铺优惠', 'No chat yet: this counts as one of your offers'],
  'sd.max': ['最多选 {n} 位', 'Up to {n} customers'],
  'sd.send_each': ['分别发给 {n} 位顾客', 'Send to {n} customers, one by one'],
  'sd.each_hint': ['每人一条单独的消息，彼此看不到', 'Each gets a message of their own and cannot see the others'],
  'sd.send': ['发送', 'Send'],
  'sd.sending': ['正在发送…', 'Sending…'],
  'sd.done': ['已发给 {n} 位', 'Sent to {n}'],
  'sd.done_skip': ['已发给 {n} 位，{m} 位跳过', 'Sent to {n}, {m} skipped'],
  'sd.see_who': ['看是谁', 'See who'],
  'sd.close': ['关闭', 'Close'],
  // why someone is left out
  'sd.why_no_account': ['没有登录账号（代客下单留的电话），只能打电话', 'No account (a phone number left on an order): call instead'],
  'sd.why_no_chat': ['还没聊过，也没有 7 天内的订单', 'Never chatted and no order in the last 7 days'],
  'sd.why_blocked': ['被本店拉黑', 'Blocked by your store'],
  'sd.why_muted': ['被平台禁言', 'Muted by the platform'],
  'sd.why_promo_off': ['关闭了所有店铺优惠', 'Turned off offers from all stores'],
  'sd.why_opted_out': ['已退订本店优惠', 'Said no to your offers'],
  'sd.why_week': ['7 天内收过本店优惠，这次会跳过', 'Had one of your offers within 7 days: skipped'],
  'sd.why_day': ['今天收到的店铺优惠已达上限', 'Had as many store offers today as allowed'],
  'sd.why_quota': ['今天的额度用完了，明天再发', 'Today\'s number is used up: send tomorrow'],
  'sd.why_closed': ['本店消息已关闭', 'Your messages are switched off'],
  'sd.why_card': ['卡片已不能发（下架、结束或领完）', 'The card can no longer be sent (off sale, ended or all claimed)'],
  'sd.why_send': ['消息服务器没收到，没发出去', 'The chat server did not take it'],
  'sd.why_stopped': ['发送被停止', 'The sending was stopped'],
  'sd.promo_tag': ['店铺优惠', 'Store offer'],
  // by conditions (§7.2)
  'sd.t_intro': ['按条件挑出最近 {days} 天在本店下过单或聊过天的顾客，每人一条单独的消息。', 'Picks customers who ordered or chatted with your store in the last {days} days; each gets a message of their own.'],
  'sd.f_order': ['最近下过单', 'Ordered within'],
  'sd.f_chat': ['最近聊过天', 'Chatted within'],
  'sd.f_any': ['不限', 'Any time'],
  'sd.f_days': ['{n} 天', '{n} days'],
  'sd.f_min': ['至少下过几单', 'At least this many orders'],
  'sd.f_stored': ['储值会员（有充值余额）', 'Stored-value members (with a balance)'],
  'sd.f_expiring': ['手里有本店 3 天内到期的券', 'Hold a coupon of yours expiring within 3 days'],
  'sd.f_brand': ['品牌', 'Brand'],
  'sd.f_all_brands': ['全部品牌', 'All brands'],
  'sd.count': ['符合条件 {n} 人，会发给 {m} 人，跳过 {k} 人', '{n} match, {m} will get it, {k} skipped'],
  'sd.quota': ['今天还能发 {left} 人（每天 {limit} 人，已发 {used}）', '{left} more today ({limit} a day, {used} sent)'],
  'sd.paused': ['定向发送已暂停到 {day}', 'Sending to conditions is paused until {day}'],
  'sd.paused_brake': ['7 天内退订和举报的人太多，自动暂停', 'Too many customers said no or reported within 7 days'],
  'sd.paused_platform': ['平台暂停', 'Paused by the platform'],
  'sd.quiet': ['晚上 {from}:00 到早上 {to}:00 不发，排到 {to}:00 再发', 'Nothing goes out from {from}:00 to {to}:00; those wait until {to}:00'],
  'sd.preview_line': ['顾客看到的样子', 'What customers see'],
  'sd.confirm': ['确认发给 {n} 位顾客？发出后不能撤回。', 'Send to {n} customers? This cannot be undone.'],
  'sd.target_send': ['发给 {n} 位顾客', 'Send to {n} customers'],
  'sd.target_made': ['已开始发送，在“发送记录”里能看到进度', 'Sending started. Follow it under “Sent”.'],
  'sd.no_perm': ['按条件挑要有“定向发送”权限（店主、经理）', 'Sending by conditions needs the “Targeted sending” permission (owner, manager)'],
  'sd.e_paused': ['本店的定向发送已暂停', 'Your sending to conditions is paused'],
  // the "sent" page
  'sd.nav': ['发送记录', 'Sent'],
  'sd.page_intro': ['“发给顾客”和定向发送的记录。“带来的订单”是点开卡片后 24 小时内在本店下的单，不一定是因为这张卡片。', 'What was sent with “Send to customers”. “Orders” are orders within 24 hours of opening the card, not necessarily because of it.'],
  'sd.empty': ['还没有发送记录。在商品、优惠、领券、充值送那里点“发给顾客”。', 'Nothing sent yet. Use “Send to customers” on a product, an offer, a coupon or a top-up.'],
  'sd.mode_pick': ['挑选顾客', 'Picked'],
  'sd.mode_target': ['定向发送', 'By conditions'],
  'sd.st_sending': ['发送中', 'Sending'],
  'sd.st_paused': ['已暂停', 'Paused'],
  'sd.st_stopped': ['已停止', 'Stopped'],
  'sd.st_done': ['已发完', 'Done'],
  'sd.c_sent': ['已发', 'Sent'],
  'sd.c_pending': ['待发', 'Waiting'],
  'sd.c_skipped': ['跳过', 'Skipped'],
  'sd.c_opened': ['点开', 'Opened'],
  'sd.c_claimed': ['领券', 'Claimed'],
  'sd.c_orders': ['带来的订单', 'Orders'],
  'sd.c_optout': ['退订', 'Said no'],
  'sd.c_reported': ['举报', 'Reported'],
  'sd.pause': ['暂停', 'Pause'],
  'sd.resume': ['继续', 'Resume'],
  'sd.stop': ['停止', 'Stop'],
  'sd.stop_confirm': ['停止后没发的都不再发，确定？', 'Stop and send no more?'],
  'sd.detail': ['明细', 'Details'],
  'sd.who': ['顾客', 'Customer'],
  'sd.state': ['状态', 'State'],
  'sd.by': ['{name} 发', 'By {name}'],
  'sd.t_sent': ['已发', 'Sent'],
  'sd.t_pending': ['待发', 'Waiting'],
  'sd.t_skipped': ['跳过', 'Skipped'],
  'sd.t_failed': ['没发出', 'Failed'],
  // the customer (§8.3)
  'mst.promo_line': ['店铺优惠', 'Store offer'],
  'mst.no_more': ['不再接收', 'No more'],
  'mst.no_more_q': ['不再接收{store}的优惠？店员的普通消息和订单消息不受影响。', 'No more offers from {store}? Messages about your orders and staff replies still come.'],
  'mst.no_more_done': ['你已不再接收{store}的优惠，可以在“我的 → 消息设置”里恢复', 'No more offers from {store}. You can undo this in My → Message settings.'],
  'mst.title': ['消息设置', 'Message settings'],
  'mst.promo_on': ['接收店铺优惠', 'Get offers from stores'],
  'mst.promo_hint': ['你下过单或聊过天的店铺，偶尔会发来优惠和新品。关掉后所有店铺都不再发。', 'Stores you ordered from or chatted with may send an offer now and then. Turn off to get none.'],
  'mst.optouts': ['已退订的店铺', 'Stores you said no to'],
  'mst.optouts_none': ['没有退订的店铺', 'None'],
  'mst.restore': ['恢复接收', 'Get them again'],
  'mst.report_optout': ['同时不再接收本店优惠', 'Also no more offers from this store'],
})
