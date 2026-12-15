<script setup lang="ts">
// The store's customer groups (docs/CUSTOMER_GROUP_DESIGN.md §9, mockups
// 06, 07 and 10): the groups on the left with what is new, @me and reported;
// the chat in the middle, where staff write under the brand and act on a
// customer's message; the group's settings, its people and what was done on
// the right. On a phone one column at a time.
import QRCode from 'qrcode'
import { computed, nextTick, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { brandById, brandsHere, multiBrand, useBrandPick } from '../../brands'
import { cardKey, lookCards, type CardRef, type CardView } from '../../cards'
import '../../chat'
import { t } from '../../i18n'
import { useLive } from '../../live'
import { can, session } from '../../session'
import { noteSent, seedStickers, type StickerSide, type StickerView } from '../../stickers'
import {
  banMember, clientId, createGroup, deletedLine, deskDelete, deskGroups, deskImagePath, deskLive, deskMessages, deskPerks, deskRead, deskReport, deskSend,
  dissolveGroup, endGroupPerk, forever, groupBans, groupError, groupLastLine, groupLink, groupLog, groupMembers, groupPicture, muteAll, muteMember,
  MUTE_ALL_STEPS, MUTE_STEPS, groupGift, postPollResult, quoteLine, quoteOf, removeMember, resetBrandCode, resetGroupCode, setGroupReceipt, speakLine, unbanMember, updateGroup, whenShort,
  type GroupBan, type GroupDesk, type GroupDeskItem, type GroupLogLine, type GroupMember, type GroupMsg, type GroupSend, type PerkView, type Speak,
} from '../../groups'
import { offerLine, perkLine } from './perkWords'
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
import './deskStrings'
import '../chat/chatpane.css'
import '../chat/deskpage.css'

const route = useRoute(), router = useRouter()
const bid = session.branchId!
const side: StickerSide = { kind: 'store', bid }
const manage = computed(() => can('group.manage'))
const talk = computed(() => can('chat.reply'))
const owner = computed(() => can('owner'))

// ---- the list ----
const desk = ref<GroupDesk | null>(null), error = ref(''), note = ref('')
const filter = ref<'all' | 'at' | 'reports'>('all'), q = ref('')
const { pick: brandPick } = useBrandPick('groups', brandsHere, true)
const selId = computed(() => Number(route.query.g) || 0)
const cur = computed<GroupDeskItem | null>(() => desk.value?.groups.find(g => g.id === selId.value) ?? null)
const shown = computed(() => (desk.value?.groups ?? []).filter(g => (!brandPick.value || g.brand_id === brandPick.value)
  && (filter.value !== 'at' || g.ats > 0) && (filter.value !== 'reports' || g.reports > 0)
  && (!q.value.trim() || g.name.toLowerCase().includes(q.value.trim().toLowerCase()))))
const ats = computed(() => (desk.value?.groups ?? []).reduce((n, g) => n + g.ats, 0))
const reports = computed(() => (desk.value?.groups ?? []).filter(g => g.reports > 0).length)
const brandOf = (g: { brand_id: number }) => brandById(g.brand_id)
const brandName = computed(() => cur.value ? brandOf(cur.value)?.name ?? '' : '')
const brandLogo = computed(() => '')

async function load() {
  desk.value = await deskGroups(bid)
  if (!selId.value && desk.value.groups.length && window.matchMedia('(min-width: 1200px)').matches) pick(desk.value.groups[0])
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
let msgsOf = 0, readSent = 0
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
  if (fresh) { msgs.value = []; more.value = r.more; msgsOf = g.id; readSent = 0 }
  merge(r.messages)
  for (const p of [...pending]) if (msgs.value.some(m => m.client_id === p.m.client_id)) pending.splice(pending.indexOf(p), 1)
  if (stick) toBottom()
  const last = msgs.value.length ? msgs.value[msgs.value.length - 1].seq : 0
  if (last > readSent && document.visibilityState === 'visible') { readSent = last; void deskRead(bid, g.id, last).catch(() => null) }
}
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
  picked.value = 0; answering.value = null; mentions.value = []; draft.value = ''; tab.value = 'info'; infoOpen.value = false
  msgsOf = 0; msgs.value = []; pending.splice(0)
  qr.value = ''; qrFor.value = ''; filledFor.value = 0; members.value = []; log.value = []
  void loadMsgs().catch(e => { note.value = groupError(e) })
  fillEdit(); void loadMembers(); void loadLog()
})

// ---- sending ----
interface Pending { m: GroupMsg; g: number; state: 'sending' | 'failed'; again: () => Promise<GroupMsg> }
const pending = reactive<Pending[]>([])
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
    p.state = 'failed'; note.value = groupError(e)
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
// the pictures they go with (review 5b80f72 F10b-9)
let line: Promise<unknown> = Promise.resolve()
function post(p: Pending) { p.state = 'sending'; line = line.then(() => { if (pending.includes(p)) return deliver(p) }).catch(() => null) }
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
const reporting = ref<GroupMsg | null>(null)
const sendReport = (reason: string, text: string) => deskReport(bid, cur.value!.id, reporting.value!.id, reason, text)
const muteWord = (n: number) => n === -1 ? t('grpd.forever') : n === 1440 ? t('grpd.day1') : n >= 60 ? t('grpd.hours', { n: n / 60 }) : t('grpd.mins', { n })

// ---- mute everyone ----
const allMenu = ref(false)
const allMuted = computed(() => !!cur.value?.muted_until && new Date(cur.value.muted_until) > new Date())
function setMuteAll(n: number) { allMenu.value = false; if (cur.value) void act(() => muteAll(bid, cur.value!.id, n)) }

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
function perkAct(p: PerkView, what: string) {
  if (!manage.value) return
  if (what === 'end' && !window.confirm(t('grpd.pk.end_confirm'))) return
  void act(() => what === 'end' ? endGroupPerk(bid, p.id) : postPollResult(bid, p.id), t(what === 'end' ? 'grpd.pk.ended' : 'grpd.pk.result_sent')).then(() => loadPerks())
}

// ---- the right: settings, people, log ----
const tab = ref<'info' | 'members' | 'perks' | 'log'>('info'), infoOpen = ref(false)
watch(tab, v => { if (v === 'perks') void loadPerks() })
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
// the picture is of the code it was drawn for: another code's button draws
// its own, the same button puts it away (review 5b80f72 F10b-12)
const qr = ref(''), qrFor = ref('')
async function showQr(code: string) {
  if (qr.value && qrFor.value === code) { qr.value = ''; qrFor.value = ''; return }
  const g = selId.value
  const url = await QRCode.toDataURL(groupLink(code), { width: 480, margin: 1 }).catch(() => '')
  if (selId.value !== g) return
  qr.value = url; qrFor.value = url ? code : ''
}
async function copy(code: string) {
  try { await navigator.clipboard.writeText(groupLink(code)); note.value = t('grpd.copied') } catch { note.value = groupLink(code) }
}
function resetCode() { if (cur.value && window.confirm(t('grpd.reset_confirm'))) void act(() => resetGroupCode(bid, cur.value!.id)) }
function resetBrand() { if (cur.value && window.confirm(t('grpd.reset_confirm'))) void act(() => resetBrandCode(bid, cur.value!.brand_id)) }
function dissolve() { if (cur.value && window.confirm(t('grpd.dissolve_confirm', { name: cur.value.name }))) void act(() => dissolveGroup(bid, cur.value!.id)) }
const brandCode = computed(() => cur.value ? desk.value?.brand_codes[String(cur.value.brand_id)] ?? '' : '')

// the brand code's posters, drawn here (§7.1), and the code under receipts (§16)
const posting = ref('')
async function poster(size: PosterSize) {
  const g = cur.value
  if (!g || posting.value) return
  posting.value = size
  try {
    const code = brandCode.value || g.code
    const gift = await groupGift(bid, g.brand_id).catch(() => null)
    const url = await drawPoster({ size, brand: brandById(g.brand_id)?.name ?? g.name, group: g.name, code, link: groupLink(code),
      gift: gift?.on ? couponTitle(gift, gift.currency) : '' })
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
function memberOf(m: GroupMsg) {
  const cid = m.who.customer_id
  if (!cid) return
  tab.value = 'members'; infoOpen.value = true; openMember.value = cid
  if (!members.value.some(x => x.customer_id === cid)) { mq.value = ''; mfilter.value = '' }
}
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
    <div class="ox-head ms-pagehead">
      <div><h1>{{ t('grpd.nav') }}</h1><p class="ox-sub">{{ t('grpd.sub') }}</p></div>
      <div class="ox-acts"><span v-if="ats" class="ox-pill brand">{{ t('grpd.ats', { n: ats }) }}</span></div>
    </div>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div v-if="desk?.country.mode === 'closed'" class="banner warn" data-testid="gd-closed">{{ t('grpd.country_closed') }}</div>
    <div v-else-if="desk?.country.mode === 'staff'" class="banner warn">{{ t('grpd.country_staff') }}</div>
  <div class="msgs gd" :class="{ picked: !!selId, info: !!cur }" data-testid="group-desk">
    <aside class="ms-list">
      <div class="ms-search"><label class="ox-search"><input v-model="q" type="search" :placeholder="t('grpd.search')" data-testid="gd-search" /></label></div>
      <div class="ms-filters ox-chips">
        <button :class="{ on: filter === 'all' }" data-testid="gd-f-all" @click="filter = 'all'">{{ t('grpd.f_all') }}</button>
        <button :class="{ on: filter === 'at', hot: ats > 0 }" data-testid="gd-f-at" @click="filter = 'at'">{{ t('grpd.f_at') }}<template v-if="ats"> {{ ats }}</template></button>
        <button :class="{ on: filter === 'reports' }" data-testid="gd-f-reports" @click="filter = 'reports'">{{ t('grpd.f_reports') }}<template v-if="reports"> {{ reports }}</template></button>
      </div>
      <div v-if="multiBrand()" class="ms-brands"><BrandSeg v-model="brandPick" :brands="brandsHere()" all /></div>
      <div v-if="desk && !desk.groups.length" class="ms-empty" data-testid="gd-none">{{ t('grpd.none') }}</div>
      <div v-else-if="desk && !shown.length" class="ms-empty">{{ t('grpd.none_here') }}</div>
      <button v-for="g in shown" :key="g.id" class="ms-row" :class="{ on: g.id === selId, gone: g.status === 'dissolved' }" data-testid="gd-row" :data-id="g.id" @click="pick(g)">
        <span class="ms-ava gd-ava">{{ [...(brandOf(g)?.name || g.name)][0] }}<b>{{ t('grp.mark') }}</b></span>
        <span class="grow">
          <span class="row between"><b><BrandTag v-if="multiBrand()" :name="brandOf(g)?.name" :color="brandOf(g)?.color" /> {{ g.name }}</b><span class="small muted">{{ g.last_at ? whenShort(g.last_at) : '' }}</span></span>
          <span class="last">{{ groupLastLine(g.last_kind, g.last_text) }}</span>
          <span class="gd-tags">
            <span class="tag">{{ t('grp.members', { n: g.members }) }}</span>
            <span v-if="g.ats" class="tag bad" data-testid="gd-row-ats">{{ t('grpd.ats', { n: g.ats }) }}</span>
            <span v-if="g.unread" class="tag" data-testid="gd-row-unread">{{ t('grpd.unread', { n: g.unread }) }}</span>
            <span v-if="g.reports" class="tag warn">{{ t('grpd.reports', { n: g.reports }) }}</span>
            <span v-if="statusTag(g)" class="tag warn">{{ t(statusTag(g)) }}</span>
            <span v-if="g.is_default && g.status === 'active'" class="tag info">{{ t('grpd.default') }}</span>
          </span>
        </span>
      </button>
      <div v-if="manage" class="gd-new"><button class="btn primary block" :disabled="desk?.country.mode === 'closed'" data-testid="gd-new" @click="startNew">＋ {{ t('grpd.new') }}</button>
        <p v-if="desk" class="ms-shared">{{ t('grpd.limits', { g: desk.limits.max_groups, m: desk.limits.max_members }) }}</p></div>
    </aside>

    <section class="ms-chat">
      <div v-if="!cur" class="ms-pick">{{ t('grpd.pick') }}</div>
      <template v-else>
        <header class="ms-head gd-head">
          <button class="btn link ms-back" data-testid="gd-back" @click="router.replace({ query: {} })">‹ {{ t('back') }}</button>
          <span class="gd-ava big"><img v-if="brandLogo" :src="brandLogo" alt="" /><template v-else>{{ [...(brandName || cur.name)][0] }}</template><b>{{ t('grp.mark') }}</b></span>
          <span class="gd-ttl"><b data-testid="gd-name">{{ cur.name }}</b><i v-if="cur.is_default" class="tag info">{{ t('grpd.default') }}</i>
            <small>{{ t('grpd.head', { n: cur.members, speak: speakLine(cur.speak) }) }} · {{ cur.slow_secs ? t('grpd.slow_n', { n: cur.slow_secs }) : t('grpd.slow_off') }}</small></span>
          <span v-if="cur.status === 'active' && talk" class="ms-acts gd-acts">
            <button class="btn small" data-testid="gd-notice-btn" @click="tab = 'info'; infoOpen = true">📢 {{ t('grpd.notice_btn') }}</button>
            <span class="gd-menu-wrap">
              <button class="btn small" :class="{ on: allMuted }" data-testid="gd-mute-all" @click="allMenu = !allMenu">🔇 {{ allMuted ? t('grpd.muted_all_until', { t: whenShort(cur.muted_until!) }) : t('grpd.mute_all') }}</button>
              <span v-if="allMenu" class="gd-menu" data-testid="gd-mute-all-menu">
                <button v-for="n in MUTE_ALL_STEPS" :key="n" type="button" :data-min="n" @click="setMuteAll(n)">{{ muteWord(n) }}</button>
                <button v-if="allMuted" type="button" data-min="0" @click="setMuteAll(0)">{{ t('grpd.unmute_all') }}</button>
              </span>
            </span>
            <button class="btn small ms-info-open" data-testid="gd-info-open" @click="infoOpen = !infoOpen">⋯</button>
          </span>
        </header>
        <div v-if="cur.status === 'dissolved'" class="banner warn gd-banner">{{ t('grpd.dissolved_note') }}<template v-if="cur.dissolved_note"> · {{ cur.dissolved_note }}</template></div>
        <div v-if="cur.platform_staff_only" class="banner warn gd-banner">{{ t('grpd.platform_staff') }}<template v-if="cur.staff_only_note"> · {{ cur.staff_only_note }}</template></div>
        <div v-if="cur.offers_paused_until && new Date(cur.offers_paused_until) > new Date()" class="banner warn gd-banner">{{ t('grpd.offers_paused', { t: whenShort(cur.offers_paused_until) }) }}</div>
        <div v-if="note" class="banner ok gd-banner" data-testid="gd-note" @click="note = ''">{{ note }}</div>
        <div v-if="!talk" class="ms-pick">{{ t('grpd.readonly') }}</div>
        <div v-else ref="box" class="cp-list gd-list" data-testid="gd-list" @click.self="picked = 0">
          <button v-if="more" type="button" class="btn link small gd-older" data-testid="gd-older" @click="older">{{ t('grp.more') }}</button>
          <template v-for="(m, i) in msgs" :key="m.seq">
            <div v-if="stamp(i)" class="cp-day">{{ whenShort(m.sent_at) }}</div>
            <GroupBubble :m="m" viewer="store" :side="side" :brand="brandName" :logo="brandLogo" :on="picked === m.seq"
              @pick="m.kind !== 'deleted' && pickMsg(m)" @who="memberOf(m)" @sticker="v => (bigMsg = v)" @perk="w => m.perk && (w === 'end' || w === 'result') && perkAct(m.perk, w)">
              <div v-if="picked === m.seq" class="gc-acts gd-msg-acts" data-testid="gd-acts">
                <button v-if="canWrite" type="button" data-testid="gd-quote" @click="quote(m)">{{ t('grpd.quote') }}</button>
                <template v-if="m.who.kind === 'customer' && m.who.customer_id">
                  <button v-if="canWrite" type="button" data-testid="gd-at" @click="atThem(m.who.customer_id!, m.who.name)">{{ t('grpd.at') }}</button>
                  <router-link :to="privateTo(m.who.customer_id!)" data-testid="gd-private">{{ t('grpd.private') }}</router-link>
                </template>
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
          </template>
          <GroupBubble v-for="p in pending" :key="p.m.client_id" :m="p.m" viewer="store" :side="side" :brand="brandName" :logo="brandLogo" :state="p.state"
            @pick="p.state === 'failed' && post(p)" />
        </div>
        <template v-if="canWrite">
          <div v-if="answering || mentions.length" class="gc-answering" data-testid="gd-answering">
            <span><b v-for="x in mentions" :key="x.id" class="gm-at">@{{ x.name }}</b><template v-if="answering">{{ t('grpd.answering', { name: answering.who.name }) }}：{{ quoteLine(quoteOf(answering)) }}</template></span>
            <button type="button" class="btn link small" :aria-label="t('close')" @click="answering = null; mentions = []">×</button>
          </div>
          <div v-if="stk" class="cp-stkwrap"><StickerPanel :side="side" @send="sendStk" @emoji="putEmoji" @locked="lockOpen = true" @close="stk = false" /></div>
          <div class="gd-tools">
            <label class="btn small"><input type="file" accept="image/*" multiple hidden data-testid="gd-file" @change="pickImage" />🖼 {{ t('grpd.pic') }}</label>
            <button type="button" class="btn small" :class="{ on: stk }" data-testid="gd-stickers" @click="stk = !stk">☺ {{ t('grpd.stk') }}</button>
            <button type="button" class="btn small" data-testid="gd-cards" @click="picking = 'msg'">▭ {{ t('grpd.card') }}</button>
            <span v-if="manage" class="gd-menu-wrap">
              <button type="button" class="btn small" :class="{ on: perkMenu }" data-testid="gd-perk" @click="perkMenu = !perkMenu">🎁 {{ t('grpd.pk.menu') }} ▾</button>
              <span v-if="perkMenu" class="gd-menu gd-menu-up" data-testid="gd-perk-menu">
                <button v-for="k in ['coupon', 'rush', 'poll']" :key="k" type="button" :data-kind="k" @click="toPerks(k)">{{ t('grpd.pk.t_' + k) }}</button>
              </span>
            </span>
            <button v-if="manage" type="button" class="btn small" data-testid="gd-plan" @click="toPlan">⏰ {{ t('grpd.pk.schedule') }}</button>
            <span v-if="offers" class="gd-offers" :class="{ none: !!offers.why }" data-testid="gd-offers" :data-left="offers.left">{{ offerLine(offers) }}</span>
          </div>
          <form class="cp-box gd-box" @submit.prevent="send">
            <textarea ref="input" v-model="draft" rows="2" maxlength="500" :placeholder="t('grpd.input')" data-testid="gd-input" @keydown="key" @focus="stk = false"></textarea>
            <button class="btn primary" :disabled="!draft.trim()" data-testid="gd-send">{{ t('ch.send') }}</button>
          </form>
        </template>
      </template>
    </section>

    <div v-if="cur && infoOpen" class="ms-info-mask" @click="infoOpen = false"></div>
    <aside v-if="cur" class="ms-info gd-info" :class="{ open: infoOpen }" data-testid="gd-info">
      <div class="ms-info-top"><span></span><button type="button" class="btn link small" @click="infoOpen = false">{{ t('close') }}</button></div>
      <div class="ox-tabs gd-tabs">
        <button :class="{ on: tab === 'info' }" data-testid="gd-t-info" @click="tab = 'info'">{{ t('grpd.t_info') }}</button>
        <button :class="{ on: tab === 'members' }" data-testid="gd-t-members" @click="tab = 'members'">{{ t('grpd.t_members') }}</button>
        <button v-if="manage" :class="{ on: tab === 'perks' }" data-testid="gd-t-perks" @click="tab = 'perks'">{{ t('grpd.t_perks') }}</button>
        <button :class="{ on: tab === 'log' }" data-testid="gd-t-log" @click="tab = 'log'">{{ t('grpd.t_log') }}</button>
      </div>

      <form v-if="tab === 'info'" class="gd-form" data-testid="gd-form" @submit.prevent="save">
        <fieldset :disabled="!manage || cur.status !== 'active'">
          <label><span>{{ t('grpd.notice') }}</span><textarea v-model="edit.notice" rows="3" maxlength="500" data-testid="gd-notice"></textarea></label>
          <small class="muted">{{ t('grpd.notice_hint') }}</small>
          <div class="gd-cardline">
            <CardMessage v-if="edit.notice_cards.length" :refs="editRefs('notice_cards')" :views="editViews" viewer="store" :mine="false" small />
            <button v-if="edit.notice_cards.length" type="button" class="btn link small" @click="edit.notice_cards = []">×</button>
            <button v-else type="button" class="btn link small" data-testid="gd-notice-card" @click="picking = 'notice'">＋ {{ t('grpd.add_card') }}</button>
          </div>
          <label><span>{{ t('grpd.name') }}</span><input v-model="edit.name" maxlength="30" data-testid="gd-edit-name" /></label>
          <label><span>{{ t('grpd.intro') }}</span><textarea v-model="edit.intro" rows="2" maxlength="200"></textarea></label>
          <label><span>{{ t('grpd.welcome') }}</span><textarea v-model="edit.welcome" rows="2" maxlength="500" data-testid="gd-welcome"></textarea></label>
          <small class="muted">{{ t('grpd.welcome_hint') }}</small>
          <div class="gd-cardline">
            <CardMessage v-if="edit.welcome_cards.length" :refs="editRefs('welcome_cards')" :views="editViews" viewer="store" :mine="false" small />
            <button v-if="edit.welcome_cards.length" type="button" class="btn link small" @click="edit.welcome_cards = []">×</button>
            <button v-else type="button" class="btn link small" @click="picking = 'welcome'">＋ {{ t('grpd.add_card') }}</button>
          </div>
          <label><span>{{ t('grpd.speak') }}</span>
            <select v-model="edit.speak" data-testid="gd-speak"><option v-for="s in ['all', 'ordered', 'staff']" :key="s" :value="s">{{ speakLine(s as Speak) }}</option></select></label>
          <label><span>{{ t('grpd.slow') }}</span>
            <select v-model.number="edit.slow_secs" data-testid="gd-slow"><option v-for="s in desk?.slow_steps ?? [0, 10, 30, 60, 300]" :key="s" :value="s">{{ s ? t('grpd.slow_n', { n: s }) : t('grpd.slow_off') }}</option></select></label>
          <label class="chk"><input v-model="edit.is_default" type="checkbox" /> {{ t('grpd.is_default') }}</label>
          <label class="chk"><input v-model="edit.news_on" type="checkbox" data-testid="gd-news-on" /> {{ t('grpd.news_on') }}</label>
          <small class="muted">{{ t('grpd.history', { n: desk?.history_days ?? 3 }) }}</small>
          <button v-if="manage" class="btn primary" :disabled="saving || filledFor !== cur?.id" data-testid="gd-save">{{ t('grpd.save') }}</button>
        </fieldset>
        <template v-if="cur.status === 'active'">
          <h4>{{ t('grpd.code') }}</h4>
          <div class="gd-code"><code data-testid="gd-code">{{ cur.code }}</code>
            <button type="button" class="btn link small" @click="copy(cur.code)">{{ t('grpd.copy') }}</button>
            <button type="button" class="btn link small" data-testid="gd-qr" @click="showQr(cur.code)">{{ t('grpd.qr') }}</button>
            <button v-if="manage" type="button" class="btn link small" data-testid="gd-reset-code" @click="resetCode">{{ t('grpd.reset_code') }}</button></div>
          <small class="muted">{{ t('grpd.code_hint') }}</small>
          <template v-if="brandCode">
            <h4>{{ t('grpd.brand_code') }}</h4>
            <div class="gd-code"><code data-testid="gd-brand-code">{{ brandCode }}</code>
              <button type="button" class="btn link small" @click="copy(brandCode)">{{ t('grpd.copy') }}</button>
              <button type="button" class="btn link small" @click="showQr(brandCode)">{{ t('grpd.qr') }}</button>
              <button v-if="manage" type="button" class="btn link small" @click="resetBrand">{{ t('grpd.reset_code') }}</button></div>
            <small class="muted">{{ t('grpd.brand_code_hint') }}</small>
          </template>
          <a v-if="qr" class="gd-qr" :href="qr" download="group-qr.png" data-testid="gd-qr-img"><img :src="qr" alt="QR" /><span class="small">{{ t('grpd.qr_save') }}</span></a>
          <h4>{{ t('grpd.ps.title') }}</h4>
          <div class="gd-code">
            <button type="button" class="btn small" :disabled="!!posting" data-testid="gd-poster-a5" @click="poster('a5')">⬇ {{ t('grpd.ps.a5') }}</button>
            <button type="button" class="btn small" :disabled="!!posting" data-testid="gd-poster-bag" @click="poster('bag')">⬇ {{ t('grpd.ps.bag') }}</button>
          </div>
          <small class="muted">{{ t('grpd.ps.h') }}</small>
          <label v-if="manage" class="chk gd-receipt"><input type="checkbox" :checked="receiptOn" data-testid="gd-receipt-qr" @change="toggleReceipt" /> {{ t('grpd.ps.receipt') }}</label>
          <small v-if="manage" class="muted">{{ t('grpd.ps.receipt_h') }}</small>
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
            <span class="gm-ava"><img v-if="x.avatar && x.handle" :src="`/api/v1/people/${x.handle}/avatar`" alt="" /><i v-else>{{ [...x.name][0] }}</i></span>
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

      <div v-else-if="tab === 'perks'" class="gd-perks" data-testid="gd-perks">
        <div class="row between">
          <router-link :to="{ path: '/merchant/groups/perks', query: { g: String(cur.id) } }" class="btn small primary" data-testid="gd-perks-new">🎁 {{ t('grpd.pk.send') }}</router-link>
          <router-link :to="{ path: '/merchant/groups/plan', query: { g: String(cur.id) } }" class="btn link small" data-testid="gd-perks-plan">{{ t('grpd.pk.plan') }} ›</router-link>
        </div>
        <div v-if="!perks.length" class="small muted">{{ t('grpd.pk.none') }}</div>
        <div v-for="p in perks" :key="p.id" class="gd-perk" data-testid="gd-perk-row" :data-kind="p.kind" :data-state="p.state">
          <span class="grow"><b>{{ perkLine(p) }}</b>
            <small class="muted">{{ t('grpd.pk.st.' + p.state) }} · {{ p.kind === 'poll' ? t('grp.pk.voters', { n: p.voters ?? 0 }) : t('grp.pk.how', { c: p.claims ?? 0, u: p.used ?? 0 }) }}
              <template v-if="p.gone_secs"> · {{ t('grpd.pk.gone_in', { s: p.gone_secs }) }}</template></small></span>
          <button v-if="p.state !== 'ended'" type="button" class="btn link small" data-testid="gd-perk-end" @click="perkAct(p, 'end')">{{ t(p.kind === 'poll' ? 'grp.pk.end_poll' : 'grp.pk.end') }}</button>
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
  <GroupReport v-if="reporting" :title="t('grpd.report_title')" :send="sendReport" @close="reporting = null" @done="reporting = null; note = t('grpd.reported')" />
  </div>
</template>

<style>
.gd-ava { position: relative; overflow: visible; border-radius: 12px; background: var(--red, #a02c20); color: #fff; }
.gd-ava img { width: 100%; height: 100%; object-fit: cover; border-radius: inherit; }
.gd-ava b { position: absolute; inset-inline-end: -3px; bottom: -3px; background: var(--gold, #f4cf73); color: var(--red, #a02c20); font-size: 9px; line-height: 13px; padding: 0 3px; border-radius: 4px; }
.gd-ava.big { width: 46px; height: 46px; display: grid; place-items: center; font-weight: 700; font-size: 18px; flex: none; }
.ms-row.gone { opacity: .6; }
.gd-tags { display: flex; flex-wrap: wrap; gap: 4px; }
.gd-new { padding: 12px; border-top: 1px solid var(--line); }
.gd-head { align-items: center; }
.gd-ttl { display: grid; min-width: 0; } .gd-ttl b { font-size: 16px; } .gd-ttl .tag { justify-self: start; } .gd-ttl small { color: var(--muted); font-size: 12.5px; }
.gd-acts { align-items: center; gap: 8px; }
.gd-acts .btn.on { border-color: #c2410c; color: #c2410c; }
.gd-menu-wrap { position: relative; }
.gd-menu { position: absolute; inset-inline-end: 0; top: calc(100% + 4px); z-index: 30; display: grid; background: #fff; border: 1px solid var(--line); border-radius: 10px; box-shadow: 0 8px 24px rgba(0, 0, 0, .14); min-width: 150px; padding: 4px 0; }
.gd-menu button { border: 0; background: none; text-align: start; padding: 8px 14px; font: inherit; cursor: pointer; }
.gd-menu button:hover { background: #fbf4ea; }
.gd-banner { margin: 8px 12px 0; }
.gd-list { background: #f6f1ea; gap: 12px; }
.gd-older { align-self: center; }
.gd-msg-acts { flex-wrap: wrap; }
.gd-msg-acts a { color: #fff; font-size: 13px; padding: 5px 10px; }
.gd-tools { flex: none; display: flex; gap: 8px; padding: 8px 12px 0; background: #fff; border-top: 1px solid var(--line); flex-wrap: wrap; }
.gd-tools .btn.on { border-color: var(--brand); color: var(--brand); }
.gd-menu-up { top: auto; bottom: calc(100% + 4px); inset-inline-end: auto; inset-inline-start: 0; }
.gd-offers { align-self: center; margin-inline-start: auto; font-size: 12.5px; color: #9a3412; background: #fff3e6; border-radius: 10px; padding: 2px 10px; }
.gd-offers.none { color: #6b5a4c; background: #f2ece7; }
.gd-perks { display: grid; gap: 8px; }
.gd-perk { display: flex; gap: 8px; align-items: center; border-bottom: 1px solid var(--line); padding: 6px 0; }
.gd-perk .grow { display: grid; gap: 2px; min-width: 0; }
.gd-box { border-top: 0; }
.gd-info { padding-top: 0; grid-auto-rows: max-content; }
.gd-tabs { position: sticky; top: 0; z-index: 2; background: #fff; }
.gd-tabs > button { font-size: 14px; padding: 10px 10px; }
.gd-form { display: grid; gap: 8px; padding: 10px 0; }
.gd-form fieldset { border: 0; padding: 0; margin: 0; display: grid; gap: 8px; }
.gd-form label { display: grid; gap: 4px; font-size: 13px; color: #6b5a4c; }
.gd-form label.chk { display: flex; gap: 8px; align-items: center; color: var(--ink); }
.gd-form input:not([type=checkbox]), .gd-form textarea, .gd-form select { font: inherit; font-size: 14px; padding: 7px 10px; border: 1px solid var(--line); border-radius: 8px; width: 100%; background: #fff; color: var(--ink); }
.gd-form h4 { margin: 10px 0 0; }
.gd-cardline { display: flex; gap: 6px; align-items: flex-start; }
.gd-code { display: flex; flex-wrap: wrap; gap: 4px 8px; align-items: center; }
.gd-code code { background: #f4ede3; border-radius: 6px; padding: 2px 8px; font-size: 14px; }
.gd-qr { display: grid; justify-items: center; gap: 4px; color: var(--brand); } .gd-qr img { width: 180px; height: 180px; }
.gd-dissolve { color: #b42318; border-color: #f0c4bd; margin-top: 10px; }
.gd-members { display: grid; gap: 8px; padding: 10px 0; }
.gd-members .ox-search { max-width: none; }
.gd-mem { border-bottom: 1px solid #f1e8dc; }
.gd-mem.on { background: #fbf4ea; border-radius: 10px; }
.gd-mem-row { display: flex; gap: 10px; align-items: center; width: 100%; border: 0; background: none; padding: 8px 4px; text-align: start; font: inherit; cursor: pointer; color: var(--ink); }
.gd-mem-row .grow { display: grid; min-width: 0; } .gd-mem-row small { color: var(--muted); font-size: 12px; }
.gd-mem-detail { display: grid; gap: 4px; padding: 0 8px 10px 50px; font-size: 13px; }
.gd-mem-acts { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 6px; }
.gd-mem-acts .bad { color: #b42318; border-color: #f0c4bd; }
.ok-text { color: #2f7a2a; }
.gd-log { display: grid; gap: 0; padding: 10px 0; }
.gd-log-line { display: flex; justify-content: space-between; gap: 8px; padding: 7px 0; border-bottom: 1px solid #f1e8dc; font-size: 13.5px; }
.gd-log-line small { flex: none; }
.gd-make .gd-form { padding: 12px 16px 18px; max-height: 80vh; overflow-y: auto; }
@media (min-width: 1200px) { .gd.msgs.info { grid-template-columns: 320px minmax(0, 1fr) 340px; } }
</style>
