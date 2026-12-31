<script setup lang="ts">
// Platform support: customers and stores write to the platform, and every
// administrator answers from this one shared inbox (the chat server's p_1).
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { orderNoText } from '../../orderNo'
import { post } from '../../api'
import { extend, money, t } from '../../i18n'
import { session } from '../../session'
import { adminSupport, adminSupportChat, adminSupportMark, adminSupportRead, adminSupportReadAll, adminSupportReads, adminSupportResolve, adminSupportSkip, connect, day, describeChat, lastTick, listen,
  type DeskReads as DeskReadsData, type DeskSeen, type ReadMark, type SupportDetail, type SupportRow } from '../../chat'
import RowTick from '../im/RowTick.vue'
import DeskReads from '../im/DeskReads.vue'
import { waitingText, when } from '../../im/receipt'
import ChatPane from '../chat/ChatPane.vue'
import { cardLine } from '../../cards'
import { stickerLine } from '../../stickers'
import AssistCard from '../chat/AssistCard.vue'
import { adminDeleteSupportMemory, adminSupportAssistAct, adminSupportMemories, assistTag, isFact, memoryDay, topFacts,
  type AssistDo, type AssistMemory } from '../../assist'
import { supportIntent, supportThreadRef } from './assistAdmin'
import Pager from './Pager.vue'
import { fmtDate, fmtDateTime } from './util'
import { loadSupportUnread, monitor } from './monitor'
import '../../brands'
import { latest } from '../../retry'
import './cardAdmin'
import { useLive } from '../../live'
import PresenceText from '../im/PresenceText.vue'
import { leaveUnread } from '../../im/seen'
import LevelBadge from '../../level/LevelBadge.vue'
import { typingAt, typingIn, typingOf, typingText } from '../../im/typing'

extend({
  'as.lv_first': ['优先', 'First'], 'as.lv_first_hint': ['这位顾客的等级带“平台客服优先”：没读的消息里排在前面', 'This customer’s level has “support first”: on top among the unread'],
  'as.search': ['搜索顾客、门店、商户、手机号、订单编号或店内单号', 'Search customer, store, merchant, phone, order ID or store order no.'],
  'as.all': ['全部', 'All'], 'as.unread': ['未读', 'Unread'], 'as.open': ['待处理', 'Open'],
  'as.customers': ['顾客', 'Customers'], 'as.stores': ['商家', 'Stores'],
  'as.none': ['还没有人联系平台客服', 'Nobody has contacted support yet'], 'as.pick': ['点左边的会话开始回复', 'Choose a conversation on the left to answer'],
  'as.customer': ['顾客', 'Customer'], 'as.store': ['商家', 'Store'], 'as.guest': ['顾客', 'Customer'],
  // a program answering support through /ops/v1 (docs/OPS_API_DESIGN.md YY49, YY50)
  'as.api_human': ['人工接管', 'With a person'],
  'as.api_human.asked': ['对方要求转人工，程序不再回复', 'They asked for a person: the program no longer answers'],
  'as.api_human.script': ['程序交给了人工', 'The program handed it over'],
  'as.api_human.admin': ['有人回复过，程序不再回复', 'Someone answered here: the program no longer answers'],
  'as.handback': ['交回给程序', 'Back to the program'],
  'as.handback_hint': ['程序接着回这个会话；标记为已解决也会交回去', 'The program answers this one again; marking it resolved hands it back too'],
  'as.resolved': ['已解决', 'Resolved'], 'as.resolve': ['标记为已解决', 'Mark as resolved'], 'as.reopen': ['重新打开', 'Reopen'],
  'as.resolved_by': ['{who} 于 {d} 标记已解决', 'Resolved by {who} on {d}'], 'as.resolve_hint': ['对方再发消息会自动回到“待处理”。', 'A new message from them opens it again.'],
  'as.you': ['客服：', 'Support: '], 'as.image': ['[图片]', '[Picture]'], 'as.order': ['[订单]', '[Order]'],
  'as.shared': ['所有平台管理员共用这个收件箱。对方只看到“平台客服”，看不到是哪位管理员回复的。', 'All administrators share this inbox. The other side sees "Platform support", not who answered.'],
  'as.about': ['这个会话', 'This conversation'], 'as.started': ['开始于 {d}', 'Started {d}'], 'as.not_started': ['还没有消息，可以先发一条', 'No messages yet; you can write first'],
  'as.count': ['共 {n} 条消息', '{n} messages'], 'as.orders': ['最近订单', 'Recent orders'], 'as.since': ['注册于 {d}', 'Joined {d}'],
  'as.muted': ['已被禁止给商家发消息', 'Cannot message stores (muted)'], 'as.store_off': ['这家店的聊天已关闭', 'This store\'s chat is closed'],
  'as.merchant': ['商户：{n}', 'Merchant: {n}'], 'as.to_merchant': ['查看商户 ›', 'Open merchant ›'], 'as.to_store': ['打开店铺页 ›', 'Open store page ›'],
  'as.need': ['待处理需求', 'Requests'], 'as.bot': ['助手接待中', 'With assistant'],
  'as.waiting_hint': ['对方最后一句有管理员看过、3 分钟没人回', 'An administrator saw their last message and nobody replied for 3 minutes'],
  'as.reads_ours': ['只有平台看得到', 'Only the platform sees this'], 'as.peer_title': ['对方读到哪', 'How far they read'],
})

const SIZE = 30
const route = useRoute(), router = useRouter()
const ask = reactive({ q: '', who: '', unread: false, open: false, need: false, bot: false, waiting: false, page: 1 })
// api: a program answers support conversations through /ops/v1 (docs/OPS_API_DESIGN.md YY49)
const list = ref<{ chats: SupportRow[]; total: number; unread: number; open: number; needs?: number; waiting?: number; api?: boolean } | null>(null)
const error = ref(''), loaded = ref<SupportDetail | null>(null)
const party = computed(() => /^[cbs]_\d+$/.test(String(route.query.party ?? '')) ? String(route.query.party) : '')
// What is on screen is the conversation picked in the list, or nothing: a
// late answer for the one picked before is never shown, replied to or closed.
const detail = computed(() => loaded.value?.party === party.value ? loaded.value : null)
const turn = latest()
const me = computed(() => ({ uid: session.user!.id, name: session.user!.display_name || session.user!.username }))

async function load() {
  try {
    const r = await adminSupport({ ...ask, page_size: SIZE })
    list.value = r.list
    // keep the "read" mark of the open conversation current
    const row = r.list.chats.find(c => c.party === party.value)
    if (row && loaded.value?.party === row.party) { loaded.value.peer_read_id = Math.max(loaded.value.peer_read_id, row.peer_read_id); loaded.value.presence = row.presence; loaded.value.marked = row.marked; loaded.value.seen = row.seen; loaded.value.last_id = row.last_id }
  } catch (e) { error.value = (e as Error).message }
}
let typing = 0
watch(() => ask.q, () => { clearTimeout(typing); typing = window.setTimeout(() => { ask.page = 1; void load() }, 300) })
watch(() => [ask.who, ask.unread, ask.open, ask.need, ask.bot, ask.waiting], () => { ask.page = 1; void load() })

// ---- the support assistant's requests (docs/MESSAGE_ASSISTANT_DESIGN.md §8.2) ----
const pane = ref<InstanceType<typeof ChatPane> | null>(null), drafting = ref(false)
const actCase = (id: number, d: AssistDo, rating = '') => adminSupportAssistAct(detail.value!.party, id, d, rating)
const talking = computed(() => detail.value?.cases?.[0]?.status === 'active' || detail.value?.cases?.[0]?.status === 'confirming')
async function showSource(id: string) { if (!(await pane.value?.highlight(id))) error.value = t('ast.no_src') }
// what the support assistant remembers of a customer (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §6.2)
const memories = ref<AssistMemory[]>([]), memOn = ref(true)
async function loadMemories() {
  const p = party.value
  if (!p.startsWith('c_')) { memories.value = []; return }
  const r = await adminSupportMemories(p).catch(() => null)
  if (r && party.value === p) { memories.value = r.memories ?? []; memOn.value = r.on }
}
watch(() => party.value + '|' + (detail.value?.cases ?? []).map(c => c.id + c.status).join(), () => void loadMemories(), { immediate: true })
const memList = computed(() => [...memories.value.filter(isFact), ...memories.value.filter(m => !isFact(m))])
async function forgetMemory(m?: AssistMemory) {
  const p = party.value
  if (!p || (!m && !confirm(t('aa.mem_del_all_confirm')))) return
  try { await adminDeleteSupportMemory(p, m?.id ?? 0); await loadMemories() } catch (e) { error.value = (e as Error).message }
}
async function showMemory(m: AssistMemory) {
  const src = m.src[0]
  if (src && !(src.client_msg_id && await pane.value?.highlight(src.client_msg_id))) error.value = t('ast.mem.src_text', { day: memoryDay(src.at), text: src.text })
}
// the token usage page links a call here by the conversation and the message (§9.3)
async function fromUsage() {
  const thread = Number(route.query.thread), msg = Number(route.query.msg) || 0
  if (!thread) return
  try {
    const r = await supportThreadRef(thread, msg)
    await router.replace({ query: { party: r.party } })
    if (r.client_msg_id) wantMsg = r.client_msg_id
  } catch (e) { error.value = (e as Error).message }
}
let wantMsg = ''
async function paneReady() {
  if (!wantMsg) return
  const id = wantMsg
  wantMsg = ''
  // the conversation is still being read: try again a few times
  for (let n = 0; n < 6; n++) {
    await new Promise(r => window.setTimeout(r, 700))
    if (await pane.value?.highlight(id)) return
  }
}

async function open(p: string) {
  const mine = turn.next()
  loaded.value = null
  if (!p) return
  try {
    const d = await adminSupportChat(p)
    if (mine()) loaded.value = d
  } catch (e) { if (mine()) error.value = (e as { code?: string }).code === 'NOT_FOUND' ? t('not_found') : (e as Error).message }
}
watch(party, p => void open(p), { immediate: true })

// read up to the message on screen (docs/READ_RECEIPT_DESIGN.md §4)
// (of the conversation the pane was of, which is its peer: the last report
// comes as the pane closes for the next one, and went to that one; review
// 21f1e0c F10a-10. A failure goes back to the pane, which reports again)
async function seen(to: number, peer: string) {
  if (!peer) return
  const r = await adminSupportRead(peer, to)
  // what is left unread of the open conversation, as the server has it now:
  // the header's 标为未读 goes by it when its row is not on the list's page
  // (review 21f1e0c F06+F07a+F07b-2: it kept the number of when it was opened)
  if (loaded.value?.party === peer) loaded.value.unread = r.unread
  // The menu's number is read again, not worked out here. It took the row's
  // whole unread off at every report, and a report comes with each stretch
  // read: 10 unread read in two goes took 16 off, and the menu said 0 with
  // 5 left elsewhere (F06+F07a+F07b-12).
  void loadSupportUnread().catch(() => undefined)
  void load()
}
async function activity() {
  const d = detail.value
  if (d) {
    const mine = turn.next()
    const fresh = await adminSupportChat(d.party).catch(() => null)
    if (fresh && mine()) loaded.value = fresh
  }
  void load()
}
// ---- 标为未读, 全部标为已读 (§6.3, §10): every administrator's ----
const rowMenu = ref<{ r: SupportRow; x: number; y: number } | null>(null)
function openRowMenu(e: MouseEvent, r: SupportRow) {
  e.preventDefault()
  rowMenu.value = { r, x: Math.min(e.clientX, window.innerWidth - 200), y: Math.min(e.clientY, window.innerHeight - 60) }
}
const isUnread = (r: { unread: number; marked?: ReadMark }) => r.unread > 0 || !!r.marked
// the open conversation as the list has it now, when it is on the list's
// page: read here since it was opened, it is no longer "unread" (as in the
// store's Messages; review 21f1e0c F10a-3)
const openRow = computed(() => {
  const d = detail.value
  if (!d) return null
  return list.value?.chats.find(c => c.party === d.party) ?? d
})
async function mark(r: { party: string; unread: number; marked?: ReadMark }) {
  rowMenu.value = null
  let stay = () => {}
  try {
    if (isUnread(r)) {
      const now = await adminSupportRead(r.party)
      // the open conversation when its row is not on the list's page: the
      // button went on saying 标为已读 (review d70f746 F06…F09b-18)
      if (loaded.value?.party === r.party) { loaded.value.unread = now.unread; loaded.value.marked = undefined }
    } else {
      // left, else reading it again takes the mark away; its page tells
      // nothing more until it closes
      if (party.value === r.party) stay = leaveUnread()
      await adminSupportMark(r.party, true)
      if (party.value === r.party) await router.push({ query: {} })
    }
  } catch (e) { stay(); error.value = (e as Error).message }
  void load()
}
const markTitle = (m: ReadMark) => m.by ? t('rcp.marked_by', { who: m.by, t: when(m.at) }) : t('rcp.marked')
// ---- which administrator saw it, 已读未回 (§6.1, §6.2, §10) ----
const seenWho = (s: DeskSeen) => s.by ? t('rcp.seen_who', { who: s.by }) : ''
async function skip(r: { party: string }) {
  rowMenu.value = null
  try { await adminSupportSkip(r.party) } catch (e) { error.value = (e as Error).message }
  void load()
}
const reads = ref<DeskReadsData | null>(null)
async function loadReads() {
  const p = party.value
  if (!p || !detail.value?.id) { reads.value = null; return }
  const r = await adminSupportReads(p).catch(() => null)
  if (party.value === p && r) reads.value = r
}
watch(() => [party.value, detail.value?.id, detail.value?.seen?.at, detail.value?.peer_read_id, detail.value?.last_id], () => void loadReads())
async function readAll() {
  if (!confirm(t('rcp.read_all_q', { n: list.value?.unread ?? 0 }))) return
  try { await adminSupportReadAll(); monitor.supportUnread = 0 } catch (e) { error.value = (e as Error).message }
  void load()
}
// 交回给程序 (docs/OPS_API_DESIGN.md YY50): the program answers it again
async function handback() {
  const d = detail.value
  if (!d?.id) return
  await post(`/admin/ops/support/${d.id}/handback`).then(() => (party.value === d.party ? open(d.party) : Promise.resolve()).then(load), e => { error.value = e.message })
}
async function resolve() {
  const d = detail.value
  if (!d) return
  await adminSupportResolve(d.party, !d.resolved_at).then(() => (party.value === d.party ? open(d.party) : Promise.resolve()).then(load), e => { error.value = e.message })
}

// "正在输入…" of customers and stores comes on the support desk's own stream
// (docs/IM_UX_DESIGN.md §6.14); the list is read on its own below
useLive(() => '/admin/support/events', () => {})
const theyType = typingOf(() => party.value ? `support:${party.value}` : null)
let stop = () => {}, timer = 0
onMounted(async () => {
  void fromUsage()
  void load()
  // a message from anyone moves their conversation up
  stop = listen(() => void load(), () => void load(), undefined, () => void load())
  timer = window.setInterval(() => { if (document.visibilityState === 'visible') void load() }, 20000)
  try { await connect('platform') } catch (e) { error.value = describeChat((e as { code?: string }).code ?? 'CHAT_DOWN') }
})
onBeforeUnmount(() => { stop(); clearInterval(timer) })

const name = (r: { name: string; kind: string }) => r.name || t('as.guest')
const last = (r: SupportRow) => (r.last_sender === 'platform' ? t('as.you') : '') +
  (r.last_kind === 'recalled' ? t('ix.recalled_tag') : r.last_kind === 'image' ? t('as.image') : r.last_kind === 'voice' || r.last_kind === 'video' ? t('ch.kind_' + r.last_kind) : r.last_kind === 'order' ? t('as.order') : r.last_kind.startsWith('card') ? cardLine(r.last_kind, r.last_text) : r.last_kind.startsWith('sticker') ? stickerLine(r.last_kind, r.last_text) : r.last_text)
</script>

<template>
  <div class="asp" :class="{ picked: !!party }" data-testid="admin-support">
    <aside class="asp-list">
      <div class="asp-search"><input v-model="ask.q" type="search" :placeholder="t('as.search')" data-testid="as-search" /></div>
      <div class="asp-filters">
        <button :class="{ on: !ask.unread && !ask.open && !ask.need && !ask.bot && !ask.waiting }" @click="ask.unread = ask.open = ask.need = ask.bot = ask.waiting = false">{{ t('as.all') }}<template v-if="list"> {{ list.total }}</template></button>
        <button :class="{ on: ask.unread }" data-testid="as-unread" @click="ask.unread = !ask.unread">{{ t('as.unread') }}<template v-if="list?.unread"> {{ list.unread }}</template></button>
        <button :class="{ on: ask.waiting }" class="asp-wf" data-testid="as-waiting" :title="t('as.waiting_hint')" @click="ask.waiting = !ask.waiting">{{ t('rcp.waiting') }}<template v-if="list?.waiting"> {{ list.waiting }}</template></button>
        <button :class="{ on: ask.open }" data-testid="as-open" @click="ask.open = !ask.open">{{ t('as.open') }}<template v-if="list?.open"> {{ list.open }}</template></button>
        <button :class="{ on: ask.need }" data-testid="as-need" @click="ask.need = !ask.need">{{ t('as.need') }}<template v-if="list?.needs"> {{ list.needs }}</template></button>
        <button :class="{ on: ask.bot }" data-testid="as-bot" @click="ask.bot = !ask.bot">{{ t('as.bot') }}</button>
        <button v-if="list?.unread" class="asp-readall" data-testid="as-read-all" @click="readAll">{{ t('rcp.read_all') }}</button>
        <select v-model="ask.who" data-testid="as-who">
          <option value="">{{ t('as.customers') }} + {{ t('as.stores') }}</option>
          <option value="customer">{{ t('as.customers') }}</option>
          <option value="store">{{ t('as.stores') }}</option>
        </select>
      </div>
      <div v-if="error" class="banner bad" style="margin:10px" data-testid="as-error">{{ error }}</div>
      <div v-if="list && !list.chats.length" class="asp-empty" data-testid="as-empty">{{ t('as.none') }}</div>
      <button v-for="r in list?.chats ?? []" :key="r.id" class="asp-row" :class="{ on: r.party === party }" data-testid="as-row" :data-party="r.party" :data-marked="r.marked ? 1 : null"
        @click="router.push({ query: { party: r.party } })" @contextmenu="openRowMenu($event, r)">
        <span class="asp-ava" :class="r.kind">{{ name(r).slice(0, 1) }}<i v-if="r.presence?.online" class="ix-on" data-testid="as-row-online" aria-hidden="true"></i></span>
        <span class="grow">
          <span class="row between"><b>{{ name(r) }}<template v-if="r.kind === 'customer' && r.phone_tail"> · {{ r.phone_tail }}</template></b><span class="small muted">{{ day(r.last_at) }}</span></span>
          <span class="row between"><span v-if="typingIn(`support:${r.party}`)" class="last ix-typing" data-testid="as-row-typing">{{ typingText(typingIn(`support:${r.party}`), true) }}</span><span v-else class="last"><RowTick :tick="lastTick(r, 'platform')" />{{ last(r) }}</span><i v-if="r.unread" class="num" data-testid="as-row-unread">{{ r.unread > 99 ? '99+' : r.unread }}</i><i v-else-if="r.marked" class="num ix-dot" :title="markTitle(r.marked)" data-testid="as-row-marked"></i></span>
          <span class="row" style="gap:6px">
            <span class="tag" :class="r.kind === 'store' ? 'info' : ''">{{ t(r.kind === 'store' ? 'as.store' : 'as.customer') }}</span>
            <LevelBadge :lv="r.lv" /><span v-if="r.first" class="tag warn" :title="t('as.lv_first_hint')" data-testid="as-row-first">{{ t('as.lv_first') }}</span>
            <span v-if="r.brand_name" class="asp-brand" data-testid="as-row-brand" :style="{ background: r.brand_color || '#a02c20' }">{{ r.brand_name }}</span>
            <span v-if="r.kind === 'customer' && r.store_name && r.store_name !== r.brand_name" class="small muted">{{ r.store_name }}</span>
            <span v-if="r.merchant" class="small muted">{{ r.merchant }}</span>
            <span v-if="r.resolved_at" class="tag ok">{{ t('as.resolved') }}</span>
            <span v-if="r.api_human" class="tag warn" :title="t('as.api_human.' + r.api_human)" data-testid="as-row-api-human">{{ t('as.api_human') }}</span>
            <i v-if="assistTag(r.assist, supportIntent)" class="ast-tag" :class="assistTag(r.assist, supportIntent)!.cls" data-testid="as-row-assist">{{ assistTag(r.assist, supportIntent)!.text }}</i>
          </span>
          <span v-if="r.seen?.waiting" class="row asp-wait" style="gap:6px">
            <i class="asp-wtag" data-testid="as-row-waiting" :data-min="r.seen.waiting">{{ waitingText(r.seen.waiting) }}</i>
            <span class="asp-skip" role="button" tabindex="0" data-testid="as-row-skip" @click.stop="skip(r)" @keydown.enter.stop="skip(r)">{{ t('rcp.skip') }}</span>
            <small v-if="r.seen.by" class="muted" data-testid="as-row-seen-by">{{ seenWho(r.seen) }}</small>
          </span>
        </span>
      </button>
      <Pager v-if="list && list.total > SIZE" style="padding:10px 12px" :total="list.total" :page="ask.page" :size="SIZE" @go="p => { ask.page = p; load() }" />
      <p class="asp-shared">{{ t('as.shared') }}</p>
    </aside>
    <template v-if="rowMenu">
      <div class="asp-mask" @click="rowMenu = null" @contextmenu.prevent="rowMenu = null"></div>
      <div class="asp-rowmenu" role="menu" :style="{ left: rowMenu.x + 'px', top: rowMenu.y + 'px' }" data-testid="as-row-menu">
        <button type="button" role="menuitem" data-testid="as-row-mark" @click="mark(rowMenu.r)">{{ t(isUnread(rowMenu.r) ? 'rcp.mark_read' : 'rcp.mark_unread') }}</button>
        <button v-if="rowMenu.r.seen?.waiting" type="button" role="menuitem" data-testid="as-row-menu-skip" @click="skip(rowMenu.r)">{{ t('rcp.skip') }}</button>
      </div>
    </template>

    <section class="asp-chat">
      <div v-if="!party" class="asp-empty">{{ t('as.pick') }}</div>
      <template v-else-if="detail">
        <header class="asp-head">
          <button class="btn link asp-back" @click="router.push({ query: {} })">‹ {{ t('back') }}</button>
          <b data-testid="as-title">{{ name(detail) }}</b>
          <span class="tag" :class="detail.kind === 'store' ? 'info' : ''">{{ t(detail.kind === 'store' ? 'as.store' : 'as.customer') }}</span>
          <span v-if="detail.brand_name" class="asp-brand" data-testid="as-brand" :style="{ background: detail.brand_color || '#a02c20' }">{{ detail.brand_name }}</span>
          <span v-if="detail.resolved_at" class="tag ok">{{ t('as.resolved') }}</span>
          <span v-if="theyType" class="small ix-typing" data-testid="as-typing">{{ typingText(theyType, true) }}</span>
          <span v-else-if="detail.presence" class="small"><PresenceText :p="detail.presence" :who="detail.kind === 'store' ? 'store' : ''" /></span>
          <button v-if="detail.id" class="btn small" data-testid="as-mark" @click="mark(openRow ?? detail)">{{ t(isUnread(openRow ?? detail) ? 'rcp.mark_read' : 'rcp.mark_unread') }}</button>
          <span v-if="detail.api_human" class="tag warn" data-testid="as-api-human" :data-why="detail.api_human">{{ t('as.api_human.' + detail.api_human) }}</span>
          <button v-if="detail.api_human" class="btn small" data-testid="as-handback" :title="t('as.handback_hint')" @click="handback">{{ t('as.handback') }}</button>
          <button class="btn small asp-resolve" data-testid="as-resolve" :disabled="!detail.id" @click="resolve">{{ t(detail.resolved_at ? 'as.reopen' : 'as.resolve') }}</button>
        </header>
        <AssistCard :cases="detail.cases ?? []" :act="actCase" :drafting="drafting" :intent="supportIntent" no-order :remembered="topFacts(memories)"
          @fill="text => pane?.put(text)" @highlight="showSource" @changed="activity" @memory="showMemory" />
        <ChatPane ref="pane" :key="detail.party" :peer="detail.party" self="platform" branch-id="platform" :staff="me" :peer-read-id="detail.peer_read_id" :title="name(detail)"
          desk :upload-path="`/admin/support/${detail.party}/images`" :orders="detail.orders" :empty-text="t('as.not_started')"
          :brands="detail.brands" :brand-note="t('as.about_brand')" :bot-owner="t('sp.title')" :placeholder="talking ? t('ast.input_desk') : ''"
          :typing-key="`support:${detail.party}`" :typing="typingAt(`/admin/support/${detail.party}`)" :seen-line="detail.seen"
          @seen="seen" @activity="activity" @drafting="v => drafting = v" @vue:mounted="paneReady" />
      </template>
    </section>

    <aside v-if="detail" class="asp-info" data-testid="as-info">
      <h4>{{ t(detail.kind === 'store' ? 'as.store' : 'as.customer') }}</h4>
      <div>{{ name(detail) }}</div>
      <div class="small muted" data-testid="as-phone">{{ detail.phone || '—' }}</div>
      <template v-if="detail.kind === 'store'">
        <div class="small muted">{{ t('as.merchant', { n: detail.merchant ?? '' }) }}</div>
        <router-link v-if="detail.merchant_id" class="lnk" :to="`/admin/merchants/${detail.merchant_id}`">{{ t('as.to_merchant') }}</router-link>
        <a v-if="detail.slug" class="lnk" :href="`/s/${detail.slug}`" target="_blank" rel="noopener">{{ t('as.to_store') }}</a>
        <div v-if="!detail.chat_enabled" class="small bad">{{ t('as.store_off') }}</div>
        <template v-if="detail.brands.length > 1">
          <h4>{{ t('as.brands') }}</h4>
          <div class="asp-brands" data-testid="as-brands"><span v-for="b in detail.brands" :key="b.id" class="asp-brand" :style="{ background: b.color || '#a02c20' }">{{ b.name }}</span></div>
        </template>
      </template>
      <template v-else>
        <div v-if="detail.muted" class="small bad">{{ t('as.muted') }}</div>
        <div class="asp-mem-h"><h4>{{ t('aa.mem_title') }} <small>{{ t('aa.mem_own') }}</small></h4>
          <button v-if="memories.length" type="button" class="btn link small" data-testid="as-memory-del-all" @click="forgetMemory()">{{ t('aa.mem_del_all') }}</button></div>
        <div v-if="!memOn" class="small muted">{{ t('aa.mem_off') }}</div>
        <div v-if="!memories.length" class="small muted" data-testid="as-memory-empty">{{ t('aa.mem_empty') }}</div>
        <div v-for="m in memList" :key="m.id" class="asp-mem" :class="{ al: m.kind === 'allergy', old: m.status === 'replaced' }" data-testid="as-memory" :data-kind="m.kind">
          <span>{{ m.text }}<small>{{ isFact(m) ? memoryDay(m.said_at) + ' · ' : '' }}{{ m.status === 'replaced' ? t('ast.mem.replaced') : t('ast.mem.k.' + m.kind) }}</small></span>
          <span class="asp-mem-acts">
            <button v-if="m.src.length" type="button" class="ac-src" @click="showMemory(m)">{{ t('ast.src') }}</button>
            <button type="button" class="btn link small" data-testid="as-memory-del" @click="forgetMemory(m)">{{ t('delete') }}</button>
          </span>
        </div>
      </template>
      <div class="small muted">{{ t('as.since', { d: fmtDate(detail.since) }) }}</div>
      <h4>{{ t('as.about') }}</h4>
      <div v-if="detail.started_at" class="small">{{ t('as.started', { d: fmtDate(detail.started_at) }) }} · {{ t('as.count', { n: detail.count }) }}</div>
      <div v-else class="small muted">{{ t('as.not_started') }}</div>
      <div v-if="detail.resolved_at" class="small">{{ t('as.resolved_by', { who: detail.resolved_by || '—', d: fmtDateTime(detail.resolved_at) }) }}</div>
      <div class="small muted">{{ t('as.resolve_hint') }}</div>
      <DeskReads v-if="detail.id" class="asp-reads" :reads="reads" :note="t('as.reads_ours')" :peer-title="t('as.peer_title')" />
      <h4>{{ t('as.orders') }}</h4>
      <div v-for="o in detail.orders" :key="o.id" class="small" data-testid="as-order"><router-link v-if="o.id" :to="{ path: '/admin/orders', query: { id: o.id } }" :title="orderNoText(o.order_no)" data-testid="as-order-open">#{{ o.public_no }}</router-link><template v-else>#{{ o.public_no }}</template><template v-if="detail.kind === 'customer'"> · {{ o.store_name }}</template><template v-if="o.brand_name && (detail.kind === 'customer' ? o.brand_name !== o.store_name : detail.brands.length > 1)"> · <span class="asp-brand" :style="{ background: o.brand_color || '#a02c20' }">{{ o.brand_name }}</span></template> · {{ fmtDate(o.created_at) }} · {{ money(o.total, o.currency) }} · {{ t('s.' + o.status) }}</div>
      <div v-if="!detail.orders.length" class="small muted">—</div>
    </aside>
  </div>
</template>

<style>
.asp-mem-h { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; } .asp-mem-h small { font-weight: 400; color: var(--muted); font-size: 12px; }
.asp-mem { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 6px; align-items: center; border-bottom: 1px solid #f0f1f3; padding: 5px 0; font-size: 13px; }
.asp-mem > span:first-child { overflow-wrap: anywhere; } .asp-mem small { display: block; color: var(--muted); font-size: 11.5px; }
.asp-mem.al > span:first-child { color: #b42318; font-weight: 700; } .asp-mem.old > span:first-child { color: var(--muted); }
.asp-mem-acts { display: flex; gap: 6px; align-items: center; }
.asp { display: grid; grid-template-columns: 360px minmax(0, 1fr) 260px; height: calc(100dvh - 52px); background: #fff; }
.asp-list { border-inline-end: 1px solid var(--line); overflow-y: auto; min-width: 0; }
.asp-search { padding: 12px 12px 6px; } .asp-search input { width: 100%; border: 0; background: #f1f3f5; border-radius: 10px; padding: 9px 12px; font: inherit; }
.asp-filters { display: flex; gap: 8px; padding: 4px 12px 10px; border-bottom: 1px solid var(--line); flex-wrap: wrap; align-items: center; }
.asp-filters button, .asp-filters select { border: 1px solid #d6dae0; border-radius: 16px; padding: 3px 12px; font-size: 13px; background: #fff; cursor: pointer; white-space: nowrap; }
.asp-filters button.on { border-color: var(--brand); background: var(--brand-soft); color: var(--brand-dark); font-weight: 600; }
.asp-row { display: flex; gap: 12px; padding: 12px; border: 0; border-bottom: 1px solid #f0f1f3; background: none; width: 100%; text-align: start; cursor: pointer; align-items: flex-start; color: var(--ink); font: inherit; }
.asp-row.on { background: var(--brand-soft); }
.asp-row .grow { min-width: 0; display: grid; gap: 3px; }
.asp-row .grow > .row { min-width: 0; }
.asp-row .last { flex: 1; color: var(--muted); font-size: 14px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; }
/* 标为未读 and 全部标为已读 (docs/READ_RECEIPT_DESIGN.md §6.3); 已读未回 (§6.2) */
.asp-wtag { font-style: normal; font-size: 11.5px; font-weight: 600; border-radius: 6px; padding: 1px 7px; line-height: 18px; background: #fdf3dc; color: #8a5a12; border: 1px solid #f3dca8; }
.asp-skip { font-size: 11.5px; border-radius: 6px; padding: 1px 7px; line-height: 18px; border: 1px solid #d6dae0; background: #fff; cursor: pointer; }
.asp-skip:hover { background: #f4f5f7; }
.asp-wait small { font-size: 11.5px; }
.asp-reads { margin-top: 8px; }
.asp-filters .asp-readall { margin-inline-start: auto; border-color: transparent; color: var(--brand-dark); font-weight: 600; }
.asp-mask { position: fixed; inset: 0; z-index: 30; }
.asp-rowmenu { position: fixed; z-index: 31; background: #fff; border: 1px solid var(--line); border-radius: 10px; box-shadow: 0 10px 28px rgba(0, 0, 0, .16); padding: 5px; min-width: 160px; display: grid; }
.asp-rowmenu button { border: 0; background: none; text-align: start; padding: 8px 12px; border-radius: 7px; font: inherit; font-size: 13.5px; cursor: pointer; }
.asp-rowmenu button:hover { background: #f4f5f7; }
.asp-row .num { display: inline-grid; place-items: center; min-width: 18px; height: 18px; padding: 0 5px; border-radius: 9px; background: #e5352b; color: #fff; font-size: 11px; font-style: normal; font-weight: 700; flex: none; }
.asp-ava { position: relative; width: 42px; height: 42px; border-radius: 50%; background: #1971c2; color: #fff; display: grid; place-items: center; font-weight: 700; flex: none; }
.asp-ava.store { border-radius: 12px; background: var(--brand); }
.asp-empty { color: var(--muted); text-align: center; padding: 48px 20px; font-size: 14px; }
.asp-shared { font-size: 12px; color: #a3a9b2; text-align: center; padding: 14px; }
.asp-chat { display: flex; flex-direction: column; min-width: 0; min-height: 0; background: #f4f4f4; }
.asp-head { background: #fff; border-bottom: 1px solid var(--line); padding: 10px 16px; display: flex; gap: 10px; align-items: center; flex: none; flex-wrap: wrap; }
.asp-resolve { margin-inline-start: auto; }
.asp-back { display: none; }
.asp-info { border-inline-start: 1px solid var(--line); padding: 4px 16px 16px; overflow-y: auto; display: grid; gap: 6px; align-content: start; }
.asp-info h4 { margin: 12px 0 2px; font-size: 12px; color: var(--muted); font-weight: 600; }
.asp-brand { display: inline-flex; align-items: center; color: #fff; border-radius: 5px; padding: 0 6px; font-size: 11.5px; font-weight: 700; line-height: 18px; white-space: nowrap; }
.asp-brands { display: flex; flex-wrap: wrap; gap: 6px; }
.asp-info .lnk { color: var(--brand); font-size: 13px; } .asp-info .bad { color: var(--bad, #b42318); }
@media (max-width: 1199px) { .asp { grid-template-columns: 320px minmax(0, 1fr); } .asp-info { display: none; } }
@media (max-width: 767px) {
  .asp { grid-template-columns: minmax(0, 1fr); }
  .asp.picked .asp-list { display: none; } .asp:not(.picked) .asp-chat { display: none; }
  .asp-back { display: inline-flex; }
}
</style>
