// A delivery that did not reach the customer (docs/DELIVERY_FAIL_DESIGN.md):
// the rider's wait at the door, why it failed, what the customer is told and
// can do, and what keeps the store from forgetting it. Texts start with sb.
// ("送不", SB in the money rules).
import { extend, t } from './i18n'
import type { DeliveryTask, Order } from './types'

extend({
  // why, the same five everywhere (§4.1)
  'sb.code.unreachable': ['联系不上顾客', "Couldn't reach the customer"],
  'sb.code.refused': ['顾客拒收', 'The customer refused it'],
  'sb.code.address': ['地址找不到', "Couldn't find the address"],
  'sb.code.vehicle': ['车坏了 / 出事故', 'Vehicle trouble / accident'],
  'sb.code.other': ['其他', 'Other'],
  // the rider (§4.1, mockup 01)
  'sb.r.why': ['什么原因？', 'What happened?'],
  'sb.r.start_wait': ['开始等候 {n} 分钟', 'Wait {n} min at the door'],
  'sb.r.start_hint': ['先在门口等 {n} 分钟，系统马上通知顾客。等满还联系不上，拍一张门口照片再报送失败。', 'Wait {n} minutes at the door; the customer is told at once. Still no answer by then: take a photo of the door and report it.'],
  'sb.r.waiting': ['在门口等候', 'Waiting at the door'],
  'sb.r.left': ['还要等 {time}', '{time} to go'],
  'sb.r.over': ['等满了，可以报送失败', 'The wait is over: you can report it'],
  'sb.r.told': ['已通知顾客：骑手在门口等 {n} 分钟', 'The customer was told you wait {n} minutes'],
  'sb.r.came': ['顾客来了就照常点“送达”', 'If the customer comes, confirm delivery as usual'],
  'sb.r.call': ['打电话', 'Call'],
  'sb.r.text': ['发消息', 'Message'],
  'sb.r.counts': ['打了 {c} 次电话 · 发了 {m} 条消息', '{c} calls · {m} messages'],
  'sb.r.photo': ['门口照片', 'Photo of the door'],
  'sb.r.photo_need': ['要拍一张门口照片', 'A photo of the door is needed'],
  'sb.r.photo_refused': ['拒收要拍一张照片（门口和商品）', 'A refusal needs a photo (the door and the order)'],
  'sb.r.photo_kept': ['照片存在手机上，有信号自动传', 'Kept on the phone; sent when there is signal'],
  'sb.r.note': ['写一句（选填）', 'Add a note (optional)'],
  'sb.r.note_other': ['写一句发生了什么', 'Say what happened'],
  'sb.r.report': ['报送失败', 'Report it failed'],
  'sb.r.not_over': ['还要等 {time} 才能报送失败', 'Wait {time} more before reporting it'],
  'sb.r.back': ['带回店里', 'Bring it back to the store'],
  'sb.r.back_hint': ['没送到：把商品带回店里交给店员，零钱回店一起交', 'Not delivered: bring the order back to the store, with its change'],
  // the customer (§4.2, mockup 02)
  'sb.c.waiting': ['骑手在门口等你', 'Your rider is waiting at the door'],
  'sb.c.wait_hint': ['骑手到了你填的地址，联系不上你，会等到 {time}（还有 {left}）', 'Your rider is at your address and cannot reach you. They wait until {time} ({left} left)'],
  'sb.c.wait_over': ['骑手到了你填的地址，联系不上你，请马上联系骑手', 'Your rider is at your address and cannot reach you. Please contact them now'],
  'sb.c.call_rider': ['打给骑手', 'Call the rider'],
  'sb.c.failed': ['没能送到', 'Not delivered'],
  'sb.c.why': ['原因：{why}。商品已带回门店，门店会联系你安排再送', 'Why: {why}. Your order is back at the store, which will contact you to send it again'],
  'sb.c.waited': ['骑手在门口等了 {n} 分钟', 'The rider waited {n} minutes at the door'],
  'sb.c.step': ['配送异常', 'Delivery problem'],
  'sb.c.again': ['我在了，请再送一次', "I'm here, please send it again"],
  'sb.c.asked': ['已告诉门店你在了 · {time}', 'The store knows you are in · {time}'],
  'sb.c.asked_already': ['刚告诉过门店，{n} 分钟后可以再点', 'The store was just told; tap again in {n} min'],
  'sb.c.change': ['改地址', 'Change address'],
  'sb.c.code.unreachable': ['联系不上你', "we couldn't reach you"],
  'sb.c.code.refused': ['订单被拒收', 'the order was refused'],
  'sb.c.code.address': ['找不到地址', "the address couldn't be found"],
  'sb.c.code.vehicle': ['骑手路上出了状况', 'the rider had a problem on the way'],
  'sb.c.code.other': ['其他原因', 'another reason'],
  // the store (§4.3, §4.6, mockups 03, 06)
  'sb.d.alarm': ['{n} 单送失败 {m} 分钟没处理：{nos}', '{n} failed {n, plural, one {delivery} other {deliveries}} unhandled for {m} min: {nos}'],
  'sb.d.go': ['去处理', 'Handle'],
  'sb.d.asked': ['顾客要再送 · {time}', 'Customer asks again · {time}'],
  'sb.d.change_asked': ['顾客申请改地址', 'Customer asks to change the address'],
  'sb.d.failed_for': ['送失败 {n} 分钟', 'Failed {n} min ago'],
  'sb.d.by': ['{name} 报的', 'Reported by {name}'],
  'sb.d.by_store': ['店员 {name} 替骑手报的', 'Reported by {name} for the rider'],
  'sb.d.waited': ['门口等了 {n} 分钟', 'Waited {n} min at the door'],
  'sb.d.contacts': ['打了 {c} 次电话 · 发了 {m} 条消息', '{c} calls · {m} messages'],
  'sb.d.photo': ['门口照片', 'Door photo'],
  'sb.d.photo_later': ['门口照片还在骑手手机上，有信号就传', "The door photo is still on the rider's phone; it comes with signal"],
  'sb.d.record': ['30 天 {n} 次送失败', '{n} failed in 30 days'],
  'sb.d.record_title': ['这位顾客 30 天里送失败（顾客原因）', "This customer's failed deliveries in 30 days (their side)"],
  'sb.d.record_hint': ['只是提醒，要不要先收款由你定', 'Only a hint: you decide whether to take payment first'],
  'sb.d.record_more': ['只列最近 {n} 张', 'The latest {n} are listed'],
  'sb.d.record_closed': ['已关闭', 'Closed'],
  'sb.d.record_open': ['还在处理', 'Being handled'],
  'sb.d.wait_set': ['门口等候 {n} 分钟', 'Wait at the door {n} min'],
  'sb.d.wait_q': ['联系不上顾客时，骑手在门口等几分钟才能报送失败（3 到 30）', 'When the customer cannot be reached, how many minutes the rider waits at the door before reporting it (3 to 30)'],
  'sb.d.wait_bad': ['请填 3 到 30', 'Enter 3 to 30'],
  'sb.d.remind_set': ['送失败 {n} 分钟没处理就提醒', 'Remind after {n} min unhandled'],
  'sb.d.remind_q': ['送失败多少分钟没处理就提醒（5 到 60）', 'Remind after how many minutes a failed delivery is unhandled (5 to 60)'],
  'sb.d.remind_bad': ['请填 5 到 60', 'Enter 5 to 60'],
  'sb.d.shift_failed': ['送失败没处理的单 {n}', 'Failed deliveries not handled: {n}'],
  'sb.d.shift_hint': ['下一班接着处理：重新配送或关闭', 'For the next shift: send again or close'],
  // closing it (§4.4, mockup 04, SB3–SB5)
  'sb.cl.title': ['关闭订单 {no}', 'Close order {no}'],
  'sb.cl.sub': ['送失败 · 应付 {total}', 'Failed delivery · Total {total}'],
  'sb.cl.why': ['原因', 'Why'],
  'sb.cl.code.unreachable': ['联系不上顾客', "Couldn't reach the customer"],
  'sb.cl.code.refused': ['顾客拒收', 'The customer refused it'],
  'sb.cl.code.address': ['地址错了', 'Wrong address'],
  'sb.cl.code.gone': ['顾客不要了', "The customer doesn't want it any more"],
  'sb.cl.code.vehicle': ['车坏了 / 出事故', 'Vehicle trouble / accident'],
  'sb.cl.code.late': ['送太晚', 'Too late'],
  'sb.cl.code.other': ['其他', 'Other'],
  'sb.cl.other_ph': ['写一句原因，顾客能看到', 'Say why; the customer sees it'],
  'sb.cl.fault': ['谁的原因', 'Whose side'],
  'sb.cl.f.customer': ['顾客原因', "Customer's side"],
  'sb.cl.f.store': ['店里原因', "Store's side"],
  'sb.cl.fault_hint': ['按原因先选好，可以改。店里原因一律全退', 'Picked from the reason; you can change it. On the store’s side everything paid goes back'],
  'sb.cl.fault_pick': ['选“其他”要选是谁的原因', 'For “Other”, choose whose side it was'],
  'sb.cl.money': ['钱', 'Money'],
  'sb.cl.paid': ['已收 {s}', 'Paid {s}'],
  'sb.cl.ahead': ['{how} 预付', '{how}, paid ahead'],
  'sb.cl.all_back': ['全退', 'Give all back'],
  'sb.cl.keep_fee': ['扣配送费 {s}', 'Keep the delivery fee {s}'],
  'sb.cl.keep_all': ['不退', 'Keep it all'],
  'sb.cl.kept': ['扣下', 'Keep'],
  'sb.cl.kept_hint': ['0 到 {s}，默认全退（扣 0）', '0 to {s}; by default all goes back (keep 0)'],
  'sb.cl.kept_bad': ['请填 0 到 {s}', 'Enter 0 to {s}'],
  'sb.cl.takings': ['算营业额', 'Counts as takings'],
  'sb.cl.give_back': ['要退给顾客', 'To pay back'],
  'sb.cl.give_how': ['按 {how} 退，退了在订单页点“已退给顾客”', 'Pay it back by {how}, then mark it paid back on the order'],
  'sb.cl.credit_back': ['{s} 马上退回店铺余额', '{s} goes back to the store balance at once'],
  'sb.cl.nothing_back': ['不用退', 'Nothing to pay back'],
  'sb.cl.store_all': ['店里原因：已收的全部退回', 'Store’s side: everything paid goes back'],
  'sb.cl.unpaid': ['顾客没付钱，不用退', "The customer hasn't paid; nothing to pay back"],
  // what came back (docs/FAIL_WASTE_STATS_DESIGN.md §3.1)
  'sb.cl.goods': ['带回的商品', 'What came back'],
  'sb.cl.goods_hint': ['默认全部报损；没开封、还能卖的改成放回库存', 'All written off by default; put back what is unopened and can still be sold'],
  'sb.cl.col.item': ['商品', 'Item'],
  'sb.cl.col.waste': ['报损', 'Waste'],
  'sb.cl.col.back': ['放回库存', 'Back to stock'],
  'sb.cl.col.cost': ['原料成本', 'Stock cost'],
  'sb.cl.no_stock': ['不管库存', 'No stock kept'],
  'sb.cl.less': ['{name} 少放回一份', 'Put back one fewer {name}'],
  'sb.cl.more': ['{name} 多放回一份', 'Put back one more {name}'],
  'sb.cl.extra': ['包装等 {s} 一起报损', 'Packaging and the like, {s}, written off with it'],
  'sb.cl.extra_any': ['包装等一起报损', 'Packaging and the like is written off with it'],
  'sb.cl.sum': ['报损 {n} 份', 'Writing off {n}'],
  'sb.cl.sum_cost': ['原料成本', 'stock cost'],
  'sb.cl.sum_back': ['放回 {n} 份', 'putting back {n}'],
  'sb.cl.all_put': ['全部放回库存，不写报损单', 'All of it goes back into stock; no waste record'],
  'sb.cl.photos': ['照片（选填，最多 3 张）', 'Photos (optional, up to 3)'],
  'sb.cl.doc_note': ['确认后写一张报损单（原因“送失败带回”，挂订单号 {no}），在“库存 → 报损”里能看到；放回的按卖出时的成本回到库存',
    'Closing writes a waste record (reason “Failed delivery, brought back”, order {no}), shown under Stock → Waste; what is put back returns to stock at the cost it went out at'],
  'sb.cl.after': ['券和活动名额退回顾客；订单变“已取消”，顾客会收到通知', 'Coupons and promotion uses go back; the order becomes Cancelled and the customer is told'],
  'sb.cl.final': ['关了就不能再送', 'Once closed it cannot be sent again'],
  'sb.cl.back': ['取消', 'Cancel'],
  'sb.cl.go': ['确认关闭', 'Close order'],
  'sb.cl.changed': ['已收的钱刚变了，请再看一下', 'What was paid just changed; please look again'],
  'sb.cl.err.KEPT_STORE_FAULT': ['店里原因不能扣钱', 'Nothing can be kept on the store’s side'],
  'sb.cl.err.KEPT_OVER': ['扣下的不能超过已收的', 'You cannot keep more than was paid'],
  // why it was closed, as the order shows it (close_reason fail_<code>)
  'r.fail_unreachable': ['联系不上顾客', "Couldn't reach the customer"],
  'r.fail_refused': ['顾客拒收', 'The customer refused it'],
  'r.fail_address': ['地址错了', 'Wrong address'],
  'r.fail_gone': ['顾客不要了', "The customer doesn't want it any more"],
  'r.fail_vehicle': ['车坏了 / 出事故', 'Vehicle trouble / accident'],
  'r.fail_late': ['送太晚', 'Too late'],
  // the customer's order once closed (§4.2)
  'sb.c.kept': ['门店扣下 {s}', 'The store kept {s}'],
  // the store's records
  'sb.d.record_kept': ['扣 {s}', 'kept {s}'],
  'sb.rc.kept': ['其中送失败扣下 {v}', 'Of which kept on failed deliveries: {v}'],
  // an outside courier that brought it back (§4.5, mockup 05)
  'sb.cl.courier': ['这单登记了 {s} 来取：关闭后登记跟着撤掉，记得到跑腿平台的 App 里取消', '{s} was called for this order: closing takes that off here; remember to cancel it in the courier’s app too'],
  'sb.cf.btn': ['送失败带回', 'Brought back'],
  'sb.cf.title': ['{s} 送失败带回', '{s} brought it back'],
  'sb.cf.rider': ['骑手 {s}', 'Rider {s}'],
  'sb.cf.money': ['跑腿先交的 {m} 退还给跑腿，订单变回未付。单子回中栏黄底，顾客收到“没能送到”。', 'The {m} the courier paid goes back to them and the order is unpaid again. It goes back to the middle in yellow, and the customer is told it could not be delivered.'],
  'sb.cf.no_money': ['单子回中栏黄底，顾客收到“没能送到”。', 'It goes back to the middle in yellow, and the customer is told it could not be delivered.'],
  'sb.cf.fee': ['跑腿费', 'Courier fee'],
  'sb.cf.fee_hint': ['没收就填 0', '0 if they charged nothing'],
  'sb.cf.unpaid': ['订单变回未付。', 'The order is unpaid again. '],
  'sb.cf.fee_cash': ['交出时店里付给跑腿 {s}（店付现金）：跑腿费默认照收；改小是跑腿退回一部分，改大是店里再付一部分。', 'The store paid the courier {s} in cash at the hand-over: it keeps its fee. Lower it and the courier gives back the difference; raise it and the store pays the difference now.'],
  'sb.cf.more': ['这次店里再付跑腿 {s}：从钱箱出，算今天的。', 'The store pays the courier {s} more now: out of the drawer, counted today.'],
  'sb.cf.kept': ['交出时跑腿少交的 {s} 算跑腿的，不退。', 'The {s} the courier kept at the hand-over stays theirs.'],
  'sb.cf.back': ['店里还给跑腿 {s}', 'The store gives the courier {s}'],
  'sb.cf.back_in': ['跑腿还给店里 {s}', 'The courier gives the store {s}'],
  'sb.cf.go': ['确认带回', 'Confirm'],
  'sb.cf.done': ['{no} 由 {s} 带回，已回到中栏', '{no} is back from {s}, in the middle column'],
  'sb.d.courier': ['{s} 跑腿带回', 'Brought back by {s}'],
  'sb.d.courier_by': ['{s} 跑腿带回 · 店员 {name} 记的', 'Brought back by {s} · noted by {name}'],
  'sb.d.courier_fee': ['跑腿费 {s}', 'Courier fee {s}'],
})

// FAIL_CODES are the reasons a delivery fails, in the order they are offered.
export const FAIL_CODES = ['unreachable', 'refused', 'address', 'vehicle', 'other'] as const
export type FailCode = typeof FAIL_CODES[number]

// A rider who cannot reach the customer must wait first; a refusal or no
// answer needs a photo of the door (Q1–Q3).
export const needsWait = (code: string) => code === 'unreachable'
export const needsPhoto = (code: string) => code === 'unreachable' || code === 'refused'

// codeText is why, as the store and the rider say it; the rider's own words
// stand where they are not one of the five (older orders, "other").
export const codeText = (code: string | undefined, words = '') =>
  code && (FAIL_CODES as readonly string[]).includes(code) ? (code === 'other' && words ? words : t('sb.code.' + code)) : words

// tripFailText is a rider trip's one line of why (the server's failWords:
// "unreachable", "refused: 不要了", or the words alone) put in words.
export function tripFailText(s: string | null | undefined): string {
  const m = /^(unreachable|refused|address|vehicle)(?:: ([\s\S]*))?$/.exec(s ?? '')
  if (!m) return s ?? ''
  return m[2] ? `${t('sb.code.' + m[1])}: ${m[2]}` : t('sb.code.' + m[1])
}

const at = (s: string | null | undefined) => s ? Date.parse(s) : NaN

// waitEnd is when the rider's wait at the door is over (ms), or null when
// they are not waiting.
export function waitEnd(d: DeliveryTask | null | undefined): number | null {
  const from = at(d?.wait_started_at)
  return Number.isNaN(from) ? null : from + (d!.wait_minutes || d!.wait_for || 10) * 60000
}

// clock is a few minutes and seconds left, 9:05.
export function clock(ms: number): string {
  const s = Math.max(0, Math.ceil(ms / 1000))
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
}

// photoTaken says the door photo of this trip is there: the one of an
// earlier trip of the same delivery does not count.
export function photoTaken(d: DeliveryTask | null | undefined): boolean {
  const p = at(d?.proof_at), from = at(d?.picked_up_at ?? d?.assigned_at)
  return !Number.isNaN(p) && (Number.isNaN(from) || p >= from - 1000)
}

// minutesSince is whole minutes since a time, 0 at least.
export const minutesSince = (s: string | null | undefined, now: number) => {
  const v = at(s)
  return Number.isNaN(v) ? 0 : Math.max(0, Math.floor((now - v) / 60000))
}

// waitedMinutes is how long the rider stood at the door before they reported it.
export function waitedMinutes(d: DeliveryTask | null | undefined): number {
  const from = at(d?.wait_started_at), to = at(d?.failed_at)
  return Number.isNaN(from) || Number.isNaN(to) ? 0 : Math.max(0, Math.round((to - from) / 60000))
}

// FailNow is the failure the store deals with now: the rider's, or the outside courier's that brought the order
// back (§4.5; courier is then its platform): why with the words, when, who said so, when the store is reminded.
export interface FailNow { code: string; reason: string; failed_at: string | null; remind_at: string | null; by: string; courier: string }
export function failNow(o: Order): FailNow | null {
  const d = o.delivery
  if (d?.status === 'failed') {
    return { code: d.fail_code ?? '', reason: d.fail_reason ?? '', failed_at: d.failed_at ?? null, remind_at: d.remind_at ?? null,
      by: d.failed_by ?? '', courier: '' }
  }
  const c = o.courier_fail
  return c ? { code: c.code, reason: c.reason ?? '', failed_at: c.failed_at, remind_at: c.remind_at ?? null, by: c.failed_by ?? '',
    courier: c.service ?? '' } : null
}

// overdue are the failed deliveries the store has let lie past its reminder
// (§4.3, Q6): nothing closes them by itself. One a new courier is coming for
// is being seen to (docs/COURIER_PICKUP_DESIGN.md, review 1184f67 B34…-12).
export const overdue = (orders: Order[], now: number) => orders.filter(o => {
  const r = at(failNow(o)?.remind_at)
  return o.fulfillment_status === 'delivery_failed' && o.display_status !== 'cancelled' && o.courier?.status !== 'booked' && !Number.isNaN(r) && r <= now
})
