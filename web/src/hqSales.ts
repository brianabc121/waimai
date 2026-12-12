// The head office's sales report (docs/CHAIN_DESIGN.md §12.2, mockup 13):
// texts ([zh, en]; the other languages are in locales/) and what the page
// reads. Every figure is a store's own; together is the stores added up,
// each currency on its own (rule LS6).
import { extend } from './i18n'
import type { HQFinRecon } from './hqStaff'

extend({
  'ls.sa.title': ['营业报表', 'Sales report'],
  'ls.sa.sub': ['几家店一起看，也能一家家比；合起来 = 各店相加（规则 LS6），不同币种分开、不换算', 'Several stores together or side by side; together = the stores added up (rule LS6), each currency on its own'],
  'ls.sa.tab.stores': ['按店对比', 'By store'],
  'ls.sa.tab.items': ['按商品', 'By good'],
  'ls.sa.tab.channels': ['按渠道', 'By channel'],
  'ls.sa.tab.hours': ['按时段', 'By hour'],
  'ls.sa.ch_all': ['渠道：全部', 'Channel: all'],
  'ls.sa.ch.dine_in': ['堂食', 'Dine-in'],
  'ls.sa.ch.delivery': ['外卖（自己配送）', 'Delivery (own riders)'],
  'ls.sa.ch.pickup': ['自取', 'Pickup'],
  'ls.sa.ch.platform': ['外卖平台', 'Delivery platforms'],
  'ls.sa.ch.staff': ['代客下单', 'Taken by staff'],
  'ls.sa.ch.service': ['服务订单', 'Service orders'],
  'ls.sa.ch.parcel': ['集运', 'Parcels'],
  'ls.sa.brand_all': ['品牌：全部', 'Brand: all'],
  'ls.sa.brand_note': ['选了品牌，四个标签都只算这个品牌各分店的单', 'With a brand picked, all four tabs count only that brand\'s orders at its outlets'],
  'ls.sa.ch_note': ['渠道只筛“按商品”和“按时段”；按店对比、按渠道总是各店对账的整份', 'The channel narrows the goods and the hours; by store and by channel are always the stores\' whole takings'],
  'ls.sa.stores': ['按店对比', 'By store'],
  'ls.sa.stores_hint': ['和门店“对账”同一个数，按付款那天算', 'The stores\' takings pages\' figures, by the day paid'],
  'ls.sa.col.total': ['营业额', 'Takings'],
  'ls.sa.items': ['商品跨店排行', 'Goods across the stores'],
  'ls.sa.items_hint': ['同一个总部商品各店合在一起；销售额不含税、扣掉优惠，和门店毛利表同一个算法', 'A head office good with every store together; sales before tax and after discounts, as the stores\' margin report'],
  'ls.sa.hq': ['总部', 'HQ'],
  'ls.sa.own': ['{store} 本地', '{store}\'s own'],
  'ls.sa.col.good': ['商品', 'Good'],
  'ls.sa.col.qty': ['份数', 'Portions'],
  'ls.sa.col.sales': ['销售额（不含税）', 'Sales (before tax)'],
  'ls.sa.expand': ['点一行展开看每家店；本地商品按店单列', 'A row opens each store\'s part; a store\'s own goods are listed on their own'],
  'ls.sa.no_items': ['这段时间没卖出商品', 'Nothing sold in these days'],
  'ls.sa.channels': ['按渠道', 'By channel'],
  'ls.sa.channels_hint': ['营业额 · 每张单只算进一个渠道，加起来 = 合计', 'Takings · each order in one channel; they add up to the total'],
  'ls.sa.col.channel': ['渠道', 'Channel'],
  'ls.sa.hours': ['按时段', 'By hour'],
  'ls.sa.hours_hint': ['每小时单数 · 按下单的钟点（各店自己的时间），几家店叠在一起看高峰', 'Orders each hour · by the hour placed (each store\'s own clock), the stores stacked to see the peaks'],
  'ls.sa.col.hour': ['钟点', 'Hour'],
  'ls.sa.peak': ['高峰 {hour}', 'Peak {hour}'],
  'ls.sa.total_row': ['合计', 'Total'],
  'ls.sa.note': ['退款按退的那天算；集运单没有商品，不进商品排行；赠品不算份数。', 'Refunds count on the day given back; parcels have no goods; gifts are not counted as portions.'],
})

export const HQ_CHANNELS = ['dine_in', 'delivery', 'pickup', 'platform', 'staff', 'service', 'parcel'] as const

export interface HQSalesCell { branch_id: number; count: number; amount: number }
export interface HQSalesStore { branch_id: number; name: string; currency: string; recon: HQFinRecon }
export interface HQSalesSum { currency: string; stores: number; recon: HQFinRecon }
export interface HQSalesChannel { currency: string; channel: string; count: number; amount: number; stores: HQSalesCell[] }
export interface HQSalesHour { currency: string; hour: number; count: number; amount: number; stores: HQSalesCell[] }
export interface HQSalesItemStore { branch_id: number; qty: number; amount: number }
export interface HQSalesItem { currency: string; hq_item_id: number; branch_id: number; item_id: number; code: string; name: string
  qty: number; amount: number; stores: HQSalesItemStore[] }
export interface HQSalesBrand { id: number; name: string }
export interface HQSales { from: string; to: string; channel: string; brand: number; brands: HQSalesBrand[]
  stores: HQSalesStore[]; sums: HQSalesSum[]
  channels: HQSalesChannel[]; hours: HQSalesHour[]; items: HQSalesItem[] }
