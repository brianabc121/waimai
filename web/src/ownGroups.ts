// Groups customers make themselves (docs/USER_GROUP_DESIGN.md): 自建群. One
// comes in only by a member's link or its QR (/j/<code>), never pulled in;
// its owner and up to five admins keep it. The chat itself is the customer
// group's page (groups.ts, GroupChat.vue): what differs is here. Its texts
// are ug.*.
//
// brian, 2026-12-23: links, numbers and accounts go out in these groups as
// written; nothing reads a message for them or for a swindle's words.
import { ApiError, get, patch, post, upload } from './api'
import { forever, groupError, whenShort, type GroupMe, type GroupWho } from './groups'
import { extend, intlTag, t } from './i18n'
import { shrink } from './photo'
import type { PostFace } from './posts'

export type OwnRole = 'owner' | 'admin' | 'member'
export type NotifyMode = 'all' | 'mention' | 'off'
export interface OwnTransfer { to_me: boolean; name: string; at: string }
// OwnInfo is the rest of an own group's page: what the member is in it and what its owner set
export interface OwnInfo {
  role: OwnRole; owner: GroupWho; created_at: string; max_members: number; slow_secs: number
  join_approval: boolean; members_hidden: boolean; new_see_days: number; invite_by_members: boolean; link_days: number; link_max: number
  can_invite: boolean; can_hide: boolean
  // the member's choice ('' none yet), and what none means in a group this size
  notify_mode: NotifyMode | ''; notify_default: NotifyMode; nick: string
  // for the owner and the admins: the requests waiting, the @everyone left today
  requests: number; at_all_left: number; admins: number; max_admins: number
  muted_all?: string; transfer?: OwnTransfer
  // no_join: the group takes nobody in for now, after reports or by the platform; link_stopped: the member's own link was stopped
  no_join?: 'reports' | 'platform'; link_stopped?: boolean
  // voice: the page may record voice messages
  voice?: boolean
  // a meetup's group (docs/MEETUP_DESIGN.md HZ40–HZ42): its meetup, while it is one
  meetup?: OwnMeetupInfo
}
// the meetup of a meetup's group, on the group's page: live, or keep (its host keeps it, and who does
// not stay goes at until); until, once the meetup is over; may_keep, for its host until then
export interface OwnMeetupInfo {
  id: number; code: string; title: string; state: 'live' | 'keep'; until?: string; stay?: boolean; may_keep?: boolean
  // before signing up (docs/MEETUP_GROUP_DESIGN.md HZ85, HZ86): pre_until, the reader is let go then unless they sign up;
  // pre and signed, how many are not signed up and are; to its host, asks waiting, private: its address is not for all here
  pre_until?: string; pre: number; signed: number; asks?: number; private?: boolean
}
// a grey line: create (who made the group), join (who came, by by's link), owner (who owns it now), name (by named it text)
// and of a meetup's group: meetup_keep (by keeps it), meetup_soon (it closes tomorrow), meetup_keep_soon (who does not stay goes tomorrow), meetup_kept,
// meetup_off (the meetup was called off: it closes in three days, HZ90);
// run_*: of a 商家拼单 sent to a 粉丝群 (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ23, SJ29)
export interface GroupSys {
  type: 'create' | 'join' | 'owner' | 'name' | 'meetup_keep' | 'meetup_soon' | 'meetup_keep_soon' | 'meetup_kept' | 'meetup_off'
    | 'run_closed' | 'run_failed' | 'run_cancelled' | 'run_arrived'
  by?: string; who?: string; text?: string
}
// what the "new group" page knows before anything is typed; why: gate, muted, off, closed, limit, blocked (until blocked_until, for good without)
export interface OwnQuota { why?: string; gate?: string[]; owned: number; max: number; newbie: boolean; max_members: number; need_notes: boolean; blocked_until?: string }
export interface OwnLink { code: string; expires_at?: string; max_uses: number; uses: number }
export interface OwnJoinGroup {
  name: string; intro: string; avatar?: string; faces?: PostFace[]; members: number; max: number
  days: number; fresh: boolean; owner: string; inviter: string; approval: boolean
  reported?: boolean // someone reported it this week
}
// state: ok, gone, full, closed (not in this country), paused, nojoin (takes nobody in for now), banned, member, pending (asked, waiting), wait (refused lately)
export interface OwnJoinInfo { code: string; state: string; signed_in: boolean; group?: OwnJoinGroup; group_id?: number; wait_days?: number }
export interface OwnMember {
  handle: string; name: string; avatar?: boolean; lv?: number; role: OwnRole; me?: boolean; joined_at: string; muted_until?: string; invited_by?: string; new?: boolean; link_stopped?: boolean
  // in a meetup's group (HZ85): pre, not signed up yet; pre_until, let go then (to themself and its owner only)
  pre?: boolean; pre_until?: string
}
// hidden: the group hides its members, and a plain member gets its owner and admins only
export interface OwnMembers { members: OwnMember[]; total: number; hidden: boolean; role: OwnRole }
export interface OwnBan { handle: string; name: string; avatar?: boolean; at: string }
export interface OwnRequest { id: number; who: GroupWho; note: string; inviter: string; new: boolean; at: string }
export interface OwnPatch {
  name?: string; intro?: string; notice?: string; speak?: 'all' | 'admins'; slow_secs?: number; join_approval?: boolean
  link_days?: number; link_max?: number; no_avatar?: boolean; members_hidden?: boolean; new_see_days?: number; invite_by_members?: boolean
  anyway?: boolean // the name reads like a store's, and it is meant
}

export const OWN_NAME_MAX = 30, OWN_INTRO_MAX = 200, OWN_NOTICE_MAX = 500, OWN_NOTE_MAX = 50, OWN_NICK_MAX = 20
// what the owner chooses from: a link's days (0 never ends) and people (0 any number), the pause, how long one is muted
export const LINK_DAYS = [1, 7, 30, 0] as const
export const LINK_MAX = [0, 10, 50, 100] as const
export const OWN_SLOW = [0, 10, 30, 60, 300] as const
export const OWN_MUTE = [60, 1440, 10080, -1] as const
export const OWN_MUTE_ALL = [60, 480, 1440] as const
export const OWN_SEE_DAYS = 3

const O = '/customer/own-groups'
export const ownQuota = () => get<OwnQuota>(`${O}/quota`)
export const createOwnGroup = (g: { name: string; intro: string; notes_ok?: boolean; anyway?: boolean }) => post<{ id: number }>(O, g)
export const updateOwnGroup = (id: number, p: OwnPatch) => patch(`${O}/${id}`, p)
export const ownMuteAll = (id: number, minutes: number) => post(`${O}/${id}/mute-all`, { minutes })
export const setOwnNick = (id: number, nick: string) => post(`${O}/${id}/nick`, { nick })
export const setOwnNotify = (id: number, mode: NotifyMode) => post(`/customer/groups/${id}/notify`, { mode })
export async function setOwnAvatar(id: number, file: File): Promise<string> {
  let small: Blob
  try { small = await shrink(file) } catch { throw new ApiError(0, 'BAD_IMAGE', t('grp.e.BAD_IMAGE')) }
  return (await upload<{ avatar: string }>(`${O}/${id}/avatar`, small)).avatar
}
// ownVoice keeps what was recorded for the group (a minute at most) and gives
// its token, for the message that carries it; a recording the server cannot
// read is refused in the recorder's words (rc.err_*, riderChat.ts)
export async function ownVoice(id: number, rec: Blob): Promise<{ token: string; sec: number }> {
  try { return await upload<{ token: string; sec: number }>(`${O}/${id}/voice`, rec) } catch (e) {
    const code = e instanceof ApiError ? e.code : ''
    throw code === 'VALIDATION' || code === 'FILE_TOO_LARGE' ? new ApiError(0, 'BAD_FILE', t('rc.err_BAD_FILE')) : e
  }
}
export const ownJoinInfo = (code: string) => get<OwnJoinInfo>(`/own-groups/join-info?code=${encodeURIComponent(code)}`)
export const joinOwnGroup = (code: string, note = '') => post<{ group_id?: number; already?: boolean; pending?: boolean }>(`${O}/join`, { code, note })
export const ownLink = (id: number) => get<OwnLink>(`${O}/${id}/link`)
export const resetOwnLinks = (id: number) => post(`${O}/${id}/links/reset`)
export const revokeOwnLink = (id: number, handle: string) => post(`${O}/${id}/links/revoke`, { handle })
export const reopenOwnLink = (id: number, handle: string) => post(`${O}/${id}/links/reopen`, { handle })
// reported from the page of its link, by one not in it
export const reportOwnByLink = (code: string, reason: string, note: string) => post(`${O}/report`, { code, reason, note })
export const ownMembers = (id: number) => get<OwnMembers>(`${O}/${id}/members`)
const M = (id: number, handle: string) => `${O}/${id}/members/${encodeURIComponent(handle)}`
export const setOwnRole = (id: number, handle: string, role: 'admin' | 'member') => post(`${M(id, handle)}/role`, { role })
export const muteOwnMember = (id: number, handle: string, minutes: number) => post(`${M(id, handle)}/mute`, { minutes })
export const removeOwnMember = (id: number, handle: string, ban: boolean) => post(`${M(id, handle)}/remove`, { ban })
export const ownBans = (id: number) => get<{ bans: OwnBan[] }>(`${O}/${id}/bans`)
// the group's record of the last days, for its owner and admins (§8)
export interface OwnLogLine { action: string; customer?: string; by?: string; platform: boolean; detail: Record<string, unknown> | null; at: string }
export const ownLog = (id: number) => get<{ log: OwnLogLine[]; days: number }>(`${O}/${id}/log`)
export const unbanOwnMember = (id: number, handle: string) => post(`${O}/${id}/bans/${encodeURIComponent(handle)}/unban`)
export const deleteOwnMsg = (id: number, seq: number) => post(`${O}/${id}/messages/${seq}/delete`)
export const ownRequests = (id: number) => get<{ requests: OwnRequest[] }>(`${O}/${id}/requests`)
export const decideOwnRequest = (id: number, rid: number, approve: boolean) => post(`${O}/${id}/requests/${rid}`, { approve })
export const offerOwnGroup = (id: number, handle: string) => post(`${O}/${id}/transfer`, { handle })
export const answerOwnOffer = (id: number, accept: boolean) => post(`${O}/${id}/transfer/answer`, { accept })
export const dissolveOwnGroup = (id: number) => post(`${O}/${id}/dissolve`)

// textPieces cuts a message's words at the web addresses in them, so a group
// customers made can show an address as a link (docs/USER_GROUP_DESIGN.md
// §7.3: such a group lets links through; one tapped asks before leaving the
// site, and no preview is fetched). Only http and https, and the marks that
// end a sentence are not part of the address.
export function textPieces(text: string): { t: string; url?: string }[] {
  const out: { t: string; url?: string }[] = []
  let at = 0
  for (const m of text.matchAll(/https?:\/\/[^\s<>"'`，。！？、；：（）【】《》「」]+/gi)) {
    const url = m[0].replace(/[.,!?;:)\]}]+$/, '')
    try { if (!new URL(url).hostname.includes('.')) continue } catch { continue }
    const i = m.index ?? 0
    if (i > at) out.push({ t: text.slice(at, i) })
    out.push({ t: url, url })
    at = i + url.length
  }
  if (at < text.length || !out.length) out.push({ t: text.slice(at) })
  return out
}
// openOutside asks, then opens the address in a new tab that knows nothing of this one
export function openOutside(url: string) {
  let host = url
  try { host = new URL(url).hostname } catch { return }
  if (window.confirm(t('ug.leave_site', { host }))) window.open(url, '_blank', 'noopener,noreferrer')
}

// ---- words ----
export const ownLinkUrl = (code: string) => `${location.origin}/j/${code}`
export const roleName = (r?: string) => r === 'owner' ? t('ug.owner') : r === 'admin' ? t('ug.admin') : ''
export const daysName = (n: number) => n > 0 ? t('ug.days', { n }) : t('ug.forever')
export const maxName = (n: number) => n > 0 ? t('ug.people', { n }) : t('ug.no_limit')
export const slowName = (n: number) => n <= 0 ? t('ug.off') : n < 60 ? t('ug.secs', { n }) : t('ug.mins', { n: Math.round(n / 60) })
export const muteName = (m: number) => m < 0 ? t('ug.mute_always') : m >= 1440 ? t('ug.days', { n: Math.round(m / 1440) }) : t('ug.hours', { n: Math.round(m / 60) })
export const dayOf = (at: string) => new Date(at).toLocaleDateString(intlTag(), { month: 'short', day: 'numeric' })
// sysLine is a grey line in words
export function sysLine(s?: GroupSys): string {
  if (!s) return ''
  switch (s.type) {
    case 'create': return t('ug.sys_create', { who: s.who ?? '' })
    case 'join': return s.by ? t('ug.sys_join_by', { by: s.by, who: s.who ?? '' }) : t('ug.sys_join', { who: s.who ?? '' })
    case 'owner': return t('ug.sys_owner', { who: s.who ?? '' })
    case 'name': return t('ug.sys_name', { by: s.by ?? '', name: s.text ?? '' })
    case 'meetup_keep': return t('ug.sys_mt_keep', { by: s.by ?? '' })
    case 'meetup_soon': return t('ug.sys_mt_soon')
    case 'meetup_keep_soon': return t('ug.sys_mt_keep_soon')
    case 'meetup_kept': return t('ug.sys_mt_kept')
    case 'meetup_off': return t('ug.sys_mt_off')
    // a 商家拼单 sent to the group (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ23, SJ29)
    case 'run_closed': return t('ug.sys_run_closed', { n: Number(s.text) || 0 })
    case 'run_failed': return t('ug.sys_run_failed')
    case 'run_cancelled': return t('ug.sys_run_cancelled')
    case 'run_arrived': return t('ug.sys_run_arrived', { place: s.text ?? '' })
  }
  return ''
}
// the settings an "edit" line of the record names, by what the settings page calls them
const LOG_FIELDS: Record<string, string> = {
  name: 'ug.name', intro: 'ug.intro', notice: 'ug.notice', avatar: 'ug.log.f.avatar', speak: 'ug.speak', slow_secs: 'ug.slow', join_approval: 'ug.approval',
  link_days: 'ug.log.f.link_days', link_max: 'ug.log.f.link_max', members_hidden: 'ug.hide_members', new_see_days: 'ug.log.f.see', invite_by_members: 'ug.members_invite',
}
// the language's own way to write a list, where the browser knows it
type ListFormat = new (tag: string, o: { style: string; type: string }) => { format(list: string[]): string }
const listOf = (names: string[]) => {
  try { return new (Intl as unknown as { ListFormat: ListFormat }).ListFormat(intlTag(), { style: 'narrow', type: 'unit' }).format(names) } catch { return names.join(', ') }
}
const spanName = (m: number) => m > 0 && m < 60 ? t('ug.mins', { n: m }) : muteName(m)
// ownLogLine is a line of a group's record in words
export function ownLogLine(l: OwnLogLine): string {
  const who = l.customer || t('ug.log.gone'), by = l.platform ? t('ug.log.platform') : l.by || t('ug.log.gone')
  const d = l.detail ?? {}, mins = Number(d.minutes ?? 0)
  switch (l.action) {
    case 'join': return l.by ? t('ug.log.join_by', { who, by: l.by }) : t('ug.log.join', { who })
    case 'mute': return t('ug.log.mute', { by, who, t: spanName(mins) })
    case 'mute_all': return mins ? t('ug.log.mute_all_on', { by, t: spanName(mins) }) : t('ug.log.mute_all_off', { by })
    case 'transfer': return d.why ? t('ug.log.transfer_auto', { who }) : t('ug.log.transfer', { by, who })
    case 'edit': return t('ug.log.edit', { by, what: listOf((Array.isArray(d.fields) ? d.fields as string[] : []).map(f => t(LOG_FIELDS[f] ?? 'ug.settings'))) })
    case 'joins_off': return t(d.how === 'platform' ? 'ug.log.joins_off_platform' : 'ug.log.joins_off')
    case 'dissolve': return d.how === 'owner' || d.how === 'platform' ? t('ug.log.dissolve', { by }) : t('ug.log.dissolve_auto')
  }
  const key = 'ug.log.' + l.action, s = t(key, { who, by })
  return s === key ? l.action : s
}
// ownWhy says why a member cannot speak now, in a group customers made
export function ownWhy(me: GroupMe): string {
  const w = me.why ?? ''
  if (!w) return ''
  if (w === 'all_muted') return me.until && !forever(me.until) ? t('ug.why_all_muted', { t: whenShort(me.until) }) : t('ug.why_all_muted_forever')
  if (w === 'country_closed') return me.until ? t('ug.why_country_until', { d: dayOf(me.until) }) : t('ug.e.GROUPS_CLOSED')
  if (w === 'admins' || w === 'platform') return t('ug.why_' + w)
  if ((w === 'muted' || w === 'community_muted') && me.until && !forever(me.until)) return t('grp.why.' + w, { t: whenShort(me.until) })
  if (w === 'muted' || w === 'community_muted') return t('grp.why.' + w + '_forever')
  return t('grp.why.' + w)
}
// blockedLine: one whose groups the platform closed makes none until a day, or for good
export const blockedLine = (until?: string) => until
  ? t('ug.new_blocked', { d: new Date(until).toLocaleDateString(intlTag(), { year: 'numeric', month: 'short', day: 'numeric' }) }) : t('ug.new_blocked_forever')
// ownError says plainly what stopped something in a group customers made
export function ownError(e: unknown): string {
  if (e instanceof ApiError) {
    const d = (e.details ?? {}) as Record<string, any>
    if (e.code === 'GROUP_CANT_SPEAK') return ownWhy({ why: d.why, until: d.forever ? '9999-12-31T00:00:00Z' : d.until } as GroupMe)
    if (e.code === 'DAILY_LIMIT' && d.what === 'at_all') return t('ug.e.at_all', { n: d.limit ?? 0 })
    if (e.code === 'DAILY_LIMIT' && (d.what === 'joins' || d.what === 'join_requests')) return t('ug.e.joins')
    if (e.code === 'DAILY_LIMIT' && d.what === 'group_images') return t('ug.e.images')
    if (e.code === 'OWN_GROUP_LIMIT') return t(d.newbie ? 'ug.e.limit_new' : 'ug.e.limit', { n: d.limit ?? 0 })
    if (e.code === 'JOIN_WAIT') return t('ug.e.JOIN_WAIT', { n: d.days ?? 1 })
    if (e.code === 'ADMIN_LIMIT') return t('ug.e.ADMIN_LIMIT', { n: d.limit ?? 5 })
    if (e.code === 'GROUP_TOO_SMALL') return t('ug.e.GROUP_TOO_SMALL', { n: d.from ?? 50 })
    if (e.code === 'GROUP_BLOCKED') return blockedLine(d.until)
    const key = 'ug.e.' + e.code, s = t(key)
    if (s !== key) return s
  }
  return groupError(e)
}

// ---- the invitation's picture: the group, its QR and until when it lets people in ----
export interface InviteCard { name: string; line: string; link: string; until: string }
const RED = '#a02c20', CREAM = '#fbf3e6', INK = '#3b1d14'
const FONT = '"PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans SC", system-ui, "Noto Sans Myanmar", "Noto Sans Khmer", sans-serif'
// the QR's library comes with the invitation's page, not with every page that says a group's words
export async function inviteQR(link: string, side = 440): Promise<string> {
  const QRCode = (await import('qrcode')).default
  return QRCode.toDataURL(link, { width: side, margin: 1, color: { dark: INK, light: '#ffffff' } })
}
export async function drawInvite(p: InviteCard): Promise<string> {
  const w = 720, side = 440, top = 250, h = top + side + 170
  const qr = new Image()
  qr.src = await inviteQR(p.link, side)
  await qr.decode()
  const cv = document.createElement('canvas')
  cv.width = w; cv.height = h
  const c = cv.getContext('2d')!
  c.textAlign = 'center'; c.textBaseline = 'middle'
  c.direction = document.documentElement.dir === 'rtl' ? 'rtl' : 'ltr'
  c.fillStyle = CREAM; c.fillRect(0, 0, w, h)
  c.fillStyle = RED; c.fillRect(0, 0, w, 190)
  const line = (text: string, y: number, px: number, weight: number) => {
    let size = px
    for (; size > 14; size -= 2) { c.font = `${weight} ${size}px ${FONT}`; if (c.measureText(text).width <= w - 80) break }
    c.fillText(text, w / 2, y, w - 80)
  }
  c.fillStyle = '#fff'; line(p.name, 80, 42, 700)
  c.fillStyle = '#f4cf73'; line(p.line, 140, 24, 500)
  c.fillStyle = '#fff'; c.beginPath(); c.roundRect((w - side) / 2 - 22, top - 22, side + 44, side + 44, 24); c.fill()
  c.drawImage(qr, (w - side) / 2, top, side, side)
  c.fillStyle = INK; line(t('ug.inv_scan'), top + side + 66, 28, 600)
  c.fillStyle = '#8a6a55'; line(p.until, top + side + 114, 22, 400)
  return cv.toDataURL('image/png')
}

extend({
  'ug.tag': ['群聊', 'Group chat'],
  'ug.plus': ['新建', 'New'],
  'ug.new_title': ['新建群聊', 'New group'],
  'ug.new_sub': ['自己建群，发链接给朋友', 'Make a group, send friends the link'],
  'ug.name': ['群名称', 'Group name'],
  'ug.name_ph': ['比如：周五同事饭搭子', 'e.g. Friday lunch crew'],
  'ug.name_hint': ['不能用“官方、客服、平台、河马”这类词；群名像店铺的会先问你一次，免得群友误会', 'Words like “official”, “support”, “platform” or “Hippo” cannot be used. If the name reads like a store’s, you are asked once first'],
  'ug.intro': ['群介绍', 'About'],
  'ug.intro_ph': ['说说这个群是做什么的', 'What is this group for?'],
  'ug.optional': ['可以不写', 'Optional'],
  'ug.new_size': ['这个群最多 {n} 人；你已建 {owned} 个群，最多能建 {max} 个', 'Up to {n} members. You have made {owned} of the {max} groups you may have'],
  'ug.new_size_new': ['新账号先建 {max} 个群、最多 {n} 人；账号用久一点或下过单后放开', 'A new account can make {max} group of up to {n} members, and more once it is older or has ordered'],
  'ug.create': ['建群', 'Create group'],
  'ug.no_pull': ['谁也不能把别人拉进群。把邀请链接或二维码发给朋友，他们自己点“加入”', 'Nobody can be added by someone else. Send friends the link or the QR code and they join themselves'],
  'ug.notes_title': ['群主须知', 'Before you own a group'],
  'ug.notes_1': ['你是群主，要管好自己的群：有人发广告、骗人，你可以删消息、禁言、移出', 'As the owner you keep the group in order: you can delete messages, mute or remove anyone who spams or cheats'],
  'ug.notes_2': ['群被举报属实，平台会暂停或解散这个群', 'If reports about the group prove true, the platform pauses or closes it'],
  'ug.notes_3': ['你建的群被平台解散 2 次，30 天内不能再建群', 'If the platform closes two of your groups, you cannot make another for 30 days'],
  'ug.notes_ok': ['我知道了，建群', 'Got it, create the group'],
  'ug.new_muted': ['你在社区被禁言，暂时不能建群', 'You are muted in the community and cannot make a group for now'],
  'ug.new_off': ['你的社区发言已被关闭，不能建群', 'Your community posting is off, so you cannot make a group'],
  'ug.like_brand': ['群名和“{brand}”很像，群友可能以为是店铺的群。仍然用这个名字？', 'The name reads like “{brand}”. Members may take it for the store’s group. Use it anyway?'],
  'ug.owner': ['群主', 'Owner'],
  'ug.admin': ['管理员', 'Admin'],
  'ug.you_owner': ['你是群主', 'You are the owner'],
  'ug.everyone': ['所有人', 'everyone'],
  'ug.mate': ['群友', 'In this group'],
  'ug.days': ['{n} 天', '{n, plural, one {# day} other {# days}}'],
  'ug.hours': ['{n} 小时', '{n, plural, one {# hour} other {# hours}}'],
  'ug.mins': ['{n} 分钟', '{n} min'],
  'ug.secs': ['{n} 秒', '{n} s'],
  'ug.people': ['{n} 人', '{n} people'],
  'ug.forever': ['长期有效', 'No end date'],
  'ug.no_limit': ['不限人数', 'Any number'],
  'ug.off': ['关', 'Off'],
  'ug.none': ['暂无', 'None'],
  'ug.choose': ['选择', 'Choose'],
  'ug.newbie': ['新号', 'New account'],
  'ug.sys_create': ['{who} 创建了群聊', '{who} made the group'],
  'ug.sys_join': ['{who} 加入了群聊', '{who} joined'],
  'ug.sys_join_by': ['{by} 邀请 {who} 加入了群聊', '{who} joined by {by}’s invitation'],
  'ug.sys_owner': ['{who} 成为新群主', '{who} is the owner now'],
  'ug.sys_run_closed': ['拼单已截单 · {n} 单，到点一起做、一起送', 'The group order closed with {n} orders: all are made and sent together'],
  'ug.sys_run_failed': ['拼单没凑够，这次取消了', 'The group order did not come together: it is off'],
  'ug.sys_run_cancelled': ['这次拼单取消了', 'This group order is off'],
  'ug.sys_run_arrived': ['拼单送到 {place} 了，凭取餐号来拿', 'The group order is at {place}: come with your number'],
  'ug.sys_name': ['{by} 把群名改为“{name}”', '{by} named the group “{name}”'],
  'ug.sys_mt_keep': ['{by} 想留下这个群，要留下的请点上面的“留下”', '{by} keeps the group: tap “Stay” above to stay'],
  'ug.sys_mt_soon': ['活动结束快 7 天了，这个群明天解散', 'The event was almost a week ago: the group closes tomorrow'],
  'ug.sys_mt_keep_soon': ['明天起群里只留下点了“留下”的人', 'From tomorrow only those who stay are in the group'],
  'ug.sys_mt_kept': ['这个群留下了，现在是普通的群', 'The group is kept: it is an ordinary group now'],
  'ug.mt.bar': ['活动群 · {title}', 'Event group · {title}'],
  'ug.mt.live': ['报名去的人自动进群，活动结束 7 天后解散', 'Those going are in it; it closes 7 days after the event'],
  'ug.mt.until': ['这个群 {day} 解散', 'The group closes on {day}'],
  'ug.mt.ask': ['群主想留下这个群，你要留下吗？没点“留下”的 {day} 退出', 'The owner keeps the group. Will you stay? Who does not by {day} leaves'],
  'ug.mt.stay': ['留下', 'Stay'],
  'ug.mt.go': ['不了', 'No thanks'],
  'ug.mt.go_ok': ['退出这个群？', 'Leave the group?'],
  'ug.mt.staying': ['你会留下。{day} 以后它是普通的群', 'You stay. After {day} it is an ordinary group'],
  'ug.mt.kept': ['你留下了这个群，点了“留下”的群友 {day} 以后还在', 'You keep the group: members who stay are still in after {day}'],
  'ug.mt.keep': ['留下这个群', 'Keep the group'],
  // before signing up (docs/MEETUP_GROUP_DESIGN.md HZ83–HZ86, HZ90)
  'ug.sys_mt_off': ['活动取消了，这个群 3 天后解散', 'The event was called off: the group closes in 3 days'],
  'ug.mt.pre': ['{left} · 报名后留在群里', '{left} · sign up to stay'],
  'ug.mt.pre_sub': ['到{until}没报名会自动移出', 'Not signed up by {until}, you are let go'],
  'ug.mt.pre_line': ['{until}前报名就能留在群里，不然会自动移出 · 只有你看得到这一条', 'Sign up before {until} to stay in the group, else you are let go · only you see this'],
  'ug.mt.pre_go': ['报名', 'Sign up'],
  'ug.mt.host': ['{pre} 人还没报名 · {asks} 人申请进群', '{pre} not signed up · {asks} asking to join'],
  'ug.mt.host_go': ['管理', 'Manage'],
  'ug.mt.private': ['群里有人还没报名，详细地址别发在群里，报了名的人在活动页能看到', 'Some here have not signed up: keep the address out of the group; those going see it on the event page'],
  'ug.mt.signed': ['已报名 {n}', 'Going {n}'], 'ug.mt.pre_n': ['还没报名 {n}', 'Not signed up {n}'],
  'ug.mt.signed_note': ['报名的人一直在群里', 'Those going stay in the group'],
  'ug.mt.pre_note': ['剩多少时间只有群主和自己看得到', 'Only the owner and each one see the time left'],
  'ug.mt.pre_tag': ['还没报名', 'Not signed up'],
  'ug.why_admins': ['现在只有群主和管理员可以发言', 'Only the owner and admins can speak now'],
  'ug.why_all_muted': ['全员禁言中，到 {t}', 'Everyone is muted until {t}'],
  'ug.why_all_muted_forever': ['全员禁言中', 'Everyone is muted for now'],
  'ug.why_platform': ['平台暂停了这个群的发言', 'The platform has paused this group'],
  'ug.e.at_all': ['今天的 @所有人 用完了（每天 {n} 次）', 'No @everyone left today ({n} a day)'],
  'ug.e.joins': ['今天进群或申请太多了，明天再来', 'Too many joins or requests today. Try again tomorrow'],
  'ug.e.images': ['图片发得太多了，过一会儿再发', 'Too many pictures. Try again in a while'],
  'ug.e.limit': ['你最多能建 {n} 个群，先解散一个', 'You can have {n} groups of your own. Close one first'],
  'ug.e.limit_new': ['新账号先建 {n} 个群；账号用久一点或下过单后放开', 'A new account can make {n} group for now, and more once it is older or has ordered'],
  'ug.e.JOIN_WAIT': ['你最近申请过这个群，{n} 天后再试', 'You asked to join lately. Try again in {n} days'],
  'ug.e.ADMIN_LIMIT': ['最多设 {n} 个管理员', 'A group has at most {n} admins'],
  'ug.e.GROUP_TOO_SMALL': ['满 {n} 人的群才能隐藏成员名单', 'Only a group of {n} or more can hide its members'],
  'ug.e.GROUPS_CLOSED': ['当地暂不开放顾客自己建的群', 'Groups made by customers are not open here'],
  'ug.e.GROUP_BANNED': ['你不能加入这个群', 'You cannot join this group'],
  'ug.e.GROUP_FULL': ['群满了', 'The group is full'],
  'ug.e.GROUP_PAUSED': ['平台暂停了这个群，暂时不能进人', 'The platform has paused this group. Nobody can join for now'],
  'ug.e.THEY_BANNED': ['这个人在这个群的黑名单里，先移出黑名单', 'They are blocked from this group. Unblock them first'],
  'ug.e.IMAGE_UNREAD': ['图片暂时没法检查，过一会儿再发', 'The picture cannot be checked right now. Try again in a while'],
  'ug.e.LINK_GONE': ['这个邀请链接失效了，请让群友再发一个', 'This invitation no longer works. Ask a member for a new one'],
  'ug.e.INVITE_OFF': ['这个群只有群主和管理员可以邀请', 'Only the owner and admins invite to this group'],
  'ug.e.NAME_RESERVED': ['群名里不能有“官方、客服、平台、河马”这类词', 'A group’s name cannot have words like “official”, “support”, “platform” or “Hippo”'],
  'ug.e.THEY_TOO_MANY': ['对方加入的群太多了', 'They are in too many groups now'],
  'ug.e.OWNER_ONLY': ['只有群主能这样做', 'Only the owner can do this'],
  'ug.e.ADMIN_ONLY': ['只有群主和管理员能这样做', 'Only the owner and admins can do this'],
  'ug.e.OUTRANKED': ['管理员不能管群主和别的管理员', 'An admin cannot do this to the owner or another admin'],
  'ug.e.OWNER_LEAVE': ['群主要先转让群，或者解散群', 'Hand the group over or close it first'],
  'ug.e.OWN_REPORT_LATER': ['这类群的举报还没开放', 'Reports of these groups are not open yet'],
  'ug.settings': ['群设置', 'Group settings'],
  'ug.del_msg': ['删除消息', 'Delete message'],
  'ug.del_msg_confirm': ['删除这条消息？群里所有人都不再看到', 'Delete this message? Nobody in the group will see it'],
  'ug.at_member': ['群友', 'A member'],
  'ug.at_title': ['选择要 @ 的人', 'Who to @'],
  'ug.at_search': ['搜群昵称', 'Search names'],
  'ug.at_all_left': ['今天还能用 {n} 次', '{n} left today'],
  'ug.at_hidden': ['群主隐藏了成员名单，只能 @ 群主和管理员', 'The owner hides the members, so only the owner and admins can be @-ed'],
  'ug.manage_member': ['管理这位群友', 'Manage this member'],
  'ug.history_none': ['进群前的消息看不到', 'Messages from before you joined are not shown'],
  'ug.slow_tip': ['本群慢速 {n} 秒：每人每 {n} 秒发一条，群主和管理员不受限', 'Slow mode {n}s: each member sends one message every {n} seconds; the owner and admins are not limited'],
  'ug.leave_site': ['要打开站外的网页吗？\n{host}', 'Open this page outside the site?\n{host}'],
  // reports, the brakes and the platform's hand (§9, §10)
  'ug.folded': ['这条消息被举报了，等平台处理', 'This message was reported and waits for the platform'],
  'ug.join_reported': ['最近有人举报这个群，进群前请多留意。', 'This group was reported lately. Take care before you join.'],
  'ug.e.GROUP_NO_JOIN': ['这个群暂时不进新人', 'This group is not taking new members for now'],
  'ug.e.LINK_STOPPED': ['你的邀请链接被暂停了：一小时内从这个链接进来的新账号太多。请群主或管理员重新打开。', 'Your invite link was paused: too many new accounts joined by it within an hour. Ask the owner or an admin to reopen it.'],
  'ug.e.GROUP_FLOOD': ['同样的内容你刚发到好几个群了，过一会儿再发', 'You just sent the same thing to several groups. Try again later.'],
  'ug.new_blocked': ['你建的群被平台解散过，{d} 之前不能建群。觉得处理错了，可以在“社区记录”里申诉。', 'Groups you made were closed by the platform. You cannot make a group before {d}. If that was wrong, appeal in your community record.'],
  'ug.new_blocked_forever': ['你现在不能建群。觉得处理错了，可以在“社区记录”里申诉。', 'You cannot make groups now. If that was wrong, appeal in your community record.'],
  'ug.nojoin_reports': ['最近举报这个群的人比较多，平台看过之前先不进新人。群里照常聊。', 'Several people reported this group lately. It takes no new members until the platform has looked. The chat goes on as usual.'],
  'ug.nojoin_platform': ['平台暂停了这个群进新人。群里照常聊。', 'The platform has paused new members for this group. The chat goes on as usual.'],
  'ug.link_stopped_tag': ['链接已暂停', 'Link paused'],
  'ug.link_reopen': ['重新打开 TA 的邀请链接', 'Reopen their invite link'],
  'ug.link_reopen_done': ['已重新打开，TA 可以再邀请人了', 'Reopened. They can invite again.'],
  'ug.report_login': ['登录后才能举报', 'Sign in to report'],
  'ug.own_tip': ['这是顾客自己建的群，不要转账，不要轻信“投资赚钱”“兼职刷单”', 'This group was made by customers. Do not send money, and beware of “easy money” offers'],
  'ug.req_bar': ['{n} 人申请进群，点这里处理', '{n} asking to join. Tap to answer'],
  'ug.offer_to_me': ['{name} 想把群主转让给你', '{name} offers you this group'],
  'ug.offer_yes': ['接受', 'Accept'],
  'ug.offer_no': ['不接受', 'Decline'],
  'ug.offer_wait': ['等 {name} 接受转让', 'Waiting for {name} to accept'],
  'ug.offer_back': ['撤回', 'Take back'],
  'ug.offer_confirm': ['接受后你就是群主，要管好这个群。确定接受？', 'Once you accept you own the group and keep it in order. Accept?'],
  'ug.row_requests': ['[{n} 人申请]', '[{n} asking]'],
  'ug.invite': ['邀请群友', 'Invite'],
  'ug.inv_new': ['群建好了。把链接或二维码发给朋友，他们自己点“加入”', 'The group is ready. Send friends the link or the QR code and they join themselves'],
  'ug.inv_scan': ['用手机相机或微信扫一扫，加入群聊', 'Scan with a phone camera or WeChat to join'],
  'ug.inv_until': ['{d} 前有效', 'Works until {d}'],
  'ug.inv_uses': ['已进 {n} / {max} 人', '{n} of {max} joined'],
  'ug.inv_share': ['分享到…', 'Share…'],
  'ug.inv_words': ['点链接加入群聊「{group}」', 'Open the link to join “{group}”'],
  'ug.inv_note': ['这是你自己的链接：群主能看到谁是你邀请的。谁也不能把别人拉进群', 'This link is yours: the owner sees whom you invited. Nobody can be added by someone else'],
  'ug.link_set': ['链接设置', 'Link settings'],
  'ug.link_days': ['有效期', 'Valid for'],
  'ug.link_max': ['人数上限', 'People per link'],
  'ug.approval': ['进群要审批', 'Ask before joining'],
  'ug.approval_h': ['打开后，点链接的人先申请，群主或管理员同意才进', 'When on, people ask first and come in once the owner or an admin agrees'],
  'ug.approval_off': ['没开审批', 'Not asked'],
  'ug.members_invite': ['群友可以邀请', 'Members can invite'],
  'ug.members_invite_h': ['群友拿到的是自己的链接，你能看到谁邀请的', 'Each member gets a link of their own, so you see who invited whom'],
  'ug.reset': ['重置全部链接', 'Reset all links'],
  'ug.reset_confirm': ['重置后，这个群所有人发出去的旧链接和二维码都失效。确定？', 'Every link and QR code of this group given out so far stops working. Reset?'],
  'ug.reset_done': ['已重置，旧链接都失效了', 'Reset. The old links no longer work'],
  'ug.link_set_note': ['只有群主和管理员能改。改了对已经发出去的链接也生效', 'Only the owner and admins change these. A change also applies to links already given out'],
  'ug.my_link': ['我的链接', 'My link'],
  'ug.join': ['加入群聊', 'Join group'],
  'ug.join_ask': ['申请加入', 'Ask to join'],
  'ug.join_ask_h': ['群主同意后才能进', 'The owner must agree'],
  'ug.join_note_ph': ['写一句话，让群主知道你是谁（{n} 字内）', 'Say who you are in a line ({n} characters at most)'],
  'ug.join_note': ['进群后能看到群公告。群友可以私聊你（在“隐私设置”里能关掉），但看不到你的手机号', 'Inside you see the group’s notice. Group mates can message you privately (you can turn that off in Privacy) but never see your number'],
  'ug.join_days': ['建群 {n} 天', 'Made {n, plural, one {# day} other {# days}} ago'],
  'ug.join_fresh': ['建群不到 1 天', 'Made less than a day ago'],
  'ug.join_inviter': ['邀请你的人', 'Invited by'],
  'ug.join_warn': ['这是顾客自己建的群，不是商家或河马平台的群。不要在群里转账，不要相信“投资赚钱”“兼职刷单”', 'Customers made this group; it is not a store’s or the platform’s. Do not send money in it, and do not trust “easy money” offers'],
  'ug.join_warn_fresh': ['这个群刚建。', 'This group was only just made.'],
  'ug.join_pending': ['已申请，等群主或管理员同意。同意后会通知你', 'You asked. You will be told when the owner or an admin agrees'],
  'ug.go_home': ['回首页', 'Home'],
  'ug.edit_face': ['改名称、头像', 'Name and picture'],
  'ug.see_all': ['查看全部 {n} 人', 'All {n} members'],
  'ug.notice': ['群公告', 'Notice'],
  'ug.notice_none_admin': ['还没有，点这里写', 'None yet. Tap to write'],
  'ug.notice_ph': ['写给全群的话，会一直显示在聊天顶部', 'A note to everyone, kept at the top of the chat'],
  'ug.requests': ['进群申请', 'Join requests'],
  'ug.admins': ['管理员', 'Admins'],
  'ug.sec_keep': ['管理', 'Manage'],
  'ug.sec_mine': ['我在这个群', 'Me in this group'],
  'ug.speak': ['谁能说话', 'Who can speak'],
  'ug.speak_all': ['所有人', 'Everyone'],
  'ug.speak_admins': ['只有群主和管理员', 'Owner and admins only'],
  'ug.slow': ['慢速', 'Slow mode'],
  'ug.mute_all': ['全员禁言', 'Mute everyone'],
  'ug.mute_all_end': ['解除', 'End now'],
  'ug.muted_all_until': ['到 {t}', 'Until {t}'],
  'ug.see_days': ['新人能看最近 {n} 天', 'Newcomers see the last {n} days'],
  'ug.see_days_h': ['关着：新人只看到公告，看不到进群前的聊天', 'Off: newcomers see the notice only, nothing said before they joined'],
  'ug.hide_members': ['隐藏成员名单', 'Hide the members'],
  'ug.hide_members_h': ['打开后，普通群友只看到群主和管理员', 'When on, members see only the owner and admins'],
  'ug.hide_members_small': ['人多的群才能开', 'Only for a larger group'],
  'ug.transfer': ['转让群主', 'Hand the group over'],
  'ug.nick': ['我在本群的昵称', 'My name in this group'],
  'ug.nick_h': ['只在这个群里显示；留空就用你的社区昵称', 'Shown in this group only. Leave empty to use your community name'],
  'ug.notify': ['消息提醒', 'Notifications'],
  'ug.notify_all': ['每条', 'All'],
  'ug.notify_mention': ['只推 @我', 'Mentions'],
  'ug.notify_off': ['免打扰', 'Off'],
  'ug.notify_h_small': ['人少的群默认每条都提醒', 'A small group tells you about every message unless you change it'],
  'ug.notify_h_big': ['人多的群默认只提醒 @你 的消息', 'A large group tells you only when you are @-ed unless you change it'],
  'ug.hidden_one': ['你不看 {name} 的消息', 'You hide messages from {name}'],
  'ug.leave': ['退出群聊', 'Leave group'],
  'ug.leave_confirm': ['退出这个群？群里不会提示，你也看不到这个群了', 'Leave this group? Nobody is told, and you will no longer see it'],
  'ug.leave_note': ['退群不会在群里提示，只有群主和管理员看得到。', 'Leaving is not announced in the group; only the owner and admins can tell.'],
  'ug.owner_leave_note': ['群主要先转让才能退群。解散后所有人不能再发言，聊天记录只能再看一段时间。', 'The owner hands the group over before leaving. After closing, nobody can speak and the chat can be read only for a while longer.'],
  'ug.dissolve': ['解散群聊', 'Close the group'],
  'ug.dissolve_confirm': ['解散「{name}」？所有人马上不能再发言，这一步不能撤销', 'Close “{name}”? Nobody can speak in it any more, and this cannot be undone'],
  'ug.avatar_pick': ['上传头像', 'Upload a picture'],
  'ug.avatar_faces': ['改回群友头像拼图', 'Use members’ pictures'],
  'ug.avatar_h': ['不上传就用群友头像拼成。上传的头像要先过图片检查', 'Without one, the picture is made from members’ pictures. An upload is checked first'],
  'ug.members': ['群成员', 'Members'],
  'ug.members_n': ['共 {n} 人', '{n} members'],
  'ug.members_hidden_note': ['群主隐藏了成员名单，你只能看到群主和管理员', 'The owner hides the members; you see only the owner and admins'],
  'ug.made_on': ['{d} 建群', 'Made the group on {d}'],
  'ug.joined_on': ['{d} 进群', 'Joined on {d}'],
  'ug.invited_by': ['{name} 邀请，{d} 进群', 'Invited by {name}, joined on {d}'],
  'ug.muted_until': ['禁言到 {t}', 'Muted until {t}'],
  'ug.muted_always': ['一直禁言', 'Muted for good'],
  'ug.admin_on': ['设为管理员', 'Make admin'],
  'ug.admin_off': ['取消管理员', 'Remove as admin'],
  'ug.mute': ['禁言', 'Mute'],
  'ug.mute_always': ['一直', 'For good'],
  'ug.unmute': ['解除禁言', 'Unmute'],
  'ug.mute_done': ['已禁言', 'Muted'],
  'ug.unmute_done': ['已解除禁言', 'Unmuted'],
  'ug.revoke': ['作废 TA 的邀请链接', 'Cancel their invitation link'],
  'ug.revoke_done': ['TA 的邀请链接已作废', 'Their link no longer works'],
  'ug.remove': ['移出群聊', 'Remove from group'],
  'ug.remove_h': ['以后还能通过链接再进来', 'They can come back with a link'],
  'ug.remove_confirm': ['把 {name} 移出群聊？', 'Remove {name} from the group?'],
  'ug.remove_done': ['已移出', 'Removed'],
  'ug.ban': ['移出并拉黑', 'Remove and block'],
  'ug.ban_h': ['以后不能再进这个群', 'They cannot join this group again'],
  'ug.ban_confirm': ['把 {name} 移出并拉黑？TA 不能再进这个群', 'Remove and block {name}? They cannot join this group again'],
  'ug.ban_done': ['已移出并拉黑', 'Removed and blocked'],
  'ug.bans': ['黑名单', 'Blocked'],
  'ug.unban': ['移出黑名单', 'Unblock'],
  'ug.unban_done': ['已移出黑名单', 'Unblocked'],
  'ug.transfer_to': ['把群主转让给 TA', 'Hand the group to them'],
  'ug.transfer_pick': ['选一位群友，把群主转让给 TA。对方接受后才生效', 'Pick a member to hand the group to. It takes effect once they accept'],
  'ug.transfer_confirm': ['把群主转让给 {name}？对方接受后，你变成普通群友', 'Hand the group to {name}? Once they accept, you become an ordinary member'],
  'ug.req_n': ['{n} 人申请进群', '{n} asking to join'],
  'ug.req_expire': ['太久没处理的申请会自动过期', 'Requests left too long expire by themselves'],
  'ug.req_by': ['{name} 邀请', 'Invited by {name}'],
  'ug.req_yes': ['同意', 'Accept'],
  'ug.req_refuse': ['拒绝', 'Refuse'],
  'ug.req_in': ['已同意，对方已进群', 'Accepted. They are in the group'],
  'ug.req_no': ['已拒绝', 'Refused'],
  'ug.req_none': ['没有待处理的申请', 'No requests waiting'],
  'ug.req_note': ['拒绝不会通知对方，对方过几天才能再申请。', 'A refusal is not sent to them, and they can ask again only after some days.'],
  'ug.log.title': ['管理日志', 'Group record'],
  'ug.log.hint': ['最近 {n} 天：谁进谁出、谁被禁言或移出、删了哪些消息、改了哪些设置。只有群主和管理员看得到', 'The last {n} days: who came and went, who was muted or removed, which messages were deleted and which settings changed. Only the owner and admins see this'],
  'ug.log.none': ['最近 {n} 天没有记录', 'Nothing in the last {n} days'],
  'ug.log.platform': ['平台', 'The platform'],
  'ug.log.gone': ['已不在的用户', 'Someone no longer here'],
  'ug.log.own_create': ['{by} 建了群', '{by} made the group'],
  'ug.log.join': ['{who} 进群', '{who} joined'],
  'ug.log.join_by': ['{who} 通过 {by} 的邀请链接进群', '{who} joined by the invite link of {by}'],
  'ug.log.leave': ['{who} 退出了群', '{who} left'],
  'ug.log.remove': ['{by} 把 {who} 移出了群', '{by} removed {who}'],
  'ug.log.ban': ['{by} 把 {who} 移出并拉黑', '{by} removed and banned {who}'],
  'ug.log.unban': ['{by} 取消了对 {who} 的拉黑', '{by} unbanned {who}'],
  'ug.log.mute': ['{by} 禁言了 {who}（{t}）', '{by} muted {who} ({t})'],
  'ug.log.unmute': ['{by} 解除了 {who} 的禁言', '{by} unmuted {who}'],
  'ug.log.mute_all_on': ['{by} 开了全员禁言（{t}）', '{by} muted everyone ({t})'],
  'ug.log.mute_all_off': ['{by} 解除了全员禁言', '{by} lifted mute-everyone'],
  'ug.log.promote': ['{by} 把 {who} 设为管理员', '{by} made {who} an admin'],
  'ug.log.demote': ['{by} 取消了 {who} 的管理员', '{by} took admin from {who}'],
  'ug.log.transfer': ['{by} 把群主转让给了 {who}', '{by} handed the group to {who}'],
  'ug.log.transfer_auto': ['原群主不能再管理这个群，群主自动交给了 {who}', 'The owner could no longer look after the group, so it went to {who}'],
  'ug.log.approve': ['{by} 同意 {who} 进群', '{by} let {who} in'],
  'ug.log.reject': ['{by} 没同意 {who} 的进群申请', '{by} refused {who}'],
  'ug.log.link_reset': ['{by} 重置了全部邀请链接', '{by} reset every invite link'],
  'ug.log.link_revoke': ['{by} 停用了 {who} 的邀请链接', '{by} revoked the invite link of {who}'],
  'ug.log.link_stop': ['{who} 的邀请链接短时间进来太多新账号，已自动暂停', 'The invite link of {who} let in too many new accounts in a short time and was paused'],
  'ug.log.link_reopen': ['{by} 重新打开了 {who} 的邀请链接', '{by} reopened the invite link of {who}'],
  'ug.log.edit': ['{by} 改了：{what}', '{by} changed: {what}'],
  'ug.log.delete': ['{by} 删除了 {who} 的一条消息', '{by} deleted a message of {who}'],
  'ug.log.dissolve': ['{by} 解散了群', '{by} closed the group'],
  'ug.log.dissolve_auto': ['群自动解散了', 'The group was closed automatically'],
  'ug.log.restore': ['平台恢复了群', 'The platform restored the group'],
  'ug.log.joins_off': ['举报的人比较多，暂时不进新人', 'After several reports, the group stopped taking new members'],
  'ug.log.joins_off_platform': ['平台暂停了进新人', 'The platform paused new members'],
  'ug.log.joins_on': ['恢复进新人', 'The group takes new members again'],
  'ug.log.staff_only': ['平台暂停了群', 'The platform paused the group'],
  'ug.log.open_up': ['平台解除了暂停', 'The platform lifted the pause'],
  'ug.log.f.avatar': ['群头像', 'Picture'],
  'ug.log.f.link_days': ['链接有效期', 'Link validity'],
  'ug.log.f.link_max': ['链接人数上限', 'Link member limit'],
  'ug.log.f.see': ['新人看历史消息', 'History for new members'],
  'ug.why_country_until': ['当地不再开放顾客自己建的群：这个群现在只能看，{d} 解散', 'Groups made by customers are no longer open here: this one can only be read now and closes on {d}'],
  'ug.send.none': ['你还没有自己建的群，也没有通过邀请链接进过群', 'You are in no group made by customers yet'],
  'ug.send.ph': ['说一句（可以不写）', 'Add a line (optional)'],
  'ug.send.go': ['发送', 'Send'],
  'ug.send.done': ['已发到“{name}”', 'Sent to “{name}”'],
  'ug.send.see': ['去群里看看', 'Open the group'],
})
