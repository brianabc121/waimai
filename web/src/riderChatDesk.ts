// Conversations between customers and riders as the store and the platform
// see them (docs/RIDER_CHAT_DESIGN.md §7): read only.
import { get, post } from './api'
import { extend, t } from './i18n'
import { mmss, riderLine, type RiderChat, type RiderMsg } from './riderChat'

export interface RiderChatRow {
  order_id: number; public_no: string; branch_id: number; branch: string; store: string; customer: string
  rider: string; rider_id: number; last_kind: string; last_text: string; last_sender: string; last_at: string
  count: number; state: 'delivering' | 'open' | 'closed'; closes_at: string | null; missed: number; reports: number
}
export interface RiderChatList { chats: RiderChatRow[]; total: number; riders?: { id: number; name: string }[]; reported: number
  counts?: { active: number; closed: number; missed: number } }
export interface RiderChatQuery { q?: string; state?: '' | 'active' | 'closed'; missed?: boolean; reported?: boolean; rider?: number; page?: number; brand?: number | null; branch_id?: number; page_size?: number; counts?: boolean }
export interface RiderChatReportRow { id: number; reported_by: 'customer' | 'rider'; reason: string; detail: string; created_at: string; resolved_at: string | null }
export interface AdminRiderChat extends RiderChat { branch_id: number; reports: RiderChatReportRow[]; chat_off: boolean }

function qs(f: RiderChatQuery): string {
  const p = new URLSearchParams()
  if (f.q?.trim()) p.set('q', f.q.trim())
  if (f.state) p.set('state', f.state)
  if (f.missed) p.set('missed', '1')
  if (f.reported) p.set('reported', '1')
  if (f.rider) p.set('rider', String(f.rider))
  if (f.page && f.page > 1) p.set('page', String(f.page))
  if (f.brand) p.set('brand', String(f.brand))
  if (f.branch_id) p.set('branch_id', String(f.branch_id))
  if (f.page_size) p.set('page_size', String(f.page_size))
  if (f.counts) p.set('counts', '1')
  const s = p.toString()
  return s ? '?' + s : ''
}

export const storeRiderChats = (bid: number, f: RiderChatQuery) => get<RiderChatList>(`/merchant/branches/${bid}/rider-chats${qs(f)}`)
// since (the "now" of the last read) brings what was recalled or reacted to meanwhile (review 58fcf7d L40)
export const storeRiderChat = (bid: number, order: number, after = 0, since = 0) =>
  get<RiderChat>(`/merchant/branches/${bid}/rider-chats/${order}?after=${after}` + (after && since ? `&since=${since}` : ''))
export const adminRiderChats = (f: RiderChatQuery) => get<RiderChatList>(`/admin/rider-chats${qs(f)}`)
export const adminRiderChat = (order: number, after = 0, since = 0) =>
  get<AdminRiderChat>(`/admin/rider-chats/${order}?after=${after}` + (after && since ? `&since=${since}` : ''))
export const adminRiderChatResolve = (order: number) => post(`/admin/rider-chats/${order}/resolve`)
export const adminRiderChatOff = (order: number, off: boolean) => post(`/admin/rider-chats/${order}/rider-off`, { off })

// what a call in the conversation came to, told to someone who was in neither side
export function deskCallLine(m: RiderMsg): string {
  const who = t(m.sender === 'rider' ? 'rcd.by_rider' : 'rcd.by_customer')
  if (m.body === 'ok') return t('rcd.call_ok', { who, t: mmss(m.sec ?? 0) })
  if (m.body === 'dropped') return t('rcd.call_dropped', { who, t: mmss(m.sec ?? 0) })
  if (m.body === 'declined') return t('rcd.call_declined', { who })
  return t('rcd.call_missed', { who })
}

// a conversation's last line in a list
export function deskLastLine(c: RiderChatRow): string {
  if (!c.last_kind) return t('rc.none_yet')
  const who = c.last_sender === 'rider' ? t('rc.rider') : c.last_sender === 'customer' ? t('rc.customer') : ''
  const body = c.last_kind === 'call' ? t('rc.kind_call') : riderLine(c.last_kind, c.last_text)
  return who ? t('rcd.last', { who, body }) : body
}

// counts for the side panel
export function deskStats(list: RiderMsg[]) {
  let customer = 0, rider = 0, calls = 0, missed = 0
  for (const m of list) {
    if (m.kind === 'call') { calls++; if (m.body !== 'ok' && m.body !== 'dropped') missed++ }
    else if (m.sender === 'customer') customer++
    else if (m.sender === 'rider') rider++
  }
  return { customer, rider, calls, missed }
}

extend({
  'rcd.sub': ['顾客和骑手关于订单的聊天，只能查看', 'What customers and riders wrote about orders, read only'],
  'rcd.readonly': ['只读：这是骑手和顾客的会话，商家不能在这里发消息。要联系顾客请用“客户消息”。', 'Read only: this is between the rider and the customer, and the store cannot write here. To reach the customer, use Customer messages.'],
  'rcd.search': ['订单号、顾客、骑手', 'Order number, customer, rider'],
  'rcd.f_all': ['全部', 'All'], 'rcd.f_active': ['进行中', 'Active'], 'rcd.f_closed': ['已关闭', 'Closed'],
  'rcd.f_missed': ['有未接通话', 'Missed calls'], 'rcd.f_rider': ['全部骑手', 'All riders'],
  'rcd.st_delivering': ['配送中', 'Delivering'], 'rcd.st_open': ['已送达，{t} 关闭', 'Delivered, closes {t}'], 'rcd.st_closed': ['已关闭', 'Closed'],
  'rcd.none': ['还没有骑手会话', 'No rider conversations yet'],
  'rcd.pick': ['选一个会话查看', 'Pick a conversation'],
  'rcd.who_rider': ['骑手 {name}', 'Rider {name}'], 'rcd.who_customer': ['顾客 {name}', 'Customer {name}'],
  'rcd.by_rider': ['骑手', 'The rider'], 'rcd.by_customer': ['顾客', 'The customer'],
  'rcd.call_ok': ['{who}发起语音通话，通话 {t}', '{who} called, the call lasted {t}'],
  'rcd.call_dropped': ['{who}发起语音通话，{t} 后中断', '{who} called, it dropped after {t}'],
  'rcd.call_declined': ['{who}发起语音通话，对方拒绝', '{who} called, the call was declined'],
  'rcd.call_missed': ['{who}发起语音通话，没有接通', '{who} called, nobody answered'],
  'rcd.order': ['订单', 'Order'], 'rcd.view_order': ['查看订单', 'View order'],
  'rcd.customer': ['顾客', 'Customer'], 'rcd.contact_customer': ['在客户消息里联系顾客', 'Contact in Customer messages'],
  'rcd.rider': ['骑手', 'Rider'], 'rcd.call_rider': ['打电话给骑手', 'Call the rider'],
  'rcd.stats': ['这个会话', 'This conversation'],
  'rcd.stat_msgs': ['顾客 {a} 条、骑手 {b} 条', 'Messages: customer {a}, rider {b}'],
  'rcd.stat_calls': ['语音通话 {n} 次，未接通 {m} 次', '{n} calls, {m} not answered'],
  'rcd.missed_n': ['未接 {n}', '{n} missed'],
  'rcd.open_chat': ['查看骑手会话', 'View rider chat'],
  'rcd.last': ['{who}：{body}', '{who}: {body}'],
  // the store's page in the customer messages' look: tabs, numbers on top and on the empty side, the right's blocks
  'rcd.f_missed2': ['未接通话', 'Missed calls'],
  'rcd.pill_missed': ['{n} 个会话有未接通话', '{n} with missed calls'], 'rcd.pill_active': ['{n} 个进行中', '{n} going on'],
  'rcd.w_active': ['个会话进行中', 'going on'], 'rcd.w_missed': ['个会话有未接通话', 'with a missed call'], 'rcd.w_closed': ['个会话已关闭', 'closed'],
  'rcd.contact_short': ['联系顾客', 'Contact customer'],
  'rcd.readonly_short': ['只读：这是骑手和顾客的会话，商家不能在这里发消息。', 'Read only: this is between the rider and the customer, and the store cannot write here.'],
  'rcd.people': ['顾客和骑手', 'Customer and rider'],
  'rcd.s_customer': ['顾客消息', 'Customer'], 'rcd.s_rider': ['骑手消息', 'Rider'], 'rcd.s_calls': ['通话', 'Calls'], 'rcd.s_missed': ['未接通', 'Missed'],
})
