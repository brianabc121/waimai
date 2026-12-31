// Chat between a customer and a store, and with platform support
// (docs/archive/CHAT_DESIGN.md). The messages are read and sent through this
// system's own API, and the other side hears of them on its event stream
// (docs/IM_UX_DESIGN.md §11.4). The lists and the unread counts come from
// the same API.
import { reactive } from 'vue'
import { toUnicode } from './zawgyi'
import { ApiError, del, get, post, put, upload } from './api'
import { turnedDown } from './im/reconnect'
import { shrink } from './photo'
import { extend, locale, t } from './i18n'
import type { BrandRef } from './types'
import type { AssistCase } from './assist'
import type { Presence } from './presence'
import { cardLine, readRefs, type CardRef } from './cards'
import { stickerLine } from './stickers'
import './im/msgs' // the words of a recalled message
import { closeNotes } from './im/notes'
import { WHOLE, chatsTold } from './live'

export interface ChatLogin { user_id: string; voice?: boolean; video?: boolean; translate?: boolean }
export interface OrderTag { id: number; public_no: string; status: string }
// ReadMark: who marked a conversation unread for everyone at the store, or at the platform, and when
export interface ReadMark { at: string; by?: string }
// ReadResult: how far a side read, and what it has left (docs/READ_RECEIPT_DESIGN.md §12.4)
export interface ReadResult { read_id: number; unread: number }
// DeskSeen: who at the store (or the platform) saw the other side's last
// message, and how many minutes it has waited for an answer since (已读未回,
// docs/READ_RECEIPT_DESIGN.md §6.1, §6.2); the team's pages only
export interface DeskSeen { id: number; at: string; by?: string; waiting?: number }
// DeskReads: the panel "这个会话谁看过" beside a conversation (§6.1)
export interface DeskStep { at?: string; by?: string; kind: string; text: string }
export interface DeskReads { steps: DeskStep[]; peer?: DeskStep; unseen?: DeskStep }
export interface ChatThread {
  id: number; branch_id: number; slug?: string; store_name?: string; customer_id?: number; customer?: string; phone_tail?: string
  lv?: number // for the store: the customer's level on the platform (docs/USER_LEVEL_DESIGN.md §10); none shows nothing
  peer: string; last_kind: string; last_text: string; last_sender: 'customer' | 'store' | 'system'; last_at: string
  unread: number; count: number; order: OrderTag | null
  peer_read_id: number // the other side read up to this message (docs/READ_RECEIPT_DESIGN.md §12.1)
  last_id: number // the last message's number: ✓ or ✓✓ in the lists (§5.1)
  marked?: ReadMark // someone at the store marked it unread (§6.3)
  brand_id?: number; brand_name?: string; brand_color?: string
  assist?: ThreadAssist
  promo?: boolean // the last message is one of the store's offers (docs/CARD_MESSAGE_DESIGN.md §8.4)
  presence?: Presence // the customer, on the store's desk (docs/IM_UX_DESIGN.md §6.18)
  seen?: DeskSeen // the store's list and pane (§6.1, §6.2)
  // the store's: the customer is an account of the platform (docs/OPS_API_DESIGN.md YY51), labelled whatever its label
  ops?: boolean
  rank?: number // what goes before the time in the order of the store's list (im/deskRows.ts)
}
// id: the store's and the platform's pages only; a customer's knows the order by order_no (docs/ORDER_NO_DESIGN.md §5.2)
export interface ChatOrder { id?: number; order_no: string; public_no: string; status: string; service_type: string; total: number; currency: string; created_at: string; open: boolean; done_at?: string; token?: string; store_name?: string
  brand_id?: number; brand_name?: string; brand_color?: string }
export interface CustomerChat {
  branch_id: number; slug: string; store_name: string; store_name_en: string; phone: string; open_now: boolean; open_time: string
  close_time?: string; address?: string; unread?: number
  peer: string; enabled: boolean; muted: boolean; thread_id: number; peer_read_id: number; orders: ChatOrder[]; quiet: boolean
  last_id?: number // the last message's number (caughtUp)
  reply_in?: 'minutes' | 'hour' | 'hours' // how soon the store usually answers (§6.3, Q17)
  brand_id?: number; assist?: AssistState
  presence?: Presence // someone at the store who answers customers (§6.18)
}
// AssistState is the message assistant in one conversation, as the customer
// sees it (docs/MESSAGE_ASSISTANT_DESIGN.md §6): on, and the inquiry in progress.
export interface AssistState { on: boolean; state: '' | 'active' | 'confirming' | 'pending'; name: string; case?: number; remember?: boolean }
// ThreadAssist is the latest inquiry of a conversation, as the lists show it.
export interface ThreadAssist { case: number; status: string; intent: string; urgent: boolean; title?: string; taken_by?: string }
export interface StoreChat extends ChatThread { phone_masked: string; orders: ChatOrder[]; order_count: number; blocked: boolean }

// ChatEx travels with a message: the store's side says which member of staff
// is writing; the customer's side which brand's page they wrote from; a store
// writing to platform support which of its brands it writes about.
// ast is what a customer's tap on a button under the assistant's message meant.
// re is the message this one quotes (docs/IM_UX_DESIGN.md §6.7).
export interface ChatEx {
  uid?: number; name?: string; brand?: number; ast?: string; re?: string
  cid?: string // the message's number made on this device: the same message sent again is kept once (im/outbox.ts)
}
// A quoted message as the quote shows it; mine: I wrote it.
export interface MsgQuote { id: string; mine: boolean; kind: string; text: string; recalled: boolean }
// The reactions to a message, by emoji (§6.8); new: how many of the other
// side's to my message I have not seen yet (docs/READ_RECEIPT_DESIGN.md §9).
export interface MsgReact { e: string; n: number; mine: boolean; new?: number }
// A button under the assistant's message: tapping it sends t.
export interface AssistChoice { t: string; a?: string }
// A card under the assistant's message (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §5.4):
// a product or an offer, written by the server; go is where a tap leads.
export interface AssistCard {
  k: 'item' | 'offer' | 'job' | 'svc'; id: number; name: string; price?: string; pic?: string; tag?: string; off?: boolean
  text?: string; for?: 'both' | 'delivery' | 'pickup'; hours?: string; go: 'item' | 'store' | 'offers' | 'job' | 'book'; slug: string
  b?: number; d?: string // a booking card's person and first day
}

// One message as the pages show it.
export interface ChatMsg {
  id: string; mine: boolean; kind: 'text' | 'image' | 'order' | 'cards' | 'sticker' | 'voice' | 'video' | 'other'; text: string; at: number
  seq?: number // the server's number of it: how far a side read is counted in these (docs/READ_RECEIPT_DESIGN.md §12.1)
  state: 'sent' | 'sending' | 'failed' | 'waiting'; staff?: string; error?: string
  cid?: string // a message waiting to be sent without signal (im/outbox.ts)
  image?: string   // the picture's address
  orderId?: number // the store's and the platform's pages only
  orderNo?: string
  stickerId?: number // a sticker or a GIF (docs/STICKER_DESIGN.md §13.1)
  // a voice message or a video (§6.11): where it plays from, its still, how long; gone when it expired
  media?: string; poster?: string; sec?: number; gone?: boolean
  size?: number; w?: number; h?: number // a video: its bytes and its picture (docs/CHAT_VIDEO_DESIGN.md §7)
  tr?: string // the other side's words in the reader's language (§6.13)
  auto?: boolean   // the answer a closed store gives by itself
  // a program answered for the platform's support through /ops/v1, or an account of the platform wrote to a
  // store (docs/OPS_API_DESIGN.md YY50, YY51): a model wrote it (ai), the first a model wrote here (aiFirst)
  api?: boolean; ai?: boolean; aiFirst?: boolean
  brand?: number   // the brand a customer wrote to (docs/MULTI_BRAND_DESIGN.md §9)
  // the message assistant wrote it: its name, the buttons under it, whether
  // the customer is asked to pick an order, and the inquiry's state after it
  bot?: boolean; botName?: string; choices?: AssistChoice[]; picker?: boolean; botState?: string; botCase?: number; cards?: AssistCard[]
  // the cards of a card message, or under the assistant's message (docs/CARD_MESSAGE_DESIGN.md);
  // older assistant's messages have theirs written out in cards
  refs?: CardRef[]
  kb?: number[] // the learnt pieces the assistant's answer used
  forgot?: boolean // the assistant deleted what it remembered of the customer, as they asked
  retry?: () => Promise<ChatMsg>   // how a picture or a card that failed is sent again
  recalled?: boolean // its sender took it back (§6.9)
  reply?: MsgQuote   // the message it quotes
  reacts?: MsgReact[]
  heard?: boolean // a voice message or a video: the side it went to played it (docs/READ_RECEIPT_DESIGN.md §8)
}
export interface QuickReply { id: number; body: string }
export interface ChatSetup { quick_replies: QuickReply[]; auto_reply_on: boolean; auto_reply: string; reply_time: boolean }
export const chatImageUrl = (token: string) => `/api/v1/chat-images/${token}`
export const chatMediaUrl = (token: string) => `/api/v1/chat-media/${token}`

// ---- this system's API ----
export const customerChats = () => get<{ chats: ChatThread[]; support: ChatThread | null }>('/customer/chats')
export const customerChat = (slug: string) => get<CustomerChat>(`/customer/chats/${slug}`)
// the …Read calls: read up to message to (§4), or to the last one ("mark read")
const upTo = (to?: number) => (to ? { to } : {})
export const customerChatRead = (slug: string, to?: number) => post<ReadResult>(`/customer/chats/${slug}/read`, upTo(to))
export const customerUnread = () => get<{ chats: number; support: number; notices: number; total: number }>('/customer/unread')
export interface AssistNeeds { pending: number; urgent: number; latest: number; intent: string }
export const storeChats = (bid: number, q: { q?: string; unread?: boolean; active?: boolean; brand?: number; need?: boolean; bot?: boolean; waiting?: boolean } = {}) =>
  get<{ chats: ChatThread[]; unread: number; needs?: AssistNeeds; waiting?: number }>(`/merchant/branches/${bid}/chats?q=${encodeURIComponent(q.q ?? '')}&unread=${q.unread ? 1 : ''}&active=${q.active ? 1 : ''}${q.brand ? '&brand=' + q.brand : ''}${q.need ? '&need=1' : ''}${q.bot ? '&bot=1' : ''}${q.waiting ? '&waiting=1' : ''}`)
// storeChatRows reads the rows of these customers, and of whose orders these are, with the
// numbers of the whole list (docs/IM_PERF_DESIGN.md LT8); up to DESK_ROWS_MOST of each
export const DESK_ROWS_MOST = 40
export const storeChatRows = (bid: number, customers: number[], orders: number[] = []) =>
  get<{ chats: ChatThread[]; unread: number; needs?: AssistNeeds; waiting?: number }>(`/merchant/branches/${bid}/chats?` + [customers.length && 'c=' + customers, orders.length && 'o=' + orders].filter(Boolean).join('&'))
export const storeChat = (bid: number, customerId: number) => get<StoreChat>(`/merchant/branches/${bid}/chats/${customerId}`)
export const chatSetup = (bid: number) => get<ChatSetup>(`/merchant/branches/${bid}/chat-setup`)
export const addQuickReply = (bid: number, body: string) => post<QuickReply>(`/merchant/branches/${bid}/chat-quick-replies`, { body })
export const deleteQuickReply = (bid: number, id: number) => del(`/merchant/branches/${bid}/chat-quick-replies/${id}`)
export const setAutoReply = (bid: number, on: boolean, text: string, replyTime?: boolean) => put(`/merchant/branches/${bid}/chat-auto-reply`, { on, text, reply_time: replyTime })
export const chatCustomerOfOrder = (bid: number, orderId: number) => get<{ customer_id: number }>(`/merchant/branches/${bid}/chat-order/${orderId}`)
export const customerChatQuiet = (slug: string, quiet: boolean) => post(`/customer/chats/${slug}/quiet`, { quiet })
export const customerChatHide = (slug: string) => post(`/customer/chats/${slug}/hide`)
export const storeChatBlock = (bid: number, customerId: number, blocked: boolean) => post(`/merchant/branches/${bid}/chats/${customerId}/block`, { blocked })
export const storeChatRead = (bid: number, customerId: number, to?: number) => post<ReadResult>(`/merchant/branches/${bid}/chats/${customerId}/read`, upTo(to))
// 标为未读 for everyone at the store, or not; 全部标为已读 (§6.3): those who may set the chat up
export const storeChatMark = (bid: number, customerId: number, unread: boolean) => put(`/merchant/branches/${bid}/chats/${customerId}/mark`, { unread })
export const storeChatReadAll = (bid: number) => post<{ read: number }>(`/merchant/branches/${bid}/chats/read-all`)
// 已读未回“不用回” (§6.2); who of the store read, how far the customer read (§6.1)
export const storeChatSkip = (bid: number, customerId: number) => put(`/merchant/branches/${bid}/chats/${customerId}/skip`, {})
export const storeChatReads = (bid: number, customerId: number) => get<DeskReads>(`/merchant/branches/${bid}/chats/${customerId}/reads`)

// ---- platform support (the platform's shared inbox, p_1) ----
export interface SupportChat { peer: string; thread_id: number; unread: number; peer_read_id: number; last_id?: number; orders: ChatOrder[]; assist?: AssistState
  presence?: Presence } // an administrator (§6.18)
export interface SupportRow {
  id: number; party: string; kind: 'customer' | 'store'; customer_id?: number; branch_id?: number; name: string; phone: string; phone_tail: string; merchant?: string
  last_kind: string; last_text: string; last_sender: 'customer' | 'store' | 'platform'; last_at: string; unread: number; count: number
  peer_read_id: number; last_id: number; resolved_at: string | null; resolved_by?: string
  marked?: ReadMark // an administrator marked it unread (§6.3)
  brand_id?: number; brand_name?: string; brand_color?: string; store_name?: string // the brand the latest message was about
  lv?: number; first?: boolean // a customer's level (the real one), and that it is answered first (docs/USER_LEVEL_DESIGN.md §8.1)
  assist?: ThreadAssist
  presence?: Presence // the customer, or the store's "平台消息" desk (§6.18)
  seen?: DeskSeen // which administrator saw it, 已读未回 (§6.1, §6.2)
  // a program answers the platform's support (docs/OPS_API_DESIGN.md YY49, YY50) and a person of the platform has
  // this one now: asked (转人工), script (the program handed it over), admin (someone answered here)
  api_human?: '' | 'asked' | 'script' | 'admin'
}
export interface SupportDetail extends SupportRow { started_at: string | null; orders: ChatOrder[]; slug?: string; merchant_id?: number; muted: boolean; since: string; chat_enabled: boolean
  brands: BrandRef[]; cases?: AssistCase[] }
export const customerSupport = () => get<SupportChat>('/customer/support')
export const customerSupportRead = (to?: number) => post<ReadResult>('/customer/support/read', upTo(to))
export const storeSupport = (bid: number) => get<SupportChat>(`/merchant/branches/${bid}/support`)
export const storeSupportRead = (bid: number, to?: number) => post<ReadResult>(`/merchant/branches/${bid}/support/read`, upTo(to))
export const adminSupport = (q: { q?: string; who?: string; unread?: boolean; open?: boolean; need?: boolean; bot?: boolean; waiting?: boolean; page?: number; page_size?: number }) =>
  get<{ list: { chats: SupportRow[]; total: number; unread: number; open: number; needs?: number; waiting?: number } }>(`/admin/support?q=${encodeURIComponent(q.q ?? '')}&who=${q.who ?? ''}&unread=${q.unread ? 1 : ''}&open=${q.open ? 1 : ''}${q.need ? '&need=1' : ''}${q.bot ? '&bot=1' : ''}${q.waiting ? '&waiting=1' : ''}&page=${q.page ?? 1}&page_size=${q.page_size ?? 30}`)
export const adminSupportUnread = () => get<{ unread: number }>('/admin/support/unread')
export const adminSupportChat = (party: string) => get<SupportDetail>(`/admin/support/${party}`)
export const adminSupportRead = (party: string, to?: number) => post<ReadResult>(`/admin/support/${party}/read`, upTo(to))
export const adminSupportMark = (party: string, unread: boolean) => put(`/admin/support/${party}/mark`, { unread })
export const adminSupportReadAll = () => post<{ read: number }>('/admin/support/read-all')
export const adminSupportSkip = (party: string) => put(`/admin/support/${party}/skip`, {})
export const adminSupportReads = (party: string) => get<DeskReads>(`/admin/support/${party}/reads`)
export const adminSupportResolve = (party: string, resolved: boolean) => post(`/admin/support/${party}/resolve`, { resolved })

// ---- the connection ----
// state is what the pages show about signing in to chat.
// voice, video: what the pages may record (§6.11)
// translate: the other side's words can be put into the reader's language (§6.13)
// refused: the sign-in that left the state 'down' was turned down by the
// server, so it is not tried again by itself (im/reconnect.ts)
export const chat = reactive<{ state: 'off' | 'connecting' | 'on' | 'down'; user: string; voice: boolean; video: boolean; translate: boolean; refused: boolean }>({ state: 'off', user: '', voice: false, video: false, translate: false, refused: false })

let wanted = '' // the login url the current sign-in was made with
let pending: Promise<void> | null = null
// own: signed in, as this side
let own: { side: Side } | null = null

type Incoming = (peer: string, m: ChatMsg) => void
const onMessage = new Set<Incoming>()
// read: the other side read up to a message; self: this side did, on another page (§12.5)
type OnRead = (peer: string, to: number, self: boolean) => void
const onRead = new Set<OnRead>()
const onUpdate = new Set<Incoming>()
// something was written in a conversation that is not open on this page
const onOther = new Set<(peer: string) => void>()

// cardsOf keeps the cards that have the shape the page shows; a picture only
// from this site or https.
export function cardsOf(raw: unknown): AssistCard[] {
  if (!Array.isArray(raw)) return []
  const str = (v: unknown) => typeof v === 'string' ? v : ''
  return raw.filter((c: any) => c && (c.k === 'item' || c.k === 'offer') && Number(c.id) > 0).slice(0, 3).map((c: any) => ({
    k: c.k, id: Number(c.id), name: str(c.name), price: str(c.price), pic: /^(https:\/\/|\/)/.test(str(c.pic)) ? str(c.pic) : '', tag: str(c.tag), off: !!c.off,
    text: str(c.text), for: ['both', 'delivery', 'pickup'].includes(c.for) ? c.for : undefined, hours: str(c.hours),
    go: c.go === 'item' || c.go === 'offers' ? c.go : 'store', slug: str(c.slug),
  }))
}

// toMsg turns a message as the API gives it into ours. What is not a text shows as a placeholder.
function toMsg(m: any, self: string): ChatMsg {
  let staff = '', auto = false, brand = 0, ex: any = {}
  try { ex = JSON.parse(m.ex || '{}') || {}; staff = ex.name ?? ''; auto = !!ex.auto; brand = Number(ex.brand) || 0 } catch { /* no extra */ }
  const out: ChatMsg = {
    id: m.clientMsgID, seq: Number(m.seq) || undefined, mine: m.sendID === self, kind: 'other', text: '',
    at: m.sendTime || m.createTime || Date.now(), state: m.status === 3 ? 'failed' : 'sent', staff, auto, brand: brand || undefined,
  }
  // a program's answer for the platform is no closed store's (docs/OPS_API_DESIGN.md YY50); what a model wrote says so
  if (ex.api === true) { out.api = true; out.auto = false }
  if (ex.ai === true) { out.ai = true; out.aiFirst = ex.ai_first === true }
  // the assistant's messages are signed by the server, which refuses a
  // forged one; its name is the assistant's, not a member of staff's
  if (ex.bot === true && m.contentType === 101) {
    Object.assign(out, { bot: true, staff: '', botName: String(ex.name ?? ''), botState: String(ex.state ?? ''), botCase: Number(ex.case) || 0, picker: !!ex.picker,
      choices: Array.isArray(ex.choices) ? ex.choices.filter((c: any) => c && typeof c.t === 'string' && c.t).slice(0, 4).map((c: any) => ({ t: c.t, a: typeof c.a === 'string' ? c.a : '' })) : [],
      cards: cardsOf(ex.cards), refs: readRefs(ex.c, 3), kb: Array.isArray(ex.kb) ? ex.kb.map(Number).filter((n: number) => n > 0).slice(0, 20) : undefined, forgot: ex.forgot === true })
  }
  if (m.contentType === 101) { out.kind = 'text'; out.text = m.textElem?.content ?? '' }
  else if (m.contentType === 110) {
    // this system's own cards: a picture uploaded here, or an order
    try {
      const card = JSON.parse(m.customElem?.data || '{}')
      if (card.t === 'image' && /^[0-9a-f]+$/.test(card.token ?? '')) { out.kind = 'image'; out.image = chatImageUrl(card.token) }
      else if (card.t === 'order' && (typeof card.no === 'string' || Number(card.order) > 0)) { out.kind = 'order'; out.orderNo = card.no || ''; out.orderId = Number(card.order) || undefined }
      else if (card.t === 'sticker' && Number(card.id) > 0) { out.kind = 'sticker'; out.stickerId = Number(card.id) }
      // a quick sentence: words, in the reader's language (§6.5)
      else if (card.t === 'quick' && chatQuick.includes(card.code)) { out.kind = 'text'; out.text = t('ch.q.' + card.code) }
      else if ((card.t === 'voice' || card.t === 'video') && (card.gone || /^[0-9a-f]+$/.test(card.token ?? ''))) {
        out.kind = card.t; out.sec = Math.max(0, Number(card.sec) || 0); out.heard = !!m.heard
        if (card.gone) out.gone = true
        else {
          out.media = chatMediaUrl(card.token)
          if (card.t === 'video') Object.assign(out, { poster: chatMediaUrl(card.token) + '/poster', size: Number(card.size) || 0, w: Number(card.w) || 0, h: Number(card.h) || 0 })
        }
      }
      else if (card.t === 'cards') {
        // kinds and numbers only: the page looks them up (cards.ts)
        const refs = readRefs(card.c)
        if (refs.length) { out.kind = 'cards'; out.refs = refs }
      }
    } catch { /* shown as "cannot be shown" */ }
  }
  // recalled: the server sends the words to the platform only, which still reads them (§6.9)
  if (m.recalled) out.recalled = true
  if (typeof m.tr === 'string' && m.tr) out.tr = m.tr
  if (m.reply?.id) {
    const quick = m.reply.kind === 'quick' && chatQuick.includes(m.reply.text)
    out.reply = { id: String(m.reply.id), mine: m.reply.sendID === self, kind: quick ? 'text' : String(m.reply.kind ?? ''), text: quick ? t('ch.q.' + m.reply.text) : String(m.reply.text ?? ''), recalled: !!m.reply.recalled }
  }
  if (Array.isArray(m.reacts) && m.reacts.length) out.reacts = reactsOf(m.reacts, self)
  return out
}

// reactsOf counts the reactions by emoji, in the order they first came; n
// on one says it is new to the message's writer (only they are told).
export function reactsOf(list: { e: string; w: string; n?: boolean }[], self: string): MsgReact[] {
  const out: MsgReact[] = []
  for (const r of list) {
    const nw = r.n && r.w !== self ? 1 : 0
    const x = out.find(o => o.e === r.e)
    if (x) { x.n++; x.mine ||= r.w === self; x.new = (x.new ?? 0) + nw } else out.push({ e: r.e, n: 1, mine: r.w === self, new: nw })
  }
  return out
}
// reactsNew: how many reactions to a message are new to me
export const reactsNew = (rs?: { new?: number }[]) => (rs ?? []).reduce((n, r) => n + (r.new ?? 0), 0)
// reactsSeen: the same reactions, seen
export const reactsSeenOf = <R extends { new?: number }>(rs?: R[]) => rs?.map(r => ({ ...r, new: 0 }))

async function open(side: Side, loginPath: string): Promise<void> {
  chat.state = 'connecting'
  let login: ChatLogin
  // a sign-in another one (or a sign-out) took the place of while it was on
  // its way changes nothing (review 5b80f72 F10a-9)
  try { login = await post<ChatLogin>(loginPath) } catch (e) {
    if (wanted === loginPath) { chat.refused = e instanceof ApiError && turnedDown(e.status); chat.state = 'down' }
    throw ownError(e)
  }
  if (wanted !== loginPath) return
  own = { side }
  chat.user = login.user_id; chat.refused = false; chat.state = 'on'; chat.voice = !!login.voice; chat.video = !!login.video; chat.translate = !!login.translate
  ownHints()
}

// Side is whose account a page chats as: the customer
// (undefined), a store with its customers (its branch id), a store with the
// platform ('desk:' and its branch id: an account of its own, for those who
// may write to the platform) or the platform's support inbox.
export type Side = number | `desk:${number}` | 'platform' | undefined

// connect signs in (once) as the given side.
export function connect(side?: Side): Promise<void> {
  const path = side === 'platform' ? '/admin/support/login'
    : typeof side === 'string' ? `/merchant/branches/${side.slice(5)}/support/login`
    : side ? `/merchant/branches/${side}/chats/login` : '/customer/chats/login'
  if (pending && wanted === path) return pending
  wanted = path
  pending = open(side, path).catch(e => { if (wanted === path) { pending = null; wanted = '' } throw e })
  return pending
}

export function disconnect() {
  pending = null; wanted = ''
  own = null; seqs.clear(); wholeAt.clear(); askedFor.clear(); watched.length = 0
  chat.state = 'off'; chat.user = ''; chat.refused = false
}

// listen hears new messages, "read", and messages that changed (recalled,
// reacted to), in the conversations open here; and which other conversation
// was written in, whose messages are not read for it
// (docs/IM_PERF_DESIGN.md LT8).
export function listen(message: Incoming, read: OnRead = () => {}, update: Incoming = () => {}, other: (peer: string) => void = () => {}): () => void {
  onMessage.add(message); onRead.add(read); onUpdate.add(update); onOther.add(other)
  return () => { onMessage.delete(message); onRead.delete(read); onUpdate.delete(update); onOther.delete(other) }
}

export async function recall(side: Side, peer: string, id: string): Promise<void> {
  await post(msgsPath(side, peer) + `/${encodeURIComponent(id)}/recall`).catch(e => { throw ownError(e) })
}
// heardIt: the other side's voice message (video) played once here (§8)
export async function heardIt(side: Side, peer: string, id: string): Promise<void> {
  await post(msgsPath(side, peer) + `/${encodeURIComponent(id)}/heard`).catch(e => { throw ownError(e) })
}
// reactsSeen: the reactions to these of my messages (the server's numbers) were seen (§9)
export async function reactsSeen(side: Side, peer: string, ids: number[]): Promise<void> {
  await post(msgsPath(side, peer).replace(/\/messages$/, '') + '/reacts-seen', { ids }).catch(e => { throw ownError(e) })
}
export async function react(side: Side, peer: string, id: string, emoji: string): Promise<void> {
  await put(msgsPath(side, peer) + `/${encodeURIComponent(id)}/reaction`, { emoji }).catch(e => { throw ownError(e) })
}
// MsgReceipt: when a message was read, and at a store or the platform by
// whom (docs/READ_RECEIPT_DESIGN.md §5.2); no at when the reader hides it (§11)
export interface MsgReceipt {
  mine: boolean; sent_at: string; read: boolean; at?: string; by?: string
  media?: string; heard?: boolean; heard_at?: string; heard_by?: string // a voice message or a video (§8)
}
export const receipt = (side: Side, peer: string, id: string) =>
  get<MsgReceipt>(msgsPath(side, peer) + `/${encodeURIComponent(id)}/receipt`).catch(e => { throw ownError(e) })

export function describeChat(code: string): string {
  const key = 'ch.err_' + code
  const s = t(key)
  return s === key ? t('ch.err_CHAT_DOWN') : s
}

// history returns one page of a conversation, oldest first; `before` is the
// server's number of the oldest message already shown.
export async function history(branchId: Side, peer: string, before = 0): Promise<{ list: ChatMsg[]; end: boolean }> {
  await connect(branchId)
  watch(peer) // before the answer: a message that comes meanwhile is of an open conversation
  const r = await get<{ list: Wire[]; end: boolean }>(msgsPath(branchId, peer) + query({ before, tl: trFor() })).catch(e => { throw ownError(e) })
  noteSeq(peer, r.list)
  return { list: r.list.map(m => toMsg(m, chat.user)), end: r.end }
}

// sendText sends one text. extra travels with the message: the store's side
// says which member of staff is writing.
export async function sendText(branchId: Side, peer: string, text: string, extra?: ChatEx): Promise<ChatMsg> {
  await connect(branchId)
  text = (await toUnicode(text).catch(() => ({ body: text }))).body // Zawgyi Burmese goes out as Unicode
  return ownSend(branchId, peer, { text }, extra)
}

async function sendCard(branchId: Side, peer: string, card: object, extra?: ChatEx): Promise<ChatMsg> {
  await connect(branchId)
  return ownSend(branchId, peer, { data: JSON.stringify(card) }, extra)
}

// sendImage shrinks a picture, uploads it to this system (uploadPath is the
// conversation's own address for that) and sends its token as a card. It
// always goes through this server, never straight to the bucket: it is
// sealed here before it is kept (docs/SECURITY_DESIGN.md §6.2.3).
export async function sendImage(branchId: Side, peer: string, uploadPath: string, file: File, extra?: ChatEx): Promise<ChatMsg> {
  let token: string
  try { token = (await upload<{ token: string }>(uploadPath, await shrink(file))).token } catch (e) {
    if (e instanceof ApiError) throw new ApiError(e.status, e.code, describeChat(e.code === 'FILE_TOO_LARGE' || e.code === 'VALIDATION' ? 'BAD_IMAGE' : e.code))
    throw new ApiError(0, 'BAD_IMAGE', describeChat('BAD_IMAGE'))
  }
  return sendCard(branchId, peer, { t: 'image', token }, extra)
}

// Voice messages (§6.11): the recording goes to the conversation's own address, which turns it into what
// every phone plays, then its token is sent as a card. Videos go in pieces (video/chatSend.ts).
export const chatVoiceMaxSec = 60
async function sendRecording(branchId: Side, peer: string, kind: 'voice', file: Blob, extra?: ChatEx): Promise<ChatMsg> {
  await connect(branchId)
  let token: string
  try { token = (await upload<{ token: string }>(msgsPath(branchId, peer).replace(/\/messages$/, '/' + kind), file)).token } catch (e) {
    const code = e instanceof ApiError ? e.code : 'NETWORK'
    throw new ApiError(e instanceof ApiError ? e.status : 0, code, describeChat(code === 'VALIDATION' || code === 'FILE_TOO_LARGE' ? 'BAD_RECORDING' : code))
  }
  return sendCard(branchId, peer, { t: kind, token }, extra)
}
export const sendVoice = (branchId: Side, peer: string, sound: Blob, extra?: ChatEx) => sendRecording(branchId, peer, 'voice', sound, extra)

// The customer's one-tap sentences while an order is on its way (§6.5, Q26):
// only the code goes, and each side reads it in their own language.
export const chatQuick = ['eta', 'door', 'thanks']
export const sendQuick = (branchId: Side, peer: string, code: string, extra?: ChatEx) => sendCard(branchId, peer, { t: 'quick', code }, extra)

// an order card names the order by its number (docs/ORDER_NO_DESIGN.md §5.2)
export const sendOrder = (branchId: Side, peer: string, orderNo: string, extra?: ChatEx) =>
  sendCard(branchId, peer, { t: 'order', no: orderNo }, extra)

// sendSticker sends a sticker or a GIF: its number only, the pages look it up
export const sendSticker = (branchId: Side, peer: string, id: number, extra?: ChatEx) =>
  sendCard(branchId, peer, { t: 'sticker', id }, extra)

// sendCards sends a card message. names ("[商品] 椰香鸡饭") go along unread:
// the server and the pages never show them.
export const sendCards = (branchId: Side, peer: string, refs: CardRef[], names: string[], extra?: ChatEx) =>
  sendCard(branchId, peer, { t: 'cards', c: refs.map(({ k, id, b }) => (b ? { k, id, b } : { k, id })), s: names.slice(0, refs.length).map((n, i) => ({ n: refs[i].k === 'loc' ? '' : n.slice(0, 40) })) }, extra) // a place's name is not sent: it is cleared in 30 days (§9.6)

// ---- sending and hearing ----
// A message is sent to this system's API, which checks and keeps it; the
// other side's page hears a hint on its event stream (live.ts: "live-chat")
// and fetches what is new. Hints can be lost: the conversations open here are
// also fetched now and then.

// Wire is a message as this system's API gives it.
type Wire = { seq: number; clientMsgID: string; [k: string]: unknown }

// chatBase is a conversation's address, as one side names it: its messages,
// its videos (docs/CHAT_VIDEO_DESIGN.md §15.2) are under it.
export const chatBase = (side: Side, peer: string) => msgsPath(side, peer).replace(/\/messages$/, '')
function msgsPath(side: Side, peer: string): string {
  if (side === 'platform') return `/admin/support/${peer}/messages`
  if (typeof side === 'string') return `/merchant/branches/${side.slice(5)}/support/messages`
  if (side) return `/merchant/branches/${side}/im/${peer}/messages`
  return `/customer/im/${peer}/messages`
}

// what the server said no with, in the chat's words
function ownError(e: unknown): ApiError {
  if (e instanceof ApiError) return new ApiError(e.status, e.code, describeChat(e.code))
  return new ApiError(0, 'CHAT_DOWN', describeChat('CHAT_DOWN'))
}

// the latest message number seen in each conversation; the ids this page sent
const seqs = new Map<string, number>()
const sentHere = new Set<string>()
const watched: string[] = [] // the conversations opened lately, fetched now and then
// when each was last known to be all here, and the message number a heading
// already had it asked for
const wholeAt = new Map<string, number>(), askedFor = new Map<string, number>()
function noteSeq(peer: string, list: Wire[]) {
  wholeAt.set(peer, Date.now())
  for (const m of list) if (m.seq > (seqs.get(peer) ?? 0)) seqs.set(peer, m.seq)
}
function watch(peer: string) {
  const i = watched.indexOf(peer)
  if (i >= 0) watched.splice(i, 1)
  watched.unshift(peer); watched.length = Math.min(watched.length, 3)
}

async function ownSend(side: Side, peer: string, body: { text?: string; data?: string }, extra?: ChatEx): Promise<ChatMsg> {
  const id = extra?.cid || 'w' + Date.now().toString(36) + Math.random().toString(36).slice(2, 10)
  sentHere.add(id)
  // which member of staff writes is the server's to say, from the sign-in
  const m = await post<Wire>(msgsPath(side, peer), { ...body, brand: extra?.brand || 0, ast: extra?.ast || '', reply: extra?.re || '', client_id: id }).catch(e => { throw ownError(e) })
  return toMsg(m, chat.user)
}

// fetchNew reads what is new in a conversation and passes it on, one read at
// a time for each conversation.
const busy = new Set<string>(), again = new Set<string>()
function fetchNew(peer: string) {
  const at = own
  if (!at) return
  if (busy.has(peer)) { again.add(peer); return }
  busy.add(peer)
  // not read yet (its first page is on its way): only the latest is passed on
  const after = seqs.get(peer) ?? 0
  get<{ list: Wire[] }>(msgsPath(at.side, peer) + query({ after: after || '', tl: trFor() })).then(r => {
    if (own !== at) return
    noteSeq(peer, r.list)
    for (const w of after ? r.list : r.list.slice(-1)) {
      if (sentHere.has(w.clientMsgID)) continue
      const msg = toMsg(w, chat.user)
      onMessage.forEach(f => f(peer, msg))
    }
  // not read: something is there that this page has not got, and it asks
  // again soon (ownHints), whatever the stream says
  }).catch(() => { wholeAt.delete(peer); askedFor.delete(peer) }).finally(() => { busy.delete(peer); if (again.delete(peer)) fetchNew(peer) })
}

// caughtUp: a conversation's heading, just read, says its last message is
// this one. A page that has not got as far missed a hint and asks; one that
// has need not ask by the clock (docs/IM_PERF_DESIGN.md LT7).
export function caughtUp(peer: string, last: number) {
  if (!watched.includes(peer) || !seqs.has(peer)) return
  if (last <= (seqs.get(peer) ?? 0)) wholeAt.set(peer, Date.now())
  // asked once for each: a message the server does not give this side is no reason to ask for ever
  else if (askedFor.get(peer) !== last) { askedFor.set(peer, last); fetchNew(peer) }
}

// fetchOne reads a message that changed and passes it on
function fetchOne(peer: string, id: string, tl = trFor()) {
  const at = own
  if (!at) return
  get<{ list: Wire[] }>(msgsPath(at.side, peer) + query({ id, tl })).then(r => {
    if (own !== at) return
    for (const w of r.list) { const msg = toMsg(w, chat.user); onUpdate.forEach(f => f(peer, msg)) }
  }).catch(() => null)
}

// ---- translation (§6.13): what the other side wrote, in the reader's language ----
// As in WeChat, nothing is translated by itself: the reader long-presses a
// message and picks "translate". It goes into the page's language, or the one
// picked in the message settings; reads bring the translations that were
// asked for. "Hide translation" is kept on this device.
const TR_LANG = 'ix-tr-lang', TR_HIDE = 'ix-tr-hide'
export function trTarget(): string { try { return localStorage.getItem(TR_LANG) || locale.value } catch { return locale.value } }
export function setTrTarget(lang: string) { try { lang ? localStorage.setItem(TR_LANG, lang) : localStorage.removeItem(TR_LANG) } catch { /* only a preference */ } }
const trFor = () => chat.translate ? trTarget() : ''
// translateOne asks for one of the other side's messages: 'shown' (it was
// there: it comes as a change of that message), 'wait' (being made: it comes
// when it is ready) or 'none' (written in the reader's language, or in one
// not known)
export async function translateOne(side: Side, peer: string, id: string): Promise<'shown' | 'wait' | 'none'> {
  const st = await post<{ tr?: string; pending?: boolean }>(msgsPath(side, peer) + `/${encodeURIComponent(id)}/translate`, { lang: trTarget() })
    .catch(e => { throw ownError(e) })
  if (st.tr) { fetchOne(peer, id); return 'shown' }
  return st.pending ? 'wait' : 'none'
}
function readHidden(): string[] { try { return JSON.parse(localStorage.getItem(TR_HIDE) || '[]') } catch { return [] } }
const trHidden = reactive(new Set<string>(readHidden()))
// trShown: a translation is shown unless it was hidden on this device
export const trShown = (id: string | number) => !trHidden.has(String(id))
export function hideTr(id: string | number, hide: boolean) {
  if (hide) trHidden.add(String(id)); else trHidden.delete(String(id))
  try { localStorage.setItem(TR_HIDE, JSON.stringify([...trHidden].slice(-300))) } catch { /* only a preference */ }
}
function query(q: Record<string, string | number>): string {
  const s = Object.entries(q).filter(([, v]) => v !== '' && v !== 0).map(([k, v]) => `${k}=${encodeURIComponent(String(v))}`).join('&')
  return s ? '?' + s : ''
}

let hooked = false
function ownHints() {
  if (hooked) return
  hooked = true
  window.addEventListener('live-chat', e => {
    // r: read up to that message; s: by this side, on another page; g: the push notifications it closes
    const h = (e as CustomEvent<{ u?: string; p?: string; r?: number; s?: boolean; g?: string; e?: string }>).detail
    if (!own || !h?.p || h.u !== chat.user) return
    if (h.r) { onRead.forEach(f => f(h.p!, Number(h.r), !!h.s)); if (h.s && h.g) closeNotes(h.g) }
    else if (!watched.includes(h.p)) onOther.forEach(f => f(h.p!))
    else if (h.e) fetchOne(h.p, h.e)
    else fetchNew(h.p)
  })
  // The conversations open here are asked for new messages when a hint may
  // have been missed (live.ts), when no stream on the page tells of them,
  // and every five minutes all the same (docs/IM_PERF_DESIGN.md LT7)
  const inFront = () => own && document.visibilityState === 'visible' && onMessage.size > 0
  const ask = (missed: boolean) => {
    if (!inFront()) return
    for (const p of watched) if (seqs.has(p) && (missed || !chatsTold() || Date.now() - (wholeAt.get(p) ?? 0) > WHOLE)) fetchNew(p)
  }
  let owed = false // missed while nobody looked
  window.addEventListener('live-behind', () => { if (inFront()) ask(true); else owed = true })
  // the signal is back: what came while it was gone could not be read
  window.addEventListener('online', () => ask(false))
  document.addEventListener('visibilitychange', () => { if (inFront()) { ask(owed); owed = false } })
  window.setInterval(() => ask(false), 20000)
}

// ---- words ----
export function clock(at: number | string): string {
  const d = new Date(at), now = new Date()
  const hm = `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
  if (d.toDateString() === now.toDateString()) return hm
  const md = `${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
  return d.getFullYear() === now.getFullYear() ? `${md} ${hm}` : `${d.getFullYear()}-${md} ${hm}`
}
export function day(at: number | string): string {
  const d = new Date(at), now = new Date()
  if (d.toDateString() === now.toDateString()) return clock(at)
  const md = `${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
  return d.getFullYear() === now.getFullYear() ? md : `${d.getFullYear()}-${md}`
}
// lastTick: the last message is this side's own, read by the other side or not (§5.1)
export function lastTick(c: { last_sender: string; last_id: number; peer_read_id: number }, mine: string): 'read' | 'sent' | '' {
  if (c.last_sender !== mine || !c.last_id) return ''
  return c.peer_read_id >= c.last_id ? 'read' : 'sent'
}
export function lastLine(c: ChatThread, self: 'customer' | 'store'): string {
  if (c.last_kind === 'recalled') return t(c.last_sender === self ? 'ix.recalled_me' : self === 'store' && c.last_sender === 'customer' ? 'ix.recalled_cust' : 'ix.recalled_them')
  const body = c.last_kind === 'image' ? t('ch.kind_image') : c.last_kind === 'order' ? t('ch.kind_order') : c.last_kind === 'voice' || c.last_kind === 'video' ? t('ch.kind_' + c.last_kind)
    : c.last_kind === 'quick' ? t('ch.q.' + c.last_text)
    : c.last_kind.startsWith('card') ? cardLine(c.last_kind, c.last_text) : c.last_kind.startsWith('sticker') ? stickerLine(c.last_kind, c.last_text) : c.last_text
  return c.last_sender === self ? t('ch.you') + body : body
}

extend({
  'ch.from_brand': ['顾客从这个品牌发来', 'Customer wrote to this brand'],
  'ch.title': ['消息', 'Messages'],
  'sp.title': ['平台客服', 'Platform support'], 'sp.online': ['在线客服', 'Chat with support'], 'sp.ava': ['客', 'S'],
  'sp.start': ['有什么问题，直接发消息给平台客服。', 'Write to platform support about anything.'],
  'sp.tip': ['平台客服会尽快回复。订单的问题也可以先联系商家。', 'Platform support will answer soon. For an order, you can also ask the store first.'],
  'sp.hours': ['服务时间：{h}', 'Hours: {h}'], 'sp.call': ['打电话给客服', 'Call support'],
  'sp.store_tip': ['这里是平台客服，帮你处理账号、结算、上架、投诉等问题。门店的店长和前台共用这个会话。', 'Platform support helps with your account, payouts, listings and complaints. Managers and the desk share this conversation.'],
  'sp.store_start': ['还没有消息。有问题可以直接问平台。', 'No messages yet. Ask the platform anything.'],
  'sp.you_store': ['平台客服：', 'Support: '], 'ch.tab_chats': ['聊天', 'Chats'], 'ch.tab_notices': ['通知', 'Notices'],
  'ch.none': ['还没有聊天。在店铺页或订单页点“联系商家”就可以开始。', 'No chats yet. Tap "Contact store" on a store or an order to start.'],
  'ch.keep': ['聊天记录保留 180 天', 'Chats are kept for 180 days'],
  'ch.contact_store': ['联系商家', 'Contact store'], 'ch.contact_customer': ['联系顾客', 'Message customer'],
  'ch.input': ['输入消息…', 'Type a message…'], 'ch.input_desk': ['输入消息，回车发送…', 'Type a message, Enter to send…'],
  'ch.read': ['已读', 'Read'], 'ch.sending': ['发送中…', 'Sending…'], 'ch.failed': ['没发出去，点这里重发', 'Not sent. Tap to retry'],
  'ch.earlier': ['查看更早的消息', 'Earlier messages'], 'ch.start': ['有什么想问商家的，直接发消息。', 'Ask the store anything.'],
  'ch.start_desk': ['还没有消息。可以先给这位顾客发一条。', 'No messages yet. You can write first.'],
  'ch.kind_image': ['[图片]', '[Picture]'], 'ch.kind_order': ['[订单]', '[Order]'], 'ch.kind_voice': ['[语音]', '[Voice message]'], 'ch.kind_video': ['[视频]', '[Video]'],
  'ch.q.eta': ['还要多久？', 'How much longer?'], 'ch.q.door': ['能帮我放门口吗？', 'Can you leave it at the door?'], 'ch.q.thanks': ['谢谢！', 'Thank you!'],
  'ch.q_hide': ['收起常用句', 'Hide these'],
  'ch.tr': ['翻译', 'Translate'], 'ch.tr_hide': ['隐藏译文', 'Hide translation'], 'ch.tr_wait': ['正在翻译…', 'Translating…'],
  'ch.tr_none': ['这条消息不用翻译', 'This message needs no translation'],
  'ch.reply_minutes': ['通常几分钟内回复', 'Usually replies within minutes'], 'ch.reply_hour': ['通常 1 小时内回复', 'Usually replies within an hour'],
  'ch.reply_hours': ['通常几小时内回复', 'Usually replies within a few hours'],
  'ch.reply_time_on': ['告诉顾客本店通常多久回复', 'Tell customers how soon you usually reply'],
  'ch.reply_time_hint': ['按最近 30 天营业时间内的回复速度算，回复少于 10 次时不显示', 'Worked out from your replies during opening hours in the last 30 days; not shown with fewer than 10'], 'ch.other': ['[这条消息在这里看不了]', '[This message cannot be shown here]'],
  'ch.open': ['营业中', 'Open'], 'ch.closed': ['已打烊', 'Closed'], 'ch.closed_note': ['商家现在不在营业时间，可能要晚一些才回复。急事请打电话。', 'The store is closed now and may answer later. Call for anything urgent.'],
  'ch.call': ['打电话给商家', 'Call the store'], 'ch.privacy': ['为了处理纠纷和保障安全，平台可以查看聊天内容（包括撤回的消息）。', 'To settle disputes and keep people safe, the platform can read chats, including unsent messages.'],
  'ch.connecting': ['正在连接…', 'Connecting…'], 'ch.down': ['聊天连接断开了，正在重试', 'Chat is disconnected, retrying'], 'ch.retry': ['重新连接', 'Reconnect'],
  'ch.err_RECALL_LATE': ['发出超过 15 分钟，不能撤回了', 'It has been more than 15 minutes; this message can no longer be unsent'],
  'ch.err_CHAT_DOWN': ['聊天暂时不可用，请稍后再试，急事请打电话', 'Chat is unavailable right now. Try again later, or call.'],
  'ch.err_CHAT_MUTED': ['你暂时不能发消息，如有疑问请联系平台客服', 'You cannot send messages for now. Contact support if this is a mistake.'],
  'ch.err_CHAT_CLOSED': ['暂时无法联系这家店，请打电话', 'This store cannot be messaged right now. Please call.'],
  'ch.err_CHAT_BLOCKED': ['暂时无法联系这家店，请打电话', 'This store cannot be messaged right now. Please call.'],
  'ch.err_CHAT_NO_ORDER': ['只能主动联系 7 天内在本店下过单的顾客', 'You can only write first to customers who ordered in the last 7 days'],
  'ch.err_CHAT_TOO_FAST': ['发得太快了，请稍等一下', 'Too many messages. Wait a moment.'],
  'ch.err_CHAT_TOO_MANY': ['今天新开的聊天太多了，明天再试', 'Too many new chats today. Try again tomorrow.'],
  'ch.err_VALIDATION': ['这条消息发不了（太长或格式不支持）', 'This message cannot be sent (too long or not supported)'],
  'ch.err_FORBIDDEN': ['你没有回复顾客的权限', 'You are not allowed to answer customers'],
  'ch.err_NOT_FOUND': ['找不到对方', 'The other side was not found'],
  'ch.err_BAD_RECORDING': ['这段录音发不了，请再录一次', 'This recording cannot be sent. Record it again.'],
  'ch.err_RIDER_CHAT_NO_MEDIA': ['这里暂时不能发语音和视频', 'Voice messages and videos cannot be sent here for now'],
  'ch.err_BAD_IMAGE': ['这张图片发不了，请换一张（支持常见照片格式）', 'This picture cannot be sent. Try another one.'],
  'ch.err_CARD_PROMO_WEEK': ['顾客 48 小时内没说话，这张卡片算一次店铺优惠；7 天内已收过本店优惠，这次不能发', 'The customer has not written for 48 hours, so this card counts as one of your offers; they had one within 7 days, so it cannot go now'],
  'ch.err_CARD_PROMO_DAY': ['这位顾客今天收到的店铺优惠已经够多了，明天再发', 'This customer has had enough offers from stores today. Try tomorrow.'],
  'ch.err_CARD_PROMO_OPTOUT': ['这位顾客不再接收本店优惠。等顾客找你，或者发订单卡、店铺卡', 'This customer takes no offers from you. Wait until they write, or send an order or the store card.'],
  'ch.err_CARD_NOT_HERE': ['这张卡片不能发到这个会话（只能发给卡片所属的店或平台客服）', 'This card cannot go to this conversation (only to its own store or to platform support)'],
  'ch.err_CARD_NOT_YOURS': ['这是别人的，不能发', 'This belongs to someone else and cannot be sent'],
  'ch.err_CHAT_NO_ACCOUNT': ['这位顾客下单时没有登录账号，不能发消息，请打电话', 'This customer ordered without an account. Please call instead.'],
  'ch.pic': ['发图片', 'Send a picture'], 'ch.send_order': ['发订单', 'Send an order'], 'ch.pick_order': ['选择要发送的订单', 'Choose an order to send'],
  'ch.no_orders_here': ['在这家店还没有订单', 'No orders with this store yet'], 'ch.order_card': ['订单 #{no}', 'Order #{no}'], 'ch.order_gone': ['订单', 'Order'],
  'ch.view_order': ['查看订单 ›', 'View order ›'], 'ch.auto': ['自动回复', 'Automatic reply'],
  'ch.quick': ['快捷回复', 'Quick replies'], 'ch.quick_manage': ['设置', 'Manage'], 'ch.quick_add': ['添加一条快捷回复', 'Add a quick reply'], 'ch.quick_none': ['还没有快捷回复。把常说的话加进来，回复时点一下就能填好。', 'No quick replies yet. Add what you say often and fill it in with one tap.'],
  'ch.quick_defaults': ['加入几条常用的', 'Add some common ones'], 'ch.auto_title': ['打烊自动回复', 'Automatic reply while closed'],
  'ch.auto_hint': ['不在营业时间收到顾客消息时，自动回这一句（同一位顾客 6 小时内只回一次）。', 'Sent when a customer writes outside opening hours (once in 6 hours per customer).'],
  'ch.auto_placeholder': ['留空就用默认的：现在不在营业时间，营业后会尽快回复您。', 'Leave empty for the standard sentence.'], 'ch.auto_manager': ['只有店长能改', 'Only a manager can change this'],
  'ch.add': ['添加', 'Add'],
  'ch.q1': ['您好，已经收到您的消息，马上为您处理。', 'Hello, we got your message and are on it.'], 'ch.q2': ['您的餐正在制作中，请稍等。', 'Your order is being prepared.'],
  'ch.q3': ['骑手已经出发，很快送到。', 'The rider is on the way.'], 'ch.q4': ['不好意思让您久等了。', 'Sorry to keep you waiting.'],
  'ch.more': ['更多', 'More'], 'ch.push_ask': ['开启提醒，商家回复时通知你', 'Turn on reminders to hear when the store answers'], 'ch.push_on': ['开启', 'Turn on'],
  'ch.push_denied': ['浏览器不允许这个网站发通知，要在浏览器设置里打开', 'This browser blocks notifications from this site. Allow them in its settings.'],
  'ch.push_ask_desk': ['开启新消息提醒（页面关了也能收到）', 'Turn on reminders for new messages (even with the page closed)'], 'ch.push_is_on': ['新消息提醒已开启', 'Reminders are on'], 'ch.push_off': ['关闭', 'Turn off'],
  'ch.quiet': ['不再提醒这家店的消息', 'No reminders about this store'], 'ch.unquiet': ['恢复这家店的消息提醒', 'Remind me about this store again'], 'ch.quiet_on': ['已关闭这家店的消息提醒', 'Reminders about this store are off'],
  'ch.report_store': ['举报这个商家', 'Report this store'], 'ch.report_customer': ['举报这位顾客', 'Report this customer'], 'ch.reported': ['举报已提交，平台会查看这个聊天', 'Report sent. The platform will look at this chat.'],
  'ch.hide': ['删除这个聊天', 'Remove this chat'], 'ch.hide_confirm': ['只在你这边不再显示，商家那边还在。对方再发消息时会重新出现。确定吗？', 'It disappears on your side only, and comes back when the store writes again. Continue?'],
  'ch.block': ['拉黑这位顾客', 'Block this customer'], 'ch.unblock': ['取消拉黑', 'Unblock'], 'ch.block_confirm': ['拉黑后这位顾客不能再给本店发消息，下单不受影响。确定吗？', 'This customer will not be able to message the store; ordering is not affected. Continue?'],
  'ch.blocked_note': ['已拉黑：这位顾客不能给本店发消息。', 'Blocked: this customer cannot message the store.'],
  'ch.rp_harassment': ['骚扰', 'Harassment'], 'ch.rp_spam': ['广告或刷屏', 'Advertising or spam'], 'ch.rp_fraud': ['欺诈', 'Fraud'], 'ch.rp_abuse': ['辱骂或不当内容', 'Abuse or improper content'], 'ch.rp_other': ['其他', 'Other'],
  'ch.rp_detail': ['补充说明（选“其他”时必填）', 'Details (needed for "Other")'], 'ch.rp_note': ['提交后平台会查看这个聊天的内容。', 'The platform will read this chat after you send the report.'], 'ch.rp_send': ['提交举报', 'Send report'],
  'ch.img_gone': ['图片已过期', 'Picture expired'],
  // the store's side
  'ch.nav': ['消息', 'Messages'], 'ch.search': ['搜索顾客、手机尾号、订单号', 'Search name, phone ending, order no.'],
  'ch.f_all': ['全部', 'All'], 'ch.f_unread': ['未读', 'Unread'], 'ch.f_active': ['进行中订单', 'Open orders'],
  'ch.pick': ['点左边的聊天查看内容', 'Choose a chat on the left'], 'ch.none_desk': ['还没有顾客发来消息', 'No messages from customers yet'],
  // a program answering for the platform's support, or an account of the platform writing to a store (docs/OPS_API_DESIGN.md YY50, YY51)
  'ch.ai': ['AI 回复', 'AI reply'],
  'ch.ai_first': ['我是河马的 AI 助手，回答不对可以随时说“转人工”。', 'I am Hippo’s AI assistant. If my answer is not right, say “talk to a person” any time.'],
  'ch.ops': ['平台运营号', 'Platform account'],
  'ch.tail': ['尾号 {n}', 'ending {n}'], 'ch.orders_here': ['在本店下过 {n} 单', '{n} orders here'],
  'ch.customer': ['顾客', 'Customer'], 'ch.current_order': ['当前订单', 'Current order'], 'ch.recent_orders': ['最近订单', 'Recent orders'],
  'ch.open_order': ['打开订单 ›', 'Open order ›'], 'ch.no_orders': ['还没有订单', 'No orders yet'], 'ch.shared': ['全店共用一个收件箱，顾客只看到店名。', 'The whole store shares this inbox; customers see the store name only.'],
})
