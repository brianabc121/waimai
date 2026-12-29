<script setup lang="ts">
// 预约日历 (docs/BOOKING_DESIGN.md §8.1, effect picture 03): a column for
// each person who works that day, their bookings as blocks (the wait in the
// middle striped: they can take someone else then), tidying and time off in
// grey, a red line for now; on the right who is here, who is late and who
// comes next. A block opens the order; an empty spot books or locks it.
// A store with rooms and beds can look at them instead (按房间, SERVICE_DESIGN.md §5.3).
import { computed, onMounted, ref, watch } from 'vue'
import { useEvery, useLive } from '../../live'
import { useRoute, useRouter } from 'vue-router'
import { del, get, post } from '../../api'
import { t } from '../../i18n'
import { latest } from '../../retry'
import { session } from '../../session'
import type { Order } from '../../types'
import './classStrings'
import '../request/strings'
import { addDays, atZone, clockOf, dayLabel, hm, minOfDay, serviceLines, spanText, svcStatusText, todayIn, type BoardBusy, type ServiceBoard } from '../../service'
import { useDesk } from './desk'
import ServiceOrderPanel from './ServiceOrderPanel.vue'
import StaffBookSheet from './StaffBookSheet.vue'

const route = useRoute(), router = useRouter()
const desk = useDesk()
const day = ref(String(route.query.day || ''))
const view = ref<'staff' | 'rooms'>(route.query.view === 'rooms' ? 'rooms' : 'staff')
const board = ref<ServiceBoard | null>(null), error = ref('')
const tz = computed(() => board.value?.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone)
// only the last day asked for: an earlier one's bookings, come late, stood
// under it until the next hint (review bea0966 F06…F11a-9)
const loads = latest()
async function load() {
  if (!session.branchId) return
  const mine = loads.next()
  try {
    const b = await get<ServiceBoard>(`${desk.base.value}/service-board?day=${day.value}`)
    if (!mine()) return
    board.value = b
    if (!day.value) day.value = b.day
    error.value = ''
  } catch (e) { if (mine()) error.value = (e as Error).message }
}
const now = ref(Date.now())
onMounted(() => void desk.load())
useEvery(30000, () => { now.value = Date.now() })
useLive(() => `${desk.base.value}/events`, async () => {
  await load()
  if (error.value) throw new Error(error.value)
}, { quiet: true, told: true })
watch(day, d => { void router.replace({ query: { ...route.query, day: d } }); void load() })
watch(view, v => { void router.replace({ query: { ...route.query, view: v === 'rooms' ? 'rooms' : undefined } }) })
const today = computed(() => todayIn(tz.value))

// ---- the grid ----
const PX = 1.1 // pixels a minute
const range = computed(() => {
  const open = board.value?.open ?? [[540, 1260]]
  let from = Math.min(...open.map(s => s[0])), to = Math.max(...open.map(s => s[1]))
  for (const s of board.value?.staff ?? []) for (const h of s.hours) { from = Math.min(from, h[0]); to = Math.max(to, h[1]) }
  if (to - from >= 1440 || to <= from) { from = 480; to = 1320 }
  return [Math.floor(from / 60) * 60, Math.ceil(to / 60) * 60] as const
})
const hours = computed(() => { const out: number[] = []; for (let h = range.value[0]; h < range.value[1]; h += 60) out.push(h); return out })
const height = computed(() => (range.value[1] - range.value[0]) * PX)
const ordersById = computed(() => new Map<number, Order>((board.value?.orders ?? []).map(o => [o.id, o])))
const columns = computed(() => (board.value?.staff ?? []).filter(s => s.hours.length || (board.value?.busy ?? []).some(b => b.staff_id === s.id)))
function place(b: BoardBusy) {
  const from = Math.max(range.value[0], dayOfIso(b.from) < day.value ? 0 : minOfDay(b.from, tz.value))
  const to = Math.min(range.value[1], dayOfIso(b.to) > day.value ? 1440 : minOfDay(b.to, tz.value))
  return { top: (from - range.value[0]) * PX + 'px', height: Math.max(14, (to - from) * PX) + 'px' }
}
const dayOfIso = (iso: string) => new Date(iso).toLocaleDateString('en-CA', { timeZone: tz.value })
// a block outside the hours shown (tidying moved up to now, early in the morning) is left out
const shown = (b: BoardBusy) => (dayOfIso(b.to) > day.value || minOfDay(b.to, tz.value) > range.value[0]) &&
  (dayOfIso(b.from) < day.value || minOfDay(b.from, tz.value) < range.value[1])
const blocksOf = (staffId: number) => (board.value?.busy ?? []).filter(b => b.staff_id === staffId && shown(b))
// ---- by room: a column for each room or bed in use, the store's hours ----
const roomCols = computed(() => (board.value?.rooms ?? []).flatMap(k => k.resources.filter(r => r.active).map(r => ({ id: r.id, name: r.name, kind: k.name }))))
const byRoom = computed(() => view.value === 'rooms' && roomCols.value.length > 0)
const roomBlocks = (id: number) => (board.value?.busy ?? []).filter(b => b.resource_id === id && shown(b))
const offHours = (hrs: [number, number][]) => {
  // the stretches of the grid the person does not work
  const out: [number, number][] = []
  let at = range.value[0]
  for (const h of [...hrs].sort((a, b) => a[0] - b[0])) { if (h[0] > at) out.push([at, h[0]]); at = Math.max(at, h[1]) }
  if (at < range.value[1]) out.push([at, range.value[1]])
  return out
}
const orderOf = (b: BoardBusy) => b.order_id ? ordersById.value.get(b.order_id) : undefined
const lineOf = (b: BoardBusy) => orderOf(b)?.items.find(i => i.id === b.line_id)
// a booking the person cannot keep: they are on leave then (docs/STAFF_REQUEST_DESIGN.md §6.4)
const onLeave = (b: BoardBusy) => (b.kind === 'do' || b.kind === 'stay') && (board.value?.busy ?? []).some(x => x.kind === 'leave' && x.staff_id === b.staff_id &&
  Date.parse(x.from) < Date.parse(b.to) && Date.parse(x.to) > Date.parse(b.from))
function tone(b: BoardBusy) {
  if (b.kind === 'leave') return 'leave'
  if (b.kind === 'lock') return 'lock'
  if (b.kind === 'tidy') return 'tidy'
  if (b.kind === 'class') return 'class'
  const o = orderOf(b), st = o?.service?.status ?? ''
  if (lineOf(b)?.svc?.status === 'in_service') return 'serving'
  if (lineOf(b)?.svc?.status === 'done' || st === 'done') return 'done'
  if (st === 'booked' && o && new Date(o.service!.starts_at).getTime() + 15 * 60000 < now.value) return 'late'
  return st
}
const nowTop = computed(() => day.value !== today.value ? -1 : (minOfDay(new Date(now.value).toISOString(), tz.value) - range.value[0]) * PX)

// ---- clicking ----
const picked = ref(0)
const spot = ref<{ staffId: number; min: number; x: number; y: number } | null>(null)
function clickColumn(e: MouseEvent, staffId: number) {
  const r = (e.currentTarget as HTMLElement).getBoundingClientRect()
  const step = desk.setup.value?.settings.slot_min || 15
  const min = range.value[0] + Math.floor((e.clientY - r.top) / PX / step) * step
  spot.value = { staffId, min, x: e.clientX, y: e.clientY }
}
function openBlock(b: BoardBusy) {
  if (b.order_id) { picked.value = b.order_id; return }
  if (b.kind === 'leave' && b.request_id) { void router.push({ path: '/merchant/requests', query: { id: b.request_id } }); return }
  // a class: its roster is on the timetable
  if (b.kind === 'class' && b.class_id) { void router.push({ path: '/merchant/classes', query: { day: day.value, id: b.class_id } }); return }
  if (b.kind === 'lock' && confirm(t('bk.cal.unlock', { span: hm(b.from, tz.value) + '–' + hm(b.to, tz.value) }))) {
    void del(`${desk.base.value}/service-locks/${b.id}`).then(load).catch(e => { error.value = (e as Error).message })
  }
}
const sheet = ref<{ day: string; time: string; staffId: number } | null>(null)
function bookHere() { if (spot.value) sheet.value = { day: day.value, time: clockOf(spot.value.min), staffId: spot.value.staffId }; spot.value = null }
async function lockHere() {
  if (!spot.value) return
  const s = spot.value; spot.value = null
  const note = prompt(t('bk.cal.lock_note'), t('bk.cal.lock_default'))
  if (note === null) return
  const mins = Number(prompt(t('bk.cal.lock_minutes'), '60'))
  if (!mins) return
  try {
    await post(`${desk.base.value}/service-locks`, { staff_id: s.staffId, from: atZone(day.value, clockOf(s.min), tz.value),
      to: atZone(day.value, clockOf(Math.min(1440, s.min + mins)), tz.value), note })
    await load()
  } catch (e) { error.value = (e as Error).message }
}
function booked(id: number) { sheet.value = null; picked.value = id; void load() }

// ---- the side: today ----
const orders = computed(() => board.value?.orders ?? [])
const live = computed(() => orders.value.filter(o => !['cancelled', 'no_show'].includes(o.service?.status ?? '')))
const here = computed(() => orders.value.filter(o => o.service?.status === 'arrived'))
const late = computed(() => orders.value.filter(o => o.service?.status === 'booked' && new Date(o.service.starts_at).getTime() + 15 * 60000 < now.value))
const next = computed(() => orders.value.filter(o => o.service?.status === 'booked' || o.service?.status === 'pending')
  .filter(o => { const s = new Date(o.service!.starts_at).getTime(); return s >= now.value - 15 * 60000 && s < now.value + 3600000 }))
const what = (o: Order) => serviceLines(o).map(i => i.name + (i.svc?.staff_name ? ' · ' + i.svc.staff_name : '')).join('，')
</script>

<template>
  <div class="ox warm">
    <div class="page ox-page" data-testid="svc-calendar">
      <div class="ox-head">
        <div><h1>{{ t('bk.cal.nav') }}</h1><p class="ox-sub">{{ t('bk.cal.sub') }}</p></div>
        <div class="ox-acts">
          <button class="btn" @click="day = addDays(day || today, -1)">‹</button>
          <button class="btn" @click="day = today">{{ t('bk.today') }}</button>
          <button class="btn" data-testid="cal-next" @click="day = addDays(day || today, 1)">›</button>
          <b class="dl">{{ day ? dayLabel(day) : '' }}</b>
          <div v-if="roomCols.length" class="ox-chips" data-testid="cal-view">
            <button :class="{ on: !byRoom }" data-testid="cal-view-staff" @click="view = 'staff'">{{ t('bk.cal.by_staff', { word: board?.staff_word || t('bk.staff_word') }) }}</button>
            <button :class="{ on: byRoom }" data-testid="cal-view-rooms" @click="view = 'rooms'">{{ t('bk.cal.by_room') }}</button></div>
          <router-link class="btn" to="/merchant/service-orders">{{ t('bk.cal.list') }}</router-link>
          <button class="btn primary" data-testid="cal-new" @click="sheet = { day, time: '', staffId: 0 }">+ {{ t('bk.new') }}</button>
        </div>
      </div>
      <div v-if="error" class="banner bad">{{ error }}</div>
      <div class="wrap" :class="{ open: !!picked }">
        <div class="ox-panel flush grid" data-testid="cal-grid">
          <div v-if="byRoom" class="cols" :style="{ '--n': roomCols.length }">
            <div class="axis"><div class="ch"></div>
              <div class="tl" :style="{ height: height + 'px' }"><span v-for="h in hours" :key="h" :style="{ top: (h - range[0]) * PX + 'px' }">{{ clockOf(h) }}</span></div></div>
            <div v-for="r in roomCols" :key="r.id" class="col" data-testid="cal-col" :data-room="r.name">
              <div class="ch"><i class="av room">{{ r.kind.slice(0, 1) }}</i><div><b>{{ r.name }}</b><div class="muted small">{{ r.kind }}</div></div></div>
              <div class="tl body" :style="{ height: height + 'px' }">
                <div v-for="(o, i) in offHours(board?.open ?? [])" :key="'off' + i" class="off" :style="{ top: (o[0] - range[0]) * PX + 'px', height: (o[1] - o[0]) * PX + 'px' }"></div>
                <!-- a room is taken for the guest's whole stay: not striped like a person's wait -->
                <button v-for="b in roomBlocks(r.id)" :key="b.id" class="blk" :class="[tone(b), b.kind === 'stay' ? '' : b.kind]" :style="place(b)" data-testid="cal-block" :data-kind="b.kind"
                  @click.stop="openBlock(b)">
                  <template v-if="b.kind === 'lock'">{{ b.note || t('bk.cal.locked') }}</template>
                  <template v-else-if="b.kind === 'tidy'">{{ t('bk.cal.tidy') }}</template>
                  <template v-else-if="b.kind === 'class'"><b>{{ b.note }}</b><span>{{ t('cl.d.nav') }}</span></template>
                  <template v-else-if="orderOf(b)"><b>{{ orderOf(b)!.customer_name || t('bk.walkin_guest') }}</b>
                    <span>{{ lineOf(b)?.name }}<template v-if="lineOf(b)?.svc?.staff_name"> · {{ lineOf(b)?.svc?.staff_name }}</template> · {{ svcStatusText(orderOf(b)!.service!.status) }}</span></template>
                </button>
                <div v-if="nowTop >= 0 && nowTop <= height" class="now" :style="{ top: nowTop + 'px' }"></div>
              </div>
            </div>
          </div>
          <div v-else class="cols" :style="{ '--n': columns.length }">
            <div class="axis"><div class="ch"></div>
              <div class="tl" :style="{ height: height + 'px' }"><span v-for="h in hours" :key="h" :style="{ top: (h - range[0]) * PX + 'px' }">{{ clockOf(h) }}</span></div></div>
            <div v-for="s in columns" :key="s.id" class="col" data-testid="cal-col" :data-staff="s.name">
              <div class="ch"><i class="av" :style="{ background: s.color || '#9a3b2e' }">{{ s.name.slice(0, 1) }}</i>
                <div><b>{{ s.name }}</b> <span v-if="s.level_name" class="ox-tag gold">{{ s.level_name }}</span>
                  <div class="muted small">{{ s.hours.length ? s.hours.map(spanText).join(' ') : t('bk.day_off') }}<template v-if="s.note"> · {{ s.note }}</template></div></div></div>
              <div class="tl body" :style="{ height: height + 'px' }" @click.self="clickColumn($event, s.id)">
                <div v-for="(o, i) in offHours(s.hours)" :key="'off' + i" class="off" :style="{ top: (o[0] - range[0]) * PX + 'px', height: (o[1] - o[0]) * PX + 'px' }"></div>
                <button v-for="b in blocksOf(s.id)" :key="b.id" class="blk" :class="[tone(b), b.kind, { reassign: onLeave(b) }]" :style="place(b)" data-testid="cal-block" :data-kind="b.kind"
                  @click.stop="openBlock(b)">
                  <span v-if="onLeave(b)" class="rq-tag" data-testid="cal-reassign">{{ t('rq.cal.reassign') }}</span>
                  <template v-if="b.kind === 'leave'"><b>{{ t('rq.cal.leave') }}</b><span>{{ b.note }}</span></template>
                  <template v-else-if="b.kind === 'lock'">{{ b.note || t('bk.cal.locked') }}</template>
                  <template v-else-if="b.kind === 'tidy'">{{ t('bk.cal.tidy') }}</template>
                  <template v-else-if="b.kind === 'class'"><b>{{ b.note }}</b><span>{{ t('cl.d.nav') }}</span></template>
                  <template v-else-if="orderOf(b)"><b>{{ orderOf(b)!.customer_name || t('bk.walkin_guest') }}</b><template v-if="lineOf(b)?.svc?.staff_chosen"> · {{ t('bk.chosen') }}</template>
                    <span>{{ lineOf(b)?.name }}<template v-if="b.kind === 'stay'"> · {{ t('bk.cal.wait') }}</template> · {{ svcStatusText(orderOf(b)!.service!.status) }}</span></template>
                </button>
                <div v-if="nowTop >= 0 && nowTop <= height" class="now" :style="{ top: nowTop + 'px' }"></div>
              </div>
            </div>
            <div v-if="!columns.length" class="ox-empty empty" data-testid="cal-empty">{{ t('bk.cal.nobody') }} <router-link to="/merchant/schedule">{{ t('bk.sch.nav') }} ›</router-link></div>
          </div>
          <div class="legend muted small">
            <span v-for="x in ['booked', 'pending', 'arrived', 'serving', 'done', 'late', 'stay', 'tidy', 'lock']" :key="x"><i class="sw" :class="x"></i>{{ t('bk.cal.lg.' + x) }}</span>
          </div>
        </div>
        <ServiceOrderPanel v-if="picked" :id="picked" :key="picked" :desk="desk" :tz="tz" @changed="load" @close="picked = 0" />
        <aside v-else class="side">
          <div class="ox-panel"><h3>{{ day === today ? t('bk.today') : dayLabel(day) }}</h3>
            <div class="nums"><span><b>{{ live.length }}</b> {{ t('bk.cal.n_booked') }}</span><span><b>{{ here.length }}</b> {{ t('bk.st.arrived') }}</span>
              <span><b class="red">{{ orders.filter(o => o.service?.status === 'no_show').length }}</b> {{ t('bk.st.no_show') }}</span></div></div>
          <div class="ox-panel"><h3>{{ t('bk.cal.here') }}</h3>
            <button v-for="o in here" :key="o.id" class="row" @click="picked = o.id"><b>{{ hm(o.service?.starts_at, tz) }}</b><span>{{ o.customer_name || t('bk.walkin_guest') }}<small>{{ what(o) }}</small></span></button>
            <div v-if="!here.length" class="muted small">{{ t('bk.cal.none') }}</div></div>
          <div v-if="late.length" class="ox-panel late" data-testid="cal-late"><h3>{{ t('bk.cal.late') }}</h3>
            <button v-for="o in late" :key="o.id" class="row" @click="picked = o.id"><b>{{ hm(o.service?.starts_at, tz) }}</b><span>{{ o.customer_name }}<small>{{ what(o) }}</small></span></button></div>
          <div class="ox-panel"><h3>{{ t('bk.cal.next') }}</h3>
            <button v-for="o in next" :key="o.id" class="row" @click="picked = o.id"><b>{{ hm(o.service?.starts_at, tz) }}</b><span>{{ o.customer_name }}<small>{{ what(o) }}</small></span></button>
            <div v-if="!next.length" class="muted small">{{ t('bk.cal.none') }}</div></div>
        </aside>
      </div>
    </div>
    <div v-if="spot" class="spot-mask" @click.self="spot = null">
      <div class="spot" :style="{ left: spot.x + 'px', top: spot.y + 'px' }" data-testid="cal-spot">
        <b>{{ clockOf(spot.min) }}</b>
        <button class="btn small primary" data-testid="cal-spot-book" @click="bookHere">{{ t('bk.new') }}</button>
        <button class="btn small" data-testid="cal-spot-lock" @click="lockHere">{{ t('bk.cal.lock') }}</button>
      </div>
    </div>
    <StaffBookSheet v-if="sheet" :desk="desk" mode="new" :at="sheet.time ? sheet : null" :tz="tz" :currency="desk.store.value?.branch.currency ?? 'PHP'" @close="sheet = null" @done="booked" />
  </div>
</template>

<style scoped>
.dl { white-space: nowrap; }
.wrap { display: grid; grid-template-columns: minmax(0, 1fr) 300px; gap: 14px; align-items: start; }
.wrap.open { grid-template-columns: minmax(0, 1.4fr) minmax(320px, 1fr); }
.grid { overflow-x: auto; }
.cols { display: grid; grid-template-columns: 56px repeat(var(--n), minmax(150px, 1fr)); min-width: calc(56px + var(--n) * 150px); position: relative; }
.ch { height: 58px; display: flex; gap: 8px; align-items: center; padding: 8px; border-bottom: 1px solid var(--line); background: var(--head-bg); }
.av { width: 30px; height: 30px; border-radius: 50%; color: #fff; font-style: normal; display: grid; place-items: center; font-weight: 700; flex: none; }
.av.room { border-radius: 8px; background: #6f5a4b; font-size: 12px; }
.tl { position: relative; }
.axis .tl span { position: absolute; inset-inline-end: 6px; font-size: 11.5px; color: var(--muted); transform: translateY(-50%); }
.col { border-inline-start: 1px solid #f0e6d8; }
.body { cursor: copy; background-image: repeating-linear-gradient(to bottom, #f3ebdf 0 1px, transparent 1px 66px); }
.off { position: absolute; inset-inline: 0; background: repeating-linear-gradient(45deg, #f4efe6 0 6px, #ece4d6 6px 8px); pointer-events: none; }
.blk { position: absolute; inset-inline: 4px; border-radius: 6px; border: 0; border-inline-start: 4px solid #d6a23a; background: #fdf3df; text-align: start; padding: 3px 6px;
  font: inherit; font-size: 12.5px; overflow: hidden; cursor: pointer; display: grid; align-content: start; color: #3b2418; }
.blk span { color: #6f5a4b; font-size: 12px; }
.blk.pending { border-style: dashed; border-width: 1px 1px 1px 4px; }
.blk.arrived { border-color: #2f7a2a; background: #e6f2e2; }
.blk.serving { background: #9a2b1e; border-color: #6d1c12; color: #fff; } .blk.serving span { color: #fde8e2; }
.blk.done { background: #efe9e1; border-color: #bdb2a6; }
.blk.late { background: #fdf0d5; border-color: #e09a1b; }
.blk.stay { background-image: repeating-linear-gradient(45deg, rgba(255,255,255,.55) 0 6px, transparent 6px 12px); }
.blk.tidy, .blk.lock { background: #e9e3da; border-color: #b9ada0; color: #6f5a4b; }
.blk.class { background: #e8eef8; border-color: #3d5a8a; }
.blk.leave { background: repeating-linear-gradient(45deg, #efe9fb 0 8px, #e3daf7 8px 16px); border-color: #7c5cc4; color: #4b2f99; z-index: 0; }
.blk.reassign { outline: 2px solid var(--bad); z-index: 2; }
.blk .rq-tag { float: inline-end; background: var(--bad); color: #fff; border-radius: 4px; padding: 0 4px; font-size: 11px; font-weight: 700; }
.blk.no_show { background: #fbe3df; border-color: #b42318; }
.now { position: absolute; inset-inline: 0; height: 2px; background: #d93025; pointer-events: none; }
.empty { grid-column: 2 / -1; }
.legend { display: flex; flex-wrap: wrap; gap: 12px; padding: 10px 12px; }
.sw { display: inline-block; width: 12px; height: 12px; border-radius: 3px; margin-inline-end: 4px; vertical-align: -2px; background: #fdf3df; border-inline-start: 3px solid #d6a23a; }
.sw.pending { border: 1px dashed #d6a23a; } .sw.arrived { background: #e6f2e2; border-color: #2f7a2a; } .sw.serving { background: #9a2b1e; }
.sw.done { background: #efe9e1; } .sw.late { background: #fdf0d5; border-color: #e09a1b; }
.sw.stay { background-image: repeating-linear-gradient(45deg, #fff 0 3px, #fdf3df 3px 6px); } .sw.tidy, .sw.lock { background: #e9e3da; border-color: #b9ada0; }
.side { display: grid; gap: 12px; }
.side h3 { margin: 0 0 8px; }
.nums { display: flex; gap: 14px; flex-wrap: wrap; } .nums b { font-size: 22px; } .nums .red { color: var(--brand); }
.row { display: flex; gap: 10px; width: 100%; border: 0; background: none; text-align: start; padding: 6px 0; font: inherit; cursor: pointer; border-bottom: 1px solid #f3ebdf; }
.row span { display: grid; } .row small { color: var(--muted); }
.late { border-color: #f1d9a6; background: #fffaf0; }
.spot-mask { position: fixed; inset: 0; z-index: 50; }
.spot { position: fixed; transform: translate(-50%, 8px); background: #fff; border: 1px solid var(--line); border-radius: 10px; padding: 8px; display: flex; gap: 6px; align-items: center; box-shadow: 0 6px 20px rgba(0,0,0,.12); }
@media (max-width: 1100px) { .wrap, .wrap.open { grid-template-columns: minmax(0, 1fr); } }
</style>
