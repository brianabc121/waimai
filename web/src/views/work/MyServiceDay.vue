<script setup lang="ts">
// "我的今天" on the workbench of someone who serves (docs/BOOKING_DESIGN.md
// §10.2, effect picture 09): the guests booked with them today by time, what
// each wants, whether they asked for them, the room, and "开始 / 完成" once
// the guest is in. The phone number stays at the desk. A home visit (§5.9)
// shows the address and a map, "出发" and "我到了" (where the phone is, near
// the address), the conversation with the guest, and a call for help. A
// teacher's classes (§5.11) show their rosters, to check guests in and mark
// the ones missing.
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ApiError, get, post } from '../../api'
import { t } from '../../i18n'
import { latest } from '../../retry'
import type { Order, OrderItem } from '../../types'
import { addDays, chosenText, dayLabel, hm, lineName, mapLink, optText, serviceLines, svcStatusText, svcTone, type MyServiceDay } from '../../service'
import '../service/svcStrings'
import '../service/svcStrings2'
import '../service/homeStrings'
import { seatText, seatTone, type ClassSession, type Seat } from '../../classes'
import RecordEditor from '../service/RecordEditor.vue'
import RecipeCard from '../training/RecipeCard.vue'
import '../training/itemStrings'

const emit = defineEmits<{ count: [n: number] }>()
const data = ref<MyServiceDay | null>(null), day = ref(''), today = ref(''), error = ref(''), busy = ref(0)
// only the day last asked for is shown: a 30-second refresh of the day
// before that comes back late does not land under the new day (review
// 5b80f72 F03-31)
const turn = latest()
async function load() {
  const fresh = turn.next()
  try {
    const got = await get<MyServiceDay>(`/work/service-day?day=${day.value}`)
    if (!fresh()) return
    data.value = got
    if (!day.value) { day.value = got.day; today.value = got.day }
    error.value = ''
  } catch (e) { if (fresh()) error.value = (e as Error).message }
}
let timer = 0
onMounted(() => { void load(); timer = window.setInterval(load, 30000) })
onBeforeUnmount(() => clearInterval(timer))
function go(n: number) { day.value = addDays(day.value, n); void load() }

// a line done by two is on both people's day (review 5b80f72 B14-11)
const mine = (o: Order) => serviceLines(o).filter(i => [i.svc?.staff_id, i.svc?.staff2_id].some(id => id != null && data.value!.staff_ids.includes(id)))
const rows = computed(() => (data.value?.orders ?? []).flatMap(o => mine(o).map(it => ({ o, it })))
  .sort((a, b) => (a.it.svc?.starts_at ?? '').localeCompare(b.it.svc?.starts_at ?? '')))
const classes = computed(() => data.value?.classes ?? [])
const left = computed(() => rows.value.filter(r => r.it.svc?.status !== 'done').length
  + classes.value.filter(c => Date.now() < new Date(c.ends_at).getTime()).length)
// the count on the tab: what is still to do today, so only today's list
// sets it (another day looked at leaves it as it was)
// (watched with the day: back on today with the same number another day had, the tab kept the number today had
// before, review R11 F03-14)
watch(() => `${left.value}|${data.value?.day ?? ''}`, () => { if (!data.value || data.value.day === today.value) emit('count', left.value) }, { immediate: true })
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

// ---- home visits ----
const isHome = (o: Order) => o.service_type === 'home'
// the trip controls go on the first of my lines of an order
const firstOf = (o: Order, it: OrderItem) => rows.value.find(r => r.o.id === o.id)?.it.id === it.id
const myTrip = (o: Order) => (o.service?.trips ?? []).find(x => data.value?.staff_ids.includes(x.staff_id))
const onVisit = (o: Order) => ['booked', 'arrived', 'in_service'].includes(o.service?.status ?? '')
// position: the phone's place, given up after `wait` ms whatever happens (a
// location prompt nobody answers does not count against the browser's own
// timeout). 求助 does not wait for it: it goes in 3 seconds, with a place
// from the last minute if there is one (review 5b80f72 F03-10).
function position(wait = 10000, maxAge = 0): Promise<[number, number] | null> {
  return new Promise(ok => {
    if (!navigator.geolocation) { ok(null); return }
    const stop = setTimeout(() => ok(null), wait + 500)
    navigator.geolocation.getCurrentPosition(p => { clearTimeout(stop); ok([p.coords.latitude, p.coords.longitude]) },
      () => { clearTimeout(stop); ok(null) }, { enableHighAccuracy: true, timeout: wait, maximumAge: maxAge })
  })
}
async function homeAct(o: Order, a: 'depart' | 'arrive' | 'help') {
  if (a === 'help' && !confirm(t('hv.help_ask'))) return
  busy.value = -o.id; error.value = ''; flash.value = ''
  try {
    const pos = a === 'depart' ? null : a === 'help' ? await position(3000, 60000) : await position()
    if (a === 'arrive' && !pos) { error.value = t('hv.need_location'); busy.value = 0; return }
    data.value = await post<MyServiceDay>(`/work/home-orders/${o.id}/${a}?day=${day.value}`, pos ? { lat: pos[0], lng: pos[1] } : {})
    if (a === 'help') flash.value = t('hv.help_sent')
  } catch (e) {
    const code = e instanceof ApiError ? e.code : ''
    error.value = code === 'TOO_FAR' ? t('hv.too_far', { m: (e as ApiError).details?.distance_m ?? '?' })
      : code === 'NEED_LOCATION' ? t('hv.need_location') : code === 'NOT_YOUR_LINE' ? t('bk.w.not_yours') : (e as Error).message
  }
  busy.value = 0
}
// ---- classes ----
const seats = (c: ClassSession) => (c.roster ?? []).filter(x => ['booked', 'attended', 'no_show'].includes(x.status))
const missable = (c: ClassSession) => Date.now() >= new Date(c.starts_at).getTime() + 15 * 60000
async function seatAct(c: ClassSession, x: Seat, a: 'arrive' | 'no_show' | 'undo_no_show') {
  busy.value = -x.id - 1e9; error.value = ''
  try { data.value = await post<MyServiceDay>(`/work/classes/${c.id}/seats/${x.id}/${a}?day=${day.value}`) }
  catch (e) { error.value = e instanceof ApiError && e.code === 'TOO_EARLY' ? t('cl.w.too_early') : (e as Error).message }
  busy.value = 0
}

// ---- "流程" (docs/TRAINING_DESIGN.md §7.4): a service with a manual opens
// its card here too, for each store the day's guests come from
const manuals = ref<Record<number, { id: number; template: string }[]>>({})
const asked = new Set<number>()
watch(() => [...new Set((data.value?.orders ?? []).map(o => o.branch_id))], async bs => {
  for (const b of bs) {
    if (asked.has(b)) continue
    asked.add(b)
    try { Object.assign(manuals.value, (await get<{ items: typeof manuals.value }>(`/work/training-items?branch=${b}`)).items ?? {}) } catch { /* the day works without */ }
  }
})
const howTo = (it: OrderItem) => manuals.value[it.item_id]?.[0]?.template
const card = ref<OrderItem | null>(null)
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
    <div v-if="data && !rows.length && !classes.length" class="card muted" data-testid="msd-empty" style="text-align:center">{{ t('bk.w.none') }}</div>
    <div v-for="c in classes" :key="'c' + c.id" class="card stack cls" data-testid="msd-class" :data-name="c.name">
      <div class="row between">
        <b class="time">{{ hm(c.starts_at, c.timezone ?? '') }}–{{ hm(c.ends_at, c.timezone ?? '') }}</b>
        <span class="muted small">{{ t('cl.w.count', { n: c.attended, of: c.booked }) }}</span>
      </div>
      <div><b>{{ c.name }}</b><template v-if="c.room_name"> · {{ c.room_name }}</template><span v-if="c.waiting" class="muted small"> · {{ t('cl.d.waiting_n', { n: c.waiting }) }}</span></div>
      <div v-for="x in seats(c)" :key="x.id" class="row between seat" data-testid="msd-seat" :data-name="x.name" :data-status="x.status">
        <span>{{ x.name || '—' }} <span class="ox-pill" :class="seatTone(x.status)">{{ seatText(x.status) }}</span>
          <small v-if="x.card" class="muted"> · {{ t('cl.d.card', { card: x.card, n: x.card_left }) }}</small></span>
        <span class="row acts">
          <template v-if="x.status === 'booked'">
            <button class="btn small primary" :disabled="busy === -x.id - 1e9" data-testid="msd-seat-arrive" @click="seatAct(c, x, 'arrive')">{{ t('cl.d.arrive') }}</button>
            <button v-if="missable(c)" class="btn small" :disabled="busy === -x.id - 1e9" data-testid="msd-seat-miss" @click="seatAct(c, x, 'no_show')">{{ t('cl.d.miss') }}</button>
          </template>
          <button v-else-if="x.status === 'no_show'" class="btn small" :disabled="busy === -x.id - 1e9" data-testid="msd-seat-undo" @click="seatAct(c, x, 'undo_no_show')">{{ t('cl.d.undo_miss') }}</button>
        </span>
      </div>
      <p v-if="!seats(c).length" class="muted small">{{ t('cl.d.empty') }}</p>
    </div>
    <div v-for="r in rows" :key="r.it.id" class="card stack svc" :class="r.it.svc?.status" data-testid="msd-line" :data-line="r.it.id">
      <div class="row between">
        <b class="time">{{ hm(r.it.svc?.starts_at, r.o.timezone) }}–{{ hm(r.it.svc?.ends_at, r.o.timezone) }}</b>
        <span class="ox-pill" :class="svcTone(r.o.service?.status ?? '')">{{ svcStatusText(r.o.service?.status ?? '') }}</span>
      </div>
      <div><b>{{ r.o.customer_name || t('bk.walkin_guest') }}</b><template v-if="r.it.svc?.guest_name"> · {{ r.it.svc.guest_name }}</template>
        <span class="muted small"> · {{ r.o.public_no }}</span></div>
      <div class="row between line">
        <span>{{ lineName(r.it) }}<span v-if="optText(r.it)" class="muted small"> · {{ optText(r.it) }}</span></span>
        <button v-if="howTo(r.it)" class="btn small" data-act="how-to" @click="card = r.it">📖 {{ t('trn.card.' + (howTo(r.it) === 'none' ? 'service' : howTo(r.it))) }}</button></div>
      <div class="muted small">{{ chosenText(!!r.it.svc?.staff_chosen) }}<template v-if="r.it.svc?.resource_name"> · {{ r.it.svc.resource_name }}</template>
        <template v-if="r.it.svc?.wait_from"> · {{ t('bk.wait', { from: hm(r.it.svc.wait_from, r.o.timezone), to: hm(r.it.svc.wait_to, r.o.timezone) }) }}</template></div>
      <div v-if="isHome(r.o)" class="home small" data-testid="msd-home">
        <b>{{ t('hv.at_home') }}</b> {{ r.o.address_line || '—' }}<template v-if="r.o.address_unit"> · {{ r.o.address_unit }}</template>
        <div v-if="r.o.address_note" class="muted">{{ r.o.address_note }}</div>
        <a v-if="mapLink(r.o.dest_lat, r.o.dest_lng, r.o.address_line)" :href="mapLink(r.o.dest_lat, r.o.dest_lng, r.o.address_line)" target="_blank" rel="noopener">{{ t('hv.navigate') }} ›</a>
      </div>
      <div v-if="r.o.note" class="note small">{{ r.o.note }}</div>
      <div v-for="a in notes(r.o)?.alerts ?? []" :key="a" class="alert small" data-testid="msd-alert">⚠ {{ a }}</div>
      <div v-if="notes(r.o)?.last" class="last small" data-testid="msd-last"><b>{{ t('bk.rc.last_short') }}</b> {{ notes(r.o)!.last!.service }}<template v-if="notes(r.o)!.last!.note">：{{ notes(r.o)!.last!.note }}</template></div>
      <div v-if="isHome(r.o) && firstOf(r.o, r.it) && onVisit(r.o)" class="row acts trip" data-testid="msd-trip">
        <button v-if="r.o.service?.status === 'booked' && !myTrip(r.o)" class="btn primary" :disabled="busy === -r.o.id" data-testid="msd-depart" @click="homeAct(r.o, 'depart')">{{ t('hv.depart') }}</button>
        <button v-else-if="!myTrip(r.o)?.arrived_at" class="btn primary" :disabled="busy === -r.o.id" data-testid="msd-arrive" @click="homeAct(r.o, 'arrive')">{{ t('hv.arrive') }}</button>
        <span v-else class="muted small" data-testid="msd-arrived">{{ t('hv.arrived_at', { time: hm(myTrip(r.o)!.arrived_at, r.o.timezone) }) }}</span>
        <router-link v-if="myTrip(r.o)" class="btn" data-testid="msd-chat" :to="`/work/chat/${r.o.id}`">{{ t('hv.contact_guest') }}</router-link>
        <button class="btn sos" :disabled="busy === -r.o.id" data-testid="msd-help" @click="homeAct(r.o, 'help')">{{ t('hv.help') }}</button>
      </div>
      <div v-if="here(r.o)" class="row acts">
        <button v-if="r.it.svc?.status === 'waiting'" class="btn primary" :disabled="busy === r.it.id" data-testid="msd-start" @click="act(r.it, 'start')">{{ t('bk.w.start') }}</button>
        <button v-else-if="r.it.svc?.status === 'in_service'" class="btn" :disabled="busy === r.it.id" data-testid="msd-finish" @click="act(r.it, 'finish')">{{ t('bk.w.finish') }}</button>
        <span v-else class="muted small">{{ t('bk.line.done') }}</span>
      </div>
      <div v-else-if="r.o.service?.status === 'booked' && !isHome(r.o)" class="muted small">{{ t('bk.w.not_here') }}</div>
      <details v-if="r.it.svc?.status === 'in_service' || r.it.svc?.status === 'done'" class="rec" :open="r.it.svc?.status === 'in_service'">
        <summary>{{ t('bk.rc.title') }}</summary>
        <RecordEditor :line-id="r.it.id" :record="recordOf(r.o, r.it)" base="" work @saved="load" />
      </details>
    </div>
    <RecipeCard v-if="card" :item-id="card.item_id" :name="lineName(card)" :mark="card.options.map(o => o.name)" :extras="optText(card)"
      :read-to="id => `/work/training/${id}`" @close="card = null" />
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
.home { background: #f3f7ff; border-radius: 8px; padding: 6px 8px; display: grid; gap: 2px; }
.trip { flex-wrap: wrap; }
.btn.sos { border-color: #b42318; color: #b42318; flex: none; }
.cls { border-inline-start: 3px solid #b8862b; }
.seat { gap: 6px; flex-wrap: wrap; }
.seat .acts .btn { flex: none; }
.line { gap: 8px; } .line .btn { flex: none; }
</style>
