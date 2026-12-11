// Inventory (docs/INVENTORY_DESIGN.md): the types of the store's stock pages
// and how quantities and unit prices are shown. Quantities come in
// thousandths of the base unit (1 g is 1000), amounts in cents, unit
// prices in thousandths of a cent (₱0.095 / ml is 9500).
import { ApiError } from './api'
import { extend, t } from './i18n'
import { moneyShape } from './moneyFmt'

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
}
export interface StockItem {
  id: number; class: StockClass; name: string; category_id: number | null; unit: string
  semi_mode: 'expand' | 'stock'; batch_qty: number; stop_default: boolean; for_item?: number; note: string
  units: StockUnit[]; parts: StockPart[]; barcodes?: string[]; level?: StockLevel; used: number
}
export interface StockCategory { id: number; name: string; sort: number; count: number }
export interface StockPlace { id: number; name: string; sort: number }
// takeout_extras: what every delivery or pickup order takes once (a bag)
export interface InventorySettings { enabled: boolean; enabled_at?: string; left_hint: number; takeout_extras: StockPart[] }
export interface StockSoldOut { item_id: number; name: string; why: string; options?: string[] }
export interface StockOverview {
  settings: InventorySettings; items: StockItem[]; categories: StockCategory[]; places: StockPlace[]
  counts: { low: number; out: number; negative: number }; amount: number | null
  sold_out: StockSoldOut[]; platforms: string[]; can_cost: boolean
}
export interface StockMove {
  id: number; at: string; kind: string; stock_item_id: number; name: string; unit: string; qty: number; amount: number | null
  order_id?: number; order_no?: string; doc_id?: number; doc_no?: string; by: string; note: string; forced?: boolean
}
export interface StockDocLine { stock_item_id: number; name: string; unit: string; unit_name: string; unit_qty: number; qty: number; amount: number | null }
export interface StockDoc {
  id: number; no: string; kind: string; status: string; supplier_name: string; note: string; total: number | null
  by: string; created_at: string; lines: StockDocLine[]
  // an opening document (期初单) is undone as a whole until then
  undo_until?: string; voided_at?: string
}
// a row of the opening sheet (Excel 期初, §5.6)
export interface StockOpeningRow {
  row: number; name: string; class?: string; unit?: string; unit_qty: number; unit_name?: string; qty: number; amount?: number
  have?: number; result: 'new' | 'exists' | 'error'; code?: string; error?: string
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
}
export interface TemplateStockChoice { id: number; name: string; lines: OptionStockRow[] }

// 1250 → "1.25"; at most three decimals, none when whole
export function qtyNum(milli: number): string {
  const v = milli / MILLI
  return Number.isInteger(v) ? String(v) : v.toFixed(3).replace(/0+$/, '').replace(/\.$/, '')
}
export const qtyText = (milli: number, unit: string) => `${qtyNum(milli)} ${unit}`
// what a typed number of base units is in thousandths
export const toMilli = (v: number | string) => Math.round(Number(v || 0) * MILLI)

// how much of the item a packing unit is: "1 盒 = 1000 ml"
export const unitText = (u: StockUnit, base: string) => `1 ${u.name} = ${qtyText(u.factor, base)}`

// the book in the buying unit too: "12,300 ml（≈ 12.3 盒）"
export function bookText(it: StockItem, qty: number): string {
  const u = it.units.find(x => x.buy_default) ?? it.units[0]
  const base = qtyText(qty, it.unit)
  if (!u || Math.abs(qty) < u.factor) return base
  return `${base}（≈ ${(qty / u.factor).toFixed(1).replace(/\.0$/, '')} ${u.name}）`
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
  const s = t(k, (e.details ?? {}) as Record<string, string | number>)
  return s === k ? e.message : s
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

export const MOVE_KINDS = ['receive', 'sale', 'sale_back', 'void_waste', 'adjust', 'cost_adjust', 'refill'] as const

extend({
  'kc.nav': ['库存', 'Stock'],
  'kc.n.home': ['库存总览', 'Stock overview'],
  'kc.n.receive': ['收货入库', 'Goods in'],
  'kc.n.moves': ['库存流水', 'Stock moves'],
  'kc.n.settings': ['库存设置', 'Stock settings'],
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
  'kc.used': ['{n} 个商品在用', 'Used by {n} items'],
  'kc.for_item': ['按件卖的商品', 'Item sold by the piece'],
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
  'kc.mv.adjust': ['调整', 'Adjusted'],
  'kc.mv.cost_adjust': ['成本补差', 'Cost made good'],
  'kc.mv.refill': ['每日补满', 'Daily refill'],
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
  'kc.staff.daily': ['能收货、盘点、报损', 'May take goods in, count and write off'],
  'kc.staff.daily_hint': ['工作台“我的”里会有“库存”：查库存（只看数量）、收货', 'The workbench shows 库存 under 我的: the quantities, and taking goods in'],
})
