// 推广金, the money a merchant pays ahead for its sponsored listings in the
// mall (docs/MALL_ADS_DESIGN.md §9): what the store's page and the
// platform's read. Every amount is the server's: the pages show them and
// work nothing out. The form of a transfer, the list of top-ups and their
// states say what the platform's fees say (fw.p.*, fw.py.*): the same
// accounts, the same screenshot, the same way of deciding.
import { extend, has, t } from './i18n'

export interface TgWallet {
  merchant_id: number; merchant_name?: string; currency: string
  // available: what may be spent or taken out now; balance: what the books hold (W73)
  available: number; balance: number; paid_in: number; from_balance: number; spent: number; paid_back: number
}
export const TG_LINE_KINDS = ['tg_pay', 'tg_pay_revoke', 'tg_from_mb', 'tg_from_mb_revoke', 'tg_refund', 'tg_refund_revoke'] as const
export interface TgLine {
  journal_id: number; kind: string; amount: number; after: number; note: string; by?: string; at: string
  of: number // the top-up, request or move out of the merchant balance it books
}
export interface TgTopup {
  id: number; merchant_id: number; merchant_name: string; branch_id: number; branch_name: string; currency: string; source: 'merchant' | 'platform'
  amount: number; account_id?: number; method: string; paid_at?: string; ref_tail: string; proof: boolean; note: string
  status: 'submitted' | 'confirmed' | 'rejected' | 'withdrawn' | 'revoked'; confirmed?: number; decided_at?: string; decide_note: string
  revoked_at?: string; revoke_note: string; by: string; decided_by?: string; created_at: string
}
export interface TgTopupList { topups: TgTopup[]; more: boolean; waiting: number }
export interface TgRefund {
  id: number; merchant_id: number; merchant_name: string; branch_id: number; currency: string; amount: number; send_to: string; note: string
  status: 'asked' | 'paid' | 'rejected' | 'withdrawn' | 'revoked'; paid?: number; paid_on?: string; transfer_ref: string
  decided_at?: string; decide_note: string; revoked_at?: string; revoke_note: string; by: string; decided_by?: string; created_at: string
}
export interface TgRefundList { refunds: TgRefund[]; more: boolean; waiting: number }
export interface TgPage {
  currency: string; timezone: string; wallets: TgWallet[]; lines: TgLine[]; topups: TgTopupList; refunds: TgRefundList
  // the merchant's two other books with the platform, beside it and never set against it
  merchant_balance: number; fee_due: number
}
export interface TgBoard { wallets: TgWallet[]; lines?: TgLine[]; topups_waiting: number; refunds_waiting: number }

// signed: what a line put in (+) or took out (−)
export const tgSigned = (v: number, cur: string, money: (v: number, c?: string) => string) => (v > 0 ? '+' : v < 0 ? '−' : '') + money(Math.abs(v), cur)

// tgError says a refusal in the page's language: the codes of the 推广金,
// then the platform fees' (the transfer form is theirs), then the server's words
export function tgError(e: unknown, most?: (v: number) => string): string {
  const err = e as { code?: string; details?: Record<string, unknown> }
  const v = most ? most(Number(err?.details?.most ?? 0)) : ''
  if (err?.code && has('tg.e.' + err.code)) return t('tg.e.' + err.code, { v })
  if (err?.code && has('fw.e.' + err.code)) return t('fw.e.' + err.code)
  return (e as Error).message
}

extend({
  'tg.nav': ['竞价推广', 'Sponsored listings'],
  'tg.t.wallet': ['推广金', 'Ads credit'],
  'tg.hint': ['推广金只能用来付商城里推广的点击费，先充后用，用完就停，不会欠钱。充进来有两条路：自己转账（平台确认到账才记），或者平台管理员从商家余额转过来。推广计划很快开放。',
    'Ads credit pays only for clicks on your sponsored listings in the mall. Pay first, spend after: when it runs out the ads stop, and nothing is ever owed. It comes in two ways: your own transfer (counted once the platform confirms it arrived), or moved over from your merchant balance by a platform administrator. Ad campaigns open soon.'],
  'tg.available': ['推广金可用', 'Ads credit available'],
  'tg.on_books': ['账上 {v}', 'On the books: {v}'],
  'tg.pay': ['转账充值', 'Top up by transfer'],
  'tg.ask': ['申请退回', 'Ask for it back'],
  'tg.owner_only': ['只有店主能充值和申请退回', 'Only the owner tops up and asks for it back'],
  'tg.waiting': ['有 {n} 笔充值等平台确认，共 {v}，到账以后才进推广金', '{n} top-ups wait for the platform, {v} in all: they count once they arrive'],
  'tg.lines': ['记录', 'Record'],
  'tg.lines_none': ['还没有推广金的记录。', 'Nothing on your ads credit yet.'],
  'tg.c.time': ['时间', 'Time'], 'tg.c.what': ['什么', 'What'], 'tg.c.amount': ['金额', 'Amount'], 'tg.c.after': ['账上', 'Balance'],
  'tg.k.tg_pay': ['转账充值', 'Top-up'], 'tg.k.tg_pay_revoke': ['撤销充值', 'Top-up taken back'],
  'tg.k.tg_from_mb': ['商家余额转入', 'Moved from the merchant balance'], 'tg.k.tg_from_mb_revoke': ['撤销商家余额转入', 'Move from the merchant balance taken back'],
  'tg.k.tg_refund': ['退回给你', 'Paid back to you'], 'tg.k.tg_refund_revoke': ['撤销退回', 'Payback taken back'],
  'tg.sum': ['充进来 {p} + 商家余额转来 {m} − 点击费 {s} − 退回给你 {o} = 账上 {b}', 'Paid in {p} + from the merchant balance {m} − clicks {s} − paid back {o} = {b}'],
  'tg.books': ['你在平台上的三本账', 'Your three accounts with the platform'],
  'tg.b.mb': ['商家余额', 'Merchant balance'],
  'tg.b.mb_hint': ['平台券补贴，平台欠你的钱。平台打款给你，或者平台管理员手动转去充服务费、充推广金（两边各记一笔、各带备注）。',
    'Platform coupon discounts the platform owes you. The platform transfers it to you, or an administrator moves some to your fees or your ads credit by hand (one line on each side, each with a note).'],
  'tg.b.fee': ['平台服务费', 'Platform service fee'],
  'tg.b.owed': ['欠 {v}', 'Owed {v}'], 'tg.b.ahead': ['预存 {v}', '{v} paid ahead'],
  'tg.b.fee_hint': ['你转账付，或者平台管理员手动从商家余额转来。到上限整个店只能查看，广告也跟着停。',
    'Paid by your transfer, or moved from your merchant balance by an administrator. At the limit the whole store can only look, and the ads stop too.'],
  'tg.b.tg_hint': ['只能付点击费。不抵服务费，要用到别处先申请退回。', 'Pays for clicks only. It does not pay the fees: to use it elsewhere, ask for it back first.'],
  'tg.b.apart': ['三本账互不自动抵：不会因为推广金多就少欠服务费，也不会自动从商家余额扣推广费。要从商家余额挪钱，联系平台客服。',
    'The three never offset each other by themselves: more ads credit does not lower the fees owed, and nothing is taken from your merchant balance for the ads. To move money from your merchant balance, contact platform support.'],
  'tg.topups': ['充值记录', 'Top-ups'],
  'tg.refunds': ['退回申请', 'Paybacks asked for'],
  'tg.topups_none': ['还没有充值记录', 'No top-ups yet'],
  'tg.refunds_none': ['还没有申请过退回。', 'No payback asked for yet.'],
  'tg.r.st.asked': ['等平台转账', 'Waiting for the platform'], 'tg.r.st.paid': ['已转回', 'Sent back'], 'tg.r.st.rejected': ['平台没同意', 'Declined'],
  'tg.r.st.withdrawn': ['已撤回', 'Withdrawn'], 'tg.r.st.revoked': ['已撤销', 'Taken back'],
  'tg.r.paid': ['转回 {v}', '{v} sent back'], 'tg.r.sent': ['{d} 转账 · {ref}', 'Sent {d} · {ref}'], 'tg.r.to': ['转到：{v}', 'To: {v}'],
  'tg.r.withdraw_ask': ['撤回这笔退回申请？', 'Withdraw this request?'],
  'tg.p.title': ['转账充推广金', 'Top up ads credit by transfer'],
  'tg.p.hint': ['提交以后不记账，平台确认到账才进推广金。一张截图只能用一次（付服务费用过的也不行）。',
    'Nothing counts when you send this in: the credit goes up once the platform confirms the money arrived. A screenshot is used once only (one sent for the fees cannot be used again).'],
  'tg.p.now': ['推广金现在可用 {v}', 'Ads credit available now: {v}'],
  'tg.p.submit': ['提交给平台', 'Send to the platform'],
  'tg.p.sent': ['已提交。平台确认到账以后进推广金，并在“平台消息”里通知你。', 'Sent. Once the platform confirms it arrived, it goes into your ads credit and you are told in Platform messages.'],
  'tg.f.title': ['申请退回推广金', 'Ask for ads credit back'],
  'tg.f.hint': ['平台线下转回你的账户（从商家余额转来的那部分也转给你，不再回到商家余额），填好转账单号才记账，一般 3 个工作日。没花完的推广金不过期。',
    'The platform transfers it back to your account (the part moved from your merchant balance too: it does not go back to the balance) and counts it once the transfer reference is in, usually within 3 working days. Unused credit does not expire.'],
  'tg.f.amount': ['退回多少', 'How much'], 'tg.f.most': ['最多 {v}', 'At most {v}'],
  'tg.f.to': ['转到哪个账户（银行、户名、账号）', 'Send it to (bank, account name, account number)'],
  'tg.f.note': ['备注（可不填）', 'Note (optional)'],
  'tg.f.submit': ['提交申请', 'Ask'],
  'tg.f.sent': ['已申请，等平台转账。', 'Asked: waiting for the platform to send it.'],
  'tg.e.amount': ['金额要大于 0，最多两位小数', 'Enter an amount above 0 with at most two decimals'],
  'tg.e.to': ['写清楚转到哪个账户（至少 2 个字）', 'Say which account to send it to (2 characters or more)'],
  'tg.e.TG_SHORT': ['不能超过可用的推广金：最多 {v}', 'No more than the credit available: at most {v}'],
  'tg.e.TG_PROOF_USED': ['这张截图已经用过了（推广金或服务费），请传这笔转账的截图', 'This screenshot was sent in already (for ads credit or the fees): add the screenshot of this transfer'],
  'tg.e.TG_REFUND_WAITING': ['已经有一笔退回申请在等平台处理', 'A request is already waiting for the platform'],
  'tg.e.TG_TOPUP_DECIDED': ['平台已经处理了这笔充值，看看下面的状态', 'The platform has dealt with this top-up already: see its state below'],
  'tg.e.TG_REFUND_DECIDED': ['平台已经处理了这笔申请，看看下面的状态', 'The platform has dealt with this request already: see its state below'],
})
