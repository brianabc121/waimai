// The customer's own two ways to say yes to the staff using their store
// balance (docs/BALANCE_FIRST_DESIGN.md §4.7, 第三批 Q7, Q8): a pay code to
// show at the counter, and a standing OK for orders the staff place for
// them, up to a cap an order. Texts are [zh, en].
import { get, post, put } from './api'
import { extend } from './i18n'
import type { ChainWallet } from './hqWallet'

export interface PayCode { code: string; expires_at: string; seconds: number }
export interface AutoUse { order_no: string; amount: number; at: string }
export interface AutoSpend {
  on: boolean; cap: number; store_max: number; plain: number; since?: string; currency: string; chain?: ChainWallet; uses: AutoUse[]
}

export const myPayCode = (branchID: number) => post<PayCode>(`/customer/store-credits/${branchID}/pay-code`, {})
export const myAutoSpend = (branchID: number) => get<AutoSpend>(`/customer/store-credits/${branchID}/auto`)
export const setMyAutoSpend = (branchID: number, on: boolean, cap: number) =>
  put<AutoSpend>(`/customer/store-credits/${branchID}/auto`, { on, cap })

extend({
  'bf.me.pc_title': ['余额付款码', 'Balance pay code'],
  'bf.me.pc_hint': ['到店付款时给店员看，店员输入这 6 位数字才能用你的余额。一分钟换一次，只能用一次，不要发给别人。', 'Show it to the staff when you pay at the store: they enter these 6 digits to use your balance. It changes every minute and works once. Never send it to anyone.'],
  'bf.me.pc_show': ['出示付款码', 'Show my pay code'],
  'bf.me.pc_hide': ['收起', 'Hide'],
  'bf.me.pc_left': ['{n} 秒后自动换新', 'A new one in {n}s'],
  'bf.me.auto_title': ['店员代我下单时自动用余额', 'Use my balance when the staff order for me'],
  'bf.me.auto_hint': ['打开以后，你找店员下单（比如微信里），店员不用再发验证码，直接用余额付，每单最多扣到你设的金额。每次扣完马上给你发消息，随时可以关掉。', "Once on, when the staff place an order for you (say, over WeChat) they use your balance without texting you a code, up to the amount you set an order. You're told each time, and you can turn it off at any time."],
  'bf.me.cap': ['每单最多', 'At most an order'],
  'bf.me.cap_max': ['本店最高 {s}', 'This store allows up to {s}'],
  'bf.me.cap_bad': ['请填每单最多扣多少', 'Enter the most an order may take'],
  'bf.me.auto_on': ['打开', 'Turn on'],
  'bf.me.auto_is_on': ['已打开 · 每单最多 {s}', 'On · up to {s} an order'],
  'bf.me.auto_save': ['改上限', 'Change the limit'],
  'bf.me.auto_off': ['关掉', 'Turn off'],
  'bf.me.auto_saved': ['已保存', 'Saved'],
  'bf.me.auto_off_ok': ['已关掉，店员用你的余额要验证码或付款码', 'Off: the staff need a code or your pay code to use your balance'],
  'bf.me.auto_store_off': ['这家店不接受自动用余额', "This store doesn't take a standing OK"],
  'bf.me.auto_uses': ['不用验证码扣的记录', 'Taken without a code'],
  'bf.me.err.PAY_CODE_LOCKED': ['付款码被输错太多次，10 分钟内先不能用。不是你本人在试？请联系平台客服', 'Your pay code was entered wrong too many times: it is locked for 10 minutes. Not you? Contact our support'],
  'bf.me.err.CREDIT_NONE': ['你在这家店的余额是 0，用不了付款码', 'Your balance here is 0: no pay code to show'],
  'bf.me.err.AUTO_OVER_MAX': ['超过本店允许的每单最高', "Over this store's highest an order"],
  'bf.me.err.AUTO_OFF_AT_STORE': ['这家店不接受自动用余额', "This store doesn't take a standing OK"],
})
