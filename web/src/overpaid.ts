// Money paid in advance beyond what the order came to (docs/PRICING_CHECK.md
// P6): items were taken off a staff order paid in advance, or the order was
// cancelled or rejected. The store gives it back the way the customer paid
// and records it here; the order page and the cash page show it until then.
import { ApiError } from './api'
import { payText } from './checkout'
import { extend, has, t } from './i18n'

extend({
  'op.owed': ['多收 {s}，要退给顾客', '{s} taken in too much: give it back to the customer'],
  'op.owed_cancelled': ['订单已取消，预付的 {s} 要全部退给顾客', 'The order was cancelled: give all {s} paid in advance back to the customer'],
  'op.owed_rejected': ['订单已拒单，预付的 {s} 要全部退给顾客', 'The order was rejected: give all {s} paid in advance back to the customer'],
  'op.detail': ['预付 {r} · 应付 {t} · 已退 {b}', 'Paid in advance {r} · comes to {t} · given back {b}'],
  'op.detail_closed': ['预付 {r} · 已退 {b}', 'Paid in advance {r} · given back {b}'],
  'op.wait': ['顾客取走或送达后，按原付款方式（{m}）退；之前还可能加单', 'Once the customer has the order, give it back the way they paid ({m}): items may still be added before that'],
  'op.how': ['按原付款方式（{m}）退给顾客后，点“已退给顾客”记一笔', 'Give it back the way the customer paid ({m}), then press “Given back” to record it'],
  'op.btn': ['已退给顾客', 'Given back'],
  'op.title': ['退多收的钱 · {no}', 'Give back what was overpaid · {no}'],
  'op.hint': ['钱在系统外按原付款方式（{m}）退给顾客，这里记一笔，进对账。', 'Give the money back outside the system, the way the customer paid ({m}); this records it for the reconciliation.'],
  'op.amount': ['退了多少', 'Amount given back'],
  'op.max': ['最多 {s}', 'At most {s}'],
  'op.note': ['备注（可不填）', 'Note (optional)'],
  'op.ok': ['记录已退 {s}', 'Record {s} given back'],
  'op.done': ['已记录退给顾客 {s}', 'Recorded {s} given back'],
  'op.row': ['已退多收 {s} · {m} · {at}', 'Gave back {s} overpaid · {m} · {at}'],
  'op.other': ['其他', 'Other'],
  'op.err.NOT_OVERPAID': ['这张单没有要退的多收的钱了', 'This order owes the customer nothing more'],
  'op.err.OVERPAID_NOT_YET': ['顾客取走或送达后才能记：之前还可能加单', 'Record it once the customer has the order: items may still be added before that'],
  'op.err.VALIDATION': ['金额要大于 0，且不超过还要退的', 'The amount must be more than 0 and at most what is owed'],
  'op.err.IDEMPOTENCY_CONFLICT': ['刚才那一笔已经记了，请看一下订单', 'That one was already recorded: check the order'],
  // the cash page and the reconciliation
  'op.cash_title': ['多收待退', 'Overpaid, to give back'],
  'op.cash_tip': ['预付的单退货后变小，或者取消、拒单，多收的钱要按原付款方式退给顾客。退了点“已退给顾客”。', 'A paid-in-advance order that got smaller, or was cancelled or rejected, took in too much: give it back the way the customer paid, then press “Given back”.'],
  'op.col.paid': ['预付', 'Paid in advance'],
  'op.col.total': ['应付', 'Comes to'],
  'op.col.owed': ['要退', 'To give back'],
  'op.col.method': ['原付款方式', 'Paid by'],
  'op.tag.cancelled': ['取消/拒单', 'Cancelled / rejected'],
  'op.tag.wait': ['等顾客取走或送达', 'Waiting for the customer to get it'],
  'op.rc.title': ['预付多收（不算营业额）', 'Paid in advance beyond the amount (not takings)'],
  'op.rc.in': ['多收', 'Taken in too much'],
  'op.rc.out': ['已退', 'Given back'],
  'op.rc.owed': ['还要退 {s}（{n} 单）', 'Still to give back {s} ({n} orders)'],
  'op.rc.cash': ['现金多收 − 现金已退', 'Cash taken in too much less cash given back'],
})

// methodText says how the money goes back: the way it came in.
export function methodText(payType: string, method: string): string {
  if (payType === 'other') return method && method !== 'other' ? method : t('op.other')
  return payText({ pay_type: payType, pay_method: method === payType ? '' : method }) || method
}

export function overpaidErr(e: unknown): string {
  if (e instanceof ApiError) {
    const k = 'op.err.' + e.code
    if (has(k)) return t(k)
    return e.message
  }
  return (e as Error)?.message ?? String(e)
}
