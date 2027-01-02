<script setup lang="ts">
// The customer's messages (docs/IM_UX_DESIGN.md §5, mockup 01): stores,
// platform support, riders, groups, listings, job applications and the
// notices in one list, the pinned ones first and then the latest. A search
// box and filters on top; a swipe, a long press or "⋯" to pin, mute, archive
// or mark a conversation; the archived ones behind a row of their own.
// Beside the chats, each under its own tab on top, the contacts and every
// group; and behind a row like the archive's who wrote and is no contact,
// 陌生消息 (docs/CONTACTS_DESIGN.md §2).
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { openTurns } from '../../retry'
import { useRoute, useRouter } from 'vue-router'
import { t } from '../../i18n'
import { useLive } from '../../live'
import { customer, loginRoute } from '../../customer'
import { ownSite, ownSlug } from '../../site'
import CustomerFrame from '../me/CustomerFrame.vue'
import CustomerTabs from '../me/CustomerTabs.vue'
import OfficialBadge from './OfficialBadge.vue'
import OpsBadge from '../ops/OpsBadge.vue'
import MerchantBadge from './MerchantBadge.vue'
import TgBadge from '../telegram/TgBadge.vue'
import InstallBar from './InstallBar.vue'
import GroupAva from '../groups/GroupAva.vue'
import { avatarOf } from '../../face'
import '../../im/rowTalk' // its words: the groups' (ug.*, grp.*)
import { flush, outbox } from '../../im/outbox'
import { describe, loadProfile, me } from '../me/me'
import { clip, clipView, currentClip, dropClip } from '../../cardClip'
import { cardKey, lookCards, pasteTargets, type CardView, type PasteTarget } from '../../cards'
import { inboxShown, setCount } from '../../inboxBadge'
import { useUntold } from '../../im/heading'
import { rowReads } from '../../im/rowReads'
import type { ReadHint } from '../../im/notes'
import '../../im/receipt'
import { CACHE_CONVS, cached, draftOf, keep, onTouched } from '../../im/local'
import { typingIn, typingText } from '../../im/typing'
import { inPane, openConv } from '../../im/pane'
import { FIND_TYPES, searchInbox, snippet, type ConvHit, type FindType } from '../../im/find'
import '../../im/msgs' // its words: 我, [草稿]
import './im.css'
import {
  INBOX_FILTERS, INBOX_ROWS_MOST, canArchive, canDelete, convId, convKey, fullKey, inFilter, leaveAllStrangers, loadInbox, loadInboxRows, markRead, merchantRow, mergeInbox, readAllInbox, rowLast, rowLink, rowMine, rowName, rowTag, setInboxPref, tagLabel, when,
  type Inbox, type InboxFilter, type InboxPrefIn, type InboxRow,
} from '../../inbox'
import { lazyPart } from '../../lazyPart'

// what is on a card brings the directory, events, homes and more: down only where there is one
const CardMessage = lazyPart(() => import('../chat/CardMessage.vue'), 'card')
const ContactList = lazyPart(() => import('./ContactList.vue'), 'tab')
const GroupList = lazyPart(() => import('./GroupList.vue'), 'tab')
const StrangerList = lazyPart(() => import('./StrangerList.vue'), 'tab')

const route = useRoute(), router = useRouter()
const box = ref<Inbox | null>(null), error = ref(''), ready = ref(false)
const archived = computed(() => route.query.view === 'archived')
// the "+" of the bar: a group of one's own, the platform's support
const plusOpen = ref(false)
const filter = ref<InboxFilter>('all'), q = ref('')

// ---- the tabs ----
// The address says which list is on (?tab=contacts, ?view=strangers), so that
// "back" comes back to it. With a conversation open on the right the address
// is that conversation's: the lists change beside it and it stays open.
type Sect = 'chats' | 'contacts' | 'groups' | 'strangers'
const TABS = ['chats', 'contacts', 'groups'] as const
const tabs = computed(() => !ownSite() && !!me.profile && !archived.value && sect.value !== 'strangers')
const atHome = () => route.path === '/messages'
function sectOf(): Sect {
  if (ownSite()) return 'chats'
  if (route.path.startsWith('/messages/contacts/')) return 'contacts'
  if (!atHome()) return 'chats'
  const tab = route.query.tab
  return route.query.view === 'strangers' ? 'strangers' : tab === 'contacts' || tab === 'groups' ? tab : 'chats'
}
const sect = ref<Sect>(sectOf())
watch(() => route.fullPath, () => { if (atHome()) sect.value = sectOf() })
function go(s: Sect) {
  if (s === sect.value && !archived.value) return
  const from = sect.value
  sect.value = s
  if (atHome()) {
    const to = { path: '/messages', query: s === 'strangers' ? { view: s } : s === 'chats' ? {} : { tab: s } }
    void (s === 'strangers' ? router.push(to) : router.replace(to))
  }
  if (from !== s) void nextTick(() => { const box = root.value?.closest('.mlx-list'); if (box) box.scrollTop = 0; else window.scrollTo(0, 0) })
}
// what is looked for, in each list by itself
const qp = ref(''), qg = ref('')
const find = computed({
  get: () => (sect.value === 'contacts' ? qp : sect.value === 'groups' ? qg : q).value,
  set: v => { (sect.value === 'contacts' ? qp : sect.value === 'groups' ? qg : q).value = v },
})
// 陌生消息: how many wait, and 全部不理会
const waiting = ref(0), people = ref<{ load: () => void } | null>(null)
async function ignoreAll() {
  if (!waiting.value || !confirm(t('ix.s_all_q', { n: waiting.value }))) return
  try { await leaveAllStrangers(); people.value?.load(); await live.refreshNow() } catch (e) { say(describe(e)) }
}

// ---- the list ----
// What the person did to the list (a row's ⋯, 全部标为已读) answers with the
// list as it is after it: that answer is shown whatever reading of the list
// is on its way, and a reading that started before it is dropped. A reading
// drops only earlier readings. With one number for both, 全部标为已读 was
// undone on screen by a reading begun before it, and a reading begun after
// a row's change threw that change's answer away (review 21f1e0c F10a-12)
const turns = openTurns()
let whole: Promise<unknown> = Promise.resolve() // the latest read of the whole list
// only useLive calls it (live.refreshNow): it reads again soon after one that failed
async function load() {
  if (!ready.value) return
  const mine = turns.refresh(), got = loadInbox()
  whole = got.catch(() => null)
  try { const r = await got; if (mine()) show(r) }
  catch (e) { if (mine()) { error.value = describe(e); throw e } }
}
// A message changes one row, and one row is read (docs/IM_PERF_DESIGN.md
// LT9, im/rowReads.ts).
const rows = rowReads({
  whole: () => whole, ready: () => fresh.value, all: () => live.refreshNow(), some: loadRows, most: INBOX_ROWS_MOST,
  // an order that moves on tells the notices: its row says so too
  more: wanted => { if (wanted.has('notices:0')) for (const r of all.value) if (r.active) wanted.add(convKey(r)) },
})
const want = (keys?: string[], ms?: number) => rows.want(keys?.map(fullKey), ms)
// loadRows is false when the whole list has to be read instead
async function loadRows(keys: string[]): Promise<boolean> {
  const mine = turns.refresh()
  try {
    const got = await loadInboxRows(keys)
    if (!mine() || !box.value) return true // a later list is there, or on its way
    const r = mergeInbox(box.value, got, keys)
    if (r) show(r)
    return !!r
  } catch { return !mine() }
}
// The list kept on this device shows at once, before the server answers
// (§8): only the rows, not the numbers, which wait for the fresh list.
const cacheKey = () => 'inbox' + (ownSite() ? ':' + ownSlug() : '')
// the server's list is on the page, not only the kept one (the tests wait for it)
const fresh = ref(false)
async function fromCache() {
  const c = await cached<Inbox>(cacheKey())
  if (c && !box.value) box.value = c
}
// show puts a fresh list on the page, and its numbers where the rest of the app shows them
function show(r: Inbox) {
  box.value = r; error.value = ''; fresh.value = true
  void keep(cacheKey(), { ...r, rows: r.rows.slice(0, CACHE_CONVS + 1) })
  setCount(r.unread, r.rows.find(x => x.kind === 'notices')?.unread)
}
// While the list is on the page its number is the one on "消息" (inboxBadge.ts).
// It reads in a tab nobody sees too: a number that goes up there rings
// (homeApp.ts).
onBeforeUnmount(inboxShown())
const live = useLive(() => ready.value ? '/customer/events' : null, load, { told: true, convs: keys => want(keys) })
onMounted(async () => {
  const p = await loadProfile()
  // without signal and no profile kept on this device yet (the first time
  // after an update, a cleared device), the account last signed in here
  // stands: the kept chats open instead of the sign-in page (review 58fcf7d M26)
  const offlineHere = customer.verified && !customer.loaded
  if (!p && !offlineHere) { await router.replace(loginRoute(route.fullPath)); return }
  ready.value = true
  void flush() // what waited for signal on this device goes out (§8)
  live.reconnect()
  await fromCache()
  await live.refreshNow()
  void loadClip()
})
// A store's or the platform's conversation: a message, one that changed, or
// a reading, the other side's (the ticks) or this customer's on another
// device (§9)
function onChat(e: Event) {
  const h = (e as CustomEvent<ReadHint>).detail
  if (!h?.p || h.p.includes(':')) return // the others are named by the refresh hint
  const r = all.value.find(x => x.store?.peer === h.p)
  want(r ? [convKey(r)] : undefined)
}
onMounted(() => window.addEventListener('live-chat', onChat))
onBeforeUnmount(() => { window.removeEventListener('live-chat', onChat); rows.stop(); ready.value = false })
// What no hint tells of: who is online, an order under way, a group's
// everyday messages. Only of the rows on the screen.
const root = ref<HTMLElement | null>(null)
useUntold(() => {
  const seen = new Set([...root.value?.querySelectorAll<HTMLElement>('.ib-list .ib-row[data-kind]') ?? []]
    .filter(el => { const b = el.getBoundingClientRect(); return b.bottom > 0 && b.top < window.innerHeight }).map(el => `${el.dataset.kind}:${el.dataset.id}`))
  const keys = all.value.filter(r => (r.presence || r.active || r.kind === 'group') && seen.has(convKey(r))).map(convKey).slice(0, 30)
  if (keys.length) want(keys, 0)
}, () => all.value.some(r => r.active && !r.archived))

// On an iPad or a computer the list stays on the left while a conversation is
// open on the right (MessagesLayout): the row open there is marked, and the
// list reads that row again when the conversation is read or written in.
const pane = inPane()
const openPath = computed(() => pane.value ? route.path : '')
const rowsAt = (...paths: string[]) => all.value.filter(r => paths.includes(rowLink(r))).map(convKey)
watch(openPath, (p, was) => { if (pane.value && p !== was) { const keys = rowsAt(p, was); if (keys.length) want(keys) } })
// a group that talks is read all the time: its row every ten seconds then
let groupAt = 0, groupTimer = 0
const untouch = onTouched(() => {
  if (!pane.value) return
  const keys = rowsAt(openPath.value)
  if (!keys.length) return want() // a conversation just begun has no row yet
  if (!keys[0].startsWith('group:')) return want(keys)
  if (groupTimer) return
  groupTimer = window.setTimeout(() => { groupTimer = 0; groupAt = Date.now(); want(keys, 0) }, Math.max(600, groupAt + 10_000 - Date.now()))
})
onBeforeUnmount(() => { untouch(); window.clearTimeout(groupTimer) })

const all = computed(() => box.value?.rows ?? [])
// a stranger taken on the right is a chat now: the list beside goes back to the chats
watch(() => [openPath.value, !!openPath.value && all.value.some(r => rowLink(r) === openPath.value)] as const, ([p, on], [was, before]) => {
  if (sect.value === 'strangers' && p === was && on && !before) sect.value = 'chats'
})
// the conversation open on the right: its information beside it (§6.16)
watch([openPath, all], ([p, rows]) => {
  const r = p ? rows.find(x => rowLink(x) === p) : undefined
  openConv.value = r && r.kind !== 'notices' ? { kind: r.kind, id: convId(r) } : null
}, { immediate: true })
onBeforeUnmount(() => { openConv.value = null })
const needle = computed(() => q.value.trim().toLowerCase())
// a logo that does not load (no signal, §8) leaves the initial instead of a broken picture
const broken = ref(new Set<string>())
const pic = (u?: string) => !!u && !broken.value.has(u)
function noPic(u?: string) { if (u) broken.value = new Set(broken.value).add(u) }
const hay = (r: InboxRow) => [rowName(r), r.dm?.remark ? r.dm.other.name : '', rowLast(r), rowTag(r)?.text ?? ''].join(' ').toLowerCase()
// searching looks in the archive too
const shown = computed(() => (needle.value ? all.value : all.value.filter(r => r.archived === archived.value))
  .filter(r => inFilter(r, filter.value) && (!needle.value || hay(r).includes(needle.value))))
const here = computed(() => all.value.filter(r => r.archived === archived.value))
const archivedCount = computed(() => all.value.filter(r => r.archived).length)
const count = (f: InboxFilter) => here.value.filter(r => inFilter(r, f)).length
// groups and second-hand show only for whoever has some; the numbers are of the list on screen
// 全部标为已读 in the "未读" filter (docs/READ_RECEIPT_DESIGN.md §9), after asking
async function readAll() {
  const n = shown.value.length
  if (!n || !confirm(t('rcp.read_all_q', { n }))) return
  const mine = turns.open()
  try { const got = await readAllInbox(archived.value); if (mine()) show(got) } catch (e) { if (mine()) error.value = describe(e) }
}
// Telegram: for whoever has a bot there, or has conversations of one (docs/TELEGRAM_DESIGN.md HT8)
const chips = computed(() => INBOX_FILTERS.filter(f => f === 'all' || f === 'unread' || f === 'order' || count(f) > 0 || (f === 'telegram' && !archived.value && !!box.value?.telegram && box.value.telegram !== 'none')))
const chipNum = (f: InboxFilter) => f === 'unread' || (f === 'order' && filter.value === 'order') ? count(f) : 0
watch(archived, () => { filter.value = 'all'; q.value = ''; opened.value = '' })

// ---- searching the messages (§6.17, mockup 07) ----
// The words find the conversations by name here, and the messages on the
// server; a kind (photos, links, cards, voice) lists those of every
// conversation. A message found opens its conversation there.
const ftype = ref<FindType>('')
const hits = ref<ConvHit[] | null>(null), finding = ref(false), partial = ref(false)
const byKey = computed(() => new Map(all.value.map(r => [convKey(r), r])))
// only messages of conversations on the list: one deleted or left is not shown
const hitRows = computed(() => (hits.value ?? []).map(h => ({ h, r: byKey.value.get(convKey(h as unknown as InboxRow)) })).filter((x): x is { h: ConvHit; r: InboxRow } => !!x.r))
let findTimer = 0, findSeq = 0
watch([needle, ftype], ([w, ty]) => {
  window.clearTimeout(findTimer)
  findSeq++ // a search on its way for the words before is not shown under these (review 5b80f72 F10a-17)
  if (!w && !ty) { hits.value = null; finding.value = false; return }
  finding.value = true
  findTimer = window.setTimeout(async () => {
    const mine = ++findSeq
    try { const r = await searchInbox(w, ty); if (mine === findSeq) { hits.value = r.hits; partial.value = !!r.partial } }
    catch { if (mine === findSeq) { hits.value = []; partial.value = false } }
    if (mine === findSeq) finding.value = false
  }, 300)
})
onBeforeUnmount(() => window.clearTimeout(findTimer))
const hitLink = (x: { h: ConvHit; r: InboxRow }) => `${rowLink(x.r)}?find=${encodeURIComponent(x.h.msg)}`
function openHit(e: MouseEvent, x: { h: ConvHit; r: InboxRow }) {
  if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return
  e.preventDefault()
  void router.push(hitLink(x))
}
const hitWhat = (h: ConvHit) => h.what === 'image' ? t('ix.find_photo') : h.what === 'video' ? t('ix.find_video') : h.what === 'voice' ? t('ix.find_voice')
  : h.what === 'cards' ? t('ix.find_card') : ''
const snip = (h: ConvHit) => snippet(h.text ?? '', needle.value)

const keyOf = (r: InboxRow) => `${r.kind}-${convId(r)}`
const num = (n: number) => n > 99 ? '99+' : String(n)
// the test ids the list had before, kept for each kind
const TID: Record<InboxRow['kind'], string> = { store: 'chat-row', support: 'chat-row-support', rider: 'rider-chat-row', group: 'group-row', deal: 'listing-chat-row', job: 'job-chat-row', hiring: 'hiring-chat-row', dm: 'dm-row', yp: 'yp-chat-row', ops: 'ops-chat-row', telegram: 'tele-chat-row', notices: 'notices-row' }
const UNREAD_TID: Record<InboxRow['kind'], string> = { store: 'chat-row-unread', support: 'chat-row-unread', rider: 'rider-chat-row-unread', group: 'group-row-unread', deal: 'listing-chat-unread', job: 'job-chat-unread', hiring: 'hiring-chat-unread', dm: 'dm-row-unread', yp: 'yp-chat-unread', ops: 'ops-chat-unread', telegram: 'tele-chat-unread', notices: 'notices-unread' }
function initial(s: string) { return [...(s || '·')][0] }

// ---- opening, the swipe, the long press ----
const opened = ref('') // "<key>:l" shows the actions on the right, "<key>:r" the one on the left
const drag = ref<{ key: string; dx: number } | null>(null)
const LEFT_W = 216, RIGHT_W = 76
let start: { key: string; x: number; y: number; axis: '' | 'x' | 'y'; base: number } | null = null
let pressTimer = 0, swallow = false
function x(r: InboxRow): number {
  const k = keyOf(r)
  if (drag.value?.key === k) return drag.value.dx
  return opened.value === k + ':l' ? -LEFT_W : opened.value === k + ':r' ? RIGHT_W : 0
}
function down(e: PointerEvent, r: InboxRow) {
  swallow = false
  if (e.pointerType === 'mouse') return
  const key = keyOf(r)
  start = { key, x: e.clientX, y: e.clientY, axis: '', base: x(r) }
  window.clearTimeout(pressTimer)
  pressTimer = window.setTimeout(() => { if (start && !start.axis) { start = null; swallow = true; openSheet(r) } }, 520)
}
function move(e: PointerEvent) {
  if (!start) return
  const dx = e.clientX - start.x, dy = e.clientY - start.y
  if (!start.axis) {
    if (Math.abs(dx) < 8 && Math.abs(dy) < 8) return
    window.clearTimeout(pressTimer)
    start.axis = Math.abs(dx) > Math.abs(dy) * 1.2 ? 'x' : 'y'
    if (start.axis === 'y') { start = null; return }
    ;(e.currentTarget as HTMLElement).setPointerCapture?.(e.pointerId)
  }
  drag.value = { key: start.key, dx: Math.max(-LEFT_W, Math.min(RIGHT_W, start.base + dx)) }
}
function up() {
  window.clearTimeout(pressTimer)
  if (start?.axis === 'x' && drag.value) {
    swallow = true
    const dx = drag.value.dx
    opened.value = dx < -70 ? start.key + ':l' : dx > 46 ? start.key + ':r' : ''
  }
  drag.value = null; start = null
}
function open(e: MouseEvent, r: InboxRow) {
  if (swallow || opened.value) { e.preventDefault(); swallow = false; opened.value = ''; return }
  if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return // a new tab or window: the browser's
  e.preventDefault()
  if (r.marked) void setInboxPref(r, { unread: false }).catch(() => null)
  void router.push(rowLink(r))
}

// ---- what can be done to a row ----
const sheet = ref<InboxRow | null>(null), muting = ref(false)
function openSheet(r: InboxRow) { opened.value = ''; muting.value = false; sheet.value = r }
const tip = ref('')
let tipTimer = 0
function say(s: string) { tip.value = s; window.clearTimeout(tipTimer); tipTimer = window.setTimeout(() => { tip.value = '' }, 2600) }
async function act(r: InboxRow, body: InboxPrefIn) {
  sheet.value = null; opened.value = ''
  // a reading of the list started before this is older than its answer
  const mine = turns.open()
  try { const got = await setInboxPref(r, body); if (mine()) show(got) }
  catch (e) { say((e as { code?: string }).code === 'INBOX_PIN_LIMIT' ? t('ix.pin_limit') : describe(e)) }
}
const isUnread = (r: InboxRow) => r.unread > 0 || r.marked
async function toggleRead(r: InboxRow) {
  if (!isUnread(r)) return act(r, { unread: true })
  sheet.value = null; opened.value = ''
  try { await markRead(r); want([convKey(r)], 0) } catch (e) { say(describe(e)) }
}
function mute(r: InboxRow) {
  if (r.muted) return act(r, { mute: 'off' })
  opened.value = ''; muting.value = true; sheet.value = r
}
async function remove(r: InboxRow) {
  if (!window.confirm(`${t('ix.delete')}？\n${t('ix.delete_hint')}`)) return
  await act(r, { delete: true })
}

// ---- the card copied a moment ago (docs/CARD_MESSAGE_DESIGN.md §6.6.3) ----
// Only what this app remembered, never the system clipboard. The rows that
// can take it get a "paste" button; the card's own store, when the customer
// has not talked to it, gets a row of its own.
const targets = ref<PasteTarget[]>([]), clipViews = ref<Record<string, CardView>>({})
async function loadClip() {
  const c = currentClip()
  targets.value = []
  if (!c) return
  clipViews.value = { [cardKey(c.card)]: clipView(c) }
  try {
    const [r, l] = await Promise.all([pasteTargets(c.card), lookCards({ kind: 'customer' }, [c.card], []).catch(() => null)])
    targets.value = r.targets
    if (l?.cards[0]) clipViews.value = { [cardKey(c.card)]: l.cards[0] }
  } catch { /* the bar shows without buttons */ }
}
// a new customer with a few chats at most: the list says how a chat starts (mockup plaza-inbox-redesign/03)
const fewChats = computed(() => !!box.value && !ownSite() && !archived.value && !needle.value && !ftype.value && filter.value === 'all' && here.value.length <= 3)
function pasteTo(r: InboxRow): string {
  if (!clip.now) return ''
  if (r.kind === 'support') return targets.value.some(x => x.kind === 'support') ? 'support' : ''
  const slug = r.kind === 'store' ? r.store?.slug ?? '' : ''
  return slug && targets.value.some(x => x.kind === 'store' && x.slug === slug) ? slug : ''
}
const newStores = () => clip.now ? targets.value.filter(x => x.kind === 'store' && x.new) : []
function paste(to: string) { void router.push(to === 'support' ? '/me/support/chat?paste=1' : `/chat/${to}?paste=1`) }
function closeClip() { dropClip(); targets.value = [] }

function back() { if (sect.value === 'strangers') go('chats'); else void router.replace('/messages') }
</script>

<template>
  <div ref="root" class="phone ibx warm" :class="{ 'in-pane': pane }" data-testid="inbox" :data-ready="fresh ? 'true' : null" :data-view="archived ? 'archived' : sect === 'chats' ? 'all' : sect">
   <CustomerFrame active="messages">
    <header class="ib-head">
      <div class="ib-bar">
        <button v-if="archived || sect === 'strangers'" class="ib-back" :aria-label="t('back')" data-testid="inbox-back" @click="back">
          <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M15 5l-7 7 7 7" /></svg></button>
        <div v-if="tabs" class="ib-tabs" role="tablist" :aria-label="t('ix.title')" data-testid="inbox-tabs">
          <button v-for="s in TABS" :key="s" type="button" role="tab" :class="{ on: sect === s }" :aria-selected="sect === s" :data-tab="s" :data-help="s === 'contacts' ? 'ib-contacts' : s === 'groups' ? 'ib-groups' : undefined" data-testid="inbox-tab" @click="go(s)">{{ t('ix.t_' + s) }}</button>
        </div>
        <h1 v-else>{{ t(archived ? 'ix.archived' : sect === 'strangers' ? 'ix.strangers' : 'ix.title') }}</h1>
        <button v-if="sect === 'strangers' && waiting" type="button" class="ib-all" data-testid="strangers-ignore-all" @click="ignoreAll">{{ t('ix.s_all') }}</button>
        <!-- "+": a group of one's own, or the platform's support (docs/USER_GROUP_DESIGN.md §5, mockup 01) -->
        <button v-if="me.profile && !archived && sect !== 'strangers'" type="button" class="ib-ic ib-plus" :aria-label="t('ug.plus')" :title="t('ug.plus')" :aria-expanded="plusOpen" data-testid="inbox-plus" @click="plusOpen = !plusOpen">
          <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round"><path d="M12 5v14M5 12h14" /></svg></button>
        <router-link v-if="me.profile && sect !== 'strangers'" to="/me/message-settings" class="ib-ic" :aria-label="t('mst.title')" :title="t('mst.title')" data-testid="msg-settings">
          <svg viewBox="0 0 24 24" width="19" height="19" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="3" /><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z" /></svg>
        </router-link>
      </div>
      <div v-if="plusOpen" class="ib-plus-mask" @click="plusOpen = false">
        <div class="ib-plus-menu" role="menu" data-testid="inbox-plus-menu">
          <router-link to="/groups/new" role="menuitem" data-testid="inbox-new-group"><b>{{ t('ug.new_title') }}</b><small>{{ t('ug.new_sub') }}</small></router-link>
          <router-link v-if="box?.telegram === 'none'" to="/me/telegram" role="menuitem" data-testid="inbox-plus-telegram" data-help="tele-plus"><b>{{ t('tele.plus') }}</b><small>{{ t('tele.plus_s') }}</small></router-link>
          <router-link to="/me/support/chat" role="menuitem" data-testid="inbox-plus-support"><b>{{ t('ix.go_support') }}</b></router-link>
        </div>
      </div>
      <label v-if="sect !== 'strangers'" class="ib-search">
        <svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"><circle cx="11" cy="11" r="6" /><path d="M20 20l-4.5-4.5" /></svg>
        <input v-model="find" type="search" maxlength="40" :placeholder="t(sect === 'contacts' ? 'ix.find_people' : sect === 'groups' ? 'ix.find_groups' : 'ix.search')" data-testid="inbox-search" />
      </label>

    <div v-if="sect === 'chats'" class="ib-tools">
      <div v-if="needle || ftype" class="ib-chips" data-testid="find-types">
        <button v-for="f in FIND_TYPES" :key="f" type="button" class="ib-chip" :class="{ on: ftype === f }" :aria-pressed="ftype === f" :data-type="f" data-testid="find-type" @click="ftype = ftype === f ? '' : f">
          {{ t('ix.find_t_' + f) }}</button>
      </div>
      <div v-else class="ib-chips" role="tablist">
        <button v-for="f in chips" :key="f" type="button" role="tab" class="ib-chip" :class="{ on: filter === f }" :aria-selected="filter === f" :data-filter="f" data-testid="inbox-filter" @click="filter = f">
          {{ t('ix.f_' + f) }}<i v-if="chipNum(f)" :class="{ g: f !== 'unread' }">{{ num(chipNum(f)) }}</i></button>
      </div>
    </div>
    </header>

    <div v-if="!outbox.online" class="ib-offline" role="status" data-testid="inbox-offline">{{ t('ix.offline') }}</div>
    <div v-else-if="error" class="banner bad ib-err">{{ error }}</div>
    <router-link v-if="sect === 'chats' && !archived && (box?.telegram === 'bad_token' || box?.telegram === 'stopped')" to="/me/telegram" class="ib-tele" role="status" data-testid="inbox-telegram-bad">{{ t(box.telegram === 'stopped' ? 'tele.stopped_bar' : 'tele.bad_bar') }}<span aria-hidden="true">›</span></router-link>
    <InstallBar v-if="me.profile && !archived && !needle && sect === 'chats'" />

    <main v-if="sect !== 'chats' && ready" class="ib-list">
      <ContactList v-if="sect === 'contacts'" :q="qp" @say="say" @groups="go('groups')" />
      <GroupList v-else-if="sect === 'groups'" :q="qg" :beat="box" />
      <StrangerList v-else ref="people" :beat="box?.strangers" @n="n => { waiting = n }" />
    </main>
    <main v-else class="ib-list" data-testid="chats">
      <!-- who wrote and is no contact: grey, never counted in the red number (docs/CONTACTS_DESIGN.md §6) -->
      <button v-if="!archived && !needle && !ftype && filter === 'all' && box?.strangers?.n" type="button" class="ib-arch ib-strangers" data-testid="inbox-strangers" data-help="ib-strangers" :data-new="box.strangers.new" @click="go('strangers')">
        <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><circle cx="10" cy="8" r="3.500" /><path d="M3.500 19.500c.8-3.400 3.300-5.200 6.500-5.200 1.600 0 3 .4 4.100 1.200" /><path d="M16.300 15.300a1.900 1.900 0 1 1 2.700 1.700c-.6.300-.8.600-.8 1.200M18.200 20.500v.1" /></svg>
        <span class="w"><b>{{ t('ix.strangers') }}</b><small>{{ box.strangers.n > 2 ? t('ix.s_who', { names: box.strangers.names.join('、'), n: box.strangers.n }) : box.strangers.names.join('、') }}</small></span>
        <i v-if="box.strangers.new" class="badge grey" data-testid="inbox-strangers-new">{{ num(box.strangers.new) }}</i>
      </button>
      <router-link v-if="!archived && !needle && archivedCount" to="/messages?view=archived" class="ib-arch" data-testid="inbox-archived">
        <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="4" width="18" height="5" rx="1" /><path d="M5 9v10h14V9M10 13h4" /></svg>
        <span>{{ t('ix.archived') }}</span>
        <span class="n" :class="{ hot: box?.archived_unread }">{{ box?.archived_unread ? num(box.archived_unread) : archivedCount }}</span>
      </router-link>
      <p v-if="archived && !needle" class="ib-note">{{ t('ix.archived_note') }}</p>

      <div v-if="clip.now && !archived && !needle && !ftype" class="ib-clip" data-testid="clip-bar">
        <div class="row between"><b>{{ t('cc.bar') }}</b><button type="button" class="ib-x" :aria-label="t('close')" data-testid="clip-bar-x" @click="closeClip">×</button></div>
        <CardMessage :refs="[clip.now.card]" :views="clipViews" viewer="customer" :mine="false" small />
        <span class="small muted">{{ t(targets.length ? 'cc.pick_chat' : 'cc.no_chat') }}</span>
        <div v-for="s in newStores()" :key="s.slug" class="row between ib-newrow" data-testid="clip-new-store">
          <span>{{ t('cc.new_store', { store: s.name ?? '' }) }}</span>
          <button type="button" class="ib-paste" data-testid="clip-paste" :data-slug="s.slug" @click="paste(s.slug ?? '')">{{ t('cc.paste') }}</button>
        </div>
      </div>

      <button v-if="filter === 'unread' && !needle && !ftype && shown.length" type="button" class="ib-readall" data-testid="inbox-read-all" @click="readAll">
        <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M1.5 12.5l5 5L17 7M10 16l1.5 1.5L22 7" /></svg>{{ t('rcp.read_all') }}</button>
      <p v-if="needle && !ftype && shown.length" class="ib-sec" data-testid="find-chats">{{ t('ix.find_chats') }}</p>
      <div v-for="r in (ftype ? [] : shown)" :key="keyOf(r)" class="ib-sw" :class="{ live: drag?.key === keyOf(r) }">
        <div class="ib-acts left" :style="{ width: RIGHT_W + 'px' }">
          <button type="button" class="act-read" data-testid="swipe-read" @click="toggleRead(r)">
            <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M12 4.5c4.7 0 8.5 3.1 8.5 7s-3.8 7-8.5 7c-1 0-2-.15-2.9-.4L5 20l.9-3.3C4.4 15.4 3.5 13.6 3.5 11.5c0-3.9 3.8-7 8.5-7z" /><path v-if="isUnread(r)" d="m8.5 11.5 2.3 2.3 4.7-4.6" /><circle v-else cx="12" cy="11.5" r="2" fill="currentColor" /></svg>
            {{ t(isUnread(r) ? 'ix.read' : 'ix.unread') }}</button>
        </div>
        <div class="ib-acts right" :style="{ width: LEFT_W + 'px' }">
          <button type="button" class="act-pin" data-testid="swipe-pin" @click="act(r, { pin: !r.pinned })">
            <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M9 3h6l-1 6 4 3v2h-5v7l-1 1-1-1v-7H6v-2l4-3z" /></svg>
            {{ t(r.pinned ? 'ix.unpin' : 'ix.pin') }}</button>
          <button type="button" class="act-mute" data-testid="swipe-mute" @click="mute(r)">
            <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M6 16V11a6 6 0 0 1 9.5-4.9M18 11v5l2 2H8" /><path d="M10 20a2 2 0 0 0 4 0" /><path v-if="!r.muted" d="M3 3l18 18" /></svg>
            {{ t(r.muted ? 'ix.unmute' : 'ix.mute') }}</button>
          <button v-if="canArchive(r)" type="button" class="act-arch" data-testid="swipe-archive" @click="act(r, { archive: !r.archived })">
            <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="4" width="18" height="5" rx="1" /><path d="M5 9v10h14V9M10 13h4" /></svg>
            {{ t(r.archived ? 'ix.unarchive' : 'ix.archive') }}</button>
          <button v-else type="button" class="act-more" @click="openSheet(r)">
            <svg viewBox="0 0 24 24" width="20" height="20" fill="currentColor"><circle cx="5" cy="12" r="1.8" /><circle cx="12" cy="12" r="1.8" /><circle cx="19" cy="12" r="1.8" /></svg>
            {{ t('ix.more') }}</button>
        </div>
        <a :href="rowLink(r)" class="ib-row" :class="['k-' + r.kind, { pin: r.pinned, muted: r.muted, red: r.red, on: !!openPath && openPath === rowLink(r) }]" :style="{ transform: x(r) ? `translateX(${x(r)}px)` : '' }"
          :data-testid="TID[r.kind]" :data-kind="r.kind" :data-id="convId(r)" :data-slug="r.store?.slug" :data-side="r.deal?.side" :data-pinned="r.pinned" :data-muted="r.muted" :data-archived="r.archived"
          @click="open($event, r)" @contextmenu.prevent="openSheet(r)" @pointerdown="down($event, r)" @pointermove="move" @pointerup="up" @pointercancel="up">
          <span class="ava" :class="['a-' + r.kind, { 'a-own': r.group?.kind === 'own' }]" :style="r.kind === 'store' && r.face?.color && !r.face.logo ? { background: r.face.color } : undefined">
            <template v-if="r.kind === 'store'"><img v-small="60" v-if="pic(r.face?.logo)" :src="r.face!.logo" alt="" @error="noPic(r.face!.logo)" /><template v-else>{{ initial(rowName(r)) }}</template></template>
            <template v-else-if="r.kind === 'support'">{{ t('sp.ava') }}<i class="sh" aria-hidden="true"><svg viewBox="0 0 24 24" width="10" height="10" fill="currentColor"><path d="M12 2 4 5v6c0 5 3.4 9.4 8 11 4.6-1.6 8-6 8-11V5z" /></svg></i></template>
            <svg v-else-if="r.kind === 'rider'" viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="6" cy="17" r="3" /><circle cx="18" cy="17" r="3" /><path d="M6 17l3.5-7h5l3.5 7M9.5 10L8 7H5.5M14.5 10l1-3H18" /></svg>
            <GroupAva v-else-if="r.kind === 'group' && r.group?.kind === 'own'" :name="r.group.name" :avatar="r.group.avatar" :faces="r.group.faces" :size="48" />
            <template v-else-if="r.kind === 'group'"><img v-small="60" v-if="pic(r.group?.brand.logo)" :src="r.group!.brand.logo" alt="" @error="noPic(r.group!.brand.logo)" /><template v-else>{{ initial(r.group?.brand.name ?? '') }}</template><i class="q">{{ t('grp.mark') }}</i></template>
            <template v-else-if="r.kind === 'deal'"><img v-small="60" v-if="(r.deal?.house ?? r.deal?.listing)?.cover" :src="(r.deal!.house ?? r.deal!.listing).cover!.url" alt="" /><template v-else>{{ initial(rowName(r)) }}</template></template>
            <template v-else-if="r.kind === 'dm'"><img v-if="r.dm && avatarOf(r.dm.other)" :src="avatarOf(r.dm.other)" alt="" /><template v-else>{{ initial(rowName(r)) }}</template></template>
            <template v-else-if="r.kind === 'yp'"><img v-if="r.yp && avatarOf(r.yp.other)" :src="avatarOf(r.yp.other)" alt="" /><template v-else>{{ initial(rowName(r)) }}</template></template>
            <template v-else-if="r.kind === 'ops'"><img v-if="r.ops && avatarOf(r.ops.other)" :src="avatarOf(r.ops.other)" alt="" /><template v-else>{{ initial(rowName(r)) }}</template></template>
            <TgBadge v-else-if="r.kind === 'telegram'" :name="rowName(r)" :size="48" />
            <svg v-else-if="r.kind === 'notices'" viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M6 16V11a6 6 0 0 1 12 0v5l2 2H4z" /><path d="M10 20a2 2 0 0 0 4 0" /></svg>
            <template v-else>{{ initial(rowName(r)) }}</template>
            <i v-if="r.presence?.online" class="ix-on" data-testid="inbox-online" aria-hidden="true"></i>
          </span>
          <span class="mid">
            <span class="nm"><b>{{ rowName(r) }}</b><OfficialBadge v-if="r.official" /><MerchantBadge v-else-if="merchantRow(r)" /><OpsBadge v-else-if="r.ops" :tag="r.ops.other.ops" /></span>
            <span v-if="typingIn(convKey(r))" class="last ix-typing" data-testid="inbox-typing">{{ typingText(typingIn(convKey(r))) }}</span>
            <span v-else-if="draftOf(convKey(r))" class="last" data-testid="inbox-draft"><em class="at">{{ t('ix.draft') }}</em> {{ draftOf(convKey(r)) }}</span>
            <span v-else class="last"><span v-if="rowMine(r)" class="tick" :class="rowMine(r)" :aria-label="rowMine(r)">
                <svg v-if="rowMine(r) === 'read'" viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M1.5 12.5l5 5L17 7M10 16l1.5 1.5L22 7" /></svg>
                <svg v-else viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12.5l5 5L20 7" /></svg></span><em v-if="r.group?.alert" class="at" data-testid="group-row-alert">{{ t('grp.alert.' + r.group.alert) }}</em><em v-else-if="r.group?.requests" class="at" data-testid="group-row-requests">{{ t('ug.row_requests', { n: r.group.requests }) }}</em><em v-else-if="r.group?.new_notice" class="at">{{ t('grp.notice_new') }}</em>{{ rowLast(r) }}</span>
            <span v-if="rowTag(r)" class="tg"><em v-if="tagLabel(r)" :class="'t-' + r.kind">{{ tagLabel(r) }}</em><em v-else-if="rowTag(r)!.tone === 'promo'" class="t-promo" data-testid="chat-row-promo">{{ rowTag(r)!.text }}</em><em v-else :class="'t-' + rowTag(r)!.tone">{{ rowTag(r)!.text }}</em><template v-if="tagLabel(r)">{{ rowTag(r)!.text }}</template></span>
          </span>
          <span class="side">
            <button v-if="pasteTo(r)" type="button" class="ib-paste" data-testid="clip-paste" :data-slug="pasteTo(r)" @click.prevent.stop="paste(pasteTo(r))">{{ t('cc.paste') }}</button>
            <span v-else class="tm" :class="{ hot: r.red }">{{ when(r.at) }}</span>
            <span class="icons">
              <span v-if="r.group?.alert" class="badge at" :class="{ mark: r.group.alert !== 'at' }" data-testid="group-row-at">{{ r.group.alert === 'at' ? '@' : '' }}</span>
              <svg v-if="r.muted" class="ic-mute" :aria-label="t('ix.muted')" viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M6 16V11a6 6 0 0 1 9.5-4.9M18 11v5l2 2H8" /><path d="M10 20a2 2 0 0 0 4 0M3 3l18 18" /></svg>
              <svg v-if="r.pinned" class="ic-pin" :aria-label="t('ix.pinned')" viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M9 3h6l-1 6 4 3v2h-5v7l-1 1-1-1v-7H6v-2l4-3z" /></svg>
              <!-- a group's messages are counted in grey; what is for the customer is the red mark beside -->
              <span v-if="r.unread" class="badge" :class="{ grey: !r.red || (r.kind === 'group' && r.group?.kind !== 'own') }" :data-testid="UNREAD_TID[r.kind]">{{ num(r.unread) }}</span>
              <span v-else-if="r.marked" class="badge mark" data-testid="row-marked"></span>
            </span>
          </span>
          <button type="button" class="ib-more" :aria-label="t('ix.more')" :title="t('ix.more')" data-testid="row-more" @click.prevent.stop="openSheet(r)">
            <svg viewBox="0 0 24 24" width="18" height="18" fill="currentColor"><circle cx="5" cy="12" r="1.8" /><circle cx="12" cy="12" r="1.8" /><circle cx="19" cy="12" r="1.8" /></svg></button>
        </a>
      </div>

      <template v-if="hits && (needle || ftype)">
        <p v-if="hitRows.length" class="ib-sec" data-testid="find-msgs">{{ t('ix.find_msgs', { n: hitRows.length }) }}</p>
        <a v-for="x in hitRows" :key="x.h.kind + convId(x.h) + ':' + x.h.msg" :href="hitLink(x)" class="ib-row ib-hit" :class="'k-' + x.r.kind" data-testid="inbox-hit"
          :data-kind="x.h.kind" :data-id="x.h.id" :data-msg="x.h.msg" @click="openHit($event, x)">
          <span class="ava" :class="'a-' + x.r.kind" :style="x.r.kind === 'store' && x.r.face?.color && !x.r.face.logo ? { background: x.r.face.color } : undefined">
            <img v-small="60" v-if="x.r.kind === 'store' && x.r.face?.logo" :src="x.r.face.logo" alt="" />
            <template v-else-if="x.r.kind === 'support'">{{ t('sp.ava') }}</template>
            <TgBadge v-else-if="x.r.kind === 'telegram'" :name="rowName(x.r)" :size="48" />
            <template v-else>{{ initial(rowName(x.r)) }}</template>
          </span>
          <span class="mid">
            <span class="nm"><b>{{ rowName(x.r) }}</b><OfficialBadge v-if="x.r.official" /><MerchantBadge v-else-if="merchantRow(x.r)" /></span>
            <span class="last"><img v-if="x.h.url && x.h.what === 'image'" class="th" v-small="60" :src="x.h.url" alt="" loading="lazy" />
              <template v-if="x.h.text && needle"><span v-if="x.h.mine">{{ t('ix.me') }}: </span>{{ snip(x.h).pre }}<mark class="ix-hit">{{ snip(x.h).hit }}</mark>{{ snip(x.h).post }}</template>
              <template v-else-if="x.h.text">{{ snip(x.h).pre }}</template>
              <template v-else>{{ hitWhat(x.h) }}</template></span>
          </span>
          <span class="side"><span class="tm">{{ when(x.h.at) }}</span></span>
        </a>
        <div v-if="!finding && !hitRows.length && (ftype || !shown.length)" class="ib-empty" data-testid="find-none">{{ t('ix.find_none') }}</div>
        <p v-if="!finding && partial && needle" class="ib-keep" data-testid="find-partial">{{ t('ix.find_partial') }}</p>
      </template>
      <div v-if="box && !shown.length && !fewChats && !(archivedCount && !archived && !needle && filter === 'all') && !(needle || ftype)" class="ib-empty" data-testid="chats-empty">
        {{ needle || filter !== 'all' ? t('ix.none_filter') : archived ? t('ix.none_archived') : t('ix.none') }}</div>
      <p v-if="shown.length && !archived" class="ib-keep">
        <svg viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><rect x="5" y="11" width="14" height="9" rx="2" /><path d="M8 11V8a4 4 0 0 1 8 0v3" /></svg>{{ t('ch.keep') }}</p>
      <!-- few chats yet (a new customer): how a chat starts, and two ways on -->
      <div v-if="fewChats" class="ib-start" data-testid="inbox-start">
        <svg viewBox="0 0 120 84" width="120" height="84" aria-hidden="true"><ellipse cx="60" cy="78" rx="44" ry="5" fill="#efdcc0" /><rect x="14" y="10" width="62" height="40" rx="14" fill="#a02c20" /><path d="M26 50l-6 12 16-12z" fill="#a02c20" /><circle cx="34" cy="30" r="3.5" fill="#f4cf73" /><circle cx="45" cy="30" r="3.5" fill="#f4cf73" /><circle cx="56" cy="30" r="3.5" fill="#f4cf73" /><rect x="58" y="34" width="50" height="32" rx="12" fill="#fbe7b3" /><path d="M98 66l6 10-14-10z" fill="#fbe7b3" /><path d="M70 50h26" stroke="#c9962b" stroke-width="3" stroke-linecap="round" /></svg>
        <b>{{ t('ix.start_t') }}</b>
        <p>{{ t('ix.start_s') }}</p>
        <div class="ib-quick">
          <router-link to="/" data-testid="inbox-start-home"><span class="qi home"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linejoin="round"><path d="M4 11 12 4l8 7v9h-5v-6H9v6H4z" /></svg></span>
            <span><b>{{ t('ix.go_home') }}</b><small>{{ t('ix.go_home_s') }}</small></span></router-link>
          <router-link to="/me/support/chat" data-testid="inbox-start-support"><span class="qi sup"><svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M12 4.5c4.7 0 8.5 3.1 8.5 7s-3.8 7-8.5 7c-1 0-2-.15-2.9-.4L5 20l.9-3.3C4.4 15.4 3.5 13.6 3.5 11.5c0-3.9 3.8-7 8.5-7z" /></svg></span>
            <span><b>{{ t('ix.go_support') }}</b><small>{{ t('ix.go_support_s') }}</small></span></router-link>
        </div>
      </div>
    </main>
   </CustomerFrame>
    <CustomerTabs active="messages" />

    <div v-if="sheet" class="ib-mask" @click.self="sheet = null">
      <div class="ib-sheet" role="dialog" :aria-label="rowName(sheet)" data-testid="inbox-sheet">
        <b class="ib-sheet-t">{{ rowName(sheet) }}<OfficialBadge v-if="sheet.official" /><MerchantBadge v-else-if="merchantRow(sheet)" /></b>
        <template v-if="muting">
          <span class="ib-sheet-h">{{ t('ix.mute_hint') }}</span>
          <button v-for="m in (['8h', '1w', 'always'] as const)" :key="m" type="button" :data-mute="m" data-testid="sheet-mute-for" @click="act(sheet!, { mute: m })">{{ t('ix.mute_' + m) }}</button>
        </template>
        <template v-else>
          <button type="button" data-testid="sheet-pin" @click="act(sheet!, { pin: !sheet!.pinned })">{{ t(sheet.pinned ? 'ix.unpin' : 'ix.pin') }}</button>
          <button type="button" data-testid="sheet-mute" @click="mute(sheet!)">{{ t(sheet.muted ? 'ix.unmute' : 'ix.mute') }}</button>
          <button v-if="canArchive(sheet)" type="button" data-testid="sheet-archive" @click="act(sheet!, { archive: !sheet!.archived })">{{ t(sheet.archived ? 'ix.unarchive' : 'ix.archive') }}</button>
          <button type="button" data-testid="sheet-read" @click="toggleRead(sheet!)">{{ t(isUnread(sheet) ? 'ix.read' : 'ix.unread') }}</button>
          <button v-if="canDelete(sheet)" type="button" class="bad" data-testid="sheet-delete" @click="remove(sheet!)">{{ t('ix.delete') }}</button>
        </template>
        <button type="button" class="cancel" @click="sheet = null">{{ t('cancel') }}</button>
      </div>
    </div>
    <div v-if="tip" class="me-toast" role="status" data-testid="inbox-tip">{{ tip }}</div>
  </div>
</template>

<style scoped>
.ib-readall { display: flex; align-items: center; gap: 8px; width: 100%; padding: 11px 16px; border: 0; border-bottom: 1px solid #f0e4d2; background: #fffaf1; color: #8a5a12; font: inherit; font-size: 14px; font-weight: 600; cursor: pointer; text-align: start; }
.ibx { font-size: 14px; min-height: 100vh; background: var(--bg); padding-bottom: calc(var(--tabbar-h) + env(safe-area-inset-bottom) + 16px); }
.ib-head { display: flow-root; position: sticky; top: 0; z-index: 12; background: var(--red-bg); color: #fff6e3; }
.ib-bar { display: flex; align-items: center; gap: 8px; min-height: 52px; padding: 4px 12px 2px 16px; }
.ib-bar h1 { flex: 1; min-width: 0; margin: 0; font-size: 20px; font-weight: 700; letter-spacing: .5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
/* the lists under the messages: chats, contacts, groups */
.ib-tabs { flex: 1; min-width: 0; display: flex; gap: 18px; align-items: flex-end; overflow-x: auto; scrollbar-width: none; }
.ib-tabs::-webkit-scrollbar { display: none; }
.ib-tabs button { position: relative; flex: none; border: 0; background: none; padding: 6px 0 7px; color: inherit; opacity: .8; font: inherit; font-size: 17px; line-height: 26px; white-space: nowrap; cursor: pointer; }
.ib-tabs button.on { font-size: 20px; font-weight: 700; opacity: 1; }
.ib-tabs button.on::after { content: ""; position: absolute; inset-inline: 12%; bottom: 2px; height: 3px; border-radius: 2px; background: var(--gold); }
/* the longer words of the other languages */
:lang(zh) .ib-tabs, :lang(ja) .ib-tabs { letter-spacing: .5px; }
.ib-tabs:not(:lang(zh)):not(:lang(ja)) { gap: 14px; }
.ib-tabs:not(:lang(zh)):not(:lang(ja)) button { font-size: 15px; }
.ib-tabs:not(:lang(zh)):not(:lang(ja)) button.on { font-size: 17px; }
@media (max-width: 374px) {
  .ib-tabs:not(:lang(zh)):not(:lang(ja)) { gap: 11px; }
  .ib-tabs:not(:lang(zh)):not(:lang(ja)) button { font-size: 14px; }
  .ib-tabs:not(:lang(zh)):not(:lang(ja)) button.on { font-size: 16px; }
}
.ib-all { flex: none; border: 0; background: none; color: inherit; opacity: .9; font: inherit; font-size: 14px; padding: 8px 0; cursor: pointer; }
.ib-back { border: 0; background: none; color: inherit; padding: 6px; margin-inline-start: -10px; display: flex; cursor: pointer; border-radius: 50%; }
.ib-ic { width: 36px; height: 36px; border-radius: 50%; background: rgba(255, 246, 227, .16); color: inherit; display: grid; place-items: center; flex: none; }
/* the search in the red head, the filters under it on the page's cream */
.ib-search { display: flex; align-items: center; gap: 8px; margin: 2px 14px 12px; height: 38px; background: rgba(255, 250, 242, .95); border: 1px solid transparent; border-radius: 19px; padding: 0 14px; color: #a8968a; }
.ib-search:focus-within { color: var(--ink); background: #fff; }
.ib-search input { flex: 1; min-width: 0; width: auto; border: 0; background: none; padding: 0; height: 36px; font-size: 14px; color: var(--ink); outline: none; box-shadow: none; }
.ib-search input::placeholder { color: #a8968a; }
.ib-tools { background: var(--bg); color: var(--ink); border-bottom: 1px solid var(--line); }
.ib-sec { margin: 0; padding: 10px 16px 6px; font-size: 12px; color: var(--muted); background: #f7f0e6; }
.ib-hit .last .th { width: 34px; height: 34px; object-fit: cover; border-radius: 6px; vertical-align: middle; margin-inline-end: 6px; }
.ib-chips { display: flex; gap: 20px; height: 42px; align-items: stretch; padding: 0 16px; overflow-x: auto; scrollbar-width: none; }
.ib-chips::-webkit-scrollbar { display: none; }
.ib-chip { position: relative; flex: none; display: inline-flex; align-items: center; gap: 3px; border: 0; border-radius: 0; padding: 0; min-height: 0; font-size: 14.5px; white-space: nowrap; background: none; color: #7b6657; cursor: pointer; }
.ib-chip.on { color: var(--red); font-weight: 700; }
.ib-chip.on::after { content: ""; position: absolute; inset-inline: 0; bottom: 0; height: 2.5px; border-radius: 2px; background: var(--red); }
.ib-chip i { font-style: normal; font-size: 10.5px; font-weight: 700; min-width: 16px; height: 16px; line-height: 16px; padding: 0 4px; border-radius: 8px; text-align: center; background: #e03131; color: #fff; }
.ib-chip i.g { background: #cbbfb0; }
.ib-err { margin: 10px 12px 8px; }
.ib-offline { margin: 10px 12px 8px; padding: 8px 12px; border-radius: 10px; background: #fff3c4; color: #6b4e00; font-size: 12.5px; text-align: center; }
.ib-list { background: var(--paper); }
.ib-arch { display: flex; gap: 14px; align-items: center; padding: 11px 16px 11px 28px; border-bottom: 1px solid #f0e6d7; color: #5b4638; font-size: 14px; font-weight: 500; }
.ib-arch .n { margin-inline-start: auto; color: var(--muted); font-size: 13px; }
.ib-arch .n.hot { color: var(--red); font-weight: 700; }
.ib-strangers { width: 100%; border-width: 0 0 1px; border-style: solid; background: none; font: inherit; font-size: 14px; text-align: start; cursor: pointer; }
.ib-strangers:hover { background: #fbf1e3; }
.ib-strangers .w { flex: 1; min-width: 0; display: flex; gap: 8px; align-items: baseline; }
.ib-strangers b { flex: none; font-weight: 500; }
.ib-strangers small { min-width: 0; font-size: 12.5px; font-weight: 400; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ib-strangers .badge { flex: none; }
.ib-note { margin: 0; padding: 10px 16px; font-size: 12px; color: var(--muted); line-height: 1.6; border-bottom: 1px solid var(--line); background: #fdf6ea; }
.ib-clip { display: grid; gap: 8px; margin: 10px 12px; padding: 10px 12px; border: 1px dashed #d9b25f; border-radius: 12px; background: #fff; }
.ib-clip b { font-size: 14px; }
.ib-x { border: 0; background: none; font-size: 20px; line-height: 1; color: var(--muted); cursor: pointer; padding: 0 4px; }
.ib-newrow { gap: 8px; font-size: 13px; padding-top: 6px; border-top: 1px solid var(--line); }
.ib-paste { flex: none; border: 1px solid var(--red); background: #fff; color: var(--red); border-radius: 999px; padding: 2px 12px; font-size: 12px; font-weight: 600; cursor: pointer; }

/* one conversation; the swipe slides it over the actions underneath */
.ib-sw { position: relative; overflow: hidden; }
/* the line between two rows starts after the picture */
.ib-sw::after { content: ""; position: absolute; z-index: 2; inset-inline-start: 74px; inset-inline-end: 0; bottom: 0; height: 1px; background: #f0e6d7; pointer-events: none; }
.ib-acts { position: absolute; top: 0; bottom: 0; display: flex; }
.ib-acts.left { inset-inline-start: 0; }
.ib-acts.right { inset-inline-end: 0; }
.ib-acts button { flex: 1; border: 0; color: #fff; font-size: 12px; display: grid; place-items: center; align-content: center; gap: 3px; cursor: pointer; padding: 0 2px; }
.act-pin { background: #b98a2f; } .act-mute { background: #6b7280; } .act-arch { background: #3b6ea8; } .act-read { background: #2f9e44; } .act-more { background: #8a7a6a; }
.ib-row { position: relative; z-index: 1; display: flex; gap: 12px; align-items: center; padding: 11px 14px; background: var(--paper); color: var(--ink);
  transition: transform .18s ease; touch-action: pan-y; -webkit-touch-callout: none; user-select: none; -webkit-user-select: none; }
.ib-sw.live .ib-row { transition: none; }
.ib-row.pin { background: #fdf4e4; }
.ib-row:hover { background: #fbf1e3; }
.ib-row.pin:hover { background: #f9ebd3; }
.ava { width: 48px; height: 48px; border-radius: 50%; display: grid; place-items: center; flex: none; position: relative; background: var(--red); color: #fff6e3; font-size: 18px; font-weight: 700; }
.ava img { width: 100%; height: 100%; border-radius: 50%; object-fit: cover; }
.ava.a-store { background: var(--gold); color: var(--red); }
.ava.a-support { background: radial-gradient(circle at 35% 30%, #b83a2b, #8f251b); color: var(--gold); box-shadow: inset 0 0 0 2px var(--gold); }
.ava .sh { position: absolute; inset-inline-end: -2px; bottom: -2px; width: 18px; height: 18px; border-radius: 50%; background: var(--gold); color: var(--red-deep); display: grid; place-items: center; border: 2px solid var(--paper); font-style: normal; }
.ava.a-own { background: none; border-radius: 12px; }
.ava.a-telegram { background: none; }
.ib-tele { display: flex; gap: 10px; align-items: center; justify-content: space-between; padding: 10px 16px; background: #fff3c4; color: #6b4e00; font-size: 13px; line-height: 1.5; text-decoration: none; border-bottom: 1px solid #ecd98f; }
.ib-plus { border: 0; cursor: pointer; }
.ib-plus-mask { position: fixed; inset: 0; z-index: 40; }
.ib-plus-menu { position: absolute; top: 50px; inset-inline-end: 12px; min-width: 200px; background: #2f1d16; color: #fff6e3; border-radius: 12px; padding: 6px; display: grid; box-shadow: 0 10px 28px rgba(40, 20, 10, .35); }
.ib-plus-menu a { display: grid; gap: 1px; padding: 10px 12px; border-radius: 8px; color: inherit; text-decoration: none; font-size: 15px; }
.ib-plus-menu a:hover { background: rgba(255, 255, 255, .1); }
.ib-plus-menu b { font-weight: 500; } .ib-plus-menu small { font-size: 12px; opacity: .7; }
.ava.a-rider { background: #2f7d4f; color: #fff; }
.ava.a-notices { background: var(--gold-soft); color: var(--red); }
.ava.a-deal { background: linear-gradient(135deg, #d7c6b0, #9f8a72); }
.ava.a-job, .ava.a-hiring { background: #5b6b8a; }
.ava.a-dm { background: #3e8f73; }
.ava.a-yp { background: #8a6d4f; }
.ava .q { position: absolute; inset-inline-end: -4px; bottom: -3px; background: var(--gold); color: var(--red); font-size: 9px; line-height: 14px; padding: 0 3px; border-radius: 4px; border: 1.5px solid var(--paper); font-style: normal; }
.mid { flex: 1; min-width: 0; display: grid; gap: 1px; }
.nm { display: flex; gap: 6px; align-items: center; min-width: 0; font-size: 15.5px; }
.nm b { font-weight: 700; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; }
.last { color: var(--muted); font-size: 13.5px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; display: block; min-width: 0; }
.last .tick { display: inline-flex; vertical-align: -3px; margin-inline-end: 3px; color: #c9962b; }
.last .tick.sent { color: #b3a393; }
.last .at { font-style: normal; color: #b42318; margin-inline-end: 3px; }
.tg { font-size: 11.5px; color: #8a6d4f; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; }
.tg em { font-style: normal; background: #f6e6c8; color: #8a5a00; border-radius: 4px; padding: 0 5px; margin-inline-end: 4px; }
.tg em.t-rider { background: #e3f1ea; color: #0f5132; }
.tg em.t-telegram { background: #e1f1fa; color: #14618c; }
.tg em.t-promo { background: #fdecea; color: #b42318; }
.tg em.t-deal, .tg em.t-job, .tg em.t-hiring { background: #eceef1; color: #6b7280; }
.side { display: grid; justify-items: end; gap: 4px; flex: none; align-self: stretch; align-content: center; }
.tm { font-size: 12px; color: #a8968a; white-space: nowrap; }
.tm.hot { color: var(--red); font-weight: 700; }
.icons { display: flex; gap: 4px; color: #b3a393; align-items: center; min-height: 20px; }
.badge { display: inline-grid; place-items: center; min-width: 19px; height: 19px; padding: 0 5px; border-radius: 10px; background: #e03131; color: #fff; font-size: 11.5px; font-weight: 700; font-style: normal; }
.badge.grey { background: #cdbfae; }
.badge.mark { min-width: 12px; width: 12px; height: 12px; padding: 0; }
.ib-more { display: none; position: absolute; inset-inline-end: 8px; top: 50%; transform: translateY(-50%); width: 30px; height: 30px; border-radius: 50%; border: 1px solid var(--line); background: #fff; color: var(--muted); cursor: pointer; place-items: center; }
@media (hover: hover) and (pointer: fine) {
  .ib-row:hover .ib-more, .ib-more:focus-visible { display: grid; }
  .ib-row:hover .side { visibility: hidden; }
}
.ib-empty { text-align: center; color: var(--muted); padding: 56px 24px; font-size: 13px; line-height: 1.7; }
.ib-keep { display: flex; align-items: center; justify-content: center; gap: 5px; color: #b3a393; font-size: 12px; margin: 0; padding: 16px 14px 10px; background: var(--bg); }
/* few chats yet: how one starts, and two ways on */
.ib-start { display: grid; justify-items: center; text-align: center; gap: 6px; padding: 8px 14px 18px; background: var(--bg); color: var(--muted); font-size: 13px; line-height: 1.6; }
.ib-start > b { font-size: 16px; color: var(--ink); }
.ib-start p { margin: 0; max-width: 300px; }
.ib-quick { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; width: 100%; max-width: 420px; margin-top: 8px; text-align: start; }
.ib-quick a { display: flex; align-items: center; gap: 9px; background: #fff; border-radius: 12px; padding: 10px; box-shadow: 0 2px 8px rgba(90, 40, 15, .06); color: var(--ink); text-decoration: none; min-width: 0; }
.ib-quick a > span:last-child { min-width: 0; display: grid; }
.ib-quick b { font-size: 13px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ib-quick small { font-size: 11.5px; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ib-quick .qi { flex: none; width: 32px; height: 32px; border-radius: 10px; display: grid; place-items: center; }
.ib-quick .qi.home { background: var(--gold-soft); color: var(--red); }
.ib-quick .qi.sup { background: var(--red); color: var(--gold); }

/* the long press: a sheet from the bottom */
.ib-mask { position: fixed; inset: 0; z-index: 60; background: rgba(40, 20, 10, .42); display: flex; align-items: flex-end; justify-content: center; }
.ib-sheet { width: 100%; max-width: 520px; background: var(--paper); border-radius: 16px 16px 0 0; padding: 8px 0 calc(8px + env(safe-area-inset-bottom)); display: grid; }
.ib-sheet-t { display: flex; gap: 6px; align-items: center; justify-content: center; padding: 10px 16px 8px; font-size: 15px; color: var(--ink); border-bottom: 1px solid var(--line); }
.ib-sheet-h { padding: 8px 20px 4px; font-size: 12px; color: var(--muted); text-align: center; }
.ib-sheet button { border: 0; background: none; padding: 13px 20px; font-size: 15px; color: var(--ink); cursor: pointer; border-bottom: 1px solid var(--line); }
.ib-sheet button:hover { background: #fbf1e3; }
.ib-sheet button.bad { color: #b42318; }
.ib-sheet button.cancel { border-bottom: 0; border-top: 6px solid var(--bg); color: var(--muted); }

/* an iPad or a computer: the red bar above is CustomerNav; the list is a card */
@media (min-width: 768px) {
  .ibx.phone { max-width: none; padding-bottom: 40px; }
  .ib-head { position: static; background: none; color: var(--ink); }
  .ib-bar { padding: 0 0 4px; min-height: 40px; }
  .ib-bar h1 { font-size: 22px; }
  .ib-ic { background: #fff; border: 1px solid var(--line); color: var(--ink); }
  .ib-search { margin: 6px 0 4px; background: #fff; border-color: var(--line); }
  .ib-search:focus-within { border-color: var(--red); }
  .ib-tools { background: none; margin-bottom: 12px; }
  .ib-chips { padding: 0 2px; }
  .ib-list { border: 0; border-radius: 14px; overflow: hidden; box-shadow: 0 3px 12px rgba(90, 40, 15, .08); }
  .ib-keep, .ib-start { background: var(--paper); }
  .ib-err { margin: 0 0 10px; }
  .ib-mask { align-items: center; }
  .ib-sheet { max-width: 360px; border-radius: 16px; }
}
/* the left half of the messages (MessagesLayout): a plain list, its head kept in view */
.ibx.in-pane { min-height: 0; padding: 0; background: var(--paper); }
.ibx.in-pane .ib-head { position: sticky; top: 0; z-index: 12; background: var(--paper); }
.ibx.in-pane .ib-bar { padding: 12px 14px 2px 18px; min-height: 52px; }
.ibx.in-pane .ib-search { margin: 6px 14px 4px; }
.ibx.in-pane .ib-tools { background: var(--paper); margin-bottom: 0; }
.ibx.in-pane .ib-chips { padding: 0 16px; }
.ibx.in-pane .ib-list { border-radius: 0; box-shadow: none; }
.ibx.in-pane .ib-err { margin: 0 14px 10px; }
.ib-row.on, .ib-row.on:hover { background: #f8e8d2; box-shadow: inset 3px 0 0 var(--red); }
</style>
