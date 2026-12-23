// Group orders in the groups customers make (docs/USER_GROUP_DESIGN.md
// §11.2, §12; internal/app/group_orders.go): a member starts one as a
// message of kind gorder, the members add their own goods on the store's
// page, its starter orders and pays, and everyone reads what they owe the
// starter. Every amount here is the server's: the pages add nothing up.
import { ApiError, del, get, post, put } from './api'
import { extend, t } from './i18n'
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
}
export interface GOrderLine {
  id?: number; item_id: number; name: string; name_en?: string; qty: number; unit_price: number; line_total: number
  options: LineOption[]; note?: string; note_tags?: LineNoteTag[]; gift?: boolean
  // once ordered: portions refunded; the line was taken off the order
  back?: number; gone?: boolean
}
export interface GOrderPerson {
  handle?: string; name: string; avatar?: boolean; me?: boolean; starter?: boolean
  lines: GOrderLine[]; subtotal: number
  // once ordered: their goods after the offers shared onto them, their part of the fees, what they owe now, and what it was when placed (when it changed)
  goods: number; share: number; due: number; was?: number
  // the starter noted their part as received (the starter and they themselves see it)
  paid?: boolean
}
export interface GOrderOrder { public_no: string; status: string; placed_at: string; total: number; refunded?: number; whole: number; token?: string }
export interface GOrderItem { item_id: number; qty: number; option_ids?: number[] | null; note?: string; note_tag_ids?: number[] | null }
// a group order's page
export interface GOrderView extends GOrderCard {
  group_id: number; group_name: string; slug?: string; void_at?: string; can_add?: boolean
  people_list: GOrderPerson[]; my_items: GOrderItem[]; subtotal: number; address_id?: number; order?: GOrderOrder
}
export interface GOrderIn { store: number; service_type: 'delivery' | 'pickup'; address_id?: number | null; minutes: number; note: string }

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
export const markGroupPaid = (id: number, handle: string, paid: boolean) => post<GOrderView>(`${G}/${id}/paid`, { handle, paid })

// what went wrong, in the reader's words
export function gorderError(e: unknown): string {
  if (e instanceof ApiError) {
    const key = 'ug.go.e.' + e.code, s = t(key)
    if (s !== key) return s
    if (e.code === 'ITEM_UNAVAILABLE') return t('unavailable')
    if (e.code === 'STORE_CLOSED') return t('closed')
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
  'ug.go.stores_none': ['还没有收藏或点过单的店铺。先去店铺页点“收藏”，或者在店铺页点“复制卡片”再回来。',
    'No stores kept or ordered from yet. Keep a store on its page, or tap "Copy card" on a store page and come back.'],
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
  'ug.go.remove': ['删掉', 'Remove'],
  'ug.go.remove_ask': ['把「{name}」从拼单里删掉？', 'Remove "{name}" from the group order?'],
  'ug.go.cancel': ['取消拼单', 'Cancel group order'],
  'ug.go.cancel_ask': ['取消这张拼单？大家加的商品都会清掉。', 'Cancel this group order? Everything added will be cleared.'],
  'ug.go.close_ask': ['现在截止并去结算？截止后大家不能再加商品。', 'Close it now and check out? Nobody can add goods after that.'],
  'ug.go.void_at': ['{time} 前不下单会自动作废', 'Void unless ordered by {time}'],
  'ug.go.left_group': ['你已经不在这个群里，不能再加商品', 'You are no longer in this group and cannot add goods'],
  'ug.go.order_no': ['订单 {no}', 'Order {no}'],
  'ug.go.see_order': ['看订单', 'View order'],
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
})
