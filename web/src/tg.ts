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
// ---- the ads (the second batch, §18.2) ----
export type TgKind = 'nearby' | 'search' | 'services'
export interface TgFloor {
  id: number; country_code: string; kind: TgKind; currency: string; floor: number; min_daily: number; starts_at: string; note: string; by?: string; created_at: string
}
export interface TgPlan {
  id: number; merchant_id: number; merchant_name?: string; branch_id: number; branch_name?: string; brand_id: number; brand_name: string; currency: string
  daily_budget: number; hours: string[][]; active: boolean; paused: boolean; pause_note: string; paused_at?: string; nearby_bid: number
  created_at: string; updated_at: string
  // the store's day so far: spent, clicks (all), paid (charged and not given back), shows; stopped: the budget is spent
  day: string; spent: number; clicks: number; paid: number; shows: number; stopped: boolean
}
// e: the brand's part of the quality, in hundredths; 0 below 3.5, when it cannot show
export interface TgBrandPlan { brand_id: number; brand_name: string; rating: number | null; rating_made: boolean; e: number; chain: boolean; plan: TgPlan | null }
export interface TgPlansPage {
  currency: string; timezone: string; country: string; on: boolean; available: number
  floor: TgFloor | null; coming: TgFloor | null; brands: TgBrandPlan[]
}
export interface TgPlanInput { active: boolean; daily_budget: number; nearby_bid: number; hours: string[][] }
export const TG_REASONS = ['again', 'staff', 'fast', 'net', 'day_cap', 'budget', 'short', 'off'] as const
// a click as the merchant reads it, never who clicked; the platform sees the viewer's and the network's hashes
export interface TgClick {
  id: number; plan_id: number; brand_id: number; brand_name: string; branch_id: number; merchant_name?: string; currency: string
  kind: TgKind; term: string; slot: number; bid: number; e: number; c: number; r: number; quality: number; next_score: number | null
  floor: number; price: number; charged: boolean; reason: string; booked: boolean; backed_at?: string; back_note: string; day: string; at: string
  viewer?: string; net?: string
}
export interface TgClickList { clicks: TgClick[]; more: boolean }
export interface TgCountry { country_code: string; currency: string; enabled: boolean; floors: TgFloor[]; coming: TgFloor[] }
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
  'tg.o.chain': ['连锁品牌的推广计划跟总部后台一起开放', 'Chain brands get their campaign with the head office pages'],
  'tg.s.on': ['投放中', 'Running'], 'tg.s.off': ['已关', 'Off'], 'tg.s.paused': ['平台暂停', 'Paused by the platform'],
  'tg.s.stopped': ['今天预算花完', 'Budget spent today'], 'tg.s.short': ['推广金不够', 'Out of credit'], 'tg.s.low_rating': ['评分低于 3.5，不出', 'Rated below 3.5: not shown'],
  'tg.s.country_off': ['平台还没开放', 'Not open yet'], 'tg.s.none': ['没开', 'None'],
  'tg.o.notes': ['提醒', 'Reminders'], 'tg.n.none': ['没有要注意的。', 'Nothing to look at.'],
  'tg.n.short': ['推广金只剩 {v}，不够付一次点击，推广已经停了；充值以后自动接着投。', 'Ads credit is down to {v}, not enough for one click: the ads stopped, and go on by themselves once you top up.'],
  'tg.n.low': ['推广金还剩 {v}，不到三天的预算（每天合计 {b}）。', 'Ads credit is down to {v}, less than three days of your budgets ({b} a day together).'],
  'tg.n.paused': ['平台暂停了“{b}”的推广：{s}', 'The platform paused the ads of “{b}”: {s}'],
  'tg.n.stopped': ['“{b}”今天的预算花完了，明天接着投；想今天接着投就调高预算。', '“{b}” spent its budget for today and goes on tomorrow; raise the budget to go on today.'],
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
  'tg.pl.later': ['搜索、到店服务的推广下一步开放', 'Search and in-store services come next'],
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
  'tg.pl.q_e': ['店铺体验', 'Store experience'], 'tg.pl.q_c': ['顾客爱点', 'Click appeal'], 'tg.pl.q_r': ['离顾客多远', 'Distance'],
  'tg.pl.q_e_hint': ['评分 {v} → {e}', 'Rated {v} → {e}'], 'tg.pl.q_e_made': ['评价还少，按 1.00 算', 'Few reviews yet: 1.00'],
  'tg.pl.q_e_low': ['评分低于 3.5，广告不出', 'Rated below 3.5: not shown'],
  'tg.pl.q_c_hint': ['先一律 1.00', '1.00 for everyone for now'],
  'tg.pl.q_r_hint': ['2 公里内 1.10，5 公里内 1.00，更远 0.90', 'Within 2 km 1.10, 5 km 1.00, farther 0.90'],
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
  'tg.e.TG_CHAIN_LATER': ['连锁品牌的推广计划跟总部后台一起开放', 'Chain brands get their campaign with the head office pages'],
  'tg.e.TG_CURRENCY': ['门店换了币种，这个计划不能再改；先关掉它', 'The store changed its currency, so this campaign cannot change: turn it off'],
  'tg.cl.brand_all': ['所有品牌', 'All brands'], 'tg.cl.day': ['日期', 'Day'],
  'tg.cl.all': ['全部 {n}', 'All {n}'], 'tg.cl.paid': ['收费 {n}', 'Charged {n}'], 'tg.cl.free': ['不收钱 {n}', 'Not charged {n}'],
  'tg.cl.c.where': ['位置', 'Where'], 'tg.cl.c.bid': ['出价', 'Bid'], 'tg.cl.c.q': ['质量分（体验 × 爱点 × 距离）', 'Quality (experience × appeal × distance)'],
  'tg.cl.c.next': ['下一名排名分', 'Next rank'], 'tg.cl.c.floor': ['底价', 'Floor'], 'tg.cl.c.price': ['扣了', 'Charged'], 'tg.cl.c.how': ['怎么算的 / 为什么不收', 'How / why not'],
  'tg.cl.at': ['附近的店 · 第 {n} 位', 'Nearby · place {n}'],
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
