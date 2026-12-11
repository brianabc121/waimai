<script setup lang="ts">
// Leaving (docs/STAFF_REQUEST_DESIGN.md §7.7): the last day worked. Only the
// owner approves it; the day after, the person is taken off, their shifts
// after it are given up, and the money between them and the store is
// squared up (the owner is told if it is not).
import { money, t } from '../../i18n'
import type { ResignAsk } from '../../requests'
import './moneyStrings'

defineProps<{ today: string; due?: number; currency?: string }>()
const ask = defineModel<ResignAsk>({ required: true })
</script>

<template>
  <div class="stack mf" data-testid="resign-form">
    <label class="mf-l">{{ t('jc.z.last_day') }}<input v-model="ask.last_day" type="date" :min="today" data-testid="resign-day" /></label>
    <p v-if="due" class="small" :class="due < 0 ? 'bad' : 'ok'" data-testid="resign-due">{{ due < 0 ? t('jc.z.you_owe', { n: money(-due, currency) }) : t('jc.z.owed_you', { n: money(due, currency) }) }}</p>
    <p class="small muted">{{ t('jc.z.hint') }}</p>
  </div>
</template>

<style scoped>
.mf-l { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.mf-l input { color: var(--ink); }
.bad { color: var(--bad); } .ok { color: var(--ok); }
</style>
