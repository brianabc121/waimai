<script setup lang="ts">
// Every conversation between a customer and a store, for the platform to read.
// Nothing can be written from here, and opening a conversation is written
// down in the audit trail.
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get, post } from '../../api'
import { extend, money, t } from '../../i18n'
import { day } from '../../chat'
import { latest } from '../../retry'
import './cardAdmin'
import Pager from './Pager.vue'
import ChatKinds from './ChatKinds.vue'
import './adminchats.css'
import { fmtDate, fmtDateTime, qs } from './util'
import { assistTag, intentName, type AssistCase } from '../../assist'
import { cardKey, cardLine, lookCards, type CardMsg, type CardRef, type CardView } from '../../cards'
import LinkText from '../im/LinkText.vue'
import StickerMsg from '../chat/StickerMsg.vue'
import { stickerLine } from '../../stickers'
import { orderNoText } from '../../orderNo'
import { lazyPart } from '../../lazyPart'

// what is on a card brings the directory, events, homes and more: down only where there is one
const CardMessage = lazyPart(() => import('../chat/CardMessage.vue'), 'card')

extend({
  'ax.search': ['搜索店名、顾客、手机号、订单编号或店内单号', 'Search store, customer, phone, order ID or store order no.'],
  'ax.all': ['全部', 'All'], 'ax.today': ['今天', 'Today'], 'ax.all_stores': ['全部门店', 'All stores'],
  'ax.none': ['还没有会话', 'No conversations yet'], 'ax.pick': ['点左边的会话查看内容', 'Choose a conversation on the left'],
  'ax.n_msgs': ['{n} 条', '{n} messages'], 'ax.read_only': ['只读', 'Read-only'],
  // under each message: whether the other side read it, when, and at the store who (docs/READ_RECEIPT_DESIGN.md §10, Q13)
  'ax.read_c': ['顾客 已读 {t}', 'Customer read it {t}'], 'ax.read_s': ['门店 {who} 看过 {t}', 'Store: {who} read it {t}'],
  'ax.read_s0': ['门店 已读 {t}', 'Store read it {t}'], 'ax.unread': ['对方未读', 'Not read yet'],
  'ax.note': ['平台只能查看，不能代替任何一方发消息。每次打开会话都会记进“操作记录”。', 'The platform can only read. Every time a conversation is opened it is written to the audit trail.'],
  'ax.customer': ['顾客', 'Customer'], 'ax.store': ['门店', 'Store'], 'ax.merchant': ['商户：{n}', 'Merchant: {n}'], 'ax.guest': ['顾客', 'Customer'],
  'ax.about': ['这个会话', 'This conversation'], 'ax.started': ['开始于 {d}', 'Started {d}'], 'ax.count': ['共 {n} 条消息', '{n} messages'],
  'ax.orders': ['最近订单', 'Recent orders'], 'ax.actions': ['处理', 'Actions'],
  'ax.mute': ['禁言这位顾客', 'Stop this customer from writing'], 'ax.unmute': ['解除禁言', 'Let this customer write again'], 'ax.muted': ['已禁言', 'Muted'],
  'ax.close_store': ['关闭这家店的聊天功能', 'Close this store\'s chat'], 'ax.open_store': ['重新开通这家店的聊天', 'Reopen this store\'s chat'], 'ax.store_off': ['聊天已关闭', 'Chat closed'],
  'ax.mute_confirm': ['禁言后，这位顾客在所有店铺都不能发消息。确定吗？', 'This customer will not be able to write to any store. Continue?'],
  'ax.close_confirm': ['关闭后，顾客和这家店都不能再互相发消息。确定吗？', 'Customers and this store will not be able to message each other. Continue?'],
  'ax.from_customer': ['顾客', 'Customer'], 'ax.from_store': ['门店', 'Store'], 'ax.earlier': ['查看更早的消息', 'Earlier messages'],
  'ax.reported': ['被举报', 'Reported'], 'ax.n_reports': ['{n} 条举报', '{n} reports'], 'ax.blocked': ['门店已拉黑', 'Blocked by store'],
  'ax.reports': ['举报', 'Reports'], 'ax.by_customer': ['顾客举报门店', 'Customer reported the store'], 'ax.by_store': ['门店举报顾客', 'Store reported the customer'],
  'ax.resolve': ['标记为已处理', 'Mark as dealt with'], 'ax.resolved': ['已处理 {d}', 'Dealt with {d}'], 'ax.img_gone': ['图片已过期', 'Picture expired'],
  'ax.support_store': ['以平台客服身份联系门店 ›', 'Message the store as support ›'], 'ax.support_customer': ['以平台客服身份联系顾客 ›', 'Message the customer as support ›'],
  'ax.bot': ['门店 · 智能助手（AI）', 'Store · assistant (AI)'], 'ax.cases': ['消息助手整理的需求', 'Requests the assistant wrote up'],
  'ax.image': ['[图片]', '[Picture]'], 'ax.order': ['[订单]', '[Order]'], 'ax.you': ['', ''],
})

interface Tag { id: number; public_no: string; status: string }
interface Row {
  id: number; branch_id: number; slug: string; store_name: string; merchant: string; customer_id: number; customer: string; phone: string; phone_tail: string
  last_kind: string; last_text: string; last_sender: string; last_at: string; count: number; order: Tag | null; muted: boolean; chat_enabled: boolean; reports: number; blocked: boolean
  brand_name?: string
}
interface Report { id: number; reported_by: 'customer' | 'store'; staff?: string; reason: string; detail: string; created_at: string; resolved_at: string | null }
interface Line { id: number; sender: 'customer' | 'store' | 'system'; staff?: string; kind: string; body: string; order_no: string; public_no: string; sent_at: string; brand?: string; bot?: boolean; case?: number; cards?: CardRef[]; msg?: string; recalled?: boolean
  read?: { at: string; by?: string } }
// the store, with the brand the customer wrote to when it is not the store's own name (docs/MULTI_BRAND_DESIGN.md §9)
const storeOf = (r: Row) => r.brand_name && r.brand_name !== r.store_name ? `${r.store_name} · ${r.brand_name}` : r.store_name
interface Order { id: number; public_no: string; status: string; total: number; currency: string; created_at: string }
interface Detail extends Row { started_at: string; messages: Line[]; orders: Order[]; report_list: Report[]; cases?: AssistCase[] }

const SIZE = 30
const route = useRoute(), router = useRouter()
const ask = reactive({ q: '', today: false, reported: false, branch_id: 0, page: 1 })
const list = ref<{ chats: Row[]; total: number; today: number; reported: number } | null>(null)
const stores = ref<{ id: number; name: string }[]>([])
const error = ref('')
const selectedId = computed(() => Number(route.query.id) || 0)
const detail = ref<Detail | null>(null), more = ref(false)

async function load() {
  try { list.value = await get('/admin/chats' + qs({ q: ask.q, today: ask.today ? 1 : '', reported: ask.reported ? 1 : '', branch_id: ask.branch_id || '', page: ask.page, page_size: SIZE })) }
  catch (e) { error.value = (e as Error).message }
}
let typing = 0
watch(() => ask.q, () => { clearTimeout(typing); typing = window.setTimeout(() => { ask.page = 1; void load() }, 300) })
watch(() => [ask.today, ask.reported, ask.branch_id], () => { ask.page = 1; void load() })

// another conversation clicked since: what comes back for this one is
// dropped, so the panel and what its buttons act on is the one picked
// (review 5b80f72 F07a-5)
const opening = latest()
async function open(id: number) {
  const mine = opening.next()
  detail.value = null
  if (!id) return
  try {
    const d = await get<Detail>(`/admin/chats/${id}`)
    if (!mine()) return
    detail.value = d; more.value = d.messages.length < d.count
  } catch (e) { if (mine()) error.value = (e as Error).message; return }
  void toMsg()
}
watch(selectedId, id => void open(id), { immediate: true })
// ?msg=<id>: the token usage page's "source" link marks the customer's
// message that started the call (docs/MESSAGE_ASSISTANT_DESIGN.md §9.3)
const lit = ref(0)
async function toMsg() {
  const want = Number(route.query.msg) || 0
  const d = detail.value
  if (!want || !d) return
  for (let n = 0; n < 5 && more.value && !d.messages.some(m => m.id === want); n++) await earlier()
  if (!d.messages.some(m => m.id === want)) return
  lit.value = want
  await nextTick()
  document.querySelector(`[data-msg-id="${want}"]`)?.scrollIntoView({ block: 'center' })
}
// card messages, as the platform sees them now (docs/CARD_MESSAGE_DESIGN.md §6.6.7)
const views = ref<Record<string, CardView>>({}), infos = ref<Record<string, CardMsg>>({})
watch(() => detail.value?.messages.map(m => m.id).join(','), async () => {
  const ms = (detail.value?.messages ?? []).filter(m => m.kind === 'cards' && m.cards?.length)
  const refs = ms.flatMap(m => m.cards ?? []).filter(r => !views.value[cardKey(r)])
  const msgs = ms.map(m => m.msg ?? '').filter(id => id && !infos.value[id])
  if (!refs.length && !msgs.length) return
  try {
    const r = await lookCards({ kind: 'platform' }, refs.slice(0, 120), msgs.slice(0, 120))
    const v = { ...views.value }
    for (const c of r.cards) v[cardKey(c)] = c
    views.value = v; infos.value = { ...infos.value, ...r.msgs }
  } catch { /* the cards show their kind only */ }
})
async function earlier() {
  const d = detail.value
  if (!d || !d.messages.length) return
  const older = await get<Detail>(`/admin/chats/${d.id}?before=${d.messages[0].id}`)
  d.messages = [...older.messages, ...d.messages]
  more.value = older.messages.length > 0 && d.messages.length < d.count
}
async function mute() {
  const d = detail.value!
  if (!d.muted && !confirm(t('ax.mute_confirm'))) return
  await post(`/admin/chat-customers/${d.customer_id}/mute`, { muted: !d.muted }).then(() => { d.muted = !d.muted }, e => { error.value = e.message })
}
async function resolve() {
  const d = detail.value!
  await post(`/admin/chats/${d.id}/reports/resolve`).then(async () => { await open(d.id); void load() }, e => { error.value = e.message })
}
async function toggleStore() {
  const d = detail.value!
  if (d.chat_enabled && !confirm(t('ax.close_confirm'))) return
  await post(`/admin/chat-stores/${d.branch_id}`, { enabled: !d.chat_enabled }).then(() => { d.chat_enabled = !d.chat_enabled }, e => { error.value = e.message })
}

onMounted(async () => {
  void load()
  stores.value = await get<{ branches: { id: number; name: string }[] }>('/admin/branches').then(r => r.branches, () => [])
})
const who = (r: { customer: string }) => r.customer || t('ax.guest')
const last = (r: Row) => (r.last_sender === 'store' ? t('ax.from_store') : t('ax.from_customer')) + '：' + (r.last_kind === 'recalled' ? t('ix.recalled_tag') : r.last_kind === 'image' ? t('ax.image') : r.last_kind === 'voice' || r.last_kind === 'video' ? t('ch.kind_' + r.last_kind) : r.last_kind === 'quick' ? t('ch.q.' + r.last_text) : r.last_kind === 'order' ? t('ax.order') : r.last_kind.startsWith('card') ? cardLine(r.last_kind, r.last_text) : r.last_kind.startsWith('sticker') ? stickerLine(r.last_kind, r.last_text) : r.last_text)
// the other side's reading of a message: the platform sees both sides, at the store who, whatever the customer hides (§10, §11)
function readLine(m: Line): string {
  if (!m.read) return t('ax.unread')
  const at = fmtDateTime(m.read.at)
  if (m.sender === 'store') return t('ax.read_c', { t: at })
  return m.read.by ? t('ax.read_s', { who: m.read.by, t: at }) : t('ax.read_s0', { t: at })
}
</script>

<template>
  <div class="axc" :class="{ picked: !!selectedId }" data-testid="admin-chats">
    <aside class="ax-list">
      <ChatKinds here="store" />
      <div class="ax-search"><input v-model="ask.q" type="search" :placeholder="t('ax.search')" data-testid="ax-search" /></div>
      <div class="ax-filters">
        <button :class="{ on: !ask.today }" @click="ask.today = false">{{ t('ax.all') }}<template v-if="list"> {{ list.total }}</template></button>
        <button :class="{ on: ask.today }" data-testid="ax-today" @click="ask.today = !ask.today">{{ t('ax.today') }}<template v-if="list"> {{ list.today }}</template></button>
        <button v-if="list && (list.reported || ask.reported)" :class="{ on: ask.reported }" class="rep" data-testid="ax-reported" @click="ask.reported = !ask.reported">{{ t('ax.reported') }} {{ list.reported }}</button>
        <select v-model.number="ask.branch_id" data-testid="ax-store">
          <option :value="0">{{ t('ax.all_stores') }}</option>
          <option v-for="s in stores" :key="s.id" :value="s.id">{{ s.name }}</option>
        </select>
      </div>
      <div v-if="error" class="banner bad" style="margin:10px">{{ error }}</div>
      <div v-if="list && !list.chats.length" class="ax-empty" data-testid="ax-empty">{{ t('ax.none') }}</div>
      <button v-for="r in list?.chats ?? []" :key="r.id" class="ax-row" :class="{ on: r.id === selectedId }" data-testid="ax-row" :data-id="r.id" @click="router.push({ query: { id: r.id } })">
        <span class="ax-ava">{{ r.store_name.slice(0, 1) }}</span>
        <span class="grow">
          <span class="row between"><b>{{ storeOf(r) }} ↔ {{ who(r) }} {{ r.phone_tail }}</b><span class="small muted">{{ day(r.last_at) }}</span></span>
          <span class="last">{{ last(r) }}</span>
          <span class="row" style="gap:6px">
            <span v-if="r.order" class="tag warn">#{{ r.order.public_no }} {{ t('s.' + r.order.status) }}</span>
            <span class="tag">{{ t('ax.n_msgs', { n: r.count }) }}</span>
            <span v-if="r.reports" class="tag bad" data-testid="ax-row-reports">{{ t('ax.n_reports', { n: r.reports }) }}</span>
            <span v-if="r.blocked" class="tag">{{ t('ax.blocked') }}</span>
            <span v-if="r.muted" class="tag bad">{{ t('ax.muted') }}</span><span v-if="!r.chat_enabled" class="tag bad">{{ t('ax.store_off') }}</span>
          </span>
        </span>
      </button>
      <Pager v-if="list && list.total > SIZE" style="padding:10px 12px" :total="list.total" :page="ask.page" :size="SIZE" @go="p => { ask.page = p; load() }" />
    </aside>

    <section class="ax-chat">
      <div v-if="!selectedId" class="ax-empty">{{ t('ax.pick') }}</div>
      <template v-else-if="detail">
        <header class="ax-head">
          <button class="btn link ax-back" @click="router.push({ query: {} })">‹ {{ t('back') }}</button>
          <b data-testid="ax-title">{{ storeOf(detail) }} ↔ {{ who(detail) }} {{ detail.phone_tail }}</b><span class="tag">{{ t('ax.read_only') }}</span>
        </header>
        <div class="ax-msgs" data-testid="ax-messages">
          <button v-if="more" class="btn link small" style="align-self:center" data-testid="ax-earlier" @click="earlier">{{ t('ax.earlier') }}</button>
          <div v-for="m in detail.messages" :key="m.id" class="ax-msg" :class="[m.sender, { bot: m.bot, lit: lit === m.id }]" data-testid="ax-msg" :data-sender="m.sender" :data-bot="m.bot || null" :data-msg-id="m.id">
            <div class="bub"><LinkText v-if="m.kind === 'text'" :text="m.body" orders /><span v-else-if="m.kind === 'system'">{{ m.body }}</span>
              <span v-else-if="m.kind === 'quick'" data-testid="ax-quick">{{ t('ch.q.' + m.body) }}</span>
              <a v-else-if="m.kind === 'image'" :href="m.body" target="_blank" rel="noopener" data-testid="ax-image"><img v-small.asis :src="m.body" alt="" @error="m.kind = 'system'; m.body = t('ax.img_gone')" /></a>
              <CardMessage v-else-if="m.kind === 'cards' && m.cards?.length" :refs="m.cards" :views="views" :info="m.msg ? infos[m.msg] : undefined" viewer="platform" :mine="m.sender === 'store'" small data-testid="ax-cards" />
              <audio v-else-if="m.kind === 'voice'" class="ax-audio" :src="m.body" controls preload="none" data-testid="ax-voice"></audio>
              <video v-else-if="m.kind === 'video'" class="ax-video" :src="m.body" :poster="m.body + '/poster'" controls playsinline preload="none" data-testid="ax-video"></video>
              <StickerMsg v-else-if="m.kind === 'sticker'" :id="Number(m.body)" :side="{ kind: 'platform' }" :mine="m.sender === 'store'" small data-testid="ax-sticker" />
              <span v-else data-testid="ax-order">{{ t('ax.order') }} {{ m.public_no }}
                <router-link v-if="m.order_no" class="mono" :to="{ path: '/admin/orders', query: { no: m.order_no } }" data-testid="ax-order-no">{{ orderNoText(m.order_no) }}</router-link></span>
              <em><i v-if="m.recalled" class="ax-recalled" data-testid="ax-recalled">{{ t('ix.recalled_tag') }} · </i>{{ m.bot ? t('ax.bot') : m.sender === 'store' ? t('ax.from_store') + ' · ' + (m.staff || t('ch.auto')) : t('ax.from_customer') + (m.brand && m.brand !== detail.store_name ? ' → ' + m.brand : '') }} · {{ fmtDateTime(m.sent_at) }}</em>
              <small v-if="m.sender !== 'system' && m.kind !== 'system'" class="ax-read" :class="{ no: !m.read }" data-testid="ax-read" :data-read="m.read ? 1 : null">{{ readLine(m) }}</small></div>
          </div>
        </div>
        <div class="ax-note">{{ t('ax.note') }}</div>
      </template>
    </section>

    <aside v-if="detail" class="ax-info" data-testid="ax-info">
      <h4>{{ t('ax.store') }}</h4>
      <div>{{ detail.store_name }}</div><div class="small muted">{{ t('ax.merchant', { n: detail.merchant }) }}</div>
      <a class="lnk" :href="`/s/${detail.slug}`" target="_blank" rel="noopener">/s/{{ detail.slug }}</a>
      <h4>{{ t('ax.customer') }}</h4>
      <div>{{ who(detail) }}</div><div class="small muted">{{ detail.phone }}</div>
      <h4>{{ t('ax.about') }}</h4>
      <div class="small">{{ t('ax.started', { d: fmtDate(detail.started_at) }) }}</div>
      <div class="small">{{ t('ax.count', { n: detail.count }) }}</div>
      <h4>{{ t('ax.orders') }}</h4>
      <div v-for="o in detail.orders" :key="o.id" class="small">#{{ o.public_no }} · {{ fmtDate(o.created_at) }} · {{ money(o.total, o.currency) }} · {{ t('s.' + o.status) }}</div>
      <div v-if="!detail.orders.length" class="small muted">—</div>
      <template v-if="detail.cases?.length">
        <h4>{{ t('ax.cases') }}</h4>
        <router-link v-for="c in detail.cases" :key="c.id" class="ax-case" :to="{ path: '/admin/assistant', query: { case: c.id } }" data-testid="ax-case">
          <b>{{ c.summary?.title || intentName(c.intent || 'other') }}</b>
          <span class="small muted">{{ fmtDateTime(c.started_at) }} · {{ assistTag(c)?.text || t(c.status === 'done' ? 'ast.st.done' : 'ast.st.answered') }}<template v-if="c.rating"> · {{ t(c.rating === 'good' ? 'ast.good' : 'ast.bad') }}</template></span>
        </router-link>
      </template>
      <template v-if="detail.report_list.length">
        <h4>{{ t('ax.reports') }}</h4>
        <div v-for="r in detail.report_list" :key="r.id" class="ax-rep" :class="{ open: !r.resolved_at }" data-testid="ax-report">
          <b>{{ t(r.reported_by === 'customer' ? 'ax.by_customer' : 'ax.by_store') }}<template v-if="r.staff"> · {{ r.staff }}</template></b>
          <span>{{ t('ch.rp_' + r.reason) }}<template v-if="r.detail">：{{ r.detail }}</template></span>
          <span class="small muted">{{ fmtDateTime(r.created_at) }}<template v-if="r.resolved_at"> · {{ t('ax.resolved', { d: fmtDate(r.resolved_at) }) }}</template></span>
        </div>
        <button v-if="detail.reports" class="btn small" style="justify-self:start" data-testid="ax-resolve" @click="resolve">{{ t('ax.resolve') }}</button>
      </template>
      <h4>{{ t('ax.actions') }}</h4>
      <router-link class="lnk" :to="{ path: '/admin/support', query: { party: 's_' + detail.branch_id } }" data-testid="ax-support-store">{{ t('ax.support_store') }}</router-link>
      <router-link class="lnk" :to="{ path: '/admin/support', query: { party: 'c_' + detail.customer_id } }" data-testid="ax-support-customer">{{ t('ax.support_customer') }}</router-link>
      <button class="btn link bad" data-testid="ax-mute" :data-on="detail.muted || null" @click="mute">{{ t(detail.muted ? 'ax.unmute' : 'ax.mute') }}</button>
      <button class="btn link bad" data-testid="ax-store-toggle" @click="toggleStore">{{ t(detail.chat_enabled ? 'ax.close_store' : 'ax.open_store') }}</button>
    </aside>
  </div>
</template>
