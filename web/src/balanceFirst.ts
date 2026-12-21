// Texts of paying from the store balance first (docs/BALANCE_FIRST_DESIGN.md):
// the customer's checkout and add-on (§4.2, §4.3), the table's bill on the
// phone (§4.4), the staff's code dialog (§4.8), [zh, en].
import { extend } from './i18n'

extend({
  'bf.balance': ['店铺余额', 'Store balance'],
  'bf.parts': ['现金 {cash} · 赠送 {bonus}', 'Cash {cash} · Bonus {bonus}'],
  'bf.here': ['只能在本店用', 'Only at this store'],
  'bf.chain': ['{chain} 全部门店都能用', 'Good at all {chain} stores'],
  'bf.paid_all_cod': ['已用余额付清，骑手不收钱', 'Paid from your balance: the rider collects nothing'],
  'bf.paid_all_pickup': ['已用余额付清，取餐时不用付', 'Paid from your balance: nothing to pay at pickup'],
  // the add-on page (§4.3)
  'bf.ao.rest': ['余额付完还要付', 'Left to pay after the balance'],
  'ao.err.CREDIT_CHANGED': ['你的店铺余额变了，请看一下再确认', 'Your store balance changed. Please check and confirm again'],
  // the table's bill on the phone (§4.4)
  'bf.t.mine': ['我的店铺余额', 'My store balance'],
  'bf.t.pay': ['用余额买单 {s}', 'Pay {s} from my balance'],
  'bf.t.pay_rest': ['用余额付剩下的 {s}', 'Pay the remaining {s} from my balance'],
  'bf.t.paid': ['已用余额付 {paid}，还要付 {due}', 'Paid {paid} from your balance, {due} to go'],
  'bf.t.paid_all': ['已用余额付清 {paid}', 'Paid {paid} in full from your balance'],
  'bf.t.other': ['这桌已用 {phone} 的余额付款', "This table is paid from {phone}'s balance"],
  'bf.t.login': ['登录后可以用店铺余额买单', 'Sign in to pay from your store balance'],
  'bf.t.login_go': ['去登录', 'Sign in'],
  'bf.t.confirm': ['从你的店铺余额付 {s}？', 'Pay {s} from your store balance?'],
  'bf.t.ok': ['确认付款', 'Pay now'],
  'bf.t.changed': ['金额变了：现在是 {s}，请再确认', 'The amount changed: it is now {s}. Please confirm again'],
  'bf.t.short': ['余额只够付 {s}，剩下的到前台结账', 'Your balance covers {s}; pay the rest at the counter'],
  // the checkout panel at the table: the balance again for what is left (Q5)
  'bf.d.more': ['用余额付剩下的 {s}', 'Pay the remaining {s} from the balance'],
  // the staff's code dialog: a chain's shared wallet (§4.8)
  'sc.s.balance_chain': ['顾客在{chain}的余额 {s}（全部门店通用）', "The customer's balance at {chain}: {s} (good at all its stores)"],
})
