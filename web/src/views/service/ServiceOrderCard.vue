<script setup lang="ts">
// The top of a service order for the customer (docs/ORDER_KIND_DESIGN.md §7.3):
// where it is (已预约 → 已到店 → 服务中 → 已完成), the time in large type,
// the store's address with directions and "add to calendar", each guest's
// services and who does them, and changing or cancelling it while the store
// allows (its rule, §7.3 of docs/BOOKING_DESIGN.md); then booking again. A
// home visit (§5.9) shows the guest's address, the person on the way and
// arrived, the conversation with them, and a call for help.
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError, post } from '../../api'
import { mn, t } from '../../i18n'
import { bookPath, storePath } from '../../site'
import type { Order } from '../../types'
import { oldAddrText } from '../../orderEdit'
import '../../orders'
import { atZone, chosenText, closedSvc, dayLabel, dayOf, hm, lineName, optText, serviceLines, todayIn, type SlotDay } from '../../service'
import './svcStrings'
import './homeStrings'
import './classStrings'

const props = defineProps<{ order: Order; token: string; chat: boolean }>()
const emit = defineEmits<{ changed: [o: Order] }>()
const router = useRouter()
const o = computed(() => props.order)
const svc = computed(() => o.value.service!)
const tz = computed(() => o.value.timezone)
const st = computed(() => svc.value.status)
const STEPS = ['booked', 'arrived', 'in_service', 'done'] as const
const stepAt = computed(() => {
  const s = st.value
  return s === 'pending' ? 0 : s === 'to_pay' ? 2 : Math.max(0, STEPS.indexOf(s as typeof STEPS[number]))
})
const lines = computed(() => serviceLines(o.value))
const guests = computed(() => Math.max(1, ...lines.value.map(l => l.svc?.guest ?? 1)))
const linesOf = (g: number) => lines.value.filter(l => (l.svc?.guest ?? 1) === g)
const whenDay = computed(() => dayLabel(dayOf(svc.value.starts_at, tz.value)))
const canChange = computed(() => svc.value.change_open && (st.value === 'pending' || st.value === 'booked'))
const mapUrl = computed(() => o.value.store?.address ? 'https://www.google.com/maps/search/?api=1&query=' + encodeURIComponent(o.value.store.address) : '')
const storeName = computed(() => o.value.store ? mn(o.value.store) : '')

// "加到手机日历": a calendar file of the visit
function calendar() {
  const z = (iso: string) => new Date(iso).toISOString().replace(/[-:]/g, '').replace(/\.\d{3}/, '')
  const esc = (s: string) => s.replace(/[\\,;]/g, m => '\\' + m).replace(/\n/g, '\\n')
  const what = lines.value.map(l => lineName(l)).join(' + ')
  const ics = ['BEGIN:VCALENDAR', 'VERSION:2.0', 'PRODID:-//hippo//booking//EN', 'BEGIN:VEVENT', `UID:${o.value.public_no}@hippo`,
    `DTSTAMP:${z(new Date().toISOString())}`, `DTSTART:${z(svc.value.starts_at)}`, `DTEND:${z(svc.value.ends_at)}`,
    `SUMMARY:${esc(storeName.value + ' · ' + what)}`, `LOCATION:${esc(o.value.store?.address ?? '')}`, `DESCRIPTION:${esc(o.value.public_no)}`,
    'END:VEVENT', 'END:VCALENDAR'].join('\r\n')
  const a = document.createElement('a')
  a.href = URL.createObjectURL(new Blob([ics], { type: 'text/calendar' }))
  a.download = `${o.value.public_no}.ics`
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 1000)
}

// ---- moving ----
const moving = ref(false), slots = ref<SlotDay[]>([]), day = ref(''), time = ref(''), busy = ref(false), error = ref('')
const times = computed(() => slots.value.find(d => d.day === day.value)?.times ?? [])
async function openMove() {
  moving.value = true; error.value = ''
  const body = lines.value.map(l => ({ guest: l.svc?.guest ?? 1, item_id: l.item_id, staff_id: l.svc?.staff_chosen ? l.svc.staff_id ?? 0 : 0,
    option_ids: l.options.filter(x => !x.system && x.option_id).map(x => x.option_id!) }))
  try {
    slots.value = (await post<{ days: SlotDay[] }>(`/stores/${o.value.store!.slug}/booking/slots`, { from: todayIn(tz.value), days: 14, lines: body, skip: o.value.id,
      where: o.value.service_type === 'home' ? 'home' : undefined })).days
    // the booking's own day first, when it has other times
    const own = dayOf(svc.value.starts_at, tz.value)
    day.value = slots.value.find(d => d.day === own && d.times.length)?.day ?? slots.value.find(d => d.times.length)?.day ?? ''
  } catch (e) { error.value = (e as Error).message }
}
async function move() {
  if (!day.value || !time.value) return
  busy.value = true; error.value = ''
  try {
    emit('changed', await post<Order>(`/customer/orders/${props.token}/booking/move`, { start: atZone(day.value, time.value, tz.value) }))
    moving.value = false; time.value = ''
  } catch (e) { error.value = errText(e) }
  busy.value = false
}
// a class seat given up after the store's cut is late (§5.11)
const lateNow = computed(() => !!svc.value.late_from && Date.now() >= new Date(svc.value.late_from).getTime())
async function cancel() {
  if (!confirm(svc.value.class_id && lateNow.value ? t(svc.value.late_deduct ? 'cl.c.late_ask_deduct' : 'cl.c.late_ask') : t('bk.c.cancel_ask'))) return
  busy.value = true; error.value = ''
  try { emit('changed', await post<Order>(`/customer/orders/${props.token}/booking/cancel`, { reason: '' })) } catch (e) { error.value = errText(e) }
  busy.value = false
}
function errText(e: unknown) {
  if (e instanceof ApiError && e.code === 'CHANGE_CLOSED') return t('bk.c.change_closed')
  if (e instanceof ApiError && e.code === 'MOVED_ENOUGH') return t('bk.c.moved_enough')
  if (e instanceof ApiError && e.code === 'SLOT_TAKEN') return t('bk.taken')
  return (e as Error).message
}
function again() {
  // a class is booked again on the store's timetable (review 5b80f72 F08-8)
  if (svc.value.class_id) { void router.push({ path: storePath(o.value.store!.slug), query: { tab: 'classes' } }); return }
  void router.push({ path: bookPath(o.value.store!.slug), query: { s: [...new Set(lines.value.map(l => l.item_id))].join(',') } })
}
const hint = computed(() => t('bk.c.hint.' + st.value))

// ---- a home visit ----
const home = computed(() => o.value.service_type === 'home')
const trips = computed(() => svc.value.trips ?? [])
const live = computed(() => !closedSvc(st.value) && st.value !== 'done')
const onWay = computed(() => trips.value.some(x => x.departed_at && !x.arrived_at))
const helped = ref(false)
async function help() {
  if (!confirm(t('hv.help_ask'))) return
  busy.value = true; error.value = ''
  const pos = await here()
  // where the phone is only when it said so: no 0,0 for "not known" (review 5b80f72 F08-26)
  try { await post(`/customer/orders/${props.token}/booking/help`, { note: '', ...(pos ? { lat: pos[0], lng: pos[1] } : {}) }); helped.value = true }
  catch (e) { error.value = errText(e) }
  busy.value = false
}
// where the phone is, if the guest lets it say (a few seconds at most)
function here(): Promise<[number, number] | null> {
  return new Promise(ok => {
    if (!navigator.geolocation) { ok(null); return }
    navigator.geolocation.getCurrentPosition(p => ok([p.coords.latitude, p.coords.longitude]), () => ok(null), { timeout: 5000, maximumAge: 60000 })
  })
}
</script>

<template>
  <section class="od-card sv-now" :class="{ closed: closedSvc(st) }" data-testid="svc-state" :data-status="st">
    <div class="top">
      <h1 data-testid="svc-status" :data-status="st">{{ t('bk.st.' + st) }}</h1>
      <p class="muted">{{ hint }}<template v-if="st === 'cancelled' && svc.cancel_reason"> · {{ svc.cancel_reason }}</template></p>
    </div>
    <ol v-if="!closedSvc(st) && st !== 'done'" class="steps">
      <li v-for="(s, i) in STEPS" :key="s" :class="{ done: i < stepAt, cur: i === stepAt }"><span class="dot"></span><span class="lbl">{{ t('bk.st.' + s) }}</span></li>
    </ol>
    <div class="when" data-testid="svc-when"><b>{{ whenDay }} {{ hm(svc.starts_at, tz) }}</b><small>–{{ hm(svc.ends_at, tz) }}</small></div>
    <div v-if="home" class="where" data-testid="svc-home"><b>{{ t('hv.at_home') }} · {{ storeName }}</b><span>{{ o.address_line }}<template v-if="o.address_unit"> · {{ o.address_unit }}</template></span>
      <span v-if="o.old_address" class="small muted" data-testid="svc-old-address">{{ t('od.old_address', { s: oldAddrText(o) }) }}</span></div>
    <div v-else-if="o.store" class="where"><b>{{ storeName }}</b><span>{{ o.store.address }}</span></div>
    <div v-if="home && trips.length" class="trips" data-testid="svc-trips">
      <div v-for="x in trips" :key="x.staff_id" class="trip" :class="{ there: !!x.arrived_at }">
        <b>{{ x.staff_name }}</b>
        <span v-if="x.arrived_at">{{ t('hv.arrived_at', { time: hm(x.arrived_at, tz) }) }}</span>
        <span v-else-if="x.departed_at">{{ t('hv.departed_at', { time: hm(x.departed_at, tz), eta: hm(svc.starts_at, tz) }) }}</span>
      </div>
    </div>
    <p v-if="home && live && !trips.length && st === 'booked'" class="muted small">{{ t('hv.wait_depart') }}</p>
    <div v-for="g in guests" :key="g" class="guest">
      <div v-if="guests > 1" class="gname">{{ t('bk.guest_n', { n: g }) }}</div>
      <div v-for="l in linesOf(g)" :key="l.id" class="line">
        <b>{{ lineName(l) }}</b><small v-if="optText(l)"> · {{ optText(l) }}</small>
        <div class="muted small">{{ l.svc?.staff_name || t('bk.store_pick') }}<template v-if="l.svc?.staff_name"> · {{ chosenText(!!l.svc?.staff_chosen) }}</template>
          · {{ hm(l.svc?.starts_at, tz) }}<template v-if="l.svc?.resource_name"> · {{ l.svc.resource_name }}</template></div>
      </div>
    </div>
    <p v-if="!closedSvc(st) && st !== 'done'" class="muted small">{{ t(home ? 'hv.pay_after' : 'bk.c.pay_there') }}</p>
    <p v-if="helped" class="banner ok small" data-testid="svc-help-sent">{{ t('hv.help_sent') }}</p>
    <div v-if="error" class="banner bad">{{ error }}</div>
    <div class="acts" data-testid="svc-actions">
      <button v-if="canChange && !svc.class_id" class="btn act" :disabled="busy" data-testid="svc-c-move" @click="openMove">{{ t('bk.move') }}</button>
      <button v-if="canChange" class="btn act" :disabled="busy" data-testid="svc-c-cancel" @click="cancel">{{ t('bk.cancel_booking') }}</button>
      <router-link v-if="home && o.rider_chat" class="btn act" data-testid="svc-c-staff-chat" :to="`/chat/rider/${token}`">{{ t(o.rider_chat.open ? 'hv.contact_staff' : 'rc.history') }}<i v-if="o.rider_chat.unread" class="num">{{ o.rider_chat.unread }}</i></router-link>
      <button v-if="home && live && (onWay || st !== 'booked')" class="btn act sos" :disabled="busy" data-testid="svc-c-help" @click="help">{{ t('hv.help') }}</button>
      <a v-if="mapUrl && !home && !closedSvc(st) && st !== 'done'" class="btn act" :href="mapUrl" target="_blank" rel="noopener">{{ t('bk.c.directions') }}</a>
      <button v-if="!closedSvc(st) && st !== 'done'" class="btn act" data-testid="svc-c-calendar" @click="calendar">{{ t('bk.c.calendar') }}</button>
      <router-link v-if="chat && o.store" class="btn act" :to="`/chat/${o.store.slug}`">{{ t('bk.c.contact') }}</router-link>
      <button v-if="(st === 'done' || closedSvc(st)) && o.store" class="btn act primary" data-testid="svc-c-again" @click="again">{{ t('bk.c.again') }}</button>
    </div>
    <p v-if="!svc.change_open && (st === 'pending' || st === 'booked')" class="muted small" data-testid="svc-c-closed">{{ t('bk.c.change_closed') }}</p>
    <p v-if="svc.class_id && svc.late_from && (st === 'pending' || st === 'booked')" class="muted small" data-testid="svc-c-late">
      {{ t(svc.late_deduct ? 'cl.c.late_note_deduct' : 'cl.c.late_note', { time: dayLabel(dayOf(svc.late_from, tz)) + ' ' + hm(svc.late_from, tz) }) }}</p>
    <div v-if="moving" class="move" data-testid="svc-c-picker">
      <div class="days"><button v-for="d in slots" :key="d.day" class="chip" :class="{ on: day === d.day }" :disabled="!d.times.length" @click="day = d.day; time = ''">{{ dayLabel(d.day) }}</button></div>
      <div v-if="!times.length" class="muted small">{{ t('bk.c.no_times') }}</div>
      <div v-else class="times"><button v-for="x in times" :key="x" class="chip" :class="{ on: time === x }" data-testid="svc-c-time" @click="time = x">{{ x }}</button></div>
      <div class="acts"><button class="btn act primary" :disabled="!time || busy" data-testid="svc-c-move-go" @click="move">{{ t('bk.go.move') }}</button>
        <button class="btn act" @click="moving = false">{{ t('bk.cancel') }}</button></div>
    </div>
  </section>
</template>

<style scoped>
.sv-now { display: grid; gap: 10px; }
.sv-now h1 { margin: 0; font-size: 20px; }
.sv-now .top p { margin: 4px 0 0; }
.steps { display: flex; list-style: none; padding: 0; margin: 0; }
.steps li { flex: 1; display: grid; justify-items: center; gap: 4px; font-size: 12px; color: var(--muted); position: relative; }
.steps li::before { content: ''; position: absolute; top: 5px; inset-inline-start: -50%; width: 100%; height: 2px; background: #eadfcd; z-index: 0; }
.steps li:first-child::before { display: none; }
.steps .dot { width: 12px; height: 12px; border-radius: 50%; background: #eadfcd; z-index: 1; }
.steps li.done .dot, .steps li.cur .dot { background: var(--brand); }
.steps li.done::before, .steps li.cur::before { background: var(--brand); }
.steps li.cur { color: var(--brand); font-weight: 700; }
.when b { font-size: 22px; }
.when small { font-size: 15px; color: var(--muted); margin-inline-start: 4px; }
.where { display: grid; gap: 2px; background: #fbf5ea; border-radius: 10px; padding: 8px 10px; font-size: 13px; }
.gname { font-weight: 700; color: var(--brand); font-size: 13px; }
.line { padding: 4px 0; }
.acts { display: flex; flex-wrap: wrap; gap: 8px; }
.act { border: 1px solid var(--brand); color: var(--brand); background: #fff; border-radius: 999px; padding: 6px 14px; font-size: 13px; }
.act.primary { background: var(--brand); color: #fff; }
.move { display: grid; gap: 8px; border-top: 1px dashed #efe3d1; padding-top: 10px; }
.days { display: flex; gap: 6px; overflow-x: auto; }
.times { display: grid; grid-template-columns: repeat(auto-fill, minmax(68px, 1fr)); gap: 6px; }
.chip { border: 1px solid #e3d3bb; background: #fff; border-radius: 999px; padding: 4px 12px; font: inherit; font-size: 13px; cursor: pointer; flex: none; color: var(--ink); }
.chip.on { border-color: var(--brand); color: var(--brand); font-weight: 600; }
.chip:disabled { opacity: .4; }
.closed h1 { color: var(--muted); }
.trips { display: grid; gap: 4px; }
.trip { display: flex; gap: 8px; align-items: center; font-size: 13px; background: #f3f7ff; border-radius: 10px; padding: 6px 10px; }
.trip.there { background: #eaf6ee; }
.act.sos { border-color: #b42318; color: #b42318; }
.num { font-style: normal; background: var(--brand); color: #fff; border-radius: 999px; padding: 0 6px; font-size: 11px; margin-inline-start: 4px; }
</style>
