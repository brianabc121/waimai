<script setup lang="ts">
// The call in progress, over whatever page is open: full screen, or shrunk to
// a floating button that can be dragged out of the way, so that the customer
// can look at the order and the rider at the map while they talk
// (docs/RIDER_CHAT_DESIGN.md §9). It sits beside the router's view, so moving
// between pages does not end the call.
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { customer, loadCustomer } from '../../customer'
import { t } from '../../i18n'
import { answerCall, callChat, callResult, calls, endCall, retryMedia, setMuted, watchCalls } from '../../riderCall'
import { mmss } from '../../riderChat'
import { session } from '../../session'
import { popped } from '../../imPop'

const route = useRoute(), router = useRouter()

// Who could be called here: the rider on the workbench, the signed-in
// customer everywhere else on the customer's side. Nobody in the back office,
// and nobody in the messages' window: the page under it takes the calls (imPop.ts).
const side = computed(() => {
  if (popped) return ''
  const p = route.path
  if (p.startsWith('/work')) return session.user ? 'rider' : ''
  if (/^\/(merchant|admin|login|screen|kitchen)(\/|$)/.test(p)) return ''
  return customer.verified ? 'customer' : ''
})
watch(side, s => watchCalls(s), { immediate: true })
onMounted(() => {
  // a browser that has talked to a rider before is asked who it is on any page
  let known = false
  try { known = localStorage.getItem('rc.customer') === '1' } catch { /* private mode */ }
  if (known && !customer.loaded && !route.path.startsWith('/work')) void loadCustomer()
})
onBeforeUnmount(() => watchCalls(''))

const call = computed(() => calls.call)
const status = computed(() => {
  const c = call.value
  if (!c) return ''
  if (c.state === 'ended') return callResult(c.result, c.mine, c.sec)
  if (c.state === 'ringing') return t(c.mine ? 'rc.call_calling' : 'rc.call_incoming')
  return mmss(calls.spoken)
})
const trouble = computed(() => {
  if (!call.value || call.value.state === 'ended') return ''
  if (calls.media === 'connecting' && call.value.state === 'active') return t('rc.call_connecting')
  return calls.media === 'no_mic' ? t('rc.call_no_mic') : calls.media === 'weak' ? t('rc.call_weak') : calls.media === 'failed' ? t('rc.call_failed') : ''
})
const role = (c: { peer_role: string }) => t(c.peer_role === 'rider' ? 'rc.rider' : 'rc.customer')
function toChat() {
  const c = call.value
  if (!c) return
  calls.small = true
  const to = callChat(c)
  if (route.path !== to) void router.push(to)
}

// ---- the floating button: dragged with a finger, kept inside the screen ----
const pos = reactive({ x: -1, y: 96 })
const bubble = ref<HTMLElement | null>(null)
let drag: { dx: number; dy: number; moved: boolean } | null = null
function clamp() {
  const w = bubble.value?.offsetWidth ?? 120, h = bubble.value?.offsetHeight ?? 44
  if (pos.x < 0) pos.x = window.innerWidth - w - 12
  pos.x = Math.min(Math.max(8, pos.x), window.innerWidth - w - 8)
  pos.y = Math.min(Math.max(8, pos.y), window.innerHeight - h - 8)
}
function down(e: PointerEvent) {
  clamp()
  drag = { dx: e.clientX - pos.x, dy: e.clientY - pos.y, moved: false }
  ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
}
function move(e: PointerEvent) {
  if (!drag) return
  const x = e.clientX - drag.dx, y = e.clientY - drag.dy
  if (Math.abs(x - pos.x) + Math.abs(y - pos.y) > 4) drag.moved = true
  if (drag.moved) { pos.x = x; pos.y = y; clamp() }
}
function up() {
  const moved = drag?.moved
  drag = null
  if (!moved) calls.small = false
  else pos.x = pos.x + (bubble.value?.offsetWidth ?? 120) / 2 < window.innerWidth / 2 ? 8 : window.innerWidth // snaps to the nearer edge
  clamp()
}
watch(() => calls.small, s => { if (s) window.requestAnimationFrame(clamp) })
window.addEventListener('resize', clamp)
onBeforeUnmount(() => window.removeEventListener('resize', clamp))
</script>

<template>
  <template v-if="call">
    <button v-if="calls.small" ref="bubble" type="button" class="call-bubble" :class="call.state" :style="{ left: pos.x + 'px', top: pos.y + 'px', visibility: pos.x < 0 ? 'hidden' : 'visible' }"
      :aria-label="t('rc.call_open')" data-testid="call-bubble" data-help-quiet :data-state="call.state" @pointerdown="down" @pointermove="move" @pointerup="up" @pointercancel="drag = null">
      <svg viewBox="0 0 24 24" width="20" height="20" fill="currentColor"><path d="M6.6 3.5h2.6l1.3 3.6-1.8 1.4a12 12 0 0 0 5.800 5.800l1.4-1.800 3.600 1.300v2.600a2 2 0 0 1-2.200 2A16.500 16.500 0 0 1 4.600 5.700a2 2 0 0 1 2-2.200z" /></svg>
      <span>{{ status }}</span>
    </button>
    <div v-else class="call-full" role="dialog" aria-modal="true" :aria-label="t('rc.call')" data-testid="call-full" :data-state="call.state" :data-media="calls.media">
      <header>
        <button v-if="call.state !== 'ended'" type="button" class="call-top" :aria-label="t('rc.call_min')" :title="t('rc.call_min')" data-testid="call-min" @click="calls.small = true">
          <svg viewBox="0 0 24 24" width="26" height="26" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 14h6v6M20 10h-6V4M14 10l7-7M3 21l7-7" /></svg>
        </button>
        <button v-if="call.state !== 'ended'" type="button" class="call-top end" data-testid="call-chat" @click="toChat">{{ t('rc.history') }}</button>
      </header>
      <div class="call-who">
        <div class="call-face" :class="{ ring: call.state === 'ringing' }">{{ (call.peer || role(call)).slice(0, 1) }}</div>
        <b data-testid="call-peer">{{ call.peer || role(call) }}</b>
        <small>{{ role(call) }} · {{ call.store }} · {{ t('rc.order', { no: call.public_no }) }}</small>
        <p class="call-status" data-testid="call-status">{{ status }}</p>
        <p v-if="trouble" class="call-trouble" data-testid="call-trouble">{{ trouble }}
          <button v-if="calls.media === 'failed'" type="button" data-testid="call-retry" @click="retryMedia">{{ t('rc.call_retry') }}</button></p>
      </div>
      <footer v-if="call.state === 'ringing' && !call.mine">
        <button type="button" class="call-btn red" :disabled="calls.busy" data-testid="call-decline" @click="endCall">
          <i><svg viewBox="0 0 24 24" width="30" height="30" fill="currentColor"><path d="M3.300 14.300a13.500 13.500 0 0 1 17.400 0l-1.800 2.600-3.400-1.400v-2.400a9 9 0 0 0-7 0v2.400l-3.400 1.400z" /></svg></i>{{ t('rc.call_decline') }}</button>
        <button type="button" class="call-btn green" :disabled="calls.busy" data-testid="call-accept" @click="answerCall">
          <i><svg viewBox="0 0 24 24" width="28" height="28" fill="currentColor"><path d="M6.6 3.5h2.6l1.3 3.6-1.8 1.4a12 12 0 0 0 5.800 5.800l1.4-1.800 3.600 1.300v2.600a2 2 0 0 1-2.200 2A16.500 16.500 0 0 1 4.600 5.700a2 2 0 0 1 2-2.200z" /></svg></i>{{ t('rc.call_accept') }}</button>
      </footer>
      <footer v-else-if="call.state !== 'ended'">
        <button v-if="call.state === 'active'" type="button" class="call-btn" :class="{ on: calls.muted }" :aria-pressed="calls.muted" data-testid="call-mute" @click="setMuted(!calls.muted)">
          <i><svg viewBox="0 0 24 24" width="26" height="26" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="9" y="3" width="6" height="11" rx="3" /><path d="M5.500 11a6.500 6.500 0 0 0 13 0M12 17.500V21" /><path v-if="calls.muted" d="M4 4l16 16" /></svg></i>{{ t(calls.muted ? 'rc.call_unmute' : 'rc.call_mute') }}</button>
        <button type="button" class="call-btn red" :disabled="calls.busy" data-testid="call-hangup" @click="endCall">
          <i><svg viewBox="0 0 24 24" width="30" height="30" fill="currentColor"><path d="M3.300 14.300a13.500 13.500 0 0 1 17.400 0l-1.800 2.600-3.400-1.400v-2.400a9 9 0 0 0-7 0v2.400l-3.400 1.400z" /></svg></i>{{ t('rc.call_hangup') }}</button>
      </footer>
      <footer v-else></footer>
    </div>
  </template>
</template>

<style>
.call-full { position: fixed; inset: 0; z-index: 3000; display: flex; flex-direction: column; color: #fff; background: linear-gradient(180deg, #2b2f38, #14161b);
  padding: calc(10px + env(safe-area-inset-top)) 16px calc(28px + env(safe-area-inset-bottom)); }
.call-full header { display: flex; justify-content: space-between; align-items: center; min-height: 44px; }
.call-top { border: 0; background: rgba(255,255,255,.12); color: #fff; min-width: 44px; height: 44px; border-radius: 22px; display: grid; place-items: center; cursor: pointer; font: inherit; font-size: 14px; padding: 0 12px; }
.call-who { flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 8px; text-align: center; min-height: 0; }
.call-who b { font-size: 24px; font-weight: 600; overflow-wrap: anywhere; }
.call-who small { opacity: .7; font-size: 13px; }
.call-face { width: 96px; height: 96px; border-radius: 50%; background: rgba(255,255,255,.14); display: grid; place-items: center; font-size: 40px; margin-bottom: 8px; }
.call-face.ring { animation: call-ring 1.6s infinite; }
@keyframes call-ring { 0% { box-shadow: 0 0 0 0 rgba(255,255,255,.35); } 100% { box-shadow: 0 0 0 26px rgba(255,255,255,0); } }
.call-status { margin: 10px 0 0; font-size: 17px; font-variant-numeric: tabular-nums; }
.call-trouble { margin: 4px 0 0; font-size: 13px; color: #ffd28a; max-width: 320px; }
.call-trouble button { border: 1px solid currentColor; background: none; color: inherit; border-radius: 12px; padding: 2px 10px; font: inherit; margin-inline-start: 6px; cursor: pointer; }
.call-full footer { display: flex; justify-content: space-evenly; align-items: flex-start; min-height: 104px; }
.call-btn { border: 0; background: none; color: #fff; font: inherit; font-size: 13px; display: grid; justify-items: center; gap: 8px; cursor: pointer; min-width: 88px; padding: 0; }
.call-btn i { width: 68px; height: 68px; border-radius: 50%; background: rgba(255,255,255,.16); display: grid; place-items: center; }
.call-btn.on i { background: #fff; color: #14161b; }
.call-btn.red i { background: #e5484d; }
.call-btn.green i { background: #2fa84f; }
.call-btn:disabled { opacity: .6; }
.call-bubble { position: fixed; z-index: 3000; display: flex; align-items: center; gap: 6px; border: 0; border-radius: 22px; height: 44px; padding: 0 14px 0 12px; background: #2fa84f; color: #fff;
  font: inherit; font-size: 14px; font-variant-numeric: tabular-nums; box-shadow: 0 6px 20px rgba(0,0,0,.28); cursor: grab; touch-action: none; user-select: none; -webkit-user-select: none; max-width: 70vw; }
.call-bubble span { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.call-bubble.ringing { animation: call-pulse 1s infinite; }
@keyframes call-pulse { 50% { opacity: .55; } }
.call-bubble.ended { background: #5b6470; }
@media (prefers-reduced-motion: reduce) { .call-face.ring, .call-bubble.ringing { animation: none; } }
</style>
