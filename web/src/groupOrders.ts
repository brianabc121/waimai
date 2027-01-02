// Group orders in the groups customers make (docs/USER_GROUP_DESIGN.md
// §11.2, §12; internal/app/group_orders.go): a member starts one as a
// message of kind gorder, the members add their own goods on the store's
// page, its starter orders and pays, and everyone reads what they owe the
// starter. Every amount here is the server's: the pages add nothing up.
import { ApiError, del, get, post, put } from './api'
import { extend, money, t } from './i18n'
import { ownError } from './ownGroups'
import type { LineNoteTag, LineOption } from './types'
import './groupOrderStrings'

export type GOrderState = 'open' | 'closed' | 'ordered' | 'cancelled' | 'void'
// a group order on its message
export interface GOrderCard {
  id: number; store: string; logo?: string; service_type: 'delivery' | 'pickup'; note?: string
  state: GOrderState; closes_at: string
  // people: how many put goods into it; mine: the reader is one of them; starter: the reader started it
  people: number; mine?: boolean; starter?: boolean
  currency?: string
  // once ordered: the order's number and what the reader owes the starter now (the starter: what the others owe them together)
  order_no?: string; due?: number
  // its starter treats everyone: nobody owes them (docs/MERCHANT_GROUP_ORDER_DESIGN.md FX9, FX10)
  treat?: boolean
}
export interface GOrderLine {
  id?: number; item_id: number; name: string; name_en?: string; qty: number; unit_price: number; line_total: number
  options: LineOption[]; note?: string; note_tags?: LineNoteTag[]; gift?: boolean
  // once ordered: portions refunded; the line was taken off the order
  back?: number; gone?: boolean
}
export interface GOrderPerson {
  // pos: where they stand in it (0 is its starter), for the starter's buttons; handle: their community page (to its group alone)
  // lv: their level as others see it (docs/USER_LEVEL_DESIGN.md §9.4), to its group alone like the handle
  pos: number; handle?: string; name: string; avatar?: boolean; lv?: number; me?: boolean; starter?: boolean
  lines: GOrderLine[]; subtotal: number
  // once ordered: their goods after the offers shared onto them, their part of the fees, what they owe now, and what it was when placed (when it changed)
  goods: number; share: number; due: number; was?: number
  // the starter noted their part as received (the starter and they themselves see it)
  paid?: boolean
  // on a treat: what their part came to, which nobody owes (the starter alone sees it)
  spent?: number
}
// one who came in and has nothing in it (the starter alone sees them, to put them out)
export interface GOrderGuest { id: number; name: string }
// awaiting_payer: a friend was asked to pay it first, and the store does not see it yet
export interface GOrderOrder { public_no: string; status: string; awaiting_payer?: boolean; placed_at: string; total: number; refunded?: number; whole: number; token?: string }
export interface GOrderItem { item_id: number; qty: number; option_ids?: number[] | null; note?: string; note_tag_ids?: number[] | null }
// a group order's page
export interface GOrderView extends GOrderCard {
  // group_id 0 and group_name '': in no group, or the reader is not of it
  group_id: number; group_name: string; slug?: string; void_at?: string; can_add?: boolean
  people_list: GOrderPerson[]; came?: GOrderGuest[]; my_items: GOrderItem[]; subtotal: number; address_id?: number; order?: GOrderOrder
  // place: where it goes, the place's name alone; origin: started in a group or on a store's page
  place?: string; origin: 'group' | 'store'
  // the names its starter and the reader go by in it
  starter_name: string; my_nick?: string
  // on a treat, the most each other one may add (in the smallest unit)
  cap?: number
  // its link (the starter alone): /go/<code>, and whether it lets people in
  code?: string; link_on?: boolean
}
export interface GOrderIn {
  store: number; service_type: 'delivery' | 'pickup'; address_id?: number | null; minutes: number; note: string
  // 我请客 and the most each other one adds (docs/MERCHANT_GROUP_ORDER_DESIGN.md FX9)
  treat?: boolean; cap?: number
  // started from the store's 拼单码 (SJ31): counted on its desk
  code?: string
}
// a group order's link as the one who opens it reads it (FX5, FX8)
export interface GoLinkView {
  id: number
  // in: of it already; join: may come in; sign_in: may come in once signed in; out: put out; no: why says why
  // run: the link is a store's 拼单 (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ14), read in run
  seat: 'in' | 'join' | 'sign_in' | 'out' | 'no' | 'run'
  run?: import('./runs').RunPublic
  why?: 'closed' | 'full' | 'link_off' | 'over'
  nick?: string
  order?: GOrderView
}

// how long one may take goods for, in minutes
export const GORDER_MINUTES = [15, 30, 60, 120]
export const GORDER_NOTE_MAX = 60

const G = '/customer/group-orders'
export const groupOrder = (id: number) => get<GOrderView>(`${G}/${id}`)
export const groupOrderCards = (gid: number, ids: number[]) => get<{ group_orders: GOrderCard[] }>(`/customer/own-groups/${gid}/group-orders?ids=${ids.join(',')}`)
export const setMyGroupLines = (id: number, items: GOrderItem[]) => put<GOrderView>(`${G}/${id}/mine`, { items })
export const closeGroupOrder = (id: number) => post<GOrderView>(`${G}/${id}/close`)
export const cancelGroupOrder = (id: number) => post<GOrderView>(`${G}/${id}/cancel`)
export const removeGroupLine = (id: number, line: number) => del<GOrderView>(`${G}/${id}/lines/${line}`)
export const markGroupPaid = (id: number, pos: number, paid: boolean) => post<GOrderView>(`${G}/${id}/paid`, { pos, paid })
// out of a group (docs/MERCHANT_GROUP_ORDER_DESIGN.md §10)
export const startGroupOrder = (p: GOrderIn) => post<GOrderView>(G, p)
export const goLink = (code: string) => get<GoLinkView>(`/go-links/${encodeURIComponent(code)}`)
export const goJoin = (code: string, nick: string) => post<GOrderView>(`/customer/go-links/${encodeURIComponent(code)}/join`, { nick })
export const setGroupNick = (id: number, nick: string) => post<GOrderView>(`${G}/${id}/nick`, { nick })
export const setGroupLink = (id: number, on: boolean) => post<GOrderView>(`${G}/${id}/link`, { on })
export const resetGroupLink = (id: number) => post<GOrderView>(`${G}/${id}/link/reset`)
export const putOutOfGroupOrder = (id: number, pos: number) => post<GOrderView>(`${G}/${id}/out`, { pos })
export const putGuestOut = (id: number, came: number) => post<GOrderView>(`${G}/${id}/out`, { came })
// the link, on the address it was started on (FX3)
export const goLinkUrl = (code: string) => `${location.origin}/go/${code}`
export const GORDER_NICK_MAX = 12

// one's own group orders still open, as starting one more is refused over
// them: their pages are where they are ordered or cancelled
export interface GOrderOpen { id: number; store: string }
export const gorderOpenOf = (e: unknown): GOrderOpen[] => e instanceof ApiError && e.code === 'GORDER_MANY' && Array.isArray(e.details?.open) ? e.details.open as GOrderOpen[] : []

// what went wrong, in the reader's words; cur is the store's money, for a cap
export function gorderError(e: unknown, cur?: string): string {
  if (e instanceof ApiError) {
    if (e.code === 'GORDER_CAP') return t('ug.go.e.GORDER_CAP', { amt: money(Number(e.details?.cap) || 0, cur) })
    const key = 'ug.go.e.' + e.code, s = t(key)
    if (s !== key) return s
    if (e.code === 'ITEM_UNAVAILABLE') return t('unavailable')
    if (e.code === 'STORE_CLOSED') return t('closed')
    if (e.code === 'ONLINE_OFF') return t('sf.look_only')
  }
  return ownError(e)
}
// the one line that says how a group order stands
export function gorderLine(c: GOrderCard, time: (at: string) => string): string {
  switch (c.state) {
    case 'open': return t('ug.go.st.open', { time: time(c.closes_at) })
    case 'closed': return t('ug.go.st.closed')
    case 'ordered': return t('ug.go.st.ordered', { no: c.order_no ?? '' })
    case 'cancelled': return t('ug.go.st.cancelled')
    default: return t('ug.go.st.void')
  }
}

extend({
  'ug.go.st.open': ['{time} 截止', 'Closes at {time}'],
  'ug.go.st.closed': ['已截止，等发起人下单', 'Closed; waiting for the starter to order'],
  'ug.go.st.ordered': ['已下单 · {no}', 'Ordered · {no}'],
  'ug.go.st.cancelled': ['已取消', 'Cancelled'],
  'ug.go.st.void': ['没有下单，已作废', 'Not ordered in time'],
  'ug.go.way_delivery': ['外卖', 'Delivery'],
  'ug.go.way_pickup': ['自取', 'Pickup'],
  'ug.go.people': ['{n} 人加了商品', '{n} added goods'],
  'ug.go.nobody': ['还没有人加商品', 'Nobody has added anything yet'],
  'ug.go.add_mine': ['加我的', 'Add mine'],
  'ug.go.change_mine': ['改我的', 'Change mine'],
  'ug.go.open': ['看看', 'Open'],
  'ug.go.you_owe': ['你应给发起人 {amt}', 'You owe the starter {amt}'],
  'ug.go.owed_you': ['大家一共应给你 {amt}', 'The others owe you {amt} in all'],
  'ug.go.to_checkout': ['去结算', 'Check out'],
  // starting one
  'ug.go.new': ['发起拼单', 'Start a group order'],
  'ug.go.store': ['点哪家店', 'Which store'],
  'ug.go.store_pick': ['选店铺', 'Pick a store'],
  'ug.go.store_change': ['换一家', 'Change'],
  'ug.go.stores_title': ['选一家店', 'Pick a store'],
  'ug.go.stores_none': ['还没有关注或点过单的店铺。先去店铺页点“关注”，或者在店铺页点“复制卡片”再回来。',
    'No stores followed or ordered from yet. Follow a store on its page, or tap "Copy card" on a store page and come back.'],
  'ug.go.how': ['怎么拿', 'Delivery or pickup'],
  'ug.go.where': ['送到哪（用你的收货地址）', 'Deliver to (one of your addresses)'],
  'ug.go.no_address': ['你还没有收货地址。先到“我的 → 收货地址”加一个，或者选自取。', 'You have no saved address yet. Add one under Me → Addresses, or choose pickup.'],
  'ug.go.minutes': ['多久后截止', 'Closes in'],
  'ug.go.m15': ['15 分钟', '15 min'],
  'ug.go.m30': ['30 分钟', '30 min'],
  'ug.go.m60': ['1 小时', '1 hour'],
  'ug.go.m120': ['2 小时', '2 hours'],
  'ug.go.note': ['说一句（可不写）', 'A line for the group (optional)'],
  'ug.go.note_ph': ['比如：12 点前下单，要的快加', 'e.g. Ordering before noon, add yours soon'],
  'ug.go.pay_hint': ['你先付整单的钱，下单后页面会算好每人应给你多少。平台不经手这笔钱。',
    'You pay for the whole order; afterwards the page shows what each person owes you. The platform does not handle that money.'],
  'ug.go.send': ['发到群里', 'Send to the group'],
  'ug.go.need_store': ['先选一家店', 'Pick a store first'],
  'ug.go.need_address': ['先选送到哪', 'Choose where it goes first'],
  // its page
  'ug.go.page_from': ['「{group}」的拼单', 'Group order in "{group}"'],
  'ug.go.starter': ['发起人', 'Starter'],
  'ug.go.sub': ['小计 {amt}', 'Subtotal {amt}'],
  'ug.go.total_now': ['商品一共 {amt}', 'Goods so far {amt}'],
  'ug.go.total_hint': ['配送费、优惠和税在发起人结算时算，下单后这里写每人应给多少。', 'Fees, offers and tax are worked out when the starter checks out; after that this page says what each person owes.'],
  'ug.go.none_yet': ['还没加商品', 'Nothing added yet'],
  'ug.go.came': ['进来了，还没加商品', 'Came in, nothing added yet'],
  'ug.go.remove': ['删掉', 'Remove'],
  'ug.go.remove_ask': ['把「{name}」从拼单里删掉？', 'Remove "{name}" from the group order?'],
  'ug.go.cancel': ['取消拼单', 'Cancel group order'],
  'ug.go.cancel_ask': ['取消这张拼单？大家加的商品都会清掉。', 'Cancel this group order? Everything added will be cleared.'],
  'ug.go.close_ask': ['现在截止并去结算？截止后大家不能再加商品。', 'Close it now and check out? Nobody can add goods after that.'],
  'ug.go.void_at': ['{time} 前不下单会自动作废', 'Void unless ordered by {time}'],
  'ug.go.order_no': ['订单 {no}', 'Order {no}'],
  'ug.go.see_order': ['看订单', 'View order'], 'ug.go.waits_payer': ['等朋友付款', 'Waiting for a friend to pay'],
  'ug.go.order_total': ['订单应付 {amt}', 'Order total {amt}'],
  'ug.go.refunded': ['已退款 {amt}', 'Refunded {amt}'],
  'ug.go.due': ['应给 {amt}', 'Owes {amt}'],
  'ug.go.own_part': ['自己那份 {amt}', 'Own part {amt}'],
  'ug.go.was': ['原来 {amt}', 'Was {amt}'],
  'ug.go.paid': ['已收到', 'Received'],
  'ug.go.paid_you': ['发起人已记“已收到”', 'The starter marked it received'],
  'ug.go.back_n': ['已退 {n} 份', '{n} refunded'],
  'ug.go.gone': ['已退货', 'Taken off'],
  'ug.go.gift': ['赠送', 'Free'],
  'ug.go.dead': ['订单已取消，谁也不用给谁钱。', 'The order was cancelled; nobody owes anything.'],
  'ug.go.pay_self': ['平台不经手这笔钱，请自己转给发起人。', 'The platform does not handle this money: pay the starter yourself.'],
  // who pays (docs/MERCHANT_GROUP_ORDER_DESIGN.md FX9)
  'ug.go.who_pays': ['谁付钱', 'Who pays'],
  'ug.go.pay_split': ['我先付，大家把自己那份给我', 'I pay, everyone pays me back their part'],
  'ug.go.pay_treat': ['我请客', 'It is my treat'],
  'ug.go.cap': ['每人最多（可不填）', 'At most per person (optional)'],
  'ug.go.cap_hint': ['按加进来的商品原价算，含规格加料，不含配送费和优惠。', 'Counted at the goods\' own prices with their options, without fees or offers.'],
  'ug.go.cap_bad': ['每人最多要写一个大于 0 的金额', 'Write an amount above 0'],
  'ug.go.treat_hint': ['你请客：下单后大家不用给你钱，只有你看得到每个人点了多少。发起后不能改。',
    'Your treat: nobody pays you back, and only you see what each person ordered. It cannot be changed once started.'],
  'ug.go.start_link': ['发起，拿链接', 'Start and get the link'],
  // its page, out of a group (FX5–FX7, FX10)
  'ug.go.page_alone': ['{name} 的拼单', '{name}\'s group order'],
  'ug.go.treat_line': ['{name} 请客，不用给钱', '{name} is treating: nobody pays'],
  'ug.go.treat_you': ['你请客，大家不用给你钱', 'Your treat: nobody owes you'],
  'ug.go.treat_card': ['发起人请客，不用给钱', 'The starter is treating: nobody pays'],
  'ug.go.cap_line': ['每人最多 {amt}', 'At most {amt} each'],
  'ug.go.place': ['送到 {place}', 'To {place}'],
  'ug.go.no_add': ['你现在不能往这张拼单加商品', 'You cannot add to this group order now'],
  'ug.go.out': ['移出', 'Remove'],
  'ug.go.out_ask': ['把 {name} 移出这张拼单？他加的商品会删掉，也不能再用链接进来。',
    'Remove {name} from this group order? What they added is deleted and the link will not let them in again.'],
  'ug.go.invite': ['拉人：链接和二维码', 'Invite: link and QR code'],
  'ug.go.my_nick': ['我在拼单里叫 {name}', 'In this group order I am {name}'],
  'ug.go.nick_change': ['改名字', 'Change name'],
  'ug.go.nick_ask': ['你在这张拼单里叫什么（2–12 个字）', 'Your name in this group order (2–12 characters)'],
  // its invitation
  'ug.go.inv_title': ['邀请一起拼单', 'Invite to the group order'],
  'ug.go.inv_new': ['拼单发起了。把链接发给要一起点的人，或者让他们扫二维码。', 'Your group order is started. Send the link to the people ordering with you, or let them scan the QR code.'],
  'ug.go.inv_words': ['一起在 {store} 拼单，{time} 截止', 'Order together from {store}, closes at {time}'],
  'ug.go.inv_scan': ['扫码加入拼单，不用进群', 'Scan to join the group order, no group needed'],
  'ug.go.inv_to_group': ['发到我的群聊', 'Send to my group'],
  'ug.go.inv_groups': ['发到哪个群', 'Which group'],
  'ug.go.inv_groups_none': ['你还没有自己的群聊', 'You are not in a group of your own yet'],
  'ug.go.inv_sent': ['已发到群里', 'Sent to the group'],
  'ug.go.link_on': ['链接可以进人', 'The link lets people in'],
  'ug.go.link_on_h': ['关掉以后，还没进来的人用这个链接进不来；已经进来的照常。', 'Turned off, people who have not come in cannot use the link; those in stay.'],
  'ug.go.link_reset': ['换一个链接', 'New link'],
  'ug.go.link_reset_ask': ['换一个链接？旧链接马上不能用。', 'Make a new link? The old one stops working at once.'],
  'ug.go.link_reset_done': ['已换新链接', 'New link made'],
  'ug.go.to_page': ['去拼单页', 'Open the group order'],
  // its link opened (FX5, FX8)
  'ug.go.ln_join': ['加入拼单', 'Join the group order'],
  'ug.go.ln_sign_in': ['登录后加入', 'Sign in to join'],
  'ug.go.ln_nick': ['起个拼单昵称', 'Pick a name for this group order'],
  'ug.go.ln_nick_h': ['只在这张拼单里用，2–12 个字。不用进群，也看不到群聊。', 'Used in this group order only, 2–12 characters. You do not join any group.'],
  'ug.go.ln_closed': ['已经截止，只能看看', 'Closed: you can only look'],
  'ug.go.ln_full': ['这张拼单人满了', 'This group order is full'],
  'ug.go.ln_over': ['这张拼单已经结束', 'This group order is over'],
})
