// The platform's side of the community under store posts
// (docs/FEED_PLAZA_DESIGN.md §11, §12): the queue of cases, decisions,
// people, appeals, the word list and the numbers. Texts are [zh, en].
import { del, get, getKept, post, put } from '../../../api'
import { extend } from '../../../i18n'
import type { CardView } from '../../../cards'
import type { DealMessage } from '../../../jobs'
import type { ModAction, PostFace, PostMedia } from '../../../posts'
import type { Source, Way } from '../../../video/plan'

// what a case shows: pictures and videos, and the voice message of a group customers made that was reported
export type ModMedia = PostMedia | { t: 'voice'; url: string; poster?: undefined }
export interface ModContent {
  status: string; body: string; lang: string; media: ModMedia[]; cards: CardView[]; at: string; author: PostFace
  store?: string; post_id?: number; post_body?: string; phone?: string; gone?: boolean
  // a group's message or a group (docs/CUSTOMER_GROUP_DESIGN.md §12.3): the group and the messages around it
  // own: a group customers made; seq: the message's number in it, to open what is around it on the group's page
  own?: boolean; seq?: number
  dm?: boolean // a message of two group mates' private chat: thread holds what was reported of it only
  group_id?: number; group_name?: string; around?: { seq: number; who: string; staff: boolean; kind: string; body: string; status: string; this: boolean; at: string }[]
  // a job: its page and why it was held; a message: its conversation (docs/SECONDHAND_JOBS_DESIGN.md §12)
  link?: string; flags?: string[]; thread?: DealMessage[]
}
export interface ModCase {
  id: number; kind: 'post' | 'comment' | 'person' | 'gmsg' | 'group' | 'job' | 'deal' | 'listing' | 'house' | 'house_want' | 'news_comment'; target_id: number; priority: number; sources: string[]; status: string
  ai_verdict: string; ai_rule: number; ai_reason: string; hit_words: string[]; report_score: number; reports: number
  opened_at: string; closed_at?: string; decision: string; rule: number; note: string; closed_by?: string
  content: ModContent | null; customer_id?: number; branch_id?: number
}
// ModVideo is the long video of a case's post (docs/PLAZA_VIDEO_DESIGN.md
// §10.3): its frames on sheets, what the model marked (t: seconds), and how
// many of the writer's videos were found not to be their own
export interface ModVideo {
  id: number; state: Way['state']; error?: string; secs: number; w: number; h: number; size: number; url?: string; poster?: string
  grid: { cols: number; rows: number; cell_w: number; cell_h: number; times: number[] }; sheets: string[]; marks: { t: number; note: string }[]
  verdict: string; rule: number; reason: string; rendered: boolean; cleared: boolean; source: Source; copied: number; stop_until?: string
}
export interface ModReport { id: number; reason: string; note: string; weight: number; by: string; at: string }
export interface CommunityPerson {
  customer_id: number; handle: string; ops?: boolean; nickname: string; phone: string; avatar: boolean; joined: string; level: string; strikes: number
  muted_until?: string; muted_forever?: boolean; off: boolean; posts: number; comments: number; reported: number; reports: number
  actions: ModAction[]; recent: { kind: string; id: number; post_id: number; body: string; status: string; at: string }[]
  // the second-hand channel (docs/SECONDHAND_JOBS_DESIGN.md §8.6)
  market_off_until?: string; market_off_forever?: boolean; listings: number
  // 房屋 (docs/HOMES_DESIGN.md FY68)
  house_off_until?: string; house_off_forever?: boolean; houses: number
  // may not follow anyone until then; kept out of "推荐关注", until then or for good (docs/FOLLOW_DESIGN.md §15)
  follow_stop_until?: string; no_suggest?: boolean; no_suggest_until?: string
}
export interface ModCaseDetail extends ModCase { report_list: ModReport[]; person?: CommunityPerson; actions: ModAction[]; video?: ModVideo }
export interface PeopleRow { customer_id: number; handle: string; ops?: boolean; nickname: string; phone: string; strikes: number; muted_until?: string; muted_forever?: boolean; writes: number; last?: string }
// kind heat: words that ask for likes; they break no rule (rule 0) and only
// mark a hot post doubtful (docs/PLAZA_HEAT_DESIGN.md §10)
export interface CommunityWord { id: number; word: string; kind: 'block' | 'watch' | 'rude' | 'heat'; rule: number; hits: number; by: string; created_at: string }
export interface Level { posts: number; comments: number; likes: number }
export interface CommunityRules {
  ai_on: boolean; ai_model: string; ai_pic_side: number; ai_pics_apart: boolean; ai_pic_cell: number; ai_tags_off: boolean; sample_pct: number; fold_score: number; new_held: number; age_min: number
  new: Level; normal: Level; limited: Level; new_days: number; new_writes: number; limited_days: number
  post_gap_minutes: number; comment_gap_secs: number; comments_per_post: number; likes_per_minute: number
  brand_posts_day: number; brand_replies_minute: number
  report_abuse_count: number; report_abuse_pct: number; report_low_weight: number; appeal_days: number
  // the plaza (§10, §12): when a city opens, the slow state, the same again, a store's day
  paused?: boolean; paused_at?: string
  plaza_open_stores: number; slow_post_minutes: number; slow_comment_secs: number; same_count: number; plaza_day_hour: number; store_held_days: number
  // "帮我写" for stores (Q20): the model, and how many times a store a day (0 is off)
  ai_write_model: string; ai_write_day: number
}
// auto: merged in by itself (docs/PLAZA_RADIUS_DESIGN.md §5.3)
export interface AdminPlazaPlace { province: string; city: string; stores: number; auto: boolean }
export interface AdminPlaza {
  id: number; country: string; name: string; names: Record<string, string>; open: 'auto' | 'on' | 'off'; shown: boolean
  slug: string // the city's address: /mall/<country>/<slug> (docs/SEO_DESIGN.md §8.1)
  state: 'normal' | 'slow' | 'strict' | 'readonly'; state_until?: string; stores: number; places: AdminPlazaPlace[]
  posts_24h: number; store_posts_24h: number; open_cases: number; created_days: number
  // its circle (docs/PLAZA_RADIUS_DESIGN.md §5, §11): the middle (null while it has none) and whether the platform set it,
  // the reach and the city's own (null: the country's), never merged by itself, the stores and the posts of 30 days in it
  center: [number, number] | null; center_set: boolean; radius_km: number; own_radius_km: number | null; no_auto: boolean
  circle_stores: number; posts_30d: number
  // heat_in: its plaza shows hot posts from past its circle (docs/PLAZA_HEAT_DESIGN.md §6.5)
  heat_in: boolean
}
export interface AdminPlazaCountry { code: string; mode: 'open' | 'stores' | 'closed'; age_min: number; phone_prefix: string; radius_km: number; merge_km: number; updated_at?: string
  // customers', and stores', videos (docs/PLAZA_VIDEO_DESIGN.md §11)
  customer_video: boolean; store_video: boolean }
// two cities close enough to merge that are not (docs/PLAZA_RADIUS_DESIGN.md §11)
export interface PlazaMergeHint { into: number; into_name: string; from: number; from_name: string; km: number; restricted?: boolean }
export interface AdminPlazaPause { id: number; branch_id: number; store: string; rule: number; until: string; note: string }
export interface AdminPlazaList { plazas: AdminPlaza[]; countries: AdminPlazaCountry[]; pauses: AdminPlazaPause[]; paused: boolean; paused_at?: string; open_stores: number; hints: PlazaMergeHint[] }

// "社区总览" (§11.8, §15)
export interface OverviewCounts {
  customer_posts: number; store_posts: number; comments: number; reports: number; cases_opened: number; cases_closed: number
  avg_minutes: number; held_avg_minutes: number; held: number; held_in_30: number; removed: number; muted: number
  appeals: number; overturned: number; upheld: number
}
export interface OverviewCity { id: number; name: string; country: string; customer_posts: number; store_posts: number; views: number; opens: number; enters: number; orders: number; all_orders: number }
export interface CommunityOverview {
  month: string; months: string[]; counts: OverviewCounts
  queue: { p1: number; p2: number; p3: number; appeals: number; oldest?: string }
  days: OverviewDay[]; cities: OverviewCity[]
  // hot posts (docs/PLAZA_HEAT_DESIGN.md §9.4): on with the switch on "打开";
  // far: read past their city now; waiting: for the platform before going further
  heat?: { far: number; waiting: number }
  // the second-hand market and the jobs (docs/SECONDHAND_JOBS_DESIGN.md §16)
  market?: OverviewMarket
}
export interface OverviewMarket {
  listings: number; sold: number; deals: number; tips: number; jobs: number; applies: number; hired: number
  // the new jobs by who posted them (docs/OPEN_HIRING_DESIGN.md §14): stores, businesses that only hire, people
  jobs_store?: number; jobs_hire_only?: number; jobs_person?: number
}
export interface OverviewDay extends Partial<OverviewMarket> { day: string; opened: number; closed: number }

export const RULES = [1, 2, 3, 4, 5, 6] as const
export const MUTE_DAYS = [0, 1, 7, 30, -1] as const
export const SOURCES = ['', 'report', 'words', 'ai', 'prereview', 'video_new', 'video_long', 'video_unseen', 'stopped', 'risk', 'dupe', 'strict', 'plaza', 'industry', 'sample', 'ops_check', 'ops_takedown', 'rescan', 'manual'] as const
export const PAUSE_DAYS = [0, 7, 30] as const
export const PLAZA_STATES = ['normal', 'slow', 'strict', 'readonly'] as const

const A = '/admin/community'
export const queue = (status: 'open' | 'closed', kind = '', source = '', page = 1) =>
  get<{ cases: ModCase[]; total: number; counts: Record<string, number> }>(`${A}/queue?status=${status}&kind=${kind}&source=${source}&page=${page}&page_size=30`)
export const caseDetail = (id: number) => get<ModCaseDetail>(`${A}/cases/${id}`)
export const decide = (id: number, d: { decision: string; rule: number; note: string; mute_days: number; pause_days?: number; at_secs?: number; copied?: boolean }) => post(`${A}/cases/${id}/decide`, d)
// a post by its link, looked at without waiting for a report
export const openCase = (link: string, note = '') => post<{ id: number }>(`${A}/cases`, { link, note })
export const cleanSame = (id: number, rule: number) => post<{ removed: number }>(`${A}/cases/${id}/clean-same`, { rule })
// the plaza's cities, countries and the switch (§10.2, §12.4, §12.5, §13.3)
export const adminPlazas = () => get<AdminPlazaList>(`${A}/plazas`)
export const savePlaza = (id: number, p: { name: string; names: Record<string, string>; open: string; slug?: string; heat_in?: boolean }) => put(`${A}/plazas/${id}`, p)
export const setPlazaState = (id: number, state: string, hours: number) => post(`${A}/plazas/${id}/state`, { state, hours })
export const mergePlazas = (into: number, from: number[]) => post(`${A}/plazas/${into}/merge`, { from })
export const splitPlaza = (id: number, place: { country: string; province: string; city: string }) => post<{ id: number }>(`${A}/plazas/${id}/split`, place)
export const translatePlazaName = (name: string) => post<{ names: Record<string, string> }>(`${A}/plazas/translate`, { name })
export const savePlazaCountry = (cc: string, c: { mode: string; age_min: number; phone_prefix: string; radius_km?: number; merge_km?: number; customer_video?: boolean; store_video?: boolean }) => put(`${A}/countries/${cc}`, c)
// a city's middle (null: the middle of its stores) and reach (0: the country's), docs/PLAZA_RADIUS_DESIGN.md §11
export const savePlazaCircle = (id: number, c: { center: [number, number] | null; radius_km: number }) => put(`${A}/plazas/${id}/circle`, c)
export const communityPause = (on: boolean) => post<{ paused: boolean }>(`${A}/pause`, { on })
export const pausePlazaStore = (bid: number, days: number, rule: number, note: string) => post(`${A}/stores/${bid}/plaza-pause`, { days, rule, note })
export const liftPlazaPause = (id: number) => post(`${A}/plaza-pauses/${id}/lift`)
export const translateCase = (id: number) => get<{ text: string }>(`${A}/cases/${id}/translation`)
export const people = (q: string, filter: string) => get<{ people: PeopleRow[] }>(`${A}/people?q=${encodeURIComponent(q)}&filter=${filter}`)
export const person = (id: number) => get<CommunityPerson>(`${A}/people/${id}`)
export const mute = (id: number, days: number, rule: number, note: string) => post(`${A}/people/${id}/mute`, { days, rule, note })
export const unmute = (id: number) => post(`${A}/people/${id}/unmute`)
export const marketOff = (id: number, days: number, rule: number, note: string) => post(`${A}/people/${id}/market-off`, { days, rule, note })
export const marketOn = (id: number) => post(`${A}/people/${id}/market-on`)
export const houseOff = (id: number, days: number, rule: number, note: string) => post(`${A}/people/${id}/house-off`, { days, rule, note })
export const houseOn = (id: number) => post(`${A}/people/${id}/house-on`)
export const cleanup = (id: number, days: number, rule: number, note: string) => post<{ removed: number }>(`${A}/people/${id}/cleanup`, { days, rule, note })
export const appeals = (status: 'open' | 'done') => get<{ appeals: ModAction[] }>(`${A}/appeals?status=${status}`)
export const decideAppeal = (id: number, overturn: boolean, note: string) => post(`${A}/appeals/${id}/decide`, { overturn, note })
export const rules = () => get<CommunityRules>(`${A}/settings`)
// how many customers each store opened (docs/PROFILE_MOMENTS_DESIGN.md §8.4)
export interface ShopViewDay { branch_id: number; store: string; day: string; n: number; refused: number }
export const shopViews = (days = 7) => get<{ days: ShopViewDay[] | null }>(`/admin/community/shop-views?days=${days}`)
export const overview = (month = '', fresh = false) => getKept<CommunityOverview>(`${A}/overview${month ? '?month=' + month : ''}`, fresh)
export const saveRules = (r: CommunityRules) => put<CommunityRules>(`${A}/settings`, r)
export const words = () => get<{ words: CommunityWord[] }>(`${A}/words`)
export const addWords = (w: string, kind: string, rule: number) => post<{ added: number }>(`${A}/words`, { words: w, kind, rule })
export const dropWord = (id: number) => del(`${A}/words/${id}`)
export const scanWords = (ids: number[]) => post<{ found: number }>(`${A}/words/scan`, { ids })

// waited: "等了 12 分钟"
export function waited(iso: string, now = Date.now()): string {
  const m = Math.max(0, Math.round((now - new Date(iso).getTime()) / 60000))
  if (m < 60) return `${m}m`
  if (m < 1440) return `${Math.floor(m / 60)}h${m % 60 ? ` ${m % 60}m` : ''}`
  return `${Math.floor(m / 1440)}d`
}

extend({
  'cy.nav': ['社区', 'Community'],
  'cy.queue': ['内容审核', 'Review'], 'cy.people': ['用户处罚', 'People'], 'cy.appeals': ['申诉', 'Appeals'],
  'cy.words': ['词库', 'Word list'], 'cy.settings': ['社区设置', 'Settings'],
  'cy.intro': ['店铺动态和评论的审核：被举报折叠的排在最前，然后是先审后发的，最后是抽检。删除和禁言都要人点，作者会收到通知，可以申诉一次。',
    'Store posts and comments to review: those hidden by reports first, then those waiting to go out, then samples. Only a person takes things down or mutes; the writer is told and can appeal once.'],
  // the queue
  'cy.p1': ['优先', 'Urgent'], 'cy.p2': ['先审后发', 'Held'], 'cy.p3': ['抽检', 'Samples'],
  'cy.open': ['待处理', 'Open'], 'cy.closed': ['已处理', 'Done'],
  'cy.k_all': ['全部', 'All'], 'cy.k_post': ['动态', 'Posts'], 'cy.k_comment': ['评论', 'Comments'],
  'cy.src.report': ['举报', 'Reports'], 'cy.src.words': ['词库', 'Words'], 'cy.src.ai': ['AI', 'AI'], 'cy.src.prereview': ['新用户先审', 'New writer'],
  'cy.src.sample': ['抽检', 'Sample'], 'cy.src.ops_check': ['运营内容抽查', 'Platform account check'], 'cy.src.ops_takedown': ['运营号删除请求', 'Takedown request (platform account)'], 'cy.src.rescan': ['词库回查', 'Word check'], 'cy.src.': ['全部来源', 'Any source'],
  'cy.src.video_new': ['新人的视频', 'A new writer\'s video'], 'cy.src.video_long': ['长视频', 'Long video'], 'cy.src.video_unseen': ['视频 AI 没看', 'Video not looked at by AI'],
  'cy.src.stopped': ['处罚期间的视频', 'Video while limited'], 'cy.src.manual': ['手工打开', 'Opened by hand'], 'cy.src.appeal': ['群视频申诉', 'Appeal of a group video'],
  'cy.src.dupe': ['疑似刷屏', 'Same again'], 'cy.src.strict': ['城市严格模式', 'Strict city'], 'cy.src.plaza': ['进广场前审核', 'Before the plaza'], 'cy.src.industry': ['按摩类店铺', 'Massage store'],
  'cy.waited': ['等了 {t}', 'Waiting {t}'],
  'cy.none': ['没有要处理的内容', 'Nothing to review'],
  'cy.pick': ['从左边选一条', 'Pick one on the left'], 'cy.pic': ['[图片]', '[picture]'],
  'cy.score': ['举报 {n} 条 · {score} 分', '{n} reports · {score} points'],
  'cy.ai.violation': ['AI：违规', 'AI: breaks the rules'], 'cy.ai.suspect': ['AI：可疑', 'AI: doubtful'], 'cy.ai.pass': ['AI：通过', 'AI: fine'], 'cy.ai.error': ['AI：没判断', 'AI: no answer'],
  'cy.ai_rule': ['第 {rule} 条', 'rule {rule}'],
  'cy.hits': ['命中词', 'Words found'],
  'cy.kind_post': ['动态', 'Post'], 'cy.kind_comment': ['评论', 'Comment'], 'cy.kind_person': ['个人主页（昵称和头像）', 'Page (name and picture)'],
  'cy.under': ['在这条动态下：', 'Under the post:'],
  'cy.status.scheduled': ['定了时间，还没发出', 'Timed, not out yet'], 'cy.status.preparing': ['视频准备中', 'Video on its way'],
  // a post's long video (docs/PLAZA_VIDEO_DESIGN.md §10.3)
  'cy.k_video': ['视频', 'Videos'], 'cy.videos': ['视频', 'Videos'],
  'cy.video_late': ['{n} 条视频等了超过 24 小时', '{n} videos have waited for more than 24 hours'],
  'cy.vf.pass': ['AI 看了 {n} 张画面，没发现问题', 'AI looked at {n} frames and found nothing'],
  'cy.vf.off': ['AI 检查没开，{n} 张画面都要人看', 'The AI check is off: look through all {n} frames'],
  'cy.vf.error': ['AI 没看成，要人看', 'AI could not look at it: a person has to'],
  'cy.vf.said': ['AI 看了 {n} 张画面，标出 {m} 处', 'AI looked at {n} frames and marked {m}'],
  'cy.vf.no_sound': ['声音没有检查。', 'The sound was not checked.'],
  'cy.vf.hint': ['点哪张就从哪里放', 'Press a frame to play from there'], 'cy.vf.page': ['第 {a} 页，共 {b} 页', 'Page {a} of {b}'],
  'cy.vf.each': ['每 {n} 秒', 'Every {n} s'], 'cy.vf.marks': ['只看标出来的 {n} 张', 'Only the {n} marked'],
  'cy.vf.prev': ['上一页', 'Back'], 'cy.vf.next': ['下一页', 'Next'], 'cy.vf.none': ['还没有画面表，视频处理好才有。', 'No frames yet: they come once the video is made.'],
  'cy.vw.bad': ['视频放不出来，刷新页面再试。', 'The video cannot be played. Reload the page and try again.'],
  'cy.vw.wait': ['视频还没处理好。', 'The video is not made yet.'], 'cy.vw.failed': ['视频处理失败，没有可以放的文件。', 'The video did not come out: there is nothing to play.'],
  'cy.copied': ['不是自己拍的', 'Not their own work'],
  'cy.copied_n': ['已经有 {n} 条被认定不是自己拍的，再有 1 条就 30 天不能发视频', '{n} found not to be their own already; one more and they post no videos for 30 days'],
  'cy.copied_first': ['第 2 条起 30 天不能发视频，文字和图片照常', 'From the 2nd one on: no videos for 30 days, words and pictures as before'],
  'cy.copied_stop': ['到 {day} 之前已经不能发视频', 'They post no videos until {day} already'],
  'cy.at': ['第几分钟（会告诉作者）', 'Where in the video (the writer is told)'], 'cy.at_now': ['用现在放到的 {at}', 'Where it plays now: {at}'], 'cy.at_none': ['不写', 'Leave out'],
  'cy.notice_copied': ['你的视频（“{ex}”）被认定不是自己拍的，已删除。{mute}可以在 {days} 天内申诉一次。', 'Your video ("{ex}") was found not to be your own and was taken down. {mute}You can appeal once within {days} days.'],
  'cy.notice_at': ['你的视频（“{ex}”）第 {at} 处违反社区规范第 {rule} 条，已删除。{mute}可以在 {days} 天内申诉一次。', 'Your video ("{ex}") breaks rule {rule} of the community at {at} and was taken down. {mute}You can appeal once within {days} days.'],
  'cy.link': ['贴动态链接，直接打开', 'Paste a post\'s link to open it'], 'cy.link_go': ['打开', 'Open'],
  'cy.link_bad': ['这不是动态的链接，应该像 /p/123', 'Not the link of a post: it looks like /p/123'], 'cy.link_gone': ['这条动态不在了，或者已经删掉了', 'This post is not there, or was taken down already'],
  'cy.status.published': ['显示中', 'Shown'], 'cy.status.checking': ['审核中', 'Being checked'], 'cy.status.pending': ['等审核，未发出', 'Held, not out'],
  'cy.status.folded': ['已折叠', 'Hidden'], 'cy.status.removed': ['已删除', 'Taken down'], 'cy.status.deleted': ['作者已删', 'Deleted by the writer'],
  'cy.gone': ['已超过 90 天，原文已彻底删除', 'Past 90 days; the words are gone for good'],
  'cy.translate': ['翻译成中文', 'Translate'], 'cy.translated': ['译文', 'Translation'],
  'cy.store_author': ['店铺', 'Store'], 'cy.customer_author': ['顾客', 'Customer'],
  'cy.see_person': ['看这个人', 'See this person'],
  'cy.reports': ['举报', 'Reports'], 'cy.report_by': ['{by}（{w} 分）', '{by} ({w})'],
  'cy.history': ['以前的处理', 'Earlier decisions'],
  // deciding
  'cy.decide': ['处理', 'Decide'], 'cy.rule': ['依据哪条规则', 'Which rule'],
  'cy.rule.1': ['1. 违法、色情、暴力、赌博、毒品、仇恨', '1. Illegal, sexual, violent, gambling, drugs, hate'],
  'cy.rule.2': ['2. 骚扰、人身攻击、泄露隐私', '2. Harassment, insults, someone\'s privacy'],
  'cy.rule.3': ['3. 留联系方式、外部链接（导流）', '3. Contacts or outside links'],
  'cy.rule.4': ['4. 虚假经历', '4. Not what really happened'],
  'cy.rule.5': ['5. 刷屏、无意义内容', '5. Spam, nothing meaningful'],
  'cy.rule.6': ['6. 无关买卖：租房、招聘、代购、换汇、签证', '6. Unrelated selling: flats, jobs, buying for others, money, visas'],
  'cy.this': ['这条内容', 'This'],
  'cy.d.out': ['不进广场（店铺页和个人主页照常显示）', 'Out of the plaza (still on its page)'],
  'cy.notice_out': ['你的一条动态（“{ex}”）不进附近广场了，店铺页照常显示。原因：社区规范第 {rule} 条。可以在 {days} 天内申诉一次。', 'Your post ("{ex}") is out of the plaza; it is still on its page. Rule {rule}. You can appeal once within {days} days.'],
  'cy.notice_person': ['昵称会改回“食客 NNNN”，头像删除，并通知本人。', 'The name goes back to "Diner NNNN", the picture is removed, and they are told.'],
  'cy.pause': ['门店暂停进广场', 'Keep the store out of the plaza'], 'cy.pause_0': ['不暂停', 'No'], 'cy.pause_7': ['7 天', '7 days'], 'cy.pause_30': ['30 天', '30 days'],
  'cy.same_batch': ['疑似刷屏：这段文字最近 2 天出现了多次', 'Same again: these words came several times in 2 days'],
  'cy.clean_same': ['清理这一批', 'Take down all of them'],
  'cy.clean_same_confirm': ['删除最近 2 天里所有相同文字的动态和评论（依据第 {rule} 条），各自通知作者？', 'Take down every post and comment with these words of the last 2 days (rule {rule}), telling each writer?'],
  'cy.clean_same_done': ['已清理 {n} 条', '{n} taken down'],
  'cy.a.plaza_out': ['不进广场', 'Out of the plaza'], 'cy.a.plaza_pause': ['暂停进广场', 'Kept out of the plaza'],
  'cy.d.remove': ['删除', 'Take down'], 'cy.d.keep': ['没有违规，恢复显示', 'Fine: show it'], 'cy.d.severe': ['严重违法：删除并永久禁言', 'Serious crime: take down and mute for good'],
  'cy.severe_hint': ['儿童性剥削、恐怖主义、真实的人身威胁才用这一项。内容只给平台保留 90 天作证据，按当地法律报告。', 'Only for child sexual abuse, terrorism or a real threat to someone. The platform keeps it 90 days as evidence; report it as the law there says.'],
  'cy.severe_confirm': ['确定按严重违法处理？会删除并永久禁言。', 'Treat it as a serious crime? It is taken down and the writer is muted for good.'],
  'cy.mute': ['禁言', 'Mute'], 'cy.mute_0': ['不禁言', 'No'], 'cy.mute_1': ['1 天', '1 day'], 'cy.mute_7': ['7 天', '7 days'], 'cy.mute_30': ['30 天', '30 days'], 'cy.mute_-1': ['永久', 'For good'],
  'cy.note': ['备注（作者看不到）', 'Note (the writer does not see it)'],
  'cy.notice': ['作者会收到', 'The writer is told'],
  'cy.notice_remove': ['你的一条{what}（“{ex}”）违反社区规范第 {rule} 条，已删除。{mute}可以在 {days} 天内申诉一次。', 'Your {what} ("{ex}") breaks rule {rule} of the community and was taken down. {mute}You can appeal once within {days} days.'],
  'cy.notice_mute': ['禁言 {n} 天。', 'Muted for {n} days. '], 'cy.notice_forever': ['永久禁言。', 'Muted for good. '],
  'cy.notice_keep': ['被折叠过的会收到“已恢复显示”。举报的人收到“没有发现违规”。', 'If it was hidden, the writer hears it is shown again. Those who reported hear it does not break the rules.'],
  'cy.notice_store': ['店铺会收到一条平台消息，写明原因和申诉方法。', 'The store gets a platform message with the reason and how to appeal.'],
  'cy.skip': ['跳过', 'Skip'], 'cy.do': ['处理并看下一条', 'Decide and go on'],
  'cy.done': ['已处理', 'Done'], 'cy.decided': ['{who} 处理：{d}，第 {rule} 条', '{who}: {d}, rule {rule}'],
  // people
  'cy.search': ['昵称、主页号或手机号', 'Name, page number or phone'],
  'cy.f.all': ['发过言的', 'Everyone who wrote'], 'cy.f.muted': ['禁言中', 'Muted'], 'cy.f.struck': ['被处理过', 'With decisions'],
  'cy.c_name': ['顾客', 'Customer'], 'cy.c_strikes': ['违规', 'Strikes'], 'cy.c_writes': ['发言', 'Writes'], 'cy.c_last': ['最近', 'Last'], 'cy.c_state': ['状态', 'State'],
  'cy.muted_until': ['禁言到 {day}', 'Muted until {day}'], 'cy.muted_forever': ['永久禁言', 'Muted for good'], 'cy.ok': ['正常', 'Fine'],
  'cy.level.new': ['新用户', 'New'], 'cy.level.normal': ['普通', 'Normal'], 'cy.level.limited': ['受限', 'Limited'],
  'cy.joined': ['加入社区 {day}', 'Joined {day}'],
  'cy.ops': ['平台运营号', 'Platform account'],
  'cy.counts': ['动态 {p} · 评论 {c} · 被举报 {r} · 举报别人 {x}', 'Posts {p} · comments {c} · reported {r} · reports {x}'],
  'cy.do_mute': ['禁言', 'Mute'], 'cy.do_unmute': ['解除禁言', 'Lift the mute'], 'cy.do_cleanup': ['清理发言', 'Clean up'],
  'cy.cleanup_days': ['最近', 'The last'], 'cy.cleanup_hint': ['删除这段时间里的全部动态和评论，合并成一条通知', 'Takes down every post and comment of that time, with one notice'],
  'cy.cleanup_done': ['已清理 {n} 条', '{n} taken down'],
  'cy.recent': ['最近的发言', 'Lately'],
  'cy.days_n': ['{n} 天', '{n} days'],
  'cy.unmute_confirm': ['确定解除禁言？', 'Lift the mute?'],
  // appeals
  'cy.ap.open': ['待复核', 'To review'], 'cy.ap.done': ['已复核', 'Reviewed'],
  'cy.ap.text': ['申诉理由', 'Why'], 'cy.ap.by': ['原处理：{who}', 'Decided by {who}'],
  'cy.ap.overturn': ['改判：恢复', 'Undo it'], 'cy.ap.uphold': ['维持原处理', 'Keep it'],
  'cy.ap.note': ['给作者的一句话', 'A line for the writer'],
  'cy.ap.same': ['最好由另一位管理员复核；只有一位管理员时也可以，会记录在案。', 'Best reviewed by another administrator; with one administrator it is fine, and it is recorded.'],
  'cy.ap.case': ['看原来的内容', 'See what it was'], 'cy.ap.none': ['没有申诉', 'No appeals'],
  'cy.ap.upheld': ['维持', 'Kept'], 'cy.ap.overturned': ['已改判', 'Undone'],
  // what the platform decided about how far a hot post is read (docs/PLAZA_HEAT_DESIGN.md §9.3): no rule, a reason in words
  'cy.a.reach_hold': ['热门不放', 'Hot post held'], 'cy.a.reach_local': ['限本城', 'Kept local'], 'cy.a.heat_gamed': ['认定刷热度', 'Heat made up'],
  'cy.ai_why': ['原因：{why}', 'Why: {why}'],
  'cy.a.remove': ['删除', 'Taken down'], 'cy.a.severe': ['严重违法', 'Serious crime'], 'cy.a.mute': ['禁言', 'Muted'], 'cy.a.cleanup': ['清理', 'Cleaned up'],
  'cy.who_store': ['店铺：{name}', 'Store: {name}'],
  // words
  'cy.w.add': ['加词', 'Add words'], 'cy.w.words': ['一行一个', 'One a line'],
  'cy.w.kind': ['种类', 'Kind'],
  'cy.w.block': ['禁止：直接拦下，告诉他违反哪条', 'Blocked: stopped, with the rule'],
  'cy.w.watch': ['可疑：先审后发', 'Doubtful: held for review'],
  'cy.w.rude': ['不友善：发出前提醒一下，照样发的先审', 'Unkind: a reminder first; sent anyway, it is held'],
  'cy.w.k.block': ['禁止', 'Blocked'], 'cy.w.k.watch': ['可疑', 'Doubtful'], 'cy.w.k.rude': ['不友善', 'Unkind'], 'cy.w.k.heat': ['诱导互动', 'Asks for likes'],
  'cy.w.heat': ['诱导互动：照常发出；上了热门先由平台看一眼，再给更远的城市看', 'Asks for likes: goes out as written; once hot, the platform looks before it is read further away'],
  'cy.w.heat_hint': ['不算违规，不拦、不审，只影响热门动态跨地区', 'Breaks no rule: nothing is stopped or held; only how far a hot post is read'],
  'cy.w.heat_sub': ['“点赞抽奖”“评论送”这类拿好处换点赞评论的话。正文里有这些词的动态，热度到第 1 档的一半就在“推荐和热度 → 热门动态”里标“可疑”。',
    'Words that trade something for likes and comments. A post with one is marked doubtful under "Recommendations & heat → Hot posts" at half the first tier\'s heat.'],
  'cy.w.added': ['加了 {n} 个', '{n} added'],
  'cy.w.scan': ['查已有内容', 'Check what is out'],
  'cy.w.scan_hint': ['用勾选的词（不勾就用全部禁止词）查最近 90 天已发出的动态和评论，命中的进审核队列', 'Checks posts and comments of the last 90 days against the ticked words (all blocked words if none), and queues what matches'],
  'cy.w.found': ['找到 {n} 条，已进审核队列', '{n} found and queued'],
  'cy.w.hits': ['命中 {n}', '{n} hits'],
  'cy.w.delete_confirm': ['删掉这个词？', 'Remove this word?'],
  'cy.w.none': ['还没有词', 'No words yet'],
  // settings
  'cy.s.ai': ['AI 审核', 'AI review'], 'cy.s.ai_on': ['发出前用模型看一遍文字和图片', 'A model reads words and pictures before they go out'],
  'cy.s.ai_model': ['模型', 'Model'],
  'cy.s.ai_pic_side': ['给 AI 看的图片最长边（像素，越小越省 token）', 'Longest edge of a picture given to the model (pixels; smaller costs fewer tokens)'],
  'cy.s.ai_pics_sheet': ['多张图片拼成一张再给 AI 看（最多 9 张；关掉就每张单独发，只发前 4 张）',
    'Put a post’s pictures on one sheet for the model (up to 9; off: one by one, the first 4 only)'],
  'cy.s.ai_pic_cell': ['拼图里每张图的最长边（像素，200–512，越小越省 token）', 'Longest edge of each picture on the sheet (pixels, 200–512; smaller costs fewer tokens)'],
  'cy.s.ai_pics_sheet_hint': ['按 400 算：4 张图约 640 个 token，9 张约 1,420；每张单独发（800）时 4 张约 2,550。图越小，图上的小字越看不清。只有一张图时不拼，按上面的最长边发。',
    'At 400, four pictures cost about 640 tokens and nine about 1,420; one by one at 800, four cost about 2,550. The smaller the pictures, the harder small print on them is to read. A single picture is not put on a sheet: it goes at the longest edge above.'],
  'cy.s.ai_tags_off': ['分类按规则来：标签和关键词不让 AI 分，AI 只判能走多远和内容好坏（每条动态少用约 750 个 token）',
    'Tags by the rules: the model does not tag posts, it only says how far a post may travel and how good it is (some 750 tokens less a post)'],
  'cy.s.ai_tags_off_hint': ['打开前先到“推荐和热度 → 兴趣标签”看“规则和 AI 对得上吗”。', 'Before turning it on, see “The rules beside the model” under Reach & heat → Interest tags.'],
  'cy.s.ai_write': ['商家“帮我写”', 'Writing help for stores'], 'cy.s.ai_write_model': ['模型', 'Model'],
  'cy.s.ai_write_day': ['每家门店每天最多次数（0 是关闭）', 'Times a day per branch (0 is off)'], 'cy.s.sample': ['直接发出的抽检比例 %', 'Of what goes out, looked at afterwards (%)'],
  'cy.s.fold': ['举报满多少分自动折叠', 'Report points that hide it'], 'cy.s.new_held': ['新用户前几条先审后发', 'A new writer\'s first ones held'],
  'cy.s.age': ['发言最低年龄', 'Age to write'],
  'cy.s.levels': ['每天最多（动态 / 评论 / 点赞）', 'A day at most (posts / comments / likes)'],
  'cy.s.l_new': ['新用户', 'New'], 'cy.s.l_normal': ['普通', 'Normal'], 'cy.s.l_limited': ['受限', 'Limited'],
  'cy.s.new_days': ['注册多少天内算新用户', 'Days a writer is new'], 'cy.s.new_writes': ['或发出多少条以前', 'or until this many went out'],
  'cy.s.limited_days': ['被处理后受限天数', 'Days limited after a decision'],
  'cy.s.pace': ['节奏', 'Pace'], 'cy.s.post_gap': ['两条动态至少隔（分钟）', 'Minutes between posts'], 'cy.s.comment_gap': ['两条评论至少隔（秒）', 'Seconds between comments'],
  'cy.s.per_post': ['同一条动态下每天最多评论', 'Comments a day under one post'], 'cy.s.likes_min': ['每分钟最多点赞', 'Likes a minute'],
  'cy.s.brand': ['店铺', 'Stores'], 'cy.s.brand_posts': ['每个品牌每天最多发动态', 'Posts a brand a day'], 'cy.s.brand_replies': ['每分钟最多回复', 'Answers a minute'],
  'cy.s.abuse': ['乱举报', 'Reporting too much'], 'cy.s.abuse_count': ['一个月举报超过', 'Reports in a month over'],
  'cy.s.abuse_pct': ['且没有违规的比例超过 %', 'and kept at least (%)'], 'cy.s.abuse_weight': ['以后每次举报只算', 'then each counts'],
  'cy.s.appeal_days': ['处理后多少天内可以申诉', 'Days to appeal'],
  'cy.s.save': ['保存', 'Save'], 'cy.s.saved': ['已保存，立即生效', 'Saved; it applies now'],
  'cy.s.plaza': ['附近广场', 'The plaza'], 'cy.s.open_stores': ['一个城市满多少家店才开放', 'Stores that open a city'],
  'cy.s.same_count': ['同样的文字或图片一天内第几次起先审（疑似刷屏）', 'The same words or picture held from this time in a day'],
  'cy.s.day_hour': ['门店每天进广场 1 条，从几点算起（门店当地时间）', 'A branch\'s day in the plaza starts at (its own time)'],
  'cy.s.held_days': ['新店期之外，被处理过的门店多少天内进广场先审', 'Days a store decided against is checked before the plaza'],
  'cy.s.slow_post': ['城市“慢速”时两条动态至少隔（分钟）', 'Slow city: minutes between posts'],
  'cy.s.slow_comment': ['城市“慢速”时两条评论至少隔（秒）', 'Slow city: seconds between comments'],
  // the cities of the plaza (§10.2, §12.4, §12.5, §13.3)
  'cy.plazas': ['广场城市', 'Plaza cities'],
  // "社区总览" (§11.8, §15)
  'cy.overview': ['社区总览', 'Overview'],
  'cy.ov.intro': ['一个月里社区发了多少、举报和处理了多少、处理用了多久、申诉改判多少，以及广场给每个城市带来的进店和订单。月份按 UTC 算。', 'A month of the community: what was written, reported and decided, how long that took, appeals turned round, and what the plaza brought each city. Months are in UTC.'],
  'cy.ov.month': ['月份', 'Month'],
  'cy.ov.posts': ['动态', 'Posts'], 'cy.ov.posts_split': ['顾客 {c} · 商家 {s}', 'Customers {c} · stores {s}'],
  'cy.ov.comments': ['评论', 'Comments'], 'cy.ov.reports': ['举报', 'Reports'],
  'cy.ov.cases': ['进审核队列', 'Into the queue'], 'cy.ov.closed': ['处理完 {n} 条', '{n} decided'],
  'cy.ov.avg': ['人工处理平均用时', 'Average time to decide'],
  'cy.ov.held': ['先审后发 30 分钟内处理', 'Held items decided in 30 minutes'],
  'cy.ov.held_sub': ['{n} / {all} 条 · 平均 {avg}', '{n} of {all} · average {avg}'],
  'cy.ov.removed': ['删除', 'Taken down'], 'cy.ov.muted': ['禁言 {n} 次', 'Muted {n} times'],
  'cy.ov.appeals': ['申诉', 'Appeals'], 'cy.ov.overturned': ['改判 {n}（{pct}）', 'Overturned {n} ({pct})'],
  'cy.ov.m': ['{n} 分钟', '{n} min'], 'cy.ov.hm': ['{h} 小时 {m} 分', '{h} h {m} min'],
  'cy.pz.heat_in': ['接收外面的内容', 'Reads posts from elsewhere'],
  'cy.pz.heat_in_hint': ['关掉以后，这个城市的“推荐”只有自己圈里的和读者关注的人发的，“热门”只有本城一张榜；它自己的动态照样可以给别的城市看。档位在“推荐和热度”。',
    'Off: "For you" in this city has only what is in its own circle and what the accounts a reader follows wrote, and "Hot" has the city\'s list alone; its own posts are still read elsewhere. The tiers are under "Recommendations & heat".'],
  'cy.ov.heat_far': ['热门动态：{n} 条正在跨地区展示', 'Hot posts: {n} read past their city'], 'cy.ov.heat_wait': ['{n} 条等平台放行', '{n} waiting for the platform'],
  'cy.ov.heat_go': ['去看', 'Open'],
  'cy.ov.queue': ['现在的队列和最近 30 天', 'The queue now and the last 30 days'],
  'cy.ov.q_all': ['待处理 {n} 条', '{n} waiting'], 'cy.ov.q_appeals': ['申诉 {n} 条', '{n} appeals'],
  'cy.ov.q_oldest': ['最早的 {at}', 'Oldest {at}'], 'cy.ov.q_go': ['去审核', 'Review'],
  'cy.ov.days': ['最近 30 天每天进队列和处理完的条数', 'Items into the queue and decided, each of the last 30 days'],
  'cy.ov.day_tip': ['{day}：进 {o} 条，处理完 {c} 条', '{day}: {o} in, {c} decided'],
  'cy.ov.opened': ['进队列', 'In'], 'cy.ov.closed_k': ['处理完', 'Decided'],
  'cy.ov.mk': ['二手闲置和求职招聘', 'Second-hand and jobs'],
  'cy.ov.mk_hint': ['本月新发布、成交和会话；风险提醒是买卖会话里自动弹出的防骗提示', 'This month: new, sold and chats; tips are the scam warnings shown in sale chats'],
  'cy.ov.mk_listings': ['新闲置', 'New listings'], 'cy.ov.mk_sold': ['已成交', 'Sold'], 'cy.ov.mk_deals': ['买卖会话', 'Sale chats'],
  'cy.ov.mk_tips': ['风险提醒', 'Scam tips shown'], 'cy.ov.mk_jobs': ['新职位', 'New jobs'],
  'cy.ov.mk_jobs_by': ['门店 {s} · 只招人 {h} · 个人 {p}', 'Stores {s} · hiring only {h} · people {p}'], 'cy.ov.mk_applies': ['投递', 'Applications'],
  'cy.ov.mk_hired': ['已录用', 'Hired'], 'cy.ov.mk_rate': ['成交率 {pct}', '{pct} sold'], 'cy.ov.mk_hire_rate': ['录用率 {pct}', '{pct} hired'],
  'cy.ov.mk_day_tip': ['{day}：新闲置 {l}，成交 {s}，投递 {a}，录用 {h}', '{day}: {l} new, {s} sold, {a} applied, {h} hired'],
  'cy.ov.cities': ['广场带来的进店和订单（按城市）', 'What the plaza brought, by city'],
  'cy.ov.cities_hint': ['看过、点开、进店是广场和个人主页里的人数（同一人一天算一次）；广场带来的订单：看过或点过广场里的动态后 24 小时内完成的订单；占比是它占这个城市所有门店完成订单的比例。', 'Seen, opened and to the store count people in the plaza and on people\'s pages (once a person a day). Orders: finished within 24 hours of seeing or opening a post in the plaza. Share: of all finished orders of the city\'s stores.'],
  'cy.ov.city': ['城市', 'City'], 'cy.ov.c_posts': ['顾客 / 商家动态', 'Customer / store posts'],
  'cy.ov.c_views': ['看过', 'Seen'], 'cy.ov.c_opens': ['点开', 'Opened'], 'cy.ov.c_enters': ['进店', 'To the store'],
  'cy.ov.c_orders': ['广场带来的订单', 'Orders from the plaza'], 'cy.ov.c_all': ['全部完成订单', 'All finished orders'], 'cy.ov.c_share': ['占比', 'Share'],
  'cy.ov.total': ['合计', 'Total'], 'cy.ov.none': ['这个月还没有数据', 'Nothing this month yet'],
  'cy.pz.intro': ['城市由门店地址自动生成（名字先用英文）。顾客选一个城市，看的是它中心点附近（默认 100 公里）同一个国家的所有内容；中心相距 30 公里内的市会自动合并到店多的那个，也可以手工合并、拆开、起中文和其他语言的名字；店铺数够了自动开放，也可以手工开关。',
    'Cities come from the stores\' addresses (in English at first). A customer who picks a city reads everything of its country within its reach (100 km by default) of its middle; cities whose middles are within 30 km merge by themselves into the one with more stores. Merge, split and name them in each language by hand too; a city opens with enough stores, or by hand.'],
  'cy.pz.pause': ['全平台紧急开关', 'Emergency switch'],
  'cy.pz.pause_hint': ['打开后所有顾客只能看、不能发言和评论；商家动态照常。出现大规模刷屏或突发事件时用。', 'While on, customers everywhere can read but not post or comment; stores post as usual. For a flood of spam or an emergency.'],
  'cy.pz.pause_on': ['打开紧急开关', 'Switch on'], 'cy.pz.pause_off': ['关闭紧急开关', 'Switch off'],
  'cy.pz.pause_confirm': ['确定打开？所有顾客将不能发言和评论。', 'Switch on? No customer can post or comment.'],
  'cy.pz.paused_short': ['社区紧急开关已打开：顾客只能看，不能发言和评论。点这里关闭', 'The community emergency switch is on: customers can only read. Click here to turn it off'],
  'cy.pz.paused_bar': ['紧急开关已打开（{at} 起）：顾客只能看，不能发言和评论', 'The emergency switch is on (since {at}): customers can read but not write'],
  'cy.pz.countries': ['国家规则', 'Countries'],
  'cy.pz.c_code': ['国家', 'Country'], 'cy.pz.c_mode': ['开放程度', 'Open to'], 'cy.pz.c_age': ['最低年龄（0 = 平台）', 'Age (0 = the platform\'s)'], 'cy.pz.c_video': ['谁能发视频', 'Videos from'], 'cy.pz.c_video_c': ['顾客', 'customers'], 'cy.pz.c_video_s': ['商家', 'stores'], 'cy.pz.c_prefix': ['只许这个区号发言', 'Only this number prefix writes'],
  'cy.pz.mode.open': ['顾客和商家都能发', 'Customers and stores'], 'cy.pz.mode.stores': ['只开放商家动态', 'Stores only'], 'cy.pz.mode.closed': ['不开放广场', 'Closed'],
  'cy.pz.cities': ['城市', 'Cities'],
  'cy.pz.name': ['名字', 'Name'], 'cy.pz.places': ['包含的市', 'Places'], 'cy.pz.stores': ['店铺', 'Stores'], 'cy.pz.open': ['开放', 'Open'],
  'cy.pz.open.auto': ['自动（满 {n} 家）', 'By itself ({n} stores)'], 'cy.pz.open.on': ['手工开放', 'Open'], 'cy.pz.open.off': ['手工关闭', 'Closed'],
  'cy.pz.shown': ['顾客能看到', 'Shown'], 'cy.pz.hidden': ['未开放', 'Not open'],
  'cy.pz.state': ['状态', 'State'],
  'cy.pz.st.normal': ['正常', 'Normal'], 'cy.pz.st.slow': ['慢速', 'Slow'], 'cy.pz.st.strict': ['严格（全部先审）', 'Strict (all held)'], 'cy.pz.st.readonly': ['只读', 'Read-only'],
  'cy.pz.hours': ['持续（小时，0 = 一直）', 'For (hours, 0 = until changed)'], 'cy.pz.until': ['到 {at}', 'until {at}'],
  'cy.pz.day': ['24 小时：顾客 {c} · 商家 {s} · 待审 {o}', '24h: customers {c} · stores {s} · open {o}'],
  'cy.pz.rename': ['起名', 'Names'], 'cy.pz.zh': ['中文名', 'Chinese name'], 'cy.pz.auto_tr': ['自动翻译', 'Translate'],
  'cy.pz.slug': ['网址', 'Address'],
  'cy.pz.slug_hint': ['城市页的网址，只能用小写英文字母、数字和 -，例如 makati、quezon-city。改了以后旧网址会自动跳到新网址，搜索引擎也会跟着换。', 'The address of the city pages: lowercase letters, digits and -, like makati or quezon-city. The old address moves to the new one, and search engines follow.'],
  'cy.pz.slug_taken': ['这个国家已经有城市用过这个网址，换一个。', 'Another city of this country has or had this address; pick another.'],
  'cy.pz.slug_bad': ['网址只能用小写英文字母、数字和 -（不能全是数字，最多 50 个字）。', 'Use lowercase letters, digits and - (not only digits, at most 50).'],
  'cy.pz.merge': ['合并', 'Merge'], 'cy.pz.merge_into': ['合并到“{name}”', 'Merge into "{name}"'],
  'cy.pz.merge_hint': ['勾选同一个国家的几个城市，再在要保留的那个上点“合并到这里”', 'Tick cities of one country, then press "Merge here" on the one to keep'],
  'cy.pz.merge_here': ['合并到这里', 'Merge here'], 'cy.pz.merge_confirm': ['把勾选的 {n} 个城市合并到“{name}”？它们的发言也一起搬过来。', 'Merge the {n} ticked cities into "{name}"? Their posts move too.'],
  'cy.pz.split': ['拆出', 'Split out'], 'cy.pz.split_confirm': ['把 {city} 拆成单独的城市？', 'Make {city} a city of its own?'],
  'cy.pz.pauses': ['暂停进广场的门店', 'Stores kept out of the plaza'], 'cy.pz.lift': ['提前恢复', 'Lift now'], 'cy.pz.no_pauses': ['没有', 'None'],
  'cy.pz.c_radius': ['城市半径（公里）', 'Reach of a city (km)'], 'cy.pz.c_merge': ['自动合并距离（公里，0 = 不合并）', 'Merge within (km, 0 = never)'],
  'cy.pz.reach': ['附近 {km} 公里 · 圈里 {s} 家店 · 30 天 {p} 条动态', 'Within {km} km · {s} stores · {p} posts in 30 days'],
  'cy.pz.no_center': ['还没有中心点（没有在地图上的店）', 'No middle yet (no store on the map)'],
  'cy.pz.center_by_stores': ['中心：店铺的中间点', 'Middle: of its stores'], 'cy.pz.center_by_platform': ['中心：平台设的', 'Middle: set by the platform'],
  'cy.pz.radius_country': ['国家默认', 'the country\'s'], 'cy.pz.auto': ['自动', 'Auto'],
  'cy.pz.no_auto': ['不自动合并', 'Never merged by itself'], 'cy.pz.no_auto_hint': ['平台拆出或手工合并过的城市，不会再被自动并到别的城市', 'Split out or merged by hand: never merged into another by itself'],
  'cy.pz.circle': ['中心和半径', 'Middle and reach'],
  'cy.pz.center': ['中心点', 'Middle'], 'cy.pz.center_ph': ['纬度, 经度（例如 14.5995, 120.9842）', 'Latitude, longitude (like 14.5995, 120.9842)'],
  'cy.pz.center_pick': ['在地图上选', 'Pick on the map'], 'cy.pz.center_stores': ['用店铺的中间点', 'Use the middle of its stores'],
  'cy.pz.center_bad': ['中心点格式不对：填“纬度, 经度”', 'Write the middle as "latitude, longitude"'],
  'cy.pz.radius_in': ['半径（公里，5–500，空着用国家默认 {km}）', 'Reach (km, 5–500; empty for the country\'s {km})'],
  'cy.pz.circle_hint': ['顾客选这个城市时，看的是中心点这个半径内、同一个国家的动态、二手闲置和职位；城市页（Google 收录）也一样。', 'Customers who pick this city read the posts, listings and jobs of its country within this reach of the middle; so do the city pages search engines read.'],
  'cy.pz.hints': ['合并建议', 'Cities to merge'],
  'cy.pz.hints_hint': ['中心相距很近、还没合并的城市（平台拆出或手工合并过的、或国家关了自动合并）。合并后旧网址自动跳到合并后的城市。', 'Cities whose middles are close and that are not merged (split out or merged by hand, or the country merges none by itself). The merged one\'s address leads to the other.'],
  'cy.pz.hint_line': ['“{from}” 和 “{into}” 相距 {km} 公里', '"{from}" and "{into}" are {km} km apart'],
  'cy.pz.hint_go': ['并到“{into}”', 'Merge into "{into}"'],
  'cy.pz.hint_restricted': ['有限制', 'Held back'],
  'cy.pz.hint_restricted_hint': ['其中有城市被平台设了状态（慢速/严格/只读）、关闭或不收录，所以没有自动合并。手工合并要先在目标城市设上同样的限制，或先在原城市解除。', 'One of them is held back by the platform (slow, strict or read-only, closed, or kept out of search engines), so they were not merged by themselves. To merge by hand, set the same on the city it goes into first, or lift it.'],
  'cy.pz.merge_restricted': ['要并进去的城市有目标城市没有的限制（状态、关闭或不收录）。先在目标城市设上同样的限制，或先在原城市解除，再合并。', 'A city to merge is held back in a way the city it goes into is not (state, closed or kept out of search engines). Set the same there first, or lift it, then merge.'],
  'cy.pz.saved': ['已保存', 'Saved'], 'cy.pz.none': ['还没有城市：门店保存位置后会自动出现', 'No city yet: they appear once stores save their place'],
})

// the second-hand channel in the queue and on a person (docs/SECONDHAND_JOBS_DESIGN.md §8, §12)
extend({
  'cy.k_review': ['交易评价', 'Sale reviews'], 'cy.kind_review': ['交易评价', 'Sale review'],
  'cy.k_listing': ['闲置', 'Listings'], 'cy.kind_listing': ['闲置', 'Listing'],
  'cy.k_house': ['房源', 'Homes'], 'cy.kind_house': ['房源', 'Home'], 'cy.open_house': ['打开房源页', 'Open the home'],
  'cy.k_house_want': ['求租求购', 'Wanted homes'], 'cy.kind_house_want': ['求租求购', 'Wanted home'], 'cy.open_want': ['打开求租求购', 'Open what they look for'],
  'cy.mute_house': ['停用房屋', 'Stop in homes'], 'cy.a.house_off': ['停用房屋', 'Homes stopped'],
  'cy.side_h.customer': ['问房的人', 'Asking'], 'cy.side_h.other': ['发布人', 'Lister'], 'cy.side_h.system': ['系统', 'System'],
  'cy.rr.fee': ['先收看房费、定金', 'Asks money first'], 'cy.rr.impersonate': ['冒充房东或中介', 'Not the owner or an agent'],
  'cy.rr.discrim': ['歧视（限国籍、民族、宗教）', 'Discrimination'], 'cy.rr.harass': ['骚扰', 'Harassment'], 'cy.rr.privacy': ['泄露隐私', 'Privacy'], 'cy.rr.other': ['其他', 'Other'],
  'hr.flag.words': ['有骗局话术（定金、看房费、人在国外…）', 'Scam words (deposit first, viewing fee, abroad…)'], 'hr.flag.struck': ['发布人以前被拿掉过', 'The lister was taken down before'],
  // the comments under the news (docs/NEWS_DESIGN.md §6.7)
  'cy.k_news_comment': ['新闻评论', 'News comments'], 'cy.kind_news_comment': ['新闻评论', 'News comment'],
  'cy.under_news': ['新闻：', 'On the news: '], 'cy.open_news': ['打开新闻', 'Open the news'], 'cy.src.risk': ['会话风险', 'Chat risk'],
  'cy.rr.video': ['视频内容不当', 'The video is not fit to send'],
  'cy.rr.banned': ['禁售品', 'Not allowed'], 'cy.rr.fake': ['假货', 'Fake'], 'cy.rr.untrue': ['价格或描述不实', 'Untrue'], 'cy.rr.sold': ['已卖了还挂着', 'Already sold'],
  'cy.a.market_off': ['停用二手', 'Market stopped'],
  'cy.a.follow_stop': ['不能关注别人', 'Kept from following'], 'cy.a.fans_fake': ['认定刷粉', 'Followers made up'], 'cy.d.follow_stop': ['一段时间不能关注别人', 'Kept from following for a time'], 'cy.open_listing': ['打开闲置页', 'Open the listing'],
  'cy.side_m.customer': ['买家', 'Buyer'], 'cy.side_m.other': ['卖家', 'Seller'], 'cy.side_m.system': ['系统', 'System'],
  'cy.side_dm.it': ['被举报的人', 'The one reported'], 'cy.side_dm.them': ['对方', 'The other'],
  'cy.dm_thread': ['这段私聊里被举报的消息', 'The reported messages of this chat'],
  'cy.dm_tag': ['群友私聊', 'Private chat'], 'cy.dm_note': ['两位群友的私聊，平台只看得到被举报的消息', 'Two group mates in private: only the reported messages are shown'],
  'cy.mute_market': ['停用二手', 'Stop in the market'],
  'cy.do_market_off': ['停用二手', 'Stop in the market'], 'cy.do_market_on': ['恢复二手', 'Let them back'],
  'cy.market_on_confirm': ['让这个人重新发闲置、发起买卖会话？', 'Let them list and start chats again?'],
  'cy.market_off_until': ['二手停用到 {day}', 'Market stopped until {day}'], 'cy.market_off_forever': ['二手永久停用', 'Market stopped for good'],
  'cy.do_house_off': ['停用房屋', 'Stop in homes'], 'cy.do_house_on': ['恢复房屋', 'Let them back in homes'],
  'cy.house_on_confirm': ['让这个人重新发房源、发起聊一聊、看电话？', 'Let them list homes, ask and see numbers again?'],
  'cy.house_off_until': ['房屋停用到 {day}', 'Homes stopped until {day}'], 'cy.house_off_forever': ['房屋永久停用', 'Homes stopped for good'],
  'cy.houses_n': ['房源 {n} 套', '{n} homes'], 'cy.house_hint': ['只停房屋（发房源、聊一聊、看电话），在架的全部下架；点单和社区照常。', 'Only homes (listing, asking, numbers); what they have up comes off. Ordering and the community go on.'],
  'cy.listings_n': ['闲置 {n} 件', '{n} listings'], 'cy.market_hint': ['只停二手（发闲置、发起会话），在卖的全部下架；点单和社区照常。', 'Only the market (listing, starting chats); what they have up comes off. Ordering and the community go on.'],
  'hr.flag.new_seller': ['新卖家的前几件，平台先审', 'A new seller\'s first ones: the platform looks first'],
  'hr.flag.same_photo': ['照片和别人的闲置一样', 'The same picture as someone else\'s listing'],
  'hr.flag.strict': ['城市严格模式', 'The city is strict'],
  'hr.flag.high_price': ['单价超过上限，平台先审', 'Above the price that is looked at first'],
  'hr.flag.low_price': ['价格远低于同城同类，小心诈骗', 'Far under similar things in the city: may be a scam'],
})
