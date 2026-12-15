<script setup lang="ts">
// The leave form (docs/STAFF_REQUEST_DESIGN.md §9, effect picture 03): the
// kind with what is left, a whole day / half a day / some hours, the days,
// and — for the person's own — what the server says about it as they type
// (how many days count, what is left after, notice, days without leave).
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { t, whenText } from '../../i18n'
import { amountText, dayText, leaveName, rqError, type LeaveAsk, type LeaveBalance, type RequestLeave, type RequestPerson } from '../../requests'
import { spanLabel, spanTimes } from '../../rota'
import './strings'
import '../rota/strings'

const props = defineProps<{
  balances: LeaveBalance[]; mates: RequestPerson[]; today: string
  // the person's own form asks the server as it changes; a manager writing one down does not
  preview?: (ask: LeaveAsk) => Promise<RequestLeave>
}>()
const ask = defineModel<LeaveAsk>({ required: true })
const trim = (n: number) => String(Math.round(n * 100) / 100)
// sick leave is often written down after the day: the server takes up to 60 days back
const earliest = computed(() => {
  if (!props.today) return ''
  const d = new Date(props.today + 'T00:00:00Z'); d.setUTCDate(d.getUTCDate() - 60)
  return d.toISOString().slice(0, 10)
})

const types = computed(() => props.balances.filter(b => b.type.active))
const typ = computed(() => types.value.find(b => b.type.id === ask.value.type_id))
const hoursOk = computed(() => !!typ.value && (typ.value.type.unit === 'hour' || typ.value.type.hours_ok))
const sub = (b: LeaveBalance) => b.left !== null ? t('rq.f.left', { n: amountText(b.left, b.type.unit) })
  : b.type.each_max !== null ? t('rq.f.each_max', { n: amountText(b.type.each_max, b.type.unit) }) : t(b.type.paid ? 'rq.f.no_limit' : 'rq.f.unpaid')
function pick(b: LeaveBalance) {
  ask.value = { ...ask.value, type_id: b.type.id, unit: ask.value.unit === 'hour' && !(b.type.unit === 'hour' || b.type.hours_ok) ? 'day' : ask.value.unit }
}
function unit(u: LeaveAsk['unit']) {
  ask.value = { ...ask.value, unit: u, to: u === 'day' ? (ask.value.to < ask.value.from ? ask.value.from : ask.value.to) : ask.value.from,
    half: u === 'half' ? ask.value.half || 'am' : '', start: u === 'hour' ? ask.value.start || '14:00' : '', end: u === 'hour' ? ask.value.end || '16:00' : '' }
}
watch(() => ask.value.from, f => { if (ask.value.unit !== 'day' || ask.value.to < f) ask.value = { ...ask.value, to: f } })

// what the server says, a moment after the last change
const seen = ref<RequestLeave | null>(null), problem = ref('')
let timer = 0
// only the answer to the last change is shown: a slow one for an earlier
// date is left (review 5b80f72 F09b-12)
let asked = 0
watch(ask, a => {
  clearTimeout(timer)
  const n = ++asked
  if (!props.preview || !a.type_id || !a.from) { seen.value = null; return }
  timer = window.setTimeout(async () => {
    try {
      const x = await props.preview!(a)
      if (n === asked) { seen.value = x; problem.value = '' }
    } catch (e) { if (n === asked) { seen.value = null; problem.value = rqError(e) } }
  }, 300)
}, { deep: true, immediate: true })
onBeforeUnmount(() => clearTimeout(timer))
const look = computed(() => seen.value?.look)
const qunit = computed(() => seen.value?.quota_unit ?? 'day')
</script>

<template>
  <div class="lf stack" data-testid="leave-form">
    <div class="lf-l">{{ t('rq.f.type') }}</div>
    <div class="lf-types">
      <button v-for="b in types" :key="b.type.id" type="button" class="lf-type" :class="{ on: b.type.id === ask.type_id }" :data-type="b.type.code || b.type.name"
        :style="{ '--c': b.type.color || '#d9480f' }" @click="pick(b)">
        <b>{{ leaveName(b.type.code, b.type.name) }}</b><span>{{ sub(b) }}</span>
      </button>
    </div>
    <div class="lf-l">{{ t('rq.f.time') }}</div>
    <div class="seg lf-seg">
      <button type="button" :class="{ on: ask.unit === 'day' }" data-unit="day" @click="unit('day')">{{ t('rq.f.day') }}</button>
      <button type="button" :class="{ on: ask.unit === 'half' }" data-unit="half" @click="unit('half')">{{ t('rq.f.half') }}</button>
      <button v-if="hoursOk" type="button" :class="{ on: ask.unit === 'hour' }" data-unit="hour" @click="unit('hour')">{{ t('rq.f.hour') }}</button>
    </div>
    <div class="lf-row">
      <input v-model="ask.from" type="date" :min="earliest" data-testid="lf-from" :aria-label="t('rq.f.from')" />
      <template v-if="ask.unit === 'day'"><span class="muted">{{ t('rq.f.to') }}</span>
        <input v-model="ask.to" type="date" :min="ask.from" data-testid="lf-to" :aria-label="t('rq.f.to')" /></template>
      <select v-else-if="ask.unit === 'half'" v-model="ask.half" data-testid="lf-half">
        <option value="am">{{ t('rq.am') }}</option><option value="pm">{{ t('rq.pm') }}</option></select>
      <template v-else><input v-model="ask.start" type="time" data-testid="lf-start" />–<input v-model="ask.end" type="time" data-testid="lf-end" /></template>
    </div>
    <div v-if="seen && look" class="small" data-testid="lf-sum">
      {{ t('rq.f.sum', { n: amountText(seen.amount, qunit) }) }}<template v-if="look.scheduled"> {{ t('rq.f.work_only') }}</template>
      <template v-if="look.left !== null"> · {{ t('rq.f.left_to', { name: leaveName(seen.type_code, seen.type_name), from: trim(look.left), to: trim(look.left_after ?? look.left) }) }}</template>
    </div>
    <div v-if="look && look.over > 0" class="lf-box bad" data-testid="lf-over">{{ t('rq.f.over', { n: amountText(look.over, qunit) }) }}</div>
    <div v-if="look && !look.eligible" class="lf-box bad">{{ t('rq.b.not_yet', { day: look.eligible_on ?? '' }) }}</div>
    <div v-if="look && look.scheduled && look.work_days.length" class="lf-box" data-testid="lf-shifts">
      <b>{{ t('rq.f.shifts', { n: look.work_days.length }) }}</b>
      <div v-if="look.shifts?.length" class="small">
        <div v-for="s in look.shifts" :key="s.day + s.start" data-testid="lf-shift">{{ dayText(s.day) }} {{ spanLabel(s) }} {{ spanTimes(s) }}</div></div>
      <div v-else class="small">{{ look.work_days.map(dayText).join('、') }}</div>
      <div class="small">{{ t('rq.f.shifts_hint') }}</div>
    </div>
    <div v-if="look && look.blackout.length" class="lf-box bad" data-testid="lf-blackout">{{ t('rq.f.blackout') }}
      <span v-for="b in look.blackout" :key="b.from">{{ dayText(b.from) }}–{{ dayText(b.to) }} {{ b.note }}</span></div>
    <div v-if="look && look.proof_needed" class="lf-box">{{ t('rq.f.proof', { due: look.proof_due ? whenText(look.proof_due) : '' }) }}</div>
    <div v-if="problem" class="lf-box bad" data-testid="lf-problem">{{ problem }}</div>
    <template v-if="mates.length">
      <div class="lf-l">{{ t('rq.f.cover') }}</div>
      <select v-model="ask.cover_id" data-testid="lf-cover">
        <option :value="null">{{ t('rq.f.cover_none') }}</option>
        <option v-for="m in mates" :key="m.id" :value="m.id">{{ m.name }}</option>
      </select>
    </template>
    <div v-if="look && !look.blackout.length" class="lf-box" :class="look.notice_short ? 'warn' : 'ok'" data-testid="lf-notice">
      {{ t(look.notice_short ? 'rq.f.notice_short' : 'rq.f.notice_ok', { n: look.notice_days, ahead: look.ahead }) }}</div>
  </div>
</template>

<style scoped>
.lf { gap: 8px; }
.lf-l { font-size: 13px; color: var(--muted); margin-top: 4px; }
.lf-types { display: flex; flex-wrap: wrap; gap: 8px; }
.lf-type { display: grid; gap: 1px; text-align: start; border: 1.5px solid var(--line); border-radius: 10px; background: #fff; padding: 6px 12px; cursor: pointer; min-width: 74px; font: inherit; }
.lf-type b { font-size: 14.5px; } .lf-type span { font-size: 12px; color: var(--muted); }
.lf-type.on { border-color: var(--c); background: color-mix(in srgb, var(--c) 9%, #fff); }
.lf-type.on b { color: var(--c); }
.lf-seg { display: flex; border: 1px solid var(--line); border-radius: 10px; overflow: hidden; padding: 0; background: #fff; }
.lf-seg button { flex: 1; min-height: 38px; border: 0; border-radius: 0; padding: 6px 8px; background: #fff; color: var(--ink); font: inherit; cursor: pointer; }
.lf-seg button + button { border-inline-start: 1px solid var(--line); }
.lf-seg button.on { background: var(--brand-soft, #fff1ea); color: var(--brand); font-weight: 700; }
.lf-row { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.lf-row input, .lf-row select { flex: 1 1 130px; min-width: 0; }
.lf-box { border: 1px solid #f1d9a6; background: #fdf3df; color: #6b4a12; border-radius: 10px; padding: 8px 10px; font-size: 13.5px; display: grid; gap: 2px; }
.lf-box.bad { border-color: #efb4ab; background: #fdecea; color: #b42318; }
.lf-box.ok { border-color: #bfe0bb; background: #eef8ec; color: #2f7a2a; }
.lf-box.warn { border-color: #f1d9a6; }
</style>
