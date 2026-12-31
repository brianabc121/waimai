// Customer groups (docs/CUSTOMER_GROUP_DESIGN.md): a brand's groups its
// customers join by a code, talk in and get the store's news. The messages go
// through this system's own API and stream, not OpenIM (§17.1).
import { ApiError, del, get, patch, post, put, upload } from './api'
import type { CardRef, CardView } from './cards'
import type { DeskSeen, MsgReact, ReadMark } from './chat'
import './groupHome' // its words: a group's own posts (gh.*)
import { extend, intlTag, t } from './i18n'
import './im/msgs' // "已撤回"
import { shrink } from './photo'
import { communityError, type FeedPost, type PostFace } from './posts'
import type { GroupSys, OwnInfo, OwnMeetupInfo } from './ownGroups'
import type { OwnPoll, OwnPollIn } from './ownPolls'
import type { GOrderCard, GOrderIn } from './groupOrders'
import { deviceID } from './postStats'
import { stickerLine, type StickerView } from './stickers'
import { toUnicode } from './zawgyi'

// admins: in a group customers made, only its owner and admins speak
export type Speak = 'all' | 'ordered' | 'staff' | 'admins'
// kind own: a group customers made (ownGroups.ts): no brand; its picture is avatar or, without one, its first members' faces
export interface GroupFace { id: number; name: string; intro: string; members: number; speak: Speak; brand: PostFace; brand_id: number; status: string; kind?: 'own'; avatar?: string; faces?: PostFace[] }
// role: in a group customers made, its owner or an admin
export interface GroupWho { kind: 'customer' | 'staff'; handle?: string; name: string; avatar?: boolean; owner?: boolean; customer_id?: number; role?: 'owner' | 'admin' }
export interface GroupQuote { seq: number; name: string; kind: string; text: string }
export interface GroupMsg {
  id: number; seq: number; who: GroupWho; mine?: boolean
  kind: 'text' | 'sticker' | 'image' | 'cards' | 'perk' | 'post' | 'deleted' | 'sys' | 'voice' | 'poll' | 'gorder' | 'video'
  // in a group customers made: its owner or an admin @-ed everyone; a grey line (kind sys)
  at_all?: boolean; sys?: GroupSys
  // a poll (kind poll) a member of a group customers made started (ownPolls.ts)
  poll?: OwnPoll
  // a group order (kind gorder) a member of a group customers made started (groupOrders.ts)
  gorder?: GOrderCard
  // a voice message (kind voice) of a group customers made; gone: its file was kept as long as files are
  voice?: { src?: string; sec: number; gone?: boolean }
  // a video (kind video, docs/CHAT_VIDEO_DESIGN.md 第 26 节)
  video?: GroupVideo
  // kind post: the store's post to the group it tells of (docs/PROFILE_MOMENTS_DESIGN.md §7.4)
  post?: number
  body?: string; sticker?: StickerView; image?: string; cards?: CardView[]
  // a perk's card (kind perk), its words in body; offer: one of the store's offers of the day (the desk alone sees it)
  perk?: PerkView; offer?: boolean
  reply?: GroupQuote; mentions?: string[]; at_me?: boolean; at_store?: boolean
  // published; pending (a picture the platform looks at: its sender alone sees it); folded (reported)
  status: string; deleted_by?: string; client_id?: string; reports?: number; sent_at: string
  // its sender took it back (a message deleted by them, docs/IM_UX_DESIGN.md §6.9); how many reacted with each emoji, never who (§6.8)
  recalled?: boolean; reacts?: MsgReact[]
  // the store keeps it on the group's home (精华, docs/PROFILE_MOMENTS_DESIGN.md §7.5)
  picked?: boolean
  // the store's desk alone (docs/READ_RECEIPT_DESIGN.md §7): of the store's message how many members read it;
  // of a customer's, when someone at the store first saw it and who (§6.1)
  views?: GroupViews; read_at?: string; read_by?: string
}
// A video sent in a group. gone: its file was kept as long as the chats'
// videos are; held: the reader's own, which the model kept from the group
// (pending): the minute it saw and why; appealed, the platform looks at it.
export interface GroupVideo { src?: string; poster?: string; sec: number; size?: number; w?: number; h?: number; gone?: boolean; held?: GroupVideoHeld }
export interface GroupVideoHeld { rule: number; why: string; marks: { t: number; note: string }[]; appealed?: boolean }
// of the members in the group when the store's message went out who are still in it, how many read it
export interface GroupViews { read: number; of: number }
export interface GroupMe {
  member: boolean; can_send: boolean; why?: string; until?: string; slow_secs: number; wait_secs: number
  gate?: string[]; nickname: string; notify: boolean; joined_at?: string; left_how?: string; read_seq: number
}
export interface GroupNote { text: string; cards: CardView[]; at?: string }
export interface GroupView {
  group: GroupFace; code: string; notice?: GroupNote; welcome?: GroupNote; me: GroupMe; messages: GroupMsg[]
  more: boolean; gone: number[]; hidden: GroupWho[]; history_days: number; slug: string
  folded?: number[] // of an own group: those of gone that were reported and wait for the platform
  gift?: GiftGot // the joining gift they got, shown with the welcome (§10.1)
  join_gift?: GiftOffer // the brand's joining gift a friend gets now: on the member's QR card (§7.6)
  // changes with everything on the page but its messages (GroupNews)
  state: string
  // the messages the page has that were recalled or reacted to since it last read, and when this was read
  changed?: GroupMsg[]; now?: number
  home_new?: boolean // the group's home has 动态 the member has not seen: a dot on its picture (PROFILE_MOMENTS_DESIGN §7.9)
  store_read: number // the store's desk saw up to this message: the member's own are ✓✓ "店员看过" (READ_RECEIPT_DESIGN §7)
  own?: OwnInfo // the rest of a group customers made
  meetup?: OwnMeetupInfo // a store's group of its meetup, for now (docs/MEETUP_GROUP_DESIGN.md HZ89)
  video?: boolean // this server makes videos: "视频" in the "+" (docs/CHAT_VIDEO_DESIGN.md 第 26 节)
}
// what the page fetches on a hint (§17.6): only the new; a new state means read the whole group again
export interface GroupNews { messages: GroupMsg[]; gone: number[]; folded?: number[]; state: string; changed?: GroupMsg[]; now?: number; store_read: number }
export interface GroupJoinInfo {
  code: string; group?: GroupFace; full: boolean; signed_in: boolean; mine?: GroupFace; banned: boolean; closed: boolean; store: string; slug: string
  gift?: GiftOffer // the joining gift this customer would get
  // the brand's latest public posts, how many of the group's own (docs/PROFILE_MOMENTS_DESIGN.md §7.8)
  preview?: { posts: FeedPost[]; group_posts: number; picks: number; perks: number }
}
export interface MyGroup extends GroupFace {
  last_kind: string; last_text: string; last_at: string | null; unread: number; alert?: 'at' | 'reply' | 'rush'; new_notice: boolean; notify: boolean
  // a group customers made: the requests waiting for its owner or admin, and what the member is told of (all, mention, off)
  requests?: number; notify_mode?: string
}
export interface GroupEntry { code: string; name: string; members: number; mine?: number }

// ---- perks (§10): the joining gift, group coupons, rushes and polls ----
export type CouponKindG = 'store_free' | 'store_threshold' | 'store_delivery'
export const GIFT_KINDS: CouponKindG[] = ['store_free', 'store_threshold', 'store_delivery']
export interface GiftOffer { kind: CouponKindG; value: number; threshold: number; valid_days: number; currency: string }
export interface GiftGot { coupon_id: number; kind: CouponKindG; value: number; threshold: number; currency: string; expires_at: string; status: 'unused' | 'used' | 'expired' }
export interface PollOptionView { text: string; item_id?: number; pic?: string; count?: number; price?: number; currency?: string }
// PerkRun is a 商家拼单 as its card in a group shows it (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ13)
export interface PerkRun {
  id: number; code: string; mode: 'drop' | 'pickup' | 'own'; place_name?: string; serve_at: string; closes_at: string; fee: number; min_order: number
  currency: string; timezone: string; orders: number; counted: number; max_orders?: number; need_orders?: number; pay: 'any' | 'first'
  status: 'open' | 'closed' | 'failed' | 'cancelled' | 'done'; note?: string; pic?: string; goods?: string[]; my_run_no?: number
}
// PerkView is a perk as whoever opens it sees it now. state: ok, early (a rush not started), gone (all claimed), ended
export type PerkKind = 'coupon' | 'rush' | 'poll' | 'run'
export interface PerkView {
  id: number; kind: PerkKind; state: 'ok' | 'early' | 'gone' | 'ended'; slug: string
  coupon_kind?: CouponKindG; name?: string; value?: number; threshold?: number; valid_days?: number; currency?: string
  total?: number; left?: number; starts_at?: string; claimed?: boolean; mine_id?: number; reminded?: boolean
  question?: string; options?: PollOptionView[]; multi?: boolean; ends_at?: string; voted?: number[]; changes_left?: number; voters?: number
  // the store's: how it went
  claims?: number; used?: number; spent?: number; gone_secs?: number; groups?: number[]; sent_at?: string; batch_id?: number; result_sent?: boolean
  // a 商家拼单 (SJ13): the run as it is now
  run?: PerkRun
}
export const groupPerks = (ids: number[]) => get<{ perks: PerkView[] }>(`/customer/group-perks?ids=${ids.join(',')}`)
export const claimGroupPerk = (id: number) => post<{ id: number }>(`/customer/group-perks/${id}/claim`)
export const remindGroupPerk = (id: number, on: boolean) => post(`/customer/group-perks/${id}/remind`, { on })
export const voteGroupPoll = (id: number, choices: number[]) => post<PerkView>(`/customer/group-perks/${id}/vote`, { choices })
export const tapGroupMsg = (id: number, seq: number) => post(`/customer/groups/${id}/tap`, { seq })

export const GROUP_TEXT_MAX = 500
// where a customer joined from; share is a QR card or link a member passed on
export const GROUP_SOURCES = ['store', 'order', 'qr', 'invite', 'post', 'share'] as const
export const GROUP_REPORT_REASONS = ['spam', 'scam', 'harass', 'fake', 'sexual', 'privacy', 'other'] as const
// a video's own two, before "other" (docs/CHAT_VIDEO_DESIGN.md §11)
export const GROUP_VIDEO_REASONS = ['spam', 'scam', 'harass', 'fake', 'sexual', 'privacy', 'copied', 'video', 'other'] as const
export const groupReasonLine = (r: string) => t(r === 'copied' || r === 'video' ? 'grp.r.' + r : 'fd.r.' + r)

// ---- customers ----
const C = '/customer/groups'
export const groupJoinInfo = (code: string) => get<GroupJoinInfo>(`/groups/join-info?code=${encodeURIComponent(code)}`)
export const storeGroupEntry = (slug: string, brand = 0) =>
  get<{ group: GroupEntry | null }>(`/stores/${encodeURIComponent(slug)}/group${brand ? '?brand=' + brand : ''}`)
export const myGroups = () => get<{ groups: MyGroup[] }>(C)
export const joinGroup = (code: string, source: string, move = false) =>
  post<{ group_id: number; already: boolean; gift?: GiftGot }>(`${C}/join`, { code, source, move, device: deviceID() })
export const groupPage = (id: number, q: { after?: number; before?: number; since?: number } = {}) =>
  get<GroupView>(`${C}/${id}?after=${q.after ?? 0}&before=${q.before ?? 0}` + (q.after && q.since ? `&since=${q.since}` : ''))
// read: how far the member read, told along with it (docs/IM_PERF_DESIGN.md LT10)
export const groupNews = (id: number, after: number, since = 0, read = 0) => {
  const q = `?after=${after}&news=1` + (since ? `&since=${since}` : '')
  return read ? post<GroupNews>(`${C}/${id}/news${q}`, { seq: read }) : get<GroupNews>(`${C}/${id}${q}`)
}
// taking back one's message within 15 minutes, and one's reaction ("" takes it back)
export const recallGroupMsg = (id: number, seq: number) => post(`${C}/${id}/messages/${seq}/recall`)
export const reactGroupMsg = (id: number, seq: number, emoji: string) => put(`${C}/${id}/messages/${seq}/reaction`, { emoji })
export const groupLive = (id: number) => `${C}/${id}/events`
export const groupRead = (id: number, seq: number) => post(`${C}/${id}/read`, { seq })
// the reactions to my messages seqs were seen (docs/READ_RECEIPT_DESIGN.md §9)
export const groupReactsSeen = (id: number, seqs: number[]) => post(`${C}/${id}/reacts-seen`, { seqs })
export const leaveGroup = (id: number) => post(`${C}/${id}/leave`)
export const groupNotify = (id: number, on: boolean) => post(`${C}/${id}/notify`, { on })
export const hideInGroup = (id: number, seq: number) => post(`${C}/${id}/hide`, { seq })
export const unhideInGroup = (id: number, handle: string) => del(`${C}/${id}/hide/${encodeURIComponent(handle)}`)
export const reportInGroup = (id: number, seq: number, reason: string, note: string) => post(`${C}/${id}/report`, { seq, reason, note })
// the sender of a video the model kept from the group asks the platform to look at it, once
export const appealGroupVideo = (id: number, seq: number, text: string) => post(`${C}/${id}/messages/${seq}/appeal`, { text })

// What a customer or the store sends: words (with an answer, an @), a sticker, a picture or cards.
export interface GroupSend {
  kind: 'text' | 'sticker' | 'image' | 'cards' | 'voice' | 'poll' | 'gorder'; body?: string; image?: string; cards?: CardRef[]
  // kind voice (a group customers made): the token of what was recorded for the group
  voice?: string
  // kind poll (a group customers made): the poll to start
  poll?: OwnPollIn
  // kind gorder (a group customers made): the group order to start
  gorder?: GOrderIn | { cart: number }
  reply_to?: number; at_store?: boolean; mentions?: number[]; client_id: string
  // in a group customers made: the members @-ed, by their pages' numbers; everyone (its owner and admins)
  at?: string[]; at_all?: boolean
}
async function fixed(s: GroupSend): Promise<GroupSend> {
  // Zawgyi-encoded Burmese is stored as Unicode, like everything customers write
  if (s.kind !== 'text' || !s.body) return s
  return { ...s, body: await toUnicode({ text: s.body }).then(r => r.body.text, () => s.body!) }
}
export const sendToGroup = async (id: number, s: GroupSend) => post<GroupMsg>(`${C}/${id}/messages`, await fixed(s))
export async function groupPicture(path: string, file: File): Promise<{ token: string; review: string }> {
  let small: Blob
  try { small = await shrink(file) } catch { throw new ApiError(0, 'BAD_IMAGE', t('grp.e.BAD_IMAGE')) }
  return upload<{ token: string; review: string }>(path, small)
}
export const groupImageUrl = (token: string) => `/api/v1/group-images/${token}`

// ---- the store ----
export interface GroupDeskItem {
  id: number; brand_id: number; name: string; intro: string; notice: string; welcome: string; members: number; is_default: boolean
  status: string; speak: Speak; slow_secs: number; muted_until?: string; last_kind: string; last_text: string; last_at: string | null
  unread: number; ats: number; reports: number; code: string; platform_staff_only: boolean; offers_paused_until?: string
  paused_note?: string; staff_only_note?: string; dissolved_note?: string; notice_cards: CardRef[]; welcome_cards: CardRef[]; created_at: string
  news_on?: boolean // members may pass the news on to it (docs/NEWS_DESIGN.md §5.5)
  offers?: OfferRoom // the offers it may still get today (§11.1)
  posts?: { left: number; pings: number } // the store's own posts it may still get today (PROFILE_MOMENTS_DESIGN §7.4)
  marked?: ReadMark // someone at the store marked it unread (READ_RECEIPT_DESIGN §6.3)
  waiting?: DeskSeen // its last question to the store was seen and not answered: 已读未回 (§6.2, §7)
  // a meetup's group (docs/MEETUP_GROUP_DESIGN.md HZ89): pre not signed up yet, asks waiting to come in
  meetup?: { id: number; code: string; title: string; pre: number; asks: number }
}
// OfferRoom: why none now: paused (by the platform), auto_paused (the brake), quiet (night hours) or day_limit
export interface OfferRoom { day: number; sent: number; left: number; why?: string; until?: string; note?: string }
export interface GroupCountry { country_code: string; mode: 'open' | 'staff' | 'closed'; local_only: boolean }
export interface GroupDesk {
  groups: GroupDeskItem[]; brand_codes: Record<string, string>; limits: { max_groups: number; max_members: number }
  country: GroupCountry; history_days: number; slow_steps: number[]; quiet_from: number; quiet_to: number; max_polls: number
  timezone?: string
  receipt_qr?: Record<string, boolean> // the brands whose receipts print their group code (§16)
  // the joining gift each brand gives someone new now, by brand id; none when
  // it is off or the last one was given: what the QR cards and posters say
  join_gifts?: Record<string, GiftOffer>
  video?: boolean // this server makes videos: the staff may send one (docs/CHAT_VIDEO_DESIGN.md 第 26 节)
}
export interface GroupIn {
  brand_id?: number; name?: string; intro?: string; speak?: Speak; slow_secs?: number
  welcome?: string; welcome_cards?: CardRef[]; notice?: string; notice_cards?: CardRef[]; is_default?: boolean; news_on?: boolean
}
export interface GroupMember {
  customer_id: number; handle: string; name: string; avatar: boolean; member_no?: number; orders: number; last_order_at?: string
  joined_at: string; source: string; muted_until?: string; left_at?: string; left_how?: string; removed: number; muted: number; spoke: boolean
}
export interface GroupBan { customer_id: number; name: string; handle: string; by: string; at: string }
export interface GroupLogLine { action: string; customer?: string; source?: string; by?: string; platform: boolean; detail: Record<string, any>; at: string }

const S = (bid: number) => `/merchant/branches/${bid}`
export const deskGroups = (bid: number) => get<GroupDesk>(`${S(bid)}/groups`)
export const deskLive = (bid: number) => `${S(bid)}/groups/events`
export const createGroup = (bid: number, g: GroupIn) => post<{ id: number }>(`${S(bid)}/groups`, g)
export const updateGroup = (bid: number, id: number, g: GroupIn) => patch(`${S(bid)}/groups/${id}`, g)
export const muteAll = (bid: number, id: number, minutes: number) => post(`${S(bid)}/groups/${id}/mute-all`, { minutes })
export const resetGroupCode = (bid: number, id: number) => post<{ code: string }>(`${S(bid)}/groups/${id}/reset-code`)
export const resetBrandCode = (bid: number, brand: number) => post<{ code: string }>(`${S(bid)}/group-codes/reset?brand=${brand}`)
export const dissolveGroup = (bid: number, id: number) => post(`${S(bid)}/groups/${id}/dissolve`)
export const deskMessages = (bid: number, id: number, q: { after?: number; before?: number } = {}) =>
  get<{ messages: GroupMsg[]; more: boolean }>(`${S(bid)}/groups/${id}/messages?after=${q.after ?? 0}&before=${q.before ?? 0}`)
export const deskSend = (bid: number, id: number, s: GroupSend) => post<GroupMsg>(`${S(bid)}/groups/${id}/messages`, s)
export const deskImagePath = (bid: number, id: number) => `${S(bid)}/groups/${id}/images`
export const deskRead = (bid: number, id: number, seq: number) => post(`${S(bid)}/groups/${id}/read`, { seq })
// 已读未读 (docs/READ_RECEIPT_DESIGN.md §7): the counts under the store's messages again, 不用回, 标为未读, 全部标为已读
export const deskViews = (bid: number, id: number, seqs: number[]) =>
  get<{ views: Record<string, GroupViews> }>(`${S(bid)}/groups/${id}/views?seqs=${seqs.join(',')}`)
export const deskSkip = (bid: number, id: number) => put(`${S(bid)}/groups/${id}/skip`, {})
export const deskMark = (bid: number, id: number, unread: boolean) => put(`${S(bid)}/groups/${id}/mark`, { unread })
export const deskReadAll = (bid: number) => post<{ read: number }>(`${S(bid)}/groups/read-all`)
export const deskDelete = (bid: number, id: number, msg: number) => post(`${S(bid)}/groups/${id}/messages/${msg}/delete`)
export const deskReport = (bid: number, id: number, msg: number, reason: string, note: string) =>
  post(`${S(bid)}/groups/${id}/messages/${msg}/report`, { reason, note })
export const groupMembers = (bid: number, id: number, q = '', filter = '') =>
  get<{ members: GroupMember[] }>(`${S(bid)}/groups/${id}/members?q=${encodeURIComponent(q)}&filter=${filter}`)
export const muteMember = (bid: number, id: number, cid: number, minutes: number) => post(`${S(bid)}/groups/${id}/members/${cid}/mute`, { minutes })
export const removeMember = (bid: number, id: number, cid: number) => post(`${S(bid)}/groups/${id}/members/${cid}/remove`)
export const banMember = (bid: number, id: number, cid: number) => post(`${S(bid)}/groups/${id}/members/${cid}/ban`)
export const groupBans = (bid: number, brand: number) => get<{ bans: GroupBan[] }>(`${S(bid)}/group-bans?brand=${brand}`)
export const unbanMember = (bid: number, brand: number, cid: number) => post(`${S(bid)}/group-bans/${cid}/unban?brand=${brand}`)
export const groupLog = (bid: number, id: number) => get<{ log: GroupLogLine[] }>(`${S(bid)}/groups/${id}/log`)
// a code's page; from says where a scan comes from (a member's card: share), none is the store's QR
export const groupLink = (code: string, from = '') => `${location.origin}/g/${code}${from ? `?from=${from}` : ''}`

export interface GroupGift {
  brand_id: number; on: boolean; kind: CouponKindG; value: number; threshold: number; valid_days: number; total: number | null; currency: string
  given: number; used: number; spent: number
}
export interface PerkCoupon { name: string; kind: CouponKindG; value: number; threshold: number; valid_days: number; total: number | null; per_customer: number | null }
export interface PerkPoll { question: string; options: { text: string; item_id?: number }[]; multi: boolean; hours: number }
export interface GroupPerkIn {
  // run_id: a 商家拼单 of the brand still taking orders (SJ10)
  kind: PerkKind; brand_id: number; group_ids: number[]; coupon?: PerkCoupon; starts_in?: number; poll?: PerkPoll; run_id?: number; note: string; dry_run?: boolean
}
// PerkCheck: why: dissolved, closed, paused, auto_paused, quiet, day_limit, polls
export interface PerkCheck { group_id: number; name: string; ok: boolean; why?: string; until?: string; left: number }
export interface GroupPerkOut { perk_id: number; sent: number[]; checks: PerkCheck[]; again?: boolean }
export interface ScheduleWhat { kind: 'text' | 'cards' | 'perk'; body?: string; cards?: CardRef[]; perk?: GroupPerkIn }
export interface GroupScheduleIn { brand_id: number; group_ids: number[]; what: ScheduleWhat; at: string; once_on: string; weekdays: number[] }
export interface GroupSchedule {
  id: number; brand_id: number; group_ids: number[]; what: ScheduleWhat; offer: boolean; at: string; once_on?: string; weekdays: number[]
  next_at: string | null; status: string; last_at: string | null; last_result: string; last_skips: { group_id: number; why: string }[]; by: string
}
export interface GroupCouponStats { given: number; used: number; off: number; sales: number }
export interface GroupStats {
  from: string; to: string; currency: string; members: number; start: number; joins: number; leaves: number; removed: number; leave_rate: number
  speakers: number; messages: number; offers: number; offer_taps: { group_id: number; seq: number; kind: string; text: string; at: string; taps: number }[]
  gift: GroupCouponStats; coupons: GroupCouponStats; rush: GroupCouponStats
  member_orders: number; member_sales: number; group_orders: number; group_sales: number
  days: { day: string; joins: number; leaves: number; messages: number; orders: number }[]
  // of who ordered in the days, who ordered again within 30 days: members against the others (§9.6)
  repurchase?: { members: number; members_again: number; others: number; others_again: number }
}
const Q = (brand: number) => brand ? `?brand=${brand}` : ''
export const groupGift = (bid: number, brand: number) => get<GroupGift>(`${S(bid)}/group-gift${Q(brand)}`)
export const saveGroupGift = (bid: number, g: Omit<GroupGift, 'currency' | 'given' | 'used' | 'spent'>) => put(`${S(bid)}/group-gift`, g)
export const deskPerks = (bid: number, brand: number) => get<{ perks: PerkView[] }>(`${S(bid)}/group-perks${Q(brand)}`)
export const sendGroupPerk = (bid: number, p: GroupPerkIn, key = '') =>
  post<GroupPerkOut>(`${S(bid)}/group-perks`, p, key ? { 'Idempotency-Key': key } : undefined)
export const endGroupPerk = (bid: number, id: number) => post(`${S(bid)}/group-perks/${id}/end`)
// the group code under the receipt (§16)
export interface GroupReceiptCode { code?: string; brand?: string; gift?: GiftOffer }
export const groupReceipt = (bid: number, brand: number) => get<GroupReceiptCode>(`${S(bid)}/group-receipt?brand=${brand}`)
export const setGroupReceipt = (bid: number, brand: number, on: boolean) => put(`${S(bid)}/group-receipt`, { brand_id: brand, on })
export const postPollResult = (bid: number, id: number) => post(`${S(bid)}/group-perks/${id}/result`)
export const groupSchedules = (bid: number, brand: number) => get<{ schedules: GroupSchedule[] }>(`${S(bid)}/group-schedules${Q(brand)}`)
export const saveGroupSchedule = (bid: number, id: number, s: GroupScheduleIn) =>
  id ? put<{ id: number }>(`${S(bid)}/group-schedules/${id}`, s) : post<{ id: number }>(`${S(bid)}/group-schedules`, s)
export const cancelGroupSchedule = (bid: number, id: number) => post(`${S(bid)}/group-schedules/${id}/cancel`)
export const groupStats = (bid: number, q: { brand: number; group: number; from: string; to: string }) =>
  get<GroupStats>(`${S(bid)}/group-stats?brand=${q.brand}&group=${q.group}&from=${q.from}&to=${q.to}`)
// the steps of muting one member (minutes; -1 is for good in this group)
export const MUTE_STEPS = [10, 60, 1440, -1] as const
export const MUTE_ALL_STEPS = [30, 60, 240, 1440] as const

// ---- the platform ----
export interface AdminGroup {
  id: number; branch_id: number; store: string; brand: string; country: string; city: string; name: string; members: number
  joined: number; left: number; left_rate: number; messages: number; reports: number; status: string
  platform_staff_only: boolean; offers_paused_until?: string; paused_note?: string; staff_only_note?: string; dissolved_note?: string; speak: Speak; created_at: string
}
export interface AdminGroupView extends AdminGroup {
  intro: string; notice: string; welcome: string; slow_secs: number; messages_list: GroupMsg[]; more: boolean; log: GroupLogLine[]
}
export interface GroupRules {
  max_groups: number; max_members: number; per_customer: number; joins_per_day: number; join_burst: number; history_days: number
  slow_default: number; customer_day: number; limited_day: number; images_hour: number; repeat_max: number; staff_minute: number; notify_gap_minutes: number
  offers_day: number; quiet_from: number; quiet_to: number; max_polls: number; brake_pct: number; brake_min: number; brake_days: number
}
export interface GroupCountryRow extends GroupCountry { name: string; stores: number; groups: number; set: boolean }
const A = '/admin/community'
export const adminGroups = (q: { country?: string; q?: string; status?: string }) =>
  get<{ groups: AdminGroup[] }>(`${A}/groups?country=${q.country ?? ''}&q=${encodeURIComponent(q.q ?? '')}&status=${q.status ?? ''}`)
export const adminGroup = (id: number, before = 0) => get<AdminGroupView>(`${A}/groups/${id}?before=${before}`)
export const adminGroupAct = (id: number, action: string, days = 0, note = '') => post(`${A}/groups/${id}/action`, { action, days, note })
export const groupRules = () => get<GroupRules>(`${A}/group-rules`)
export const saveGroupRules = (r: GroupRules) => put<GroupRules>(`${A}/group-rules`, r)
export const groupCountries = () => get<{ countries: GroupCountryRow[] }>(`${A}/group-countries`)
export const setGroupCountry = (c: GroupCountry) => put(`${A}/group-countries`, c)
export interface GroupStoreLimits { max_groups: number | null; max_members: number | null; offers_day: number | null }
export const groupLimits = (bid: number) => get<GroupStoreLimits>(`${A}/group-limits/${bid}`)
export const setGroupLimits = (bid: number, l: GroupStoreLimits) => put(`${A}/group-limits/${bid}`, l)
// joining gifts to new accounts from one network in an hour, or one browser in a day (§12.5)
export interface GiftAlert {
  kind: 'net' | 'device'; key: string; from: string; to: string; gifts: number; stores: string[]
  accounts: { id: number; phone: string; created: string; gift_at: string }[]; groups: number[]
}
export const groupGiftAlerts = (days = 7) => get<{ alerts: GiftAlert[] }>(`${A}/group-gift-alerts?days=${days}`)

// ---- words ----
export const forever = (at?: string | null) => !!at && new Date(at).getFullYear() >= 9000
export function whenShort(at: string): string {
  const d = new Date(at), now = new Date()
  const time = d.toLocaleTimeString(intlTag(), { hour: '2-digit', minute: '2-digit' })
  return d.toDateString() === now.toDateString() ? time : d.toLocaleDateString(intlTag(), { month: 'short', day: 'numeric' }) + ' ' + time
}
// whyLine says why a member cannot speak now (§8.1)
export function whyLine(me: GroupMe): string {
  const w = me.why ?? ''
  if (!w) return ''
  if ((w === 'muted' || w === 'community_muted' || w === 'all_muted') && me.until && !forever(me.until)) return t('grp.why.' + w, { t: whenShort(me.until) })
  if (w === 'muted' || w === 'community_muted' || w === 'all_muted') return t('grp.why.' + w + '_forever')
  return t('grp.why.' + w)
}
export const speakLine = (s: Speak) => t('grp.speak.' + s)
// lastLine is what a list shows of a group's last message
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
  if (kind === 'cards') return t('grp.kind_cards') + (text ? ' ' + text : '')
  if (kind === 'perk') return t('grp.kind_perk') + (text ? ' ' + text : '')
  if (kind === 'post') return t('gh.kind_post') + (text ? ' ' + text : '')
  return text
}
// quoteOf is a message as an answer quotes it: a sticker's body is its
// number, not words (review 5b80f72 F10b-11)
export function quoteOf(m: GroupMsg): GroupQuote {
  return { seq: m.seq, name: m.who.name, kind: m.kind, text: m.kind === 'text' ? m.body ?? '' : m.kind === 'poll' ? m.poll?.question ?? '' : m.kind === 'gorder' ? m.gorder?.store ?? '' : '' }
}
// quoteLine is the answered message in one line
export function quoteLine(q: GroupQuote): string {
  if (q.kind === 'sticker') return t('stk.kind_static')
  if (q.kind === 'image') return t('grp.kind_image')
  if (q.kind === 'voice') return t('grp.kind_voice')
  if (q.kind === 'video') return t('grp.kind_video')
  if (q.kind === 'poll') return t('grp.kind_poll') + (q.text ? ' ' + q.text : '')
  if (q.kind === 'gorder') return t('grp.kind_gorder') + (q.text ? ' ' + q.text : '')
  if (q.kind === 'cards') return t('grp.kind_cards')
  if (q.kind === 'perk') return t('grp.kind_perk')
  if (q.kind === 'post') return t('gh.kind_post')
  if (q.kind === 'deleted') return t('grp.deleted')
  return q.text
}
export function deletedLine(m: GroupMsg): string {
  if (m.recalled) return m.mine ? t('ix.recalled_me') : m.who.name ? t('grp.recalled_by', { name: m.who.name }) : t('ix.recalled_them')
  // admin: the owner or an admin of a group customers made took it down; reported: enough of the group reported it
  if (m.deleted_by === 'reported') return t('ug.folded')
  return t(m.deleted_by === 'staff' ? 'grp.deleted_staff' : m.deleted_by === 'platform' ? 'grp.deleted_platform' : m.deleted_by === 'self' ? 'grp.deleted_self'
    : m.deleted_by === 'admin' ? 'grp.deleted_admin' : 'grp.deleted')
}
// groupError says plainly what stopped a message or a join
export function groupError(e: unknown): string {
  if (e instanceof ApiError) {
    const d = (e.details ?? {}) as Record<string, any>
    if (e.code === 'GROUP_CANT_SPEAK') return whyLine({ why: d.why, until: d.forever ? '9999-12-31T00:00:00Z' : d.until } as GroupMe)
    const key = 'grp.e.' + e.code, s = t(key)
    if (s !== key) return s
    if (e.code?.startsWith('STICKER_')) return t('ch.err_' + e.code) !== 'ch.err_' + e.code ? t('ch.err_' + e.code) : e.message
  }
  return communityError(e)
}
export const clientId = () => Date.now().toString(36) + Math.random().toString(36).slice(2, 10)

extend({
  'ug.tag': ['群聊', 'Group chat'], 'ug.folded': ['这条消息被举报了，等平台处理', 'This message was reported and waits for the platform'],
  // ---- customers (§7, §8) ----
  'grp.title': ['粉丝群', 'Customer group'],
  'grp.deleted_admin': ['消息已被群主或管理员删除', 'Removed by the group’s owner or an admin'],
  'grp.tag': ['粉丝群', 'Group'],
  'grp.mark': ['群', 'G'],
  'grp.members': ['{n} 人', '{n} members'],
  'grp.speak.all': ['所有人可以说话', 'Everyone can speak'],
  'grp.speak.ordered': ['下过单的顾客可以说话', 'Customers who ordered can speak'],
  'grp.speak.staff': ['只有店员可以说话', 'Only staff can speak'],
  'grp.staff': ['店员', 'Staff'],
  'grp.owner': ['店主', 'Owner'],
  'grp.notice': ['公告', 'Notice'],
  'grp.notice_new': ['[新公告]', '[New notice]'],
  'grp.welcome_tip': ['只有你看得到这条欢迎语', 'Only you see this welcome'],
  'grp.input': ['说点什么…', 'Say something…'],
  'grp.wait': ['{n} 秒后可以再发', 'You can send again in {n}s'],
  'grp.slow_tip': ['本群慢速 {n} 秒：顾客每 {n} 秒发一条，店员不受限', 'Slow mode {n}s: customers send one message every {n} seconds; staff are not limited'],
  'grp.go_order': ['去点单', 'Order now'],
  'grp.why.need_order': ['在本店下过单就能说话', 'Order from this store once to speak'],
  'grp.why.muted': ['你在本群被禁言到 {t}', 'You are muted here until {t}'],
  'grp.why.muted_forever': ['你在本群被禁言', 'You are muted in this group'],
  'grp.why.all_muted': ['店员开启了全员禁言，到 {t}', 'Everyone is muted until {t}'],
  'grp.why.all_muted_forever': ['店员开启了全员禁言', 'Everyone is muted for now'],
  'grp.why.staff': ['本群只有店员可以发言', 'Only staff can speak in this group'],
  'grp.why.platform': ['平台暂时把本群设为只有店员可以发言', 'The platform has made this group staff-only for now'],
  'grp.why.country_staff': ['当地的粉丝群目前只有店员可以发言', 'Here only staff can speak in groups for now'],
  'grp.why.country_closed': ['当地的粉丝群已关闭', 'Groups are closed here'],
  'grp.why.local_only': ['只有本地手机号的顾客可以在群里说话', 'Only customers with a local phone number can speak here'],
  'grp.why.community_off': ['你的社区发言已被关闭，可以看、可以领券', 'Your community posting is off; you can still read and claim coupons'],
  'grp.why.community_muted': ['你在社区被禁言到 {t}', 'You are muted in the community until {t}'],
  'grp.why.community_muted_forever': ['你在社区被禁言', 'You are muted in the community'],
  'grp.why.dissolved': ['这个群已解散', 'This group has closed'],
  'grp.why.left': ['你已不在这个群里', 'You are no longer in this group'],
  'grp.pending': ['图片审核中，只有你看得到', 'Being checked: only you can see it'],
  'grp.folded': ['这条消息被举报了，其他人暂时看不到', 'This was reported; others cannot see it for now'],
  'grp.deleted': ['一条消息已被撤下', 'A message was taken down'],
  'grp.deleted_staff': ['店员删除了一条消息', 'Staff deleted a message'],
  'grp.deleted_platform': ['一条消息因违反社区规范被删除', 'A message was removed for breaking the community rules'],
  'grp.deleted_self': ['消息已删除', 'Message deleted'],
  'grp.recalled_by': ['{name} 撤回了一条消息', '{name} unsent a message'],
  'grp.more': ['查看更早的消息', 'Earlier messages'],
  'grp.history_note': ['新成员能看到进群前 {n} 天的消息', 'New members see the {n} days before they joined'],
  'grp.reply': ['回复', 'Reply'],
  'grp.hide': ['不看 TA 的消息', 'Hide their messages'],
  'grp.hide_done': ['已不看 TA 的消息，可以在群资料里恢复', 'Hidden. You can show them again in the group info'],
  'grp.report': ['举报', 'Report'],
  'grp.report_title': ['举报这条消息', 'Report this message'],
  'grp.report_group_title': ['举报这个群', 'Report this group'],
  'grp.report_done': ['已收到举报，处理结果会发到“我的 → 消息”', 'Thanks. You will find the outcome in My > Messages.'],
  'grp.at_store': ['@店铺', '@Store'],
  'grp.at_store_on': ['店员会在“@我”里看到这条', 'Staff will see this under @me'],
  'grp.answering': ['回复 {name}', 'Replying to {name}'],
  'grp.info': ['群资料', 'Group info'],
  'grp.intro': ['群介绍', 'About'],
  'grp.my_name': ['我的群昵称', 'My name here'],
  'grp.my_name_hint': ['群里显示你的社区昵称和头像，不显示手机号', 'The group shows your community name and picture, never your phone number'],
  'grp.edit_name': ['去修改', 'Change'],
  'grp.notify': ['群消息提醒', 'Message alerts'],
  'grp.notify_hint': ['打开后有新消息也会提醒你，同一个群 30 分钟最多一次。有人 @你、店员回复你，总会提醒。', 'When on, you are told of new messages too, at most once every 30 minutes. Mentions and staff replies always reach you.'],
  'grp.private': ['私聊店铺', 'Message the store'],
  'grp.share': ['群二维码', 'Group QR code'],
  'grp.share_h': ['发给朋友，扫一扫就能加入', 'Send it to friends: they scan it to join'],
  // the group's QR card (GroupShare, 2026-12-20)
  'gsh.title': ['分享群二维码', 'Share the group QR code'],
  'gsh.this': ['这个群', 'This group'],
  'gsh.drawing': ['正在生成…', 'Making it…'],
  'gsh.failed': ['二维码没生成出来，请关掉再试一次', 'The QR code could not be made. Close this and try again'],
  'gsh.alt': ['{group} 的二维码', 'QR code of {group}'],
  'gsh.tip': ['手机上长按图片可以保存或转发；朋友用手机相机或微信扫一扫，就能打开并加入', 'On a phone, hold the picture to save or forward it. Friends scan it with their phone camera to open and join'],
  'gsh.save': ['保存图片', 'Save picture'],
  'gsh.share': ['分享', 'Share'],
  'gsh.copy': ['复制链接', 'Copy link'],
  'gsh.copied': ['链接已复制', 'Link copied'],
  'gsh.saved': ['图片已保存', 'Picture saved'],
  'gsh.share_text': ['扫码或点链接加入「{group}」', 'Scan or open the link to join “{group}”'],
  'grp.leave': ['退出粉丝群', 'Leave group'],
  'grp.leave_confirm': ['退群后不再收到群消息；已经领的券照样能用；进群礼只送一次。确定退出？', 'You will no longer get its messages. Coupons you claimed still work; the joining gift is given once. Leave?'],
  'grp.hidden': ['不看的人', 'Hidden people'],
  'grp.unhide': ['恢复', 'Show again'],
  'grp.rules': ['群规', 'Group rules'],
  'grp.rule1': ['不发广告、联系方式和链接', 'No ads, contact details or links'],
  'grp.rule2': ['不发别人的个人信息', "No one else's personal details"],
  'grp.rule3': ['友善说话', 'Be kind'],
  'grp.left_note': ['你已不在这个群里', 'You are no longer in this group'],
  'grp.join_again': ['重新加入', 'Join again'],
  'grp.gone': ['这个群已经解散了', 'This group has closed'],
  // joining (§7.2)
  'grp.join': ['加入粉丝群', 'Join group'],
  'grp.join_login': ['登录后加入', 'Sign in to join'],
  'grp.open': ['进群聊聊', 'Open chat'],
  'grp.in_other': ['你已经在“{name}”了', 'You are already in “{name}”'],
  'grp.go_other': ['去那个群', 'Go there'],
  'grp.move': ['换到这个群', 'Move to this group'],
  'grp.move_note': ['换群不再送进群礼', 'Moving does not bring the joining gift again'],
  'grp.full': ['群满了，过几天再来', 'The groups are full. Try again in a few days'],
  'grp.banned': ['你不能加入这家店的粉丝群', "You cannot join this store's groups"],
  'grp.closed': ['当地暂不开放粉丝群', 'Customer groups are not open here'],
  'grp.bad_code': ['这个群码已失效，可以去店铺页找新的入口', 'This group code no longer works. Look for the group on the store page'],
  'grp.see_store': ['看看这家店', 'See the store'],
  'grp.speak_line': ['说话方式：{how}', 'Who can speak: {how}'],
  'grp.join_note': ['进群不用审批。群里只显示你的社区昵称和头像，不会显示手机号。', 'No approval needed. Only your community name and picture are shown, never your phone number.'],
  'grp.of_store': ['{store} 的粉丝群', "{store}'s customer group"],
  // the entries (§7.1)
  'grp.entry_members': ['{n} 人在群里', '{n} members'],
  'grp.entry_join': ['加入', 'Join'],
  'grp.entry_open': ['进群聊聊', 'Open'],
  'grp.order_card': ['加入{name}，店里的优惠和新品第一时间知道', 'Join {name} to hear of offers and new items first'],
  'grp.order_card_x': ['不再显示', 'Hide'],
  // the list (§8.5)
  'grp.alert.at': ['[有人@我]', '[You were mentioned]'],
  'grp.alert.reply': ['[店员回复了你]', '[Staff replied to you]'],
  'grp.none_yet': ['还没有消息', 'No messages yet'],
  'grp.kind_image': ['[图片]', '[Picture]'], 'grp.kind_voice': ['[语音]', '[Voice message]'], 'grp.kind_video': ['[视频]', '[Video]'], 'grp.kind_poll': ['[投票]', '[Poll]'], 'grp.kind_gorder': ['[拼单]', '[Group order]'],
  'grp.kind_cards': ['[卡片]', '[Card]'],
  'grp.kind_perk': ['[福利]', '[Perk]'],
  'grp.alert.rush': ['[抢券开始了]', '[Flash coupons are on]'],
  'grp.offer_mark': ['优惠', 'Offer'],
  // the joining gift (§7.3, §10.1)
  'grp.gift_offer': ['进群送 {what}', 'Join and get {what}'],
  'grp.gift_note': ['进群就放进你的账户，{n} 天内有效；每人只送一次', 'Added to your account when you join, valid {n} days; once per person'],
  'grp.gift_got': ['进群礼 {what} 已放进你的账户', 'Joining gift {what} is in your account'],
  'grp.gift_until': ['{d} 前有效', 'Valid until {d}'],
  'grp.gift_used': ['已使用', 'Used'],
  'grp.gift_expired': ['已过期', 'Expired'],
  // perks (§8.3, §10.2–10.4)
  'grp.pk.coupon': ['群专享券', 'Group coupon'],
  'grp.pk.rush': ['限时抢券', 'Flash coupon'],
  'grp.pk.poll': ['投票', 'Poll'],
  'grp.pk.only': ['群专享', 'Group only'],
  'grp.pk.starts': ['{t} 开抢 · {n} 张', 'Opens {t} · {n} coupons'],
  'grp.pk.in': ['还有', 'In'],
  'grp.pk.rushing': ['正在抢 · 剩 {n} 张', 'On now · {n} left'],
  'grp.pk.gone': ['已抢光', 'All gone'],
  'grp.pk.gone_in': ['{n} 张 · {s} 秒抢光', '{n} coupons · gone in {s}s'],
  'grp.pk.ended': ['活动已结束', 'This has ended'],
  'grp.pk.gone_short': ['已抢光', 'All gone'],
  'grp.pk.ended_short': ['已结束', 'Ended'],
  'grp.pk.remind': ['提醒我', 'Remind me'],
  'grp.pk.reminded': ['已设提醒', 'Reminder set'],
  'grp.pk.remind_note': ['开抢前 1 分钟提醒你', 'You will be reminded a minute before'],
  'grp.pk.grab': ['立即抢', 'Grab it'],
  'grp.pk.got_use': ['已领取 · 去使用', 'Claimed · Use it'],
  'grp.pk.got': ['{what} 已放进你的账户', '{what} is in your account'],
  'grp.pk.how': ['已领 {c} · 已用 {u}', '{c} claimed · {u} used'],
  'grp.pk.spent': ['用券减了 {m}', '{m} taken off'],
  'grp.pk.end': ['结束', 'End'],
  'grp.pk.vote': ['投票', 'Vote'],
  'grp.pk.voters': ['{n} 人投了', '{n} voted'],
  'grp.pk.single': ['单选', 'Pick one'],
  'grp.pk.multi': ['多选', 'Pick any'],
  'grp.pk.anon': ['匿名', 'Anonymous'],
  'grp.pk.until': ['{t} 截止', 'Closes {t}'],
  'grp.pk.poll_ended': ['已截止', 'Closed'],
  'grp.pk.change': ['改投一次', 'Change my vote (once)'],
  'grp.pk.see_after': ['投完才看到结果；谁投了什么，店员也看不到', 'Results show after you vote; no one, staff included, sees who voted what'],
  'grp.pk.end_poll': ['提前截止', 'Close now'],
  'grp.pk.post_result': ['发投票结果', 'Post the results'],
  'grp.pk.gone_msg': ['这条福利已下架', 'This perk was taken down'],
  // refusals
  'grp.e.RATE_LIMITED': ['操作太频繁，请过一会儿再试', 'Too many requests. Try again in a moment.'],
  'grp.e.REPEATED': ['同样的话今天发太多次了', 'You sent the same words too many times today'],
  'grp.e.IMAGE_REFUSED': ['这张图片不符合社区规范，不能发送', 'This picture breaks the community rules and cannot be sent'],
  'grp.e.BAD_IMAGE': ['这张图片打不开，换一张试试', 'This picture cannot be opened. Try another'],
  'grp.e.GROUP_NO_NEWS': ['这个群的群主没有开放发新闻', 'The group’s owner does not let news stories in'],
  'grp.e.GROUP_FULL': ['群满了，过几天再来', 'The group is full. Try again in a few days'],
  'grp.e.GROUP_GONE': ['这个群已经解散了', 'This group has closed'],
  'grp.e.GROUP_BANNED': ['你不能加入这家店的粉丝群', "You cannot join this store's groups"],
  'grp.e.GROUPS_CLOSED': ['当地暂不开放粉丝群', 'Customer groups are not open here'],
  'grp.e.GROUP_TOO_MANY': ['你加入的群太多了，先退出几个', 'You are in too many groups. Leave some first'],
  'grp.e.GROUP_LIMIT': ['这家店的群数量到上限了', 'This store has as many groups as it may have'],
  'grp.e.JOIN_BUSY': ['进群的人太多了，请稍后再试', 'Many people are joining. Try again shortly'],
  'grp.e.NOT_MEMBER': ['你不在这个群里', 'You are not in this group'],
  'grp.e.NOT_FOUND': ['找不到这个群', 'This group cannot be found'],
  'grp.e.TOO_FAST': ['发得太快了，稍等一下', 'Too fast. Wait a moment'],
  'grp.e.CARD_NOT_HERE': ['这张卡片不能发到这个群', 'This card cannot be sent to this group'],
  'grp.e.COUPON_UNAVAILABLE': ['券已经领完了，或者你已经领过', 'None left, or you already have one'],
  'grp.e.RUSH_NOT_STARTED': ['还没开抢', 'It has not opened yet'],
  'grp.e.POLL_ENDED': ['投票已截止', 'The poll has closed'],
  'grp.e.POLL_CHANGED': ['已经改过一次了', 'You already changed your vote once'],
  'grp.e.GROUP_PERK_MEMBERS': ['在群里才能参加', 'Only members of the group can take part'],
  'grp.e.SCHEDULE_INVALID': ['店铺那个时间不接预约单，换一个时间', 'The store takes no scheduled orders for that time. Choose another'],
  'grp.e.SCHEDULE_RUN': ['拼单不能定时发', 'A group order cannot be scheduled'],
  'grp.e.RUN_PERK_ENDS': ['拼单要在拼单页截单或取消，群里的卡会跟着变', 'Close or call off a group order on its page; its card follows'],
  'grp.e.RUN_CLOSED': ['这个拼单已经截单了', 'This group order has closed'],
  'grp.e.RUN_NOT_FOUND': ['找不到这个拼单', 'This group order cannot be found'],
  // videos in groups (docs/CHAT_VIDEO_DESIGN.md 第 26 节)
  'grp.r.copied': ['不是自己拍的、搬运影视剧', 'Not their own: copied, or from a film or show'],
  'grp.r.video': ['视频内容不当', 'The video is not fit to send'],
  'grp.v.menu': ['视频', 'Video'],
  'grp.v.held': ['这个视频没发出去', 'This video was not sent'],
  'grp.v.held_at': ['{at} 前后的画面：{why}。群里的人看不到它。', 'Around {at}: {why}. The group cannot see it.'],
  'grp.v.held_why': ['{why}。群里的人看不到它。', '{why}. The group cannot see it.'],
  'grp.v.held_none': ['画面不适合在群里发', 'It is not fit for the group'],
  'grp.v.appeal': ['申诉', 'Appeal'],
  'grp.v.appealed': ['已申诉，平台在看', 'Appealed: the platform is looking at it'],
  'grp.v.drop': ['删掉', 'Delete'],
  'grp.v.drop_ask': ['删掉这个视频吗？', 'Delete this video?'],
  'grp.v.only_you': ['只有你自己看得到', 'Only you can see this'],
  'grp.v.appeal_title': ['申诉这个视频', 'Appeal this video'],
  'grp.v.appeal_hint': ['平台的人会看一遍，没问题就发到群里。每个视频只能申诉一次。', 'Someone at the platform will watch it; if it is fine, it goes to the group. Each video can be appealed once.'],
  'grp.v.appeal_ph': ['说说这个视频拍的是什么（可以不写）', 'What the video shows (optional)'],
  'grp.v.appeal_send': ['提交申诉', 'Send the appeal'],
  'grp.v.appeal_done': ['已提交申诉，平台看过没问题就会发到群里', 'Appeal sent: once the platform finds it fine, it goes to the group'],
  'grp.e.APPEALED': ['这个视频已经申诉过了，平台在看', 'This video was appealed already: the platform is looking at it'],
})
