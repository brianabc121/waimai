<script setup lang="ts">
// Choosing when (docs/SERVICE_STORE_STYLE_DESIGN.md FD13): each day with how
// many times it has left, the last few in red, a full one faint; the day's
// times under 上午、下午、晚上, the first of all marked green. A row of days
// that scrolls on a phone, rows of four in the panel (grid).
import { computed, nextTick, ref, watch } from 'vue'
import { t } from '../../i18n'
import type { SlotDay } from '../../service'
import { few, partsOf } from './svcLook'
import { dayName } from './svcWords'

const props = defineProps<{ days: SlotDay[]; day: string; time: string; today: string; loading: boolean; first: { day: string; time: string } | null; grid?: boolean }>()
defineEmits<{ day: [d: string]; time: [x: string] }>()
// a day the store rests is not listed
const list = computed(() => props.days.filter(d => d.times.length || d.full))
const all = ref(false)
const shown = computed(() => {
  if (!props.grid || all.value || list.value.length <= 8) return list.value
  const l = list.value.slice(0, 7), on = list.value.find(d => d.day === props.day)
  return !on || l.includes(on) ? l : [...l.slice(0, 6), on]
})
const parts = computed(() => partsOf(props.days.find(d => d.day === props.day)?.times ?? []))
const left = (d: SlotDay) => !d.times.length ? t('bk.c.full') : t(few(d.times.length) ? 'bk.p.left' : 'bk.p.n', { n: d.times.length })
// the day chosen is in sight, also one far along
const row = ref<HTMLElement | null>(null)
watch(() => [props.day, list.value.length], async () => {
  await nextTick()
  const r = row.value, b = r?.querySelector<HTMLElement>('.on')
  if (!r || !b || props.grid) return
  const x = b.getBoundingClientRect(), o = r.getBoundingClientRect()
  if (x.left < o.left || x.right > o.right) r.scrollLeft += x.left + x.width / 2 - o.left - o.width / 2
}, { immediate: true })
</script>

<template>
  <div class="when" :class="{ grid }">
    <div v-if="list.length" ref="row" class="days">
      <button v-for="d in shown" :key="d.day" type="button" class="day" :class="{ on: day === d.day, few: few(d.times.length), off: !d.times.length }" :disabled="!d.times.length" :aria-pressed="day === d.day"
        data-testid="book-day" :data-day="d.day" @click="$emit('day', d.day)"><b data-fit>{{ dayName(d.day, today, true) }}</b><small data-fit>{{ left(d) }}</small></button>
      <button v-if="shown.length < list.length" type="button" class="day mo" data-testid="book-days-all" @click="all = true">{{ t('bk.p.more_days') }} ›</button>
    </div>
    <p v-if="!parts.length" class="no" :data-testid="loading ? undefined : 'book-no-times'">{{ loading ? t('loading') : t(list.length ? 'bk.c.no_times' : 'bk.p.all_full') }}</p>
    <div v-for="p in parts" :key="p.part" class="part">
      <div class="h"><b>{{ t('bk.p.' + p.part) }}</b><small>{{ t('bk.p.still', { n: p.times.length }) }}</small></div>
      <div class="times">
        <button v-for="x in p.times" :key="x" type="button" class="tm" :class="{ on: time === x, first: first?.day === day && first?.time === x }" :aria-pressed="time === x" data-testid="book-time" @click="$emit('time', x)">{{ x }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.when { display: grid; gap: 11px; min-width: 0; }
button { font: inherit; color: var(--ink); cursor: pointer; border: 1px solid #e3d3bb; background: #fffdf9; border-radius: 10px; }
.days { display: flex; gap: 7px; overflow-x: auto; margin: 0 -14px; padding: 1px 14px 2px; scrollbar-width: none; }
.days::-webkit-scrollbar { display: none; }
.day { flex: none; min-width: 72px; min-height: 48px; padding: 5px 8px; display: grid; justify-items: center; align-content: center; gap: 1px; }
.day b { font-size: 13.5px; white-space: nowrap; } .day small { font-size: 12px; color: var(--muted); white-space: nowrap; }
.day.few { border-color: #e2a79d; background: #fff4f2; } .day.few small { color: var(--red, var(--brand)); font-weight: 600; }
.day.on { background: var(--brand); border-color: var(--brand); } .day.on b, .day.on small { color: #fff; }
.day.off { opacity: .5; cursor: default; }
.day.mo { font-size: 12.5px; color: var(--muted); }
.h { display: flex; align-items: baseline; gap: 8px; margin-bottom: 6px; } .h b { font-size: 13.5px; } .h small { font-size: 12.5px; color: var(--muted); }
.times { display: grid; grid-template-columns: repeat(auto-fill, minmax(72px, 1fr)); gap: 7px; }
.tm { padding: 7px 2px; font-size: 14px; font-weight: 600; }
.tm.first { border-color: #1f7a3f; box-shadow: inset 0 0 0 1px #1f7a3f; color: #1f7a3f; }
.tm.on { background: var(--brand); border-color: var(--brand); box-shadow: none; color: #fff; }
.no { margin: 0; font-size: 13px; color: var(--muted); }
.grid .days { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); margin: 0; padding: 0; overflow: visible; }
.grid .day { min-width: 0; padding: 5px 2px; } .grid .day b, .grid .day small { white-space: normal; overflow-wrap: anywhere; text-align: center; line-height: 1.3; max-width: 100%; }
.grid .times { grid-template-columns: repeat(4, minmax(0, 1fr)); } .grid .tm { font-size: 13.5px; }
@media (min-width: 768px) { .when:not(.grid) .days { flex-wrap: wrap; overflow: visible; margin: 0; padding: 0; } }
</style>
