// A rider whose vehicle broke down on the way, and another rider taking the
// bags over (docs/RIDER_SWAP_DESIGN.md): the rider's report, the store's red
// bar and its "换骑手" sheet, the new rider's takeover, what the customer is
// told. Nothing here works out money: the change that goes with a bag and
// the times are the server's. Texts start with jj. ("交接", JJ in the money
// rules).
import { extend, t } from './i18n'

// One breakdown (§7 rider_troubles). now_*: the rider's last position;
// carried: the orders still in their bags; swaps: each order's change of rider.
export interface RiderTrouble {
  id: number; branch_id: number; rider_id: number; rider_name: string; rider_phone: string
  kind: 'vehicle' | 'accident' | 'other'; note: string; food: 'ok' | 'damaged' | 'unknown'
  lat: number | null; lng: number | null; located_at: string | null; accuracy: number | null; place_note: string
  by_staff: boolean; reported_by: string; reported_at: string; timezone?: string
  status: 'open' | 'arranged' | 'done' | 'fixed'; arranged_at: string | null; ended_at: string | null; remind_at?: string
  now_lat: number | null; now_lng: number | null; now_at: string | null; battery: number | null
  carried: number[] | null; swaps: SwapLine[] | null; store_phone?: string
}
// One order's change of rider (§7 rider_swaps): meet on the road, or back to the store.
export interface SwapLine {
  id: number; trouble_id: number; branch_id: number; order_id: number; public_no: string
  tail?: string; no_head?: string; bags: number; address?: string; timezone?: string
  from_rider_id: number; from_name: string; from_phone?: string; to_rider_id: number; to_name: string; to_phone?: string
  mode: 'meet' | 'back' | 'remake'; status: 'going' | 'done' | 'cancelled' | 'missed'
  meet_lat: number | null; meet_lng: number | null; meet_note: string
  from_lat?: number | null; from_lng?: number | null; from_at?: string | null
  eta_meet: string | null; eta_drop: string | null; late_minutes: number
  // currency: the order's, the money float is in (review 21f1e0c F03-5)
  float_with: boolean; float: number; currency?: string; from_store: boolean; check_on: boolean; told_customer: boolean
  arranged_by?: string; arranged_at: string; taken_at: string | null; taken_m?: number; ended_at: string | null
  end_note?: string; lost_at?: string | null; kind: string
  // made again at the store (§4.9): what the rider does with the portion they carry, the waste it is on
  remake_old?: 'bring' | 'toss'; waste_no?: string
}
// 今天已送达 (§4.8, Q12): a day's deliveries, late or not, which changed rider
export interface DeliveredRow {
  order_id: number; public_no: string; day_seq?: number; rider: string; courier?: string
  accepted_at: string | null; left_at: string | null; done_at: string; promise: string
  minutes: number; late: number; swaps: ('meet' | 'back' | 'remake')[]; swap_from?: string
}
export interface DeliveredList {
  day: string; total: number; late: number; swapped: number; swapped_late: number; orders: DeliveredRow[]; timezone: string
}
export interface TroubleBrief { id: number; kind: string; status: string; reported_at?: string }

// What the "换骑手" sheet starts from (§4.3).
export interface SwapOrder {
  order_id: number; public_no: string; address: string; lat: number | null; lng: number | null
  due: number; change: number; promise: string; bags: number; going?: SwapLine
  // the store can make it again (goods, not a parcel; §4.9)
  remake: boolean
}
export interface SwapRider {
  rider_id: number; name: string; phone: string; where: 'in' | 'road'; next: boolean
  distance_m: number | null; meet_minutes: number | null; carrying: number
  own: { public_no: string; eta_drop: string | null }[] | null; own_late: number
  drops: Record<string, { at: string | null; late: number }> | null
}
export interface SwapOptions {
  trouble: RiderTrouble; store: [number, number] | null; meet: [number, number] | null
  orders: SwapOrder[] | null; waiting: { order_id: number; public_no: string; address: string }[] | null
  riders: SwapRider[] | null; now: string
}

// a breakdown not arranged yet, as the red bar names it (§4.2)
export interface TroubleItem { id: number; riderId: number; name: string; kind: string; at: string; n: number; place: string }

export const TROUBLE_KINDS = ['vehicle', 'accident', 'other'] as const
export const TROUBLE_FOODS = ['ok', 'damaged', 'unknown'] as const

// still the store's to deal with: told, or arranged and not all taken over
export const troubleOpen = (tr: Pick<RiderTrouble, 'status'> | null | undefined) => !!tr && (tr.status === 'open' || tr.status === 'arranged')
export const minsSince = (at: string | null | undefined, now: number) => at ? Math.max(0, Math.floor((now - new Date(at).getTime()) / 60000)) : 0
// minutes from now to a time, at least 0
export const minsTo = (at: string | null | undefined, now: number) => at ? Math.max(0, Math.ceil((new Date(at).getTime() - now) / 60000)) : 0
export const mapsTo = (lat: number, lng: number) => `https://www.google.com/maps/dir/?api=1&destination=${lat},${lng}`
export const mapsAt = (lat: number, lng: number) => `https://www.google.com/maps/search/?api=1&query=${lat},${lng}`
// the same words for a distance as the riders bar's
export { km } from './riderBar'

extend({
  // what happened (§4.1)
  'jj.kind.vehicle': ['车坏了', 'Vehicle broke down'],
  'jj.kind.accident': ['出事故', 'Accident'],
  'jj.kind.other': ['其他状况', 'Something else'],
  'jj.kind_hint.accident': ['人受伤也选这个', 'Also if anyone is hurt'],
  'jj.food.ok': ['商品没事', 'Orders fine'],
  'jj.food.damaged': ['洒了、坏了', 'Spilled or damaged'],
  'jj.food.unknown': ['不知道', 'Not sure'],
  // the rider who broke down (§4.1, §4.5, mockup 01)
  'jj.r.btn': ['车坏了 / 出事故', 'Vehicle trouble / accident'],
  'jj.r.hint': ['告诉店里，店里安排别的骑手来接手你手上的单。订单和钱都不变。', 'Tell the store; it sends another rider to take over your orders. Orders and money stay the same.'],
  'jj.r.what': ['什么情况？', 'What happened?'],
  'jj.r.food': ['商品怎么样？', 'How are the orders?'],
  'jj.r.where': ['在哪？', 'Where are you?'],
  'jj.r.located': ['定位 {n} 分钟前，误差 {m} 米', 'Located {n} min ago, within {m} m'],
  'jj.r.no_pos': ['定位不到，请写在哪', 'No location: say where you are'],
  'jj.r.place': ['加一句，比如“在 7-Eleven 门口”', 'Add a landmark, e.g. “at the 7-Eleven”'],
  'jj.r.note': ['写一句发生了什么', 'Say what happened'],
  'jj.r.send': ['告诉店里', 'Tell the store'],
  'jj.r.safe': ['先顾好自己，商品的事交给店里', 'Look after yourself first; the store takes care of the orders'],
  'jj.r.call_store': ['打给店里', 'Call the store'],
  'jj.r.told': ['已告诉店里 · {time}，等店里安排', 'The store knows · {time}; waiting for it to arrange'],
  'jj.r.coming': ['{name} 来接手，预计 {time} 到', '{name} is coming to take over, about {time}'],
  'jj.r.call': ['打给 {name}', 'Call {name}'],
  'jj.r.give': ['交接时把这些交给他', 'Hand these over'],
  'jj.r.bag': ['{no} · {b} 袋 · 小票后 3 位 {tail}', '{no} · {b} bags · ticket ends {tail}'],
  'jj.r.float': ['这单零钱 {s} 一起交', 'with its change {s}'],
  'jj.r.handed': ['已交给 {name} ✓', 'Handed to {name} ✓'],
  'jj.r.back': ['店里要你带回店里', 'The store asks you to bring it back'],
  'jj.r.go_on': ['修好了，我继续送', 'Fixed, I’ll carry on'],
  'jj.r.go_on_q': ['车修好了？还没接手的单留在你手上，来接手的骑手不用来了。', 'Fixed? Orders not taken over yet stay with you; the rider coming need not come.'],
  'jj.r.done': ['交接完成，修车或回店', 'All handed over. Get the vehicle fixed or go back to the store'],
  'jj.r.fixed': ['车修好了', 'Vehicle fixed'],
  'jj.r.fixed_hint': ['点了回到排队，排在最后；回到店里也会自动回到排队', 'Puts you back in the queue, last; coming back to the store does too'],
  'jj.r.off_queue': ['车坏了，暂时不排队', 'Out of the queue for now'],
  'jj.r.vehicle_hint': ['车坏了、出事故不用报送失败：告诉店里，店里安排别人来接手', 'No need to report it failed: tell the store and it sends someone to take over'],
  // the rider who takes over (§4.4, mockup 04)
  'jj.t.title': ['去接手 · {name} 的 {n} 单', 'Take over {name}’s {n} orders'],
  'jj.t.meet': ['交接点', 'Meeting point'],
  'jj.t.eta': ['预计 {time} 到交接点', 'Expected at the meeting point {time}'],
  'jj.t.where_now': ['{name} {n} 分钟前在这里', '{name} was here {n} min ago'],
  'jj.t.type': ['到了一袋一袋输小票后 3 位', 'Type the last 3 digits on each bag’s ticket'],
  'jj.t.got': ['已拿到', 'Got it'],
  'jj.t.float': ['收下这单零钱 {s}', 'I took its change {s}'],
  'jj.t.float_need': ['先勾上收下零钱', 'Tick that you took the change first'],
  'jj.t.missed': ['这袋没拿到', 'Didn’t get this bag'],
  'jj.t.missed_q': ['告诉店里这袋没拿到？这单留在 {name} 名下', 'Tell the store you didn’t get this bag? It stays with {name}'],
  'jj.t.lost': ['找不到 {name}', 'Can’t find {name}'],
  'jj.t.lost_sent': ['已告诉店里，店里会打给 {name}', 'The store knows and will call {name}'],
  'jj.t.taken': ['已接手 ✓', 'Taken over ✓'],
  'jj.t.all': ['接手完成，照常送', 'All taken over: deliver as usual'],
  'jj.t.off': ['店里撤回了，不用去了', 'Called off: no need to go'],
  'jj.t.missed_done': ['没拿到', 'Not taken'],
  'jj.t.gone': ['这单已经不用接手了', 'This one no longer needs taking over'],
  // the store (§4.2, §4.7, mockups 02, 06)
  'jj.d.alarm': ['{name} {kind} {m} 分钟，还没安排 · 手上 {n} 单', '{name}: {kind} {m} min ago, not arranged · {n} orders'],
  'jj.d.go': ['去安排', 'Arrange'],
  'jj.d.head': ['{kind} · {time} · {food}', '{kind} · {time} · {food}'],
  'jj.d.pos': ['定位 {n} 分钟前', 'located {n} min ago'],
  'jj.d.battery': ['电量 {n}%', 'battery {n}%'],
  'jj.d.see': ['看位置', 'Location'],
  'jj.d.swap': ['换骑手', 'Change rider'],
  'jj.d.fixed_q': ['{name} 的车修好了？还没接手的单留在他手上', '{name}’s vehicle is fixed? Orders not taken over stay with them'],
  'jj.d.report': ['车坏了 / 出事故', 'Vehicle trouble'],
  'jj.d.report_t': ['替 {name} 报车坏了 / 出事故', 'Report a breakdown for {name}'],
  'jj.d.report_where': ['在哪（骑手电话里说的）', 'Where (as the rider said on the phone)'],
  'jj.d.tag': ['车坏了', 'Breakdown'],
  'jj.d.wait_take': ['等 {name} 接手 · 预计 {time}', 'Waiting for {name} · about {time}'],
  'jj.d.late_take': ['比预计晚 {n} 分钟', '{n} min later than expected'],
  'jj.d.lost': ['{name} 找不到人', '{name} can’t find them'],
  'jj.d.taken_from': ['从 {name} 接手 {time}', 'Taken over from {name} {time}'],
  'jj.d.new_eta': ['新预计 {time}', 'Now expected {time}'],
  'jj.d.take': ['替他接手', 'Take over for them'],
  'jj.d.take_q': ['{no} 小票后 3 位（{name} 在电话里念）', 'Last 3 digits of {no}’s ticket (as {name} reads it out)'],
  'jj.d.cancel': ['撤回换人', 'Call it off'],
  'jj.d.cancel_q': ['撤回 {no} 的换人？{name} 不用去了，单子留在原骑手手上', 'Call off the change for {no}? {name} need not come; it stays with the first rider'],
  'jj.d.handing': ['交接中 · {name} 赶来', 'Handing over · {name} on the way'],
  'jj.d.handed': ['交接完成 · 不排队', 'Handed over · out of the queue'],
  'jj.d.remind_set': ['车坏了没安排 {n} 分钟再提醒', 'Remind about an unarranged breakdown after {n} min'],
  'jj.d.remind_q': ['车坏了多久没安排再提醒？（3–30 分钟）', 'Remind again after how many minutes? (3–30)'],
  'jj.d.remind_bad': ['请输 3–30 的整数', 'Enter a whole number from 3 to 30'],
  'jj.d.fixed_done': ['{name} 的车修好了，回到排队', '{name} is back in the queue'],
  'jj.d.taken_done': ['{no} 已换到 {name} 名下', '{no} is now with {name}'],
  'jj.d.reported': ['已记下 {name} 车坏了', 'Breakdown recorded for {name}'],
  'jj.q.trouble': ['车坏了', 'Vehicle trouble'],
  'jj.q.trouble_at': ['车坏了 · {store} 在处理', 'Vehicle trouble · {store} is on it'],
  'jj.d.w_trouble': ['{name} 车坏了还没修好，不在排队里', '{name} broke down and is not back in the queue yet'],
  // the "换骑手" sheet (§4.3, mockup 03)
  'jj.s.title': ['换骑手 · {name} 手上 {n} 单', 'Change rider · {name}’s {n} orders'],
  'jj.s.meet': ['交接点', 'Meeting point'],
  'jj.s.meet_at': ['{name} 最后定位 {n} 分钟前', '{name}’s last location, {n} min ago'],
  'jj.s.meet_none': ['没有定位：写清交接点', 'No location: say where to meet'],
  'jj.s.meet_note': ['交接点说明，比如“7-Eleven 门口”', 'Meeting point note, e.g. “at the 7-Eleven”'],
  'jj.s.mode.meet': ['路上交接', 'Hand over on the road'],
  'jj.s.mode.back': ['带回店里', 'Bring back to the store'],
  'jj.s.back_note': ['照送失败带回（店里原因），回中栏再重新配送', 'As a failed delivery brought back (the store’s side); send it again from the middle column'],
  'jj.s.who': ['谁来接', 'Who comes'],
  'jj.s.in': ['在店里 · 到交接点约 {n} 分钟', 'At the store · about {n} min to the meeting point'],
  'jj.s.road': ['在路上 · 手上 {c} 单 · 离交接点 {d} · 约 {n} 分钟', 'On the road · {c} orders · {d} from the meeting point · about {n} min'],
  'jj.s.next': ['下一位', 'Next'],
  'jj.s.own_late': ['他手上的单会晚约 {n} 分钟', 'Their own orders will be about {n} min later'],
  'jj.s.none': ['现在没有能来的骑手，只能带回店里', 'No rider can come now: bring them back to the store'],
  'jj.s.split': ['分开给', 'Split'],
  'jj.s.together': ['整趟给一个人', 'All to one rider'],
  'jj.s.drop': ['原承诺 {p} → 新预计 {e}', 'Promised {p} → now {e}'],
  'jj.s.late': ['晚 {n} 分钟', '{n} min late'],
  'jj.s.due': ['门口收 {s}', '{s} at the door'],
  'jj.s.paid': ['已付', 'Paid'],
  'jj.s.float_with': ['零钱 {s} 交接时一起交给 {name}', 'Its change {s} goes with the bag to {name}'],
  'jj.s.float_store': ['{name} 从店里出发，店里另备 {s}', '{name} sets off from the store with {s} of its own change'],
  'jj.s.float_none': ['{name} 手上没有这单的零钱，门口找零可能不够', '{name} has no change for it; may be short at the door'],
  'jj.s.waiting': ['{name} 还派着没取的单，一起改派给', '{name}’s orders not collected yet: give them to'],
  'jj.s.keep': ['先不改派', 'Leave them'],
  'jj.s.tell': ['告诉顾客', 'Tell the customers'],
  'jj.s.tell_line': ['顾客会收到：“{why}，门店已安排 {name} 去接手，预计 {time} 送到。”', 'Customers get: “{why}. The store has sent {name} to take over; it should arrive by {time}.”'],
  'jj.s.go': ['确认换骑手', 'Confirm'],
  'jj.s.going': ['已经在换人（{name}）', 'Already being handed to {name}'],
  'jj.s.done': ['已安排 {name} 去接手', '{name} is on the way to take over'],
  'jj.s.done_back': ['已让骑手带回店里', 'The rider brings them back to the store'],
  'jj.s.pick': ['选一位骑手', 'Pick a rider'],
  'jj.s.err.RIDER_TROUBLE': ['选的骑手自己车也坏了', 'That rider has broken down too'],
  'jj.s.err.RIDER_OFF': ['选的骑手已经下班', 'That rider is off duty'],
  'jj.s.err.RIDER_FAR': ['选的骑手离得太远了，换一位', 'That rider is too far now; pick another'],
  'jj.s.err.SWAP_OPEN': ['这单已经在换人了', 'This order is already being handed over'],
  'jj.s.err.NOT_ON_THE_ROAD': ['这单已经不在配送中', 'This order is no longer on the road'],
  'jj.s.err.TROUBLE_GONE': ['这次车坏了已经处理完了', 'This breakdown is already dealt with'],
  'jj.s.err.TROUBLE_ELSEWHERE': ['这位骑手已经在另一家店报了车坏了，由那家店安排', 'This rider has already reported a breakdown at another store, which is arranging it'],
  'jj.s.err.NOT_REMADE': ['这单不是店里做的商品，不能重做', 'Only goods the store makes can be made again'],
  // made again at the store (§4.9)
  'jj.s.mode.remake': ['店里重做', 'Make it again'],
  'jj.s.remake_note': ['回到后厨重做，做好照常派骑手；原来那份记报损（换骑手重做），订单金额不变', 'Back to the kitchen; sent out again when made. The first one is wasted (made again after a breakdown); the order’s amount stays the same'],
  'jj.s.old': ['{name} 手上那份：', '{name}’s portion:'],
  'jj.s.old.bring': ['带回店里', 'bring it back'],
  'jj.s.old.toss': ['就地扔掉', 'throw it away there'],
  'jj.s.tell_remake': ['重做的单顾客会收到：“{why}，门店正在重新做，预计 … 送到。”', 'For an order made again: “{why}. The store is making it again; it should arrive by …”'],
  'jj.s.done_remake': ['已退回后厨重做', 'Sent back to the kitchen to make again'],
  'jj.r.remake.bring': ['店里重做这单，你手上那份带回店里', 'The store makes it again: bring your portion back'],
  'jj.r.remake.toss': ['店里重做这单，你手上那份就地扔掉', 'The store makes it again: throw your portion away there'],
  'jj.k.remake': ['重做', 'Remake'],
  'jj.k.remake_hint': ['重做 · 原骑手车坏了', 'Remake · the rider broke down'],
  'jj.w.line': ['原骑手 {name}', 'Rider {name}'],
  'jj.w.old.bring': ['带回店里', 'brought back'],
  'jj.w.old.toss': ['就地扔掉', 'thrown away there'],
  'jj.l.waste': ['报损单 {no}', 'waste {no}'],
  // the day's deliveries done (§4.8, Q12)
  'jj.dl.open': ['今天已送达 {n}', 'Delivered today {n}'],
  'jj.dl.title': ['已送达', 'Delivered'],
  'jj.dl.sum': ['共 {n} 单 · 准时 {ok} · 晚了 {late}', '{n} orders · {ok} on time · {late} late'],
  'jj.dl.rate': ['准时率 {p}%', '{p}% on time'],
  'jj.dl.sum_swapped': ['换过骑手 {n} 单，其中晚了 {late} 单', '{n} changed rider on the way, {late} of them late'],
  'jj.dl.all': ['全部', 'All'],
  'jj.dl.late_only': ['只看晚了的', 'Late only'],
  'jj.dl.swapped_only': ['只看换过骑手', 'Changed rider only'],
  'jj.dl.c.no': ['单号', 'Order'],
  'jj.dl.c.rider': ['送的人', 'Delivered by'],
  'jj.dl.c.left': ['出发', 'Left'],
  'jj.dl.c.done': ['送达', 'Delivered'],
  'jj.dl.c.took': ['用时', 'Took'],
  'jj.dl.c.ontime': ['准时没有', 'On time?'],
  'jj.dl.swapped': ['换过骑手', 'Changed rider'],
  'jj.dl.mode.meet': ['路上从 {name} 接手', 'taken over from {name}'],
  'jj.dl.mode.back': ['{name} 带回店里', 'brought back by {name}'],
  'jj.dl.mode.remake': ['店里重做', 'made again'],
  'jj.dl.late': ['晚 {n} 分钟', '{n} min late'],
  'jj.dl.ontime': ['准时', 'On time'],
  'jj.dl.promise': ['承诺 {time}', 'promised {time}'],
  'jj.dl.none': ['这天没有这样的单', 'No such orders that day'],
  // the customer (§4.6, mockup 05)
  'jj.c.swapping': ['正在换骑手', 'Changing your rider'],
  'jj.c.kind.vehicle': ['你的骑手路上车坏了', 'Your rider’s vehicle broke down on the way'],
  'jj.c.kind.accident': ['骑手路上遇到意外', 'Your rider had an accident on the way'],
  'jj.c.kind.other': ['骑手路上遇到状况', 'Your rider ran into trouble on the way'],
  'jj.c.sent': ['门店已安排 {name} 去接手', 'The store has sent {name} to take over'],
  'jj.c.eta': ['预计 {time} 送到，比原来晚 {n} 分钟', 'Now expected {time}, {n} min later'],
  'jj.c.eta_ontime': ['预计 {time} 送到', 'Expected {time}'],
  'jj.c.taken': ['{name} 已拿到你的订单，正在送', '{name} has your order and is on the way'],
  'jj.c.remaking': ['门店正在重新做你的订单', 'The store is making your order again'],
  // the order log (§4.8)
  'jj.l.back': ['带回店里', 'Brought back to the store'],
  'jj.l.float_with': ['零钱跟袋子', 'change goes with the bag'],
  'jj.l.float_store': ['店里另备零钱', 'change given at the store'],
  'jj.l.told': ['已告诉顾客', 'customer told'],
  'jj.l.meters': ['离交接点 {n} 米', '{n} m from the meeting point'],
  'jj.l.why.fixed': ['车修好了', 'vehicle fixed'],
  'jj.l.why.bag': ['袋子没拿到', 'bag not taken'],
  'jj.l.why.nobody': ['找不到人', 'couldn’t find them'],
  'jj.l.why.desk': ['店里撤回', 'called off by the store'],
  'jj.l.why.left': ['这单不用换骑手了', 'no change of rider needed any more'],
})

export const kindText = (k: string) => t('jj.kind.' + (k || 'other'))
export const foodText = (f: string) => t('jj.food.' + (f || 'ok'))
