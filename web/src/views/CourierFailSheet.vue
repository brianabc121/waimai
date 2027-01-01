<script setup lang="ts">
// An outside courier that could not deliver brings the order back ("送失败带回", docs/DELIVERY_FAIL_DESIGN.md §4.5,
// mockup 05, SB1): why (four reasons, words for "other"), what the courier paid as it left goes back to it (PS6),
// its fee as typed when it left or changed now. The order is then a failed delivery like a rider's: the yellow card,
// the customer told, the reminder; sent again, with a courier, or closed. What the store paid it in cash at the
// counter as it left (fee_cash, docs/COURIER_PICKUP_DESIGN.md §14.3, PRICING_CHECK.md PS13, Q11 A) stays its own: its
// fee unless the staff type less, the difference coming back, or more, the store paying the difference now (only a
// fee the store pays in cash); the sheet says what changes hands now.
import { computed, ref } from 'vue'
import { ApiError, post } from '../api'
import { money, t, toMinor } from '../i18n'
import type { CourierJob, Order } from '../types'
import '../dispatch'
import '../deliveryFail'
import { courierError } from '../courierPickup'

// gone: the board says this courier does not have the order any more. Another
// desk wrote it down, and may have booked the next one: this sheet would have
// ended that one's delivery (review bea0966 F14-5).
const props = defineProps<{ order: Order; job: CourierJob; gone?: boolean }>()
const emit = defineEmits<{ close: []; done: [msg: string] }>()

const CODES = ['unreachable', 'refused', 'address', 'other'] as const
const code = ref('')
const words = ref('')
// the fee as typed when it left; empty is 0
const fee = ref(props.job.fee ? (props.job.fee / 100).toFixed(2) : '')
const feeMinor = computed(() => fee.value.trim() === '' ? 0 : toMinor(fee.value))
const feeOk = computed(() => Number.isFinite(feeMinor.value) && feeMinor.value >= 0)
const ready = computed(() => !!code.value && (code.value !== 'other' || !!words.value.trim()) && feeOk.value)
// what of the cash paid at the counter comes back (as the server works it out, feeBack), and what changes hands now:
// the store gives back what the courier paid in for the order, less that (below 0: the courier gives the store)
const paidCash = computed(() => props.job.fee_cash ?? 0)
const feeBack = computed(() => props.job.fee_by === 'store_cash' && feeOk.value ? Math.max(0, paidCash.value - feeMinor.value) : 0)
// its fee typed higher than it was as it left (the way back too, or nothing was paid then): the store pays the
// difference now, out of the drawer today (feeSettled; brian 2027-01-01, review 1184f67 F17-8). Left as it is, nothing:
// the open API may have handed it over with a fee and not said what was paid
const feeMore = computed(() => props.job.fee_by === 'store_cash' && feeOk.value ? Math.max(0, feeMinor.value - Math.max(props.job.fee, paidCash.value)) : 0)
const settle = computed(() => (props.job.paid_in ? props.job.cash : 0) - feeBack.value + feeMore.value)
const busy = ref(false)
const error = ref('')

async function send() {
  if (!ready.value || busy.value || props.gone) return
  busy.value = true; error.value = ''
  try {
    await post(`/merchant/orders/${props.order.id}/courier/fail`, { job_id: props.job.id, code: code.value, reason: words.value.trim(), fee: feeMinor.value })
    emit('done', t('sb.cf.done', { no: props.order.public_no, s: props.job.service }))
  } catch (e) {
    // the reason is complete before anything is sent, so what the server finds wrong is the fee (review R11 F17-13)
    error.value = e instanceof ApiError && e.code === 'VALIDATION' ? t('dsp.cr.bad_fee') : courierError(e, props.order)
  } finally { busy.value = false }
}
</script>

<template>
  <div class="d-mask" @click.self="busy || emit('close')">
    <div class="d-dlg" data-testid="cf-sheet">
      <div class="cf-h">
        <h3>{{ t('sb.cf.title', { s: job.service }) }}</h3>
        <small class="muted">{{ order.public_no }}<template v-if="job.rider"> · {{ t('sb.cf.rider', { s: job.rider }) }}</template></small>
      </div>
      <div v-if="gone && !busy" class="banner warn" data-testid="cf-gone">{{ t('e.COURIER_ENDED') }}</div>
      <div v-else-if="error" class="banner bad" data-testid="cf-error">{{ error }}</div>
      <div class="cf-sec">
        <span class="cf-l">{{ t('sb.cl.why') }}</span>
        <div class="cf-chips">
          <button v-for="c in CODES" :key="c" type="button" class="cf-chip" :class="{ on: code === c }" data-testid="cf-code" :data-code="c"
            @click="code = c">{{ t('sb.code.' + c) }}</button>
        </div>
        <input v-model="words" class="input" maxlength="200" :placeholder="code === 'other' ? t('sb.r.note_other') : t('sb.r.note')" data-testid="cf-words">
      </div>
      <p v-if="paidCash > 0 || feeMore > 0" class="cf-money" data-testid="cf-money">{{ job.paid_in ? t('sb.cf.unpaid') : '' }}{{ t('sb.cf.no_money') }}</p>
      <p v-else class="cf-money" data-testid="cf-money">{{ job.paid_in ? t('sb.cf.money', { m: money(job.cash, order.currency) }) : t('sb.cf.no_money') }}</p>
      <div v-if="paidCash > 0 || feeMore > 0" class="cf-cash" data-testid="cf-fee-cash">
        <span v-if="paidCash > 0">{{ t(job.fee_by === 'store_cash' ? 'sb.cf.fee_cash' : 'sb.cf.kept', { s: money(paidCash, order.currency) }) }}</span>
        <span v-if="feeMore > 0" data-testid="cf-more">{{ t('sb.cf.more', { s: money(feeMore, order.currency) }) }}</span>
        <b v-if="settle && settle !== feeMore" data-testid="cf-settle">{{ settle > 0 ? t('sb.cf.back', { s: money(settle, order.currency) }) : t('sb.cf.back_in', { s: money(-settle, order.currency) }) }}</b>
      </div>
      <label class="cf-fee"><span class="cf-l">{{ t('sb.cf.fee') }}</span>
        <input v-model="fee" class="input" inputmode="decimal" placeholder="0.00" data-testid="cf-fee">
        <small class="muted">{{ t('sb.cf.fee_hint') }}</small></label>
      <div class="row">
        <button type="button" class="btn" :disabled="busy" @click="emit('close')">{{ t('sb.cl.back') }}</button>
        <button type="button" class="btn cf-go" :disabled="!ready || busy || gone" data-testid="cf-go" @click="send">{{ t('sb.cf.go') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.d-mask { position: fixed; inset: 0; background: rgba(30, 20, 14, .45); z-index: 50; display: grid; place-items: center; padding: 16px; }
.d-dlg { background: var(--card); border-radius: 14px; padding: 16px; width: min(460px, 100%); display: grid; gap: 12px; max-height: calc(100vh - 32px); overflow: auto; }
.cf-h { display: grid; gap: 2px; }
.cf-h h3 { margin: 0; font-size: 17px; }
.cf-sec { display: grid; gap: 6px; }
.cf-l { display: block; font-size: 12.5px; color: var(--muted); }
.cf-chips { display: flex; gap: 6px; flex-wrap: wrap; }
.cf-chip { font: inherit; font-size: 13px; padding: 4px 11px; border-radius: 999px; border: 1px solid var(--line); background: var(--card); color: inherit; cursor: pointer; }
.cf-chip.on { border-color: #b3261e; color: #b3261e; background: #fdecea; font-weight: 700; }
.input { width: 100%; box-sizing: border-box; }
.cf-money { margin: 0; background: #fff4d6; color: #7a5200; border: 1px solid #f1d58a; border-radius: 10px; padding: 8px 10px; font-size: 13px; line-height: 1.5; }
.cf-cash { display: grid; gap: 4px; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; font-size: 13px; line-height: 1.5; }
.cf-cash b { font-size: 15px; }
.cf-fee { display: grid; grid-template-columns: auto minmax(0, 140px) auto; gap: 8px; align-items: center; }
.cf-fee .cf-l { margin: 0; }
.row { display: flex; gap: 8px; justify-content: flex-end; flex-wrap: wrap; }
.cf-go { background: #9f2a1f; border-color: #9f2a1f; color: #fff; }
.cf-go:disabled { opacity: .5; }
</style>
