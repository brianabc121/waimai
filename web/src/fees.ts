// The platform's fee on orders (平台服务费, docs/PLATFORM_FEE_DESIGN.md §4.6):
// what the store reads of its merchant's fee book. Every amount here is the
// server's (FW10): the pages show them and work nothing out.
import { extend, has, t } from './i18n'

export interface FeeBySource { source: string; orders: number; fee: number }
export interface FeeBook {
  currency: string; due: number; month_fee: number; month: FeeBySource[]
  // the payments sent in that the platform has not decided yet (not booked), and the last one it confirmed
  waiting: number; waiting_amount: number; last_paid?: number; last_paid_at?: string
  // the limit (none set: no limit), whose it is, the two reminders in percent and which was reached, how long the
  // oldest unpaid fee may stand, and whether this book stopped the merchant (the third batch, §4.4, §4.8)
  limit?: number; own?: boolean; own_until?: string; own_note?: string; warn1?: number; warn2?: number; level: number
  overdue_days?: number; small?: number; oldest_at?: string; locked: boolean; lock_why?: string; locked_at?: string; grace_until?: string
}
// what happened to a merchant for what it owes: the reminders, stopped, working again, let through
export interface FeeEvent {
  id: number; currency?: string; kind: 'warn1' | 'warn2' | 'late1' | 'late2' | 'locked' | 'unlocked' | 'pass' | 'pass_off' | 'pass_end' | 'limit_down'
  why?: string; due: number; limit: number; until?: string; note?: string; by?: string; at: string
}
export interface FeeRateNow {
  kind: 'goods' | 'service' | 'parcel'; source: string; rate_bp: number; cap: number; scope: 'default' | 'country' | 'merchant'
  ends_at?: string; next_bp?: number; next_cap?: number; next_from?: string
}
export interface FeeSummary {
  merchant_id: number; merchant_name: string; stores: number; currency: string; timezone: string; books: FeeBook[]; rates: FeeRateNow[]
  // stopped: a book stopped the merchant; locked: it can only look now (stopped, unless the platform lets it through until pass_until)
  stopped: boolean; locked: boolean; pass_until?: string; pass_note?: string; pass_by?: string; events: FeeEvent[]
}
export interface FeeLine {
  id: number; journal_id: number; kind: FeeLineKind; at: string; amount: number; due_after: number; currency: string
  merchant_id: number; merchant_name?: string; branch_id: number; branch_name: string; order_id: number; order_no: string; public_no: string
  order_kind: string; source: string; rate_bp: number; base: number; refund_id?: number; note?: string
}
// what moves a merchant's fee book: its orders' fees and what refunds give back, payments, and the platform's own changes
export const FEE_LINE_KINDS = ['fee_charge', 'fee_return', 'fee_pay', 'fee_pay_revoke', 'fee_offset', 'fee_offset_revoke', 'fee_waive', 'fee_adjust', 'fee_refund'] as const
export type FeeLineKind = typeof FEE_LINE_KINDS[number]
// a line of an order (its fee, what a refund gave back, what the platform corrected on it): the others have no order, source, rate or base
export const ofOrder = (l: FeeLine) => l.kind === 'fee_charge' || l.kind === 'fee_return' || (l.kind === 'fee_adjust' && !!l.public_no)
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
  returned: number; adjusted: number; charged_at?: string; currency: string
}
export interface FeePeriod {
  from: string; to: string; currency: string; orders: number; charged: number; returns: number; returned: number; adjusts: number; adjusted: number; net: number
  due: number; stores: number
}

extend({
  'fw.nav': ['平台服务费', 'Platform service fee'],
  'fw.hint': ['顾客在商城下的单、用店铺链接下的单，订单完成后按费率记一笔平台服务费，先欠着，之后统一付给平台。这笔钱不从订单金额和营业额里扣；完成后退款，平台服务费按比例退回。',
    'Orders placed in the mall and through your store link owe the platform a service fee once they are completed. It is owed now and paid to the platform later; it is not taken off the order or your sales. A refund after completion gives the fee back in proportion.'],
  'fw.due': ['现在欠平台', 'Owed to the platform'], 'fw.prepaid': ['预存还有', 'Paid ahead'],
  'fw.due_sub': ['记的 − 退回的', 'Charged less given back'],
  'fw.chain': ['全商户 {n} 家门店合计', 'All {n} stores of the merchant together'],
  'fw.cur.hint': ['每种货币是单独的一本账，要分开付。', 'Each currency is a book of its own, paid on its own.'],
  'fw.month': ['本月平台服务费', 'Platform service fee this month'],
  'fw.month_src': ['{s} {n} 笔 {v}', '{s}: {n}, {v}'],
  'fw.rates': ['现在的费率', 'Rates now'],
  'fw.rate_line': ['{s} {r}', '{s} {r}'],
  'fw.rate_cap': ['每单最多 {v}', 'at most {v} an order'],
  'fw.rate_uncap': ['每单不再封顶', 'no longer a most an order'],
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
  'fw.o.adjusted_less': ['平台更正少收 {v}', 'Corrected by the platform: {v} less'],
  'fw.o.adjusted_more': ['平台更正多收 {v}', 'Corrected by the platform: {v} more'],
  'fw.o.none': ['平台服务费：这张单不收', 'Platform service fee: none on this order'],
  'fw.rc.title': ['平台服务费', 'Platform service fee'],
  'fw.rc.hint': ['这是要付给平台的，不从上面的营业额和钱箱里扣。', 'Owed to the platform; not taken off the sales or the drawer above.'],
  'fw.rc.charged': ['本期记的（{n} 单）', 'Charged in the period ({n} orders)'],
  'fw.rc.returned': ['退款退回的（{n} 笔）', 'Given back on refunds ({n})'],
  'fw.rc.adjusted': ['平台更正的（{n} 笔）', 'Corrected by the platform ({n})'],
  'fw.rc.net': ['本期合计', 'Net for the period'],
  'fw.rc.due': ['现在欠平台', 'Owed to the platform now'],
  'fw.rc.due_chain': ['现在欠平台（全商户 {n} 家门店）', 'Owed to the platform now (all {n} stores)'],
  'fw.rc.open': ['看明细', 'See the lines'],
  'fw.bl.col': ['平台服务费', 'Platform fee'],
  // ---- paying (the second batch, §4.7) ----
  'fw.pay': ['去付款', 'Pay'],
  'fw.pay_owner': ['只有店主能付款', 'Only the owner can pay'],
  // the head office's page, the files, and what the store's link page says (§13.4)
  'fw.pay_boss': ['只有总部老板能付款', 'Only the head office boss can pay'],
  'fw.export': ['导出 Excel', 'Export Excel'],
  'fw.c.store': ['门店', 'Store'], 'fw.f.stores': ['全部门店', 'All stores'],
  'fw.hq.hint': ['这是整个商户的账：每家门店的商城单、店铺链接单都记在这里，上限也是整个商户一个。只有总部老板能付款。',
    'This is the whole merchant\'s book: the mall and store-link orders of every store are booked here, under one limit. Only the head office boss can pay.'],
  'fw.hq.note': ['服务费是整个商户（{n} 家门店）一本账，由总部结算。下面的明细只有本店订单的服务费；全部门店的在总部后台“财务 › 平台服务费”。',
    'Fees are one book for the whole merchant ({n} stores), settled by the head office. The lines below are the fees of this store\'s orders; every store\'s are under Finance › Platform service fee at the head office.'],
  'fw.hq.open': ['去总部后台', 'Open the head office'],
  'fw.sl.fee': ['顾客用这个链接下的单，平台服务费按 {web} 收；从商城进来下的单按 {mall} 收。把链接和二维码发给老顾客，服务费更低。',
    'Orders placed through this link are charged a platform service fee of {web}; orders placed from the mall, {mall}. Hand the link and QR code to your regulars for the lower fee.'],
  'fw.sl.fee_plain': ['平台服务费：用这个链接下的单 {web}，从商城进来下的单 {mall}。', 'Platform service fee: {web} on orders placed through this link, {mall} on orders placed from the mall.'],
  'fw.waiting': ['有 {n} 笔付款（共 {v}）在等平台确认，确认到账后才从欠费里减掉。', '{n} payment(s) ({v} in all) wait for the platform to confirm; they come off what is owed once it does.'],
  'fw.last_paid': ['上次付款 {v}（{d}）', 'Last payment {v} ({d})'],
  'fw.tab.lines': ['明细', 'Lines'], 'fw.tab.statements': ['月账单', 'Statements'], 'fw.tab.payments': ['付款记录', 'Payments'],
  'fw.f.fee_pay': ['付款', 'Payments'],
  'fw.k.fee_pay': ['付款', 'Payment'], 'fw.k.fee_pay_revoke': ['付款被平台撤销', 'Payment taken back by the platform'],
  'fw.k.fee_offset': ['商家余额充值', 'Paid in from your balance'], 'fw.k.fee_offset_revoke': ['商家余额充值被平台撤销', 'Payment from your balance taken back by the platform'],
  'fw.k.fee_waive': ['平台减免', 'Taken off by the platform'],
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
  'fw.p.unread': ['这张图片打不开，请换一张 JPG 或 PNG', 'This picture cannot be opened: pick a JPG or PNG'],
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
  'fw.st.c.returned': ['退款退回', 'Given back'], 'fw.st.c.paid': ['付款', 'Paid'], 'fw.st.c.offset': ['商家余额充值', 'From your balance'],
  'fw.st.c.waived': ['平台减免', 'Taken off'], 'fw.st.c.adjusted': ['平台更正', 'Corrected'], 'fw.st.c.closing': ['月底欠', 'Owed at the end'],
  'fw.st.open': ['本月还没结束', 'Month not over yet'],
  'fw.e.FEE_PAY_ACCOUNT': ['这个收款方式平台已经停用了，请换一个。', 'The platform does not offer that way to pay any more: pick another.'],
  'fw.e.FEE_PAY_DECIDED': ['这笔付款平台已经处理了，请刷新看看。', 'The platform has already dealt with this payment: look again.'],
  // ---- the limit and being stopped (the third batch, §4.4, §4.8–§4.11) ----
  'fw.lm.title': ['欠费上限', 'Limit on unpaid fees'],
  'fw.lm.of': ['现在欠 {due}，上限 {limit}', '{due} owed of a limit of {limit}'],
  'fw.lm.none': ['平台还没有设欠费上限。', 'The platform has set no limit yet.'],
  'fw.lm.rule': ['欠到上限后只能查看，付清后自动恢复；到上限的 {a}% 和 {b}% 各提醒一次。',
    'At the limit the store can only be looked at until the fees are paid off; you are reminded at {a}% and at {b}% of it.'],
  'fw.lm.days': ['最早一笔欠费满 {n} 天没付清，也会只能查看（欠 {v} 以下不算）。',
    'The store also turns look-only when the oldest unpaid fee has stood {n} days (not for {v} or less).'],
  'fw.lm.oldest': ['最早一笔没付清的是 {d} 记的。', 'The oldest unpaid fee was charged on {d}.'],
  'fw.lm.locked': ['已停用，只能查看', 'Look-only now'],
  'fw.lm.pass': ['平台临时放行到 {time}', 'Let through by the platform until {time}'],
  'fw.lm.grace': ['{time} 前要付到上限以下', 'To be under the limit before {time}'],
  'fw.ev.title': ['提醒和停用记录', 'Reminders and stops'],
  'fw.ev.warn1': ['第一次提醒：欠 {due}，上限 {limit}', 'First reminder: {due} owed of a limit of {limit}'],
  'fw.ev.warn2': ['第二次提醒：欠 {due}，快到上限 {limit}', 'Second reminder: {due} owed, close to the limit of {limit}'],
  'fw.ev.late1': ['最早一笔欠费快拖满期限了（第一次提醒）', 'The oldest unpaid fee is close to having stood too long (first reminder)'],
  'fw.ev.late2': ['最早一笔欠费就要拖满期限了（第二次提醒）', 'The oldest unpaid fee has almost stood too long (second reminder)'],
  'fw.ev.locked_limit': ['欠 {due}，到了上限 {limit}：只能查看', 'Look-only: the {due} owed reached the limit of {limit}'],
  'fw.ev.locked_overdue': ['有欠费拖欠太久（欠 {due}）：只能查看', 'Look-only: a fee stood unpaid too long ({due} owed)'],
  'fw.ev.unlocked_paid': ['已付清，恢复使用', 'Paid off: working again'],
  'fw.ev.unlocked_limit_up': ['平台调高了上限，恢复使用', 'The platform raised the limit: working again'],
  'fw.ev.pass': ['平台临时放行到 {time}', 'Let through by the platform until {time}'],
  'fw.ev.pass_off': ['平台结束了临时放行', 'The platform stopped letting the store through'],
  'fw.ev.pass_end': ['临时放行到期', 'The time the store was let through ran out'],
  'fw.ev.own_ended': ['给你单独放宽的上限到期了，现在的上限是 {limit}，低于欠的 {due}：{time} 前要付到上限以下',
    'The wider limit agreed for you is over; the limit is {limit} now, below the {due} owed: to be under it before {time}'],
  'fw.ev.limit_down': ['上限调为 {limit}，低于欠的 {due}：{time} 前要付到上限以下', 'The limit became {limit}, below the {due} owed: to be under it before {time}'],
})

export { rateText } from './feeRate'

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

// feeEventText says one thing that happened for what a merchant owes; time
// writes when a pass or a grace ends.
export function feeEventText(e: FeeEvent, money: (v: number, c?: string) => string, time: (iso?: string) => string): string {
  const p = { due: money(e.due, e.currency), limit: money(e.limit, e.currency), time: time(e.until) }
  const k = e.kind === 'locked' ? (e.why === 'overdue' ? 'locked_overdue' : 'locked_limit')
    : e.kind === 'unlocked' ? (e.why === 'limit_up' ? 'unlocked_limit_up' : 'unlocked_paid')
    : e.kind === 'limit_down' && e.why === 'own_ended' ? 'own_ended' : e.kind
  return t('fw.ev.' + k, p)
}
