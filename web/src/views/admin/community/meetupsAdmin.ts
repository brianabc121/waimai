// The platform's tab "活动" (docs/MEETUP_DESIGN.md §11, HZ54–HZ58, HZ62):
// what it reads and sends, and its texts, [zh, en]. A meetup's case is its
// post's, taken down or kept out of the plaza in the queue; here are the
// list, a meetup's page, keeping a host from holding meetups, the numbers
// and each country's switch.
import { get, post, put } from '../../../api'
import { extend } from '../../../i18n'
import type { MeetupCard, MeetupPage } from '../../../meetups'
import type { PostFace } from '../../../posts'

export type AdminMeetupTab = 'review' | 'reported' | 'live' | 'all'
export const ADMIN_MEETUP_TABS: AdminMeetupTab[] = ['review', 'reported', 'live', 'all']
export interface AdminMeetup extends MeetupCard {
  intro: string; post_id: number; post_status: string; post_out: boolean; country: string; created_at: string
  end_why?: string; end_note?: string; late_cancel?: boolean
  // its post's open case, why it is open, how much it was reported
  case_id?: number; sources: string[]; reports: number
  // its host's record: taken down in 90 days, kept from meetups until
  host_removed: number; blocked_until?: string
}
// one meetup's page to the platform, with its row (its host's state, its case)
export interface AdminMeetupPage extends MeetupPage { row: AdminMeetup }
export interface AdminMeetupList { meetups: AdminMeetup[]; more: boolean; review: number; reported: number; noshows: number }
// one marked 没来 who said why (HZ35)
export interface AdminNoShow {
  meetup_id: number; code: string; title: string; starts_at: string; ends_at: string; tz: string
  customer_id: number; who: PostFace; host: PostFace; noshow_at: string; note: string; said_at?: string
  state: 'said' | 'kept' | 'lifted'; count: number
}
export interface MeetupRules {
  max_open: number; per_day: number; newbie_days: number; newbie_open: number; newbie_people: number; max_people: number; store_max_people: number
  age_min: number; joins_hour: number; same_day: number; removed_max: number; block_days: number; block_words: string[]; held_words: string[]
  noshow_max: number; noshow_days: number; ask_days: number
  // the group before signing up (docs/MEETUP_GROUP_DESIGN.md HZ83, HZ87): how many groups one is in not signed up
  // (a new account), minutes before their time they are told, the hours a host's group gives by default
  pre_groups: number; pre_groups_new: number; pre_warn_mins: number; group_hours: number
  // a store's (docs/MEETUP_DESIGN.md §11, §20.6): meetups open at once a brand, their posts a day, coupons one person is given a day at check-in
  store_open: number; store_posts_day: number; coupons_day: number
}
export type MeetupRuleNumber = Exclude<keyof MeetupRules, 'block_words' | 'held_words'>
export const MEETUP_RULE_KEYS: MeetupRuleNumber[] = ['max_open', 'per_day', 'newbie_days', 'newbie_open', 'newbie_people', 'max_people', 'store_max_people',
  'age_min', 'joins_hour', 'same_day', 'removed_max', 'block_days', 'noshow_max', 'noshow_days', 'ask_days',
  'pre_groups', 'pre_groups_new', 'pre_warn_mins', 'group_hours', 'store_open', 'store_posts_day', 'coupons_day']
export type MeetupMode = 'open' | 'stores' | 'off'
export const MEETUP_MODES: MeetupMode[] = ['open', 'stores', 'off']
export interface MeetupCountry { country: string; mode: MeetupMode }

const A = '/admin/community'
export const adminMeetups = (f: { tab: AdminMeetupTab; q: string; country: string; offset: number }) =>
  get<AdminMeetupList>(`${A}/meetups?tab=${f.tab}&q=${encodeURIComponent(f.q)}&country=${encodeURIComponent(f.country)}&offset=${f.offset}`)
export const adminMeetup = (id: number) => get<AdminMeetupPage>(`${A}/meetups/${id}`)
// days: 1–365, -1 for good, 0 to lift it
export const blockMeetupHost = (id: number, days: number, note: string) => post(`${A}/meetups/${id}/block-host`, { days, note })
export const meetupRules = () => get<MeetupRules>(`${A}/meetup-rules`)
export const saveMeetupRules = (r: MeetupRules) => put<MeetupRules>(`${A}/meetup-rules`, r)
export const meetupCountries = () => get<{ countries: MeetupCountry[] }>(`${A}/meetup-countries`)
export const setMeetupCountry = (c: MeetupCountry) => put(`${A}/meetup-countries`, { country_code: c.country, mode: c.mode })
export const adminNoShows = (tab: 'said' | 'done', offset = 0) => get<{ noshows: AdminNoShow[]; more: boolean }>(`${A}/meetup-noshows?tab=${tab}&offset=${offset}`)
export const decideNoShow = (meetupID: number, customerID: number, lift: boolean, note: string) =>
  post(`${A}/meetup-noshows/${meetupID}/${customerID}`, { lift, note })

extend({
  'ad.hz.nav': ['活动', 'Events'],
  'ad.hz.intro': ['顾客发起的附近活动。活动帖和别的帖子一样在审核队列里处理（下架、不进广场）；这里看列表、限制发起人、改数字和各国开关。',
    'Meetups customers hold nearby. A meetup\'s post is handled in the queue like any post (taken down, kept out of the plaza); here are the list, keeping a host from holding meetups, the numbers and each country\'s switch.'],
  'ad.hz.t.review': ['待审核', 'To look at'], 'ad.hz.t.reported': ['被举报', 'Reported'], 'ad.hz.t.live': ['进行中', 'Live'], 'ad.hz.t.all': ['全部', 'All'],
  'ad.hz.t.rules': ['规则数字', 'Numbers'], 'ad.hz.t.countries': ['各国开关', 'Countries'],
  'ad.hz.q': ['搜标题、活动码或发起人 @账号', 'Title, code or the host\'s handle'],
  'ad.hz.country': ['国家代码（空 = 全部）', 'Country code (empty: all)'],
  'ad.hz.none': ['这里没有活动', 'No meetups here'],
  'ad.hz.more': ['再看 {n} 条', 'Next {n}'],
  'ad.hz.pick_one': ['点左边一条看详情', 'Pick one on the left'],
  'ad.hz.c_title': ['活动', 'Meetup'], 'ad.hz.c_when': ['时间', 'When'], 'ad.hz.c_people': ['报名', 'Going'], 'ad.hz.c_reports': ['举报', 'Reports'], 'ad.hz.c_phase': ['状态', 'State'],
  'ad.hz.row_line': ['{host} · {country} · 发起于 {d}', '{host} · {country} · made {d}'],
  'ad.hz.post.pending': ['帖子待审核', 'Post waits'], 'ad.hz.post.checking': ['帖子在查', 'Post being checked'], 'ad.hz.post.removed': ['帖子已下架', 'Post taken down'],
  'ad.hz.post.deleted': ['帖子已删', 'Post deleted'], 'ad.hz.post.out': ['不进广场', 'Kept out of the plaza'],
  'ad.hz.to_case': ['去审核队列处理', 'Handle it in the queue'],
  'ad.hz.to_page': ['打开活动页', 'Open its page'],
  'ad.hz.host': ['发起人', 'Host'], 'ad.hz.host_store': ['店铺', 'Store'],
  'ad.hz.host_line': ['办完 {held} 场 · 来过 {people} 人 · 临时取消 {late} 次', '{held} held · {people} came · {late} called off late'],
  'ad.hz.removed90': ['90 天内被下架 {n} 场', 'Taken down {n} in 90 days'],
  'ad.hz.blocked_until': ['{d} 前不能发起活动', 'May not hold meetups before {d}'],
  'ad.hz.blocked_forever': ['永久不能发起活动', 'May never hold meetups'],
  'ad.hz.not_blocked': ['可以发起活动', 'May hold meetups'],
  'ad.hz.why': ['原因（会留痕）', 'Why (kept)'],
  'ad.hz.need_why': ['先写原因', 'Say why first'],
  'ad.hz.block30': ['30 天不能发起', 'No meetups for 30 days'], 'ad.hz.block_forever': ['永久不能发起', 'No meetups for good'], 'ad.hz.unblock': ['解除限制', 'Lift it'],
  'ad.hz.block_confirm': ['确定不让 {name} 发起活动？已经发起的照常进行。', 'Keep {name} from holding meetups? Those set go on.'],
  'ad.hz.store_host': ['店铺的活动由店铺自己管', 'A store\'s meetups are its own'],
  'ad.hz.done': ['好了', 'Done'], 'ad.hz.saved': ['已保存', 'Saved'],
  'ad.hz.d.intro': ['介绍', 'About'], 'ad.hz.d.place': ['地点', 'Place'], 'ad.hz.d.fee': ['费用', 'Cost'], 'ad.hz.d.people': ['人数', 'People'],
  'ad.hz.d.audience': ['谁能看', 'Who sees it'], 'ad.hz.d.end': ['结束原因', 'Why it ended'], 'ad.hz.d.questions': ['报名问题', 'Questions'],
  'ad.hz.people_line': ['报名 {going} / {max} · 候补 {wait} · 感兴趣 {interested}', '{going} of {max} going · {wait} waiting · {interested} interested'],
  'ad.hz.min_line': ['至少 {n} 人成行', 'On with {n}'],
  'ad.hz.aud.public': ['所有人', 'Everyone'], 'ad.hz.aud.groups': ['只有选的群', 'Chosen groups'], 'ad.hz.aud.link': ['拿到链接的人', 'Those with the link'],
  'ad.hz.late': ['开始前 24 小时内取消', 'Called off within 24 hours'],
  'ad.hz.r.max_open': ['一个人同时进行中的活动最多', 'Open meetups one person holds at most'],
  'ad.hz.r.per_day': ['一个人每天最多发起', 'Meetups one person sets up a day'],
  'ad.hz.r.newbie_days': ['新号：注册不满几天（且没下过单）', 'New account: younger than so many days (and no order)'],
  'ad.hz.r.newbie_open': ['新号同时最多几场', 'Open meetups a new account holds'],
  'ad.hz.r.newbie_people': ['新号的活动最多几人', 'People a new account\'s meetup takes'],
  'ad.hz.r.max_people': ['顾客的活动最多几人', 'People a customer\'s meetup takes'],
  'ad.hz.r.store_max_people': ['店铺的活动最多几人', 'People a store\'s meetup takes'],
  'ad.hz.r.store_open': ['一个品牌同时进行中的活动最多', 'Open events one brand holds at most'],
  'ad.hz.r.store_posts_day': ['一个品牌每天最多几条活动动态进广场', 'Event posts one brand puts in the plaza a day'],
  'ad.hz.r.coupons_day': ['一个人每天最多从活动签到领几张券', 'Coupons one person is given a day for checking in at events'],
  'ad.hz.r.age_min': ['发起和报名的最小年龄', 'Youngest age to host or sign up'],
  'ad.hz.r.joins_hour': ['一小时报名超过几场，下一场要发起人同意', 'Sign-ups an hour before the next needs the host\'s yes'],
  'ad.hz.r.same_day': ['一天里同样的标题和介绍几次就先审核', 'The same title and words a day before it is looked at'],
  'ad.hz.r.removed_max': ['90 天被下架几场就暂停发起', 'Taken down so many in 90 days, then a pause'],
  'ad.hz.r.block_days': ['暂停发起几天', 'Days of the pause'],
  'ad.hz.r.block_words': ['不能发的词（一行一个）', 'Words that stop a meetup (one a line)'],
  'ad.hz.r.held_words': ['先审核的词（一行一个）', 'Words that have it looked at first (one a line)'],
  'ad.hz.save': ['保存', 'Save'],
  'ad.hz.countries_h': ['开放：顾客和店铺都能发起；只有店铺：顾客只能报名；关闭：频道不显示。已经发起的照常进行。',
    'Open: customers and stores hold meetups; stores only: customers sign up only; off: no channel. Those set go on.'],
  'ad.hz.k_country': ['国家', 'Country'], 'ad.hz.k_mode': ['活动', 'Meetups'],
  'ad.hz.m.open': ['开放', 'Open'], 'ad.hz.m.stores': ['只有店铺', 'Stores only'], 'ad.hz.m.off': ['关闭', 'Off'],
  'ad.hz.add_country': ['加一个国家', 'Add a country'], 'ad.hz.add': ['加上', 'Add'],
  'ad.hz.ph.signing': ['报名中', 'Signing up'], 'ad.hz.ph.full': ['已满', 'Full'], 'ad.hz.on': ['已成行', 'On'],
  'ad.hz.r.noshow_max': ['近期被标“没来”几次以后，报名要发起人同意', 'No-shows before sign-ups need the host\'s yes'],
  'ad.hz.r.noshow_days': ['“没来”算最近几天的', 'Days the no-shows are counted over'],
  'ad.hz.r.ask_days': ['之后几天报名要发起人同意', 'Days sign-ups then need the host\'s yes'],
  'ad.hz.r.pre_groups': ['每人同时最多在几个活动群里“还没报名”', 'Event groups one may be in at once without signing up'],
  'ad.hz.r.pre_groups_new': ['新号同时最多在几个活动群里“还没报名”', 'The same for a new account'],
  'ad.hz.r.pre_warn_mins': ['到点前几分钟提醒还没报名的人', 'Minutes before their time those not signed up are told'],
  'ad.hz.r.group_hours': ['活动群默认几小时内没报名就移出（2/6/12/24/48/72）', 'Default hours in an event group before signing up (2/6/12/24/48/72)'],
  // 没来 said why (HZ35)
  'ad.hz.t.noshows': ['没来申诉', 'No-show appeals'],
  'ad.hz.ns.intro': ['发起人在活动结束后把没签到的人标成“没来”，被标的人 7 天内可以说明。撤销以后这次不算；保留就照算。',
    'After a meetup its host marks those who did not check in as no-shows; they may say why within 7 days. Lifted, it does not count; kept, it does.'],
  'ad.hz.ns.said': ['待处理', 'Waiting'], 'ad.hz.ns.done': ['已处理', 'Answered'], 'ad.hz.ns.none': ['没有要处理的', 'Nothing here'],
  'ad.hz.ns.who': ['被标的人', 'Marked'], 'ad.hz.ns.when': ['标没来', 'Marked at'], 'ad.hz.ns.note': ['TA 的说明', 'What they said'],
  'ad.hz.ns.count': ['近期没来 {n} 次', '{n} recent no-shows'],
  'ad.hz.ns.lift': ['撤销没来', 'Lift it'], 'ad.hz.ns.keep': ['保留', 'Keep it'],
  'ad.hz.ns.note_ph': ['处理说明（留痕，选填）', 'Note (kept, optional)'],
  'ad.hz.ns.st.lifted': ['已撤销', 'Lifted'], 'ad.hz.ns.st.kept': ['已保留', 'Kept'],
})
