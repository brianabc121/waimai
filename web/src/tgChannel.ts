// The plaza's channels in 竞价推广 (docs/LISTING_ADS_DESIGN.md §9.3, mockup
// 05): a brand's plan for its homes (租房 / 买房 / 商铺写字楼, each its bid),
// for its directory entry and for its jobs (§20.8), each listing's score of how complete it is,
// whether it may be promoted and why not. Every number is the server's: the
// page sends what the owner typed and shows what comes back.
import { extend, t } from './i18n'
import type { TgBlock, TgFloor, TgPlan } from './tg'

export type TgChannel = 'homes' | 'yp' | 'jobs'
export const TG_CHANNELS: TgChannel[] = ['homes', 'yp', 'jobs']
// a place of a listing's ad as the pages write it: 房屋 · 租房, 黄页, 招聘
export const tgChannelPlace = (kind: string) => kind.startsWith('homes_') ? `${t('tg.ch.homes')} · ${t('tg.ch.k.' + kind)}` : t('tg.ch.k.' + kind)
// a channel's name: 商城, 房屋, 黄页, 招聘, 二手闲置
export const tgChannelName = (ch?: string) => t('tg.ch.' + (ch || 'mall'))

export interface TgMiss { item: string; points: number }
export interface TgItemReview {
  id: number; target_kind: string; code: string; title: string; category?: string; merchant_id?: number; merchant_name?: string
  branch_id?: number; store?: string; files: number[]; note: string; status: 'asked' | 'ok' | 'refused'; answer: string
  ok_until?: string; created_at: string; decided_at?: string
}
export interface TgItemRow {
  code: string; title: string; kind: string; brand_id: number; complete: { score: number; missing: TgMiss[] | null }
  e: number; c: number; points: number; can: boolean; why?: string; until?: string; review?: TgItemReview; picked: boolean
  shows: number; clicks: number; paid: number; spent: number; asks?: number
}
export interface TgChannelBrand { brand_id: number; brand_name: string; items: number; plan: TgPlan | null }
export interface TgChannelPage {
  channel: TgChannel; kinds: string[]; currency: string; timezone: string; country: string; on: boolean; available: number
  floor: TgFloor | null; coming: TgFloor | null; suggest: Record<string, number>; brands: TgChannelBrand[]; items: TgItemRow[]; blocked: TgBlock | null
}
export interface TgChannelPlanInput {
  active: boolean; daily_budget: number; bids: Record<string, number>; hours: string[][]; items_mode: 'all' | 'picked'; items: string[]
}
// so many listings a plan picks at most (the server's tgPickedMax)
export const TG_PICKED_MAX = 50

extend({
  'tg.ch.mall': ['商城', 'Mall'],
  'tg.ch.homes': ['房屋', 'Homes'],
  'tg.ch.yp': ['黄页', 'Directory'],
  'tg.ch.jobs': ['招聘', 'Jobs'],
  'tg.ch.market': ['二手闲置', 'Second-hand'],
  'tg.ch.hint': ['一个品牌每个频道一个计划，各自的出价和每日预算；钱都从这一本推广金扣。', 'One plan per brand in each channel, each with its own bids and daily budget; all of it is paid from the same ads credit.'],
  'tg.ch.k.homes_rent': ['租房', 'To rent'],
  'tg.ch.k.homes_sale': ['买房', 'For sale'],
  'tg.ch.k.homes_biz': ['商铺写字楼', 'Shops & offices'],
  'tg.ch.k.yp': ['黄页', 'Directory'],
  'tg.ch.k.jobs': ['招聘', 'Jobs'],
  'tg.ch.country_off': ['平台还没在你的国家开这个频道的推广。计划可以先存好，开了以后才出广告、才扣钱。',
    'The platform has not opened ads in this channel in your country yet. You can save the plan now; ads show and cost money only once it opens.'],
  'tg.ch.not_here': ['你的国家还没有这个频道的底价，暂时不能推。', 'There is no floor price for this channel in your country yet, so it cannot be promoted.'],
  'tg.ch.title': ['{b} 的{c}推广', '{b}: {c} ads'],
  'tg.ch.bids': ['出价', 'Bids'],
  'tg.ch.bids_hint': ['每次点击最多出多少；只扣刚好赢过下一名的钱。', 'The most you pay for one click; you pay only just enough to beat the next one.'],
  'tg.ch.floor': ['底价 {v}', 'Floor {v}'],
  'tg.ch.suggest': ['建议 {v}', 'Suggested {v}'],
  'tg.ch.suggest_use': ['用建议的', 'Use it'],
  'tg.ch.which': ['推哪些', 'What to promote'],
  'tg.ch.all': ['全部能推的', 'All that may be promoted'],
  'tg.ch.picked': ['只推选中的', 'Only the ones I tick'],
  'tg.ch.one_hint': ['同一页最多出你一条：系统每次挑这次结果里质量分最高的那条。', 'At most one of yours on a page: each time the one with the best quality among the results is picked.'],
  'tg.ch.c.item': ['条目', 'Listing'], 'tg.ch.c.complete': ['信息完整度', 'How complete'], 'tg.ch.c.points': ['质量分', 'Quality'],
  'tg.ch.c.can': ['能不能推', 'May it be promoted'], 'tg.ch.c.week': ['这周 曝光 / 点击 / 花费 / 咨询', 'This week: seen / clicks / spent / asks'], 'tg.ch.c.pick': ['推', 'On'],
  'tg.ch.away': ['这些选过、现在不在架上，留在计划里，回到架上就接着推：', 'Ticked before and not up now: they stay in the plan and go on once they are back:'],
  'tg.ch.none': ['这家店在这个频道还没有条目。', 'This store has nothing in this channel yet.'],
  'tg.ch.can': ['能推', 'Yes'],
  'tg.ch.cannot': ['不能推', 'No'],
  'tg.ch.missing': ['还差：{s}', 'Missing: {s}'],
  'tg.ch.m.photos': ['照片 8 张以上', '8 photos or more'], 'tg.ch.m.video': ['视频', 'A video'], 'tg.ch.m.layout': ['楼层', 'The floor'],
  'tg.ch.m.fees': ['入住先付和每项费用', 'What is paid up front and each fee'], 'tg.ch.m.unsaid': ['“签之前要知道的”', '“Before you sign”'],
  'tg.ch.m.license': ['执照核对', 'A checked licence'], 'tg.ch.m.seen': ['看过的人说“一样”', 'A viewer saying it is as shown'],
  'tg.ch.m.photo': ['照片或门头', 'A photo or the shop front'], 'tg.ch.m.hours': ['营业时间', 'Opening hours'], 'tg.ch.m.price': ['价钱', 'Prices'],
  'tg.ch.m.intro': ['介绍 30 字以上', 'An introduction of 30 characters or more'], 'tg.ch.m.langs': ['会说的语言', 'Languages spoken'],
  'tg.ch.m.recs': ['推荐 5 个以上', '5 recommendations or more'], 'tg.ch.m.marked': ['平台核实', 'Checked by the platform'],
  // a job's (docs/LISTING_ADS_DESIGN.md §20.7)
  'tg.ch.m.pay': ['工资写清楚', 'The pay written out'], 'tg.ch.m.shifts': ['上班时间', 'Working hours'], 'tg.ch.m.place': ['上班地点', 'Where the work is'],
  'tg.ch.m.duties': ['工作内容 30 字以上', 'Duties of 30 characters or more'], 'tg.ch.m.perks': ['福利或包吃住', 'Perks, or meals and a bed'],
  'tg.ch.m.workplace': ['工作环境照片', 'A photo of the workplace'], 'tg.ch.m.replies': ['一半以上的投递 48 小时内看过', 'Half the applications or more opened within 48 hours'],
  'tg.ch.why.pending': ['还在审核', 'Still being looked at'],
  'tg.ch.why.store_off': ['平台暂停了这家店发房源', 'The platform has stopped this store posting homes'],
  'tg.ch.until': ['（到 {d}）', ' (until {d})'],
  'tg.ch.why.said_gone': ['有人说已经租出或卖出，先确认一下', 'People said it is gone: confirm it first'],
  'tg.ch.why.presale': ['期房要等平台核对预售许可', 'Off-plan homes wait for the platform to check the permit'],
  'tg.ch.why.report': ['有举报在处理', 'A report is being looked at'],
  'tg.ch.why.agent': ['要指定一位负责的经纪人', 'Name the agent in charge'],
  'tg.ch.why.license': ['执照还没核对（一年内要核对过）', 'The licence has not been checked within a year'],
  'tg.ch.why.paused': ['条目暂停着', 'The entry is paused'],
  'tg.ch.why.not_own': ['不是这家店自己的条目', 'Not this store’s own entry'],
  'tg.ch.why.flag': ['条目上有提醒黄条', 'The entry has a warning bar'],
  'tg.ch.why.numbers_held': ['号码在核对', 'Its numbers are being checked'],
  'tg.ch.why.category_no': ['这个分类不能推广', 'This category may not be promoted'],
  'tg.ch.why.category_none': ['这个分类不出广告', 'This category has no ads'],
  'tg.ch.why.phone': ['电话要先验证', 'Verify the phone number first'],
  'tg.ch.why.review': ['这个分类要先交资质给平台看', 'This category needs proof for the platform first'],
  'tg.ch.why.complete': ['完整度不到 40 分', 'Less than 40 points complete'],
  'tg.ch.why.hire_off': ['平台暂停了这家店发招聘', 'The platform has stopped this store posting jobs'],
  'tg.ch.rv.ask': ['交资料', 'Send proof'],
  'tg.ch.rv.asked': ['资料在审核', 'Proof being looked at'],
  'tg.ch.rv.ok': ['资质通过，到 {d}', 'Proof accepted until {d}'],
  'tg.ch.rv.refused': ['没通过：{s}', 'Not accepted: {s}'],
  'tg.ch.rv.title': ['给平台看的资质', 'Proof for the platform'],
  'tg.ch.rv.hint': ['执照、登记证明或执业许可的照片，最多 5 张；通过以后一年有效。', 'Photos of the licence, registration or permit, up to 5; once accepted it holds for a year.'],
  'tg.ch.rv.add': ['加照片', 'Add a photo'],
  'tg.ch.rv.note': ['补充说明（可不填）', 'A note (optional)'],
  'tg.ch.rv.send': ['交给平台', 'Send to the platform'],
  'tg.ch.rv.sent': ['交了，平台看过以后告诉你。', 'Sent: the platform will tell you once it has looked.'],
  'tg.ch.rv.need': ['至少一张照片', 'At least one photo'],
  'tg.ch.budget': ['每日预算', 'Daily budget'],
  'tg.ch.budget_hint': ['这个频道的计划自己的；最少 {v}；永远不会多花。', 'This channel’s plan’s own; at least {v}; never spends more.'],
  'tg.ch.confirm': ['{c}每天最多花 {b}，点了才收钱，每次最多 {v}。确定吗？', '{c}: at most {b} a day, charged only for clicks, at most {v} a click. Save?'],
  'tg.ch.saved': ['保存了。', 'Saved.'],
  'tg.ch.stopped': ['停了，不再出广告。', 'Stopped: no more ads.'],
  'tg.ch.e_bid': ['出价要填，不能超过每日预算', 'Fill in a bid, no more than the daily budget'],
  'tg.ch.e_pick': ['选中的条目最多 {n} 条，至少 1 条', 'Tick at least 1 listing and at most {n}'],
  'tg.ch.preview': ['顾客看到的样子', 'What customers see'],
  'tg.ch.preview_hint': ['普通的卡片加“广告 ⓘ”，内容一个字不改；只在默认排序的列表和频道搜索里出。', 'The usual card with “Ad ⓘ”, not a word changed; only in lists by the default order and in the channel’s search.'],
  'tg.ch.wallet': ['推广金可用 {v}', 'Ads credit available: {v}'],
  'tg.ch.wallet_hint': ['商城、房屋、黄页、招聘共用这一本推广金，每小时合成一笔点击费。', 'The mall, homes, directory and jobs share this one ads credit; clicks are booked once an hour.'],
  'tg.ch.how': ['怎么排、怎么收钱', 'How ads rank and what they cost'],
  'tg.ch.how_1': ['排名分 = 出价 × 质量分。质量分看信息完整度、点击率和相关程度；完整度不到 40 分不能推。', 'Rank = bid × quality. Quality is how complete the listing is, how often it is tapped and how well it fits; under 40 points complete it cannot be promoted.'],
  'tg.e.TG_KIND': ['这个频道没有这种出价', 'This channel has no such bid'],
  'tg.e.TG_ITEM': ['选中的条目不是这个品牌在这个频道的', 'A listing ticked is not this brand’s in this channel'],
  'tg.e.TG_REVIEW_NOT_NEEDED': ['这一条不用先交资料', 'This one needs no proof first'],
  'tg.e.TG_REVIEW_ASKED': ['资料已经交了，等平台看', 'The proof is sent already: wait for the platform'],
  'tg.e.TG_CHANNEL': ['没有这个频道', 'No such channel'],
  'tg.ch.how_2': ['只从顾客本来就看得到的条目里挑：符合他选的城市、标签和筛选的才出。顾客换了排序就没有广告。', 'Ads are picked only from what the customer would see anyway: the city, tab and filters they chose. Change the order and there are no ads.'],
})

// what a listing still lacks, with the points each would add
export function tgMissing(m: TgMiss[] | null, t: (k: string, v?: Record<string, string | number>) => string): string {
  return (m ?? []).map(x => `${t('tg.ch.m.' + x.item)} +${x.points}`).join(' · ')
}
