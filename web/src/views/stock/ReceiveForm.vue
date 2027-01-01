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
// supplier's note photographed on a phone fills a receipt without an order
// (docs/INVOICE_SCAN_DESIGN.md v0.2): what is marked is looked at, each line
// beside its part of the photo, before the goods are taken in; a discount or
// tax below the lines is shared into them. Against an order the note says
// how many came of each line (one counts them still), what is not on the
// note and what is not on the order; a note read without an order may be
// taken in against its supplier's order due today (§8). A staff purchase (一并入库, §9.7) has no supplier.
// On a computer in the back office the same receipt is a whole page with a
// grid (docs/INVENTORY_FORM_DESIGN.md §14): a head, one line a row, the
// totals, what to look at on the right, sent with Ctrl+Enter; the cards are
// a tap away and the choice is kept.
import { computed, onMounted, reactive, ref, watch as follow } from 'vue'
import { latest } from '../../retry'
import { ApiError, get, newKey, post } from '../../api'
import { money, t, toMinor } from '../../i18n'
import { finePrice, haveOf, MILLI, qtyNum, scanned, stockError, toMilli, type StockDoc, type StockItem, type StockOverview, unitLabel } from '../../stock'
import { amountBig, leftOf, PAY_WAYS, supplierName, type PayWay, type StaffPurchase, type Supplier } from '../../stockBuy'
import { dearer, reasonText, REJECT_CODES, unitPrice, type LastPrice } from '../../stockReceive'
import { ownPrice, priceIn } from '../../receivePrice'
import StockPhotos from './StockPhotos.vue'
import StockGrid from './StockGrid.vue'
import '../../stockExpiry'
import { type NoteDup, type NoteLine, type NoteLook, type NoteOrder, type StockNote } from '../../stockNotes'
import { spread } from '../../noteSpread'
import NoteBox from './NoteBox.vue'
import NotePic from './NotePic.vue'
import { gridPrefer, setGridPrefer, useWide, type Cell, type GridCol } from '../../grid'
import { sendAgain, sentBefore, sentGone, sentNo, sentSame } from '../../stockGridMore'
import { useGridTools } from '../../stockGridTools'
import StockPick from './StockPick.vue'
import StockPaste from './StockPaste.vue'
import StockItemForm from './StockItemForm.vue'
import StockPage from './StockPage.vue'
import TplBar from './TplBar.vue'
import { can } from '../../session'
import { differs, fillQty, keepAsSent, offerTemplate, type StockTemplate, type TemplateFill, type TplUsed } from '../../stockTemplates'

// canNew: a new stock item may be made from the grid (inventory.manage)
// tpl: a template to fill at once (a checklist item's, docs/INVENTORY_FORM_DESIGN.md §13.6)
// start: a stock item scanned (扫一扫, §12): the first line, in the unit its code names
const props = defineProps<{ overview: StockOverview; base: string; cur: string; work?: boolean; order?: StockDoc | null; fix?: StockDoc | null; canNew?: boolean
  tpl?: number | null; start?: { id: number; unit: number | null } | null }>()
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
  // put by a template (blank there: not a line to mind)
  tpl?: boolean
  // read off a supplier's note (docs/INVOICE_SCAN_DESIGN.md §6): its line there, what of it is still to be
  // looked at, whether nothing was, left out (这行不入库), so many of the line's unit in one of the note's
  nl?: NoteLine; look?: NoteLook[]; plain?: boolean; skip?: boolean; ratio?: string
  // against an order (§8): the note's amount (cents) for nQty (thousandths of
  // the line's unit), so much less for fewer; an order line not on the note;
  // a note's line not on the order
  nAmt?: number | null; nQty?: number; missing?: boolean; extra?: boolean
}
const blank = (): Line => ({ stock_item_id: 0, unit_id: 0, qty: '', price: '', amount: '', byAmount: false, rejected: '', sub: false,
  expires: '', byMade: false, came: '', priced: false, orderPrice: '', short: '', reason: '', rphotos: [], gift: false, auto: false, bad: false })
// supplier_id −1: a staff purchase (request_id)
const f = reactive({ supplier: '', supplier_id: 0, request_id: 0, note: '', fee: '', photos: [] as number[], lines: [] as Line[], close: false })
const pay = reactive({ on: false, way: 'cash' as PayWay, amount: '', ref: '', photos: [] as number[] })
let key = newKey()
// the document in the books under this key when what is on the page is not what was sent then ('' none)
let sentAs = ''
const error = ref('')
const busy = ref(false)
const shooting = ref(false)
const items = computed(() => props.overview.items)
const itemOf = (id: number) => items.value.find(x => x.id === id)
const suppliers = ref<Supplier[]>([])
// the order taken in against: given, or chosen for a note read without one (§8)
const ord = ref<StockDoc | null>(props.order ?? null)
const against = computed(() => ord.value)
// against an order, a new receipt: the cards, a check, what came of it
const byOrder = computed(() => !!ord.value && !props.fix)
const step = ref<'edit' | 'check' | 'done'>('edit')
const priceText = (p: number | undefined | null) => p == null ? '' : String(p / 100)

function fill() {
  const o = ord.value
  const x = props.fix
  if (o) {
    f.supplier_id = o.supplier_id ?? 0
    f.lines = o.lines.filter(l => leftOf(l) > 0).map(l => ({
      ...blank(), stock_item_id: l.stock_item_id, unit_id: l.unit_id ?? 0, qty: qtyNum(leftOf(l)), order_line: l.id, orig: l.stock_item_id, origUnit: l.unit_id ?? 0,
      ordered: `${qtyNum(l.unit_qty)} ${unitLabel(l.unit_name)}`, price: priceText(l.price), orderPrice: priceText(l.price),
      left: leftOf(l), came: qtyNum(leftOf(l)), noPrice: !!l.no_price,
    }))
    for (const l of f.lines) if (l.noPrice) l.price = ''
  } else if (x) {
    f.supplier_id = x.supplier_id ?? 0
    f.supplier = x.supplier_id ? '' : x.supplier_name
    f.note = x.note
    f.fee = x.fee ? String(x.fee / 100) : ''
    // back into the line's unit by the unit's own size: a line none of which
    // was taken in (all refused or short) has no quantities to go by, and
    // was dropped (review 5b80f72 F05a-3)
    const inUnit = (n: number | undefined, l: { stock_item_id: number; unit_id?: number | null; unit_qty: number; qty: number }) => {
      if (!n) return ''
      const fac = itemOf(l.stock_item_id)?.units.find(u => u.id === l.unit_id)?.factor
      return qtyNum(Math.round(fac ? n * MILLI / fac : l.qty > 0 ? n * l.unit_qty / l.qty : n))
    }
    // a line that came as something else goes back, when unticked, to the
    // ordered item in the order line's unit, else its buying unit: never the
    // unit of what came instead (review 5b80f72 F05a-15). The order line's
    // unit comes with the receipt line (order_unit_id): a correction has no
    // order open, so looking in it always fell through to the buying unit,
    // and 24 瓶 ordered went back as 24 箱 (review 21f1e0c F05a+F05b-6); 0 is
    // the base unit, not "unknown" (review d70f746 B04…B08-3).
    const subUnit = (item: number, line?: number, unit?: number | null) => {
      if (unit === 0 || (unit && itemOf(item)?.units.some(u => u.id === unit))) return unit
      const ol = line ? ord.value?.lines.find(z => z.id === line) : undefined
      if (ol && ol.stock_item_id === item) return ol.unit_id ?? 0
      return itemOf(item)?.units.find(u => u.buy_default)?.id ?? 0
    }
    f.lines = x.lines.map(l => ({
      ...blank(), stock_item_id: l.stock_item_id, unit_id: l.unit_id ?? 0, qty: qtyNum(l.unit_qty), order_line: l.order_line,
      orig: l.sub_for ?? l.stock_item_id, origUnit: l.sub_for ? subUnit(l.sub_for, l.order_line, l.order_unit_id) : l.unit_id ?? 0, sub: !!l.sub_for, rejected: inUnit(l.rejected, l), short: inUnit(l.short, l),
      reason: l.reject_reason ?? '', rphotos: l.photos ?? [], gift: !!l.gift,
      price: l.gift ? '' : l.price != null ? priceText(l.price) : '', amount: !l.gift && l.price == null && l.amount != null ? String(l.amount / 100) : '',
      byAmount: !l.gift && l.price == null && l.amount != null, expires: l.expires_on ?? '', invoice: l.invoice_name || undefined,
    }))
  }
  if (!f.lines.length) f.lines.push(blank())
}
fill()
// its price comes with the others' (loadPrices)
if (!ord.value && !props.fix && props.start) {
  const it = props.overview.items.find(x => x.id === props.start!.id)
  f.lines[0].stock_item_id = props.start.id
  f.lines[0].unit_id = props.start.unit ?? (it?.units.find(u => u.buy_default) ?? it?.units[0])?.id ?? 0
}
// ---- from a template or the last one (docs/INVENTORY_FORM_DESIGN.md §13.5): goods in without an order ----
const used = ref<TplUsed | null>(null)
const bar = ref(!ord.value && !props.fix)
const tplNote = ref('')
const tplKeeper = computed(() => !props.work && can('inventory.manage'))
async function useFill(x: TemplateFill, tpl: StockTemplate | null) {
  if (f.lines.some(l => l.stock_item_id) && !confirm(t('kc.tp.replace'))) return
  f.supplier_id = x.supplier_id ?? 0
  f.supplier = x.supplier_id ? '' : x.supplier_name
  const on = x.lines.filter(l => !l.off && itemOf(l.stock_item_id))
  f.lines = on.map(l => {
    const line: Line = { ...blank(), stock_item_id: l.stock_item_id, tpl: true }
    pick(line)
    line.unit_id = l.unit_id ?? 0
    line.qty = fillQty(l)
    return line
  })
  if (!f.lines.length) f.lines.push(blank())
  const off = x.lines.length - on.length
  used.value = { tpl, fill: x }
  bar.value = false
  tplNote.value = [tpl ? t('kc.tp.used', { name: tpl.name }) : x.from ? t('kc.tp.last_from', { no: x.from }) : '', off ? t('kc.tp.off', { n: off }) : '']
    .filter(Boolean).join(' · ')
  supplierPicked()
}
const keepTpl = ref(false)
const tplDiffers = computed(() => !!used.value?.tpl && tplKeeper.value && differs('receive', f.lines, used.value.tpl, itemOf))
const blankN = computed(() => f.lines.filter(l => l.stock_item_id && l.tpl && !(toMilli(l.qty) > 0)).length)
const lastAsk = () => ({ supplier_id: f.supplier_id > 0 ? f.supplier_id : null, supplier: f.supplier_id ? '' : f.supplier.trim() })
const purchases = ref<StaffPurchase[]>([])
onMounted(async () => {
  try { suppliers.value = (await get<{ suppliers: Supplier[] }>(`${props.base}/stock/suppliers`)).suppliers } catch { /* free text only */ }
  if (!ord.value && !props.fix) {
    try { purchases.value = (await get<{ purchases: StaffPurchase[] }>(`${props.base}/stock/staff-purchases`)).purchases } catch { /* none */ }
  }
  if (ord.value) pay.on = canPay.value && picked.value?.terms === 'cash'
  await loadPrices()
})
const picked = computed(() => suppliers.value.find(s => s.id === (f.supplier_id > 0 ? f.supplier_id : ord.value?.supplier_id)))
// paid on the spot in the back office: who may pay, a supplier picked, not a
// correction; on for a supplier paid on the spot (现结)
const canPay = computed(() => !!props.overview.can_pay && !props.work && !props.fix && (f.supplier_id > 0 || !!ord.value?.supplier_id))
// a workbench person paying a cash supplier from the drawer (§6, W53):
// goods without an order, all of it, up to their limit
const drawer = computed(() => !!props.work && !props.fix && !ord.value && !!props.overview.pay_limit && f.supplier_id > 0 &&
  picked.value?.terms === 'cash')
const limit = computed(() => props.overview.pay_limit ?? 0)
const drawerOk = computed(() => drawer.value && total.value > 0 && total.value <= limit.value)
function supplierPicked() {
  pay.on = canPay.value && picked.value?.terms === 'cash'
  if (f.supplier_id === -1 && purchases.value.length === 1) f.request_id = purchases.value[0].id
  void loadPrices()
}
const supName = computed(() => supplierName(suppliers.value.find(s => s.id === f.supplier_id) ?? (ord.value ? { name: ord.value.supplier_name, market: ord.value.market } : null)))

// the price a line starts from (§6): this supplier's last, else the store's
const lastPrices = ref(new Map<number, LastPrice>())
// the prices of the supplier asked last only: one asked before that coming
// back later does not fill the lines (review 5b80f72 F05a-13)
const priceTurn = latest()
async function loadPrices() {
  const sup = f.supplier_id > 0 ? f.supplier_id : ord.value?.supplier_id ?? 0
  const mine = priceTurn.next()
  try {
    const r = await get<{ prices: LastPrice[] }>(`${props.base}/stock/last-prices${sup > 0 ? `?supplier_id=${sup}` : ''}`)
    if (!mine()) return
    lastPrices.value = new Map(r.prices.map(p => [p.stock_item_id, p]))
  } catch {
    if (!mine()) return
    lastPrices.value = new Map()
  }
  for (const l of f.lines) startPrice(l)
}
const unitOf = (l: Line) => itemOf(l.stock_item_id)?.units.find(u => u.id === l.unit_id)
const factorOf = (l: Line) => unitOf(l)?.factor ?? MILLI
const unitName = (l: Line) => unitLabel(unitOf(l)?.name ?? itemOf(l.stock_item_id)?.unit)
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
  // an order line at the note's amount (Q3): for fewer taken in, so much less
  if (l.nAmt != null && l.nQty) return inQty(l) === l.nQty ? l.nAmt : Math.round(inQty(l) * l.nAmt / l.nQty)
  return Math.round(inQty(l) / MILLI * toMinor(priceIn(byOrder.value, l)))
}
const total = computed(() => f.lines.reduce((s, l) => s + (l.stock_item_id && !l.skip ? lineAmount(l) : 0), 0) + toMinor(f.fee) + adjust.value)
// against an order on the workbench the prices are the order's, unseen
const showTotal = computed(() => !(props.work && against.value))
const fine = (cents: number) => finePrice(Math.round(cents * 1000), props.cur)
// the price per unit a line comes at, cents
const priceOf = (l: Line) => l.byAmount ? (inQty(l) > 0 ? toMinor(l.amount) * MILLI / inQty(l) : 0) : toMinor(priceIn(byOrder.value, l))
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
  if (o.sub) return unitLabel(itemOf(o.item)?.units.find(u => u.id === o.unit)?.name ?? itemOf(o.item)?.unit)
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
  // the note's amount stays while its price is left as it was
  if (l.nAmt != null && (o.sub || o.priced !== l.priced || o.priced && o.price !== l.price)) l.nAmt = null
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

// ---- 拍票据 (docs/INVOICE_SCAN_DESIGN.md v0.2, 效果图 02–06): goods in, with an order or without ----
const canRead = computed(() => !!props.overview.invoice_read && !props.fix)
const note = ref<StockNote | null>(null)
const noteNo = ref('')
// below the note's lines (§7.3): taken off the whole note, tax added; shared into the lines (KC17)
const disc = ref('')
const tax = ref('')
// another note of a number taken in already, said by an owner or a manager (Q5)
const dupOk = ref(false)
const showOk = ref(false)
const viewer = ref<number | null>(null)
const adjust = computed(() => note.value ? toMinor(tax.value) - toMinor(disc.value) : 0)
function noteLine(x: NoteLine): Line {
  const l: Line = { ...blank(), stock_item_id: x.stock_item_id, unit_id: x.unit_id ?? 0, gift: x.gift, invoice: x.name.slice(0, 80),
    unitText: x.unit_text, nl: x, look: [...x.look], plain: !x.look.length, ratio: qtyNum(x.ratio || MILLI) }
  l.qty = qtyNum(x.stock_item_id ? x.unit_qty : x.qty)
  // the line's amount as on the note (Q3); with a price and none, so many at the price
  const amt = x.amount ?? (x.price != null ? Math.round(x.qty * x.price / MILLI) : null)
  if (!x.gift && amt != null) { l.amount = (amt / 100).toFixed(2); l.byAmount = true }
  return l
}
// a note read fills the receipt: what is to be looked at first, lines typed before kept
function useNote(n: StockNote) {
  error.value = ''
  note.value = n
  noteNo.value = n.no.slice(0, 40)
  dupOk.value = false; showOk.value = false
  dupAt.value = n.dup ? { d: n.dup, no: n.no } : null
  if (n.fee) f.fee = (n.fee / 100).toFixed(2)
  disc.value = n.discount ? (n.discount / 100).toFixed(2) : ''
  tax.value = n.tax && !n.tax_in ? (n.tax / 100).toFixed(2) : ''
  if (byOrder.value) { noteOnOrder(n); return }
  if (n.supplier_id) { f.supplier_id = n.supplier_id; f.supplier = '' } else if (!f.supplier_id && !f.supplier.trim() && n.supplier) f.supplier = n.supplier.slice(0, 60)
  askOrder.value = n.order ?? null
  const kept = f.lines.filter(l => !l.nl && l.stock_item_id && (toMilli(l.qty) > 0 || l.price))
  const lines = n.lines.map(noteLine)
  f.lines = [...lines.filter(l => !l.plain), ...lines.filter(l => l.plain), ...kept].slice(0, 100)
  if (!f.lines.length) f.lines.push(blank())
  bar.value = false
  void loadPrices()
}
function dropNote() {
  note.value = null
  noteNo.value = ''; disc.value = ''; tax.value = ''; dupOk.value = false; dupAt.value = null; askOrder.value = null
  if (byOrder.value) { fill(); return }
  f.lines = f.lines.filter(l => !l.nl)
  if (!f.lines.length) f.lines.push(blank())
}
// so many thousandths of a unit (null: the base) of a stock item, in another of its units
const unitFactor = (item: number, unit: number | null) => itemOf(item)?.units.find(u => u.id === unit)?.factor ?? MILLI
// a note against an order (§8, 效果图 06): each order line takes what the note
// says came of it, at the note's amount (an order price within ₱0.05 is not
// another price); a line not on the note came 0; a line of the note not on
// the order is asked about (收下 / 不要). One counts the goods still.
function noteOnOrder(n: StockNote) {
  fill()
  const taken = new Set<number>()
  for (const l of f.lines) {
    if (!l.order_line) continue
    const k = n.lines.findIndex((x, i) => !taken.has(i) && x.stock_item_id > 0 && x.stock_item_id === l.stock_item_id)
    if (k < 0) { l.came = '0'; l.missing = true; continue }
    taken.add(k)
    const x = n.lines[k]
    const q = Math.round(x.unit_qty * unitFactor(x.stock_item_id, x.unit_id) / unitFactor(l.stock_item_id, l.unit_id || null))
    l.came = qtyNum(q); l.nl = x; l.gift = x.gift
    // the stock item is the order's: what is left to look at is the unit and the numbers
    l.look = x.look.filter(y => y === 'unit' || y === 'num')
    l.plain = !l.look.length
    const amt = x.amount ?? (x.price != null ? Math.round(x.qty * x.price / MILLI) : null)
    if (x.gift || amt == null || q <= 0) continue
    l.nAmt = amt; l.nQty = q
    const per = (amt * MILLI / q / 100).toFixed(2)
    if (l.noPrice) { l.price = per; continue }
    if (Math.abs(amt - Math.round(q / MILLI * toMinor(l.orderPrice))) > 5) { l.priced = true; l.price = per }
  }
  const extra = n.lines.filter((x, i) => !taken.has(i)).map(x => {
    const l = noteLine(x)
    l.extra = true; l.look = [...(l.look ?? []), 'extra']; l.plain = false
    return l
  })
  f.lines = [...f.lines, ...extra].slice(0, 100)
  if (extra.length) void loadPrices()
}
// read without an order, from a supplier with an order due (§8): taken in against it
const askOrder = ref<NoteOrder | null>(null)
async function takeOrder() {
  const o = askOrder.value
  const n = note.value
  if (!o || !n) return
  error.value = ''
  try {
    const d = (await get<{ docs: StockDoc[] }>(`${props.base}/stock/orders?open=1`)).docs.find(x => x.id === o.id)
    askOrder.value = null
    if (!d) { error.value = t('kc.nt.o.gone'); return }
    ord.value = d
    bar.value = false; used.value = null; tplNote.value = ''
    pay.on = canPay.value && picked.value?.terms === 'cash'
    useNote(n)
  } catch (e) { error.value = stockError(e) }
}
// read, it could not be: its photos stay on the receipt to fill it in by hand
function notePhotos(ids: number[]) { f.photos = [...f.photos, ...ids.filter(id => !f.photos.includes(id))].slice(0, 3) }
// a stock item chosen for a note's line is what it was to be looked at for
function itemChosen(l: Line) {
  if (l.look) l.look = l.look.filter(x => x !== 'choose' && x !== 'pick')
}
// "看过了，对" / "是鲜奶": the whole line looked at
function lookedAt(l: Line) { if (l.stock_item_id) l.look = [] }
// 1 of the note's unit is so many of the line's: the quantity follows
function ratioSet(l: Line) { if (l.nl && toMilli(l.ratio ?? '') > 0) l.qty = qtyNum(Math.round(l.nl.qty * toMilli(l.ratio ?? '') / MILLI)) }
const lookLeft = computed(() => f.lines.filter(l => l.nl && !l.skip && l.look?.length).length)
const okCount = computed(() => f.lines.filter(l => l.nl && l.plain && !l.order_line).length)
const firstOk = computed(() => f.lines.findIndex(l => l.nl && l.plain && !l.order_line))
// the note's lines not on the order, taken (the check before taking in)
const extraLines = computed(() => f.lines.filter(l => byOrder.value && l.extra && !l.skip && l.stock_item_id && inQty(l) > 0))
const unitAsk = (l: Line) => !!l.nl?.unit_text && !l.plain && (l.nl.look.includes('unit') || l.nl.look.includes('choose'))
function lookText(l: Line, x: NoteLook): string {
  const nl = l.nl!
  if (x === 'choose') return t('kc.nt.l.choose', { name: nl.name })
  if (x === 'pick') return t('kc.nt.l.pick', { item: itemOf(l.stock_item_id)?.name ?? '' })
  if (x === 'unit') return t('kc.nt.l.unit', { unit: nl.unit_text })
  if (x === 'num') return t('kc.nt.l.num.' + (nl.why || 'sum'))
  if (x === 'extra') return t('kc.nt.l.extra')
  return l.price ? t('kc.nt.l.noprice') : t('kc.nt.l.noprice_none')
}
const linesSum = computed(() => f.lines.reduce((s, l) => s + (l.stock_item_id && !l.skip ? lineAmount(l) : 0), 0))
// shared as the server will share it (KC17); null: a discount above the lines
const shared = computed(() => {
  if (!adjust.value) return []
  const ls = sent()
  const a = ls.map(l => lineAmount(l)), inn = ls.map((l, i) => !l.gift && inQty(l) > 0 && a[i] > 0)
  const got = spread(adjust.value, a, inn)
  // a line shared down to nothing is refused as well (NOTE_ADJUST)
  return got && got.every((x, i) => !inn[i] || a[i] + x > 0) ? got : null
})
// the total against the note's (§7.1)
const noteOff = computed(() => note.value?.total != null && showTotal.value ? total.value - note.value.total : 0)
// a receipt standing of the same supplier and number (§7.4): the number it was found for (the note's, or one typed)
const dupAt = ref<{ d: NoteDup; no: string } | null>(null)
const numKey = (s: string) => s.toLowerCase().replace(/[^\p{L}\p{N}]/gu, '')
const dup = computed<NoteDup | null>(() => dupAt.value && numKey(dupAt.value.no) === numKey(noteNo.value) ? dupAt.value.d : null)
const when = (at: string) => {
  const d = new Date(at)
  return `${d.getMonth() + 1}-${d.getDate()} ${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}
const dupText = (d: NoteDup) => t('kc.nt.dup', { at: when(d.at), by: d.by, no: d.no, amount: showTotal.value ? money(d.total, props.cur) : '' })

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
  scanNote.value = t('kc.rc.scan_hit', { name: item.name, unit: unitLabel(item.units.find(u => u.id === unit)?.name ?? item.unit) })
}

// the lines sent: a line with nothing in it is left out; against an order a
// line may say only that none came
const sent = () => f.lines.filter(l => l.stock_item_id && !l.skip && (inQty(l) > 0 || (l.order_line && (toMilli(l.rejected) > 0 || shortOf(l) > 0))))
// the delivery note's photo is a must on the workbench when something is off (§5, Q5)
const noteMust = computed(() => !!props.work && offLines.value.length > 0 && !note.value)
const paying = computed(() => (canPay.value && pay.on) || (drawerOk.value && pay.on))
function toCheck() {
  error.value = ''
  if (note.value && lookLeft.value) { error.value = t('kc.nt.post_left', { n: lookLeft.value }); return }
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
  // a note: everything looked at, not one taken in already, the total as the note's or said so (§6.1, §7)
  if (note.value) {
    if (lookLeft.value) { error.value = t('kc.nt.post_left', { n: lookLeft.value }); return }
    if (dup.value && !dupOk.value) { error.value = dupText(dup.value); return }
    if (adjust.value && !shared.value) { error.value = t('kc.nt.t.big'); return }
    if (noteOff.value && !confirm(t('kc.nt.t.ask', { diff: money(Math.abs(noteOff.value), props.cur) }))) return
  }
  if (sentAs) { if (!sendAgain(sentAs)) return; sentAs = ''; key = newKey(); tools.rekey() }
  error.value = ''; busy.value = true
  const paid = canPay.value && pay.on ? { way: pay.way, amount: pay.amount === '' ? total.value : toMinor(pay.amount), ref: pay.way === 'bank' ? pay.ref : '' }
    : drawerOk.value && pay.on ? { way: 'cash', amount: total.value, ref: '', photo_ids: pay.photos } : null
  const order = byOrder.value
  const body = {
    supplier_name: f.supplier_id ? '' : f.supplier, supplier_id: f.supplier_id > 0 ? f.supplier_id : null, order_id: ord.value?.id ?? null,
    staff_request_id: f.supplier_id === -1 ? f.request_id : null, pay: paid, close_order: order && anyLeft.value && f.close,
    template_id: !order && !props.fix ? used.value?.fill.template_id ?? null : null,
    note: f.note, fee: toMinor(f.fee), photo_ids: f.photos.filter(id => !note.value?.pages.includes(id)),
    note_id: note.value?.id ?? null, note_no: note.value ? noteNo.value.trim() : '', adjust: adjust.value, dup_ok: !!note.value && dupOk.value,
    skipped: note.value ? f.lines.filter(l => l.skip && l.nl?.look.includes('choose')).map(l => l.nl!.name.slice(0, 80)) : [],
    lines: lines.map(l => {
      const own = ownPrice(order, l)
      return {
        stock_item_id: l.stock_item_id, unit_id: l.unit_id || null, unit_qty: inQty(l), price: l.gift || !own ? 0 : toMinor(l.price),
        amount: l.gift ? null : l.byAmount ? toMinor(l.amount) : l.nAmt != null && inQty(l) > 0 ? lineAmount(l) : null, order_line: l.order_line ?? null, rejected: toMilli(l.rejected),
        short: shortOf(l), reject_reason: toMilli(l.rejected) > 0 ? l.reason : '', photo_ids: toMilli(l.rejected) > 0 ? l.rphotos : [], gift: l.gift,
        expires_on: itemOf(l.stock_item_id)?.expiry && !l.byMade ? l.expires : '', made_on: itemOf(l.stock_item_id)?.expiry && l.byMade ? l.expires : '',
        invoice_name: l.invoice ?? '', note_unit: l.nl ? l.nl.unit_text.slice(0, 20) : '', ratio: l.nl ? toMilli(l.ratio ?? '') : 0,
      }
    }),
  }
  try {
    const url = props.fix ? `${props.base}/stock/receipts/${props.fix.id}/correct` : `${props.base}/stock/receipts`
    const d = await post<StockDoc>(url, body, { 'Idempotency-Key': key })
    tools.clearKept()
    if (!order && !props.fix) {
      const tpl = used.value?.tpl
      if (tpl && keepTpl.value && tplDiffers.value) {
        try { await keepAsSent(props.base, tpl, f.lines, itemOf) } catch { /* kept as it was */ }
      } else if (!used.value && f.supplier_id !== -1 && tplKeeper.value) {
        offerTemplate({ base: props.base, kind: 'receive', name: f.supplier_id > 0 ? supName.value : f.supplier.trim(),
          supplier_id: f.supplier_id > 0 ? f.supplier_id : null, supplier_name: f.supplier_id ? '' : f.supplier.trim(),
          lines: f.lines.map(l => ({ stock_item_id: l.stock_item_id, unit_id: l.unit_id, qty: l.qty })), items: items.value })
      }
    }
    // something was off against the order: what came of it, the owner told
    if (order && offLines.value.length) { posted.value = d; step.value = 'done' } else emit('done', d)
  } catch (e) {
    error.value = amountBig(e, f.lines, lines) ?? stockError(e)
    // in the books already under this key, not as it is now: said, and what is
    // on the page goes as a new receipt when pressed again and confirmed
    const was = sentBefore(e)
    if (was) {
      error.value = was
      if (sentGone(e)) { key = newKey(); tools.rekey() } else { sentAs = sentNo(e); if (sentSame(e)) tools.clearKept() }
    }
    // the number typed is of a note taken in already: said as the note's own (§7.4)
    if (e instanceof ApiError && e.code === 'NOTE_DUPLICATE' && note.value) {
      dupAt.value = { d: e.details as unknown as NoteDup, no: noteNo.value }
      dupOk.value = false
      error.value = dupText(dupAt.value.d)
    }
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
  if (note.value) return lookLeft.value ? t('kc.nt.post_left', { n: lookLeft.value }) : t('kc.nt.post')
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
const unitOpts = (l: Line) => [{ value: 0 as Cell, label: unitLabel(itemOf(l.stock_item_id)?.unit) },
  ...(itemOf(l.stock_item_id)?.units ?? []).map(u => ({ value: u.id as Cell, label: unitLabel(u.name) }))]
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
        // an order's line whose box was emptied shows the order's price again: it is what the line costs
        get: l => priceIn(true, l), set: (l, v) => { l.price = str(v); l.priced = !l.noPrice && toMinor(l.price) > 0 && l.price !== l.orderPrice; l.bad = false },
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
  if (blankN.value) out.push({ i: -1, col: '', kind: 'info', text: t('kc.tp.blank_n', { n: blankN.value }) })
  return out
})
// this supplier's stock items come first in the list
const firstItems = computed(() => new Set([...lastPrices.value.values()].filter(p => p.own).map(p => p.stock_item_id)))
const itemMeta = (it: StockItem) => {
  const lp = lastPrices.value.get(it.id)
  const u = it.units.find(x => x.buy_default) ?? null
  const per = lp ? unitPrice(lp, u?.factor ?? MILLI) : 0
  return [unitLabel(u?.name ?? it.unit), it.level ? t('kc.gd.r.have') + ' ' + qtyNum(haveOf(it.level)) + ' ' + unitLabel(it.unit) : '', per > 0 ? fine(per) : ''].filter(Boolean).join(' · ')
}
function gridSend() { void save() }

// ---- the grid's tools (§14.4–14.5, Q27–Q30): F7, pasted, Alt+N, copied, the row's buying, kept here ----
// a receipt not sent is kept on this computer: not a correction, not on the workbench
interface Kept { supplier: string; supplier_id: number; request_id: number; note: string; fee: string; lines: Line[] }
const tools = useGridTools<Line, Kept>({
  base: props.base, lines: () => f.lines, blank, max: 100, items: () => items.value, row, sheet: sheetRef,
  put: (l, id, unit) => {
    l.stock_item_id = id
    pick(l)
    if (unit != null && unit !== l.unit_id) { l.unit_id = unit; if (l.auto) { l.price = ''; startPrice(l) } }
  },
  locked: l => !!l.order_line, off: () => byOrder.value, supplier: () => f.supplier_id,
  pasted: (l, p) => { if (p.price) { l.price = p.price; l.auto = false } l.invoice = p.invoice; if (p.hand) l.match = undefined },
  page: () => page.value, reload: () => emit('reload'), error,
  draft: {
    kind: 'receive', ref: () => ord.value?.id ?? 0, on: () => page.value && !props.fix && !props.work && step.value === 'edit', own: () => !props.fix && !props.work,
    idem: () => key, reidem: k => { key = k; sentAs = '' },
    snap: () => ({ supplier: f.supplier, supplier_id: f.supplier_id, request_id: f.request_id, note: f.note, fee: f.fee, lines: f.lines }),
    restore: d => {
      Object.assign(f, { supplier: d.supplier, supplier_id: d.supplier_id, request_id: d.request_id, note: d.note, fee: d.fee })
      f.lines = d.lines.map(l => ({ ...blank(), ...l }))
      void loadPrices()
    },
    // against an order the lines must still be the order's as it is now
    fits: d => {
      if (!d.lines?.some(l => l.stock_item_id)) return false
      if (!ord.value) return true
      const now = new Map(f.lines.map(l => [l.order_line, l.left]))
      return d.lines.every(l => !l.order_line || now.get(l.order_line) === l.left)
    },
    worth: () => ord.value ? !!f.note || !!f.fee || f.lines.some(l => isOff(l) || l.price !== l.orderPrice)
      : f.lines.some(l => l.stock_item_id && (l.qty || l.price)),
  },
})
const { picking, onPick, pickedIn, pasting, onPaste, pasteIn, creating, onCreate, created, copied, copyOut, rowBuying, kept, takeDraft, dropDraft, draftTime } = tools
const day = (at: string) => at.slice(5, 10)
const title = computed(() => props.fix ? t('kc.b.r.fix_title', { no: props.fix.no }) : ord.value ? t('kc.b.r.title', { name: supName.value }) : t('kc.rc.new'))
</script>

<template>
  <!-- a computer in the back office: the receipt is a page with a grid (§14, 效果图 17) -->
  <StockPage v-if="page" test="receive-form" prefix="receive" :title="title" :no="ord?.no" :data-order="ord?.no" :data-step="step"
    :send="postText" :busy="busy || shooting" :error="error" :kept-at="kept?.at" :drafts="!fix" :watch="watch" :row="row"
    :item="rowLine?.stock_item_id ? itemOf(rowLine.stock_item_id) : null" :unit="rowLine ? { name: unitName(rowLine), factor: factorOf(rowLine) } : null"
    :buying="rowBuying" :cur="cur" :tz="overview.timezone" :done="step === 'done' && !!posted"
    @close="emit('close')" @cards="switchTo(false)" @send="gridSend" @draft-on="takeDraft" @draft-drop="dropDraft" @goto="(i, c) => sheetRef?.focusAt(i, c)">
    <template #done>
      <div v-if="posted" class="rp-done stack">
        <section class="card okc" data-testid="receive-done"><b>✓ {{ t('kc.rv.done', { no: posted.no }) }}</b><span>{{ cameText }}</span></section>
        <section class="card"><b>🔔 {{ t('kc.rv.told') }}</b>
          <span>{{ supName }} {{ ord?.no }}：{{ toldText }}。{{ anyLeft && f.close ? t('kc.rv.told_closed') : anyLeft ? t('kc.rv.told_open') : '' }}</span></section>
        <p class="small muted">{{ t('kc.rv.fix_later') }}</p>
        <button type="button" class="btn primary" data-testid="receive-done-ok" @click="emit('done', posted)">{{ t('kc.rv.done_ok') }}</button>
      </div>
    </template>
    <template #fields>
      <label v-if="!byOrder && !ord" class="field"><span>{{ t('kc.rc.supplier') }}</span>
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
    </template>
    <TplBar v-if="bar && !byOrder && !fix" :base="base" kind="receive" :last="lastAsk" :start="tpl" @use="useFill" @skip="bar = false" />
    <div v-if="tplNote" class="banner ok small" data-testid="receive-tpl-note">{{ tplNote }}</div>
    <StockGrid ref="sheetRef" :kind="byOrder ? 'receive-order' : 'receive'" :cols="cols" :rows="f.lines" :items="items" :first="firstItems" :meta="itemMeta" :foot="foot"
      :can-add="!byOrder && f.lines.length < 100" :can-new="canNew && !byOrder" test="receive-grid" @add="addRow" @remove="dropRow"
      @submit="gridSend" @focus="i => row = i" @pick="onPick" @create="onCreate" @paste="onPaste" />
    <div class="rp-sum">
      <span class="tools">
        <button v-if="!byOrder && f.lines.length < 100" type="button" class="btn small" data-testid="receive-add" @click="addRow">＋ {{ t('kc.rc.add_line') }}</button>
        <button v-if="!byOrder" type="button" class="btn small" data-testid="grid-pick" @click="onPick">{{ t('kc.gm.pick_btn') }}</button>
        <button type="button" class="btn small" data-testid="grid-copy" @click="copyOut">{{ t('kc.gm.copy') }}</button>
        <small v-if="copied" class="muted" data-testid="grid-copied">{{ copied }}</small>
        <label v-if="tplDiffers" class="row keep small" data-testid="tpl-keep"><input v-model="keepTpl" type="checkbox" />
          {{ t('kc.tp.keep', { name: used!.tpl!.name }) }}</label></span>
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
    <template #side>
      <section v-if="byOrder && anyLeft" class="card" data-testid="receive-rest"><b>{{ t('kc.rv.rest') }}</b>
        <label class="check"><input v-model="f.close" type="radio" :value="false" data-testid="receive-keep" />{{ t('kc.rv.rest_keep') }}</label>
        <label class="check"><input v-model="f.close" type="radio" :value="true" data-testid="receive-close-rest" />{{ t('kc.rv.rest_close') }}</label></section>
    </template>
    <template #row>
      <div v-if="rowLine && lastOf(rowLine)" class="kv small"><span class="muted">{{ t('kc.gd.r.last') }}</span>
        <span>{{ fine(lastOf(rowLine)!.per) }} / {{ unitName(rowLine) }}<template v-if="!lastOf(rowLine)!.own"> · {{ t('kc.gd.r.store') }}</template></span></div>
    </template>
    <template #row-end>
      <template v-if="byOrder && rowLine?.order_line">
        <button type="button" class="btn small" data-testid="grid-off" @click="openOff(row)">{{ t('kc.gd.off') }}</button>
        <span class="small muted">{{ t('kc.gd.off_hint') }}</span>
      </template>
    </template>
    <template #after>
      <StockPick v-if="picking" :items="items" :categories="overview.categories" :first="firstItems" @close="picking = false" @add="pickedIn" />
      <StockPaste v-if="pasting" :lines="pasting.lines" :labels="pasting.labels" :items="items" prices @close="pasting = null" @add="pasteIn" />
      <StockItemForm v-if="creating" :item="null" :overview="overview" :base="base" :name="creating.name" @close="creating = null" @saved="created" />
    </template>
  </StockPage>
  <div v-else class="sheet-mask" @click.self="emit('close')">
    <form class="sheet center wide" data-testid="receive-form" :data-order="ord?.no" :data-step="step" @submit.prevent="byOrder && step === 'edit' ? toCheck() : save()">
      <div class="sheet-head row between"><span class="row hd"><h2>{{ step === 'check' ? t('kc.rv.check_title') : title }}</h2>
        <span v-if="ord" class="ox-code">{{ ord.no }}</span></span>
        <button v-if="wide && !work && step === 'edit' && !note" type="button" class="btn small" data-testid="receive-mode-grid" @click="switchTo(true)">{{ t('kc.gd.table') }}</button></div>
      <div class="sheet-body stack">
        <div v-if="error" class="banner bad" data-testid="receive-error">{{ error }}</div>

        <!-- what came of it, against an order (效果图 04 右) -->
        <template v-if="step === 'done' && posted">
          <section class="card okc" data-testid="receive-done"><b>✓ {{ t('kc.rv.done', { no: posted.no }) }}</b><span>{{ cameText }}</span></section>
          <section class="card"><b>🔔 {{ t('kc.rv.told') }}</b>
            <span>{{ supName }} {{ ord?.no }}：{{ toldText }}。{{ anyLeft && f.close ? t('kc.rv.told_closed') : anyLeft ? t('kc.rv.told_open') : '' }}</span></section>
          <section v-if="f.lines.some(l => toMilli(l.rejected) > 0)" class="card" data-testid="receive-driver"><b>{{ t('kc.rv.driver') }}</b>
            <span>{{ t('kc.rv.driver_hint') }}</span></section>
          <p class="small muted">{{ t('kc.rv.fix_later') }}</p>
        </template>

        <template v-else>
        <div v-show="step === 'edit'" class="stack">
        <p v-if="fix" class="small muted">{{ t('kc.b.r.fix_hint') }}</p>
        <div v-if="byOrder" class="banner info small" data-testid="receive-order-tip">{{ note ? t('kc.nt.o.tip') : t('kc.rv.order_tip') }}</div>
        <!-- 拍票据 (docs/INVOICE_SCAN_DESIGN.md 效果图 02), then the note it filled the receipt from (效果图 03) -->
        <NoteBox v-if="canRead && !note" :base="base" :supplier-id="f.supplier_id" @ready="useNote" @photos="notePhotos" @busy="b => shooting = b" />
        <section v-if="note" class="card nhead" data-testid="note-head" :data-note="note.id">
          <div class="rhead"><b>📄 {{ note.supplier || t('kc.nt.ready_any') }}</b>
            <button type="button" class="btn small" data-testid="note-off" @click="dropNote">{{ t('kc.nt.not_this') }}</button></div>
          <div class="thumbs">
            <button v-for="(p, i) in note.pages" :key="p" type="button" class="thumbb" :aria-label="t('kc.nt.page', { n: i + 1 })" data-testid="note-thumb"
              @click="viewer = i"><NotePic :base="base" :id="p" /></button>
            <label class="field grow"><span>{{ t('kc.nt.no') }}</span><input v-model="noteNo" maxlength="40" data-testid="note-no" @input="dupOk = false" /></label>
          </div>
          <small v-if="!note.supplier_id && !f.supplier_id && note.supplier" class="warn-text" data-testid="note-printed">{{ t('kc.nt.printed', { name: note.supplier }) }}</small>
          <div v-if="dup" class="banner bad small" data-testid="note-dup">{{ dupText(dup) }}
            <label v-if="dup.may" class="check dupok"><input v-model="dupOk" type="checkbox" data-testid="note-dup-ok" />{{ t('kc.nt.dup_go') }}</label>
            <span v-else> · {{ t('kc.nt.dup_mgr') }}</span></div>
          <div v-else-if="note.twin && !noteNo.trim()" class="banner warn small" data-testid="note-twin">
            {{ t('kc.nt.twin', { at: when(note.twin.at), by: note.twin.by, no: note.twin.no }) }}</div>
          <!-- its supplier has an order due (§8): against it? -->
          <div v-if="askOrder && !byOrder" class="banner info small" data-testid="note-order-ask">
            {{ t('kc.nt.o.ask', { name: supName, no: askOrder.no }) }}
            <div class="row nact"><button type="button" class="btn small primary" data-testid="note-order-yes" @click="takeOrder">{{ t('kc.nt.o.yes') }}</button>
              <button type="button" class="btn small" data-testid="note-order-no" @click="askOrder = null">{{ t('kc.nt.o.no') }}</button></div></div>
        </section>
        <TplBar v-if="bar && !byOrder && !fix && !note" :base="base" kind="receive" :last="lastAsk" :start="tpl" @use="useFill" @skip="bar = false" />
        <div v-if="tplNote" class="banner ok small" data-testid="receive-tpl-note">{{ tplNote }}</div>
        <div v-if="!byOrder" class="grid2">
          <label v-if="!ord" class="field"><span>{{ t('kc.rc.supplier') }}</span>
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
          <button v-if="note && l.nl && l.plain && !l.order_line && i === firstOk" type="button" class="btn small okbar" data-testid="note-ok-toggle" @click="showOk = !showOk">
            {{ showOk ? '▾' : '▸' }} ✓ {{ t('kc.nt.ok_n', { n: okCount }) }}</button>
          <!-- an order line (效果图 03 左): 订 → 收到, "不对" only where it is -->
          <div v-if="byOrder && l.order_line" class="card rcard" :class="{ off: isOff(l), bad: l.bad }" data-testid="receive-line" :data-order-line="l.order_line"
            :data-off="isOff(l) ? 1 : 0">
            <div class="rhead"><b>{{ subName(l) ? subName(l) + ' → ' : '' }}{{ itemOf(l.stock_item_id)?.name }}</b>
              <span v-if="stillToCome(l) > 0" class="ox-pill bad" data-testid="receive-left">{{ t('kc.rv.left', { n: qtyNum(stillToCome(l)) }) }}</span>
              <span v-else-if="!isOff(l)" class="okt">✓ {{ t('kc.rv.ok') }}</span></div>
            <div class="flow"><span class="muted">{{ t('kc.rv.ordered', { n: l.ordered ?? '' }) }}</span><span class="muted">→</span>
              <span>{{ t('kc.rv.got') }} <b class="big" data-testid="receive-got">{{ qtyNum(inQty(l)) }}</b> {{ unitName(l) }}</span></div>
            <!-- what the note says came of it (效果图 06): one counts them still -->
            <div v-if="l.missing" class="nline"><span class="ox-pill warn" data-testid="note-missing">{{ t('kc.nt.o.missing') }}</span></div>
            <div v-else-if="l.nl" class="nline" data-testid="note-line" :data-look="(l.look ?? []).join(',')">
              <small class="muted">{{ t('kc.nt.on_note', { name: l.nl.name, qty: qtyNum(l.nl.qty), unit: l.nl.unit_text }) }} ·
                {{ t('kc.nt.o.count', { n: qtyNum(l.nQty || toMilli(l.came)), unit: unitName(l) }) }}</small>
              <template v-if="l.look?.length">
                <span v-for="x in l.look" :key="x" class="ox-pill warn" :data-testid="'note-look-' + x">{{ lookText(l, x) }}</span>
                <NotePic v-if="l.nl.bottom > l.nl.top && note?.pages[l.nl.page - 1]" class="ncrop" :base="base" :id="note.pages[l.nl.page - 1]"
                  :top="l.nl.top" :bottom="l.nl.bottom" @click="viewer = l.nl.page - 1" />
                <div class="row nact"><button type="button" class="btn small primary" data-testid="note-ok" @click="lookedAt(l)">{{ t('kc.nt.ok') }}</button></div>
              </template>
              <span v-else-if="!l.plain" class="okt small" data-testid="note-seen">✓ {{ t('kc.nt.seen') }}</span>
            </div>
            <div class="chips">
              <span v-for="p in offPills(l)" :key="p.id" class="ox-pill plain" :class="p.kind" :data-testid="p.id">{{ p.text }}</span>
              <button type="button" class="btn small" data-testid="receive-off" @click="openOff(i)">{{ isOff(l) ? t('edit') : t('kc.rv.off') }}</button>
            </div>
            <small v-if="leftWhy(l)" class="muted">{{ leftWhy(l) }}</small>
            <label v-if="l.noPrice && !l.sub && !l.priced" class="field inl"><span class="small">{{ t('kc.rv.order_no_price') }}</span>
              <input v-model="l.price" type="number" min="0" step="any" :placeholder="t('kc.rv.price_per', { unit: unitName(l) })" data-testid="receive-price"
                @input="l.bad = false; l.nAmt = null" /></label>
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

          <!-- a note's line left out (这行不入库) -->
          <div v-else-if="l.nl && l.skip" class="card skipc small" data-testid="note-skipped">
            <span class="muted">{{ t('kc.nt.skipped', { name: l.nl.name }) }}</span>
            <button type="button" class="btn small" data-testid="note-unskip" @click="l.skip = false">{{ t('kc.nt.unskip') }}</button></div>

          <!-- a line without an order, or corrected (效果图 05 左): named fields; one of a note's
               with what is to be looked at beside its part of the photo (效果图 03、04) -->
          <div v-else-if="!(l.nl && l.plain && !showOk)" class="card rcard" :class="{ bad: l.bad, ord: l.order_line, look: !!l.look?.length && !l.skip }"
            data-testid="receive-line" :data-order-line="l.order_line">
            <div v-if="l.nl" class="nline" data-testid="note-line" :data-look="(l.look ?? []).join(',')">
              <small class="muted">{{ t('kc.nt.on_note', { name: l.nl.name, qty: qtyNum(l.nl.qty), unit: l.nl.unit_text }) }}</small>
              <template v-if="l.look?.length">
                <span v-for="x in l.look" :key="x" class="ox-pill warn" :data-testid="'note-look-' + x">{{ lookText(l, x) }}</span>
                <NotePic v-if="l.nl.bottom > l.nl.top && note?.pages[l.nl.page - 1]" class="ncrop" :base="base" :id="note.pages[l.nl.page - 1]"
                  :top="l.nl.top" :bottom="l.nl.bottom" @click="viewer = l.nl.page - 1" />
              </template>
              <span v-else-if="!l.plain" class="okt small" data-testid="note-seen">✓ {{ t('kc.nt.seen') }}</span>
            </div>
            <div class="rhead">
              <select v-model="l.stock_item_id" class="it" data-testid="receive-item" :disabled="!!l.order_line && !l.sub" @change="pick(l); itemChosen(l)">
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
                    <option :value="0">{{ unitLabel(itemOf(l.stock_item_id)?.unit) }}</option>
                    <option v-for="u in itemOf(l.stock_item_id)?.units ?? []" :key="u.id" :value="u.id">{{ unitLabel(u.name) }}</option></select></span></label>
              <label class="field"><span>{{ t('kc.rv.price_per', { unit: unitName(l) || '—' }) }}</span>
                <input v-model="l.price" type="number" min="0" step="any" :disabled="l.gift" :class="{ warnf: upOf(l), badf: l.bad }"
                  :placeholder="l.order_line && !l.sub ? t('kc.b.r.price_order') : l.byAmount && inQty(l) > 0 ? (priceOf(l) / 100).toFixed(2) : ''"
                  data-testid="receive-price" @input="typed(l)" /></label>
              <label v-if="showTotal" class="field"><span>{{ t('kc.rv.amount') }}</span>
                <input :value="l.gift ? '0.00' : l.byAmount ? l.amount : (lineAmount(l) / 100).toFixed(2)" type="number" min="0" step="0.01" :disabled="l.gift"
                  data-testid="receive-amount" @input="l.amount = ($event.target as HTMLInputElement).value; l.byAmount = true; l.auto = false; l.bad = false" /></label>
            </div>
            <small v-if="hint(l)" class="hint" :class="hint(l)!.warn || upOf(l) ? 'warn-text' : 'muted'" data-testid="receive-last">{{ hint(l)!.text }}</small>
            <!-- the note's unit, asked once (§6.4): 1 pc = [1] 盒 -->
            <div v-if="unitAsk(l) && l.stock_item_id" class="uask small" data-testid="note-unit">
              <span>{{ t('kc.nt.l.unit_q', { unit: l.nl!.unit_text }) }}</span>
              <input v-model="l.ratio" type="number" min="0" step="any" data-testid="note-ratio" @input="ratioSet(l)" />
              <b>{{ unitName(l) }}</b></div>
            <div v-if="l.nl && l.look?.length" class="row nact">
              <button type="button" class="btn small primary" :disabled="!l.stock_item_id" data-testid="note-ok" @click="lookedAt(l)">
                {{ l.extra ? t('kc.nt.o.take') : l.look.includes('pick') ? t('kc.nt.ok_pick', { item: itemOf(l.stock_item_id)?.name ?? '' }) : t('kc.nt.ok') }}</button>
              <button type="button" class="btn small" data-testid="note-skip" @click="l.skip = true">{{ l.extra ? t('kc.nt.o.leave') : t('kc.nt.skip') }}</button></div>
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
          <small v-if="blankN" class="muted" data-testid="tpl-blank">{{ t('kc.tp.blank_n', { n: blankN }) }}</small>
          <label v-if="tplDiffers" class="row keep small" data-testid="tpl-keep"><input v-model="keepTpl" type="checkbox" />
            {{ t('kc.tp.keep', { name: used!.tpl!.name }) }}</label>
        </div>
        <label class="field fee"><span>{{ t('kc.b.r.fee') }}</span>
          <input v-model="f.fee" type="number" min="0" step="0.01" data-testid="receive-fee" /></label>
        <StockPhotos v-if="!byOrder && !note" v-model="f.photos" :base="base" :label="t('kc.b.r.photos')" @error="e => error = e" @busy="b => shooting = b" />
        </div>

        <!-- the check before taking in, against an order (效果图 04 左) -->
        <div v-if="byOrder" v-show="step === 'check'" class="stack" data-testid="receive-check">
          <section v-if="okLines.length" class="card"><b>✓ {{ t('kc.rv.as_ordered', { n: okLines.length }) }}</b>
            <div v-for="l in okLines" :key="l.order_line" class="kv small"><span class="muted">{{ itemOf(l.stock_item_id)?.name }}</span><b>{{ n(inQty(l), l) }}</b></div></section>
          <section v-if="extraLines.length" class="card" data-testid="note-extra-check"><b>＋ {{ t('kc.nt.o.extra_n', { n: extraLines.length }) }}</b>
            <div v-for="(l, k) in extraLines" :key="k" class="kv small"><span class="muted">{{ itemOf(l.stock_item_id)?.name }}</span><b>{{ n(inQty(l), l) }}</b></div></section>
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
              <span v-if="f.photos.length || note" class="okt small">✓ {{ t('kc.rv.note_done') }}</span>
              <span v-else-if="noteMust" class="ox-pill bad" data-testid="receive-note-must">{{ t('kc.rv.note_must') }}</span></div>
            <StockPhotos v-model="f.photos" :base="base" :label="''" @error="e => error = e" @busy="b => shooting = b" />
          </section>
        </div>

        <!-- the note's total (§7, 效果图 05): the lines, delivery, a discount or tax shared into the lines -->
        <section v-if="note && showTotal" class="card ntot" data-testid="note-total">
          <div class="kv small"><span class="muted">{{ t('kc.nt.t.lines') }}</span><b>{{ money(linesSum, cur) }}</b></div>
          <div v-if="toMinor(f.fee)" class="kv small"><span class="muted">{{ t('kc.nt.t.fee') }}</span><b>{{ money(toMinor(f.fee), cur) }}</b></div>
          <label class="kv small"><span class="muted">{{ t('kc.nt.t.discount') }}</span>
            <input v-model="disc" type="number" min="0" step="0.01" data-testid="note-disc" /></label>
          <label class="kv small"><span class="muted">{{ t('kc.nt.t.tax') }}</span>
            <input v-model="tax" type="number" min="0" step="0.01" data-testid="note-tax" /></label>
          <div class="kv"><b data-testid="note-sum">{{ t('kc.nt.t.sum', { amount: money(total, cur) }) }}</b>
            <span v-if="note.total != null" class="small" :class="noteOff ? 'bad-text' : 'okt'" data-testid="note-total-check">
              {{ noteOff ? t('kc.nt.t.off', { amount: money(note.total, cur), diff: money(Math.abs(noteOff), cur) }) : t('kc.nt.t.same') }}</span></div>
          <small v-if="adjust && !shared" class="bad-text" data-testid="note-big">{{ t('kc.nt.t.big') }}</small>
          <small v-if="note.deposit" class="muted">{{ t('kc.nt.t.deposit', { amount: money(note.deposit, cur) }) }}</small>
          <small v-if="note.prev" class="muted">{{ t('kc.nt.t.prev', { amount: money(note.prev, cur) }) }}</small>
          <small class="muted">{{ t('kc.nt.remember') }}</small>
        </section>
        <b v-else-if="showTotal && step !== 'edit' || showTotal && !byOrder" class="total" data-testid="receive-total">{{ t('kc.rc.total', { amount: money(total, cur) }) }}</b>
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
          <button class="btn primary grow" :disabled="busy || shooting || (!!note && lookLeft > 0)" data-testid="receive-post">{{ postText }}</button>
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
                  <option :value="0">{{ unitLabel(itemOf(off.item)?.unit) }}</option>
                  <option v-for="u in itemOf(off.item)?.units ?? []" :key="u.id" :value="u.id">{{ unitLabel(u.name) }}</option></select></div>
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

    <!-- a page of the note, whole -->
    <div v-if="viewer != null && note" class="sheet-mask top" @click.self="viewer = null">
      <div class="sheet center" data-testid="note-viewer">
        <div class="sheet-head row between"><h2>{{ t('kc.nt.page', { n: viewer + 1 }) }}</h2>
          <span v-if="note.pages.length > 1" class="row pgs">
            <button v-for="(p, i) in note.pages" :key="p" type="button" class="chip" :class="{ on: viewer === i }" @click="viewer = i">{{ i + 1 }}</button></span></div>
        <div class="sheet-body"><NotePic :base="base" :id="note.pages[viewer]" full /></div>
        <div class="sheet-foot row"><button type="button" class="btn grow" @click="viewer = null">{{ t('kc.nt.close') }}</button></div>
      </div>
    </div>
</template>

<style scoped>
.keep { gap: 6px; align-items: center; display: inline-flex; }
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
.rcard.look { border-color: #f0b27a; background: #fffaf5; }
.nline { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.nline .ncrop { flex-basis: 100%; cursor: zoom-in; }
.nact { gap: 8px; flex-wrap: wrap; }
.uask { display: flex; gap: 6px; align-items: center; flex-wrap: wrap; }
.uask input { width: 90px; }
.okbar { justify-self: start; }
.skipc { display: flex; gap: 8px; align-items: center; justify-content: space-between; flex-wrap: wrap; background: #f6f6f6; }
.nhead .thumbs { display: flex; gap: 8px; align-items: flex-end; flex-wrap: wrap; }
.nhead .grow { flex: 1; min-width: 140px; margin: 0; }
.thumbb { border: 0; padding: 0; background: none; cursor: zoom-in; }
.dupok { display: inline-flex; gap: 6px; align-items: center; margin-inline-start: 8px; }
.ntot .kv input { max-width: 140px; }
.pgs { gap: 6px; }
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
.hd { gap: 8px; align-items: center; }
.hd h2 { margin: 0; }
@media (max-width: 640px) {
  .grid2 { grid-template-columns: 1fr; }
  .fields { grid-template-columns: 1fr 1fr; }
  .fields .field:first-child { grid-column: 1 / -1; }
}
</style>
