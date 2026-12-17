// Finding messages (docs/IM_UX_DESIGN.md §6.16, §6.17, mockups 06 and 07):
// in all of the customer's conversations from the messages' search box, in
// one from its "搜索聊天", and a conversation's pictures, links and cards.
// The server looks in our own copy of the messages, only the customer's
// (internal/app/conv_find.go).
import { get } from '../api'
import { extend } from '../i18n'
import { snippetBy, type Snip } from './runs'

export interface ConvHit {
  kind: string; id: number // the conversation, as the inbox names it
  key?: string // a rider chat: its order's number (id is 0, docs/ORDER_NO_DESIGN.md §5.2)
  msg: string // the message, as its page names it
  what: string // text, image, video, voice, cards, …
  text?: string; url?: string; mine: boolean; at: string
}
export type FindType = '' | 'photo' | 'link' | 'card' | 'voice'
export const FIND_TYPES: FindType[] = ['photo', 'link', 'card', 'voice']

const qs = (q: string, type: string, before = '') =>
  `q=${encodeURIComponent(q)}&type=${type}${before ? '&before=' + encodeURIComponent(before) : ''}`
// partial: words were looked for in the latest 5,000 messages only (the
// words are kept sealed, so the server opens them to look; there are older)
export interface ConvFound { hits: ConvHit[]; partial?: boolean }
export const searchInbox = (q: string, type: FindType = '') => get<ConvFound>(`/customer/inbox/search?${qs(q, type)}`)
// id: the conversation as convId names it (inbox.ts): a number, or a rider chat's order number
export const findInConv = (kind: string, id: string, q: string, type: FindType = '', before = '') =>
  get<ConvFound>(`/customer/inbox/${kind}/${id}/find?${qs(q, type, before)}`)
export interface ConvMedia { count: { photos: number; links: number; cards: number }; latest: ConvHit[] }
export const convMedia = (kind: string, id: string) => get<ConvMedia>(`/customer/inbox/${kind}/${id}/media`)

export const snippet = (text: string, q: string): Snip => snippetBy(text, q)

extend({
  'ix.find_chats': ['聊天', 'Chats'],
  'ix.find_msgs': ['消息 · {n} 条', 'Messages · {n}'],
  'ix.find_none': ['没有找到', 'Nothing found'],
  'ix.find_partial': ['只搜了最近 5,000 条消息', 'Only your latest 5,000 messages were searched'],
  'ix.find_t_photo': ['照片', 'Photos'], 'ix.find_t_link': ['链接', 'Links'], 'ix.find_t_card': ['卡片', 'Cards'], 'ix.find_t_voice': ['语音', 'Voice'],
  'ix.find_photo': ['[图片]', '[Photo]'], 'ix.find_video': ['[视频]', '[Video]'], 'ix.find_voice': ['[语音]', '[Voice]'], 'ix.find_card': ['[卡片]', '[Card]'],
  'ix.find_in': ['搜索这个聊天', 'Search this chat'],
  'ix.find_up': ['上一条', 'Earlier'], 'ix.find_down': ['下一条', 'Later'],
  'ix.find_gone': ['这条消息太早了，这里没有显示', 'That message is too far back to show here'],
  // a conversation's information (§6.16)
  'ix.ab_title': ['聊天资料', 'Chat info'],
  'ix.ab_support': ['平台客服：订单、退款、账户的问题都可以问', 'Platform support: ask about orders, refunds and your account'],
  'ix.ab_open': ['会话进行中', 'Chat open'], 'ix.ab_closes': ['会话 {at} 关闭', 'Chat closes {at}'], 'ix.ab_closed': ['会话已于 {at} 关闭', 'Chat closed {at}'],
  'ix.ab_you_sell': ['你是卖家', 'You are selling'], 'ix.ab_you_buy': ['你是买家', 'You are buying'],
  'ix.ab_order': ['去点单', 'Order'], 'ix.ab_listing': ['看闲置', 'View item'], 'ix.ab_job': ['看职位', 'View job'], 'ix.ab_the_order': ['看订单', 'View order'],
  'ix.ab_call': ['电话', 'Call'], 'ix.ab_search': ['搜索聊天', 'Search chat'], 'ix.ab_media': ['媒体、链接和卡片', 'Media, links and cards'],
  'ix.ab_orders': ['我在这家店的订单', 'My orders here'], 'ix.ab_n_orders': ['{n} 张', '{n}'],
  'ix.ab_mute': ['免打扰', 'Mute'], 'ix.ab_pin': ['置顶聊天', 'Pin chat'],
  'ix.ab_delete': ['删除聊天', 'Delete chat'], 'ix.ab_only_me': ['只在我这边', 'Only for me'], 'ix.ab_delete_q': ['删除这个聊天？只在你这边删除。', 'Delete this chat? It is deleted only for you.'],
  'ix.ab_block_there': ['拉黑和举报在聊天页里', 'Block and report from the chat itself'],
  'ix.ab_gone': ['这个聊天已经不在了', 'This chat is no longer here'],
  'ix.media_photo': ['图片和视频', 'Photos & videos'], 'ix.media_link': ['链接', 'Links'], 'ix.media_card': ['卡片', 'Cards'],
  'ix.media_in_chat': ['在聊天中查看', 'Show in chat'], 'ix.media_none': ['还没有', 'Nothing yet'], 'ix.media_more': ['加载更多', 'Load more'],
})
