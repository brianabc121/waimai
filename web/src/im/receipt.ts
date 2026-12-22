// What a message's menu says about its reading (docs/READ_RECEIPT_DESIGN.md
// §5.2), and the words of reading everywhere: "已读 今天 18:32" over one's
// own message, "小林 看过 今天 12:35" over the other side's at a store or the
// platform, "已发出 18:30 · 对方还没看" while it waits.
import { extend, t } from '../i18n'
import { dayLabel, hm } from './msgs'

export interface Receipt {
  mine: boolean; sent_at: string; read: boolean; at?: string; by?: string
  // a voice message or a video (§8): played by the side it went to, when, by whom at a store
  media?: string; heard?: boolean; heard_at?: string; heard_by?: string
}

// when: "今天 18:32", "昨天 18:32", the weekday or the date, then the time
export const when = (at: string | number) => `${dayLabel(at)} ${hm(at)}`

// receiptLine is the grey line on top of the menu; '' says nothing. A voice
// message or a video says whether it was played too: "已读 18:32 · 对方 18:40 听过".
export function receiptLine(r: Receipt): string {
  const read = readLine(r), heard = heardLine(r)
  return read && heard ? `${read} · ${heard}` : read || heard
}

function heardLine(r: Receipt): string {
  if (r.media !== 'voice' && r.media !== 'video') return ''
  const v = r.media === 'voice' ? 'heard' : 'watched'
  if (r.mine) {
    if (!r.heard) return t(`rcp.not_${v}`)
    if (!r.heard_at) return t(`rcp.${v}`)
    return r.heard_by ? t(`rcp.${v}_by`, { who: r.heard_by, t: when(r.heard_at) }) : t(`rcp.${v}_at`, { t: when(r.heard_at) })
  }
  if (!r.heard || !r.heard_at || !r.heard_by) return ''
  return t(`rcp.${v}_by`, { who: r.heard_by, t: when(r.heard_at) })
}

function readLine(r: Receipt): string {
  if (r.mine) {
    if (!r.read) return t('rcp.not_yet', { t: hm(r.sent_at) })
    if (!r.at) return t('rcp.read')
    return r.by ? t('rcp.read_by', { who: r.by, t: when(r.at) }) : t('rcp.read_at', { t: when(r.at) })
  }
  if (!r.read || !r.at) return ''
  return r.by ? t('rcp.seen_by', { who: r.by, t: when(r.at) }) : t('rcp.seen_at', { t: when(r.at) })
}

// near: today only the time ("12:35"), else the day too
const near = (at: string) => new Date(at).toDateString() === new Date().toDateString() ? hm(at) : when(at)

// seenText is the line under the other side's last message at a store or
// the platform (§6.1): "小林 看过 12:35"
export function seenText(s: { at: string; by?: string }): string {
  return s.by ? t('rcp.seen_by', { who: s.by, t: near(s.at) }) : t('rcp.seen_at', { t: near(s.at) })
}

// waitingText is the amber tag of a conversation seen and not answered
// (§6.2): "已读未回 6 分钟", then hours
export function waitingText(min: number): string {
  return min < 60 ? t('rcp.waiting_min', { n: min }) : t('rcp.waiting_h', { n: Math.floor(min / 60) })
}

// stepText is a message of the panel in a few words
export function stepText(s: { kind: string; text: string }): string {
  if (s.text) return s.text
  if (s.kind === 'recalled') return t('ix.recalled_tag')
  return ['image', 'order', 'voice', 'video'].includes(s.kind) ? t('ch.kind_' + s.kind) : t('rcp.kind_other')
}
export const stepWhen = (at?: string) => (at ? near(at) : '')

extend({
  'rcp.read': ['已读', 'Read'],
  // 听过没 (§8) and the ❤ button (§9)
  'rcp.heard': ['对方听过', 'Played'],
  'rcp.heard_at': ['对方 {t} 听过', 'Played {t}'],
  'rcp.heard_by': ['{who} {t} 听过', 'Played by {who} {t}'],
  'rcp.not_heard': ['对方还没听', 'Not played yet'],
  'rcp.watched': ['对方看过视频', 'Video watched'],
  'rcp.watched_at': ['对方 {t} 看过视频', 'Video watched {t}'],
  'rcp.watched_by': ['{who} {t} 看过视频', 'Video watched by {who} {t}'],
  'rcp.not_watched': ['对方还没看视频', 'Video not watched yet'],
  'rcp.to_reacts': ['看新回应', 'See new reactions'],
  'rcp.unread': ['未读', 'Unread'],
  'rcp.read_at': ['已读 {t}', 'Read {t}'],
  'rcp.read_by': ['{who} 已读 {t}', 'Read by {who} {t}'],
  'rcp.not_yet': ['已发出 {t} · 对方还没看', 'Sent {t} · not read yet'],
  'rcp.seen_by': ['{who} 看过 {t}', 'Seen by {who} {t}'],
  'rcp.seen_at': ['看过 {t}', 'Seen {t}'],
  'rcp.loading': ['正在查看已读…', 'Checking who read it…'],
  'rcp.mark_unread': ['标为未读', 'Mark as unread'],
  'rcp.mark_read': ['标为已读', 'Mark as read'],
  'rcp.read_all': ['全部标为已读', 'Mark all as read'],
  'rcp.read_all_q': ['把 {n} 个会话都标为已读？对方会看到已读。', 'Mark all {n} conversations as read? The other side will see them as read.'],
  'rcp.read_all_q_store': ['把所有未读的会话都标为已读？顾客那边会显示已读。', 'Mark every unread conversation as read? Customers will see them as read.'],
  'rcp.read_all_n': ['{n} 个会话已标为已读', '{n} conversations marked as read'],
  'rcp.marked_by': ['{who} {t} 标的未读', 'Marked unread by {who} {t}'],
  'rcp.marked': ['标为未读', 'Marked unread'],
  // 第二批 (§6.1, §6.2): who at the store saw it, 已读未回, the panel
  'rcp.waiting': ['已读未回', 'Seen, no reply'],
  'rcp.waiting_min': ['已读未回 {n} 分钟', 'Seen, no reply · {n} min'],
  'rcp.waiting_h': ['已读未回 {n} 小时', 'Seen, no reply · {n} h'],
  'rcp.waiting_n': ['{n} 个已读未回', '{n} seen, no reply'],
  'rcp.waiting_hint': ['顾客最后一句店里看过、3 分钟没人回（营业时间里计时）', 'Someone here saw the customer\'s last message and nobody replied for 3 minutes (opening hours only)'],
  'rcp.skip': ['不用回', 'No reply needed'],
  'rcp.seen_who': ['{who} 看过', 'Seen by {who}'],
  'rcp.reads': ['这个会话谁看过', 'Who read this conversation'],
  'rcp.reads_ours': ['只有店里看得到', 'Only your store sees this'],
  'rcp.reads_none': ['店里还没人看过', 'Nobody here has read it yet'],
  'rcp.reads_step': ['{who} 看到“{x}”', '{who} read “{x}”'],
  'rcp.peer_title': ['顾客读到哪', 'How far the customer read'],
  'rcp.peer_read': ['{t} 读到你们发的“{x}”', 'Read “{x}” you sent, at {t}'],
  'rcp.peer_read_hidden': ['读到你们发的“{x}”', 'Read “{x}” you sent'],
  'rcp.peer_unseen': ['{t} {who} 发的那条还没看', 'Not read yet: what {who} sent at {t}'],
  'rcp.peer_unseen_anon': ['{t} 发的那条还没看', 'Not read yet: what you sent at {t}'],
  'rcp.peer_none': ['还没读过你们的消息', 'Has not read your messages yet'],
  'rcp.kind_other': ['[消息]', '[Message]'],
  // 粉丝群 (§7): a customer sees only whether the store saw theirs; the store how many read its own
  'rcp.g_seen': ['店员已看过', 'Seen by the store'],
  'rcp.g_unseen': ['已发出 {t} · 店员还没看', 'Sent {t} · not seen by the store yet'],
  'rcp.g_private': ['群里谁看过不显示', 'Who in the group read it is not shown'],
  'rcp.views': ['{n}/{of} 已读', '{n}/{of} read'],
  'rcp.views_hint': ['发这条时在群里的 {of} 位群友，{n} 位看过；后来进群、已经退群的不算。顾客那边不显示人数。', 'Of the {of} members in the group when this was sent, {n} have read it. Members who joined later or have left are not counted. Customers do not see this number.'],
  'rcp.waiting_hint_g': ['顾客 @店铺 或回复店员的话店里看过、3 分钟没人回（营业时间里计时）', 'Someone here saw a customer\'s @ or reply to the store and nobody answered for 3 minutes (opening hours only)'],
  'rcp.read_all_q_group': ['把所有未读的群都标为已读？顾客自己的消息会显示店员看过。', 'Mark every unread group as read? Customers will see their messages as seen by the store.'],
  'rcp.read_all_n_group': ['{n} 个群已标为已读', '{n} groups marked as read'],
})
