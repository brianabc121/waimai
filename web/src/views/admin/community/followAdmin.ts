// The platform's side of following (docs/FOLLOW_DESIGN.md §15): the rules
// and their record, followers that look made up, who follows to pester, who
// is left out of "推荐关注", and the numbers. Texts are [zh, en]: the
// platform's pages are in those two alone.
import { get, post, put } from '../../../api'
import { extend } from '../../../i18n'
import type { PostFace } from '../../../posts'
import { qs } from '../util'

export interface FollowRules {
  max: number; day: number; new_day: number; new_days: number; hour: number; again: number; star: number
  mix: number; mix_hours: number; feed_days: number; push_day: number; paused: boolean
  // what makes followers look made up: this many new in a day of whom this
  // part in a hundred never ordered and never wrote; this many who followed
  // each other within a day; how long one found out stays out of "推荐关注"
  suspect_day: number; suspect_share: number; suspect_ring: number; fake_days: number
}
export interface FollowDiff { k: keyof FollowRules; from: unknown; to: unknown }
export interface FollowChange { at: string; by: string; changes: FollowDiff[] }
export interface FollowRulesPage { rules: FollowRules; defaults: FollowRules; log: FollowChange[]; swept_at?: string }

// at: when they followed; without one, they follow no more
export interface SuspectFan { face: PostFace; joined: string; hollow: boolean; at?: string }
export interface FollowSuspect {
  id: number; kind: 'person' | 'store'; customer_id?: number; brand_id?: number; branch_id?: number; face: PostFace
  followers: number; joined: string; why: 'surge' | 'mutual'
  // new followers in the day, of them who never ordered and never wrote, of
  // them who signed up lately; what a day brought before; how many are not
  // counted if the platform finds them made up
  fresh: number; hollow: number; young: number; usual: number; fans: number
  status: 'open' | 'ok' | 'fake' | 'undone'; note?: string; at: string
  by?: string; decided_at?: string; action_id?: number; appeal?: string
  sample?: SuspectFan[]
}
export interface FollowSuspectList { rows: FollowSuspect[]; open: number }
export interface FollowReport {
  case_id: number; customer_id: number; face: PostFace
  // who said "反复关注骚扰我" of them and what else is said of their page;
  // the most they followed one same person, and all they followed, in the last 7 days
  reports: number; others: number; at: string; notes: string[]; again: number; follows: number; stopped_until?: string
}
export interface Unsuggested { kind: 'person' | 'store'; customer_id?: number; brand_id?: number; face: PostFace; until?: string }
export interface FollowDay { day: string; new: number; gone: number; opens: number; mix_views: number; mix_opens: number }
export interface FollowData {
  people: number; stores: number; followers: number; days: FollowDay[]
  mix_views: number; mix_opens: number; other_views: number; other_opens: number
  store_follows: number; ordered: number; fake: number; stopped: number
}

export const FOLLOW_STOP_DAYS = [7, 30] as const

const A = '/admin/community/follows'
export const followRules = () => get<FollowRulesPage>(`${A}/rules`)
export const saveFollowRules = (r: FollowRules) => put<FollowRules>(`${A}/rules`, r)
export const followScan = () => post<{ found: number }>(`${A}/scan`)
export const followSweep = () => post<{ sent: number }>(`${A}/sweep`)
export const followSuspects = (status: 'open' | 'done') => get<FollowSuspectList>(`${A}/suspects${qs({ status })}`)
export const followSuspect = (id: number) => get<FollowSuspect>(`${A}/suspects/${id}`)
export const decideSuspect = (id: number, verdict: 'ok' | 'fake', note: string) => post(`${A}/suspects/${id}/decide`, { verdict, note })
export const undoSuspect = (id: number) => post(`${A}/suspects/${id}/undo`)
export const followReports = async () => (await get<{ rows: FollowReport[] | null }>(`${A}/reports`)).rows ?? []
export const decideFollowReport = (caseID: number, days: number, note: string) => post(`${A}/reports/${caseID}/decide`, { days, note })
export const unsuggested = async () => (await get<{ rows: Unsuggested[] | null }>(`${A}/unsuggested`)).rows ?? []
// id: a line of the list by its own number, for a brand may have no address of its own
export const setUnsuggested = (kind: 'person' | 'store', key: string, off: boolean, id = 0) => put(`${A}/unsuggested`, { kind, key, off, id: id || undefined })
export const followData = () => get<FollowData>(`${A}/data`)
export const followStop = (customerID: number, days: number, note: string) => post(`/admin/community/people/${customerID}/follow-stop`, { days, note })
export const followGo = (customerID: number) => post(`/admin/community/people/${customerID}/follow-go`)

// the rules in the order of the page, with the least and the most each takes
// (the server's bounds) and the word after the number
export const RULE_FIELDS: { k: Exclude<keyof FollowRules, 'paused'>; min: number; max: number; unit: 'n' | 'days' | 'hours' | 'posts' | 'pct' | 'people'; part: 'limit' | 'feed' | 'guard'; hint?: boolean }[] = [
  { k: 'max', hint: true, min: 1, max: 10000, unit: 'n', part: 'limit' },
  { k: 'day', min: 1, max: 1000, unit: 'n', part: 'limit' },
  { k: 'new_day', hint: true, min: 1, max: 1000, unit: 'n', part: 'limit' },
  { k: 'new_days', hint: true, min: 0, max: 90, unit: 'days', part: 'limit' },
  { k: 'hour', min: 1, max: 1000, unit: 'n', part: 'limit' },
  { k: 'again', hint: true, min: 1, max: 20, unit: 'n', part: 'limit' },
  { k: 'star', min: 0, max: 200, unit: 'n', part: 'limit' },
  { k: 'mix', hint: true, min: 0, max: 3, unit: 'posts', part: 'feed' },
  { k: 'mix_hours', min: 1, max: 720, unit: 'hours', part: 'feed' },
  { k: 'feed_days', min: 1, max: 90, unit: 'days', part: 'feed' },
  { k: 'push_day', hint: true, min: 0, max: 20, unit: 'posts', part: 'feed' },
  { k: 'suspect_day', hint: true, min: 5, max: 5000, unit: 'people', part: 'guard' },
  { k: 'suspect_share', hint: true, min: 50, max: 100, unit: 'pct', part: 'guard' },
  { k: 'suspect_ring', hint: true, min: 3, max: 5000, unit: 'people', part: 'guard' },
  { k: 'fake_days', min: 0, max: 365, unit: 'days', part: 'guard' },
]

extend({
  'ad.fo.nav': ['关注', 'Following'],
  'ad.fo.sum': ['关注关系 {n} 条 · 其中关注店铺 {stores} 条、关注顾客 {people} 条 · {who} 人关注了别人', '{n} follows · {stores} of stores, {people} of people · {who} customers follow someone'],
  'ad.fo.tab_suspect': ['可疑', 'To check'], 'ad.fo.tab_rules': ['设置', 'Settings'], 'ad.fo.tab_data': ['数据', 'Numbers'],
  'ad.fo.err_number': ['“{name}”要填 {min} 到 {max} 之间的整数。', '"{name}" takes a whole number from {min} to {max}.'],
  'ad.fo.err_new_day': ['新号每天能关注的数量不能比其他人多。', 'A new account cannot follow more a day than the others.'],

  // 可疑的涨粉
  'ad.fo.sus': ['可疑的涨粉', 'Followers that look made up'],
  'ad.fo.sus_wait': ['{n} 个等处理', '{n} waiting'],
  'ad.fo.sus_hint': ['不告诉本人；数字先照常显示', 'The account is not told; its number shows as usual meanwhile'],
  'ad.fo.sus_open': ['待处理', 'Waiting'], 'ad.fo.sus_done': ['已处理', 'Decided'],
  'ad.fo.scan': ['现在查一遍', 'Look now'], 'ad.fo.scan_done': ['查完了，新发现 {n} 个。', 'Done: {n} new.'],
  'ad.fo.scan_hint': ['系统每 10 分钟自动查一遍。', 'Looked for every 10 minutes anyway.'],
  'ad.fo.c_who': ['账号', 'Account'], 'ad.fo.c_change': ['粉丝变化', 'Followers'], 'ad.fo.c_why': ['为什么可疑', 'Why'], 'ad.fo.c_did': ['做了什么', 'What they did'],
  'ad.fo.c_state': ['结果', 'Outcome'],
  'ad.fo.store': ['商家', 'Store'],
  'ad.fo.fresh': ['一天 +{n}', '+{n} in a day'],
  'ad.fo.usual': ['平时每天 +{n} 左右', 'about +{n} a day before'], 'ad.fo.usual_none': ['之前两周没有新粉丝', 'none in the fortnight before'],
  'ad.fo.now': ['现在 {n} 个粉丝', '{n} followers now'],
  'ad.fo.joined_days': ['注册 {n} 天', 'joined {n} days ago'], 'ad.fo.joined_today': ['今天注册', 'joined today'],
  'ad.fo.opened_days': ['开店 {n} 天', 'opened {n} days ago'], 'ad.fo.opened_today': ['今天开店', 'opened today'],
  'ad.fo.why_surge': ['新粉丝里 {pct}%（{hollow} / {fresh}）没下过单、没发过言；其中 {young} 个是注册不到 {days} 天的新号', '{pct}% of the new followers ({hollow} of {fresh}) never ordered and never wrote; {young} of them signed up within {days} days'],
  'ad.fo.why_mutual': ['{n} 个账号在一天之内互相关注', '{n} accounts followed each other within a day'],
  'ad.fo.sample': ['看这批粉丝', 'See these followers'], 'ad.fo.sample_hide': ['收起', 'Hide'],
  'ad.fo.sample_hint': ['最多列 30 个；查看会留记录。', 'Up to 30 of them; looking is written down.'],
  'ad.fo.sample_none': ['这批粉丝都已经取消关注或注销了。', 'They all let go or closed their accounts.'],
  'ad.fo.fan_hollow': ['没下过单、没发过言', 'never ordered, never wrote'], 'ad.fo.fan_real': ['下过单或发过言', 'ordered or wrote'],
  'ad.fo.fan_at': ['{t} 关注', 'followed {t}'], 'ad.fo.fan_gone': ['已取消关注', 'follows no more'],
  'ad.fo.ok': ['没问题', 'Fine'], 'ad.fo.fake': ['认定刷粉', 'Made up'],
  'ad.fo.fake_confirm': ['认定“{name}”刷粉？这 {n} 个粉丝不再算进粉丝数，这个账号 {days} 天不进“推荐关注”；本人会收到通知，可以申诉。', 'Find the followers of "{name}" made up? These {n} are no longer counted and the account is out of the suggestions for {days} days; it is told and may appeal.'],
  'ad.fo.note_ph': ['备注（认定刷粉时本人看不到这句，只看到原因）', 'Note (the account does not see it)'],
  'ad.fo.fake_hint': ['认定刷粉：这批粉丝不算进数字，这个账号 {days} 天不进“推荐关注”；记成平台处理记录，本人收到通知，可以申诉。没有人被取消关注。', 'Made up: these followers are not counted and the account stays out of the suggestions for {days} days; it is a decision of the platform, told to the account, which may appeal. Nobody is unfollowed.'],
  'ad.fo.none': ['现在没有可疑的涨粉。', 'Nothing looks made up now.'], 'ad.fo.none_done': ['还没有处理过的。', 'Nothing decided yet.'],
  'ad.fo.st.ok': ['没问题', 'Fine'], 'ad.fo.st.fake': ['已认定刷粉，{n} 个粉丝不算', 'Made up: {n} not counted'], 'ad.fo.st.undone': ['认定已撤销', 'Taken back'],
  'ad.fo.st_by': ['{who} · {t}', '{who} · {t}'],
  'ad.fo.undo': ['撤销认定', 'Take it back'], 'ad.fo.undo_confirm': ['撤销对“{name}”的刷粉认定？这批粉丝重新算进粉丝数，本人会收到通知。', 'Take back the decision about "{name}"? The followers count again and the account is told.'],
  'ad.fo.appeal.open': ['已申诉，在“申诉”里处理', 'Appealed: decide under Appeals'], 'ad.fo.appeal.upheld': ['申诉未通过', 'Appeal turned down'], 'ad.fo.appeal.overturned': ['申诉通过', 'Appeal upheld'],

  // 被举报“反复关注骚扰我”
  'ad.fo.rep': ['被举报“反复关注骚扰我”', 'Reported for following to pester'],
  'ad.fo.rep_line': ['最近 7 天对同一个人最多关注了 {again} 次，一共关注过 {follows} 次；被 {n} 个人举报', 'In the last 7 days followed one same person up to {again} times, {follows} follows in all; reported by {n}'],
  'ad.fo.rep_others': ['这个人的主页还有 {n} 条别的举报，在“举报”里处理。', '{n} other reports of this page wait under Reports.'],
  'ad.fo.rep_stopped': ['现在已经不能关注别人，到 {t}', 'Kept from following until {t} already'],
  'ad.fo.rep_keep': ['不处理', 'Nothing'], 'ad.fo.rep_stop': ['{n} 天不能关注别人', '{n} days without following'],
  'ad.fo.rep_confirm': ['让“{name}”{n} 天不能关注别人？已经关注的不受影响；本人会收到通知，可以申诉。', 'Keep "{name}" from following anyone for {n} days? Whom they follow stays; they are told and may appeal.'],
  'ad.fo.rep_none': ['现在没有这类举报。', 'No such reports now.'],
  'ad.fo.person': ['打开用户处罚页', 'Open their page'],

  // 不进推荐关注
  'ad.fo.uns': ['不进“推荐关注”的账号', 'Kept out of the suggestions'],
  'ad.fo.uns_hint': ['只是不被推荐，照样可以被关注、被搜到。被认定刷粉的账号到期自动回来。', 'Only not suggested: they can still be followed and found. One whose followers were made up comes back by itself.'],
  'ad.fo.uns_person': ['顾客', 'Customer'], 'ad.fo.uns_store': ['店铺', 'Store'],
  'ad.fo.uns_key_person': ['主页编号（主页网址 /u/ 后面那段）', 'Page code (after /u/)'], 'ad.fo.uns_key_store': ['店铺网址名（/mall/s/ 后面那段）', 'Store address (after /mall/s/)'],
  'ad.fo.uns_add': ['不推荐', 'Keep out'], 'ad.fo.uns_back': ['恢复推荐', 'Let back'],
  'ad.fo.uns_until': ['到 {t}', 'until {t}'], 'ad.fo.uns_forever': ['一直', 'for good'],
  'ad.fo.uns_none': ['没有。', 'None.'],

  // 设置
  'ad.fo.rules': ['上限', 'Limits'], 'ad.fo.rules_hint': ['改了马上生效，每次修改留记录', 'In force at once; every change is kept'],
  'ad.fo.feed': ['“关注”页和“推荐”', 'The page and the mix'], 'ad.fo.guard': ['什么算可疑的涨粉', 'What looks made up'],
  'ad.fo.f.max': ['每人最多关注', 'Most one may follow'], 'ad.fo.h.max': ['人和店合计', 'People and stores together'],
  'ad.fo.f.day': ['每天最多新关注', 'New follows a day'],
  'ad.fo.f.new_day': ['新号每天最多新关注', 'New follows a day, new accounts'], 'ad.fo.h.new_day': ['不能比上面那个数大', 'No more than the number above'],
  'ad.fo.f.new_days': ['注册不满几天算新号', 'New for this many days'], 'ad.fo.h.new_days': ['0 就是不分新号', '0: nobody is new'],
  'ad.fo.f.hour': ['一小时最多新关注', 'New follows an hour'],
  'ad.fo.f.again': ['同一个账号一天最多关注几次', 'Follows of one account a day'], 'ad.fo.h.again': ['取消后又关注也算', 'Letting go and following again counts'],
  'ad.fo.f.star': ['特别关注最多', 'Most starred'],
  'ad.fo.f.mix': ['“推荐”里每 6 条混几条关注的', 'Of six posts in 推荐, from followed accounts'], 'ad.fo.h.mix': ['0 就是不混；最多 3 条，本城内容至少一半', '0: none; 3 at most, so half is the city\'s own'],
  'ad.fo.f.mix_hours': ['混进来的动态最多多久以前发的', 'Mixed posts no older than'],
  'ad.fo.f.feed_days': ['“关注”页看多少天以内的', 'The page reaches back'],
  'ad.fo.f.push_day': ['特别关注每天最多推送', 'Pushes a day for starred accounts'], 'ad.fo.h.push_day': ['晚上 10 点到早上 8 点不推；0 就是不推', 'None from 10 pm to 8 am; 0: none at all'],
  'ad.fo.f.suspect_day': ['一天新增多少粉丝才看', 'New followers in a day'], 'ad.fo.h.suspect_day': ['少于这个数不看', 'Fewer are not looked at'],
  'ad.fo.f.suspect_share': ['其中没下过单、没发过言的占多少', 'Of whom never ordered nor wrote'], 'ad.fo.h.suspect_share': ['达到这个比例才标可疑', 'This part or more'],
  'ad.fo.f.suspect_ring': ['一天之内互相关注多少个', 'Following each other within a day'], 'ad.fo.h.suspect_ring': ['一个账号和这么多账号互相关注', 'One account with this many others'],
  'ad.fo.f.fake_days': ['认定刷粉后几天不进“推荐关注”', 'Days out of the suggestions'],
  'ad.fo.u.n': ['个', ''], 'ad.fo.u.days': ['天', 'days'], 'ad.fo.u.hours': ['小时', 'hours'], 'ad.fo.u.posts': ['条', 'posts'], 'ad.fo.u.pct': ['%', '%'], 'ad.fo.u.people': ['个', ''],
  'ad.fo.paused': ['暂停新的关注', 'No new follows for now'],
  'ad.fo.paused_hint': ['紧急开关。已有的关系和“关注”页照常，取消关注也照常。', 'For an emergency. What is followed stays, the page works, and letting go works.'],
  'ad.fo.paused_confirm': ['打开后所有人都不能新关注别人和店铺，直到关掉。确定？', 'Nobody can follow anyone new until this is switched off. Go on?'],
  'ad.fo.paused_on': ['现在暂停着：所有人都不能新关注', 'Paused now: nobody can follow anyone new'],
  'ad.fo.dirty': ['有没保存的改动', 'Not saved'], 'ad.fo.save': ['保存', 'Save'], 'ad.fo.saved': ['已保存，马上生效', 'Saved, in force now'],
  'ad.fo.reset': ['恢复默认值', 'Back to the defaults'],
  'ad.fo.log': ['修改记录', 'Changes'], 'ad.fo.log_none': ['还没有人改过。', 'Nobody changed anything yet.'],
  'ad.fo.log_line': ['{name} {from} → {to}', '{name} {from} → {to}'], 'ad.fo.on': ['开', 'on'], 'ad.fo.off': ['关', 'off'],
  'ad.fo.sweep': ['通知和推送', 'Notices and pushes'],
  'ad.fo.sweep_hint': ['新粉丝合并通知、特别关注的推送由系统定时发。', 'The notices of new followers and the pushes for starred accounts go out by themselves.'],
  'ad.fo.sweep_at': ['上次：{t}', 'Last: {t}'], 'ad.fo.sweep_never': ['还没发过', 'Not yet'],
  'ad.fo.sweep_btn': ['现在发一遍', 'Send now'], 'ad.fo.sweep_done': ['发完了，{n} 条。', 'Done: {n} sent.'],

  // 数据
  'ad.fo.d.total': ['关注关系（条）', 'Follows that stand'], 'ad.fo.d.total_sub': ['店铺 {stores} · 顾客 {people}', 'stores {stores} · people {people}'],
  'ad.fo.d.new': ['平均每天新增', 'New a day'], 'ad.fo.d.new_sub': ['今天之前的 7 天；每天取消 {gone}', 'the 7 days before today; {gone} let go a day'],
  'ad.fo.d.opens': ['每天打开“关注”页的人', 'People opening the page a day'], 'ad.fo.d.opens_sub': ['今天之前 7 天平均', 'the 7 days before today'],
  'ad.fo.d.rate': ['“推荐”里关注内容的点开率', 'Opened, of followed posts in 推荐'], 'ad.fo.d.rate_sub': ['本城其他内容 {pct}', 'the rest of the plaza: {pct}'],
  'ad.fo.d.rate_n': ['看到 {views} 次，点开 {opens} 次，最近 30 天', 'seen {views} times, opened {opens}, the last 30 days'],
  'ad.fo.d.ordered': ['关注后 7 天内在那家店下单的人', 'Ordered there within 7 days of following'], 'ad.fo.d.ordered_sub': ['{n} 次关注店铺里的 {pct}', '{pct} of {n} follows of a store'],
  'ad.fo.d.none': ['还没有数', 'no numbers yet'],
  'ad.fo.d.fake': ['不算进数字的粉丝 {n} 个 · 现在不能关注别人的账号 {stopped} 个', '{n} followers not counted · {stopped} accounts kept from following now'],
  'ad.fo.d.chart': ['每天新关注和取消关注', 'Follows and unfollows a day'], 'ad.fo.d.days': ['最近 30 天', 'The last 30 days'],
  'ad.fo.d.c_new': ['新关注', 'Followed'], 'ad.fo.d.c_gone': ['取消关注', 'Let go'], 'ad.fo.d.c_day': ['日期', 'Day'],
  'ad.fo.d.c_opens': ['打开“关注”页的人', 'Opened the page'], 'ad.fo.d.c_views': ['“推荐”里被看到', 'Seen in 推荐'], 'ad.fo.d.c_mix': ['被点开', 'Opened'],
  'ad.fo.d.table': ['看表格', 'As a table'], 'ad.fo.d.as_chart': ['看图', 'As a chart'],
  'ad.fo.d.by_day': ['每天的数', 'Day by day'],
  'ad.fo.d.lock': ['平台不能改任何账号的数字，不能替人加粉丝，不卖推荐位。查看某个人的关注列表、粉丝列表要留痕。', 'The platform cannot change any account\'s numbers, add followers for anyone or sell a place among the suggestions. Reading someone\'s lists is written down.'],

  // 用户处罚页
  'ad.fo.stop': ['不能关注别人', 'Keep from following'], 'ad.fo.stop_days': ['{n} 天', '{n} days'],
  'ad.fo.stop_hint': ['只是不能新关注，已经关注的人和店不受影响；发言、点单照常。本人收到通知，可以申诉，不计违规次数。', 'Only no new follows: whom they follow stays, and they can still write and order. They are told and may appeal; it is no strike.'],
  'ad.fo.stop_until': ['不能关注别人，到 {day}', 'Cannot follow until {day}'],
  'ad.fo.go': ['恢复关注', 'Let them follow'], 'ad.fo.go_confirm': ['让这个人重新可以关注别人？', 'Let them follow again?'],
  'ad.fo.unsug_until': ['不进“推荐关注”，到 {day}', 'Out of the suggestions until {day}'], 'ad.fo.unsug_forever': ['不进“推荐关注”', 'Out of the suggestions'],
  'ad.fo.unsug': ['不进“推荐关注”', 'Keep out of the suggestions'], 'ad.fo.unsug_back': ['恢复推荐', 'Suggest again'],
})
