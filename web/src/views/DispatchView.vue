<script setup lang="ts">
// The dispatch desk (docs/DISPATCH_DESIGN.md, mockup 01–04, 08): delivery
// orders in three columns, still being made, packed and waiting for a rider,
// on the road; the riders in turn on top. A rider is given only a packed
// order (§7.3). Nothing here works out money: what is due at the door is the
// order's own "due" from the server.
import { seqText } from '../seq'
import '../seqWords'
import '../handoffWords'
import { computed, defineAsyncComponent, ref, watch } from 'vue'
import { ApiError, api, get, post } from '../api'
import { money, t, toMinor, whenText } from '../i18n'
import { useLive } from '../live'
import { useNow } from '../now'
import { stableKey } from '../retry'
import { can, currentRole, session } from '../session'
import { tones } from '../tones'
import type { DispatchBoard, Order, QueuedRider } from '../types'
import { columnOf, hm, lateness, minsFrom, riderWarnings } from '../dispatch'
import { addrMarked, oldAddrText, otherMarked, riderUnseen } from '../orderEdit'
import { pendingAddon } from '../addon'
import { addrText } from '../place'
import '../orderFields'
import OrderEditPanel from './OrderEditPanel.vue'
import DispatchBack from './DispatchBack.vue'
import DispatchCourier from './DispatchCourier.vue'
import DispatchFloat from './DispatchFloat.vue'
import { whenBack } from '../riderFloat'
import HandoffCheckSheet from './HandoffCheckSheet.vue'
import { useHandoffCheck, type Digits } from '../handoffStaff'
import type { StoppedTry } from '../types'
import type { StoreHQSettings } from '../hqSettings'
import '../hqSettings' // the head office's lock texts
import '../orders'

const PlatformOrderView = defineAsyncComponent(() => import('./PlatformOrderView.vue'))

const bid = session.branchId!
const board = ref<DispatchBoard | null>(null)
const error = ref('')
const toast = ref('')
let toastTimer: number | undefined
function say(s: string) {
  toast.value = s
  clearTimeout(toastTimer)
  toastTimer = window.setTimeout(() => { toast.value = '' }, 5000)
}
const now = useNow(15000)

async function load() {
  board.value = await get<DispatchBoard>(`/merchant/branches/${bid}/dispatch`)
}
const { online, refreshNow } = useLive(() => `/merchant/branches/${bid}/events`, load)

const orders = computed(() => board.value?.orders ?? [])
const tz = computed(() => orders.value[0]?.timezone)
const promise = (o: Order) => board.value?.promise[String(o.id)]
const at = (o: Order) => new Date(promise(o) ?? o.created_at).getTime()
const late = (o: Order) => { void now.value; return lateness(promise(o), Date.now()) }
const lateBy = (o: Order) => Math.max(1, Math.ceil((Date.now() - at(o)) / 60000))
const atStore = computed(() => new Set(board.value?.at_store ?? []))

// ---- the columns (§6) ----
const col = (c: string) => orders.value.filter(o => { void now.value; return columnOf(o, Date.now()) === c })
const isPlatform = (o: Order) => o.order_type === 'platform' && o.platform?.pickup === 'rider'
const unassigned = (o: Order) => !o.delivery && !isPlatform(o) && o.fulfillment_status === 'awaiting_handoff'
const failed = (o: Order) => o.fulfillment_status === 'delivery_failed'
const left = computed(() => col('left').sort((a, b) => at(a) - at(b)))
const later = computed(() => col('later').sort((a, b) => new Date(a.release_at!).getTime() - new Date(b.release_at!).getTime()))
const mid = computed(() => col('mid').sort((a, b) => Number(unassigned(b)) - Number(unassigned(a)) || at(a) - at(b)))
const right = computed(() => col('right'))
const tripStart = (o: Order) => new Date(o.handed_off_at ?? o.delivery?.picked_up_at ?? o.created_at).getTime()
// on the road, by rider, or by outside courier (§20; ids below 0): the one who left first on top
const courierOf = (o: Order) => board.value?.couriers?.[String(o.id)]
type Group = { id: number; name: string; phone: string; orders: Order[]; courier?: string; fee: number }
const rightFor = ref(0)
const groups = computed(() => {
  const m = new Map<string, Group>(), services: string[] = []
  for (const o of right.value) {
    const c = courierOf(o)
    let key: string, g: Group
    if (c) {
      if (!services.includes(c.service)) services.push(c.service)
      key = 'c:' + c.service
      g = m.get(key) ?? { id: -(services.indexOf(c.service) + 1), name: t('dsp.cr.group', { s: c.service }), phone: '', orders: [], courier: c.service, fee: 0 }
      g.fee += c.fee
    } else {
      const id = o.delivery?.rider_id ?? 0
      key = 'r:' + id
      g = m.get(key) ?? { id, name: o.delivery?.rider_name ?? '', phone: o.delivery?.rider_phone ?? '', orders: [], fee: 0 }
    }
    g.orders.push(o); m.set(key, g)
  }
  const out = [...m.values()]
  for (const g of out) g.orders.sort((a, b) => tripStart(a) - tripStart(b))
  return out.sort((a, b) => tripStart(a.orders[0]) - tripStart(b.orders[0]))
})
const shownGroups = computed(() => rightFor.value ? groups.value.filter(g => g.id === rightFor.value) : groups.value)
watch(groups, gs => { if (rightFor.value && !gs.some(g => g.id === rightFor.value)) rightFor.value = 0 })

const lateCount = computed(() => [...left.value, ...mid.value, ...right.value].filter(o => late(o) === 'late').length)
const unassignedCount = computed(() => mid.value.filter(unassigned).length)
const midLate = computed(() => mid.value.filter(o => late(o) === 'late').length)
const rightLate = computed(() => right.value.filter(o => late(o) === 'late').length)

// what the row says: time since accepted, packed, left
const since = (o: Order, c: 'left' | 'mid' | 'right') => {
  void now.value
  return minsFrom(c === 'left' ? o.accepted_at : c === 'mid' ? (o.packed_at ?? o.accepted_at) : (o.handed_off_at ?? o.delivery?.picked_up_at), Date.now())
}
const live = (o: Order) => o.items.filter(i => i.prep_status !== 'cancelled' && i.prep_status !== 'voided')
const readyN = (o: Order) => live(o).filter(i => i.prep_status === 'ready').length
const rushed = (o: Order) => o.items.some(i => i.rush_at)
const paidUp = (o: Order) => (o.due ?? 0) <= 0 || o.payment_status === 'paid'
const unseenAssign = (o: Order) => { void now.value; return !!o.delivery && o.delivery.status === 'assigned' && !o.delivery.seen_at && Date.now() - new Date(o.delivery.assigned_at).getTime() > 120000 }

// ---- riders (§6.2, §7.2) ----
const riders = computed(() => board.value?.riders ?? [])
const onDuty = computed(() => riders.value.filter(r => r.state !== 'off'))
const offDuty = computed(() => riders.value.filter(r => r.state === 'off'))
const showOff = ref(false)
const riderId = ref(0)
const rider = computed(() => riders.value.find(r => r.id === riderId.value))
// a rider the desk picked itself (a card, the list, "next"), not the next in turn put there
const byHand = ref(0)
// the next in turn, unless somebody was picked
watch(riders, rs => {
  if (!riderId.value || !rs.some(r => r.id === riderId.value)) { riderId.value = rs.find(r => r.next)?.id ?? 0; byHand.value = 0 }
}, { immediate: true })
function nextRider() {
  const list = onDuty.value
  if (!list.length) return
  const i = list.findIndex(r => r.id === riderId.value)
  riderId.value = byHand.value = list[(i + 1) % list.length].id
}
function pickRider(r: QueuedRider) {
  riderId.value = byHand.value = r.id
  rightFor.value = groups.value.some(g => g.id === r.id) ? r.id : 0
}
const km = (m: number | null) => m == null ? '' : m < 1000 ? `${Math.round(m / 10) * 10} m` : `${(m / 1000).toFixed(1)} km`
function riderLine(r: QueuedRider): string[] {
  void now.value
  const n = Date.now()
  // waiting in the queue: the only thing it is ranked by
  const wait = r.waiting ? t('dsp.r.waiting', { n: r.waiting }) : r.since ? t('dsp.r.waited', { n: minsFrom(r.since, n) }) : ''
  switch (r.state) {
    case 'in': return [t('dsp.r.in', { time: hm(r.since, tz.value) }), wait]
    case 'away': return [t('dsp.r.away', { d: km(r.distance_m) }), wait]
    case 'out': return [t('dsp.r.out', { n: r.carrying, m: minsFrom(r.left_at, n) }), r.back_at ? t('dsp.r.back_at', { time: hm(r.back_at, tz.value) }) : '']
    case 'lost': return [r.located_at ? t('dsp.r.lost', { n: minsFrom(r.located_at, n) }) : t('dsp.r.no_pos'), wait]
    case 'elsewhere': return [t('dsp.r.elsewhere', { store: r.elsewhere ?? '' }), r.waiting ? t('dsp.r.waiting', { n: r.waiting }) : '']
    default: return [t('dsp.r.off'), r.waiting ? t('dsp.r.waiting', { n: r.waiting }) : '']
  }
}
const riderOption = (r: QueuedRider) => [r.display_name, r.next ? t('dsp.r.next') : '', riderLine(r)[0]].filter(Boolean).join(' · ')

// ---- giving packed orders to a rider (§7.1) ----
const handles = computed(() => can('order.handle'))
const pickable = (o: Order) => handles.value && o.fulfillment_status === 'awaiting_handoff' && !isPlatform(o)
const picked = ref<number[]>([])
watch(mid, l => { picked.value = picked.value.filter(id => l.some(o => o.id === id && pickable(o))) })
const pickedOrders = computed(() => mid.value.filter(o => picked.value.includes(o.id)))
const allPicked = computed(() => mid.value.some(pickable) && mid.value.filter(pickable).every(o => picked.value.includes(o.id)))
function togglePick(o: Order) {
  picked.value = picked.value.includes(o.id) ? picked.value.filter(x => x !== o.id) : [...picked.value, o.id]
}
function toggleAll() { picked.value = allPicked.value ? [] : mid.value.filter(pickable).map(o => o.id) }
// orders already the rider's do not count twice against the trip
const adding = computed(() => pickedOrders.value.filter(o => o.delivery?.rider_id !== riderId.value).length)
const warnings = computed(() => riderWarnings(rider.value, adding.value, board.value?.trip_max ?? 3, tz.value))
const busy = ref(false)
const assignKey = stableKey()
// 派单并出发 types every bag's ticket in a sheet first (docs/HANDOFF_CHECK_DESIGN.md §6.1); 派单 alone does not
const hc = useHandoffCheck()
async function assign(handoff: boolean) {
  const r = rider.value
  if (!r || !pickedOrders.value.length || busy.value) return
  const list = pickedOrders.value.map(o => ({ id: o.id, was: o.delivery?.rider_id ?? 0 }))
  const send = async (d: Digits) => {
    const body = { rider_id: r.id, handoff, orders: list.map(x => d[x.id] ? { ...x, check_digits: d[x.id] } : x) }
    try { await post(`/merchant/branches/${bid}/dispatch/assign`, body, { 'Idempotency-Key': assignKey.for(body) }) } finally { assignKey.done() }
  }
  busy.value = true; error.value = ''
  try {
    if (await hc.withCheck({ title: t('hc.sh.go_t', { name: r.display_name }), go: t('hc.sh.go_out'), note: t('hc.sh.only_assign') }, send)) {
      say(t(handoff ? 'dsp.done_go' : 'dsp.done', { name: r.display_name, n: list.length }))
      picked.value = []
    }
  } catch (e) {
    const d = e instanceof ApiError ? e.details as Record<string, unknown> | undefined : undefined
    if (e instanceof ApiError && e.code === 'TAKEN') {
      say(d?.rider_name ? t('dsp.taken', { no: String(d.public_no), name: String(d.rider_name) }) : t('dsp.taken_off', { no: String(d?.public_no ?? '') }))
    } else if (d?.public_no) {
      error.value = t('dsp.err_no', { no: String(d.public_no), s: (e as Error).message })
    } else error.value = (e as Error).message
  }
  busy.value = false
  await refreshNow()
}

// ---- one order: taking back, failed, platform rider (§8) ----
async function act(o: Order, action: string, body: Record<string, unknown> = {}) {
  error.value = ''
  try {
    await post(`/merchant/orders/${o.id}/${action}`, { expected_version: o.version, ...body })
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'VERSION_CONFLICT' ? t('conflict') : `${o.public_no}: ${(e as Error).message}`
  }
  await refreshNow()
}
function unassign(o: Order) {
  if (confirm(t('dsp.unassign_q', { no: o.public_no, name: o.delivery?.rider_name ?? '' }))) void act(o, 'unassign')
}
function undo(o: Order) {
  if (confirm(t('dsp.undo_q', { no: o.public_no, name: o.delivery?.rider_name ?? '' }))) void act(o, 'undo-handoff')
}
const REASONS = ['unreachable', 'not_found', 'refused', 'other'] as const
const failing = ref<Order | null>(null)
const failWhy = ref<(typeof REASONS)[number]>('unreachable')
const failNote = ref('')
function openFail(o: Order) { failing.value = o; failWhy.value = 'unreachable'; failNote.value = '' }
const failText = computed(() => [failWhy.value === 'other' ? '' : t('dsp.fail_r.' + failWhy.value), failNote.value.trim()].filter(Boolean).join(' · '))
async function confirmFail() {
  const o = failing.value
  if (!o || !failText.value) return
  failing.value = null
  await act(o, 'staff-fail', { reason: failText.value })
}
// a failed delivery goes out again with the rider it had, as on the orders page, unless the desk picked
// another one above by hand (the next in turn put there is not); the button says who (review 4985cb9 F2-1)
const redeliverTo = (o: Order) => (byHand.value && byHand.value === riderId.value ? riderId.value : 0) || o.delivery?.rider_id || riderId.value
const redeliverName = (o: Order) => {
  const id = redeliverTo(o)
  return riders.value.find(r => r.id === id)?.display_name ?? (id === o.delivery?.rider_id ? o.delivery?.rider_name : '') ?? ''
}
function redeliver(o: Order) {
  const id = redeliverTo(o)
  if (id) void act(o, 'redeliver', { rider_id: id })
}
function closeFailed(o: Order) {
  const reason = prompt(t('reason'))
  if (reason === null) return
  if (!reason.trim()) { error.value = t('reason_required'); return }
  void act(o, 'close-failed', { reason })
}

// ---- a rider back at the store (§8, Q11, §19): the orders they carried, the cash they hold ----
const cur = computed(() => orders.value[0]?.currency ?? currentRole()?.currency ?? 'PHP')
const keepsCash = computed(() => can('cash'))
const backFor = ref(0)
// from the rider's card: the cash alone; the orders still on the road are not confirmed delivered for it
// (review 4985cb9 F2-2). From the group's "back": the orders first, then the cash.
const backCashOnly = ref(false)
function openBack(id: number, cashOnly: boolean) { backFor.value = id; backCashOnly.value = cashOnly }
const backing = computed(() => {
  if (!backFor.value) return null
  const r = riders.value.find(x => x.id === backFor.value)
  const g = groups.value.find(x => x.id === backFor.value)
  return { id: backFor.value, name: r?.display_name ?? g?.name ?? '', held: r?.cash_held ?? 0, taken: r?.cash_taken ?? 0,
    float: r?.float ?? 0, orders: backCashOnly.value ? [] : g?.orders ?? [] }
})
function backDone(msg: string) { backFor.value = 0; say(msg); void refreshNow() }

// ---- the riders' change float (docs/CASH_CHANGE_DESIGN.md §5.4, LQ8–LQ10): who keeps the cash gives it; the owner
// sets how much and when it comes back ----
const floatFor = ref(0)
const floatSet = ref(false)
const floatRider = computed(() => floatFor.value ? riders.value.find(x => x.id === floatFor.value) : undefined)
function floatDone(msg: string) { floatFor.value = 0; floatSet.value = false; say(msg); void refreshNow() }

// ---- an outside courier (§20, Q13, PS5, PS6) ----
const couriering = ref(false)
function courierSent(msg: string) { couriering.value = false; picked.value = []; say(msg); void refreshNow() }
function courierDone(o: Order) {
  const c = courierOf(o)
  if (c && confirm(t('dsp.cr.delivered_q', { s: c.service, no: o.public_no }))) void courierAct(o, 'done', {})
}
function courierCancel(o: Order) {
  const c = courierOf(o)
  if (!c) return
  const s = prompt(t('dsp.cr.cancel_q', { s: c.service, no: o.public_no }), (c.fee / 100).toFixed(2))
  if (s === null) return
  const fee = toMinor(s)
  if (!Number.isFinite(fee) || fee < 0) { error.value = t('dsp.cr.need'); return }
  void courierAct(o, 'cancel', { fee })
}
async function courierAct(o: Order, what: 'done' | 'cancel', body: Record<string, unknown>) {
  error.value = ''
  try {
    await post(`/merchant/orders/${o.id}/courier/${what}`, body)
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'NOT_PAID' ? `${o.public_no}: ${t('dsp.cr.not_paid')}` : `${o.public_no}: ${(e as Error).message}`
  }
  await refreshNow()
}

// ---- the orders on the same way (Q7): the desk adds them itself ----
const nearOf = (o: Order) => unassigned(o) ? board.value?.near?.[String(o.id)] : undefined
const nearText = (o: Order) => {
  const n = nearOf(o)
  return !n ? '' : n.zone || !n.m ? t('dsp.near.zone', { no: n.no }) : t('dsp.near.m', { no: n.no, d: km(n.m) })
}

// ---- how busy the store is (Q14, PS7): the promised times and what customers are told, never money ----
const busyLevel = computed(() => board.value?.busy?.level ?? 1)
const busyMinutes = computed(() => board.value?.busy?.minutes ?? [-15, 0, 15, 30])
const signed = (m: number) => m > 0 ? `+${m}` : m < 0 ? `−${-m}` : '0'
async function setBusy(level: number) {
  if (level === busyLevel.value) return
  error.value = ''
  try { await api('PUT', `/merchant/branches/${bid}/dispatch/busy`, { level }) } catch (e) { error.value = (e as Error).message }
  await refreshNow()
}
async function editBusy() {
  const s = prompt(t('dsp.busy.edit_q'), busyMinutes.value.join(', '))
  if (s === null) return
  const mins = s.split(/[,，\s]+/).filter(Boolean).map(x => Number(x.replace('−', '-')))
  if (mins.length !== 4 || mins.some((m, i) => !Number.isInteger(m) || m < -60 || m > 120 || (i > 0 && m < mins[i - 1]))) {
    error.value = t('dsp.busy.bad'); return
  }
  try { await api('PUT', `/merchant/branches/${bid}/dispatch/settings`, { busy_minutes: mins }) } catch (e) { error.value = (e as Error).message }
  await refreshNow()
}

// ---- changing the address (§9): the order edit panel ----
const editing = ref<Order | null>(null)
const canEdit = (o: Order) => can('order.edit') && !o.platform && o.kind !== 'parcel'
async function edited() { editing.value = null; say(t('oe.saved')); await refreshNow() }

// ---- the most a trip holds (§7.1, Q6) ----
async function setTripMax() {
  const s = prompt(t('dsp.trip_max_q'), String(board.value?.trip_max ?? 3))
  if (s === null) return
  const n = Number(s)
  if (!Number.isInteger(n) || n < 1 || n > 20) { error.value = t('dsp.trip_max_bad'); return }
  try { await api('PUT', `/merchant/branches/${bid}/dispatch/settings`, { trip_max: n }) } catch (e) { error.value = (e as Error).message }
  await refreshNow()
}

// ---- the ticket checked before a delivery leaves (docs/HANDOFF_CHECK_DESIGN.md §7, Q2) ----
// a chain's head office may lock it for every store (设置下发)
const hqLock = ref(false)
void get<StoreHQSettings>(`/merchant/branches/${bid}/hq-settings`).then(x => { hqLock.value = !!x.locks?.handoff_check }).catch(() => null)
async function toggleCheck() {
  if (hqLock.value) return
  const on = !board.value?.handoff_check
  if (!on && !confirm(t('hc.set.off_q'))) return
  try { await api('PUT', `/merchant/branches/${bid}/dispatch/settings`, { handoff_check: on }) } catch (e) { error.value = (e as Error).message }
  await refreshNow()
}

// what the desk shows of the checks (§6.2, 图 05): checked, waiting after 5 wrong tries, no ticket printed; the
// bags stopped today; a bell for each new one
const checking = (o: Order) => !!board.value?.handoff_check && !isPlatform(o) && o.kind !== 'parcel' && !failed(o)
const stuck = computed(() => new Set(board.value?.check_stuck ?? []))
const stopped = computed(() => board.value?.stopped ?? [])
const showStopped = ref(false)
// the rider's or staff's name as the store wrote it ("骑手 Juan"); a key's tries are the open API's
const whoTried = (x: StoppedTry) => x.by_type === 'key' || !x.by ? t('hc.dp.by.key') : x.by
// the last stopped try of a bag still at the counter, for its row and, the first 10 minutes, the banner
const stopOf = (o: Order) => stopped.value.find(x => x.bag.order_id === o.id)
const hcAlerts = computed(() => { void now.value; return mid.value.filter(o => {
  const x = stopOf(o)
  return x && Date.now() - new Date(x.at).getTime() < 10 * 60000
}) })

// ---- a platform's order typed in here (§10, Q12) ----
const showPlatform = computed(() => can('order.platform') && !!currentRole()?.platforms)
const placing = ref(false)
watch(placing, v => { if (!v) void refreshNow() })

// ---- sound (§11): packed and nobody given it for 3 minutes, a rider who
// did not look at a new delivery or a changed address for 2 ----
const sound = ref((() => { try { return localStorage.getItem('dispatch-sound') !== 'off' } catch { return true } })())
function chime() { if (sound.value) tones([[660, 0, 0.4, 0.22], [990, 0.22, 0.4, 0.22]]) }
function toggleSound() {
  sound.value = !sound.value
  try { localStorage.setItem('dispatch-sound', sound.value ? 'on' : 'off') } catch { /* for this visit only */ }
  if (sound.value) chime()
}
const alerts = computed(() => {
  void now.value
  const n = Date.now(), out: string[] = []
  for (const o of mid.value) {
    if (unassigned(o) && n - new Date(o.packed_at ?? o.created_at).getTime() > 180000) out.push(`u${o.id}`)
    if (unseenAssign(o)) out.push(`s${o.id}.${o.delivery!.assignment_version}`)
  }
  for (const o of [...mid.value, ...right.value]) {
    if (riderUnseen(o) && o.changed && n - new Date(o.changed.at).getTime() > 120000) out.push(`c${o.id}.${o.changed.id}`)
  }
  // a rider waiting after 5 wrong tries, a wrong bag stopped at the counter (docs/HANDOFF_CHECK_DESIGN.md §6.2)
  for (const id of stuck.value) out.push(`k${id}`)
  for (const x of stopped.value) out.push(`x${x.at}`)
  return out
})
let rang: Set<string> | null = null
watch(alerts, a => {
  if (!board.value) return
  if (rang && a.some(k => !rang!.has(k))) chime()
  rang = new Set([...(rang ?? []), ...a])
})

// ---- phone: one column at a time (§12) ----
const tab = ref<'left' | 'mid' | 'right'>('mid')
const unseenIn = (g: { orders: Order[] }) => g.orders.filter(riderUnseen).length
const when = (iso: string) => whenText(iso, tz.value)
</script>

<template>
  <div class="ox warm dsp" data-testid="dispatch">
    <div class="page ox-page">
      <div class="ox-head">
        <div><h1>{{ t('dsp.title') }}</h1><p class="ox-sub">{{ t('dsp.sub') }}</p></div>
        <div class="ox-acts">
          <span class="d-live" :class="{ off: !online }" data-testid="dp-live"><i></i>{{ online ? t('dsp.live') : t('dsp.offline') }}</span>
          <button type="button" class="btn small" data-testid="dp-sound" @click="toggleSound">{{ sound ? t('dsp.sound_on') : t('dsp.sound_off') }}</button>
          <button v-if="can('settings')" type="button" class="btn small" data-testid="dp-trip-max" @click="setTripMax">{{ t('dsp.trip_max', { n: board?.trip_max ?? 3 }) }}</button>
          <span v-else class="muted small">{{ t('dsp.trip_max', { n: board?.trip_max ?? 3 }) }}</span>
          <button v-if="can('settings') && board" type="button" class="btn small" :class="{ 'd-hc-off': !board.handoff_check }"
            :title="hqLock ? t('ls.st.locked_hint') : t('hc.set.hint')" :disabled="hqLock"
            data-testid="dp-handoff-check" :data-on="board.handoff_check" @click="toggleCheck">{{ t('hc.set.btn', { s: t(board.handoff_check ? 'hc.set.on' : 'hc.set.off') }) }}<span
              v-if="hqLock" class="d-tg dk" style="margin-inline-start:4px" data-testid="dp-handoff-check-hq">{{ t('ls.st.locked') }}</span></button>
          <span v-else-if="board" class="muted small" :title="t('hc.set.hint')">{{ t('hc.set.btn', { s: t(board.handoff_check ? 'hc.set.on' : 'hc.set.off') }) }}</span>
          <button v-if="can('settings') && board" type="button" class="btn small" data-testid="dp-float-set" @click="floatSet = true">{{ t('rf.s.btn', {
            s: board.float.default ? money(board.float.default, cur) : t('rf.s.none'), when: whenBack(board.float.return) }) }}</button>
          <router-link class="btn small" to="/merchant/orders">{{ t('dsp.to_orders') }} ›</router-link>
        </div>
      </div>

      <!-- the counts on top -->
      <div class="d-stat" data-testid="dp-stats">
        <router-link class="d-st link" to="/merchant/orders" data-testid="dp-pending">{{ t('dsp.s.pending') }} <b>{{ board?.pending ?? 0 }}</b> ›</router-link>
        <span class="d-st">{{ t('dsp.s.making') }} <b>{{ left.length }}</b></span>
        <span class="d-st">{{ t('dsp.s.waiting') }} <b>{{ mid.length }}</b><em v-if="unassignedCount" class="bad">{{ t('dsp.s.unassigned', { n: unassignedCount }) }}</em></span>
        <span class="d-st">{{ t('dsp.s.road') }} <b>{{ right.length }}</b></span>
        <span class="d-st" :class="{ bad: lateCount }" data-testid="dp-late">{{ t('dsp.s.late') }} <b>{{ lateCount }}</b></span>
        <span class="d-st">{{ t('dsp.s.done') }} <b>{{ board?.delivered_today ?? 0 }}</b></span>
        <button v-if="board?.stopped_today" type="button" class="d-st bad link" data-testid="dp-hc-stopped" :data-n="board.stopped_today"
          @click="showStopped = !showStopped">{{ t('hc.dp.stopped', { n: board.stopped_today }) }} {{ showStopped ? '‹' : '›' }}</button>
        <span class="sp"></span>
        <span class="d-busy" data-testid="dp-busy" :title="t('dsp.busy.hint')">
          <span class="l">{{ t('dsp.busy') }}</span>
          <button v-for="(m, i) in busyMinutes" :key="i" type="button" :class="{ on: busyLevel === i }" :data-busy="i" :disabled="!handles" @click="setBusy(i)">{{ t('dsp.busy.' + i) }} {{ signed(m) }}</button>
          <button v-if="can('settings')" type="button" class="ed" data-testid="dp-busy-edit" @click="editBusy">{{ t('dsp.busy.edit') }}</button>
        </span>
      </div>

      <div v-if="error" class="banner bad" data-testid="dp-error">{{ error }}</div>
      <div v-for="o in hcAlerts" :key="'hc' + o.id" class="d-alert warn d-hc-alert" data-testid="dp-hc-alert">🔔 {{ t('hc.dp.alert', {
        seq: seqText(o) || o.public_no, who: whoTried(stopOf(o)!) }) }}</div>
      <div v-if="showStopped && stopped.length" class="d-hc-list" data-testid="dp-hc-list">
        <b>{{ t('hc.dp.list_t') }}</b>
        <div v-for="(x, i) in stopped" :key="i" class="small" data-testid="dp-hc-li">{{ t('hc.dp.li', { time: hm(x.at, tz), who: whoTried(x), bag: seqText(x.bag) || x.bag.public_no })
          }}{{ x.for ? t('hc.dp.li_for', { seq: seqText(x.for) || x.for.public_no }) : '' }} <span class="muted">· {{ t('hc.dp.li_typed', { d: x.typed }) }}</span></div>
        <div v-if="(board?.stopped_today ?? 0) > stopped.length" class="muted small">{{ t('hc.dp.list_more') }}</div>
      </div>

      <!-- the riders in turn -->
      <div class="d-riders" data-testid="dp-riders">
        <div v-if="!riders.length" class="muted small">{{ t('dsp.r.none') }}</div>
        <button v-for="r in onDuty" :key="r.id" type="button" class="d-rc" :class="[r.state, { on: r.id === riderId }]"
          :data-rider="r.username" :data-state="r.state" @click="pickRider(r)">
          <span class="av">{{ r.display_name.slice(0, 1) }}</span>
          <span class="tx">
            <b><i class="d-dot" :class="r.state"></i>{{ r.display_name }}<span v-if="r.next" class="next">{{ t('dsp.r.next') }}</span></b>
            <small v-for="(l, i) in riderLine(r).filter(Boolean)" :key="i">{{ l }}</small>
            <small v-if="r.cash_held" class="cash" data-testid="dp-rider-cash">{{ r.float ? t('rf.held', { s: money(r.cash_held, cur), f: money(r.float, cur) }) : t('dsp.r.cash', { s: money(r.cash_held, cur) }) }}
              <span v-if="keepsCash" class="d-hand" role="button" tabindex="0" data-testid="dp-rider-hand-in" @click.stop="openBack(r.id, true)" @keydown.enter.stop="openBack(r.id, true)">{{ t('dsp.r.hand_in') }}</span></small>
            <small v-if="r.trip_change > r.cash_held" class="d-trip" data-testid="dp-rider-change">{{ t('rf.trip', { s: money(r.trip_change, cur), h: money(r.cash_held, cur) }) }}</small>
            <small v-if="r.no_float || (keepsCash && r.float_short)" class="fl" data-testid="dp-rider-float">
              <em v-if="r.no_float" class="d-nofl">{{ t('rf.no_float') }}</em>
              <em v-if="r.float_short" class="d-flshort">{{ t('rf.short', { s: money(r.float_short, cur) }) }}</em>
              <span v-if="keepsCash" class="d-hand" role="button" tabindex="0" data-testid="dp-rider-give" @click.stop="floatFor = r.id" @keydown.enter.stop="floatFor = r.id">{{ t('rf.give') }}</span></small>
            <small v-else-if="keepsCash" class="fl"><span class="d-hand lite" role="button" tabindex="0" data-testid="dp-rider-give" @click.stop="floatFor = r.id" @keydown.enter.stop="floatFor = r.id">+ {{ t('rf.give') }}</span></small>
          </span>
        </button>
        <button v-if="offDuty.length" type="button" class="d-more" data-testid="dp-off" @click="showOff = !showOff">{{ t('dsp.r.off_n', { n: offDuty.length }) }} {{ showOff ? '‹' : '›' }}</button>
        <template v-if="showOff">
          <button v-for="r in offDuty" :key="r.id" type="button" class="d-rc off" :class="{ on: r.id === riderId }" :data-rider="r.username" data-state="off" @click="pickRider(r)">
            <span class="av">{{ r.display_name.slice(0, 1) }}</span>
            <span class="tx"><b><i class="d-dot off"></i>{{ r.display_name }}</b><small v-for="(l, i) in riderLine(r).filter(Boolean)" :key="i">{{ l }}</small>
              <small v-if="r.cash_held" class="cash">{{ r.float ? t('rf.held', { s: money(r.cash_held, cur), f: money(r.float, cur) }) : t('dsp.r.cash', { s: money(r.cash_held, cur) }) }}
                <span v-if="keepsCash" class="d-hand" role="button" tabindex="0" @click.stop="openBack(r.id, true)" @keydown.enter.stop="openBack(r.id, true)">{{ t('dsp.r.hand_in') }}</span></small></span>
          </button>
        </template>
      </div>

      <!-- phone: one column at a time -->
      <div class="d-ptabs" role="tablist">
        <button type="button" :class="{ on: tab === 'left' }" data-testid="dp-tab-left" @click="tab = 'left'">{{ t('dsp.tab.left', { n: left.length }) }}</button>
        <button type="button" :class="{ on: tab === 'mid' }" data-testid="dp-tab-mid" @click="tab = 'mid'">{{ t('dsp.tab.mid', { n: mid.length }) }}</button>
        <button type="button" :class="{ on: tab === 'right' }" data-testid="dp-tab-right" @click="tab = 'right'">{{ t('dsp.tab.right', { n: right.length }) }}</button>
      </div>

      <div class="d-cols" :class="{ act: picked.length }" :data-tab="tab">
        <!-- left: still being made; no rider before it is packed -->
        <section class="d-col c-left" data-testid="dp-left">
          <div class="d-ch"><h2>{{ t('dsp.c.left') }}<small>{{ t('dsp.c.left_sub') }}</small></h2><span class="cnt">{{ left.length }}</span><span class="sp"></span><span class="muted small">{{ t('dsp.c.left_hint') }}</span></div>
          <div class="d-body">
            <div class="dr hd"><span>{{ t('sq.seq') }}</span><span>{{ t('dsp.h.time') }}</span><span>{{ t('dsp.h.no') }}</span><span>{{ t('dsp.h.zone') }}</span></div>
            <div v-for="o in left" :key="o.id" class="dr" :class="late(o)" :data-order="o.public_no" data-col="left">
              <b class="d-seq" data-testid="dp-seq">{{ seqText(o) }}</b>
              <span class="d-t" :class="late(o)">{{ t('dsp.min', { n: since(o, 'left') }) }}
                <small>{{ late(o) === 'late' ? t('dsp.over', { n: lateBy(o) }) : t('dsp.before', { time: hm(promise(o), tz) }) }}</small></span>
              <span class="d-no"><i class="d-bd" :style="{ background: o.brand_color || '#c0392b' }"></i><router-link :to="{ path: '/merchant/orders', query: { order: o.id } }">{{ o.public_no }}</router-link>
                <small v-if="o.scheduled_for" class="d-sub">{{ t('dsp.sched_at', { time: hm(o.scheduled_for, tz) }) }}</small></span>
              <span class="oth">
                <span v-if="o.zone_name" class="d-zone">{{ o.zone_name }}</span>
                <span class="d-prog-t">{{ t('dsp.ready', { r: readyN(o), n: live(o).length }) }}</span>
                <span v-if="rushed(o)" class="d-tg warn">{{ t('dsp.rushed1') }}</span>
                <span v-if="pendingAddon(o)" class="d-tg pur">{{ t('dsp.addon') }}</span>
                <span v-if="o.note" class="d-tg">{{ t('dsp.has_note') }}</span>
                <span v-if="o.kind === 'parcel'" class="d-tg blue">{{ t('dsp.parcel') }}</span>
                <span v-if="isPlatform(o)" class="d-tg dk">{{ o.platform?.name }}</span>
                <span v-if="o.delivery" class="d-tg blue" data-testid="dp-rider-kept">{{ t('dsp.rider_kept', { name: o.delivery.rider_name }) }}</span>
                <button v-if="o.delivery && handles && o.delivery.status === 'assigned'" type="button" class="d-bk" data-testid="dp-unassign" @click="unassign(o)">{{ t('dsp.unassign') }}</button>
              </span>
            </div>
            <div v-if="!left.length" class="d-none">{{ t('dsp.empty') }}</div>
            <details v-if="later.length" class="d-later" data-testid="dp-later">
              <summary>{{ t('dsp.later', { n: later.length }) }}</summary>
              <div v-for="o in later" :key="o.id" class="small">{{ hm(o.scheduled_for, tz) }} · {{ o.public_no }}</div>
            </details>
          </div>
          <div class="d-foot">{{ t('dsp.total', { n: left.length }) }}<span v-if="later.length">{{ t('dsp.sched_n', { n: later.length }) }}</span></div>
        </section>

        <!-- middle: packed, waiting for a rider -->
        <section class="d-col c-mid" data-testid="dp-mid">
          <div class="d-ch"><h2>{{ t('dsp.c.mid') }}<small>{{ t('dsp.c.mid_sub') }}</small></h2><span class="cnt">{{ mid.length }}</span><span class="sp"></span>
            <button v-if="showPlatform" type="button" class="btn small" data-testid="dp-platform" @click="placing = true">＋ {{ t('dsp.platform_order') }}</button>
            <button v-if="handles" type="button" class="btn small" :disabled="!picked.length" :title="t('dsp.cr.hint')" data-testid="dp-courier" @click="couriering = true">{{ t('dsp.cr.btn') }}</button></div>
          <div v-if="handles" class="d-tools" :class="{ act: picked.length }" data-testid="dp-tools">
            <label class="ck"><input type="checkbox" :checked="allPicked" :disabled="!mid.some(pickable)" data-testid="dp-pick-all" @change="toggleAll">{{ t('dsp.picked', { n: picked.length }) }}</label>
            <select v-model.number="riderId" class="d-sel" data-testid="dp-rider" @change="byHand = riderId">
              <option :value="0" disabled>{{ t('dsp.pick_rider') }}</option>
              <option v-for="r in riders" :key="r.id" :value="r.id" :data-rider="r.username">{{ riderOption(r) }}</option>
            </select>
            <button type="button" class="btn small" :disabled="onDuty.length < 2" data-testid="dp-next" @click="nextRider">{{ t('dsp.next_rider') }} ›</button>
            <span class="sp"></span>
            <button type="button" class="btn small danger" :disabled="!picked.length || !riderId || busy" :title="t('dsp.assign_go_hint')" data-testid="dp-assign-go" @click="assign(true)">{{ t('dsp.assign_go') }}</button>
            <button type="button" class="btn small primary" :disabled="!picked.length || !riderId || busy" data-testid="dp-assign" @click="assign(false)">{{ t('dsp.assign', { n: picked.length }) }}</button>
            <div v-for="(w, i) in warnings" :key="i" class="d-alert warn" data-testid="dp-warn">{{ w }}</div>
          </div>
          <div class="d-body">
            <div class="dr hd"><span></span><span>{{ t('sq.seq') }}</span><span>{{ t('dsp.h.time') }}</span><span>{{ t('dsp.h.no') }}</span><span class="r">{{ t('dsp.h.due') }}</span><span>{{ t('dsp.h.addr') }}</span><span class="c">{{ t('dsp.h.edit') }}</span><span>{{ t('dsp.h.rider') }}</span><span class="c">{{ t('dsp.h.back') }}</span></div>
            <div v-for="o in mid" :key="o.id" class="dr" :class="[late(o), { sel: picked.includes(o.id), fail: failed(o), chg: addrMarked(o) }]" :data-order="o.public_no" data-col="mid">
              <span><input v-if="pickable(o)" type="checkbox" :checked="picked.includes(o.id)" :data-pick="o.public_no" @change="togglePick(o)"></span>
              <b class="d-seq" data-testid="dp-seq">{{ seqText(o) }}</b>
              <span class="d-t" :class="late(o)">{{ t('dsp.min', { n: since(o, 'mid') }) }}
                <small>{{ late(o) === 'late' ? t('dsp.over', { n: lateBy(o) }) : t('dsp.before', { time: hm(promise(o), tz) }) }}</small></span>
              <span class="d-no"><i class="d-bd" :style="{ background: o.brand_color || '#c0392b' }"></i><router-link :to="{ path: '/merchant/orders', query: { order: o.id } }">{{ o.public_no }}</router-link>
                <small v-if="o.kind === 'parcel'" class="d-tg blue">{{ t('dsp.parcel') }}</small></span>
              <span class="r"><span v-if="isPlatform(o)" class="d-paid">{{ t('dsp.platform_due') }}</span><span v-else-if="paidUp(o)" class="d-paid">{{ t('dsp.paid') }}</span><b v-else class="d-money">{{ money(o.cash_due ?? o.due ?? 0, o.currency) }}</b></span>
              <span class="d-addr" :title="isPlatform(o) ? undefined : addrText(o)">
                <template v-if="isPlatform(o)"><span class="d-tg dk">{{ o.platform?.name }}</span> {{ t('dsp.platform_no', { s: o.platform?.order_no || o.public_no }) }}
                  <button v-if="handles" type="button" class="d-bk ok" data-testid="dp-platform-took" @click="act(o, 'handoff')">{{ t('dsp.platform_took') }}</button></template>
                <template v-else>
                  <span v-if="o.zone_name || o.address_unit" class="a1"><span v-if="o.zone_name" class="d-zone">{{ o.zone_name }}</span><b v-if="o.address_unit">{{ t('of.address_unit') }} {{ o.address_unit }}</b></span>
                  <span class="a2">{{ o.address_line }}</span>
                  <span v-if="addrMarked(o)" class="d-chg" data-testid="dp-addr-changed">{{ t('oe.tag.addr') }} {{ o.old_address ? hm(o.old_address.at, tz) : '' }}</span>
                  <span v-else-if="otherMarked(o)" class="d-chg y">{{ t('oe.tag.details') }}</span>
                  <span v-if="o.old_address" class="old" :title="when(o.old_address.at)">{{ t('oe.old_addr') }}: {{ oldAddrText(o) }}</span>
                  <span v-if="riderUnseen(o)" class="d-seen no">{{ t('oe.rider_unseen') }}</span>
                  <span v-if="failed(o)" class="d-tg warn">{{ t('dsp.failed') }}{{ o.delivery?.fail_reason ? ' · ' + o.delivery.fail_reason : '' }}</span>
                  <span v-if="nearOf(o)" class="d-near" data-testid="dp-near"><i>{{ t('dsp.near') }}</i>{{ nearText(o) }}</span>
                </template>
              </span>
              <span class="c"><button v-if="canEdit(o)" type="button" class="d-ib" :class="{ red: addrMarked(o) }" :title="t('oe.btn')" :data-edit="o.public_no" @click="editing = o">✎</button></span>
              <span class="d-rd" :class="{ none: unassigned(o) }">
                <template v-if="isPlatform(o)">{{ t('dsp.platform_rider') }}</template>
                <template v-else-if="o.delivery">{{ o.delivery.rider_name }}
                  <small v-if="!failed(o)">{{ t('dsp.collect', { n: minsFrom(o.delivery.assigned_at, now) }) }} · <span :class="unseenAssign(o) ? 'bad' : o.delivery.seen_at ? 'ok' : ''">{{ o.delivery.seen_at ? t('dsp.seen') : t('dsp.unseen') }}</span></small>
                  <span v-else-if="handles" class="d-fa">
                    <button type="button" class="d-bk" data-testid="dp-redeliver" :disabled="!redeliverTo(o)" @click="redeliver(o)">{{ redeliverName(o) ? t('dsp.redeliver_to', { name: redeliverName(o) }) : t('dsp.redeliver') }}</button>
                    <button type="button" class="d-bk" data-testid="dp-close-failed" @click="closeFailed(o)">{{ t('dsp.close_failed') }}</button>
                  </span></template>
                <template v-else>{{ t('dsp.no_rider') }}</template>
                <span v-if="checking(o)" class="d-hc">
                  <em v-if="stuck.has(o.id)" class="d-tg bad" data-testid="dp-hc-stuck">{{ t('hc.dp.stuck') }}</em>
                  <em v-else-if="o.delivery?.status === 'assigned' && o.delivery.checked_at" class="d-tg ok" data-testid="dp-hc-checked">{{ t('hc.dp.checked') }}</em>
                  <em v-else-if="o.delivery?.status === 'assigned'" class="d-tg" data-testid="dp-hc-todo">{{ t('hc.todo') }}</em>
                  <em v-if="!o.ticket_printed_at" class="d-tg warn" data-testid="dp-hc-no-ticket">{{ t('hc.dp.no_ticket') }}</em>
                  <small v-if="stopOf(o)" class="d-hc-took" data-testid="dp-hc-took">{{ t('hc.dp.took', { time: hm(stopOf(o)!.at, tz), who: whoTried(stopOf(o)!) }) }}</small>
                </span>
              </span>
              <span class="c"><button v-if="o.delivery?.status === 'assigned' && handles && !isPlatform(o)" type="button" class="d-ib" :title="t('dsp.unassign')" :aria-label="t('dsp.unassign')" data-testid="dp-unassign" @click="unassign(o)">↶</button></span>
            </div>
            <div v-if="!mid.length" class="d-none">{{ t('dsp.empty') }}</div>
          </div>
          <div class="d-foot">{{ t('dsp.total', { n: mid.length }) }}<span v-if="board?.due_mid" data-testid="dp-due-mid">{{ t('dsp.due_sum', { s: money(board.due_mid, cur) }) }}</span><span v-if="unassignedCount" class="bad">{{ t('dsp.unassigned_n', { n: unassignedCount }) }}</span><span v-if="midLate" class="bad">{{ t('dsp.late_n', { n: midLate }) }}</span></div>
        </section>

        <!-- right: on the road, by rider -->
        <section class="d-col c-right" data-testid="dp-right">
          <div class="d-ch"><h2>{{ t('dsp.c.right') }}<small>{{ t('dsp.c.right_sub') }}</small></h2><span class="cnt">{{ right.length }}</span><span class="sp"></span>
            <span class="d-chips"><button type="button" :class="{ on: !rightFor }" @click="rightFor = 0">{{ t('dsp.c.all') }}</button>
              <button v-for="g in groups" :key="g.id" type="button" :class="{ on: rightFor === g.id }" @click="rightFor = g.id">{{ g.name }} {{ g.orders.length }}</button></span></div>
          <div class="d-body">
            <template v-for="g in shownGroups" :key="g.id">
              <div class="d-gh" :class="{ cr: g.courier }" :data-group="g.name" :data-courier="g.courier">
                <b>{{ g.name }}</b><span class="d-gseq" data-testid="dp-group-seq">{{ g.orders.map(seqText).filter(Boolean).join(' ') }}</span><span v-if="g.courier" class="m">{{ t('dsp.cr.group_meta', { n: g.orders.length, fee: money(g.fee, cur) }) }}</span>
                <span v-else class="m">{{ t('dsp.g.meta', { n: g.orders.length, m: since(g.orders[0], 'right') }) }}</span>
                <span v-if="unseenIn(g)" class="d-chg">{{ t('dsp.unseen_n', { n: unseenIn(g) }) }}</span>
                <span class="sp"></span>
                <a v-if="g.phone" class="d-bk" :href="'tel:' + g.phone">{{ t('dsp.call') }}</a>
                <button v-if="handles && g.id > 0" type="button" class="d-bk ok" data-testid="dp-back" @click="openBack(g.id, false)">{{ t('dsp.bk.btn') }}</button>
              </div>
              <div v-for="o in g.orders" :key="o.id" class="dr" :class="[late(o), { chg: addrMarked(o) }]" :data-order="o.public_no" data-col="right">
                <b class="d-seq" data-testid="dp-seq">{{ seqText(o) }}</b>
                <span class="d-t" :class="late(o)">{{ t('dsp.min', { n: since(o, 'right') }) }}
                  <small>{{ late(o) === 'late' ? t('dsp.over', { n: lateBy(o) }) : t('dsp.before', { time: hm(promise(o), tz) }) }}</small></span>
                <span class="d-no"><i class="d-bd" :style="{ background: o.brand_color || '#c0392b' }"></i><router-link :to="{ path: '/merchant/orders', query: { order: o.id } }">{{ o.public_no }}</router-link></span>
                <span class="r"><span v-if="paidUp(o)" class="d-paid">{{ t('dsp.paid') }}</span><b v-else class="d-money">{{ money(o.cash_due ?? o.due ?? 0, o.currency) }}</b></span>
                <span class="d-addr" :title="addrText(o)">
                  <span v-if="o.zone_name || o.address_unit" class="a1"><span v-if="o.zone_name" class="d-zone">{{ o.zone_name }}</span><b v-if="o.address_unit">{{ t('of.address_unit') }} {{ o.address_unit }}</b></span>
                  <span class="a2">{{ o.address_line }}</span>
                  <span v-if="addrMarked(o)" class="d-chg" data-testid="dp-addr-changed">{{ t('oe.tag.addr') }} {{ o.old_address ? hm(o.old_address.at, tz) : '' }}</span>
                  <span v-else-if="otherMarked(o)" class="d-chg y">{{ t('oe.tag.details') }}</span>
                  <span v-if="o.old_address" class="old" :title="when(o.old_address.at)">{{ t('oe.old_addr') }}: {{ oldAddrText(o) }}</span>
                  <span v-if="riderUnseen(o)" class="d-seen no">{{ t('oe.rider_unseen') }}</span>
                  <span v-if="o.fulfillment_status === 'arrived'" class="d-tg blue">{{ t('dsp.arrived', { n: minsFrom(o.delivery?.arrived_at, now) }) }}</span>
                  <span v-if="atStore.has(o.id)" class="d-tg">{{ t('dsp.at_store') }}</span>
                  <span v-if="courierOf(o)" class="d-cr" data-testid="dp-courier-ref">{{ courierOf(o)!.ref }}<a v-if="courierOf(o)!.track_url" :href="courierOf(o)!.track_url" target="_blank" rel="noopener noreferrer"> · {{ t('dsp.cr.track_link') }} ↗</a></span></span>
                <span class="c"><button v-if="canEdit(o)" type="button" class="d-ib" :class="{ red: addrMarked(o) }" :title="t('oe.btn')" :data-edit="o.public_no" @click="editing = o">✎</button></span>
                <span class="c acts">
                  <button v-if="handles && atStore.has(o.id)" type="button" class="d-bk" data-testid="dp-undo" @click="undo(o)">↶ {{ t('dsp.undo') }}</button>
                  <button v-if="handles && o.delivery" type="button" class="d-bk" data-testid="dp-fail" @click="openFail(o)">{{ t('dsp.fail') }}</button>
                  <template v-if="handles && courierOf(o)">
                    <button type="button" class="d-bk ok" data-testid="dp-courier-done" @click="courierDone(o)">{{ t('dsp.cr.delivered') }}</button>
                    <button type="button" class="d-bk" data-testid="dp-courier-cancel" @click="courierCancel(o)">{{ t('dsp.cr.cancel') }}</button>
                  </template>
                </span>
              </div>
            </template>
            <div v-if="!right.length" class="d-none">{{ t('dsp.empty') }}</div>
          </div>
          <div class="d-foot">{{ t('dsp.total', { n: right.length }) }}<span v-if="board?.due_right" data-testid="dp-due-right">{{ t('dsp.due_sum', { s: money(board.due_right, cur) }) }}</span><span v-if="rightLate" class="bad">{{ t('dsp.late_n', { n: rightLate }) }}</span></div>
        </section>
      </div>
    </div>

    <div v-if="toast" class="d-toast" data-testid="dp-toast">{{ toast }}</div>

    <!-- the store reports the delivery failed for the rider -->
    <div v-if="failing" class="d-mask" @click.self="failing = null">
      <div class="d-dlg" data-testid="dp-fail-sheet">
        <h3>{{ t('dsp.fail_title', { no: failing.public_no }) }}</h3>
        <p class="muted small">{{ t('dsp.fail_hint') }}</p>
        <label v-for="r in REASONS" :key="r" class="rad"><input v-model="failWhy" type="radio" :value="r" :data-reason="r">{{ t('dsp.fail_r.' + r) }}</label>
        <input v-model="failNote" class="input" maxlength="150" :placeholder="t('dsp.fail_note')" data-testid="dp-fail-note">
        <div class="row"><span class="sp"></span><button type="button" class="btn" @click="failing = null">{{ t('dsp.cancel') }}</button>
          <button type="button" class="btn primary" :disabled="!failText" data-testid="dp-fail-go" @click="confirmFail">{{ t('dsp.fail_go') }}</button></div>
      </div>
    </div>

    <div v-if="placing" class="d-mask" @click.self="placing = false">
      <div class="d-big" data-testid="dp-platform-sheet">
        <button type="button" class="x" :title="t('dsp.close')" @click="placing = false">✕</button>
        <PlatformOrderView />
      </div>
    </div>

    <DispatchCourier v-if="couriering" :orders="pickedOrders" :currency="cur" :check="!!board?.handoff_check" @close="couriering = false" @done="courierSent" />
    <HandoffCheckSheet v-if="hc.sheet.value" :sheet="hc.sheet.value" @go="hc.go" @close="hc.close" />

    <DispatchBack v-if="backing" :key="'bk' + backing.id" :branch-id="bid" :rider-id="backing.id" :name="backing.name" :orders="backing.orders"
      :held="backing.held" :taken="backing.taken" :float="backing.float" :float-return="board?.float.return ?? 'shift'" :currency="cur"
      @close="backFor = 0" @changed="refreshNow" @done="backDone" />

    <DispatchFloat v-if="board && (floatRider || floatSet)" :key="'fl' + floatFor" :branch-id="bid" :currency="cur" :settings="board.float"
      :rider="floatRider" @close="floatFor = 0; floatSet = false" @done="floatDone" />

    <OrderEditPanel v-if="editing" :key="'oe' + editing.id + '.' + editing.version" :order="editing" @close="editing = null" @saved="edited" />
  </div>
</template>

<style scoped>
.dsp { --d-ok: #1f7a35; --d-ok-bg: #e3f4e6; --d-warn: #a35c00; --d-warn-bg: #fdeccb; --d-bad: #b3261e; --d-bad-bg: #fbe0da; --d-blue: #2f5f8a; --d-blue-bg: #e4eef8; }
.dsp .page { gap: 10px; }
.d-live { display: inline-flex; align-items: center; gap: 5px; font-size: 12px; color: var(--d-ok); font-weight: 700; }
.d-live i { width: 8px; height: 8px; border-radius: 50%; background: #2fb05a; box-shadow: 0 0 0 3px #d7f0de; display: inline-block; }
.d-live.off { color: var(--muted); } .d-live.off i { background: #b9b2a9; box-shadow: none; }
.d-hc-off { color: var(--bad, #c0392b); border-color: #f0b4ad; }
.bad { color: var(--d-bad); } .ok { color: var(--d-ok); }

.d-stat { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.d-st { display: inline-flex; align-items: baseline; gap: 5px; background: var(--card); border: 1px solid var(--line); border-radius: 9px; padding: 4px 10px; font-size: 12.5px; color: #6b5a4e; white-space: nowrap; text-decoration: none; }
.d-st b { font-size: 17px; color: #2f1810; font-variant-numeric: tabular-nums; }
.d-st em { font-style: normal; font-weight: 700; margin-inline-start: 4px; }
.d-st.bad { background: var(--d-bad-bg); border-color: #efb4a9; } .d-st.bad b { color: var(--d-bad); }
.d-st.link { color: var(--d-blue); }
button.d-st { font: inherit; font-size: 12.5px; cursor: pointer; } .d-st.bad.link { color: var(--d-bad); font-weight: 700; }

.d-riders { display: flex; gap: 8px; align-items: stretch; overflow-x: auto; scrollbar-width: thin; padding-bottom: 2px; }
.d-rc { background: var(--card); border: 1px solid var(--line); border-radius: 11px; padding: 6px 10px 6px 8px; display: flex; gap: 8px; align-items: center; flex: none; cursor: pointer; font: inherit; text-align: start; color: inherit; }
.d-rc .av { width: 30px; height: 30px; border-radius: 50%; background: #2f5f8a; color: #fff; display: grid; place-items: center; font-weight: 800; font-size: 13px; flex: none; }
.d-rc .tx { display: grid; }
.d-rc b { font-size: 13.5px; display: flex; align-items: center; gap: 5px; white-space: nowrap; }
.d-rc small { font-size: 11.5px; color: var(--muted); white-space: nowrap; }
.d-rc.on { border-color: var(--brand); box-shadow: 0 0 0 2px #f6d3cc; }
.d-rc.out, .d-rc.elsewhere { background: #f4f7fb; border-color: #d6e1ee; }
.d-rc.lost, .d-rc.off { background: #f1efec; opacity: .85; }
.d-rc small.cash { color: #6b4b00; font-weight: 700; display: flex; gap: 6px; align-items: center; }
.d-rc small.fl { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.d-nofl { font-style: normal; font-size: 11px; font-weight: 800; color: var(--d-warn); background: var(--d-warn-bg); border-radius: 6px; padding: 0 5px; }
.d-flshort { font-style: normal; font-size: 11px; font-weight: 700; color: var(--d-bad); }
.d-rc small.d-trip { font-size: 11px; font-weight: 800; color: var(--d-warn); background: var(--d-warn-bg); border-radius: 6px; padding: 0 5px; align-self: flex-start; }
.d-hand.lite { border-color: transparent; font-weight: 700; padding: 0; }
.d-hand { font-size: 11px; font-weight: 800; color: var(--brand); border: 1px solid var(--brand); border-radius: 6px; padding: 0 5px; line-height: 16px; }
.d-rc .next { font-size: 10.5px; font-weight: 800; background: var(--brand); color: #fff; border-radius: 5px; padding: 0 5px; line-height: 16px; }
.d-dot { width: 8px; height: 8px; border-radius: 50%; display: inline-block; flex: none; }
.d-dot.in { background: #2fb05a; } .d-dot.away { background: #d99a1e; } .d-dot.out { background: #3a7bd5; } .d-dot.lost { background: #b9b2a9; } .d-dot.off { background: #d6d0c8; }
.d-dot.elsewhere { background: #8fb0da; }
.d-more { display: flex; align-items: center; padding: 0 10px; border: 1px dashed #d9c7ae; border-radius: 11px; color: #6b5a4e; font-size: 12.5px; white-space: nowrap; background: none; cursor: pointer; flex: none; }

.d-busy { display: inline-flex; align-items: center; border: 1px solid var(--line); border-radius: 9px; overflow: hidden; background: var(--card); font-size: 12.5px; }
.d-busy .l { padding: 4px 9px; color: #6b5a4e; background: #f3ece2; white-space: nowrap; }
.d-busy button { font: inherit; font-size: 12.5px; border: 0; border-inline-start: 1px solid var(--line); background: none; padding: 4px 9px; color: #4a3a30; cursor: pointer; white-space: nowrap; }
.d-busy button.on { background: #2f1810; color: #fff; font-weight: 800; }
.d-busy button:disabled:not(.on) { cursor: default; opacity: .7; }
.d-busy button.ed { color: var(--d-blue); }
.d-near { display: inline-flex; align-items: center; gap: 4px; font-size: 11.5px; color: #1f5e3a; }
.d-near i { font-style: normal; font-weight: 800; color: #fff; background: #2f8a55; border-radius: 50%; width: 18px; height: 18px; display: inline-grid; place-items: center; font-size: 11px; }
.d-cr { font-size: 11.5px; color: var(--muted); }
.d-cr a { color: var(--d-blue); }
.d-gh.cr { background: #f3eee6; }
.d-ptabs { display: none; }
.d-cols { display: grid; gap: 10px; grid-template-columns: minmax(0, .8fr) minmax(0, 1.8fr) minmax(0, 1.4fr); align-items: start; }
.d-col { background: var(--card); border: 1px solid var(--line); border-radius: 12px; display: flex; flex-direction: column; min-width: 0; overflow: hidden; }
.d-ch { padding: 8px 12px 7px; border-bottom: 1px solid var(--line); display: flex; align-items: center; gap: 8px; background: #fbf6ee; flex-wrap: wrap; }
.d-ch h2 { font-size: 16px; white-space: nowrap; margin: 0; }
.d-ch h2 small { font-size: 12px; font-weight: 500; color: var(--muted); margin-inline-start: 6px; }
.d-ch .cnt { font-size: 12px; font-weight: 800; background: #2b211c; color: #f4cf73; border-radius: 9px; padding: 0 8px; line-height: 19px; }
.sp { flex: 1; }
.d-tools { padding: 7px 10px; border-bottom: 1px solid var(--line); display: flex; gap: 7px; align-items: center; flex-wrap: wrap; background: #fffdf9; }
.d-tools .ck { display: inline-flex; gap: 6px; align-items: center; font-size: 13px; white-space: nowrap; }
.d-sel { border: 1px solid #d9c7ae; border-radius: 8px; background: #fff; padding: 5px 8px; font-size: 13px; font-weight: 600; max-width: 200px; min-width: 140px; }
.d-tools .d-alert { flex-basis: 100%; }
.d-alert { border-radius: 8px; padding: 5px 9px; font-size: 12.5px; line-height: 1.45; }
.d-alert.warn { background: var(--d-warn-bg); color: #6b3c00; }
.d-chips { display: flex; gap: 5px; flex-wrap: wrap; }
.d-chips button { font: inherit; font-size: 12px; border: 1px solid #e3d6c3; border-radius: 12px; padding: 1px 9px; background: #fff; white-space: nowrap; color: #5b4636; cursor: pointer; }
.d-chips button.on { background: #2b211c; color: #f4cf73; border-color: #2b211c; font-weight: 700; }
.d-body { min-height: 120px; max-height: calc(100vh - var(--shell-top, 0px) - 300px); overflow-y: auto; }
.d-foot { padding: 7px 12px; border-top: 1px solid var(--line); background: #f6eedf; font-size: 12.5px; color: #5b4636; display: flex; gap: 12px; }
.d-none { padding: 18px; text-align: center; color: var(--muted); font-size: 13px; }

/* rows: a grid a column, cards on a phone */
.dr { display: grid; gap: 6px; padding: 6px 8px; border-bottom: 1px solid #f1e8da; font-size: 12.8px; align-items: start; }
.c-left .dr { grid-template-columns: 40px 52px 106px minmax(0, 1fr); }
.c-mid .dr { grid-template-columns: 18px 40px 50px 106px 64px minmax(0, 1fr) 28px 88px 30px; }
.c-right .dr { grid-template-columns: 40px 50px 106px 64px minmax(0, 1fr) 28px 70px; }
/* the store's number of the day, the old system's ID column (docs/ORDER_SEQ_DESIGN.md §5.1) */
.d-seq { font-size: 15px; font-weight: 800; white-space: nowrap; }
.d-gseq { font-weight: 800; margin-inline-start: 6px; }
.dr input[type=checkbox] { margin: 2px 0 0; }
.dr.hd { font-size: 11.5px; color: var(--muted); font-weight: 700; background: #fffdf9; position: sticky; top: 0; z-index: 1; }
.dr .r { text-align: end; } .dr .c { text-align: center; }
.dr.sel { background: #fff6f1; }
.dr.late { box-shadow: inset 3px 0 #c0392b; } .dr.soon { box-shadow: inset 3px 0 #d99a1e; }
.dr.chg .d-addr { background: #fff0ed; border-radius: 6px; }
.dr.fail { background: #fff8e6; }
.d-t { font-variant-numeric: tabular-nums; font-weight: 800; white-space: nowrap; }
.d-t small { display: block; font-weight: 500; font-size: 11px; color: var(--muted); }
.d-t.late { color: var(--d-bad); } .d-t.late small { color: var(--d-bad); font-weight: 700; }
.d-t.soon { color: var(--d-warn); } .d-t.soon small { color: var(--d-warn); font-weight: 700; }
.d-no { font-weight: 800; display: flex; flex-wrap: wrap; align-items: center; gap: 4px; min-width: 0; white-space: nowrap; }
.d-no a { color: inherit; text-decoration: none; } .d-no a:hover { text-decoration: underline; }
.d-bd { width: 8px; height: 8px; border-radius: 2px; display: inline-block; flex: none; }
.d-sub { display: block; font-size: 11px; color: var(--muted); font-weight: 500; flex-basis: 100%; }
.d-money { font-variant-numeric: tabular-nums; font-weight: 800; white-space: nowrap; }
.d-paid { font-size: 11.5px; font-weight: 700; color: var(--d-ok); background: var(--d-ok-bg); border-radius: 9px; padding: 0 7px; white-space: nowrap; }
.d-zone { display: inline-block; font-size: 10.5px; font-weight: 800; border-radius: 4px; padding: 0 5px; line-height: 16px; color: #fff; background: #2f5f8a; white-space: nowrap; margin-inline-end: 4px; vertical-align: 1px; }
.d-addr { line-height: 1.4; min-width: 0; overflow-wrap: anywhere; }
.d-addr .a1 { display: block; } .d-addr .a1 b { font-weight: 800; }
.d-addr .a2, .d-addr .old { display: block; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.d-addr .old { color: #9b8d82; text-decoration: line-through; font-size: 11.5px; }
.d-bk.ok { color: var(--d-ok); border-color: #9fd3b4; margin-top: 3px; }
.d-fa { display: flex; flex-direction: column; gap: 3px; align-items: flex-start; margin-top: 3px; }
.d-chg { display: inline-block; font-size: 11px; font-weight: 800; color: #fff; background: #c0392b; border-radius: 4px; padding: 0 5px; line-height: 17px; white-space: nowrap; margin-inline-end: 4px; }
.d-chg.y { background: var(--d-warn-bg); color: #8a5a00; }
.d-seen { display: block; font-size: 11px; font-weight: 700; } .d-seen.no { color: var(--d-bad); }
.d-ib { width: 26px; height: 26px; border-radius: 7px; border: 1px solid #e3d6c3; background: #fff; display: inline-grid; place-items: center; color: #5b4636; cursor: pointer; }
.d-ib.red { border-color: #efb4a9; color: var(--d-bad); }
.d-bk { font: inherit; font-size: 11.5px; border: 1px solid #e3d6c3; border-radius: 7px; padding: 2px 7px; background: #fff; white-space: nowrap; color: #5b4636; cursor: pointer; text-decoration: none; display: inline-block; }
.acts { display: flex; flex-direction: column; gap: 4px; align-items: center; }
.d-rd { font-size: 12px; font-weight: 700; min-width: 0; }
.d-rd small { display: block; font-weight: 500; font-size: 11px; color: var(--muted); }
.d-rd.none { color: var(--d-bad); }
.oth { display: flex; flex-wrap: wrap; gap: 3px; align-items: center; }
.d-prog-t { font-size: 11.5px; color: #5b4636; margin-inline-end: 4px; }
.d-tg { display: inline-block; font-size: 10.5px; font-weight: 700; border-radius: 4px; padding: 0 5px; line-height: 16px; white-space: nowrap; background: #f3e8d8; color: #6f5a4b; }
.d-tg.warn { background: var(--d-warn-bg); color: var(--d-warn); } .d-tg.blue { background: var(--d-blue-bg); color: var(--d-blue); }
.d-tg.pur { background: #efe9ff; color: #5b4b8a; } .d-tg.dk { background: #2b211c; color: #f4cf73; }
.d-tg.ok { background: var(--d-ok-bg); color: var(--d-ok); } .d-tg.bad { background: var(--d-bad-bg); color: var(--d-bad); }
.d-hc { display: flex; flex-wrap: wrap; gap: 3px; margin-top: 2px; font-style: normal; }
.d-hc em { font-style: normal; }
.d-rd .d-hc-took, .c-mid .d-rd .d-hc-took { display: block; flex-basis: 100%; margin: 0; color: var(--d-bad); font-weight: 600; }
.d-hc-alert { margin: 0 0 8px; }
.d-hc-list { background: var(--card); border: 1px solid #efb4a9; border-radius: 10px; padding: 8px 12px; margin: 0 0 8px; display: grid; gap: 3px; }
.d-gh { display: flex; align-items: center; gap: 8px; background: #f3eee6; padding: 6px 8px; border-bottom: 1px solid #e6dccd; }
.d-gh b { font-size: 13.5px; } .d-gh .m { font-size: 11.5px; color: #6b5a4e; }
.d-later { padding: 8px 12px; font-size: 12.5px; color: #5b4636; }
.d-later summary { cursor: pointer; }

.d-toast { position: fixed; left: 50%; bottom: 28px; transform: translateX(-50%); background: #2b211c; color: #fff; border-radius: 10px; padding: 9px 16px; font-size: 13.5px; box-shadow: 0 10px 30px rgba(0,0,0,.3); z-index: 60; max-width: 90vw; }
.d-mask { position: fixed; inset: 0; background: rgba(30, 20, 14, .45); z-index: 50; display: grid; place-items: center; padding: 16px; }
.d-dlg { background: var(--card); border-radius: 14px; padding: 16px; width: min(420px, 100%); display: grid; gap: 8px; }
.d-dlg h3 { margin: 0; font-size: 17px; }
.d-dlg .rad { display: flex; gap: 8px; align-items: center; font-size: 14px; }
.d-dlg .row { display: flex; gap: 8px; margin-top: 4px; }
.d-big { background: var(--bg); border-radius: 14px; width: min(1280px, 100%); max-height: 92vh; overflow: auto; position: relative; }
.d-big .x { position: sticky; top: 8px; float: right; margin: 8px; z-index: 2; border: 1px solid var(--line); background: #fff; border-radius: 8px; width: 32px; height: 32px; cursor: pointer; }

/* iPad: making and waiting on the left, on the road on the right (§12) */
@media (max-width: 1279px) {
  .d-cols { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); grid-template-areas: "left right" "mid right"; }
  .c-left { grid-area: left; } .c-mid { grid-area: mid; } .c-right { grid-area: right; }
  /* a row is a small card: number and money, the address under it, the rider last */
  .c-mid .dr.hd, .c-right .dr.hd { display: none; }
  .c-mid .dr { grid-template-columns: 18px 40px 50px minmax(0, 1fr) auto 28px; grid-template-areas: "ck sq t no due ed" ". ad ad ad ad ad" ". rd rd rd rd bk"; row-gap: 3px; }
  .c-mid .dr > :nth-child(1) { grid-area: ck; } .c-mid .dr > :nth-child(2) { grid-area: sq; } .c-mid .dr > :nth-child(3) { grid-area: t; }
  .c-mid .dr > :nth-child(4) { grid-area: no; } .c-mid .dr > :nth-child(5) { grid-area: due; } .c-mid .dr > :nth-child(6) { grid-area: ad; }
  .c-mid .dr > :nth-child(7) { grid-area: ed; } .c-mid .dr > :nth-child(8) { grid-area: rd; } .c-mid .dr > :nth-child(9) { grid-area: bk; }
  .c-mid .d-rd small { display: inline; margin-inline-start: 6px; }
  .c-mid .d-fa { display: inline-flex; flex-direction: row; margin: 0 0 0 6px; vertical-align: middle; }
  .c-right .dr { grid-template-columns: 40px 50px minmax(0, 1fr) auto 28px; grid-template-areas: "sq t no due ed" ". ad ad ad ad" ". ac ac ac ac"; row-gap: 3px; }
  .c-right .dr > :nth-child(1) { grid-area: sq; } .c-right .dr > :nth-child(2) { grid-area: t; } .c-right .dr > :nth-child(3) { grid-area: no; }
  .c-right .dr > :nth-child(4) { grid-area: due; } .c-right .dr > :nth-child(5) { grid-area: ad; } .c-right .dr > :nth-child(6) { grid-area: ed; }
  .c-right .dr > :nth-child(7) { grid-area: ac; }
  .c-right .acts { flex-direction: row; justify-content: flex-start; }
  .d-addr .a2, .d-addr .old { white-space: normal; }
  .d-body { max-height: none; }
}
/* phone: one column at a time, rows as cards (§12) */
@media (max-width: 767px) {
  .d-ptabs { display: flex; background: var(--card); border: 1px solid var(--line); border-radius: 10px; overflow: hidden; }
  .d-ptabs button { flex: 1; border: 0; background: none; padding: 9px 0; font: inherit; font-size: 13.5px; font-weight: 700; color: #6b5a4e; border-bottom: 3px solid transparent; }
  .d-ptabs button.on { color: var(--brand); border-bottom-color: var(--brand); }
  .d-cols { grid-template-columns: minmax(0, 1fr); grid-template-areas: none; }
  .c-left, .c-mid, .c-right { grid-area: auto; }
  .d-cols[data-tab="left"] .c-mid, .d-cols[data-tab="left"] .c-right,
  .d-cols[data-tab="mid"] .c-left, .d-cols[data-tab="mid"] .c-right,
  .d-cols[data-tab="right"] .c-left, .d-cols[data-tab="right"] .c-mid { display: none; }
  .dr.hd { display: none; }
  .c-left .dr { grid-template-columns: auto minmax(0, 1fr); }
  .c-left .dr .oth { grid-column: 1 / -1; }
  .d-tools.act { position: fixed; left: 0; right: 0; bottom: 0; z-index: 40; background: #2b211c; color: #fff; padding: 9px 12px 14px; }
  .d-tools.act .d-sel { flex: 1; color: #2b211c; }
  .d-tools.act .btn:not(.primary):not(.danger) { color: #2b211c; background: #fff; }
  .d-cols.act { padding-bottom: 110px; }
}
</style>
