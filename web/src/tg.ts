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
  // pending: the clicks of the hour paid for and not booked yet (§18.2 point 7)
  pending?: number
}
export const TG_LINE_KINDS = ['tg_pay', 'tg_pay_revoke', 'tg_from_mb', 'tg_from_mb_revoke', 'tg_refund', 'tg_refund_revoke', 'tg_charge', 'tg_click_back'] as const
export interface TgLine {
  id: number; journal_id: number; kind: string; amount: number; after: number; note: string; by?: string; at: string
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
  currency: string; timezone: string; wallets: TgWallet[]; lines: TgLine[]; lines_more: boolean; topups: TgTopupList; refunds: TgRefundList
  // the merchant's two other books with the platform, beside it and never set against it
  merchant_balance: number; fee_due: number
}
// ---- the ads (the second batch, §18.2) ----
export type TgKind = 'nearby' | 'search' | 'services'
// a click's or a day's place: the mall's, or a channel's of the plaza (docs/LISTING_ADS_DESIGN.md §5.1)
export type TgPlace = TgKind | 'homes_rent' | 'homes_sale' | 'homes_biz' | 'yp' | 'jobs' | 'market'
export interface TgFloor {
  id: number; country_code: string; kind: TgKind | 'homes' | 'yp' | 'jobs' | 'market'; currency: string; floor: number; min_daily: number; starts_at: string; note: string; by?: string; created_at: string
}
export interface TgPlan {
  id: number; merchant_id: number; merchant_name?: string; branch_id: number; branch_name?: string; brand_id: number; brand_name: string; currency: string
  daily_budget: number; hours: string[][]; active: boolean; paused: boolean; pause_note: string; paused_at?: string; nearby_bid: number
  // the third batch: a bid in 到店服务 (0 for none), the words of the search, C at each kind (none: 1.00)
  services_bid: number; words: TgWord[]; c?: Partial<Record<TgKind, number>>
  created_at: string; updated_at: string
  // the store's day so far: spent, clicks (all), paid (charged and not given back), shows; stopped: the budget is spent
  day: string; spent: number; clicks: number; paid: number; shows: number; stopped: boolean
  // the plaza's channels (docs/LISTING_ADS_DESIGN.md §7): mall, homes or yp; a channel's bids by kind, the listings ticked
  channel?: string; items_mode?: 'all' | 'picked'; bids?: Record<string, number>; picked?: string[]
  // those ticked that are not in the store's table now: they stay the plan's, for when they are back
  away?: { code: string; title: string }[]
}
// e: the brand's part of the quality, in hundredths; 0 below 3.5, when it cannot show
// chain: an outlet of a head office brand, whose plan is the head office's;
// outlets: on the head office's page, how many outlets deliver (§18.7)
export interface TgBrandPlan { brand_id: number; brand_name: string; rating: number | null; rating_made: boolean; e: number; chain: boolean; outlets?: number; plan: TgPlan | null }
export interface TgPlansPage {
  currency: string; timezone: string; country: string; on: boolean; available: number
  floor: TgFloor | null; coming: TgFloor | null; brands: TgBrandPlan[]
  // the store's plans of the plaza's channels, which spend the same credit
  channels: TgPlan[]
  // every brand with a plan of any channel: whose clicks and numbers there may be
  advertised: { brand_id: number; brand_name: string }[]
  // the daily budgets and the least bid of every plan of the merchant that spends this credit
  budgets: number; least: number
  // the platform keeps the merchant off the ads now (TG52)
  blocked?: TgBlock | null
  // a pay-back waits for the platform: nothing that spends this credit shows until it is done or taken back (TG47)
  refunding?: boolean
  // a head office person who looks after some of the stores: today's clicks and spend are those stores', the shows not given
  some?: boolean
  // the floor in force at each kind of place (and homes, yp, jobs), null where the platform set none
  floors: Record<TgKind, TgFloor | null> & Partial<Record<'homes' | 'yp' | 'jobs', TgFloor | null>>
}
// a word of the search (§18.4 point 5): ok, waiting for the platform, or not to be bought and why
export type TgWordStatus = 'ok' | 'review' | 'refused'
export interface TgWord { id: number; term: string; bid: number; status: TgWordStatus; why: '' | 'brand' | 'banned' | 'platform'; note: string; alias: string[] }
export interface TgPlanInput {
  active: boolean; daily_budget: number; nearby_bid: number; services_bid: number; words: { term: string; bid: number }[]; hours: string[][]
}
// what a plan as typed would have got a day in the last 7 days (TG30) and the quality in points (TG24): the server's
export interface TgGuess {
  kind: TgKind; term?: string; bid: number; e: number; c: number; r: number; q: number; points: number
  rate: { clicks: number; shows: number; city_clicks: number; city_shows: number } | null
  median: number | null; week_clicks: number; week_avg: number | null
  low: number; high: number; spend_low: number; spend_high: number; floor: number | null; short: boolean
}
export interface TgEstimate { days: number; places: TgGuess[]; low: number; high: number; spend_low: number; spend_high: number }
// 竞价推广 → 规则 (TG28)
export interface TgRules {
  country: string; currency: string; on: boolean; floors: Partial<Record<string, TgFloor | null>>; coming: Partial<Record<string, TgFloor[]>>
  slots: Record<TgKind, number[]>; log: TgFloor[]; limits: Record<string, number>; notice_days: number; timezone?: string
}
export interface TgWordToLook extends TgWord {
  plan_id: number; merchant_id: number; merchant_name: string; branch_name: string; brand_name: string; country: string; currency: string
  created_at: string; reviewed_at?: string; reviewed_by?: string
}
// next: where the next page goes on from
export interface TgWordList { words: TgWordToLook[]; more: boolean; next?: string }
export interface TgBanned { id: number; country: string; word: string; note: string; by: string; created_at: string }
export const TG_KINDS: TgKind[] = ['nearby', 'search', 'services']
// the least a plan's bids that may show: what one click may cost it at the most (TG42)
export function tgLeast(p: Pick<TgPlan, 'nearby_bid' | 'services_bid' | 'words'>): number {
  const bids = [p.nearby_bid, p.services_bid, ...(p.words ?? []).filter(w => w.status === 'ok').map(w => w.bid)].filter(v => v > 0)
  return bids.length ? Math.min(...bids) : 0
}
// which of a plan's bids may win a place now (TG17, TG75): those at their
// floor or more, a word only once it may be bought. low: the places bid at
// below the floor, which rose since; words: some wait for the platform
export function tgCan(p: Pick<TgPlan, 'nearby_bid' | 'services_bid' | 'words' | 'channel' | 'bids'>, floors: TgPlansPage['floors']) {
  const at = (kind: string, bid: number) => ({ kind, bid, floor: floors[(kind.startsWith('homes_') ? 'homes' : kind) as TgKind]?.floor ?? 0 })
  const words = p.words ?? []
  const bids = p.channel && p.channel !== 'mall' ? Object.entries(p.bids ?? {}).map(([k, v]) => at(k, v))
    : [at('nearby', p.nearby_bid), at('services', p.services_bid), ...words.filter(w => w.status === 'ok').map(w => at('search', w.bid))]
  const placed = bids.filter(x => x.bid > 0)
  const low = placed.filter(x => x.floor > 0 && x.bid < x.floor)
  return { any: placed.some(x => x.floor > 0 && x.bid >= x.floor), low, waiting: !placed.length && words.some(w => w.status === 'review') }
}
// "above average", "average", "below" of a part of the quality (TG24): 1.00 is the average
export const tgPart = (v: number) => v > 100 ? 'above' : v < 100 ? 'below' : 'avg'

export const TG_REASONS = ['again', 'staff', 'fast', 'net', 'day_cap', 'budget', 'short', 'off'] as const
// a click as the merchant reads it, never who clicked; the platform sees the viewer's and the network's hashes
export interface TgClick {
  id: number; plan_id: number; brand_id: number; brand_name: string; branch_id: number; store: string; merchant_name?: string; currency: string
  kind: TgPlace; term: string; slot: number; bid: number; e: number; c: number; r: number; quality: number; next_score: number | null
  floor: number; price: number; charged: boolean; reason: string; booked: boolean; backed_at?: string; back_note: string; day: string; at: string
  viewer?: string; net?: string
  // the channel (mall, homes, yp, jobs) and, of a listing's ad, which listing: its number and title (none when gone)
  channel?: string; target_kind?: string; target_id?: number; ref?: string; item?: string
  // the merchant's appeal of it (TG38); can_appeal: charged, not given back, not appealed, within 30 days
  appeal?: TgAppealOf; can_appeal?: boolean
}
// all, paid: how many of the brand and day asked for, and how many of them were charged and not given back (the merchant's list)
export interface TgClickList { clicks: TgClick[]; more: boolean; all?: number; paid?: number }
// ---- the third batch, its last part (§18.6) ----
export interface TgAppealOf { id: number; status: 'asked' | 'backed' | 'refused'; note: string; answer: string; at: string; decided_at?: string }
// the platform keeps a merchant off the ads: why, until when (none: until lifted); the merchant never reads who
export interface TgBlock {
  id: number; merchant_id: number; merchant_name?: string; note: string; until?: string; by?: string; at: string
  lifted_at?: string; lifted_by?: string; lift_note?: string; standing: boolean
}
// a day or a place of the numbers (TG51): spent is paid and not given back; avg and return are the server's, rounded
// asks brought (TG99): by kind; per_ask is spent ÷ asks, the server's, rounded
export type TgAskKind = 'chat' | 'phone' | 'viewing' | 'ask' | 'apply'
export const TG_ASK_KINDS: TgAskKind[] = ['chat', 'phone', 'viewing', 'ask', 'apply']
export interface TgDataRow {
  day?: string; kind?: TgPlace; term?: string; channel?: string; target?: string; target_id?: number; ref?: string; item?: string
  shows: number; clicks: number; paid: number; spent: number; avg: number | null
  orders: number; amount: number; return: number | null
  asks: number; ask_kinds?: Partial<Record<TgAskKind, number>>; per_ask: number | null
}
export type TgDataBy = 'day' | 'place' | 'channel' | 'item'
// some: a head office person who looks after some of the stores; how often it was seen is not told apart by store
export interface TgData { currency: string; from: string; to: string; by: TgDataBy; channel?: string; brand_id: number; rows: TgDataRow[]; total: TgDataRow; some?: boolean }
// the month's bill (TG49): taken is all the charged clicks, back what was given back of them (on the click's day)
export interface TgBillRow {
  day: string; brand_id: number; brand_name: string; channel?: string; shows: number; clicks: number; paid: number; taken: number; back: number; spent: number
}
export interface TgBill { month: string; currency: string; rows: TgBillRow[]; total: TgBillRow; open: boolean; some?: boolean }
// the platform's: an appeal with its click, a report of an ad, the day by country
export interface TgAppeal {
  id: number; merchant_id: number; status: 'asked' | 'backed' | 'refused'; note: string; answer: string; asked_by: string; at: string
  decided_by: string; decided_at?: string; click: TgClick; others: number; others_here: number
}
export interface TgAppealList { appeals: TgAppeal[]; more: boolean }
// the reasons a customer reports an ad for, with the ad's card (tgAd)
export { TG_REPORT_REASONS } from './tgAd'
export interface TgReport {
  id: number; plan_id: number; merchant_id: number; merchant_name: string; branch_name: string; brand_name: string; kind: TgPlace; term: string
  channel?: string; target_kind?: string; target_id?: number; ref?: string; item?: string
  reason: string; detail: string; at: string; done_at?: string; done_by: string; answer: string; reports: number; paused: boolean
}
export interface TgReportList { reports: TgReport[]; more: boolean }
export interface TgCountryDay {
  country: string; currency: string; on: boolean; plans: number; funded: number; credit: number; clicks: number; paid: number; spent: number
  free: number | null // clicks not charged, in tenths of a percent
}
// a channel's day in a currency (docs/LISTING_ADS_DESIGN.md §9.4): the people's part of it, the stores' plans, the 推一推 on
export interface TgChannelDay {
  channel: string; currency: string; clicks: number; paid: number; spent: number; person_clicks: number; person_paid: number; person_spent: number
  plans: number; boosts: number; free: number | null
}
export interface TgOverviewDay {
  enabled: boolean; countries: TgCountryDay[]; channels?: TgChannelDay[]; appeals: number; reports: number; words: number; blocks: number
}
// a ratio the server sends in hundredths (the return 10059 is 100.59)
export const tgTimes = (v: number | null) => v == null ? '—' : (v / 100).toFixed(2)
export interface TgCountry { country_code: string; currency: string; enabled: boolean; floors: TgFloor[]; coming: TgFloor[]; channels?: Record<string, boolean> }
export interface TgSetup { enabled: boolean; countries: TgCountry[] }
export interface TgPlanList { plans: TgPlan[]; more: boolean }

// hundredths as the quality's parts are written: 110 is 1.10
export const hundredths = (v: number) => (v / 100).toFixed(2)
// a rank score (a bid in the smallest unit × a quality in hundredths) as the
// pages write it: ₱5.00 × 1.30 = 6.50
export const tgScore = (v: number) => (v / 10000).toFixed(2)
// how a charged click's price came about, from what the click recorded
// (TG26): the next one's score over one's quality, up to the cent, one
// cent more; never above the bid, never below the floor. The price itself
// is the server's: this only writes out the sum beside it.
export function tgSum(c: Pick<TgClick, 'next_score' | 'quality' | 'bid' | 'floor' | 'price'>): { over: string; up: string } | null {
  if (!c.next_score || c.quality <= 0) return null
  const q = c.next_score / c.quality // in the smallest unit
  return { over: `${tgScore(c.next_score)} ÷ ${hundredths(c.quality)} = ${(q / 100).toFixed(3)}`, up: `${(Math.ceil(q - 1e-9) / 100).toFixed(2)} + 0.01` }
}

export interface TgBoard { wallets: TgWallet[]; lines?: TgLine[]; lines_more?: boolean; topups_waiting: number; refunds_waiting: number }

// signed: what a line put in (+) or took out (−)
export const tgSigned = (v: number, cur: string, money: (v: number, c?: string) => string) => (v > 0 ? '+' : v < 0 ? '−' : '') + money(Math.abs(v), cur)

// tgError says a refusal in the page's language: the codes of the 推广金,
// then the platform fees' (the transfer form is theirs), then the server's words
export function tgError(e: unknown, most?: (v: number) => string): string {
  const err = e as { code?: string; details?: Record<string, unknown> }
  const v = most ? most(Number(err?.details?.most ?? 0)) : ''
  if (err?.code && has('tg.e.' + err.code)) return t('tg.e.' + err.code, { v, w: String(err?.details?.term ?? '') })
  if (err?.code && has('fw.e.' + err.code)) return t('fw.e.' + err.code)
  return (e as Error).message
}

extend({
  'tg.t.wallet': ['推广金', 'Ads credit'],
  'tg.hint': ['推广金只能用来付商城里推广的点击费，先充后用，用完就停，不会欠钱。充进来有两条路：自己转账（平台确认到账才记），或者平台管理员从商家余额转过来。',
    'Ads credit pays only for clicks on your sponsored listings in the mall. Pay first, spend after: when it runs out the ads stop, and nothing is ever owed. It comes in two ways: your own transfer (counted once the platform confirms it arrived), or moved over from your merchant balance by a platform administrator.'],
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
  'tg.k.tg_charge': ['点击费', 'Click fees'], 'tg.k.tg_click_back': ['无效点击退回', 'Click given back'],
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
  'tg.f.stops': ['申请以后所有推广都停，等平台处理完、或者你撤回申请才接着投，只退一部分也一样。', 'Once asked, all your ads stop until the platform has dealt with it or you take it back, even when you ask for only part of it.'],
  'tg.f.ask': ['申请退回 {v}？平台处理完或你撤回以前，所有推广都停。', 'Ask for {v} back? All your ads stop until the platform has dealt with it or you take it back.'],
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

// the ads: the overview, the campaign, the clicks (the second batch, §10, mockups 03–05)
extend({
  'tg.t.overview': ['概况', 'Overview'], 'tg.t.plan': ['推广计划', 'Campaign'], 'tg.t.clicks': ['点击明细', 'Clicks'],
  'tg.o.hint': ['顾客在商城“附近的店”里看到你的店排在前面，点了才收钱：每次只扣刚好赢过下一名的钱（最多是你的出价），同一个顾客 24 小时内点你只算一次，永远不超每日预算；推广金用完就停，不会欠钱，也不会从商家余额或服务费里扣。',
    'Customers see your store higher up among the stores near them in the mall, and you pay only for clicks: each costs just enough to stay ahead of the next one (your bid at most), one customer counts once in 24 hours, and a day never goes over its budget. When the credit runs out the ads stop: nothing is owed, and nothing is taken from your merchant balance or the fees.'],
  'tg.o.days': ['按每天预算 {v} 算，还够 {n} 天', 'At {v} a day, enough for {n} days'],
  'tg.o.top_up': ['充值', 'Top up'],
  'tg.o.today': ['今天花了 / 每日预算合计', 'Spent today / daily budgets'],
  'tg.o.paid': ['收费点击', 'Paid clicks'],
  'tg.o.free': ['另有 {n} 次不收钱 · 曝光 {s}', '{n} more not charged · {s} views'],
  'tg.o.avg': ['平均每次点击', 'Average per click'],
  'tg.o.rate': ['点击率 {v}', 'Click rate {v}'],
  'tg.o.plans_hint': ['一个外卖品牌一个计划', 'One campaign per delivery brand'],
  'tg.o.c.brand': ['品牌', 'Brand'], 'tg.o.c.where': ['投在哪 · 出价', 'Where · bid'], 'tg.o.c.today': ['今天花了 / 预算', 'Today / budget'],
  'tg.o.c.shows': ['曝光', 'Views'], 'tg.o.c.avg': ['平均每次', 'Per click'], 'tg.o.c.hours': ['投放时段', 'Hours'], 'tg.o.c.state': ['状态', 'State'],
  'tg.o.nearby_bid': ['附近的店 {v}', 'Stores nearby {v}'],
  'tg.o.rating': ['评分 {v}', 'Rated {v}'], 'tg.o.rating_made': ['评价还少', 'Few reviews yet'],
  'tg.o.edit': ['改', 'Edit'], 'tg.o.new': ['开推广计划', 'Start a campaign'], 'tg.o.stop': ['关掉', 'Turn off'],
  'tg.o.stop_ask': ['关掉“{b}”的推广计划？马上不出广告，推广金不动。', 'Turn off the campaign of “{b}”? Its ads stop at once; your credit stays.'],
  'tg.o.chain': ['总部品牌：推广计划由总部开，点击和花费在总部后台看', "A head office brand: its campaign is the head office's, its clicks and spending are read there"],
  'tg.o.to_hq': ['去总部看', 'Open the head office'],
  'tg.o.outlets': ['{n} 家分店', '{n} outlets'],
  'tg.s.chain': ['总部开', 'Head office'],
  'tg.hq.hint': ['这里是总部品牌的推广计划：一个品牌一个计划，广告卡用能送到顾客的最近一家分店，点击记在那家分店；推广金全商户一本。各店自己品牌的计划在各店后台。', "The head office brands' campaigns: one a brand, its ad the nearest outlet that delivers to the customer, each click kept at that outlet; the ads credit is one for the whole merchant. A store's own brands have their campaigns in the store's back office."],
  'tg.s.on': ['投放中', 'Running'], 'tg.s.off': ['已关', 'Off'], 'tg.s.paused': ['平台暂停', 'Paused by the platform'],
  'tg.s.stopped': ['今天预算花完', 'Budget spent today'], 'tg.s.short': ['推广金不够', 'Out of credit'], 'tg.s.low_rating': ['评分低于 3.5，不出', 'Rated below 3.5: not shown'],
  'tg.s.refunding': ['退回处理中，已停投', 'Pay-back waiting: ads stopped'],
  'tg.s.low_bid': ['出价低于底价，不出', 'Bid below the floor: not shown'],
  'tg.s.words': ['搜索词等平台看', 'Words waiting for the platform'],
  'tg.s.country_off': ['平台还没开放', 'Not open yet'], 'tg.s.none': ['没开', 'None'],
  'tg.o.notes': ['提醒', 'Reminders'], 'tg.n.none': ['没有要注意的。', 'Nothing to look at.'],
  'tg.n.short': ['推广金只剩 {v}，不够付一次点击，推广已经停了；充值以后自动接着投。', 'Ads credit is down to {v}, not enough for one click: the ads stopped, and go on by themselves once you top up.'],
  'tg.n.low': ['推广金还剩 {v}，不到三天的预算（每天合计 {b}）。', 'Ads credit is down to {v}, less than three days of your budgets ({b} a day together).'],
  'tg.n.paused': ['平台暂停了“{b}”的推广：{s}', 'The platform paused the ads of “{b}”: {s}'],
  'tg.n.stopped': ['“{b}”今天的预算花完了，明天接着投；想今天接着投就调高预算（调高以后剩下的至少够付一次最高出价）。', '“{b}” spent its budget for today and goes on tomorrow; to go on today, raise the budget so that what is left of it pays at least one click at your highest bid.'],
  'tg.n.refunding': ['你申请了退回推广金，平台还没处理完，这期间所有推广都停。平台处理完或你撤回申请以后自动接着投。', 'You asked for ads credit back and the platform has not dealt with it yet: all your ads are stopped meanwhile. They go on by themselves once it is done or you take it back.'],
  'tg.n.low_bid': ['“{b}”在“{p}”出 {v}，低于底价 {f}，这个位置不出广告；把出价提到底价以上就接着投。', '“{b}” bids {v} at “{p}”, below the floor of {f}, so its ads are not shown there; raise the bid to the floor or more to go on.'],
  'tg.n.words': ['“{b}”只买了搜索词，都在等平台看，看过以前不出广告。', '“{b}” buys only search words, and they all wait for the platform to look: no ads show until then.'],
  'tg.n.low_rating': ['“{b}”的评分低于 3.5，广告不出；评分回到 3.5 以上自动接着投。', '“{b}” is rated below 3.5, so its ads are not shown; they come back by themselves at 3.5 or more.'],
  'tg.n.country_off': ['平台还没在你所在的国家开放竞价推广：可以先设好计划、充好推广金，开放以后自动投。', 'The platform has not opened sponsored listings in your country yet: you can set your campaign and top up now, and the ads start once it opens.'],
  'tg.n.not_here': ['平台还没给你所在的国家定底价，暂时开不了推广计划。', 'The platform has not set a floor for your country yet, so a campaign cannot be started.'],
  'tg.n.coming': ['附近的店的底价 {d} 起改成 {f}，每日预算最少 {m}。', 'From {d} the floor for stores nearby is {f}, and a daily budget at least {m}.'],
  'tg.pl.title': ['{b} · 推广计划', '{b} · campaign'], 'tg.pl.last': ['上次改：{d}', 'Last changed {d}'],
  'tg.pl.brand': ['品牌', 'Brand'],
  'tg.pl.where': ['投在哪、每次点击最多出多少', 'Where, and the most you pay for a click'],
  'tg.pl.nearby': ['附近的店', 'Stores nearby'],
  'tg.pl.nearby_hint': ['综合排序和各分类；顾客选了别的排序或者搜索时不出', 'In the default order and the categories; not when the customer sorts another way or searches'],
  'tg.pl.floor': ['底价 {v}', 'Floor {v}'],
  'tg.pl.budget': ['每日预算', 'Daily budget'],
  'tg.pl.budget_hint': ['最少 {v}。永远不会多花：最后一次会超就不收钱，计划当天停。“一天”按门店时间。', 'At least {v}. Never more: a click that would go over is not charged and the campaign stops for the day. The day is the store’s.'],
  'tg.pl.when': ['什么时候投', 'When'], 'tg.pl.all_hours': ['跟营业时间', 'While open'], 'tg.pl.own_hours': ['自己选', 'Choose'],
  'tg.pl.add_span': ['加一段', 'Add hours'], 'tg.pl.hours_hint': ['每天 · 最多 3 段 · 不营业、暂停接单时自动不出', 'Every day · up to 3 spans · never while closed or paused'],
  'tg.pl.active': ['保存以后投放', 'Run it once saved'], 'tg.pl.save': ['保存', 'Save'],
  'tg.pl.confirm': ['每天最多花 {b}，点了才收钱，每次最多 {v}。保存吗？', 'At most {b} a day, charged only for clicks, at most {v} a click. Save?'],
  'tg.pl.saved': ['已保存', 'Saved'],
  'tg.pl.owner': ['只有店主能开和改推广计划；你可以关掉。', 'Only the owner starts and changes campaigns; you may turn one off.'],
  'tg.pl.preview': ['顾客看到的样子', 'What customers see'],
  'tg.pl.preview_hint': ['卡片和普通的店一样，配送费、时间照实写，只多了“广告 ⓘ”。', 'The card is like any store’s, with its real delivery fee and time; only “Ad ⓘ” is added.'],
  'tg.pl.quality': ['质量分', 'Quality'],
  'tg.pl.q_e': ['店铺体验', 'Store experience'], 'tg.pl.q_c': ['顾客爱点', 'Click appeal'],
  'tg.pl.q_e_hint': ['评分 {v} → {e}', 'Rated {v} → {e}'], 'tg.pl.q_e_made': ['评价还少，按 1.00 算', 'Few reviews yet: 1.00'],
  'tg.pl.q_e_low': ['评分低于 3.5，广告不出', 'Rated below 3.5: not shown'],
  'tg.pl.how': ['扣钱怎么算', 'What a click costs'],
  'tg.pl.how_1': ['排名分 = 出价 × 质量分，高的排前面。', 'Rank = bid × quality: the higher goes first.'],
  'tg.pl.how_2': ['每次扣 = 下一名的排名分 ÷ 你的质量分，进到分再加 0.01；不超过出价，不低于底价；后面没人就扣底价。',
    'A click costs the next one’s rank ÷ your quality, rounded up to the cent, plus 0.01; never above your bid nor below the floor; with nobody next, the floor.'],
  'tg.pl.how_3': ['每一次的算式都在“点击明细”里。', 'Every click’s sum is under Clicks.'],
  'tg.pl.e_hours': ['时段写成 11:00 到 14:00 这样，结束要晚于开始', 'Write hours like 11:00 to 14:00, the end after the start'],
  'tg.pl.e_money': ['出价和每日预算都要大于 0，最多两位小数，出价不能超过预算', 'The bid and the daily budget are above 0 with at most two decimals, the bid no more than the budget'],
  'tg.e.TG_BID_LOW': ['出价不能低于底价 {v}', 'The bid cannot be below the floor of {v}'],
  'tg.e.TG_BUDGET_LOW': ['每日预算最少 {v}', 'The daily budget is at least {v}'],
  'tg.e.TG_NOT_HERE': ['平台还没在你所在的国家定底价，暂时开不了推广计划', 'The platform has not set a floor for your country yet'],
  'tg.e.TG_CHAIN_HQ': ['总部品牌的推广计划只能在总部后台开', "A head office brand's campaign is opened at the head office"],
  'tg.e.TG_CURRENCY': ['门店换了币种，这个计划不能再改；先关掉它', 'The store changed its currency, so this campaign cannot change: turn it off'],
  'tg.cl.brand_all': ['所有品牌', 'All brands'], 'tg.cl.day': ['日期', 'Day'],
  'tg.cl.all': ['全部 {n}', 'All {n}'], 'tg.cl.paid': ['收费 {n}', 'Charged {n}'], 'tg.cl.free': ['不收钱 {n}', 'Not charged {n}'],
  'tg.cl.c.where': ['位置', 'Where'], 'tg.cl.c.bid': ['出价', 'Bid'], 'tg.cl.c.q': ['质量分（体验 × 爱点 × 相关）', 'Quality (experience × appeal × relevance)'],
  'tg.cl.c.next': ['下一名排名分', 'Next rank'], 'tg.cl.c.floor': ['底价', 'Floor'], 'tg.cl.c.price': ['扣了', 'Charged'], 'tg.cl.c.how': ['怎么算的 / 为什么不收', 'How / why not'],
  'tg.cl.at': ['附近的店 · 第 {n} 位', 'Nearby · place {n}'],
  'tg.cl.at_ch': ['{p} · 第 {n} 位', '{p} · place {n}'],
  'tg.cl.nobody': ['后面没人', 'Nobody next'], 'tg.cl.floor_only': ['后面没有别的计划，扣底价', 'Nobody next: the floor'],
  'tg.cl.free_word': ['不收', 'Not charged'], 'tg.cl.capped': ['最多是出价', 'capped at the bid'], 'tg.cl.at_floor': ['不低于底价', 'not below the floor'],
  'tg.cl.r.again': ['同一位顾客 24 小时内第二次点你的广告', 'The same customer clicked your ad again within 24 hours'],
  'tg.cl.r.staff': ['本店店主或店员的账号点的', 'Clicked by your owner or staff account'],
  'tg.cl.r.fast': ['可疑：同一个人一分钟内点了很多家', 'Suspicious: one person clicked many stores within a minute'],
  'tg.cl.r.net': ['可疑：同一个网络十分钟内大量点击', 'Suspicious: many clicks from one network within ten minutes'],
  'tg.cl.r.day_cap': ['这位顾客今天已经算过 10 次', 'This customer was counted 10 times today already'],
  'tg.cl.r.budget': ['会超过当天的预算，计划当天停了', 'It would have gone over the day’s budget: the campaign stopped for the day'],
  'tg.cl.r.short': ['推广金不够付这一次', 'Not enough ads credit for this click'],
  'tg.cl.r.off': ['点的时候计划已经停了（关了、平台暂停、申请退回推广金或者店铺停用）', 'The campaign had stopped when it was clicked (turned off, paused, credit asked back, or the store stopped)'],
  'tg.cl.backed': ['平台退回了：{s}', 'Given back by the platform: {s}'],
  'tg.cl.none': ['没有点击。', 'No clicks.'], 'tg.cl.more': ['加载更多', 'More'],
  'tg.cl.foot': ['每一行的出价、质量分、下一名、底价都是那次展示时记下的，之后改规则也不会变；看不到是谁点的。',
    'Each row’s bid, quality, next rank and floor are what they were when the card was shown, and later rule changes leave them as they are. Who clicked is never shown.'],
  'tg.cl.rules': ['哪些点击不收钱：同一个顾客 24 小时内点同一家只算第一次；本店店主、店员的账号点的；一分钟内点很多家、同一个网络大量点击的；一个顾客一天最多算 10 次；会超过当天预算的那一次；推广金不够、计划已经停了的。每一条都写原因。',
    'Clicks not charged: the same customer on the same store within 24 hours counts once; your owner’s and staff accounts; many stores in a minute, or many clicks from one network; more than 10 a day from one customer; the one that would go over the day’s budget; and any when the credit ran out or the campaign had stopped. Each says why.'],
})

// the third batch, its middle part (§18.5): search words and 到店服务 in the
// campaign, the estimate (TG30), the quality in points (TG24), the rules (TG28)
extend({
  'tg.pl.search': ['搜索', 'Search'],
  'tg.pl.search_hint': ['顾客搜的字包含你的词、或者是同一个词的翻译，就算命中', 'When what a customer searches holds your word, or the same word translated'],
  'tg.pl.services': ['到店服务', 'In-store services'],
  'tg.pl.services_hint': ['“到店服务”列表里，今天或明天约得到才出', 'In the in-store services list, when a time can be booked today or tomorrow'],
  'tg.pl.e_none': ['至少投一处：附近的店、搜索或到店服务', 'Choose at least one: stores nearby, search or in-store services'],
  'tg.pl.e_words': ['每个搜索词 1–40 个字、带一个出价，不能重复', 'Each search word is 1 to 40 characters with a bid, none twice'],
  'tg.w.c.term': ['搜索词', 'Search word'], 'tg.w.c.bid': ['出价', 'Bid'], 'tg.w.c.q': ['质量分', 'Quality'],
  'tg.w.c.avg': ['上周平均每次', 'Last week per click'], 'tg.w.c.clicks': ['上周点击', 'Last week clicks'], 'tg.w.c.state': ['状态', 'State'],
  'tg.w.s.ok': ['能用', 'Usable'], 'tg.w.s.review': ['等平台看', 'Waiting for the platform'], 'tg.w.s.refused': ['不能用', 'Not usable'],
  'tg.w.s.new': ['保存后定', 'Decided on saving'],
  'tg.w.why.brand': ['含别家商户的店名或品牌名', 'Holds another merchant’s store or brand name'],
  'tg.w.why.banned': ['平台不让买这个词', 'The platform keeps this word off'],
  'tg.w.why.platform': ['平台：{s}', 'The platform: {s}'],
  'tg.w.why.review': ['店里没有叫“{w}”的商品或分类，平台看过前不出广告、不扣钱', 'Nothing in your store is called “{w}”: no ads and no charge until the platform has looked'],
  'tg.w.alias': ['也命中：{s}', 'Also matches: {s}'],
  'tg.w.add': ['加搜索词', 'Add a search word'],
  'tg.w.ideas': ['建议（店里有这些）：', 'Ideas (you sell these):'],
  'tg.w.floor': ['搜索底价 {v}', 'Search floor {v}'],
  'tg.w.max': ['最多 {n} 个', 'Up to {n}'],
  'tg.w.remove': ['删掉', 'Remove'],
  'tg.w.placeholder': ['比如 奶茶', 'e.g. milk tea'],
  'tg.w.none': ['还没有搜索词', 'No search words yet'],
  'tg.w.rules': ['自己卖的东西（商品名、分类、店名、品牌名里有的）直接能用；含别家店名的不能买；其余平台先看。',
    'Words of what you sell (in your goods, categories, store or brand names) work at once; another store’s name cannot be bought; any other waits for the platform.'],
  'tg.e.TG_WORD_TWICE': ['搜索词“{w}”写了两次', 'The search word “{w}” is there twice'],
  'tg.e.TG_BID_OVER': ['出价不能超过每日预算', 'A bid cannot be more than the daily budget'],
  'tg.g.median': ['上周第一个推广位的点击价中位数 {v}', 'Last week’s middle price at the first ad place {v}'],
  'tg.g.no_median': ['上周这里还没有广告点击', 'No ad clicks here last week'],
  'tg.g.clicks': ['按这个出价预计每天 {lo}–{hi} 次点击', 'At this bid about {lo}–{hi} clicks a day'],
  'tg.g.short': ['出价 × 质量分不到底价，这里不会出；出高一点', 'Bid × quality is below the floor, so it would not show: bid higher'],
  'tg.g.title': ['按这个设置，预计每天', 'With these settings, a day'],
  'tg.g.c': ['点击', 'Clicks'], 'tg.g.s': ['花费', 'Spend'], 'tg.g.n': ['{lo}–{hi} 次', '{lo}–{hi}'],
  'tg.g.foot': ['按最近 {n} 天同城的广告点击重新算一遍估的，不保证；不超过每日预算。', 'Worked out again from the last {n} days of ad clicks in your city; not a promise, and never above the daily budget.'],
  'tg.q.title': ['质量分 {p}/10', 'Quality {p}/10'],
  'tg.q.of': ['看：', 'For:'],
  'tg.q.above': ['高于平均', 'Above average'], 'tg.q.avg': ['平均', 'Average'], 'tg.q.below': ['低于平均', 'Below average'],
  'tg.q.c_hint': ['点击率 {v}，城里 {a} → {c}', 'Click rate {v}, city {a} → {c}'],
  'tg.q.c_new': ['14 天里还没有数据，按 1.00 算', 'No data in the last 14 days yet: 1.00'],
  'tg.q.r': ['相关', 'Relevance'],
  'tg.q.r_goods': ['“{w}”在你的商品名里 → 1.20', '“{w}” is in your goods’ names → 1.20'],
  'tg.q.r_word': ['只靠搜索词或店名命中 → 1.00', 'Matched by the word or your name only → 1.00'],
  'tg.q.r_near': ['离顾客 2 公里内 1.10、5 公里内 1.00、更远 0.90；这里按 1.00 算', 'Within 2 km 1.10, 5 km 1.00, farther 0.90; 1.00 here'],
  'tg.q.sum': ['质量分 = {e} × {c} × {r} = {q}', 'Quality = {e} × {c} × {r} = {q}'],
  'tg.q.tip_e': ['提高评分：准时出餐、少出错、多请顾客评价', 'Raise your rating: on time, few mistakes, ask for reviews'],
  'tg.q.tip_c': ['清楚的头像和封面、好记的店名和招牌商品，顾客更愿意点', 'A clear photo and cover, a good name and best sellers get more clicks'],
  'tg.q.tip_r': ['买和自己卖的商品有关的词', 'Buy words of what you sell'],
  'tg.o.words': ['搜索 {n} 个词', 'Search: {n} words'],
  'tg.o.services_bid': ['到店服务 {v}', 'Services {v}'],
  'tg.cl.at_search': ['搜索“{w}” · 第 {n} 位', 'Search “{w}” · place {n}'],
  'tg.cl.at_services': ['到店服务 · 第 {n} 位', 'Services · place {n}'],
  'tg.t.rules': ['规则', 'Rules'],
  'tg.r.title': ['竞价推广的规则', 'How sponsored listings work'],
  'tg.r.intro': ['这些规则对所有商家一样：没有看不到的底价，也不按商家分别定价。改动最早 {n} 天后生效，生效前在这里和平台消息里通知；降底价可以马上生效。',
    'The rules are the same for every merchant: no floor you cannot see, no price set for one merchant. A change takes effect {n} days after it is made at the soonest, and you hear of it here and in platform messages before; a lower floor may take effect at once.'],
  'tg.r.where': ['推广位在哪', 'Where the ads go'],
  'tg.r.nearby': ['附近的店（综合排序和各分类）、到店服务：第 {s} 位……；第 k 个推广位要列表里至少有 5k 家店，广告不超过两成。',
    'Stores nearby (the default order and the categories) and in-store services: places {s}…; the k-th place needs 5k stores in the list, so ads are never more than a fifth.'],
  'tg.r.search': ['搜索：第 {s} 位……；第 k 个推广位要至少 k ÷ 0.3 个结果，广告不超过三成。',
    'Search: places {s}…; the k-th place needs k ÷ 0.3 results, so ads are never more than three in ten.'],
  'tg.r.not': ['顾客选了别的排序（距离近、评分高、配送费低）时不出；城市页、榜单不出；同一家店一页只出现一次，自然排名已经在推广位或更前面就不收钱。',
    'No ads when the customer sorts another way (nearest, best rated, lowest fee), nor on city pages and rankings; a store shows once a page, and is not charged where it already stands at or above the place by itself.'],
  'tg.r.floors': ['底价和最低每日预算', 'Floors and the least daily budget'],
  'tg.r.c.kind': ['位置', 'Place'], 'tg.r.c.floor': ['底价', 'Floor'], 'tg.r.c.min': ['每日预算最少', 'Least daily budget'], 'tg.r.c.coming': ['以后', 'Coming'],
  'tg.r.none': ['没定', 'Not set'],
  'tg.r.from': ['{d} 起底价 {f}，最少 {m}', 'From {d}: floor {f}, at least {m}'],
  'tg.r.rank': ['怎么排、扣多少', 'How ads rank and what a click costs'],
  'tg.r.rank_1': ['排名分 = 出价 × 质量分，排名分不到底价的不上。质量分 = 店铺体验 × 顾客爱点 × 相关，各在 0.80–1.20 之间；评分低于 3.5 的不出。',
    'Rank = bid × quality, and a rank below the floor does not show. Quality = store experience × click appeal × relevance, each between 0.80 and 1.20; a store rated below 3.5 does not show.'],
  'tg.r.rank_2': ['每次扣 = 下一名的排名分 ÷ 你的质量分，进到分再加 0.01；不超过出价、不低于底价；后面没人就扣底价。同一个商户的几个品牌不互相抬价。',
    'A click costs the next one’s rank ÷ your quality, rounded up to the cent, plus 0.01; never above your bid nor below the floor; with nobody next, the floor. A merchant’s brands never raise each other’s price.'],
  'tg.r.rank_3': ['顾客爱点 = 最近 {d} 天这个位置的点击率和同城平均比（同城不到 {n} 次曝光用全国的），每天算一次；相关：搜索时商品名里有搜的字 1.20，其余 1.00；附近的店和到店服务按距离，2 公里内 1.10、5 公里内 1.00、更远 0.90。',
    'Click appeal = your click rate at the place over the last {d} days against your city’s (the country’s when the city had fewer than {n} views), worked out once a day. Relevance: in a search 1.20 when your goods’ names hold the words, else 1.00; nearby and in-store services by distance, within 2 km 1.10, 5 km 1.00, farther 0.90.'],
  'tg.r.free': ['哪些点击不收钱', 'Clicks not charged'],
  'tg.r.free_1': ['同一个顾客 24 小时内点同一家只算第一次；本店店主、店员的账号点的；一个人一分钟超过 {m} 次、同一个网络十分钟超过 {t} 次以后的；一个顾客一天最多算 {d} 次；会超过当天预算的那一次；推广金不够、计划已经停了的；展示 {k} 分钟以后才点的。每一条都在点击明细里写原因。',
    'The same customer on the same store within 24 hours counts once; your owner’s and staff accounts; after {m} a minute from one person or {t} in ten minutes from one network; more than {d} a day from one customer; the one that would go over the day’s budget; any when the credit ran out or the campaign had stopped; and a click {k} minutes or more after the card was shown. Each says why under Clicks.'],
  'tg.r.words': ['搜索词', 'Search words'],
  'tg.r.words_1': ['一个计划最多 {n} 个词。自己卖的东西（商品名、分类、店名、品牌名里有的）直接能用；含别家商户店名或品牌名的、平台不让买的词不能用；其余平台看过才出。',
    'Up to {n} words a campaign. Words of what you sell (in your goods, categories, store or brand names) work at once; words holding another merchant’s store or brand name, or kept off by the platform, cannot be used; any other shows once the platform has looked.'],
  'tg.r.log': ['规则更新记录', 'Rule changes'],
  'tg.r.c.when': ['改的时间', 'Changed'], 'tg.r.c.who': ['谁', 'Who'], 'tg.r.c.what': ['改了什么', 'What'], 'tg.r.c.start': ['哪天生效', 'Takes effect'], 'tg.r.c.why': ['说明', 'Note'],
  'tg.r.what': ['{k}：底价 {f}，每日预算最少 {m}', '{k}: floor {f}, least daily budget {m}'],
  'tg.r.by': ['平台', 'The platform'],
  'tg.r.log_none': ['还没有改过', 'No changes yet'],
})

// the third batch, its last part (§18.6): the numbers and the month's bill,
// appealing a click, being kept off
extend({
  'tg.t.data': ['数据', 'Numbers'],
  'tg.d.days': ['最近 {n} 天', 'Last {n} days'], 'tg.d.from': ['从', 'From'], 'tg.d.to': ['到', 'To'],
  'tg.d.by_day': ['按天', 'By day'], 'tg.d.by_place': ['按位置', 'By place'],
  'tg.d.by_channel': ['按频道', 'By channel'], 'tg.d.by_item': ['按条目', 'By listing'], 'tg.d.ch_all': ['全部频道', 'All channels'],
  'tg.d.c.channel': ['频道', 'Channel'], 'tg.d.c.item': ['条目', 'Listing'], 'tg.d.c.asks': ['带来的咨询', 'Asks brought'],
  'tg.d.c.per_ask': ['每个咨询花了', 'Per ask'],
  'tg.d.ask.chat': ['聊一聊 {n}', 'Chats {n}'], 'tg.d.ask.phone': ['看电话 {n}', 'Numbers seen {n}'], 'tg.d.ask.viewing': ['约看房 {n}', 'Visits asked {n}'],
  'tg.d.ask.ask': ['站内咨询 {n}', 'Questions {n}'], 'tg.d.ask.apply': ['投递 {n}', 'Applications {n}'],
  'tg.d.mall_row': ['商城（不分条目）', 'Mall (no listings)'], 'tg.d.gone': ['（已删除）', '(deleted)'],
  'tg.d.how_asks': ['“带来的咨询”：登录的人点了你的房源、黄页、职位的广告（收不收钱都算）以后 24 小时内在这一条上第一次聊一聊、看电话、约看房、站内咨询或投递，算一个；同一个人同一条只算一次，种类按第一次。每个咨询花了多少 = 花费 ÷ 咨询数。看不到是谁，也不按它收钱。',
    'Asks brought: a signed-in person who clicked the ad of your home, directory entry or job (charged or not) and, within 24 hours, first chats about it, looks at its number, asks to see it, asks a question or applies on it counts once; one person and one listing count once, by their first ask. Per ask = spent ÷ asks. Who it was is never shown, and nothing is charged by it.'],
  'tg.d.export': ['导出 Excel', 'Export to Excel'],
  'tg.d.c.day': ['日期', 'Day'], 'tg.d.c.place': ['位置', 'Place'], 'tg.d.c.shows': ['曝光', 'Views'], 'tg.d.c.clicks': ['点击', 'Clicks'],
  'tg.d.c.paid': ['收费点击', 'Paid clicks'], 'tg.d.c.spent': ['花费', 'Spent'], 'tg.d.c.avg': ['平均每次', 'Per click'],
  'tg.d.c.orders': ['带来的订单', 'Orders brought'], 'tg.d.c.amount': ['订单金额', 'Order amount'], 'tg.d.c.return': ['投入产出比', 'Return'],
  'tg.d.total': ['合计', 'Total'],
  'tg.d.nearby': ['附近的店', 'Stores nearby'], 'tg.d.search': ['搜索“{w}”', 'Search “{w}”'], 'tg.d.services': ['到店服务', 'In-store services'],
  'tg.d.none': ['这几天没有广告的数据。', 'No ad numbers for these days.'],
  'tg.d.how': ['花费只算收了钱、没退回的点击。“带来的订单”：登录的顾客点了你这个品牌的广告（收不收钱都算）以后 24 小时内在这个品牌下的商城单，被拒、取消的不算，一张单只算给它之前最近的那次点击；没登录的点击不知道是谁下的单，不算。投入产出比 = 订单金额 ÷ 花费。只用来看效果，不按它收钱。',
    'Spent counts only the clicks charged and not given back. Orders brought: mall orders of this brand by a signed-in customer within 24 hours after they clicked its ad (charged or not); refused or cancelled orders do not count, and an order goes to the last click before it. Clicks of people not signed in bring none, since who ordered is not known. Return = order amount ÷ spent. Only to see how the ads do: nothing is charged by it.'],
  'tg.d.e_range': ['最多一次看 {n} 天，开始不能晚于结束', 'At most {n} days at once, the start not after the end'],
  'tg.bl.title': ['月账单', 'Monthly bill'],
  'tg.bl.month': ['月份', 'Month'],
  'tg.bl.c.taken': ['扣的', 'Taken'], 'tg.bl.c.back': ['退回的', 'Given back'], 'tg.bl.c.spent': ['实际花费', 'Spent'], 'tg.bl.c.brand': ['品牌', 'Brand'],
  'tg.bl.c.channel': ['频道', 'Channel'],
  'tg.bl.open': ['本月还没结束，数字还会变。', 'The month is not over yet: the numbers may still change.'],
  'tg.bl.none': ['这个月没有广告。', 'No ads this month.'],
  'tg.bl.how': ['扣的 = 当天收费点击的价格合计；后来退回的算在点击那天。实际花费 = 扣的 − 退回的，就是推广金里这个月的点击费。税和正式发票等平台公司主体定了再加。',
    'Taken = the day’s charged clicks; one given back later counts on the day of the click. Spent = taken − given back: the month’s click fees from your ads credit. Tax and formal invoices come once the platform’s company is settled.'],
  'tg.ap.open': ['申诉', 'Appeal'],
  'tg.ap.title': ['申诉这次点击（{v}）', 'Appeal this click ({v})'],
  'tg.ap.hint': ['觉得这次点击不该收钱（比如同一个人连点、明显是刷的），写清楚为什么。平台核实以后退回到推广金，不还当天的预算。收了钱的点击 {n} 天内能申诉，一次点击一次。',
    'If this click should not have been charged (one person clicking again and again, or plainly fake), say why. Once the platform checks it, the price goes back into your ads credit; the day’s budget does not come back. A charged click may be appealed within {n} days, once.'],
  'tg.ap.why': ['为什么（2–200 字）', 'Why (2 to 200 characters)'],
  'tg.ap.send': ['提交申诉', 'Send the appeal'],
  'tg.ap.sent': ['已提交，平台处理以后在这一行看结果。', 'Sent: the platform’s answer shows on this row.'],
  'tg.ap.st.asked': ['申诉中', 'Appealed'], 'tg.ap.st.backed': ['申诉通过，已退回：{s}', 'Appeal let through, given back: {s}'],
  'tg.ap.st.refused': ['申诉没通过：{s}', 'Appeal declined: {s}'],
  'tg.ap.e_why': ['写一下为什么（至少 2 个字）', 'Say why (2 characters or more)'],
  'tg.e.TG_APPEALED': ['这次点击已经申诉过了', 'This click was appealed already'],
  'tg.e.TG_APPEAL_LATE': ['点击超过 30 天，不能申诉了', 'The click is more than 30 days old and cannot be appealed'],
  'tg.e.TG_NOT_PAID': ['这次点击没收钱，或者已经退回了', 'This click was not charged, or was given back already'],
  'tg.s.blocked': ['平台禁投', 'Kept off by the platform'],
  'tg.n.blocked': ['平台暂停了你的竞价推广：{s}。期间广告不出、不扣钱，计划和推广金都留着。', 'The platform has kept your sponsored listings off: {s}. Meanwhile no ads show and nothing is charged; your campaigns and credit stay.'],
  'tg.n.blocked_until': ['平台暂停了你的竞价推广到 {d}：{s}。期间广告不出、不扣钱，计划和推广金都留着。', 'The platform has kept your sponsored listings off until {d}: {s}. Meanwhile no ads show and nothing is charged; your campaigns and credit stay.'],
})
