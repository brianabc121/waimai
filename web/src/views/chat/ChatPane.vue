<script setup lang="ts">
// One conversation: the messages and the box to write in. The customer's chat
// page, the store's message page and the platform's support pages all use it.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { money, t } from '../../i18n'
import { chat, chatBase, chatVoiceMaxSec, clock, connect, heardIt, history, listen, react, reactsNew, reactsSeen, reactsSeenOf, recall, receipt, sendCards, sendImage, sendOrder, sendQuick, sendSticker, sendText, sendVoice, hideTr, translateOne, trShown, type AssistChoice, type ChatEx, type ChatMsg, type ChatOrder, type MsgQuote, type MsgReact, type Side, type DeskSeen } from '../../chat'
import { kbSources, sourceLine, type KBSource } from '../../assist'
import { cardKey, cardLink, cardOpened, claimFromCard, keepChatLocation, lookCards, pasteTargets, unfurl, type CardMsg, type CardRef, type CardSide, type CardView, type PasteTarget, type Unfurled } from '../../cards'
import { clipView, currentClip, dismissHere, rememberCard, type Clip } from '../../cardClip'
import AssistCards from './AssistCards.vue'
import CardPicker from './CardPicker.vue'
import LocationPick from './LocationPick.vue'
import StickerBig from './StickerBig.vue'
import StickerLock from './StickerLock.vue'
import StickerMsg from './StickerMsg.vue'
import StickerPanel from './StickerPanel.vue'
import StickerSuggest from './StickerSuggest.vue'
import { noteSent, stickerPicked, type StickerSide, type StickerView } from '../../stickers'
import { can } from '../../session'
import { locError, type ChatLoc } from '../../locations'
import type { BrandRef } from '../../types'
import { layout, unreadFrom, PHOTO_MAX } from '../../im/msgs'
import '../../im/find' // its words: a message found too far back
import { useChatScroll } from '../../im/scroll'
import { CACHE_MSGS, cached, draftOf, keep, setDraft, touched } from '../../im/local'
import { heard, pinger } from '../../im/typing'
import MsgMeta, { type Tick } from '../im/MsgMeta.vue'
import JumpDown from '../im/JumpDown.vue'
import LinkText from '../im/LinkText.vue'
import ImageGrid from '../im/ImageGrid.vue'
import MediaViewer, { type ViewPic } from '../im/MediaViewer.vue'
import PhotoSend from '../im/PhotoSend.vue'
import MsgMenu, { type MenuItem } from '../im/MsgMenu.vue'
import QuoteBlock from '../im/MsgQuote.vue'
import MsgReacts from '../im/MsgReacts.vue'
import { RECALL_MS, quoteText, usePress } from '../../im/press'
import { canRecord, mmss, recordVoice, type Recording } from '../../riderChat'
import { useChatVideos } from '../../video/useChatVideos'
import ChatVideoBubble from '../../video/ChatVideoBubble.vue'
import ChatVideoMsg from '../../video/ChatVideoMsg.vue'
import ChatVideoPick from '../../video/ChatVideoPick.vue'
import VoiceBubble from '../im/VoiceBubble.vue'
import './chatpane.css'
import '../im/im.css'
import { ding, sendKey } from '../../im/prefs'
import { drop, flush, keeps, newCid, offline, onOutbox, outbox, queue, retryLater, waitingIn, type Waiting } from '../../im/outbox'
import { afterSend } from '../../homeApp'
import { useSeen } from '../../im/seen'
import { nextWait } from '../../im/reconnect'
import { later, useReactsNew } from '../../im/reactsNew'
import { receiptLine, seenText } from '../../im/receipt'
import { lazyPart } from '../../lazyPart'

// what is on a card brings the directory, events, homes and more: down only where there is one
const CardMessage = lazyPart(() => import('./CardMessage.vue'), 'card')

const props = defineProps<{
  peer: string
  self: 'customer' | 'store' | 'platform'
  branchId?: Side // the account this page writes as: the store's branch, or 'platform'
  staff?: { uid: number; name: string }
  peerReadId: number // the other side read up to this message (docs/READ_RECEIPT_DESIGN.md §12.1)
  blocked?: string // why nothing can be sent, when it cannot
  desk?: boolean // the store desk (wording of the box)
  uploadPath: string // where this conversation's pictures are uploaded
  orders?: ChatOrder[] // the customer's orders with the store: what a card shows and what can be sent
  emptyText?: string // shown before the first message
  brand?: number // sent with each message: the brand whose page the customer is on, or the one a store writes to support about
  brands?: BrandRef[] // the brands the other side's messages can be about, to name them
  brandNote?: string // what the brand line says; the customer wrote to this brand by default
  botOwner?: string // whose assistant writes: "<store> · <assistant>" over its messages
  placeholder?: string // the box's hint, when the page has a better one
  slug?: string // the customer's chat with a store: the store, for its products and what is done with its cards
  cardBrand?: number // the brand the conversation is with: the products the desk's drawer offers
  title?: string // who the conversation is with: over the pictures shown full screen
  unread?: number // how many of the other side's messages were new when it opened: the line over them
  draftKey?: string // the customer's side: where the words not sent are kept on this device (§6.5)
  typingKey?: string // where "正在输入…" of the other side is heard (im/typing.ts): cleared when their message comes
  typing?: (act?: string) => Promise<unknown> // tells the other side this one writes (§6.14), or sends a video
  find?: string // a message found (§6.17): opened there, not at the first new one
  seenLine?: DeskSeen // the store's or the platform's: who of them saw the other side's last message (docs/READ_RECEIPT_DESIGN.md §6.1)
  // @seen: read up to this message, of this conversation (peer). A prop and
  // not an event, so that its promise comes back: a report that fails is
  // made again (im/seen.ts), and the page hears whose conversation it was
  // even as the pane closes for the next one (review 21f1e0c F10a-7, F10a-10)
  onSeen?: (to: number, peer: string) => unknown
}>()
const router = useRouter()
const extra = (): ChatEx | undefined => props.staff || props.brand ? { ...props.staff, ...(props.brand ? { brand: props.brand } : {}) } : undefined
// the brand the other side's message is about, shown where it changes (several brands only)
function brandAt(i: number): BrandRef | null {
  const m = list.value[i]
  if (!props.brands || props.brands.length < 2 || m.mine || !m.brand) return null
  for (let j = i - 1; j >= 0; j--) {
    const p = list.value[j]
    if (!p.mine && p.brand) return p.brand === m.brand ? null : props.brands.find(b => b.id === m.brand) ?? null
  }
  return props.brands.find(b => b.id === m.brand) ?? null
}
const emit = defineEmits<{ activity: []; there: []; order: [order: ChatOrder]; drafting: [on: boolean]; optout: [msg: string] }>()

const list = ref<ChatMsg[]>([])
// the store's desk: where the learnt pieces an assistant's message used came
// from, "学到的 · 小林 11-28 的回复" (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §8.1)
const sources = ref<Record<string, KBSource>>({})
const askedKB = new Set<number>()
watch(() => list.value.flatMap(m => (m.bot && m.kb) || []).join(','), async () => {
  const bid = props.branchId
  if (props.self !== 'store' || typeof bid !== 'number') return
  const fresh = [...new Set(list.value.flatMap(m => (m.bot && m.kb) || []))].filter(id => !askedKB.has(id)).slice(0, 100)
  if (!fresh.length) return
  fresh.forEach(id => askedKB.add(id))
  try { const r = await kbSources(bid, fresh); sources.value = { ...sources.value, ...r.sources } } catch { /* the line is a hint only */ }
})
function learnt(m: ChatMsg): string {
  const s = m.kb?.map(id => sources.value[String(id)]).find(Boolean)
  return s ? sourceLine(s) : ''
}
const end = ref(true), loading = ref(true), error = ref('')
const draft = ref(''), box = ref<HTMLElement | null>(null)
watch(() => !!draft.value.trim(), on => emit('drafting', on))
// how far the other side read, as a message number: only forward (§4)
const readTo = ref(0)
watch(() => props.peerReadId, v => { readTo.value = Math.max(readTo.value, v || 0) }, { immediate: true })

// how the list scrolls (docs/IM_UX_DESIGN.md §6.4): reaching the top reads earlier ones
const scroll = useChatScroll(box, { older: () => earlier(), hasOlder: () => !end.value && !loading.value })
function toBottom() { scroll.toBottom() }
// what was read: the last message on screen, while the page is in front (docs/READ_RECEIPT_DESIGN.md §4)
const seenCtl = useSeen(box, to => props.onSeen?.(to, props.peer))
function seen() { seenCtl.check() }
// the other side's reactions to my messages not seen yet: the "❤" button (docs/READ_RECEIPT_DESIGN.md §9)
const newReacts = computed(() => list.value.filter(m => m.mine && m.seq && reactsNew(m.reacts)).length)
const tellSeen = later(keys => reactsSeen(props.branchId, props.peer, keys.map(Number)))
const rx = useReactsNew(box, keys => {
  for (const m of list.value) if (m.seq && keys.includes(String(m.seq))) m.reacts = reactsSeenOf(m.reacts)
  if (acts.value) tellSeen(keys)
})
// the other side's voice message (video) played once: every device of mine, and the sender, hear it (§8)
function doHeard(m: ChatMsg) {
  if (m.mine || m.heard !== false || !m.seq || !acts.value) return
  m.heard = true
  void heardIt(props.branchId, props.peer, m.id).catch(() => { m.heard = false })
}
// the first new message when the conversation opened: "N new messages" over it
const newId = ref(''), newCount = ref(0)

// The customer's conversation as this device kept it shows at once (§8),
// and is replaced by the server's when it comes: the sent messages only.
const cacheKey = computed(() => props.self === 'customer' && props.draftKey ? 'msgs:' + props.draftKey : '')
const plain = (ms: ChatMsg[]) => JSON.parse(JSON.stringify(ms.filter(m => m.state === 'sent').slice(-CACHE_MSGS))) as ChatMsg[]
function keepList() { if (cacheKey.value && !loading.value && list.value.length) void keep(cacheKey.value, plain(list.value)) }
onBeforeUnmount(keepList)

async function load() {
  loading.value = true; error.value = ''; list.value = []; readTo.value = props.peerReadId || 0
  seenCtl.reset()
  const peer = props.peer
  try {
    const key = cacheKey.value
    const kept = key ? await cached<ChatMsg[]>(key) : null
    if (kept?.length && peer === props.peer && loading.value && !list.value.length) { list.value = kept; scroll.openAt() }
    const r = await history(props.branchId, peer)
    if (peer !== props.peer) return
    list.value = r.list; end.value = r.end
    if (key) void keep(key, plain(r.list))
    const n = props.unread ?? 0, at = unreadFrom(r.list, n, m => !m.mine)
    newId.value = at >= 0 ? r.list[at].id : ''; newCount.value = n
    const found = props.find
    if (found) void nextTick(() => highlight(found).then(ok => { if (!ok) scroll.openAt(newId.value ? '[data-new]' : undefined) }))
    else scroll.openAt(newId.value ? '[data-new]' : undefined)
    if (r.list.some(m => !m.mine)) seen()
  } catch (e) { if (!offline(e) || !outKey()) error.value = (e as Error).message }
  if (peer === props.peer) list.value.push(...waiting())
  loading.value = false
  void flush()
}
// ---- without signal (§8): a customer's words wait on this device with ⏱ ----
// read each time, not kept: keeps() turns true once the chat connects, and a
// computed would have kept its first '' for good (review 58fcf7d M22)
const outKey = () => props.self === 'customer' && props.draftKey && keeps() ? props.draftKey : ''
const holds = new Map<string, Waiting>() // the messages written on this page that can wait
function waiting(): ChatMsg[] {
  const key = outKey()
  if (!key) return []
  // the server kept it, but its answer was lost: it went out, and is shown
  // once (review 58fcf7d M23)
  for (const w of waitingIn(key)) if (list.value.some(m => m.id === w.cid)) drop(w.cid)
  return waitingIn(key).filter(w => !list.value.some(m => m.cid === w.cid)).map(w => {
    holds.set(w.cid, w)
    return { id: 'local-' + w.cid, cid: w.cid, mine: true, kind: 'text', text: w.text, at: w.at, reply: w.reply,
      state: w.failed ? 'failed' : 'waiting', error: w.failed, retry: () => sendText(w.side, w.peer, w.text, w.ex) }
  })
}
function hold(m: ChatMsg): boolean {
  const w = m.cid ? holds.get(m.cid) : undefined
  if (!w || !outKey()) return false
  w.failed = undefined; w.tries = 0
  queue(w)
  m.state = 'waiting'; m.error = ''
  // the device is on line but the server did not answer (a time-out, a 502):
  // nothing else would send it, so it is tried again in a while (review 58fcf7d M24)
  if (navigator.onLine) retryLater()
  return true
}
// drop a message that cannot go (the server said no): from the page and the device
function dropOut(m: ChatMsg) {
  if (m.cid) drop(m.cid)
  list.value = list.value.filter(x => x !== m)
}
// earlier reads the page before the first message shown; the scroller keeps
// what was on screen where it was
let readingEarlier: Promise<void> | null = null
function earlier(): Promise<void> {
  return readingEarlier ??= (async () => {
    const first = list.value.find(m => m.seq)
    if (!first || end.value) return
    try {
      const r = await history(props.branchId, props.peer, first.seq)
      list.value = [...r.list.filter(m => !list.value.some(x => x.id === m.id)), ...list.value]; end.value = r.end
    } catch (e) { error.value = (e as Error).message }
  })().finally(() => { readingEarlier = null })
}
async function earlierKeep() { await scroll.older() }

// a tap on a button under the assistant's latest message: sent as if typed,
// with what it meant (docs/MESSAGE_ASSISTANT_DESIGN.md §6.1)
function choose(c: AssistChoice) {
  if (props.blocked) return
  const peer = props.peer, branch = props.branchId, ex: ChatEx = { ...(extra() ?? {}), ...(c.a ? { ast: c.a } : {}) }
  list.value.push({ id: 'local-' + Date.now() + Math.random(), mine: true, kind: 'text', text: c.t, at: Date.now(), state: 'sending', retry: () => sendText(branch, peer, c.t, ex) })
  toBottom()
  void deliver(list.value[list.value.length - 1])
}
// say sends a sentence the page wrote ("talk to staff"), with what it means
function say(text: string, more: ChatEx = {}) { choose({ t: text, a: more.ast }) }
const lastBot = computed(() => {
  const m = list.value[list.value.length - 1]
  return m && m.bot && !m.mine ? m.id : '' // the assistant wrote to this side
})
// the line "X took over" where a member of staff first writes after the assistant (the desk only)
function tookOver(i: number): string {
  const m = list.value[i]
  if (props.self === 'customer' || !m.mine || m.bot || m.auto || m.api) return ''
  for (let j = i - 1; j >= 0; j--) {
    const p = list.value[j]
    if (p.mine) return p.bot ? (m.staff ? t('ast.taken_line', { name: m.staff }) : t('ast.staff_line')) : ''
  }
  return ''
}
// highlight scrolls to a message and marks it a moment: the "their words"
// link of a request card. Older pages are read for it a few times at most.
const lit = ref('')
async function highlight(id: string): Promise<boolean> {
  for (let n = 0; n < 4 && !list.value.some(m => m.id === id) && !end.value; n++) await earlier()
  if (!list.value.some(m => m.id === id)) return false
  lit.value = id
  await nextTick()
  box.value?.querySelector(`[data-mid="${CSS.escape(id)}"]`)?.scrollIntoView({ block: 'center', behavior: 'smooth' })
  window.setTimeout(() => { if (lit.value === id) lit.value = '' }, 4000)
  return true
}

async function deliver(m: ChatMsg) {
  m.state = 'sending'; m.error = ''
  ping.reset()
  try {
    const sent = await (m.retry ? m.retry() : sendText(props.branchId, props.peer, m.text, extra()))
    if (m.cid) drop(m.cid)
    Object.assign(m, sent, { state: 'sent' })
    emit('activity'); touched()
    if (props.self === 'customer') afterSend()
  } catch (e) {
    if (offline(e) && hold(m)) return
    m.state = 'failed'; m.error = (e as Error).message
    emit('activity') // refused: what the heading says of writing here may be old
    if ((e as { code?: string }).code === 'CHAT_NEED_MEMBER') locking.value = true // a GIF without the membership: the same words as the lock (§7.2)
  }
}
function send() {
  const text = draft.value.trim()
  if (!text || props.blocked) return
  const q = quoting.value, peer = props.peer, branch = props.branchId, cid = newCid()
  const ex: ChatEx = { ...(extra() ?? {}), ...(q ? { re: q.id } : {}), cid }
  const m: ChatMsg = { id: 'local-' + cid, cid, mine: true, kind: 'text', text, at: Date.now(), state: 'sending', staff: props.staff?.name,
    ...(q ? { reply: quoteOf(q) } : {}), retry: () => sendText(branch, peer, text, ex) }
  const key = outKey()
  if (key) holds.set(cid, { cid, conv: key, side: branch, peer, text, ex, at: m.at, reply: m.reply })
  list.value.push(m)
  draft.value = ''; quoting.value = null
  toBottom()
  const at = list.value[list.value.length - 1]
  if (!navigator.onLine && hold(at)) return
  void deliver(at)
}
function local(kind: 'text' | 'image' | 'order' | 'cards' | 'sticker' | 'voice' | 'video', more: Partial<ChatMsg>): ChatMsg {
  list.value.push({ id: 'local-' + Date.now() + Math.random(), mine: true, kind, text: '', at: Date.now(), state: 'sending', staff: props.staff?.name, ...more })
  toBottom()
  return list.value[list.value.length - 1]
}
// pictures (§6.10): up to 9 are looked at first, with a line of words to go
// after them; each is shown at once from the device, then uploaded and sent,
// one after the other so that they arrive in order
const photos = ref<File[] | null>(null)
function pickImage(e: Event) {
  const input = e.target as HTMLInputElement, files = [...(input.files ?? [])].filter(f => f.type.startsWith('image/') || !f.type)
  input.value = ''
  if (!files.length || props.blocked) return
  photos.value = files
}
async function sendPhotos(files: File[], caption: string) {
  photos.value = null
  if (props.blocked) return
  const peer = props.peer, branch = props.branchId, path = props.uploadPath, staff = extra()
  const msgs = files.slice(0, PHOTO_MAX).map(file => local('image', { image: URL.createObjectURL(file), retry: () => sendImage(branch, peer, path, file, staff) }))
  let words: ChatMsg | null = null
  if (caption) {
    list.value.push({ id: 'local-' + Date.now() + Math.random(), mine: true, kind: 'text', text: caption, at: Date.now() + 1, state: 'sending', staff: props.staff?.name })
    words = list.value[list.value.length - 1]
  }
  for (const m of msgs) await deliver(m)
  if (words) await deliver(words)
}
// ---- voice messages and videos (§6.11), with this system as the engine ----
// the round button records when the box is empty: tap, speak, tap send
const canVoice = computed(() => chat.voice && canRecord())
// starting: the microphone is being asked for; left: the page went meanwhile,
// so a recording that starts then is stopped, not left on (review 58fcf7d M28)
let rec: Recording | null = null, recTick = 0, starting = false, left = false
const recording = ref(false), recSec = ref(0)
async function startRec() {
  if (rec || starting || props.blocked) return
  closePanel()
  starting = true
  let r: Recording | null = null
  try { r = await recordVoice() } catch (e) { if (!left) showToast((e as Error).message); return } finally { starting = false }
  if (left || rec) { r.cancel(); return }
  rec = r
  recording.value = true; recSec.value = 0
  const began = Date.now()
  recTick = window.setInterval(() => {
    recSec.value = Math.floor((Date.now() - began) / 1000)
    if (recSec.value >= chatVoiceMaxSec) void endRec(true)
  }, 250)
}
async function endRec(send: boolean) {
  const r = rec
  rec = null; clearInterval(recTick); recording.value = false
  if (!r) return
  if (!send) { r.cancel(); return }
  const sound = await r.stop(), sec = Math.max(1, Math.min(recSec.value, chatVoiceMaxSec))
  if (!sound) { showToast(t('rc.err_REC_SHORT')); return }
  if (props.blocked) return
  const peer = props.peer, branch = props.branchId, staff = extra()
  void deliver(local('voice', { media: URL.createObjectURL(sound), sec, retry: () => sendVoice(branch, peer, sound, staff) }))
}
onBeforeUnmount(() => { left = true; clearInterval(recTick); rec?.cancel(); rec = null })
// a video from the phone (docs/CHAT_VIDEO_DESIGN.md §6): looked at first,
// made and sent by this device, and put into the chat by the server once
// it is all there; its bubble shows how far it is until then
const videos = useChatVideos({
  base: () => chatBase(props.branchId, props.peer),
  title: () => props.title || '',
  ping: () => props.typing ? () => props.typing!('video') : undefined,
  brand: () => props.brand,
  reply: () => quoting.value && !quoting.value.id.startsWith('local-') ? quoting.value.id : '',
  answered: id => { if (quoting.value?.id === id) quoting.value = null },
  blocked: () => !!props.blocked,
  say: showToast,
  on: () => chat.video,
})
const videoIn = videos.input
// ---- the customer's one-tap sentences while an order is open (§6.5, Q26) ----
// sent once, or put away with ×: not again that day in this store's chat
const quickKey = () => 'ix-quick-off:' + (props.slug ?? '')
const today = () => new Date().toDateString()
function readQuickOff(): boolean { try { return localStorage.getItem(quickKey()) === today() } catch { return false } }
const quickOff = ref(readQuickOff())
watch(() => props.slug, () => { quickOff.value = readQuickOff() })
const quickCodes = computed(() => {
  const o = props.self === 'customer' && chatKind.value === 'chat' && acts.value && !props.blocked && !quickOff.value ? props.orders?.find(x => x.open) : undefined
  return !o ? [] : o.service_type === 'delivery' ? ['eta', 'door', 'thanks'] : ['eta', 'thanks']
})
function hideQuick() { quickOff.value = true; try { localStorage.setItem(quickKey(), today()) } catch { /* only for today */ } }
function sayQuick(code: string) {
  hideQuick()
  const peer = props.peer, branch = props.branchId, staff = extra()
  void deliver(local('text', { text: t('ch.q.' + code), retry: () => sendQuick(branch, peer, code, staff) }))
}
// the hidden picker the panel's "photos" opens; the camera only on a phone
const fileIn = ref<HTMLInputElement | null>(null)
const phone = typeof window !== 'undefined' && window.matchMedia('(pointer: coarse)').matches
// pictures full screen: every picture of the conversation, one swipe apart
const viewing = ref(-1)
// a picture recalled leaves the viewer at once, except for the platform, which still reads it (review 5b80f72 F10a-18)
const pics = computed<ViewPic[]>(() => list.value.filter(m => m.kind === 'image' && m.image && m.state !== 'failed' && (!m.recalled || props.self === 'platform'))
  .map(m => ({ key: m.id, src: m.image!, at: m.at, who: m.mine ? t('ix.me') : props.title })))
function view(m: ChatMsg) { if (m.state === 'failed') { void deliver(m); return } viewing.value = pics.value.findIndex(p => p.key === m.id) }
function locate(id: string) { viewing.value = -1; void highlight(id) }
const picking = ref(false)
function pickOrder(o: ChatOrder) {
  picking.value = false
  const peer = props.peer, branch = props.branchId, staff = extra()
  void deliver(local('order', { orderNo: o.order_no, orderId: o.id, retry: () => sendOrder(branch, peer, o.order_no, staff) }))
}
// the order a card names: by its number; a card kept before numbers came, by its id
const orderOf = (m: ChatMsg) => props.orders?.find(o => m.orderNo ? o.order_no === m.orderNo : o.id !== undefined && o.id === m.orderId)
// put fills the box (a quick reply), ready to be changed or sent
const input = ref<HTMLTextAreaElement | null>(null)
function put(text: string) { draft.value = text; void nextTick(() => input.value?.focus()) }
// add puts words after what is written in the box already
function add(text: string) { put(draft.value.trim() ? draft.value + ' ' + text : text) }
const hasDraft = () => !!draft.value.trim()

// ---- card messages (docs/CARD_MESSAGE_DESIGN.md) ----
// where this page looks its cards up, and which conversation they are of
const cardSide = computed<CardSide>(() => {
  const b = props.branchId
  if (props.self === 'customer') return { kind: 'customer' }
  if (props.self === 'platform' || b === 'platform') return { kind: 'platform' }
  if (typeof b === 'string') return { kind: 'store', bid: Number(b.slice(5)), support: true }
  return { kind: 'store', bid: Number(b), support: props.peer === 'p_1' || undefined }
})
const chatKind = computed<'chat' | 'support'>(() => props.peer === 'p_1' || typeof props.branchId === 'string' ? 'support' : 'chat')
const views = ref<Record<string, CardView>>({}), infos = ref<Record<string, CardMsg>>({})
// linksAfter: the links the platform's support sent in the twenty messages
// after a helper question, for 是这条吗？ (docs/HELPER_GROW_DESIGN.md ZS55)
function linksAfter(m: ChatMsg): string[] {
  const i = list.value.indexOf(m)
  if (i < 0) return []
  return list.value.slice(i + 1, i + 21).filter(x => x.mine && x.kind === 'text' && x.text)
    .flatMap(x => [...x.text.matchAll(/(https?:\/\/[^\s"'<>，。！？；、）)】」』]+)|(?:^|[^\w/.:])(\/[a-z][^\s"'<>，。！？；、）)】」』]*)/g)].map(r => r[1] ?? r[2])).slice(0, 5)
}
const asked = new Set<string>(), askedMsg = new Set<string>()
const realId = (m: ChatMsg) => m.state === 'sent' && !m.id.startsWith('local-')
function seed(vs: CardView[]) { const v = { ...views.value }; for (const c of vs) if (!v[cardKey(c)]) v[cardKey(c)] = c; views.value = v }
// lookUp asks once for the cards of the messages shown, and for the card
// messages the prices they were sent with and what was done with them
async function lookUp(again: CardRef[] = []) {
  const refs: CardRef[] = [...again], msgs: string[] = []
  for (const m of list.value) {
    for (const r of m.refs ?? []) if (!asked.has(cardKey(r)) && !refs.some(x => cardKey(x) === cardKey(r))) refs.push(r)
    if (m.kind === 'cards' && realId(m) && !askedMsg.has(m.id)) msgs.push(m.id)
  }
  if (!refs.length && !msgs.length) return
  const r = refs.slice(0, 120), ms = msgs.slice(0, 120)
  r.forEach(x => asked.add(cardKey(x))); ms.forEach(id => askedMsg.add(id))
  try {
    const out = await lookCards(cardSide.value, r, ms)
    const v = { ...views.value }
    for (const c of out.cards) v[cardKey(c)] = c
    views.value = v
    infos.value = { ...infos.value, ...out.msgs }
  } catch { r.forEach(x => asked.delete(cardKey(x))); ms.forEach(id => askedMsg.delete(id)) }
}
watch(() => list.value.map(m => m.refs?.length ? `${m.id}:${m.state}` : '').join(','), () => void lookUp())
// the store sees a while later that its card was opened or claimed
let eventsTimer = 0
function lookAgain() {
  if (props.self === 'customer' || document.visibilityState !== 'visible') return
  for (const m of list.value.slice(-30)) if (m.kind === 'cards' && m.mine) askedMsg.delete(m.id)
  void lookUp()
}
// a tap on a card: the customer is taken there, and the store sees it was opened
function openCard(m: ChatMsg, v: CardView) {
  if (m.kind === 'cards' && realId(m) && !m.mine) void cardOpened(chatKind.value, props.slug ?? '', m.id, v).catch(() => null)
  const to = cardLink(v)
  if (to) void router.push(to)
}
const claiming = ref('')
async function claim(m: ChatMsg, v: CardView) {
  if (!v.slug || claiming.value) return
  claiming.value = cardKey(v)
  try {
    await claimFromCard(v.slug, v.id, chatKind.value, m.kind === 'cards' && realId(m) ? m.id : '')
    asked.delete(cardKey(v))
    await lookUp([v])
  } catch (e) { error.value = (e as Error).message } finally { claiming.value = '' }
}
// sendRefs sends cards, then the sentence that goes with them (§5.3 ⑤): the
// sentence only once the cards went, so that it comes after them and never
// alone (review 5b80f72 F10a-3); cards refused leave it to send by hand
async function sendRefs(refs: CardRef[], note = '', vs: CardView[] = []) {
  if (props.blocked || !refs.length) return
  seed(vs)
  const peer = props.peer, branch = props.branchId, staff = extra()
  const names = refs.map(r => views.value[cardKey(r)]?.name ?? views.value[cardKey(r)]?.text ?? '')
  const cards = local('cards', { refs, retry: () => sendCards(branch, peer, refs, names, staff) })
  let words: ChatMsg | null = null
  if (note) {
    list.value.push({ id: 'local-' + Date.now() + Math.random(), mine: true, kind: 'text', text: note, at: Date.now() + 1, state: 'sending', staff: props.staff?.name,
      retry: () => sendText(branch, peer, note, staff) })
    words = list.value[list.value.length - 1]
  }
  await deliver(cards)
  if (!words) return
  if (cards.state === 'sent') await deliver(words)
  else { words.state = 'failed'; words.error = cards.error || t('ch.failed') }
}

// the "+" panel and the drawer
const plus = ref(false), drawer = ref<'' | 'item' | 'offer' | 'store' | 'pcoupon'>('')
function closePanel() { plus.value = false; picking.value = false; stk.value = false }
const deskBid = computed(() => cardSide.value.kind === 'store' ? cardSide.value.bid : 0)
const customerOf = computed(() => props.self === 'store' && props.peer.startsWith('c_') ? Number(props.peer.slice(2)) : 0)
const canItems = computed(() => (props.self === 'customer' && !!props.slug && chatKind.value === 'chat') || (props.self === 'store' && !!deskBid.value) || props.self === 'platform')
// the platform's support sends any store's things, and a platform coupon to a customer (§7.4)
const canOffers = computed(() => (props.self === 'store' && !!deskBid.value) || props.self === 'platform')
function openDrawer(tab: 'item' | 'offer' | 'store' | 'pcoupon') { closePanel(); drawer.value = tab }
function picked(refs: CardRef[], note: string, vs: CardView[]) { drawer.value = ''; sendRefs(refs, note, vs) }
// "my location" for a store (docs/CARD_MESSAGE_DESIGN.md §9.1): kept first, then sent as a card
const canLoc = computed(() => props.self === 'customer' && !!props.slug && chatKind.value === 'chat')
const placing = ref(false), placeBusy = ref(false), placeErr = ref('')
async function sendPlace(l: ChatLoc) {
  if (!props.slug || placeBusy.value) return
  placeBusy.value = true; placeErr.value = ''
  try {
    const r = await keepChatLocation(props.slug, l)
    placing.value = false
    sendRefs([r.card], '', [{ k: 'loc', id: r.id, state: 'ok', loc: l, name: l.name || l.addr, created_at: new Date().toISOString() }])
  } catch (e) { placeErr.value = locError(e) || (e as Error).message } finally { placeBusy.value = false }
}

// ---- stickers and GIFs (docs/STICKER_DESIGN.md) ----
// the 😊 panel takes the place of the "+" one: one is open at most
const stk = ref(false)
const stickerSide = computed<StickerSide>(() => {
  const c = cardSide.value
  return c.kind === 'store' ? { kind: 'store', bid: c.bid } : c.kind === 'platform' ? { kind: 'platform' } : { kind: 'customer' }
})
function toggleStickers() { plus.value = false; picking.value = false; stk.value = !stk.value }
function sendStk(v: StickerView, q = '') {
  if (props.blocked) return
  const peer = props.peer, branch = props.branchId, staff = extra()
  void deliver(local('sticker', { stickerId: v.id, retry: () => sendSticker(branch, peer, v.id, staff) }))
  noteSent(stickerSide.value, v)
  if (q) stickerPicked(stickerSide.value, q)
}
// a suggestion over the box: the sticker goes instead of the words (§6.5)
function suggested(v: StickerView, q: string) { draft.value = ''; sendStk(v, q) }
// an emoji goes into the words where the cursor is (§6.6)
function putEmoji(e: string) {
  const el = input.value, at = el?.selectionStart ?? draft.value.length, to = el?.selectionEnd ?? at
  draft.value = draft.value.slice(0, at) + e + draft.value.slice(to)
  void nextTick(() => { if (el && document.activeElement === el) el.setSelectionRange(at + e.length, at + e.length) })
}
// one in the conversation shown big, with "send this too" (§6.7)
const bigMsg = ref<StickerView | null>(null)
function sendSame(v: StickerView) { bigMsg.value = null; sendStk(v) }
// the membership's words: a store's owner can ask the platform from there
const locking = ref(false)
const owner = computed(() => props.self === 'store' && can('owner'))
function locked() { bigMsg.value = null; locking.value = true }

// a card waiting above the box: from a product's "contact the store", from
// the card the customer copied, or from a link pasted in. Sent only when tapped (Q26).
const pending = ref<CardRef[] | null>(null)
function pend(refs: CardRef[], vs: CardView[] = []) { seed(vs); pending.value = refs; hint.value = null; void lookUp(refs) }
function sendPending() {
  const refs = pending.value
  if (!refs) return
  pending.value = null
  const note = draft.value.trim()
  draft.value = ''
  sendRefs(refs, note)
}

// the card copied a moment ago, when it can go here (§6.6.4); never the system clipboard
const hint = ref<Clip | null>(null)
const where = computed(() => chatKind.value === 'support' ? 'support' : 'store:' + (props.slug ?? ''))
async function checkClip() {
  hint.value = null
  const c = props.self === 'customer' && !props.blocked ? currentClip() : null
  if (!c || c.dismissed?.includes(where.value)) return
  try {
    const r = await pasteTargets(c.card)
    if (r.targets.some(x => chatKind.value === 'support' ? x.kind === 'support' : x.kind === 'store' && x.slug === props.slug) && !pending.value) hint.value = c
  } catch { /* no hint */ }
}
function pasteClip(c: Clip) { pend([c.card], [clipView(c)]); closePanel() }
function noHint() { dismissHere(where.value); hint.value = null }

// a link of ours pasted into the box can go as a card (§6.3); the customer
// is told at once when the card is another store's (§6.6.5)
const linkCard = ref<{ u: Unfurled; text: string; away?: PasteTarget } | null>(null)
async function onPaste(e: ClipboardEvent) {
  const text = e.clipboardData?.getData('text') ?? ''
  const m = text.match(/https?:\/\/[^\s<>"'，。、）)]+/)
  if (!m) return
  try {
    const u = await unfurl(cardSide.value, m[0])
    seed([u.view])
    let away: PasteTarget | undefined
    if (props.self === 'customer') {
      const r = await pasteTargets(u.card)
      const here = r.targets.some(x => chatKind.value === 'support' ? x.kind === 'support' : x.kind === 'store' && x.slug === props.slug)
      if (!here) away = r.targets.find(x => x.kind === 'store') ?? { kind: 'support' }
    }
    linkCard.value = { u, text: m[0], away }
    // an order does not go to another store, not even as a line of text
    if (away && u.card.k === 'order') void nextTick(() => { draft.value = draft.value.replace(m[0], '').trim() })
  } catch { /* not one of ours */ }
}
function linkAsCard() {
  const l = linkCard.value
  if (!l) return
  linkCard.value = null
  draft.value = draft.value.replace(l.text, '').trim()
  sendRefs([l.u.card])
}
// "go to that store": the card goes along, waiting there as the copied one does
function linkAway() {
  const l = linkCard.value, to = l?.away
  if (!l || !to) return
  const v = l.u.view
  rememberCard({ card: l.u.card, name: v.name || v.text || (v.public_no ? '#' + v.public_no : ''), pic: v.pic || v.logo, store: v.store, slug: v.slug })
  linkCard.value = null
  draft.value = draft.value.replace(l.text, '').trim()
  void router.push(to.kind === 'support' ? '/me/support/chat?paste=1' : `/chat/${to.slug}?paste=1`)
}
const cardName = (r: CardRef) => { const v = views.value[cardKey(r)]; return v ? [v.store, v.k === 'promo' || v.k === 'coupon' ? v.text : v.name || (v.public_no ? '#' + v.public_no : '')].filter(Boolean).join(' · ') : '' }
defineExpose({ put, add, say, highlight, hasDraft, pend, closePanel })
// Enter sends on every chat page, Shift+Enter breaks the line (a customer can
// make Enter a new line in the message settings: im/prefs.ts)
function key(e: KeyboardEvent) {
  if (e.key === 'Escape' && quoting.value) { e.preventDefault(); quoting.value = null; return } // taken: not also the messages window's (imPop.ts)
  if (!sendKey(e)) return
  e.preventDefault(); send()
}

let stop = () => {}
const onVisible = () => { if (document.visibilityState === 'visible' && list.value.some(m => !m.mine)) seen() }
onMounted(() => {
  stop = listen((peer, m) => {
    if (peer !== props.peer || list.value.some(x => x.id === m.id)) return
    list.value.push(m)
    scroll.arrived(m.mine)
    if (!m.mine) { seen(); heard(props.typingKey); if (props.self === 'customer') ding() }
    emit('activity'); touched()
  }, (peer, to, self) => {
    if (peer !== props.peer || self) return
    readTo.value = Math.max(readTo.value, to)
    emit('there') // who reads is here
  }, (peer, m) => {
    // recalled or reacted to: the server's copy replaces ours
    const i = peer === props.peer ? list.value.findIndex(x => x.id === m.id) : -1
    if (i >= 0) list.value[i] = { ...m, state: 'sent' }
  })
  // what waited on this device went out, or was refused
  stopOut = onOutbox((w, sent, why) => {
    const m = w.conv === outKey() ? list.value.find(x => x.cid === w.cid) : undefined
    if (!m) return
    if (sent) { Object.assign(m, sent, { state: 'sent' }); emit('activity'); touched(); afterSend() }
    else { m.state = 'failed'; m.error = why; emit('activity') }
  })
  document.addEventListener('visibilitychange', onVisible)
  void load()
  void checkClip()
  eventsTimer = window.setInterval(lookAgain, 20000)
})
let stopOut = () => {}
// back on line after opening without signal: read what the server has
const onOnline = () => { if (error.value || chat.state !== 'on') void load() }
window.addEventListener('online', onOnline)
onBeforeUnmount(() => { stop(); stopOut(); window.removeEventListener('online', onOnline); document.removeEventListener('visibilitychange', onVisible); clearInterval(eventsTimer); clearTimeout(downTimer) })
watch(() => props.peer, () => { void endRec(false); pending.value = null; linkCard.value = null; quoting.value = null; menu.value = null; void load(); void checkClip() })
// a sign-in that failed is tried again by itself, soon first, then once a
// minute; back on, what may have been missed is read again (the state goes
// down, connecting, on: review 5b80f72 F10a-12)
// (a pane opened while the sign-in is already down has seen no change of
// state: it starts as "was down", so that 重试 and the tries by themselves
// read the messages once back on; a sign-in the server turned down is not
// asked again by itself, only by the button; review 21f1e0c F10a-5)
let downTimer = 0, downWait = 0, wasDown = false
function wentDown() {
  wasDown = true
  clearTimeout(downTimer)
  const wait = nextWait(downWait, chat.refused)
  if (!wait) return
  downWait = wait
  downTimer = window.setTimeout(() => { void connect(props.branchId).catch(() => null) }, wait)
}
watch(() => chat.state, now => {
  if (now === 'down') wentDown()
  else if (now === 'on' && wasDown) {
    wasDown = false; downWait = 0; clearTimeout(downTimer)
    void load()
  }
})
if (chat.state === 'down') wentDown()

// the last message of mine the other side has read
const lastRead = computed(() => {
  for (let i = list.value.length - 1; i >= 0; i--) {
    const m = list.value[i]
    if (m.mine && m.state === 'sent') return read(m) ? m.id : ''
  }
  return ''
})
// the days, the runs of one sender and the pictures sent together (§6.3)
const lay = computed(() => layout(list.value, m => m.at, m => (m.mine ? 'me' : 'them') + (m.bot ? ':bot' : ''),
  m => m.kind === 'image' && !!m.image && !m.recalled))
function tick(m: ChatMsg): Tick {
  if (!m.mine) return ''
  if (m.state === 'failed') return 'failed'
  if (m.state === 'sending') return 'sending'
  if (m.state === 'waiting') return 'wait'
  return read(m) ? 'read' : 'sent'
}
const read = (m: ChatMsg) => !!m.seq && m.seq <= readTo.value
// the number a bubble is read by: an album's, its last picture's
function seqOf(i: number): number | null {
  const a = lay.value.album[i]
  return (a?.length ? Math.max(...a.map(j => list.value[j].seq ?? 0)) : list.value[i].seq) || null
}
// the pictures of an album, as the block shows them
function album(i: number) {
  return lay.value.album[i].map(j => { const m = list.value[j]; return { key: m.id, src: m.image!, state: m.state } })
}
function albumOpen(i: number, n: number) { view(list.value[lay.value.album[i][n]]) }
function albumRetry(i: number, n: number) { void deliver(list.value[lay.value.album[i][n]]) }
// the last of an album says how far all of it got: the worst of them
function albumTick(i: number): Tick {
  const ms = lay.value.album[i].map(j => list.value[j])
  if (ms.some(m => m.state === 'failed')) return 'failed'
  if (ms.some(m => m.state === 'sending')) return 'sending'
  return tick(ms[ms.length - 1])
}
// ---- a message's menu, quoting, reactions and recalling (docs/IM_UX_DESIGN.md §6.6–§6.9) ----
// with this system as the chat engine; with the chat server, copying only
const acts = computed(() => chat.state === 'on')
// a recalled message shows as a line, except to the platform, which reads it (§6.9)
const gone = (m: ChatMsg) => !!m.recalled && props.self !== 'platform'
const menu = ref<{ m: ChatMsg; all: ChatMsg[]; at: DOMRect } | null>(null)
const quoting = ref<ChatMsg | null>(null)
const toast = ref('')
let toastTimer = 0
function showToast(text: string) { toast.value = text; clearTimeout(toastTimer); toastTimer = window.setTimeout(() => { toast.value = '' }, 2200) }
onBeforeUnmount(() => clearTimeout(toastTimer))
const canCopy = (m: ChatMsg) => m.kind === 'text' && !!m.text && !gone(m)
const canQuote = (m: ChatMsg) => acts.value && realId(m) && !m.recalled && !props.blocked
const recallable = (m: ChatMsg) => acts.value && realId(m) && m.mine && !m.bot && !m.auto && !m.api && !m.recalled && Date.now() - m.at < RECALL_MS
const hasMenu = (m: ChatMsg) => realId(m) && !gone(m) && (acts.value || canCopy(m))
// the pictures of the album a message heads, or the message alone
function albumOf(m: ChatMsg): ChatMsg[] {
  const i = list.value.indexOf(m)
  return i >= 0 && lay.value.album[i]?.length ? lay.value.album[i].map(j => list.value[j]) : [m]
}
function openMenu(m: ChatMsg, at: DOMRect) { if (hasMenu(m)) { closePanel(); menu.value = { m, all: albumOf(m), at }; void loadReceipt(m) } }
// the grey line on top of the menu: when it was read, and at a store or the
// platform by whom (docs/READ_RECEIPT_DESIGN.md §5.2); one's own messages,
// and at a store or the platform the other side's too
const menuNote = ref('')
async function loadReceipt(m: ChatMsg) {
  menuNote.value = ''
  if (!acts.value || !m.seq || m.state !== 'sent' || (!m.mine && props.self === 'customer')) return
  menuNote.value = t('rcp.loading')
  try {
    const r = await receipt(props.branchId, props.peer, m.id)
    if (menu.value?.m === m) menuNote.value = receiptLine(r)
  } catch { if (menu.value?.m === m) menuNote.value = '' }
}
function menuAt(e: Event, m: ChatMsg) {
  const el = (e.currentTarget as HTMLElement).closest('.cp-msg') as HTMLElement | null
  if (el) openMenu(m, el.getBoundingClientRect())
}
function startQuote(m: ChatMsg) {
  menu.value = null
  if (!canQuote(m)) return
  quoting.value = m
  void nextTick(() => input.value?.focus())
}
const press = usePress<ChatMsg>(openMenu, startQuote)
const quoteOf = (m: ChatMsg): MsgQuote => ({ id: m.id, mine: m.mine, kind: m.kind, text: m.text, recalled: !!m.recalled })
const quoteName = (q: MsgQuote) => q.mine ? t('ix.me') : props.title || t('ix.them')
function goQuote(q: MsgQuote) { void highlight(q.id).then(ok => { if (!ok) showToast(t('ix.find_gone')) }) }
const myEmoji = (m: ChatMsg) => m.reacts?.find(r => r.mine)?.e ?? ''
// a reaction shows at once and goes back if the server refuses it
async function doReact(m: ChatMsg, emoji: string) {
  menu.value = null
  if (!acts.value || !realId(m)) return
  const was = m.reacts
  let next: MsgReact[] = (was ?? []).map(r => r.mine ? { ...r, n: r.n - 1, mine: false } : r).filter(r => r.n > 0)
  if (emoji) {
    const x = next.find(r => r.e === emoji)
    next = x ? next.map(r => r === x ? { ...r, n: r.n + 1, mine: true } : r) : [...next, { e: emoji, n: 1, mine: true }]
  }
  m.reacts = next.length ? next : undefined
  try { await react(props.branchId, props.peer, m.id, emoji) } catch (e) { m.reacts = was; showToast((e as Error).message) }
}
// recalled words come back to the box with "重新编辑" (this page only)
const unsent = ref<Record<string, string>>({})
async function doRecall(ms: ChatMsg[]) {
  menu.value = null
  for (const m of ms.filter(recallable)) {
    try {
      await recall(props.branchId, props.peer, m.id)
      if (m.kind === 'text' && m.text) unsent.value = { ...unsent.value, [m.id]: m.text }
      m.recalled = true
      if (quoting.value?.id === m.id) quoting.value = null
    } catch (e) { showToast((e as Error).message); return }
  }
  emit('activity')
}
function reedit(m: ChatMsg) {
  const text = unsent.value[m.id]
  if (!text) return
  const rest = { ...unsent.value }
  delete rest[m.id]
  unsent.value = rest
  add(text)
}
async function doCopy(m: ChatMsg) {
  menu.value = null
  try { await navigator.clipboard.writeText(m.text) } catch {
    const ta = document.createElement('textarea')
    ta.value = m.text; ta.style.position = 'fixed'; ta.style.opacity = '0'
    document.body.appendChild(ta); ta.select()
    try { document.execCommand('copy') } catch { /* nothing more to try */ }
    ta.remove()
  }
  showToast(t('ix.a_copied'))
}
// the other side's words: "translate" one, as in WeChat nothing is translated
// by itself, or put its translation away (§6.13)
function menuItems(m: ChatMsg): MenuItem[] {
  if (m.kind === 'image' && m.image) return [{ key: 'save', label: t('ix.a_save') }]
  if (m.kind === 'text' && !m.mine && !m.bot && acts.value && chat.translate && realId(m) && !gone(m)) {
    return [m.tr && trShown(m.id) ? { key: 'tr_hide', label: t('ch.tr_hide') } : { key: 'tr', label: t('ch.tr') }]
  }
  return []
}
async function translate(m: ChatMsg) {
  hideTr(m.id, false)
  if (m.tr) return
  try {
    const st = await translateOne(props.branchId, props.peer, m.id)
    if (st !== 'shown') showToast(t(st === 'wait' ? 'ch.tr_wait' : 'ch.tr_none'))
  } catch (e) { showToast((e as Error).message) }
}
function menuPick(key: string) {
  const m = menu.value?.m
  menu.value = null
  if (m && key === 'tr_hide') { hideTr(m.id, true); return }
  if (m && key === 'tr') { void translate(m); return }
  if (key === 'save' && m?.image) {
    const a = document.createElement('a')
    a.href = m.image; a.download = ''; a.target = '_blank'; a.rel = 'noopener'
    a.click()
  }
}

// "正在输入…": said while the box is written in, never for a draft brought back (§6.14)
const ping = pinger(() => props.typing ? props.typing() : Promise.resolve())
function typed() { if (props.typing && !props.blocked) ping(draft.value) }
// the words kept on this device while not sent (§6.5)
let draftTimer = 0
watch(draft, v => { if (!props.draftKey) return; clearTimeout(draftTimer); draftTimer = window.setTimeout(() => setDraft(props.draftKey!, v), 300) })
onBeforeUnmount(() => { if (props.draftKey) { clearTimeout(draftTimer); setDraft(props.draftKey, draft.value) } })
onMounted(() => { if (props.draftKey && !draft.value) draft.value = draftOf(props.draftKey) })
</script>

<template>
  <div class="cpane" data-testid="chat-pane" :data-state="chat.state">
    <div v-if="chat.state === 'down'" class="cp-line" data-testid="chat-down">
      {{ t('ch.down') }}
      <button class="btn link small" @click="connect(branchId).catch(() => null)">{{ t('ch.retry') }}</button>
    </div>
    <div class="ix-wrap">
    <div ref="box" class="cp-list" role="log" :aria-label="title || t('ch.title')" data-testid="chat-list" data-voices>
      <div v-if="outKey() && !outbox.online" class="cp-offline" role="status" data-testid="chat-offline">{{ t('ix.offline') }}</div>
      <slot name="top" />
      <button v-if="!end && !loading && list.length" class="btn link small cp-more" data-testid="chat-earlier" @click="earlierKeep">{{ t('ch.earlier') }}</button>
      <div v-if="loading && !list.length" class="cp-note">{{ t('ch.connecting') }}</div>
      <div v-else-if="error" class="banner bad" data-testid="chat-error">{{ error }}</div>
      <div v-else-if="!list.length" class="cp-note" data-testid="chat-empty">{{ emptyText || t(self === 'store' ? 'ch.start_desk' : 'ch.start') }}</div>
      <template v-for="(m, i) in list" :key="m.id">
       <template v-if="!lay.inAlbum[i]">
        <div v-if="lay.day[i]" class="ix-day" :data-day="lay.day[i]" data-testid="chat-day">{{ lay.day[i] }}</div>
        <div v-if="m.id === newId" class="ix-new" data-new data-testid="chat-new-line">{{ newCount > 1 ? t('ix.new_line', { n: newCount }) : t('ix.new_line_1') }}</div>
        <div v-if="brandAt(i)" class="cp-brand" data-testid="chat-msg-brand"><i :style="{ background: brandAt(i)!.color || '#a02c20' }">{{ brandAt(i)!.name }}</i> {{ brandNote || t('ch.from_brand') }}</div>
        <div v-if="tookOver(i)" class="cp-sys" data-testid="chat-took-over">{{ tookOver(i) }}</div>
        <!-- the first words a model wrote for the platform here say what it is (docs/OPS_API_DESIGN.md YY50) -->
        <div v-if="m.aiFirst && !gone(m)" class="cp-sys" data-testid="chat-ai-first">{{ t('ch.ai_first') }}</div>
        <div v-if="m.bot && lay.head[i]" class="cp-who" :class="{ me: m.mine }" data-testid="chat-bot-name">{{ botOwner ? botOwner + ' · ' : '' }}{{ m.botName || t('ast.default_name') }}<i>{{ t('ast.ai') }}</i></div>
        <!-- a recalled message: a line, with the words back to the box for its sender (§6.9) -->
        <div v-if="gone(m)" class="cp-sys ix-recalled" data-testid="chat-recalled" :data-mid="m.id" :data-mine="m.mine" :data-seq="m.seq || null">
          {{ t(m.mine ? 'ix.recalled_me' : self === 'store' && peer.startsWith('c_') ? 'ix.recalled_cust' : 'ix.recalled_them') }}
          <button v-if="unsent[m.id]" type="button" class="ix-reedit" data-testid="chat-reedit" @click="reedit(m)">{{ t('ix.reedit') }}</button>
        </div>
        <div v-else class="cp-msg" :class="{ me: m.mine, failed: m.state === 'failed', bot: m.bot, lit: lit === m.id, cont: !lay.head[i], tail: lay.tail[i] }" data-testid="chat-msg"
          :data-mine="m.mine" :data-state="m.state" :data-bot="m.bot || null" :data-mid="m.id" :data-recalled="m.recalled || null" :data-seq="seqOf(i)"
          :data-react-new="m.mine && m.seq && reactsNew(m.reacts) ? m.seq : null"
          @contextmenu="hasMenu(m) && press.menu($event, m)" @touchstart.passive="hasMenu(m) && press.start($event, m)" @touchmove.passive="press.move($event)"
          @touchend="press.end($event)" @touchcancel="press.end()">
          <div v-if="m.kind === 'cards' && m.refs" class="cp-cardcol">
            <CardMessage :refs="m.refs" :views="views" :info="infos[m.id]" :viewer="self" :mine="m.mine" :busy="claiming"
              :party="self === 'platform' ? peer : undefined" :links="self === 'platform' && m.refs[0]?.k === 'helper' ? linksAfter(m) : undefined"
              @click="m.state === 'failed' && deliver(m)" @go="v => openCard(m, v)" @claim="v => claim(m, v)" @optout="emit('optout', m.id)" />
            <MsgMeta class="stk" :at="m.at" :tick="tick(m)" :label="self !== 'customer'" :data-testid="m.id === lastRead ? 'chat-read' : undefined" />
          </div>
          <div v-else-if="m.kind === 'sticker' && m.stickerId" class="cp-stk">
            <StickerMsg :id="m.stickerId" :side="stickerSide" :mine="m.mine" @open="v => (bigMsg = v)" />
            <em v-if="m.auto">{{ t('ch.auto') }}</em>
            <em v-else-if="m.staff && (m.mine ? self !== 'customer' : self === 'platform')">{{ m.staff }}</em>
            <MsgMeta class="stk" :at="m.at" :tick="tick(m)" :label="self !== 'customer'" :data-testid="m.id === lastRead ? 'chat-read' : undefined" />
          </div>
          <div v-else-if="lay.album[i].length" class="cp-bub">
            <ImageGrid :pics="album(i)" testid="chat-image" @open="n => albumOpen(i, n)" @retry="n => albumRetry(i, n)" @gone="() => null" />
            <MsgMeta over :at="list[lay.album[i][lay.album[i].length - 1]].at" :tick="albumTick(i)" :label="self !== 'customer'" />
          </div>
          <div v-else class="cp-bub" @click="(m.state === 'failed' || m.state === 'waiting') && deliver(m)">
            <QuoteBlock v-if="m.reply && m.kind === 'text'" :name="quoteName(m.reply)" :text="quoteText(m.reply.kind, m.reply.text, m.reply.recalled)" :mine="m.mine" @go="m.reply && goQuote(m.reply)" />
            <LinkText v-if="m.kind === 'text'" :text="m.text" :orders="self === 'platform'" />
            <button v-else-if="m.kind === 'image'" type="button" class="cp-img" data-testid="chat-image" :aria-label="t('ch.kind_image')" @click.stop="view(m)"><img v-small.asis :src="m.image" :alt="t('ch.kind_image')" @load="scroll.grew()" @error="m.kind = 'other'; m.text = t('ch.img_gone')" /></button>
            <button v-else-if="m.kind === 'order'" type="button" class="cp-order" data-testid="chat-order-card" :disabled="!orderOf(m)" @click.stop="orderOf(m) && emit('order', orderOf(m)!)">
              <template v-if="orderOf(m)">
                <b>{{ t('ch.order_card', { no: orderOf(m)!.public_no }) }}<i v-if="orderOf(m)!.brand_name && (brands?.length ?? 0) > 1" class="cp-obrand" data-testid="chat-order-brand" :style="{ background: orderOf(m)!.brand_color || '#a02c20' }">{{ orderOf(m)!.brand_name }}</i></b><i class="tag warn">{{ t('s.' + orderOf(m)!.status) }}</i>
                <small>{{ clock(orderOf(m)!.created_at) }} · {{ money(orderOf(m)!.total, orderOf(m)!.currency) }}</small>
                <small class="go">{{ t('ch.view_order') }}</small>
              </template>
              <b v-else>{{ t('ch.order_gone') }}</b>
            </button>
            <span v-else-if="(m.kind === 'voice' || m.kind === 'video') && (m.gone || !m.media)" class="cp-gone" data-testid="chat-media-gone">{{ t('ch.kind_' + m.kind) }} {{ t('rc.gone') }}</span>
            <VoiceBubble v-else-if="m.kind === 'voice'" :src="m.media!" :sec="m.sec ?? 0" :mine="m.mine" :heard="m.heard" @gone="m.gone = true" @heard="doHeard(m)" />
            <ChatVideoMsg v-else-if="m.kind === 'video'" :src="m.media!" :poster="m.poster" :sec="m.sec" :size="m.size" :w="m.w" :h="m.h" :heard="m.heard" @play="doHeard(m)" @gone="m.gone = true" />
            <span v-else class="muted">{{ m.text || t('ch.other') }}</span>
            <!-- the other side's words in the reader's language (§6.13), after the chain above -->
            <small v-if="m.kind === 'text' && m.tr && !m.mine && trShown(m.id)" class="cp-tr" data-testid="chat-tr"><i>{{ t('rc.tr') }}</i>{{ m.tr }}</small>
            <em v-if="m.ai" class="cp-ai" data-testid="chat-ai">{{ t('ch.ai') }}</em>
            <em v-else-if="m.auto">{{ t('ch.auto') }}</em>
            <em v-else-if="m.staff && (m.mine ? self !== 'customer' : self === 'platform')">{{ m.staff }}</em>
            <MsgMeta :over="m.kind === 'image' || m.kind === 'video'" :at="m.at" :tick="tick(m)" :label="self !== 'customer'" :data-testid="m.id === lastRead ? 'chat-read' : undefined" />
          </div>
          <!-- on a computer: reply and the menu beside the bubble, on hover -->
          <span v-if="hasMenu(m)" class="ix-hov">
            <button v-if="canQuote(m)" type="button" :title="t('ix.a_reply')" :aria-label="t('ix.a_reply')" data-testid="msg-hover-reply" @click.stop="startQuote(m)">
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 14 4 9l5-5" /><path d="M4 9h10.500a5.500 5.500 0 0 1 0 11H11" /></svg></button>
            <button type="button" :title="t('ix.a_actions')" :aria-label="t('ix.a_actions')" :aria-haspopup="true" data-testid="msg-more" @click.stop="menuAt($event, m)">
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2.200" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6" /></svg></button>
          </span>
        </div>
        <MsgReacts v-if="m.reacts?.length && !gone(m)" :reacts="m.reacts" :mine="m.mine" @toggle="e => doReact(m, e)" />
        <div v-if="seenLine && !m.mine && !gone(m) && seqOf(i) === seenLine.id" class="cp-seen" data-testid="chat-seen" :data-by="seenLine.by || null">
          <svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2 12s3.600-7 10-7 10 7 10 7-3.600 7-10 7S2 12 2 12z" /><circle cx="12" cy="12" r="3" /></svg>
          {{ seenText(seenLine) }}</div>
        <div v-if="m.recalled && self === 'platform'" class="cp-learnt ix-rtag" :class="{ me: m.mine }" data-testid="chat-recalled-tag">{{ t('ix.recalled_tag') }}</div>
        <div v-if="m.bot && self === 'store' && learnt(m)" class="cp-learnt" :class="{ me: m.mine }" data-testid="chat-bot-learnt">{{ learnt(m) }}</div>
        <CardMessage v-if="m.bot && m.refs?.length" class="cp-botcards" :refs="m.refs" :views="views" :viewer="self" :mine="m.mine" :busy="claiming"
          @go="v => openCard(m, v)" @claim="v => claim(m, v)" />
        <AssistCards v-else-if="m.bot && m.cards?.length" :cards="m.cards" :go="self === 'customer'" :class="{ me: m.mine }" />
        <div v-if="m.bot && m.forgot" class="cp-sys" data-testid="chat-forgot">{{ t('ast.forgot_line', { time: clock(m.at) }) }}</div>
        <div v-if="m.id === lastBot && m.choices?.length && !blocked" class="cp-choices" data-testid="chat-choices">
          <button v-for="c in m.choices" :key="c.t" type="button" :class="{ main: c.a === 'confirm' }" data-testid="chat-choice" :data-act="c.a || null" @click="choose(c)">{{ c.t }}</button>
        </div>
        <div v-if="m.id === lastBot && m.picker && orders?.length && !blocked" class="cp-picks" data-testid="chat-bot-orders">
          <small>{{ t('ast.pick_order') }}</small>
          <button v-for="o in orders.slice(0, 3)" :key="o.order_no" type="button" data-testid="chat-bot-order" @click="pickOrder(o)">
            <b>#{{ o.public_no }}</b><span class="small muted">{{ clock(o.created_at) }}</span><span class="tag warn">{{ t('s.' + o.status) }}</span>
          </button>
        </div>
        <div v-if="m.state === 'failed' && !lay.album[i].length" class="cp-state bad" data-testid="chat-failed" @click="deliver(m)">{{ m.error || t('ch.failed') }} · {{ t('ch.failed') }}<template v-if="m.cid">
          · <button type="button" class="cp-drop" data-testid="chat-failed-drop" @click.stop="dropOut(m)">{{ t('ix.drop') }}</button></template></div>
       </template>
      </template>
      <!-- my videos on their way: in the chat once they are all sent (docs/CHAT_VIDEO_DESIGN.md §6.3) -->
      <div v-for="it in videos.going.value" :key="it.cid" class="cp-msg me cp-cv" data-testid="chat-video-going"><ChatVideoBubble :it="it" /></div>
    </div>
    <div v-if="scroll.floatDay.value" class="ix-day ix-float" aria-hidden="true">{{ scroll.floatDay.value }}</div>
    <JumpDown :show="!scroll.atBottom.value && !loading" :count="scroll.unseen.value" :reacts="newReacts" @down="scroll.toBottom(true)" @react="rx.go()" />
    </div>
    <slot name="above" />
    <div v-if="blocked" class="cp-blocked" data-testid="chat-blocked">{{ blocked }}</div>
    <!-- a card waiting to be sent (§6.4, §6.6.3) -->
    <div v-if="pending && !blocked" class="cp-pend" data-testid="card-pending">
      <CardMessage :refs="pending" :views="views" viewer="store" :mine="false" small />
      <div class="cp-pend-act"><button type="button" class="btn small primary" data-testid="card-pending-send" @click="sendPending">{{ t('ch.send') }}</button>
        <button type="button" class="btn small" :aria-label="t('close')" data-testid="card-pending-x" @click="pending = null">×</button></div>
    </div>
    <!-- "paste the card you copied?" (§6.6.4) -->
    <div v-else-if="hint && !blocked" class="cp-hint" data-testid="card-hint">
      <span>{{ t('cm.paste_hint') }}<b>{{ hint.store ? hint.store + ' · ' : '' }}{{ hint.name }}</b></span>
      <button type="button" class="btn small primary" data-testid="card-hint-paste" @click="pasteClip(hint)">{{ t('cm.paste') }}</button>
      <button type="button" class="btn link small" :aria-label="t('close')" data-testid="card-hint-x" @click="noHint">×</button>
    </div>
    <!-- a link of ours pasted in (§6.3) -->
    <div v-if="linkCard && !blocked && linkCard.away" class="cp-hint" data-testid="card-link-away">
      <span>{{ linkCard.away.kind === 'store' ? t('cm.only_store', { store: linkCard.away.name || linkCard.u.view.store || '' }) : t('cm.only_support') }}</span>
      <button type="button" class="btn small primary" data-testid="card-link-go" @click="linkAway">{{ linkCard.away.kind === 'store' ? t('cm.go_store', { store: linkCard.away.name || linkCard.u.view.store || '' }) : t('cm.go_support') }}</button>
      <button v-if="linkCard.u.card.k !== 'order'" type="button" class="btn link small" data-testid="card-link-text" @click="linkCard = null">{{ t('cm.as_text') }}</button>
      <button v-else type="button" class="btn link small" :aria-label="t('close')" @click="linkCard = null">×</button>
    </div>
    <div v-else-if="linkCard && !blocked" class="cp-hint" data-testid="card-link">
      <span>{{ t('cm.link_is', { what: cardName(linkCard.u.card) }) }}</span>
      <button type="button" class="btn small primary" data-testid="card-link-send" @click="linkAsCard">{{ t('cm.as_card') }}</button>
      <button type="button" class="btn link small" data-testid="card-link-text" @click="linkCard = null">{{ t('cm.as_text') }}</button>
    </div>
    <div v-if="plus && !blocked" class="cp-plus" data-testid="chat-plus-panel">
      <button type="button" data-testid="chat-plus-photo" @click="plus = false; fileIn?.click()"><i>
        <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="5" width="18" height="14" rx="2.500" /><circle cx="8.500" cy="10" r="1.600" /><path d="m4 17 5-4.500 4 3.500 3-2.500 4 3.500" /></svg></i>{{ t('ix.photos') }}</button>
      <button v-if="chat.video" type="button" data-testid="chat-plus-video" @click="plus = false; videos.ask()"><i>
        <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="6" width="12.500" height="12" rx="2.500" /><path d="m15.500 10.500 5-3v9l-5-3z" /></svg></i>{{ t('rc.video') }}</button>
      <button type="button" data-testid="chat-plus-order" @click="plus = false; picking = !picking"><i>
        <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M6 3.500h12v17l-3-2-3 2-3-2-3 2z" /><path d="M9 8.500h6M9 12.500h6" /></svg></i>{{ t('cm.p_order') }}</button>
      <button v-if="canItems" type="button" data-testid="chat-plus-item" @click="openDrawer('item')"><i>
        <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M4 8h16l-1.500 11h-13z" /><path d="M8.500 8a3.500 3.500 0 0 1 7 0" /></svg></i>{{ t('cm.p_item') }}</button>
      <template v-if="canOffers">
        <button type="button" data-testid="chat-plus-offer" @click="openDrawer('offer')"><i>
          <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M3.500 9.500V6h17v3.500a2.500 2.500 0 0 0 0 5V18h-17v-3.500a2.500 2.500 0 0 0 0-5z" /><path d="M10 9l4 6M10 9.500h.01M14 14.500h.01" /></svg></i>{{ t('cm.p_offer') }}</button>
        <button type="button" data-testid="chat-plus-store" @click="openDrawer('store')"><i>
          <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M4 10v10h16V10M3 10l2-6h14l2 6zM9.500 20v-5h5v5" /></svg></i>{{ t('cm.p_store') }}</button>
      </template>
      <button v-if="self === 'platform' && peer.startsWith('c_')" type="button" data-testid="chat-plus-pcoupon" @click="openDrawer('pcoupon')"><i>
        <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M3.500 9.500V6h17v3.500a2.500 2.500 0 0 0 0 5V18h-17v-3.500a2.500 2.500 0 0 0 0-5z" /><path d="M12 8.500v7M9.500 11h5" /></svg></i>{{ t('cm.p_pcoupon') }}</button>
      <button v-if="canLoc" type="button" data-testid="chat-plus-loc" @click="plus = false; placeErr = ''; placing = true"><i>
        <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 21c-4-5-7-8.200-7-11.500a7 7 0 0 1 14 0C19 12.800 16 16 12 21z" /><circle cx="12" cy="9.500" r="2.500" /></svg></i>{{ t('lc.tool') }}</button>
      <button v-if="self === 'customer'" type="button" :disabled="!hint" data-testid="chat-plus-paste" @click="hint && pasteClip(hint)"><i>
        <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="6" y="4.500" width="12" height="16" rx="2" /><path d="M9.500 4.500V3h5v1.500M9 10h6M9 14h4" /></svg></i>{{ t('cm.p_paste') }}</button>
    </div>
    <div v-if="picking && !blocked" class="cp-orders" data-testid="chat-order-picker">
      <div class="row between"><b>{{ t('ch.pick_order') }}</b><button type="button" class="btn link small" @click="picking = false">{{ t('close') }}</button></div>
      <div v-if="!orders?.length" class="small muted">{{ t('ch.no_orders_here') }}</div>
      <button v-for="o in orders ?? []" :key="o.order_no" type="button" data-testid="chat-order-pick" @click="pickOrder(o)">
        <b>#{{ o.public_no }}</b><span v-if="o.store_name" class="small">{{ o.brand_name || o.store_name }}</span><span class="tag warn">{{ t('s.' + o.status) }}</span><span class="small muted">{{ clock(o.created_at) }} · {{ money(o.total, o.currency) }}</span>
      </button>
    </div>
    <!-- replying to a message: it shows over the box (§6.5) -->
    <!-- recording a voice message: cancel, how long, send (§6.11) -->
    <div v-if="recording && !blocked" class="cp-box cp-rec" data-testid="chat-recording">
      <button type="button" class="btn" data-testid="chat-rec-cancel" @click="endRec(false)">{{ t('rc.cancel') }}</button>
      <span class="cp-rec-time"><i></i>{{ t('rc.rec', { t: mmss(recSec) }) }}<small>{{ t('rc.rec_hint') }}</small></span>
      <button type="button" class="btn primary" data-testid="chat-rec-send" @click="endRec(true)">{{ t('ch.send') }}</button>
    </div>
    <QuoteBlock v-if="quoting && !blocked && !recording" bar :name="quoteName(quoteOf(quoting))" :text="quoteText(quoting.kind, quoting.text)" @close="quoting = null" />
    <div v-if="quickCodes.length && !recording && !stk && !draft.trim()" class="cp-quick" data-testid="chat-quick">
      <button v-for="q in quickCodes" :key="q" type="button" :data-code="q" data-testid="chat-quick-say" @click="sayQuick(q)">{{ t('ch.q.' + q) }}</button>
      <button type="button" class="x" :title="t('ch.q_hide')" :aria-label="t('ch.q_hide')" data-testid="chat-quick-x" @click="hideQuick">×</button>
    </div>
    <StickerSuggest v-if="!blocked && !stk && !recording" :side="stickerSide" :text="draft" @pick="suggested" />
    <div v-if="stk && !blocked" class="cp-stkwrap"><StickerPanel :side="stickerSide" @send="sendStk" @emoji="putEmoji" @locked="locked" @close="stk = false" /></div>
    <!-- the box (docs/IM_UX_DESIGN.md §6.5): 😊, the words, 📎 for the panel, 📷 on a phone, and the round send -->
    <form v-if="!blocked && !recording" class="cp-box ix-box" @submit.prevent="send">
      <input ref="fileIn" type="file" accept="image/*" multiple hidden data-testid="chat-file" @change="pickImage" />
      <input v-if="chat.video" ref="videoIn" type="file" accept="video/*,.mov,.mkv,.m4v" hidden data-testid="chat-video-file" @change="videos.picked" />
      <div class="ix-pill">
        <button type="button" class="cp-tool" :class="{ on: stk }" :title="t('stk.open')" :aria-label="t('stk.open')" :aria-expanded="stk" data-testid="chat-stickers" @click="toggleStickers">
          <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="8.500" /><path d="M8.500 14.500a4.200 4.200 0 0 0 7 0" /><path d="M9 9.800h.01M15 9.800h.01" stroke-width="2.400" /></svg>
        </button>
        <textarea ref="input" v-model="draft" rows="1" maxlength="1000" :placeholder="placeholder || t(desk ? 'ch.input_desk' : 'ch.input')" data-testid="chat-input" @keydown="key" @input="typed" @paste="onPaste" @focus="plus = false; stk = false"></textarea>
        <button type="button" class="cp-tool" :class="{ on: plus }" :title="t('cm.plus')" :aria-label="t('cm.plus')" :aria-expanded="plus" data-testid="chat-plus" @click="plus = !plus; picking = false; stk = false">
          <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="m20 11.500-7.800 7.800a5 5 0 0 1-7.100-7.100l8.300-8.300a3.400 3.400 0 0 1 4.800 4.800l-8.200 8.200a1.700 1.700 0 0 1-2.400-2.400l7.500-7.500" /></svg>
        </button>
        <label v-if="phone" class="cp-tool" :title="t('ix.camera')" :aria-label="t('ix.camera')">
          <input type="file" accept="image/*" capture="environment" hidden data-testid="chat-camera" @change="pickImage" />
          <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M4 8h3l1.500-2.500h7L17 8h3v11H4z" /><circle cx="12" cy="13" r="3.500" /></svg>
        </label>
        <!-- a place for more tools beside the send button (stickers, docs/STICKER_DESIGN.md) -->
        <slot name="tools-end" />
      </div>
      <button v-if="!draft.trim() && canVoice" type="button" class="ix-send" :title="t('rc.voice')" :aria-label="t('rc.voice')" data-testid="chat-mic" @click="startRec">
        <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><rect x="9" y="3" width="6" height="11" rx="3" /><path d="M5.500 11a6.500 6.500 0 0 0 13 0M12 17.500V21" /></svg>
      </button>
      <button v-else class="ix-send" :disabled="!draft.trim()" :aria-label="t('ch.send')" :title="t('ch.send')" data-testid="chat-send">
        <svg class="rtl-flip" viewBox="0 0 24 24" width="22" height="22" fill="currentColor"><path d="M3.400 20.400 21 12 3.400 3.600 3.400 10l12.600 2-12.600 2z" /></svg></button>
    </form>
    <CardPicker v-if="drawer" :mode="self === 'customer' ? 'customer' : self === 'platform' ? 'platform' : 'desk'" :slug="slug" :bid="deskBid" :customer="customerOf" :brand="cardBrand" :tab="drawer"
      :party="self === 'platform' ? peer : undefined" @close="drawer = ''" @send="picked" />
    <StickerBig v-if="bigMsg" :view="bigMsg" :side="stickerSide" :send="!blocked" :send-label="t('stk.send_same')" @send="sendSame" @locked="locked" @close="bigMsg = null" />
    <StickerLock v-if="locking" :bid="deskBid" :owner="owner" :customer="self === 'customer'" @close="locking = false" />
    <LocationPick v-if="placing" privacy="lc.privacy_store" :busy="placeBusy" :error="placeErr" @send="sendPlace" @close="placing = false" />
    <PhotoSend v-if="photos" :files="photos" :to="title" @close="photos = null" @send="sendPhotos" />
    <ChatVideoPick v-if="videos.looking.value" :it="videos.looking.value" @sent="videos.sent" @close="videos.looking.value = null" />
    <MediaViewer v-if="viewing >= 0 && pics.length" :pics="pics" :start="viewing" :title="title" @close="viewing = -1" @locate="locate" />
    <MsgMenu v-if="menu" :anchor="menu.at" :note="menuNote" :react="acts && !menu.m.recalled" :mine-emoji="myEmoji(menu.m)" :reply="canQuote(menu.m)" :copy="canCopy(menu.m)"
      :recall="menu.all.some(recallable)" :items="menuItems(menu.m)"
      @react="e => menu && doReact(menu.m, e)" @reply="menu && startQuote(menu.m)" @copy="menu && doCopy(menu.m)" @recall="menu && doRecall(menu.all)"
      @pick="menuPick" @close="menu = null" />
    <div v-if="toast" class="ix-toast" role="status" data-testid="chat-toast">{{ toast }}</div>
  </div>
</template>
