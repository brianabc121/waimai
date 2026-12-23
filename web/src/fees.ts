// The platform's fee on orders (平台服务费, docs/PLATFORM_FEE_DESIGN.md §4.6):
// what the store reads of its merchant's fee book. Every amount here is the
// server's (FW10): the pages show them and work nothing out.
import { extend, has, t } from './i18n'

export interface FeeBySource { source: string; orders: number; fee: number }
export interface FeeBook {
  currency: string; due: number; month_fee: number; month: FeeBySource[]
  // the payments sent in that the platform has not decided yet (not booked), and the last one it confirmed
  waiting: number; waiting_amount: number; last_paid?: number; last_paid_at?: string
}
export interface FeeRateNow {
  kind: 'goods' | 'service' | 'parcel'; source: string; rate_bp: number; cap: number; scope: 'default' | 'country' | 'merchant'
  ends_at?: string; next_bp?: number; next_from?: string
}
export interface FeeSummary {
  merchant_id: number; merchant_name: string; stores: number; currency: string; timezone: string; books: FeeBook[]; rates: FeeRateNow[]
}
export interface FeeLine {
  id: number; journal_id: number; kind: FeeLineKind; at: string; amount: number; due_after: number; currency: string
  merchant_id: number; merchant_name?: string; branch_id: number; branch_name: string; order_id: number; order_no: string; public_no: string
  order_kind: string; source: string; rate_bp: number; base: number; refund_id?: number; note?: string
}
// what moves a merchant's fee book: its orders' fees and what refunds give back, payments, and the platform's own changes
export const FEE_LINE_KINDS = ['fee_charge', 'fee_return', 'fee_pay', 'fee_pay_revoke', 'fee_offset', 'fee_waive', 'fee_adjust', 'fee_refund'] as const
export type FeeLineKind = typeof FEE_LINE_KINDS[number]
// a line of an order: the others have no order, source, rate or base
export const ofOrder = (l: FeeLine) => l.kind === 'fee_charge' || l.kind === 'fee_return'
export interface FeePayAccount {
  id: number; country: string; currency: string; title: string; holder: string; account_no: string; note: string; qr: boolean; active: boolean; sort: number
}
export interface FeePayment {
  id: number; merchant_id: number; merchant_name: string; branch_id: number; branch_name: string; currency: string; source: 'merchant' | 'platform'
  amount: number; account_id?: number; method: string; paid_at?: string; ref_tail: string; proof: boolean; note: string; due_then: number
  status: 'submitted' | 'confirmed' | 'rejected' | 'withdrawn' | 'revoked'; confirmed?: number; decided_at?: string; decide_note: string
  revoked_at?: string; revoke_note: string; by: string; decided_by?: string; created_at: string
}
export interface FeePaymentList { payments: FeePayment[]; more: boolean; waiting: number }
export interface FeeStatement {
  month: string; currency: string; opening: number; charged: number; sources: FeeBySource[]; returned: number; paid: number; offset: number
  waived: number; adjusted: number; closing: number; open: boolean
}
export interface FeeLineList { lines: FeeLine[]; more: boolean }
export interface OrderFee {
  source: string; rate_bp: number; cap: number; state: 'charged' | 'estimate' | 'none'; base: number; fee: number; charged: number
  returned: number; charged_at?: string; currency: string
}
export interface FeePeriod {
  from: string; to: string; currency: string; orders: number; charged: number; returns: number; returned: number; net: number
  due: number; stores: number
}

extend({
  'fw.nav': ['平台服务费', 'Platform service fee'],
  'fw.hint': ['顾客在商城下的单、用店铺链接下的单，订单完成后按费率记一笔平台服务费，先欠着，之后统一付给平台。这笔钱不从订单金额和营业额里扣；完成后退款，平台服务费按比例退回。',
    'Orders placed in the mall and through your store link owe the platform a service fee once they are completed. It is owed now and paid to the platform later; it is not taken off the order or your sales. A refund after completion gives the fee back in proportion.'],
  'fw.due': ['现在欠平台', 'Owed to the platform'], 'fw.prepaid': ['预存还有', 'Paid ahead'],
  'fw.due_sub': ['记的 − 退回的', 'Charged less given back'],
  'fw.chain': ['全商户 {n} 家门店合计', 'All {n} stores of the merchant together'],
  'fw.month': ['本月平台服务费', 'Platform service fee this month'],
  'fw.month_src': ['{s} {n} 笔 {v}', '{s}: {n}, {v}'],
  'fw.rates': ['现在的费率', 'Rates now'],
  'fw.rate_line': ['{s} {r}', '{s} {r}'],
  'fw.rate_cap': ['每单最多 {v}', 'at most {v} an order'],
  'fw.rate_own': ['平台给本商户单独定的', 'Set for this merchant by the platform'],
  'fw.rate_until': ['到 {d} 为止', 'until {d}'],
  'fw.rate_next': ['{d} 起 {s} 改为 {r}', 'From {d}: {s} {r}'],
  'fw.rate_none': ['现在不收平台服务费', 'No platform service fee is charged now'],
  'fw.src.mall': ['商城单', 'Mall orders'], 'fw.src.web': ['店铺链接单', 'Store-link orders'], 'fw.src.dine_in': ['堂食', 'Dine-in'],
  'fw.src.staff': ['店员下的单', 'Orders entered by staff'], 'fw.src.walk_in': ['直接到店的服务单', 'Walk-in service orders'],
  'fw.src.platform': ['外卖平台单', 'Delivery-app orders'],
  'fw.kind.goods': ['商品订单', 'Goods orders'], 'fw.kind.service': ['服务订单', 'Service orders'], 'fw.kind.parcel': ['集运单', 'Parcel orders'],
  'fw.lines': ['明细（本店）', 'Lines (this store)'],
  'fw.f.all': ['全部', 'All'], 'fw.f.fee_charge': ['记的', 'Charged'], 'fw.f.fee_return': ['退回的', 'Given back'],
  'fw.c.time': ['时间', 'Time'], 'fw.c.order': ['订单', 'Order'], 'fw.c.source': ['来源', 'Placed'], 'fw.c.base': ['计费金额', 'Charged on'],
  'fw.c.rate': ['费率', 'Rate'], 'fw.c.fee': ['平台服务费', 'Platform service fee'], 'fw.c.after': ['记完后欠', 'Owed after'],
  'fw.k.fee_return': ['退款退回', 'Given back on a refund'],
  'fw.base_left': ['退款后剩 {v}', '{v} left after the refund'],
  'fw.none': ['还没有平台服务费。商城单和店铺链接单完成后会出现在这里。', 'No platform service fee yet. Completed mall and store-link orders appear here.'],
  'fw.more': ['加载更多', 'Load more'],
  'fw.ask': ['哪一笔不对？联系平台', 'Something wrong? Ask the platform'],
  'fw.o.charged': ['平台服务费 {v} · {s} {r}', 'Platform service fee {v} · {s} {r}'],
  'fw.o.estimate': ['平台服务费预计 {v} · {s} {r}，订单完成后记', 'Platform service fee about {v} · {s} {r}, charged when the order is completed'],
  'fw.o.returned': ['已记 {c}，退款退回 {b}', 'Charged {c}, {b} given back on refunds'],
  'fw.o.none': ['平台服务费：这张单不收', 'Platform service fee: none on this order'],
  'fw.rc.title': ['平台服务费', 'Platform service fee'],
  'fw.rc.hint': ['这是要付给平台的，不从上面的营业额和钱箱里扣。', 'Owed to the platform; not taken off the sales or the drawer above.'],
  'fw.rc.charged': ['本期记的（{n} 单）', 'Charged in the period ({n} orders)'],
  'fw.rc.returned': ['退款退回的（{n} 笔）', 'Given back on refunds ({n})'],
  'fw.rc.net': ['本期合计', 'Net for the period'],
  'fw.rc.due': ['现在欠平台', 'Owed to the platform now'],
  'fw.rc.due_chain': ['现在欠平台（全商户 {n} 家门店）', 'Owed to the platform now (all {n} stores)'],
  'fw.rc.open': ['看明细', 'See the lines'],
  'fw.bl.col': ['平台服务费', 'Platform fee'],
  // ---- paying (the second batch, §4.7) ----
  'fw.pay': ['去付款', 'Pay'],
  'fw.pay_owner': ['只有店主能付款', 'Only the owner can pay'],
  'fw.waiting': ['有 {n} 笔付款（共 {v}）在等平台确认，确认到账后才从欠费里减掉。', '{n} payment(s) ({v} in all) wait for the platform to confirm; they come off what is owed once it does.'],
  'fw.last_paid': ['上次付款 {v}（{d}）', 'Last payment {v} ({d})'],
  'fw.tab.lines': ['明细', 'Lines'], 'fw.tab.statements': ['月账单', 'Statements'], 'fw.tab.payments': ['付款记录', 'Payments'],
  'fw.f.fee_pay': ['付款', 'Payments'],
  'fw.k.fee_pay': ['付款', 'Payment'], 'fw.k.fee_pay_revoke': ['付款被平台撤销', 'Payment taken back by the platform'],
  'fw.k.fee_offset': ['平台券月结款抵扣', 'Set against a coupon statement'], 'fw.k.fee_waive': ['平台减免', 'Taken off by the platform'],
  'fw.k.fee_adjust': ['平台更正', 'Corrected by the platform'], 'fw.k.fee_refund': ['预存退回', 'Paid-ahead money paid back'],
  'fw.p.title': ['付平台服务费', 'Pay the platform service fee'],
  'fw.p.step1': ['第 1 步：转账给平台', 'Step 1: transfer to the platform'],
  'fw.p.step2': ['第 2 步：转完以后填这几项', 'Step 2: after the transfer, fill this in'],
  'fw.p.no_account': ['平台还没有设置这个国家的收款方式，请联系平台。', 'The platform has not set a way to pay in your country yet: ask the platform.'],
  'fw.p.holder': ['户名', 'Account name'], 'fw.p.account_no': ['账号', 'Account number'],
  'fw.p.memo': ['转账备注请写：{m}', 'In the note of the transfer write: {m}'],
  'fw.p.owed': ['现在欠 {v}。可以多付，多的算预存，以后的平台服务费先从里面扣。', 'You owe {v} now. You may pay more: the rest is kept as paid ahead, and later fees come out of it first.'],
  'fw.p.amount': ['转了多少', 'Amount sent'], 'fw.p.time': ['转账时间', 'When it was sent'],
  'fw.p.ref': ['流水号后 4 位', 'Last 4 characters of the reference'],
  'fw.p.photo': ['转账截图', 'Screenshot of the transfer'], 'fw.p.photo_add': ['添加截图', 'Add the screenshot'],
  'fw.p.note': ['备注（可不填）', 'Note (optional)'],
  'fw.p.submit': ['提交，等平台确认', 'Send for the platform to confirm'],
  'fw.p.sent': ['已提交。平台确认到账后会从欠费里减掉，并在“平台消息”里通知你。', 'Sent. Once the platform confirms it arrived, it comes off what you owe and you are told in Platform messages.'],
  'fw.p.bad_amount': ['请填转了多少', 'Say how much was sent'], 'fw.p.bad_time': ['请填转账时间', 'Say when it was sent'],
  'fw.p.bad_ref': ['请填流水号的后 4 到 8 位（字母或数字）', 'Give the last 4 to 8 letters or digits of the reference'],
  'fw.p.bad_photo': ['请添加转账截图', 'Add the screenshot of the transfer'],
  'fw.py.none': ['还没有付款记录', 'No payments yet'],
  'fw.py.c.sent': ['提交时间', 'Sent in'], 'fw.py.c.amount': ['金额', 'Amount'], 'fw.py.c.way': ['付款方式', 'Paid by'], 'fw.py.c.status': ['状态', 'Status'],
  'fw.py.ref': ['流水号尾号 {s}', 'Reference ending {s}'],
  'fw.py.st.submitted': ['等平台确认', 'Waiting for the platform'], 'fw.py.st.confirmed': ['已确认', 'Confirmed'], 'fw.py.st.rejected': ['被退回', 'Sent back'],
  'fw.py.st.withdrawn': ['已撤回', 'Withdrawn'], 'fw.py.st.revoked': ['确认后被撤销', 'Confirmed, then taken back'],
  'fw.py.confirmed_as': ['平台确认到账 {v}', 'The platform confirmed {v}'],
  'fw.py.why': ['原因：{s}', 'Why: {s}'],
  'fw.py.by_platform': ['平台记的收款', 'A receipt written by the platform'],
  'fw.py.withdraw': ['撤回', 'Withdraw'], 'fw.py.withdraw_ask': ['撤回这笔付款？撤回后可以重新提交。', 'Withdraw this payment? You can send it in again.'],
  'fw.py.photo': ['看截图', 'See the screenshot'],
  'fw.st.hint': ['月账单只是对账用的，不是另一笔要付的钱。每月 1 号可以看上个月的。', 'Statements are for checking, not another amount to pay. Last month\'s is ready on the 1st.'],
  'fw.st.none': ['还没有月账单', 'No statements yet'],
  'fw.st.c.month': ['月份', 'Month'], 'fw.st.c.opening': ['月初欠', 'Owed at the start'], 'fw.st.c.charged': ['本月记的', 'Charged'],
  'fw.st.c.returned': ['退款退回', 'Given back'], 'fw.st.c.paid': ['付款', 'Paid'], 'fw.st.c.offset': ['平台券月结款抵扣', 'Set against coupon statements'],
  'fw.st.c.waived': ['平台减免', 'Taken off'], 'fw.st.c.adjusted': ['平台更正', 'Corrected'], 'fw.st.c.closing': ['月底欠', 'Owed at the end'],
  'fw.st.open': ['本月还没结束', 'Month not over yet'],
  'fw.e.FEE_PAY_ACCOUNT': ['这个收款方式平台已经停用了，请换一个。', 'The platform does not offer that way to pay any more: pick another.'],
  'fw.e.FEE_PAY_DECIDED': ['这笔付款平台已经处理了，请刷新看看。', 'The platform has already dealt with this payment: look again.'],
  'fw.bl.offset': ['其中 {v} 抵了平台服务费，实付 {p}', '{v} of it set against the platform service fee, {p} transferred'],
})

// rateText writes a rate in basis points as a percentage: 500 → 5%, 50 → 0.5%.
export function rateText(bp: number): string {
  return String(Math.round(bp) / 100) + '%'
}

export const feeSourceName = (s: string) => t('fw.src.' + s)

// signed writes an amount of the fee book with its sign: what is below 0
// took off what is owed (or is paid ahead).
export const signedMoney = (v: number, cur: string, money: (v: number, c?: string) => string) => (v < 0 ? '−' : '') + money(Math.abs(v), cur)

// feeError says a refusal of the paying routes in the reader's language
// where it has words of its own, and the server's message otherwise.
export function feeError(e: unknown): string {
  const code = (e as { code?: string })?.code
  return code && has('fw.e.' + code) ? t('fw.e.' + code) : (e as Error).message
}
