<script setup lang="ts">
// Rider identity: the deliveries assigned to this person. A list of task
// cards, and one page per delivery with a single main button for the next
// step: pick up, arrived, delivered (with the cash collected).
import OrderNoLine from '../OrderNoLine.vue'
import AddrText from '../AddrText.vue'
import ZoneTag from '../ZoneTag.vue'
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
import { callPhone, contactApps, contactName } from '../../addresses'
import '../openapi/platformStrings'
import { telHref } from '../../dial'
import { shopPhone } from '../../phoneText'
import { shrink } from '../../photo'
import { duty, flush, loadDuty, openAppSettings, setDuty, track } from './duty'
import { native } from './native'
import { askNotifications } from './push'
import '../../riderChat'
import { enqueue, overlay, queue, send, useQueue } from './offline'
import { addrMarked, changedFields, diffLine, oldAddrText } from '../../orderEdit'
import { MONEY_FIELDS } from '../../orderFields'
import { cashKeys, cashOffLine, cashRule, tenderLine, type CashRule } from '../../cash'
import { amountLine } from '../../cashChange'
import { apiChangeError, changeSplit, planAtDoor, riderChangeLine, storesMore, type ChangeTo } from '../../change'
import { seqText } from '../../seq'
import { runTag } from '../../runTag'
import '../../seqWords'
import '../../riderFloat'
import HandoffDigits from '../HandoffDigits.vue'
import { maskedNo, printOk, waitLeft, type HandoffCheckResult, type HandoffOrder } from '../../handoffCheck'
import '../../handoffWords'
import { useNow } from '../../now'
import { FAIL_CODES, clock as mmss, needsPhoto, needsWait, photoTaken, waitEnd } from '../../deliveryFail'
import { keepPhoto, later, sendLater, supersede } from './laterPhoto'
import { photoRefused } from './photoKeys'
import RiderTrouble from './RiderTrouble.vue'
import RiderTakeover from './RiderTakeover.vue'
import type { RiderTrouble as Trouble, SwapLine } from '../../riderSwap'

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
// a breakdown told to the store, and bags this rider is sent to take over (docs/RIDER_SWAP_DESIGN.md §4.1, §4.4)
const trouble = ref<Trouble | null>(null)
const takeovers = ref<SwapLine[]>([])
const error = ref('')
const notice = ref('')
const busy = ref(false)

const { online, refreshNow } = useLive(() => '/rider/events', async () => {
  for (const r of await send()) {
    // a ticket checked on the phone without signal that the server found wrong (docs/HANDOFF_CHECK_DESIGN.md §5.5)
    notice.value = r.code === 'CHECK_WRONG' ? t('hc.offline_wrong', { no: r.no })
      : t(r.code === 'NOT_ASSIGNED' ? 'wk.op_reassigned' : 'wk.op_refused', { no: r.no, why: r.message })
  }
  await reloadUser() // posts may have been changed by a manager
  const res = await get<{ tasks: Order[]; cash?: MyCash[]; trouble?: Trouble | null; takeovers?: SwapLine[] | null }>('/rider/tasks')
  fetched.value = res.tasks
  mycash.value = res.cash ?? []
  trouble.value = res.trouble ?? null
  takeovers.value = res.takeovers ?? []
  localStorage.setItem(CACHE, JSON.stringify(fetched.value))
  localStorage.setItem(CASH, JSON.stringify(mycash.value))
  void loadDuty(); void flush()
  // door photos kept without signal follow the steps they belong to (docs/DELIVERY_FAIL_DESIGN.md §4.1)
  if (later.ids.length && !queue.ops.length) void sendLater()
})
window.addEventListener('online', refreshNow)
onBeforeUnmount(() => { window.removeEventListener('online', refreshNow); track(false) })

const st = (o: Order) => o.delivery?.status ?? ''
const current = computed(() => tasks.value.filter(o => ['assigned', 'picked_up', 'arrived'].includes(st(o))))
const done = computed(() => tasks.value.filter(o => ['delivered', 'failed'].includes(st(o))).reverse())
// failed and still with the store to decide: the rider brings it back (docs/DELIVERY_FAIL_DESIGN.md §4.1)
const carrying = computed(() => tasks.value.filter(o => st(o) === 'failed' && o.fulfillment_status === 'delivery_failed'))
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
    const zl = e instanceof ApiError ? apiChangeError(code, e.details, o.currency) : ''
    error.value = code === 'NOT_ASSIGNED' ? t('wk.reassigned') : code === 'NOT_RIDER' ? t('wk.only_rider')
      : code === 'CHECK_REQUIRED' ? t('hc.required') : code === 'CHECK_WRONG' ? t('hc.bad.plain')
      : code === 'AMOUNT_CHANGED' && d ? t('lq.rd.just', { from: money(d.expected ?? 0, o.currency), to: money(d.due ?? 0, o.currency) })
      : code === 'UPDATE_APP' ? t('lq.rd.update')
      // the change the customer has put into their balance (docs/CHANGE_TO_BALANCE_DESIGN.md §4.5)
      : zl ? zl
      // the wait at the door, the photo (docs/DELIVERY_FAIL_DESIGN.md §4.1)
      : code === 'WAIT_NOT_OVER' ? t('sb.r.not_over', { time: mmss(Number((e as ApiError).details?.left ?? 0) * 1000) })
      : code === 'PHOTO_REQUIRED' ? t('sb.r.photo_need')
      // a 商家拼单's bag nobody came for (SJ30)
      : code === 'RUN_WAIT' ? t('rk.r.wait', { time: mmss(new Date(String((e as ApiError).details?.from ?? '')).getTime() - Date.now()) })
      : code === 'RUN_PHOTO' ? t('rk.r.photo') : code === 'RUN_NO_SHELF' ? t('rk.r.no_shelf') : (e as Error).message
  }
  await refreshNow()
  busy.value = false
  return ok
}

// ---- 出发前核对订单号 (docs/HANDOFF_CHECK_DESIGN.md §5) ----
// An order at the counter of a store that checks: the rider types the last 3
// digits of the order number on the bag's ticket before it leaves.
const checking = (o: Order) => st(o) === 'assigned' && !!o.check
// digits typed without signal that the phone's print took (Q9), by order:
// they go with the pickup, which the server checks again
const typedOff = reactive<Record<number, string>>({})
const isChecked = (o: Order) => !!o.check?.checked || !!typedOff[o.id]
// the bags at the counter: this rider's packed orders to check (§5.2)
const counter = computed(() => current.value.filter(o => checking(o) && o.packing_status === 'packed'))
const counterChecked = computed(() => counter.value.filter(isChecked))
const seqOf = (h: HandoffOrder | Order) => runTag(h) || seqText(h) || h.public_no
const goText = computed(() => {
  const ok = counterChecked.value, bags = ok.reduce((n, o) => n + (o.bags ?? 0), 0)
  if (ok.length < counter.value.length) return t('hc.go_some', { seqs: ok.map(seqOf).join('、') })
  return ok.length > 1 ? t('hc.go_n', { n: ok.length, b: bags }) : t('hc.go_b', { b: bags })
})
const hc = reactive<{ msg: string; tone: '' | 'ok' | 'bad' | 'warn'; choose: HandoffOrder[]; digits: string; fails: number; wait: string; now: number; busy: boolean }>(
  { msg: '', tone: '', choose: [], digits: '', fails: 0, wait: '', now: Date.now(), busy: false })
const box = ref<InstanceType<typeof HandoffDigits> | null>(null)
const waiting = computed(() => !!hc.wait && new Date(hc.wait).getTime() > hc.now)
const waitText = computed(() => waitLeft(hc.wait, hc.now))
const clock = setInterval(() => { if (hc.wait) hc.now = Date.now() }, 1000)
onBeforeUnmount(() => clearInterval(clock))
watch(openId, () => { hc.msg = ''; hc.tone = ''; hc.choose = []; hc.digits = '' })
const say = (msg: string, tone: typeof hc.tone) => { hc.msg = msg; hc.tone = tone }
// what the server said of the digits (§5.4)
function told(res: HandoffCheckResult, o: Order | null) {
  hc.fails = res.fails
  if (res.wait_until) { hc.wait = res.wait_until; hc.now = Date.now() }
  if (res.waiting) return say('', '')
  if (res.choose?.length) { hc.choose = res.choose; return say(t('hc.choose', { list: res.choose.map(seqOf).join(' / ') }), 'warn') }
  if (res.checked) {
    if (o && res.checked.order_id !== o.id) return say(t('hc.mine_other', { other: seqOf(res.checked), seq: seqOf(o) }), 'warn')
    return say(o ? t('hc.ok') : t('hc.mine_ok', { seq: seqOf(res.checked) }), 'ok')
  }
  if (res.ok) return say('', '')
  const x = res.other
  say(!x ? t('hc.bad.plain') : x.state === 'rider' ? t('hc.bad.rider', { seq: seqOf(x), name: x.rider_name ?? '' })
    : x.state === 'none' ? t('hc.bad.none', { seq: seqOf(x) }) : t('hc.bad.gone', { seq: seqOf(x) }), 'bad')
}
// Without signal the phone checks the digits with each order's print (Q9):
// right or wrong only, not whose.
function checkHere(d: string, o: Order | null) {
  const mineAll = current.value.filter(checking)
  const hits = mineAll.filter(x => printOk(x.check?.print, d))
  const pick = o && hits.some(x => x.id === o.id) ? [o] : hits
  if (pick.length > 1) {
    hc.choose = pick.map(x => ({ task_id: x.delivery!.id, order_id: x.id, public_no: x.public_no, day_seq: x.day_seq, seq_day: x.seq_day, seq_today: x.seq_today }))
    return say(t('hc.choose', { list: pick.map(seqOf).join(' / ') }), 'warn')
  }
  if (!pick.length) return say(t('hc.offline_bad'), 'bad')
  typedOff[pick[0].id] = d
  if (o && pick[0].id !== o.id) return say(t('hc.mine_other', { other: seqOf(pick[0]), seq: seqOf(o) }), 'warn')
  say(t('hc.offline_ok'), 'ok')
}
// 3 digits typed: on a delivery's page (o) or on the list (null)
async function typed(d: string, o: Order | null) {
  say('', ''); hc.choose = []; hc.digits = d; hc.busy = true; error.value = ''
  try {
    told(await post<HandoffCheckResult>(o ? `/rider/tasks/${o.delivery!.id}/check` : '/rider/check', { digits: d }), o)
    void refreshNow()
  } catch (e) {
    const code = e instanceof ApiError ? e.code : ''
    if (code === 'NETWORK') checkHere(d, o)
    else say(code === 'NOTHING_TO_CHECK' ? t('hc.nothing') : code === 'NOT_ASSIGNED' ? t('wk.reassigned') : (e as Error).message, 'bad')
  }
  hc.busy = false
  box.value?.clear()
}
// two of the rider's own orders end alike: the one they say they hold
async function chose(h: HandoffOrder, o: Order | null) {
  const d = hc.digits
  hc.choose = []
  try {
    told(await post<HandoffCheckResult>(`/rider/tasks/${h.task_id}/check`, { digits: d }), o)
    void refreshNow()
  } catch (e) {
    if (e instanceof ApiError && e.code === 'NETWORK' && h.order_id) { typedOff[h.order_id] = d; say(t('hc.offline_ok'), 'ok') }
    else say((e as Error).message, 'bad')
  }
}
// out with what was checked: the pickup of each, as the old button did
const pickBody = (o: Order) => typedOff[o.id] ? { check_digits: typedOff[o.id] } : {}
async function pickup(o: Order) {
  if (await act(o, 'pickup', pickBody(o))) delete typedOff[o.id]
}
async function goAll() {
  // first, not once they are out: by then the rider may have typed the next bag's digits
  say('', '')
  for (const o of [...counterChecked.value]) {
    if (!(await act(o, 'pickup', pickBody(o)))) break
    delete typedOff[o.id]
  }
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
// The change the customer chose to have put into their balance at the store (docs/CHANGE_TO_BALANCE_DESIGN.md §4.5,
// LQ14): worked out here from what they really hand over, the way the server does, so the rider sees what to give
// back before confirming. At the door the rider may give it a way that stores less when the customer says so
// (cash, or the notes back); to store more than they chose is not the rider's to decide.
const chosen = (o: Order) => o.change_to ?? 'cash'
const stores = (o: Order) => due(o) && chosen(o) !== 'cash'
const doorWay = ref<ChangeTo | ''>('')
// More than they chose (or any of it, when they chose nothing) is stored only on the customer's yes at the door
// (§4.4, LQ14): the rider asks them, taps the way and confirms; the customer is told at once, with the rider's
// name, and may say "不是我同意的". door_rule is the rule for that, on the orders where it can be done.
const yes = ref(false)
watch(() => cur.value?.id, () => { doorWay.value = ''; yes.value = false })
const plan = computed(() => cur.value ? planAtDoor(got.value, collect(cur.value), chosen(cur.value), doorWay.value, cur.value.tender_change?.rule,
  yes.value, cur.value.door_rule) : null)
function pickWay(o: Order, to: ChangeTo | '') {
  const more = !!to && storesMore(to, chosen(o))
  if (more && !(yes.value && doorWay.value === to) && !confirm(t('zl.r.yes_ask'))) return
  doorWay.value = to; yes.value = more
}
// what the door may offer on a yes: all of it stored, and (for a customer who chose nothing) the notes back with
// the rest stored, when the notes make a part of the change
const moreWays = computed<ChangeTo[]>(() => {
  const o = cur.value, r = o?.door_rule, p = plan.value
  if (!o || !due(o) || !r?.allowed || !p || p.change <= 0 || chosen(o) === 'credit') return []
  const out: ChangeTo[] = ['credit']
  if (chosen(o) === 'cash' && r.notes.length) {
    const n = changeSplit(p.change, 'notes', r.notes)
    if (n.back > 0 && n.store > 0) out.push('notes')
  }
  return out
})
watch(moreWays, ws => { if (yes.value && doorWay.value && !ws.includes(doorWay.value)) { doorWay.value = ''; yes.value = false } })
// the notes back and the rest stored is offered when the customer chose to store it all and the notes make a part of it
const canNotes = computed(() => {
  const o = cur.value, r = o?.tender_change?.rule
  if (!o || chosen(o) !== 'credit' || !r?.allowed || !r.notes.length || !plan.value) return false
  const n = changeSplit(plan.value.change, 'notes', r.notes)
  return n.back > 0 && n.store > 0
})
watch(canNotes, ok => { if (!ok && doorWay.value === 'notes') doorWay.value = '' })
const planBlock = computed(() => {
  const p = plan.value, o = cur.value
  if (!p?.err || !o) return ''
  const a = { c: money(p.change, o.currency), s: money(p.max ?? 0, o.currency) }
  return p.err === 'CHANGE_TOO_BIG' ? t('zl.r.block.CHANGE_TOO_BIG', a) : t('zl.r.block.CHANGE_OFF', a)
})
const wayLine = (o: Order) => riderChangeLine(o)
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
  // given: what the customer handed over, by which the server works out the change that goes into their balance
  // and what comes back in cash; change_to when the way was changed at the door
  if (await act(o, 'deliver', online ? { collected_amount: 0, pay: { type: 'online', channel_id: door.channel }, expect_due }
    : due(o) ? { collected_amount: kept, expect_due, given: got.value, change_to: doorWay.value || undefined, agreed: plan.value?.agreed || undefined }
      : { collected_amount: 0, expect_due })) void back()
}

// ---- photo at the door (optional) ----
const photo = reactive({ busy: false, error: '' })
async function addPhoto(o: Order, e: Event) {
  const input = e.target as HTMLInputElement, file = input.files?.[0]
  input.value = ''
  if (!file) return
  photo.busy = true; photo.error = ''
  let small: Blob | null = null
  try {
    small = await shrink(file)
    // this one is the delivery's photo now: one kept from before is not sent over it
    await supersede(o.delivery!.id)
    await sendFile(`/rider/tasks/${o.delivery!.id}/proof`, 'proof', new File([small], 'proof.jpg', { type: 'image/jpeg' }))
    await refreshNow()
  } catch (err) {
    // no signal, or the server cannot take it just now: the phone keeps it and sends it later
    // (docs/DELIVERY_FAIL_DESIGN.md §4.1, Q3); only what the server turned down is said to have failed
    if (small && !photoRefused(err)) {
      if (!(await keepPhoto(o.delivery!.id, small))) photo.error = t('wk.photo_offline')
    } else photo.error = t('wk.photo_failed')
  }
  photo.busy = false
}
// the door photo of this trip: sent, or kept on the phone for later
const hasPhoto = (o: Order) => photoTaken(o.delivery) || later.ids.includes(o.delivery?.id ?? 0)
const photoKept = (o: Order) => !photoTaken(o.delivery) && later.ids.includes(o.delivery?.id ?? 0)

// ---- problem sheet (docs/DELIVERY_FAIL_DESIGN.md §4.1, mockup 01) ----
// Cannot reach the customer: wait at the door first, the customer told; a
// refusal or no answer needs a photo of the door. The rider does not say
// whose fault it is.
const prob = reactive({ open: false, code: '', note: '' })
function openProblem(code = '') { prob.open = true; prob.code = code; prob.note = '' }
// on the way, a vehicle that broke down is told to the store, which sends someone to take the bags over
// (docs/RIDER_SWAP_DESIGN.md §4.1); at the door it is a failed delivery as before (§4.10)
const onRoad = computed(() => current.value.filter(o => st(o) === 'picked_up').length)
const troubleBox = ref<InstanceType<typeof RiderTrouble> | null>(null)
function pickCode(c: string) {
  if (c === 'vehicle' && cur.value && st(cur.value) === 'picked_up') { prob.open = false; troubleBox.value?.open(); return }
  prob.code = c
}
const now = useNow(1000)
const waitFor = (o: Order) => o.delivery?.wait_for || 10
const waitEndAt = computed(() => waitEnd(cur.value?.delivery))
const waitLeftMs = computed(() => waitEndAt.value == null ? null : waitEndAt.value - now.value)
// a bag of a 商家拼单 to one place: how long until one nobody came for may be left (SJ30)
const runLeftMs = (o: Order) => !o.run_trip || !o.delivery?.arrived_at ? 0
  : Math.max(0, new Date(o.delivery.arrived_at).getTime() + o.run_trip.wait * 60000 - now.value)
const waitOver = computed(() => waitLeftMs.value != null && waitLeftMs.value <= 0)
const waitShare = computed(() => waitLeftMs.value == null || !cur.value ? 0 : Math.min(1, 1 - waitLeftMs.value / (waitFor(cur.value) * 60000)))
const canReport = computed(() => {
  const o = cur.value, c = prob.code
  if (!o || !c || (c === 'other' && !prob.note.trim())) return false
  if (needsWait(c) && !waitOver.value) return false
  return !needsPhoto(c) || hasPhoto(o)
})
async function startWait(o: Order) {
  if (await act(o, 'wait')) prob.open = false
}
async function fail(o: Order) {
  if (!canReport.value) return
  if (await act(o, 'fail', { code: prob.code, reason: prob.note.trim(), photo_later: photoKept(o) })) {
    prob.open = false; prob.code = ''; prob.note = ''; void back()
  }
}
// a call or a message to the customer, counted for the store (§4.3); without
// signal it waits with the other steps
function contact(o: Order, kind: 'call' | 'text') {
  if (!['picked_up', 'arrived'].includes(st(o))) return
  if (queue.ops.length) { enqueue(o, 'contact', { kind }); return }
  post(`/rider/tasks/${o.delivery!.id}/contact`, { kind }).then(() => refreshNow(), e => {
    if (e instanceof ApiError && e.code === 'NETWORK') enqueue(o, 'contact', { kind })
  })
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
        <button class="back" data-testid="task-back" @click="back">‹ <template v-if="runTag(cur)">{{ runTag(cur) }} · </template><template v-else-if="cur.day_seq">{{ seqText(cur) }} · </template>{{ cur.public_no }} <i v-if="brandOf(cur)" class="wbrand" :style="{ background: brandOf(cur)!.color }">{{ brandOf(cur)!.name }}</i></button>
        <span class="tag" :class="st(cur) === 'assigned' ? 'brand' : 'info'">{{ st(cur) === 'assigned' ? t('wk.to_pickup') : t('f.' + cur.fulfillment_status) }}</span>
      </div>
      <div class="section stack">
        <div v-if="!online" class="banner warn">{{ t('offline') }}</div>
        <div v-if="queue.ops.length" class="banner warn" data-testid="ops-waiting">{{ t('wk.ops_waiting', { n: queue.ops.length }) }}</div>
        <div v-if="error" class="banner bad" data-testid="task-error">{{ error }}</div>
        <RiderTrouble ref="troubleBox" :trouble="trouble" :on-road="onRoad" :currency="cur.currency" :timezone="cur.timezone" :now="now"
          :card="!!cur.trouble" :button="false" @changed="refreshNow" @error="m => error = m" />
        <OrderNoLine :no="cur.order_no" />
        <!-- at the counter: the last 3 digits are on the ticket only (docs/HANDOFF_CHECK_DESIGN.md Q7) -->
        <div v-if="!cur.order_no && cur.check" class="small" data-testid="order-id-masked"><span class="muted">{{ t('on.id') }}</span> <b class="hc-no">{{ maskedNo(cur.check.no_head) }}</b></div>
        <!-- write to the customer: from the moment the order is this rider's -->
        <router-link v-if="cur.rider_chat" class="btn block wk-chat" data-testid="rider-chat-open" :to="`/work/chat/${cur.id}`">
          <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M4.5 6.5A2.5 2.5 0 0 1 7 4h10a2.5 2.5 0 0 1 2.5 2.5v7A2.5 2.500 0 0 1 17 16h-5l-4.500 4v-4H7a2.500 2.500 0 0 1-2.500-2.500z" /></svg>
          {{ t('rc.contact_customer') }}<i v-if="cur.rider_chat.unread" class="wk-num" data-testid="rider-chat-unread">{{ cur.rider_chat.unread > 99 ? '99+' : cur.rider_chat.unread }}</i></router-link>

        <!-- the store changed the details while this was the rider's -->
        <div v-if="mine(cur)" class="banner stack wk-changed" :class="addrChanged(cur) ? 'bad' : 'warn'" data-testid="rider-changed">
          <b>{{ t('oe.rd.bar', { fields: changedFields(cur), time: changeTime(cur) }) }}</b>
          <div v-if="addrChanged(cur)" data-testid="rider-addr-changed">{{ t('oe.rd.addr') }}</div>
          <div v-for="d in (cur.changed!.diff ?? []).filter(x => !MONEY_FIELDS.includes(x.field))" :key="d.field" class="small">{{ diffLine(d, cur.timezone) }}</div>
          <!-- a new discount on the way: what to collect at the door now, and why (mockup 02) -->
          <div v-if="cur.changed!.amount" class="small" data-testid="rider-amount-changed"><b>{{ amountLine(cur.changed!.amount, cur.currency, 'lq.rd.amount') }}</b>
            <div>{{ t('lq.rd.why', { s: cur.changed!.amount.why }) }}</div></div>
          <!-- a delivery platform's order is paid on the platform: its fee is none of the rider's to collect -->
          <div v-if="cur.changed!.money && cur.order_type !== 'platform'" class="small" data-testid="rider-fee-changed"><b>{{ t('oe.rd.money', { from: money(cur.changed!.money.fee_from, cur.currency), to: money(cur.changed!.money.fee_to, cur.currency) }) }}</b></div>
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
              <span v-if="due(cur)"><span v-if="was(cur)" class="small muted" data-testid="rider-was">{{ was(cur) }} </span><b class="amt">{{ money(collect(cur), cur.currency) }}</b></span><b v-else style="color:var(--ok)" data-testid="rider-no-cash">{{ t(cur.order_type === 'platform' ? 'wk.platform_paid' : 'wk.no_cash') }}</b></div></div>
          <!-- the ticket's last 3 digits first (docs/HANDOFF_CHECK_DESIGN.md §5.3, mockup 03) -->
          <template v-if="cur.check">
            <div v-if="!cur.check.printed" class="banner warn small" data-testid="hc-not-printed">{{ t('hc.not_printed') }}</div>
            <div class="card stack hc-card" data-testid="hc-task" :data-checked="isChecked(cur)">
              <template v-if="!isChecked(cur)">
                <b>{{ t('hc.type_one', { seq: seqOf(cur) }) }}</b>
                <HandoffDigits ref="box" :state="hc.tone === 'bad' ? 'bad' : ''" :disabled="waiting || hc.busy" :label="t('hc.type_one', { seq: seqOf(cur) })" @done="d => typed(d, cur)" />
                <div class="small muted">{{ t('hc.where') }}</div>
              </template>
              <b v-else class="hc-ok" data-testid="hc-ok">✓ {{ t('hc.ok') }}</b>
              <div v-if="hc.msg" class="banner small" :class="hc.tone === 'ok' ? 'ok' : hc.tone === 'bad' ? 'bad' : 'warn'" data-testid="hc-msg">{{ hc.msg }}</div>
              <div v-if="hc.choose.length" class="quick"><button v-for="h in hc.choose" :key="h.task_id" type="button" data-testid="hc-choose" @click="chose(h, cur)">{{ t('hc.choose_btn', { seq: seqOf(h) }) }}</button></div>
              <div v-if="waiting" class="small hc-wait" data-testid="hc-wait">{{ t('hc.wait', { time: waitText }) }}</div>
              <div v-else-if="hc.fails >= 2 && hc.tone === 'bad'" class="small muted">{{ t('hc.fails', { n: hc.fails }) }}</div>
            </div>
            <button class="btn primary block big" :disabled="cur.packing_status !== 'packed' || busy || !isChecked(cur)" data-act="pickup" @click="pickup(cur)">
              {{ isChecked(cur) ? t('hc.go_b', { b: cur.bags ?? 0 }) : t('hc.first') }}</button>
          </template>
          <button v-else class="btn primary block big" :disabled="cur.packing_status !== 'packed' || busy" data-act="pickup" @click="act(cur, 'pickup')">{{ t('wk.confirm_pickup_n', { n: cur.bags ?? 0 }) }}</button>
        </template>

        <!-- on the way, then at the door -->
        <template v-else>
          <div class="card stack">
            <div><b style="font-size:16px">{{ contactName(cur) }}</b> <span v-if="callPhone(cur)" class="muted" data-testid="rider-phone">{{ shopPhone(callPhone(cur)) }}</span>
              <span v-if="cur.contact_pin" class="tag" data-testid="rider-pin">{{ t('oa.p.o.pin', { pin: cur.contact_pin }) }}</span>
              <div v-if="cur.platform?.push?.deliver_by" class="small muted" data-testid="rider-deliver-by">{{ t('oa.p.o.deliver_by', { at: whenText(cur.platform.push.deliver_by, cur.timezone) }) }}</div>
              <div class="wk-addr"><AddrText :o="cur" />
                <ZoneTag v-if="cur.zone_name" :name="cur.zone_name" :color="cur.zone_color" />
                <span v-if="cur.zone_distance_m" class="tag warn">{{ t('outside_zone', { n: cur.zone_distance_m }) }}</span></div>
              <div v-if="cur.old_address" class="small wk-old" :class="{ marked: addrChanged(cur) }" data-testid="rider-old-address">
                <span v-if="addrChanged(cur)" class="tag bad">{{ t('oe.tag.addr') }}</span> {{ t('oe.old_addr') }}: <s>{{ oldAddrText(cur) }}</s></div>
              <div v-if="cur.address_note" class="banner warn small" style="margin-top:6px">{{ t('wk.customer_note') }}：{{ cur.address_note }}</div></div>
            <div class="row">
              <a class="btn grow" :href="mapUrl(cur)" target="_blank" rel="noopener" data-act="navigate">{{ t('navigate') }}</a>
              <a class="btn grow" :href="telHref(callPhone(cur))" data-act="call" @click="contact(cur, 'call')">{{ t('call') }}</a>
            </div>
            <div v-if="contactApps(cur).length || cur.address_photo" class="small" data-testid="rider-contact">
              <span v-for="c in contactApps(cur)" :key="c.field">{{ c.label }} <b>{{ c.value }}</b>　</span>
              <a v-if="cur.address_photo" :href="`/api/v1/rider/tasks/${cur.delivery!.id}/address-photo`" target="_blank" rel="noopener" data-testid="rider-door-photo">{{ t('oc.door_photo') }} ›</a>
            </div>
            <div class="row between"><span class="muted">{{ t('bags') }} {{ cur.bags }} · {{ due(cur) ? t('wk.cod_short') : t('wk.prepaid') }}</span>
              <b v-if="due(cur)" class="amt">{{ money(collect(cur), cur.currency) }}</b></div>
          </div>

          <!-- waiting at the door for a customer the rider cannot reach (docs/DELIVERY_FAIL_DESIGN.md §4.1, mockup 01) -->
          <div v-if="waitLeftMs != null" class="card stack wk-wait" :class="{ over: waitOver }" data-testid="rider-wait">
            <div class="row between"><b>{{ t('sb.r.waiting') }}</b>
              <b class="wk-clock" data-testid="rider-wait-left">{{ waitOver ? t('sb.r.over') : t('sb.r.left', { time: mmss(waitLeftMs) }) }}</b></div>
            <div class="wk-bar"><i :style="{ width: Math.round(waitShare * 100) + '%' }"></i></div>
            <div class="small muted">{{ t('sb.r.told', { n: cur.delivery!.wait_minutes || waitFor(cur) }) }} · {{ t('sb.r.came') }}</div>
            <div class="row">
              <a class="btn grow" :href="telHref(callPhone(cur))" data-act="wait-call" @click="contact(cur, 'call')">{{ t('sb.r.call') }}</a>
              <router-link v-if="cur.rider_chat" class="btn grow" data-act="wait-text" :to="`/work/chat/${cur.id}`" @click="contact(cur, 'text')">{{ t('sb.r.text') }}</router-link>
            </div>
            <div class="small muted" data-testid="rider-wait-counts">{{ t('sb.r.counts', { c: cur.delivery!.calls ?? 0, m: cur.delivery!.texts ?? 0 }) }}</div>
            <button class="btn block" :class="{ danger: waitOver }" :disabled="!waitOver || busy" data-act="wait-report" @click="openProblem('unreachable')">
              {{ waitOver ? t('sb.r.report') : t('sb.r.not_over', { time: mmss(waitLeftMs) }) }}</button>
          </div>

          <button v-if="st(cur) === 'picked_up'" class="btn primary block big" :disabled="busy" data-act="arrive" @click="act(cur, 'arrive')">{{ t('wk.i_arrived') }}</button>

          <template v-else>
            <div v-if="due(cur)" class="card stack cash">
              <div class="row between"><span class="k">{{ t('wk.due') }}</span><b class="amt" style="font-size:28px" data-testid="rider-due">{{ money(door.online ? collectOnline(cur) : collect(cur), cur.currency) }}</b></div>
              <div v-if="!door.online && cur.cash_off" class="small muted" data-testid="rider-cash-off">{{ cashOffLine(cur.cash_off, cur.currency) }}</div>
              <div v-if="!door.online && wayLine(cur)" class="banner small" :class="cur.tender_change?.why ? 'warn' : 'info'" data-testid="rider-way">{{ wayLine(cur) }}
                <span v-if="!cur.tender_change?.why" class="muted"> · {{ t(chosen(cur) === 'notes' ? 'zl.r.chosen_notes' : 'zl.r.chosen_credit') }}</span></div>
              <div v-else-if="said(cur).text" class="small" :style="{ color: said(cur).short ? 'var(--bad)' : 'var(--brand-dark)' }" data-testid="rider-tender">{{ said(cur).text }}</div>
              <div v-if="cur.delivery?.change" class="small muted" data-testid="rider-change">{{ t('rf.w.change', { s: money(cur.delivery.change, cur.currency) }) }}</div>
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
              <template v-if="(stores(cur) || moreWays.length) && plan && diff > 0">
                <div v-if="planBlock" class="banner bad small" data-testid="rider-way-block">{{ planBlock }}</div>
                <div v-else-if="plan.store > 0" class="small wk-keep" data-testid="rider-way-plan" :data-store="plan.store" :data-back="plan.back" :data-agreed="plan.agreed ? 1 : 0">
                  {{ plan.back > 0 ? t('zl.r.plan_notes', { b: money(plan.back, cur.currency), s: money(plan.store, cur.currency) }) : t('zl.r.plan_credit', { s: money(plan.store, cur.currency) }) }}
                  <span v-if="plan.agreed" class="tag" data-testid="rider-way-agreed">{{ t('zl.r.agreed') }}</span></div>
                <div v-else-if="stores(cur)" class="muted small" data-testid="rider-way-plan" data-store="0" :data-back="plan.back">{{ t('zl.r.plan_cash', { b: money(plan.back, cur.currency) }) }}</div>
                <div v-else class="muted small" data-testid="change">{{ t('wk.change', { got: money(got, cur.currency), change: money(diff, cur.currency) }) }}</div>
                <div class="small muted">{{ t(stores(cur) ? 'zl.r.way' : 'zl.r.offer') }}</div>
                <div class="quick" data-testid="rider-way-pick">
                  <button :class="{ on: plan.to === chosen(cur) }" data-way="" @click="pickWay(cur, '')">{{ t(stores(cur) ? 'zl.r.to_chosen' : 'zl.r.keep_cash') }}</button>
                  <button v-if="canNotes" :class="{ on: plan.to === 'notes' && chosen(cur) !== 'notes' }" data-way="notes" @click="pickWay(cur, 'notes')">{{ t('zl.r.to_notes') }}</button>
                  <button v-if="stores(cur)" :class="{ on: plan.to === 'cash' }" data-way="cash" @click="pickWay(cur, 'cash')">{{ t('zl.r.to_cash') }}</button>
                  <button v-for="w in moreWays" :key="w" :class="{ on: yes && plan.to === w }" :data-way="w" data-more="1" @click="pickWay(cur, w)">
                    {{ t(w === 'credit' ? 'zl.r.more_credit' : 'zl.r.more_notes') }}</button>
                </div>
              </template>
              <div v-else-if="diff > 0" class="muted small" data-testid="change">{{ t('wk.change', { got: money(got, cur.currency), change: money(diff, cur.currency) }) }}</div>
              <div v-else-if="diff < 0" class="small" style="color:var(--warn)">{{ t('wk.short', { amt: money(-diff, cur.currency) }) }}</div>
              </template>
            </div>
            <div v-else class="banner ok">{{ cur.order_type === 'platform' ? t('wk.platform_paid') : t('wk.prepaid') + ' · ' + t('wk.no_cash') }}</div>
            <!-- a 商家拼单 to one place: hand over by number, a paid bag nobody came for left at the shelf (SJ29, SJ30) -->
            <div v-if="cur.run_trip" class="card stack wk-run" data-testid="rider-run-trip">
              <div class="row between"><b class="rseq">{{ runTag(cur) }}</b><span class="small muted">{{ cur.run_trip.place }}</span></div>
              <div class="small">{{ t('rk.r.hand') }}</div>
              <template v-if="!due(cur) && cur.run_trip.shelf">
                <div class="small muted">{{ t('rk.r.shelf', { n: cur.run_trip.wait, shelf: cur.run_trip.shelf }) }}</div>
                <button class="btn block" :disabled="busy || runLeftMs(cur) > 0 || !cur.delivery?.proof_at" data-act="run-leave" @click="act(cur, 'leave')">
                  {{ runLeftMs(cur) > 0 ? t('rk.r.wait', { time: mmss(runLeftMs(cur)) }) : !cur.delivery?.proof_at ? t('rk.r.photo') : t('rk.r.leave') }}</button>
              </template>
              <div v-else class="small muted" data-testid="rider-run-back">{{ t('rk.r.back', { n: cur.run_trip.wait }) }}</div>
            </div>
            <div class="card stack" data-testid="proof">
              <div class="row between">
                <span>{{ t('wk.photo') }} <span v-if="cur.delivery?.proof_at" class="tag ok" data-testid="proof-done">{{ t('wk.photo_done') }}</span></span>
                <label class="btn small" :class="{ disabled: photo.busy }">{{ cur.delivery?.proof_at ? t('wk.photo_again') : t('wk.photo_take') }}
                  <input type="file" accept="image/*" capture="environment" name="proof" hidden :disabled="photo.busy" @change="addPhoto(cur, $event)" /></label>
              </div>
              <div class="small muted">{{ t('wk.photo_hint') }}</div>
              <div v-if="photo.error" class="banner bad small">{{ photo.error }}</div>
            </div>
            <button class="btn primary block big" :disabled="busy || (due(cur) && door.online && !door.channel) || (due(cur) && !door.online && !!planBlock)" data-act="deliver" @click="deliver(cur)">
              {{ due(cur) && door.online ? t('wk.confirm_deliver') : due(cur) ? t('wk.confirm_deliver_cash', { amt: money(collect(cur), cur.currency) }) : t('wk.confirm_deliver') }}</button>
          </template>
          <button class="btn link block" style="color:var(--bad)" data-act="problem" @click="openProblem()">{{ t('wk.cannot_deliver') }}</button>
        </template>
      </div>

      <div v-if="prob.open" class="sheet-mask" @click.self="prob.open = false">
        <div class="sheet" data-testid="problem-sheet">
          <div class="sheet-body stack">
            <h2>{{ t('wk.problem') }}</h2><p class="muted small">{{ t('wk.problem_hint') }}</p>
            <b class="small">{{ t('sb.r.why') }}</b>
            <div class="quick"><button v-for="c in FAIL_CODES" :key="c" :class="{ on: prob.code === c }" :data-code="c" @click="pickCode(c)">{{ t('sb.code.' + c) }}</button></div>
            <div v-if="st(cur) === 'picked_up'" class="small muted" data-testid="problem-vehicle-hint">{{ t('jj.r.vehicle_hint') }}</div>
            <!-- cannot reach them: wait at the door first (Q1) -->
            <template v-if="needsWait(prob.code) && waitLeftMs == null">
              <p class="small" data-testid="wait-hint">{{ t('sb.r.start_hint', { n: waitFor(cur) }) }}</p>
              <button class="btn primary block big" :disabled="busy" data-act="start-wait" @click="startWait(cur)">{{ t('sb.r.start_wait', { n: waitFor(cur) }) }}</button>
            </template>
            <template v-else-if="prob.code">
              <div v-if="needsWait(prob.code) && !waitOver" class="banner warn small" data-testid="wait-not-over">{{ t('sb.r.not_over', { time: mmss(waitLeftMs ?? 0) }) }}</div>
              <!-- no answer or a refusal: a photo of the door (Q3) -->
              <div v-if="needsPhoto(prob.code)" class="card stack" data-testid="fail-photo">
                <div class="row between">
                  <span>{{ t('sb.r.photo') }}
                    <span v-if="photoTaken(cur.delivery)" class="tag ok" data-testid="fail-photo-done">{{ t('wk.photo_done') }}</span>
                    <span v-else-if="photoKept(cur)" class="tag warn" data-testid="fail-photo-kept">{{ t('sb.r.photo_kept') }}</span></span>
                  <label class="btn small" :class="{ disabled: photo.busy, primary: !hasPhoto(cur) }">{{ hasPhoto(cur) ? t('wk.photo_again') : t('wk.photo_take') }}
                    <input type="file" accept="image/*" capture="environment" name="fail-proof" hidden :disabled="photo.busy" @change="addPhoto(cur, $event)" /></label>
                </div>
                <div v-if="!hasPhoto(cur)" class="small" style="color: var(--bad)">{{ t(prob.code === 'refused' ? 'sb.r.photo_refused' : 'sb.r.photo_need') }}</div>
                <div v-if="photo.error" class="banner bad small">{{ photo.error }}</div>
              </div>
              <textarea v-model="prob.note" rows="2" name="reason" :placeholder="t(prob.code === 'other' ? 'sb.r.note_other' : 'sb.r.note')"></textarea>
              <button class="btn primary block big" :disabled="!canReport || busy" data-act="submit-problem" @click="fail(cur)">{{ t('sb.r.report') }}</button>
            </template>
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
        <RiderTakeover v-if="takeovers.length" :swaps="takeovers" :currency="current[0]?.currency ?? mycash[0]?.currency ?? 'PHP'"
          :timezone="takeovers[0]?.timezone ?? current[0]?.timezone" :now="now" @changed="refreshNow" />
        <RiderTrouble :trouble="trouble" :on-road="onRoad" :currency="current[0]?.currency ?? mycash[0]?.currency ?? 'PHP'" :timezone="trouble?.timezone ?? current[0]?.timezone"
          :now="now" @changed="refreshNow" @error="m => error = m" />
        <div v-for="c in mycash" :key="c.branch_id" class="card stack wk-mycash" data-testid="rider-mycash" :data-branch="c.branch_id">
          <div v-if="c.held" class="row between"><b>{{ t('rf.my.title') }}<span v-if="mycash.length > 1" class="small muted"> · {{ c.branch }}</span></b>
            <b class="amt" data-testid="rider-mycash-held">{{ money(c.held, c.currency) }}</b></div>
          <div v-if="c.held" class="small muted" data-testid="rider-mycash-parts">{{ t('rf.my.parts', { t: money(c.taken, c.currency), f: money(c.float, c.currency) }) }}</div>
          <div v-if="c.short" class="small" style="color:var(--bad)" data-testid="rider-mycash-short">{{ mycash.length > 1 && !c.held ? c.branch + ' · ' : '' }}{{ t('rf.short', { s: money(c.short, c.currency) }) }}</div>
        </div>
        <!-- at the counter: one box for every bag, then out with all of them (docs/HANDOFF_CHECK_DESIGN.md §5.2, mockup 02) -->
        <div v-if="counter.length" class="card stack hc-card" data-testid="hc-counter">
          <b>{{ t('hc.counter') }}</b>
          <div v-for="o in counter" :key="o.id" class="row between hc-row" :data-hc="o.public_no" :data-checked="isChecked(o)">
            <span><b class="rseq">{{ seqOf(o) }}</b><span class="small muted">{{ o.public_no }} · {{ o.bags ?? 0 }} {{ t('bags') }}</span>
              <span v-if="!o.check!.printed" class="small hc-warn"> · {{ t('hc.not_printed') }}</span></span>
            <span class="tag" :class="isChecked(o) ? 'ok' : 'warn'">{{ isChecked(o) ? '✓ ' + t('hc.done') : t('hc.todo') }}</span>
          </div>
          <template v-if="counter.some(o => !isChecked(o))">
            <div class="small">{{ t('hc.type') }}</div>
            <HandoffDigits ref="box" :state="hc.tone === 'bad' ? 'bad' : ''" :disabled="waiting || hc.busy" :label="t('hc.type')" @done="d => typed(d, null)" />
            <div class="small muted">{{ t('hc.where') }}</div>
          </template>
          <div v-if="hc.msg" class="banner small" :class="hc.tone === 'ok' ? 'ok' : hc.tone === 'bad' ? 'bad' : 'warn'" data-testid="hc-msg">{{ hc.msg }}</div>
          <div v-if="hc.choose.length" class="quick"><button v-for="h in hc.choose" :key="h.task_id" type="button" data-testid="hc-choose" @click="chose(h, null)">{{ t('hc.choose_btn', { seq: seqOf(h) }) }}</button></div>
          <div v-if="waiting" class="small hc-wait" data-testid="hc-wait">{{ t('hc.wait', { time: waitText }) }}</div>
          <div v-else-if="hc.fails >= 2 && hc.tone === 'bad'" class="small muted">{{ t('hc.fails', { n: hc.fails }) }}</div>
          <button v-if="counterChecked.length" class="btn primary block big" :disabled="busy" data-testid="hc-go" @click="goAll">{{ goText }}</button>
        </div>
        <!-- failed: bring it back to the store (docs/DELIVERY_FAIL_DESIGN.md §4.1) -->
        <div v-for="o in carrying" :key="'b' + o.id" class="card stack wk-back" :data-back="o.public_no">
          <div class="row between"><b class="no"><span v-if="o.day_seq" class="rseq">{{ seqText(o) }}</span>{{ o.public_no }}</b>
            <span class="tag bad">{{ t('sb.r.back') }}</span></div>
          <div class="small">{{ t('sb.r.back_hint') }}</div>
          <div v-if="later.ids.includes(o.delivery!.id)" class="small muted" data-testid="rider-photo-later">{{ t('sb.r.photo_kept') }}</div>
        </div>
        <div v-if="!current.length && !carrying.length" class="card muted" data-testid="rider-empty">{{ t('no_tasks') }}</div>
        <div v-for="o in current" :key="o.id" class="card stack" :class="{ fresh: st(o) === 'assigned' }" :data-delivery="o.public_no">
          <div class="row between"><b class="no"><span v-if="o.day_seq" class="rseq" data-testid="rider-seq">{{ seqText(o) }}</span>{{ o.public_no }} <i v-if="brandOf(o)" class="wbrand" data-testid="rider-brand" :style="{ background: brandOf(o)!.color }">{{ brandOf(o)!.name }}</i> <span v-if="runTag(o)" class="tag warn" data-testid="rider-run">{{ runTag(o) }}</span> <span v-if="o.scheduled_for" class="tag info">{{ whenText(o.scheduled_for, o.timezone) }}</span>
            <span v-if="addons(o).length" class="tag addon">{{ t('ao.tag') }}</span></b>
            <span class="tag" :class="st(o) === 'assigned' ? 'brand' : 'info'">{{ st(o) === 'assigned' ? t('wk.to_pickup') : t('f.' + o.fulfillment_status) }}</span></div>
          <div v-if="st(o) === 'assigned'" class="line"><span class="pt s"></span><span>{{ branchName }} ·
            <b :style="{ color: o.packing_status === 'packed' ? 'var(--ok)' : 'var(--warn)' }">{{ o.packing_status === 'packed' ? `${t('p.packed')} ${o.bags ?? ''} ${t('bags')}` : t('not_packed') }}</b></span></div>
          <div class="line"><span class="pt"></span><span><ZoneTag v-if="o.zone_name" :name="o.zone_name" :color="o.zone_color" /> <AddrText :o="o" />
            <span v-if="addrChanged(o)" class="tag bad" data-testid="rider-addr-tag">{{ t('oe.tag.addr') }}</span>
            <span v-if="o.old_address" class="small muted wk-old"> {{ t('oe.old_addr') }}: <s>{{ oldAddrText(o) }}</s></span></span></div>
          <div v-if="unseen(o)" class="banner small" :class="addrChanged(o) ? 'bad' : 'warn'" data-testid="rider-changed-card">{{ t('oe.rd.bar', { fields: changedFields(o), time: changeTime(o) }) }}</div>
          <div class="row between small muted"><span>{{ itemsText(o) }}</span>
            <span style="white-space:nowrap">{{ due(o) ? t('wk.cod_short') : t('wk.prepaid') }} <span v-if="due(o) && was(o)" class="small muted">{{ was(o) }} </span><b v-if="due(o)" style="color:var(--brand-dark);font-size:16px">{{ money(collect(o), o.currency) }}</b></span></div>
          <div v-if="wayLine(o)" class="small" :style="{ color: o.tender_change?.why ? 'var(--warn)' : 'var(--brand-dark)' }" data-testid="rider-way-card">{{ wayLine(o) }}</div>
          <div v-else-if="said(o).text" class="small" :style="{ color: said(o).short ? 'var(--bad)' : 'var(--brand-dark)' }" data-testid="rider-tender-card">{{ said(o).text }}</div>
          <div v-if="o.delivery?.change" class="small muted" data-testid="rider-change-card">{{ t('rf.w.change', { s: money(o.delivery.change, o.currency) }) }}</div>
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
          <span><b><template v-if="o.day_seq">{{ seqText(o) }} · </template>{{ o.public_no }}</b> <i v-if="brandOf(o)" class="wbrand" :style="{ background: brandOf(o)!.color }">{{ brandOf(o)!.name }}</i> <ZoneTag v-if="o.zone_name" :name="o.zone_name" :color="o.zone_color" /></span>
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
.wk-keep { color: var(--ok); font-weight: 600; }
.wk-old.marked { color: inherit; }
.wk-chat { display: flex; gap: 6px; align-items: center; justify-content: center; }
.hc-card { border: 2px solid #f0d9b5; background: #fffaf2; }
.hc-row { padding: 4px 0; border-bottom: 1px dashed #eadfcd; }
.hc-row .rseq { font-size: 1.25em; }
.hc-warn, .hc-wait { color: var(--bad); }
.hc-ok { color: var(--ok); font-size: 16px; }
.hc-no { font-variant-numeric: tabular-nums; letter-spacing: .02em; }
.wk-wait { border: 2px solid #f0c27a; background: #fff8ec; }
.wk-wait.over { border-color: #e5a29a; background: #fff3f1; }
.wk-clock { font-variant-numeric: tabular-nums; color: #b45309; }
.wk-wait.over .wk-clock { color: var(--bad); }
.wk-bar { height: 6px; border-radius: 3px; background: #f3e3c6; overflow: hidden; }
.wk-bar i { display: block; height: 100%; background: #e0a43a; transition: width 1s linear; }
.wk-back { border: 1px solid #f0c6c0; background: #fff6f4; }
.btn.danger { background: var(--bad); border-color: var(--bad); color: #fff; }
.wk-num { display: inline-grid; place-items: center; min-width: 18px; height: 18px; padding: 0 5px; border-radius: 9px; background: #e5352b; color: #fff; font-size: 11px; font-style: normal; font-weight: 700; margin-inline-start: 6px; }
</style>
