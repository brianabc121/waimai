<script setup lang="ts">
// Overtime (docs/STAFF_REQUEST_DESIGN.md §6.8): the day, from when to when
// (an end before the start runs into the next day), and how it is made up:
// time off in lieu, or paid (only listed for the monthly sheet; the money is
// worked out outside the system).
import { computed } from 'vue'
import { t } from '../../i18n'
import { amountText, type OvertimeAsk } from '../../requests'
import './strings'

const props = defineProps<{ today: string }>()
const ask = defineModel<OvertimeAsk>({ required: true })
const mins = (s: string) => { const [h, m] = s.split(':').map(Number); return h * 60 + m }
const hours = computed(() => {
  if (!ask.value.start || !ask.value.end) return 0
  let d = mins(ask.value.end) - mins(ask.value.start)
  if (d <= 0) d += 1440
  return Math.round(d / 60 * 100) / 100
})
const earliest = computed(() => {
  if (!props.today) return ''
  const d = new Date(props.today + 'T00:00:00Z'); d.setUTCDate(d.getUTCDate() - 60)
  return d.toISOString().slice(0, 10)
})
</script>

<template>
  <div class="stack otf" data-testid="ot-form">
    <label class="otf-l">{{ t('rq.ot.day') }}<input v-model="ask.day" type="date" :min="earliest" data-testid="ot-day" /></label>
    <div class="row otf-times">
      <label class="otf-l">{{ t('rq.ot.start') }}<input v-model="ask.start" type="time" data-testid="ot-start" /></label>
      <label class="otf-l">{{ t('rq.ot.end') }}<input v-model="ask.end" type="time" data-testid="ot-end" /></label>
    </div>
    <p class="small muted" data-testid="ot-hours">{{ t('rq.ot.hours', { n: amountText(hours, 'hour') }) }}<template v-if="ask.end && ask.start && ask.end <= ask.start"> {{ t('rq.ot.next_day') }}</template></p>
    <div class="otf-pay">
      <label v-for="p in (['comp', 'pay'] as const)" :key="p" class="otf-opt" :class="{ on: ask.pay === p }" :data-pay="p">
        <input v-model="ask.pay" type="radio" :value="p" /><span><b>{{ t('rq.ot.' + p + '_long') }}</b><br /><small class="muted">{{ t('rq.ot.' + p + '_hint') }}</small></span></label>
    </div>
  </div>
</template>

<style scoped>
.otf-l { display: grid; gap: 4px; font-size: 13px; color: var(--muted); }
.otf-l input { color: var(--ink); }
.otf-times { gap: 10px; } .otf-times > * { flex: 1; }
.otf-pay { display: grid; gap: 6px; }
.otf-opt { display: flex; gap: 8px; align-items: flex-start; border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; cursor: pointer; }
.otf-opt.on { border-color: var(--brand); background: #fff8f3; }
</style>
