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
}
export interface VideoRow {
  id: number; store: string; customer?: string; route: 'local' | 'copy' | 'raw'; state: string; error?: string; detail?: string; secs: number; source: Source; size: number
  rendered: boolean; verdict: string; reason?: string; client?: { x?: number; mbps?: number; around?: boolean } | null
  at: string; sent_at?: string; made_at?: string; ready_at?: string
}
export interface VideoRulesPage { rules: VideoRules; defaults: VideoRules; on: boolean; sent_today: number; latest: VideoRow[] }
export const videoRules = () => get<VideoRulesPage>('/admin/community/video-rules')
export const saveVideoRules = (r: VideoRules) => put<VideoRules>('/admin/community/video-rules', r)

extend({
  'cy.vd': ['视频', 'Videos'],
  'cy.vd.sub': ['动态里的长视频：最长多久、统一成什么样、一天能发多少，和最近的视频走到哪一步。', 'Long videos in posts: how long, what they are made to, how many a day, and how far the latest ones are.'],
  'cy.vd.no_store': ['还没有配置文件存放位置，商家只能发 1 分钟以内的视频，顾客不能发。', 'No file storage is set up: stores can post videos of a minute at most, customers none.'],
  'cy.vd.no_store_go': ['去配置', 'Set it up'],
  'cy.vd.today': ['最近 24 小时传了 {a}，上限 {b}', '{a} sent in the last 24 hours, of {b}'],
  'cy.vd.r': ['规则', 'Rules'],
  'cy.vd.off': ['暂停收新视频', 'Take no new videos'], 'cy.vd.off_h': ['已经发出去的不受影响', 'Those already out stay'],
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
  'cy.vd.e.expired': ['24 小时没传完', 'Not all sent in 24 hours'], 'cy.vd.e.cancelled': ['取消了', 'Cancelled'],
})
