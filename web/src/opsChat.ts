// 运营号私聊 (docs/OPS_API_DESIGN.md §9.2, YY51–YY59, mockup 06): a customer
// and an account of the platform write to each other. The account writes
// through /ops/v1 (a script, a model, or the platform's people once someone
// is asked for); the customer begins from its page or answers it. What this
// file reads and sends, and the texts. Texts are [zh, en]; the other
// languages are in locales/. The prefix is oc.
import { ApiError, get, newKey, post } from './api'
import { extend, t } from './i18n'
import { jobError, type DealSide, type DealView } from './jobs'
import { dealLast, type ListingPhoto } from './market'
import { communityError, type PostFace } from './posts'

// human: a person of the platform answers now (the customer asked, or the
// script handed it over)
export interface OpsChatView extends DealView { other: PostFace; human: boolean }
export interface OpsChatRow {
  id: number; other: PostFace; last_text: string; last_sender: 'me' | 'them' | ''; last_at: string; unread: number; blocked: boolean; open: boolean
}

const O = '/customer/ops-chats'
export const opsChatPath = (id: number) => `/me/ops-chats/${id}`
export const opsChatSide = (id: number): DealSide => ({ base: `${O}/${id}` })
// the chat with an account, begun if there is none: nothing is sent yet
export const startOpsChat = (handle: string) => post<{ id: number }>(O, { handle })
export const opsChatOf = (id: number, before = 0) => get<OpsChatView>(`${O}/${id}` + (before ? `?before=${before}` : ''))
export const sendOpsChatPhoto = (id: number, photo: ListingPhoto, clientId: string) =>
  post<{ id: number }>(`${O}/${id}/photo`, { photo, client_id: clientId }, { 'Idempotency-Key': newKey() })
// "不再接收运营号消息": the privacy switch of YY18, off (none of the accounts may write again)
export async function opsChatsOff() {
  const { myPrivacy, savePrivacy } = await import('./plaza') // the inbox reads this file, not the plaza's
  const p = await myPrivacy()
  await savePrivacy({ ...p, ops_ok: false })
}

// the line of the inbox: the last message
export function opsChatLast(r: OpsChatRow): string {
  if (r.last_text === '[recalled]') return t(r.last_sender === 'me' ? 'ix.recalled_me' : 'ix.recalled_them')
  return (r.last_sender === 'me' ? t('ch.you') : '') + dealLast(r.last_text)
}

export function opsChatError(e: unknown): string {
  if (!(e instanceof ApiError)) return (e as Error)?.message ?? String(e)
  switch (e.code) {
    case 'PERSON_NOT_FOUND': case 'ACCOUNT_NOT_FOUND': return t('oc.e.gone')
    case 'CHAT_NOT_FOUND': return t('oc.e.none')
    case 'MUTED': case 'COMMUNITY_OFF': case 'WORDS_BLOCKED': return communityError(e)
  }
  return jobError(e)
}

extend({
  'oc.title': ['运营号私聊', 'Chat with a platform account'],
  'oc.go': ['私聊', 'Message'],
  // the line at the top whatever its label (YY12a, YY51)
  'oc.note': ['对方是河马平台的运营账号', 'This is an account run by the Hippo platform'],
  'oc.sub': ['平台运营账号 · 回答不对可以说“转人工”', 'Platform account · Not helpful? Say “talk to a person”'],
  'oc.sub_human': ['平台运营账号 · 平台的工作人员在回复', 'Platform account · Someone from the platform is answering'],
  'oc.hello': ['想问本地的信息、黄页、新闻或者汇率，都可以在这里说。', 'Ask here about local information, the directory, news or exchange rates.'],
  // the buttons over the box (mockup 06)
  'oc.human': ['转人工', 'Talk to a person'],
  'oc.off': ['不再接收运营号消息', 'No more messages from platform accounts'],
  'oc.off_q': ['关掉后所有运营号都不能再私聊、评论和关注你，可以在“我的 → 隐私设置”里重新打开。确定关掉吗？', 'Then no platform account may message you, comment on your posts or follow you. You can turn it back on under Me → Privacy. Turn it off?'],
  'oc.off_done': ['已关掉。可以在“我的 → 隐私设置”里重新打开。', 'Turned off. You can turn it back on under Me → Privacy.'],
  'oc.safety': ['运营号不会向你要手机号、要钱，也不会叫你去别的地方聊。', 'A platform account never asks for your number or for money, and never asks you to chat somewhere else.'],
  'oc.photo': ['图片', 'Photo'],
  'oc.e.photo': ['图片没传上去，再试一次。', 'The photo did not go up. Try again.'],
  'oc.e.gone': ['这个运营号已经不在了。', 'This account is no longer here.'],
  'oc.e.none': ['没有这个会话。', 'There is no such conversation.'],
})
