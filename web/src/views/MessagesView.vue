<script setup lang="ts">
// The store's messages: every customer's conversation in one shared inbox.
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { money, t } from '../i18n'
import { useLive } from '../live'
import { can, currentRole, session } from '../session'
import { addQuickReply, chat, chatCustomerOfOrder, chatSetup, clock, connect, day, deleteQuickReply, describeChat, lastLine, lastTick, setAutoReply, storeChat, storeChatBlock, storeChatMark, storeChatRead, storeChatReadAll, storeChatReads, storeChatRows, storeChats, DESK_ROWS_MOST, storeChatSkip, type ChatOrder, type ChatSetup, type ChatThread, type DeskReads as DeskReadsData, type DeskSeen, type ReadMark, type StoreChat } from '../chat'
import RowTick from './im/RowTick.vue'
import { waitingText, when } from '../im/receipt'
import DeskReads from './im/DeskReads.vue'
import { chatPush, disableChatPush, enableChatPush, setupChatPush } from '../webpush'
import '../officeStrings'
import ChatPane from './chat/ChatPane.vue'
import { openTurns } from '../retry'
import { useUntold } from '../im/heading'
import { rowReads } from '../im/rowReads'
import { mergeDesk } from '../im/deskRows'
import { typingAt, typingIn, typingOf, typingText } from '../im/typing'
import './chat/deskpage.css'
import MemberTag from './chat/MemberTag.vue'
import ChatReport from './chat/ChatReport.vue'
import { brandsHere, multiBrand, useBrandPick } from '../brands'
import BrandSeg from './brands/BrandSeg.vue'
import BrandTag from './brands/BrandTag.vue'
import PresenceText from './im/PresenceText.vue'
import AssistCard from './chat/AssistCard.vue'
import DeskIcon from './chat/DeskIcon.vue'
import DeskTabs from './chat/DeskTabs.vue'
import type { DeskTab } from './chat/deskTabs'
import './chat/deskStrings'
import { avaColour, avaText, orderShort, orderTone } from './chat/deskAva'
import CustomerCard from './chat/CustomerCard.vue'
import CustomerMoments from './chat/CustomerMoments.vue'
import type { CustomerCardData } from '../customerCard'
import './chat/customercard.css'
import { assistTag, deleteStoreMemory, intentName, isFact, memoryDay, storeAssistAct, storeChatCases, storeMemories, topFacts,
  type AssistCase, type AssistDo, type AssistMemory } from '../assist'
import type { AssistNeeds } from '../chat'
import { leaveUnread } from '../im/seen'
import { teleLast } from '../im/teleTalk'
import TgBadge from './telegram/TgBadge.vue'
import TgDesk from './telegram/TgDesk.vue'
import { deskLines, useTeleDesk } from './telegram/teleDesk'
import type { TeleChat } from '../telegram'
import ShopLevel from '../level/ShopLevel.vue'

const route = useRoute(), router = useRouter()
const bid = session.branchId!
const filter = reactive({ q: '', unread: false, active: false, need: route.query.f === 'need', bot: false, waiting: false })
const chats = ref<ChatThread[] | null>(null), unread = ref(0), waiting = ref(0)
const needs = ref<AssistNeeds | null>(null)
const error = ref(''), readOnly = ref(false), note = ref(''), reporting = ref(false)
const selectedId = computed(() => Number(route.query.c) || 0)
const current = ref<StoreChat | null>(null)
const me = computed(() => ({ uid: session.user!.id, name: session.user!.display_name || session.user!.username }))

// one brand's conversations, or every brand's (docs/MULTI_BRAND_DESIGN.md §9)
const { pick: brandPick } = useBrandPick('messages', brandsHere, true)
const turns = openTurns()
let whole: Promise<unknown> = Promise.resolve() // the latest read of the whole list
async function load() {
  const mine = turns.refresh(), got = storeChats(bid, { ...filter, brand: brandPick.value })
  whole = got.catch(() => null)
  const r = await got
  if (!mine()) return
  show(r.chats, r)
  void loadCases()
  void loadTele()
}
function show(list: ChatThread[], r: Awaited<ReturnType<typeof storeChatRows>>) {
  chats.value = list; unread.value = r.unread; needs.value = r.needs ?? null; waiting.value = r.waiting ?? 0
  // how many the assistant is talking to, for the tile when nobody is picked
  // (counted from the whole list only: under any filter the list is a part
  // of it, also under 已读未回 and 助手接待中; review 21f1e0c F10a-9)
  if (!anyOn.value && !filter.q.trim()) bots.value = list.filter(c => c.assist?.status === 'active' || c.assist?.status === 'confirming').length
}
// A message, a reading, an order that moves on: that conversation's row is
// read, not the list of up to 300 (docs/IM_PERF_DESIGN.md LT8). With a
// filter on, a search or a brand picked the whole list is: only the server
// knows what is on it.
const cust = (id: number) => `store:${id}`
const rows = rowReads({
  whole: () => whole, ready: () => !!chats.value && !anyOn.value && !filter.q.trim() && !brandPick.value,
  all: () => live.refreshNow(), some: loadRows, most: DESK_ROWS_MOST,
})
const want = (id: number) => rows.want([cust(id)], 200)
async function loadRows(keys: string[]): Promise<boolean> {
  const of = (kind: string) => keys.filter(k => k.startsWith(kind + ':')).map(k => Number(k.slice(kind.length + 1)))
  const customers = of('store'), orders = of('order'), mine = turns.refresh()
  if (customers.includes(0)) return false // one of them, the server does not say which
  try {
    const r = await storeChatRows(bid, customers, orders)
    if (!mine() || !chats.value) return true // a later list is there, or on its way
    show(mergeDesk(chats.value, r.chats, customers), r)
    if (customers.includes(current.value?.customer_id ?? 0)) void loadCases()
    return true
  } catch { return !mine() }
}
// an order's row is read when it is on the list; which conversation another
// one belongs to is asked with the next look at the rows on the screen
const ordersLater = new Set<number>()
async function ordersMoved(ids: number[]) {
  const on = new Map((chats.value ?? []).map(c => [c.order?.id, c.customer_id!]))
  const named = ids.filter(id => on.has(id)).map(id => cust(on.get(id)!))
  for (const id of ids) if (!on.has(id)) ordersLater.add(id)
  if (named.length) rows.want(named)
}
const live = useLive(() => `/merchant/branches/${bid}/events`, load, {
  quiet: true, told: true, orders: ordersMoved,
  convs: keys => {
    const mine = keys.filter(k => k.startsWith('store:')); if (mine.length) rows.want(mine, 200)
    const theirs = keys.filter(k => k.startsWith('telegram:')); if (theirs.length) teleTold(theirs)
  },
})
// What no hint tells of: who is online, how long a customer waits, an order
// just placed. Once a minute, of the rows on the screen.
const listBox = ref<HTMLElement | null>(null)
useUntold(() => {
  const seen = [...listBox.value?.querySelectorAll<HTMLElement>('.ms-row') ?? []]
    .filter(el => { const b = el.getBoundingClientRect(); return b.bottom > 0 && b.top < window.innerHeight }).map(el => Number(el.dataset.customer))
  const keys = [...new Set([selectedId.value, ...seen])].filter(Boolean).slice(0, 30).map(cust)
  const orders = [...ordersLater].slice(-(DESK_ROWS_MOST - keys.length)).map(id => `order:${id}`)
  // those there is no room for wait for the next look (review 1184f67 F06…-6)
  for (const o of orders) ordersLater.delete(Number(o.slice(6)))
  if (keys.length + orders.length) rows.want([...keys, ...orders], 0)
}, () => true)
onBeforeUnmount(rows.stop)
let typing = 0
watch(() => filter.q, () => { clearTimeout(typing); typing = window.setTimeout(() => void live.refreshNow(), 250) })
watch(() => [filter.unread, filter.active, filter.need, filter.bot, filter.waiting, brandPick.value], () => void live.refreshNow())
const allOff = () => { filter.unread = filter.active = filter.need = filter.bot = filter.waiting = false; teleOnly.value = false }
// the filters are tabs: one at a time (docs/mockups/customer-messages-screens ②)
type TabKey = '' | 'unread' | 'active' | 'need' | 'bot' | 'waiting' | 'telegram'
function only(k: TabKey) { allOff(); if (k === 'telegram') teleOnly.value = true; else if (k) filter[k] = true }
const anyOn = computed(() => filter.unread || filter.active || filter.need || filter.bot || filter.waiting)
const tabOn = computed<TabKey>(() => teleOnly.value ? 'telegram' : (['unread', 'waiting', 'need', 'bot', 'active'] as const).find(k => filter[k]) ?? '')
const tabs = computed<DeskTab<TabKey>[]>(() => [
  { key: '', label: t('ch.f_all'), testid: 'chat-f-all' },
  { key: 'unread', label: t('ch.f_unread'), n: allUnread.value, testid: 'chat-f-unread' },
  { key: 'waiting', label: t('rcp.waiting'), n: waiting.value, amber: true, title: t('rcp.waiting_hint'), testid: 'chat-f-waiting' },
  { key: 'need', label: t('cmx.f_need'), n: needs.value?.pending, amber: true, testid: 'chat-f-need' },
  { key: 'bot', label: t('cmx.f_bot'), testid: 'chat-f-bot' },
  { key: 'active', label: t('cmx.f_active'), testid: 'chat-f-active' },
  ...(tele.on.value && !readOnly.value ? [{ key: 'telegram' as const, label: 'Telegram', testid: 'chat-f-telegram' }] : []),
])
const bots = ref(0)

// ---- the customers on Telegram (docs/TELEGRAM_DESIGN.md §7, telegram/TgDesk.vue) ----
// They stand in the same list by time; of one brand alone, or under a filter
// of orders and requests, there are none. Somebody of the platform looking
// at the store's page does not see them.
const tele = useTeleDesk(bid), teleOnly = ref(false)
const teleId = computed(() => Number(route.query.tg) || 0)
const teleRow = computed(() => tele.list.value.find(g => g.id === teleId.value))
const telePane = ref<InstanceType<typeof TgDesk> | null>(null)
async function loadTele() { if (!readOnly.value) await tele.load().catch(() => null) }
let teleTimer = 0
function teleTold(keys: string[]) {
  if (keys.includes(`telegram:${teleId.value}`) || keys.includes('telegram:0')) void telePane.value?.load()
  clearTimeout(teleTimer); teleTimer = window.setTimeout(() => void loadTele(), 200)
}
onBeforeUnmount(() => clearTimeout(teleTimer))
const lines = computed(() => deskLines(teleOnly.value ? [] : chats.value ?? [],
  readOnly.value || brandPick.value || filter.active || filter.need || filter.bot || filter.waiting ? [] : tele.shown(filter.q, filter.unread)))
const allUnread = computed(() => unread.value + (readOnly.value ? 0 : tele.unread.value))
async function markTele(g?: TeleChat) {
  rowMenu.value = null
  if (!g) return
  try {
    if (!tele.isUnread(g) && g.id === teleId.value) await router.push({ query: {} }) // left, else it is read again at once
    await tele.mark(g)
  } catch (e) { error.value = (e as Error).message }
}

// the customer's picture or name opens their card, by the picture; "看全部动态" the drawer (docs/PROFILE_MOMENTS_DESIGN.md §8)
const cc = ref<{ x: number; y: number } | null>(null), cm = ref<{ ours: boolean; card: CustomerCardData } | null>(null)
function openCard(e: Event) {
  const r = (e.currentTarget as HTMLElement).getBoundingClientRect()
  cc.value = { x: r.right, y: r.top }
}
watch(selectedId, () => { cc.value = null; cm.value = null })

// ---- the message assistant's requests (docs/MESSAGE_ASSISTANT_DESIGN.md §7.1) ----
const cases = ref<AssistCase[]>([]), drafting = ref(false)
let casesFor = 0
async function loadCases() {
  const id = current.value?.customer_id ?? 0
  if (!id) { cases.value = []; return }
  const r = await storeChatCases(bid, id).catch(() => null)
  if (r && current.value?.customer_id === id) { cases.value = r.cases ?? []; casesFor = id }
}
const actCase = (id: number, d: AssistDo, rating = '', note = '') => storeAssistAct(bid, id, d, rating, note)
function caseChanged() { void loadCases(); if (current.value?.customer_id) want(current.value.customer_id) }
async function showSource(id: string) {
  if (!(await pane.value?.highlight(id))) note.value = t('ast.no_src')
}
const talking = computed(() => cases.value[0]?.status === 'active' || cases.value[0]?.status === 'confirming')
// the customer writes, or the assistant thinks (docs/IM_UX_DESIGN.md §6.14)
const theyType = typingOf(() => current.value ? `store:${current.value.customer_id}` : null)
// earlier requests: the ones done, or older than the one on the card
const history = computed(() => cases.value.filter((c, i) => i > 0 || c.status === 'done'))
// the assistant's "change the address" opens the order's details panel (docs/ORDER_EDIT_DESIGN.md §5.5)
function openOrderId(id: number, _no = '', edit = false) { void router.push({ path: '/merchant/orders', query: edit ? { order: id, edit: '1' } : { order: id } }) }

// ---- what the assistant remembers of the customer (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §6.4) ----
const memories = ref<AssistMemory[]>([]), memOn = ref(true), infoOpen = ref(false), moreOpen = ref(false)
async function loadMemories() {
  const id = current.value?.customer_id ?? 0
  if (!id) { memories.value = []; return }
  const r = await storeMemories(bid, id).catch(() => null)
  if (r && current.value?.customer_id === id) { memories.value = r.memories ?? []; memOn.value = r.on }
}
// a new request may have been written up, or one finished: what it remembers follows
watch(() => cases.value.map(c => c.id + c.status).join(), () => void loadMemories())
const facts = computed(() => memories.value.filter(isFact))
const episodes = computed(() => memories.value.filter(m => !isFact(m)))
const cardFacts = computed(() => topFacts(memories.value))
async function forget(m?: AssistMemory) {
  const id = current.value?.customer_id ?? 0
  if (!id || (!m && !confirm(t('ast.mem.del_all_confirm')))) return
  try { await deleteStoreMemory(bid, id, m?.id ?? 0); await loadMemories() } catch (e) { error.value = (e as Error).message }
}
// "原话": the customer's message in the chat, or its words when it is no longer there
async function showMemory(m: AssistMemory) {
  const src = m.src[0]
  if (!src) return
  if (!(src.client_msg_id && await pane.value?.highlight(src.client_msg_id))) note.value = t('ast.mem.src_text', { day: memoryDay(src.at), text: src.text })
}

async function openChat(id: number) {
  current.value = null; error.value = ''; note.value = ''; infoOpen.value = false; moreOpen.value = false
  if (casesFor !== id) { cases.value = []; memories.value = [] }
  if (!id) return
  // a reply that comes after another customer was picked is not shown
  // under that customer (review 5b80f72 F10a-2)
  try {
    const c = await storeChat(bid, id)
    if (selectedId.value !== id) return
    paneOf.set(c.peer, id)
    current.value = c
  } catch (e) {
    if (selectedId.value !== id) return
    error.value = (e as { code?: string }).code === 'NOT_FOUND' ? t('not_found') : (e as Error).message
  }
  void loadCases(); void loadMemories()
}
watch(selectedId, id => void openChat(id), { immediate: true })
watch(() => route.query.f, f => { if (f === 'need') filter.need = true })
function pick(c: ChatThread) { void router.push({ query: { c: c.customer_id } }) }
// read up to the message on screen (docs/READ_RECEIPT_DESIGN.md §4); the
// platform looking at the store's page reads nothing
// (of the conversation the pane was of: its last report comes as the pane
// closes for the next customer, when `current` is already empty or the
// next one's, and was dropped; review 21f1e0c F10a-10. A failure goes back
// to the pane, which reports again: im/seen.ts)
const paneOf = new Map<string, number>() // a pane's peer → its customer
async function seen(to: number, peer: string) {
  const id = paneOf.get(peer)
  if (!id || readOnly.value) return
  await storeChatRead(bid, id, to)
  want(id)
}

// ---- who of the store saw it, 已读未回 (§6.1, §6.2) ----
// the line under the customer's last message: the list knows first, as it is
// read again on every reading of the store's
const seenLine = computed(() => {
  const row = chats.value?.find(c => c.customer_id === selectedId.value)
  return row ? row.seen : current.value?.seen
})
async function skip(c: { customer_id?: number }) {
  rowMenu.value = null
  try { await storeChatSkip(bid, c.customer_id!) } catch (e) { error.value = (e as Error).message }
  want(c.customer_id!)
}
// the panel beside the conversation: read again when someone read further
const reads = ref<DeskReadsData | null>(null)
let readsFor = 0
async function loadReads() {
  const id = selectedId.value
  if (!id || !current.value?.id) { reads.value = null; return }
  if (readsFor !== id) reads.value = null
  readsFor = id
  const r = await storeChatReads(bid, id).catch(() => null)
  if (selectedId.value === id && r) reads.value = r
}

// ---- 标为未读, 全部标为已读 (§6.3): the whole store's, not one person's ----
const rowMenu = ref<{ c?: ChatThread; g?: TeleChat; x: number; y: number } | null>(null)
function openRowMenu(e: MouseEvent, c?: ChatThread, g?: TeleChat) {
  if (readOnly.value) return
  e.preventDefault()
  rowMenu.value = { c, g, x: Math.min(e.clientX, window.innerWidth - 200), y: Math.min(e.clientY, window.innerHeight - 60) }
}
const isUnread = (c: { unread: number; marked?: ReadMark }) => c.unread > 0 || !!c.marked
// the open conversation as the list has it now: whether it is unread or
// marked is read from its row, which every reading of the store's brings up
// to date. `current` is the answer from when it was opened: once its
// messages were read here it still said "2 unread", so the ⋯ menu offered
// 标为已读 and the conversation could not be marked unread from inside
// (review 21f1e0c F10a-3)
const openRow = computed(() => {
  const c = current.value
  if (!c) return null
  return chats.value?.find(x => x.customer_id === c.customer_id) ?? c
})
async function mark(c: { customer_id?: number; unread: number; marked?: ReadMark }) {
  rowMenu.value = null; moreOpen.value = false
  const id = c.customer_id!
  let stay = () => {}
  try {
    if (isUnread(c)) await storeChatRead(bid, id)
    else {
      // marked from inside: the conversation is left, else reading it again
      // takes the mark away. Its page tells nothing more until it closes
      if (selectedId.value === id) stay = leaveUnread()
      await storeChatMark(bid, id, true)
      if (selectedId.value === id) await router.push({ query: {} })
    }
  } catch (e) { stay(); error.value = (e as Error).message }
  want(id)
}
const seenWho = (s: DeskSeen) => s.by ? t('rcp.seen_who', { who: s.by }) : ''
const markTitle = (m: ReadMark) => m.by ? t('rcp.marked_by', { who: m.by, t: when(m.at) }) : t('rcp.marked')
async function readAll() {
  if (!confirm(t('rcp.read_all_q_store'))) return
  try { const r = await storeChatReadAll(bid), more = await tele.readAll(); note.value = t('rcp.read_all_n', { n: r.read + more }) } catch (e) { error.value = (e as Error).message }
  void live.refreshNow()
}
async function activity() {
  // the order beside the conversation may have moved on
  const id = current.value?.customer_id
  if (id) {
    const c = await storeChat(bid, id).catch(() => null)
    if (c && selectedId.value === id && current.value?.customer_id === id) current.value = c
    want(id)
  }
}

async function block() {
  const c = current.value
  if (!c || (!c.blocked && !confirm(t('ch.block_confirm')))) return
  await storeChatBlock(bid, c.customer_id!, !c.blocked).then(() => { c.blocked = !c.blocked }, e => { error.value = e.message })
}

// ---- quick replies and the automatic answer ----
const pane = ref<InstanceType<typeof ChatPane> | null>(null)
const setup = ref<ChatSetup | null>(null), managing = ref(false), newQuick = ref(''), setupError = ref('')
const auto = reactive({ on: true, text: '', replyTime: true })
const manager = computed(() => can('chat.settings'))
async function loadSetup() {
  try { setup.value = await chatSetup(bid); auto.on = setup.value.auto_reply_on; auto.text = setup.value.auto_reply; auto.replyTime = setup.value.reply_time } catch { /* the page works without them */ }
}
const quickDefaults = () => [t('ch.q1'), t('ch.q2'), t('ch.q3'), t('ch.q4')]
async function addQuick(text: string) {
  setupError.value = ''
  try { setup.value!.quick_replies.push(await addQuickReply(bid, text)); newQuick.value = '' } catch (e) { setupError.value = (e as Error).message }
}
async function addDefaults() { for (const q of quickDefaults()) await addQuick(q) }
async function removeQuick(id: number) {
  setupError.value = ''
  try { await deleteQuickReply(bid, id); setup.value!.quick_replies = setup.value!.quick_replies.filter(q => q.id !== id) } catch (e) { setupError.value = (e as Error).message }
}
async function saveAuto() {
  setupError.value = ''
  try { await setAutoReply(bid, auto.on, auto.text, auto.replyTime); managing.value = false } catch (e) { setupError.value = (e as Error).message }
}
function openOrder(o: ChatOrder) { void router.push({ path: '/merchant/orders', query: { order: o.id } }) }

// "message the customer" on the order desk leads here with ?order=<id>
async function fromOrder(orderId: number) {
  try {
    const r = await chatCustomerOfOrder(bid, orderId)
    await router.replace({ query: { c: r.customer_id } })
  } catch (e) {
    const code = (e as { code?: string }).code ?? ''
    error.value = code === 'CHAT_NO_ACCOUNT' ? describeChat(code) : code === 'NOT_FOUND' ? t('not_found') : (e as Error).message
    await router.replace({ query: {} })
  }
}

onMounted(async () => {
  void loadSetup()
  void setupChatPush('staff')
  if (Number(route.query.order)) void fromOrder(Number(route.query.order))
  try { await connect(bid) } catch (e) {
    const code = (e as { code?: string }).code
    if (code === 'READ_ONLY') readOnly.value = true
    else error.value = describeChat(code ?? 'CHAT_DOWN')
  }
})

// The conversation's row is read again when the customer has read, so the
// list knows it too: the pane's own receipt can be missed.
const peerReadId = computed(() => Math.max(chats.value?.find(c => c.customer_id === selectedId.value)?.peer_read_id ?? 0, current.value?.peer_read_id ?? 0))
watch(() => [current.value?.id, seenLine.value?.id, seenLine.value?.at, peerReadId.value, current.value?.last_id,
  chats.value?.find(c => c.customer_id === selectedId.value)?.last_id], () => void loadReads())
// online or how long ago, from the list too: its row is read again every minute
const presence = computed(() => chats.value?.find(c => c.customer_id === selectedId.value)?.presence ?? current.value?.presence)
const name = (c: { customer?: string }) => c.customer || t('ch.guest')
// a row's and the title's words: the name, or the phone's last digits when there is none
const who = (c: { customer?: string; phone_tail?: string }) => c.customer || t('ch.tail', { n: c.phone_tail ?? '' })
const ava = (c: { customer?: string; phone_tail?: string }) => avaText(c.customer, c.phone_tail)
const blocked = computed(() => readOnly.value ? t('admin_viewing') : '')
const store = computed(() => currentRole()?.branch_name ?? '')

// the order under way, fixed under the title: when, how, how much
const WAYS = ['delivery', 'pickup', 'dine_in']
const strip = computed(() => {
  const c = current.value, o = c?.order
  if (!c || !o) return null
  const full = c.orders.find(x => x.id === o.id)
  const when = full ? [t('cmx.placed', { time: clock(full.created_at) }), WAYS.includes(full.service_type) ? t(full.service_type) : ''].filter(Boolean).join(' · ') : ''
  const total = full ? money(full.total, full.currency) : ''
  return { id: o.id, no: o.public_no, status: o.status, when, total, line: [when, total].filter(Boolean).join(' · ') }
})
const openCount = computed(() => current.value?.orders.filter(o => o.open).length ?? 0)
const histTone = (status: string) => status === 'done' || status === 'answered' ? 'done' : ''
function pushToggle() { if (chatPush.on) void disableChatPush('staff'); else void enableChatPush('staff') }
const pushTitle = computed(() => t(chatPush.on ? 'ch.push_is_on' : chatPush.denied ? 'ch.push_denied' : 'ch.push_ask_desk'))
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page msg-page" :class="{ picked: !!(selectedId || teleId) }">
    <div class="ox-head ms-pagehead dk-pagehead">
      <div class="dk-title"><h1>{{ t('msg.customer') }}</h1><p>{{ t('cmx.sub') }}</p></div>
      <div class="dk-acts">
        <button v-if="allUnread" type="button" class="dk-pill red" data-testid="pill-unread" @click="only('unread')">{{ t('ox.ch.unread', { n: allUnread }) }}</button>
        <button v-if="allUnread && manager && !readOnly" type="button" class="dk-hbtn" data-testid="chat-read-all" @click="readAll">{{ t('rcp.read_all') }}</button>
        <button v-if="needs?.pending" type="button" class="dk-pill amber dk-hide-phone" data-testid="pill-need" @click="only('need')">{{ t('cmx.need_n', { n: needs.pending }) }}</button>
        <button v-if="waiting" type="button" class="dk-pill amber dk-hide-phone" data-testid="pill-waiting" :title="t('rcp.waiting_hint')" @click="only('waiting')">{{ t('rcp.waiting_n', { n: waiting }) }}</button>
        <button data-help="chat-setup" v-if="setup && !readOnly" type="button" class="dk-hbtn" data-testid="chat-setup-open" :title="t('cmx.setup')" :aria-label="t('cmx.setup')" @click="managing = true">
          <DeskIcon name="bolt" :size="14" /><span class="dk-word">{{ t('cmx.setup') }}</span></button>
        <router-link v-if="!readOnly && (tele.on.value || (manager && tele.state.value === 'none'))" class="dk-hbtn" to="/merchant/telegram" data-testid="chat-telegram" data-help="chat-telegram" :title="t('tele.title')" :aria-label="t('tele.title')">
          <DeskIcon name="plane" :size="15" /><span class="dk-word">Telegram</span></router-link>
        <span v-if="chatPush.supported && !readOnly" class="dk-push" data-testid="desk-push">
          <button type="button" class="dk-hbtn" :class="{ lit: chatPush.on }" :disabled="chatPush.busy || (chatPush.denied && !chatPush.on)" :title="pushTitle" :aria-label="pushTitle"
            :data-testid="chatPush.on ? 'desk-push-off' : 'desk-push-on'" @click="pushToggle">
            <DeskIcon name="bell" :size="15" /><span class="dk-word">{{ t('cmx.push') }} <b :class="chatPush.on ? 'on' : 'off'">{{ t(chatPush.on ? 'cmx.on' : 'cmx.off') }}</b></span></button>
        </span>
        <span class="dk-hide-phone dk-mbr"><MemberTag /></span>
      </div>
    </div>
  <router-link v-if="!readOnly && (tele.state.value === 'bad_token' || tele.state.value === 'stopped')" to="/merchant/telegram" class="banner warn dk-tele-bad" data-testid="chat-telegram-bad">{{ t(tele.state.value === 'stopped' ? 'tele.stopped_bar' : 'tele.bad_bar') }}</router-link>
  <div class="msgs dk-one" :class="{ picked: !!(selectedId || teleId), info: !!(current || teleId) }" data-testid="messages-page">
    <aside ref="listBox" class="ms-list">
      <div class="ms-search"><label class="ox-search"><input v-model="filter.q" type="search" :placeholder="t('ch.search')" data-testid="chat-search" /></label></div>
      <DeskTabs :tabs="tabs" :on="tabOn" @pick="only" />
      <div v-if="multiBrand()" class="ms-brands"><BrandSeg v-model="brandPick" :brands="brandsHere()" all data-testid="chat-brand" /></div>
      <div v-if="chats && !lines.length" class="ms-empty" data-testid="chats-empty">{{ t('ch.none_desk') }}</div>
      <template v-for="{ key, c, g } in lines" :key="key">
      <button v-if="g" class="ms-row dk-row" :class="{ on: g.id === teleId, unread: tele.isUnread(g) }" data-testid="desk-tele-row" :data-id="g.id" @click="router.push({ query: { tg: g.id } })" @contextmenu="openRowMenu($event, undefined, g)">
        <TgBadge :name="g.name" :size="44" />
        <span class="grow">
          <span class="dk-r1"><span class="nm">{{ g.name }}<small v-if="g.username">@{{ g.username }}</small></span><time>{{ g.last_at ? day(g.last_at) : '' }}</time></span>
          <span class="dk-r2"><span class="last">{{ teleLast(g) }}</span><i v-if="g.unread" class="num" data-testid="desk-tele-unread">{{ g.unread > 99 ? '99+' : g.unread }}</i><i v-else-if="g.marked" class="num dot" :title="t('rcp.marked')"></i></span>
          <span class="dk-r3"><i class="dk-chip tele">Telegram</i><small v-if="g.linked_name" class="dk-seenby">{{ g.linked_name }}</small></span>
        </span>
      </button>
      <button v-else-if="c" class="ms-row dk-row" :class="{ on: c.customer_id === selectedId, unread: isUnread(c) }" data-testid="chat-row" :data-customer="c.customer_id" :data-marked="c.marked ? 1 : null"
        @click="pick(c)" @contextmenu="openRowMenu($event, c)">
        <span class="dk-ava" :class="{ dg: ava(c).digits }" :style="{ background: avaColour(c.customer_id) }">{{ ava(c).text }}<i v-if="c.presence?.online" class="ix-on" data-testid="chat-row-online" aria-hidden="true"></i></span>
        <span class="grow">
          <span class="dk-r1"><span class="nm"><BrandTag :name="c.brand_name" :color="c.brand_color" /> {{ who(c) }}<small v-if="c.customer && c.phone_tail">{{ t('ch.tail', { n: c.phone_tail }) }}</small><i v-if="c.ops" class="ms-ops" data-testid="chat-row-ops">{{ t('ch.ops') }}</i></span><time>{{ day(c.last_at) }}</time></span>
          <span class="dk-r2"><span v-if="typingIn(`store:${c.customer_id}`)" class="last ix-typing" data-testid="chat-row-typing">{{ typingText(typingIn(`store:${c.customer_id}`), true) }}</span><span v-else class="last"><RowTick :tick="lastTick(c, 'store')" />{{ lastLine(c, 'store') }}</span><i v-if="c.unread" class="num" data-testid="chat-row-unread">{{ c.unread > 99 ? '99+' : c.unread }}</i><i v-else-if="c.marked" class="num dot" :title="markTitle(c.marked)" data-testid="chat-row-marked"></i></span>
          <span v-if="c.order || assistTag(c.assist) || c.seen?.waiting" class="dk-r3">
            <template v-if="c.seen?.waiting">
              <i class="dk-chip wait" data-testid="chat-row-waiting" :data-min="c.seen.waiting">{{ waitingText(c.seen.waiting) }}</i>
              <span v-if="!readOnly" class="dk-chip skip" role="button" tabindex="0" data-testid="chat-row-skip" @click.stop="skip(c)" @keydown.enter.stop="skip(c)">{{ t('rcp.skip') }}</span>
              <small v-if="c.seen.by" class="dk-seenby" data-testid="chat-row-seen-by">{{ seenWho(c.seen) }}</small>
            </template>
            <i v-if="c.order" class="dk-chip ord" :class="orderTone(c.order.status)"><b>#{{ c.order.public_no }}</b>{{ orderShort(c.order.status) }}</i>
            <i v-if="assistTag(c.assist)" class="ast-tag" :class="assistTag(c.assist)!.cls" data-testid="chat-row-assist" :data-status="c.assist!.status">{{ assistTag(c.assist)!.text }}</i>
          </span>
        </span>
      </button>
      </template>
    </aside>
    <template v-if="rowMenu">
      <div class="dk-menu-mask" @click="rowMenu = null" @contextmenu.prevent="rowMenu = null"></div>
      <div class="dk-menu dk-rowmenu" role="menu" :style="{ left: rowMenu.x + 'px', top: rowMenu.y + 'px' }" data-testid="chat-row-menu">
        <button v-if="rowMenu.c" type="button" role="menuitem" data-testid="chat-row-mark" @click="mark(rowMenu.c)">{{ t(isUnread(rowMenu.c) ? 'rcp.mark_read' : 'rcp.mark_unread') }}</button>
        <button v-else-if="rowMenu.g" type="button" role="menuitem" data-testid="desk-tele-mark" @click="markTele(rowMenu.g)">{{ t(tele.isUnread(rowMenu.g) ? 'rcp.mark_read' : 'rcp.mark_unread') }}</button>
        <button v-if="rowMenu.c?.seen?.waiting" type="button" role="menuitem" data-testid="chat-row-menu-skip" @click="skip(rowMenu.c)">{{ t('rcp.skip') }}</button>
      </div>
    </template>

    <TgDesk v-if="teleId && !readOnly" ref="telePane" :bid="bid" :base="tele.base" :id="teleId" :quick="setup?.quick_replies" :fix="manager ? '/merchant/telegram' : undefined" :marked="!!teleRow && tele.isUnread(teleRow)"
      @back="router.push({ query: {} })" @changed="loadTele" @mark="markTele(teleRow)" @quicks="managing = true" />
    <section v-else class="ms-chat dk-cream">
      <div v-if="error" class="banner bad" style="margin:12px" data-testid="chat-page-error">{{ error }}</div>
      <div v-if="!selectedId" class="dk-welcome" data-testid="chat-welcome">
        <div class="in">
          <span class="ic"><DeskIcon name="chat" :size="40" /></span>
          <template v-if="chats && !lines.length && !anyOn && !filter.q">
            <h3>{{ t('ch.none_desk') }}</h3><p>{{ t('cmx.none_hint') }}</p>
          </template>
          <template v-else>
            <h3>{{ t('cmx.pick') }}</h3><p>{{ t('cmx.pick_hint', { store }) }}</p>
            <p v-if="note" class="dk-done" data-testid="chat-read-all-done">{{ note }}</p>
            <div v-if="allUnread || needs?.pending || bots || waiting" class="dk-tiles">
              <button type="button" class="dk-tile red" :class="{ zero: !allUnread }" data-testid="tile-unread" @click="only('unread')"><b>{{ allUnread }}</b><span>{{ t('cmx.t_unread') }}</span><i>{{ t('cmx.go') }}</i></button>
              <button type="button" class="dk-tile amber" :class="{ zero: !needs?.pending }" data-testid="tile-need" @click="only('need')"><b>{{ needs?.pending ?? 0 }}</b><span>{{ t('cmx.t_need') }}</span><i>{{ t('cmx.go') }}</i></button>
              <button type="button" class="dk-tile gold" :class="{ zero: !bots }" data-testid="tile-bot" @click="only('bot')"><b>{{ bots }}</b><span>{{ t('cmx.t_bot') }}</span><i>{{ t('cmx.go') }}</i></button>
              <button v-if="waiting" type="button" class="dk-tile amber" data-testid="tile-waiting" @click="only('waiting')"><b>{{ waiting }}</b><span>{{ t('rcp.waiting') }}</span><i>{{ t('cmx.go') }}</i></button>
            </div>
            <p v-else-if="chats" class="dk-done" data-testid="chat-all-done">{{ t('cmx.all_done') }}</p>
          </template>
          <div v-if="setup && !readOnly" class="dk-setrow">
            <span>{{ t('cmx.s_quick', { n: setup.quick_replies.length }) }} <button type="button" @click="managing = true">{{ t('ch.quick_manage') }}</button></span>
            <span>{{ t('ch.auto') }} <b :class="{ off: !auto.on }">{{ t(auto.on ? 'cmx.on' : 'cmx.off') }}</b> <button type="button" @click="managing = true">{{ t('ch.quick_manage') }}</button></span>
            <span v-if="chatPush.supported">{{ t('cmx.push') }} <b :class="{ off: !chatPush.on }">{{ t(chatPush.on ? 'cmx.on' : 'cmx.off') }}</b></span>
          </div>
        </div>
      </div>
      <template v-else-if="current">
        <header class="ms-head dk-head">
          <button type="button" class="dk-back" data-testid="chat-back" :aria-label="t('back')" @click="router.push({ query: {} })"><DeskIcon name="back" :size="22" /></button>
          <span class="dk-ava cc-tap" role="button" tabindex="0" :class="{ dg: ava(current).digits }" :style="{ background: avaColour(current.customer_id) }" :title="t('ccd.label')"
            data-testid="chat-ava" @click="openCard" @keydown.enter="openCard">{{ ava(current).text }}<i v-if="presence?.online" class="ix-on" aria-hidden="true"></i></span>
          <div class="dk-ttl">
            <b class="cc-tap-name" data-testid="chat-with" @click="openCard"><BrandTag :name="current.brand_name" :color="current.brand_color" /> {{ who(current) }}<small v-if="current.customer && current.phone_tail">{{ t('ch.tail', { n: current.phone_tail }) }}</small><i v-if="current.ops" class="ms-ops" data-testid="chat-with-ops">{{ t('ch.ops') }}</i> <ShopLevel :lv="current.lv" /></b>
            <span v-if="theyType" class="dk-l2"><span class="ix-typing" data-testid="chat-typing">{{ typingText(theyType, true) }}</span></span>
            <span v-else class="dk-l2"><PresenceText v-if="presence" :p="presence" /><span>{{ t('ch.orders_here', { n: current.order_count }) }}</span><span v-if="current.phone_masked" class="dk-phone">{{ current.phone_masked }}</span></span>
          </div>
          <button type="button" class="dk-ib ms-info-open" :class="{ on: infoOpen }" data-testid="chat-info-open" :title="t('ch.info_open')" :aria-label="t('ch.info_open')" @click="infoOpen = !infoOpen"><DeskIcon name="user" :size="18" /></button>
          <span v-if="!readOnly" class="dk-more">
            <button type="button" class="dk-ib" data-testid="chat-more" :title="t('ch.more')" :aria-label="t('ch.more')" :aria-expanded="moreOpen" @click="moreOpen = !moreOpen"><DeskIcon name="dots" :size="18" /></button>
            <template v-if="moreOpen">
              <div class="dk-menu-mask" @click="moreOpen = false"></div>
              <div class="dk-menu" role="menu">
                <button v-if="current.id" type="button" role="menuitem" data-testid="chat-mark" @click="mark(openRow ?? current)"><DeskIcon name="chat" :size="15" /> {{ t(isUnread(openRow ?? current) ? 'rcp.mark_read' : 'rcp.mark_unread') }}</button>
                <button type="button" role="menuitem" data-testid="chat-block" :data-on="current.blocked || null" @click="moreOpen = false; block()"><DeskIcon name="ban" :size="15" /> {{ t(current.blocked ? 'ch.unblock' : 'ch.block') }}</button>
                <button v-if="current.id" type="button" role="menuitem" class="bad" data-testid="chat-report-open" @click="moreOpen = false; reporting = true"><DeskIcon name="flag" :size="15" /> {{ t('ch.report_customer') }}</button>
              </div>
            </template>
          </span>
        </header>
        <button v-if="strip" type="button" class="dk-ostrip" data-testid="chat-order-strip" @click="openOrderId(strip.id)">
          <span class="k">{{ t('cmx.going') }}</span><b>#{{ strip.no }}</b><span class="st" :class="orderTone(strip.status)">{{ orderShort(strip.status) }}</span>
          <span class="txt">{{ strip.line }}</span><span class="go">{{ t('ch.view_order') }}</span>
        </button>
        <div v-if="current.blocked" class="banner warn" style="margin:10px 12px 0" data-testid="chat-blocked-note">{{ t('ch.blocked_note') }}</div>
        <div v-if="note" class="banner ok" style="margin:10px 12px 0" data-testid="chat-note">{{ note }}</div>
        <AssistCard :cases="cases" :act="readOnly ? undefined : actCase" :drafting="drafting" note-on-bad :remembered="cardFacts"
          @fill="text => pane?.put(text)" @highlight="showSource" @order="openOrderId" @changed="caseChanged" @memory="showMemory" />
        <ChatPane ref="pane" :key="current.peer" :peer="current.peer" self="store" :branch-id="bid" :staff="me" :peer-read-id="peerReadId" :title="name(current)"
          :blocked="blocked" desk :upload-path="`/merchant/branches/${bid}/chats/${current.customer_id}/images`" :orders="current.orders" :brands="brandsHere()" :card-brand="current.brand_id"
          :bot-owner="current.brand_name || currentRole()?.branch_name || ''" :placeholder="talking ? t('ast.input_desk') : ''"
          :typing-key="`store:${current.customer_id}`" :typing="readOnly ? undefined : typingAt(`/merchant/branches/${bid}/chats/${current.customer_id}`)"
          :seen-line="seenLine" @seen="seen" @activity="activity" @order="openOrder" @drafting="v => drafting = v">
          <template #above>
            <div v-if="setup && !blocked" class="dk-quick" data-testid="chat-quick">
              <span class="lb"><DeskIcon name="bolt" :size="14" /><span class="dk-word">{{ t('ch.quick') }}</span></span>
              <button v-for="q in setup.quick_replies" :key="q.id" type="button" data-testid="chat-quick-item" @click="pane?.put(q.body)">{{ q.body }}</button>
              <button type="button" class="more" data-testid="chat-quick-manage" @click="managing = true">{{ t(setup.quick_replies.length ? 'ch.quick_manage' : 'ch.quick_add') }}</button>
            </div>
          </template>
        </ChatPane>
      </template>
    </section>

    <div v-if="current && infoOpen" class="ms-info-mask" @click="infoOpen = false"></div>
    <aside v-if="current" class="ms-info dk-info" :class="{ open: infoOpen }" data-testid="chat-info">
      <div class="ms-info-top"><h4>{{ t('ch.info_open') }}</h4><button type="button" class="btn link small" @click="infoOpen = false">{{ t('close') }}</button></div>
      <div class="dk-card">
        <div class="dk-who">
          <span class="dk-ava cc-tap" role="button" tabindex="0" :class="{ dg: ava(current).digits }" :style="{ background: avaColour(current.customer_id) }" :title="t('ccd.label')"
            data-testid="chat-info-ava" @click="openCard" @keydown.enter="openCard">{{ ava(current).text }}<i v-if="presence?.online" class="ix-on" aria-hidden="true"></i></span>
          <div><b>{{ who(current) }}</b><small>{{ current.phone_masked }}</small><PresenceText v-if="presence" :p="presence" /></div>
        </div>
        <div class="dk-stats">
          <div><b>{{ current.order_count }}</b><span>{{ t('cmx.in_store') }}</span></div>
          <div><b>{{ openCount }}</b><span>{{ t('cmx.going') }}</span></div>
        </div>
      </div>
      <section v-if="current.order" class="dk-sec">
        <h4>{{ t('ch.current_order') }}</h4>
        <router-link class="dk-ocard" :to="{ path: '/merchant/orders', query: { order: current.order.id } }" data-testid="chat-current-order">
          <span class="r1"><b>#{{ current.order.public_no }}</b><span v-if="strip?.total" class="amt">{{ strip.total }}</span></span>
          <span class="st" :class="orderTone(current.order.status)">{{ orderShort(current.order.status) }}</span>
          <small v-if="strip?.when" class="muted">{{ strip.when }}</small>
          <span class="go">{{ t('ch.open_order') }}</span>
        </router-link>
      </section>
      <section class="dk-sec">
        <div class="dk-sec-h ms-mem-h"><h4>{{ t('ast.mem.title') }} <small>{{ t('ast.mem.own_words') }}</small></h4>
          <button v-if="memories.length && !readOnly" type="button" class="btn link small" data-testid="memory-del-all" @click="forget()">{{ t('ast.mem.del_all') }}</button></div>
        <div v-if="!memOn" class="small muted" data-testid="memory-off">{{ t('ast.mem.off') }}</div>
        <div v-if="!memories.length" class="small muted" data-testid="memory-empty">{{ t('ast.mem.empty') }}</div>
        <div v-else class="dk-mems">
          <div v-for="m in [...facts, ...episodes]" :key="m.id" class="ms-mem" :class="{ al: m.kind === 'allergy', old: m.status === 'replaced', ep: !isFact(m) }"
            data-testid="memory-item" :data-kind="m.kind" :data-status="m.status">
            <span><component :is="m.kind === 'allergy' ? 'b' : 'span'">{{ m.text }}</component>
              <small>{{ isFact(m) ? memoryDay(m.said_at) + ' · ' : '' }}{{ m.status === 'replaced' ? t('ast.mem.replaced') : t('ast.mem.k.' + m.kind) }}<template v-if="m.brand && multiBrand()"> · {{ m.brand }}</template></small></span>
            <span class="ms-mem-acts">
              <button v-if="m.src.length" type="button" class="ac-src" data-testid="memory-src" @click="showMemory(m)">{{ t('ast.src') }}</button>
              <button v-if="!readOnly" type="button" class="btn link small" data-testid="memory-del" @click="forget(m)">{{ t('delete') }}</button>
            </span>
          </div>
        </div>
        <p v-if="memories.length" class="small muted ms-mem-hint">{{ t('ast.mem.hint') }}</p>
      </section>
      <DeskReads v-if="current.id" :reads="reads" :note="t('rcp.reads_ours')" :peer-title="t('rcp.peer_title')" />
      <section v-if="history.length" class="dk-sec">
        <h4>{{ t('ast.history') }}</h4>
        <div class="dk-list">
          <div v-for="h in history" :key="h.id" data-testid="assist-history">
            <span class="d">{{ day(h.started_at) }}</span><span class="t">{{ intentName(h.intent || 'other') }}</span>
            <i class="dk-tg" :class="histTone(h.status)">{{ h.status === 'done' ? t('ast.st.done') + (h.done_by ? ' · ' + h.done_by : '') : h.status === 'answered' ? t('ast.st.answered') : assistTag(h)?.text }}</i>
          </div>
        </div>
      </section>
      <section class="dk-sec">
        <h4>{{ t('ch.recent_orders') }}</h4>
        <div v-if="!current.orders.length" class="small muted">{{ t('ch.no_orders') }}</div>
        <div v-else class="dk-list">
          <button v-for="o in current.orders" :key="o.id ?? o.public_no" type="button" data-testid="chat-order" @click="openOrder(o)">
            <span class="d">{{ day(o.created_at) }}</span><span class="t">#{{ o.public_no }}</span><span class="a">{{ money(o.total, o.currency) }}</span>
            <i class="dk-tg" :class="orderTone(o.status)">{{ orderShort(o.status) }}</i>
          </button>
        </div>
      </section>
    </aside>

    <ChatReport v-if="reporting && current" :path="`/merchant/branches/${bid}/chats/${current.customer_id}/report`" :title="t('ch.report_customer')"
      @close="reporting = false" @done="reporting = false; note = t('ch.reported')" />
    <CustomerCard v-if="cc && current" :bid="bid" :cid="current.customer_id!" from="chat" :name="who(current)" :tail="current.phone_tail" :at="cc"
      @close="cc = null" @moments="(o, c) => { cc = null; cm = { ours: o, card: c } }" />
    <CustomerMoments v-if="cm && current" :bid="bid" :cid="current.customer_id!" from="chat" :card="cm.card" :ours="cm.ours" @close="cm = null" />
    <div v-if="managing && setup" class="sheet-mask" data-testid="chat-setup" @click.self="managing = false">
      <div class="sheet ms-setup">
        <div class="sheet-head row between"><b>{{ t('cmx.setup') }}</b><button class="btn link" @click="managing = false">{{ t('close') }}</button></div>
        <div class="ms-setup-body">
          <div v-if="setupError" class="banner bad">{{ setupError }}</div>
          <h4 class="ms-setup-h">{{ t('ch.quick') }}</h4>
          <p v-if="!setup.quick_replies.length" class="small muted">{{ t('ch.quick_none') }} <button class="btn link small" data-testid="chat-quick-defaults" @click="addDefaults">{{ t('ch.quick_defaults') }}</button></p>
          <div v-for="q in setup.quick_replies" :key="q.id" class="ms-q"><span>{{ q.body }}</span><button class="btn link small bad" :aria-label="t('delete')" data-testid="chat-quick-del" @click="removeQuick(q.id)">×</button></div>
          <form class="ms-q" @submit.prevent="newQuick.trim() && addQuick(newQuick)">
            <input v-model="newQuick" maxlength="200" :placeholder="t('ch.quick_add')" data-testid="chat-quick-new" /><button class="btn small" :disabled="!newQuick.trim()" data-testid="chat-quick-add">{{ t('ch.add') }}</button>
          </form>
          <h4>{{ t('ch.auto_title') }}</h4>
          <p class="small muted">{{ t('ch.auto_hint') }}<template v-if="!manager"> {{ t('ch.auto_manager') }}</template></p>
          <label class="row" style="gap:8px"><input v-model="auto.on" type="checkbox" :disabled="!manager" data-testid="chat-auto-on" /> {{ t('ch.auto_title') }}</label>
          <textarea v-model="auto.text" rows="2" maxlength="200" :disabled="!manager || !auto.on" :placeholder="t('ch.auto_placeholder')" data-testid="chat-auto-text"></textarea>
          <label class="row" style="gap:8px;margin-top:10px"><input v-model="auto.replyTime" type="checkbox" :disabled="!manager" data-testid="chat-reply-time-on" /> {{ t('ch.reply_time_on') }}</label>
          <p class="small muted">{{ t('ch.reply_time_hint') }}</p>
          <button v-if="manager" class="btn primary" data-testid="chat-auto-save" @click="saveAuto">{{ t('save') }}</button>
        </div>
      </div>
    </div>
  </div>
  </div>
  </div>
</template>

<style>
/* an account of the platform writing to the store (docs/OPS_API_DESIGN.md YY51) */
.ms-ops { display: inline-flex; align-items: center; height: 17px; padding: 0 5px; margin-inline-start: 5px; border-radius: 5px; background: #efe8fb; color: #5b2fa6;
  border: 1px solid #c9b5ee; font-size: 11px; font-weight: 700; font-style: normal; line-height: 1; white-space: nowrap; vertical-align: 2px; }
.ms-setup-body { padding: 14px 16px 18px; display: grid; gap: 8px; overflow-y: auto; }
.ms-setup-body h4 { margin: 10px 0 0; } .ms-setup-body h4.ms-setup-h { margin-top: 0; }
.ms-setup-body textarea, .ms-q input { font: inherit; padding: 8px 10px; border: 1px solid #d6dae0; border-radius: 8px; width: 100%; }
.ms-q { display: flex; gap: 8px; align-items: center; } .ms-q span { flex: 1; min-width: 0; overflow-wrap: anywhere; background: #f6f7f8; border-radius: 8px; padding: 6px 10px; }
</style>
