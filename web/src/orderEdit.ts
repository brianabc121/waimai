// Changing an order's details after it was placed (docs/ORDER_EDIT_DESIGN.md
// §5): the texts of the store's panel and change log and of the rider's
// task, and what they show of a change.
import { extend, t, whenText } from './i18n'
import { fieldName, fieldNames } from './orderFields'
import { addrText } from './place'
import type { FieldChange, Order } from './types'

// the blocks of the details popup, one for each card of the order's details
// (docs/ORDER_EDIT_POPUP_DESIGN.md §2.2): the place, the person, the note and the time
export type EditPart = 'place' | 'contact' | 'order'

extend({
  'oe.btn': ['✎ 改资料', '✎ Edit details'],
  // the details popup (docs/ORDER_EDIT_POPUP_DESIGN.md)
  'oe.edit': ['修改', 'Edit'],
  'oe.x': ['关闭', 'Close'],
  'oe.tab.edit': ['改资料', 'Edit details'],
  'oe.tab.off': ['不能改了', 'locked'],
  'oe.part.place': ['配送地址', 'Delivery address'],
  'oe.part.contact': ['顾客', 'Customer'],
  'oe.part.order': ['订单备注和时间', 'Order note and time'],
  'oe.part.note': ['订单备注', 'Order note'],
  'oe.go': ['修改 ›', 'Edit ›'],
  'oe.no_note': ['没有备注', 'No note'],
  'oe.changed_n': ['已改 {n} 次', 'Changed {n}×'],
  'oe.l.all': ['全部 {n}', 'All {n}'],
  'oe.l.only': ['只看改资料 {n}', 'Detail changes {n}'],
  'oe.why.no_perm': ['你没有改订单资料的权限，只能看记录', 'You may not edit order details: the log only'],
  'oe.log': ['改动记录', 'Change log'],
  'oe.l.order': ['订单记录', 'Order history'],
  'oe.title': ['改订单资料', 'Edit order details'],
  'oe.sec.why': ['为什么改', 'Why the change'],
  'oe.account': ['下单的账号和会员号不变：{s}', 'The account that ordered and its member number stay: {s}'],
  'oe.member': ['会员号 {n}', 'member {n}'],
  'oe.was': ['原来 {s}', 'was {s}'],
  'oe.empty': ['（空）', '(empty)'],
  'oe.move': ['换地址', 'Change the address'],
  'oe.move_undo': ['不换了', 'Keep the address'],
  'oe.map': ['在地图上选', 'Pick on the map'],
  'oe.out_of_zone': ['新地址不在任何配送区里', 'The new address is outside every delivery area'],
  'oe.asap': ['尽快', 'As soon as possible'],
  'oe.at': ['预约', 'Scheduled'],
  'oe.r.message': ['顾客发消息说的', 'The customer wrote'],
  'oe.r.call': ['顾客打电话说的', 'The customer called'],
  'oe.r.typo': ['下单时填错了', 'Entered wrong when ordering'],
  'oe.r.other': ['其他', 'Other'],
  'oe.r.note': ['写一句为什么', 'Say why'],
  'oe.r.customer': ['顾客自己改的', 'Changed by the customer'],
  'oe.r.platform': ['外卖平台改的', 'Changed by the delivery platform'],
  'oe.r.pick': ['先选为什么改', 'Pick why first'],
  'oe.sum': ['改了 {n} 项，金额不变', '{n} changed; the amount stays'],
  'oe.sum_none': ['还没改什么', 'Nothing changed yet'],
  'oe.sum_money': ['改了 {n} 项，应付变成 {s}', '{n} changed; to pay becomes {s}'],
  // the money of a new address (§6, mockup 04)
  'oe.m.head': ['金额跟着变', 'The money changes'],
  'oe.m.same': ['配送费和应付不变', 'The delivery fee and the amount to pay stay'],
  'oe.m.zone': ['配送区', 'Delivery area'],
  'oe.m.outside': ['配送范围外', 'Outside the delivery areas'],
  'oe.m.fee': ['配送费', 'Delivery fee'],
  'oe.m.typed': ['店员填的', 'typed by staff'],
  'oe.m.fee_off': ['配送费优惠', 'Off the delivery fee'],
  'oe.m.total': ['应付', 'To pay'],
  'oe.m.collect': ['门口收', 'Collected at the door'],
  'oe.m.credit_back': ['退回顾客的店铺余额', "Back to the customer's store balance"],
  'oe.m.overpaid': ['多收了，送达后退给顾客', 'Paid too much: give it back once delivered'],
  'oe.m.courier_over': ['跑腿多交了，送达后用现金退给跑腿', 'The courier handed over too much: give it back in cash once delivered'],
  'oe.m.short': ['新配送区起送 {min}，商品还差 {short}，照样能保存', "The new area's minimum is {min}, {short} short; it can still be saved"],
  'oe.m.fee_typed': ['新地址的配送费', 'Delivery fee for the new address'],
  'oe.m.fee_was': ['原来 {s}', 'was {s}'],
  'oe.m.fee_why_rider': ['骑手已出发，改地址后的配送费由店员填', 'The rider has set off: staff type the fee for the new address'],
  'oe.m.fee_why_outside': ['新地址不在任何配送区里，配送费由店员填', 'The new address is outside every delivery area: staff type the fee'],
  'oe.m.rider_hint': ['骑手已出发，地址还能改，配送费由店员填', 'The rider has set off: the address can still change, at a fee you type'],
  'oe.m.zone_hint': ['现在在“{zone}”配送区；换到别的区按新区重算配送费', 'In the “{zone}” delivery area now; another area works the fee out again'],
  'oe.m.zone_hint_home': ['现在在“{zone}”区；换到别的区按新区重算上门费', 'In the “{zone}” area now; another area works the home visit fee out again'],
  'oe.m.fee_home': ['上门费', 'Home visit fee'],
  'oe.m.collect_home': ['还要收', 'Still to collect'],
  'oe.home.address': ['上门地址', 'Visit address'],
  'oe.m.pick_zone': ['选配送区', 'Pick the delivery area'],
  'oe.m.fee_required': ['骑手已出发，请填新地址的配送费', 'The rider has set off: type the delivery fee for the new address'],
  'oe.m.set_total': ['这单改过实收，先在“结账优惠”里去掉再换配送区', 'The amount to pay was typed: take it off under Checkout discount before changing the area'],
  'oe.m.collected': ['骑手已经在门口收过钱，配送费不能再改', 'The rider already took the money at the door: the fee cannot change'],
  'oe.m.quote_changed': ['订单金额刚刚变了，请看一眼新的金额再保存', "The order's amount just changed: check the new amount and save again"],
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
  'oe.why.scheduling_off': ['店里没开预约', 'The store takes no orders for later'],
  'oe.why.use_move': ['时间请用“改约”', 'Move the booking to change the time'],
  'oe.why.sent_out': ['包裹已经派送出门，地址不能改了', 'Out for delivery: the address stays'],
  'oe.why.at_point': ['包裹已经到自提点，不能换了', 'At the pickup point: it stays there'],
  'oe.why.parcel_return': ['退回卖家的包裹按卖家地址寄，不能改', 'A parcel going back to its seller: nothing to change'],
  'oe.why.no_point': ['这单没有自提点', 'This order has no pickup point'],
  'oe.why.platform': ['平台单的资料以平台为准，不能改', "A platform's order keeps the platform's details"],
  'oe.why.dine_in': ['堂食单请用换桌', 'Dine-in: move the table instead'],
  'oe.why.parcel': ['集运单不改这一项', 'A parcel order keeps this'],
  'oe.why.closed': ['订单已结束，不能改了', 'The order is over: too late'],
  'oe.why.group_run': ['拼单的单跟着拼单走：地点和时间在拼单页改', 'A group order sets the place and the time: change them on its page'],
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
  'oe.rd.money': ['配送费 {from} → {to}，按下面的新金额收钱', 'Delivery fee {from} → {to}: collect the new amount below'],
  'oe.rd.ok': ['知道了', 'Got it'],
  'oe.rd.seen': ['已看', 'Seen'],
  // the change log
  'oe.l.empty': ['还没有记录', 'Nothing yet'],
  'oe.l.by.customer': ['顾客', 'Customer'],
  'oe.l.by.platform': ['外卖平台', 'Delivery platform'],
  // a guest at a table adding to its bill by the table's code (review 21f1e0c F14-18: the line showed "oe.l.by.guest")
  'oe.l.by.guest': ['客人扫码', 'Guest (table code)'],
  'oe.l.by.key': ['开放接口', 'Open API'],
  'oe.l.by.rider': ['骑手', 'Rider'],
  'oe.l.by.system': ['系统', 'System'],
  'oe.l.why': ['原因：{s}', 'Why: {s}'],
  'oe.l.told': ['已告诉顾客', 'Customer told'],
  'oe.l.rider': ['骑手 {name}', 'Rider {name}'],
  'oe.l.rider_seen': ['{time} 看过', 'saw it {time}'],
  'oe.l.rider_unseen': ['还没看', 'not seen yet'],
  'oe.l.money': ['配送费 {fee_from} → {fee_to}，应付 {from} → {to}', 'Delivery fee {fee_from} → {fee_to}; to pay {from} → {to}'],
  'oe.l.typed': ['（店员填的）', ' (typed by staff)'],
  'oe.l.end.timeout': ['没有及时处理', 'not answered in time'],
  'oe.l.end.picked_up': ['骑手已取走', 'the rider took the order'],
  'oe.l.end.closed': ['订单已结束', 'the order closed'],
  // the kitchen's board: the note changed after the order was placed (§5.3)
  'oe.k.note_changed': ['备注已改', 'Note changed'],
  'oe.k.note_was': ['原来', 'Was'],
  'oe.k.note_none': ['（已删掉）', '(removed)'],
  'oe.a.order.details_changed': ['改资料', 'Details changed'],
  'oe.a.order.placed': ['下单', 'Placed'],
  'oe.a.order.placed_by_staff': ['代客下单', 'Placed by staff'],
  'oe.a.order.accepted': ['接单', 'Accepted'],
  'oe.a.order.rejected': ['拒单', 'Rejected'],
  'oe.a.order.cancelled': ['取消', 'Cancelled'],
  'oe.a.order.deleted': ['删除订单', 'Deleted'],
  'oe.a.order.restored': ['恢复订单', 'Restored'],
  'oe.a.order.bags_changed': ['改袋数', 'Bags changed'],
  'oe.a.order.back_to_kitchen': ['退回备餐', 'Back to the kitchen'],
  'oe.a.order.unpacked': ['退回到待打包', 'Back to packing'],
  'oe.a.delivery.handoff_undone': ['退回到待交骑手', 'Back to waiting for the rider'],
  'oe.a.order.packed': ['打包', 'Packed'],
  'oe.a.order.handed_off': ['交接', 'Handed over'],
  'oe.a.order.picked_up': ['顾客取走', 'Picked up'],
  'oe.a.delivery.assigned': ['派骑手', 'Rider assigned'],
  'oe.a.delivery.redeliver': ['重新配送', 'Redelivery'],
  'oe.a.delivery.picked_up': ['骑手取餐', 'Rider picked up'],
  'oe.a.delivery.arrived': ['骑手到了', 'Rider arrived'],
  'oe.a.delivery.delivered': ['送达', 'Delivered'],
  'oe.a.delivery.failed': ['送失败', 'Delivery failed'],
  // a change of rider on the way (docs/RIDER_SWAP_DESIGN.md §4.8)
  'oe.a.rider.trouble': ['骑手报车坏了 / 出事故', 'Rider reported a breakdown'],
  'oe.a.delivery.swap_arranged': ['安排换骑手', 'Change of rider arranged'],
  'oe.a.delivery.swapped': ['新骑手接手', 'Taken over by another rider'],
  'oe.a.delivery.swap_cancelled': ['撤回换骑手', 'Change of rider called off'],
  'oe.a.delivery.swap_missed': ['接手没成', 'Not taken over'],
  'oe.a.cash.float_moved': ['零钱跟着袋子交给新骑手', 'Change handed on with the bag'],
  'oe.a.order.closed_after_failed_delivery': ['送失败关闭', 'Closed after a failed delivery'],
  // what came back with it (docs/FAIL_WASTE_STATS_DESIGN.md §3.3)
  'oe.l.fail_waste': ['带回报损 {no}', 'Written off on return: {no}'],
  'oe.l.fail_put': ['放回库存 {n} 份', '{n} put back into stock'],
  // an outside courier (docs/DISPATCH_DESIGN.md §20; docs/DELIVERY_FAIL_DESIGN.md §4.5)
  'oe.a.courier.booked': ['登记跑腿', 'Courier written down'],
  'oe.a.courier.edited': ['改跑腿信息', 'Courier details changed'],
  'oe.a.courier.over_refunded': ['跑腿多交的退给跑腿', 'Overpayment given back to the courier'],
  'oe.a.courier.handed': ['交外部跑腿', 'Sent with a courier'],
  'oe.a.courier.done': ['跑腿送达', 'Delivered by the courier'],
  'oe.a.courier.cancelled': ['跑腿没来取', "The courier didn't come"],
  'oe.a.courier.failed': ['跑腿送失败带回', 'The courier brought it back'],
  // an order of an outside platform (docs/PLATFORM_ORDER_CHANGES_DESIGN.md)
  'oe.a.order.platform_placed': ['记下平台单', 'Platform order entered'],
  'oe.a.order.platform_pushed': ['平台推来的单', 'Sent in by the platform'],
  'oe.a.order.platform_push_typed': ['平台推来，对上手工录的单', 'Sent in by the platform, matched to the one typed in'],
  'oe.a.order.platform_changed': ['平台改了这单', 'Changed by the platform'],
  'oe.a.order.platform_change_seen': ['看过平台的改动', "The platform's change was seen"],
  'oe.a.order.platform_credit': ['平台退的钱', 'Refunded by the platform'],
  'oe.a.order.platform_rider': ['平台骑手有消息', "News of the platform's rider"],
  'oe.a.order.platform_rider_seen': ['看过平台骑手的消息', "The platform rider's news was seen"],
  'oe.a.order.platform_line_matched': ['对上平台商品', 'Platform item matched'],
  'oe.a.order.platform_commission': ['改平台抽成', 'Commission changed'],
  'oe.a.order.platform_fee': ['记平台其他扣费', 'Other platform charge added'],
  'oe.a.order.platform_fee_deleted': ['删平台其他扣费', 'Other platform charge removed'],
  'oe.a.order.platform_deduction': ['平台售后扣款', 'After-sales deduction by the platform'],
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
  'oe.a.table.opened': ['开台', 'Table opened'],
  'oe.a.table.updated': ['改人数或桌台备注', 'Guests or table notes changed'],
  'oe.a.table.batch_added': ['堂食点单', 'Round ordered'],
  'oe.a.table.item_voided': ['退货', 'Item taken off'],
  'oe.a.table.item_rushed': ['催单', 'Rushed'],
  'oe.a.table.closed': ['结账', 'Checked out'],
  'oe.a.table.released': ['退桌', 'Table released'],
  'oe.a.order.change_requested': ['顾客申请改资料', 'Change requested'],
  'oe.a.order.change_accepted': ['同意顾客的申请', 'Request accepted'],
  'oe.a.order.change_rejected': ['不同意顾客的申请', 'Request declined'],
  'oe.a.order.change_expired': ['申请作废', 'Request lapsed'],
  'oe.a.order.change_withdrawn': ['顾客撤回申请', 'Request withdrawn'],
  // the customer's request, on the desk (§7, mockup 06)
  'oe.rq.head': ['顾客申请改资料', 'The customer asks to change the details'],
  'oe.rq.head_addr': ['顾客申请改地址', 'The customer asks to change the address'],
  'oe.rq.left': ['还剩 {n} 分钟，过时自动作废', '{n} min left, then it lapses'],
  'oe.rq.tag': ['顾客申请改资料 · 还剩 {n} 分钟', 'Change requested · {n} min left'],
  'oe.rq.money': ['配送费 {fee_from} → {fee_to} · 应付 {from} → {to}', 'Delivery fee {fee_from} → {fee_to} · to pay {from} → {to}'],
  'oe.rq.accept': ['同意', 'Accept'],
  'oe.rq.reject': ['不同意', 'Decline'],
  'oe.rq.reject_title': ['为什么不同意（顾客会看到）', 'Why not (the customer sees it)'],
  'oe.rq.r.far': ['太远了', 'Too far'],
  'oe.rq.r.on_way': ['已经在路上了', 'Already on its way'],
  'oe.rq.r.other': ['其他', 'Other'],
  'oe.rq.note': ['同意后顾客收到“店里同意了”；不同意要选原因。骑手取走后申请自动作废。', 'Once accepted the customer is told; declining needs a reason. It lapses when the rider takes the order.'],
  'oe.rq.changed': ['订单金额变了（比如中间加了单）：同意后应付 {s}，顾客申请时是 {was}。看一眼没问题再点同意。', "The order's amount changed (an add-on, say): accepting makes it {s}; the customer saw {was}. Check, then accept again."],
  'oe.rq.yes': ['已同意，资料改好了', 'Accepted: the details changed'],
  'oe.rq.no': ['已告诉顾客不同意', 'Declined: the customer was told'],
  'oe.rq.decided': ['这个申请已经处理过或已失效', 'This request was already answered or has lapsed'],
  'oe.a.order.change_to': ['改找零给法', 'Change given another way'],
  'oe.a.delivery.unassigned': ['撤回派单', 'Rider taken off'],
  'oe.a.order.credit_used': ['用店铺余额付', 'Paid from store balance'],
  'oe.a.order.item_voided': ['退货', 'Item returned'],
  'oe.a.order.overpaid_refunded': ['多收的退回', 'Overpayment returned'],
  'oe.a.delivery.redeliver_asked': ['顾客要求重新配送', 'Customer asked for redelivery'],
  'oe.a.order.addon_requested': ['顾客申请加单', 'Add-on requested'],
  'oe.a.order.addon_rejected': ['不同意加单', 'Add-on declined'],
  'oe.a.order.addon_expired': ['加单申请过期', 'Add-on request lapsed'],
  'oe.a.order.addon_withdrawn': ['顾客撤回加单', 'Add-on withdrawn'],
  'oe.a.cash.change_fixed': ['更正找零', 'Change corrected'],
  'oe.a.order.change_disputed': ['顾客说没同意存余额', 'Customer did not agree to keep the change'],
  'oe.a.order.aftersale_resolved': ['售后已处理', 'After-sales settled'],
  'oe.a.order.aftersale_declined': ['售后不同意', 'After-sales declined'],
  'oe.a.other': ['其他操作', 'Other step'],
})

// the order's statuses that close a field are said for that field
export function whyText(o: Pick<Order, 'service_type' | 'kind'>, field: string, why: string): string {
  if (why === 'picked_up' && field === 'address_line' && o.service_type === 'delivery' && o.kind === 'parcel') return t('oe.why.rider_took')
  return t('oe.why.' + why)
}

// valueText is a field's value as the page shows it: a time in the store's
// time zone, "as soon as possible" for none, "(empty)" for an empty text.
export function valueText(field: string, v: string, tz?: string): string {
  if (field === 'scheduled_for') return v ? whenText(v, tz) : t('oe.asap')
  if (field === 'deliver_by') return v ? whenText(v, tz) : t('oe.empty')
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
