// What a message's menu says about its reading (docs/READ_RECEIPT_DESIGN.md
// §5.2), and the words of reading everywhere: "已读 今天 18:32" over one's
// own message, "小林 看过 今天 12:35" over the other side's at a store or the
// platform, "已发出 18:30 · 对方还没看" while it waits.
import { extend, t } from '../i18n'
import { dayLabel, hm } from './msgs'

export interface Receipt { mine: boolean; sent_at: string; read: boolean; at?: string; by?: string }

// when: "今天 18:32", "昨天 18:32", the weekday or the date, then the time
export const when = (at: string | number) => `${dayLabel(at)} ${hm(at)}`

// receiptLine is the grey line on top of the menu; '' says nothing.
export function receiptLine(r: Receipt): string {
  if (r.mine) {
    if (!r.read) return t('rcp.not_yet', { t: hm(r.sent_at) })
    if (!r.at) return t('rcp.read')
    return r.by ? t('rcp.read_by', { who: r.by, t: when(r.at) }) : t('rcp.read_at', { t: when(r.at) })
  }
  if (!r.read || !r.at) return ''
  return r.by ? t('rcp.seen_by', { who: r.by, t: when(r.at) }) : t('rcp.seen_at', { t: when(r.at) })
}

extend({
  'rcp.read': ['已读', 'Read'],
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
})
