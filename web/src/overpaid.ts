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
  // what an outside courier handed over as it left beyond what the order came to afterwards (PS12): it goes back to
  // the courier in cash once it delivered
  'op.c.owed': ['跑腿多交了 {s}，要退给跑腿', 'The courier handed over {s} too much: give it back to the courier'],
  'op.c.detail': ['{c} 出发时交了 {r} · 现在该交 {t} · 已退 {b}', '{c} handed over {r} as it left · needed now {t} · given back {b}'],
  'op.c.courier': ['跑腿', 'The courier'],
  'op.c.wait': ['跑腿送达后用现金退给跑腿；送达前地址和配送费还可能变', 'Give it back in cash once the courier delivered: the address and the fee may still change before that'],
  'op.c.how': ['用现金退给跑腿后，点“已退给跑腿”记一笔', 'Give it back to the courier in cash, then press “Given back to courier” to record it'],
  'op.c.btn': ['已退给跑腿', 'Given back to courier'],
  'op.c.title': ['退跑腿多交的钱 · {no}', 'Give back what the courier overpaid · {no}'],
  'op.c.hint': ['钱用现金从钱箱退给跑腿，这里记一笔，进对账。这是跑腿的钱，不用退给顾客。', 'Give the money back to the courier in cash from the drawer; this records it for the reconciliation. It is the courier’s money, not the customer’s.'],
  'op.c.done': ['已记录退给跑腿 {s}', 'Recorded {s} given back to the courier'],
  'op.c.row': ['已退跑腿 {s} · 现金 · {at}', 'Gave {s} back to the courier · cash · {at}'],
  'op.c.err.NOT_OVERPAID': ['这张单没有要退给跑腿的钱了', 'This order owes the courier nothing more'],
  'op.c.err.OVERPAID_NOT_YET': ['跑腿送达后才能记：送达前地址和配送费还可能变', 'Record it once the courier delivered: the address and the fee may still change before that'],
  'op.c.cash_title': ['跑腿多交待退', 'Couriers overpaid, to give back'],
  'op.c.cash_tip': ['外部跑腿出发时把门口要收的钱先交给店里；之后订单变少（路上改地址、配送费调低），多交的要用现金退给跑腿。退了点“已退给跑腿”。', 'An outside courier hands the store what is to collect at the door as it leaves. When the order comes to less afterwards (the address moved, a lower fee), give the difference back to the courier in cash, then press “Given back to courier”.'],
  'op.c.col.courier': ['跑腿', 'Courier'],
  'op.c.col.paid': ['跑腿交了', 'Handed over'],
  'op.c.col.total': ['该交', 'Needed'],
  'op.c.tag.wait': ['等跑腿送达', 'Waiting for the courier to deliver'],
  'op.c.rc.title': ['跑腿多交（不算营业额）', 'Handed over by couriers beyond the amount (not takings)'],
  'op.c.rc.in': ['跑腿多交', 'Handed over too much'],
  'op.c.rc.out': ['已退跑腿', 'Given back to couriers'],
  'op.c.rc.owed': ['还要退跑腿 {s}（{n} 单）', 'Still to give back to couriers {s} ({n} orders)'],
  'op.c.rc.cash': ['跑腿多交 − 已退跑腿', 'Handed over too much by couriers less given back'],
  'op.c.rc.fee_cash': ['跑腿费（店付现金）', 'Courier fees paid in cash'],
})

// methodText says how the money goes back: the way it came in.
export function methodText(payType: string, method: string): string {
  if (payType === 'other') return method && method !== 'other' ? method : t('op.other')
  return payText({ pay_type: payType, pay_method: method === payType ? '' : method }) || method
}

// overpaidErr says why the money back was not recorded; courier: it was the courier's (PS12).
export function overpaidErr(e: unknown, courier = false): string {
  if (e instanceof ApiError) {
    const c = 'op.c.err.' + e.code, k = 'op.err.' + e.code
    if (courier && has(c)) return t(c)
    if (has(k)) return t(k)
    return e.message
  }
  return (e as Error)?.message ?? String(e)
}
