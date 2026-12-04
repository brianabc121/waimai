// 快递集运在别的页面上露面的几句话（订单列表“集运”标签、店铺页入口、
// “我的”入口）：单独放这里，这些页面不用带上集运的全部文字。
import { extend } from '../../i18n'

extend({
  'jy.nav': ['集运', 'Parcels'],
  'jy.boxes_n': ['{n} 箱', '{n} boxes'],
  'jy.parcels_n': ['{n} 个包裹', '{n} parcels'],
  'jy.pickup_code': ['取件码', 'Pickup code'],
  'jy.c.mine': ['我的集运', 'My parcels'],
  'jy.c.mine_sub': ['在国内网购寄到集运商家的仓库，合箱发过来', 'Shop in China, send to the forwarder\'s warehouse, get it shipped here'],
  'jy.c.tab': ['集运', 'Parcels'],
  'me.parcels': ['我的集运', 'My parcels'],
  // 集运活动（优惠页，JY10）
  'jy.promo.tab': ['集运活动', 'Parcel offers'],
  'jy.promo.new': ['新建集运活动', 'New parcel offer'],
  'jy.promo.hint': ['集运活动只用在集运单上：门槛和折扣按运费、附加费、增值服务、仓储费、保价费合计算，不含上门费；“免上门费”只免送货上门的费用。', 'Parcel offers apply to parcel orders only: the threshold and the discount count the freight, surcharges, extra services, storage and insurance, not the delivery fee; "free delivery" takes off only the fee for bringing the boxes.'],
  'jy.promo.lines': ['适用线路（不勾就是全部线路）', 'Lines (none ticked: every line)'],
  'jy.promo.all_lines': ['全部线路', 'Every line'],
  'jy.promo.free_fee': ['免上门费', 'Free delivery to the door'],
  // reviews of a shipment (§4.8)
  'jy.rv.title': ['评价', 'Reviews'],
  'jy.rv.speed': ['时效', 'Speed'],
  'jy.rv.packing': ['包装', 'Packing'],
  'jy.rv.service': ['服务', 'Service'],
  'jy.sh.entry': ['寄快递', 'Send parcels'],
  'jy.c.store_entry': ['集运：拿仓库地址、预报、申请打包', 'Parcels: warehouse address, forecasts, packing'],
})
