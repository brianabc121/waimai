<script setup lang="ts">
// The location link a store sends a customer (docs/MANUAL_ADDRESS_DESIGN.md
// §7.2): no account, the store's name and logo only (links get forwarded, so
// nothing of the order is shown). ① the map, as the customer's own address
// map (PlacePicker); ② the unit and a word for the rider, both optional;
// ③ sent. Within the 2 hours it may be sent again: the store sees the change.
import { computed, onMounted, ref } from 'vue'
import { ApiError, get, post } from '../api'
import { extend, t } from '../i18n'
import type { Picked } from '../picked'
import LangButton from './LangButton.vue'
import PlacePicker from './PlacePicker.vue'

const props = defineProps<{ token: string }>()

interface Answer { lat: number; lng: number; acc?: number; name?: string; address?: string; place_id?: string; unit?: string; note?: string }
interface Ask { state: 'open' | 'expired' | 'closed'; store_name: string; logo_url: string; lat: number | null; lng: number | null; expires_at: string; answer?: Answer | null }

const ask = ref<Ask | null>(null)
const missing = ref(false)
const step = ref<'map' | 'form' | 'sent'>('map')
const at = ref<Picked | null>(null)
const unit = ref(''), note = ref('')
const sending = ref(false), error = ref('')

const path = `/place-requests/${encodeURIComponent(props.token)}`
onMounted(async () => {
  try {
    ask.value = await get<Ask>(path)
    const a = ask.value.answer
    if (a) {
      at.value = { lat: a.lat, lng: a.lng, name: a.name ?? '', address: a.address ?? '', place_id: a.place_id ?? '' }
      unit.value = a.unit ?? ''; note.value = a.note ?? ''
      step.value = 'sent'
    }
  } catch (e) { if (e instanceof ApiError && e.status === 404) missing.value = true; else error.value = t('pl.failed') }
})

const store = computed(() => ask.value?.store_name ?? '')
const shop = computed(() => ask.value?.lat != null && ask.value.lng != null ? { lat: ask.value.lat, lng: ask.value.lng, name: store.value } : null)
const start = computed(() => at.value ? { lat: at.value.lat, lng: at.value.lng } : null)
const placeLine = computed(() => at.value ? at.value.name || at.value.address || `${at.value.lat.toFixed(5)}, ${at.value.lng.toFixed(5)}` : '')
const placeSub = computed(() => at.value && at.value.name && at.value.address ? at.value.address : '')

function picked(p: Picked) { at.value = p; step.value = 'form'; window.scrollTo(0, 0) }

async function send() {
  if (!at.value) return
  sending.value = true; error.value = ''
  try {
    ask.value = await post<Ask>(path, { lat: at.value.lat, lng: at.value.lng, name: at.value.name, address: at.value.address,
      place_id: at.value.place_id ?? '', unit: unit.value.trim(), note: note.value.trim() })
    step.value = 'sent'
  } catch (e) {
    if (e instanceof ApiError && e.code === 'LINK_EXPIRED' && ask.value) ask.value.state = 'expired'
    else if (e instanceof ApiError && e.code === 'LINK_CLOSED' && ask.value) ask.value.state = 'closed'
    else error.value = e instanceof ApiError && e.code === 'PLACE_TOO_FAR' ? t('pl.too_far') : t('pl.failed')
  } finally { sending.value = false }
}

extend({
  'pl.title': ['{store} 请你确认送餐位置', '{store} asks where to deliver'],
  'pl.unit': ['门牌号（选填）', 'Unit, floor (optional)'],
  'pl.unit_ph': ['几栋几楼几号', 'Tower, floor, unit'],
  'pl.note': ['给骑手的话（选填）', 'For the rider (optional)'],
  'pl.note_ph': ['比如：蓝色铁门，到了按门铃', 'e.g. Blue gate, ring the bell'],
  'pl.only': ['只发给{store}，用来送这一单。', 'Only {store} gets this, to deliver your order.'],
  'pl.send': ['发给商家', 'Send to the store'],
  'pl.change': ['改位置', 'Change'],
  'pl.sent': ['已发给 {store}', 'Sent to {store}'],
  'pl.sent_hint': ['可以关掉这个页面了。要改位置，2 小时内再点开链接就行。', 'You can close this page. To change it, open the link again within 2 hours.'],
  'pl.expired': ['链接已过期，请联系商家', 'This link has expired. Please contact the store.'],
  'pl.closed': ['骑手已经取餐，要改位置请打电话给商家', 'The rider has your order. Call the store to change where it goes.'],
  'pl.missing': ['链接不对，请联系商家', 'This link is not right. Please contact the store.'],
  'pl.too_far': ['这个位置离商家太远了，请再看一下', 'That is too far from the store. Please check the spot.'],
  'pl.failed': ['没有发出去，请再试一次', 'Could not send. Please try again.'],
})
</script>

<template>
  <div class="plq warm" data-testid="place-ask">
    <div v-if="missing" class="plq-end" data-testid="pl-missing"><b>{{ t('pl.missing') }}</b></div>
    <div v-else-if="!ask" class="plq-end muted">{{ error || t('loading') }}</div>
    <template v-else>
      <PlacePicker v-if="ask.state === 'open' && step === 'map'" kind="address" :shop="shop" :start="start" :name="at?.name"
        :heading="t('pl.title', { store })" no-back @done="picked" />
      <template v-else>
        <header class="plq-head">
          <img v-if="ask.logo_url" :src="ask.logo_url" alt="" class="plq-logo" />
          <span v-else class="plq-logo plq-mono">{{ [...store][0] }}</span>
          <b data-testid="pl-title">{{ t('pl.title', { store }) }}</b>
          <LangButton class="plq-lang" />
        </header>
        <div v-if="ask.state === 'expired'" class="plq-end" data-testid="pl-expired"><b>{{ t('pl.expired') }}</b></div>
        <div v-else-if="ask.state === 'closed'" class="plq-end" data-testid="pl-closed"><b>{{ t('pl.closed') }}</b></div>
        <main v-else-if="step === 'form'" class="plq-body">
          <div class="plq-place" data-testid="pl-place">
            <span class="grow"><b>{{ placeLine }}</b><small v-if="placeSub">{{ placeSub }}</small></span>
            <button type="button" class="btn small" data-testid="pl-change" @click="step = 'map'">{{ t('pl.change') }}</button>
          </div>
          <label class="plq-f">{{ t('pl.unit') }}<input v-model="unit" class="inp" maxlength="100" :placeholder="t('pl.unit_ph')" data-testid="pl-unit" /></label>
          <label class="plq-f">{{ t('pl.note') }}<input v-model="note" class="inp" maxlength="200" :placeholder="t('pl.note_ph')" data-testid="pl-note" /></label>
          <p class="muted small">{{ t('pl.only', { store }) }}</p>
          <p v-if="error" class="banner warn small">{{ error }}</p>
          <div class="plq-foot"><button type="button" class="plq-go" :disabled="sending" data-testid="pl-send" @click="send">{{ t('pl.send') }}</button></div>
        </main>
        <main v-else class="plq-body plq-sent" data-testid="pl-sent">
          <span class="plq-ok" aria-hidden="true"><svg viewBox="0 0 24 24" width="40" height="40"><path d="M5 12.5l4.5 4.5L19 7.5" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round" /></svg></span>
          <b class="plq-h">{{ t('pl.sent', { store }) }}</b>
          <p class="muted">{{ t('pl.sent_hint') }}</p>
          <div class="plq-place">
            <span class="grow"><b>{{ placeLine }}</b><small v-if="unit || note">{{ [unit, note].filter(Boolean).join(' · ') }}</small></span>
            <button type="button" class="btn small" data-testid="pl-again" @click="step = 'map'">{{ t('pl.change') }}</button>
          </div>
        </main>
      </template>
    </template>
  </div>
</template>

<style scoped>
.plq { min-height: 100vh; background: var(--paper, #fffaf2); color: var(--ink, #2b1d14); }
.plq-head { display: flex; align-items: center; gap: 10px; padding: 14px 16px; border-bottom: 1px solid #f1e8da; background: #fffdf8; }
.plq-head b { font-size: 16px; flex: 1; min-width: 0; }
.plq-logo { width: 32px; height: 32px; border-radius: 50%; object-fit: cover; flex: none; }
.plq-mono { display: grid; place-items: center; background: var(--red, #8f251b); color: #fff; font-weight: 700; }
.plq-lang { flex: none; }
.plq-body { max-width: 520px; margin: 0 auto; padding: 16px; display: flex; flex-direction: column; gap: 12px; }
.plq-place { display: flex; align-items: center; gap: 10px; border: 1px solid #eadfcd; background: #fff; border-radius: 12px; padding: 12px 14px; text-align: start; }
.plq-place b { display: block; font-size: 15px; }
.plq-place small { display: block; color: var(--muted); font-size: 12.5px; margin-top: 2px; }
.plq-f { display: flex; flex-direction: column; gap: 6px; font-size: 14px; font-weight: 600; }
.plq-f .inp { font-weight: 400; }
.plq-foot { position: sticky; bottom: 0; padding: 8px 0 12px; background: var(--paper, #fffaf2); }
.plq-go { width: 100%; height: 48px; border: 0; border-radius: 12px; background: var(--red, #8f251b); color: #fff; font-size: 16px; font-weight: 600; }
.plq-go:disabled { opacity: 0.6; }
.plq-sent { align-items: center; text-align: center; padding-top: 48px; }
.plq-sent .plq-place { width: 100%; }
.plq-ok { width: 80px; height: 80px; border-radius: 50%; display: grid; place-items: center; background: #dff3e7; color: #18794e; }
.plq-h { font-size: 19px; }
.plq-end { padding: 64px 24px; text-align: center; font-size: 16px; }
</style>
