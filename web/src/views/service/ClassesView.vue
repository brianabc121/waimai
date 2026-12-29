<script setup lang="ts">
// The timetable (课表, docs/SERVICE_DESIGN.md §5.11, effect picture 07): the
// week's sessions of the store's classes, putting one on (排课: the teacher,
// the room, the seats and how many guests can book online, the same time
// for a few weeks), and a session's roster: guests booked, checked in,
// waiting, given up or missed, with the desk's buttons (check in, missed,
// missed taken back, give a seat up, add someone, pay the seats a card pays
// all of, cancel the class). A seat's order is the usual service order:
// paying it at the desk opens the order panel. Nothing here works out money.
import { computed, onMounted, ref, watch } from 'vue'
import { useLive } from '../../live'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, get, newKey, post, put } from '../../api'
import { money, pick, t } from '../../i18n'
import { shopPhone } from '../../phoneText'
import { latest } from '../../retry'
import { can, currentRole, session, storeCountry } from '../../session'
import { isPhoneCheck } from '../../phoneMsg'
import PhoneInput from '../PhoneInput.vue'
import { addDays, atZone, dayLabel, dayOf, hm, todayIn } from '../../service'
import { classErr, hours, liveSeat, seatText, seatTone, timeText, type ClassSession, type ClassWeek, type Seat } from '../../classes'
import { useDesk } from './desk'
import ServiceOrderPanel from './ServiceOrderPanel.vue'
import '../manualStrings'
import './svcStrings'

const route = useRoute(), router = useRouter()
const desk = useDesk()
const base = computed(() => `/merchant/branches/${session.branchId}`)
const cur = computed(() => currentRole()?.currency ?? 'PHP')
const m = (v: number) => money(v, cur.value)
const week = ref<ClassWeek | null>(null), error = ref(''), busy = ref(false), note = ref('')
const tz = computed(() => week.value?.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone)
const from = ref(String(route.query.day || ''))
const canPlan = computed(() => can('service.schedule'))
// only the last ask counts (review bea0966 F06…F11a-9). false: this one
// failed; what an action was told stays on the page and is no failed read:
// it kept the page reading every 30 seconds (F06…F11a-10)
const loads = latest()
let unread = ''
async function load(): Promise<boolean> {
  if (!session.branchId) return true
  const mine = loads.next()
  try {
    const w = await get<ClassWeek>(`${base.value}/classes?day=${from.value}&days=7`)
    if (!mine()) return true
    week.value = w
    if (!from.value) from.value = w.from
    if (unread && error.value === unread) error.value = ''
    unread = ''
  } catch (e) {
    if (!mine()) return true
    error.value = unread = classErr(e)
    return false
  }
  return true
}
onMounted(() => { void desk.load(); if (Number(route.query.id)) void open(Number(route.query.id)) })
useLive(() => `${base.value}/events`, async () => {
  if (sel.value) void open(sel.value)
  if (!(await load())) throw new Error(unread)
}, { quiet: true, told: true })
watch(from, d => { void router.replace({ query: { ...route.query, day: d } }); void load() })

const days = computed(() => Array.from({ length: 7 }, (_, i) => addDays(from.value || todayIn(tz.value), i)))
const sessionsOn = (d: string) => (week.value?.sessions ?? []).filter(c => dayOf(c.starts_at, tz.value) === d)
const rules = computed(() => week.value?.rules)
const items = computed(() => week.value?.items ?? [])

// ---- one session: its roster ----
const sel = ref(0), cls = ref<ClassSession | null>(null)
async function open(id: number) {
  sel.value = id
  try { cls.value = await get<ClassSession>(`${base.value}/classes/${id}`) } catch (e) { error.value = classErr(e) }
}
const started = computed(() => !!cls.value && Date.now() >= new Date(cls.value.starts_at).getTime())
const missable = computed(() => !!cls.value && Date.now() >= new Date(cls.value.starts_at).getTime() + 15 * 60000)
const over = computed(() => !!cls.value && Date.now() >= new Date(cls.value.ends_at).getTime())
const roster = computed(() => cls.value?.roster ?? [])
const inClass = computed(() => roster.value.filter(s => s.status === 'booked' || s.status === 'attended'))
const waiting = computed(() => roster.value.filter(s => s.status === 'waitlist'))
const gone = computed(() => roster.value.filter(s => !liveSeat(s.status)))
const toPay = computed(() => roster.value.filter(s => s.status === 'attended' && !s.paid))

async function run(fn: () => Promise<unknown>, done = '') {
  busy.value = true; error.value = ''; note.value = ''
  try { await fn(); note.value = done } catch (e) { error.value = classErr(e) }
  busy.value = false
  await Promise.all([load(), sel.value ? open(sel.value) : Promise.resolve()])
}
const order = (s: Seat, a: string) => run(() => post(`/merchant/service-orders/${s.order_id}/${a}`, {}))
function giveUp(s: Seat) {
  if (s.status === 'waitlist') { void run(() => post(`${base.value}/classes/${sel.value}/seats/${s.id}/cancel`, { reason: '', by_guest: true })); return }
  const late = !!rules.value && Date.now() >= new Date(cls.value!.starts_at).getTime() - rules.value.late_min * 60000
  const byGuest = confirm(t(late && rules.value?.deduct ? 'cl.d.by_guest_late' : 'cl.d.by_guest'))
  const reason = prompt(t('cl.d.reason'), '')
  if (reason === null) return
  void run(() => post(`${base.value}/classes/${sel.value}/seats/${s.id}/cancel`, { reason, by_guest: byGuest }))
}
const noShows = () => run(async () => { const r = await post<{ marked: number }>(`${base.value}/classes/${sel.value}/no-shows`, {}); note.value = t('cl.d.marked', { n: r.marked }) })
async function cardPay() {
  busy.value = true; error.value = ''; note.value = ''
  try {
    const r = await post<{ paid: number; left: string[] }>(`${base.value}/classes/${sel.value}/card-pay`, {})
    note.value = t('cl.d.card_paid', { n: r.paid }) + (r.left.length ? ' ' + t('cl.d.card_left', { names: r.left.join('、') }) : '')
  } catch (e) { error.value = classErr(e) }
  busy.value = false
  await Promise.all([load(), open(sel.value)])
}
function cancelClass() {
  const reason = prompt(t('cl.d.cancel_ask', { n: inClass.value.length + waiting.value.length }), '')
  if (reason === null) return
  void run(() => post(`${base.value}/classes/${sel.value}/cancel`, { reason }))
}

// ---- adding someone (加人) ----
const adding = ref(false), guest = ref({ phone: '', name: '', source: 'phone' }), addKey = ref(newKey())
const SOURCES = ['phone', 'wechat', 'whatsapp', 'line', 'other']
// the guest's number, checked as the server does (PhoneInput)
const phoneBox = ref<InstanceType<typeof PhoneInput> | null>(null)
async function add(mode: '' | 'wait' | 'force') {
  if (phoneBox.value && !phoneBox.value.check()) return
  busy.value = true; error.value = ''; note.value = ''
  try {
    await post(`${base.value}/classes/${sel.value}/seats`, { member: { ...guest.value }, waitlist: mode === 'wait', force: mode === 'force' },
      { 'Idempotency-Key': addKey.value })
    adding.value = false; guest.value = { phone: '', name: '', source: 'phone' }; addKey.value = newKey()
  } catch (e) {
    addKey.value = newKey()
    if (e instanceof ApiError && e.code === 'CLASS_FULL') full.value = true
    if (e instanceof ApiError && isPhoneCheck(e.code) && phoneBox.value) phoneBox.value.showError(e.code, e.details)
    else error.value = classErr(e)
  }
  busy.value = false
  await Promise.all([load(), open(sel.value)])
}
const full = ref(false)

// ---- paying a seat at the desk ----
const panelId = ref(0)
function changed() { void open(sel.value) }

// ---- putting a class on, or changing one ----
interface Form { item_id: number; staff_id: number; resource_id: number; day: string; time: string; seats: number; online_seats: number; weeks: number; note: string }
const form = ref<Form | null>(null), editing = ref(0)
const itemOf = (id: number) => items.value.find(i => i.id === id)
const teachers = computed(() => { const it = form.value ? itemOf(form.value.item_id) : null
  return desk.staff.value.filter(p => p.active && (!it?.staff_ids.length || it.staff_ids.includes(p.id))) })
const rooms = computed(() => { const it = form.value ? itemOf(form.value.item_id) : null
  return desk.rooms.value.filter(k => !it?.room_kinds.length || it.room_kinds.includes(k.id)).flatMap(k => k.resources.filter(r => r.active).map(r => ({ ...r, kind: pick(k.name, k.name_en) }))) })
function plan(day = '') {
  editing.value = 0; sel.value = 0; cls.value = null
  const it = items.value[0]
  form.value = { item_id: it?.id ?? 0, staff_id: 0, resource_id: 0, day: day || from.value || todayIn(tz.value), time: '10:00', seats: 15, online_seats: 12, weeks: 1, note: '' }
}
function edit() {
  const c = cls.value!
  editing.value = c.id
  form.value = { item_id: c.item_id, staff_id: c.staff_id ?? 0, resource_id: c.resource_id ?? 0, day: '', time: '', seats: c.seats, online_seats: c.online_seats, weeks: 1, note: c.note }
}
// a class that needs a teacher or a room starts with the first one it may have
watch([() => form.value?.item_id, teachers, rooms], () => {
  const f = form.value, it = f ? itemOf(f.item_id) : null
  if (!f || !it) return
  if (it.staff_need && !teachers.value.some(p => p.id === f.staff_id)) f.staff_id = teachers.value[0]?.id ?? 0
  if (it.room_kinds.length && !rooms.value.some(r => r.id === f.resource_id)) f.resource_id = rooms.value[0]?.id ?? 0
})
const clash = ref<string[]>([])
async function save(force = false) {
  const f = form.value!
  // a day or time cleared is said, not thrown (review 5b80f72 F08-20)
  if (!editing.value && (!/^\d{4}-\d{2}-\d{2}$/.test(f.day) || !/^\d{2}:\d{2}/.test(f.time))) { error.value = t('cl.d.need_when'); return }
  const body = { item_id: f.item_id, staff_id: f.staff_id || null, resource_id: f.resource_id || null, seats: f.seats, online_seats: f.online_seats,
    weeks: f.weeks, note: f.note, force, start: editing.value ? undefined : atZone(f.day, f.time, tz.value) }
  busy.value = true; error.value = ''; clash.value = []
  try {
    if (editing.value) { await put(`${base.value}/classes/${editing.value}`, body); await open(editing.value) }
    else { const r = await post<{ id: number }>(`${base.value}/classes`, body); from.value = f.day; await load(); await open(r.id) }
    form.value = null; editing.value = 0
  } catch (e) {
    if (e instanceof ApiError && e.code === 'SLOT_TAKEN') clash.value = ((e.details as { dates?: string[] } | undefined)?.dates) ?? ['']
    error.value = classErr(e)
  }
  busy.value = false
  await load()
}
const fill = (c: ClassSession) => t('cl.d.fill', { n: c.booked, of: c.seats }) + (c.online_seats ? ' · ' + t('cl.d.fill_online', { n: c.online, of: c.online_seats }) : '')
</script>

<template>
  <div class="page ox-page" data-testid="classes">
    <div class="ox-head">
      <div><h1>{{ t('cl.d.title') }}</h1>
        <p v-if="rules" class="ox-sub">{{ t('cl.d.sub', { wait: hours(rules.wait_min), late: hours(rules.late_min) }) }}
          {{ rules.deduct ? t('cl.d.deduct_on') : t('cl.d.deduct_off') }}</p></div>
      <div class="ox-acts">
        <button class="btn" :aria-label="t('cl.d.prev')" @click="from = addDays(from || todayIn(tz), -7)">‹</button>
        <input v-model="from" type="date" class="day-in" data-testid="cl-day" />
        <button class="btn" :aria-label="t('cl.d.next')" @click="from = addDays(from || todayIn(tz), 7)">›</button>
        <button v-if="from !== todayIn(tz)" class="btn" @click="from = todayIn(tz)">{{ t('bk.today') }}</button>
        <button v-if="canPlan && items.length" class="btn primary" data-testid="cl-plan" @click="plan()">+ {{ t('cl.d.plan') }}</button>
      </div>
    </div>
    <div v-if="error" class="banner bad" data-testid="cl-error">{{ error }}</div>
    <div v-if="note" class="banner ok" data-testid="cl-note">{{ note }}</div>
    <div v-if="week && !items.length" class="ox-panel ox-tip">{{ t('cl.d.no_items') }}
      <router-link class="btn small" to="/merchant/menu">{{ t('cl.d.add_item') }}</router-link></div>

    <div class="wrap">
      <div class="grid">
        <section v-for="d in days" :key="d" class="day" :class="{ today: d === todayIn(tz) }">
          <h3>{{ dayLabel(d) }}<button v-if="canPlan && items.length" class="plus" :title="t('cl.d.plan')" @click="plan(d)">+</button></h3>
          <button v-for="c in sessionsOn(d)" :key="c.id" class="sess" :class="{ on: sel === c.id, off: c.cancelled, full: !c.cancelled && c.booked >= c.seats }"
            data-testid="cl-session" :data-name="c.name" :data-time="hm(c.starts_at, tz)" @click="form = null; open(c.id)">
            <b>{{ timeText(c, tz) }}</b>
            <span class="nm">{{ pick(c.name, c.name_en) }}</span>
            <span class="small muted">{{ [c.staff_name, c.room_name].filter(Boolean).join(' · ') }}</span>
            <span v-if="c.cancelled" class="small red">{{ t('cl.d.cancelled') }}</span>
            <span v-else class="small">{{ t('cl.d.fill', { n: c.booked, of: c.seats }) }}<template v-if="c.waiting"> · {{ t('cl.d.waiting_n', { n: c.waiting }) }}</template></span>
          </button>
          <p v-if="!sessionsOn(d).length" class="muted small none">{{ t('cl.d.none') }}</p>
        </section>
      </div>

      <div class="side">
        <!-- putting a class on (排课), or changing one -->
        <div v-if="form" class="ox-panel" data-testid="cl-form">
          <h3>{{ editing ? t('cl.d.edit') : t('cl.d.plan') }}</h3>
          <label v-if="!editing">{{ t('cl.d.class') }}<select v-model.number="form.item_id" data-testid="cl-item">
            <option v-for="it in items" :key="it.id" :value="it.id">{{ pick(it.name, it.name_en) }} · {{ it.minutes }}′ · {{ m(it.price) }}</option></select></label>
          <div v-if="!editing" class="two">
            <label>{{ t('cl.d.day') }}<input v-model="form.day" type="date" data-testid="cl-form-day" /></label>
            <label>{{ t('cl.d.time') }}<input v-model="form.time" type="time" step="300" data-testid="cl-form-time" /></label>
          </div>
          <div class="two">
            <label>{{ desk.staffWord.value || t('cl.d.teacher') }}<select v-model.number="form.staff_id" data-testid="cl-teacher">
              <option v-if="!itemOf(form.item_id)?.staff_need" :value="0">{{ t('cl.d.no_teacher') }}</option>
              <option v-for="p in teachers" :key="p.id" :value="p.id">{{ p.name }}</option></select></label>
            <label>{{ t('cl.d.room') }}<select v-model.number="form.resource_id" data-testid="cl-room">
              <option v-if="!itemOf(form.item_id)?.room_kinds.length" :value="0">{{ t('cl.d.no_room') }}</option>
              <option v-for="r in rooms" :key="r.id" :value="r.id">{{ r.kind }} · {{ r.name }}</option></select></label>
          </div>
          <div class="two">
            <label>{{ t('cl.d.seats') }}<input v-model.number="form.seats" type="number" min="1" max="500" data-testid="cl-seats" /></label>
            <label>{{ t('cl.d.online_seats') }}<input v-model.number="form.online_seats" type="number" min="0" :max="form.seats" data-testid="cl-online" /></label>
          </div>
          <p class="muted small">{{ t('cl.d.online_hint') }}</p>
          <label v-if="!editing">{{ t('cl.d.weeks') }}<select v-model.number="form.weeks" data-testid="cl-weeks">
            <option v-for="n in 12" :key="n" :value="n">{{ n === 1 ? t('cl.d.once') : t('cl.d.weeks_n', { n }) }}</option></select></label>
          <label>{{ t('cl.d.note') }}<input v-model="form.note" maxlength="200" /></label>
          <div v-if="clash.length" class="ox-tip small" data-testid="cl-clash">{{ t('cl.d.clash', { dates: clash.join('、') }) }}
            <button class="btn small" :disabled="busy" data-testid="cl-force" @click="save(true)">{{ t('cl.d.force') }}</button></div>
          <div class="acts">
            <button class="btn" @click="form = null; editing = 0; clash = []">{{ t('bk.cancel') }}</button>
            <button class="btn primary" :disabled="busy || !form.item_id" data-testid="cl-save" @click="save()">{{ t('bk.save') }}</button>
          </div>
        </div>

        <!-- a session's roster -->
        <div v-else-if="cls" class="ox-panel roster" data-testid="cl-panel">
          <div class="h"><b>{{ pick(cls.name, cls.name_en) }}</b><span v-if="cls.cancelled" class="ox-pill bad">{{ t('cl.d.cancelled') }}</span></div>
          <div class="small">{{ dayLabel(dayOf(cls.starts_at, tz)) }} {{ timeText(cls, tz) }}
            · {{ [cls.staff_name, cls.room_name].filter(Boolean).join(' · ') }} · {{ m(cls.price) }}</div>
          <div class="small" data-testid="cl-fill">{{ fill(cls) }}<template v-if="cls.attended"> · {{ t('cl.d.attended_n', { n: cls.attended }) }}</template></div>
          <div v-if="cls.note" class="muted small">{{ cls.note }}</div>
          <div v-if="cls.cancel_reason" class="small red">{{ cls.cancel_reason }}</div>

          <table v-if="inClass.length" class="ox-table" data-testid="cl-roster">
            <tr v-for="s in inClass" :key="s.id" data-testid="cl-seat" :data-status="s.status" :data-name="s.name">
              <td><b>{{ s.name || '—' }}</b><div class="muted small">{{ shopPhone(s.phone) }}<template v-if="s.online"> · {{ t('cl.d.online') }}</template></div>
                <div v-if="s.card" class="small card">{{ t('cl.d.card', { card: s.card, n: s.card_left }) }}</div></td>
              <td><span class="ox-pill" :class="seatTone(s.status)">{{ seatText(s.status) }}</span>
                <div v-if="s.paid" class="small ok">{{ s.pack_paid ? t('cl.d.paid_card') : t('cl.d.paid') }}</div></td>
              <td class="acts">
                <template v-if="s.status === 'booked' && !cls.cancelled">
                  <button class="btn small primary" :disabled="busy" data-testid="cl-arrive" @click="order(s, 'arrive')">{{ t('cl.d.arrive') }}</button>
                  <button v-if="missable" class="btn small" :disabled="busy" data-testid="cl-miss" @click="order(s, 'no-show')">{{ t('cl.d.miss') }}</button>
                  <button v-if="!started" class="btn small" :disabled="busy" data-testid="cl-give-up" @click="giveUp(s)">{{ t('cl.d.give_up') }}</button>
                </template>
                <button v-if="s.status === 'attended' && !s.paid" class="btn small" data-testid="cl-pay" @click="panelId = s.order_id ?? 0">{{ t('cl.d.pay') }}</button>
              </td>
            </tr>
          </table>
          <p v-else class="muted small">{{ t('cl.d.empty') }}</p>

          <div v-if="waiting.length" class="sub">
            <b class="small">{{ t('cl.d.waitlist', { n: waiting.length }) }}</b>
            <div v-for="(s, i) in waiting" :key="s.id" class="wrow" data-testid="cl-wait" :data-name="s.name">
              <span>{{ i + 1 }}. {{ s.name || shopPhone(s.phone) }} <span class="muted small">{{ shopPhone(s.phone) }}<template v-if="s.online"> · {{ t('cl.d.online') }}</template></span></span>
              <button class="btn small" :disabled="busy" @click="giveUp(s)">{{ t('cl.d.unwait') }}</button>
            </div>
          </div>
          <details v-if="gone.length" class="sub">
            <summary class="small">{{ t('cl.d.gone', { n: gone.length }) }}</summary>
            <div v-for="s in gone" :key="s.id" class="wrow small" data-testid="cl-gone" :data-status="s.status" :data-name="s.name">
              <span>{{ s.name || s.phone }} · {{ seatText(s.status) }}<template v-if="s.forfeited"> · {{ t('cl.d.forfeited', { amount: m(s.forfeited) }) }}</template></span>
              <button v-if="s.status === 'no_show'" class="btn small" :disabled="busy" data-testid="cl-undo-miss" @click="order(s, 'undo-no-show')">{{ t('cl.d.undo_miss') }}</button>
            </div>
          </details>

          <!-- adding someone -->
          <div v-if="adding" class="sub add" data-testid="cl-add">
            <div class="two">
              <div class="pf">{{ t('cl.d.phone') }}<PhoneInput ref="phoneBox" v-model="guest.phone" required :country="storeCountry()" :label="t('cl.d.phone')" testid="cl-add-phone" /></div>
              <label>{{ t('cl.d.name') }}<input v-model="guest.name" maxlength="80" data-testid="cl-add-name" /></label>
            </div>
            <div class="ox-chips"><button v-for="x in SOURCES" :key="x" :class="{ on: guest.source === x }" @click="guest.source = x">{{ t('vo.src.' + x) }}</button></div>
            <div class="acts">
              <button class="btn" @click="adding = false; full = false">{{ t('bk.cancel') }}</button>
              <template v-if="full">
                <button class="btn" :disabled="busy" data-testid="cl-add-wait" @click="add('wait')">{{ t('cl.d.add_wait') }}</button>
                <button class="btn" :disabled="busy" data-testid="cl-add-force" @click="add('force')">{{ t('cl.d.add_force') }}</button>
              </template>
              <button v-else class="btn primary" :disabled="busy || !guest.phone" data-testid="cl-add-go" @click="add('')">{{ t('cl.d.add_go') }}</button>
            </div>
          </div>

          <div v-if="!cls.cancelled" class="acts foot">
            <button v-if="!over && !adding" class="btn small" data-testid="cl-add-open" @click="adding = true; full = false">+ {{ t('cl.d.add') }}</button>
            <button v-if="missable && inClass.some(s => s.status === 'booked')" class="btn small" :disabled="busy" data-testid="cl-no-shows" @click="noShows">{{ t('cl.d.no_shows') }}</button>
            <button v-if="toPay.length" class="btn small primary" :disabled="busy" data-testid="cl-card-pay" @click="cardPay">{{ t('cl.d.card_pay') }}</button>
            <button v-if="canPlan && !over" class="btn small" data-testid="cl-edit" @click="edit">{{ t('cl.d.edit') }}</button>
            <button v-if="canPlan && !started" class="btn small danger" :disabled="busy" data-testid="cl-cancel" @click="cancelClass">{{ t('cl.d.cancel') }}</button>
          </div>
        </div>
        <div v-else class="ox-panel muted small">{{ t('cl.d.pick') }}</div>

        <ServiceOrderPanel v-if="panelId" :id="panelId" :key="panelId" :desk="desk" :tz="tz" @changed="changed" @close="panelId = 0" />
      </div>
    </div>
  </div>
</template>

<style scoped>
.day-in { width: auto; }
.wrap { display: grid; grid-template-columns: minmax(0, 1fr) 400px; gap: 14px; align-items: start; }
@media (max-width: 1100px) { .wrap { grid-template-columns: 1fr; } }
.grid { display: grid; grid-template-columns: repeat(7, minmax(0, 1fr)); gap: 8px; }
@media (max-width: 900px) { .grid { grid-template-columns: 1fr; } }
.day { background: var(--paper, #fff); border: 1px solid var(--line); border-radius: 12px; padding: 8px; display: grid; gap: 6px; align-content: start; min-height: 120px; }
.day.today { border-color: var(--brand); }
.day h3 { font-size: 13px; margin: 0; display: flex; justify-content: space-between; align-items: center; }
.plus { border: 0; background: none; color: var(--brand); font-size: 18px; cursor: pointer; padding: 0 4px; }
.sess { text-align: start; display: grid; gap: 2px; border: 1px solid #ecd6a6; background: #fbf5e8; border-radius: 10px; padding: 8px; font: inherit; color: inherit; cursor: pointer; }
.sess.on { outline: 2px solid var(--brand); }
.sess.full { background: #fde8e6; border-color: #f3b8b1; }
.sess.off { opacity: .55; text-decoration: line-through; }
.sess .nm { font-weight: 600; font-size: 13px; }
.none { margin: 4px 0; }
.side { display: grid; gap: 12px; }
.side label, .side .pf { display: grid; gap: 4px; margin-bottom: 8px; }
.two { display: grid; grid-template-columns: 1fr 1fr; gap: 0 10px; }
.acts { display: flex; gap: 6px; flex-wrap: wrap; justify-content: flex-end; align-items: center; }
.roster { display: grid; gap: 8px; }
.h { display: flex; gap: 8px; align-items: center; justify-content: space-between; font-size: 17px; }
.roster td { padding: 6px 4px; vertical-align: top; }
.sub { border-top: 1px dashed var(--line); padding-top: 8px; display: grid; gap: 6px; }
.wrow { display: flex; justify-content: space-between; align-items: center; gap: 6px; }
.card { color: #8a5a00; }
.ok { color: #1f7a3f; }
.red { color: #b42318; }
.foot { border-top: 1px solid var(--line); padding-top: 8px; }
summary { cursor: pointer; }
</style>
