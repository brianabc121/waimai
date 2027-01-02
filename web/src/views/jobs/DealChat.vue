<script setup lang="ts">
// The conversation of an application (docs/SECONDHAND_JOBS_DESIGN.md §6.4,
// §7.5, §8.4), from either side: words, the interview card, the request for
// a phone number, the platform's warnings. A link is never sent; a contact
// goes with a warning to the other side. Each message of the other side can
// be reported. Videos go as in the other chats (docs/CHAT_VIDEO_DESIGN.md
// 第 2 批): one sent before the reader ever wrote comes covered.
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { has, intlTag, locale, t } from '../../i18n'
import {
  DEAL_REPORT_REASONS, blockDeal, dealReactsSeen, dealReceipt, jobError, reactDeal, readDeal, recallDeal, reportDeal, riskText, sendDeal, timeText,
  type DealMessage, type DealQuote, type DealSide, type DealView, type Interview,
} from '../../jobs'
import { googleMapsLink } from '../../maps'
import { clientId } from '../../riderChat'
import JobReport from './JobReport.vue'
import MsgMeta from '../im/MsgMeta.vue'
import JumpDown from '../im/JumpDown.vue'
import PresenceText from '../im/PresenceText.vue'
import MediaViewer, { type ViewPic } from '../im/MediaViewer.vue'
import ConvFindBar from '../im/ConvFindBar.vue'
import { dayLabel, layout } from '../../im/msgs'
import { useChatScroll } from '../../im/scroll'
import { backIn } from '../../im/afterSend'
import { draftOf, setDraft, touched } from '../../im/local'
import { heard, pinger, typingAt, typingOf, typingText } from '../../im/typing'
import '../im/im.css'
import { chatMediaUrl, reactsOf } from '../../chat'
import { useChatVideos } from '../../video/useChatVideos'
import ChatVideoBubble from '../../video/ChatVideoBubble.vue'
import ChatVideoMsg from '../../video/ChatVideoMsg.vue'
import ChatVideoPick from '../../video/ChatVideoPick.vue'
import { RECALL_MS, quoteText } from '../../im/press'
import { sideReacts, useMsgActions, useUnsent } from '../../im/actions'
import MsgMenu from '../im/MsgMenu.vue'
import { useSeen } from '../../im/seen'
import { later, useReactsNew } from '../../im/reactsNew'
import { receiptLine } from '../../im/receipt'
import QuoteBlock from '../im/MsgQuote.vue'
import MsgReacts from '../im/MsgReacts.vue'
import { sendKey } from '../../im/prefs'
import { viewingEvent, type ViewingDo } from '../../homesNav'
import '../../market' // the words of a meeting and its place
import { lazyPart } from '../../lazyPart'

// a request to pay an order, in a private chat of two friends (docs/PAY_FOR_ME_DESIGN.md §5)
const PayAskCard = lazyPart(() => import('../payfor/PayAskCard.vue'), 'card')

const props = defineProps<{
  deal: DealView; side: 'customer' | 'store'; at: DealSide
  // the customer's: the application's interview and whether the phone was given
  interview?: Interview | null; status?: string; phoneSent?: boolean; storeName?: string
  draftKey?: string // the customer's: where the words not sent are kept on this device
  unread?: number // the other side's messages not read when it opened: the line over them
  typingKey?: string // where "正在输入…" of the other side is heard: deal:<thread>, job:<application>
  // a person posted the job (docs/OPEN_HIRING_DESIGN.md §7.4, §8): their words
  // for the poster, the interview's three places, "想先在见面点见"
  person?: boolean
  // a private chat of two group mates (dm.ts): locked, the box is closed for a
  // reason its page says; errorOf, its own words for what the server refuses
  locked?: boolean; errorOf?: (e: unknown) => string
  title?: string // who a video goes to, for the pill on other pages
  asking?: boolean // a stranger's, not taken yet: the page has the buttons to block or take them
}>()
const emit = defineEmits<{ changed: []; interview: [reply: 'ok' | 'change' | 'meet', note: string]; phone: []; meet: [id: number, ok: boolean]
  // a home's visit (docs/HOMES_DESIGN.md FY35): the page answers it as its
  // side, and says so once it is through: the box and its words stay till then
  viewing: [id: number, what: ViewingDo, at: string, note: string, done?: () => void] }>()

const body = ref(''), busy = ref(false), error = ref(''), note = ref('')
const reporting = ref<number | null>(null)
const changeNote = ref(''), askingChange = ref(false)
const list = ref<HTMLElement | null>(null)

const writable = computed(() => props.deal.open && !props.deal.blocked && !props.deal.blocked_me && !props.locked)
const errText = (e: unknown) => props.errorOf ? props.errorOf(e) : jobError(e)
const lastInterview = computed(() => [...props.deal.messages].reverse().find(m => m.kind === 'interview')?.id ?? 0)
const say = (s: string) => { note.value = s; window.setTimeout(() => { note.value = '' }, 3200) }
const hhmm = (iso: string) => new Date(iso).toLocaleTimeString(intlTag(), { hour: '2-digit', minute: '2-digit' })
const dayOf = (iso: string) => new Date(iso).toLocaleDateString(intlTag(), { month: 'short', day: 'numeric' })
// the days and the runs of one sender (docs/IM_UX_DESIGN.md §6.3)
const lay = computed(() => layout(props.deal.messages, m => Date.parse(m.at), m => m.sender === 'system' || !['text', 'phone', 'photo', 'video'].includes(m.kind) ? '' : m.mine ? 'me' : 'them'))
const tick = (m: { mine: boolean; id: number }) => m.mine ? (m.id <= props.deal.other_read_id ? 'read' : 'sent') : ''
// the first new message when it opened (§6.4)
const newId = ref(0)
// a listing's photos full screen
const picAt = ref(-1)
const pics = computed<ViewPic[]>(() => props.deal.messages.filter(m => m.kind === 'photo' && m.data?.url).map(m => ({ key: String(m.id), src: String(m.data.url), at: m.at })))
// a listing's conversation says who did what (both sides are people)
const who = (m: { sender: string; mine: boolean }) => (props.deal.kind === 'listing' || props.deal.kind === 'house') && m.sender !== 'system'
  ? (m.mine ? t('dl.you') : t('dl.them')) + (/^(zh|ja)/.test(locale.value) ? '' : ' ') : ''
// a text of a person's job, where it says "the store" otherwise
const pt = (key: string, args: Record<string, string | number> = {}) => t(props.person && has(key + '_p') ? key + '_p' : key, args)
const replied = (r: string) => r === 'ok' ? t('dl.iv.replied_ok') : r === 'meet' ? t('dl.iv.replied_meet') : pt('dl.iv.replied_change')
// the place of an interview: a person's at the place of work, a place to meet or a public place
const placeLine = (d: Record<string, any>) => d.place && d.place !== 'work' ? [t('dl.iv.place.' + d.place), d.name, d.address].filter(Boolean).join(' · ') : d.address
const lastMeet = computed(() => [...props.deal.messages].reverse().find(m => m.kind === 'meet')?.id ?? 0)
// a home's visit (FY35): the lister confirms, offers another time or says no;
// the visitor takes the time offered; either calls it off, a confirmed one
// with a reason
const lister = computed(() => props.side === 'store' || props.deal.me === 'other')
const vAct = ref<{ id: number; what: 'offer' | 'cancel'; at: string; note: string } | null>(null)
function viewAsk(id: number, what: 'offer' | 'cancel') {
  const d = new Date(Date.now() + 24 * 3600000)
  d.setMinutes(0, 0, 0)
  const pad = (n: number) => String(n).padStart(2, '0')
  vAct.value = { id, what, note: '', at: `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:00` }
}
function viewSend(state: string) {
  const a = vAct.value
  if (!a || a.what === 'offer' && !a.at || a.what === 'cancel' && state === 'confirmed' && !a.note.trim()) return
  emit('viewing', a.id, a.what, a.what === 'offer' ? new Date(a.at).toISOString() : '', a.note.trim(), () => { if (vAct.value === a) vAct.value = null })
}
const evText = (m: DealMessage) => String(m.data.event).startsWith('viewing_') ? viewingEvent(m.data) : pt('dl.ev.' + m.data.event, { title: m.data.title ?? '' })

async function send() {
  const text = body.value.trim()
  if (!text || busy.value) return
  busy.value = true; error.value = ''
  // the words and the message they answer (§6.7) leave the box now: what is
  // typed or picked while they go is the next message's (im/afterSend.ts)
  const sent = body.value, quoted = quoting.value, key = props.draftKey
  body.value = ''; quoting.value = null
  try {
    ping.reset()
    const r = await sendDeal(props.at, text, clientId(), locale.value, quoted?.id ?? 0)
    if (r.tips?.length) say(t('dl.tip_sent', { tips: r.tips.map(riskText).join(' ') }))
    emit('changed'); touched()
  } catch (e) {
    if (closed) { if (key) setDraft(key, backIn(draftOf(key), sent)) } else body.value = backIn(body.value, sent)
    quoting.value ??= quoted
    error.value = errText(e); if (props.errorOf) emit('changed')
  }
  busy.value = false
}
async function block() {
  if (!props.deal.blocked && !confirm(t('dl.block_confirm'))) return
  try { await blockDeal(props.at, !props.deal.blocked); emit('changed') } catch (e) { error.value = errText(e) }
}
function changeTime() { emit('interview', 'change', changeNote.value.trim()); askingChange.value = false; changeNote.value = '' }

// how the list scrolls: new messages count on the "↓" button while reading above
const scroll = useChatScroll(list)
// what was read: the last message on screen, while the page is in front (docs/READ_RECEIPT_DESIGN.md §4)
const seenCtl = useSeen(list, to => readDeal(props.at, to).then(touched))
function markRead() { seenCtl.check() }
// the other side's reactions to my messages not seen yet: the "❤" button (docs/READ_RECEIPT_DESIGN.md §9)
const newIn = (m: DealMessage) => m.mine && !!m.reacts?.some(r => r.n && r.w !== me.value)
const newReacts = computed(() => props.deal.messages.filter(newIn).length)
const tellSeen = later(keys => dealReactsSeen(props.at, keys.map(Number)))
const rx = useReactsNew(list, keys => {
  for (const m of props.deal.messages) if (keys.includes(String(m.id))) m.reacts = m.reacts?.map(r => ({ ...r, n: false }))
  tellSeen(keys)
})
// "正在输入…" both ways (docs/IM_UX_DESIGN.md §6.14)
const theyType = typingOf(() => props.typingKey)
const ping = pinger(() => typingAt(props.at.base)())
function typed() { if (writable.value && props.typingKey) ping(body.value) }
// By the last message's id, not how many there are: the server sends the
// newest 200, so a long conversation stays at 200 while new ones come (F11b-5).
const lastId = () => { const ms = props.deal.messages; return ms.length ? ms[ms.length - 1].id : 0 }
watch(lastId, (id, was) => {
  if (!id) return
  const fresh = props.deal.messages.filter(m => m.id > (was ?? 0))
  if (fresh.some(m => !m.mine && m.sender !== 'system')) heard(props.typingKey)
  scroll.arrived(!fresh.some(m => !m.mine && m.sender !== 'system'), fresh.filter(m => !m.mine).length)
  markRead()
})
// searching this conversation (§6.17): the customer's, from the header or
// from a message found in the inbox (?find=)
const route = useRoute()
const searching = ref(route.query.search === '1')
const findIn = computed(() => {
  const m = /^(deal|job|dm|yp|ops):(\d+)$/.exec(props.typingKey ?? '')
  return m && props.side === 'customer' ? { kind: m[1], id: Number(m[2]) } : null
})
function locate(id: string) {
  if (!scroll.reveal(`[data-mid='${id}']`, true)) say(t('ix.find_gone'))
}
watch(() => route.query.find, f => { if (typeof f === 'string' && f) void nextTick(() => locate(f)) })
onMounted(() => {
  const n = props.unread ?? 0, theirs = props.deal.messages.filter(m => !m.mine && m.sender !== 'system')
  newId.value = n > 0 ? theirs[Math.max(0, theirs.length - n)]?.id ?? 0 : 0
  const f = route.query.find
  if (typeof f === 'string' && f) void nextTick(() => locate(f))
  else scroll.openAt(newId.value ? '[data-new]' : undefined)
  markRead()
  if (props.draftKey && !body.value) body.value = draftOf(props.draftKey)
})
// the words not sent stay on this device (§6.5)
let draftTimer = 0
watch(body, v => { if (!props.draftKey) return; clearTimeout(draftTimer); draftTimer = window.setTimeout(() => setDraft(props.draftKey!, v), 300) })
let closed = false
onBeforeUnmount(() => { closed = true; if (props.draftKey) { clearTimeout(draftTimer); setDraft(props.draftKey, body.value) } })

// ---- a message's menu, quoting, reactions and recalling (docs/IM_UX_DESIGN.md §6.6–§6.9) ----
// words and photos; the cards and the platform's lines have their own buttons
const me = computed(() => props.deal.me ?? (props.side === 'store' ? 'other' : 'customer'))
const plain = (m: DealMessage) => m.sender !== 'system' && !m.removed && !m.recalled && (m.kind === 'text' || m.kind === 'photo' || m.kind === 'video')
const actsOn = (m: DealMessage) => writable.value && plain(m)
const recallable = (m: DealMessage) => plain(m) && m.mine && Date.now() - Date.parse(m.at) < RECALL_MS
// one of the ready questions about a job (先问一句) is said in the reader's language
const wordsOf = (m: DealMessage) => typeof m.data?.ask === 'string' ? t('jb.q.' + m.data.ask) : m.body
const copyOf = (m: DealMessage) => plain(m) && m.kind === 'text' ? wordsOf(m) : ''
const input = ref<HTMLTextAreaElement | null>(null)
const unsent = useUnsent(), unsentWords = unsent.words
const acts = useMsgActions<DealMessage>({
  canReact: actsOn, canQuote: actsOn, canRecall: recallable, copyText: copyOf,
  apply(m, emoji) { const was = m.reacts; m.reacts = sideReacts(was, me.value, emoji); return () => { m.reacts = was } },
  react: (m, emoji) => reactDeal(props.at, m.id, emoji),
  recall: m => recallDeal(props.at, m.id),
  recalled(m) { if (m.kind === 'text') unsent.keep(m.id, m.body); m.recalled = true; m.reacts = undefined; emit('changed'); touched() },
  quoted() { void nextTick(() => input.value?.focus()) },
})
const { menu: msgMenu, quoting, toast, press } = acts

// ---- videos (docs/CHAT_VIDEO_DESIGN.md 第 2 批) ----
const videos = useChatVideos({
  base: () => props.at.base,
  title: () => props.title || t('dl.them'),
  ping: () => props.typingKey ? () => typingAt(props.at.base)('video') : undefined,
  reply: () => quoting.value ? String(quoting.value.id) : '',
  answered: id => { if (String(quoting.value?.id) === id) quoting.value = null },
  blocked: () => !writable.value,
  say,
  on: () => !!props.deal.video,
})
const videoIn = videos.input
// past the days a video is kept: its file is gone
const gone = reactive(new Set<number>())
const videoSrc = (m: DealMessage) => typeof m.data?.token === 'string' ? chatMediaUrl(m.data.token) : ''
// the grey line on top of the menu: when one's own message was read, and at
// a store who of them read the other side's (docs/READ_RECEIPT_DESIGN.md §5.2)
const menuNote = ref('')
watch(() => msgMenu.value?.m, async m => {
  menuNote.value = ''
  if (!m || m.sender === 'system' || m.recalled || m.removed || (!m.mine && (props.side !== 'store' || props.person))) return
  menuNote.value = t('rcp.loading')
  try { const r = await dealReceipt(props.at, m.id); if (msgMenu.value?.m === m) menuNote.value = receiptLine(r) }
  catch { if (msgMenu.value?.m === m) menuNote.value = '' }
})
const quoteOf = (m: DealMessage): DealQuote => ({ id: m.id, sender: m.sender, kind: m.kind, text: wordsOf(m) })
const quoteName = (q: DealQuote) => q.sender === me.value ? t('ix.me') : props.side === 'customer' && props.storeName ? props.storeName : t('ix.them')
const quoteLine = (q: DealQuote) => quoteText(q.kind, q.text ?? '', q.recalled)
const myEmoji = (m: DealMessage) => m.reacts?.find(r => r.w === me.value)?.e ?? ''
function goQuote(q: DealQuote) { locate(String(q.id)) }
function reedit(m: DealMessage) {
  const text = unsent.take(m.id)
  if (text) { body.value = body.value.trim() ? body.value + ' ' + text : text; void nextTick(() => input.value?.focus()) }
}
function key(e: KeyboardEvent) {
  if (e.key === 'Escape' && quoting.value) { e.preventDefault(); quoting.value = null; return } // taken: not also the messages window's (imPop.ts)
  if (sendKey(e)) { e.preventDefault(); send() }
}
</script>

<template>
  <div class="deal" data-testid="deal">
    <div class="dhead small">
      <span v-if="!deal.open" class="muted">{{ t('dl.closed') }}</span>
      <span v-else-if="theyType" class="ix-typing" data-testid="deal-typing">{{ typingText(theyType, side === 'store') }}</span>
      <span v-else-if="deal.presence || deal.closes_at" class="muted"><PresenceText :p="deal.presence" /><template v-if="deal.presence && deal.closes_at"> · </template><template v-if="deal.closes_at">{{ t('dl.closes', { day: dayOf(deal.closes_at) }) }}</template></span>
      <span v-else></span>
      <span class="dtools">
        <button v-if="findIn" type="button" class="btn link small" data-testid="chat-find" :aria-label="t('ix.find_in')" :title="t('ix.find_in')" @click="searching = !searching">
          <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="11" cy="11" r="7" /><path d="m20 20-3.5-3.5" /></svg></button>
        <button v-if="!asking" type="button" class="btn link small" data-testid="deal-block" @click="block">{{ deal.blocked ? t('dl.unblock') : t('dl.block') }}</button>
      </span>
    </div>
    <ConvFindBar v-if="searching && findIn" :kind="findIn.kind" :id="findIn.id" @go="locate" @close="searching = false" />
    <div class="ix-wrap dwrap">
    <div ref="list" class="msgs" role="log" data-testid="deal-messages">
      <template v-for="(m, i) in deal.messages" :key="m.id">
        <div v-if="lay.day[i]" class="ix-day" :data-day="lay.day[i]">{{ lay.day[i] }}</div>
        <div v-if="m.id === newId" class="ix-new" data-new data-testid="deal-new-line">{{ t('ix.new_line_1') }}</div>
        <!-- what happened: centred -->
        <div v-if="m.kind === 'event'" class="ev" data-testid="deal-event" :data-event="m.data.event" :data-seq="m.id">
          {{ who(m) }}{{ evText(m) }}<template v-if="m.body"> · {{ m.body }}</template></div>
        <!-- the platform's warning, to one side -->
        <div v-else-if="m.kind === 'tip'" class="tip" data-testid="deal-tip" :data-seq="m.id">
          <b>⚠ {{ t('dl.tip') }}</b><p v-for="tg in m.data.tags ?? []" :key="tg">{{ riskText(tg) }}</p></div>
        <!-- the interview card -->
        <div v-else-if="m.kind === 'interview'" class="row" :class="{ mine: m.mine }" :data-seq="m.id">
          <div class="ivc" data-testid="deal-interview">
            <b>📅 {{ t('dl.iv.title') }}</b>
            <p><span>{{ t('dl.iv.at') }}</span>{{ timeText(m.data.at) }}</p>
            <p data-testid="deal-iv-place" :data-place="m.data.place || 'work'"><span>{{ t('dl.iv.where') }}</span><em class="pl">{{ placeLine(m.data) }}
              <a v-if="m.data.lat != null && m.data.lng != null" :href="googleMapsLink(m.data.lat, m.data.lng)" target="_blank" rel="noopener">{{ t('dl.iv.nav') }}</a></em></p>
            <p v-if="m.data.who"><span>{{ t('dl.iv.who') }}</span>{{ m.data.who }}</p>
            <p v-if="m.data.bring"><span>{{ t('dl.iv.bring') }}</span>{{ m.data.bring }}</p>
            <small class="muted">{{ t(person ? 'dl.iv.note_p' : 'dl.iv.note') }}</small>
            <template v-if="side === 'customer' && m.id === lastInterview && status === 'interview'">
              <div v-if="interview?.reply" class="done small" data-testid="iv-replied" :data-reply="interview.reply">{{ replied(interview.reply) }}</div>
              <div v-else-if="askingChange" class="chg">
                <input v-model="changeNote" maxlength="100" :placeholder="t('dl.iv.change_ph')" data-testid="iv-change-note" />
                <button type="button" class="btn small" data-testid="iv-change-send" @click="changeTime">{{ t('dl.send') }}</button>
              </div>
              <div v-else class="acts">
                <button type="button" class="btn small" data-testid="iv-change" @click="askingChange = true">{{ t('dl.iv.change') }}</button>
                <button v-if="person && m.data.place !== 'meet'" type="button" class="btn small" data-testid="iv-meet" @click="emit('interview', 'meet', '')">{{ t('dl.iv.meet') }}</button>
                <button type="button" class="btn primary small" data-testid="iv-ok" @click="emit('interview', 'ok', '')">{{ t('dl.iv.ok') }}</button>
              </div>
            </template>
            <small v-if="m.by" class="by">{{ m.by }} · {{ hhmm(m.at) }}</small>
          </div>
        </div>
        <!-- the card to meet, of a listing (§6.4) -->
        <div v-else-if="m.kind === 'meet'" class="row" :class="{ mine: m.mine }" :data-seq="m.id">
          <div class="ivc meet" data-testid="deal-meet" :data-state="m.data.state">
            <b class="mh">📅 {{ t('xz.m.title') }}</b>
            <p><span>{{ t('xz.m.at') }}</span>{{ timeText(m.data.at) }}</p>
            <p><span>{{ t('xz.m.place') }}</span>{{ m.data.place }}</p>
            <p v-if="m.data.spot" class="spot" data-testid="deal-meet-spot"><span>🏪</span><span class="sp">{{ t('xz.spot.is') }} · {{ m.data.spot.address }}
              <a :href="googleMapsLink(m.data.spot.lat, m.data.spot.lng)" target="_blank" rel="noopener">{{ t('xz.spot.map') }}</a></span></p>
            <small v-if="m.data.state === 'ok'" class="done">✓ {{ t('xz.m.state_ok') }}</small>
            <small v-else-if="m.data.state === 'no'" class="muted">{{ t('xz.m.state_no') }}</small>
            <small v-else-if="m.data.state === 'replaced' || m.id !== lastMeet" class="muted">{{ t('xz.m.state_replaced') }}</small>
            <div v-else-if="!m.mine && writable" class="acts">
              <button type="button" class="btn small" data-testid="meet-no" @click="emit('meet', m.id, false)">{{ t('xz.m.no') }}</button>
              <button type="button" class="btn primary small" data-testid="meet-ok" @click="emit('meet', m.id, true)">{{ t('xz.m.ok') }}</button>
            </div>
            <small v-else class="muted">{{ t('xz.m.asked') }}</small>
            <small class="muted">{{ t('xz.m.note') }}</small>
          </div>
        </div>
        <!-- a home's visit (docs/HOMES_DESIGN.md FY35) -->
        <div v-else-if="m.kind === 'viewing'" class="row" :class="{ mine: m.mine }" :data-seq="m.id">
          <div class="ivc meet view" data-testid="deal-viewing" :data-state="m.data.state" :data-id="m.data.id">
            <b class="mh">🏠 {{ t('fy.vc.title') }}</b>
            <p><span>{{ t('fy.vc.at') }}</span>{{ timeText(m.data.at) }}</p>
            <p><span>{{ t('fy.vc.people') }}</span>{{ t('fy.vc.n', { n: m.data.people ?? 1 }) }}</p>
            <p v-if="m.body"><span>{{ t('fy.vc.note') }}</span><em class="pl">{{ m.body }}</em></p>
            <small class="st" :class="m.data.state" data-testid="deal-viewing-state">{{ t('fy.vc.st.' + m.data.state) }}</small>
            <template v-if="writable && ['asked', 'offered', 'confirmed'].includes(m.data.state)">
              <div v-if="vAct && vAct.id === m.data.id" class="chg col">
                <input v-if="vAct.what === 'offer'" v-model="vAct.at" type="datetime-local" data-testid="viewing-offer-at" />
                <input v-else v-model="vAct.note" maxlength="100" :placeholder="t(m.data.state === 'confirmed' ? 'fy.vc.why' : 'fy.vc.why_opt')" data-testid="viewing-cancel-note" />
                <div class="acts">
                  <button type="button" class="btn small" @click="vAct = null">{{ t('fy.vc.back') }}</button>
                  <button type="button" class="btn primary small" data-testid="viewing-act-send" @click="viewSend(m.data.state)">{{ t(vAct.what === 'offer' ? 'fy.vc.offer_send' : 'fy.vc.cancel_send') }}</button>
                </div>
              </div>
              <div v-else-if="lister && m.data.state === 'asked'" class="acts">
                <button type="button" class="btn small" data-testid="viewing-decline" @click="emit('viewing', m.data.id, 'decline', '', '')">{{ t('fy.vc.decline') }}</button>
                <button type="button" class="btn small" data-testid="viewing-offer" @click="viewAsk(m.data.id, 'offer')">{{ t('fy.vc.offer') }}</button>
                <button type="button" class="btn primary small" data-testid="viewing-confirm" @click="emit('viewing', m.data.id, 'confirm', '', '')">{{ t('fy.vc.confirm') }}</button>
              </div>
              <div v-else-if="!lister && m.data.state === 'offered'" class="acts">
                <button type="button" class="btn small" data-testid="viewing-cancel" @click="viewAsk(m.data.id, 'cancel')">{{ t('fy.vc.cancel') }}</button>
                <button type="button" class="btn primary small" data-testid="viewing-accept" @click="emit('viewing', m.data.id, 'accept', '', '')">{{ t('fy.vc.accept') }}</button>
              </div>
              <!-- its time gone by, there is nothing to call off -->
              <div v-else-if="m.data.state !== 'confirmed' || Date.parse(m.data.at) > Date.now()" class="acts">
                <button type="button" class="btn small" data-testid="viewing-cancel" @click="viewAsk(m.data.id, 'cancel')">{{ t('fy.vc.cancel') }}</button>
              </div>
            </template>
            <small class="muted">{{ t(m.data.state === 'confirmed' ? 'fy.vc.note_ok' : 'fy.vc.note_ask') }}</small>
          </div>
        </div>
        <!-- a friend asked to pay an order; once paid, a grey line says by whom -->
        <div v-else-if="m.kind === 'payask' && m.sender === 'system'" class="ev" data-testid="deal-pay-said" :data-seq="m.id"><PayAskCard :c="m.data as any" said /></div>
        <div v-else-if="m.kind === 'payask'" class="row" :class="{ mine: m.mine }" data-testid="deal-pay" :data-mine="m.mine" :data-mid="m.id" :data-seq="m.id">
          <PayAskCard :c="m.data as any" @changed="emit('changed')" /></div>
        <!-- the store asks for the phone number -->
        <div v-else-if="m.kind === 'phone_ask'" class="ev ask" data-testid="deal-phone-ask" :data-seq="m.id">
          <template v-if="side === 'customer'">{{ pt('dl.phone_ask') }}
            <button v-if="!phoneSent" type="button" class="btn primary small" data-testid="deal-give-phone" @click="emit('phone')">{{ t('dl.phone_give') }}</button>
            <span v-else class="muted"> · {{ pt('dl.phone_given') }}</span></template>
          <template v-else>{{ t('dl.phone_ask_store') }}</template>
        </div>
        <div v-else-if="m.kind === 'hired' || m.kind === 'rejected'" class="ev big" :data-testid="'deal-' + m.kind" :data-seq="m.id">
          {{ side !== 'customer' ? t('dl.' + m.kind + '_store') : m.kind === 'hired' && m.data?.person ? t('dl.hired_p') : t('dl.' + m.kind) }}
          <!-- a person's live-in job: the law of the country (§8) -->
          <small v-if="m.kind === 'hired' && m.data?.live_in" class="law" data-testid="deal-hired-law">{{ has('dl.hired_live_in_' + m.data.country) ? t('dl.hired_live_in_' + m.data.country) : t('dl.hired_live_in') }}</small></div>
        <!-- a recalled message: a line, with the words back to the box for its sender (§6.9) -->
        <div v-else-if="m.recalled" class="ev ix-recalled" data-testid="deal-recalled" :data-mid="m.id" :data-mine="m.mine" :data-seq="m.id">
          {{ t(m.mine ? 'ix.recalled_me' : 'ix.recalled_them') }}
          <button v-if="unsentWords[m.id]" type="button" class="ix-reedit" data-testid="deal-reedit" @click="reedit(m)">{{ t('ix.reedit') }}</button>
        </div>
        <!-- words, and the phone number -->
        <template v-else>
        <div class="row" :class="{ mine: m.mine, cont: !lay.head[i] }" data-testid="deal-msg" :data-mine="m.mine" :data-mid="m.id" :data-seq="m.id"
          :data-react-new="newIn(m) ? m.id : null"
          @contextmenu="acts.hasMenu(m) && press.menu($event, m)" @touchstart.passive="acts.hasMenu(m) && press.start($event, m)" @touchmove.passive="press.move($event)"
          @touchend="press.end($event)" @touchcancel="press.end()">
          <div class="bub" :class="{ gone: m.removed, tail: lay.tail[i] }">
            <template v-if="m.removed">{{ t('dl.removed') }}</template>
            <template v-else-if="m.kind === 'phone'">📞 {{ t('dl.phone', { phone: m.data.phone }) }}</template>
            <button v-else-if="m.kind === 'photo'" type="button" class="pic" data-testid="deal-photo" @click="picAt = pics.findIndex(p => p.key === String(m.id))"><img v-small.asis :src="m.data.url" alt="" /></button>
            <template v-else-if="m.kind === 'video'">
              <QuoteBlock v-if="m.reply" :name="quoteName(m.reply)" :text="quoteLine(m.reply)" :mine="m.mine" @go="m.reply && goQuote(m.reply)" />
              <ChatVideoMsg v-if="videoSrc(m) && !gone.has(m.id)" :src="videoSrc(m)" :poster="videoSrc(m) + '/poster'" :sec="m.data.sec" :size="m.data.size" :w="m.data.w" :h="m.data.h"
                :blur="m.blur" testid="deal-video" @gone="gone.add(m.id)" />
              <span v-else class="muted" data-testid="deal-video-gone">{{ t('cv.gone') }}</span>
            </template>
            <template v-else><QuoteBlock v-if="m.reply" :name="quoteName(m.reply)" :text="quoteLine(m.reply)" :mine="m.mine" @go="m.reply && goQuote(m.reply)" />{{ wordsOf(m) }}</template>
            <small v-if="m.by || (!m.mine && m.sender !== 'system' && !m.removed)" class="meta">
              <template v-if="m.by">{{ m.by }}</template>
              <button v-if="!m.mine && m.sender !== 'system' && !m.removed" type="button" class="rep" data-testid="deal-report" @click="reporting = m.id">{{ t('dl.report') }}</button>
            </small>
            <MsgMeta :at="m.at" :tick="tick(m)" :label="side === 'store' && !person" :data-testid="m.mine && m.id <= deal.other_read_id ? 'deal-read' : undefined" />
          </div>
          <!-- on a computer: reply and the menu beside the bubble, on hover -->
          <span v-if="acts.hasMenu(m)" class="ix-hov">
            <button v-if="actsOn(m)" type="button" :title="t('ix.a_reply')" :aria-label="t('ix.a_reply')" data-testid="msg-hover-reply" @click.stop="acts.quote(m)">
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 14 4 9l5-5" /><path d="M4 9h10.500a5.500 5.500 0 0 1 0 11H11" /></svg></button>
            <button type="button" :title="t('ix.a_actions')" :aria-label="t('ix.a_actions')" :aria-haspopup="true" data-testid="msg-more" @click.stop="acts.openAt($event, m)">
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2.200" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6" /></svg></button>
          </span>
        </div>
        <!-- a model wrote it, for an account of the platform (docs/OPS_API_DESIGN.md YY50, YY55) -->
        <div v-if="m.data?.ai && !m.removed" class="ai-tag" :class="{ mine: m.mine }" data-testid="deal-ai"><i>{{ t('dl.ai') }}</i></div>
        <MsgReacts v-if="m.reacts?.length" :reacts="reactsOf(m.reacts, me)" :mine="m.mine" @toggle="e => acts.react(m, e)" />
        </template>
      </template>
      <!-- my videos on their way (docs/CHAT_VIDEO_DESIGN.md §6.3) -->
      <div v-for="it in videos.going.value" :key="it.cid" class="row mine" data-testid="deal-video-going"><ChatVideoBubble :it="it" /></div>
    </div>
    <div v-if="scroll.floatDay.value" class="ix-day ix-float" aria-hidden="true">{{ scroll.floatDay.value }}</div>
    <JumpDown :show="!scroll.atBottom.value" :count="scroll.unseen.value" :reacts="newReacts" @down="scroll.toBottom(true)" @react="rx.go()" />
    </div>
    <div v-if="deal.blocked" class="banner info small">{{ t('dl.blocked') }}</div>
    <div v-else-if="deal.blocked_me" class="banner info small">{{ t('dl.blocked_me') }}</div>
    <div v-if="error" class="banner bad small" data-testid="deal-error">{{ error }}</div>
    <QuoteBlock v-if="writable && quoting" bar :name="quoteName(quoteOf(quoting))" :text="quoteLine(quoteOf(quoting))" @close="quoting = null" />
    <form v-if="writable" class="dbox" @submit.prevent="send">
      <template v-if="deal.video">
        <button type="button" class="vtool" :title="t('cv.title')" :aria-label="t('cv.title')" data-testid="deal-video-pick" @click="videos.ask()">
          <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="6" width="12.500" height="12" rx="2.500" /><path d="m15.500 10.500 5-3v9l-5-3z" /></svg>
        </button>
        <input ref="videoIn" type="file" accept="video/*,.mov,.mkv,.m4v" hidden data-testid="deal-video-file" @change="videos.picked" />
      </template>
      <textarea ref="input" v-model="body" rows="1" maxlength="1000" :placeholder="t('dl.ph')" data-testid="deal-input" @keydown="key" @input="typed"></textarea>
      <button class="btn primary small" :disabled="busy || !body.trim()" data-testid="deal-send">{{ t('dl.send') }}</button>
      <slot name="tools" />
    </form>
    <JobReport v-if="reporting" :reasons="DEAL_REPORT_REASONS" :send="(r, n) => reportDeal(at, reporting!, r, n)" @close="reporting = null" @done="reporting = null; say(t('jb.r.done'))" />
    <div v-if="note" class="dnote" role="status" data-testid="deal-note">{{ note }}</div>
    <MediaViewer v-if="picAt >= 0 && pics.length" :pics="pics" :start="picAt" @close="picAt = -1" @locate="k => { picAt = -1; scroll.reveal(`[data-mid='${k}']`) }" />
    <MsgMenu v-if="msgMenu" :anchor="msgMenu.at" :react="actsOn(msgMenu.m)" :mine-emoji="myEmoji(msgMenu.m)" :reply="actsOn(msgMenu.m)" :copy="!!copyOf(msgMenu.m)"
      :recall="recallable(msgMenu.m)" :note="menuNote"
      @react="e => msgMenu && acts.react(msgMenu.m, e)" @reply="msgMenu && acts.quote(msgMenu.m)" @copy="msgMenu && acts.copy(msgMenu.m)" @recall="msgMenu && acts.recall(msgMenu.all)"
      @close="msgMenu = null" />
    <div v-if="toast" class="ix-toast" role="status" data-testid="deal-toast">{{ toast }}</div>
    <ChatVideoPick v-if="videos.looking.value" :it="videos.looking.value" @sent="videos.sent" @close="videos.looking.value = null" />
  </div>
</template>

<style scoped>
.deal { display: grid; gap: 8px; min-width: 0; }
.dhead { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.dtools { display: inline-flex; align-items: center; gap: 4px; }
.msgs { display: grid; gap: 8px; align-content: start; max-height: 60vh; min-height: 160px; overflow-y: auto; padding: 8px 2px; }
.day { text-align: center; color: var(--muted); font-size: 11px; }
.ev { justify-self: center; max-width: 86%; text-align: center; font-size: 12px; color: #6b5a48; background: #f2ebe0; border-radius: 10px; padding: 4px 10px; }
.ev.ask { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; justify-content: center; }
.ev.big { font-size: 13px; background: #fff3dc; color: #7a4c00; padding: 8px 12px; }
.ev.big .law { display: block; margin-top: 4px; font-size: 12px; color: #6b5a48; }
.tip { border: 1px solid #f0c27a; background: #fff8e8; border-radius: 10px; padding: 8px 10px; font-size: 13px; color: #7a4c00; }
.tip p { margin: 4px 0 0; }
.row { display: flex; }
.row.mine { justify-content: flex-end; }
.ai-tag { display: flex; margin: -2px 4px 0; }
.ai-tag.mine { justify-content: flex-end; }
.ai-tag i { font-style: normal; font-size: 11px; line-height: 1.5; color: #6b5a48; background: #efe7dc; border-radius: 4px; padding: 0 5px; }
.bub { max-width: 78%; padding: 8px 12px; border-radius: 14px; background: #fffdf8; border: 1px solid #efe3d1; white-space: pre-wrap; word-break: break-word; font-size: 14px; }
.bub.tail { border-end-start-radius: 4px; }
.mine .bub { background: var(--red, #a02c20); border-color: var(--red, #a02c20); color: #fff6e3; }
.mine .bub.tail { border-end-start-radius: 14px; border-end-end-radius: 4px; }
.row.cont { margin-top: -5px; }
.dwrap { min-height: 160px; max-height: 60vh; }
.dwrap .msgs { max-height: none; }
.mine .meta, .mine .rep { color: rgba(255, 246, 227, .78); }
.pic { display: block; border: 0; padding: 0; background: none; cursor: zoom-in; }
/* a video: the still fills the bubble, a white frame round it (as in the store's chat) */
.bub:has(.cvm) { position: relative; padding: 4px; background: #fff; border-color: #efe3d1; color: inherit; }
.mine .bub:has(.cvm) .meta, .mine .bub:has(.cvm) .rep { color: var(--muted); }
.vtool { flex: none; display: grid; place-items: center; width: 38px; height: 38px; border: 0; border-radius: 50%; background: none; color: #8a6a4f; cursor: pointer; }
.vtool:hover { background: #f5ecdf; }
.bub.gone { color: var(--muted); font-style: italic; }
.meta { display: flex; gap: 4px; align-items: center; margin-top: 2px; color: var(--muted); font-size: 11px; }
.rep { border: 0; background: none; color: var(--muted); font-size: 11px; cursor: pointer; padding: 0; margin-inline-start: 6px; text-decoration: underline; }
.ivc { width: min(320px, 86%); display: grid; gap: 4px; padding: 10px 12px; border-radius: 12px; background: #fff; border: 1px solid #e6c98f; font-size: 14px; }
.ivc p { margin: 0; display: flex; gap: 8px; flex-wrap: wrap; }
.ivc p span { color: var(--muted); min-width: 44px; }
.ivc p .pl { flex: 1; min-width: 0; font-style: normal; overflow-wrap: anywhere; }
.ivc .acts { display: flex; gap: 8px; justify-content: flex-end; margin-top: 6px; }
.ivc .chg { display: flex; gap: 6px; margin-top: 6px; }
.ivc .chg input { flex: 1; min-width: 0; font: inherit; border: 1px solid var(--line); border-radius: 8px; padding: 4px 8px; }
.ivc .done { color: #23784b; margin-top: 4px; }
.ivc .by { color: var(--muted); font-size: 11px; }
.ivc.meet { padding: 0 0 10px; overflow: hidden; }
.ivc.meet > * { margin-inline: 12px; }
.ivc.meet .spot { flex-wrap: nowrap; }
.ivc.meet .spot .sp { flex: 1; min-width: 0; font-size: 12px; color: #6b5a48; overflow-wrap: anywhere; }
.ivc.meet .spot a { color: var(--red, #9b1c1c); margin-inline-start: 4px; }
.ivc.meet .mh { margin: 0 0 4px; padding: 8px 12px; background: var(--red, #9b1c1c); color: #fff; }
.ivc.view .st { font-weight: 600; color: #8a5a12; }
.ivc.view .st.confirmed { color: #23784b; }
.ivc.view .st.declined, .ivc.view .st.cancelled, .ivc.view .st.lapsed, .ivc.view .st.ended { color: var(--muted); }
.ivc .chg.col { flex-direction: column; }
.pic img { display: block; max-width: min(220px, 100%); max-height: 260px; border-radius: 10px; object-fit: cover; }
.dbox { display: flex; gap: 8px; align-items: flex-end; }
.dbox textarea { flex: 1; min-width: 0; resize: none; font: inherit; font-size: 15px; border: 1px solid var(--line); border-radius: 12px; padding: 8px 10px; max-height: 120px; }
.msgs .ix-reacts { justify-self: start; margin: -12px 10px 0; }
.msgs .ix-reacts.me { justify-self: end; }
.row:hover .ix-hov { opacity: 1; }
.row.mine .ix-hov { order: -1; }
.ev.ix-recalled { display: flex; align-items: center; gap: 6px; }
.dnote { position: fixed; left: 50%; bottom: calc(86px + env(safe-area-inset-bottom)); transform: translateX(-50%); z-index: 95; max-width: calc(100% - 32px); background: rgba(30, 20, 14, .88); color: #fff; padding: 9px 16px; border-radius: 10px; font-size: 14px; }
</style>
