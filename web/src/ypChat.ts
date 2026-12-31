// 站内咨询 of the directory (docs/YELLOW_PAGES_DESIGN.md HY13, §22.5): what
// the conversation's page and the inbox need. Apart from yp.ts, so that the
// directory's lists do not carry the words of the jobs and of 二手闲置, whose
// conversations these are like.
import { ApiError, get, newKey, post } from './api'
import { t } from './i18n'
import { jobError, type DealSide, type DealView } from './jobs'
import { dealLast, type ListingPhoto } from './market'
import { communityError, type PostFace } from './posts'
import type { YpCard, YpChatRow } from './yp'
import './yp'

// 站内咨询 (HY13, §22.5): a conversation of an entry, the asker's and its
// keeper's, as a listing's (jobs/DealChat.vue). The first message opens it.
// side: asker (who asks), keeper (whose entry it is); gone: the entry was
// deleted or taken down; moved: another keeps it now than the one asked: the
// conversation only read
export interface YpChatView extends DealView { side: 'asker' | 'keeper'; entry: YpCard; other: PostFace; gone?: boolean; moved?: boolean }
const YC = '/customer/yp-asks'
export const ypChatSide = (id: number): DealSide => ({ base: `${YC}/${id}` })
export const ypChatOf = (id: number, before = 0) => get<YpChatView>(`${YC}/${id}` + (before ? `?before=${before}` : ''))
export const sendYpChatPhoto = (id: number, photo: ListingPhoto, clientId: string) =>
  post<{ id: number }>(`${YC}/${id}/photo`, { photo, client_id: clientId }, { 'Idempotency-Key': newKey() })
// the line of the inbox: the last message
export function ypChatLast(r: YpChatRow): string {
  if (r.last_text === '[recalled]') return t(r.last_sender === 'me' ? 'ix.recalled_me' : 'ix.recalled_them')
  return (r.last_sender === 'me' ? t('ch.you') : '') + dealLast(r.last_text)
}
export function ypChatError(e: unknown): string {
  if (e instanceof ApiError) {
    const d = (e.details ?? {}) as Record<string, any>
    switch (e.code) {
      case 'YP_NO_ASK': return t('yp.chat.e.no_ask')
      case 'YP_NOT_FOUND': return t('yp.e.gone')
      case 'DAILY_LIMIT': if (d.what === 'yp_asks') return t('yp.chat.e.daily', { n: d.limit ?? 0 }); break
      case 'MUTED': case 'COMMUNITY_OFF': case 'COMMUNITY_PAUSED': case 'WORDS_BLOCKED': return communityError(e)
    }
  }
  return jobError(e)
}
