// What a list says of a conversation with someone on Telegram
// (docs/TELEGRAM_DESIGN.md HT8): its last line and where it opens. Apart from
// telegram.ts, whose words are many, so that the inbox comes down without it.
// Texts are [zh, en]; the other languages are in locales/.
import { extend, t } from '../i18n'
import type { TeleChat } from '../telegram'
import './msgs' // its words: 已撤回

export const telePath = (id: number) => `/me/telegram/${id}`

// what a message is in one line: a list's second line, a quote
export function teleLine(kind: string, text: string): string {
  switch (kind) {
    case 'text': return text
    case 'image': case 'voice': case 'video': case 'location': return t('tele.k_' + kind) + (text ? ' ' + text : '')
    case 'card': return t('tele.k_card')
    case 'note': return t('tele.n.' + text)
    case 'recalled': return t('ix.recalled_tag')
    case 'other': return t('tele.k_other') + (text ? ' ' + text : '')
    default: return text
  }
}
export function teleLast(c: Pick<TeleChat, 'kind' | 'text' | 'mine' | 'state'>): string {
  const line = teleLine(c.kind, c.text)
  return c.mine && c.kind !== 'note' ? (c.state === 'failed' ? t('tele.not_sent') + ' ' : t('ch.you')) + line : line
}

extend({
  // the page of messages: the filter, the line under "+", the bar when the bot stopped working (HT1, HT7, HT8)
  'ix.f_telegram': ['Telegram', 'Telegram'],
  'tele.plus': ['接 Telegram 机器人', 'Connect a Telegram bot'],
  'tele.plus_s': ['在这里和 Telegram 用户聊天', 'Chat with people on Telegram from here'],
  'tele.bad_bar': ['机器人的钥匙失效了，收不到 Telegram 消息。点这里重新接', 'The bot’s key no longer works, so Telegram messages do not arrive. Tap to connect it again'],
  'tele.stopped_bar': ['平台停用了你的 Telegram 互通，收不到新消息。点这里看说明', 'The platform stopped your Telegram connection, so nothing new arrives. Tap to see more'],
  'tele.not_sent': ['[没送到]', '[Not delivered]'],
  'tele.k_image': ['[图片]', '[Picture]'], 'tele.k_voice': ['[语音]', '[Voice]'], 'tele.k_video': ['[视频]', '[Video]'], 'tele.k_location': ['[位置]', '[Place]'],
  'tele.k_card': ['[店铺链接]', '[Store link]'], 'tele.k_other': ['[文件]', '[File]'],
  'tele.n.erased': ['对方删除了之前的聊天记录', 'They deleted the chat so far'],
  'tele.n.linked': ['顾客登录了店铺，订单和会员已经对上', 'The customer signed in to the store: orders and membership are matched'],
})
