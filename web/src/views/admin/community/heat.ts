// The platform's side of the posts' heat (docs/PLAZA_HEAT_DESIGN.md §9): the
// rules, their "试算" on the last 30 days, and the posts with a heat. Texts
// are [zh, en].
import { get, post, put } from '../../../api'
import { extend } from '../../../i18n'
import { qs } from '../util'

export interface HeatTier { heat: number; km: number; all?: boolean; gate: 'auto' | 'review' }
export interface HeatRules {
  mode: 'off' | 'watch' | 'on'
  points: Record<string, number>
  window_days: number; new_factor: number
  tiers: HeatTier[]; topics: string[]
}
export interface HeatDiff { k: string; from: unknown; to: unknown }
export interface HeatChange { at: string; by: string; changes: HeatDiff[] }
export interface HeatRulesPage { rules: HeatRules; defaults: HeatRules; log: HeatChange[]; hot: number; ran_at?: string }

export interface HeatPostRow {
  id: number; body: string; thumb?: string; author: string; store: boolean; city: string; country: string; topic: string; at: string
  heat: number; tier: number; today: number; new_pct: number; reports: number; takes: boolean
}
export interface HeatPostList { posts: HeatPostRow[]; total: number; all: number; tiered: number; rules: HeatRules; countries: string[]; ran_at?: string }
export interface HeatLine { kind: string; people: number; new: number; counted: number; points: number; heat: number }
export interface HeatPostDetail extends HeatPostRow {
  lines: HeatLine[]; report_heat: number; curve: { at: string; heat: number }[]
  log: { at: string; heat: number; tier: number; what: 'up' | 'down' }[]; rules: HeatRules; live: boolean
}

export interface HeatTryBand { from: number; to: number; tier: number; posts: number }
export interface HeatTryCity { id: number; name: string; country: string; own: number; gain: number; from: { name: string; posts: number }[] }
export interface HeatTryPost { id: number; body: string; author: string; store: boolean; city: string; topic: string; at: string; peak: number; peak_at: string; tier: number; takes: boolean }
export interface HeatTry {
  days: number; posts: number; capped: boolean; bands: HeatTryBand[]; far: number; review: number
  cities: HeatTryCity[]; alts: { heat: number; posts: number; per_day: number }[]; top: HeatTryPost[]
}

export const HEAT_KINDS = ['like', 'comment', 'share', 'open'] as const
export const HEAT_TOPICS = ['show', 'new', 'deal', 'ask', 'store'] as const
export const HEAT_TIERS_MAX = 6

const A = '/admin/community/heat'
export const heatRules = () => get<HeatRulesPage>(`${A}/rules`)
export const saveHeatRules = (r: HeatRules) => put<HeatRules>(`${A}/rules`, r)
export const tryHeatRules = (r: HeatRules) => post<HeatTry>(`${A}/try`, r)
export const heatPosts = (tier: number, country: string, page: number) => get<HeatPostList>(`${A}/posts${qs({ tier, country, page, page_size: 20 })}`)
export const heatPost = (id: number) => get<HeatPostDetail>(`${A}/posts/${id}`)
export const runHeat = () => post<{ changed: number }>(`${A}/run`)

// cleanRules is the rules as the server takes them: numbers where a box was emptied.
export function cleanRules(r: HeatRules): HeatRules {
  const n = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? v : 0)
  const points: Record<string, number> = {}
  for (const k of [...HEAT_KINDS, 'report']) points[k] = n(r.points[k])
  return {
    mode: r.mode, points, window_days: Math.round(n(r.window_days)), new_factor: n(r.new_factor),
    tiers: r.tiers.map(x => ({ heat: Math.round(n(x.heat)), km: x.all ? 0 : Math.round(n(x.km)), all: !!x.all, gate: x.gate })),
    topics: HEAT_TOPICS.filter(x => r.topics.includes(x)),
  }
}

extend({
  'cy.heat': ['热度和跨地区', 'Heat & reach'],
  'cy.ht.tab_rules': ['规则', 'Rules'], 'cy.ht.tab_try': ['试算', 'Try'], 'cy.ht.tab_posts': ['热门动态', 'Hot posts'],
  'cy.ht.intro': ['广场里每条动态都有一个热度值，按最近几天点赞、评论、分享、点开的人数算，每 5 分钟算一次。热度到了下面的档位，这条动态就可以给更远的城市看。',
    'Every post in the plaza has a heat, from the people who liked, commented on, shared and opened it in the last days, worked out every 5 minutes. Past a tier below, a post may be shown to cities further away.'],
  'cy.ht.mode': ['跨地区展示', 'Reading further away'],
  'cy.ht.mode_off': ['关闭', 'Off'], 'cy.ht.mode_watch': ['只算热度，先不扩（观察）', 'Heat only, nothing further (watching)'], 'cy.ht.mode_on': ['打开', 'On'],
  'cy.ht.mode_off_hint': ['不算热度，顾客和商家也看不到热度。', 'No heat is worked out; customers and stores see none.'],
  'cy.ht.mode_watch_hint': ['现在是观察阶段：热度照常算，平台、作者和商家看得到；动态还只在自己的城市圈里显示。',
    'Watching for now: the heat is worked out and shown to the platform, the writer and the store; posts still show in their own city only.'],
  'cy.ht.mode_on_soon': ['“打开”要等跨地区展示上线（下一批）。现在先用“试算”看看档位定多少合适。',
    '"On" comes with reading further away (the next part). Use "Try" for now to find the right tiers.'],
  'cy.ht.now': ['现在有 {n} 条动态过了第 1 档', '{n} posts are past the first tier now'],
  'cy.ht.ran': ['上次计算 {t}', 'Last worked out {t}'], 'cy.ht.never': ['还没算过', 'Not worked out yet'],
  // how the heat is made
  'cy.ht.how': ['热度怎么算', 'How the heat is made'], 'cy.ht.how_hint': ['每人每种互动只算一次', 'Each person once for each kind'],
  'cy.ht.k.like': ['点赞', 'Likes'], 'cy.ht.k.comment': ['评论', 'Comments'], 'cy.ht.k.share': ['分享', 'Shares'], 'cy.ht.k.open': ['点开看详情', 'Opens'],
  'cy.ht.k.report': ['被举报', 'Reports'],
  'cy.ht.kh.like': ['点了又取消的不算', 'A like taken back does not count'],
  'cy.ht.kh.comment': ['同一个人评论几条都只算一次；商家回复不算', 'A person once, however many comments; the store\'s answers do not count'],
  'cy.ht.kh.share': ['复制链接、转给朋友、存图转发', 'Copying the link, passing it on, saving the picture'],
  'cy.ht.kh.open': ['只是刷到（曝光）不算', 'Only seeing it in the list does not count'],
  'cy.ht.kh.report': ['还没处理完的举报；平台判没有违规就加回来', 'Reports not yet decided; back when the platform finds nothing wrong'],
  'cy.ht.per_person': ['分 / 人', 'per person'], 'cy.ht.per_report': ['分 / 条', 'per report'],
  'cy.ht.window': ['只算最近几天的互动', 'Count the last days only'], 'cy.ht.window_hint': ['到期的互动不再算，热度会自己降', 'Older ones no longer count: the heat falls by itself'],
  'cy.ht.days': ['天', 'days'],
  'cy.ht.new': ['新顾客算几个人', 'A new customer counts as'], 'cy.ht.new_hint': ['注册不到 {n} 天、还没下过单的顾客', 'Signed up less than {n} days ago and never ordered'],
  'cy.ht.people': ['个人', 'of a person'],
  'cy.ht.fixed': ['固定不算的：作者自己、受限账号、被停用的账号、没登录的人。动态发出超过 30 天不再有热度。',
    'Never counted: the writer, limited accounts, accounts switched off, people not signed in. A post has no heat after 30 days.'],
  // tiers
  'cy.ht.tiers': ['档位：热度到多少，往外延伸多远', 'Tiers: at what heat, how much further'],
  'cy.ht.tier': ['第 {n} 档', 'Tier {n}'], 'cy.ht.t_heat': ['热度达到', 'Heat of'], 'cy.ht.t_km': ['往外延伸', 'Further by'],
  'cy.ht.t_gate': ['怎么放', 'How'], 'cy.ht.t_posts': ['最近 30 天会有', 'In the last 30 days'],
  'cy.ht.km': ['公里', 'km'], 'cy.ht.all': ['全国', 'The whole country'],
  'cy.ht.gate.auto': ['自动', 'By itself'], 'cy.ht.gate.review': ['先由平台放行', 'The platform first'],
  'cy.ht.n_posts': ['{n} 条', '{n}'], 'cy.ht.try_first': ['试算后显示', 'After a try'],
  'cy.ht.add_tier': ['＋ 加一档', '+ A tier'], 'cy.ht.tiers_max': ['最多 6 档；公里数可以选“全国”', 'Six at most; "the whole country" for km'],
  'cy.ht.drop_tier': ['去掉这一档', 'Remove this tier'],
  'cy.ht.reach_note': ['“延伸”是在城市圈（一般 100 公里）的半径外再加：{list}。', '"Further" is added outside a city\'s circle (100 km as a rule): {list}.'],
  'cy.ht.reach_km': ['第 {n} 档 = 离这条动态 {km} 公里内的城市能看到', 'tier {n} = cities within {km} km of the post'],
  'cy.ht.reach_all': ['第 {n} 档 = 全国的城市都能看到', 'tier {n} = every city of the country'],
  'cy.ht.no_tiers': ['没有档位：只算热度，哪条都不会跨地区。', 'No tiers: the heat is worked out and no post is read further away.'],
  // topics
  'cy.ht.topics': ['哪些内容可以跨地区', 'What may be read further away'],
  'cy.ht.topic.show': ['晒单', 'Orders shown'], 'cy.ht.topic.new': ['新店', 'New places'], 'cy.ht.topic.deal': ['优惠', 'Deals'],
  'cy.ht.topic.ask': ['求推荐', 'Asking'], 'cy.ht.topic.store': ['商家动态', 'Stores\' posts'],
  'cy.ht.topics_hint': ['“求推荐”一般是问本地的事（附近哪里有好吃的），默认不跨地区。', '"Asking" is mostly about what is near: at home by default.'],
  // the log and the buttons
  'cy.ht.log': ['改动记录', 'Changes'], 'cy.ht.log_none': ['还没改过', 'None yet'],
  'cy.ht.d.mode': ['跨地区展示', 'Reading further away'], 'cy.ht.d.window_days': ['只算最近几天', 'Days counted'], 'cy.ht.d.new_factor': ['新顾客算几个人', 'A new customer'],
  'cy.ht.d.tiers': ['档位表', 'The tiers'], 'cy.ht.d.topics': ['可以跨地区的内容', 'What may be read further away'], 'cy.ht.d.points': ['{k}的分数', 'Points of {k}'],
  'cy.ht.d.fromto': ['{k}：{from} → {to}', '{k}: {from} → {to}'], 'cy.ht.d.changed': ['改了{k}', '{k} changed'],
  'cy.ht.try_btn': ['先试算', 'Try first'], 'cy.ht.save': ['保存', 'Save'], 'cy.ht.saved': ['已保存，5 分钟内生效', 'Saved: in force within 5 minutes'],
  'cy.ht.reset': ['恢复默认', 'Defaults'], 'cy.ht.dirty': ['有没保存的改动', 'Changes not saved'],
  'cy.ht.save_hint': ['改了以后 5 分钟内生效，每次修改都有记录', 'In force within 5 minutes; every change is noted'],
  // 试算
  'cy.ht.try_intro': ['拿最近 {days} 天进广场的 {n} 条动态，按“规则”页上现在的数字（保存没保存都算）重算一遍。试算和正式计算是同一段程序。',
    'The {n} posts of the last {days} days counted again by the numbers on "Rules" as they stand, saved or not. The same code as the real count.'],
  'cy.ht.try_capped': ['动态太多，只算了最新的 {n} 条。', 'Too many posts: only the newest {n} were counted.'],
  'cy.ht.try_run': ['重新试算', 'Try again'], 'cy.ht.try_running': ['正在算…', 'Counting…'], 'cy.ht.try_save': ['用这套参数保存', 'Save these numbers'],
  'cy.ht.try_none': ['最近 30 天广场里还没有动态。', 'No posts in the plaza in the last 30 days.'],
  'cy.ht.bands': ['热度分布', 'How hot posts get'], 'cy.ht.bands_hint': ['每条动态取最近 30 天里到过的最高热度', 'Each post by the highest heat it reached in the 30 days'],
  'cy.ht.band_up': ['{n} 以上', '{n} and up'],
  'cy.ht.far': ['会跨地区，占 {pct}', 'read further away, {pct}'], 'cy.ht.far_tier': ['到第 {n} 档，多 {km} 公里', 'reach tier {n}, {km} km further'],
  'cy.ht.far_tier_all': ['到第 {n} 档，全国', 'reach tier {n}, the whole country'], 'cy.ht.far_review': ['其中 {n} 条要先放行', '{n} of them wait for the platform'],
  'cy.ht.far_topic': ['话题不参加的不算在内', 'Topics that stay at home are not counted'],
  'cy.ht.alts': ['换个数字看看', 'With another number'], 'cy.ht.alts_hint': ['第 1 档的热度门槛', 'The first tier\'s heat'],
  'cy.ht.alt_heat': ['第 1 档门槛', 'First tier at'], 'cy.ht.alt_posts': ['会跨地区的动态', 'Read further away'], 'cy.ht.alt_pct': ['占全部', 'Of all'],
  'cy.ht.alt_day': ['平均每天新出现', 'New a day'], 'cy.ht.alt_now': ['（现在）', ' (now)'],
  'cy.ht.cities': ['每个城市会多看到什么', 'What each city would read'], 'cy.ht.c_city': ['城市', 'City'], 'cy.ht.c_own': ['自己圈里的动态', 'Its own'],
  'cy.ht.c_gain': ['多看到外地热门', 'From further away'], 'cy.ht.c_from': ['从哪来', 'From'], 'cy.ht.c_none': ['还没有顾客能看到的城市', 'No city customers see yet'],
  'cy.ht.c_from_n': ['{name} {n} 条', '{name} {n}'], 'cy.ht.c_more': ['显示全部 {n} 个城市', 'All {n} cities'],
  'cy.ht.top': ['会到档位的动态', 'Posts that would reach a tier'], 'cy.ht.top_none': ['按这套参数，最近 30 天没有动态到第 1 档。可以把第 1 档的门槛调低再试。',
    'By these numbers no post of the last 30 days reaches the first tier. Try a lower first tier.'],
  'cy.ht.peak': ['最高 {n}', 'peak {n}'], 'cy.ht.stays': ['话题不参加', 'Stays at home'],
  // the posts
  'cy.ht.p_intro': ['所有有热度的动态，按热度从高到低，每 5 分钟更新。现在是观察阶段，这里只看不扩。',
    'Every post with a heat, the hottest first, every 5 minutes. Watching for now: nothing here is read further away yet.'],
  'cy.ht.f_all': ['全部 {n}', 'All {n}'], 'cy.ht.f_tier': ['过了第 1 档 {n}', 'Past the first tier {n}'], 'cy.ht.f_country': ['国家', 'Country'], 'cy.ht.f_any': ['所有国家', 'Every country'],
  'cy.ht.h_post': ['动态', 'Post'], 'cy.ht.h_from': ['来自', 'From'], 'cy.ht.h_heat': ['热度', 'Heat'], 'cy.ht.h_tier': ['档位', 'Tier'], 'cy.ht.h_note': ['情况', 'Notes'],
  'cy.ht.today': ['今天 {n}', 'today {n}'], 'cy.ht.below': ['没到第 1 档', 'Below the first tier'],
  'cy.ht.would_km': ['打开后多 {km} 公里', '{km} km further once on'], 'cy.ht.would_all': ['打开后全国', 'The whole country once on'],
  'cy.ht.n_auto': ['自动', 'By itself'], 'cy.ht.n_review': ['要先放行', 'The platform first'], 'cy.ht.n_stays': ['话题不参加', 'Stays at home'],
  'cy.ht.n_new': ['新顾客占 {pct}%', '{pct}% new customers'], 'cy.ht.n_reports': ['有举报没处理', 'Reports open'],
  'cy.ht.store': ['商家', 'Store'], 'cy.ht.customer': ['顾客', 'Customer'],
  'cy.ht.detail': ['明细', 'Details'], 'cy.ht.p_none': ['还没有动态有热度', 'No post has a heat yet'], 'cy.ht.open_post': ['打开动态', 'Open the post'],
  'cy.ht.d_title': ['热度明细', 'The heat, taken apart'], 'cy.ht.d_curve': ['最近 7 天的热度', 'The last 7 days'],
  'cy.ht.d_people': ['{n} 人', '{n} people'], 'cy.ht.d_new': ['新顾客 {n} 人', '{n} new'], 'cy.ht.d_calc': ['{n} 人 × {p}', '{n} × {p}'],
  'cy.ht.d_reports': ['{n} 分 × {p}', '{n} × {p}'], 'cy.ht.d_total': ['热度', 'Heat'], 'cy.ht.d_round': ['四舍五入，最低 0', 'Rounded, never below 0'],
  'cy.ht.d_log': ['记录', 'Notes'], 'cy.ht.d_up': ['热度 {heat}，到第 {tier} 档', 'Heat {heat}: tier {tier} reached'],
  'cy.ht.d_down': ['热度 {heat}，回到第 {tier} 档', 'Heat {heat}: back to tier {tier}'], 'cy.ht.d_down0': ['热度 {heat}，低于第 1 档', 'Heat {heat}: below the first tier'],
  'cy.ht.d_sent': ['{t} 发出', 'Out {t}'], 'cy.ht.d_out': ['发出', 'Went out'], 'cy.ht.d_gone': ['这条动态现在不在广场里，或者发出已经超过 30 天，没有热度。', 'This post is not in the plaza now, or went out more than 30 days ago: it has no heat.'],
  'cy.ht.run': ['现在重算', 'Work out now'], 'cy.ht.run_done': ['算好了，{n} 条有变化', 'Done: {n} changed'],
  'cy.ht.close': ['关闭', 'Close'], 'cy.ht.prev': ['上一页', 'Previous'], 'cy.ht.next': ['下一页', 'Next'],
})
