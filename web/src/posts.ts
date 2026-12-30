// Store posts and the community under them (docs/FEED_PLAZA_DESIGN.md):
// what the pages read and send, and the texts customers and stores see.
import type { OpsSrc, OpsTag } from './ops'
import { ref } from 'vue'
import { ApiError, del, get, newKey, post, put } from './api'
import { extend, intlTag, t } from './i18n'
import type { CardRef, CardView } from './cards'
import { reading } from './postStats'
import type { Way } from './video/plan'
import type { MeetupCard } from './meetups'

// video: one of the long videos (docs/PLAZA_VIDEO_DESIGN.md), secs long; way:
// how far it is, in the store's own list only
export interface PostMedia { t: 'image' | 'video'; url: string; poster?: string; w?: number; h?: number; media?: number; video?: number; secs?: number; way?: Way
  // a video's bytes, and those of its copy at 480p, where it has one
  size?: number; small?: number }
// lv: a customer's level as others see it (docs/USER_LEVEL_DESIGN.md §9.4); none or 0 shows nothing
export interface PostFace { kind: 'brand' | 'customer'; slug?: string; name: string; name_en?: string; logo?: string; color?: string; handle?: string; avatar?: boolean; lv?: number
  // an account of the platform (docs/OPS_API_DESIGN.md YY12): its label, shown where it says
  ops?: OpsTag }
export interface PostComment {
  id: number; post_id: number; parent_id?: number; author: PostFace; reply_to?: string; body: string; lang: string
  status: string; folded?: boolean; at: string; mine?: boolean
  // the second of the post's video it was written at; -1: it does not fly over it
  video_at?: number
}
// note: why, on what the platform decided about how far a post is read (reach_hold, reach_local, heat_gamed)
export interface PostAction { id: number; kind: string; rule: number; at: string; appeal: string; appeal_until?: string; note?: string }
// what a city saw of a post: its own city (home), or one that reads it from afar, km from its middle (now: at this time)
export interface HeatCity { id: number; name: string; home?: boolean; now?: boolean; km?: number; views: number; opens: number; enters: number }
// how far a store's post is read (docs/PLAZA_HEAT_DESIGN.md §8, 热度 2.0:
// docs/PLAZA_RECO_DESIGN.md §7.4): the tier its heat reached, the heat and the
// people missing to the next, in how many cities from afar (all: its whole
// country; world: abroad too; pick: by the platform's hand), why it stays in
// its city when it does, and whether the readers further away sent it back a tier
export interface PostReach { tier: number; next?: number; next_people?: number; city_n: number; all?: boolean; world?: boolean; pick?: boolean; stay?: HeatStay; back?: boolean; cities: HeatCity[] }
export type HeatStay = '' | 'off' | 'near' | 'topic' | 'wait' | 'reports' | 'held' | 'local' | 'gamed'
export const HEAT_ACTIONS = ['reach_hold', 'reach_local', 'heat_gamed']
// and those that hold for some days, or for good
export const STOPS = ['mute', 'hire_off_customer', 'house_off', 'market_off']
// how far a post of one's own is read, in words: its tier and the cities, or
// its own city and what is missing; second, why it stays (社区记录 and the store's list)
export function reachWords(r: { tier?: number; next?: number; next_people?: number; home?: string; cities?: string[]; city_n?: number; all?: boolean; world?: boolean; pick?: boolean; stay?: HeatStay; back?: boolean }): { where: string; note: string } {
  const tier = r.tier ?? 0, n = r.city_n ?? 0
  const head = r.pick ? t('fd.ht.pick') : tier > 0 ? t('fd.ht.tier', { n: tier }) : ''
  const list = (r.cities ?? []).join(t('fd.ht.sep'))
  const reach = r.world ? t('fd.ht.world') : r.all ? t('fd.ht.all')
    : n > 0 ? (n > (r.cities ?? []).length ? t('fd.ht.cities_n', { list, n }) : t('fd.ht.cities', { list }))
    : (tier > 0 || r.pick) && !r.stay ? t('fd.ht.no_city')
    : r.home ? t('fd.ht.home', { city: r.home }) : t('fd.ht.home0')
  // what the next tier still asks for: of heat, of people, or both
  const heat = r.next ?? 0, people = r.next_people ?? 0
  const note = r.stay ? t('fd.ht.stay.' + r.stay)
    : r.back ? t('fd.ht.back')
    : heat > 0 && people > 0 ? t('fd.ht.next_both', { tier: tier + 1, n: heat, p: people })
    : heat > 0 ? t('fd.ht.next', { tier: tier + 1, n: heat })
    : people > 0 ? t('fd.ht.next_people', { tier: tier + 1, n: people }) : ''
  return { where: [head, reach].filter(Boolean).join(' · '), note }
}
// What a heat is made of, for its writer (RC34): the kinds in a row, people
// each. A short comment is a comment; a comment the writer answered is no
// other person, and who said 不感兴趣 is not theirs to count.
export const MY_HEAT_KINDS = ['open', 'read', 'like', 'save', 'comment', 'share', 'follow'] as const
export function heatParts(lines: { kind: string; people: number }[] | undefined): { kind: string; people: number }[] {
  const n: Record<string, number> = {}
  for (const l of lines ?? []) {
    const k = l.kind === 'comment_short' ? 'comment' : l.kind
    n[k] = (n[k] ?? 0) + l.people
  }
  return MY_HEAT_KINDS.filter(k => n[k] > 0).map(k => ({ kind: k, people: n[k] }))
}
export interface FeedPost {
  id: number; author: PostFace; body: string; lang: string; media: PostMedia[]; cards: CardView[]; status: string
  pinned?: boolean; comments_on: boolean; at: string; edited?: boolean; likes: number; comment_count: number; liked?: boolean
  // 收藏 (docs/PLAZA_RECO_DESIGN.md Q14): how many kept it, and whether the reader did
  saves?: number; saved?: boolean
  likers: string[]; comments: PostComment[]; folded: number; mine?: boolean
  // read on its own: its comments fly over its video (docs/VIDEO_DANMAKU_DESIGN.md)
  danmaku?: boolean
  // a post of an account of the platform: where it is from (docs/OPS_API_DESIGN.md YY36)
  src?: OpsSrc
  action?: PostAction; template?: string; brand_id?: number; card_refs?: CardRef[]
  // house: a home sent to the feed, in its store's own list (docs/HOMES_DESIGN.md FY29)
  house?: boolean
  // the plaza (§7): topic, city, whether it is in the plaza, the store a customer tagged and "同款"
  topic?: string; plaza_id?: number; city?: string; plaza?: 'in' | 'held' | 'out' | 'ask'; tag?: { store: CardView; items: CardView[] }; coupon?: boolean; edit_until?: string
  // the store's own list: what it brought (§5.3), and its heat in the plaza (PLAZA_HEAT_DESIGN §8)
  stats?: PostStats; heat?: number; reach?: PostReach; heat_action?: PostAction
  // in a city's plaza, one read there from past the city's circle because it
  // is hot or the platform pushed it (PLAZA_HEAT_DESIGN §7): far. hot marks
  // the posts of the tab "热门" and no other: in "推荐" the reader is not told
  // how a post got there (brian 2026-12-27)
  far?: boolean; hot?: 'hot'
  // in "推荐", one from past the city's circle: ring says from where (near by,
  // the rest of the country, another country), and why says it is there by
  // what it is ("travel": of use anywhere), not by its heat
  // (docs/PLAZA_RECO_DESIGN.md RC3, §6.2)
  ring?: 'near' | 'country' | 'world'; why?: 'travel'
  // reason: in "推荐", the line that says why this reader has it (RC67): a kind
  // they read (named in reason_tag), a store they ordered from, something else for a change,
  // like a post they just liked, kept or read (reason_tag: like, save, read; RC79), or what
  // those who like a thing they read (reason_tag: a word of it) read too (RC81)
  reason?: 'tag' | 'store' | 'fresh' | 'like' | 'alike'; reason_tag?: string
  // where in the plaza the list has it, sent back with what the reader does with it (postStats.ts)
  via?: string
  // near_only: its writer keeps it to people nearby (RC6): told to the writer alone
  near_only?: boolean
  // rising: its heat is half as much again as some hours ago (the card's small arrow, RC32)
  rising?: boolean
  // in the plaza's list: the city of the address where it is, and how far in whole km, 0 within one (PLAZA_RADIUS_DESIGN §6.3)
  area?: string; km?: number
  // a store's post to some of its fans' groups only, and (the store's own list) which (PROFILE_MOMENTS_DESIGN §7.4)
  audience?: 'groups'; groups?: { id: number; name: string }[]
  // the reader follows who wrote it (docs/FOLLOW_DESIGN.md GS44, GS45). On the page "关注": tucked, one of
  // more than three in a row of the same account ("还发了 N 条", GS28); no_delivery, its store does not
  // bring orders to where the reader is (GS31)
  followed?: boolean; tucked?: boolean; no_delivery?: boolean
  // mix: in "推荐" because the reader follows who wrote it (docs/FOLLOW_DESIGN.md GS39)
  mix?: boolean
}
// people who saw, opened, went to the store; finished orders within 24 hours and their total
// follow_views of views: who saw it on the page “关注” (docs/FOLLOW_DESIGN.md GS76)
export interface PostStats {
  views: number; opens: number; enters: number; orders: number; amount: number; follow_views?: number
  // the same, by where people met the post (docs/PLAZA_RECO_DESIGN.md §11)
  by_src?: { src: 'rec' | 'near' | 'follow' | 'hot' | 'store' | 'other'; views: number; opens: number; enters: number; orders: number }[]
}
// meetups: the store page's first page, the brand's own meetups to come (docs/MEETUP_DESIGN.md §9, at most 6)
// numbers: the line over the store page's posts, 粉丝 · 动态 · 获赞 (docs/FOLLOW_DESIGN.md GS50), on its first page
export interface FeedPage { posts: FeedPost[]; more: boolean; brand?: PostFace; meetups?: MeetupCard[]; numbers?: { followers: number; posts: number; likes: number } }
// fans, fans_gone: who followed the store in the week and who let go (GS63)
export interface StorePostWeek { posts: number; likes: number; comments: number; views: number; orders: number; amount: number; fans?: number; fans_gone?: number }
// reach: where its posts show in the plaza, or that the store is not on the map (PLAZA_RADIUS_DESIGN §12)
export interface PlazaReach { city: string; radius_km: number; located: boolean }
// fans: who follows the store, and how many came since it last read its list (GS63, GS75)
export interface StorePostList { posts: FeedPost[]; more: boolean; new_comments: number; week: StorePostWeek; last_week: StorePostWeek; ai_write: boolean; reach?: PlazaReach | null
  fans?: { followers: number; new: number } | null }
// the line on the orders page (§5.1): no post yet, or none for some days
export interface PostNudge { kind: '' | 'first' | 'quiet'; days?: number; new?: boolean }
export interface PostIn {
  brand_ids: number[]; template: string; body: string; media: PostMedia[]; cards: CardRef[]
  publish_at?: string | null; pin: boolean; comments_on: boolean
  // also to the plaza of the store's city (§7.5)
  plaza: boolean
  // to some fans' groups only, and told in their chats (docs/PROFILE_MOMENTS_DESIGN.md §7.4)
  audience?: 'public' | 'groups'; groups?: number[]; ping?: boolean
}
export interface CommunityMe { handle: string; nickname: string; avatar: boolean; age_ok: boolean; rules_ok: boolean; has_order: boolean; muted_until?: string; off: boolean; level: string; age_min: number; age_said?: number; paused?: boolean
  // the line and the cover of their page, and how many more changes of the line 7 days allow (docs/PROFILE_MOMENTS_DESIGN.md §6.2)
  bio?: string; cover?: string; bio_left?: number }
export interface ModAction {
  id: number; kind: string; target_kind: string; target_id: number; excerpt: string; rule: number; auto: boolean
  until?: string; forever?: boolean; days: number; removed: number; note?: string; at: string; lifted?: boolean
  appeal: string; appeal_text?: string; appeal_at?: string; appeal_note?: string; appeal_until?: string
  // at which second of the video, and that it was found not to be their own
  at_secs?: number; copied?: boolean
  by?: string; appeal_by?: string; customer_id?: number; branch_id?: number; who?: string; case_id?: number
}

export const POST_TEXT_MAX = 1000
// the line that goes with a home sent to the feed (docs/HOMES_DESIGN.md FY29)
export const HOUSE_POST_MAX = 200
export const COMMENT_MAX = 300
export const POST_IMAGES_MAX = 9
export const REPORT_REASONS = ['illegal', 'sexual', 'violence', 'harass', 'privacy', 'scam', 'fake', 'spam', 'minor', 'other'] as const
// more of them for pictures and a video (docs/PLAZA_VIDEO_DESIGN.md §10.4)
export const MEDIA_REASONS = ['copied', 'filmed'] as const
// one more of a person's page: following again and again to pester (docs/FOLLOW_DESIGN.md GS72)
export const PERSON_REASON = 'follow_spam'
export const TEMPLATES = ['new', 'special', 'event', 'closed', 'soldout', ''] as const

// ---- customers ----
export const storeFeed = (slug: string, offset = 0, brand = 0) =>
  get<FeedPage>(`/stores/${encodeURIComponent(slug)}/posts?offset=${offset}${brand ? '&brand=' + brand : ''}&lang=${encodeURIComponent(document.documentElement.lang || '')}`)
// where the reader reads from, for what is told by how far it is: the city of their plaza and, when known, where they are
const readingAt = () => reading.city ? `plaza=${reading.city}${reading.at ? `&lat=${reading.at[0]}&lng=${reading.at[1]}` : ''}` : ''
// opened from a city's plaza, it says when it is there from afar
// (PLAZA_HEAT_DESIGN §7.3); from a store's page, a person's or a link it is
// not in any plaza (review d70f746 F12-6)
export const postDetail = (id: number, plaza = false) =>
  get<FeedPost>(`/posts/${id}${plaza && readingAt() ? '?' + readingAt() : ''}`)
// "TA 的其他动态" under a post (docs/FOLLOW_DESIGN.md GS45)
// with its pictures' addresses as a form saves them back (a list and a post
// being read have them at the CDN)
export const postToEdit = (id: number) => get<FeedPost>(`/posts/${id}?edit=1`)
export const postOthers = (id: number) => get<{ posts: FeedPost[] }>(`/posts/${id}/others`)
// "更多推荐" under a post (docs/PLAZA_RECO_DESIGN.md RC70): ten at a time; sign_in: the rest is for those signed in (RC71).
// A card more than 100 km from the reader does not say where it is.
// have: the posts of the list shown already; what comes after them comes
export const postMore = (id: number, have: number[] = []) =>
  get<{ posts: FeedPost[]; more: boolean; sign_in?: boolean }>(`/posts/${id}/more?offset=${have.length}${have.length ? '&have=' + have.join(',') : ''}${readingAt() && '&' + readingAt()}`)
export const likePost = (id: number, on: boolean) => post<{ likes: number; liked: boolean }>(`/posts/${id}/like`, { on })
// 收藏: kept to find again; the list is the keeper's alone (views/me/MeSaves.vue)
export const savePost = (id: number, on: boolean) =>
  (on ? post<{ saves: number; saved: boolean }>(`/customer/posts/${id}/save`, {}) : del<{ saves: number; saved: boolean }>(`/customer/posts/${id}/save`))
export interface PostSave { id: number; at: string; post: FeedPost | null }
export const mySaves = (offset = 0) => get<{ items: PostSave[]; more: boolean; total: number }>(`/customer/saves?offset=${offset}`)
// videoAt: the second of the post's video it is written about; -1: not to fly over it
export const addComment = (id: number, body: string, replyTo = 0, anyway = false, videoAt?: number) =>
  post<{ id: number; status: string }>(`/posts/${id}/comments`, { body, reply_to: replyTo, anyway, video_at: videoAt })
export const deleteMyComment = (id: number) => del(`/customer/post-comments/${id}`)
export const translatePost = (kind: 'post' | 'comment', id: number, lang: string) =>
  get<{ text: string }>(`/${kind === 'post' ? 'posts' : 'post-comments'}/${id}/translation?lang=${lang}`)
export const report = (kind: 'post' | 'comment' | 'news_comment', id: number, reason: string, note: string) => post('/community/reports', { kind, id, reason, note })
export const myCommunity = () => get<CommunityMe>('/customer/community')
export const joinCommunity = (nickname: string, ageMin = 0) => post<CommunityMe>('/customer/community/join', { age_ok: true, rules_ok: true, nickname, age_min: ageMin })
export const myActions = () => get<{ actions: ModAction[] }>('/customer/community/actions')
// the heat of my posts in the plaza (docs/PLAZA_HEAT_DESIGN.md §8, 热度 2.0:
// docs/PLAZA_RECO_DESIGN.md §11); of each post: the tier its heat reached,
// the heat and the people missing to the next, its own city, the first
// cities that read it from afar (city_n of them; all: its whole country;
// world: abroad too; pick: by the platform's hand), why it stays in its
// city, whether readers further away sent it back a tier, how it does
// against posts of its kind (vs: in three words, no number, RC73), what its
// heat is made of and how many people did more than look
export interface MyHeatPost { id: number; body: string; thumb?: string; at: string; heat: number; likes: number; comments: number
  tier?: number; next?: number; next_people?: number; home?: string; cities?: string[]; city_n?: number; all?: boolean; world?: boolean; pick?: boolean; stay?: HeatStay
  back?: boolean; vs?: '' | 'more' | 'same' | 'less'; lines?: { kind: string; people: number }[]; people?: number
  // the signed-in people who met it, those of them outside its city and the
  // cities they were in; trial: it is shown to its first readers (RC73)
  seen?: number; seen_far?: number; seen_cities?: string[]; seen_city_n?: number; trial?: boolean }
export interface MyHeat { posts: MyHeatPost[]; points: Record<string, number>; days: number; half_hours: number; far_ok: boolean; trial_views?: number; trial_hours?: number }
// Who met a post of one's own, in words (RC73): first, while it is shown to
// its first readers, how many it has of those it is to have; second, the
// people who met it, its city's and the others apart, with the cities.
export function seenWords(p: MyHeatPost, h: { trial_views?: number; trial_hours?: number }): { trial: string; seen: string } {
  const n = p.seen ?? 0, far = Math.min(p.seen_far ?? 0, n), cities = p.seen_cities ?? [], c = p.seen_city_n ?? 0
  const trial = p.trial && h.trial_views ? t('fd.ht.trial', { n, need: h.trial_views, h: h.trial_hours ?? 24 }) : ''
  const of = { n, home: n - far, far, list: cities.join(t('fd.ht.sep')), c }
  const seen = n <= 0 || (trial && far <= 0) ? ''
    : far <= 0 ? t('fd.ht.seen', of)
    : !cities.length ? t('fd.ht.seen_split', of)
    : c > cities.length ? t('fd.ht.seen_far_n', of) : t('fd.ht.seen_far', of)
  return { trial, seen }
}
export const myHeat = () => get<MyHeat>('/customer/community/heat')
export const appealMine = (id: number, text: string) => post(`/customer/community/actions/${id}/appeal`, { text })
export const avatarOf = (f: PostFace) => f.kind === 'brand' ? f.logo ?? '' : f.avatar && f.handle ? `/api/v1/people/${f.handle}/avatar` : ''

// ---- the store ----
const base = (bid: number) => `/merchant/branches/${bid}`
export const storePosts = (bid: number, status: string, offset = 0, brand = 0) =>
  get<StorePostList>(`${base(bid)}/posts?status=${status}&offset=${offset}${brand ? '&brand=' + brand : ''}`)
export const createPosts = (bid: number, p: PostIn, key = newKey()) => post<{ ids: number[] }>(`${base(bid)}/posts`, p, { 'Idempotency-Key': key })
export const editPost = (bid: number, id: number, p: PostIn) => put(`${base(bid)}/posts/${id}`, p)
export const deletePost = (bid: number, id: number) => del(`${base(bid)}/posts/${id}`)
export const pinPost = (bid: number, id: number, on: boolean) => post(`${base(bid)}/posts/${id}/pin`, { on })
export const storeComments = (bid: number, id: number) => get<{ comments: PostComment[] }>(`${base(bid)}/posts/${id}/comments`)
export const storeReply = (bid: number, id: number, body: string, replyTo = 0) => post<{ id: number }>(`${base(bid)}/posts/${id}/comments`, { body, reply_to: replyTo })
export const foldComment = (bid: number, id: number, on: boolean) => post(`${base(bid)}/post-comments/${id}/fold`, { on })
export const deleteStoreComment = (bid: number, id: number) => del(`${base(bid)}/post-comments/${id}`)
export const reportComment = (bid: number, id: number, reason: string, note: string) => post(`${base(bid)}/post-comments/${id}/report`, { reason, note })
export const seenComments = (bid: number) => post(`${base(bid)}/post-seen`)
// new comments under the store's posts, for the side bar
export const postsNew = ref(0)
export const storeActions = (bid: number) => get<{ actions: ModAction[] }>(`${base(bid)}/post-actions`)
export const appealStore = (bid: number, id: number, text: string) => post(`${base(bid)}/post-actions/${id}/appeal`, { text })
export const postNudge = (bid: number) => get<PostNudge>(`${base(bid)}/post-nudge`)
export const writeForMe = (bid: number, w: { brand_id: number; template: string; hint: string }) =>
  post<{ text: string }>(`${base(bid)}/post-write`, { ...w, lang: document.documentElement.lang || '' })

// ---- the "动态" tab's dot: a post of the last 7 days this device has not seen (§6.1) ----
const seenKey = (slug: string) => 'feed-seen:' + slug
export function feedIsNew(slug: string, latest?: string | null): boolean {
  if (!latest || Date.now() - new Date(latest).getTime() > 7 * 86400000) return false
  try { return (localStorage.getItem(seenKey(slug)) ?? '') < latest } catch { return false }
}
export function feedSeen(slug: string, latest?: string | null) {
  if (!latest) return
  try { localStorage.setItem(seenKey(slug), latest) } catch { /* private window */ }
}

// when: "刚刚", "3 小时前", "昨天 18:20", "11月20日 18:20" (§6.2)
export function when(iso: string, now = Date.now()): string {
  const d = new Date(iso), s = Math.max(0, (now - d.getTime()) / 1000)
  if (s < 60) return t('fd.just_now')
  if (s < 3600) return t('ago.m', { n: Math.floor(s / 60) })
  if (s < 86400 && new Date(now).getDate() === d.getDate()) return t('ago.h', { n: Math.floor(s / 3600) })
  const time = d.toLocaleTimeString(intlTag(), { hour: '2-digit', minute: '2-digit' })
  const y = new Date(now); y.setDate(y.getDate() - 1)
  if (y.toDateString() === d.toDateString()) return t('fd.yesterday', { time })
  return d.toLocaleDateString(intlTag(), { month: 'short', day: 'numeric', ...(d.getFullYear() !== new Date(now).getFullYear() ? { year: 'numeric' } : {}) }) + ' ' + time
}

// communityError says plainly what stopped a post or a comment (§12.6): never "system error".
export function communityError(e: unknown): string {
  if (!(e instanceof ApiError)) return (e as Error)?.message ?? String(e)
  const d = e.details ?? {}
  switch (e.code) {
    case 'CONTACT_FOUND': return t('fd.e_contact', { found: String(d.found ?? '') })
    case 'WORDS_BLOCKED': return t('fd.e_blocked', { rule: d.rule || '' })
    case 'NEED_ORDER': return t('fd.e_need_order')
    case 'MUTED': return d.forever ? t('fd.e_muted_forever') : t('fd.e_muted', { day: d.until ? new Date(d.until).toLocaleString(intlTag()) : '' })
    case 'COMMUNITY_OFF': return t('fd.e_off')
    case 'DAILY_LIMIT': return t(d.what === 'comments_here' ? 'fd.e_here_limit' : 'fd.e_daily', { n: d.limit ?? 0 })
    case 'TOO_SOON': return t('fd.e_soon', { n: d.wait_secs ?? 1 })
    case 'SAVES_FULL': return t('fd.save_full')
    case 'COMMENTS_OFF': return t('fd.e_comments_off')
    case 'POST_NOT_FOUND': case 'COMMENT_NOT_FOUND': return t('fd.e_gone')
    case 'HOUSE_POST': return t('ps.house_only', { n: HOUSE_POST_MAX })
    case 'APPEALED': return t('fd.e_appealed')
    case 'APPEAL_LATE': return t('fd.e_appeal_late')
    case 'TRANSLATE_OFF': case 'TRANSLATE_FAILED': return t('fd.e_translate')
    case 'CARD_NOT_HERE': return t('ps.e_card')
    case 'PHONE_NOT_VERIFIED': return t('fd.e_login')
    case 'AI_WRITE_OFF': return t('ps.e_ai_off')
    case 'AI_WRITE_LIMIT': return t('ps.e_ai_limit')
    case 'AI_WRITE_FAILED': return t('ps.e_ai_failed')
  }
  return e.message
}

extend({
  // the store page's tab and the feed (§6)
  'fd.tab': ['动态', 'Posts'],
  'fd.none': ['这家店还没有发动态', 'No posts yet'],
  'fd.more': ['加载更多', 'Load more'],
  'fd.full': ['全文', 'More'], 'fd.less': ['收起', 'Less'],
  'fd.pinned': ['置顶', 'Pinned'], 'fd.edited': ['已编辑', 'Edited'],
  'fd.just_now': ['刚刚', 'just now'], 'fd.yesterday': ['昨天 {time}', 'Yesterday {time}'],
  'fd.like': ['赞', 'Like'], 'fd.comment': ['评论', 'Comment'],
  'fd.save': ['收藏', 'Save'], 'fd.saved': ['已收藏', 'Saved'], 'fd.saves': ['收藏的动态', 'Saved posts'], 'fd.save_done': ['已收藏，在“我的 → 收藏的动态”里能找到', 'Saved. Find it under Me → Saved posts'],
  'fd.save_soon': ['收藏得太快了，稍等一下再试', 'Too fast; try again in a moment'], 'fd.save_full': ['收藏已经满了，先取消一些再收藏', 'Your saved posts are full; remove some first'],
  'fd.likers': ['{names} 等 {n} 人', '{names} and {n} in all'], 'fd.likers_few': ['{names}', '{names}'],
  'fd.all_comments': ['查看全部 {n} 条评论', 'See all {n} comments'],
  'fd.folded': ['有 {n} 条评论被商家折叠 · 查看', '{n} comments folded by the store · Show'],
  'fd.folded_mark': ['已被商家折叠', 'Folded by the store'],
  'fd.reply_to': ['回复', 'to'],
  'fd.reply': ['回复', 'Reply'], 'fd.delete': ['删除', 'Delete'], 'fd.report': ['举报', 'Report'], 'fd.translate': ['翻译', 'Translate'], 'fd.original': ['看原文', 'Original'],
  'fd.checking': ['审核中，只有你能看到', 'Being checked; only you can see it'],
  'fd.comment_ph': ['说点什么…（最多 300 字）', 'Say something… (300 characters at most)'],
  'fd.reply_ph': ['回复 {name}', 'Reply to {name}'],
  'fd.send': ['发送', 'Send'],
  'fd.sent_check': ['已发出，审核通过后大家就能看到', 'Sent. Everyone sees it once it is checked.'],
  'fd.comments_off': ['商家关闭了这条动态的评论', 'The store switched comments off for this post'],
  'fd.delete_confirm': ['确定删除这条评论？', 'Delete this comment?'],
  'fd.video': ['视频', 'Video'], 'fd.close': ['关闭', 'Close'],
  'fd.enter_store': ['进店', 'Open the store'],
  'fd.detail': ['动态详情', 'Post'],
  // "更多推荐" under a post (docs/PLAZA_RECO_DESIGN.md RC70, RC71)
  'fd.more_title': ['更多推荐', 'More like this'],
  'fd.more_next': ['再看一些', 'Show more'],
  'fd.more_login': ['登录看更多', 'Sign in to see more'],
  'fd.more_login_hint': ['登录以后可以一直往下看', 'Sign in and the list goes on'],
  'fd.store_tag': ['商家', 'Store'],
  'fd.comments_n': ['评论 {n}', 'Comments {n}'],
  'fd.no_comments': ['还没有评论，来说两句吧', 'No comments yet. Say something!'],
  'fd.claimed': ['已领取，下单时自动使用', 'Claimed; it applies at checkout'],
  // the reminder before something unkind goes out (§8.4)
  'fd.kind_title': ['这句话可能会让别人不舒服', 'This may upset people'],
  'fd.kind_body': ['要改一下吗？照样发也可以，但要等平台审核。', 'Change it? You can send it as it is, but the platform checks it first.'],
  'fd.kind_edit': ['改一下', 'Change it'], 'fd.kind_send': ['照样发', 'Send anyway'],
  // the gate (§8.1)
  'fd.gate_title': ['第一次发言前', 'Before you write'],
  'fd.gate_age': ['我已年满 {n} 岁', 'I am {n} or older'],
  'fd.gate_rules': ['我已阅读并同意《社区规范》', 'I have read and accept the community rules'],
  'fd.gate_name': ['昵称（别人看到的名字，不会显示手机号）', 'Nickname (what others see; never your phone number)'],
  'fd.gate_name_ph': ['不填就叫“食客 1234”', 'Left empty: "Diner 1234"'],
  'fd.gate_ok': ['开始发言', 'Start'],
  'fd.rules_title': ['社区规范', 'Community rules'],
  'fd.rule_1': ['不发违法、色情、暴力、赌博、毒品、仇恨和歧视的内容', 'Nothing illegal, sexual, violent, about gambling or drugs, hateful or discriminating'],
  'fd.rule_2': ['不骚扰、不人身攻击，不泄露别人的手机号、住址、车牌和照片', 'No harassment or insults; never someone else\'s phone, address, plate or photos'],
  'fd.rule_3': ['不留手机号、微信号、Telegram 等联系方式和外部链接', 'No phone numbers, WeChat, Telegram or other contacts, no outside links'],
  'fd.rule_4': ['只写自己真实的经历', 'Only what you really had'],
  'fd.rule_5': ['不刷屏，不发无意义的内容', 'No spam, nothing meaningless'],
  'fd.rule_6': ['不发和吃喝、店铺无关的买卖：租房、招聘、代购、换汇、签证中介', 'No selling that has nothing to do with food or the store: flats, jobs, buying for others, money exchange, visas'],
  'fd.rules_note': ['批评店铺可以，只要是真实经历。违反规范的内容会被删除，严重的会被禁言。', 'Criticising a store is fine if it is what really happened. What breaks the rules is taken down; serious cases are muted.'],
  // errors (§12.6)
  'fd.e_contact': ['请删掉联系方式或链接再发：{found}', 'Take the contact or link out and send again: {found}'],
  'fd.e_blocked': ['这段内容违反社区规范第 {rule} 条，不能发出', 'This breaks rule {rule} of the community and cannot go out'],
  'fd.e_need_order': ['在平台完成过一单的顾客才能评论', 'Customers who have had an order here can comment'],
  'fd.e_muted': ['你被禁言到 {day}，期间不能发言，可以正常点单', 'You cannot write until {day}. You can still order.'],
  'fd.e_muted_forever': ['你已被永久禁言，可以正常点单', 'You can no longer write here. You can still order.'],
  'fd.e_off': ['这个账号不能使用社区功能', 'This account cannot use the community'],
  'fd.e_daily': ['今天已经发满 {n} 条，明天再来', 'That is {n} for today; come back tomorrow'],
  'fd.e_here_limit': ['在这条动态下今天已经评论 {n} 次', 'You commented {n} times on this post today'],
  'fd.e_soon': ['发得太快了，请 {n} 秒后再发', 'Too fast; wait {n} seconds'],
  'fd.e_comments_off': ['这条动态关闭了评论', 'Comments are off for this post'],
  'fd.e_gone': ['内容已经不在了', 'It is no longer there'],
  'fd.e_appealed': ['每次处理只能申诉一次', 'Each decision can be appealed once'],
  'fd.e_appeal_late': ['已经超过申诉期限', 'The time to appeal is over'],
  'fd.e_translate': ['暂时翻译不了，请稍后再试', 'Translation is not available right now'],
  'fd.e_login': ['请先登录', 'Sign in first'],
  // reports (§8.5)
  'fd.report_title': ['举报', 'Report'],
  'fd.r.illegal': ['违法', 'Illegal'], 'fd.r.sexual': ['色情', 'Sexual'], 'fd.r.violence': ['暴力或人身安全', 'Violence or safety'],
  'fd.r.harass': ['骚扰或人身攻击', 'Harassment or insults'], 'fd.r.privacy': ['泄露个人信息', 'Personal details'],
  'fd.r.scam': ['诈骗或导流', 'Scam or contacts'], 'fd.r.fake': ['虚假晒单', 'Fake review'], 'fd.r.spam': ['广告刷屏', 'Spam'],
  'fd.r.copied': ['不是 TA 自己拍的', 'Not their own work'], 'fd.r.filmed': ['拍到我了，我没同意', 'I am in it and did not agree'],
  'fd.r.minor': ['涉及未成年人', 'About a child'], 'fd.r.other': ['其他', 'Other'],
  'fd.r.follow_spam': ['反复关注骚扰我', 'Keeps following me to pester me'],
  'fd.report_note': ['补充说明（可不填）', 'Anything to add (optional)'],
  'fd.report_send': ['提交举报', 'Report'],
  'fd.report_done': ['已收到举报，处理结果会发到“我的 → 消息”', 'Thanks. You will find the outcome in My > Messages.'],
  'fd.block_failed': ['已收到举报，但拉黑没成功：{why}', 'Report sent, but blocking did not go through: {why}'],
  // my record in the community (§11.4, §11.5)
  'fd.me_title': ['社区记录', 'Community record'],
  'fd.me_none': ['没有处理记录', 'Nothing here'],
  // the heat of my posts (docs/PLAZA_HEAT_DESIGN.md §8)
  'fd.ht.title': ['我的动态热度', 'The heat of my posts'],
  'fd.ht.sub': ['最近 30 天发到广场的动态。热度看最近 {days} 天有多少人点开、认真看、点赞、收藏、评论、分享和关注你，越新越值钱；看到的人里愿意互动的越多，热度越高。每人每种只算一次，大约每 5 分钟更新；热度不能花钱买。',
    'Your posts in the plaza of the last 30 days. The heat counts the people who opened, read, liked, saved, commented on or shared a post, or followed you from it, in the last {days} days: the more recent, the more it counts, and the larger the share of readers who did something, the higher the heat. Each person counts once for each, and it is worked out about every 5 minutes. It cannot be bought.'],
  'fd.ht.heat': ['热度 {n}', 'Heat {n}'],
  'fd.ht.nums': ['{likes} 赞 · {comments} 评论', '{likes} likes · {comments} comments'],
  'fd.ht.none': ['最近 30 天没有发到广场的动态', 'No posts in the plaza in the last 30 days'],
  // read in cities further away (§8): the tier, where, and why not
  'fd.ht.far_sub': ['热度到了档位，周边城市、全国，甚至各地读得懂的人也能看到你的动态。', 'Once its heat reaches a tier, your post is shown in cities nearby, across the country, and even to readers of its language everywhere.'],
  'fd.ht.tier': ['第 {n} 档', 'Tier {n}'], 'fd.ht.pick': ['平台推荐', 'Featured'],
  'fd.ht.cities': ['{list}也能看到', 'Also shown in {list}'],
  'fd.ht.cities_n': ['{list}等 {n} 个城市也能看到', 'Also shown in {list} and more, {n} cities in all'],
  'fd.ht.all': ['全国的广场都能看到', 'Shown in every plaza of the country'],
  'fd.ht.no_city': ['这个范围里暂时没有别的城市', 'No other city within its range yet'],
  'fd.ht.home': ['只在{city}', 'In {city} only'], 'fd.ht.home0': ['只在本城', 'In its own city only'],
  'fd.ht.next': ['离第 {tier} 档还差 {n}', '{n} more to tier {tier}'],
  // 热度 2.0 (docs/PLAZA_RECO_DESIGN.md §11): the furthest tier, what the next one asks for, and what the heat is made of
  'fd.ht.world': ['各地读得懂的人都能看到', 'Shown to readers of its language everywhere'],
  'fd.ht.next_people': ['离第 {tier} 档还差 {n} 人互动', '{n} more people to tier {tier}'],
  'fd.ht.next_both': ['离第 {tier} 档：热度还差 {n}，还差 {p} 人互动', 'To tier {tier}: {n} more heat and {p} more people'],
  'fd.ht.back': ['更远的读者互动不多，回到上一档的范围（不是处罚）', 'Readers further away did little with it, so it is back to the tier before (not a penalty)'],
  'fd.ht.vs.more': ['比同类动态更受欢迎', 'Doing better than similar posts'],
  'fd.ht.vs.same': ['和同类动态差不多', 'About the same as similar posts'],
  'fd.ht.vs.less': ['看到的人不少，互动的不多', 'Seen by many, but few did anything with it'],
  'fd.ht.people': ['{n} 人互动', '{n} people engaged'],
  // who met it (docs/PLAZA_RECO_DESIGN.md RC73): the people signed in, its city's and the others apart
  'fd.ht.seen': ['{n} 人看到', 'Seen by {n} people'],
  'fd.ht.seen_split': ['{n} 人看到：本城 {home} 人，外地 {far} 人', 'Seen by {n} people: {home} in its city, {far} elsewhere'],
  'fd.ht.seen_far': ['{n} 人看到：本城 {home} 人，外地 {far} 人（{list}）', 'Seen by {n} people: {home} in its city, {far} elsewhere ({list})'],
  'fd.ht.seen_far_n': ['{n} 人看到：本城 {home} 人，外地 {far} 人（{list}等 {c} 个城市）', 'Seen by {n} people: {home} in its city, {far} elsewhere ({list} and more, {c} cities in all)'],
  'fd.ht.trial': ['正在给第一批读者看：已经有 {n} 人看到，目标是发出 {h} 小时内 {need} 人', 'Being shown to its first readers: {n} have seen it so far; the aim is {need} within {h} hours of posting'],
  'fd.ht.k.open': ['点开', 'Opened'], 'fd.ht.k.read': ['认真看', 'Read'], 'fd.ht.k.like': ['点赞', 'Liked'], 'fd.ht.k.save': ['收藏', 'Saved'],
  'fd.ht.k.comment': ['评论', 'Commented'], 'fd.ht.k.share': ['分享', 'Shared'], 'fd.ht.k.follow': ['关注', 'Followed'],
  'fd.ht.stay.off': ['你关了“让更远的地方看到我的动态”', 'You switched off "Let people farther away see my posts"'],
  'fd.ht.stay.near': ['这条你选了“只给附近的人看”', 'You chose "Only for people nearby" for this post'],
  'fd.ht.stay.topic': ['这个话题只在本城显示', 'Posts of this topic stay in their own city'],
  'fd.ht.stay.wait': ['热度够了，平台看过以后再放到更远的城市', 'Hot enough; it goes further once the platform has looked at it'],
  'fd.ht.stay.reports': ['有举报还没处理完，暂时不再往外扩', 'Reports on it are not settled yet, so it goes no further for now'],
  'fd.ht.stay.held': ['平台决定先不往更远的城市放，原因见下面的记录', 'The platform holds it where it is; see the record below for why'],
  'fd.ht.stay.local': ['平台限定只在本城显示，原因见下面的记录', 'The platform keeps it in its own city; see the record below for why'],
  'fd.ht.stay.gamed': ['平台认定有刷热度的情况，暂时只在本城显示，原因见下面的记录', 'The platform found heat pushed up, so it stays in its own city for now; see the record below for why'],
  'fd.ht.off_hint': ['你关了“让更远的地方看到我的动态”，动态只在所在城市附近显示。', 'You switched off "Let people farther away see my posts": your posts show around your own city only.'],
  'fd.ht.off_go': ['去隐私设置打开', 'Switch it on in Privacy'],
  'fd.ht.sep': ['、', ', '],
  'fd.a.reach_hold': ['热门动态先不往更远的城市放', 'Hot post held where it is'],
  'fd.a.reach_local': ['动态只在本城显示', 'Post kept in its own city'],
  'fd.a.heat_gamed': ['认定刷热度', 'Heat found to be pushed up'],
  'fd.a_why': ['原因：{why}', 'Why: {why}'],
  'fd.a.follow_stop': ['不能关注别人', 'Cannot follow anyone'],
  'fd.a.fans_fake': ['部分粉丝不计入粉丝数', 'Some followers not counted'],
  'fd.a_fans': ['{n} 位粉丝', '{n} followers'],
  'fd.a_fans_why': ['平台认定这些粉丝不是真实关注', 'The platform found these followers not to be real'],
  'fd.a_fans_days': ['{days} 天内不出现在“推荐关注”里', 'Not among the suggested accounts for {days} days'],
  'fd.a.remove': ['删除内容', 'Taken down'], 'fd.a.severe': ['删除并永久禁言', 'Taken down and muted for good'],
  'fd.a.mute': ['禁言', 'Muted'], 'fd.a.cleanup': ['清理发言', 'Cleaned up'],
  // a person stopped from posting jobs (docs/OPEN_HIRING_DESIGN.md §7.3); ordering goes on
  'fd.a.hire_off_customer': ['停用招聘', 'Stopped from posting jobs'],
  // the same of homes and second-hand things, and a post taken out of the plaza
  'fd.a.house_off': ['停用房屋发布', 'Stopped from posting homes'], 'fd.a.market_off': ['停用二手发布', 'Stopped from selling second-hand'],
  'fd.a.plaza_out': ['动态不在广场显示', 'Post taken out of the plaza'],
  'fd.a_copied': ['不是自己拍的视频', 'A video not your own'], 'fd.a_at': ['视频 {at} 处', 'At {at} of the video'],
  'fd.a_rule': ['违反社区规范第 {rule} 条', 'Rule {rule} of the community'],
  'fd.a_auto': ['系统发现', 'Found by the system'],
  'fd.a_until': ['到 {day}', 'Until {day}'], 'fd.a_forever': ['永久', 'For good'],
  'fd.a_removed': ['{n} 条', '{n} items'],
  'fd.appeal': ['申诉', 'Appeal'], 'fd.appeal_by': ['{day} 前可申诉', 'Appeal by {day}'],
  'fd.appeal_ph': ['说说为什么处理错了', 'Say why it was wrong'],
  'fd.appeal_send': ['提交申诉', 'Send the appeal'],
  'fd.ap.open': ['申诉审核中', 'Appeal being reviewed'], 'fd.ap.upheld': ['申诉未通过', 'Appeal turned down'], 'fd.ap.overturned': ['申诉通过，已恢复', 'Appeal upheld: undone'],
  'fd.lifted': ['已解除', 'Lifted'],
  // the store's page (§5)
  'ps.nav': ['店铺动态', 'Store posts'],
  'ps.intro': ['像朋友圈一样发新品、特价和活动。顾客在点单页“动态”里看到，可以点赞和评论。', 'Post new items, specials and events like a moments feed. Customers see them under "Posts" on your page and can like and comment.'],
  'ps.new': ['发动态', 'New post'], 'ps.edit': ['编辑动态', 'Edit post'],
  'ps.brand': ['品牌', 'Brand'], 'ps.also': ['同时发到其他品牌（每个品牌各一条）', 'Also post to other brands (one each)'],
  'ps.template': ['模板', 'Template'],
  'ps.tpl.new': ['新品上架', 'New item'], 'ps.tpl.special': ['今日特价', 'Today\'s special'], 'ps.tpl.event': ['活动预告', 'Coming up'],
  'ps.tpl.closed': ['今天休息', 'Closed today'], 'ps.tpl.soldout': ['售罄提醒', 'Sold out'], 'ps.tpl.': ['自己写', 'Write my own'],
  'ps.tx.new': ['新品上架！{item} 今天开卖，欢迎来尝鲜。', 'New today: {item}. Come and try it!'],
  'ps.tx.special': ['今日特价：{item}，数量有限，卖完即止。', 'Today\'s special: {item}. While it lasts.'],
  'ps.tx.event': ['活动预告：本周末下单有优惠，记得来！', 'Coming up: offers this weekend. See you!'],
  'ps.tx.closed': ['今天店休一天，明天照常营业，给大家带来不便请见谅。', 'We are closed today and open as usual tomorrow. Sorry for the trouble.'],
  'ps.tx.soldout': ['{item} 今天已经卖完了，谢谢大家支持，明天请早！', '{item} is sold out for today. Thank you! Come early tomorrow.'],
  'ps.text': ['文字', 'Text'], 'ps.text_ph': ['今天有什么新鲜事？（最多 1000 字，可以写门店电话，不能写微信号等联系方式和链接）', 'What is new today? (1000 characters at most; your store phone is fine, no WeChat or other contacts or links)'],
  'ps.media': ['图片或视频', 'Pictures or video'], 'ps.media_hint': ['最多 9 张图片，或者 1 条视频（最长 {n} 分钟）', 'Up to 9 pictures, or one video (up to {n} minutes)'],
  'ps.media_hint0': ['最多 9 张图片，或者 1 条视频', 'Up to 9 pictures, or one video'],
  'ps.publish_video': ['发布（传完自动发）', 'Publish (once it is sent)'], 'ps.posted_video': ['写好了，视频传完就自动发出去', 'Saved: it goes out once the video is sent'],
  'ps.st.preparing': ['视频准备中', 'Preparing the video'], 'ps.way_sent': ['视频已传 {a} / {b} 段', 'Video: {a} of {b} pieces sent'],
  'ps.unwritten': ['上次写的动态还没发，视频也还没传完。', 'Your last post is not published yet, and its video is not all sent.'], 'ps.unwritten_go': ['接着写', 'Go on with it'],
  'ps.add_pic': ['加图片', 'Add pictures'], 'ps.add_video': ['加视频', 'Add a video'], 'ps.remove': ['移除', 'Remove'],
  'ps.cards': ['卡片', 'Cards'], 'ps.cards_hint': ['最多 6 张同一种：商品、活动、领券、充值送。顾客打开时按当时的价格和活动显示。', 'Up to 6 of one kind: items, offers, coupons, top-ups. Customers see them as they are when they open the post.'],
  'ps.add_cards': ['加卡片', 'Add cards'],
  'ps.when': ['发布时间', 'When'], 'ps.now': ['现在发', 'Now'], 'ps.later': ['定时发（7 天内）', 'Later (within 7 days)'],
  'ps.pin': ['置顶（新置顶的替换旧的）', 'Pin to the top (replaces the pinned one)'], 'ps.comments_on': ['允许评论', 'Allow comments'],
  'ps.publish': ['发布', 'Post'], 'ps.save': ['保存', 'Save'], 'ps.cancel': ['取消', 'Cancel'],
  'ps.preview': ['顾客看到的样子', 'What customers see'],
  'ps.posted': ['已发布', 'Posted'], 'ps.scheduled_ok': ['已定时，到时间自动发布', 'Scheduled; it goes out by itself'],
  'ps.f.all': ['全部', 'All'], 'ps.f.published': ['已发布', 'Published'], 'ps.f.scheduled': ['定时', 'Scheduled'], 'ps.f.held': ['还没发出', 'Not out yet'], 'ps.f.removed': ['被平台删除', 'Taken down'],
  'ps.st.published': ['已发布', 'Published'], 'ps.st.scheduled': ['定时 {day}', 'At {day}'], 'ps.st.checking': ['审核中', 'Being checked'],
  'ps.st.pending': ['审核中', 'Being checked'], 'ps.st.folded': ['被举报，暂时隐藏', 'Reported; hidden for now'], 'ps.st.removed': ['已被平台删除', 'Taken down by the platform'],
  'ps.week': ['本周发了 {posts} 条 · {likes} 个赞 · {comments} 条评论', 'This week: {posts} posts · {likes} likes · {comments} comments'],
  'ps.last_week': ['上周 {posts} 条 · {likes} 赞 · {comments} 评论', 'Last week {posts} · {likes} likes · {comments} comments'],
  'ps.empty': ['还没有发过动态。发一条新品照片试试，顾客在点单页就能看到。', 'No posts yet. Try a picture of a new item: customers see it on your ordering page.'],
  'ps.pin_on': ['置顶', 'Pin'], 'ps.pin_off': ['取消置顶', 'Unpin'], 'ps.delete': ['删除', 'Delete'], 'ps.do_edit': ['编辑', 'Edit'],
  'ps.delete_confirm': ['删除后顾客就看不到了，确定删除？', 'Customers will no longer see it. Delete?'],
  'ps.comments': ['评论 {n}', 'Comments {n}'], 'ps.new_comments': ['{n} 条新评论', '{n} new comments'],
  'ps.reply_as': ['以 {name} 回复', 'Reply as {name}'],
  'ps.fold': ['折叠', 'Fold'], 'ps.unfold': ['取消折叠', 'Unfold'],
  'ps.fold_hint': ['商家不能删除顾客的评论，可以折叠（顾客点“查看”还能看到），或者举报给平台。', 'A store cannot delete customers\' comments. Fold one (customers can still open it) or report it to the platform.'],
  'ps.no_comments': ['还没有评论', 'No comments yet'],
  'ps.removed_why': ['违反社区规范第 {rule} 条', 'Breaks rule {rule} of the community'],
  'ps.appeal': ['申诉', 'Appeal'], 'ps.appeal_ph': ['说说为什么处理错了', 'Say why it was wrong'],
  'ps.appeal_sent': ['已提交申诉，结果会发到“平台消息”', 'Appeal sent; the answer comes in platform messages'],
  'ps.e_card': ['卡片里有已下架或已结束的活动，请换一张', 'A card is no longer on sale or running; pick another'],
  'ps.e_kind': ['动态只能带商品、活动、领券或充值送卡片', 'A post carries items, offers, coupons or top-up cards'],
  'ps.e_mix': ['图片和视频不能一起发', 'Pictures or a video, not both'],
  'ps.uploading': ['正在上传…', 'Uploading…'],
  'ps.brands_n': ['{n} 个品牌', '{n} brands'],
  'ps.item_ph': ['（商品名）', '(item)'],
  'ps.tpl_replace': ['换模板会替换现在写的文字，确定吗？', 'A template replaces what you wrote. Go ahead?'],
  'ps.template_hint': ['点一下带出示例文字', 'Tap one for a text to start from'],
  'ps.text_hint': ['只写一种语言，顾客端可以点“翻译”', 'One language is enough; customers can tap "Translate"'],
  'ps.e_type': ['只能上传 JPG、PNG、WebP、GIF 图片，或 MP4、MOV、WebM 视频', 'JPG, PNG, WebP or GIF pictures, or an MP4, MOV or WebM video'],
  'ps.saved': ['已保存', 'Saved'],
  'ps.check_note': ['发出后先过自动审核，一般几秒钟。', 'Each post is checked automatically first; that takes a few seconds.'],
  'ps.w_posts': ['本周发了', 'Posts this week'], 'ps.w_last': ['上周 {n} 条', 'Last week {n}'],
  'ps.w_likes': ['本周点赞', 'Likes this week'], 'ps.w_comments': ['本周评论', 'Comments this week'],
  'ps.folded': ['已折叠', 'Folded'], 'ps.replied': ['已回复', 'Answered'],
  'ps.reply_to_as': ['以 {name} 回复 {to}', 'Answer {to} as {name}'],
  'fd.report_done_store': ['已举报给平台，平台会尽快处理', 'Reported to the platform; it will look at it soon'],
  // the plaza (§7.5): one post a day per branch goes to the plaza of its city
  'ps.to_plaza': ['同时发到附近广场', 'Also post to the plaza nearby'],
  'ps.reach': ['会出现在：{city}附近 {km} 公里的广场', 'Shows in the plaza within {km} km of {city}'],
  'ps.no_map': ['门店还没设置地图位置，这条动态进不了附近广场，只会出现在店铺页和顾客的“关注”里', 'The store is not on the map yet: this post stays out of the plaza, on the store page and under "Following" only'],
  'ps.no_map_go': ['去设置门店位置', 'Set the store\'s place'],
  'ps.to_plaza_hint': ['每家门店每天进广场 1 条（从早上 10 点算起，几个品牌合计），附近的顾客都能看到', 'One post a day per branch goes to the plaza (from 10 am, all brands together), where customers nearby see it'],
  'ps.pz.in': ['已进广场', 'In the plaza'], 'ps.pz.held': ['进广场前审核中', 'Checked before the plaza'],
  'ps.pz.out': ['未进广场', 'Not in the plaza'], 'ps.pz.ask': ['发布时进广场', 'Goes to the plaza when posted'],
  // what posts bring (§5.3)
  'ps.w_views': ['本周看过', 'Seen this week'], 'ps.w_orders': ['带来订单', 'Orders they brought'],
  'ps.vs_last': ['比上周 {d}', '{d} on last week'],
  'ps.stats': ['看过 {views} · 点开 {opens} · 进店 {enters}', 'Seen {views} · opened {opens} · to the store {enters}'],
  'ps.stats_orders': ['带来 {n} 单 · {amount}', '{n} orders · {amount}'],
  // how far it is read, and what each city saw of it (docs/PLAZA_HEAT_DESIGN.md §8)
  'ps.rc_cities': ['按城市看', 'By city'], 'ps.rc_city': ['城市', 'City'], 'ps.rc_home': ['本城', 'own city'],
  'ps.rc_km': ['{km} 公里外', '{km} km away'], 'ps.rc_past': ['现在不再展示', 'no longer shown'],
  'ps.rc_views': ['看过', 'Seen'], 'ps.rc_opens': ['点开', 'Opened'], 'ps.rc_enters': ['进店', 'To the store'],
  'ps.sr_open': ['按来源看', 'By source'], 'ps.sr_src': ['来源', 'Source'], 'ps.sr_orders': ['带来订单', 'Orders'],
  'ps.sr.rec': ['推荐', 'For you'], 'ps.sr.near': ['附近', 'Nearby'], 'ps.sr.follow': ['关注', 'Following'], 'ps.sr.hot': ['热门', 'Hot'],
  'ps.sr.store': ['店铺页', 'Store page'], 'ps.sr.other': ['其他', 'Other'],
  'ps.sr_hint': ['每个人每天按第一次看到这条动态的地方算，订单算在顾客当天第一次看到它的地方。“其他”包括个人主页、分享的链接、粉丝群和搜索。',
    'Each person counts once a day, where they first saw the post; an order goes to where the customer first saw it that day. “Other” covers profiles, shared links, fan groups and search.'],
  'ps.rc_hint': ['热度高的动态，附近城市的广场也能看到。热度不能花钱买，商家也不能自己把动态推远。', 'Hot posts show in the plazas of cities nearby too. Heat cannot be bought, and a store cannot push a post further itself.'],
  'ps.ha': ['平台处理：{what}', 'The platform: {what}'],
  'ps.heat': ['热度 {n}', 'Heat {n}'],
  'ps.heat_tip': ['广场里的热度：按最近几天点赞、评论、分享和点开的人数算，每人只算一次；不能花钱买。',
    'Its heat in the plaza: the people who liked, commented on, shared and opened it in the last days, each of them once. It cannot be bought.'],
  'ps.stats_hint': ['按人数算，同一人一天算一次。带来订单：看过或点过之后 24 小时内在这家店完成的订单，一张单只算给最后接触的一条动态。', 'Counted in people, once a person a day. Orders: finished at this store within 24 hours of seeing or opening a post; each order goes to the last post the customer touched.'],
  // "帮我写" (Q20)
  'ps.ai': ['帮我写', 'Write it for me'],
  'ps.ai_ph': ['说几个词，比如：芒果冰沙新品，周末第二杯半价', 'A few words, e.g. new mango smoothie, second half price at the weekend'],
  'ps.ai_go': ['写', 'Write'], 'ps.ai_busy': ['正在写…', 'Writing…'],
  'ps.house_only': ['这是发到动态的房源：只能改这一句话（最多 {n} 字，可以不写）；图片和价钱跟着房源走。', 'This is a home sent to the feed: only its line can be changed (up to {n} characters, or none). Pictures and price follow the home.'],
  'ps.ai_note': ['按上面选的模板写一段，写好后放进文字框，你可以再改。', 'It writes a text for the template above and puts it in the box for you to change.'],
  'ps.ai_replace': ['写好的文字会替换现在框里的内容，确定吗？', 'The new text replaces what is in the box. Go ahead?'],
  'ps.e_ai_off': ['平台还没有开通帮写', 'Writing help is not set up yet'],
  'ps.e_ai_limit': ['今天的帮写次数用完了，明天再来', 'Today\'s writing help is used up; try again tomorrow'],
  'ps.e_ai_failed': ['这次没写出来，换几个词再试试', 'Nothing came out this time; try other words'],
  // the line on the orders page (§5.1)
  'ps.nudge_first': ['还没发过动态。发一条新品照片，顾客在点单页和附近广场都能看到。', 'No posts yet. Post a picture of a new item: customers see it on your page and in the plaza nearby.'],
  'ps.nudge_new': ['新店第一周：发第一条动态，附近广场的“新店”话题里就能看到你。', 'Your first week: post something and you show under "New places" in the plaza nearby.'],
  'ps.nudge_quiet': ['已经 {n} 天没发动态了，发一条让老顾客知道你今天有什么。', 'No post for {n} days. Tell your regulars what you have today.'],
  'ps.nudge_go': ['去发动态', 'Write a post'], 'ps.nudge_close': ['今天不再提醒', 'Not today'],
})
