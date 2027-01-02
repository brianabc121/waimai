// 联系人、群聊列表、陌生消息 (docs/CONTACTS_DESIGN.md): the people a customer
// keeps at hand, every group they are in, and who wrote to them and is no
// contact yet. What the pages read and send, and the texts (the tabs' own
// are in inbox.ts). Texts are
// [zh, en]; the other languages are in locales/. The prefix is ct.
import { ApiError, del, get, post, put } from './api'
import { extend, t } from './i18n'
import type { DMRow } from './dm'
import type { MyGroup } from './groups'
import type { PostFace } from './posts'
import type { TeleChat } from './telegram'
import { communityError } from './posts'

// in: on the reader's list; mutual: the two follow each other; remark: the name the reader gave them
export interface PersonContact { in: boolean; mutual?: boolean; remark?: string }
export interface Contact {
  person: PostFace; remark?: string; mutual?: boolean; bio?: string; group?: string; group_kind?: 'own' | 'fan'
  can: boolean; why?: 'off' | 'no_group'; talked_at?: string
}
// role: the reader's own in a group customers made, '' for a member; meetup: an event's group
export interface GroupListed extends MyGroup { role?: 'owner' | 'admin'; meetup?: boolean; archived?: boolean; muted?: boolean }
export interface StrangerRow extends DMRow { group?: string; new?: boolean }
// what a stranger's chat says of them before it is taken; joined: 2026-09
export interface StrangerAbout { groups: string[]; joined: string; posts?: number; new?: boolean }

export const REMARK_MAX = 20

// telegram: the people on Telegram the customer put on their list (docs/TELEGRAM_DESIGN.md HT11), and those who wrote and wait (HT10)
export const contacts = () => get<{ contacts: Contact[]; telegram?: TeleChat[] }>('/customer/contacts')
export const groupList = () => get<{ groups: GroupListed[] }>('/customer/group-list').then(r => r.groups)
export const strangers = () => get<{ strangers: StrangerRow[]; telegram?: TeleChat[] }>('/customer/strangers')
export const takeDM = (id: number) => post(`/customer/dms/${id}/accept`)
export const leaveDM = (id: number) => post(`/customer/dms/${id}/ignore`)

const at = (handle: string) => `/customer/contacts/${encodeURIComponent(handle)}`
// setContact puts a person on the list, takes them off it, or names them; the lists on the page read again
export async function setContact(handle: string, in_: { on?: boolean; remark?: string }): Promise<PersonContact> {
  const r = await (in_.on === false ? del<{ contact: PersonContact }>(at(handle)) : put<{ contact: PersonContact }>(at(handle), in_))
  contactsChanged()
  return r.contact
}
const EV = 'contacts-changed'
export const contactsChanged = () => window.dispatchEvent(new Event(EV))
export function onContacts(f: () => void): () => void {
  window.addEventListener(EV, f)
  return () => window.removeEventListener(EV, f)
}

export function contactError(e: unknown): string {
  if (e instanceof ApiError) switch (e.code) {
    case 'CONTACTS_FULL': return t('ct.e.full')
    case 'PERSON_NOT_FOUND': return t('ct.e.nobody')
  }
  return communityError(e)
}

extend({
  // the list of contacts
  'ct.recent': ['最近聊过', 'Recent'],
  'ct.mutual': ['互相关注', 'Mutual'],
  'ct.nick': ['昵称 {name}', 'Nickname: {name}'],
  'ct.mate': ['群友 · {name}', 'Group mate · {name}'], 'ct.fan': ['粉丝群 · {name}', 'Fan group · {name}'],
  'ct.why.no_group': ['不在同一个群，也没互相关注，现在不能私聊', 'Not in a group together and not following each other: no private chat now'],
  'ct.why.off': ['现在不能私聊', 'No private chat now'],
  'ct.count': ['{n} 位联系人', '{n} contacts'],
  'ct.none': ['还没有联系人', 'No contacts yet'],
  'ct.none_s': ['和你互相关注的人会自动出现在这里。在群里点头像，也能把 TA 加到联系人。', 'People you follow each other with appear here by themselves. Tap a picture in a group to add someone.'],
  'ct.to_groups': ['看我的群', 'My groups'], 'ct.to_plaza': ['去广场找人', 'Find people'],
  'ct.no_match': ['没有找到', 'Nothing found'],
  // on a person's card
  'ct.add': ['加到联系人', 'Add to contacts'], 'ct.added': ['已是联系人', 'In contacts'], 'ct.remove': ['移出联系人', 'Remove from contacts'],
  'ct.add_done': ['已加到联系人，只有你自己看得到', 'Added to your contacts. Only you can see this'],
  'ct.remove_q': ['把 {name} 移出联系人？TA 不会知道，聊天记录和关注都还在。', 'Remove {name} from your contacts? They are not told; the chat and the following stay.'],
  'ct.remove_done': ['已移出联系人', 'Removed from contacts'],
  'ct.remark': ['备注名', 'Name for them'], 'ct.remark_add': ['添加', 'Add'],
  'ct.remark_ph': ['最多 20 个字，只有你看得到', 'Up to 20 characters, seen by you only'],
  'ct.remark_done': ['备注已保存', 'Name saved'],
  'ct.shared': ['共同的群', 'Groups in common'],
  // the list of groups
  'ct.g_all': ['全部', 'All'], 'ct.g_own': ['群聊', 'Groups'], 'ct.g_fan': ['粉丝群', 'Fan groups'], 'ct.g_meetup': ['活动群', 'Events'],
  'ct.g_manage': ['我管理的', 'Run by me'], 'ct.g_joined': ['我加入的', 'Joined'], 'ct.g_fans': ['店铺粉丝群', "Stores' fan groups"],
  'ct.owner': ['群主', 'Owner'], 'ct.admin': ['管理员', 'Admin'], 'ct.meetup': ['活动群', 'Event'], 'ct.archived': ['已归档', 'Archived'],
  'ct.g_line': ['{n} 人 · {when} 有新消息', '{n} members · last message {when}'], 'ct.g_quiet': ['{n} 人 · 还没有消息', '{n} members · no messages yet'],
  'ct.g_asks': ['{n} 人申请', '{n} asking'],
  'ct.g_none': ['还没有加入群聊', 'You are in no group yet'],
  'ct.g_none_s': ['自己建一个，把链接发给朋友；店铺的粉丝群要在店铺页面加入。', "Make one and send friends the link. Stores' fan groups are joined on the store's page."],
  // 陌生消息
  'ct.s_note': ['不在你联系人里的人发来的私聊。你接受之前，TA 不知道你看过。', 'Private messages from people who are not your contacts. Until you accept, they do not know you looked.'],
  'ct.s_group': ['你们都在“{name}”', 'You are both in "{name}"'],
  'ct.s_new': ['新账号', 'New account'],
  'ct.s_none': ['没有陌生消息', 'No message requests'],
  'ct.s_foot': ['30 天没处理的会自动清掉', 'Cleared by themselves after 30 days'],
  'ct.s_not_contact': ['还不是你的联系人', 'Not one of your contacts'],
  'ct.s_joined': ['注册时间', 'Joined'], 'ct.s_posts': ['公开动态', 'Public posts'], 'ct.s_posts_n': ['{n} 条', '{n}'],
  'ct.s_no_group': ['现在没有', 'None now'],
  'ct.s_warn': ['不认识的人让你转账、给验证码、加别的软件聊，都不要照做。', 'Never send money or codes, or move to another app, because someone you do not know asks.'],
  'ct.s_until': ['接受之前，TA 看不到你读了没有，也不能发图片', 'Until you accept, they cannot see whether you read this, or send pictures'],
  'ct.s_block': ['拉黑', 'Block'], 'ct.s_leave': ['不理会', 'Ignore'], 'ct.s_take': ['接受，开始聊', 'Accept and chat'],
  'ct.s_strip': ['常联系的话，加到联系人', 'Talk often? Add them to your contacts'],
  'ct.e.full': ['联系人最多 2000 位，先移出几位再加', 'You can have up to 2000 contacts. Remove some first'],
  'ct.e.nobody': ['找不到这个人，或者现在不能加', 'This person cannot be found, or cannot be added now'],
})
