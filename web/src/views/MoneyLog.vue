<script lang="ts">
// the words, as the module loads: the order details name the money history before it opens
import { extend } from '../i18n'

extend({
  'ml.btn': ['金额记录', 'Money history'],
  'ml.empty': ['还没有记录', 'No changes yet'],
  'ml.total': ['应收 {s}', 'Total {s}'],
  'ml.refunded': ['退回 {s}', 'Refunded {s}'],
  'ml.k.placed': ['下单', 'Placed'],
  'ml.k.addon': ['加单', 'Add-on'],
  'ml.k.void': ['退货', 'Void'],
  'ml.k.adjust': ['结账优惠', 'Checkout discount'],
  'ml.k.table': ['加单', 'Table round'],
  'ml.k.close': ['结账', 'Bill closed'],
  'ml.k.refund': ['退款', 'Refund'],
  'ml.k.opening': ['记录开始前', 'Before the history'],
  'ml.k.address': ['改地址', 'New address'],
  'ml.k.cash_round': ['现金凑整', 'Cash rounding'],
  'ml.k.change': ['改动', 'Change'],
})
</script>

<script setup lang="ts">
// An order's money history (docs/PRICING_REVIEW.md §5.3): every change to
// its amounts, written by the database, oldest first.
import { ref, watch } from 'vue'
import { get } from '../api'
import { latest } from '../retry'
import { money, t, whenText } from '../i18n'

interface MoneyEvent {
  id: number
  kind: string
  actor_name: string
  total: number
  refunded: number
  delta_total: number
  created_at: string
}

const props = defineProps<{ orderId: number; version?: number; currency?: string; timezone?: string }>()
const rows = ref<MoneyEvent[] | null>(null)
const error = ref('')

// an open history follows the order as it changes
// another order opened meanwhile: the late answer is dropped (review 5b80f72 F01-9)
const turn = latest()
watch(() => [props.orderId, props.version], load, { immediate: true })
async function load() {
  const mine = turn.next()
  error.value = ''
  try {
    const r = await get<MoneyEvent[]>(`/merchant/orders/${props.orderId}/money-events`)
    if (mine()) rows.value = r
  } catch (e) {
    if (mine()) error.value = (e as Error).message
  }
}
// platform_change: a platform changed an order it pushed (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §7)
const kind = (k: string) => k === 'platform_change' ? t('src.platform')
  : t(`ml.k.${['placed', 'addon', 'void', 'adjust', 'table', 'close', 'refund', 'opening', 'address', 'cash_round'].includes(k) ? k : 'change'}`)
const delta = (v: number) => (v > 0 ? '+' : v < 0 ? '−' : '±') + money(Math.abs(v), props.currency)
</script>

<template>
  <div class="stack moneylog" data-testid="money-log">
    <div v-if="error" class="banner bad small">{{ error }}</div>
    <div v-else-if="rows && !rows.length" class="small muted">{{ t('ml.empty') }}</div>
    <div v-for="r in rows ?? []" :key="r.id" class="row between small" data-testid="money-row">
      <span>{{ kind(r.kind) }}<span class="muted"> · {{ whenText(r.created_at, timezone) }}<template v-if="r.actor_name"> · {{ r.actor_name }}</template></span></span>
      <span v-if="r.kind === 'refund'">{{ t('ml.refunded', { s: money(r.refunded, currency) }) }}</span>
      <span v-else>{{ delta(r.delta_total) }} <span class="muted">{{ t('ml.total', { s: money(r.total, currency) }) }}</span></span>
    </div>
  </div>
</template>
