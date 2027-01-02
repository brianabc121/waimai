<script setup lang="ts">
// 短工日历 (docs/JOBS_RESEARCH_DESIGN.md §3): the one-off jobs by the day.
// A row of the days from the first with work, each with how many; below, the
// jobs under the first day each has left. A day picked shows every job that
// works it. #item draws a job.
import { computed } from 'vue'
import { intlTag, t } from '../../i18n'
import { dayShort, type JobCard } from '../../jobs'
import { byDay, dayRow, onDay } from '../../jobFit'

const props = defineProps<{ jobs: JobCard[]; today: string; day: string }>()
const emit = defineEmits<{ 'update:day': [day: string] }>()
const days = computed(() => dayRow(props.jobs, props.today))
const groups = computed(() => props.day ? [{ date: props.day, jobs: onDay(props.jobs, props.day, props.today), also: [] as JobCard[] }] : byDay(props.jobs, props.today))
const week = (d: string) => new Date(d + 'T12:00:00').toLocaleDateString(intlTag(), { weekday: 'short' })
const num = (d: string) => Number(d.slice(8))
</script>

<template>
  <div class="jcal" data-testid="jobs-calendar">
    <div v-if="!jobs.length" class="card none" data-testid="jobs-cal-none">{{ t('jb.cal.none') }}</div>
    <div v-else class="days" role="group" :aria-label="t('jb.cal')">
      <button v-for="d in days" :key="d.date" type="button" :class="{ on: day === d.date, off: !d.n }" :disabled="!d.n" :aria-pressed="day === d.date" :aria-label="`${dayShort(d.date)} ${week(d.date)} ${t('jb.cal.n', { n: d.n })}`" data-testid="jobs-cal-day" :data-date="d.date" :data-n="d.n"
        @click="emit('update:day', day === d.date ? '' : d.date)">
        <small>{{ num(d.date) === 1 ? dayShort(d.date) : week(d.date) }}</small><b>{{ num(d.date) }}</b><i>{{ d.n ? t('jb.cal.n', { n: d.n }) : '' }}</i></button>
    </div>
    <section v-for="g in groups" :key="g.date" data-testid="jobs-cal-group" :data-date="g.date">
      <h3><b>{{ dayShort(g.date) }} {{ week(g.date) }}</b><small>{{ t('jb.cal.n', { n: g.jobs.length }) }}</small>
        <button v-if="day" type="button" data-testid="jobs-cal-all" @click="emit('update:day', '')">{{ t('jb.cal.all') }}</button></h3>
      <div class="items"><slot v-for="j in g.jobs" :key="j.id" name="item" :job="j" /></div>
      <button v-if="g.also.length" type="button" class="also" data-testid="jobs-cal-also" @click="emit('update:day', g.date)">{{ t('jb.cal.also', { n: g.also.length }) }} ›</button>
    </section>
  </div>
</template>

<style scoped>
.jcal { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; }
/* a week at a time, later days by scrolling */
.days { display: grid; grid-auto-flow: column; grid-auto-columns: calc((100% - 30px) / 7); gap: 5px; overflow-x: auto; scrollbar-width: none; scroll-snap-type: x proximity; }
.days::-webkit-scrollbar { display: none; }
.days button { display: grid; justify-items: center; gap: 1px; min-width: 0; min-height: 0; padding: 6px 0 5px; border: 1px solid #eee0cb; border-radius: 11px; background: var(--paper); color: var(--muted); font: inherit; line-height: 1.3; scroll-snap-align: start; cursor: pointer; }
.days small { max-width: 100%; overflow: hidden; font-size: 12px; white-space: nowrap; }
.days b { font-size: 17px; line-height: 1.25; color: var(--ink); }
.days i { height: 16px; max-width: 100%; overflow: hidden; font-size: 11.5px; font-style: normal; font-weight: 700; color: #1f7a4a; white-space: nowrap; }
.days .off { opacity: .5; cursor: default; }
.days .on { border-color: var(--red); background: var(--red); color: #f8dcc8; }
.days .on b, .days .on i { color: #fff; }
.days button:focus-visible { outline: 2px solid var(--red); outline-offset: -3px; }
section { display: grid; grid-template-columns: minmax(0, 1fr); gap: 8px; }
h3 { display: flex; align-items: baseline; gap: 8px; margin: 2px 2px -1px; font-size: 13px; font-weight: 400; color: var(--muted); }
h3 b { font-size: 15.5px; color: var(--ink); }
h3 small { font-size: 13px; }
h3 button { margin-inline-start: auto; min-height: 0; padding: 0; border: 0; background: none; color: var(--red); font: inherit; cursor: pointer; }
.items { display: grid; grid-template-columns: minmax(0, 1fr); gap: 8px; }
.also { justify-self: start; min-height: 0; padding: 2px; border: 0; background: none; color: var(--red); font: inherit; font-size: 13px; cursor: pointer; }
.none { padding: 32px 16px; text-align: center; color: var(--muted); }
@media (min-width: 768px) and (max-width: 1023px) { .items { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; } .days { grid-auto-columns: calc((100% - 45px) / 10); } }
</style>
