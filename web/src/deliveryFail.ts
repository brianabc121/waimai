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

// overdue are the failed deliveries the store has let lie past its reminder
// (§4.3, Q6): nothing closes them by itself.
export const overdue = (orders: Order[], now: number) => orders.filter(o =>
  o.fulfillment_status === 'delivery_failed' && o.display_status !== 'cancelled' && !Number.isNaN(at(o.delivery?.remind_at)) && at(o.delivery!.remind_at) <= now)
