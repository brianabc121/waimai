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
watch(() => [props.orderId, props.version], async () => {
  const mine = turn.next()
  try {
    const r = await get<{ fee: OrderFee | null }>(`/merchant/orders/${props.orderId}/fee`)
    if (mine()) fee.value = r.fee
  } catch {
    if (mine()) fee.value = null // a line of information: the order shows without it
  }
}, { immediate: true })
</script>

<template>
  <div v-if="fee" class="row between order-fee" data-testid="order-fee" :data-state="fee.state">
    <span class="muted">{{ t('fw.nav') }}</span>
    <span class="end">
      <template v-if="fee.state === 'charged'">{{ t('fw.o.charged', { v: money(fee.fee, fee.currency), s: feeSourceName(fee.source), r: rateText(fee.rate_bp) }) }}
        <div v-if="fee.returned" class="small muted" data-testid="order-fee-returned">{{ t('fw.o.returned', { c: money(fee.charged, fee.currency), b: money(fee.returned, fee.currency) }) }}</div></template>
      <template v-else-if="fee.state === 'estimate'">{{ t('fw.o.estimate', { v: money(fee.fee, fee.currency), s: feeSourceName(fee.source), r: rateText(fee.rate_bp) }) }}</template>
      <template v-else>{{ t('fw.o.none') }}</template>
    </span>
  </div>
</template>

<style scoped>
.order-fee .end { text-align: end; }
</style>
