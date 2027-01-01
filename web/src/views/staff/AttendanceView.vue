<script setup lang="ts">
// Attendance: who clocked on and off, by day and by month. A manager can
// correct, add or void a shift; a reason is required and the times as first
// recorded are kept.
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useEvery } from '../../live'
import { ApiError, get, patch, post } from '../../api'
import { pick, t } from '../../i18n'
import { session } from '../../session'
import { useRoute } from 'vue-router'
import type { Post } from '../../types'
import ExportLink from './ExportLink.vue'
import StaffTabs from './StaffTabs.vue'
import { addDays, addMonths, clock, dayOf, fromInput, hm, hoursInto, metres, monthEnd, monthStart, toInput, weekday } from './time'
import '../work/strings'
import './strings'
import { workShifts, type WorkShiftSpan } from '../../workShifts'
import { leaveName } from '../../requests'
import '../request/strings'
import '../rota/strings'
import { featureOn } from '../../features'

interface Shift {
  id: number; user_id: number; day: string; started_at: string; ended_at: string | null; minutes: number
  start_source: string; end_reason: string; start_distance_m: number | null; end_distance_m: number | null
  orig_started_at: string | null; orig_ended_at: string | null; edited: boolean; edited_by: string; edit_reason: string
  voided: boolean; last_action_at: string | null; work_shifts?: WorkShiftSpan[] | null
}
interface Person { id: number; display_name: string; username: string; role: string; active: boolean; gone: boolean; posts: Post[] }
// an approved leave in the time looked at (docs/STAFF_REQUEST_DESIGN.md §6.5)
interface Leave { request_id: number; user_id: number; type_code: string; type_name: string; starts_at: string; ends_at: string }
// a shift of the rota as sent, marked against the clockings (§6.9): start
// and end are minutes from the day's midnight; late and early in minutes
interface Plan { user_id: number; day: string; start: number; end: number; label: string; late: number; early: number; absent: boolean; leave: boolean }
interface Attendance { timezone: string; now: string; away_meters: number; staff: Person[]; shifts: Shift[]; leaves?: Leave[]; plans?: Plan[]; grace?: number }

const bid = session.branchId!
const tz = ref('Asia/Manila')
const mode = ref<'day' | 'month'>('day')
// ?day=YYYY-MM-DD opens on that day (from the rota, a request)
const asked = String(useRoute().query.day ?? '')
const day = ref(/^\d{4}-\d{2}-\d{2}$/.test(asked) ? asked : '')
const data = ref<Attendance | null>(null)
const error = ref('')
const notice = ref('')
const today = computed(() => dayOf(Date.now(), tz.value))

const range = computed(() => !day.value ? ['', ''] : mode.value === 'day' ? [day.value, day.value] : [monthStart(day.value), monthEnd(day.value)])
// guessed: the day was taken as today before the store's time zone was
// known; that zone's today replaces it (review 58fcf7d M15: the page opened on
// the wrong day). Only the last read counts.
let guessed = '', seq = 0
async function load() {
  // the watch below reads the day set here
  if (!day.value) { day.value = guessed = today.value; return }
  const [from, to] = range.value
  const mine = ++seq
  try {
    const d = await get<Attendance>(`/merchant/branches/${bid}/attendance?from=${from}&to=${to}`)
    if (mine !== seq) return
    if (d.timezone !== tz.value) {
      tz.value = d.timezone
      // still the guessed day (not one picked meanwhile): the watch reads the store's today
      if (guessed && day.value === guessed && day.value !== today.value) { guessed = ''; day.value = today.value; return }
    }
    guessed = ''
    data.value = d; error.value = ''
  } catch (e) { if (mine === seq) error.value = (e as Error).message }
}
watch([mode, day], load)
onMounted(load)
// People at work keep counting: refresh every minute.
useEvery(60000, load)

const step = (n: number) => { day.value = mode.value === 'day' ? addDays(day.value, n) : addMonths(day.value, n) }
const wd = (d: string) => t('weekday.' + weekday(d))
const title = computed(() => mode.value === 'day' ? `${day.value} ${wd(day.value)}` : day.value.slice(0, 7))

const awayM = computed(() => data.value?.away_meters ?? 200)
const forgot = (s: Shift) => !s.voided && !s.edited && s.end_reason === 'auto'
const away = (s: Shift) => !s.voided && !s.edited && s.start_distance_m !== null && s.start_distance_m > awayM.value
const todo = (s: Shift) => forgot(s) || away(s)
const live = (list: Shift[]) => list.filter(s => !s.voided)
const minutes = (list: Shift[]) => live(list).reduce((n, s) => n + s.minutes, 0)
// With work shifts on (docs/SHIFT_DESIGN.md §7) a record says which shifts
// it was in, and the page can be narrowed to the people of one shift.
const wsFilter = ref('')
const wsNames = computed(() => {
  const names: string[] = []
  if (!featureOn('work_shifts')) return names
  for (const x of workShifts.value?.current?.shifts ?? []) names.push(x.name)
  for (const s of data.value?.shifts ?? []) for (const x of s.work_shifts ?? []) if (!names.includes(x.name)) names.push(x.name)
  return names
})
// The shift filter is the day view's: the month (which shows no such choice)
// counts every shift, and the day's numbers on top count the same shifts as
// the rows under them (review 5b80f72 F03-5).
const filtering = computed(() => mode.value === 'day' && !!wsFilter.value)
const inFilter = (s: Shift) => !filtering.value || (s.work_shifts ?? []).some(x => x.name === wsFilter.value)
const byUser = computed(() => {
  const m = new Map<number, Shift[]>()
  for (const s of (data.value?.shifts ?? []).filter(inFilter)) (m.get(s.user_id) ?? m.set(s.user_id, []).get(s.user_id)!).push(s)
  return m
})
const postName = (p: Post) => p.kind === 'station' ? pick(p.station_name ?? '', p.station_name_en ?? '') : p.kind === 'packing' ? t('wk.packing') : p.kind === 'custom' ? p.custom_name ?? ''
  : p.kind === 'warehouse' || p.kind === 'pickup_point' ? t('jy.post.' + p.kind) : t('rider')
const postsText = (p: Person) => p.posts.length ? p.posts.map(postName).join(' · ') : p.role !== 'staff' ? t('role.' + p.role) : t('st.no_posts')
const colors = ['#d9480f', '#1d4ed8', '#18794e', '#7c3aed', '#b45309', '#0e7490', '#be185d']

// ---- by day ----
const rows = computed(() => {
  const all = (data.value?.staff ?? []).map(p => ({ p, shifts: byUser.value.get(p.id) ?? [] }))
  if (filtering.value) return all.filter(r => r.shifts.length)
  return [...all.filter(r => r.shifts.length), ...all.filter(r => !r.shifts.length && r.p.active && !r.p.gone)]
})
const worked = computed(() => rows.value.filter(r => live(r.shifts).length))
const absent = computed(() => rows.value.filter(r => !live(r.shifts).length && !leaveOn(r.p.id, day.value)).map(r => r.p.display_name))
const onNow = computed(() => allShifts.value.filter(s => !s.voided && !s.ended_at).length)
const activeCount = computed(() => (data.value?.staff ?? []).filter(p => p.active && !p.gone).length)
const allShifts = computed(() => (data.value?.shifts ?? []).filter(inFilter))
const nowH = computed(() => day.value === today.value && data.value ? hoursInto(data.value.now, day.value, tz.value) : null)
const pct = (h: number) => Math.max(0, Math.min(100, h / 24 * 100))
function bar(s: Shift) {
  const a = hoursInto(s.started_at, day.value, tz.value), b = hoursInto(s.ended_at ?? data.value!.now, day.value, tz.value)
  return { left: pct(a) + '%', width: Math.max(0.6, pct(b) - pct(a)) + '%' }
}
// A time on another calendar day than the one shown says so.
function at(iso: string, base: string) {
  const d = dayOf(iso, tz.value)
  return (d > base ? t('att.next_day') + ' ' : d < base ? t('att.prev_day') + ' ' : '') + clock(iso, tz.value)
}
const where = (s: Shift) => s.start_distance_m === null ? t('att.no_pos') : s.start_distance_m > awayM.value ? t('att.away', { d: metres(s.start_distance_m) }) : t('att.in_store')

// ---- against the rota (§6.9) ----
const plansOf = (id: number, d: string) => (data.value?.plans ?? []).filter(x => x.user_id === id && x.day === d && !x.leave)
const planText = (x: Plan) => `${x.label ? x.label + ' ' : ''}${clock2(x.start)}–${clock2(x.end)}`
const clock2 = (m: number) => `${String(Math.floor(m % 1440 / 60)).padStart(2, '0')}:${String(m % 60).padStart(2, '0')}`
const marked = (x: Plan) => x.absent || x.late > 0 || x.early > 0
const dayPlans = computed(() => (data.value?.plans ?? []).filter(x => x.day === day.value && !x.leave))
const tally = (list: Plan[]) => ({ late: list.filter(x => x.late > 0).length, early: list.filter(x => x.early > 0).length, absent: list.filter(x => x.absent).length })
const dayTally = computed(() => tally(dayPlans.value))

// ---- by month ----
const days = computed(() => { const out: string[] = []; for (let d = monthStart(day.value); d <= monthEnd(day.value); d = addDays(d, 1)) out.push(d); return out })
// the leave a person is on during a store day, if any
function leaveOn(id: number, d: string): Leave | undefined {
  const a = Date.parse(fromInput(d + 'T00:00', tz.value)!), b = Date.parse(fromInput(addDays(d, 1) + 'T00:00', tz.value)!)
  return data.value?.leaves?.find(l => l.user_id === id && Date.parse(l.starts_at) < b && Date.parse(l.ends_at) > a)
}
const leaveText = (l: Leave) => `${t('rq.att.leave')} · ${leaveName(l.type_code, l.type_name)}`
function cell(p: Person, d: string) {
  const list = live((byUser.value.get(p.id) ?? []).filter(s => s.day === d))
  if (!list.length) return leaveOn(p.id, d) ? { text: t('rq.att.leave_short'), cls: 'leave' }
    : plansOf(p.id, d).some(x => x.absent) ? { text: t('ro.att.absent_short'), cls: 'absent' } : { text: '', cls: 'none' }
  const h = Math.round(minutes(list) / 6) / 10
  return { text: String(h), cls: list.some(todo) ? 'todo' : list.some(s => s.edited) ? 'edited' : h > 10 ? 'long' : 'ok', late: plansOf(p.id, d).some(x => x.late > 0 || x.early > 0) }
}
const hasPlans = computed(() => (data.value?.plans ?? []).length > 0)
const monthRows = computed(() => (data.value?.staff ?? []).filter(p => (p.active && !p.gone) || byUser.value.has(p.id)).map(p => {
  const list = live(byUser.value.get(p.id) ?? [])
  return { p, days: new Set(list.map(s => s.day)).size, hours: (minutes(list) / 60).toFixed(1), marks: tally((data.value?.plans ?? []).filter(x => x.user_id === p.id && !x.leave)) }
}))
function openDay(d: string) { day.value = d; mode.value = 'day' }

// ---- correct, add, void ----
const f = reactive({ open: false, shift: null as Shift | null, user: 0, start: '', end: '', reason: '', error: '', busy: false })
function edit(s: Shift) {
  Object.assign(f, { open: true, shift: s, user: s.user_id, start: toInput(s.started_at, tz.value), end: s.ended_at ? toInput(s.ended_at, tz.value) : '', reason: '', error: '' })
  notice.value = ''
}
function add(p: Person | null) {
  Object.assign(f, { open: true, shift: null, user: p?.id ?? 0, start: `${day.value}T09:00`, end: `${day.value}T18:00`, reason: '', error: '' })
  notice.value = ''
}
const person = (id: number) => data.value?.staff.find(p => p.id === id)
const span = computed(() => {
  const a = fromInput(f.start, tz.value), b = f.end ? fromInput(f.end, tz.value) : null
  return a && b ? (Date.parse(b) - Date.parse(a)) / 60000 : null
})
const errText = (e: unknown) => {
  const code = e instanceof ApiError ? e.code : ''
  if (code === 'VALIDATION') return t('att.e.times')
  const k = 'att.e.' + code
  return t(k) !== k ? t(k) : (e as Error).message
}
async function send(fn: () => Promise<unknown>) {
  if (!f.reason.trim()) { f.error = t('att.e.reason'); return }
  f.error = ''; f.busy = true
  try { await fn(); f.open = false; notice.value = t('att.saved'); await load() } catch (e) { f.error = errText(e) }
  f.busy = false
}
function save() {
  const body: Record<string, unknown> = { reason: f.reason, started_at: fromInput(f.start, tz.value) }
  if (f.end) body.ended_at = fromInput(f.end, tz.value)
  return send(() => f.shift ? patch(`/merchant/branches/${bid}/attendance/${f.shift.id}`, body)
    : post(`/merchant/branches/${bid}/attendance`, { ...body, user_id: f.user }))
}
function voidShift() {
  if (!f.reason.trim()) { f.error = t('att.e.reason'); return }
  if (confirm(t('att.f.void_confirm'))) void send(() => patch(`/merchant/branches/${bid}/attendance/${f.shift!.id}`, { void: true, reason: f.reason }))
}
</script>

<template>
  <div class="ox warm"><div class="page att">
    <StaffTabs />
    <div class="row wrap" style="margin-bottom:14px">
      <span class="datepick"><button data-act="prev" @click="step(-1)"><span class="rtl-flip">‹</span></button><b data-testid="att-title">{{ title }}</b><button data-act="next" @click="step(1)"><span class="rtl-flip">›</span></button></span>
      <button class="btn" @click="day = today">{{ t('att.today') }}</button>
      <span class="pills"><button :class="{ on: mode === 'day' }" data-mode="day" @click="mode = 'day'">{{ t('att.by_day') }}</button>
        <button :class="{ on: mode === 'month' }" data-mode="month" @click="mode = 'month'">{{ t('att.by_month') }}</button></span>
      <label v-if="wsNames.length && mode === 'day'" class="wsfilter"><span class="muted small">{{ t('wc.filter') }}</span>
        <select v-model="wsFilter" data-testid="att-ws-filter"><option value="">{{ t('ws.all') }}</option><option v-for="n in wsNames" :key="n" :value="n">{{ n }}</option></select></label>
      <span class="grow"></span>
      <ExportLink list="attendance" :from="range[0]" :to="range[1]" />
      <button class="btn" data-testid="att-add" @click="add(null)">＋ {{ t('att.add') }}</button>
    </div>
    <div v-if="error" class="banner bad" style="margin-bottom:12px">{{ error }}</div>
    <div v-if="notice" class="banner ok" style="margin-bottom:12px" data-testid="att-notice">{{ notice }}</div>

    <template v-if="data && mode === 'day'">
      <div class="kpis">
        <div class="kpi" data-kpi="worked"><div class="l">{{ t('att.k.worked') }}</div><div class="v">{{ worked.length }}<small>{{ t('att.k.worked_of', { n: activeCount }) }}</small></div>
          <div class="d">{{ absent.length ? t('att.k.absent', { names: absent.slice(0, 4).join('、') + (absent.length > 4 ? '…' : '') }) : t('att.k.all_in') }}</div></div>
        <div class="kpi" data-kpi="on"><div class="l">{{ t('att.k.on_now') }}</div><div class="v">{{ onNow }}<small>{{ t('att.k.people') }}</small></div></div>
        <div class="kpi" data-kpi="hours"><div class="l">{{ t('att.k.hours') }}</div><div class="v">{{ (minutes(allShifts) / 60).toFixed(1) }}<small>{{ t('att.k.hours_unit') }}</small></div>
          <div v-if="onNow" class="d">{{ t('att.k.still') }}</div></div>
        <div class="kpi" :class="{ warn: allShifts.some(todo) }" data-kpi="todo"><div class="l">{{ t('att.k.todo') }}</div><div class="v">{{ allShifts.filter(todo).length }}<small>{{ t('att.k.items') }}</small></div>
          <div class="d">{{ allShifts.some(todo) ? t('att.k.todo_detail', { a: allShifts.filter(forgot).length, b: allShifts.filter(away).length }) : t('att.k.todo_none') }}</div></div>
        <div v-if="dayPlans.length" class="kpi" :class="{ warn: dayPlans.some(marked) }" data-kpi="rota"><div class="l">{{ t('ro.att.k') }}</div>
          <div class="v">{{ dayPlans.filter(marked).length }}<small>{{ t('ro.att.k_of', { n: dayPlans.length }) }}</small></div>
          <div class="d">{{ t('ro.att.k_detail', { a: dayTally.late, b: dayTally.early, c: dayTally.absent, g: data.grace ?? 5 }) }}</div></div>
      </div>

      <div class="card" style="padding:0;overflow-x:auto">
        <table class="data atttable">
          <thead><tr><th>{{ t('att.col.staff') }}</th><th>{{ t('att.col.on') }}</th><th>{{ t('att.col.off') }}</th><th class="num">{{ t('att.col.hours') }}</th>
            <th style="min-width:240px"><div class="axis"><span>0</span><span>6</span><span>12</span><span>18</span><span>24</span></div></th>
            <th>{{ t('att.col.where') }}</th><th>{{ t('att.col.status') }}</th><th></th></tr></thead>
          <tbody>
            <tr v-for="r in rows" :key="r.p.id" :data-att="r.p.username" :class="{ off: !r.shifts.length }">
              <td><span class="av" :style="{ background: colors[r.p.id % colors.length] }">{{ r.p.display_name.slice(0, 1) }}</span>
                <span class="who"><b>{{ r.p.display_name }}</b><span class="sub">{{ postsText(r.p) }}</span>
                  <span v-for="x in plansOf(r.p.id, day)" :key="x.start" class="sub" data-testid="att-plan">{{ t('ro.att.plan', { t: planText(x) }) }}</span></span></td>
              <template v-if="r.shifts.length">
                <td><div v-for="s in r.shifts" :key="s.id" class="ln" :class="{ void: s.voided }" data-col="on">{{ at(s.started_at, day) }}</div></td>
                <td><div v-for="s in r.shifts" :key="s.id" class="ln" :class="{ void: s.voided }" data-col="off">
                  <span v-if="!s.ended_at" class="tag ok">{{ t('att.at_work') }}</span><template v-else>{{ at(s.ended_at, day) }}</template></div></td>
                <td class="num" data-col="hours"><b :class="{ warnt: r.shifts.some(forgot) }">{{ hm(minutes(r.shifts)) }}</b>
                  <div v-if="live(r.shifts).length > 1" class="sub">{{ t('att.segments', { n: live(r.shifts).length }) }}</div></td>
                <td><div class="tl"><i v-for="s in live(r.shifts)" :key="s.id" :class="{ now: !s.ended_at, auto: forgot(s) }" :style="bar(s)"></i>
                  <b v-if="nowH !== null" :style="{ left: pct(nowH) + '%' }"></b></div></td>
                <td><div v-for="s in r.shifts" :key="s.id" class="ln" :class="{ warnt: away(s), void: s.voided }">{{ where(s) }}</div></td>
                <td data-col="status"><div v-for="s in r.shifts" :key="s.id" class="ln">
                  <span v-if="s.voided" class="tag">{{ t('att.voided') }}</span>
                  <template v-else>
                    <span v-if="forgot(s)" class="tag warn">{{ t('att.forgot') }}</span>
                    <span v-if="away(s)" class="tag warn">{{ t('att.away_flag') }}</span>
                    <span v-if="!todo(s) && !s.edited" class="okt">{{ t('att.ok') }}</span>
                    <span v-if="s.edited" class="tag info" :title="s.edit_reason">{{ s.start_source === 'manager' ? t('att.by_manager') : t('att.edited') }}</span>
                    <span v-if="s.start_source === 'auto'" class="sub"> {{ t('att.auto_start') }}</span>
                    <span v-if="s.end_reason === 'logout'" class="sub"> {{ t('att.logout') }}</span>
                    <span v-if="forgot(s) && s.last_action_at" class="sub"> {{ t('att.last_action', { t: at(s.last_action_at, day) }) }}</span>
                    <span v-for="x in s.work_shifts ?? []" :key="x.day + x.shift_id" class="wstag" data-testid="att-ws" :style="{ borderColor: x.color, color: x.color }">{{ x.name }} {{ hm(x.minutes) }}</span>
                  </template></div>
                  <span v-if="leaveOn(r.p.id, day)" class="tag warn" data-testid="att-leave-work">{{ t('rq.att.leave_work') }}</span>
                  <template v-for="x in plansOf(r.p.id, day)" :key="'m' + x.start">
                    <span v-if="x.late" class="tag warn" data-testid="att-late">{{ t('ro.att.late', { n: x.late }) }}</span>
                    <span v-if="x.early" class="tag warn" data-testid="att-early">{{ t('ro.att.early', { n: x.early }) }}</span>
                    <span v-if="x.absent" class="tag bad" data-testid="att-absent">{{ t('ro.att.absent_of', { t: planText(x) }) }}</span></template></td>
                <td class="right"><div v-for="s in r.shifts" :key="s.id" class="ln"><button v-if="!s.voided" class="btn small" :class="{ primary: todo(s) }" data-act="edit" @click="edit(s)">{{ t('att.edit') }}</button></div></td>
              </template>
              <template v-else>
                <td class="muted">{{ leaveOn(r.p.id, day) ? '—' : t('att.no_record') }}</td><td class="muted">—</td><td class="num muted">—</td>
                <td><div class="tl"><b v-if="nowH !== null" :style="{ left: pct(nowH) + '%' }"></b></div></td>
                <td class="muted">—</td>
                <td v-if="leaveOn(r.p.id, day)" data-testid="att-leave"><span class="tag info">{{ leaveText(leaveOn(r.p.id, day)!) }}</span></td>
                <td v-else-if="plansOf(r.p.id, day).some(x => x.absent)"><span class="tag bad" data-testid="att-absent">{{ t('ro.att.absent') }}</span></td>
                <td v-else class="muted">{{ plansOf(r.p.id, day).length ? t('ro.att.not_yet') : t('att.none_today') }}</td>
                <td class="right"><button class="btn small" data-act="fill" @click="add(r.p)">{{ t('att.fill') }}</button></td>
              </template>
            </tr>
          </tbody>
        </table>
      </div>
      <div class="legend"><span><i style="background:#7fb89b"></i>{{ t('att.legend.shift') }}</span><span><i class="hatch"></i>{{ t('att.legend.auto') }}</span>
        <span v-if="nowH !== null">{{ t('att.legend.now') }} {{ clock(data.now, tz) }}</span><span>{{ t('att.tz', { tz }) }}</span></div>
    </template>

    <template v-if="data && mode === 'month'">
      <div class="card" style="padding:0;overflow-x:auto">
        <table class="month" data-testid="att-month">
          <thead><tr><th class="name">{{ t('att.col.staff') }}</th>
            <th v-for="d in days" :key="d" :class="{ we: weekday(d) === 0 || weekday(d) === 6 }">{{ +d.slice(8) }}</th>
            <th class="sum">{{ t('att.m.days') }}</th><th class="sum">{{ t('att.m.hours') }}</th>
            <template v-if="hasPlans"><th class="sum">{{ t('ro.att.m_late') }}</th><th class="sum">{{ t('ro.att.m_early') }}</th><th class="sum">{{ t('ro.att.m_absent') }}</th></template></tr></thead>
          <tbody>
            <tr v-for="r in monthRows" :key="r.p.id" :data-att="r.p.username">
              <td class="name">{{ r.p.display_name }}</td>
              <td v-for="d in days" :key="d" :class="[cell(r.p, d).cls, { mk: cell(r.p, d).late }]" :data-day="d" @click="openDay(d)">{{ cell(r.p, d).text }}</td>
              <td class="sum" data-col="days">{{ r.days }}</td><td class="sum" data-col="hours">{{ r.hours }}</td>
              <template v-if="hasPlans"><td class="sum" :class="{ warnt: r.marks.late }" data-col="late">{{ r.marks.late }}</td>
                <td class="sum" :class="{ warnt: r.marks.early }" data-col="early">{{ r.marks.early }}</td>
                <td class="sum" :class="{ badt: r.marks.absent }" data-col="absent">{{ r.marks.absent }}</td></template>
            </tr>
          </tbody>
        </table>
      </div>
      <div class="legend"><span><i style="background:#e6f6ed"></i>{{ t('att.m.legend.cell') }}</span><span><i style="background:#c9ecd8"></i>{{ t('att.m.legend.long') }}</span>
        <span><i style="background:var(--warn-soft)"></i>{{ t('att.m.legend.todo') }}</span><span><i style="background:var(--info-soft)"></i>{{ t('att.m.legend.edited') }}</span>
        <template v-if="hasPlans"><span><i class="mkdot"></i>{{ t('ro.att.legend_late') }}</span><span><i style="background:#fde2e1"></i>{{ t('ro.att.legend_absent') }}</span></template></div>
    </template>

    <template v-if="f.open">
      <div class="drawer-mask" @click="f.open = false"></div>
      <form class="drawer" data-testid="att-form" @submit.prevent="save">
        <div class="row between"><h2 style="font-size:18px">{{ f.shift ? t('att.f.edit_title', { name: person(f.user)?.display_name ?? '' }) : t('att.f.add_title') }}</h2>
          <button type="button" class="btn link" @click="f.open = false">✕</button></div>
        <div v-if="f.error" class="banner bad" data-testid="att-error">{{ f.error }}</div>
        <label v-if="!f.shift" class="field"><span>{{ t('att.f.who') }}</span>
          <select v-model.number="f.user" name="user" required>
            <option :value="0" disabled>{{ t('att.f.pick') }}</option>
            <option v-for="p in data?.staff.filter(x => !x.gone)" :key="p.id" :value="p.id">{{ p.display_name }}</option>
          </select></label>
        <div v-if="f.shift" class="old">
          <b>{{ f.shift.edited && f.shift.start_source !== 'manager' ? t('att.f.original') : t('att.f.current') }}</b>
          <span>{{ t('att.col.on') }} {{ at(f.shift.orig_started_at ?? f.shift.started_at, f.shift.day) }}
            <template v-if="f.shift.start_source === 'auto'"> · {{ t('att.auto_start') }}</template>
            <template v-if="f.shift.start_distance_m !== null"> · {{ where(f.shift) }}</template></span>
          <span v-if="f.shift.edited ? f.shift.orig_ended_at : f.shift.ended_at">{{ t('att.col.off') }} {{ at((f.shift.edited ? f.shift.orig_ended_at : f.shift.ended_at)!, f.shift.day) }}
            <template v-if="f.shift.end_reason === 'auto'"> · <span class="warnt">{{ t('att.auto_end') }}</span></template></span>
          <span v-else class="muted">{{ t('att.f.end_open') }}</span>
          <span v-if="f.shift.last_action_at" class="muted">{{ t('att.last_action', { t: at(f.shift.last_action_at, f.shift.day) }) }}</span>
          <span v-if="f.shift.edited" class="muted">{{ t('att.f.reason_was', { who: f.shift.edited_by, why: f.shift.edit_reason }) }}</span>
        </div>
        <div class="two">
          <label class="field"><span>{{ t('att.f.start') }}</span><input v-model="f.start" name="start" type="datetime-local" required /></label>
          <label class="field"><span>{{ t('att.f.end') }}</span><input v-model="f.end" name="end" type="datetime-local" :required="!f.shift || !!f.shift.ended_at" /></label>
        </div>
        <div v-if="span !== null && span > 0" class="banner info" data-testid="att-result">{{ f.shift && f.shift.ended_at ? t('att.f.result', { a: hm(span), b: hm(f.shift.minutes) }) : t('att.f.result_new', { a: hm(span) }) }}</div>
        <label class="field"><span>{{ t('att.f.reason') }}</span><textarea v-model="f.reason" name="reason" rows="3"></textarea></label>
        <div class="muted small">{{ t('att.tz', { tz }) }}</div>
        <div class="foot">
          <button v-if="f.shift" type="button" class="btn link" style="color:var(--bad)" :disabled="f.busy" data-testid="att-void" @click="voidShift">{{ t('att.f.void') }}</button>
          <span class="grow"></span>
          <button type="button" class="btn" @click="f.open = false">{{ t('cancel') }}</button>
          <button class="btn primary" :disabled="f.busy" data-testid="att-save">{{ t('att.f.save') }}</button>
        </div>
      </form>
    </template>
  </div>
  </div>
</template>

<style scoped>
.wstag { display: inline-block; border: 1px solid; border-radius: 5px; padding: 0 6px; font-size: 12px; margin-inline-start: 6px; white-space: nowrap; background: #fff; }
.datepick { display: inline-flex; align-items: center; background: #fff; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; }
.datepick b { padding: 7px 12px; border-inline-start: 1px solid var(--line); border-inline-end: 1px solid var(--line); min-width: 128px; text-align: center; }
.datepick button { border: 0; background: none; padding: 7px 12px; cursor: pointer; font-size: 15px; }
.pills { display: inline-flex; background: #eceef0; border-radius: 8px; padding: 3px; }
.pills button { border: 0; background: none; padding: 5px 13px; border-radius: 6px; font-weight: 600; font-size: 13px; color: var(--muted); cursor: pointer; }
.pills button.on { background: #fff; box-shadow: 0 1px 2px rgba(0,0,0,.12); color: var(--brand-dark); }
.kpis { display: grid; grid-template-columns: repeat(auto-fit, minmax(210px, 1fr)); gap: 12px; margin-bottom: 14px; }
.kpi { background: #fff; border: 1px solid var(--line); border-radius: 12px; padding: 12px 14px; }
.kpi .l, .kpi .d { font-size: 12.5px; color: var(--muted); } .kpi .v { font-size: 24px; font-weight: 700; font-variant-numeric: tabular-nums; }
.kpi .v small { font-size: 13px; font-weight: 500; color: var(--muted); margin-inline-start: 4px; }
.kpi.warn { border-color: #f0d9a8; background: #fffaf0; } .kpi.warn .v { color: var(--warn); }
.atttable td { white-space: nowrap; vertical-align: top; } .atttable tr.off td { color: var(--muted); vertical-align: middle; }
.atttable th.num, .atttable td.num { text-align: end; font-variant-numeric: tabular-nums; }
.av { width: 32px; height: 32px; border-radius: 50%; display: inline-flex; align-items: center; justify-content: center; color: #fff; font-weight: 700; margin-inline-end: 10px; vertical-align: top; }
.who { display: inline-grid; } .sub { font-size: 12px; color: var(--muted); font-weight: 400; }
.ln { min-height: 26px; display: flex; align-items: center; gap: 4px; font-variant-numeric: tabular-nums; } .ln.void { text-decoration: line-through; color: var(--muted); }
td.right .ln { justify-content: flex-end; }
.warnt { color: var(--warn); font-weight: 600; } .okt { color: var(--ok); font-weight: 600; }
.axis { display: flex; justify-content: space-between; font-size: 11px; font-weight: 400; }
.tl { position: relative; height: 16px; background: #f1f2f4; border-radius: 4px; margin-top: 5px; }
.tl i { position: absolute; top: 0; bottom: 0; border-radius: 4px; background: #7fb89b; } .tl i.now { background: var(--ok); }
.tl i.auto, .legend i.hatch { background: repeating-linear-gradient(45deg, #e9b9b3, #e9b9b3 4px, #f6dcd9 4px, #f6dcd9 8px); }
.tl b { position: absolute; top: -3px; bottom: -3px; width: 2px; background: var(--ink); }
.legend { display: flex; gap: 16px; flex-wrap: wrap; font-size: 12.5px; color: var(--muted); margin-top: 10px; }
.legend i { display: inline-block; width: 12px; height: 12px; border-radius: 3px; margin-inline-end: 5px; vertical-align: -1px; }
table.month { border-collapse: collapse; background: #fff; width: 100%; font-size: 12px; }
table.month th { background: #fafafa; color: var(--muted); font-weight: 600; padding: 6px 2px; border-bottom: 1px solid var(--line); text-align: center; min-width: 30px; }
table.month th.we { color: var(--brand-dark); } table.month th.name, table.month td.name { text-align: start; padding: 0 10px; white-space: nowrap; }
table.month td { border-bottom: 1px solid var(--line); border-inline-start: 1px solid #f1f2f4; text-align: center; height: 34px; font-variant-numeric: tabular-nums; cursor: pointer; }
table.month td.name { font-size: 13.5px; font-weight: 600; border-inline-start: 0; cursor: default; }
table.month .sum { font-weight: 700; padding: 0 8px; background: #fafafa; cursor: default; white-space: nowrap; }
table.month td.ok { background: #e6f6ed; color: #14603f; } table.month td.long { background: #c9ecd8; color: #0f4e33; }
table.month td.absent { background: #fde2e1; color: var(--bad); font-weight: 700; }
table.month td.mk { box-shadow: inset 0 -3px 0 var(--warn); }
.legend i.mkdot { background: #fff; box-shadow: inset 0 -3px 0 var(--warn); border: 1px solid var(--line); }
.badt { color: var(--bad); font-weight: 600; }
table.month td.leave { background: #ede7fb; color: #5b3fb0; font-size: 11px; }
table.month td.todo { background: var(--warn-soft); color: var(--warn); font-weight: 700; } table.month td.edited { background: var(--info-soft); color: var(--info); }
.drawer-mask { position: fixed; inset: 0; background: rgba(0,0,0,.35); z-index: 40; }
.drawer { position: fixed; top: 0; inset-inline-end: 0; bottom: 0; width: min(440px, 100vw); background: #fff; z-index: 41; box-shadow: -8px 0 24px rgba(0,0,0,.15);
  padding: 18px 20px; display: flex; flex-direction: column; gap: 12px; overflow-y: auto; }
.drawer .old { background: #f6f6f4; border-radius: 10px; padding: 10px 12px; font-size: 13px; display: grid; gap: 3px; }
.drawer textarea { font: inherit; width: 100%; border: 1px solid var(--line); border-radius: 8px; padding: 7px 10px; resize: vertical; }
.two { display: grid; gap: 10px; } .two .field { margin-bottom: 0; }
.foot { margin-top: auto; display: flex; gap: 8px; align-items: center; padding-top: 6px; }
</style>
