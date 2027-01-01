<script setup lang="ts">
// 报损 (docs/INVENTORY_DESIGN.md §11, mockup 07): stock items as written, or
// a product's portions taken apart by its recipe; a reason, photos (a must
// for some reasons), a note. What it takes and costs is asked of the server
// as it is written; over the store's line it waits for a manager. The same
// form for the back office and the workbench (no amounts there). The key of
// one form goes with every try, so a slow network never writes it twice.
// In the back office on a computer it is a whole page with a grid
// (docs/INVENTORY_FORM_DESIGN.md §14.6): the stock items, how many, the
// batch, what each costs; the reason, photos and note above it, one for the
// whole write-off (the server keeps one reason a write-off); at most 20 rows.
import { computed, onMounted, onUnmounted, reactive, ref, watch } from 'vue'
import { latest } from '../../retry'
import { get, newKey, post, put } from '../../api'
import { money, t } from '../../i18n'
import { shrink } from '../../photo'
import { batchFree, WASTE_LINES, writeOff, type WastePrefill } from '../../stockExpiry'
import { sendFile } from '../../directUpload'
import { haveOf, MILLI, qtyNum, qtyText, reasonName, stockError, toMilli, wasteWhat, type StockBatch, type StockItem, type StockOverview, type Waste, type WastePreview, type WasteProduct, type WasteReason, unitLabel } from '../../stock'
import { CELLS, leftText, type QuickAmount, type QuickCell, type WasteQuick } from '../../stockWaste'
import { gridPrefer, setGridPrefer, useWide, type Cell, type GridCol } from '../../grid'
import { useGridTools } from '../../stockGridTools'
import StockGrid from './StockGrid.vue'
import StockPage, { type Watch } from './StockPage.vue'
import StockPick from './StockPick.vue'
import StockPaste from './StockPaste.vue'
import StockItemForm from './StockItemForm.vue'
import TplBar from './TplBar.vue'
import { can } from '../../session'
import { differs, fillQty, keepAsSent, offerTemplate, type StockTemplate, type TemplateFill, type TplUsed } from '../../stockTemplates'
import { sendAgain, sentBefore, sentGone, sentNo, sentSame } from '../../stockGridMore'

// prefill: lines to write off as they are, a batch each (临期和过期, §13);
// overview (the back office): its categories for F7, a new stock item from
// the grid when canNew (inventory.manage)
// tpl: a template to fill at once, and mark the checklist item it is for
// (docs/INVENTORY_FORM_DESIGN.md §13.6): a template's with nothing written is
// 今天没有, no document, and the item is ticked
// expiring: the store's batches near and past expiry, written off from the
// workbench's done view in one tap (§8)
// start: a stock item scanned (扫一扫, docs/INVENTORY_FORM_DESIGN.md §12): the first line, its usual amounts shown
const props = defineProps<{ base: string; cur: string; items: StockItem[]; work?: boolean; prefill?: WastePrefill | null
  overview?: StockOverview | null; canNew?: boolean; tpl?: number | null; mark?: number | null; expiring?: StockBatch[]; start?: number | null }>()
const emit = defineEmits<{ close: []; done: [Waste]; reload: []; none: [] }>()

// a line of one batch takes from it (the date shown), not the first to expire
// tpl: put by a template (blank there: not a line to mind)
interface Line { stock_item_id: number; unit_id: number; qty: string; batch_id?: number; expires_on?: string; tpl?: boolean }
const blank = (): Line => ({ stock_item_id: 0, unit_id: 0, qty: '' })
const mode = ref<'stock' | 'item'>('stock')
const f = reactive({ lines: (props.prefill?.lines.length ? props.prefill.lines.map(l => ({ stock_item_id: l.stock_item_id, unit_id: 0, qty: qtyNum(l.qty),
  batch_id: l.batch_id, expires_on: l.expires_on })) : [blank()]) as Line[], item_id: 0, choices: [] as number[], portions: '1', reason_id: 0, note: '' })
const reasons = ref<WasteReason[]>([])
const products = ref<WasteProduct[]>([])
const photos = ref<{ id: number; url: string }[]>([])
const preview = ref<WastePreview | null>(null)
const error = ref('')
const busy = ref(false)
const shooting = ref(false)
// The goods as stock items and a good thrown away are two documents, each with
// its own key: the draft kept of the first went on with the key the second
// was sent with, and taken up again it was said to be in the books already
// (review 1184f67 F05a-3).
const keys = { stock: newKey(), item: newKey() }
// the document in the books under this key when what is on the page is not what was sent then ('' none)
const sentAs = { stock: '', item: '' }
// the lines came written (临期和过期), not from the cells
const pre = ref<WastePrefill | null>(props.prefill ?? null)

// the reason of a template used before the reasons were read: it was dropped,
// and the page said no reason was picked; now it is picked once they are
let laterReason = 0
onMounted(async () => {
  try {
    const [r, p] = await Promise.all([get<{ reasons: WasteReason[] }>(`${props.base}/stock/waste-reasons`),
      get<{ products: WasteProduct[] }>(`${props.base}/stock/waste-products`), loadQuick()])
    reasons.value = r.reasons; products.value = p.products
    const want = props.prefill?.reason
    if (want) f.reason_id = r.reasons.find(x => x.code === want)?.id ?? 0
    else if (laterReason && !f.reason_id && r.reasons.some(x => x.id === laterReason)) f.reason_id = laterReason
  } catch (e) { error.value = stockError(e) }
})
const itemOf = (id: number) => props.items.find(x => x.id === id)
const product = computed(() => products.value.find(p => p.id === f.item_id))
// the product's choices by group; a size is one of its group
const groups = computed(() => {
  const out: { name: string; spec: boolean; template: number; choices: WasteProduct['choices'] }[] = []
  for (const c of product.value?.choices ?? []) {
    let g = out.find(x => x.template === c.template_id)
    if (!g) { g = { name: c.group, spec: c.spec, template: c.template_id, choices: [] }; out.push(g) }
    g.choices.push(c)
  }
  return out
})
function pickProduct() {
  // the first size of each group of sizes, chosen
  f.choices = groups.value.filter(g => g.spec).map(g => g.choices[0].id)
}
function toggle(g: { spec: boolean; choices: { id: number }[] }, id: number) {
  if (g.spec) { f.choices = [...f.choices.filter(c => !g.choices.some(x => x.id === c)), id]; return }
  f.choices = f.choices.includes(id) ? f.choices.filter(c => c !== id) : [...f.choices, id]
}
function pickItem(l: Line) { l.unit_id = 0; l.batch_id = undefined; l.expires_on = undefined }

const reason = computed(() => reasons.value.find(r => r.id === f.reason_id))
const mustPhoto = computed(() => reasons.value.filter(r => r.photo).map(reasonName).join('、'))
const body = computed(() => mode.value === 'item'
  ? { item_id: f.item_id, choice_ids: f.choices, portions: Number(f.portions) || 0 }
  : { lines: f.lines.filter(l => l.stock_item_id && Number(l.qty) > 0)
    .map(l => ({ stock_item_id: l.stock_item_id, unit_id: l.unit_id || null, unit_qty: toMilli(l.qty), batch_id: l.batch_id ?? null })) })
const ready = computed(() => mode.value === 'item' ? !!f.item_id && Number(f.portions) > 0 : (body.value.lines?.length ?? 0) > 0)

// what it takes, asked again a moment after each change
// (an answer to an older ask is dropped, review 5b80f72 F05b-15)
let timer = 0
const previewTurn = latest()
watch([body, mode], () => {
  clearTimeout(timer)
  preview.value = null
  const mine = previewTurn.next()
  if (!ready.value) return
  timer = window.setTimeout(async () => {
    try {
      const p = await post<WastePreview>(`${props.base}/stock/wastes/preview`, body.value)
      if (!mine()) return
      preview.value = p; error.value = ''
    } catch (e) { if (mine()) error.value = stockError(e) }
  }, 300)
}, { deep: true })
const takes = computed(() => (preview.value?.lines ?? []).map(l => `${l.name} ${qtyText(l.qty, l.unit)}`).join(' · '))

async function addPhoto(ev: Event) {
  const file = (ev.target as HTMLInputElement).files?.[0]
  ;(ev.target as HTMLInputElement).value = ''
  if (!file) return
  shooting.value = true
  try {
    const small = await shrink(file)
    const r = await sendFile<{ id: number }>(`${props.base}/stock/waste-photos`, 'stock_photo', small)
    photos.value.push({ id: r.id, url: URL.createObjectURL(small) })
  } catch (e) { error.value = stockError(e) } finally { shooting.value = false }
}

// ---- 常报的 (docs/INVENTORY_FORM_DESIGN.md §8, Q7): 8 cells, the store's
// pinned first, then the most written off; a stock item's usual amounts one
// tap each; the owner pins ----
const quick = ref<WasteQuick | null>(null)
async function loadQuick() {
  try { quick.value = await get<WasteQuick>(`${props.base}/stock/waste-quick`) } catch { quick.value = null }
}
// a cell is one the form can write: a stock item kept here, a product with a recipe
const cells = computed(() => (quick.value?.cells ?? []).filter(c => c.stock_item_id ? !!itemOf(c.stock_item_id) : products.value.some(p => p.id === c.item_id)))
const quickOn = computed(() => !pre.value && !used.value && cells.value.length > 0)
const cellOf = (stockID: number) => cells.value.find(c => c.stock_item_id === stockID)
const cellOn = (c: QuickCell) => c.item_id ? mode.value === 'item' && f.item_id === c.item_id
  : mode.value === 'stock' && active.value >= 0 && f.lines[active.value]?.stock_item_id === c.stock_item_id
// the line whose amounts show
const active = ref(props.start && !props.prefill ? 0 : -1)
if (props.start && !props.prefill) f.lines[0].stock_item_id = props.start
const formRef = ref<HTMLElement | null>(null)
function pickCell(c: QuickCell) {
  if (c.item_id) {
    mode.value = 'item'; f.item_id = c.item_id; f.portions = '1'; pickProduct(); active.value = -1
    return
  }
  mode.value = 'stock'
  let i = f.lines.findIndex(l => l.stock_item_id === c.stock_item_id && !l.batch_id)
  if (i < 0) {
    i = f.lines.findIndex(l => !l.stock_item_id)
    if (i < 0) {
      if (f.lines.length >= MAX) return
      f.lines.push(blank()); i = f.lines.length - 1
    }
    f.lines[i].stock_item_id = c.stock_item_id!; pickItem(f.lines[i])
  }
  active.value = i
  if (page.value) setTimeout(() => sheetRef.value?.focusAt(i, 'qty'))
}
function pickOther() {
  mode.value = 'stock'
  let i = f.lines.findIndex(l => !l.stock_item_id)
  if (i < 0) {
    if (f.lines.length >= MAX) return
    f.lines.push(blank()); i = f.lines.length - 1
  }
  active.value = i
  setTimeout(() => (formRef.value?.querySelectorAll<HTMLSelectElement>('[data-testid=waste-item]')[i])?.focus())
}
const activeLine = computed(() => mode.value === 'stock' && active.value >= 0 ? f.lines[active.value] ?? null : null)
const activeCell = computed(() => activeLine.value?.stock_item_id ? cellOf(activeLine.value.stock_item_id) ?? null : null)
const amtOn = (l: Line, a: QuickAmount) => (l.unit_id || 0) === (a.unit_id ?? 0) && toMilli(l.qty) === a.unit_qty
function pickAmount(l: Line, a: QuickAmount) { l.unit_id = a.unit_id ?? 0; l.qty = qtyNum(a.unit_qty) }
function otherAmount() {
  const i = active.value
  setTimeout(() => (formRef.value?.querySelectorAll<HTMLInputElement>('[data-testid=waste-qty]')[i])?.focus())
}
// the owner and managers pin, in the back office
const pinner = computed(() => !props.work && can('inventory.manage'))
const pinned = computed(() => (quick.value?.cells ?? []).filter(c => c.pinned))
const isPinned = (x: { stock_item_id?: number; item_id?: number }) => pinned.value.some(c => x.stock_item_id ? c.stock_item_id === x.stock_item_id : c.item_id === x.item_id)
const pinNote = ref('')
async function togglePin(x: { stock_item_id?: number; item_id?: number }, name: string) {
  error.value = ''; pinNote.value = ''
  const on = isPinned(x)
  const list = pinned.value.filter(c => x.stock_item_id ? c.stock_item_id !== x.stock_item_id : c.item_id !== x.item_id)
    .map(c => ({ stock_item_id: c.stock_item_id ?? null, item_id: c.item_id ?? null }))
  if (!on) {
    if (list.length >= CELLS) { error.value = t('kc.wq.pin_full'); return }
    list.push({ stock_item_id: x.stock_item_id ?? null, item_id: x.item_id ?? null })
  }
  try {
    await put(`${props.base}/stock/waste-pins`, { pins: list })
    pinNote.value = t(on ? 'kc.wq.unpinned' : 'kc.wq.pinned', { name })
    await loadQuick()
  } catch (e) { error.value = stockError(e) }
}

// ---- from a template or the person's last (docs/INVENTORY_FORM_DESIGN.md §13.5) ----
const used = ref<TplUsed | null>(null)
const bar = ref(!props.prefill)
// batches that did not fit on this write-off are said (F05a-16)
const moreText = (p?: WastePrefill | null) => [p?.more ? t('kc.ex.more', { max: WASTE_LINES, n: p.more }) : '', p?.held ? t('kc.ex.held', { n: p.held }) : ''].filter(Boolean).join(' ')
const notice = ref(moreText(props.prefill))
const tplKeeper = computed(() => !props.work && can('inventory.manage'))
function useFill(x: TemplateFill, tpl: StockTemplate | null) {
  if (f.lines.some(l => l.stock_item_id) && !confirm(t('kc.tp.replace'))) return
  mode.value = 'stock'
  if (!reasons.value.length) laterReason = x.reason_id ?? 0
  else if (x.reason_id && reasons.value.some(r => r.id === x.reason_id)) f.reason_id = x.reason_id
  const on = x.lines.filter(l => !l.off && itemOf(l.stock_item_id)).slice(0, MAX)
  f.lines = on.map(l => ({ stock_item_id: l.stock_item_id, unit_id: l.unit_id ?? 0, qty: fillQty(l), tpl: true }))
  if (!f.lines.length) f.lines.push(blank())
  const off = x.lines.length - on.length
  used.value = { tpl, fill: x }
  bar.value = false
  notice.value = [tpl ? t('kc.tp.used', { name: tpl.name }) : x.from ? t('kc.tp.last_from', { no: x.from }) : '', off ? t('kc.tp.off', { n: off }) : '']
    .filter(Boolean).join(' · ')
}
const keepTpl = ref(false)
// a template this person may not change (the head office's) offers no
// 下次也这样 (review 5b80f72 F05b-17)
const tplDiffers = computed(() => mode.value === 'stock' && !!used.value?.tpl && tplKeeper.value && used.value.tpl.edit !== false && differs('waste', f.lines, used.value.tpl, itemOf))
const blankN = computed(() => mode.value !== 'stock' ? 0 : f.lines.filter(l => l.stock_item_id && l.tpl && !(toMilli(l.qty) > 0)).length)

// a template's with nothing written (§13.3, §13.6): 今天没有
const none = computed(() => mode.value === 'stock' && !!used.value?.tpl && !ready.value)
// 报损 · 鲜奶 300 ml: what goes, written on the button (§8)
const sendWhat = computed(() => {
  if (!ready.value) return ''
  if (mode.value === 'item') return `${product.value?.name ?? ''} × ${Number(f.portions) || 1}`
  const ls = f.lines.filter(l => l.stock_item_id && Number(l.qty) > 0)
  if (ls.length > 1) return t('kc.wq.n_lines', { n: ls.length })
  return `${itemOf(ls[0].stock_item_id)?.name ?? ''} ${qtyText(toMilli(ls[0].qty), unitName(ls[0]))}`
})
const sendText = computed(() => none.value ? t('kc.tp.none_today') : sendWhat.value ? t('kc.wq.send', { what: sendWhat.value }) : t('kc.ws.post'))
async function noneToday() {
  error.value = ''; busy.value = true
  try {
    if (props.mark) await post(`/work/checklist-marks/${props.mark}${props.work ? '' : '?via=desk'}`, { text: '', none: true })
    tools.clearKept()
    emit('none')
  } catch (e) { error.value = stockError(e) } finally { busy.value = false }
}
async function save() {
  if (none.value) return noneToday()
  if (!ready.value) { error.value = mode.value === 'item' ? t('kc.ws.pick_item') : t('kc.ws.need_line'); return }
  if (!f.reason_id) { error.value = t('kc.ws.need_reason'); return }
  if (reason.value?.photo && !photos.value.length) { error.value = t('kc.err.PHOTO_REQUIRED'); return }
  const way = mode.value
  if (sentAs[way]) { if (!sendAgain(sentAs[way])) return; sentAs[way] = ''; keys[way] = newKey(); tools.rekey() }
  error.value = ''; busy.value = true
  try {
    const byTpl = mode.value === 'stock' ? used.value?.fill.template_id ?? null : null
    const w = await post<Waste>(`${props.base}/stock/wastes`, { ...body.value, reason_id: f.reason_id, note: f.note,
      photo_ids: photos.value.map(p => p.id), template_id: byTpl }, { 'Idempotency-Key': keys[way] })
    tools.clearKept()
    const tpl = used.value?.tpl
    if (tpl && keepTpl.value && tplDiffers.value) {
      try { await keepAsSent(props.base, tpl, f.lines, itemOf) } catch { /* kept as it was */ }
    } else if (!used.value && mode.value === 'stock' && !props.prefill && tplKeeper.value) {
      offerTemplate({ base: props.base, kind: 'waste', name: reason.value ? reasonName(reason.value) : '', reason_id: f.reason_id || null,
        lines: f.lines.map(l => ({ ...l })), items: props.items })
    }
    if (!props.work) { emit('done', w); return }
    // the workbench: what was written, the 10 minutes to undo it, mine of today (§8)
    gone.value.push(...f.lines.map(l => l.batch_id ?? 0).filter(Boolean))
    doneW.value = w
    await loadQuick()
  } catch (e) {
    error.value = stockError(e)
    // in the books already under this key, not as it is now: said, and what is
    // on the page goes as a new document when pressed again and confirmed
    const was = sentBefore(e)
    if (was) {
      error.value = was
      if (sentGone(e)) { keys[way] = newKey(); tools.rekey() } else { sentAs[way] = sentNo(e); if (sentSame(e)) tools.clearKept() }
    }
  } finally { busy.value = false }
}

// ---- written, on the workbench (§8, Q8): undone by the person for 10
// minutes, one waiting taken back; mine of today; 临期和过期 in one tap ----
const doneW = ref<Waste | null>(null)
const gone = ref<number[]>([])
const now = ref(Date.now())
const ticker = window.setInterval(() => { now.value = Date.now() }, 1000)
onUnmounted(() => clearInterval(ticker))
const mine = computed(() => quick.value?.mine ?? [])
const doneNow = computed(() => mine.value.find(w => w.id === doneW.value?.id) ?? doneW.value)
const manager = computed(() => can('inventory.manage'))
const selfLeft = (w: Waste) => w.status === 'posted' && !manager.value ? leftText(w.undo_until, now.value) : ''
const canUndo = (w: Waste) => w.status === 'posted' && !!w.undo_until && (manager.value || !!selfLeft(w))
const expiringLeft = computed(() => (props.expiring ?? []).filter(b => !gone.value.includes(b.id)))
const hhmm = (at: string) => new Date(at).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', hour12: false })
async function act(w: Waste, what: 'undo' | 'drop') {
  if (what === 'undo' && !confirm(t('kc.ws.undo_confirm', { no: w.no }))) return
  error.value = ''; busy.value = true
  try {
    const x = await post<Waste>(`${props.base}/stock/wastes/${w.id}/${what}`, {})
    if (doneW.value?.id === x.id) doneW.value = x
    await loadQuick()
  } catch (e) { error.value = stockError(e) } finally { busy.value = false }
}
// a new write-off, blank or of a batch
function again(p: WastePrefill | null = null) {
  pre.value = p; doneW.value = null; error.value = ''; notice.value = moreText(p); preview.value = null
  mode.value = 'stock'; active.value = -1; used.value = null; bar.value = !p; keepTpl.value = false
  f.lines = p?.lines.length ? p.lines.map(l => ({ stock_item_id: l.stock_item_id, unit_id: 0, qty: qtyNum(l.qty), batch_id: l.batch_id, expires_on: l.expires_on })) : [blank()]
  f.item_id = 0; f.choices = []; f.portions = '1'; f.note = ''; photos.value = []; laterReason = 0
  f.reason_id = p?.reason ? reasons.value.find(x => x.code === p.reason)?.id ?? 0 : 0
  keys.stock = newKey(); keys.item = newKey(); sentAs.stock = sentAs.item = ''
}
function close() { if (doneW.value) emit('done', doneNow.value!); else emit('close') }

// ---- the page and its grid on a computer, in the back office (§14.6) ----
const wide = useWide()
const prefer = ref(gridPrefer())
const page = computed(() => wide.value && prefer.value && !props.work)
function switchTo(grid: boolean) { prefer.value = grid; setGridPrefer(grid) }
const sheetRef = ref<InstanceType<typeof StockGrid> | null>(null)
const row = ref(0)
const MAX = 20
const unitOf = (l: Line) => itemOf(l.stock_item_id)?.units.find(u => u.id === l.unit_id)
const factorOf = (l: Line) => unitOf(l)?.factor ?? MILLI
const unitName = (l: Line) => unitLabel(unitOf(l)?.name ?? itemOf(l.stock_item_id)?.unit)
const inUnit = (milli: number | null | undefined, l: Line) => milli == null || !l.stock_item_id ? '' : qtyNum(Math.round(milli * MILLI / factorOf(l)))
const str = (v: Cell) => v == null ? '' : String(v)
// what each row costs: when what it takes is the rows as written, one for one
const rowCost = computed(() => {
  const m = new Map<number, number>()
  const pv = preview.value
  if (!pv || pv.total == null || mode.value !== 'stock') return m
  const rows = f.lines.map((l, i) => ({ l, i })).filter(x => x.l.stock_item_id && Number(x.l.qty) > 0)
  if (rows.length !== pv.lines.length) return m
  rows.forEach((x, k) => { const a = pv.lines[k].amount; if (a != null) m.set(x.i, a) })
  return m
})
const batches = computed(() => f.lines.some(l => l.expires_on))
const cols = computed<GridCol[]>(() => {
  const list: GridCol[] = [
    { key: 'item', label: t('kc.gd.col.item'), kind: 'item', stop: l => !l.stock_item_id, width: '30%', test: 'grid-item',
      get: l => l.stock_item_id || null, set: (l, v) => { l.stock_item_id = Number(v) || 0; pickItem(l) } },
    { key: 'unit', label: t('kc.gd.col.unit'), kind: 'select', width: '80px', test: 'grid-unit', ro: l => !l.stock_item_id,
      options: l => [{ value: 0 as Cell, label: unitLabel(itemOf(l.stock_item_id)?.unit) }, ...(itemOf(l.stock_item_id)?.units ?? []).map(u => ({ value: u.id as Cell, label: unitLabel(u.name) }))],
      get: l => l.unit_id, text: l => unitName(l), set: (l, v) => { l.unit_id = Number(v) || 0 } },
    { key: 'have', label: t('kc.gd.col.have'), kind: 'show', width: '72px', right: true, test: 'grid-have', get: l => inUnit(haveOf(itemOf(l.stock_item_id)?.level), l) },
    { key: 'qty', label: t('kc.gd.col.waste'), kind: 'num', calc: true, stop: true, width: '90px', right: true, test: 'grid-qty',
      get: l => l.qty, set: (l, v) => { l.qty = str(v) }, mark: l => l.stock_item_id && !(toMilli(l.qty) > 0) ? 'warn' : '' },
  ]
  if (batches.value) list.push({ key: 'batch', label: t('kc.gd.col.batch'), kind: 'show', width: '100px', test: 'grid-batch', get: l => l.expires_on ?? '' })
  if (preview.value?.total != null || props.overview?.can_cost) {
    list.push({ key: 'cost', label: t('kc.gd.col.cost'), kind: 'show', width: '100px', right: true, test: 'grid-cost',
      get: (_l, i) => rowCost.value.has(i) ? money(rowCost.value.get(i)!, props.cur) : '' })
  }
  return list
})
const foot = computed<Record<string, string>>(() => ({
  item: t('kc.gd.lines', { n: f.lines.filter(l => l.stock_item_id && toMilli(l.qty) > 0).length }),
  ...(preview.value?.total != null ? { cost: money(preview.value.total, props.cur) } : {}),
}))
function addRow() { if (f.lines.length < MAX) f.lines.push(blank()) }
function dropRow(i: number) { f.lines.splice(i, 1); if (!f.lines.length) f.lines.push(blank()) }
// what to look at before writing it off
const watchList = computed<Watch[]>(() => {
  const out: Watch[] = []
  if (mode.value === 'stock') {
    const seen = new Set<string>()
    f.lines.forEach((l, i) => {
      if (!l.stock_item_id) return
      const it = itemOf(l.stock_item_id)
      const name = it?.name ?? ''
      if (!(toMilli(l.qty) > 0)) { if (!l.tpl) out.push({ i, col: 'qty', kind: 'warn', text: t('kc.gd.w.noqty', { row: i + 1, name }) }) }
      else if (it?.level && toMilli(l.qty) * factorOf(l) / MILLI > haveOf(it.level)) out.push({ i, col: 'qty', kind: 'warn', text: t('kc.gd.w.more', { row: i + 1, name }) })
      const k = `${l.stock_item_id}:${l.unit_id}:${l.batch_id ?? 0}`
      if (seen.has(k)) out.push({ i, col: 'item', kind: 'warn', text: t('kc.gd.w.twice', { row: i + 1, name }) })
      seen.add(k)
    })
  }
  if (blankN.value) out.push({ i: -1, col: '', kind: 'info', text: t('kc.tp.blank_n', { n: blankN.value }) })
  if (!f.reason_id) out.push({ i: -1, col: '', kind: 'bad', text: t('kc.gd.w.reason') })
  else if (reason.value?.photo && !photos.value.length) out.push({ i: -1, col: '', kind: 'bad', text: t('kc.gd.w.photo') })
  if (preview.value?.wait) out.push({ i: -1, col: '', kind: 'warn', text: t('kc.gd.w.wait') })
  return out
})
function goto(i: number, c: string) { if (i >= 0) sheetRef.value?.focusAt(i, c) }
const itemMeta = (it: StockItem) => [unitLabel(it.unit), it.level ? t('kc.gd.r.have') + ' ' + qtyNum(haveOf(it.level)) + ' ' + unitLabel(it.unit) : ''].filter(Boolean).join(' · ')
interface Kept { reason_id: number; note: string; lines: Line[] }
const tools = useGridTools<Line, Kept>({
  base: props.base, lines: () => f.lines, blank, max: MAX, items: () => props.items, row, sheet: sheetRef,
  put: (l, id, unit) => { l.stock_item_id = id; pickItem(l); l.unit_id = unit ?? 0 },
  // the row's buying is not shown here
  page: () => false, reload: () => emit('reload'), error,
  draft: {
    kind: 'waste', ref: () => 0, on: () => page.value && mode.value === 'stock' && !props.prefill, own: () => mode.value === 'stock' && !props.prefill && !props.work, idem: () => keys.stock, reidem: k => { keys.stock = k; sentAs.stock = '' },
    snap: () => ({ reason_id: f.reason_id, note: f.note, lines: f.lines }),
    restore: d => { f.reason_id = d.reason_id; f.note = d.note; f.lines = d.lines.slice(0, MAX).map(l => ({ ...blank(), ...l })) },
    fits: d => !!d.lines?.some(l => l.stock_item_id),
    worth: () => f.lines.some(l => l.stock_item_id && l.qty),
  },
})
const { picking, onPick, pickedIn, pasting, onPaste, pasteIn, creating, onCreate, created, copied, copyOut, rowLine, kept, takeDraft, dropDraft } = tools
const rowItem = computed(() => mode.value === 'stock' && rowLine.value?.stock_item_id ? itemOf(rowLine.value.stock_item_id) ?? null : null)
</script>

<template>
  <!-- the back office on a computer: a page with a grid (§14.6) -->
  <StockPage v-if="page" test="waste-form" :signs="[t('kc.gd.sign.waste'), t('kc.gd.sign.check')]" prefix="waste" :title="t('kc.ws.new')" :send="sendText" :busy="busy || shooting" :error="error"
    :kept-at="kept?.at" :drafts="!prefill" :watch="watchList" :row="row" :item="rowItem"
    :unit="rowLine && rowItem ? { name: unitName(rowLine), factor: factorOf(rowLine) } : null" :cur="cur"
    @close="emit('close')" @cards="switchTo(false)" @send="save" @draft-on="takeDraft" @draft-drop="dropDraft" @goto="goto">
    <template #fields>
      <div class="field wide2"><span>{{ t('kc.ws.reason') }}</span>
        <div class="chips">
          <button v-for="r in reasons" :key="r.id" type="button" class="chip" :class="{ on: f.reason_id === r.id }" :data-reason="r.code || r.name"
            @click="f.reason_id = r.id">{{ reasonName(r) }}<span v-if="r.photo" aria-hidden="true"> 📷</span></button>
        </div></div>
      <label class="field wide2"><span>{{ t('kc.ws.note') }}</span>
        <input v-model="f.note" maxlength="200" :placeholder="t('kc.ws.note_ph')" data-testid="waste-note" /></label>
      <div class="field wide2"><span>{{ t('kc.ws.photo') }} <small class="muted">{{ reason?.photo ? t('kc.ws.photo_must') : mustPhoto ? t('kc.ws.photo_may', { names: mustPhoto }) : '' }}</small></span>
        <div class="photos">
          <img v-for="p in photos" :key="p.id" :src="p.url" alt="" class="ph" data-testid="waste-photo" />
          <label v-if="photos.length < 3" class="ph add" :class="{ busy: shooting }" :aria-label="t('kc.ws.photo_add')">
            <input type="file" accept="image/*" capture="environment" data-testid="waste-photo-input" @change="addPhoto" />📷</label>
        </div></div>
    </template>
    <template #title>
      <div class="seg light mode" role="tablist">
        <button type="button" :class="{ on: mode === 'stock' }" data-mode="stock" @click="mode = 'stock'">{{ t('kc.ws.mode.stock') }}</button>
        <button type="button" :class="{ on: mode === 'item' }" data-mode="item" @click="mode = 'item'">{{ t('kc.ws.mode.item') }}</button>
      </div>
    </template>
    <div v-if="quickOn" class="qstrip" data-testid="waste-quick">
      <small class="muted">{{ t('kc.wq.title') }}</small>
      <button v-for="c in cells" :key="(c.stock_item_id ? 's' : 'i') + (c.stock_item_id ?? c.item_id)" type="button" class="chip" :class="{ on: cellOn(c) }"
        :data-cell="c.name" :data-pinned="c.pinned ? '1' : null" data-testid="waste-cell" @click="pickCell(c)">{{ c.pinned ? '📌 ' : '' }}{{ c.name }}</button>
    </div>
    <template v-if="mode === 'stock'">
      <TplBar v-if="bar" :base="base" kind="waste" :start="tpl" @use="useFill" @skip="bar = false" />
      <div v-if="notice" class="banner ok small" data-testid="waste-notice">{{ notice }}</div>
      <StockGrid ref="sheetRef" kind="waste" :cols="cols" :rows="f.lines" :items="items" :meta="itemMeta" :foot="foot"
        :can-add="f.lines.length < MAX" :can-new="canNew && !!overview" test="waste-grid" @add="addRow" @remove="dropRow" @submit="save" @focus="i => row = i"
        @pick="onPick" @create="onCreate" @paste="onPaste" />
      <div class="rp-sum">
        <span class="tools">
          <button v-if="f.lines.length < MAX" type="button" class="btn small" data-testid="waste-add" @click="addRow">＋ {{ t('kc.rc.add_line') }}</button>
          <button type="button" class="btn small" data-testid="grid-pick" @click="onPick">{{ t('kc.gm.pick_btn') }}</button>
          <button type="button" class="btn small" data-testid="grid-copy" @click="copyOut">{{ t('kc.gm.copy') }}</button>
          <small v-if="copied" class="muted" data-testid="grid-copied">{{ copied }}</small>
          <button v-if="pinner && rowItem" type="button" class="btn small" data-testid="waste-pin" @click="togglePin({ stock_item_id: rowItem.id }, rowItem.name)">
            {{ isPinned({ stock_item_id: rowItem.id }) ? t('kc.wq.unpin') + ' ' + rowItem.name : '📌 ' + t('kc.wq.pin') + ' · ' + rowItem.name }}</button>
          <small v-if="pinNote" class="muted" data-testid="waste-pin-note">{{ pinNote }}</small>
          <small class="muted">{{ t('kc.gd.max', { n: MAX }) }}</small></span>
        <label v-if="tplDiffers" class="row keep small" data-testid="tpl-keep"><input v-model="keepTpl" type="checkbox" />
          {{ t('kc.tp.keep', { name: used!.tpl!.name }) }}</label>
      </div>
      <p v-if="preview && takes && preview.lines.length !== body.lines?.length" class="small muted" data-testid="waste-takes">{{ t('kc.ws.takes', { list: takes }) }}</p>
    </template>
    <div v-else class="pbox rp-keep" :class="{ chosen: !!f.item_id }">
      <div class="row prow">
        <select v-model="f.item_id" class="grow" data-testid="waste-product" @change="pickProduct">
          <option :value="0" disabled>{{ t('kc.ws.pick_item') }}</option>
          <option v-for="p in products" :key="p.id" :value="p.id">{{ p.name }}</option></select>
        <label class="portions"><input v-model="f.portions" type="number" min="1" max="999" inputmode="numeric" :aria-label="t('kc.ws.portions')" data-testid="waste-portions" />
          <span class="muted small">{{ t('kc.ws.portions') }}</span></label>
      </div>
      <p v-if="!products.length" class="small muted">{{ t('kc.ws.no_products') }}</p>
      <button v-if="pinner && f.item_id" type="button" class="btn small link pinp" data-testid="waste-pin"
        @click="togglePin({ item_id: f.item_id }, product?.name ?? '')">{{ isPinned({ item_id: f.item_id }) ? t('kc.wq.unpin') : '📌 ' + t('kc.wq.pin') }}</button>
      <div v-for="g in groups" :key="g.template" class="grp">
        <span class="small muted">{{ g.name }}</span>
        <span class="chips">
          <button v-for="c in g.choices" :key="c.id" type="button" class="chip" :class="{ on: f.choices.includes(c.id) }" :data-choice="c.name"
            @click="toggle(g, c.id)">{{ c.name }}</button></span>
      </div>
      <p v-if="preview && takes" class="small muted" data-testid="waste-takes">{{ t('kc.ws.takes', { list: takes }) }}</p>
    </div>
    <template #side-top>
      <section v-if="preview" class="card cost" :class="{ wait: preview.wait }" data-testid="waste-cost">
        <div v-if="preview.total != null" class="row between"><b>{{ t('kc.ws.cost') }}</b><b data-testid="waste-total">{{ money(preview.total, cur) }}</b></div>
        <p v-if="preview.wait" class="small">{{ t('kc.ws.wait') }}</p>
        <p v-else-if="preview.limit != null" class="small muted">{{ preview.limit ? t('kc.ws.limit', { amount: money(preview.limit, cur) }) : t('kc.ws.limit_off') }}</p>
      </section>
    </template>
    <template #after>
      <StockPick v-if="picking" :items="items" :categories="overview?.categories ?? []" @close="picking = false" @add="pickedIn" />
      <StockPaste v-if="pasting" :lines="pasting.lines" :labels="pasting.labels" :items="items" :prices="false" @close="pasting = null" @add="pasteIn" />
      <StockItemForm v-if="creating && overview" :item="null" :overview="overview" :base="base" :name="creating.name" @close="creating = null" @saved="created" />
    </template>
  </StockPage>
  <div v-else class="sheet-mask" @click.self="close">
    <form ref="formRef" class="sheet center wform" data-testid="waste-form" @submit.prevent="save">
      <div class="sheet-head row between"><h2>{{ t('kc.ws.new') }}</h2>
        <button v-if="wide && !work" type="button" class="btn small" data-testid="waste-mode-grid" @click="switchTo(true)">{{ t('kc.gd.table') }}</button></div>
      <!-- written, on the workbench (§8, Q8) -->
      <div v-if="doneNow" class="sheet-body stack" data-testid="waste-done">
        <div v-if="error" class="banner bad" data-testid="waste-error">{{ error }}</div>
        <div class="done" :class="'w-' + doneNow.status" data-testid="waste-done-head" :data-doc="doneNow.no" :data-status="doneNow.status">
          <b>{{ doneNow.status === 'voided' ? t('kc.ws.undone', { no: doneNow.no }) : doneNow.status === 'waiting' ? t('kc.wq.done_wait', { no: doneNow.no })
            : '✓ ' + t('kc.wq.done', { no: doneNow.no }) }}</b>
          <span>{{ wasteWhat(doneNow) }} · {{ reasonName(doneNow.reason) }}</span>
        </div>
        <div v-if="selfLeft(doneNow)" class="undo-bar row between" data-testid="waste-undo-bar">
          <span>↶ {{ t('kc.wq.undo_bar') }}</span>
          <button type="button" class="btn small" :disabled="busy" data-testid="waste-undo" @click="act(doneNow, 'undo')">{{ t('kc.wq.undo_left', { left: selfLeft(doneNow) }) }}</button>
        </div>
        <b class="small muted">{{ t('kc.wq.mine') }}</b>
        <div v-for="w in mine" :key="w.id" class="mine row between" data-testid="waste-mine" :data-doc="w.no" :data-status="w.status">
          <span>{{ wasteWhat(w) }} · {{ reasonName(w.reason) }}<span v-if="w.photos.length" aria-hidden="true"> 📷</span></span>
          <span class="row btns">
            <span v-if="w.status !== 'posted'" class="pill" :class="'w-' + w.status">{{ t('kc.ws.st.' + w.status) }}</span>
            <button v-if="w.status === 'waiting' && w.mine" type="button" class="btn small link" data-act="drop" :disabled="busy" @click="act(w, 'drop')">{{ t('kc.ws.drop') }}</button>
            <button v-else-if="canUndo(w) && w.id !== doneNow.id" type="button" class="btn small link" data-act="undo" :disabled="busy" @click="act(w, 'undo')">
              {{ selfLeft(w) ? t('kc.wq.undo_left', { left: selfLeft(w) }) : t('kc.ws.undo') }}</button>
            <small class="muted">{{ hhmm(w.created_at) }}</small></span>
        </div>
        <p v-if="!manager" class="banner info small" data-testid="waste-late">{{ t('kc.wq.late') }}</p>
        <template v-if="expiringLeft.length">
          <b class="small muted">{{ t('kc.wq.expiring') }}</b>
          <div v-for="b in expiringLeft" :key="b.id" class="mine row between" data-testid="waste-expiring" :data-stock="b.name" :data-batch="b.id">
            <span>{{ b.name }} {{ qtyText(b.left, b.unit) }} · {{ b.expires_on }}
              <span v-if="b.waiting" class="small muted" data-testid="waste-batch-waiting"> · {{ batchFree(b) > 0 ? t('kc.ex.waiting', { qty: qtyText(b.waiting, b.unit) }) : t('kc.ex.waiting_all') }}</span></span>
            <button v-if="batchFree(b) > 0" type="button" class="btn small" :class="{ primary: b.days < 0 }" data-act="write-off" @click="again(writeOff([b]))">{{ t('kc.ex.write_off') }}</button>
          </div>
        </template>
      </div>
      <div v-else class="sheet-body stack">
        <div v-if="error" class="banner bad" data-testid="waste-error">{{ error }}</div>
        <section v-if="quickOn" class="wquick" data-testid="waste-quick">
          <div><b>{{ t('kc.wq.title') }}</b> <small class="muted">{{ t('kc.wq.hint') }}</small></div>
          <div class="cells">
            <button v-for="c in cells" :key="(c.stock_item_id ? 's' : 'i') + (c.stock_item_id ?? c.item_id)" type="button" class="cell" :class="{ on: cellOn(c) }"
              :data-cell="c.name" :data-pinned="c.pinned ? '1' : null" data-testid="waste-cell" @click="pickCell(c)">
              <span v-if="c.pinned" class="pin" aria-hidden="true">📌</span>
              <b>{{ c.name }}</b><small class="muted">{{ c.item_id ? t('kc.wq.item') : t('kc.wq.stock') }}</small></button>
            <button type="button" class="cell" data-testid="waste-cell-other" @click="pickOther">
              <b>🔍 {{ t('kc.wq.other') }}</b><small class="muted">{{ t('kc.wq.other_sub') }}</small></button>
          </div>
        </section>
        <div v-if="activeLine && activeLine.stock_item_id && !pre && !used" class="qcard" data-testid="waste-amounts" :data-stock="itemOf(activeLine.stock_item_id)?.name">
          <div class="row between">
            <span class="qname"><b>{{ itemOf(activeLine.stock_item_id)?.name }}</b>
              <small v-if="itemOf(activeLine.stock_item_id)?.level" class="muted">{{ t('kc.wq.have', { qty: qtyText(haveOf(itemOf(activeLine.stock_item_id)!.level!), itemOf(activeLine.stock_item_id)!.unit) }) }}</small></span>
            <button v-if="pinner" type="button" class="btn small link" data-testid="waste-pin"
              @click="togglePin({ stock_item_id: activeLine.stock_item_id }, itemOf(activeLine.stock_item_id)?.name ?? '')">
              {{ isPinned({ stock_item_id: activeLine.stock_item_id }) ? t('kc.wq.unpin') : '📌 ' + t('kc.wq.pin') }}</button>
          </div>
          <div class="chips">
            <button v-for="a in activeCell?.amounts ?? []" :key="(a.unit_id ?? 0) + ':' + a.unit_qty" type="button" class="chip big" :class="{ on: amtOn(activeLine, a) }"
              :data-amount="qtyText(a.unit_qty, a.unit_name)" data-testid="waste-amount" @click="pickAmount(activeLine, a)">{{ qtyText(a.unit_qty, a.unit_name) }}</button>
            <button type="button" class="chip big" data-testid="waste-amount-other" @click="otherAmount">{{ t('kc.wq.amt_other') }}</button>
          </div>
          <small v-if="activeCell?.amounts.length" class="muted">{{ t('kc.wq.amt_hint', { name: itemOf(activeLine.stock_item_id)?.name ?? '' }) }}</small>
        </div>
        <small v-if="pinNote" class="muted" data-testid="waste-pin-note">{{ pinNote }}</small>
        <div class="seg light mode" role="tablist">
          <button type="button" :class="{ on: mode === 'stock' }" data-mode="stock" @click="mode = 'stock'">{{ t('kc.ws.mode.stock') }}</button>
          <button type="button" :class="{ on: mode === 'item' }" data-mode="item" @click="mode = 'item'">{{ t('kc.ws.mode.item') }}</button>
        </div>

        <template v-if="mode === 'stock'">
          <TplBar v-if="bar" :base="base" kind="waste" :start="tpl" @use="useFill" @skip="bar = false" />
          <div v-if="notice" class="banner ok small" data-testid="waste-notice">{{ notice }}</div>
          <div v-for="(l, i) in f.lines" :key="i" class="wline" data-testid="waste-line">
            <select v-model="l.stock_item_id" class="it" data-testid="waste-item" @change="pickItem(l); active = i">
              <option :value="0" disabled>{{ t('kc.it.pick') }}</option>
              <option v-for="x in items" :key="x.id" :value="x.id">{{ x.name }}</option></select>
            <input v-model="l.qty" type="number" min="0" step="any" inputmode="decimal" :placeholder="t('kc.rc.qty')" :aria-label="t('kc.rc.qty')" data-testid="waste-qty" />
            <select v-model="l.unit_id" :aria-label="t('kc.rc.unit')" data-testid="waste-unit">
              <option :value="0">{{ unitLabel(itemOf(l.stock_item_id)?.unit) }}</option>
              <option v-for="u in itemOf(l.stock_item_id)?.units ?? []" :key="u.id" :value="u.id">{{ unitLabel(u.name) }}</option></select>
            <button v-if="f.lines.length > 1" type="button" class="btn small danger" :aria-label="t('delete')" @click="f.lines.splice(i, 1)">×</button>
            <small v-if="l.expires_on" class="muted batch" data-testid="waste-batch">{{ t('kc.ex.expires') }} {{ l.expires_on }}</small>
          </div>
          <button v-if="f.lines.length < 20" type="button" class="btn small add" data-testid="waste-add" @click="f.lines.push(blank())">＋ {{ t('kc.rc.add_line') }}</button>
          <small v-if="blankN" class="muted" data-testid="tpl-blank">{{ t('kc.tp.blank_n', { n: blankN }) }}</small>
          <label v-if="tplDiffers" class="row keep small" data-testid="tpl-keep"><input v-model="keepTpl" type="checkbox" />
            {{ t('kc.tp.keep', { name: used!.tpl!.name }) }}</label>
          <p v-if="preview && takes && preview.lines.length !== body.lines?.length" class="small muted">{{ t('kc.ws.takes', { list: takes }) }}</p>
        </template>

        <div v-else class="pbox" :class="{ chosen: !!f.item_id }">
          <div class="row prow">
            <select v-model="f.item_id" class="grow" data-testid="waste-product" @change="pickProduct">
              <option :value="0" disabled>{{ t('kc.ws.pick_item') }}</option>
              <option v-for="p in products" :key="p.id" :value="p.id">{{ p.name }}</option></select>
            <label class="portions"><input v-model="f.portions" type="number" min="1" max="999" inputmode="numeric" :aria-label="t('kc.ws.portions')" data-testid="waste-portions" />
              <span class="muted small">{{ t('kc.ws.portions') }}</span></label>
          </div>
          <p v-if="!products.length" class="small muted">{{ t('kc.ws.no_products') }}</p>
          <button v-if="pinner && f.item_id" type="button" class="btn small link pinp" data-testid="waste-pin"
            @click="togglePin({ item_id: f.item_id }, product?.name ?? '')">{{ isPinned({ item_id: f.item_id }) ? t('kc.wq.unpin') : '📌 ' + t('kc.wq.pin') }}</button>
          <div v-for="g in groups" :key="g.template" class="grp">
            <span class="small muted">{{ g.name }}</span>
            <span class="chips">
              <button v-for="c in g.choices" :key="c.id" type="button" class="chip" :class="{ on: f.choices.includes(c.id) }" :data-choice="c.name"
                @click="toggle(g, c.id)">{{ c.name }}</button></span>
          </div>
          <p v-if="preview && takes" class="small muted" data-testid="waste-takes">{{ t('kc.ws.takes', { list: takes }) }}</p>
        </div>

        <div class="field"><span>{{ t('kc.ws.reason') }}</span>
          <div class="chips rbig">
            <button v-for="r in reasons" :key="r.id" type="button" class="chip" :class="{ on: f.reason_id === r.id }" :data-reason="r.code || r.name"
              @click="f.reason_id = r.id">{{ reasonName(r) }}<span v-if="r.photo" aria-hidden="true"> 📷</span></button>
          </div></div>

        <div class="field"><span>{{ t('kc.ws.photo') }} <small class="muted">{{ reason?.photo ? t('kc.ws.photo_must') : mustPhoto ? t('kc.ws.photo_may', { names: mustPhoto }) : '' }}</small></span>
          <div class="photos">
            <img v-for="p in photos" :key="p.id" :src="p.url" alt="" class="ph" data-testid="waste-photo" />
            <label v-if="photos.length < 3" class="ph add" :class="{ busy: shooting }" :aria-label="t('kc.ws.photo_add')">
              <input type="file" accept="image/*" capture="environment" data-testid="waste-photo-input" @change="addPhoto" />📷</label>
          </div></div>

        <label class="field"><span>{{ t('kc.ws.note') }}</span>
          <textarea v-model="f.note" rows="2" maxlength="200" :placeholder="t('kc.ws.note_ph')" data-testid="waste-note"></textarea></label>

        <div v-if="preview" class="cost" :class="{ wait: preview.wait }" data-testid="waste-cost">
          <div v-if="preview.total != null" class="row between"><b>{{ t('kc.ws.cost') }}</b><b data-testid="waste-total">{{ money(preview.total, cur) }}</b></div>
          <p v-if="preview.wait" class="small">{{ t('kc.ws.wait') }}</p>
          <p v-else-if="preview.limit != null" class="small muted">{{ preview.limit ? t('kc.ws.limit', { amount: money(preview.limit, cur) }) : t('kc.ws.limit_off') }}</p>
          <p v-else-if="work" class="small muted">{{ t('kc.ws.no_cost') }}</p>
        </div>
      </div>
      <div v-if="doneNow" class="sheet-foot row">
        <button type="button" class="btn grow" data-testid="waste-again" @click="again()">{{ t('kc.wq.again') }}</button>
        <button type="button" class="btn primary grow2" data-testid="waste-done-ok" @click="close">{{ t('kc.wq.ok') }}</button>
      </div>
      <div v-else class="sheet-foot row">
        <button type="button" class="btn grow" @click="emit('close')">{{ t('cancel') }}</button>
        <button class="btn primary grow2" :disabled="busy || shooting" data-testid="waste-post" :data-none="none ? '1' : null">{{ sendText }}</button>
      </div>
    </form>
  </div>
</template>

<style scoped>
.wform { max-width: 560px; }
.stack { display: grid; gap: 12px; }
.mode { justify-self: start; }
/* the workbench's .seg hides its overflow: kept its height in a full sheet */
.stack > .mode { min-height: max-content; }
.rpage .mode { margin-inline-start: 8px; white-space: nowrap; }
.wline { display: grid; grid-template-columns: minmax(0, 1fr) 90px 80px auto; gap: 6px; align-items: center; }
.add { justify-self: start; }
.keep { gap: 6px; align-items: center; }
.batch { grid-column: 1 / -1; margin-top: -2px; }
.pbox { border: 1px solid var(--line); border-radius: 10px; padding: 10px; display: grid; gap: 8px; }
.pbox.chosen { border-color: var(--brand); }
.prow { gap: 8px; align-items: center; }
.portions { display: inline-flex; align-items: center; gap: 4px; }
.portions input { width: 64px; }
.grp { display: grid; gap: 4px; }
.chips { display: flex; flex-wrap: wrap; gap: 6px; }
.chip { border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 5px 12px; font: inherit; cursor: pointer; }
.chip.on { border-color: var(--brand); color: var(--brand); background: #fdf0ec; }
.photos { display: flex; gap: 8px; flex-wrap: wrap; }
.ph { width: 72px; height: 72px; border-radius: 10px; object-fit: cover; border: 1px solid var(--line); }
.ph.add { display: grid; place-items: center; border-style: dashed; cursor: pointer; color: var(--muted); font-size: 20px; }
.ph.add input { display: none; }
.ph.add.busy { opacity: .5; }
.cost { background: #fdf8f1; border-radius: 10px; padding: 10px 12px; display: grid; gap: 4px; }
.cost.wait { background: #fff4e0; }
.cost p { margin: 0; }
.grow2 { flex: 2; }
/* 常报的 (§8) */
.wquick { display: grid; gap: 8px; }
.cells { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px; }
.cell { position: relative; display: grid; gap: 2px; justify-items: center; align-content: center; min-height: 64px; padding: 8px 4px;
  border: 1px solid var(--line); border-radius: 12px; background: #fff; font: inherit; color: var(--ink, #222); cursor: pointer; text-align: center; }
.cell b { font-weight: 600; font-size: 14px; line-height: 1.25; word-break: break-word; }
.cell small { font-size: 12px; }
.cell.on { border-color: var(--brand); background: #fdf0ec; color: var(--brand); }
.cell .pin { position: absolute; top: 4px; inset-inline-end: 6px; font-size: 11px; }
.qname { display: inline-flex; gap: 6px; align-items: baseline; flex-wrap: wrap; }
.qcard { border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; display: grid; gap: 8px; background: #fff; }
.chip.big { padding: 8px 16px; font-size: 15px; border-radius: 10px; }
.chips.rbig { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px; }
.chips.rbig .chip { border-radius: 10px; padding: 10px 4px; text-align: center; }
.chips.rbig .chip.on { background: var(--brand); color: #fff; }
.qstrip { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; margin-bottom: 8px; }
.pinp { justify-self: start; }
/* written (§8) */
.done { display: grid; gap: 4px; border: 1px solid #9bd8b4; background: #eefaf3; color: #17663a; border-radius: 12px; padding: 12px 14px; }
.done b { font-size: 17px; }
.done.w-waiting { border-color: #f0c987; background: #fff7e8; color: #8a5a00; }
.done.w-voided { border-color: var(--line); background: #f6f6f6; color: var(--muted); }
.undo-bar { background: #2b211c; color: #fff; border-radius: 12px; padding: 10px 12px; gap: 8px; align-items: center; }
.undo-bar .btn { background: transparent; color: #fff; border-color: #fff8; white-space: nowrap; }
.mine { border: 1px solid var(--line); border-radius: 10px; padding: 8px 10px; gap: 8px; align-items: center; background: #fff; }
.btns { gap: 6px; align-items: center; flex-wrap: wrap; justify-content: flex-end; }
.pill.w-waiting { background: #fff1dc; color: #a35f00; }
.pill.w-voided { background: #eee; color: var(--muted); }
.pill.w-rejected { background: #fde8e8; color: #b3261e; }
@media (max-width: 640px) {
  .wline { grid-template-columns: 1fr 1fr auto; }
  .wline .it { grid-column: 1 / -1; }
}
</style>
