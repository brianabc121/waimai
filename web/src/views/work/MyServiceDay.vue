<script setup lang="ts">
// "我的今天" on the workbench of someone who serves (docs/BOOKING_DESIGN.md
// §10.2, effect picture 09): the guests booked with them today by time, what
// each wants, whether they asked for them, the room, and "开始 / 完成" once
// the guest is in. The phone number stays at the desk.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ApiError, get, post } from '../../api'
import { t } from '../../i18n'
import type { Order, OrderItem } from '../../types'
import { addDays, chosenText, dayLabel, hm, lineName, optText, serviceLines, svcStatusText, svcTone, type MyServiceDay } from '../../service'
import '../service/svcStrings'
import '../service/svcStrings2'
import RecordEditor from '../service/RecordEditor.vue'

const emit = defineEmits<{ count: [n: number] }>()
const data = ref<MyServiceDay | null>(null), day = ref(''), today = ref(''), error = ref(''), busy = ref(0)
async function load() {
  try {
    data.value = await get<MyServiceDay>(`/work/service-day?day=${day.value}`)
    if (!day.value) { day.value = data.value.day; today.value = data.value.day }
    error.value = ''
  } catch (e) { error.value = (e as Error).message }
}
let timer = 0
onMounted(() => { void load(); timer = window.setInterval(load, 30000) })
onBeforeUnmount(() => clearInterval(timer))
function go(n: number) { day.value = addDays(day.value, n); void load() }

const mine = (o: Order) => serviceLines(o).filter(i => i.svc?.staff_id != null && data.value!.staff_ids.includes(i.svc.staff_id))
const rows = computed(() => (data.value?.orders ?? []).flatMap(o => mine(o).map(it => ({ o, it })))
  .sort((a, b) => (a.it.svc?.starts_at ?? '').localeCompare(b.it.svc?.starts_at ?? '')))
const left = computed(() => rows.value.filter(r => r.it.svc?.status !== 'done').length)
// the count on the tab: what is still to do today
watch(left, n => emit('count', n), { immediate: true })
const here = (o: Order) => ['arrived', 'in_service', 'to_pay'].includes(o.service?.status ?? '')
async function act(it: OrderItem, a: 'start' | 'finish') {
  busy.value = it.id; error.value = ''
  try { data.value = await post<MyServiceDay>(`/work/service-lines/${it.id}/${a}?day=${day.value}`) }
  catch (e) { error.value = e instanceof ApiError && e.code === 'NOT_YOUR_LINE' ? t('bk.w.not_yours') : (e as Error).message }
  busy.value = 0
}
// what to know about the guest (their cards' alerts, last time) and what was written today
const notes = (o: Order) => data.value?.guests?.[String(o.id)] ?? null
const recordOf = (o: Order, it: OrderItem) => notes(o)?.records?.find(r => r.line_id === it.id) ?? null
// "我休息一会": from now, or from the end of the guest they are on
const breaking = ref(false), flash = ref('')
const isToday = computed(() => !!today.value && day.value === today.value)
async function takeBreak(minutes: number) {
  if (!data.value?.staff_ids.length) return
  error.value = ''
  try {
    await post('/work/service-break', { staff_id: data.value.staff_ids[0], minutes })
    breaking.value = false; flash.value = t('bk.w.break_set', { n: minutes })
  } catch (e) { error.value = (e as Error).message }
}
defineExpose({ load })
</script>

<template>
  <div class="section stack msd" data-testid="my-service-day">
    <div class="row between head">
      <button class="btn small" :aria-label="t('bk.prev_day')" data-testid="msd-prev" @click="go(-1)">‹</button>
      <b>{{ t('bk.w.title') }} · {{ day ? dayLabel(day) : '' }}</b>
      <button class="btn small" :aria-label="t('bk.next_day')" data-testid="msd-next" @click="go(1)">›</button>
    </div>
    <div v-if="error" class="banner bad small">{{ error }}</div>
    <div v-if="flash" class="banner ok small" data-testid="msd-flash">{{ flash }}</div>
    <div v-if="data?.staff_ids.length && isToday" class="row brk">
      <button v-if="!breaking" class="btn small" data-testid="msd-break" @click="breaking = true">{{ t('bk.w.break') }}</button>
      <template v-else><button v-for="n in [15, 30, 60]" :key="n" class="btn small" :data-testid="'msd-break-' + n" @click="takeBreak(n)">{{ t('bk.dk.mins', { n }) }}</button>
        <button class="btn small link" @click="breaking = false">{{ t('bk.cancel') }}</button></template>
    </div>
    <div v-if="data && !rows.length" class="card muted" data-testid="msd-empty" style="text-align:center">{{ t('bk.w.none') }}</div>
    <div v-for="r in rows" :key="r.it.id" class="card stack svc" :class="r.it.svc?.status" data-testid="msd-line" :data-line="r.it.id">
      <div class="row between">
        <b class="time">{{ hm(r.it.svc?.starts_at, r.o.timezone) }}–{{ hm(r.it.svc?.ends_at, r.o.timezone) }}</b>
        <span class="ox-pill" :class="svcTone(r.o.service?.status ?? '')">{{ svcStatusText(r.o.service?.status ?? '') }}</span>
      </div>
      <div><b>{{ r.o.customer_name || t('bk.walkin_guest') }}</b><template v-if="r.it.svc?.guest_name"> · {{ r.it.svc.guest_name }}</template>
        <span class="muted small"> · {{ r.o.public_no }}</span></div>
      <div>{{ lineName(r.it) }}<span v-if="optText(r.it)" class="muted small"> · {{ optText(r.it) }}</span></div>
      <div class="muted small">{{ chosenText(!!r.it.svc?.staff_chosen) }}<template v-if="r.it.svc?.resource_name"> · {{ r.it.svc.resource_name }}</template>
        <template v-if="r.it.svc?.wait_from"> · {{ t('bk.wait', { from: hm(r.it.svc.wait_from, r.o.timezone), to: hm(r.it.svc.wait_to, r.o.timezone) }) }}</template></div>
      <div v-if="r.o.note" class="note small">{{ r.o.note }}</div>
      <div v-for="a in notes(r.o)?.alerts ?? []" :key="a" class="alert small" data-testid="msd-alert">⚠ {{ a }}</div>
      <div v-if="notes(r.o)?.last" class="last small" data-testid="msd-last"><b>{{ t('bk.rc.last_short') }}</b> {{ notes(r.o)!.last!.service }}<template v-if="notes(r.o)!.last!.note">：{{ notes(r.o)!.last!.note }}</template></div>
      <div v-if="here(r.o)" class="row acts">
        <button v-if="r.it.svc?.status === 'waiting'" class="btn primary" :disabled="busy === r.it.id" data-testid="msd-start" @click="act(r.it, 'start')">{{ t('bk.w.start') }}</button>
        <button v-else-if="r.it.svc?.status === 'in_service'" class="btn" :disabled="busy === r.it.id" data-testid="msd-finish" @click="act(r.it, 'finish')">{{ t('bk.w.finish') }}</button>
        <span v-else class="muted small">{{ t('bk.line.done') }}</span>
      </div>
      <div v-else-if="r.o.service?.status === 'booked'" class="muted small">{{ t('bk.w.not_here') }}</div>
      <details v-if="r.it.svc?.status === 'in_service' || r.it.svc?.status === 'done'" class="rec" :open="r.it.svc?.status === 'in_service'">
        <summary>{{ t('bk.rc.title') }}</summary>
        <RecordEditor :line-id="r.it.id" :record="recordOf(r.o, r.it)" base="" work @saved="load" />
      </details>
    </div>
  </div>
</template>

<style scoped>
.msd .head b { font-size: 15px; }
.svc .time { font-size: 17px; }
.svc.done { opacity: .6; }
.svc.in_service { border-inline-start: 3px solid var(--brand); }
.note { background: #fbf5ea; border-radius: 8px; padding: 6px 8px; }
.alert { background: #fff4cc; color: #7a5a00; border-radius: 8px; padding: 4px 8px; }
.last { background: #f6f1ea; border-radius: 8px; padding: 4px 8px; }
.brk { gap: 6px; justify-content: flex-end; }
.rec summary { cursor: pointer; font-size: 13px; color: var(--brand); }
.acts { gap: 8px; }
.acts .btn { flex: 1; }
</style>
