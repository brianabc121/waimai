// The customer changes their own order (docs/ORDER_EDIT_DESIGN.md §7,
// mockup 05): the texts of the order page's entry, the sheet and the
// request card, and when the page offers what.
import { extend, t } from './i18n'
import type { ChangeRequest, Order } from './types'

// how many of their own changes an order takes (Q11)
export const SELF_EDITS = 2

extend({
  'oe.c.btn': ['改地址或电话', 'Change address or phone'],
  'oe.c.btn_pickup': ['改取餐人或电话', 'Change name or phone'],
  'oe.c.btn_point': ['换自提点或改电话', 'Change pickup point or phone'],
  'oe.c.left_n': ['还能自己改 {n} 次', '{n} change(s) left'],
  'oe.c.title': ['改地址和电话', 'Change address and phone'],
  'oe.c.title_pickup': ['改取餐人和电话', 'Change name and phone'],
  'oe.c.title_point': ['换自提点和改电话', 'Change pickup point and phone'],
  'oe.c.point': ['到哪个自提点取', 'Pick up at'],
  'oe.c.home': ['上门地址', 'Visit address'],
  'oe.c.direct': ['商家还没接单，改了马上生效。每单能自己改 {max} 次，还剩 {n} 次。', 'The store has not accepted the order yet: a change counts at once. You can change an order {max} times yourself; {n} left.'],
  'oe.c.direct_now': ['改了马上生效。每单能自己改 {max} 次，还剩 {n} 次。', 'A change counts at once. You can change an order {max} times yourself; {n} left.'],
  'oe.c.request': ['商家已接单，改了要等商家同意（{m} 分钟内）。每单能自己改 {max} 次，还剩 {n} 次。', 'The store has your order: it agrees first (within {m} min). You can change an order {max} times yourself; {n} left.'],
  'oe.c.name': ['收货人', 'Recipient'],
  'oe.c.name_pickup': ['取餐人', 'Who picks up'],
  'oe.c.name_point': ['取件人', 'Who collects it'],
  'oe.c.name_home': ['联系人', 'Contact'],
  'oe.c.phone': ['电话', 'Phone'],
  'oe.c.where': ['送到哪里', 'Deliver to'],
  'oe.c.where_hint': ['从地址簿选，或在地图上点', 'Pick from your addresses, or on the map'],
  'oe.c.swap': ['换一个', 'Change'],
  'oe.c.unit': ['门牌', 'Unit'],
  'oe.c.way': ['怎么走', 'Directions'],
  'oe.c.note': ['订单备注', 'Order note'],
  'oe.c.note_ph': ['比如：不要葱', 'E.g. no spring onions'],
  'oe.c.time': ['送达时间', 'Delivery time'],
  'oe.c.time_pickup': ['取餐时间', 'Pickup time'],
  'oe.c.asap': ['尽快', 'As soon as possible'],
  'oe.c.was': ['原来 {s}', 'was {s}'],
  'oe.c.fee_same': ['配送费 {fee} 不变', 'Delivery fee {fee}, unchanged'],
  'oe.c.fee_same_home': ['上门费 {fee} 不变', 'Home visit fee {fee}, unchanged'],
  'oe.c.total': ['应付 {s}', 'To pay {s}'],
  'oe.c.farther': ['远了一点', 'A little farther'],
  'oe.c.nearer': ['近了一点', 'A little nearer'],
  'oe.c.fee_move': ['配送费 {from} → {to}，应付 {t0} → {t1}', 'Delivery fee {from} → {to}; to pay {t0} → {t1}'],
  'oe.c.fee_move_home': ['上门费 {from} → {to}，应付 {t0} → {t1}', 'Home visit fee {from} → {to}; to pay {t0} → {t1}'],
  'oe.c.credit_back': ['{s} 退回你的店铺余额', '{s} goes back to your store balance'],
  'oe.c.save': ['保存', 'Save'],
  'oe.c.send': ['发给商家确认', 'Send to the store'],
  'oe.c.saved': ['已改好', 'Changed'],
  'oe.c.sent': ['已发给商家，等商家确认', 'Sent: waiting for the store'],
  'oe.c.nothing': ['还没改什么', 'Nothing changed yet'],
  'oe.c.e.min': ['新地址起送 {min}，商品还差 {short}。要改请联系商家。', 'The new address needs at least {min} of goods ({short} short). Contact the store to change it.'],
  'oe.c.e.out': ['这个地址不在商家的配送范围内', 'The store does not deliver to this address'],
  'oe.c.e.changed': ['订单金额刚刚变了，请看一眼新的金额再保存', "The order's amount just changed: check it and save again"],
  'oe.c.e.login': ['请用下单的手机号登录后再改', 'Log in with the number you ordered with to change it'],
  'oe.c.e.not_yours': ['这单不是用你现在登录的号码下的', 'This order was not placed with the number you are logged in with'],
  'oe.c.e.phone': ['请填一个能打通的电话', 'Enter a phone number that can be called'],
  // why it cannot be changed now
  'oe.c.why.on_the_way': ['骑手已出发，位置请在骑手会话里告诉骑手', 'The rider has set off: tell the rider in the chat'],
  'oe.c.why.failed': ['这单没送到，商家会联系你', 'The delivery failed: the store will contact you'],
  'oe.c.why.pending': ['有一个申请正在等商家确认', 'A request is waiting for the store'],
  'oe.c.why.limit': ['这单已经自己改过 {max} 次，还要改请联系商家', 'You have changed this order {max} times: contact the store for more'],
  'oe.c.why.accepted': ['商家已接单，备注和时间请联系商家改', 'The store has your order: ask the store to change the note or time'],
  'oe.c.why.no_map': ['地址请联系商家改', 'Ask the store to change the address'],
  'oe.c.why.other': ['现在不能改了', 'This cannot change now'],
  'oe.c.why.too_late': ['离上门时间太近了，要改地址请联系商家', 'Too close to the visit: contact the store to change the address'],
  'oe.c.why.sent_out': ['包裹已经派送出门，地址不能改了', 'The parcel is out for delivery: the address cannot change'],
  'oe.c.why.at_point': ['包裹已经到自提点了，不能换了', 'The parcel is at the pickup point: it cannot move'],
  // the request on the order page
  'oe.c.rq.head': ['改资料申请 · 等商家确认', 'Change request · waiting for the store'],
  'oe.c.rq.head_addr': ['改地址申请 · 等商家确认', 'Address change · waiting for the store'],
  'oe.c.rq.left': ['还剩 {n} 分钟', '{n} min left'],
  'oe.c.rq.note': ['商家同意了才算数，同意后会通知你。骑手取走后申请自动作废，到时请在骑手会话里说。', 'It counts once the store agrees; you will be told. It lapses when the rider takes the order: tell the rider in the chat then.'],
  'oe.c.rq.withdraw': ['撤回', 'Withdraw'],
  'oe.c.rq.rejected': ['改资料申请 · 商家没有同意（{r}）', 'Change request · the store declined ({r})'],
  'oe.c.rq.expired': ['改资料申请已失效（{r}）', 'Change request lapsed ({r})'],
  'oe.c.r.far': ['太远了', 'Too far'],
  'oe.c.r.on_way': ['已经在路上了', 'Already on its way'],
  'oe.c.r.timeout': ['商家没有及时确认', "The store didn't answer in time"],
  'oe.c.r.picked_up': ['骑手已取餐', 'The rider has your order'],
  'oe.c.r.closed': ['订单已结束', 'The order is over'],
  'oe.c.contact_store': ['联系商家', 'Contact the store'],
  'oe.c.contact_rider': ['联系骑手', 'Message the rider'],
})

// the order's states in which the customer may still change it themselves
const OPEN = ['pending_acceptance', 'scheduled', 'preparing', 'awaiting_rider', 'ready_for_pickup']
// selfEditState is what the order page offers: the entry, the rider to tell,
// the store to contact (no changes left), or nothing.
// A parcel changes until its boxes go out or reach the point (GZ11); a
// home visit until someone sets off (GZ12; the server also keeps the store's
// time before the visit).
const PARCEL_OPEN = ['parcel_requested', 'parcel_quoted', 'parcel_checking', 'parcel_expired', 'parcel_ready', 'parcel_transit', 'parcel_arrived']
export function selfEditState(o: Order): 'open' | 'rider' | 'limit' | '' {
  if (o.service_type === 'dine_in' || o.order_type === 'platform') return ''
  const left = () => (o.customer_edits ?? 0) >= SELF_EDITS ? 'limit' : 'open'
  if (o.kind === 'parcel') {
    if (o.parcel?.kind !== 'ship') return ''
    if (o.delivery && o.display_status === 'parcel_delivering') return 'rider'
    return PARCEL_OPEN.includes(o.display_status) ? left() : ''
  }
  if (o.kind === 'service') {
    const s = o.service
    if (o.service_type !== 'home' || !s || !['pending', 'booked'].includes(s.status) || (s.trips ?? []).some(x => x.departed_at)) return ''
    return left()
  }
  if (o.kind !== 'goods') return ''
  if (o.delivery && ['out_for_delivery', 'rider_arrived'].includes(o.display_status)) return 'rider'
  if (!OPEN.includes(o.display_status) || o.change_request?.status === 'pending') return ''
  return left()
}

// why a request ended or was turned down, as the customer reads it
export function endText(r: ChangeRequest): string {
  const why = r.status === 'rejected' ? r.reject_reason : r.end_reason
  if (why === 'other') return r.reject_note ?? ''
  return why ? t('oe.c.r.' + why) : ''
}

// fieldWhy says why the customer cannot change a field now
export function fieldWhy(why: string): string {
  const k = 'oe.c.why.' + why
  return t(k, { max: SELF_EDITS }) === k ? t('oe.c.why.other') : t(k, { max: SELF_EDITS })
}
