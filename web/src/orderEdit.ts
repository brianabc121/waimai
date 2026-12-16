// Changing an order's details after it was placed (docs/ORDER_EDIT_DESIGN.md
// §5): the texts of the store's panel and change log and of the rider's
// task, and what they show of a change.
import { extend, t, whenText } from './i18n'
import { fieldName, fieldNames } from './orderFields'
import { addrText } from './place'
import type { FieldChange, Order } from './types'

extend({
  'oe.btn': ['✎ 改资料', '✎ Edit details'],
  'oe.log': ['改动记录', 'Change log'],
  'oe.log_n': ['改动记录 · {n}', 'Change log · {n}'],
  'oe.title': ['改订单资料', 'Edit order details'],
  'oe.sec.contact': ['收货人', 'Recipient'],
  'oe.sec.place': ['送货地址', 'Delivery address'],
  'oe.sec.order': ['订单', 'Order'],
  'oe.sec.why': ['为什么改', 'Why the change'],
  'oe.account': ['下单的账号和会员号不变：{s}', 'The account that ordered and its member number stay: {s}'],
  'oe.member': ['会员号 {n}', 'member {n}'],
  'oe.was': ['原来 {s}', 'was {s}'],
  'oe.empty': ['（空）', '(empty)'],
  'oe.move': ['换地址', 'Change the address'],
  'oe.move_undo': ['不换了', 'Keep the address'],
  'oe.map': ['在地图上选', 'Pick on the map'],
  'oe.same_zone': ['只能换到“{zone}”配送区里的位置，配送费不变', 'Only a place in the “{zone}” delivery area; the delivery fee stays'],
  'oe.zone_change': ['新地址在“{zone}”，换到别的配送区要重算配送费，现在还不能换；请选“{from}”里的位置', 'The new address is in “{zone}”. Moving to another delivery area changes the fee and cannot be done yet; pick a place in “{from}”'],
  'oe.out_of_zone': ['新地址不在任何配送区里', 'The new address is outside every delivery area'],
  'oe.asap': ['尽快', 'As soon as possible'],
  'oe.at': ['预约', 'Scheduled'],
  'oe.r.message': ['顾客发消息说的', 'The customer wrote'],
  'oe.r.call': ['顾客打电话说的', 'The customer called'],
  'oe.r.typo': ['下单时填错了', 'Entered wrong when ordering'],
  'oe.r.other': ['其他', 'Other'],
  'oe.r.note': ['写一句为什么', 'Say why'],
  'oe.r.pick': ['先选为什么改', 'Pick why first'],
  'oe.sum': ['改了 {n} 项，金额不变', '{n} changed; the amount stays'],
  'oe.sum_none': ['还没改什么', 'Nothing changed yet'],
  'oe.tell': ['保存后：{s}', 'Once saved: {s}'],
  'oe.tell.rider': ['推送给骑手 {name}，骑手要点“知道了”', 'the rider {name} gets a push and has to tap “Got it”'],
  'oe.tell.rider_any': ['推送给骑手，骑手要点“知道了”', 'the rider gets a push and has to tap “Got it”'],
  'oe.tell.customer': ['告诉顾客改了哪几项（不写号码和地址）', 'the customer is told what changed (not the new values)'],
  'oe.tell.kitchen': ['后厨看到新备注', 'the kitchen sees the new note'],
  'oe.saved': ['资料改好了', 'Details changed'],
  'oe.cancel': ['取消', 'Cancel'],
  // why a field cannot change now
  'oe.why.delivered': ['已送达，不能改了', 'Delivered: too late'],
  'oe.why.picked_up': ['已取走，不能改了', 'Taken: too late'],
  'oe.why.rider_took': ['骑手已取走，位置不能改了（门牌、怎么走还能改）', 'The rider has it: the place cannot change (the unit and directions can)'],
  'oe.why.packed': ['已打包，不能改了', 'Packed: too late'],
  'oe.why.kitchen_started': ['后厨已经开始做，时间不能改了', 'The kitchen has started: the time stays'],
  'oe.why.service_started': ['服务已开始，不能改了', 'The service has started: too late'],
  'oe.why.departed': ['已出发上门，不能改了', 'On the way to the customer: too late'],
  'oe.why.not_delivery': ['这单没有送货地址', 'This order has no delivery address'],
  'oe.why.no_zone': ['这单在配送区外，换地址要重算配送费，现在还不能改', 'Outside the delivery areas: a new address changes the fee and cannot be set yet'],
  'oe.why.failed': ['送失败的单改地址再送，现在还不能用', 'A new address after a failed delivery cannot be set yet'],
  'oe.why.scheduling_off': ['店里没开预约', 'The store takes no orders for later'],
  'oe.why.use_move': ['时间请用“改约”', 'Move the booking to change the time'],
  'oe.why.not_yet': ['上门地址现在还不能改', 'The visit address cannot change yet'],
  'oe.why.platform': ['平台单的资料以平台为准，不能改', "A platform's order keeps the platform's details"],
  'oe.why.dine_in': ['堂食单请用换桌', 'Dine-in: move the table instead'],
  'oe.why.parcel': ['集运单现在还不能改', 'Parcel orders cannot be changed yet'],
  'oe.why.closed': ['订单已结束，不能改了', 'The order is over: too late'],
  // on the order
  'oe.tag.addr': ['地址已改', 'Address changed'],
  'oe.tag.details': ['资料已改', 'Details changed'],
  'oe.old_addr': ['原地址', 'Old address'],
  'oe.old_at': ['{time} 改的', 'changed {time}'],
  'oe.rider_unseen': ['骑手还没点“知道了”', 'The rider has not tapped “Got it” yet'],
  'oe.rider_seen': ['骑手 {time} 看过', 'The rider saw it at {time}'],
  'oe.reprint': ['资料改过了，之前打的小票是旧的，请重打', 'The details changed: tickets printed before are out of date, print again'],
  // the rider's task
  'oe.rd.bar': ['店里改了：{fields}（{time}）', 'The store changed: {fields} ({time})'],
  'oe.rd.addr': ['地址改了，按新地址送', 'The address changed: deliver to the new one'],
  'oe.rd.ok': ['知道了', 'Got it'],
  'oe.rd.seen': ['已看', 'Seen'],
  // the change log
  'oe.l.empty': ['还没有记录', 'Nothing yet'],
  'oe.l.by.customer': ['顾客', 'Customer'],
  'oe.l.by.key': ['开放接口', 'Open API'],
  'oe.l.by.rider': ['骑手', 'Rider'],
  'oe.l.by.system': ['系统', 'System'],
  'oe.l.why': ['原因：{s}', 'Why: {s}'],
  'oe.l.told': ['已告诉顾客', 'Customer told'],
  'oe.l.rider': ['骑手 {name}', 'Rider {name}'],
  'oe.l.rider_seen': ['{time} 看过', 'saw it {time}'],
  'oe.l.rider_unseen': ['还没看', 'not seen yet'],
  'oe.a.order.details_changed': ['改资料', 'Details changed'],
  'oe.a.order.placed': ['下单', 'Placed'],
  'oe.a.order.placed_by_staff': ['代客下单', 'Placed by staff'],
  'oe.a.order.accepted': ['接单', 'Accepted'],
  'oe.a.order.rejected': ['拒单', 'Rejected'],
  'oe.a.order.cancelled': ['取消', 'Cancelled'],
  'oe.a.order.packed': ['打包', 'Packed'],
  'oe.a.order.handed_off': ['交接', 'Handed over'],
  'oe.a.order.picked_up': ['顾客取走', 'Picked up'],
  'oe.a.delivery.assigned': ['派骑手', 'Rider assigned'],
  'oe.a.delivery.redeliver': ['重新配送', 'Redelivery'],
  'oe.a.delivery.picked_up': ['骑手取餐', 'Rider picked up'],
  'oe.a.delivery.arrived': ['骑手到了', 'Rider arrived'],
  'oe.a.delivery.delivered': ['送达', 'Delivered'],
  'oe.a.delivery.failed': ['送失败', 'Delivery failed'],
  'oe.a.item.start': ['开始做', 'Started'],
  'oe.a.item.ready': ['做好', 'Ready'],
  'oe.a.item.rushed': ['催单', 'Rushed'],
  'oe.a.order.addon': ['加单', 'Add-on'],
  'oe.a.order.adjusted': ['结账优惠', 'Checkout discount'],
  'oe.a.order.refunded': ['退款', 'Refund'],
  'oe.a.order.payment_recorded': ['记收款', 'Payment recorded'],
  'oe.a.order.aftersale_requested': ['顾客申请售后', 'After-sales requested'],
  'oe.a.service.moved': ['改约', 'Booking moved'],
  'oe.a.table.moved': ['换桌', 'Table moved'],
  'oe.a.other': ['其他操作', 'Other step'],
})

// the order's statuses that close a field are said for that field
export function whyText(o: Pick<Order, 'service_type'>, field: string, why: string): string {
  if (why === 'picked_up' && field === 'address_line' && o.service_type === 'delivery') return t('oe.why.rider_took')
  return t('oe.why.' + why)
}

// valueText is a field's value as the page shows it: a time in the store's
// time zone, "as soon as possible" for none, "(empty)" for an empty text.
export function valueText(field: string, v: string, tz?: string): string {
  if (field === 'scheduled_for') return v ? whenText(v, tz) : t('oe.asap')
  return v || t('oe.empty')
}

// diffLine is "门牌 15C → 15D".
export const diffLine = (d: FieldChange, tz?: string) =>
  `${fieldName(d.field)}: ${valueText(d.field, d.from, tz)} → ${valueText(d.field, d.to, tz)}`

// the old address, on one line
export const oldAddrText = (o: Order) => o.old_address ? addrText({ address_line: o.old_address.line, address_unit: o.old_address.unit }) : ''

// addrMarked: the address changed while a rider had the order (brian
// 2026-12-16), so it is marked out; otherMarked: other details did.
export const addrMarked = (o: Order) => !!o.old_address?.rider_id
export const otherMarked = (o: Order) => !addrMarked(o) && !!o.changed?.rider_id
// the rider who had the order then has not said they saw the latest change
export const riderUnseen = (o: Order) => !!o.changed?.rider_id && !o.changed.rider_seen_at &&
  !['delivered', 'failed'].includes(o.delivery?.status ?? '')

// what the rider's bar says changed: the fields of the latest change
export const changedFields = (o: Order) => fieldNames(o.changed?.fields ?? [])

// actionText names a line of the change log.
export function actionText(action: string): string {
  const k = 'oe.a.' + action
  return t(k) === k ? t('oe.a.other') : t(k)
}
