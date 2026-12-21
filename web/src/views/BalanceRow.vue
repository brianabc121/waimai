<script setup lang="ts">
// The store balance as the first way to pay (docs/BALANCE_FIRST_DESIGN.md
// §4.1, §4.2, Q10): what the customer holds, written as cash and bonus,
// where it is good, a switch to leave it out this time, and what it takes
// off this order.
import { money, t } from '../i18n'
import type { ChainWallet } from '../types'
import '../balanceFirst'

defineProps<{ balance: number; bonus: number; chain?: ChainWallet | null; off: number; currency: string }>()
const use = defineModel<boolean>({ required: true })
</script>

<template>
  <label class="bal-row" :class="{ on: use }" data-testid="use-credit">
    <input v-model="use" type="checkbox" />
    <span class="grow">
      <b>{{ t('bf.balance') }} {{ money(balance, currency) }}</b>
      <small data-testid="credit-parts">{{ t('bf.parts', { cash: money(balance - bonus, currency), bonus: money(bonus, currency) }) }}
        · {{ chain ? t('bf.chain', { chain: chain.name }) : t('bf.here') }}</small>
    </span>
    <b v-if="use && off" class="off" data-testid="credit-off">−{{ money(off, currency) }}</b>
  </label>
</template>

<style scoped>
.bal-row { display: flex; align-items: center; gap: 12px; padding: 10px 12px; border: 1px solid var(--gold, #d9b26b); border-radius: 10px; background: #fff8ea; cursor: pointer; }
.bal-row input { width: 18px; height: 18px; accent-color: var(--red); flex: none; }
.bal-row .grow { flex: 1; min-width: 0; display: flex; flex-direction: column; }
.bal-row small { color: var(--muted); }
.bal-row .off { color: var(--red); white-space: nowrap; }
</style>
