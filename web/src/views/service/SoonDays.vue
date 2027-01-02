<script setup lang="ts">
// "最早可约" (docs/SERVICE_STORE_STYLE_DESIGN.md FD3): a week of days with
// the first time each is free from. A day tapped is kept for the booking
// page. Until something is picked the times are the store's shortest
// service's (read with the page); then they are asked for what was picked.
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { post } from '../../api'
import { t } from '../../i18n'
import { todayIn, type BookingSoon, type SlotDay, type StoreBooking } from '../../service'
import type { BookPick } from './svcLook'
import { dayName } from './svcWords'

const props = defineProps<{ slug: string; soon: BookingSoon | null; info: StoreBooking | null; timezone: string; pick: BookPick; grid?: boolean }>()
const today = computed(() => todayIn(props.timezone))
type Day = { day: string; first: string; full: boolean }
const mine = ref<Day[] | null>(null)
let turn = 0, timer = 0
watch(() => JSON.stringify(props.pick.lines), () => {
  const n = ++turn
  clearTimeout(timer)
  if (!props.pick.lines.length) { mine.value = null; return }
  timer = window.setTimeout(async () => {
    const lines = props.pick.lines.map(l => ({ guest: 1, item_id: l.item_id, option_ids: l.option_ids, staff_id: 0 }))
    const home = props.info && !props.info.settings.visit
    const r = await post<{ days: SlotDay[] }>(`/stores/${props.slug}/booking/slots`, { from: today.value, days: 7, lines, where: home ? 'home' : 'visit' }).catch(() => null)
    if (n === turn && r) mine.value = r.days.map(d => ({ day: d.day, first: d.times[0] ?? '', full: d.full }))
  }, 300)
}, { immediate: true })
onBeforeUnmount(() => { turn++; clearTimeout(timer) })

const days = computed<Day[]>(() => mine.value ?? props.soon?.days ?? [])
const first = computed(() => days.value.find(d => d.first))
// the day kept, else the first with something free, where the booking page opens too
const on = computed(() => days.value.some(d => d.day === props.pick.day && d.first) ? props.pick.day : first.value?.day ?? '')
// eslint-disable-next-line vue/no-mutating-props -- the pick is shared by the blocks of the page
function choose(d: Day) { props.pick.day = d.day; props.pick.time = '' }
</script>

<template>
  <section v-if="!soon || days.length" class="sd" :class="{ grid }" data-testid="soon-days">
    <header><b>{{ t('bk.s.soonest') }}</b>
      <span v-if="first" class="first" data-testid="soon-first">{{ dayName(first.day, today) }} {{ first.first }}</span>
      <span v-else-if="soon" class="none">{{ t('bk.s.week_full') }}</span>
      <small v-if="!grid">{{ t('bk.s.any_day') }}</small></header>
    <div v-if="!soon && !mine" class="row" aria-hidden="true"><i v-for="n in grid ? 4 : 5" :key="n" class="wait"></i></div>
    <div v-else class="row">
      <button v-for="d in days" :key="d.day" type="button" :class="{ on: d.day === on, off: !d.first }" :disabled="!d.first" :aria-pressed="d.day === on" data-testid="soon-day" :data-day="d.day" @click="choose(d)">
        <b data-fit>{{ dayName(d.day, today, !grid) }}</b><span data-fit>{{ d.first ? t('bk.s.from', { time: d.first }) : t(d.full ? 'bk.c.full' : 'bk.day_off') }}</span></button>
    </div>
  </section>
</template>

<style scoped>
.sd header { display: flex; flex-wrap: wrap; align-items: baseline; gap: 2px 9px; }
header b { font-size: 15px; } .first { font-size: 14px; font-weight: 700; color: #1f7a3f; }
header small { margin-inline-start: auto; font-size: 12px; color: var(--muted); } .none { font-size: 13px; color: var(--muted); }
.row { display: flex; gap: 7px; overflow-x: auto; margin: 8px -14px 0; padding: 1px 14px 2px; scrollbar-width: none; }
.row::-webkit-scrollbar { display: none; }
.row button, .wait { flex: none; min-width: 74px; height: 47px; border: 1px solid #e3d3bb; background: #fffdf9; border-radius: 10px; padding: 4px 8px; font: inherit; color: var(--ink); cursor: pointer; display: grid; justify-items: center; align-content: center; gap: 1px; }
.row b { font-size: 13.5px; } .row span { font-size: 12px; white-space: nowrap; }
.row .on { border-color: var(--brand); box-shadow: 0 0 0 1px var(--brand); background: #fff4f2; color: var(--brand); }
.row .off { opacity: .5; cursor: default; }
.wait { background: #f3e6d2; border-color: transparent; opacity: .6; }
.grid .row { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); margin: 8px 0 0; padding: 0; overflow: visible; }
.grid .row button, .grid .wait { min-width: 0; height: auto; min-height: 47px; padding: 4px 3px; }
.grid .row b, .grid .row span { width: 100%; text-align: center; white-space: normal; overflow-wrap: anywhere; line-height: 1.3; }
</style>
