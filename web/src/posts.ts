// Store posts and the community under them (docs/FEED_PLAZA_DESIGN.md):
// what the pages read and send, and the texts customers and stores see.
import { ref } from 'vue'
import { ApiError, del, get, newKey, post, put } from './api'
import { extend, intlTag, t } from './i18n'
import type { CardRef, CardView } from './cards'

export interface PostMedia { t: 'image' | 'video'; url: string; poster?: string; w?: number; h?: number; media?: number }
export interface PostFace { kind: 'brand' | 'customer'; slug?: string; name: string; name_en?: string; logo?: string; color?: string; handle?: string; avatar?: boolean }
export interface PostComment {
  id: number; post_id: number; parent_id?: number; author: PostFace; reply_to?: string; body: string; lang: string
  status: string; folded?: boolean; at: string; mine?: boolean
}
export interface PostAction { id: number; kind: string; rule: number; at: string; appeal: string; appeal_until?: string }
export interface FeedPost {
  id: number; author: PostFace; body: string; lang: string; media: PostMedia[]; cards: CardView[]; status: string
  pinned?: boolean; comments_on: boolean; at: string; edited?: boolean; likes: number; comment_count: number; liked?: boolean
  likers: string[]; comments: PostComment[]; folded: number; mine?: boolean
  action?: PostAction; template?: string; brand_id?: number; card_refs?: CardRef[]
  // the plaza (§7): topic, city, whether it is in the plaza, the store a customer tagged and "同款"
  topic?: string; plaza_id?: number; city?: string; plaza?: 'in' | 'held' | 'out' | 'ask'; tag?: { store: CardView; items: CardView[] }; coupon?: boolean; edit_until?: string
  // the store's own list: what it brought (§5.3), and its heat in the plaza (PLAZA_HEAT_DESIGN §8)
  stats?: PostStats; heat?: number
  // in the plaza's list: the city of the address where it is, and how far in whole km, 0 within one (PLAZA_RADIUS_DESIGN §6.3)
  area?: string; km?: number
  // a store's post to some of its fans' groups only, and (the store's own list) which (PROFILE_MOMENTS_DESIGN §7.4)
  audience?: 'groups'; groups?: { id: number; name: string }[]
}
// people who saw, opened, went to the store; finished orders within 24 hours and their total
export interface PostStats { views: number; opens: number; enters: number; orders: number; amount: number }
export interface FeedPage { posts: FeedPost[]; more: boolean; brand?: PostFace }
export interface StorePostWeek { posts: number; likes: number; comments: number; views: number; orders: number; amount: number }
// reach: where its posts show in the plaza, or that the store is not on the map (PLAZA_RADIUS_DESIGN §12)
export interface PlazaReach { city: string; radius_km: number; located: boolean }
export interface StorePostList { posts: FeedPost[]; more: boolean; new_comments: number; week: StorePostWeek; last_week: StorePostWeek; ai_write: boolean; reach?: PlazaReach | null; heat?: boolean }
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
  by?: string; appeal_by?: string; customer_id?: number; branch_id?: number; who?: string
}

export const POST_TEXT_MAX = 1000
export const COMMENT_MAX = 300
export const POST_IMAGES_MAX = 9
export const REPORT_REASONS = ['illegal', 'sexual', 'violence', 'harass', 'privacy', 'scam', 'fake', 'spam', 'minor', 'other'] as const
export const TEMPLATES = ['new', 'special', 'event', 'closed', 'soldout', ''] as const

// ---- customers ----
export const storeFeed = (slug: string, offset = 0, brand = 0) =>
  get<FeedPage>(`/stores/${encodeURIComponent(slug)}/posts?offset=${offset}${brand ? '&brand=' + brand : ''}&lang=${encodeURIComponent(document.documentElement.lang || '')}`)
export const postDetail = (id: number) => get<FeedPost>(`/posts/${id}`)
export const likePost = (id: number, on: boolean) => post<{ likes: number; liked: boolean }>(`/posts/${id}/like`, { on })
export const addComment = (id: number, body: string, replyTo = 0, anyway = false) =>
  post<{ id: number; status: string }>(`/posts/${id}/comments`, { body, reply_to: replyTo, anyway })
export const deleteMyComment = (id: number) => del(`/customer/post-comments/${id}`)
export const translatePost = (kind: 'post' | 'comment', id: number, lang: string) =>
  get<{ text: string }>(`/${kind === 'post' ? 'posts' : 'post-comments'}/${id}/translation?lang=${lang}`)
export const report = (kind: 'post' | 'comment' | 'news_comment', id: number, reason: string, note: string) => post('/community/reports', { kind, id, reason, note })
export const myCommunity = () => get<CommunityMe>('/customer/community')
export const joinCommunity = (nickname: string, ageMin = 0) => post<CommunityMe>('/customer/community/join', { age_ok: true, rules_ok: true, nickname, age_min: ageMin })
export const myActions = () => get<{ actions: ModAction[] }>('/customer/community/actions')
// the heat of my posts in the plaza (docs/PLAZA_HEAT_DESIGN.md §8); on: the platform works it out
export interface MyHeatPost { id: number; body: string; thumb?: string; at: string; heat: number; likes: number; comments: number }
export interface MyHeat { on: boolean; posts: MyHeatPost[]; points: Record<string, number>; days: number }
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
export const postBadge = (bid: number) => get<{ new_comments: number }>(`${base(bid)}/post-badge`)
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
    case 'COMMENTS_OFF': return t('fd.e_comments_off')
    case 'POST_NOT_FOUND': case 'COMMENT_NOT_FOUND': return t('fd.e_gone')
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
  'fd.r.minor': ['涉及未成年人', 'About a child'], 'fd.r.other': ['其他', 'Other'],
  'fd.report_note': ['补充说明（可不填）', 'Anything to add (optional)'],
  'fd.report_send': ['提交举报', 'Report'],
  'fd.report_done': ['已收到举报，处理结果会发到“我的 → 消息”', 'Thanks. You will find the outcome in My > Messages.'],
  'fd.block_failed': ['已收到举报，但拉黑没成功：{why}', 'Report sent, but blocking did not go through: {why}'],
  // my record in the community (§11.4, §11.5)
  'fd.me_title': ['社区记录', 'Community record'],
  'fd.me_none': ['没有处理记录', 'Nothing here'],
  // the heat of my posts (docs/PLAZA_HEAT_DESIGN.md §8)
  'fd.ht.title': ['我的动态热度', 'The heat of my posts'],
  'fd.ht.sub': ['最近 30 天发到广场的动态。热度按最近 {days} 天点赞、评论、分享和点开的人数算，每人只算一次，大约每 5 分钟更新；热度不能花钱买。',
    'Your posts in the plaza of the last 30 days. The heat counts the people who liked, commented on, shared and opened a post in the last {days} days, each of them once, and is worked out about every 5 minutes. It cannot be bought.'],
  'fd.ht.heat': ['热度 {n}', 'Heat {n}'],
  'fd.ht.nums': ['{likes} 赞 · {comments} 评论', '{likes} likes · {comments} comments'],
  'fd.ht.none': ['最近 30 天没有发到广场的动态', 'No posts in the plaza in the last 30 days'],
  'fd.a.remove': ['删除内容', 'Taken down'], 'fd.a.severe': ['删除并永久禁言', 'Taken down and muted for good'],
  'fd.a.mute': ['禁言', 'Muted'], 'fd.a.cleanup': ['清理发言', 'Cleaned up'],
  // a person stopped from posting jobs (docs/OPEN_HIRING_DESIGN.md §7.3); ordering goes on
  'fd.a.hire_off_customer': ['停用招聘', 'Stopped from posting jobs'],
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
  'ps.media': ['图片或视频', 'Pictures or video'], 'ps.media_hint': ['最多 9 张图片，或者 1 段视频（30 秒内、20 MB 以内）', 'Up to 9 pictures, or one video (30 seconds, 20 MB at most)'],
  'ps.add_pic': ['加图片', 'Add pictures'], 'ps.add_video': ['加视频', 'Add a video'], 'ps.remove': ['移除', 'Remove'],
  'ps.cards': ['卡片', 'Cards'], 'ps.cards_hint': ['最多 6 张同一种：商品、活动、领券、充值送。顾客打开时按当时的价格和活动显示。', 'Up to 6 of one kind: items, offers, coupons, top-ups. Customers see them as they are when they open the post.'],
  'ps.add_cards': ['加卡片', 'Add cards'],
  'ps.when': ['发布时间', 'When'], 'ps.now': ['现在发', 'Now'], 'ps.later': ['定时发（7 天内）', 'Later (within 7 days)'],
  'ps.pin': ['置顶（新置顶的替换旧的）', 'Pin to the top (replaces the pinned one)'], 'ps.comments_on': ['允许评论', 'Allow comments'],
  'ps.publish': ['发布', 'Post'], 'ps.save': ['保存', 'Save'], 'ps.cancel': ['取消', 'Cancel'],
  'ps.preview': ['顾客看到的样子', 'What customers see'],
  'ps.posted': ['已发布', 'Posted'], 'ps.scheduled_ok': ['已定时，到时间自动发布', 'Scheduled; it goes out by itself'],
  'ps.f.all': ['全部', 'All'], 'ps.f.published': ['已发布', 'Published'], 'ps.f.scheduled': ['定时', 'Scheduled'], 'ps.f.held': ['审核中', 'Being checked'], 'ps.f.removed': ['被平台删除', 'Taken down'],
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
  'ps.e_video_big': ['视频不能超过 {n} MB', 'The video must be {n} MB at most'],
  'ps.e_video_long': ['视频不能超过 {n} 秒', 'The video must be {n} seconds at most'],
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
  'ps.heat': ['热度 {n}', 'Heat {n}'],
  'ps.heat_tip': ['广场里的热度：按最近几天点赞、评论、分享和点开的人数算，每人只算一次；不能花钱买。',
    'Its heat in the plaza: the people who liked, commented on, shared and opened it in the last days, each of them once. It cannot be bought.'],
  'ps.stats_hint': ['按人数算，同一人一天算一次。带来订单：看过或点过之后 24 小时内在这家店完成的订单，一张单只算给最后接触的一条动态。', 'Counted in people, once a person a day. Orders: finished at this store within 24 hours of seeing or opening a post; each order goes to the last post the customer touched.'],
  // "帮我写" (Q20)
  'ps.ai': ['帮我写', 'Write it for me'],
  'ps.ai_ph': ['说几个词，比如：芒果冰沙新品，周末第二杯半价', 'A few words, e.g. new mango smoothie, second half price at the weekend'],
  'ps.ai_go': ['写', 'Write'], 'ps.ai_busy': ['正在写…', 'Writing…'],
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
