// The platform's side of 用户等级 (docs/USER_LEVEL_DESIGN.md §11): the rules,
// their "试算", and the customers one by one. What each thing is worth is
// shown here and nowhere else (DJ41). Texts are [zh, en].
import { reactive } from 'vue'
import { ApiError, get, post, put } from '../../../api'
import { extend, t } from '../../../i18n'
import { qs } from '../util'
import type { CouponCountry } from '../../../types'

export interface LvAct { on: boolean; pts: number; day_max?: number }
export interface LvPerks { frame: boolean; posts: number; comments: number; meetups: number; support: boolean }
export interface LvLevel { min: number; orders: number; reviews: number; confirm: boolean; color: string; perks: LvPerks }
// level coupons (§8.2, DJ35): by country, what going up to a level gives once and what each month at a level gives; money in minor units
export interface LvCoupon { value: number; min: number }
export interface LvCoupons { on: boolean; days: number; up: LvCoupon[]; month: LvCoupon[] }
export interface LvSuspectRules {
  gain: boolean; gain_min: number; gain_times: number; store: boolean; store_days: number; share: number
  crowd: boolean; crowd_min: number; crowd_share: number; crowd_same: number
}
export interface LvRules {
  mode: 'off' | 'watch' | 'on'; window: 'rolling' | 'total'; hour: number
  levels: LvLevel[]; max_down: number; hold_days: number; notice: boolean
  acts: Record<string, LvAct>; per: Record<string, number>
  order_max: number; store_day: number; staff: boolean
  meetup_min: number; meetup_each: number; meetup_each_max: number; group_min: number; likes_per: number
  day_caps: Record<string, number>; caps: Record<string, number>; suspect: LvSuspectRules
  coupons: Record<string, LvCoupons>
}
export interface LvRun { kind: string; day: string; started_at: string; finished_at: string | null; people: number; ups: number; downs: number; warned: number; coupons: number }
export interface LvDiff { path: string; from: unknown; to: unknown }
export interface LvLog { version: number; at: string; by: string; changes: LvDiff[] }
export interface LvRulesPage {
  rules: LvRules; version: number; updated_at: string | null; defaults: LvRules; acts: string[]; classes: string[]
  people: number[]; total: number; top_wait: number; suspect: number; frozen: number; dirty: number
  last_run: LvRun | null; last_review: LvRun | null; last_coupons: LvRun | null; next_run: string; next_review: string; log: LvLog[]
  countries: CouponCountry[]
}
export interface LvRunResult { people: number; ups: number; downs: number; warned: number; left: number; coupons: number }
// what a country's level coupons would come to by the rules tried (§11.3)
export interface LvCouponCost {
  country_code: string; currency: string; on: boolean; month: number; month_max: number; month_by: number[]; month_max_by: number[]
  up: number; up_max: number; used_pct: number | null
}
export interface LvTryPerson { customer_id: number; nickname: string; growth: number; level: number; growth_after: number; level_after: number }
export interface LvTry {
  customers: number; sampled: boolean; every: number; total: number; now: number[]; after: number[]
  ups: number; top_wait: number; downs: number; classes_now: Record<string, number>; classes_after: Record<string, number>
  people: LvTryPerson[]; ms: number; coupons: LvCouponCost[]
}
export interface LvUserRow {
  customer_id: number; nickname: string; phone: string; handle: string; level: number; growth: number
  suspect: boolean; top_wait: boolean; frozen_until: string | null; forever: boolean
}
export interface LvRecord {
  id: number; kind: string; class: string; ref: string; at: string; title: string; amount: number; currency: string; n: number; flag: boolean
  raw: number; pts: number; why: string; void: string; struck: boolean; note: string; shown: string
}
export interface LvGrant {
  kind: 'up' | 'month'; level: number; month: string | null; value: number; min: number; currency: string
  status: 'available' | 'used' | 'expired' | 'void'; at: string; expires_at: string; order_id: number | null
}
export interface LvScore { growth: number; classes: Record<string, number>; over: Record<string, number>; minus: number; adjust: number; orders: number; reviews: number }
export interface LvWhy {
  gain: boolean; week: number; average: number; store: boolean; store_id?: number; store_name?: string; store_days?: number; share?: number
  crowd_new?: boolean; crowd_same?: boolean; crowd_pts?: number; crowd_times?: number; crowd_people?: number; crowd_by_new?: number; crowd_by_top?: number
}
export interface LvUser {
  customer_id: number; nickname: string; phone: string; handle: string; country: string; joined_at: string
  level: number; growth: number; reach: number; score: LvScore; level_at: string | null; hold_until: string | null; warn_at: string | null
  top_wait: boolean; top_ok_at: string | null; suspect: string[]; suspect_at: string | null; suspect_why: LvWhy | null; suspect_ok_at: string | null
  frozen_until: string | null; forever: boolean; frozen_reason: string; computed_at: string | null; waiting: boolean
  changes: { at: string; from: number; to: number; growth: number; reason: string; by: string }[]; records: LvRecord[]; more: boolean; coupons: LvGrant[]
}

export const LV_CLASSES = ['spend', 'review', 'meetup', 'group', 'plaza'] as const
// the acts of each class, in the order of the page; "minus" only takes away
export const LV_ACTS: Record<string, string[]> = {
  spend: ['order', 'first'], review: ['review_star', 'review_words', 'review_long'], meetup: ['meetup_host', 'meetup_join'],
  group: ['gorder_host', 'gorder_join'], plaza: ['post', 'post_order', 'likes', 'comment', 'post_hot'], minus: ['meetup_noshow', 'removed', 'strike'],
}
// acts with a number of their own a day
export const LV_DAY_MAX = 'post likes comment'.split(' ')
export const LV_MIN_LEVELS = 3, LV_MAX_LEVELS = 12
export const LV_COUPON_DAYS = 30
// the amounts the plan suggests for the Philippines (§8.2), [level, off, over] in pesos
export const LV_COUPON_REF: Record<string, { up: number[][]; month: number[][] }> = {
  PHP: {
    up: [[3, 20, 200], [4, 30, 300], [5, 50, 400], [6, 80, 500], [7, 120, 600], [8, 200, 800], [9, 300, 1000]],
    month: [[5, 30, 300], [6, 50, 400], [7, 80, 500], [8, 120, 600], [9, 200, 800]],
  },
}

const A = '/admin/levels'
export const levelRules = () => get<LvRulesPage>(`${A}/rules`)
// version: the one the rules on the page were read at: an older one is refused
export const saveLevelRules = (r: LvRules, version: number) => put<LvRulesPage>(`${A}/rules`, { ...r, version })
export const tryLevels = (r: LvRules) => post<LvTry>(`${A}/try`, r)
export const runLevels = () => post<LvRunResult>(`${A}/run`)
export const levelUsers = (q: string, filter: string) => get<{ users: LvUserRow[] }>(`${A}/users${qs({ q, filter })}`)
export const levelUser = (id: number) => get<LvUser>(`${A}/users/${id}`)
// the lines before the last one the page has
export const levelRecords = (id: number, before: number) => get<{ records: LvRecord[]; more: boolean }>(`${A}/users/${id}/records${qs({ before })}`)
// key: the same for the same change sent again (a lost answer is not a second one)
export const adjustLevel = (id: number, points: number, note: string, shown: string, key: string) =>
  post<LvUser>(`${A}/users/${id}/adjust`, { points, note, shown }, { 'Idempotency-Key': key })
export const freezeLevel = (id: number, days: number, reason: string) => post<LvUser>(`${A}/users/${id}/freeze`, { days, reason })
export const clearSuspect = (id: number) => post<LvUser>(`${A}/users/${id}/suspect-ok`)
export const confirmSpam = (id: number, facts: number[], reason: string, shown: string, freeze: number) =>
  post<LvUser>(`${A}/users/${id}/spam`, { facts, reason, shown, freeze })
export const confirmTop = (id: number, yes: boolean) => post<LvUser>(`${A}/users/${id}/top`, { yes })

const int = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? Math.round(v) : 0)

// cleanRules is the rules as the server takes them: whole numbers where a box was emptied.
export function cleanRules(r: LvRules): LvRules {
  const acts: Record<string, LvAct> = {}
  for (const [k, a] of Object.entries(r.acts)) {
    acts[k] = { on: !!a.on, pts: int(a.pts) }
    if (int(a.day_max)) acts[k].day_max = int(a.day_max)
  }
  const nums = (m: Record<string, number>) => Object.fromEntries(Object.keys(m).sort().map(k => [k, int(m[k])]))
  return {
    mode: r.mode, window: r.window, hour: int(r.hour),
    levels: r.levels.map(l => ({
      min: int(l.min), orders: int(l.orders), reviews: int(l.reviews), confirm: !!l.confirm, color: l.color,
      perks: { frame: !!l.perks.frame, posts: int(l.perks.posts), comments: int(l.perks.comments), meetups: int(l.perks.meetups), support: !!l.perks.support },
    })),
    max_down: int(r.max_down), hold_days: int(r.hold_days), notice: !!r.notice, acts, per: nums(r.per),
    order_max: int(r.order_max), store_day: int(r.store_day), staff: !!r.staff,
    meetup_min: int(r.meetup_min), meetup_each: int(r.meetup_each), meetup_each_max: int(r.meetup_each_max),
    group_min: int(r.group_min), likes_per: int(r.likes_per), day_caps: nums(r.day_caps), caps: nums(r.caps),
    suspect: { gain: !!r.suspect.gain, gain_min: int(r.suspect.gain_min), gain_times: int(r.suspect.gain_times), store: !!r.suspect.store,
      store_days: int(r.suspect.store_days), share: int(r.suspect.share),
      crowd: !!r.suspect.crowd, crowd_min: int(r.suspect.crowd_min), crowd_share: int(r.suspect.crowd_share), crowd_same: int(r.suspect.crowd_same) },
    coupons: Object.fromEntries(Object.keys(r.coupons ?? {}).sort().map(cc => {
      const c = r.coupons[cc], row = (list: LvCoupon[]) => r.levels.map((_, i) => ({ value: int(list?.[i]?.value), min: int(list?.[i]?.min) }))
      return [cc, { on: !!c.on, days: int(c.days), up: row(c.up), month: row(c.month) }]
    })),
  }
}

// blankCoupons is a country's level coupons before anything is set: none, not given.
export const blankCoupons = (levels: number): LvCoupons => ({
  on: false, days: LV_COUPON_DAYS,
  up: Array.from({ length: levels }, () => ({ value: 0, min: 0 })), month: Array.from({ length: levels }, () => ({ value: 0, min: 0 })),
})
// fitCoupons keeps each country's two lists as long as the levels, after one was added or removed.
export function fitCoupons(r: LvRules) {
  for (const c of Object.values(r.coupons ?? {})) {
    for (const list of [c.up, c.month]) {
      while (list.length < r.levels.length) list.push({ value: 0, min: 0 })
      list.length = r.levels.length
    }
  }
}

// lv is what the four tabs share: the rules as saved, as they stand on the
// page, and as they were last tried. base: the version r was typed over;
// newer: someone else saved another since.
export const lv = reactive({
  page: null as LvRulesPage | null, r: null as LvRules | null, savedJSON: '',
  out: null as LvTry | null, triedJSON: '', trying: false,
  error: '', busy: false, saved: false, base: 0, newer: false,
})
const now = () => (lv.r ? JSON.stringify(cleanRules(lv.r)) : '')
export const lvDirty = () => !!lv.r && now() !== lv.savedJSON
// tried: "试算" was run on the numbers as they stand (saving asks for it, §11.1)
export const lvTried = () => !!lv.r && now() === lv.triedJSON

function take(p: LvRulesPage) {
  lv.page = p; lv.base = p.version; lv.newer = false
  lv.r = JSON.parse(JSON.stringify(p.rules))
  lv.r!.coupons ??= {}
  fitCoupons(lv.r!)
  lv.savedJSON = JSON.stringify(cleanRules(p.rules))
}
const say = (e: unknown) => { lv.error = (e as Error).message }
export async function loadLevels() {
  try { take(await levelRules()); lv.error = '' } catch (e) { say(e) }
}
// reloadLevels reads the page again and keeps what was typed and not saved.
// Rules someone else saved meanwhile are said (newer): what was typed is over
// the old ones, and saving it is refused until the new ones are read.
export async function reloadLevels() {
  try {
    const p = await levelRules()
    if (!lvDirty()) { take(p); return }
    lv.page = p; lv.newer = p.version !== lv.base
  } catch (e) { say(e) }
}
// openLevels is the page opened: what was typed before going to look at
// another page is still there (review d70f746 F23-12).
export async function openLevels() {
  lv.saved = false; lv.error = ''
  await (lv.r ? reloadLevels() : loadLevels())
}
export async function tryNow() {
  if (!lv.r || lv.trying) return
  const rules = cleanRules(lv.r)
  lv.trying = true; lv.error = ''
  try { lv.out = await tryLevels(rules); lv.triedJSON = JSON.stringify(rules) } catch (e) { lv.out = null; lv.triedJSON = ''; say(e) } finally { lv.trying = false }
}
export async function saveNow() {
  if (!lv.r || lv.busy) return
  // "打开" shows at once what was worked out so far: asked once more
  if (lv.r.mode === 'on' && lv.page?.rules.mode !== 'on' && !window.confirm(t('ad.lv.mode_on_ask'))) return
  lv.busy = true; lv.error = ''; lv.saved = false
  const sent = cleanRules(lv.r), sentJSON = JSON.stringify(sent)
  try {
    const p = await saveLevelRules(sent, lv.base)
    if (now() === sentJSON) { take(p); lv.saved = true; return }
    // a number typed while it was on its way is not part of what was saved: it stays, not saved yet
    lv.page = p; lv.base = p.version; lv.newer = false; lv.savedJSON = JSON.stringify(cleanRules(p.rules))
  } catch (e) {
    if (e instanceof ApiError && e.code === 'LEVEL_RULES_CHANGED') { lv.newer = true; await reloadLevels() } else say(e)
  } finally { lv.busy = false }
}

extend({
  'ad.lv.nav': ['用户等级', 'Customer levels'],
  'ad.lv.tab_levels': ['等级和权益', 'Levels & perks'], 'ad.lv.tab_acts': ['成长规则', 'Points'], 'ad.lv.tab_try': ['试算', 'Try'], 'ad.lv.tab_users': ['用户', 'Customers'],
  'ad.lv.dirty': ['有没保存的改动', 'Changes not saved'], 'ad.lv.try_btn': ['先试算', 'Try first'], 'ad.lv.save': ['保存', 'Save'],
  'ad.lv.save_hint': ['改了以后要先试算才能保存；下一次每天计算时生效，每次修改都有记录', 'Try before saving; in force at the next day\'s run; every change is noted'],
  'ad.lv.newer': ['规则刚被别人改过。你没保存的改动是照旧规则改的，不能直接保存：先读新的规则，再改一次。', 'Someone else changed the rules. What you changed and did not save was over the old ones and cannot be saved: read the new ones, then change them again.'],
  'ad.lv.newer_read': ['读新的规则（丢掉我的改动）', 'Read the new rules (drops my changes)'],
  'ad.lv.saved': ['已保存，下一次每天计算时生效', 'Saved: in force at the next day\'s run'], 'ad.lv.reset': ['恢复默认', 'Defaults'],
  // the switch and how levels move
  'ad.lv.mode': ['总开关', 'Switch'], 'ad.lv.mode_off': ['关闭', 'Off'], 'ad.lv.mode_watch': ['只算不显示', 'Worked out, not shown'], 'ad.lv.mode_on': ['打开', 'On'],
  'ad.lv.mode_off_hint': ['不算成长值，谁也看不到等级。', 'Nothing is worked out; nobody sees a level.'],
  'ad.lv.mode_watch_hint': ['成长值和等级照算，只有平台在这里看得到；顾客和商家看不到。', 'Worked out and seen here only: customers and stores see nothing.'],
  'ad.lv.mode_on_hint': ['顾客在“我的”里看到自己的等级，别人和商家看到 Lv 徽章，等级带的权益（头像框、发言额度、活动个数、客服优先）生效。', 'Customers see their level under "Me", others and stores see the Lv badge, and what a level gives (ring, more posts a day, more meetups, support first) is in force.'],
  'ad.lv.mode_on_ask': ['打开以后，顾客马上能看到自己的等级（按上一次计算的结果），别人和商家能看到 Lv 徽章，等级带的权益开始生效。要打开吗？', 'Once on, customers see their level at once (as last worked out), others and stores see the Lv badge, and what levels give is in force. Switch it on?'],
  'ad.lv.window': ['算法', 'Counted'], 'ad.lv.window_rolling': ['最近 12 个月滚动', 'The last 12 months'], 'ad.lv.window_total': ['累计，不降级', 'Everything, never down'],
  'ad.lv.hour': ['每天算一次', 'Once a day at'], 'ad.lv.hour_unit': ['点（马尼拉时间）', 'h (Manila)'],
  'ad.lv.daily_hint': ['等级每天这个钟点统一算一次，不是事情一发生就变。平台在“用户”里对一个人的操作当场生效。',
    'Levels are worked out once a day at this hour, not when a thing happens. What the platform does to one customer under "Customers" counts at once.'],
  'ad.lv.review': ['每月 1 号复核', 'Review on the 1st'], 'ad.lv.max_down': ['一次最多降', 'Down at most'], 'ad.lv.levels_unit': ['级', 'levels'],
  'ad.lv.hold': ['升级后', 'After going up, none for'], 'ad.lv.hold_unit': ['天内不降', 'days'], 'ad.lv.notice': ['降级前提前 30 天提醒', 'Told 30 days before going down'],
  'ad.lv.run': ['现在重算', 'Work out now'], 'ad.lv.running': ['正在算…', 'Working…'],
  'ad.lv.run_done': ['算了 {n} 人，{ups} 人升级', '{n} worked out, {ups} up'], 'ad.lv.run_left': ['还有 {n} 人没算完，再点一次接着算', '{n} still to do: press again'],
  'ad.lv.run_coupons': ['发了 {n} 张等级券', '{n} level coupons given'],
  'ad.lv.waiting': ['有 {n} 人等下一次计算', '{n} wait for the next run'],
  'ad.lv.last_run': ['上次计算 {t}，{n} 人', 'Last run {t}, {n} people'], 'ad.lv.never': ['还没算过', 'Never run yet'], 'ad.lv.next_run': ['下次 {t}', 'next {t}'],
  'ad.lv.last_review': ['上次复核 {day}：降 {downs} 人，提醒 {warned} 人', 'Last review {day}: {downs} down, {warned} told'], 'ad.lv.next_review': ['下次复核 {t}', 'Next review {t}'],
  // the levels
  'ad.lv.levels': ['等级', 'Levels'], 'ad.lv.levels_hint': ['名字就是 Lv 加数字；门槛一级比一级高；最少 3 级、最多 12 级', 'Named Lv and a number; each asks for more than the one before; 3 to 12 of them'],
  'ad.lv.h_level': ['等级', 'Level'], 'ad.lv.h_color': ['颜色', 'Colour'], 'ad.lv.h_min': ['成长值门槛', 'Points'], 'ad.lv.h_orders': ['还要完成订单', 'Orders too'],
  'ad.lv.h_reviews': ['还要 15 字以上的评价', 'Reviews of 15 characters too'], 'ad.lv.h_confirm': ['平台确认才亮', 'The platform confirms'],
  'ad.lv.h_people': ['现在多少人（共 {n}）', 'People now (of {n})'],
  'ad.lv.add_level': ['＋ 加一级', '+ A level'], 'ad.lv.drop_level': ['去掉最高一级', 'Remove the top level'],
  'ad.lv.top_share': ['最高三级现在占 {pct}（建议不超过 3%：顶层人越多越不值钱）。', 'The top three levels are {pct} now (3% at most is wise: the more at the top, the less it is worth).'],
  'ad.lv.confirm_hint': ['要平台确认的等级，到了以后进“用户 → 等平台确认”，现在有 {n} 个等确认。', 'A level the platform confirms waits under "Customers": {n} wait now.'],
  // the perks
  'ad.lv.perks': ['权益', 'Perks'], 'ad.lv.perks_hint': ['总开关“打开”后生效；等级券在下面按国家设', 'In force once the switch is on; the coupons are set by country below'],
  'ad.lv.perk.frame': ['头像框', 'Picture frame'], 'ad.lv.perk.frame_h': ['广场、资料卡上头像外一圈', 'Around the picture in the plaza and on the card'],
  'ad.lv.perk.posts': ['每天多发动态', 'More posts a day'], 'ad.lv.perk.posts_h': ['在社区额度之上再加几条', 'On top of the community\'s number'],
  'ad.lv.perk.comments': ['每天多发评论', 'More comments a day'], 'ad.lv.perk.comments_h': ['在社区额度之上再加几条', 'On top of the community\'s number'],
  'ad.lv.perk.meetups': ['同时进行的活动', 'Meetups at a time'], 'ad.lv.perk.meetups_h': ['0 = 用活动召集自己的默认数', '0: the meetups\' own number'],
  'ad.lv.perk.support': ['平台客服优先', 'Support first'], 'ad.lv.perk.support_h': ['平台客服收件箱排在前面', 'First in the platform\'s inbox'],
  // the level coupons
  'ad.lv.coupons': ['等级券', 'Level coupons'], 'ad.lv.cp_hint': ['平台券，平台出钱；按国家开，默认都不发', 'Platform coupons, which the platform pays for; by country, none until switched on'],
  'ad.lv.cp_intro': ['升级券：第一次升到这一级时发一张，每人每级一辈子只发一次。每月券：每月第一次每天计算时（1 号复核之后），发给当时在这一级的人，到月底过期；月中才打开、或月中才升上来的，从下个月开始。只在总开关“打开”时发；“只算不显示”期间升的级以后不补。等级券只能用于商城下的商品订单，一单一张平台券；冻结的人不发，冻结时没用的等级券作废。',
    'On going up: one the first time a customer reaches the level, once in a lifetime for each level. Each month: at the month\'s first run (the 1st, after its review), to those at the level then; it runs out with the month. Switched on, or a level reached, later in the month: from the next. Given only while the switch is on; levels reached while "worked out, not shown" get none later. For orders of goods placed in the mall, one platform coupon an order. None for a frozen customer, whose unused ones are void.'],
  'ad.lv.cp_none': ['还没有店铺填了所在国家，等级券按国家发，先让商家在配送地图里定位店铺。', 'No store has a country yet: level coupons are given by country.'],
  'ad.lv.cp_st_on': ['发放中', 'Given'], 'ad.lv.cp_st_off': ['没开', 'Off'], 'ad.lv.cp_st_unset': ['没设', 'Not set'], 'ad.lv.cp_st_gone': ['没有店铺了', 'No stores now'],
  'ad.lv.cp_set': ['给{country}设等级券', 'Set level coupons for {country}'], 'ad.lv.cp_unset': ['{country}还没设等级券，这个国家的顾客升级、每月都不发券。', 'Nothing set for {country}: its customers get no coupon.'],
  'ad.lv.cp_on': ['发放（总开关“打开”时）', 'Give them (while the switch is on)'], 'ad.lv.cp_days': ['升级券有效', 'An upgrade coupon lasts'],
  'ad.lv.cp_days_hint': ['每月券到当月最后一天', 'the month\'s coupon to the end of its month'],
  'ad.lv.cp_money': ['金额单位跟这个国家的店铺：{c}', 'Amounts in the money of its stores: {c}'],
  'ad.lv.cp_ref': ['填参考值', 'Fill the suggested amounts'], 'ad.lv.cp_drop': ['删掉这个国家的设置', 'Remove this country'],
  'ad.lv.cp_h_up': ['升级券', 'On going up'], 'ad.lv.cp_h_month': ['每月券', 'Each month'], 'ad.lv.cp_value': ['减多少', 'Off'], 'ad.lv.cp_min': ['满多少可用', 'Over'],
  'ad.lv.cp_fill_hint': ['“减多少”空着 = 这一级不发；“满多少可用”空着 = 无门槛，填了不能比“减多少”小（按减完商品活动后的商品金额算）。Lv1 不发券。',
    '"Off" left empty: none at this level. "Over" left empty: no minimum; set, it is no less than "Off" (judged on the goods after their offers). Lv1 gets none.'],
  'ad.lv.cp_last': ['上次发每月券：{month}，{n} 张', 'The month\'s coupons were last given for {month}: {n}'], 'ad.lv.cp_never': ['还没发过每月券', 'No month\'s coupons given yet'],
  'ad.lv.cp_mode': ['总开关现在不是“打开”，等级券不会发。', 'The switch is not on: no level coupons are given.'],
  'ad.lv.cp_up': ['升级券', 'upgrade coupon'], 'ad.lv.cp_month': ['每月券', 'month\'s coupon'], 'ad.lv.cp_p_on': ['发放', 'given'], 'ad.lv.cp_p_days': ['升级券有效天数', 'days an upgrade coupon lasts'],
  // the log
  'ad.lv.log': ['改动记录', 'Changes'], 'ad.lv.log_none': ['还没改过', 'None yet'], 'ad.lv.log_n': ['改了 {n} 项', '{n} changed'], 'ad.lv.log_first': ['第一次保存', 'Saved for the first time'],
  'ad.lv.fromto': ['{k}：{from} → {to}', '{k}: {from} → {to}'],
  // the points
  'ad.lv.acts_intro': ['这一页的数字只有平台看得到，顾客端不公布（只写“哪几类事会成长”）。改了以后下一次每天计算时所有人按新规则重算：该升的升，该降的先提醒、至少 30 天后的复核才降。',
    'The numbers of this page are the platform\'s alone: customers are only told what kinds of things count. Changed, everyone is worked out by them at the next day\'s run: up at once, down no sooner than a review 30 days on.'],
  'ad.lv.c.spend': ['消费', 'Spending'], 'ad.lv.c.review': ['评价', 'Reviews'], 'ad.lv.c.meetup': ['活动', 'Meetups'], 'ad.lv.c.group': ['拼单', 'Group orders'], 'ad.lv.c.plaza': ['广场', 'Plaza'],
  'ad.lv.c.minus': ['扣分', 'Taken away'], 'ad.lv.c.adjust': ['平台调整', 'By the platform'],
  'ad.lv.a.order': ['完成一单', 'An order completed'], 'ad.lv.ah.order': ['实付按下面的换算表算分，每单再加这么多', 'What was paid by the table below, and this for each order'],
  'ad.lv.a.first': ['第一次完成订单', 'The first order ever'], 'ad.lv.ah.first': ['一辈子一次', 'Once in a lifetime'],
  'ad.lv.a.review_star': ['只打星的评价', 'A review of stars only'], 'ad.lv.ah.review_star': ['没写字，或不到 15 个字', 'No words, or fewer than 15 characters'],
  'ad.lv.a.review_words': ['写了 15 字以上的评价', 'A review of 15 characters'], 'ad.lv.ah.review_words': ['不再加只打星的分', 'Instead of the stars\' points'],
  'ad.lv.a.review_long': ['写到 100 字以上', 'Of 100 characters'], 'ad.lv.ah.review_long': ['再加', 'On top'],
  'ad.lv.a.meetup_host': ['发起的活动成行', 'A meetup of theirs took place'], 'ad.lv.ah.meetup_host': ['到场签到的人够数才算', 'With enough people signed in'],
  'ad.lv.a.meetup_join': ['参加别人的活动并签到', 'Went to a meetup, signed in'], 'ad.lv.ah.meetup_join': ['到场签到才算', 'Once signed in there'],
  'ad.lv.a.meetup_noshow': ['报名了没去', 'Did not come'], 'ad.lv.ah.meetup_noshow': ['被发起人标“没来”；平台撤销的不扣', 'Marked by the host; not one the platform lifted'],
  'ad.lv.a.gorder_host': ['发起的拼单完成', 'A group order of theirs completed'], 'ad.lv.ah.gorder_host': ['别人下单的人数够才算；同一家店一天算一次', 'With enough others in it; a store once a day'],
  'ad.lv.a.gorder_join': ['参加别人的拼单', 'Ordered in a group order'], 'ad.lv.ah.gorder_join': ['拼的那一单完成才算', 'Once that order is completed'],
  'ad.lv.a.post': ['发动态', 'A post'], 'ad.lv.ah.post': ['审核后出现在广场才算', 'Once it is out in the plaza'],
  'ad.lv.a.post_order': ['晒单', 'A post with their order'], 'ad.lv.ah.post_order': ['动态挂着自己完成的订单，再加', 'On top, for a post that shows an order of theirs'],
  'ad.lv.a.likes': ['动态收到赞', 'Likes'], 'ad.lv.ah.likes': ['每多少个人点赞算一次，见下面', 'For every so many people, below'],
  'ad.lv.a.comment': ['评论别人的动态', 'A comment on another\'s post'], 'ad.lv.ah.comment': ['显示出来才算；自己的动态下面不算', 'Once it shows; not under their own posts'],
  'ad.lv.a.post_hot': ['动态上热门', 'A post got hot'], 'ad.lv.ah.post_hot': ['热度过了第一档，一条只给一次', 'Its heat passed the first tier; once a post'],
  'ad.lv.a.removed': ['内容被平台以违规删除', 'Taken down by the platform'], 'ad.lv.ah.removed': ['这条得的分作废，再扣', 'Its points are gone, and this more'],
  'ad.lv.a.strike': ['被平台处理一次', 'Dealt with by the platform'], 'ad.lv.ah.strike': ['删除或禁言，社区变“受限”', 'Removed or muted: "limited" in the community'],
  'ad.lv.pts': ['分', 'pts'], 'ad.lv.minus_pts': ['扣', 'Takes'], 'ad.lv.day_max': ['每天最多算', 'A day at most'], 'ad.lv.day_max_posts': ['条', 'of them'], 'ad.lv.day_max_pts': ['分', 'pts'],
  'ad.lv.day_cap': ['这一类每天最多', 'The class, a day at most'], 'ad.lv.cap': ['这一类 12 个月最多', 'The class, in 12 months at most'], 'ad.lv.cap_total': ['这一类累计最多', 'The class, at most in all'], 'ad.lv.cap0': ['0 = 不封顶', '0: no limit'],
  'ad.lv.per': ['多少钱算 1 分', 'Money for 1 point'], 'ad.lv.per_hint': ['按订单的币种；没列的币种每单只得“完成一单”的分', 'By the order\'s currency; one not listed gets the order\'s own points only'],
  'ad.lv.per_add': ['＋ 加币种', '+ A currency'], 'ad.lv.per_code': ['币种代码，如 PHP', 'Code, like PHP'],
  'ad.lv.order_max': ['单笔最多', 'An order at most'], 'ad.lv.store_day': ['同一家店同一天最多算', 'A store\'s orders a day'], 'ad.lv.orders_unit': ['单', 'orders'],
  'ad.lv.staff': ['店员替顾客下的代客单也算', 'Orders the staff placed for the customer count'],
  'ad.lv.meetup_min': ['至少几个别人签到', 'Others signed in, at least'], 'ad.lv.meetup_each': ['每多 1 人再加', 'For each one more'], 'ad.lv.meetup_each_max': ['最多再加', 'At most'],
  'ad.lv.group_min': ['至少几个别人下单', 'Others ordering, at least'], 'ad.lv.likes_per': ['每多少个人点赞算一次', 'People for one count'], 'ad.lv.people_unit': ['人', 'people'],
  'ad.lv.suspect': ['自动标可疑', 'Marked by the system'], 'ad.lv.suspect_hint': ['标了的人先不升级，等平台在“用户”里看过', 'Marked, they do not go up until the platform has looked'],
  'ad.lv.s_gain': ['涨得太快', 'Points that came fast'], 'ad.lv.s_gain_min': ['7 天涨了', 'In 7 days'], 'ad.lv.s_gain_times': ['而且是之前 90 天周均的', 'and of a week of the 90 days before'], 'ad.lv.times': ['倍以上', 'times'],
  'ad.lv.s_store': ['消费分集中在一家新店', 'Spending at one new store'], 'ad.lv.s_share': ['消费分超过', 'More than'], 'ad.lv.s_share_unit': ['% 来自一家', '% from a store'],
  'ad.lv.s_crowd': ['捧场的人不对劲', 'The people behind the points'],
  'ad.lv.s_crowd_hint': ['看最近 30 天给他点赞、在他发起的拼单里下单、在他的活动签到的人，每出现一次算一人次。', 'Those who liked their posts, were in a group order they started or signed in at their meetup in the last 30 days; each time one of them counts is a time.'],
  'ad.lv.s_crowd_min': ['这 30 天靠别人得的分到', 'Once the points others brought in 30 days reach'], 'ad.lv.s_crowd_min_unit': ['分才看', 'points'],
  'ad.lv.s_crowd_share': ['人次里新号超过', 'More than'], 'ad.lv.s_crowd_share_unit': ['%', '% of the times by new accounts'],
  'ad.lv.s_crowd_same': ['或者总是同一批人：来得最多的', 'Or always the same few: the'], 'ad.lv.s_crowd_same_unit': ['个人占的人次也超过这个比例（0 = 不看）', 'who came most make up more than that too (0: not looked at)'],
  'ad.lv.s_store_days': ['开店不满', 'open for under'], 'ad.lv.days': ['天', 'days'], 'ad.lv.s_fixed': ['固定不算的：没完成的单、整单退款的单和它的评价、自己店的单、新号和被处理过的号点的赞。',
    'Never counted: orders not completed, orders refunded in full and their reviews, orders at one\'s own store, likes of new accounts and of accounts dealt with.'],
  // 试算
  'ad.lv.try_intro': ['按这一页上现在的数字（保存没保存都算），拿 {n} 个有记录的顾客重算一遍。试算和每天计算是同一段程序，不写任何数据。',
    '{n} customers with a record worked out by the numbers as they stand, saved or not. The same code as the day\'s run; nothing is written.'],
  'ad.lv.try_sampled': ['人太多，每 {n} 个人抽 1 个算，结果乘了 {n}。', 'Too many: one in {n} was worked out and the numbers are {n} times what was found.'],
  'ad.lv.try_run': ['重新试算', 'Try again'], 'ad.lv.try_none': ['还没有顾客有成长记录。', 'No customer has a record yet.'], 'ad.lv.try_ms': ['用时 {t}', 'Took {t}'],
  'ad.lv.try_levels': ['每一级多少人', 'People at each level'], 'ad.lv.try_now': ['现在', 'Now'], 'ad.lv.try_after': ['改后', 'After'],
  'ad.lv.try_ups': ['下次计算会升级', 'Up at the next run'], 'ad.lv.try_top': ['到了要平台确认的等级', 'Wait for the platform'], 'ad.lv.try_downs': ['分不够现在的等级', 'Reach less than they have'],
  'ad.lv.try_downs_hint': ['先提醒，至少 30 天后的复核才降，一次最多降 {n} 级', 'Told first; down at a review 30 days on, {n} at most at a time'], 'ad.lv.try_downs_hint_now': ['下次复核就降，一次最多降 {n} 级', 'Down at the next review, {n} at most at a time'], 'ad.lv.n_people': ['{n} 人', '{n}'],
  'ad.lv.try_classes': ['五类各占多少成长值', 'The five classes'], 'ad.lv.try_people': ['变化最大的 5 个人', 'The five who move most'], 'ad.lv.try_open': ['看这个人', 'Open'],
  'ad.lv.try_coupons': ['等级券要花多少', 'What the level coupons come to'], 'ad.lv.try_cp_hint': ['按改后的等级分布；金额是每一张都用掉的数', 'By the levels after; the amounts are every coupon used'],
  'ad.lv.try_cp_off': ['没开，开了以后是这些数', 'Off: these are the numbers once on'],
  'ad.lv.try_cp_month': ['每月发 {n} 张每月券', '{n} monthly coupons a month'], 'ad.lv.try_cp_up': ['下次计算发 {n} 张升级券', '{n} upgrade coupons at the next run'],
  'ad.lv.try_cp_by': ['Lv{lv} {n} 张', 'Lv{lv}: {n}'],
  'ad.lv.try_cp_used': ['这个国家的等级券过去用掉 {pct}%，照这个比例每月大约 {amt}', '{pct}% of this country\'s level coupons were used so far: about {amt} a month at that rate'],
  'ad.lv.try_cp_no_used': ['还没有到期或用掉的等级券，用掉多少估不了', 'None used or run out yet: no rate to go by'],
  'ad.lv.try_same': ['按现在的数字，和已保存的规则算出来一样。', 'By these numbers, nothing differs from the rules saved.'],
  // the customers
  'ad.lv.search': ['手机号、昵称、主页号', 'Phone, name, handle'], 'ad.lv.f_all': ['全部', 'All'], 'ad.lv.f_suspect': ['可疑 {n}', 'Marked {n}'],
  'ad.lv.f_top': ['等确认 {n}', 'To confirm {n}'], 'ad.lv.f_frozen': ['冻结 {n}', 'Frozen {n}'],
  'ad.lv.u_none': ['没有人', 'Nobody'], 'ad.lv.u_pick': ['在左边点一个人', 'Pick a customer on the left'], 'ad.lv.u_noname': ['没填昵称', 'No name'],
  'ad.lv.t_suspect': ['可疑', 'Marked'], 'ad.lv.t_top': ['等确认', 'To confirm'], 'ad.lv.t_frozen': ['冻结到 {d}', 'Frozen until {d}'], 'ad.lv.t_forever': ['一直冻结', 'Frozen'],
  'ad.lv.growth': ['成长值', 'Points'], 'ad.lv.joined': ['{d} 注册', 'Joined {d}'], 'ad.lv.computed': ['上次计算 {t}', 'Worked out {t}'], 'ad.lv.not_computed': ['还没算过', 'Not worked out yet'],
  'ad.lv.u_waiting': ['有新的变化，等下一次每天计算（下面的记录是上次计算时的）', 'Something changed: waits for the next day\'s run (the record below is the last run\'s)'],
  'ad.lv.u_rules': ['规则改过了：上面是上次计算存的 {kept}，下面的记录按新规则是 {now}，下次计算后一致。', 'The rules changed: {kept} above is the last run\'s, the record below comes to {now} by the new rules; the same after the next run.'],
  'ad.lv.reach': ['按现在的分够得上 Lv{n}', 'The points reach Lv{n}'], 'ad.lv.hold_until': ['{d} 前不降', 'Not down before {d}'], 'ad.lv.warned': ['{d} 提醒过会降级', 'Told on {d} the level would go down'],
  'ad.lv.why': ['为什么可疑', 'Why marked'], 'ad.lv.why_gain': ['7 天涨了 {week} 分，之前 90 天平均每周 {avg} 分', '{week} points in 7 days; {avg} a week in the 90 days before'],
  'ad.lv.why_store': ['{share}% 的消费分来自“{name}”，这家店开了 {days} 天', '{share}% of the spending is at "{name}", open for {days} days'],
  'ad.lv.why_crowd_new': ['最近 30 天靠别人得了 {pts} 分；点赞、一起拼单、来签到的 {times} 人次里，{n} 人次是新号', '{pts} points from others in 30 days; of the {times} times somebody liked, joined or signed in, {n} were by new accounts'],
  'ad.lv.why_crowd_same': ['最近 30 天靠别人得了 {pts} 分；点赞、一起拼单、来签到的 {times} 人次里，{n} 人次是来得最多的那几个人（一共 {people} 个人）', '{pts} points from others in 30 days; of the {times} times somebody liked, joined or signed in, {n} were by the few who came most ({people} people in all)'],
  'ad.lv.why_stop': ['成长值照算，现在不升级。', 'Still worked out; no going up for now.'],
  'ad.lv.frozen_why': ['冻结原因：{r}', 'Frozen: {r}'], 'ad.lv.top_why': ['成长值到了 Lv{n}，这一级要平台确认才亮。', 'Reached Lv{n}, which the platform confirms.'],
  'ad.lv.act_ok': ['没问题', 'Nothing wrong'], 'ad.lv.act_spam': ['确认刷分…', 'Gamed…'], 'ad.lv.act_adjust': ['手动加减分', 'Add or take'], 'ad.lv.act_freeze': ['冻结', 'Freeze'],
  'ad.lv.act_unfreeze': ['解冻', 'Let go'], 'ad.lv.act_top_yes': ['确认 Lv{n}', 'Confirm Lv{n}'], 'ad.lv.act_top_no': ['不通过', 'Turn down'],
  'ad.lv.scores': ['五类分数', 'The five classes'], 'ad.lv.scores_hint': ['最近 12 个月', 'The last 12 months'], 'ad.lv.scores_hint_total': ['累计', 'Everything so far'], 'ad.lv.no_cap': ['不封顶', 'no limit'],
  'ad.lv.over': ['超出上限 {n}', '{n} over the limit'], 'ad.lv.minus': ['扣分', 'Taken away'], 'ad.lv.adjust': ['平台调整', 'By the platform'],
  'ad.lv.conds': ['完成订单 {orders} 单 · 15 字以上的评价 {reviews} 条', '{orders} orders · {reviews} reviews of 15 characters'],
  'ad.lv.changes': ['等级变化', 'Level changes'], 'ad.lv.changes_none': ['还没变过', 'None yet'],
  'ad.lv.ch.up': ['升级', 'Went up'], 'ad.lv.ch.review': ['每月复核', 'Monthly review'], 'ad.lv.ch.spam': ['确认刷分', 'Gamed'], 'ad.lv.ch.top': ['平台确认', 'Confirmed by the platform'],
  'ad.lv.ch.rules': ['规则减少了等级', 'The rules have fewer levels now'],
  'ad.lv.ch_at': ['成长值 {n}', '{n} points'],
  'ad.lv.u_coupons': ['等级券', 'Level coupons'], 'ad.lv.u_coupons_none': ['没发过', 'None given'],
  'ad.lv.g.up': ['Lv{lv} 升级券', 'Lv{lv} upgrade coupon'], 'ad.lv.g.month': ['Lv{lv} 每月券（{month}）', 'Lv{lv} coupon for {month}'],
  'ad.lv.g_at': ['{d} 发', 'Given {d}'], 'ad.lv.g_until': ['到 {d}', 'until {d}'], 'ad.lv.g_order': ['订单 #{id}', 'Order #{id}'],
  'ad.lv.gs.available': ['没用', 'Unused'], 'ad.lv.gs.used': ['已用', 'Used'], 'ad.lv.gs.expired': ['过期', 'Run out'], 'ad.lv.gs.void': ['作废', 'Void'],
  'ad.lv.records': ['成长记录', 'The record'], 'ad.lv.records_hint': ['只有后台有，顾客端没有', 'Here only: customers do not see it'], 'ad.lv.records_more': ['再看更早的记录', 'Show older lines'], 'ad.lv.records_none': ['还没有记录', 'Nothing yet'],
  'ad.lv.h_time': ['时间', 'When'], 'ad.lv.h_class': ['类别', 'Class'], 'ad.lv.h_what': ['事情', 'What'], 'ad.lv.h_note': ['说明', 'Notes'], 'ad.lv.h_pts': ['分', 'Points'],
  'ad.lv.k.order': ['订单完成', 'Order completed'], 'ad.lv.k.first': ['第一次完成订单', 'First order'], 'ad.lv.k.review': ['评价（{n} 字）', 'Review ({n} characters)'],
  'ad.lv.k.meetup_host': ['发起活动成行（{n} 人签到）', 'Meetup hosted ({n} signed in)'], 'ad.lv.k.meetup_join': ['参加活动', 'Meetup joined'], 'ad.lv.k.meetup_noshow': ['报名了没去', 'Did not come'],
  'ad.lv.k.gorder_host': ['发起拼单完成（另外 {n} 人下单）', 'Group order started ({n} others)'], 'ad.lv.k.gorder_join': ['参加拼单', 'Group order joined'],
  'ad.lv.k.post': ['发动态', 'Post'], 'ad.lv.k.post_order': ['晒单', 'Post with an order'], 'ad.lv.k.likes': ['动态被 {n} 个人点赞', 'Liked by {n} people'],
  'ad.lv.k.comment': ['评论', 'Comment'], 'ad.lv.k.post_hot': ['动态上热门', 'Post got hot'], 'ad.lv.k.removed': ['内容被平台删除', 'Taken down'], 'ad.lv.k.strike': ['被平台处理', 'Dealt with'],
  'ad.lv.k.adjust': ['平台手动调整', 'By the platform'], 'ad.lv.k_staff': ['代客单', 'placed by staff'],
  'ad.lv.w.out': ['满 12 个月，不再算', 'Older than 12 months'], 'ad.lv.w.off': ['这一项关着', 'Switched off'], 'ad.lv.w.no_rate': ['这个币种没设换算，只得每单的分', 'No money for a point set: the order\'s own points only'],
  'ad.lv.w.order_max': ['到了单笔上限', 'An order\'s most'], 'ad.lv.w.store_day': ['同一家店这一天的单数超过了', 'More of the store\'s orders that day than count'],
  'ad.lv.w.count_day': ['这一天的条数超过了', 'More that day than count'], 'ad.lv.w.few': ['别人的人数不够', 'Too few other people'],
  'ad.lv.w.day_cap': ['这一天这一类到上限了（原本 {raw} 分）', 'The class\'s day was full ({raw} before)'], 'ad.lv.w.staff': ['代客单不算', 'Staff\'s orders do not count'],
  'ad.lv.v.refunded': ['整单退款，不算', 'Refunded in full'], 'ad.lv.v.own_store': ['自己店的单，不算', 'Their own store'], 'ad.lv.v.deleted': ['自己删除了', 'Deleted by them'],
  'ad.lv.v.removed': ['被平台删除', 'Taken down'], 'ad.lv.v.gone': ['已经不在了', 'No longer there'], 'ad.lv.v.restored': ['申诉成功，已恢复', 'Put back on appeal'],
  'ad.lv.v.appeal': ['申诉成功，撤销', 'Undone on appeal'], 'ad.lv.v.struck': ['确认刷分，扣掉', 'Gamed: taken out'],
  'ad.lv.v.repeat': ['一周里同一批人又办的，只算第一次', 'The same people again within a week: only the first counts'],
  'ad.lv.v.gamed': ['平台认定刷热度，不算', 'The heat was found made up'],
  'ad.lv.shown': ['给顾客看的：{s}', 'For the customer: {s}'],
  // the dialogs
  'ad.lv.d_for': ['顾客：{name}（#{id}）', 'Customer: {name} (#{id})'],
  'ad.lv.d_adjust': ['手动加减分', 'Add or take points'], 'ad.lv.d_points': ['加多少分（要扣就写负数）', 'Points (a minus to take away)'],
  'ad.lv.d_note': ['原因（必填，进操作记录）', 'Why (kept in the audit log)'], 'ad.lv.d_shown': ['给顾客看的一句话（选填）', 'A sentence for the customer (optional)'],
  'ad.lv.d_shown_ph': ['比如“平台活动奖励”', 'Such as "a gift from the platform"'], 'ad.lv.d_once': ['当场生效，只重算这一个人。', 'Counts at once, for this customer only.'],
  'ad.lv.d_freeze': ['冻结等级', 'Freeze the level'], 'ad.lv.d_freeze_hint': ['冻结期间成长值照算，但不升级；每月复核不降；不发等级券，手里没用的等级券作废。', 'Still worked out, no going up; reviews leave them; no level coupons, and the unused ones they hold are void.'],
  'ad.lv.d_days': ['冻结多久', 'For'], 'ad.lv.d_30': ['30 天', '30 days'], 'ad.lv.d_90': ['90 天', '90 days'], 'ad.lv.d_forever': ['一直', 'For good'], 'ad.lv.d_no_freeze': ['不冻结', 'No'],
  'ad.lv.d_spam': ['确认刷分', 'Gamed'], 'ad.lv.d_spam_pick': ['在成长记录里勾上刷出来的那几条（已勾 {n} 条，共 {pts} 分）', 'Tick the lines that were gamed in the record ({n} ticked, {pts} points)'],
  'ad.lv.d_spam_hint': ['这几条从记录里扣掉，马上按剩下的分定等级：不等每月复核，不管“一次最多降几级”和升级后的保护期。', 'They are taken out for good and the level is what is left reaches, at once: no review, not a level at a time, no hold.'],
  'ad.lv.d_then': ['之后', 'Then'], 'ad.lv.cancel': ['取消', 'Cancel'], 'ad.lv.ok': ['确认', 'Confirm'],
  'ad.lv.sure_ok': ['确定这个人没问题？30 天内不会再自动标可疑。', 'Nothing wrong? They are not marked again for 30 days.'],
  'ad.lv.sure_top_no': ['不通过？这个人留在下一级，30 天内不再进“等确认”。', 'Turn down? They stay a level below and are not asked about again for 30 days.'],
})
