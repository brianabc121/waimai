// The customer's store balance at the staff's desks (docs/BALANCE_FIRST_DESIGN.md
// §4.5, §4.6, §4.8; Q1, Q2, Q3, Q9): looked up by number (every look is in
// the audit log), a code texted before the delivery desk places the order,
// the guests at a table who ordered from their phone, and 余额待确认.
// Texts are [zh, en].
import { get, post } from './api'
import { extend, money, t } from './i18n'
import type { ChainWallet } from './hqWallet'
import type { CreditCodeSent } from './credit'
import type { Order } from './types'
import './balanceFirst'

export interface DeskBalance { phone: string; balance: number; bonus: number; chain?: ChainWallet }
export interface DeskGuest extends DeskBalance { customer_id: number; paid: number }

// a number is looked up once a minute on a page: each look is audited
const looked = new Map<string, { at: number; p: Promise<DeskBalance> }>()
export function deskBalance(branchID: number, phone: string, fresh = false): Promise<DeskBalance> {
  const k = `${branchID}|${phone}`
  const had = looked.get(k)
  if (had && !fresh && Date.now() - had.at < 60_000) return had.p
  const p = get<DeskBalance>(`/merchant/branches/${branchID}/customer-balance?phone=${encodeURIComponent(phone)}`)
  looked.set(k, { at: Date.now(), p })
  p.catch(() => looked.delete(k))
  return p
}
export const deskCreditCode = (branchID: number, phone: string) =>
  post<CreditCodeSent>(`/merchant/branches/${branchID}/credit-code`, { phone })
export const tableGuests = (sessionID: number) =>
  get<{ guests: DeskGuest[] }>(`/merchant/table-sessions/${sessionID}/credit-guests`).then(r => r.guests)

// 余额待确认: placed to be paid from the balance, the customer's code not in yet
export const creditPending = (o: Order) => (o.credit_wanted ?? 0) > 0 && !(o.credit_paid ?? 0) && o.payment_status !== 'paid' &&
  o.acceptance_status !== 'cancelled' && o.acceptance_status !== 'rejected'

// "店铺余额 ₱270.00（现金 ₱230.00 · 赠送 ₱40.00）", a chain's wallet named
export function balanceLine(b: DeskBalance, currency: string): string {
  const s = money(b.balance, currency)
  const parts = t('bf.parts', { cash: money(b.balance - b.bonus, currency), bonus: money(b.bonus, currency) })
  return `${b.chain ? t('bf.m.balance_chain', { s, chain: b.chain.name }) : t('bf.m.balance', { s })}（${parts}）`
}

extend({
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
  // a member's page (§4.8)
  'bf.mem.balance': ['店铺余额', 'Store balance'],
})
