// Goods orders and service orders (docs/ORDER_KIND_DESIGN.md): the words of
// the two kinds, wherever the back office splits by them.
import { extend } from './i18n'

export type OrderKind = 'goods' | 'service'
// The ways of selling of each kind (branches.service_modes), §9.
export const GOODS_MODES = ['delivery', 'pickup', 'dine_in'] as const
export const SERVICE_MODES = ['visit'] as const

// kindsValue is a coupon's order kinds as one choice: goods, service or both.
export const kindsValue = (k?: string[] | null) => !k?.length || (k.length === 1 && k[0] === 'goods') ? 'goods' : k.length === 1 ? 'service' : 'both'
export const kindsOf = (v: string): OrderKind[] => v === 'both' ? ['goods', 'service'] : v === 'service' ? ['service'] : ['goods']

extend({
  'ok.goods_orders': ['商品订单', 'Goods orders'],
  'ok.service_orders': ['服务订单', 'Service orders'],
  'ok.tab_service': ['服务活动', 'Service offers'],
  'ok.new_svc': ['新建服务活动', 'New service offer'],
  'ok.svc_hint': ['服务活动只用在服务订单上（约好的服务和到店开的单），和外卖、堂食活动互不串；服务订单里卖的商品也算进门槛。', 'Service offers apply to service orders only (bookings and visits) and never mix with delivery or dine-in offers. Goods sold on a service order count toward the threshold.'],
  'ok.kinds': ['适用订单', 'For orders'],
  'ok.k.goods': ['商品订单', 'Goods orders'], 'ok.k.service': ['服务订单', 'Service orders'], 'ok.k.both': ['都可以', 'Both'],
  'ok.kinds_hint': ['服务订单的券在到店结账时用。', 'Coupons on service orders are used when paying at the store.'],
  'su.g.goods': ['卖商品', 'Sell goods'], 'su.g.service': ['卖服务', 'Sell services'],
  'su.m.visit': ['到店服务', 'Services at the store'],
  'su.m.visit_sub': ['顾客约好时间到店，服务人员来做（理发、按摩、美甲……）', 'Customers book a time and come in; your staff serve them (hair, massage, nails…)'],
  'ok.modes': ['经营方式', 'How you sell'],
  'ok.modes_hint': ['卖商品和卖服务可以都勾。后台左侧按你卖什么显示：只卖服务的店没有后厨、桌台和配送。', 'You can tick both goods and services. The side menu follows what you sell: a store that only sells services has no kitchen, tables or delivery.'],
  'ok.modes_saved': ['经营方式已保存', 'Saved'],
  'ok.recon_goods': ['商品订单', 'Goods orders'], 'ok.recon_service': ['服务订单', 'Service orders'],
  'ok.recon_service_hint': ['服务订单只算已完成结账的，取消和爽约的不算。', 'Only service orders paid and done count; cancelled and no-shows do not.'],
  'ok.src.mall': ['商城预约', 'Booked on the marketplace'], 'ok.src.web': ['店铺页预约', 'Booked on your page'],
  'ok.src.staff': ['店员代约', 'Booked by staff'], 'ok.src.walk_in': ['直接来', 'Walk-in'],
})
