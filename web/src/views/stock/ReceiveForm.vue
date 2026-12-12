<script setup lang="ts">
// 收货入库 (docs/INVENTORY_DESIGN.md §9.3, made easier by
// docs/INVENTORY_FORM_DESIGN.md §5–§6). Against an order every line is
// filled in as ordered: all right is one tap; a line not right opens what is
// off (fewer came, some refused with why and a photo, something else came,
// another price); a check before taking in says what was off, what becomes
// of the rest and asks for the delivery note's photo; the owner is told.
// Without an order each field is named (qty, price per unit, amount), the
// price starts from this supplier's last one, an empty price is not taken
// in unless the goods were given for nothing, a price well above the last is
// marked; a workbench person allowed to may pay a cash supplier from the
// drawer, with a photo of the receipt. A receipt corrected (更正) is the same
// lines as they really were. The key of one form goes with every try, so a
// slow network never takes the goods in twice. On the workbench no amount of
// an order shows: a price left empty against an order is the order's. A
// photo of the delivery note can be read into the lines (§9.3, when the
// platform turned it on). A staff purchase (一并入库, §9.7) has no supplier.
// On a computer in the back office the same receipt is a whole page with a
// grid (docs/INVENTORY_FORM_DESIGN.md §14): a head, one line a row, the
// totals, what to look at on the right, sent with Ctrl+Enter; the cards are
// a tap away and the choice is kept.
import { computed, onMounted, reactive, ref, watch as follow } from 'vue'
import { ApiError, get, newKey, post } from '../../api'
import { money, t, toMinor } from '../../i18n'
import { finePrice, MILLI, qtyNum, scanned, stockError, toMilli, type StockDoc, type StockItem, type StockOverview } from '../../stock'
import { leftOf, PAY_WAYS, supplierName, type PayWay, type StaffPurchase, type Supplier } from '../../stockBuy'
import { dearer, reasonText, REJECT_CODES, unitPrice, type LastPrice } from '../../stockReceive'
import StockPhotos from './StockPhotos.vue'
import StockGrid from './StockGrid.vue'
import '../../stockExpiry'
import { type InvoiceLine, type InvoiceResult } from '../../stockTools'
import { gridPrefer, setGridPrefer, useWide, type Cell, type GridCol } from '../../grid'
import { parsePaste } from '../../gridPaste'
import { clearDraft, loadDraft, saveDraft, type ItemBuying } from '../../stockGridMore'
import StockPick, { type Picked } from './StockPick.vue'
import StockPaste, { type PasteRow } from './StockPaste.vue'
import StockItemForm from './StockItemForm.vue'

// canNew: a new stock item may be made from the grid (inventory.manage)
const props = defineProps<{ overview: StockOverview; base: string; cur: string; work?: boolean; order?: StockDoc | null; fix?: StockDoc | null; canNew?: boolean }>()
// reload: the overview again (a stock item made from the grid)
const emit = defineEmits<{ close: []; done: [StockDoc]; reload: [] }>()

interface Line {
  stock_item_id: number; unit_id: number; qty: string; price: string; amount: string; byAmount: boolean
  // against an order: its line, what was ordered, what is refused, whether it came as something else
  order_line?: number; ordered?: string; orig?: number; origUnit?: number; rejected: string; sub: boolean
  // kept by its expiry (§13): the date on the goods, or the day they were made
  expires: string; byMade: boolean
  // read off the delivery note: its name there, how its stock item was found,
  // the unit written there and whether the unit chosen is surely it
  invoice?: string; match?: string; unitText?: string; unitSure?: boolean
  // an order line (§5): what is still to come (thousandths of its unit), how
  // much came; at the delivery note's price, not the order's; the order had none
  left?: number; came: string; priced: boolean; noPrice?: boolean; orderPrice: string
  // a correction of an order line: how much came short
  short: string
  // why some was refused and its photos
  reason: string; rphotos: number[]
  // given for nothing (送的); the price is the last one, filled in; the server found no price
  gift: boolean; auto: boolean; bad: boolean
}
const blank = (): Line => ({ stock_item_id: 0, unit_id: 0, qty: '', price: '', amount: '', byAmount: false, rejected: '', sub: false,
  expires: '', byMade: false, came: '', priced: false, orderPrice: '', short: '', reason: '', rphotos: [], gift: false, auto: false, bad: false })
// supplier_id −1: a staff purchase (request_id)
const f = reactive({ supplier: '', supplier_id: 0, request_id: 0, note: '', fee: '', photos: [] as number[], lines: [] as Line[], close: false })
const pay = reactive({ on: false, way: 'cash' as PayWay, amount: '', ref: '', photos: [] as number[] })
const key = newKey()
const error = ref('')
const busy = ref(false)
const shooting = ref(false)
const items = computed(() => props.overview.items)
const itemOf = (id: number) => items.value.find(x => x.id === id)
const suppliers = ref<Supplier[]>([])
const against = computed(() => props.order ?? null)
// against an order, a new receipt: the cards, a check, what came of it
const byOrder = computed(() => !!props.order && !props.fix)
const step = ref<'edit' | 'check' | 'done'>('edit')
const priceText = (p: number | undefined | null) => p == null ? '' : String(p / 100)

function fill() {
  const o = props.order
  const x = props.fix
  if (o) {
    f.supplier_id = o.supplier_id ?? 0
    f.lines = o.lines.filter(l => leftOf(l) > 0).map(l => ({
      ...blank(), stock_item_id: l.stock_item_id, unit_id: l.unit_id ?? 0, qty: qtyNum(leftOf(l)), order_line: l.id, orig: l.stock_item_id, origUnit: l.unit_id ?? 0,
      ordered: `${qtyNum(l.unit_qty)} ${l.unit_name}`, price: priceText(l.price), orderPrice: priceText(l.price),
      left: leftOf(l), came: qtyNum(leftOf(l)), noPrice: !!l.no_price,
    }))
    for (const l of f.lines) if (l.noPrice) l.price = ''
  } else if (x) {
    f.supplier_id = x.supplier_id ?? 0
    f.supplier = x.supplier_id ? '' : x.supplier_name
    f.note = x.note
    f.fee = x.fee ? String(x.fee / 100) : ''
    const inUnit = (n: number | undefined, l: { unit_qty: number; qty: number }) => n ? qtyNum(Math.round(n * l.unit_qty / (l.qty || 1))) : ''
    f.lines = x.lines.map(l => ({
      ...blank(), stock_item_id: l.stock_item_id, unit_id: l.unit_id ?? 0, qty: qtyNum(l.unit_qty), order_line: l.order_line,
      orig: l.sub_for ?? l.stock_item_id, origUnit: l.unit_id ?? 0, sub: !!l.sub_for, rejected: inUnit(l.rejected, l), short: inUnit(l.short, l),
      reason: l.reject_reason ?? '', rphotos: l.photos ?? [], gift: !!l.gift,
      price: l.gift ? '' : l.price != null ? priceText(l.price) : '', amount: !l.gift && l.price == null && l.amount != null ? String(l.amount / 100) : '',
      byAmount: !l.gift && l.price == null && l.amount != null, expires: l.expires_on ?? '', invoice: l.invoice_name || undefined,
    }))
  }
  if (!f.lines.length) f.lines.push(blank())
}
fill()
const purchases = ref<StaffPurchase[]>([])
onMounted(async () => {
  try { suppliers.value = (await get<{ suppliers: Supplier[] }>(`${props.base}/stock/suppliers`)).suppliers } catch { /* free text only */ }
  if (!props.order && !props.fix) {
    try { purchases.value = (await get<{ purchases: StaffPurchase[] }>(`${props.base}/stock/staff-purchases`)).purchases } catch { /* none */ }
  }
  if (props.order) pay.on = canPay.value && picked.value?.terms === 'cash'
  await loadPrices()
})
const picked = computed(() => suppliers.value.find(s => s.id === (f.supplier_id > 0 ? f.supplier_id : props.order?.supplier_id)))
// paid on the spot in the back office: who may pay, a supplier picked, not a
// correction; on for a supplier paid on the spot (现结)
const canPay = computed(() => !!props.overview.can_pay && !props.work && !props.fix && (f.supplier_id > 0 || !!props.order?.supplier_id))
// a workbench person paying a cash supplier from the drawer (§6, W53):
// goods without an order, all of it, up to their limit
const drawer = computed(() => !!props.work && !props.fix && !props.order && !!props.overview.pay_limit && f.supplier_id > 0 &&
  picked.value?.terms === 'cash')
const limit = computed(() => props.overview.pay_limit ?? 0)
const drawerOk = computed(() => drawer.value && total.value > 0 && total.value <= limit.value)
function supplierPicked() {
  pay.on = canPay.value && picked.value?.terms === 'cash'
  if (f.supplier_id === -1 && purchases.value.length === 1) f.request_id = purchases.value[0].id
  void loadPrices()
}
const supName = computed(() => supplierName(suppliers.value.find(s => s.id === f.supplier_id) ?? (props.order ? { name: props.order.supplier_name, market: props.order.market } : null)))

// the price a line starts from (§6): this supplier's last, else the store's
const lastPrices = ref(new Map<number, LastPrice>())
async function loadPrices() {
  const sup = f.supplier_id > 0 ? f.supplier_id : props.order?.supplier_id ?? 0
  try {
    const r = await get<{ prices: LastPrice[] }>(`${props.base}/stock/last-prices${sup > 0 ? `?supplier_id=${sup}` : ''}`)
    lastPrices.value = new Map(r.prices.map(p => [p.stock_item_id, p]))
  } catch { lastPrices.value = new Map() }
  for (const l of f.lines) startPrice(l)
}
const unitOf = (l: Line) => itemOf(l.stock_item_id)?.units.find(u => u.id === l.unit_id)
const factorOf = (l: Line) => unitOf(l)?.factor ?? MILLI
const unitName = (l: Line) => unitOf(l)?.name ?? itemOf(l.stock_item_id)?.unit ?? ''
// the last price of one of the line's unit, cents (not rounded)
function lastOf(l: Line): { per: number; own: boolean } | null {
  const p = lastPrices.value.get(l.stock_item_id)
  if (!p) return null
  const per = unitPrice(p, factorOf(l))
  return per > 0 ? { per, own: p.own } : null
}
// a line without an order (or what came instead) starts from the last price
function startPrice(l: Line) {
  if (props.fix || l.gift || l.byAmount || (l.order_line && !l.sub) || (l.price && !l.auto)) return
  const lp = lastOf(l)
  const c = lp ? Math.round(lp.per) : 0
  if (c < 1) {
    if (l.auto) { l.price = ''; l.auto = false }
    return
  }
  l.price = String(c / 100); l.auto = true
}
function pick(l: Line) {
  const it = itemOf(l.stock_item_id)
  l.unit_id = (it?.units.find(u => u.buy_default) ?? it?.units[0])?.id ?? 0
  l.bad = false
  startPrice(l)
}
function typed(l: Line) { l.byAmount = false; l.auto = false; l.bad = false }
function giftTicked(l: Line) {
  l.bad = false
  if (l.gift) { l.price = ''; l.amount = ''; l.byAmount = false; l.auto = false } else startPrice(l)
}
// how much of a line is taken in, in its unit (thousandths)
const inQty = (l: Line) => byOrder.value && l.order_line ? Math.max(0, toMilli(l.came) - toMilli(l.rejected)) : toMilli(l.qty)
function lineAmount(l: Line): number {
  if (l.gift) return 0
  if (l.byAmount) return toMinor(l.amount)
  return Math.round(inQty(l) / MILLI * toMinor(l.price))
}
const total = computed(() => f.lines.reduce((s, l) => s + (l.stock_item_id ? lineAmount(l) : 0), 0) + toMinor(f.fee))
// against an order on the workbench the prices are the order's, unseen
const showTotal = computed(() => !(props.work && against.value))
const fine = (cents: number) => finePrice(Math.round(cents * 1000), props.cur)
// the price per unit a line comes at, cents
const priceOf = (l: Line) => l.byAmount ? (inQty(l) > 0 ? toMinor(l.amount) * MILLI / inQty(l) : 0) : toMinor(l.price)
const alert = computed(() => props.overview.settings.price_alert ?? 10)
// how far above the last price, when past the store's line
function upOf(l: Line): number {
  if (l.gift || !l.stock_item_id) return 0
  const lp = lastOf(l)
  const up = lp ? dearer(priceOf(l), lp.per) : 0
  return alert.value > 0 && up >= alert.value ? up : 0
}
const noPrice = (l: Line) => !l.gift && inQty(l) > 0 && lineAmount(l) <= 0 && !(byOrder.value && l.order_line && !l.sub && !l.priced && !l.noPrice)
function hint(l: Line): { text: string; warn: boolean } | null {
  if (!l.stock_item_id || l.gift || (l.order_line && !l.sub)) return null
  const lp = lastOf(l)
  const up = upOf(l)
  if (lp && up) return { text: t('kc.rv.up', { price: fine(lp.per), pct: up }), warn: true }
  if (lp && l.auto) return { text: t(lp.own ? 'kc.rv.last_same' : 'kc.rv.last_store', { price: fine(lp.per) }), warn: false }
  if (lp) return { text: t('kc.rc.last', { price: fine(lp.per) }), warn: false }
  if (!l.price && !l.amount) return { text: t('kc.rv.no_last'), warn: l.bad }
  return null
}

// an order line (§5): how many came short, how many to come, whether it is off
const shortOf = (l: Line) => !l.order_line || l.sub ? 0 : byOrder.value ? Math.max(0, (l.left ?? 0) - toMilli(l.came)) : toMilli(l.short)
const stillToCome = (l: Line) => l.sub ? 0 : shortOf(l) + toMilli(l.rejected)
const isOff = (l: Line) => !!l.order_line && (shortOf(l) > 0 || toMilli(l.rejected) > 0 || l.sub || l.priced)
const offLines = computed(() => f.lines.filter(l => byOrder.value && isOff(l)))
const okLines = computed(() => f.lines.filter(l => byOrder.value && l.order_line && !isOff(l)))
const anyLeft = computed(() => f.lines.some(l => stillToCome(l) > 0))
const subName = (l: Line) => l.sub && l.orig && l.orig !== l.stock_item_id ? itemOf(l.orig)?.name ?? '' : ''
const origName = (l: Line) => itemOf(l.orig ?? l.stock_item_id)?.name ?? ''
const n = (milli: number, l: Line) => `${qtyNum(milli)} ${unitName(l)}`
// the pills of a line not right
function offPills(l: Line): { text: string; kind: string; id: string }[] {
  const out: { text: string; kind: string; id: string }[] = []
  if (shortOf(l) > 0) out.push({ text: t('kc.rv.short', { n: qtyNum(shortOf(l)) }), kind: 'warn', id: 'receive-short' })
  if (toMilli(l.rejected) > 0) {
    const why = l.reason ? ' · ' + reasonText(l.reason) : ''
    out.push({ text: t('kc.rv.rejected', { n: qtyNum(toMilli(l.rejected)) }) + why + (l.rphotos.length ? ' 📷' : ''), kind: 'bad', id: 'receive-rej-pill' })
  }
  if (l.sub) out.push({ text: t('kc.rv.sub_to', { name: itemOf(l.stock_item_id)?.name ?? '' }), kind: 'info', id: 'receive-sub-pill' })
  if (l.priced && !l.sub) out.push({ text: t('kc.rv.price_to', { price: money(toMinor(l.price), props.cur) }), kind: 'info', id: 'receive-price-pill' })
  return out
}
function leftWhy(l: Line): string {
  const parts: string[] = []
  if (shortOf(l) > 0) parts.push(t('kc.rv.short', { n: qtyNum(shortOf(l)) }))
  if (toMilli(l.rejected) > 0) parts.push(t('kc.rv.rejected', { n: qtyNum(toMilli(l.rejected)) }))
  return parts.length > 1 ? t('kc.rv.left_why', { n: qtyNum(stillToCome(l)), parts: parts.join(' + ') }) : ''
}

// "不对": what is off of one order line, edited apart and put back on 好了
const reasons = computed(() => props.overview.settings.reject_reasons?.length ? props.overview.settings.reject_reasons : REJECT_CODES)
interface Off {
  i: number; short: boolean; came: string; reject: boolean; rejected: string; reason: string; rphotos: number[]
  sub: boolean; item: number; unit: number; priced: boolean; price: string; error: string
}
const off = ref<Off | null>(null)
const offLine = computed(() => off.value ? f.lines[off.value.i] : null)
function openOff(i: number) {
  const l = f.lines[i]
  off.value = { i, short: !l.sub && toMilli(l.came) < (l.left ?? 0), came: l.came, reject: toMilli(l.rejected) > 0, rejected: l.rejected || '1',
    reason: l.reason || reasons.value[0], rphotos: [...l.rphotos], sub: l.sub, item: l.sub ? l.stock_item_id : 0, unit: l.sub ? l.unit_id : 0,
    priced: l.priced || l.sub, price: l.priced || l.sub || l.noPrice ? l.price : l.orderPrice, error: '' }
}
const num = (v: string) => Number(v || 0)
function bump(field: 'came' | 'rejected', by: number) {
  const o = off.value
  if (!o) return
  o[field] = String(Math.max(0, Math.round((num(o[field]) + by) * 1000) / 1000))
}
function shortTicked() {
  const o = off.value
  const l = offLine.value
  if (!o || !l) return
  if (o.short && toMilli(o.came) >= (l.left ?? 0)) o.came = qtyNum(Math.max(0, (l.left ?? 0) - MILLI))
  if (!o.short) o.came = qtyNum(l.left ?? 0)
}
function subTicked() {
  const o = off.value
  if (!o) return
  if (o.sub) { o.short = false; o.priced = true; o.price = '' } else { o.item = 0; o.came = qtyNum(offLine.value?.left ?? 0) }
}
function subPicked() {
  const o = off.value
  if (!o) return
  const it = itemOf(o.item)
  o.unit = (it?.units.find(u => u.buy_default) ?? it?.units[0])?.id ?? 0
  const p = lastPrices.value.get(o.item)
  const c = p ? Math.round(unitPrice(p, it?.units.find(u => u.id === o.unit)?.factor ?? MILLI)) : 0
  if (c >= 1 && !o.price) o.price = String(c / 100)
}
const offUnit = computed(() => {
  const o = off.value
  const l = offLine.value
  if (!o || !l) return ''
  if (o.sub) return itemOf(o.item)?.units.find(u => u.id === o.unit)?.name ?? itemOf(o.item)?.unit ?? ''
  return unitName(l)
})
// "入库 34 盒（36 − 少送 1 − 拒收 1）。欠供应商只记 34 盒的钱。"
const offSum = computed(() => {
  const o = off.value
  const l = offLine.value
  if (!o || !l) return ''
  const came = o.short || o.sub ? toMilli(o.came) : l.left ?? 0
  const rej = o.reject ? toMilli(o.rejected) : 0
  const got = `${qtyNum(Math.max(0, came - rej))} ${offUnit.value}`
  const parts = [o.sub ? qtyNum(came) : qtyNum(l.left ?? 0)]
  if (!o.sub && o.short && came < (l.left ?? 0)) parts.push(t('kc.rv.short', { n: qtyNum((l.left ?? 0) - came) }))
  if (rej > 0) parts.push(t('kc.rv.rejected', { n: qtyNum(rej) }))
  return t('kc.rv.sum', { n: got, calc: parts.length > 1 ? t('kc.rv.calc', { x: parts.join(' − ') }) : '' })
})
function offDone() {
  const o = off.value
  const l = offLine.value
  if (!o || !l) return
  const came = o.short || o.sub ? toMilli(o.came) : l.left ?? 0
  const rej = o.reject ? toMilli(o.rejected) : 0
  o.error = ''
  if (o.sub && (!o.item || o.item === l.orig)) { o.error = t('kc.it.pick'); return }
  if (o.reject && rej <= 0) { o.error = t('kc.rv.reject_none'); return }
  if (rej > came) { o.error = t('kc.rv.too_many'); return }
  if (o.reject && props.work && !o.rphotos.length) { o.error = t('kc.err.REJECT_PHOTO'); return }
  if ((o.priced || o.sub || l.noPrice) && came - rej > 0 && toMinor(o.price) <= 0) { o.error = t('kc.err.PRICE_REQUIRED'); return }
  l.came = qtyNum(came)
  l.rejected = rej > 0 ? qtyNum(rej) : ''
  l.reason = rej > 0 ? o.reason : ''
  l.rphotos = rej > 0 ? o.rphotos : []
  l.sub = o.sub
  if (o.sub) { l.stock_item_id = o.item; l.unit_id = o.unit } else { l.stock_item_id = l.orig ?? l.stock_item_id; l.unit_id = l.origUnit ?? 0 }
  l.priced = (o.priced || o.sub) && toMinor(o.price) > 0 && (o.sub || o.price !== l.orderPrice)
  l.price = l.priced || l.noPrice ? o.price : l.orderPrice
  l.bad = false
  off.value = null
}

// 拍送货单识别 (§9.3): goods in without an order; the last photo taken is read
const canRead = computed(() => !!props.overview.invoice_read && !props.order && !props.fix)
const reading = ref(false)
const readMsg = ref('')
const readBad = ref(false)
const noteTotal = ref<number | null>(null)
async function readNote() {
  const photo = f.photos[f.photos.length - 1]
  if (!photo || reading.value) return
  reading.value = true; readMsg.value = ''; readBad.value = false; error.value = ''
  try {
    const r = await post<InvoiceResult>(`${props.base}/stock/invoice-read`, { photo_id: photo, supplier_id: f.supplier_id || null })
    if (r.failed) { readBad.value = true; readMsg.value = t('kc.iv.f.' + r.failed); return }
    if (!r.read || r.read.kind !== 'invoice') { readBad.value = true; readMsg.value = t('kc.iv.k.' + (r.read?.kind ?? 'unreadable')); return }
    const kept = f.lines.filter(l => l.stock_item_id && (Number(l.qty) > 0 || l.price))
    f.lines = [...kept, ...r.lines.map(x => ({
      ...blank(), stock_item_id: x.stock_item_id, unit_id: x.unit_id ?? 0, qty: x.unit_qty ? qtyNum(x.unit_qty) : '', price: priceText(x.price),
      invoice: x.name, match: x.match, unitText: x.unit_text, unitSure: x.unit_sure,
    }))]
    if (!f.lines.length) f.lines.push(blank())
    const sup = f.supplier_id
    if (!f.supplier_id && r.supplier_id) f.supplier_id = r.supplier_id
    else if (!f.supplier_id && !f.supplier && r.read.supplier) f.supplier = r.read.supplier.slice(0, 60)
    if (sup !== f.supplier_id) await loadPrices()
    else for (const l of f.lines) startPrice(l)
    noteTotal.value = r.total
    readMsg.value = t('kc.iv.done', { n: r.lines.length }) + ' · ' + t('kc.iv.left', { n: r.left })
  } catch (e) { readBad.value = true; readMsg.value = stockError(e) } finally { reading.value = false }
}
// the note's total against the lines (and the fees)
const totalCheck = computed(() => {
  if (noteTotal.value == null || !showTotal.value) return ''
  return noteTotal.value === total.value ? t('kc.iv.total_ok', { amount: money(noteTotal.value, props.cur) })
    : t('kc.iv.total_off', { amount: money(noteTotal.value, props.cur), sum: money(total.value, props.cur) })
})
const unitWarn = (l: Line) => !!(l.invoice && l.stock_item_id && l.unitText && !l.unitSure)

// 扫条码 (§5.5): a code jumps to its line, one more of its unit; a new
// line when there is none
const code = ref('')
const scanNote = ref('')
async function scan() {
  const c = code.value.trim()
  code.value = ''
  if (!c) return
  let hit = scanned(items.value, c)
  if (!hit) {
    try {
      const h = await get<{ stock_item_id: number; unit_id: number | null }>(`${props.base}/stock/barcodes/${encodeURIComponent(c)}`)
      const it = itemOf(h.stock_item_id)
      if (it) hit = { item: it, unit: h.unit_id ?? 0 }
    } catch { /* not found */ }
  }
  if (!hit) { scanNote.value = t('kc.rc.scan_none', { code: c }); return }
  const { item, unit } = hit
  let l = f.lines.find(x => x.stock_item_id === item.id && x.unit_id === unit)
  if (!l) {
    l = f.lines.find(x => !x.stock_item_id)
    if (!l) { l = blank(); f.lines.push(l) }
    l.stock_item_id = item.id; l.unit_id = unit; l.qty = '0'
    startPrice(l)
  }
  l.qty = String(Number(l.qty || 0) + 1)
  scanNote.value = t('kc.rc.scan_hit', { name: item.name, unit: item.units.find(u => u.id === unit)?.name ?? item.unit })
}

// the lines sent: a line with nothing in it is left out; against an order a
// line may say only that none came
const sent = () => f.lines.filter(l => l.stock_item_id && (inQty(l) > 0 || (l.order_line && (toMilli(l.rejected) > 0 || shortOf(l) > 0))))
// the delivery note's photo is a must on the workbench when something is off (§5, Q5)
const noteMust = computed(() => !!props.work && offLines.value.length > 0)
const paying = computed(() => (canPay.value && pay.on) || (drawerOk.value && pay.on))
function toCheck() {
  error.value = ''
  for (const l of f.lines) if (l.noPrice && !l.sub && inQty(l) > 0 && toMinor(l.price) <= 0) l.bad = true
  if (f.lines.some(l => l.bad)) { error.value = t('kc.err.PRICE_REQUIRED'); return }
  step.value = 'check'
}
const posted = ref<StockDoc | null>(null)
async function save() {
  if (step.value === 'done' || busy.value) return
  const lines = sent()
  if (!lines.length) { error.value = t('kc.rc.need_line'); return }
  if (f.supplier_id === -1 && !f.request_id) { error.value = t('kc.b.r.from_buy'); return }
  for (const l of lines) l.bad = noPrice(l)
  if (lines.some(l => l.bad)) { error.value = t('kc.err.PRICE_REQUIRED'); step.value = 'edit'; return }
  if (noteMust.value && !f.photos.length) { error.value = t('kc.err.NOTE_PHOTO'); return }
  if (drawerOk.value && pay.on && !pay.photos.length) { error.value = t('kc.err.PAY_PHOTO'); return }
  error.value = ''; busy.value = true
  const paid = canPay.value && pay.on ? { way: pay.way, amount: pay.amount === '' ? total.value : toMinor(pay.amount), ref: pay.way === 'bank' ? pay.ref : '' }
    : drawerOk.value && pay.on ? { way: 'cash', amount: total.value, ref: '', photo_ids: pay.photos } : null
  const order = byOrder.value
  const body = {
    supplier_name: f.supplier_id ? '' : f.supplier, supplier_id: f.supplier_id > 0 ? f.supplier_id : null, order_id: props.order?.id ?? null,
    staff_request_id: f.supplier_id === -1 ? f.request_id : null, pay: paid, close_order: order && anyLeft.value && f.close,
    note: f.note, fee: toMinor(f.fee), photo_ids: f.photos,
    lines: lines.map(l => {
      const own = !order || !l.order_line || l.sub || l.priced || l.noPrice
      return {
        stock_item_id: l.stock_item_id, unit_id: l.unit_id || null, unit_qty: inQty(l), price: l.gift || !own ? 0 : toMinor(l.price),
        amount: l.byAmount && !l.gift ? toMinor(l.amount) : null, order_line: l.order_line ?? null, rejected: toMilli(l.rejected),
        short: shortOf(l), reject_reason: toMilli(l.rejected) > 0 ? l.reason : '', photo_ids: toMilli(l.rejected) > 0 ? l.rphotos : [], gift: l.gift,
        expires_on: itemOf(l.stock_item_id)?.expiry && !l.byMade ? l.expires : '', made_on: itemOf(l.stock_item_id)?.expiry && l.byMade ? l.expires : '',
        invoice_name: l.invoice ?? '',
      }
    }),
  }
  try {
    const url = props.fix ? `${props.base}/stock/receipts/${props.fix.id}/correct` : `${props.base}/stock/receipts`
    const d = await post<StockDoc>(url, body, { 'Idempotency-Key': key })
    clearTimeout(timer)
    if (!props.fix && !props.work) clearDraft('receive', branchKey, draftRef)
    // something was off against the order: what came of it, the owner told
    if (order && offLines.value.length) { posted.value = d; step.value = 'done' } else emit('done', d)
  } catch (e) {
    error.value = stockError(e)
    if (e instanceof ApiError && e.code === 'PRICE_REQUIRED') {
      const i = Number((e.details as { line?: number } | undefined)?.line)
      if (lines[i]) lines[i].bad = true
      step.value = 'edit'
    }
  } finally { busy.value = false }
}
const postText = computed(() => {
  if (props.fix) return t('kc.b.r.fix')
  if (paying.value && showTotal.value) return t('kc.rv.post_pay', { amount: money(drawerOk.value ? total.value : pay.amount === '' ? total.value : toMinor(pay.amount), props.cur) })
  if (byOrder.value) return t('kc.rv.post_n', { n: sent().filter(l => inQty(l) > 0).length })
  return t('kc.rc.post')
})
// what came, said once it is in: "鲜奶 34 盒、果糖 6 盒"
const cameText = computed(() => f.lines.filter(l => inQty(l) > 0).map(l => `${itemOf(l.stock_item_id)?.name ?? ''} ${n(inQty(l), l)}`).join(t('kc.sep')))
const toldText = computed(() => offLines.value.map(l => {
  const bits = offPills(l).map(p => p.text).join(t('kc.sep'))
  return `${l.sub ? subName(l) : itemOf(l.stock_item_id)?.name ?? ''} ${bits}`
}).join('；'))

// ---- the grid on a computer (§14) ----
const wide = useWide()
const prefer = ref(gridPrefer())
const page = computed(() => !props.work && wide.value && prefer.value)
// the "a line has no price" note goes once every such line has a price or is ticked given
follow(() => f.lines.some(l => l.bad), bad => { if (!bad && error.value === t('kc.err.PRICE_REQUIRED')) error.value = '' })
function switchTo(grid: boolean) { prefer.value = grid; setGridPrefer(grid); if (!grid) step.value = 'edit' }
const sheetRef = ref<InstanceType<typeof StockGrid> | null>(null)
const row = ref(0)
const rowLine = computed(() => f.lines[row.value] ?? null)
const str = (v: Cell) => v == null ? '' : String(v)
const anyExpiry = computed(() => f.lines.some(l => !!itemOf(l.stock_item_id)?.expiry))
const unitOpts = (l: Line) => [{ value: 0 as Cell, label: itemOf(l.stock_item_id)?.unit ?? '' },
  ...(itemOf(l.stock_item_id)?.units ?? []).map(u => ({ value: u.id as Cell, label: u.name }))]
const expiryCol: GridCol = { key: 'expires', label: t('kc.gd.col.expires'), kind: 'date', width: '140px', test: 'grid-expires',
  get: l => l.expires, set: (l, v) => { l.expires = str(v); l.byMade = false }, ro: l => !itemOf(l.stock_item_id)?.expiry }
const cols = computed<GridCol[]>(() => {
  if (byOrder.value) {
    const list: GridCol[] = [
      { key: 'item', label: t('kc.gd.col.item'), kind: 'show', width: '22%', text: l => (subName(l) ? subName(l) + ' → ' : '') + (itemOf(l.stock_item_id)?.name ?? ''), get: l => l.stock_item_id },
      { key: 'unit', label: t('kc.gd.col.unit'), kind: 'show', width: '64px', get: l => unitName(l) },
      { key: 'ordered', label: t('kc.gd.col.ordered'), kind: 'show', width: '80px', right: true, get: l => qtyNum(l.left ?? 0) },
      { key: 'came', label: t('kc.gd.col.came'), kind: 'num', calc: true, stop: true, width: '80px', right: true, test: 'grid-came',
        get: l => l.came, set: (l, v) => { l.came = str(v); l.bad = false } },
      { key: 'short', label: t('kc.gd.col.short'), kind: 'show', width: '70px', right: true, test: 'grid-short',
        get: l => shortOf(l) > 0 ? qtyNum(shortOf(l)) : '', mark: l => shortOf(l) > 0 ? 'warn' : '' },
      { key: 'rejected', label: t('kc.gd.col.rejected'), kind: 'num', calc: true, width: '70px', right: true, test: 'grid-rejected',
        get: l => l.rejected, set: (l, v) => { l.rejected = str(v); if (toMilli(l.rejected) > 0 && !l.reason) l.reason = reasons.value[0] },
        mark: l => toMilli(l.rejected) > 0 ? 'bad' : '' },
      { key: 'reason', label: t('kc.gd.col.reason'), kind: 'select', width: '110px', test: 'grid-reason', ro: l => toMilli(l.rejected) <= 0,
        options: () => reasons.value.map(r => ({ value: r as Cell, label: reasonText(r) })), get: l => l.reason, set: (l, v) => { l.reason = str(v) },
        text: l => l.reason ? reasonText(l.reason) : '' },
      { key: 'in', label: t('kc.gd.col.in'), kind: 'show', width: '70px', right: true, test: 'grid-in', get: l => qtyNum(inQty(l)) },
      { key: 'price', label: t('kc.gd.col.price'), kind: 'num', width: '96px', right: true, test: 'grid-price', ph: l => l.noPrice ? t('kc.rv.no_price') : '',
        get: l => l.price, set: (l, v) => { l.price = str(v); l.priced = !l.noPrice && toMinor(l.price) > 0 && l.price !== l.orderPrice; l.bad = false },
        mark: l => l.bad ? 'bad' : l.priced ? 'warn' : '' },
      { key: 'amount', label: t('kc.gd.col.amount'), kind: 'show', width: '100px', right: true, test: 'grid-amount', get: l => money(lineAmount(l), props.cur) },
    ]
    if (anyExpiry.value) list.push(expiryCol)
    return list
  }
  const list: GridCol[] = [
    { key: 'item', label: t('kc.gd.col.item'), kind: 'item', stop: true, width: '24%', test: 'grid-item', ro: l => !!l.order_line && !l.sub,
      get: l => l.stock_item_id || null, set: (l, v) => { l.stock_item_id = Number(v) || 0; pick(l) } },
    { key: 'unit', label: t('kc.gd.col.unit'), kind: 'select', width: '80px', test: 'grid-unit', ro: l => !l.stock_item_id,
      options: unitOpts, get: l => l.unit_id, text: l => unitName(l),
      set: (l, v) => { l.unit_id = Number(v) || 0; if (l.auto) { l.price = ''; startPrice(l) } } },
    { key: 'qty', label: t('kc.gd.col.qty'), kind: 'num', calc: true, stop: true, width: '84px', right: true, test: 'grid-qty',
      get: l => l.qty, set: (l, v) => { l.qty = str(v); l.bad = false } },
    { key: 'price', label: t('kc.gd.col.price'), kind: 'num', stop: true, width: '96px', right: true, test: 'grid-price', ro: l => l.gift,
      get: l => l.gift ? '' : l.byAmount ? (priceOf(l) / 100).toFixed(2) : l.price, set: (l, v) => { l.price = str(v); typed(l) },
      mark: l => l.bad ? 'bad' : upOf(l) ? 'warn' : '' },
    { key: 'amount', label: t('kc.gd.col.amount'), kind: 'num', width: '100px', right: true, test: 'grid-amount', ro: l => l.gift,
      get: l => l.gift ? '0.00' : l.byAmount ? l.amount : (lineAmount(l) / 100).toFixed(2),
      set: (l, v) => { l.amount = str(v); l.byAmount = true; l.auto = false; l.bad = false } },
    { key: 'last', label: t('kc.gd.col.last'), kind: 'show', width: '120px', right: true, test: 'grid-last',
      get: l => { const lp = lastOf(l); return lp ? fine(lp.per) : '' }, mark: l => upOf(l) ? 'warn' : '',
      text: l => { const lp = lastOf(l); return lp ? fine(lp.per) + (upOf(l) ? ` ↑${upOf(l)}%` : '') : '' } },
  ]
  if (props.fix) {
    list.push({ key: 'rejected', label: t('kc.gd.col.rejected'), kind: 'num', width: '70px', right: true, ro: l => !l.order_line,
      get: l => l.rejected, set: (l, v) => { l.rejected = str(v) } })
    list.push({ key: 'short', label: t('kc.gd.col.short'), kind: 'num', width: '70px', right: true, ro: l => !l.order_line || l.sub,
      get: l => l.short, set: (l, v) => { l.short = str(v) } })
  }
  if (anyExpiry.value) list.push(expiryCol)
  list.push({ key: 'gift', label: t('kc.gd.col.gift'), kind: 'check', width: '56px', test: 'grid-gift', get: l => l.gift,
    set: (l, v) => { l.gift = !!v; giftTicked(l) } })
  return list
})
const linesTotal = computed(() => f.lines.reduce((s, l) => s + (l.stock_item_id ? lineAmount(l) : 0), 0))
const foot = computed<Record<string, string>>(() => ({
  item: t('kc.gd.lines', { n: f.lines.filter(l => l.stock_item_id && (inQty(l) > 0 || l.gift)).length }),
  amount: money(linesTotal.value, props.cur),
}))
function addRow() { if (f.lines.length < 100) f.lines.push(blank()) }
function dropRow(i: number) {
  const l = f.lines[i]
  if (!l || (l.order_line && !props.fix)) return
  f.lines.splice(i, 1)
  if (!f.lines.length) f.lines.push(blank())
}
// what to look at before sending (要注意的): a click goes to the cell
const watch = computed(() => {
  const out: { i: number; col: string; text: string; kind: string }[] = []
  f.lines.forEach((l, i) => {
    if (!l.stock_item_id) return
    const name = itemOf(l.stock_item_id)?.name ?? ''
    const row = i + 1
    if (l.bad || noPrice(l)) out.push({ i, col: 'price', kind: 'bad', text: t('kc.gd.w.noprice', { row, name }) })
    if (upOf(l)) out.push({ i, col: 'price', kind: 'warn', text: t('kc.gd.w.up', { row, name, pct: upOf(l) }) })
    if (l.gift) out.push({ i, col: 'gift', kind: 'info', text: t('kc.gd.w.gift', { row, name }) })
    if (byOrder.value && l.order_line && shortOf(l) > 0) out.push({ i, col: 'came', kind: 'warn', text: t('kc.gd.w.short', { row, name, n: qtyNum(shortOf(l)) }) })
    if (toMilli(l.rejected) > 0) out.push({ i, col: 'rejected', kind: 'bad', text: t('kc.gd.w.rejected', { row, name, n: qtyNum(toMilli(l.rejected)), why: reasonText(l.reason) }) })
  })
  return out
})
// this supplier's stock items come first in the list
const firstItems = computed(() => new Set([...lastPrices.value.values()].filter(p => p.own).map(p => p.stock_item_id)))
const itemMeta = (it: StockItem) => {
  const lp = lastPrices.value.get(it.id)
  const u = it.units.find(x => x.buy_default) ?? null
  const per = lp ? unitPrice(lp, u?.factor ?? MILLI) : 0
  return [u?.name ?? it.unit, it.level ? t('kc.gd.r.have') + ' ' + qtyNum(it.level.qty) + ' ' + it.unit : '', per > 0 ? fine(per) : ''].filter(Boolean).join(' · ')
}
function gridSend() { void save() }

// ---- the grid's tools (§14.4–14.5, Q27–Q30) ----
// F7: many stock items at once, not against an order (its lines are the order's)
const picking = ref(false)
function onPick() { if (!byOrder.value) picking.value = true }
// the line a stock item goes to: the next empty one from row at, else a new one
function freeLine(at: number): Line | null {
  for (let i = Math.max(0, at); i < f.lines.length; i++) if (!f.lines[i].stock_item_id && !f.lines[i].order_line) return f.lines[i]
  for (const l of f.lines) if (!l.stock_item_id && !l.order_line) return l
  if (f.lines.length >= 100) return null
  f.lines.push(blank())
  return f.lines[f.lines.length - 1]
}
function setItem(l: Line, id: number, unit: number | null) {
  l.stock_item_id = id
  pick(l)
  if (unit != null && unit !== l.unit_id) {
    l.unit_id = unit
    if (l.auto) { l.price = ''; startPrice(l) }
  }
}
function pickedIn(list: Picked[]) {
  picking.value = false
  for (const p of list) {
    // already in the grid in that unit: the quantity is added
    const same = f.lines.find(l => l.stock_item_id === p.stock_item_id && l.unit_id === (p.unit_id ?? 0) && !l.order_line)
    if (same) { same.qty = qtyNum(toMilli(same.qty) + toMilli(p.qty)); continue }
    const l = freeLine(row.value)
    if (!l) break
    setItem(l, p.stock_item_id, p.unit_id ?? 0)
    l.qty = p.qty
  }
}

// rows pasted from Excel or a chat: put to stock items by the server, checked, then in
const pasted = ref<{ lines: InvoiceLine[]; labels: string[]; at: number } | null>(null)
async function onPaste(text: string, at: number) {
  if (byOrder.value) return
  const rows = parsePaste(text)
  if (!rows.length) { error.value = t('kc.gm.paste_none'); return }
  error.value = ''
  try {
    const r = await post<{ lines: InvoiceLine[] }>(`${props.base}/stock/paste`, {
      supplier_id: f.supplier_id > 0 ? f.supplier_id : null,
      rows: rows.map(x => ({ name: x.name, qty: x.qty, unit: x.unit, price: x.price, amount: x.amount })),
    })
    pasted.value = { lines: r.lines, labels: rows.map(x => x.label ?? x.name), at }
  } catch (e) { error.value = stockError(e) }
}
async function pasteIn(rows: PasteRow[]) {
  const at = pasted.value?.at ?? f.lines.length
  pasted.value = null
  for (const p of rows) {
    const l = freeLine(at)
    if (!l) break
    setItem(l, p.stock_item_id, p.unit_id ?? 0)
    l.qty = p.qty
    if (p.price) { l.price = p.price; l.auto = false }
    l.invoice = p.invoice
    l.match = p.hand ? undefined : l.match
  }
  // what was put by hand is remembered for the next time, sent or not
  const hand = rows.filter(r => r.hand && r.invoice)
  if (hand.length) {
    try {
      await post(`${props.base}/stock/paste/names`, { supplier_id: f.supplier_id > 0 ? f.supplier_id : null,
        names: hand.map(r => ({ name: r.invoice, stock_item_id: r.stock_item_id, unit_id: r.unit_id })) })
    } catch { /* remembered when the receipt goes in */ }
  }
}

// Alt+N, or the list's last line: a new stock item named as typed, put in the row
const creating = ref<{ at: number; name: string } | null>(null)
const waiting = ref<{ at: number; id: number } | null>(null)
function onCreate(at: number, name: string) { if (props.canNew && !byOrder.value) creating.value = { at, name } }
function created(id?: number) {
  const at = creating.value?.at ?? row.value
  creating.value = null
  if (!id) return
  waiting.value = { at, id }
  emit('reload')
}
// once the overview has it, it goes in the row it was made from
follow(items, list => {
  const w = waiting.value
  if (!w || !list.some(x => x.id === w.id)) return
  waiting.value = null
  const l = f.lines[w.at] && !f.lines[w.at].stock_item_id && !f.lines[w.at].order_line ? f.lines[w.at] : freeLine(w.at)
  if (l) { setItem(l, w.id, null); sheetRef.value?.focusAt(f.lines.indexOf(l), 'qty') }
})

// the grid copied out as a table, for Excel or the supplier
const copied = ref('')
async function copyOut() {
  const text = sheetRef.value?.asText((l: Line) => !!l.stock_item_id) ?? ''
  try { await navigator.clipboard.writeText(text) } catch {
    const ta = document.createElement('textarea')
    ta.value = text; document.body.appendChild(ta); ta.select()
    try { document.execCommand('copy') } catch { /* nothing */ }
    ta.remove()
  }
  copied.value = t('kc.gm.copied')
  setTimeout(() => { copied.value = '' }, 4000)
}

// what the row's stock item has on the way and its last three prices
const buying = ref(new Map<number, ItemBuying>())
follow(() => page.value ? rowLine.value?.stock_item_id ?? 0 : 0, async id => {
  if (!id || buying.value.has(id)) return
  try {
    const b = await get<ItemBuying>(`${props.base}/stock/items/${id}/buying`)
    buying.value = new Map(buying.value).set(id, b)
  } catch { /* none shown */ }
}, { immediate: true })
const rowBuying = computed(() => rowLine.value ? buying.value.get(rowLine.value.stock_item_id) ?? null : null)
const day = (at: string) => at.slice(5, 10)

// a receipt not sent is kept on this computer (Q30): not a correction, not on the workbench
const branchKey = props.base.replace(/\D+/g, '')
const draftRef = props.order?.id ?? 0
const keeps = computed(() => page.value && !props.fix && !props.work && step.value === 'edit')
interface Kept { supplier: string; supplier_id: number; request_id: number; note: string; fee: string; lines: Line[] }
const kept = ref<{ at: number; data: Kept } | null>(null)
let asked = false
onMounted(() => {
  if (props.fix || props.work) return
  const d = loadDraft<Kept>('receive', branchKey, draftRef)
  if (!d || !d.data.lines?.some(l => l.stock_item_id)) return
  // against an order the lines must still be the order's as it is now
  if (props.order) {
    const now = new Map(f.lines.map(l => [l.order_line, l.left]))
    if (!d.data.lines.every(l => !l.order_line || now.get(l.order_line) === l.left)) { clearDraft('receive', branchKey, draftRef); return }
  }
  kept.value = d
})
function takeDraft() {
  const d = kept.value
  kept.value = null; asked = true
  if (!d) return
  Object.assign(f, { supplier: d.data.supplier, supplier_id: d.data.supplier_id, request_id: d.data.request_id, note: d.data.note, fee: d.data.fee })
  f.lines = d.data.lines.map(l => ({ ...blank(), ...l }))
  void loadPrices()
}
function dropDraft() { kept.value = null; asked = true; clearDraft('receive', branchKey, draftRef) }
let timer = 0
follow(() => [f.supplier, f.supplier_id, f.request_id, f.note, f.fee, f.lines], () => {
  // a draft found is asked about first, so it is not written over
  if (!keeps.value || kept.value) return
  clearTimeout(timer)
  timer = window.setTimeout(() => {
    if (!f.lines.some(l => l.stock_item_id && (l.qty || l.price || l.order_line))) return
    if (props.order && !asked && !f.note && !f.fee && !f.lines.some(l => isOff(l) || l.price !== l.orderPrice)) return
    saveDraft<Kept>('receive', branchKey, draftRef, { supplier: f.supplier, supplier_id: f.supplier_id, request_id: f.request_id, note: f.note, fee: f.fee, lines: f.lines })
  }, 600)
}, { deep: true })
const draftTime = (at: number) => new Date(at).toLocaleString([], { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })
const title = computed(() => props.fix ? t('kc.b.r.fix_title', { no: props.fix.no }) : props.order ? t('kc.b.r.title', { name: supName.value }) : t('kc.rc.new'))
</script>

<template>
  <!-- a computer in the back office: the receipt is a page with a grid (§14, 效果图 17) -->
  <div v-if="page" class="rpage" data-testid="receive-form" data-mode="grid" :data-order="order?.no" :data-step="step">
    <header class="rp-head">
      <div class="rp-title">
        <button type="button" class="btn small" data-testid="receive-close" @click="emit('close')">← {{ t('kc.gd.back') }}</button>
        <h2>{{ title }}</h2><span v-if="order" class="ox-code">{{ order.no }}</span>
      </div>
      <div class="rp-acts">
        <span class="seg"><button type="button" class="on">{{ t('kc.gd.table') }}</button><button type="button" data-testid="receive-mode-cards"
          @click="switchTo(false)">{{ t('kc.gd.cards') }}</button></span>
        <button v-if="step !== 'done'" type="button" class="btn primary" :disabled="busy || shooting" data-testid="receive-post" @click="gridSend">
          {{ postText }} <kbd>Ctrl+Enter</kbd></button>
      </div>
    </header>
    <div v-if="error" class="banner bad" data-testid="receive-error">{{ error }}</div>
    <div v-if="kept" class="banner info rp-draft" data-testid="grid-draft"><span>{{ t('kc.gm.draft', { time: draftTime(kept.at) }) }}</span>
      <button type="button" class="btn small primary" data-testid="grid-draft-on" @click="takeDraft">{{ t('kc.gm.draft_on') }}</button>
      <button type="button" class="btn small" data-testid="grid-draft-drop" @click="dropDraft">{{ t('kc.gm.draft_drop') }}</button></div>
    <div v-if="step === 'done' && posted" class="rp-done stack">
      <section class="card okc" data-testid="receive-done"><b>✓ {{ t('kc.rv.done', { no: posted.no }) }}</b><span>{{ cameText }}</span></section>
      <section class="card"><b>🔔 {{ t('kc.rv.told') }}</b>
        <span>{{ supName }} {{ order?.no }}：{{ toldText }}。{{ anyLeft && f.close ? t('kc.rv.told_closed') : anyLeft ? t('kc.rv.told_open') : '' }}</span></section>
      <p class="small muted">{{ t('kc.rv.fix_later') }}</p>
      <button type="button" class="btn primary" data-testid="receive-done-ok" @click="emit('done', posted)">{{ t('kc.rv.done_ok') }}</button>
    </div>
    <template v-else>
      <section class="rp-fields">
        <label v-if="!byOrder && !order" class="field"><span>{{ t('kc.rc.supplier') }}</span>
          <select v-model="f.supplier_id" data-testid="receive-supplier-pick" :disabled="!!fix?.staff_request_id" @change="supplierPicked">
            <option :value="0">{{ t('kc.b.r.other') }}</option>
            <option v-for="s in suppliers" :key="s.id" :value="s.id">{{ supplierName(s) }}</option>
            <option v-if="purchases.length" :value="-1">{{ t('kc.b.r.from_buy') }}</option></select></label>
        <div v-else class="field"><span>{{ t('kc.rc.supplier') }}</span><b class="sup">{{ supName }}</b></div>
        <label v-if="f.supplier_id === -1" class="field"><span>{{ t('kc.b.r.from_buy') }}</span>
          <select v-model="f.request_id" data-testid="receive-purchase">
            <option :value="0" disabled>{{ t('kc.b.r.from_buy') }}</option>
            <option v-for="p in purchases" :key="p.id" :value="p.id">{{ p.no }} {{ p.title }} · {{ p.name }}</option></select></label>
        <label v-else-if="!byOrder && !f.supplier_id" class="field"><span>{{ t('kc.rc.supplier_ph') }}</span>
          <input v-model="f.supplier" maxlength="60" data-testid="receive-supplier" /></label>
        <label class="field"><span>{{ t('kc.rc.note') }}</span><input v-model="f.note" maxlength="300" data-testid="receive-note" /></label>
        <label v-if="!byOrder" class="field"><span>{{ t('kc.rc.scan') }}</span>
          <input v-model="code" inputmode="numeric" autocomplete="off" maxlength="32" :placeholder="t('kc.rc.scan_ph')" data-testid="receive-scan"
            @keydown.enter.prevent="scan" /><small v-if="scanNote" class="muted" data-testid="receive-scan-note">{{ scanNote }}</small></label>
        <div class="field photos"><span>{{ t('kc.b.r.photos') }}</span>
          <StockPhotos v-model="f.photos" :base="base" :label="''" @error="e => error = e" @busy="b => shooting = b" /></div>
      </section>
      <div class="rp-body">
        <div class="rp-main">
          <StockGrid ref="sheetRef" :cols="cols" :rows="f.lines" :items="items" :first="firstItems" :meta="itemMeta" :foot="foot"
            :can-add="!byOrder && f.lines.length < 100" :can-new="canNew && !byOrder" test="receive-grid" @add="addRow" @remove="dropRow"
            @submit="gridSend" @focus="i => row = i" @pick="onPick" @create="onCreate" @paste="onPaste" />
          <div class="rp-sum">
            <span class="tools">
              <button v-if="!byOrder && f.lines.length < 100" type="button" class="btn small" data-testid="receive-add" @click="addRow">＋ {{ t('kc.rc.add_line') }}</button>
              <button v-if="!byOrder" type="button" class="btn small" data-testid="grid-pick" @click="onPick">{{ t('kc.gm.pick_btn') }}</button>
              <button type="button" class="btn small" data-testid="grid-copy" @click="copyOut">{{ t('kc.gm.copy') }}</button>
              <small v-if="copied" class="muted" data-testid="grid-copied">{{ copied }}</small></span>
            <label class="field inl"><span>{{ t('kc.b.r.fee') }}</span><input v-model="f.fee" type="number" min="0" step="0.01" data-testid="receive-fee" /></label>
            <b class="total" data-testid="receive-total">{{ t('kc.rc.total', { amount: money(total, cur) }) }}</b>
          </div>
          <section v-if="canPay" class="paybox" data-testid="receive-pay">
            <label class="check"><input v-model="pay.on" type="checkbox" data-testid="receive-pay-on" /><b>{{ t('kc.b.p.on_spot') }}</b>
              <span class="small muted">{{ t('kc.b.p.on_spot_hint') }}</span></label>
            <div v-if="pay.on" class="grid3">
              <select v-model="pay.way" :aria-label="t('kc.b.p.way')" data-testid="receive-pay-way">
                <option v-for="w in PAY_WAYS" :key="w" :value="w">{{ t('kc.b.p.w.' + w) }}</option></select>
              <input v-model="pay.amount" type="number" min="0" step="0.01" :placeholder="(total / 100).toFixed(2)" :aria-label="t('kc.b.p.amount')" data-testid="receive-pay-amount" />
              <input v-if="pay.way === 'bank'" v-model="pay.ref" maxlength="60" :placeholder="t('kc.b.p.ref')" data-testid="receive-pay-ref" />
              <small class="muted full">{{ t('kc.b.p.w_hint.' + pay.way) }}</small>
            </div>
          </section>
        </div>
        <aside class="rp-side">
          <section class="card" data-testid="grid-watch"><b>{{ t('kc.gd.watch') }}</b>
            <button v-for="(w, k) in watch" :key="k" type="button" class="wline" :class="w.kind" data-testid="grid-watch-item" :data-row="w.i"
              @click="sheetRef?.focusAt(w.i, w.col)">{{ w.text }}</button>
            <span v-if="!watch.length" class="small muted">{{ t('kc.gd.w.none') }}</span></section>
          <section v-if="byOrder && anyLeft" class="card" data-testid="receive-rest"><b>{{ t('kc.rv.rest') }}</b>
            <label class="check"><input v-model="f.close" type="radio" :value="false" data-testid="receive-keep" />{{ t('kc.rv.rest_keep') }}</label>
            <label class="check"><input v-model="f.close" type="radio" :value="true" data-testid="receive-close-rest" />{{ t('kc.rv.rest_close') }}</label></section>
          <section v-if="rowLine?.stock_item_id" class="card" data-testid="grid-row-info"><b>{{ t('kc.gd.row', { n: row + 1 }) }} · {{ itemOf(rowLine.stock_item_id)?.name }}</b>
            <div class="kv small"><span class="muted">{{ t('kc.gd.r.have') }}</span>
              <span>{{ itemOf(rowLine.stock_item_id)?.level ? qtyNum(itemOf(rowLine.stock_item_id)!.level!.qty) + ' ' + itemOf(rowLine.stock_item_id)!.unit : '—' }}</span></div>
            <div v-if="itemOf(rowLine.stock_item_id)?.level?.par_qty" class="kv small"><span class="muted">{{ t('kc.gd.r.par') }}</span>
              <span>{{ qtyNum(itemOf(rowLine.stock_item_id)!.level!.par_qty!) }} {{ itemOf(rowLine.stock_item_id)!.unit }}</span></div>
            <div v-if="lastOf(rowLine)" class="kv small"><span class="muted">{{ t('kc.gd.r.last') }}</span>
              <span>{{ fine(lastOf(rowLine)!.per) }} / {{ unitName(rowLine) }}<template v-if="!lastOf(rowLine)!.own"> · {{ t('kc.gd.r.store') }}</template></span></div>
            <div v-if="rowBuying?.on_way" class="kv small" data-testid="grid-row-way"><span class="muted">{{ t('kc.gm.r.way') }}</span>
              <span>{{ qtyNum(Math.round(rowBuying.on_way * MILLI / factorOf(rowLine))) }} {{ unitName(rowLine) }}</span></div>
            <div v-if="rowBuying?.prices.length" class="prices small" data-testid="grid-row-prices"><span class="muted">{{ t('kc.gm.r.prices') }}</span>
              <span v-for="p in rowBuying.prices" :key="p.doc_no" class="pr">{{ money(p.price, cur) }} / {{ p.unit_name }}
                <span class="muted">· {{ day(p.at) }}{{ p.supplier ? ' · ' + p.supplier : '' }}</span></span></div>
            <button v-if="byOrder && rowLine.order_line" type="button" class="btn small" data-testid="grid-off" @click="openOff(row)">{{ t('kc.gd.off') }}</button>
            <span v-if="byOrder && rowLine.order_line" class="small muted">{{ t('kc.gd.off_hint') }}</span>
          </section>
          <p class="small muted keys">{{ t('kc.gd.keys') }}<br />{{ t('kc.gm.keys') }}<template v-if="!fix"><br />{{ t('kc.gm.draft_kept') }}</template></p>
        </aside>
      </div>
    </template>
    <StockPick v-if="picking" :items="items" :categories="overview.categories" :first="firstItems" @close="picking = false" @add="pickedIn" />
    <StockPaste v-if="pasted" :lines="pasted.lines" :labels="pasted.labels" :items="items" prices @close="pasted = null" @add="pasteIn" />
    <StockItemForm v-if="creating" :item="null" :overview="overview" :base="base" :name="creating.name" @close="creating = null" @saved="created" />
  </div>
  <div v-else class="sheet-mask" @click.self="emit('close')">
    <form class="sheet center wide" data-testid="receive-form" :data-order="order?.no" :data-step="step" @submit.prevent="byOrder && step === 'edit' ? toCheck() : save()">
      <div class="sheet-head row between"><span class="row hd"><h2>{{ step === 'check' ? t('kc.rv.check_title') : title }}</h2>
        <span v-if="order" class="ox-code">{{ order.no }}</span></span>
        <button v-if="wide && !work && step === 'edit'" type="button" class="btn small" data-testid="receive-mode-grid" @click="switchTo(true)">{{ t('kc.gd.table') }}</button></div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad" data-testid="receive-error">{{ error }}</div>

        <!-- what came of it, against an order (效果图 04 右) -->
        <template v-if="step === 'done' && posted">
          <section class="card okc" data-testid="receive-done"><b>✓ {{ t('kc.rv.done', { no: posted.no }) }}</b><span>{{ cameText }}</span></section>
          <section class="card"><b>🔔 {{ t('kc.rv.told') }}</b>
            <span>{{ supName }} {{ order?.no }}：{{ toldText }}。{{ anyLeft && f.close ? t('kc.rv.told_closed') : anyLeft ? t('kc.rv.told_open') : '' }}</span></section>
          <section v-if="f.lines.some(l => toMilli(l.rejected) > 0)" class="card" data-testid="receive-driver"><b>{{ t('kc.rv.driver') }}</b>
            <span>{{ t('kc.rv.driver_hint') }}</span></section>
          <p class="small muted">{{ t('kc.rv.fix_later') }}</p>
        </template>

        <template v-else>
        <div v-show="step === 'edit'" class="stack">
        <p v-if="fix" class="small muted">{{ t('kc.b.r.fix_hint') }}</p>
        <div v-if="byOrder" class="banner info small">{{ t('kc.rv.order_tip') }}</div>
        <section v-if="canRead" class="ivbox" data-testid="invoice-box">
          <b>📄 {{ t('kc.iv.title') }}</b>
          <p class="small muted">{{ t('kc.iv.hint') }}</p>
          <StockPhotos v-model="f.photos" :base="base" :label="t('kc.b.r.photos')" @error="e => error = e" @busy="b => shooting = b" />
          <div class="row ivgo">
            <button type="button" class="btn primary small" :disabled="!f.photos.length || reading || shooting" data-testid="invoice-read" @click="readNote">
              {{ reading ? t('kc.iv.reading') : f.photos.length > 1 ? t('kc.iv.read_last') : t('kc.iv.read') }}</button>
            <span v-if="readMsg" class="small" :class="readBad ? 'bad-text' : 'muted'" data-testid="invoice-msg">{{ readMsg }}</span>
          </div>
        </section>
        <div v-if="!byOrder" class="grid2">
          <label v-if="!order" class="field"><span>{{ t('kc.rc.supplier') }}</span>
            <select v-model="f.supplier_id" data-testid="receive-supplier-pick" :disabled="!!fix?.staff_request_id" @change="supplierPicked">
              <option :value="0">{{ t('kc.b.r.other') }}</option>
              <option v-for="s in suppliers" :key="s.id" :value="s.id">{{ supplierName(s) }}</option>
              <option v-if="purchases.length" :value="-1">{{ t('kc.b.r.from_buy') }}</option></select>
            <select v-if="f.supplier_id === -1" v-model="f.request_id" data-testid="receive-purchase">
              <option :value="0" disabled>{{ t('kc.b.r.from_buy') }}</option>
              <option v-for="p in purchases" :key="p.id" :value="p.id">{{ p.no }} {{ p.title }} · {{ p.name }}</option></select>
            <small v-if="f.supplier_id === -1" class="muted">{{ t('kc.b.r.buy_hint') }}</small>
            <input v-if="!f.supplier_id" v-model="f.supplier" maxlength="60" :placeholder="t('kc.rc.supplier_ph')" data-testid="receive-supplier" /></label>
          <div v-else class="field"><span>{{ t('kc.rc.supplier') }}</span><b>{{ supName }}</b></div>
          <label class="field"><span>{{ t('kc.rc.note') }}</span><input v-model="f.note" maxlength="300" data-testid="receive-note" /></label>
        </div>
        <label v-if="!byOrder" class="field scan"><span>{{ t('kc.rc.scan') }}</span>
          <input v-model="code" inputmode="numeric" autocomplete="off" maxlength="32" :placeholder="t('kc.rc.scan_ph')" data-testid="receive-scan"
            @keydown.enter.prevent="scan" />
          <small v-if="scanNote" class="muted" data-testid="receive-scan-note">{{ scanNote }}</small></label>

        <template v-for="(l, i) in f.lines" :key="i">
          <!-- an order line (效果图 03 左): 订 → 收到, "不对" only where it is -->
          <div v-if="byOrder && l.order_line" class="card rcard" :class="{ off: isOff(l), bad: l.bad }" data-testid="receive-line" :data-order-line="l.order_line"
            :data-off="isOff(l) ? 1 : 0">
            <div class="rhead"><b>{{ subName(l) ? subName(l) + ' → ' : '' }}{{ itemOf(l.stock_item_id)?.name }}</b>
              <span v-if="stillToCome(l) > 0" class="ox-pill bad" data-testid="receive-left">{{ t('kc.rv.left', { n: qtyNum(stillToCome(l)) }) }}</span>
              <span v-else-if="!isOff(l)" class="okt">✓ {{ t('kc.rv.ok') }}</span></div>
            <div class="flow"><span class="muted">{{ t('kc.rv.ordered', { n: l.ordered ?? '' }) }}</span><span class="muted">→</span>
              <span>{{ t('kc.rv.got') }} <b class="big" data-testid="receive-got">{{ qtyNum(inQty(l)) }}</b> {{ unitName(l) }}</span></div>
            <div class="chips">
              <span v-for="p in offPills(l)" :key="p.id" class="ox-pill plain" :class="p.kind" :data-testid="p.id">{{ p.text }}</span>
              <button type="button" class="btn small" data-testid="receive-off" @click="openOff(i)">{{ isOff(l) ? t('edit') : t('kc.rv.off') }}</button>
            </div>
            <small v-if="leftWhy(l)" class="muted">{{ leftWhy(l) }}</small>
            <label v-if="l.noPrice && !l.sub && !l.priced" class="field inl"><span class="small">{{ t('kc.rv.order_no_price') }}</span>
              <input v-model="l.price" type="number" min="0" step="any" :placeholder="t('kc.rv.price_per', { unit: unitName(l) })" data-testid="receive-price"
                @input="l.bad = false" /></label>
            <small v-else-if="showTotal && inQty(l) > 0" class="muted">{{ t('kc.rv.price_per', { unit: unitName(l) }) }} {{ money(toMinor(l.price), cur) }} ·
              {{ t('kc.rv.amount') }} {{ money(lineAmount(l), cur) }}</small>
            <div v-if="itemOf(l.stock_item_id)?.expiry && inQty(l) > 0" class="exp small" data-testid="receive-expiry">
              <select v-if="itemOf(l.stock_item_id)?.shelf_days != null" v-model="l.byMade" :aria-label="t('kc.ex.expires')">
                <option :value="false">{{ t('kc.ex.by_expiry') }}</option><option :value="true">{{ t('kc.ex.by_made') }}</option></select>
              <span v-else>{{ t('kc.ex.expires') }}</span>
              <input v-model="l.expires" type="date" :aria-label="l.byMade ? t('kc.ex.made') : t('kc.ex.expires')" data-testid="receive-expires" />
              <span v-if="itemOf(l.stock_item_id)?.shelf_days != null && !l.expires" class="muted">{{ t('kc.ex.auto', { n: itemOf(l.stock_item_id)!.shelf_days! }) }}</span>
            </div>
          </div>

          <!-- a line without an order, or corrected (效果图 05 左): named fields -->
          <div v-else class="card rcard" :class="{ bad: l.bad, ord: l.order_line }" data-testid="receive-line" :data-order-line="l.order_line">
            <div v-if="l.invoice" class="ivline small" data-testid="receive-invoice">
              <span v-if="!l.stock_item_id" class="ox-pill warn">{{ t('kc.iv.pick', { name: l.invoice }) }}</span>
              <template v-else><span class="muted">{{ t('kc.iv.on_note', { name: l.invoice }) }}</span>
                <span v-if="l.match" class="ox-pill info">{{ t('kc.iv.m.' + l.match) }}</span></template>
              <span v-if="unitWarn(l)" class="ox-pill warn" data-testid="receive-unit-check">{{ t('kc.iv.unit_check', { unit: l.unitText ?? '' }) }}</span>
            </div>
            <div class="rhead">
              <select v-model="l.stock_item_id" class="it" data-testid="receive-item" :disabled="!!l.order_line && !l.sub" @change="pick(l)">
                <option :value="0" disabled>{{ t('kc.it.pick') }}</option>
                <option v-for="x in items" :key="x.id" :value="x.id">{{ x.name }}</option></select>
              <span v-if="upOf(l)" class="ox-pill warn" data-testid="receive-up">{{ t('kc.rv.up_pill', { pct: upOf(l) }) }}</span>
              <span v-if="l.gift" class="ox-pill info" data-testid="receive-gift-pill">{{ t('kc.rv.gift_pill') }}</span>
              <span v-if="l.bad" class="ox-pill bad" data-testid="receive-noprice">{{ t('kc.rv.no_price') }}</span>
              <button v-if="!l.order_line" type="button" class="btn small danger" :aria-label="t('delete')" data-testid="receive-del" @click="f.lines.splice(i, 1)">×</button>
            </div>
            <div v-if="fix && l.order_line" class="ohead small">
              <span v-if="subName(l)" class="ox-pill info">{{ t('kc.b.r.sub_for', { name: subName(l) }) }}</span>
              <label class="check sub"><input v-model="l.sub" type="checkbox" data-testid="receive-sub"
                @change="!l.sub && (l.stock_item_id = l.orig ?? l.stock_item_id, l.unit_id = l.origUnit ?? 0)" />{{ t('kc.b.r.sub') }}</label>
            </div>
            <div class="fields" :class="{ two: !showTotal }">
              <label class="field"><span>{{ t('kc.rv.qty') }}</span>
                <span class="qu"><input v-model="l.qty" type="number" min="0" step="any" data-testid="receive-qty" />
                  <select v-model="l.unit_id" :aria-label="t('kc.rc.unit')" data-testid="receive-unit" @change="l.auto && (l.price = '', startPrice(l))">
                    <option :value="0">{{ itemOf(l.stock_item_id)?.unit ?? '' }}</option>
                    <option v-for="u in itemOf(l.stock_item_id)?.units ?? []" :key="u.id" :value="u.id">{{ u.name }}</option></select></span></label>
              <label class="field"><span>{{ t('kc.rv.price_per', { unit: unitName(l) || '—' }) }}</span>
                <input v-model="l.price" type="number" min="0" step="any" :disabled="l.gift" :class="{ warnf: upOf(l), badf: l.bad }"
                  :placeholder="l.order_line && !l.sub ? t('kc.b.r.price_order') : ''" data-testid="receive-price" @input="typed(l)" /></label>
              <label v-if="showTotal" class="field"><span>{{ t('kc.rv.amount') }}</span>
                <input :value="l.gift ? '0.00' : l.byAmount ? l.amount : (lineAmount(l) / 100).toFixed(2)" type="number" min="0" step="0.01" :disabled="l.gift"
                  data-testid="receive-amount" @input="l.amount = ($event.target as HTMLInputElement).value; l.byAmount = true; l.auto = false; l.bad = false" /></label>
            </div>
            <small v-if="hint(l)" class="hint" :class="hint(l)!.warn || upOf(l) ? 'warn-text' : 'muted'" data-testid="receive-last">{{ hint(l)!.text }}</small>
            <div v-if="fix && l.order_line" class="row rej small">
              <label class="field"><span class="muted">{{ t('kc.b.r.rejected') }}</span>
                <input v-model="l.rejected" type="number" min="0" step="any" data-testid="receive-rejected" /></label>
              <label v-if="!l.sub" class="field"><span class="muted">{{ t('kc.rv.o.short') }}</span>
                <input v-model="l.short" type="number" min="0" step="any" data-testid="receive-short-qty" /></label>
            </div>
            <label class="check gift small"><input v-model="l.gift" type="checkbox" data-testid="receive-gift" @change="giftTicked(l)" />
              <b>{{ t('kc.rv.gift') }}</b><span class="muted">{{ t('kc.rv.gift_hint') }}</span></label>
            <div v-if="itemOf(l.stock_item_id)?.expiry" class="exp small" data-testid="receive-expiry">
              <select v-if="itemOf(l.stock_item_id)?.shelf_days != null" v-model="l.byMade" :aria-label="t('kc.ex.expires')">
                <option :value="false">{{ t('kc.ex.by_expiry') }}</option><option :value="true">{{ t('kc.ex.by_made') }}</option></select>
              <span v-else>{{ t('kc.ex.expires') }}</span>
              <input v-model="l.expires" type="date" :aria-label="l.byMade ? t('kc.ex.made') : t('kc.ex.expires')" data-testid="receive-expires" />
              <span v-if="itemOf(l.stock_item_id)?.shelf_days != null && !l.expires" class="muted">{{ t('kc.ex.auto', { n: itemOf(l.stock_item_id)!.shelf_days! }) }}</span>
            </div>
          </div>
        </template>
        <div v-if="!byOrder" class="row between">
          <button v-if="f.lines.length < 100" type="button" class="btn small" data-testid="receive-add" @click="f.lines.push(blank())">＋ {{ t('kc.rc.add_line') }}</button>
        </div>
        <label class="field fee"><span>{{ t('kc.b.r.fee') }}</span>
          <input v-model="f.fee" type="number" min="0" step="0.01" data-testid="receive-fee" /></label>
        <StockPhotos v-if="!canRead && !byOrder" v-model="f.photos" :base="base" :label="t('kc.b.r.photos')" @error="e => error = e" @busy="b => shooting = b" />
        </div>

        <!-- the check before taking in, against an order (效果图 04 左) -->
        <div v-if="byOrder" v-show="step === 'check'" class="stack" data-testid="receive-check">
          <section v-if="okLines.length" class="card"><b>✓ {{ t('kc.rv.as_ordered', { n: okLines.length }) }}</b>
            <div v-for="l in okLines" :key="l.order_line" class="kv small"><span class="muted">{{ itemOf(l.stock_item_id)?.name }}</span><b>{{ n(inQty(l), l) }}</b></div></section>
          <section v-if="offLines.length" class="card offc" data-testid="receive-check-off"><b>⚠ {{ t('kc.rv.off_n', { n: offLines.length }) }}</b>
            <div v-for="l in offLines" :key="l.order_line" class="kv small"><span class="muted">{{ subName(l) || itemOf(l.stock_item_id)?.name }}</span>
              <span><span>{{ t('kc.rv.ordered', { n: l.ordered ?? '' }) }} · {{ t('kc.rv.got') }} <b>{{ n(inQty(l), l) }}</b></span>
                <span class="chips"><span v-for="p in offPills(l)" :key="p.id" class="ox-pill plain" :class="p.kind">{{ p.text }}</span></span></span></div></section>
          <section v-if="anyLeft" class="card" data-testid="receive-rest"><b>{{ t('kc.rv.rest') }}</b>
            <label class="check"><input v-model="f.close" type="radio" :value="false" data-testid="receive-keep" />{{ t('kc.rv.rest_keep') }}</label>
            <label class="check"><input v-model="f.close" type="radio" :value="true" data-testid="receive-close" />{{ t('kc.rv.rest_close') }}</label>
            <small class="muted">{{ t('kc.rv.rest_hint') }}</small></section>
          <section class="card">
            <div class="row"><b>📷 {{ t('kc.rv.note') }}</b>
              <span v-if="f.photos.length" class="okt small">✓ {{ t('kc.rv.note_done') }}</span>
              <span v-else-if="noteMust" class="ox-pill bad" data-testid="receive-note-must">{{ t('kc.rv.note_must') }}</span></div>
            <StockPhotos v-model="f.photos" :base="base" :label="''" @error="e => error = e" @busy="b => shooting = b" />
          </section>
        </div>

        <b v-if="showTotal && step !== 'edit' || showTotal && !byOrder" class="total" data-testid="receive-total">{{ t('kc.rc.total', { amount: money(total, cur) }) }}</b>
        <section v-if="canPay && (step === 'check' || !byOrder)" class="paybox" data-testid="receive-pay">
          <label class="check"><input v-model="pay.on" type="checkbox" data-testid="receive-pay-on" /><b>{{ t('kc.b.p.on_spot') }}</b>
            <span class="small muted">{{ t('kc.b.p.on_spot_hint') }}</span></label>
          <div v-if="pay.on" class="grid3">
            <select v-model="pay.way" :aria-label="t('kc.b.p.way')" data-testid="receive-pay-way">
              <option v-for="w in PAY_WAYS" :key="w" :value="w">{{ t('kc.b.p.w.' + w) }}</option></select>
            <input v-model="pay.amount" type="number" min="0" step="0.01" :placeholder="(total / 100).toFixed(2)" :aria-label="t('kc.b.p.amount')" data-testid="receive-pay-amount" />
            <input v-if="pay.way === 'bank'" v-model="pay.ref" maxlength="60" :placeholder="t('kc.b.p.ref')" data-testid="receive-pay-ref" />
            <small class="muted full">{{ t('kc.b.p.w_hint.' + pay.way) }}</small>
          </div>
        </section>
        <!-- a workbench person paying a cash supplier from the drawer (效果图 05 左) -->
        <section v-if="drawer" class="paybox drawer" data-testid="receive-drawer">
          <b>💵 {{ t('kc.rv.pay_head', { name: supName, amount: money(total, cur) }) }}</b>
          <template v-if="drawerOk">
            <label class="check"><input v-model="pay.on" type="checkbox" data-testid="receive-pay-on" />
              <b>{{ t('kc.rv.pay_me', { amount: money(total, cur) }) }}</b></label>
            <template v-if="pay.on">
              <StockPhotos v-model="pay.photos" :base="base" :max="2" :label="t('kc.rv.pay_receipt')" @error="e => error = e" @busy="b => shooting = b" />
              <small class="muted">{{ t('kc.rv.pay_hint', { limit: money(limit, cur) }) }}</small>
            </template>
          </template>
          <small v-else-if="total > limit" class="warn-text" data-testid="receive-pay-big">{{ t('kc.rv.pay_big', { limit: money(limit, cur) }) }}</small>
        </section>
        <span v-if="totalCheck" class="small total" :class="noteTotal === total ? 'muted' : 'bad-text'" data-testid="invoice-total">{{ totalCheck }}</span>
        <p v-if="f.lines.some(l => l.invoice)" class="small muted">{{ t('kc.iv.remember') }}</p>
        </template>
      </div>
      <div class="sheet-foot row">
        <template v-if="step === 'done'">
          <button type="button" class="btn primary grow" data-testid="receive-done-ok" @click="posted && emit('done', posted)">{{ t('kc.rv.done_ok') }}</button>
        </template>
        <template v-else-if="byOrder && step === 'edit'">
          <button v-if="!offLines.length" type="button" class="btn grow" data-testid="receive-all" @click="toCheck">{{ t('kc.rv.all') }}</button>
          <button v-else type="button" class="btn grow" @click="emit('close')">{{ t('cancel') }}</button>
          <button class="btn primary grow" data-testid="receive-next">{{ t('kc.rv.next') }}</button>
        </template>
        <template v-else>
          <button v-if="byOrder" type="button" class="btn grow" data-testid="receive-back" @click="step = 'edit'; error = ''">{{ t('kc.rv.back') }}</button>
          <button v-else type="button" class="btn grow" @click="emit('close')">{{ t('cancel') }}</button>
          <button class="btn primary grow" :disabled="busy || shooting" data-testid="receive-post">{{ postText }}</button>
        </template>
      </div>
    </form>
  </div>

    <!-- "不对" (效果图 03 右): what is off of one line -->
    <div v-if="off && offLine" class="sheet-mask top" @click.self="off = null">
      <div class="sheet center" data-testid="receive-off-sheet">
        <div class="sheet-head"><h2>{{ t('kc.rv.sheet', { name: origName(offLine), n: offLine.ordered ?? '' }) }}</h2></div>
        <div class="sheet-body stack">
          <div v-if="off.error" class="banner bad" data-testid="receive-off-error">{{ off.error }}</div>
          <section v-if="!off.sub" class="opt" :class="{ on: off.short }">
            <label class="check"><input v-model="off.short" type="checkbox" data-testid="receive-off-short" @change="shortTicked" />
              <b>{{ t('kc.rv.o.short') }}</b><span class="small muted">{{ t('kc.rv.o.short_hint') }}</span></label>
            <div v-if="off.short" class="stepper"><span class="small muted">{{ t('kc.rv.delivered') }}</span>
              <button type="button" class="btn" @click="bump('came', -1)">−</button>
              <input v-model="off.came" type="number" min="0" step="any" data-testid="receive-came" />
              <button type="button" class="btn" @click="bump('came', 1)">＋</button>
              <span class="small muted">{{ offUnit }}<template v-if="toMilli(off.came) < (offLine.left ?? 0)"> · {{ t('kc.rv.less', { n: qtyNum((offLine.left ?? 0) - toMilli(off.came)) }) }}</template></span></div>
          </section>
          <section class="opt" :class="{ on: off.reject }">
            <label class="check"><input v-model="off.reject" type="checkbox" data-testid="receive-off-reject" />
              <b>{{ t('kc.rv.o.reject') }}</b><span class="small muted">{{ t('kc.rv.o.reject_hint') }}</span></label>
            <template v-if="off.reject">
              <div class="stepper"><span class="small muted">{{ t('kc.rv.reject_n') }}</span>
                <button type="button" class="btn" @click="bump('rejected', -1)">−</button>
                <input v-model="off.rejected" type="number" min="0" step="any" data-testid="receive-rejected" />
                <button type="button" class="btn" @click="bump('rejected', 1)">＋</button>
                <span class="small muted">{{ offUnit }}</span></div>
              <div class="chips">
                <button v-for="r in reasons" :key="r" type="button" class="chip" :class="{ on: off.reason === r }" data-testid="receive-reason" :data-reason="r"
                  @click="off.reason = r">{{ reasonText(r) }}</button></div>
              <StockPhotos v-model="off.rphotos" :base="base" :label="t('kc.rv.reject_photo')" @error="e => off && (off.error = e)" @busy="b => shooting = b" />
              <small v-if="off.rphotos.length" class="okt small">✓ {{ t('kc.rv.note_done') }} · {{ off.rphotos.length }}</small>
            </template>
          </section>
          <section class="opt" :class="{ on: off.sub }">
            <label class="check"><input v-model="off.sub" type="checkbox" data-testid="receive-sub" @change="subTicked" />
              <b>{{ t('kc.rv.o.sub') }}</b><span class="small muted">{{ t('kc.rv.o.sub_hint') }}</span></label>
            <template v-if="off.sub">
              <select v-model="off.item" data-testid="receive-sub-item" @change="subPicked">
                <option :value="0" disabled>{{ t('kc.it.pick') }}</option>
                <option v-for="x in items.filter(x => x.id !== offLine?.orig)" :key="x.id" :value="x.id">{{ x.name }}</option></select>
              <div class="stepper"><span class="small muted">{{ t('kc.rv.delivered') }}</span>
                <input v-model="off.came" type="number" min="0" step="any" data-testid="receive-came" />
                <select v-model="off.unit" :aria-label="t('kc.rc.unit')">
                  <option :value="0">{{ itemOf(off.item)?.unit ?? '' }}</option>
                  <option v-for="u in itemOf(off.item)?.units ?? []" :key="u.id" :value="u.id">{{ u.name }}</option></select></div>
            </template>
          </section>
          <section v-if="!off.sub" class="opt" :class="{ on: off.priced }">
            <label class="check"><input v-model="off.priced" type="checkbox" data-testid="receive-off-price" />
              <b>{{ t('kc.rv.o.price') }}</b><span class="small muted">{{ t('kc.rv.o.price_hint') }}</span></label>
          </section>
          <label v-if="off.priced || off.sub || offLine.noPrice" class="field"><span>{{ t('kc.rv.price_per', { unit: offUnit || '—' }) }}</span>
            <input v-model="off.price" type="number" min="0" step="any" data-testid="receive-off-price-input" /></label>
          <div class="banner info small" data-testid="receive-off-sum">{{ offSum }}</div>
        </div>
        <div class="sheet-foot row">
          <button type="button" class="btn grow" @click="off = null">{{ t('cancel') }}</button>
          <button type="button" class="btn primary grow" :disabled="shooting" data-testid="receive-off-ok" @click="offDone">{{ t('kc.rv.ok_btn') }}</button>
        </div>
      </div>
    </div>
</template>

<style scoped>
.stack { display: grid; gap: 10px; }
.grid2 { display: grid; grid-template-columns: 1fr 1fr; gap: 0 12px; }
.grid2 .field select + input { margin-top: 6px; }
.card { border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; display: grid; gap: 6px; background: #fff; }
.rcard.off { border-color: #f0b27a; background: #fffaf5; }
.rcard.bad { border-color: var(--brand); }
.okc { background: var(--ok-soft); border-color: transparent; color: var(--ok); }
.offc { border-color: #f0b27a; }
.rhead { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.rhead > b, .rhead .it { flex: 1; min-width: 0; }
.okt { color: var(--ok); font-weight: 600; }
.flow { display: flex; gap: 10px; align-items: baseline; flex-wrap: wrap; }
.big { font-size: 20px; }
.chips { display: flex; gap: 6px; flex-wrap: wrap; align-items: center; }
.fields { display: grid; grid-template-columns: 1.3fr 1fr 1fr; gap: 8px; }
.fields.two { grid-template-columns: 1.3fr 1fr; }
.fields .field { margin: 0; }
.qu { display: flex; gap: 4px; }
.qu input { min-width: 0; flex: 1; }
.qu select { width: auto; max-width: 45%; }
.warnf { border-color: #e7a33e !important; }
.badf { border-color: var(--brand) !important; }
.warn-text { color: #a15c07; }
.inl { margin: 0; }
.inl input { max-width: 200px; }
.kv { display: grid; grid-template-columns: minmax(80px, 30%) 1fr; gap: 8px; align-items: start; }
.kv > span:last-child { display: grid; gap: 4px; }
.gift { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.ivline { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.ivbox { border: 1px dashed var(--line); border-radius: 12px; padding: 10px 12px; display: grid; gap: 6px; }
.ivbox p { margin: 0; }
.ivgo { gap: 10px; align-items: center; flex-wrap: wrap; }
.bad-text { color: var(--brand); }
.exp { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.exp select, .exp input { width: auto; }
.ohead { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.ohead .sub { margin-inline-start: auto; }
.rej { gap: 10px; }
.rej .field { margin: 0; }
.rej input { width: 90px; }
.fee input { max-width: 160px; }
.total { justify-self: end; }
.paybox { border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; display: grid; gap: 8px; }
.paybox.drawer { background: #fffbf0; border-color: #f2d48a; }
.paybox .check { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.grid3 { display: grid; grid-template-columns: 1fr 1fr 1fr; gap: 6px; }
.grid3 .full { grid-column: 1 / -1; }
.sheet.wide { max-width: 760px; }
.sheet-mask.top { z-index: 70; }
.opt { border: 1px solid var(--line); border-radius: 12px; padding: 10px 12px; display: grid; gap: 8px; }
.opt.on { border-color: #f0b27a; background: #fffaf5; }
.opt .check { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.stepper { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.stepper input { width: 90px; text-align: center; font-size: 18px; font-weight: 700; }
.stepper select { width: auto; }
.chip { border: 1px solid var(--line); background: #fff; border-radius: 999px; padding: 5px 12px; cursor: pointer; font-size: 14px; }
.chip.on { border-color: var(--brand); color: var(--brand); background: var(--pink); }
.rpage { position: fixed; inset: 0; z-index: 60; background: #f7f4ee; overflow: auto; padding: 14px 20px 40px; display: grid; gap: 12px;
  align-content: start; }
.rp-head { display: flex; justify-content: space-between; align-items: center; gap: 12px; flex-wrap: wrap; }
.rp-title { display: flex; align-items: center; gap: 10px; }
.rp-title h2 { margin: 0; font-size: 18px; }
.rp-acts { display: flex; align-items: center; gap: 10px; }
.rp-acts kbd { font-size: 11px; opacity: .8; margin-inline-start: 4px; }
.seg { display: inline-flex; border: 1px solid var(--line); border-radius: 8px; overflow: hidden; background: #fff; }
.seg button { border: 0; background: transparent; color: var(--ink); padding: 5px 12px; border-radius: 0; cursor: pointer; font: inherit; }
.seg button.on { background: #c8102e; color: #fff; }
.rp-fields { display: grid; grid-template-columns: repeat(auto-fill, minmax(200px, 1fr)); gap: 8px 14px; background: #fff; border: 1px solid var(--line);
  border-radius: 10px; padding: 10px 14px; }
.rp-fields .field { margin: 0; }
.rp-fields .sup { display: block; padding: 6px 0; }
.rp-fields .photos { grid-column: span 2; }
.rp-body { display: grid; grid-template-columns: minmax(0, 1fr) 280px; gap: 14px; align-items: start; }
.rp-main { display: grid; gap: 10px; }
.rp-sum { display: flex; align-items: center; gap: 16px; justify-content: flex-end; flex-wrap: wrap; }
.rp-sum .tools { margin-inline-end: auto; display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.rp-draft { display: flex; align-items: center; gap: 10px; }
.rp-draft span { flex: 1; }
.rp-side .prices { display: grid; gap: 2px; }
.rp-sum .field { display: flex; align-items: center; gap: 6px; }
.rp-sum .field input { width: 110px; }
.rp-side { display: grid; gap: 10px; position: sticky; top: 0; }
.rp-side .card { gap: 6px; }
.rp-side .keys { margin: 0; line-height: 1.6; }
.wline { text-align: start; border: 0; background: transparent; padding: 3px 0; cursor: pointer; font: inherit; font-size: 13px; }
.wline.bad { color: var(--brand); }
.wline.warn { color: #a15c07; }
.wline:hover { text-decoration: underline; }
.rp-done { max-width: 640px; }
.hd { gap: 8px; align-items: center; }
.hd h2 { margin: 0; }
@media (max-width: 640px) {
  .grid2 { grid-template-columns: 1fr; }
  .fields { grid-template-columns: 1fr 1fr; }
  .fields .field:first-child { grid-column: 1 / -1; }
}
</style>
