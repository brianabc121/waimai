<script setup lang="ts">
import '../riderChatDesk'
import { useNow } from '../now'
import AddrText from './AddrText.vue'
import { googleMapsLink } from '../maps'
import { ORDER_TYPES, colorOf, typeLabel } from '../orderTypes'
import { bySeq, seqMatch, seqText } from '../seq'
import '../seqWords'
import { OUTSIDE_COLOR } from '../workShifts'
import { brandsHere, multiBrand, useBrandPick } from '../brands'
import BrandSeg from './brands/BrandSeg.vue'
import BrandTag from './brands/BrandTag.vue'
import KitchenNote from './KitchenNote.vue'
import OrderNoLine from './OrderNoLine.vue'
import { orderNoDigits, orderNoText, readOrderNo } from '../orderNo'
import { computed, ref, watch } from 'vue'
import { ApiError, api, get, post } from '../api'
import { both, has, minutesSince, money, reasonText, t, whenText } from '../i18n'
import { useLive } from '../live'
import { can, session } from '../session'
import type { Adjust, AdjustPreview, Order, OrderHit, PayChoice, PayOptions, RiderInfo } from '../types'
import AdjustSheet from './checkout/AdjustSheet.vue'
import PayPicker from './checkout/PayPicker.vue'
import { payText, pctText } from '../checkout'
import { contactApps, contactName, contactPhone } from '../addresses'
import './work/strings'
import '../orders'
import '../dispatch'
import TotalsTable from './TotalsTable.vue'
import PlatformBlock from './PlatformBlock.vue'
import ApproveDialog from './ApproveDialog.vue'
import '../approve'
import './manualStrings'
import { readyTag } from '../progress'
import { useRoute } from 'vue-router'
import { addons, batchSource, batchTitle, itemsByBatch, pendingAddon, addonErr, presetSplit } from '../addon'
import VoidSheet from './VoidSheet.vue'
import RefundSheet from './RefundSheet.vue'
import CreditSpend from './CreditSpend.vue'
import OverpaidSheet from './OverpaidSheet.vue'
import { methodText } from '../overpaid'
import '../credit'
import '../addresses'
import MoneyLog from './MoneyLog.vue'
import { copyText, voidMessage, voidNote, voidsOf } from '../voids'
import type { OrderItem, OrderVoid } from '../types'
import { guide } from '../onboarding'
import './start/startStrings'
import PostNudge from './feed/PostNudge.vue'
import { orderNoteText } from '../notes'
import { tones } from '../tones'
import OrderEditPanel from './OrderEditPanel.vue'
import OrderChangeLog from './OrderChangeLog.vue'
import ChangeRequestBar from './ChangeRequestBar.vue'
import { addrMarked, oldAddrText, otherMarked, riderUnseen } from '../orderEdit'
import { amountLine } from '../cashChange'
import { cashTakeLine, tenderLine } from '../cash'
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
// before it leaves the store, a delivery also on its way until it is delivered (docs/CASH_CHANGE_DESIGN.md §4)
// the latest change was the amount on the way: "金额已改", else "资料已改"
const markText = (o: Order) => o.changed?.amount ? t('lq.tag') : t('oe.tag.details')
// what the customer said they pay the rider with, against what is left to take (docs/CASH_CHANGE_DESIGN.md §5.3)
const tenderOf = (o: Order) => tenderLine(o.cash_tender, o.payment_status === 'unpaid' ? o.cash_due ?? o.due ?? o.totals.total : 0, o.currency)
const canAdjust = (o: Order) => o.service_type !== 'dine_in' && !!o.adjust_open && can('order.handle')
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
const scope = ref<'active' | 'history'>('active')
const orders = ref<Order[]>([])
// the type tabs over the list (docs/ORDER_TYPES_DESIGN.md §8); dine-in bills live on the tables page
const typeFilter = ref('')
const typeTabs = computed(() => ORDER_TYPES.filter(x => x !== 'dine_in')
  .map(x => ({ id: x, n: byBrand.value.filter(o => (o.order_type || 'web') === x).length })))
// one kitchen: every brand's orders together unless one brand is picked (docs/MULTI_BRAND_DESIGN.md §12)
const { pick: brandFilter } = useBrandPick('orders', brandsHere, true)
const byBrand = computed(() => brandFilter.value && multiBrand() ? orders.value.filter(o => o.brand_id === brandFilter.value) : orders.value)
const byType = computed(() => typeFilter.value ? byBrand.value.filter(o => (o.order_type || 'web') === typeFilter.value) : byBrand.value)
// the shift tabs (docs/SHIFT_DESIGN.md §7): only when the listed orders have shifts; '-' is outside the shifts
const shiftFilter = ref('')
const shiftKey = (o: Order) => o.shift_day ? o.shift_name || '-' : ''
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
const byShift = computed(() => shiftFilter.value ? byType.value.filter(o => shiftKey(o) === shiftFilter.value) : byType.value)
// staff find an order by the store's number of the day (docs/ORDER_SEQ_DESIGN.md §5.1): "23" or "#23" is
// today's #23 first; the order number, platform number, member number and phone are found too
const q = ref('')
const sortSeq = ref((() => { try { return localStorage.getItem('order-sort') === 'seq' } catch { return false } })())
function setSort(v: boolean) { sortSeq.value = v; try { localStorage.setItem('order-sort', v ? 'seq' : 'time') } catch { /* this visit only */ } }
const shown = computed(() => {
  const s = q.value.trim().toLowerCase()
  let l = byShift.value
  if (s) {
    const digits = s.replace(/\D/g, '')
    const orderDigits = orderNoDigits(s)
    const hit = (o: Order) => seqMatch(o, s) || o.public_no.toLowerCase().includes(s) ||
      (!!digits && digits.length >= 3 && ((o.customer_phone ?? '').replace(/\D/g, '').includes(digits) ||
        String(o.member_no ?? '').padStart(6, '0').includes(digits))) ||
      (orderDigits.length >= 6 && (o.order_no ?? '').includes(orderDigits))
    l = l.filter(hit)
    l = [...l.filter(o => seqMatch(o, s)), ...l.filter(o => !seqMatch(o, s))]
  }
  return sortSeq.value && !s ? [...l].sort(bySeq) : l
})
const riders = ref<RiderInfo[]>([])
// ?order=ID opens that order (from the cooking progress page)
const route = useRoute()
const selectedId = ref<number | null>(Number(route.query.order) || null)
const error = ref('')
// storage the browser refuses (a private window, blocked site data) does not stop the page (review 58fcf7d L25)
const sound = ref((() => { try { return localStorage.getItem('order-sound') !== 'off' } catch { return true } })())
const now = useNow(15000)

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
  const r = await get<{ orders: Order[] }>(`/merchant/branches/${bid}/orders?scope=${asked}`)
  // switched between "in progress" and "history" meanwhile: this answer is
  // the other list's, and must not set what rings (review 58fcf7d M16)
  if (asked !== scope.value) return
  orders.value = r.orders
  if (found.value && !r.orders.some(o => o.id === found.value!.id)) found.value = await get<Order>(`/merchant/orders/${found.value.id}`).catch(() => found.value)
  if (scope.value === 'active') {
    // a new order, or a customer's add-on waiting to be confirmed, rings
    const pending = new Set([...r.orders.filter(o => o.acceptance_status === 'pending').map(o => o.id),
      ...r.orders.flatMap(o => (o.batches ?? []).filter(b => b.status === 'pending').map(b => `${o.id}:${b.seq}`))])
    if (!first && [...pending].some(id => !knownPending.has(id))) chime()
    knownPending = pending; first = false
  }
  // Riders come in the order to pick from: the next in turn first (docs/DISPATCH_DESIGN.md §7.2).
  riders.value = (await get(`/merchant/branches/${bid}/riders`)).riders
}
const { online, refreshNow } = useLive(() => `/merchant/branches/${bid}/events`, load)

// Orders split into baskets show which basket each dish goes in.
const baskets = (o: Order) => o.items.some(i => i.basket > 1)
const km = (m: number) => m < 1000 ? `${Math.round(m / 10) * 10} m` : `${(m / 1000).toFixed(1)} km`
function riderLabel(r: RiderInfo) {
  const parts = [r.display_name, !r.on_duty ? t('st.now.off_duty') : r.contact === 'lost' ? t('rd.lost') : r.contact === 'none' ? t('rd.no_position') : t('st.now.on_duty')]
  if (r.distance_m != null && r.contact === 'ok') parts.push(km(r.distance_m))
  if (r.active_deliveries) parts.push(t('rd.carrying', { n: r.active_deliveries }))
  return parts.join(' · ')
}
// Two minutes after assigning, a delivery the rider has not had on screen is flagged.
const unread = (o: Order) => !!o.delivery && o.delivery.status === 'assigned' && !o.delivery.seen_at &&
  o.acceptance_status === 'accepted' && now.value - new Date(o.delivery.assigned_at).getTime() > 120000

// Find an order by its order number or the last 6 digits of it, in this store
// (docs/ORDER_NO_DESIGN.md §4.6): a whole number opens the order even when it
// is older than the list; 20 digits with a wrong check digit are not looked up.
// the same box as the list's search (q): an order number or its last 6 digits is also looked up
const noQ = q
const noHits = ref<OrderHit[] | null>(null)
const noKind = ref<'' | 'whole' | 'wrong' | 'tail'>('')
// an order found by number that is not in the list
const found = ref<Order | null>(null)
let noTimer: ReturnType<typeof setTimeout> | undefined
watch(noQ, v => {
  clearTimeout(noTimer)
  const r = readOrderNo(v)
  noKind.value = r.kind === 'none' ? '' : r.kind
  noHits.value = null
  if (r.kind === 'whole' || r.kind === 'tail') noTimer = setTimeout(() => void lookup(v, r.digits, r.kind === 'whole'), 250)
})
async function lookup(v: string, digits: string, whole: boolean) {
  try {
    const r = await get<{ orders: OrderHit[] }>(`/merchant/branches/${bid}/order-lookup?q=${digits}`)
    if (noQ.value !== v) return
    noHits.value = r.orders
    if (whole && r.orders.length === 1) await openHit(r.orders[0])
  } catch (e) { error.value = (e as Error).message }
}
async function openHit(h: OrderHit) {
  if (!orders.value.some(o => o.id === h.id)) found.value = await get<Order>(`/merchant/orders/${h.id}`)
  selectedId.value = h.id
}
const selected = computed(() => orders.value.find(o => o.id === selectedId.value) ??
  (found.value && found.value.id === selectedId.value ? found.value : null))
const pendingCount = computed(() => orders.value.filter(o => o.acceptance_status === 'pending').length)

function toggleSound() {
  sound.value = !sound.value
  try { localStorage.setItem('order-sound', sound.value ? 'on' : 'off') } catch { /* for this visit only */ }
  if (sound.value) chime()
}
function setScope(s: 'active' | 'history') { scope.value = s; selectedId.value = null; first = true; void refreshNow() }

async function act(o: Order, action: string, body: Record<string, unknown> = {}, headers?: Record<string, string>) {
  error.value = ''
  try {
    await post(`/merchant/orders/${o.id}/${action}`, { expected_version: o.version, ...body }, headers)
  } catch (e) {
    error.value = e instanceof ApiError && e.code === 'VERSION_CONFLICT' ? t('conflict')
      : e instanceof ApiError && e.code === 'APPROVAL_INVALID' ? t('ap.used') : (e as Error).message
  }
  await refreshNow()
}

// reasonOf asks why: null when the person cancelled or left it empty where
// it is needed.
function reasonOf(required: boolean, label = 'reason'): string | null {
  const r = prompt(t(label))
  if (r === null) return null
  if (required && !r.trim()) { error.value = t('reason_required'); return null }
  return r
}
function withReason(o: Order, action: 'reject' | 'cancel') {
  const reason = reasonOf(true)
  if (reason !== null) void act(o, action, { reason })
}
// With a manager's approval: the reason first, then the manager, for the
// order on screen when asked. A prompt cancelled costs no approval, and an
// order that left the list meanwhile is still the one done (review 5b80f72
// F02-29).
function cancelApproved(o: Order) {
  const reason = reasonOf(true)
  if (reason !== null) askApproval('order.cancel', t('cancel_order'), h => void act(o, 'cancel', { reason }, h))
}
function aftersaleApproved(o: Order, status: 'resolved' | 'declined') {
  const reply = reasonOf(status === 'declined', status === 'resolved' ? 'as.d.how' : 'as.d.why')
  if (reply !== null) askApproval('order.aftersale', t(status === 'resolved' ? 'as.d.resolve' : 'as.d.decline'), h => void act(o, 'aftersale', { status, reply }, h))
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
const editing = ref<Order | null>(null)
const editDone = ref('')
// what can be changed at all: a platform's order keeps the platform's details,
// a table is moved instead
const editable = (o: Order) => !o.platform && o.service_type !== 'dine_in' && o.kind !== 'parcel'
let editAsked = route.query.edit === '1'
watch(selected, o => {
  if (editAsked && o) { editAsked = false; if (editable(o) && can('order.edit')) editing.value = o }
}, { immediate: true })
watch(() => selected.value?.id, () => { editDone.value = '' })
async function edited() {
  editing.value = null
  editDone.value = t('oe.saved')
  await refreshNow()
}
// the customer's request answered (§7)
async function requestDone(_o: Order, text: string) {
  editDone.value = text
  await refreshNow()
}
const waitingRequest = (o: Order) => o.change_request?.status === 'pending' ? o.change_request : null

function assign(o: Order, e: Event) {
  const el = e.target as HTMLSelectElement, id = Number(el.value)
  // the list shows who has the order until the server says otherwise: a
  // refused or failed assignment leaves no other name there (review 5b80f72 F02-28)
  el.value = String(o.delivery?.rider_id ?? 0)
  if (id) void act(o, 'assign-rider', { rider_id: id })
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
function closeFailed(o: Order) {
  const reason = prompt(t('reason'))
  if (reason === null) return
  if (!reason.trim()) { error.value = t('reason_required'); return }
  void act(o, 'close-failed', { reason })
}
// The customer's after-sales request: the desk settles it with the customer
// (orders are paid in cash) and records what was agreed.
function aftersale(o: Order, status: 'resolved' | 'declined') {
  const reply = reasonOf(status === 'declined', status === 'resolved' ? 'as.d.how' : 'as.d.why')
  if (reply !== null) void act(o, 'aftersale', { status, reply })
}
const canCancel = (o: Order) => o.acceptance_status === 'accepted' && ['none', 'awaiting_handoff', 'awaiting_pickup'].includes(o.fulfillment_status)
// a rider only once it is packed (brian 2026-12-16, docs/DISPATCH_DESIGN.md §7.3)
const canAssign = (o: Order) => can('order.handle') && o.service_type === 'delivery' && o.acceptance_status === 'accepted' && o.fulfillment_status === 'awaiting_handoff'
const notPackedYet = (o: Order) => can('order.handle') && o.service_type === 'delivery' && o.acceptance_status === 'accepted' && o.fulfillment_status === 'none'
// the rider given it, before they collect it, can be taken off (§8)
const canUnassign = (o: Order) => can('order.handle') && o.acceptance_status === 'accepted' && o.delivery?.status === 'assigned'
const waited = (o: Order) => { void now.value; return minutesSince(o.created_at) }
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
const canSpendCredit = (o: Order) => (o.order_type === 'staff' || o.order_type === 'dine_in') && o.payment_status !== 'paid' && !o.credit_paid &&
  o.acceptance_status !== 'rejected' && o.acceptance_status !== 'cancelled' && o.fulfillment_status !== 'delivered' &&
  can('order.handle', 'table.use', 'order.manual')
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
const prepaidCost = (o: Order) => closedOrder(o) ? 0 : o.totals.total
// what was done on one order is not shown on the next one opened (review
// 5b80f72 F02-6: "paid from the balance" stayed on an unpaid order)
watch(() => selected.value?.id, () => { overpaidDone.value = ''; overpaying.value = false; spentNote.value = ''; refundDone.value = '' })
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

// the owner's opening guide while it is not done (docs/MERCHANT_SIGNUP_DESIGN.md §7.4)
const guideCard = computed(() => {
  const g = guide.branch === session.branchId ? guide.info : null
  if (!g || !g.pinned || (!g.preparing && !g.next)) return ''
  if (!g.next || g.next === 'open') return t('og.card_open', { a: g.done, b: g.total })
  return t('og.card', { a: g.done, b: g.total, step: t(g.next === 'place' && !g.modes.delivery ? 'og.s.place_only' : 'og.s.' + g.next) })
})
</script>

<template>
  <div class="page">
    <div class="row between wrap" style="margin-bottom:12px">
      <div class="seg light">
        <button :class="{ on: scope === 'active' }" @click="setScope('active')">{{ t('active') }}<span v-if="scope === 'active' && pendingCount"> · {{ pendingCount }}</span></button>
        <button :class="{ on: scope === 'history' }" @click="setScope('history')">{{ t('history') }}</button>
      </div>
      <div class="row wrap">
        <label class="check" style="margin:0"><input type="checkbox" :checked="sound" @change="toggleSound" />{{ t('new_order_sound') }}</label>
        <router-link v-if="can('delivery.dispatch')" class="btn small" to="/merchant/dispatch" data-testid="to-dispatch">{{ t('dsp.nav') }} ›</router-link>
        <router-link v-if="can('order.manual')" class="btn primary small" to="/merchant/order/delivery" data-testid="manual-order-new">{{ t('pos.new_delivery') }}</router-link>
      </div>
    </div>
    <router-link v-if="guideCard" class="guidecard" to="/merchant/start" data-testid="guide-card">
      <span class="grow">{{ guideCard }}</span><b>{{ t('og.continue') }} ›</b></router-link>
    <PostNudge v-else-if="can('post.write')" :bid="bid" />
    <div v-if="!online" class="banner warn" style="margin-bottom:12px">{{ t('offline') }}</div>
    <div v-if="error" class="banner bad" style="margin-bottom:12px">{{ error }}</div>
    <div v-else-if="approvedBy" class="banner ok" style="margin-bottom:12px" data-testid="approved-by">{{ approvedBy }}</div>

    <div class="desk" :class="{ picked: !!selected }">
      <div class="list">
        <BrandSeg v-if="multiBrand()" v-model="brandFilter" :brands="brandsHere()" all class="ord-brands" />
        <div class="ottabs" data-testid="ot-tabs">
          <button :class="{ on: !typeFilter }" @click="typeFilter = ''">{{ t('ot.all') }} {{ byBrand.length }}</button>
          <button v-for="x in typeTabs" :key="x.id" :class="{ on: typeFilter === x.id }" :data-testid="'ot-tab-' + x.id" @click="typeFilter = x.id">{{ t('ot.t.' + x.id) }} {{ x.n }}</button>
        </div>
        <div v-if="shiftTabs.length" class="ottabs" data-testid="ws-tabs">
          <button :class="{ on: !shiftFilter }" @click="shiftFilter = ''">{{ t('ws.all') }} {{ byType.length }}</button>
          <button v-for="x in shiftTabs" :key="x.id" :class="{ on: shiftFilter === x.id }" :data-testid="'ws-tab-' + x.id" @click="shiftFilter = x.id"><i class="wsdot" :style="{ background: x.color }"></i>{{ x.id === '-' ? t('ws.outside') : x.id }} {{ x.n }}</button>
        </div>
        <div class="onfind">
          <div class="ordtools">
            <input v-model="q" type="search" maxlength="40" :placeholder="t('sq.search') + ' · ' + t('on.search')" data-testid="ord-search" />
            <div class="ottabs" style="margin:0">
              <button :class="{ on: !sortSeq }" data-testid="ord-sort-time" @click="setSort(false)">{{ t('sq.sort_new') }}</button>
              <button :class="{ on: sortSeq }" data-testid="ord-sort-seq" @click="setSort(true)">{{ t('sq.sort_seq') }}</button>
            </div>
          </div>
          <div v-if="noKind === 'wrong'" class="small" style="color:var(--bad)" data-testid="ono-wrong">{{ t('on.wrong') }}</div>
          <div v-else-if="noHits && !noHits.length" class="small muted" data-testid="ono-none">{{ t(noKind === 'whole' ? 'on.none_whole' : 'on.none_tail') }}</div>
          <button v-for="h in noHits ?? []" :key="h.id" type="button" class="onhit" :class="{ sel: h.id === selectedId }" data-testid="ono-hit" @click="openHit(h)">
            <b>{{ orderNoText(h.order_no) }}</b><span class="muted">{{ h.public_no }} · {{ whenText(h.created_at, h.timezone) }} · {{ money(h.total, h.currency) }}</span></button>
        </div>
        <div v-if="shown.length === 0" class="card muted">{{ t('no_orders') }}</div>
        <button v-for="(o, oi) in shown" :key="o.id" :data-guide="oi === 0 ? 'ord-card' : undefined" class="card ord" :class="{ sel: o.id === selectedId, pend: o.acceptance_status === 'pending' }" @click="selectedId = o.id">
          <div class="row between"><b><span v-if="o.day_seq" class="oseq" :class="{ gone: o.acceptance_status === 'cancelled' || o.acceptance_status === 'rejected' }" data-testid="ord-seq">{{ seqText(o) }}</span>{{ o.public_no }}</b><span class="price bold">{{ money(o.totals.total, o.currency) }}</span></div>
          <div class="row between small" style="margin-top:4px">
            <span>{{ svcText(o) }}<template v-if="o.customer_name"> · {{ o.customer_name }}</template></span>
            <span class="muted" v-if="scope === 'active'">{{ t('waiting') }} {{ waited(o) }} {{ t('min') }}</span>
          </div>
          <div class="row wrap" style="margin-top:8px;gap:6px">
            <BrandTag :name="o.brand_name" :color="o.brand_color" />
            <span class="tag ottag" :style="{ background: colorOf(o) }" data-testid="ot-tag">{{ typeLabel(o) }}</span>
            <span v-if="o.shift_day" class="tag ottag" :style="{ background: o.shift_color || OUTSIDE_COLOR }" data-testid="ws-tag">{{ o.shift_name || t('ws.outside') }}</span>
            <span v-if="o.order_source" class="tag info" data-testid="by-staff-tag">{{ t('vo.tag', { s: srcText(o.order_source) }) }}</span>
            <span class="tag brand" v-if="o.scheduled_for">{{ t('scheduled') }} {{ whenText(o.scheduled_for, o.timezone) }}</span>
            <span v-if="o.relay_id" class="tag info" data-testid="relay-tag">{{ t('od.relay_tag') }}</span>
            <span v-if="addrMarked(o)" class="tag bad" data-testid="addr-changed-tag">{{ t('oe.tag.addr') }}<template v-if="riderUnseen(o)"> · {{ t('oe.rider_unseen') }}</template></span>
            <span v-else-if="otherMarked(o)" class="tag warn" :data-testid="o.changed?.amount ? 'amount-changed-tag' : 'details-changed-tag'">{{ markText(o) }}<template v-if="riderUnseen(o)"> · {{ t('oe.rider_unseen') }}</template></span>
            <span class="tag" :class="accTag(o.acceptance_status)">{{ t('a.' + o.acceptance_status) }}</span>
            <span v-if="unread(o)" class="tag bad" :data-unread="o.public_no">{{ t('rd.unread') }}</span>
            <span class="tag" v-if="o.acceptance_status === 'accepted'">{{ t('p.' + o.packing_status) }}</span>
            <span v-if="scope === 'active' && readyTag(o)" class="tag" :class="{ ok: readyTag(o)!.ready === readyTag(o)!.total }" data-testid="cp-order-tag">{{ t('kp.order_tag', { a: readyTag(o)!.ready, b: readyTag(o)!.total }) }}</span>
            <span class="tag" v-if="o.acceptance_status === 'accepted'">{{ t('f.' + o.fulfillment_status) }}</span>
            <span class="tag" :class="o.payment_status === 'paid' ? 'ok' : ''">{{ t(o.payment_status) }}</span>
            <span v-if="o.aftersale" class="tag" :class="o.aftersale.status === 'open' ? 'bad' : ''" data-testid="aftersale-tag">{{ t('as.d.' + o.aftersale.status) }}</span>
            <span v-if="addons(o).length && o.service_type !== 'dine_in'" class="tag addon" data-testid="addon-tag">{{ t('ao.tag') }}<template v-if="addons(o).length > 1"> ×{{ addons(o).length }}</template></span>
          </div>
          <div v-if="pendingAddon(o)" class="banner warn small" style="margin-top:8px" data-testid="addon-pending-tag">
            {{ t('ao.pending_head', { n: lineCount(pendingAddon(o)!.lines), s: money(pendingSum(o), o.currency) }) }}</div>
          <div v-if="waitingRequest(o)" class="banner warn small" style="margin-top:8px" data-testid="change-request-tag">
            {{ t('oe.rq.tag', { n: leftMin(waitingRequest(o)!.expires_at) }) }}</div>
        </button>
      </div>

      <div class="detail card" v-if="selected">
        <div class="stack">
          <button class="btn link backlist" data-testid="order-back" @click="selectedId = null">‹ {{ t('back') }}</button>
          <div class="row between">
            <h2><span v-if="selected.day_seq" class="oseq" data-testid="detail-seq">{{ seqText(selected) }}</span><BrandTag :name="selected.brand_name" :color="selected.brand_color" big /> {{ selected.public_no }}<template v-if="!selected.platform"> · {{ typeLabel(selected) }}</template> · {{ svcText(selected) }}</h2>
            <a class="btn small" :href="`/ticket/${selected.id}`" target="_blank">{{ t('print') }}</a>
          </div>
          <OrderNoLine :no="selected.order_no" />
          <div v-if="selected.details_changed_at" class="small muted" data-testid="reprint-hint">🖨 {{ t('oe.reprint') }}</div>
          <div class="row wrap" style="gap:6px">
            <span v-if="selected.shift_day" class="tag ottag" :style="{ background: selected.shift_color || OUTSIDE_COLOR }" :title="selected.shift_day" data-testid="ws-tag-detail">{{ selected.shift_name || t('ws.outside') }}</span>
            <span class="tag" :class="accTag(selected.acceptance_status)">{{ t('a.' + selected.acceptance_status) }}</span>
            <span class="tag">{{ t('p.' + selected.packing_status) }}</span>
            <span class="tag">{{ t('f.' + selected.fulfillment_status) }}</span>
            <span class="tag" :class="selected.payment_status === 'paid' ? 'ok' : 'warn'">{{ selected.pay_type === 'platform' ? t('ck.pt.platform') : t(selected.payment_method) + ' · ' + t(selected.payment_status) }}</span>
            <router-link v-if="readyTag(selected) && can('order.progress') && scope === 'active'" class="tag cp-tag" :class="{ ok: readyTag(selected)!.ready === readyTag(selected)!.total }" :to="`/merchant/progress?order=${selected.id}`" data-testid="cp-order-link">{{ t('kp.order_tag', { a: readyTag(selected)!.ready, b: readyTag(selected)!.total }) }} ›</router-link>
          </div>
          <div v-if="selected.close_reason" class="banner bad">{{ t('reason') }}: {{ reasonText(selected.close_reason) }}</div>
          <div v-if="selected.aftersale" class="banner stack" :class="selected.aftersale.status === 'open' ? 'warn' : 'info'" data-testid="aftersale-box">
            <div><b>{{ t('as.d.' + selected.aftersale.status) }}</b> · {{ t('as.r.' + selected.aftersale.reason) }} · {{ whenText(selected.aftersale.created_at, selected.timezone) }}</div>
            <div v-if="selected.aftersale.detail" style="white-space:pre-wrap">{{ selected.aftersale.detail }}</div>
            <div v-if="selected.aftersale.reply">{{ t('as.d.reply') }}: {{ selected.aftersale.reply }}</div>
            <template v-if="selected.aftersale.status === 'open'">
              <div class="small">{{ t('as.d.hint') }}</div>
              <div class="row wrap">
                <template v-if="can('order.aftersale')">
                <button class="btn primary small" data-testid="aftersale-resolve" @click="aftersale(selected, 'resolved')">{{ t('as.d.resolve') }}</button>
                <button class="btn danger small" data-testid="aftersale-decline" @click="aftersale(selected, 'declined')">{{ t('as.d.decline') }}</button>
                </template>
                <template v-else>
                  <button class="btn small need" :title="t('rp.need')" data-testid="aftersale-locked" @click="aftersaleApproved(selected, 'resolved')">🔒 {{ t('as.d.resolve') }} · {{ t('ap.ask') }}</button>
                  <button class="btn small need" :title="t('rp.need')" @click="aftersaleApproved(selected, 'declined')">🔒 {{ t('as.d.decline') }} · {{ t('ap.ask') }}</button>
                </template>
              </div>
            </template>
          </div>
          <div v-if="selected.relay_id" class="banner info" data-testid="relay-banner">{{ t('od.relay_from', { title: selected.relay_title ?? '' }) }}</div>
          <div v-if="selected.scheduled_for" class="banner info">{{ t(selected.service_type === 'delivery' ? 'deliver_at' : 'pickup_at') }} <b>{{ whenText(selected.scheduled_for, selected.timezone) }}</b>
            <span v-if="selected.release_at"> · {{ t('kitchen_from') }} {{ whenText(selected.release_at, selected.timezone) }}</span></div>

          <PlatformBlock v-if="selected.platform" :order="selected" @changed="refreshNow" />
          <div v-if="!selected.platform || selected.customer_name || selected.note || selected.staff_note">
            <div class="muted small">{{ t('customer') }}</div>
            <div v-if="!selected.platform || selected.customer_name" data-testid="order-contact">{{ contactName(selected) }} · <a :href="'tel:' + contactPhone(selected)">{{ contactPhone(selected) }}</a>
              <router-link v-if="selected.service_type !== 'dine_in' && !selected.platform" class="btn link small" style="margin-inline-start:6px" data-testid="order-chat" :to="{ path: '/merchant/messages', query: { order: selected.id } }">{{ t('ch.contact_customer') }}</router-link>
              <span v-if="selected.contact_phone && selected.contact_phone !== selected.customer_phone" class="small muted"> · {{ t('oc.ordered_by') }} {{ selected.customer_phone }}</span></div>
            <div v-if="contactApps(selected).length" class="small" data-testid="order-im">
              <span v-for="(c, i) in contactApps(selected)" :key="c.field"><template v-if="i"> · </template>{{ c.label }} <b>{{ c.value }}</b></span></div>
            <div v-if="selected.service_type === 'delivery'"><AddrText :o="selected" :lead="selected.zone_name ? selected.zone_name + ' · ' : ''" />
              <span v-if="selected.zone_distance_m" class="tag warn" data-testid="outside-zone">{{ t('outside_zone', { n: selected.zone_distance_m }) }}</span>
              <a v-if="selected.dest_lat != null" class="small" target="_blank" rel="noopener" :href="googleMapsLink(selected.dest_lat, selected.dest_lng!, selected.place_id)">{{ t('view_on_map') }}</a></div>
            <div v-if="selected.old_address" class="oldaddr small" :class="{ marked: addrMarked(selected) }" data-testid="old-address">
              <span v-if="addrMarked(selected)" class="tag bad">{{ t('oe.tag.addr') }}</span>
              {{ t('oe.old_addr') }}: <s>{{ oldAddrText(selected) }}</s> <span class="muted">· {{ t('oe.old_at', { time: whenText(selected.old_address.at, selected.timezone) }) }}</span>
              <template v-if="addrMarked(selected)"> · <b :style="{ color: selected.old_address.rider_seen_at ? 'var(--ok)' : 'var(--bad)' }" data-testid="old-address-rider">{{ selected.old_address.rider_seen_at ? t('oe.rider_seen', { time: whenText(selected.old_address.rider_seen_at, selected.timezone) }) : t('oe.rider_unseen') }}</b></template></div>
            <div v-else-if="selected.day_seq" class="small muted" data-testid="detail-seq-day">{{ t('sq.seq') }} <b>{{ seqText(selected) }}</b> · {{ t('sq.biz_day', { day: (selected.seq_day ?? '').slice(5) }) }}</div>
            <div v-else-if="selected.acceptance_status === 'pending'" class="small muted">{{ t('sq.no_seq') }}</div>
            <div v-if="selected.address_note" class="small">{{ t('address_note') }}: {{ selected.address_note }}</div>
            <div v-if="selected.address_photo" class="small" data-testid="door-photo">{{ t('oc.door_photo') }} <a :href="`/api/v1/merchant/orders/${selected.id}/address-photo`" target="_blank" rel="noopener">{{ t('oc.view') }}</a></div>
            <div v-if="orderNoteText(selected)" class="banner warn small" style="margin-top:6px" data-testid="ord-order-note">{{ t('order_note') }}: {{ orderNoteText(selected) }}</div>
            <div v-if="selected.order_source" class="small" style="margin-top:6px" data-testid="by-staff">
              <span class="tag info">{{ t('vo.tag', { s: srcText(selected.order_source) }) }}</span>
              <template v-if="selected.member_no"> · {{ t('vo.member_no') }} <b>{{ String(selected.member_no).padStart(6, '0') }}</b></template>
              <template v-if="selected.placed_by"> · {{ t('vo.placed_by') }} {{ selected.placed_by }}</template></div>
            <div v-if="selected.staff_note" class="banner info small" style="margin-top:6px">{{ t('vo.d.staff_note') }}: {{ selected.staff_note }}</div>
            <div v-if="otherMarked(selected) && riderUnseen(selected)" class="small" style="color:var(--bad);margin-top:4px" data-testid="details-rider-unseen">{{ markText(selected) }} · {{ t('oe.rider_unseen') }}</div>
            <div v-if="selected.changed?.amount" class="small" style="margin-top:4px" data-testid="amount-changed">{{ amountLine(selected.changed.amount, selected.currency) }}
              · {{ t('lq.l.why', { s: selected.changed.amount.why }) }}</div>
            <div v-if="cashTakeLine(selected)" class="small" style="margin-top:4px;color:#8a5a12" data-testid="order-cash-due">{{ cashTakeLine(selected) }}</div>
            <div v-if="tenderOf(selected).text" class="small" :style="{ marginTop: '4px', color: tenderOf(selected).short ? 'var(--bad)' : '' }" data-testid="order-tender">{{ tenderOf(selected).text }}</div>
          </div>
          <div class="row wrap oe-acts">
            <button v-if="editable(selected) && can('order.edit')" class="btn small" data-testid="oe-open" @click="editing = selected">{{ t('oe.btn') }}</button>
            <OrderChangeLog v-if="can('order.view')" :key="'ocl' + selected.id" :order-id="selected.id" :version="selected.version" :count="selected.changed?.count" :timezone="selected.timezone" :currency="selected.currency" />
          </div>
          <div v-if="editDone" class="banner ok small" data-testid="oe-done">{{ editDone }}</div>
          <ChangeRequestBar v-if="waitingRequest(selected)" :key="'crb' + waitingRequest(selected)!.id" :order="selected"
            :can-answer="can('order.edit')" @done="requestDone" />

          <div v-if="pendingAddon(selected)" class="banner warn stack" data-testid="addon-pending">
            <div class="row between wrap"><b>{{ t('ao.pending_head', { n: lineCount(pendingAddon(selected)!.lines), s: money(pendingSum(selected), selected.currency) }) }}</b>
              <span class="small">⏱ {{ t('ao.pending_left', { n: leftMin(pendingAddon(selected)!.expires_at) }) }}</span></div>
            <div v-for="(l, i) in pendingAddon(selected)!.lines" :key="i" class="row between small">
              <span><b>{{ l.qty }} ×</b> <span v-if="l.gift" class="gift-tag">{{ t('gf.tag') }}</span>{{ both(l.name, l.name_en) }}<span v-if="l.options.length" class="muted"> · {{ l.options.map(o => both(o.name, o.name_en)).join(' · ') }}</span>
                <span v-if="l.note_tags?.length || l.note" class="muted"> · {{ [...(l.note_tags ?? []).map(x => x.name), l.note].filter(Boolean).join(' · ') }}</span></span>
              <span>{{ money(l.line_total, selected.currency) }}</span></div>
            <div class="small">{{ money(pendingAddon(selected)!.total_before ?? 0, selected.currency) }} → <b>{{ money(pendingAddon(selected)!.total_after ?? 0, selected.currency) }}</b></div>
            <div v-if="can('order.handle')" class="row wrap">
              <button class="btn primary grow" data-testid="addon-accept" @click="decideAddon(selected, pendingAddon(selected)!.seq, 'accept')">{{ t('ao.accept') }}</button>
              <button class="btn danger" data-testid="addon-reject" @click="rejecting = !rejecting">{{ t('ao.reject') }}</button>
            </div>
            <div v-if="rejecting" class="stack" data-testid="addon-reasons"><span class="small">{{ t('ao.reject_title') }}</span>
              <div class="row wrap"><button v-for="r in presetSplit('ao.reasons')" :key="r" class="btn small" @click="decideAddon(selected, pendingAddon(selected)!.seq, 'reject', r)">{{ r }}</button></div></div>
          </div>
          <div v-if="selected.addon && can('order.manual') && (selected.addon.open || addons(selected).length)" class="addonbar" data-testid="addon-box">
            <template v-if="selected.addon.open">
              <router-link class="btn primary small" data-testid="addon-new" :to="{ path: '/merchant/order/delivery', query: { append: selected.id } }">{{ t('ao.btn') }}</router-link>
              <span class="small muted">{{ selected.addon.repack ? t('ao.repack') : t(selected.platform?.pickup === 'rider' ? 'po.o.until_rider' : selected.service_type === 'pickup' ? 'ao.until_pickup' : 'ao.until_delivery') }}</span>
            </template>
            <span v-else class="small muted" data-testid="addon-closed">{{ t('ao.closed') }}</span>
          </div>

          <div class="stack" style="border-top:1px solid var(--line);padding-top:10px">
            <template v-for="g in itemsByBatch(selected)" :key="g.seq">
              <div v-if="grouped(selected)" class="bhead" :class="{ add: g.seq > 1 }" data-testid="batch-head">
                <b>{{ batchTitle(g.seq) }}</b>
                <span v-if="g.batch"> {{ whenText(g.batch.at, selected.timezone).split(' ').pop() }} · {{ batchSource(selected, g.batch) }}</span>
                <span v-if="g.batch?.round_tags?.length"> · {{ g.batch.round_tags.join(' · ') }}</span>
                <span v-if="g.seq > 1 && g.batch?.total_before != null" class="muted"> · {{ money(g.batch.total_before, selected.currency) }} → {{ money(g.batch.total_after ?? 0, selected.currency) }}</span>
                <a v-if="g.seq > 1" class="small" style="margin-inline-start:auto" :href="`/ticket/${selected.id}?batch=${g.seq}`" target="_blank" data-testid="batch-print">{{ t('ao.print_batch') }}</a>
              </div>
              <div v-for="it in g.items" :key="it.id" class="row top between" :class="{ voidline: it.prep_status === 'cancelled' }" data-testid="order-line">
                <div class="grow"><span v-if="baskets(selected)" class="tag info" style="margin-inline-end:4px">{{ t('basket_short', { n: it.basket }) }}</span><b>{{ it.qty }} ×</b> {{ both(it.name, it.name_en) }}
                  <span v-if="unmatchedLine(selected, it)" class="tag bad" data-testid="line-unmatched">{{ t('oa.p.o.tag') }}</span>
                  <div class="muted small" v-if="it.options.length">{{ it.options.map(o => both(o.name, o.name_en)).join(' · ') }}</div>
                  <KitchenNote :it="it" />
                  <div v-for="v in voidsOf(selected, it)" :key="v.id" class="small voidnote" data-testid="void-note">{{ voidNote(v, selected.timezone) }}
                    <a v-if="v.wasted" :href="`/ticket/${selected.id}?void=${v.id}`" target="_blank" rel="noopener">{{ t('vd.print') }}</a></div></div>
                <span class="tag" v-if="selected.acceptance_status === 'accepted'" :class="it.prep_status === 'ready' ? 'ok' : ''">{{ t('i.' + it.prep_status) }}</span>
                <button v-if="canVoid(selected, it)" class="btn small voidbtn" data-testid="void-btn" @click="voiding = it">{{ t('vd.btn') }}</button>
                <span class="price">{{ money(it.line_total, selected.currency) }}</span>
              </div>
            </template>
            <div v-for="b in (selected.batches ?? []).filter(b => b.seq > 1 && b.status !== 'accepted' && b.status !== 'pending')" :key="'x' + b.seq" class="small muted" data-testid="batch-dropped">
              {{ batchTitle(b.seq) }} · {{ t('ao.src.customer') }} · {{ t('ao.st.' + b.status) }}<template v-if="b.reject_reason">（{{ b.reject_reason }}）</template></div>
          </div>
          <div v-if="voidClosed(selected)" class="small muted" data-testid="void-closed">{{ t('vd.closed') }}</div>
          <TotalsTable :totals="selected.totals" :currency="selected.currency" :delivery="selected.service_type === 'delivery'" :discounts="selected.discounts" :credit-paid="selected.credit_paid" />
          <div v-if="selected.refunds?.length || selected.refund_open" class="stack refunds" data-testid="refunds">
            <div v-for="r in selected.refunds" :key="r.id" class="small">{{ r.method === 'platform' ? t('po.o.deduct_row', { s: money(r.amount, selected.currency), r: r.reason, at: whenText(r.at, selected.timezone) })
              : t('vd.r.row', { s: money(r.amount, selected.currency), m: r.method, r: r.reason, at: whenText(r.at, selected.timezone) }) }}
              <span class="muted"> · {{ r.lines.map(l => `${l.name} ×${l.qty}`).join('、') }}</span>
              <span v-if="r.to_credit" class="tag" data-testid="refund-to-credit-tag">{{ t('co.credit_line') }} {{ money(r.to_credit, selected.currency) }}</span></div>
            <div v-if="refundDone" class="banner ok small">{{ refundDone }}</div>
            <button v-if="selected.refund_open" class="btn small" style="align-self:flex-start" data-testid="refund-btn" @click="refundDone = ''; refunding = true">{{ t('vd.r.btn') }}</button>
          </div>
          <div v-if="selected.overpaid_owed || selected.overpaid_refunds?.length || overpaidDone" class="stack refunds" data-testid="overpaid">
            <div v-if="selected.overpaid_owed" class="banner warn stack" data-testid="overpaid-owed">
              <div><b>{{ overpaidHead(selected) }}</b></div>
              <div class="small">{{ t(closedOrder(selected) ? 'op.detail_closed' : 'op.detail', { r: money((selected.overpaid ?? 0) + prepaidCost(selected), selected.currency),
                t: money(prepaidCost(selected), selected.currency), b: money(selected.overpaid_back ?? 0, selected.currency) }) }}</div>
              <div class="small">{{ t(selected.overpaid_open ? 'op.how' : 'op.wait', { m: howPaid(selected) }) }}</div>
              <div v-if="selected.overpaid_open"><button class="btn primary small" data-testid="overpaid-btn" @click="overpaidDone = ''; overpaying = true">
                {{ !can('order.aftersale') ? '🔒 ' : '' }}{{ t('op.btn') }}</button></div>
            </div>
            <div v-for="r in selected.overpaid_refunds" :key="r.id" class="small" data-testid="overpaid-row">
              {{ t('op.row', { s: money(r.amount, selected.currency), m: methodText(r.pay_type, r.method), at: whenText(r.at, selected.timezone) }) }}<template v-if="r.by"> · {{ r.by }}</template><template v-if="r.note"> · {{ r.note }}</template></div>
            <div v-if="overpaidDone" class="banner ok small">{{ overpaidDone }}</div>
          </div>
          <button v-if="canSpendCredit(selected)" class="btn small" style="align-self:flex-start" data-testid="credit-spend-btn" @click="spending = true">{{ t('sc.s.btn') }}</button>
          <div v-if="spentNote" class="banner ok small">{{ spentNote }}</div>
          <MoneyLog v-if="can('order.view')" :key="'ml' + selected.id" :order-id="selected.id" :version="selected.version" :currency="selected.currency" :timezone="selected.timezone" />
          <div v-if="selected.totals.adj_percent_bp || selected.totals.adj_mode" class="row between adjrow" data-testid="adj-row">
            <span class="muted">{{ t('ck.adj') }}</span><span>{{ adjText(selected) }}</span></div>
          <div v-if="selected.payment_status === 'paid' && selected.pay_type" class="row between" data-testid="pay-row">
            <span class="muted">{{ t('ck.pay_type') }}</span><span>{{ payText(selected) }}
              <span v-if="selected.pay_check" class="tag" :class="selected.pay_check === 'ok' ? 'ok' : 'bad'" data-testid="pay-check">{{ t('rc.check_tag', { s: t('rc.st.' + selected.pay_check) }) }}<template v-if="selected.pay_check_note"> · {{ selected.pay_check_note }}</template></span></span></div>
          <div v-if="canAdjust(selected) || (selected.payment_status === 'paid' && selected.service_type !== 'dine_in' && !selected.platform && can('order.handle'))" class="row wrap" style="gap:8px">
            <button v-if="canAdjust(selected)" class="btn small" data-testid="adj-edit" @click="adjustOrder(selected)">{{ t('ck.edit_adj') }}</button>
            <button v-if="selected.payment_status === 'paid' && selected.service_type !== 'dine_in' && !selected.platform && can('order.handle')" class="btn small" data-testid="pay-record" @click="recordPay(selected)">{{ t('ck.record_pay') }}</button>
          </div>

          <div v-if="selected.delivery" class="row between">
            <span class="muted">{{ t('rider') }}</span>
            <span>{{ selected.delivery.rider_name }} <span class="tag">{{ selected.delivery.status }}</span>
              <span v-if="unread(selected)" class="tag bad" data-testid="rider-unread">{{ t('rd.unread') }}</span>
              <router-link v-if="can('chat.rider_view') && selected.delivery.rider_name" class="btn link small" style="margin-inline-start:6px" data-testid="order-rider-chat" :to="{ path: '/merchant/rider-chats', query: { order: selected.id } }">{{ t('rcd.open_chat') }}</router-link></span>
          </div>
          <div v-if="selected.delivery && unread(selected)" class="banner warn small">{{ t('rd.unread_hint', { name: selected.delivery.rider_name }) }}
            <a v-if="selected.delivery.rider_phone" :href="'tel:' + selected.delivery.rider_phone">{{ selected.delivery.rider_phone }}</a></div>
          <div v-if="selected.delivery?.proof_at" class="row between" data-testid="proof-row"><span class="muted">{{ t('rd.proof') }}</span>
            <a :href="`/api/v1/merchant/orders/${selected.id}/proof`" target="_blank" rel="noopener">{{ t('rd.proof_view') }} · {{ whenText(selected.delivery.proof_at, selected.timezone) }}</a></div>
          <div v-if="selected.delivery?.fail_reason" class="banner bad">{{ selected.delivery.fail_reason }}</div>
          <div v-if="selected.bags" class="row between"><span class="muted">{{ t('bags') }}</span><b>{{ selected.bags }}</b></div>
          <div v-if="selected.cash" class="row between"><span class="muted">{{ t('collected') }}</span>
            <span>{{ money(selected.cash.amount_collected, selected.currency) }} · <span class="tag">{{ t('c.' + selected.cash.reconcile_status) }}</span></span></div>

          <div class="row wrap" v-if="selected.acceptance_status === 'pending' && can('order.handle')">
            <button class="btn primary grow big" data-guide="ord-accept" data-testid="order-accept" @click="act(selected, 'accept')">{{ t('accept') }}</button>
            <button class="btn danger big" @click="withReason(selected, 'reject')">{{ t('reject') }}</button>
          </div>
          <div class="stack" v-else-if="selected.acceptance_status === 'accepted'">
            <label class="field" v-if="canAssign(selected)" style="margin:0">
              <span>{{ selected.delivery ? t('reassign') : t('assign_rider') }}</span>
              <select :value="selected.delivery?.rider_id ?? 0" @change="assign(selected, $event)">
                <option :value="0">—</option>
                <option v-for="r in riders" :key="r.id" :value="r.id" :data-rider="r.username">{{ riderLabel(r) }}</option>
              </select>
            </label>
            <div v-else-if="notPackedYet(selected)" class="muted small" data-testid="assign-after-pack">{{ t('dsp.after_pack') }}</div>
            <button v-if="canUnassign(selected)" class="btn small" style="align-self:flex-start" data-testid="order-unassign" @click="unassign(selected)">{{ t('dsp.unassign') }}</button>
            <button v-if="selected.fulfillment_status === 'awaiting_handoff' && selected.delivery" class="btn primary" @click="act(selected, 'handoff')">{{ t('handoff_rider') }}</button>
            <button v-if="selected.fulfillment_status === 'awaiting_pickup'" class="btn primary" data-testid="handoff-pickup" @click="act(selected, 'handoff')">{{ t(selected.platform?.pickup === 'rider' ? 'po.o.rider_took' : 'handoff_customer') }}</button>
            <button v-if="canCancel(selected) && can('order.cancel')" class="btn danger" data-testid="cancel-order" data-guide="ord-cancel" @click="withReason(selected, 'cancel')">{{ t(selected.platform ? 'po.o.cancel' : 'cancel_order') }}</button>
            <button v-else-if="canCancel(selected)" class="btn need" :title="t('rp.need')" data-testid="cancel-locked" @click="cancelApproved(selected)">🔒 {{ t(selected.platform ? 'po.o.cancel' : 'cancel_order') }} · {{ t('ap.ask') }}</button>
            <template v-if="failed(selected)">
              <div class="banner warn">{{ t('failed_hint') }}</div>
              <div class="row wrap">
                <select :value="redeliverTo || selected.delivery?.rider_id || 0" :aria-label="t('choose_rider')" style="flex:1 1 160px" @change="redeliverTo = Number(($event.target as HTMLSelectElement).value)">
                  <option v-for="r in riders" :key="r.id" :value="r.id" :data-rider="r.username">{{ riderLabel(r) }}</option>
                </select>
                <button class="btn primary" @click="redeliver(selected)">{{ t('redeliver') }}</button>
              </div>
              <button class="btn danger" @click="closeFailed(selected)">{{ t('close_failed') }}</button>
            </template>
          </div>
        </div>
      </div>
      <div v-else-if="orders.length" class="detail card muted nopick">{{ t('pick_order') }}</div>
    </div>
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
    <RefundSheet v-if="refunding && selected" :order="selected" :branch-id="bid" @done="refunded" @close="refunding = false" />
    <OverpaidSheet v-if="overpaying && selected" :order-id="selected.id" :public-no="selected.public_no" :owed="selected.overpaid_owed ?? 0" :currency="selected.currency"
      :pay-type="selected.pay_type ?? ''" :method="selected.pay_method || selected.pay_type || ''" :branch-id="bid" @done="overpaidBack" @close="overpaying = false" />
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
    <ApproveDialog v-if="approving" :branch-id="bid" :perm="approving.perm" :what="approving.what" @approved="approved" @close="approving = null" />
    <OrderEditPanel v-if="editing" :key="'oe' + editing.id + '.' + editing.version" :order="editing" @close="editing = null" @saved="edited" />
  </div>
</template>

<style scoped>
.oe-acts { gap: 8px; align-items: flex-start; }
.oldaddr { margin-top: 4px; color: #6b7280; }
.oldaddr.marked { color: inherit; background: #fff1f0; border: 1px solid #f5c2bd; border-radius: 8px; padding: 6px 8px; }
.ord-brands { margin-bottom: 8px; }
.ottabs { display: flex; flex-wrap: wrap; gap: 6px; margin-bottom: 8px; }
.ottabs button { border: 1px solid var(--line); background: var(--card); border-radius: 999px; padding: 4px 12px; font: inherit; font-size: 13px; font-weight: 600; cursor: pointer; }
.ottabs button.on { border-color: var(--brand); color: var(--brand); }
.ottag { color: #fff; border: 0; }
.wsdot { display: inline-block; width: 9px; height: 9px; border-radius: 3px; margin-right: 5px; }
.paybox { position: fixed; left: 50%; top: 16vh; transform: translateX(-50%); width: min(440px, calc(100vw - 32px)); z-index: 41; }
.adjrow span:last-child { color: #8a5a12; text-align: end; }
.voidline > .grow > b, .voidline > .grow { text-decoration: line-through; color: var(--muted); }
.voidline .voidnote, .voidline :deep(*) { text-decoration: none; }
.voidnote { color: #b42318; text-decoration: none; display: inline-block; width: 100%; }
.voidnote a { margin-inline-start: 6px; }
.voidbtn { color: #b42318; border-color: #f1b4ae; }
.refunds { border-top: 1px dashed var(--line); padding-top: 8px; }
.vdone-mask { position: fixed; inset: 0; background: rgba(0,0,0,.35); z-index: 30; display: flex; align-items: center; justify-content: center; padding: 16px; }
.vdone { width: min(440px, 100%); }
.vdone textarea { width: 100%; font: inherit; }
.cp-tag { cursor: pointer; border: 1px solid currentColor; }
.desk { display: grid; grid-template-columns: minmax(280px, 380px) 1fr; gap: 14px; align-items: start; }
.list { display: flex; flex-direction: column; gap: 10px; }
.ord { text-align: start; cursor: pointer; width: 100%; }
.onfind { display: flex; flex-direction: column; gap: 6px; }
.onfind input { width: 100%; }
.onhit { display: flex; flex-direction: column; align-items: flex-start; gap: 2px; text-align: start; padding: 8px 10px; border: 1px solid var(--line); border-radius: 10px; background: var(--card, #fff); cursor: pointer; font-variant-numeric: tabular-nums; }
.onhit.sel { border-color: var(--brand); }
.ordtools { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; margin-bottom: 8px; }
.ordtools input { flex: 1; min-width: 160px; }
.oseq { font-size: 1.35em; font-weight: 800; margin-inline-end: 8px; }
.oseq.gone { text-decoration: line-through; opacity: .55; }
.ord.sel { border-color: var(--brand); box-shadow: 0 0 0 2px var(--brand-soft); }
.ord.pend { border-inline-start: 5px solid var(--warn); }
.detail { position: sticky; top: calc(var(--shell-top, 0px) + 14px); max-width: 640px; }
.nopick { text-align: center; padding: 48px 16px; }
.tag.addon { background: #fff1e0; color: #b45309; border-color: #f5c48a; }
.addonbar { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.bhead { display: flex; flex-wrap: wrap; align-items: baseline; gap: 2px 6px; font-size: 12.5px; color: var(--muted); padding: 4px 0 2px; border-bottom: 1px dashed var(--line); }
.bhead.add b { color: #b45309; }
.backlist { display: none; align-self: flex-start; }
/* on a phone the list and the order take turns on the screen */
@media (max-width: 767px) {
  .desk { grid-template-columns: 1fr; } .detail { position: static; max-width: none; }
  .desk.picked .list, .nopick { display: none; }
  .backlist { display: inline-flex; margin: -4px 0 -6px -4px; }
}
.guidecard { display: flex; gap: 10px; align-items: center; background: #fff7e8; border: 1px solid #f0c98d; color: #5c1a0f; border-radius: 12px; padding: 12px 14px; margin-bottom: 12px; text-decoration: none; font-size: 14.5px; }
.guidecard b { color: #8c2214; white-space: nowrap; }
</style>
