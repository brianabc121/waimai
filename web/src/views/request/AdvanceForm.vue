<script setup lang="ts">
// Borrowing (docs/STAFF_REQUEST_DESIGN.md §7.1, effect picture 05): how much,
// how it comes back (cash, so much off each month's pay, against later
// claims) and by when. No interest and no fee; only the owner approves it.
import { currencySymbol, money, t } from '../../i18n'
import type { AdvanceAsk } from '../../requests'
import './moneyStrings'

defineProps<{ currency: string; today: string; owed?: number | null; cap?: number | null }>()
const ask = defineModel<AdvanceAsk>({ required: true })
// typed in the store's money with cents, kept in cents
const major = (v: number) => v ? String(v / 100) : ''
const minor = (s: string) => Math.max(0, Math.round(Number(s || 0) * 100))
const val = (e: Event) => (e.target as HTMLInputElement).value
</script>

<template>
  <div class="stack mf" data-testid="adv-form">
    <label class="mf-l">{{ t('jc.f.amount') }}
      <span class="mf-amt"><span>{{ currencySymbol(currency) }}</span>
        <input :value="major(ask.amount)" type="number" min="0" step="0.01" inputmode="decimal" data-testid="adv-amount" @input="ask.amount = minor(val($event))" /></span></label>
    <p v-if="owed" class="small bad" data-testid="adv-owed">{{ t('jc.f.owe_now', { n: money(owed, currency) }) }}</p>
    <p v-if="cap" class="small muted">{{ t('jc.f.cap', { n: money(cap, currency) }) }}</p>
    <div class="mf-opts">
      <label v-for="r in (['cash', 'payroll', 'expense'] as const)" :key="r" class="mf-opt" :class="{ on: ask.repay === r }" :data-repay="r">
        <input v-model="ask.repay" type="radio" :value="r" /><span><b>{{ t('jc.repay.' + r) }}</b><br /><small class="muted">{{ t('jc.repay.' + r + '_hint') }}</small></span></label>
    </div>
    <label v-if="ask.repay === 'payroll'" class="mf-l">{{ t('jc.f.per_month') }}
      <span class="mf-amt"><span>{{ currencySymbol(currency) }}</span>
        <input :value="major(ask.per_month)" type="number" min="0" step="0.01" inputmode="decimal" data-testid="adv-month" @input="ask.per_month = minor(val($event))" /></span></label>
    <label class="mf-l">{{ t('jc.f.by_day') }}<input v-model="ask.by_day" type="date" :min="today" data-testid="adv-by" /></label>
    <p class="small muted">{{ t('jc.f.no_interest') }}</p>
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
.bad { color: var(--bad); }
</style>
