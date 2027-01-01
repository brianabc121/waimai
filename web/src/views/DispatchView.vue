<script setup lang="ts">
// The dispatch desk (docs/DISPATCH_DESIGN.md, mockup 01–04, 08): delivery
// orders in three columns, still being made, packed and waiting for a rider,
// on the road. A rider is given only a packed
// order (§7.3). Nothing here works out money: what is due at the door is the
// order's own "due" from the server.
import HelperAsk from '../help/HelperAsk.vue'
import { allIn, blockOf, PICK_MAX, pickMore } from '../runBlock'
import { bagText, dropRun } from '../runTag'
import { creditPending } from '../deskCredit'
import '../seqWords'
import '../handoffWords'
import { computed, defineAsyncComponent, reactive, ref, watch } from 'vue'
import { ApiError, api, get, newKey, post } from '../api'
import { money, t, toMajor, toMinor, whenText } from '../i18n'
import { useLive } from '../live'
import { mergeOrders } from '../orderMerge'
import { useNow } from '../now'
import { refused, stableKey } from '../retry'
import { can, currentRole, session } from '../session'
import { tones } from '../tones'
import type { BoardChange, CourierJob, DispatchBoard, Order, QueuedRider } from '../types'
import { columnOf, hm, lateness, minsFrom, riderWarnings } from '../dispatch'
import { addrMarked, oldAddrText, otherMarked, riderUnseen } from '../orderEdit'
import { pendingAddon } from '../addon'
import { addrText } from '../place'
import '../orderFields'
import OrderEditPanel from './OrderEditPanel.vue'
import DispatchBack from './DispatchBack.vue'
import DispatchCourier from './DispatchCourier.vue'
import CourierInfo from './CourierInfo.vue'
import CourierHandSheet from './CourierHandSheet.vue'
import { booked, courierDue, courierError, courierLate, packed as bagReady } from '../courierPickup'
import CourierFailSheet from './CourierFailSheet.vue'
import DispatchQueue from './DispatchQueue.vue'
import ZoneTag from './ZoneTag.vue'
import '../riderFloat'
import '../change'
import { changeToHand, changeToSend, doorOf } from '../deskChange'
import HandoffCheckSheet from './HandoffCheckSheet.vue'
import FailCloseSheet from './FailCloseSheet.vue'
import { useHandoffCheck, type Digits } from '../handoffStaff'
import { toVerify, waitText, withRider } from '../riderVerify'
import type { StoppedTry } from '../types'
import type { StoreHQSettings } from '../hqSettings'
import '../hqSettings' // the head office's lock texts
import '../orders'
import FailAlarm from './FailAlarm.vue'
import FailInfo from './FailInfo.vue'
import { FAIL_CODES } from '../deliveryFail'
import TroubleAlarm from './TroubleAlarm.vue'
import SwapSheet from './SwapSheet.vue'
import TroubleDesk from './TroubleDesk.vue'
import DeliveredSheet from './DeliveredSheet.vue'
import { foodText, kindText, mapsAt, minsSince, troubleOpen, type RiderTrouble, type TroubleItem } from '../riderSwap'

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

let loadSeq = 0
async function load() {
  const seq = ++loadSeq
  const snapshot = await get<DispatchBoard>(`/merchant/branches/${bid}/dispatch`)
  if (seq === loadSeq) board.value = snapshot
}
// a hint named the orders that changed: of the orders just those are sent
// again, with the rest of the board and the numbers of all its orders
async function loadSome(ids: number[]) {
  if (!board.value) return load()
  const seq = ++loadSeq
  const b = await get<DispatchBoard & { order_ids?: number[] }>(`/merchant/branches/${bid}/dispatch?ids=${ids.join(',')}`)
  if (seq !== loadSeq || !board.value) return
  const all = new Set(b.order_ids ?? [])
  const list = mergeOrders(board.value.orders, ids, b.orders, o => o.created_at).filter(o => all.has(o.id))
  // the board has one that is not here, nor was it named
  if (list.length !== all.size) return load()
  board.value = { ...b, orders: list }
}
// a board that could not be read is said: three empty columns read as "no orders" (review 21f1e0c F14-10)
const { online, error: loadError, refreshNow } = useLive(() => `/merchant/branches/${bid}/events`, load, { orders: loadSome })

const orders = computed(() => board.value?.orders ?? [])
const tz = computed(() => board.value?.timezone || orders.value[0]?.timezone)
const promise = (o: Order) => board.value?.promise[String(o.id)]
const at = (o: Order) => new Date(promise(o) ?? o.created_at).getTime()
const late = (o: Order) => { void now.value; return lateness(promise(o), Date.now()) }
const lateBy = (o: Order) => Math.max(1, Math.ceil((Date.now() - at(o)) / 60000))
const atStore = computed(() => new Set(board.value?.at_store ?? []))

// ---- the columns (§6) ----
const col = (c: string) => orders.value.filter(o => { void now.value; return columnOf(o, Date.now()) === c })
const isPlatform = (o: Order) => o.order_type === 'platform' && o.platform?.pickup === 'rider'
// a courier booked for it is coming (docs/COURIER_PICKUP_DESIGN.md §4): not the desk's to give a rider
const unassigned = (o: Order) => !o.delivery && !isPlatform(o) && o.fulfillment_status === 'awaiting_handoff' && !bookedOf(o)
const failed = (o: Order) => o.fulfillment_status === 'delivery_failed'
const left = computed(() => col('left').sort((a, b) => at(a) - at(b)))
const later = computed(() => col('later').sort((a, b) => new Date(a.release_at!).getTime() - new Date(b.release_at!).getTime()))
const riderOf = (o: Order) => unassigned(o) ? 0 : o.delivery?.rider_id ?? 0
const block = (o: Order) => blockOf(dropRun(o), !unassigned(o), riderOf(o))
// a 商家拼单 sent to one place keeps its orders together, by number, at the time of its first (SJ27)
const runAt = (xs: Order[]) => {
  const m = new Map<string, number>()
  for (const o of xs) if (dropRun(o)) { const k = block(o); m.set(k, Math.min(m.get(k) ?? Infinity, at(o))) }
  return (o: Order) => dropRun(o) ? m.get(block(o))! : at(o)
}
const mid = computed(() => {
  const xs = col('mid'), when = runAt(xs)
  return xs.sort((a, b) => Number(unassigned(b)) - Number(unassigned(a)) || when(a) - when(b) || dropRun(a) - dropRun(b) || riderOf(a) - riderOf(b) || (a.run_no ?? 0) - (b.run_no ?? 0) || at(a) - at(b))
})
// the head of a run's orders: where it goes, how many of its orders are packed, and picking all
const runHead = (o: Order, i: number) => {
  const id = dropRun(o)
  if (!id || (i > 0 && block(mid.value[i - 1]) === block(o))) return null
  const all = orders.value.filter(x => x.group_run_id === id)
  return { id, place: o.place_name || o.address_line, ready: all.filter(x => x.fulfillment_status !== 'none').length, total: all.length,
    rider: riderOf(o) ? o.delivery?.rider_name ?? '' : '', block: mid.value.filter(x => block(x) === block(o)) }
}
const idsOf = (xs: Order[]) => xs.filter(pickable).map(o => o.id)
const blockPicked = (xs: Order[]) => allIn(picked.value, idsOf(xs))
function toggleBlock(xs: Order[], e: Event) {
  const ids = idsOf(xs)
  if (blockPicked(xs)) picked.value = picked.value.filter(id => !ids.includes(id))
  else pickAll(ids)
  // none of them went in, twenty others being picked: the box the browser
  // ticked is unticked (review bea0966 F14-7)
  ;(e.target as HTMLInputElement).checked = blockPicked(xs)
}
// as many as go in one hand-out, and it says so when there are more (review d70f746 F14-8)
function pickAll(ids: number[]) {
  picked.value = pickMore(picked.value, ids)
  if (ids.some(id => !picked.value.includes(id))) say(t('dsp.pick_max', { n: PICK_MAX }))
}
const right = computed(() => col('right'))
// of a store that checks tickets or not: what a given order waits for
const verifies = (o: Order) => toVerify(o, board.value?.handoff_check !== false)
const verifyCount = computed(() => right.value.filter(verifies).length)
// when it left; of one not left yet, when it was given
const tripStart = (o: Order) => new Date((withRider(o) ? o.delivery!.assigned_at : o.handed_off_at ?? o.delivery?.picked_up_at) ?? o.created_at).getTime()
// what riders have, by rider, or by outside courier (§20; ids below 0): the one who left first on top; of one rider's
// those on the road first, then those to check (docs/RIDER_VERIFY_DESIGN.md §6)
const courierOf = (o: Order) => board.value?.couriers?.[String(o.id)]
// the courier written down for it and coming for the bag, the order still at the counter (PS13)
const bookedOf = (o: Order) => { const c = courierOf(o); return booked(c) ? c : undefined }
type Group = { id: number; name: string; phone: string; orders: Order[]; courier?: string; fee: number }
const onRoad = (g: { orders: Order[] }) => g.orders.filter(o => !withRider(o))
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
  for (const g of out) g.orders.sort((a, b) => Number(withRider(a)) - Number(withRider(b)) || tripStart(a) - tripStart(b))
  return out.sort((a, b) => tripStart(a.orders[0]) - tripStart(b.orders[0]))
})
const deliveryCounts = computed(() => new Map(groups.value.filter(g => g.id > 0 && onRoad(g).length).map(g => [g.id, onRoad(g).length])))
// "2 单 · 出发 12 分"; "2 单 · 都在等验证"; "路上 1 单 · 等验证 1 单"
function groupMeta(g: Group): string {
  const out = onRoad(g).length, n = g.orders.length
  return out === n ? t('dsp.g.meta', { n, m: since(g.orders[0], 'right') })
    : out ? t('dsp.g.mix', { a: out, b: n - out }) : t('dsp.g.wait', { n })
}
const unassignedCount = computed(() => mid.value.filter(unassigned).length)
const leftLate = computed(() => left.value.filter(o => late(o) === 'late').length)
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
const nextInQueue = computed(() => riders.value.find(r => r.next))
const queueOpen = ref(false)
const riderId = ref(0)
const rider = computed(() => riders.value.find(r => r.id === riderId.value))
// a rider the desk picked itself (a card, the list, "next"), not the next in turn put there;
// until then the pick follows the queue, also after the desk reorders it (§22)
const byHand = ref(0)
watch(riders, rs => {
  if (!riderId.value || !byHand.value || !rs.some(r => r.id === riderId.value)) { riderId.value = rs.find(r => r.next)?.id ?? 0; byHand.value = 0 }
}, { immediate: true })
function nextRider() {
  const list = onDuty.value
  if (!list.length) return
  const i = list.findIndex(r => r.id === riderId.value)
  riderId.value = byHand.value = list[(i + 1) % list.length].id
}
function pickRider(r: QueuedRider) {
  riderId.value = byHand.value = r.id
  queueOpen.value = false
}
async function queueSaved() {
  queueOpen.value = false
  say(t('dsp.queue.saved'))
  try {
    await load()
  } catch (e) {
    error.value = (e as Error).message
    void refreshNow()
  }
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
    case 'trouble': return [r.elsewhere ? t('jj.q.trouble_at', { store: r.elsewhere }) : t('jj.q.trouble'), r.carrying ? t('dsp.queue.delivering', { n: r.carrying }) : '']
    default: return [t('dsp.r.off'), r.waiting ? t('dsp.r.waiting', { n: r.waiting }) : '']
  }
}
// the one line under each waiting rider's name: how long they have waited
function queueLine(r: QueuedRider): string {
  void now.value
  const n = Date.now()
  const collect = r.waiting ? t('dsp.r.waiting', { n: r.waiting }) : ''
  const where = r.state === 'away' ? t('dsp.r.away', { d: km(r.distance_m) })
    : r.state === 'lost' ? r.located_at ? t('dsp.r.lost', { n: minsFrom(r.located_at, n) }) : t('dsp.r.no_pos') : ''
  const wait = t(where ? 'dsp.r.waited' : 'dsp.queue.waited', { n: minsFrom(r.since, n) })
  return [where, wait, collect].filter(Boolean).join(' · ')
}
const riderOption = (r: QueuedRider) => [r.display_name, r.next ? t('dsp.r.next') : '', riderLine(r)[0]].filter(Boolean).join(' · ')

// ---- giving packed orders to a rider (§7.1) ----
const handles = computed(() => can('order.handle'))
const pickable = (o: Order) => handles.value && o.fulfillment_status === 'awaiting_handoff' && !isPlatform(o) && !bookedOf(o)
const picked = ref<number[]>([])
watch(mid, l => { picked.value = picked.value.filter(id => l.some(o => o.id === id && pickable(o))) })
const pickedOrders = computed(() => mid.value.filter(o => picked.value.includes(o.id)))
const allPicked = computed(() => blockPicked(mid.value))
function togglePick(o: Order) {
  picked.value = picked.value.includes(o.id) ? picked.value.filter(x => x !== o.id) : [...picked.value, o.id]
}
function toggleAll(e: Event) {
  if (allPicked.value) picked.value = []; else pickAll(idsOf(mid.value))
  ;(e.target as HTMLInputElement).checked = allPicked.value
}
// orders already the rider's do not count twice against the trip
const adding = computed(() => pickedOrders.value.filter(o => o.delivery?.rider_id !== riderId.value).length)
const warnings = computed(() => riderWarnings(rider.value, adding.value, board.value?.trip_max ?? 3, tz.value))
const busy = ref(false)
const assignKey = stableKey()
// 派单并出发 types every bag's ticket in a sheet first (docs/HANDOFF_CHECK_DESIGN.md §6.1); 派单 alone does not
const hc = useHandoffCheck()

// ---- each order's change (docs/RIDER_FINISH_DESIGN.md §4.1, PS8): the server's, given or worked out; the desk may
// type another before the order is given, sent with what it showed was to take at the door ----
const changeOf = (o: Order): BoardChange | undefined => board.value?.change?.[String(o.id)]
const typedChange = reactive<Record<number, string>>({})
const changeEdit = ref(0)
const badTyped = (s: string, c: BoardChange) => s.trim() === '' || !isFinite(Number(s)) || Number(s) < 0 || toMinor(s) > c.max
// the change shown: as typed (while it is a good amount), else the server's
const shownChange = (o: Order) => {
  const c = changeOf(o)
  if (!c) return 0
  const s = typedChange[o.id]
  return s !== undefined && !c.given && !badTyped(s, c) ? toMinor(s) : c.change
}
const changeEditable = (o: Order) => pickable(o) && !!changeOf(o) && !changeOf(o)!.given
function editChange(o: Order) {
  if (typedChange[o.id] === undefined) typedChange[o.id] = String(toMajor(changeOf(o)?.change ?? 0))
  changeEdit.value = o.id
}
watch(mid, l => { for (const k in typedChange) if (!l.some(o => o.id === Number(k) && changeEditable(o))) delete typedChange[k] })
// before the orders go, the change out of the drawer said in one line (Q3); all paid: none
// and the orders whose balance the customer has not confirmed: the rider collects all of it (docs/BALANCE_FIRST_DESIGN.md §4.6)
// What goes to the server is what the desk saw when it pressed the button:
// the rider, the orders and each one's change are put down then (AssignPlan)
// and sent as they are once the dialog is confirmed. Read again at that
// moment they could be another rider (the pick follows the queue) and other
// orders (the board refreshes under the dialog), while the dialog still said
// "hand ₱300 to Juan" (review 21f1e0c F14-3).
interface AssignPlan {
  handoff: boolean
  rider: { id: number; display_name: string }
  list: { id: number; was: number; change?: number; due?: number }[]
}
const changeAsk = ref<{ plan: AssignPlan; name: string; sum: number; lines: { no: string; s: number }[]; pending: { no: string; s: number }[] } | null>(null)
function assign(handoff: boolean) {
  const r = rider.value
  if (!r || !pickedOrders.value.length || busy.value) return
  error.value = ''
  if (pickedOrders.value.length > PICK_MAX) { error.value = t('dsp.pick_max', { n: PICK_MAX }); return }
  for (const o of pickedOrders.value) {
    const c = changeOf(o), s = typedChange[o.id]
    if (c && !c.given && s !== undefined && badTyped(s, c)) {
      error.value = t('rf.d.bad', { no: bagText(o) || o.public_no, s: money(c.max, o.currency) })
      return
    }
  }
  // the change the rider is given now: not of orders they hold already, nor of orders with nothing to take at the
  // door any more (changeToHand, F14-4)
  const lines = pickedOrders.value
    .map(o => ({ no: bagText(o) || o.public_no, s: changeToHand(changeOf(o), shownChange(o), o.delivery?.rider_id ?? 0, r.id) }))
    .filter(x => x.s > 0)
  const sum = lines.reduce((n, x) => n + x.s, 0)
  // what the rider takes at the door, as the order's card says it (the cash rounded, LQ4): not the order's total
  // (review 21f1e0c F14-8)
  const pending = pickedOrders.value.filter(creditPending).map(o => ({ no: bagText(o) || o.public_no, s: o.cash_due ?? o.due ?? 0 }))
  const plan: AssignPlan = {
    handoff, rider: { id: r.id, display_name: r.display_name },
    list: pickedOrders.value.map(o => {
      const p = { id: o.id, was: o.delivery?.rider_id ?? 0 }
      return { ...p, ...changeToSend(changeOf(o), shownChange(o)) }
    }),
  }
  if (sum > 0 || pending.length) changeAsk.value = { plan, name: r.display_name, sum, lines, pending }
  else void doAssign(plan)
}
function changeGo() {
  const a = changeAsk.value
  changeAsk.value = null
  if (a) void doAssign(a.plan)
}
async function doAssign(plan: AssignPlan) {
  const { rider: r, handoff, list } = plan
  if (!list.length || busy.value) return
  const send = async (d: Digits) => {
    const body = { rider_id: r.id, handoff, orders: list.map(x => d[x.id] ? { ...x, check_digits: d[x.id] } : x) }
    // the key goes once the server answered, done or refused; an answer lost keeps it for the next try (F14-2)
    try {
      await post(`/merchant/branches/${bid}/dispatch/assign`, body, { 'Idempotency-Key': assignKey.for(body) })
      assignKey.done()
    } catch (e) {
      if (refused(e)) assignKey.done()
      throw e
    }
  }
  busy.value = true; error.value = ''
  try {
    if (await hc.withCheck({ title: t('hc.sh.go_t', { name: r.display_name }), go: t('hc.sh.go_out'), note: t('hc.sh.only_assign') }, send)) {
      say(t(handoff ? 'dsp.done_go' : 'dsp.done', { name: r.display_name, n: list.length }))
      for (const x of list) delete typedChange[x.id]
      picked.value = picked.value.filter(id => !list.some(x => x.id === id))
    }
  } catch (e) {
    const d = e instanceof ApiError ? e.details as Record<string, unknown> | undefined : undefined
    if (e instanceof ApiError && e.code === 'TAKEN') {
      say(d?.rider_name ? t('dsp.taken', { no: String(d.public_no), name: String(d.rider_name) }) : t('dsp.taken_off', { no: String(d?.public_no ?? '') }))
    } else if (e instanceof ApiError && e.code === 'AMOUNT_CHANGED' && d?.public_no) {
      // as the finish panel says it; the board is read again below (F14-17)
      error.value = t('dsp.bk.changed', { no: String(d.public_no) })
    } else if (e instanceof ApiError && e.code === 'CHANGE_OVER' && d?.public_no) {
      error.value = t('rf.d.bad', { no: String(d.public_no), s: money(Number((d.detail as Record<string, unknown> | undefined)?.max ?? 0), cur.value) })
    } else if (e instanceof ApiError && e.code === 'RUN_NOT_READY') {
      const x = (d?.detail ?? {}) as Record<string, number>
      error.value = t('rk.wait', { n: (x.total ?? 0) - (x.ready ?? 0), ready: x.ready ?? 0, total: x.total ?? 0 })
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
    error.value = e instanceof ApiError && e.code === 'VERSION_CONFLICT' ? t('conflict')
      : `${o.public_no}: ${e instanceof ApiError && e.code === 'HAS_COURIER' ? courierError(e, o) : (e as Error).message}`
  }
  await refreshNow()
}
function unassign(o: Order) {
  if (confirm(t('dsp.unassign_q', { no: o.public_no, name: o.delivery?.rider_name ?? '' }))) void act(o, 'unassign')
}
// "替骑手验证": the desk types the ticket's digits for a rider whose phone cannot, and the order leaves (§6, Q3)
async function verify(o: Order) {
  error.value = ''
  const name = o.delivery?.rider_name ?? ''
  try {
    if (await hc.withCheck({ title: t('vf.sheet_t', { name }), go: t('hc.sh.go_out') },
      d => post(`/merchant/orders/${o.id}/handoff`, { expected_version: o.version, ...(d[o.id] ? { check_digits: d[o.id] } : {}) })))
      say(t('dsp.done_go', { name, n: 1 }))
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'VERSION_CONFLICT' ? t('conflict') : `${o.public_no}: ${(e as Error).message}`
  }
  await refreshNow()
}
function undo(o: Order) {
  if (confirm(t('dsp.undo_q', { no: o.public_no, name: o.delivery?.rider_name ?? '' }))) void act(o, 'undo-handoff')
}
// why, one of the rider's five (docs/DELIVERY_FAIL_DESIGN.md §4.1): the store
// reporting it for the rider neither waits nor takes a photo
const failing = ref<Order | null>(null)
const failWhy = ref('')
const failNote = ref('')
function openFail(o: Order) { failing.value = o; failWhy.value = ''; failNote.value = '' }
const failReady = computed(() => !!failWhy.value && (failWhy.value !== 'other' || !!failNote.value.trim()))
async function confirmFail() {
  const o = failing.value
  if (!o || !failReady.value) return
  failing.value = null
  await act(o, 'staff-fail', { code: failWhy.value, reason: failNote.value.trim() })
}
// the red bar's "去处理": the oldest failed delivery left, in the middle column
function goFailed(o: Order) {
  tab.value = 'mid'
  requestAnimationFrame(() => {
    const el = document.querySelector<HTMLElement>(`[data-col="mid"][data-order="${CSS.escape(o.public_no)}"]`)
    el?.scrollIntoView({ block: 'center', behavior: 'smooth' })
    el?.classList.add('flash'); setTimeout(() => el?.classList.remove('flash'), 1600)
  })
}
// a failed delivery goes out again with the rider it had, as on the orders page, unless the desk picked
// another one above by hand (the next in turn put there is not); the button says who (review 4985cb9 F2-1)
// not a rider whose vehicle broke down and is not fixed (docs/RIDER_SWAP_DESIGN.md §4.5): brought back for that, it goes with the next
const troubled = (id: number) => riders.value.some(r => r.id === id && r.state === 'trouble')
const redeliverTo = (o: Order) => (byHand.value && byHand.value === riderId.value ? riderId.value : 0)
  || (o.delivery?.rider_id && !troubled(o.delivery.rider_id) ? o.delivery.rider_id : 0) || riderId.value
const redeliverName = (o: Order) => {
  const id = redeliverTo(o)
  return riders.value.find(r => r.id === id)?.display_name ?? (id === o.delivery?.rider_id ? o.delivery?.rider_name : '') ?? ''
}
function redeliver(o: Order) {
  const id = redeliverTo(o)
  if (id) void act(o, 'redeliver', { rider_id: id })
}
// a failed delivery closed: why, whose side, what is kept (FailCloseSheet, §4.4)
const closing = ref<Order | null>(null)
function closeFailed(o: Order) { closing.value = o }
function closeDone() {
  closing.value = null
  void refreshNow()
}

// ---- a rider back at the store (§8, Q11, §19): the orders they carried, the cash they hold ----
const cur = computed(() => orders.value[0]?.currency ?? currentRole()?.currency ?? 'PHP')
const backFor = ref(0)
// "完成": at the top of the right column pick the rider, or the rider's own group (docs/RIDER_FINISH_DESIGN.md
// §4.2, Q4); one sheet confirms the orders and takes in what they hand in (§4.3)
function openBack(id: number) { backFor.value = id; finPick.value = false }
const finPick = ref(false)
const riderGroups = computed(() => groups.value.filter(g => g.id > 0 && !g.courier && onRoad(g).length))
// what the rider hands in if every order goes as due (PS10): the server's
const finishOf = (id: number) => board.value?.finish?.[String(id)] ?? { back: 0, before: 0, count: 0 }
const backing = computed(() => {
  if (!backFor.value) return null
  const r = riders.value.find(x => x.id === backFor.value)
  const g = groups.value.find(x => x.id === backFor.value)
  const f = board.value?.finish?.[String(backFor.value)]
  return { id: backFor.value, name: r?.display_name ?? g?.name ?? '', float: r?.float ?? 0, floatBack: r?.float_back ?? 0,
    before: f?.before ?? (r?.cash_taken ?? 0) + (r?.float_back ?? 0), orders: g ? onRoad(g) : [] }
})
function backDone(msg: string) { backFor.value = 0; if (msg) say(msg); void refreshNow() }

// ---- an outside courier (§20, §26, Q13, PS5, PS6) ----
const couriering = ref(false)
// a failed delivery handed to a courier from its yellow card (docs/DELIVERY_FAIL_DESIGN.md §4.3, SB2): no ticket to check
// the failed delivery sent with a courier, as the board has it now: kept as it was when the sheet opened, its amount
// to collect stayed the old one after "it changed, look again" and every tap was refused (review 21f1e0c F14-5)
const courierForId = ref(0)
const courierFor = computed(() => orders.value.find(o => o.id === courierForId.value) ?? null)
function courierSent(msg: string) { couriering.value = false; courierForId.value = 0; picked.value = []; say(msg); void refreshNow() }
// a courier that brought it back undelivered ("送失败带回", §4.5, SB1): the money back to it, a failed delivery
// with its job as it was then: the board drops the job once it is ended, often before the sheet's own answer is here
const courierBack = ref<{ o: Order; job: CourierJob } | null>(null)
function courierBackDone(msg: string) { courierBack.value = null; say(msg); void refreshNow() }
// the courier handed the store the money as it left (PS5, §26): delivered is all there is to say
function courierDone(o: Order) {
  const c = courierOf(o)
  if (!c) return
  // what it handed over beyond what the order comes to now goes back to it (PS12): said before and after
  const over = o.courier_over_owed ?? 0
  const q = [t('dsp.cr.delivered_q', { s: c.service, no: o.public_no }), over > 0 ? t('dsp.cr.over_q', { s: money(over, o.currency) }) : '']
  if (!confirm(q.filter(Boolean).join('\n'))) return
  void courierAct(o, 'done', { job_id: c.id }).then(ok => { if (ok && over > 0) say(t('dsp.cr.over_done', { no: o.public_no, s: money(over, o.currency) })) })
}
// a courier written down that never came ("没来取", docs/COURIER_PICKUP_DESIGN.md §3.3, PS13): taken off, the order
// stays where it is, nothing paid back since nothing was paid, the customer never knew; what it charged, if anything
function courierCancel(o: Order) {
  const c = bookedOf(o)
  if (!c) return
  const s = prompt(t('dsp.cr.cancel_booked_q', { s: c.service, no: o.public_no }), (c.fee / 100).toFixed(2))
  if (s === null) return
  const fee = s.trim() === '' ? 0 : toMinor(s)
  if (!Number.isFinite(fee) || fee < 0) { error.value = t('dsp.cr.bad_fee'); return }
  void courierAct(o, 'cancel', { job_id: c.id, fee }).then(ok => { if (ok) say(t('dsp.cr.cancelled', { no: o.public_no, s: c.service })) })
}
// the courier written down: called from a card still cooking too (Q2), edited (§3.3), handed the bag when it comes
// (§3.4): the order and its courier as the board has them now
const courierEditId = ref(0)
const courierEdit = computed(() => { const o = orders.value.find(x => x.id === courierEditId.value); const c = o && courierOf(o); return o && c ? { o, c } : null })
const handId = ref(0)
// the order's courier, whatever it is now: the board read again while the hand-over is on its way says it is out,
// and the sheet must stay to say it was handed over
const handing = computed(() => { const o = orders.value.find(x => x.id === handId.value); const c = o && courierOf(o); return o && c ? { o, c } : null })
// that courier's run over, or another one called: a sheet left open for it closes and says so. Only hidden, it came up
// by itself for the next courier of that order (review 1184f67 F14-3, F17-4)
watch([() => handing.value?.c.id, () => courierEdit.value?.c.id], ([h, e], [wasH, wasE]) => {
  if (wasH && h !== wasH && handId.value) { handId.value = 0; error.value = t('e.COURIER_ENDED') }
  if (wasE && e !== wasE && courierEditId.value) { courierEditId.value = 0; error.value = t('e.COURIER_ENDED') }
})
function courierEdited(msg: string) { courierEditId.value = 0; say(msg); void refreshNow() }
function handed(msg: string) { handId.value = 0; say(msg); void refreshNow() }
// "等跑腿来取" on top of the middle column (Q6): one line a courier coming, the one called first on top
const waiting = computed(() => [...left.value, ...mid.value].filter(o => bookedOf(o))
  .sort((a, b) => new Date(bookedOf(a)!.created_at).getTime() - new Date(bookedOf(b)!.created_at).getTime()))
const canCall = (o: Order) => handles.value && o.kind === 'goods' && !o.delivery && !isPlatform(o) && !courierOf(o)
async function courierAct(o: Order, what: 'done' | 'cancel', body: Record<string, unknown>): Promise<boolean> {
  error.value = ''
  let ok = true
  try {
    await post(`/merchant/orders/${o.id}/courier/${what}`, body)
  } catch (e) {
    ok = false
    error.value = `${o.public_no}: ${courierError(e, o)}`
  }
  await refreshNow()
  return ok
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
  error.value = ''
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
  error.value = ''
  try { await api('PUT', `/merchant/branches/${bid}/dispatch/settings`, { trip_max: n }) } catch (e) { error.value = (e as Error).message }
  await refreshNow()
}
// the wait at the door and the reminder of a failed delivery (docs/DELIVERY_FAIL_DESIGN.md §4.1, §4.3)
async function setFailMinutes(key: 'fail_wait' | 'fail_remind') {
  const wait = key === 'fail_wait', lo = wait ? 3 : 5, hi = wait ? 30 : 60
  const s = prompt(t(wait ? 'sb.d.wait_q' : 'sb.d.remind_q'), String(board.value?.[key] ?? (wait ? 10 : 15)))
  if (s === null) return
  const n = Number(s)
  if (!Number.isInteger(n) || n < lo || n > hi) { error.value = t(wait ? 'sb.d.wait_bad' : 'sb.d.remind_bad'); return }
  error.value = ''
  try { await api('PUT', `/merchant/branches/${bid}/dispatch/settings`, { [key]: n }) } catch (e) { error.value = (e as Error).message }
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
  error.value = ''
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
const hcAlerts = computed(() => { void now.value; return [...mid.value, ...right.value.filter(withRider)].filter(o => {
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
  }
  for (const o of [...mid.value, ...right.value]) {
    if (unseenAssign(o)) out.push(`s${o.id}.${o.delivery!.assignment_version}`)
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
  // only what is on now: an order unassigned again, a rider stuck again, rings again (F14-14)
  rang = new Set(a)
})

// ---- a rider whose vehicle broke down (docs/RIDER_SWAP_DESIGN.md §4.2, §4.3, §4.7) ----
const troubles = computed(() => board.value?.troubles ?? [])
const troubleOf = (id: number) => troubles.value.find(x => x.rider_id === id)
// the red bar: told and nobody arranged for the orders still in the bags
const alarmItems = computed<TroubleItem[]>(() => troubles.value.filter(x => x.status === 'open' && (x.carried?.length ?? 0) > 0)
  .map(x => ({ id: x.id, riderId: x.rider_id, name: x.rider_name, kind: x.kind, at: x.reported_at, n: x.carried?.length ?? 0, place: x.place_note })))
// a breakdown whose rider carries nothing on the road any more: its own line on top of the right column
const troubleOnly = computed(() => troubles.value.filter(x => !groups.value.some(g => g.id === x.rider_id)))
const troubleHead = (x: RiderTrouble) => t('jj.d.head', { kind: kindText(x.kind), time: hm(x.reported_at, tz.value), food: foodText(x.food) })
const troublePos = (x: RiderTrouble) => {
  const lat = x.now_lat ?? x.lat, lng = x.now_lng ?? x.lng
  return lat != null && lng != null ? { url: mapsAt(lat, lng), at: x.now_at ?? x.located_at } : null
}
// who is on the way to take the bags over, if anyone
const comingTo = (x: RiderTrouble) => (x.swaps ?? []).find(s => s.status === 'going' && s.mode === 'meet')?.to_name ?? ''
const swapFor = ref(0)
// the day's deliveries done, late or not (§4.8, Q12)
const deliveredOpen = ref(false)
function swapDone(msg: string) { swapFor.value = 0; say(msg); void refreshNow() }
const reportFor = ref<{ id: number; name: string } | null>(null)
function reported(msg: string) { reportFor.value = null; say(msg); void refreshNow() }
async function troubleFixed(x: RiderTrouble) {
  if (!confirm(t('jj.d.fixed_q', { name: x.rider_name }))) return
  error.value = ''
  try {
    await post(`/merchant/branches/${bid}/riders/${x.rider_id}/trouble/fixed`, {}, { 'Idempotency-Key': newKey() })
    say(t('jj.d.fixed_done', { name: x.rider_name }))
  } catch (e) { error.value = (e as Error).message }
  await refreshNow()
}
// an order's change of rider: on the way to it, or taken over
// made again at the store after its rider broke down (§4.9), not out again yet
const remade = (o: Order) => o.swap?.mode === 'remake' && !o.delivery?.picked_up_at
const swapGoing = (o: Order) => o.swap?.status === 'going' && o.swap.mode === 'meet' ? o.swap : null
const swapTaken = (o: Order) => o.swap?.status === 'done' && o.swap.mode === 'meet' && o.delivery?.rider_id === o.swap.to_rider_id ? o.swap : null
// past the time the new rider was to be there, by 5 minutes or more
const takeLate = (o: Order) => { void now.value; const s = swapGoing(o); return s?.eta_meet ? minsSince(s.eta_meet, Date.now()) : 0 }
// the new rider reads the ticket's last 3 digits on the phone, the desk types them (§4.4)
async function staffTake(o: Order) {
  const s = swapGoing(o)
  if (!s) return
  let digits = ''
  if (s.check_on) {
    const d = prompt(t('jj.d.take_q', { no: o.public_no, name: s.to_name }))
    if (d === null) return
    digits = d.trim()
  }
  let float = false
  if (s.float_with && s.float) {
    if (!confirm(t('jj.t.float', { s: money(s.float, o.currency) }))) return
    float = true
  } else if (!s.check_on && !confirm(`${t('jj.d.take')} · ${o.public_no} → ${s.to_name}`)) return
  error.value = ''
  try {
    await post(`/merchant/swaps/${s.id}/take`, { digits, float_taken: float })
    say(t('jj.d.taken_done', { no: o.public_no, name: s.to_name }))
  } catch (e) {
    const code = e instanceof ApiError ? e.code : ''
    error.value = `${o.public_no}: ${code === 'CHECK_WRONG' ? t('hc.bad.plain') : code === 'CHECK_REQUIRED' ? t('hc.required') : (e as Error).message}`
  }
  await refreshNow()
}
async function swapCancel(o: Order) {
  const s = swapGoing(o)
  if (!s || !confirm(t('jj.d.cancel_q', { no: o.public_no, name: s.to_name }))) return
  error.value = ''
  try { await post(`/merchant/swaps/${s.id}/cancel`, {}, { 'Idempotency-Key': newKey() }) } catch (e) { error.value = `${o.public_no}: ${(e as Error).message}` }
  await refreshNow()
}
// after how many minutes an unarranged breakdown chimes again (§4.2, 3–30)
async function setSwapRemind() {
  const s = prompt(t('jj.d.remind_q'), String(board.value?.swap_remind ?? 5))
  if (s === null) return
  const n = Number(s)
  if (!Number.isInteger(n) || n < 3 || n > 30) { error.value = t('jj.d.remind_bad'); return }
  error.value = ''
  try { await api('PUT', `/merchant/branches/${bid}/dispatch/settings`, { swap_remind: n }) } catch (e) { error.value = (e as Error).message }
  await refreshNow()
}

// ---- phone: one column at a time (§12) ----
const tab = ref<'left' | 'mid' | 'right'>('mid')
const unseenIn = (g: { orders: Order[] }) => g.orders.filter(riderUnseen).length
const when = (iso: string) => whenText(iso, tz.value)
</script>

<template>
  <div class="ox warm dsp" data-testid="dispatch">
    <div class="page ox-page">
      <div class="ox-head">
        <div><div class="d-page-name"><h1>{{ t('dsp.title') }}</h1>
          <span class="d-live" :class="{ off: !online }" data-testid="dp-live"><i></i>{{ online ? t('dsp.live') : t('dsp.offline') }}</span>
        </div><p class="ox-sub">{{ t('dsp.sub') }}</p></div>
        <div class="ox-acts">
          <HelperAsk />
          <button type="button" class="btn small d-next-hint" data-testid="dp-queue-open" aria-haspopup="dialog" @click="queueOpen = true">
            <span>{{ t('dsp.queue.next') }}</span><b>{{ nextInQueue?.display_name || '—' }}</b><span aria-hidden="true">⌄</span>
          </button>
          <button type="button" class="btn small" data-testid="dp-sound" @click="toggleSound">{{ sound ? t('dsp.sound_on') : t('dsp.sound_off') }}</button>
          <details class="d-settings" data-testid="dp-settings">
            <summary class="btn small">{{ t('dsp.settings') }} ⌄</summary>
            <div class="d-settings-body">
              <button v-if="can('settings')" type="button" class="btn small" data-testid="dp-trip-max" @click="setTripMax">{{ t('dsp.trip_max', { n: board?.trip_max ?? 3 }) }}</button>
              <span v-else class="muted small">{{ t('dsp.trip_max', { n: board?.trip_max ?? 3 }) }}</span>
              <template v-if="can('settings')">
                <button type="button" class="btn small" data-testid="dp-fail-wait" @click="setFailMinutes('fail_wait')">{{ t('sb.d.wait_set', { n: board?.fail_wait ?? 10 }) }}</button>
                <button type="button" class="btn small" data-testid="dp-fail-remind" @click="setFailMinutes('fail_remind')">{{ t('sb.d.remind_set', { n: board?.fail_remind ?? 15 }) }}</button>
                <button type="button" class="btn small" data-testid="dp-swap-remind" @click="setSwapRemind">{{ t('jj.d.remind_set', { n: board?.swap_remind ?? 5 }) }}</button>
              </template>
              <template v-else>
                <span class="muted small">{{ t('sb.d.wait_set', { n: board?.fail_wait ?? 10 }) }}</span>
                <span class="muted small">{{ t('sb.d.remind_set', { n: board?.fail_remind ?? 15 }) }}</span>
                <span class="muted small">{{ t('jj.d.remind_set', { n: board?.swap_remind ?? 5 }) }}</span>
              </template>
              <button v-if="can('settings') && board" type="button" class="btn small" :class="{ 'd-hc-off': !board.handoff_check }"
                :title="hqLock ? t('ls.st.locked_hint') : t('hc.set.hint')" :disabled="hqLock"
                data-testid="dp-handoff-check" :data-on="board.handoff_check" @click="toggleCheck">{{ t('hc.set.btn', { s: t(board.handoff_check ? 'hc.set.on' : 'hc.set.off') }) }}<span
                  v-if="hqLock" class="d-tg dk" style="margin-inline-start:4px" data-testid="dp-handoff-check-hq">{{ t('ls.st.locked') }}</span></button>
              <span v-else-if="board" class="muted small" :title="t('hc.set.hint')">{{ t('hc.set.btn', { s: t(board.handoff_check ? 'hc.set.on' : 'hc.set.off') }) }}</span>
              <div class="d-busy" data-testid="dp-busy" :title="t('dsp.busy.hint')">
                <span class="l">{{ t('dsp.busy') }}</span>
                <button v-for="(m, i) in busyMinutes" :key="i" type="button" :class="{ on: busyLevel === i }" :data-busy="i" :disabled="!handles" @click="setBusy(i)">{{ t('dsp.busy.' + i) }} {{ signed(m) }}</button>
                <button v-if="can('settings')" type="button" class="ed" data-testid="dp-busy-edit" @click="editBusy">{{ t('dsp.busy.edit') }}</button>
              </div>
            </div>
          </details>
          <button type="button" class="btn small" data-testid="dp-delivered" @click="deliveredOpen = true">{{ t('jj.dl.open', { n: board?.delivered_today ?? 0 }) }}</button>
          <router-link class="btn small" to="/merchant/orders">{{ t('dsp.to_orders') }} ›</router-link>
        </div>
      </div>

      <div v-if="loadError" class="banner bad" data-testid="dp-load-error"><b>{{ t(board ? 'dsp.load_stale' : 'dsp.load_never') }}</b>
        <span class="muted small">{{ loadError }}</span>
        <button class="ghost small" type="button" data-testid="dp-load-again" @click="refreshNow()">{{ t('dsp.load_again') }}</button></div>
      <div v-if="error" class="banner bad" data-testid="dp-error">{{ error }}</div>
      <FailAlarm :orders="orders" :now="now" :sound="sound" @go="goFailed" />
      <TroubleAlarm :items="alarmItems" :now="now" :sound="sound" :remind="board?.swap_remind" @go="x => (swapFor = x.riderId)" />
      <!-- the bags stopped at the counter today (docs/HANDOFF_CHECK_DESIGN.md §6.2) -->
      <button v-if="board?.stopped_today" type="button" class="d-hc-stopped" data-testid="dp-hc-stopped" :data-n="board.stopped_today"
        @click="showStopped = !showStopped">{{ t('hc.dp.stopped', { n: board.stopped_today }) }} {{ showStopped ? '‹' : '›' }}</button>
      <div v-for="o in hcAlerts" :key="'hc' + o.id" class="d-alert warn d-hc-alert" data-testid="dp-hc-alert">🔔 {{ t('hc.dp.alert', {
        seq: bagText(o) || o.public_no, who: whoTried(stopOf(o)!) }) }}</div>
      <div v-if="showStopped && stopped.length" class="d-hc-list" data-testid="dp-hc-list">
        <b>{{ t('hc.dp.list_t') }}</b>
        <div v-for="(x, i) in stopped" :key="i" class="small" data-testid="dp-hc-li">{{ t('hc.dp.li', { time: hm(x.at, tz), who: whoTried(x), bag: bagText(x.bag) || x.bag.public_no })
          }}{{ x.for ? t('hc.dp.li_for', { seq: bagText(x.for) || x.for.public_no }) : '' }} <span class="muted">· {{ t('hc.dp.li_typed', { d: x.typed }) }}</span></div>
        <div v-if="(board?.stopped_today ?? 0) > stopped.length" class="muted small">{{ t('hc.dp.list_more') }}</div>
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
          <div class="d-ch">
            <span class="d-stage-icon" aria-hidden="true"><svg viewBox="0 0 24 24"><path d="M4 13h16v2a4 4 0 0 1-4 4H8a4 4 0 0 1-4-4v-2Zm-2 0h2m16 0h2M8 9c0-1 1-2 1-3m3 3c0-1 1-2 1-3m3 3c0-1 1-2 1-3"/></svg></span>
            <div><h2>{{ t('dsp.c.left') }} <span class="cnt">{{ left.length }}</span></h2><small>{{ t('dsp.c.left_hint') }}</small></div>
          </div>
          <div class="d-body">
            <div v-for="o in left" :key="o.id" class="dr" :class="late(o)" :data-order="o.public_no" data-col="left">
              <div class="d-row-top">
                <span class="d-no"><b class="d-seq" data-testid="dp-seq">{{ bagText(o) }}</b><i class="d-bd" :style="{ background: o.brand_color || '#c0392b' }"></i><router-link :to="{ path: '/merchant/orders', query: { order: o.id } }">{{ o.public_no }}</router-link></span>
                <span class="d-t" :class="late(o)">{{ late(o) === 'late' ? t('dsp.over', { n: lateBy(o) }) : t('dsp.min', { n: since(o, 'left') }) }}</span>
              </div>
              <span class="oth">
                <ZoneTag v-if="o.zone_name" class="d-zone" :name="o.zone_name" :color="o.zone_color" />
                <small v-if="o.scheduled_for" class="muted">{{ t('dsp.sched_at', { time: hm(o.scheduled_for, tz) }) }}</small>
                <small v-else class="muted">{{ late(o) === 'late' ? t('dsp.min', { n: since(o, 'left') }) : t('dsp.before', { time: hm(promise(o), tz) }) }}</small>
                <span v-if="rushed(o)" class="d-tg warn">{{ t('dsp.rushed1') }}</span>
                <span v-if="pendingAddon(o)" class="d-tg pur">{{ t('dsp.addon') }}</span>
                <span v-if="remade(o)" class="d-tg bad" data-testid="dp-remake" :title="t('jj.k.remake_hint')">{{ t('jj.k.remake') }}</span>
                <span v-if="o.note" class="d-tg">{{ t('dsp.has_note') }}</span>
                <span v-if="o.kind === 'parcel'" class="d-tg blue">{{ t('dsp.parcel') }}</span>
                <span v-if="isPlatform(o)" class="d-tg dk">{{ o.platform?.name }}</span>
                <span v-if="o.delivery" class="d-tg blue" data-testid="dp-rider-kept">{{ t('dsp.rider_kept', { name: o.delivery.rider_name }) }}</span>
                <button v-if="o.delivery && handles && o.delivery.status === 'assigned'" type="button" class="d-bk" data-testid="dp-unassign" @click="unassign(o)">{{ t('dsp.unassign') }}</button>
                <!-- a courier takes a while to come: called while it is still cooking (docs/COURIER_PICKUP_DESIGN.md Q2) -->
                <button v-if="canCall(o)" type="button" class="d-bk" data-testid="dp-courier-call" @click="courierForId = o.id">{{ t('dsp.cr.call') }}</button>
              </span>
              <span class="d-prog-t">{{ t('dsp.ready', { r: readyN(o), n: live(o).length }) }}</span>
              <progress v-if="live(o).length" class="d-progress" :value="readyN(o)" :max="live(o).length" :aria-label="t('dsp.ready', { r: readyN(o), n: live(o).length })"></progress>
              <CourierInfo v-if="bookedOf(o)" class="d-cri" :job="bookedOf(o)!" :order="o" :now="now" :tz="tz">
                <template v-if="handles">
                  <button type="button" class="d-bk" disabled :title="t('dsp.cr.go_hand_no')" data-testid="dp-courier-hand">{{ t('dsp.cr.hand_no') }}</button>
                  <button type="button" class="d-bk" data-testid="dp-courier-edit" @click="courierEditId = o.id">{{ t('dsp.cr.edit') }}</button>
                  <button type="button" class="d-bk" data-testid="dp-courier-cancel" @click="courierCancel(o)">{{ t('dsp.cr.cancel') }}</button>
                </template>
              </CourierInfo>
            </div>
            <div v-if="board && !left.length" class="d-none">{{ t('dsp.empty') }}</div>
            <details v-if="later.length" class="d-later" data-testid="dp-later">
              <summary>{{ t('dsp.later', { n: later.length }) }}</summary>
              <div v-for="o in later" :key="o.id" class="small">{{ hm(o.scheduled_for, tz) }} · {{ o.public_no }}</div>
            </details>
          </div>
          <div class="d-foot">{{ t('dsp.total', { n: left.length }) }}<span v-if="later.length">{{ t('dsp.sched_n', { n: later.length }) }}</span><span v-if="leftLate" class="bad" data-testid="dp-late">{{ t('dsp.late_n', { n: leftLate }) }}</span></div>
        </section>

        <!-- middle: packed, nobody has it yet -->
        <section class="d-col c-mid" data-testid="dp-mid">
          <div class="d-ch">
            <span class="d-stage-icon" aria-hidden="true"><svg viewBox="0 0 24 24"><path d="M12 3 4 7.5v9L12 21l8-4.5v-9L12 3Zm0 9 8-4.5M12 12 4 7.5m8 4.5v9M8 5.2l8 4.5"/></svg></span>
            <div><h2>{{ t('dsp.c.mid') }} <span class="cnt">{{ mid.length }}</span></h2><small>{{ t('dsp.c.mid_sub') }}</small></div><span class="sp"></span>
            <button v-if="showPlatform" type="button" class="btn small" data-testid="dp-platform" @click="placing = true">＋ {{ t('dsp.platform_order') }}</button>
            <button v-if="handles" type="button" class="btn small" data-help="dsp-courier" :disabled="!picked.length" :title="t('dsp.cr.hint')" data-testid="dp-courier" @click="couriering = true">{{ t('dsp.cr.btn') }}</button></div>
          <div v-if="handles" class="d-select-bar">
            <label class="ck"><input type="checkbox" :checked="allPicked" :indeterminate="picked.length > 0 && !allPicked" :disabled="!mid.some(pickable)" data-testid="dp-pick-all" @change="toggleAll">{{ t('dsp.picked', { n: picked.length }) }}</label>
            <span>{{ t('dsp.unassigned_n', { n: unassignedCount }) }}</span>
          </div>
          <div class="d-body">
            <!-- the couriers coming for a bag (docs/COURIER_PICKUP_DESIGN.md §4, Q6): one told at the counter whose it is -->
            <div v-if="waiting.length" class="d-crw" data-testid="dp-courier-waiting">
              <b>{{ t('dsp.cr.waiting') }} <span class="cnt">{{ waiting.length }}</span></b>
              <div v-for="o in waiting" :key="'cw' + o.id" class="d-crw-r" :class="{ late: courierLate(o, bookedOf(o), now) }" :data-order="o.public_no" data-testid="dp-courier-waiting-row">
                <span class="d-crw-w"><b>{{ bookedOf(o)!.service }}<template v-if="bookedOf(o)!.rider"> · {{ bookedOf(o)!.rider }}</template></b>
                  → <b class="d-seq">{{ bagText(o) }}</b> {{ o.public_no }}
                  <small class="muted">· {{ bagReady(o) ? t('dsp.cr.bags', { n: o.bags ?? 1 }) : t('dsp.cr.cooking') }} · {{ t('dsp.cr.booked_at', { time: hm(bookedOf(o)!.created_at, tz) }) }} · {{ t('dsp.cr.waited', { n: minsFrom(bookedOf(o)!.created_at, now) }) }}<template
                    v-if="courierDue(o)"> · {{ t('dsp.cr.pay_first', { s: money(courierDue(o), o.currency) }) }}</template></small></span>
                <button v-if="handles" type="button" class="d-bk ok" data-help="dsp-courier-hand" :disabled="!bagReady(o)" :title="bagReady(o) ? undefined : t('dsp.cr.hand_no')"
                  data-testid="dp-courier-waiting-hand" @click="handId = o.id">{{ bagReady(o) ? t('dsp.cr.hand') : t('dsp.cr.hand_no') }}</button>
              </div>
            </div>
            <template v-for="(o, i) in mid" :key="o.id">
            <div v-if="runHead(o, i)" class="d-run" data-testid="dp-run" :data-run="runHead(o, i)!.id">
              <label class="ck"><input v-if="handles && runHead(o, i)!.block.some(pickable)" type="checkbox" :checked="blockPicked(runHead(o, i)!.block)" data-testid="dp-run-pick" @change="toggleBlock(runHead(o, i)!.block, $event)">{{ t('rk.pick') }}</label>
              <b>{{ t('rk.desk', { place: runHead(o, i)!.place, ready: runHead(o, i)!.ready, total: runHead(o, i)!.total }) }}<template v-if="runHead(o, i)!.rider"> · {{ runHead(o, i)!.rider }}</template></b>
              <small v-if="runHead(o, i)!.ready < runHead(o, i)!.total" class="d-run-w" data-testid="dp-run-wait">{{ t('rk.wait', { n: runHead(o, i)!.total - runHead(o, i)!.ready, ready: runHead(o, i)!.ready, total: runHead(o, i)!.total }) }}</small>
              <small v-else-if="runHead(o, i)!.total > (board?.trip_max ?? 3)" class="muted">{{ t('rk.split') }}</small>
            </div>
              <div class="dr" :class="[late(o), { sel: picked.includes(o.id), fail: failed(o), chg: addrMarked(o) }]" :data-order="o.public_no" data-col="mid">
                <span class="d-check"><input v-if="pickable(o)" type="checkbox" :checked="picked.includes(o.id)" :data-pick="o.public_no" :aria-label="o.public_no" @change="togglePick(o)"><span
                  v-else-if="bookedOf(o)" class="d-crk" :title="t('dsp.cr.not_pick')" data-testid="dp-courier-nopick">🛵</span></span>
                <div class="d-row-top">
                  <span class="d-no"><b class="d-seq" data-testid="dp-seq">{{ bagText(o) }}</b><i class="d-bd" :style="{ background: o.brand_color || '#c0392b' }"></i><router-link :to="{ path: '/merchant/orders', query: { order: o.id } }">{{ o.public_no }}</router-link>
                    <small v-if="o.kind === 'parcel'" class="d-tg blue">{{ t('dsp.parcel') }}</small></span>
                  <span class="d-t" :class="late(o)">{{ late(o) === 'late' ? t('dsp.over', { n: lateBy(o) }) : t('dsp.min', { n: since(o, 'mid') }) }}</span>
                </div>
                <div class="d-row-details">
                <span class="d-addr" :title="isPlatform(o) ? undefined : addrText(o)">
                  <template v-if="isPlatform(o)"><span class="d-tg dk">{{ o.platform?.name }}</span> {{ t('dsp.platform_no', { s: o.platform?.order_no || o.public_no }) }}
                    <button v-if="handles" type="button" class="d-bk ok" data-testid="dp-platform-took" @click="act(o, 'handoff')">{{ t('dsp.platform_took') }}</button></template>
                  <template v-else>
                    <span class="a2">{{ o.address_line }}</span>
                    <span v-if="o.zone_name || o.address_unit" class="a1"><ZoneTag v-if="o.zone_name" class="d-zone" :name="o.zone_name" :color="o.zone_color" /><b v-if="o.address_unit">{{ t('of.address_unit') }} {{ o.address_unit }}</b></span>
                    <span v-if="addrMarked(o)" class="d-chg" data-testid="dp-addr-changed">{{ t('oe.tag.addr') }} {{ o.old_address ? hm(o.old_address.at, tz) : '' }}</span>
                    <span v-else-if="otherMarked(o)" class="d-chg y">{{ t('oe.tag.details') }}</span>
                    <span v-if="o.old_address" class="old" :title="when(o.old_address.at)">{{ t('oe.old_addr') }}: {{ oldAddrText(o) }}</span>
                    <span v-if="riderUnseen(o)" class="d-seen no">{{ t('oe.rider_unseen') }}</span>
                    <span v-if="failed(o)" class="d-tg warn">{{ t('dsp.failed') }}</span>
                    <span v-if="remade(o)" class="d-tg bad" data-testid="dp-remake" :title="t('jj.k.remake_hint')">{{ t('jj.k.remake') }}</span>
                    <span v-if="creditPending(o)" class="d-tg warn" data-testid="dp-credit-pending-tag">{{ t('bf.pending', { s: money(o.credit_wanted ?? 0, o.currency) }) }}</span>
                    <span v-if="nearOf(o)" class="d-near" data-testid="dp-near"><i>{{ t('dsp.near') }}</i>{{ nearText(o) }}</span>
                  </template>
                </span>
                <span class="d-due"><span v-if="isPlatform(o)" class="d-paid">{{ t('dsp.platform_due') }}</span><span v-else-if="paidUp(o)" class="d-paid">{{ t('dsp.paid') }}</span>
                  <template v-else><b class="d-money">{{ money(o.cash_due ?? o.due ?? 0, o.currency) }}</b><small>{{ t('dsp.h.due') }}</small></template></span>
                </div>
                <FailInfo v-if="failed(o)" :o="o" :now="now" class="d-fail" />
                <CourierInfo v-if="bookedOf(o)" class="d-cri" :job="bookedOf(o)!" :order="o" :now="now" :tz="tz">
                  <template v-if="handles">
                    <button type="button" class="d-bk ok" data-testid="dp-courier-hand" @click="handId = o.id">{{ t('dsp.cr.hand') }}</button>
                    <button type="button" class="d-bk" data-testid="dp-courier-edit" @click="courierEditId = o.id">{{ t('dsp.cr.edit') }}</button>
                    <button type="button" class="d-bk" data-testid="dp-courier-cancel" @click="courierCancel(o)">{{ t('dsp.cr.cancel') }}</button>
                  </template>
                </CourierInfo>
                <!-- a courier carries no change of the store's: what is due it hands over at the counter (review 1184f67 F14-10) -->
                <div v-if="changeOf(o) && !isPlatform(o) && !bookedOf(o)" class="d-cl" data-testid="dp-change" :data-change="shownChange(o)">
                  <span v-if="o.cash_tender">{{ t('rf.d.tender', { s: money(o.cash_tender, o.currency) }) }}</span>
                  <span class="d-cl-c">{{ t('rf.d.change_l') }}<input v-if="changeEdit === o.id && changeEditable(o)" v-model="typedChange[o.id]" class="d-cl-in"
                      :class="{ bad: badTyped(typedChange[o.id] ?? '', changeOf(o)!) }" inputmode="decimal" :aria-label="t('rf.d.edit')" data-testid="dp-change-in"
                      @keydown.enter="changeEdit = 0" @blur="changeEdit = 0"><b v-else class="d-money">{{ money(shownChange(o), o.currency) }}</b><button
                      v-if="changeEditable(o) && changeEdit !== o.id" type="button" class="d-cl-e" :title="t('rf.d.edit')" :aria-label="t('rf.d.edit')"
                      data-testid="dp-change-edit" @click="editChange(o)">✎</button><small v-if="changeOf(o)!.guess && typedChange[o.id] === undefined">（{{ t('rf.d.guess', { s: money(changeOf(o)!.back, o.currency) }) }}）</small></span>
                  <span v-if="changeOf(o)!.store" class="d-cl-s" data-testid="dp-change-store" :data-store="changeOf(o)!.store">{{ shownChange(o) ? t('zl.d.store', { s: money(changeOf(o)!.store!, o.currency) }) : t('zl.d.credit') }}</span>
                  <span v-else-if="o.tender_change?.why" class="d-cl-w" data-testid="dp-change-cannot">{{ t('zl.d.cannot') }}</span>
                  <span>{{ t('rf.d.back', { s: money(doorOf(changeOf(o)!) + shownChange(o) + (changeOf(o)!.store ?? 0), o.currency) }) }}</span>
                </div>
                <div class="d-row-actions">
                <button v-if="canEdit(o)" type="button" class="d-inline" :class="{ red: addrMarked(o) }" :data-edit="o.public_no" @click="editing = o">{{ t('oe.btn') }}</button>
                <span class="d-rd" :class="{ none: unassigned(o) }">
                  <template v-if="isPlatform(o)">{{ t('dsp.platform_rider') }}</template>
                  <template v-else-if="o.delivery">{{ o.delivery.rider_name }}</template>
                  <template v-else-if="bookedOf(o)">{{ t('dsp.cr.state.booked') }}</template>
                  <template v-else-if="failed(o)">{{ o.courier_fail?.service || t('dsp.failed') }}</template>
                  <template v-else>{{ t('dsp.no_rider') }}</template>
                  <!-- a failed delivery: sent again (the rider it had, or the one picked), with a courier (SB2), or closed -->
                  <span v-if="failed(o) && handles" class="d-fa">
                    <button type="button" class="d-bk" data-testid="dp-redeliver" :disabled="!redeliverTo(o) || !!bookedOf(o)" :title="bookedOf(o) ? t('dsp.cr.not_pick') : undefined" @click="redeliver(o)">{{ redeliverName(o) ? t('dsp.redeliver_to', { name: redeliverName(o) }) : t('dsp.redeliver') }}</button>
                    <button v-if="!courierOf(o)" type="button" class="d-bk" data-testid="dp-fail-courier" @click="courierForId = o.id">{{ t('dsp.cr.btn') }}</button>
                    <!-- a parcel shipment is sent again, not closed here (review 21f1e0c B37-4) -->
                    <button v-if="o.kind !== 'parcel'" type="button" class="d-bk" data-testid="dp-close-failed" @click="closeFailed(o)">{{ t('dsp.close_failed') }}</button>
                  </span>
                  <span v-if="checking(o)" class="d-hc">
                    <em v-if="!o.ticket_printed_at" class="d-tg warn" data-testid="dp-hc-no-ticket">{{ t('hc.dp.no_ticket') }}</em>
                    <small v-if="stopOf(o)" class="d-hc-took" data-testid="dp-hc-took">{{ t('hc.dp.took', { time: hm(stopOf(o)!.at, tz), who: whoTried(stopOf(o)!) }) }}</small>
                  </span>
                </span>
                </div>
              </div>
            </template>
            <div v-if="board && !mid.length" class="d-none">{{ t('dsp.empty') }}</div>
          </div>
          <div v-if="handles" class="d-tools" :class="{ act: picked.length }" data-testid="dp-tools">
            <div class="d-tool-row">
              <select v-model.number="riderId" class="d-sel" :aria-label="t('dsp.pick_rider')" data-testid="dp-rider" @change="byHand = riderId">
                <option :value="0" disabled>{{ t('dsp.pick_rider') }}</option>
                <option v-for="r in riders" :key="r.id" :value="r.id" :data-rider="r.username">{{ riderOption(r) }}</option>
              </select>
              <button type="button" class="btn small" :disabled="onDuty.length < 2" data-testid="dp-next" @click="nextRider">{{ t('dsp.next_rider') }}</button>
            </div>
            <div v-for="(w, i) in warnings" :key="i" class="d-alert warn" data-testid="dp-warn">{{ w }}</div>
            <div class="d-tool-row">
              <span class="muted small">{{ t('dsp.trip_max', { n: board?.trip_max ?? 3 }) }}</span><span class="sp"></span>
              <button type="button" class="btn small d-outline" :disabled="!picked.length || !riderId || busy" :title="t('dsp.assign_go_hint')" data-testid="dp-assign-go" @click="assign(true)">{{ t('dsp.assign_go') }}</button>
              <button type="button" class="btn small primary" :disabled="!picked.length || !riderId || busy" data-testid="dp-assign" @click="assign(false)">{{ t('dsp.assign', { n: picked.length }) }}</button>
            </div>
          </div>
          <div class="d-foot">{{ t('dsp.total', { n: mid.length }) }}<span v-if="board?.due_mid" data-testid="dp-due-mid">{{ t('dsp.due_sum', { s: money(board.due_mid, cur) }) }}</span><span v-if="unassignedCount" class="bad">{{ t('dsp.unassigned_n', { n: unassignedCount }) }}</span><span v-if="midLate" class="bad">{{ t('dsp.late_n', { n: midLate }) }}</span></div>
        </section>

        <!-- right: given to a rider, by rider: to check, in yellow, or on the road (docs/RIDER_VERIFY_DESIGN.md §6, mockup 4) -->
        <section class="d-col c-right" data-testid="dp-right">
          <div class="d-ch">
            <span class="d-stage-icon" aria-hidden="true"><svg viewBox="0 0 24 24"><circle cx="5" cy="17" r="3"/><circle cx="19" cy="17" r="3"/><path d="m5 17 4-8 5 8m-5-8h6l4 8m-4-8-1-4h4"/></svg></span>
            <div><h2>{{ t('dsp.c.right') }} <span class="cnt">{{ right.length }}</span><span v-if="verifyCount" class="d-wn" data-testid="dp-wait-n" :data-n="verifyCount">{{ t('dsp.c.right_wait', { n: verifyCount }) }}</span></h2><small>{{ t('dsp.c.right_sub') }}</small></div><span class="sp"></span>
            <div v-if="handles && riderGroups.length" class="d-fin">
              <button type="button" class="btn small primary" data-testid="dp-finish" @click="finPick = !finPick">{{ t('dsp.fin.btn') }}</button>
              <div v-if="finPick" class="d-fin-pop" data-testid="dp-finish-pop">
                <b>{{ t('dsp.fin.pick') }}</b>
                <button v-for="g in riderGroups" :key="g.id" type="button" class="d-fin-r" :data-rider="g.name" @click="openBack(g.id)">
                  <span>{{ g.name }}</span><span class="muted">{{ t('dsp.fin.pick_row', { n: onRoad(g).length, s: money(finishOf(g.id).back, cur) }) }}</span></button>
              </div>
            </div>
          </div>
          <div class="d-body">
            <div v-for="x in troubleOnly" :key="'tr' + x.id" class="d-gh tr" data-testid="dp-trouble-only" :data-group="x.rider_name" :data-status="x.status">
              <b>{{ x.rider_name }}</b><span class="d-trl">{{ troubleHead(x) }}</span>
              <span class="m">{{ comingTo(x) ? t('jj.d.handing', { name: comingTo(x) }) : t('jj.d.handed') }}</span>
              <span class="sp"></span>
              <a v-if="x.rider_phone" class="d-bk" :href="'tel:' + x.rider_phone">{{ t('dsp.call') }}</a>
              <button v-if="handles" type="button" class="d-bk" data-testid="dp-trouble-fixed" @click="troubleFixed(x)">{{ t('jj.r.fixed') }}</button>
              <button v-if="handles" type="button" class="d-bk ok" data-testid="dp-back" @click="openBack(x.rider_id)">{{ t('dsp.fin.btn') }}</button>
            </div>
            <template v-for="g in groups" :key="g.id">
              <div class="d-gh" :class="{ cr: g.courier, tr: !g.courier && troubleOf(g.id) }" :data-group="g.name" :data-courier="g.courier">
                <b>{{ g.name }}</b><span class="d-gseq" data-testid="dp-group-seq">{{ g.orders.map(bagText).filter(Boolean).join(' ') }}</span><span v-if="g.courier" class="m">{{ g.fee ? t('dsp.cr.group_meta', { n: g.orders.length, fee: money(g.fee, cur) }) : t('dsp.recon.courier_n', { n: g.orders.length }) }}</span>
                <span v-else class="m" data-testid="dp-group-meta">{{ groupMeta(g) }}</span>
                <span v-if="unseenIn(g)" class="d-chg">{{ t('dsp.unseen_n', { n: unseenIn(g) }) }}</span>
                <!-- the rider's vehicle broke down (docs/RIDER_SWAP_DESIGN.md §4.2, §4.7) -->
                <template v-if="!g.courier && troubleOf(g.id)">
                  <span class="d-trl" data-testid="dp-trouble" :data-status="troubleOf(g.id)!.status">{{ troubleHead(troubleOf(g.id)!) }}<template v-if="troubleOf(g.id)!.place_note"> · {{ troubleOf(g.id)!.place_note }}</template></span>
                  <span v-if="comingTo(troubleOf(g.id)!)" class="m">{{ t('jj.d.handing', { name: comingTo(troubleOf(g.id)!) }) }}</span>
                  <span v-if="troublePos(troubleOf(g.id)!)" class="m">{{ t('jj.d.pos', { n: minsSince(troublePos(troubleOf(g.id)!)!.at, now) }) }}<template v-if="troubleOf(g.id)!.battery != null"> · {{ t('jj.d.battery', { n: troubleOf(g.id)!.battery! }) }}</template></span>
                </template>
                <span class="sp"></span>
                <template v-if="!g.courier && troubleOf(g.id)">
                  <a v-if="troublePos(troubleOf(g.id)!)" class="d-bk" :href="troublePos(troubleOf(g.id)!)!.url" target="_blank" rel="noopener">{{ t('jj.d.see') }}</a>
                  <button v-if="handles && troubleOpen(troubleOf(g.id))" type="button" class="d-bk bad" data-testid="dp-swap" @click="swapFor = g.id">{{ t('jj.d.swap') }}</button>
                  <button v-if="handles" type="button" class="d-bk" data-testid="dp-trouble-fixed" @click="troubleFixed(troubleOf(g.id)!)">{{ t('jj.r.fixed') }}</button>
                </template>
                <button v-else-if="handles && g.id > 0 && !g.courier && onRoad(g).length" type="button" class="d-bk" data-testid="dp-trouble-report" @click="reportFor = { id: g.id, name: g.name }">{{ t('jj.d.report') }}</button>
                <a v-if="g.phone" class="d-bk" :href="'tel:' + g.phone">{{ t('dsp.call') }}</a>
                <button v-if="handles && g.id > 0 && (onRoad(g).length || troubleOf(g.id))" type="button" class="d-bk ok" data-testid="dp-back" @click="openBack(g.id)">{{ t('dsp.fin.btn') }}</button>
              </div>
              <div v-for="o in g.orders" :key="o.id" class="dr" :class="[late(o), { chg: addrMarked(o), wait: withRider(o) }]" :data-order="o.public_no" data-col="right" :data-wait="withRider(o) ? 1 : 0">
                <div class="d-row-top">
                  <span class="d-no"><b class="d-seq" data-testid="dp-seq">{{ bagText(o) }}</b><i class="d-bd" :style="{ background: o.brand_color || '#c0392b' }"></i><router-link :to="{ path: '/merchant/orders', query: { order: o.id } }">{{ o.public_no }}</router-link>
                    <em v-if="withRider(o)" class="d-wn" data-testid="dp-hc-todo">{{ waitText(o, now, board?.handoff_check !== false) }}</em>
                    <em v-else-if="o.fulfillment_status === 'out_for_delivery'" class="d-tg blue" data-testid="dp-left">{{ t('dsp.left_n', { n: since(o, 'right') }) }}</em>
                    <small v-if="o.kind === 'parcel'" class="d-tg blue">{{ t('dsp.parcel') }}</small></span>
                  <span v-if="late(o) === 'late'" class="d-t late">{{ t('dsp.over', { n: lateBy(o) }) }}</span>
                </div>
                <div class="d-row-details">
                <span class="d-addr" :title="addrText(o)">
                  <span class="a2">{{ o.address_line }}</span>
                  <span v-if="o.zone_name || o.address_unit" class="a1"><ZoneTag v-if="o.zone_name" class="d-zone" :name="o.zone_name" :color="o.zone_color" /><b v-if="o.address_unit">{{ t('of.address_unit') }} {{ o.address_unit }}</b></span>
                  <span v-if="addrMarked(o)" class="d-chg" data-testid="dp-addr-changed">{{ t('oe.tag.addr') }} {{ o.old_address ? hm(o.old_address.at, tz) : '' }}</span>
                  <span v-else-if="otherMarked(o)" class="d-chg y">{{ t('oe.tag.details') }}</span>
                  <span v-if="o.old_address" class="old" :title="when(o.old_address.at)">{{ t('oe.old_addr') }}: {{ oldAddrText(o) }}</span>
                  <span v-if="riderUnseen(o)" class="d-seen no">{{ t('oe.rider_unseen') }}</span>
                  <span v-if="o.fulfillment_status === 'arrived'" class="d-tg blue">{{ t('dsp.arrived', { n: minsFrom(o.delivery?.arrived_at, now) }) }}</span>
                  <span v-if="atStore.has(o.id)" class="d-tg">{{ t('dsp.at_store') }}</span>
                  <span v-if="courierOf(o)" class="d-cr" data-testid="dp-courier-rider">{{ courierOf(o)!.rider }}<a v-if="courierOf(o)!.track_url" :href="courierOf(o)!.track_url" target="_blank" rel="noopener noreferrer"><template v-if="courierOf(o)!.rider"> · </template>{{ t('dsp.cr.track_link') }} ↗</a></span>
                  <span v-if="courierOf(o) && o.courier_over_owed" class="d-tg warn" style="margin-inline-start:4px" data-testid="dp-courier-over">{{ t('dsp.cr.over', { s: money(o.courier_over_owed, o.currency) }) }}</span></span>
                <span class="d-due"><span v-if="paidUp(o)" class="d-paid">{{ t('dsp.paid') }}</span>
                  <template v-else><b class="d-money">{{ money(o.cash_due ?? o.due ?? 0, o.currency) }}</b><small>{{ t('dsp.h.due') }}</small></template></span>
                </div>
                <div v-if="swapGoing(o) || swapTaken(o) || o.trouble" class="d-sw" data-testid="dp-swap-row">
                  <template v-if="swapGoing(o)">
                    <span class="d-tg warn" data-testid="dp-swap-wait">{{ t('jj.d.wait_take', { name: swapGoing(o)!.to_name, time: hm(swapGoing(o)!.eta_meet, tz) }) }}</span>
                    <span v-if="takeLate(o) >= 5" class="d-tg bad">{{ t('jj.d.late_take', { n: takeLate(o) }) }}</span>
                    <span v-if="swapGoing(o)!.lost_at" class="d-tg bad" data-testid="dp-swap-lost">{{ t('jj.d.lost', { name: swapGoing(o)!.to_name }) }}</span>
                    <button v-if="handles" type="button" class="d-bk" data-testid="dp-swap-take" @click="staffTake(o)">{{ t('jj.d.take') }}</button>
                    <button v-if="handles" type="button" class="d-bk" data-testid="dp-swap-cancel" @click="swapCancel(o)">{{ t('jj.d.cancel') }}</button>
                  </template>
                  <template v-else-if="swapTaken(o)">
                    <span class="d-tg blue" data-testid="dp-swap-taken">{{ t('jj.d.taken_from', { name: swapTaken(o)!.from_name, time: hm(swapTaken(o)!.taken_at, tz) }) }}</span>
                    <small v-if="swapTaken(o)!.eta_drop" class="muted">{{ t('jj.d.new_eta', { time: hm(swapTaken(o)!.eta_drop, tz) }) }}</small>
                  </template>
                  <span v-else class="d-tg bad" data-testid="dp-swap-trouble">{{ t('jj.d.tag') }}</span>
                </div>
                <div v-if="changeOf(o)" class="d-cl" data-testid="dp-change" :data-change="changeOf(o)!.change">
                  <span v-if="o.cash_tender">{{ t('rf.d.tender', { s: money(o.cash_tender, o.currency) }) }}</span>
                  <span>{{ t('rf.d.change', { s: money(changeOf(o)!.change, o.currency) }) }}</span>
                  <span v-if="changeOf(o)!.store" class="d-cl-s" data-testid="dp-change-store" :data-store="changeOf(o)!.store">{{ t('zl.d.store', { s: money(changeOf(o)!.store!, o.currency) }) }}</span>
                  <span>{{ t('rf.d.back', { s: money(changeOf(o)!.back, o.currency) }) }}</span>
                </div>
                <!-- at the counter: 5 wrong tries, no ticket, a bag taken by mistake (docs/HANDOFF_CHECK_DESIGN.md §6.2) -->
                <div v-if="withRider(o) && checking(o) && (stuck.has(o.id) || !o.ticket_printed_at || stopOf(o))" class="d-hc">
                  <em v-if="stuck.has(o.id)" class="d-tg bad" data-testid="dp-hc-stuck">{{ t('hc.dp.stuck') }}</em>
                  <em v-if="!o.ticket_printed_at" class="d-tg warn" data-testid="dp-hc-no-ticket">{{ t('hc.dp.no_ticket') }}</em>
                  <small v-if="stopOf(o)" class="d-hc-took" data-testid="dp-hc-took">{{ t('hc.dp.took', { time: hm(stopOf(o)!.at, tz), who: whoTried(stopOf(o)!) }) }}</small>
                </div>
                <div v-if="withRider(o)" class="d-row-actions">
                  <button v-if="canEdit(o)" type="button" class="d-inline" :class="{ red: addrMarked(o) }" :data-edit="o.public_no" @click="editing = o">{{ t('oe.btn') }}</button>
                  <button v-if="handles" type="button" class="d-bk" data-testid="dp-unassign" @click="unassign(o)">{{ t('dsp.unassign') }}</button>
                  <button v-if="handles" type="button" class="d-bk" data-testid="dp-verify" @click="verify(o)">{{ t(verifies(o) ? 'vf.for_rider' : 'handoff_rider') }}</button>
                  <span class="sp"></span>
                  <small class="d-sn" :class="unseenAssign(o) ? 'bad' : o.delivery!.seen_at ? 'ok' : ''" data-testid="dp-seen">{{ t(o.delivery!.seen_at ? 'vf.seen' : 'vf.unseen') }}</small>
                </div>
                <div v-else class="d-row-actions">
                  <button v-if="canEdit(o)" type="button" class="d-inline" :class="{ red: addrMarked(o) }" :data-edit="o.public_no" @click="editing = o">{{ t('oe.btn') }}</button>
                  <button v-if="handles && atStore.has(o.id)" type="button" class="d-bk" data-testid="dp-undo" @click="undo(o)">↶ {{ t('dsp.undo') }}</button>
                  <button v-if="handles && o.delivery" type="button" class="d-bk" data-testid="dp-fail" @click="openFail(o)">{{ t('dsp.fail') }}</button>
                  <template v-if="handles && courierOf(o)">
                    <button type="button" class="d-bk ok" data-testid="dp-courier-done" @click="courierDone(o)">{{ t('dsp.cr.delivered') }}</button>
                    <button type="button" class="d-bk bad" data-testid="dp-courier-fail" @click="courierBack = { o, job: courierOf(o)! }">{{ t('sb.cf.btn') }}</button>
                  </template>
                </div>
              </div>
            </template>
            <div v-if="board && !right.length" class="d-none">{{ t('dsp.empty') }}</div>
          </div>
          <div class="d-foot">{{ t('dsp.total', { n: right.length }) }}<span v-if="board?.due_right" data-testid="dp-due-right">{{ t('dsp.due_sum', { s: money(board.due_right, cur) }) }}</span><span v-if="rightLate" class="bad">{{ t('dsp.late_n', { n: rightLate }) }}</span></div>
        </section>
      </div>
    </div>

    <DispatchQueue v-if="queueOpen" :riders="riders" :delivery-counts="deliveryCounts" :branch-id="bid" :editable="handles" :line="queueLine" :timezone="tz" :refresh="load"
      @close="queueOpen = false" @saved="queueSaved" @pick="pickRider" />
    <div v-if="toast" class="d-toast" data-testid="dp-toast">{{ toast }}</div>

    <!-- the store reports the delivery failed for the rider -->
    <div v-if="failing" class="d-mask" @click.self="failing = null">
      <div class="d-dlg" data-testid="dp-fail-sheet">
        <h3>{{ t('dsp.fail_title', { no: failing.public_no }) }}</h3>
        <p class="muted small">{{ t('dsp.fail_hint') }}</p>
        <label v-for="r in FAIL_CODES" :key="r" class="rad"><input v-model="failWhy" type="radio" :value="r" :data-reason="r">{{ t('sb.code.' + r) }}</label>
        <input v-model="failNote" class="input" maxlength="150" :placeholder="t('dsp.fail_note')" data-testid="dp-fail-note">
        <div class="row"><span class="sp"></span><button type="button" class="btn" @click="failing = null">{{ t('dsp.cancel') }}</button>
          <button type="button" class="btn primary" :disabled="!failReady" data-testid="dp-fail-go" @click="confirmFail">{{ t('dsp.fail_go') }}</button></div>
      </div>
    </div>

    <div v-if="placing" class="d-mask" @click.self="placing = false">
      <div class="d-big" data-testid="dp-platform-sheet">
        <button type="button" class="x" :title="t('dsp.close')" @click="placing = false">✕</button>
        <PlatformOrderView />
      </div>
    </div>

    <DispatchCourier v-if="couriering || courierFor" :orders="courierFor ? [courierFor] : pickedOrders" :currency="cur"
      :names="board?.courier_names ?? []" @close="couriering = false; courierForId = 0" @done="courierSent"
      @refresh="refreshNow()" />
    <DispatchCourier v-if="courierEdit" :key="'ce' + courierEdit.c.id" :orders="[courierEdit.o]" :job="courierEdit.c" :currency="cur"
      :names="board?.courier_names ?? []" @close="courierEditId = 0" @done="courierEdited" @refresh="refreshNow()" />
    <CourierHandSheet v-if="handing" :key="'ch' + handing.c.id" :order="handing.o" :job="handing.c" @close="handId = 0" @done="handed"
      @refresh="refreshNow()" @edit="courierEditId = handing.o.id; handId = 0" />
    <CourierFailSheet v-if="courierBack" :key="'cf' + courierBack.o.id" :order="courierBack.o" :job="courierBack.job"
      :gone="!!board && courierOf(courierBack.o)?.id !== courierBack.job.id" @close="courierBack = null" @done="courierBackDone" />
    <HandoffCheckSheet v-if="hc.sheet.value" :sheet="hc.sheet.value" @go="hc.go" @close="hc.close" />
    <DeliveredSheet v-if="deliveredOpen" :branch-id="bid" :timezone="tz" @close="deliveredOpen = false" />
    <SwapSheet v-if="swapFor" :key="'sw' + swapFor" :branch-id="bid" :rider-id="swapFor" :currency="cur" :timezone="tz" :now="now" @close="swapFor = 0" @done="swapDone" />
    <TroubleDesk v-if="reportFor" :key="'td' + reportFor.id" :branch-id="bid" :rider-id="reportFor.id" :name="reportFor.name" @close="reportFor = null" @done="reported" />
    <FailCloseSheet v-if="closing" :key="'fc' + closing.id" :order="closing" @done="closeDone" @close="closing = null" />

    <DispatchBack v-if="backing" :key="'bk' + backing.id" :branch-id="bid" :rider-id="backing.id" :name="backing.name" :orders="backing.orders"
      :changes="board?.change ?? {}" :before="backing.before" :float="backing.float" :float-back="backing.floatBack" :currency="cur"
      @close="backFor = 0" @changed="refreshNow" @done="backDone" />

    <!-- the change out of the drawer before the orders go (Q3) -->
    <div v-if="changeAsk" class="d-mask" @click.self="changeAsk = null">
      <div class="d-dlg" data-testid="dp-change-sheet">
        <h3>{{ t('rf.d.c_title', { name: changeAsk.name }) }}</h3>
        <template v-if="changeAsk.sum > 0">
          <div class="d-cs-sum" data-testid="dp-change-sum">{{ t('rf.d.c_sum', { s: money(changeAsk.sum, cur) }) }}</div>
          <div class="d-cs-lines"><span v-for="x in changeAsk.lines" :key="x.no">{{ x.no }} {{ money(x.s, cur) }}</span></div>
          <p class="muted small">{{ t('rf.d.c_tip') }}</p>
        </template>
        <div v-for="x in changeAsk.pending" :key="'p' + x.no" class="banner warn small" data-testid="dp-credit-pending">{{ x.no }} · {{ t('bf.pending_rider', { s: money(x.s, cur) }) }}</div>
        <div class="row"><span class="sp"></span><button type="button" class="btn" @click="changeAsk = null">{{ t('dsp.cancel') }}</button>
          <button type="button" class="btn primary" data-testid="dp-change-go" @click="changeGo">{{ changeAsk.plan.handoff ? t('dsp.assign_go') : t('dsp.assign', { n: changeAsk.plan.list.length }) }}</button></div>
      </div>
    </div>

    <OrderEditPanel v-if="editing" :key="'oe' + editing.id + '.' + editing.version" :order="editing" :can-log="can('order.view')" @close="editing = null" @saved="edited" />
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
.d-page-name { display: flex; align-items: center; gap: 10px; }
.d-next-hint.btn { gap: 6px; background: #fbedd6; border-color: #dec49c; color: #79501a; }
.d-next-hint b { color: #34271d; }
.d-settings { position: relative; }
.d-fail { margin: 4px 0 2px; padding: 6px 8px; border-radius: 7px; background: #fff3d6; }
.dr.flash { outline: 3px solid #e5352b; outline-offset: 1px; transition: outline-color .3s; }
.d-settings summary { cursor: pointer; list-style: none; }
.d-settings summary::-webkit-details-marker { display: none; }
.d-settings-body { position: absolute; z-index: 5; inset-inline-end: 0; inset-block-start: calc(100% + 5px); width: min(310px, 86vw); display: grid; gap: 7px; padding: 10px; border: 1px solid var(--line); border-radius: 9px; background: var(--card); box-shadow: 0 10px 28px #36251a26; }

.d-busy { display: flex; align-items: center; flex-wrap: wrap; border: 1px solid var(--line); border-radius: 9px; overflow: hidden; background: var(--card); font-size: 12.5px; }
.d-hc-stopped { align-self: flex-start; font: inherit; font-size: 12.5px; font-weight: 700; color: var(--d-bad); background: var(--d-bad-bg); border: 1px solid #efb4a9; border-radius: 9px; padding: 4px 10px; cursor: pointer; }
.d-busy .l { padding: 4px 9px; color: #6b5a4e; background: #f3ece2; white-space: nowrap; }
.d-busy button { font: inherit; font-size: 12.5px; border: 0; border-inline-start: 1px solid var(--line); background: none; padding: 4px 9px; color: #4a3a30; cursor: pointer; white-space: nowrap; }
.d-busy button.on { background: #2f1810; color: #fff; font-weight: 800; }
.d-busy button:disabled:not(.on) { cursor: default; opacity: .7; }
.d-busy button.ed { color: var(--d-blue); }
.d-near { display: inline-flex; align-items: center; gap: 4px; font-size: 11.5px; color: #1f5e3a; }
.d-near i { font-style: normal; font-weight: 800; color: #fff; background: #2f8a55; border-radius: 50%; width: 18px; height: 18px; display: inline-grid; place-items: center; font-size: 11px; }
.d-cr { font-size: 11.5px; color: var(--muted); }
.d-cri { margin-top: 4px; }
.d-crk { font-size: 14px; cursor: help; }
.d-crw { border: 1px solid #b9d2ec; background: #f3f8fd; border-radius: 10px; padding: 6px 8px; display: grid; gap: 4px; margin-bottom: 8px; font-size: 13px; }
.d-crw .cnt { font-weight: 700; color: #2f6fb0; }
.d-crw-r { display: flex; gap: 8px; align-items: center; justify-content: space-between; border-top: 1px dashed #cfe0f1; padding-top: 4px; }
.d-crw-r.late { background: #fff4d6; border-radius: 6px; }
.d-crw-w { overflow-wrap: anywhere; }
.d-cr a { color: var(--d-blue); }
.d-gh.cr { background: #f3eee6; }
/* a rider whose vehicle broke down (docs/RIDER_SWAP_DESIGN.md §4.2) */
.d-gh.tr { background: #fbe4df; border-bottom-color: #efc1b8; }
.d-trl { font-size: 11.5px; font-weight: 800; color: var(--d-bad); }
.d-sw { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 6px; }
.d-ptabs { display: none; }
.d-cols { display: grid; gap: 10px; grid-template-columns: minmax(0, .83fr) minmax(0, 1.35fr) minmax(0, 1fr); align-items: stretch; }
.d-col { background: var(--card); border: 1px solid var(--line); border-radius: 12px; display: flex; flex-direction: column; min-width: 0; overflow: hidden; }
.d-ch { min-height: 61px; padding: 9px 11px; border-bottom: 1px solid var(--line); display: flex; align-items: center; gap: 8px; background: #fbf3e3; flex-wrap: wrap; }
.c-mid .d-ch { background: #fcf0ea; }
.c-right .d-ch { background: #eef4f9; }
.d-ch h2 { font-size: 16px; margin: 0; }
.d-ch small { font-size: 11.5px; font-weight: 500; color: var(--muted); }
.d-ch .cnt { display: inline-block; min-width: 20px; text-align: center; font-size: 11px; font-weight: 800; background: #f3e5ca; color: #805715; border-radius: 10px; padding: 0 5px; line-height: 19px; vertical-align: 1px; }
.c-mid .cnt { background: #f9e0d9; color: var(--d-bad); }
.c-right .cnt { background: #e0ebf7; color: var(--d-blue); }
.d-stage-icon { display: grid; place-items: center; flex: none; width: 29px; height: 29px; border-radius: 8px; color: #805715; background: #f4e7ce; }
.c-mid .d-stage-icon { color: var(--d-bad); background: #f9e0d9; }
.c-right .d-stage-icon { color: var(--d-blue); background: #e0ebf7; }
.d-stage-icon svg { width: 17px; height: 17px; stroke: currentColor; fill: none; stroke-width: 1.6; stroke-linecap: round; stroke-linejoin: round; }
.d-fin { position: relative; }
.d-fin-pop { position: absolute; right: 0; top: calc(100% + 6px); z-index: 20; background: var(--card); border: 1px solid var(--line); border-radius: 12px; box-shadow: 0 10px 28px rgba(40, 25, 15, .18); padding: 10px; display: grid; gap: 6px; min-width: 240px; }
.d-fin-pop b { font-size: 13px; }
.d-fin-r { font: inherit; display: flex; justify-content: space-between; gap: 10px; align-items: baseline; padding: 7px 9px; border: 1px solid var(--line); border-radius: 9px; background: var(--card); color: inherit; cursor: pointer; text-align: left; }
.d-fin-r:hover { border-color: var(--brand); }
.d-fin-r .muted { font-size: 12px; white-space: nowrap; }
.sp { flex: 1; }
.d-select-bar { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: center; gap: 4px 8px; padding: 7px 10px; border-bottom: 1px solid var(--line); background: #faf5ec; color: var(--muted); font-size: 12px; }
.d-select-bar .ck { display: inline-flex; gap: 6px; align-items: center; }
.d-tools { padding: 8px 10px; border-top: 1px solid var(--line); display: grid; gap: 6px; background: #faf5ec; }
.d-tool-row { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.d-sel { border: 1px solid #decab3; border-radius: 7px; background: var(--card); padding: 5px 8px; font-size: 13px; font-weight: 600; flex: 1 1 110px; min-width: 0; width: auto; }
.d-outline.btn { color: var(--brand); border-color: #dfae9f; }
.d-alert { border-radius: 8px; padding: 5px 9px; font-size: 12.5px; line-height: 1.45; }
.d-alert.warn { background: var(--d-warn-bg); color: #6b3c00; }
.d-chips { display: flex; gap: 5px; flex-wrap: wrap; }
.d-body { flex: 1; min-height: 135px; max-height: calc(100dvh - var(--shell-top, 0px) - 240px); overflow: auto; scrollbar-width: thin; scrollbar-color: #aa8d67 #f5ede1; }
.d-foot { padding: 7px 11px; border-top: 1px solid var(--line); background: #faf5ec; font-size: 11.5px; color: #695748; display: flex; justify-content: space-between; flex-wrap: wrap; gap: 3px 9px; }
.d-none { padding: 18px; text-align: center; color: var(--muted); font-size: 13px; }

.dr { display: grid; min-width: 0; gap: 5px; padding: 9px 11px; border-bottom: 1px solid var(--line); font-size: 12.5px; }
/* a 商家拼单 to one place: its orders under one head (SJ27) */
.d-run { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 10px; padding: 7px 11px; background: #fff7e6; border-bottom: 1px solid var(--line); border-left: 3px solid #d48806; font-size: 12.5px; }
.d-run .ck { display: inline-flex; align-items: center; gap: 4px; font-weight: 600; }
.d-run-w { color: #ad4e00; flex-basis: 100%; }
.c-mid .dr { grid-template-columns: 15px minmax(0, 1fr); column-gap: 8px; }
.c-mid .dr > :not(.d-check) { grid-column: 2; }
.d-check { grid-row: 1 / span 3; padding-top: 3px; }
.d-row-top { display: flex; align-items: baseline; justify-content: space-between; flex-wrap: wrap; gap: 4px 8px; }
.d-row-details { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 5px 8px; }
.d-due { display: flex; align-items: end; flex-direction: column; }
.d-due small { color: var(--muted); font-size: 10.5px; }
.d-row-actions { display: flex; align-items: center; flex-wrap: wrap; gap: 4px 8px; }
.d-row-actions:empty { display: none; }
.d-seq { min-width: 22px; text-align: center; padding: 1px 4px; border-radius: 5px; color: var(--muted); background: #f4eee4; font-size: 11.5px; font-variant-numeric: tabular-nums; }
.d-progress { appearance: none; width: 100%; height: 4px; border: 0; border-radius: 6px; overflow: hidden; background: #e9dfd1; color: #a06922; }
.d-progress::-webkit-progress-bar { background: #e9dfd1; }
.d-progress::-webkit-progress-value { background: #a06922; }
.d-progress::-moz-progress-bar { background: #a06922; }
.d-gseq { font-weight: 800; margin-inline-start: 6px; }
.dr input[type=checkbox] { margin: 2px 0 0; }
.dr.sel { background: #fff6f1; }
.dr.wait { background: #fffaeb; box-shadow: inset 4px 0 #e0a43a; }
.d-wn { display: inline-block; font-style: normal; font-size: 11px; font-weight: 800; color: #8a5a00; background: #fdeec8; border: 1px solid #ecd08a; border-radius: 10px; padding: 0 7px; line-height: 17px; white-space: nowrap; margin-inline-start: 5px; }
.d-sn { font-size: 11px; color: var(--muted); } .d-sn.ok { color: var(--d-ok); } .d-sn.bad { color: var(--d-bad); }
.dr.late { box-shadow: inset 3px 0 #c0392b; } .dr.soon { box-shadow: inset 3px 0 #d99a1e; }
.dr.chg .d-addr { background: #fff0ed; border-radius: 6px; }
.dr.fail { background: #fff8e6; }
.d-t { font-variant-numeric: tabular-nums; font-size: 11.5px; color: var(--muted); }
.d-t.late { padding: 1px 5px; border-radius: 4px; color: var(--d-bad); background: var(--d-bad-bg); font-weight: 800; }
.d-t.soon { color: var(--d-warn); }
.d-no { font-weight: 800; display: flex; flex-wrap: wrap; align-items: center; gap: 4px; min-width: 0; white-space: nowrap; }
.d-no a { color: inherit; text-decoration: none; } .d-no a:hover { text-decoration: underline; }
.d-bd { width: 8px; height: 8px; border-radius: 2px; display: inline-block; flex: none; }
.d-money { font-variant-numeric: tabular-nums; font-weight: 800; white-space: nowrap; }
.d-paid { font-size: 11.5px; font-weight: 700; color: var(--d-ok); background: var(--d-ok-bg); border-radius: 9px; padding: 0 7px; white-space: nowrap; }
.d-zone { font-size: 10.5px; font-weight: 800; border-radius: 4px; padding: 0 5px; line-height: 16px; margin-inline-end: 4px; vertical-align: 1px; }
.d-addr { line-height: 1.4; min-width: 0; overflow-wrap: anywhere; }
.d-addr .a1 { display: block; } .d-addr .a1 b { font-weight: 800; }
.d-addr .a2, .d-addr .old { display: block; overflow-wrap: anywhere; }
.d-addr .old { color: #9b8d82; text-decoration: line-through; font-size: 11.5px; }
.d-bk.ok { color: var(--d-ok); border-color: #9fd3b4; margin-top: 3px; }
.d-bk.bad { color: #b3261e; border-color: #ebb5ae; }
.d-fa { display: flex; flex-direction: column; gap: 3px; align-items: flex-start; margin-top: 3px; }
.d-chg { display: inline-block; font-size: 11px; font-weight: 800; color: #fff; background: #c0392b; border-radius: 4px; padding: 0 5px; line-height: 17px; white-space: nowrap; margin-inline-end: 4px; }
.d-chg.y { background: var(--d-warn-bg); color: #8a5a00; }
.d-seen { display: block; font-size: 11px; font-weight: 700; } .d-seen.no { color: var(--d-bad); }
.d-inline { padding: 2px 0; border: 0; background: none; font: inherit; font-size: 11.5px; font-weight: 700; color: var(--brand); cursor: pointer; }
.d-inline:hover { text-decoration: underline; }
.d-bk { font: inherit; font-size: 11.5px; border: 1px solid #e3d6c3; border-radius: 7px; padding: 2px 7px; background: #fff; white-space: nowrap; color: #5b4636; cursor: pointer; text-decoration: none; display: inline-block; }
.d-bk:disabled { opacity: .55; cursor: not-allowed; }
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
.d-gh { display: flex; align-items: center; flex-wrap: wrap; gap: 4px 7px; background: #f7f1e6; padding: 7px 10px; border-bottom: 1px solid #e6dccd; }
.d-gh b { font-size: 13.5px; } .d-gh .m { font-size: 11.5px; color: #6b5a4e; }
.d-later { padding: 8px 12px; font-size: 12.5px; color: #5b4636; }
.d-later summary { cursor: pointer; }

.d-toast { position: fixed; left: 50%; bottom: 28px; transform: translateX(-50%); background: #2b211c; color: #fff; border-radius: 10px; padding: 9px 16px; font-size: 13.5px; box-shadow: 0 10px 30px rgba(0,0,0,.3); z-index: 60; max-width: 90vw; }
.d-mask { position: fixed; inset: 0; background: rgba(30, 20, 14, .45); z-index: 50; display: grid; place-items: center; padding: 16px; }
.d-dlg { background: var(--card); border-radius: 14px; padding: 16px; width: min(420px, 100%); display: grid; gap: 8px; }
.d-dlg h3 { margin: 0; font-size: 17px; }
.d-dlg .rad { display: flex; gap: 8px; align-items: center; font-size: 14px; }
.d-dlg .row { display: flex; gap: 8px; margin-top: 4px; }
/* each order's change (docs/RIDER_FINISH_DESIGN.md §4.1) */
.d-cl { display: flex; flex-wrap: wrap; gap: 2px 10px; font-size: 11.5px; color: var(--muted); }
.d-cl-c { display: inline-flex; align-items: center; gap: 3px; color: var(--ink, #2a1d14); }
.d-cl-c small { color: var(--muted); font-size: 11px; }
.d-cl-s { color: #1d7a46; font-weight: 700; }
.d-cl-w { color: #8a5a00; }
.d-cl-in { width: 76px; font: inherit; font-weight: 700; padding: 1px 4px; border: 1px solid var(--line); border-radius: 6px; }
.d-cl-in.bad { border-color: var(--d-bad); }
.d-cl-e { border: 0; background: none; color: var(--brand); cursor: pointer; font-size: 12px; padding: 0 2px; }
.d-cs-sum { font-size: 18px; font-weight: 800; }
.d-cs-lines { display: flex; flex-wrap: wrap; gap: 4px 12px; font-size: 13px; color: var(--muted); font-variant-numeric: tabular-nums; }
.d-big { background: var(--bg); border-radius: 14px; width: min(1280px, 100%); max-height: 92vh; overflow: auto; position: relative; }
.d-big .x { position: sticky; top: 8px; float: right; margin: 8px; z-index: 2; border: 1px solid var(--line); background: #fff; border-radius: 8px; width: 32px; height: 32px; cursor: pointer; }

/* a computer: the three columns reach the bottom of the screen however few orders there are, each scrolling
   inside (brian 2026-12-20: a big empty space under them); a short window keeps them at least 420 px.
   The column heads and the send bar stay their size; an empty column says so in its middle. */
@media (min-width: 901px) {
  .dsp .page { display: flex; flex-direction: column; box-sizing: border-box; height: calc(100dvh - var(--shell-top, 0px)); }
  .d-cols { flex: 1 1 0; min-height: 420px; grid-template-rows: minmax(0, 1fr); }
  .d-col { min-height: 0; }
  .d-col > :not(.d-body) { flex: none; }
  .d-body { min-height: 0; max-height: none; }
  .d-body > .d-none:only-child { min-height: 100%; box-sizing: border-box; display: grid; place-items: center; }
}
@media (max-width: 900px) {
  .d-cols { grid-template-columns: minmax(0, .85fr) minmax(0, 1.15fr); }
  .c-right { grid-column: 1 / -1; }
  .d-body { max-height: none; }
}
/* phone: one column at a time, rows as cards (§12) */
@media (max-width: 767px) {
  .d-ptabs { display: flex; background: var(--card); border: 1px solid var(--line); border-radius: 10px; overflow: hidden; }
  .d-ptabs button { flex: 1; border: 0; background: none; padding: 9px 0; font: inherit; font-size: 13.5px; font-weight: 700; color: #6b5a4e; border-bottom: 3px solid transparent; }
  .d-ptabs button.on { color: var(--brand); border-bottom-color: var(--brand); }
  .d-cols { grid-template-columns: minmax(0, 1fr); grid-template-areas: none; }
  .c-right { grid-column: auto; }
  .d-cols[data-tab="left"] .c-mid, .d-cols[data-tab="left"] .c-right,
  .d-cols[data-tab="mid"] .c-left, .d-cols[data-tab="mid"] .c-right,
  .d-cols[data-tab="right"] .c-left, .d-cols[data-tab="right"] .c-mid { display: none; }
  .d-cols.act[data-tab="mid"] { padding-bottom: calc(125px + env(safe-area-inset-bottom)); }
  .d-tools.act { position: fixed; inset: auto 0 0; z-index: 40; padding-bottom: calc(10px + env(safe-area-inset-bottom)); }
  .d-settings-body { inset-inline-end: auto; inset-inline-start: 0; }
}
</style>
