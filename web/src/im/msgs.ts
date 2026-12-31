// How every conversation shows its messages (docs/IM_UX_DESIGN.md §6.3,
// §6.4): the time on each bubble, the day between them, the runs of one
// sender, pictures sent together, the line over the first new message and
// the links in a text. Each chat page keeps its own messages; these only
// say how to lay them out, so the six kinds of conversation look alike.
import { extend, intlTag, t } from '../i18n'
import { DAY, LINK, layoutBy, midnight, piecesBy, type Layout, type Piece } from './runs'

export { hm, sameDay, RUN_GAP, unreadFrom, PHOTO_MAX, type Layout, type Piece } from './runs'

// dayLabel is the day between the bubbles: today, yesterday, the weekday in
// the last week, else the date (the year only when it is not this one).
export function dayLabel(at: number | string, now = new Date()): string {
  const d = new Date(at), days = Math.round((midnight(now) - midnight(d)) / DAY)
  if (days <= 0) return t('ix.today')
  if (days === 1) return t('ix.yesterday')
  try {
    if (days < 7) return new Intl.DateTimeFormat(intlTag(), { weekday: 'long' }).format(d)
    return new Intl.DateTimeFormat(intlTag(), d.getFullYear() === now.getFullYear()
      ? { month: 'short', day: 'numeric' } : { year: 'numeric', month: 'short', day: 'numeric' }).format(d)
  } catch { return d.toLocaleDateString() }
}

// who says whose a message is ('' for the system's notes, which end runs);
// pic says the message is a picture alone (no words), which may go in an album.
export const layout = <T>(list: T[], at: (m: T) => number, who: (m: T) => string, pic: (m: T) => boolean = () => false): Layout =>
  layoutBy(list, at, who, pic, dayLabel)

// ours is this site and the stores' own addresses the page knows of
export function isOurs(href: string): boolean {
  try {
    const u = new URL(href)
    return u.host === location.host || u.host.endsWith('.' + location.host.replace(/^www\./, '').replace(/^order\./, ''))
  } catch { return false }
}
export const pieces = (text: string): Piece[] => piecesBy(text, isOurs)
export const hasLink = (text: string) => { LINK.lastIndex = 0; return LINK.test(text) }

extend({
  'ix.yesterday': ['昨天', 'Yesterday'],
  'ix.today': ['今天', 'Today'],
  'ix.new_line': ['以下是 {n} 条新消息', '{n} new messages'],
  'ix.new_line_1': ['以下是新消息', 'New messages'],
  'ix.to_bottom': ['回到底部', 'Go to the latest'],
  'ix.to_at': ['看 @我 的消息', 'Go to where you were mentioned'],
  'ix.t_wait': ['等待发送', 'Waiting to send'], 'ix.t_sending': ['发送中', 'Sending'], 'ix.t_sent': ['已发出', 'Sent'],
  'ix.t_read': ['已读', 'Read'], 'ix.t_failed': ['没发出去，点一下重发', 'Not sent. Tap to try again'],
  'ix.offline': ['没有网络，消息会在联网后发出', 'No connection. Messages will be sent when you are back online'],
  'ix.drop': ['删除', 'Delete'],
  'ix.link_q': ['即将打开 {host}', 'You are about to open {host}'],
  'ix.link_warn': ['这个网站不是河马点餐的，注意不要在里面输入验证码和银行卡。', 'This site is not ours. Do not enter codes or card details there.'],
  'ix.link_open': ['打开', 'Open'],
  'ix.prev': ['上一张', 'Previous'], 'ix.next': ['下一张', 'Next'],
  'ix.save': ['保存', 'Save'], 'ix.share': ['分享', 'Share'], 'ix.locate': ['在聊天中定位', 'Show in chat'],
  'ix.photos_n': ['已选 {n} 张', '{n} selected'], 'ix.photos_to': ['已选 {n} 张 · 发给 {to}', '{n} selected · to {to}'],
  'ix.photos_max': ['一次最多 {n} 张，多的没选上', 'Up to {n} at a time; the rest were left out'],
  'ix.photo_drop': ['不发这张', 'Remove this one'], 'ix.photo_add': ['再加几张', 'Add more'],
  'ix.photo_caption': ['添加说明…', 'Add a caption…'],
  'ix.draft': ['[草稿]', '[Draft]'], 'ix.me': ['我', 'Me'],
  'ix.more_orders': ['还有 {n} 单', '+{n} more'], 'ix.view': ['查看', 'View'],
  'ix.photos': ['照片', 'Photos'], 'ix.camera': ['拍照', 'Camera'],
  'ix.pick': ['选一个聊天开始', 'Pick a chat to start'],
  'ix.pick_hint': ['和商家、骑手、客服、粉丝群的消息都在左边。', 'Your chats with stores, riders, support and groups are on the left.'],
  // a message's menu, quoting and recalling (§6.6–§6.9)
  'ix.a_menu': ['消息操作', 'Message actions'], 'ix.a_more': ['更多表情', 'More reactions'],
  'ix.a_reply': ['回复', 'Reply'], 'ix.a_copy': ['复制', 'Copy'], 'ix.a_recall': ['撤回', 'Unsend'], 'ix.a_copied': ['已复制', 'Copied'],
  'ix.a_actions': ['更多操作', 'More actions'],
  'ix.reply_to': ['回复 {name}', 'Replying to {name}'], 'ix.quote_gone': ['原消息已撤回', 'Original message was unsent'],
  'ix.recalled_me': ['你撤回了一条消息', 'You unsent a message'], 'ix.recalled_them': ['对方撤回了一条消息', 'A message was unsent'],
  'ix.recalled_cust': ['顾客撤回了一条消息', 'The customer unsent a message'], 'ix.recalled_tag': ['已撤回', 'Unsent'],
  'ix.reedit': ['重新编辑', 'Edit again'], 'ix.a_save': ['保存图片', 'Save picture'], 'ix.them': ['对方', 'Them'],
})
