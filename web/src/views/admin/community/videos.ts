// The platform's side of the posts' long videos (docs/PLAZA_VIDEO_DESIGN.md
// §12): the numbers and the latest ones. Texts are [zh, en].
import { get, put } from '../../../api'
import { extend } from '../../../i18n'
import type { Source } from '../../../video/plan'

export interface VideoRules {
  off: boolean; max_mins: number; side: number; fps: number; kbps: number; every_secs: number; store_count: number; store_mins: number
  // customers: a day, who signed up this week a day, and what a person looks at first
  person_count: number; person_mins: number; new_count: number; new_mins: number; held_first: number; held_mins: number
  person_gb: number; platform_gb: number; raw_gb: number
  // a copy at 480p made of each
  small: boolean
  // a post's comments fly over its video (docs/VIDEO_DANMAKU_DESIGN.md §9)
  danmaku: boolean
  // the chats' videos (docs/CHAT_VIDEO_DESIGN.md §13)
  chat: ChatVideoRules
}
// ChatVideoRules: each chat's switch and longest, how long they are kept,
// minutes a day (the platform's support has no limit) and videos an hour
export interface ChatVideoRules {
  off: boolean; kinds: Record<string, { on: boolean; max_mins: number; blur: boolean; look: boolean }>; keep_days: number
  person_mins: number; new_mins: number; store_mins: number; rider_mins: number; hour_count: number
}
export const CHAT_VIDEO_KINDS = ['store', 'support', 'rider', 'fan', 'own', 'member', 'listing', 'application']
// the conversations of two people: a stranger's video may come covered (docs/CHAT_VIDEO_DESIGN.md §11)
export const CHAT_BLUR_KINDS = ['member', 'listing', 'application']
// the groups: the model looks at a member's video first (§11)
export const CHAT_LOOK_KINDS = ['fan', 'own']
export interface VideoRow {
  id: number; store: string; customer?: string; route: 'local' | 'copy' | 'raw'; state: string; error?: string; detail?: string; secs: number; source: Source; size: number
  rendered: boolean; verdict: string; reason?: string; client?: { x?: number; mbps?: number; around?: boolean } | null
  at: string; sent_at?: string; made_at?: string; ready_at?: string
}
export interface VideoRulesPage { rules: VideoRules; defaults: VideoRules; on: boolean; sent_today: number; latest: VideoRow[] }
export const videoRules = () => get<VideoRulesPage>('/admin/community/video-rules')
export const saveVideoRules = (r: VideoRules) => put<VideoRules>('/admin/community/video-rules', r)

// VideoUse is the videos of the last days (GET …/video-use): seconds, bytes, hours.
export interface VideoUse {
  days: number; store: number; customer: number; ready: number; failed: number; cancelled: number; active: number; hours: number; sent_bytes: number
  kept: { videos: number; hours: number; bytes: number; small: number; usd: number }
  wait_half: number; wait_most: number
  routes: { route: string; n: number; ready: number; failed: number; wait_half: number; speed: number }[]
  faults: { error: string; detail: string; n: number }[]
  by_day: { day: string; n: number; hours: number; bytes: number }[]
  heavy: { store?: string; customer?: string; n: number; bytes: number }[]
  looked: { pass: number; doubt: number; unlooked: number; cleared: number }
}
// ChatVideoUse is the chats' videos of the last 24 hours, numbers only (GET …/video-use?use=chat, §13)
export interface ChatVideoUseKind {
  kind: string; n: number; ready: number; failed: number; mins: number; bytes: number; local: number; copy: number; raw: number; wait_half: number
  pass: number; held: number; doubt: number; unlooked: number
}
export interface ChatVideoUse { all: ChatVideoUseKind; kinds: ChatVideoUseKind[]; faults: { error: string; why?: string; n: number }[] }
export const chatVideoUse = () => get<ChatVideoUse>('/admin/community/video-use?use=chat')
export const videoUse = (days: number) => get<VideoUse>(`/admin/community/video-use?days=${days}&tz=${encodeURIComponent(Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC')}`)

extend({
  'cy.vc.k.fan': ['粉丝群（顾客和店员）', 'Store customer groups (customers and staff)'], 'cy.vc.k.own': ['自建群（顾客自己建的群）', 'Groups customers made'],
  'cy.vc.c.look': ['先看画面', 'Look first'],
  'cy.vc.look_h': ['先看画面：群里的人发的视频传完以后，每 {n} 秒取一张画面给 AI 看；没通过的不发出去，只有发的人看得到第几分钟、为什么，能申诉；拿不准的先发出去，同时进审核队列。没开“AI 看内容”时照旧直接发。店员在粉丝群发的不看。',
    'Look first: once a member\'s video is sent, the model sees a frame every {n} seconds; one it will not let out stays with its sender, who sees the minute and why and may appeal; one it is unsure of goes out and into the queue. With the model off they go out as before. The staff\'s in their groups are not looked at.'],
  'cy.vc.u': ['用了多少', 'How much is used'], 'cy.vc.u.sub': ['最近 24 小时', 'Last 24 hours'],
  'cy.vc.u.n': ['条视频', 'videos'], 'cy.vc.u.mins': ['发出去的共 {n} 分钟', '{n} minutes went out'],
  'cy.vc.u.bytes': ['传进服务器', 'Sent to the server'], 'cy.vc.u.ok': ['发出去了', 'Went out'], 'cy.vc.u.ok_s': ['发出去 {a}，没发出去 {b}', '{a} went, {b} did not'],
  'cy.vc.u.wait': ['从按“发送”到对方收到（中间值）', 'From "send" to in the chat (median)'], 'cy.vc.u.secs': ['{n} 秒', '{n} s'],
  'cy.vc.u.local': ['在手机上压的', 'Made on the phone'], 'cy.vc.u.ways': ['原样接上 {c}，传原片 {r}', 'as they were {c}, the file itself {r}'],
  'cy.vc.u.c.kind': ['聊天', 'Chat'], 'cy.vc.u.c.n': ['条数', 'Videos'], 'cy.vc.u.c.ok': ['发出去', 'Went out'], 'cy.vc.u.c.mins': ['分钟', 'Minutes'],
  'cy.vc.u.c.bytes': ['传了多少', 'Sent'], 'cy.vc.u.c.wait': ['中间值', 'Median'],
  'cy.vc.u.look': ['群里先看画面：通过 {pass}，没通过 {held}，拿不准先发出去 {doubt}，没看（AI 没开） {unlooked}', 'Looked at first in groups: let out {pass}, kept back {held}, out and queued {doubt}, not looked at (model off) {unlooked}'],
  'cy.vc.u.faults': ['没发出去的：', 'Did not go: '], 'cy.vc.u.fault': ['{what} {n} 条', '{what} {n}'],
  'cy.vc.u.none': ['最近 24 小时还没有人在聊天里发视频。', 'No videos were sent in chats in the last 24 hours.'],
  'cy.vc.u.private': ['这里只有数字，没有内容：看不到聊天视频的画面，也看不到谁发给谁。要看某一条，只能从被举报的那条进去。', 'Numbers only: neither the pictures of the chats\' videos nor who sent them to whom. A video is seen only through its report.'],
  'cy.vd': ['视频', 'Videos'],
  'cy.vd.sub': ['动态里的长视频：最长多久、统一成什么样、一天能发多少，和最近的视频走到哪一步。', 'Long videos in posts: how long, what they are made to, how many a day, and how far the latest ones are.'],
  'cy.vd.no_store': ['还没有配置文件存放位置，商家只能发 1 分钟以内的视频，顾客不能发。', 'No file storage is set up: stores can post videos of a minute at most, customers none.'],
  'cy.vd.no_store_go': ['去配置', 'Set it up'],
  'cy.vd.today': ['最近 24 小时传了 {a}，上限 {b}', '{a} sent in the last 24 hours, of {b}'],
  'cy.vd.r': ['规则', 'Rules'],
  'cy.vd.off': ['暂停收新视频', 'Take no new videos'], 'cy.vd.off_h': ['已经发出去的不受影响', 'Those already out stay'],
  'cy.vd.danmaku': ['弹幕', 'Comments over the video'], 'cy.vd.danmaku_h': ['看动态的视频时，评论从画面顶上飘过。关掉以后所有人都看不到，评论不受影响', 'While a post\'s video plays, its comments fly over the top of the picture. Off, nobody sees that; the comments stay'],
  'cy.vd.small': ['另外做一份 480p', 'Make a copy at 480p too'], 'cy.vd.small_h': ['给网慢的人看，30 分钟约 180 MB。发出去以后在服务器空闲时做', 'For slow networks, about 180 MB for half an hour. Made after the post is out, when the server is free'],
  'cy.vd.near': ['快到上限了：最近 24 小时传了 {a}，上限 {b}。到了上限，大家就发不了视频，要等前面的过 24 小时。看看下面是谁传得多，或者调高上限。', 'Near the limit: {a} sent in the last 24 hours, of {b}. Past it nobody can post a video until the first ones are 24 hours old. See below who sends most, or raise the limit.'],
  'cy.vu': ['用了多少', 'How much is used'], 'cy.vu.days': ['最近 {n} 天', 'Last {n} days'], 'cy.vu.h': ['{n} 小时', '{n} h'], 'cy.vu.m': ['{n} 分钟', '{n} min'],
  'cy.vu.n': ['发了几条', 'Videos'], 'cy.vu.who': ['商家 {s}，顾客 {c}', '{s} stores\', {c} customers\''],
  'cy.vu.ok': ['成功率', 'Came out'], 'cy.vu.ok_s': ['成了 {a}，没成 {b}，自己取消 {c}', '{a} did, {b} did not, {c} given up'],
  'cy.vu.hours': ['一共多长', 'Length in all'], 'cy.vu.sent': ['上传 {size}', '{size} sent'],
  'cy.vu.wait': ['从选好到能看（中间值）', 'Picked to watchable (median)'], 'cy.vu.wait_s': ['十条里九条在 {t} 以内', 'nine of ten within {t}'],
  'cy.vu.kept': ['现在占的空间', 'Room taken now'], 'cy.vu.kept_s': ['{n} 条，{h}，{m} 条有 480p', '{n} videos, {h}, {m} with 480p'],
  'cy.vu.cost': ['存放费用（估算）', 'Storage cost (estimate)'], 'cy.vu.usd': ['每月 ${n}', '${n} a month'], 'cy.vu.usd0': ['每月不到 $0.01', 'under $0.01 a month'], 'cy.vu.cost_s': ['按 Cloudflare R2 每 GB 每月 $0.0185，看视频不另收流量费', 'At Cloudflare R2\'s $0.0185 a GB a month; watching costs nothing more'],
  'cy.vu.none': ['这段时间没有人发视频', 'No videos in this time'], 'cy.vu.by_day': ['每天几条', 'Videos a day'], 'cy.vu.tip': ['{day}：{n} 条，{h}，传了 {size}', '{day}: {n}, {h}, {size} sent'],
  'cy.vu.ways': ['走了哪条路', 'Which way they went'], 'cy.vu.c.way': ['怎么处理', 'Way'], 'cy.vu.c.n': ['条数', 'Videos'], 'cy.vu.c.ok': ['成功率', 'Came out'], 'cy.vu.c.wait': ['到能看', 'To watchable'], 'cy.vu.c.speed': ['处理速度', 'Speed'],
  'cy.vu.looked': ['画面检查：AI 通过 {a}，拿不准或违规 {b}，AI 没看 {c}；人工放行 {d}', 'Frames: AI fine {a}, unsure or against the rules {b}, AI did not look {c}; let out by a person {d}'],
  'cy.vu.faults': ['没成的原因', 'What stopped them'], 'cy.vu.no_faults': ['没有失败的', 'None failed'],
  'cy.vu.heavy': ['谁传得最多', 'Who sent most'], 'cy.vu.items': ['{n} 条', '{n}'],
  'cy.vd.max_mins': ['最长（分钟）', 'Longest (minutes)'],
  'cy.vd.side': ['清晰度（短边）', 'Size (short side)'],
  'cy.vd.fps': ['每秒最多几帧', 'Frames a second, at most'],
  'cy.vd.kbps': ['码率（kbps）', 'Bit rate (kbps)'], 'cy.vd.kbps_h': ['30 分钟约 {size}', 'Half an hour is about {size}'],
  'cy.vd.every_secs': ['隔几秒抽一张画面给 AI 看', 'A frame for the AI check every (seconds)'],
  'cy.vd.store_count': ['每家店每天几条', 'Videos a store may post a day'],
  'cy.vd.store_mins': ['每家店每天一共几分钟', 'Minutes a store may post a day, in all'],
  'cy.vd.person_count': ['每个顾客每天几条', 'Videos a customer may post a day'],
  'cy.vd.person_mins': ['每个顾客每天一共几分钟', 'Minutes a customer may post a day, in all'],
  'cy.vd.new_count': ['新顾客每天几条', 'Videos a new customer may post a day'],
  'cy.vd.new_mins': ['新顾客每天一共几分钟', 'Minutes a new customer may post a day, in all'],
  'cy.vd.held_first': ['每个顾客前几条先给平台看', 'A customer\'s first videos the platform looks at'],
  'cy.vd.held_mins': ['顾客的视频超过几分钟先给平台看（0 是不看长短）', 'The platform looks at customers\' videos longer than (minutes; 0: whatever their length)'],
  'cy.vd.g.all': ['格式和总量', 'Format and totals'], 'cy.vd.g.store': ['商家', 'Stores'], 'cy.vd.g.person': ['顾客', 'Customers'],
  'cy.vd.person_gb': ['每人每天最多传（GB）', 'Sent by one person a day, at most (GB)'],
  'cy.vd.platform_gb': ['全平台每天最多传（GB）', 'Sent by everybody a day, at most (GB)'],
  'cy.vd.raw_gb': ['直接传原片最大（GB）', 'Largest file sent as it is (GB)'],
  'cy.vd.note': ['改了只管以后发的。', 'Changes are for videos sent from now on.'],
  'cy.vd.save': ['保存', 'Save'], 'cy.vd.saved': ['已保存', 'Saved'], 'cy.vd.reset': ['恢复默认', 'Back to the defaults'],
  'cy.vd.latest': ['最近 50 条', 'The latest 50'], 'cy.vd.none': ['还没有人发过', 'None yet'],
  'cy.vd.c.when': ['时间', 'When'], 'cy.vd.c.store': ['谁发的', 'From'], 'cy.vd.customer': ['顾客', 'customer'], 'cy.vd.c.file': ['原片', 'The file'], 'cy.vd.c.way': ['怎么处理的', 'How it was made'],
  'cy.vd.c.out': ['发出去', 'Goes out as'], 'cy.vd.c.took': ['各用多久', 'Time taken'], 'cy.vd.c.state': ['状态', 'State'],
  'cy.vd.w.local': ['手机/电脑上处理', 'On the device'], 'cy.vd.w.copy': ['本来就合格', 'To the standard already'], 'cy.vd.w.raw': ['传原片', 'The file was sent'],
  'cy.vd.w.rendered': ['服务器重新转过', 'converted by the server'], 'cy.vd.w.around': ['经服务器中转', 'through our server'], 'cy.vd.w.x': ['{x} 倍速', '{x}× speed'],
  'cy.vd.k.sent': ['传 {t}', 'sent in {t}'], 'cy.vd.k.made': ['接/转 {t}', 'made in {t}'], 'cy.vd.k.looked': ['检查 {t}', 'checked in {t}'],
  'cy.vd.s.uploading': ['正在传', 'Being sent'], 'cy.vd.s.joining': ['在接起来', 'Being joined'], 'cy.vd.s.rendering': ['在转码', 'Being converted'],
  'cy.vd.s.checking': ['在检查画面', 'Being checked'], 'cy.vd.s.ready': ['好了', 'Ready'], 'cy.vd.s.failed': ['失败', 'Failed'],
  'cy.vd.v.pass': ['AI 通过', 'AI: fine'], 'cy.vd.v.off': ['AI 没开', 'AI check off'], 'cy.vd.v.suspect': ['AI 拿不准', 'AI: not sure'], 'cy.vd.v.violation': ['AI 觉得违规', 'AI: against the rules'], 'cy.vd.v.error': ['AI 没看成', 'AI could not look'],
  'cy.vd.e.bad': ['读不出来', 'Not readable'], 'cy.vd.e.short': ['太短', 'Too short'], 'cy.vd.e.long': ['太长', 'Too long'], 'cy.vd.e.server': ['服务器出错', 'Trouble on the server'],
  'cy.vd.e.expired': ['24 小时没传完', 'Not all sent in 24 hours'], 'cy.vd.e.cancelled': ['取消了', 'Cancelled'], 'cy.vd.e.refused': ['会话不收了', 'The chat took it no more'],
  'cy.vd.s.sending': ['在发进聊天', 'Going into the chat'],
  // the chats' (docs/CHAT_VIDEO_DESIGN.md §13)
  'cy.vd.t.post': ['动态', 'Posts'], 'cy.vd.t.chat': ['聊天', 'Chats'],
  'cy.vc.sub': ['聊天里的视频：每种聊天开不开、最长多久、保留几天、每天能发多少。视频加密存，平台在这里看不到画面，也看不到谁发给谁。', 'Videos in chats: whether each chat takes them, how long, how many days they are kept, how much a day. They are kept sealed: the platform sees neither the pictures nor who sent them to whom here.'],
  'cy.vc.no_store': ['还没有配置文件存放位置，所有聊天最多只能发 1 分钟的视频，存在数据库里。', 'No file storage is set up: every chat takes videos of a minute at most, kept in the database.'],
  'cy.vc.off': ['所有聊天暂停收新视频', 'No chat takes new videos'], 'cy.vc.off_h': ['已经发出去的照常能看', 'Those already sent can still be watched'],
  'cy.vc.kinds': ['每种聊天', 'Each chat'], 'cy.vc.c.kind': ['聊天', 'Chat'], 'cy.vc.c.on': ['能发视频', 'Takes videos'], 'cy.vc.c.mins': ['最长（分钟）', 'Longest (minutes)'],
  'cy.vc.k.store': ['店铺聊天（顾客和店员）', 'Store chats (customers and staff)'], 'cy.vc.k.support': ['平台客服（顾客、商家和平台）', 'Platform support (customers, stores and the platform)'], 'cy.vc.k.rider': ['骑手会话（顾客和骑手）', 'Rider chats (customers and riders)'],
  'cy.vc.k.member': ['群友私聊（顾客和顾客）', 'Private chats of group mates'], 'cy.vc.k.listing': ['二手闲置（买家和卖家）', 'Second-hand (buyers and sellers)'],
  'cy.vc.k.application': ['求职招聘（求职的人和招人的）', 'Jobs (applicants and those who hire)'],
  'cy.vc.c.blur': ['陌生人先模糊', 'Cover a stranger\'s'],
  'cy.vc.blur_h': ['陌生人先模糊：对方还没回过你，你发的视频在对方那里先挡住，点了才显示。平台不看一对一聊天的内容，被举报的那条才看。', 'Cover a stranger\'s: until someone has written back, the videos sent to them come covered and show when tapped. The platform does not look into one-to-one chats, only at what is reported.'],
  'cy.vc.day': ['每天能发多少', 'How much a day'],
  'cy.vc.person_mins': ['每个顾客每天一共几分钟', 'Minutes a customer may send a day, in all'], 'cy.vc.new_mins': ['注册 7 天内的顾客每天几分钟', 'Minutes a day for customers of the last 7 days'],
  'cy.vc.store_mins': ['每家店每天一共几分钟（全店店员加起来）', 'Minutes a store may send a day (all its staff together)'], 'cy.vc.rider_mins': ['每个骑手每天一共几分钟', 'Minutes a rider may send a day, in all'],
  'cy.vc.hour_count': ['一个聊天里每边每小时几条', 'Videos an hour from each side of a chat'], 'cy.vc.keep_days': ['保留几天', 'Kept for (days)'],
  'cy.vc.keep_h': ['到期后聊天里显示“视频已过期”。被举报的按举报另算。', 'Then the chat says the video expired. Reported ones are kept as reports say.'],
  'cy.vc.support_h': ['平台客服自己发不限。', 'The platform\'s support has no limit.'],
})
