// 群友私聊 (docs/USER_GROUP_DESIGN.md §21): two customers who are in a group
// together, one customers made or a store's fan group, write to each other
// in private. It begins from the other's card; before they answer only a few
// messages go. What this file reads and sends, and the texts. Texts are
// [zh, en]; the other languages are in locales/. The prefix is dm.
import { ApiError, get, newKey, post } from './api'
import { extend, t } from './i18n'
import { jobError, type DealSide, type DealView } from './jobs'
import type { ListingPhoto } from './market'
import './market' // its words: a conversation's (dl.*)
import { communityError, type PostFace } from './posts'
import type { PersonContact, StrangerAbout } from './people'

// left: what may still be sent before the other answers, -1 once they have;
// wait: why nothing can be written now, beyond a block
export type DMWait = '' | 'wait' | 'off' | 'no_group' | 'gone' | 'muted' | 'meetup_pre'
export interface DMView extends DealView {
  other: PostFace; group?: string; group_kind?: 'own' | 'fan'; mutual?: boolean
  left: number; first: number; wait?: DMWait
  // docs/CONTACTS_DESIGN.md: the other on the reader's contacts; what is said of someone the reader has not
  // taken yet; words alone go until they have taken the reader
  contact?: PersonContact; stranger?: StrangerAbout; text_only?: boolean
}
export interface DMRow {
  id: number; other: PostFace; remark?: string; last_text: string; last_sender: 'me' | 'them' | ''; last_at: string; unread: number; blocked: boolean
}
// what a person's card says about writing to them (profile.ts); meetup_pre: the only group the two share is a
// meetup's one of them is in without signing up (docs/MEETUP_GROUP_DESIGN.md HZ86)
export interface PersonDM { can: boolean; why?: 'off' | 'meetup_pre' }

const D = '/customer/dms'
export { dmPath } from './im/rowTalk'
export const dmSide = (id: number): DealSide => ({ base: `${D}/${id}` })
// the chat with a person, begun if there is none: nothing is sent yet
export const startDM = (handle: string) => post<{ id: number }>(D, { handle })
export const dmOf = (id: number, before = 0) => get<DMView>(`${D}/${id}` + (before ? `?before=${before}` : ''))
export const sendDMPhoto = (id: number, photo: ListingPhoto, clientId: string) =>
  post<{ id: number }>(`${D}/${id}/photo`, { photo, client_id: clientId }, { 'Idempotency-Key': newKey() })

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
    case 'DM_TEXT_ONLY': return t('dm.text_only')
    case 'PERSON_NOT_FOUND': return t('dm.e.nobody')
    case 'DAILY_LIMIT': if (d.what === 'dms') return t('dm.e.daily', { n: d.limit ?? 0 }); break
    case 'MUTED': case 'COMMUNITY_OFF': case 'WORDS_BLOCKED': return communityError(e)
  }
  return jobError(e)
}

extend({
  'dm.title': ['私聊', 'Private chat'],
  'dm.go': ['私聊', 'Message'],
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
  'dm.text_only': ['对方接受之前只能发文字', 'Only text until they accept'],
  'dm.set': ['谁能主动私聊我', 'Who can start a private chat with me'],
  'dm.set.mates': ['群友和联系人', 'Group mates and contacts'],
  'dm.set.mates_s': ['不在联系人里的群友发来的，先进“陌生消息”', 'Messages from group mates who are not your contacts go to "Message requests" first'],
  'dm.set.contacts': ['只有联系人', 'Contacts only'],
  'dm.set.contacts_s': ['别人点“私聊”会看到你关闭了私聊', 'Others see that you take no private messages'],
  'dm.set.none': ['谁都不行', 'Nobody'],
  'dm.set.none_s': ['你回复过的人还能接着聊', 'Those you have answered can still write'],
  'dm.set.tell': ['新的陌生消息提醒我', 'Tell me about new message requests'],
  'dm.set.tell_s': ['一天最多提醒一次。关掉后只在“消息”里看得到', 'Once a day at most. When off, they show in Messages only'],
})
