// A customer and the rider who carries their order write to each other
// (docs/RIDER_CHAT_DESIGN.md). One conversation per order; both sides use the
// same page (views/chat/RiderChat.vue) over this system's own API.
import { ApiError, get, post, upload } from './api'
import { describeChat } from './chat'
import { extend, t } from './i18n'
import { shrink } from './photo'
import { toUnicode } from './zawgyi'

export type RiderSide = 'customer' | 'rider' | 'staff'
export interface RiderMsg {
  id: number; sender: 'customer' | 'rider' | 'system'; rider_name?: string
  kind: 'text' | 'quick' | 'image' | 'voice' | 'video' | 'call' | 'event'
  body: string; url?: string; poster_url?: string; sec?: number; client_id?: string; sent_at: string
}
export interface RiderPeer { name: string; phone: string }
export interface RiderChat {
  order_id: number; public_no: string; store: string; token?: string; side: RiderSide
  open: boolean; delivering: boolean; closes_at: string | null; can_send: boolean
  why: '' | 'closed' | 'replaced' | 'blocked' | 'readonly'
  peer: RiderPeer; customer?: RiderPeer; rider?: RiderPeer
  peer_read_id: number; unread: number; quick: string[]; window_hours: number; messages: RiderMsg[]
}
export interface RiderChatCard {
  order_id: number; token?: string; public_no: string; store: string; peer: string
  last_kind: string; last_text: string; last_sender: string; last_at: string; unread: number; open: boolean
}
// what an order carries about its conversation
export interface RiderChatBrief { open: boolean; unread: number }

// The customer names the order by the token of its page, the rider by its number.
export const riderChatBase = (side: RiderSide, order: string | number) =>
  side === 'customer' ? `/customer/rider-chat/${order}` : `/rider/chat/${order}`
export const riderChatLive = (side: RiderSide) => side === 'customer' ? '/customer/events' : '/rider/events'
export const riderChat = (base: string, after = 0) => get<RiderChat>(`${base}?after=${after}`)
export const riderChats = (side: RiderSide) => get<{ chats: RiderChatCard[] }>(side === 'customer' ? '/customer/rider-chats' : '/rider/chats')
export const riderChatRead = (base: string) => post(`${base}/read`)

export const clientId = () => Date.now().toString(36) + Math.random().toString(36).slice(2, 10)

// riderChatError turns a refusal into words.
export function riderChatError(e: unknown): string {
  const code = e instanceof ApiError ? e.code : ''
  if (code === 'RIDER_CHAT_CLOSED') return t('rc.closed')
  if (code === 'RIDER_CHAT_REPLACED') return t('rc.replaced')
  if (code === 'RIDER_CHAT_BLOCKED') return t('rc.undelivered')
  if (code === 'FILE_TOO_LARGE') return describeChat('BAD_IMAGE')
  return describeChat(code || 'CHAT_DOWN')
}

export async function sendRiderText(base: string, text: string, client_id: string) {
  // Zawgyi-encoded Burmese is stored as Unicode, like everything customers write
  const fixed = await toUnicode({ text }).then(r => r.body.text, () => text)
  return post<RiderMsg>(`${base}/messages`, { kind: 'text', text: fixed, client_id })
}
export const sendRiderQuick = (base: string, code: string, client_id: string) =>
  post<RiderMsg>(`${base}/messages`, { kind: 'quick', code, client_id })
export async function sendRiderImage(base: string, file: File, client_id: string) {
  let small: Blob
  try { small = await shrink(file) } catch { throw new ApiError(0, 'BAD_IMAGE', describeChat('BAD_IMAGE')) }
  const { token } = await upload<{ token: string }>(`${base}/images`, small)
  return post<RiderMsg>(`${base}/messages`, { kind: 'image', token, client_id })
}

// riderLine is what a message says in one line, in the reader's language.
export function riderLine(kind: string, body: string): string {
  switch (kind) {
    case 'text': return body
    case 'quick': return t('rc.q.' + body)
    case 'event': return t('rc.ev.' + body)
    case 'image': return t('ch.kind_image')
    default: return t('rc.kind_' + kind)
  }
}
export function riderLastLine(c: RiderChatCard, self: RiderSide): string {
  if (!c.last_kind) return t(c.open ? 'rc.none_yet' : 'rc.closed_short')
  const body = riderLine(c.last_kind, c.last_text)
  return c.last_sender === self ? t('ch.you') + body : body
}

extend({
  'rc.title': ['联系骑手', 'Contact rider'], 'rc.contact_customer': ['联系顾客', 'Message customer'],
  'rc.history': ['聊天记录', 'Chat history'],
  'rc.rider': ['骑手', 'Rider'], 'rc.customer': ['顾客', 'Customer'], 'rc.order': ['订单 {no}', 'Order {no}'],
  'rc.privacy': ['为了处理投诉，商家和平台可以查看这里的聊天记录。', 'The store and the platform can read this conversation to handle complaints.'],
  'rc.open_note': ['配送途中和送达后 {h} 小时内都可以在这里联系。', 'You can write here during the delivery and for {h} hours after it.'],
  'rc.closes': ['会话将在 {t} 关闭', 'This conversation closes at {t}'],
  'rc.closed': ['会话已关闭，只能查看聊天记录', 'This conversation is closed. You can still read it.'],
  'rc.closed_short': ['会话已关闭', 'Conversation closed'], 'rc.none_yet': ['还没有消息', 'No messages yet'],
  'rc.replaced': ['这张订单已改派给其他骑手，只能查看之前的聊天记录', 'Another rider has this order now. You can read what was written before.'],
  'rc.blocked': ['你已拉黑对方，解除后才能发消息', 'You blocked this person. Unblock to write again.'],
  'rc.undelivered': ['消息没有送达', 'The message could not be delivered'],
  'rc.start': ['还没有消息。可以告诉骑手怎么找到你。', 'No messages yet. Tell the rider how to find you.'],
  'rc.start_rider': ['还没有消息。可以告诉顾客你到哪了。', 'No messages yet. Tell the customer where you are.'],
  'rc.quick': ['常用句', 'Quick phrases'], 'rc.call_phone': ['拨打电话', 'Call by phone'],
  'rc.was_rider': ['前一位骑手 {name}', 'Earlier rider {name}'],
  'rc.q.arrived': ['我到了', 'I have arrived'], 'rc.q.downstairs': ['我在楼下', 'I am downstairs'],
  'rc.q.at_door': ['已放在门口', 'I left it at the door'], 'rc.q.come_down': ['请下来取一下', 'Please come down to get it'],
  'rc.q.cant_find': ['找不到地址，请告诉我怎么走', 'I cannot find the address. Please tell me the way.'],
  'rc.q.riding': ['正在骑车，稍后回复', 'I am riding and will answer soon'], 'rc.q.five_min': ['大约 5 分钟到', 'About 5 minutes away'],
  'rc.q.yes_here': ['是的，就是这里', 'Yes, this is the place'], 'rc.q.front_desk': ['请放前台', 'Please leave it at the front desk'],
  'rc.q.leave_door': ['请放门口', 'Please leave it at the door'], 'rc.q.coming': ['我马上下来', 'I am coming down now'],
  'rc.q.call_me': ['请打电话给我', 'Please call me'], 'rc.q.thanks': ['谢谢', 'Thank you'],
  'rc.ev.rider_changed': ['订单已改派给新的骑手', 'A new rider has taken this order'],
  'rc.ev.delivered': ['订单已送达', 'The order was delivered'], 'rc.ev.ended': ['配送已结束', 'The delivery has ended'],
  'rc.kind_voice': ['[语音]', '[Voice message]'], 'rc.kind_video': ['[视频]', '[Video]'], 'rc.kind_call': ['[语音通话]', '[Voice call]'],
})
