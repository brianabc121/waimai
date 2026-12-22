<script setup lang="ts">
// The customer's balance at one store, the two ways they say yes to the
// staff using it (docs/BALANCE_FIRST_DESIGN.md §4.7, 第三批 Q7, Q8): a pay
// code to show at the counter, six digits and a QR code, new every minute;
// and a standing OK for orders the staff place for them, up to a cap an
// order no higher than the store allows, with the times it was used.
import QRCode from 'qrcode'
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ApiError } from '../../api'
import { amountMinor } from '../../amountText'
import { has, money, t, toMajor } from '../../i18n'
import { myAutoSpend, myPayCode, setMyAutoSpend, type AutoSpend, type PayCode } from '../../balanceConsent'
import { latest } from '../../retry'
import { dateTime, describe } from './me'

const props = defineProps<{ bid: number; currency: string }>()
const errText = (e: unknown) => e instanceof ApiError && has('bf.me.err.' + e.code) ? t('bf.me.err.' + e.code) : describe(e)

// An answer is for the store that was asked: one that comes after the page
// moved to another store is dropped. Store A's standing OK was shown on
// store B's page, and 改上限 there turned it on at B with A's cap (review
// 21f1e0c F01-8).
const codeTurn = latest(), autoTurn = latest()
const pc = ref<PayCode | null>(null), qr = ref(''), left = ref(0), pcErr = ref('')
// asking: a code is being asked for. The button waits: two asked for at once
// are two codes, and the server keeps only the one it made last, which need
// not be the one whose answer the page shows (review 21f1e0c F01-2).
const asking = ref(false)
let tick = 0
// until: when the code on the screen runs out, by this phone's clock from
// the moment the answer came (the server says how many seconds it has).
// Counting a number down each second stood still while the phone was locked:
// back at the counter the page showed "35 seconds" under a code long over (F01-3).
let until = 0
async function showCode() {
  if (asking.value) return
  clearInterval(tick); pcErr.value = ''
  const mine = codeTurn.next()
  asking.value = true
  try {
    const c = await myPayCode(props.bid)
    const img = await QRCode.toDataURL(c.code, { margin: 1, width: 180 })
    if (!mine()) return
    qr.value = img; pc.value = c; left.value = c.seconds
    until = Date.now() + c.seconds * 1000
    // a new one when it runs out, as long as it is shown
    tick = window.setInterval(count, 1000)
  } catch (e) { if (mine()) { pcErr.value = errText(e); pc.value = null } }
  // (a ticket no longer held is a card put away or another store's: its own
  // asking is over, and the next one's is its own to end)
  if (mine()) asking.value = false
}
function count() {
  if (!pc.value) return
  left.value = Math.ceil((until - Date.now()) / 1000)
  if (left.value <= 0) void showCode()
}
// the ticket is taken too, so that an answer still on its way shows nothing
// and starts no clock (after the page is left as well)
function hideCode() { codeTurn.next(); clearInterval(tick); pc.value = null; asking.value = false }
// back on the screen: the clock is read at once, not a second later
function onSeen() { if (document.visibilityState === 'visible') count() }
onMounted(() => document.addEventListener('visibilitychange', onSeen))
onBeforeUnmount(() => { document.removeEventListener('visibilitychange', onSeen); hideCode() })

const auto = ref<AutoSpend | null>(null), capText = ref(''), autoErr = ref(''), saved = ref(''), busy = ref(false)
async function loadAuto() {
  auto.value = null; autoErr.value = ''; saved.value = ''; busy.value = false
  const mine = autoTurn.next()
  try {
    const a = await myAutoSpend(props.bid)
    if (!mine()) return
    auto.value = a; capText.value = String(toMajor(a.on ? a.cap : a.plain))
  } catch (e) { if (mine()) autoErr.value = errText(e) }
}
watch(() => props.bid, () => { hideCode(); void loadAuto() }, { immediate: true })
async function setAuto(on: boolean) {
  autoErr.value = ''; saved.value = ''
  const cap = amountMinor(capText.value)
  if (on && (cap === null || cap <= 0)) { autoErr.value = t('bf.me.cap_bad'); return }
  busy.value = true
  const mine = autoTurn.next()
  try {
    const a = await setMyAutoSpend(props.bid, on, on ? cap! : 0)
    if (!mine()) return
    auto.value = a
    saved.value = t(on ? 'bf.me.auto_saved' : 'bf.me.auto_off_ok')
  } catch (e) { if (mine()) autoErr.value = errText(e) }
  if (mine()) busy.value = false
}
</script>

<template>
  <div class="card consent" data-testid="credit-paycode">
    <h3>{{ t('bf.me.pc_title') }}</h3>
    <p class="small muted">{{ t('bf.me.pc_hint') }}</p>
    <div v-if="pc" class="code">
      <img :src="qr" alt="" width="180" height="180" />
      <b class="digits" data-testid="credit-paycode-digits">{{ pc.code.slice(0, 3) }} {{ pc.code.slice(3) }}</b>
      <span class="small muted">{{ t('bf.me.pc_left', { n: Math.max(left, 0) }) }}</span>
      <button class="btn small" type="button" @click="hideCode">{{ t('bf.me.pc_hide') }}</button>
    </div>
    <button v-else class="btn primary" type="button" data-testid="credit-paycode-show" :disabled="asking" @click="showCode">{{ t('bf.me.pc_show') }}</button>
    <div v-if="pcErr" class="banner bad small" data-testid="credit-paycode-error">{{ pcErr }}</div>
  </div>

  <!-- not read: said, with a way to read it again. The card was simply not
       there, as if the store had no such thing, while the OK might be on
       (review 21f1e0c F01-9). -->
  <div v-if="!auto && autoErr" class="card consent" data-testid="credit-auto-failed">
    <h3>{{ t('bf.me.auto_title') }}</h3>
    <div class="banner bad small">{{ autoErr }}</div>
    <div class="acts"><button class="btn small" type="button" data-testid="credit-auto-retry" @click="loadAuto">{{ t('retry') }}</button></div>
  </div>
  <div v-if="auto" class="card consent" data-testid="credit-auto">
    <h3>{{ t('bf.me.auto_title') }}</h3>
    <p class="small muted">{{ t('bf.me.auto_hint') }}</p>
    <template v-if="auto.store_max > 0 || auto.on">
      <label class="cap-row"><span>{{ t('bf.me.cap') }}</span>
        <input v-model="capText" class="inp cap" inputmode="decimal" autocomplete="off" data-testid="credit-auto-cap" />
        <small class="muted">{{ t('bf.me.cap_max', { s: money(auto.store_max, currency) }) }}</small></label>
      <div class="acts">
        <button v-if="!auto.on" class="btn primary" type="button" data-testid="credit-auto-on" :disabled="busy" @click="setAuto(true)">{{ t('bf.me.auto_on') }}</button>
        <template v-else>
          <span class="tag on" data-testid="credit-auto-state">{{ t('bf.me.auto_is_on', { s: money(auto.cap, currency) }) }}</span>
          <button class="btn small" type="button" data-testid="credit-auto-save" :disabled="busy" @click="setAuto(true)">{{ t('bf.me.auto_save') }}</button>
          <button class="btn small" type="button" data-testid="credit-auto-off" :disabled="busy" @click="setAuto(false)">{{ t('bf.me.auto_off') }}</button>
        </template>
      </div>
    </template>
    <p v-else class="small muted">{{ t('bf.me.auto_store_off') }}</p>
    <div v-if="saved" class="small ok" data-testid="credit-auto-saved">{{ saved }}</div>
    <div v-if="autoErr" class="banner bad small">{{ autoErr }}</div>
    <div v-if="auto.uses.length" class="uses">
      <div class="small muted">{{ t('bf.me.auto_uses') }}</div>
      <div v-for="u in auto.uses" :key="u.order_no + u.at" class="small use" data-testid="credit-auto-use">
        {{ dateTime(u.at) }} · {{ t('sc.order', { no: u.order_no }) }} · −{{ money(u.amount, currency) }}</div>
    </div>
  </div>
</template>

<style scoped>
.consent { display: grid; gap: 8px; }
.consent h3 { margin: 0; font-size: 15px; }
.consent p { margin: 0; }
.code { display: grid; justify-items: center; gap: 6px; padding: 8px 0; }
.digits { font-size: 30px; letter-spacing: 4px; font-variant-numeric: tabular-nums; color: var(--red-deep); }
.cap-row { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; font-size: 14px; }
.cap { width: 110px; }
.acts { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.tag.on { background: #e8f5ec; color: #1d7a3e; }
.ok { color: #1d7a3e; }
.uses { display: grid; gap: 4px; border-top: 1px solid #f0f1f3; padding-top: 8px; }
.use { color: var(--ink); }
</style>
