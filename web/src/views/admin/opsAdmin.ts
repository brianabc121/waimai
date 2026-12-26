// 平台运营接口 in the back office (docs/OPS_API_DESIGN.md §5, §6, mockups 02,
// 03): the keys the platform's own scripts call /ops/v1 with, its accounts,
// what was done as them and the limits. The menu names are here (the menu
// shows them before a page is opened); the pages' words too, admin pages
// being in Chinese and English only.
import { extend } from '../../i18n'

export interface OpsKey {
  id: number; name: string; mode: string; hint: string; old_hint?: string; old_until?: string | null; perms: string[]
  account_ids: number[]; plaza_ids: number[]; allowed_ips: string[]; expires_at: string; note: string; created_by: string; created_at: string
  revoked_at?: string | null; revoke_reason?: string; paused_at?: string | null; pause_reason?: string; last_used_at: string | null; last_used_ip: string
  state: 'active' | 'paused' | 'revoked' | 'expired'; expires_soon?: boolean; unused?: boolean
}
export interface OpsAccount {
  id: number; handle: string; name: string; old_name?: string; named_at?: string | null; intro: string; plaza_id: number; plaza_name: string
  lang: string; topic: string; note: string; owner_id: number; owner: string; label: 'everywhere' | 'profile'; label_text: string
  state: 'active' | 'paused' | 'closed'; pause_reason?: string; followers: number; following: number; created_at: string; key_id?: number
}
export interface OpsRules {
  max: number; city_max: number; comment_day: number; comment_city_day: number; comment_gap: number; comment_post: number
  follow_day: number; follow_max: number; read: number; write: number; running: number; daily: number
  post_day: number; city_post_day: number; cap_from: number; cap_share: number; cap_info: number
  check_first: number; check_share: number; check_day: number; video_day: number; video_mins: number; render_mins: number; off: boolean
}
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
  'ad.ops.p.comment': ['以运营号评论和关注', 'Comment and follow as an account'], 'ad.ops.p.post': ['以运营号发动态（第二批）', 'Post as an account (batch 2)'],
  'ad.ops.p.chat': ['运营号私聊（第三批）', 'Messages as an account (batch 3)'], 'ad.ops.p.support': ['平台客服会话（第三批）', 'Support chats (batch 3)'],
  'ad.ops.p.directory': ['黄页（第四批）', 'Directory (batch 4)'], 'ad.ops.p.news': ['新闻线索和草稿（第四批）', 'News leads and drafts (batch 4)'],
  'ad.ops.p.fx': ['汇率推送（第四批）', 'Exchange rates (batch 4)'],
  'ad.ops.f.perms_hint': ['至少一项', 'At least one'],
  'ad.ops.f.scope_all': ['全部', 'All'], 'ad.ops.f.scope_some': ['选几个', 'Some accounts'], 'ad.ops.f.scope_city': ['某几个城市的', 'Those of some cities'],
  'ad.ops.f.scope_city_hint': ['用这把密钥建的运营号也只能在这几个城市', 'Accounts this key makes may only be in these cities too'],
  'ad.ops.f.no_accounts': ['还没有运营号；先用“全部”或“某几个城市的”建好密钥，再用接口建运营号。', 'No accounts yet; make the key with “All” or “Those of some cities”, then make accounts through the API.'],
  'ad.ops.f.ips_hint': ['必填，至少一个地址或网段，一行一个（YY4）', 'Required: at least one address or range, one a line (YY4)'],
  'ad.ops.f.days': ['{n} 天', '{n} days'], 'ad.ops.f.days_max': ['90 天（最长）', '90 days (longest)'],
  'ad.ops.f.note': ['备注', 'Note'],
  'ad.ops.f.password': ['再输一次你的密码', 'Your password again'],
  'ad.ops.f.password_hint': ['建、改、换、作废运营密钥都要你开着两步验证并再输一次密码（YY2）。', 'Making, changing, renewing or revoking an ops key needs two-step sign-in on and your password again (YY2).'],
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
  'ad.ops.why_paused': ['{at} 暂停：{why}', 'Paused {at}: {why}'], 'ad.ops.why_revoked': ['{at} 作废：{why}', 'Revoked {at}: {why}'],
  'ad.ops.made_by': ['{who} 建于 {at}', 'Made by {who} on {at}'],
  'ad.ops.last_at': ['最后一次 {at} · {ip}', 'Last used {at} from {ip}'],
  'ad.ops.foot': ['调用记录在“开放平台 → 调用监控”里，调用方类型选“运营密钥”；每件做成的事（评论了哪条、关注了谁、用的哪个运营号）在“社区管理 → 冷启动 → 记录”里查，留 2 年（YY7）。限额在“冷启动 → 设置”里改。', 'Calls are in Open platform → Calls (caller: ops key). Each thing done (which comment, whom it followed, as which account) is in Community → Cold start → Log, kept 2 years (YY7). Limits are under Cold start → Settings.'],
  // ---- 冷启动 ----
  'ad.ops.cold_sub': ['平台运营号和它们做的事 · 运营号 {n} 个（全平台最多 {max}，每城最多 {city}）', 'The platform’s accounts and what they did · {n} accounts (at most {max}, {city} a city)'],
  'ad.ops.tab.accounts': ['运营号', 'Accounts'], 'ad.ops.tab.log': ['记录', 'Log'], 'ad.ops.tab.rules': ['设置', 'Settings'],
  'ad.ops.later': ['批量任务、运营内容、私聊、来源和总览在后面几批加上。', 'Batch jobs, posts, messages, sources and the overview come in later batches.'],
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
  'ad.ops.obj.account': ['运营号 #{id}', 'Account #{id}'], 'ad.ops.obj.comment': ['评论 #{id}', 'Comment #{id}'],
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
  'ad.ops.r.g_videos': ['视频', 'Videos'], 'ad.ops.r.video_day': ['每个运营号每天最多几条视频', 'Videos an account a day'],
  'ad.ops.r.video_mins': ['所有运营号每天合计最多几分钟', 'Minutes of video a day (all accounts)'],
  'ad.ops.r.render_mins': ['其中要服务器重新压缩的最多几分钟', 'Of those, minutes the server converts'],
  'ad.ops.r.foot': ['服务器忙时运营密钥第一个让路（p95 超过 500 毫秒先拒运营密钥）。', 'When the server is busy ops keys are the first refused (p95 over 500 ms).'],
})
