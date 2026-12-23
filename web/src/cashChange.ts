// The discount at checkout after the rider set off, and what the rider
// collects at the door (docs/CASH_CHANGE_DESIGN.md §4, batch 1): the texts of
// the store's discount sheet, the rider's task and the change log.
import { extend, money, t } from './i18n'
import type { AdjustDoor, ChangeAmount } from './types'

extend({
  // the store's discount sheet (mockup 01)
  // rider is the name as the staff list shows it ("骑手 Juan")
  'lq.departed': ['{rider} 已出发 {min} 分钟，改了会马上推送给骑手', '{rider} set off {min} min ago: they are told at once'],
  'lq.departed_any': ['骑手已出发，改了会马上推送给骑手', 'The rider has set off: they are told at once'],
  'lq.collect': ['门口要收', 'To collect at the door'],
  'lq.more_change': ['门口要收变少了，骑手可能要多找 {s}', 'Less to collect: the rider may give {s} more change'],
  'lq.rider_cash': ['{rider} 手里现金 {s}（收了还没交回的）', '{rider} holds {s} in cash (taken, not handed in)'],
  'lq.rider_cash_any': ['骑手手里现金 {s}（收了还没交回的）', 'The rider holds {s} in cash (taken, not handed in)'],
  'lq.cash_hint': ['找不开就先打电话问顾客有没有零钱，或者让顾客门口扫码付', 'Short of change? Call the customer first, or have them pay online at the door'],
  'lq.credit_back': ['退回顾客的店铺余额 {s}', "{s} back to the customer's store balance"],
  'lq.overpaid': ['已付的多了 {s}：送达后按原方式退给顾客，骑手门口不退', 'Paid {s} too much: give it back the way it was paid once delivered, not at the door'],
  'lq.courier_over': ['跑腿出发时多交了 {s}：送达后用现金退给跑腿', 'The courier handed over {s} too much as it left: give it back to the courier in cash once delivered'],
  'lq.only_down': ['骑手已出发或已付款，金额只能改低', 'The rider set off or it is paid: the amount can only go down'],
  'lq.tell': ['保存后推送给骑手“金额已改”，骑手要点“知道了”；顾客收到新的应付', 'Once saved the rider gets “Amount changed” and taps “Got it”; the customer is told the new amount'],
  'lq.err.REASON_REQUIRED': ['骑手已出发，请选一个原因', 'The rider has set off: pick a reason'],
  'lq.err.COLLECTED': ['骑手已经在门口收过钱，不能再改', 'The rider already took the money at the door: too late'],
  // on the order page and in the change log
  'lq.tag': ['金额已改', 'Amount changed'],
  'lq.l.total': ['应付 {from} → {to}', 'To pay {from} → {to}'],
  'lq.l.collect': ['门口要收 {from} → {to}', 'To collect at the door {from} → {to}'],
  'lq.l.why': ['原因：{s}', 'Why: {s}'],
  'oe.a.order.amount_changed': ['骑手出发后改价', 'Amount changed on the way'],
  'oe.r.discount': ['结账优惠', 'Checkout discount'],
  // the rider's task (mockups 02, 03)
  'lq.rd.amount': ['门口要收 {from} → {to}，按新金额收', 'To collect {from} → {to}: collect the new amount'],
  'lq.rd.why': ['原因：{s}', 'Why: {s}'],
  'lq.rd.just': ['金额刚改了：{from} → {to}，按新金额收', 'The amount just changed: {from} → {to}. Collect the new amount'],
  'lq.rd.update': ['请更新骑手 App', 'Please update the rider app'],
})

// departedText is the sheet's yellow bar: who carries it and since when.
export function departedText(d: AdjustDoor, now = Date.now()): string {
  if (!d.rider || !d.set_off_at) return t('lq.departed_any')
  return t('lq.departed', { rider: d.rider, min: Math.max(1, Math.round((now - Date.parse(d.set_off_at)) / 60000)) })
}

// amountLine is "门口要收 ₱399 → ₱364" for a change on the way.
export const amountLine = (a: ChangeAmount, currency: string, key = 'lq.l.collect') =>
  t(key, { from: money(a.collect_from, currency), to: money(a.collect_to, currency) })
