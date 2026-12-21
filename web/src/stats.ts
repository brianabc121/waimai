// 店铺统计 (docs/FAIL_WASTE_STATS_DESIGN.md §4): a store's statistics in the
// back office, by the store's days. Texts start with tj. (TJ in the rules).
import { extend } from './i18n'
import type { Waste, WasteReason } from './stock'

export type StatsPeriodKey = 'today' | 'yesterday' | 'week' | 'month' | 'last_month' | 'custom'
export const STATS_PERIODS: StatsPeriodKey[] = ['today', 'yesterday', 'week', 'month', 'last_month', 'custom']

// the days asked and the days set against them (TJ1), worked out by the server
export interface StatsPeriod {
  period: StatsPeriodKey; from: string; to: string; prev_from: string; prev_to: string; days: number
  timezone: string; store: string; currency: string
}

export interface StatsReasonRow { reason: WasteReason; n: number; amount: number | null }
export interface StatsWaste {
  period: StatsPeriod
  // the store keeps stock; the reader may see costs (amounts are null otherwise)
  stock: boolean; costs: boolean
  total: number | null; prev_total: number | null; purchases: number | null; other: number | null
  fail: { n: number; wasted: number; back: number; amount: number | null; customer: number; store: number }
  voids: { n: number; amount: number | null }
  // each day by where it came from: amounts, or counts without costs
  days: { day: string; docs: number; fail: number; void: number; transit: number }[]
  reasons: StatsReasonRow[]
  others: StatsReasonRow[]
  items: { stock_item_id: number; name: string; unit: string; qty: number; amount: number | null }[]
  people: { name: string; n: number; amount: number | null }[]
  // a store keeping no stock: the goods, at what they sold for
  goods?: { fail_orders: number; fail_portions: number; fail_value: number; void_portions: number; void_value: number }
}

export interface StatsFailRow {
  at: string; order_id: number; no: string; who: string; kind: 'rider' | 'courier'; code: string; words?: string
  result: 'delivered' | 'closed' | 'again' | 'open'; fault?: 'customer' | 'store' | ''
  kept?: number; waste_id?: number; waste_no?: string; waste?: number; closed_reason?: string
}
export interface StatsFailed {
  period: StatsPeriod
  money: boolean; costs: boolean
  fails: number; prev_fails: number; orders: number; out: number
  delivered: number; closed: number; closed_customer: number; closed_store: number; again: number; open: number
  kept: number | null; gave_back: number | null; wasted: number | null
  reasons: { code: string; n: number }[]
  who: { name: string; kind: 'rider' | 'courier'; fails: number; out: number }[]
  rows: StatsFailRow[]
}
export interface StatsWasteDocs { period: StatsPeriod; wastes: Waste[] }

// 概况 (§4.4): the takings are the takings page's (TJ3); money is null for
// who may not reconcile, the waste's cost for who may not see costs
export interface StatsCell { key: string; count: number; amount: number | null }
export interface StatsOverview {
  period: StatsPeriod
  money: boolean; costs: boolean; stock: boolean
  count: number; prev_count: number; total: number | null; prev_total: number | null; average: number | null
  refunds: number | null; net: number | null
  // by how served (delivery, dine_in, pickup, service, parcel), each day, by channel (the sales report's)
  serves: StatsCell[]; days: StatsCell[]; channels: StatsCell[]
  items: { item_id: number; code: string; name: string; qty: number; amount: number | null }[]
  lost: number | null; fail_orders: number
}

// how much more (or less) than before, in percent with one decimal; nothing
// before is no comparison
export function changePct(now: number, before: number): number | null {
  if (!before) return null
  return Math.round(((now - before) * 1000) / before) / 10
}

// a share in percent with one decimal: 10 of 712 is 1.4
export function sharePct(n: number, of: number): number | null {
  if (!of) return null
  return Math.round((n * 1000) / of) / 10
}

extend({
  'tj.nav': ['店铺统计', 'Store statistics'],
  'tj.sub': ['{store} · 按门店当地时间', '{store} · in the store’s local time'],
  'tj.tab.overview': ['概况', 'Overview'],
  'tj.tab.waste': ['报损', 'Waste'],
  'tj.tab.failed': ['送失败', 'Failed deliveries'],
  'tj.p.today': ['今天', 'Today'],
  'tj.p.yesterday': ['昨天', 'Yesterday'],
  'tj.p.week': ['本周', 'This week'],
  'tj.p.month': ['本月', 'This month'],
  'tj.p.last_month': ['上月', 'Last month'],
  'tj.p.custom': ['自选日期', 'Pick dates'],
  'tj.to': ['至', 'to'],
  'tj.excel': ['Excel', 'Excel'],
  'tj.days': ['{from} – {to}', '{from} – {to}'],
  'tj.prev.today': ['比昨天', 'vs yesterday'],
  'tj.prev.yesterday': ['比前天', 'vs the day before'],
  'tj.prev.week': ['比上周同期', 'vs the same days last week'],
  'tj.prev.month': ['比上月同期', 'vs the same days last month'],
  'tj.prev.last_month': ['比再上个月', 'vs the month before'],
  'tj.prev.custom': ['比前 {n} 天', 'vs the {n} days before'],
  'tj.up': ['↑ {pct}%', '↑ {pct}%'],
  'tj.down': ['↓ {pct}%', '↓ {pct}%'],
  'tj.flat': ['持平', 'No change'],
  'tj.before': ['{cmp} {v}', '{cmp} {v}'],
  'tj.no_costs': ['金额是原料成本，要“看成本”权限才看得到；下面只有张数和份数。', 'Amounts are stock costs, for who may see costs; here are counts only.'],
  'tj.no_money': ['扣下和退给顾客的钱要“对账”权限才看得到。', 'The money kept and given back is for who may reconcile.'],
  'tj.error': ['读不到统计：{msg}', 'Could not read the statistics: {msg}'],
  // 概况 (§4.4)
  'tj.o.total': ['营业额', 'Takings'],
  'tj.o.same': ['和对账页同一个数', 'Same as the takings page'],
  'tj.o.orders': ['订单', 'Orders'],
  'tj.o.orders_v': ['{n} 单', '{n}'],
  'tj.o.serve.delivery': ['外卖', 'Delivery'],
  'tj.o.serve.dine_in': ['堂食', 'Dine-in'],
  'tj.o.serve.pickup': ['自取', 'Pickup'],
  'tj.o.serve.service': ['服务', 'Services'],
  'tj.o.serve.parcel': ['集运', 'Parcels'],
  'tj.o.average': ['客单价', 'Per order'],
  'tj.o.average_s': ['营业额 ÷ 订单', 'Takings ÷ orders'],
  'tj.o.lost': ['损失', 'Lost'],
  'tj.o.lost_waste': ['损耗', 'Waste'],
  'tj.o.lost_fail': ['送失败 {n} 单', '{n} failed deliveries'],
  'tj.o.lost_refund': ['退货退款 {v}', 'Refunds {v}'],
  'tj.o.no_money': ['营业额要“对账”权限才看得到；下面只有单数和份数。', 'Takings are for who may reconcile; here are counts only.'],
  'tj.o.chart': ['每天营业额', 'Takings each day'],
  'tj.o.chart_n': ['每天订单', 'Orders each day'],
  'tj.o.none_days': ['这段时间没有收款的订单', 'No paid orders in these days'],
  'tj.o.items': ['卖得最多的商品', 'Best sellers'],
  'tj.o.items_hint': ['销售额不含税、扣掉优惠，和总部营业报表同一个算法', 'Sales before tax and after discounts, as the head office’s sales report'],
  'tj.o.col.good': ['商品', 'Good'],
  'tj.o.col.qty': ['份数', 'Portions'],
  'tj.o.col.sales': ['销售额', 'Sales'],
  'tj.o.items_all': ['看全部 {n} 样', 'All {n} goods'],
  'tj.o.items_less': ['收起', 'Fewer'],
  'tj.o.no_items': ['这段时间没卖出商品', 'Nothing sold in these days'],
  'tj.o.channels': ['按渠道', 'By channel'],
  'tj.o.col.channel': ['渠道', 'Channel'],
  'tj.o.col.n': ['单数', 'Orders'],
  'tj.o.col.total': ['营业额', 'Takings'],
  'tj.o.note': ['订单按付款那天算，没付款的单（还没取走、还没送到收钱）不算；退货退款按退的那天算。', 'Orders count on the day they were paid; orders not paid yet are not counted. Refunds count on the day given back.'],
  // 报损 (§4.2)
  'tj.w.total': ['损耗合计（原料成本）', 'Lost in all (stock cost)'],
  'tj.w.total_n': ['损耗（张数）', 'Wastes written'],
  'tj.w.share': ['占进货', 'Of what was bought'],
  'tj.w.share_s': ['这段进货 {v}', 'Bought in these days: {v}'],
  'tj.w.no_buy': ['这段没有进货', 'Nothing bought in these days'],
  'tj.w.fail': ['送失败带回', 'Failed deliveries, brought back'],
  'tj.w.fail_s': ['{n} 单 · 报损 {w} 份 · 放回 {b} 份', '{n} orders · {w} wasted · {b} put back'],
  'tj.w.void': ['退货损耗', 'Voided after made'],
  'tj.w.void_s': ['{n} 份做好了才退', '{n} made, then voided'],
  'tj.w.chart': ['每天损耗', 'Lost each day'],
  'tj.w.chart_n': ['每天损耗（张数 / 份数）', 'Each day (wastes / portions)'],
  'tj.w.s.docs': ['报损单', 'Wastes'],
  'tj.w.s.fail': ['送失败带回', 'Failed deliveries'],
  'tj.w.s.void': ['退货损耗', 'Voided after made'],
  'tj.w.s.transit': ['途中损耗', 'Lost on the way'],
  'tj.w.day': ['日期', 'Day'],
  'tj.w.none_days': ['这段时间没有损耗', 'Nothing lost in these days'],
  'tj.w.by_reason': ['按原因', 'By reason'],
  'tj.w.by_reason_hint': ['点一行看单子', 'Tap a row for its wastes'],
  'tj.w.col.reason': ['原因', 'Reason'],
  'tj.w.col.n': ['单数', 'Count'],
  'tj.w.col.amount': ['金额', 'Amount'],
  'tj.w.n_docs': ['{n} 张', '{n}'],
  'tj.w.n_orders': ['{n} 单', '{n} orders'],
  'tj.w.n_portions': ['{n} 份', '{n} portions'],
  'tj.w.fault': ['顾客原因 {c} · 店里 {s}', 'customer {c} · store {s}'],
  'tj.w.others': ['不算损耗另列：{list}', 'Not counted, listed apart: {list}'],
  'tj.w.others_stock': ['“库存 → 报表 → 损耗”的合计连这些一起算', '“Stock → Reports → Waste” adds these in'],
  'tj.w.items': ['损耗最多的原料', 'Stock items lost most'],
  'tj.w.col.item': ['原料', 'Stock item'],
  'tj.w.col.qty': ['数量', 'Qty'],
  'tj.w.people': ['谁报的', 'Who wrote them'],
  'tj.w.col.person': ['员工', 'Staff'],
  'tj.w.col.docs': ['张数', 'Wastes'],
  'tj.w.none': ['这段时间没有报损', 'No waste in these days'],
  'tj.w.docs_none': ['这段时间这个原因没有报损单', 'No wastes for this reason in these days'],
  'tj.w.docs_more': ['只列最近 {n} 张', 'The latest {n} only'],
  'tj.w.voided': ['已撤销', 'Undone'],
  'tj.w.no_stock': ['开了库存才有原料成本。下面是送失败带回和退货损耗的商品份数和售价。', 'Stock costs need stock turned on. Below: the portions of failed deliveries and voids after made, at what they sold for.'],
  'tj.w.g.fail': ['送失败关闭的商品', 'Goods of failed deliveries closed'],
  'tj.w.g.fail_s': ['{n} 单 · {p} 份', '{n} orders · {p} portions'],
  'tj.w.g.void': ['退货损耗的商品', 'Goods voided after made'],
  'tj.w.g.void_s': ['{p} 份', '{p} portions'],
  'tj.w.g.at_price': ['按售价', 'at their price'],
  'tj.w.from_stock': ['在店铺统计看走势和送失败 →', 'Trends and failed deliveries in Store statistics →'],
  // 送失败 (§4.3)
  'tj.f.fails': ['送失败', 'Failed'],
  'tj.f.fails_v': ['{n} 次', '{n} times'],
  'tj.f.fails_s': ['{n} 单 · 占外卖单 {pct}%（{out} 单）', '{n} orders · {pct}% of {out} deliveries'],
  'tj.f.fails_s0': ['{n} 单', '{n} orders'],
  'tj.f.delivered': ['最后送到', 'Delivered in the end'],
  'tj.f.orders_v': ['{n} 单', '{n}'],
  'tj.f.delivered_s': ['还在重新配送 {a} · 还没处理 {o}', 'Out again {a} · waiting {o}'],
  'tj.f.closed': ['关闭', 'Closed'],
  'tj.f.closed_s': ['顾客原因 {c} · 店里原因 {s}', "Customer's side {c} · store's side {s}"],
  'tj.f.money': ['关闭的钱', 'Money of the closes'],
  'tj.f.money_s': ['扣下算营业额 · 退给顾客 {back} · 带回报损 {waste}', 'Kept as takings · given back {back} · wasted {waste}'],
  'tj.f.money_s_waste': ['带回报损 {waste}', 'Wasted {waste}'],
  'tj.f.by_reason': ['按原因', 'By reason'],
  'tj.f.col.reason': ['原因', 'Reason'],
  'tj.f.col.times': ['次数', 'Times'],
  'tj.f.by_who': ['按骑手 / 跑腿', 'By rider / courier'],
  'tj.f.col.who': ['谁送的', 'Who took it'],
  'tj.f.col.fails': ['送失败', 'Failed'],
  'tj.f.col.out': ['这段送的单', 'Orders taken out'],
  'tj.f.col.rate': ['占比', 'Rate'],
  'tj.f.courier': ['{name} 跑腿', '{name} courier'],
  'tj.f.rows': ['每一单', 'Each one'],
  'tj.f.rows_hint': ['点单号打开订单详情', 'Tap an order number to open it'],
  'tj.f.col.at': ['时间', 'Time'],
  'tj.f.col.order': ['订单', 'Order'],
  'tj.f.col.result': ['结果', 'Result'],
  'tj.f.col.kept': ['扣下', 'Kept'],
  'tj.f.col.waste': ['带回报损', 'Wasted'],
  'tj.f.r.delivered': ['重新配送 · 送到', 'Sent again · delivered'],
  'tj.f.r.again': ['重新配送中', 'Out again'],
  'tj.f.r.open': ['还没处理', 'Waiting for the store'],
  'tj.f.r.closed_customer': ['关闭 · 顾客原因', "Closed · customer's side"],
  'tj.f.r.closed_store': ['关闭 · 店里原因', "Closed · store's side"],
  'tj.f.r.closed': ['关闭', 'Closed'],
  'tj.f.none': ['这段时间没有送失败的外卖', 'No failed deliveries in these days'],
  'tj.f.more': ['只列最近 {n} 次', 'The latest {n} only'],
})
