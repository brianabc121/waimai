<script setup lang="ts">
// Buying for the store (docs/STAFF_REQUEST_DESIGN.md §7.3): what, about how
// much, and how it is paid — money from the store first, the person's own
// and claimed after, or the store paying the supplier. Approved first,
// bought after; the receipts come once it is bought.
import { currencySymbol, t } from '../../i18n'
import { purchaseHows, type PurchaseAsk } from '../../requests'
import './moneyStrings'

defineProps<{ currency: string }>()
const ask = defineModel<PurchaseAsk>({ required: true })
const what = defineModel<string>('title', { required: true })
const major = (v: number) => v ? String(v / 100) : ''
const minor = (s: string) => Math.max(0, Math.round(Number(s || 0) * 100))
const val = (e: Event) => (e.target as HTMLInputElement).value
</script>

<template>
  <div class="stack mf" data-testid="buy-form">
    <label class="mf-l">{{ t('jc.c.what') }}<input v-model="what" maxlength="60" :placeholder="t('jc.c.what_ph')" data-testid="buy-what" /></label>
    <label class="mf-l">{{ t('jc.c.budget') }}
      <span class="mf-amt"><span>{{ currencySymbol(currency) }}</span>
        <input :value="major(ask.amount)" type="number" min="0" step="0.01" inputmode="decimal" data-testid="buy-amount" @input="ask.amount = minor(val($event))" /></span></label>
    <div class="mf-opts">
      <label v-for="h in purchaseHows" :key="h" class="mf-opt" :class="{ on: ask.how === h }" :data-how="h">
        <input v-model="ask.how" type="radio" :value="h" /><span><b>{{ t('jc.how.' + h) }}</b><br /><small class="muted">{{ t('jc.how.' + h + '_hint') }}</small></span></label>
    </div>
    <label class="mf-l">{{ t(ask.how === 'supplier' ? 'jc.c.supplier' : 'jc.f.vendor') }}<input v-model="ask.vendor" maxlength="60" :placeholder="t('jc.f.vendor_ph')" data-testid="buy-vendor" /></label>
    <p class="small muted">{{ t('jc.c.hint') }}</p>
  </div>
</template>

<style scoped>
.mf-l { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.mf-l input { color: var(--ink); }
.mf-amt { display: flex; align-items: center; gap: 6px; color: var(--ink); font-size: 18px; font-weight: 700; }
.mf-amt input { flex: 1; min-width: 0; font-size: 18px; }
.mf-opts { display: grid; gap: 6px; }
.mf-opt { display: flex; gap: 8px; align-items: flex-start; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; cursor: pointer; }
.mf-opt.on { border-color: var(--brand); background: #fff8f3; }
</style>
