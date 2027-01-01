// The customer's store balance at the staff's desks (docs/BALANCE_FIRST_DESIGN.md
// §4.5, §4.6, §4.8; Q1, Q2, Q3, Q9): looked up by number (every look is in
// the audit log), a code texted before the delivery desk places the order,
// the guests at a table who ordered from their phone, and 余额待确认. 第三批:
// the customer's pay code and their standing OK (§4.7, Q7, Q8).
// Texts are [zh, en].
import { get, post } from './api'
import { extend, money, t } from './i18n'
import { moneyShape } from './moneyFmt.ts'
import type { ChainWallet } from './hqWallet'
import type { CreditCodeSent } from './credit'
import type { Order } from './types'
import './balanceFirst'

// auto_cap: the customer lets the store use the balance up to this an order without a code
// customer_id: who the number is (0 or none: nobody yet), told from whoever's balance paid a bill
export interface DeskBalance { phone: string; balance: number; bonus: number; chain?: ChainWallet; auto_cap?: number; customer_id?: number }
export interface DeskGuest extends DeskBalance { customer_id: number; paid: number }
// whose balance has paid of a table's bill, a guest at the table or a number
// the cashier looked up: only theirs pays more of it (Q5). phone is masked
export interface DeskPayer { customer_id: number; phone: string; paid: number }
export interface TableGuests { guests: DeskGuest[]; payer?: DeskPayer | null }

// a number is looked up once a minute on a page: each look is audited
const looked = new Map<string, { at: number; p: Promise<DeskBalance> }>()
export function deskBalance(branchID: number, phone: string, fresh = false): Promise<DeskBalance> {
  const k = `${branchID}|${phone}`
  const had = looked.get(k)
  if (had && !fresh && Date.now() - had.at < 60_000) return had.p
  // the number in the body, not in the address (review 21f1e0c B31+B32-9)
  const p = post<DeskBalance>(`/merchant/branches/${branchID}/customer-balance`, { phone })
  looked.set(k, { at: Date.now(), p })
  p.catch(() => looked.delete(k))
  return p
}
// A balance was just used here: what was looked up before it is old. The
// number went on showing what it held before for a minute, with a button to
// pay from it again (review 21f1e0c F01-7).
export const forgetBalances = () => looked.clear()
export const deskCreditCode = (branchID: number, phone: string) =>
  post<CreditCodeSent>(`/merchant/branches/${branchID}/credit-code`, { phone })
// the staff turn off a customer's standing OK on their word (never turn it on)
export const closeAuto = (branchID: number, phone: string) =>
  post(`/merchant/branches/${branchID}/customer-auto/close`, { phone }).then(() => looked.clear())
export const tableGuests = (sessionID: number) => get<TableGuests>(`/merchant/table-sessions/${sessionID}/credit-guests`)
export { balancePays, mayPay } from './deskPay'

// 余额待确认: placed to be paid from the balance, the customer's code not in yet
export const creditPending = (o: Order) => (o.credit_wanted ?? 0) > 0 && !(o.credit_paid ?? 0) && o.payment_status !== 'paid' &&
  o.acceptance_status !== 'cancelled' && o.acceptance_status !== 'rejected'

// "店铺余额 ₱270.00（现金 ₱230.00 · 赠送 ₱40.00）", a chain's wallet named
export function balanceLine(b: DeskBalance, currency: string): string {
  const s = money(b.balance, currency)
  const parts = t('bf.parts', { cash: money(b.balance - b.bonus, currency), bonus: money(b.bonus, currency) })
  const line = b.chain ? t('bf.m.balance_chain', { s, chain: b.chain.name }) : t('bf.m.balance', { s })
  return b.balance > 0 ? `${line}（${parts}）` : line
}

// balancePlain is the balance as a bare number, for "余额:0" on the order details (brian 2026-12-29)
export const balancePlain = (b: DeskBalance, currency: string): string => money(b.balance, currency).slice(moneyShape(currency).symbol.length)

extend({
  'bf.o.balance': ['余额:{n}', 'Balance: {n}'],
  'bf.m.balance': ['店铺余额 {s}', 'Store balance {s}'],
  'bf.m.balance_chain': ['店铺余额 {s}，{chain}全部门店通用', 'Store balance {s}, good at all {chain} stores'],
  // the delivery desk (§4.6)
  'bf.mo.pay_first_cod': ['店铺余额优先 · 剩下的货到付款', 'Store balance first · the rest cash on delivery'],
  'bf.mo.pay_first_store': ['店铺余额优先 · 剩下的到店付', 'Store balance first · the rest paid at the store'],
  'bf.mo.ok': ['顾客点头', "Customer's OK"],
  'bf.mo.later': ['先下单，余额等顾客回码', 'Place it now, the balance once the customer sends the code'],
  'bf.mo.need_code': ['请先发验证码，填上顾客回的 6 位码；或勾“先下单，余额等顾客回码”', 'Text a code and enter the 6 digits the customer sends back, or tick "place it now"'],
  'bf.mo.changed': ['顾客的余额变了：现在能付 {s}，请看一下再下单', "The customer's balance changed: it now pays {s}. Check and place the order again"],
  'bf.mo.rider': ['骑手收', 'Rider collects'],
  'bf.mo.counter': ['到店付', 'Pay at the store'],
  'bf.mo.confirm_rider': ['确认下单 · 骑手收 {s}', 'Place the order · the rider collects {s}'],
  'bf.mo.confirm_counter': ['确认下单 · 到店付 {s}', 'Place the order · {s} at the store'],
  'bf.mo.confirm_paid': ['确认下单 · 余额付清', 'Place the order · paid from the balance'],
  'bf.mo.msg': ['店铺余额已付 {s}，还要付 {r}', '{s} paid from the store balance, {r} to pay'],
  // 余额待确认 on the orders, the dispatch board and the order (§4.6)
  'bf.pending': ['余额待确认 {s}', 'Balance to confirm {s}'],
  'bf.pending_rider': ['这单余额还没确认，骑手要收全款 {s}', "The balance isn't confirmed yet: the rider collects the full {s}"],
  'bf.cs.sent_before': ['下单前已经发过验证码，请顾客把那 6 位码告诉你，不用重发', 'A code was texted before the order was placed: ask the customer for those 6 digits, no need to send another'],
  // the table's checkout panel (§4.5, Q9)
  'bf.d.title': ['顾客余额', "Customer's balance"],
  'bf.d.guest': ['扫码顾客 {phone}', 'Guest {phone}, ordered by phone'],
  'bf.d.looked': ['顾客 {phone}', 'Customer {phone}'],
  'bf.d.paid': ['已用余额付 {s}', 'Paid {s} from the balance'],
  'bf.d.payer': ['这张单已经用顾客 {phone} 的余额付了 {s}，只有这位顾客的余额能接着付', "{s} of this bill is paid from customer {phone}'s balance: only their balance pays more of it"],
  'bf.cs.amount': ['这次用余额付 {s}', '{s} from the balance this time'],
  'bf.cs.changed': ['顾客的余额或账单变了：现在用余额能付 {s}。确认的话请再点一次', "The customer's balance or the bill changed: the balance now pays {s}. Confirm again to go on"],
  'bf.d.phone': ['输手机号查余额', 'Look up a phone number'],
  'bf.d.look': ['查余额', 'Look up'],
  'bf.d.none': ['这个号码在本店没有余额', 'This number has no balance here'],
  'bf.d.pay': ['用余额付 {s}', 'Pay {s} from the balance'],
  'bf.d.how': ['顾客怎么点头', 'How the customer agrees'],
  'bf.d.on_phone': ['请顾客在手机上点', 'The customer taps on their phone'],
  'bf.d.on_phone_hint': ['请顾客在自己手机的账单页点“用余额买单”，付了这里会自动更新', 'Ask the customer to tap "Pay from my balance" on the bill on their phone; this page updates once they pay'],
  'bf.d.by_sms': ['发短信验证码', 'Text a code'],
  'bf.d.ask': ['顾客 {phone} 有余额 {s}，这次不用余额？', 'Customer {phone} has {s} in their balance. Not use it this time?'],
  'bf.d.ask_no': ['这次不用，照常结账', 'Not this time, check out'],
  'bf.d.ask_yes': ['用余额', 'Use the balance'],
  // how the customer agrees (第三批 §4.7, Q7, Q8)
  'bf.how.code': ['发短信验证码', 'Text a code'],
  'bf.how.pay': ['顾客出示付款码', 'The customer shows a pay code'],
  'bf.how.auto': ['按顾客授权自动扣（每单最多 {s}）', "The customer's standing OK (up to {s} an order)"],
  'bf.how.pay_ph': ['6 位付款码', '6-digit pay code'],
  'bf.how.auto_short': ['按顾客授权自动扣', "The customer's standing OK"],
  'bf.how.auto_try': ['顾客在手机上授权过“店员代我下单时自动用余额”的，不用填码，按顾客设的每单上限扣', 'If the customer turned on the standing OK on their phone, no code is needed: up to the limit an order they set'],
  'bf.how.pay_hint': ['顾客打开“我的 → 店铺余额 → 付款码”，一分钟换一次', 'On their phone: Me → Store balance → Pay code. It changes every minute'],
  'bf.how.auto_line': ['顾客已授权自动用余额，每单最多 {s}，不用填码', 'The customer lets the store use the balance up to {s} an order: no code needed'],
  'bf.mo.need_pay': ['请填顾客手机上的 6 位付款码', "Enter the 6-digit pay code on the customer's phone"],
  'bf.mo.no_consent': ['顾客已经关掉自动用余额：这单标了“余额待确认”，请发验证码或让顾客出示付款码', 'The customer turned off their standing OK: the order is marked balance to confirm. Text a code or ask for their pay code'],
  'bf.auto.on': ['顾客授权自动用余额：每单最多 {s}', 'Standing OK from the customer: up to {s} an order'],
  'bf.auto.close': ['帮顾客关掉', 'Turn it off for the customer'],
  'bf.auto.close_ask': ['顾客要求关掉自动用余额吗？关掉以后用余额要验证码或付款码，只有顾客自己能再打开。', 'Did the customer ask to turn off their standing OK? After this the balance needs a code or a pay code, and only the customer can turn it on again.'],
  'bf.auto.closed': ['已关掉自动用余额', 'Standing OK turned off'],
  'bf.p.auto_max': ['顾客授权自动用余额，每单最高', "A customer's standing OK, at most an order"],
  'bf.p.auto_max_hint': ['顾客可以授权店员代下单时不用验证码直接用余额，每单不超过这个数；填 0 本店不接受', 'Customers may let the staff use their balance on orders without a code, up to this an order; 0: this store takes none'],
})
