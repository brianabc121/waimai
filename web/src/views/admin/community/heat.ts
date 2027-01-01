// The platform's side of the posts' heat (docs/PLAZA_RECO_DESIGN.md §7, §12.2–
// 12.4; the pages are docs/PLAZA_HEAT_DESIGN.md §9's): the rules, their "试算"
// on the last 30 days, and the posts with a heat: how far each is read, and
// the platform's hand on it. Texts are [zh, en].
import { get, post, put } from '../../../api'
import { extend } from '../../../i18n'
import { qs } from '../util'

// A tier (§7.4): how far it reaches (km further than a city's circle, 全国,
// 各地: abroad too), where it starts (auto: worked out every night, the heat
// of the post at the top pct in a hundred of its country's posts, never below
// floor; else at heat), how many people must have done more than look, and
// whether it goes out by itself or once the platform let it
export type HeatScope = 'km' | 'country' | 'world'
export interface HeatTier { scope: HeatScope; km?: number; auto?: boolean; pct?: number; floor?: number; heat?: number; people: number; gate: 'auto' | 'review' }
// what a country sets apart: its own tiers (none: the platform's), and
// whether it stays out of what crosses borders (RC15: open unless switched
// off: out_off keeps its posts in, in_off takes none from abroad)
export interface HeatCountry { tiers?: HeatTier[]; out_off?: boolean; in_off?: boolean }
export interface HeatRules {
  points: Record<string, number>
  // what a person did counts half after half_hours, not at all after window_days
  half_hours: number; window_days: number
  // how much of a person a new customer, a follower or group mate, and a
  // reader from outside the writer's city count as
  new_factor: number; fan_factor: number; far_factor: number
  // the quality factor: between q_min and q_max, 1 while fewer than q_views
  // people met the post, with q_pad average readers put in; base_default: the
  // average while there are too few posts to say; neg_cap: 不感兴趣 takes at
  // most this many in a hundred of a post's points
  q_min: number; q_max: number; q_pad: number; q_views: number; base_default: number; neg_cap: number
  tiers: HeatTier[]
  // near_km: 周边; step_views, step_min: once this many readers of a tier's
  // scope met a post, what they made of it against the average, and below
  // step_min it goes back one tier (RC24); stop_days: out this long, a post
  // rises no further; rank_min: a country with fewer posts in 30 days goes by
  // the platform's numbers
  near_km: number; step_views: number; step_min: number; stop_days: number; rank_min: number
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
// what the night worked out for a country ('' first: the platform's): where
// its tiers start today, the points a reader of each kind of post brings on
// average, from how many posts (src: own, the country's; all, the
// platform's; none, too few anywhere: the floors and base_default)
export interface HeatToday { country: string; cuts: number[]; bases: Record<string, number>; posts: number; src: 'own' | 'all' | 'none' }
export interface HeatRulesPage { rules: HeatRules; defaults: HeatRules; log: HeatChange[]; hot: number; ran_at?: string; countries: string[]; today: HeatToday[]; night_at?: string }

export interface HeatPostRow {
  id: number; body: string; thumb?: string; author: string; store: boolean; city: string; country: string; topic: string; at: string
  heat: number; tier: number; today: number; new_pct: number; reports: number; takes: boolean
  // what the heat is made of: base the points, q the quality factor times a
  // hundred, people those who did more than look, views those who met it;
  // far_views of them from outside its city and far_q what those made of it
  // against the average, times a hundred; form: the kind it is held against
  base: number; q: number; people: number; views: number; far_views: number; far_q: number; form: HeatForm
  // back: the tier the readers there sent it back from (RC24)
  back?: number
  // how far it is read now: km past a city's circle (reach_all: its whole
  // country; reach_world: abroad too), the tier that is, in how many cities
  // from afar; mode: by its heat, held, pushed by hand, kept local; wait: why
  // it is not as far as its tier
  reach_km: number; reach_all?: boolean; reach_world?: boolean; reach_tier: number; cities: number
  mode: HeatMode; until?: string; wait?: '' | 'review' | 'new' | 'reports' | 'suspect'; gamed?: boolean
  // flag: why the platform should look at it (its heat rose fast from people
  // who never ordered, people who like each other, words that ask for likes);
  // flag_ok: it did
  flag?: HeatFlag; flag_ok?: boolean
}
export type HeatForm = 'note' | 'video' | 'store'
export type HeatFlag = 'surge' | 'mutual' | 'bait'
export type HeatMode = 'auto' | 'held' | 'manual' | 'local'
export type HeatState = '' | 'wait' | 'suspect' | 'far' | 'manual' | 'local' | 'held' | 'back'
export interface HeatPostList { posts: HeatPostRow[]; total: number; all: number; tiered: number; waiting: number; suspect: number; far: number; hand: number; local: number; held: number
  rules: HeatRules; countries: string[]; ran_at?: string }
export interface HeatCity { id: number; name: string; home?: boolean; now?: boolean; km?: number; views: number; opens: number; enters: number }
export type HeatLogWhat = 'up' | 'down' | 'out' | 'in' | 'back' | 'pass' | 'hold' | 'manual' | 'local' | 'auto' | 'gamed' | 'expire' | 'edit' | 'far_off' | 'flag'
// a push goes to a scope (RC27): near (周边), country, world, or km further
export interface ReachIn { do: 'pass' | 'hold' | 'auto' | 'local' | 'manual' | 'gamed'; scope?: 'near' | 'km' | 'country' | 'world'; km?: number; days?: number; until?: string; note?: string }
export interface HeatLine { kind: string; people: number; new: number; counted: number; points: number; heat: number }
export interface HeatPostDetail extends HeatPostRow {
  lines: HeatLine[]; report_heat: number; curve: { at: string; heat: number }[]
  log: { at: string; heat: number; tier: number; what: HeatLogWhat; reach_km: number; by?: string; note?: string }[]; rules: HeatRules; live: boolean
  // its own city and those that read it from afar; the part of those who
  // opened it that did from another city; how far the platform let it
  // through, where it holds or pushed it, and whether its writer lets it go
  city_list: HeatCity[]; far_pct: number; ok_km: number; set_km: number; far_ok: boolean
  // avg: the points a reader of a post of its kind brings on average; cuts:
  // where the tiers of its country start today; next, next_people: what it
  // is missing to the next tier
  avg: number; cuts: number[]; next: number; next_people: number
}

export interface HeatTryBand { from: number; to: number; tier: number; posts: number }
export interface HeatTryCity { id: number; name: string; country: string; own: number; gain: number; from: { name: string; posts: number }[] }
// was_tier, was_peak: by the rules as they are saved
export interface HeatTryPost { id: number; body: string; author: string; store: boolean; city: string; topic: string; at: string; peak: number; peak_at: string; people: number; tier: number; takes: boolean
  was_tier: number; was_peak: number }
export interface HeatTry {
  days: number; posts: number; capped: boolean; bands: HeatTryBand[]; far: number; review: number
  cities: HeatTryCity[]; alts: { heat: number; posts: number; per_day: number }[]; top: HeatTryPost[]
  // cuts: where the tiers would start, worked out from these posts as a night
  // does; up, down: the posts that would reach a higher and a lower tier than
  // by the saved rules, and the first of them
  // tiers: of far, how many reach each tier of the platform's table
  cuts: number[]; tiers: number[]; up: number; down: number; moves: HeatTryPost[]
}

// what people do, in the order of the page; dislike and report take off
export const HEAT_KINDS = ['open', 'read', 'like', 'save', 'comment', 'comment_short', 'replied', 'share', 'follow'] as const
export const HEAT_FORMS: HeatForm[] = ['note', 'video', 'store']
export const HEAT_TIERS_MAX = 6

const A = '/admin/community/heat'
export const heatRules = () => get<HeatRulesPage>(`${A}/rules`)
export const saveHeatRules = (r: HeatRules) => put<HeatRules>(`${A}/rules`, r)
export const tryHeatRules = (r: HeatRules) => post<HeatTry>(`${A}/try`, r)
export const heatPosts = (tier: number, country: string, page: number, state: HeatState = '') => get<HeatPostList>(`${A}/posts${qs({ tier, country, state, page, page_size: 20 })}`)
export const heatPost = (id: number) => get<HeatPostDetail>(`${A}/posts/${id}`)
// the platform's hand on a post's reach; answers the post as it is after
export const setReach = (id: number, r: ReachIn) => post<HeatPostDetail>(`${A}/posts/${id}/reach`, r)
// reach_km of a post read in its whole country, and of one read abroad too
export const HEAT_ALL_KM = 20000
export const HEAT_WORLD_KM = 40000
export const runHeat = () => post<{ changed: number; night: number }>(`${A}/run`)

// cleanTiers is a table as the server takes it: only what a tier of its kind has.
export function cleanTiers(list: HeatTier[]): HeatTier[] {
  const n = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? Math.round(v) : 0)
  return list.map(x => ({
    scope: x.scope, ...(x.scope === 'km' ? { km: n(x.km) } : {}),
    ...(x.auto ? { auto: true, pct: n(x.pct), floor: n(x.floor) } : { heat: n(x.heat) }),
    people: n(x.people), gate: x.gate,
  }))
}

// cleanRules is the rules as the server takes them (a box that was emptied is
// not sent: heatForm.ts blanks).
export function cleanRules(r: HeatRules): HeatRules {
  const n = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? v : 0)
  const i = (v: unknown) => Math.round(n(v))
  const points: Record<string, number> = {}
  for (const k of [...HEAT_KINDS, 'dislike', 'report']) points[k] = n(r.points[k])
  // a country that sets nothing apart is not sent
  const countries: Record<string, HeatCountry> = {}
  for (const cc of Object.keys(r.countries ?? {}).sort()) {
    const c = r.countries[cc], own = cleanTiers(c.tiers ?? [])
    if (!own.length && !c.out_off && !c.in_off) continue
    countries[cc] = { ...(own.length ? { tiers: own } : {}), ...(c.out_off ? { out_off: true } : {}), ...(c.in_off ? { in_off: true } : {}) }
  }
  return {
    points, half_hours: i(r.half_hours), window_days: i(r.window_days), new_factor: n(r.new_factor), fan_factor: n(r.fan_factor), far_factor: n(r.far_factor),
    q_min: n(r.q_min), q_max: n(r.q_max), q_pad: i(r.q_pad), q_views: i(r.q_views), base_default: n(r.base_default), neg_cap: i(r.neg_cap),
    tiers: cleanTiers(r.tiers),
    near_km: i(r.near_km), step_views: i(r.step_views), step_min: n(r.step_min), stop_days: i(r.stop_days), rank_min: i(r.rank_min),
    far_max: i(r.far_max), hot_tab: !!r.hot_tab, show_heat: !!r.show_heat,
    hold_reports: !!r.hold_reports, new_share: i(r.new_share), edit_back: !!r.edit_back, gamed_days: i(r.gamed_days),
    countries,
    surge_people: i(r.surge_people), surge_cold: i(r.surge_cold),
    mutual_people: i(r.mutual_people), mutual_share: i(r.mutual_share),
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
  'cy.heat': ['推荐和热度', 'Recommendations & heat'],
  'cy.ht.tab_board': ['总览', 'Overview'], 'cy.ht.tab_rules': ['热度规则', 'Heat rules'], 'cy.ht.tab_reco': ['推荐规则', 'For-you rules'], 'cy.ht.tab_look': ['查一查', 'Look up'], 'cy.ht.tab_try': ['试算', 'Try'],
  'cy.ht.try_heat': ['热度试算', 'Try the heat'], 'cy.ht.try_reco': ['推荐试算', 'Try “For you”'], 'cy.ht.tab_posts': ['热门动态', 'Hot posts'], 'cy.ht.tab_tags': ['兴趣标签', 'Interest tags'],
  'cy.ht.intro': ['广场里每条动态都有一个热度值：互动分（点开、认真看、点赞、收藏、评论、分享、关注，越新越值钱）乘质量系数（看到的人里愿意互动的多不多，和同类动态比），每 5 分钟算一次。热度到了下面的档位，这条动态就给更远的人看：周边、全国、各地。', 'Every post in the plaza has a heat: the points of what people did with it (opened, read, liked, saved, commented, shared, followed; the newer the more) times a quality factor (how many of those who met it did something, against posts of its kind), worked out every 5 minutes. Past a tier below, a post is read further away: nearby, the whole country, everywhere.'],
  'cy.ht.always': ['热度一直在算，到了档位的动态自动给更远的城市看', 'The heat is always worked out, and a post that reaches a tier is read further away'],
  'cy.ht.always_hint': ['这里没有总开关。想让某条动态留在本城，在“热门动态”里点开它选“只在本城”；想让一个城市不收外面的内容，在“广场城市”里去掉“接收外面的内容”；最高档按档位表先等平台放行。',
    'There is no switch over this. To keep one post in its city, open it under "Hot posts" and choose "In its city only"; to keep posts from elsewhere out of a city, untick "Reads posts from elsewhere" under "Plaza cities"; the top tier waits for the platform as the table says.'],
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
  'cy.ht.by_country_hint': ['到了“各地”这一档的动态，默认就给国外读得懂这种语言的人看。哪个国家的动态不想出国，或者不想收别国的，在这里关；地方小或地方大的国家可以单独设档位。', 'A post at the tier "everywhere" is read abroad by those who read its language. Switch off here a country whose posts should stay in, or that should take none; a country may have its own tiers.'],
  'cy.ht.cc_tiers': ['档位', 'Tiers'], 'cy.ht.cc_same': ['用平台的档位表', 'The platform\'s'], 'cy.ht.cc_own': ['单独设', 'Its own'],
  'cy.ht.cc_out': ['热门动态可以出国', 'Its hot posts are read abroad'], 'cy.ht.cc_in': ['接收别国的热门动态', 'Reads hot posts from abroad'],
  'cy.ht.cc_none': ['还没有国家开了广场城市', 'No country has a city in the plaza yet'],
  'cy.ht.cc_tiers_of': ['{name}的档位表', 'Tiers of {name}'],
  'cy.ht.cc_city': ['单个城市不想接收外面的内容，在“广场城市”里关。', 'A single city that should read nothing from elsewhere is switched off under "Plaza cities".'],
  'cy.ht.fixed2': ['固定的两个数：降档等 6 小时；进“热门”标签页最低热度 20。', 'Fixed: a tier lost after 6 hours below it; at least a heat of 20 for the tab "Hot".'],
  'cy.ht.now': ['现在有 {n} 条动态过了第 1 档', '{n} posts are past the first tier now'],
  'cy.ht.ran': ['上次计算 {t}', 'Last worked out {t}'], 'cy.ht.never': ['还没算过', 'Not worked out yet'],
  // how the heat is made
  'cy.ht.how': ['互动分', 'The points'], 'cy.ht.how_hint': ['每人每种互动只算一次，越新越值钱', 'Each person once for each kind; the newer the more'],
  'cy.ht.k.like': ['点赞', 'Likes'], 'cy.ht.k.comment': ['评论', 'Comments'], 'cy.ht.k.share': ['分享', 'Shares'], 'cy.ht.k.open': ['点开看详情', 'Opens'],
  'cy.ht.k.report': ['被举报', 'Reports'],
  'cy.ht.kh.like': ['点了又取消的不算', 'A like taken back does not count'],
  'cy.ht.kh.comment': ['5 个字以上；同一个人评论几条都只算一次；商家回复不算', 'Five letters or more; a person once, however many comments; the store\'s answers do not count'],
  'cy.ht.kh.share': ['复制链接、转给朋友、存图转发', 'Copying the link, passing it on, saving the picture'],
  'cy.ht.kh.open': ['只是刷到（曝光）不算', 'Only seeing it in the list does not count'],
  'cy.ht.kh.report': ['还没处理完的举报；平台判没有违规就加回来', 'Reports not yet decided; back when the platform finds nothing wrong'],
  'cy.ht.per_person': ['分 / 人', 'per person'], 'cy.ht.per_report': ['分 / 条', 'per report'],
  'cy.ht.window': ['最多算最近几天的互动', 'Count the last days only'], 'cy.ht.window_hint': ['超过这么多天的互动完全不算', 'Older ones do not count at all'],
  'cy.ht.days': ['天', 'days'],
  'cy.ht.new': ['新顾客算几个人', 'A new customer counts as'], 'cy.ht.new_hint': ['注册不到 {n} 天、还没下过单的顾客', 'Signed up less than {n} days ago and never ordered'],
  'cy.ht.people': ['个人', 'of a person'],
  'cy.ht.fixed': ['固定不算的：作者自己、受限账号、被停用的账号、没登录的人、平台运营号。发出超过 30 天、热度已经是 0 的动态不再算。', 'Never counted: the writer, limited accounts, accounts switched off, people not signed in, the platform\'s own accounts. A post out for more than 30 days with no heat left is no longer worked out.'],
  // tiers
  'cy.ht.tiers': ['档位：热度到多少，给多远的人看', 'Tiers: at what heat, read how far'],
  'cy.ht.tier': ['第 {n} 档', 'Tier {n}'],
  'cy.ht.t_gate': ['怎么放', 'How'], 'cy.ht.t_posts': ['最近 30 天会有', 'In the last 30 days'],
  'cy.ht.km': ['公里', 'km'],
  'cy.ht.gate.auto': ['自动', 'By itself'], 'cy.ht.gate.review': ['先由平台放行', 'The platform first'],
  'cy.ht.n_posts': ['{n} 条', '{n}'], 'cy.ht.try_first': ['试算后显示', 'After a try'],
  'cy.ht.add_tier': ['＋ 加一档', '+ A tier'], 'cy.ht.tiers_max': ['最多 6 档；每一档要比上一档给更远的人看、门槛更高', 'Six at most; each reaches further and asks for more than the one before'],
  'cy.ht.drop_tier': ['去掉这一档', 'Remove this tier'],
  'cy.ht.reach_note': ['“延伸”是在城市圈（一般 100 公里）的半径外再加：{list}。', '"Further" is added outside a city\'s circle (100 km as a rule): {list}.'],
  'cy.ht.reach_km': ['第 {n} 档 = 离这条动态 {km} 公里内的城市能看到', 'tier {n} = cities within {km} km of the post'],
  'cy.ht.reach_all': ['第 {n} 档 = 全国的城市都能看到', 'tier {n} = every city of the country'],
  'cy.ht.no_tiers': ['没有档位：只算热度，哪条都不会跨地区。', 'No tiers: the heat is worked out and no post is read further away.'],
  // topics
  // the log and the buttons
  'cy.ht.log': ['改动记录', 'Changes'], 'cy.ht.log_none': ['还没改过', 'None yet'],
  'cy.ht.d.window_days': ['只算最近几天', 'Days counted'], 'cy.ht.d.new_factor': ['新顾客算几个人', 'A new customer'],
  'cy.ht.d.tiers': ['档位表', 'The tiers'], 'cy.ht.d.points': ['{k}的分数', 'Points of {k}'],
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
  'cy.ht.wide': ['有 {n} 个数字超出了能填的范围（标红的，点进去能看到最小和最大）。改好才能保存和试算。', '{n} number(s) are past what they may be (marked red; the box says the least and the most). Put them right to save or try.'],
  'cy.ht.order': ['第 {n} 档要比上一档推得更远、热度更高、人数不能更少（自动算的：占比更小，保底不能更低）。改好才能保存和试算。', 'Tier {n} must reach further and ask for more heat than the one before it, and no fewer people (worked out by itself: a smaller share, no lower floor). Put it right to save or try.'],
  'cy.ht.order_cc': ['{name} 的第 {n} 档要比上一档推得更远、热度更高、人数不能更少（自动算的：占比更小，保底不能更低）。改好才能保存和试算。', '{name}: tier {n} must reach further and ask for more heat than the one before it, and no fewer people (worked out by itself: a smaller share, no lower floor). Put it right to save or try.'],
  'cy.ht.missing': ['有 {n} 个数字框是空的（标红的）。填上数字才能保存和试算；不想用的那一条填 0。', '{n} box(es) of numbers are empty (marked red). Fill them in to save or try; put 0 where a rule is not to be used.'],
  'cy.ht.try_nothing': ['还没有算出来。改好数字再点“重新试算”。', 'Nothing worked out yet. Put the numbers right and press "Try again".'],
  'cy.ht.try_run': ['重新试算', 'Try again'], 'cy.ht.try_running': ['正在算…', 'Counting…'], 'cy.ht.try_save': ['用这套参数保存', 'Save these numbers'],
  'cy.ht.try_none': ['最近 30 天广场里还没有动态。', 'No posts in the plaza in the last 30 days.'],
  'cy.ht.bands': ['热度分布', 'How hot posts get'], 'cy.ht.bands_hint': ['每条动态取最近 30 天里到过的最高热度', 'Each post by the highest heat it reached in the 30 days'],
  'cy.ht.band_up': ['{n} 以上', '{n} and up'],
  'cy.ht.far': ['会跨地区，占 {pct}', 'read further away, {pct}'], 'cy.ht.far_tier': ['到第 {n} 档，多 {km} 公里', 'reach tier {n}, {km} km further'],
  'cy.ht.far_tier_all': ['到第 {n} 档，全国', 'reach tier {n}, the whole country'], 'cy.ht.far_review': ['其中 {n} 条要先放行', '{n} of them wait for the platform'],
  'cy.ht.alts': ['换个数字看看', 'With another number'], 'cy.ht.alts_hint': ['第 1 档的热度门槛', 'The first tier\'s heat'],
  'cy.ht.alt_heat': ['第 1 档门槛', 'First tier at'], 'cy.ht.alt_posts': ['会跨地区的动态', 'Read further away'], 'cy.ht.alt_pct': ['占全部', 'Of all'],
  'cy.ht.alt_day': ['平均每天新出现', 'New a day'], 'cy.ht.alt_now': ['（现在）', ' (now)'],
  'cy.ht.cities': ['每个城市会多看到什么', 'What each city would read'], 'cy.ht.c_city': ['城市', 'City'], 'cy.ht.c_own': ['自己圈里的动态', 'Its own'],
  'cy.ht.c_gain': ['多看到外地热门', 'From further away'], 'cy.ht.c_from': ['从哪来', 'From'], 'cy.ht.c_none': ['还没有顾客能看到的城市', 'No city customers see yet'],
  'cy.ht.c_from_n': ['{name} {n} 条', '{name} {n}'], 'cy.ht.c_more': ['显示全部 {n} 个城市', 'All {n} cities'],
  'cy.ht.top': ['会到档位的动态', 'Posts that would reach a tier'], 'cy.ht.top_none': ['按这套参数，最近 30 天没有动态到第 1 档。可以把第 1 档的门槛调低再试。',
    'By these numbers no post of the last 30 days reaches the first tier. Try a lower first tier.'],
  'cy.ht.peak': ['最高 {n}', 'peak {n}'], 'cy.ht.stays': ['不出城', 'Stays at home'],
  // the posts
  'cy.ht.p_intro': ['所有有热度的动态和平台手动处理过的动态，等放行的排最前，然后是可疑的，其余按热度从高到低，每 5 分钟更新。',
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
  'cy.ht.x_km': ['推给谁看', 'Read by'], 'cy.ht.x_days': ['保持多久', 'For how long'], 'cy.ht.x_day_n': ['{n} 天', '{n} days'], 'cy.ht.x_date': ['到指定日期', 'Until a date'],
  'cy.ht.x_always': ['一直，到平台改回来', 'Until the platform changes it'],
  'cy.ht.x_note': ['原因（会告诉作者，作者可以申诉）', 'Why (the writer is told and may appeal)'], 'cy.ht.x_note_ph': ['比如：评论里大多是今天注册的账号', 'For example: most who commented signed up today'],
  'cy.ht.x_do': ['确定', 'Do it'], 'cy.ht.x_cancel': ['取消', 'Cancel'],
  'cy.ht.x_push_hint': ['手动推远的在顾客端不带任何标记，和普通动态一样（读者不知道是平台推的）；到期回到“跟着热度走”。', 'A post pushed by hand carries no mark for readers, who are not told the platform pushed it; when the time is over it goes by its heat again.'],
  'cy.ht.x_gamed_hint': ['这条动态的热度清零；{n} 天内这个账号的动态只在本城显示。会通知作者，可以申诉。', 'This post\'s heat is set to zero; for {n} days the account\'s posts stay in their city. The writer is told and may appeal.'],
  'cy.ht.x_hold_hint': ['留在现在的范围，热度再涨也不再往外扩。会通知作者，可以申诉。', 'It stays as far as it is, whatever its heat. The writer is told and may appeal.'],
  'cy.ht.x_local_hint': ['马上从别的城市收回。会通知作者，可以申诉。', 'It comes back from the other cities at once. The writer is told and may appeal.'],
  'cy.ht.x_done': ['已处理', 'Done'],
  'cy.ht.e_not_waiting': ['这条动态现在不在等放行', 'This post is not waiting now'], 'cy.ht.e_not_live': ['这条动态不在广场里，或者已经没有热度了', 'This post is not in the plaza, or has no heat any more'],
  'cy.ht.e_gamed': ['这条动态已经认定过刷热度', 'The heat of this post was found made up already'],
  'cy.ht.e_far_off': ['作者不让更远的地方看到（关了隐私设置里的开关，或者这条选了“只给附近的人看”），不能推远', 'Its writer keeps it near (their privacy switch is off, or this post is for people nearby only): it cannot be pushed further'],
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
  'cy.ht.l.far_off': ['作者不让更远的地方看到（隐私设置，或者这条选了“只给附近的人看”），回到本城', 'Its writer keeps it near (their privacy switch, or this post is for people nearby only): back in its city'],
  'cy.ht.f_all': ['全部 {n}', 'All {n}'], 'cy.ht.f_tier': ['过了第 1 档 {n}', 'Past the first tier {n}'], 'cy.ht.f_country': ['国家', 'Country'], 'cy.ht.f_any': ['所有国家', 'Every country'],
  'cy.ht.h_post': ['动态', 'Post'], 'cy.ht.h_from': ['来自', 'From'], 'cy.ht.h_heat': ['热度', 'Heat'], 'cy.ht.h_note': ['情况', 'Notes'],
  'cy.ht.today': ['今天 {n}', 'today {n}'],
  'cy.ht.n_stays': ['不出城', 'Stays at home'],
  'cy.ht.n_new': ['新顾客占 {pct}%', '{pct}% new customers'], 'cy.ht.n_reports': ['有举报没处理', 'Reports open'],
  'cy.ht.store': ['商家', 'Store'], 'cy.ht.customer': ['顾客', 'Customer'],
  'cy.ht.detail': ['明细', 'Details'], 'cy.ht.p_none': ['还没有动态有热度', 'No post has a heat yet'], 'cy.ht.p_none_f': ['这一类现在没有动态', 'None of this kind now'], 'cy.ht.open_post': ['打开动态', 'Open the post'],
  'cy.ht.d_title': ['热度明细', 'The heat, taken apart'], 'cy.ht.d_curve': ['最近 7 天的热度', 'The last 7 days'],
  'cy.ht.d_people': ['{n} 人', '{n} people'], 'cy.ht.d_new': ['新顾客 {n} 人', '{n} new'], 'cy.ht.d_calc': ['{n} 人 × {p}', '{n} × {p}'],
  'cy.ht.d_reports': ['{n} 分 × {p}', '{n} × {p}'], 'cy.ht.d_total': ['热度', 'Heat'], 'cy.ht.d_round': ['互动分 × 质量系数，四舍五入，最低 0', 'Points × factor, rounded, never below 0'],
  'cy.ht.d_log': ['记录', 'Notes'], 'cy.ht.d_up': ['热度 {heat}，到第 {tier} 档', 'Heat {heat}: tier {tier} reached'],
  'cy.ht.d_down': ['热度 {heat}，回到第 {tier} 档', 'Heat {heat}: back to tier {tier}'], 'cy.ht.d_down0': ['热度 {heat}，低于第 1 档', 'Heat {heat}: below the first tier'],
  'cy.ht.d_sent': ['{t} 发出', 'Out {t}'], 'cy.ht.d_out': ['发出', 'Went out'], 'cy.ht.d_gone': ['这条动态现在不在广场里，或者已经没有热度了。', 'This post is not in the plaza now, or has no heat any more.'],
  'cy.ht.run': ['现在重算', 'Work out now'], 'cy.ht.run_done': ['算好了，{n} 条有变化', 'Done: {n} changed'],
  'cy.ht.close': ['关闭', 'Close'], 'cy.ht.prev': ['上一页', 'Previous'], 'cy.ht.next': ['下一页', 'Next'],
  // 热度 2.0 (docs/PLAZA_RECO_DESIGN.md §7, §12.2–12.4)
  'cy.ht.k.read': ['认真看', 'Reads'],
  'cy.ht.k.save': ['收藏', 'Saves'],
  'cy.ht.k.comment_short': ['短评论', 'Short comments'],
  'cy.ht.k.replied': ['作者回复了的评论', 'Comments the writer answered'],
  'cy.ht.k.follow': ['看完关注了作者', 'Follows from the post'],
  'cy.ht.k.dislike': ['不感兴趣', 'Not interested'],
  'cy.ht.kh.read': ['在详情页停留 10 秒以上，或视频看过一半', '10 seconds on the post, or half of its video'],
  'cy.ht.kh.save': ['收藏了又取消的不算', 'A save taken back does not count'],
  'cy.ht.kh.comment_short': ['不到 5 个字，或只有表情', 'Fewer than five letters, or only emoji'],
  'cy.ht.kh.replied': ['作者回复过这个人的评论，再加这么多', 'On top, where the writer answered the person'],
  'cy.ht.kh.follow': ['在这条动态上点了关注作者', 'Followed the writer from this post'],
  'cy.ht.kh.dislike': ['对这条点了“不感兴趣”的人；加起来最多扣掉正分的一部分（见“质量系数”）', 'People who said so of this post; together no more than a part of its points (under "The quality factor")'],
  'cy.ht.half': ['多久以后只算一半', 'Counts half after'],
  'cy.ht.half_hint': ['48 小时前的互动算一半，96 小时前的算四分之一，这样新动态才有机会', 'What was done 48 hours ago counts half, 96 hours ago a quarter: new posts get their turn'],
  'cy.ht.hours': ['小时', 'hours'],
  'cy.ht.fan': ['粉丝、群友算几个人', 'A follower or group mate counts as'],
  'cy.ht.fan_hint': ['关注作者的人，或和作者在同一个群里的人；熟人捧场打个折', 'Those who follow the writer or share a group with them: friends count for less'],
  'cy.ht.farf': ['外地读者算几个人', 'A reader from another city counts as'],
  'cy.ht.farf_hint': ['不在作者城市圈里的人；外地人也愿意互动，说明内容走得远', 'Outside the writer\'s city: a post they too do something with travels well'],
  'cy.ht.q': ['质量系数', 'The quality factor'],
  'cy.ht.q_hint': ['热度 = 互动分 × 质量系数。质量系数 = 这条动态平均每个看到的人带来几分 ÷ 同类动态的平均。看的人多、没人互动的会被压低；看的人不多、个个都互动的会被抬高。', 'Heat = points × quality factor. The factor is the points each person who met the post brought, over the average of posts of its kind: much seen and little done with is held down, little seen and much done with is lifted.'],
  'cy.ht.q_min': ['最低', 'At least'],
  'cy.ht.q_min_hint': ['再差也不低于这个倍数', 'Never lower, however little is done'],
  'cy.ht.q_max': ['最高', 'At most'],
  'cy.ht.q_max_hint': ['再好也不高于这个倍数', 'Never higher, however much is done'],
  'cy.ht.q_views': ['看到的人不到这么多，先不算质量', 'Fewer readers than this: no factor yet'],
  'cy.ht.q_views_hint': ['系数按 1 算，免得两三个人就把系数拉满', 'The factor is 1, so two or three people cannot fill it'],
  'cy.ht.q_pad': ['垫多少个“平均读者”', 'Average readers put in'],
  'cy.ht.q_pad_hint': ['算的时候先加上这么多个表现平均的读者，人少时系数不会大起大落', 'So many readers who did the average are added first: with few readers the factor does not jump'],
  'cy.ht.base_default': ['同类平均还算不出来时用', 'The average while it cannot be told'],
  'cy.ht.base_default_hint': ['动态太少的时候，假定每个看到的人平均带来这么多分', 'With too few posts: the points a reader is taken to bring'],
  'cy.ht.neg_cap': ['“不感兴趣”最多扣掉正分的', '"Not interested" takes off at most'],
  'cy.ht.neg_cap_hint': ['防止有人恶意点“不感兴趣”把一条动态压下去', 'So a post cannot be pushed down by people saying so on purpose'],
  'cy.ht.times': ['倍', '×'],
  'cy.ht.per_view': ['分 / 人', 'per reader'],
  'cy.ht.td_title': ['今天的门槛和同类平均', 'Where the tiers start today, and the averages'],
  'cy.ht.td_hint': ['每晚按最近 30 天的动态算一次，一天最多变 20%。动态太少的国家用全平台的数；全平台也太少，就用档位表里“不低于”的数。', 'Worked out every night from the posts of 30 days, moving a fifth a day at most. A country with too few posts goes by the platform\'s numbers; with too few anywhere, by the floors of the table.'],
  'cy.ht.td_none': ['还没算过，现在用的是档位表里“不低于”的数。在“热门动态”页点“现在重算”可以马上算。', 'Not worked out yet: the floors of the table are in force. "Work out now" under "Hot posts" does it at once.'],
  'cy.ht.td_country': ['国家', 'Country'],
  'cy.ht.td_cuts': ['各档从多少热度起', 'The tiers start at'],
  'cy.ht.td_bases': ['同类平均（每个看到的人带来几分）', 'Averages (points a reader)'],
  'cy.ht.td_posts': ['样本', 'From'],
  'cy.ht.td_all': ['全平台', 'The platform'],
  'cy.ht.td_n': ['{n} 条', '{n} posts'],
  'cy.ht.src.own': ['本国的数', 'its own'],
  'cy.ht.src.all': ['用全平台的数', 'the platform\'s'],
  'cy.ht.src.none': ['动态太少，用保底的数', 'too few: the floors'],
  'cy.ht.td_night': ['{t} 的数', 'The numbers of {t}'],
  'cy.ht.form.note': ['图文', 'Notes'],
  'cy.ht.form.video': ['视频', 'Videos'],
  'cy.ht.form.store': ['商家动态', 'Stores'],
  'cy.ht.t_scope': ['给谁看', 'Read by'],
  'cy.ht.t_start': ['从多少热度起', 'Starts at'],
  'cy.ht.t_people': ['至少多少人互动', 'People, at least'],
  'cy.ht.sc.km': ['周边，多', 'Nearby, further by'],
  'cy.ht.sc.country': ['全国', 'The whole country'],
  'cy.ht.sc.world': ['各地（含国外）', 'Everywhere (abroad too)'],
  'cy.ht.st.auto': ['每晚自动算', 'Every night'], 'cy.ht.st.auto_none': ['每晚自动算（上一档已经是 1%，没有更小的了）', 'Every night (the tier above is 1% already)'],
  'cy.ht.st.fixed': ['固定', 'A heat'],
  'cy.ht.t_pct': ['排前', 'top'],
  'cy.ht.t_floor': ['不低于', 'at least'],
  'cy.ht.t_cut': ['今天 {n}', 'today {n}'],
  'cy.ht.reach_world': ['第 {n} 档 = 国外读得懂这种语言的人也能看到', 'tier {n} = abroad too, by those who read its language'],
  'cy.ht.people_note': ['“互动人数”只数点赞、评论、收藏、分享、关注过的不同的人，光点开不算：防止三五个人就把一条动态送出去。“求推荐”这类问本地事的动态不出城。', '"People" are the different people who liked, commented, saved, shared or followed, not those who only opened it: three or five people cannot send a post out. A post asking about what is near stays in its city.'],
  'cy.ht.near_km': ['“周边”是多远', 'How far "nearby" is'],
  'cy.ht.near_km_hint': ['城市圈外这么多公里以内的读者算周边读者；手动推“周边”也用这个数', 'Readers within this far past a city\'s circle are nearby; a push to "nearby" goes this far'],
  'cy.ht.step': ['每走远一步，先看那边的读者', 'At each step further, the readers there first'],
  'cy.ht.step_views': ['新范围里看到的人满', 'Once this many of the new scope met it'],
  'cy.ht.step_views_hint': ['到了新一档以后，等那个范围里有这么多人看过再判断', 'After a new tier, their part is judged once this many of them met the post'],
  'cy.ht.step_min': ['他们的互动不到同类平均的', 'They do less of the average than'],
  'cy.ht.step_min_hint': ['不到就退回上一档，以后不再自动升到这一档；作者不受罚，只是告诉他', 'Then it goes back one tier and does not rise to this one by itself again; its writer is told, not punished'],
  'cy.ht.stop_days': ['发出多久以后不再升档', 'No higher tier once out for'],
  'cy.ht.stop_days_hint': ['已经到的档位照常跟着热度降', 'A tier it has follows its heat down as ever'],
  'cy.ht.rank_min': ['一个国家至少多少条动态才单独算', 'Posts a country needs for its own numbers'],
  'cy.ht.rank_min_hint': ['最近 30 天不到这么多条，门槛和同类平均用全平台的', 'With fewer in 30 days it goes by the platform\'s starts and averages'],
  'cy.ht.n_items': ['条', 'posts'],
  'cy.ht.cc_open': ['所有国家之间都通。', 'Every country is open to every other.'],
  'cy.ht.cc_closed': ['现在关着的：{list}。', 'Closed now: {list}.'],
  'cy.ht.cc_no_out': ['{name}的动态不出国', 'posts of {name} stay in'],
  'cy.ht.cc_no_in': ['{name}不收别国的', '{name} takes none from abroad'],
  'cy.ht.d.half_hours': ['多久以后只算一半', 'Hours to half'],
  'cy.ht.d.fan_factor': ['粉丝、群友算几个人', 'A follower'],
  'cy.ht.d.far_factor': ['外地读者算几个人', 'A reader from another city'],
  'cy.ht.d.q_min': ['质量系数最低', 'Factor at least'],
  'cy.ht.d.q_max': ['质量系数最高', 'Factor at most'],
  'cy.ht.d.q_pad': ['垫的平均读者', 'Average readers put in'],
  'cy.ht.d.q_views': ['几个人看到才算质量', 'Readers before a factor'],
  'cy.ht.d.base_default': ['保底的同类平均', 'The average while it cannot be told'],
  'cy.ht.d.neg_cap': ['“不感兴趣”最多扣', '"Not interested" at most'],
  'cy.ht.d.near_km': ['“周边”公里数', 'Km of "nearby"'],
  'cy.ht.d.step_views': ['每走一步看多少人', 'Readers at each step'],
  'cy.ht.d.step_min': ['每走一步的最低比例', 'Least of the average at each step'],
  'cy.ht.d.stop_days': ['多少天后不再升档', 'Days until no higher tier'],
  'cy.ht.d.rank_min': ['单独算要多少条', 'Posts for its own numbers'],
  'cy.ht.try_cuts': ['按这套参数，各档从多少热度起', 'By these numbers the tiers start at'],
  'cy.ht.try_cuts_hint': ['照每晚的算法用这 30 天的动态算的，没有“一天最多变 20%”的限制', 'As a night does from these 30 days, without "a fifth a day at most"'],
  'cy.ht.try_vs': ['和现在保存的规则比', 'Against the rules as saved'],
  'cy.ht.try_up': ['{n} 条会升档', '{n} would reach a higher tier'],
  'cy.ht.try_down': ['{n} 条会降档', '{n} a lower one'],
  'cy.ht.try_same': ['没有动态会换档', 'No post would change its tier'],
  'cy.ht.try_move': ['第 {from} 档 → 第 {to} 档', 'tier {from} → tier {to}'],
  'cy.ht.try_tier0': ['没到档', 'none'],
  'cy.ht.try_peaks': ['最高 {from} → {to}', 'peak {from} → {to}'],
  'cy.ht.far_tier_world': ['到第 {n} 档，各地', 'reach tier {n}, everywhere'],
  'cy.ht.p_people': ['{n} 人互动', '{n} people'],
  'cy.ht.f_back': ['退回来的', 'Sent back'],
  'cy.ht.h_q': ['质量', 'Quality'],
  'cy.ht.h_people': ['互动 / 看到', 'People / readers'],
  'cy.ht.q_x': ['× {q}', '× {q}'],
  'cy.ht.q_none': ['人少，先按 1', 'few readers: 1'],
  'cy.ht.far_readers': ['外地 {n} 人', '{n} from afar'],
  'cy.ht.far_q': ['，互动是同类的 {q} 倍', '; {q}× the average'],
  'cy.ht.s_back': ['第 {n} 档退回', 'Back from tier {n}'],
  'cy.ht.r_world': ['各地', 'Everywhere'],
  'cy.ht.x_ok_world': ['已放行到各地', 'Let through everywhere'],
  'cy.ht.x_near': ['周边（多 {km} 公里）', 'Nearby ({km} km further)'],
  'cy.ht.l.out_world': ['展示范围扩到各地', 'Read everywhere'],
  'cy.ht.l.back': ['到第 {n} 档以后，那边的读者互动不多，退回上一档', 'At tier {n} the readers there did little with it: back one tier'],
  'cy.ht.d_base': ['互动分', 'Points'],
  'cy.ht.d_q': ['质量系数', 'Quality factor'],
  'cy.ht.d_q_how': ['每个看到的人带来 {own} 分，同类（{form}）平均 {avg} 分；{views} 人看到', '{own} points a reader against {avg} for its kind ({form}); {views} met it'],
  'cy.ht.d_q_few': ['只有 {views} 人看到，不到 {n} 人先按 1 算', 'Only {views} met it: 1 until {n} have'],
  'cy.ht.d_next': ['离第 {n} 档', 'To tier {n}'],
  'cy.ht.d_next_heat': ['热度还差 {n}', '{n} of heat'],
  'cy.ht.d_next_people': ['互动人数还差 {n} 人', '{n} more people'],
  'cy.ht.d_next_ok': ['都够了，下一次计算就升', 'All there: at the next count'],
  'cy.ht.d_next_and': ['，', '; '],
  'cy.ht.d_dislike_cap': ['最多扣正分的 {n}%', 'at most {n}% of the points'],
})
