<script setup lang="ts">
// Rider identity: the deliveries assigned to this person. A list of task
// cards, and one page per delivery with a single main button for the next
// step: pick up, arrived, delivered (with the cash collected).
import OrderNoLine from '../OrderNoLine.vue'
import AddrText from '../AddrText.vue'
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ApiError, get, post } from '../../api'
import { sendFile } from '../../directUpload'
import { both, money, t, toMajor, toMinor, whenText } from '../../i18n'
import { addons, totalBefore } from '../../addon'
import { useLive } from '../../live'
import { currentRole, reloadUser, session } from '../../session'
import { multiBrand } from '../../brands'
import type { MyCash, Order, PayChannel, PayOptions } from '../../types'
import { channelName } from '../../checkout'
import { contactApps, contactName, contactPhone } from '../../addresses'
import { shrink } from '../../photo'
import { duty, flush, loadDuty, openAppSettings, setDuty, track } from './duty'
import { native } from './native'
import { askNotifications } from './push'
import '../../riderChat'
import { enqueue, overlay, queue, send, useQueue } from './offline'
import { addrMarked, changedFields, diffLine, oldAddrText } from '../../orderEdit'
import { cashKeys, cashOffLine, cashRule, tenderLine, type CashRule } from '../../cash'
import { amountLine } from '../../cashChange'
import { seqText } from '../../seq'
import '../../seqWords'
import '../../riderFloat'

const props = defineProps<{ tab: 'tasks' | 'done'; active: boolean }>()
const emit = defineEmits<{ count: [n: number] }>()
const route = useRoute()
const router = useRouter()

// The last list the server gave, kept on the phone so that it is still there
// when the app is opened without signal.
const CACHE = `work-tasks-${session.user?.id}`
const cached = (): Order[] => { try { return JSON.parse(localStorage.getItem(CACHE) || '[]') } catch { return [] } }
// the unsent steps of THIS account, never the last person's
useQueue(session.user?.id ?? 0)
const fetched = ref<Order[]>(cached())
// the store's cash on the rider, store by store (我的零钱 · 手里现金, LQ10): worked out by the server
const CASH = `work-cash-${session.user?.id}`
const mycash = ref<MyCash[]>((() => { try { return JSON.parse(localStorage.getItem(CASH) || '[]') } catch { return [] } })())
// Steps taken offline are shown as done while they wait to be sent.
const tasks = computed(() => overlay(fetched.value))
const error = ref('')
const notice = ref('')
const busy = ref(false)

const { online, refreshNow } = useLive(() => '/rider/events', async () => {
  for (const r of await send()) {
    notice.value = t(r.code === 'NOT_ASSIGNED' ? 'wk.op_reassigned' : 'wk.op_refused', { no: r.no, why: r.message })
  }
  await reloadUser() // posts may have been changed by a manager
  const res = await get<{ tasks: Order[]; cash?: MyCash[] }>('/rider/tasks')
  fetched.value = res.tasks
  mycash.value = res.cash ?? []
  localStorage.setItem(CACHE, JSON.stringify(fetched.value))
  localStorage.setItem(CASH, JSON.stringify(mycash.value))
  void loadDuty(); void flush()
})
window.addEventListener('online', refreshNow)
onBeforeUnmount(() => { window.removeEventListener('online', refreshNow); track(false) })

const st = (o: Order) => o.delivery?.status ?? ''
const current = computed(() => tasks.value.filter(o => ['assigned', 'picked_up', 'arrived'].includes(st(o))))
const done = computed(() => tasks.value.filter(o => ['delivered', 'failed'].includes(st(o))).reverse())
watch(() => current.value.length, n => emit('count', n), { immediate: true })

// The open delivery lives in the URL (?o=12) so the phone's back button returns to the list.
const openId = computed(() => props.active ? Number(route.query.o) || 0 : 0)
const cur = computed(() => current.value.find(o => o.id === openId.value) ?? null)
const open = (o: Order) => router.push({ query: { o: o.id } })
const back = () => router.replace({ query: {} })
// The delivery was reassigned, cancelled or finished while its page was open.
const loaded = ref(false)
watch(fetched, () => (loaded.value = true))
watch([openId, tasks], () => {
  if (openId.value && loaded.value && !cur.value && !busy.value) {
    if (!done.value.some(o => o.id === openId.value)) notice.value = t('wk.reassigned')
    void back()
  }
})

// what the rider collects: the total less what the store balance paid (docs/REFUND_BALANCE_DESIGN.md §5)
// what to take in cash: rounded to the smallest unit of the country's money when the store does
// (docs/CASH_CHANGE_DESIGN.md §5.2, the server works it out); paid online at the door, as it is
const collect = (o: Order) => o.cash_due ?? o.due ?? o.totals.total
const collectOnline = (o: Order) => o.due ?? o.totals.total
const due = (o: Order) => o.payment_status === 'unpaid' && collectOnline(o) > 0
const itemsText = (o: Order) => o.items.map(i => `${i.qty}× ${both(i.name, i.name_en)}`).join('、')
// The customer's pin when there is one: an exact point beats a typed address.
const mapUrl = (o: Order) => 'https://www.google.com/maps/dir/?api=1&destination=' +
  encodeURIComponent(o.dest_lat != null && o.dest_lng != null ? `${o.dest_lat},${o.dest_lng}` : `${o.address_line} ${o.zone_name}`)

async function act(o: Order, action: string, body: Record<string, unknown> = {}) {
  error.value = ''; notice.value = ''; busy.value = true
  let ok = true
  try {
    if (queue.ops.length) throw new ApiError(0, 'NETWORK', '') // keep the order of steps already waiting
    await post(`/rider/tasks/${o.delivery!.id}/${action}`, body)
  } catch (e) {
    const code = e instanceof ApiError ? e.code : ''
    // No signal: keep the step on the phone and move on. A pickup needs the
    // store to have packed the order, which only the server knows for sure.
    if (code === 'NETWORK') { enqueue(o, action, body); busy.value = false; void refreshNow(); return true }
    ok = false
    // the store changed what to collect while the page showed the old amount (docs/CASH_CHANGE_DESIGN.md §4.4)
    const d = e instanceof ApiError ? e.details as { expected?: number; due?: number } | undefined : undefined
    error.value = code === 'NOT_ASSIGNED' ? t('wk.reassigned') : code === 'NOT_RIDER' ? t('wk.only_rider')
      : code === 'AMOUNT_CHANGED' && d ? t('lq.rd.just', { from: money(d.expected ?? 0, o.currency), to: money(d.due ?? 0, o.currency) })
      : code === 'UPDATE_APP' ? t('lq.rd.update') : (e as Error).message
  }
  await refreshNow()
  busy.value = false
  return ok
}

// ---- cash on delivery ----
const cash = reactive<{ id: number; value: string }>({ id: 0, value: '' })
// an add-on changes what is due: the box follows the new total
const cashTotal = ref(0)
// the box starts at what the customer said they pay with, when it covers it (docs/CASH_CHANGE_DESIGN.md §5.3)
const handed = (o: Order) => o.cash_tender && o.cash_tender >= collect(o) ? o.cash_tender : collect(o)
watch(cur, o => { if (o && (cash.id !== o.id || cashTotal.value !== collect(o))) { cash.id = o.id; cashTotal.value = collect(o); cash.value = String(toMajor(handed(o))) } }, { immediate: true })
// the store's country's cash table: the quick amounts (§5.1)
const rule = ref<CashRule | null>(null)
watch(() => cur.value?.branch_id, async b => { const r = b ? await cashRule(b) : null; if (cur.value?.branch_id === b) rule.value = r }, { immediate: true })
const said = (o: Order) => tenderLine(o.cash_tender, due(o) ? collect(o) : 0, o.currency)
// "was ₱379" next to the amount of an order with dishes added (docs/ADD_ON_ORDER_DESIGN.md §7.3)
const was = (o: Order) => { const b = totalBefore(o); return b != null && b !== o.totals.total ? t('ao.was', { s: money(b, o.currency) }) : '' }
const quick = computed(() => cur.value ? cashKeys(collect(cur.value), rule.value).map(toMajor) : [])
const got = computed(() => toMinor(cash.value))
const diff = computed(() => cur.value ? got.value - collect(cur.value) : 0)
// a customer may pay the rider online at the door (docs/CHECKOUT_DISCOUNT_DESIGN.md §6.2)
// The ways are the order's store's: a rider carrying orders of two stores
// gets each store's own (review 58fcf7d J25), and a late answer for the
// order before is dropped.
// failed: the ways could not be read, which is not "none": said so with
// "重试", and nothing kept, so a retry asks again (review 2e50bcc L01)
const door = reactive<{ online: boolean; channel: number; list: PayChannel[] | null; branch: number; failed: boolean }>({ online: false, channel: 0, list: null, branch: 0, failed: false })
watch(() => cur.value?.id, () => { door.online = false; door.channel = 0 })
async function payOnline() {
  door.online = true
  const o = cur.value
  if (!o || (door.list && door.branch === o.branch_id)) return
  door.list = null; door.channel = 0; door.branch = o.branch_id; door.failed = false
  let list: PayChannel[]
  try { list = (await get<PayOptions>(`/merchant/branches/${o.branch_id}/pay-options`)).channels } catch {
    if (cur.value?.id === o.id) door.failed = true
    return
  }
  if (cur.value?.id !== o.id) return
  door.list = list
  if (list.length === 1) door.channel = list[0].id
}
async function deliver(o: Order) {
  const online = due(o) && door.online
  if (online && !door.channel) return
  // What is recorded is the cash the rider keeps: the amount due when the
  // customer handed over more and got change, what was handed over when it was
  // short. The box and the round notes are what the customer handed over, for
  // working out the change (review 5b80f72 F03-1, brian: a ₱500 note for ₱379
  // was recorded as ₱500 collected, ₱121 too much to hand in).
  const kept = Math.min(got.value, collect(o))
  // what the page shows to collect goes with it: another amount now is refused, nothing recorded (LQ3)
  const expect_due = due(o) ? (online ? collectOnline(o) : collect(o)) : 0
  if (await act(o, 'deliver', online ? { collected_amount: 0, pay: { type: 'online', channel_id: door.channel }, expect_due }
    : { collected_amount: due(o) ? kept : 0, expect_due })) void back()
}

// ---- photo at the door (optional) ----
const photo = reactive({ busy: false, error: '' })
async function addPhoto(o: Order, e: Event) {
  const input = e.target as HTMLInputElement, file = input.files?.[0]
  input.value = ''
  if (!file) return
  photo.busy = true; photo.error = ''
  try {
    await sendFile(`/rider/tasks/${o.delivery!.id}/proof`, 'proof', new File([await shrink(file)], 'proof.jpg', { type: 'image/jpeg' }))
    await refreshNow()
  } catch (err) {
    photo.error = err instanceof ApiError && err.code === 'NETWORK' ? t('wk.photo_offline') : t('wk.photo_failed')
  }
  photo.busy = false
}

// ---- problem sheet ----
const prob = reactive({ open: false, reason: '' })
const reasons = ['wk.r.unreachable', 'wk.r.address', 'wk.r.refused', 'wk.r.vehicle']
async function fail(o: Order) {
  if (!prob.reason.trim()) return
  if (await act(o, 'fail', { reason: prob.reason.trim() })) { prob.open = false; prob.reason = ''; void back() }
}
const branchName = computed(() => currentRole()?.branch_name ?? '')
// which brand a delivery is (docs/MULTI_BRAND_DESIGN.md §16.8): the bag and
// the customer know it by the brand. Shown when the store has several brands,
// or the order is a brand other than the store's own name.
const brandOf = (o: Order) => o.brand_name && (multiBrand() || o.brand_name !== branchName.value)
  ? { name: o.brand_name, color: o.brand_color || '#a02c20' } : null

// Tell the store which new assignments this rider has had on screen.
const seen = new Set<number>()
watch([current, () => props.active], () => {
  if (!props.active || document.visibilityState !== 'visible') return
  const ids = current.value.filter(o => st(o) === 'assigned' && !o.delivery!.seen_at && !seen.has(o.delivery!.id)).map(o => o.delivery!.id)
  if (!ids.length) return
  ids.forEach(id => seen.add(id))
  post('/rider/seen', { ids }).catch(() => ids.forEach(id => seen.delete(id)))
}, { immediate: true })

// ---- the store changed the details (docs/ORDER_EDIT_DESIGN.md §5.3) ----
// The latest change made while this rider had the order, until they tap
// "got it": the store sees whether they did (brian 2026-12-16: an address
// changed after a rider was given the order must not be missed).
const mine = (o: Order) => !!o.changed?.rider_id && o.changed.rider_id === session.user?.id
const unseen = (o: Order) => mine(o) && !o.changed!.rider_seen_at
const addrChanged = (o: Order) => addrMarked(o) && o.old_address!.rider_id === session.user?.id
const changeTime = (o: Order) => o.changed ? whenText(o.changed.at, o.timezone) : ''
const seeing = ref(false)
async function gotIt(o: Order) {
  seeing.value = true; error.value = ''
  try { await post(`/rider/tasks/${o.delivery!.id}/changes-seen`, {}) } catch (e) { error.value = (e as Error).message }
  await refreshNow()
  seeing.value = false
}

// ---- shift and position ----
// The position is read only on duty and only while the rider identity is in front.
watch([() => props.active, () => duty.on], ([active, on]) => track(active && on, () => current.value.length > 0), { immediate: true })
const dutyBusy = ref(false)
async function toggleDuty() {
  dutyBusy.value = true; error.value = ''
  try {
    await setDuty(!duty.on)
    if (duty.on) void askNotifications()
  } catch (e) { error.value = (e as Error).message }
  dutyBusy.value = false
}
const geoText = computed(() => !duty.on ? t('wk.duty.off_hint') : !props.active ? t('wk.geo.paused')
  : duty.geo === 'ok' ? t('wk.geo.ok') : duty.geo === 'denied' ? t(native ? 'wk.geo.denied_app' : 'wk.geo.denied')
  : duty.geo === 'unsupported' ? t('wk.geo.unsupported') : t('wk.geo.searching'))
</script>

<template>
  <div data-testid="work-rider">
    <!-- one delivery -->
    <template v-if="cur">
      <div class="subbar row between" :data-task-page="st(cur)">
        <button class="back" data-testid="task-back" @click="back">‹ <template v-if="cur.day_seq">{{ seqText(cur) }} · </template>{{ cur.public_no }} <i v-if="brandOf(cur)" class="wbrand" :style="{ background: brandOf(cur)!.color }">{{ brandOf(cur)!.name }}</i></button>
        <span class="tag" :class="st(cur) === 'assigned' ? 'brand' : 'info'">{{ st(cur) === 'assigned' ? t('wk.to_pickup') : t('f.' + cur.fulfillment_status) }}</span>
      </div>
      <div class="section stack">
        <div v-if="!online" class="banner warn">{{ t('offline') }}</div>
        <div v-if="queue.ops.length" class="banner warn" data-testid="ops-waiting">{{ t('wk.ops_waiting', { n: queue.ops.length }) }}</div>
        <div v-if="error" class="banner bad" data-testid="task-error">{{ error }}</div>
        <OrderNoLine :no="cur.order_no" />
        <!-- write to the customer: from the moment the order is this rider's -->
        <router-link v-if="cur.rider_chat" class="btn block wk-chat" data-testid="rider-chat-open" :to="`/work/chat/${cur.id}`">
          <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M4.5 6.5A2.5 2.5 0 0 1 7 4h10a2.5 2.5 0 0 1 2.5 2.5v7A2.5 2.500 0 0 1 17 16h-5l-4.500 4v-4H7a2.500 2.500 0 0 1-2.500-2.500z" /></svg>
          {{ t('rc.contact_customer') }}<i v-if="cur.rider_chat.unread" class="wk-num" data-testid="rider-chat-unread">{{ cur.rider_chat.unread > 99 ? '99+' : cur.rider_chat.unread }}</i></router-link>

        <!-- the store changed the details while this was the rider's -->
        <div v-if="mine(cur)" class="banner stack wk-changed" :class="addrChanged(cur) ? 'bad' : 'warn'" data-testid="rider-changed">
          <b>{{ t('oe.rd.bar', { fields: changedFields(cur), time: changeTime(cur) }) }}</b>
          <div v-if="addrChanged(cur)" data-testid="rider-addr-changed">{{ t('oe.rd.addr') }}</div>
          <div v-for="d in (cur.changed!.diff ?? []).filter(x => x.field !== 'amount')" :key="d.field" class="small">{{ diffLine(d, cur.timezone) }}</div>
          <!-- a new discount on the way: what to collect at the door now, and why (mockup 02) -->
          <div v-if="cur.changed!.amount" class="small" data-testid="rider-amount-changed"><b>{{ amountLine(cur.changed!.amount, cur.currency, 'lq.rd.amount') }}</b>
            <div>{{ t('lq.rd.why', { s: cur.changed!.amount.why }) }}</div></div>
          <div v-if="cur.changed!.money" class="small" data-testid="rider-fee-changed"><b>{{ t('oe.rd.money', { from: money(cur.changed!.money.fee_from, cur.currency), to: money(cur.changed!.money.fee_to, cur.currency) }) }}</b></div>
          <button v-if="unseen(cur)" class="btn primary block" :disabled="seeing" data-testid="rider-changes-ok" @click="gotIt(cur)">{{ t('oe.rd.ok') }}</button>
          <span v-else class="small" data-testid="rider-changes-seen">✓ {{ t('oe.rd.seen') }}</span>
        </div>

        <!-- pick up at the store -->
        <template v-if="st(cur) === 'assigned'">
          <div v-if="cur.packing_status !== 'packed'" class="banner warn">{{ t('not_packed') }}</div>
          <div v-else class="banner ok">{{ t('wk.packed_n', { n: cur.bags ?? 0 }) }}</div>
          <div class="card"><div class="k">{{ t('wk.pickup_at') }}</div><b>{{ branchName }}</b>
            <div v-if="brandOf(cur)" class="small" data-testid="rider-pickup-brand">{{ t('wk.brand_bag') }} <i class="wbrand" :style="{ background: brandOf(cur)!.color }">{{ brandOf(cur)!.name }}</i></div></div>
          <div class="card"><div class="k">{{ t('wk.items') }} <span v-if="addons(cur).length" class="tag addon" data-testid="rider-addon">{{ t('ao.tag') }}</span></div>
            <div v-for="i in cur.items" :key="i.id" style="padding:3px 0">{{ i.qty }} × {{ both(i.name, i.name_en) }}<span v-if="i.batch_seq > 1" class="small" style="color:#b45309"> · {{ t('ao.n', { n: i.batch_seq - 1 }) }}</span></div></div>
          <div class="card"><div class="k">{{ t('wk.payment') }}</div>
            <div class="row between"><span>{{ due(cur) ? t('wk.cod') : t('wk.prepaid') }}</span>
              <span v-if="due(cur)"><span v-if="was(cur)" class="small muted" data-testid="rider-was">{{ was(cur) }} </span><b class="amt">{{ money(collect(cur), cur.currency) }}</b></span><b v-else style="color:var(--ok)">{{ t('wk.no_cash') }}</b></div></div>
          <button class="btn primary block big" :disabled="cur.packing_status !== 'packed' || busy" data-act="pickup" @click="act(cur, 'pickup')">{{ t('wk.confirm_pickup_n', { n: cur.bags ?? 0 }) }}</button>
        </template>

        <!-- on the way, then at the door -->
        <template v-else>
          <div class="card stack">
            <div><b style="font-size:16px">{{ contactName(cur) }}</b>
              <div class="wk-addr"><AddrText :o="cur" />
                <span class="small muted">{{ cur.zone_name }}</span>
                <span v-if="cur.zone_distance_m" class="tag warn">{{ t('outside_zone', { n: cur.zone_distance_m }) }}</span></div>
              <div v-if="cur.old_address" class="small wk-old" :class="{ marked: addrChanged(cur) }" data-testid="rider-old-address">
                <span v-if="addrChanged(cur)" class="tag bad">{{ t('oe.tag.addr') }}</span> {{ t('oe.old_addr') }}: <s>{{ oldAddrText(cur) }}</s></div>
              <div v-if="cur.address_note" class="banner warn small" style="margin-top:6px">{{ t('wk.customer_note') }}：{{ cur.address_note }}</div></div>
            <div class="row">
              <a class="btn grow" :href="mapUrl(cur)" target="_blank" rel="noopener" data-act="navigate">{{ t('navigate') }}</a>
              <a class="btn grow" :href="'tel:' + contactPhone(cur)">{{ t('call') }}</a>
            </div>
            <div v-if="contactApps(cur).length || cur.address_photo" class="small" data-testid="rider-contact">
              <span v-for="c in contactApps(cur)" :key="c.field">{{ c.label }} <b>{{ c.value }}</b>　</span>
              <a v-if="cur.address_photo" :href="`/api/v1/rider/tasks/${cur.delivery!.id}/address-photo`" target="_blank" rel="noopener" data-testid="rider-door-photo">{{ t('oc.door_photo') }} ›</a>
            </div>
            <div class="row between"><span class="muted">{{ t('bags') }} {{ cur.bags }} · {{ due(cur) ? t('wk.cod_short') : t('wk.prepaid') }}</span>
              <b v-if="due(cur)" class="amt">{{ money(collect(cur), cur.currency) }}</b></div>
          </div>

          <button v-if="st(cur) === 'picked_up'" class="btn primary block big" :disabled="busy" data-act="arrive" @click="act(cur, 'arrive')">{{ t('wk.i_arrived') }}</button>

          <template v-else>
            <div v-if="due(cur)" class="card stack cash">
              <div class="row between"><span class="k">{{ t('wk.due') }}</span><b class="amt" style="font-size:28px" data-testid="rider-due">{{ money(door.online ? collectOnline(cur) : collect(cur), cur.currency) }}</b></div>
              <div v-if="!door.online && cur.cash_off" class="small muted" data-testid="rider-cash-off">{{ cashOffLine(cur.cash_off, cur.currency) }}</div>
              <div v-if="said(cur).text" class="small" :style="{ color: said(cur).short ? 'var(--bad)' : 'var(--brand-dark)' }" data-testid="rider-tender">{{ said(cur).text }}</div>
              <div class="seg light" data-testid="door-pay">
                <button :class="{ on: !door.online }" data-testid="door-cash" @click="door.online = false">{{ t('ck.rider_cash') }}</button>
                <button :class="{ on: door.online }" data-testid="door-online" @click="payOnline">{{ t('ck.rider_online') }}</button>
              </div>
              <div v-if="door.online" class="quick">
                <button v-for="c in door.list ?? []" :key="c.id" :class="{ on: door.channel === c.id }" data-testid="door-channel" @click="door.channel = c.id">{{ channelName(c) }}</button>
                <span v-if="door.list && !door.list.length" class="small muted">{{ t('ck.no_channels') }}</span>
                <span v-if="door.failed" class="small" style="color: var(--bad)" data-testid="door-channels-failed">{{ t('wk.channels_failed') }}
                  <button type="button" class="btn link small" data-testid="door-channels-retry" @click="payOnline">{{ t('retry') }}</button></span>
              </div>
              <template v-else>
              <label class="field" style="margin:0"><span>{{ t('wk.received') }}</span>
                <input v-model="cash.value" type="number" inputmode="decimal" min="0" step="0.01" name="collected" /></label>
              <div class="quick">
                <button :class="{ on: diff === 0 }" @click="cash.value = String(toMajor(collect(cur)))">{{ t('wk.exact', { amt: money(collect(cur), cur.currency) }) }}</button>
                <button v-for="v in quick" :key="v" :class="{ on: got === toMinor(v) }" :data-quick="v" @click="cash.value = String(v)">{{ money(toMinor(v), cur.currency) }}</button>
              </div>
              <div v-if="diff > 0" class="muted small" data-testid="change">{{ t('wk.change', { got: money(got, cur.currency), change: money(diff, cur.currency) }) }}</div>
              <div v-else-if="diff < 0" class="small" style="color:var(--warn)">{{ t('wk.short', { amt: money(-diff, cur.currency) }) }}</div>
              </template>
            </div>
            <div v-else class="banner ok">{{ t('wk.prepaid') }} · {{ t('wk.no_cash') }}</div>
            <div class="card stack" data-testid="proof">
              <div class="row between">
                <span>{{ t('wk.photo') }} <span v-if="cur.delivery?.proof_at" class="tag ok" data-testid="proof-done">{{ t('wk.photo_done') }}</span></span>
                <label class="btn small" :class="{ disabled: photo.busy }">{{ cur.delivery?.proof_at ? t('wk.photo_again') : t('wk.photo_take') }}
                  <input type="file" accept="image/*" capture="environment" name="proof" hidden :disabled="photo.busy" @change="addPhoto(cur, $event)" /></label>
              </div>
              <div class="small muted">{{ t('wk.photo_hint') }}</div>
              <div v-if="photo.error" class="banner bad small">{{ photo.error }}</div>
            </div>
            <button class="btn primary block big" :disabled="busy || (due(cur) && door.online && !door.channel)" data-act="deliver" @click="deliver(cur)">
              {{ due(cur) && door.online ? t('wk.confirm_deliver') : due(cur) ? t('wk.confirm_deliver_cash', { amt: money(collect(cur), cur.currency) }) : t('wk.confirm_deliver') }}</button>
          </template>
          <button class="btn link block" style="color:var(--bad)" data-act="problem" @click="prob.open = true">{{ t('wk.cannot_deliver') }}</button>
        </template>
      </div>

      <div v-if="prob.open" class="sheet-mask" @click.self="prob.open = false">
        <div class="sheet" data-testid="problem-sheet">
          <div class="sheet-body stack">
            <h2>{{ t('wk.problem') }}</h2><p class="muted small">{{ t('wk.problem_hint') }}</p>
            <div class="quick"><button v-for="r in reasons" :key="r" :class="{ on: prob.reason === t(r) }" @click="prob.reason = t(r)">{{ t(r) }}</button></div>
            <textarea v-model="prob.reason" rows="2" name="reason" :placeholder="t('reason')"></textarea>
            <button class="btn primary block big" :disabled="!prob.reason.trim() || busy" data-act="submit-problem" @click="fail(cur)">{{ t('wk.submit') }}</button>
          </div>
        </div>
      </div>
    </template>

    <!-- the list -->
    <div v-else class="section stack">
      <div v-if="!online" class="banner warn">{{ t('offline') }}</div>
      <div v-if="queue.ops.length" class="banner warn" data-testid="ops-waiting">{{ t('wk.ops_waiting', { n: queue.ops.length }) }}</div>
      <div v-if="notice" class="banner warn" data-testid="rider-notice">{{ notice }}</div>
      <div v-if="error" class="banner bad">{{ error }}</div>

      <div v-if="tab === 'tasks' && duty.loaded" class="card duty" :class="{ on: duty.on }" data-testid="duty" :data-on="duty.on" :data-geo="duty.geo">
        <div class="row between">
          <div><b>{{ duty.on ? t('wk.duty.on') : t('wk.duty.off') }}</b>
            <div class="small muted" data-testid="geo-text">{{ geoText }}</div></div>
          <button class="btn" :class="{ primary: !duty.on }" :disabled="dutyBusy" data-act="duty" @click="toggleDuty">{{ duty.on ? t('wk.duty.end') : t('wk.duty.start') }}</button>
        </div>
        <div v-if="duty.on && active && duty.geo !== 'denied' && duty.geo !== 'unsupported'" class="small muted">{{ t(native ? 'wk.geo.app' : 'wk.geo.screen') }}</div>
        <button v-if="native && duty.on && duty.geo === 'denied'" class="btn small" @click="openAppSettings">{{ t('wk.app_settings') }}</button>
      </div>

      <template v-if="tab === 'tasks'">
        <div v-for="c in mycash" :key="c.branch_id" class="card stack wk-mycash" data-testid="rider-mycash" :data-branch="c.branch_id">
          <div v-if="c.held" class="row between"><b>{{ t('rf.my.title') }}<span v-if="mycash.length > 1" class="small muted"> · {{ c.branch }}</span></b>
            <b class="amt" data-testid="rider-mycash-held">{{ money(c.held, c.currency) }}</b></div>
          <div v-if="c.held" class="small muted" data-testid="rider-mycash-parts">{{ t('rf.my.parts', { t: money(c.taken, c.currency), f: money(c.float, c.currency) }) }}</div>
          <div v-if="c.short" class="small" style="color:var(--bad)" data-testid="rider-mycash-short">{{ mycash.length > 1 && !c.held ? c.branch + ' · ' : '' }}{{ t('rf.short', { s: money(c.short, c.currency) }) }}</div>
        </div>
        <div v-if="!current.length" class="card muted" data-testid="rider-empty">{{ t('no_tasks') }}</div>
        <div v-for="o in current" :key="o.id" class="card stack" :class="{ fresh: st(o) === 'assigned' }" :data-delivery="o.public_no">
          <div class="row between"><b class="no"><span v-if="o.day_seq" class="rseq" data-testid="rider-seq">{{ seqText(o) }}</span>{{ o.public_no }} <i v-if="brandOf(o)" class="wbrand" data-testid="rider-brand" :style="{ background: brandOf(o)!.color }">{{ brandOf(o)!.name }}</i> <span v-if="o.scheduled_for" class="tag info">{{ whenText(o.scheduled_for, o.timezone) }}</span>
            <span v-if="addons(o).length" class="tag addon">{{ t('ao.tag') }}</span></b>
            <span class="tag" :class="st(o) === 'assigned' ? 'brand' : 'info'">{{ st(o) === 'assigned' ? t('wk.to_pickup') : t('f.' + o.fulfillment_status) }}</span></div>
          <div v-if="st(o) === 'assigned'" class="line"><span class="pt s"></span><span>{{ branchName }} ·
            <b :style="{ color: o.packing_status === 'packed' ? 'var(--ok)' : 'var(--warn)' }">{{ o.packing_status === 'packed' ? `${t('p.packed')} ${o.bags ?? ''} ${t('bags')}` : t('not_packed') }}</b></span></div>
          <div class="line"><span class="pt"></span><span><AddrText :o="o" :lead="o.zone_name ? o.zone_name + ' · ' : ''" />
            <span v-if="addrChanged(o)" class="tag bad" data-testid="rider-addr-tag">{{ t('oe.tag.addr') }}</span>
            <span v-if="o.old_address" class="small muted wk-old"> {{ t('oe.old_addr') }}: <s>{{ oldAddrText(o) }}</s></span></span></div>
          <div v-if="unseen(o)" class="banner small" :class="addrChanged(o) ? 'bad' : 'warn'" data-testid="rider-changed-card">{{ t('oe.rd.bar', { fields: changedFields(o), time: changeTime(o) }) }}</div>
          <div class="row between small muted"><span>{{ itemsText(o) }}</span>
            <span style="white-space:nowrap">{{ due(o) ? t('wk.cod_short') : t('wk.prepaid') }} <span v-if="due(o) && was(o)" class="small muted">{{ was(o) }} </span><b v-if="due(o)" style="color:var(--brand-dark);font-size:16px">{{ money(collect(o), o.currency) }}</b></span></div>
          <div v-if="said(o).text" class="small" :style="{ color: said(o).short ? 'var(--bad)' : 'var(--brand-dark)' }" data-testid="rider-tender-card">{{ said(o).text }}</div>
          <button class="btn block" :class="{ primary: st(o) === 'assigned' }" data-act="open" @click="open(o)">{{ st(o) === 'assigned' ? t('wk.go_pickup') : t('wk.continue') }}</button>
        </div>
      </template>

      <template v-else>
        <div class="card row" style="text-align:center">
          <div class="grow"><b style="font-size:22px" data-testid="n-delivered">{{ done.filter(o => st(o) === 'delivered').length }}</b><div class="small muted">{{ t('wk.delivered_n') }}</div></div>
          <div class="grow"><b style="font-size:22px">{{ done.filter(o => st(o) === 'failed').length }}</b><div class="small muted">{{ t('wk.failed_n') }}</div></div>
        </div>
        <div class="muted small">{{ t('wk.today') }}</div>
        <div v-for="o in done" :key="o.id" class="card row between" :data-done="o.public_no">
          <span><b><template v-if="o.day_seq">{{ seqText(o) }} · </template>{{ o.public_no }}</b> <i v-if="brandOf(o)" class="wbrand" :style="{ background: brandOf(o)!.color }">{{ brandOf(o)!.name }}</i> · {{ o.zone_name }}</span>
          <span class="row" style="gap:8px">
            <router-link v-if="o.rider_chat" class="btn small" data-testid="rider-chat-done" :to="`/work/chat/${o.id}`">{{ t(o.rider_chat.open ? 'rc.contact_customer' : 'rc.history') }}<i v-if="o.rider_chat.unread" class="wk-num">{{ o.rider_chat.unread > 99 ? '99+' : o.rider_chat.unread }}</i></router-link>
            <span class="tag" :class="st(o) === 'delivered' ? 'ok' : 'bad'">{{ t('f.' + o.fulfillment_status) }}</span></span>
        </div>
        <div v-if="!done.length" class="card muted">{{ t('wk.done_empty') }}</div>
      </template>
    </div>
  </div>
</template>

<style scoped>
/* the store's number of the day, what the counter calls the bag (docs/ORDER_SEQ_DESIGN.md §5.1) */
.rseq { font-size: 1.5em; font-weight: 900; margin-inline-end: 8px; }
.wbrand { font-style: normal; color: #fff; font-weight: 700; font-size: 12px; border-radius: 5px; padding: 0 6px; line-height: 18px; display: inline-block; vertical-align: 1px; white-space: nowrap; }
.tag.addon { background: #fff1e0; color: #b45309; border-color: #f5c48a; }
.wk-changed { gap: 4px; }
.wk-old { display: block; color: #6b7280; }
.wk-old.marked { color: inherit; }
.wk-chat { display: flex; gap: 6px; align-items: center; justify-content: center; }
.wk-num { display: inline-grid; place-items: center; min-width: 18px; height: 18px; padding: 0 5px; border-radius: 9px; background: #e5352b; color: #fff; font-size: 11px; font-style: normal; font-weight: 700; margin-inline-start: 6px; }
</style>
