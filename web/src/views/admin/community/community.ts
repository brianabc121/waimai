// The platform's side of the community under store posts
// (docs/FEED_PLAZA_DESIGN.md §11, §12): the queue of cases, decisions,
// people, appeals, the word list and the numbers. Texts are [zh, en].
import { del, get, post, put } from '../../../api'
import { extend } from '../../../i18n'
import type { CardView } from '../../../cards'
import type { ModAction, PostFace, PostMedia } from '../../../posts'

export interface ModContent {
  status: string; body: string; lang: string; media: PostMedia[]; cards: CardView[]; at: string; author: PostFace
  store?: string; post_id?: number; post_body?: string; phone?: string; gone?: boolean
  // a group's message or a group (docs/CUSTOMER_GROUP_DESIGN.md §12.3): the group and the messages around it
  group_id?: number; group_name?: string; around?: { seq: number; who: string; staff: boolean; kind: string; body: string; status: string; this: boolean; at: string }[]
}
export interface ModCase {
  id: number; kind: 'post' | 'comment' | 'gmsg' | 'group'; target_id: number; priority: number; sources: string[]; status: string
  ai_verdict: string; ai_rule: number; ai_reason: string; hit_words: string[]; report_score: number; reports: number
  opened_at: string; closed_at?: string; decision: string; rule: number; note: string; closed_by?: string
  content: ModContent | null; customer_id?: number; branch_id?: number
}
export interface ModReport { id: number; reason: string; note: string; weight: number; by: string; at: string }
export interface CommunityPerson {
  customer_id: number; handle: string; nickname: string; phone: string; avatar: boolean; joined: string; level: string; strikes: number
  muted_until?: string; muted_forever?: boolean; off: boolean; posts: number; comments: number; reported: number; reports: number
  actions: ModAction[]; recent: { kind: string; id: number; post_id: number; body: string; status: string; at: string }[]
}
export interface ModCaseDetail extends ModCase { report_list: ModReport[]; person?: CommunityPerson; actions: ModAction[] }
export interface PeopleRow { customer_id: number; handle: string; nickname: string; phone: string; strikes: number; muted_until?: string; muted_forever?: boolean; writes: number; last?: string }
export interface CommunityWord { id: number; word: string; kind: 'block' | 'watch' | 'rude'; rule: number; hits: number; by: string; created_at: string }
export interface Level { posts: number; comments: number; likes: number }
export interface CommunityRules {
  ai_on: boolean; ai_model: string; sample_pct: number; fold_score: number; new_held: number; age_min: number
  new: Level; normal: Level; limited: Level; new_days: number; new_writes: number; limited_days: number
  post_gap_minutes: number; comment_gap_secs: number; comments_per_post: number; likes_per_minute: number
  brand_posts_day: number; brand_replies_minute: number
  report_abuse_count: number; report_abuse_pct: number; report_low_weight: number; appeal_days: number
}

export const RULES = [1, 2, 3, 4, 5, 6] as const
export const MUTE_DAYS = [0, 1, 7, 30, -1] as const
export const SOURCES = ['', 'report', 'words', 'ai', 'prereview', 'sample', 'rescan'] as const

const A = '/admin/community'
export const queue = (status: 'open' | 'closed', kind = '', source = '', page = 1) =>
  get<{ cases: ModCase[]; total: number; counts: Record<string, number> }>(`${A}/queue?status=${status}&kind=${kind}&source=${source}&page=${page}&page_size=30`)
export const caseDetail = (id: number) => get<ModCaseDetail>(`${A}/cases/${id}`)
export const decide = (id: number, d: { decision: string; rule: number; note: string; mute_days: number }) => post(`${A}/cases/${id}/decide`, d)
export const translateCase = (id: number) => get<{ text: string }>(`${A}/cases/${id}/translation`)
export const people = (q: string, filter: string) => get<{ people: PeopleRow[] }>(`${A}/people?q=${encodeURIComponent(q)}&filter=${filter}`)
export const person = (id: number) => get<CommunityPerson>(`${A}/people/${id}`)
export const mute = (id: number, days: number, rule: number, note: string) => post(`${A}/people/${id}/mute`, { days, rule, note })
export const unmute = (id: number) => post(`${A}/people/${id}/unmute`)
export const cleanup = (id: number, days: number, rule: number, note: string) => post<{ removed: number }>(`${A}/people/${id}/cleanup`, { days, rule, note })
export const appeals = (status: 'open' | 'done') => get<{ appeals: ModAction[] }>(`${A}/appeals?status=${status}`)
export const decideAppeal = (id: number, overturn: boolean, note: string) => post(`${A}/appeals/${id}/decide`, { overturn, note })
export const rules = () => get<CommunityRules>(`${A}/settings`)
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
  'cy.src.sample': ['抽检', 'Sample'], 'cy.src.rescan': ['词库回查', 'Word check'], 'cy.src.': ['全部来源', 'Any source'],
  'cy.waited': ['等了 {t}', 'Waiting {t}'],
  'cy.none': ['没有要处理的内容', 'Nothing to review'],
  'cy.pick': ['从左边选一条', 'Pick one on the left'], 'cy.pic': ['[图片]', '[picture]'],
  'cy.score': ['举报 {n} 条 · {score} 分', '{n} reports · {score} points'],
  'cy.ai.violation': ['AI：违规', 'AI: breaks the rules'], 'cy.ai.suspect': ['AI：可疑', 'AI: doubtful'], 'cy.ai.pass': ['AI：通过', 'AI: fine'], 'cy.ai.error': ['AI：没判断', 'AI: no answer'],
  'cy.ai_rule': ['第 {rule} 条', 'rule {rule}'],
  'cy.hits': ['命中词', 'Words found'],
  'cy.kind_post': ['动态', 'Post'], 'cy.kind_comment': ['评论', 'Comment'],
  'cy.under': ['在这条动态下：', 'Under the post:'],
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
  'cy.ap.none': ['没有申诉', 'No appeals'],
  'cy.ap.upheld': ['维持', 'Kept'], 'cy.ap.overturned': ['已改判', 'Undone'],
  'cy.a.remove': ['删除', 'Taken down'], 'cy.a.severe': ['严重违法', 'Serious crime'], 'cy.a.mute': ['禁言', 'Muted'], 'cy.a.cleanup': ['清理', 'Cleaned up'],
  'cy.who_store': ['店铺：{name}', 'Store: {name}'],
  // words
  'cy.w.add': ['加词', 'Add words'], 'cy.w.words': ['一行一个', 'One a line'],
  'cy.w.kind': ['种类', 'Kind'],
  'cy.w.block': ['禁止：直接拦下，告诉他违反哪条', 'Blocked: stopped, with the rule'],
  'cy.w.watch': ['可疑：先审后发', 'Doubtful: held for review'],
  'cy.w.rude': ['不友善：发出前提醒一下，照样发的先审', 'Unkind: a reminder first; sent anyway, it is held'],
  'cy.w.k.block': ['禁止', 'Blocked'], 'cy.w.k.watch': ['可疑', 'Doubtful'], 'cy.w.k.rude': ['不友善', 'Unkind'],
  'cy.w.added': ['加了 {n} 个', '{n} added'],
  'cy.w.scan': ['查已有内容', 'Check what is out'],
  'cy.w.scan_hint': ['用勾选的词（不勾就用全部禁止词）查最近 90 天已发出的动态和评论，命中的进审核队列', 'Checks posts and comments of the last 90 days against the ticked words (all blocked words if none), and queues what matches'],
  'cy.w.found': ['找到 {n} 条，已进审核队列', '{n} found and queued'],
  'cy.w.hits': ['命中 {n}', '{n} hits'],
  'cy.w.delete_confirm': ['删掉这个词？', 'Remove this word?'],
  'cy.w.none': ['还没有词', 'No words yet'],
  // settings
  'cy.s.ai': ['AI 审核', 'AI review'], 'cy.s.ai_on': ['发出前用模型看一遍文字和图片', 'A model reads words and pictures before they go out'],
  'cy.s.ai_model': ['模型', 'Model'], 'cy.s.sample': ['直接发出的抽检比例 %', 'Of what goes out, looked at afterwards (%)'],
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
})
