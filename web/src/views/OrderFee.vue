<script setup lang="ts">
// The platform's fee of one order, for those who see the store's bills
// (docs/PLATFORM_FEE_DESIGN.md §4.6): what was charged when it was
// completed, or what it will be. The amounts are the server's (FW10); an
// order the platform charges nothing for shows nothing.
import { ref, watch } from 'vue'
import { get } from '../api'
import { latest } from '../retry'
import { type OrderFee, feeSourceName, rateText } from '../fees'
import { money, t } from '../i18n'

const props = defineProps<{ orderId: number; version?: number }>()
const fee = ref<OrderFee | null>(null)
const turn = latest()
// the order's fee follows the order: delivered, refunded
watch(() => [props.orderId, props.version], async ([id], was) => {
  const mine = turn.next()
  // another order: the fee of the one before is not this one's while its own
  // is on the way (review d70f746 F18-25)
  if (id !== was?.[0]) fee.value = null
  try {
    const r = await get<{ fee: OrderFee | null }>(`/merchant/orders/${props.orderId}/fee`)
    if (mine()) fee.value = r.fee
  } catch {
    if (mine()) fee.value = null // a line of information: the order shows without it
  }
}, { immediate: true })
</script>

<template>
  <!-- one line: its words name the fee themselves, so no label beside it -->
  <div v-if="fee" class="order-fee muted" data-testid="order-fee" :data-state="fee.state">
    <template v-if="fee.state === 'charged'">{{ t('fw.o.charged', { v: money(fee.fee, fee.currency), s: feeSourceName(fee.source), r: rateText(fee.rate_bp) }) }}
      <div v-if="fee.returned" class="small" data-testid="order-fee-returned">{{ t('fw.o.returned', { c: money(fee.charged, fee.currency), b: money(fee.returned, fee.currency) }) }}</div>
      <div v-if="fee.adjusted" class="small" data-testid="order-fee-adjusted">{{ t(fee.adjusted < 0 ? 'fw.o.adjusted_less' : 'fw.o.adjusted_more', { v: money(Math.abs(fee.adjusted), fee.currency) }) }}</div></template>
    <template v-else-if="fee.state === 'estimate'">{{ t('fw.o.estimate', { v: money(fee.fee, fee.currency), s: feeSourceName(fee.source), r: rateText(fee.rate_bp) }) }}</template>
    <template v-else>{{ t('fw.o.none') }}</template>
  </div>
</template>
