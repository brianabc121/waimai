<script setup lang="ts">
// A customer group, as its member sees it (docs/CUSTOMER_GROUP_DESIGN.md
// §8, mockups 03 and 05): the red bar with the group and its people, the
// notice under it, the messages, and a box that says why it is closed when
// the member may not speak now. Words, stickers, pictures and the store's
// products go in; tapping a message answers it, hides its writer or reports it.
//
// A group customers made (docs/USER_GROUP_DESIGN.md §7, mockup 03) is the
// same page: its picture is its members' faces, grey lines say who came,
// members @ each other, its owner and admins take a message down, and "…"
// opens its settings instead of the store's group info.
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError } from '../../api'
import '../../chat' // its words: send, sending, a picture
import { cardKey, cardLink, claimFromCard, lookCards, type CardRef, type CardView } from '../../cards'
import { loadCustomer, loginRoute } from '../../customer'
import { intlTag, t } from '../../i18n'
import { tick as tickBox } from '../../tick'
import { useLive } from '../../live'
import { communityError, joinCommunity, myCommunity } from '../../posts'
import { checkoutPath, storePath } from '../../site'
import { noteSent, seedStickers, stickerPicked, type StickerSide, type StickerView } from '../../stickers'
import { couponTitle } from '../../coupons'
import {
  appealGroupVideo, claimGroupPerk, clientId, groupError, groupImageUrl, groupLive, groupNews, groupNotify, groupPage, groupPerks, groupPicture, groupRead, groupReactsSeen, GROUP_TEXT_MAX, hideInGroup,
  leaveGroup, quoteLine, quoteOf, reactGroupMsg, recallGroupMsg, remindGroupPerk, reportInGroup, sendToGroup, speakLine, tapGroupMsg, unhideInGroup, voteGroupPoll, whyLine, type GroupMsg, type GroupSend,
  type GroupView, type PerkView,
} from '../../groups'
import CardPicker from '../chat/CardPicker.vue'
import StickerBig from '../chat/StickerBig.vue'
import StickerPanel from '../chat/StickerPanel.vue'
import OwnPollForm from './OwnPollForm.vue'
import { endOwnPoll, ownPolls, voteOwnPoll, type OwnPoll, type OwnPollIn } from '../../ownPolls'
import type { PayAskCard } from '../../payFor'
import '../../im/payTool'
import { gorderError, gorderOpenOf, groupOrderCards, type GOrderCard, type GOrderIn, type GOrderOpen } from '../../groupOrders'
import StickerSuggest from '../chat/StickerSuggest.vue'
import { answerOwnOffer, deleteOwnMsg, offerOwnGroup, openOutside, ownError, ownMembers, ownVoice, ownWhy, type OwnMember } from '../../ownGroups'
import { canRecord, mmss, recordVoice, riderVoiceMaxSec, type Recording } from '../../riderChat'
import GroupAva from './GroupAva.vue'
import GroupBubble from './GroupBubble.vue'
import GroupReport from './GroupReport.vue'
import ChatVideoBubble from '../../video/ChatVideoBubble.vue'
import ChatVideoPick from '../../video/ChatVideoPick.vue'
import { useChatVideos } from '../../video/useChatVideos'
import PersonCard from '../profile/PersonCard.vue'
import StoreCard from '../profile/StoreCard.vue'
import '../profile/pfStrings'
import GroupShare from './GroupShare.vue'
import MeetupGroupBar from './MeetupGroupBar.vue'
import { groupHomePath, refusePick } from '../../groupHome'
import '../chat/chatpage.css'
import '../chat/chatpane.css'
import '../im/im.css'
import './own.css'
import { hm, layout, PHOTO_MAX } from '../../im/msgs'
import { useSeen } from '../../im/seen'
import { outbox } from '../../im/groupOutbox'
import { waitIn, type OutPage, type Pending } from '../../im/groupOut'
import { later, useReactsNew } from '../../im/reactsNew'
import { reactsNew, reactsSeenOf } from '../../chat'
import '../../im/receipt' // the words of reading (rcp.*)
import { useChatScroll } from '../../im/scroll'
import '../../im/find' // its words: a message found too far back
import { CACHE_MSGS, cached, draftOf, keep, setDraft, touched } from '../../im/local'
import JumpDown from '../im/JumpDown.vue'
import MediaViewer, { type ViewPic } from '../im/MediaViewer.vue'
import PhotoSend from '../im/PhotoSend.vue'
import MsgMenu, { type MenuItem } from '../im/MsgMenu.vue'
import { RECALL_MS } from '../../im/press'
import { countReacts, useMsgActions, useUnsent } from '../../im/actions'
import { sendKey } from '../../im/prefs'
import { lazyPart } from '../../lazyPart'

// what is on a card brings the directory, events, homes and more: down only where there is one
const CardMessage = lazyPart(() => import('../chat/CardMessage.vue'), 'card')

const props = defineProps<{ id: string }>()
const route = useRoute(), router = useRouter()
const gid = computed(() => Number(props.id) || 0)
const side: StickerSide = { kind: 'customer' }

const view = ref<GroupView | null>(null)
const list = ref<GroupMsg[]>([])
const more = ref(false), error = ref(''), notice = ref(''), ready = ref(false)
// a dot on the group's picture: its home has 动态 not seen yet (docs/PROFILE_MOMENTS_DESIGN.md §7.9)
const homeDot = ref(false)
const box = ref<HTMLElement | null>(null)
const signedIn = ref(false)
// a group customers made: what the member is in it
const own = computed(() => view.value?.group.kind === 'own')
const ownInfo = computed(() => view.value?.own)
// a meetup's group: its host's own group, or a store's 粉丝群 of it (HZ89)
const meetupInfo = computed(() => view.value?.own?.meetup ?? view.value?.meetup)
// one in a meetup's group not signed up: when they are let go, for their line alone (docs/MEETUP_GROUP_DESIGN.md HZ83)
const preAt = (iso: string) => new Date(iso).toLocaleString(intlTag(), { month: 'short', day: 'numeric', weekday: 'short', hour: '2-digit', minute: '2-digit' })
const isAdmin = computed(() => own.value && !!ownInfo.value && ownInfo.value.role !== 'member')
const oops = (e: unknown) => own.value ? ownError(e) : groupError(e)

// What is being sent to this group, or could not be: the app keeps it, not
// this page, which on a wide screen is another one for each group opened
// (im/groupOut.ts; review d70f746 F10b-1).
const pending = outbox.list, lines = outbox.lines
const pendingHere = computed(() => outbox.here(gid.value))

// how the list scrolls (docs/IM_UX_DESIGN.md §6.4): earlier messages come in
// at the top without a jump; new ones count on the "↓" button while reading above
const scroll = useChatScroll(box, { older: () => older(), hasOlder: () => more.value })
function toBottom() { scroll.toBottom() }
// the first new message when the group opened, and the messages naming me
// not seen yet: the "@" button goes to each in turn
const newSeq = ref(0), newCount = ref(0), ats = ref<number[]>([])
function add(ms: GroupMsg[], opening = false) {
  seedStickers(side, ms.flatMap(m => m.sticker ? [m.sticker] : []))
  let theirs = 0, mine = false
  for (const m of ms) {
    const i = list.value.findIndex(x => x.seq === m.seq)
    if (i >= 0) list.value[i] = m
    else {
      list.value.push(m)
      if (!m.mine && m.kind !== 'deleted' && m.kind !== 'sys') theirs++
      if (m.mine) mine = true
      if (m.at_me && !opening && !scroll.atBottom.value) ats.value.push(m.seq)
    }
    if (m.client_id) outbox.drop(m.client_id)
  }
  list.value.sort((a, b) => a.seq - b.seq)
  // only a message new at the end moves the list: a read that brought none
  // (every 30 seconds, after a hint) leaves the reader where they were (review 58fcf7d M31)
  if (opening) return
  if (theirs) scroll.arrived(false, theirs)
  else if (mine) scroll.arrived(true)
}
function nextAt() {
  const seq = ats.value.shift()
  if (seq && scroll.reveal(`[data-seq="${seq}"]`)) { picked.value = 0 }
}
const lastSeq = () => list.value.length ? list.value[list.value.length - 1].seq : 0

// the time left before the next message, counted down here
// wait: the seconds the group on screen still asks before my next message;
// the pauses themselves are kept by group (im/groupLine.ts), so that a
// message waits for its own group whichever one the page shows
const wait = ref(0)
let tick = 0
function showWait(n: number) {
  wait.value = n
  clearInterval(tick)
  if (n > 0) tick = window.setInterval(() => { if (--wait.value <= 0) clearInterval(tick) }, 1000)
}
function countDown(n: number) { lines.hold(gid.value, n); showWait(n) }

// what was taken away lately: deleted, removed by the platform, or reported
function takeAway(gone: number[] | undefined) {
  for (const seq of gone ?? []) {
    const m = list.value.find(x => x.seq === seq)
    if (m && m.kind !== 'deleted') Object.assign(m, { kind: 'deleted', body: '', image: '', cards: [], sticker: undefined, deleted_by: m.deleted_by || '' })
  }
}
// of a group customers made: those taken away because enough people reported them say so (ZQ23)
function markFolded(folded: number[] | undefined) {
  for (const seq of folded ?? []) {
    const m = list.value.find(x => x.seq === seq)
    if (m && !m.mine && m.kind === 'deleted' && !m.deleted_by) m.deleted_by = 'reported'
  }
}

// What has been read, what was on screen (docs/READ_RECEIPT_DESIGN.md §4),
// goes to the server at most every 10 seconds: in a busy group 500 members
// read every message (§17.6), and the store counts who read its own (§7).
let readSeen = 0
// the reactions of others to my messages not seen yet: the "❤" button (docs/READ_RECEIPT_DESIGN.md §9)
const newReacts = computed(() => list.value.filter(m => m.mine && reactsNew(m.reacts)).length)
// told a moment later, a group's together ("group:seq")
const tellSeen = later(keys => {
  const by = new Map<number, number[]>()
  for (const k of keys) { const [g, seq] = k.split(':').map(Number); by.set(g, [...(by.get(g) ?? []), seq]) }
  return Promise.all([...by].map(([g, seqs]) => groupReactsSeen(g, seqs)))
})
const rx = useReactsNew(box, keys => {
  for (const m of list.value) if (keys.includes(String(m.seq))) m.reacts = reactsSeenOf(m.reacts)
  if (gid.value) tellSeen(keys.map(k => `${gid.value}:${k}`))
})
const seenCtl = useSeen(box, to => {
  if (!gid.value || to <= readSeen) return
  const was = readSeen
  readSeen = to
  // not told: to be told again (im/seen.ts reports it once more)
  return groupRead(gid.value, to).then(touched, e => { if (readSeen === to) readSeen = was; throw e })
}, { every: 10_000, lazy: true })
function markRead() { seenCtl.check() }
// the store's desk saw up to this message: the member's own up to it are ✓✓ "店员看过" (§7)
const storeRead = ref(0)
function receiptNote(m: GroupMsg): string {
  if (!m.mine || m.status !== 'published' || m.kind === 'deleted' || own.value) return ''
  return m.seq <= storeRead.value ? `${t('rcp.g_seen')} · ${t('rcp.g_private')}` : t('rcp.g_unseen', { t: hm(m.sent_at) })
}

// A hint brings only what is new (§17.6); the whole page is read again when
// its state changed, and with a hint a minute after the last time; without
// one every two minutes (docs/IM_PERF_DESIGN.md LT7).
let state = '', fullAt = 0
// when the page last read: what changed since (recalled, reacted to) comes with the news (docs/IM_UX_DESIGN.md §6.8, §6.9)
let since = 0
function changed(ms: GroupMsg[] | undefined, now: number | undefined) {
  for (const c of ms ?? []) {
    const i = list.value.findIndex(x => x.seq === c.seq)
    if (i >= 0) list.value[i] = c
  }
  if (now) since = now
}
async function load(hint = false) {
  if (!signedIn.value || !gid.value) return
  const first = !ready.value, g = gid.value, began = Date.now()
  if (hint && !first && state && lastSeq() > 0 && Date.now() - fullAt < 60_000) {
    // how far they read goes along, instead of a request of its own
    const told = seenCtl.take(), was = readSeen, read = told && told.to > readSeen ? told.to : 0
    if (read) readSeen = read
    const n = await groupNews(gid.value, lastSeq(), since, read).catch(e => {
      if (g === gid.value) { if (read && readSeen === read) readSeen = was; told?.back() }
      throw e
    })
    if (g !== gid.value) return // another group opened meanwhile
    if (read) touched()
    add(n.messages)
    if (n.messages.some(m => m.kind === 'post')) homeDot.value = true
    takeAway(n.gone); markFolded(n.folded)
    changed(n.changed, n.now)
    storeRead.value = Math.max(storeRead.value, n.store_read ?? 0)
    if (n.state === state) { markRead(); return }
  }
  const v = await groupPage(gid.value, first ? {} : { after: lastSeq(), since })
  if (g !== gid.value) return
  view.value = v
  outbox.slow(g, v.me.slow_secs ?? 0)
  if (!first) changed(v.changed, v.now)
  else if (v.now) since = v.now
  // the dot on the group's picture: what came out on its home since they last looked (PROFILE_MOMENTS_DESIGN §7.9)
  if (first) homeDot.value = !!v.home_new
  else if (v.home_new || v.messages.some(m => m.kind === 'post')) homeDot.value = true
  state = v.state; fullAt = Date.now(); readSeen = Math.max(readSeen, v.me.read_seq)
  storeRead.value = Math.max(storeRead.value, v.store_read ?? 0)
  if (first) {
    // one of mine that went while this was read is after what it brings, and
    // stays (review d70f746 F10b-1)
    const last = v.messages.length ? v.messages[v.messages.length - 1].seq : 0
    const mine = list.value.filter(m => m.mine && m.seq > last && outbox.since(g, began))
    more.value = v.more; list.value = []; add([...v.messages, ...mine], true)
    // open at the first message not read yet, under "N new messages" (§6.4)
    const fresh = list.value.filter(m => m.seq > v.me.read_seq && !m.mine && m.kind !== 'deleted' && m.kind !== 'sys')
    newSeq.value = fresh[0]?.seq ?? 0; newCount.value = fresh.length
    ats.value = fresh.filter(m => m.at_me).map(m => m.seq)
    const f = Number(route.query.find)
    if (f > 0) void findSeq(f)
    else scroll.openAt(newSeq.value ? '[data-new]' : undefined)
    if (!draft.value) draft.value = draftOf(`group:${gid.value}`)
  } else add(v.messages)
  takeAway(v.gone); markFolded(v.folded)
  // read before my last message went: it knows nothing of the pause after it (review d70f746 F10b-14)
  if ((first || v.me.wait_secs !== wait.value) && !outbox.since(g, began)) countDown(v.me.wait_secs)
  else if (first) showWait(Math.ceil(lines.waitOf(g) / 1000))
  ready.value = true
  document.title = v.group.name
  // "群资料" asked for by the address (the inbox's "about"): an own group's is its settings page
  if (first && route.query.info === '1') askedInfo()
  void keep(cacheKey(), JSON.parse(JSON.stringify({ view: { ...v, messages: [] }, list: list.value.slice(-CACHE_MSGS) })))
  markNotice()
  markRead()
}
// the group as this device kept it shows at once, until the server's comes (§8)
const cacheKey = () => 'gchat:' + gid.value
async function fromCache() {
  const kept = await cached<{ view: GroupView; list: GroupMsg[] }>(cacheKey())
  if (!kept?.view || view.value) return
  view.value = kept.view; list.value = kept.list
  seedStickers(side, kept.list.flatMap(m => m.sticker ? [m.sticker] : []))
  scroll.openAt()
}
const live = useLive(() => signedIn.value && gid.value ? groupLive(gid.value) : null, async () => { await load(true) }, { told: true, whole: 2 * 60_000 })

onMounted(async () => {
  if (!(await loadCustomer())) { await router.replace(loginRoute(route.fullPath)); return }
  signedIn.value = true
  live.reconnect()
  await fromCache()
  await load().catch(e => { error.value = groupError(e) })
})
let alive = true
// what was seen and not told yet goes as the page closes (useSeen)
onBeforeUnmount(() => { alive = false; outbox.leave(outPage); clearInterval(tick); clearInterval(rushTimer) })
watch(gid, (now, was) => {
  // the words being written, and the message answered, stay with the group they were for (review 58fcf7d L43)
  if (was) { clearTimeout(draftTimer); setDraft(`group:${was}`, draft.value) }
  draft.value = now ? draftOf(`group:${now}`) : ''; answering.value = null; atStore.value = false; clearAts()
  // nothing of the group before stays: its messages on their way go to it
  // and are not shown here, its live hints stop (review 5b80f72 F10b-5)
  more.value = false; newSeq.value = 0; newCount.value = 0; ats.value = []; error.value = ''; notice.value = ''; picked.value = 0; tapped.clear()
  outPage.g = now; gateThen = null; showWait(Math.ceil(lines.waitOf(now) / 1000))
  void endRec(false) // a voice message being recorded was for the group before
  pollForm.value = false // and a poll being written
  gorderForm.value = false // and a group order
  payAsking.value = false
  appealing.value = null // and an appeal: sent from here, it was of this group's message of that number (review bea0966 F06…F11a-5)
  ready.value = false; list.value = []; view.value = null; state = ''; since = 0; readSeen = 0; storeRead.value = 0; seenCtl.reset()
  live.reconnect()
  void load().catch(e => { error.value = groupError(e) }) })

// older reads the page before the first message shown; the scroller keeps
// what was on screen where it was
let readingOlder: Promise<void> | null = null
function older(): Promise<void> {
  return readingOlder ??= (async () => {
    if (!list.value.length || !more.value) return
    const g = gid.value
    try {
      const v = await groupPage(gid.value, { before: list.value[0].seq })
      if (g !== gid.value) return
      more.value = v.more
      seedStickers(side, v.messages.flatMap(m => m.sticker ? [m.sticker] : []))
      list.value = [...v.messages.filter(m => !list.value.some(x => x.seq === m.seq)), ...list.value]
    } catch (e) { notice.value = groupError(e) }
  })().finally(() => { readingOlder = null })
}

// a message found in the inbox (?find=<seq>, docs/IM_UX_DESIGN.md §6.17):
// read back a few pages until it is there, then show it lit
async function findSeq(seq: number) {
  for (let i = 0; i < 10 && more.value && list.value.length && seq < list.value[0].seq && !list.value.some(m => m.seq === seq); i++) await older()
  await nextTick()
  if (!scroll.reveal(`[data-seq="${seq}"]`, true)) { scroll.toBottom(); notice.value = t('ix.find_gone') }
}
watch(() => route.query.find, f => { if (ready.value && Number(f) > 0) void findSeq(Number(f)) })

// ---- the notice: shown in full when tapped, lit once when new (§8.2) ----
const noticeOpen = ref(false), noticeNew = ref(false)
function markNotice() {
  const at = view.value?.notice?.at
  if (!at) return
  const key = 'grp-notice:' + gid.value
  try {
    if ((localStorage.getItem(key) ?? '') < at) { noticeNew.value = true; localStorage.setItem(key, at) }
  } catch { /* private window */ }
}

// ---- sending ----
const draft = ref(''), atStore = ref(false)
const answering = ref<GroupMsg | null>(null)
const me = computed(() => view.value?.me)
const canSend = computed(() => !!me.value?.member && !!me.value.can_send && view.value?.group.status === 'active')
// how what was written to the group on screen went; one of another group
// stays there, failed, to be seen and sent again (im/groupOut.ts)
const outPage: OutPage = {
  g: gid.value,
  sent(m, slow) { add([m]); if (slow > 0) showWait(slow) },
  failed(p, e) {
    // stopped by the first words: sent again once they are passed, with the
    // other messages so stopped (review 5b80f72 F10b-8)
    if (e instanceof ApiError && e.code === 'COMMUNITY_GATE') { p.gated = true; if (!gate.open) void openGate(); return }
    if (waitIn(e) > 0) showWait(waitIn(e))
    notice.value = oops(e)
    void load().catch(() => null) // why it failed may show: muted, left, the group closed
  },
}
outbox.show(outPage)
const post = outbox.post
// queue says whether it took the message: one the page cannot send yet is
// left where it was written (review 5b80f72 F10b-7)
function queue(s: Omit<GroupSend, 'client_id'>, shown: Partial<GroupMsg> = {}): boolean {
  if (!canSend.value) return false
  if (me.value?.gate?.length) { gateThen = () => queue(s, shown); void openGate(); return false }
  const client_id = clientId(), g = gid.value
  const m: GroupMsg = { id: 0, seq: Number.MAX_SAFE_INTEGER - pending.length, who: { kind: 'customer', name: me.value?.nickname ?? '' }, mine: true, kind: s.kind,
    body: s.body, status: 'published', client_id, sent_at: new Date().toISOString(), at_store: s.at_store, ...shown }
  outbox.write(m, g, () => sendToGroup(g, { ...s, client_id }))
  toBottom()
  return true
}
function send() {
  const text = draft.value.trim()
  if (!text || wait.value > 0) return
  // the first words asked first: the text stays in the box until they are passed
  if (canSend.value && me.value?.gate?.length) { gateThen = send; void openGate(); return }
  const reply = answering.value
  if (!queue({ kind: 'text', body: text, reply_to: reply?.seq, at_store: atStore.value, ...(own.value ? { at: ats2.value.map(a => a.handle), at_all: atAll.value } : {}) },
    { reply: reply ? quoteOf(reply) : undefined, mentions: own.value && ats2.value.length ? ats2.value.map(a => a.name) : undefined, at_all: own.value && atAll.value })) return
  draft.value = ''; answering.value = null; atStore.value = false; clearAts()
}
// ---- @ in a group customers made (§7.3): members picked from the list, by
// the button or as "@" is typed; everyone, for its owner and admins ----
const ats2 = ref<{ handle: string; name: string }[]>([]), atAll = ref(false)
const atPick = ref<{ list: OwnMember[]; typed: boolean; q: string } | null>(null)
function clearAts() { ats2.value = []; atAll.value = false; atPick.value = null }
async function openAt(typed = false) {
  plus.value = false
  atPick.value = { list: [], typed, q: '' }
  try {
    const r = await ownMembers(gid.value)
    if (atPick.value) atPick.value.list = r.members.filter(m => !m.me)
  } catch (e) { atPick.value = null; notice.value = ownError(e) }
}
const atShown = computed(() => {
  const p = atPick.value, q = p?.q.trim().toLowerCase() ?? ''
  return (p?.list ?? []).filter(m => !q || m.name.toLowerCase().includes(q))
})
// the "@" typed to open the list goes: the name stands above the box instead
function dropTyped() {
  const p = atPick.value, el = input.value
  if (!p?.typed) return
  const at = el?.selectionStart ?? draft.value.length
  if (draft.value[at - 1] === '@') draft.value = draft.value.slice(0, at - 1) + draft.value.slice(at)
}
function pickAt(m: OwnMember) {
  dropTyped()
  if (!ats2.value.some(a => a.handle === m.handle) && ats2.value.length < 20) ats2.value.push({ handle: m.handle, name: m.name })
  atPick.value = null
  void nextTick(() => input.value?.focus())
}
function pickAll() { dropTyped(); atAll.value = true; atPick.value = null; void nextTick(() => input.value?.focus()) }
function typed(e: Event) { if (own.value && (e as InputEvent).data === '@' && canSend.value) void openAt(true) }
function key(e: KeyboardEvent) {
  if (!sendKey(e)) return
  e.preventDefault(); send()
}

// stickers: a customer sends them as in the one-to-one chat (GIFs too)
const stk = ref(false), input = ref<HTMLTextAreaElement | null>(null)
function sendStk(v: StickerView, q = '') {
  if (wait.value > 0) return
  queue({ kind: 'sticker', body: String(v.id) }, { sticker: v })
  noteSent(side, v)
  if (q) stickerPicked(side, q)
}
function suggested(v: StickerView, q: string) { draft.value = ''; sendStk(v, q) }
function putEmoji(e: string) {
  const el = input.value, at = el?.selectionStart ?? draft.value.length, to = el?.selectionEnd ?? at
  draft.value = draft.value.slice(0, at) + e + draft.value.slice(to)
  void nextTick(() => { if (el && document.activeElement === el) el.setSelectionRange(at + e.length, at + e.length) })
}
const bigMsg = ref<StickerView | null>(null)
function sendSame(v: StickerView) { bigMsg.value = null; sendStk(v) }
function stkLocked() { bigMsg.value = null; notice.value = t('ch.err_STICKER_NOT_ALLOWED') }

// "+": a picture, or the store's products as cards
const plus = ref(false), picking = ref(false)
// pictures: up to 9 looked at first, with a line of words after them (§6.10);
// each still goes past the platform's check before others see it
const photos = ref<File[] | null>(null)
function pickImage(e: Event) {
  const el = e.target as HTMLInputElement, files = [...(el.files ?? [])]
  el.value = ''; plus.value = false
  if (!files.length || wait.value > 0 || !canSend.value) return
  photos.value = files
}
function sendPhotos(files: File[], caption: string) {
  photos.value = null
  if (!canSend.value || wait.value > 0) return
  const go = () => {
    for (const file of files.slice(0, PHOTO_MAX)) pickFile(file, URL.createObjectURL(file))
    if (caption) queue({ kind: 'text', body: caption })
  }
  if (me.value?.gate?.length) { gateThen = go; void openGate(); return }
  go()
}
function pickFile(file: File, local: string) {
  const client_id = clientId(), g = gid.value
  const m: GroupMsg = { id: 0, seq: Number.MAX_SAFE_INTEGER - pending.length, who: { kind: 'customer', name: '' }, mine: true, kind: 'image', image: local,
    status: 'published', client_id, sent_at: new Date().toISOString() }
  outbox.write(m, g, async () => {
    const up = await groupPicture(`/customer/groups/${g}/images`, file)
    return sendToGroup(g, { kind: 'image', image: up.token, client_id })
  })
  toBottom()
}
function sendCards(refs: CardRef[], note: string, views: CardView[]) {
  picking.value = false
  queue({ kind: 'cards', cards: refs }, { cards: views })
  if (note) queue({ kind: 'text', body: note })
}

// ---- videos (docs/CHAT_VIDEO_DESIGN.md 第 26 节): "视频" in the "+" picks
// one; those on their way show as bubbles at the bottom. The model looks at
// a member's first: one it keeps from the group stays with its sender, who
// may appeal it once or delete it. ----
const videos = useChatVideos({
  base: () => gid.value && view.value?.video && me.value?.member ? `/customer/groups/${gid.value}` : '',
  title: () => view.value?.group.name ?? '',
  ping: () => undefined, // a group says nobody is "sending a video"
  reply: () => answering.value ? String(answering.value.seq) : '',
  answered: seq => { if (String(answering.value?.seq) === seq) answering.value = null },
  blocked: () => !canSend.value || wait.value > 0,
  say: s => { notice.value = s },
  on: () => !!view.value?.video,
})
const videoIn = videos.input
function askVideo() {
  plus.value = false
  if (me.value?.gate?.length) { gateThen = () => videos.ask(); void openGate(); return }
  videos.ask()
}
const appealing = ref<GroupMsg | null>(null), appealText = ref(''), appealBusy = ref(false)
function appeal(m: GroupMsg) { appealing.value = m; appealText.value = '' }
async function sendAppeal() {
  const m = appealing.value
  if (!m || appealBusy.value) return
  appealBusy.value = true
  try {
    await appealGroupVideo(gid.value, m.seq, appealText.value.trim())
    appealing.value = null
    notice.value = t('grp.v.appeal_done')
    if (m.video?.held) m.video.held.appealed = true
  } catch (e) { notice.value = oops(e) } finally { appealBusy.value = false }
}
async function dropVideo(m: GroupMsg) {
  if (!confirm(t('grp.v.drop_ask'))) return
  try { await recallGroupMsg(gid.value, m.seq); await load() } catch (e) { notice.value = oops(e) }
}

// ---- a voice message, in a group customers made (docs/USER_GROUP_DESIGN.md §7.4) ----
// the round button records when the box is empty: tap, speak, tap send; a minute at most
const canVoice = computed(() => own.value && !!ownInfo.value?.voice && canRecord())
// recStarting: the microphone is being asked for; a recording that starts
// once the page went, or shows another group, is stopped, not left on
let rec: Recording | null = null, recTick = 0, recStarting = false
const recording = ref(false), recSec = ref(0)
async function startRec() {
  if (rec || recStarting || !canSend.value || wait.value > 0) return
  if (me.value?.gate?.length) { gateThen = () => void startRec(); void openGate(); return }
  stk.value = false; plus.value = false
  recStarting = true
  const g = gid.value
  let r: Recording | null = null
  try { r = await recordVoice() } catch (e) { if (alive) notice.value = (e as Error).message; return } finally { recStarting = false }
  if (!alive || rec || g !== gid.value) { r.cancel(); return }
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
  const g = gid.value
  const sound = await r.stop(), sec = Math.max(1, Math.min(recSec.value, riderVoiceMaxSec))
  if (!sound) { notice.value = t('rc.err_REC_SHORT'); return }
  if (!alive || g !== gid.value || !canSend.value) return
  const client_id = clientId()
  const m: GroupMsg = { id: 0, seq: Number.MAX_SAFE_INTEGER - pending.length, who: { kind: 'customer', name: me.value?.nickname ?? '' }, mine: true, kind: 'voice',
    voice: { src: URL.createObjectURL(sound), sec }, status: 'published', client_id, sent_at: new Date().toISOString() }
  // kept once: sent again after a failure, the same recording goes
  let token = ''
  outbox.write(m, g, async () => {
    if (!token) token = (await ownVoice(g, sound)).token
    return sendToGroup(g, { kind: 'voice', voice: token, client_id })
  })
  toBottom()
}
onBeforeUnmount(() => { clearInterval(recTick); rec?.cancel(); rec = null })

// ---- the first words: old enough, the rules, a nickname (as in the community) ----
const gate = reactive({ open: false, age: false, rules: false, nickname: '', age_min: 16, error: '' })
let gateThen: (() => void) | null = null
async function openGate() {
  const c = await myCommunity().catch(() => null)
  Object.assign(gate, { open: true, age: !!c?.age_ok, rules: !!c?.rules_ok, nickname: c?.nickname ?? '', age_min: c?.age_min || 16, error: '' })
}
async function passGate() {
  if (!gate.age || !gate.rules) return
  try {
    await joinCommunity(gate.nickname.trim())
    gate.open = false
    if (view.value) view.value.me.gate = []
    const go = gateThen
    gateThen = null
    // the messages the first words stopped go again; the others that failed
    // stay, to be sent again by hand (review 5b80f72 F10b-8)
    for (const p of pendingHere.value.filter(x => x.gated)) { p.gated = false; post(p) }
    go?.()
  } catch (e) { gate.error = communityError(e) }
}

// ---- a message's actions: answer, hide its writer, report ----
const picked = ref(0)
function pick(m: GroupMsg) { picked.value = picked.value === m.seq ? 0 : m.seq }
function answer(m: GroupMsg) { picked.value = 0; answering.value = m; void nextTick(() => input.value?.focus()) }
async function hide(m: GroupMsg) {
  picked.value = 0
  try {
    await hideInGroup(gid.value, m.seq)
    // a writer with no community name cannot be told from another such one
    // here: the page is read again (review 5b80f72 F10b-16)
    if (m.who.handle) list.value = list.value.filter(x => x.who.kind !== 'customer' || x.who.handle !== m.who.handle)
    else { ready.value = false; state = ''; since = 0; await load() }
    notice.value = t('grp.hide_done')
    void refreshHidden()
  } catch (e) { notice.value = groupError(e) }
}
async function refreshHidden() {
  const v = await groupPage(gid.value).catch(() => null)
  if (v && view.value) view.value.hidden = v.hidden
}
const reporting = ref<{ seq: number; title: string; video?: boolean } | null>(null)
function report(m: GroupMsg) { picked.value = 0; reporting.value = { seq: m.seq, title: t('grp.report_title'), video: m.kind === 'video' } }
const sendReport = (reason: string, note: string) => reportInGroup(gid.value, reporting.value?.seq ?? 0, reason, note)

// ---- the menu of a message (docs/IM_UX_DESIGN.md §6.6–§6.9): held on a phone,
// right-clicked or "更多操作" on a computer; reactions counted, never who ----
// (nor the line of a post to the group: it shows no reactions, and one tapped onto it was never seen; review 21f1e0c F10b-11)
const shown = (m: GroupMsg) => m.id > 0 && m.status === 'published' && m.kind !== 'deleted' && m.kind !== 'perk' && m.kind !== 'post' && m.kind !== 'sys'
const canReact = (m: GroupMsg) => !!me.value?.member && shown(m)
const canAnswer = (m: GroupMsg) => canSend.value && shown(m)
const recallable = (m: GroupMsg) => m.id > 0 && !!m.mine && m.kind !== 'deleted' && m.status !== 'removed' && Date.now() - Date.parse(m.sent_at) < RECALL_MS
const copyOf = (m: GroupMsg) => m.kind === 'text' && shown(m) ? m.body ?? '' : ''
const unsent = useUnsent(), unsentWords = unsent.words
const acts = useMsgActions<GroupMsg>({
  canReact, canQuote: canAnswer, canRecall: recallable, copyText: copyOf,
  apply(m, emoji) { const was = m.reacts; m.reacts = countReacts(was, emoji); return () => { m.reacts = was } },
  react: (m, emoji) => reactGroupMsg(gid.value, m.seq, emoji),
  recall: m => recallGroupMsg(gid.value, m.seq),
  recalled(m) {
    if (m.kind === 'text') unsent.keep(m.seq, m.body ?? '')
    Object.assign(m, { kind: 'deleted', body: '', image: '', cards: [], sticker: undefined, reacts: undefined, deleted_by: 'self', recalled: true })
    if (answering.value?.seq === m.seq) answering.value = null
    touched()
  },
})
const { menu: msgMenu, toast, press } = acts
const myEmoji = (m: GroupMsg) => m.reacts?.find(r => r.mine)?.e ?? ''
function openMenu(e: Event, m: GroupMsg) { picked.value = 0; acts.openAt(e, m) }
function reedit(m: GroupMsg) {
  const text = unsent.take(m.seq)
  if (text) { draft.value = draft.value.trim() ? draft.value + ' ' + text : text; void nextTick(() => input.value?.focus()) }
}
// in a group customers made, what is still shown can be reported (ZQ22)
const canReport = (m: GroupMsg) => !m.mine && (!own.value || (shown(m) && view.value?.group.status === 'active'))
// its owner and admins take down what another wrote (ZQ13)
const canDelete = (m: GroupMsg) => isAdmin.value && !m.mine && shown(m) && m.who.role !== 'owner' && view.value?.group.status === 'active'
const menuItems = (m: GroupMsg): MenuItem[] => [
  ...(!m.mine && m.who.kind === 'customer' ? [{ key: 'hide', label: t('grp.hide') }] : []),
  ...(canDelete(m) ? [{ key: 'del', label: t('ug.del_msg'), danger: true }] : []),
  ...(canReport(m) ? [{ key: 'report', label: t('grp.report'), danger: true }] : []),
]
async function delMsg(m: GroupMsg) {
  picked.value = 0
  if (!window.confirm(t('ug.del_msg_confirm'))) return
  try {
    await deleteOwnMsg(gid.value, m.seq)
    Object.assign(m, { kind: 'deleted', body: '', image: '', cards: [], sticker: undefined, voice: undefined, reacts: undefined, deleted_by: 'admin' })
  } catch (e) { notice.value = ownError(e) }
}
function menuAnswer(m: GroupMsg) { msgMenu.value = null; answer(m) }
function menuPick(key: string) {
  const m = msgMenu.value?.m
  msgMenu.value = null
  if (m && key === 'hide') void hide(m)
  if (m && key === 'del') void delMsg(m)
  if (m && key === 'report') report(m)
}
// a picture or a name opens a card (docs/PROFILE_MOMENTS_DESIGN.md §5): the
// store's for the staff, a member's for a customer; a customer with no page
// in the community is only picked, as before
const cardOf = ref<{ kind: 'store' } | { kind: 'person'; m: GroupMsg } | null>(null)
function who(m: GroupMsg) {
  picked.value = 0
  if (m.who.kind === 'staff' && view.value?.slug) { cardOf.value = { kind: 'store' }; return }
  if (m.who.kind === 'customer' && m.who.handle) { cardOf.value = { kind: 'person', m }; return }
  pick(m)
}
function cardHide() {
  const c = cardOf.value
  cardOf.value = null
  if (c?.kind === 'person') void hide(c.m)
}
function cardUnhide() {
  const c = cardOf.value
  cardOf.value = null
  if (c?.kind === 'person') void unhide(c.m.who.handle)
}

// ---- cards: open, claim ----
function go(v: CardView) { const to = cardLink(v); if (to) void router.push(to) }
const claiming = ref('')
async function claim(m: GroupMsg, v: CardView) {
  if (!v.slug || claiming.value) return
  tap(m)
  claiming.value = cardKey(v)
  try {
    await claimFromCard(v.slug, v.id, 'chat', '')
    const r = await lookCards({ kind: 'customer' }, [{ k: v.k, id: v.id, b: v.b }], [])
    if (r.cards[0] && m.cards) m.cards = m.cards.map(x => cardKey(x) === cardKey(v) ? r.cards[0] : x)
  } catch (e) { notice.value = groupError(e) } finally { claiming.value = '' }
}

// A card or a perk the member opened: an order of theirs within a day is one the group brought (§9.6).
const tapped = new Set<number>()
function tap(m: GroupMsg) {
  if (tapped.has(m.seq) || m.mine) return
  tapped.add(m.seq)
  void tapGroupMsg(gid.value, m.seq).catch(() => null)
}

// ---- perks: claim a coupon, grab in a rush, be reminded, vote (§8.3) ----
const perkBusy = ref(0)
function putPerks(ps: PerkView[]) {
  for (const p of ps) for (const m of list.value) if (m.perk?.id === p.id) m.perk = p
}
async function refreshPerks(ids: number[]) {
  if (!ids.length) return
  const r = await groupPerks(ids).catch(() => null)
  if (r) putPerks(r.perks)
}
const dueAsked = new Set<number>()
async function perkAct(m: GroupMsg, what: string, arg?: unknown) {
  const p = m.perk
  if (!p || (perkBusy.value && what !== 'due')) return
  if (what === 'due') {
    // a rush's time came: read it again once (and again after 3 seconds if the clock here runs early)
    if (dueAsked.has(p.id)) return
    dueAsked.add(p.id)
    await refreshPerks([p.id])
    window.setTimeout(() => dueAsked.delete(p.id), 3000)
    return
  }
  tap(m)
  if (what === 'use') { void router.push(storePath(p.slug)); return }
  if (what === 'run') {
    // a 商家拼单: its page, where one orders in it or sees one's order (SJ13, SJ15)
    if (p.run) void router.push(`/go/${p.run.code}`)
    return
  }
  perkBusy.value = p.id
  try {
    if (what === 'claim') {
      await claimGroupPerk(p.id)
      notice.value = t('grp.pk.got', { what: p.name || couponTitle({ kind: p.coupon_kind ?? '', value: p.value ?? 0, threshold: p.threshold ?? 0 }, p.currency ?? '') })
      await refreshPerks([p.id])
    } else if (what === 'remind') {
      await remindGroupPerk(p.id, !!arg)
      m.perk = { ...p, reminded: !!arg }
    } else if (what === 'vote') {
      m.perk = await voteGroupPoll(p.id, arg as number[])
    }
  } catch (e) {
    notice.value = groupError(e)
    await refreshPerks([p.id])
  } finally { perkBusy.value = 0 }
}
// ---- polls of a group customers made (docs/USER_GROUP_DESIGN.md §11.1): started
// from "+", voted and ended on their cards ----
const pollForm = ref(false), pollSending = ref(false), pollError = ref(''), pollBusy = ref(0)
let pollClient = ''
function openPoll() {
  plus.value = false
  if (!canSend.value) return
  // the first words asked first, as before any message
  if (me.value?.gate?.length) { gateThen = openPoll; void openGate(); return }
  pollError.value = ''; pollClient = clientId(); pollForm.value = true
}
// What stops a poll is said in its form, where it can be put right; sent
// again, it is the same message.
async function startPoll(p: OwnPollIn) {
  if (pollSending.value) return
  if (wait.value > 0) { pollError.value = t('grp.wait', { n: wait.value }); return }
  pollSending.value = true; pollError.value = ''
  const g = gid.value, client_id = pollClient
  try {
    formSent(g, await outbox.inTurn(g, () => sendToGroup(g, { kind: 'poll', poll: p, client_id })))
    if (client_id === pollClient) pollForm.value = false
  } catch (e) {
    if (client_id === pollClient) pollError.value = formRefused(g, e) || oops(e)
  } finally { pollSending.value = false }
}
// A poll or a group order goes in the group's turn, after what was written
// before it, and the group's pause starts after it as after any message
// (review d70f746 F10b-8).
function formSent(g: number, o: { r: GroupMsg; slow: number }) {
  touched()
  if (!alive || g !== gid.value) return
  add([o.r]); toBottom()
  if (o.slow > 0) showWait(o.slow)
}
function formRefused(g: number, e: unknown): string {
  const n = waitIn(e)
  if (n > 0 && alive && g === gid.value) showWait(n)
  return n > 0 ? t('grp.wait', { n }) : ''
}
function putPolls(ps: OwnPoll[]) {
  for (const p of ps) for (const m of list.value) if (m.poll?.id === p.id) m.poll = p
}
async function refreshPolls(ids: number[]) {
  const g = gid.value
  if (!ids.length || !own.value) return
  const r = await ownPolls(g, ids).catch(() => null)
  if (r && g === gid.value) putPolls(r.polls)
}
async function pollAct(m: GroupMsg, what: string, arg?: unknown) {
  const p = m.poll
  if (!p) return
  if (what === 'due') { await refreshPolls([p.id]); return }
  if (pollBusy.value) return
  pollBusy.value = p.id
  try {
    m.poll = what === 'end' ? await endOwnPoll(p.id) : await voteOwnPoll(p.id, arg as number[])
  } catch (e) {
    notice.value = oops(e)
    await refreshPolls([p.id])
  } finally { pollBusy.value = 0 }
}
// The polls still open on the page are read again every 20 seconds while it is seen: the counts move.
const openPolls = computed(() => list.value.flatMap(m => m.poll?.state === 'open' ? [m.poll.id] : []))
let pollTimer = 0
watch(() => openPolls.value.join(','), ids => {
  clearInterval(pollTimer)
  if (ids) pollTimer = window.setInterval(() => { if (document.visibilityState === 'visible') void refreshPolls(openPolls.value.slice(-20)) }, 20000)
}, { immediate: true })
onBeforeUnmount(() => clearInterval(pollTimer))
// ---- group orders of a group customers made (docs/USER_GROUP_DESIGN.md §11.2): started
// from "+", opened from their cards (the page of each is /group-orders/:id) ----
const GroupOrderForm = defineAsyncComponent(() => import('./GroupOrderForm.vue'))
const gorderForm = ref(false), gorderSending = ref(false), gorderErr = ref('')
// the ones not settled yet that stop another, each a way to it (review bea0966 F18+F19-6)
const gorderMine = ref<GOrderOpen[]>([])
let gorderClient = ''
function openGOrder() {
  plus.value = false
  if (!canSend.value) return
  if (me.value?.gate?.length) { gateThen = openGOrder; void openGate(); return }
  gorderErr.value = ''; gorderMine.value = []; gorderClient = clientId(); gorderForm.value = true
}
// What stops it is said in its form; sent again, it is the same message. Its
// starter goes on to its page, to add what they want themselves.
async function startGOrder(o: GOrderIn) {
  if (gorderSending.value) return
  if (wait.value > 0) { gorderErr.value = t('grp.wait', { n: wait.value }); return }
  gorderSending.value = true; gorderErr.value = ''; gorderMine.value = []
  const g = gid.value, client_id = gorderClient
  try {
    formSent(g, await outbox.inTurn(g, () => sendToGroup(g, { kind: 'gorder', gorder: o, client_id })))
    if (client_id === gorderClient) gorderForm.value = false
  } catch (e) {
    if (client_id === gorderClient) { gorderErr.value = formRefused(g, e) || gorderError(e); gorderMine.value = gorderOpenOf(e) }
  } finally { gorderSending.value = false }
}
function putGOrders(cs: GOrderCard[]) {
  for (const c of cs) for (const m of list.value) if (m.gorder?.id === c.id) m.gorder = c
}
async function refreshGOrders(ids: number[]) {
  const g = gid.value
  if (!ids.length || !own.value) return
  const r = await groupOrderCards(g, ids).catch(() => null)
  if (r && g === gid.value) putGOrders(r.group_orders)
}
function gorderAct(m: GroupMsg, what: 'open' | 'due') {
  if (!m.gorder) return
  if (what === 'due') void refreshGOrders([m.gorder.id])
  else void router.push(`/group-orders/${m.gorder.id}`)
}
// a request to pay an order (docs/PAY_FOR_ME_DESIGN.md §5): the card as the
// server answered, or what changed in the group read again
const PayAskOrders = defineAsyncComponent(() => import('../payfor/PayAskOrders.vue'))
const payAsking = ref(false)
function askMoved(m: GroupMsg, c?: PayAskCard) {
  if (c && m.cards?.length) m.cards = [{ ...m.cards[0], ask: c }]
  else void load(true)
}
// Those not ordered yet (taking goods, waiting for their starter) are read
// again every 20 seconds while the page is seen: people add, the starter orders.
const liveGOrders = computed(() => list.value.flatMap(m => m.gorder && (m.gorder.state === 'open' || m.gorder.state === 'closed') ? [m.gorder.id] : []))
let gorderTimer = 0
watch(() => liveGOrders.value.join(','), ids => {
  clearInterval(gorderTimer)
  if (ids) gorderTimer = window.setInterval(() => { if (document.visibilityState === 'visible') void refreshGOrders(liveGOrders.value.slice(-20)) }, 20000)
}, { immediate: true })
onBeforeUnmount(() => clearInterval(gorderTimer))
// While a rush runs, what is left is read again every 5 seconds (only while the page is seen).
const running = computed(() => list.value.flatMap(m => m.perk?.kind === 'rush' && m.perk.state === 'ok' ? [m.perk.id] : []))
let rushTimer = 0
watch(() => running.value.join(','), ids => {
  clearInterval(rushTimer)
  if (ids) rushTimer = window.setInterval(() => { if (document.visibilityState === 'visible') void refreshPerks(running.value) }, 5000)
}, { immediate: true })
// the joining gift, with the welcome
const gift = computed(() => view.value?.gift)
const giftLine = computed(() => gift.value ? couponTitle(gift.value, gift.value.currency) : '')

// ---- the group's info (§8.6) ----
const info = ref(route.query.info === '1'), busy = ref(false)
async function setNotify(on: boolean) {
  if (!view.value) return
  busy.value = true
  try { await groupNotify(gid.value, on); view.value.me.notify = on } catch (e) { notice.value = groupError(e) } finally { busy.value = false }
}
async function leave() {
  if (!window.confirm(t('grp.leave_confirm'))) return
  try { await leaveGroup(gid.value); await router.replace('/messages') } catch (e) { notice.value = groupError(e) }
}
async function unhide(handle?: string) {
  if (!handle) return
  try {
    await unhideInGroup(gid.value, handle)
    ready.value = false
    await load()
  } catch (e) { notice.value = groupError(e) }
}
function reportGroup() { info.value = false; reporting.value = { seq: 0, title: t('grp.report_group_title') } }
// 群二维码 (2026-12-20): a member passes the group's QR card on; those who join by it come as shared
const sharing = ref(false)
const canShareGroup = computed(() => !!view.value?.me.member && view.value.group.status === 'active' && !!view.value.code)
function openShare() { info.value = false; sharing.value = true }

// ---- showing ----
// the days and the runs of one sender (§6.3)
const lay = computed(() => layout(list.value, m => Date.parse(m.sent_at),
  m => m.kind === 'deleted' || m.kind === 'perk' || m.kind === 'post' || m.kind === 'sys' ? '' : m.mine ? 'me' : `${m.who.kind}:${m.who.handle ?? m.who.name}`))
// pictures full screen: those every member can see
const picAt = ref(-1)
const pics = computed<ViewPic[]>(() => list.value.filter(m => m.kind === 'image' && m.image && !m.image.startsWith('blob:') && m.status !== 'pending')
  .map(m => ({ key: String(m.seq), src: groupImageUrl(m.image!), at: m.sent_at, who: m.mine ? t('ix.me') : m.who.name })))
function viewPic(m: GroupMsg) { picAt.value = pics.value.findIndex(p => p.key === String(m.seq)) }
function locate(key: string) { picAt.value = -1; scroll.reveal(`[data-seq="${key}"]`) }
// the words not sent stay on this device (§6.5)
let draftTimer = 0
watch(draft, v => { if (!gid.value) return; clearTimeout(draftTimer); draftTimer = window.setTimeout(() => setDraft(`group:${gid.value}`, v), 300) })
onBeforeUnmount(() => { if (gid.value) { clearTimeout(draftTimer); setDraft(`group:${gid.value}`, draft.value) } })
// the welcome stands where the member came in: after what was said before
const welcomeAt = computed(() => {
  const j = me.value?.joined_at
  if (!j || !(view.value?.welcome || view.value?.gift)) return -1
  const i = list.value.findIndex(m => m.sent_at >= j)
  return i < 0 ? list.value.length : i
})
const welcomeRefs = computed(() => (view.value?.welcome?.cards ?? []).map(v => ({ k: v.k, id: v.id, b: v.b })))
const welcomeViews = computed(() => Object.fromEntries((view.value?.welcome?.cards ?? []).map(v => [cardKey(v), v])))
const noticeRefs = computed(() => (view.value?.notice?.cards ?? []).map(v => ({ k: v.k, id: v.id, b: v.b })))
const noticeViews = computed(() => Object.fromEntries((view.value?.notice?.cards ?? []).map(v => [cardKey(v), v])))
const brand = computed(() => view.value?.group.brand.name ?? '')
const closed = computed(() => {
  const v = view.value
  if (!v) return ''
  // a group customers made, closed over its members: they read it for a while yet
  if (!v.me.member) return v.group.kind === 'own' && v.me.why === 'dissolved' ? t('grp.why.dissolved') : t('grp.left_note')
  return v.me.can_send ? '' : v.group.kind === 'own' ? ownWhy(v.me) : whyLine(v.me)
})
// ---- a group customers made: its settings, and what waits for its owner ----
function openInfo() {
  if (own.value) void router.push(`/groups/${gid.value}/settings`)
  else info.value = true
}
// "群资料" asked for by the address (the inbox's "about"), also beside the
// group already open. The word leaves the address, so that it can be asked
// for again (review d70f746 F10b-9).
function askedInfo() {
  if (own.value) { info.value = false; void router.replace(`/groups/${gid.value}/settings`); return }
  info.value = true
  const query = { ...route.query }
  delete query.info
  void router.replace({ query, hash: route.hash })
}
watch(() => route.query.info, v => { if (v === '1' && view.value) askedInfo() })
const offerBusy = ref(false)
async function answerOffer(accept: boolean) {
  if (offerBusy.value || (accept && !window.confirm(t('ug.offer_confirm')))) return
  offerBusy.value = true
  try { await answerOwnOffer(gid.value, accept); state = ''; await load() } catch (e) { notice.value = ownError(e) } finally { offerBusy.value = false }
}
// a meetup's group: kept, or the member stays (MeetupGroupBar)
function meetupChanged() { state = ''; void load() }
async function takeBackOffer() {
  if (offerBusy.value) return
  offerBusy.value = true
  try { await offerOwnGroup(gid.value, ''); state = ''; await load() } catch (e) { notice.value = ownError(e) } finally { offerBusy.value = false }
}
function goBack() { if (window.history.state?.back) router.back(); else void router.replace('/messages') }
// the group's home, at a post the line in the chat told of (docs/PROFILE_MOMENTS_DESIGN.md §7.1, §7.4)
// the group's home is its members', while the group runs: someone who left
// (the chat still opens, with the way back in) or a member of a group since
// closed gets the group's info here instead, as before there was a home; the
// home answered them "你不在这个群里" over an empty cover (review 21f1e0c F10b-6)
const hasHome = computed(() => !!view.value?.me.member && view.value.group.status === 'active')
function toHome(post = 0) {
  if (own.value) { openInfo(); return }
  if (!hasHome.value) { info.value = true; return }
  homeDot.value = false; void router.push(groupHomePath(gid.value, post))
}
// the writer's "不同意" to the store picking their message (§7.5)
async function refuse(m: GroupMsg) {
  if (!window.confirm(t('gh.pick_no_confirm'))) return
  try { await refusePick(gid.value, m.seq); m.picked = false } catch (e) { notice.value = groupError(e) }
}
</script>

<template>
  <div class="phone chatpage warm gchat" data-testid="group-chat">
    <header class="ch-bar gc-bar">
      <button :aria-label="t('back')" data-testid="gc-back" @click="goBack">
        <svg class="rtl-flip" viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
      <!-- the group's picture: the brand's with "群" (docs/PROFILE_MOMENTS_DESIGN.md §7.1); it and the name open the group's home -->
      <!-- a group customers made: its members' faces, and its settings behind them -->
      <button v-if="view && own" type="button" class="gc-ava own" :aria-label="t('ug.settings')" :title="t('ug.settings')" data-testid="gc-ava" @click="openInfo">
        <GroupAva :name="view.group.name" :avatar="view.group.avatar" :faces="view.group.faces" :size="36" /></button>
      <button v-else-if="view" type="button" class="gc-ava" :aria-label="t('gh.title')" :title="t('gh.title')" data-testid="gc-ava" @click="toHome()">
        <img v-if="view.group.brand.logo" :src="view.group.brand.logo" alt="" /><i v-else>{{ [...view.group.brand.name][0] }}</i><b>{{ t('grp.mark') }}</b>
        <span v-if="homeDot" class="gc-dot" :aria-label="t('gh.home_new')" data-testid="gc-home-dot"></span></button>
      <b v-if="view" class="ch-ttl gc-ttl" role="button" tabindex="0" data-testid="gc-ttl" @click="toHome()" @keydown.enter="toHome()"><span data-testid="gc-name">{{ view.group.name }}</span>
        <small v-if="own">{{ t('grp.members', { n: view.group.members }) }}</small>
        <small v-else>{{ t('grp.members', { n: view.group.members }) }} · {{ speakLine(view.group.speak) }}</small></b>
      <b v-else>{{ t('grp.title') }}</b>
      <button v-if="view" class="gc-more" :aria-label="t(own ? 'ug.settings' : 'gh.settings')" data-testid="gc-info" @click="openInfo">
        <svg viewBox="0 0 24 24" width="22" height="22" fill="currentColor"><circle cx="5" cy="12" r="1.8" /><circle cx="12" cy="12" r="1.8" /><circle cx="19" cy="12" r="1.8" /></svg>
        <span v-if="isAdmin && ownInfo?.requests" class="gc-dot" data-testid="gc-req-dot"></span></button>
    </header>
    <button v-if="view?.notice" type="button" class="gc-notice" :class="{ lit: noticeNew }" data-testid="gc-notice" @click="noticeOpen = !noticeOpen; noticeNew = false">
      <b>📢 {{ t('grp.notice') }}</b><span :class="{ full: noticeOpen }">{{ view.notice.text }}</span></button>
    <div v-if="noticeOpen && noticeRefs.length" class="gc-notice-cards"><CardMessage :refs="noticeRefs" :views="noticeViews" viewer="customer" :mine="false" @go="go" /></div>
    <!-- a group customers made: those who ask to come in, and the group offered to one of its members -->
    <router-link v-if="isAdmin && ownInfo?.requests" :to="`/groups/${gid}/requests`" class="gc-own-bar" data-testid="gc-requests">
      <span>{{ t('ug.req_bar', { n: ownInfo.requests }) }}</span><b class="rtl-flip" aria-hidden="true">›</b></router-link>
    <div v-if="ownInfo?.transfer" class="gc-own-bar" data-testid="gc-offer" :data-to-me="ownInfo.transfer.to_me">
      <template v-if="ownInfo.transfer.to_me">
        <span>{{ t('ug.offer_to_me', { name: ownInfo.transfer.name }) }}</span>
        <button type="button" class="btn small primary" :disabled="offerBusy" data-testid="gc-offer-yes" @click="answerOffer(true)">{{ t('ug.offer_yes') }}</button>
        <button type="button" class="btn small" :disabled="offerBusy" data-testid="gc-offer-no" @click="answerOffer(false)">{{ t('ug.offer_no') }}</button>
      </template>
      <template v-else>
        <span>{{ t('ug.offer_wait', { name: ownInfo.transfer.name }) }}</span>
        <button type="button" class="btn small" :disabled="offerBusy" data-testid="gc-offer-back" @click="takeBackOffer">{{ t('ug.offer_back') }}</button>
      </template>
    </div>
    <MeetupGroupBar v-if="meetupInfo" :gid="gid" :info="meetupInfo" :owner="ownInfo?.role === 'owner'"
      @changed="meetupChanged" @left="router.replace('/messages')" @say="notice = $event" />
    <div v-if="error || (!ready && live.error.value)" class="banner bad" style="margin:12px" data-testid="gc-error">{{ error || live.error.value }}</div>
    <div v-if="notice" class="banner" style="margin:8px 12px 0" data-testid="gc-notice-line" @click="notice = ''">{{ notice }}</div>

    <div v-if="view" class="cpane">
      <div class="ix-wrap">
      <div ref="box" class="cp-list gc-list" role="log" :aria-label="view.group.name" data-testid="gc-list" data-voices @click.self="picked = 0">
        <button v-if="more" type="button" class="btn link small gc-older" data-testid="gc-older" @click="scroll.older()">{{ t('grp.more') }}</button>
        <div v-else-if="own" class="gm-tip" data-testid="gc-own-tip">{{ view.history_days > 0 ? t('grp.history_note', { n: view.history_days }) : t('ug.history_none') }} · {{ t('ug.own_tip') }}</div>
        <div v-else class="gm-tip">{{ t('grp.history_note', { n: view.history_days }) }}</div>
        <div v-if="meetupInfo?.pre_until" class="gm-tip gc-pre-line" data-testid="gc-pre-line">{{ t('ug.mt.pre_line', { until: preAt(meetupInfo.pre_until) }) }}</div>
        <template v-for="(m, i) in list" :key="m.seq">
          <div v-if="i === welcomeAt" class="gc-welcome" data-testid="gc-welcome">
            <small>{{ t('grp.welcome_tip') }}</small><p v-if="view.welcome">{{ view.welcome.text }}</p>
            <CardMessage v-if="welcomeRefs.length" :refs="welcomeRefs" :views="welcomeViews" viewer="customer" :mine="false" @go="go" />
            <div v-if="gift" class="gc-gift" :class="gift.status" data-testid="gc-gift" :data-status="gift.status">
              <b>🎁 {{ t('grp.gift_got', { what: giftLine }) }}</b>
              <span>{{ gift.status === 'used' ? t('grp.gift_used') : gift.status === 'expired' ? t('grp.gift_expired') : t('grp.gift_until', { d: new Date(gift.expires_at).toLocaleDateString() }) }}</span>
              <router-link v-if="gift.status === 'unused' && view.slug" :to="storePath(view.slug)" data-testid="gc-gift-use">{{ t('cm.use') }}</router-link>
            </div>
          </div>
          <div v-if="lay.day[i]" class="ix-day" :data-day="lay.day[i]">{{ lay.day[i] }}</div>
          <div v-if="m.seq === newSeq" class="ix-new" data-new data-testid="gc-new-line">{{ newCount > 1 ? t('ix.new_line', { n: newCount }) : t('ix.new_line_1') }}</div>
          <GroupBubble :m="m" viewer="customer" :side="side" :brand="brand" :logo="view.group.brand.logo" :on="picked === m.seq" :busy="claiming" :cont="!lay.head[i]" :links="own" @link="openOutside"
            :seen="!!m.mine && m.seq <= storeRead" :data-react-new="m.mine && reactsNew(m.reacts) ? m.seq : null"
            :perk-busy="(!!m.perk && perkBusy === m.perk.id) || (!!m.poll && pollBusy === m.poll.id)" :reedit="!!unsentWords[m.seq]" @pick="pick(m)" @who="who(m)" @go="v => { tap(m); go(v) }" @claim="v => claim(m, v)"
            @sticker="v => (bigMsg = v)" @perk="(w, a) => perkAct(m, w, a)" @poll="(w, a) => pollAct(m, w, a)" @gorder="w => gorderAct(m, w)" @ask="c => askMoved(m, c)" @view="viewPic(m)" @react="e => acts.react(m, e)" @reedit="reedit(m)" @post="id => toHome(id)" @refuse="refuse(m)" @appeal="appeal(m)" @drop="dropVideo(m)"
            @contextmenu="acts.hasMenu(m) && press.menu($event, m)" @touchstart.passive="acts.hasMenu(m) && press.start($event, m)" @touchmove.passive="press.move($event)"
            @touchend="press.end($event)" @touchcancel="press.end()">
            <div v-if="picked === m.seq" class="gc-acts" data-testid="gc-acts">
              <button v-if="canSend" type="button" data-testid="gc-answer" @click="answer(m)">{{ t('grp.reply') }}</button>
              <button v-if="recallable(m)" type="button" data-testid="gc-recall" @click="picked = 0; acts.recall([m])">{{ t('ix.a_recall') }}</button>
              <button v-if="!m.mine && m.who.kind === 'customer'" type="button" data-testid="gc-hide" @click="hide(m)">{{ t('grp.hide') }}</button>
              <button v-if="canDelete(m)" type="button" class="bad" data-testid="gc-del" @click="delMsg(m)">{{ t('ug.del_msg') }}</button>
              <button v-if="canReport(m)" type="button" class="bad" data-testid="gc-report" @click="report(m)">{{ t('grp.report') }}</button>
              <button v-if="canReact(m) || copyOf(m)" type="button" data-testid="gc-more" :aria-label="t('ix.a_actions')" :title="t('ix.a_actions')" @click.stop="openMenu($event, m)">⋯</button>
            </div>
          </GroupBubble>
        </template>
        <div v-if="welcomeAt === list.length" class="gc-welcome" data-testid="gc-welcome">
          <small>{{ t('grp.welcome_tip') }}</small><p v-if="view.welcome">{{ view.welcome.text }}</p>
          <CardMessage v-if="welcomeRefs.length" :refs="welcomeRefs" :views="welcomeViews" viewer="customer" :mine="false" @go="go" />
          <div v-if="gift" class="gc-gift" :class="gift.status" data-testid="gc-gift" :data-status="gift.status">
            <b>🎁 {{ t('grp.gift_got', { what: giftLine }) }}</b>
            <span>{{ gift.status === 'used' ? t('grp.gift_used') : gift.status === 'expired' ? t('grp.gift_expired') : t('grp.gift_until', { d: new Date(gift.expires_at).toLocaleDateString() }) }}</span>
            <router-link v-if="gift.status === 'unused' && view.slug" :to="storePath(view.slug)" data-testid="gc-gift-use">{{ t('cm.use') }}</router-link>
          </div>
        </div>
        <GroupBubble v-for="p in pendingHere" :key="p.m.client_id" :m="p.m" viewer="customer" :side="side" :brand="brand" :state="p.state"
          @pick="p.state === 'failed' && post(p)" />
        <div v-for="it in videos.going.value" :key="it.cid" class="gc-going" data-testid="gc-video-going"><ChatVideoBubble :it="it" /></div>
        <div v-if="canSend && view.me.slow_secs > 0" class="gm-tip gc-slow">{{ t(own ? 'ug.slow_tip' : 'grp.slow_tip', { n: view.me.slow_secs }) }}</div>
      </div>
      <div v-if="scroll.floatDay.value" class="ix-day ix-float" aria-hidden="true">{{ scroll.floatDay.value }}</div>
      <JumpDown :show="!scroll.atBottom.value" :count="scroll.unseen.value" :at="ats.length" :reacts="newReacts" @down="scroll.toBottom(true)" @at="nextAt" @react="rx.go()" />
      </div>

      <div v-if="closed" class="cp-blocked gc-closed" data-testid="gc-closed" :data-why="view.me.member ? view.me.why : 'left'">
        {{ closed }}
        <router-link v-if="view.me.why === 'need_order' && view.slug" :to="storePath(view.slug)" data-testid="gc-go-order">{{ t('grp.go_order') }}</router-link>
        <router-link v-else-if="!view.me.member && view.code && view.group.status === 'active'" :to="`/g/${view.code}`" data-testid="gc-join-again">{{ t('grp.join_again') }}</router-link>
      </div>
      <template v-else>
        <div v-if="answering || atStore" class="gc-answering" data-testid="gc-answering">
          <span v-if="answering">{{ t('grp.answering', { name: answering.who.name }) }}：{{ quoteLine(quoteOf(answering)) }}</span>
          <span v-else>{{ t('grp.at_store_on') }}</span>
          <button type="button" class="btn link small" :aria-label="t('close')" @click="answering = null; atStore = false">×</button>
        </div>
        <div v-if="own && (ats2.length || atAll)" class="gc-ats" data-testid="gc-ats">
          <button v-if="atAll" type="button" data-testid="gc-at-chip" data-all @click="atAll = false">@{{ t('ug.everyone') }} ×</button>
          <button v-for="(a, i) in ats2" :key="a.handle" type="button" data-testid="gc-at-chip" @click="ats2.splice(i, 1)">@{{ a.name }} ×</button>
        </div>
        <StickerSuggest v-if="!stk && wait <= 0" :side="side" :text="draft" @pick="suggested" />
        <div v-if="stk" class="cp-stkwrap"><StickerPanel :side="side" @send="sendStk" @emoji="putEmoji" @locked="stkLocked" @close="stk = false" /></div>
        <div v-if="plus" class="gc-plus" data-testid="gc-plus-menu">
          <label class="gc-plus-it"><input type="file" accept="image/*" multiple hidden data-testid="gc-file" @change="pickImage" />🖼 {{ t('ch.pic') }}</label>
          <button v-if="view.video" type="button" class="gc-plus-it" data-testid="gc-video" @click="askVideo">🎬 {{ t('grp.v.menu') }}</button>
          <button v-if="view.slug" type="button" class="gc-plus-it" data-testid="gc-cards" @click="plus = false; picking = true">🛍 {{ t('cm.tab_item') }}</button>
          <button v-if="own" type="button" class="gc-plus-it" data-testid="gc-at" @click="openAt()">@ {{ t('ug.at_member') }}</button>
          <button v-if="own" type="button" class="gc-plus-it" data-testid="gc-poll" @click="openPoll">📊 {{ t('grp.pk.poll') }}</button>
          <button v-if="own" type="button" class="gc-plus-it" data-testid="gc-gorder" @click="openGOrder">🛒 {{ t('ug.go.title') }}</button>
          <button v-if="own && !meetupInfo" type="button" class="gc-plus-it" data-help="gc-payask" data-testid="gc-payask" @click="plus = false; payAsking = true">💰 {{ t('dfc.plus') }}</button>
          <button v-else type="button" class="gc-plus-it" :class="{ on: atStore }" data-testid="gc-at-store" @click="plus = false; atStore = !atStore">@ {{ t('grp.at_store') }}</button>
        </div>
        <!-- recording a voice message: cancel, how long, send -->
        <div v-if="recording" class="cp-box gc-box cp-rec" data-testid="gc-recording">
          <button type="button" class="btn" data-testid="gc-rec-cancel" @click="endRec(false)">{{ t('rc.cancel') }}</button>
          <span class="cp-rec-time"><i></i>{{ t('rc.rec', { t: mmss(recSec) }) }}<small>{{ t('rc.rec_hint') }}</small></span>
          <button type="button" class="btn primary" data-testid="gc-rec-send" @click="endRec(true)">{{ t('ch.send') }}</button>
        </div>
        <form v-else class="cp-box gc-box ix-box" @submit.prevent="send">
          <div class="ix-pill">
            <button type="button" class="cp-tool" :class="{ on: stk }" :title="t('stk.open')" :aria-label="t('stk.open')" :aria-expanded="stk" data-testid="gc-stickers" @click="stk = !stk; plus = false">
              <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="8.500" /><path d="M8.500 14.500a4.200 4.200 0 0 0 7 0" /><path d="M9 9.800h.01M15 9.800h.01" stroke-width="2.400" /></svg>
            </button>
            <textarea ref="input" v-model="draft" rows="1" :maxlength="GROUP_TEXT_MAX" :placeholder="wait > 0 ? t('grp.wait', { n: wait }) : t('grp.input')" :class="{ waiting: wait > 0 }"
              data-testid="gc-input" @keydown="key" @input="typed" @focus="stk = false; plus = false"></textarea>
            <button type="button" class="cp-tool" :class="{ on: plus }" :title="t('ch.more')" :aria-label="t('ch.more')" :aria-expanded="plus" data-testid="gc-plus" @click="plus = !plus; stk = false">
              <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><circle cx="12" cy="12" r="8.500" /><path d="M12 8v8M8 12h8" /></svg></button>
          </div>
          <button v-if="!draft.trim() && canVoice && wait <= 0" type="button" class="ix-send" :title="t('rc.voice')" :aria-label="t('rc.voice')" data-testid="gc-mic" @click="startRec">
            <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><rect x="9" y="3" width="6" height="11" rx="3" /><path d="M5.500 11a6.500 6.500 0 0 0 13 0M12 17.500V21" /></svg>
          </button>
          <button v-else class="ix-send" :disabled="!draft.trim() || wait > 0" :aria-label="t('ch.send')" :title="t('ch.send')" data-testid="gc-send">
            <span v-if="wait > 0" class="ix-wait">{{ wait }}s</span>
            <svg v-else class="rtl-flip" viewBox="0 0 24 24" width="22" height="22" fill="currentColor"><path d="M3.400 20.400 21 12 3.400 3.600 3.400 10l12.600 2-12.600 2z" /></svg></button>
        </form>
      </template>
    </div>

    <!-- the group's info (§8.6) -->
    <div v-if="info && view" class="sheet-mask" @click.self="info = false">
      <div class="sheet gc-info" data-testid="gc-info-sheet">
        <div class="sheet-head row between"><b>{{ t('gh.settings') }}</b><button class="btn link" @click="info = false">{{ t('close') }}</button></div>
        <div class="gc-info-body">
          <div class="gc-face">
            <span class="gc-logo"><img v-if="view.group.brand.logo" :src="view.group.brand.logo" alt="" /><i v-else>{{ [...view.group.brand.name][0] }}</i><b>{{ t('grp.mark') }}</b></span>
            <span><b>{{ view.group.name }}</b><small>{{ t('grp.members', { n: view.group.members }) }} · {{ speakLine(view.group.speak) }}</small></span>
          </div>
          <button v-if="canShareGroup" type="button" class="gc-share-row" data-testid="gc-share" @click="openShare">
            <span class="gc-share-ic" aria-hidden="true"><svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><rect x="4" y="4" width="6" height="6" rx="1" /><rect x="14" y="4" width="6" height="6" rx="1" /><rect x="4" y="14" width="6" height="6" rx="1" /><path d="M14 14h2v2M20 14v.01M18 18h2v2M14 20h2M17 17v.01" /></svg></span>
            <span class="gc-share-txt"><b>{{ t('grp.share') }}</b><small>{{ t('grp.share_h') }}</small></span>
            <span class="gc-share-go rtl-flip" aria-hidden="true">›</span>
          </button>
          <!-- the intro and the notice are on the group's home (§7.1) -->
          <router-link v-if="hasHome" :to="groupHomePath(gid)" class="gc-home-row" data-testid="gc-home"><b>{{ t('gh.title') }}</b><span class="rtl-flip" aria-hidden="true">›</span></router-link>
          <h4>{{ t('grp.my_name') }}</h4>
          <div class="row between"><span>{{ view.me.nickname || '—' }}</span><router-link to="/me/community" class="btn link small">{{ t('grp.edit_name') }}</router-link></div>
          <p class="small muted">{{ t('grp.my_name_hint') }}</p>
          <label class="row between gc-switch"><span>{{ t('grp.notify') }}</span>
            <input type="checkbox" :checked="view.me.notify" :disabled="busy" data-testid="gc-notify" @change="tickBox($event, setNotify, () => !!view?.me.notify)" /></label>
          <p class="small muted">{{ t('grp.notify_hint') }}</p>
          <router-link v-if="view.slug" class="btn block" :to="`/chat/${view.slug}`" data-testid="gc-private">{{ t('grp.private') }}</router-link>
          <h4>{{ t('grp.rules') }}</h4>
          <ol class="small gc-rules"><li>{{ t('grp.rule1') }}</li><li>{{ t('grp.rule2') }}</li><li>{{ t('grp.rule3') }}</li></ol>
          <template v-if="view.hidden.length">
            <h4>{{ t('grp.hidden') }}</h4>
            <div v-for="h in view.hidden" :key="h.handle" class="row between" data-testid="gc-hidden">
              <span>{{ h.name }}</span><button type="button" class="btn link small" data-testid="gc-unhide" @click="unhide(h.handle)">{{ t('grp.unhide') }}</button></div>
          </template>
          <button type="button" class="btn link small bad" data-testid="gc-report-group" @click="reportGroup">{{ t('grp.report_group_title') }}</button>
          <button v-if="view.me.member" type="button" class="btn block gc-leave" data-testid="gc-leave" @click="leave">{{ t('grp.leave') }}</button>
        </div>
      </div>
    </div>

    <!-- a poll to start in a group customers made (§11.1) -->
    <OwnPollForm v-if="pollForm" :busy="pollSending" :error="pollError" @close="pollForm = false" @send="startPoll" />
    <!-- a group order to start there (§11.2) -->
    <PayAskOrders v-if="payAsking && view" :to="{ group: gid }" :name="view.group.name" @close="payAsking = false" @sent="load(true)" />
    <GroupOrderForm v-if="gorderForm" :busy="gorderSending" :error="gorderErr" :mine="gorderMine" @close="gorderForm = false" @send="startGOrder" />

    <!-- whom to @ in a group customers made (§7.3) -->
    <div v-if="atPick" class="sheet-mask" @click.self="atPick = null">
      <div class="sheet gc-atpick" role="dialog" :aria-label="t('ug.at_title')" data-testid="gc-at-sheet">
        <div class="sheet-head row between"><b>{{ t('ug.at_title') }}</b><button class="btn link" @click="atPick = null">{{ t('close') }}</button></div>
        <div class="gc-info-body">
          <input v-model="atPick.q" type="search" maxlength="20" :placeholder="t('ug.at_search')" data-testid="gc-at-q" />
          <button v-if="isAdmin && !atPick.q" type="button" class="gc-at-row" :disabled="!ownInfo?.at_all_left" data-testid="gc-at-all" @click="pickAll">
            <span class="ug-face all">@</span><span><b>{{ t('ug.everyone') }}</b><small>{{ t('ug.at_all_left', { n: ownInfo?.at_all_left ?? 0 }) }}</small></span></button>
          <button v-for="m in atShown" :key="m.handle" type="button" class="gc-at-row" data-testid="gc-at-one" :data-handle="m.handle" @click="pickAt(m)">
            <span class="ug-face">{{ [...m.name][0] }}</span><span><b>{{ m.name }}</b><small v-if="m.role !== 'member'">{{ t(m.role === 'owner' ? 'ug.owner' : 'ug.admin') }}</small></span></button>
          <p v-if="view?.own?.members_hidden && !isAdmin" class="small muted">{{ t('ug.at_hidden') }}</p>
        </div>
      </div>
    </div>

    <!-- the first words: as in the community (docs/FEED_PLAZA_DESIGN.md §8.1) -->
    <div v-if="gate.open" class="sheet-mask" @click.self="gate.open = false">
      <form class="sheet gc-gate" data-testid="community-gate" @submit.prevent="passGate">
        <div class="sheet-head"><b>{{ t('fd.gate_title') }}</b></div>
        <div class="gc-info-body">
          <label class="row"><input v-model="gate.age" type="checkbox" data-testid="gate-age" /> {{ t('fd.gate_age', { n: gate.age_min }) }}</label>
          <label class="row"><input v-model="gate.rules" type="checkbox" data-testid="gate-rules" /> {{ t('fd.gate_rules') }}</label>
          <label class="field"><span class="small">{{ t('fd.gate_name') }}</span>
            <input v-model="gate.nickname" maxlength="20" :placeholder="t('fd.gate_name_ph')" data-testid="gate-name" /></label>
          <div v-if="gate.error" class="banner bad small">{{ gate.error }}</div>
          <button class="btn primary block" :disabled="!gate.age || !gate.rules" data-testid="gate-ok">{{ t('fd.gate_ok') }}</button>
        </div>
      </form>
    </div>

    <CardPicker v-if="picking && view" mode="customer" :slug="view.slug" @send="sendCards" @close="picking = false" />
    <PhotoSend v-if="photos && view" :files="photos" :to="view.group.name" @close="photos = null" @send="sendPhotos" />
    <MediaViewer v-if="picAt >= 0 && pics.length" :pics="pics" :start="picAt" :title="view?.group.name" @close="picAt = -1" @locate="locate" />
    <StickerBig v-if="bigMsg" :view="bigMsg" :side="side" :send="canSend" :send-label="t('stk.send_same')" @send="sendSame" @locked="stkLocked" @close="bigMsg = null" />
    <GroupShare v-if="sharing && view && canShareGroup" :brand="view.group.brand.name" :logo="view.group.brand.logo" :group="view.group.name"
      :line="t('grp.entry_members', { n: view.group.members })" :gift="view.join_gift ? couponTitle(view.join_gift, view.join_gift.currency) : ''"
      :codes="[{ code: view.code, label: '', hint: '' }]" from="share" @close="sharing = false" />
    <input ref="videoIn" type="file" accept="video/*,.mov,.mkv,.m4v" hidden data-testid="gc-video-file" @change="videos.picked" />
    <ChatVideoPick v-if="videos.looking.value" :it="videos.looking.value" @sent="videos.sent" @close="videos.looking.value = null" />
    <div v-if="appealing" class="sheet-mask" @click.self="appealing = null">
      <form class="sheet grp-report" data-testid="gc-appeal" @submit.prevent="sendAppeal">
        <div class="sheet-head row between"><b>{{ t('grp.v.appeal_title') }}</b><button type="button" class="btn link" @click="appealing = null">{{ t('close') }}</button></div>
        <div class="grp-report-body">
          <p class="muted small" style="margin:0">{{ t('grp.v.appeal_hint') }}</p>
          <textarea v-model="appealText" rows="3" maxlength="300" :placeholder="t('grp.v.appeal_ph')" data-testid="gc-appeal-text"></textarea>
          <button class="btn primary block" :disabled="appealBusy" data-testid="gc-appeal-send">{{ t('grp.v.appeal_send') }}</button>
        </div>
      </form>
    </div>
    <GroupReport v-if="reporting" :title="reporting.title" :video="reporting.video" :send="sendReport" @close="reporting = null" @done="reporting = null; notice = t('grp.report_done')" />
    <StoreCard v-if="cardOf?.kind === 'store' && view" :slug="view.slug" :brand="view.group.brand_id" :name="brand" :logo="view.group.brand.logo" @close="cardOf = null" />
    <PersonCard v-if="cardOf?.kind === 'person'" :handle="cardOf.m.who.handle!" :name="cardOf.m.who.name" :avatar="cardOf.m.who.avatar" :group="gid" :own="own"
      @close="cardOf = null" @hide="cardHide" @unhide="cardUnhide" @note="v => (notice = v)">
      <!-- the owner and the admins: what they may do to this member is on the list of members (§8) -->
      <router-link v-if="isAdmin && !cardOf.m.mine" class="pf-btn line" :to="{ path: `/groups/${gid}/members`, query: { who: cardOf.m.who.handle } }" data-testid="pf-manage">{{ t('ug.manage_member') }}</router-link>
    </PersonCard>
    <MsgMenu v-if="msgMenu" :anchor="msgMenu.at" :note="receiptNote(msgMenu.m)" :react="canReact(msgMenu.m)" :mine-emoji="myEmoji(msgMenu.m)" :reply="canAnswer(msgMenu.m)" :copy="!!copyOf(msgMenu.m)"
      :recall="recallable(msgMenu.m)" :items="menuItems(msgMenu.m)"
      @react="e => msgMenu && acts.react(msgMenu.m, e)" @reply="msgMenu && menuAnswer(msgMenu.m)" @copy="msgMenu && acts.copy(msgMenu.m)" @recall="msgMenu && acts.recall([msgMenu.m])"
      @pick="menuPick" @close="msgMenu = null" />
    <div v-if="toast" class="ix-toast" role="status" data-testid="gc-toast">{{ toast }}</div>
  </div>
</template>

<style>
.gchat { background: var(--bg); }
.gchat .gc-bar { background: var(--red-bg); color: #fff; border-bottom: 0; height: 58px; }
.gchat .gc-bar > button, .gchat .gc-bar .ch-ttl small { color: #fff; }
.gchat .gc-bar .ch-ttl small { opacity: .85; }
.gc-ava { position: relative; width: 36px; height: 36px; flex: none; border-radius: 10px; border: 0; padding: 0; background: rgba(255, 255, 255, .18); color: #fff; display: grid; place-items: center; cursor: pointer; font-size: 16px; font-weight: 700; margin-inline-end: 8px; }
.gc-ava img { width: 100%; height: 100%; object-fit: cover; border-radius: inherit; }
.gc-ava i { font-style: normal; }
.gc-dot { position: absolute; top: -3px; inset-inline-end: -3px; width: 10px; height: 10px; border-radius: 50%; background: #ff3b30; border: 2px solid var(--red, #a02c20); }
.gc-ava b { position: absolute; inset-inline-end: -5px; bottom: -4px; background: var(--gold); color: var(--red); font-size: 9px; line-height: 13px; padding: 0 3px; border-radius: 4px; }
.gc-ava.own { background: none; border-radius: 9px; overflow: hidden; }
.gc-more { position: relative; }
.gc-own-bar { flex: none; display: flex; gap: 8px; align-items: center; padding: 8px 14px; background: #fff6dc; border-bottom: 1px solid #f1dfaa; color: #6b4a00; font-size: 13.5px; text-decoration: none; }
.gc-own-bar > span { flex: 1; min-width: 0; } .gc-own-bar > b { font-size: 18px; line-height: 1; }
.gc-ats { flex: none; display: flex; flex-wrap: wrap; gap: 6px; padding: 6px 12px; background: #fff8e8; border-top: 1px solid var(--line); }
.gc-ats button { border: 1px solid #f0c9a0; background: #fff; color: #c2410c; border-radius: 999px; padding: 2px 10px; font: inherit; font-size: 12.5px; cursor: pointer; }
.gc-atpick input { font: inherit; padding: 8px 12px; border: 1px solid var(--line); border-radius: 10px; }
.gc-at-row { display: flex; gap: 10px; align-items: center; border: 0; background: none; padding: 6px 0; font: inherit; text-align: start; cursor: pointer; color: var(--ink); }
.gc-at-row:disabled { opacity: .5; cursor: default; }
.gc-at-row > span:last-child { display: grid; } .gc-at-row small { color: var(--muted); font-size: 12px; }
.gc-ttl { cursor: pointer; min-width: 0; }
.gc-more { margin-inline-start: auto; width: 38px; height: 38px; border-radius: 50%; border: 0; background: rgba(255, 255, 255, .14); color: #fff; display: grid; place-items: center; cursor: pointer; flex: none; }
.gc-notice { flex: none; display: flex; gap: 8px; align-items: flex-start; text-align: start; border: 0; border-bottom: 1px solid var(--line); background: var(--paper); padding: 8px 14px; font: inherit; font-size: 13.5px; color: var(--ink); cursor: pointer; width: 100%; }
.gc-notice b { color: var(--red); white-space: nowrap; font-weight: 600; }
.gc-notice span { overflow: hidden; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; white-space: pre-wrap; }
.gc-notice span.full { display: block; -webkit-line-clamp: unset; }
.gc-notice.lit { background: #fff1c8; }
.gc-notice-cards { flex: none; padding: 6px 14px 10px; background: var(--paper); border-bottom: 1px solid var(--line); }
.gc-list { background: var(--bg); gap: 12px; }
.gc-older { align-self: center; }
.gc-pre-line { background: #fdeee8; color: #a0412a; }
.gc-welcome { align-self: stretch; background: #fffaf0; border: 1px dashed #e6c36a; border-radius: 12px; padding: 8px 12px; display: grid; gap: 6px; }
.gc-welcome small { color: #9a6700; font-size: 11.5px; } .gc-welcome p { margin: 0; white-space: pre-wrap; }
.gc-gift { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 10px; background: #fff; border: 1px solid #f0c9bc; border-radius: 10px; padding: 8px 10px; font-size: 13px; }
.gc-gift b { color: #a02c20; } .gc-gift span { color: #7b6657; font-size: 12px; } .gc-gift a { margin-inline-start: auto; color: #a02c20; font-weight: 600; }
.gc-gift.used, .gc-gift.expired { opacity: .7; }
.gc-slow { background: #fff6dc; color: #8a5a00; border: 1px solid #f1dfaa; }
.gc-acts { display: flex; gap: 4px; background: #2f1d16; border-radius: 10px; padding: 4px; margin-top: 4px; }
.gc-acts button { border: 0; background: none; color: #fff; font: inherit; font-size: 13px; padding: 5px 10px; border-radius: 7px; cursor: pointer; }
.gc-acts button:hover { background: rgba(255, 255, 255, .12); } .gc-acts button.bad { color: #ffb4a8; }
.gc-closed { display: flex; gap: 8px; justify-content: center; align-items: center; flex-wrap: wrap; background: #f3e8d6; color: #6b5a4c; }
.gc-closed a { color: var(--red); font-weight: 600; }
.gc-answering { flex: none; display: flex; gap: 8px; align-items: center; justify-content: space-between; padding: 6px 12px; background: #fff8e8; border-top: 1px solid var(--line); font-size: 13px; color: #6b5a4c; }
.gc-answering span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.gc-plus { flex: none; display: flex; gap: 10px; padding: 10px 12px; background: #fff; border-top: 1px solid #eee; flex-wrap: wrap; }
.gc-plus-it { display: inline-flex; gap: 6px; align-items: center; border: 1px solid var(--line); border-radius: 10px; background: var(--paper); padding: 8px 12px; font: inherit; font-size: 14px; cursor: pointer; color: var(--ink); }
.gc-plus-it.on { border-color: var(--red); color: var(--red); }
.gc-going { align-self: flex-end; max-width: 88%; }
.gc-box textarea.waiting::placeholder { color: #a06a12; }
.gc-info-body { padding: 12px 16px 20px; display: grid; gap: 8px; overflow-y: auto; max-height: 75vh; }
.gc-info-body h4 { margin: 8px 0 0; font-size: 14px; }
.gc-info-body p { margin: 0; white-space: pre-wrap; }
.gc-face { display: flex; gap: 12px; align-items: center; }
.gc-face > span:last-child { display: grid; } .gc-face small { color: var(--muted); }
.gc-logo { position: relative; width: 52px; height: 52px; border-radius: 14px; background: var(--red); color: #fff; display: grid; place-items: center; font-weight: 700; font-size: 20px; flex: none; }
.gc-logo img { width: 100%; height: 100%; border-radius: inherit; object-fit: cover; }
.gc-logo i { font-style: normal; }
.gc-logo b { position: absolute; inset-inline-end: -4px; bottom: -4px; background: var(--gold); color: var(--red); font-size: 10px; padding: 0 4px; border-radius: 5px; }
.gc-rules { margin: 0; padding-inline-start: 20px; color: var(--muted); }
.gc-switch { padding: 6px 0; }
.gc-share-row { display: flex; align-items: center; gap: 12px; width: 100%; text-align: start; border: 1px solid var(--line); background: var(--paper, #fffaf2); border-radius: 12px; padding: 10px 12px; font: inherit; color: var(--ink); cursor: pointer; margin-top: 4px; }
.gc-share-ic { width: 38px; height: 38px; border-radius: 10px; background: var(--red); color: #fff; display: grid; place-items: center; flex: none; }
.gc-share-txt { flex: 1; min-width: 0; display: grid; gap: 1px; } .gc-share-txt small { color: var(--muted); font-size: 12px; }
.gc-share-go { color: var(--muted); font-size: 20px; line-height: 1; }
.gc-home-row { display: flex; justify-content: space-between; align-items: center; border: 1px solid var(--line); background: #fff; border-radius: 12px; padding: 10px 12px; color: var(--ink); text-decoration: none; }
.gc-home-row span { color: var(--muted); font-size: 20px; line-height: 1; }
.gc-leave { color: #b42318; border-color: #f0c4bd; margin-top: 6px; }
.gc-gate .row { gap: 8px; }
.gc-gate .field { display: grid; gap: 4px; } .gc-gate .field input { font: inherit; padding: 8px 10px; border: 1px solid var(--line); border-radius: 8px; }
</style>
