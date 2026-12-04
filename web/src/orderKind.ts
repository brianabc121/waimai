// Goods orders and service orders (docs/ORDER_KIND_DESIGN.md): the words of
// the two kinds, wherever the back office splits by them.
import { extend } from './i18n'

export type OrderKind = 'goods' | 'service' | 'parcel'
// The ways of selling of each kind (branches.service_modes), §9.
export const GOODS_MODES = ['delivery', 'pickup', 'dine_in'] as const
export const SERVICE_MODES = ['visit', 'home'] as const

// kindsValue is a coupon's order kinds as one choice: goods, service, both
// of them, or parcel (集运单, docs/PARCEL_DESIGN.md JY10).
export const kindsValue = (k?: string[] | null) => !k?.length ? 'goods' : k.length === 1 ? k[0] : 'both'
export const kindsOf = (v: string): OrderKind[] => v === 'both' ? ['goods', 'service'] : v === 'service' || v === 'parcel' ? [v] : ['goods']

extend({
  'ok.goods_orders': ['商品订单', 'Goods orders'],
  'ok.service_orders': ['服务订单', 'Service orders'],
  'ok.tab_service': ['服务活动', 'Service offers'],
  'ok.new_svc': ['新建服务活动', 'New service offer'],
  'ok.svc_hint': ['服务活动只用在服务订单上（约好的服务和到店开的单），和外卖、堂食活动互不串；服务订单里卖的商品也算进门槛。', 'Service offers apply to service orders only (bookings and visits) and never mix with delivery or dine-in offers. Goods sold on a service order count toward the threshold.'],
  'ok.kinds': ['适用订单', 'For orders'],
  'ok.k.goods': ['商品订单', 'Goods orders'], 'ok.k.service': ['服务订单', 'Service orders'], 'ok.k.both': ['都可以', 'Both'],
  'ok.k.parcel': ['集运单', 'Parcel orders'],
  'ok.kinds_hint': ['服务订单的券在到店结账时用。', 'Coupons on service orders are used when paying at the store.'],
  'su.g.goods': ['卖商品', 'Sell goods'], 'su.g.service': ['卖服务', 'Sell services'],
  'su.m.visit': ['到店服务', 'Services at the store'],
  'su.m.visit_sub': ['顾客约好时间到店，服务人员来做（理发、按摩、美甲……）', 'Customers book a time and come in; your staff serve them (hair, massage, nails…)'],
  'su.m.home': ['上门服务', 'Home visits'],
  'su.m.home_sub': ['顾客约好时间和地址，服务人员上门做（保洁、维修、上门美甲……），收上门费', 'Customers book a time and their address; your staff go there (cleaning, repairs, nails at home…), with a fee for coming'],
  'ok.home_review.pending': ['按摩类的店开上门服务要平台审核，审核通过前顾客约不了上门。', 'Massage at home waits for the platform\'s check; until then customers cannot book it.'],
  'ok.home_review.rejected': ['平台没有通过上门服务的审核，可以问平台客服原因；改好后重新保存经营方式就会再审。', 'The platform did not approve home visits; ask platform support why. Save the ways of selling again to be checked again.'],
  'ok.home_review.approved': ['平台已通过上门服务的审核。', 'The platform approved home visits.'],
  'ok.home_zones': ['上门范围和上门费用“配送地图”里的配送范围和配送费。', 'Where you go and the fee for coming are the delivery areas and fees on the delivery map.'],
  'ok.modes': ['经营方式', 'How you sell'],
  'ok.modes_hint': ['卖商品和卖服务可以都勾。后台左侧按你卖什么显示：只卖服务的店没有后厨、桌台和配送。', 'You can tick both goods and services. The side menu follows what you sell: a store that only sells services has no kitchen, tables or delivery.'],
  'ok.modes_saved': ['经营方式已保存', 'Saved'],
  'ok.recon_goods': ['商品订单', 'Goods orders'], 'ok.recon_service': ['服务订单', 'Service orders'],
  'ok.recon_service_hint': ['服务订单只算已完成结账的，取消和爽约的不算。', 'Only service orders paid and done count; cancelled and no-shows do not.'],
  'ok.src.mall': ['商城预约', 'Booked on the marketplace'], 'ok.src.web': ['店铺页预约', 'Booked on your page'],
  'ok.src.staff': ['店员代约', 'Booked by staff'], 'ok.src.walk_in': ['直接来', 'Walk-in'],
  // 集运（docs/PARCEL_DESIGN.md §5.1）
  'su.m.parcel': ['集运', 'Parcels'],
  'su.m.parcel_sub': ['顾客在国内网购寄到你的仓库，你合箱发到这里，顾客到自提点取或者送上门', 'Customers shop in China and send to your warehouse; you pack and ship here, for pickup or delivery'],
  'su.g.parcel': ['快递集运', 'Parcel forwarding'],
  'su.t.parcel': ['快递集运', 'Parcel forwarding'], 'su.t.transport': ['运输物流', 'Transport & logistics'],
})
