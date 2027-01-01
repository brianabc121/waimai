// Inventory (docs/INVENTORY_DESIGN.md): the types of the store's stock pages
// and how quantities and unit prices are shown. Quantities come in
// thousandths of the base unit (1 g is 1000), amounts in cents, unit
// prices in thousandths of a cent (₱0.095 / ml is 9500).
import { ApiError } from './api'
import { extend, has, t } from './i18n'
import { moneyShape } from './moneyFmt'
import type { CountHint, CountPart } from './countRows'
import { readCount } from './countSplit'

export const MILLI = 1000

export type StockClass = 'raw' | 'pack' | 'semi' | 'product' | 'supply'
export const STOCK_CLASSES: StockClass[] = ['raw', 'pack', 'semi', 'product', 'supply']

export interface StockUnit { id: number; name: string; factor: number; buy_default: boolean; barcode?: string }
export interface StockPart { stock_item_id: number; name?: string; unit?: string; qty: number }
export interface StockLevel {
  qty: number; amount: number | null; last_price: number | null; avg_price: number | null
  stop: boolean; stop_set: boolean; unused: boolean
  alert_qty: number | null; alert_days: number | null; par_qty: number | null; par_days: number | null
  places: number[]; refill_to: number | null; daily_use: number | null
  status: 'ok' | 'low' | 'out' | 'negative' | 'made'; pending: number
  // ordered and not come, sent by another store and not taken in (the overview's)
  on_way?: number
  // 待扣减: what transfers sent from here hold until the other store takes
  // them in; the book gives them then (docs/INVENTORY_DESIGN.md §12)
  held?: number
  // when it was last counted in a count taken (the overview's; 27.18)
  last_counted?: string
}
// what is there to use: the book less what transfers on the way hold
export function haveOf(l: StockLevel): number
export function haveOf(l?: StockLevel | null): number | undefined
export function haveOf(l?: StockLevel | null) { return l ? l.qty - (l.held ?? 0) : undefined }
export interface StockItem {
  id: number; class: StockClass; name: string; category_id: number | null; unit: string
  // its own code (编号) and the initials of its name's pinyin (芋圆粉 yyf), found by in the grid;
  // recent: written on a document of the store in the last 30 days (docs/INVENTORY_FORM_DESIGN.md §14.4)
  code?: string; py?: string; recent?: boolean
  // on a blind count being counted: how much is left does not show (no level) to who may count it
  counting?: boolean
  semi_mode: 'expand' | 'stock'; batch_qty: number; stop_default: boolean; for_item?: number; note: string
  // kept by its expiry (§13): the days it keeps (null: written each time), told so many days before
  expiry?: boolean; shelf_days?: number | null; near_days?: number
  units: StockUnit[]; parts: StockPart[]; barcodes?: string[]; level?: StockLevel; used: number
}
export interface StockCategory { id: number; name: string; sort: number; count: number }
export interface StockPlace { id: number; name: string; sort: number }
// takeout_extras: what every delivery or pickup order takes once (a bag)
export interface InventorySettings {
  enabled: boolean; enabled_at?: string; left_hint: number; takeout_extras: StockPart[]
  // a count's line past this is marked (§10): its worth in cents, or its share of the book in %
  count_amount?: number; count_pct?: number
  // a waste worth more than this (cents) waits for a manager (§11); 0 none
  waste_approve?: number
  // a price this % above the last is marked and pushed (§9.3); 0 none
  price_alert?: number
  // the reasons to tap when refusing goods (docs/INVENTORY_FORM_DESIGN.md §5): the system's codes or the store's own words
  reject_reasons?: string[]
}
export interface StockSoldOut { item_id: number; name: string; why: string; options?: string[] }
export interface StockOverview {
  settings: InventorySettings; items: StockItem[]; categories: StockCategory[]; places: StockPlace[]
  counts: { low: number; out: number; negative: number; near?: number; expired?: number; transfer_in?: number; transfer_short?: number }
  amount: number | null
  sold_out: StockSoldOut[]; platforms: string[]; can_cost: boolean; can_pay?: boolean
  // batches near or past their expiry (§13); a new stock item kept by its expiry by default (a grocery, a bakery)
  expiring?: StockBatch[]; expiry_default?: boolean
  // how many other stores the merchant has (调拨, §12)
  stores?: number
  // a photo of a delivery note can be read into a receipt (§9.3)
  invoice_read?: boolean
  // the store's clock (review 5b80f72 F05a-7)
  timezone?: string
  // a workbench person may pay a cash supplier from the drawer, up to this (cents) a time (docs/INVENTORY_FORM_DESIGN.md §6)
  pay_limit?: number
  // how much is left shows (the workbench person ticked 查库存; docs/INVENTORY_FORM_DESIGN.md §12, Q15): without it no levels
  see_qty?: boolean
}
// goods of one batch left (§13): days until it expires (0 the last day, below 0 expired)
export interface StockBatch {
  id: number; stock_item_id: number; name: string; unit: string; expires_on: string; left: number; days: number
  status?: 'near' | 'expired'; doc_no?: string
  // how much of what is left a write-off waiting for a manager names already
  waiting?: number
}
export interface StockMove {
  id: number; at: string; kind: string; stock_item_id: number; name: string; unit: string; qty: number; amount: number | null
  order_id?: number; order_no?: string; doc_id?: number; doc_no?: string; by: string; note: string; forced?: boolean
}
export interface StockDocLine {
  id?: number; stock_item_id: number; name: string; unit: string; unit_id?: number; unit_name: string; unit_qty: number; qty: number; amount: number | null
  // buying (§9.3): the order line a receipt line is against, what it came in
  // place of, what was refused at the door, the price per unit taken in
  // (cents) and how far above the last price (%); a return's bill and why
  order_line?: number; order_unit_id?: number | null; sub_for?: number; sub_for_name?: string; rejected?: number; price?: number; price_up?: number
  bill?: number; reason?: string
  // a receipt line: its name on the delivery note
  invoice_name?: string
  // an order line: what came of it so far (base thousandths), or came as something else
  received?: number; subbed?: boolean
  // the expiry written on a receipt line (§13)
  expires_on?: string
  // a transfer line (§12): what the other store took in (base thousandths), at what
  got?: number; got_amount?: number
  // a receipt line (docs/INVENTORY_FORM_DESIGN.md §5–§6): how much came short (base thousandths), why some was
  // refused and its photos, given for nothing; an order line with no price
  short?: number; reject_reason?: string; photos?: number[]; gift?: boolean; no_price?: boolean
}
export interface StockDoc {
  id: number; no: string; kind: string; status: string; supplier_name: string; note: string; total: number | null
  by: string; created_at: string; lines: StockDocLine[]
  // an opening document (期初单) is undone as a whole until then
  undo_until?: string; voided_at?: string
  // buying (§9): the supplier (菜市场 market), the order a receipt is against,
  // the receipt it corrects or that corrected it, the fees, an order's
  // delivery day and when it was sent, the photos, until when it may be corrected
  supplier_id?: number; market?: boolean; order_id?: number; order_no?: string; corrects?: number; corrects_no?: string; corrected_no?: string
  fee?: number; deliver_on?: string; sent_at?: string; photos?: number[]; fix_until?: string
  // paying (second part): what a staff purchase it was taken in with (CG-),
  // what of it was paid (with costs)
  staff_request_id?: number; paid?: number
  // 收货入库 (docs/INVENTORY_FORM_DESIGN.md §7): paid on the spot how and by
  // whom, the money's receipt; a month's supplier's day; looked at by whom;
  // the order still waits for the rest
  pay_way?: 'cash' | 'bank' | 'owner'; pay_by?: string; pay_photos?: number[]; due_on?: string
  seen_at?: string; seen_by?: string; order_open?: boolean
  // the template it was made from (docs/INVENTORY_FORM_DESIGN.md §13)
  template_id?: number
}
// a row of the opening sheet (Excel 期初, §5.6)
export interface StockOpeningRow {
  row: number; name: string; class?: string; unit?: string; unit_qty: number; unit_name?: string; qty: number; amount?: number
  have?: number; result: 'new' | 'exists' | 'error'; code?: string; error?: string
  // the stock item's own code written on the row (docs/INVENTORY_FORM_DESIGN.md §14.5)
  item_code?: string
}
export interface StockOpening { rows: StockOpeningRow[]; counts: Record<string, number>; total?: number; done: boolean; doc?: StockDoc }
export type Channel = '' | 'takeout' | 'dine_in'
export interface RecipeRow { stock_item_id: number; spec_id: number | null; qty: number; yield_pct: number | null; only: Channel; name?: string; unit?: string }
export interface OptionStockRow { stock_item_id: number; mode: 'add' | 'adjust'; qty: number; pct: number; only: Channel; name?: string; unit?: string }
export interface RecipeChoice { id: number; name: string; group: string; spec: boolean; lines: OptionStockRow[]; own: boolean; base: OptionStockRow[]; cost?: number; left?: number; template_id: number }
export interface ItemStockTab {
  enabled: boolean; mode: '' | 'count' | 'recipe'; stock_item_id: number | null; qty: number; refill_to: number | null; stop: boolean
  lines: RecipeRow[]; choices: RecipeChoice[]; cost?: Record<string, number>; left?: Record<string, number>
  no_price: string[]; item_name: string; item_price: number
  // by the piece: its own count (own) or a stock item the store has (§27.19)
  counts: CountPick[]
  // a head office good's: what the head office handed down (docs/CHAIN_DESIGN.md §7.7)
  hq?: '' | 'none' | 'count' | 'recipe'
}
// a good of the store a stock item could be sold as (§27.19)
export interface SellGood { id: number; name: string; mode: '' | 'count' | 'recipe'; stock?: string; hq: boolean }
export interface CountPick { id: number; name: string; unit: string; class: StockClass; qty: number; stop: boolean; own?: boolean }
export interface TemplateStockChoice { id: number; name: string; lines: OptionStockRow[] }

// 1250 → "1.25"; at most three decimals, none when whole
export function qtyNum(milli: number): string {
  const v = milli / MILLI
  return Number.isInteger(v) ? String(v) : v.toFixed(3).replace(/0+$/, '').replace(/\.$/, '')
}
// the base units with a name in every language (stockUnits in
// internal/app/stock_items.go): kept as these codes, shown as 克、毫升、个 in
// Chinese; any other unit is the merchant's own word and shows as written
export const UNIT_CODES = ['g', 'kg', 'ml', 'l', 'pc'] as const
const codeOf = (u: string) => {
  const c = u.trim().toLowerCase()
  return (UNIT_CODES as readonly string[]).includes(c) ? c : ''
}
export function unitLabel(u: string | null | undefined): string {
  const c = codeOf(u ?? '')
  return c ? t('kc.u.' + c) : (u ?? '')
}
// what was typed for a base unit back into its code: 个 / PC / pc → pc
export function unitCode(typed: string): string {
  const v = typed.trim()
  const c = codeOf(v)
  if (c) return c
  return UNIT_CODES.find(k => t('kc.u.' + k) === v) ?? v
}
// a count written as "8 盒 300 ml" with the base unit's code shown in the reader's language
export const typedText = (s: string) => s.replace(/(\d)\s+([A-Za-z]+)(?=\s|$)/g, (m, d: string, u: string) => codeOf(u) ? `${d} ${unitLabel(u)}` : m)
export const qtyText = (milli: number, unit: string) => `${qtyNum(milli)} ${unitLabel(unit)}`
// what a typed number of base units is in thousandths
export const toMilli = (v: number | string) => Math.round(Number(v || 0) * MILLI)

// how much of the item a packing unit is: "1 盒 = 1000 ml"
export const unitText = (u: StockUnit, base: string) => `1 ${unitLabel(u.name)} = ${qtyText(u.factor, base)}`

// the book in the buying unit too: "12,300 ml（≈ 12.3 盒）"
export function bookText(it: StockItem, qty: number): string {
  const u = it.units.find(x => x.buy_default) ?? it.units[0]
  const base = qtyText(qty, it.unit)
  if (!u || Math.abs(qty) < u.factor) return base
  return `${base}（≈ ${(qty / u.factor).toFixed(1).replace(/\.0$/, '')} ${unitLabel(u.name)}）`
}

// a unit price in thousandths of a cent, with as many decimals as it has (up to 4)
export function finePrice(p: number | null | undefined, cur: string): string {
  if (p == null) return '—'
  const { symbol } = moneyShape(cur)
  const v = p / 100000
  const s = v.toFixed(4).replace(/0+$/, '').replace(/\.$/, '')
  const [i, d] = s.split('.')
  return `${symbol}${i}.${(d ?? '').padEnd(2, '0')}`
}

export function stockError(e: unknown): string {
  if (!(e instanceof ApiError)) return (e as Error).message
  const k = 'kc.err.' + e.code
  // quantities the server wrote ("10000 g") with the unit in the reader's language
  const d = Object.fromEntries(Object.entries(e.details ?? {}).map(([n, v]) => [n, typeof v === 'string' ? typedText(v) : v]))
  const s = t(k, d as Record<string, string | number>)
  if (s !== k) return s
  // the head office's (HQ_STOCK, HQ_TEMPLATE: hqMenu.ts)
  return has('ls.e.' + e.code) ? t('ls.e.' + e.code) : e.message
}

// scanned finds what a code names among the stock items: the item and the
// unit (0 the base unit) a scan is one of (§5.5)
export function scanned(items: StockItem[], code: string): { item: StockItem; unit: number } | null {
  const c = code.trim()
  if (!c) return null
  for (const it of items) {
    if (it.barcodes?.includes(c)) return { item: it, unit: 0 }
    const u = it.units.find(x => x.barcode === c)
    if (u) return { item: it, unit: u.id }
  }
  return null
}

export const MOVE_KINDS = ['receive', 'sale', 'sale_back', 'void_waste', 'fail_waste', 'adjust', 'cost_adjust', 'refill', 'count_gain', 'count_loss',
  'waste', 'waste_back', 'receive_back', 'supplier_return', 'make_in', 'make_out', 'transfer_out', 'transfer_in'] as const

// ---- counts (§10) ----
export type CountStatus = 'counting' | 'submitted' | 'posted' | 'voided'
export interface StockCountBrief {
  id: number; no: string; name: string; sheet_id: number | null; status: CountStatus; blind: boolean; by: string
  created_at: string; submitted_at?: string; posted_at?: string; lines: number; counted: number; over: number
  // what it came to (盘亏 ≤ 0, 盘盈 ≥ 0), for who may see costs
  loss?: number; gain?: number
}
export interface CountSheet {
  id: number; name: string; full: boolean; item_ids: number[]; place_ids: number[]; category_ids: number[]; user_ids: number[]
  blind: boolean; auto_post: boolean; items: number; open?: StockCountBrief; last_done?: string
  // the route and who counts each place (docs/INVENTORY_FORM_DESIGN.md §9; stockCount.ts)
  place_order: number[]; item_order: number[]; people: { place_id: number; user_id: number }[]
  // 轮着盘 (27.18): every item once in so many days, the A ones every time; how many a count covers today
  rotate_days: number | null; per_day?: number
}
export interface CountPerson { id: number; name: string; role: string }
export interface StockCountLine {
  stock_item_id: number; name: string; unit: string; units: StockUnit[]; barcodes: string[]; place: string; place_id: number
  qty: number | null; typed: string; counted_at?: string; counted_by?: string; recount: boolean; recount_by?: number
  // only when the books show: the book of the moment it was written, what
  // orders not made yet held then, the first count of a line asked again
  book?: number; pending?: number; first_qty?: number; diff?: number; pct?: number; over?: boolean; amount?: number
  // another count (its number) taken after this line was written changed its
  // book: taking this one leaves the line as it is (KC9); counted again, it counts
  overtaken?: string
  // counting while open (docs/INVENTORY_DESIGN.md 27.18; stockCountLive.ts):
  // kept in several places, counted in each; written with no network, when
  // (late: a day or more before it came in); what to look at first; of what
  // orders hold, what is being made; what wastes waiting to be approved hold
  parts?: CountPart[]; written_at?: string; late?: boolean; hints?: CountHint[]; making?: number; waiting?: number
}
export interface StockCount extends Omit<StockCountBrief, 'lines'> {
  see_book: boolean; recounting: boolean; can_check: boolean; lines: StockCountLine[]
  limits?: { amount: number; pct: number }
  // its places in order, who counts and took each; split: the sheet gives places to people
  places: CountPlace[]; split: boolean
  // lines another count took first
  overtaken: number
  // what to look at before counting (截点, 27.18)
  cutoff: CountHint[]
}
export interface CountPlace {
  place_id: number; name: string; lines: number; counted: number; items: string[]
  user_id: number | null; user: string; by_id: number | null; by: string; names: string[]; mine: boolean
}
export interface StockABCRow { stock_item_id: number; class: 'A' | 'B' | 'C'; amount?: number }

// a count's units, the largest first, then the base unit (id 0, factor 1000)
export function countUnits(l: { unit: string; units: StockUnit[] }): { id: number; name: string; factor: number }[] {
  return [...[...l.units].sort((a, b) => b.factor - a.factor).map(u => ({ id: u.id, name: u.name, factor: u.factor })),
    { id: 0, name: l.unit, factor: MILLI }]
}
// "8 盒 300 ml" back into its boxes: a number before each unit's name (the
// longest name that fits, countSplit.ts); what does not read so goes all in
// the base unit
export function splitCount(l: { unit: string; units: StockUnit[]; qty: number | null; typed: string }): Record<number, string> {
  const us = countUnits(l)
  if (l.qty == null) return {}
  const got = readCount(l.typed, us)
  if (got) {
    let sum = 0
    for (const u of us) if (got[u.id] != null) sum += Math.round(Number(got[u.id]) * u.factor)
    if (sum === l.qty) return got
  }
  return { 0: qtyNum(l.qty) }
}
// what the boxes come to: the quantity and how it was written
export function joinCount(l: { unit: string; units: StockUnit[] }, boxes: Record<number, string>): { qty: number | null; typed: string } {
  let qty = 0
  let any = false
  const parts: string[] = []
  for (const u of countUnits(l)) {
    const v = (boxes[u.id] ?? '').toString().trim()
    if (v === '' || !(Number(v) >= 0)) continue
    any = true
    qty += Math.round(Number(v) * u.factor)
    parts.push(`${Number(v)} ${u.name}`)
  }
  return any ? { qty, typed: parts.join(' ') } : { qty: null, typed: '' }
}
// a difference as "+50 g" / "−0.78 kg"
export const signedQty = (q: number, unit: string) => (q > 0 ? '+' : q < 0 ? '−' : '') + qtyText(Math.abs(q), unit)
// a share in tenths of a percent: −186 → "−18.6%"
export const pctText = (p: number) => (p > 0 ? '+' : p < 0 ? '−' : '') + (Math.abs(p) / 10).toFixed(1).replace(/\.0$/, '') + '%'

// ---- waste (§11) ----
export interface WasteReason { id: number; code: string; name: string; photo: boolean; wasted: boolean; archived: boolean }
// a built-in reason in the reader's language unless renamed; 退货损耗 is "void"
export const reasonName = (r: { code: string; name: string }) => r.name || t('kc.ws.r.' + (r.code || 'other'))
export type WasteStatus = 'waiting' | 'rejected' | 'posted' | 'voided'
export interface Waste {
  id: number; no: string; status: WasteStatus; reason: WasteReason; item_name: string; portions: number | null
  note: string; reject_note: string; total: number | null; by: string; mine: boolean; created_at: string
  posted_at?: string; posted_by: string; voided_at?: string; voided_by: string; undo_until?: string
  photos: number[]; lines: StockDocLine[]
  // 送失败带回 (docs/FAIL_WASTE_STATS_DESIGN.md §3.3): the failed delivery it
  // came back with, and what of its goods was wasted and put back
  order?: { id: number; no: string; code: string; reason?: string; fault: string; rider?: string }
  goods?: { name: string; qty: number; back?: number }[]
  // 换骑手重做 (docs/RIDER_SWAP_DESIGN.md §4.9): the order made again, the
  // rider who carried the portion and what they did with it
  swap?: { order_id: number; no: string; rider: string; old: 'bring' | 'toss' | '' }
}
export interface VoidWaste { void_id: number; order_no: string; name: string; qty: number; at: string; amount: number | null; by: string }
export interface WasteList { wastes: Waste[]; voids: VoidWaste[]; waiting: number }
export interface WastePreview { item_name: string; lines: StockDocLine[]; total: number | null; wait: boolean; limit: number | null }
export interface WasteChoice { id: number; name: string; group: string; spec: boolean; template_id: number }
export interface WasteProduct { id: number; name: string; mode: string; choices: WasteChoice[] }
export interface WasteReport {
  from: string; from_day: string; days: number; total: number | null; last_total: number | null; purchases: number | null
  waiting: number; waiting_amount: number | null; voids: number; void_amount: number | null
  reasons: { reason: WasteReason; n: number; amount: number | null }[]
  items: { stock_item_id: number; name: string; unit: string; qty: number; amount: number | null }[]
  people: { name: string; n: number; amount: number | null }[]
}
// what a waste is: the product and its portions, or its stock items
export function wasteWhat(w: { item_name: string; portions: number | null; lines: StockDocLine[]; goods?: Waste['goods'] }): string {
  if (w.item_name) return `${w.item_name} × ${w.portions ?? 1}`
  // a failed delivery's: the goods wasted, not their stock items
  const gs = (w.goods ?? []).filter(g => g.qty > 0)
  if (gs.length) {
    const names = gs.map(g => `${g.name} × ${g.qty}`)
    return names.length > 2 ? names.slice(0, 2).join('、') + '…' : names.join('、')
  }
  const names = w.lines.map(l => `${l.name} ${qtyText(l.unit_qty, l.unit_name)}`)
  return names.length > 2 ? names.slice(0, 2).join('、') + '…' : names.join('、')
}

extend({
  'kc.b.r.photo_add': ['拍照', 'Take a photo'],
  'kc.sub': ['原料、包材和按件卖的商品，卖一份自动扣一份', 'Ingredients, packaging and items sold by the piece; every sale takes its share'],
  'kc.off.title': ['库存还没打开', 'Stock is not on yet'],
  'kc.off.body': ['打开后，按配方卖的商品下单就扣原料，原料不够自动售罄；按件限量的商品不打开也能用。', 'Once on, items sold by recipe take their ingredients when ordered and sell out when they run short. Items limited by the piece work either way.'],
  'kc.off.go': ['打开库存', 'Turn stock on'],
  'kc.off.ask': ['请店主或经理在“库存设置”里打开', 'Ask the owner or a manager to turn it on in Stock settings'],
  'kc.on.done': ['库存已打开，已按你的店加了常用的库存品，可以改', 'Stock is on. Common stock items for your kind of store were added; change them as you like'],
  'kc.st.items': ['库存品', 'Stock items'],
  'kc.st.low': ['低于提醒', 'Running low'],
  'kc.st.out': ['卖完了', 'Run out'],
  'kc.st.negative': ['账面为负', 'Below zero'],
  'kc.st.worth': ['库存金额', 'Stock value'],
  'kc.so.title': ['因为库存自动售罄的商品', 'Sold out by their stock'],
  'kc.so.why': ['缺 {why}', 'Out of {why}'],
  'kc.so.opts': ['这些选项卖完了：{names}', 'These choices are out: {names}'],
  'kc.so.platforms': ['别忘了在 {names} 上也关掉这些商品', 'Remember to switch these off on {names} too'],
  'kc.new': ['新建库存品', 'New stock item'],
  'kc.search': ['搜库存品', 'Search stock items'],
  'kc.f.all': ['全部', 'All'],
  'kc.f.cat_all': ['全部分类', 'All categories'],
  'kc.col.name': ['库存品', 'Stock item'],
  'kc.col.class': ['种类', 'Kind'],
  'kc.col.book': ['账面', 'On the book'],
  'kc.col.avg': ['平均成本', 'Average cost'],
  'kc.col.amount': ['金额', 'Value'],
  'kc.col.stop': ['卖完就停', 'Stop when out'],
  'kc.col.time': ['时间', 'Time'],
  'kc.col.kind': ['类型', 'Kind'],
  'kc.col.qty': ['数量', 'Quantity'],
  'kc.col.ref': ['单号', 'Number'],
  'kc.col.by': ['操作人', 'By'],
  'kc.pending': ['其中 {n} 已下单还没做', '{n} ordered, not made yet'],
  'kc.held': ['待扣减 {n}（调拨在途）· 能用 {m}', 'To deduct {n} (transfers on the way) · free {m}'],
  'kc.used': ['{n} 个商品在用', 'Used by {n} items'],
  'kc.for_item': ['按件卖的商品', 'Item sold by the piece'],
  // the base units' names (UNIT_CODES)
  'kc.u.g': ['克', 'g'],
  'kc.u.kg': ['千克', 'kg'],
  'kc.u.ml': ['毫升', 'ml'],
  'kc.u.l': ['升', 'L'],
  'kc.u.pc': ['个', 'pc'],
  'kc.empty': ['还没有库存品', 'No stock items yet'],
  'kc.none_match': ['没有符合的库存品', 'Nothing matches'],
  'kc.status.ok': ['正常', 'OK'],
  'kc.status.low': ['偏低', 'Low'],
  'kc.status.out': ['没了', 'Out'],
  'kc.status.negative': ['为负', 'Below zero'],
  'kc.status.made': ['现做，扣原料', 'Made as sold'],
  'kc.class.raw': ['原料', 'Ingredient'],
  'kc.class.pack': ['包材', 'Packaging'],
  'kc.class.semi': ['半成品', 'Prepared'],
  'kc.class.product': ['成品', 'Product'],
  'kc.class.supply': ['物料', 'Supplies'],
  'kc.mv.receive': ['入库', 'Goods in'],
  'kc.mv.sale': ['销售出库', 'Sold'],
  'kc.mv.sale_back': ['销售冲回', 'Sale undone'],
  'kc.mv.void_waste': ['退货损耗', 'Returned, wasted'],
  'kc.mv.fail_waste': ['送失败损耗', 'Failed delivery, wasted'],
  'kc.mv.adjust': ['调整', 'Adjusted'],
  'kc.mv.cost_adjust': ['成本补差', 'Cost made good'],
  'kc.mv.refill': ['每日补满', 'Daily refill'],
  'kc.mv.count_gain': ['盘盈', 'Count: more'],
  'kc.mv.count_loss': ['盘亏', 'Count: short'],
  'kc.mv.takeout': ['外卖单另扣', 'Every takeout order'],
  'kc.mv.all': ['全部类型', 'All kinds'],
  'kc.mv.item_all': ['全部库存品', 'All stock items'],
  'kc.mv.more': ['更早的', 'Earlier'],
  'kc.mv.none': ['还没有流水', 'No moves yet'],
  // the stock item form
  'kc.it.edit': ['改库存品', 'Edit stock item'],
  'kc.it.name': ['名称', 'Name'],
  'kc.it.class': ['种类', 'Kind'],
  'kc.it.cat': ['分类', 'Category'],
  'kc.it.no_cat': ['不分类', 'No category'],
  'kc.it.unit': ['基本单位', 'Base unit'],
  'kc.it.unit_hint': ['配方和账面都用这个单位，用过之后不能改', 'Recipes and the book use this unit; it cannot change once used'],
  'kc.it.units': ['包装单位', 'Packing units'],
  'kc.it.units_hint': ['进货按什么买：1 盒 = 1000 ml', 'How you buy it: 1 box = 1000 ml'],
  'kc.it.unit_name': ['单位名', 'Unit'],
  'kc.it.factor': ['等于多少{unit}', 'How many {unit}'],
  'kc.it.buy_default': ['进货默认', 'Buy in this'],
  'kc.it.add_unit': ['加包装单位', 'Add a packing unit'],
  'kc.it.parts': ['一批用什么做', 'What one batch takes'],
  'kc.it.batch': ['一批做出多少', 'One batch makes'],
  'kc.it.semi_hint': ['卖的时候按配比拆成原料扣（熟珍珠 → 生珍珠 + 黑糖）', 'Sales take the ingredients it is made of (cooked pearls → raw pearls + sugar)'],
  'kc.it.add_part': ['加一样原料', 'Add an ingredient'],
  'kc.it.stop': ['卖完就停', 'Stop selling when it runs out'],
  'kc.it.stop_hint': ['账面不够一份时，用到它的商品自动售罄', 'Items that use it sell out when the book has less than a portion'],
  'kc.it.alert': ['低于多少提醒', 'Alert below'],
  'kc.it.alert_days': ['或不够几天用时提醒（天）', 'Or alert when it lasts fewer days than'],
  'kc.it.daily_use': ['最近平均每天用 {q}', 'Lately {q} a day on average'],
  'kc.it.no_use': ['还不知道每天用多少：卖几天后会自动算出来', 'Daily use not known yet: it is worked out after a few days of sales'],
  'kc.it.par': ['平时备多少', 'Usually keep'],
  'kc.it.note': ['备注', 'Note'],
  'kc.it.archive': ['停用', 'Stop using'],
  'kc.it.archive_confirm': ['停用“{name}”？以后不能再选它', 'Stop using “{name}”? It can no longer be chosen'],
  'kc.it.saved': ['已保存', 'Saved'],
  'kc.it.pick': ['选库存品', 'Choose a stock item'],
  'kc.it.barcodes': ['条码', 'Barcodes'],
  'kc.it.barcodes_ph': ['扫码或输入，多个用逗号隔开', 'Scan or type; separate several with commas'],
  'kc.it.barcodes_hint': ['一件商品可以有几个条码；包装单位可以有自己的箱码，扫一下就是 1 箱', 'A product may have several codes; a packing unit may have its own (scanning it is one of the unit)'],
  'kc.it.unit_code': ['箱码', 'Unit code'],
  'kc.rc.scan': ['扫条码', 'Scan a barcode'],
  'kc.rc.scan_ph': ['用扫码枪扫，或输入后按回车', 'Scan, or type and press Enter'],
  'kc.rc.scan_none': ['没有库存品用这个条码：{code}', 'No stock item has the code {code}'],
  'kc.rc.scan_hit': ['{name} +1 {unit}', '{name} +1 {unit}'],
  'kc.err.BARCODE_TAKEN': ['条码 {code} 已经是“{name}”的', 'The code {code} is already on “{name}”'],
  // receiving
  'kc.rc.new': ['收货入库', 'Take goods in'],
  'kc.rc.supplier': ['供应商', 'Supplier'],
  'kc.rc.supplier_ph': ['比如：菜市场、马尼拉乳业', 'For example: the market, the dairy'],
  'kc.rc.note': ['备注', 'Note'],
  'kc.rc.unit': ['单位', 'Unit'],
  'kc.rc.qty': ['数量', 'Quantity'],
  'kc.rc.price': ['单价', 'Unit price'],
  'kc.rc.amount': ['小计', 'Line total'],
  'kc.rc.total': ['合计 {amount}', 'Total {amount}'],
  'kc.rc.add_line': ['加一行', 'Add a line'],
  'kc.rc.post': ['确认入库', 'Take in'],
  'kc.rc.posted': ['{no} 已入库', '{no} taken in'],
  'kc.rc.none': ['还没有入库单', 'Nothing taken in yet'],
  'kc.rc.lines': ['{n} 样', '{n} lines'],
  'kc.rc.need_line': ['至少一行，每行选库存品、填数量', 'Add at least one line, each with a stock item and a quantity'],
  'kc.rc.last': ['上次 {price}', 'Last {price}'],
  // settings
  'kc.set.enabled': ['打开库存', 'Stock is on'],
  'kc.set.enabled_hint': ['打开后按配方扣原料、原料不够自动售罄。关掉后配方先不扣，按件限量照常', 'When on, recipes take their ingredients and items sell out when short. When off, recipes take nothing; limits by the piece still work'],
  'kc.set.hint': ['顾客看到“仅剩 N 份”', 'Customers see “only N left”'],
  'kc.set.hint_n': ['剩 {n} 份及以下时显示（0 = 不显示）', 'From {n} down (0 = never)'],
  'kc.set.extras': ['每张外卖单另扣', 'Every takeout order also takes'],
  'kc.set.extras_hint': ['外卖和自取的单每张扣一次，比如外卖袋、一套餐具；堂食不扣，加单不重复扣', 'Taken once per delivery or pickup order, such as a bag or a set of cutlery; not for orders eaten in, not again for add-ons'],
  'kc.set.extras_add': ['添加', 'Add'],
  'kc.set.cats': ['库存品分类', 'Stock categories'],
  'kc.set.places': ['存放位置', 'Storage places'],
  'kc.set.places_hint': ['冷库、干货架、吧台……盘点时按位置走', 'Cold room, dry shelf, bar… counts follow the places'],
  'kc.set.add': ['添加', 'Add'],
  'kc.set.saved': ['已保存', 'Saved'],
  // the item's 用料 tab
  'kc.us.title': ['用料（库存）', 'Stock it takes'],
  'kc.us.none': ['不管库存', 'Not from stock'],
  'kc.us.count': ['按件', 'By the piece'],
  'kc.us.recipe': ['按配方', 'By recipe'],
  'kc.us.count_hint': ['卖一份扣一份，卖完自动售罄（以前的“限量”）', 'Each sale takes one; it sells out by itself when none are left (the old limit)'],
  'kc.us.have': ['现在有几份', 'How many there are now'],
  'kc.us.refill': ['每天开店前自动补到几份', 'Fill up to this many before opening each day'],
  'kc.us.refill_ph': ['不补', 'No refill'],
  'kc.us.refill_hint': ['开店前两小时补到这个数（多的不减），按最近进价记一条“每日补满”', 'Two hours before opening it is filled up to this (more is left as it is), at the last purchase price, as a daily refill'],
  // by the piece out of a stock item the store has; 挂到商品 (docs/INVENTORY_DESIGN.md §27.19)
  'kc.us.src': ['扣哪一样库存品', 'Taken out of'],
  'kc.us.src_own': ['单独记份数（不连进货，在这里填有几份）', 'Its own count (not linked to purchases; set how many here)'],
  'kc.us.src_own_hint': ['适合自己做的、每天限量卖的；进货收到的东西请选下面库存里那一样', 'For things made here and sold in a set number a day; for goods you receive, pick that stock item below'],
  'kc.us.src_have': ['现有 {q}', '{q} now'],
  'kc.us.src_hint': ['卖一份扣 1 {unit}；进货、盘点在“库存”里记', 'Each sale takes 1 {unit}; receive and count it under Stock'],
  'kc.us.src_tip': ['库存里有“{name}”，现有 {q}；卖的是它就改扣它', 'Stock has “{name}” with {q}; if that is what you sell, take it out of that'],
  'kc.us.src_use': ['改扣它', 'Take it from that'],
  'kc.us.src_now': ['现在有 {q}（在“库存”里入库、盘点，这里不改）', '{q} now (received and counted under Stock, not here)'],
  'kc.us.src_nostop': ['“{name}”没勾“卖完就停”，卖完了商品也不会自动售罄；要的话在库存品里勾上', '“{name}” does not stop selling when it runs out, so the item will not sell out by itself; tick it on the stock item if you want that'],
  'kc.sl.title': ['卖出商品时扣它', 'Sell an item out of it'],
  'kc.sl.each': ['商品“{name}”卖一份扣 1 {unit}（按件）', 'The item “{name}” takes 1 {unit} a sale (by the piece)'],
  'kc.sl.hint': ['有同名的商品，默认挂上；以后在商品的“用料”里也能改', 'An item has this name, so it is ticked; you can change it later on the item’s stock settings'],
  'kc.sl.recipe': ['商品“{name}”已经按配方扣库存，没动它', '“{name}” already takes stock by recipe; left as it is'],
  'kc.sl.count': ['商品“{name}”已经按件扣“{stock}”，没动它', '“{name}” already takes “{stock}” by the piece; left as it is'],
  'kc.sl.hq': ['商品“{name}”是总部商品，用料按总部定的', '“{name}” is a head office item; its stock is as the head office set'],
  'kc.sl.semi': ['现做现扣的半成品不能按件卖', 'A prepared item made as it is used cannot be sold by the piece'],
  'kc.sl.sheet': ['把“{name}”挂到商品上', 'Sell “{name}” as an item'],
  'kc.sl.sheet_hint': ['选一个还没扣库存的商品：以后它卖一份扣 1 {unit}（按件），卖完就停开着时卖完自动售罄', 'Pick an item that takes nothing from stock yet: from now on each sale takes 1 {unit} (by the piece), and it sells out by itself when none are left if “stop selling when out” is on'],
  'kc.sl.search': ['搜商品名称', 'Search items'],
  'kc.sl.go': ['挂上', 'Use'],
  'kc.sl.none': ['没有找到商品', 'No items found'],
  'kc.sl.done': ['已挂到商品上，卖出就扣库存', 'Done: selling the item now takes it from stock'],
  'kc.sl.idle': ['还没商品在扣', 'No item takes it yet'],
  'kc.sl.off': ['商品已不按件扣它，可以停用', 'Its item no longer takes it; you can stop using it'],
  'kc.sl.link': ['挂到商品', 'Sell as an item'],
  'kc.err.STOCK_ITEM_OWN': ['这是别的商品自己的份数，不能拿来扣', 'That one is another item’s own count and cannot be taken from'],
  'kc.err.STOCK_SEMI_EXPAND': ['现做现扣的半成品没有账面，不能按件卖', 'A prepared item made as it is used has no stock level and cannot be sold by the piece'],
  'kc.err.ITEM_TAKES_STOCK': ['这个商品已经在扣库存了，到商品的“用料”里改', 'This item already takes stock; change it on the item’s stock settings'],
  'kc.us.recipe_hint': ['卖一份扣这些原料，可以按规格分别写', 'Each portion takes these; write them per size if they differ'],
  'kc.us.recipe_off': ['按配方扣要先打开库存', 'Turn stock on to take by recipe'],
  'kc.us.save_first': ['先保存商品，再设用料', 'Save the item first, then set what it takes'],
  'kc.us.all_specs': ['所有规格', 'Every size'],
  'kc.us.only.': ['都扣', 'Always'],
  'kc.us.only.takeout': ['外卖才扣', 'Takeout only'],
  'kc.us.only.dine_in': ['堂食才扣', 'Dine-in only'],
  'kc.us.add_row': ['加一样', 'Add a line'],
  'kc.us.per': ['每份', 'Each'],
  'kc.us.cost_spec': ['{spec}：一份成本 {cost}', '{spec}: a portion costs {cost}'],
  'kc.us.left': ['还能做 {n} 份', '{n} more can be made'],
  'kc.us.no_price': ['这些还没有进价，成本先不算：{names}', 'No price yet for: {names}'],
  'kc.us.choices': ['选项用料', 'What choices take'],
  'kc.us.choices_hint': ['默认用选项模板里写的；这件商品不一样就点“单独改”', 'The option template says what each choice takes; change it for this item alone if it differs'],
  'kc.us.from_tpl': ['模板', 'Template'],
  'kc.us.own_tag': ['本商品单独改', 'This item only'],
  'kc.us.own_btn': ['单独改', 'Change for this item'],
  'kc.us.own_back': ['恢复模板', 'Back to the template'],
  'kc.us.takes_none': ['不扣', 'Takes nothing'],
  'kc.us.tpl_was': ['模板：{text}', 'Template: {text}'],
  'kc.us.svc_title': ['耗材（库存）', 'Supplies it uses'],
  'kc.us.svc_hint': ['做一次扣这些耗材（染发膏、手套），结账时扣；耗材不够也不会挡住预约', 'Each time it is done it uses these supplies (dye, gloves), taken at checkout; running short never stops a booking'],
  'kc.us.add_qty': ['加 {qty}', 'Adds {qty}'],
  'kc.us.adjust': ['{name} {pct}', '{name} {pct}'],
  // option templates
  'kc.ts.btn': ['用料', 'Stock'],
  'kc.ts.hint': ['选了这个选项多扣什么（加珍珠 +40 g），或者配方里某样按比例增减（少糖：果糖 −50%）', 'What a choice adds (extra pearls +40 g), or how it changes a recipe line (less sugar: syrup −50%)'],
  'kc.ts.add': ['加', 'Adds'],
  'kc.ts.adjust': ['调整 %', 'Changes by %'],
  'kc.ts.saved': ['选项用料已保存', 'Saved'],
  'kc.ts.off': ['先在“库存设置”打开库存', 'Turn stock on in Stock settings first'],
  // the menu's 还能做
  'kc.mx.out': ['缺 {why}', 'Out of {why}'],
  'kc.mx.recipe': ['按配方', 'By recipe'],
  'kc.mx.recipe_edit': ['这个商品按配方扣库存，在商品的“用料”里改', 'This item takes stock by recipe; change it under its stock settings'],
  'kc.err.STOCK_UNIT_USED': ['这个库存品已经在用，不能改基本单位', 'This stock item is in use; its base unit cannot change'],
  'kc.err.STOCK_ITEM_USED': ['还有商品在用它，先从商品的用料里拿掉', 'Items still use it; take it out of their recipes first'],
  'kc.err.STOCK_SEMI_LOOP': ['半成品不能用到自己', 'A prepared item cannot be made of itself'],
  'kc.err.INVENTORY_OFF': ['库存还没打开', 'Stock is not on'],
  'kc.err.DOC_UNDONE': ['这张单已经撤销了', 'This document was undone already'],
  'kc.err.STATEMENT_TOO_LONG': ['这段日子的记录太多，一张对账单列不下，请把日期选短一些', 'Too many entries for one statement: choose fewer days'],
  'kc.err.UNDO_TOO_LATE': ['期初单只能在 7 天内撤销', 'An opening document can be undone for 7 days only'],
  'kc.mv.opening': ['期初', 'Opening stock'],
  'kc.mv.undone': ['撤销', 'Undone'],
  // Excel 期初 (§5.6)
  'kc.op.btn': ['Excel 期初', 'Opening stock from Excel'],
  'kc.op.title': ['用 Excel 导入期初库存', 'Opening stock from a sheet'],
  'kc.op.how': ['一行一样库存品：名称、种类、基本单位、包装单位、条码、存放位置、期初数量、单价、预警量、标准量。没有的库存品会新建，已有的按名称对上。导入生成一张期初单，7 天内可以整张撤销。', 'One stock item a row: name, kind, base unit, packing units, barcodes, place, opening quantity, price, alert level, usual level. Stock items not there yet are made; those there are matched by name. Taking the sheet makes one opening document, which can be undone as a whole for 7 days.'],
  'kc.op.template': ['下载模板', 'Download the template'],
  'kc.op.pick': ['选择 Excel 文件', 'Choose the Excel file'],
  'kc.op.reading': ['正在读取…', 'Reading…'],
  'kc.op.counts': ['新建 {new} 样 · 已有 {exists} 样 · 有错 {error} 行', '{new} new · {exists} there already · {error} rows wrong'],
  'kc.op.fix': ['有错的行改好后重新选择文件；有错时一行都不会导入', 'Fix the rows marked wrong and choose the file again; nothing is taken while a row is wrong'],
  'kc.op.total': ['期初金额 {amount}', 'Opening value {amount}'],
  'kc.op.col.row': ['行', 'Row'],
  'kc.op.col.result': ['结果', 'Result'],
  'kc.op.col.have': ['现在账面', 'Book now'],
  'kc.op.r.new': ['新建', 'New'],
  'kc.op.r.exists': ['已有', 'There already'],
  'kc.op.r.error': ['有错', 'Wrong'],
  'kc.op.go': ['确认导入', 'Take the sheet'],
  'kc.op.done': ['已导入：{no}', 'Taken in: {no}'],
  'kc.op.done_none': ['已导入库存品，没有期初数量', 'Stock items taken; no opening quantities'],
  'kc.op.list': ['期初单', 'Opening documents'],
  'kc.op.undo': ['撤销', 'Undo'],
  'kc.op.undo_confirm': ['撤销 {no}？数量按现在的平均成本整张退出，新建的库存品保留', 'Undo {no}? Its quantities go back out at the average cost of now; the stock items made stay'],
  'kc.op.undone': ['已撤销', 'Undone'],
  'kc.op.undo_until': ['{when} 前可撤销', 'Can be undone until {when}'],
  'kc.op.e.name': ['名称要填，最多 60 个字', 'A name of up to 60 characters'],
  'kc.op.e.same': ['和上面一行是同一样库存品', 'The same stock item as a row above'],
  'kc.op.e.class': ['种类只能是：原料、包材、半成品、成品、物料', 'Kind: raw, pack, semi, product or supply (or 原料, 包材, 半成品, 成品, 物料)'],
  'kc.op.e.unit': ['新的库存品要写基本单位（g、ml、个……）', 'A new stock item needs its base unit (g, ml, pc…)'],
  'kc.op.e.unit_differs': ['这个库存品已有，基本单位不一样', 'The stock item there already has another base unit'],
  'kc.op.e.units': ['包装单位这样写：盒=1000; 箱=12000（等于多少基本单位），已有的要和原来一样', 'Packing units like 盒=1000; 箱=12000 (in base units); those there already must match'],
  'kc.op.e.qty': ['期初数量要是 0 或以上的数字', 'The quantity is a number from 0'],
  'kc.op.e.qty_unit': ['数量单位要是基本单位或包装单位之一', 'The quantity is in the base unit or a packing unit'],
  'kc.op.e.price': ['单价要是 0 或以上的数字', 'The price is a number from 0'],
  'kc.op.e.alert': ['预警量要是 0 或以上的数字（基本单位）', 'The alert level is a number from 0, in base units'],
  'kc.op.e.par': ['标准量要是 0 或以上的数字（基本单位）', 'The usual level is a number from 0, in base units'],
  'kc.op.e.barcode': ['条码是 4–32 位字母和数字', 'A barcode is 4 to 32 letters and digits'],
  'kc.op.e.barcode_taken': ['这个条码别的库存品在用', 'Another stock item has this barcode'],
  'kc.op.e.category': ['分类最多 40 个字', 'A category is up to 40 characters'],
  'kc.op.e.place': ['存放位置最多 30 个字', 'A place is up to 30 characters'],
  'kc.op.e.for_item': ['这是按件卖的商品，在商品的“用料”里填现在有几份', 'Sold by the piece: set how many there are on the item'],
  // the workbench's 库存 (§15)
  'kc.wk.title': ['库存', 'Stock'],
  'kc.wk.hint': ['只看数量；收货时照送货单填', 'Quantities only; take goods in as the delivery note says'],
  'kc.wk.receive': ['收货', 'Take goods in'],
  'kc.wk.search': ['搜库存品', 'Search stock'],
  'kc.wk.more': ['还有 {n} 样，搜一下', '{n} more: search'],
  'kc.wk.recent': ['最近收货', 'Lately taken in'],
  // the staff page
  // counts (§10)
  'kc.ct.sheets': ['盘点表', 'Count sheets'],
  'kc.ct.sheets_hint': ['盘什么、谁来盘，比如“每天收档：贵的 8 样”“每周日全盘”', 'What to count and who counts it, such as “closing: the 8 dear ones” or “everything on Sundays”'],
  'kc.ct.new_sheet': ['新建盘点表', 'New count sheet'],
  'kc.ct.edit_sheet': ['改盘点表', 'Edit the count sheet'],
  'kc.ct.items_n': ['{n} 样', '{n} items'],
  'kc.ct.full': ['全盘', 'Everything'],
  'kc.ct.blind': ['盲盘', 'Blind'],
  'kc.ct.not_blind': ['看得到账面', 'Book shown'],
  'kc.ct.auto': ['交了就生效', 'Taken when handed in'],
  'kc.ct.who_all': ['谁都可以盘', 'Anyone may count'],
  'kc.ct.last': ['上次生效 {when}', 'Last taken {when}'],
  'kc.ct.never': ['还没盘过', 'Never counted'],
  'kc.ct.start': ['开始盘点', 'Start counting'],
  'kc.ct.continue': ['继续盘', 'Go on counting'],
  'kc.ct.check': ['去核对', 'Check it'],
  'kc.ct.archive_confirm': ['停用盘点表“{name}”？已有的盘点单保留', 'Stop using the count sheet “{name}”? Its counts stay'],
  'kc.ct.none_sheets': ['还没有盘点表', 'No count sheets yet'],
  'kc.ct.counts': ['盘点单', 'Counts'],
  'kc.ct.none': ['还没有盘点单', 'No counts yet'],
  'kc.ct.status.counting': ['盘点中', 'Counting'],
  'kc.ct.status.submitted': ['待确认', 'To check'],
  'kc.ct.status.posted': ['已生效', 'Taken'],
  'kc.ct.status.voided': ['已作废', 'Dropped'],
  'kc.ct.col.status': ['状态', 'Status'],
  'kc.ct.col.counted': ['已盘', 'Counted'],
  'kc.ct.col.over': ['超线', 'Past the line'],
  'kc.ct.col.result': ['盘亏 / 盘盈', 'Short / more'],
  'kc.ct.saved': ['盘点表已保存', 'Count sheet saved'],
  'kc.ct.abc': ['{c} 类', 'Class {c}'],
  // the count sheet form
  'kc.ct.f.name': ['名称', 'Name'],
  'kc.ct.f.name_ph': ['比如：每天收档 · 贵的 8 样', 'For example: closing, the 8 dear ones'],
  'kc.ct.f.what': ['盘什么', 'What to count'],
  'kc.ct.f.full': ['全部库存品（全盘）', 'Every stock item (a full count)'],
  'kc.ct.f.places': ['按存放位置全选', 'Everything in these places'],
  'kc.ct.f.cats': ['按分类全选', 'Everything in these categories'],
  'kc.ct.f.items': ['再挑几样', 'And these items'],
  'kc.ct.f.abc': ['选 A 类（{n} 样）', 'Pick the A items ({n})'],
  'kc.ct.f.abc_hint': ['A 类是最近 30 天出库金额占前 80% 的库存品，建议每天盘；B 类每周、C 类每月', 'A items took the first 80% of what went out in the last 30 days: count them daily; B weekly, C monthly'],
  'kc.ct.f.who': ['谁来盘', 'Who counts'],
  'kc.ct.f.who_hint': ['不选就是谁都可以盘；工作台员工要在员工页“库存（工作台）”勾“盘点”', 'None chosen: anyone may count. Workbench staff need “Count” ticked under “Stock (workbench)” on the staff page'],
  'kc.ct.f.blind_hint': ['盘的人看不到账面数，交上来以后核的人才看差异（建议）', 'Who counts does not see the book; who checks sees the differences once it is handed in (recommended)'],
  'kc.ct.f.auto_hint': ['没有超线的行就不用核对，交上就改账面', 'With no line past the line, it is taken as soon as it is handed in'],
  'kc.ct.f.need': ['选全盘，或者至少选一个位置、分类或库存品', 'Choose everything, or at least one place, category or item'],
  // counting
  'kc.ct.r.blind': ['盲盘：看不到账面数，照实际数写。交上去以后经理看差异。', 'A blind count: the book is hidden, so write what is there. A manager sees the differences once it is handed in.'],
  'kc.ct.r.mixed': ['可以混着写：几{unit} + 零头', 'Mix units: {unit} plus what is left'],
  'kc.ct.r.no_place': ['其他', 'Elsewhere'],
  'kc.ct.r.book': ['账面 {q}', 'Book {q}'],
  'kc.ct.r.pending': ['有 {q} 已下单还没出餐，照实际数', '{q} ordered and not made yet; count what is there'],
  'kc.ct.r.diff': ['差 {q}', 'Off by {q}'],
  'kc.ct.r.next': ['下一个', 'Next'],
  'kc.ct.r.submit': ['交上', 'Hand in'],
  'kc.ct.r.submit_left': ['还有 {n} 样没盘，没盘的不改账面。交上？', '{n} lines are not counted and stay as they are. Hand in?'],
  'kc.ct.r.scan_not_here': ['“{name}”不在这张盘点表上', '“{name}” is not on this count sheet'],
  'kc.ct.r.recounting': ['经理让你复盘这几行（也是盲的），别的行不用动', 'A manager asked for these lines again (blind too); leave the others'],
  'kc.ct.r.recount_tag': ['复盘', 'Again'],
  'kc.ws.asked_gone': ['要看的那张报损单找不到了', 'The write-off asked for is no longer there'],
  'kc.ct.r.kept': ['{n} 行还存在这台手机上、没交上去（原因见上面），不会丢，过一会儿自动再试', '{n} rows are still kept on this phone, not sent yet (see above). They are not lost and are tried again shortly'],
  'kc.ct.r.slow': ['{n} 行还存在这台手机上、没交上去：网络没有回应。不会丢，10 秒后自动再试', '{n} rows are still kept on this phone, not sent yet: the line does not answer. They are not lost and are tried again in 10 seconds'],
  'kc.ct.r.offline': ['没网：写下的已存在这台手机上，联网后自动补交', 'Offline: what you wrote is kept on this phone and sent when back online'],
  'kc.ct.r.drop': ['作废这张', 'Drop this count'],
  'kc.ct.r.drop_confirm': ['作废 {no}？写下的数都不要了', 'Drop {no}? What was written is thrown away'],
  'kc.ct.r.handed': ['{no} 已交上，等经理核对', '{no} handed in; a manager will check it'],
  'kc.ct.r.taken': ['{no} 已交上，账面已改', '{no} handed in and taken'],
  'kc.ct.r.dropped': ['{no} 已作废', '{no} dropped'],
  // checking
  'kc.ct.v.title': ['盘点单 {no} · {name}', 'Count {no} · {name}'],
  'kc.ct.v.time': ['写下的时间', 'Written at'],
  'kc.ct.v.book': ['那一刻的账面', 'Book then'],
  'kc.ct.v.pending': ['加回：已下单未出餐', 'Plus: ordered, not made'],
  'kc.ct.v.qty': ['实盘', 'Counted'],
  'kc.ct.v.diff': ['差异', 'Difference'],
  'kc.ct.v.amount': ['差异金额', 'Its worth'],
  'kc.ct.v.pct': ['差了账面的', 'Of the book'],
  'kc.ct.v.over': ['超线', 'past the line'],
  'kc.ct.v.total': ['盘亏 / 盘盈', 'Short / more'],
  'kc.ct.v.first': ['第一次 {q}', 'First {q}'],
  'kc.ct.v.by': ['{name} 盘', 'Counted by {name}'],
  'kc.ct.v.not_counted': ['没盘，不改账面', 'Not counted; stays as it is'],
  'kc.ct.v.over_note': ['{n} 行超过“单行差 {amount} 或 {pct}%”的线。可以让另一个人再数一次（复盘也是盲的）。', '{n} lines are past the line ({amount} or {pct}% a line). Someone else may count them again (blind too).'],
  'kc.ct.v.live_note': ['营业中也能盘：每行按写下那一刻的账面算，之后卖掉的不算差异。已下单还没出餐的已经从账面扣了、东西还在，算差异时加回去。', 'Counting while open: each line is against the book of the moment it was written, so later sales do not count. What was ordered and not made yet was taken from the book but is still there, so it is added back.'],
  'kc.ct.v.foot': ['确认后账面改成实盘数，差额记“盘盈 / 盘亏”，金额按平均成本。', 'Once taken, the book becomes what was counted; the differences go down as more or short, at the average cost.'],
  'kc.ct.v.recount': ['让人复盘 {n} 行', 'Count {n} lines again'],
  'kc.ct.v.recount_who': ['谁来复盘', 'Who counts them again'],
  'kc.ct.v.anyone': ['谁都可以', 'Anyone'],
  'kc.ct.v.post': ['确认生效', 'Take it'],
  'kc.ct.v.post_confirm': ['确认 {no} 生效？账面改成实盘数，生效后不能撤回', 'Take {no}? The book becomes what was counted; this cannot be undone'],
  'kc.ct.v.void': ['作废', 'Drop'],
  'kc.ct.v.posted': ['{no} 已生效', '{no} taken'],
  'kc.ct.v.asked': ['已让人复盘 {n} 行', 'Asked for {n} lines again'],
  // another count was taken after a line was written (KC9, docs/INVENTORY_DESIGN.md 27.17)
  'kc.ct.v.overtaken': ['写下以后 {no} 先生效改过账面：生效时这一行不改账面，要算就复盘', '{no} was taken after this was written: taking this count leaves the line as it is; count it again to take it'],
  'kc.ct.v.overtaken_note': ['{n} 行写下以后，另一张盘点单先生效改过账面。这几行生效时不改账面（不会重复扣），已勾上复盘；重新数过的照常算。', '{n} lines were written before another count changed their books. Taking this count leaves them as they are (nothing is taken twice); they are ticked to be counted again, and counted again they count.'],
  'kc.ct.r.overtaken': ['{no} 刚盘过这一样，再数一次', '{no} has just counted this: count it again'],
  'kc.gd.w.overtaken': ['第 {row} 行 {name}：{no} 刚盘过，再数一次', 'Row {row} {name}: {no} has just counted it, count it again'],
  'kc.ct.v.counting': ['还在盘，交上以后才能核对', 'Still being counted; it can be checked once handed in'],
  'kc.err.COUNT_WAITING': ['这张盘点表上一次的盘点还等着核对，先核对或作废', 'The last count of this sheet waits to be checked; check or drop it first'],
  'kc.err.COUNT_EMPTY': ['这张盘点表现在没有库存品', 'The count sheet covers no stock item now'],
  'kc.err.COUNT_CLOSED': ['这张盘点单已经交上或结束了', 'This count was handed in or closed'],
  'kc.err.COUNT_UNFINISHED': ['先盘几行（让复盘的行都要写）再交', 'Count some lines first (every line asked again too)'],
  'kc.err.COUNT_NOT_WAITING': ['只有交上来的盘点单能复盘', 'Only a count handed in can be counted again'],
  'kc.err.NOT_YOUR_COUNT': ['这张盘点表分给了别人', 'This count sheet is for someone else'],
  // settings
  'kc.set.count': ['盘点差异的线', 'When a count line is past the line'],
  'kc.set.count_amount': ['单行差多少钱', 'A line off by this much'],
  'kc.set.count_pct': ['或差账面的百分之几', 'Or off the book by this %'],
  'kc.set.count_hint': ['超线的行标红，可以让人复盘；设 0 就不看这一项', 'Lines past it show red and may be counted again; 0 leaves it out'],
  // the workbench
  'kc.wk.count': ['盘点', 'Count'],
  'kc.wk.count_none': ['没有分给你的盘点表', 'No count sheets for you'],
  'kc.wk.count_handed': ['“{name}”已经交上去了，等核对，现在不能再改', '“{name}” was handed in and waits to be checked; it cannot be changed now'],
  // waste (§11)
  'kc.mv.waste': ['报损', 'Written off'],
  'kc.mv.waste_back': ['报损撤销', 'Write-off undone'],
  'kc.ws.new': ['报损', 'Write off'],
  'kc.ws.r.expired': ['过期', 'Expired'],
  'kc.ws.r.spoiled': ['变质', 'Gone off'],
  'kc.ws.r.botched': ['做坏了', 'Made wrong'],
  'kc.ws.r.spilled': ['掉了洒了', 'Dropped or spilled'],
  'kc.ws.r.staff_meal': ['员工餐', 'Staff meal'],
  'kc.ws.r.tasting': ['试吃送人', 'Tasting or given away'],
  'kc.ws.r.use': ['领用', 'Used up (supplies)'],
  'kc.ws.r.other': ['其他', 'Other'],
  'kc.ws.r.void': ['退货损耗', 'Returned after made'],
  'kc.ws.r.transit': ['途中损耗', 'Lost on the way'],
  'kc.ws.r.failed_delivery': ['送失败带回', 'Failed delivery, brought back'],
  'kc.ws.r.swap_remake': ['换骑手重做', 'Made again after a rider broke down'],
  'kc.ws.fail_order': ['订单 {no}', 'Order {no}'],
  'kc.ws.fail_put': ['放回库存：{s}', 'Put back into stock: {s}'],
  'kc.ws.fail_rider': ['送的人 {name}', 'Delivered by {name}'],
  'kc.ws.mode.stock': ['库存品', 'Stock items'],
  'kc.ws.mode.item': ['商品（按配方展开）', 'Product (by its recipe)'],
  'kc.ws.pick_item': ['选商品', 'Choose a product'],
  'kc.ws.portions': ['份数', 'Portions'],
  'kc.ws.no_products': ['还没有扣库存的商品', 'No product takes from stock yet'],
  'kc.ws.takes': ['展开扣：{list}', 'Takes: {list}'],
  'kc.ws.reason': ['原因', 'Reason'],
  'kc.ws.photo': ['照片', 'Photo'],
  'kc.ws.photo_must': ['这个原因必须拍照', 'This reason needs a photo'],
  'kc.ws.photo_may': ['可以不拍；{names}必须拍', 'Optional; {names} need one'],
  'kc.ws.photo_add': ['拍照', 'Take a photo'],
  'kc.ws.note': ['说明', 'Note'],
  'kc.ws.note_ph': ['怎么回事，比如“摇杯时盖子没盖紧，洒了一半”', 'What happened, e.g. “the lid came off while shaking”'],
  'kc.ws.cost': ['成本', 'Cost'],
  'kc.ws.limit': ['{amount} 以下直接生效；超过 {amount} 要经理批，批之前账面不减', 'Up to {amount} it counts at once; above, a manager approves it first and the book waits'],
  'kc.ws.limit_off': ['报了就生效', 'It counts at once'],
  'kc.ws.wait': ['金额超过店里设的线，要经理批了才生效', 'It is over the store’s line: it counts once a manager approves'],
  'kc.ws.no_cost': ['金额只有店主和看成本的人看得到', 'Only who may see costs sees amounts'],
  'kc.ws.post': ['确认报损', 'Write it off'],
  'kc.ws.posted': ['{no} 已报损', '{no} written off'],
  'kc.ws.waiting_sent': ['{no} 已交给经理批', '{no} sent for approval'],
  'kc.ws.need_line': ['先选库存品、写数量', 'Choose a stock item and how many first'],
  'kc.ws.need_reason': ['先选原因', 'Choose a reason first'],
  'kc.ws.st.waiting': ['待批', 'Waiting'],
  'kc.ws.st.rejected': ['驳回', 'Sent back'],
  'kc.ws.st.posted': ['已生效', 'Counted'],
  'kc.ws.st.voided': ['已撤销', 'Undone'],
  'kc.ws.tab.list': ['报损单', 'Write-offs'],
  'kc.ws.tab.reasons': ['原因设置', 'Reasons'],
  'kc.ws.week': ['本周损耗（{n} 天）', 'This week ({n} days)'],
  'kc.ws.last_week': ['上周（7 天）', 'Last week (7 days)'],
  'kc.ws.of_buys': ['占进货 {pct}（本周进货 {amount}）', '{pct} of goods in ({amount} this week)'],
  'kc.ws.no_buys': ['本周还没有进货', 'No goods in this week'],
  'kc.ws.daily': ['日均 {last} · 本周日均 {now}', '{last} a day · this week {now} a day'],
  'kc.ws.high': ['偏高', 'High'],
  'kc.ws.waiting_n': ['待批', 'Waiting'],
  'kc.ws.waiting_amt': ['{amount} · 批了才算', '{amount} · counts once approved'],
  'kc.ws.voids': ['退货损耗', 'Returned after made'],
  'kc.ws.voids_n': ['{n} 份', '{n} portions'],
  'kc.ws.voids_hint': ['系统自动', 'Automatic'],
  'kc.ws.by_reason': ['按原因', 'By reason'],
  'kc.ws.week_from': ['本周 {from} 起', 'This week from {from}'],
  'kc.ws.sum': ['合计', 'Total'],
  'kc.ws.grey_note': ['紫色的“退货损耗”是系统自动记的：订单退货里已经做了的。员工餐、试吃送人、领用是灰色，算损耗但不算“浪费”。', 'The purple “returned after made” comes by itself from voids of things already made. Staff meals, tastings and supplies used are grey: stock gone, but not food wasted.'],
  'kc.ws.by_item': ['按库存品（前 5）', 'By stock item (top 5)'],
  'kc.ws.by_person': ['按人', 'By person'],
  'kc.ws.n_docs': ['{n} 张', '{n}'],
  'kc.ws.none': ['还没有报损', 'Nothing written off yet'],
  'kc.ws.none_week': ['本周还没有损耗', 'No waste this week'],
  'kc.ws.col.what': ['东西', 'What'],
  'kc.ws.col.reason': ['原因', 'Reason'],
  'kc.ws.col.cost': ['成本', 'Cost'],
  'kc.ws.wait_you': ['等你批 · {no}', 'Waiting for you · {no}'],
  'kc.ws.over': ['超过 {amount}', 'Over {amount}'],
  'kc.ws.wait_note': ['批之前不生效：账面、损耗报表都还没算这一笔。驳回要写原因，报的人手机上能看到。', 'Until approved it does not count: not in the book, not in the report. Say why when sending it back; whoever wrote it sees it on their phone.'],
  'kc.ws.approve': ['批准', 'Approve'],
  'kc.ws.reject': ['驳回', 'Send back'],
  'kc.ws.reject_why': ['驳回的原因（报的人会看到）', 'Why (whoever wrote it will see this)'],
  'kc.ws.approved': ['{no} 已批准', '{no} approved'],
  'kc.ws.rejected': ['{no} 已驳回', '{no} sent back'],
  'kc.ws.drop': ['撤回', 'Take back'],
  'kc.ws.dropped': ['{no} 已撤回', '{no} taken back'],
  'kc.ws.undo': ['撤销', 'Undo'],
  'kc.ws.undo_confirm': ['撤销 {no}？东西按报损时的金额回到账面', 'Undo {no}? The goods come back to the book at what they went out at'],
  'kc.ws.undone': ['{no} 已撤销', '{no} undone'],
  'kc.ws.undo_until': ['{when} 前可撤销', 'Can be undone until {when}'],
  'kc.ws.decided': ['{name} 批', 'Approved by {name}'],
  'kc.ws.back_by': ['{name} 驳回：{note}', 'Sent back by {name}: {note}'],
  'kc.ws.order': ['订单 {no}', 'Order {no}'],
  'kc.ws.rs.must_photo': ['必须拍照', 'Photo needed'],
  'kc.ws.rs.wasted': ['算浪费', 'Food wasted'],
  'kc.ws.rs.hint': ['可以改名、加新的；“退货损耗”是系统的，不能改。买赠送出去的算“赠送成本”，不算损耗。', 'Rename or add reasons; “returned after made” is the system’s own. Gifts of buy-and-get offers are a cost of giving, not waste.'],
  'kc.ws.rs.add': ['添加原因', 'Add a reason'],
  'kc.ws.rs.name_ph': ['比如“停电”', 'e.g. “power cut”'],
  'kc.ws.rs.saved': ['原因已保存', 'Reason saved'],
  'kc.set.waste': ['报损要经理批的线', 'When a write-off needs a manager'],
  'kc.set.waste_approve': ['单张超过多少钱', 'A write-off over'],
  'kc.set.waste_hint': ['不能管库存的人报的、超过这个金额的报损单，经理批了才生效；设 0 都直接生效', 'Write-offs over this by someone who does not manage the stock count once a manager approves; 0: all count at once'],
  'kc.wk.waste': ['报损', 'Write off'],
  'kc.wk.waste_mine': ['我报的', 'Mine'],
  'kc.err.PHOTO_REQUIRED': ['这个原因必须拍照', 'This reason needs a photo'],
  'kc.err.NOTE_REQUIRED': ['选“其他”要写说明', 'Say what happened when the reason is “Other”'],
  'kc.err.WASTE_NO_STOCK': ['这个商品不扣库存', 'This product takes nothing from stock'],
  'kc.err.WASTE_CLOSED': ['这张报损单已经批过或撤回了', 'This write-off was decided or taken back already'],
  'kc.err.WASTE_NOT_POSTED': ['只有已生效的报损单能撤销', 'Only a write-off that counted can be undone'],
  'kc.err.WASTE_TOO_LATE': ['报损单只能在 7 天内撤销', 'A write-off can be undone for 7 days only'],
})

// what the page of the stock, its list of moves and any refusal say of the tabs
// and dialogs that come down later (docs/MERCHANT_PERF_DESIGN.md SD5): the
// words are here, not in the tab's own file (tests/pagewords.test.mjs)
extend({
  'kc.b.sub': ['向供应商订货、退回供应商；订货建议按预警量和标准量算，一个供应商一张', 'Order from suppliers and send goods back; suggestions follow the alert and par levels, one order per supplier'],
  'kc.b.market': ['菜市场 / 零买', 'Market / loose buys'],
  'kc.b.r.fixed': ['{no} 已更正为 {new}', '{no} is corrected by {new}'],
  'kc.set.price': ['进价提醒', 'Price alert'],
  'kc.set.price_alert': ['比上次进价贵百分之几标黄', 'Mark a price up by this % on the last'],
  'kc.set.price_hint': ['入库后推送给能看进价的人；设 0 不提醒', 'People who may see costs get a push after the goods are in; 0: no alert'],
  'kc.mv.receive_back': ['入库更正冲回', 'Goods in corrected'],
  'kc.mv.supplier_return': ['退回供应商', 'Sent back to supplier'],
  'kc.err.SUPPLIER_DISCOUNT_OVER': ['折让不能超过欠款和进货额', 'A discount cannot be more than is owed'],
  'kc.err.SUPPLIER_REFUND_OVER': ['退的钱不能超过供应商欠店里的', 'Money back cannot be more than the supplier owes the store'],
  'kc.err.SUPPLIER_UNDO_LATE': ['只能在 7 天内撤销', 'Only within 7 days'],
  'kc.err.PURCHASE_TAKEN_IN': ['这张采购的东西已经入库了', 'What this purchase bought is in already'],
  'kc.err.BUY_PERSON': ['选店里的员工（不能是店主）', 'Pick someone of the staff (not the owner)'],
  'kc.err.SUPPLIER_OWED': ['还欠这个供应商钱，先结清再停用', 'The store still owes this supplier; settle up first'],
  'kc.err.SUPPLIER_ORDERS': ['发给这家供应商的订货单还没收完（{nos}），先收货或关闭订货单再停用', 'Orders sent to this supplier are not all in ({nos}); take them in or close them first'],
  'kc.err.STOCK_FIX_LATE': ['入库单只能在 7 天内更正', 'A receipt can be corrected for 7 days only'],
  'kc.err.STOCK_AMOUNT_BIG': ['第 {n} 行的金额太大了，检查单价和数量', 'Line {n}: the amount is too large; check the price and the quantity'],
  'kc.err.COUNT_PARTS': ['这一样放在几处，要每处分开写', 'This item is kept in several places: write each place'],
  'kc.err.BATCH_HELD': ['“{name}”这一批已经写在等店长批的报损单 {no} 里了，还能报 {left}。等店长批了那张再报，或者把数量改小', 'This batch of “{name}” is on write-off {no}, which waits for a manager: {left} of it can still be written off. Wait for that one, or write less'],
  'kc.err.STOCK_CODE_TAKEN': ['编号 {code} 已经是“{name}”的', 'The code {code} is already on “{name}”'],
  'kc.mk.sub': ['半成品选“管库存”的，做了一批就记一张加工单：扣用掉的原料、加做出的半成品，成本按用掉的原料算', 'For prepared items kept in stock: each batch made takes what it used and adds what came out, at the cost of what was used'],
  'kc.mv.make_in': ['加工入库', 'Made'],
  'kc.mv.make_out': ['加工用掉', 'Used to make'],
  'kc.rp.f.c.make_in': ['加工入库', 'Made'],
  'kc.rp.f.c.make_out': ['加工用掉', 'Used to make'],
  'kc.err.STOCK_MAKE_NO_RECIPE': ['这个半成品还没写好“一批出多少、用什么”', 'Write what one batch makes and takes first'],
  'kc.err.MAKE_TOO_LATE': ['加工单只能在 7 天内撤销', 'A batch can be undone for 7 days only'],
  'kc.err.NOTE_OFF': ['票据识别没有打开', 'Reading notes is not on'],
  'kc.err.NOTE_LIMIT': ['今天认票据的次数用完了，请照着照片手填', 'No more notes may be read today: fill it in from the photo'],
  'kc.err.NOTE_USED': ['这张票据已经入过库了', 'This note was taken in already'],
  'kc.err.NOTE_DUPLICATE': ['这张票据已经入过库了：{no}', 'This note was taken in already: {no}'],
  'kc.err.NOTE_ADJUST': ['整单优惠比各行加起来还多，请看一下', 'The whole-note discount is more than the lines: check it'],
  'kc.err.PRICE_REQUIRED': ['有一行没有单价：照送货单填单价或小计；送的要勾“送的，不要钱”', 'A line has no price: write the price or the amount on the delivery note; tick “Given, free” for goods given for nothing'],
  'kc.err.PAY_PHOTO': ['从钱箱付了钱要拍收据', 'Take a photo of the receipt for money paid from the drawer'],
  'kc.err.NOTE_PHOTO': ['有不对的，要拍送货单', 'Something is off: take a photo of the delivery note'],
  'kc.err.REJECT_PHOTO': ['拒收的要拍一张照片', 'Take a photo of what is refused'],
  'kc.err.PAY_NOT_TOTAL': ['要付这张单的全部金额', 'Pay the whole of this receipt'],
  'kc.err.PAY_OVER_LIMIT': ['超过你每次能付的上限，让店主付', 'More than you may pay at a time: let the owner pay'],
  'kc.rp.sub': ['两次盘点之间该用多少、实际用了多少、说不清的有多少；进销存、毛利、损耗、进价。只读，不改任何订单金额', 'What should have been used between two counts, what was used and what nobody can explain; stock flow, margins, waste, prices. Read only: no order amount changes'],
  'kc.rp.export': ['导出 Excel', 'Export Excel'],
  'kc.err.RETURN_ASK_MORE': ['超过了这次收的（减去已经申请的）', 'More than came, less what was asked already'],
  'kc.err.RETURN_ASK_CLOSED': ['这张申请已经有人处理了', 'Someone decided this ask already'],
  'kc.err.RETURN_ASK_VOIDED': ['这张入库单已经更正过，这张申请只能驳回，请按新的入库单重新申请', 'The receipt was corrected since; this ask can only be turned down. Ask again on the new receipt'],
  'kc.err.HQ_STOCK_TEMPLATE': ['总部模板只有老板和总部管理员能改，要改点“复制一份”', 'Only the boss and head office administrators change a head office template: make a copy to change it'],
  'kc.err.TEMPLATE_EXISTS': ['已经有同名的模板', 'There is a template by that name already'],
  'kc.err.TEMPLATE_PAR': ['这样库存品还没设标准量：先设标准量，或者改成固定数', 'This stock item has no usual level: set one, or use a fixed number'],
  'kc.n.transfer': ['调拨', 'Transfers'],
  'kc.tf.sub': ['同一个老板的门店之间调货：调出店写调拨单发出 → 在途（调出店记“待扣减”）→ 对方确认收货才从调出店扣。按那一刻调出店的平均成本调，不加价', 'Goods between the owner’s stores: the sending store writes the transfer → on the way (held there, to deduct) → it leaves the sending store only when taken in, at its average cost then, no markup'],
  'kc.tf.to_take': ['有 {n} 张调拨单等本店收货', '{n} transfer(s) to take in here'],
  'kc.tf.form.pick': ['选门店', 'Choose a store'],
  'kc.tf.ls.wait': ['有 {n} 张调拨单少收了，等本店认', '{n} transfer(s) came short: this store is to agree'],
  'kc.mv.transfer_out': ['调出', 'Sent to a store'],
  'kc.mv.transfer_in': ['调入', 'From a store'],
  'kc.rp.f.c.transfer': ['调入调出', 'Transfers'],
  'kc.err.TRANSFER_CLOSED': ['这张调拨单已经收货或撤回了', 'This transfer was taken in or called back already'],
  'kc.err.STORE_NO_STOCK': ['那家店还没打开库存', 'That store has not turned stock on'],
  'kc.err.TRANSFER_CURRENCY': ['那家店的币种和本店不同，不能调货', 'That store keeps another money: goods cannot go there'],
  'kc.err.TRANSFER_OVER': ['{name} 本店能用的只有 {have}，发不了 {want}。先记收货、做了一批或盘点', '{name}: this store has only {have} to use, not {want}. Take in, make a batch or count first'],
  'kc.err.TRANSFER_PHOTO': ['少了要拍照：拍下收到的货再确认收货', 'Something came short: take a photo of what came first'],
  'kc.err.TRANSFER_LOSS_CLOSED': ['这张调拨单已经回复过了', 'This was answered already'],
  'kc.err.WASTE_UNDO_LATE': ['过了 10 分钟，要找经理撤销', 'Past 10 minutes: a manager undoes it'],
})
