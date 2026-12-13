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
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { ApiError, get, post, put } from '../../api'
import { locale, t } from '../../i18n'
import { countUnits, joinCount, qtyText, signedQty, splitCount, stockError, type CountPlace, type StockCount, type StockCountLine } from '../../stock'
import { gridPrefer, setGridPrefer, useWide, type Cell, type GridCol } from '../../grid'
import StockGrid from './StockGrid.vue'
import StockPage, { type Watch } from './StockPage.vue'
import '../../stockGridMore'
import { calcQty } from '../../gridCalc'
import { PAD, hasOp, press, type PadKey } from '../../stockCount'

// work: on the workbench (always the phone's cards)
const props = defineProps<{ base: string; id: number; work?: boolean }>()
const emit = defineEmits<{ close: []; done: [StockCount] }>()

const c = ref<StockCount | null>(null)
// what is in each line's boxes: line → unit id (0 the base unit) → typed
const boxes = reactive<Record<number, Record<number, string>>>({})
const error = ref('')
const note = ref('')
const busy = ref(false)
const root = ref<HTMLElement | null>(null)

// lines written with no network, kept on this phone until sent
interface Write { qty: number | null; typed: string }
const QKEY = `kc-count:${props.base}:${props.id}`
const queue = ref<Record<number, Write>>(readQueue())
function readQueue(): Record<number, Write> {
  try { return JSON.parse(localStorage.getItem(QKEY) || '{}') } catch { return {} }
}
function keepQueue() {
  if (Object.keys(queue.value).length) localStorage.setItem(QKEY, JSON.stringify(queue.value))
  else localStorage.removeItem(QKEY)
}

const url = computed(() => `${props.base}/stock/counts/${props.id}`)
// the count as an Excel file (back office only)
const exportHref = computed(() => `/api/v1${url.value}?format=xlsx&lang=${locale.value}`)
function take(v: StockCount, only?: number) {
  c.value = v
  for (const l of v.lines) {
    if (only != null && l.stock_item_id !== only) continue
    const w = queue.value[l.stock_item_id]
    boxes[l.stock_item_id] = splitCount(w ? { ...l, ...w } : l)
  }
}
async function load() {
  try { take(await get<StockCount>(url.value)); error.value = '' } catch (e) { error.value = stockError(e) }
  void flush()
}
onMounted(() => { void load(); window.addEventListener('online', flush) })
onBeforeUnmount(() => window.removeEventListener('online', flush))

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
  if (l) await focus(l.stock_item_id)
}
const editable = (l: StockCountLine) => counting.value && (!c.value!.recounting || l.recount)
const written = (l: StockCountLine) => l.qty != null || queue.value[l.stock_item_id]?.qty != null
const mine = computed(() => (c.value?.lines ?? []).filter(editable))
const done = computed(() => mine.value.filter(written).length)
// the lines place by place, in the order of the sheet
const groups = computed(() => {
  const out: { place: string; id: number; lines: StockCountLine[] }[] = []
  for (const l of ordered.value) {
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
const ordered = computed(() => {
  const ls = c.value?.lines ?? []
  if (!reordering.value) return ls
  return order.value.map(id => ls.find(l => l.stock_item_id === id)!).filter(Boolean)
})
function startReorder() { order.value = (c.value?.lines ?? []).map(l => l.stock_item_id); reordering.value = true }
function moveLine(l: StockCountLine, by: number) {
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
      item_order: lines.map(l => l.stock_item_id) })
    note.value = t('kc.cr.kept_route')
  } catch (e) { error.value = stockError(e) }
}

// ---- 盘点键盘 (Q9): digits, + × − worked out (3×3 = 9), 没有了 (0, not
// "not counted"), 下一个; on the workbench and on phones, no phone keyboard ----
const coarse = typeof matchMedia === 'function' && matchMedia('(pointer: coarse)').matches
const pad = computed(() => (props.work || coarse) && counting.value && !reordering.value)
const act = ref<{ item: number; unit: number } | null>(null)
const calcNote = reactive<Record<number, string>>({})
const lineOf = (item: number) => c.value?.lines.find(l => l.stock_item_id === item)
// another box: the one left is worked out and sent
function onFocus(l: StockCountLine, unit: number) {
  const prev = act.value
  act.value = { item: l.stock_item_id, unit }
  const was = prev && (prev.item !== l.stock_item_id || prev.unit !== unit) ? lineOf(prev.item) : null
  if (was) void save(was)
}
// a box with + × − worked out; the line says what was typed
function workOut(l: StockCountLine): boolean {
  const b = boxes[l.stock_item_id] ?? {}
  for (const u of countUnits(l)) {
    const v = (b[u.id] ?? '').toString().trim()
    if (!v || !hasOp(v)) continue
    const n = calcQty(v)
    if (n == null) { error.value = t('kc.cr.calc_bad', { expr: v }); return false }
    b[u.id] = String(n)
    const w = joinCount(l, b)
    calcNote[l.stock_item_id] = t('kc.cr.calc', { expr: v, unit: u.name, sum: String(n) }) +
      (l.units.length && w.qty != null ? ' · ' + t('kc.cr.total', { q: qtyText(w.qty, l.unit) }) : '')
  }
  return true
}
async function key(k: PadKey) {
  if (!act.value) {
    const l = mine.value.find(x => !written(x) && (!split.value || x.place_id === view.value))
    if (l) await focus(l.stock_item_id)
    if (!act.value) return
  }
  const l = lineOf(act.value.item)
  if (!l || !editable(l)) return
  if (k === 'none') {
    boxes[l.stock_item_id] = { 0: '0' }
    calcNote[l.stock_item_id] = t('kc.cr.calc_none')
    await save(l)
    await next()
    return
  }
  const b = (boxes[l.stock_item_id] ??= {})
  b[act.value.unit] = press(String(b[act.value.unit] ?? ''), k)
}
async function padNext() {
  const l = act.value ? lineOf(act.value.item) : null
  if (l) await save(l)
  await next()
}
const keyText = (k: PadKey) => k === 'none' ? t('kc.cr.none') : k === 'back' ? '⌫' : k

const offline = (e: unknown) => !(e instanceof ApiError)
async function send(item: number, w: Write) {
  const v = await put<StockCount>(`${url.value}/lines/${item}`, { qty: w.qty, typed: w.typed })
  delete queue.value[item]
  keepQueue()
  // what was typed into the line while this was on its way (the rest in ml
  // after the boxes) stays in the boxes, and goes next
  const l = v.lines.find(x => x.stock_item_id === item)
  const now = l && boxes[item] ? joinCount(l, boxes[item]) : null
  if (l && now && (now.qty !== w.qty || now.typed !== w.typed)) {
    c.value = v
    void save(l)
    return v
  }
  take(v, item)
  return v
}
// the lines on their way: handing in waits for them
const sending = new Set<Promise<unknown>>()
function track<T>(p: Promise<T>): Promise<T> {
  sending.add(p)
  p.then(() => sending.delete(p), () => sending.delete(p))
  return p
}
async function save(l: StockCountLine) {
  if (!editable(l) || !workOut(l)) return
  const w = joinCount(l, boxes[l.stock_item_id] ?? {})
  const was = queue.value[l.stock_item_id] ?? { qty: l.qty, typed: l.typed }
  if (w.qty === was.qty && w.typed === was.typed) return
  try {
    await track(send(l.stock_item_id, w))
    note.value = ''; error.value = ''
  } catch (e) {
    if (!offline(e)) { error.value = stockError(e); return }
    queue.value[l.stock_item_id] = w
    keepQueue()
    note.value = t('kc.ct.r.offline')
  }
}
let flushing = false
async function flush() {
  if (flushing || !c.value || !counting.value) return
  flushing = true
  try {
    for (const [item, w] of Object.entries(queue.value)) {
      try { await send(Number(item), w) } catch (e) {
        if (offline(e)) { note.value = t('kc.ct.r.offline'); return }
        delete queue.value[Number(item)]; keepQueue(); error.value = stockError(e)
      }
    }
    if (!Object.keys(queue.value).length) note.value = ''
  } finally { flushing = false }
}

// 下一个: the next line not written yet, after the one in hand (in the place
// open, when the places are given to people: done there, back to them)
async function next() {
  const lines = split.value ? mine.value.filter(l => l.place_id === view.value) : mine.value
  const at = document.activeElement?.closest('[data-line]')?.getAttribute('data-line')
  const from = lines.findIndex(l => String(l.stock_item_id) === at)
  const after = [...lines.slice(from + 1), ...lines.slice(0, from + 1)]
  const l = after.find(x => !written(x))
  if (l) { await focus(l.stock_item_id); return }
  if (split.value && view.value != null && lines.length) {
    note.value = t('kc.cr.place_done', { place: lines[0].place || t('kc.ct.r.no_place') })
    act.value = null
    view.value = null
  }
}
async function focus(item: number) {
  await nextTick()
  const el = root.value?.querySelector<HTMLElement>(`[data-line="${item}"]`)
  el?.scrollIntoView({ block: 'center', behavior: 'smooth' })
  el?.querySelector<HTMLInputElement>('input')?.focus({ preventScroll: true })
}

// 扫条码 (§5.5): the line of the code, one more of its unit
const code = ref('')
async function scan() {
  const s = code.value.trim()
  code.value = ''
  if (!s || !c.value) return
  let hit: { l: StockCountLine; unit: number } | null = null
  for (const l of c.value.lines) {
    if (l.barcodes.includes(s)) { hit = { l, unit: 0 }; break }
    const u = l.units.find(x => x.barcode === s)
    if (u) { hit = { l, unit: u.id }; break }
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
  const b = (boxes[l.stock_item_id] ??= {})
  b[unit] = String(Number(b[unit] || 0) + 1)
  const uname = countUnits(l).find(x => x.id === unit)?.name ?? l.unit
  note.value = t('kc.rc.scan_hit', { name: l.name, unit: uname })
  await save(l)
  await focus(l.stock_item_id)
}

async function submit() {
  if (!c.value || busy.value) return
  while (sending.size) await Promise.allSettled([...sending])
  await flush()
  if (Object.keys(queue.value).length) { error.value = t('kc.ct.r.offline'); return }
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
    queue.value = {}; keepQueue()
    emit('done', v)
  } catch (e) { error.value = stockError(e) }
}

// ---- the page and its grid on a computer, in the back office (§14.6) ----
const wide = useWide()
const prefer = ref(gridPrefer())
const page = computed(() => wide.value && prefer.value && !props.work)
function switchTo(grid: boolean) { prefer.value = grid; setGridPrefer(grid) }
const sheetRef = ref<InstanceType<typeof StockGrid> | null>(null)
// the lines in the order of the sheet (only those asked again when recounting)
const rows = computed(() => (c.value?.lines ?? []).filter(l => !c.value?.recounting || l.recount))
// a line's k-th pack (the largest first)
const packOf = (l: StockCountLine, k: number) => k < l.units.length ? countUnits(l)[k] : null
const twoPacks = computed(() => rows.value.some(l => l.units.length > 1))
const boxOf = (l: StockCountLine, unit: number) => boxes[l.stock_item_id]?.[unit] ?? ''
function setBox(l: StockCountLine, unit: number, v: Cell) {
  const b = (boxes[l.stock_item_id] ??= {})
  b[unit] = v == null ? '' : String(v)
  void save(l)
}
const packCol = (k: number, label: string): GridCol => ({
  key: 'pack' + k, label, kind: 'num', calc: true, stop: true, width: '96px', right: true, test: 'grid-pack' + k,
  ro: (l: StockCountLine) => !editable(l) || !packOf(l, k), ph: (l: StockCountLine) => packOf(l, k)?.name ?? '',
  get: (l: StockCountLine) => packOf(l, k) ? boxOf(l, packOf(l, k)!.id) : '',
  set: (l: StockCountLine, v: Cell) => { const u = packOf(l, k); if (u) setBox(l, u.id, v) },
  text: (l: StockCountLine) => packOf(l, k) && boxOf(l, packOf(l, k)!.id) ? boxOf(l, packOf(l, k)!.id) + ' ' + packOf(l, k)!.name : '',
})
const sumText = (l: StockCountLine) => {
  const w = joinCount(l, boxes[l.stock_item_id] ?? {})
  return w.qty == null ? '' : qtyText(w.qty, l.unit)
}
const cols = computed<GridCol[]>(() => {
  const list: GridCol[] = [
    { key: 'place', label: t('kc.gd.col.place'), kind: 'show', width: '110px', test: 'grid-place',
      get: (l: StockCountLine, i: number) => i > 0 && rows.value[i - 1].place === l.place ? '' : l.place || t('kc.ct.r.no_place') },
    { key: 'item', label: t('kc.gd.col.item'), kind: 'show', width: '26%', test: 'grid-item',
      get: (l: StockCountLine) => l.name + (l.recount ? ' · ' + t('kc.ct.r.recount_tag') : '') },
    packCol(0, t('kc.gd.col.packs')),
  ]
  if (twoPacks.value) list.push(packCol(1, t('kc.gd.col.packs2')))
  list.push({ key: 'loose', label: t('kc.gd.col.loose'), kind: 'num', calc: true, stop: true, width: '96px', right: true, test: 'grid-loose',
    ro: (l: StockCountLine) => !editable(l), ph: (l: StockCountLine) => l.unit,
    get: (l: StockCountLine) => boxOf(l, 0), set: (l: StockCountLine, v: Cell) => setBox(l, 0, v),
    text: (l: StockCountLine) => boxOf(l, 0) ? boxOf(l, 0) + ' ' + l.unit : '' })
  list.push({ key: 'sum', label: t('kc.gd.col.sum'), kind: 'show', width: '110px', right: true, test: 'grid-sum', get: sumText,
    mark: (l: StockCountLine) => written(l) ? 'ok' : '' })
  if (c.value?.see_book) {
    list.push({ key: 'book', label: t('kc.gd.col.book'), kind: 'show', width: '100px', right: true, test: 'grid-book',
      get: (l: StockCountLine) => l.book != null ? qtyText(l.book, l.unit) : '' })
    list.push({ key: 'diff', label: t('kc.gd.col.diff'), kind: 'show', width: '100px', right: true, test: 'grid-diff',
      get: (l: StockCountLine) => l.diff != null ? signedQty(l.diff, l.unit) : '', mark: (l: StockCountLine) => l.over ? 'bad' : '' })
  }
  return list
})
const foot = computed<Record<string, string>>(() => ({ item: t('kc.gd.counted', { n: done.value, all: mine.value.length }) }))
// what to look at before handing in: lines not counted yet, a difference over the line
const watchList = computed<Watch[]>(() => {
  const out: Watch[] = []
  const left = rows.value.map((l, i) => ({ l, i })).filter(x => editable(x.l) && !written(x.l))
  for (const x of left.slice(0, 8)) out.push({ i: x.i, col: x.l.units.length ? 'pack0' : 'loose', kind: 'warn', text: t('kc.gd.w.uncounted', { row: x.i + 1, name: x.l.name }) })
  if (left.length > 8) out.push({ i: left[8].i, col: 'loose', kind: 'warn', text: t('kc.gd.w.left', { n: left.length - 8 }) })
  // written before another count changed the book: count it again (that count is not taken twice)
  if (counting.value) rows.value.forEach((l, i) => {
    if (l.overtaken) out.push({ i, col: 'loose', kind: 'warn', text: t('kc.gd.w.overtaken', { row: i + 1, name: l.name, no: l.overtaken }) })
  })
  if (c.value?.see_book) rows.value.forEach((l, i) => {
    if (l.over && l.diff != null) out.push({ i, col: 'loose', kind: 'bad', text: t('kc.gd.w.diff', { row: i + 1, name: l.name, q: signedQty(l.diff, l.unit) }) })
  })
  return out
})
</script>

<template>
  <!-- the back office on a computer: a page with a grid (§14.6) -->
  <StockPage v-if="page" test="count-run" :signs="[t('kc.gd.sign.count'), t('kc.gd.sign.recheck')]" prefix="count" :data-status="c?.status" :title="c?.name ?? ''" :no="c?.no"
    :send="counting ? t('kc.ct.r.submit') : ''" :busy="busy || !done" :error="error" :watch="watchList" cur=""
    @close="emit('close')" @cards="switchTo(false)" @send="submit" @goto="(i, col) => sheetRef?.focusAt(i, col)">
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
    <StockGrid v-if="c" ref="sheetRef" kind="count" :cols="cols" :rows="rows" :foot="foot" test="count-grid" @submit="submit" />
  </StockPage>
  <div v-else class="sheet-mask" @click.self="emit('close')">
    <div ref="root" class="sheet countrun" data-testid="count-run" :data-status="c?.status">
      <div class="sheet-head">
        <div class="row between">
          <button class="btn small link" :aria-label="t('back')" @click="emit('close')">‹</button>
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
          <button type="button" class="ptab" data-testid="count-places" @click="view = null; act = null">‹ {{ t('kc.cr.places') }}</button>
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
          <div v-for="l in g.lines" :key="l.stock_item_id" class="cline" :class="{ on: written(l) }" :data-line="l.stock_item_id"
            :data-stock="l.name">
            <div class="row between">
              <b>{{ l.name }} <span v-if="l.recount" class="tag">{{ t('kc.ct.r.recount_tag') }}</span></b>
              <span v-if="reordering" class="row mv">
                <button type="button" class="btn small" data-act="up" :aria-label="t('kc.cr.up')" @click="moveLine(l, -1)">↑</button>
                <button type="button" class="btn small" data-act="down" :aria-label="t('kc.cr.down')" @click="moveLine(l, 1)">↓</button></span>
              <span v-else-if="written(l)" class="ok">✓</span>
            </div>
            <div v-if="c?.see_book && l.book != null" class="small muted" data-testid="count-book">
              {{ t('kc.ct.r.book', { q: qtyText(l.book, l.unit) }) }}
              <span v-if="l.diff != null" :class="{ red: l.diff < 0, green: l.diff > 0 }"> · {{ t('kc.ct.r.diff', { q: signedQty(l.diff, l.unit) }) }}</span>
            </div>
            <div v-if="c?.see_book && l.pending" class="small muted">{{ t('kc.ct.r.pending', { q: qtyText(l.pending, l.unit) }) }}</div>
            <div v-if="l.overtaken && counting" class="small taken" data-testid="count-overtaken">⚠ {{ t('kc.ct.r.overtaken', { no: l.overtaken }) }}</div>
            <div v-if="l.units.length && editable(l) && !written(l) && !reordering" class="small muted">{{ t('kc.ct.r.mixed', { unit: l.units[0].name }) }}</div>
            <div v-if="!reordering" class="row boxes">
              <label v-for="u in countUnits(l)" :key="u.id" class="box" :class="{ act: pad && act?.item === l.stock_item_id && act.unit === u.id }">
                <input v-model="boxes[l.stock_item_id][u.id]" :type="pad ? 'text' : 'number'" :inputmode="pad ? 'none' : 'decimal'" min="0" step="any"
                  :disabled="!editable(l)" :data-unit="u.id === 0 ? 'base' : u.name" @focus="onFocus(l, u.id)" @change="save(l)"
                  @keydown.enter.prevent="($event.target as HTMLInputElement).blur(); next()" />
                <span>{{ u.name }}</span>
              </label>
            </div>
            <div v-if="calcNote[l.stock_item_id] && !reordering" class="small calc" data-testid="count-calc">{{ calcNote[l.stock_item_id] }}</div>
          </div>
        </template>
        <button v-if="c?.status === 'counting'" class="btn small link danger dropbtn" data-testid="count-drop" @click="drop">{{ t('kc.ct.r.drop') }}</button>
      </div>
      <!-- the keypad (Q9): a key keeps the box in hand -->
      <div v-if="pad && !(split && view === null)" class="pad" data-testid="count-pad">
        <button v-for="k in PAD" :key="k" type="button" class="pk" :class="{ op: '+×−'.includes(k) && k.length === 1, none: k === 'none' }" :data-key="k"
          :aria-label="k === 'back' ? t('kc.cr.back') : undefined" @mousedown.prevent @click="key(k)">{{ keyText(k) }}</button>
      </div>
      <div v-if="counting" class="sheet-foot row foot">
        <input v-model="code" class="scan" :placeholder="'⌗ ' + t('kc.rc.scan')" :aria-label="t('kc.rc.scan')" data-testid="count-scan"
          @keydown.enter.prevent="scan" />
        <button v-if="done < mine.length && !(split && view === null)" class="btn" :class="{ primary: pad, grow: pad }" data-testid="count-next"
          @mousedown.prevent @click="pad ? padNext() : next()">{{ t('kc.ct.r.next') }}</button>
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
.scan { flex: 1; min-width: 0; }
.dropbtn { justify-self: start; }
</style>
