<script setup lang="ts">
// The time price of a kind of table (计时价, docs/SERVICE_DESIGN.md §5.10,
// rule G6): blocks, standard and peak prices, peak hours by day, grace,
// at least how many blocks, the fee's name. It edits the plan in place.
import { computed } from 'vue'
import { t, toMinor } from '../../i18n'
import type { PeakSpan, TimedPlan } from '../../service'
import { DAYS, dayName, planLine } from './venue'

const props = defineProps<{ plan: TimedPlan; currency: string }>()
const priceText = computed({ get: () => props.plan.price ? String(props.plan.price / 100) : '', set: v => { props.plan.price = toMinor(v) } })
const peakText = computed({ get: () => props.plan.peak_price ? String(props.plan.peak_price / 100) : '', set: v => { props.plan.peak_price = toMinor(v) } })
function addPeak() { props.plan.peaks.push({ days: [1, 2, 3, 4, 5], from: '18:00', to: '02:00' }) }
function toggleDay(s: PeakSpan, d: number) {
  s.days = s.days.includes(d) ? s.days.filter(x => x !== d) : [...s.days, d].sort()
}
function setDays(s: PeakSpan, days: number[]) { s.days = [...days] }
</script>

<template>
  <div class="tp" data-testid="timed-plan">
    <h3>{{ t('vn.plan') }}</h3>
    <div class="grid">
      <label>{{ t('vn.block_min') }}<input v-model.number="plan.block_min" type="number" min="5" max="240" data-testid="tp-block" /></label>
      <label>{{ t('vn.price') }}<input v-model="priceText" inputmode="decimal" data-testid="tp-price" /></label>
      <label>{{ t('vn.grace') }}<input v-model.number="plan.grace_min" type="number" min="0" :max="plan.block_min - 1" :title="t('vn.grace_hint')" data-testid="tp-grace" /></label>
      <label>{{ t('vn.min_blocks') }}<input v-model.number="plan.min_blocks" type="number" min="1" max="24" data-testid="tp-min" /></label>
      <label>{{ t('vn.label') }}<input v-model="plan.label" maxlength="10" placeholder="台费" /></label>
      <label>English<input v-model="plan.label_en" maxlength="30" placeholder="Table fee" /></label>
    </div>
    <p class="muted small">{{ t('vn.grace_hint') }}</p>
    <h3>{{ t('vn.peaks') }}</h3>
    <p class="muted small">{{ t('vn.peaks_hint') }}</p>
    <label v-if="plan.peaks.length" class="one">{{ t('vn.peak_price') }}<input v-model="peakText" inputmode="decimal" data-testid="tp-peak-price" /></label>
    <div v-for="(s, i) in plan.peaks" :key="i" class="peak" data-testid="tp-peak">
      <div class="days">
        <button v-for="d in DAYS" :key="d" type="button" class="day" :class="{ on: s.days.includes(d) }" @click="toggleDay(s, d)">{{ dayName(d) }}</button>
        <button type="button" class="btn small link" @click="setDays(s, [1, 2, 3, 4, 5])">{{ t('vn.weekdays') }}</button>
        <button type="button" class="btn small link" @click="setDays(s, [0, 6])">{{ t('vn.weekend') }}</button>
      </div>
      <div class="times">
        <input v-model="s.from" type="time" data-testid="tp-from" /> – <input v-model="s.to" type="time" data-testid="tp-to" />
        <button type="button" class="btn small link" @click="plan.peaks.splice(i, 1)">✕</button>
      </div>
    </div>
    <button type="button" class="btn small" data-testid="tp-add-peak" @click="addPeak">+ {{ t('vn.add_peak') }}</button>
    <p v-if="plan.price" class="ox-tip small">{{ planLine(plan, currency) }}</p>
  </div>
</template>

<style scoped>
.tp { display: grid; gap: 8px; margin-bottom: 12px; }
.tp h3 { margin: 6px 0 0; }
.grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(140px, 1fr)); gap: 8px; }
.grid label, .one { display: grid; gap: 4px; }
.one { max-width: 200px; }
.peak { border: 1px solid var(--line); border-radius: 10px; padding: 8px; display: grid; gap: 6px; }
.days { display: flex; flex-wrap: wrap; gap: 4px; align-items: center; }
.day { border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 3px 9px; font: inherit; font-size: 13px; cursor: pointer; }
.day.on { background: var(--brand); border-color: var(--brand); color: #fff; }
.times { display: flex; gap: 6px; align-items: center; }
.times input { width: auto; }
</style>
