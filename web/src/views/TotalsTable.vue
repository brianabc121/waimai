<script setup lang="ts">
import { discountLabel, kindBadge } from '../coupons'
import { money, pick, t } from '../i18n'
import '../checkout'
import '../addresses'
import './service/homeStrings'
import '../cash'
import type { OrderDiscount, Totals } from '../types'
// discounts, when given, are shown one per line: the promotion and each coupon.
// creditPaid is what the order paid from the customer's store balance: the
// rest is what is still collected (docs/REFUND_BALANCE_DESIGN.md §5).
// service: a service order, whose lines are services (docs/ORDER_KIND_DESIGN.md)
// subLabel names the first line where it is not goods (a parcel order's charges)
defineProps<{ totals: Totals; currency: string; delivery: boolean; discounts?: OrderDiscount[]; creditPaid?: number; service?: boolean; subLabel?: string }>()
</script>

<template>
  <table class="totals">
    <tbody>
      <tr><td>{{ subLabel || t(service ? 'bk.subtotal' : 'subtotal') }}</td><td>{{ money(totals.subtotal, currency) }}</td></tr>
      <tr v-if="totals.packaging_fee"><td>{{ t('packaging_fee') }}</td><td>{{ money(totals.packaging_fee, currency) }}</td></tr>
      <tr v-if="delivery"><td>{{ t(service ? 'hv.fee' : 'delivery_fee') }}</td><td>{{ money(totals.delivery_fee, currency) }}</td></tr>
      <tr v-if="totals.service_charge"><td>{{ t('service_charge') }}</td><td>{{ money(totals.service_charge, currency) }}</td></tr>
      <tr v-if="totals.tax_amount && !totals.tax_inclusive"><td>{{ t('tax') }} {{ totals.tax_rate_bp / 100 }}%</td><td>{{ money(totals.tax_amount, currency) }}</td></tr>
      <template v-if="discounts?.length">
        <tr v-for="(d, i) in discounts" :key="i" class="disc" :class="{ plat: d.funded_by === 'platform' }" data-testid="discount-line">
          <td><i class="badge" :class="d.kind">{{ kindBadge(d.kind) }}</i>{{ discountLabel(d) }}</td><td>−{{ money(d.amount, currency) }}</td></tr>
      </template>
      <tr v-else-if="totals.discount" class="disc"><td>{{ pick(totals.promotion_name, totals.promotion_name_en) || t('discount') }}</td><td>−{{ money(totals.discount, currency) }}</td></tr>
      <tr v-if="totals.staff_discount" class="disc" data-testid="staff-discount-line"><td>{{ t('ck.staff_disc') }}</td><td>−{{ money(totals.staff_discount, currency) }}</td></tr>
      <tr v-if="totals.round_off" class="disc" data-testid="round-off-line"><td>{{ t(totals.adj_mode === 'round' ? 'ck.round_off' : 'ck.staff_disc') }}</td><td>−{{ money(totals.round_off, currency) }}</td></tr>
      <tr v-if="totals.cash_round" class="disc" data-testid="cash-round-line"><td>{{ t('cc.rc') }}</td><td>{{ totals.cash_round > 0 ? '−' : '+' }}{{ money(Math.abs(totals.cash_round), currency) }}</td></tr>
      <tr class="sum"><td>{{ t('total') }}</td><td>{{ money(totals.total, currency) }}</td></tr>
      <template v-if="creditPaid">
        <tr class="disc" data-testid="credit-paid-line"><td>{{ t('co.credit_line') }}</td><td>−{{ money(creditPaid, currency) }}</td></tr>
        <tr class="sum" data-testid="due-line"><td>{{ t('od.due') }}</td><td>{{ money(Math.max(0, totals.total - creditPaid), currency) }}</td></tr>
      </template>
      <tr v-if="totals.tax_amount && totals.tax_inclusive"><td class="muted small">{{ t('tax_included') }} {{ totals.tax_rate_bp / 100 }}%</td>
        <td class="muted small">{{ money(totals.tax_amount, currency) }}</td></tr>
    </tbody>
  </table>
</template>

<style scoped>
.badge { display: inline-block; font-style: normal; font-size: 11px; line-height: 17px; padding: 0 4px; border-radius: 4px; background: var(--brand); color: #fff; margin-inline-end: 6px; vertical-align: 1px; }
.badge.promotion, .badge.dish_promotion { background: #d97706; } .badge.store_delivery { background: #b8792a; } .badge.platform_free { background: #6d28d9; }
.plat td:last-child { color: #6d28d9; }
</style>
