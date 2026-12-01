<script setup lang="ts">
// "上班时间" in one place (docs/SEEKER_CARD_DESIGN.md §5): full or part time,
// the days with shortcuts, the shifts, and when to start, "now" and "next
// Monday" before any calendar. Used by the card's sheet and the first steps.
import { computed, ref } from 'vue'
import { t } from '../../i18n'
import { JOB_KINDS, SEEKER_PARTS, dayDot, dayShort, kindName, type SeekerCard } from '../../jobs'
import { DAY_PRESETS, nextMonday, presetOf, ymd, type DayPreset } from '../../seekerCard'

const card = defineModel<SeekerCard>({ required: true })
const ICONS: Record<string, string> = {
  morning: 'M3 18h18M7 18a5 5 0 0 1 10 0M12 5v4M5.6 10.6 7 12M18.4 10.6 17 12',
  noon: 'M12 16a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4',
  evening: 'M20 14.5A8 8 0 0 1 9.5 4a8 8 0 1 0 10.5 10.5z',
}
const today = ymd(new Date()), monday = nextMonday()
const picking = ref(false)
const startMode = computed(() => !card.value.start_on ? '' : card.value.start_on <= today ? 'now' : card.value.start_on === monday ? 'mon' : 'pick')
const preset = computed(() => presetOf(card.value.days))

function flip<T>(list: T[], v: T): T[] { return list.includes(v) ? list.filter(x => x !== v) : [...list, v] }
const setPreset = (p: DayPreset) => { card.value.days = preset.value === p ? [] : [...DAY_PRESETS[p]] }
function setStart(m: 'now' | 'mon' | 'pick') {
  picking.value = m === 'pick'
  if (m === 'now') card.value.start_on = startMode.value === 'now' ? '' : today
  else if (m === 'mon') card.value.start_on = startMode.value === 'mon' ? '' : monday
}
</script>

<template>
  <div class="stm">
    <div class="lbl">{{ t('jb.c.kinds') }}<small>{{ t('jb.sc.multi') }}</small></div>
    <div class="kinds">
      <button v-for="k in JOB_KINDS" :key="k" type="button" class="kd" :class="{ on: card.kinds.includes(k) }" :aria-pressed="card.kinds.includes(k)" :data-kind="k"
        @click="card.kinds = flip(card.kinds, k)"><b>{{ kindName(k) }}</b><small>{{ t('jb.sc.kh.' + k) }}</small></button>
    </div>

    <div class="lbl">{{ t('jb.sc.days') }}
      <span class="qk"><button v-for="p in (['all', 'work', 'end'] as const)" :key="p" type="button" :class="{ on: preset === p }" :data-preset="p" @click="setPreset(p)">{{ t('jb.sc.p.' + p) }}</button></span></div>
    <div class="days">
      <button v-for="d in 7" :key="d" type="button" :class="{ on: card.days.includes(d) }" :aria-pressed="card.days.includes(d)" :aria-label="t('jb.sc.dn.' + d)" :data-day="d"
        @click="card.days = flip(card.days, d).sort((a, b) => a - b)">{{ dayDot(d) }}</button>
    </div>

    <div class="lbl">{{ t('jb.sc.shift') }}<small>{{ t('jb.sc.multi') }}</small></div>
    <div class="shifts">
      <button v-for="p in SEEKER_PARTS" :key="p" type="button" class="sh" :class="{ on: card.parts.includes(p) }" :aria-pressed="card.parts.includes(p)" :data-part="p"
        @click="card.parts = flip(card.parts, p)">
        <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path :d="ICONS[p]" /></svg>
        <b>{{ t('jb.part.' + p) }}</b><small>{{ t('jb.sc.ph.' + p) }}</small></button>
    </div>

    <div class="lbl">{{ t('jb.c.start_on') }}</div>
    <div class="starts">
      <button type="button" :class="{ on: startMode === 'now' }" data-start="now" @click="setStart('now')">{{ t('jb.sc.start_now') }}</button>
      <button type="button" :class="{ on: startMode === 'mon' }" data-start="mon" @click="setStart('mon')">{{ t('jb.sc.start_mon', { day: dayShort(monday) }) }}</button>
      <button type="button" :class="{ on: startMode === 'pick' || picking }" data-start="pick" @click="setStart('pick')">
        <svg viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M4 6h16v14H4zM4 10h16M8 3v4M16 3v4" /></svg>
        {{ startMode === 'pick' ? dayShort(card.start_on) : t('jb.sc.start_pick') }}</button>
    </div>
    <input v-if="picking" v-model="card.start_on" type="date" :min="today" class="date" data-testid="seeker-start" />
  </div>
</template>

<style scoped>
.stm { display: grid; gap: 10px; }
.lbl { display: flex; align-items: center; gap: 8px; font-size: 13.5px; font-weight: 600; flex-wrap: wrap; }
.lbl small { font-weight: 400; color: var(--faint, #a8968a); font-size: 12px; }
.qk { margin-inline-start: auto; display: flex; gap: 6px; flex-wrap: wrap; }
.qk button { font: inherit; font-size: 12px; font-weight: 500; color: var(--red, #a02c20); border: 1px solid #e9c2b6; border-radius: 999px; padding: 0 10px; line-height: 24px; background: #fff; cursor: pointer; }
.qk button.on { background: var(--red, #a02c20); color: #fff; border-color: var(--red, #a02c20); }
.kinds, .shifts { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; }
.kd, .sh { position: relative; font: inherit; text-align: start; border-radius: 12px; background: #fff; border: 1px solid #eadbc6; padding: 9px 10px; display: grid; gap: 1px; align-content: start; color: var(--ink, #3b1f14); cursor: pointer; min-width: 0; }
.sh { justify-items: center; text-align: center; padding: 10px 6px 9px; gap: 3px; }
.sh svg { color: #c08a2c; }
.kd b, .sh b { font-size: 14.5px; font-weight: 600; overflow-wrap: anywhere; }
.kd small, .sh small { font-size: 11.5px; color: var(--faint, #a8968a); line-height: 1.35; overflow-wrap: anywhere; }
.kd.on, .sh.on { border: 1.5px solid var(--red, #a02c20); background: #fff3ee; }
.kd.on b, .sh.on b, .sh.on svg { color: var(--red, #a02c20); }
.kd.on::after, .sh.on::after { content: ""; position: absolute; top: -6px; inset-inline-end: -6px; width: 20px; height: 20px; border-radius: 50%; border: 2px solid var(--paper, #fffaf2);
  background: var(--red, #a02c20) url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='%23fff' stroke-width='3.2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='M5 12.5l4.5 4.5L19 7.5'/%3E%3C/svg%3E") center / 12px no-repeat; }
.days { display: grid; grid-template-columns: repeat(7, minmax(0, 1fr)); gap: 6px; }
.days button { aspect-ratio: 1; max-width: 44px; width: 100%; justify-self: center; border-radius: 50%; font: inherit; font-size: 14px; background: #fff; border: 1px solid #e3d3bd; color: #8a7666; cursor: pointer; padding: 0; overflow: hidden; }
.days button.on { background: var(--red, #a02c20); border-color: var(--red, #a02c20); color: #fff; font-weight: 700; }
.starts { display: flex; flex-wrap: wrap; gap: 7px; }
.starts button { font: inherit; font-size: 13.5px; line-height: 34px; padding: 0 14px; border-radius: 999px; background: #fff; border: 1px solid #e3d3bd; color: #5b4636; display: inline-flex; align-items: center; gap: 5px; cursor: pointer; }
.starts button.on { background: var(--red, #a02c20); border-color: var(--red, #a02c20); color: #fff; font-weight: 600; }
.date { font: inherit; font-size: 15px; border: 1px solid var(--line, #e6d8c4); border-radius: 10px; padding: 8px 10px; background: #fff; }
</style>
