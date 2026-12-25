<script setup lang="ts">
// The store's customer groups (docs/CUSTOMER_GROUP_DESIGN.md §9, mockups
// 06, 07 and 10): the groups on the left with what is new, @me and reported;
// the chat in the middle, where staff write under the brand and act on a
// customer's message; the group's settings, its people and what was done on
// the right. On a phone one column at a time.
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { brandById, brandsHere, multiBrand, useBrandPick } from '../../brands'
import { cardKey, lookCards, type CardRef, type CardView } from '../../cards'
import '../../chat'
import type { DeskSeen, ReadMark } from '../../chat'
import { seenText, waitingText, when } from '../../im/receipt'
import { leaveUnread, useSeen } from '../../im/seen'
import { groupLines } from '../../im/groupLine'
import { latest } from '../../retry'
import { addPage } from '../../im/pageMerge'
import { t } from '../../i18n'
import { useLive } from '../../live'
import { can, session } from '../../session'
import { noteSent, seedStickers, type StickerSide, type StickerView } from '../../stickers'
import {
  banMember, clientId, groupImageUrl, createGroup, deletedLine, deskDelete, deskGroups, deskImagePath, deskLive, deskMark, deskMessages, deskPerks, deskRead, deskReadAll, deskReport, deskSend, deskSkip, deskViews,
  dissolveGroup, endGroupPerk, forever, groupBans, groupError, groupLastLine, groupLink, groupLog, groupMembers, groupPicture, muteAll, muteMember,
  MUTE_ALL_STEPS, MUTE_STEPS, postPollResult, quoteLine, quoteOf, removeMember, resetBrandCode, resetGroupCode, setGroupReceipt, speakLine, unbanMember, updateGroup, whenShort,
  type GroupBan, type GroupDesk, type GroupDeskItem, type GroupLogLine, type GroupMember, type GroupMsg, type GroupSend, type PerkView, type Speak,
} from '../../groups'
import { offerLine, perkClaims, perkLine, perkState } from './perkWords'
import { drawPoster, type PosterSize } from './poster'
import { couponTitle } from '../../coupons'
import '../../officeStrings'
import BrandSeg from '../brands/BrandSeg.vue'
import BrandTag from '../brands/BrandTag.vue'
import CardMessage from '../chat/CardMessage.vue'
import CardPicker from '../chat/CardPicker.vue'
import StickerBig from '../chat/StickerBig.vue'
import StickerLock from '../chat/StickerLock.vue'
import StickerPanel from '../chat/StickerPanel.vue'
import GroupBubble from './GroupBubble.vue'
import GroupReport from './GroupReport.vue'
import ChatVideoBubble from '../../video/ChatVideoBubble.vue'
import ChatVideoPick from '../../video/ChatVideoPick.vue'
import { useChatVideos } from '../../video/useChatVideos'
import GroupShare, { type ShareCode } from './GroupShare.vue'
import './deskStrings'
import '../chat/chatpane.css'
import '../chat/deskpage.css'
import DeskIcon from '../chat/DeskIcon.vue'
import '../chat/deskStrings'
import CustomerCard from '../chat/CustomerCard.vue'
import CustomerMoments from '../chat/CustomerMoments.vue'
import '../chat/customercard.css'
import type { CustomerCardData } from '../../customerCard'
import { deskMoments, deskPick, pinGroupPost, type DeskMoments, type HomeItem } from '../../groupHome'

const route = useRoute(), router = useRouter()
const bid = session.branchId!
const side: StickerSide = { kind: 'store', bid }
const manage = computed(() => can('group.manage'))
const talk = computed(() => can('chat.reply'))
const owner = computed(() => can('owner'))

// ---- the list ----
const desk = ref<GroupDesk | null>(null), error = ref(''), note = ref('')
const filter = ref<'all' | 'unread' | 'waiting' | 'at' | 'reports'>('all'), q = ref('')
const { pick: brandPick } = useBrandPick('groups', brandsHere, true)
const selId = computed(() => Number(route.query.g) || 0)
const cur = computed<GroupDeskItem | null>(() => desk.value?.groups.find(g => g.id === selId.value) ?? null)
const shown = computed(() => (desk.value?.groups ?? []).filter(g => (!brandPick.value || g.brand_id === brandPick.value)
  && (filter.value !== 'unread' || isUnread(g)) && (filter.value !== 'waiting' || !!g.waiting) && (filter.value !== 'at' || g.ats > 0) && (filter.value !== 'reports' || g.reports > 0)
  && (!q.value.trim() || g.name.toLowerCase().includes(q.value.trim().toLowerCase()))))
const ats = computed(() => (desk.value?.groups ?? []).reduce((n, g) => n + g.ats, 0))
const reports = computed(() => (desk.value?.groups ?? []).filter(g => g.reports > 0).length)
const unread = computed(() => (desk.value?.groups ?? []).reduce((n, g) => n + g.unread, 0))
const unreadGroups = computed(() => (desk.value?.groups ?? []).filter(g => g.unread > 0).length)
// 已读未回 (docs/READ_RECEIPT_DESIGN.md §6.2, §7): a question to the store seen and not answered
const waiting = computed(() => (desk.value?.groups ?? []).filter(g => g.waiting).length)
// a number at the top or on the empty side: the list shows those groups (the customer messages' tiles, mockup 03)
function only(f: 'unread' | 'waiting' | 'at' | 'reports') { filter.value = f; q.value = '' }
const brandOf = (g: { brand_id: number }) => brandById(g.brand_id)
const brandName = computed(() => cur.value ? brandOf(cur.value)?.name ?? '' : '')
const brandLogo = computed(() => '')
// a group's picture: the first letter of its brand, in the brand's colour (the brand tags' colour elsewhere)
const groupLetter = (g: GroupDeskItem) => [...(brandOf(g)?.name || g.name)][0] ?? ''
const groupColor = (g: GroupDeskItem) => brandOf(g)?.color || 'var(--brand, #a02c20)'

async function load() {
  desk.value = await deskGroups(bid)
  // nothing is opened by itself: like the customer messages page, the empty side shows what waits (unread, @me, reports)
  // opened with the group in the address (a reload, a way back): its
  // settings, members and log are read once the desk is here (review 5b80f72 F10b-1)
  if (cur.value && filledFor.value !== cur.value.id) { fillEdit(); void loadMembers(); void loadLog() }
  if (cur.value) await loadMsgs()
}
const live = useLive(() => deskLive(bid), async () => { try { await load() } catch (e) { error.value = groupError(e) } })
function pick(g: GroupDeskItem) { void router.replace({ query: { ...route.query, g: String(g.id) } }) }

// ---- the chat ----
const msgs = ref<GroupMsg[]>([]), more = ref(false)
const box = ref<HTMLElement | null>(null)
let msgsOf = 0
// what was on screen is read (docs/READ_RECEIPT_DESIGN.md §4), told at most every 5 seconds: the
// customers whose messages it reaches see ✓✓ "店员看过", and who here saw them is kept (§6.1, §7)
const seenCtl = useSeen(box, to => {
  const g = cur.value
  return g && msgsOf === g.id && talk.value ? deskRead(bid, g.id, to) : undefined
}, { every: 5000 })
function nearBottom() { const el = box.value; return !el || el.scrollHeight - el.scrollTop - el.clientHeight < 140 }
function toBottom() { void nextTick(() => { if (box.value) box.value.scrollTop = box.value.scrollHeight }) }
function merge(ms: GroupMsg[]) {
  seedStickers(side, ms.flatMap(m => m.sticker ? [m.sticker] : []))
  for (const m of ms) {
    const i = msgs.value.findIndex(x => x.seq === m.seq)
    if (i >= 0) msgs.value[i] = m; else msgs.value.push(m)
  }
  msgs.value.sort((a, b) => a.seq - b.seq)
}
// the newest page each time: what was deleted or reported lately changes there too
async function loadMsgs() {
  const g = cur.value
  if (!g || !talk.value) return
  const fresh = msgsOf !== g.id, stick = fresh || nearBottom()
  const r = await deskMessages(bid, g.id)
  if (cur.value?.id !== g.id) return
  if (fresh) { msgs.value = []; more.value = r.more; msgsOf = g.id; seenCtl.reset() }
  merge(r.messages)
  for (const p of [...pending]) if (msgs.value.some(m => m.client_id === p.m.client_id)) pending.splice(pending.indexOf(p), 1)
  if (stick) toBottom()
  seenCtl.check()
}
// "86/128 已读" under the store's messages again every 10 seconds while the group is open (§7)
async function refreshViews() {
  const g = cur.value
  if (!g || msgsOf !== g.id || document.visibilityState !== 'visible') return
  const ours = msgs.value.filter(m => m.who.kind === 'staff' && m.kind !== 'deleted').slice(-100)
  if (!ours.length) return
  const r = await deskViews(bid, g.id, ours.map(m => m.seq)).catch(() => null)
  if (!r || cur.value?.id !== g.id) return
  for (const m of ours) { const v = r.views[String(m.seq)]; if (v) m.views = v }
}
let viewsTimer = 0
onMounted(() => { viewsTimer = window.setInterval(() => void refreshViews(), 10_000) })
onBeforeUnmount(() => clearInterval(viewsTimer))
// the line under the customers' last message seen here: "阿May 看过 12:16" (§6.1)
const seenSeq = computed(() => { for (let i = msgs.value.length - 1; i >= 0; i--) { const m = msgs.value[i]; if (m.who.kind !== 'staff' && m.read_at) return m.seq } return 0 })
const seenOf = (m: GroupMsg) => seenText({ at: m.read_at!, by: m.read_by })

// ---- 标为未读, 不用回, 全部标为已读 (§6.3): the whole store's ----
const isUnread = (g: { unread: number; marked?: ReadMark }) => g.unread > 0 || !!g.marked
const rowMenu = ref<{ g: GroupDeskItem; x: number; y: number } | null>(null)
function openRowMenu(e: MouseEvent, g: GroupDeskItem) {
  if (!talk.value || g.status !== 'active') return
  e.preventDefault()
  rowMenu.value = { g, x: Math.min(e.clientX, window.innerWidth - 200), y: Math.min(e.clientY, window.innerHeight - 60) }
}
async function mark(g: GroupDeskItem) {
  rowMenu.value = null; moreMenu.value = false
  let stay = () => {}
  try {
    if (isUnread(g)) await deskRead(bid, g.id, Number.MAX_SAFE_INTEGER)
    else {
      // marked from inside: the group is left, else reading it again takes
      // the mark away; its page tells nothing more until it closes
      if (selId.value === g.id) stay = leaveUnread()
      await deskMark(bid, g.id, true)
      if (selId.value === g.id) await router.replace({ query: {} })
    }
  } catch (e) { stay(); error.value = groupError(e) }
  void live.refreshNow()
}
async function skip(g: GroupDeskItem) {
  rowMenu.value = null
  try { await deskSkip(bid, g.id) } catch (e) { error.value = groupError(e) }
  void live.refreshNow()
}
async function readAll() {
  if (!confirm(t('rcp.read_all_q_group'))) return
  try { const r = await deskReadAll(bid); note.value = t('rcp.read_all_n_group', { n: r.read }) } catch (e) { error.value = groupError(e) }
  void live.refreshNow()
}
const markTitle = (m: ReadMark) => m.by ? t('rcp.marked_by', { who: m.by, t: when(m.at) }) : t('rcp.marked')
const seenWho = (s: DeskSeen) => s.by ? t('rcp.seen_who', { who: s.by }) : ''
const anyUnread = computed(() => (desk.value?.groups ?? []).some(g => g.status === 'active' && isUnread(g)))
async function older() {
  const g = cur.value
  if (!g || !msgs.value.length) return
  const el = box.value, h = el?.scrollHeight ?? 0
  const r = await deskMessages(bid, g.id, { before: msgs.value[0].seq }).catch(e => { note.value = groupError(e); return null })
  // another group opened meanwhile: this page is not its (review 5b80f72 F10b-14)
  if (!r || cur.value?.id !== g.id || msgsOf !== g.id) return
  more.value = r.more
  merge(r.messages)
  void nextTick(() => { if (el) el.scrollTop = el.scrollHeight - h })
}
watch(selId, () => {
  picked.value = 0; answering.value = null; mentions.value = []; draft.value = ''; tab.value = 'info'; infoOpen.value = false; moments.value = null
  // (what is still being sent to the group before stays in its line and
  // goes out: it was dropped here, four of five pictures with it; review
  // 21f1e0c F10b-1. Shown again, sent or failed, when its group is)
  msgsOf = 0; msgs.value = []
  sharing.value = false; filledFor.value = 0; members.value = []; log.value = []
  void loadMsgs().catch(e => { note.value = groupError(e) })
  fillEdit(); void loadMembers(); void loadLog()
})

// ---- sending ----
interface Pending { m: GroupMsg; g: number; state: 'sending' | 'failed'; again: () => Promise<GroupMsg> }
const pending = reactive<Pending[]>([])
const pendingHere = computed(() => pending.filter(p => p.g === cur.value?.id))
const lines = groupLines({ now: () => Date.now(), sleep: ms => new Promise(r => window.setTimeout(r, ms)) })
const draft = ref(''), answering = ref<GroupMsg | null>(null), mentions = ref<{ id: number; name: string }[]>([])
const me = computed(() => session.user?.display_name || session.user?.username || '')
const canWrite = computed(() => !!cur.value && cur.value.status === 'active' && talk.value && desk.value?.country.mode !== 'closed')
async function deliver(p: Pending) {
  p.state = 'sending'
  try {
    const m = await p.again()
    // it may have left the list meanwhile (the list read it, another group
    // opened): only it goes, and its message only into its own group (review 58fcf7d L42)
    const i = pending.indexOf(p)
    if (i >= 0) pending.splice(i, 1)
    if (cur.value?.id === p.g) { merge([m]); toBottom() }
  } catch (e) {
    if (!pending.includes(p)) return
    p.state = 'failed'
    // said where it is seen: in its group it stays as failed, to be sent again
    if (cur.value?.id === p.g) note.value = groupError(e)
  }
}
function queue(s: Omit<GroupSend, 'client_id'>, shown: Partial<GroupMsg> = {}, again?: (id: string) => Promise<GroupMsg>) {
  const g = cur.value
  if (!g || !canWrite.value) return
  const client_id = clientId()
  const m: GroupMsg = { id: 0, seq: Number.MAX_SAFE_INTEGER - pending.length, who: { kind: 'staff', name: me.value }, mine: true, kind: s.kind,
    body: s.body, status: 'published', client_id, sent_at: new Date().toISOString(), ...shown }
  pending.push({ m, g: g.id, state: 'sending', again: again ? () => again(client_id) : () => deskSend(bid, g.id, { ...s, client_id }) })
  toBottom()
  post(pending[pending.length - 1])
}
// one after the other, in the order written: the words after the cards and
// the pictures they go with (review 5b80f72 F10b-9); a line per group, so
// that one group's pictures going up do not hold another's words
function post(p: Pending) { p.state = 'sending'; lines.post(p.g, async () => { if (pending.includes(p)) await deliver(p) }) }
function send() {
  const text = draft.value.trim()
  if (!text) return
  const reply = answering.value
  queue({ kind: 'text', body: text, reply_to: reply?.seq, mentions: mentions.value.map(x => x.id) },
    { mentions: mentions.value.map(x => x.name), reply: reply ? quoteOf(reply) : undefined })
  draft.value = ''; answering.value = null; mentions.value = []
}
function key(e: KeyboardEvent) {
  if (e.key !== 'Enter' || e.shiftKey || e.isComposing || e.keyCode === 229) return
  e.preventDefault(); send()
}
const input = ref<HTMLTextAreaElement | null>(null)
function pickImage(e: Event) {
  const el = e.target as HTMLInputElement, g = cur.value
  const files = [...(el.files ?? [])].slice(0, 9)
  el.value = ''
  if (!g) return
  for (const file of files) {
    queue({ kind: 'image' }, { image: URL.createObjectURL(file) }, async id => {
      const up = await groupPicture(deskImagePath(bid, g.id), file)
      return deskSend(bid, g.id, { kind: 'image', image: up.token, client_id: id })
    })
  }
}
// a video into the group (docs/CHAT_VIDEO_DESIGN.md 第 26 节): the staff's go
// out once made, without the model looking first
const videos = useChatVideos({
  base: () => cur.value && desk.value?.video ? `/merchant/branches/${bid}/groups/${cur.value.id}` : '',
  title: () => cur.value?.name ?? '',
  ping: () => undefined,
  reply: () => answering.value ? String(answering.value.seq) : '',
  answered: seq => { if (String(answering.value?.seq) === seq) answering.value = null },
  blocked: () => !canWrite.value,
  say: s => { note.value = s },
  on: () => !!desk.value?.video,
})
const videoIn = videos.input
const stk = ref(false), lockOpen = ref(false), bigMsg = ref<StickerView | null>(null)
function sendStk(v: StickerView) { queue({ kind: 'sticker', body: String(v.id) }, { sticker: v }); noteSent(side, v) }
function putEmoji(e: string) {
  const el = input.value, at = el?.selectionStart ?? draft.value.length, to = el?.selectionEnd ?? at
  draft.value = draft.value.slice(0, at) + e + draft.value.slice(to)
}
const picking = ref<'' | 'msg' | 'notice' | 'welcome'>('')
function cardsPicked(refs: CardRef[], text: string, views: CardView[]) {
  const where = picking.value
  picking.value = ''
  if (where === 'notice' || where === 'welcome') {
    edit[where + '_cards' as 'notice_cards' | 'welcome_cards'] = refs.slice(0, 1)
    for (const v of views) editViews.value[cardKey(v)] = v
    return
  }
  queue({ kind: 'cards', cards: refs }, { cards: views })
  if (text) queue({ kind: 'text', body: text })
}

// ---- a message's actions (§9.4) ----
const picked = ref(0), muting = ref(false)
function pickMsg(m: GroupMsg) { picked.value = picked.value === m.seq ? 0 : m.seq; muting.value = false }
function quote(m: GroupMsg) { picked.value = 0; answering.value = m; void nextTick(() => input.value?.focus()) }
function atThem(id: number, name: string) {
  picked.value = 0
  if (!mentions.value.some(x => x.id === id)) mentions.value = [...mentions.value, { id, name }]
  void nextTick(() => input.value?.focus())
}
const privateTo = (cid: number) => ({ path: '/merchant/messages', query: { c: String(cid) } })
async function act(fn: () => Promise<unknown>, done = '') {
  picked.value = 0; muting.value = false
  try { await fn(); if (done) note.value = done; await live.refreshNow(); void loadMembers(); void loadLog() } catch (e) { note.value = groupError(e) }
}
function del(m: GroupMsg) { if (cur.value && window.confirm(t('grpd.delete_confirm'))) void act(() => deskDelete(bid, cur.value!.id, m.id)) }
function mute(cid: number, minutes: number) { if (cur.value) void act(() => muteMember(bid, cur.value!.id, cid, minutes)) }
function remove(cid: number, name: string) { if (cur.value && window.confirm(t('grpd.remove_confirm', { name }))) void act(() => removeMember(bid, cur.value!.id, cid)) }
function ban(cid: number, name: string) { if (cur.value && window.confirm(t('grpd.ban_confirm', { name }))) void act(() => banMember(bid, cur.value!.id, cid)) }
// 设为精华 / 取消精华 (docs/PROFILE_MOMENTS_DESIGN.md §7.5, §9): it shows on the group's home
const pickable = (m: GroupMsg) => m.kind !== 'post' && m.kind !== 'deleted' && m.status === 'published' && !m.recalled
async function togglePick(m: GroupMsg) {
  const g = cur.value
  if (!g) return
  picked.value = 0
  const on = !m.picked
  try {
    await deskPick(bid, g.id, m.id, on)
    m.picked = on
    note.value = on ? t('gh.d.picked') : ''
    void loadLog()
    if (tab.value === 'moments') void loadMoments()
  } catch (e) { note.value = groupError(e) }
}
const reporting = ref<GroupMsg | null>(null)
const sendReport = (reason: string, text: string) => deskReport(bid, cur.value!.id, reporting.value!.id, reason, text)
const muteWord = (n: number) => n === -1 ? t('grpd.forever') : n === 1440 ? t('grpd.day1') : n >= 60 ? t('grpd.hours', { n: n / 60 }) : t('grpd.mins', { n })

// ---- mute everyone ----
const allMenu = ref(false), moreMenu = ref(false)
// on a phone the head keeps one line: notice, mute everyone and the group's details go under "⋯"
function openInfo() { moreMenu.value = false; allMenu.value = false; tab.value = 'info'; infoOpen.value = true }
const allMuted = computed(() => !!cur.value?.muted_until && new Date(cur.value.muted_until) > new Date())
function setMuteAll(n: number) { allMenu.value = false; moreMenu.value = false; if (cur.value) void act(() => muteAll(bid, cur.value!.id, n)) }

// ---- perks (§9.3): the 福利 menu opens the perks page for this group; the
// offers left today stand over the box; a perk's card ends, a poll's result goes out ----
const perkMenu = ref(false)
function toPerks(kind: string) { perkMenu.value = false; if (cur.value) void router.push({ path: '/merchant/groups/perks', query: { tab: kind, g: String(cur.value.id) } }) }
function toPlan() { if (cur.value) void router.push({ path: '/merchant/groups/plan', query: { g: String(cur.value.id), new: '1' } }) }
const offers = computed(() => cur.value?.status === 'active' ? cur.value.offers : undefined)
const perks = ref<PerkView[]>([])
async function loadPerks() {
  const g = cur.value
  if (!g || !manage.value) { perks.value = []; return }
  perks.value = (await deskPerks(bid, g.brand_id).catch(() => ({ perks: [] as PerkView[] }))).perks.filter(p => p.groups?.includes(g.id))
}
// what is pressed on a perk's card in the chat; a 商家拼单 opens its page (review d70f746 F10b-4)
const runPage = (p: PerkView) => ({ path: '/merchant/group-runs', query: { id: String(p.run!.id) } })
function bubblePerk(m: GroupMsg, what: string) {
  if (!m.perk) return
  if (what === 'run') { if (m.perk.run) void router.push(runPage(m.perk)) } else if (what === 'end' || what === 'result') perkAct(m.perk, what)
}
function perkAct(p: PerkView, what: string) {
  if (!manage.value) return
  if (what === 'end' && !window.confirm(t('grpd.pk.end_confirm'))) return
  void act(() => what === 'end' ? endGroupPerk(bid, p.id) : postPollResult(bid, p.id), t(what === 'end' ? 'grpd.pk.ended' : 'grpd.pk.result_sent')).then(() => loadPerks())
}

// ---- the right: settings, the group's 动态, people, log ----
const tab = ref<'info' | 'moments' | 'members' | 'perks' | 'log'>('info'), infoOpen = ref(false)
watch(tab, v => { if (v === 'perks') void loadPerks(); if (v === 'moments') void loadMoments() })
// 群动态 (§9): what members see on the group's home, with the numbers; the group's picture opens it
// (each group's reading is its own: the flag of the group before, whose
// answer is dropped, kept the next group's from being asked, and its tab
// stayed blank; review 21f1e0c F10b-14. A further page comes without what
// is shown already, asked for by how many the server gave; F10b-9)
const moments = ref<DeskMoments | null>(null), momentsBusy = ref(false)
const momentsTurn = latest()
let momentsGiven = 0
async function loadMoments(more = false) {
  const g = cur.value
  if (!g || !talk.value || (more && momentsBusy.value)) return
  const mine = momentsTurn.next()
  momentsBusy.value = true
  try {
    const r = await deskMoments(bid, g.id, more ? momentsGiven : 0)
    if (!mine() || cur.value?.id !== g.id) return
    momentsGiven = (more ? momentsGiven : 0) + r.items.length
    moments.value = more && moments.value ? { ...r, items: addPage(moments.value.items, r.items, moKey) } : r
  } catch (e) { if (mine()) note.value = groupError(e) } finally { if (mine()) momentsBusy.value = false }
}
function openMoments() { tab.value = 'moments'; infoOpen.value = true; void loadMoments() }
const moKey = (it: HomeItem) => it.kind + ':' + (it.post?.id ?? it.pick?.msg.id ?? 0)
function moLine(it: HomeItem) {
  if (it.post) return it.post.body || '—'
  const m = it.pick?.msg
  if (!m) return ''
  return m.kind === 'text' ? m.body || '—' : quoteLine(quoteOf(m)) + (m.kind === 'perk' && m.body ? ' ' + m.body : '')
}
const moThumb = (it: HomeItem) => it.post ? (it.post.media[0]?.t === 'video' ? it.post.media[0].poster ?? '' : it.post.media[0]?.url ?? '')
  : it.pick?.msg.kind === 'image' ? groupImageUrl(it.pick.msg.image ?? '') : ''
async function moAct(f: () => Promise<unknown>) {
  try { await f(); await loadMoments(); void loadLog() } catch (e) { note.value = groupError(e) }
}
const moPin = (it: HomeItem) => moAct(() => pinGroupPost(bid, cur.value!.id, it.pinned ? 0 : it.post!.id))
const moUnpick = (it: HomeItem) => moAct(async () => {
  await deskPick(bid, cur.value!.id, it.pick!.msg.id, false)
  const m = msgs.value.find(x => x.id === it.pick!.msg.id)
  if (m) m.picked = false
})
// a post's comments: on the store's posts page, its drawer open
const moComments = (it: HomeItem) => router.push({ path: '/merchant/posts', query: { comments: String(it.post!.id) }, state: { post: JSON.parse(JSON.stringify(it.post)) } })
const edit = reactive({ name: '', intro: '', notice: '', welcome: '', speak: 'ordered' as Speak, slow_secs: 30, is_default: false, news_on: true,
  notice_cards: [] as CardRef[], welcome_cards: [] as CardRef[] })
const editViews = ref<Record<string, CardView>>({})
const saving = ref(false)
// filledFor: the group the form was filled from; saving waits for it, so an
// empty form never overwrites a group's settings (review 5b80f72 F10b-1)
const filledFor = ref(0)
function fillEdit() {
  const g = cur.value
  if (!g) return
  filledFor.value = g.id
  Object.assign(edit, { name: g.name, intro: g.intro, notice: g.notice, welcome: g.welcome, speak: g.speak, slow_secs: g.slow_secs, is_default: g.is_default, news_on: g.news_on !== false,
    notice_cards: [...(g.notice_cards ?? [])], welcome_cards: [...(g.welcome_cards ?? [])] })
  const refs = [...edit.notice_cards, ...edit.welcome_cards]
  if (refs.length) void lookCards({ kind: 'store', bid }, refs, []).then(r => { for (const v of r.cards) editViews.value[cardKey(v)] = v }).catch(() => null)
}
async function save() {
  const g = cur.value
  if (!g || saving.value || filledFor.value !== g.id) return
  saving.value = true; note.value = ''
  try {
    await updateGroup(bid, g.id, { ...edit })
    note.value = t('grpd.saved')
    await load()
  } catch (e) { note.value = groupError(e) } finally { saving.value = false }
}
// 分享二维码 (2026-12-20): the group's QR card, of its own code or the
// brand's; it closes when another group opens (the QR of one group never
// stands under another, review 5b80f72 F10b-12)
const sharing = ref(false), shareStart = ref(0)
// the joining gift the card and the posters promise: what the brand gives
// someone new now, as the server says with the groups (join_gifts). It was
// read from the gift's settings, which only who manages the groups may
// read (the card of someone who only chats had no gift on it) and which
// say "on" also once the last one was given (review 21f1e0c F10b-10, F10b-17)
function giftOf(brand: number): string {
  const o = desk.value?.join_gifts?.[String(brand)]
  return o ? couponTitle(o, o.currency) : ''
}
const shareGift = computed(() => cur.value ? giftOf(cur.value.brand_id) : '')
function openShare(brand = false) {
  const g = cur.value
  if (!g) return
  moreMenu.value = false
  shareStart.value = brand && brandCode.value ? 1 : 0
  sharing.value = true
  void freshGifts() // the card is drawn again if the gift changed
}
// the joining gifts as they are now: the last one may just have been given
async function freshGifts() {
  try { const d = await deskGroups(bid); if (desk.value) desk.value.join_gifts = d.join_gifts } catch { /* as read with the groups */ }
}
const shareCodes = computed<ShareCode[]>(() => {
  const g = cur.value
  if (!g) return []
  const out: ShareCode[] = [{ code: g.code, label: t('gsh.this'), hint: t('grpd.code_hint') }]
  if (brandCode.value) out.push({ code: brandCode.value, label: t('grpd.brand_code'), hint: t('grpd.brand_code_hint'), group: t('grp.of_store', { store: brandName.value || g.name }), line: '' })
  return out
})
const shareLine = computed(() => cur.value ? (cur.value.members ? t('grp.entry_members', { n: cur.value.members }) : t('grp.of_store', { store: brandName.value || cur.value.name })) : '')
async function copy(code: string) {
  try { await navigator.clipboard.writeText(groupLink(code)); note.value = t('grpd.copied') } catch { note.value = groupLink(code) }
}
function resetCode() { if (cur.value && window.confirm(t('grpd.reset_confirm'))) void act(() => resetGroupCode(bid, cur.value!.id)) }
function resetBrand() { if (cur.value && window.confirm(t('grpd.reset_confirm'))) void act(() => resetBrandCode(bid, cur.value!.brand_id)) }
function dissolve() { if (cur.value && window.confirm(t('grpd.dissolve_confirm', { name: cur.value.name }))) void act(() => dissolveGroup(bid, cur.value!.id)) }
const brandCode = computed(() => cur.value ? desk.value?.brand_codes[String(cur.value.brand_id)] ?? '' : '')

// the brand code's posters, drawn here (§7.1), and the code under receipts (§16)
const posting = ref('')
// poster: of the code given (the one on the share panel's card: with the
// brand's code printed under "这个群", the poster led into another group;
// review 21f1e0c F10b-5); else of the brand's code, or the group's own
async function poster(size: PosterSize, of = '') {
  const g = cur.value
  if (!g || posting.value) return
  posting.value = size
  try {
    const code = of || brandCode.value || g.code
    await freshGifts()
    // the gift of this group's brand: another group may be open by now (review d70f746 F10b-11)
    const url = await drawPoster({ size, brand: brandById(g.brand_id)?.name ?? g.name, group: g.name, code, link: groupLink(code),
      gift: giftOf(g.brand_id) })
    const a = document.createElement('a')
    a.href = url; a.download = `group-${code}-${size}.png`; a.click()
  } catch (e) { note.value = groupError(e) } finally { posting.value = '' }
}
const receiptOn = computed(() => !!cur.value && !!desk.value?.receipt_qr?.[String(cur.value.brand_id)])
async function toggleReceipt() {
  const g = cur.value
  if (!g || !desk.value) return
  const on = !receiptOn.value
  try {
    await setGroupReceipt(bid, g.brand_id, on)
    desk.value.receipt_qr = { ...(desk.value.receipt_qr ?? {}), [String(g.brand_id)]: on }
  } catch (e) { note.value = groupError(e) }
}

const members = ref<GroupMember[]>([]), mq = ref(''), mfilter = ref<'' | 'left'>(''), openMember = ref(0)
const bans = ref<GroupBan[] | null>(null)
// only the latest reading lands: of the group open now, for the words typed now (review 5b80f72 F10b-14)
let memberSeq = 0
async function loadMembers() {
  const g = cur.value
  if (!g || !talk.value) return
  const n = ++memberSeq
  const got = (await groupMembers(bid, g.id, mq.value.trim(), mfilter.value).catch(() => ({ members: [] }))).members
  if (n !== memberSeq || cur.value?.id !== g.id) return
  members.value = got
  if (bans.value && manage.value) {
    const b = (await groupBans(bid, g.brand_id).catch(() => ({ bans: [] }))).bans
    if (n === memberSeq && cur.value?.id === g.id) bans.value = b
  }
}
let typing = 0
watch([mq, mfilter], () => { clearTimeout(typing); typing = window.setTimeout(() => void loadMembers(), 250) })
async function showBans() {
  if (bans.value) { bans.value = null; return }
  bans.value = (await groupBans(bid, cur.value!.brand_id).catch(() => ({ bans: [] }))).bans
}
function unban(b: GroupBan) { void act(async () => { await unbanMember(bid, cur.value!.brand_id, b.customer_id); bans.value = (bans.value ?? []).filter(x => x !== b) }) }
function memberOf(m: GroupMsg | { who: { customer_id?: number } }) {
  const cid = m.who.customer_id
  if (!cid) return
  tab.value = 'members'; infoOpen.value = true; openMember.value = cid
  if (!members.value.some(x => x.customer_id === cid)) { mq.value = ''; mfilter.value = '' }
}
// a member's picture or name opens their card by it; the card's "成员详情"
// the member's line as before (docs/PROFILE_MOMENTS_DESIGN.md §9)
const cc = ref<{ cid: number; name: string; x: number; y: number } | null>(null), cm = ref<{ cid: number; ours: boolean; card: CustomerCardData } | null>(null)
function cardOf(cid: number | undefined, name: string, e: Event) {
  if (!cid) return
  const r = (e.currentTarget as HTMLElement).getBoundingClientRect()
  cc.value = { cid, name, x: r.right, y: r.top }
}
watch(selId, () => { cc.value = null; cm.value = null })
const log = ref<GroupLogLine[]>([])
async function loadLog() {
  const g = cur.value
  if (!g || !talk.value) return
  const got = (await groupLog(bid, g.id).catch(() => ({ log: [] }))).log
  if (cur.value?.id === g.id) log.value = got
}
function logLine(l: GroupLogLine) {
  const by = l.platform ? t('grpd.platform') : l.by || '—'
  return t('grpd.log.' + l.action, { who: l.customer || '—', by, src: l.source ? t('grpd.src.' + l.source) : '—' })
}
const dayOf = (at?: string) => at ? new Date(at).toLocaleDateString(undefined, { month: '2-digit', day: '2-digit' }) : ''

// ---- a new group (§9.2) ----
const making = ref(false), makeBusy = ref(false), makeErr = ref('')
const mk = reactive({ brand_id: 0, name: '', intro: '', speak: 'ordered' as Speak, slow_secs: 30, welcome: '' })
function startNew() {
  const b = brandPick.value || brandsHere()[0]?.id || 0
  const bn = brandById(b)?.name ?? ''
  Object.assign(mk, { brand_id: b, name: t('grpd.name_ph', { brand: bn }).replace(/^如：|^e\.g\. /, ''), intro: '', speak: 'ordered', slow_secs: 30, welcome: t('grpd.welcome_ph') })
  makeErr.value = ''; making.value = true
}
async function make() {
  if (!mk.name.trim() || makeBusy.value) return
  makeBusy.value = true; makeErr.value = ''
  try {
    const r = await createGroup(bid, { ...mk, name: mk.name.trim() })
    making.value = false; note.value = t('grpd.created')
    await load()
    void router.replace({ query: { ...route.query, g: String(r.id) } })
  } catch (e) { makeErr.value = groupError(e) } finally { makeBusy.value = false }
}

const stamp = (i: number) => i === 0 || Date.parse(msgs.value[i].sent_at) - Date.parse(msgs.value[i - 1].sent_at) > 5 * 60 * 1000
const statusTag = (g: GroupDeskItem) => g.status === 'dissolved' ? 'grpd.dissolved' : g.platform_staff_only ? 'grpd.staff_only'
  : g.offers_paused_until && new Date(g.offers_paused_until) > new Date() ? 'grpd.paused' : ''
const editRefs = (k: 'notice_cards' | 'welcome_cards') => edit[k]
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page msg-page gd-page" :class="{ picked: !!selId }">
    <div class="ox-head ms-pagehead dk-pagehead">
      <div class="dk-title"><h1>{{ t('grpd.nav') }}</h1><p>{{ t('grpd.sub') }}</p></div>
      <div class="dk-acts">
        <button v-if="anyUnread && manage" type="button" class="dk-hbtn" data-testid="gd-read-all" @click="readAll">{{ t('rcp.read_all') }}</button>
        <button v-if="ats" type="button" class="dk-pill red" data-testid="gd-pill-ats" @click="only('at')">{{ t('grpd.ats', { n: ats }) }}</button>
        <button v-if="waiting" type="button" class="dk-pill amber dk-hide-phone" data-testid="gd-pill-waiting" :title="t('rcp.waiting_hint_g')" @click="only('waiting')">{{ t('rcp.waiting_n', { n: waiting }) }}</button>
        <button v-if="reports" type="button" class="dk-pill amber dk-hide-phone" data-testid="gd-pill-reports" @click="only('reports')">{{ t('grpd.reported_groups', { n: reports }) }}</button>
        <template v-if="manage">
          <router-link class="dk-hbtn dk-hide-phone gd-hlink" to="/merchant/groups/perks" data-testid="gd-h-perks">🎁 {{ t('grpd.pk.menu') }}</router-link>
          <router-link class="dk-hbtn dk-hide-phone gd-hlink" to="/merchant/groups/plan" data-testid="gd-h-plan">⏰ {{ t('grpd.h_plan') }}</router-link>
          <button data-help="gd-new" type="button" class="dk-hbtn gd-new" :disabled="desk?.country.mode === 'closed'" data-testid="gd-new" :title="t('grpd.new')" @click="startNew">＋<span class="dk-word">{{ t('grpd.new') }}</span></button>
        </template>
      </div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="desk?.country.mode === 'closed'" class="banner warn" data-testid="gd-closed">{{ t('grpd.country_closed') }}</div>
    <div v-else-if="desk?.country.mode === 'staff'" class="banner warn">{{ t('grpd.country_staff') }}</div>
  <div class="msgs dk-one gd" :class="{ picked: !!selId, info: !!cur }" data-testid="group-desk">
    <aside class="ms-list">
      <div class="ms-search"><label class="ox-search"><input v-model="q" type="search" :placeholder="t('grpd.search')" data-testid="gd-search" /></label></div>
      <div class="dk-tabs" role="tablist">
        <button type="button" role="tab" :class="{ on: filter === 'all' }" :aria-selected="filter === 'all'" data-testid="gd-f-all" @click="filter = 'all'">{{ t('grpd.f_all') }}</button>
        <button type="button" role="tab" :class="{ on: filter === 'unread' }" :aria-selected="filter === 'unread'" data-testid="gd-f-unread" @click="filter = 'unread'">{{ t('grpd.f_unread') }}<b v-if="unread">{{ unread > 99 ? '99+' : unread }}</b></button>
        <button type="button" role="tab" :class="{ on: filter === 'waiting' }" :aria-selected="filter === 'waiting'" data-testid="gd-f-waiting" :title="t('rcp.waiting_hint_g')" @click="filter = 'waiting'">{{ t('rcp.waiting') }}<b v-if="waiting" class="amber">{{ waiting }}</b></button>
        <button type="button" role="tab" :class="{ on: filter === 'at' }" :aria-selected="filter === 'at'" data-testid="gd-f-at" @click="filter = 'at'">{{ t('grpd.f_at') }}<b v-if="ats">{{ ats > 99 ? '99+' : ats }}</b></button>
        <button type="button" role="tab" :class="{ on: filter === 'reports' }" :aria-selected="filter === 'reports'" data-testid="gd-f-reports" @click="filter = 'reports'">{{ t('grpd.f_reports') }}<b v-if="reports" class="amber">{{ reports }}</b></button>
      </div>
      <div v-if="multiBrand()" class="ms-brands"><BrandSeg v-model="brandPick" :brands="brandsHere()" all /></div>
      <div v-if="desk && !desk.groups.length" class="ms-empty" data-testid="gd-none">{{ t('grpd.none') }}</div>
      <div v-else-if="desk && !shown.length" class="ms-empty">{{ t('grpd.none_here') }}</div>
      <button v-for="g in shown" :key="g.id" class="ms-row dk-row" :class="{ on: g.id === selId, gone: g.status === 'dissolved', unread: isUnread(g) }" data-testid="gd-row" :data-id="g.id"
        :data-marked="g.marked ? 1 : null" @click="pick(g)" @contextmenu="openRowMenu($event, g)">
        <span class="dk-ava gd-ava" :style="{ background: groupColor(g) }">{{ groupLetter(g) }}<b>{{ t('grp.mark') }}</b></span>
        <span class="grow">
          <span class="dk-r1"><span class="nm" :data-meetup="g.meetup?.id"><BrandTag v-if="multiBrand()" :name="brandOf(g)?.name" :color="brandOf(g)?.color" /> {{ g.meetup ? t('grpd.mt.name', { title: g.name }) : g.name }}</span><time>{{ g.last_at ? whenShort(g.last_at) : '' }}</time></span>
          <span class="dk-r2"><span class="last">{{ groupLastLine(g.last_kind, g.last_text) }}</span><i v-if="g.unread" class="num" data-testid="gd-row-unread">{{ g.unread > 99 ? '99+' : g.unread }}</i><i v-else-if="g.marked" class="num dot" :title="markTitle(g.marked)" data-testid="gd-row-marked"></i></span>
          <span class="dk-r3 gd-tags">
            <span class="dk-chip quiet">{{ t('grp.members', { n: g.members }) }}</span>
            <span v-if="g.ats" class="dk-chip red" data-testid="gd-row-ats">{{ t('grpd.ats', { n: g.ats }) }}</span>
            <template v-if="g.waiting">
              <i class="dk-chip wait" data-testid="gd-row-waiting" :data-min="g.waiting.waiting" :title="t('rcp.waiting_hint_g')">{{ waitingText(g.waiting.waiting!) }}</i>
              <span v-if="talk" class="dk-chip skip" role="button" tabindex="0" data-testid="gd-row-skip" @click.stop="skip(g)" @keydown.enter.stop="skip(g)">{{ t('rcp.skip') }}</span>
              <small v-if="g.waiting.by" class="dk-seenby" data-testid="gd-row-seen-by">{{ seenWho(g.waiting) }}</small>
            </template>
            <span v-if="g.reports" class="dk-chip amber">{{ t('grpd.reports', { n: g.reports }) }}</span>
            <span v-if="statusTag(g)" class="dk-chip amber">{{ t(statusTag(g)) }}</span>
            <span v-if="g.is_default && g.status === 'active'" class="dk-chip blue">{{ t('grpd.default') }}</span>
            <span v-if="g.meetup?.asks && g.status === 'active'" class="dk-chip red" data-testid="gd-row-asks">{{ t('grpd.mt.asks', { n: g.meetup.asks }) }}</span>
          </span>
        </span>
      </button>
      <p v-if="desk && manage" class="ms-shared">{{ t('grpd.limits', { g: desk.limits.max_groups, m: desk.limits.max_members }) }}</p>
    </aside>
    <template v-if="rowMenu">
      <div class="dk-menu-mask" @click="rowMenu = null" @contextmenu.prevent="rowMenu = null"></div>
      <div class="dk-menu dk-rowmenu" role="menu" :style="{ left: rowMenu.x + 'px', top: rowMenu.y + 'px' }" data-testid="gd-row-menu">
        <button type="button" role="menuitem" data-testid="gd-row-mark" @click="mark(rowMenu.g)">{{ t(isUnread(rowMenu.g) ? 'rcp.mark_read' : 'rcp.mark_unread') }}</button>
        <button v-if="rowMenu.g.waiting" type="button" role="menuitem" data-testid="gd-row-menu-skip" @click="skip(rowMenu.g)">{{ t('rcp.skip') }}</button>
      </div>
    </template>

    <section class="ms-chat dk-cream">
      <div v-if="!cur" class="dk-welcome" data-testid="gd-empty">
        <div class="in">
          <span class="ic gd-wic" aria-hidden="true">{{ t('grp.mark') }}</span>
          <template v-if="desk && !desk.groups.length">
            <h3>{{ t('grpd.w_none') }}</h3><p>{{ t('grpd.none') }}</p>
            <button v-if="manage" type="button" class="btn primary" :disabled="desk.country.mode === 'closed'" data-testid="gd-welcome-new" @click="startNew">＋ {{ t('grpd.new') }}</button>
          </template>
          <template v-else-if="desk">
            <h3>{{ t('grpd.w_pick') }}</h3><p>{{ t('grpd.sub') }}</p>
            <div class="dk-tiles">
              <button type="button" class="dk-tile red" :class="{ zero: !unread }" data-testid="gd-tile-unread" @click="only('unread')"><b>{{ unread }}</b><span>{{ unreadGroups ? t('grpd.w_unread', { n: unreadGroups }) : t('cmx.t_unread') }}</span><i>{{ t('cmx.go') }}</i></button>
              <button v-if="waiting" type="button" class="dk-tile amber" data-testid="gd-tile-waiting" @click="only('waiting')"><b>{{ waiting }}</b><span>{{ t('rcp.waiting') }}</span><i>{{ t('cmx.go') }}</i></button>
              <button type="button" class="dk-tile red" :class="{ zero: !ats }" data-testid="gd-tile-at" @click="only('at')"><b>{{ ats }}</b><span>{{ t('grpd.w_at') }}</span><i>{{ t('cmx.go') }}</i></button>
              <button type="button" class="dk-tile amber" :class="{ zero: !reports }" data-testid="gd-tile-reports" @click="only('reports')"><b>{{ reports }}</b><span>{{ t('grpd.w_reports') }}</span><i>{{ t('cmx.go') }}</i></button>
            </div>
            <div v-if="manage" class="dk-setrow">
              <span><router-link to="/merchant/groups/perks">🎁 {{ t('grpd.pk.send') }}</router-link></span>
              <span><router-link to="/merchant/groups/plan">⏰ {{ t('grpd.pk.plan') }}</router-link></span>
            </div>
          </template>
        </div>
      </div>
      <template v-else>
        <header class="ms-head dk-head gd-head">
          <button type="button" class="dk-back" data-testid="gd-back" :aria-label="t('back')" @click="router.replace({ query: {} })"><DeskIcon name="back" :size="22" /></button>
          <button type="button" class="dk-ava gd-ava gd-ava-btn" :style="{ background: groupColor(cur) }" :title="t('gh.d.tab')" data-testid="gd-head-ava" @click="openMoments"><img v-small="60" v-if="brandLogo" :src="brandLogo" alt="" /><template v-else>{{ groupLetter(cur) }}</template><b>{{ t('grp.mark') }}</b></button>
          <span class="dk-ttl gd-ttl"><span class="l1"><b data-testid="gd-name">{{ cur.meetup ? t('grpd.mt.name', { title: cur.name }) : cur.name }}</b><i v-if="cur.is_default" class="dk-chip blue">{{ t('grpd.default') }}</i></span>
            <span class="dk-l2"><span>{{ t('grp.members', { n: cur.members }) }}</span><span>{{ speakLine(cur.speak) }}</span><span>{{ cur.slow_secs ? t('grpd.slow_n', { n: cur.slow_secs }) : t('grpd.slow_off') }}</span><span v-if="allMuted" class="bad" data-testid="gd-muted-line">{{ t('grpd.muted_all_until', { t: whenShort(cur.muted_until!) }) }}</span></span></span>
          <button v-if="cur.status === 'active' && !cur.meetup" type="button" class="dk-ib gd-share-btn" data-testid="gd-share" :title="t('grpd.share')" :aria-label="t('grpd.share')" @click="openShare()"><DeskIcon name="qr" :size="18" /><span>{{ t('grpd.share_short') }}</span></button>
          <button type="button" class="dk-ib ms-info-open" data-testid="gd-info-open" :title="t('grpd.t_info')" :aria-label="t('grpd.t_info')" @click="infoOpen = !infoOpen"><DeskIcon name="user" :size="18" /></button>
          <span class="dk-more">
            <button type="button" class="dk-ib" :class="{ on: moreMenu }" data-testid="gd-more" :title="t('grpd.more')" :aria-label="t('grpd.more')" @click="moreMenu = !moreMenu; allMenu = false"><DeskIcon name="dots" :size="18" /></button>
            <template v-if="moreMenu">
              <div class="dk-menu-mask" @click="moreMenu = false; allMenu = false"></div>
              <div class="dk-menu" data-testid="gd-more-menu">
                <template v-if="cur.status === 'active' && talk">
                  <button type="button" data-testid="gd-notice-btn" @click="openInfo">📢 {{ t('grpd.notice_btn') }}</button>
                  <button type="button" :class="{ bad: allMuted }" data-testid="gd-mute-all" @click="allMenu = !allMenu">🔇 {{ allMuted ? t('grpd.muted_all_until', { t: whenShort(cur.muted_until!) }) : t('grpd.mute_all') }} ▾</button>
                  <template v-if="allMenu">
                    <button v-for="n in MUTE_ALL_STEPS" :key="n" type="button" class="sub" :data-min="n" @click="setMuteAll(n)">{{ muteWord(n) }}</button>
                    <button v-if="allMuted" type="button" class="sub" data-min="0" @click="setMuteAll(0)">{{ t('grpd.unmute_all') }}</button>
                  </template>
                </template>
                <button v-if="cur.status === 'active' && talk" type="button" data-testid="gd-mark" @click="mark(cur)">{{ t(isUnread(cur) ? 'rcp.mark_read' : 'rcp.mark_unread') }}</button>
                <button type="button" @click="openInfo"><DeskIcon name="user" :size="15" /> {{ t('grpd.t_info') }}</button>
              </div>
            </template>
          </span>
        </header>
        <div v-if="cur.meetup && cur.status === 'active'" class="gd-strip gd-banner" data-testid="gd-meetup-strip">{{ t('grpd.mt.strip', { title: cur.meetup.title }) }}
          <router-link :to="`/merchant/meetups/${cur.meetup.id}`" data-testid="gd-meetup-go">{{ cur.meetup.asks ? t('grpd.mt.asks_go', { n: cur.meetup.asks }) : t('grpd.mt.manage') }}</router-link></div>
        <div v-if="cur.status === 'dissolved'" class="gd-strip warn gd-banner">{{ t('grpd.dissolved_note') }}<template v-if="cur.dissolved_note"> · {{ cur.dissolved_note }}</template></div>
        <div v-if="cur.platform_staff_only" class="gd-strip warn gd-banner">{{ t('grpd.platform_staff') }}<template v-if="cur.staff_only_note"> · {{ cur.staff_only_note }}</template></div>
        <div v-if="cur.offers_paused_until && new Date(cur.offers_paused_until) > new Date()" class="gd-strip warn gd-banner">{{ t('grpd.offers_paused', { t: whenShort(cur.offers_paused_until) }) }}</div>
        <div v-if="note" class="gd-strip ok gd-banner" data-testid="gd-note" @click="note = ''">{{ note }}<span class="x" aria-hidden="true">×</span></div>
        <div v-if="!talk" class="ms-pick">{{ t('grpd.readonly') }}</div>
        <div v-else ref="box" class="cp-list gd-list" data-testid="gd-list" @click.self="picked = 0">
          <button v-if="more" type="button" class="btn link small gd-older" data-testid="gd-older" @click="older">{{ t('grp.more') }}</button>
          <template v-for="(m, i) in msgs" :key="m.seq">
            <div v-if="stamp(i)" class="cp-day">{{ whenShort(m.sent_at) }}</div>
            <GroupBubble :m="m" viewer="store" :side="side" :brand="brandName" :logo="brandLogo" :on="picked === m.seq"
              @pick="m.kind !== 'deleted' && pickMsg(m)" @who="e => cardOf(m.who.customer_id, m.who.name, e)" @sticker="v => (bigMsg = v)" @perk="w => bubblePerk(m, w)" @post="openMoments()">
              <div v-if="picked === m.seq && m.read_at" class="gd-readby" data-testid="gd-read-by">{{ seenOf(m) }}</div>
              <div v-if="picked === m.seq" class="gc-acts gd-msg-acts" data-testid="gd-acts">
                <button v-if="canWrite" type="button" data-testid="gd-quote" @click="quote(m)">{{ t('grpd.quote') }}</button>
                <template v-if="m.who.kind === 'customer' && m.who.customer_id">
                  <button v-if="canWrite" type="button" data-testid="gd-at" @click="atThem(m.who.customer_id!, m.who.name)">{{ t('grpd.at') }}</button>
                  <router-link :to="privateTo(m.who.customer_id!)" data-testid="gd-private">{{ t('grpd.private') }}</router-link>
                </template>
                <button v-if="cur.status === 'active' && pickable(m)" type="button" data-testid="gd-pick" :data-on="m.picked || null" @click="togglePick(m)">{{ m.picked ? t('gh.d.unpick') : t('gh.d.pick') }}</button>
                <button type="button" data-testid="gd-delete" @click="del(m)">{{ t('grpd.delete') }}</button>
                <template v-if="m.who.kind === 'customer' && m.who.customer_id">
                  <button type="button" data-testid="gd-mute" @click="muting = !muting">{{ t('grpd.mute') }} ▾</button>
                  <button type="button" data-testid="gd-remove" @click="remove(m.who.customer_id!, m.who.name)">{{ t('grpd.remove') }}</button>
                  <button v-if="manage" type="button" class="bad" data-testid="gd-ban" @click="ban(m.who.customer_id!, m.who.name)">{{ t('grpd.ban') }}</button>
                  <button type="button" data-testid="gd-report" @click="picked = 0; reporting = m">{{ t('grpd.report') }}</button>
                </template>
              </div>
              <div v-if="picked === m.seq && muting && m.who.customer_id" class="gc-acts gd-msg-acts" data-testid="gd-mute-menu">
                <button v-for="n in MUTE_STEPS" :key="n" type="button" :data-min="n" @click="mute(m.who.customer_id!, n)">{{ muteWord(n) }}</button>
                <button type="button" data-min="0" @click="mute(m.who.customer_id!, 0)">{{ t('grpd.unmute') }}</button>
              </div>
            </GroupBubble>
            <div v-if="m.seq === seenSeq && picked !== m.seq" class="cp-seen gd-seen" data-testid="gd-seen" :data-by="m.read_by || null">
              <svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12Z" /><circle cx="12" cy="12" r="3" /></svg>{{ seenOf(m) }}</div>
          </template>
          <GroupBubble v-for="p in pendingHere" :key="p.m.client_id" :m="p.m" viewer="store" :side="side" :brand="brandName" :logo="brandLogo" :state="p.state"
            @pick="p.state === 'failed' && post(p)" />
          <div v-for="it in videos.going.value" :key="it.cid" class="gd-going" data-testid="gd-video-going"><ChatVideoBubble :it="it" /></div>
        </div>
        <template v-if="canWrite">
          <div v-if="answering || mentions.length" class="gc-answering" data-testid="gd-answering">
            <span><b v-for="x in mentions" :key="x.id" class="gm-at">@{{ x.name }}</b><template v-if="answering">{{ t('grpd.answering', { name: answering.who.name }) }}：{{ quoteLine(quoteOf(answering)) }}</template></span>
            <button type="button" class="btn link small" :aria-label="t('close')" @click="answering = null; mentions = []">×</button>
          </div>
          <div v-if="stk" class="cp-stkwrap"><StickerPanel :side="side" @send="sendStk" @emoji="putEmoji" @locked="lockOpen = true" @close="stk = false" /></div>
          <div class="gd-tools">
            <button type="button" data-testid="gd-cards" @click="picking = 'msg'">▭ {{ t('grpd.card') }}</button>
            <span v-if="manage" class="gd-menu-wrap">
              <button type="button" :class="{ on: perkMenu }" data-testid="gd-perk" @click="perkMenu = !perkMenu">🎁 {{ t('grpd.pk.menu') }} ▾</button>
              <span v-if="perkMenu" class="gd-menu gd-menu-up" data-testid="gd-perk-menu">
                <button v-for="k in ['coupon', 'rush', 'poll']" :key="k" type="button" :data-kind="k" @click="toPerks(k)">{{ t('grpd.pk.t_' + k) }}</button>
              </span>
            </span>
            <button v-if="manage" type="button" data-testid="gd-plan" @click="toPlan">⏰ {{ t('grpd.pk.schedule') }}</button>
            <span v-if="offers" class="gd-offers" :class="{ none: !!offers.why }" data-testid="gd-offers" :data-left="offers.left" :title="offerLine(offers)">{{ offerLine(offers) }}</span>
          </div>
          <form class="cp-box gd-box" @submit.prevent="send">
            <div class="gd-field">
              <button type="button" class="gd-ico" :class="{ on: stk }" data-testid="gd-stickers" :title="t('grpd.stk')" :aria-label="t('grpd.stk')" @click="stk = !stk">
                <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="12" r="9" /><path d="M8.5 14.5c.9 1.2 2.1 1.8 3.5 1.8s2.6-.6 3.5-1.8" /><circle cx="9" cy="10" r=".6" fill="currentColor" /><circle cx="15" cy="10" r=".6" fill="currentColor" /></svg>
              </button>
              <textarea ref="input" v-model="draft" rows="1" maxlength="500" :placeholder="t('grpd.input')" data-testid="gd-input" @keydown="key" @focus="stk = false"></textarea>
              <label class="gd-ico" :title="t('grpd.pic')" :aria-label="t('grpd.pic')"><input type="file" accept="image/*" multiple hidden data-testid="gd-file" @change="pickImage" />
                <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" aria-hidden="true"><rect x="3.5" y="5" width="17" height="14" rx="2.5" /><circle cx="9" cy="10" r="1.6" /><path d="m20.5 16-5-5-8 8" /></svg>
              </label>
              <button v-if="desk?.video" type="button" class="gd-ico" :title="t('cv.title')" :aria-label="t('cv.title')" data-testid="gd-video" @click="videos.ask()">
                <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="3" y="6" width="12.5" height="12" rx="2.5" /><path d="m15.5 10.5 5-3v9l-5-3z" /></svg>
              </button>
            </div>
            <button class="gd-send" :disabled="!draft.trim()" data-testid="gd-send">{{ t('ch.send') }}</button>
          </form>
        </template>
      </template>
    </section>

    <div v-if="cur && infoOpen" class="ms-info-mask" @click="infoOpen = false"></div>
    <aside v-if="cur" class="ms-info dk-info gd-info" :class="{ open: infoOpen }" data-testid="gd-info">
      <div class="ms-info-top"><h4>{{ t('grpd.t_info') }}</h4><button type="button" class="btn link small" @click="infoOpen = false">{{ t('close') }}</button></div>
      <div class="dk-card" data-testid="gd-card">
        <div class="dk-who"><button type="button" class="dk-ava gd-ava gd-ava-btn" :style="{ background: groupColor(cur) }" :title="t('gh.d.tab')" data-testid="gd-card-ava" @click="openMoments">{{ groupLetter(cur) }}<b>{{ t('grp.mark') }}</b></button>
          <div><b>{{ cur.name }}</b><small><template v-if="multiBrand() && brandName">{{ brandName }} · </template>{{ cur.meetup ? t('grpd.mt.kind') : `${t('grpd.code')} ${cur.code}` }}</small></div></div>
        <div class="dk-stats">
          <div><b>{{ cur.members }}</b><span>{{ t('grpd.st_members') }}</span></div>
          <div><b :class="{ red: cur.ats > 0 }">{{ cur.ats }}</b><span>{{ t('grpd.f_at') }}</span></div>
          <div v-if="offers"><b>{{ offers.left }}</b><span>{{ t('grpd.st_offers') }}</span></div>
          <div v-else><b :class="{ amber: cur.reports > 0 }">{{ cur.reports }}</b><span>{{ t('grpd.f_reports') }}</span></div>
        </div>
      </div>
      <div class="dk-tabs gd-tabs" role="tablist">
        <button type="button" role="tab" :class="{ on: tab === 'info' }" data-testid="gd-t-info" @click="tab = 'info'">{{ t('grpd.t_info') }}</button>
        <button v-if="talk" type="button" role="tab" :class="{ on: tab === 'moments' }" data-testid="gd-t-moments" @click="tab = 'moments'">{{ t('gh.d.tab') }}</button>
        <button type="button" role="tab" :class="{ on: tab === 'members' }" data-testid="gd-t-members" @click="tab = 'members'">{{ t('grpd.t_members') }}</button>
        <button v-if="manage" type="button" role="tab" :class="{ on: tab === 'perks' }" data-testid="gd-t-perks" @click="tab = 'perks'">{{ t('grpd.t_perks') }}</button>
        <button type="button" role="tab" :class="{ on: tab === 'log' }" data-testid="gd-t-log" @click="tab = 'log'">{{ t('grpd.t_log') }}</button>
      </div>

      <form v-if="tab === 'info'" class="gd-form" data-testid="gd-form" @submit.prevent="save">
        <fieldset :disabled="!manage || cur.status !== 'active'">
          <section class="dk-sec gd-sec">
          <h4>{{ t('grpd.notice') }}</h4>
          <textarea v-model="edit.notice" rows="3" maxlength="500" :aria-label="t('grpd.notice')" data-testid="gd-notice"></textarea>
          <small class="muted">{{ t('grpd.notice_hint') }}</small>
          <div class="gd-cardline">
            <CardMessage v-if="edit.notice_cards.length" :refs="editRefs('notice_cards')" :views="editViews" viewer="store" :mine="false" small />
            <button v-if="edit.notice_cards.length" type="button" class="btn link small" @click="edit.notice_cards = []">×</button>
            <button v-else type="button" class="btn link small" data-testid="gd-notice-card" @click="picking = 'notice'">＋ {{ t('grpd.add_card') }}</button>
          </div>
          </section>
          <section class="dk-sec gd-sec">
          <h4>{{ t('grpd.sec_about') }}</h4>
          <label><span>{{ t('grpd.name') }}</span><input v-model="edit.name" maxlength="30" data-testid="gd-edit-name" /></label>
          <label><span>{{ t('grpd.intro') }}</span><textarea v-model="edit.intro" rows="2" maxlength="200"></textarea></label>
          <label><span>{{ t('grpd.welcome') }}</span><textarea v-model="edit.welcome" rows="2" maxlength="500" data-testid="gd-welcome"></textarea></label>
          <small class="muted">{{ t('grpd.welcome_hint') }}</small>
          <div class="gd-cardline">
            <CardMessage v-if="edit.welcome_cards.length" :refs="editRefs('welcome_cards')" :views="editViews" viewer="store" :mine="false" small />
            <button v-if="edit.welcome_cards.length" type="button" class="btn link small" @click="edit.welcome_cards = []">×</button>
            <button v-else type="button" class="btn link small" @click="picking = 'welcome'">＋ {{ t('grpd.add_card') }}</button>
          </div>
          </section>
          <section class="dk-sec gd-sec">
          <h4>{{ t('grpd.sec_rules') }}</h4>
          <label><span>{{ t('grpd.speak') }}</span>
            <select v-model="edit.speak" data-testid="gd-speak"><option v-for="s in ['all', 'ordered', 'staff']" :key="s" :value="s">{{ speakLine(s as Speak) }}</option></select></label>
          <label><span>{{ t('grpd.slow') }}</span>
            <select v-model.number="edit.slow_secs" data-testid="gd-slow"><option v-for="s in desk?.slow_steps ?? [0, 10, 30, 60, 300]" :key="s" :value="s">{{ s ? t('grpd.slow_n', { n: s }) : t('grpd.slow_off') }}</option></select></label>
          <label v-if="!cur?.meetup" class="chk"><input v-model="edit.is_default" type="checkbox" /> {{ t('grpd.is_default') }}</label>
          <label class="chk"><input v-model="edit.news_on" type="checkbox" data-testid="gd-news-on" /> {{ t('grpd.news_on') }}</label>
          <small class="muted">{{ t('grpd.history', { n: desk?.history_days ?? 3 }) }}</small>
          </section>
          <div v-if="manage" class="gd-savebar"><button class="btn primary block" :disabled="saving || filledFor !== cur?.id" data-testid="gd-save">{{ t('grpd.save') }}</button></div>
        </fieldset>
        <template v-if="cur.status === 'active'">
          <!-- a meetup's group has no code nor poster: those going are in it (HZ89) -->
          <template v-if="!cur.meetup">
          <section class="dk-sec gd-sec">
          <h4>{{ t('grpd.code') }}</h4>
          <div class="gd-code"><code data-testid="gd-code">{{ cur.code }}</code>
            <button type="button" class="btn link small" @click="copy(cur.code)">{{ t('grpd.copy') }}</button>
            <button type="button" class="btn link small" data-testid="gd-qr" @click="openShare()">{{ t('grpd.share') }}</button>
            <button v-if="manage" type="button" class="btn link small" data-testid="gd-reset-code" @click="resetCode">{{ t('grpd.reset_code') }}</button></div>
          <small class="muted">{{ t('grpd.code_hint') }}</small>
          <template v-if="brandCode">
            <h4 class="sub">{{ t('grpd.brand_code') }}</h4>
            <div class="gd-code"><code data-testid="gd-brand-code">{{ brandCode }}</code>
              <button type="button" class="btn link small" @click="copy(brandCode)">{{ t('grpd.copy') }}</button>
              <button type="button" class="btn link small" data-testid="gd-brand-qr" @click="openShare(true)">{{ t('grpd.share') }}</button>
              <button v-if="manage" type="button" class="btn link small" @click="resetBrand">{{ t('grpd.reset_code') }}</button></div>
            <small class="muted">{{ t('grpd.brand_code_hint') }}</small>
          </template>
          </section>
          <section class="dk-sec gd-sec">
          <h4>{{ t('grpd.ps.title') }}</h4>
          <div class="gd-code">
            <button type="button" class="btn small" :disabled="!!posting" data-testid="gd-poster-a5" @click="poster('a5')">⬇ {{ t('grpd.ps.a5') }}</button>
            <button type="button" class="btn small" :disabled="!!posting" data-testid="gd-poster-bag" @click="poster('bag')">⬇ {{ t('grpd.ps.bag') }}</button>
          </div>
          <small class="muted">{{ t('grpd.ps.h') }}</small>
          <label v-if="manage" class="chk gd-receipt"><input type="checkbox" :checked="receiptOn" data-testid="gd-receipt-qr" @change="toggleReceipt" /> {{ t('grpd.ps.receipt') }}</label>
          <small v-if="manage" class="muted">{{ t('grpd.ps.receipt_h') }}</small>
          </section>
          </template>
          <button v-if="manage" type="button" class="btn block gd-dissolve" data-testid="gd-dissolve" @click="dissolve">{{ t('grpd.dissolve') }}</button>
        </template>
      </form>

      <div v-else-if="tab === 'members'" class="gd-members" data-testid="gd-members">
        <label class="ox-search"><input v-model="mq" type="search" :placeholder="t('grpd.member_search')" data-testid="gd-member-q" /></label>
        <div class="row between">
          <span class="ox-chips"><button :class="{ on: !mfilter }" @click="mfilter = ''">{{ t('grpd.f_in') }}</button><button :class="{ on: mfilter === 'left' }" data-testid="gd-f-left" @click="mfilter = 'left'">{{ t('grpd.f_left') }}</button></span>
          <button v-if="manage" type="button" class="btn link small" data-testid="gd-bans" @click="showBans">{{ t('grpd.bans') }} ›</button>
        </div>
        <template v-if="bans">
          <div v-if="!bans.length" class="small muted">{{ t('grpd.no_members') }}</div>
          <div v-for="b in bans" :key="b.customer_id" class="gd-mem row between" data-testid="gd-ban-row"><span>{{ b.name }} <small class="muted">{{ b.by }} · {{ dayOf(b.at) }}</small></span>
            <button type="button" class="btn link small" data-testid="gd-unban" @click="unban(b)">{{ t('grpd.unban') }}</button></div>
          <hr />
        </template>
        <div v-if="!members.length" class="small muted">{{ t('grpd.no_members') }}</div>
        <div v-for="x in members" :key="x.customer_id" class="gd-mem" :class="{ on: openMember === x.customer_id }" data-testid="gd-member" :data-id="x.customer_id">
          <button type="button" class="gd-mem-row" @click="openMember = openMember === x.customer_id ? 0 : x.customer_id">
            <span class="gm-ava cc-tap" role="button" tabindex="0" :title="t('ccd.label')" data-testid="gd-member-ava" @click.stop="cardOf(x.customer_id, x.name, $event)"
              @keydown.enter.stop.prevent="cardOf(x.customer_id, x.name, $event)"><img v-if="x.avatar && x.handle" :src="`/api/v1/people/${x.handle}/avatar`" alt="" /><i v-else>{{ [...x.name][0] }}</i></span>
            <span class="grow"><b>{{ x.name }}</b><small>{{ x.member_no ? t('grpd.m_no', { no: x.member_no }) + ' · ' : '' }}{{ t('grpd.m_orders', { n: x.orders }) }}</small></span>
            <span v-if="x.muted_until" class="tag warn">{{ t('grpd.mute') }}</span>
          </button>
          <div v-if="openMember === x.customer_id" class="gd-mem-detail" data-testid="gd-member-detail">
            <small class="muted">{{ t('grpd.m_phone') }}</small>
            <div>{{ t('grpd.m_joined', { t: dayOf(x.joined_at), src: t('grpd.src.' + (x.source || 'store')) }) }}</div>
            <div v-if="x.last_order_at">{{ t('grpd.m_last', { t: dayOf(x.last_order_at) }) }}</div>
            <div v-if="x.left_at">{{ t('grpd.m_left', { t: dayOf(x.left_at), how: t('grpd.how.' + (x.left_how || 'self')) }) }}</div>
            <div v-if="x.muted_until">{{ forever(x.muted_until) ? t('grpd.m_muted_forever') : t('grpd.m_muted', { t: whenShort(x.muted_until) }) }}</div>
            <div>{{ x.muted || x.removed ? t('grpd.m_record', { m: x.muted, r: x.removed }) : t('grpd.m_clean') }}</div>
            <div v-if="x.spoke" class="small ok-text">{{ t('grpd.m_spoke') }}</div>
            <div v-if="!x.left_at && cur.status === 'active'" class="gd-mem-acts">
              <router-link class="btn small" :to="privateTo(x.customer_id)">{{ t('grpd.private') }}</router-link>
              <button v-if="canWrite" type="button" class="btn small" @click="atThem(x.customer_id, x.name)">{{ t('grpd.at') }}</button>
              <select class="btn small" :value="''" data-testid="gd-member-mute" @change="mute(x.customer_id, Number(($event.target as HTMLSelectElement).value))">
                <option value="" disabled>{{ t('grpd.mute') }} ▾</option>
                <option v-for="n in MUTE_STEPS" :key="n" :value="n">{{ muteWord(n) }}</option>
                <option v-if="x.muted_until" :value="0">{{ t('grpd.unmute') }}</option>
              </select>
              <button type="button" class="btn small" @click="remove(x.customer_id, x.name)">{{ t('grpd.remove') }}</button>
              <button v-if="manage" type="button" class="btn small bad" data-testid="gd-member-ban" @click="ban(x.customer_id, x.name)">{{ t('grpd.ban') }}</button>
            </div>
          </div>
        </div>
      </div>

      <div v-else-if="tab === 'moments'" class="gd-moments" data-testid="gd-moments">
        <div class="gd-mo-top">
          <router-link v-if="cur.status === 'active'" :to="{ path: '/merchant/posts', query: { group: String(cur.id) } }" class="btn small primary" data-testid="gd-mo-new">＋ {{ t('gh.d.new') }}</router-link>
          <small class="muted">{{ t('gh.d.hint') }}</small>
        </div>
        <div v-if="moments && !moments.items.length" class="small muted gd-mo-none" data-testid="gd-mo-none">{{ t('gh.d.none') }}</div>
        <div v-for="it in moments?.items ?? []" :key="moKey(it)" class="gd-mo" data-testid="gd-mo" :data-kind="it.kind" :data-id="it.post?.id ?? it.pick?.msg.id" :data-pinned="it.pinned || null">
          <span class="th"><img v-small="80" v-if="moThumb(it)" :src="moThumb(it)" alt="" loading="lazy" /><i v-else>{{ [...moLine(it)][0] }}</i></span>
          <div class="main">
            <div class="l1"><i class="kind" :class="it.kind">{{ it.kind === 'pick' ? t('gh.pick') : it.kind === 'group' ? t('gh.group_only') : t('gh.to_public') }}</i>
              <i v-if="it.pinned" class="kind pin">{{ t('gh.pinned') }}</i><span class="txt">{{ moLine(it) }}</span></div>
            <div class="l2">
              <template v-if="it.post">{{ whenShort(it.post.at) }} · {{ t('gh.d.views', { n: it.post.stats?.views ?? 0 }) }} · {{ t('gh.d.likes', { n: it.post.likes }) }} · {{ t('gh.d.comments', { n: it.post.comment_count }) }}</template>
              <template v-else-if="it.pick">{{ it.pick.msg.who.name }} · {{ t('gh.picked_by', { by: it.pick.by || brandName }) }}</template>
            </div>
            <div class="ops">
              <template v-if="it.post">
                <button type="button" class="btn link small" data-testid="gd-mo-comments" @click="moComments(it)">{{ t('gh.d.comments', { n: it.post.comment_count }) }} ›</button>
                <button v-if="cur.status === 'active'" type="button" class="btn link small" data-testid="gd-mo-pin" @click="moPin(it)">{{ it.pinned ? t('gh.d.unpin') : t('gh.d.pin') }}</button>
              </template>
              <button v-else-if="it.pick && cur.status === 'active'" type="button" class="btn link small" data-testid="gd-mo-unpick" @click="moUnpick(it)">{{ t('gh.d.unpick') }}</button>
            </div>
          </div>
        </div>
        <button v-if="moments?.more" type="button" class="btn block small" :disabled="momentsBusy" @click="loadMoments(true)">{{ t('grp.more') }}</button>
        <div v-if="moments" class="gd-mo-foot" data-testid="gd-mo-picks">{{ t('gh.d.picks', { n: moments.picks, max: moments.picks_max }) }}</div>
      </div>

      <div v-else-if="tab === 'perks'" class="gd-perks" data-testid="gd-perks">
        <div class="row between">
          <router-link :to="{ path: '/merchant/groups/perks', query: { g: String(cur.id) } }" class="btn small primary" data-testid="gd-perks-new">🎁 {{ t('grpd.pk.send') }}</router-link>
          <router-link :to="{ path: '/merchant/groups/plan', query: { g: String(cur.id) } }" class="btn link small" data-testid="gd-perks-plan">{{ t('grpd.pk.plan') }} ›</router-link>
        </div>
        <div v-if="!perks.length" class="small muted">{{ t('grpd.pk.none') }}</div>
        <div v-for="p in perks" :key="p.id" class="gd-perk" data-testid="gd-perk-row" :data-kind="p.kind" :data-state="p.state">
          <span class="grow"><b>{{ perkLine(p) }}</b>
            <small class="muted">{{ perkState(p) }} · {{ p.kind === 'poll' ? t('grp.pk.voters', { n: p.voters ?? 0 }) : p.kind === 'run' ? perkClaims(p) : t('grp.pk.how', { c: p.claims ?? 0, u: p.used ?? 0 }) }}
              <template v-if="p.gone_secs"> · {{ t('grpd.pk.gone_in', { s: p.gone_secs }) }}</template></small></span>
          <router-link v-if="p.kind === 'run' && p.run" class="btn link small" :to="runPage(p)" data-testid="gd-perk-run">{{ t('rn.banner_back') }}</router-link>
          <button v-else-if="p.state !== 'ended'" type="button" class="btn link small" data-testid="gd-perk-end" @click="perkAct(p, 'end')">{{ t(p.kind === 'poll' ? 'grp.pk.end_poll' : 'grp.pk.end') }}</button>
          <button v-else-if="p.kind === 'poll' && !p.result_sent" type="button" class="btn link small" data-testid="gd-perk-result" @click="perkAct(p, 'result')">{{ t('grp.pk.post_result') }}</button>
        </div>
      </div>

      <div v-else class="gd-log" data-testid="gd-log">
        <div v-if="!log.length" class="small muted">{{ t('grpd.log_none') }}</div>
        <div v-for="(l, i) in log" :key="i" class="gd-log-line"><span>{{ logLine(l) }}</span><small class="muted">{{ whenShort(l.at) }}</small></div>
      </div>
    </aside>
  </div>
  </div>

  <div v-if="making" class="sheet-mask" @click.self="making = false">
    <form class="sheet gd-make" data-testid="gd-make" @submit.prevent="make">
      <div class="sheet-head row between"><b>{{ t('grpd.create_title') }}</b><button type="button" class="btn link" @click="making = false">{{ t('close') }}</button></div>
      <div class="gd-form">
        <label v-if="multiBrand()"><span>{{ t('grpd.brand') }}</span>
          <select v-model.number="mk.brand_id"><option v-for="b in brandsHere()" :key="b.id" :value="b.id">{{ b.name }}</option></select></label>
        <label><span>{{ t('grpd.name') }}</span><input v-model="mk.name" maxlength="30" required data-testid="gd-make-name" /></label>
        <label><span>{{ t('grpd.intro') }}</span><textarea v-model="mk.intro" rows="2" maxlength="200" :placeholder="t('grpd.intro_ph')"></textarea></label>
        <label><span>{{ t('grpd.speak') }}</span>
          <select v-model="mk.speak"><option v-for="s in ['all', 'ordered', 'staff']" :key="s" :value="s">{{ speakLine(s as Speak) }}</option></select></label>
        <label><span>{{ t('grpd.slow') }}</span>
          <select v-model.number="mk.slow_secs"><option v-for="s in desk?.slow_steps ?? [0, 10, 30, 60, 300]" :key="s" :value="s">{{ s ? t('grpd.slow_n', { n: s }) : t('grpd.slow_off') }}</option></select></label>
        <small class="muted">{{ t('grpd.history', { n: desk?.history_days ?? 3 }) }}</small>
        <label><span>{{ t('grpd.welcome') }}</span><textarea v-model="mk.welcome" rows="2" maxlength="500"></textarea></label>
        <div v-if="makeErr" class="banner bad small" data-testid="gd-make-error">{{ makeErr }}</div>
        <button class="btn primary block" :disabled="makeBusy || !mk.name.trim()" data-testid="gd-make-go">{{ t('grpd.create') }}</button>
      </div>
    </form>
  </div>
  <CardPicker v-if="picking && cur" mode="desk" :bid="bid" :brand="cur.brand_id" :post="picking !== 'msg'" @send="cardsPicked" @close="picking = ''" />
  <StickerBig v-if="bigMsg" :view="bigMsg" :side="side" :send="canWrite" :send-label="t('stk.send_same')" @send="v => { bigMsg = null; sendStk(v) }" @locked="bigMsg = null; lockOpen = true" @close="bigMsg = null" />
  <StickerLock v-if="lockOpen" :bid="bid" :owner="owner" @close="lockOpen = false" />
  <input ref="videoIn" type="file" accept="video/*,.mov,.mkv,.m4v" hidden data-testid="gd-video-file" @change="videos.picked" />
  <ChatVideoPick v-if="videos.looking.value" :it="videos.looking.value" @sent="videos.sent" @close="videos.looking.value = null" />
  <GroupReport v-if="reporting" :title="t('grpd.report_title')" :video="reporting.kind === 'video'" :send="sendReport" @close="reporting = null" @done="reporting = null; note = t('grpd.reported')" />
  <GroupShare v-if="sharing && cur" :key="cur.id" :brand="brandName || cur.name" :logo="brandLogo" :group="cur.name" :line="shareLine" :gift="shareGift"
    :codes="shareCodes" :start="shareStart" @close="sharing = false" v-slot="{ code }">
    <div class="gsh-print">
      <span>{{ t('grpd.ps.print') }}</span>
      <button type="button" class="btn small" :disabled="!!posting" data-testid="gsh-poster-a5" @click="poster('a5', code)">⬇ {{ t('grpd.ps.a5') }}</button>
      <button type="button" class="btn small" :disabled="!!posting" data-testid="gsh-poster-bag" @click="poster('bag', code)">⬇ {{ t('grpd.ps.bag') }}</button>
    </div>
  </GroupShare>
  <CustomerCard v-if="cc && cur" :bid="bid" :cid="cc.cid" from="group" :ref-id="cur.id" :name="cc.name" :at="cc"
    @close="cc = null" @member="memberOf({ who: { customer_id: cc.cid } }); cc = null" @moments="(o, c) => { cm = { cid: cc!.cid, ours: o, card: c }; cc = null }" />
  <CustomerMoments v-if="cm && cur" :bid="bid" :cid="cm.cid" from="group" :ref-id="cur.id" :card="cm.card" :ours="cm.ours" @close="cm = null" />
  </div>
</template>

<style>
/* The groups page in the customer messages' look: the shared parts are the
   dk- ones in chat/deskpage.css; here only what a group has of its own. */
.gd-ava { position: relative; overflow: visible; border-radius: 12px; background: var(--brand, #a02c20); color: #fff; }
.dk-ava.gd-ava { border-radius: 12px; }
.dk-who .dk-ava.gd-ava { border-radius: 14px; }
.gd-ava img { width: 100%; height: 100%; object-fit: cover; border-radius: inherit; }
button.gd-ava-btn { border: 0; padding: 0; cursor: pointer; font: inherit; font-weight: 700; }
/* 群动态 (docs/PROFILE_MOMENTS_DESIGN.md §9): the group's home as the store sees it */
.gd-moments { display: grid; gap: 10px; }
.gd-mo-top { display: grid; gap: 6px; justify-items: start; }
.gd-mo { display: grid; grid-template-columns: 44px minmax(0, 1fr); gap: 10px; padding: 10px 0; border-bottom: 1px solid var(--line, #eadfce); }
.gd-mo .th { width: 44px; height: 44px; border-radius: 8px; overflow: hidden; background: #f3eee7; display: grid; place-items: center; color: #8a7768; font-weight: 700; }
.gd-mo .th img { width: 100%; height: 100%; object-fit: cover; }
.gd-mo .th i { font-style: normal; }
.gd-mo .main { min-width: 0; display: grid; gap: 3px; }
.gd-mo .l1 { display: flex; gap: 6px; align-items: center; min-width: 0; }
.gd-mo .txt { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 13.5px; }
.gd-mo .kind { flex: none; font-style: normal; font-size: 11px; line-height: 16px; padding: 0 5px; border-radius: 4px; background: #f3eee7; color: #6b5a4c; }
.gd-mo .kind.group { background: #fbe7b3; color: #8a5a00; }
.gd-mo .kind.pick { background: var(--brand, #a02c20); color: #fff; }
.gd-mo .kind.pin { background: #fff; border: 1px solid #e2c9a6; color: #8a5a00; }
.gd-mo .l2 { font-size: 12px; color: var(--muted, #8a7768); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.gd-mo .ops { display: flex; gap: 12px; }
.gd-mo-foot { font-size: 12.5px; color: var(--muted, #8a7768); text-align: end; }
.gd-ava b { position: absolute; inset-inline-end: -3px; bottom: -3px; background: var(--gold, #f4cf73); color: var(--brand, #a02c20); font-size: 9px; line-height: 13px; padding: 0 3px; border-radius: 4px; }
.ms-row.gone { opacity: .6; }
.gd-hlink { text-decoration: none; }
.gd-new { background: var(--brand); border-color: var(--brand); color: #fff8f2; }
.gd-new .dk-word { margin-inline-start: 2px; }
.gd-wic { font-size: 30px; font-weight: 800; }
.dk-setrow a { color: var(--brand); font-weight: 600; text-decoration: none; }
/* the small tags under a row and in a title */
.dk-chip.quiet { background: #f3eee7; color: #6b5a4c; } .dk-chip.red { background: #fde8e7; color: #b42318; }
.dk-chip.amber { background: #fdf1d3; color: #8a5a00; } .dk-chip.blue { background: #e8effc; color: #2456b3; }
.gd-ttl .l1 { display: flex; gap: 8px; align-items: center; min-width: 0; }
.gd-ttl .l1 b { min-width: 0; }
.gd-ttl .l1 .dk-chip { flex: none; }
.gd-ttl .dk-l2 { display: block; overflow: hidden; text-overflow: ellipsis; }
.gd-ttl .dk-l2 > span { display: inline; } .gd-ttl .dk-l2 .bad { color: #b42318; font-weight: 600; }
.dk-menu > button.sub { padding-inline-start: 34px; }
/* the group's state under the title: a slim line each */
.gd-strip { flex: none; display: flex; gap: 8px; align-items: center; padding: 7px 16px; font-size: 13px; border-bottom: 1px solid; }
.gd-strip.warn { background: #fff7e6; border-color: #f1e0c0; color: #8a5a12; }
.gd-strip.ok { background: #e9f5ec; border-color: #cfe7d6; color: #1f7a46; cursor: pointer; }
.gd-strip .x { margin-inline-start: auto; opacity: .7; }
.gd-list { gap: 12px; }
.gd-older { align-self: center; }
.gd-msg-acts { flex-wrap: wrap; }
.gd-seen { margin-inline-start: 50px; }
.gd-readby { font-size: 12px; color: #8a7a6c; margin: 2px 0 0; }
.gd-msg-acts a { color: #fff; font-size: 13px; padding: 5px 10px; }
/* under the messages: the line of tools (like the quick replies), then the box */
.gd-tools { flex: none; display: flex; gap: 6px; align-items: center; padding: 7px 16px 3px; background: var(--card); border-top: 1px solid var(--line); min-width: 0; }
.gd-tools > button, .gd-tools .gd-menu-wrap > button { flex: none; border: 1px solid #e6d3bd; background: #fff; color: #4a3428; border-radius: 14px; padding: 3px 11px; font: inherit; font-size: 13px; cursor: pointer; white-space: nowrap; }
.gd-tools .on { border-color: var(--brand); color: var(--brand); }
.gd-menu-wrap { position: relative; flex: none; }
.gd-menu { position: absolute; z-index: 30; display: grid; background: #fff; border: 1px solid var(--line); border-radius: 10px; box-shadow: 0 10px 28px rgba(47, 24, 16, .16); min-width: 150px; padding: 5px; }
.gd-menu button { border: 0; border-radius: 7px; background: none; text-align: start; padding: 8px 12px; font: inherit; font-size: 13.5px; cursor: pointer; white-space: nowrap; }
.gd-menu button:hover { background: #faf3ea; }
.gd-menu-up { bottom: calc(100% + 6px); inset-inline-start: 0; }
.gd-offers { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; margin-inline-start: auto; font-size: 12.5px; color: #8a5a12; background: #fdf3dc; border-radius: 10px; padding: 3px 10px; }
.gd-offers.none { color: #6b5a4c; background: #f2ece7; }
.cp-box.gd-box { gap: 10px; align-items: flex-end; padding: 8px 14px calc(10px + env(safe-area-inset-bottom)); }
.gd-field { flex: 1; min-width: 0; display: flex; align-items: flex-end; gap: 2px; background: #fff; border: 1px solid var(--line); border-radius: 22px; padding: 3px 6px; }
.gd-field:focus-within { border-color: #d9b48c; box-shadow: 0 0 0 3px rgba(160, 44, 32, .08); }
.cp-box.gd-box textarea { background: none; border-radius: 0; padding: 8px 4px; min-height: 36px; outline: none; }
/* a long hint stays on one line, so the empty box is not two lines high on a phone */
.cp-box.gd-box textarea:placeholder-shown { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.gd-going { align-self: flex-end; max-width: 80%; }
.gd-ico { flex: none; width: 34px; height: 36px; display: grid; place-items: center; border: 0; background: none; color: #8a7464; cursor: pointer; padding: 0; border-radius: 50%; }
.gd-ico:hover, .gd-ico.on { color: var(--brand); }
.gd-send { flex: none; height: 42px; min-width: 64px; padding: 0 18px; border: 0; border-radius: 21px; background: var(--brand, #a02c20); color: #fff8f2; font: inherit; font-weight: 700; cursor: pointer; }
.gd-send:disabled { background: #d9b9ae; cursor: default; }
/* the right: the group's card, tabs, then blocks */
.gd-info { grid-auto-rows: max-content; }
.dk-stats b.red { color: #d14a2c; } .dk-stats b.amber { color: #b7791f; }
.gd-tabs { position: sticky; top: 0; z-index: 2; background: #fdf8f0; margin: 0 -14px; padding: 0 14px; }
.gd-form { display: grid; gap: 12px; }
.gd-form fieldset { border: 0; padding: 0; margin: 0; display: grid; gap: 12px; min-width: 0; }
.gd-sec { background: #fff; border: 1px solid var(--line); border-radius: 12px; padding: 12px; }
.gd-sec > h4.sub { margin-top: 4px; }
.gd-form label { display: grid; gap: 4px; font-size: 13px; color: #6b5a4c; }
.gd-form label.chk { display: flex; gap: 8px; align-items: center; color: var(--ink); }
.gd-form input:not([type=checkbox]), .gd-form textarea, .gd-form select { font: inherit; font-size: 14px; padding: 7px 10px; border: 1px solid var(--line); border-radius: 8px; width: 100%; background: #fff; color: var(--ink); }
.gd-savebar { position: sticky; bottom: 0; z-index: 2; margin: 0 -14px; padding: 10px 14px 14px; background: #fdf8f0; box-shadow: 0 -6px 10px -6px rgba(80, 40, 10, .14); }
.gd-cardline { display: flex; gap: 6px; align-items: flex-start; }
.gd-code { display: flex; flex-wrap: wrap; gap: 4px 8px; align-items: center; }
.gd-code code { background: #f4ede3; border-radius: 6px; padding: 2px 8px; font-size: 14px; }
.dk-ib.gd-share-btn { width: auto; padding: 0 10px; gap: 5px; display: inline-flex; align-items: center; font: inherit; font-size: 13px; color: var(--brand, #a02c20); border-color: #ecc9bc; }
@media (max-width: 767px) { .dk-head .dk-ib.gd-share-btn { width: 32px; padding: 0; justify-content: center; } .dk-ib.gd-share-btn span { display: none; } }
.gsh-print { display: flex; flex-wrap: wrap; align-items: center; justify-content: center; gap: 6px 8px; border-top: 1px dashed var(--line); padding-top: 10px; font-size: 12.5px; color: var(--muted); }
.gd-dissolve { color: #b42318; border-color: #f0c4bd; }
.gd-perks { display: grid; gap: 8px; }
.gd-perk { display: flex; gap: 8px; align-items: center; border-bottom: 1px solid var(--line); padding: 6px 0; }
.gd-perk .grow { display: grid; gap: 2px; min-width: 0; }
.gd-members { display: grid; gap: 8px; }
.gd-members .ox-search { max-width: none; }
.gd-mem { border-bottom: 1px solid #f1e8dc; }
.gd-mem.on { background: #fbf4ea; border-radius: 10px; }
.gd-mem-row { display: flex; gap: 10px; align-items: center; width: 100%; border: 0; background: none; padding: 8px 4px; text-align: start; font: inherit; cursor: pointer; color: var(--ink); }
.gd-mem-row .grow { display: grid; min-width: 0; } .gd-mem-row small { color: var(--muted); font-size: 12px; }
.gd-mem-detail { display: grid; gap: 4px; padding: 0 8px 10px 50px; font-size: 13px; }
.gd-mem-acts { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 6px; }
.gd-mem-acts .bad { color: #b42318; border-color: #f0c4bd; }
.ok-text { color: #2f7a2a; }
.gd-log { display: grid; gap: 0; }
.gd-log-line { display: flex; justify-content: space-between; gap: 8px; padding: 7px 0; border-bottom: 1px solid #f1e8dc; font-size: 13.5px; }
.gd-log-line small { flex: none; }
.gd-make .gd-form { padding: 12px 16px 18px; max-height: 80vh; overflow-y: auto; }
@media (min-width: 1200px) { .gd.msgs.dk-one.info { grid-template-columns: 320px minmax(0, 1fr) 320px; } }
@media (min-width: 1500px) { .gd.msgs.dk-one.info { grid-template-columns: 340px minmax(0, 1fr) 340px; } }
@media (max-width: 767px) { .gd-new { padding: 0 11px; } }
</style>
