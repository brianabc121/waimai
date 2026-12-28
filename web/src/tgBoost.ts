// A person's own ads (docs/LISTING_ADS_DESIGN.md §7.2, §8.2, §9.2, 效果图 04):
// 推一推 on a home, a directory entry, a thing for sale or a job of theirs, and the
// 个人推广金 it is paid from. What the pages ask the server and their words;
// nothing here works out a price (the server's TgBoostOffer and the clicks
// it charged say what is what). Texts are [zh, en], the prefix is tb.; the
// other languages are in locales/.
import { ApiError, get, newKey, post, put } from './api'
import { sendFile } from './directUpload'
import { extend, money, t } from './i18n'

export type BoostKind = 'house' | 'yp' | 'market' | 'job'
export interface TgcWallet { currency: string; available: number; balance: number; pending: number; paid_in: number; spent: number; paid_back: number }
export interface TgcLine { id: number; journal_id: number; kind: string; amount: number; after: number; note: string; at: string; of: number }
export interface TgcTopup {
  id: number; currency: string; amount: number; account_id: number; method: string; paid_at: string; ref_tail: string; payer_tail: string
  note: string; status: 'submitted' | 'confirmed' | 'rejected' | 'withdrawn' | 'revoked'; confirmed?: number; decided_at?: string
  decide_note: string; created_at: string
}
export interface TgcRefund {
  id: number; currency: string; amount: number; payer_tail: string; note: string; status: 'asked' | 'paid' | 'rejected' | 'withdrawn' | 'revoked'
  paid?: number; paid_on?: string; transfer_ref: string; decide_note: string; created_at: string
}
export interface TgcLimits { currency: string; topup_min: number; topup_max: number; cap: number; min_daily: number }
export interface PayAccount { id: number; currency: string; title: string; holder: string; account_no: string; note: string; qr: boolean }
export interface TgcPage {
  currency: string; wallets: TgcWallet[]; lines: TgcLine[]; lines_more: boolean; currencies: string[]
  topups: { topups: TgcTopup[]; more: boolean; waiting: number }; refunds: { refunds: TgcRefund[]; more: boolean; waiting: number }
  limits: TgcLimits | null; accounts: PayAccount[]; payer_tail: string
}
export interface TgMiss { item: string; points: number }
export interface BoostTarget {
  target_kind: BoostKind; target_id: number; ref: string; title: string; channel: string; kind: string; country: string; currency: string
  complete: { score: number; missing: TgMiss[] | null } | null; why: string[]
}
export interface TgBoost {
  id: number; channel: string; target_kind: BoostKind; target_id: number; ref: string; title: string; kind: string; currency: string
  daily: number; days: number; bid: number; suggested: number; starts_at: string; ends_at: string; status: 'on' | 'stopped' | 'ended'
  stopped_at?: string; stopped_by?: string; stop_note?: string; created_at: string
  today: number; spent: number; clicks: number; shows: number
  // the asks its clicks brought (TG99) and spent ÷ them, the server's
  asks?: number; per_ask?: number | null
}
// a person's month of 个人推广金 (§9.2): the book (before + every line = after) and the clicks, a row a day and 推一推
export interface TgcBillBook {
  before: number; paid: number; pay_revoked: number; charged: number; back: number; refunded: number; refund_revoked: number; after: number; journals: number
}
export interface TgcBillRow { day: string; boost_id: number; channel: string; title: string; shows: number; clicks: number; paid: number; taken: number; back: number; spent: number }
export interface TgcBill { month: string; currency: string; timezone: string; open: boolean; book: TgcBillBook; rows: TgcBillRow[]; total: TgcBillRow }
export interface BoostOffer {
  target: BoostTarget; floor: number; suggested: number; min_daily: number; days: number[]; available: number
  on?: TgBoost; count: number; most: number
}
export interface TgcClick {
  id: number; boost_id: number; channel: string; kind: string; title: string; currency: string; slot: number; bid: number
  quality: number; next_score: number | null; floor: number; price: number; charged: boolean; reason: string; booked: boolean
  backed_at?: string; back_note: string; day: string; at: string; can_appeal: boolean
  appeal?: { id: number; status: string; note: string; answer: string }
}

const C = '/customer/tg'
export const myTgc = (currency = '') => get<TgcPage>(`${C}/wallet${currency ? '?currency=' + currency : ''}`)
// the next page of the book, the top-ups or the pay-backs, after the row with that id
export const moreTgc = (currency: string, before: { lines?: number; topups?: number; refunds?: number }) =>
  get<TgcPage>(`${C}/wallet?` + new URLSearchParams({ currency, ...Object.fromEntries(Object.entries(before).filter(([, v]) => v).map(([k, v]) => [k + '_before', String(v)])) }))
export const addTgcProof = (photo: Blob) => sendFile<{ id: number }>(`${C}/files`, 'tgc_proof', photo)
export interface TopupIn { amount: number; account_id: number; paid_at: string; ref_tail: string; payer: string; proof_id: number; note: string }
export const sendTopup = (body: TopupIn, key: string) => post<{ topup: TgcTopup }>(`${C}/topups`, body, { 'Idempotency-Key': key })
export const withdrawTopup = (id: number) => post(`${C}/topups/${id}/withdraw`, undefined, { 'Idempotency-Key': newKey() })
export const askRefund = (currency: string, note: string) => post<{ refund: TgcRefund }>(`${C}/refunds`, { currency, note }, { 'Idempotency-Key': newKey() })
export const withdrawRefund = (id: number) => post(`${C}/refunds/${id}/withdraw`, undefined, { 'Idempotency-Key': newKey() })
export const myBoosts = (before = 0) => get<{ boosts: TgBoost[]; more: boolean }>(`${C}/boosts${before ? '?before=' + before : ''}`)
export const boostOffer = (kind: BoostKind, ref: string) => get<BoostOffer>(`${C}/boosts/offer?target_kind=${kind}&ref=${encodeURIComponent(ref)}`)
export interface BoostIn { target_kind: BoostKind; ref: string; daily: number; days: number; bid: number }
export const startBoost = (b: BoostIn, key: string) => post<{ boost: TgBoost }>(`${C}/boosts`, b, { 'Idempotency-Key': key })
export const changeBoost = (id: number, daily: number, bid: number) => put<{ boost: TgBoost }>(`${C}/boosts/${id}`, { daily, bid })
export const stopBoost = (id: number) => post<{ boost: TgBoost }>(`${C}/boosts/${id}/stop`, undefined, { 'Idempotency-Key': newKey() })
export const myClicks = (boost = 0, before = 0) =>
  get<{ clicks: TgcClick[]; more: boolean }>(`${C}/clicks?` + new URLSearchParams({ ...(boost ? { boost_id: String(boost) } : {}), ...(before ? { before: String(before) } : {}) }))
export const myBill = (currency: string, month: string) => get<TgcBill>(`${C}/bill?` + new URLSearchParams({ currency, ...(month ? { month } : {}) }))
export const appealClick = (id: number, note: string) => post<{ click: TgcClick }>(`${C}/clicks/${id}/appeal`, { note }, { 'Idempotency-Key': newKey() })

// the page of 推一推 for a listing, from 我的闲置 / 我的房源 / 我的黄页 / 我的招聘
export const boostTo = (kind: BoostKind, ref: string | number) => `/me/promote/boost?kind=${kind}&ref=${encodeURIComponent(String(ref))}`
export const boostKey = (kind: string, ref: string | number) => `${kind}:${ref}`
// the 推一推 on now, by listing: for the lists of one's own listings
export async function boostsOn(): Promise<Map<string, TgBoost>> {
  const out = new Map<string, TgBoost>()
  try {
    for (const b of (await myBoosts()).boosts) if (b.status === 'on') out.set(boostKey(b.target_kind, b.ref), b)
  } catch { /* the list shows without them */ }
  return out
}
export const daysLeft = (b: TgBoost) => Math.max(0, Math.ceil((new Date(b.ends_at).getTime() - Date.now()) / 86400000))
// "推广中 · 还剩 2 天 · 今天 ₱18.40 / ₱50.00"
export const boostLine = (b: TgBoost) => t('tb.on_line', { n: daysLeft(b), v: money(b.today, b.currency), d: money(b.daily, b.currency) })
// what keeps a listing from 推一推, in words
export const whyText = (w: string) => t('tb.why.' + w)
export const missText = (m: TgMiss[] | null) => (m ?? []).map(x => `${t('tb.m.' + x.item)} +${x.points}`).join(' · ')

export function tbError(e: unknown): string {
  if (!(e instanceof ApiError)) return (e as Error)?.message ?? String(e)
  const d = (e.details ?? {}) as Record<string, any>
  const cur = typeof d.currency === 'string' ? d.currency : ''
  switch (e.code) {
    case 'TG_BOOST_NOT_OK': return t('tb.e.not_ok', { s: (Array.isArray(d.why) ? d.why : []).map(whyText).join('；') })
    case 'TG_DAILY_LOW': return t('tb.e.daily_low', { v: money(Number(d.least ?? 0), cur || 'PHP') })
    case 'TG_BID_LOW': return t('tb.e.bid_low', { v: money(Number(d.floor ?? 0), cur || 'PHP') })
    case 'TG_SHORT': case 'TG_REFUND_OVER': return t('tb.e.short', { v: money(Number(d.most ?? 0), cur || 'PHP') })
    case 'TGC_TOPUP_LIMIT': return t('tb.e.topup_limit', { a: money(Number(d.min ?? 0), cur || 'PHP'), b: money(Number(d.max ?? 0), cur || 'PHP') })
    case 'TGC_CAP': return t('tb.e.cap', { v: money(Number(d.cap ?? 0), cur || 'PHP') })
    case 'PHONE_NOT_VERIFIED': case 'TG_BOOST_ON': case 'TG_BOOST_MOST': case 'TG_BOOST_OFF': case 'TG_REFUND_WAITING': case 'TGC_NO_PAYER':
    case 'TG_SHOT_USED': case 'TG_TOPUP_DECIDED': case 'TG_REFUND_DECIDED': case 'TG_APPEALED': case 'TG_APPEAL_LATE': case 'TG_APPEAL_DECIDED':
    case 'TG_NOT_PAID': case 'NOT_FOUND': case 'FEE_PAY_ACCOUNT':
      return t('tb.e.' + e.code)
  }
  return e.message
}

extend({
  'tb.title': ['我的推广', 'My promotions'],
  'tb.intro': ['只用来推一推：先充后用、用完就停、随时能退', 'Only for promoting your own posts: top up first, it stops when used up, take it back any time'],
  'tb.avail': ['个人推广金 · 可用', 'Promotion credit · available'],
  'tb.pending': ['其中 {v} 是这一小时还没记账的点击，整点记账', '{v} of it is clicks of this hour, booked on the hour'],
  'tb.topup': ['充值', 'Top up'],
  'tb.refund': ['申请退回', 'Ask for it back'],
  'tb.t.boosts': ['推一推', 'Promotions'], 'tb.t.lines': ['记录', 'Records'], 'tb.t.clicks': ['点击明细', 'Clicks'], 'tb.t.rules': ['规则', 'Rules'],
  'tb.none': ['还没有推过。到“我的闲置”“我的房源”“我的黄页”“我的招聘”点“推一推”。', 'Nothing promoted yet. Tap “Promote” in My listings, My homes, My directory or My hiring.'],
  'tb.go_listings': ['我的闲置', 'My listings'], 'tb.go_homes': ['我的房源', 'My homes'], 'tb.go_yp': ['我的黄页', 'My directory'], 'tb.go_hiring': ['我的招聘', 'My hiring'],
  'tb.st.on': ['推广中', 'On'], 'tb.st.stopped': ['已停', 'Stopped'], 'tb.st.ended': ['推完了', 'Ended'],
  'tb.on_line': ['推广中 · 还剩 {n} 天 · 今天 {v} / {d}', 'On · {n} days left · today {v} / {d}'],
  'tb.stats': ['曝光 {s} · 点击 {c} · 花了 {v}', '{s} views · {c} clicks · {v} spent'],
  'tb.asks': ['带来的咨询 {n} · 每个咨询花了 {v}', '{n} asks brought · {v} an ask'],
  'tb.asks_job': ['带来的投递 {n} · 每个投递花了 {v}', '{n} applications brought · {v} an application'],
  'tb.asks_none': ['还没有带来咨询', 'No asks brought yet'],
  'tb.t.bill': ['月账单', 'Monthly bill'],
  'tb.bl.month': ['月份', 'Month'],
  'tb.bl.before': ['月初', 'At the start'], 'tb.bl.after': ['月末', 'At the end'], 'tb.bl.after_now': ['现在', 'Now'],
  'tb.bl.paid': ['充值到账', 'Top-ups confirmed'], 'tb.bl.pay_revoked': ['撤销的充值', 'Top-ups revoked'],
  'tb.bl.charged': ['点击费（整点记账）', 'Click fees (booked on the hour)'], 'tb.bl.back': ['退回的点击', 'Clicks given back'],
  'tb.bl.refunded': ['退回给你', 'Paid back to you'], 'tb.bl.refund_revoked': ['退回没成功、回到推广金', 'Payments back that bounced'],
  'tb.bl.journals': ['这个月 {n} 笔记录', '{n} records this month'],
  'tb.bl.row': ['点击 {c} · 收费 {p}', '{c} clicks · {p} charged'],
  'tb.bl.taken_back': ['收了 {a} · 退回 {b}', 'taken {a} · back {b}'],
  'tb.bl.total': ['合计', 'Total'], 'tb.bl.none': ['这个月没有点击。', 'No clicks this month.'],
  'tb.bl.open': ['这个月还没结束，数字还会变。', 'The month is not over yet: the numbers may still change.'],
  'tb.bl.how': ['上半是个人推广金的账：月初 + 充值 − 撤销的充值 − 点击费 + 退回的点击 − 退回给你 + 退回没成功的 = 月末。下半是每天的点击；收费点击在下一个小时整点记账，所以月底最后一小时的点击算在下个月的账上。日子按推一推所在地的时间（{z}）。',
    'Above, the book of your credit: start + top-ups − revoked − click fees + clicks given back − paid back + bounced = end. Below, each day’s clicks; a charged click is booked on the next hour, so the month’s last hour of clicks is in next month’s book. Days are by the place of your promotion ({z}).'],
  'tb.per': ['每天最多 {d} × {n} 天 · 出价 {b}', 'Up to {d} a day × {n} days · bid {b}'],
  'tb.stopped_gone': ['这一条已经不在了（删除、下架、成交或招满），推一推停了；没花的还在个人推广金里', 'It is not up any more (deleted, taken down, sold or filled), so its promotion stopped; what was not spent is still in your credit'],
  'tb.stopped_by': ['平台暂停：{s}', 'Paused by the platform: {s}'],
  'tb.ch.homes': ['房屋', 'Homes'], 'tb.ch.yp': ['黄页', 'Directory'], 'tb.ch.market': ['二手', 'Second-hand'], 'tb.ch.jobs': ['招聘', 'Jobs'],
  'tb.l.tgc_pay': ['充值', 'Top-up'], 'tb.l.tgc_pay_revoke': ['平台撤销充值', 'Top-up revoked by the platform'], 'tb.l.tgc_refund': ['退回', 'Paid back'],
  'tb.l.tgc_refund_revoke': ['平台撤销退回', 'Pay-back revoked by the platform'], 'tb.l.tgc_charge': ['点击费', 'Clicks'], 'tb.l.tgc_click_back': ['无效点击退回', 'Click given back'],
  'tb.after': ['余 {v}', 'Left {v}'],
  'tb.lines_none': ['还没有记录', 'No records yet'],
  'tb.tp.st.submitted': ['等平台确认', 'Waiting for the platform'], 'tb.tp.st.confirmed': ['已到账', 'Arrived'], 'tb.tp.st.rejected': ['平台驳回', 'Turned down'],
  'tb.tp.st.withdrawn': ['已撤回', 'Taken back'], 'tb.tp.st.revoked': ['平台撤销', 'Revoked'],
  'tb.tp.line': ['充值 {v} · {w} •••• {p}', 'Top-up {v} · {w} •••• {p}'],
  'tb.rf.st.asked': ['等平台转回', 'Waiting for the platform'], 'tb.rf.st.paid': ['已转回', 'Paid back'], 'tb.rf.st.rejected': ['平台驳回', 'Turned down'],
  'tb.rf.st.withdrawn': ['已撤回', 'Taken back'], 'tb.rf.st.revoked': ['平台撤销', 'Revoked'],
  'tb.rf.line': ['申请退回 {v} · 转回 •••• {p}', 'Back {v} · to •••• {p}'],
  'tb.withdraw': ['撤回', 'Take back'], 'tb.more': ['更多', 'More'],
  'tb.not_shop': ['个人推广金不能买东西、不能转给别人，和店铺余额、储值不通；不过期。', 'Promotion credit cannot buy anything or go to anyone else, and is apart from store balances and stored value; it does not expire.'],
  'tb.rf.ask': ['把可用的 {v} 全部退回到你付款的账户 •••• {p}？推一推会全部停下，要重新开。', 'Pay back all {v} available to the account you paid from, •••• {p}? Every promotion stops; start them again later.'],
  'tb.rf.none': ['没有能退的', 'Nothing to pay back'],
  'tb.rf.sent': ['已申请，平台转回后记账', 'Asked: it is booked once the platform pays it back'],
  'tb.ck.none': ['还没有点击', 'No clicks yet'],
  'tb.ck.line': ['第 {s} 位 · 出价 {b} · 质量分 {q} · 底价 {f}', 'Place {s} · bid {b} · quality {q} · floor {f}'],
  'tb.ck.free': ['不收钱：{s}', 'Not charged: {s}'],
  'tb.ck.r.self': ['自己点的', 'your own'], 'tb.ck.r.again': ['同一个人 24 小时内又点', 'the same person again within 24 hours'],
  'tb.ck.r.fast': ['点得太快', 'too fast'], 'tb.ck.r.net': ['同一个网络点得太多', 'too many from one network'],
  'tb.ck.r.day_cap': ['这个人今天点得太多', 'too many from this person today'], 'tb.ck.r.budget': ['超过每天最多', 'over the day’s most'],
  'tb.ck.r.total': ['超过一共最多', 'over the total'], 'tb.ck.r.short': ['推广金不够', 'not enough credit'], 'tb.ck.r.off': ['推一推已经停了', 'the promotion had stopped'],
  'tb.ck.back': ['已退回：{s}', 'Given back: {s}'],
  'tb.ck.appeal': ['申诉', 'Appeal'],
  'tb.ck.appeal_ask': ['为什么这次点击不该收钱？（30 天内能申诉一次）', 'Why should this click not be charged? (once, within 30 days)'],
  'tb.ck.ap.asked': ['申诉中', 'Appealed'], 'tb.ck.ap.backed': ['申诉通过，已退回', 'Appeal granted, given back'], 'tb.ck.ap.refused': ['申诉驳回：{s}', 'Appeal turned down: {s}'],
  'tb.rules_1': ['广告只出现在房屋“最新”、黄页“离我近”和搜索、二手和招聘的“附近”和搜索里，每页不超过两成（搜索三成），一个人一页最多一条。', 'Ads appear only in homes by newest, the directory by distance and its search, and second-hand and jobs nearby and their search; at most one in five on a page (three in ten in a search), one per person.'],
  'tb.rules_2': ['排名分 = 出价 × 质量分；质量分看信息完整度、点的人多不多、离看的人多远。完整度不到 40 分不能推。', 'Rank = bid × quality; quality is how complete the post is, how often people tap it and how far it is. Under 40 points complete it cannot be promoted.'],
  'tb.rules_3': ['点了才收钱，每次只扣刚好赢过下一名的钱，不超过你的出价；一天不超过每天最多，一共不超过每天 × 天数。', 'You pay only for clicks, just enough to beat the next one and never more than your bid; never more than the day’s most, nor the days × that in all.'],
  'tb.rules_4': ['自己点的、同一个人 24 小时内再点、点得太快或太多的不收钱；收了的 30 天内能申诉一次。', 'Your own clicks, the same person within 24 hours, and clicks too fast or too many are free; a charged click can be appealed once within 30 days.'],
  'tb.rules_5': ['同时最多推 5 条；推广不改发布时间和到期时间，不让过期的信息续命。', 'At most 5 at once; promoting does not change when a post was put up or ends.'],
  // 推一推
  'tb.b.title': ['推一推', 'Promote'],
  'tb.b.go': ['推一推', 'Promote'],
  'tb.b.preview': ['顾客看到的样子', 'What people see'],
  'tb.b.preview_hint': ['普通的卡片加“广告 ⓘ”，内容一个字不改', 'The usual card with “Ad ⓘ”; not a word changed'],
  'tb.b.complete': ['{n} 分 信息完整度', '{n} points complete'],
  'tb.b.complete_hint': ['90 分以上排得更前、每次扣得更少', '90 points or more rank higher and pay less a click'],
  'tb.b.cannot': ['现在不能推', 'Cannot be promoted now'],
  'tb.b.fix': ['去补全', 'Fill it in'],
  'tb.b.daily': ['每天最多花', 'The most a day'],
  'tb.b.days': ['推几天', 'For how many days'],
  'tb.b.day_n': ['{n} 天', '{n} days'],
  'tb.b.own': ['自己填', 'Other'],
  'tb.b.bid': ['每次点击最多出', 'The most a click'],
  'tb.b.bid_own': ['自己出价', 'Set my own'],
  'tb.b.bid_suggest': ['用建议出价', 'Use the suggested bid'],
  'tb.b.suggested': ['{v} 建议出价', '{v} suggested'],
  'tb.b.suggest_hint': ['最近 7 天这个城市圈同类推广位的点击价中位数；底价 {f}', 'The middle click price of the last 7 days here; floor {f}'],
  'tb.b.total': ['最多一共花 {t}（每天 {d} × {n} 天）。点了才收钱，每次最多 {b}，只扣刚好赢过下一名的钱。推完自动停，随时能停。', 'At most {t} in all ({d} a day × {n} days). You pay only for clicks, at most {b} each, just enough to beat the next one. It stops by itself, or any time you stop it.'],
  'tb.b.avail': ['个人推广金可用', 'Promotion credit available'],
  'tb.b.short': ['可用的不够一天最多花的，花完就停', 'Less than a day’s most is available: it stops once used up'],
  'tb.b.start': ['开始', 'Start'],
  'tb.b.started': ['开始推了', 'Promoting now'],
  'tb.b.save': ['保存修改', 'Save'],
  'tb.b.saved': ['改好了，下一次竞价起算', 'Saved: from the next auction on'],
  'tb.b.stop': ['停止', 'Stop'],
  'tb.b.stop_ask': ['停止推这一条？停了不能接着推，要重新开。', 'Stop promoting this? To promote it again, start a new one.'],
  'tb.b.stopped': ['已停', 'Stopped'],
  'tb.b.count': ['同时推着 {n} / {m} 条', '{n} of {m} promoted at once'],
  'tb.e.money': ['金额要填', 'Fill in the amount'],
  'tb.e.not_ok': ['现在不能推：{s}', 'Cannot be promoted now: {s}'],
  'tb.e.daily_low': ['每天最少 {v}', 'At least {v} a day'],
  'tb.e.bid_low': ['出价不能低于底价 {v}', 'The bid is the floor, {v}, at least'],
  'tb.e.bid_high': ['出价不能超过每天最多', 'The bid is no more than the day’s most'],
  'tb.e.short': ['个人推广金不够（可用 {v}），先充值', 'Not enough promotion credit ({v} available): top up first'],
  'tb.e.topup_limit': ['一次充 {a} 到 {b}', 'A top-up is {a} to {b}'],
  'tb.e.cap': ['个人推广金最多存 {v}（含等着确认的），少充一点', 'Promotion credit holds at most {v}, waiting top-ups included: top up less'],
  'tb.e.PHONE_NOT_VERIFIED': ['先验证手机号', 'Verify your phone number first'],
  'tb.e.TG_BOOST_ON': ['这一条已经在推了', 'This one is promoted already'],
  'tb.e.TG_BOOST_MOST': ['同时最多推 5 条', 'At most 5 at once'],
  'tb.e.TG_BOOST_OFF': ['这个推一推已经停了', 'This promotion has stopped'],
  'tb.e.TG_REFUND_WAITING': ['正在申请退回，退完或撤回后再推', 'A pay-back is waiting: promote once it is done or taken back'],
  'tb.e.TGC_NO_PAYER': ['还没有确认过的充值，不知道退到哪个账户，请联系平台客服', 'No top-up was confirmed yet, so there is no account to pay back to: ask support'],
  'tb.e.TG_SHOT_USED': ['这张截图已经用过了，一张截图只能用一次', 'This screenshot was used already; one screenshot is for one transfer'],
  'tb.e.TG_TOPUP_DECIDED': ['这笔充值平台已经处理了，刷新看看', 'The platform dealt with this top-up already: reload'],
  'tb.e.TG_REFUND_DECIDED': ['这个申请平台已经处理了，刷新看看', 'The platform dealt with this request already: reload'],
  'tb.e.TG_APPEALED': ['这次点击已经申诉过了', 'This click was appealed already'],
  'tb.e.TG_APPEAL_LATE': ['超过 30 天不能申诉', 'More than 30 days ago: it cannot be appealed'],
  'tb.e.TG_APPEAL_DECIDED': ['申诉已经处理了', 'The appeal was decided already'],
  'tb.e.TG_NOT_PAID': ['这次点击没收钱，不用申诉', 'This click was not charged'],
  'tb.e.FEE_PAY_ACCOUNT': ['这个收款账户平台停用了，不要往这个账户转；关掉重新打开，换一个再提交', 'The platform no longer takes money at this account: do not send to it; close this, open it again and pick another'],
  'tb.e.NOT_FOUND': ['找不到了，刷新看看', 'Not found: reload'],
  // why a listing cannot be promoted (TG75)
  'tb.why.review': ['还在审核', 'still being checked'], 'tb.why.not_live': ['不在架上', 'not up now'], 'tb.why.gone': ['已经租出、卖出或下架', 'rented, sold or taken down'],
  'tb.why.said_gone': ['有人说已经没了，先去确认', 'people said it is gone: confirm it first'], 'tb.why.presale': ['期房不能推', 'off-plan homes cannot be promoted'],
  'tb.why.reported': ['有举报在处理', 'a report is being looked at'], 'tb.why.held': ['号码或信息在核对', 'its number or details are being checked'],
  'tb.why.phone': ['电话要先验证', 'verify its phone number first'], 'tb.why.category': ['这个分类不能推', 'this category cannot be promoted'],
  'tb.why.license': ['要先交资质给平台看', 'show the platform your licence first'], 'tb.why.reserved': ['已预订', 'reserved'],
  'tb.why.free': ['免费送的不用推，本来就有人要', 'given away for free: no need to promote it'],
  'tb.why.complete': ['完整度不到 40 分', 'less than 40 points complete'], 'tb.why.new_account': ['账号注册不满 7 天', 'your account is less than 7 days old'],
  'tb.why.struck': ['30 天内被平台处理过', 'the platform acted on your account in the last 30 days'], 'tb.why.blocked': ['平台禁止你投广告', 'the platform barred you from ads'],
  'tb.why.channel_off': ['这里还没开推广', 'promotion is not open here yet'],
  'tb.why.filled': ['已经招满或停止招人', 'filled, or no longer hiring'], 'tb.why.hire_off': ['平台暂停了你发招聘', 'the platform has stopped you posting jobs'],
  // what a listing lacks (TG84)
  'tb.m.photos': ['多传照片', 'More photos'], 'tb.m.video': ['视频', 'A video'], 'tb.m.layout': ['楼层', 'The floor'],
  'tb.m.fees': ['入住先付和每项费用', 'What is paid up front and each fee'], 'tb.m.unsaid': ['“签之前要知道的”', '“Before you sign”'],
  'tb.m.license': ['执照核对', 'A checked licence'], 'tb.m.seen': ['看过的人说“一样”', 'A viewer saying it is as shown'],
  'tb.m.photo': ['照片或门头', 'A photo or the shop front'], 'tb.m.hours': ['营业时间', 'Opening hours'], 'tb.m.price': ['价钱', 'Prices'],
  'tb.m.intro': ['介绍 30 字以上', 'A description of 30 characters or more'], 'tb.m.langs': ['会说的语言', 'Languages spoken'],
  'tb.m.recs': ['推荐 5 个以上', '5 recommendations or more'], 'tb.m.marked': ['平台核实', 'Checked by the platform'],
  'tb.m.condition': ['成色', 'Condition'], 'tb.m.handover': ['见面点或能送', 'A place to meet, or delivery'],
  'tb.m.bought': ['原价或购买时间', 'The original price or when it was bought'], 'tb.m.reviews': ['买家好评', 'Good reviews from buyers'],
  'tb.m.pay': ['工资写清楚', 'The pay written out'], 'tb.m.shifts': ['上班时间', 'Working hours'], 'tb.m.place': ['上班地点', 'Where the work is'],
  'tb.m.duties': ['工作内容 30 字以上', 'Duties of 30 characters or more'], 'tb.m.perks': ['福利或包吃住', 'Perks, or meals and a bed'],
  'tb.m.workplace': ['工作环境照片', 'A photo of the workplace'], 'tb.m.replies': ['一半以上的投递 48 小时内看过', 'Half the applications or more opened within 48 hours'],
  // the top-up (TG94)
  'tb.p.title': ['充值个人推广金', 'Top up promotion credit'],
  'tb.p.step1': ['① 转到平台的收款账户', '① Send to the platform’s account'],
  'tb.p.only': ['只认这个号：别人私下给的号都不是平台的', 'Only this one: any number given to you privately is not the platform’s'],
  'tb.p.step2': ['② 金额', '② Amount'],
  'tb.p.range': ['一次 {a}–{b}，最多存 {c}', '{a}–{b} a time, {c} held at most'],
  'tb.p.step3': ['③ 你用哪个账户付的', '③ The account you paid from'],
  'tb.p.payer_hint': ['GCash 号或银行账号。以后申请退回，只退到这个账户', 'Your GCash number or bank account. Anything paid back goes only to it'],
  'tb.p.time': ['转账时间', 'When you sent it'], 'tb.p.ref': ['转账单号后 4–8 位', 'Last 4–8 characters of the reference'],
  'tb.p.step4': ['④ 转账截图', '④ Screenshot of the transfer'],
  'tb.p.shot_hint': ['同一张截图只能用一次', 'One screenshot is for one transfer'],
  'tb.p.shot_add': ['传截图', 'Add the screenshot'],
  'tb.p.after': ['平台确认到账后才记进个人推广金，一般 1 个工作日；没确认前不能用。', 'It goes into your credit once the platform confirms it arrived, usually within a working day; not before.'],
  'tb.p.submit': ['提交，等平台确认', 'Send for the platform to confirm'],
  'tb.p.sent': ['已提交，等平台确认', 'Sent: waiting for the platform'],
  'tb.p.no_account': ['平台还没有设收款账户，暂时不能充值', 'The platform has no account to pay to yet'],
  'tb.p.e_payer': ['填你付款的账户', 'Fill in the account you paid from'],
  'tb.p.e_ref': ['单号后 4–8 位，字母或数字', 'The last 4–8 letters or digits of the reference'],
  'tb.p.e_shot': ['传转账截图', 'Add the screenshot'],
  'tb.p.e_time': ['填转账时间', 'Fill in when you sent it'],
})
