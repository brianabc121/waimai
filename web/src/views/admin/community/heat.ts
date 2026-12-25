// The platform's side of the posts' heat (docs/PLAZA_HEAT_DESIGN.md §9): the
// rules, their "试算" on the last 30 days, and the posts with a heat: how far
// each is read, and the platform's hand on it. Texts are [zh, en].
import { get, post, put } from '../../../api'
import { extend } from '../../../i18n'
import { qs } from '../util'

export interface HeatTier { heat: number; km: number; all?: boolean; gate: 'auto' | 'review' }
// what a country sets apart (§6.5): its own tiers (none: the platform's),
// whether its hot posts are read abroad, whether its cities read those of others
export interface HeatCountry { tiers?: HeatTier[]; out?: boolean; in?: boolean }
export interface HeatRules {
  mode: 'off' | 'watch' | 'on'
  points: Record<string, number>
  window_days: number; new_factor: number
  tiers: HeatTier[]; topics: string[]
  // in the cities that read hot posts from afar: of six posts in a row at most
  // far_max, the tab "热门", the number on a hot card
  far_max: number; hot_tab: boolean; show_heat: boolean
  // reports not decided hold a post where it is; more new customers behind it
  // than new_share in a hundred: the platform looks first (0: never); changed
  // while hot it goes back to its city; a writer whose heat was made up stays local gamed_days
  hold_reports: boolean; new_share: number; edit_back: boolean; gamed_days: number
  countries: Record<string, HeatCountry>
  // what makes the platform look before a post goes further (§10): this many
  // people within an hour, more than surge_cold in a hundred of whom never
  // ordered; this many who like each other's posts, more than mutual_share in
  // a hundred of those behind the post. 0 people: not looked at
  surge_people: number; surge_cold: number; mutual_people: number; mutual_share: number
}
export interface HeatDiff { k: string; from: unknown; to: unknown }
export interface HeatChange { at: string; by: string; changes: HeatDiff[] }
export interface HeatRulesPage { rules: HeatRules; defaults: HeatRules; log: HeatChange[]; hot: number; ran_at?: string; countries: string[] }

export interface HeatPostRow {
  id: number; body: string; thumb?: string; author: string; store: boolean; city: string; country: string; topic: string; at: string
  heat: number; tier: number; today: number; new_pct: number; reports: number; takes: boolean
  // how far it is read now: km past a city's circle (reach_all: its whole
  // country), the tier that is, in how many cities from afar; mode: by its
  // heat, held, pushed by hand, kept local; wait: why it is not as far as its tier
  reach_km: number; reach_all?: boolean; reach_tier: number; cities: number
  mode: HeatMode; until?: string; wait?: '' | 'review' | 'new' | 'reports' | 'suspect'; gamed?: boolean
  // flag: why the platform should look at it (its heat rose fast from people
  // who never ordered, people who like each other, words that ask for likes);
  // flag_ok: it did
  flag?: HeatFlag; flag_ok?: boolean
}
export type HeatFlag = 'surge' | 'mutual' | 'bait'
export type HeatMode = 'auto' | 'held' | 'manual' | 'local'
export type HeatState = '' | 'wait' | 'suspect' | 'far' | 'manual' | 'local' | 'held'
export interface HeatPostList { posts: HeatPostRow[]; total: number; all: number; tiered: number; waiting: number; suspect: number; far: number; hand: number; local: number; held: number
  rules: HeatRules; countries: string[]; ran_at?: string }
export interface HeatCity { id: number; name: string; home?: boolean; now?: boolean; km?: number; views: number; opens: number; enters: number }
export type HeatLogWhat = 'up' | 'down' | 'out' | 'in' | 'pass' | 'hold' | 'manual' | 'local' | 'auto' | 'gamed' | 'expire' | 'edit' | 'far_off' | 'flag'
export interface ReachIn { do: 'pass' | 'hold' | 'auto' | 'local' | 'manual' | 'gamed'; km?: number; all?: boolean; days?: number; until?: string; note?: string }
export interface HeatLine { kind: string; people: number; new: number; counted: number; points: number; heat: number }
export interface HeatPostDetail extends HeatPostRow {
  lines: HeatLine[]; report_heat: number; curve: { at: string; heat: number }[]
  log: { at: string; heat: number; tier: number; what: HeatLogWhat; reach_km: number; by?: string; note?: string }[]; rules: HeatRules; live: boolean
  // its own city and those that read it from afar; the part of those who
  // opened it that did from another city; how far the platform let it
  // through, where it holds or pushed it, and whether its writer lets it go
  city_list: HeatCity[]; far_pct: number; ok_km: number; set_km: number; far_ok: boolean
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
export const heatPosts = (tier: number, country: string, page: number, state: HeatState = '') => get<HeatPostList>(`${A}/posts${qs({ tier, country, state, page, page_size: 20 })}`)
export const heatPost = (id: number) => get<HeatPostDetail>(`${A}/posts/${id}`)
// the platform's hand on a post's reach; answers the post as it is after
export const setReach = (id: number, r: ReachIn) => post<HeatPostDetail>(`${A}/posts/${id}/reach`, r)
export const HEAT_ALL_KM = 20000
export const runHeat = () => post<{ changed: number }>(`${A}/run`)

// cleanRules is the rules as the server takes them (a box that was emptied is
// not sent: heatForm.ts blanks).
export function cleanRules(r: HeatRules): HeatRules {
  const n = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? v : 0)
  const points: Record<string, number> = {}
  for (const k of [...HEAT_KINDS, 'report']) points[k] = n(r.points[k])
  const tiers = (list: HeatTier[]) => list.map(x => ({ heat: Math.round(n(x.heat)), km: x.all ? 0 : Math.round(n(x.km)), all: !!x.all, gate: x.gate }))
  // a country that sets nothing apart is not sent
  const countries: Record<string, HeatCountry> = {}
  for (const cc of Object.keys(r.countries ?? {}).sort()) {
    const c = r.countries[cc], own = tiers(c.tiers ?? [])
    if (!own.length && !c.out && !c.in) continue
    countries[cc] = { ...(own.length ? { tiers: own } : {}), ...(c.out ? { out: true } : {}), ...(c.in ? { in: true } : {}) }
  }
  return {
    mode: r.mode, points, window_days: Math.round(n(r.window_days)), new_factor: n(r.new_factor),
    tiers: tiers(r.tiers),
    topics: HEAT_TOPICS.filter(x => r.topics.includes(x)),
    far_max: Math.round(n(r.far_max)), hot_tab: !!r.hot_tab, show_heat: !!r.show_heat,
    hold_reports: !!r.hold_reports, new_share: Math.round(n(r.new_share)), edit_back: !!r.edit_back, gamed_days: Math.round(n(r.gamed_days)),
    countries,
    surge_people: Math.round(n(r.surge_people)), surge_cold: Math.round(n(r.surge_cold)),
    mutual_people: Math.round(n(r.mutual_people)), mutual_share: Math.round(n(r.mutual_share)),
  }
}

// flagNote takes a flagged post's note apart: "surge 23 20" (people within
// the hour, those of them who never ordered), "mutual 6 9" (those who like
// each other's posts, the people behind the post), "bait 点赞抽奖" (the word).
export function flagNote(note: string): { kind: HeatFlag | ''; a: number; b: number; word: string } {
  const i = note.indexOf(' '), kind = i < 0 ? note : note.slice(0, i), rest = i < 0 ? '' : note.slice(i + 1)
  if (kind === 'bait') return { kind, a: 0, b: 0, word: rest }
  if (kind !== 'surge' && kind !== 'mutual') return { kind: '', a: 0, b: 0, word: '' }
  const [a, b] = rest.split(' ').map(Number)
  return { kind, a: a || 0, b: b || 0, word: '' }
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
  'cy.ht.mode_on_hint': ['已打开：热度到了档位的动态，离它够近的城市的广场也能看到。关掉或回到观察，5 分钟内全部收回。',
    'On: a post whose heat reaches a tier shows in the plazas of the cities near enough. Switched off or back to watching, all of it comes back within 5 minutes.'],
  'cy.ht.mode_try_first': ['打开之前，建议先用“试算”看看档位定多少合适。', 'Before switching on, use "Try" to find the right tiers.'],
  'cy.ht.on_confirm': ['打开以后，过了档位的动态会出现在别的城市的广场里（最高档按档位表先等放行）。确定打开吗？',
    'Once on, posts past a tier show in the plazas of other cities (those of a tier that waits, after the platform lets them). Switch on?'],
  // in the cities that read them
  'cy.ht.show': ['在别的城市怎么出现', 'In the cities that read them'],
  'cy.ht.far_max': ['外地热门最多占多少', 'How many from afar'], 'cy.ht.far_max_hint': ['每 6 条里最多几条外地的；平台手动推的也算在里面。0 = 只接在本地的后面', 'Of six posts in a row; those pushed by hand count too. 0: only after the city\'s own'],
  'cy.ht.per_six': ['条', 'of six'],
  'cy.ht.hot_tab': ['“热门”标签页', 'The tab "Hot"'], 'cy.ht.hot_tab_hint': ['推荐 · 最新 · 热门 · 关注；列这个城市能看到的热度最高的 50 条', 'For you · Latest · Hot · Following: the 50 hottest the city reads'],
  'cy.ht.show_heat': ['卡片上显示热度数字', 'The number on a hot card'], 'cy.ht.show_heat_hint': ['关掉就只显示“热门”两个字', 'Off: the card only says "Hot"'],
  // safety
  'cy.ht.safe': ['安全', 'Safety'],
  'cy.ht.hold_reports': ['有没处理完的举报时，先不往外扩', 'With reports not decided, go no further'], 'cy.ht.hold_reports_hint': ['已经扩出去的保持不动，处理完再继续', 'What is out stays; it goes on once they are decided'],
  'cy.ht.new_share': ['新顾客的互动超过这个比例，先放行再扩', 'More new customers than this: the platform first'], 'cy.ht.new_share_hint': ['防小号刷热度；0 = 不看这一条', 'Against made-up accounts; 0: not looked at'],
  'cy.ht.edit_back': ['上热门以后改了正文或图片，回到本城', 'Changed while hot, back to its city'], 'cy.ht.edit_back_hint': ['自动的档位下一轮恢复，要放行的档位重新等放行', 'Tiers that go by themselves return at the next count; those that wait, wait again'],
  'cy.ht.gamed_days': ['刷热度被认定以后，只在本城', 'After heat is found made up, local for'], 'cy.ht.gamed_days_hint': ['这条热度清零；这个账号（商家按品牌）的动态这段时间只在本城显示', 'That post\'s heat is zero; the account\'s posts (a store\'s by brand) stay in their city this long'],
  // what makes the platform look first (§10)
  'cy.ht.guard': ['可疑提醒', 'What the platform looks at first'],
  'cy.ht.guard_hint': ['下面任何一条中了，这条动态标“可疑”，停在现在的范围，等平台看过再继续往外扩。只看热度到第 1 档一半以上的动态。',
    'A post that meets one of these is marked doubtful and goes no further than it is until the platform has looked. Only posts at half the first tier\'s heat or more are looked at.'],
  'cy.ht.surge_people': ['一小时内点赞或评论的人数达到', 'People who liked or commented within an hour'], 'cy.ht.surge_people_hint': ['短时间涨得很快；0 = 不看这一条', 'A fast rise; 0: not looked at'],
  'cy.ht.surge_cold': ['并且其中没下过单的超过', 'and more of them never ordered than'], 'cy.ht.surge_cold_hint': ['下过单的顾客多，涨得快也不算可疑', 'Fast from people who ordered is not doubtful'],
  'cy.ht.mutual_people': ['和作者互相点赞的人达到', 'People who like each other\'s posts with the writer'], 'cy.ht.mutual_people_hint': ['最近几天作者也给他们的动态点过赞；0 = 不看这一条', 'The writer liked their posts too in the last days; 0: not looked at'],
  'cy.ht.mutual_share': ['并且占点赞评论人数超过', 'and they are more of those behind the post than'], 'cy.ht.mutual_share_hint': ['朋友之间互相点赞很正常，占比高才提醒', 'Friends like each other\'s posts: only a large part is doubtful'],
  'cy.ht.bait_words': ['诱导互动的词（“点赞抽奖”“评论送”这类）在“词库”里维护，正文里有这些词的动态也会标“可疑”。', 'Words that ask for likes ("like and win") are kept under "Words": a post with one is marked doubtful too.'],
  'cy.ht.persons': ['人', 'people'],
  // by country (§6.5)
  'cy.ht.by_country': ['按国家', 'By country'],
  'cy.ht.by_country_hint': ['默认动态不出国，各国都用上面的档位表。某个国家地方小或地方大，可以单独设档位；出的一头和收的一头都打开，热门动态才会出国，出国以后照样按公里数算（到了“全国”档的，对方国家的城市都能看到）。',
    'Posts stay in their country by default and every country goes by the tiers above. A country may have its own tiers; a hot post crosses a border only where the one lets it out and the other takes it in, and is then read by its km as at home (one at "the whole country", in every city over there).'],
  'cy.ht.cc_tiers': ['档位', 'Tiers'], 'cy.ht.cc_same': ['用平台的档位表', 'The platform\'s'], 'cy.ht.cc_own': ['单独设', 'Its own'],
  'cy.ht.cc_out': ['热门动态可以出国', 'Its hot posts are read abroad'], 'cy.ht.cc_in': ['接收别国的热门动态', 'Reads hot posts from abroad'],
  'cy.ht.cc_none': ['还没有国家开了广场城市', 'No country has a city in the plaza yet'],
  'cy.ht.cc_cross': ['现在会出国的：{list}', 'Crossing now: {list}'], 'cy.ht.cc_cross_none': ['现在没有哪两个国家互相打开，动态都不出国。', 'No two countries are open to each other: no post leaves its country.'],
  'cy.ht.cc_pair': ['{from} → {to}', '{from} → {to}'],
  'cy.ht.cc_tiers_of': ['{name}的档位表', 'Tiers of {name}'],
  'cy.ht.cc_city': ['单个城市不想接收外地热门，在“广场城市”里关。', 'A single city that should read none from afar is switched off under "Plaza cities".'],
  'cy.ht.fixed2': ['先固定的三个数：降档等 6 小时、发出满 30 天不再跨地区、进“热门”标签页最低热度 20。', 'Fixed for now: a tier lost after 6 hours below it, nothing further after 30 days, at least a heat of 20 for the tab "Hot".'],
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
  'cy.ht.d.far_max': ['外地热门最多占多少', 'How many from afar'], 'cy.ht.d.hot_tab': ['“热门”标签页', 'The tab "Hot"'], 'cy.ht.d.show_heat': ['卡片上显示热度数字', 'The number on a hot card'],
  'cy.ht.d.hold_reports': ['有举报先不往外扩', 'Reports hold it'], 'cy.ht.d.new_share': ['新顾客比例', 'Share of new customers'], 'cy.ht.d.edit_back': ['改了正文回本城', 'Changed, back home'],
  'cy.ht.d.gamed_days': ['刷热度后限本城天数', 'Days local after made-up heat'],
  'cy.ht.d.surge_people': ['一小时内人数', 'People within an hour'], 'cy.ht.d.surge_cold': ['其中没下过单的比例', 'Share who never ordered'],
  'cy.ht.d.mutual_people': ['互相点赞的人数', 'People who like each other'], 'cy.ht.d.mutual_share': ['互相点赞的比例', 'Share who like each other'],
  'cy.ht.d.countries': ['{name}的单独设置', 'What {name} sets apart'], 'cy.ht.d.yes': ['开', 'on'], 'cy.ht.d.no': ['关', 'off'],
  'cy.ht.d.fromto': ['{k}：{from} → {to}', '{k}: {from} → {to}'], 'cy.ht.d.changed': ['改了{k}', '{k} changed'],
  'cy.ht.try_btn': ['先试算', 'Try first'], 'cy.ht.save': ['保存', 'Save'], 'cy.ht.saved': ['已保存，5 分钟内生效', 'Saved: in force within 5 minutes'],
  'cy.ht.reset': ['恢复默认', 'Defaults'], 'cy.ht.dirty': ['有没保存的改动', 'Changes not saved'],
  'cy.ht.save_hint': ['改了以后 5 分钟内生效，每次修改都有记录', 'In force within 5 minutes; every change is noted'],
  // 试算
  'cy.ht.try_intro': ['拿最近 {days} 天进广场的 {n} 条动态，按“规则”页上现在的数字（保存没保存都算）重算一遍。试算和正式计算是同一段程序。',
    'The {n} posts of the last {days} days counted again by the numbers on "Rules" as they stand, saved or not. The same code as the real count.'],
  'cy.ht.try_capped': ['动态太多，只算了最新的 {n} 条。', 'Too many posts: only the newest {n} were counted.'],
  'cy.ht.missing': ['有 {n} 个数字框是空的（标红的）。填上数字才能保存和试算；不想用的那一条填 0。', '{n} box(es) of numbers are empty (marked red). Fill them in to save or try; put 0 where a rule is not to be used.'],
  'cy.ht.try_nothing': ['还没有算出来。改好数字再点“重新试算”。', 'Nothing worked out yet. Put the numbers right and press "Try again".'],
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
  'cy.ht.p_intro_on': ['所有有热度的动态和平台手动处理过的动态，等放行的排最前，然后是可疑的，其余按热度从高到低，每 5 分钟更新。',
    'Every post with a heat or in the platform\'s hand: those waiting first, then the doubtful, then the hottest, every 5 minutes.'],
  'cy.ht.f_wait': ['等放行 {n}', 'Waiting {n}'], 'cy.ht.f_suspect': ['可疑 {n}', 'Doubtful {n}'], 'cy.ht.f_far': ['已在外地 {n}', 'Read further {n}'], 'cy.ht.f_manual': ['平台推荐 {n}', 'Pushed {n}'],
  'cy.ht.f_local': ['限本城 {n}', 'Kept local {n}'], 'cy.ht.f_held': ['不放 {n}', 'Held {n}'],
  'cy.ht.find': ['按编号找动态', 'Find a post by number'], 'cy.ht.find_go': ['打开', 'Open'],
  'cy.ht.h_reach': ['展示范围', 'Read'],
  'cy.ht.r_home': ['只在本城', 'In its city only'], 'cy.ht.r_km': ['多 {km} 公里', '{km} km further'], 'cy.ht.r_all': ['全国', 'The whole country'],
  'cy.ht.r_cities': ['{n} 个外地城市', '{n} cities from afar'], 'cy.ht.r_until': ['到 {t}', 'until {t}'],
  'cy.ht.s_wait_suspect': ['可疑，等平台看', 'Doubtful: waiting'],
  'cy.ht.s_flag_surge': ['可疑：短时间涨得快', 'Doubtful: a fast rise'], 'cy.ht.s_flag_mutual': ['可疑：互相点赞', 'Doubtful: likes traded'], 'cy.ht.s_flag_bait': ['可疑：诱导互动', 'Doubtful: asks for likes'],
  'cy.ht.s_flag_ok': ['可疑提醒，平台已看过', 'Was doubtful; looked at'],
  'cy.ht.pass_ok': ['没问题', 'Nothing wrong'],
  'cy.ht.x_flag_hint': ['平台没看之前，这条动态停在现在的范围。点“没问题”就照热度继续；有问题可以“不放”“只在本城”或“认定刷热度”。',
    'Until the platform has looked, the post goes no further than it is. "Nothing wrong" lets it go by its heat; otherwise hold it, keep it local or find its heat made up.'],
  'cy.ht.s_wait_review': ['等放行', 'Waiting'], 'cy.ht.s_wait_new': ['等放行：新顾客多', 'Waiting: mostly new'], 'cy.ht.s_wait_reports': ['有举报，先不扩', 'Reports: no further'],
  'cy.ht.s_manual': ['平台推荐', 'Pushed'], 'cy.ht.s_local': ['限本城', 'Kept local'], 'cy.ht.s_held': ['不放', 'Held'], 'cy.ht.s_gamed': ['认定刷热度', 'Heat made up'],
  'cy.ht.s_far_off': ['作者关了跨地区', 'Writer says no'],
  'cy.ht.pass': ['放行', 'Let through'], 'cy.ht.hold': ['不放', 'Hold'],
  // the platform's hand, in the drawer
  'cy.ht.x_title': ['展示范围', 'How far it is read'],
  'cy.ht.x_now': ['现在：{what}', 'Now: {what}'], 'cy.ht.x_ok': ['已放行到多 {km} 公里', 'Let through to {km} km further'], 'cy.ht.x_ok_all': ['已放行到全国', 'Let through to the whole country'],
  'cy.ht.x_auto': ['跟着热度走', 'By its heat'], 'cy.ht.x_local': ['只在本城', 'In its city only'], 'cy.ht.x_push': ['手动推远', 'Push further'], 'cy.ht.x_gamed': ['认定刷热度', 'Heat made up'],
  'cy.ht.x_km': ['推到多远', 'How far'], 'cy.ht.x_days': ['保持多久', 'For how long'], 'cy.ht.x_day_n': ['{n} 天', '{n} days'], 'cy.ht.x_date': ['到指定日期', 'Until a date'],
  'cy.ht.x_always': ['一直，到平台改回来', 'Until the platform changes it'],
  'cy.ht.x_note': ['原因（会告诉作者，作者可以申诉）', 'Why (the writer is told and may appeal)'], 'cy.ht.x_note_ph': ['比如：评论里大多是今天注册的账号', 'For example: most who commented signed up today'],
  'cy.ht.x_do': ['确定', 'Do it'], 'cy.ht.x_cancel': ['取消', 'Cancel'],
  'cy.ht.x_push_hint': ['手动推远的在顾客端标“平台推荐”，不标“热门”；到期回到“跟着热度走”。', 'A post pushed by hand says "Featured", not "Hot", to readers; when the time is over it goes by its heat again.'],
  'cy.ht.x_gamed_hint': ['这条动态的热度清零；{n} 天内这个账号的动态只在本城显示。会通知作者，可以申诉。', 'This post\'s heat is set to zero; for {n} days the account\'s posts stay in their city. The writer is told and may appeal.'],
  'cy.ht.x_hold_hint': ['留在现在的范围，热度再涨也不再往外扩。会通知作者，可以申诉。', 'It stays as far as it is, whatever its heat. The writer is told and may appeal.'],
  'cy.ht.x_local_hint': ['马上从别的城市收回。会通知作者，可以申诉。', 'It comes back from the other cities at once. The writer is told and may appeal.'],
  'cy.ht.x_done': ['已处理', 'Done'],
  'cy.ht.e_off': ['热度现在没有打开（关着，或者只在观察），推不出去；先在规则里打开', 'Posts are not taken further now (the heat is off, or only watched): turn it on in the rules first'],
  'cy.ht.e_not_waiting': ['这条动态现在不在等放行', 'This post is not waiting now'], 'cy.ht.e_not_live': ['这条动态不在广场里，或者发出已经超过 30 天', 'This post is not in the plaza, or went out more than 30 days ago'],
  'cy.ht.e_gamed': ['这条动态已经认定过刷热度', 'The heat of this post was found made up already'],
  'cy.ht.e_far_off': ['作者关了“热门时让更远的城市看到”，不能推远', 'Its writer does not let cities further away read their posts'],
  'cy.ht.e_stays': ['这位作者有动态被认定刷热度，这段时间他的动态只在本城，不能推远', 'A heat of this writer was found made up: their posts stay in their city for now'],
  'cy.ht.c_title': ['哪些城市能看到', 'The cities that read it'], 'cy.ht.c_home': ['本城', 'own city'], 'cy.ht.c_km': ['{km} 公里', '{km} km'], 'cy.ht.c_past': ['已收回', 'no longer'],
  'cy.ht.c_views': ['看过', 'Seen'], 'cy.ht.c_opens': ['点开', 'Opened'], 'cy.ht.c_enters': ['进店', 'To the store'],
  'cy.ht.c_far_pct': ['点开的人里，外地城市占 {pct}%', '{pct}% of those who opened it did from another city'],
  'cy.ht.l.out': ['展示范围扩到多 {km} 公里', 'Read {km} km further'], 'cy.ht.l.out_all': ['展示范围扩到全国', 'Read in the whole country'],
  'cy.ht.l.in': ['展示范围收到多 {km} 公里', 'Back to {km} km further'], 'cy.ht.l.in0': ['收回到本城', 'Back in its city'],
  'cy.ht.l.pass': ['{by} 放行', '{by} let it through'], 'cy.ht.l.hold': ['{by} 不放：{note}', '{by} held it: {note}'],
  'cy.ht.l.manual': ['{by} 手动推远', '{by} pushed it further'], 'cy.ht.l.local': ['{by} 限本城：{note}', '{by} kept it local: {note}'],
  'cy.ht.l.auto': ['{by} 改回跟着热度走', '{by} gave it back to its heat'], 'cy.ht.l.gamed': ['{by} 认定刷热度：{note}', '{by} found its heat made up: {note}'],
  'cy.ht.l.expire': ['平台设的期限到了，回到跟着热度走', 'The platform\'s time is over: by its heat again'], 'cy.ht.l.edit': ['作者改了内容，回到本城', 'Changed by its writer: back in its city'],
  'cy.ht.l.flag': ['标为可疑', 'Marked doubtful'],
  'cy.ht.l.flag_surge': ['标为可疑：一小时内 {a} 人点赞或评论，其中 {b} 人没下过单', 'Marked doubtful: {a} people liked or commented within an hour, {b} of whom never ordered'],
  'cy.ht.l.flag_mutual': ['标为可疑：点赞评论的 {b} 人里，{a} 人和作者互相点赞', 'Marked doubtful: of the {b} people behind it, {a} and the writer like each other\'s posts'],
  'cy.ht.l.flag_bait': ['标为可疑：正文里有诱导互动的词“{word}”', 'Marked doubtful: the text has "{word}", a word that asks for likes'],
  'cy.ht.l.far_off': ['作者关了“热门时让更远的城市看到”，回到本城', 'Its writer switched "let cities further away read it" off: back in its city'],
  'cy.ht.f_all': ['全部 {n}', 'All {n}'], 'cy.ht.f_tier': ['过了第 1 档 {n}', 'Past the first tier {n}'], 'cy.ht.f_country': ['国家', 'Country'], 'cy.ht.f_any': ['所有国家', 'Every country'],
  'cy.ht.h_post': ['动态', 'Post'], 'cy.ht.h_from': ['来自', 'From'], 'cy.ht.h_heat': ['热度', 'Heat'], 'cy.ht.h_tier': ['档位', 'Tier'], 'cy.ht.h_note': ['情况', 'Notes'],
  'cy.ht.today': ['今天 {n}', 'today {n}'], 'cy.ht.below': ['没到第 1 档', 'Below the first tier'],
  'cy.ht.would_km': ['打开后多 {km} 公里', '{km} km further once on'], 'cy.ht.would_all': ['打开后全国', 'The whole country once on'],
  'cy.ht.n_auto': ['自动', 'By itself'], 'cy.ht.n_review': ['要先放行', 'The platform first'], 'cy.ht.n_stays': ['话题不参加', 'Stays at home'],
  'cy.ht.n_new': ['新顾客占 {pct}%', '{pct}% new customers'], 'cy.ht.n_reports': ['有举报没处理', 'Reports open'],
  'cy.ht.store': ['商家', 'Store'], 'cy.ht.customer': ['顾客', 'Customer'],
  'cy.ht.detail': ['明细', 'Details'], 'cy.ht.p_none': ['还没有动态有热度', 'No post has a heat yet'], 'cy.ht.p_none_f': ['这一类现在没有动态', 'None of this kind now'], 'cy.ht.open_post': ['打开动态', 'Open the post'],
  'cy.ht.d_title': ['热度明细', 'The heat, taken apart'], 'cy.ht.d_curve': ['最近 7 天的热度', 'The last 7 days'],
  'cy.ht.d_people': ['{n} 人', '{n} people'], 'cy.ht.d_new': ['新顾客 {n} 人', '{n} new'], 'cy.ht.d_calc': ['{n} 人 × {p}', '{n} × {p}'],
  'cy.ht.d_reports': ['{n} 分 × {p}', '{n} × {p}'], 'cy.ht.d_total': ['热度', 'Heat'], 'cy.ht.d_round': ['四舍五入，最低 0', 'Rounded, never below 0'],
  'cy.ht.d_log': ['记录', 'Notes'], 'cy.ht.d_up': ['热度 {heat}，到第 {tier} 档', 'Heat {heat}: tier {tier} reached'],
  'cy.ht.d_down': ['热度 {heat}，回到第 {tier} 档', 'Heat {heat}: back to tier {tier}'], 'cy.ht.d_down0': ['热度 {heat}，低于第 1 档', 'Heat {heat}: below the first tier'],
  'cy.ht.d_sent': ['{t} 发出', 'Out {t}'], 'cy.ht.d_out': ['发出', 'Went out'], 'cy.ht.d_gone': ['这条动态现在不在广场里，或者发出已经超过 30 天，没有热度。', 'This post is not in the plaza now, or went out more than 30 days ago: it has no heat.'],
  'cy.ht.run': ['现在重算', 'Work out now'], 'cy.ht.run_done': ['算好了，{n} 条有变化', 'Done: {n} changed'],
  'cy.ht.close': ['关闭', 'Close'], 'cy.ht.prev': ['上一页', 'Previous'], 'cy.ht.next': ['下一页', 'Next'],
})
