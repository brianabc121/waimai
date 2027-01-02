<script setup lang="ts">
// One order as its customer sees it: where it is, what can be done about it
// (cancel, ask for a refund, call, order again, review), what was paid, and
// where it goes. Anyone holding the link sees it; the list needs a login.
import AddrText from './AddrText.vue'
import { addrText } from '../place'
import { storePath } from '../site'
import { orderNoteText } from '../notes'
import ItemRows from './ItemRows.vue'
import { savedRows } from '../itemRows'
import { customerWords } from '../itemWords'
import LangButton from './LangButton.vue'
import { computed, defineAsyncComponent, nextTick, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, api, get, post } from '../api'
import { contactName, contactPhone } from '../addresses'
import { prettyPhone } from '../dial'
import { loadCustomer } from '../customer'
import { locale, money, pick, reasonText, setLocale, t, whenText, mn, sn } from '../i18n'
import { useLive } from '../live'
import { closedStatus, finished as isFinished, orderAgain, shortStamp, stamp } from '../orders'
import type { Order, OrderReview } from '../types'
import { tagOrders, type TagOrder } from '../plaza'
import './storeStrings'
import TotalsTable from './TotalsTable.vue'
import ChangeLine from './ChangeLine.vue'
import CustomerFrame from './me/CustomerFrame.vue'
import { couponTitle, lastDay } from '../coupons'
import '../voids'
import { wasTotal } from '../wasTotal'
import ServiceOrderCard from './service/ServiceOrderCard.vue'
import ParcelOrderCard from './parcel/ParcelOrderCard.vue'
import OrderCardsBox from './service/OrderCardsBox.vue'
import './service/svcStrings2'
import '../orderKind'
import '../groupOrderStrings'
import '../riderChat'
import { addonErr, batchTitle, pendingAddon } from '../addon'
import { SELF_EDITS, endText, selfEditState } from '../orderEditCustomer'
import { fieldName } from '../orderFields'
import { valueText } from '../orderEdit'
import { copyCard as copyOrderCard } from '../cardClip'
import { orderNoText } from '../orderNo'
import '../orderNoWords'
import GroupEntry from './groups/GroupEntry.vue'
import { seqText } from '../seq'
import '../riderSwap'
import '../seqWords'
import { clock, failNow, waitEnd, waitedMinutes } from '../deliveryFail'
import { useNow } from '../now'
import { serverNow } from '../serverClock'
import { newDraft, reviewParts, starWord } from '../review'
import ReviewStars from './review/ReviewStars.vue'
import './review/reviewStrings'

// The "contact store" entry shows only where chat is set up.

// Only customers whose order is on its way download the map.
const TrackRider = defineAsyncComponent(() => import('./TrackRider.vue'))
// Only those who change their order download the sheet.
const CustomerEditSheet = defineAsyncComponent(() => import('./CustomerEditSheet.vue'))
// Only those who review, or delete their review, download these.
const ReviewSheet = defineAsyncComponent(() => import('./review/ReviewSheet.vue'))
const ReviewRemoveSheet = defineAsyncComponent(() => import('./review/ReviewRemoveSheet.vue'))
// Only orders of a store's 拼单 download its card (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ21–SJ24, SJ45).
const OrderRun = defineAsyncComponent(() => import('./runs/OrderRun.vue'))
// Only orders a friend may pay, or pays, download this (docs/PAY_FOR_ME_DESIGN.md §4).
const OrderFriendPay = defineAsyncComponent(() => import('./payfor/OrderFriendPay.vue'))

const props = defineProps<{ token: string }>()
const router = useRouter()
const route = useRoute()
const order = ref<Order | null>(null)
const missing = ref(false)
const error = ref('')

async function load() {
  try {
    const o = await get<Order>(`/customer/orders/${props.token}`)
    // Never let a slower, older response overwrite a newer state.
    if (!order.value || o.version >= order.value.version) order.value = o
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) missing.value = true
    throw e
  }
}
const { online } = useLive(() => `/customer/orders/${props.token}/events`, load, {
// a booking's times and a group order's others change by the clock and with no hint for this order
// who looked at a request to pay it is told with no hint either
quiet: true, told: () => order.value?.kind === 'goods' && !order.value.run && !order.value.friend_pay?.ask })

const reread = () => void load().catch(() => undefined)
// it waits for a friend to pay: nobody at the store has it yet
const waitsFriend = computed(() => !!order.value?.awaiting_payer && !!order.value.friend_pay && !closedStatus(order.value.display_status))

const status = computed(() => order.value?.display_status ?? '')
// a service order has its own top (docs/ORDER_KIND_DESIGN.md §7.3)
const isSvc = computed(() => order.value?.kind === 'service' && !!order.value.service)
// a parcel order too (docs/PARCEL_DESIGN.md §4.9): its lines are charges
const isParcel = computed(() => order.value?.kind === 'parcel' && !!order.value.parcel)
const steps = computed(() => order.value?.service_type === 'pickup'
  ? ['pending_acceptance', 'preparing', 'ready_for_pickup', 'picked_up']
  : ['pending_acceptance', 'preparing', 'awaiting_rider', 'out_for_delivery', 'delivered'])
const stepIndex = computed(() => {
  const s = status.value
  return steps.value.indexOf(s === 'rider_arrived' || s === 'delivery_failed' ? 'out_for_delivery' : s === 'scheduled' ? 'preparing' : s)
})
const closed = computed(() => closedStatus(status.value))
// a service order is finished when it is paid (svc_done)
const finished = computed(() => isFinished(status.value) || status.value === 'svc_done')
const onTheWay = computed(() => !!order.value?.delivery && ['out_for_delivery', 'rider_arrived'].includes(status.value))
// ---- a delivery that did not reach them (docs/DELIVERY_FAIL_DESIGN.md §4.2, mockup 02) ----
// the rider waiting at the door, then the delivery failed: the order is not
// closed, the store will call; the customer says they are in, or changes the
// address. Cancelling stays the store's.
const failed = computed(() => status.value === 'delivery_failed' && order.value?.service_type === 'delivery')
const now = useNow(1000)
const waitUntil = computed(() => onTheWay.value ? waitEnd(order.value?.delivery) : null)
const waitHint = computed(() => {
  if (waitUntil.value == null) return ''
  // against the server's clock, which wrote the time (serverClock.ts)
  const left = waitUntil.value - serverNow(now.value)
  if (left <= 0) return t('sb.c.wait_over')
  const time = new Date(waitUntil.value).toLocaleTimeString('en-GB', { timeZone: order.value?.timezone, hour: '2-digit', minute: '2-digit' })
  return t('sb.c.wait_hint', { time, left: clock(left) })
})
// the rider's reason, or the outside courier's that brought it back (§4.5)
const failWhy = computed(() => {
  const c = order.value ? failNow(order.value)?.code : ''
  return t('sb.c.why', { why: t('sb.c.code.' + (c || 'other')) })
})
const failWaited = computed(() => failed.value ? waitedMinutes(order.value?.delivery) : 0)
// the rider's vehicle broke down and another takes the order over (docs/RIDER_SWAP_DESIGN.md §4.6): who, and the new time
const swapping = computed(() => { const s = order.value?.swap; return s?.status === 'going' && s.mode === 'meet' && onTheWay.value ? s : null })
const swapTaken = computed(() => { const s = order.value?.swap; return s?.status === 'done' && s.mode === 'meet' && onTheWay.value ? s : null })
// its food was spoiled on the way and the store makes it again (§4.9), till it is out again
// (an order cancelled or finished meanwhile is not being made: its page said
// "cancelled" with "the store is making it again" under it, review 21f1e0c F01-12)
const remaking = computed(() => {
  const s = order.value?.swap, f = order.value?.fulfillment_status
  return s?.mode === 'remake' && (f === 'none' || f === 'awaiting_handoff') && !closed.value && !finished.value ? s : null
})
const clockOf = (at: string) => new Date(at).toLocaleTimeString('en-GB', { timeZone: order.value?.timezone, hour: '2-digit', minute: '2-digit' })
// "I'm in": once every 10 minutes (§4.2, Q5)
const ASK_EVERY = 10 * 60000
const askedAt = computed(() => order.value?.redeliver_asked_at ? Date.parse(order.value.redeliver_asked_at) : 0)
// counted on the server's clock, which wrote when they asked: on a phone 12
// minutes fast the wait was over at once, on a slow one it lasted 22 (F01-13)
const askLeft = computed(() => askedAt.value ? askedAt.value + ASK_EVERY - serverNow(now.value) : 0)
const askBusy = ref(false)
async function askAgain() {
  askBusy.value = true; error.value = ''
  try { order.value = await post<Order>(`/customer/orders/${props.token}/redeliver`, {}) } catch (e) {
    const left = e instanceof ApiError && e.code === 'ASKED_ALREADY' ? Number((e.details as { left?: number } | undefined)?.left ?? 0) : 0
    error.value = left ? t('sb.c.asked_already', { n: Math.max(1, Math.ceil(left / 60)) }) : (e as Error).message
  }
  askBusy.value = false
}
// a failed delivery closed with some of what was paid kept (SB3): said with why
const keptText = computed(() => order.value?.fail_kept ? ' · ' + t('sb.c.kept', { s: money(order.value.fail_kept, order.value.currency) }) : '')
const hint = computed(() => closed.value ? (order.value?.close_reason ? `${t('reason')}: ${reasonText(order.value.close_reason)}${keptText.value}` : t('od.h.closed') + keptText.value)
  : finished.value ? t('od.thanks') : failed.value ? failWhy.value : waitHint.value || t('od.h.' + status.value))

// An order split into baskets is listed basket by basket.
const multi = computed(() => !!order.value?.items.some(i => i.basket > 1))
const sorted = computed(() => [...(order.value?.items ?? [])].sort((a, b) => a.basket - b.basket || a.batch_seq - b.batch_seq || a.id - b.id))
const store = computed(() => order.value?.store)
const storeName = computed(() => store.value ? sn(store.value) : '')

// ---- back ----
// From the list, back returns to it. Someone who came another way (right
// after ordering, or from a texted link) goes to their orders when logged in,
// to the store otherwise; the page is never a dead end.
async function back() {
  const from = String(window.history.state?.back ?? '')
  if (from.startsWith('/orders')) { router.back(); return }
  if (await loadCustomer()) router.replace('/orders')
  else if (store.value) router.replace(storePath(store.value.slug))
  else if (from) router.back()
  else router.replace('/')
}

// ---- the review of a finished order (docs/STORE_REVIEW_DESIGN.md §4.1, §4.2) ----
// One review an order, never changed once sent. Its writer may delete it:
// it does not come back, and the order is not reviewed again.
const review = ref<OrderReview | null>(null)
// what is being written; it outlives the sheet, so closing it loses nothing
const draft = reactive(newDraft())
const rvOpen = ref(false)
const rmOpen = ref(false)
const reviewCard = ref<HTMLElement>()
// a word at the foot of the screen after sending or deleting
const tip = ref('')
function say(text: string) { tip.value = text; setTimeout(() => { if (tip.value === text) tip.value = '' }, 2600) }
watch(finished, async on => {
  if (!on) return
  review.value = await get<OrderReview>(`/customer/orders/${props.token}/review`).catch(() => null)
  // "review" on a card of the list opens the sheet straight away
  if (route.query.review && review.value?.can_review) { rvOpen.value = true; await nextTick(); reviewCard.value?.scrollIntoView({ block: 'center' }) }
}, { immediate: true })
// "晒一晒" (docs/FEED_PLAZA_DESIGN.md §15): a finished order of a store
// whose city's plaza is open goes into a post with its store and products
const share = ref<TagOrder | null>(null)
watch(finished, async on => {
  if (!on || !order.value) return
  const no = order.value.order_no
  share.value = (await tagOrders().catch(() => [])).find(o => o.order_no === no && o.open) ?? null
}, { immediate: true })
const shareIt = () => { if (share.value) void router.push({ path: '/plaza/write', query: { order: share.value.order_no, city: String(share.value.plaza_id) } }) }
// a star on the order's page opens the sheet with that star chosen
function quickRate(n: number) { draft.rating = n; rvOpen.value = true }
function reviewSent(st: OrderReview) {
  review.value = st; rvOpen.value = false
  if (st.review) say(t('rv.sent'))
}
function reviewRemoved(st: OrderReview) {
  review.value = st; rmOpen.value = false
  say(t('rv.removed'))
}
const reviewParts_ = computed(() => review.value?.review ? reviewParts(review.value.review) : [])
// what was bought and when it was finished, for the head of the sheet
const reviewAbout = computed(() => {
  const o = order.value
  if (!o) return ''
  const names = [...new Set(o.items.filter(i => i.prep_status !== 'cancelled').map(i => mn(i)))]
  const what = names.slice(0, 2).join(' · ') + (names.length > 2 ? ' …' : '')
  const when = o.completed_at ? t('rv.done_on', { d: shortStamp(o.completed_at, o.timezone) }) : ''
  return [what, when].filter(Boolean).join(' · ')
})

// ---- cancel, refund request, order again ----
async function cancel() {
  if (!confirm(t('cancel_confirm'))) return
  error.value = ''
  try { order.value = await post<Order>(`/customer/orders/${props.token}/cancel`) }
  catch (e) { error.value = (e as Error).message }
}

const reasons = ['wrong_item', 'missing_item', 'quality', 'late', 'not_received', 'changed_mind', 'other']
const as = reactive({ open: false, reason: '', detail: '', busy: false, error: '' })
// The store takes requests on goods orders it accepted, for 7 days after
// ordering; service and parcel orders have their own pages.
const canAftersale = computed(() => !!order.value && (order.value.kind ?? 'goods') === 'goods' && order.value.acceptance_status === 'accepted' && !order.value.aftersale &&
  order.value.display_status !== 'delivery_failed' &&
  Date.now() - new Date(order.value.created_at).getTime() < 7 * 86400000)
watch(canAftersale, on => { if (on && route.query.aftersale) as.open = true }, { immediate: true })
async function sendAftersale() {
  if (!as.reason || (as.reason === 'other' && !as.detail.trim())) { as.error = t(as.reason ? 'as.detail_ph' : 'as.reason'); return }
  as.busy = true; as.error = ''
  try {
    order.value = await post<Order>(`/customer/orders/${props.token}/aftersale`, { reason: as.reason, detail: as.detail })
    as.open = false
  } catch (e) { as.error = (e as Error).message }
  as.busy = false
}

const againBusy = ref(false)
async function again() {
  againBusy.value = true; error.value = ''
  try { const note = await orderAgain(router, props.token); if (note) window.alert(note) }
  catch (e) { error.value = (e as Error).message }
  againBusy.value = false
}

// ---- how it looks ----
// A drawing for where the order is, the count of things in it and the icons of
// the actions (24×24 paths).
const ICONS = {
  clock: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM12 7.500V12l3 2',
  bowl: 'M4 11.500h16a8 8 0 0 1-16 0zM9 4.500c-.8.9.8 1.7 0 2.600M12 4.500c-.8.9.8 1.700 0 2.600M15 4.500c-.8.9.8 1.700 0 2.600',
  bag: 'M5.500 8.500h13l-1 11.500h-11zM9 8.500V7a3 3 0 0 1 6 0v1.500',
  ride: 'M3.500 16.500a2.500 2.500 0 1 0 5 0 2.500 2.500 0 0 0-5 0zM15.500 16.500a2.500 2.500 0 1 0 5 0 2.500 2.500 0 0 0-5 0zM8.500 16.500h7M13.500 6.500h3l2.500 7.500M6 10h5l2.200 6.500',
  done: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM8 12.300l2.800 2.800 5.200-5.600',
  shut: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM9 9l6 6M15 9l-6 6',
  back: 'M4.500 12a7.500 7.500 0 1 0 2.200-5.300M4.500 4.500v3.700h3.700',
  phone: 'M6 3.500h3l1.500 4-2 1.300a10.500 10.500 0 0 0 6.700 6.700l1.300-2 4 1.500v3a1.500 1.500 0 0 1-1.600 1.500A16.500 16.500 0 0 1 4.500 5.100 1.500 1.500 0 0 1 6 3.500z',
  chat: 'M4.500 6.500A2.500 2.500 0 0 1 7 4h10a2.500 2.500 0 0 1 2.500 2.500v7A2.500 2.500 0 0 1 17 16h-5l-4.500 4v-4H7a2.500 2.500 0 0 1-2.500-2.500zM8.500 10h.01M12 10h.01M15.500 10h.01',
  again: 'M19.500 12a7.500 7.500 0 0 1-13.200 4.900M4.500 12a7.500 7.500 0 0 1 13.200-4.900M18 3.500v3.700h-3.700M6 20.500v-3.700h3.700',
}
const stateIcon = computed(() => {
  const s = status.value
  if (closed.value) return ICONS.shut
  if (finished.value) return ICONS.done
  if (failed.value) return ICONS.back
  if (s === 'preparing' || s === 'scheduled') return ICONS.bowl
  if (s === 'awaiting_rider' || s === 'ready_for_pickup') return ICONS.bag
  if (s === 'out_for_delivery' || s === 'rider_arrived') return ICONS.ride
  return ICONS.clock
})
// what the store took off and gave back (docs/VOID_ITEM_DESIGN.md §8.6)
const lastVoid = computed(() => (order.value?.voids ?? []).slice(-1)[0] ?? null)
const firstTotal = computed(() => order.value ? wasTotal(order.value.voids, order.value.totals.total) : null)
const itemCount = computed(() => order.value?.items.reduce((n, i) => n + i.qty, 0) ?? 0)

// ---- adding dishes (docs/ADD_ON_ORDER_DESIGN.md §8) ----
const canAdd = computed(() => !!order.value?.addon?.open && order.value.addon.customer_left > 0 && !order.value.addon.pending && !!store.value)
const waitingAdd = computed(() => order.value ? pendingAddon(order.value) : null)
// the last add-on the store turned down or let drop, said once under the state
const droppedAdd = computed(() => {
  const bs = order.value?.batches ?? []
  const last = bs[bs.length - 1]
  return last && last.seq > 1 && (last.status === 'rejected' || last.status === 'expired') ? last : null
})
const grouped = computed(() => (order.value?.batches ?? []).filter(b => b.status === 'accepted').length > 1)
const addMins = computed(() => waitingAdd.value?.expires_at ? Math.max(1, Math.ceil((new Date(waitingAdd.value.expires_at).getTime() - Date.now()) / 60000)) : 0)
function addDishes() { router.push({ path: storePath(store.value!.slug), query: { append: props.token } }) }
async function withdraw() {
  error.value = ''
  try { order.value = await api<Order>('DELETE', `/customer/orders/${props.token}/append/${waitingAdd.value!.seq}`) }
  catch (e) { error.value = addonErr(e) }
}

// ---- changing the address or phone (docs/ORDER_EDIT_DESIGN.md §7) ----
const selfEdit = computed(() => order.value ? selfEditState(order.value) : '')
const editing = ref(false)
const editNote = ref('')
const changeReq = computed(() => order.value?.change_request ?? null)
const waitingChange = computed(() => changeReq.value?.status === 'pending' ? changeReq.value : null)
// the latest request the store turned down or that lapsed, said while the order goes on
const endedChange = computed(() => changeReq.value && ['rejected', 'expired'].includes(changeReq.value.status) && !closed.value && !finished.value ? changeReq.value : null)
const changeMins = computed(() => waitingChange.value ? Math.max(1, Math.ceil((new Date(waitingChange.value.expires_at).getTime() - Date.now()) / 60000)) : 0)
const changeAddr = computed(() => !!waitingChange.value?.fields.some(f => f.field === 'address_line'))
function selfSaved(o: Order, text: string) {
  editing.value = false
  if (o.version >= (order.value?.version ?? 0)) order.value = o
  // a request has its own card; a change that counted at once is said here a moment
  if (o.change_request?.status === 'pending') return
  editNote.value = text
  setTimeout(() => { if (editNote.value === text) editNote.value = '' }, 4000)
}
async function withdrawChange() {
  error.value = ''
  try { order.value = await api<Order>('DELETE', `/customer/orders/${props.token}/change-request`) }
  catch (e) { error.value = (e as Error).message }
}

// "copy card" (docs/CARD_MESSAGE_DESIGN.md §6.6): the order as a card; the
// link in the text is /orders?no=, never this page's own address
function copyCard() {
  const o = order.value!, name = o.brand_name || storeName.value
  // the card goes by the order number (docs/ORDER_NO_DESIGN.md §5.2, §6.1)
  void copyOrderCard({ card: { k: 'order', id: 0, n: o.order_no }, name: orderNoText(o.order_no), store: name || undefined, slug: store.value?.slug },
    t('cc.order', { store: name, no: orderNoText(o.order_no) }))
}
const copied = ref(false)
async function copyNo() {
  // the order number, 20 digits without the spaces (docs/ORDER_NO_DESIGN.md §6.1)
  try { await navigator.clipboard.writeText(order.value!.order_no || order.value!.public_no); copied.value = true; setTimeout(() => (copied.value = false), 1500) } catch { /* no clipboard */ }
}
</script>

<template>
  <div class="od warm" data-testid="order-page">
   <CustomerFrame active="orders">
    <!-- the red bar of every customer page; on an iPad or a computer the red
         bar above (CustomerNav) takes its place and this is the heading -->
    <header class="od-bar">
      <button class="od-back" :aria-label="t('back')" data-testid="order-back" @click="back">
        <svg class="rtl-flip" viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M15 5l-7 7 7 7" /></svg></button>
      <b>{{ t('ol.detail') }}</b>
      <span class="od-lang"><LangButton /></span>
    </header>

    <div v-if="missing" class="od-wrap"><div class="banner bad">{{ t('not_found') }}</div></div>
    <div v-else-if="!order" class="od-wrap muted">{{ t('loading') }}</div>
    <div v-else class="od-wrap">
      <div class="od-cols">
        <div class="od-col">
          <!-- where it is, and what can be done about it -->
          <ParcelOrderCard v-if="isParcel" :order="order" :token="token" :chat="true" @changed="order = $event" />
          <template v-else>
          <ServiceOrderCard v-if="isSvc" :order="order" :token="token" :chat="true" @changed="order = $event" />
          <OrderCardsBox v-if="isSvc && ['pending', 'booked', 'arrived', 'in_service'].includes(order.service!.status)" :token="token" :name="order.customer_name" />
          <OrderFriendPay v-else-if="waitsFriend" :order="order" :token="token" :store="order.brand_name || storeName" :open="!!route.query.ask" @changed="order = $event" @moved="reread" @cancel="cancel" />
          <section v-else class="od-card od-now" :class="{ closed, done: finished }" data-testid="order-state">
            <div class="od-state">
              <span class="od-stateic" aria-hidden="true"><svg viewBox="0 0 24 24" width="28" height="28" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path :d="stateIcon" /></svg></span>
              <div class="od-title">
                <div class="od-tline">
                  <h1 data-testid="status">{{ finished ? t('od.done_title') + ' · ' : '' }}{{ failed ? t('sb.c.failed') : waitUntil != null ? t('sb.c.waiting') : swapping ? t('jj.c.swapping') : t('s.' + status) }}</h1>
                  <span class="paid" :class="order.payment_status === 'paid' ? 'ok' : 'warn'" data-testid="state-paid">{{ t(order.payment_status) }}</span>
                </div>
                <p data-testid="state-hint">{{ hint }}</p>
                <p v-if="swapping" class="od-sched" data-testid="swap-line">{{ t('jj.c.kind.' + (swapping.kind || 'other')) }} · {{ t('jj.c.sent', { name: swapping.to_name }) }}<template v-if="swapping.eta_drop">
                  · {{ swapping.late_minutes > 0 ? t('jj.c.eta', { time: clockOf(swapping.eta_drop), n: swapping.late_minutes }) : t('jj.c.eta_ontime', { time: clockOf(swapping.eta_drop) }) }}</template></p>
                <p v-else-if="swapTaken" class="od-sched" data-testid="swap-taken">{{ t('jj.c.taken', { name: swapTaken.to_name }) }}</p>
                <p v-else-if="remaking" class="od-sched" data-testid="swap-remake">{{ t('jj.c.kind.' + (remaking.kind || 'other')) }} · {{ t('jj.c.remaking') }}</p>
                <p v-if="failWaited" class="od-sched" data-testid="fail-waited">{{ t('sb.c.waited', { n: failWaited }) }}</p>
                <p v-if="order.scheduled_for" class="od-sched" data-testid="scheduled">{{ t(order.service_type === 'delivery' ? 'deliver_at' : 'pickup_at') }} {{ whenText(order.scheduled_for, order.timezone) }}</p>
                <!-- a group order of a group customers made: the way back to who owes what (docs/USER_GROUP_DESIGN.md §11.2) -->
                <router-link v-if="order.group_cart_id" class="od-sched" :to="`/group-orders/${order.group_cart_id}`" data-testid="od-gorder">🛒 {{ t('ug.go.title') }} · {{ t('ug.go.back_to') }} ›</router-link>
              </div>
              <!-- the store's number of the day is the pickup number; a delivery has none to show (docs/ORDER_SEQ_DESIGN.md §5.3) -->
              <div v-if="(order.service_type === 'pickup' || order.service_type === 'dine_in') && !closed && !finished && !order.run" class="od-code" data-testid="pickup-seq">
                <small>{{ t('sq.pickup_no') }}</small><b v-if="order.day_seq">{{ seqText(order) }}</b><span v-else class="wait">{{ t('sq.pickup_wait') }}</span>
              </div>
            </div>
            <ol v-if="!closed && !finished" class="steps">
              <li v-for="(s, i) in steps" :key="s" :class="{ done: i < stepIndex, cur: i === stepIndex, bad: failed && i === stepIndex }">
                <span class="dot"><svg v-if="i < stepIndex" viewBox="0 0 24 24" width="10" height="10" fill="none" stroke="currentColor" stroke-width="3.4" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12.500l4.500 4.500L19 7.500" /></svg></span>
                <span class="lbl">{{ failed && i === stepIndex ? t('sb.c.step') : t('s.' + s) }}</span></li>
            </ol>
            <div v-if="onTheWay" class="od-rider">
              <span class="ava"><svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path :d="ICONS.ride" /></svg></span>
              <span class="grow"><small>{{ t('rider') }}</small><b>{{ order.delivery!.rider_name }}</b></span>
              <a v-if="order.delivery!.rider_phone" :href="'tel:' + order.delivery!.rider_phone">{{ order.delivery!.rider_phone }}</a>
            </div>
            <!-- the actions: outlined, ordering again in solid red -->
            <div v-if="failed && askLeft > 0" class="od-asked" data-testid="fail-asked">{{ t('sb.c.asked', { time: new Date(askedAt).toLocaleTimeString('en-GB', { timeZone: order.timezone, hour: '2-digit', minute: '2-digit' }) }) }}</div>
            <div class="od-acts" data-testid="order-actions">
              <button v-if="failed" class="btn act primary" data-testid="act-redeliver" :disabled="askBusy || askLeft > 0" @click="askAgain">
                <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path :d="ICONS.again" /></svg>{{ t('sb.c.again') }}</button>
              <button v-if="failed && selfEdit === 'open'" class="btn act" data-testid="act-fail-edit" @click="editing = true">
                <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path :d="ICONS.bag" /></svg>{{ t('sb.c.change') }}</button>
              <button data-help="od-cancel" v-if="status === 'pending_acceptance'" class="btn act" data-testid="act-cancel" @click="cancel">
                <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path :d="ICONS.shut" /></svg>{{ t('cancel_order') }}</button>
              <button data-help="od-aftersale" v-if="canAftersale" class="btn act" data-testid="act-aftersale" @click="as.open = true">
                <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path :d="ICONS.back" /></svg>{{ t('as.apply') }}</button>
              <a v-if="onTheWay && order.delivery?.rider_phone" class="btn act" :class="{ primary: waitUntil != null }" data-testid="act-rider" :href="'tel:' + order.delivery.rider_phone">
                <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path :d="ICONS.phone" /></svg>{{ t(waitUntil != null ? 'sb.c.call_rider' : 'od.call_rider') }}</a>
              <router-link v-if="order.rider_chat" class="btn act" data-testid="act-rider-chat" :to="`/chat/rider/${token}`">
                <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path :d="ICONS.chat" /></svg>{{ t(order.rider_chat.open ? 'rc.title' : 'rc.history') }}<i v-if="order.rider_chat.unread" class="od-num" data-testid="act-rider-unread">{{ order.rider_chat.unread > 99 ? '99+' : order.rider_chat.unread }}</i></router-link>
              <router-link data-help="od-chat" v-if="store" class="btn act" data-testid="act-chat" :to="`/chat/${store.slug}`">
                <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path :d="ICONS.chat" /></svg>{{ t('ch.contact_store') }}</router-link>
              <button v-if="!failed" class="btn act primary" data-testid="act-again" :disabled="againBusy" @click="again">
                <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path :d="ICONS.again" /></svg>{{ t('ol.again') }}</button>
            </div>
          </section>
          </template>

          <div v-if="!online" class="banner warn">{{ t('offline') }}</div>
          <div v-if="error" class="banner bad">{{ error }}</div>

          <!-- a friend may pay what is left of it, or did -->
          <OrderFriendPay v-if="order.friend_pay && !waitsFriend" :order="order" :token="token" :store="order.brand_name || storeName" :open="!!route.query.ask" @changed="order = $event" @moved="reread" />

          <!-- a store's 拼单: its 取餐号, where it is, and paying first -->
          <OrderRun v-if="order.run" :order="order" :token="token" @update="o => { if (!order || o.version >= order.version) order = o }" />

          <button data-help="od-addon" v-if="canAdd" class="od-card od-add" data-testid="act-addon" @click="addDishes">
            <b>{{ t('ao.c.add') }}</b><span>{{ t(order.service_type === 'pickup' ? 'ao.c.hint_p' : 'ao.c.hint_d') }}</span>
            <small v-if="(order.addon?.customer_left ?? 0) < 3">{{ t('ao.c.left', { n: order.addon?.customer_left ?? 0 }) }}</small>
          </button>
          <section v-if="waitingAdd" class="od-card od-addwait" data-testid="addon-waiting">
            <div class="od-head"><h2>{{ batchTitle(waitingAdd.seq) }} · {{ t('ao.st.pending') }}</h2>
              <button class="btn small" data-testid="addon-withdraw" @click="withdraw">{{ t('ao.c.withdraw') }}</button></div>
            <div v-for="(l, i) in waitingAdd.lines" :key="i" class="od-line"><span><span v-if="l.gift" class="gift-tag">{{ t('gf.tag') }}</span>{{ mn(l) }} ×{{ l.qty }}</span><span>{{ money(l.line_total, order.currency) }}</span></div>
            <p class="muted small">{{ money(waitingAdd.total_before ?? 0, order.currency) }} → <b>{{ money(waitingAdd.total_after ?? 0, order.currency) }}</b> ·
              {{ t('ao.c.wait_note', { n: addMins }) }}</p>
          </section>
          <div v-if="editNote" class="banner ok" data-testid="self-edit-done">{{ editNote }}</div>
          <section v-if="waitingChange" class="od-card od-chwait" data-testid="change-request-card">
            <div class="od-head"><h2>{{ t(changeAddr ? 'oe.c.rq.head_addr' : 'oe.c.rq.head') }}</h2>
              <span class="od-left" data-testid="change-request-card-left">⏱ {{ t('oe.c.rq.left', { n: changeMins }) }}</span></div>
            <p v-for="d in waitingChange.fields" :key="d.field" class="od-chline" data-testid="change-request-card-diff"><span class="muted">{{ fieldName(d.field) }}</span>
              <b>{{ valueText(d.field, d.to, order.timezone) }}</b></p>
            <p v-if="waitingChange.money" class="od-chline" data-testid="change-request-card-money">
              <span class="muted">{{ t(waitingChange.money.fee_to > waitingChange.money.fee_from ? 'oe.c.farther' : 'oe.c.nearer') }}</span>
              {{ t('oe.c.fee_move', { from: money(waitingChange.money.fee_from, order.currency), to: money(waitingChange.money.fee_to, order.currency),
                t0: money(waitingChange.money.total_from, order.currency), t1: money(waitingChange.money.total_to, order.currency) }) }}</p>
            <p class="muted small">{{ t('oe.c.rq.note') }}</p>
            <div class="od-chfoot"><button class="btn small" data-testid="change-request-withdraw" @click="withdrawChange">{{ t('oe.c.rq.withdraw') }}</button></div>
          </section>
          <div v-else-if="endedChange" class="banner warn" data-testid="change-request-ended">{{ t(endedChange.status === 'rejected' ? 'oe.c.rq.rejected' : 'oe.c.rq.expired', { r: endText(endedChange) }) }}</div>
          <div v-else-if="droppedAdd" class="banner warn" data-testid="addon-dropped">{{ batchTitle(droppedAdd.seq) }} · {{ t('ao.st.' + droppedAdd.status) }}<template v-if="droppedAdd.reject_reason">（{{ droppedAdd.reject_reason }}）</template></div>

          <div v-if="lastVoid" class="banner warn" data-testid="void-banner">{{ t('vd.c.banner', { n: lastVoid.qty, dish: lastVoid.name, r: lastVoid.reason, s: money(lastVoid.total_before - lastVoid.total_after, order.currency) }) }}</div>
          <div v-if="order.refunded" class="banner info" data-testid="refund-banner">{{ t('vd.c.refund', { s: money(order.refunded, order.currency) }) }}</div>

          <router-link v-if="order.gift" to="/me/coupons" class="od-gift" data-testid="order-gift">
            <span class="ic">🎁</span>
            <span class="grow"><b>{{ t('cp.gift', { what: couponTitle(order.gift, order.gift.currency) }) }}</b>
              <span>{{ t('cp.gift_sub', { store: pick(order.gift.store_name, order.gift.store_name_en) || t('cp.all_stores'), d: lastDay(order.gift.expires_at) }) }}</span></span>
            <span class="chev"><span class="rtl-flip">›</span></span>
          </router-link>

          <GroupEntry v-if="store && !['cancelled', 'rejected'].includes(status)" :slug="store.slug" kind="order" />

          <TrackRider v-if="onTheWay" :token="token" />

          <section v-if="order.aftersale" class="od-card od-as" data-testid="aftersale" :data-status="order.aftersale.status">
            <div class="od-head"><h2>{{ t('as.' + order.aftersale.status) }}</h2><span class="muted small">{{ stamp(order.aftersale.created_at, order.timezone) }}</span></div>
            <p><span class="muted">{{ t('as.yours') }}：</span>{{ t('as.r.' + order.aftersale.reason) }}<template v-if="order.aftersale.detail"> · {{ order.aftersale.detail }}</template></p>
            <p v-if="order.aftersale.reply" class="od-reply" data-testid="aftersale-reply"><span class="muted">{{ t('as.reply') }}：</span>{{ order.aftersale.reply }}</p>
            <p v-if="order.aftersale.status === 'open'" class="muted small">{{ t('as.wait') }}</p>
          </section>

          <!-- the one review of this order: asked for, written (never changed), or deleted (never written again) -->
          <section v-if="review?.can_review" ref="reviewCard" class="od-card od-rate od-ask rvx" data-testid="review-card">
            <div class="od-line" data-testid="rate-quick">
              <span class="ask">{{ t('od.satisfied') }}</span>
              <ReviewStars pick :value="draft.rating" :size="26" :gap="6" :label="t('od.satisfied')" @pick="quickRate" />
            </div>
            <p class="muted small" data-testid="review-hint">{{ t('rv.tap') }}<template v-if="review.days_left"> · {{ t('rv.days_left', { n: review.days_left }) }}</template></p>
          </section>
          <section v-else-if="review?.review" class="od-card od-rate rvx" data-testid="review-done">
            <div class="od-line"><h2>{{ t('rv.mine') }}</h2><span class="muted small">{{ shortStamp(review.review.created_at, order.timezone) }}</span></div>
            <div class="od-rvstars"><ReviewStars :value="review.review.rating" :size="18" :gap="4" /><b v-if="starWord(review.review.rating)">{{ t(starWord(review.review.rating)) }}</b></div>
            <div v-if="reviewParts_.length" class="rv-parts" data-testid="review-parts"><span v-for="p in reviewParts_" :key="p.key">{{ t(p.key) }} <b>{{ p.n }}</b></span></div>
            <div v-for="p in (review.review.staff ?? []).filter(x => x.stars)" :key="p.id" class="od-line small"><span>{{ p.name }}</span><ReviewStars :value="p.stars" :size="14" /></div>
            <p v-if="review.review.comment" class="od-rvtext">{{ review.review.comment }}</p>
            <div class="od-line od-rvfoot">
              <span class="muted small">{{ t('rv.shown_as', { name: review.review.display_name }) }} · {{ t('rv.fixed') }}</span>
              <button type="button" class="rv-del" data-testid="review-remove" @click="rmOpen = true">
                <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 7h16M9.5 7V4.5h5V7M6.5 7l1 12.5h9l1-12.5M10 11v5M14 11v5" /></svg>{{ t('rv.remove') }}</button>
            </div>
          </section>
          <section v-else-if="review?.removed_at" class="od-card od-rvgone" data-testid="review-removed">
            <h2><svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 7h16M9.5 7V4.5h5V7M6.5 7l1 12.5h9l1-12.5M10 11v5M14 11v5" /></svg>{{ t('rv.removed') }}</h2>
            <p class="small">{{ t('rv.removed_note', { d: shortStamp(review.removed_at, order.timezone) }) }}</p>
          </section>
          <section v-if="share" class="od-card od-share" data-testid="order-share">
            <span class="grow">{{ t('pz.share_order') }}</span>
            <button type="button" class="pill" data-testid="order-share-go" @click="shareIt">{{ t('pz.share_go') }}</button>
          </section>
        </div>

        <!-- what was bought: the store, the dishes, the sums -->
        <section class="od-card od-side od-receipt" data-testid="order-fees">
          <a v-if="store" class="od-store" :href="storePath(store.slug)" data-testid="order-store" @click.prevent="router.push(storePath(store.slug))">
            <img v-small="48" v-if="store.logo_url" :src="store.logo_url" alt="" />
            <span v-else class="ph"><svg viewBox="0 0 24 24" width="26" height="26" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path :d="ICONS.bowl" /></svg></span>
            <span class="grow"><b>{{ storeName }}</b><small v-if="isParcel">{{ t('jy.c.o.title') }} · {{ order.parcel!.mark }}</small><small v-else>{{ t(isSvc ? 'bk.c.fees' : 'od.fees') }} · {{ t('ol.n_items', { n: itemCount }) }}</small></span>
            <svg class="rtl-flip chev" viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 5l7 7-7 7" /></svg>
          </a>
          <h2 v-else>{{ t(isSvc ? 'bk.c.fees' : 'od.fees') }}</h2>
          <div v-if="isParcel" class="od-fees" data-testid="parcel-fees">
            <div v-for="it in sorted" :key="it.id" class="od-fee"><span>{{ mn(it) }}</span><span>{{ money(it.line_total, order.currency) }}</span></div>
            <div v-if="!sorted.length" class="muted small">{{ t('jy.c.o.h.requested') }}</div>
          </div>
          <div v-else class="od-items">
            <template v-for="(it, i) in sorted" :key="it.id">
              <div v-if="multi && (i === 0 || sorted[i - 1].basket !== it.basket)" class="od-basket" data-testid="basket-head">{{ t('basket_n', { n: it.basket }) }}</div>
              <div v-else-if="!multi && grouped && (i === 0 || sorted[i - 1].batch_seq !== it.batch_seq)" class="od-basket" data-testid="addon-head">{{ batchTitle(it.batch_seq) }}</div>
              <div class="od-item" :class="{ voided: it.prep_status === 'cancelled' }">
                <img v-small="64" v-if="it.image_url" :src="it.image_url" alt="" loading="lazy" /><span v-else class="ph">{{ mn(it).slice(0, 1) }}</span>
                <div class="grow">
                  <div class="od-nrow"><span class="od-iname"><span v-if="it.gift" class="gift-tag" data-testid="gift-tag">{{ t('gf.tag') }}</span>{{ mn(it) }}</span><span class="price">{{ money(it.line_total, order.currency) }}</span></div>
                  <ItemRows :rows="savedRows(it, customerWords(order.currency))" tid="od" />
                  <div v-if="it.prep_status === 'cancelled'" class="voidtag" data-testid="od-voided">{{ t('vd.c.struck') }}<template v-if="it.void_reason"> · {{ it.void_reason }}</template></div>
                  <div class="qty">×{{ it.qty }}</div>
                </div>
              </div>
            </template>
          </div>
          <div class="od-sums"><TotalsTable :totals="order.totals" :currency="order.currency" :delivery="order.service_type === 'delivery' || order.service_type === 'home'" :discounts="order.discounts" :credit-paid="order.credit_paid" :service="isSvc" :sub-label="isParcel ? t('jy.subtotal') : ''" />
            <div v-if="firstTotal != null" class="od-was" data-testid="od-was">{{ t('vd.c.was', { s: money(firstTotal, order.currency) }) }}</div></div>
        </section>

        <section class="od-card od-infocard" data-testid="order-info">
          <h2>{{ t('od.info') }}</h2>
          <div v-if="order.service_type === 'delivery'" class="od-where">
            <div><small><svg class="pin" viewBox="0 0 24 24" width="15" height="15" aria-hidden="true"><path fill="currentColor" d="M12 2.500a7 7 0 0 0-7 7c0 5.100 7 12 7 12s7-6.900 7-12a7 7 0 0 0-7-7zm0 9.600a2.600 2.600 0 1 1 0-5.200 2.600 2.600 0 0 1 0 5.200z" /></svg>{{ t('od.address') }}</small>
              <AddrText :o="order" />
              <span v-if="order.old_address" class="od-old" data-testid="od-old-address">{{ t('od.old_address', { s: addrText({ address_line: order.old_address.line, address_unit: order.old_address.unit }) }) }}</span>
              <span>{{ contactName(order) }}<i v-if="contactName(order)" class="gap"></i>{{ prettyPhone(contactPhone(order)) }}</span>
              <span v-if="order.address_note" class="note">{{ order.address_note }}</span></div>
          </div>
          <div v-else-if="store && !isSvc && !isParcel" class="od-where">
            <div><small><svg class="pin" viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path :d="ICONS.bag" /></svg>{{ t('od.pickup_at_store') }}</small><b>{{ storeName }}</b><span>{{ store.address }}</span></div>
          </div>
          <div v-if="selfEdit === 'open'" class="od-selfedit">
            <button data-help="od-edit" class="od-copy" data-testid="act-self-edit" @click="editing = true">{{ t(isParcel && order.service_type === 'pickup' ? 'oe.c.btn_point' : order.service_type === 'pickup' ? 'oe.c.btn_pickup' : 'oe.c.btn') }}</button>
            <small v-if="(order.customer_edits ?? 0) > 0" class="muted">{{ t('oe.c.left_n', { n: SELF_EDITS - (order.customer_edits ?? 0) }) }}</small></div>
          <p v-else-if="selfEdit === 'rider'" class="od-selfedit muted" data-testid="self-edit-rider">{{ t('oe.c.why.on_the_way') }}
            <router-link v-if="order.rider_chat?.open" class="od-copy" :to="`/chat/rider/${token}`">{{ t('oe.c.contact_rider') }}</router-link></p>
          <p v-else-if="selfEdit === 'limit'" class="od-selfedit muted" data-testid="self-edit-limit">{{ t('oe.c.why.limit', { max: SELF_EDITS }) }}
            <router-link v-if="store" class="od-copy" :to="`/chat/${store.slug}`">{{ t('oe.c.contact_store') }}</router-link></p>
          <dl class="od-info">
            <div><dt>{{ t('on.id') }}</dt>
              <dd><span class="od-oid" data-testid="order-id">{{ orderNoText(order.order_no) }}</span><button class="od-copy" data-testid="order-id-copy" @click="copyNo">{{ t(copied ? 'od.copied' : 'od.copy') }}</button><button class="od-copy" data-testid="order-copy-card" @click="copyCard">{{ t('cc.copy') }}</button></dd></div>
            <div class="od-sub"><dt>{{ t('on.store_no') }}</dt><dd><span data-testid="order-no">{{ order.public_no }}</span></dd></div>
            <div><dt>{{ t('ol.ordered_at') }}</dt><dd>{{ stamp(order.created_at, order.timezone) }}</dd></div>
            <div v-if="order.completed_at && finished"><dt>{{ t('od.done_at') }}</dt><dd>{{ stamp(order.completed_at, order.timezone) }}</dd></div>
            <div v-if="isSvc"><dt>{{ t('bk.c.kind') }}</dt><dd>{{ t('ok.service_orders') }}</dd></div>
            <div v-else-if="isParcel"><dt>{{ t('bk.c.kind') }}</dt><dd>{{ t('jy.c.o.title') }}</dd></div>
            <div v-else><dt>{{ t('od.service') }}</dt><dd>{{ t(order.service_type === 'delivery' ? 'od.store_delivery' : 'od.self_pickup') }}</dd></div>
            <div v-if="!isSvc && !isParcel"><dt>{{ t('od.wanted') }}</dt>
              <dd>{{ order.scheduled_for ? whenText(order.scheduled_for, order.timezone) : t(order.service_type === 'delivery' ? 'od.asap' : 'od.asap_pickup') }}</dd></div>
            <div><dt>{{ t('pay_method') }}</dt>
              <dd>{{ isSvc && order.payment_status !== 'paid' ? t('bk.c.pay_at_store') : t(order.payment_method) }}<span class="paid" :class="order.payment_status === 'paid' ? 'ok' : 'warn'">{{ t(order.payment_status) }}</span></dd></div>
            <ChangeLine v-if="order.service_type === 'delivery' && (order.tender_change || order.change_open)" :order="order" :token="token" @update="order = $event" />
            <div v-if="orderNoteText(order, true)"><dt>{{ t('order_note') }}</dt><dd data-testid="od-order-note">{{ orderNoteText(order, true) }}</dd></div>
          </dl>
        </section>
      </div>
    </div>
   </CustomerFrame>

    <CustomerEditSheet v-if="editing && order" :order="order" :token="token" @close="editing = false" @saved="selfSaved" />
    <ReviewSheet v-if="rvOpen && order && review?.can_review" :token="token" :state="review" :delivery="order.service_type === 'delivery'"
      :store="{ name: store ? sn(store) : '', logo: store?.logo_url }" :about="reviewAbout" :draft="draft" @close="rvOpen = false" @done="reviewSent" />
    <ReviewRemoveSheet v-if="rmOpen && review?.review" :token="token" :store="store ? { name: sn(store), logo: store.logo_url } : undefined"
      :rating="review.review.rating" :comment="review.review.comment" @close="rmOpen = false" @removed="reviewRemoved" />
    <div v-if="tip" class="rv-toast" role="status" data-testid="review-toast">{{ tip }}</div>
    <div v-if="as.open" class="sheet-mask" data-testid="aftersale-sheet" @click.self="as.open = false">
      <form class="sheet" @submit.prevent="sendAftersale">
        <div class="sheet-head row between"><h2>{{ t('as.title') }}</h2><button type="button" class="btn link" @click="as.open = false">{{ t('close') }}</button></div>
        <div class="sheet-body stack">
          <div class="banner info">{{ t('as.cod_note') }}</div>
          <div v-if="as.error" class="banner bad">{{ as.error }}</div>
          <div>
            <div class="muted small" style="margin-bottom:6px">{{ t('as.reason') }}</div>
            <label v-for="r in reasons" :key="r" class="check"><input v-model="as.reason" type="radio" name="as-reason" :value="r" />{{ t('as.r.' + r) }}</label>
          </div>
          <textarea v-model="as.detail" rows="3" maxlength="500" :placeholder="t('as.detail_ph')"></textarea>
        </div>
        <div class="sheet-foot"><button class="btn primary block" :disabled="as.busy">{{ t('as.submit') }}</button></div>
      </form>
    </div>
  </div>
</template>

<style scoped>
.od-add { display: flex; flex-direction: column; align-items: flex-start; gap: 2px; width: 100%; text-align: start; cursor: pointer;
  border: 1.5px dashed var(--gold, #c9a24a); background: #fffaf0; color: var(--red, #8f251b); font: inherit; }
.od-add b { font-size: 16px; } .od-add span { font-size: 12.5px; color: #7a5b3a; } .od-add small { color: #b45309; }
.od-addwait { border-inline-start: 4px solid #f59e0b; }
.od-addwait .od-line { display: flex; justify-content: space-between; font-size: 14px; padding: 2px 0; }
/* Deep red, cream and gold like the rest of the customer's pages. Sizes: body
   14, notes 12, card titles 15–16, the state 20; weights up to 600/700. */
.od { min-height: 100vh; font-size: 14px; padding-bottom: calc(env(safe-area-inset-bottom) + 28px); background: var(--bg); }

/* the red bar: back, the page's name in the middle, the language */
.od-bar { position: sticky; top: 0; z-index: 10; display: grid; grid-template-columns: minmax(48px, auto) minmax(0, 1fr) minmax(48px, auto); align-items: center; height: 52px; padding-inline-end: 10px; background: var(--red-bg); color: #fff; }
.od-back { justify-self: start; border: 0; background: none; color: inherit; height: 52px; width: 48px; display: grid; place-items: center; cursor: pointer; }
.od-bar > b { text-align: center; font-size: 17px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.od-lang { justify-self: end; }
.od-lang :deep(.lang-btn) { border: 0; background: none; color: #fff; height: 32px; padding: 0 4px; font-size: 14px; cursor: pointer; }

.od-wrap { padding: 12px; }
.od-fees { display: grid; gap: 6px; padding: 10px 0; }
.od-fee { display: flex; justify-content: space-between; gap: 10px; font-size: 14px; }
.od-cols, .od-col { display: grid; gap: 12px; min-width: 0; align-content: start; }
.od-col:empty { display: none; }
.od-card { background: var(--paper); border: 1px solid #efe2cf; border-radius: 14px; padding: 14px; display: grid; gap: 12px; min-width: 0; box-shadow: 0 3px 12px rgba(90, 40, 15, .06); }
.od-card h2 { font-size: 16px; font-weight: 700; }
.od-line, .od-head { display: flex; align-items: center; justify-content: space-between; gap: 12px; }

/* the state: an icon, what it is, why, and whether it is paid */
.od-state { display: flex; align-items: center; gap: 12px; }
.od-stateic { flex: none; width: 46px; height: 46px; border-radius: 50%; display: grid; place-items: center; color: var(--red); background: var(--gold-soft); border: 2px solid var(--gold); }
.od-now.done .od-stateic { color: #2f7a3f; background: #e3f1e5; border-color: #9fd0a8; }
.od-title { flex: 1; min-width: 0; display: grid; gap: 3px; }
.od-tline { display: flex; align-items: center; flex-wrap: wrap; gap: 4px 10px; }
.od-title h1 { font-size: 20px; font-weight: 700; line-height: 1.3; color: var(--ink); }
.od-title p { font-size: 13px; color: var(--ink); opacity: .85; line-height: 1.5; }
.od-title .od-sched { justify-self: start; margin-top: 2px; padding: 1px 8px; border-radius: 6px; background: var(--gold-soft); color: var(--red-deep); font-size: 12px; font-weight: 600; opacity: 1; }
.od-code { flex: none; display: grid; justify-items: center; padding: 6px 12px; border-radius: 10px; background: var(--red); color: #fff6e3; }
.od-code small { font-size: 11px; opacity: .85; }
.od-code .wait { font-size: 12px; font-weight: 600; max-width: 8em; text-align: center; line-height: 1.3; }
.od-code b { font-size: 22px; font-weight: 700; line-height: 1.15; font-variant-numeric: tabular-nums; letter-spacing: 1px; }

/* the progress */
.steps { list-style: none; margin: 0; padding: 12px 0 0; display: flex; border-top: 1px solid var(--line); }
.steps li { flex: 1; display: grid; justify-items: center; gap: 6px; text-align: center; color: #a6978a; position: relative; padding: 0 2px; min-width: 0; }
.steps li + li::before { content: ""; position: absolute; top: 9px; right: 50%; width: 100%; height: 2px; background: #eadcc8; }
[dir="rtl"] .steps li + li::before { right: auto; left: 50%; }
.steps li.done + li::before { background: var(--red); }
.steps .dot { width: 20px; height: 20px; border-radius: 50%; background: #eadcc8; position: relative; z-index: 1; display: grid; place-items: center; color: #fff; border: 4px solid var(--paper); box-sizing: content-box; margin: -4px; }
.steps li.done .dot { background: var(--red); }
.steps li.cur .dot { background: var(--gold); box-shadow: 0 0 0 2px var(--red) inset; }
.steps li.cur .dot::after { content: ""; position: absolute; inset: -4px; border-radius: 50%; border: 2px solid var(--gold); animation: od-ping 1.8s ease-out infinite; }
@keyframes od-ping { from { transform: scale(.7); opacity: 1; } to { transform: scale(1.5); opacity: 0; } }
@media (prefers-reduced-motion: reduce) { .steps li.cur .dot::after { animation: none; } }
.steps .lbl { font-size: 11px; line-height: 1.35; overflow-wrap: anywhere; }
.steps li.done .lbl { color: var(--ink); }
/* where a delivery stopped (docs/DELIVERY_FAIL_DESIGN.md §4.2) */
.steps li.bad .dot { background: #d97706; }
.steps li.bad .dot::after { border-color: #d97706; animation: none; }
.steps li.bad .lbl { color: #b45309; }
.od-asked { margin: 10px 0 0; padding: 8px 12px; border-radius: 10px; background: #edf7ee; color: #2f6b3a; font-size: 13px; }
.steps li.cur .lbl { color: var(--red); font-weight: 600; font-size: 12px; }

.od-rider { display: flex; align-items: center; gap: 10px; padding: 10px 12px; border-radius: 12px; background: #fbf1e1; }
.od-rider .ava { flex: none; width: 36px; height: 36px; border-radius: 50%; background: var(--red); color: #fff6e3; display: grid; place-items: center; }
.od-rider .grow { flex: 1; min-width: 0; display: grid; }
.od-rider small { font-size: 11px; color: var(--muted); }
.od-rider a { color: var(--red); font-weight: 600; font-variant-numeric: tabular-nums; }

/* the actions: two to a row, outlined in red, ordering again filled; an odd
   last one takes the whole row */
.od-num { display: inline-grid; place-items: center; min-width: 18px; height: 18px; padding: 0 5px; border-radius: 9px; background: #e5352b; color: #fff; font-size: 11px; font-style: normal; font-weight: 700; margin-inline-start: 4px; }
.od-acts { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; }
.od-acts > :last-child:nth-child(odd) { grid-column: 1 / -1; }
.act.btn { min-height: 44px; border-radius: 8px; border: 1px solid var(--red); background: #fff; color: var(--ink); font-size: 15px; font-weight: 600; text-decoration: none; gap: 8px; padding: 8px 10px; }
.act.btn svg { flex: none; color: var(--red); }
.act.btn:hover { background: #fdf3ef; }
.act.btn.primary { background: var(--red); border-color: var(--red); color: #fff; }
.act.btn.primary svg { color: #fff; }
.act.btn.primary:hover:not(:disabled) { background: var(--red-deep); }

.od-gift { display: flex; gap: 12px; align-items: center; background: linear-gradient(120deg, #fbe7b3, #f4cf73); border-radius: 14px; padding: 12px 14px; color: #5a2a12; text-decoration: none; }
.od-gift .ic { width: 40px; height: 40px; border-radius: 12px; background: var(--red); display: grid; place-items: center; font-size: 20px; flex: none; }
.od-gift .grow { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 2px; } .od-gift b { font-size: 15px; font-weight: 600; } .od-gift .grow span { font-size: 12px; }
.od-gift .chev { font-size: 20px; }

.od-as { gap: 8px; border-inline-start: 3px solid var(--gold); }
.od-chwait { gap: 6px; border: 1.5px solid #e9c46a; box-shadow: 0 0 0 3px #fbf1d6; }
.od-chwait .od-left { color: #b4561c; font-size: 13px; flex: none; }
.od-chline { display: flex; gap: 8px; flex-wrap: wrap; margin: 0; overflow-wrap: anywhere; }
.od-chfoot { display: flex; justify-content: flex-end; }
.od-selfedit { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; margin: 0 0 10px; font-size: 13px; }
.od-reply { background: #fbf1e1; border-radius: 10px; padding: 8px 10px; }
.od-rate .ask { font-weight: 600; }
.od-share { display: flex; align-items: center; gap: 10px; }
.od-share .grow { flex: 1; min-width: 0; font-size: 14px; }
.od-share .pill { flex: none; border: 1px solid var(--red); background: #fff; color: var(--red); font-weight: 600; border-radius: 999px; padding: 5px 16px; font-size: 13px; cursor: pointer; min-height: 30px; }
/* the review: asked for (a gold line around it), written, deleted (a dashed, quiet card) */
.od-ask { border: 1.5px solid var(--gold); gap: 6px; }
.od-rate .od-line { gap: 10px; }
.od-rvstars { display: flex; align-items: center; gap: 10px; }
.od-rvstars b { color: var(--red); font-size: 14px; font-weight: 600; }
.od-rvtext { white-space: pre-wrap; overflow-wrap: anywhere; }
.od-rvfoot { border-top: 1px solid var(--line); padding-top: 10px; align-items: center; }
.od-rvfoot > span { min-width: 0; }
.od-rvgone { border: 1.3px dashed #cdbda6; background: #f4ebdd; box-shadow: none; color: var(--muted); gap: 6px; }
.od-rvgone h2 { display: flex; align-items: center; gap: 6px; font-size: 15px; color: var(--muted); }

/* the store, its dishes, then the sums */
.od-receipt { gap: 0; padding: 0 14px; }
.od-store { display: flex; align-items: center; gap: 12px; padding: 14px 0 12px; border-bottom: 1px solid var(--line); color: var(--ink); text-decoration: none; }
.od-store img, .od-store .ph { width: 48px; height: 48px; border-radius: 10px; object-fit: cover; flex: none; }
.od-store .ph { background: var(--red); color: #fff6e3; display: grid; place-items: center; }
.od-store .grow { flex: 1; min-width: 0; display: grid; gap: 2px; }
.od-store b { font-size: 17px; font-weight: 700; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.od-store small { font-size: 13px; color: var(--muted); }
.od-store .chev { color: #8b7868; flex: none; }
.od-store:hover b { color: var(--red); }
.od-receipt > h2 { padding: 14px 0 12px; border-bottom: 1px solid var(--line); }
.od-items { display: grid; gap: 10px; padding: 12px 0; border-bottom: 1px solid var(--line); }
.od-basket { font-size: 12px; font-weight: 600; color: var(--muted); padding-top: 2px; }
.od-item { display: flex; gap: 12px; align-items: flex-start; }
.od-nrow { display: flex; justify-content: space-between; align-items: flex-start; gap: 8px; }
.od-item.voided .od-iname, .od-item.voided .qty, .od-item.voided .price { text-decoration: line-through; color: var(--muted); }
.od-item.voided img { opacity: .5; }
.od-item .voidtag { font-size: 12px; color: #b42318; margin-top: 2px; }
.od-was { text-align: end; font-size: 12px; color: var(--muted); text-decoration: line-through; }
.od-item img, .od-item .ph { width: 64px; height: 52px; border-radius: 8px; object-fit: cover; flex: none; }
.od-item .ph { background: #c2401c; color: #fff3da; font-weight: 600; font-size: 18px; display: grid; place-items: center; }
.od-item .grow { flex: 1; min-width: 0; }
.od-iname { font-size: 15px; font-weight: 600; overflow-wrap: anywhere; line-height: 1.4; }
.od-item .qty { color: var(--muted); font-size: 13px; margin-top: 3px; font-variant-numeric: tabular-nums; }
.od-item .price { flex: none; min-width: 56px; text-align: end; font-size: 15px; font-weight: 700; font-variant-numeric: tabular-nums; }
/* the sums: the discounts on a gold band, the total big and red */
.od-sums { padding: 8px 0 14px; }
.od-receipt :deep(.totals) { margin: 0 -6px; width: calc(100% + 12px); border-collapse: separate; border-spacing: 0; }
.od-receipt :deep(.totals td) { padding: 4px 6px; font-size: 14px; color: var(--ink); border: 0; }
.od-receipt :deep(.totals td:last-child) { text-align: end; font-variant-numeric: tabular-nums; white-space: nowrap; }
.od-receipt :deep(.totals tr.disc td) { background: var(--gold-soft); }
.od-receipt :deep(.totals tr.disc td:first-child) { border-radius: 6px 0 0 6px; }
.od-receipt :deep(.totals tr.disc td:last-child) { border-radius: 0 6px 6px 0; color: var(--red); font-weight: 600; }
[dir="rtl"] .od-receipt :deep(.totals tr.disc td:first-child) { border-radius: 0 6px 6px 0; }
[dir="rtl"] .od-receipt :deep(.totals tr.disc td:last-child) { border-radius: 6px 0 0 6px; }
.od-receipt :deep(.totals tr.disc + tr.disc td) { box-shadow: 0 -2px 0 var(--paper) inset; }
.od-receipt :deep(.totals tr.sum td) { padding-top: 14px; background: linear-gradient(var(--line), var(--line)) no-repeat; background-size: calc(100% - 6px) 1px; font-weight: 700; font-size: 18px; vertical-align: baseline; }
.od-receipt :deep(.totals tr.sum td:first-child) { background-position: right top; }
.od-receipt :deep(.totals tr.sum td:last-child) { color: var(--red); font-size: 24px; background-position: left top; }
[dir="rtl"] .od-receipt :deep(.totals tr.sum td:first-child) { background-position: left top; }
[dir="rtl"] .od-receipt :deep(.totals tr.sum td:last-child) { background-position: right top; }
.od-receipt :deep(.totals tr.sum + tr td) { font-size: 13px; padding-top: 0; color: var(--muted); }

/* where it goes and the order's facts */
.od-where { display: flex; padding: 2px 0 10px; }
.od-where .pin { flex: none; color: var(--red); }
.od-where > div { display: grid; gap: 2px; min-width: 0; text-align: start; }
.od-where small { display: flex; align-items: center; gap: 4px; font-size: 12px; color: var(--muted); }
.od-where b { font-weight: 500; font-size: 15px; overflow-wrap: anywhere; }
.od-where span { color: var(--muted); font-size: 13px; overflow-wrap: anywhere; }
.od-where .gap { display: inline-block; width: 10px; }
.od-where .note { color: var(--ink); }
.od-where .od-old { font-size: 12px; }
.od-info { margin: 0; display: grid; }
.od-info > div { display: flex; justify-content: space-between; align-items: center; gap: 14px; min-height: 44px; padding: 8px 0; border-top: 1px solid var(--line); }
.od-info > div:first-child { border-top: 0; }
.od-info dt { color: var(--ink); flex: none; }
/* the order number first and whole; the store's own number small under it (docs/ORDER_NO_DESIGN.md §6.1) */
.od-oid { font-weight: 600; letter-spacing: .02em; user-select: all; }
.od-info > div.od-sub { min-height: 0; padding-top: 0; border-top: 0; font-size: 12px; color: var(--muted); }
.od-info > div.od-sub dt { color: var(--muted); }
.od-info dd { margin: 0; text-align: end; overflow-wrap: anywhere; min-width: 0; display: flex; align-items: center; justify-content: flex-end; gap: 8px; flex-wrap: wrap; font-variant-numeric: tabular-nums; }
.od-copy { border: 1px solid var(--red); background: #fff; color: var(--red); border-radius: 6px; padding: 0 10px; font-size: 12px; line-height: 24px; cursor: pointer; }
.paid { flex: none; font-size: 12px; font-weight: 500; padding: 0 8px; border-radius: 6px; line-height: 22px; white-space: nowrap; }
.paid.warn { background: var(--gold-soft); color: #7a4a10; } .paid.ok { background: #e3f1e5; color: #2f7a3f; }

/* an iPad or a computer: the red bar above (CustomerNav) is the top, so the
   page's own bar becomes its heading */
@media (min-width: 768px) {
  .od { padding-bottom: 40px; }
  .od-bar { position: static; height: auto; background: none; color: var(--ink); grid-template-columns: auto minmax(0, 1fr); gap: 4px; padding: 0 0 12px; }
  .od-back { color: var(--ink); height: 36px; width: 36px; margin-inline-start: -8px; border-radius: 50%; }
  .od-back:hover { background: var(--gold-soft); }
  .od-bar > b { text-align: start; font-size: 20px; }
  .od-lang { display: none; }
  .od-wrap { padding: 0; }
  .od-cols { gap: 14px; }
  .od-card { padding: 16px 18px; }
  .od-receipt { padding: 0 18px; }
  .od-stateic { width: 54px; height: 54px; }
  .od-title h1 { font-size: 22px; }
  .od-acts { grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); }
  .od-acts > :last-child:nth-child(odd) { grid-column: auto; }
}
/* a computer puts the dishes and sums beside the state of the order */
@media (min-width: 1024px) {
  .od-cols { grid-template-columns: minmax(0, 1fr) minmax(340px, 400px); align-items: start; }
  .od-col, .od-infocard { grid-column: 1; }
  .od-side { grid-column: 2; grid-row: 1 / span 2; position: sticky; top: 16px; }
}
@media (min-width: 1600px) { .od-cols { grid-template-columns: minmax(0, 1fr) 460px; gap: 20px; } }
</style>
