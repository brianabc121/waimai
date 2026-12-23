// The platform's fee on orders (平台服务费, docs/PLATFORM_FEE_DESIGN.md §4.6):
// what the store reads of its merchant's fee book. Every amount here is the
// server's (FW10): the pages show them and work nothing out.
import { extend, t } from './i18n'

export interface FeeBySource { source: string; orders: number; fee: number }
export interface FeeBook { currency: string; due: number; month_fee: number; month: FeeBySource[] }
export interface FeeRateNow {
  kind: 'goods' | 'service' | 'parcel'; source: string; rate_bp: number; cap: number; scope: 'default' | 'country' | 'merchant'
  ends_at?: string; next_bp?: number; next_from?: string
}
export interface FeeSummary {
  merchant_id: number; merchant_name: string; stores: number; currency: string; timezone: string; books: FeeBook[]; rates: FeeRateNow[]
}
export interface FeeLine {
  id: number; journal_id: number; kind: 'fee_charge' | 'fee_return'; at: string; amount: number; due_after: number; currency: string
  merchant_id: number; merchant_name?: string; branch_id: number; branch_name: string; order_id: number; order_no: string; public_no: string
  order_kind: string; source: string; rate_bp: number; base: number; refund_id?: number
}
export interface FeeLineList { lines: FeeLine[]; more: boolean }
export interface OrderFee {
  source: string; rate_bp: number; cap: number; state: 'charged' | 'estimate' | 'none'; base: number; fee: number; charged: number
  returned: number; charged_at?: string; currency: string
}
export interface FeePeriod {
  from: string; to: string; currency: string; orders: number; charged: number; returns: number; returned: number; net: number
  due: number; stores: number
}

extend({
  'fw.nav': ['平台服务费', 'Platform service fee'],
  'fw.hint': ['顾客在商城下的单、用店铺链接下的单，订单完成后按费率记一笔平台服务费，先欠着，之后统一付给平台。这笔钱不从订单金额和营业额里扣；完成后退款，平台服务费按比例退回。',
    'Orders placed in the mall and through your store link owe the platform a service fee once they are completed. It is owed now and paid to the platform later; it is not taken off the order or your sales. A refund after completion gives the fee back in proportion.'],
  'fw.due': ['现在欠平台', 'Owed to the platform'], 'fw.prepaid': ['预存还有', 'Paid ahead'],
  'fw.due_sub': ['记的 − 退回的', 'Charged less given back'],
  'fw.chain': ['全商户 {n} 家门店合计', 'All {n} stores of the merchant together'],
  'fw.month': ['本月平台服务费', 'Platform service fee this month'],
  'fw.month_src': ['{s} {n} 笔 {v}', '{s}: {n}, {v}'],
  'fw.rates': ['现在的费率', 'Rates now'],
  'fw.rate_line': ['{s} {r}', '{s} {r}'],
  'fw.rate_cap': ['每单最多 {v}', 'at most {v} an order'],
  'fw.rate_own': ['平台给本商户单独定的', 'Set for this merchant by the platform'],
  'fw.rate_until': ['到 {d} 为止', 'until {d}'],
  'fw.rate_next': ['{d} 起 {s} 改为 {r}', 'From {d}: {s} {r}'],
  'fw.rate_none': ['现在不收平台服务费', 'No platform service fee is charged now'],
  'fw.src.mall': ['商城单', 'Mall orders'], 'fw.src.web': ['店铺链接单', 'Store-link orders'], 'fw.src.dine_in': ['堂食', 'Dine-in'],
  'fw.src.staff': ['店员下的单', 'Orders entered by staff'], 'fw.src.walk_in': ['直接到店的服务单', 'Walk-in service orders'],
  'fw.src.platform': ['外卖平台单', 'Delivery-app orders'],
  'fw.kind.goods': ['商品订单', 'Goods orders'], 'fw.kind.service': ['服务订单', 'Service orders'], 'fw.kind.parcel': ['集运单', 'Parcel orders'],
  'fw.lines': ['明细（本店）', 'Lines (this store)'],
  'fw.f.all': ['全部', 'All'], 'fw.f.fee_charge': ['记的', 'Charged'], 'fw.f.fee_return': ['退回的', 'Given back'],
  'fw.c.time': ['时间', 'Time'], 'fw.c.order': ['订单', 'Order'], 'fw.c.source': ['来源', 'Placed'], 'fw.c.base': ['计费金额', 'Charged on'],
  'fw.c.rate': ['费率', 'Rate'], 'fw.c.fee': ['平台服务费', 'Platform service fee'], 'fw.c.after': ['记完后欠', 'Owed after'],
  'fw.k.fee_return': ['退款退回', 'Given back on a refund'],
  'fw.base_left': ['退款后剩 {v}', '{v} left after the refund'],
  'fw.none': ['还没有平台服务费。商城单和店铺链接单完成后会出现在这里。', 'No platform service fee yet. Completed mall and store-link orders appear here.'],
  'fw.more': ['加载更多', 'Load more'],
  'fw.ask': ['哪一笔不对？联系平台', 'Something wrong? Ask the platform'],
  'fw.o.charged': ['平台服务费 {v} · {s} {r}', 'Platform service fee {v} · {s} {r}'],
  'fw.o.estimate': ['平台服务费预计 {v} · {s} {r}，订单完成后记', 'Platform service fee about {v} · {s} {r}, charged when the order is completed'],
  'fw.o.returned': ['已记 {c}，退款退回 {b}', 'Charged {c}, {b} given back on refunds'],
  'fw.o.none': ['平台服务费：这张单不收', 'Platform service fee: none on this order'],
  'fw.rc.title': ['平台服务费', 'Platform service fee'],
  'fw.rc.hint': ['这是要付给平台的，不从上面的营业额和钱箱里扣。', 'Owed to the platform; not taken off the sales or the drawer above.'],
  'fw.rc.charged': ['本期记的（{n} 单）', 'Charged in the period ({n} orders)'],
  'fw.rc.returned': ['退款退回的（{n} 笔）', 'Given back on refunds ({n})'],
  'fw.rc.net': ['本期合计', 'Net for the period'],
  'fw.rc.due': ['现在欠平台', 'Owed to the platform now'],
  'fw.rc.due_chain': ['现在欠平台（全商户 {n} 家门店）', 'Owed to the platform now (all {n} stores)'],
  'fw.rc.open': ['看明细', 'See the lines'],
  'fw.bl.col': ['平台服务费', 'Platform fee'],
})

// rateText writes a rate in basis points as a percentage: 500 → 5%, 50 → 0.5%.
export function rateText(bp: number): string {
  return String(Math.round(bp) / 100) + '%'
}

export const feeSourceName = (s: string) => t('fw.src.' + s)
