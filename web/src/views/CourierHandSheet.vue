<script setup lang="ts">
// The courier booked for an order came for the bag (docs/COURIER_PICKUP_DESIGN.md §3.4, pictures 03 and 08;
// PRICING_CHECK.md PS13, PS5): who should come, large, as written down; cash on delivery, what the courier pays the
// store first, and the order is paid then (cash). The same sheet on the dispatch desk and the order page (Q4). No
// ticket's 3 digits (docs/HANDOFF_CHECK_DESIGN.md §16). The amount it shows goes with the tap: another amount now is
// said, not recorded (AMOUNT_CHANGED), and the page reads the order again.
//
// What the store pays the courier at the counter (§14.2, Q10 A): cash on delivery, "what the courier hands over", at
// first what is due less the fee the store pays in cash, the staff's to change (0 up to what is due); paid already
// and the store paying the fee in cash, "the store pays the courier", at first the fee. What the courier keeps is
// sent as fee_cash: out of the drawer on its own line, the order paid in full all the same. fresh: the courier was
// written down just now (the booking sheet's "跑腿已经到了，直接交出"), nothing to check against.
import { computed, ref } from 'vue'
import { ApiError, post } from '../api'
import { money, t, toMinor } from '../i18n'
import type { CourierJob, Order } from '../types'
import '../change'
import { courierDue, feeText, packed } from '../courierPickup'

const props = defineProps<{ order: Order; job: CourierJob; fresh?: boolean }>()
const emit = defineEmits<{ close: []; done: [msg: string]; refresh: []; edit: [] }>()

const due = computed(() => courierDue(props.order))
const fee = computed(() => feeText(props.job))
const ready = computed(() => packed(props.order))
const error = ref('')
const busy = ref(false)

// the fee the store pays in cash at the counter
const cashFee = props.job.fee_by === 'store_cash' ? Math.max(0, props.job.fee) : 0
const text = (v: number) => v > 0 ? (v / 100).toFixed(2) : ''
const minor = (s: string) => s.trim() === '' ? 0 : toMinor(s)
const d0 = courierDue(props.order)
// cash on delivery: what the courier hands over, and (its fee more than that) what the store pays it besides
const take = ref(text(Math.max(0, d0 - cashFee)) || (d0 > cashFee ? '' : '0'))
const extra = ref(text(Math.max(0, cashFee - d0)))
// paid already: what the store pays the courier
const pay = ref(text(cashFee))
const takeMinor = computed(() => minor(take.value))
const extraMinor = computed(() => cashFee > d0 ? minor(extra.value) : 0)
const payMinor = computed(() => minor(pay.value))
const okNum = (v: number) => Number.isFinite(v) && v >= 0
const takeOk = computed(() => okNum(takeMinor.value) && takeMinor.value <= due.value && okNum(extraMinor.value))
const payOk = computed(() => okNum(payMinor.value))
// what the store pays the courier in all: what it keeps of the money for the door, and what it is handed besides
const feeCash = computed(() => due.value ? due.value - takeMinor.value + extraMinor.value : cashFee ? payMinor.value : 0)
const amountsOk = computed(() => due.value ? takeOk.value : payOk.value)

function shut() { if (!busy.value) emit('close') }
async function send() {
  const o = props.order
  if (busy.value || !ready.value) return
  if (!amountsOk.value) { error.value = due.value ? t('dsp.cr.hand_bad', { s: money(due.value, o.currency) }) : t('dsp.cr.bad_fee'); return }
  busy.value = true; error.value = ''
  try {
    await post(`/merchant/orders/${o.id}/courier/hand`, { job_id: props.job.id, due: due.value, fee_cash: feeCash.value })
    emit('done', t('dsp.cr.sent', { no: o.public_no, s: props.job.service }))
  } catch (e) {
    const changed = e instanceof ApiError && e.code === 'AMOUNT_CHANGED'
    if (changed) emit('refresh')
    error.value = changed ? t('dsp.bk.changed', { no: o.public_no }) : (e as Error).message
  } finally { busy.value = false }
}
// "收到 ₱210，交出", "付了 ₱80，交出"
const goText = computed(() => {
  const c = props.order.currency
  if (!amountsOk.value) return t('dsp.cr.hand_go')
  if (due.value) {
    if (takeMinor.value > 0) return t('dsp.cr.hand_go_cash', { s: money(takeMinor.value, c) })
    return extraMinor.value > 0 ? t('dsp.cr.hand_go_paid', { s: money(extraMinor.value, c) }) : t('dsp.cr.hand_go')
  }
  return feeCash.value > 0 ? t('dsp.cr.hand_go_paid', { s: money(feeCash.value, c) }) : t('dsp.cr.hand_go')
})
</script>

<template>
  <div class="d-mask" @click.self="shut">
    <div class="d-dlg ch" data-testid="courier-hand-sheet">
      <h3>{{ t('dsp.cr.hand_title', { no: order.public_no }) }}</h3>
      <div v-if="error" class="banner bad" data-testid="courier-hand-error">{{ error }}</div>
      <div class="ch-who">
        <span class="muted small">{{ t('dsp.cr.who') }}</span>
        <b data-testid="courier-hand-who">{{ job.service }}</b>
        <b v-if="job.rider" class="ch-rider">{{ job.rider }}</b>
        <span v-else class="ch-none">{{ t('dsp.cr.no_rider') }}</span>
        <span v-if="!fresh" class="small">{{ t('dsp.cr.mismatch') }} <button type="button" class="lnk" data-testid="courier-hand-edit" @click="emit('edit')">{{ t('dsp.cr.edit') }}</button></span>
      </div>
      <div v-if="fee" class="ch-fee small" data-testid="courier-hand-fee">{{ fee }}</div>
      <template v-if="due">
        <div class="ch-due" data-testid="courier-hand-due"><span>{{ t('dsp.cr.hand_door') }}</span><b>{{ money(due, order.currency) }}</b></div>
        <div v-if="cashFee" class="ch-line" data-testid="courier-hand-cash-fee"><span>{{ t('dsp.cr.hand_cash_fee') }}</span><b>− {{ money(cashFee, order.currency) }}</b></div>
        <label class="ch-amt"><span>{{ t('dsp.cr.hand_take') }}</span>
          <input v-model="take" class="input" inputmode="decimal" placeholder="0.00" data-testid="courier-hand-take"></label>
        <label v-if="cashFee > due" class="ch-amt"><span>{{ t('dsp.cr.hand_extra') }}</span>
          <input v-model="extra" class="input" inputmode="decimal" placeholder="0.00" data-testid="courier-hand-extra"></label>
      </template>
      <template v-else>
        <div class="ch-paid" data-testid="courier-hand-paid">{{ t('dsp.cr.hand_paid') }}</div>
        <label v-if="cashFee" class="ch-amt"><span>{{ t('dsp.cr.hand_pay') }}</span>
          <input v-model="pay" class="input" inputmode="decimal" placeholder="0.00" data-testid="courier-hand-pay"></label>
      </template>
      <p v-if="amountsOk && feeCash > 0" class="ch-out small" data-testid="courier-hand-out">{{ cashFee
        ? t('dsp.cr.hand_out', { s: money(feeCash, order.currency) }) : t('dsp.cr.hand_short', { s: money(feeCash, order.currency) }) }}</p>
      <!-- the customer chose to have the change stored: a courier cannot, and they are told (docs/CHANGE_TO_BALANCE_DESIGN.md §4.8) -->
      <p v-if="due && order.tender_change && !order.tender_change.done && order.tender_change.store > 0" class="d-alert warn" data-testid="courier-hand-change">
        {{ t('zl.cr.warn', { s: money(order.tender_change.store, order.currency) }) }}</p>
      <p v-if="!ready" class="d-alert warn">{{ t('dsp.cr.hand_no') }}</p>
      <div class="row">
        <button type="button" class="btn" :disabled="busy" data-testid="courier-hand-cancel" @click="shut">{{ t('dsp.cancel') }}</button>
        <button type="button" class="btn primary" :disabled="busy || !ready" data-testid="courier-hand-go" @click="send">{{ goText }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.d-mask { position: fixed; inset: 0; background: rgba(30, 20, 14, .45); z-index: 50; display: grid; place-items: center; padding: 16px; }
.d-dlg { background: var(--card); border-radius: 14px; padding: 16px; width: min(420px, 100%); display: grid; gap: 10px; max-height: calc(100vh - 32px); overflow: auto; }
.d-dlg h3 { margin: 0; font-size: 17px; }
.ch-who { display: grid; gap: 2px; border-inline-start: 3px solid #2f6fb0; background: #eaf2fb; border-radius: 8px; padding: 8px 10px; }
.ch-who b { font-size: 19px; overflow-wrap: anywhere; }
.ch-who .ch-rider { font-size: 17px; }
.ch-none { color: #7a5200; }
.ch-fee { color: var(--muted); }
.ch-due { display: flex; justify-content: space-between; align-items: baseline; gap: 8px; background: #fff4d6; color: #7a5200; border-radius: 8px; padding: 8px 10px; }
.ch-due b { font-size: 20px; }
.ch-line { display: flex; justify-content: space-between; gap: 8px; padding: 0 10px; font-size: 13.5px; }
.ch-amt { display: flex; justify-content: space-between; align-items: center; gap: 8px; padding: 0 10px; font-weight: 700; }
.ch-amt .input { width: 140px; text-align: end; font-size: 17px; font-weight: 700; }
.ch-out { margin: 0; color: var(--muted); padding: 0 10px; }
.ch-paid { background: #e3f4ea; color: #1d7a46; border-radius: 8px; padding: 8px 10px; font-weight: 700; }
.row { display: flex; gap: 8px; justify-content: flex-end; flex-wrap: wrap; }
.lnk { background: none; border: 0; padding: 0; color: #2f5f8a; font: inherit; cursor: pointer; }
.d-alert.warn { margin: 0; background: #fff4d6; color: #7a5200; border-radius: 8px; padding: 6px 9px; font-size: 12.5px; }
</style>
