// 平台运营接口 in the back office (docs/OPS_API_DESIGN.md §5, §6, mockups 02,
// 03): the keys the platform's own scripts call /ops/v1 with, its accounts,
// what was done as them and the limits. The menu names are here (the menu
// shows them before a page is opened); the pages' words too, admin pages
// being in Chinese and English only.
import { get } from '../../api'
import { extend, t } from '../../i18n'

export interface OpsKey {
  id: number; name: string; mode: string; hint: string; webhook_url?: string; webhook_hint?: string; ends_by: string; old_hint?: string; old_until?: string | null; perms: string[]
  account_ids: number[]; plaza_ids: number[]; allowed_ips: string[]; expires_at: string; note: string; created_by: string; created_at: string
  revoked_at?: string | null; revoke_reason?: string; paused_at?: string | null; pause_reason?: string; last_used_at: string | null; last_used_ip: string
  state: 'active' | 'paused' | 'revoked' | 'expired'; expires_soon?: boolean; unused?: boolean
}
export interface OpsAccount {
  id: number; handle: string; name: string; old_name?: string; named_at?: string | null; intro: string; plaza_id: number; plaza_name: string
  lang: string; topic: string; note: string; owner_id: number; owner: string; label: 'everywhere' | 'profile'; label_text: string
  state: 'active' | 'paused' | 'closed'; pause_reason?: string; followers: number; following: number; created_at: string; key_id?: number
  avatar?: boolean; watched?: boolean
}
// allOpsAccounts reads every account, the paused and the closed too, for what
// one is picked from: the list comes a hundred at a time (review bea0966 F29-4, F29-12)
export async function allOpsAccounts(): Promise<OpsAccount[]> {
  const out: OpsAccount[] = []
  for (;;) {
    const r = await get<{ accounts: OpsAccount[]; more: boolean }>('/admin/ops/accounts?state=all&offset=' + out.length)
    out.push(...r.accounts)
    if (!r.more || !r.accounts.length) return out
  }
}
// an account closed has no name any more: its number says which it was
export const opsAccountName = (id: number, name?: string) => name || t('ad.ops.l.closed', { id })
export interface OpsRules {
  max: number; city_max: number; comment_day: number; comment_city_day: number; comment_gap: number; comment_post: number
  follow_day: number; follow_max: number; read: number; write: number; running: number; daily: number
  post_day: number; city_post_day: number; cap_from: number; cap_share: number; cap_info: number
  check_first: number; check_share: number; check_day: number; video_day: number; video_mins: number; render_mins: number
  chat_day: number; chat_key_day: number; chat_all_day: number; chat_first: number
  // the directory (YY70) and the news (YY77), the fourth batch's
  yp_day: number; yp_trial: number; yp_trial_days: number; yp_trial_flags: number; news_lead_day: number; news_draft_day: number; off: boolean
}
// what the second batch's tabs read (docs/OPS_API_DESIGN.md §8, §13, §14, YY24, YY92)
export interface OpsWatchRow {
  account_id: number; name: string; plaza_id: number; reporters: number; blocks: number; views: number; block_rate: number
  posts: number; comments: number; watched: boolean
}
export interface OpsCityOverview {
  plaza_id: number; name: string; accounts: number; today: number; cap: number; real_avg: number; info_only: boolean
  real_7: number; ops_7: number; share: number; replies_7: number; followers: number
  reporters_7: number; blocks_7: number; viewers_7: number; watched: number; checked_30: number; removed_30: number
}
export interface OpsOverview { cities: OpsCityOverview[]; days: { day: string; real: number; ops: number }[] }
export interface OpsJob {
  id: number; kind: string; status: 'queued' | 'running' | 'done' | 'cancelled'; validate_only: boolean; spread?: { from: string; to: string } | null
  total: number; done: number; counts: Record<string, number>; note?: string; key_id: number; created_at: string; started_at?: string | null; finished_at?: string | null
}
// post_id: a post's; entry_id and code: the directory's entry (kind directory); lead_id and code (new, joined): the news's lead (kind news_leads)
export interface OpsJobItem {
  seq: number; ref?: string; status: string; post_id?: number; entry_id?: number; lead_id?: number; code?: string; publish_at?: string | null
  error?: Record<string, unknown>; at?: string | null
}
export interface OpsSrcLine { name: string; kind: string; date?: string; url?: string; by?: string; ai?: boolean }
export interface OpsPostRow {
  id: number; account_id: number; account: string; key_id: number; key: string; plaza_id: number; plaza: string; body: string; status: string
  src: OpsSrcLine; kind: string; check?: string; ref?: string; day: string; publish_at: string; created_at: string; likes: number; comments: number
  case_id?: number
}
// 冷启动 › 黄页 (YY61–YY70): what the keys put in, its state as the directory has it
export interface OpsYpRow {
  id: number; code: string; name: string; category: string; plaza_id: number; state: string; verified: boolean; ref?: string; job_id?: number
  flags: number; source: OpsSrcLine; created_at: string; case_id?: number
}
// 冷启动 › 新闻 (YY71–YY77): the news the keys wrote; taken: an editor saved it since, it is theirs
export interface OpsNewsRow {
  id: number; kind: string; status: string; title: string; editor: string; editor_name: string; rev: number; taken: boolean; missing: string[]; ai: boolean
  pending: boolean; pending_ops?: boolean; pending_review?: boolean; link?: string; lead_id?: number; ref?: string; created_at: string; updated_at: string
  published_at?: string | null; key_id?: number; key?: string
}
export interface OpsSource {
  id: number; name: string; url: string; kind: string; uses: string; domains: string[]; credit: string; license_note?: string
  expires_on: string | null; off: boolean; created_at: string; updated_at: string; off_at?: string | null; posts: number; ended?: boolean
}
export interface OpsTakedown {
  id: number; kind: 'post' | 'comment' | 'account'; target_id: number; account_id: number; account: string; reason: 'mine' | 'work'
  body: string; email: string; case_id: number; status: 'open' | 'rejected' | 'removed'; result: string; overdue: boolean
  handled_at: string | null; created_at: string
}
// the third batch's 私聊 tab (docs/OPS_API_DESIGN.md YY55, YY57)
export interface OpsChatItem {
  id: number; account_id: number; account: string; person: { handle: string; name: string }; first_by: 'ops' | 'person'
  human: boolean; human_why?: '' | 'asked' | 'script' | 'admin'; last_text: string; last_by: 'person' | 'account' | ''; last_at: string
  unread: number; answered: boolean; blocked: boolean; created_at: string; human_at?: string
}
export interface OpsChatMessage {
  id: number; sender: 'customer' | 'other' | 'system'; mine: boolean; kind: string; body: string; data: Record<string, any>; at: string; recalled?: boolean; removed?: boolean; by?: string
}
export interface OpsCallback { id: number; type: string; status: string; attempts: number; last_code: number; last_error: string; created_at: string; done_at: string | null }
export const JOB_ITEM_STATUSES = ['ok', 'checking', 'scheduled', 'rolled', 'duplicate', 'refused', 'valid', 'cancelled', 'queued'] as const
export const SOURCE_KINDS = ['own', 'licensed', 'gov', 'open', 'ugc'] as const
export const SOURCE_USES = ['link', 'summary', 'full', 'pull'] as const

export interface OpsAction {
  id: number; at: string; key_id?: number; key_name?: string; admin_name?: string; account_id?: number; account?: string; action: string
  object_kind: string; object_id: number; ref?: string; plaza_id?: number; detail: Record<string, unknown>
}
// the limits, in the order the settings show them, with the range each may take
export const opsRuleRows: { k: Exclude<keyof OpsRules, 'off'>; min: number; max: number }[] = [
  { k: 'max', min: 0, max: 1000 }, { k: 'city_max', min: 0, max: 100 },
  { k: 'comment_day', min: 0, max: 200 }, { k: 'comment_city_day', min: 0, max: 2000 }, { k: 'comment_gap', min: 0, max: 3600 }, { k: 'comment_post', min: 0, max: 10 },
  { k: 'follow_day', min: 0, max: 200 }, { k: 'follow_max', min: 0, max: 5000 },
  { k: 'read', min: 1, max: 100 }, { k: 'write', min: 1, max: 50 }, { k: 'running', min: 1, max: 20 }, { k: 'daily', min: 100, max: 1000000 },
  { k: 'post_day', min: 0, max: 50 }, { k: 'city_post_day', min: 0, max: 500 }, { k: 'cap_from', min: 1, max: 10000 }, { k: 'cap_share', min: 0, max: 100 },
  { k: 'cap_info', min: 1, max: 10000 }, { k: 'check_first', min: 0, max: 100 }, { k: 'check_share', min: 0, max: 100 }, { k: 'check_day', min: 0, max: 50 },
  { k: 'video_day', min: 0, max: 20 }, { k: 'video_mins', min: 0, max: 6000 }, { k: 'render_mins', min: 0, max: 1440 },
  { k: 'chat_day', min: 0, max: 500 }, { k: 'chat_key_day', min: 0, max: 5000 }, { k: 'chat_all_day', min: 0, max: 20000 }, { k: 'chat_first', min: 1, max: 5 },
  { k: 'yp_day', min: 0, max: 20000 }, { k: 'yp_trial', min: 0, max: 2000 }, { k: 'yp_trial_days', min: 0, max: 60 }, { k: 'yp_trial_flags', min: 1, max: 100 },
  { k: 'news_lead_day', min: 0, max: 20000 }, { k: 'news_draft_day', min: 0, max: 2000 },
]

extend({
  'ad.ops.keys_nav': ['运营密钥', 'Ops keys'],
  'ad.ops.cold_nav': ['冷启动', 'Cold start'],
  // ---- 运营密钥 ----
  'ad.ops.keys_sub': ['平台自己的程序调 /ops/v1 用 · 有效 {n} 把（最多 {max} 把）· 只有平台管理员能建', 'For the platform’s own scripts calling /ops/v1 · {n} working (at most {max}) · only platform administrators make them'],
  'ad.ops.new': ['新建运营密钥', 'New ops key'],
  'ad.ops.k.name': ['名称', 'Name'], 'ad.ops.k.perms': ['权限', 'Permissions'], 'ad.ops.k.scope': ['能用的运营号', 'Accounts it may use'],
  'ad.ops.k.ips': ['IP 白名单', 'Allowed IPs'], 'ad.ops.k.expires': ['到期', 'Expires'], 'ad.ops.k.last': ['最后一次', 'Last used'], 'ad.ops.k.state': ['状态', 'State'],
  'ad.ops.k.all': ['全部', 'All'], 'ad.ops.k.n_accounts': ['{n} 个运营号', '{n} accounts'], 'ad.ops.k.n_cities': ['{names} 的', 'Those of {names}'],
  'ad.ops.k.days_left': ['还有 {n} 天', '{n} days left'], 'ad.ops.k.unused': ['30 天没用过', 'Unused for 30 days'], 'ad.ops.k.never': ['没用过', 'Never'],
  'ad.ops.k.none': ['还没有运营密钥。', 'No ops keys yet.'],
  'ad.ops.st.active': ['正常', 'Working'], 'ad.ops.st.paused': ['暂停', 'Paused'], 'ad.ops.st.revoked': ['已作废', 'Revoked'], 'ad.ops.st.expired': ['已过期', 'Expired'],
  'ad.ops.st.soon': ['快到期', 'Ends soon'],
  'ad.ops.p.accounts': ['建和管运营号', 'Make and manage accounts'], 'ad.ops.p.feed': ['看动态和评论', 'Read posts and comments'],
  'ad.ops.p.comment': ['以运营号评论和关注', 'Comment and follow as an account'], 'ad.ops.p.post': ['以运营号发动态和视频、批量任务', 'Post and send videos as an account, batch jobs'],
  'ad.ops.p.chat': ['运营号私聊顾客和商家', 'Message customers and stores as an account'], 'ad.ops.p.support': ['以平台客服回复', 'Answer support chats as the platform'],
  'ad.ops.p.directory': ['导入黄页条目', 'Put entries in the directory'], 'ad.ops.p.news': ['新闻线索、草稿和修改稿，以运营号评论新闻', 'News leads, drafts and changes; comment on news as an account'],
  'ad.ops.p.fx': ['汇率推送和改错', 'Push and correct exchange rates'],
  'ad.ops.f.perms_hint': ['至少一项', 'At least one'],
  'ad.ops.f.scope_all': ['全部', 'All'], 'ad.ops.f.scope_some': ['选几个', 'Some accounts'], 'ad.ops.f.scope_city': ['某几个城市的', 'Those of some cities'],
  'ad.ops.f.none_some': ['还没勾运营号：至少勾一个，要全部能用就选“全部”。', 'No account is ticked: tick one at least, or pick All.'],
  'ad.ops.f.none_city': ['还没勾城市：至少勾一个，要全部能用就选“全部”。', 'No city is ticked: tick one at least, or pick All.'],
  'ad.ops.f.scope_city_hint': ['用这把密钥建的运营号也只能在这几个城市', 'Accounts this key makes may only be in these cities too'],
  'ad.ops.f.no_accounts': ['还没有运营号；先用“全部”或“某几个城市的”建好密钥，再用接口建运营号。', 'No accounts yet; make the key with “All” or “Those of some cities”, then make accounts through the API.'],
  'ad.ops.f.ips_hint': ['必填，至少一个地址或网段，一行一个（YY4）', 'Required: at least one address or range, one a line (YY4)'],
  'ad.ops.f.days': ['{n} 天', '{n} days'], 'ad.ops.f.days_max': ['90 天（最长）', '90 days (longest)'],
  'ad.ops.f.note': ['备注', 'Note'],
  'ad.ops.f.password': ['再输一次你的密码', 'Your password again'],
  'ad.ops.f.password_hint': ['建、改、换、恢复、作废运营密钥，改它的 Webhook，都要你开着两步验证并再输一次密码（YY2）。', 'Making, changing, renewing, resuming or revoking an ops key, or changing its webhook, needs two-step sign-in on and your password again (YY2).'],
  'ad.ops.f.ends_by': ['最晚到 {d}，要更久先换新密钥', '{d} at the latest; renew the key for longer'],
  'ad.ops.w.password': ['改地址、换签名密钥前，先在上面输一次密码。', 'Type your password above before changing the address or the secret.'],
  'ad.ops.create': ['建好', 'Create'], 'ad.ops.save': ['保存', 'Save'], 'ad.ops.cancel': ['取消', 'Cancel'],
  'ad.ops.shown': ['建好了 · 只显示这一次', 'Made · shown this once'],
  'ad.ops.shown_renew': ['换好了 · 新密钥只显示这一次', 'Renewed · the new key is shown this once'],
  'ad.ops.shown_len': ['共 {n} 位', '{n} characters'],
  'ad.ops.shown_hint': ['库里只存哈希，丢了只能作废重建；“换一把新的”时新旧两把并存 24 小时。', 'Only its hash is kept: a lost key can only be revoked and made again. On renewal the old and new keys both work for 24 hours.'],
  'ad.ops.copy': ['复制', 'Copy'], 'ad.ops.done': ['我存好了', 'I have saved it'],
  'ad.ops.settings': ['{name} 的设置', 'Settings of {name}'],
  'ad.ops.renew': ['换一把新的', 'Renew'], 'ad.ops.old_until': ['旧的到 {at} 失效', 'The old one stops at {at}'],
  'ad.ops.pause': ['暂停', 'Pause'], 'ad.ops.resume': ['恢复', 'Resume'], 'ad.ops.revoke': ['作废', 'Revoke'],
  'ad.ops.reason_ph': ['原因（暂停和作废要写）', 'Why (needed to pause or revoke)'],
  'ad.ops.revoke_q': ['作废“{name}”？用它的程序马上就不能再调了，不能撤销。', 'Revoke “{name}”? Scripts using it stop at once. This cannot be undone.'],
  'ad.ops.renew_q': ['换一把新的？旧的 24 小时后失效。', 'Renew it? The old key stops in 24 hours.'],
  'ad.ops.renew2_q': ['这把密钥 24 小时内换过。再换一把：最早那把照旧用到 {at}，刚才换的那把（{hint}）马上失效。', 'This key was renewed within the last 24 hours. Renew it again: the first one works until {at} as before, and the one just made ({hint}) stops at once.'],
  'ad.ops.w.renew_q': ['换签名密钥？旧的马上失效：程序装上新的之前，收到的每个通知签名都对不上。', 'Replace the signing secret? The old one stops at once: until your script has the new one, no notice it gets will match its signature.'],
  'ad.ops.w.clear_q': ['不再往这个地址发？还在等着重试的通知也不发了。', 'Stop sending to this address? Notices still waiting to be tried again are not sent either.'],
  'ad.ops.why_paused': ['{at} 暂停：{why}', 'Paused {at}: {why}'], 'ad.ops.why_revoked': ['{at} 作废：{why}', 'Revoked {at}: {why}'],
  'ad.ops.made_by': ['{who} 建于 {at}', 'Made by {who} on {at}'],
  'ad.ops.last_at': ['最后一次 {at} · {ip}', 'Last used {at} from {ip}'],
  'ad.ops.foot': ['调用记录在“开放平台 → 调用监控”里，调用方类型选“运营密钥”；每件做成的事（评论了哪条、关注了谁、用的哪个运营号）在“社区管理 → 冷启动 → 记录”里查，留 2 年（YY7）。限额在“冷启动 → 设置”里改。', 'Calls are in Open platform → Calls (caller: ops key). Each thing done (which comment, whom it followed, as which account) is in Community → Cold start → Log, kept 2 years (YY7). Limits are under Cold start → Settings.'],
  // ---- 冷启动 ----
  'ad.ops.cold_sub': ['平台运营号和它们做的事 · 运营号 {n} 个（全平台最多 {max}，每城最多 {city}）', 'The platform’s accounts and what they did · {n} accounts (at most {max}, {city} a city)'],
  'ad.ops.tab.accounts': ['运营号', 'Accounts'], 'ad.ops.tab.log': ['记录', 'Log'], 'ad.ops.tab.rules': ['设置', 'Settings'],
  'ad.ops.tab.overview': ['总览', 'Overview'], 'ad.ops.tab.jobs': ['批量任务', 'Batch jobs'], 'ad.ops.tab.posts': ['运营内容', 'Posts'],
  'ad.ops.tab.sources': ['来源', 'Sources'], 'ad.ops.tab.takedowns': ['删除请求', 'Takedowns'], 'ad.ops.tab.chats': ['私聊', 'Messages'],
  'ad.ops.tab.directory': ['黄页', 'Directory'], 'ad.ops.tab.news': ['新闻', 'News'],
  // ---- 私聊 (YY55, YY57) ----
  'ad.ops.m.hint': ['运营号和顾客的私聊。程序通过接口回；顾客说了“转人工”或者程序交出来的，在这里由平台的人回。你回了以后程序只能看不能写，点“交回给程序”再交回去。', 'The accounts’ conversations with customers. The scripts answer through the API; one the customer asked a person for, or the script handed over, is answered here. Once you answer the script only reads it; “Back to the script” hands it back.'],
  'ad.ops.m.h.yes': ['要人工回的', 'For a person'], 'ad.ops.m.h.no': ['程序在回的', 'With the script'], 'ad.ops.m.h.all': ['全部', 'All'],
  'ad.ops.m.unread': ['只看有未读的', 'Unread only'],
  'ad.ops.m.person': ['顾客', 'Customer'], 'ad.ops.m.last': ['最后一条', 'Last message'], 'ad.ops.m.state': ['状态', 'State'],
  'ad.ops.m.by_ops': ['运营号先找的', 'The account wrote first'], 'ad.ops.m.by_person': ['顾客先找的', 'The customer wrote first'],
  'ad.ops.m.script': ['程序在回', 'Script'], 'ad.ops.m.blocked': ['已拉黑', 'Blocked'],
  'ad.ops.m.why.asked': ['顾客要求转人工', 'Asked for a person'], 'ad.ops.m.why.script': ['程序交给了人工', 'Handed over by the script'],
  'ad.ops.m.why.admin': ['后台在回', 'Answered here'],
  'ad.ops.m.none': ['没有会话。', 'No conversations.'], 'ad.ops.m.recalled': ['[撤回了一条消息]', '[A message was taken back]'], 'ad.ops.m.photo': ['图片', 'Photo'], 'ad.ops.m.video': ['视频', 'Video'],
  'ad.ops.m.removed': ['[平台拿掉了这条消息]', '[The platform took this message down]'],
  'ad.ops.m.ev.ops_ai': ['（顾客看到：我是河马的 AI 助手，回答不对可以随时说“转人工”）', '(The customer sees: I am Hippo’s AI assistant, ask for a person any time)'],
  'ad.ops.m.ev.ops_human': ['（顾客看到：已经转给平台的工作人员）', '(The customer sees: passed on to someone from the platform)'],
  'ad.ops.m.reply_ph': ['以这个运营号回复', 'Answer as this account'],
  'ad.ops.m.take_ph': ['以这个运营号回复（发出后由人工接管，程序只能看）', 'Answer as this account (then it is yours: the script only reads it)'],
  'ad.ops.m.take_q': ['这个会话现在由程序在回。你回复以后由人工接管，程序只能看不能写，确定吗？', 'The script answers this one now. Once you answer it is yours and the script only reads it. Go on?'],
  'ad.ops.m.send': ['发送', 'Send'], 'ad.ops.m.handback': ['交回给程序', 'Back to the script'],
  // the accounts' week (YY24)
  'ad.ops.a.week': ['7 天 动态 / 评论', '7 days: posts / comments'], 'ad.ops.a.watch': ['7 天 举报 / 拉黑', '7 days: reported / blocked'],
  'ad.ops.a.watch_tip': ['{r} 个人举报 · {b} 人拉黑 · 看过的 {v} 人（每千人 {rate}）', '{r} people reported · {b} blocked · {v} saw it ({rate} a thousand)'],
  'ad.ops.a.watched': ['自动暂停', 'Paused by the watch'],
  'ad.ops.a.watched_hint': ['举报或拉黑太多被自动暂停（7 天内 3 个人举报，或看过的人里超过 2% 拉黑）。看过内容后在这里恢复；密钥不能自己恢复，恢复后重新数（YY24）。', 'Paused by itself for reports or blocks (3 people in 7 days, or more than 2% of those who saw it). Resume it here once you have looked; a key cannot, and the count starts again (YY24).'],
  // 总览 (YY98)
  'ad.ops.ov.hint': ['按城市看真实动态和运营动态。真实动态多起来以后城市上限自动降，到每天 100 条只发信息类（YY99）；运营号的互动不算进热度、粉丝数和报表（YY16）。', 'Real posts beside the accounts’, city by city. As the real ones grow the cap falls by itself, and from 100 a day the accounts post information only (YY99); their doings count in no heat, follower number or report (YY16).'],
  'ad.ops.ov.city': ['城市', 'City'], 'ad.ops.ov.accounts': ['运营号', 'Accounts'], 'ad.ops.ov.today': ['今天 / 上限', 'Today / cap'],
  'ad.ops.ov.info_only': ['只发信息类', 'Information only'],
  'ad.ops.ov.week': ['7 天 真实 / 运营', '7 days: real / accounts'], 'ad.ops.ov.share': ['运营占比', 'Accounts’ share'],
  'ad.ops.ov.replies': ['真实回复', 'Real replies'], 'ad.ops.ov.fans': ['粉丝', 'Followers'],
  'ad.ops.ov.watch': ['举报 / 拉黑', 'Reported / blocked'], 'ad.ops.ov.watched_n': ['{n} 个自动暂停', '{n} paused by the watch'],
  'ad.ops.ov.checks': ['30 天抽查 删 / 看', '30 days of checks: removed / seen'],
  'ad.ops.ov.real_avg': ['真实动态 7 天日均 {n}', '{n} real posts a day over 7 days'],
  'ad.ops.ov.none': ['还没有哪个城市有运营号。', 'No city has an account yet.'],
  'ad.ops.ov.days': ['最近 8 周每天的动态', 'Posts a day, last 8 weeks'], 'ad.ops.ov.all': ['全部城市', 'Every city'],
  'ad.ops.ov.real': ['真实动态', 'Real posts'], 'ad.ops.ov.ops': ['运营动态', 'Accounts’ posts'],
  'ad.ops.ov.day_tip': ['{day}：真实 {r} · 运营 {o}', '{day}: real {r} · accounts {o}'],
  'ad.ops.ov.share_high': ['运营占比超过一半：考虑少发，多做“不靠假账号”的那些办法（第 15 节）。', 'More than half are the accounts’: think of posting less and of the ways that need no accounts (§15).'],
  // 批量任务 (YY34, YY40)
  'ad.ops.j.id': ['任务', 'Job'], 'ad.ops.j.key': ['密钥', 'Key'], 'ad.ops.j.progress': ['进度', 'Progress'], 'ad.ops.j.counts': ['结果', 'Results'],
  'ad.ops.j.made': ['提交', 'Sent'], 'ad.ops.j.status': ['状态', 'State'], 'ad.ops.j.validate': ['只检查', 'Check only'],
  'ad.ops.j.spread': ['排开：{from} — {to}', 'Spread: {from} — {to}'],
  'ad.ops.j.none': ['还没有批量任务。用有 post 权限的运营密钥调 POST /ops/v1/jobs 提交。', 'No batch jobs yet. Send one with POST /ops/v1/jobs and a key that has “post”.'],
  'ad.ops.j.st.queued': ['排队', 'Queued'], 'ad.ops.j.st.running': ['在做', 'Running'], 'ad.ops.j.st.done': ['做完', 'Done'], 'ad.ops.j.st.cancelled': ['已停', 'Stopped'],
  'ad.ops.j.cancel': ['停掉这个任务', 'Stop this job'],
  'ad.ops.j.cancel_q': ['停掉任务 #{id}？还没发的不发了，已经发的留着。', 'Stop job #{id}? What is not written is not; what is stays.'],
  'ad.ops.j.items': ['逐条结果', 'Item by item'], 'ad.ops.j.all': ['全部', 'All'], 'ad.ops.j.seq': ['第几条', 'Item'],
  'ad.ops.j.ref': ['ref', 'ref'], 'ad.ops.j.post': ['动态', 'Post'], 'ad.ops.j.why': ['原因', 'Why'],
  'ad.ops.j.more': ['再看后面的', 'More'],
  'ad.ops.ji.ok': ['发了', 'Posted'], 'ad.ops.ji.checking': ['待审', 'Being checked'], 'ad.ops.ji.scheduled': ['定时', 'Scheduled'],
  'ad.ops.ji.rolled': ['顺延', 'Moved to a later day'], 'ad.ops.ji.duplicate': ['重复', 'Duplicate'], 'ad.ops.ji.refused': ['被拦', 'Refused'],
  'ad.ops.ji.valid': ['检查通过', 'Valid'], 'ad.ops.ji.cancelled': ['没发', 'Not posted'], 'ad.ops.ji.queued': ['还没做', 'Not yet'],
  // 运营内容 (YY36, YY41)
  'ad.ops.c.account_all': ['全部运营号', 'Every account'], 'ad.ops.c.status_all': ['全部状态', 'Every state'],
  'ad.ops.c.src_all': ['全部来源', 'Every source'],   'ad.ops.c.src': ['来源', 'Source'], 'ad.ops.c.body': ['内容', 'Words'], 'ad.ops.c.when': ['发布', 'Out'],
  'ad.ops.c.numbers': ['赞 / 评论', 'Likes / comments'], 'ad.ops.c.checked': ['先审：{why}', 'Checked first: {why}'],
  'ad.ops.c.ai': ['AI 辅助', 'AI helped'], 'ad.ops.c.none': ['还没有运营动态。', 'No posts of the accounts yet.'],
  'ad.ops.c.queue': ['抽查队列', 'The checks waiting'], 'ad.ops.c.queue_hint': ['先审和抽查的在社区审核里（来源“运营内容抽查”），审核的人照平常一样决定。', 'Those checked first wait in the community’s queue (source “Platform account check”) and are decided as any other.'],
  'ad.ops.c.st.published': ['已发', 'Out'], 'ad.ops.c.st.pending': ['待审', 'Waiting'], 'ad.ops.c.st.checking': ['检查中', 'Being checked'],
  'ad.ops.c.st.scheduled': ['定时', 'Scheduled'], 'ad.ops.c.st.folded': ['已折叠', 'Folded'], 'ad.ops.c.st.removed': ['已删除', 'Taken down'],
  'ad.ops.c.st.deleted': ['已撤回', 'Deleted'],
  'ad.ops.c.st.preparing': ['视频处理中', 'Video being made'],
  'ad.ops.c.see': ['看动态', 'See it'], 'ad.ops.c.case': ['去审核', 'Check it'],
  'ad.ops.c.all': ['全文', 'All of it'], 'ad.ops.c.less': ['收起', 'Less'],
  // 来源 (YY89–YY94)
  'ad.ops.s.new': ['登记一个来源', 'Register a source'], 'ad.ops.s.name': ['名称', 'Name'], 'ad.ops.s.url': ['网址', 'Address'],
  'ad.ops.s.kind': ['是什么', 'Kind'], 'ad.ops.s.uses': ['能怎么用', 'May be used for'], 'ad.ops.s.domains': ['可以拉图片的域名', 'Domains pictures may be taken from'],
  'ad.ops.s.domains_hint': ['一行一个；只有“能怎么用”是“可以拉取”的才用得上', 'One a line; only for a source that may be pulled'],
  'ad.ops.s.credit': ['动态底部怎么写', 'What a post says under it'], 'ad.ops.s.credit_hint': ['不填就写名称，比如“经 菲华商报 授权”“平台自己拍摄”', 'Left empty, the name; like “经 菲华商报 授权” or “平台自己拍摄”'],
  'ad.ops.s.license': ['授权说明', 'Licence'], 'ad.ops.s.license_hint': ['有授权的要写：授权是什么、合同放在哪里', 'For a licence: what it is and where it is kept'], 'ad.ops.s.expires': ['授权到期', 'Licence ends'],
  'ad.ops.s.expires_hint': ['到期前 14 天提醒；到期后用它的动态自动收起来，续期以后也不会自己回来（YY94）', 'Told 14 days before; the posts naming it are put away when it ends, and do not come back when it is extended (YY94)'],
  'ad.ops.s.posts': ['用过的动态', 'Posts'], 'ad.ops.s.off': ['停用', 'Take away'], 'ad.ops.s.on': ['重新启用', 'Bring back'],
  'ad.ops.s.off_q': ['停用“{name}”？以后的动态不能再写这个来源，已经发的留着。', 'Take “{name}” away? No new post may name it; those out stay.'],
  'ad.ops.s.st.off': ['停用了', 'Taken away'], 'ad.ops.s.st.ended': ['授权到期', 'Licence ended'], 'ad.ops.s.st.ok': ['能用', 'In use'],
  'ad.ops.s.none': ['还没有登记来源。', 'No sources yet.'], 'ad.ops.s.edit': ['改', 'Edit'],
  'ad.ops.sk.own': ['平台自己的', 'The platform’s own'], 'ad.ops.sk.licensed': ['有授权', 'Licensed'], 'ad.ops.sk.gov': ['政府和公共机构', 'Government and public bodies'],
  'ad.ops.sk.open': ['开放许可', 'Open licence'], 'ad.ops.sk.ugc': ['用户内容（要授权）', 'Users’ content (needs permission)'],
  'ad.ops.su.link': ['只放链接', 'A link only'], 'ad.ops.su.summary': ['摘要加链接', 'A summary and a link'], 'ad.ops.su.full': ['全文', 'All of it'],
  'ad.ops.su.pull': ['可以拉取（含图片）', 'May be pulled (pictures too)'],
  'ad.ops.s.hint': ['运营号的每条动态都要写一个登记过的来源（YY90）；从谷歌地图、Facebook、小红书、TikTok 抓来的帖子不能用（YY37）。', 'Every post of an account names a registered source (YY90); posts taken from Google Maps, Facebook, Xiaohongshu or TikTok may not be used (YY37).'],
  // 删除请求 (YY92)
  'ad.ops.t.hint': ['有人说运营号的内容用了他的信息或作品。请求在社区审核里排最前面（来源“运营号删除请求”），审核的人决定以后自动发邮件告诉他结果；2 个工作日内处理。', 'Someone says an account used their information or work. The request waits first in the community’s queue (source “Takedown request”); once decided they are emailed the result. Within 2 working days.'],
  'ad.ops.t.open': ['等处理', 'Waiting'], 'ad.ops.t.done': ['处理过的', 'Handled'],
  'ad.ops.t.what': ['哪一条', 'Which'], 'ad.ops.t.reason': ['理由', 'Why'], 'ad.ops.t.body': ['说明', 'Their words'], 'ad.ops.t.email': ['邮箱', 'Email'],
  'ad.ops.t.when': ['提交', 'Sent'], 'ad.ops.t.state': ['状态', 'State'], 'ad.ops.t.go': ['去审核', 'Decide it'],
  'ad.ops.t.r.mine': ['我的信息', 'My information'], 'ad.ops.t.r.work': ['我的作品', 'My work'],
  'ad.ops.t.k.post': ['动态 #{id}', 'Post #{id}'], 'ad.ops.t.k.comment': ['评论 #{id}', 'Comment #{id}'], 'ad.ops.t.k.account': ['运营号本身', 'The account itself'],
  'ad.ops.t.st.open': ['等处理', 'Waiting'], 'ad.ops.t.st.removed': ['删了', 'Taken down'], 'ad.ops.t.st.rejected': ['没删', 'Kept'],
  'ad.ops.t.overdue': ['超过 2 个工作日', 'Over 2 working days'], 'ad.ops.t.none': ['没有删除请求。', 'No requests.'],
  // the key's webhook (YY10, YY34, YY41)
  'ad.ops.w.title': ['Webhook', 'Webhook'],
  'ad.ops.w.hint': ['批量任务做完（ops.job.finished）和运营动态审核有结果（ops.content.decided）时，POST 到这个地址；用 Standard Webhooks 签名，失败重试 3 天。', 'When a batch is done (ops.job.finished) and a post of an account is decided (ops.content.decided) we POST here, signed as Standard Webhooks, trying again for 3 days.'],
  'ad.ops.w.url': ['地址（https）', 'Address (https)'], 'ad.ops.w.save': ['保存地址', 'Save the address'], 'ad.ops.w.clear': ['不发了', 'Stop sending'],
  'ad.ops.w.renew': ['换签名密钥', 'New signing secret'], 'ad.ops.w.secret': ['签名密钥 · 只显示这一次', 'Signing secret · shown this once'],
  'ad.ops.w.hint_secret': ['现在的签名密钥：{hint}', 'The signing secret now: {hint}'],
  'ad.ops.w.recent': ['最近的回调', 'Latest callbacks'], 'ad.ops.w.none': ['还没有回调。', 'No callbacks yet.'],
  'ad.ops.w.st.pending': ['在发', 'Sending'], 'ad.ops.w.st.ok': ['送到了', 'Delivered'], 'ad.ops.w.st.failed': ['放弃了', 'Given up'],
  'ad.ops.w.attempts': ['试了 {n} 次', '{n} tries'],
  'ad.ops.doc': ['接口说明（openapi.json）', 'The API (openapi.json)'],
  'ad.ops.doc_hint': ['{n} 个接口 · 带运营密钥也能读 GET /ops/v1/openapi.json', '{n} routes · a key reads it at GET /ops/v1/openapi.json too'],
  'ad.ops.doc_perm': ['权限', 'Permission'], 'ad.ops.doc_route': ['接口', 'Route'], 'ad.ops.doc_what': ['做什么', 'What it does'],
  'ad.ops.off_banner': ['紧急开关开着：所有运营密钥的写操作都被拒绝（只读还能用）。', 'The emergency switch is on: every write of every ops key is refused (reads still work).'],
  'ad.ops.a.account': ['运营号', 'Account'], 'ad.ops.a.city': ['城市', 'City'], 'ad.ops.a.topic': ['主题', 'Topic'], 'ad.ops.a.owner': ['负责人', 'Owner'],
  'ad.ops.a.label': ['标识（YY12）', 'Label (YY12)'], 'ad.ops.a.fans': ['粉丝 / 关注', 'Followers / following'], 'ad.ops.a.state': ['状态', 'State'],
  'ad.ops.a.q': ['搜名字或主题', 'Search name or topic'], 'ad.ops.a.all_cities': ['全部城市', 'Every city'], 'ad.ops.a.all_states': ['全部状态', 'Every state'],
  'ad.ops.a.none': ['还没有运营号。用有 accounts 权限的运营密钥调 POST /ops/v1/accounts/batch 建。', 'No accounts yet. Make them with POST /ops/v1/accounts/batch and an ops key that has “accounts”.'],
  'ad.ops.a.more': ['再看后面的', 'More'],
  'ad.ops.a.st.active': ['正常', 'Active'], 'ad.ops.a.st.paused': ['暂停', 'Paused'], 'ad.ops.a.st.closed': ['已注销', 'Closed'],
  'ad.ops.a.lb.everywhere': ['处处显示', 'Everywhere'], 'ad.ops.a.lb.profile': ['只在主页和资料卡', 'Page and card only'],
  'ad.ops.a.lb_hint.everywhere': ['名字旁边处处带小标：动态、评论、关注列表、广场卡片。', 'The label sits beside its name everywhere: posts, comments, follow lists, plaza cards.'],
  'ad.ops.a.lb_hint.profile': ['只在它的主页和资料卡带小标；主页和资料卡仍写明“河马平台的运营账号”，私聊开头有系统说明，商家那边和后台一直显示。', 'The label shows only on its page and card; the page and card still say it is run by the Hippo platform, messages open with a system note, and stores and the back office always see it.'],
  'ad.ops.a.lb_text': ['小标文字', 'Label words'],
  'ad.ops.a.lb_own': ['自己写', 'My own'],
  'ad.ops.a.lb_own_hint': ['2 到 6 个字，要带“河马”或“平台”，不能写“官方”“客服”', '2 to 6 characters with 河马 or 平台, never 官方 or 客服'],
  'ad.ops.a.name': ['名字', 'Name'], 'ad.ops.a.name_hint': ['栏目式名字，30 天改一次，主页写“曾用名”（YY14）', 'A column-like name; once in 30 days, its page shows the old one (YY14)'],
  'ad.ops.a.intro': ['简介', 'About'], 'ad.ops.a.note': ['备注（只后台看）', 'Note (back office only)'],
  'ad.ops.a.key': ['建它的密钥', 'Made with key'], 'ad.ops.a.created': ['建于', 'Made'], 'ad.ops.a.old_name': ['曾用名', 'Formerly'],
  'ad.ops.a.see': ['看主页', 'See its page'], 'ad.ops.a.log': ['看它做的事', 'What it did'],
  'ad.ops.a.pause': ['暂停', 'Pause'], 'ad.ops.a.resume': ['恢复', 'Resume'], 'ad.ops.a.close': ['注销', 'Close'],
  'ad.ops.a.reason_ph': ['原因（暂停和注销要写）', 'Why (needed to pause or close)'],
  'ad.ops.a.close_q': ['注销“{name}”？它的主页会消失、关注会取消，不能撤销。', 'Close “{name}”? Its page goes away and its follows end. This cannot be undone.'],
  'ad.ops.a.paused_why': ['暂停：{why}', 'Paused: {why}'],
  'ad.ops.a.can': ['能做的、不能做的', 'What it may and may not do'],
  'ad.ops.a.can_yes': ['评论顾客和商家的动态、黄页、新闻；关注顾客和店铺（不算进粉丝数）；被关注；（第二批）发动态；（第三批）主动私聊，有额度。', 'Comment on customers’ and stores’ posts, directory and news; follow customers and stores (never counted); be followed; (batch 2) post; (batch 3) message first, within limits.'],
  'ad.ops.a.can_no': ['下单、付款、余额、券；给店铺和商品打分、写评价；点赞、黄页推荐、投票、拼单、报名；进粉丝群；发二手、招聘、房屋、活动召集。系统直接拒（OPS_NOT_ALLOWED）。', 'Order, pay, balances, coupons; rate or review stores and goods; like, recommend, vote, join group buys or meetups; join fan groups; post second-hand, jobs, homes or meetups. Refused outright (OPS_NOT_ALLOWED).'],
  'ad.ops.saved': ['已保存', 'Saved'],
  // the log
  'ad.ops.l.time': ['时间', 'Time'], 'ad.ops.l.who': ['谁', 'Who'], 'ad.ops.l.what': ['做了什么', 'What'], 'ad.ops.l.object': ['对象', 'Object'],
  'ad.ops.l.all': ['全部', 'All'], 'ad.ops.l.none': ['还没有记录。', 'Nothing yet.'], 'ad.ops.l.more': ['更早的', 'Earlier'],
  'ad.ops.l.by_admin': ['管理员 {name}', 'Admin {name}'], 'ad.ops.l.by_key': ['密钥 {name}', 'Key {name}'],
  'ad.ops.l.closed': ['已注销的运营号 #{id}', 'Closed account #{id}'],
  'ad.ops.l.filter_account': ['只看 {name}', 'Only {name}'], 'ad.ops.l.clear': ['看全部', 'See all'],
  'ad.ops.act.account': ['运营号', 'Accounts'], 'ad.ops.act.comment': ['评论', 'Comments'], 'ad.ops.act.follow': ['关注', 'Follows'],
  'ad.ops.act.account.create': ['建运营号', 'Made an account'], 'ad.ops.act.account.update': ['改资料', 'Changed details'],
  'ad.ops.act.account.pause': ['暂停', 'Paused'], 'ad.ops.act.account.resume': ['恢复', 'Resumed'], 'ad.ops.act.account.close': ['注销', 'Closed'],
  'ad.ops.act.comment.create': ['评论', 'Commented'], 'ad.ops.act.comment.delete': ['删评论', 'Deleted a comment'],
  'ad.ops.act.follow.create': ['关注', 'Followed'], 'ad.ops.act.follow.delete': ['取消关注', 'Unfollowed'],
  'ad.ops.act.post': ['动态', 'Posts'], 'ad.ops.act.job': ['批量任务', 'Batch jobs'], 'ad.ops.act.takedown': ['删除请求', 'Takedowns'],
  'ad.ops.act.post.create': ['发动态', 'Posted'], 'ad.ops.act.post.update': ['改动态', 'Changed a post'], 'ad.ops.act.post.delete': ['删动态', 'Deleted a post'],
  'ad.ops.act.job.create': ['提交批量任务', 'Sent a batch job'], 'ad.ops.act.job.cancel': ['停掉批量任务', 'Stopped a batch job'], 'ad.ops.act.job.finish': ['批量任务做完', 'A batch job done'],
  'ad.ops.act.photo.upload': ['传图片', 'Sent a picture'], 'ad.ops.act.video.begin': ['传视频', 'Began a video'], 'ad.ops.act.account.avatar': ['换头像', 'Changed its face'],
  'ad.ops.act.account.watch_pause': ['被自动暂停', 'Paused by the watch'], 'ad.ops.act.takedown.asked': ['有人请求删除', 'Asked to be taken down'],
  'ad.ops.obj.post': ['动态 #{id}', 'Post #{id}'], 'ad.ops.obj.job': ['任务 #{id}', 'Job #{id}'], 'ad.ops.obj.photo': ['图片', 'Picture'], 'ad.ops.obj.video': ['视频 #{id}', 'Video #{id}'],
  'ad.ops.obj.account': ['运营号 #{id}', 'Account #{id}'], 'ad.ops.obj.comment': ['评论 #{id}', 'Comment #{id}'],
  'ad.ops.act.support': ['平台客服', 'Support'],
  'ad.ops.obj.chat': ['私聊 #{id}', 'Chat #{id}'], 'ad.ops.obj.support': ['客服会话 #{id}', 'Support chat #{id}'],
  'ad.ops.obj.customer': ['顾客 #{id}', 'Customer #{id}'], 'ad.ops.obj.brand': ['店铺品牌 #{id}', 'Store brand #{id}'],
  // the rules
  'ad.ops.r.off': ['紧急开关：暂停所有运营密钥的写操作', 'Emergency switch: refuse every write of every ops key'],
  'ad.ops.r.off_hint': ['出事时先关上，再慢慢查；只读（看动态、看运营号）照常（YY102）。', 'Turn it on when something goes wrong, then look into it; reads still work (YY102).'],
  'ad.ops.r.g_accounts': ['运营号', 'Accounts'], 'ad.ops.r.g_comments': ['评论', 'Comments'], 'ad.ops.r.g_follows': ['关注', 'Follows'], 'ad.ops.r.g_calls': ['每把密钥的调用', 'Each key’s calls'],
  'ad.ops.r.max': ['全平台最多几个运营号', 'Accounts on the platform, at most'], 'ad.ops.r.city_max': ['每个城市最多几个', 'In one city, at most'],
  'ad.ops.r.comment_day': ['每个运营号每天最多评论', 'Comments an account a day'], 'ad.ops.r.comment_city_day': ['每个城市每天最多（所有运营号）', 'Comments a city a day (all accounts)'],
  'ad.ops.r.comment_gap': ['同一个运营号两条评论至少隔几秒', 'Seconds between two of an account’s comments'], 'ad.ops.r.comment_post': ['一条动态下最多几条运营号评论', 'Accounts’ comments under one post'],
  'ad.ops.r.follow_day': ['每个运营号每天最多关注', 'Follows an account a day'], 'ad.ops.r.follow_max': ['每个运营号最多关注', 'Follows an account, at most'],
  'ad.ops.r.read': ['读：每秒几次', 'Reads a second'], 'ad.ops.r.write': ['写：每秒几次', 'Writes a second'],
  'ad.ops.r.running': ['同时在跑几个请求', 'Requests at once'], 'ad.ops.r.daily': ['每天最多几次', 'Calls a day'],
  'ad.ops.r.g_posts': ['发动态', 'Posts'], 'ad.ops.r.g_checks': ['运营内容抽查', 'Checks before posts go out'],
  'ad.ops.r.post_day': ['每个运营号每天最多发', 'Posts an account a day'], 'ad.ops.r.city_post_day': ['每个城市每天最多（所有运营号）', 'Posts a city a day (all accounts)'],
  'ad.ops.r.cap_from': ['真实动态每天达到几条后，城市上限改按比例', 'Real posts a day from which the city’s number goes by share'],
  'ad.ops.r.cap_share': ['那时上限是真实动态的百分之几', 'Then: per cent of the real posts'],
  'ad.ops.r.cap_info': ['真实动态每天达到几条后，只发信息类', 'Real posts a day from which accounts write information only'],
  'ad.ops.r.check_first': ['每个批量任务前几条先审', 'First items of a batch checked'], 'ad.ops.r.check_share': ['之后随机抽查百分之几', 'Then per cent checked at random'],
  'ad.ops.r.check_day': ['单条发的每把密钥每天前几条先审', 'First single posts of a key a day checked'],
  'ad.ops.r.g_chats': ['私聊', 'Messages'],
  'ad.ops.r.chat_day': ['每个运营号每天最多先找几个人', 'People an account may write to first a day'],
  'ad.ops.r.chat_key_day': ['每把密钥每天合计', 'A key’s, all its accounts, a day'],
  'ad.ops.r.chat_all_day': ['全平台每天合计', 'The whole platform’s a day'],
  'ad.ops.r.chat_first': ['对方回复前最多发几条', 'Messages before they answer, at most'],
  'ad.ops.r.g_videos': ['视频', 'Videos'], 'ad.ops.r.video_day': ['每个运营号每天最多几条视频', 'Videos an account a day'],
  'ad.ops.r.video_mins': ['所有运营号每天合计最多几分钟', 'Minutes of video a day (all accounts)'],
  'ad.ops.r.render_mins': ['其中要服务器重新压缩的最多几分钟', 'Of those, minutes the server converts'],
  'ad.ops.r.foot': ['服务器忙时运营密钥第一个让路（p95 超过 500 毫秒先拒运营密钥）。', 'When the server is busy ops keys are the first refused (p95 over 500 ms).'],
  // the fourth batch: the directory (YY70) and the news (YY77)
  'ad.ops.r.g_directory': ['黄页导入', 'Directory entries'],
  'ad.ops.r.yp_day': ['所有密钥每天最多导入几条', 'Entries all keys put in a day'],
  'ad.ops.r.yp_trial': ['同一个城市的同一个分类先导几条', 'Entries of one kind in one city at first'],
  'ad.ops.r.yp_trial_days': ['最早那条上了几天才能接着导', 'Days the first must be out before more'],
  'ad.ops.r.yp_trial_flags': ['而且被报错的不到百分之几', 'And per cent said to be wrong, under'],
  'ad.ops.r.g_news': ['新闻', 'News'],
  'ad.ops.r.news_lead_day': ['所有密钥每天最多推几条线索', 'Leads all keys push a day'],
  'ad.ops.r.news_draft_day': ['所有密钥每天最多建几篇草稿', 'Drafts all keys write a day'],
  // the record: the fourth batch's and the third's
  'ad.ops.act.yp': ['黄页', 'Directory'], 'ad.ops.act.news': ['新闻', 'News'], 'ad.ops.act.fx': ['汇率', 'Rates'], 'ad.ops.act.chat': ['私聊', 'Messages'],
  'ad.ops.act.yp.create': ['导入黄页条目', 'Put an entry in'], 'ad.ops.act.yp.delete': ['撤回黄页条目', 'Took an entry back'],
  'ad.ops.act.yp.held': ['可能重复，进“黄页 › 导入”', 'May be there already: waits in 黄页 › 导入'],
  'ad.ops.act.yp.merge': ['合并进已有条目', 'Merged into an entry'], 'ad.ops.act.yp.drop': ['丢掉导入的一条', 'Dropped an entry put in'],
  'ad.ops.act.yp.verify': ['核实导入的条目', 'Checked an entry put in'],
  'ad.ops.act.news.leads': ['推线索', 'Pushed leads'], 'ad.ops.act.news.create': ['建草稿', 'Wrote a draft'], 'ad.ops.act.news.edit': ['改草稿', 'Changed a draft'],
  'ad.ops.act.news.update': ['交修改稿', 'Sent a change'], 'ad.ops.act.news.image': ['传新闻图片', 'Sent a news picture'],
  'ad.ops.act.news_comment.create': ['评论新闻', 'Commented on news'], 'ad.ops.act.news_comment.delete': ['删新闻评论', 'Deleted a news comment'],
  'ad.ops.act.fx.push': ['推汇率', 'Pushed rates'], 'ad.ops.act.fx.fix': ['改一天的汇率（等确认）', 'Corrected a day’s rate (to be confirmed)'],
  'ad.ops.act.chat.start': ['先找顾客私聊', 'Wrote to a customer first'], 'ad.ops.act.chat.store': ['找商家私聊', 'Wrote to a store'],
  'ad.ops.act.chat.admin_send': ['后台以运营号回复', 'Answered as the account in the back office'],
  'ad.ops.act.chat.handoff': ['私聊转人工', 'A chat passed to a person'], 'ad.ops.act.chat.handback': ['私聊交回程序', 'A chat handed back to the script'],
  'ad.ops.act.support.handoff': ['客服转人工', 'Support passed to a person'], 'ad.ops.act.support.handback': ['客服交回程序', 'Support handed back to the script'],
  'ad.ops.obj.yp': ['黄页条目 #{id}', 'Entry #{id}'], 'ad.ops.obj.yp_held': ['导入待定 #{id}', 'Waiting entry #{id}'],
  'ad.ops.obj.news': ['新闻 #{id}', 'News #{id}'], 'ad.ops.obj.news_lead': ['线索 #{id}', 'Lead #{id}'], 'ad.ops.obj.news_comment': ['新闻评论 #{id}', 'News comment #{id}'],
  'ad.ops.obj.news_image': ['新闻图片', 'News picture'], 'ad.ops.obj.fx': ['汇率', 'Rates'], 'ad.ops.obj.fx_held': ['待确认的汇率 #{id}', 'Rate to confirm #{id}'],
  // batch jobs of the three kinds
  'ad.ops.j.kind.posts': ['动态', 'Posts'], 'ad.ops.j.kind.directory': ['黄页', 'Directory'], 'ad.ops.j.kind.news_leads': ['新闻线索', 'News leads'],
  'ad.ops.j.made_it': ['结果', 'Made'],
  'ad.ops.j.lead': ['线索 #{id}', 'Lead #{id}'], 'ad.ops.j.lead_joined': ['并进线索 #{id}', 'Joined lead #{id}'],
  // 冷启动 › 黄页 (YY61–YY70)
  'ad.ops.y.hint': ['接口导入的条目标“平台整理 · 待商家确认”，后台“黄页 › 待核实”核实后挂“平台核实”，老板认领后归老板。可能重复的进“黄页 › 导入”。', 'Entries put in by the keys say “Put together by us · owner to confirm”; once checked in 黄页 › 待核实 they say “Verified by us”, and once claimed they are the owner’s. Ones that may be there already wait in 黄页 › 导入.'],
  'ad.ops.y.to_check': ['去核实', 'Check them'], 'ad.ops.y.to_imports': ['可能重复的', 'May be there already'],
  'ad.ops.y.key_all': ['全部密钥', 'Every key'], 'ad.ops.y.state_all': ['全部状态', 'Every state'],
  'ad.ops.y.name': ['条目', 'Entry'], 'ad.ops.y.source': ['资料来源', 'Source'], 'ad.ops.y.state': ['状态', 'State'], 'ad.ops.y.flags': ['报错', 'Said wrong'],
  'ad.ops.y.made': ['导入', 'Put in'], 'ad.ops.y.checked': ['平台核实', 'Verified'], 'ad.ops.y.unchecked': ['待核实', 'To check'],
  'ad.ops.y.st.review': ['待审核', 'In review'], 'ad.ops.y.st.live': ['在列', 'Listed'], 'ad.ops.y.st.folded': ['收起来了', 'Folded'],
  'ad.ops.y.st.paused': ['暂停', 'Paused'], 'ad.ops.y.st.claimed': ['已认领', 'Claimed'], 'ad.ops.y.st.store': ['并进门店', 'Now a store’s'],
  'ad.ops.y.st.deleted': ['已删除', 'Deleted'], 'ad.ops.y.st.removed': ['被拿掉', 'Taken down'],
  'ad.ops.y.none': ['还没有接口导入的条目。用有 directory 权限的运营密钥调 POST /ops/v1/directory/entries。', 'No entries put in yet. Use POST /ops/v1/directory/entries with a key that has “directory”.'],
  'ad.ops.y.case': ['去审核', 'Check it'],
  'ad.ops.y.more': ['再看后面的', 'More'], 'ad.ops.y.job': ['任务 #{id}', 'Job #{id}'],
  // 冷启动 › 新闻 (YY71–YY77)
  'ad.ops.n.hint': ['接口建的草稿和交的修改稿，责任编辑在写稿页“待我复核 · 来自接口”里核对后发布；编辑保存过的就归编辑，接口不能再改。', 'Drafts and changes the keys wrote: their editor checks them under 待我复核 · 来自接口 and puts them out; once the editor saves one it is theirs and the key may not change it.'],
  'ad.ops.n.to_desk': ['去写稿页', 'Open the desk'], 'ad.ops.n.to_inbox': ['采集箱', 'Inbox'],
  'ad.ops.n.status_all': ['全部状态', 'Every state'],
  'ad.ops.n.title': ['标题', 'Title'], 'ad.ops.n.kind': ['种类', 'Kind'], 'ad.ops.n.editor': ['责任编辑', 'Editor'], 'ad.ops.n.state': ['状态', 'State'],
  'ad.ops.n.made': ['建的', 'Written'],
  'ad.ops.n.st.draft': ['草稿', 'Draft'], 'ad.ops.n.st.review': ['待复核', 'To review'], 'ad.ops.n.st.scheduled': ['定时', 'Scheduled'],
  'ad.ops.n.st.published': ['已发布', 'Published'], 'ad.ops.n.st.removed': ['已下架', 'Taken down'],
  'ad.ops.n.k.report': ['报道', 'Report'], 'ad.ops.n.k.brief': ['快讯', 'Brief'], 'ad.ops.n.k.repost': ['转载', 'Repost'], 'ad.ops.n.k.link': ['链接', 'Link'],
  'ad.ops.n.taken': ['编辑改过，归编辑了', 'The editor’s now'], 'ad.ops.n.pending': ['有修改稿在等', 'A change waits'],
  'ad.ops.n.pending_ops': ['接口交的修改稿在等', 'A change from the key waits'], 'ad.ops.n.ai': ['AI 初稿', 'AI draft'],
  'ad.ops.n.missing': ['还差 {n} 项', '{n} things missing'], 'ad.ops.n.ready': ['可以发布', 'Ready'],
  'ad.ops.n.none': ['还没有接口写的新闻。用有 news 权限的运营密钥调 POST /ops/v1/news/articles。', 'No news from the keys yet. Use POST /ops/v1/news/articles with a key that has “news”.'],
  'ad.ops.n.more': ['再看后面的', 'More'], 'ad.ops.n.open': ['打开', 'Open'],
})
