// The customer's inbox (docs/IM_UX_DESIGN.md §5): every conversation, store,
// platform support, riders, groups, listings, job applications and the
// notices, in one list. The server puts it together and decides what is red
// (internal/app/inbox.go); this file reads it and says each row in words.
import { get, post, put } from './api'
import { extend, t, pick, intlTag } from './i18n'
import { lastLine, lastTick, type ChatThread } from './chat'
import { riderLastLine, type RiderChatCard } from './riderChat'
import type { MyGroup } from './groups'
import type { DealRow } from './market'
import './homesNav' // a home's conversation
import type { DMRow } from './dm'
import type { YpChatRow } from './yp'
import type { OpsChatRow } from './opsChat'
import type { TeleChat } from './telegram'
import type { MyApplication } from './jobs'
// what the other channels say of their conversations: not from their own files, whose words are many
import { brandName, dealLast, dmPath, groupLastLine, opsChatPath, phaseName, statusName, talkLast, ypChatPath } from './im/rowTalk'
import { teleLast, telePath } from './im/teleTalk'
import type { HiringConv } from './personHire'
import { messageText, type Message } from './views/me/me'
import './views/me/messageStrings' // the texts of the notices messageText reads: here and not in me.ts, see there
import { ownSite, ownSlug } from './site'
import type { Presence } from './presence'
import { convId } from './im/inboxRows'
import './cardSends' // the store's offer line

// hiring: an application to the customer's own job (docs/OPEN_HIRING_DESIGN.md §9)
// dm: a private chat with a group mate (docs/USER_GROUP_DESIGN.md §21)
// yp: a conversation of a 黄页 entry, 站内咨询 (docs/YELLOW_PAGES_DESIGN.md HY13)
// ops: a conversation with an account of the platform (docs/OPS_API_DESIGN.md YY51)
// telegram: someone on Telegram, through the customer's own bot (docs/TELEGRAM_DESIGN.md)
export type InboxKind = 'store' | 'support' | 'rider' | 'group' | 'deal' | 'job' | 'hiring' | 'dm' | 'yp' | 'ops' | 'telegram' | 'notices'
export interface InboxFace { slug?: string; name: string; name_en?: string; logo?: string; color?: string }
export interface InboxRow {
  kind: InboxKind; id: number; at: string
  key?: string // a rider chat: its order's number, id being 0 (docs/ORDER_NO_DESIGN.md §5.2)
  unread: number; red: boolean; official?: boolean
  pinned: boolean; muted: boolean; muted_until?: string; archived: boolean; marked: boolean
  active: boolean; closed: boolean
  presence?: Presence // whether the other side is online, or when they were (docs/IM_UX_DESIGN.md §6.18)
  store?: ChatThread; face?: InboxFace; rider?: RiderChatCard; group?: MyGroup; deal?: DealRow; job?: MyApplication; hiring?: HiringConv; dm?: DMRow; yp?: YpChatRow; ops?: OpsChatRow; telegram?: TeleChat; notice?: Message
}
// 陌生消息 (docs/CONTACTS_DESIGN.md §6): how many wrote, how many of them are not read, two names and the latest
export interface InboxStrangers { n: number; new: number; names: string[]; at: string }
// telegram: the customer's bot: one that works (has), none though they may have one, or why it does not work (HT7)
export interface Inbox { rows: InboxRow[]; unread: number; archived_unread: number; pins: number; strangers?: InboxStrangers; telegram?: 'has' | 'none' | 'bad_token' | 'stopped' }
export interface InboxPrefIn { pin?: boolean; mute?: '8h' | '1w' | 'always' | 'off'; archive?: boolean; unread?: boolean; delete?: boolean }

export { convId, convKey, fullKey, mergeInbox } from './im/inboxRows'

// On a store's own page the inbox keeps to that store (§5.9).
const site = () => ownSite() ? `?site=${encodeURIComponent(ownSlug())}` : ''
export const loadInbox = () => get<Inbox>('/customer/inbox' + site())
// loadInboxRows reads these rows alone (their convKey), with the numbers of
// the whole list: the ones a hint named (docs/IM_PERF_DESIGN.md LT9). One
// that does not come back is not on the list (any more).
export const INBOX_ROWS_MOST = 40
export const loadInboxRows = (keys: string[]) => get<Inbox>('/customer/inbox?' + [...(ownSite() ? [`site=${encodeURIComponent(ownSlug())}`] : []), ...keys.map(k => `conv=${encodeURIComponent(k)}`)].join('&'))
export const setInboxPref = (r: InboxRow, body: InboxPrefIn) => put<Inbox>(`/customer/inbox/${r.kind}/${convId(r)}${site()}`, body)
// 全部标为已读 (docs/READ_RECEIPT_DESIGN.md §9): the list in view, the archive or the rest
export const readAllInbox = (archived: boolean) => post<Inbox>('/customer/inbox/read-all' + site(), { archived })

// 全部不理会 of the 陌生消息
export const leaveAllStrangers = () => post<{ n: number }>('/customer/strangers/ignore-all')

export const INBOX_PIN_MAX = 3
export type InboxFilter = 'all' | 'unread' | 'order' | 'group' | 'deal' | 'telegram'
export const INBOX_FILTERS: InboxFilter[] = ['all', 'unread', 'order', 'group', 'deal', 'telegram']
export function inFilter(r: InboxRow, f: InboxFilter): boolean {
  switch (f) {
    case 'unread': return r.unread > 0 || r.marked
    case 'order': return r.active
    case 'group': return r.kind === 'group'
    case 'deal': return r.kind === 'deal' || r.kind === 'job' || r.kind === 'hiring'
    case 'telegram': return r.kind === 'telegram'
    default: return true
  }
}

// rowName is the name in bold: the store (its brand), the rider, the group,
// the other side of a listing, the brand that is hiring.
// merchantRow: the other side is a store's own account (its chat, a job it
// offers), shown with the "商家" badge (views/im/MerchantBadge.vue)
export const merchantRow = (r: InboxRow) => r.kind === 'store' || r.kind === 'job'

export function rowName(r: InboxRow): string {
  switch (r.kind) {
    case 'store': return r.face ? pick(r.face.name, r.face.name_en ?? '') : r.store?.store_name ?? ''
    case 'support': return t('sp.title')
    case 'rider': return r.rider?.peer || t('rc.rider')
    case 'group': return r.group?.name ?? ''
    case 'deal': return r.deal?.other.name ?? ''
    case 'job': return r.job ? brandName(r.job.job.store.brand) : ''
    case 'hiring': return r.hiring?.name || t('ix.them')
    case 'dm': return r.dm?.remark || r.dm?.other.name || ''
    case 'yp': return r.yp?.other.name ?? ''
    case 'ops': return r.ops?.other.name ?? ''
    case 'telegram': return r.telegram?.name ?? ''
    case 'notices': return t('ix.notices')
  }
}

// rowLast is the second line: the last message, as each list says it.
export function rowLast(r: InboxRow): string {
  switch (r.kind) {
    case 'store': case 'support': return r.store ? lastLine(r.store, 'customer') : ''
    case 'rider': return r.rider ? riderLastLine(r.rider, 'customer') : ''
    case 'group': return r.group ? groupLastLine(r.group.last_kind, r.group.last_text) : ''
    case 'deal': return r.deal ? talkLast(r.deal) : ''
    case 'job': return dealLast(r.job?.last_text ?? '')
    case 'hiring': return r.hiring ? talkLast(r.hiring) : ''
    case 'dm': return r.dm ? talkLast(r.dm) : ''
    case 'yp': return r.yp ? talkLast(r.yp) : ''
    case 'ops': return r.ops ? talkLast(r.ops) : ''
    case 'telegram': return r.telegram ? teleLast(r.telegram) : ''
    case 'notices': return r.notice ? messageText(r.notice).title : ''
  }
}

// mine: the last message is the customer's own, read by the other side or not
export function rowMine(r: InboxRow): 'read' | 'sent' | '' {
  if ((r.kind !== 'store' && r.kind !== 'support') || !r.store || r.store.last_sender !== 'customer') return ''
  // by the message's number: how far the other side read (docs/READ_RECEIPT_DESIGN.md §12.1)
  return lastTick(r.store, 'customer') || 'sent'
}

export interface RowTag { text: string; tone: '' | 'warn' | 'rider' | 'group' | 'info' | 'promo' }
// rowTag is the small third line: the order under way, the store's offer,
// whose rider, the group's size, the listing, the job.
export function rowTag(r: InboxRow): RowTag | null {
  switch (r.kind) {
    case 'store':
      // the store's offer first: the customer should see an advert for what it is (CARD_MESSAGE_DESIGN §8.4)
      if (r.store?.promo) return { text: t('mst.promo_line'), tone: 'promo' }
      if (r.store?.order) return { text: `#${r.store.order.public_no} ${t('s.' + r.store.order.status)}`, tone: 'warn' }
      return null
    case 'rider': {
      const c = r.rider
      if (!c) return null
      return { text: `${c.store} · #${c.public_no}${c.open ? '' : ' · ' + t('ix.closed')}`, tone: 'rider' }
    }
    case 'group': return r.group ? { text: t('ix.members', { n: r.group.members }), tone: 'group' } : null
    case 'deal': {
      const d = r.deal
      if (!d) return null
      if (d.kind === 'house' && d.house) return { text: `${d.house.title} · ${d.side === 'seller' ? t('fy.you_lister') : t('fy.pin.' + d.house.deal)}`, tone: 'info' }
      return { text: `${d.listing.title} · ${d.side === 'seller' ? t('xz.you_seller') : phaseName(d.listing.phase)}`, tone: 'info' }
    }
    case 'job': return r.job ? { text: `${r.job.job.title} · ${statusName(r.job.status)}`, tone: 'info' } : null
    case 'hiring': return r.hiring ? { text: `${r.hiring.job_title} · ${statusName(r.hiring.status)}`, tone: 'info' } : null
    case 'dm': return { text: t('dm.tag'), tone: 'group' }
    // the entry asked about; the keeper's side says so
    case 'yp': return r.yp ? { text: r.yp.side === 'keeper' ? `${r.yp.name} · ${t('xz.you_seller')}` : r.yp.name, tone: 'info' } : null
    // where they are, by the name others find them under there (HT8)
    case 'telegram': return { text: r.telegram?.username ? '@' + r.telegram.username : '', tone: 'info' }
    default: return null
  }
}
// the word before the tag
export function tagLabel(r: InboxRow): string {
  return r.kind === 'telegram' ? 'Telegram' : r.kind === 'rider' ? t('rc.rider') : r.kind === 'group' ? t(r.group?.kind === 'own' ? 'ug.tag' : 'grp.tag') : r.kind === 'deal' ? t('ix.deal') : r.kind === 'job' ? t('dl.apps') : r.kind === 'hiring' ? t('ix.hiring') : r.kind === 'yp' ? t('yp.chat.tag') : ''
}

// rowLink opens the conversation. Chat pages keep their addresses for now.
export function rowLink(r: InboxRow): string {
  switch (r.kind) {
    case 'store': return `/chat/${r.store?.slug ?? ''}`
    case 'support': return '/me/support/chat'
    case 'rider': return `/chat/rider/${r.rider?.token ?? ''}`
    case 'group': return `/groups/${r.id}`
    case 'deal': return `/me/deals/${r.id}`
    case 'job': return `/me/jobs/${r.id}`
    case 'hiring': return `/me/hiring/a/${r.id}`
    case 'dm': return dmPath(r.id)
    case 'yp': return ypChatPath(r.id)
    case 'ops': return opsChatPath(r.id)
    case 'telegram': return telePath(r.id)
    case 'notices': return '/messages/notices'
  }
}

// when: today the time, then "yesterday", the day of the week, the date
export function when(at: string): string {
  if (!at || at.startsWith('0001')) return ''
  const d = new Date(at), now = new Date()
  const start = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime()
  const days = Math.round((start(now) - start(d)) / 86400000)
  const tag = intlTag()
  if (days <= 0) return d.toLocaleTimeString(tag, { hour: '2-digit', minute: '2-digit', hour12: false })
  if (days === 1) return t('ix.yesterday')
  if (days < 7) return d.toLocaleDateString(tag, { weekday: 'short' })
  return d.getFullYear() === now.getFullYear() ? `${d.getMonth() + 1}/${d.getDate()}` : `${d.getFullYear()}/${d.getMonth() + 1}/${d.getDate()}`
}

// markRead is "mark read" on a row: the conversation is read as if it was
// opened, and the customer's own mark goes.
export async function markRead(r: InboxRow) {
  const reads: Promise<unknown>[] = []
  if (r.unread > 0) {
    switch (r.kind) {
      case 'store': if (r.store?.slug) reads.push(post(`/customer/chats/${r.store.slug}/read`)); break
      case 'support': reads.push(post('/customer/support/read')); break
      case 'rider': if (r.rider?.token) reads.push(post(`/customer/rider-chat/${r.rider.token}/read`)); break
      // the server keeps the seq to the group's last message
      case 'group': reads.push(post(`/customer/groups/${r.id}/read`, { seq: Number.MAX_SAFE_INTEGER })); break
      case 'deal': reads.push(post(`/customer/deals/${r.id}/read`)); break
      case 'job': reads.push(post(`/customer/job-applications/${r.id}/read`)); break
      case 'hiring': reads.push(post(`/customer/hire/applications/${r.id}/read`)); break
      case 'dm': reads.push(post(`/customer/dms/${r.id}/read`)); break
      case 'yp': reads.push(post(`/customer/yp-asks/${r.id}/read`)); break
      case 'ops': reads.push(post(`/customer/ops-chats/${r.id}/read`)); break
      case 'telegram': reads.push(post(`/customer/telegram/chats/${r.id}/read`)); break
      case 'notices': reads.push(post('/customer/messages/read', { id: 0 })); break
    }
  }
  await Promise.all(reads)
  if (r.marked) await setInboxPref(r, { unread: false })
}

// what the long press and the swipe offer
export const canDelete = (r: InboxRow) => r.kind === 'store' || r.kind === 'rider' || r.kind === 'deal' || r.kind === 'job' || r.kind === 'hiring' || r.kind === 'dm' || r.kind === 'yp' || r.kind === 'ops' || r.kind === 'telegram'
export const canArchive = (r: InboxRow) => r.kind !== 'notices'

extend({
  'ix.search': ['搜索聊天', 'Search chats'],
  'ix.f_all': ['全部', 'All'], 'ix.f_unread': ['未读', 'Unread'], 'ix.f_order': ['订单', 'Orders'],
  'ix.f_group': ['群', 'Groups'], 'ix.f_deal': ['闲置和招聘', 'Second-hand & jobs'],
  'ix.hiring': ['我的招聘', 'My hiring'],
  'ix.archived': ['已归档', 'Archived'],
  'ix.archived_note': ['归档的聊天来了新消息也留在这里；和进行中订单有关的消息会让它回到列表。骑手会话结束 24 小时、闲置和应聘结束后会自动归档。',
    'Archived chats stay here when new messages come, except messages about an order under way. Rider chats are archived a day after they end, listings and applications when they end.'],
  'ix.notices': ['通知', 'Notices'],
  'ix.pin': ['置顶', 'Pin'], 'ix.unpin': ['取消置顶', 'Unpin'],
  'ix.mute': ['免打扰', 'Mute'], 'ix.unmute': ['取消免打扰', 'Unmute'],
  'ix.mute_8h': ['8 小时', '8 hours'], 'ix.mute_1w': ['1 周', '1 week'], 'ix.mute_always': ['一直', 'Always'],
  'ix.mute_hint': ['免打扰的聊天不推送提醒，数字变成灰色，不算进底部的数字', 'Muted chats send no reminders; their number turns grey and is not counted'],
  'ix.archive': ['归档', 'Archive'], 'ix.unarchive': ['移出归档', 'Unarchive'],
  'ix.read': ['标为已读', 'Mark read'], 'ix.unread': ['标为未读', 'Mark unread'],
  'ix.delete': ['删除聊天', 'Delete chat'],
  'ix.delete_hint': ['只从你的列表删除，对方再发消息会重新出现', 'Only from your list: it comes back with their next message'],
  'ix.pin_limit': ['最多置顶 3 个聊天，先取消一个', 'You can pin up to 3 chats. Unpin one first'],
  'ix.more': ['更多', 'More'],
  'ix.none': ['还没有聊天。下单后可以在这里联系店铺和骑手，也可以随时找平台客服。', 'No chats yet. After you order, talk to the store and the rider here, or write to support at any time.'],
  'ix.start_t': ['想问店家点什么？', 'Something to ask a store?'],
  'ix.start_s': ['在店铺页点“联系商家”就能直接聊，问商品、改地址、催单都可以', 'Tap "Contact store" on a store\'s page to chat: ask about items, change the address or chase an order'],
  'ix.go_home': ['去首页找店', 'Find a store'], 'ix.go_home_s': ['看看附近在营业的店', 'Stores open nearby'],
  'ix.go_support': ['联系平台客服', 'Platform support'], 'ix.go_support_s': ['退款、投诉找我们', 'Refunds and complaints'],
  'ix.none_filter': ['这里没有聊天', 'No chats here'],
  'ix.none_archived': ['没有归档的聊天', 'No archived chats'],
  'ix.closed': ['已结束', 'Ended'],
  'ix.members': ['{n} 人', '{n} members'],
  'ix.deal': ['闲置', 'Second-hand'],
  'ix.muted': ['已免打扰', 'Muted'], 'ix.pinned': ['已置顶', 'Pinned'],
  // the tabs over the lists, and 陌生消息 (docs/CONTACTS_DESIGN.md); what those lists say is in people.ts
  'ix.t_chats': ['聊天', 'Chats'], 'ix.t_contacts': ['联系人', 'Contacts'], 'ix.t_groups': ['群聊', 'Groups'],
  'ix.find_people': ['搜名字、备注', 'Search names'], 'ix.find_groups': ['搜群名', 'Search groups'],
  'ix.strangers': ['陌生消息', 'Message requests'],
  'ix.s_who': ['{names} 等 {n} 人', '{names} and others ({n})'],
  'ix.s_all': ['全部不理会', 'Ignore all'],
  'ix.s_all_q': ['{n} 条陌生消息都不理会？对方不会知道，以后也不会再提醒你。', 'Ignore all {n} requests? The senders are not told, and you are not reminded again.'],
})
