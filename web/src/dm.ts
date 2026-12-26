// 群友私聊 (docs/USER_GROUP_DESIGN.md §21): two customers who are in a group
// together, one customers made or a store's fan group, write to each other
// in private. It begins from the other's card; before they answer only a few
// messages go. What this file reads and sends, and the texts. Texts are
// [zh, en]; the other languages are in locales/. The prefix is dm.
import { ApiError, get, newKey, post } from './api'
import { extend, t } from './i18n'
import { jobError, type DealSide, type DealView } from './jobs'
import { dealLast, type ListingPhoto } from './market'
import { communityError, type PostFace } from './posts'

// left: what may still be sent before the other answers, -1 once they have;
// wait: why nothing can be written now, beyond a block
export type DMWait = '' | 'wait' | 'off' | 'no_group' | 'gone' | 'muted' | 'meetup_pre'
export interface DMView extends DealView {
  other: PostFace; group?: string; group_kind?: 'own' | 'fan'; mutual?: boolean
  left: number; first: number; wait?: DMWait
}
export interface DMRow {
  id: number; other: PostFace; last_text: string; last_sender: 'me' | 'them' | ''; last_at: string; unread: number; blocked: boolean
}
// what a person's card says about writing to them (profile.ts); meetup_pre: the only group the two share is a
// meetup's one of them is in without signing up (docs/MEETUP_GROUP_DESIGN.md HZ86)
export interface PersonDM { can: boolean; why?: 'off' | 'meetup_pre' }

const D = '/customer/dms'
export const dmPath = (id: number) => `/me/chats/${id}`
export const dmSide = (id: number): DealSide => ({ base: `${D}/${id}` })
// the chat with a person, begun if there is none: nothing is sent yet
export const startDM = (handle: string) => post<{ id: number }>(D, { handle })
export const dmOf = (id: number, before = 0) => get<DMView>(`${D}/${id}` + (before ? `?before=${before}` : ''))
export const sendDMPhoto = (id: number, photo: ListingPhoto, clientId: string) =>
  post<{ id: number }>(`${D}/${id}/photo`, { photo, client_id: clientId }, { 'Idempotency-Key': newKey() })

// the line of the inbox: the last message
export function dmLast(r: DMRow): string {
  if (r.last_text === '[recalled]') return t(r.last_sender === 'me' ? 'ix.recalled_me' : 'ix.recalled_them')
  return (r.last_sender === 'me' ? t('ch.you') : '') + dealLast(r.last_text)
}
// why the box is closed, in words
export function dmWaitText(v: Pick<DMView, 'wait' | 'first'>): string {
  return v.wait ? t('dm.w.' + v.wait, { n: v.first }) : ''
}

export function dmError(e: unknown): string {
  if (!(e instanceof ApiError)) return (e as Error)?.message ?? String(e)
  const d = (e.details ?? {}) as Record<string, any>
  switch (e.code) {
    case 'DM_WAIT': return t('dm.w.wait', { n: d.limit ?? 0 })
    case 'DM_OFF': return t('dm.w.off')
    case 'DM_NO_GROUP': return t('dm.w.no_group')
    case 'DM_MEETUP_PRE': return t('dm.w.meetup_pre')
    case 'DM_GONE': return t('dm.w.gone')
    case 'PERSON_NOT_FOUND': return t('dm.e.nobody')
    case 'DAILY_LIMIT': if (d.what === 'dms') return t('dm.e.daily', { n: d.limit ?? 0 }); break
    case 'MUTED': case 'COMMUNITY_OFF': case 'WORDS_BLOCKED': return communityError(e)
  }
  return jobError(e)
}

extend({
  'dm.title': ['私聊', 'Private chat'],
  'dm.go': ['私聊', 'Message'],
  'dm.tag': ['私聊', 'Private chat'],
  'dm.off': ['TA 关闭了私聊', 'They take no private messages'],
  'dm.from_own': ['你们都在群聊“{name}”里', 'You are both in the group "{name}"'],
  'dm.from_follow': ['你们互相关注', 'You follow each other'],
  'dm.from_fan': ['你们都在粉丝群“{name}”里', 'You are both in the fan group "{name}"'],
  'dm.hello': ['还没有消息，打个招呼吧', 'No messages yet. Say hello'],
  'dm.left': ['对方回复前还能发 {n} 条', '{n} more before they answer'],
  'dm.first_note': ['对方回复前你最多能发 {n} 条消息，回复后就不限了', 'You can send up to {n} messages before they answer, and freely after'],
  'dm.w.wait': ['你已经发了 {n} 条，等对方回复后才能继续发', 'You sent {n} messages. Wait for their answer to write more'],
  'dm.w.off': ['对方关闭了私聊，现在不能给 TA 发消息', 'They turned off private messages'],
  'dm.w.no_group': ['你们已经不在同一个群里，也没有互相关注，对方回复前不能再发消息', 'You are no longer in a group together and do not follow each other, so you cannot write until they answer'],
  'dm.w.gone': ['对方的账号已注销，不能再发消息', 'Their account is closed'],
  'dm.w.muted': ['你在社区被禁言了，暂时不能发私聊', 'You are muted in the community and cannot write for now'],
  'dm.w.meetup_pre': ['你们只在活动群里见过，有人还没报名：报名以后才能私聊', 'You share only an event group, and one of you has not signed up: private chats come once you do'],
  'dm.safety': ['私聊只有你们两个人能看到。别向不认识的人转账或给验证码；被骚扰可以屏蔽或举报，平台只看被举报的那条消息。',
    'Only the two of you see this chat. Never send money or codes to people you do not know. Block or report anyone who bothers you: the platform reads only the reported message.'],
  'dm.photo': ['图片', 'Photo'],
  'dm.page': ['看 TA 的主页', 'Their page'],
  'dm.e.nobody': ['找不到这个人，或者对方不接收你的消息', 'This person cannot be found, or does not take your messages'],
  'dm.e.daily': ['新账号每天最多和 {n} 个人开始私聊，明天再试', 'A new account can start chats with up to {n} people a day. Try again tomorrow'],
  'dm.e.photo': ['图片没发出去，再试一次', 'The photo was not sent. Try again'],
  'dm.set': ['允许群友和互相关注的人私聊我', 'Group mates and mutual follows can message me'],
  'dm.set_hint': ['关掉后，同一个群的群友和互相关注的人都不能再主动给你发私聊；你回复过的人还能接着聊。', 'When off, people in your groups and people you follow each other with cannot start a private chat with you. Those you have answered can still write.'],
})
