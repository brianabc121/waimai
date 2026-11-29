<script setup lang="ts">
// One conversation: the messages and the box to write in. The customer's chat
// page, the store's message page and the platform's support pages all use it.
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { money, t } from '../../i18n'
import { chat, clock, connect, history, listen, sendImage, sendOrder, sendText, type AssistChoice, type ChatEx, type ChatMsg, type ChatOrder, type Side } from '../../chat'
import { kbSources, sourceLine, type KBSource } from '../../assist'
import AssistCards from './AssistCards.vue'
import type { BrandRef } from '../../types'
import './chatpane.css'

const props = defineProps<{
  peer: string
  self: 'customer' | 'store' | 'platform'
  branchId?: Side // the account this page writes as: the store's branch, or 'platform'
  staff?: { uid: number; name: string }
  peerReadAt: string | null
  blocked?: string // why nothing can be sent, when it cannot
  desk?: boolean // the store desk (wording of the box)
  uploadPath: string // where this conversation's pictures are uploaded
  orders?: ChatOrder[] // the customer's orders with the store: what a card shows and what can be sent
  emptyText?: string // shown before the first message
  brand?: number // sent with each message: the brand whose page the customer is on, or the one a store writes to support about
  brands?: BrandRef[] // the brands the other side's messages can be about, to name them
  brandNote?: string // what the brand line says; the customer wrote to this brand by default
  botOwner?: string // whose assistant writes: "<store> · <assistant>" over its messages
  placeholder?: string // the box's hint, when the page has a better one
}>()
const extra = (): ChatEx | undefined => props.staff || props.brand ? { ...props.staff, ...(props.brand ? { brand: props.brand } : {}) } : undefined
// the brand the other side's message is about, shown where it changes (several brands only)
function brandAt(i: number): BrandRef | null {
  const m = list.value[i]
  if (!props.brands || props.brands.length < 2 || m.mine || !m.brand) return null
  for (let j = i - 1; j >= 0; j--) {
    const p = list.value[j]
    if (!p.mine && p.brand) return p.brand === m.brand ? null : props.brands.find(b => b.id === m.brand) ?? null
  }
  return props.brands.find(b => b.id === m.brand) ?? null
}
const emit = defineEmits<{ seen: []; activity: []; order: [order: ChatOrder]; drafting: [on: boolean] }>()

const list = ref<ChatMsg[]>([])
// the store's desk: where the learnt pieces an assistant's message used came
// from, "学到的 · 小林 11-28 的回复" (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §8.1)
const sources = ref<Record<string, KBSource>>({})
const askedKB = new Set<number>()
watch(() => list.value.flatMap(m => (m.bot && m.kb) || []).join(','), async () => {
  const bid = props.branchId
  if (props.self !== 'store' || typeof bid !== 'number') return
  const fresh = [...new Set(list.value.flatMap(m => (m.bot && m.kb) || []))].filter(id => !askedKB.has(id)).slice(0, 100)
  if (!fresh.length) return
  fresh.forEach(id => askedKB.add(id))
  try { const r = await kbSources(bid, fresh); sources.value = { ...sources.value, ...r.sources } } catch { /* the line is a hint only */ }
})
function learnt(m: ChatMsg): string {
  const s = m.kb?.map(id => sources.value[String(id)]).find(Boolean)
  return s ? sourceLine(s) : ''
}
const end = ref(true), loading = ref(true), error = ref('')
const draft = ref(''), box = ref<HTMLElement | null>(null)
watch(() => !!draft.value.trim(), on => emit('drafting', on))
const readAt = ref(0)
watch(() => props.peerReadAt, v => { readAt.value = Math.max(readAt.value, v ? Date.parse(v) : 0) }, { immediate: true })

function toBottom() { void nextTick(() => { if (box.value) box.value.scrollTop = box.value.scrollHeight }) }
function seen() { if (document.visibilityState === 'visible') emit('seen') }

async function load() {
  loading.value = true; error.value = ''; list.value = []; readAt.value = props.peerReadAt ? Date.parse(props.peerReadAt) : 0
  const peer = props.peer
  try {
    const r = await history(props.branchId, peer)
    if (peer !== props.peer) return
    list.value = r.list; end.value = r.end
    toBottom()
    if (r.list.some(m => !m.mine)) seen()
  } catch (e) { error.value = (e as Error).message }
  loading.value = false
}
async function earlier() {
  const first = list.value[0]
  if (!first) return
  const el = box.value, from = el ? el.scrollHeight : 0
  try {
    const r = await history(props.branchId, props.peer, first.id)
    list.value = [...r.list, ...list.value]; end.value = r.end
    void nextTick(() => { if (el) el.scrollTop = el.scrollHeight - from })
  } catch (e) { error.value = (e as Error).message }
}

// a tap on a button under the assistant's latest message: sent as if typed,
// with what it meant (docs/MESSAGE_ASSISTANT_DESIGN.md §6.1)
function choose(c: AssistChoice) {
  if (props.blocked) return
  const peer = props.peer, branch = props.branchId, ex: ChatEx = { ...(extra() ?? {}), ...(c.a ? { ast: c.a } : {}) }
  list.value.push({ id: 'local-' + Date.now() + Math.random(), mine: true, kind: 'text', text: c.t, at: Date.now(), state: 'sending', retry: () => sendText(branch, peer, c.t, ex) })
  toBottom()
  void deliver(list.value[list.value.length - 1])
}
// say sends a sentence the page wrote ("talk to staff"), with what it means
function say(text: string, more: ChatEx = {}) { choose({ t: text, a: more.ast }) }
const lastBot = computed(() => {
  const m = list.value[list.value.length - 1]
  return m && m.bot && !m.mine ? m.id : '' // the assistant wrote to this side
})
// the line "X took over" where a member of staff first writes after the assistant (the desk only)
function tookOver(i: number): string {
  const m = list.value[i]
  if (props.self === 'customer' || !m.mine || m.bot || m.auto) return ''
  for (let j = i - 1; j >= 0; j--) {
    const p = list.value[j]
    if (p.mine) return p.bot ? (m.staff ? t('ast.taken_line', { name: m.staff }) : t('ast.staff_line')) : ''
  }
  return ''
}
// highlight scrolls to a message and marks it a moment: the "their words"
// link of a request card. Older pages are read for it a few times at most.
const lit = ref('')
async function highlight(id: string): Promise<boolean> {
  for (let n = 0; n < 4 && !list.value.some(m => m.id === id) && !end.value; n++) await earlier()
  if (!list.value.some(m => m.id === id)) return false
  lit.value = id
  await nextTick()
  box.value?.querySelector(`[data-mid="${CSS.escape(id)}"]`)?.scrollIntoView({ block: 'center', behavior: 'smooth' })
  window.setTimeout(() => { if (lit.value === id) lit.value = '' }, 4000)
  return true
}

async function deliver(m: ChatMsg) {
  m.state = 'sending'; m.error = ''
  try {
    const sent = await (m.retry ? m.retry() : sendText(props.branchId, props.peer, m.text, extra()))
    Object.assign(m, sent, { state: 'sent' })
    emit('activity')
  } catch (e) { m.state = 'failed'; m.error = (e as Error).message }
}
function send() {
  const text = draft.value.trim()
  if (!text || props.blocked) return
  const m: ChatMsg = { id: 'local-' + Date.now() + Math.random(), mine: true, kind: 'text', text, at: Date.now(), state: 'sending', staff: props.staff?.name }
  list.value.push(m)
  draft.value = ''
  toBottom()
  void deliver(list.value[list.value.length - 1])
}
function local(kind: 'image' | 'order', more: Partial<ChatMsg>): ChatMsg {
  list.value.push({ id: 'local-' + Date.now() + Math.random(), mine: true, kind, text: '', at: Date.now(), state: 'sending', staff: props.staff?.name, ...more })
  toBottom()
  return list.value[list.value.length - 1]
}
// a picture: shown at once from the device, then uploaded and sent
function pickImage(e: Event) {
  const input = e.target as HTMLInputElement, file = input.files?.[0]
  input.value = ''
  if (!file || props.blocked) return
  const peer = props.peer, branch = props.branchId, path = props.uploadPath, staff = extra()
  void deliver(local('image', { image: URL.createObjectURL(file), retry: () => sendImage(branch, peer, path, file, staff) }))
}
const picking = ref(false)
function pickOrder(o: ChatOrder) {
  picking.value = false
  const peer = props.peer, branch = props.branchId, staff = extra()
  void deliver(local('order', { orderId: o.id, retry: () => sendOrder(branch, peer, o.id, staff) }))
}
const orderOf = (id?: number) => props.orders?.find(o => o.id === id)
// put fills the box (a quick reply), ready to be changed or sent
const input = ref<HTMLTextAreaElement | null>(null)
function put(text: string) { draft.value = text; void nextTick(() => input.value?.focus()) }
const hasDraft = () => !!draft.value.trim()
defineExpose({ put, say, highlight, hasDraft })
// Enter sends on every chat page, Shift+Enter breaks the line; Enter that
// picks a word in a Chinese input method (isComposing, or Safari's 229) is left alone
function key(e: KeyboardEvent) {
  if (e.key !== 'Enter' || e.shiftKey || e.isComposing || e.keyCode === 229) return
  e.preventDefault(); send()
}

let stop = () => {}
const onVisible = () => { if (document.visibilityState === 'visible' && list.value.some(m => !m.mine)) seen() }
onMounted(() => {
  stop = listen((peer, m) => {
    if (peer !== props.peer || list.value.some(x => x.id === m.id)) return
    list.value.push(m)
    toBottom()
    if (!m.mine) seen()
    emit('activity')
  }, peer => { if (peer === props.peer) readAt.value = Date.now() })
  document.addEventListener('visibilitychange', onVisible)
  void load()
})
onBeforeUnmount(() => { stop(); document.removeEventListener('visibilitychange', onVisible) })
watch(() => props.peer, () => void load())
// back on line after a drop: read again what may have been missed
watch(() => chat.state, (now, was) => { if (now === 'on' && (was === 'down' || was === 'kicked')) void load() })

// the last message of mine the other side has read
const lastRead = computed(() => {
  for (let i = list.value.length - 1; i >= 0; i--) {
    const m = list.value[i]
    if (m.mine && m.state === 'sent') return m.at <= readAt.value ? m.id : ''
  }
  return ''
})
const stamp = (i: number) => i === 0 || list.value[i].at - list.value[i - 1].at > 5 * 60 * 1000
</script>

<template>
  <div class="cpane" data-testid="chat-pane" :data-state="chat.state">
    <div v-if="chat.state === 'down' || chat.state === 'kicked'" class="cp-line" data-testid="chat-down">
      {{ t(chat.state === 'kicked' ? 'ch.kicked' : 'ch.down') }}
      <button class="btn link small" @click="connect(branchId).then(load).catch(() => null)">{{ t('ch.retry') }}</button>
    </div>
    <div ref="box" class="cp-list" data-testid="chat-list">
      <slot name="top" />
      <button v-if="!end" class="btn link small cp-more" data-testid="chat-earlier" @click="earlier">{{ t('ch.earlier') }}</button>
      <div v-if="loading" class="cp-note">{{ t('ch.connecting') }}</div>
      <div v-else-if="error" class="banner bad" data-testid="chat-error">{{ error }}</div>
      <div v-else-if="!list.length" class="cp-note" data-testid="chat-empty">{{ emptyText || t(self === 'store' ? 'ch.start_desk' : 'ch.start') }}</div>
      <template v-for="(m, i) in list" :key="m.id">
        <div v-if="stamp(i)" class="cp-day">{{ clock(m.at) }}</div>
        <div v-if="brandAt(i)" class="cp-brand" data-testid="chat-msg-brand"><i :style="{ background: brandAt(i)!.color || '#a02c20' }">{{ brandAt(i)!.name }}</i> {{ brandNote || t('ch.from_brand') }}</div>
        <div v-if="tookOver(i)" class="cp-sys" data-testid="chat-took-over">{{ tookOver(i) }}</div>
        <div v-if="m.bot" class="cp-who" :class="{ me: m.mine }" data-testid="chat-bot-name">{{ botOwner ? botOwner + ' · ' : '' }}{{ m.botName || t('ast.default_name') }}<i>{{ t('ast.ai') }}</i></div>
        <div class="cp-msg" :class="{ me: m.mine, failed: m.state === 'failed', bot: m.bot, lit: lit === m.id }" data-testid="chat-msg" :data-mine="m.mine" :data-state="m.state" :data-bot="m.bot || null" :data-mid="m.id">
          <div class="cp-bub" @click="m.state === 'failed' && deliver(m)">
            <span v-if="m.kind === 'text'">{{ m.text }}</span>
            <a v-else-if="m.kind === 'image'" class="cp-img" :href="m.image" target="_blank" rel="noopener" data-testid="chat-image" @click="m.state === 'failed' && $event.preventDefault()"><img :src="m.image" :alt="t('ch.kind_image')" @load="toBottom" @error="m.kind = 'other'; m.text = t('ch.img_gone')" /></a>
            <button v-else-if="m.kind === 'order'" type="button" class="cp-order" data-testid="chat-order-card" :disabled="!orderOf(m.orderId)" @click.stop="orderOf(m.orderId) && emit('order', orderOf(m.orderId)!)">
              <template v-if="orderOf(m.orderId)">
                <b>{{ t('ch.order_card', { no: orderOf(m.orderId)!.public_no }) }}<i v-if="orderOf(m.orderId)!.brand_name && (brands?.length ?? 0) > 1" class="cp-obrand" data-testid="chat-order-brand" :style="{ background: orderOf(m.orderId)!.brand_color || '#a02c20' }">{{ orderOf(m.orderId)!.brand_name }}</i></b><i class="tag warn">{{ t('s.' + orderOf(m.orderId)!.status) }}</i>
                <small>{{ clock(orderOf(m.orderId)!.created_at) }} · {{ money(orderOf(m.orderId)!.total, orderOf(m.orderId)!.currency) }}</small>
                <small class="go">{{ t('ch.view_order') }}</small>
              </template>
              <b v-else>{{ t('ch.order_gone') }}</b>
            </button>
            <span v-else class="muted">{{ t('ch.other') }}</span>
            <em v-if="m.auto">{{ t('ch.auto') }}</em>
            <em v-else-if="m.staff && (m.mine ? self !== 'customer' : self === 'platform')">{{ m.staff }}</em>
          </div>
        </div>
        <div v-if="m.bot && self === 'store' && learnt(m)" class="cp-learnt" :class="{ me: m.mine }" data-testid="chat-bot-learnt">{{ learnt(m) }}</div>
        <AssistCards v-if="m.bot && m.cards?.length" :cards="m.cards" :go="self === 'customer'" :class="{ me: m.mine }" />
        <div v-if="m.bot && m.forgot" class="cp-sys" data-testid="chat-forgot">{{ t('ast.forgot_line', { time: clock(m.at) }) }}</div>
        <div v-if="m.id === lastBot && m.choices?.length && !blocked" class="cp-choices" data-testid="chat-choices">
          <button v-for="c in m.choices" :key="c.t" type="button" :class="{ main: c.a === 'confirm' }" data-testid="chat-choice" :data-act="c.a || null" @click="choose(c)">{{ c.t }}</button>
        </div>
        <div v-if="m.id === lastBot && m.picker && orders?.length && !blocked" class="cp-picks" data-testid="chat-bot-orders">
          <small>{{ t('ast.pick_order') }}</small>
          <button v-for="o in orders.slice(0, 3)" :key="o.id" type="button" data-testid="chat-bot-order" @click="pickOrder(o)">
            <b>#{{ o.public_no }}</b><span class="small muted">{{ clock(o.created_at) }}</span><span class="tag warn">{{ t('s.' + o.status) }}</span>
          </button>
        </div>
        <div v-if="m.state === 'failed'" class="cp-state bad" data-testid="chat-failed" @click="deliver(m)">{{ m.error || t('ch.failed') }} · {{ t('ch.failed') }}</div>
        <div v-else-if="m.state === 'sending'" class="cp-state">{{ t('ch.sending') }}</div>
        <div v-else-if="m.id === lastRead" class="cp-state" data-testid="chat-read">{{ t('ch.read') }}</div>
      </template>
    </div>
    <slot name="above" />
    <div v-if="blocked" class="cp-blocked" data-testid="chat-blocked">{{ blocked }}</div>
    <div v-if="picking && !blocked" class="cp-orders" data-testid="chat-order-picker">
      <div class="row between"><b>{{ t('ch.pick_order') }}</b><button type="button" class="btn link small" @click="picking = false">{{ t('close') }}</button></div>
      <div v-if="!orders?.length" class="small muted">{{ t('ch.no_orders_here') }}</div>
      <button v-for="o in orders ?? []" :key="o.id" type="button" data-testid="chat-order-pick" @click="pickOrder(o)">
        <b>#{{ o.public_no }}</b><span v-if="o.store_name" class="small">{{ o.brand_name || o.store_name }}</span><span class="tag warn">{{ t('s.' + o.status) }}</span><span class="small muted">{{ clock(o.created_at) }} · {{ money(o.total, o.currency) }}</span>
      </button>
    </div>
    <form v-if="!blocked" class="cp-box" @submit.prevent="send">
      <label class="cp-tool" :title="t('ch.pic')" :aria-label="t('ch.pic')">
        <input type="file" accept="image/*" hidden data-testid="chat-file" @change="pickImage" />
        <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="5" width="18" height="14" rx="2.500" /><circle cx="8.500" cy="10" r="1.600" /><path d="m4 17 5-4.500 4 3.500 3-2.500 4 3.500" /></svg>
      </label>
      <button type="button" class="cp-tool" :title="t('ch.send_order')" :aria-label="t('ch.send_order')" data-testid="chat-order-btn" @click="picking = !picking">
        <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M6 3.500h12v17l-3-2-3 2-3-2-3 2z" /><path d="M9 8.500h6M9 12.500h6" /></svg>
      </button>
      <textarea ref="input" v-model="draft" rows="1" maxlength="1000" :placeholder="placeholder || t(desk ? 'ch.input_desk' : 'ch.input')" data-testid="chat-input" @keydown="key"></textarea>
      <button class="btn primary" :disabled="!draft.trim()" data-testid="chat-send">{{ t('ch.send') }}</button>
    </form>
  </div>
</template>
