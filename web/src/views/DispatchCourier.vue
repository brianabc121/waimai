<script setup lang="ts">
// Sending an order with an outside courier (docs/DISPATCH_DESIGN.md §20, Q13, mockup 06; PRICING_CHECK.md PS5):
// the staff books it in the courier's app and writes it down here. Only an order with nothing to collect at the
// door goes, one at a time; what the courier charges is kept for reference and is no part of any total.
import { computed, ref } from 'vue'
import { ApiError, post } from '../api'
import { money, t, toMinor } from '../i18n'
import { shopPhone } from '../phoneText'
import { addrText } from '../place'
import type { Order } from '../types'
import '../dispatch'
import HandoffCheckRow from './HandoffCheckRow.vue'
import ZoneTag from './ZoneTag.vue'
import { checkText, isCheckError } from '../handoffStaff'

// check: the store checks the ticket before a delivery leaves (docs/HANDOFF_CHECK_DESIGN.md §6.1, 图 05): the staff
// types the 3 digits from the bag they hand the courier
const props = defineProps<{ orders: Order[]; currency: string; check?: boolean }>()
const emit = defineEmits<{ close: []; done: [msg: string] }>()

const SERVICES = ['Lalamove', 'GrabExpress', 'Borzo'] as const
// nothing to collect at the door: paid, or the balance paid it all (PS5)
const nothingDue = (o: Order) => o.payment_status === 'paid' || (o.due ?? 0) <= 0
const unpaid = computed(() => props.orders.filter(o => !nothingDue(o)))
// what is left is less than the smallest cash: the board shows it taken to 0 in cash (LQ4), yet it is not
// paid, and a courier takes nothing (PS5, review 4985cb9 C-4): say how much
const short = computed(() => unpaid.value.filter(o => o.cash_due === 0))
const owing = computed(() => unpaid.value.filter(o => o.cash_due !== 0))
const withRider = computed(() => props.orders.filter(o => nothingDue(o) && !!o.delivery))
const ok = computed(() => props.orders.filter(o => nothingDue(o) && !o.delivery))
const order = computed(() => ok.value.length === 1 ? ok.value[0] : null)

const service = ref<string>(SERVICES[0])
const other = ref(false)
const otherName = ref('')
const ref_ = ref('')
const fee = ref('')
const track = ref('')
const error = ref('')
const busy = ref(false)
const copied = ref(false)
const name = computed(() => (other.value ? otherName.value : service.value).trim())
const feeMinor = computed(() => fee.value.trim() === '' ? null : toMinor(fee.value))
const digits = ref('')
const row = ref<InstanceType<typeof HandoffCheckRow> | null>(null)
const ready = computed(() => !!order.value && !!name.value && feeMinor.value !== null && Number.isFinite(feeMinor.value) && feeMinor.value >= 0
  && (!props.check || digits.value.length === 3))

function pick(s: string) { other.value = false; service.value = s }
// what the courier's app asks for: where, which door, who and their number
const forCourier = (o: Order) => [addrText(o), o.address_unit ? `${t('of.address_unit')} ${o.address_unit}` : '', o.address_note,
  [o.customer_name, o.contact_phone || o.customer_phone].filter(Boolean).join(' ')].filter(Boolean).join('\n')
async function copy() {
  if (!order.value) return
  try { await navigator.clipboard.writeText(forCourier(order.value)); copied.value = true } catch { copied.value = false }
}

async function send() {
  const o = order.value
  if (!o || busy.value) return
  if (!ready.value) { error.value = props.check && !digits.value ? t('hc.required') : t('dsp.cr.need'); return }
  const url = track.value.trim()
  if (url && !/^https?:\/\//.test(url)) { error.value = t('dsp.cr.bad_url'); return }
  busy.value = true; error.value = ''
  try {
    await post(`/merchant/orders/${o.id}/courier`, { service: name.value, ref: ref_.value.trim(), track_url: url, fee: feeMinor.value,
      ...(digits.value ? { check_digits: digits.value } : {}) })
    emit('done', t('dsp.cr.sent', { no: o.public_no, s: name.value }))
  } catch (e) {
    if (e instanceof ApiError && e.code === 'CHECK_WRONG') { row.value?.wrong(checkText(e)); return }
    error.value = e instanceof ApiError && e.code === 'NOT_PAID' ? t('dsp.cr.unpaid', { nos: o.public_no })
      : isCheckError(e) ? checkText(e) : (e as Error).message
  } finally { busy.value = false }
}
</script>

<template>
  <div class="d-mask" @click.self="emit('close')">
    <div class="d-dlg cr" data-testid="dp-courier-sheet">
      <h3>{{ order ? t('dsp.cr.title', { no: order.public_no }) : t('dsp.cr.btn') }}</h3>
      <p class="d-info">{{ t('dsp.cr.hint') }}</p>
      <div v-if="error" class="banner bad" data-testid="dp-courier-error">{{ error }}</div>

      <template v-if="order">
        <div class="cr-l">{{ t('dsp.cr.service') }}</div>
        <div class="seg wrap">
          <button v-for="s in SERVICES" :key="s" type="button" :class="{ on: !other && service === s }" :data-service="s" @click="pick(s)">{{ s }}</button>
          <button type="button" :class="{ on: other }" data-service="other" @click="other = true">{{ t('dsp.cr.other') }}</button>
        </div>
        <input v-if="other" v-model="otherName" class="input" maxlength="40" :placeholder="t('dsp.cr.other_ph')" data-testid="dp-courier-other">
        <div class="cr-2">
          <label><span class="cr-l">{{ t('dsp.cr.ref') }}</span><input v-model="ref_" class="input" maxlength="60" data-testid="dp-courier-ref"></label>
          <label><span class="cr-l">{{ t('dsp.cr.fee') }}</span><input v-model="fee" class="input" inputmode="decimal" placeholder="0.00" data-testid="dp-courier-fee"></label>
        </div>
        <label><span class="cr-l">{{ t('dsp.cr.track') }}</span><input v-model="track" class="input" maxlength="500" placeholder="https://" data-testid="dp-courier-track"></label>
        <div class="cr-card">
          <div><ZoneTag v-if="order.zone_name" class="d-zone" :name="order.zone_name" :color="order.zone_color" /> <b>{{ order.address_line }}</b><template v-if="order.address_unit"> · {{ t('of.address_unit') }} {{ order.address_unit }}</template></div>
          <div class="muted small">{{ order.customer_name }} · {{ shopPhone(order.contact_phone || order.customer_phone) }} ·
            <span class="d-paid">{{ t('dsp.paid') }}</span> · {{ t('dsp.cr.paid_fee', { fee: money(order.totals.delivery_fee, order.currency) }) }}</div>
          <button type="button" class="lnk" data-testid="dp-courier-copy" @click="copy">{{ copied ? t('dsp.cr.copied') : t('dsp.cr.copy') }}</button>
        </div>
        <HandoffCheckRow v-if="check" ref="row" :order="{ order_id: order.id, public_no: order.public_no }" :head="t('hc.sh.cr')" :sub="t('hc.sh.cr_sub')"
          @ok="d => digits = d" @reset="digits = ''" />
      </template>
      <p v-else-if="ok.length > 1" class="d-alert warn" data-testid="dp-courier-one">{{ t('dsp.cr.one') }}</p>
      <p v-else class="d-alert warn">{{ t('dsp.cr.none') }}</p>

      <div v-if="owing.length" class="d-alert warn" data-testid="dp-courier-unpaid">{{ t('dsp.cr.unpaid', { nos: owing.map(o => o.public_no).join('、') }) }}</div>
      <div v-for="o in short" :key="o.id" class="d-alert warn" data-testid="dp-courier-short">{{ t('dsp.cr.short', { no: o.public_no, s: money(o.due ?? 0, o.currency) }) }}</div>
      <div v-if="withRider.length" class="d-alert warn">{{ t('dsp.cr.has_rider', { nos: withRider.map(o => o.public_no).join('、') }) }}</div>

      <div class="row"><span class="muted small foot">{{ t('dsp.cr.foot') }}</span><span class="sp"></span>
        <button type="button" class="btn" @click="emit('close')">{{ t('dsp.cancel') }}</button>
        <button type="button" class="btn primary" :disabled="!ready || busy" data-testid="dp-courier-go" @click="send">{{ t('dsp.cr.go', { s: name || '…' }) }}</button></div>
    </div>
  </div>
</template>

<style scoped>
.d-mask { position: fixed; inset: 0; background: rgba(30, 20, 14, .45); z-index: 50; display: grid; place-items: center; padding: 16px; }
.d-dlg { background: var(--card); border-radius: 14px; padding: 16px; width: min(520px, 100%); display: grid; gap: 8px; max-height: calc(100vh - 32px); overflow: auto; }
.d-dlg h3 { margin: 0; font-size: 17px; }
.d-info { margin: 0; background: #e4eef8; color: #2f4f6e; border-radius: 9px; padding: 8px 10px; font-size: 12.5px; }
.row { display: flex; gap: 8px; margin-top: 4px; align-items: center; flex-wrap: wrap; }
.sp { flex: 1; }
.foot { max-width: 220px; }
.cr-l { display: block; font-size: 12.5px; color: var(--muted); margin-bottom: 3px; }
.cr-2 { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.cr-2 .input, label .input { width: 100%; box-sizing: border-box; }
.seg { display: flex; gap: 6px; }
.seg.wrap { flex-wrap: wrap; }
.seg button { font: inherit; font-size: 13px; padding: 4px 10px; border-radius: 8px; border: 1px solid var(--line); background: var(--card); color: inherit; cursor: pointer; }
.seg button.on { border-color: var(--brand); background: var(--brand); color: #fff; font-weight: 700; }
.cr-card { border: 1px solid var(--line); border-radius: 11px; padding: 8px 10px; display: grid; gap: 4px; font-size: 13.5px; }
.d-zone { font-size: 11px; font-weight: 800; padding: 0 5px; }
.d-paid { font-size: 11.5px; font-weight: 700; color: #1d7a46; background: #e3f4ea; border-radius: 9px; padding: 0 7px; white-space: nowrap; }
.lnk { justify-self: start; background: none; border: 0; padding: 0; color: var(--d-blue, #2f5f8a); font: inherit; font-size: 12.5px; cursor: pointer; }
.d-alert.warn { margin: 0; background: #fff4d6; color: #7a5200; border-radius: 8px; padding: 6px 9px; font-size: 12.5px; }
@media (max-width: 480px) { .cr-2 { grid-template-columns: 1fr; } }
</style>
