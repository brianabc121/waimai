<script setup lang="ts">
// The courier booked for an order came for the bag (docs/COURIER_PICKUP_DESIGN.md §3.4, picture 03; PRICING_CHECK.md
// PS13, PS5): who should come, large, as written down; cash on delivery, what the courier pays the store first, and
// the order is paid then (cash). The same sheet on the dispatch desk and the order page (Q4). No ticket's 3 digits
// (docs/HANDOFF_CHECK_DESIGN.md §16). The amount it shows goes with the tap: another amount now is said, not
// recorded (AMOUNT_CHANGED), and the page reads the order again.
import { computed, ref } from 'vue'
import { ApiError, post } from '../api'
import { money, t } from '../i18n'
import type { CourierJob, Order } from '../types'
import '../change'
import { courierDue, feeText, packed } from '../courierPickup'

const props = defineProps<{ order: Order; job: CourierJob }>()
const emit = defineEmits<{ close: []; done: [msg: string]; refresh: []; edit: [] }>()

const due = computed(() => courierDue(props.order))
const fee = computed(() => feeText(props.job))
const ready = computed(() => packed(props.order))
const error = ref('')
const busy = ref(false)

function shut() { if (!busy.value) emit('close') }
async function send() {
  const o = props.order
  if (busy.value || !ready.value) return
  busy.value = true; error.value = ''
  try {
    await post(`/merchant/orders/${o.id}/courier/hand`, { job_id: props.job.id, due: due.value })
    emit('done', t('dsp.cr.sent', { no: o.public_no, s: props.job.service }))
  } catch (e) {
    const changed = e instanceof ApiError && e.code === 'AMOUNT_CHANGED'
    if (changed) emit('refresh')
    error.value = changed ? t('dsp.bk.changed', { no: o.public_no }) : (e as Error).message
  } finally { busy.value = false }
}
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
        <span class="small">{{ t('dsp.cr.mismatch') }} <button type="button" class="lnk" data-testid="courier-hand-edit" @click="emit('edit')">{{ t('dsp.cr.edit') }}</button></span>
      </div>
      <div v-if="fee" class="ch-fee small" data-testid="courier-hand-fee">{{ fee }}</div>
      <div v-if="due" class="ch-due" data-testid="courier-hand-due"><span>{{ t('dsp.cr.hand_collect') }}</span><b>{{ money(due, order.currency) }}</b></div>
      <div v-else class="ch-paid" data-testid="courier-hand-paid">{{ t('dsp.cr.hand_paid') }}</div>
      <!-- the customer chose to have the change stored: a courier cannot, and they are told (docs/CHANGE_TO_BALANCE_DESIGN.md §4.8) -->
      <p v-if="due && order.tender_change && !order.tender_change.done && order.tender_change.store > 0" class="d-alert warn" data-testid="courier-hand-change">
        {{ t('zl.cr.warn', { s: money(order.tender_change.store, order.currency) }) }}</p>
      <p v-if="!ready" class="d-alert warn">{{ t('dsp.cr.hand_no') }}</p>
      <div class="row">
        <button type="button" class="btn" :disabled="busy" data-testid="courier-hand-cancel" @click="shut">{{ t('dsp.cancel') }}</button>
        <button type="button" class="btn primary" :disabled="busy || !ready" data-testid="courier-hand-go" @click="send">{{ due
          ? t('dsp.cr.hand_go_cash', { s: money(due, order.currency) }) : t('dsp.cr.hand_go') }}</button>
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
.ch-paid { background: #e3f4ea; color: #1d7a46; border-radius: 8px; padding: 8px 10px; font-weight: 700; }
.row { display: flex; gap: 8px; justify-content: flex-end; flex-wrap: wrap; }
.lnk { background: none; border: 0; padding: 0; color: #2f5f8a; font: inherit; cursor: pointer; }
.d-alert.warn { margin: 0; background: #fff4d6; color: #7a5200; border-radius: 8px; padding: 6px 9px; font-size: 12.5px; }
</style>
