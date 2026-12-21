<script setup lang="ts">
// The customer's balance at one store, the two ways they say yes to the
// staff using it (docs/BALANCE_FIRST_DESIGN.md §4.7, 第三批 Q7, Q8): a pay
// code to show at the counter, six digits and a QR code, new every minute;
// and a standing OK for orders the staff place for them, up to a cap an
// order no higher than the store allows, with the times it was used.
import QRCode from 'qrcode'
import { onBeforeUnmount, ref, watch } from 'vue'
import { ApiError } from '../../api'
import { amountMinor } from '../../amountText'
import { has, money, t, toMajor } from '../../i18n'
import { myAutoSpend, myPayCode, setMyAutoSpend, type AutoSpend, type PayCode } from '../../balanceConsent'
import { dateTime, describe } from './me'

const props = defineProps<{ bid: number; currency: string }>()
const errText = (e: unknown) => e instanceof ApiError && has('bf.me.err.' + e.code) ? t('bf.me.err.' + e.code) : describe(e)

const pc = ref<PayCode | null>(null), qr = ref(''), left = ref(0), pcErr = ref('')
let tick = 0
async function showCode() {
  clearInterval(tick); pcErr.value = ''
  try {
    const c = await myPayCode(props.bid)
    qr.value = await QRCode.toDataURL(c.code, { margin: 1, width: 180 })
    pc.value = c; left.value = c.seconds
    // a new one when it runs out, as long as it is shown
    tick = window.setInterval(() => { if (--left.value <= 0) void showCode() }, 1000)
  } catch (e) { pcErr.value = errText(e); pc.value = null }
}
function hideCode() { clearInterval(tick); pc.value = null }
onBeforeUnmount(() => clearInterval(tick))

const auto = ref<AutoSpend | null>(null), capText = ref(''), autoErr = ref(''), saved = ref(''), busy = ref(false)
watch(() => props.bid, async bid => {
  hideCode(); auto.value = null; autoErr.value = ''; saved.value = ''
  try {
    const a = await myAutoSpend(bid)
    auto.value = a; capText.value = String(toMajor(a.on ? a.cap : a.plain))
  } catch (e) { autoErr.value = errText(e) }
}, { immediate: true })
async function setAuto(on: boolean) {
  autoErr.value = ''; saved.value = ''
  const cap = amountMinor(capText.value)
  if (on && (cap === null || cap <= 0)) { autoErr.value = t('bf.me.cap_bad'); return }
  busy.value = true
  try {
    auto.value = await setMyAutoSpend(props.bid, on, on ? cap! : 0)
    saved.value = t(on ? 'bf.me.auto_saved' : 'bf.me.auto_off_ok')
  } catch (e) { autoErr.value = errText(e) }
  busy.value = false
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
    <button v-else class="btn primary" type="button" data-testid="credit-paycode-show" @click="showCode">{{ t('bf.me.pc_show') }}</button>
    <div v-if="pcErr" class="banner bad small" data-testid="credit-paycode-error">{{ pcErr }}</div>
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
