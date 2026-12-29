// 关注 (docs/FOLLOW_DESIGN.md): following a person or a store, the plaza's
// page "关注" with its row of faces, the lists of following and followers,
// and what the pages say about them. A store followed is a store kept, as
// "收藏" was (/customer/favorites/:slug); the word is "关注" everywhere now.
import { reactive } from 'vue'
import { ApiError, del, get, post, put } from './api'
import { customer } from './customer'
import { extend, intlTag, locale, t } from './i18n'
import { mallSpot } from './mall'
import { moved } from './followStore'
import { plazaError } from './plaza'
import type { FeedPost, PostFace } from './posts'

// following a store, and its followers: the two calls a store's own page
// makes, kept apart so that page loads them alone
export { followMoves, followStore, storeFollow } from './followStore'

// what a press of the button answers: how the two stand now, and the
// account's followers
// first: the first account the reader ever followed (GS46)
// gift: the coupon a store gave for this follow (关注礼, GS77)
export interface FollowGiftGot { coupon_id: number; kind: string; value: number; threshold: number; currency: string; expires_at: string }
export interface FollowState { followed: boolean; follows_me?: boolean; starred?: boolean; followers: number; first?: boolean; gift?: FollowGiftGot }
// on a person's page and card. can: a button shows ('closed': grey, they take
// no new followers, GS7); lists: the reader may open their two lists (GS17)
export interface PersonFollow { followers: number; following: number; followed?: boolean; follows_me?: boolean; starred?: boolean; can?: '' | 'yes' | 'closed'; lists?: boolean }
export interface StoreFollow { followers: number; followed?: boolean; starred?: boolean }
// the page "关注": seen_at is when it was last opened (what is newer is over
// the line "上次看到这里"); no next: the days it reads are read to their end
// what an account one follows put up in the plaza's other channels: one line among the posts (GS32)
// brand_id: the brand's, for a store's
export interface FollowNote { kind: 'market' | 'job' | 'house' | 'yp'; id: number; code?: string; title: string; at: string; by: PostFace; brand_id?: number }
export const noteTo = (n: FollowNote) => n.kind === 'market' ? `/market/${n.id}` : n.kind === 'job' ? `/jobs/${n.id}`
  : n.kind === 'house' ? `/homes/${n.code}` : `/directory/${n.code}`
export interface FollowingPage { posts: FeedPost[]; next?: string; seen_at?: string; need_login?: boolean; following: number; days: number; notes?: FollowNote[] }
// who: what the page is asked one account's posts alone with
export interface StripEntry { face: PostFace; who: string; fresh?: boolean; starred?: boolean }
export interface FollowStrip { accounts: StripEntry[]; dot: boolean; following: number; fans: number }
export interface FollowRow {
  face: PostFace; bio?: string; brand_id?: number; open?: boolean; followers: number
  followed?: boolean; follows_me?: boolean; can?: '' | 'yes' | 'closed'
  // one's own lists: 特别关注, since when, a follower not seen yet, and one followed whose page is theirs alone now
  starred?: boolean; at?: string; new?: boolean; hidden?: boolean
}
export interface FollowList { rows: FollowRow[]; next?: string; people: number; stores: number; fans: number; new_fans?: number; mine?: boolean; public?: boolean }
export type FollowTab = 'people' | 'stores' | 'fans'
// where a button was pressed (GS14): counted, never shown to anyone
export type FollowSource = '' | 'page' | 'post' | 'card' | 'store' | 'list' | 'suggest' | 'search' | 'link'

const enc = encodeURIComponent
// post: the post the button is on; a follow from a post counts for its heat
// (docs/PLAZA_RECO_DESIGN.md §7.1)
const from = (s: FollowSource, post = 0) => s ? `?source=${s}${s === 'post' && post > 0 ? `&post=${post}` : ''}` : ''
const lang = () => `lang=${enc(locale.value)}`

export const followPerson = (handle: string, on: boolean, source: FollowSource = '', post = 0) =>
  (on ? put<FollowState>(`/customer/follows/people/${enc(handle)}${from(source, post)}`, {}) : del<FollowState>(`/customer/follows/people/${enc(handle)}`)).then(moved)
export const starPerson = (handle: string, on: boolean) => put(`/customer/follows/people/${enc(handle)}/star`, { on }).then(moved)
export const starStore = (slug: string, on: boolean) => put(`/customer/favorites/${enc(slug)}/star`, { on }).then(moved)
export const removeFan = (handle: string) => del(`/customer/fans/${enc(handle)}`).then(moved)

// gone: how many of the lines shown have left the list since the page was
// read: the next one starts that much sooner
export interface ListAsk { tab: FollowTab; q?: string; sort?: string; after?: string; gone?: number }
const listQuery = (a: ListAsk) => new URLSearchParams({ tab: a.tab, q: a.q ?? '', sort: a.sort ?? '', after: a.after ?? '', ...(a.gone ? { gone: String(a.gone) } : {}), lang: locale.value }).toString()
export const myFollows = (a: ListAsk) => get<FollowList>(`/customer/follows?${listQuery(a)}`)
export const personFollows = (handle: string, a: ListAsk) => get<FollowList>(`/people/${enc(handle)}/follows?${listQuery(a)}`)

// where the reader is goes along: a store that does not bring orders there says so (GS31)
export function following(q: { filter: string; who: string; after: string; notes?: boolean }) {
  const p = new URLSearchParams({ filter: q.filter, who: q.who, after: q.after, lang: locale.value })
  if (q.notes === false) p.set('notes', '0')
  const spot = mallSpot()
  if (spot) { p.set('lat', String(spot.lat)); p.set('lng', String(spot.lng)) }
  return get<FollowingPage>(`/plaza/following?${p}`)
}
export const followingStrip = () => get<FollowStrip>(`/plaza/following/strip?${lang()}`)
export const followingSeen = () => post('/plaza/following/seen')

// ---- whom to follow (§11) and the accounts a search finds (GS47) ----
export type SuggestWhy = 'fan' | 'ordered' | 'group' | 'liked' | 'new' | 'city'
export interface Suggestion extends FollowRow { why: SuggestWhy }
// city: the plaza's city the reader reads (0: none); round: which five ("换一批")
export const followSuggest = (city: number, round: number) =>
  get<{ rows: Suggestion[]; more: boolean }>(`/plaza/following/suggest?${lang()}&round=${round}${city ? `&plaza=${city}` : ''}`)
export const skipSuggest = (kind: 'person' | 'store', id: string) => post('/customer/follows/suggest/skip', { kind, id })
export interface AccountsFound { people: FollowRow[]; stores: FollowRow[] }
export const findAccounts = (q: string) => get<AccountsFound>(`/plaza/accounts?${lang()}&q=${enc(q)}`)

// ---- the dot on "关注" in the plaza's bar (GS22) ----
// Asked at most once a minute while someone is signed in; the page "关注"
// puts it out when it is opened.
export const followDot = reactive({ on: false, following: 0, at: 0 })
// an answer asked for before the dot was put out, or before a newer one, says nothing of it
let dotAsk = 0
export function checkFollowDot(force = false) {
  if (!customer.verified) { followDotOff(); return }
  if (!force && Date.now() - followDot.at < 60e3) return
  followDot.at = Date.now()
  const n = ++dotAsk
  void followingStrip().then(s => { if (n === dotAsk) followDot.on = s.dot; followDot.following = s.following }).catch(() => null)
}
export function followDotOff() { dotAsk++; followDot.on = false }

// ---- numbers (GS19): whole below ten thousand, short from there ----
export function count(n: number): string {
  if (n < 10000) return n.toLocaleString(intlTag())
  return new Intl.NumberFormat(intlTag(), { notation: 'compact', maximumFractionDigits: 1 }).format(n)
}

// which of its four looks a button has (§5)
export function followLook(s: { followed?: boolean; follows_me?: boolean }): 'follow' | 'back' | 'following' | 'mutual' {
  return s.followed ? (s.follows_me ? 'mutual' : 'following') : s.follows_me ? 'back' : 'follow'
}

// followError says plainly what stopped a follow
export function followError(e: unknown): string {
  if (e instanceof ApiError) {
    const n = Number(e.details?.limit ?? 0)
    switch (e.code) {
      case 'FOLLOW_PAUSED': return t('fo.e.paused')
      case 'FOLLOW_OFF': return t('fo.e.off')
      // the platform keeps them from following for a time (GS83): until when
      case 'FOLLOW_STOPPED': return t('fo.e.stopped', { day: e.details?.until ? new Date(String(e.details.until)).toLocaleString(intlTag(), { dateStyle: 'medium', timeStyle: 'short' }) : '' })
      case 'FOLLOW_BLOCKED': return t('fo.e.blocked')
      case 'FOLLOW_HIDDEN': return t('fo.e.hidden')
      case 'FOLLOW_CLOSED': return t('fo.closed')
      case 'FOLLOW_MAX': return t('fo.e.max', { n })
      case 'FOLLOW_DAY': return t('fo.e.day', { n })
      case 'FOLLOW_HOUR': return t('fo.e.hour')
      case 'FOLLOW_AGAIN': return t('fo.e.again', { n })
      case 'FOLLOW_STAR_MAX': return t('fo.e.star_max', { n })
      case 'NOT_FOLLOWING': return t('fo.e.not_following')
      case 'FOLLOW_LISTS_PRIVATE': return t('fo.l.private')
    }
  }
  return plazaError(e)
}

extend({
  // the button's four looks (§5)
  'fo.follow': ['关注', 'Follow'],
  'fo.back': ['回关', 'Follow back'],
  'fo.following': ['已关注', 'Following'],
  'fo.mutual': ['互相关注', 'Mutual'],
  'fo.closed': ['TA 不接受新的关注', 'Not taking new followers'],
  'fo.done': ['已关注，TA 的新动态会出现在“关注”里', 'Following: their new posts show under “Following”'],
  // the first account one ever follows (GS46): said in place of fo.done
  'fo.done_first': ['已关注。想第一时间看到新动态，可以把 TA 设成“特别关注”，发了会提醒你', 'Following. To see new posts first, star them: you get an alert when they post'],
  'fo.done_store': ['已关注，店铺的新动态会出现在广场的“关注”里', 'Following: the store’s new posts show under “Following” in the plaza'],
  'fo.done_gift': ['已关注，店铺送你一张券：{c}，在“我的优惠”里', 'Following. The store gave you a coupon: {c}. It is in “My offers”'],
  'fo.undone': ['已取消关注', 'Unfollowed'],
  'fo.unfollow': ['取消关注', 'Unfollow'],
  'fo.unfollow_confirm': ['不再关注“{name}”？', 'Unfollow “{name}”?'],
  'fo.star': ['设为特别关注', 'Star'],
  'fo.unstar': ['取消特别关注', 'Remove the star'],
  'fo.starred': ['特别关注', 'Starred'],
  'fo.star_on': ['已设为特别关注，在“关注”页排在最前面', 'Starred: first in the row on “Following”'],
  'fo.star_off': ['已取消特别关注', 'Star removed'],
  // numbers (§6)
  'fo.n_following': ['关注', 'Following'],
  'fo.n_fans': ['粉丝', 'Followers'],
  'fo.n_posts': ['动态', 'Posts'],
  'fo.n_likes': ['获赞', 'Likes'],
  'fo.fans_n': ['粉丝 {n}', '{n} followers'],
  // the plaza's first channel (§7)
  'fo.nav': ['关注', 'Following'],
  'fo.f.all': ['全部', 'All'], 'fo.f.people': ['人', 'People'], 'fo.f.stores': ['店铺', 'Stores'], 'fo.f.starred': ['特别关注', 'Starred'],
  'fo.list': ['关注列表', 'Following list'],
  'fo.strip_all': ['全部', 'All'],
  'fo.only': ['只看“{name}”的动态', 'Only posts from “{name}”'],
  'fo.only_x': ['看全部', 'Show all'],
  'fo.tucked': ['{name} 还发了 {n} 条', '{n} more from {name}'],
  'fo.seen_line': ['上次看到这里', 'You were here last time'],
  // 分享主页 (GS88): the poster with the numbers and the page's QR
  'fo.ps.go': ['分享主页', 'Share page'],
  'fo.ps.title': ['分享主页', 'Share this page'],
  'fo.ps.scan': ['扫码打开主页，登录后点关注', 'Scan to open the page, sign in and follow'],
  'fo.ps.scan_store': ['扫码进店，登录后点关注', 'Scan to open the store, sign in and follow'],
  'fo.ps.tip': ['保存图片发给朋友，或者长按图片转发', 'Save the picture and send it, or press and hold it to forward'],
  'fo.ps.save': ['保存图片', 'Save picture'],
  'fo.ps.share': ['分享', 'Share'],
  'fo.ps.copy': ['复制链接', 'Copy link'],
  'fo.ps.saved': ['图片已保存', 'Picture saved'],
  'fo.ps.copied': ['链接已复制', 'Link copied'],
  'fo.ps.drawing': ['正在生成图片…', 'Drawing the picture…'],
  'fo.ps.failed': ['图片没生成出来，可以先复制链接', 'The picture could not be drawn. Copy the link instead.'],
  'fo.ps.alt': ['{name} 的主页海报', 'Poster of {name}’s page'],
  'fo.ps.text': ['来看看 {name} 的主页', 'Have a look at {name}’s page'],
  'fo.nt.market': ['{name} 发布了一件闲置：{title}', '{name} listed for sale: {title}'],
  'fo.nt.job': ['{name} 发布了一个职位：{title}', '{name} posted a job: {title}'],
  'fo.nt.house': ['{name} 发布了一套房源：{title}', '{name} listed a home: {title}'],
  'fo.nt.yp': ['{name} 登记了黄页：{title}', '{name} added to the directory: {title}'],
  'fo.nt.chip': ['发布', 'Listings'],
  'fo.nt.chip_t': ['显示关注的人和店发布的闲置、职位、房源、黄页', 'Show what the accounts you follow put up: second-hand, jobs, homes, directory'],
  'fo.end_t': ['都看完了', 'You’re all caught up'],
  'fo.end_s': ['你关注的人和店最近 {n} 天的动态就这些', 'That is everything from the last {n} days'],
  'fo.go_feed': ['去“动态”逛逛', 'Browse the feed'],
  'fo.empty_t': ['还没有关注任何人', 'You follow no one yet'],
  'fo.empty_s': ['关注喜欢的人和店，他们的新动态会按时间出现在这里，不管在哪个城市。', 'Follow people and stores you like: their new posts show here by time, whichever city they are in.'],
  'fo.empty_how': ['在别人的主页、动态详情或店铺页点“关注”就可以', 'Tap “Follow” on a profile, a post or a store page'],
  'fo.quiet_t': ['最近 {n} 天没有新动态', 'Nothing new in the last {n} days'],
  'fo.quiet_s': ['你关注的人和店发了动态会出现在这里', 'Posts from the people and stores you follow show here'],
  'fo.none_here': ['这里没有动态', 'No posts here'],
  'fo.login_t': ['登录后看你关注的人和店的动态', 'Sign in to see posts from the people and stores you follow'],
  'fo.no_delivery': ['不在配送范围', 'Outside the delivery area'],
  'fo.pc_mine': ['我的关注', 'My follows'],
  'fo.manage': ['管理', 'Manage'],
  'fo.fresh': ['有新动态', 'New posts'],
  // the lists (§8)
  'fo.l.title': ['关注列表', 'Following list'],
  'fo.l.title_of': ['TA 的关注和粉丝', 'Their following and followers'],
  'fo.l.people': ['关注的人', 'People'], 'fo.l.stores': ['关注的店', 'Stores'], 'fo.l.fans': ['粉丝', 'Followers'],
  'fo.l.search': ['搜名字', 'Search names'],
  'fo.l.sort_new': ['最近关注', 'Recently followed'], 'fo.l.sort_posted': ['最近发过动态', 'Recently posted'],
  'fo.l.hidden': ['TA 没有公开主页，看不到动态', 'Their page is private: nothing to read'],
  'fo.l.new': ['新', 'New'],
  'fo.l.follows_you': ['关注了你', 'Follows you'],
  'fo.l.remove': ['移除', 'Remove'],
  'fo.l.remove_t': ['移除这位粉丝？', 'Remove this follower?'],
  'fo.l.remove_s': ['移除以后 TA 不再关注你，不会通知 TA。TA 以后还能再关注；不想被 TA 关注可以拉黑。', 'They stop following you and are not told. They can follow again: block them if you do not want that.'],
  'fo.l.removed': ['已移除', 'Removed'],
  'fo.l.block': ['拉黑 TA', 'Block them'],
  'fo.l.only_me': ['这个列表只有你能看到。想让别人也能看，到“隐私设置”里打开。', 'Only you see this list. Turn it on in Privacy to let others see it.'],
  'fo.l.public': ['别人也能看到你的关注和粉丝列表，可以在“隐私设置”里关掉。', 'Others can see your lists too. Turn it off in Privacy.'],
  'fo.l.none_people': ['还没有关注的人', 'You follow no people yet'],
  'fo.l.none_stores': ['还没有关注的店', 'You follow no stores yet'],
  'fo.l.none_fans': ['还没有粉丝', 'No followers yet'],
  'fo.l.none_q': ['没有找到', 'Nothing found'],
  'fo.l.none': ['这里还没有人', 'Nobody here yet'],
  'fo.l.private': ['TA 没有公开关注和粉丝列表', 'Their lists are private'],
  'fo.l.login': ['登录后看你的关注和粉丝', 'Sign in to see who you follow and who follows you'],
  // what stops a follow (GS9, GS10, GS12)
  'fo.e.paused': ['关注功能暂时关闭，请稍后再试', 'Following is paused for now. Try again later.'],
  'fo.e.off': ['你的账号现在不能关注别人', 'Your account cannot follow others right now'],
  'fo.e.stopped': ['你暂时不能关注别人，{day} 恢复。原因见“我的 → 社区记录”。', 'You cannot follow anyone until {day}. See Me → Community record for why.'],
  'fo.e.blocked': ['不能关注这个账号', 'This account cannot be followed'],
  'fo.e.hidden': ['TA 没有公开主页，不能关注', 'Their page is private and cannot be followed'],
  'fo.e.max': ['最多关注 {n} 个，先取消几个再关注', 'You can follow up to {n}. Unfollow some first.'],
  'fo.e.day': ['今天关注得太多了（每天最多 {n} 个），明天再来', 'Too many follows today (up to {n} a day). Come back tomorrow.'],
  'fo.e.hour': ['关注得太快了，过一会儿再试', 'Too fast. Try again in a while.'],
  'fo.e.again': ['今天已经关注过 TA {n} 次了，明天再来', 'You followed them {n} times today. Try again tomorrow.'],
  'fo.e.star_max': ['特别关注最多 {n} 个，先取消几个', 'Up to {n} starred. Remove some first.'],
  'fo.e.not_following': ['先关注 TA', 'Follow them first'],
  // privacy (GS66)
  'fo.pv.h': ['关注', 'Following'],
  'fo.pv.follow_ok': ['允许别人关注我', 'Let others follow me'],
  'fo.pv.follow_ok_s': ['关了以后没人能新关注你，已有的粉丝不变', 'When off, nobody new can follow you. The followers you have stay.'],
  'fo.pv.lists': ['公开我的关注和粉丝列表', 'Show my following and followers lists'],
  'fo.pv.lists_s': ['关着的时候别人只看得到数字', 'When off, others see only the numbers'],
  'fo.pv.suggest': ['把我推荐给别人', 'Suggest me to others'],
  'fo.pv.suggest_s': ['只有发过公开动态的人才会被推荐', 'Only people with public posts are suggested'],
  'fo.pv.notify': ['新粉丝通知', 'New follower notices'],
  'fo.pv.notify_s': ['合并成一条；要不要在设备上提醒，在“消息设置”里选', 'Grouped into one; choose in Message settings whether your device alerts you'],
  'fo.pv.tell': ['把我发布的职位、房源、黄页告诉粉丝', 'Tell my followers of the jobs, homes and directory entries I put up'],
  'fo.pv.tell_s': ['关着的时候，粉丝不会从你这里知道这些是你发的。你发的二手闲置本来就在主页的“在卖”里，不归这个开关管', 'When off, followers are not told these are yours. What you sell second-hand is on your page already, whatever this says'],
  'fo.pv.self_note': ['设成“仅自己”就不能被关注', 'A page for you alone cannot be followed'],
  // "我的 → 我的关注"
  'fo.badge': ['关注', 'Following'],
  'fo.mix_t': ['你关注了 {name}，所以在这里看到', 'You follow {name}, so it shows here'],
  'fo.mix_s': ['这条动态来自{city}，离这里约 {km} 公里', 'This post is from {city}, about {km} km from here'],
  'fo.mix_s1': ['这条动态来自{city}', 'This post is from {city}'],
  'fo.mix_s0': ['这条动态不在本城的范围里', 'This post is from outside this city'],
  'fo.others': ['TA 的其他动态', 'More from them'],
  'fo.others_store': ['这家店的其他动态', 'More from this store'],
  'fo.others_pic': ['[图片]', '[Photo]'],
  'fo.others_likes': ['{n} 赞', '{n} likes'],
  'fo.strip_t': ['关注的人有新动态', 'New from people you follow'],
  'fo.sg.title': ['推荐关注', 'Who to follow'],
  'fo.sg.title_guest': ['本城受欢迎的账号', 'Popular in this city'],
  'fo.sg.next': ['换一批', 'Show others'],
  'fo.sg.skip': ['不感兴趣', 'Not interested'],
  'fo.sg.skipped': ['好的，90 天内不再推荐这个账号', 'OK, this account will not be suggested for 90 days'],
  'fo.sg.note': ['只按你在这里下过的单、点过的赞和本城的公开动态来推荐，不读通讯录，也不会替你关注任何人', 'Suggested only from your orders and likes here and from public posts in this city. We never read your contacts or follow anyone for you.'],
  'fo.sg.w.fan': ['关注了你', 'Follows you'],
  'fo.sg.w.ordered': ['你下过单', 'You ordered here'],
  'fo.sg.w.group': ['你在这家店的粉丝群里', 'You are in this store\'s group'],
  'fo.sg.w.liked': ['你赞过或评论过 TA 的动态', 'You liked or commented on their posts'],
  'fo.sg.w.new': ['本城新店', 'New in this city'],
  'fo.sg.w.city': ['本城 · 最近常发动态', 'This city · posts often lately'],
  'fo.sr.people': ['用户', 'People'],
  'fo.sr.stores': ['店铺', 'Stores'],
  'fo.sr.more': ['展开全部 {n} 个', 'Show all {n}'],
  'fo.me_people': ['关注的人和粉丝', 'People you follow, and followers'],
})
