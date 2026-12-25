<script setup lang="ts">
// The customer's request to change their order, on the desk
// (docs/ORDER_EDIT_DESIGN.md §7, mockup 06): what it asks, before and after,
// the area and the money as quoted, and the time left; accept (priced as the
// order is then, GZ10) or decline with a reason the customer sees.
import { computed, onBeforeUnmount, ref } from 'vue'
import { ApiError, post } from '../api'
import { money, t } from '../i18n'
import { fieldName } from '../orderFields'
import { valueText } from '../orderEdit'
import type { Order } from '../types'

// answered: what the page does once the store has answered. A prop and not an
// event: the server's notice can have the page read the order again, and take
// this bar away, before the answer to the request itself is back, and a
// component that is gone emits nothing, so "已同意" was lost and the notice
// of the answer before it stayed.
const props = defineProps<{ order: Order; canAnswer: boolean; answered: (o: Order, text: string) => void }>()

const r = computed(() => props.order.change_request!)
const cash = (v: number) => money(v, props.order.currency)
const now = ref(Date.now())
const tick = setInterval(() => { now.value = Date.now() }, 20000)
onBeforeUnmount(() => clearInterval(tick))
const left = computed(() => Math.max(0, Math.ceil((new Date(r.value.expires_at).getTime() - now.value) / 60000)))
const addr = computed(() => r.value.fields.some(f => f.field === 'address_line'))

const busy = ref(false)
const error = ref('')
// the amount the order comes to now, when it is not the one quoted to the customer
const changedTo = ref<number | null>(null)
const declining = ref(false)

async function accept() {
  busy.value = true; error.value = ''
  try {
    const o = await post<Order>(`/merchant/orders/${props.order.id}/change-requests/${r.value.id}/accept`,
      changedTo.value === null ? {} : { expected_total: changedTo.value })
    changedTo.value = null
    props.answered(o, t('oe.rq.yes'))
  } catch (e) { fail(e) } finally { busy.value = false }
}
async function decline(reason: string) {
  let note = ''
  if (reason === 'other') {
    const v = prompt(t('oe.r.note'))
    if (v === null || !v.trim()) return
    note = v.trim()
  }
  busy.value = true; error.value = ''
  try {
    const o = await post<Order>(`/merchant/orders/${props.order.id}/change-requests/${r.value.id}/reject`, { reason, note })
    declining.value = false
    props.answered(o, t('oe.rq.no'))
  } catch (e) { fail(e) } finally { busy.value = false }
}
function fail(e: unknown) {
  if (e instanceof ApiError && e.code === 'QUOTE_CHANGED' && typeof e.details?.total === 'number') {
    changedTo.value = e.details.total
    return
  }
  error.value = e instanceof ApiError && e.code === 'REQUEST_DECIDED' ? t('oe.rq.decided') : (e as Error).message
}
</script>

<template>
  <div class="banner warn stack crb" data-testid="change-request">
    <div class="row between wrap"><b>{{ t(addr ? 'oe.rq.head_addr' : 'oe.rq.head') }}</b>
      <span class="small" data-testid="change-request-left">⏱ {{ t('oe.rq.left', { n: left }) }}</span></div>
    <div v-for="d in r.fields" :key="d.field" class="small" data-testid="change-request-diff">{{ fieldName(d.field) }}:
      <s class="muted">{{ valueText(d.field, d.from, order.timezone) }}</s> → <b>{{ valueText(d.field, d.to, order.timezone) }}</b></div>
    <div v-if="r.zone_from || r.zone_to" class="small" data-testid="change-request-zone">{{ t('oe.m.zone') }}:
      {{ r.zone_from || t('oe.m.outside') }} → <b>{{ r.zone_to || t('oe.m.outside') }}</b></div>
    <div v-if="r.money" class="small" data-testid="change-request-money">{{ t('oe.rq.money', { fee_from: cash(r.money.fee_from),
      fee_to: cash(r.money.fee_to), from: cash(r.money.total_from), to: cash(r.money.total_to) }) }}</div>
    <div v-if="changedTo !== null" class="banner bad small" data-testid="change-request-changed">{{ t('oe.rq.changed',
      { s: cash(changedTo), was: cash(r.money?.total_to ?? order.totals.total) }) }}</div>
    <div v-if="error" class="banner bad small">{{ error }}</div>
    <template v-if="canAnswer">
      <div class="row wrap">
        <button class="btn primary grow" :disabled="busy" data-testid="change-request-accept" @click="accept">{{ t('oe.rq.accept') }}</button>
        <button class="btn danger" :disabled="busy" data-testid="change-request-reject" @click="declining = !declining">{{ t('oe.rq.reject') }}</button>
      </div>
      <div v-if="declining" class="stack" data-testid="change-request-reasons"><span class="small">{{ t('oe.rq.reject_title') }}</span>
        <div class="row wrap"><button v-for="x in ['far', 'on_way', 'other']" :key="x" class="btn small" :disabled="busy"
          :data-testid="'change-request-r-' + x" @click="decline(x)">{{ t('oe.rq.r.' + x) }}</button></div></div>
    </template>
    <div class="small muted">{{ t('oe.rq.note') }}</div>
  </div>
</template>

<style scoped>
.crb { border-inline-start: 4px solid #e5b93c; }
</style>
