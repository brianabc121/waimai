<script setup lang="ts">
import '../riderChatDesk'
import '../officeStrings'
import '../reasonWords'
import './chat/ccdStrings'
import '../im/msgs'
import { useNow } from '../now'
import AddrText from './AddrText.vue'
import { googleMapsLink } from '../maps'
import { ORDER_TYPES, allType, allTypeText, colorOf, typeColor, typeLabel, type AllType } from '../orderTypes'
import { bySeq, seqDay, seqMatch, seqText } from '../seq'
import '../seqWords'
import { OUTSIDE_COLOR } from '../workShifts'
import { brandsHere, multiBrand, useBrandPick } from '../brands'
import BrandSeg from './brands/BrandSeg.vue'
import BrandTag from './brands/BrandTag.vue'
import MxIcon from './MxIcon.vue'
import ZoneTag from './ZoneTag.vue'
import CourierInfo from './CourierInfo.vue'
import CourierHandSheet from './CourierHandSheet.vue'
import DispatchCourier from './DispatchCourier.vue'
import CourierFailSheet from './CourierFailSheet.vue'
import { booked as courierBooked, courierError, packed as bagReady } from '../courierPickup'
import OrderNoLine from './OrderNoLine.vue'
import { orderNoDigits, orderNoText, readOrderNo } from '../orderNo'
import { computed, defineAsyncComponent, nextTick, ref, watch } from 'vue'
import { ApiError, api, get, post } from '../api'
import ItemRows from './ItemRows.vue'
import { savedRows } from '../itemRows'
import { staffWords } from '../itemWords'
import { has, minutesSince, money, pick, reasonText, t, toMinor, whenText } from '../i18n'
import { useEvery, useLive } from '../live'
import { mergeOrders } from '../orderMerge'
import { msgCount, msgText, useOrderMsgs } from '../orderMsgs'
import { can, sellsParcel, sellsServices, session } from '../session'
import { storeShows } from '../help/reach'
import type { Adjust, AdjustPreview, DispatchBoard, Order, OrderHit, PayChoice, PayOptions, QueuedRider, RiderBarData } from '../types'
import OrdersRiderBar from './OrdersRiderBar.vue'
import '../riderBarStrings'
import { callOffNeeds, canCancelTable, canCook, canSetBags, canSwapRider, canUnpack, deleteStep, finishStep, tableSteps, type TableStep } from '../orderActions'
import './dine/strings'
import { payText, pctText } from '../checkout'
import { contactApps, contactName, contactPhone } from '../addresses'
import { telHref } from '../dial'
import { shopPhone } from '../phoneText'
import './work/strings'
import { shortStamp, stamp } from '../orders'
import { whoLetter } from '../groupOrderStrings'
import '../dispatch'
import TotalsTable from './TotalsTable.vue'
import PlatformBlock from './PlatformBlock.vue'
import { changeOpen, changeShown, changesUnseen, changeWhat, riderNow, riderSwapOpen, riderWasName } from '../platformOrders'
import './openapi/platformStrings'
import OrderCustomerTag from './im/OrderCustomerTag.vue'
import type { CustomerCardData } from '../customerCard'
import '../approve'
import './manualStrings'
import { readyTag } from '../progress'
import { useRoute, useRouter, type RouteLocationRaw } from 'vue-router'
import { svcStatusText, svcTone } from '../service'
import { shipStateText } from '../parcel'
import './parcel/parcelStrings'
import { addons, batchSource, batchTitle, itemsByBatch, pendingAddon, addonErr, presetSplit } from '../addon'
import CreditSpend from './CreditSpend.vue'
import { balancePlain, creditPending, deskBalance, type DeskBalance } from '../deskCredit'
import { methodText } from '../overpaid'
import { askLine, askSays, askTag, awaitingFriend, payerOf, toCheck } from '../payAsk'
import '../credit'
import '../addresses'
import OrderFee from './OrderFee.vue'
import { copyText, voidMessage, voidNote, voidsOf } from '../voids'
import type { OrderItem, OrderVoid } from '../types'
import { guide } from '../onboarding'
import FailAlarm from './FailAlarm.vue'
import TroubleAlarm from './TroubleAlarm.vue'
import { kindText, troubleOpen, type TroubleItem } from '../riderSwap'
import FailInfo from './FailInfo.vue'
import FailRecordTag from './FailRecordTag.vue'
import { codeText } from '../deliveryFail'
import './start/startStrings'
import { lineTagRows, orderNoteText } from '../notes'
import { dayOf } from './staff/time'
import { tones } from '../tones'
import { reasonPicks, type ReasonKind } from '../reasonPicks'
import { useHandoffCheck } from '../handoffStaff'
import { toVerify, waitText, withRider } from '../riderVerify'
import ChangeRequestBar from './ChangeRequestBar.vue'
import { addrMarked, oldAddrText, otherMarked, riderUnseen } from '../orderEdit'
import type { EditPart } from '../orderEdit'
import { amountLine } from '../cashChange'
import { cashTakeLine, tenderLine } from '../cash'
import { doneChangeLine, riderChangeLine } from '../change'
import { lazyPart, soon } from '../lazyPart'
import { featureOn } from '../features'

// The desk's dialogs come down when they are opened, the ones used most
// beforehand on a computer (docs/MERCHANT_PERF_DESIGN.md SD5).
const AdjustSheet = lazyPart(() => import('./checkout/AdjustSheet.vue'))
const DispatchBack = lazyPart(() => import('./DispatchBack.vue'))
const SwapSheet = lazyPart(() => import('./SwapSheet.vue'))
const TroubleDesk = lazyPart(() => import('./TroubleDesk.vue'))
const PayPicker = lazyPart(() => import('./checkout/PayPicker.vue'), 'tab')
const ApproveDialog = lazyPart(() => import('./ApproveDialog.vue'))
const CustomerCard = lazyPart(() => import('./chat/CustomerCard.vue'))
const CustomerMoments = lazyPart(() => import('./chat/CustomerMoments.vue'))
const VoidSheet = lazyPart(() => import('./VoidSheet.vue'))
const RefundSheet = lazyPart(() => import('./RefundSheet.vue'))
const ChangeWaySheet = lazyPart(() => import('./ChangeWaySheet.vue'))
const OverpaidSheet = lazyPart(() => import('./OverpaidSheet.vue'))
const PayAskDesk = lazyPart(() => import('./PayAskDesk.vue'))
const OrderLogSheet = lazyPart(() => import('./OrderLogSheet.vue'))
const PostNudge = lazyPart(() => import('./feed/PostNudge.vue'), 'quiet')
const OrderEditPanel = lazyPart(() => import('./OrderEditPanel.vue'))
const HandoffCheckSheet = lazyPart(() => import('./HandoffCheckSheet.vue'))
const ReasonSheet = lazyPart(() => import('./ReasonSheet.vue'))
const RiderPickSheet = lazyPart(() => import('./RiderPickSheet.vue'))
const FailCloseSheet = lazyPart(() => import('./FailCloseSheet.vue'))
soon(VoidSheet, RefundSheet, OrderEditPanel, PayPicker, AdjustSheet, RiderPickSheet, ReasonSheet, ApproveDialog)

// a pushed order's line the platform named and we did not know (mockup 06)
const unmatchedLine = (o: Order, it: OrderItem) => !!o.platform?.push?.unmatched.some(u => u.order_item_ids.includes(it.id))

const srcText = (s: string) => has(`vo.src.${s}`) ? t(`vo.src.${s}`) : s

// "message the customer" shows only where chat is set up

const bid = session.branchId!

// The discount at checkout and how a paid order was paid (docs/CHECKOUT_DISCOUNT_DESIGN.md §5.4, §6.2).
const payOpts = ref<PayOptions | null>(null)
void get<PayOptions>(`/merchant/branches/${bid}/pay-options`).then(o => (payOpts.value = o)).catch(() => null)
const adjFor = ref<Order | null>(null)
const adjToken = ref('')
// a platform order says who collects it: the platform's rider or the customer
const svcText = (o: Order) => o.platform ? t('po.pk.' + o.platform.pickup) : t(o.service_type)
// the page has every kind of order (docs/ORDER_TYPES_DESIGN.md §8.1); what is done at the order desk is for the
// deliveries and pickups. A dine-in bill is worked on at its table, a service order and a shipment on their own pages,
// where their rows open.
const dineIn = (o: Order) => o.service_type === 'dine_in'
const ownKind = (o: Order) => o.kind === 'service' || o.kind === 'parcel'
const deskOrder = (o: Order) => !ownKind(o) && !dineIn(o)
function ownPage(o: Order): RouteLocationRaw | null {
  if (o.kind === 'service' && can('service.orders')) return { path: '/merchant/service-orders', query: { o: o.id, day: o.service ? dayOf(o.service.starts_at, o.timezone) : undefined } }
  if (o.kind === 'parcel' && can('parcel.inbound', 'parcel.pack', 'parcel.pickup', 'parcel.batch', 'parcel.lines')) return { path: '/merchant/parcel/orders', query: { o: o.id } }
  return null
}
const tableText = (o: Order) => o.table_name ? `${t('table')} ${o.table_name}` : ''
const toTable = (o: Order): RouteLocationRaw => o.table_id ? { path: '/merchant/order/dine', query: { table: o.table_id } } : '/merchant/tables'
// one state in place of taken, packed and delivered, for the kinds that have none of these
function ownState(o: Order): { text: string; tone: string } | null {
  if (o.kind === 'service') return { text: svcStatusText(o.service?.status ?? ''), tone: svcTone(o.service?.status ?? '') }
  if (o.kind === 'parcel') {
    const p = o.parcel, done = o.fulfillment_status === 'picked_up' || o.fulfillment_status === 'delivered'
    if (p?.expired) return { text: shipStateText('expired'), tone: 'bad' }
    return p?.status === 'returned' ? { text: t('jy.ps.returned'), tone: '' } : { text: shipStateText(done ? 'done' : p?.status ?? ''), tone: o.acceptance_status === 'cancelled' ? 'bad' : done ? '' : 'info' }
  }
  return dineIn(o) && o.acceptance_status === 'accepted' ? { text: t(o.fulfillment_status === 'dined' ? 'f.dined' : 'occupied'), tone: o.fulfillment_status === 'dined' ? '' : 'info' } : null
}
// before it leaves the store, a delivery also on its way until it is delivered (docs/CASH_CHANGE_DESIGN.md §4)
// the latest change was the amount on the way: "金额已改", else "资料已改"
const markText = (o: Order) => o.changed?.amount ? t('lq.tag') : t('oe.tag.details')
// what the customer said they pay the rider with, against what is left to take (docs/CASH_CHANGE_DESIGN.md §5.3)
const tenderOf = (o: Order) => tenderLine(o.cash_tender, o.payment_status === 'unpaid' ? o.cash_due ?? o.due ?? o.totals.total : 0, o.currency)
const canAdjust = (o: Order) => !awaitingFriend(o) && o.service_type !== 'dine_in' && !!o.adjust_open && can('order.handle')
function adjustOrder(o: Order) {
  if (can('checkout.discount')) { adjToken.value = ''; adjFor.value = o; return }
  askApproval('checkout.discount', t('ck.approve_what'), h => { adjToken.value = h['X-Approval']; adjFor.value = o })
}
const adjPreview = (a: Adjust) => post<AdjustPreview>(`/merchant/orders/${adjFor.value!.id}/adjust-preview`, a)
const adjInitial = (o: Order): Adjust | null => o.totals.adj_percent_bp || o.totals.adj_mode
  ? { percent_bp: o.totals.adj_percent_bp ?? 0, mode: o.totals.adj_mode ?? '', amount: o.totals.adj_mode === 'round' ? o.totals.round_off ?? 0 : o.totals.adj_mode === 'set_total' ? o.totals.total : 0, reason: o.adj_reason ?? '' }
  : null
async function saveAdjust(a: Adjust | null) {
  const o = adjFor.value!
  adjFor.value = null; error.value = ''
  try {
    await api('PUT', `/merchant/orders/${o.id}/adjust`, { expected_version: o.version, adjust: a ?? { percent_bp: 0, mode: '', amount: 0, reason: '' } },
      adjToken.value ? { 'X-Approval': adjToken.value } : {})
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'VERSION_CONFLICT' ? t('conflict')
      : e instanceof ApiError && e.code === 'APPROVAL_INVALID' ? t('ck.approval_used')
      : e instanceof ApiError && (e.code === 'REASON_REQUIRED' || e.code === 'COLLECTED') ? t('lq.err.' + e.code)
      : e instanceof ApiError && e.code === 'AMOUNT_UP' ? t('lq.only_down') : (e as Error).message
  }
  adjToken.value = ''
  await refreshNow()
}
const adjText = (o: Order) => {
  const x = o.totals, parts: string[] = []
  if (x.adj_percent_bp) parts.push(pctText(x.adj_percent_bp))
  if (x.adj_mode === 'round') parts.push(t('ck.round_off'))
  if (x.adj_mode === 'set_total') parts.push(o.totals.total === 0 ? t('ck.free') : t('ck.adj_set'))
  if (o.adj_reason) parts.push(o.adj_reason)
  if (o.adj_by) parts.push(o.adj_approved_by ? t('ck.by_ok', { name: o.adj_by, boss: o.adj_approved_by }) : t('ck.by', { name: o.adj_by }))
  return parts.join(' · ')
}
const payFor = ref<Order | null>(null)
const payPick = ref<PayChoice>({ type: 'cash', channel_id: 0 })
function recordPay(o: Order) {
  payPick.value = { type: (o.pay_type || 'cash') as PayChoice['type'], channel_id: o.pay_channel_id ?? 0 }
  payFor.value = o
}
async function savePay() {
  const o = payFor.value!
  payFor.value = null; error.value = ''
  try { await api('PUT', `/merchant/orders/${o.id}/payment`, payPick.value) } catch (e) { error.value = (e as Error).message }
  await refreshNow()
}
const scope = ref<'active' | 'history' | 'deleted'>('active')
const orders = ref<Order[]>([])
// the type tabs over the list (docs/ORDER_TYPES_DESIGN.md §8), service orders and shipments where the store has them
const typeFilter = ref<AllType | ''>('')
const typeTabs = computed(() => ([...ORDER_TYPES, 'service', 'parcel'] as AllType[])
  .map(x => ({ id: x, n: byBrand.value.filter(o => allType(o) === x).length }))
  .filter(x => x.id === 'service' ? x.n || sellsServices() : x.id === 'parcel' ? x.n || sellsParcel() : true))
// dine-in splits into what the staff took and what the guests scanned
const DINE_SOURCES = ['staff', 'self'] as const
const dineFilter = ref('')
const dineAll = computed(() => byBrand.value.filter(o => allType(o) === 'dine_in'))
function pickType(x: AllType | '') { typeFilter.value = x; dineFilter.value = ''; waitsOnly.value = false }
// those that wait for a friend to pay them (docs/PAY_FOR_ME_DESIGN.md §7): to look at, a tab of their own while there are any
const waitsOnly = ref(false)
const waitingPay = computed(() => byBrand.value.filter(awaitingFriend))
// one kitchen: every brand's orders together unless one brand is picked (docs/MULTI_BRAND_DESIGN.md §12)
const { pick: brandFilter } = useBrandPick('orders', brandsHere, true)
const byBrand = computed(() => brandFilter.value && multiBrand() ? orders.value.filter(o => o.brand_id === brandFilter.value) : orders.value)
watch(() => waitingPay.value.length, n => { if (!n) waitsOnly.value = false })
const byType = computed(() => waitsOnly.value ? waitingPay.value : typeFilter.value ? byBrand.value.filter(o => allType(o) === typeFilter.value && (!dineFilter.value || o.dine_source === dineFilter.value)) : byBrand.value)
// the shift tabs (docs/SHIFT_DESIGN.md §7): only when the listed orders have shifts; '-' is outside the shifts
const shiftFilter = ref('')
const shiftKey = (o: Order) => o.shift_day && featureOn('work_shifts') ? o.shift_name || '-' : ''
const shiftTabs = computed(() => {
  const m = new Map<string, { id: string; color: string; n: number }>()
  for (const o of byType.value) {
    const k = shiftKey(o)
    if (!k) continue
    const x = m.get(k) ?? { id: k, color: o.shift_color || OUTSIDE_COLOR, n: 0 }
    x.n++; m.set(k, x)
  }
  return [...m.values()]
})
watch(shiftTabs, l => { if (shiftFilter.value && !l.some(x => x.id === shiftFilter.value)) shiftFilter.value = '' })
const search = ref('')
const dateFrom = ref(''), dateTo = ref('')
const memberNo = (o: Order) => o.member_no ? String(o.member_no).padStart(6, '0') : ''
// staff find an order by the store's number of the day (docs/ORDER_SEQ_DESIGN.md §5.1): "23" or "#23" is
// today's #23 first; the store order no., order number, member number, name and phone are found too
const sortSeq = ref((() => { try { return localStorage.getItem('order-sort') === 'seq' } catch { return false } })())
function setSort(v: boolean) { sortSeq.value = v; try { localStorage.setItem('order-sort', v ? 'seq' : 'time') } catch { /* this visit only */ } }
const shown = computed(() => {
  const q = search.value.trim().toLowerCase()
  const digits = q.replace(/\D/g, '')
  const orderDigits = orderNoDigits(q)
  // the outside courier's platform and rider as typed too: "我是 Rico", a plate (docs/COURIER_PICKUP_DESIGN.md §5.1)
  const bare = q.replace(/\s+/g, '')
  // a phone by its digits only when no letters are typed: a plate "nbc1234" is not every phone with 1234 in it
  const byDigits = digits.length >= 3 && !/\p{L}/u.test(q)
  const hit = (o: Order) => seqMatch(o, q) || [o.public_no, memberNo(o), o.customer_name, o.contact_phone, o.customer_phone, o.courier?.service, o.courier?.rider]
    .some(value => (value ?? '').toLowerCase().includes(q)) ||
    (bare.length >= 3 && !!o.courier?.rider && o.courier.rider.toLowerCase().replace(/\s+/g, '').includes(bare)) ||
    (byDigits && [o.contact_phone, o.customer_phone, o.courier?.rider].some(p => (p ?? '').replace(/\D/g, '').includes(digits))) ||
    (orderDigits.length >= 6 && (o.order_no ?? '').includes(orderDigits))
  const l = byType.value.filter(o => {
    if (shiftFilter.value && shiftKey(o) !== shiftFilter.value) return false
    if (!riderMatch(o)) return false
    if (dateFrom.value || dateTo.value) {
      const day = dayOf(o.created_at, o.timezone)
      if ((dateFrom.value && day < dateFrom.value) || (dateTo.value && day > dateTo.value)) return false
    }
    return !q || hit(o)
  })
  if (q) return [...l.filter(o => seqMatch(o, q)), ...l.filter(o => !seqMatch(o, q))]
  return sortSeq.value ? [...l].sort(bySeq) : l
})
// Riders come in the order to pick from: the next in turn first (docs/DISPATCH_DESIGN.md §7.2); with them what the
// rider bar on top shows (docs/ORDERS_RIDER_BAR_DESIGN.md): the orders on their hands, today's rota, the couriers.
const riders = ref<QueuedRider[]>([])
const ridersMissing = ref<'' | 'loading' | 'failed'>('loading')
const bar = ref<RiderBarData | null>(null)
// who may see riders (§6): the rider list or handling orders; nobody else gets the bar
const seesRiders = can('rider.view', 'order.handle')
async function loadRiders() {
  // nothing of them rings: a tab nobody sees reads them once it is back in view
  if (!seesRiders || document.visibilityState !== 'visible') return
  try {
    const r = await get<RiderBarData>(`/merchant/branches/${bid}/riders?bar=1`)
    riders.value = r.riders; bar.value = r; ridersMissing.value = ''
  } catch { if (!bar.value) ridersMissing.value = 'failed' /* the list of orders stands without the bar */ }
}
// given to a rider and still at the counter: waiting for the ticket's digits, where the store checks them
// (docs/RIDER_VERIFY_DESIGN.md §6)
const checks = computed(() => bar.value?.handoff_check !== false)
const verifies = (o: Order) => toVerify(o, checks.value)
// where a delivery is: with its rider and for how long, waiting for the courier written down for it
// (docs/COURIER_PICKUP_DESIGN.md §5.2), with no rider yet, or the state's own words
const whereText = (o: Order) => withRider(o) ? waitText(o, now.value, checks.value)
  : courierBooked(o.courier) ? t('dsp.cr.state.booked')
  : o.fulfillment_status === 'awaiting_handoff' && !o.delivery ? t('odx.no_rider') : t('f.' + o.fulfillment_status)
// the rider bar's pick narrows the list to that rider's orders, -1 to those out with outside couriers (§5)
const riderFilter = ref(0)
const courierIds = computed(() => new Set((bar.value?.couriers ?? []).map(o => o.id)))
const riderMatch = (o: Order) => !riderFilter.value ||
  (riderFilter.value === -1 ? courierIds.value.has(o.id) : o.delivery?.rider_id === riderFilter.value)
const pickedName = computed(() => riderFilter.value > 0 ? riders.value.find(r => r.id === riderFilter.value)?.display_name ?? '' : '')
// the bar is the store's riders now (§6, Q8): in history too; not for a store that does not deliver
// the store's own riders are 配送's (docs/MERCHANT_FEATURES_DESIGN.md §22.3): off, no bar
const showBar = computed(() => !!bar.value && bar.value.delivers && featureOn('own_riders'))
// ?order=ID opens that order (from the cooking progress page)
const route = useRoute()
const selectedId = ref<number | null>(Number(route.query.order) || null)
watch(() => route.query.order, id => { selectedId.value = Number(id) || null })
const error = ref('')
// storage the browser refuses (a private window, blocked site data) does not stop the page (review 58fcf7d L25)
const sound = ref((() => { try { return localStorage.getItem('order-sound') !== 'off' } catch { return true } })())
const now = useNow(15000)
// riders whose vehicle broke down and nobody arranged anyone yet (docs/RIDER_SWAP_DESIGN.md §4.2): from the orders they carry
const troubleItems = computed<TroubleItem[]>(() => {
  const m = new Map<number, TroubleItem>()
  for (const o of orders.value) {
    const tr = o.trouble
    if (!tr || tr.status !== 'open' || !o.delivery) continue
    const x = m.get(tr.id) ?? { id: tr.id, riderId: o.delivery.rider_id, name: o.delivery.rider_name, kind: tr.kind, at: tr.reported_at ?? o.created_at, n: 0, place: '' }
    x.n++; m.set(tr.id, x)
  }
  return [...m.values()]
})
const today = computed(() => dayOf(now.value, orders.value[0]?.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone))
function clearDates() { dateFrom.value = ''; dateTo.value = '' }
function useToday() { dateFrom.value = today.value; dateTo.value = today.value }

let knownPending = new Set<number | string>()
let first = true

// A short two-tone chime for new orders, generated with Web Audio so that no
// audio file is needed. Browsers allow it after the first click on the page.
function chime() {
  if (!sound.value) return
  tones([[880, 0, 0.45, 0.25], [1175, 0.25, 0.45, 0.25]])
}

async function load() {
  const asked = scope.value
  const r = await get<{ orders: Order[] }>(`/merchant/branches/${bid}/orders?all=1&scope=${asked}`)
  // switched between "in progress" and "history" meanwhile: this answer is
  // the other list's, and must not set what rings (review 58fcf7d M16)
  if (asked !== scope.value) return
  await show(r.orders)
}
// a hint named the orders that changed: just those are read again
async function loadSome(ids: number[]) {
  if (scope.value !== 'active' || first) return load()
  const r = await get<{ orders: Order[] }>(`/merchant/branches/${bid}/orders?all=1&scope=active&ids=${ids.join(',')}`)
  if (scope.value === 'active') await show(mergeOrders(orders.value, ids, r.orders, o => o.created_at), ids)
}
async function show(list: Order[], changed?: number[]) {
  orders.value = list
  if (!changed) msgs.soon()
  if (found.value && (!changed || changed.includes(found.value.id)) && !list.some(o => o.id === found.value!.id)) found.value = await get<Order>(`/merchant/orders/${found.value.id}`).catch(() => found.value)
  if (scope.value === 'active') {
    // a new order, or a customer's add-on waiting to be confirmed, rings; one that waits for a friend to pay it does
    // once it is paid (DF3)
    const pending = new Set([...list.filter(o => o.acceptance_status === 'pending' && !awaitingFriend(o)).map(o => o.id),
      ...list.flatMap(o => (o.batches ?? []).filter(b => b.status === 'pending').map(b => `${o.id}:${b.seq}`)),
      // and an order its platform changed, once a change, until someone here saw it
      ...list.filter(changeOpen).map(o => `${o.id}:v${o.platform?.push?.revision}`)])
    if (!first && [...pending].some(id => !knownPending.has(id))) chime()
    knownPending = pending; first = false
  }
  await loadRiders()
}
const { online, refreshNow } = useLive(() => `/merchant/branches/${bid}/events`, load, { orders: loadSome, told: true,
  convs: keys => { if (keys.some(k => k.startsWith('store:'))) msgs.soon(300) } })
// the rota, late riders and riders without a position go by the clock and send no hint (docs/ORDERS_RIDER_BAR_DESIGN.md §8)
useEvery(30000, loadRiders)

// Orders split into baskets show which basket each dish goes in.
const baskets = (o: Order) => o.items.some(i => i.basket > 1)
const km = (m: number) => m < 1000 ? `${Math.round(m / 10) * 10} m` : `${(m / 1000).toFixed(1)} km`
// what a rider is doing: on duty or not, how far, how many on hand; first the vehicle that broke down and the other
// store they are out for, as on the dispatch desk (review 1184f67 F17-9: a packed order went to a rider who could not ride)
function riderState(r: QueuedRider) {
  const parts = [r.trouble ? r.elsewhere ? t('jj.q.trouble_at', { store: r.elsewhere }) : t('jj.q.trouble') : r.elsewhere ? t('dsp.r.elsewhere', { store: r.elsewhere }) : '',
    !r.on_duty ? t('st.now.off_duty') : r.contact === 'lost' ? t('rd.lost') : r.contact === 'none' ? t('rd.no_position') : t('st.now.on_duty')]
  if (r.distance_m != null && r.contact === 'ok') parts.push(km(r.distance_m))
  if (r.active_deliveries) parts.push(t('rd.carrying', { n: r.active_deliveries }))
  return parts.filter(Boolean).join(' · ')
}
const riderLabel = (r: QueuedRider) => `${r.display_name} · ${riderState(r)}`
// Two minutes after assigning, a delivery the rider has not had on screen is flagged.
const unread = (o: Order) => !!o.delivery && o.delivery.status === 'assigned' && !o.delivery.seen_at &&
  o.acceptance_status === 'accepted' && now.value - new Date(o.delivery.assigned_at).getTime() > 120000

// Find an order by its order number or the last 6 digits of it, in this store
// (docs/ORDER_NO_DESIGN.md §4.6): a whole number opens the order even when it
// is older than the list; 20 digits with a wrong check digit are not looked up.
// It is the same box as the list's search (order no, member no, phone), which
// only goes through the orders listed: the latest 100 (fulfil.go ListOrders).
const noHits = ref<OrderHit[] | null>(null)
const noKind = ref<'' | 'whole' | 'wrong' | 'tail'>('')
// an order found by number that is not in the list
const found = ref<Order | null>(null)
// the unread messages of the listed orders' customers, and of the one found by its number, for who may open the chats; not
// of the orders taken off (docs/ORDER_UNREAD_DESIGN.md)
const msgs = useOrderMsgs(bid, can('chat.reply') && storeShows('/merchant/messages'), () => scope.value === 'deleted' ? [] : [...new Set([...orders.value.map(o => o.id), ...found.value ? [found.value.id] : []])])
const msgsOf = (o: Order): number | undefined => msgs.of.value[o.id]
let noTimer: ReturnType<typeof setTimeout> | undefined
watch(search, v => {
  clearTimeout(noTimer)
  const r = readOrderNo(v)
  noKind.value = r.kind === 'none' ? '' : r.kind
  noHits.value = null
  if (r.kind === 'whole' || r.kind === 'tail') noTimer = setTimeout(() => void lookup(v, r.digits, r.kind === 'whole'), 250)
})
async function lookup(v: string, digits: string, whole: boolean) {
  try {
    const r = await get<{ orders: OrderHit[] }>(`/merchant/branches/${bid}/order-lookup?q=${digits}`)
    if (search.value !== v) return
    noHits.value = r.orders
    if (whole && r.orders.length === 1) await openHit(r.orders[0])
  } catch (e) { error.value = (e as Error).message }
}
async function openHit(h: OrderHit) {
  if (!orders.value.some(o => o.id === h.id)) found.value = await get<Order>(`/merchant/orders/${h.id}`)
  detailOpener = null
  selectedId.value = h.id
}
const router = useRouter()
const pickedOrder = computed(() => orders.value.find(o => o.id === selectedId.value) ??
  (found.value && found.value.id === selectedId.value ? found.value : null))
// a service order or a shipment opens on its own page
const selected = computed(() => pickedOrder.value && !ownPage(pickedOrder.value) ? pickedOrder.value : null)
watch(pickedOrder, o => { const to = o && ownPage(o); if (to) {
  selectedId.value = null
  // come by its link (?order=, from a chat): the address in the history would
  // send "back" here again and again (review 1184f67 F02-6)
  void (Number(route.query.order) === o.id ? router.replace(to) : router.push(to))
} }, { immediate: true })
// the customer's card from "联系顾客" (docs/PROFILE_MOMENTS_DESIGN.md §8.1):
// only for an order placed with an account, as the tag beside it found
const regOf = ref<{ order: number; yes: boolean } | null>(null)
const cardAt = ref<{ order: number; x: number; y: number } | null>(null)
const cardMoments = ref<{ order: number; ours: boolean; card: CustomerCardData } | null>(null)
// what a registered customer holds at the store, on their card (docs/BALANCE_FIRST_DESIGN.md §4.5: each look is audited,
// one a minute a number); the balance used or given back on the order is looked up anew
const custBal = ref<{ order: number; b: DeskBalance } | null>(null)
watch(() => [selected.value?.id, regOf.value?.order === selected.value?.id && !!regOf.value?.yes, selected.value?.credit_paid ?? 0] as const, async ([id, yes, paid], was) => {
  const o = selected.value
  if (custBal.value?.order !== id) custBal.value = null
  if (!id || !yes || !o?.customer_phone || !can('order.handle', 'table.use', 'order.manual')) return
  const b = await deskBalance(bid, o.customer_phone, was?.[0] === id && was[2] !== paid).catch(() => null)
  if (selected.value?.id !== id) return
  custBal.value = b ? { order: id, b } : null
  if (b && can('wallet.view')) void balanceSheet().catch(() => {}) // there by the time 余额 is pressed
})
// 余额 on their card opens what they topped up, spent and were refunded (wallet.view, as 财务 → 店铺余额); what
// they hold is looked up again with it, once a minute as above
const balanceSheet = () => import('./CustomerBalanceSheet.vue')
const CustomerBalanceSheet = defineAsyncComponent(balanceSheet)
const balFor = ref(0)
async function openBalance(o: Order) {
  balFor.value = o.id
  const b = await deskBalance(bid, o.customer_phone).catch(() => null)
  if (b && custBal.value?.order === o.id) custBal.value = { order: o.id, b }
}
const custTap = computed(() => !!selected.value && regOf.value?.order === selected.value.id && regOf.value.yes)
function openCustCard(e: Event) {
  const r = (e.currentTarget as HTMLElement).getBoundingClientRect()
  if (selected.value) cardAt.value = { order: selected.value.id, x: r.right, y: r.top }
}
watch(selectedId, () => { cardAt.value = null; cardMoments.value = null })
const pendingCount = computed(() => orders.value.filter(o => o.acceptance_status === 'pending' && !awaitingFriend(o)).length)

function toggleSound() {
  sound.value = !sound.value
  try { localStorage.setItem('order-sound', sound.value ? 'on' : 'off') } catch { /* for this visit only */ }
  if (sound.value) chime()
}
function setScope(s: 'active' | 'history' | 'deleted') {
  scope.value = s; selectedId.value = null; first = true
  // the bar is now; history's orders are not on anyone's hands (§5)
  if (s !== 'active') riderFilter.value = 0
  void refreshNow()
}

// the platform orders whose rider changed with the bag packed, not yet seen by the desk
const riderSwaps = computed(() => orders.value.filter(riderSwapOpen))
// the pushed orders their platform changed (lines, prices, offers), not yet seen by the desk
const platformChanges = computed(() => orders.value.filter(changeOpen))
function changeBar(o: Order): string {
  const vs = changesUnseen(o)
  if (!vs.length) return ''
  return t('oa.p.o.chg_bar', { why: vs.map(v => v.reason).join('；'), what: vs.map(v => changeWhat(v, o.currency)).join('；'),
    from: money(vs[0].total_from, o.currency), to: money(vs[vs.length - 1].total_to, o.currency) })
}
async function act(o: Order, action: string, body: Record<string, unknown> = {}, headers?: Record<string, string>) {
  error.value = ''
  try {
    await post(`/merchant/orders/${o.id}/${action}`, { expected_version: o.version, ...body }, headers)
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'VERSION_CONFLICT' ? t('conflict')
      : e instanceof ApiError && e.code === 'APPROVAL_INVALID' ? t('ap.used') : e instanceof ApiError && e.code === 'HAS_COURIER' ? courierError(e, o) : (e as Error).message
  }
  await refreshNow()
}

// a delivery to its rider: the bag's ticket first (docs/HANDOFF_CHECK_DESIGN.md §6.1)
const hc = useHandoffCheck()
async function handRider(o: Order) {
  error.value = ''
  try {
    await hc.withCheck({ title: t('vf.sheet_t', { name: o.delivery?.rider_name ?? '' }), go: t('hc.sh.go_out') },
      d => post(`/merchant/orders/${o.id}/handoff`, { expected_version: o.version, ...(d[o.id] ? { check_digits: d[o.id] } : {}) }))
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'VERSION_CONFLICT' ? t('conflict') : (e as Error).message
  }
  await refreshNow()
}

// Why, asked in the page's own dialog (ReasonSheet): the order, the common
// reasons to tap, the box. then runs once it is given; closing the dialog
// does nothing.
interface ReasonAsk { kind: ReasonKind; title: string; no: string; sub: string; label: string; picks: string[]; note?: string
  required: boolean; seen: boolean; goText: string; tone: 'bad' | 'primary'; then: (reason: string) => void }
const reasonAsk = ref<ReasonAsk | null>(null)
function askReason(o: Order, kind: ReasonKind, then: (reason: string) => void, approve = false) {
  const platform = !!o.platform, table = kind === 'cancel' && dineIn(o)
  const aftersale = kind === 'resolve' || kind === 'decline'
  reasonAsk.value = {
    kind, no: table ? tableText(o) + ' · ' + o.public_no : o.public_no, sub: money(o.totals.total, o.currency), then,
    note: table ? t('oq.t.note') : undefined,
    title: kind === 'cancel' ? t(platform ? 'po.o.cancel' : table ? 'oq.t.cancel' : 'cancel_order') : kind === 'reject' ? t('reject')
      : kind === 'close' ? t('close_failed') : t(kind === 'resolve' ? 'rs.t_resolve' : 'rs.t_decline'),
    label: aftersale ? t(kind === 'resolve' ? 'as.d.how' : 'as.d.why') : t('reason'),
    picks: reasonPicks(kind, o.service_type),
    required: kind !== 'resolve',
    // the platform's customers read the platform; after-sales says it in its label
    // the guests' phones only say that the table is closed
    seen: !platform && !aftersale && !table,
    goText: approve ? t('rs.go_approve') : t(kind === 'cancel' ? (platform ? 'rs.go_platform' : table ? 'oq.t.go' : 'rs.go_cancel') : 'rs.go_' + kind),
    tone: kind === 'resolve' ? 'primary' : 'bad',
  }
}
function reasonGiven(reason: string) {
  const a = reasonAsk.value
  reasonAsk.value = null
  a?.then(reason)
  // a manager's approval follows in the same layer: it gets the focus the dialog had
  if (approving.value) void nextTick(() => sheetLayer.value?.querySelector<HTMLElement>('button:not(:disabled), input:not(:disabled), textarea')?.focus())
}
function withReason(o: Order, action: 'reject' | 'cancel') {
  askReason(o, action, reason => void act(o, action, { reason }))
}
// With a manager's approval: the reason first, then the manager, for the
// order on screen when asked. A dialog closed costs no approval, and an
// order that left the list meanwhile is still the one done (review 5b80f72
// F02-29).
function cancelApproved(o: Order) {
  askReason(o, 'cancel', reason => askApproval('order.cancel', t('cancel_order'), h => void act(o, 'cancel', { reason }, h)), true)
}
function aftersaleApproved(o: Order, status: 'resolved' | 'declined') {
  askReason(o, status === 'resolved' ? 'resolve' : 'decline',
    reply => askApproval('order.aftersale', t(status === 'resolved' ? 'as.d.resolve' : 'as.d.decline'), h => void act(o, 'aftersale', { status, reply }, h)), true)
}

// What this role may not do, a manager approves on the spot (docs/STAFF_ACCESS_DESIGN.md §7).
const approving = ref<{ perm: string; what: string; then: (headers: Record<string, string>) => void } | null>(null)
const approvedBy = ref('')
function askApproval(perm: string, what: string, then: (headers: Record<string, string>) => void) {
  approvedBy.value = ''
  approving.value = { perm, what, then }
}
function approved(token: string, name: string) {
  const a = approving.value!
  approving.value = null
  approvedBy.value = t('ap.done', { name })
  a.then({ 'X-Approval': token })
}

// Changing the details (docs/ORDER_EDIT_DESIGN.md §5): the panel, and what
// it said once saved. The message assistant's "change the address" opens it
// with ?edit=1.
// The popup opens on the block of the card clicked, or on the change log
// (docs/ORDER_EDIT_POPUP_DESIGN.md §2.1): each card's corner says which.
const editing = ref<{ o: Order; focus?: EditPart; tab?: 'edit' | 'log'; only?: boolean; off?: string } | null>(null)
const editDone = ref('')
// what can be changed at all: a platform's order keeps the platform's details,
// a table is moved instead
const editable = (o: Order) => !o.platform && o.service_type !== 'dine_in' && o.kind !== 'parcel'
// why nothing of the order's details can change any more, known here (the
// server's window says the same): '' while something can
function editOff(o: Order): string {
  if (o.platform) return 'platform'
  if (o.service_type === 'dine_in') return 'dine_in'
  if (o.kind === 'parcel') return 'parcel'
  if (!can('order.edit')) return 'no_perm'
  if (awaitingFriend(o)) return 'closed'
  if (o.acceptance_status !== 'pending' && o.acceptance_status !== 'accepted') return 'closed'
  if (o.service_type === 'delivery' && o.fulfillment_status === 'delivered') return 'delivered'
  if (o.service_type === 'pickup' && o.fulfillment_status === 'picked_up') return 'picked_up'
  return ''
}
// a card's corner: "edit" while the details can change, else the log for whoever may see it
const corner = (o: Order): 'edit' | 'log' | '' => !editOff(o) ? 'edit' : can('order.view') && !awaitingFriend(o) ? 'log' : ''
// the note and the time change until the order is packed (docs/ORDER_EDIT_DESIGN.md §4.1, the
// server's window says the same): till then the note has its 修改, written or not (brian 2026-12-21)
const notePacked = (o: Order) => o.packing_status === 'packed' || !['none', 'awaiting_handoff', 'awaiting_pickup'].includes(o.fulfillment_status)
const noteEdit = (o: Order) => corner(o) === 'edit' && o.kind === 'goods' && !notePacked(o)
function openEdit(o: Order, focus?: EditPart) {
  const off = editOff(o)
  editDone.value = '' // of the edit before this one
  editing.value = off ? { o, tab: 'log', off } : { o, focus }
}
const openLog = (o: Order, only = false) => { editing.value = { o, tab: 'log', only, off: editOff(o) } }
let editAsked = route.query.edit === '1'
watch(selected, o => {
  if (editAsked && o) { editAsked = false; if (editable(o) && can('order.edit')) editing.value = { o, focus: 'place' } }
}, { immediate: true })
watch(() => selected.value?.id, () => { editDone.value = '' })
async function edited() {
  editing.value = null
  editDone.value = t('oe.saved')
  await refreshNow()
}
// the customer's request answered (§7); said on that order, not on another opened meanwhile
async function requestDone(o: Order, text: string) {
  if (selected.value?.id === o.id) editDone.value = text
  await refreshNow()
}
const waitingRequest = (o: Order) => o.change_request?.status === 'pending' ? o.change_request : null

// the order whose riders are up to pick from (RiderPickSheet, from 更多); a tap gives it, who has it stays marked until
// the server says otherwise (review 5b80f72 F02-28). Gone once the order can no longer be given.
const assigning = ref(0)
const assignFor = computed(() => selected.value && assigning.value === selected.value.id && canAssign(selected.value) ? selected.value : null)
watch(assignFor, o => { if (!o) assigning.value = 0 })
function assign(o: Order, id: number) {
  assigning.value = 0
  if (id !== o.delivery?.rider_id) void act(o, 'assign-rider', { rider_id: id })
}

function unassign(o: Order) {
  if (confirm(t('dsp.unassign_q', { no: o.public_no, name: o.delivery?.rider_name ?? '' }))) void act(o, 'unassign')
}

const failed = (o: Order) => o.acceptance_status === 'accepted' && o.fulfillment_status === 'delivery_failed'
const redeliverTo = ref(0)
// the rider picked for one failed order is not carried to the next (review 58fcf7d L24)
watch(selectedId, () => { redeliverTo.value = 0 })
function redeliver(o: Order) {
  const id = redeliverTo.value || o.delivery?.rider_id || 0
  if (id) void act(o, 'redeliver', { rider_id: id })
}
// why, whose side, what is kept (FailCloseSheet, docs/DELIVERY_FAIL_DESIGN.md §4.4)
const closing = ref<Order | null>(null)
function closeFailed(o: Order) { closing.value = o }
function closeDone() {
  closing.value = null
  void refreshNow()
}
// The customer's after-sales request: the desk settles it with the customer
// (orders are paid in cash) and records what was agreed.
function aftersale(o: Order, status: 'resolved' | 'declined') {
  askReason(o, status === 'resolved' ? 'resolve' : 'decline', reply => void act(o, 'aftersale', { status, reply }))
}
const canCancel = (o: Order) => deskOrder(o) && o.acceptance_status === 'accepted' && ['none', 'awaiting_handoff', 'awaiting_pickup'].includes(o.fulfillment_status)
// a rider only once it is packed (brian 2026-12-16, docs/DISPATCH_DESIGN.md §7.3)
const assignable = (o: Order) => featureOn('own_riders') && can('order.handle') && o.service_type === 'delivery' && o.acceptance_status === 'accepted' && o.fulfillment_status === 'awaiting_handoff'
// not one a courier is coming for (HAS_COURIER): said instead, as on the dispatch desk (review 1184f67 F17-14)
const canAssign = (o: Order) => assignable(o) && !courierBooked(o.courier)
const courierFirst = (o: Order) => assignable(o) && courierBooked(o.courier)
// 做好了: a store with 厨房 off makes and packs on the order page
// (docs/MERCHANT_FEATURES_DESIGN.md §22, GJ25); the kitchen screen otherwise
const madeHere = (o: Order) => !featureOn('kitchen') && can('order.handle') && (o.kind ?? 'goods') === 'goods' && !o.deleted_at &&
  ['delivery', 'pickup'].includes(o.service_type) && o.acceptance_status === 'accepted' && o.fulfillment_status === 'none' && o.packing_status !== 'packed'
async function made(o: Order) {
  error.value = ''
  quickBusy.value = true
  try { await post(`/merchant/orders/${o.id}/made`, { bags: 1 }) } catch (e) { error.value = (e as Error).message }
  finally { quickBusy.value = false }
  await refreshNow()
}
const notPackedYet = (o: Order) => featureOn('own_riders') && can('order.handle') && o.service_type === 'delivery' && o.acceptance_status === 'accepted' && o.fulfillment_status === 'none'
// 叫跑腿 (basic, §22.3; docs/COURIER_PICKUP_DESIGN.md §3): a delivery of the store's own with no rider of the store on it
// and no courier yet, cooking (Q2), packed or back undelivered; the dispatch desk's sheet
const canCallCourier = (o: Order) => can('order.handle') && o.service_type === 'delivery' && (o.kind ?? 'goods') === 'goods' && !o.deleted_at &&
  !(o.order_type === 'platform' && o.platform?.pickup === 'rider') && o.acceptance_status === 'accepted' &&
  ['none', 'awaiting_handoff', 'delivery_failed'].includes(o.fulfillment_status) && (!o.delivery || o.delivery.status === 'failed') && !o.courier
const calling = ref(0)
const callingFor = computed(() => selected.value && calling.value === selected.value.id && canCallCourier(selected.value) ? selected.value : null)
watch(callingFor, o => { if (!o) calling.value = 0 })
function courierCalled(msg: string) { calling.value = 0; courierSaid(msg) }
// the rider given it, before they collect it, can be taken off (§8)
const canUnassign = (o: Order) => can('order.handle') && o.acceptance_status === 'accepted' && o.delivery?.status === 'assigned'

// ---- the actions under 更多 at the bottom of the window (docs/ORDER_ACTIONS_DESIGN.md) ----
// each goes the way there already was: the amount by the discount at checkout, the rider by the change of rider, the
// finish by the rider's finish sheet with what they hand in, the delete by the cancel. quickNote: why not now.
const quickNote = ref(''), quickDone = ref(''), quickBusy = ref(false)
watch(selectedId, id => { quickNote.value = ''; if (id) quickDone.value = '' })
const finishing = ref<{ id: number; riderId: number; board: DispatchBoard } | null>(null)
const reporting = ref<{ id: number; name: string } | null>(null)
const swapping = ref(0)
// the dispatch desk's numbers for this order: the change given, the cash its rider holds, whether they left the store
const deskOf = (o: Order) => get<DispatchBoard>(`/merchant/branches/${bid}/dispatch?ids=${o.id}`)
async function quick(fn: () => Promise<void>) {
  if (quickBusy.value) return
  quickBusy.value = true; quickNote.value = ''; error.value = ''
  try { await fn() } catch (e) {
    error.value = e instanceof ApiError && e.code === 'VERSION_CONFLICT' ? t('conflict')
      : e instanceof ApiError && e.code === 'APPROVAL_INVALID' ? t('ap.used') : (e as Error).message
  }
  quickBusy.value = false
}
const changeRider = (o: Order) => quick(async () => {
  if (!can('delivery.dispatch')) { quickNote.value = t('oq.no_dispatch'); return }
  if (o.swap?.status === 'going') { quickNote.value = t('oq.swap_going'); return }
  const d = o.delivery!, b = await deskOf(o)
  // still at the counter: taken back, then another is picked on the right
  if ((b.at_store ?? []).includes(o.id)) {
    if (confirm(t('dsp.undo_q', { no: o.public_no, name: d.rider_name }))) await act(o, 'undo-handoff')
    return
  }
  if (troubleOpen(o.trouble as Parameters<typeof troubleOpen>[0])) swapping.value = d.rider_id
  else reporting.value = { id: d.rider_id, name: d.rider_name }
})
function reported() { swapping.value = reporting.value?.id ?? 0; reporting.value = null; void refreshNow() }
// its order is off the page (delivered meanwhile): the sheet is gone, and the page under it must not stay shut for it
// (review 1184f67 F02-3)
watch(() => !!selected.value, on => { if (!on) swapping.value = 0 })
function swapped(msg: string) { swapping.value = 0; quickDone.value = msg; void refreshNow() }

const finishOrder = (o: Order) => quick(async () => {
  const step = finishStep(o)
  if (step === 'not_packed' || step === 'no_rider' || step === 'failed') {
    // no riders of the store's own: the courier, 叫跑腿 (§22.3)
    quickNote.value = t(step === 'no_rider' && !featureOn('own_riders') ? 'gj.r.no_rider' : 'oq.f.' + step); return
  }
  if (step === 'counter') {
    // the platform's own rider collects it: no customer comes, nothing is taken at the counter (review 1184f67 F14-9)
    if (confirm(t(o.platform?.pickup === 'rider' ? 'oq.took_q' : 'oq.picked_q', { no: o.public_no }))) await act(o, 'handoff')
    return
  }
  if (step === 'courier') { courierSheet.value = 'hand'; return }
  if (o.courier && !courierBooked(o.courier)) { await courierDone(o, o.courier); return }
  if (!can('delivery.dispatch')) { quickNote.value = t('oq.no_dispatch'); return }
  if (step === 'leave') {
    // it leaves first, its ticket checked as ever; not handed over, nothing is finished
    await handRider(o)
    const now = await get<Order>(`/merchant/orders/${o.id}`)
    if (finishStep(now) !== 'road') return
  }
  await openFinish(o)
})
// the courier on the order's card (docs/COURIER_PICKUP_DESIGN.md §5.2): handed the bag when it comes, edited, taken off
// when it never came (nothing paid back, nothing was paid: PS13), brought back undelivered (SB1). The sheets are the
// dispatch desk's.
const courierSheet = ref<'' | 'hand' | 'edit' | 'fail'>('')
// the courier brought it back: its job as it was when the sheet opened, the order drops it once it is ended
const courierFailing = ref<{ o: Order; job: NonNullable<Order['courier']> } | null>(null)
watch(courierSheet, w => { courierFailing.value = w === 'fail' && selected.value?.courier ? { o: selected.value, job: selected.value.courier } : null })
watch(() => selected.value?.id, () => { courierSheet.value = '' })
// that courier's run over, or another one called: the sheet left open for it does not come up for the next one (review
// 1184f67 F14-3)
watch(() => selected.value?.courier?.id, (id, was) => {
  if (!was || id === was || courierSheet.value !== 'hand' && courierSheet.value !== 'edit') return
  courierSheet.value = ''; quickNote.value = t('e.COURIER_ENDED')
})
function courierSaid(msg: string) { courierSheet.value = ''; quickNote.value = msg; void refreshNow() }
// "交给跑腿" on the list's row (§5.1): the same sheet without opening the order; "改跑腿" from it, the booking sheet
const listCourier = ref<{ id: number; w: 'hand' | 'edit' } | null>(null)
// found by its id alone once open: the list read again while the hand-over is on its way says the courier is out,
// and the sheet must stay to say it was handed over (as the details' sheet does)
const listCourierOrder = computed(() => { const x = listCourier.value; return x ? orders.value.find(o => o.id === x.id && o.courier) ?? null : null })
watch(() => listCourierOrder.value?.courier?.id, (id, was) => {
  if (was && id !== was && listCourier.value) { listCourier.value = null; error.value = t('e.COURIER_ENDED') }
})
const listHandable = (o: Order) => can('order.handle') && courierBooked(o.courier) && bagReady(o)
// the helper's step points at the first row's "交给跑腿"
const firstHand = computed(() => shown.value.find(listHandable)?.id ?? 0)
// "司机还没定 · 12:31 叫车 · 等了 9 分钟"
function courierMeta(o: Order) {
  const j = o.courier!, coming = courierBooked(j)
  return [j.rider ? '' : t('dsp.cr.no_rider'), coming ? t('dsp.cr.booked_at', { time: hm(j.created_at, o.timezone) }) : '',
    coming ? t('dsp.cr.waited', { n: Math.max(0, Math.floor((now.value - new Date(j.created_at).getTime()) / 60000)) }) : ''].filter(Boolean).join(' · ')
}
function listCourierSaid(msg: string) { listCourier.value = null; quickDone.value = msg; void refreshNow() }
function courierOff(o: Order) {
  const c = o.courier
  if (!c || !courierBooked(c)) return
  const s = prompt(t('dsp.cr.cancel_booked_q', { s: c.service, no: o.public_no }), (c.fee / 100).toFixed(2))
  if (s === null) return
  const fee = s.trim() === '' ? 0 : toMinor(s)
  if (!Number.isFinite(fee) || fee < 0) { error.value = t('dsp.cr.bad_fee'); return }
  void quick(async () => {
    await post(`/merchant/orders/${o.id}/courier/cancel`, { job_id: c.id, fee })
    quickNote.value = t('dsp.cr.cancelled', { no: o.public_no, s: c.service })
    await refreshNow()
  })
}
// an outside courier brought it: said from the order alone, so that who may hand orders over needs nothing of the
// dispatch desk for it, and what goes wrong is said (review 1184f67 F02-1)
async function courierDone(o: Order, c: NonNullable<Order['courier']>) {
  const over = o.courier_over_owed ?? 0
  const q = [t('dsp.cr.delivered_q', { s: c.service, no: o.public_no }), over > 0 ? t('dsp.cr.over_q', { s: money(over, o.currency) }) : '']
  if (!confirm(q.filter(Boolean).join('\n'))) return
  try { await post(`/merchant/orders/${o.id}/courier/done`, { job_id: c.id }) } finally { await refreshNow() }
}
const finishCourier = (o: Order) => quick(async () => { if (o.courier) await courierDone(o, o.courier) })
async function openFinish(o: Order) {
  const b = await deskOf(o), x = b.orders.find(k => k.id === o.id), c = b.couriers?.[String(o.id)]
  // a courier written down and not here yet: the bag goes when it comes (PS13)
  if (c && courierBooked(c)) { courierSheet.value = bagReady(o) ? 'hand' : ''; return }
  if (c) { await courierDone(o, c); return }
  if (x?.delivery) finishing.value = { id: o.id, riderId: x.delivery.rider_id, board: b }
}
// the sheet of the order's rider, with this order alone: what they hand in is its cash and change and what they held
const finishFor = computed(() => {
  const f = finishing.value
  if (!f) return null
  const list = f.board.orders.filter(o => o.id === f.id), r = f.board.riders.find(x => x.id === f.riderId)
  const s = f.board.finish?.[String(f.riderId)]
  return { ...f, orders: list, name: r?.display_name ?? list[0]?.delivery?.rider_name ?? '', currency: list[0]?.currency ?? selected.value?.currency ?? '',
    before: s?.before ?? (r?.cash_taken ?? 0) + (r?.float_back ?? 0), float: r?.float ?? 0, floatBack: r?.float_back ?? 0 }
})
async function finishChanged() {
  const id = finishing.value?.id
  void refreshNow()
  if (!id) return
  try {
    const b = await get<DispatchBoard>(`/merchant/branches/${bid}/dispatch?ids=${id}`)
    if (finishing.value?.id === id) finishing.value = { ...finishing.value, board: b }
  } catch { /* the sheet keeps what it has */ }
}
function finished(msg: string) { finishing.value = null; if (msg) quickDone.value = msg; void refreshNow() }

const deleteWhy = (why: unknown) => ['left', 'done', 'failed', 'kept', 'owed', 'transfer', 'aftersale'].includes(String(why)) ? t('oq.d.' + why) : ''
async function sendDelete(o: Order, reason: string, headers?: Record<string, string>) {
  await quick(async () => {
    try {
      await post(`/merchant/orders/${o.id}/delete`, { expected_version: o.version, reason }, headers)
      selectedId.value = null
      quickDone.value = t('oq.deleted_ok', { no: o.public_no })
    } catch (e) {
      const why = e instanceof ApiError && e.code === 'ORDER_DELETE' ? deleteWhy((e.details as { why?: string } | undefined)?.why)
        : e instanceof ApiError && e.code === 'VOID_NEEDS_APPROVAL' ? t('oq.t.made') : ''
      if (!why) throw e
      quickNote.value = why
    } finally { await refreshNow() }
  })
}
function deleteOrder(o: Order) {
  const step = deleteStep(o)
  quickNote.value = ''
  if (step === 'left' || step === 'done' || step === 'failed') { quickNote.value = deleteWhy(step); return }
  const need = callOffNeeds(o, can), own = !need
  const go = (reason: string) => need ? askApproval(need, t('oq.delete'), h => void sendDelete(o, reason, h)) : void sendDelete(o, reason)
  if (step === 'closed') { if (confirm(t('oq.delete_q', { no: o.public_no }))) go(''); return }
  askReason(o, 'cancel', go, !own)
  if (reasonAsk.value) { reasonAsk.value.title = t('oq.delete'); if (own) reasonAsk.value.goText = t('oq.delete_go') }
}
// a whole table called off (§12): with dishes the kitchen started, whoever may not void those asks a manager
async function sendCancelTable(o: Order, reason: string, headers?: Record<string, string>) {
  await quick(async () => {
    try {
      await post(`/merchant/orders/${o.id}/cancel`, { expected_version: o.version, reason }, headers)
      selectedId.value = null
      quickDone.value = t('oq.t.cancelled_ok', { table: o.table_name })
    } catch (e) {
      if (!(e instanceof ApiError && e.code === 'VOID_NEEDS_APPROVAL')) throw e
      quickNote.value = t('oq.t.made')
    } finally { await refreshNow() }
  })
}
function cancelTable(o: Order) {
  const need = callOffNeeds(o, can)
  quickNote.value = ''
  askReason(o, 'cancel', reason => need ? askApproval(need, t('oq.t.cancel'), h => void sendCancelTable(o, reason, h)) : void sendCancelTable(o, reason), !!need)
}
// what is done at the table opens the dine-in desk there, the dialog up
const TABLE_STEP: Record<TableStep, { text: string; query: Record<string, string>; help: string }> = {
  add: { text: 'dd.add', query: { view: 'order' }, help: 'ord-table-add' }, pay: { text: 'oq.t.pay', query: { view: 'bill', pay: '1' }, help: 'ord-table-pay' },
  move: { text: 'dd.move', query: { do: 'move' }, help: 'ord-table-move' }, guests: { text: 'dd.guests_btn', query: { do: 'guests' }, help: 'ord-table-guests' },
  release: { text: 'dd.release', query: { do: 'release' }, help: 'ord-table-release' },
}
const stepTo = (o: Order, s: TableStep): RouteLocationRaw => ({ path: '/merchant/order/dine', query: { table: o.table_id, ...TABLE_STEP[s].query } })
const restoreOrder = (o: Order) => quick(async () => {
  await post(`/merchant/orders/${o.id}/restore`, {})
  quickDone.value = t('oq.restored_ok', { no: o.public_no })
  // it stays open: back in the history, which has the newest 100, an older one is not seen (review 1184f67 B58-4)
  found.value = await get<Order>(`/merchant/orders/${o.id}`).catch(() => null)
  if (found.value) quickNote.value = quickDone.value
  else selectedId.value = null
  await refreshNow()
})
// a step back (§9): from the road to waiting for its rider, the person asked whether the bag is back once the rider left;
// from packed to packing
const backToCounter = (o: Order) => quick(async () => {
  const at = { no: o.public_no, name: o.delivery?.rider_name ?? '' }
  const send = (returned: boolean) => post(`/merchant/orders/${o.id}/back-to-counter`, { expected_version: o.version, returned })
  const taken = (e: unknown) => { if (e instanceof ApiError && e.code === 'COLLECTED') quickNote.value = t('lq.err.COLLECTED'); else throw e }
  if (o.fulfillment_status !== 'arrived' && !confirm(t('oq.to_counter_q', at))) return
  try {
    if (o.fulfillment_status === 'arrived') { if (confirm(t('oq.to_counter_left', at))) await send(true) } else await send(false)
  } catch (e) {
    if (e instanceof ApiError && e.code === 'RIDER_LEFT') { if (confirm(t('oq.to_counter_left', at))) await send(true).catch(taken) } else taken(e)
  } finally { await refreshNow() }
})
const backToPacking = (o: Order) => quick(async () => {
  if (!confirm(t('oq.to_pack_q', { no: o.public_no }))) return
  try { await post(`/merchant/orders/${o.id}/unpack`, { expected_version: o.version }) } finally { await refreshNow() }
})
const backToKitchen = (o: Order) => quick(async () => {
  if (!confirm(t('oq.to_cook_q', { no: o.public_no }))) return
  try { await post(`/merchant/orders/${o.id}/back-to-kitchen`, { expected_version: o.version }) } finally { await refreshNow() }
})
// the bags counted again from the tag on the dishes' head: a stepper under it, saved at once
const bagsEdit = ref(0)
const bagsBox = ref<HTMLElement | null>(null)
watch(selectedId, () => { bagsEdit.value = 0 })
const bagStep = (n: number) => { bagsEdit.value = Math.min(50, Math.max(1, bagsEdit.value + n)) }
const saveBags = (o: Order) => quick(async () => {
  const bags = bagsEdit.value
  bagsEdit.value = 0
  if (bags === o.bags) return
  try { await api('PUT', `/merchant/orders/${o.id}/bags`, { expected_version: o.version, bags }) } finally { await refreshNow() }
})
// a table's bill too, put right after the check-out (docs/ORDER_ACTIONS_DESIGN.md §12); not one a balance paid whole, nor one that came to nothing
const canRecordPay = (o: Order) => o.payment_status === 'paid' && !o.platform && can('order.handle') &&
  (!dineIn(o) || o.totals.total > (o.credit_paid ?? 0))
const canAdd = (o: Order) => !!o.addon && can('order.manual') && (o.addon.open || addons(o).length > 0)
const waited = (o: Order) => { void now.value; return minutesSince(o.created_at) }
// the list's "ordered" cell, on the store's clock: the time to the second on top, the date under it (brian)
function placedAt(o: Order): { clock: string; date: string } {
  const s = stamp(o.created_at, o.timezone, true), at = s.lastIndexOf(' ')
  return at < 0 ? { clock: s, date: '' } : { clock: s.slice(at + 1), date: s.slice(0, at) }
}
const accTag = (s: string) => ({ pending: 'warn', accepted: 'info', rejected: 'bad', cancelled: 'bad' }[s] ?? '')

// ---- add-ons (docs/ADD_ON_ORDER_DESIGN.md) ----
const grouped = (o: Order) => (o.batches?.length ?? 0) > 1 && o.service_type !== 'dine_in'
const lineCount = (lines: { qty: number }[] | undefined) => (lines ?? []).reduce((n, l) => n + l.qty, 0)
const pendingSum = (o: Order) => { const b = pendingAddon(o); return b ? (b.total_after ?? 0) - (b.total_before ?? 0) : 0 }
const leftMin = (iso: string | null) => { void now.value; return iso ? Math.max(0, Math.ceil((new Date(iso).getTime() - Date.now()) / 60000)) : 0 }
const rejecting = ref(false)

// ---- voids and refunds by dish (docs/VOID_ITEM_DESIGN.md §8.1, §7) ----
const voiding = ref<OrderItem | null>(null)
const voidDone = ref<{ order: Order; v: OrderVoid; text: string; copied: boolean } | null>(null)
const refunding = ref(false)
// an order the staff entered may be paid from the customer's store balance, with the code texted to them
const spending = ref(false)
const spentNote = ref('')
// not once the rider has delivered it: what was collected short at the door is settled on the cash page
// again while the balance has not paid it all (docs/BALANCE_FIRST_DESIGN.md Q5)
const canSpendCredit = (o: Order) => (o.order_type === 'staff' || o.order_type === 'dine_in') && o.payment_status !== 'paid' &&
  (o.credit_paid ?? 0) < o.totals.total &&
  o.acceptance_status !== 'rejected' && o.acceptance_status !== 'cancelled' && o.fulfillment_status !== 'delivered' &&
  can('order.handle', 'table.use', 'order.manual')
// what the customer pays the rider with and how they want the change, written down for them after the order is
// placed (docs/CHANGE_TO_BALANCE_DESIGN.md §4.4): a delivery of the store's own still to be paid at the door, until
// it is given to a rider (the sheet says so when it is too late: the server's word)
const changeWay = ref(false)
const changeNote = ref('')
const canChangeWay = (o: Order) => !awaitingFriend(o) && o.service_type === 'delivery' && o.order_type !== 'platform' && o.payment_status !== 'paid' &&
  o.acceptance_status !== 'rejected' && o.acceptance_status !== 'cancelled' &&
  (o.fulfillment_status === 'none' || o.fulfillment_status === 'awaiting_handoff') && can('order.handle', 'order.manual')
async function changeWaySaved(o: Order) {
  changeWay.value = false
  changeNote.value = (o.tender_change?.store ?? 0) > 0 ? t('zl.s.saved_told') : t('zl.s.saved')
  await refreshNow()
}
async function spent(o: Order) {
  spending.value = false
  spentNote.value = t('sc.s.done', { s: money(o.credit_paid ?? 0, o.currency) })
  await refreshNow()
}
const refundDone = ref('')
const canVoid = (o: Order, it: OrderItem) => !!o.void_open && it.prep_status !== 'cancelled' && can('order.handle')
const voidClosed = (o: Order) => o.acceptance_status === 'accepted' && o.service_type !== 'dine_in' && !o.void_open && o.fulfillment_status === 'out_for_delivery'
async function voided(r: { order: Order; access_token?: string }) {
  voiding.value = null
  const v = (r.order.voids ?? []).slice(-1)[0]
  await refreshNow()
  if (!v) return
  const text = voidMessage(r.order, v, r.access_token ?? '', contactName(r.order))
  voidDone.value = { order: r.order, v, text, copied: false }
  try { await copyText(text); voidDone.value.copied = true } catch { /* the button copies it */ }
}
async function copyVoid() { if (voidDone.value) { await copyText(voidDone.value.text); voidDone.value.copied = true } }
async function refunded(_: Order, amount: number) {
  refunding.value = false
  refundDone.value = t('vd.r.done', { s: money(amount, selected.value?.currency) })
  await refreshNow()
}
// paid in advance beyond what it came to: it goes back the way it was paid (docs/PRICING_CHECK.md P6)
const overpaying = ref(false)
const overpaidDone = ref('')
const howPaid = (o: Order) => methodText(o.pay_type ?? '', o.pay_method || o.pay_type || '')
const overpaidHead = (o: Order) => t(o.acceptance_status === 'cancelled' ? 'op.owed_cancelled' : o.acceptance_status === 'rejected' ? 'op.owed_rejected' : 'op.owed',
  { s: money(o.overpaid_owed ?? 0, o.currency) })
// a cancelled or rejected order came to nothing: all that was paid in advance goes back
const closedOrder = (o: Order) => o.acceptance_status === 'cancelled' || o.acceptance_status === 'rejected'
// the foot of the money card: green once paid, amber while there is money to take, plain when the order came to nothing
const payTone = (o: Order) => o.payment_status === 'paid' ? 'paid' : closedOrder(o) ? '' : 'due'
const payIcon = (o: Order) => o.pay_type === 'credit' ? 'wallet' : o.pay_type === 'cash' ? 'cash' : o.pay_type || o.payment_method === 'prepaid' ? 'card' : 'cash'
const prepaidCost = (o: Order) => closedOrder(o) ? 0 : o.totals.total
// what was done on one order is not shown on the next one opened (review
// 5b80f72 F02-6: "paid from the balance" stayed on an unpaid order)
// what the outside courier handed over too much goes back to the courier in cash (PS12)
const courierBacking = ref(false)
const courierBackDone = ref('')
async function courierBack(o: Order, amount: number) {
  courierBacking.value = false
  courierBackDone.value = t('op.c.done', { s: money(amount, o.currency) })
  await refreshNow()
}
watch(() => selected.value?.id, () => { courierBackDone.value = ''; courierBacking.value = false })
watch(() => selected.value?.id, () => { overpaidDone.value = ''; overpaying.value = false; spentNote.value = ''; refundDone.value = ''; changeNote.value = ''; changeWay.value = false })
// the store's word on a friend's transfer, said where the order's other news is
async function friendAnswered(note: string) {
  quickDone.value = note
  await refreshNow()
}
async function overpaidBack(o: Order, amount: number) {
  overpaying.value = false
  overpaidDone.value = t('op.done', { s: money(amount, o.currency) })
  await refreshNow()
}
async function decideAddon(o: Order, seq: number, action: 'accept' | 'reject', reason = '') {
  error.value = ''; rejecting.value = false
  try { await post(`/merchant/orders/${o.id}/batches/${seq}/${action}`, action === 'reject' ? { reason } : {}) }
  catch (e) { error.value = addonErr(e) }
  await refreshNow()
}

const detailClose = ref<HTMLButtonElement | null>(null)
const detailActions = ref<HTMLDetailsElement | null>(null)
// the order whose log is up (OrderLogSheet, from 更多)
const logFor = ref(0)
const detailOptions = computed(() => !!selected.value && (can('order.view') || canCancel(selected.value) ||
  canRecordPay(selected.value) || canAdjust(selected.value) || canChangeWay(selected.value) || canSpendCredit(selected.value) || canAssign(selected.value) || canUnassign(selected.value) || (canAdd(selected.value) && !!selected.value.addon?.open && featureOn('delivery_orders')) ||
  (can('table.use') && !!tableSteps(selected.value).length) || canCancelTable(selected.value) ||
  (can('order.handle') && !!(finishStep(selected.value) || deleteStep(selected.value)))))
// ---- the order details (docs/mockups/order-detail-screens) ----
// a clock time in the store's time zone: "14:05"
const hm = (iso: string | null | undefined, tz?: string) =>
  iso ? new Date(iso).toLocaleTimeString('en-GB', { timeZone: tz || undefined, hour: '2-digit', minute: '2-digit' }) : ''
// a line's choices as every page writes them (itemRows.ts, the order desk's table)
const lineRows = (it: Parameters<typeof savedRows>[0], currency: string) => savedRows(it, staffWords(currency))
const lineTotals = (o: Order) => {
  const live = o.items.filter(i => i.prep_status !== 'cancelled')
  return { k: live.length, n: live.reduce((n, i) => n + i.qty, 0) }
}
// the customer and delivery cards: where it goes, the store's number for the day, who to call
const infoCards = computed(() => {
  const o = selected.value
  if (!o) return false
  const address = o.service_type === 'delivery' && (!o.platform || !!o.address_line)
  const seq = !o.platform && (!!o.day_seq || o.acceptance_status === 'pending')
  return address || seq || !o.platform || !!o.customer_name
})
const detailTools = computed(() => !!selected.value && !!corner(selected.value))
// one row of steps in place of the status in four places: taken, made, packed, on the way, there
type Step = { key: string; label: string; sub: string; state: 'done' | 'cur' | 'wait' | 'bad' | ''; count?: boolean }
function stepsOf(o: Order): Step[] | null {
  if ((o.kind ?? 'goods') !== 'goods' || !['delivery', 'pickup', 'dine_in'].includes(o.service_type)) return null
  if (o.acceptance_status !== 'pending' && o.acceptance_status !== 'accepted') return null
  const tz = o.timezone, f = o.fulfillment_status, taken = o.acceptance_status === 'accepted'
  const prog = readyTag(o)
  const out: Step[] = [taken
    ? { key: 'accept', label: t('odx.accept'), sub: hm(o.accepted_at, tz), state: 'done' }
    : { key: 'accept', label: t('odx.accept'), sub: t(awaitingFriend(o) ? 'df.tag_wait' : 'a.pending'), state: awaitingFriend(o) ? 'wait' : 'cur' }]
  const packed = o.packing_status === 'packed' || f !== 'none'
  const cooked = taken && (packed || !prog || prog.ready >= prog.total)
  out.push({ key: 'cook', label: t('odx.cook'), sub: prog ? t('kp.order_tag', { a: prog.ready, b: prog.total }) : '',
    state: cooked ? 'done' : taken ? 'cur' : '', count: !!prog })
  if (o.service_type === 'dine_in') {
    const paid = o.payment_status === 'paid' || f === 'dined'
    out.push({ key: 'paid', label: t('odx.paid'), sub: '', state: paid ? 'done' : cooked ? 'cur' : '' })
    return out
  }
  out.push({ key: 'pack', label: t('odx.pack'), sub: packed ? hm(o.packed_at, tz) : cooked ? t('p.ready_to_pack') : '',
    state: packed ? 'done' : cooked ? 'cur' : '' })
  if (o.service_type === 'pickup') {
    out.push({ key: 'picked', label: t('odx.picked'), sub: f === 'picked_up' ? hm(o.completed_at, tz) : f === 'awaiting_pickup' ? t('f.awaiting_pickup') : '',
      state: f === 'picked_up' ? 'done' : f === 'awaiting_pickup' ? 'cur' : '' })
    return out
  }
  const deliver: Step = { key: 'deliver', label: t('odx.deliver'), sub: '', state: '' }
  if (f === 'awaiting_handoff') { deliver.state = withRider(o) ? 'wait' : 'cur'; deliver.sub = withRider(o) ? t(verifies(o) ? 'vf.wait' : 'vf.collect') : whereText(o) }
  else if (f === 'out_for_delivery') { deliver.state = 'cur'; deliver.sub = t('odx.left', { time: hm(o.handed_off_at, tz) }) }
  else if (f === 'arrived') { deliver.state = 'cur'; deliver.sub = t('f.arrived') }
  else if (f === 'delivery_failed') { deliver.state = 'bad'; deliver.sub = t('f.delivery_failed') }
  else if (f === 'delivered') { deliver.state = 'done'; deliver.sub = hm(o.handed_off_at, tz) }
  out.push(deliver)
  out.push({ key: 'delivered', label: t('odx.delivered'), sub: f === 'delivered' ? hm(o.completed_at, tz) : '', state: f === 'delivered' ? 'done' : '' })
  return out
}
const detailSteps = computed(() => selected.value ? stepsOf(selected.value) : null)
const sheetLayer = ref<HTMLElement | null>(null)
const sheetOpen = computed(() => !!(adjFor.value || payFor.value || approving.value || reasonAsk.value || voidDone.value || editing.value || hc.sheet.value ||
  finishing.value || reporting.value || (!!swapping.value && !!selected.value) || assignFor.value || (!!courierSheet.value && !!selected.value?.courier) || !!courierFailing.value || !!callingFor.value ||
  !!listCourierOrder.value ||
  (!!logFor.value && logFor.value === selected.value?.id) || (!!balFor.value && balFor.value === selected.value?.id) ||
  (selected.value && (voiding.value || spending.value || changeWay.value || refunding.value || overpaying.value || courierBacking.value || cardAt.value || cardMoments.value))))
let detailOpener: HTMLButtonElement | null = null
let sheetOpener: HTMLElement | null = null

// an order's tag on the rider bar opens it as the list's 详情 does (§5); in history it is fetched
async function openFromBar(id: number, el: HTMLElement) {
  if (!orders.value.some(o => o.id === id)) {
    const o = await get<Order>(`/merchant/orders/${id}`).catch(() => null)
    if (!o) return
    found.value = o
  }
  detailOpener = el instanceof HTMLButtonElement ? el : null
  selectedId.value = id
}
function openOrder(id: number, event: MouseEvent) {
  const target = event.currentTarget as HTMLElement
  detailOpener = target instanceof HTMLButtonElement ? target : target.querySelector('.order-details')
  selectedId.value = id
}
function closeOrder() {
  if (!sheetOpen.value) selectedId.value = null
}
function closeDetailActions(restoreFocus = false) {
  const actions = detailActions.value
  if (!actions?.open) return
  actions.open = false
  if (restoreFocus) actions.querySelector('summary')?.focus({ preventScroll: true })
}
function dismissDetailActions(e: MouseEvent) {
  if (e.target instanceof Node && !detailActions.value?.contains(e.target)) closeDetailActions()
  if (bagsEdit.value && e.target instanceof Node && !bagsBox.value?.contains(e.target)) bagsEdit.value = 0
}
function onDetailEscape() {
  if (bagsEdit.value) { bagsEdit.value = 0; bagsBox.value?.querySelector('button')?.focus({ preventScroll: true }) }
  else if (detailActions.value?.open) closeDetailActions(true)
  else closeOrder()
}
watch(() => selected.value?.id, () => { logFor.value = 0; balFor.value = 0 })
watch(() => selected.value?.id, (id, previous) => {
  if (id) detailClose.value?.focus({ preventScroll: true })
  else if (previous && !sheetOpen.value) detailOpener?.focus({ preventScroll: true })
}, { flush: 'post' })
watch(sheetOpen, open => {
  if (open) sheetOpener = document.activeElement instanceof HTMLElement ? document.activeElement : null
})
watch(sheetOpen, open => {
  if (open) sheetLayer.value?.querySelector<HTMLElement>('button:not(:disabled), input:not(:disabled), textarea')?.focus()
  else if (sheetOpener?.isConnected) sheetOpener.focus({ preventScroll: true })
  else (detailClose.value ?? detailOpener)?.focus({ preventScroll: true })
}, { flush: 'post' })

function keepFocus(event: KeyboardEvent) {
  const container = event.currentTarget as HTMLElement
  const controls = [...container.querySelectorAll<HTMLElement>('a[href], button, input, select, summary, textarea, [tabindex]')]
    .filter(el => el.tabIndex >= 0 && !el.matches(':disabled') && el.getClientRects().length && !el.closest('[inert]'))
  const first = controls[0], last = controls[controls.length - 1]
  if (event.shiftKey ? document.activeElement === first : document.activeElement === last) {
    event.preventDefault()
    const next = event.shiftKey ? last : first
    next?.focus()
  }
}

// the owner's opening guide while it is not done (docs/MERCHANT_SIGNUP_DESIGN.md §7.4)
const guideCard = computed(() => {
  const g = guide.branch === session.branchId ? guide.info : null
  if (!g || !g.pinned || (!g.preparing && !g.next)) return ''
  if (!g.next || g.next === 'open') return t('og.card_open', { a: g.done, b: g.total })
  return t('og.card', { a: g.done, b: g.total, step: t(g.next === 'place' && !g.modes.delivery ? 'og.s.place_only' : 'og.s.' + g.next) })
})
</script>

<template>
  <div>
    <div class="page orders-page" :inert="!!selected || sheetOpen">
      <header class="orders-head">
        <h1>{{ t('od.all_orders') }}</h1>
        <div class="row wrap orders-actions">
          <label data-help="ord-sound" class="check"><input type="checkbox" :checked="sound" @change="toggleSound" />{{ t('new_order_sound') }}</label>
          <router-link v-if="storeShows('/merchant/dispatch')" class="btn small" to="/merchant/dispatch" data-testid="to-dispatch">{{ t('dsp.nav') }} ›</router-link>
          <router-link v-if="can('order.manual') && featureOn('delivery_orders')" class="btn primary small" to="/merchant/order/delivery" data-testid="manual-order-new">{{ t('pos.new_delivery') }}</router-link>
        </div>
      </header>
      <!-- failed deliveries nobody has dealt with (docs/DELIVERY_FAIL_DESIGN.md §4.3) -->
      <FailAlarm :orders="orders.filter(deskOrder)" :now="now" :sound="sound" @go="o => (selectedId = o.id)" />
      <TroubleAlarm :items="troubleItems" :now="now" :sound="sound" @go="() => storeShows('/merchant/dispatch') && $router.push('/merchant/dispatch')" />
      <OrdersRiderBar v-if="showBar && bar" :riders="bar.riders" :couriers="bar.couriers" :rota-kept="bar.rota_kept" :tz="bar.timezone || orders[0]?.timezone" :checks="checks"
        :now="now" :picked="riderFilter" @pick="id => (riderFilter = id)" @open="openFromBar" />
      <div class="orders-toolbar">
        <div class="seg light">
          <button type="button" :class="{ on: scope === 'active' }" :aria-pressed="scope === 'active'" @click="setScope('active')">{{ t('active') }}<span v-if="scope === 'active' && pendingCount"> · {{ pendingCount }}</span></button>
          <button data-help="ord-history" type="button" :class="{ on: scope === 'history' }" :aria-pressed="scope === 'history'" @click="setScope('history')">{{ t('history') }}</button>
          <button v-if="can('order.cancel')" type="button" data-help="ord-deleted" :class="{ on: scope === 'deleted' }" :aria-pressed="scope === 'deleted'" data-testid="ord-deleted" @click="setScope('deleted')">{{ t('oq.deleted') }}</button>
        </div>
        <div class="order-date-filter">
          <label>{{ t('sc.p.from') }} <input v-model="dateFrom" type="date" :max="dateTo || undefined" data-testid="orders-from"></label>
          <label>{{ t('sc.p.to') }} <input v-model="dateTo" type="date" :min="dateFrom || undefined" data-testid="orders-to"></label>
          <button type="button" class="btn small" @click="useToday">{{ t('today') }}</button>
          <button v-if="dateFrom || dateTo" type="button" class="btn link small" @click="clearDates">{{ t('clear') }}</button>
        </div>
        <div class="ottabs order-sort">
          <button type="button" :class="{ on: !sortSeq }" data-testid="ord-sort-time" @click="setSort(false)">{{ t('sq.sort_new') }}</button>
          <button type="button" :class="{ on: sortSeq }" data-testid="ord-sort-seq" @click="setSort(true)">{{ t('sq.sort_seq') }}</button>
        </div>
        <input data-help="ord-search" v-model="search" class="order-search" type="search" maxlength="40" :aria-label="t('search')"
          :placeholder="t('sq.search') + ' · ' + t('on.search')" :title="t('sq.search') + ' · ' + t('on.search')" data-testid="ord-search">
      </div>
      <div v-if="search.trim() || dateFrom || dateTo" class="onfind">
        <div v-if="noKind === 'wrong'" class="small" style="color:var(--bad)" data-testid="ono-wrong">{{ t('on.wrong') }}</div>
        <div v-else-if="noHits && !noHits.length && (noKind === 'whole' || !shown.length)" class="small muted" data-testid="ono-none">{{ t(noKind === 'whole' ? 'on.none_whole' : 'on.none_tail') }}</div>
        <div v-if="noHits?.length" class="onhits">
          <button v-for="h in noHits" :key="h.id" type="button" class="onhit" :class="{ sel: h.id === selectedId }" data-testid="ono-hit" @click="openHit(h)">
            <b>{{ orderNoText(h.order_no) }}</b><span class="muted">{{ h.public_no }} · {{ whenText(h.created_at, h.timezone) }} · {{ money(h.total, h.currency) }}</span></button>
        </div>
        <div class="small muted" data-testid="orders-search-scope">{{ t('od.search_scope') }}</div>
      </div>
      <router-link v-if="guideCard" class="guidecard" to="/merchant/start" data-testid="guide-card">
        <span class="grow">{{ guideCard }}</span><b>{{ t('og.continue') }} ›</b></router-link>
      <PostNudge v-else-if="can('post.write')" :bid="bid" />
      <div v-if="!online" class="banner warn" style="margin-bottom:12px">{{ t('offline') }}</div>
      <!-- a platform sent another rider for a bag packed and waiting: told once, until someone here saw it
           (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §8, Q15) -->
      <div v-for="o in riderSwaps" :key="'rs' + o.id" class="banner warn row" style="margin-bottom:12px;gap:10px" role="alert"
        data-testid="rider-swap-bar" :data-order="o.public_no">
        <span class="grow"><b>{{ o.public_no }}</b> {{ t('oa.p.o.swap_bar', { now: riderNow(o), was: riderWasName(o) }) }}</span>
        <button type="button" class="btn small" data-testid="rider-swap-ok" @click="act(o, 'platform-rider/seen')">{{ t('oa.p.o.swap_ok') }}</button>
      </div>
      <!-- a platform changed an order it pushed: in red, what was added and taken off and the amount, until someone here
           saw it (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §7.2) -->
      <div v-for="o in platformChanges" :key="'pc' + o.id" class="banner bad row" style="margin-bottom:12px;gap:10px" role="alert"
        data-testid="platform-change-bar" :data-order="o.public_no">
        <span class="grow"><b>{{ o.public_no }}</b> {{ changeBar(o) }}</span>
        <button type="button" class="btn small" data-testid="platform-change-ok" @click="act(o, 'platform-change/seen', { revision: changeShown(o) })">{{ t('oa.p.o.swap_ok') }}</button>
      </div>
      <template v-if="!selected">
        <div v-if="error" class="banner bad" style="margin-bottom:12px" role="alert">{{ error }}</div>
        <div v-else-if="approvedBy" class="banner ok" style="margin-bottom:12px" data-testid="approved-by">{{ approvedBy }}</div>
        <div v-if="quickDone" class="banner ok" style="margin-bottom:12px" role="status" data-testid="quick-done">{{ quickDone }}</div>
      </template>

      <div class="list">
        <BrandSeg v-if="multiBrand()" v-model="brandFilter" :brands="brandsHere()" all class="ord-brands" />
        <div class="ottabs" data-testid="ot-tabs">
          <button :class="{ on: !typeFilter && !waitsOnly }" @click="pickType('')">{{ t('ot.all') }} {{ byBrand.length }}</button>
          <button v-for="x in typeTabs" :key="x.id" :class="{ on: typeFilter === x.id }" :data-testid="'ot-tab-' + x.id" @click="pickType(x.id)">{{ allTypeText(x.id) }} {{ x.n }}</button>
          <button v-if="waitingPay.length" type="button" :class="{ on: waitsOnly }" data-help="ord-waits" data-testid="ot-tab-waits" @click="pickType(''); waitsOnly = true">{{ t('df.tab') }} {{ waitingPay.length }}</button>
          <button v-if="riderFilter" type="button" class="orb-only" data-testid="orb-filter" :aria-label="t('orb.clear')" @click="riderFilter = 0">
            {{ riderFilter === -1 ? t('orb.only_courier', { n: shown.length }) : t('orb.only', { name: pickedName, n: shown.length }) }}<span class="x" aria-hidden="true">×</span></button>
        </div>
        <div v-if="typeFilter === 'dine_in'" class="ottabs" data-testid="ot-dine-tabs">
          <button :class="{ on: !dineFilter }" @click="dineFilter = ''">{{ t('ot.all') }} {{ dineAll.length }}</button>
          <button v-for="x in DINE_SOURCES" :key="x" :class="{ on: dineFilter === x }" :data-testid="'ot-dine-' + x" @click="dineFilter = x">{{ t('ot.ds.' + x) }} {{ dineAll.filter(o => o.dine_source === x).length }}</button>
        </div>
        <div v-if="shiftTabs.length" class="ottabs" data-testid="ws-tabs">
          <button :class="{ on: !shiftFilter }" @click="shiftFilter = ''">{{ t('ws.all') }} {{ byType.length }}</button>
          <button v-for="x in shiftTabs" :key="x.id" :class="{ on: shiftFilter === x.id }" :data-testid="'ws-tab-' + x.id" @click="shiftFilter = x.id"><i class="wsdot" :style="{ background: x.color }"></i>{{ x.id === '-' ? t('ws.outside') : x.id }} {{ x.n }}</button>
        </div>
        <div class="orders-register" role="region" :aria-label="t('od.all_orders')" tabindex="0">
          <table class="orders-table" data-testid="orders-table">
            <thead>
              <tr>
                <th scope="col">{{ t('ol.ordered_at') }}</th>
                <th scope="col">{{ t('order_no') }}</th>
                <th scope="col">{{ t('customer') }}</th>
                <th scope="col">{{ t('rider') }}</th>
                <th scope="col" class="order-address">{{ t('address') }}</th>
                <th scope="col" class="order-total">{{ t('vo.total') }}</th>
                <th scope="col">{{ t('bl.state') }}</th>
                <th scope="col">{{ t('ox.ops') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(o, oi) in shown" :key="o.id" :data-help="oi === 0 ? 'ord-card' : undefined" :data-order="o.id" class="ord"
                :class="{ sel: o.id === selectedId, pend: o.acceptance_status === 'pending' && !awaitingFriend(o), wait: withRider(o), waits: awaitingFriend(o) }" @click="openOrder(o.id, $event)">
                <td class="order-time">
                  <time :datetime="o.created_at" data-testid="ord-time"><span class="order-clock">{{ placedAt(o).clock }}</span><span class="order-date">{{ placedAt(o).date }}</span></time>
                  <span v-if="scope === 'active' && deskOrder(o) && !awaitingFriend(o)" class="order-subtext">{{ t('waiting') }} {{ waited(o) }} {{ t('min') }}</span>
                  <span v-if="o.scheduled_for" class="order-subtext">{{ t('scheduled') }} {{ whenText(o.scheduled_for, o.timezone) }}</span>
                  <span v-if="o.kind === 'service' && o.service" class="order-subtext">{{ t('scheduled') }} {{ whenText(o.service.starts_at, o.timezone) }}</span>
                </td>
                <th scope="row" class="order-id">
                  <b><span v-if="o.day_seq" class="oseq" :class="{ gone: o.acceptance_status === 'cancelled' || o.acceptance_status === 'rejected' }" data-testid="ord-seq">#{{ o.day_seq }}</span>{{ o.public_no }}</b>
                  <span v-if="seqDay(o)" class="order-seqday" data-testid="ord-seq-day">{{ seqDay(o) }}</span>
                  <span class="order-tags">
                    <BrandTag :name="o.brand_name" :color="o.brand_color" />
                    <span class="tag ottag" :style="{ background: ownKind(o) ? typeColor[o.kind!] : colorOf(o) }" data-testid="ot-tag">{{ ownKind(o) ? allTypeText(allType(o)) : typeLabel(o) }}</span>
                    <span v-if="o.order_source" class="tag info" data-testid="by-staff-tag">{{ t('vo.tag', { s: srcText(o.order_source) }) }}</span>
                    <span v-if="o.shift_day && featureOn('work_shifts')" class="tag ottag" :style="{ background: o.shift_color || OUTSIDE_COLOR }" data-testid="ws-tag">{{ o.shift_name || t('ws.outside') }}</span>
                    <span v-if="o.group_cart_id" class="tag info" data-testid="gorder-tag">{{ t('ug.go.m_tag', { n: o.group_people ?? 1 }) }}</span>
                    <span v-if="addrMarked(o)" class="tag bad" data-testid="addr-changed-tag">{{ t('oe.tag.addr') }}<template v-if="riderUnseen(o)"> · {{ t('oe.rider_unseen') }}</template></span>
                    <span v-else-if="otherMarked(o)" class="tag warn" :data-testid="o.changed?.amount ? 'amount-changed-tag' : 'details-changed-tag'">{{ markText(o) }}<template v-if="riderUnseen(o)"> · {{ t('oe.rider_unseen') }}</template></span>
                  </span>
                </th>
                <td class="order-person">
                  <b v-if="o.customer_name">{{ o.customer_name }}</b>
                  <span v-if="o.member_no" :class="{ 'order-subtext': o.customer_name }">{{ memberNo(o) }}</span>
                  <span v-if="o.contact_phone || o.customer_phone || o.customer_phone_raw" class="order-subtext">{{ shopPhone(o.contact_phone || o.customer_phone || o.customer_phone_raw) }}</span>
                  <span v-if="!o.customer_name && !o.member_no && !o.contact_phone && !o.customer_phone">—</span>
                  <FailRecordTag :record="o.fail_record" :order-id="o.id" :tz="o.timezone" />
                  <router-link v-if="msgsOf(o) !== undefined" class="order-msg" :to="{ path: '/merchant/messages', query: { order: o.id } }" :title="t('om.open')"
                    data-testid="ord-msgs" @click.stop><MxIcon name="chat" :size="12" />{{ msgText(msgsOf(o)!) }}</router-link>
                </td>
                <!-- an outside courier: the platform, the rider as typed, the tracking link, and while it is coming when it was
                     called and how long ago (docs/COURIER_PICKUP_DESIGN.md §5.1, picture 04) -->
                <td v-if="o.courier" class="order-courier" data-testid="ord-courier" :data-status="o.courier.status">
                  <span class="order-cr-h"><span class="tag info">{{ t('dsp.cr.tag') }}</span><b>{{ o.courier.service }}</b></span>
                  <span v-if="o.courier.rider" class="order-cr-rider">{{ o.courier.rider }}</span>
                  <a v-if="o.courier.track_url" class="order-cr-lnk" :href="o.courier.track_url" target="_blank" rel="noopener noreferrer" @click.stop>{{ t('dsp.cr.track_link') }} ↗</a>
                  <span v-if="courierBooked(o.courier) || !o.courier.rider" class="order-subtext" data-testid="ord-courier-meta">{{ courierMeta(o) }}</span>
                </td>
                <td v-else>{{ o.delivery?.rider_name || '—' }}<span v-if="verifies(o)" class="order-verify">{{ t('vf.short') }}</span></td>
                <td class="order-address">
                  <ZoneTag v-if="o.zone_name" class="order-zone" :name="o.zone_name" :color="o.zone_color" />
                  <b v-else-if="dineIn(o) && o.table_name" data-testid="ord-table">{{ tableText(o) }}</b>
                  <span v-else class="order-subtext">{{ svcText(o) }}</span>
                  <AddrText v-if="o.address_line" :o="o" />
                </td>
                <!-- the total and how it is paid share one column (brian 2026-12-21): amount and paid/unpaid on
                     the first line, the payment method on a line of its own -->
                <td class="order-total">
                  <span class="order-total-line"><b class="order-amount">{{ o.parcel?.status === 'requested' ? '—' : money(o.totals.total, o.currency) }}</b><span v-if="o.pay_ask && askTag(o.pay_ask)" class="tag" :class="awaitingFriend(o) ? '' : 'friend'" data-testid="ord-friend">{{ askTag(o.pay_ask) }}</span><span v-else class="tag" :class="o.payment_status === 'paid' ? 'ok' : ''" data-testid="ord-paid">{{ t(o.payment_status) }}</span></span>
                  <span v-if="o.pay_ask" class="order-subtext" data-testid="ord-friend-line">{{ askLine(o.pay_ask, now, o.timezone) }}</span>
                  <span v-if="o.payment_method && (!o.pay_ask || o.pay_ask.status === 'asking')" class="order-subtext" data-testid="ord-pay-method">{{ o.pay_type === 'platform' ? t('ck.pt.platform') : t(o.payment_method) }}</span>
                </td>
                <td class="order-state">
                  <div class="order-tags">
                    <span v-if="ownState(o)" class="tag" :class="ownState(o)!.tone" data-testid="ord-own-state">{{ ownState(o)!.text }}</span>
                    <span v-else-if="awaitingFriend(o)" class="tag" data-testid="ord-not-yet">{{ t('df.not_yet') }}</span>
                    <span v-else class="tag" :class="accTag(o.acceptance_status)">{{ t('a.' + o.acceptance_status) }}</span>
                    <span v-if="unread(o)" class="tag bad" :data-unread="o.public_no">{{ t('rd.unread') }}</span>
                    <span class="tag" v-if="deskOrder(o) && o.acceptance_status === 'accepted'">{{ t('p.' + o.packing_status) }}</span>
                    <span v-if="scope === 'active' && !ownKind(o) && readyTag(o)" class="tag" :class="{ ok: readyTag(o)!.ready === readyTag(o)!.total }" data-testid="cp-order-tag">{{ t('kp.order_tag', { a: readyTag(o)!.ready, b: readyTag(o)!.total }) }}</span>
                    <span v-if="courierBooked(o.courier)" class="tag info" data-testid="ord-courier-tag">{{ t('dsp.cr.state.booked') }}</span>
                    <span class="tag" :class="{ wait: withRider(o) }" v-else-if="deskOrder(o) && o.acceptance_status === 'accepted'" data-testid="ord-where">{{ whereText(o) }}</span>
                    <span v-if="o.aftersale" class="tag" :class="o.aftersale.status === 'open' ? 'bad' : ''" data-testid="aftersale-tag">{{ t('as.d.' + o.aftersale.status) }}</span>
                    <span v-if="creditPending(o)" class="tag warn" data-testid="credit-pending-tag">{{ t('bf.pending', { s: money(o.credit_wanted ?? 0, o.currency) }) }}</span>
                    <span v-if="addons(o).length && o.service_type !== 'dine_in'" class="tag addon" data-testid="addon-tag">{{ t('ao.tag') }}<template v-if="addons(o).length > 1"> ×{{ addons(o).length }}</template></span>
                  </div>
                  <span v-if="pendingAddon(o)" class="order-pending-addon" data-testid="addon-pending-tag">
                    {{ t('ao.pending_head', { n: lineCount(pendingAddon(o)!.lines), s: money(pendingSum(o), o.currency) }) }}
                  </span>
                  <span v-if="waitingRequest(o)" class="order-pending-addon" data-testid="change-request-tag">
                    {{ t('oe.rq.tag', { n: leftMin(waitingRequest(o)!.expires_at) }) }}
                  </span>
                </td>
                <td><span class="order-ops"><button v-if="toCheck(o) && can('order.handle')" type="button" class="btn primary small" aria-haspopup="dialog" data-testid="ord-friend-check"
                  @click.stop="openOrder(o.id, $event)">{{ t('df.c.look') }}</button><button v-if="listHandable(o)" type="button" class="btn small order-cr-go" aria-haspopup="dialog" data-testid="ord-courier-hand"
                  :data-help="o.id === firstHand ? 'ord-courier-hand' : undefined"
                  @click.stop="listCourier = { id: o.id, w: 'hand' }">{{ t('dsp.cr.hand') }}</button><button type="button" class="btn small order-details" aria-haspopup="dialog"
                  @click.stop="openOrder(o.id, $event)">{{ t('vo.line_details') }}</button></span></td>
              </tr>
              <tr v-if="shown.length === 0"><td class="orders-empty" colspan="8">{{ pickedName ? t('orb.empty', { name: pickedName }) : t('no_orders') }}</td></tr>
            </tbody>
          </table>
          <div class="orders-grid-fill" :class="{ 'starts-shaded': shown.length % 2 === 1 }" aria-hidden="true"></div>
        </div>
      </div>
    </div>

    <div v-if="selected" class="detail-mask" @click.self="closeOrder">
      <section id="desk-order-detail" :key="selected.id" class="detail card" role="dialog" aria-modal="true" aria-labelledby="desk-order-title"
        :inert="sheetOpen" @click.capture="dismissDetailActions" @keydown.esc.stop="onDetailEscape" @keydown.tab="keepFocus">
        <!-- two lines: the store's number and what kind of order, then the order number (mockups order-detail-screens 02) -->
        <header class="detail-head">
          <div class="detail-top">
            <div class="detail-title">
              <h2 id="desk-order-title"><span v-if="selected.day_seq" class="oseq" data-testid="detail-seq">{{ seqText(selected) }}</span>{{ selected.public_no }}</h2>
              <span v-if="!detailSteps" class="tag" :class="selected.acceptance_status === 'accepted' ? 'ok' : accTag(selected.acceptance_status)" data-testid="detail-status">{{ t('a.' + selected.acceptance_status) }}</span>
              <BrandTag :name="selected.brand_name" :color="selected.brand_color" />
            </div>
            <div class="detail-head-actions">
              <a data-help="ord-print" class="btn small detail-print" :href="`/ticket/${selected.id}`" target="_blank" rel="noopener" :title="t('print')" :aria-label="t('print')">
                <MxIcon name="print" :size="16" /><span class="detail-print-text">{{ t('print') }}</span></a>
              <button ref="detailClose" type="button" class="btn small detail-close" :aria-label="t('close')" :title="t('close')"
                data-testid="order-back" @click="closeOrder">×</button>
            </div>
          </div>
          <div class="detail-meta">
            <span v-if="dineIn(selected) && selected.table_name" data-testid="detail-table"><b>{{ tableText(selected) }}</b></span>
            <span v-else>{{ svcText(selected) }}</span>
            <span v-if="selected.order_source" data-testid="detail-order-source">{{ t('vo.tag', { s: srcText(selected.order_source) }) }}</span>
            <span v-else-if="!selected.platform">{{ typeLabel(selected) }}</span>
            <span><time :datetime="selected.created_at" data-testid="detail-ordered-at">{{ shortStamp(selected.created_at, selected.timezone, true) }}</time></span>
            <span v-if="selected.shift_day && featureOn('work_shifts')"><span class="tag ottag" :style="{ background: selected.shift_color || OUTSIDE_COLOR }" :title="selected.shift_day" data-testid="ws-tag-detail">{{ selected.shift_name || t('ws.outside') }}</span></span>
            <span v-if="selected.order_no" class="detail-no-at"><OrderNoLine class="detail-no" :no="selected.order_no" icon /></span>
          </div>
          <div v-if="selected.details_changed_at" class="small muted detail-reprint" data-testid="reprint-hint">🖨 {{ t('oe.reprint') }}</div>
        </header>
        <div class="detail-scroll">
          <!-- where the order is: one line of steps instead of four places (mockup 01, problem 1) -->
          <ol v-if="detailSteps" class="detail-steps" data-testid="detail-steps">
            <li v-for="s in detailSteps" :key="s.key" class="detail-step" :class="s.state" :data-step="s.key" :aria-current="s.state === 'cur' || s.state === 'wait' || s.state === 'bad' ? 'step' : undefined">
              <span class="detail-step-dot" aria-hidden="true"><MxIcon v-if="s.state === 'done'" name="check" :size="12" /></span>
              <span class="detail-step-label">{{ s.label }}</span>
              <router-link v-if="s.key === 'cook' && s.count && scope === 'active' && storeShows('/merchant/progress')" class="detail-step-sub" :to="`/merchant/progress?order=${selected.id}`" data-testid="cp-order-link">{{ s.sub }} ›</router-link>
              <span v-else-if="s.sub" class="detail-step-sub">{{ s.sub }}</span>
            </li>
          </ol>
          <div v-if="selected.delivery" class="detail-rider-row" :class="{ wait: withRider(selected) }" data-testid="detail-rider">
            <span class="detail-rider-icon" aria-hidden="true"><MxIcon name="bike" :size="16" /></span>
            <span><span class="muted">{{ t('rider') }}</span> <b>{{ selected.delivery.rider_name }}</b></span>
            <span v-if="withRider(selected)" class="tag wait" data-testid="detail-verify">{{ whereText(selected) }}</span>
            <span v-else-if="!detailSteps" class="tag">{{ whereText(selected) }}</span>
            <span v-if="withRider(selected)" class="muted small" data-testid="detail-given">{{ t('vf.given', { time: hm(selected.delivery.assigned_at, selected.timezone) }) }}<template v-if="!unread(selected)"> · {{ t(selected.delivery.seen_at ? 'vf.seen' : 'vf.unseen') }}</template></span>
            <span v-if="unread(selected)" class="tag bad" data-testid="rider-unread">{{ t('rd.unread') }}</span>
            <span v-if="selected.handed_off_at && selected.fulfillment_status !== 'awaiting_handoff'" class="muted small">{{ t('odx.left', { time: hm(selected.handed_off_at, selected.timezone) }) }}</span>
            <span class="detail-rider-links">
              <a v-if="selected.delivery.rider_phone" class="detail-link quiet" :href="telHref(selected.delivery.rider_phone)">{{ shopPhone(selected.delivery.rider_phone) }}</a>
              <router-link v-if="storeShows('/merchant/rider-chats') && selected.delivery.rider_name" class="detail-link" data-testid="order-rider-chat" :to="{ path: '/merchant/rider-chats', query: { order: selected.id } }">
                <MxIcon name="chat" :size="14" />{{ t('rcd.open_chat') }}</router-link>
              <span v-if="selected.delivery.proof_at" data-testid="proof-row"><a class="detail-link quiet" :href="`/api/v1/merchant/orders/${selected.id}/proof`" target="_blank" rel="noopener">{{ t('rd.proof') }} · {{ whenText(selected.delivery.proof_at, selected.timezone) }}</a></span>
            </span>
          </div>
          <div class="detail-messages stack">
            <div v-if="error" class="banner bad" role="alert">{{ error }}</div>
            <div v-else-if="approvedBy" class="banner ok" data-testid="approved-by">{{ approvedBy }}</div>
            <div v-if="quickDone" class="banner ok" role="status">{{ quickDone }}</div>
            <!-- a friend pays it: their transfer to look at, or where it is (docs/PAY_FOR_ME_DESIGN.md §7) -->
            <PayAskDesk v-if="toCheck(selected)" :order="selected" :bid="bid" :ways="payOpts?.all" @done="friendAnswered" @moved="refreshNow()" />
            <div v-else-if="selected.pay_ask && selected.pay_ask.status !== 'paid'" class="banner" :class="awaitingFriend(selected) ? 'warn' : 'info'" data-testid="detail-friend">{{ askSays(selected.pay_ask, selected.timezone) }}</div>
            <div v-if="selected.deleted_at" class="banner warn" data-testid="order-deleted">{{ t('oq.deleted_by', { time: whenText(selected.deleted_at, selected.timezone), name: selected.deleted_by || '—' }) }}</div>
            <div v-if="selected.close_reason" class="banner bad">{{ t('reason') }}: {{ reasonText(selected.close_reason) }}</div>
            <div v-if="selected.delivery && unread(selected)" class="banner warn small">{{ t('rd.unread_hint', { name: selected.delivery.rider_name }) }}
              <a v-if="selected.delivery.rider_phone" :href="telHref(selected.delivery.rider_phone)">{{ shopPhone(selected.delivery.rider_phone) }}</a></div>
            <div v-if="failed(selected)" class="banner warn"><FailInfo :o="selected" :now="now" /></div>
            <!-- the rider's vehicle broke down on the way (docs/RIDER_SWAP_DESIGN.md §4.2) -->
            <div v-if="selected.swap?.status === 'going' && selected.swap.mode === 'meet'" class="banner warn" data-testid="order-swap">{{ kindText(selected.swap.kind) }} · {{ t('jj.d.wait_take', { name: selected.swap.to_name, time: hm(selected.swap.eta_meet, selected.timezone) }) }}
              <router-link v-if="storeShows('/merchant/dispatch')" to="/merchant/dispatch">{{ t('dsp.nav') }} ›</router-link></div>
            <div v-else-if="selected.trouble" class="banner bad" data-testid="order-trouble">{{ t('rider') }} · {{ kindText(selected.trouble.kind) }}
              <router-link v-if="storeShows('/merchant/dispatch')" to="/merchant/dispatch">{{ t('jj.d.go') }} ›</router-link></div>
            <div v-else-if="selected.swap?.status === 'done' && selected.swap.mode === 'meet'" class="banner info small" data-testid="order-swapped">{{ t('jj.d.taken_from', { name: selected.swap.from_name, time: hm(selected.swap.taken_at, selected.timezone) }) }}</div>
            <div v-else-if="selected.delivery?.fail_reason || selected.delivery?.fail_code" class="banner bad">{{ codeText(selected.delivery.fail_code, selected.delivery.fail_reason) || selected.delivery.fail_reason }}</div>
            <div v-if="selected.aftersale" class="banner stack" :class="selected.aftersale.status === 'open' ? 'warn' : 'info'" data-testid="aftersale-box">
              <div><b>{{ t('as.d.' + selected.aftersale.status) }}</b> · {{ t('as.r.' + selected.aftersale.reason) }} · {{ whenText(selected.aftersale.created_at, selected.timezone) }}</div>
              <div v-if="selected.aftersale.detail" style="white-space:pre-wrap">{{ selected.aftersale.detail }}</div>
              <div v-if="selected.aftersale.reply">{{ t('as.d.reply') }}: {{ selected.aftersale.reply }}</div>
              <template v-if="selected.aftersale.status === 'open'">
                <div class="small">{{ t('as.d.hint') }}</div>
                <div class="row wrap">
                  <template v-if="can('order.aftersale')">
                  <button data-help="ord-aftersale" class="btn primary small" data-testid="aftersale-resolve" @click="aftersale(selected, 'resolved')">{{ t('as.d.resolve') }}</button>
                  <button class="btn danger small" data-testid="aftersale-decline" @click="aftersale(selected, 'declined')">{{ t('as.d.decline') }}</button>
                  </template>
                  <template v-else>
                    <button data-help="ord-aftersale" class="btn small need" :title="t('rp.need')" data-testid="aftersale-locked" @click="aftersaleApproved(selected, 'resolved')">🔒 {{ t('as.d.resolve') }} · {{ t('ap.ask') }}</button>
                    <button class="btn small need" :title="t('rp.need')" @click="aftersaleApproved(selected, 'declined')">🔒 {{ t('as.d.decline') }} · {{ t('ap.ask') }}</button>
                  </template>
                </div>
              </template>
            </div>
            <!-- a group order of a group customers made (docs/USER_GROUP_DESIGN.md §11.2): the letters say whose each line is -->
            <div v-if="selected.group_cart_id" class="banner info" data-testid="gorder-banner">{{ t('ug.go.m_banner', { n: selected.group_people ?? 1 }) }}</div>
            <div v-if="selected.scheduled_for" class="banner info">{{ t(selected.service_type === 'delivery' ? 'deliver_at' : 'pickup_at') }} <b>{{ whenText(selected.scheduled_for, selected.timezone) }}</b>
              <span v-if="selected.release_at"> · {{ t('kitchen_from') }} {{ whenText(selected.release_at, selected.timezone) }}</span></div>
            <template v-if="failed(selected)">
              <div class="banner warn">{{ t('failed_hint') }}</div>
              <div v-if="featureOn('own_riders')" class="row wrap">
                <select :value="redeliverTo || selected.delivery?.rider_id || 0" :aria-label="t('choose_rider')" style="flex:1 1 160px" @change="redeliverTo = Number(($event.target as HTMLSelectElement).value)">
                  <option :value="0">—</option>
                  <option v-for="r in riders" :key="r.id" :value="r.id" :data-rider="r.username">{{ riderLabel(r) }}</option>
                </select>
                <button class="btn primary" :disabled="!(redeliverTo || selected.delivery?.rider_id) || courierBooked(selected.courier)" :title="courierBooked(selected.courier) ? t('dsp.cr.not_pick') : undefined" @click="redeliver(selected)">{{ t('redeliver') }}</button>
              </div>
              <button v-if="selected.kind !== 'parcel'" class="btn danger" style="align-self:flex-start" @click="closeFailed(selected)">{{ t('close_failed') }}</button>
            </template>
          </div>

          <!-- who and where, each card with its 修改 (or 改动记录) in the corner, the notes under them
               (problems 4, 7; docs/ORDER_EDIT_POPUP_DESIGN.md §2.1) -->
          <section v-if="infoCards || detailTools || orderNoteText(selected) || selected.staff_note" class="detail-info" aria-labelledby="detail-info-title">
            <div class="detail-section-head detail-info-head">
              <h3 id="detail-info-title">{{ t(selected.service_type === 'delivery' ? 'odx.people' : 'customer') }}</h3>
              <button v-if="detailTools && !infoCards" type="button" class="btn small detail-corner" data-testid="oe-open-log" @click="openLog(selected)">
                <MxIcon name="history" :size="13" />{{ t('oe.log') }}</button>
            </div>
            <div v-if="infoCards" class="detail-cards">
              <section v-if="selected.service_type === 'delivery' && (!selected.platform || selected.address_line)" class="detail-card detail-address" data-testid="detail-address">
                <div class="detail-card-head">
                  <MxIcon name="pin" :size="14" /><h4>{{ t('od.address') }}</h4>
                  <ZoneTag v-if="selected.zone_name" class="order-zone" :name="selected.zone_name" :color="selected.zone_color" />
                  <button v-if="selected.changed?.parts?.place" type="button" class="detail-changed" data-testid="changed-place" @click="openLog(selected, true)">{{ t('oe.changed_n', { n: selected.changed.parts.place }) }}</button>
                  <button data-help="ord-edit-place" v-if="corner(selected) === 'edit'" type="button" class="btn small detail-corner" data-testid="oe-open-place" @click="openEdit(selected, 'place')">
                    <MxIcon name="edit" :size="12" />{{ t('oe.edit') }}</button>
                  <button v-else-if="corner(selected) === 'log'" type="button" class="btn small detail-corner" data-testid="oe-log-place" @click="openLog(selected)">
                    <MxIcon name="history" :size="12" />{{ t('oe.log') }}</button>
                </div>
                <AddrText v-if="selected.address_line" class="detail-card-main" :o="selected" />
                <div v-if="selected.old_address" class="oldaddr small" :class="{ marked: addrMarked(selected) }" data-testid="old-address">
                  <span v-if="addrMarked(selected)" class="tag bad">{{ t('oe.tag.addr') }}</span>
                  {{ t('oe.old_addr') }}: <s>{{ oldAddrText(selected) }}</s> <span class="muted">· {{ t('oe.old_at', { time: whenText(selected.old_address.at, selected.timezone) }) }}</span>
                  <template v-if="addrMarked(selected)"> · <b :style="{ color: selected.old_address.rider_seen_at ? 'var(--ok)' : 'var(--bad)' }" data-testid="old-address-rider">{{ selected.old_address.rider_seen_at ? t('oe.rider_seen', { time: whenText(selected.old_address.rider_seen_at, selected.timezone) }) : t('oe.rider_unseen') }}</b></template></div>
                <div v-if="selected.zone_distance_m"><span class="tag warn" data-testid="outside-zone">{{ t('outside_zone', { n: selected.zone_distance_m }) }}</span></div>
                <div v-if="selected.address_note" class="small muted">{{ t('address_note') }} · {{ selected.address_note }}</div>
                <div v-if="selected.dest_lat != null || selected.address_photo" class="detail-links">
                  <a v-if="selected.dest_lat != null" class="detail-link" target="_blank" rel="noopener" :href="googleMapsLink(selected.dest_lat, selected.dest_lng!, selected.place_id)">{{ t('view_on_map') }} <span aria-hidden="true">↗</span></a>
                  <span v-if="selected.address_photo" data-testid="door-photo"><a class="detail-link quiet" :href="`/api/v1/merchant/orders/${selected.id}/address-photo`" target="_blank" rel="noopener">{{ t('oc.door_photo') }}</a></span>
                </div>
              </section>
              <section v-else-if="!selected.platform && (selected.day_seq || selected.acceptance_status === 'pending')" class="detail-card detail-address">
                <div class="detail-card-head"><h4>{{ t('sq.seq') }}</h4></div>
                <div v-if="selected.day_seq" class="detail-card-main" data-testid="detail-seq-day"><b>{{ seqText(selected) }}</b> <span class="small muted">· {{ t('sq.biz_day', { day: (selected.seq_day ?? '').slice(5) }) }}</span></div>
                <div v-else class="small muted">{{ t('sq.no_seq') }}</div>
              </section>
              <section v-if="!selected.platform || selected.customer_name || selected.customer_phone_raw" class="detail-card detail-contact">
                <div class="detail-card-head"><MxIcon name="user" :size="14" /><h4>{{ t('customer') }}</h4>
                  <button v-if="selected.changed?.parts?.contact" type="button" class="detail-changed" data-testid="changed-contact" @click="openLog(selected, true)">{{ t('oe.changed_n', { n: selected.changed.parts.contact }) }}</button>
                  <button v-if="corner(selected) === 'edit'" type="button" class="btn small detail-corner" data-testid="oe-open-contact" @click="openEdit(selected, 'contact')">
                    <MxIcon name="edit" :size="12" />{{ t('oe.edit') }}</button>
                  <button v-else-if="corner(selected) === 'log'" type="button" class="btn small detail-corner" data-testid="oe-log-contact" @click="openLog(selected)">
                    <MxIcon name="history" :size="12" />{{ t('oe.log') }}</button>
                </div>
                <div v-if="contactName(selected) || contactPhone(selected) || selected.customer_phone_raw" class="detail-card-main detail-contact-name" data-testid="order-contact">
                  <b v-if="contactName(selected) && custTap" class="cc-tap-name" role="button" tabindex="0" data-testid="od-cust-card" :title="t('ccd.label')"
                    @click="openCustCard" @keydown.enter="openCustCard">{{ contactName(selected) }}</b>
                  <b v-else-if="contactName(selected)">{{ contactName(selected) }}</b>
                  <a v-if="contactPhone(selected)" :href="telHref(contactPhone(selected))" data-testid="od-phone">{{ shopPhone(contactPhone(selected)) }}</a>
                  <span v-else-if="selected.customer_phone_raw" data-testid="od-phone-raw">{{ selected.customer_phone_raw }}</span>
                  <span v-if="selected.contact_pin" class="tag" data-testid="od-phone-pin">{{ t('oa.p.o.pin', { pin: selected.contact_pin }) }}</span>
                  <FailRecordTag :record="selected.fail_record" :order-id="selected.id" :tz="selected.timezone" />
                </div>
                <div v-if="selected.contact_phone && selected.customer_phone && selected.contact_phone !== selected.customer_phone" class="small muted">{{ t('oc.ordered_by') }} {{ shopPhone(selected.customer_phone) }}</div>
                <div v-if="selected.member_no || selected.placed_by" class="detail-contact-meta small muted" :data-testid="selected.order_source ? 'by-staff' : undefined">
                  <span v-if="selected.member_no">{{ t('vo.member_no') }} <b>{{ memberNo(selected) }}</b></span>
                  <span v-if="selected.placed_by">{{ t('vo.placed_by') }} {{ selected.placed_by }}</span>
                </div>
                <div v-if="contactApps(selected).length" class="small muted" data-testid="order-im">
                  <span v-for="(c, i) in contactApps(selected)" :key="c.field"><template v-if="i"> · </template>{{ c.label }} <b>{{ c.value }}</b></span>
                </div>
                <div v-if="selected.service_type !== 'dine_in' && !selected.platform" class="detail-links">
                  <router-link class="detail-link" data-testid="order-chat" :to="{ path: '/merchant/messages', query: { order: selected.id } }"><MxIcon name="chat" :size="14" />{{ t('ch.contact_customer') }}<span
                    v-if="msgsOf(selected) !== undefined" class="detail-unread" :class="{ dot: !msgsOf(selected) }" role="img" :aria-label="msgText(msgsOf(selected)!)" :title="msgText(msgsOf(selected)!)"
                    data-testid="order-chat-unread">{{ msgsOf(selected) ? msgCount(msgsOf(selected)!) : '' }}</span></router-link>
                  <OrderCustomerTag :bid="bid" :order="selected.id" @got="(yes: boolean) => regOf = { order: selected!.id, yes }" />
                  <template v-if="custBal && custBal.order === selected.id">
                    <button v-if="can('wallet.view')" type="button" class="detail-balance" data-help="ord-balance" data-testid="od-balance" :title="t('sc.p.entries')" @click="openBalance(selected)">
                      {{ t('bf.o.balance', { n: balancePlain(custBal.b, selected.currency) }) }}<span aria-hidden="true">›</span></button>
                    <span v-else class="detail-balance" data-testid="od-balance">{{ t('bf.o.balance', { n: balancePlain(custBal.b, selected.currency) }) }}</span>
                  </template>
                </div>
              </section>
              <!-- the outside courier written down for it or on the way with it (docs/COURIER_PICKUP_DESIGN.md §5.2) -->
              <section v-if="selected.courier" class="detail-card detail-courier" data-testid="od-courier" :data-status="selected.courier.status">
                <div class="detail-card-head"><h4>{{ t('dsp.cr.card') }}</h4>
                  <span v-if="courierBooked(selected.courier)" class="tag info" data-testid="od-courier-state">{{ t('dsp.cr.state.booked') }}</span></div>
                <CourierInfo :job="selected.courier" :order="selected" :now="now" :tz="selected.timezone" due>
                  <template v-if="can('order.handle') && courierBooked(selected.courier)">
                    <button type="button" class="btn small primary" data-help="ord-courier-give" :disabled="!bagReady(selected)" :title="bagReady(selected) ? undefined : t('dsp.cr.hand_no')"
                      data-testid="od-courier-hand" @click="courierSheet = 'hand'">{{ t('dsp.cr.hand') }}</button>
                    <button type="button" class="btn small" data-help="ord-courier-edit" data-testid="od-courier-edit" @click="courierSheet = 'edit'">{{ t('oe.edit') }}</button>
                    <button type="button" class="btn small" data-help="ord-courier-off" data-testid="od-courier-cancel" @click="courierOff(selected)">{{ t('dsp.cr.cancel') }}</button>
                  </template>
                  <template v-else-if="can('order.handle')">
                    <button type="button" class="btn small primary" data-help="ord-courier-done" :disabled="quickBusy" data-testid="od-courier-done" @click="finishCourier(selected)">{{ t('dsp.cr.delivered') }}</button>
                    <button type="button" class="btn small" data-help="ord-courier-fail" data-testid="od-courier-fail" @click="courierSheet = 'fail'">{{ t('sb.cf.btn') }}</button>
                    <button type="button" class="btn small" data-help="ord-courier-edit" data-testid="od-courier-edit" @click="courierSheet = 'edit'">{{ t('oe.edit') }}</button>
                  </template>
                </CourierInfo>
              </section>
            </div>
            <p v-if="verifies(selected)" class="small muted detail-sees" data-testid="detail-sees">{{ t('vf.store_sees', { name: selected.delivery?.rider_name ?? '' }) }}</p>
            <dl v-if="orderNoteText(selected) || selected.staff_note || noteEdit(selected)" class="detail-notes" :class="{ empty: !orderNoteText(selected) && !selected.staff_note }">
              <div v-if="orderNoteText(selected) || noteEdit(selected)" data-testid="ord-order-note" :data-empty="!orderNoteText(selected) || undefined"><dt>{{ t('order_note') }}</dt>
                <dd>{{ orderNoteText(selected) || t('oe.no_note') }}</dd>
                <button v-if="selected.changed?.parts?.order" type="button" class="detail-changed" data-testid="changed-order" @click="openLog(selected, true)">{{ t('oe.changed_n', { n: selected.changed.parts.order }) }}</button>
                <button v-if="noteEdit(selected)" type="button" class="btn small detail-corner note" data-testid="oe-open-order" @click="openEdit(selected, 'order')">
                  <MxIcon name="edit" :size="12" />{{ t('oe.edit') }}</button></div>
              <div v-if="selected.staff_note"><dt>{{ t('vo.d.staff_note') }}</dt><dd>{{ selected.staff_note }}</dd></div>
            </dl>
          </section>

          <div class="detail-messages stack">
            <div v-if="otherMarked(selected) && riderUnseen(selected)" class="small" style="color:var(--bad)" data-testid="details-rider-unseen">{{ markText(selected) }} · {{ t('oe.rider_unseen') }}</div>
            <div v-if="editDone" class="banner ok small" data-testid="oe-done">{{ editDone }}</div>
            <ChangeRequestBar v-if="waitingRequest(selected)" :key="'crb' + waitingRequest(selected)!.id" :order="selected"
              :can-answer="can('order.edit')" :answered="requestDone" />
            <PlatformBlock v-if="selected.platform" :order="selected" @changed="refreshNow" />
            <div v-if="pendingAddon(selected)" class="banner warn stack" data-testid="addon-pending">
              <div class="row between wrap"><b>{{ t('ao.pending_head', { n: lineCount(pendingAddon(selected)!.lines), s: money(pendingSum(selected), selected.currency) }) }}</b>
                <span class="small">⏱ {{ t('ao.pending_left', { n: leftMin(pendingAddon(selected)!.expires_at) }) }}</span></div>
              <div v-for="(l, i) in pendingAddon(selected)!.lines" :key="i" class="row between small">
                <div><b>{{ l.qty }} ×</b> <span v-if="l.gift" class="gift-tag">{{ t('gf.tag') }}</span>{{ pick(l.name, l.name_en) }}
                  <ItemRows :rows="lineRows(l, selected.currency)" /></div>
                <span>{{ money(l.line_total, selected.currency) }}</span></div>
              <div class="small">{{ money(pendingAddon(selected)!.total_before ?? 0, selected.currency) }} → <b>{{ money(pendingAddon(selected)!.total_after ?? 0, selected.currency) }}</b></div>
              <div v-if="can('order.handle')" class="row wrap">
                <button class="btn primary grow" data-testid="addon-accept" @click="decideAddon(selected, pendingAddon(selected)!.seq, 'accept')">{{ t('ao.accept') }}</button>
                <button class="btn danger" data-testid="addon-reject" @click="rejecting = !rejecting">{{ t('ao.reject') }}</button>
              </div>
              <div v-if="rejecting" class="stack" data-testid="addon-reasons"><span class="small">{{ t('ao.reject_title') }}</span>
                <div class="row wrap"><button v-for="r in presetSplit('ao.reasons')" :key="r" class="btn small" @click="decideAddon(selected, pendingAddon(selected)!.seq, 'reject', r)">{{ r }}</button></div></div>
            </div>
          </div>

          <div class="detail-grid">
            <!-- the count first as on a ticket, each choice on a row of its own in one language, 退货 quiet (problems 5, 6) -->
            <section class="detail-items" aria-labelledby="detail-items-title">
              <div class="detail-section-head">
                <h3 id="detail-items-title">{{ t('odx.items') }}</h3>
                <span class="detail-count">{{ t('odx.count', lineTotals(selected)) }}</span>
                <span v-if="selected.bags" ref="bagsBox" class="detail-bags-at">
                  <button v-if="canSetBags(selected) && can('order.handle')" type="button" class="detail-bags edit" :aria-expanded="!!bagsEdit" :title="t('oq.bags')"
                    :disabled="quickBusy" data-testid="detail-bags" @click="bagsEdit = bagsEdit ? 0 : selected.bags">
                    <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true"><path d="M3 5.5h10l.7 8H2.3zM5.5 7.5V4.6a2.5 2.5 0 0 1 5 0v2.9" /></svg>
                    {{ t('hc.sh.bags', { n: selected.bags }) }}<MxIcon name="edit" :size="11" /></button>
                  <span v-else class="detail-bags" :title="t('bags')" data-testid="detail-bags">
                    <svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true"><path d="M3 5.5h10l.7 8H2.3zM5.5 7.5V4.6a2.5 2.5 0 0 1 5 0v2.9" /></svg>
                    {{ t('hc.sh.bags', { n: selected.bags }) }}</span>
                  <span v-if="bagsEdit" class="detail-bags-pop" role="group" :aria-label="t('oq.bags')" data-testid="bags-pop">
                    <button type="button" class="btn small" :disabled="bagsEdit <= 1" aria-label="−" data-testid="bags-less" @click="bagStep(-1)">−</button>
                    <b aria-live="polite" data-testid="bags-n">{{ bagsEdit }}</b>
                    <button type="button" class="btn small" :disabled="bagsEdit >= 50" aria-label="+" data-testid="bags-more" @click="bagStep(1)">+</button>
                    <button type="button" class="btn small primary" data-testid="bags-save" @click="saveBags(selected)">{{ t('ck.save') }}</button>
                  </span>
                </span>
              </div>
              <div class="detail-lines">
                <template v-for="g in itemsByBatch(selected)" :key="g.seq">
                  <div v-if="grouped(selected)" class="bhead" :class="{ add: g.seq > 1 }" data-testid="batch-head">
                    <b>{{ batchTitle(g.seq) }}</b>
                    <span v-if="g.batch">{{ hm(g.batch.at, selected.timezone) }} · {{ batchSource(selected, g.batch) }}</span>
                    <span v-if="g.batch?.round_tags?.length">· {{ g.batch.round_tags.join(' · ') }}</span>
                    <span v-if="g.seq > 1 && g.batch?.total_before != null">· {{ money(g.batch.total_before, selected.currency) }} → {{ money(g.batch.total_after ?? 0, selected.currency) }}</span>
                    <a v-if="g.seq > 1" class="small batch-print" :href="`/ticket/${selected.id}?batch=${g.seq}`" target="_blank" rel="noopener" data-testid="batch-print">{{ t('ao.print_batch') }}</a>
                  </div>
                  <div v-for="it in g.items" :key="it.id" class="detail-line" :class="{ voidline: it.prep_status === 'cancelled' }" data-testid="order-line">
                    <span class="detail-line-qty">{{ it.qty }}<small>×</small></span>
                    <div class="detail-line-main">
                      <div class="detail-line-name">
                        <span v-if="baskets(selected)" class="tag info">{{ t('basket_short', { n: it.basket }) }}</span>
                        <span v-if="selected.group_cart_id && it.who" class="tag info" data-testid="line-who">{{ whoLetter(it.who) }}</span>
                        <span v-if="it.gift" class="gift-tag" data-testid="gift-tag">{{ t('gf.tag') }}</span>
                        <span v-if="it.code" class="detail-line-code" data-testid="line-code">{{ it.code }}</span>
                        <!-- one name, in the language the back office is set to (brian 2026-12-20) -->
                        <b>{{ pick(it.name, it.name_en) }}</b>
                        <span v-if="unmatchedLine(selected, it)" class="tag bad" data-testid="line-unmatched">{{ t('oa.p.o.tag') }}</span>
                      </div>
                      <ItemRows :rows="lineRows(it, selected.currency)" class="detail-line-opts" :data-testid="lineTagRows(it).length ? 'line-notes' : undefined" />
                      <div v-for="v in voidsOf(selected, it)" :key="v.id" class="small voidnote" data-testid="void-note">{{ voidNote(v, selected.timezone) }}
                        <a v-if="v.wasted" :href="`/ticket/${selected.id}?void=${v.id}`" target="_blank" rel="noopener">{{ t('vd.print') }}</a>
                      </div>
                      <span v-if="selected.acceptance_status === 'accepted' && it.prep_status !== 'pending' && it.prep_status !== 'cancelled'" class="detail-line-state" :class="it.prep_status">{{ t('i.' + it.prep_status) }}</span>
                    </div>
                    <span class="detail-line-price">{{ money(it.line_total, selected.currency) }}</span>
                    <span class="detail-line-act"><button data-help="ord-void" v-if="canVoid(selected, it)" type="button" class="btn small voidbtn" data-testid="void-btn" @click="voiding = it">{{ t('vd.btn') }}</button></span>
                  </div>
                </template>
              </div>
              <div v-for="b in (selected.batches ?? []).filter(b => b.seq > 1 && b.status !== 'accepted' && b.status !== 'pending')" :key="b.seq" class="small muted detail-dropped" data-testid="batch-dropped">
                {{ batchTitle(b.seq) }} · {{ t('ao.src.customer') }} · {{ t('ao.st.' + b.status) }}<template v-if="b.reject_reason">（{{ b.reject_reason }}）</template>
              </div>
              <div v-if="voidClosed(selected)" class="small muted detail-dropped" data-testid="void-closed">{{ t('vd.closed') }}</div>
            </section>
            <section class="detail-money" aria-labelledby="detail-money-title">
              <div class="detail-section-head">
                <h3 id="detail-money-title">{{ t('odx.money') }}</h3>
              </div>
              <TotalsTable :totals="selected.totals" :currency="selected.currency" :delivery="selected.service_type === 'delivery'" :discounts="selected.discounts" :credit-paid="selected.credit_paid" />
              <div v-if="selected.totals.adj_percent_bp || selected.totals.adj_mode" class="row between adjrow" data-testid="adj-row">
                <span class="muted">{{ t('ck.adj') }}</span><span>{{ adjText(selected) }}</span>
              </div>
              <!-- how it is paid and whether it is: the foot of the money card, amber until paid, green once it is
                   (brian 2026-12-29); what else there is to know of the payment on lines under it -->
              <div class="detail-pay" :class="payTone(selected)" data-testid="detail-pay">
                <div class="detail-pay-head">
                  <span class="detail-pay-icon"><MxIcon :name="payIcon(selected)" :size="17" /></span>
                  <span v-if="selected.payment_status === 'paid' && selected.pay_type" class="detail-pay-how" data-testid="pay-row">{{ payText(selected) }}</span>
                  <span v-else-if="selected.payment_method || selected.pay_type === 'platform'" class="detail-pay-how">{{ selected.pay_type === 'platform' ? t('ck.pt.platform') : t(selected.payment_method) }}</span>
                  <b class="detail-pay-state">{{ t(selected.payment_status) }}</b>
                </div>
                <div v-if="selected.payment_status === 'paid' && selected.pay_type && (selected.pay_check || selected.pay_check_note)" class="small" data-testid="pay-check">
                  <span v-if="selected.pay_check" class="tag" :class="selected.pay_check === 'ok' ? 'ok' : 'bad'">{{ t('rc.check_tag', { s: t('rc.st.' + selected.pay_check) }) }}</span>
                  {{ selected.pay_check_note }}</div>
                <div v-if="selected.pay_ask?.status === 'paid'" class="small" data-testid="detail-friend-paid">{{ askSays(selected.pay_ask, selected.timezone) }}</div>
                <div v-if="selected.changed?.amount" class="small" data-testid="amount-changed">{{ amountLine(selected.changed.amount, selected.currency) }}
                  · {{ t('lq.l.why', { s: selected.changed.amount.why }) }}</div>
                <div v-if="cashTakeLine(selected)" class="small detail-cash" data-testid="order-cash-due">{{ cashTakeLine(selected) }}</div>
                <div v-if="riderChangeLine(selected)" class="small detail-cash" data-testid="order-change-way">{{ riderChangeLine(selected) }}</div>
                <div v-else-if="tenderOf(selected).text" class="small detail-cash" :style="{ color: tenderOf(selected).short ? 'var(--bad)' : '' }" data-testid="order-tender">{{ tenderOf(selected).text }}</div>
                <div v-if="doneChangeLine(selected)" class="small detail-cash" data-testid="order-change-done">{{ doneChangeLine(selected) }}
                  <span v-if="selected.tender_change?.agreed" class="tag" data-testid="order-change-agreed">{{ t('zl.r.agreed') }}</span>
                  <span v-if="selected.tender_change?.fixed" class="tag" data-testid="order-change-fixed">{{ t('zl.f.fixed') }}</span></div>
                <div v-if="selected.tender_change?.disputed_at" class="small detail-cash" :style="{ color: selected.tender_change.dispute_done ? '' : 'var(--bad)' }" data-testid="order-change-dispute">
                  {{ selected.tender_change.dispute_done ? t('zl.f.dispute_done') : t('zl.f.dispute_open') }}
                  <router-link v-if="!selected.tender_change.dispute_done && can('cash')" to="/merchant/cash">{{ t('zl.f.go_cash') }}</router-link></div>
                <div v-if="changeNote" class="small detail-cash" data-testid="order-change-note">{{ changeNote }}</div>
                <div v-if="creditPending(selected)" class="small credit-pending" data-testid="detail-credit-pending">{{ t('bf.pending', { s: money(selected.credit_wanted ?? 0, selected.currency) }) }}</div>
              </div>
            </section>
          </div>

          <div class="detail-messages stack">
            <div v-if="selected.refunds?.length || selected.refund_open" class="stack refunds" data-testid="refunds">
              <div v-for="r in selected.refunds" :key="r.id" class="small">{{ r.method === 'platform' ? t('po.o.deduct_row', { s: money(r.amount, selected.currency), r: r.reason, at: whenText(r.at, selected.timezone) })
                : t('vd.r.row', { s: money(r.amount, selected.currency), m: r.method, r: r.reason, at: whenText(r.at, selected.timezone) }) }}
                <span class="muted"> · {{ r.lines.map(l => `${l.name} ×${l.qty}`).join('、') }}</span>
                <span v-if="r.to_credit" class="tag" data-testid="refund-to-credit-tag">{{ t('co.credit_line') }} {{ money(r.to_credit, selected.currency) }}</span></div>
              <div v-if="refundDone" class="banner ok small">{{ refundDone }}</div>
              <button data-help="ord-refund" v-if="selected.refund_open" class="btn small" style="align-self:flex-start" data-testid="refund-btn" @click="refundDone = ''; refunding = true">{{ t('vd.r.btn') }}</button>
            </div>
            <div v-if="selected.overpaid_owed || selected.overpaid_refunds?.length || overpaidDone" class="stack refunds" data-testid="overpaid">
              <div v-if="selected.overpaid_owed" class="banner warn stack" data-testid="overpaid-owed">
                <div><b>{{ overpaidHead(selected) }}</b></div>
                <div class="small">{{ t(closedOrder(selected) ? 'op.detail_closed' : 'op.detail', { r: money((selected.overpaid ?? 0) + prepaidCost(selected), selected.currency),
                  t: money(prepaidCost(selected), selected.currency), b: money(selected.overpaid_back ?? 0, selected.currency) }) }}</div>
                <div v-if="payerOf(selected)" class="small" data-testid="overpaid-friend"><b>{{ t('df.r.hint', { n: payerOf(selected) }) }}</b></div>
                <div class="small">{{ t(selected.overpaid_open ? 'op.how' : 'op.wait', { m: howPaid(selected) }) }}</div>
                <div v-if="selected.overpaid_open"><button class="btn primary small" data-testid="overpaid-btn" @click="overpaidDone = ''; overpaying = true">
                  {{ !can('order.aftersale') ? '🔒 ' : '' }}{{ payerOf(selected) ? t('df.r.gave', { n: payerOf(selected) }) : t('op.btn') }}</button></div>
              </div>
              <div v-for="r in selected.overpaid_refunds" :key="r.id" class="small" data-testid="overpaid-row">
                {{ t('op.row', { s: money(r.amount, selected.currency), m: methodText(r.pay_type, r.method), at: whenText(r.at, selected.timezone) }) }}<template v-if="r.by"> · {{ r.by }}</template><template v-if="r.note"> · {{ r.note }}</template></div>
              <div v-if="overpaidDone" class="banner ok small">{{ overpaidDone }}</div>
            </div>
            <div v-if="selected.courier_over_owed || selected.courier_over_refunds?.length || courierBackDone" class="stack refunds" data-testid="courier-over">
              <div v-if="selected.courier_over_owed" class="banner warn stack" data-testid="courier-over-owed">
                <div><b>{{ t('op.c.owed', { s: money(selected.courier_over_owed, selected.currency) }) }}</b></div>
                <div class="small">{{ t('op.c.detail', { c: selected.courier_over_by || t('op.c.courier'), r: money(selected.courier_over_cash ?? 0, selected.currency),
                  t: money((selected.courier_over_cash ?? 0) - (selected.courier_over ?? 0), selected.currency), b: money(selected.courier_over_back ?? 0, selected.currency) }) }}</div>
                <div class="small">{{ t(selected.courier_over_open ? 'op.c.how' : 'op.c.wait') }}</div>
                <div v-if="selected.courier_over_open"><button class="btn primary small" data-testid="courier-over-btn" @click="courierBackDone = ''; courierBacking = true">
                  {{ !can('order.aftersale') ? '🔒 ' : '' }}{{ t('op.c.btn') }}</button></div>
              </div>
              <div v-for="r in selected.courier_over_refunds ?? []" :key="r.id" class="small" data-testid="courier-over-row">
                {{ t('op.c.row', { s: money(r.amount, selected.currency), at: whenText(r.at, selected.timezone) }) }}<template v-if="r.by"> · {{ r.by }}</template><template v-if="r.note"> · {{ r.note }}</template></div>
              <div v-if="courierBackDone" class="banner ok small">{{ courierBackDone }}</div>
            </div>
            <div v-if="spentNote" class="banner ok small">{{ spentNote }}</div>
            <div v-if="selected.cash" class="row between"><span class="muted">{{ t('collected') }}</span>
              <span>{{ money(selected.cash.amount_collected, selected.currency) }} · <span class="tag">{{ t('c.' + selected.cash.reconcile_status) }}</span></span></div>
            <OrderFee v-if="can('bills')" :order-id="selected.id" :version="selected.version" />
          </div>
        </div>
        <!-- buttons only: what cannot be done yet is grey with why beside it, the next step last (problem 1) -->
        <div v-if="quickNote" class="detail-quick-note" role="status" data-testid="quick-note">{{ quickNote }}</div>
        <footer class="detail-footer">
          <details v-if="detailOptions" ref="detailActions" class="detail-more">
            <summary class="btn small" data-testid="detail-more" :data-help="canCancel(selected) && can('order.cancel') ? 'ord-cancel ord-more' : 'ord-more'">
              <MxIcon name="dots" :size="15" /><span class="detail-more-text">{{ t('ol.more') }}</span>
            </summary>
            <div class="detail-action-list" data-testid="detail-actions" @click="closeDetailActions(true)">
              <!-- a table's bill: what is done at the table, each opening the dine-in desk there -->
              <template v-if="can('table.use')">
                <router-link v-for="s in tableSteps(selected)" :key="s" class="btn link small" :data-help="TABLE_STEP[s].help" :data-testid="'table-' + s" :to="stepTo(selected, s)">{{ t(TABLE_STEP[s].text) }}</router-link>
              </template>
              <button v-if="canAdjust(selected)" type="button" class="btn link small" data-help="ord-adjust" data-testid="adj-edit" @click="adjustOrder(selected)">{{ t('oq.amount') }}</button>
              <button v-if="canChangeWay(selected)" type="button" class="btn link small" data-testid="order-change-edit" @click="changeNote = ''; changeWay = true">{{ t('zl.s.btn') }}</button>
              <!-- while something is left to pay (docs/ORDER_ACTIONS_DESIGN.md §1) -->
              <button v-if="canSpendCredit(selected)" type="button" class="btn link small" data-testid="credit-spend-btn" @click="spending = true">{{
                (selected.credit_paid ?? 0) > 0 ? t('bf.d.more', { s: money(selected.totals.total - (selected.credit_paid ?? 0), selected.currency) }) : t('sc.s.btn') }}</button>
              <button v-if="canSwapRider(selected) && can('order.handle')" type="button" class="btn link small" data-help="ord-swap" :disabled="quickBusy" data-testid="quick-rider" @click="changeRider(selected)">{{ t('oq.rider') }}</button>
              <button v-if="finishStep(selected) && can('order.handle')" type="button" class="btn link small" data-help="ord-finish" :disabled="quickBusy" data-testid="quick-finish" @click="finishOrder(selected)">{{ t('oq.finish') }}</button>
              <router-link data-help="ord-addon" v-if="canAdd(selected) && selected.addon?.open && featureOn('delivery_orders')" class="btn link small" data-testid="addon-new" :to="{ path: '/merchant/order/delivery', query: { append: selected.id } }"
                :title="t(selected.addon.repack ? 'ao.repack' : selected.platform?.pickup === 'rider' ? 'po.o.until_rider' : selected.service_type === 'pickup' ? 'ao.until_pickup' : 'ao.until_delivery')">{{ t('ao.btn') }}</router-link>
              <span v-if="notPackedYet(selected)" class="detail-later" data-testid="assign-after-pack">{{ t('assign_rider') }}<small>{{ t(featureOn('kitchen') ? 'dsp.after_pack' : 'gj.k.after_made') }}</small></span>
              <span v-if="courierFirst(selected)" class="detail-later" data-testid="assign-courier-first">{{ t('assign_rider') }}<small>{{ t('dsp.cr.not_pick') }}</small></span>
              <button v-if="canAssign(selected)" type="button" class="btn link small" data-help="ord-rider" data-testid="assign-rider" @click="assigning = selected.id">{{ t(selected.delivery ? 'oq.rider' : 'assign_rider') }}</button>
              <button v-if="canSwapRider(selected) && can('order.handle')" type="button" class="btn link small" data-help="ord-to-counter" :disabled="quickBusy" data-testid="to-counter" @click="backToCounter(selected)">{{ t('oq.to_counter') }}</button>
              <button v-if="canUnpack(selected) && can('order.handle')" type="button" class="btn link small" data-help="ord-to-pack" :disabled="quickBusy" data-testid="to-pack" @click="backToPacking(selected)">{{ t('oq.to_pack') }}</button>
              <button v-if="canCook(selected) && can('order.handle') && featureOn('kitchen')" type="button" class="btn link small" data-help="ord-to-cook" :disabled="quickBusy" data-testid="to-cook" @click="backToKitchen(selected)">{{ t('oq.to_cook') }}</button>
              <button v-if="canUnassign(selected)" class="btn link small" data-testid="order-unassign" @click="unassign(selected)">{{ t('dsp.unassign') }}</button>
              <button v-if="can('order.view')" type="button" class="btn link small" data-help="ord-log" data-testid="order-log-btn" @click="logFor = selected.id">{{ t('oe.l.order') }}</button>
              <button data-help="ord-pay" v-if="canRecordPay(selected)" type="button" class="btn link small" data-testid="pay-record" @click="recordPay(selected)">{{ t('ck.record_pay') }}</button>
              <button data-help="ord-cancel-go" v-if="canCancel(selected) && can('order.cancel')" type="button" class="btn link small detail-cancel" data-testid="cancel-order" @click="withReason(selected, 'cancel')">{{ t(selected.platform ? 'po.o.cancel' : 'cancel_order') }}</button>
              <button data-help="ord-cancel-go" v-else-if="canCancel(selected)" type="button" class="btn link small detail-cancel" :title="t('rp.need')" data-testid="cancel-locked" @click="cancelApproved(selected)">🔒 {{ t(selected.platform ? 'po.o.cancel' : 'cancel_order') }} · {{ t('ap.ask') }}</button>
              <button v-if="canCancelTable(selected) && can('order.cancel', 'table.use')" type="button" class="btn link small detail-cancel" data-help="ord-table-cancel" :disabled="quickBusy" :title="callOffNeeds(selected, can) ? t('rp.need') : undefined"
                data-testid="table-cancel" @click="cancelTable(selected)"><template v-if="callOffNeeds(selected, can)">🔒 </template>{{ t('oq.t.cancel') }}<template v-if="callOffNeeds(selected, can)"> · {{ t('ap.ask') }}</template></button>
              <button v-if="selected.deleted_at && can('order.cancel')" type="button" class="btn link small" data-help="ord-restore" :disabled="quickBusy" data-testid="quick-restore" @click="restoreOrder(selected)">{{ t('oq.restore') }}</button>
              <button v-else-if="deleteStep(selected) && can('order.cancel', 'order.handle')" type="button" class="btn link small detail-cancel" data-help="ord-delete" :disabled="quickBusy" data-testid="quick-delete" @click="deleteOrder(selected)">{{ t('oq.delete') }}</button>
            </div>
          </details>
          <span v-if="!detailSteps" class="detail-fulfillment muted">{{ t('p.' + selected.packing_status) }} · {{ whereText(selected) }}</span>
          <div class="detail-footer-actions">
            <!-- dishes, the check-out and moving are at the table -->
            <router-link v-if="dineIn(selected) && selected.acceptance_status === 'accepted' && selected.fulfillment_status !== 'dined' && can('table.use')"
              class="btn primary small" data-testid="to-table" :to="toTable(selected)">{{ t('ot.to_table') }}</router-link>
            <template v-if="selected.acceptance_status === 'pending' && !awaitingFriend(selected) && can('order.handle')">
              <button data-help="ord-reject" class="btn danger small" @click="withReason(selected, 'reject')">{{ t('reject') }}</button>
              <!-- a friend's transfer is looked at first, which accepts it at once (PayAskDesk) -->
              <button v-if="!toCheck(selected) || selected.pay_ask?.timing === 'later'" class="btn primary small" data-help="ord-accept" data-testid="order-accept" @click="act(selected, 'accept')">{{ t('accept') }}</button>
            </template>
            <template v-else-if="selected.acceptance_status === 'accepted'">
              <button v-if="madeHere(selected)" class="btn primary small" data-help="ord-made" data-testid="order-made" :disabled="quickBusy" @click="made(selected)">{{ t('gj.k.made') }}</button>
              <button v-if="canCallCourier(selected)" class="btn small" :class="{ primary: !featureOn('own_riders') && !madeHere(selected) }" data-help="ord-courier-call"
                data-testid="order-courier-call" @click="calling = selected.id">{{ t('dsp.cr.call') }}</button>
              <button v-if="selected.fulfillment_status === 'awaiting_handoff' && selected.delivery" class="btn primary small" data-help="ord-verify" data-testid="handoff-rider" @click="handRider(selected)">{{ t(verifies(selected) ? 'vf.for_rider' : 'handoff_rider') }}</button>
              <span v-if="selected.fulfillment_status === 'awaiting_pickup' && selected.platform?.pickup === 'rider' && riderNow(selected)" class="small hand-to"
                data-testid="hand-to">{{ t('oa.p.o.hand_to', { name: riderNow(selected) }) }}<template v-if="riderWasName(selected)"> · <b style="color:var(--bad)"
                  data-testid="hand-not">{{ t('oa.p.o.swap_note', { was: riderWasName(selected) }) }}</b></template></span>
              <button v-if="selected.fulfillment_status === 'awaiting_pickup'" class="btn primary small" data-testid="handoff-pickup" @click="act(selected, 'handoff')">{{ t(selected.platform?.pickup === 'rider' ? 'po.o.rider_took' : 'handoff_customer') }}</button>
            </template>
          </div>
        </footer>
      </section>
    </div>
    <div v-if="sheetOpen" ref="sheetLayer" class="order-sheet-layer" @keydown.tab="keepFocus">
      <AdjustSheet v-if="adjFor" :currency="adjFor.currency" :reasons="payOpts?.reasons" :initial="adjInitial(adjFor)" :preview="adjPreview"
        :only-down="adjFor.adjust_departed || adjFor.payment_status === 'paid'"
        @close="adjFor = null" @apply="saveAdjust" />
      <div v-if="payFor" class="drawer-mask" style="position:fixed;inset:0;background:rgba(0,0,0,.35);z-index:40" @click="payFor = null"></div>
      <div v-if="payFor" class="card stack paybox" data-testid="pay-dialog">
        <h2 style="margin:0;font-size:17px">{{ t('ck.record_pay') }} · {{ payFor.public_no }}</h2>
        <PayPicker v-model="payPick" :options="payOpts" />
        <div class="row" style="justify-content:flex-end;gap:8px">
          <button class="btn" @click="payFor = null">{{ t('ck.cancel') }}</button>
          <button class="btn primary" :disabled="payPick.type === 'online' && !payPick.channel_id" data-testid="pay-save" @click="savePay">{{ t('ck.save') }}</button>
        </div>
      </div>
      <VoidSheet v-if="voiding && selected" :item="voiding" :branch-id="bid" :currency="selected.currency" @done="voided" @close="voiding = null" />
      <CreditSpend v-if="spending && selected" :order="selected" @done="spent" @close="spending = false" />
      <ChangeWaySheet v-if="changeWay && selected" :order="selected" @done="changeWaySaved" @close="changeWay = false" />
      <RefundSheet v-if="refunding && selected" :order="selected" :branch-id="bid" @done="refunded" @close="refunding = false" />
      <OverpaidSheet v-if="overpaying && selected" :order-id="selected.id" :public-no="selected.public_no" :owed="selected.overpaid_owed ?? 0" :currency="selected.currency"
        :pay-type="selected.pay_type ?? ''" :method="selected.pay_method || selected.pay_type || ''" :branch-id="bid" :payer="payerOf(selected)" @done="overpaidBack" @close="overpaying = false" />
      <CourierHandSheet v-if="courierSheet === 'hand' && selected?.courier" :key="'ch' + selected.courier.id" :order="selected" :job="selected.courier"
        @close="courierSheet = ''" @done="courierSaid" @refresh="refreshNow()" @edit="courierSheet = 'edit'" />
      <DispatchCourier v-if="callingFor" :key="'cc' + callingFor.id" :orders="[callingFor]" :currency="callingFor.currency" :names="bar?.courier_names ?? []"
        @close="calling = 0" @done="courierCalled" @refresh="refreshNow()" />
      <DispatchCourier v-if="courierSheet === 'edit' && selected?.courier" :key="'ce' + selected.courier.id" :orders="[selected]" :job="selected.courier"
        :currency="selected.currency" @close="courierSheet = ''" @done="courierSaid" @refresh="refreshNow()" />
      <CourierHandSheet v-if="listCourierOrder && listCourier?.w === 'hand'" :key="'lh' + listCourierOrder.courier!.id" :order="listCourierOrder" :job="listCourierOrder.courier!"
        @close="listCourier = null" @done="listCourierSaid" @refresh="refreshNow()" @edit="listCourier = { id: listCourierOrder.id, w: 'edit' }" />
      <DispatchCourier v-if="listCourierOrder && listCourier?.w === 'edit'" :key="'le' + listCourierOrder.courier!.id" :orders="[listCourierOrder]" :job="listCourierOrder.courier!"
        :currency="listCourierOrder.currency" @close="listCourier = null" @done="listCourierSaid" @refresh="refreshNow()" />
      <CourierFailSheet v-if="courierSheet === 'fail' && courierFailing" :key="'cf' + courierFailing.job.id" :order="courierFailing.o" :job="courierFailing.job"
        :gone="selected?.courier?.id !== courierFailing.job.id" @close="courierSheet = ''" @done="courierSaid" />
      <OverpaidSheet v-if="courierBacking && selected" to="courier" :order-id="selected.id" :public-no="selected.public_no" :owed="selected.courier_over_owed ?? 0"
        :currency="selected.currency" pay-type="cash" method="cash" :branch-id="bid" @done="courierBack" @close="courierBacking = false" />
      <div v-if="voidDone" class="vdone-mask" @click.self="voidDone = null">
        <div class="card stack vdone" data-testid="void-done">
          <h3 style="margin:0">{{ t('vd.done') }} · {{ voidDone.v.name }} ×{{ voidDone.v.qty }}</h3>
          <div class="small muted">{{ t('vd.done_hint') }}</div>
          <textarea v-model="voidDone.text" rows="5" data-testid="void-message"></textarea>
          <div class="row" style="justify-content:flex-end;gap:8px">
            <a v-if="voidDone.v.wasted" class="btn" :href="`/ticket/${voidDone.order.id}?void=${voidDone.v.id}`" target="_blank" rel="noopener">{{ t('vd.print') }}</a>
            <button class="btn" @click="copyVoid">{{ voidDone.copied ? t('vd.copied') : t('vd.copy') }}</button>
            <button class="btn primary" data-testid="void-done-ok" @click="voidDone = null">{{ t('vd.close') }}</button></div>
        </div>
      </div>
      <DispatchBack v-if="finishFor" :key="'fo' + finishFor.id" :branch-id="bid" :rider-id="finishFor.riderId" :name="finishFor.name" :orders="finishFor.orders"
        :changes="finishFor.board.change ?? {}" :before="finishFor.before" :float="finishFor.float" :float-back="finishFor.floatBack" :currency="finishFor.currency"
        @close="finishing = null" @changed="finishChanged" @done="finished" />
      <TroubleDesk v-if="reporting" :key="'td' + reporting.id" :branch-id="bid" :rider-id="reporting.id" :name="reporting.name" @close="reporting = null" @done="reported" />
      <SwapSheet v-if="swapping && selected" :key="'sw' + swapping" :branch-id="bid" :rider-id="swapping" :currency="selected.currency" :timezone="selected.timezone" :now="now"
        @close="swapping = 0" @done="swapped" />
      <HandoffCheckSheet v-if="hc.sheet.value" :sheet="hc.sheet.value" @go="hc.go" @close="hc.close" />
      <FailCloseSheet v-if="closing" :key="'fc' + closing.id" :order="closing" @done="closeDone" @close="closing = null" />
      <OrderLogSheet v-if="selected && logFor === selected.id" :order="selected" @close="logFor = 0" />
      <CustomerBalanceSheet v-if="selected && balFor === selected.id && custBal?.order === selected.id" :bid="bid" :balance="custBal.b" :currency="selected.currency"
        :timezone="selected.timezone" @close="balFor = 0" />
      <RiderPickSheet v-if="assignFor" :title="t(assignFor.delivery ? 'oq.rider' : 'assign_rider')" :no="assignFor.public_no" :sub="contactName(assignFor)"
        :riders="riders" :current="assignFor.delivery?.rider_id ?? 0" :state="riderState" :missing="ridersMissing" @pick="id => assignFor && assign(assignFor, id)" @close="assigning = 0" @retry="loadRiders" />
      <ReasonSheet v-if="reasonAsk" :key="reasonAsk.kind + reasonAsk.no" :title="reasonAsk.title" :no="reasonAsk.no" :sub="reasonAsk.sub" :label="reasonAsk.label"
        :note="reasonAsk.note" :picks="reasonAsk.picks" :required="reasonAsk.required" :seen="reasonAsk.seen" :go-text="reasonAsk.goText" :tone="reasonAsk.tone"
        @done="reasonGiven" @close="reasonAsk = null" />
      <ApproveDialog v-if="approving" :branch-id="bid" :perm="approving.perm" :what="approving.what" @approved="approved" @close="approving = null" />
      <CustomerCard v-if="cardAt && selected && cardAt.order === selected.id" :bid="bid" :cid="0" from="order" :ref-id="selected.id"
        :name="contactName(selected)" :at="cardAt" @close="cardAt = null"
        @moments="(ours: boolean, card: CustomerCardData) => { cardAt = null; cardMoments = { order: selected!.id, ours, card } }" />
      <CustomerMoments v-if="cardMoments && selected && cardMoments.order === selected.id" :bid="bid" :cid="cardMoments.card.customer_id" from="order"
        :ref-id="selected.id" :card="cardMoments.card" :ours="cardMoments.ours" @close="cardMoments = null" />
      <OrderEditPanel v-if="editing" :key="'oe' + editing.o.id + '.' + editing.o.version" :order="editing.o" :focus="editing.focus" :tab="editing.tab"
        :only="editing.only" :off="editing.off" :can-log="can('order.view')" @close="editing = null" @saved="edited" />
    </div>
  </div>
</template>

<style scoped>
.orders-page { max-width: none; }
.oe-acts { gap: 8px; align-items: flex-start; }
.oldaddr { margin-top: 4px; color: #6b7280; }
.oldaddr.marked { color: inherit; background: #fff1f0; border: 1px solid #f5c2bd; border-radius: 8px; padding: 6px 8px; }
.onfind { display: flex; flex-direction: column; gap: 6px; margin-block-end: 12px; }
.onhits { display: flex; flex-wrap: wrap; gap: 6px; }
.onhit { display: flex; flex-direction: column; align-items: flex-start; gap: 2px; text-align: start; padding: 8px 10px; border: 1px solid var(--line); border-radius: 10px; background: var(--card, #fff); cursor: pointer; font-variant-numeric: tabular-nums; }
.onhit.sel { border-color: var(--brand); }
.order-sort { margin: 0; }
.oseq { font-size: 1.2em; font-weight: 800; margin-inline-end: 8px; }
.oseq.gone { text-decoration: line-through; opacity: .55; }
.orders-head, .orders-toolbar { display: flex; flex-wrap: wrap; align-items: center; gap: 10px 16px; margin-block-end: 12px; }
.orders-head { justify-content: space-between; }
.orders-head h1 { margin: 0; font-size: 23px; line-height: 1.3; }
.orders-actions .check { margin: 0; }
.order-date-filter label { color: var(--muted); font-size: 12px; }
.orders-toolbar { padding: 9px 11px; border: 1px solid var(--line); border-radius: 9px; background: var(--card); }
.order-date-filter { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
.order-date-filter label { display: inline-flex; align-items: center; gap: 5px; white-space: nowrap; }
.order-date-filter input, .order-search { border: 1px solid var(--line); border-radius: 6px; background: var(--card);
  color: var(--ink); padding: 5px 8px; min-height: 32px; font: inherit; font-size: 13px; }
.order-search { flex: 0 1 380px; min-width: 0; margin-inline-start: auto; }
.ord-brands { margin: 0; }
.ottabs { display: flex; flex-wrap: wrap; gap: 6px; }
.ottabs button { border: 1px solid var(--line); background: var(--card); border-radius: 999px; padding: 4px 12px; font: inherit; font-size: 13px; font-weight: 600; cursor: pointer; }
.ottabs button.on { border-color: var(--brand); color: var(--brand); }
.ottabs .orb-only { display: inline-flex; align-items: center; gap: 6px; border: 1.5px solid #2f6fbf; background: #eef4fc; color: #1d4f8f; padding: 2px 6px 2px 10px; font-weight: 700; }
.orb-only .x { width: 18px; height: 18px; border-radius: 50%; background: #fff; display: grid; place-items: center; line-height: 1; }
.ottag { color: #fff; border: 0; }
.wsdot { display: inline-block; width: 9px; height: 9px; border-radius: 3px; margin-right: 5px; }
.paybox { position: fixed; left: 50%; top: 16vh; transform: translateX(-50%); width: min(440px, calc(100vw - 32px)); z-index: 41; }
.vdone-mask { position: fixed; inset: 0; background: rgba(0,0,0,.35); z-index: 30; display: flex; align-items: center; justify-content: center; padding: 16px; }
.vdone { width: min(440px, 100%); }
.vdone textarea { width: 100%; font: inherit; }
.list { display: flex; flex-direction: column; gap: 9px; min-width: 0; }
.orders-register { --register-width: 1020px; --register-row: 44px; --register-paper: #fff; --register-stripe: #f7f6f4;
  display: flex; flex-direction: column; overflow-x: auto; min-height: 44vh; border: 1px solid var(--line); border-radius: 9px; background: var(--register-paper); }
.orders-register:focus-visible { outline: 2px solid var(--brand); outline-offset: 2px; }
.orders-table { width: 100%; min-width: var(--register-width); border-spacing: 0; font-size: 13px; }
.orders-table thead { background: #4a3634; color: #fff7ee; }
.orders-table th, .orders-table td { padding: 9px 11px; text-align: start; vertical-align: top; }
.orders-table thead th { font-size: 12px; font-weight: 650; white-space: nowrap; }
.orders-table :is(tbody th, td) { border-block-end: 1px solid var(--line); }
.ord { cursor: pointer; background: var(--register-paper); }
.ord:nth-child(even) { background: var(--register-stripe); }
.ord.wait { background: #fffaeb; }
.ord.waits, .ord.waits:nth-child(even) { background: #f6f4f1; }
.ord.waits > :is(td, th) { color: #8d837b; }
.ord.waits .order-id > b { color: #8d837b; }
.ord:hover { background: #fcf1e4; }
.ord.sel { background: #f8e7db; }
.ord.pend > :first-child, .ord.sel > :first-child { box-shadow: inset 3px 0 0 var(--brand); }
.ord.pend:dir(rtl) > :first-child, .ord.sel:dir(rtl) > :first-child { box-shadow: inset -3px 0 0 var(--brand); }
.order-id { min-width: 132px; font-weight: 400; }
.order-id > b { display: block; color: var(--brand); overflow-wrap: anywhere; }
.order-time { min-width: 96px; font-variant-numeric: tabular-nums; }
.order-time time { display: block; white-space: nowrap; }
.order-time :is(.order-clock, .order-date) { display: block; }
.order-person { min-width: 92px; overflow-wrap: anywhere; }
.order-address { min-width: 166px; overflow-wrap: anywhere; }
.order-zone { margin-block-end: 3px; }
.order-address :deep(.addr-text) { display: block; }
.order-total { min-width: 124px; }
.order-total-line { display: flex; align-items: center; flex-wrap: wrap; gap: 4px 6px; }
.order-amount { white-space: nowrap; font-variant-numeric: tabular-nums; }
.order-total .order-subtext { margin-block-start: 3px; }
.order-state { width: 220px; min-width: 150px; }
.order-tags { display: flex; align-items: center; flex-wrap: wrap; gap: 4px; }
.order-id .order-tags { margin-block-start: 4px; }
.order-seqday { display: block; color: var(--muted); font-size: 11.5px; font-variant-numeric: tabular-nums; }
.order-verify { display: block; color: #8a5a00; font-size: 11.5px; font-weight: 700; }
.tag.wait { background: #fdeec8; color: #8a5a00; }
.tag.friend { background: #ece1fb; color: #5b2f8f; }
.order-subtext { display: block; color: var(--muted); font-size: 11.5px; }
.order-pending-addon { display: block; color: #8a5a12; margin-block-start: 4px; }
.order-details { white-space: nowrap; }
/* their customer wrote and nobody read it (docs/ORDER_UNREAD_DESIGN.md): the red of the unread numbers on 客户消息 */
.order-msg { display: inline-flex; align-items: center; gap: 4px; margin-block-start: 4px; padding-block: 2px; padding-inline: 7px 8px; border-radius: 999px;
  background: #e5352b; color: #fff; font-size: 12px; font-weight: 700; line-height: 16px; text-decoration: none; white-space: nowrap; }
.order-msg:hover { background: #c92a20; }
.order-msg:focus-visible { outline: 2px solid #e5352b; outline-offset: 2px; }
.detail-unread { display: inline-grid; place-items: center; min-width: 18px; height: 18px; padding: 0 5px; border-radius: 9px; background: #e5352b; color: #fff; font-size: 11px; line-height: 1; }
.detail-unread.dot { min-width: 9px; width: 9px; height: 9px; padding: 0; }
.order-ops { display: inline-flex; gap: 6px; align-items: center; }
/* the outside courier on the row (docs/COURIER_PICKUP_DESIGN.md §5.1, picture 04) */
.order-courier { min-width: 140px; max-width: 220px; }
.order-cr-h { display: flex; align-items: center; gap: 5px; }
.order-cr-rider { display: block; white-space: pre-line; overflow-wrap: anywhere; }
.order-cr-lnk { font-size: 12px; color: #2f5f8a; white-space: nowrap; }
.btn.order-cr-go { white-space: nowrap; background: #1f5a7e; border-color: #1f5a7e; color: #fff; }
.orders-table .orders-empty { padding: 16px 12px; color: var(--muted); }
.orders-grid-fill { --fill-first: var(--register-paper); --fill-second: var(--register-stripe);
  flex: 1 0 88px; min-width: var(--register-width); background:
    repeating-linear-gradient(to bottom, transparent 0 calc(var(--register-row) - 1px), var(--line) calc(var(--register-row) - 1px) var(--register-row)),
    repeating-linear-gradient(to bottom, var(--fill-first) 0 var(--register-row), var(--fill-second) var(--register-row) calc(2 * var(--register-row))); }
.orders-grid-fill.starts-shaded { --fill-first: var(--register-stripe); --fill-second: var(--register-paper); }
/* the order details (docs/mockups/order-detail-screens): three colours only, deep red for what to look at
   and act on, amber for what the customer wrote, green for done; the rest is grey */
.detail-mask { position: fixed; inset: 0; z-index: 51; display: grid; place-items: center; padding: 16px;
  overflow: hidden; overscroll-behavior: contain;
  background: rgba(31, 24, 20, .42); }
.detail { --detail-paper: #fffdf9; --detail-muted: #7a6c62; --detail-quiet: #f8f5f0; --detail-money: #fbf7f1; --detail-border: #ebe2d7;
  --detail-line: #f1ebe3; --detail-accent: #953c27; --detail-amber: #8a5a12; --detail-amber-bg: #fdf3dc; --detail-amber-line: #f0d9a6;
  --detail-ok: #24734a; --detail-ok-bg: #e4f3ea; --detail-warn: #a35c00; --detail-warn-bg: #fdeccb; --detail-divider: #d3c1ad;
  --detail-shadow: 0 1px 3px rgba(31, 24, 20, .07), 0 8px 22px rgba(31, 24, 20, .1);
  width: min(1040px, 100%); max-height: calc(100dvh - 32px); display: flex; flex-direction: column;
  padding: 0; background: var(--detail-paper); border-color: var(--detail-border); border-radius: 15px;
  box-shadow: 0 16px 48px rgba(31, 24, 20, .24); }
:where(.detail) :is(h2, h3, h4, dl, dd) { margin: 0; }
.detail h3 { font-size: 14.5px; font-weight: 800; line-height: 1.4; }
.detail-head { flex: none; padding: 16px 20px 13px; }
.detail-top { display: flex; align-items: center; gap: 12px; }
.detail-title { flex: 1; min-width: 0; display: flex; align-items: center; flex-wrap: wrap; gap: 6px 10px; }
.detail-title h2 { font-size: 22px; font-weight: 800; line-height: 1.2; letter-spacing: -.02em; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
.detail-title .oseq { font-size: 1em; font-weight: 900; margin-inline-end: 10px; }
.detail-meta { margin-block-start: 5px; display: flex; flex-wrap: wrap; align-items: center; gap: 3px 0; color: var(--detail-muted); font-size: 12.5px; }
.detail-meta > span { display: inline-flex; align-items: center; gap: 4px; }
.detail-meta > span + span::before { content: '·'; margin-inline: 8px; color: #c4b6aa; }
.detail-meta time { white-space: nowrap; font-variant-numeric: tabular-nums; }
.detail-no { display: inline-flex; gap: 2px 6px; font-size: inherit; }
.detail-no :deep(.onl-no) { color: var(--ink); font-weight: 600; }
.detail-reprint { margin-block-start: 4px; }
.detail-head-actions, .detail-footer-actions { display: flex; align-items: center; gap: 8px; }
.detail-head-actions .btn, .detail-footer .btn { min-height: 34px; border-radius: 8px; }
.detail-head-actions .btn { white-space: nowrap; gap: 6px; color: var(--ink); }
.detail-close { min-width: 34px; font-size: 21px; line-height: 1; }
.detail-scroll { min-height: 0; overflow: auto; overscroll-behavior: contain; overflow-wrap: anywhere; }

/* one line of steps: 接单 → 出餐 → 打包 → 配送 → 送达 */
.detail-steps { display: flex; align-items: flex-start; margin: 0; padding: 12px 20px; list-style: none;
  background: var(--detail-quiet); border-block: 1px solid var(--detail-border); }
.detail-step { flex: 1; min-width: 0; position: relative; display: grid; justify-items: center; text-align: center; }
.detail-step::before { content: ''; position: absolute; inset-block-start: 10px; inset-inline-end: 50%; width: 100%; height: 2px; background: #ddd3c8; }
.detail-step:first-child::before { display: none; }
.detail-step.done::before, .detail-step.wait::before, .detail-step.cur::before, .detail-step.bad::before { background: var(--detail-accent); }
.detail-step-dot { position: relative; z-index: 1; width: 22px; height: 22px; border-radius: 50%; border: 2px solid #d4c8bb; background: var(--detail-paper);
  display: grid; place-items: center; color: #fff; }
.detail-step.done .detail-step-dot { background: var(--detail-accent); border-color: var(--detail-accent); }
.detail-step-dot svg { stroke-width: 3; }
.detail-step.cur .detail-step-dot, .detail-step.bad .detail-step-dot { border-color: var(--detail-accent); box-shadow: 0 0 0 4px rgba(149, 60, 39, .14); }
.detail-step.cur .detail-step-dot::after, .detail-step.bad .detail-step-dot::after { content: ''; width: 8px; height: 8px; border-radius: 50%; background: var(--detail-accent); }
.detail-step.wait .detail-step-dot { border-color: #d08a1d; box-shadow: 0 0 0 4px #fdeec8; }
.detail-step-label { margin-block-start: 5px; font-size: 13px; font-weight: 650; color: #a3958a; white-space: nowrap; }
.detail-step.done .detail-step-label { color: var(--ink); }
.detail-step.cur .detail-step-label, .detail-step.bad .detail-step-label { color: var(--detail-accent); font-weight: 800; }
.detail-step.wait .detail-step-label { color: #8a5a00; font-weight: 800; }
.detail-step-sub { max-width: 100%; font-size: 11.5px; color: var(--detail-muted); font-variant-numeric: tabular-nums; overflow-wrap: normal; }
.detail-step.cur .detail-step-sub, .detail-step.bad .detail-step-sub { color: var(--detail-accent); font-weight: 650; }
.detail-step.wait .detail-step-sub { color: #8a5a00; font-weight: 650; }
a.detail-step-sub { color: inherit; text-decoration: none; }
a.detail-step-sub:hover { text-decoration: underline; }
.detail-rider-row { display: flex; align-items: center; flex-wrap: wrap; gap: 6px 10px; padding: 9px 20px; border-block-end: 1px solid var(--detail-border); font-size: 13px; }
.detail-sees { margin: 8px 0 0; }
.detail-rider-row.wait { background: #fffaeb; }
.detail-rider-icon { width: 28px; height: 28px; border-radius: 50%; background: #e8ded2; display: grid; place-items: center; color: #5b4636; }
.detail-rider-row b { font-size: 14px; }
.detail-rider-links { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 14px; margin-inline-start: auto; }
.detail-link { display: inline-flex; align-items: center; gap: 4px; color: var(--detail-accent); font-size: 12.5px; font-weight: 700; text-decoration: none; white-space: nowrap; }
.detail-link:hover { text-decoration: underline; }
.detail-link.quiet { color: #5b4e45; }
.detail-messages { padding: 10px 20px 0; }
.detail-messages:empty { display: none; }

/* who and where: two cards, 改资料 and 改动记录 beside the title, the notes in amber under them;
   a line under them, 70% of the window and centred, so what was ordered and what it costs stand apart (brian 2026-12-20) */
.detail-info { position: relative; padding: 14px 20px 18px; }
.detail-info::after { content: ''; position: absolute; inset-block-end: 0; inset-inline-start: 15%; width: 70%; height: 1px; background: var(--detail-divider); }
.detail-section-head { display: flex; align-items: center; flex-wrap: wrap; gap: 6px 10px; min-height: 28px; margin-block-end: 8px; }
.detail-info-head h3 { margin-inline-end: auto; }
/* each card's 修改 or 改动记录 in its corner, and how often it changed (docs/ORDER_EDIT_POPUP_DESIGN.md §2.1) */
.detail-corner { margin-inline-start: auto; min-height: 26px; padding: 0 9px; gap: 4px; font-size: 12.5px; font-weight: 650; color: #4a3a2f; border-radius: 7px; }
.detail .detail-corner svg { color: inherit; }
.detail-corner.note { align-self: center; background: #fffaf0; border-color: var(--detail-amber-line); color: var(--detail-amber); }
.detail-changed { flex: none; padding: 0 7px; border: 1px solid #efd27a; border-radius: 10px; background: #fff8db; color: #92400e;
  font: inherit; font-size: 11.5px; font-weight: 750; line-height: 19px; white-space: nowrap; cursor: pointer; }
.detail-notes .detail-changed { align-self: center; }
.detail-cards { display: grid; grid-template-columns: minmax(0, 1.25fr) minmax(0, 1fr); gap: 10px; }
.detail-cards > :only-child { grid-column: 1 / -1; }
.detail-courier { grid-column: 1 / -1; }
.detail-card { display: grid; gap: 3px; align-content: start; padding: 10px 12px; border: 1px solid var(--detail-border); border-radius: 10px; background: #fff; }
.detail-card-head { display: flex; align-items: center; flex-wrap: wrap; gap: 6px; margin-block-end: 2px; color: var(--detail-muted); font-size: 12px; font-weight: 650; }
.detail-card-head h4 { font-size: inherit; font-weight: inherit; }
.detail-card-head svg { color: #a08e80; }
.detail-card-head .order-zone { margin: 0 0 0 2px; }
.detail-card-main { font-size: 15px; font-weight: 700; line-height: 1.35; }
.detail-contact-name { display: flex; flex-wrap: wrap; align-items: baseline; gap: 2px 10px; }
.detail-contact-name a { color: var(--ink); font-variant-numeric: tabular-nums; }
.detail-contact-meta { display: flex; flex-wrap: wrap; gap: 2px 10px; }
.detail-links { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 10px; margin-block-start: 4px; }
.detail-notes { display: grid; gap: 3px; margin-block-start: 10px; padding: 8px 12px; border: 1px solid var(--detail-amber-line); border-radius: 10px;
  background: var(--detail-amber-bg); font-size: 13px; }
.detail-notes div { display: flex; gap: 10px; }
.detail-notes div dd { flex: 1; min-width: 0; }
.detail-notes dt { flex: none; min-width: 58px; color: var(--detail-amber); font-weight: 700; }
.detail-notes dd { color: #3e2c13; white-space: pre-wrap; }
/* nothing written yet: a quiet line with its 修改 (brian 2026-12-21) */
.detail-notes.empty { border-color: var(--detail-border); background: #fff; }
.detail-notes.empty dt { color: #7a6c62; }
.detail-notes [data-empty] dd { color: #a89a8e; }
.detail-notes [data-empty] .detail-corner.note { background: #fff; border-color: var(--detail-border); color: #4a3a2f; }

/* items as on a ticket: the count first, each choice on a row, 退货 quiet; the money on its own card */
.detail-grid { display: grid; grid-template-columns: minmax(0, 1fr) clamp(262px, 30%, 300px); gap: 20px; align-items: start; padding: 18px 20px; }
/* how many bags it was packed in, on the right of the dishes' head */
.detail-bags { display: inline-flex; align-items: center; gap: 5px; padding: 2px 10px; border: 1px solid var(--detail-border); border-radius: 999px;
  background: var(--detail-quiet); color: #4b3f37; font-size: 12.5px; font-weight: 600; white-space: nowrap; }
.detail-bags-at { position: relative; margin-inline-start: auto; }
.detail-bags.edit { font-family: inherit; line-height: inherit; cursor: pointer; }
.detail-bags.edit:hover, .detail-bags.edit[aria-expanded=true] { border-color: var(--detail-accent); color: var(--detail-accent); background: #fff; }
.detail-bags-pop { position: absolute; z-index: 3; inset-inline-end: 0; top: calc(100% + 6px); display: flex; align-items: center; gap: 8px; padding: 8px;
  border: 1px solid var(--detail-border); border-radius: 10px; background: #fff; box-shadow: 0 6px 22px rgba(31, 24, 20, .18); white-space: nowrap; }
.detail-bags-pop b { min-width: 26px; text-align: center; font-size: 16px; font-variant-numeric: tabular-nums; }
.detail-bags-pop .btn { flex: none; min-width: 34px; min-height: 34px; justify-content: center; white-space: nowrap; }
.detail-bags-pop .btn.primary { padding-inline: 14px; background: var(--detail-accent); border-color: var(--detail-accent); color: #fff8f2; }
.detail-count { color: var(--detail-muted); font-size: 12.5px; }
.detail-lines { border-block-start: 1px solid var(--detail-border); }
/* the items in a card of their own beside the money, both lifted a little off the page (brian 2026-12-20) */
.detail-items { padding: 12px 14px 4px; border: 1px solid var(--detail-border); border-radius: 12px; background: #fff; box-shadow: var(--detail-shadow); }
.detail-items .detail-line:last-child { border-block-end: 0; }
.detail-line { display: grid; grid-template-columns: 40px minmax(0, 1fr) auto 50px; gap: 0 10px; align-items: start; padding: 10px 0 10px 2px; border-block-end: 1px solid var(--detail-line); }
.detail-line-qty { font-size: 15px; font-weight: 800; line-height: 1.3; font-variant-numeric: tabular-nums; }
.detail-line-qty small { margin-inline-start: 1px; font-size: 12px; font-weight: 700; color: var(--detail-muted); }
.detail-line-main { min-width: 0; }
.detail-line-name { display: flex; flex-wrap: wrap; align-items: baseline; gap: 2px 8px; }
.detail-line-name b { font-size: 14.5px; font-weight: 750; }
/* the item's code before its name, as staff type it in 外卖下单 (brian 2026-12-20) */
.detail-line-code { flex: none; align-self: center; padding: 0 5px; border-radius: 4px; background: #f7e9e3; color: var(--detail-accent);
  font-size: 12px; font-weight: 750; line-height: 18px; font-variant-numeric: tabular-nums; }
.voidline .detail-line-code { background: #f1ebe3; color: #a3958a; }
.detail-line-opts { margin-block-start: 2px; }
.detail-line-state { display: inline-block; margin-block-start: 4px; padding: 0 5px; border-radius: 4px; background: #f1ebe3; color: #6b5d53; font-size: 11px; font-weight: 700; line-height: 17px; }
.detail-line-state.ready, .detail-line-state.served { background: var(--detail-ok-bg); color: var(--detail-ok); }
.detail-line-state.preparing { background: var(--detail-warn-bg); color: var(--detail-warn); }
.detail-line-price { text-align: end; white-space: nowrap; font-weight: 750; line-height: 1.4; font-variant-numeric: tabular-nums; }
.detail-line-act { text-align: end; }
.voidline .detail-line-name b, .voidline .detail-line-price { text-decoration: line-through; color: #a3958a; }
.voidline .detail-line-qty { color: #a3958a; }
.voidnote { margin-block-start: 4px; color: #b42318; }
.voidnote a { margin-inline-start: 6px; }
.voidbtn { min-height: 24px; padding: 0 8px; border: 1px solid var(--detail-border); border-radius: 6px; background: #fff; color: #6b5d53; font-size: 12px; font-weight: 600; white-space: nowrap; }
.detail-dropped { margin-block-start: 6px; }
.detail-items .detail-dropped:last-child { margin-block-end: 8px; }
.bhead { display: flex; flex-wrap: wrap; align-items: baseline; gap: 2px 8px; padding: 9px 0 5px; border-block-end: 1px solid var(--detail-line); font-size: 12.5px; color: var(--detail-muted); }
.bhead b { color: var(--ink); font-size: 13px; }
.bhead.add b { color: var(--detail-accent); }
.batch-print { margin-inline-start: auto; }
.detail-money { padding: 12px 14px; border: 1px solid var(--detail-border); border-radius: 12px; background: var(--detail-money); box-shadow: var(--detail-shadow); font-size: 13px; }
.detail-money .detail-section-head { margin-block-end: 6px; }
.detail-money :deep(.totals td) { padding: 3px 0; }
.detail-money :deep(.totals td:first-child) { color: #5b4e45; }
.detail-money :deep(.totals td:last-child) { white-space: nowrap; }
.detail-money :deep(.totals tr.disc td) { color: var(--detail-accent); }
.detail-money :deep(.totals tr.disc td:last-child) { font-weight: 650; }
.detail-money :deep(.totals .badge) { background: none; color: var(--detail-accent); border: 1px solid #e6c4b8; font-weight: 700; font-size: 10.5px; line-height: 15px; }
.detail-money :deep(.totals .plat td), .detail-money :deep(.totals .plat .badge) { color: #6d28d9; border-color: #d8c8f2; }
.detail-money :deep(.totals .sum td) { padding-top: 9px; border-color: var(--detail-border); font-size: 14px; font-weight: 800; color: var(--ink); }
.detail-money :deep(.totals .sum td:last-child) { color: var(--detail-accent); font-size: 26px; font-weight: 850; letter-spacing: -.02em; }
.detail-money .adjrow { margin-block-start: 6px; }
.adjrow span:last-child { color: var(--detail-amber); text-align: end; }
.credit-pending { color: #8a5a12; font-weight: 600; }
/* how it is paid, across the foot of the money card: the way on the left, paid or not under the amounts on the right */
.detail-pay { --pay-bg: var(--detail-quiet); --pay-line: var(--detail-border); --pay-ink: #6b5d53;
  display: grid; gap: 7px; margin: 10px -14px -12px; padding: 10px 14px; border-block-start: 1px solid var(--pay-line); border-radius: 0 0 11px 11px;
  background: var(--pay-bg); color: #4b3f37; font-size: 12.5px; }
.detail-pay.due { --pay-bg: #fef6e4; --pay-line: var(--detail-amber-line); --pay-ink: var(--detail-warn); }
.detail-pay.paid { --pay-bg: #eef8f2; --pay-line: #c9e6d5; --pay-ink: var(--detail-ok); }
.detail-pay-head { display: flex; align-items: center; gap: 9px; }
.detail-pay-icon { flex: none; width: 30px; height: 30px; border: 1px solid var(--pay-line); border-radius: 9px; background: #fff; color: var(--pay-ink); display: grid; place-items: center; }
.detail-pay-how { flex: 1; min-width: 0; color: var(--ink); font-size: 13.5px; font-weight: 700; line-height: 1.35; }
.detail-pay-state { flex: none; max-width: 50%; display: inline-flex; align-items: center; gap: 6px; color: var(--pay-ink); font-size: 13.5px; font-weight: 800; line-height: 1.35; }
.detail-pay-state::before { content: ''; flex: none; width: 7px; height: 7px; border-radius: 50%; background: currentColor; }
.detail-pay > .small { line-height: 1.45; }
.detail-pay-head + .small { padding-block-start: 8px; border-block-start: 1px solid var(--pay-line); }
.refunds { border-top: 1px dashed var(--line); padding-top: 8px; }

/* buttons only at the bottom: what cannot be done yet is grey with why beside it, the next step last */
.detail-footer { flex: none; display: flex; align-items: center; flex-wrap: wrap; gap: 8px 10px; padding: 11px 20px;
  background: var(--detail-quiet); border-block-start: 1px solid var(--detail-border); border-radius: 0 0 15px 15px; }
.detail-quick-note { flex: none; padding: 9px 20px; border-block-start: 1px solid #ecd3a4; background: #fff6e2; color: #6b3c00; font-size: 13px; line-height: 1.5; }
.detail-fulfillment, .detail-why { color: var(--detail-muted); font-size: 12.5px; }
.detail-footer-actions { flex-wrap: wrap; margin-inline-start: auto; }
.detail-footer a.btn:not(.primary) { color: var(--ink); }
.detail-footer .btn.primary { background: var(--detail-accent); border-color: var(--detail-accent); color: #fff8f2; }
.detail-footer .btn.primary:hover { background: #7f321f; border-color: #7f321f; }
.detail-more { position: relative; }
.detail-more summary { list-style: none; gap: 5px; }
.detail-more summary::-webkit-details-marker { display: none; }
.detail-more[open] summary { background: #f1ebe3; }
.detail-action-list { position: absolute; z-index: 2; inset-inline-start: 0; bottom: calc(100% + 6px); display: grid;
  padding: 5px; min-width: max-content; max-width: min(300px, calc(100vw - 46px)); border: 1px solid var(--detail-border); border-radius: 10px;
  background: #fff; box-shadow: 0 6px 22px rgba(31, 24, 20, .18); }
.detail-action-list .btn { justify-content: flex-start; padding-inline: 10px; color: var(--ink); text-align: start; }
.detail-action-list .detail-later { display: grid; gap: 1px; padding: 7px 10px; color: #a3958a; font-size: 13px; font-weight: 600; cursor: default; }
.detail-action-list .detail-later small { font-weight: 400; font-size: 12px; }
.detail-action-list .btn:hover { background: var(--detail-quiet); }
.detail-action-list .detail-cancel { border-block-start: 1px solid var(--detail-border); color: var(--detail-accent); border-radius: 0 0 6px 6px; margin-block-start: 3px; }
.detail-action-list .detail-cancel + .detail-cancel { border-block-start: 0; margin-block-start: 0; }
.detail-balance { display: inline-flex; align-items: center; gap: 5px; padding: 1px 9px; border: 1px solid #c9e6d5; border-radius: 999px; background: #eef8f2;
  color: #166345; font: inherit; font-size: 12px; font-weight: 700; line-height: 18px; white-space: nowrap; font-variant-numeric: tabular-nums; }
button.detail-balance { cursor: pointer; }
button.detail-balance:hover { border-color: #24734a; background: #e1f2e8; }
button.detail-balance:focus-visible { outline: 2px solid #24734a; outline-offset: 2px; }
.order-sheet-layer { position: relative; z-index: 52; }
.tag.addon { background: #fff1e0; color: #b45309; border-color: #f5c48a; }
@media (max-width: 767px) {
  .order-search { margin-inline-start: 0; flex-grow: 1; }
}
/* a phone: the whole screen, print as an icon, one column, the buttons at the bottom */
@media (max-width: 575px) {
  .detail-mask { padding: 0; place-items: stretch; }
  .detail { width: 100%; height: 100dvh; max-height: 100dvh; border: 0; border-radius: 0; box-shadow: none; }
  .detail-head { padding: 10px 14px; }
  .detail-title h2 { font-size: 20px; }
  .detail-print-text { display: none; }
  .detail-print { min-width: 34px; padding-inline: 0; justify-content: center; }
  .detail-meta { font-size: 12px; }
  .detail-meta > .detail-no-at { flex-basis: 100%; }
  .detail-meta > .detail-no-at::before { display: none; }
  .detail-steps { padding: 10px 8px; }
  .detail-step-label { font-size: 12px; }
  .detail-step-sub { font-size: 10.5px; }
  .detail-rider-row, .detail-messages { padding-inline: 14px; }
  .detail-rider-links { margin-inline-start: 0; }
  .detail-info { padding: 12px 14px 14px; }
  .detail-cards { grid-template-columns: minmax(0, 1fr); gap: 8px; }
  .detail-grid { grid-template-columns: minmax(0, 1fr); gap: 14px; padding: 14px; }
  .detail-line { grid-template-columns: 34px minmax(0, 1fr) auto; grid-template-rows: auto 1fr; }
  .detail-line-qty { grid-column: 1; grid-row: 1; }
  .detail-line-main { grid-column: 2; grid-row: 1 / span 2; }
  .detail-line-price { grid-column: 3; grid-row: 1; }
  .detail-line-act { grid-column: 3; grid-row: 2; align-self: start; margin-block-start: 6px; }
  .detail-footer { padding: 10px 14px calc(12px + env(safe-area-inset-bottom)); border-radius: 0; }
  .detail-footer .btn { min-height: 40px; }
  .detail-footer { flex-wrap: nowrap; }
  .detail-more-text { display: none; }
  .detail-more summary { min-width: 40px; padding-inline: 0; justify-content: center; }
  .detail-footer-actions { flex: 1 1 auto; min-width: 0; justify-content: flex-end; gap: 6px; }
  .detail-why { flex: 0 1 auto; min-width: 0; font-size: 12px; line-height: 1.3; text-align: end; }
}
.guidecard { display: flex; gap: 10px; align-items: center; background: #fff7e8; border: 1px solid #f0c98d; color: #5c1a0f; border-radius: 12px; padding: 12px 14px; margin-bottom: 12px; text-decoration: none; font-size: 14.5px; }
.guidecard b { color: #8c2214; white-space: nowrap; }
</style>
