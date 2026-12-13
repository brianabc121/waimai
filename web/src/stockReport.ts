// Inventory reports (docs/INVENTORY_DESIGN.md §14.2, 效果图 08, fourth
// batch): 理论 vs 实际 between two counts, 进销存汇总, 商品成本和毛利, 损耗
// and 进货和进价. Read only. Quantities in thousandths of the base unit,
// amounts in cents (null without 看进价和成本), rates in hundredths of a percent.
import { extend } from './i18n'

export interface QtyAmt { qty: number; amount: number | null }
export const PERIODS = ['this_week', 'last_week', 'this_month', 'last_month', 'last_30'] as const
export type Period = (typeof PERIODS)[number]

export interface CountPick { id: number; no: string; name: string; sheet_id: number | null; full: boolean; at: string; lines: number }
export interface GapRow {
  stock_item_id: number; name: string; unit: string; category_id: number | null
  open: QtyAmt; in: QtyAmt; close: QtyAmt; theory: QtyAmt; actual: QtyAmt; waste: QtyAmt; unknown: QtyAmt
  pct_bp: number | null; flag: boolean
  // by item: between which counts
  from_no?: string; to_no?: string; from_at?: string; to_at?: string
}
export interface GapWindow { from_no: string; to_no: string; start: string; end: string; sales: number | null; theory_bp: number | null; actual_bp: number | null }
export interface StockGap {
  counts: CountPick[]; from: CountPick | null; to: CountPick | null; start: string | null; end: string | null
  rows: GapRow[]; can_cost: boolean; sales: number | null; theory: number | null; actual: number | null; waste: number | null
  unknown: number | null; theory_bp: number | null; actual_bp: number | null; windows: GapWindow[]
  top: { stock_item_id: number; name: string; receipts: number; products: number; sheets: string[] } | null
  // each stock item between its own last two counts (轮着盘, docs/INVENTORY_DESIGN.md 27.18)
  by_item: boolean
}
export interface FlowRow { stock_item_id: number; name: string; unit: string; category_id: number | null; open: QtyAmt; cols: Record<string, QtyAmt>; close: QtyAmt }
export interface StockFlow {
  from: string; to: string; cols: string[]; rows: FlowRow[]; can_cost: boolean
  open: number | null; col_totals: Record<string, number | null>; close: number | null
}
export interface MarginRow {
  item_id: number; name: string; price: number; mode: string; cost: number | null; cost_bp: number | null
  qty: number; sales: number; sold_cost: number; margin: number; rate_bp: number | null
}
export interface StockMargin {
  from: string; to: string; brand: number; brands: { id: number; name: string }[]; rows: MarginRow[]
  sales: number; sold_cost: number; extras: number; margin: number; rate_bp: number | null; untracked: number
}
export interface PricePoint { at: string; price: number; supplier: string; doc_no: string }
export interface PriceRow {
  stock_item_id: number; name: string; unit: string; points: PricePoint[]; min: number; max: number; first: number; last: number
  change_bp: number | null; spent: number
}
export interface BuySupplier { supplier_id: number | null; name: string; market: boolean; receipts: number; goods: number; fees: number; returns: number; return_diff: number; net: number }
export interface StockBuyReport { from: string; to: string; suppliers: BuySupplier[]; items: PriceRow[]; goods: number; fees: number; returns: number; return_diff: number }

// a rate: 12.40%
export const bpText = (bp: number | null | undefined) => (bp == null ? '—' : (bp / 100).toFixed(1) + '%')
// a change: +5.6% / −3.0%
export const bpSigned = (bp: number | null | undefined) =>
  bp == null ? '—' : (bp > 0 ? '+' : bp < 0 ? '−' : '') + (Math.abs(bp) / 100).toFixed(1) + '%'

extend({
  'kc.n.report': ['报表', 'Reports'],
  'kc.rp.sub': ['两次盘点之间该用多少、实际用了多少、说不清的有多少；进销存、毛利、损耗、进价。只读，不改任何订单金额', 'What should have been used between two counts, what was used and what nobody can explain; stock flow, margins, waste, prices. Read only: no order amount changes'],
  'kc.rp.v.gap': ['理论 vs 实际', 'Should vs used'],
  'kc.rp.v.flow': ['进销存汇总', 'Stock flow'],
  'kc.rp.v.margin': ['商品成本和毛利', 'Cost and margin'],
  'kc.rp.v.waste': ['损耗', 'Waste'],
  'kc.rp.v.buy': ['进货和进价', 'Buying and prices'],
  'kc.rp.export': ['导出 Excel', 'Export Excel'],
  'kc.rp.p.this_week': ['本周', 'This week'],
  'kc.rp.p.last_week': ['上周', 'Last week'],
  'kc.rp.p.this_month': ['本月', 'This month'],
  'kc.rp.p.last_month': ['上月', 'Last month'],
  'kc.rp.p.last_30': ['近 30 天', 'Last 30 days'],
  'kc.rp.to': ['到', 'to'],
  'kc.rp.no_amounts': ['你没有“看进价和成本”权限，只显示数量', 'You may not see costs: quantities only'],
  // 理论 vs 实际
  'kc.rp.g.none': ['要两次盘点才能比：盘点生效两次以后再来看', 'It takes two counts: come back once two counts have been taken'],
  'kc.rp.g.none_common': ['这两次盘点没有共同的库存品', 'These two counts have no stock item in common'],
  'kc.rp.g.from': ['从', 'From'],
  'kc.rp.g.pick': ['{at} {name} {no}', '{at} {name} {no}'],
  'kc.rp.g.span': ['{days} 天', '{days} days'],
  'kc.rp.g.sales': ['销售额（不含税）', 'Sales (before tax)'],
  'kc.rp.g.sales_s': ['订单里分摊好的金额，不另算', 'As the orders shared it out'],
  'kc.rp.g.theory': ['理论成本', 'Should have used'],
  'kc.rp.g.theory_s': ['成本率 {pct} · 按销量 × 配方', 'Cost rate {pct} · sales × recipes'],
  'kc.rp.g.theory_q': ['按销量 × 配方', 'Sales × recipes'],
  'kc.rp.g.actual': ['实际成本', 'Used'],
  'kc.rp.g.actual_s': ['成本率 {pct} · 期初 + 进 − 期末', 'Cost rate {pct} · opening + in − closing'],
  'kc.rp.g.actual_q': ['期初 + 进 − 期末', 'Opening + in − closing'],
  'kc.rp.g.waste': ['登记的损耗', 'Waste written down'],
  'kc.rp.g.waste_s': ['报损、退货损耗', 'Wastes and voids after made'],
  'kc.rp.g.unknown': ['说不清的差异', 'Unexplained'],
  'kc.rp.g.unknown_s': ['不见了：偷、多给、收货少了……', 'Gone: theft, over-portioning, short deliveries…'],
  'kc.rp.g.list': ['说不清的差异，按金额排', 'Unexplained, by amount'],
  'kc.rp.g.list_q': ['说不清的差异，按占比排', 'Unexplained, by share'],
  'kc.rp.g.list_hint': ['占该用的超过 5% 标红 · 点一行看这件的流水', 'Over 5% of what it should have used in red · click a row for its moves'],
  'kc.rp.g.col.theory': ['理论用量（该用的）', 'Should have used'],
  'kc.rp.g.col.actual': ['实际用量', 'Used'],
  'kc.rp.g.col.waste': ['登记的损耗', 'Waste written down'],
  'kc.rp.g.col.unknown': ['说不清的', 'Unexplained'],
  'kc.rp.g.col.amount': ['金额', 'Amount'],
  'kc.rp.g.col.pct': ['占该用的', 'Share'],
  'kc.rp.g.others': ['其他 {n} 样', '{n} more'],
  'kc.rp.g.sum': ['合计', 'Total'],
  'kc.rp.g.where': ['差在哪', 'Where it went'],
  'kc.rp.g.w.theory': ['理论\n该用的', 'Should\nhave used'],
  'kc.rp.g.w.waste': ['+ 损耗\n登记过的', '+ waste\nwritten down'],
  'kc.rp.g.w.unknown': ['+ 说不清\n不见了', '+ unexplained\ngone'],
  'kc.rp.g.w.actual': ['= 实际\n用掉的', '= used'],
  'kc.rp.g.w.note': ['柱子从 {base} 起，放大差的部分', 'Bars start at {base}, to show the difference'],
  'kc.rp.g.weeks': ['每次盘点之间的成本率', 'Cost rate between counts'],
  'kc.rp.g.wk.span': ['盘点', 'Counts'],
  'kc.rp.g.wk.theory': ['理论', 'Should'],
  'kc.rp.g.wk.actual': ['实际', 'Used'],
  'kc.rp.g.wk.diff': ['差', 'Gap'],
  'kc.rp.g.wk.note': ['差 = 实际 − 理论（百分点）。理论成本率高，是配方或售价的问题；差得多，是店里管的问题', 'Gap = used − should (points). A high "should" rate is the recipes or the prices; a wide gap is how the store is run'],
  'kc.rp.g.how': ['{name}怎么查', 'Looking into {name}'],
  'kc.rp.g.how_s': ['差得最多的一样，系统给的查法', 'The one off the most: where to look'],
  'kc.rp.g.how1': ['看流水：这段时间收了 {n} 次货，对一对送货单和过秤', 'Look at the moves: {n} deliveries in the span; check them against the delivery notes and the scale'],
  'kc.rp.g.how2': ['看做法卡：有 {n} 件商品用到它，配方用量和出成率写得对不对', 'Look at the recipes: {n} items use it; are the amounts and yields right'],
  'kc.rp.g.how3': ['每天收档盘点加上它，盯一周', 'Count it at every closing for a week'],
  'kc.rp.g.how3_in': ['已经在盘点表里：{sheets}', 'Already on count sheets: {sheets}'],
  'kc.rp.g.see_moves': ['看流水', 'See moves'],
  'kc.rp.g.to_count': ['去盘点', 'Go count'],
  // 进销存
  'kc.rp.f.open': ['期初', 'Opening'],
  'kc.rp.f.close': ['期末', 'Closing'],
  'kc.rp.f.c.import': ['期初导入', 'Opening import'],
  'kc.rp.f.c.in': ['入库', 'Received'],
  'kc.rp.f.c.sale': ['销售出库', 'Sold'],
  'kc.rp.f.c.waste': ['损耗', 'Waste'],
  'kc.rp.f.c.count': ['盘盈盘亏', 'Count gain / loss'],
  'kc.rp.f.c.back': ['退回供应商', 'Returned'],
  'kc.rp.f.c.adjust': ['调整', 'Adjusted'],
  'kc.rp.f.c.cost': ['成本补差', 'Cost true-up'],
  'kc.rp.f.cat_all': ['全部分类', 'All categories'],
  'kc.rp.f.cat_none': ['没分类', 'No category'],
  'kc.rp.f.none': ['这段时间没有库存变动', 'No stock moved in this period'],
  'kc.rp.f.hint': ['期初 + 各栏 = 期末，数量和金额都对得上；成本补差只有金额', 'Opening + the columns = closing, quantities and amounts; a cost true-up is an amount only'],
  // 毛利
  'kc.rp.m.brand_all': ['全部品牌', 'All brands'],
  'kc.rp.m.col.item': ['商品', 'Item'],
  'kc.rp.m.col.price': ['售价', 'Price'],
  'kc.rp.m.col.cost': ['配方成本（现在）', 'Recipe cost (now)'],
  'kc.rp.m.col.qty': ['卖了几份', 'Sold'],
  'kc.rp.m.col.sales': ['销售额（不含税）', 'Sales (before tax)'],
  'kc.rp.m.col.sold_cost': ['成本', 'Cost'],
  'kc.rp.m.col.margin': ['毛利', 'Margin'],
  'kc.rp.m.col.rate': ['成本率', 'Cost rate'],
  'kc.rp.m.extras': ['整单用料（外卖袋等）', 'Per order (bags and such)'],
  'kc.rp.m.untracked': ['{n} 件商品没设用料，成本按 0 算', '{n} items take no stock: their cost counts as 0'],
  'kc.rp.m.none': ['这段时间没有卖出商品', 'Nothing sold in this period'],
  'kc.rp.m.hint': ['销售额用订单里已经分摊好的金额（扣了店里出的优惠，含税价扣掉税，抹零按比例），成本是这些单扣库存的金额', 'Sales are the orders’ amounts as already shared out (less the store’s discounts, less tax when prices include it, less the round-off); cost is what those orders took from stock'],
  // 损耗
  'kc.rp.w.total': ['这段时间的损耗', 'Waste in the period'],
  'kc.rp.w.before': ['前 {n} 天', 'The {n} days before'],
  'kc.rp.w.share': ['占进货 {pct}', '{pct} of goods bought'],
  'kc.rp.w.none': ['这段时间没有损耗', 'No waste in this period'],
  // 进货
  'kc.rp.b.goods': ['货款', 'Goods'],
  'kc.rp.b.fees': ['杂费', 'Fees'],
  'kc.rp.b.returns': ['退回', 'Returned'],
  'kc.rp.b.net': ['净进货', 'Net'],
  'kc.rp.b.return_diff': ['退回差价', 'Return difference'],
  'kc.rp.b.return_diff_s': ['供应商认的金额 − 库存里的成本，正数是赚了', 'What the supplier took them back at − their cost on the book; above 0 is a gain'],
  'kc.rp.b.by_sup': ['按供应商', 'By supplier'],
  'kc.rp.b.receipts': ['入库单', 'Receipts'],
  'kc.rp.b.prices': ['进价走势', 'Prices'],
  'kc.rp.b.prices_hint': ['每个基本单位的进价，从早到晚', 'Price of one base unit, oldest first'],
  'kc.rp.b.col.item': ['库存品', 'Stock item'],
  'kc.rp.b.col.trend': ['走势', 'Trend'],
  'kc.rp.b.col.last': ['最近', 'Latest'],
  'kc.rp.b.col.range': ['最低 – 最高', 'Low – high'],
  'kc.rp.b.col.change': ['这段时间', 'Change'],
  'kc.rp.b.col.spent': ['花了', 'Spent'],
  'kc.rp.b.none': ['这段时间没有进货', 'Nothing bought in this period'],
  'kc.rp.b.point': ['{at} {supplier} {price}', '{at} {supplier} {price}'],
})
