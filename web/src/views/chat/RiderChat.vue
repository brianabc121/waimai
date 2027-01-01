<script setup lang="ts">
// The conversation between a customer and the rider of one order: the
// customer's page (/chat/rider/<order token>) and the rider's
// (/work/chat/<order number>) are this same component.
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { clock, hideTr, reactsOf, trShown } from '../../chat'
import { loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import { useLive } from '../../live'
import {
  canRecord, clientId, mmss, reactRider, recallRider, recordVoice, riderChat, riderChatBase, riderChatBlock, riderChatError, riderChatLive, riderChatRead, riderHeard, riderLine, riderReactsSeen, riderReceipt, translateRider,
  riderVoiceMaxSec, sendRiderImage, sendRiderLocation, sendRiderQuick, sendRiderSticker, sendRiderText, sendRiderVoice,
  type Recording, type RiderChat, type RiderMsg, type RiderQuote,
} from '../../riderChat'
import { callResult, calls, startCall } from '../../riderCall'
import { askPage, popped } from '../../imPop'
import { dropHere, keepHere } from '../../here'
import { locTitle, locWords, myPosition, type ChatLoc } from '../../locations'
import { noteSent, seedStickers, stickerPicked, type StickerSide, type StickerView } from '../../stickers'
import ChatReport from './ChatReport.vue'
import LocationCard from './LocationCard.vue'
import LocationPick from './LocationPick.vue'
import LocationView from './LocationView.vue'
import StickerBig from './StickerBig.vue'
import StickerMsg from './StickerMsg.vue'
import StickerPanel from './StickerPanel.vue'
import StickerSuggest from './StickerSuggest.vue'
import './chatpage.css'
import './chatpane.css'
import '../im/im.css'
import { layout, unreadFrom, PHOTO_MAX } from '../../im/msgs'
import { useChatScroll } from '../../im/scroll'
import { CACHE_MSGS, cached, draftOf, keep, setDraft, touched } from '../../im/local'
import { heard, pinger, typingAt, typingOf, typingText } from '../../im/typing'
import { useChatVideos } from '../../video/useChatVideos'
import ChatVideoBubble from '../../video/ChatVideoBubble.vue'
import ChatVideoMsg from '../../video/ChatVideoMsg.vue'
import ChatVideoPick from '../../video/ChatVideoPick.vue'
import MsgMeta, { type Tick } from '../im/MsgMeta.vue'
import JumpDown from '../im/JumpDown.vue'
import ImageGrid from '../im/ImageGrid.vue'
import MediaViewer, { type ViewPic } from '../im/MediaViewer.vue'
import PhotoSend from '../im/PhotoSend.vue'
import RiderCard from '../profile/RiderCard.vue'
import '../profile/pfStrings'
import ConvFindBar from '../im/ConvFindBar.vue'
import { aboutPath, showAbout } from '../../im/pane'
import { RECALL_MS } from '../../im/press'
import { sideReacts, useMsgActions, useUnsent } from '../../im/actions'
import MsgMenu, { type MenuItem } from '../im/MsgMenu.vue'
import { useSeen } from '../../im/seen'
import { later, useReactsNew } from '../../im/reactsNew'
import { receiptLine } from '../../im/receipt'
import QuoteBlock from '../im/MsgQuote.vue'
import MsgReacts from '../im/MsgReacts.vue'
import PresenceText from '../im/PresenceText.vue'
import { sendKey } from '../../im/prefs'

const props = defineProps<{ order: string; side: 'customer' | 'rider' }>()
// the conversation as this side names it: the customer by the order's number,
// the rider by its id (docs/ORDER_NO_DESIGN.md §5.2)
const convOf = (v: { order_no: string; order_id?: number }) => props.side === 'customer' ? v.order_no : String(v.order_id ?? 0)
const route = useRoute(), router = useRouter()
const base = computed(() => riderChatBase(props.side, props.order))

const info = ref<RiderChat | null>(null)
const list = ref<RiderMsg[]>([])
const error = ref(''), ready = ref(false)
const box = ref<HTMLElement | null>(null)

// What this page is still sending, or could not send: shown after the
// messages the server has, until the server has them too.
interface Pending { client_id: string; kind: 'text' | 'quick' | 'image' | 'voice' | 'video' | 'location' | 'sticker'; body: string; sec?: number; image?: string; state: 'sending' | 'failed'; error: string; again: () => Promise<RiderMsg>; reply?: RiderQuote }
const pending = reactive<Pending[]>([])

// how the list scrolls, and where it opens (docs/IM_UX_DESIGN.md §6.4)
const scroll = useChatScroll(box)
function toBottom() { scroll.toBottom() }
const newId = ref(0), newCount = ref(0)
let opened = false
function add(more: RiderMsg[]) {
  let theirs = 0, grew = false
  for (const m of more) {
    if (list.value.some(x => x.id === m.id)) continue
    list.value.push(m); grew = true
    if (!mine(m) && m.kind !== 'event') theirs++
    const i = m.client_id ? pending.findIndex(p => p.client_id === m.client_id) : -1
    if (i >= 0) pending.splice(i, 1)
  }
  if (!grew) return
  if (theirs && info.value) heard(`rider:${convOf(info.value)}`)
  list.value.sort((a, b) => a.id - b.id)
  if (opened) scroll.arrived(!theirs, theirs)
}
// "正在输入…" both ways (docs/IM_UX_DESIGN.md §6.14)
const theyType = typingOf(() => info.value ? `rider:${convOf(info.value)}` : null)
const ping = pinger(() => typingAt(base.value)())
function typed() { if (info.value?.can_send) ping(draft.value) }
const lastId = () => list.value.length ? list.value[list.value.length - 1].id : 0

// when the page last read: what changed since (recalled, reacted to) comes with the news (§6.8, §6.9)
let since = 0
async function load() {
  const v = await riderChat(base.value, lastId(), since)
  info.value = v
  // the stickers come with the messages that name them
  seedStickers(stickerSide.value, Object.values(v.stickers ?? {}))
  add(v.messages)
  for (const c of v.changed ?? []) {
    const i = list.value.findIndex(x => x.id === c.id)
    if (i >= 0) list.value[i] = c.recalled ? c : { ...c, tr: c.tr ?? list.value[i].tr }
  }
  if (v.now) since = v.now
  if (!opened) {
    // the first read: open at the first new message, under "N new messages"
    opened = true
    const at = unreadFrom(list.value, v.unread, m => !mine(m) && m.kind !== 'event')
    newId.value = at >= 0 ? list.value[at].id : 0; newCount.value = v.unread
    scroll.openAt(newId.value ? '[data-new]' : undefined)
    if (props.side === 'customer' && !draft.value) draft.value = draftOf(`rider:${convOf(v)}`)
    if (typeof route.query.find === 'string' && route.query.find) { const f = route.query.find; void nextTick(() => locate(f)) }
  }
  // translations are made after the message arrived
  for (const [id, tr] of Object.entries(v.translations ?? {})) { const m = list.value.find(x => x.id === +id); if (m) m.tr = tr }
  ready.value = true
  if (props.side === 'customer') void keep(cacheKey(), JSON.parse(JSON.stringify({ ...v, messages: list.value.slice(-CACHE_MSGS) })))
  seenCtl.check()
}
// what was read: the last message on screen, while the page is in front (docs/READ_RECEIPT_DESIGN.md §4)
const seenCtl = useSeen(box, to => info.value ? riderChatRead(base.value, to).then(touched) : undefined)
// the number a bubble is read by: an album's, its last picture's
const seqOf = (i: number) => lay.value.album[i]?.length ? Math.max(...lay.value.album[i].map(j => list.value[j].id)) : list.value[i].id
// the conversation as this device kept it shows at once, and the server's
// news are added to it (docs/IM_UX_DESIGN.md §8)
const cacheKey = () => 'rchat:' + props.order
async function fromCache() {
  const kept = await cached<RiderChat>(cacheKey())
  if (!kept || info.value) return
  info.value = kept; list.value = kept.messages; since = kept.now ?? 0
  scroll.openAt()
}
// Hints come over the stream of whoever is signed in; useLive also asks again
// every now and then, so a lost hint only delays a message.
const signedIn = ref(props.side === 'rider')
let live: ReturnType<typeof useLive> | null = null
if (props.side === 'rider') live = useLive(() => riderChatLive('rider'), load)
else live = useLive(() => signedIn.value ? riderChatLive('customer') : null, async () => { if (signedIn.value) await load() },
  { quiet: true, told: true, whole: 2 * 60_000, about: c => c === 'notices' || !info.value || c === `rider:${info.value.order_no}` })
const failed = computed(() => !ready.value && live?.error.value ? live.error.value : '')

// the rider's chat page is a page of the workbench of its own: while it is
// open the rider is online for the customer (docs/IM_UX_DESIGN.md §6.18)
const WORK_HERE = '/work/presence'
onMounted(async () => {
  if (props.side === 'rider') keepHere(WORK_HERE)
  if (props.side === 'customer') {
    if (!(await loadCustomer())) { await router.replace(loginRoute(route.fullPath)); return }
    signedIn.value = true
    try { localStorage.setItem('rc.customer', '1') } catch { /* private mode */ } // the call layer looks for calls on every page from now on
    live?.reconnect()
    await fromCache()
    await load().catch(e => { error.value = (e as { code?: string }).code === 'NOT_FOUND' ? t('not_found') : (e as Error).message })
  }
  document.title = t(props.side === 'customer' ? 'rc.title' : 'rc.contact_customer')
  // the time left is counted down by asking again: closing is the server's call
  timer = window.setInterval(() => { if (document.visibilityState === 'visible' && info.value?.open && !info.value.delivering) void load().catch(() => null) }, 60000)
})
let timer = 0
onBeforeUnmount(() => {
  if (props.side === 'rider') dropHere(WORK_HERE)
  left = true; clearInterval(timer); clearInterval(recTick); rec?.cancel(); rec = null; player.pause()
  if (info.value && props.side === 'customer') { clearTimeout(draftTimer); setDraft(`rider:${convOf(info.value)}`, draft.value) }
})

// ---- sending ----
const draft = ref('')
async function deliver(p: Pending) {
  p.state = 'sending'; p.error = ''
  ping.reset()
  try { add([await p.again()]); touched() } catch (e) {
    p.state = 'failed'; p.error = riderChatError(e)
    void load().catch(() => null) // why it failed may show: closed, or another rider
  }
}
function queue(kind: Pending['kind'], body: string, again: (id: string) => Promise<RiderMsg>, image?: string, sec?: number, wait = false, reply?: RiderQuote) {
  const client_id = clientId()
  pending.push({ client_id, kind, body, image, sec, state: 'sending', error: '', again: () => again(client_id), reply })
  toBottom()
  const p = pending[pending.length - 1]
  return wait ? deliver(p) : void deliver(p)
}
function send() {
  const text = draft.value.trim()
  if (!text || !info.value?.can_send) return
  draft.value = ''
  // the message it answers (§6.7)
  const q = quoting.value ? quoteOf(quoting.value) : undefined
  quoting.value = null
  queue('text', text, id => sendRiderText(base.value, text, id, q?.id ?? 0), undefined, undefined, false, q)
}
function quick(code: string) { if (info.value?.can_send) queue('quick', code, id => sendRiderQuick(base.value, code, id)) }
// pictures: up to 9 looked at first, with a line of words after them (§6.10),
// sent one after the other so that they arrive in order
const photos = ref<File[] | null>(null)
function pickImage(e: Event) {
  const input = e.target as HTMLInputElement, files = [...(input.files ?? [])]
  input.value = ''
  if (files.length && info.value?.can_send) photos.value = files
}
async function sendPhotos(files: File[], caption: string) {
  photos.value = null
  if (!info.value?.can_send) return
  for (const file of files.slice(0, PHOTO_MAX)) await queue('image', '', id => sendRiderImage(base.value, file, id), URL.createObjectURL(file), undefined, true)
  if (caption) queue('text', caption, id => sendRiderText(base.value, caption, id))
}

// ---- stickers (docs/STICKER_DESIGN.md §5, Q9): both sides send them, no GIFs ----
const stk = ref(false), input = ref<HTMLTextAreaElement | null>(null)
const stickerSide = computed<StickerSide>(() => props.side === 'rider' ? { kind: 'rider' } : { kind: 'customer' })
function sendStk(v: StickerView, q = '') {
  if (!info.value?.can_send) return
  queue('sticker', String(v.id), id => sendRiderSticker(base.value, v.id, id))
  noteSent(stickerSide.value, v)
  if (q) stickerPicked(stickerSide.value, q)
}
// a suggestion over the box: the sticker goes instead of the words
function suggested(v: StickerView, q: string) { draft.value = ''; sendStk(v, q) }
// an emoji goes into the words where the cursor is
function putEmoji(e: string) {
  const el = input.value, at = el?.selectionStart ?? draft.value.length, to = el?.selectionEnd ?? at
  draft.value = draft.value.slice(0, at) + e + draft.value.slice(to)
  void nextTick(() => { if (el && document.activeElement === el) el.setSelectionRange(at + e.length, at + e.length) })
}
// one in the conversation shown big, with "send this too"
const bigMsg = ref<StickerView | null>(null)
function sendSame(v: StickerView) { bigMsg.value = null; sendStk(v) }
function stkLocked() { bigMsg.value = null; notice.value = t('ch.err_STICKER_NOT_ALLOWED') }

// ---- locations (docs/CARD_MESSAGE_DESIGN.md §9): picked on a map, or for a
// rider on the move straight from the phone ----
const placing = ref(false), viewing = ref<RiderMsg | null>(null), locating = ref(false)
function sendLoc(l: ChatLoc) {
  placing.value = false
  if (info.value?.can_send) queue('location', locWords(l), id => sendRiderLocation(base.value, l, id))
}
async function quickLoc() {
  if (!info.value?.can_send || locating.value) return
  locating.value = true; notice.value = ''
  try { const p = await myPosition(); sendLoc({ lat: p.at[0], lng: p.at[1], acc: p.acc }) } catch { notice.value = t('lc.denied') }
  locating.value = false
}
const whoAt = (m: RiderMsg) => t(mine(m) ? 'lc.me' : m.sender === 'rider' ? 'lc.rider_at' : 'lc.customer_at')
const destAt = computed(() => info.value?.dest ? [info.value.dest.lat, info.value.dest.lng] as [number, number] : null)

// ---- voice messages: tap the microphone, speak, tap send ----
// starting: the microphone is being asked for; left: the page went meanwhile,
// so a recording that starts then is stopped, not left on (review 58fcf7d M28)
let rec: Recording | null = null, recTick = 0, starting = false, left = false
const recording = ref(false), recSec = ref(0), notice = ref('')
async function startRec() {
  if (rec || starting || !info.value?.can_send) return
  notice.value = ''; player.pause(); stk.value = false
  starting = true
  let r: Recording | null = null
  try { r = await recordVoice() } catch (e) { notice.value = riderChatError(e); return } finally { starting = false }
  if (left || rec) { r.cancel(); return }
  rec = r
  recording.value = true; recSec.value = 0
  const began = Date.now()
  recTick = window.setInterval(() => {
    recSec.value = Math.floor((Date.now() - began) / 1000)
    if (recSec.value >= riderVoiceMaxSec) void endRec(true)
  }, 250)
}
async function endRec(send: boolean) {
  const r = rec
  rec = null; clearInterval(recTick); recording.value = false
  if (!r) return
  if (!send) { r.cancel(); return }
  const sound = await r.stop(), sec = Math.max(1, Math.min(recSec.value, riderVoiceMaxSec))
  if (!sound) { notice.value = t('rc.err_REC_SHORT'); return }
  queue('voice', '', id => sendRiderVoice(base.value, sound, id), undefined, sec)
}
// one voice message plays at a time
const player = new Audio(), playing = ref(0), gone = reactive(new Set<number>())
player.onended = player.onpause = () => { playing.value = 0 }
function play(m: RiderMsg) {
  if (playing.value === m.id) { player.pause(); return }
  player.src = m.url ?? ''
  player.play().then(() => { playing.value = m.id; heardIt(m) }, () => { playing.value = 0; if (player.error) gone.add(m.id) })
}
// the other side's voice message (video) played once: the red dot goes on
// every device, the grey one after the sender's (docs/READ_RECEIPT_DESIGN.md §8)
function heardIt(m: RiderMsg) {
  if (mine(m) || m.heard || m.sender === 'system' || !info.value) return
  m.heard = true
  void riderHeard(base.value, m.id).catch(() => { m.heard = false })
}
// the other side's reactions to my messages not seen yet: the "❤" button (§9)
const newIn = (m: RiderMsg) => mine(m) && !!m.reacts?.some(r => r.n && r.w !== props.side)
const newReacts = computed(() => list.value.filter(newIn).length)
const tellSeen = later(keys => riderReactsSeen(base.value, keys.map(Number)))
const rx = useReactsNew(box, keys => {
  for (const m of list.value) if (keys.includes(String(m.id))) m.reacts = m.reacts?.map(r => ({ ...r, n: false }))
  if (info.value) tellSeen(keys)
})

// ---- voice call: the call itself is shown by the layer over all pages ----
async function call() {
  menu.value = false
  if (!info.value?.can_send || !info.value.calls) return
  // in the messages' window the call is the page's under it, which outlives the window
  notice.value = popped ? await askPage({ call: { side: props.side, base: base.value } }) : await startCall(props.side, base.value)
}
// a call ending adds its line here
watch(() => calls.call?.state, s => { if (s === 'ended') void load().catch(() => null) })

// ---- the menu: block, report ----
const menu = ref(false), reporting = ref(false)
async function block(on: boolean) {
  menu.value = false
  if (on && !window.confirm(t('rc.block_confirm'))) return
  try { await riderChatBlock(base.value, on); await load() } catch (e) { notice.value = riderChatError(e) }
}

function key(e: KeyboardEvent) {
  if (e.key === 'Escape' && quoting.value) { e.preventDefault(); quoting.value = null; return } // taken: not also the messages window's (imPop.ts)
  if (!sendKey(e)) return
  e.preventDefault(); send()
}

// ---- showing ----
const mine = (m: RiderMsg) => m.sender === props.side && !m.rider_name
// the last message of mine the other side has read
const lastRead = computed(() => {
  const v = info.value
  if (!v) return 0
  for (let i = list.value.length - 1; i >= 0; i--) {
    const m = list.value[i]
    if (mine(m)) return m.id <= v.peer_read_id ? m.id : 0
  }
  return 0
})
// the days, the runs of one sender and the pictures sent together (§6.3)
const lay = computed(() => layout(list.value, m => Date.parse(m.sent_at), m => m.kind === 'event' || m.kind === 'call' || m.recalled ? '' : (mine(m) ? 'me' : m.sender + (m.rider_name ? ':' + m.rider_name : '')),
  m => m.kind === 'image' && !!m.url && !m.recalled))
function tick(m: RiderMsg): Tick { return mine(m) ? (info.value && m.id <= info.value.peer_read_id ? 'read' : 'sent') : '' }
const album = (i: number) => lay.value.album[i].map(j => ({ key: String(list.value[j].id), src: list.value[j].url ?? '' }))
// pictures full screen
const picAt = ref(-1)
const peerName = computed(() => info.value ? info.value.peer.name || t(props.side === 'customer' ? 'rc.rider' : 'rc.customer') : '')
const pics = computed<ViewPic[]>(() => list.value.filter(m => m.kind === 'image' && m.url && !m.recalled)
  .map(m => ({ key: String(m.id), src: m.url!, at: m.sent_at, who: mine(m) ? t('ix.me') : peerName.value })))
function view(id: number) { picAt.value = pics.value.findIndex(p => p.key === String(id)) }
function locate(key: string) {
  picAt.value = -1
  // the key comes from the address: any text is looked for, none breaks the page (review 5b80f72 F10a-13)
  if (scroll.reveal(`[data-mid="${CSS.escape(key)}"]`)) { lit.value = Number(key); window.setTimeout(() => { if (lit.value === Number(key)) lit.value = 0 }, 2500) }
  else notice.value = t('ix.find_gone')
}
// searching this conversation (§6.17), the customer's side
const searching = ref(route.query.search === '1')
watch(() => route.query.find, f => { if (typeof f === 'string' && f && opened) locate(f) })
const lit = ref(0)
// the words not sent stay on this device (§6.5)
let draftTimer = 0
watch(draft, v => { const k = info.value && props.side === 'customer' ? `rider:${convOf(info.value)}` : ''; if (!k) return; clearTimeout(draftTimer); draftTimer = window.setTimeout(() => setDraft(k, v), 300) })
const blocked = computed(() => {
  const v = info.value
  return !v || v.can_send ? '' : t(v.why === 'waiting' ? 'rc.waiting' : v.why === 'replaced' ? 'rc.replaced' : v.why === 'blocked' ? 'rc.blocked' : 'rc.closed')
})
// ---- a message's menu, quoting, reactions and recalling (docs/IM_UX_DESIGN.md §6.6–§6.9) ----
const can = computed(() => !!info.value?.can_send)
const actsOn = (m: RiderMsg) => can.value && m.kind !== 'event' && m.kind !== 'call' && !m.recalled
const recallable = (m: RiderMsg) => actsOn(m) && mine(m) && Date.now() - Date.parse(m.sent_at) < RECALL_MS
const copyOf = (m: RiderMsg) => m.recalled ? '' : m.kind === 'text' ? m.body : m.kind === 'quick' ? riderLine('quick', m.body) : ''
// recalled words come back to the box with "重新编辑" (this page only)
const unsent = useUnsent(), unsentWords = unsent.words
const acts = useMsgActions<RiderMsg>({
  canReact: actsOn, canQuote: actsOn, canRecall: recallable, copyText: copyOf,
  album(m) { const i = list.value.indexOf(m); return i >= 0 && lay.value.album[i]?.length ? lay.value.album[i].map(j => list.value[j]) : [m] },
  apply(m, emoji) { const was = m.reacts; m.reacts = sideReacts(was, props.side, emoji); return () => { m.reacts = was } },
  react: (m, emoji) => reactRider(base.value, m.id, emoji),
  recall: m => recallRider(base.value, m.id),
  recalled(m) { if (m.kind === 'text') unsent.keep(m.id, m.body); m.recalled = true; m.reacts = undefined; touched() },
  quoted() { stk.value = false; void nextTick(() => input.value?.focus()) },
})
const { menu: msgMenu, quoting, toast, press } = acts

// videos (docs/CHAT_VIDEO_DESIGN.md §6): made and sent by this device, put
// into the chat by the server; on their way they are bubbles after the rest
const videos = useChatVideos({
  base: () => info.value ? base.value : '',
  title: () => peerName.value,
  ping: () => () => typingAt(base.value)('video'),
  reply: () => quoting.value ? String(quoting.value.id) : '',
  answered: id => { if (String(quoting.value?.id) === id) quoting.value = null },
  blocked: () => !info.value?.can_send,
  say: s => acts.say(s),
  on: () => !!info.value?.video,
})
const videoIn = videos.input
// the grey line on top of the menu of one's own message: when the other side read it (docs/READ_RECEIPT_DESIGN.md §5.2)
const menuNote = ref('')
watch(() => msgMenu.value?.m, async m => {
  menuNote.value = ''
  if (!m || !mine(m) || m.kind === 'event' || m.kind === 'call' || m.recalled) return
  menuNote.value = t('rcp.loading')
  try { const r = await riderReceipt(base.value, m.id); if (msgMenu.value?.m === m) menuNote.value = receiptLine(r) }
  catch { if (msgMenu.value?.m === m) menuNote.value = '' }
})
const quoteOf = (m: RiderMsg): RiderQuote => ({ id: m.id, sender: mine(m) ? props.side : m.sender, kind: m.kind, text: m.body })
const quoteName = (q: RiderQuote) => q.sender === props.side ? t('ix.me') : peerName.value
const quoteLine = (q: RiderQuote) => q.recalled ? t('ix.quote_gone') : riderLine(q.kind, q.text ?? '')
const myEmoji = (m: RiderMsg) => m.reacts?.find(r => r.w === props.side)?.e ?? ''
function reedit(m: RiderMsg) {
  const text = unsent.take(m.id)
  if (text) { draft.value = draft.value.trim() ? draft.value + ' ' + text : text; void nextTick(() => input.value?.focus()) }
}
// the other side's words: "translate" one (as in WeChat, nothing is
// translated by itself) or put its translation away, kept on this device (§6.13)
const trKey = (m: RiderMsg) => 'r' + m.id
const trOn = (m: RiderMsg) => !!m.tr && trShown(trKey(m))
function menuItems(m: RiderMsg): MenuItem[] {
  if (m.recalled) return []
  if (m.kind === 'image' && m.url) return [{ key: 'save', label: t('ix.a_save') }]
  if (m.kind === 'text' && !mine(m) && m.sender !== 'system') return [trOn(m) ? { key: 'tr_hide', label: t('ch.tr_hide') } : { key: 'tr', label: t('ch.tr') }]
  return []
}
async function translate(m: RiderMsg) {
  hideTr(trKey(m), false)
  if (m.tr) return
  try {
    const st = await translateRider(base.value, m.id)
    if (st.tr) m.tr = st.tr
    else acts.say(t(st.pending ? 'ch.tr_wait' : 'ch.tr_none'))
  } catch (e) { acts.say(riderChatError(e)) }
}
function menuPick(key: string) {
  const m = msgMenu.value?.m
  msgMenu.value = null
  if (m && key === 'tr_hide') { hideTr(trKey(m), true); return }
  if (m && key === 'tr') { void translate(m); return }
  if (key === 'save' && m?.url) {
    const a = document.createElement('a')
    a.href = m.url; a.download = ''; a.target = '_blank'; a.rel = 'noopener'
    a.click()
  }
}

// the rider's picture opens their card, on the customer's side (docs/PROFILE_MOMENTS_DESIGN.md §5.4)
const card = ref(false)
// by a tap, and by Enter or the space bar with the picture focused: it says
// it is a button (review 21f1e0c F10a-21)
function avaTap(e: Event) {
  if (props.side !== 'customer') return
  e.stopPropagation(); e.preventDefault(); card.value = true
}
function goBack() {
  if (window.history.state?.back) router.back()
  else void router.replace(props.side === 'rider' ? '/work' : info.value?.token ? `/o/${info.value.token}` : '/messages')
}
</script>

<template>
  <div class="phone chatpage rchat" :class="{ warm: side === 'customer' }" data-testid="rider-chat" :data-side="side">
    <header class="ch-bar">
      <button :aria-label="t('back')" data-testid="rc-back" @click="goBack">
        <svg class="rtl-flip" viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
      <component :is="side === 'customer' ? 'a' : 'span'" v-if="info" class="ch-who" :href="side === 'customer' ? aboutPath('rider', info.order_no) : undefined"
        data-testid="chat-who" @click="(e: MouseEvent) => { if (side === 'customer' && info) { e.preventDefault(); showAbout(router, 'rider', info.order_no) } }">
        <span class="ch-ava" :class="{ rider: side === 'customer', 'ch-tap': side === 'customer' }" :role="side === 'customer' ? 'button' : undefined" :tabindex="side === 'customer' ? 0 : undefined"
          :aria-label="side === 'customer' ? t('pf.rider_ava') : undefined" :aria-hidden="side === 'customer' ? undefined : 'true'" data-testid="chat-ava"
          @click="avaTap" @keydown.enter="avaTap" @keydown.space="avaTap">
          <svg v-if="side === 'customer'" viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="5.5" cy="17" r="3" /><circle cx="18.5" cy="17" r="3" /><path d="M8.5 17h5l3-6h-4l-2-3H8M16.5 11l2 6" /></svg>
          <template v-else>{{ [...peerName][0] || '' }}</template></span>
        <span class="ch-ttl"><b data-testid="rc-peer">{{ peerName }}</b>
          <small v-if="theyType" class="ix-typing" data-testid="rc-typing">{{ typingText(theyType) }}</small>
          <small v-else><template v-if="info.presence"><PresenceText :p="info.presence" /> · </template>{{ t(side === 'customer' ? 'rc.rider' : 'rc.customer') }} · {{ info.store }} · {{ t('rc.order', { no: info.public_no }) }}</small></span>
      </component>
      <b v-else class="ch-who">{{ t(side === 'customer' ? 'rc.title' : 'rc.contact_customer') }}</b>
      <span class="right row"><button v-if="info?.calls && info.can_send" class="ch-call" :aria-label="t('rc.call')" :title="t('rc.call')" data-testid="rc-call" @click="call">
        <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M6.6 3.5h2.6l1.3 3.6-1.8 1.4a12 12 0 0 0 5.8 5.8l1.4-1.8 3.6 1.3v2.6a2 2 0 0 1-2.2 2A16.500 16.500 0 0 1 4.600 5.700a2 2 0 0 1 2-2.200z" /><path d="M15 4.500a5 5 0 0 1 4.500 4.500M15 1.500a8 8 0 0 1 7.500 7.500" /></svg></button>
        <a v-else-if="info?.peer.phone" class="ch-call" :href="`tel:${info.peer.phone}`" :aria-label="t('rc.call_phone')" :title="t('rc.call_phone')" data-testid="rc-phone">
        <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M6.6 3.5h2.6l1.3 3.6-1.8 1.4a12 12 0 0 0 5.8 5.8l1.4-1.8 3.6 1.3v2.6a2 2 0 0 1-2.2 2A16.500 16.500 0 0 1 4.600 5.700a2 2 0 0 1 2-2.200z" /></svg></a>
        <button v-if="info && side === 'customer'" class="ch-call" :aria-label="t('ix.find_in')" :title="t('ix.find_in')" data-testid="chat-find" @click="searching = !searching">
          <svg viewBox="0 0 24 24" width="21" height="21" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"><circle cx="11" cy="11" r="6" /><path d="M20 20l-4.5-4.5" /></svg></button>
        <button v-if="info" class="ch-call" :aria-label="t('ch.more')" :title="t('ch.more')" data-testid="rc-more" @click="menu = !menu">
          <svg viewBox="0 0 24 24" width="22" height="22" fill="currentColor"><circle cx="5" cy="12" r="1.8" /><circle cx="12" cy="12" r="1.8" /><circle cx="19" cy="12" r="1.8" /></svg></button></span>
      <div v-if="menu && info" class="ch-menu" data-testid="rc-menu">
        <a v-if="info.peer.phone" :href="`tel:${info.peer.phone}`" @click="menu = false">{{ t('rc.call_phone') }}</a>
        <button v-if="info.i_blocked" data-testid="rc-unblock" @click="block(false)">{{ t('rc.unblock') }}</button>
        <button v-else-if="info.open && info.why !== 'replaced'" data-testid="rc-block" @click="block(true)">{{ t('rc.block') }}</button>
        <button class="bad" data-testid="rc-report" @click="menu = false; reporting = true">{{ t('rc.report') }}</button>
      </div>
    </header>
    <div v-if="menu" class="ch-menu-mask" @click="menu = false"></div>
    <ConvFindBar v-if="searching && info && side === 'customer'" kind="rider" :id="info.order_no" @go="locate" @close="searching = false" />
    <div v-if="error || failed" class="banner bad" style="margin:12px" data-testid="rc-error">{{ error || failed }}</div>
    <div v-if="notice" class="banner" style="margin:12px" data-testid="rc-notice" @click="notice = ''">{{ notice }}</div>
    <div v-if="info" class="cpane">
      <div class="ix-wrap">
      <div ref="box" class="cp-list" role="log" :aria-label="peerName" data-testid="rc-list">
        <div class="ch-tip" data-testid="rc-privacy">{{ t('rc.privacy') }}</div>
        <div v-if="info.open && info.delivering" class="ch-tip" data-testid="rc-open-note">{{ t('rc.open_note', { h: info.window_hours }) }}</div>
        <div v-if="!list.length && !pending.length" class="cp-note" data-testid="rc-empty">{{ t(side === 'customer' ? 'rc.start' : 'rc.start_rider') }}</div>
        <template v-for="(m, i) in list" :key="m.id">
         <template v-if="!lay.inAlbum[i]">
          <div v-if="lay.day[i]" class="ix-day" :data-day="lay.day[i]">{{ lay.day[i] }}</div>
          <div v-if="m.id === newId" class="ix-new" data-new data-testid="rc-new-line">{{ newCount > 1 ? t('ix.new_line', { n: newCount }) : t('ix.new_line_1') }}</div>
          <div v-if="m.kind === 'event'" class="ch-tip" data-testid="rc-event" :data-code="m.body" :data-seq="m.id">{{ t('rc.ev.' + m.body) }}</div>
          <!-- a recalled message: a line, with the words back to the box for its sender (§6.9) -->
          <div v-else-if="m.recalled" class="cp-sys ix-recalled" data-testid="rc-recalled" :data-mid="m.id" :data-mine="mine(m)" :data-seq="m.id">
            {{ t(mine(m) ? 'ix.recalled_me' : 'ix.recalled_them') }}
            <button v-if="unsentWords[m.id]" type="button" class="ix-reedit" data-testid="rc-reedit" @click="reedit(m)">{{ t('ix.reedit') }}</button>
          </div>
          <template v-else>
            <div class="cp-msg" :class="{ me: mine(m), cont: !lay.head[i], tail: lay.tail[i], lit: lit === m.id }" data-testid="rc-msg" :data-mine="mine(m)" :data-kind="m.kind" :data-mid="m.id" :data-seq="seqOf(i)"
              :data-react-new="newIn(m) ? m.id : null"
              @contextmenu="acts.hasMenu(m) && press.menu($event, m)" @touchstart.passive="acts.hasMenu(m) && press.start($event, m)" @touchmove.passive="press.move($event)"
              @touchend="press.end($event)" @touchcancel="press.end()">
              <div v-if="m.kind === 'sticker'" class="cp-stk" data-testid="rc-sticker">
                <StickerMsg :id="Number(m.body)" :side="stickerSide" :mine="mine(m)" @open="v => (bigMsg = v)" />
                <em v-if="m.rider_name">{{ t('rc.was_rider', { name: m.rider_name }) }}</em>
                <MsgMeta class="stk" :at="m.sent_at" :tick="tick(m)" :label="side === 'rider'" :data-testid="m.id === lastRead ? 'rc-read' : undefined" />
              </div>
              <div v-else-if="lay.album[i].length" class="cp-bub">
                <ImageGrid :pics="album(i)" testid="rc-image" @open="n => view(list[lay.album[i][n]].id)" />
                <MsgMeta over :at="list[lay.album[i][lay.album[i].length - 1]].sent_at" :tick="tick(list[lay.album[i][lay.album[i].length - 1]])" :label="side === 'rider'"
                  :data-testid="lay.album[i].some(j => list[j].id === lastRead) ? 'rc-read' : undefined" />
              </div>
              <div v-else class="cp-bub">
                <button v-if="m.kind === 'image'" type="button" class="cp-img" data-testid="rc-image" :aria-label="t('ch.kind_image')" @click="view(m.id)"><img v-small.asis :src="m.url" :alt="t('ch.kind_image')" @load="scroll.grew()" /></button>
                <span v-else-if="(m.kind === 'voice' || m.kind === 'video') && (gone.has(m.id) || !m.url)" class="rc-gone" data-testid="rc-gone">{{ riderLine(m.kind, m.body) }} {{ t('rc.gone') }}</span>
                <button v-else-if="m.kind === 'voice'" type="button" class="rc-voice" :class="{ on: playing === m.id }" :style="{ width: 76 + Math.min(m.sec ?? 0, 60) * 2 + 'px' }"
                  :aria-label="t(playing === m.id ? 'rc.stop' : 'rc.play')" data-testid="rc-voice" @click="play(m)">
                  <svg viewBox="0 0 24 24" width="18" height="18" fill="currentColor"><path v-if="playing === m.id" d="M7 6h4v12H7zM13 6h4v12h-4z" /><path v-else d="M8 5.500v13l10.500-6.500z" /></svg>
                  <span>{{ m.sec }}″</span>
                  <i v-if="!mine(m) && !m.heard" class="rc-vdot" aria-hidden="true" data-testid="rc-voice-new"></i>
                  <i v-else-if="mine(m) && !m.heard" class="rc-vdot grey" :title="t('rcp.not_heard')" data-testid="rc-voice-unheard"></i></button>
                <button v-else-if="m.kind === 'call'" type="button" class="rc-callrec" :title="info.calls && info.can_send ? t('rc.call_again') : undefined" data-testid="rc-callrec" :data-result="m.body" @click="call">
                  <svg viewBox="0 0 24 24" width="17" height="17" fill="currentColor"><path d="M6.6 3.5h2.6l1.3 3.6-1.8 1.4a12 12 0 0 0 5.8 5.8l1.4-1.8 3.6 1.3v2.6a2 2 0 0 1-2.2 2A16.500 16.500 0 0 1 4.600 5.700a2 2 0 0 1 2-2.200z" /></svg>
                  <span>{{ callResult(m.body, mine(m), m.sec ?? 0) }}</span></button>
                <ChatVideoMsg v-else-if="m.kind === 'video'" :src="m.url!" :poster="m.poster_url" :sec="m.sec" :size="m.size" :w="m.w" :h="m.h" :heard="m.heard" testid="rc-video" @play="heardIt(m)" @gone="gone.add(m.id)" />
                <LocationCard v-else-if="m.kind === 'location'" :loc="m.loc" :who="whoAt(m)" :when="clock(m.sent_at)" @open="viewing = m" />
                <template v-else>
                  <QuoteBlock v-if="m.reply" :name="quoteName(m.reply)" :text="quoteLine(m.reply)" :mine="mine(m)" @go="m.reply && locate(String(m.reply.id))" />
                  <span>{{ riderLine(m.kind, m.body) }}</span>
                  <small v-if="trOn(m) && !mine(m)" class="rc-tr" data-testid="rc-tr"><i>{{ t('rc.tr') }}</i>{{ m.tr }}</small>
                </template>
                <em v-if="m.rider_name" data-testid="rc-was">{{ t('rc.was_rider', { name: m.rider_name }) }}</em>
                <MsgMeta :over="m.kind === 'image' || m.kind === 'video'" :at="m.sent_at" :tick="tick(m)" :label="side === 'rider'" :data-testid="m.id === lastRead ? 'rc-read' : undefined" />
              </div>
              <!-- on a computer: reply and the menu beside the bubble, on hover -->
              <span v-if="acts.hasMenu(m)" class="ix-hov">
                <button v-if="actsOn(m)" type="button" :title="t('ix.a_reply')" :aria-label="t('ix.a_reply')" data-testid="msg-hover-reply" @click.stop="acts.quote(m)">
                  <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 14 4 9l5-5" /><path d="M4 9h10.500a5.500 5.500 0 0 1 0 11H11" /></svg></button>
                <button type="button" :title="t('ix.a_actions')" :aria-label="t('ix.a_actions')" :aria-haspopup="true" data-testid="msg-more" @click.stop="acts.openAt($event, m)">
                  <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2.200" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6" /></svg></button>
              </span>
            </div>
            <MsgReacts v-if="m.reacts?.length" :reacts="reactsOf(m.reacts, side)" :mine="mine(m)" @toggle="e => acts.react(m, e)" />
          </template>
         </template>
        </template>
        <template v-for="p in pending" :key="p.client_id">
          <div class="cp-msg me tail" :class="{ failed: p.state === 'failed' }" data-testid="rc-msg" data-mine="true" :data-state="p.state">
            <div v-if="p.kind === 'sticker'" class="cp-stk" @click="p.state === 'failed' && deliver(p)"><StickerMsg :id="Number(p.body)" :side="stickerSide" mine /></div>
            <div v-else class="cp-bub" @click="p.state === 'failed' && deliver(p)">
              <span v-if="p.kind === 'image'" class="cp-img"><img :src="p.image" :alt="t('ch.kind_image')" @load="scroll.grew()" /></span>
              <span v-else-if="p.kind === 'voice'" class="rc-voice"><svg viewBox="0 0 24 24" width="18" height="18" fill="currentColor"><path d="M8 5.500v13l10.500-6.500z" /></svg><span>{{ p.sec }}″</span></span>
              <template v-else>
                <QuoteBlock v-if="p.reply" :name="quoteName(p.reply)" :text="quoteLine(p.reply)" mine @go="p.reply && locate(String(p.reply.id))" />
                <span>{{ riderLine(p.kind, p.body) }}</span>
              </template>
              <MsgMeta :over="p.kind === 'image'" :at="Date.now()" :tick="p.state === 'failed' ? 'failed' : 'sending'" />
            </div>
          </div>
          <div v-if="p.state === 'failed'" class="cp-state bad" data-testid="rc-failed" @click="deliver(p)">{{ p.error }} · {{ t('ch.failed') }}</div>
        </template>
        <div v-for="it in videos.going.value" :key="it.cid" class="cp-msg me tail" data-testid="rc-video-going"><ChatVideoBubble :it="it" /></div>
        <div v-if="info.open && !info.delivering && info.closes_at" class="ch-tip warn" data-testid="rc-closes">{{ t('rc.closes', { t: clock(info.closes_at) }) }}</div>
      </div>
      <div v-if="scroll.floatDay.value" class="ix-day ix-float" aria-hidden="true">{{ scroll.floatDay.value }}</div>
      <JumpDown :show="!scroll.atBottom.value" :count="scroll.unseen.value" :reacts="newReacts" @down="scroll.toBottom(true)" @react="rx.go()" />
      </div>
      <div v-if="blocked" class="cp-blocked" data-testid="rc-blocked">{{ blocked }}</div>
      <template v-else>
        <div v-if="!stk" class="rc-quick" data-testid="rc-quick" :aria-label="t('rc.quick')">
          <button v-if="side === 'rider'" type="button" class="rc-qloc" :disabled="locating" data-testid="rc-quick-loc" @click="quickLoc">📍 {{ t('lc.quick') }}</button>
          <button v-for="q in info.quick" :key="q" type="button" :data-code="q" @click="quick(q)">{{ t('rc.q.' + q) }}</button>
        </div>
        <div v-if="recording" class="cp-box rc-rec" data-testid="rc-recording">
          <button type="button" class="btn" data-testid="rc-rec-cancel" @click="endRec(false)">{{ t('rc.cancel') }}</button>
          <span class="rc-rec-time"><i></i>{{ t('rc.rec', { t: mmss(recSec) }) }}<small>{{ t('rc.rec_hint') }}</small></span>
          <button type="button" class="btn primary" data-testid="rc-rec-send" @click="endRec(true)">{{ t('ch.send') }}</button>
        </div>
        <QuoteBlock v-if="quoting && !recording" bar :name="quoteName(quoteOf(quoting))" :text="quoteLine(quoteOf(quoting))" @close="quoting = null" />
        <StickerSuggest v-if="!recording && !stk" :side="stickerSide" :text="draft" no-gif @pick="suggested" />
        <div v-if="stk && !recording" class="cp-stkwrap"><StickerPanel :side="stickerSide" no-gif @send="sendStk" @emoji="putEmoji" @locked="stkLocked" @close="stk = false" /></div>
        <!-- the box (docs/IM_UX_DESIGN.md §6.5): with no words the round button records a voice message -->
        <form v-if="!recording" class="cp-box ix-box" @submit.prevent="send">
          <div class="ix-pill">
            <button type="button" class="cp-tool" :class="{ on: stk }" :title="t('stk.open')" :aria-label="t('stk.open')" :aria-expanded="stk" data-testid="rc-stickers" @click="stk = !stk">
              <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="8.500" /><path d="M8.500 14.500a4.200 4.200 0 0 0 7 0" /><path d="M9 9.800h.01M15 9.800h.01" stroke-width="2.400" /></svg>
            </button>
            <textarea ref="input" v-model="draft" rows="1" maxlength="1000" :placeholder="t('ch.input')" data-testid="rc-input" @keydown="key" @input="typed" @focus="stk = false"></textarea>
            <button type="button" class="cp-tool" :title="t('lc.tool')" :aria-label="t('lc.tool')" data-testid="rc-loc" @click="placing = true">
              <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 21c-4-5-7-8.200-7-11.500a7 7 0 0 1 14 0C19 12.800 16 16 12 21z" /><circle cx="12" cy="9.500" r="2.500" /></svg>
            </button>
            <button v-if="info.video" type="button" class="cp-tool" :title="t('rc.video')" :aria-label="t('rc.video')" data-testid="rc-video-pick" @click="videos.ask()">
              <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="6" width="12.500" height="12" rx="2.500" /><path d="m15.500 10.500 5-3v9l-5-3z" /></svg>
            </button>
            <input v-if="info.video" ref="videoIn" type="file" accept="video/*,.mov,.mkv,.m4v" hidden data-testid="rc-video-file" @change="videos.picked" />
            <label class="cp-tool" :title="t('ch.pic')" :aria-label="t('ch.pic')">
              <input type="file" accept="image/*" multiple hidden data-testid="rc-file" @change="pickImage" />
              <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="5" width="18" height="14" rx="2.500" /><circle cx="8.500" cy="10" r="1.600" /><path d="m4 17 5-4.500 4 3.500 3-2.500 4 3.500" /></svg>
            </label>
          </div>
          <button v-if="!draft.trim() && info.voice && canRecord()" type="button" class="ix-send" :title="t('rc.voice')" :aria-label="t('rc.voice')" data-testid="rc-mic" @click="startRec">
            <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><rect x="9" y="3" width="6" height="11" rx="3" /><path d="M5.500 11a6.500 6.500 0 0 0 13 0M12 17.500V21" /></svg>
          </button>
          <button v-else class="ix-send" :disabled="!draft.trim()" :aria-label="t('ch.send')" :title="t('ch.send')" data-testid="rc-send">
            <svg class="rtl-flip" viewBox="0 0 24 24" width="22" height="22" fill="currentColor"><path d="M3.400 20.400 21 12 3.400 3.600 3.400 10l12.600 2-12.600 2z" /></svg></button>
        </form>
      </template>
    </div>
    <LocationPick v-if="placing && info" :start="destAt" :privacy="side === 'customer' ? 'lc.privacy' : ''" @send="sendLoc" @close="placing = false" />
    <LocationView v-if="viewing?.loc && info" :loc="viewing.loc" :title="locTitle(viewing.loc, whoAt(viewing))" :when="t('lc.at', { t: clock(viewing.sent_at) })"
      :dest="info.dest" :mode="side === 'customer' ? 'walking' : 'driving'" :track="side === 'customer' && info.delivering ? info.token : undefined" @close="viewing = null" />
    <PhotoSend v-if="photos" :files="photos" :to="peerName" @close="photos = null" @send="sendPhotos" />
    <ChatVideoPick v-if="videos.looking.value" :it="videos.looking.value" @sent="videos.sent" @close="videos.looking.value = null" />
    <RiderCard v-if="card && info && side === 'customer'" :name="peerName" :store="info.store" :no="info.public_no" :delivering="info.delivering" :token="info.token" @close="card = false" />
    <MediaViewer v-if="picAt >= 0 && pics.length" :pics="pics" :start="picAt" :title="peerName" @close="picAt = -1" @locate="locate" />
    <StickerBig v-if="bigMsg" :view="bigMsg" :side="stickerSide" :send="!!info?.can_send" :send-label="t('stk.send_same')" @send="sendSame" @locked="stkLocked" @close="bigMsg = null" />
    <ChatReport v-if="reporting" :path="`${base}/report`" :title="t('rc.report')" @close="reporting = false" @done="reporting = false; notice = t('ch.reported')" />
    <MsgMenu v-if="msgMenu" :anchor="msgMenu.at" :react="actsOn(msgMenu.m)" :mine-emoji="myEmoji(msgMenu.m)" :reply="actsOn(msgMenu.m)" :copy="!!copyOf(msgMenu.m)"
      :recall="msgMenu.all.some(recallable)" :items="menuItems(msgMenu.m)" :note="menuNote"
      @react="e => msgMenu && acts.react(msgMenu.m, e)" @reply="msgMenu && acts.quote(msgMenu.m)" @copy="msgMenu && acts.copy(msgMenu.m)" @recall="msgMenu && acts.recall(msgMenu.all)"
      @pick="menuPick" @close="msgMenu = null" />
    <div v-if="toast" class="ix-toast" role="status" data-testid="rc-toast">{{ toast }}</div>
  </div>
</template>

<style>
.rchat .cp-list > .ch-tip { flex: none; }
.rc-quick { flex: none; display: flex; gap: 8px; overflow-x: auto; padding: 8px 12px; background: #fff; border-top: 1px solid #eee; scrollbar-width: none; }
.rc-quick::-webkit-scrollbar { display: none; }
.rc-quick button { flex: none; border: 1px solid #e2e5e9; background: #f7f8fa; color: var(--ink); border-radius: 16px; padding: 6px 12px; font: inherit; font-size: 13px; cursor: pointer; white-space: nowrap; }
.rc-quick .rc-qloc { border-color: #f3c7b1; background: #fff6f1; color: #b93a08; }
.rc-quick + .cp-box { border-top: 0; padding-top: 2px; }
.rc-voice { display: flex; align-items: center; gap: 6px; border: 0; background: none; color: inherit; font: inherit; padding: 2px 0; cursor: pointer; min-width: 76px; max-width: 100%; }
.rc-voice.on svg { animation: rc-pulse 1s infinite; }
/* not played yet: red on theirs, grey on mine until they played it (docs/READ_RECEIPT_DESIGN.md §8) */
.rc-vdot { width: 7px; height: 7px; border-radius: 50%; background: #d92d20; flex: none; }
.rc-vdot.grey { background: currentColor; opacity: .55; }
.cp-bub:has(.cvm) { position: relative; padding: 4px; background: #fff !important; }
.rc-callrec { display: flex; align-items: center; gap: 6px; border: 0; background: none; color: inherit; font: inherit; padding: 0; cursor: pointer; text-align: start; }
.rc-gone { opacity: .7; font-size: 13px; }
.rc-tr { display: block; margin-top: 6px; padding-top: 6px; border-top: 1px solid rgba(0,0,0,.08); font-size: 14px; color: var(--muted); }
.rc-tr i { font-style: normal; font-size: 11px; border: 1px solid currentColor; border-radius: 4px; padding: 0 3px; margin-inline-end: 5px; opacity: .8; }
.rc-rec { align-items: center; justify-content: space-between; }
.rc-rec-time { display: flex; flex-wrap: wrap; align-items: center; justify-content: center; gap: 2px 8px; font-size: 15px; }
.rc-rec-time i { width: 9px; height: 9px; border-radius: 50%; background: #d92d20; animation: rc-pulse 1s infinite; }
.rc-rec-time small { color: var(--muted); font-size: 12px; }
@keyframes rc-pulse { 50% { opacity: .35; } }
</style>
