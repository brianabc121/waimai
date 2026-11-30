<script setup lang="ts">
// The store's messages: every customer's conversation in one shared inbox.
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { money, t } from '../i18n'
import { useLive } from '../live'
import { can, currentRole, session } from '../session'
import { addQuickReply, chat, chatCustomerOfOrder, chatSetup, connect, day, deleteQuickReply, describeChat, lastLine, listen, setAutoReply, storeChat, storeChatBlock, storeChatRead, storeChats, type ChatOrder, type ChatSetup, type ChatThread, type StoreChat } from '../chat'
import { chatPush, disableChatPush, enableChatPush, setupChatPush } from '../webpush'
import '../officeStrings'
import ChatPane from './chat/ChatPane.vue'
import MemberTag from './chat/MemberTag.vue'
import ChatReport from './chat/ChatReport.vue'
import { brandsHere, multiBrand, useBrandPick } from '../brands'
import BrandSeg from './brands/BrandSeg.vue'
import BrandTag from './brands/BrandTag.vue'
import AssistCard from './chat/AssistCard.vue'
import { assistTag, deleteStoreMemory, intentName, isFact, memoryDay, storeAssistAct, storeChatCases, storeMemories, topFacts,
  type AssistCase, type AssistDo, type AssistMemory } from '../assist'
import type { AssistNeeds } from '../chat'

const route = useRoute(), router = useRouter()
const bid = session.branchId!
const filter = reactive({ q: '', unread: false, active: false, need: route.query.f === 'need', bot: false })
const chats = ref<ChatThread[] | null>(null), unread = ref(0), enabled = ref(true)
const needs = ref<AssistNeeds | null>(null)
const error = ref(''), readOnly = ref(false), note = ref(''), reporting = ref(false)
const selectedId = computed(() => Number(route.query.c) || 0)
const current = ref<StoreChat | null>(null)
const me = computed(() => ({ uid: session.user!.id, name: session.user!.display_name || session.user!.username }))

// one brand's conversations, or every brand's (docs/MULTI_BRAND_DESIGN.md §9)
const { pick: brandPick } = useBrandPick('messages', brandsHere, true)
async function load() {
  const r = await storeChats(bid, { ...filter, brand: brandPick.value })
  chats.value = r.chats; unread.value = r.unread; enabled.value = r.enabled; needs.value = r.needs ?? null
  void loadCases()
}
const live = useLive(() => `/merchant/branches/${bid}/events`, load)
let typing = 0
watch(() => filter.q, () => { clearTimeout(typing); typing = window.setTimeout(() => void live.refreshNow(), 250) })
watch(() => [filter.unread, filter.active, filter.need, filter.bot, brandPick.value], () => void live.refreshNow())
const allOff = () => { filter.unread = filter.active = filter.need = filter.bot = false }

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
function caseChanged() { void loadCases(); void live.refreshNow() }
async function showSource(id: string) {
  if (!(await pane.value?.highlight(id))) note.value = t('ast.no_src')
}
const talking = computed(() => cases.value[0]?.status === 'active' || cases.value[0]?.status === 'confirming')
// earlier requests: the ones done, or older than the one on the card
const history = computed(() => cases.value.filter((c, i) => i > 0 || c.status === 'done'))
function openOrderId(id: number) { void router.push({ path: '/merchant/orders', query: { order: id } }) }

// ---- what the assistant remembers of the customer (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §6.4) ----
const memories = ref<AssistMemory[]>([]), memOn = ref(true), infoOpen = ref(false)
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
  current.value = null; error.value = ''; note.value = ''; infoOpen.value = false
  if (casesFor !== id) { cases.value = []; memories.value = [] }
  if (!id) return
  try { current.value = await storeChat(bid, id) } catch (e) { error.value = (e as { code?: string }).code === 'NOT_FOUND' ? t('not_found') : (e as Error).message }
  void loadCases(); void loadMemories()
}
watch(selectedId, id => void openChat(id), { immediate: true })
watch(() => route.query.f, f => { if (f === 'need') filter.need = true })
function pick(c: ChatThread) { void router.push({ query: { c: c.customer_id } }) }
async function seen() {
  if (!current.value || readOnly.value) return
  await storeChatRead(bid, current.value.customer_id!).catch(() => null)
  void live.refreshNow()
}
async function activity() {
  // the order beside the conversation may have moved on
  if (current.value) current.value = await storeChat(bid, current.value.customer_id!).catch(() => current.value)
  void live.refreshNow()
}

async function block() {
  const c = current.value
  if (!c || (!c.blocked && !confirm(t('ch.block_confirm')))) return
  await storeChatBlock(bid, c.customer_id!, !c.blocked).then(() => { c.blocked = !c.blocked }, e => { error.value = e.message })
}

// ---- quick replies and the automatic answer ----
const pane = ref<InstanceType<typeof ChatPane> | null>(null)
const setup = ref<ChatSetup | null>(null), managing = ref(false), newQuick = ref(''), setupError = ref('')
const auto = reactive({ on: true, text: '' })
const manager = computed(() => can('chat.settings'))
async function loadSetup() {
  try { setup.value = await chatSetup(bid); auto.on = setup.value.auto_reply_on; auto.text = setup.value.auto_reply } catch { /* the page works without them */ }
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
  try { await setAutoReply(bid, auto.on, auto.text); managing.value = false } catch (e) { setupError.value = (e as Error).message }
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

let stop = () => {}
onMounted(async () => {
  void loadSetup()
  void setupChatPush('staff')
  if (Number(route.query.order)) void fromOrder(Number(route.query.order))
  stop = listen(() => void live.refreshNow())
  try { await connect(bid) } catch (e) {
    const code = (e as { code?: string }).code
    if (code === 'READ_ONLY') readOnly.value = true
    else error.value = describeChat(code ?? 'CHAT_DOWN')
  }
})
onBeforeUnmount(() => stop())

// The list is refreshed on every event of the store, so it knows first when
// the customer has read: the chat server's own receipt can be missed.
const peerReadAt = computed(() => chats.value?.find(c => c.customer_id === selectedId.value)?.peer_read_at ?? current.value?.peer_read_at ?? null)
const name = (c: { customer?: string }) => c.customer || t('ch.guest')
const blocked = computed(() => readOnly.value ? t('admin_viewing') : '')
</script>

<template>
  <div class="ox warm">
  <div class="page ox-page msg-page" :class="{ picked: !!selectedId }">
    <div class="ox-head ms-pagehead">
      <div><h1>{{ t('msg.customer') }}</h1><p class="ox-sub">{{ t('ox.ch.sub') }}</p></div>
      <div class="ox-acts"><span v-if="unread" class="ox-pill brand">{{ t('ox.ch.unread', { n: unread }) }}</span></div>
    </div>
  <div class="msgs" :class="{ picked: !!selectedId, info: !!current }" data-testid="messages-page">
    <aside class="ms-list">
      <div class="ms-search"><label class="ox-search"><input v-model="filter.q" type="search" :placeholder="t('ch.search')" data-testid="chat-search" /></label></div>
      <div class="ms-filters ox-chips">
        <button :class="{ on: !filter.unread && !filter.active && !filter.need && !filter.bot }" data-testid="chat-f-all" @click="allOff">{{ t('ch.f_all') }}</button>
        <button :class="{ on: filter.unread }" data-testid="chat-f-unread" @click="filter.unread = !filter.unread">{{ t('ch.f_unread') }}<template v-if="unread"> {{ unread }}</template></button>
        <button :class="{ on: filter.need, hot: !!needs?.pending }" data-testid="chat-f-need" @click="filter.need = !filter.need">{{ t('ast.f_need') }}<template v-if="needs?.pending"> {{ needs.pending }}</template></button>
        <button :class="{ on: filter.bot }" data-testid="chat-f-bot" @click="filter.bot = !filter.bot">{{ t('ast.f_bot') }}</button>
        <button :class="{ on: filter.active }" data-testid="chat-f-active" @click="filter.active = !filter.active">{{ t('ch.f_active') }}</button>
      </div>
      <div v-if="multiBrand()" class="ms-brands"><BrandSeg v-model="brandPick" :brands="brandsHere()" all data-testid="chat-brand" /></div>
      <div v-if="!enabled" class="banner warn" style="margin:10px">{{ t('ch.off') }}</div>
      <div v-if="chats && !chats.length" class="ms-empty" data-testid="chats-empty">{{ t('ch.none_desk') }}</div>
      <button v-for="c in chats ?? []" :key="c.id" class="ms-row" :class="{ on: c.customer_id === selectedId }" data-testid="chat-row" :data-customer="c.customer_id" @click="pick(c)">
        <span class="ms-ava">{{ name(c).slice(0, 1) }}</span>
        <span class="grow">
          <span class="row between"><b><BrandTag :name="c.brand_name" :color="c.brand_color" /> {{ name(c) }} · {{ t('ch.tail', { n: c.phone_tail ?? '' }) }}</b><span class="small muted">{{ day(c.last_at) }}</span></span>
          <span class="row between"><span class="last">{{ lastLine(c, 'store') }}</span><i v-if="c.unread" class="num" data-testid="chat-row-unread">{{ c.unread > 99 ? '99+' : c.unread }}</i></span>
          <span v-if="c.order" class="tag warn">#{{ c.order.public_no }} {{ t('s.' + c.order.status) }}</span>
          <i v-if="assistTag(c.assist)" class="ast-tag" :class="assistTag(c.assist)!.cls" data-testid="chat-row-assist" :data-status="c.assist!.status">{{ assistTag(c.assist)!.text }}</i>
        </span>
      </button>
      <p class="ms-shared">{{ t('ch.shared') }}</p>
      <p v-if="chatPush.supported && !readOnly" class="ms-shared ms-push" data-testid="desk-push">
        <template v-if="chatPush.on">{{ t('ch.push_is_on') }} <button class="btn link small" :disabled="chatPush.busy" @click="disableChatPush('staff')">{{ t('ch.push_off') }}</button></template>
        <template v-else-if="chatPush.denied">{{ t('ch.push_denied') }}</template>
        <button v-else class="btn link small" :disabled="chatPush.busy" data-testid="desk-push-on" @click="enableChatPush('staff')">{{ t('ch.push_ask_desk') }}</button>
      </p>
    </aside>

    <section class="ms-chat">
      <div v-if="error" class="banner bad" style="margin:12px" data-testid="chat-page-error">{{ error }}</div>
      <div v-if="!selectedId" class="ms-pick">{{ t('ch.pick') }}</div>
      <template v-else-if="current">
        <header class="ms-head">
          <button class="btn link ms-back" data-testid="chat-back" @click="router.push({ query: {} })">‹ {{ t('back') }}</button>
          <b data-testid="chat-with"><BrandTag :name="current.brand_name" :color="current.brand_color" /> {{ name(current) }} · {{ t('ch.tail', { n: current.phone_tail ?? '' }) }}</b>
          <span class="small muted">{{ t('ch.orders_here', { n: current.order_count }) }}</span>
          <MemberTag />
          <button type="button" class="btn link small ms-info-open" data-testid="chat-info-open" @click="infoOpen = !infoOpen">{{ t('ch.info_open') }}</button>
          <span v-if="!readOnly" class="ms-acts">
            <button class="btn link small" data-testid="chat-block" :data-on="current.blocked || null" @click="block">{{ t(current.blocked ? 'ch.unblock' : 'ch.block') }}</button>
            <button v-if="current.id" class="btn link small" data-testid="chat-report-open" @click="reporting = true">{{ t('ch.report_customer') }}</button>
          </span>
        </header>
        <div v-if="current.blocked" class="banner warn" style="margin:10px 12px 0" data-testid="chat-blocked-note">{{ t('ch.blocked_note') }}</div>
        <div v-if="note" class="banner ok" style="margin:10px 12px 0" data-testid="chat-note">{{ note }}</div>
        <AssistCard :cases="cases" :act="readOnly ? undefined : actCase" :drafting="drafting" note-on-bad :remembered="cardFacts"
          @fill="text => pane?.put(text)" @highlight="showSource" @order="openOrderId" @changed="caseChanged" @memory="showMemory" />
        <ChatPane ref="pane" :key="current.peer" :peer="current.peer" self="store" :branch-id="bid" :staff="me" :peer-read-at="peerReadAt"
          :blocked="blocked" desk :upload-path="`/merchant/branches/${bid}/chats/${current.customer_id}/images`" :orders="current.orders" :brands="brandsHere()" :card-brand="current.brand_id"
          :bot-owner="current.brand_name || currentRole()?.branch_name || ''" :placeholder="talking ? t('ast.input_desk') : ''"
          @seen="seen" @activity="activity" @order="openOrder" @drafting="v => drafting = v">
          <template #above>
            <div v-if="setup && !blocked" class="ms-quick" data-testid="chat-quick">
              <button v-for="q in setup.quick_replies" :key="q.id" type="button" data-testid="chat-quick-item" @click="pane?.put(q.body)">{{ q.body }}</button>
              <button type="button" class="more" data-testid="chat-quick-manage" @click="managing = true">{{ t(setup.quick_replies.length ? 'ch.quick_manage' : 'ch.quick') }}</button>
            </div>
          </template>
        </ChatPane>
      </template>
    </section>

    <div v-if="current && infoOpen" class="ms-info-mask" @click="infoOpen = false"></div>
    <aside v-if="current" class="ms-info" :class="{ open: infoOpen }" data-testid="chat-info">
      <div class="ms-info-top"><h4>{{ t('ch.customer') }}</h4><button type="button" class="btn link small" @click="infoOpen = false">{{ t('close') }}</button></div>
      <div>{{ name(current) }}</div><div class="small muted">{{ current.phone_masked }}</div>
      <div class="ms-mem-h"><h4>{{ t('ast.mem.title') }} <small>{{ t('ast.mem.own_words') }}</small></h4>
        <button v-if="memories.length && !readOnly" type="button" class="btn link small" data-testid="memory-del-all" @click="forget()">{{ t('ast.mem.del_all') }}</button></div>
      <div v-if="!memOn" class="small muted" data-testid="memory-off">{{ t('ast.mem.off') }}</div>
      <div v-if="!memories.length" class="small muted" data-testid="memory-empty">{{ t('ast.mem.empty') }}</div>
      <div v-for="m in [...facts, ...episodes]" :key="m.id" class="ms-mem" :class="{ al: m.kind === 'allergy', old: m.status === 'replaced', ep: !isFact(m) }"
        data-testid="memory-item" :data-kind="m.kind" :data-status="m.status">
        <span><component :is="m.kind === 'allergy' ? 'b' : 'span'">{{ m.text }}</component>
          <small>{{ isFact(m) ? memoryDay(m.said_at) + ' · ' : '' }}{{ m.status === 'replaced' ? t('ast.mem.replaced') : t('ast.mem.k.' + m.kind) }}<template v-if="m.brand && multiBrand()"> · {{ m.brand }}</template></small></span>
        <span class="ms-mem-acts">
          <button v-if="m.src.length" type="button" class="ac-src" data-testid="memory-src" @click="showMemory(m)">{{ t('ast.src') }}</button>
          <button v-if="!readOnly" type="button" class="btn link small" data-testid="memory-del" @click="forget(m)">{{ t('delete') }}</button>
        </span>
      </div>
      <p v-if="memories.length" class="small muted ms-mem-hint">{{ t('ast.mem.hint') }}</p>
      <template v-if="current.order">
        <h4>{{ t('ch.current_order') }}</h4>
        <div class="ms-order">
          <div class="row between"><b>#{{ current.order.public_no }}</b><span class="tag warn">{{ t('s.' + current.order.status) }}</span></div>
          <router-link class="lnk" :to="{ path: '/merchant/orders', query: { order: current.order.id } }">{{ t('ch.open_order') }}</router-link>
        </div>
      </template>
      <template v-if="history.length">
        <h4>{{ t('ast.history') }}</h4>
        <div v-for="h in history" :key="h.id" class="ast-hist" data-testid="assist-history">
          <span>{{ day(h.started_at) }} · {{ intentName(h.intent || 'other') }}</span>
          <small>{{ h.status === 'done' ? t('ast.st.done') + (h.done_by ? ' · ' + h.done_by : '') : h.status === 'answered' ? t('ast.st.answered') : assistTag(h)?.text }}</small>
        </div>
      </template>
      <h4>{{ t('ch.recent_orders') }}</h4>
      <div v-if="!current.orders.length" class="small muted">{{ t('ch.no_orders') }}</div>
      <div v-for="o in current.orders" :key="o.id" class="small" data-testid="chat-order">#{{ o.public_no }} · {{ day(o.created_at) }} · {{ money(o.total, o.currency) }} · {{ t('s.' + o.status) }}</div>
    </aside>

    <ChatReport v-if="reporting && current" :path="`/merchant/branches/${bid}/chats/${current.customer_id}/report`" :title="t('ch.report_customer')"
      @close="reporting = false" @done="reporting = false; note = t('ch.reported')" />
    <div v-if="managing && setup" class="sheet-mask" data-testid="chat-setup" @click.self="managing = false">
      <div class="sheet ms-setup">
        <div class="sheet-head row between"><b>{{ t('ch.quick') }}</b><button class="btn link" @click="managing = false">{{ t('close') }}</button></div>
        <div class="ms-setup-body">
          <div v-if="setupError" class="banner bad">{{ setupError }}</div>
          <p v-if="!setup.quick_replies.length" class="small muted">{{ t('ch.quick_none') }} <button class="btn link small" data-testid="chat-quick-defaults" @click="addDefaults">{{ t('ch.quick_defaults') }}</button></p>
          <div v-for="q in setup.quick_replies" :key="q.id" class="ms-q"><span>{{ q.body }}</span><button class="btn link small bad" :aria-label="t('delete')" data-testid="chat-quick-del" @click="removeQuick(q.id)">×</button></div>
          <form class="ms-q" @submit.prevent="newQuick.trim() && addQuick(newQuick)">
            <input v-model="newQuick" maxlength="200" :placeholder="t('ch.quick_add')" data-testid="chat-quick-new" /><button class="btn small" :disabled="!newQuick.trim()" data-testid="chat-quick-add">{{ t('ch.add') }}</button>
          </form>
          <h4>{{ t('ch.auto_title') }}</h4>
          <p class="small muted">{{ t('ch.auto_hint') }}<template v-if="!manager"> {{ t('ch.auto_manager') }}</template></p>
          <label class="row" style="gap:8px"><input v-model="auto.on" type="checkbox" :disabled="!manager" data-testid="chat-auto-on" /> {{ t('ch.auto_title') }}</label>
          <textarea v-model="auto.text" rows="2" maxlength="200" :disabled="!manager || !auto.on" :placeholder="t('ch.auto_placeholder')" data-testid="chat-auto-text"></textarea>
          <button v-if="manager" class="btn primary" data-testid="chat-auto-save" @click="saveAuto">{{ t('save') }}</button>
        </div>
      </div>
    </div>
  </div>
  </div>
  </div>
</template>

<style>
.ms-filters > button.hot:not(.on) { border-color: #f2b48c; color: #c2410c; }
.ms-quick { display: flex; gap: 6px; padding: 6px 12px; background: #fff; border-top: 1px solid #eee; overflow-x: auto; scrollbar-width: none; }
.ms-quick button { flex: none; max-width: 220px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; border: 1px solid #d6dae0; border-radius: 14px; background: #fff; padding: 3px 10px; font: inherit; font-size: 13px; cursor: pointer; }
.ms-quick button.more { border-style: dashed; color: var(--muted); }
.ms-setup-body { padding: 14px 16px 18px; display: grid; gap: 8px; overflow-y: auto; }
.ms-setup-body h4 { margin: 10px 0 0; } .ms-setup-body textarea, .ms-q input { font: inherit; padding: 8px 10px; border: 1px solid #d6dae0; border-radius: 8px; width: 100%; }
.ms-q { display: flex; gap: 8px; align-items: center; } .ms-q span { flex: 1; min-width: 0; overflow-wrap: anywhere; background: #f6f7f8; border-radius: 8px; padding: 6px 10px; }
.msg-page { grid-template-rows: auto minmax(0, 1fr); height: calc(100dvh - var(--shell-top, 0px)); }
.msgs { display: grid; grid-template-columns: 320px minmax(0, 1fr); gap: 14px; min-height: 0; }
.msgs.info { grid-template-columns: 320px minmax(0, 1fr) 260px; }
.msgs > * { background: var(--card); border: 1px solid var(--line); border-radius: 12px; overflow: hidden; }
.ms-list { overflow-y: auto; min-width: 0; }
.ms-search { padding: 12px 12px 8px; } .ms-search .ox-search { max-width: none; display: block; }
.ms-filters { padding: 2px 12px 10px; border-bottom: 1px solid var(--line); }
.ms-brands { padding: 8px 12px; border-bottom: 1px solid var(--line); overflow-x: auto; }
.ms-row { display: flex; gap: 12px; padding: 12px; border: 0; border-bottom: 1px solid #f0e6d8; background: none; width: 100%; text-align: start; cursor: pointer; align-items: flex-start; color: var(--ink); font: inherit;
  border-inline-start: 3px solid transparent; }
.ms-row:hover { background: #fbf4ea; }
.ms-row.on { background: var(--pink); border-inline-start-color: var(--brand); }
.ms-row .grow { min-width: 0; display: grid; gap: 2px; } .ms-row .tag { justify-self: start; }
.ms-row .last { color: var(--muted); font-size: 14px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; }
.ms-row .num { display: inline-grid; place-items: center; min-width: 18px; height: 18px; padding: 0 5px; border-radius: 9px; background: #e5352b; color: #fff; font-size: 11px; font-style: normal; font-weight: 700; flex: none; }
.ms-ava { width: 42px; height: 42px; border-radius: 50%; background: #c8641e; color: #fff; display: grid; place-items: center; font-weight: 700; flex: none; }
.ms-empty, .ms-pick { color: var(--muted); text-align: center; padding: 48px 20px; font-size: 14px; }
.ms-shared { font-size: 12px; color: #a8927f; text-align: center; padding: 14px; }
.ms-chat { display: flex; flex-direction: column; min-width: 0; min-height: 0; background: #f3ece1; }
.ms-head { background: var(--card); border-bottom: 1px solid var(--line); padding: 12px 16px; display: flex; gap: 12px; align-items: baseline; flex: none; }
.ms-back { display: none; }
.ms-acts { margin-inline-start: auto; display: flex; gap: 12px; white-space: nowrap; } .ms-head { flex-wrap: wrap; }
.ms-push { padding-top: 0; }
.ms-info { padding: 4px 16px 16px; overflow-y: auto; display: grid; gap: 6px; align-content: start; }
.ms-info h4 { margin: 14px 0 2px; font-size: 14px; color: #2f1810; font-weight: 700; }
.ms-order { background: #fff; border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; display: grid; gap: 4px; }
.ms-info .lnk { color: var(--brand); font-size: 14px; }
.ms-info-top { display: flex; align-items: baseline; justify-content: space-between; } .ms-info-top button, .ms-info-open { display: none; }
.ms-mem-h { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; }
.ms-mem-h small { font-weight: 400; font-size: 12px; color: var(--muted); }
.ms-mem { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 6px; align-items: center; border-bottom: 1px solid #f1e8dc; padding: 5px 0; font-size: 13.5px; }
.ms-mem > span:first-child { overflow-wrap: anywhere; } .ms-mem small { display: block; color: var(--muted); font-size: 12px; }
.ms-mem.al b { color: #b42318; } .ms-mem.old > span:first-child { color: var(--muted); text-decoration: line-through; text-decoration-color: #d6c8b6; }
.ms-mem.ep > span:first-child { color: #6b5a4c; }
.ms-mem-acts { display: flex; gap: 6px; align-items: center; } .ms-mem-hint { margin: 4px 0 0; }
.ms-info-mask { display: none; }
@media (max-width: 1199px) {
  .msgs, .msgs.info { grid-template-columns: 300px minmax(0, 1fr); } .ms-info { display: none; }
  /* the details open over the chat ("点顾客名字打开顾客资料和助手记得的事", §8.3) */
  .ms-info-open, .ms-info-top button { display: inline-flex; }
  .ms-info.open { display: grid; position: fixed; z-index: 60; inset-inline-end: 0; top: 0; bottom: 0; width: min(360px, 92vw); border-radius: 0; box-shadow: -8px 0 24px rgba(47, 24, 16, .18); }
  .ms-info-mask { display: block; position: fixed; inset: 0; z-index: 59; background: rgba(0, 0, 0, .3); border: 0; border-radius: 0; }
}
@media (max-width: 767px) {
  .msgs, .msgs.info { grid-template-columns: minmax(0, 1fr); }
  .msg-page { padding: 0; gap: 0; } .msg-page .ms-pagehead { padding: 12px 12px 10px; }
  .msg-page.picked .ms-pagehead { display: none; }
  .msgs > * { border-radius: 0; border-width: 1px 0 0; }
  .msgs.picked .ms-list { display: none; } .msgs:not(.picked) .ms-chat { display: none; }
  .ms-back { display: inline-flex; }
}
</style>
