<script setup lang="ts">
// A conversation with someone on Telegram (docs/TELEGRAM_DESIGN.md §5.3):
// the messages and the box, the same on the customer's page and among a
// store's customer messages. What is written goes through the owner's bot;
// Telegram says that it took a message and nothing more, so a message is
// "delivered to Telegram" and never "read" (HT16). The page around it hears
// the hints and calls load().
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { clock, hideTr, trShown } from '../../chat'
import { locale, t } from '../../i18n'
import { layout, unreadFrom, PHOTO_MAX } from '../../im/msgs'
import { useChatScroll } from '../../im/scroll'
import { backIn } from '../../im/afterSend'
import { draftOf, setDraft, touched } from '../../im/local'
import { useMsgActions, useUnsent } from '../../im/actions'
import { useSeen } from '../../im/seen'
import { sendKey } from '../../im/prefs'
import type { ChatLoc } from '../../locations'
import { canRecord, clientId, mmss, recordVoice, riderVoiceMaxSec, type Recording } from '../../riderChat'
import {
  addTelePhoto, addTeleVideo, addTeleVoice, readTele, recallTele, retryTele, saveTeleChat, sendTele, teleChat, teleError, teleLine, teleWhy, translateTele,
  TELE_RECALL_MS, type TeleKind, type TeleMsg, type TeleQuote, type TeleView,
} from '../../telegram'
import ChatVideoMsg from '../../video/ChatVideoMsg.vue'
import LocationCard from '../chat/LocationCard.vue'
import LocationPick from '../chat/LocationPick.vue'
import LocationView from '../chat/LocationView.vue'
import ImageGrid from '../im/ImageGrid.vue'
import JumpDown from '../im/JumpDown.vue'
import LinkText from '../im/LinkText.vue'
import MediaViewer, { type ViewPic } from '../im/MediaViewer.vue'
import MsgMenu, { type MenuItem } from '../im/MsgMenu.vue'
import MsgMeta from '../im/MsgMeta.vue'
import PhotoSend from '../im/PhotoSend.vue'
import QuoteBlock from '../im/MsgQuote.vue'
import VoiceBubble from '../im/VoiceBubble.vue'
import '../chat/chatpane.css'
import '../im/im.css'

const props = defineProps<{
  base: string; id: number; side: 'customer' | 'store'
  draftKey?: string // where the words not sent are kept on this device
  find?: string // a message found: opened there
  fix?: string // where the bot is connected again, for those who may
}>()
// view: what was read, for the heading and the information beside it;
// changed: the lists around have something new to say; left: it was ignored
const emit = defineEmits<{ view: [v: TeleView]; changed: []; left: [] }>()

const v = ref<TeleView | null>(null), list = ref<TeleMsg[]>([])
const error = ref(''), more = ref(false)
const box = ref<HTMLElement | null>(null)
const mine = (m: TeleMsg) => m.sender === 'me' || !!m.auto
// who wrote one of ours, where that is not plain; and whether the bubble says in words that it arrived
const from = (m: TeleMsg) => m.auto ? t('tele.a.' + m.auto) : store.value && mine(m) ? m.by ?? '' : ''
const said = (m: TeleMsg) => m.state === 'sent' && m.kind !== 'image' && m.kind !== 'video'
const store = computed(() => props.side === 'store')
const name = computed(() => v.value?.name || t('tele.who'))

// ---- what the server has ----
const scroll = useChatScroll(box, { older: () => earlier(), hasOlder: () => more.value })
const newId = ref(0), newCount = ref(0)
let opened = false
// what is on its way from this page, after what the server has
interface Going { client_id: string; kind: TeleKind; body: string; image?: string; sec?: number; reply?: TeleQuote; state: 'sending' | 'failed'; error: string; go: () => Promise<TeleMsg> }
const going = reactive<Going[]>([])

function put(ms: TeleMsg[]) {
  const at = new Map(list.value.map((m, i) => [m.id, i]))
  let theirs = 0, grew = false
  for (const m of ms) {
    const i = at.get(m.id)
    if (i !== undefined) { list.value[i] = m; continue }
    list.value.push(m); grew = true
    if (m.sender === 'them') theirs++
    const g = m.client_id ? going.findIndex(x => x.client_id === m.client_id) : -1
    if (g >= 0) drop(g)
  }
  if (!grew) return
  list.value.sort((a, b) => a.id - b.id)
  if (opened) scroll.arrived(!theirs, theirs)
}
function drop(i: number) { if (going[i].image) URL.revokeObjectURL(going[i].image!); going.splice(i, 1) }

async function load() {
  let w: TeleView
  try { w = await teleChat(props.base, props.id); error.value = '' } catch (e) { error.value = teleError(e); throw e }
  v.value = w
  if (!opened) more.value = w.more
  // they deleted what was there (HT22): what the page still shows goes too
  const first = w.messages[0]?.id ?? 0
  if (!w.more) list.value = list.value.filter(m => m.id >= first)
  put(w.messages)
  if (!opened) {
    opened = true
    const at = unreadFrom(list.value, w.unread, m => m.sender === 'them')
    newId.value = at >= 0 ? list.value[at].id : 0; newCount.value = w.unread
    scroll.openAt(newId.value ? '[data-new]' : undefined)
    if (props.draftKey && !draft.value) draft.value = draftOf(props.draftKey)
    if (props.find) { const f = props.find; void nextTick(() => locate(f)) }
  }
  emit('view', w)
  seenCtl.check()
}
async function earlier() {
  const first = list.value[0]?.id
  if (!first || !more.value) return
  const w = await teleChat(props.base, props.id, first).catch(() => null)
  if (!w) return
  more.value = w.more
  list.value = [...w.messages.filter(m => m.id < first), ...list.value]
}
// what was read: the last message on screen, while the page is in front.
// A stranger's is not: to look is not to answer (HT10)
const seenCtl = useSeen(box, to => readTele(props.base, props.id, to).then(() => { touched(); emit('changed') }))
watch(() => props.find, f => { if (f && opened) void nextTick(() => locate(f)) })
void load().catch(() => null)

// ---- how they are shown ----
const isPic = (m: TeleMsg) => m.kind === 'image' && !!m.small && !m.body && !m.sticker && !m.recalled && !m.reply && m.state !== 'failed' && m.state !== 'unsure'
const lay = computed(() => layout(list.value, m => Date.parse(m.at), m => m.sender === 'system' && !m.auto || m.recalled ? '' : mine(m) ? 'me' : 'them', isPic))
const seqOf = (i: number) => lay.value.album[i]?.length ? Math.max(...lay.value.album[i].map(j => list.value[j].id)) : list.value[i].id
const album = (i: number) => lay.value.album[i].map(j => ({ key: String(list.value[j].id), src: list.value[j].small ?? '' }))
const pics = computed<ViewPic[]>(() => list.value.filter(m => m.kind === 'image' && m.src && !m.recalled).map(m => ({ key: String(m.id), src: m.src!, at: m.at, who: mine(m) ? t('ix.me') : name.value })))
const picAt = ref(-1)
function view(id: number) { picAt.value = pics.value.findIndex(p => p.key === String(id)) }
function locate(id: string) { if (!scroll.reveal(`[data-mid='${id}']`, true)) acts.say(t('ix.find_gone')) }
const broken = reactive(new Set<number>())
// a file that is not here yet, or will not be
function fileLine(m: TeleMsg): string {
  const kind = t('tele.k_' + m.kind)
  if (m.file === 'wait') return `${kind} ${t(m.sender === 'me' ? 'tele.file_make' : 'tele.file_wait')}`
  return t('tele.file_' + (m.file_why === 'large' || m.file_why === 'unreadable' ? m.file_why : 'gone'), { kind })
}
const noFile = (m: TeleMsg) => (m.kind === 'image' || m.kind === 'voice' || m.kind === 'video') && (!!m.file || !m.src || broken.has(m.id))
const spot = (m: TeleMsg): ChatLoc | null => m.place ? { lat: m.place.lat, lng: m.place.lng, name: m.place.name, addr: m.place.address } : null
const looking = ref<TeleMsg | null>(null)
const otherLine = (m: TeleMsg) => t('tele.o.' + (m.type && ['file', 'audio', 'contact', 'poll'].includes(m.type) ? m.type : 'unknown'), { name: m.body }).replace('  ', ' ')

// ---- writing ----
const draft = ref(''), input = ref<HTMLTextAreaElement | null>(null)
// why nothing can be written now
const stop = computed(() => {
  const w = v.value
  if (!w) return ''
  if (w.off) return t('tele.off_p')
  if (w.blocked) return t('tele.stop_blocked')
  if (w.bot_state === 'off' || w.bot_state === 'bad_token' || w.bot_state === 'stopped') return t('tele.stop_' + w.bot_state)
  if (w.gone) return t('tele.stop_gone', { name: w.name })
  return ''
})
const fixable = computed(() => !!props.fix && !!v.value && !v.value.off && !v.value.blocked && (v.value.bot_state === 'off' || v.value.bot_state === 'bad_token'))
const canSend = computed(() => !!v.value && !stop.value)
watch(stop, () => scroll.grew(), { flush: 'post' }) // the words under the list are taller than the box to write in

async function deliver(g: Going) {
  g.state = 'sending'; g.error = ''
  try { put([await g.go()]); touched(); emit('changed') } catch (e) {
    g.state = 'failed'; g.error = teleError(e)
    void load().catch(() => null) // why may show: they stopped the bot, the key no longer works
  }
}
function queue(kind: TeleKind, body: string, go: (client_id: string) => Promise<TeleMsg>, x: { image?: string; sec?: number; reply?: TeleQuote } = {}) {
  const client_id = clientId()
  going.push({ client_id, kind, body, ...x, state: 'sending', error: '', go: () => go(client_id) })
  scroll.toBottom()
  return deliver(going[going.length - 1])
}
const post = (kind: TeleKind, client_id: string, x: object) => sendTele(props.base, props.id, { kind, client_id, lang: locale.value, ...x })
function send() {
  const text = draft.value.trim()
  if (!text || !canSend.value) return
  draft.value = ''
  const q = quoting.value ? quoteOf(quoting.value) : undefined
  quoting.value = null
  void queue('text', text, id => post('text', id, { body: text, reply: q?.id }), { reply: q })
}
// pictures: looked at first, then one after the other so that they arrive in order
const photos = ref<File[] | null>(null)
function pickImage(e: Event) {
  const el = e.target as HTMLInputElement, files = [...(el.files ?? [])]
  el.value = ''
  if (files.length && canSend.value) photos.value = files
}
async function sendPhotos(files: File[], caption: string) {
  photos.value = null
  if (!canSend.value) return
  for (const file of files.slice(0, PHOTO_MAX)) await queue('image', '', async id => post('image', id, { token: await addTelePhoto(props.base, props.id, file) }), { image: URL.createObjectURL(file) })
  if (caption) void queue('text', caption, id => post('text', id, { body: caption }))
}
function onPaste(e: ClipboardEvent) {
  const files = [...(e.clipboardData?.files ?? [])].filter(f => f.type.startsWith('image/'))
  if (files.length && canSend.value) { e.preventDefault(); photos.value = files }
}
function pickVideo(e: Event) {
  const el = e.target as HTMLInputElement, file = el.files?.[0]
  el.value = ''
  if (file && canSend.value) void queue('video', `${file.name} · ${Math.max(1, Math.round(file.size / 1048576))} MB`, async id => post('video', id, { token: await addTeleVideo(props.base, props.id, file) }))
}
const placing = ref(false)
function sendPlace(l: ChatLoc) {
  placing.value = false
  if (canSend.value) void queue('location', l.name ?? '', id => post('location', id, { lat: l.lat, lng: l.lng, name: l.name, address: l.addr }))
}
function sendCard() { plus.value = false; if (canSend.value) void queue('card', '', id => post('card', id, {})) }
// a voice message: tap the microphone, speak, tap send. left: the page went
// while the microphone was being asked for, so nothing is left recording
let rec: Recording | null = null, recTick = 0, starting = false, left = false
const recording = ref(false), recSec = ref(0), plus = ref(false)
async function startRec() {
  if (rec || starting || !canSend.value) return
  plus.value = false; starting = true
  let r: Recording | null = null
  try { r = await recordVoice() } catch (e) { acts.say(teleError(e)); return } finally { starting = false }
  if (left || rec) { r.cancel(); return }
  rec = r
  recording.value = true; recSec.value = 0
  const began = Date.now()
  recTick = window.setInterval(() => {
    recSec.value = Math.floor((Date.now() - began) / 1000)
    if (recSec.value >= riderVoiceMaxSec) void endRec(true)
  }, 250)
}
async function endRec(go: boolean) {
  const r = rec
  rec = null; clearInterval(recTick); recording.value = false
  if (!r) return
  if (!go) { r.cancel(); return }
  const sound = await r.stop(), sec = Math.max(1, Math.min(recSec.value, riderVoiceMaxSec))
  if (!sound) { acts.say(t('rc.err_REC_SHORT')); return }
  void queue('voice', '', async id => post('voice', id, { token: await addTeleVoice(props.base, props.id, sound) }), { sec })
}
async function retry(m: TeleMsg) {
  try { await retryTele(props.base, props.id, m.id); await load() } catch (e) { acts.say(teleError(e)) }
}

// ---- a message's menu: answering it, copying, translating, taking it back (HT18, HT19) ----
const real = (m: TeleMsg) => m.sender !== 'system' && !m.recalled
const recallable = (m: TeleMsg) => m.sender === 'me' && !m.recalled && Date.now() - Date.parse(m.at) < TELE_RECALL_MS
const unsent = useUnsent(), unsentWords = unsent.words
const acts = useMsgActions<TeleMsg>({
  canReact: () => false, canQuote: m => canSend.value && real(m) && m.state !== 'failed', canRecall: recallable, copyText: m => real(m) && m.kind === 'text' ? m.body : '',
  album(m) { const i = list.value.indexOf(m); return lay.value.album[i]?.length ? lay.value.album[i].map(j => list.value[j]) : [m] },
  apply: () => () => {}, react: () => Promise.resolve(),
  recall: m => recallTele(props.base, props.id, m.id).catch(e => { throw new Error(teleError(e)) }),
  recalled(m) { if (m.kind === 'text') unsent.keep(m.id, m.body); m.recalled = true; touched(); emit('changed') },
  quoted() { void nextTick(() => input.value?.focus()) },
})
const { menu, quoting, toast, press } = acts
const quoteOf = (m: TeleMsg): TeleQuote => ({ id: m.id, sender: mine(m) ? 'me' : 'them', kind: m.kind, text: m.body })
const quoteName = (q: TeleQuote) => q.sender === 'them' ? name.value : t('ix.me')
const quoteLine = (q: TeleQuote) => q.recalled ? t('ix.quote_gone') : teleLine(q.kind, q.text ?? '')
function reedit(m: TeleMsg) {
  const text = unsent.take(m.id)
  if (text) { draft.value = draft.value.trim() ? draft.value + ' ' + text : text; void nextTick(() => input.value?.focus()) }
}
const trKey = (m: TeleMsg) => 'tele' + m.id
const trOn = (m: TeleMsg) => !!m.tr && trShown(trKey(m))
function items(m: TeleMsg): MenuItem[] {
  if (m.sender !== 'them' || !m.body || m.kind === 'other' || m.kind === 'location' || !v.value?.translate) return []
  return [trOn(m) ? { key: 'tr_hide', label: t('ch.tr_hide') } : { key: 'tr', label: t('ch.tr') }]
}
const hasMenu = (m: TeleMsg) => acts.hasMenu(m) || items(m).length > 0
function pick(key: string) {
  const m = menu.value?.m
  menu.value = null
  if (!m) return
  if (key === 'tr_hide') hideTr(trKey(m), true)
  else if (key === 'tr') void translate(m)
}
async function translate(m: TeleMsg) {
  hideTr(trKey(m), false)
  if (m.tr) return
  try {
    const r = await translateTele(props.base, props.id, m.id)
    if (r.tr) m.tr = r.tr
    else acts.say(t(r.pending ? 'ch.tr_wait' : 'ch.tr_none'))
  } catch (e) { acts.say(teleError(e)) }
}

// ---- someone who found the bot: accept, ignore, block (HT10) ----
const busy = ref(false)
async function change(p: { take?: boolean; blocked?: boolean }) {
  if (busy.value || (p.blocked && !confirm(t('tele.block_q', { name: name.value })))) return
  busy.value = true
  try {
    await saveTeleChat(props.base, props.id, p)
    touched(); emit('changed')
    if (p.take === false || p.blocked) emit('left')
    else await load()
  } catch (e) { acts.say(teleError(e)) }
  busy.value = false
}

// the words not sent stay on this device
let draftTimer = 0, closed = false
watch(draft, w => { if (!props.draftKey) return; clearTimeout(draftTimer); draftTimer = window.setTimeout(() => setDraft(props.draftKey!, w), 300) })
onBeforeUnmount(() => {
  closed = true; left = true
  clearInterval(recTick); rec?.cancel(); rec = null
  if (props.draftKey) {
    clearTimeout(draftTimer)
    // what could not be sent goes back to the box
    const lost = going.filter(g => g.state === 'failed' && g.kind === 'text').map(g => g.body).join('\n')
    setDraft(props.draftKey, lost ? backIn(draft.value, lost) : draft.value)
  }
  for (const g of going) if (g.image) URL.revokeObjectURL(g.image)
})
function key(e: KeyboardEvent) {
  if (e.key === 'Escape' && quoting.value) { e.preventDefault(); quoting.value = null; return } // taken: not also the messages window's (imPop.ts)
  if (sendKey(e)) { e.preventDefault(); send() }
}
const phone = typeof window.matchMedia === 'function' && window.matchMedia('(pointer: coarse)').matches
defineExpose({ load: () => closed ? Promise.resolve() : load(), locate, change, card: sendCard, put: (words: string) => { draft.value = words; void nextTick(() => input.value?.focus()) } })
</script>

<template>
  <div class="cpane tele-pane" data-testid="tele-chat" :data-state="v?.bot_state">
    <div v-if="error && !v" class="banner bad" style="margin:12px" data-testid="tele-error">{{ error }}</div>
    <div class="ix-wrap">
      <div ref="box" class="cp-list" role="log" :aria-label="name" data-testid="tele-list" data-voices>
        <button v-if="more" type="button" class="btn link small cp-more" @click="scroll.older()">{{ t('ch.earlier') }}</button>
        <div v-if="v" class="ch-tip tele-tip" data-testid="tele-sees">{{ t(store ? 'tele.sees_store' : 'tele.sees', { bot: '@' + v.bot }) }}</div>
        <div v-if="!v && !error" class="cp-note">{{ t('loading') }}</div>
        <template v-for="(m, i) in list" :key="m.id">
          <template v-if="!lay.inAlbum[i]">
            <div v-if="lay.day[i]" class="ix-day" :data-day="lay.day[i]">{{ lay.day[i] }}</div>
            <div v-if="m.id === newId" class="ix-new" data-new data-testid="tele-new-line">{{ newCount > 1 ? t('ix.new_line', { n: newCount }) : t('ix.new_line_1') }}</div>
            <div v-if="m.kind === 'note'" class="cp-sys" data-testid="tele-note" :data-seq="m.id">{{ teleLine('note', m.type ?? '') }}</div>
            <div v-else-if="m.recalled" class="cp-sys ix-recalled" data-testid="tele-recalled" :data-mid="m.id" :data-seq="m.id">{{ t('ix.recalled_me') }}
              <button v-if="unsentWords[m.id]" type="button" class="ix-reedit" data-testid="tele-reedit" @click="reedit(m)">{{ t('ix.reedit') }}</button></div>
            <template v-else>
              <div class="cp-msg" :class="{ me: mine(m), bot: !!m.auto, cont: !lay.head[i], tail: lay.tail[i], failed: m.state === 'failed' }" data-testid="tele-msg"
                :data-mine="mine(m)" :data-kind="m.kind" :data-state="m.state" :data-auto="m.auto" :data-mid="m.id" :data-seq="seqOf(i)"
                @contextmenu="hasMenu(m) && press.menu($event, m)" @touchstart.passive="hasMenu(m) && press.start($event, m)" @touchmove.passive="press.move($event)"
                @touchend="press.end($event)" @touchcancel="press.end()">
                <div v-if="lay.album[i].length" class="cp-bub">
                  <ImageGrid :pics="album(i)" testid="tele-image" @open="n => view(list[lay.album[i][n]].id)" />
                  <MsgMeta over :at="list[lay.album[i][lay.album[i].length - 1]].at" :tick="mine(m) ? 'sent' : ''" />
                </div>
                <div v-else class="cp-bub" :class="{ 'tele-stk': m.sticker && !noFile(m) }">
                  <QuoteBlock v-if="m.reply" :name="quoteName(m.reply)" :text="quoteLine(m.reply)" :mine="mine(m)" @go="m.reply && locate(String(m.reply.id))" />
                  <span v-if="noFile(m)" class="cp-gone" data-testid="tele-file" :data-file="m.file || 'gone'">{{ fileLine(m) }}</span>
                  <button v-else-if="m.kind === 'image'" type="button" class="cp-img" data-testid="tele-image" :aria-label="t('ch.kind_image')" @click="view(m.id)">
                    <img :src="m.small || m.src" :alt="t('ch.kind_image')" @load="scroll.grew()" @error="broken.add(m.id)" /></button>
                  <VoiceBubble v-else-if="m.kind === 'voice'" :src="m.src!" :sec="m.sec ?? 0" :mine="mine(m)" @gone="broken.add(m.id)" />
                  <ChatVideoMsg v-else-if="m.kind === 'video'" :class="{ 'tele-round': m.round }" :src="m.src!" :poster="m.small" :sec="m.sec" :w="m.w" :h="m.h" testid="tele-video" @gone="broken.add(m.id)" />
                  <LocationCard v-else-if="m.kind === 'location'" :loc="spot(m)" :who="t(mine(m) ? 'lc.me' : 'tele.k_location')" :when="clock(m.at)" @open="looking = m" />
                  <span v-else-if="m.kind === 'card'">🔗 {{ t('tele.card') }}</span>
                  <span v-else-if="m.kind === 'other'" class="cp-gone">{{ otherLine(m) }}</span>
                  <span v-if="m.body && m.kind !== 'other' && m.kind !== 'location'" :class="{ 'tele-cap': m.kind !== 'text' }"><LinkText :text="m.body" /></span>
                  <small v-if="trOn(m)" class="cp-tr" data-testid="tele-tr"><i>{{ t('rc.tr') }}</i>{{ m.tr }}</small>
                  <em v-if="from(m) && !said(m)">{{ from(m) }}</em>
                  <span v-if="said(m)" class="ix-meta tele-sent" data-testid="tele-sent"><template v-if="from(m)">{{ from(m) }} · </template><template v-if="m.edited">{{ t('tele.edited') }} · </template><time>{{ clock(m.at) }}</time> · {{ t('tele.sent') }}</span>
                  <MsgMeta v-else :over="(m.kind === 'image' || m.kind === 'video') && !noFile(m) && !m.body" :at="m.at"
                    :tick="m.state === 'sending' ? 'sending' : m.state === 'failed' || m.state === 'unsure' ? 'failed' : m.state === 'sent' ? 'sent' : ''" />
                  <small v-if="m.edited && m.state !== 'sent'" class="tele-ed" data-testid="tele-edited">{{ t('tele.edited') }}</small>
                </div>
                <span v-if="hasMenu(m)" class="ix-hov">
                  <button v-if="canSend && real(m) && m.state !== 'failed'" type="button" :title="t('ix.a_reply')" :aria-label="t('ix.a_reply')" data-testid="msg-hover-reply" @click.stop="acts.quote(m)">
                    <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 14 4 9l5-5" /><path d="M4 9h10.5a5.5 5.5 0 0 1 0 11H11" /></svg></button>
                  <button type="button" :title="t('ix.a_actions')" :aria-label="t('ix.a_actions')" :aria-haspopup="true" data-testid="msg-more" @click.stop="menu = { m, all: [m], at: ($event.currentTarget as HTMLElement).getBoundingClientRect() }">
                    <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6" /></svg></button>
                </span>
              </div>
              <div v-if="m.state === 'failed' || m.state === 'unsure'" class="cp-state bad" data-testid="tele-failed" :data-why="m.why || m.state">{{ teleWhy(m, name) }}<template v-if="canSend && m.why !== 'large'">
                · <button type="button" class="tele-retry" data-testid="tele-retry" @click="retry(m)">{{ t('tele.retry') }}</button></template></div>
            </template>
          </template>
        </template>
        <template v-for="(g, n) in going" :key="g.client_id">
          <div class="cp-msg me tail" :class="{ failed: g.state === 'failed' }" data-testid="tele-going" :data-state="g.state">
            <div class="cp-bub" @click="g.state === 'failed' && deliver(g)">
              <QuoteBlock v-if="g.reply" :name="quoteName(g.reply)" :text="quoteLine(g.reply)" mine />
              <span v-if="g.image" class="cp-img"><img :src="g.image" :alt="t('ch.kind_image')" @load="scroll.grew()" /></span>
              <span v-else>{{ g.kind === 'voice' ? `${t('tele.k_voice')} ${mmss(g.sec ?? 0)}` : teleLine(g.kind, g.body) }}</span>
              <MsgMeta :over="!!g.image" :at="Date.now()" :tick="g.state" />
            </div>
          </div>
          <div v-if="g.state === 'failed'" class="cp-state bad" data-testid="tele-not-sent">{{ g.error }} · <button type="button" class="tele-retry" @click="deliver(g)">{{ t('tele.retry') }}</button> ·
            <button type="button" class="tele-retry" @click="drop(n)">{{ t('ix.drop') }}</button></div>
        </template>
      </div>
      <div v-if="scroll.floatDay.value" class="ix-day ix-float" aria-hidden="true">{{ scroll.floatDay.value }}</div>
      <JumpDown :show="!scroll.atBottom.value" :count="scroll.unseen.value" @down="scroll.toBottom(true)" />
    </div>
    <template v-if="v">
      <!-- someone who found the bot by themselves (HT10) -->
      <div v-if="v.stranger && !v.blocked" class="tele-ask" data-testid="tele-stranger">
        <p>{{ t('tele.s_tip', { name }) }}</p>
        <div><button type="button" class="btn bad" :disabled="busy" data-testid="tele-block" @click="change({ blocked: true })">{{ t('tele.s_block') }}</button>
          <button type="button" class="btn" :disabled="busy" data-testid="tele-ignore" @click="change({ take: false })">{{ t('tele.s_ignore') }}</button>
          <button type="button" class="btn primary" :disabled="busy" data-testid="tele-take" @click="change({ take: true })">{{ t('tele.s_take') }}</button></div>
      </div>
      <div v-if="v.bot_state === 'paused' && !stop" class="cp-line" data-testid="tele-paused">{{ t('tele.paused_tip') }}</div>
      <div v-if="stop" class="cp-blocked" data-testid="tele-stop">{{ stop }}
        <button v-if="v.blocked" type="button" class="btn link small" :disabled="busy" data-testid="tele-unblock" @click="change({ blocked: false })">{{ t('tele.unblock') }}</button>
        <router-link v-else-if="fixable" class="btn link small" :to="fix!" data-testid="tele-fix">{{ t('tele.fix') }}</router-link></div>
      <template v-else>
        <slot name="above" />
        <div v-if="plus" class="cp-plus" data-testid="tele-plus-panel">
          <label v-if="v.video"><i><svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="6" width="12.5" height="12" rx="2.5" /><path d="m15.5 10.5 5-3v9l-5-3z" /></svg></i>{{ t('rc.video') }}
            <input type="file" accept="video/*,.mov,.mkv,.m4v" hidden data-testid="tele-video-file" @change="plus = false; pickVideo($event)" /></label>
          <button type="button" data-testid="tele-loc" @click="plus = false; placing = true"><i><svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 21c-4-5-7-8.2-7-11.5a7 7 0 0 1 14 0C19 12.8 16 16 12 21z" /><circle cx="12" cy="9.5" r="2.5" /></svg></i>{{ t('lc.tool') }}</button>
          <button v-if="store" type="button" :title="t('tele.store_link_h')" data-testid="tele-store-link" @click="sendCard"><i><svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M4 10v10h16V10M3 10l2-6h14l2 6zM9.5 20v-5h5v5" /></svg></i>{{ t('tele.store_link') }}</button>
        </div>
        <div v-if="recording" class="cp-box cp-rec" data-testid="tele-recording">
          <button type="button" class="btn" data-testid="tele-rec-cancel" @click="endRec(false)">{{ t('rc.cancel') }}</button>
          <span class="cp-rec-time"><i></i>{{ t('rc.rec', { t: mmss(recSec) }) }}<small>{{ t('rc.rec_hint') }}</small></span>
          <button type="button" class="btn primary" data-testid="tele-rec-send" @click="endRec(true)">{{ t('ch.send') }}</button>
        </div>
        <QuoteBlock v-if="quoting && !recording" bar :name="quoteName(quoteOf(quoting))" :text="quoteLine(quoteOf(quoting))" @close="quoting = null" />
        <form v-if="!recording" class="cp-box ix-box" @submit.prevent="send">
          <div class="ix-pill">
            <textarea ref="input" v-model="draft" rows="1" maxlength="2000" :placeholder="t(store ? 'tele.input_store' : 'tele.input')" data-testid="tele-input" @keydown="key" @paste="onPaste" @focus="plus = false"></textarea>
            <label class="cp-tool" :title="t('ch.pic')" :aria-label="t('ch.pic')">
              <input type="file" accept="image/*" multiple hidden data-testid="tele-file-in" @change="pickImage" />
              <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="5" width="18" height="14" rx="2.5" /><circle cx="8.5" cy="10" r="1.6" /><path d="m4 17 5-4.5 4 3.5 3-2.5 4 3.5" /></svg></label>
            <label v-if="phone" class="cp-tool" :title="t('ix.camera')" :aria-label="t('ix.camera')">
              <input type="file" accept="image/*" capture="environment" hidden @change="pickImage" />
              <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M4 8h3l1.5-2.5h7L17 8h3v11H4z" /><circle cx="12" cy="13" r="3.5" /></svg></label>
            <button type="button" class="cp-tool" :class="{ on: plus }" :title="t('tele.more')" :aria-label="t('tele.more')" :aria-expanded="plus" data-testid="tele-plus" @click="plus = !plus">
              <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><circle cx="12" cy="12" r="8.5" /><path d="M12 8.5v7M8.500 12h7" /></svg></button>
          </div>
          <button v-if="!draft.trim() && v.voice && canRecord()" type="button" class="ix-send" :title="t('rc.voice')" :aria-label="t('rc.voice')" data-testid="tele-mic" @click="startRec">
            <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><rect x="9" y="3" width="6" height="11" rx="3" /><path d="M5.5 11a6.5 6.5 0 0 0 13 0M12 17.5V21" /></svg></button>
          <button v-else class="ix-send" :disabled="!draft.trim()" :aria-label="t('ch.send')" :title="t('ch.send')" data-testid="tele-send">
            <svg class="rtl-flip" viewBox="0 0 24 24" width="22" height="22" fill="currentColor"><path d="M3.4 20.4 21 12 3.4 3.6 3.4 10l12.6 2-12.600 2z" /></svg></button>
        </form>
      </template>
    </template>
    <LocationPick v-if="placing" privacy="tele.loc_privacy" @send="sendPlace" @close="placing = false" />
    <LocationView v-if="looking && spot(looking)" :loc="spot(looking)!" :title="looking.place?.name || t('tele.k_location')" :when="t('lc.at', { t: clock(looking.at) })" mode="walking" @close="looking = null" />
    <PhotoSend v-if="photos" :files="photos" :to="name" @close="photos = null" @send="sendPhotos" />
    <MediaViewer v-if="picAt >= 0 && pics.length" :pics="pics" :start="picAt" :title="name" @close="picAt = -1" @locate="locate" />
    <MsgMenu v-if="menu" :anchor="menu.at" :reply="canSend && real(menu.m) && menu.m.state !== 'failed'" :copy="real(menu.m) && menu.m.kind === 'text'" :recall="menu.all.some(recallable)" :items="items(menu.m)"
      @reply="menu && acts.quote(menu.m)" @copy="menu && acts.copy(menu.m)" @recall="menu && acts.recall(menu.all)" @pick="pick" @close="menu = null" />
    <div v-if="toast" class="ix-toast" role="status" data-testid="tele-toast">{{ toast }}</div>
  </div>
</template>

<style>
.tele-pane .ch-tip { align-self: center; flex: none; background: rgba(239, 228, 210, .9); color: #6b5a4c; font-size: 12px; border-radius: 10px; padding: 6px 12px; max-width: 92%; text-align: center; }
.tele-pane .tele-sent { float: none; display: block; top: 0; margin: 6px 0 0; text-align: end; white-space: normal; line-height: 1.35; }
.tele-ed { float: inline-end; font-size: 11px; line-height: 1; margin: 8px 4px -5px 8px; opacity: .7; }
.tele-cap { display: inline-block; vertical-align: top; padding: 6px 8px 4px; }
.cp-bub > .tele-cap ~ .ix-meta:not(.tele-sent) { top: 0; margin: 12px 8px 6px 4px; }
/* on white, whoever sent it */
.tele-pane .cp-bub:has(.lcard) .tele-sent { color: #85766a !important; margin: 4px 8px 5px; }
.cp-bub:has(.cp-img) .tele-cap, .cp-bub:has(.cvm) .tele-cap { color: var(--ink); }
.cp-bub.tele-stk { background: none !important; box-shadow: none; }
.cp-bub.tele-stk .cp-img img { max-width: 150px; }
.tele-round { border-radius: 50%; overflow: hidden; }
.tele-retry { border: 0; background: none; padding: 0; font: inherit; color: inherit; cursor: pointer; text-decoration: underline; text-underline-offset: 2px; }
.tele-pane .cp-state { max-width: 82%; text-align: end; }
.tele-ask { flex: none; background: #fffaf2; border-top: 1px solid var(--line, #eee); padding: 10px 14px; display: grid; gap: 8px; }
.tele-ask p { margin: 0; text-align: center; font-size: 13px; color: #6b5a4c; line-height: 1.5; }
.tele-ask div { display: grid; grid-template-columns: repeat(3, 1fr); gap: 8px; }
.tele-ask .btn { border-radius: 999px; }
.tele-ask .btn.bad { color: var(--bad, #b42318); }
.cp-plus > label { display: flex; flex-direction: column; align-items: center; gap: 6px; font-size: 12px; color: #4b4f56; cursor: pointer; min-width: 0; text-align: center; }
.cp-plus > label i { width: 52px; height: 52px; border-radius: 14px; background: #f5efe6; color: var(--brand, #a02c20); display: grid; place-items: center; }
</style>
