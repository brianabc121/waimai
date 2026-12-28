<script setup lang="ts">
// An outside courier that could not deliver brings the order back ("送失败带回", docs/DELIVERY_FAIL_DESIGN.md §4.5,
// mockup 05, SB1): why (four reasons, words for "other"), what the courier paid as it left goes back to it (PS6),
// its fee as typed when it left or changed now. The order is then a failed delivery like a rider's: the yellow card,
// the customer told, the reminder; sent again, with a courier, or closed.
import { computed, ref } from 'vue'
import { ApiError, post } from '../api'
import { money, t, toMinor } from '../i18n'
import type { CourierJob, Order } from '../types'
import '../dispatch'
import '../deliveryFail'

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
    error.value = e instanceof ApiError && e.code === 'VALIDATION' ? t('dsp.cr.bad_fee') : (e as Error).message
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
      <p class="cf-money" data-testid="cf-money">{{ job.paid_in ? t('sb.cf.money', { m: money(job.cash, order.currency) }) : t('sb.cf.no_money') }}</p>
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
.cf-fee { display: grid; grid-template-columns: auto minmax(0, 140px) auto; gap: 8px; align-items: center; }
.cf-fee .cf-l { margin: 0; }
.row { display: flex; gap: 8px; justify-content: flex-end; flex-wrap: wrap; }
.cf-go { background: #9f2a1f; border-color: #9f2a1f; color: #fff; }
.cf-go:disabled { opacity: .5; }
</style>
