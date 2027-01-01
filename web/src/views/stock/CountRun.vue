<script setup lang="ts">
// 手机上盘 (docs/INVENTORY_DESIGN.md §10, 效果图 06 左): a count going round
// the shelves place by place, each line in its units mixed (2 箱 3 盒
// 300 ml). Blind by default: the book is not shown. A barcode jumps to its
// line and counts one of its unit. Each line is sent as it is written (the
// book of that moment goes with it); one written with no network is kept on
// the phone and sent when it is back. In the back office on a computer it is
// a whole page with a grid (docs/INVENTORY_FORM_DESIGN.md §14.6): place,
// stock item, the packs, what is loose, the sum (the book only when it
// shows), Enter going on row after row as the paper has them.
//
// Counting while open (docs/INVENTORY_DESIGN.md 27.18): what to look at
// before counting on top (截点); a stock item kept in several places is a row
// under each (stockCountLive.ts: countRows), the line what they add up to;
// a row kept on the phone goes with how long ago it was written, so its book
// is of then; what wastes waiting and orders being made hold is shown.
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { get, post, put } from '../../api'
import { locale, t } from '../../i18n'
import { countUnits, joinCount, qtyText, signedQty, splitCount, stockError, type CountPlace, type StockCount, type StockCountLine, unitLabel } from '../../stock'
import { gridPrefer, setGridPrefer, useWide, type Cell, type GridCol } from '../../grid'
import StockGrid from './StockGrid.vue'
import StockPage, { type Watch } from './StockPage.vue'
import '../../stockGridMore'
import { calcQty } from '../../gridCalc'
import { PAD, inOrder, press, type PadKey } from '../../stockCount'
import { agoOf, countRows, dropSent, hintText, inTime, inTurn, type Kept, LATE, lostNet, otherPlaces, parseKey, readKept, rowRefused, scanRow, shelveRow, tryAgain, walkRows,
  type CountRow } from '../../stockCountLive'

// a row: a line, or one place of a line kept in several (keyed "item:place")
type Row = CountRow<StockCountLine>

// work: on the workbench (always the phone's cards)
const props = defineProps<{ base: string; id: number; work?: boolean }>()
const emit = defineEmits<{ close: []; done: [StockCount] }>()

const c = ref<StockCount | null>(null)
// what is in each row's boxes: row → unit id (0 the base unit) → typed
const boxes = reactive<Record<string, Record<number, string>>>({})
const error = ref('')
const note = ref('')
const busy = ref(false)
const root = ref<HTMLElement | null>(null)

// rows written with no network, kept on this phone until sent, with when
// they were written (this phone's clock)
const QKEY = `kc-count:${props.base}:${props.id}`
const queue = ref<Record<string, Kept>>(readKept(localStorage, QKEY))
function keep(key: string, w: Kept) { queue.value[key] = w; shelveRow(localStorage, QKEY, key, w) }
// off the phone: sent, what was typed after it stays (sent undefined: refused)
function unkeep(key: string, sent?: Kept) {
  if (sent) dropSent(queue.value, key, sent); else delete queue.value[key]
  shelveRow(localStorage, QKEY, key, undefined, sent)
}
// closed: this page is gone. What it had not sent is on the phone for the
// next one, and it sends and keeps nothing more: a round of it still waiting
// for an answer set its 30 seconds after the page was closed, and put the old
// number over the one counted since (review d70f746 F05a+F05b-6). Only an
// answer that still comes takes its row off the phone.
let closed = false

const url = computed(() => `${props.base}/stock/counts/${props.id}`)
// the count as an Excel file (back office only)
const exportHref = computed(() => `/api/v1${url.value}?format=xlsx&lang=${locale.value}`)
function take(v: StockCount, only?: string) {
  c.value = v
  for (const r of countRows(v.lines)) {
    if (only != null && r.key !== only) continue
    const w = queue.value[r.key]
    boxes[r.key] = splitCount(w ? { ...r, ...w } : r)
  }
}
// the rows place by place
const allRows = computed<Row[]>(() => c.value ? walkRows(countRows(c.value.lines), c.value.places) : [])
const lineRow = (l: StockCountLine): Row => ({ ...l, key: String(l.stock_item_id), part: null, line: l })
async function load() {
  try { take(await get<StockCount>(url.value)); error.value = '' } catch (e) { error.value = stockError(e) }
  void flush()
}
onMounted(() => { void load(); window.addEventListener('online', flush) })
onBeforeUnmount(() => {
  window.removeEventListener('online', flush); clearTimeout(again)
  if (closed) return
  for (const k of waiting.keys()) keepOnPhone(k)
  // the box in hand is sent when it is left (send), and this leaves it
  if (act.value) keepOnPhone(act.value.key)
  closed = true
})

const counting = computed(() => c.value?.status === 'counting')
// ---- 按位置分人 (docs/INVENTORY_FORM_DESIGN.md §9, Q10): a sheet giving
// places to people starts from its places (counted, being counted by whom,
// nobody yet: 我来盘这里); a place opened shows its lines, the places on top ----
const split = computed(() => !!c.value?.split && counting.value && !c.value.recounting && (c.value.places.length ?? 0) > 1)
const view = ref<number | null>(null)
const placeState = (p: CountPlace) => p.counted >= p.lines ? 'done' : p.counted > 0 || p.by_id ? 'doing' : 'nobody'
const placesLeft = computed(() => (c.value?.places ?? []).filter(p => p.counted < p.lines).length)
async function takePlace(p: CountPlace) {
  error.value = ''
  try { take(await post<StockCount>(`${url.value}/claim`, { place_id: p.place_id })) } catch (e) { error.value = stockError(e); return }
  await openPlace(p.place_id)
}
async function openPlace(id: number | null) {
  view.value = id
  const l = mine.value.find(x => x.place_id === id && !written(x)) ?? mine.value.find(x => x.place_id === id)
  if (l) await focus(l.key)
}
const editable = (l: Row) => counting.value && (!c.value!.recounting || l.recount)
const written = (l: Row) => l.qty != null || queue.value[l.key]?.qty != null
const mine = computed(() => allRows.value.filter(editable))
const done = computed(() => mine.value.filter(written).length)
// the rows place by place, in the order of the sheet
const groups = computed(() => {
  const out: { place: string; id: number; lines: Row[] }[] = []
  for (const l of reordering.value ? ordered.value : allRows.value) {
    if (c.value?.recounting && !l.recount) continue
    if (split.value && l.place_id !== view.value) continue
    const p = l.place || t('kc.ct.r.no_place')
    const g = out[out.length - 1]
    if (g && g.id === l.place_id) g.lines.push(l)
    else out.push({ place: p, id: l.place_id, lines: [l] })
  }
  return out
})
// a place's lines counted (the chips on top)
const placeDone = (id: number) => mine.value.filter(l => l.place_id === id && written(l)).length
const placeAll = (id: number) => mine.value.filter(l => l.place_id === id).length

// ---- 路线顺序 (Q11): the lines put as the shelves have them, ↑ ↓ (a place's
// lines within it, a whole place); for this count, and for the sheet if a
// manager says so ----
const reordering = ref(false)
const order = ref<number[]>([])
// reordering: the lines, each at its first place
const ordered = computed<Row[]>(() => {
  const ls = c.value?.lines ?? []
  return order.value.map(id => ls.find(l => l.stock_item_id === id)!).filter(Boolean).map(lineRow)
})
function startReorder() { order.value = (c.value?.lines ?? []).map(l => l.stock_item_id); reordering.value = true }
function moveLine(l: Row, by: number) {
  const ls = ordered.value
  const i = ls.findIndex(x => x.stock_item_id === l.stock_item_id)
  const j = i + by
  if (j < 0 || j >= ls.length || ls[j].place_id !== l.place_id) return
  const o = [...order.value];
  [o[i], o[j]] = [o[j], o[i]]
  order.value = o
}
function movePlace(id: number, by: number) {
  const ids = [...new Set(ordered.value.map(l => l.place_id))]
  const i = ids.indexOf(id)
  const j = i + by
  if (i < 0 || j < 0 || j >= ids.length) return;
  [ids[i], ids[j]] = [ids[j], ids[i]]
  order.value = ids.flatMap(p => ordered.value.filter(l => l.place_id === p).map(l => l.stock_item_id))
}
async function endReorder() {
  const items = [...order.value]
  const same = items.every((id, i) => c.value?.lines[i]?.stock_item_id === id)
  reordering.value = false
  if (same || !c.value) return
  error.value = ''
  try { take(await put<StockCount>(`${url.value}/order`, { items })) } catch (e) { error.value = stockError(e); return }
  note.value = t('kc.cr.this_only')
  const sheet = c.value.sheet_id
  if (!c.value.can_check || props.work || !sheet || !confirm(t('kc.cr.keep_route'))) return
  const lines = c.value.lines
  try {
    await put(`${props.base}/stock/count-sheets/${sheet}/route`, { place_order: [...new Set(lines.map(l => l.place_id))].filter(Boolean),
      // a count may be only part of the sheet (counted in turns): fitted into the route kept (review 5b80f72 B08-6)
      item_order: lines.map(l => l.stock_item_id), part: true })
    note.value = t('kc.cr.kept_route')
  } catch (e) { error.value = stockError(e) }
}

// ---- 盘点键盘 (Q9): digits, + × − worked out (3×3 = 9), 没有了 (0, not
// "not counted"), 下一个; on the workbench and on phones, no phone keyboard ----
const coarse = typeof matchMedia === 'function' && matchMedia('(pointer: coarse)').matches
const pad = computed(() => (props.work || coarse) && counting.value && !reordering.value)
const act = ref<{ key: string; unit: number } | null>(null)
const calcNote = reactive<Record<string, string>>({})
const lineOf = (key: string) => allRows.value.find(l => l.key === key)
// another box: the one left is worked out and sent. Tapped while 下一个 is
// still waiting for its row, the person went there: no moving on, also when
// it is another unit of the same row (review d70f746 F05a+F05b-4). What was
// pressed for the row 下一个 leads to goes into that row, not after the
// number in the box tapped (F05a+F05b-3: 5 for the next one made 12 into 125).
function onFocus(l: Row, unit: number) {
  const prev = act.value
  act.value = { key: l.key, unit }
  if (prev && leave && (prev.key !== l.key || prev.unit !== unit)) { leave('went'); land(tap.take(), prev.key) }
  const was = prev && (prev.key !== l.key || prev.unit !== unit) ? lineOf(prev.key) : null
  if (was) void save(was)
}
// a box with + × − worked out; the line says what was typed. What is no
// number at all is said, not left out as if the box were empty.
function workOut(l: Row): boolean {
  const b = boxes[l.key] ?? {}
  for (const u of countUnits(l)) {
    const v = (b[u.id] ?? '').toString().trim()
    if (!v || Number(v) >= 0) continue
    const n = calcQty(v)
    if (n == null) { error.value = t('kc.cr.calc_bad', { expr: v }); return false }
    b[u.id] = String(n)
    const w = joinCount(l, b)
    calcNote[l.key] = t('kc.cr.calc', { expr: v, unit: u.name, sum: String(n) }) +
      (l.units.length && w.qty != null ? ' · ' + t('kc.cr.total', { q: qtyText(w.qty, l.unit) }) : '')
  }
  return true
}
async function key(k: PadKey): Promise<unknown> {
  if (!act.value) {
    const l = mine.value.find(x => !written(x) && (!split.value || x.place_id === view.value))
    if (l) await focus(l.key)
    if (!act.value) return
  }
  const l = lineOf(act.value.key)
  if (!l || !editable(l)) return
  if (k === 'none') {
    none(l)
    return goOn()
  }
  const b = (boxes[l.key] ??= {})
  b[act.value.unit] = press(String(b[act.value.unit] ?? ''), k)
}
function none(l: Row) { boxes[l.key] = { 0: '0' }; calcNote[l.key] = t('kc.cr.calc_none') }
// 下一个 and 没有了: the row in hand sent, then on to the next row (false: it
// stays in hand, what is in it does not work out or it was the last). It
// waits so long and no longer: a row whose answer has not come by then is
// kept on the phone, as with no network, and goes when the line is back.
// leave ends the wait: the person went to another box, or is closing.
let leave: ((why: 'went' | typeof LATE) => void) | null = null
// closing or handing in: the moves still in line do not wait each for its
// own answer (three of them kept 返回 nine seconds, review bea0966 F05a+F05b-11)
let hurry = false
async function goOn(): Promise<boolean> {
  const l = act.value ? lineOf(act.value.key) : null
  if (!l) return next()
  if (!workOut(l)) return false
  const got = await Promise.race([inTime(save(l), hurry ? 0 : HAND_WAIT), new Promise<'went' | typeof LATE>(ok => { leave = ok })])
  leave = null
  if (got === 'went') return true
  if (got === LATE) keepOnPhone(l.key)
  return next(l.key)
}
// the keypad's presses go one after another (countPad.ts inOrder): a digit
// pressed right after 下一个 waits for it, and goes into the row moved to,
// not into the one being sent (2026-12-24)
type Press = PadKey | 'next'
const moves = (k: Press) => k === 'next' || k === 'none'
const moving = ref<Press | null>(null)
const tap = inOrder<Press>(k => k === 'next' ? goOn() : key(k), moves, (on, k) => { moving.value = on ? k : null },
  (last, k) => last === 'next' && k === 'none')
// presses that waited for a move the person did not wait for: into the row
// it leads to, and on from there, as they would have gone. Never into the
// rows left on the way: until their answers are here they still count as not
// written, and with no other row to go to 12, 下一个 and 5 made 125 of the
// row being left (review bea0966 F05a+F05b-1); then the presses go nowhere.
function land(held: Press[], from: string) {
  const left = new Set([from])
  let l = nextOf(from, left), typed = false
  for (const k of held) {
    if (!l) return
    if (k === 'none') none(l)
    else if (k !== 'next') {
      const b = (boxes[l.key] ??= {}), u = countUnits(l)[0].id
      b[u] = press(String(b[u] ?? ''), k)
      typed = true
      continue
    }
    void save(l)
    left.add(l.key)
    l = nextOf(l.key, left); typed = false
  }
  // the box tapped is being written in: it goes when it is left, not half a
  // sum of it (F05a+F05b-2 there: 5, and then + 3 0, was 80 and not 35)
  if (l && typed && l.key !== act.value?.key) void save(l)
}
const keyText = (k: PadKey) => k === 'none' ? t('kc.cr.none') : k === 'back' ? '⌫' : k

const offline = lostNet
// a row goes with its place (a line kept in several) and how long ago it
// was written (with no network, its book is of then)
async function send(key: string, w: Kept) {
  const { item, part } = parseKey(key)
  onWay.set(key, w)
  let v: StockCount
  try {
    v = await put<StockCount>(`${url.value}/lines/${item}`, { qty: w.qty, typed: w.typed, place_id: part, ago: agoOf(w.at, Date.now()) })
  } finally { onWay.delete(key) }
  unkeep(key, w)
  // what was typed into the row while this was on its way (the rest in ml
  // after the boxes) stays in the boxes, and goes next: at once, or when the
  // box is left while it is the one in hand (a sum half typed in it was
  // worked out under the finger, review bea0966 F05a+F05b-2)
  const l = countRows(v.lines).find(x => x.key === key)
  const now = l && boxes[key] ? joinCount(l, boxes[key]) : null
  // a sum not worked out yet ("50+") is left out by joinCount
  const sum = act.value?.key === key && Object.values(boxes[key] ?? {}).some(x => x && !(Number(x) >= 0))
  if (l && now && (sum || now.qty !== w.qty || now.typed !== w.typed)) {
    c.value = v
    if (act.value?.key !== key) void save(l)
    return v
  }
  take(v, key)
  return v
}
// the lines on their way: handing in waits for them
const sending = new Set<Promise<unknown>>()
// what each row's write on its way says
const onWay = new Map<string, Kept>()
function track<T>(p: Promise<T>): Promise<T> {
  sending.add(p)
  p.then(() => sending.delete(p), () => sending.delete(p))
  return p
}
// A row's writes go one after another, each with what is in its boxes when
// its turn comes: the grid writes at each key typed, and writes of one row
// side by side reached the server in any order, so that an older number
// could be the last one taken (countRows.ts inTurn). A write waiting for
// its turn is on its way too: handing in waits for it.
const turn = inTurn()
// the rows asked to be sent and not answered yet
const waiting = new Map<string, number>()
function save(l: Row): Promise<boolean> {
  const key = l.key
  waiting.set(key, (waiting.get(key) ?? 0) + 1)
  return track(turn(key, () => saveNow(lineOf(key) ?? l)).finally(() => {
    const n = (waiting.get(key) ?? 1) - 1
    if (n > 0) waiting.set(key, n); else waiting.delete(key)
  }))
}
// false: the row was not taken (a sum that does not work out, or the server
// would not have it); kept on the phone with no network counts as taken
async function saveNow(l: Row): Promise<boolean> {
  if (closed || !editable(l)) return true
  if (!workOut(l)) return false
  const w: Kept = { ...joinCount(l, boxes[l.key] ?? {}), at: Date.now() }
  // kept on the phone it is not on the server yet: it goes, as of when it was
  // written. Compared with what is kept it was "the same" and never sent: put
  // right while the number before it was on its way, the page showed 10 and
  // the server had the 12 (review 1184f67 F05a-1).
  const kept = queue.value[l.key]
  if (!kept && w.qty === l.qty && w.typed === l.typed) return true
  if (kept && w.qty === kept.qty && w.typed === kept.typed) w.at = kept.at
  try {
    await track(send(l.key, w))
    note.value = ''; error.value = ''
    return true
  } catch (e) {
    if (closed) return true
    if (rowRefused(e)) { error.value = stockError(e); return false }
    keep(l.key, w)
    notSent(e)
    return true
  }
}
// what a row kept on the phone waits for, and when it is tried again
let keptWhy = ''
function notSent(e: unknown) {
  if (offline(e)) { note.value = t('kc.ct.r.offline'); return }
  error.value = keptWhy = stockError(e)
  note.value = t('kc.ct.r.kept', { n: Object.keys(queue.value).length })
  clearTimeout(again)
  if (tryAgain(e)) again = window.setTimeout(() => void flush(), 30_000)
}
// the box in hand goes first, before handing in, going back to the places
// or closing: the pad writes the boxes by the program, so no `change` of the
// input sends it, and only another box, 下一个 or 没有了 did (review 5b80f72
// F05a-2: a row changed by the pad and handed in went as it was before)
// It waits so long and no longer: on a line that neither answers nor fails
// (one bar of signal in the storeroom) 返回, the mask, 回到位置 and 交 did
// nothing for as long as the request hung, with nothing said (review 21f1e0c
// F05a+F05b-10). After that the box in hand is kept on the phone as with no
// network, and goes when the line is back.
// Digits pressed right after 下一个 are still waiting for it: they go into
// their row first, without waiting for the row before (review d70f746
// F05a+F05b-2: pressed 下一个, 5 and 返回, the 5 went nowhere).
const HAND_WAIT = 3000
async function inHand(): Promise<boolean> {
  hurry = true
  leave?.(LATE)
  try { await tap.idle() } finally { hurry = false }
  if (!act.value) return true
  const key = act.value.key
  const sent = (async () => {
    while (sending.size) await Promise.allSettled([...sending])
    const l = act.value?.key === key ? lineOf(key) : null
    return l ? save(l) : true
  })()
  const got = await inTime(sent, HAND_WAIT)
  if (got !== LATE) return got
  for (const k of waiting.keys()) if (k !== key) keepOnPhone(k)
  return keepOnPhone(key)
}
// a row whose write is still on its way after HAND_WAIT: what is in its boxes
// kept on the phone (the write on its way takes it off when it gets there).
// It is also kept when it is what the server had before that write: put back
// to 10 while a 12 was on its way, nothing was kept and the 12 stayed
// (review bea0966 F05a+F05b-3).
function keepOnPhone(key: string): boolean {
  const l = lineOf(key)
  if (l && editable(l)) {
    if (!workOut(l)) return false
    const w: Kept = { ...joinCount(l, boxes[key] ?? {}), at: Date.now() }
    const was = queue.value[key] ?? { qty: l.qty, typed: l.typed }
    const other = (x: Pick<Kept, 'qty' | 'typed'>) => w.qty !== x.qty || w.typed !== x.typed
    const way = onWay.get(key)
    if (other(was) || way && other(way)) keep(key, w)
  }
  note.value = t('kc.ct.r.offline')
  return true
}
async function toPlaces() {
  if (!(await inHand())) return
  view.value = null; act.value = null
}
async function close() {
  if (!(await inHand()) && !confirm(t('kc.cr.close_unsaved'))) return
  emit('close')
}
let flushing: Promise<void> | null = null, again = 0
// one round at a time; asked for again meanwhile, the round going on
function flush(): Promise<void> { return flushing ??= sendKept().finally(() => { flushing = null }) }
// A write that is neither answered nor fails holds its own row only: it was
// waited for without end, and every row kept after it stayed on the phone,
// in this round and in all asked for later (review bea0966 F05a+F05b-5). The
// round goes by a row whose write is on its way, and waits so long for each
// of its own; after two that did not come it is the line, tried again soon.
const ROW_WAIT = 8000
async function sendKept() {
  if (closed || !c.value || !counting.value) return
  clearTimeout(again)
  let late = 0, wait = false
  for (const key of Object.keys(queue.value)) {
    if (closed) return
    if (waiting.has(key) || onWay.has(key)) { wait = true; continue }
    try {
      // each in its row's turn, with what is kept of it then: a row written
      // again while the round was at another one was sent as it had been,
      // over the newer number (review d70f746 F05a+F05b-5)
      const got = await inTime(track(turn(key, async () => { const w = queue.value[key]; if (w && !closed) await send(key, w) })), ROW_WAIT)
      if (got !== LATE) continue
      wait = true
      if (++late > 1) break
    } catch (e) {
      if (closed) return
      // Only a row the server refused is dropped. A sign-in that ran out or
      // a server that is down says nothing about the rows: they stay on
      // the phone, the reason is shown and they are tried again (review
      // 21f1e0c F05a+F05b-4).
      if (!rowRefused(e)) { notSent(e); return }
      unkeep(key); error.value = stockError(e)
    }
  }
  if (closed) return
  const n = Object.keys(queue.value).length
  if (n) {
    if (late) note.value = t('kc.ct.r.slow', { n })
    if (wait) again = window.setTimeout(() => void flush(), 10_000)
    return
  }
  // all there: what said they were not goes (F05a+F05b-10), what a row in hand is told stays
  note.value = ''
  if (keptWhy && error.value === keptWhy) error.value = ''
  keptWhy = ''
}

// 下一个: the next line not written yet, after the one in hand (in the place
// open, when the places are given to people: done there, back to them)
const inPlace = (id: number | null | undefined) => split.value ? mine.value.filter(l => l.place_id === id) : mine.value
// left: rows written just now whose answers are not here yet
function nextOf(at: string | null, left?: Set<string>): Row | undefined {
  const lines = inPlace(at != null ? lineOf(at)?.place_id : view.value)
  const from = lines.findIndex(l => l.key === at)
  return [...lines.slice(from + 1), ...lines.slice(0, from + 1)].find(x => !written(x) && !left?.has(x.key))
}
// whether there was one, and it is in hand
async function next(at?: string): Promise<boolean> {
  const l = nextOf(at ?? document.activeElement?.closest('[data-line]')?.getAttribute('data-line') ?? null)
  if (l) { await focus(l.key); return act.value?.key === l.key }
  const lines = inPlace(view.value)
  if (split.value && view.value != null && lines.length) {
    note.value = t('kc.cr.place_done', { place: lines[0].place || t('kc.ct.r.no_place') })
    act.value = null
    view.value = null
  }
  return false
}
async function focus(key: string) {
  await nextTick()
  const el = root.value?.querySelector<HTMLElement>(`[data-line="${key}"]`)
  el?.scrollIntoView({ block: 'center', behavior: 'smooth' })
  el?.querySelector<HTMLInputElement>('input')?.focus({ preventScroll: true })
}

// 扫条码 (§5.5): the line of the code, one more of its unit
const code = ref('')
async function scan() {
  const s = code.value.trim()
  code.value = ''
  if (!s || !c.value) return
  // of a stock item kept in several places: the place in hand
  let hit: { l: Row; unit: number } | null = null
  const here = split.value ? view.value : act.value ? lineOf(act.value.key)?.place_id ?? null : null
  for (const l of c.value.lines) {
    const u = l.barcodes.includes(s) ? 0 : l.units.find(x => x.barcode === s)?.id
    if (u == null) continue
    const r = scanRow(allRows.value, l.stock_item_id, here, written)
    if (r) hit = { l: r, unit: u }
    break
  }
  if (!hit) {
    try {
      const h = await get<{ stock_item_id: number; name: string }>(`${props.base}/stock/barcodes/${encodeURIComponent(s)}`)
      note.value = t('kc.ct.r.scan_not_here', { name: h.name })
    } catch { note.value = t('kc.rc.scan_none', { code: s }) }
    return
  }
  const { l, unit } = hit
  if (!editable(l)) { note.value = t('kc.ct.r.scan_not_here', { name: l.name }); return }
  const b = (boxes[l.key] ??= {})
  b[unit] = String(Number(b[unit] || 0) + 1)
  const uname = countUnits(l).find(x => x.id === unit)?.name ?? l.unit
  note.value = t('kc.rc.scan_hit', { name: l.name + (l.part != null ? ' · ' + l.place : ''), unit: unitLabel(uname) })
  await save(l)
  await focus(l.key)
}

async function submit() {
  if (!c.value || busy.value) return
  if (!(await inHand())) return
  // what is still on its way, or kept on the phone, is not on the server
  // yet: said after a short wait, not waited for without end
  const drained = await inTime((async () => { while (sending.size) await Promise.allSettled([...sending]); await flushing; await flush() })(), HAND_WAIT)
  if (drained === LATE || sending.size || Object.keys(queue.value).length) { if (!error.value) error.value = keptWhy = t('kc.ct.r.offline'); return }
  const left = mine.value.length - done.value
  if (split.value && placesLeft.value > 0) {
    if (!confirm(t('kc.cr.submit_places', { n: placesLeft.value }))) return
  } else if (left > 0 && !confirm(t('kc.ct.r.submit_left', { n: left }))) return
  busy.value = true
  try {
    const v = await post<StockCount>(`${url.value}/submit`, {})
    emit('done', v)
  } catch (e) { error.value = stockError(e) } finally { busy.value = false }
}
async function drop() {
  if (!c.value || !confirm(t('kc.ct.r.drop_confirm', { no: c.value.no }))) return
  try {
    const v = await post<StockCount>(`${url.value}/void`, {})
    // nothing of it is kept any more, the box in hand neither (review 1184f67 F05a-8)
    closed = true
    queue.value = {}; localStorage.removeItem(QKEY)
    emit('done', v)
  } catch (e) { error.value = stockError(e) }
}

// ---- the page and its grid on a computer, in the back office (§14.6) ----
const wide = useWide()
const prefer = ref(gridPrefer())
const page = computed(() => wide.value && prefer.value && !props.work)
function switchTo(grid: boolean) { prefer.value = grid; setGridPrefer(grid) }
const sheetRef = ref<InstanceType<typeof StockGrid> | null>(null)
// the rows in the order of the sheet (only those asked again when recounting)
const rows = computed(() => allRows.value.filter(l => !c.value?.recounting || l.recount))
// the rows are made anew each time one is saved: a row is known by its key,
// so a cell left with a sum that makes no number keeps its mark (review 21f1e0c F05a+F05b-2)
const rowKey = (l: Row) => l.key
// a line's k-th pack (the largest first)
const packOf = (l: Row, k: number) => k < l.units.length ? countUnits(l)[k] : null
const twoPacks = computed(() => rows.value.some(l => l.units.length > 1))
const boxOf = (l: Row, unit: number) => boxes[l.key]?.[unit] ?? ''
// a line kept in several places: its book and difference on its last place
const lastPart = (l: Row) => l.part == null || l.line.parts?.[l.line.parts.length - 1]?.place_id === l.part
function setBox(l: Row, unit: number, v: Cell) {
  const b = (boxes[l.key] ??= {})
  b[unit] = v == null ? '' : String(v)
  void save(l)
}
const packCol = (k: number, label: string): GridCol => ({
  key: 'pack' + k, label, kind: 'num', calc: true, stop: true, width: '96px', right: true, test: 'grid-pack' + k,
  ro: (l: Row) => !editable(l) || !packOf(l, k), ph: (l: Row) => unitLabel(packOf(l, k)?.name ?? ''),
  get: (l: Row) => packOf(l, k) ? boxOf(l, packOf(l, k)!.id) : '',
  set: (l: Row, v: Cell) => { const u = packOf(l, k); if (u) setBox(l, u.id, v) },
  text: (l: Row) => packOf(l, k) && boxOf(l, packOf(l, k)!.id) ? boxOf(l, packOf(l, k)!.id) + ' ' + packOf(l, k)!.name : '',
})
const sumText = (l: Row) => {
  const w = joinCount(l, boxes[l.key] ?? {})
  return w.qty == null ? '' : qtyText(w.qty, l.unit)
}
const cols = computed<GridCol[]>(() => {
  const list: GridCol[] = [
    { key: 'place', label: t('kc.gd.col.place'), kind: 'show', width: '110px', test: 'grid-place',
      get: (l: Row, i: number) => i > 0 && rows.value[i - 1].place === l.place ? '' : l.place || t('kc.ct.r.no_place') },
    { key: 'item', label: t('kc.gd.col.item'), kind: 'show', width: '26%', test: 'grid-item',
      get: (l: Row) => l.name + (l.part != null ? ' · ' + t('kc.lv.part_tag') : '') + (l.recount ? ' · ' + t('kc.ct.r.recount_tag') : '') },
    packCol(0, t('kc.gd.col.packs')),
  ]
  if (twoPacks.value) list.push(packCol(1, t('kc.gd.col.packs2')))
  list.push({ key: 'loose', label: t('kc.gd.col.loose'), kind: 'num', calc: true, stop: true, width: '96px', right: true, test: 'grid-loose',
    ro: (l: Row) => !editable(l), ph: (l: Row) => unitLabel(l.unit),
    get: (l: Row) => boxOf(l, 0), set: (l: Row, v: Cell) => setBox(l, 0, v),
    text: (l: Row) => boxOf(l, 0) ? boxOf(l, 0) + ' ' + unitLabel(l.unit) : '' })
  list.push({ key: 'sum', label: t('kc.gd.col.sum'), kind: 'show', width: '110px', right: true, test: 'grid-sum', get: sumText,
    mark: (l: Row) => written(l) ? 'ok' : '' })
  if (c.value?.see_book) {
    list.push({ key: 'book', label: t('kc.gd.col.book'), kind: 'show', width: '100px', right: true, test: 'grid-book',
      get: (l: Row) => l.book != null && lastPart(l) ? qtyText(l.book, l.unit) : '' })
    list.push({ key: 'diff', label: t('kc.gd.col.diff'), kind: 'show', width: '100px', right: true, test: 'grid-diff',
      get: (l: Row) => l.diff != null && lastPart(l) ? signedQty(l.diff, l.unit) : '', mark: (l: Row) => l.over && lastPart(l) ? 'bad' : '' })
  }
  return list
})
const foot = computed<Record<string, string>>(() => ({ item: t('kc.gd.counted', { n: done.value, all: mine.value.length }) }))
// what to look at before handing in: lines not counted yet, a difference over the line
const watchList = computed<Watch[]>(() => {
  const out: Watch[] = []
  const left = rows.value.map((l, i) => ({ l, i })).filter(x => editable(x.l) && !written(x.l))
  for (const x of left.slice(0, 8)) out.push({ i: x.i, col: x.l.units.length ? 'pack0' : 'loose', kind: 'warn', text: t('kc.gd.w.uncounted', { row: x.i + 1, name: x.l.name + (x.l.part != null ? ' · ' + x.l.place : '') }) })
  if (left.length > 8) out.push({ i: left[8].i, col: 'loose', kind: 'warn', text: t('kc.gd.w.left', { n: left.length - 8 }) })
  // written before another count changed the book: count it again (that count is not taken twice)
  if (counting.value) rows.value.forEach((l, i) => {
    for (const h of lastPart(l) ? l.hints ?? [] : []) out.push({ i, col: 'item', kind: 'warn', text: `${l.name}：${hintText(h, l.unit)}` })
    if (l.overtaken && lastPart(l)) out.push({ i, col: 'loose', kind: 'warn', text: t('kc.gd.w.overtaken', { row: i + 1, name: l.name, no: l.overtaken }) })
  })
  if (c.value?.see_book) rows.value.forEach((l, i) => {
    if (l.over && l.diff != null && lastPart(l)) out.push({ i, col: 'loose', kind: 'bad', text: t('kc.gd.w.diff', { row: i + 1, name: l.name, q: signedQty(l.diff, l.unit) }) })
  })
  return out
})
// written with no network: when (this device's clock)
const hm = (s?: string) => s ? new Date(s).toLocaleString([], { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' }) : ''
const alsoText = (l: Row) => t('kc.lv.also', { list: otherPlaces(l).map(p => p.qty == null ? t('kc.lv.also_left', { place: p.place })
  : t('kc.lv.also_done', { place: p.place, q: qtyText(p.qty, l.unit) })).join('、') })
</script>

<template>
  <!-- the back office on a computer: a page with a grid (§14.6) -->
  <StockPage v-if="page" test="count-run" :signs="[t('kc.gd.sign.count'), t('kc.gd.sign.recheck')]" prefix="count" :data-status="c?.status" :title="c?.name ?? ''" :no="c?.no"
    :send="counting ? t('kc.ct.r.submit') : ''" :busy="busy || !done" :error="error" :watch="watchList" cur=""
    @close="close" @cards="switchTo(false)" @send="submit" @goto="(i, col) => sheetRef?.focusAt(i, col)">
    <template #title><span class="muted small" data-testid="count-progress">{{ done }} / {{ mine.length }}</span></template>
    <template #acts>
      <a v-if="c" class="btn" :href="exportHref" data-testid="count-export">⬇ {{ t('kc.rp.export') }}</a>
      <button v-if="c?.status === 'counting'" type="button" class="btn danger" data-testid="count-drop" @click="drop">{{ t('kc.ct.r.drop') }}</button>
    </template>
    <template v-if="counting" #fields>
      <label class="field wide2"><span>{{ t('kc.rc.scan') }}</span>
        <input v-model="code" :placeholder="'⌗ ' + t('kc.rc.scan')" data-testid="count-scan" @keydown.enter.prevent="scan" /></label>
    </template>
    <div v-if="note" class="banner info small" data-testid="count-note">{{ note }}</div>
    <div v-if="c && c.recounting" class="banner warn small" data-testid="count-recounting">{{ t('kc.ct.r.recounting') }}</div>
    <div v-else-if="c && !c.see_book" class="banner warn small" data-testid="count-blind">🙈 {{ t('kc.ct.r.blind') }}</div>
    <div v-if="c && counting && !c.recounting" class="banner small cut" data-testid="count-cutoff">
      <b v-if="c.cutoff.length">{{ t('kc.lv.cutoff') }}</b>
      <div v-for="h in c.cutoff" :key="h.kind + h.no" data-testid="count-cut" :data-kind="h.kind">· {{ hintText(h) }}</div>
      <div class="muted">{{ t('kc.lv.tip') }}</div>
    </div>
    <StockGrid v-if="c" ref="sheetRef" kind="count" :cols="cols" :rows="rows" :row-key="rowKey" :foot="foot" test="count-grid" @submit="submit" />
  </StockPage>
  <div v-else class="sheet-mask" @click.self="close">
    <div ref="root" class="sheet countrun" data-testid="count-run" :data-status="c?.status">
      <div class="sheet-head">
        <div class="row between">
          <button class="btn small link" :aria-label="t('back')" data-testid="count-back" @click="close">‹</button>
          <b class="grow title">{{ c?.name }} <span v-if="c" class="muted small">{{ c.no }}</span></b>
          <span class="muted small" data-testid="count-progress">{{ done }} / {{ mine.length }}</span>
          <button v-if="counting && !c?.recounting && !(split && view === null)" type="button" class="btn small" :class="{ primary: reordering }"
            data-testid="count-reorder" @click="reordering ? endReorder() : startReorder()">{{ reordering ? t('kc.cr.reorder_done') : t('kc.cr.reorder') }}</button>
          <button v-if="wide && !work" type="button" class="btn small" data-testid="count-mode-grid" @click="switchTo(true)">{{ t('kc.gd.table') }}</button>
          <a v-if="c && wide && !work && !reordering" class="btn small" :href="exportHref" data-testid="count-export">⬇ {{ t('kc.rp.export') }}</a>
        </div>
        <div class="bar"><i :style="{ width: (mine.length ? done / mine.length * 100 : 0) + '%' }" /></div>
      </div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad small" data-testid="count-error">{{ error }}</div>
        <div v-if="note" class="banner info small" data-testid="count-note">{{ note }}</div>
        <div v-if="c && c.recounting" class="banner warn small" data-testid="count-recounting">{{ t('kc.ct.r.recounting') }}</div>
        <div v-else-if="c && !c.see_book && !(split && view === null)" class="banner warn small" data-testid="count-blind">🙈 {{ t('kc.ct.r.blind') }}</div>
        <div v-if="c && counting && !c.recounting && !reordering && view === null" class="banner small cut" data-testid="count-cutoff">
          <b v-if="c.cutoff.length">{{ t('kc.lv.cutoff') }}</b>
          <div v-for="h in c.cutoff" :key="h.kind + h.no" data-testid="count-cut" :data-kind="h.kind">· {{ hintText(h) }}</div>
          <div class="muted">{{ t('kc.lv.tip') }}</div>
        </div>
        <!-- the places given to people (Q10) -->
        <template v-if="split && view === null && c">
          <div class="banner info small" data-testid="count-split">👥 {{ t('kc.cr.split_hint') }}</div>
          <div v-for="p in c.places" :key="p.place_id" class="pcard" :class="['p-' + placeState(p), { 'p-mine': p.mine && placeState(p) !== 'done' }]" data-testid="count-place" :data-place="p.name || t('kc.ct.r.no_place')"
            :data-state="placeState(p)" :data-mine="p.mine ? '1' : null" @click="openPlace(p.place_id)">
            <div class="row between"><b>{{ p.name || t('kc.ct.r.no_place') }}</b>
              <span class="pill" :class="'ps-' + placeState(p)">{{ t('kc.cr.' + placeState(p)) }}</span></div>
            <div class="small muted">
              {{ p.by && p.counted < p.lines ? t('kc.cr.by', { name: p.by }) : p.mine ? t('kc.cr.yours') : p.user ? t('kc.cr.given', { name: p.user }) : t('kc.cr.anyone') }}
              · {{ p.items.join('、') }}{{ p.lines > p.items.length ? '…' : '' }} · {{ t('kc.cr.progress', { n: p.counted, all: p.lines }) }}</div>
            <div class="pbar"><i :style="{ width: (p.lines ? p.counted / p.lines * 100 : 0) + '%' }" /></div>
            <button v-if="placeState(p) === 'nobody'" type="button" class="btn small primary take" data-testid="count-take" @click.stop="takePlace(p)">{{ p.mine ? t('kc.cr.start') : t('kc.cr.take') }}</button>
            <button v-else-if="placeState(p) === 'doing'" type="button" class="btn small take" data-testid="count-go" @click.stop="openPlace(p.place_id)">{{ t('kc.cr.go') }}</button>
          </div>
          <small class="muted">{{ t('kc.cr.left_places', { n: placesLeft }) }}</small>
        </template>
        <div v-if="split && view !== null && c" class="ptabs" role="tablist">
          <button type="button" class="ptab" data-testid="count-places" @click="toPlaces">‹ {{ t('kc.cr.places') }}</button>
          <button v-for="p in c.places" :key="p.place_id" type="button" class="ptab" :class="{ on: view === p.place_id, ok: placeDone(p.place_id) >= placeAll(p.place_id) }"
            data-testid="count-place-tab" :data-place="p.name || t('kc.ct.r.no_place')" @click="openPlace(p.place_id)">
            {{ placeDone(p.place_id) >= placeAll(p.place_id) ? '✓ ' : '' }}{{ p.name || t('kc.ct.r.no_place') }} {{ placeDone(p.place_id) }}/{{ placeAll(p.place_id) }}</button>
        </div>
        <small v-if="reordering" class="muted" data-testid="count-reorder-hint">{{ t('kc.cr.reorder_hint') }}</small>
        <template v-for="g in groups" :key="g.id + g.place">
          <div class="place small muted row between">{{ g.place }}
            <span v-if="reordering && !split" class="row mv">
              <button type="button" class="btn small" data-act="place-up" :aria-label="t('kc.cr.up')" @click="movePlace(g.id, -1)">↑</button>
              <button type="button" class="btn small" data-act="place-down" :aria-label="t('kc.cr.down')" @click="movePlace(g.id, 1)">↓</button></span></div>
          <div v-for="l in g.lines" :key="l.key" class="cline" :class="{ on: written(l) }" :data-line="l.key"
            :data-stock="l.name" :data-part="l.part != null ? l.place : null">
            <div class="row between">
              <b>{{ l.name }} <span v-if="l.part != null && !reordering" class="tag ptag">{{ t('kc.lv.part_tag') }}</span>
                <span v-if="l.recount" class="tag">{{ t('kc.ct.r.recount_tag') }}</span></b>
              <span v-if="reordering" class="row mv">
                <button type="button" class="btn small" data-act="up" :aria-label="t('kc.cr.up')" @click="moveLine(l, -1)">↑</button>
                <button type="button" class="btn small" data-act="down" :aria-label="t('kc.cr.down')" @click="moveLine(l, 1)">↓</button></span>
              <span v-else-if="written(l)" class="ok">✓</span>
            </div>
            <div v-if="c?.see_book && l.book != null" class="small muted" data-testid="count-book">
              {{ l.part != null ? t('kc.lv.all_book', { q: qtyText(l.book, l.unit) }) : t('kc.ct.r.book', { q: qtyText(l.book, l.unit) }) }}
              <span v-if="l.diff != null" :class="{ red: l.diff < 0, green: l.diff > 0 }"> · {{ t('kc.ct.r.diff', { q: signedQty(l.diff, l.unit) }) }}</span>
            </div>
            <div v-if="c?.see_book && l.pending" class="small muted" data-testid="count-pending">{{ l.making ? t('kc.lv.making', { q: qtyText(l.pending, l.unit), m: qtyText(l.making, l.unit) })
              : t('kc.ct.r.pending', { q: qtyText(l.pending, l.unit) }) }}</div>
            <div v-if="c?.see_book && l.waiting" class="small muted" data-testid="count-waiting">{{ t('kc.lv.waiting', { q: qtyText(l.waiting, l.unit) }) }}</div>
            <template v-if="counting && !reordering">
              <div v-for="h in l.hints ?? []" :key="h.kind + h.no" class="small hint" data-testid="count-hint" :data-kind="h.kind">⚠ {{ hintText(h, l.unit) }}</div>
              <div v-if="l.part != null" class="small muted" data-testid="count-also">{{ alsoText(l) }} · {{ t('kc.lv.together') }}</div>
            </template>
            <div v-if="l.written_at" class="small muted" data-testid="count-offline">📵 {{ t(l.late ? 'kc.lv.late' : 'kc.lv.offline', { at: hm(l.written_at) }) }}</div>
            <div v-if="l.overtaken && counting" class="small taken" data-testid="count-overtaken">⚠ {{ t('kc.ct.r.overtaken', { no: l.overtaken }) }}</div>
            <div v-if="l.units.length && editable(l) && !written(l) && !reordering" class="small muted">{{ t('kc.ct.r.mixed', { unit: l.units[0].name }) }}</div>
            <div v-if="!reordering" class="row boxes">
              <label v-for="u in countUnits(l)" :key="u.id" class="box" :class="{ act: pad && act?.key === l.key && act.unit === u.id }">
                <input v-model="boxes[l.key][u.id]" :type="pad ? 'text' : 'number'" :inputmode="pad ? 'none' : 'decimal'" min="0" step="any"
                  :disabled="!editable(l)" :data-unit="u.id === 0 ? 'base' : u.name" @focus="onFocus(l, u.id)" @change="save(l)"
                  @keydown.enter.prevent="($event.target as HTMLInputElement).blur(); next()" />
                <span>{{ unitLabel(u.name) }}</span>
              </label>
            </div>
            <div v-if="calcNote[l.key] && !reordering" class="small calc" data-testid="count-calc">{{ calcNote[l.key] }}</div>
          </div>
        </template>
        <button v-if="c?.status === 'counting'" class="btn small link danger dropbtn" data-testid="count-drop" @click="drop">{{ t('kc.ct.r.drop') }}</button>
      </div>
      <!-- the keypad (Q9): a key keeps the box in hand -->
      <div v-if="pad && !(split && view === null)" class="pad" data-testid="count-pad">
        <button v-for="k in PAD" :key="k" type="button" class="pk" :class="{ op: '+×−'.includes(k) && k.length === 1, none: k === 'none', wait: moving === 'none' && k === 'none' }" :data-key="k"
          :aria-busy="moving === 'none' && k === 'none' || undefined"
          :aria-label="k === 'back' ? t('kc.cr.back') : undefined" @mousedown.prevent @click="tap(k)">{{ keyText(k) }}</button>
      </div>
      <div v-if="counting" class="sheet-foot row foot">
        <input v-model="code" class="scan" :placeholder="'⌗ ' + t('kc.rc.scan')" :aria-label="t('kc.rc.scan')" data-testid="count-scan"
          @keydown.enter.prevent="scan" />
        <button v-if="done < mine.length && !(split && view === null)" class="btn" :class="{ primary: pad, grow: pad, wait: !!moving }" :aria-busy="!!moving || undefined" data-testid="count-next"
          @mousedown.prevent @click="pad ? tap('next') : next()">{{ t('kc.ct.r.next') }}</button>
        <button class="btn" :class="{ primary: !pad }" :disabled="busy || !done" data-testid="count-submit" @click="submit">
          {{ split && placesLeft ? t('kc.cr.submit_left', { n: placesLeft }) : t('kc.ct.r.submit') }}</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.countrun { height: 94vh; max-height: 94vh; }
@media (min-width: 900px) { .sheet-mask { align-items: center; } .countrun { border-radius: 14px; height: 88vh; } }
.title { margin: 0 6px; }
.bar { height: 4px; background: #f1ece4; border-radius: 2px; margin-top: 8px; overflow: hidden; }
.bar i { display: block; height: 100%; background: var(--brand); transition: width .2s; }
.place { margin-top: 6px; }
.cline { border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; display: grid; gap: 6px; background: #fff; }
.cline.on { border-color: #cfe7d6; }
.cline:focus-within { border-color: var(--brand); }
.ok { color: #1e7b3c; }
.tag { font-size: 11.5px; padding: 0 6px; border-radius: 4px; background: #fff4e0; color: #9a5b00; font-weight: 500; }
.boxes { gap: 8px; flex-wrap: wrap; }
.box { display: inline-flex; align-items: center; gap: 4px; border: 1px solid var(--line); border-radius: 8px; padding: 2px 8px; }
.box input { width: 72px; border: 0; padding: 6px 0; font-size: 18px; font-weight: 600; background: transparent; }
.box span { color: var(--muted); font-size: 13px; }
.red { color: var(--brand); }
.green { color: #1e7b3c; }
.taken { color: #a15c00; }
.hint { color: #a15c00; }
.ptag { background: #e8f0fe; color: #1a56c4; }
.cut { background: #fbf6ec; color: #6b5a4e; display: grid; gap: 2px; }
.foot { gap: 8px; }
/* 按位置分人 (Q10) */
.pcard { border: 1px solid var(--line); border-radius: 12px; padding: 12px; display: grid; gap: 6px; background: #fff; cursor: pointer; }
.pcard.p-done { border-color: #cfe7d6; }
.pcard.p-mine { border-color: var(--brand); box-shadow: 0 0 0 2px #fbe3da; }
.pcard .take { justify-self: start; }
.pill.ps-done { background: #e6f4ea; color: #1e7b3c; }
.pill.ps-doing { background: #e8f0fe; color: #1a56c4; }
.pill.ps-nobody { background: #fff4e0; color: #9a5b00; }
.pbar { height: 5px; background: #f1ece4; border-radius: 3px; overflow: hidden; }
.pbar i { display: block; height: 100%; background: var(--brand); }
.p-done .pbar i { background: #1e7b3c; }
.ptabs { display: flex; gap: 6px; overflow-x: auto; padding-bottom: 2px; }
.ptab { flex: none; border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 6px 12px; font: inherit; font-weight: 600; cursor: pointer; white-space: nowrap; }
.ptab.ok { border-color: #cfe7d6; color: #1e7b3c; background: #eefaf3; }
.ptab.on { background: #2b211c; border-color: #2b211c; color: #fff; }
/* 路线顺序 (Q11) */
.mv { gap: 4px; }
.mv .btn { min-width: 36px; }
/* the keypad (Q9) */
.box.act { border-color: var(--brand); box-shadow: 0 0 0 2px #fbe3da; }
.calc { color: #6b5a4e; }
.pad { display: grid; grid-template-columns: repeat(4, 1fr); gap: 6px; padding: 8px 10px; background: #efebe6; }
.pk { min-height: 46px; border: 0; border-radius: 10px; background: #fff; font: inherit; font-size: 20px; font-weight: 600; cursor: pointer; color: var(--ink, #222); }
.pk.op { background: #ddd7d0; }
.pk.none { background: #fdf0e6; color: var(--brand); font-size: 15px; }
.pk:active { filter: brightness(.92); }
/* the row before is on its way */
.wait { opacity: .5; cursor: progress; }
.scan { flex: 1; min-width: 0; }
.dropbtn { justify-self: start; }
</style>
