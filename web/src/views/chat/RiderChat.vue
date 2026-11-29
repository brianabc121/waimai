<script setup lang="ts">
// The conversation between a customer and the rider of one order: the
// customer's page (/chat/rider/<order token>) and the rider's
// (/work/chat/<order number>) are this same component.
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { clock } from '../../chat'
import { loadCustomer, loginRoute } from '../../customer'
import { t } from '../../i18n'
import { useLive } from '../../live'
import {
  clientId, riderChat, riderChatBase, riderChatError, riderChatLive, riderChatRead, riderLine, sendRiderImage, sendRiderQuick, sendRiderText,
  type RiderChat, type RiderMsg,
} from '../../riderChat'
import './chatpage.css'
import './chatpane.css'

const props = defineProps<{ order: string; side: 'customer' | 'rider' }>()
const route = useRoute(), router = useRouter()
const base = computed(() => riderChatBase(props.side, props.order))

const info = ref<RiderChat | null>(null)
const list = ref<RiderMsg[]>([])
const error = ref(''), ready = ref(false)
const box = ref<HTMLElement | null>(null)

// What this page is still sending, or could not send: shown after the
// messages the server has, until the server has them too.
interface Pending { client_id: string; kind: 'text' | 'quick' | 'image'; body: string; image?: string; state: 'sending' | 'failed'; error: string; again: () => Promise<RiderMsg> }
const pending = reactive<Pending[]>([])

function toBottom() { void nextTick(() => { if (box.value) box.value.scrollTop = box.value.scrollHeight }) }
function add(more: RiderMsg[]) {
  let grew = false
  for (const m of more) {
    if (list.value.some(x => x.id === m.id)) continue
    list.value.push(m); grew = true
    const i = m.client_id ? pending.findIndex(p => p.client_id === m.client_id) : -1
    if (i >= 0) pending.splice(i, 1)
  }
  if (grew) { list.value.sort((a, b) => a.id - b.id); toBottom() }
}
const lastId = () => list.value.length ? list.value[list.value.length - 1].id : 0

async function load() {
  const v = await riderChat(base.value, lastId())
  info.value = v
  add(v.messages)
  ready.value = true
  if (v.unread > 0 && document.visibilityState === 'visible') void riderChatRead(base.value).catch(() => null)
}
// Hints come over the stream of whoever is signed in; useLive also asks again
// every now and then, so a lost hint only delays a message.
const signedIn = ref(props.side === 'rider')
let live: ReturnType<typeof useLive> | null = null
if (props.side === 'rider') live = useLive(() => riderChatLive('rider'), load)
else live = useLive(() => signedIn.value ? riderChatLive('customer') : null, async () => { if (signedIn.value) await load() })
const failed = computed(() => !ready.value && live?.error.value ? live.error.value : '')

onMounted(async () => {
  if (props.side === 'customer') {
    if (!(await loadCustomer())) { await router.replace(loginRoute(route.fullPath)); return }
    signedIn.value = true
    live?.reconnect()
    await load().catch(e => { error.value = (e as { code?: string }).code === 'NOT_FOUND' ? t('not_found') : (e as Error).message })
  }
  document.title = t(props.side === 'customer' ? 'rc.title' : 'rc.contact_customer')
  // the time left is counted down by asking again: closing is the server's call
  timer = window.setInterval(() => { if (document.visibilityState === 'visible' && info.value?.open && !info.value.delivering) void load().catch(() => null) }, 60000)
})
let timer = 0
onBeforeUnmount(() => clearInterval(timer))

// ---- sending ----
const draft = ref('')
async function deliver(p: Pending) {
  p.state = 'sending'; p.error = ''
  try { add([await p.again()]) } catch (e) {
    p.state = 'failed'; p.error = riderChatError(e)
    void load().catch(() => null) // why it failed may show: closed, or another rider
  }
}
function queue(kind: Pending['kind'], body: string, again: (id: string) => Promise<RiderMsg>, image?: string) {
  const client_id = clientId()
  pending.push({ client_id, kind, body, image, state: 'sending', error: '', again: () => again(client_id) })
  toBottom()
  void deliver(pending[pending.length - 1])
}
function send() {
  const text = draft.value.trim()
  if (!text || !info.value?.can_send) return
  draft.value = ''
  queue('text', text, id => sendRiderText(base.value, text, id))
}
function quick(code: string) { if (info.value?.can_send) queue('quick', code, id => sendRiderQuick(base.value, code, id)) }
function pickImage(e: Event) {
  const input = e.target as HTMLInputElement, files = [...(input.files ?? [])].slice(0, 9)
  input.value = ''
  if (!info.value?.can_send) return
  for (const file of files) queue('image', '', id => sendRiderImage(base.value, file, id), URL.createObjectURL(file))
}
function key(e: KeyboardEvent) {
  if (e.key !== 'Enter' || e.shiftKey || e.isComposing || e.keyCode === 229) return
  e.preventDefault(); send()
}

// ---- showing ----
const mine = (m: RiderMsg) => m.sender === props.side && !m.rider_name
// the last message of mine the other side has read
const lastRead = computed(() => {
  const v = info.value
  if (!v) return 0
  for (let i = list.value.length - 1; i >= 0; i--) {
    const m = list.value[i]
    if (mine(m)) return m.id <= v.peer_read_id ? m.id : 0
  }
  return 0
})
const stamp = (i: number) => i === 0 || Date.parse(list.value[i].sent_at) - Date.parse(list.value[i - 1].sent_at) > 5 * 60 * 1000
const blocked = computed(() => {
  const v = info.value
  return !v || v.can_send ? '' : t(v.why === 'replaced' ? 'rc.replaced' : v.why === 'blocked' ? 'rc.blocked' : 'rc.closed')
})
function goBack() {
  if (window.history.state?.back) router.back()
  else void router.replace(props.side === 'rider' ? '/work' : info.value?.token ? `/o/${info.value.token}` : '/me/messages')
}
</script>

<template>
  <div class="phone chatpage rchat" data-testid="rider-chat" :data-side="side">
    <header class="ch-bar">
      <button :aria-label="t('back')" data-testid="rc-back" @click="goBack">
        <svg viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 5-7 7 7 7" /></svg></button>
      <b v-if="info" class="ch-ttl"><span data-testid="rc-peer">{{ info.peer.name || t(side === 'customer' ? 'rc.rider' : 'rc.customer') }}</span>
        <small>{{ t(side === 'customer' ? 'rc.rider' : 'rc.customer') }} · {{ info.store }} · {{ t('rc.order', { no: info.public_no }) }}</small></b>
      <b v-else>{{ t(side === 'customer' ? 'rc.title' : 'rc.contact_customer') }}</b>
      <span class="right row"><a v-if="info?.peer.phone" class="ch-call" :href="`tel:${info.peer.phone}`" :aria-label="t('rc.call_phone')" :title="t('rc.call_phone')" data-testid="rc-phone">
        <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M6.6 3.5h2.6l1.3 3.6-1.8 1.4a12 12 0 0 0 5.8 5.8l1.4-1.8 3.6 1.3v2.6a2 2 0 0 1-2.2 2A16.500 16.500 0 0 1 4.600 5.700a2 2 0 0 1 2-2.200z" /></svg></a></span>
    </header>
    <div v-if="error || failed" class="banner bad" style="margin:12px" data-testid="rc-error">{{ error || failed }}</div>
    <div v-if="info" class="cpane">
      <div ref="box" class="cp-list" data-testid="rc-list">
        <div class="ch-tip" data-testid="rc-privacy">{{ t('rc.privacy') }}</div>
        <div v-if="info.open && info.delivering" class="ch-tip" data-testid="rc-open-note">{{ t('rc.open_note', { h: info.window_hours }) }}</div>
        <div v-if="!list.length && !pending.length" class="cp-note" data-testid="rc-empty">{{ t(side === 'customer' ? 'rc.start' : 'rc.start_rider') }}</div>
        <template v-for="(m, i) in list" :key="m.id">
          <div v-if="stamp(i)" class="cp-day">{{ clock(m.sent_at) }}</div>
          <div v-if="m.kind === 'event'" class="ch-tip" data-testid="rc-event" :data-code="m.body">{{ t('rc.ev.' + m.body) }}</div>
          <template v-else>
            <div class="cp-msg" :class="{ me: mine(m) }" data-testid="rc-msg" :data-mine="mine(m)" :data-kind="m.kind">
              <div class="cp-bub">
                <a v-if="m.kind === 'image'" class="cp-img" :href="m.url" target="_blank" rel="noopener" data-testid="rc-image"><img :src="m.url" :alt="t('ch.kind_image')" @load="toBottom" /></a>
                <span v-else>{{ riderLine(m.kind, m.body) }}</span>
                <em v-if="m.rider_name" data-testid="rc-was">{{ t('rc.was_rider', { name: m.rider_name }) }}</em>
              </div>
            </div>
            <div v-if="m.id === lastRead" class="cp-state" data-testid="rc-read">{{ t('ch.read') }}</div>
          </template>
        </template>
        <template v-for="p in pending" :key="p.client_id">
          <div class="cp-msg me" :class="{ failed: p.state === 'failed' }" data-testid="rc-msg" data-mine="true" :data-state="p.state">
            <div class="cp-bub" @click="p.state === 'failed' && deliver(p)">
              <span v-if="p.kind === 'image'" class="cp-img"><img :src="p.image" :alt="t('ch.kind_image')" @load="toBottom" /></span>
              <span v-else>{{ riderLine(p.kind, p.body) }}</span>
            </div>
          </div>
          <div v-if="p.state === 'failed'" class="cp-state bad" data-testid="rc-failed" @click="deliver(p)">{{ p.error }} · {{ t('ch.failed') }}</div>
          <div v-else class="cp-state">{{ t('ch.sending') }}</div>
        </template>
        <div v-if="info.open && !info.delivering && info.closes_at" class="ch-tip warn" data-testid="rc-closes">{{ t('rc.closes', { t: clock(info.closes_at) }) }}</div>
      </div>
      <div v-if="blocked" class="cp-blocked" data-testid="rc-blocked">{{ blocked }}</div>
      <template v-else>
        <div class="rc-quick" data-testid="rc-quick" :aria-label="t('rc.quick')">
          <button v-for="q in info.quick" :key="q" type="button" :data-code="q" @click="quick(q)">{{ t('rc.q.' + q) }}</button>
        </div>
        <form class="cp-box" @submit.prevent="send">
          <label class="cp-tool" :title="t('ch.pic')" :aria-label="t('ch.pic')">
            <input type="file" accept="image/*" multiple hidden data-testid="rc-file" @change="pickImage" />
            <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="5" width="18" height="14" rx="2.500" /><circle cx="8.500" cy="10" r="1.600" /><path d="m4 17 5-4.500 4 3.500 3-2.500 4 3.500" /></svg>
          </label>
          <textarea v-model="draft" rows="1" maxlength="1000" :placeholder="t('ch.input')" data-testid="rc-input" @keydown="key"></textarea>
          <button class="btn primary" :disabled="!draft.trim()" data-testid="rc-send">{{ t('ch.send') }}</button>
        </form>
      </template>
    </div>
  </div>
</template>

<style>
.rchat .cp-list > .ch-tip { flex: none; }
.rc-quick { flex: none; display: flex; gap: 8px; overflow-x: auto; padding: 8px 12px; background: #fff; border-top: 1px solid #eee; scrollbar-width: none; }
.rc-quick::-webkit-scrollbar { display: none; }
.rc-quick button { flex: none; border: 1px solid #e2e5e9; background: #f7f8fa; color: var(--ink); border-radius: 16px; padding: 6px 12px; font: inherit; font-size: 13px; cursor: pointer; white-space: nowrap; }
.rc-quick + .cp-box { border-top: 0; padding-top: 2px; }
</style>
