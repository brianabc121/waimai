<script setup lang="ts">
// Conversations between customers and riders, for the platform to read
// (docs/RIDER_CHAT_DESIGN.md §7.2). Nothing can be written from here; each
// opening of a conversation is written to the audit trail. The platform can
// deal with what was reported and stop a rider from using the chat at all.
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { get } from '../../api'
import { latest } from '../../retry'
import { day } from '../../chat'
import { extend, t } from '../../i18n'
import type { RiderMsg } from '../../riderChat'
import {
  adminRiderChat, adminRiderChatOff, adminRiderChatResolve, adminRiderChats, deskLastLine, deskStats,
  type AdminRiderChat, type RiderChatList,
} from '../../riderChatDesk'
import RiderChatLog from '../chat/RiderChatLog.vue'
import ChatKinds from './ChatKinds.vue'
import Pager from './Pager.vue'
import { fmtDate, fmtDateTime } from './util'
import './adminchats.css'

extend({
  'axr.search': ['搜索订单编号、店内单号、顾客、骑手', 'Search order ID, store order no., customer or rider'],
  'axr.note': ['平台只能查看，不能代替顾客或骑手发消息。每次打开会话都会记进“操作记录”。', 'The platform can only read. Every time a conversation is opened it is written to the audit trail.'],
  'axr.by_customer': ['顾客举报骑手', 'Customer reported the rider'], 'axr.by_rider': ['骑手举报顾客', 'Rider reported the customer'],
  'axr.rider_off': ['禁止这个骑手使用聊天', 'Stop this rider from using the chat'], 'axr.rider_on': ['恢复这个骑手的聊天', 'Let this rider use the chat again'],
  'axr.rider_off_confirm': ['禁止后，这个骑手在所有订单上都不能再给顾客发消息和打语音电话，聊天记录仍然可以查看。确定吗？', 'This rider will not be able to message or call customers on any order. Their conversations stay readable. Continue?'],
  'axr.chat_off': ['骑手聊天已禁止', 'Rider chat stopped'],
  'axr.read_c': ['顾客 已读 {t}', 'Customer read it {t}'], 'axr.read_r': ['骑手 已读 {t}', 'Rider read it {t}'], 'axr.unread': ['对方未读', 'Not read yet'],
})
// under each message: when the other side read it (docs/READ_RECEIPT_DESIGN.md §10)
const readText = (m: RiderMsg) => !m.read ? t('axr.unread') : t(m.sender === 'rider' ? 'axr.read_c' : 'axr.read_r', { t: fmtDateTime(m.read.at) })

const SIZE = 20
const route = useRoute(), router = useRouter()
const ask = reactive({ q: '', state: '' as '' | 'active' | 'closed', missed: false, reported: false, branch_id: 0, page: 1 })
const list = ref<RiderChatList | null>(null)
const stores = ref<{ id: number; name: string }[]>([])
const error = ref('')
const selectedId = computed(() => Number(route.query.order) || 0)
const detail = ref<AdminRiderChat | null>(null)
const msgs = ref<RiderMsg[]>([])
const stats = computed(() => deskStats(msgs.value))

const lists = latest()
async function load() {
  const mine = lists.next()
  try { const r = await adminRiderChats({ ...ask, page_size: SIZE }); if (!mine()) return; list.value = r; error.value = '' }
  catch (e) { if (mine()) error.value = (e as Error).message }
}
let typing = 0
watch(() => ask.q, () => { clearTimeout(typing); typing = window.setTimeout(() => { ask.page = 1; void load() }, 300) })
watch(() => [ask.state, ask.missed, ask.reported, ask.branch_id], () => { ask.page = 1; void load() })

// opening one conversation while another is still on its way: only the answer
// for the row picked last is shown (codex review 979ad91, M7)
const opens = latest()
async function open(id: number) {
  const mine = opens.next()
  detail.value = null; msgs.value = []
  if (!id) return
  try {
    const d = await adminRiderChat(id)
    if (!mine() || selectedId.value !== id) return
    detail.value = d; msgs.value = d.messages
  } catch (e) { if (mine()) error.value = (e as Error).message }
}
// the buttons act on the conversation that is both shown and picked
function shown(): AdminRiderChat | null {
  const d = detail.value
  return d && d.order_id === selectedId.value ? d : null
}
// newer messages while the page is open; asking again is not written down
async function newer() {
  const d = shown()
  if (!d || document.hidden) return
  const turn = opens.next()
  try {
    const v = await adminRiderChat(d.order_id, msgs.value[msgs.value.length - 1]?.id ?? 0, d.now)
    if (!turn() || detail.value?.order_id !== d.order_id) return
    const seen = new Set(msgs.value.map(m => m.id))
    // recalled and reacted to since the last read (review 58fcf7d L40)
    const changed = new Map((v.changed ?? []).map(m => [m.id, m]))
    msgs.value = [...msgs.value.map(m => changed.get(m.id) ?? m), ...v.messages.filter(m => !seen.has(m.id))]
    if (v.translations) for (const m of msgs.value) if (v.translations[m.id]) m.tr = v.translations[m.id]
    detail.value = { ...v, messages: [] }
  } catch { /* the next round tries again */ }
}
watch(selectedId, id => void open(id), { immediate: true })

async function resolve() {
  const d = shown()
  if (!d) return
  await adminRiderChatResolve(d.order_id).then(async () => { if (selectedId.value === d.order_id) await open(d.order_id); void load() }, e => { error.value = e.message })
}
async function riderOff() {
  const d = shown()
  if (!d) return
  if (!d.chat_off && !confirm(t('axr.rider_off_confirm'))) return
  const off = !d.chat_off
  await adminRiderChatOff(d.order_id, off).then(() => { if (detail.value?.order_id === d.order_id) detail.value.chat_off = off }, e => { error.value = e.message })
}
const state = (s: string, closes: string | null) => s === 'open' && closes ? t('rcd.st_open', { t: day(closes) }) : t('rcd.st_' + s)
const curState = computed(() => {
  const v = detail.value
  return v ? state(v.delivering ? 'delivering' : v.open ? 'open' : 'closed', v.closes_at) : ''
})

let timer = 0
onMounted(async () => {
  void load()
  timer = window.setInterval(() => { void newer() }, 8000)
  stores.value = await get<{ branches: { id: number; name: string }[] }>('/admin/branches').then(r => r.branches, () => [])
})
onBeforeUnmount(() => { clearInterval(timer); clearTimeout(typing) })
</script>

<template>
  <div class="axc" :class="{ picked: !!selectedId }" data-testid="admin-rider-chats">
    <aside class="ax-list">
      <ChatKinds here="rider" />
      <div class="ax-search"><input v-model="ask.q" type="search" :placeholder="t('axr.search')" data-testid="axr-search" /></div>
      <div class="ax-filters">
        <button :class="{ on: !ask.state && !ask.missed && !ask.reported }" @click="ask.state = ''; ask.missed = ask.reported = false">{{ t('ax.all') }}<template v-if="list"> {{ list.total }}</template></button>
        <button :class="{ on: ask.state === 'active' }" data-testid="axr-active" @click="ask.state = ask.state === 'active' ? '' : 'active'">{{ t('rcd.f_active') }}</button>
        <button :class="{ on: ask.missed }" data-testid="axr-missed" @click="ask.missed = !ask.missed">{{ t('rcd.f_missed') }}</button>
        <button v-if="list && (list.reported || ask.reported)" :class="{ on: ask.reported }" class="rep" data-testid="axr-reported" @click="ask.reported = !ask.reported">{{ t('ax.reported') }} {{ list.reported }}</button>
        <select v-model.number="ask.branch_id" data-testid="axr-store">
          <option :value="0">{{ t('ax.all_stores') }}</option>
          <option v-for="s in stores" :key="s.id" :value="s.id">{{ s.name }}</option>
        </select>
      </div>
      <div v-if="error" class="banner bad" style="margin:10px">{{ error }}</div>
      <div v-if="list && !list.chats.length" class="ax-empty" data-testid="axr-empty">{{ t('rcd.none') }}</div>
      <button v-for="r in list?.chats ?? []" :key="r.order_id" class="ax-row" :class="{ on: r.order_id === selectedId }" data-testid="axr-row" :data-order="r.public_no" @click="router.push({ query: { order: r.order_id } })">
        <span class="ax-ava">{{ (r.branch || '?').slice(0, 1) }}</span>
        <span class="grow">
          <span class="row between"><b>#{{ r.public_no }} · {{ r.store }}</b><span class="small muted">{{ day(r.last_at) }}</span></span>
          <span class="small">{{ r.customer || t('rc.customer') }} ↔ {{ r.rider }}</span>
          <span class="last">{{ deskLastLine(r) }}</span>
          <span class="row" style="gap:6px">
            <span class="tag" :class="{ warn: r.state !== 'closed' }">{{ state(r.state, r.closes_at) }}</span>
            <span class="tag">{{ t('ax.n_msgs', { n: r.count }) }}</span>
            <span v-if="r.missed" class="tag bad">{{ t('rcd.missed_n', { n: r.missed }) }}</span>
            <span v-if="r.reports" class="tag bad" data-testid="axr-row-reports">{{ t('ax.n_reports', { n: r.reports }) }}</span>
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
          <b data-testid="axr-title">#{{ detail.public_no }} · {{ detail.customer?.name || t('rc.customer') }} ↔ {{ detail.rider?.name }}</b><span class="tag">{{ t('ax.read_only') }}</span>
        </header>
        <RiderChatLog :messages="msgs" :customer="detail.customer?.name || t('rc.customer')" :rider="detail.rider?.name || ''" :side="{ kind: 'platform' }" :stickers="detail.stickers" :read-text="readText" />
        <div class="ax-note">{{ t('axr.note') }}</div>
      </template>
    </section>

    <aside v-if="detail" class="ax-info" data-testid="axr-info">
      <h4>{{ t('ax.store') }}</h4>
      <div>{{ detail.store }}</div>
      <div class="small muted">#{{ detail.public_no }} · {{ curState }}</div>
      <h4>{{ t('ax.customer') }}</h4>
      <div>{{ detail.customer?.name || t('rc.customer') }}</div><div class="small muted" data-testid="axr-customer-phone">{{ detail.customer?.phone }}</div>
      <h4>{{ t('rcd.rider') }}</h4>
      <div>{{ detail.rider?.name }} <span v-if="detail.chat_off" class="tag bad" data-testid="axr-chat-off">{{ t('axr.chat_off') }}</span></div>
      <div class="small muted">{{ detail.rider?.phone }}</div>
      <h4>{{ t('ax.about') }}</h4>
      <div class="small">{{ t('rcd.stat_msgs', { a: stats.customer, b: stats.rider }) }}</div>
      <div class="small">{{ t('rcd.stat_calls', { n: stats.calls, m: stats.missed }) }}</div>
      <template v-if="detail.reports.length">
        <h4>{{ t('ax.reports') }}</h4>
        <div v-for="r in detail.reports" :key="r.id" class="ax-rep" :class="{ open: !r.resolved_at }" data-testid="axr-report">
          <b>{{ t(r.reported_by === 'customer' ? 'axr.by_customer' : 'axr.by_rider') }}</b>
          <span>{{ t('ch.rp_' + r.reason) }}<template v-if="r.detail">：{{ r.detail }}</template></span>
          <span class="small muted">{{ fmtDateTime(r.created_at) }}<template v-if="r.resolved_at"> · {{ t('ax.resolved', { d: fmtDate(r.resolved_at) }) }}</template></span>
        </div>
        <button v-if="detail.reports.some(r => !r.resolved_at)" class="btn small" style="justify-self:start" data-testid="axr-resolve" @click="resolve">{{ t('ax.resolve') }}</button>
      </template>
      <h4>{{ t('ax.actions') }}</h4>
      <button class="btn link bad" data-testid="axr-rider-off" :data-on="detail.chat_off || null" @click="riderOff">{{ t(detail.chat_off ? 'axr.rider_on' : 'axr.rider_off') }}</button>
    </aside>
  </div>
</template>
