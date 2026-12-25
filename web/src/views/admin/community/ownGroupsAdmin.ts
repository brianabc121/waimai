// The platform's pages of the groups customers made
// (docs/USER_GROUP_DESIGN.md §10, ZQ26–ZQ28): what they read and send, and
// their texts, [zh, en]. The platform does not read these groups: a list and
// a group's page show what is no conversation, and the messages someone
// reported; what is around a reported message opens with a reason that is
// kept (the server answers VIEW_REASON and api.ts asks, viewReason.ts).
import { get, post, put } from '../../../api'
import { extend } from '../../../i18n'

export type OwnState = 'active' | 'nojoin' | 'paused' | 'dissolved'
export interface AdminOwnGroup {
  id: number; name: string; owner_id: number; owner: string; owner_handle?: string; country: string; members: number; created_at: string
  // the last 7 days: who came in, reports of it and of what was said in it; cases: still open in the queue
  joined: number; reports: number; cases: number
  // how: reports or platform (nojoin, paused); owner, platform or auto (dissolved)
  state: OwnState; how?: string; note?: string
}
export interface AdminOwnStats { new_today: number; active: number; reports: number; no_join: number }
export interface AdminOwnPerson { customer_id: number; name: string; handle?: string; role: 'owner' | 'admin'; joined_at: string }
// a report with the message reported: its reporter handed it to the platform
export interface AdminOwnReport {
  id: number; kind: 'group' | 'gmsg'; reason: string; note: string; by: string; at: string; case_id?: number; case_status?: string; outcome?: string
  seq?: number; who?: string; who_handle?: string; msg_kind?: string; body?: string; image?: string; status?: string
  // a reported voice message's address ("" once its file is gone)
  voice?: string
}
export interface AdminOwnBlock { blocked: boolean; until?: string; manual: boolean; note?: string; closed: number }
export interface OwnLogLine { action: string; customer?: string; source?: string; by?: string; platform: boolean; detail: Record<string, unknown> | null; at: string }
export interface OwnPastAction { id: number; kind: string; rule: number; note?: string; at: string; appeal: string; by?: string; lifted?: boolean }
export interface AdminOwnView extends AdminOwnGroup {
  intro: string; notice: string; speak: string; slow_secs: number; join_approval: boolean; invite_by_members: boolean; left: number
  keepers: AdminOwnPerson[]; report_list: AdminOwnReport[]; log: OwnLogLine[]; actions: OwnPastAction[]; owner_block: AdminOwnBlock
}
export interface OwnAround { seq: number; who: string; kind: string; body: string; status: string; this: boolean; at: string }
export interface OwnRules {
  max_members: number; newbie_days: number; newbie_groups: number; newbie_members: number; max_owned: number; max_in: number; joins_per_day: number
  admins: number; at_all_day: number; per_minute: number; images_hour: number; request_hours: number; reject_days: number; hide_from: number; notify_all_max: number
  link_new_hour: number; joins_hour: number; flood_groups: number; fold_reports: number; stop_reports: number; stop_pct: number; block_after: number; block_days: number
  dm_first: number; dm_new_day: number // 群友私聊 (docs/USER_GROUP_DESIGN.md §21)
}
export const OWN_RULE_KEYS: (keyof OwnRules)[] = ['max_members', 'newbie_days', 'newbie_groups', 'newbie_members', 'max_owned', 'max_in', 'joins_per_day',
  'admins', 'at_all_day', 'per_minute', 'images_hour', 'request_hours', 'reject_days', 'hide_from', 'notify_all_max',
  'link_new_hour', 'joins_hour', 'flood_groups', 'fold_reports', 'stop_reports', 'stop_pct', 'block_after', 'block_days', 'dm_first', 'dm_new_day']
export type OwnMode = 'open' | 'join_only' | 'closed'
export interface OwnCountryRow { country_code: string; name: string; groups: number; own_mode: OwnMode }
export interface OwnAct { action: string; rule?: number; days?: number; handle?: string; note?: string }

const A = '/admin/community'
export const adminOwnGroups = (f: { q: string; state: string; pick: string }) =>
  get<{ groups: AdminOwnGroup[]; stats: AdminOwnStats }>(`${A}/own-groups?q=${encodeURIComponent(f.q)}&state=${f.state}&pick=${f.pick}`)
export const adminOwnGroup = (id: number) => get<AdminOwnView>(`${A}/own-groups/${id}`)
// the messages around a reported one: the server asks why, and keeps the answer
export const adminOwnContext = (id: number, seq: number) => get<{ messages: OwnAround[] }>(`${A}/own-groups/${id}/context?seq=${seq}`)
export const adminOwnAct = (id: number, a: OwnAct) => post(`${A}/own-groups/${id}/action`, a)
export const ownRules = () => get<OwnRules>(`${A}/own-group-rules`)
export const saveOwnRules = (r: OwnRules) => put<OwnRules>(`${A}/own-group-rules`, r)
export const ownCountries = () => get<{ countries: OwnCountryRow[] }>(`${A}/own-group-countries`)
export const setOwnCountry = (c: OwnCountryRow) => put(`${A}/own-group-countries`, { country_code: c.country_code, own_mode: c.own_mode })

extend({
  'ad.ug.nav': ['自建群', 'Own groups'],
  'ad.ug.intro': ['顾客自己建的群。平台不主动看群里的聊天：这里只有群名、群主、人数、记录和被举报的消息。看被举报消息前后各 20 条要先选原因，会记进查看记录。',
    'Groups customers made. The platform does not read what is said in them: here are the name, owner, numbers, record and the messages someone reported. The 20 messages before and after a reported one open with a reason, which is kept.'],
  'ad.ug.t_list': ['全部群', 'All groups'], 'ad.ug.t_rules': ['数字', 'Numbers'], 'ad.ug.t_countries': ['按国家', 'By country'],
  'ad.ug.s.new_today': ['今天新建', 'Made today'], 'ad.ug.s.active': ['正常的群', 'Active groups'],
  'ad.ug.s.reports': ['7 天举报', 'Reports, 7 days'], 'ad.ug.s.no_join': ['因举报停进新人', 'Not taking people in after reports'],
  'ad.ug.q': ['群名、群主昵称', 'Group or owner'],
  'ad.ug.st.': ['全部状态', 'Any state'], 'ad.ug.st.active': ['正常', 'Active'], 'ad.ug.st.nojoin': ['停进新人', 'No new members'],
  'ad.ug.st.paused': ['已暂停', 'Paused'], 'ad.ug.st.dissolved': ['已解散', 'Closed'],
  'ad.ug.pick.': ['默认排序', 'Default order'], 'ad.ug.pick.reported': ['被举报的', 'Reported'], 'ad.ug.pick.new': ['最近新建', 'Newest'],
  'ad.ug.pick.growing': ['进人最快', 'Growing fastest'],
  'ad.ug.c_name': ['群', 'Group'], 'ad.ug.c_members': ['人数', 'People'], 'ad.ug.c_joined': ['7 天进群', 'Joined, 7 days'],
  'ad.ug.c_reports': ['7 天举报', 'Reports, 7 days'], 'ad.ug.c_cases': ['待处理', 'Open cases'], 'ad.ug.c_state': ['状态', 'State'],
  'ad.ug.none': ['没有这样的群', 'No such groups'],
  'ad.ug.pick_one': ['点一个群看举报和处理', 'Pick a group to see its reports and act'],
  'ad.ug.owner_line': ['群主 {name}（顾客 #{id}）· {country} · {n} 人 · {d} 建', 'Owner {name} (customer #{id}) · {country} · {n} people · made {d}'],
  'ad.ug.how.reports': ['被多人举报，自动停止进新人', 'Reported by several people: stopped by itself'],
  'ad.ug.how.platform': ['平台处理', 'By the platform'], 'ad.ug.how.owner': ['群主自己解散', 'Closed by its owner'],
  'ad.ug.how.auto': ['自动解散', 'Closed by itself'], 'ad.ug.how.idle': ['只剩群主、很久没人说话，自动解散', 'Only its owner left and nothing said for long: closed by itself'],
  'ad.ug.how.country': ['这个国家关了自建群，自动解散', 'Own groups are closed in its country: closed by itself'],
  'ad.ug.week': ['7 天进 {joined} 人、走 {left} 人', '{joined} joined and {left} left in 7 days'],
  'ad.ug.about': ['介绍', 'About'], 'ad.ug.notice': ['公告', 'Notice'], 'ad.ug.set': ['设置', 'Settings'],
  'ad.ug.set.admins_speak': ['只有群主和管理员能说话', 'Only the owner and admins speak'], 'ad.ug.set.all_speak': ['人人能说话', 'Everyone speaks'],
  'ad.ug.set.slow': ['慢速 {n} 秒', 'Slow mode {n}s'], 'ad.ug.set.approval': ['进群要审批', 'Joining is approved'],
  'ad.ug.set.no_invite': ['只有群主和管理员能邀请', 'Only the owner and admins invite'],
  'ad.ug.keepers': ['群主和管理员', 'Owner and admins'], 'ad.ug.role.owner': ['群主', 'Owner'], 'ad.ug.role.admin': ['管理员', 'Admin'],
  'ad.ug.cust': ['顾客 #{id}', 'Customer #{id}'],
  'ad.ug.block.ok': ['群主可以建群', 'The owner may make groups'],
  'ad.ug.block.until': ['群主到 {d} 之前不能建群', 'The owner may not make groups before {d}'],
  'ad.ug.block.forever': ['群主不能再建群', 'The owner may no longer make groups'],
  'ad.ug.block.closed': ['被平台解散过 {n} 个群', '{n} of their groups closed by the platform'],
  'ad.ug.block.manual': ['平台设的：{note}', 'Set by the platform: {note}'],
  'ad.ug.why': ['原因（会发给群主或当事人；除了恢复类的操作都必须写）', 'Why (sent to the owner or the person; needed for all but the restoring actions)'],
  'ad.ug.rule': ['解散依据哪条规则', 'Rule the group broke'],
  'ad.ug.a.joins_off': ['停止进新人', 'Stop new members'], 'ad.ug.a.joins_on': ['恢复进新人', 'Allow new members'],
  'ad.ug.a.pause': ['暂停群', 'Pause the group'], 'ad.ug.a.resume': ['恢复群', 'Resume the group'],
  'ad.ug.a.dissolve': ['解散群', 'Close the group'], 'ad.ug.a.restore': ['恢复这个群', 'Restore the group'],
  'ad.ug.a.block30': ['群主 30 天不能建群', 'Owner: no new groups for 30 days'], 'ad.ug.a.block_forever': ['群主永久不能建群', 'Owner: no new groups for good'],
  'ad.ug.a.unblock': ['解除建群限制', 'Lift the block'],
  'ad.ug.a.remove_member': ['把 TA 移出群', 'Take them out of the group'],
  'ad.ug.pause_h': ['暂停：不能发消息、不能进人；停止进新人：群里照常聊。', 'Paused: nobody speaks or joins. No new members: the chat goes on.'],
  'ad.ug.need_why': ['请先写原因', 'Say why first'], 'ad.ug.need_rule': ['请先选依据哪条规则', 'Pick the rule first'],
  'ad.ug.dissolve_confirm': ['解散“{name}”？群友都会被移出并收到通知，群主可以申诉。', 'Close “{name}”? Everyone is taken out and told; its owner can appeal.'],
  'ad.ug.remove_confirm': ['把 {name} 移出这个群？TA 不能再进来，会收到通知。', 'Take {name} out of this group? They cannot come back, and are told.'],
  'ad.ug.done': ['已处理', 'Done'],
  'ad.ug.reports': ['举报记录（最近 90 天）', 'Reports (last 90 days)'], 'ad.ug.voice_gone': ['[语音] 文件已过期', '[Voice message] The file has expired'], 'ad.ug.no_reports': ['没有举报', 'No reports'],
  'ad.ug.r_group': ['举报这个群', 'Reported the group'], 'ad.ug.r_msg': ['举报 {who} 的消息', 'Reported a message of {who}'],
  'ad.ug.r_by': ['{by} · {t}', '{by} · {t}'],
  'ad.ug.case.open': ['待处理', 'Open'], 'ad.ug.case.closed': ['已处理', 'Decided'], 'ad.ug.to_case': ['去处理这条', 'Decide it'],
  'ad.ug.msg_gone': ['（消息已不在）', '(the message is gone)'], 'ad.ug.msg_status.folded': ['已折叠', 'Folded'], 'ad.ug.msg_status.removed': ['已删除', 'Removed'],
  'ad.ug.msg_status.deleted': ['发的人或管理员删了', 'Deleted by its writer or an admin'],
  'ad.ug.around': ['看前后各 20 条', 'See 20 before and after'],
  'ad.ug.around_h': ['只显示文字；图片、语音只写“[图片]”。这次查看已记录。', 'Words only; pictures and voice show as “[图片]”. This look was recorded.'],
  'ad.ug.around_close': ['收起', 'Hide'],
  'ad.ug.log': ['群的记录', 'The group\'s record'], 'ad.ug.past': ['平台处理过的', 'What the platform decided'],
  'ad.ug.past_line': ['{kind} · 规则 {rule}', '{kind} · rule {rule}'],
  'ad.ug.appeal.pending': ['申诉中', 'Appealed'], 'ad.ug.appeal.upheld': ['申诉驳回', 'Appeal refused'], 'ad.ug.appeal.overturned': ['申诉成功，已恢复', 'Overturned'],
  'ad.ug.platform': ['平台', 'Platform'],
  'ad.ug.log.own_create': ['{by} 建了群', '{by} made the group'], 'ad.ug.log.join': ['{who} 进群', '{who} joined'],
  'ad.ug.log.leave': ['{who} 退出了', '{who} left'], 'ad.ug.log.remove': ['{by} 把 {who} 移出', '{by} removed {who}'],
  'ad.ug.log.ban': ['{by} 把 {who} 移出并拉黑', '{by} removed and banned {who}'], 'ad.ug.log.unban': ['{by} 取消拉黑 {who}', '{by} unbanned {who}'],
  'ad.ug.log.mute': ['{by} 禁言了 {who}', '{by} muted {who}'], 'ad.ug.log.unmute': ['{by} 解除了 {who} 的禁言', '{by} unmuted {who}'],
  'ad.ug.log.mute_all': ['{by} 设置了全员禁言', '{by} changed mute-everyone'],
  'ad.ug.log.promote': ['{by} 把 {who} 设为管理员', '{by} made {who} an admin'], 'ad.ug.log.demote': ['{by} 取消了 {who} 的管理员', '{by} took admin from {who}'],
  'ad.ug.log.transfer': ['{by} 把群转让给 {who}', '{by} handed the group to {who}'],
  'ad.ug.log.approve': ['{by} 同意 {who} 进群', '{by} let {who} in'], 'ad.ug.log.reject': ['{by} 拒绝了 {who} 的申请', '{by} refused {who}'],
  'ad.ug.log.link_reset': ['{by} 重置了全部邀请链接', '{by} reset every invite link'], 'ad.ug.log.link_revoke': ['{by} 停用了 {who} 的邀请链接', '{by} revoked the link of {who}'],
  'ad.ug.log.link_stop': ['{who} 的邀请链接进来太多新账号，自动暂停', 'The link of {who} let in too many new accounts and was paused'],
  'ad.ug.log.link_reopen': ['{by} 重新打开了 {who} 的邀请链接', '{by} reopened the link of {who}'],
  'ad.ug.log.edit': ['{by} 改了群资料或设置', '{by} changed the group or its settings'], 'ad.ug.log.delete': ['{by} 删除了一条消息', '{by} deleted a message'],
  'ad.ug.log.dissolve': ['{by} 解散了群', '{by} closed the group'], 'ad.ug.log.restore': ['{by} 恢复了群', '{by} restored the group'],
  'ad.ug.log.joins_off': ['停止进新人', 'Stopped taking people in'], 'ad.ug.log.joins_on': ['恢复进新人', 'Takes people in again'],
  'ad.ug.log.staff_only': ['平台暂停了群', 'The platform paused the group'], 'ad.ug.log.open_up': ['平台恢复了群', 'The platform resumed the group'],
  // the numbers (ZQ2–ZQ5, ZQ12, ZQ14, ZQ15, ZQ17, ZQ20, ZQ23–ZQ25)
  'ad.ug.r.max_members': ['一个群最多多少人', 'People a group holds'],
  'ad.ug.r.newbie_days': ['注册几天内且没下过单算新账号', 'Days an account with no order is new'],
  'ad.ug.r.newbie_groups': ['新账号最多建几个群', 'Groups a new account may make'],
  'ad.ug.r.newbie_members': ['新账号的群最多多少人', 'People in a new account\'s group'],
  'ad.ug.r.max_owned': ['一个人最多建几个群', 'Groups one customer may own'],
  'ad.ug.r.max_in': ['一个人最多同时在几个自建群', 'Own groups one customer may be in'],
  'ad.ug.r.joins_per_day': ['一个人每天最多进几个群', 'Groups a customer may join a day'],
  'ad.ug.r.admins': ['一个群最多几个管理员', 'Admins a group may have'],
  'ad.ug.r.at_all_day': ['一个群每天最多几次 @所有人', 'Times a day everyone is @-ed in a group'],
  'ad.ug.r.per_minute': ['一个人在一个群每分钟最多发几条', 'Messages a member sends a minute in a group'],
  'ad.ug.r.images_hour': ['一个人每小时最多发几张图', 'Pictures a member sends an hour'],
  'ad.ug.r.request_hours': ['进群申请等几小时没人理就过期', 'Hours a request to join waits'],
  'ad.ug.r.reject_days': ['被拒绝后几天才能再申请', 'Days before one refused may ask again'],
  'ad.ug.r.hide_from': ['多少人以上的群可以隐藏成员名单', 'People from which a group may hide its members'],
  'ad.ug.r.notify_all_max': ['多少人以下的群默认每条都提醒', 'Below this many people every message alerts'],
  'ad.ug.r.link_new_hour': ['链接刹车：一个链接 1 小时进来几个新账号就暂停', 'Brake: new accounts by one link in an hour that pause it'],
  'ad.ug.r.joins_hour': ['一个人 1 小时进了几个群后，再进要群主同意', 'Groups joined in an hour after which the next asks first'],
  'ad.ug.r.flood_groups': ['跨群刷屏：同样的内容 1 小时发到第几个群时拦下', 'Flood: the same thing is stopped at this many groups in an hour'],
  'ad.ug.r.fold_reports': ['一条消息几个人举报就折叠', 'Reporters that fold a message'],
  'ad.ug.r.stop_reports': ['一个群 7 天几个人举报就停进新人', 'Reporters in 7 days that stop new members'],
  'ad.ug.r.stop_pct': ['或者超过群人数的百分之几（取少的，最少 2 人）', 'Or more than this percent of its members (the fewer; at least 2)'],
  'ad.ug.r.block_after': ['被平台解散几个群后不能建群', 'Closed groups after which the owner makes no more'],
  'ad.ug.r.block_days': ['不能建群几天（再多解散一个就是永久）', 'For this many days (one more closed: for good)'],
  'ad.ug.r.dm_first': ['群友私聊：对方回复前最多发几条', 'Private chats: messages before the other answers'],
  'ad.ug.r.dm_new_day': ['群友私聊：新号每天最多主动找几位群友（0 = 新号不能主动找人）', 'Private chats: people a new account may write to first, a day (0 = none)'],
  'ad.ug.save': ['保存', 'Save'], 'ad.ug.saved': ['已保存', 'Saved'],
  'ad.ug.countries_h': ['每个国家单独开关：开放（能建能进）、只能进（不能新建）、关闭（不能建也不能进，已有的群只能看不能发）。',
    'A switch for each country: open (make and join), join only (no new groups), closed (neither; the groups there can be read, not written in).'],
  'ad.ug.k_country': ['国家', 'Country'], 'ad.ug.k_groups': ['自建群数', 'Own groups'], 'ad.ug.k_mode': ['自建群', 'Own groups are'],
  'ad.ug.m.open': ['开放', 'Open'], 'ad.ug.m.join_only': ['只能进', 'Join only'], 'ad.ug.m.closed': ['关闭', 'Closed'],
  'ad.ug.own_tag': ['自建群', 'Own group'],
})
