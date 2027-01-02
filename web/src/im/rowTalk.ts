// What the inbox says of the conversations of the other channels, 二手闲置,
// 求职招聘, 黄页, 房屋, the groups, private chats and the platform's accounts:
// the last line of each, the state of what it is about, where it opens.
// Apart from the files of those channels, which take what they say of these
// from here, so that the inbox comes down without the channels
// (docs/IM_PERF_DESIGN.md LT14). Texts are [zh, en]; the other languages are
// in locales/.
import { dealMark } from '../dealMark'
import { extend, pick, t } from '../i18n'
import type { PostFace } from '../posts'
import { stickerLine } from '../stickers'
import './msgs' // its words: 已撤回

// ---- where they open ----
export const dmPath = (id: number) => `/me/chats/${id}`
export const ypChatPath = (id: number) => `/me/yp-chats/${id}`
export const opsChatPath = (id: number) => `/me/ops-chats/${id}`

// ---- the last line ----
// dealLast: the last line of a conversation in a list ("[photo]" is a picture)
// The server writes "[kind]" for a message that is not words; only those kinds
// are markers. Anything else in brackets ("[OK]") is what someone wrote (F11b-15).
// (which they are: dealMark.ts)
export function dealLast(text: string): string {
  switch (dealMark(text)) {
    case 'photo': return t('dl.photo')
    case 'video': return t('dl.video')
    case 'meet': return t('dl.meet')
    case 'viewing': return t('dl.viewing')
    case 'payask': return t('grp.kind_payask')
    case 'recalled': return t('ix.recalled_tag')
    case 'quiet': return ''
    default: return text
  }
}
// talkLast is that line saying whose the message is: a listing's, a job's, an
// entry's, a private chat's
export function talkLast(r: { last_text: string; last_sender: string }): string {
  if (r.last_text === '[recalled]') return t(r.last_sender === 'me' ? 'ix.recalled_me' : 'ix.recalled_them')
  return (r.last_sender === 'me' ? t('ch.you') : '') + dealLast(r.last_text)
}
// groupLastLine is a group's last message in one line
export function groupLastLine(kind: string, text: string): string {
  if (!kind) return t('grp.none_yet')
  if (kind === 'recalled') return t('ix.recalled_tag')
  // the last message, taken down by the store or the platform (review 5b80f72 B21-3)
  if (kind === 'deleted') return t('grp.deleted')
  if (kind.startsWith('sticker')) return stickerLine(kind, text)
  if (kind === 'image') return t('grp.kind_image')
  if (kind === 'voice') return t('grp.kind_voice')
  if (kind === 'video') return t('grp.kind_video')
  if (kind === 'poll') return t('grp.kind_poll') + (text ? ' ' + text : '')
  if (kind === 'gorder') return t('grp.kind_gorder') + (text ? ' ' + text : '')
  if (kind === 'payask') return t('grp.kind_payask')
  if (kind === 'cards') return t('grp.kind_cards') + (text ? ' ' + text : '')
  if (kind === 'perk') return t('grp.kind_perk') + (text ? ' ' + text : '')
  if (kind === 'post') return t('gh.kind_post') + (text ? ' ' + text : '')
  return text
}

// ---- what it is about ----
export const phaseName = (p: string) => t('xz.ph.' + p)   // a listing's
export const statusName = (s: string) => t('jb.st.' + s)  // an application's
export const brandName = (f: PostFace) => pick(f.name, f.name_en || f.name)

extend({
  // and what the page about a conversation says of these (ConvAbout.vue)
  'oc.note': ['对方是河马平台的运营账号', 'This is an account run by the Hippo platform'], 'dm.page': ['看 TA 的主页', 'Their page'], 'yp.page': ['黄页', 'Directory'], 'grp.info': ['群资料', 'Group info'],
  // 二手闲置 (its keeper's side of a 黄页 entry says the same)
  'dl.photo': ['[照片]', '[Picture]'], 'dl.video': ['[视频]', '[Video]'], 'dl.meet': ['[约见面]', '[Meet]'], 'dl.viewing': ['[约看房]', '[Viewing]'],
  'xz.ph.selling': ['在卖', 'For sale'], 'xz.ph.reserved': ['已预订', 'Reserved'], 'xz.ph.sold': ['已卖出', 'Sold'],
  'xz.ph.off': ['已下架', 'Taken off'], 'xz.ph.expired': ['已过期', 'Expired'], 'xz.ph.pending': ['审核中', 'Being checked'],
  'xz.ph.removed': ['已被平台删除', 'Taken down'], 'xz.ph.folded': ['被举报，暂时隐藏', 'Hidden after reports'],
  'xz.you_seller': ['你是卖家', 'You are the seller'],
  // 求职招聘
  'jb.st.new': ['已投递', 'Sent'], 'jb.st.seen': ['已查看', 'Read'], 'jb.st.talking': ['沟通中', 'Talking'], 'jb.st.interview': ['约面试', 'Interview'],
  'jb.st.hired': ['已录用', 'Hired'], 'jb.st.rejected': ['不合适', 'Not a match'], 'jb.st.withdrawn': ['已撤回', 'Withdrawn'], 'jb.st.closed': ['职位已关闭', 'Job closed'],
  'jb.st.asking': ['只问了问，没投递', 'Asked, not applied'],
  'dl.apps': ['应聘', 'Applications'],
  // private chats, a 黄页 entry's
  'dm.tag': ['私聊', 'Private chat'], 'yp.chat.tag': ['黄页咨询', 'Directory'],
  // the groups: a store's and those customers make
  'grp.tag': ['粉丝群', 'Group'], 'ug.tag': ['群聊', 'Group chat'], 'grp.mark': ['群', 'G'],
  'grp.notice_new': ['[新公告]', '[New notice]'], 'ug.row_requests': ['[{n} 人申请]', '[{n} asking]'],
  'grp.alert.at': ['[有人@我]', '[You were mentioned]'], 'grp.alert.reply': ['[店员回复了你]', '[Staff replied to you]'],
  'grp.alert.rush': ['[抢券开始了]', '[Flash coupons are on]'],
  'grp.none_yet': ['还没有消息', 'No messages yet'], 'grp.deleted': ['一条消息已被撤下', 'A message was taken down'],
  'grp.kind_image': ['[图片]', '[Picture]'], 'grp.kind_voice': ['[语音]', '[Voice message]'], 'grp.kind_video': ['[视频]', '[Video]'],
  'grp.kind_poll': ['[投票]', '[Poll]'], 'grp.kind_gorder': ['[拼单]', '[Group order]'], 'grp.kind_cards': ['[卡片]', '[Card]'],
  'grp.kind_perk': ['[福利]', '[Perk]'], 'grp.kind_payask': ['[付款申请]', '[Payment request]'], 'gh.kind_post': ['[群动态]', '[Group post]'],
  // the "+" of the inbox
  'ug.plus': ['新建', 'New'], 'ug.new_title': ['新建群聊', 'New group'],
  'ug.new_sub': ['自己建群，发链接给朋友', 'Make a group, send friends the link'],
})
