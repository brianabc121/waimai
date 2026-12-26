<script setup lang="ts">
// "我的排班" on the workbench (docs/STAFF_REQUEST_DESIGN.md §6.2, §9): the
// person's shifts this week as the store sent them, and — opened — this or
// next week, theirs or the whole store's. Others on leave show only as
// "请假". A push about the rota opens the week it is about. From here the
// person also asks to swap or give away a shift, or takes an open one
// (§6.7): it goes as a request, to the colleague first.
import { computed, onMounted, ref, watch } from 'vue'
import { get, post } from '../../api'
import { intlTag, locale, t, whenText } from '../../i18n'
import { session } from '../../session'
import { dayText, leaveName, rqError, type MyRequests, type RequestPerson, type SwapInput } from '../../requests'
import { groupName, postName, rotaError, spanLabel, spanTimes, trimHours, weekFrom, type MyRota, type MyRotaShift, type RotaLeave } from '../../rota'
import SwapPick from './SwapPick.vue'
import '../rota/strings'

const props = defineProps<{ openWeek?: string | null }>()
const bid = session.branchId!
const now = ref<MyRota | null>(null)
const week = ref<MyRota | null>(null)
const open = ref(false), view = ref<'mine' | 'all'>('mine')
const error = ref('')

async function fetchWeek(day: string) {
  return get<MyRota>(`/work/rota?branch=${bid}&week=${day}&lang=${locale.value}`)
}
async function load() {
  try { now.value = await fetchWeek(''); error.value = '' } catch (e) { error.value = rotaError(e) }
}
async function show(day: string) {
  try { week.value = day === now.value?.monday ? now.value : await fetchWeek(day); open.value = true; error.value = '' } catch (e) { error.value = rotaError(e) }
}
onMounted(async () => { await load(); if (props.openWeek) void show(props.openWeek) })
watch(() => props.openWeek, d => { if (d) { void load().then(() => show(d)) } })

const weekdayName = (d: string) => new Date(d + 'T00:00:00Z').toLocaleDateString(intlTag(), { weekday: 'short', timeZone: 'UTC' })
const mineOn = (r: MyRota, d: string) => r.mine.filter(s => s.day === d)
const leaveOn = (r: MyRota, who: string, d: string) => r.leaves.find(l => l.who === who && l.first <= d && d <= l.last)
const me = computed(() => `u${session.user?.id ?? 0}`)
const leaveText = (l: RotaLeave) => leaveName(l.type_code ?? '', l.type_name ?? '') || t('ro.leave')
const shiftText = (s: MyRotaShift) => [spanLabel(s), spanTimes(s)].filter(Boolean).join(' ')
// the rest of the week from today, for the card
const ahead = computed(() => now.value ? now.value.mine.filter(s => s.day >= now.value!.today) : [])
const groupsWith = (r: MyRota) => r.groups.map(g => ({ g, people: r.people.filter(p => p.group === g.key) })).filter(x => x.people.length)
const range = (r: MyRota) => `${r.days[0].slice(5)} – ${r.days[6].slice(5)}`

// asking to swap, give away or take a shift
const swapping = ref(false), busy = ref(false), sent = ref('')
const swapAsk = ref<SwapInput>({ mode: 'swap', shift_id: 0, with_id: 0, to: 0 })
const mates = ref<RequestPerson[]>([])
async function startSwap(preset?: Partial<SwapInput>) {
  error.value = ''; sent.value = ''
  if (!mates.value.length) {
    try { mates.value = (await get<MyRequests>(`/work/requests?branch=${bid}&lang=${locale.value}`)).mates } catch (e) { error.value = rqError(e); return }
  }
  swapAsk.value = { mode: 'swap', shift_id: 0, with_id: 0, to: 0, ...preset }
  swapping.value = true
}
const canAsk = computed(() => !!swapAsk.value.shift_id && (swapAsk.value.mode !== 'swap' || !!swapAsk.value.with_id))
async function ask(input: SwapInput) {
  busy.value = true; error.value = ''
  try {
    await post('/work/requests', { branch_id: bid, kind: 'swap', swap: input })
    swapping.value = false; sent.value = t(input.mode === 'pickup' ? 'ro.sw.sent_pickup' : 'ro.sw.sent')
    const d = week.value?.monday ?? ''
    await load(); if (d) week.value = d === now.value?.monday ? now.value : await fetchWeek(d)
  } catch (e) { error.value = rqError(e) }
  busy.value = false
}
const pickup = (s: MyRotaShift) => { if (confirm(t('ro.sw.pickup_confirm', { day: dayText(s.day) }))) void ask({ mode: 'pickup', shift_id: s.id, with_id: 0, to: 0 }) }
</script>

<template>
  <div v-if="now && now.uses" class="card stack wro" data-testid="my-rota">
    <button data-help="wk-rota" class="row between wro-row" data-testid="ro-mine-open" @click="show(now.monday)">
      <b>🗓️ {{ t('ro.w.title') }}</b>
      <span class="muted small">{{ now.published ? t('ro.w.hours', { n: trimHours(now.hours) }) : t('ro.w.not_sent') }} <span class="rtl-flip">›</span></span>
    </button>
    <div v-if="now.published" class="wro-days">
      <div v-for="s in ahead.slice(0, 4)" :key="s.day + s.start" class="wro-day" :class="{ today: s.day === now.today }" data-testid="ro-mine-shift">
        <span class="small muted">{{ s.day === now.today ? t('ro.today') : weekdayName(s.day) }}</span><b>{{ shiftText(s) }}</b></div>
      <p v-if="!ahead.length" class="small muted">{{ t('ro.w.no_more') }}</p>
    </div>
    <div v-if="error" class="banner bad small">{{ error }}</div>
  </div>

  <div v-if="open && week" class="sheet-mask" @click.self="open = false">
    <div class="sheet wro-sheet" data-testid="ro-mine-sheet">
      <div class="sheet-head row between">
        <h2 class="grow">{{ t('ro.w.title') }} · {{ range(week) }}</h2>
        <button class="btn link" :aria-label="t('close')" @click="open = false">×</button>
      </div>
      <div class="sheet-body stack">
        <div class="seg">
          <button :class="{ on: week.monday === now?.monday }" data-week="this" @click="show(now!.monday)">{{ t('ro.w.this') }}</button>
          <button :class="{ on: week.monday === weekFrom(now!.monday, 1) }" data-week="next" @click="show(weekFrom(now!.monday, 1))">{{ t('ro.w.next') }}</button>
        </div>
        <div class="seg">
          <button :class="{ on: view === 'mine' }" data-view="mine" @click="view = 'mine'">{{ t('ro.w.mine') }}</button>
          <button :class="{ on: view === 'all' }" data-view="all" @click="view = 'all'">{{ t('ro.w.all') }}</button>
        </div>
        <p v-if="!week.published" class="banner small" data-testid="ro-not-sent">{{ t('ro.w.not_sent_long') }}</p>
        <template v-else>
          <div class="row between">
            <p class="small muted">{{ t('ro.w.sent_at', { at: whenText(week.published_at!) }) }}</p>
            <button data-help="wk-swap" v-if="week.swaps && !swapping" class="btn small" data-testid="ro-swap" @click="startSwap()">🔁 {{ t('ro.sw.ask') }}</button>
          </div>
          <div v-if="sent" class="banner ok small" data-testid="ro-swap-sent">{{ sent }}</div>
          <div v-if="error" class="banner bad small" data-testid="ro-swap-error">{{ error }}</div>
          <div v-if="swapping" class="wro-swap stack" data-testid="ro-swap-form">
            <SwapPick v-model="swapAsk" :mates="mates" />
            <div class="row">
              <button class="btn primary" :disabled="busy || !canAsk" data-testid="ro-swap-send" @click="ask(swapAsk)">{{ t('ro.sw.send') }}</button>
              <button class="btn" @click="swapping = false">{{ t('cancel') }}</button>
            </div>
          </div>
          <div v-if="view === 'mine'" class="stack" data-testid="ro-mine-week">
            <div v-for="d in week.days" :key="d" class="row between wro-line" :class="{ today: d === week.today }" :data-day="d">
              <span>{{ dayText(d) }}</span>
              <span class="wro-right">
                <b v-for="s in mineOn(week, d)" :key="s.start" class="wro-chip">{{ shiftText(s) }}<small v-if="s.post"> · {{ postName(s.post, week.groups) }}</small>
                  <small v-if="s.ask" class="wro-ask" data-testid="ro-asked"> · {{ t('ro.sw.asked') }}</small></b>
                <b v-if="leaveOn(week, me, d)" class="wro-leave">{{ t('ro.leave') }} · {{ leaveText(leaveOn(week, me, d)!) }}</b>
                <span v-if="!mineOn(week, d).length && !leaveOn(week, me, d)" class="muted">{{ t('ro.rest') }}</span>
              </span>
            </div>
            <div class="row between"><span class="muted">{{ t('ro.w.total') }}</span><b>{{ t('ro.n_hours', { n: trimHours(week.hours) }) }}</b></div>
          </div>
          <div v-else class="wro-all" data-testid="ro-all-week">
            <table>
              <thead><tr><th></th><th v-for="d in week.days" :key="d" :class="{ today: d === week.today }">{{ weekdayName(d) }}<br /><small>{{ d.slice(8) }}</small></th></tr></thead>
              <tbody>
                <template v-for="x in groupsWith(week)" :key="x.g.key">
                  <tr class="wro-g"><td :colspan="8">{{ groupName(x.g) }}</td></tr>
                  <tr v-for="p in x.people" :key="p.who" :class="{ me: p.who === me }" :data-name="p.name">
                    <th>{{ p.name }}</th>
                    <td v-for="d in week.days" :key="d">
                      <span v-if="leaveOn(week, p.who, d)" class="wro-leave">{{ t('ro.leave') }}</span>
                      <template v-else>
                        <span v-for="s in p.shifts.filter(y => y.day === d)" :key="s.start" class="wro-chip">{{ spanLabel(s) || spanTimes(s) }}</span>
                        <span v-if="!p.shifts.some(y => y.day === d)" class="muted">·</span>
                      </template>
                    </td>
                  </tr>
                </template>
              </tbody>
            </table>
          </div>
          <div v-if="week.open.length" class="stack" data-testid="ro-open-list">
            <b>{{ t('ro.w.open') }}</b>
            <div v-for="s in week.open" :key="s.day + s.start" class="row between wro-line" data-testid="ro-open-shift" :data-day="s.day">
              <span>{{ dayText(s.day) }} {{ shiftText(s) }} <small class="muted">{{ s.post ? postName(s.post, week.groups) : '' }}</small></span>
              <span v-if="s.ask" class="small wro-ask">{{ t('ro.sw.asked') }}</span>
              <button v-else-if="week.swaps && s.id && s.day >= week.today" class="btn small primary" :disabled="busy" data-testid="ro-pickup" @click="pickup(s)">{{ t('ro.sw.can_take') }}</button>
            </div>
            <p class="small muted">{{ t('ro.w.open_hint') }}</p>
          </div>
        </template>
      </div>
    </div>
  </div>
</template>

<style scoped>
.seg { display: flex; border: 1px solid var(--line); border-radius: 10px; overflow: hidden; padding: 0; background: #fff; }
.seg button { flex: 1; min-height: 38px; border: 0; border-radius: 0; padding: 6px 8px; background: #fff; color: var(--ink); font: inherit; cursor: pointer; }
.seg button + button { border-inline-start: 1px solid var(--line); }
.seg button.on { background: var(--brand-soft, #fff1ea); color: var(--brand); font-weight: 700; }
.wro-row { border: 0; background: none; padding: 0; font: inherit; color: inherit; text-align: start; cursor: pointer; width: 100%; }
.wro-days { display: grid; grid-template-columns: repeat(auto-fill, minmax(110px, 1fr)); gap: 6px; }
.wro-day { display: grid; gap: 2px; border: 1px solid var(--line); border-radius: 10px; padding: 6px 8px; }
.wro-day.today { border-color: var(--brand); }
.wro-sheet { max-width: 720px; }
.wro-line { padding: 6px 0; border-bottom: 1px solid var(--line); gap: 8px; }
.wro-line.today { font-weight: 600; }
.wro-right { display: flex; flex-wrap: wrap; gap: 4px; justify-content: flex-end; }
.wro-chip { display: inline-block; background: #e6f2e2; color: #2f6b2a; border-radius: 6px; padding: 1px 6px; font-size: 13px; }
.wro-leave { display: inline-block; background: #fdf0d9; color: #9a5b00; border-radius: 6px; padding: 1px 6px; font-size: 13px; }
.wro-all { overflow-x: auto; }
.wro-all table { border-collapse: collapse; min-width: 560px; width: 100%; font-size: 13px; }
.wro-all th, .wro-all td { border-bottom: 1px solid var(--line); padding: 4px; text-align: center; vertical-align: top; }
.wro-all tbody th { text-align: start; white-space: nowrap; font-weight: 500; }
.wro-all thead th.today { color: var(--brand); }
.wro-all tr.me th { color: var(--brand); font-weight: 700; }
.wro-all td .wro-chip { display: block; margin-bottom: 2px; }
.wro-g td { background: #fbf4ea; text-align: start; font-weight: 600; color: #5b4636; }
.wro-swap { border: 1px solid var(--line); border-radius: 12px; padding: 10px; background: #fffaf3; }
.wro-ask { color: #9a5b00; font-weight: 600; }
</style>
