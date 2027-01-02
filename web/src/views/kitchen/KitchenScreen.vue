<script setup lang="ts">
// The kitchen screen (docs/KITCHEN_SCREEN_DESIGN.md): the whole screen, no
// workbench menu. Each screen is set once, on the device (KS1): all-in-one
// (making and the pass, a switch on top), a station's screen (making only,
// dark) or the pass (packing, handing over, serving: KsExpo). One bar on top
// (stations, late, the summary view, just made, checklist, live, clock,
// settings), the alerts under it, the tickets in columns from the top down and
// page by page, what is still to make at the bottom. The rules it shows by are
// in kitchenScreen.ts.
import { computed, nextTick, onBeforeUnmount, onMounted, provide, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ApiError, get, post } from '../../api'
import { both, locale, pick, t, whenText } from '../../i18n'
import { useEvery, useLive } from '../../live'
import { useNow } from '../../now'
import { mergeOrders } from '../../orderMerge'
import { serverNow } from '../../serverClock'
import { parts, screenState } from '../../retry'
import { can, currentRole, homeFor, session } from '../../session'
import { featureLink, featureOff } from '../../features'
import { featureName } from '../../officeNav'
import { pagePerms } from '../../perms'
import { keepJSON, keepSet } from '../../keep'
import { tones } from '../../tones'
import { say, unlockVoice } from './ksVoice'
import { seqText } from '../../seq'
import { orderNoteText } from '../../notes'
import type { Order, OrderItem, OrderVoid, Station } from '../../types'
import { COL_GAP, allDay, byDue, spokenNo, columns, darkOn, expoColumns, goneHere, isOpen, lineBits, listener, nextAfter, readPick, readSettings, recallable, rushedAt, sameOrder, samePick,
  sharedNotes, summary, ticketLines, timerStart, tone, atStation, unackedVoids, voidHere, type Checks, type StationPick } from '../../kitchenScreen'
import KsTicket from './KsTicket.vue'
import KsExpo from './KsExpo.vue'
import KsDay from './KsDay.vue'
import KsSettings from './KsSettings.vue'
import RecipeCard from '../training/RecipeCard.vue'
import './ksStrings'
import '../../seqWords'
import '../dine/strings'
import '../../officeStrings'
import '../../voids'
import '../../checklist'
import '../../orderEdit'
import '../../riderSwap'
import '../../progress'
import '../training/itemStrings'

const router = useRouter()
const bid = session.branchId ?? 0
// a role that may not open the screen (docs/STAFF_ACCESS_DESIGN.md §6.4)
const blocked = computed(() => { const p = pagePerms('/kitchen'); return !!p && !can(...p) })
// 厨房 off: the orders are made on the order page (docs/MERCHANT_FEATURES_DESIGN.md §22)
const kitchenOff = featureOff('kitchen')
const owner = currentRole()?.role === 'owner'

// ---- this screen's settings, on the device (§11) ----
const set = reactive(readSettings(keepJSON<unknown>('ks-set', {}), window.innerWidth))
watch(set, v => keepSet('ks-set', JSON.stringify(v)), { deep: true })
const setOpen = ref(false)
const dark = computed(() => darkOn(set))

// the stations shown, per device and store: a screen usually stands at one or a few (KS1; review 5b80f72 F02-26)
const station = ref<StationPick>(readPick(keepJSON<unknown>(`kds-station-${bid}`, 'all')))
function setStation(v: StationPick) { station.value = v; page.value = 0; lit.value = null; keepSet(`kds-station-${bid}`, JSON.stringify(v)) }
// the all-in-one screen switches between making and the pass; the others do one (§4.1)
const side = ref<'cook' | 'out'>('cook')
const cooking = computed(() => set.kind === 'cook' || (set.kind === 'all' && side.value === 'cook'))
// whether the pass is on this screen; and what the screen looks out for now:
// the stations picked while it shows the making, everything while it shows
// the pass, which has no stations to pick (review 1184f67 F32-5)
const pass = computed(() => set.kind !== 'cook')
const here = computed<StationPick>(() => cooking.value ? station.value : 'all')
// the summary view instead of the tickets (KS20)
const view = ref<'tickets' | 'day'>('tickets')
watch(cooking, c => { if (!c) view.value = 'tickets' })

// ---- the data ----
const orders = ref<Order[]>([])
const target = ref(15)
const stations = ref<Station[]>([])
const error = ref('')
// The clocks. What the server wrote (when an order came, a good was made, a
// void) is counted against the server's time as far as this device can tell:
// a wall tablet 12 minutes fast showed every new ticket yellow (review
// 1184f67 F32-8). What this page noted itself (the last read, a rush's line)
// is counted on the device's own.
const sec = useNow(1000), slow = useNow(5000)
const secNow = computed(() => serverNow(sec.value)), slowNow = computed(() => serverNow(slow.value))
provide('ks-sec', secNow)

interface KitchenCk { name: string; list: string; post: string; clock: string; state: 'soon' | 'late' }
const ckItems = ref<KitchenCk[]>([])
const ckTip = ref(false)
async function readCk() {
  if (!bid) return
  const r = await get<{ items: KitchenCk[] }>(`/kitchen/branches/${bid}/checklists?lang=${locale.value}`).catch(() => null)
  if (r) ckItems.value = r.items
}
// the packer's ticks and bags, kept here: on the all-in-one screen the pass
// comes and goes with the switch on top (review 1184f67 F32-7)
const checks = reactive<Checks>({})
const ridersIn = ref<number[]>([])
interface Board { orders: Order[]; target_minutes?: number; riders_in?: number[] }
// shown: a board read, the whole or with the tickets of some orders put in
function show(list: Order[], b: Board) {
  const was = new Map(orders.value.map(o => [o.id, { open: openIds.value.has(o.id), lines: new Map(o.items.map(i => [i.id, i.prep_status])) }]))
  orders.value = list
  if (b.target_minutes) target.value = b.target_minutes
  if (b.riders_in) ridersIn.value = b.riders_in
  // what just changed takes no tap for a moment
  for (const o of list) {
    const b4 = was.get(o.id)
    if (!b4) continue
    if (b4.open !== openIds.value.has(o.id)) rest('o' + o.id)
    for (const i of o.items) if (b4.lines.has(i.id) && b4.lines.get(i.id) !== i.prep_status) rest('i' + i.id)
  }
  // ticks of orders that left the screen are forgotten
  const ids = new Set(list.map(o => o.id))
  for (const id of Object.keys(checks)) if (!ids.has(Number(id))) delete checks[Number(id)]
  ring()
}
// a hint that names the orders that changed reads just their tickets; all of
// it is read as the screen opens, after a line cut, when a hint was missed
// and every five minutes (docs/MERCHANT_PERF_DESIGN.md SD14)
async function loadSome(ids: number[]) {
  const riders = orders.value.some(o => o.delivery?.rider_id) ? '&riders=1' : ''
  const b = await get<Board>(`/kitchen/branches/${bid}/board?ids=${ids.join(',')}${riders}`)
  show(mergeOrders(orders.value, ids, b.orders, o => o.accepted_at), b)
}
const { online, lastSync, error: syncError, refreshNow } = useLive(() => bid && !blocked.value ? `/merchant/branches/${bid}/events` : null, async () => {
  void readCk()
  const r = await parts({
    board: () => get<Board>(`/kitchen/branches/${bid}/board`),
    stations: () => get<{ stations: Station[] }>(`/merchant/branches/${bid}/stations`),
  })
  const s = r.values.stations
  if (s) {
    stations.value = s.stations
    const known = readPick(station.value, s.stations.map(x => x.id))
    if (!samePick(known, station.value)) setStation(known)
  }
  const b = r.values.board
  if (!b) throw r.errors.board ?? new Error('board')
  show(b.orders, b)
}, { told: true, orders: loadSome, every: 30000 })
useEvery(60000, readCk) // soon turns late with the clock, which nobody tells of
const screen = computed(() => screenState(lastSync.value ? lastSync.value.getTime() : null, !!syncError.value, slow.value, 90000))

async function run(fn: () => Promise<unknown>) {
  error.value = ''
  try { await fn() } catch (e) { error.value = errText(e) }
  await refreshNow()
}
// why a tap did not go through, in the screen's language (the server's own
// words are English; review 1184f67 F32-28)
const ERRS: Record<string, string> = { NETWORK: 'ks.e.net', MANIFEST_CHANGED: 'conflict', INVALID_STATE: 'ks.e.state', NOT_FOUND: 'ks.e.state',
  ITEMS_NOT_READY: 'ks.e.items', FORBIDDEN: 'ks.e.perm' }
const errText = (e: unknown) => e instanceof ApiError ? t(ERRS[e.code] ?? 'ks.e.other', { code: e.code }) : (e as Error).message

// ---- tickets ----
const dine = (o: Order) => o.service_type === 'dine_in'
const accepted = computed(() => orders.value.filter(o => o.acceptance_status === 'accepted'))
const linesOf = (o: Order) => ticketLines(o, station.value)
// a cancelled order stays (grey) until someone says got it, or for its 10 minutes
const dismissed = reactive(new Set<number>())
const cancelled = computed(() => orders.value.filter(o => !dismissed.has(o.id) && goneHere(o, here.value, pass.value) && slowNow.value - Date.parse(o.closed_at ?? '') < 600000))
// voids (docs/VOID_ITEM_DESIGN.md §8.3): one the kitchen had started waits for 知道了 on the screens of its station
// (got it there, and it is gone everywhere: review 1184f67 F32-6), one not started shows struck a minute
const active = computed(() => stations.value.filter(s => s.active).map(s => s.id))
const unacked = computed(() => unackedVoids(orders.value).filter(x => voidHere(x.v, here.value, active.value)))
const voidsOf = (o: Order): OrderVoid[] => (o.voids ?? []).filter(v => v.needs_ack ? !v.ack_at && voidHere(v, station.value, active.value)
  : slowNow.value - new Date(v.at).getTime() < 60000 && (station.value === 'all' || station.value.includes(v.station_id ?? null)))
const ack = (id: number) => run(() => post(`/kitchen/voids/${id}/ack`))

// a ticket all made here turns green and leaves 3 seconds later (KS3); one whose last good went to another station or
// was taken off just leaves
const madeHere = (o: Order) => linesOf(o).some(i => i.needs_prep && i.prep_status === 'ready')
const openIds = computed(() => new Set(accepted.value.filter(o => linesOf(o).some(isOpen)).map(o => o.id)))
const doneAt = reactive(new Map<number, number>())
let wasOpen = new Set<number>(), wasStation: StationPick = station.value
watch(openIds, now => {
  if (wasStation !== station.value) { wasStation = station.value; wasOpen = now; doneAt.clear(); return }
  for (const id of wasOpen) if (!now.has(id) && accepted.value.some(o => o.id === id && madeHere(o))) {
    doneAt.set(id, Date.now())
    setTimeout(() => { if (!openIds.value.has(id)) doneAt.delete(id) }, 3000)
  }
  for (const id of now) doneAt.delete(id)
  wasOpen = now
})

interface Tk { o: Order; lines: OrderItem[]; start: number; rush: number | null; cancelled: boolean; done: boolean }
const tickets = computed<Tk[]>(() => {
  const list: Tk[] = []
  for (const o of cancelled.value) {
    const lines = o.items.filter(i => atStation(i, station.value))
    list.push({ o, lines: lines.length ? lines : o.items, start: 0, rush: null, cancelled: true, done: false })
  }
  for (const o of accepted.value) {
    const lines = linesOf(o)
    const open = lines.some(isOpen)
    if (!open && !doneAt.has(o.id)) continue
    list.push({ o, lines, start: timerStart(o, lines), rush: rushedAt(lines), cancelled: false, done: !open })
  }
  return list.sort((a, b) => byDue({ id: a.o.id, cancelled: a.cancelled, rush: a.rush, start: a.start, seq: a.o.day_seq ?? 0 },
    { id: b.o.id, cancelled: b.cancelled, rush: b.rush, start: b.start, seq: b.o.day_seq ?? 0 }))
})
const late = computed(() => tickets.value.filter(k => !k.cancelled && !k.done && tone(slowNow.value - k.start, target.value) === 'late'))

// the stations along the top: how many tickets have something for each (KS21)
const ticketsAt = (v: StationPick) => accepted.value.filter(o => ticketLines(o, v).some(isOpen)).length
const tabs = computed(() => stations.value.filter(s => s.active || ticketsAt([s.id]) > 0))
const unassigned = computed(() => stations.value.length ? ticketsAt([null]) : 0)
// a station's screen does not show what no station has: it says that there is some (review 1184f67 F32-15)
const unseen = computed(() => set.kind === 'cook' && station.value !== 'all' && !station.value.includes(null) ? unassigned.value : 0)
const isPick = (v: StationPick) => samePick(station.value, v)
const PALETTE = ['#c2410c', '#b42318', '#1d4ed8', '#047857', '#7c3aed', '#a16207', '#0e7490', '#be185d']
const marks = computed(() => new Map(stations.value.map((s, i) => [s.id, { short: [...pick(s.name, s.name_en)][0] ?? '', color: PALETTE[i % PALETTE.length] }])))
const stationMark = (id: number | null) => id === null ? null : marks.value.get(id) ?? null
const stName = (id: number | null) => id === null ? t('ks.none') : (s => s ? pick(s.name, s.name_en) : '')(stations.value.find(s => s.id === id))
const stationName = computed(() => station.value === 'all' ? t('ks.all') : station.value.map(stName).join(' + '))

// what is still to make on this screen, by good (KS19, KS21)
const goodName = (i: OrderItem) => pick(i.name, i.name_en)
const todo = computed(() => summary(tickets.value.filter(k => !k.cancelled).flatMap(k => k.lines), goodName))
const todoQty = computed(() => todo.value.reduce((n, x) => n + x.qty, 0))
const openTickets = computed(() => tickets.value.filter(k => !k.cancelled && !k.done).length)

// the summary view's cards, and one good lit up from the bottom bar (KS19, KS20)
const dayWords = { name: goodName, label: (o: Order) => dine(o) ? `${t('table')} ${o.table_name}` : seqText(o) || o.public_no,
  bits: (i: OrderItem, o: Order) => [...lineBits(i, { option: x => pick(x.name, x.name_en), extra: x => t('ks.extra', { x }) }), ...sharedNotes(i, orderNoteText(o))] }
const dayCards = computed(() => allDay(tickets.value.filter(k => !k.cancelled), dayWords))
const lit = ref<string | null>(null)
watch(todo, now => { if (lit.value && !now.some(x => x.name === lit.value)) lit.value = null })
const litOf = (k: Tk): 'on' | 'dim' | '' => !lit.value ? '' : k.lines.some(i => isOpen(i) && goodName(i) === lit.value) ? 'on' : 'dim'
const litText = computed(() => {
  const c = dayCards.value.find(x => x.name === lit.value)
  if (!c) return ''
  if (c.rows.length === 1 && !c.rows[0].label) return `${c.name} ${c.qty}`
  return t('ks.hl', { name: c.name, n: c.qty, rows: c.rows.map(r => `${r.label || t('ks.hl_plain')} ${r.qty}`).join(' · ') })
})
// back from the summary view to a ticket: its page, and it flashes. Which
// page it is on is known once the tickets, not there until now, are measured:
// measure() turns to it then (review 1184f67 F32-2)
const flash = ref(0)
let want = 0
function goTo(id: number) {
  view.value = 'tickets'
  want = id
  remeasure()
}
function light(id: number) {
  flash.value = id
  setTimeout(() => { if (flash.value === id) flash.value = 0 }, 2200)
}

// on a screen of some stations, the rest of the order in a line (同单还有)
function alsoText(o: Order): string {
  if (station.value === 'all') return ''
  const s = sameOrder(o, station.value)
  const n = (i: OrderItem) => goodName(i) + (i.qty > 1 ? ` ×${i.qty}` : '')
  const list = [...s.open.map(g => `${g.lines.map(n).join('、')}（${stName(g.station)}）`), ...s.made.map(i => `${n(i)} ✓`)]
  return list.length ? t('ks.also', { list: list.join('、') }) : t('ks.only', { s: stationName.value })
}

// ↶ 刚做好: bring back a ticket made just now (KS14)
const recallOpen = ref(false)
const recalls = computed(() => recallable(accepted.value, station.value))
function recall(x: { lines: OrderItem[] }) {
  recallOpen.value = false
  void run(async () => { for (const it of x.lines) await post(`/kitchen/items/${it.id}/undo?via=board`) })
}
const agoMin = (at: number) => Math.max(0, Math.floor((slowNow.value - at) / 60000))

// the pass: what is waiting there (§10)
const passCols = computed(() => expoColumns(orders.value))
const passCount = computed(() => passCols.value.pack.length + passCols.value.hand.length + passCols.value.serve.length)

// ---- the actions ----
// A line or a ticket that is being changed, or just changed, takes no tap for
// a second: two quick taps (gloves, grease) marked a ticket made and took it
// back, the second landing on 撤回 where 做好 had been, and with two taps set
// went from not started straight to made (review 1184f67 F32-1). Keys: 'i' +
// a line, 'o' + a ticket.
const still = reactive(new Set<string>())
const resting = new Map<string, number>()
function rest(key: string) {
  still.add(key)
  clearTimeout(resting.get(key))
  resting.set(key, window.setTimeout(() => { resting.delete(key); still.delete(key) }, 1000))
}
async function press(key: string, fn: () => Promise<unknown>) {
  if (still.has(key)) return
  still.add(key)
  await fn()
  if (!resting.has(key)) still.delete(key)
}
const act = (it: OrderItem, a: string) => run(() => post(`/kitchen/items/${it.id}/${a}?via=board`))
// a tap: done, or back (KS10); with two taps, started first (KS13)
function tap(k: Tk, it: OrderItem) {
  if (k.cancelled || !it.needs_prep) return
  void press('i' + it.id, () => act(it, it.prep_status === 'ready' ? 'undo' : set.taps === 2 && it.prep_status === 'pending' ? 'start' : 'ready'))
}
// 做好: every line still to make on this ticket here, at once (KS11)
function readyAll(k: Tk) {
  const items = k.lines.filter(isOpen).map(i => i.id)
  if (items.length) void press('o' + k.o.id, () => run(() => post(`/kitchen/orders/${k.o.id}/ready-lines?via=board`, { items, manifest_version: k.o.manifest_version })))
}
// 撤回 on a ticket just done: the lines made last (within a few seconds of each other)
function undoAll(k: Tk) {
  const made = k.lines.filter(i => i.needs_prep && i.prep_status === 'ready' && i.ready_at)
  const last = Math.max(...made.map(i => new Date(i.ready_at!).getTime()))
  void press('o' + k.o.id, () => run(async () => { for (const it of made.filter(i => last - new Date(i.ready_at!).getTime() < 5000)) await post(`/kitchen/items/${it.id}/undo?via=board`) }))
}

// a line's menu (KS12)
const menu = ref<{ k: Tk; it: OrderItem; moving: boolean } | null>(null)
function more(k: Tk, it: OrderItem) { if (!k.cancelled) menu.value = { k, it, moving: false } }
const menuTitle = computed(() => {
  const m = menu.value
  if (!m) return ''
  const where = dine(m.k.o) ? `${t('table')} ${m.k.o.table_name}` : seqText(m.k.o) || m.k.o.public_no
  return [where, `${m.it.qty} ${goodName(m.it)}`, ...m.it.options.map(o => pick(o.name, o.name_en))].join(' · ')
})
function menuDo(a: 'start' | 'undo') { const m = menu.value; menu.value = null; if (m) void act(m.it, a) }
function moveTo(v: number | null) {
  const m = menu.value
  menu.value = null
  if (m) void run(() => post(`/kitchen/items/${m.it.id}/station`, { station_id: v, reason: 'kitchen screen' }))
}
// a good with a manual opens its recipe card in large type (docs/TRAINING_DESIGN.md §7.3, Q19)
const manuals = ref<Record<number, { id: number; template: string }[]>>({})
if (bid) get<{ items: typeof manuals.value }>(`/work/training-items?branch=${bid}`).then(r => { manuals.value = r.items ?? {} }).catch(() => { /* the screen works without */ })
const howTo = (it: OrderItem) => manuals.value[it.item_id]?.[0]?.template
const card = ref<OrderItem | null>(null)
function showHow() { const m = menu.value; menu.value = null; if (m) card.value = m.it }
const extrasOf = (it: OrderItem) => [...it.options.map(o => both(o.name, o.name_en)), ...(it.note_tags ?? []).map(x => x.name), it.note].filter(Boolean).join(' · ')

// ---- sounds and the alerts (§9, KS22) ----
const soundOn = ref(false)
const anySound = computed(() => set.fresh || set.rush || set.void)
function unlock() { soundOn.value = true; tones([]); if (set.voice) unlockVoice() }
const chime = (kind: 'fresh' | 'rush' | 'void') => {
  if (!set[kind]) return
  if (kind === 'fresh') tones([[880, 0, 0.25, 0.22], [1320, 0.16, 0.35, 0.2]])
  else if (kind === 'rush') tones([[988, 0, 0.18, 0.25], [988, 0.22, 0.18, 0.25], [988, 0.44, 0.3, 0.25]])
  else tones([[660, 0, 0.45, 0.25], [440, 0.3, 0.45, 0.25]])
}
// read out loud too, when switched on and that sound is on (KS22): three at most, then how many more
const spoken = (o: Order) => dine(o) ? t('ks.v.table', { t: o.table_name }) : t('ks.v.no', { n: spokenNo(seqText(o) || o.public_no) })
function speak(kind: 'fresh' | 'rush' | 'void', lines: string[]) {
  if (!set.voice || !set[kind] || !soundOn.value || !lines.length) return
  for (const x of lines.slice(0, 3)) say(x, locale.value)
  if (lines.length > 3) say(t('ks.v.more', { n: lines.length - 3 }), locale.value)
}
const rushes = ref<{ key: string; text: string; at: number }[]>([])
const hear = listener()
function ring() {
  const news = hear(orders.value, here.value, pass.value, active.value)
  if (news.fresh.length) {
    chime('fresh')
    speak('fresh', news.fresh.map(({ o, kind }) => kind === 'new' ? t('ks.v.new', { kind: t(o.service_type), no: spoken(o) }) : t('ks.v.' + kind, { no: spoken(o) })))
  }
  if (news.rush.length) {
    chime('rush')
    for (const { key, o, it } of news.rush) rushes.value.push({ key, at: Date.now(), text: t('ks.a.rush', { no: dayWords.label(o), name: goodName(it) }) })
    speak('rush', [...new Set(news.rush.map(({ o }) => t('ks.v.rush', { no: spoken(o) })))])
  }
  if (news.voids.length || news.gone.length) {
    chime('void')
    speak('void', [...new Set([...news.voids.map(x => t('ks.v.void', { no: spoken(x.o) })), ...news.gone.map(o => t('ks.v.cancel', { no: spoken(o) }))])])
  }
}
// a rush's line folds away after 30 seconds
const rushNow = computed(() => rushes.value.filter(r => sec.value - r.at < 30000))
watch(rushNow, now => { if (now.length !== rushes.value.length) rushes.value = now })
const cancelText = (o: Order) => t('ks.a.cancel', { no: dayWords.label(o) })

// ---- columns and pages (KS16–KS18) ----
const area = ref<HTMLElement | null>(null), board = ref<HTMLElement | null>(null)
const areaW = ref(0), areaH = ref(0), page = ref(0), pages = ref(1)
const pageOf = ref(new Map<number, number>())
const list = computed(() => areaW.value > 0 && areaW.value < 640) // a phone: one column that scrolls (KS27)
// a phone's top bar in one line (KS27)
const narrow = ref(window.innerWidth < 640)
const onResize = () => { narrow.value = window.innerWidth < 640 }
const cols = computed(() => columns(areaW.value, set.font, set.cols))
const rtl = () => document.documentElement.dir === 'rtl'
const step = computed(() => areaW.value + COL_GAP)
const boardStyle = computed(() => list.value || !areaW.value ? {} : {
  columnCount: String(cols.value), columnGap: `${COL_GAP}px`, width: `${areaW.value}px`, height: `${areaH.value}px`,
  transform: `translateX(${(rtl() ? 1 : -1) * page.value * step.value}px)`,
})
function measure(pass = 0) {
  const b = board.value
  if (!b) return
  if (list.value) {
    for (const el of b.querySelectorAll<HTMLElement>(':scope > [data-testid=ks-ticket]')) el.dataset.page = '0'
    pages.value = 1; pageOf.value = new Map(); page.value = 0
    if (want) { showAt(want); want = 0 }
    return
  }
  const br = b.getBoundingClientRect()
  const x = (r: DOMRect) => rtl() ? br.right - r.right : r.left - br.left
  const x2 = (r: DOMRect) => rtl() ? br.right - r.left : r.right - br.left
  let far = 0, changed = false
  const at = new Map<number, number>()
  for (const el of b.querySelectorAll<HTMLElement>(':scope > [data-testid=ks-ticket]')) {
    const rects = [...el.getClientRects()]
    if (!rects.length) continue
    const p = Math.floor((x(rects[0]) + 2) / step.value)
    at.set(Number(el.dataset.id), p)
    el.dataset.page = String(p) // for the tests: which page to turn to
    for (const r of rects) far = Math.max(far, x2(r))
    // a ticket longer than a column goes on in the next, its first line there saying so
    let prev: number | null = null
    for (const ln of el.querySelectorAll<HTMLElement>('[data-line]')) {
      const lx = x(ln.getBoundingClientRect())
      const cont = rects.length > 1 && prev !== null && Math.abs(lx - prev) > 4
      if (cont !== ln.hasAttribute('data-cont')) { changed = true; if (cont) ln.setAttribute('data-cont', ''); else ln.removeAttribute('data-cont') }
      prev = lx
    }
  }
  if (changed && pass < 3) { requestAnimationFrame(() => measure(pass + 1)); return }
  pageOf.value = at
  pages.value = Math.max(1, Math.floor((far - 1) / step.value) + 1)
  if (want) { const p = at.get(want); if (p !== undefined) { page.value = p; light(want) } want = 0 }
  if (page.value > pages.value - 1) page.value = pages.value - 1
}
// on a phone the tickets are one column that scrolls (F32-12)
function showAt(id: number) {
  const a = area.value, el = a?.querySelector(`[data-testid=ks-ticket][data-id="${id}"]`)
  if (!a || !el) return
  a.scrollTo({ top: a.scrollTop + el.getBoundingClientRect().top - a.getBoundingClientRect().top, behavior: 'smooth' })
  light(id)
}
const remeasure = () => void nextTick(() => requestAnimationFrame(() => measure()))
watch([tickets, cols, () => set.font, () => set.names, areaW, areaH, cooking, view, () => station.value], remeasure, { flush: 'post' })
let ro: ResizeObserver | null = null
function size() { const a = area.value; if (a) { areaW.value = a.clientWidth; areaH.value = a.clientHeight } }
onMounted(() => {
  window.addEventListener('click', unlock, { once: true, capture: true })
  window.addEventListener('resize', onResize)
  ro = new ResizeObserver(size)
  watch(area, a => { ro?.disconnect(); if (a) { ro?.observe(a); size() } }, { immediate: true })
})
onBeforeUnmount(() => { ro?.disconnect(); window.removeEventListener('click', unlock, true); window.removeEventListener('resize', onResize) })
const later = computed(() => tickets.value.filter(k => (pageOf.value.get(k.o.id) ?? 0) > page.value).length)
// the late ones, one page after another and round again; on a phone one ticket after another
let lateAt = 0
function toLate() {
  const ids = late.value.map(k => k.o.id)
  if (list.value) { lateAt = ids[(ids.indexOf(lateAt) + 1) % ids.length]; showAt(lateAt) }
  else page.value = nextAfter(ids.map(id => pageOf.value.get(id) ?? 0), page.value) ?? page.value
}

const clockText = computed(() => new Date(slowNow.value).toLocaleTimeString(locale.value, { hour: '2-digit', minute: '2-digit' }))
function back() { void router.push(session.user ? homeFor(session.user) : '/work') }
</script>

<template>
  <div class="ks" :class="['f-' + set.font, 'k-' + set.kind, { dark, narrow }]" data-testid="kitchen-screen" :data-kind="set.kind">
    <div v-if="!bid" class="ks-msg"><div class="banner warn">{{ t('not_found') }}</div></div>
    <div v-else-if="blocked" class="ks-msg"><div class="banner warn" data-testid="no-perm">{{ t('rp.no_page') }}</div></div>
    <div v-else-if="kitchenOff" class="ks-msg"><div class="banner warn" data-testid="feature-off" data-feature="kitchen">{{ t('gj.page_off', { name: featureName('kitchen') }) }}
      <router-link v-if="owner" :to="featureLink('kitchen')" data-testid="feature-off-open">{{ t('gj.page_open') }} ›</router-link>
      <template v-else>{{ t('gj.page_ask') }}</template></div></div>
    <template v-else>
      <header class="ks-top" data-testid="ks-top" :data-kind="set.kind">
        <b class="ks-title" data-testid="ks-title"><template v-if="set.kind === 'expo'">{{ t('ks.x.title') }} <small>{{ t('ks.k.expo') }}</small></template>
          <template v-else-if="set.kind === 'cook'">{{ station === 'all' ? t('ks.title') : stationName }} <small>{{ t('ks.k.cook') }}</small></template>
          <template v-else>{{ t('ks.title') }} <small>{{ cooking ? stationName : t('ks.t.out') }}</small></template></b>
        <nav v-if="stations.length && set.kind === 'all' && cooking" class="ks-sts" data-testid="ks-stations">
          <button :class="{ on: station === 'all' }" data-station="all" @click="setStation('all')">{{ t('ks.all_s') }} <i>{{ openIds.size }}</i></button>
          <button v-for="st in tabs" :key="st.id" :class="{ on: isPick([st.id]) }" :data-station="st.id" @click="setStation([st.id])">{{ pick(st.name, st.name_en) }}<template v-if="!st.active"> ({{ t('disabled') }})</template> <i>{{ ticketsAt([st.id]) }}</i></button>
          <button v-if="unassigned > 0 || isPick([null])" class="warnc" :class="{ on: isPick([null]) }" data-station="none" @click="setStation([null])">{{ t('ks.none') }} <i>{{ unassigned }}</i></button>
          <button v-if="station !== 'all' && !tabs.some(st => isPick([st.id])) && !isPick([null])" class="on" data-station="some">{{ stationName }} <i>{{ openIds.size }}</i></button>
        </nav>
        <span v-else-if="set.kind === 'cook'" class="ks-chip on" data-testid="ks-cook-n">{{ t('ks.cook_n', { t: openTickets, q: todoQty }) }}</span>
        <button v-if="unseen > 0" class="ks-chip none" data-testid="ks-unseen" :title="t('ks.s.sts_none')" @click="setOpen = true">{{ t('ks.none') }} <i>{{ unseen }}</i></button>
        <nav v-if="set.kind === 'all'" class="ks-tabs">
          <button :class="{ on: side === 'cook' }" data-test="tab-cook" @click="side = 'cook'">{{ t('ks.t.cook') }}</button>
          <button :class="{ on: side === 'out' }" data-test="tab-out" @click="side = 'out'">{{ t('ks.t.out') }} <i>{{ passCount }}</i></button>
        </nav>
        <span v-if="set.kind === 'expo'" class="ks-counts" data-testid="ks-pass-n">
          <span class="ks-chip">{{ t('ks.x.wait') }} <i>{{ passCols.wait.length }}</i></span>
          <span class="ks-chip">{{ t('ks.x.pack') }} <i>{{ passCols.pack.length }}</i></span>
          <span class="ks-chip">{{ t('ks.x.hand') }} <i>{{ passCols.hand.length + passCols.serve.length }}</i></span>
        </span>
        <span class="grow"></span>
        <button v-if="late.length && cooking && view === 'tickets'" class="ks-chip bad" data-testid="ks-late" @click="toLate">{{ t('ks.late', { n: late.length }) }}</button>
        <button v-if="cooking" class="ks-chip" :class="{ on: view === 'day' }" data-testid="ks-day" @click="view = view === 'day' ? 'tickets' : 'day'">{{ view === 'day' ? t('ks.day_back') : t('ks.day') }}</button>
        <button v-if="cooking" class="ks-chip" data-testid="ks-recall" @click="recallOpen = true">↶ <span class="ks-wide">{{ t('ks.rc') }}</span></button>
        <span v-if="ckItems.length" class="ks-ckw">
          <button class="ks-chip" :class="{ warn: ckItems.some(x => x.state === 'late') }" data-testid="k-checklist" :title="t('ks.ck')" @click="ckTip = !ckTip">⏰ {{ ckItems.length }}</button>
          <div v-if="ckTip" class="ks-pop" data-testid="ks-ck-list">
            <div v-for="(x, i) in ckItems" :key="i" class="ks-ck" :data-state="x.state"><template v-if="x.state === 'late'">{{ t('dk.k.late') }}：</template>{{ x.clock }} {{ x.name }}<span v-if="x.post" class="muted">（{{ x.post }}）</span></div>
            <p class="muted">{{ t('dk.k.on_phone') }}</p>
          </div>
        </span>
        <span class="ks-live" :class="{ off: !online || screen === 'stale' || screen === 'failing' }" data-testid="ks-live"><i></i>{{ online && screen !== 'stale' && screen !== 'failing' ? t('ks.live') : t('ks.off') }}</span>
        <b class="ks-clock">{{ clockText }}</b>
        <button class="ks-chip" data-testid="ks-set" data-help="ks-set" :aria-label="t('ks.set')" :title="t('ks.set')" @click="setOpen = true">⚙</button>
      </header>

      <div class="ks-alerts" data-testid="ks-alerts">
        <div v-if="screen === 'never' || screen === 'stale' || screen === 'failing'" class="ks-al bad" data-testid="k-sync-bad">
          <b class="grow">{{ screen === 'never' ? t('kt.never') : screen === 'stale' ? t('kt.stale', { t: lastSync?.toLocaleTimeString() ?? '' }) : t('kt.failing') }}</b>
          <button class="ks-btn" @click="refreshNow()">{{ t('kt.retry') }}</button>
        </div>
        <div v-if="error" class="ks-al bad" data-testid="k-error"><span class="grow">{{ error }}</span><button class="ks-x" :aria-label="t('close')" @click="error = ''">×</button></div>
        <div v-for="x in unacked" :key="x.v.id" class="ks-al bad" data-testid="k-void-alert">
          <span class="grow"><b>{{ t('vd.k.alert', { n: x.v.qty, name: x.v.name, r: x.v.reason }) }}</b>
            <span class="small"> · {{ [seqText(x.o), dine(x.o) ? t('table') + ' ' + x.o.table_name : x.o.public_no].filter(Boolean).join(' · ') }} · {{ whenText(x.v.at, x.o.timezone).split(' ').pop() }}</span></span>
          <button class="ks-btn" data-testid="k-void-ack" @click="ack(x.v.id)">{{ t('vd.k.ack') }}</button>
        </div>
        <div v-for="r in rushNow" :key="r.key" class="ks-al warn" data-testid="ks-rush-alert"><b class="grow">{{ r.text }}</b></div>
        <div v-for="o in cancelled" :key="'c' + o.id" class="ks-al gray" data-testid="ks-cancel-alert"><span class="grow">{{ cancelText(o) }}</span>
          <button class="ks-btn" @click="dismissed.add(o.id)">{{ t('ks.ok') }}</button></div>
        <div v-if="anySound && !soundOn" class="ks-al info" data-testid="ks-sound"><span class="grow">🔔 {{ t('ks.a.sound') }}</span></div>
      </div>

      <main ref="area" class="ks-area" :class="{ list: list && cooking && view === 'tickets', pass: !cooking }">
        <KsDay v-if="cooking && view === 'day'" :cards="dayCards" :never="!lastSync" @go="goTo" />
        <template v-else-if="cooking">
          <div v-if="!tickets.length && lastSync" class="ks-empty" data-testid="ks-empty">{{ t('kitchen_empty') }}</div>
          <div ref="board" class="ks-board" :style="boardStyle" :data-page="page">
            <KsTicket v-for="k in tickets" :key="k.o.id" :o="k.o" :lines="k.lines" :target="target" :show-stations="station === 'all' && stations.length > 0"
              :has-stations="stations.length > 0" :station-mark="stationMark" :names="set.names" :taps="set.taps" :done="k.done" :cancelled="k.cancelled"
              :voids="voidsOf(k.o)" :void-alert="unacked.some(x => x.o.id === k.o.id)" :also="alsoText(k.o)" :lit="litOf(k)" :flash="flash === k.o.id" :still="still"
              @tap="it => tap(k, it)" @more="it => more(k, it)" @ready-all="readyAll(k)" @undo-all="undoAll(k)" @dismiss="dismissed.add(k.o.id)" />
          </div>
        </template>
        <KsExpo v-else :orders="orders" :run="run" :never="!lastSync" :checks="checks" :target="target" :stations="stations" :riders-in="ridersIn"
          :station-mark="stationMark" :names="set.names" />
      </main>

      <footer v-if="cooking && view === 'tickets'" class="ks-bot" data-testid="ks-bottom">
        <span class="ks-todo-h">{{ t('ks.todo') }}</span>
        <div class="ks-todo" data-testid="ks-todo">
          <button v-for="x in todo" :key="x.name" class="ks-sum" :class="{ on: lit === x.name }" :data-name="x.name" @click="lit = lit === x.name ? null : x.name">{{ x.name }} <b>{{ x.qty }}</b></button>
        </div>
        <template v-if="lit && litText">
          <span class="ks-lit" data-testid="ks-hl">{{ litText }}</span>
          <button class="ks-btn" data-testid="ks-hl-clear" @click="lit = null">{{ t('ks.hl_clear') }}</button>
        </template>
        <template v-if="!list && pages > 1">
          <span class="ks-pg" data-testid="ks-page">{{ t('ks.page', { p: page + 1, n: pages }) }}<template v-if="later"> · {{ t('ks.more_n', { n: later }) }}</template></span>
          <button v-if="page > 0" class="ks-btn" data-testid="ks-prev" @click="page--">◀ {{ t('ks.prev') }}</button>
          <button v-if="page < pages - 1" class="ks-btn dark" data-testid="ks-next" @click="page++">{{ t('ks.next') }} ▶</button>
        </template>
      </footer>
      <footer v-else-if="cooking" class="ks-bot" data-testid="ks-bottom">
        <span class="ks-todo-h grow">{{ t('ks.day_foot') }}</span>
        <button class="ks-btn dark" data-testid="ks-day-back" @click="view = 'tickets'">{{ t('ks.day_back') }}</button>
      </footer>

      <div v-if="recallOpen" class="ks-mask" data-testid="ks-recall-list" @click.self="recallOpen = false">
        <div class="ks-menu ks-rc">
          <div class="ks-menu-h">↶ {{ t('ks.rc_t') }}</div>
          <p v-if="!recalls.length" class="ks-rc-none">{{ t('ks.rc_none') }}</p>
          <div v-for="x in recalls" :key="x.o.id" class="ks-rc-row" :data-no="x.o.public_no">
            <b>{{ dine(x.o) ? `${t('table')} ${x.o.table_name}` : seqText(x.o) || x.o.public_no }}</b>
            <span class="grow">{{ x.lines.map(i => goodName(i) + (i.qty > 1 ? ` ×${i.qty}` : '')).join('、') }}<small v-if="x.at"> · {{ t('ks.rc_ago', { m: agoMin(x.at) }) }}</small></span>
            <button class="ks-btn" data-act="recall" @click="recall(x)">{{ t('ks.rc_go') }}</button>
          </div>
          <p class="ks-rc-hint">{{ t('ks.rc_hint') }}</p>
          <button class="muted" @click="recallOpen = false">{{ t('close') }}</button>
        </div>
      </div>
      <div v-if="menu" class="ks-mask" data-testid="ks-menu" @click.self="menu = null">
        <div class="ks-menu">
          <div class="ks-menu-h">{{ menuTitle }}</div>
          <template v-if="!menu.moving">
            <button v-if="menu.it.needs_prep && menu.it.prep_status === 'pending'" data-act="start" @click="menuDo('start')">▶ {{ t('ks.m.start') }}<small>{{ t('ks.m.start_hint') }}</small></button>
            <button v-if="stations.length && isOpen(menu.it)" data-act="move" @click="menu.moving = true">⇄ {{ t('ks.m.move') }} ▸</button>
            <button v-if="howTo(menu.it)" data-act="how-to" @click="showHow">📖 {{ t('ks.m.how') }}</button>
            <button v-if="menu.it.needs_prep && menu.it.prep_status === 'ready'" data-act="undo" @click="menuDo('undo')">↶ {{ t('ks.m.undo') }}</button>
          </template>
          <template v-else>
            <button v-for="s in stations.filter(s => s.active)" :key="s.id" :data-station="s.id" :disabled="s.id === menu.it.station_id" @click="moveTo(s.id)">{{ pick(s.name, s.name_en) }}</button>
            <button data-station="none" :disabled="menu.it.station_id === null" @click="moveTo(null)">{{ t('ks.none') }}</button>
          </template>
          <button class="muted" @click="menu = null">{{ t('cancel') }}</button>
        </div>
      </div>
      <KsSettings v-if="setOpen" :set="set" :target="target" :stations="stations" :pick="station" @close="setOpen = false" @back="back" @pick="setStation" />
      <RecipeCard v-if="card" big :item-id="card.item_id" :name="both(card.name, card.name_en)" :mark="card.options.map(o => o.name)"
        :extras="extrasOf(card)" :read-to="id => `/merchant/training/read/${id}`" @close="card = null" />
    </template>
  </div>
</template>

<style scoped>
.ks {
  --bg: #e9e2d6; --bar: #1d232b; --bar-fg: #f4efe6; --tk: #fff; --fg: #1f1a16; --sub: #6b6158; --line: #ece5da; --done-bg: #eef7f0;
  --ok: #3b424d; --warn: #f0a30a; --late: #d32f22; --green: #1f8f4e; --col: #ddd4c6;
  position: fixed; inset: 0; z-index: 30; display: flex; flex-direction: column; background: var(--bg); color: var(--fg);
  font-size: 17px; -webkit-user-select: none; user-select: none; overflow: hidden;
}
.ks.f-m { font-size: 15px; } .ks.f-xl { font-size: 21px; }
.ks.dark { --bg: #11151a; --tk: #1d232b; --fg: #eceae6; --sub: #a3a9b1; --line: #2c333c; --done-bg: #16301f; --ok: #4a5260; --col: #181d23; }
.ks-msg { padding: 24px; }
.ks-top { display: flex; align-items: center; gap: 10px; padding: 8px 14px; background: var(--bar); color: var(--bar-fg); font-size: 15px; flex: none; min-height: 52px; }
.ks-title { font-size: 19px; white-space: nowrap; } .ks-title small { font-size: 13px; font-weight: 500; opacity: .7; margin-inline-start: 4px; }
.ks-sts, .ks-tabs { display: flex; gap: 6px; overflow-x: auto; scrollbar-width: none; min-width: 0; }
.ks-sts::-webkit-scrollbar, .ks-tabs::-webkit-scrollbar { display: none; }
.ks-sts button, .ks-tabs button { flex: none; border: 0; border-radius: 999px; padding: 6px 14px; background: #2d353f; color: var(--bar-fg); font: inherit; font-weight: 600; cursor: pointer; white-space: nowrap; }
.ks-sts button.on, .ks-tabs button.on { background: #fff; color: #1d232b; }
.ks-sts button.warnc:not(.on) { background: #5a4a12; color: #ffe08a; }
.ks-sts i, .ks-tabs i { font-style: normal; font-weight: 500; opacity: .75; font-size: .9em; }
.ks-tabs { margin-inline-start: 6px; padding-inline-start: 10px; border-inline-start: 1px solid #39424d; }
.grow { flex: 1 1 auto; }
.ks-chip { border: 0; border-radius: 999px; padding: 6px 12px; background: #2d353f; color: var(--bar-fg); font: inherit; font-weight: 600; cursor: pointer; white-space: nowrap; }
.ks-chip.bad { background: #7a1d16; color: #ffd9d4; } .ks-chip.warn { background: #7a4a0a; color: #ffe2b0; }
.ks-chip.on { background: #fff; color: #1d232b; } .ks-chip.none { background: #5a4a12; color: #ffe08a; }
.ks-chip i { font-style: normal; font-weight: 500; opacity: .75; }
.ks-counts { display: flex; gap: 6px; }
.ks-ckw { position: relative; }
.ks-pop { position: absolute; inset-inline-end: 0; top: calc(100% + 8px); z-index: 5; width: 320px; background: #fff; color: #2b2017; border-radius: 12px; padding: 12px 14px;
  box-shadow: 0 10px 30px rgba(0, 0, 0, .25); font-size: 14px; display: grid; gap: 6px; }
.ks-ck[data-state=late] { color: #b42318; font-weight: 700; }
.ks-pop p { margin: 4px 0 0; font-size: 13px; }
.ks-live { display: inline-flex; align-items: center; gap: 6px; padding: 5px 12px; border-radius: 999px; background: #22382a; color: #b7f0c6; white-space: nowrap; }
.ks-live i { width: 8px; height: 8px; border-radius: 50%; background: #3fb950; }
.ks-live.off { background: #4a1b17; color: #ffc9c2; } .ks-live.off i { background: #f04438; }
.ks-clock { font-variant-numeric: tabular-nums; font-size: 19px; }
.ks-alerts { flex: none; display: grid; }
.ks-al { display: flex; align-items: center; gap: 10px; padding: 8px 16px; font-size: 16px; }
.ks-al.bad { background: #fde8e6; color: #9b1c12; border-bottom: 2px solid #d92d20; }
.ks-al.warn { background: #fff1e0; color: #9a4a00; border-bottom: 2px solid #f59e0b; }
.ks-al.gray { background: #ecebe8; color: #4a4642; border-bottom: 1px solid #cfcac3; }
.ks.dark .ks-al.gray { background: #23282e; color: #c9ccd1; border-bottom-color: #39424d; }
.ks-al.info { background: #e8f0fb; color: #1e4b8f; border-bottom: 1px solid #bcd2f2; font-size: 14px; }
.ks-al .small { font-weight: 500; font-size: 14px; }
.ks-x { border: 0; background: none; font-size: 22px; line-height: 1; cursor: pointer; color: inherit; }
.ks-btn { border: 1px solid #cdbfae; background: #fff; color: #2b2017; border-radius: 10px; padding: 8px 14px; font: inherit; font-weight: 700; cursor: pointer; white-space: nowrap; min-height: 40px; }
.ks-btn.dark { background: #1d232b; color: #fff; border-color: #1d232b; }
.ks-al.bad .ks-btn { background: #d92d20; color: #fff; border-color: #d92d20; }
.ks-area { flex: 1 1 auto; min-height: 0; position: relative; overflow: hidden; overflow: clip; margin: 12px 12px 0; }
.ks-area.list { overflow-y: auto; margin: 8px; }
@media (max-width: 899px) { .ks-area.pass { overflow-y: auto; } }
.ks-board { column-fill: auto; transition: transform .25s ease; }
.ks-area.list .ks-board { display: grid; gap: 10px; }
.ks-empty { position: absolute; inset: 0; display: grid; place-items: center; color: var(--sub); font-size: 1.2em; }
.ks-bot { flex: none; display: flex; align-items: center; gap: 10px; padding: 8px 14px; margin-top: 10px; background: var(--tk); border-top: 1px solid var(--line); font-size: 15px; min-height: 54px; }
.ks-todo-h { color: var(--sub); white-space: nowrap; }
.ks-todo { flex: 1 1 0; display: flex; gap: 8px; overflow-x: auto; scrollbar-width: none; min-width: 90px; padding-inline-end: 6%; mask-image: linear-gradient(to right, #000 94%, transparent); }
.ks-todo::-webkit-scrollbar { display: none; }
[dir=rtl] .ks-todo { mask-image: linear-gradient(to left, #000 94%, transparent); }
.ks-sum { flex: none; padding: 6px 12px; border-radius: 8px; border: 0; background: var(--line); color: var(--fg); font: inherit; font-weight: 600; white-space: nowrap; cursor: pointer; }
.ks-sum.on { background: #facc15; color: #2b2017; }
.ks-lit { color: #b45309; font-weight: 700; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; max-width: 45%; }
.ks.dark .ks-lit { color: #facc15; }
.ks-sum b { margin-inline-start: 4px; }
.ks-pg { color: var(--sub); white-space: nowrap; }
.ks-mask { position: fixed; inset: 0; z-index: 40; background: rgba(0, 0, 0, .35); display: grid; place-items: center; }
.ks-menu { width: min(420px, 92vw); background: #fff; color: #2b2017; border-radius: 14px; overflow: hidden; box-shadow: 0 16px 40px rgba(0, 0, 0, .3); display: grid; }
.ks-menu-h { padding: 12px 18px; background: #f4efe6; color: #6b6158; font-size: 15px; }
.ks-menu button { display: flex; align-items: center; gap: 10px; justify-content: space-between; text-align: start; border: 0; border-top: 1px solid #eee6da; background: #fff;
  padding: 16px 18px; font: inherit; font-size: 19px; font-weight: 600; color: inherit; cursor: pointer; min-height: 58px; }
.ks-menu button small { font-size: 13px; font-weight: 500; color: #8a7d70; }
.ks-menu button:disabled { color: #b8aea3; cursor: default; }
.ks-menu button.muted { color: #8a7d70; font-weight: 500; }
.ks-rc { width: min(560px, 94vw); max-height: 86vh; overflow-y: auto; }
.ks-rc-row { display: flex; align-items: center; gap: 10px; padding: 12px 18px; border-top: 1px solid #eee6da; font-size: 17px; }
.ks-rc-row b { font-size: 20px; min-width: 3em; }
.ks-rc-row small { color: #8a7d70; }
.ks .ks-rc .ks-rc-row button { min-height: 44px; padding: 8px 14px; font-size: 16px; border: 1px solid #cdbfae; border-radius: 10px; justify-content: center; }
.ks-rc-none, .ks-rc-hint { margin: 0; padding: 12px 18px; color: #8a7d70; font-size: 14px; line-height: 1.5; }
.ks-rc-none { font-size: 16px; }
/* a phone: the top bar in one line, the stations scroll in it (KS27) */
.ks.narrow .ks-top { gap: 6px; padding: 6px 8px; min-height: 46px; }
.ks.narrow .ks-title small, .ks.narrow .ks-clock, .ks.narrow .ks-live, .ks.narrow .ks-wide, .ks.narrow .ks-counts { display: none; }
.ks.narrow .ks-title { font-size: 17px; }
.ks.narrow .ks-sts { flex: 1 1 auto; }
.ks.narrow .ks-sts button, .ks.narrow .ks-tabs button, .ks.narrow .ks-chip { padding: 5px 10px; }
.ks.narrow .ks-tabs { margin-inline-start: 0; padding-inline-start: 0; border: 0; }
.ks.narrow .ks-top .grow { display: none; }
.ks.narrow .ks-bot { gap: 6px; padding: 6px 8px; }
</style>
