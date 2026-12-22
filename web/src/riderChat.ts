// A customer and the rider who carries their order write to each other
// (docs/RIDER_CHAT_DESIGN.md). One conversation per order; both sides use the
// same page (views/chat/RiderChat.vue) over this system's own API.
import { ApiError, get, post, put, upload } from './api'
import { describeChat, type MsgReceipt } from './chat'
import { extend, t } from './i18n'
import './im/msgs' // "已撤回", "撤回了一条消息"
import './locations' // its words: [位置] and the refusals
import type { ChatLoc } from './locations'
import { shrink } from './photo'
import { stickerLine, type StickerView } from './stickers'
import { toUnicode } from './zawgyi'
import type { Presence } from './presence'

export type RiderSide = 'customer' | 'rider' | 'staff'
export interface RiderMsg {
  id: number; sender: 'customer' | 'rider' | 'system'; rider_name?: string
  kind: 'text' | 'quick' | 'image' | 'voice' | 'video' | 'call' | 'event' | 'location' | 'sticker'
  body: string; url?: string; poster_url?: string; sec?: number; client_id?: string; sent_at: string
  tr?: string // the text in the reader's language, when it was written in another
  loc?: ChatLoc // a location's point; missing once it was cleared (docs/CARD_MESSAGE_DESIGN.md §9.6)
  // the message it quotes, whether its sender took it back, the reactions, w being the side (docs/IM_UX_DESIGN.md §6.7–§6.9)
  // (n: new to the message's writer, docs/READ_RECEIPT_DESIGN.md §9)
  reply?: RiderQuote; recalled?: boolean; reacts?: { e: string; w: string; n?: boolean }[]
  read?: { at: string } // when the other side read it, for the platform (docs/READ_RECEIPT_DESIGN.md §10)
  heard?: boolean // a voice message or a video: the side it went to played it (§8)
}
export interface RiderQuote { id: number; sender: string; kind: string; text?: string; recalled?: boolean }
export interface RiderPeer { name: string; phone: string; id?: number } // id: the customer, on the store's page (opens their card)
export interface RiderChat {
  // order_id: not on the customer's side, which knows the order by order_no (docs/ORDER_NO_DESIGN.md §5.2)
  order_id: number; order_no: string; public_no: string; store: string; token?: string; side: RiderSide
  open: boolean; delivering: boolean; closes_at: string | null; can_send: boolean
  why: '' | 'closed' | 'replaced' | 'blocked' | 'readonly'
  peer: RiderPeer; customer?: RiderPeer; rider?: RiderPeer
  peer_read_id: number; unread: number; quick: string[]; window_hours: number; messages: RiderMsg[]
  translations?: Record<string, string> // of messages the page has already, by id
  voice: boolean; video: boolean; calls: boolean; i_blocked: boolean
  dest?: ChatLoc // the order's address, shown beside a location
  stickers?: Record<string, StickerView> // the stickers the messages name, as the reader sees them (docs/STICKER_DESIGN.md §5)
  // the messages the page has that were recalled or reacted to since it last read, and when this was read
  changed?: RiderMsg[]; now: number
  presence?: Presence // the other side, for the customer and the rider (docs/IM_UX_DESIGN.md §6.18)
}
export interface RiderChatCard {
  order_id: number; order_no: string; token?: string; public_no: string; store: string; peer: string // order_id: not on the customer's side
  last_kind: string; last_text: string; last_sender: string; last_at: string; unread: number; open: boolean
}
// what an order carries about its conversation
export interface RiderChatBrief { open: boolean; unread: number }

// The customer names the order by the token of its page, the rider by its number.
export const riderChatBase = (side: RiderSide, order: string | number) =>
  side === 'customer' ? `/customer/rider-chat/${order}` : `/rider/chat/${order}`
export const riderChatLive = (side: RiderSide) => side === 'customer' ? '/customer/events' : '/rider/events'
export const riderChat = (base: string, after = 0, since = 0) => get<RiderChat>(`${base}?after=${after}` + (after && since ? `&since=${since}` : ''))
// taking back one's message within 15 minutes, and one's reaction ("" takes it back)
export const recallRider = (base: string, id: number) => post(`${base}/messages/${id}/recall`)
// translateRider is "translate" on one of the other side's messages, into the
// page's language (docs/IM_UX_DESIGN.md §6.13): there, being made, or none to make
export const translateRider = (base: string, id: number) => post<{ tr?: string; pending?: boolean }>(`${base}/messages/${id}/translate`)
export const reactRider = (base: string, id: number, emoji: string) => put(`${base}/messages/${id}/reaction`, { emoji })
export const riderChats = (side: RiderSide) => get<{ chats: RiderChatCard[] }>(side === 'customer' ? '/customer/rider-chats' : '/rider/chats')
// read up to message to, the last one on screen (docs/READ_RECEIPT_DESIGN.md §4)
export const riderChatRead = (base: string, to?: number) => post(`${base}/read`, to ? { to } : {})
// when the other side read a message (§5.2)
export const riderReceipt = (base: string, id: number) => get<MsgReceipt>(`${base}/messages/${id}/receipt`)
// the other side's voice message (video) played once (§8); the reactions to my messages ids seen (§9)
export const riderHeard = (base: string, id: number) => post(`${base}/messages/${id}/heard`)
export const riderReactsSeen = (base: string, ids: number[]) => post(`${base}/reacts-seen`, { ids })

export const clientId = () => Date.now().toString(36) + Math.random().toString(36).slice(2, 10)

// riderChatError turns a refusal into words.
export function riderChatError(e: unknown): string {
  const code = e instanceof ApiError ? e.code : ''
  if (code === 'RIDER_CHAT_CLOSED') return t('rc.closed')
  if (code === 'RIDER_CHAT_REPLACED') return t('rc.replaced')
  if (code === 'RIDER_CHAT_BLOCKED') return t('rc.undelivered')
  if (code === 'FILE_TOO_LARGE') return describeChat('BAD_IMAGE')
  if (code === 'REC_SHORT' || code === 'REC_DENIED' || code === 'VIDEO_LONG' || code === 'VIDEO_BIG' || code === 'BAD_FILE') return t('rc.err_' + code)
  if (code === 'RIDER_CHAT_NO_MEDIA') return t('rc.err_BAD_FILE')
  if (code === 'LOCATION_FAR') return t('lc.far')
  return describeChat(code || 'CHAT_DOWN')
}

export async function sendRiderText(base: string, text: string, client_id: string, reply = 0) {
  // Zawgyi-encoded Burmese is stored as Unicode, like everything customers write
  const fixed = await toUnicode({ text }).then(r => r.body.text, () => text)
  return post<RiderMsg>(`${base}/messages`, { kind: 'text', text: fixed, client_id, reply: reply || undefined })
}
export const sendRiderQuick = (base: string, code: string, client_id: string) =>
  post<RiderMsg>(`${base}/messages`, { kind: 'quick', code, client_id })
export async function sendRiderImage(base: string, file: File, client_id: string) {
  let small: Blob
  try { small = await shrink(file) } catch { throw new ApiError(0, 'BAD_IMAGE', describeChat('BAD_IMAGE')) }
  const { token } = await upload<{ token: string }>(`${base}/images`, small)
  return post<RiderMsg>(`${base}/messages`, { kind: 'image', token, client_id })
}

// Voice messages and videos: the server turns whatever the phone recorded
// into one format every phone plays.
export const riderVoiceMaxSec = 60, riderVideoMaxSec = 30, riderVideoMaxBytes = 25 << 20
const local = (code: string) => new ApiError(0, code, t('rc.err_' + code))
// a recording the server could not read is refused as invalid
async function record(path: string, file: Blob, tooBig: string): Promise<string> {
  try { return (await upload<{ token: string }>(path, file)).token } catch (e) {
    const code = e instanceof ApiError ? e.code : ''
    throw code === 'VALIDATION' ? local('BAD_FILE') : code === 'FILE_TOO_LARGE' ? local(tooBig) : e
  }
}
export async function sendRiderVoice(base: string, rec: Blob, client_id: string) {
  const token = await record(`${base}/voice`, rec, 'BAD_FILE')
  return post<RiderMsg>(`${base}/messages`, { kind: 'voice', token, client_id })
}
// videoSeconds reads how long a video is, 0 when the browser cannot tell.
export function videoSeconds(file: Blob): Promise<number> {
  return new Promise(done => {
    const v = document.createElement('video'), url = URL.createObjectURL(file)
    const end = (sec: number) => { URL.revokeObjectURL(url); done(Number.isFinite(sec) ? sec : 0) }
    v.preload = 'metadata'
    v.onloadedmetadata = () => end(v.duration)
    v.onerror = () => end(0)
    window.setTimeout(() => end(0), 4000)
    v.src = url
  })
}
export async function sendRiderVideo(base: string, file: File, client_id: string) {
  if (file.size > riderVideoMaxBytes) throw local('VIDEO_BIG')
  if (await videoSeconds(file) > riderVideoMaxSec + 1) throw local('VIDEO_LONG')
  const token = await record(`${base}/video`, file, 'VIDEO_BIG')
  return post<RiderMsg>(`${base}/messages`, { kind: 'video', token, client_id })
}
// sendRiderLocation sends where someone is (§9.1): the server keeps it only near the order.
export const sendRiderLocation = (base: string, loc: ChatLoc, client_id: string) =>
  post<RiderMsg>(`${base}/messages`, { kind: 'location', loc, client_id })
// sendRiderSticker sends a sticker (Q9: stickers, no GIFs); body is its number.
export const sendRiderSticker = (base: string, sticker: number, client_id: string) =>
  post<RiderMsg>(`${base}/messages`, { kind: 'sticker', sticker, client_id })
export const riderChatBlock = (base: string, blocked: boolean) => post(`${base}/block`, { blocked })

// A recording in progress. stop() gives the sound, or null when it was too
// short to be worth sending.
export interface Recording { stop: () => Promise<Blob | null>; cancel: () => void }
export async function recordVoice(): Promise<Recording> {
  let stream: MediaStream
  try { stream = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true } }) }
  catch { throw local('REC_DENIED') }
  const off = () => stream.getTracks().forEach(x => x.stop())
  let rec: MediaRecorder
  try {
    // Safari records MP4, the others WebM; the server takes both
    const type = ['audio/webm;codecs=opus', 'audio/mp4', 'audio/ogg;codecs=opus'].find(x => MediaRecorder.isTypeSupported(x))
    rec = new MediaRecorder(stream, type ? { mimeType: type, audioBitsPerSecond: 32000 } : undefined)
  } catch { off(); throw local('REC_DENIED') }
  const parts: Blob[] = [], began = Date.now()
  rec.ondataavailable = e => { if (e.data.size) parts.push(e.data) }
  rec.start()
  return {
    stop: () => new Promise(done => {
      rec.onstop = () => { off(); done(Date.now() - began < 1000 || !parts.length ? null : new Blob(parts, { type: rec.mimeType })) }
      rec.state === 'inactive' ? rec.onstop(new Event('stop')) : rec.stop()
    }),
    cancel: () => { rec.onstop = null; if (rec.state !== 'inactive') rec.stop(); off() },
  }
}
export const canRecord = () => typeof MediaRecorder !== 'undefined' && !!navigator.mediaDevices?.getUserMedia
export const mmss = (sec: number) => `${Math.floor(sec / 60)}:${String(Math.floor(sec % 60)).padStart(2, '0')}`

// riderLine is what a message says in one line, in the reader's language.
export function riderLine(kind: string, body: string): string {
  switch (kind) {
    case 'text': return body
    case 'quick': return t('rc.q.' + body)
    case 'event': return t('rc.ev.' + body)
    case 'image': return t('ch.kind_image')
    case 'location': return body ? `${t('rc.kind_location')} ${body}` : t('rc.kind_location')
    // a list's last line says "sticker:static" with what it meant; a message carries its number
    case 'sticker': return t('stk.kind_static')
    case 'sticker:static': case 'sticker:gif': return stickerLine(kind, body)
    case 'recalled': return t('ix.recalled_tag')
    default: return t('rc.kind_' + kind)
  }
}
export function riderLastLine(c: RiderChatCard, self: RiderSide): string {
  if (!c.last_kind) return t(c.open ? 'rc.none_yet' : 'rc.closed_short')
  if (c.last_kind === 'recalled') return t(c.last_sender === self ? 'ix.recalled_me' : 'ix.recalled_them')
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
  'rc.voice': ['语音消息', 'Voice message'], 'rc.video': ['视频', 'Video'], 'rc.play': ['播放', 'Play'], 'rc.stop': ['停止', 'Stop'],
  'rc.rec': ['正在录音 {t}', 'Recording {t}'], 'rc.rec_hint': ['最长 60 秒', '60 seconds at most'], 'rc.cancel': ['取消', 'Cancel'],
  'rc.err_REC_SHORT': ['说话时间太短', 'The recording is too short'],
  'rc.err_REC_DENIED': ['用不了麦克风，请在浏览器设置里允许这个网站使用', 'The microphone cannot be used. Allow it for this site in the browser settings.'],
  'rc.err_VIDEO_LONG': ['视频最长 30 秒', 'A video can be 30 seconds long at most'], 'rc.err_VIDEO_BIG': ['视频太大，最大 25 MB', 'The video is too large (25 MB at most)'],
  'rc.err_BAD_FILE': ['这个文件发不了，换一个试试', 'This file cannot be sent. Try another one.'],
  'rc.gone': ['文件已过期', 'This file has expired'], 'rc.tr': ['译', 'Translated'],
  'rc.block': ['拉黑对方', 'Block this person'], 'rc.unblock': ['取消拉黑', 'Unblock'],
  'rc.block_confirm': ['拉黑后，对方在这张订单上不能再给你发消息和打语音电话。确定吗？', 'This person will not be able to message or call you about this order. Continue?'],
  'rc.report': ['举报对方', 'Report this person'],
  'rc.kind_voice': ['[语音]', '[Voice message]'], 'rc.kind_video': ['[视频]', '[Video]'], 'rc.kind_call': ['[语音通话]', '[Voice call]'],
})
