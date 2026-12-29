// 粉丝 in the store's back office (docs/FOLLOW_DESIGN.md §14): how many
// follow the brand, the last 30 days by day and by where the button was, the
// list of who follows (a community name, a picture, a level: never a phone
// number, nothing to download), and what the page of the store's posts says
// of them.
import { get, post, put } from './api'
import { extend } from './i18n'
import type { PostFace } from './posts'

export type FanSourceKey = 'store' | 'post' | 'card' | 'suggest' | 'link' | 'other'
// face.ops: an account of the platform. It is in the list with its label,
// whatever the label's setting, and in none of the page's numbers
// (docs/OPS_API_DESIGN.md YY12a, YY17).
export interface StoreFan { customer_id: number; face: PostFace; at: string; source: FanSourceKey; new?: boolean }
export interface FanDay { day: string; new: number; gone: number }
export interface StoreFans {
  followers: number; here: number; chain?: boolean
  new: number; gone: number; follow_views: number
  days: FanDay[]; sources: { k: FanSourceKey; n: number }[]
  rows: StoreFan[]; more: boolean; new_fans: number
  // followers the platform found made up and does not count, while that stands (GS82)
  fake?: StoreFansFake
}
// why: surge (fresh new followers in a day, hollow of whom never ordered and
// never wrote) or mutual (followed each other with fresh accounts within a day)
export interface StoreFansFake {
  action_id: number; at: string; n: number; days: number; why: 'surge' | 'mutual'; fresh: number; hollow: number
  appeal: '' | 'open' | 'upheld' | 'overturned'; appeal_until?: string
}

export const storeFans = (bid: number, brand = 0, q = '', offset = 0) =>
  get<StoreFans>(`/merchant/branches/${bid}/fans?offset=${offset}${brand ? '&brand=' + brand : ''}${q ? '&q=' + encodeURIComponent(q) : ''}`)
export const storeFansSeen = (bid: number, brand = 0) => post(`/merchant/branches/${bid}/fans/seen${brand ? '?brand=' + brand : ''}`)

// 关注礼 (GS77): the brand's coupon for a new follower as the store sets it,
// and how it went. total, day: the most in all and a day of the store's, null
// no limit. sells: the store takes orders (one that only hires has no gift)
export interface FollowGift {
  brand_id: number; on: boolean; kind: 'store_free' | 'store_threshold' | 'store_delivery'; value: number; threshold: number; valid_days: number
  total: number | null; day: number | null; currency: string; sells: boolean; given: number; today: number; used: number; spent: number
}
export const followGift = (bid: number, brand = 0) => get<FollowGift>(`/merchant/branches/${bid}/follow-gift${brand ? '?brand=' + brand : ''}`)
export const saveFollowGift = (bid: number, g: Pick<FollowGift, 'brand_id' | 'on' | 'kind' | 'value' | 'threshold' | 'valid_days' | 'total' | 'day'>) =>
  put<FollowGift>(`/merchant/branches/${bid}/follow-gift`, g)

extend({
  'fo.sm.tab': ['粉丝', 'Followers'], 'fo.sm.tab_posts': ['动态', 'Posts'],
  // followers the platform does not count (GS82)
  'fo.sm.fake': ['平台认定 {n} 位粉丝不是真实关注，这些粉丝不再计入粉丝数', 'The platform found {n} followers not to be real; they are no longer counted'],
  'fo.sm.fake_surge': ['原因：一天里新增的 {fresh} 位粉丝里，{hollow} 位没有下过单也没有发过言。', 'Why: of {fresh} new followers in one day, {hollow} never ordered and never wrote.'],
  'fo.sm.fake_mutual': ['原因：同一天里和 {fresh} 个账号互相关注。', 'Why: following each other with {fresh} accounts within one day.'],
  'fo.sm.fake_days': ['{day} 起 {days} 天内，店铺不出现在“推荐关注”里；店铺动态和点单都不受影响。', 'For {days} days from {day} the store is not among the suggested accounts; its posts and orders go on as before.'],
  'fo.sm.fake_appeal': ['申诉', 'Appeal'], 'fo.sm.fake_appeal_by': ['觉得处理错了，可以在 {day} 前申诉。', 'If this is wrong, you can appeal by {day}.'],
  'fo.sm.fake_appeal_ph': ['说说这些粉丝是怎么来的，比如做了什么活动', 'Say where these followers came from, such as a promotion you ran'],
  'fo.sm.fake_appeal_send': ['提交申诉', 'Send the appeal'], 'fo.sm.fake_appeal_open': ['申诉已提交，平台审核中。', 'Appeal sent: the platform is reviewing it.'],
  'fo.sm.fake_appeal_upheld': ['申诉未通过。', 'The appeal was turned down.'],
  'fo.sm.new_n': ['{n} 位新粉丝', '{n} new'],
  'fo.sm.head': ['关注了这家店的顾客，会在广场的“关注”里看到你发的每一条动态。', 'Customers who follow the store see every post of yours on the plaza’s “Following”.'],
  'fo.sm.head_chain': ['这个品牌一共 {n} 位粉丝，其中 {m} 位是从本店关注的。', 'The brand has {n} followers; {m} of them followed at this store.'],
  'fo.sm.n_all': ['粉丝', 'Followers'], 'fo.sm.n_all_chain': ['粉丝（整个品牌）', 'Followers (whole brand)'],
  'fo.sm.n_here': ['从本店关注 {n}', '{n} followed here'],
  'fo.sm.n_new': ['最近 30 天新增', 'New in 30 days'], 'fo.sm.n_gone': ['最近 30 天取消', 'Unfollowed in 30 days'],
  'fo.sm.n_views': ['30 天里在“关注”页看过动态', 'Views on “Following”, 30 days'], 'fo.sm.n_views_unit': ['人次，同一人一天算一次', 'a person counts once a day'],
  'fo.sm.trend': ['每天新增和取消', 'New and unfollowed by day'], 'fo.sm.trend_sub': ['最近 30 天 · 人', 'Last 30 days · people'],
  'fo.sm.s_new': ['新增', 'New'], 'fo.sm.s_gone': ['取消', 'Unfollowed'],
  'fo.sm.trend_none': ['最近 30 天还没有人关注或取消', 'Nobody followed or unfollowed in the last 30 days'],
  'fo.sm.trend_table': ['看表格', 'As a table'], 'fo.sm.trend_chart': ['看折线', 'As a chart'], 'fo.sm.day': ['日期', 'Day'],
  'fo.sm.src': ['从哪关注的', 'Where they followed'], 'fo.sm.src_sub': ['最近 30 天新增 {n} 人次', '{n} follows in 30 days'],
  'fo.sm.src.store': ['店铺页', 'Store page'], 'fo.sm.src.post': ['动态', 'A post'], 'fo.sm.src.card': ['资料卡', 'Profile card'],
  'fo.sm.src.suggest': ['推荐关注', 'Suggested'], 'fo.sm.src.link': ['分享链接', 'Shared link'], 'fo.sm.src.other': ['搜索和其他', 'Search and other'],
  'fo.sm.src_hint': ['“动态”是顾客看到你发的动态后点的关注：动态发得好，这一行会涨。', '“A post” is a follow from one of your posts: good posts make this line grow.'],
  'fo.sm.src_none': ['最近 30 天还没有新粉丝', 'No new followers in the last 30 days'],
  'fo.sm.list': ['粉丝', 'Followers'], 'fo.sm.list_sub': ['{n} 位 · 新的在上面', '{n} · newest first'], 'fo.sm.search': ['搜昵称', 'Search a name'],
  'fo.sm.c_fan': ['粉丝', 'Follower'], 'fo.sm.c_at': ['关注时间', 'Followed'], 'fo.sm.c_src': ['从哪关注的', 'From'],
  'fo.sm.card': ['看资料卡', 'Open card'], 'fo.sm.new': ['新', 'New'],
  'fo.sm.empty': ['还没有粉丝。顾客在店铺页或你的动态上点“关注”，就会出现在这里。', 'No followers yet. Customers who tap “Follow” on the store page or on a post of yours appear here.'],
  'fo.sm.none_found': ['没有找到这个昵称的粉丝', 'No follower of that name'], 'fo.sm.more': ['再看 30 位', 'Show 30 more'],
  'fo.sm.privacy': ['只显示社区昵称、头像和等级。没有手机号，不能导出；看不到粉丝还关注了哪些别的店。',
    'Only the community name, picture and level. No phone numbers and nothing to export; you cannot see which other stores a follower follows.'],
  'fo.sm.today': ['今天 {t}', 'Today {t}'], 'fo.sm.yesterday': ['昨天 {t}', 'Yesterday {t}'],
  // 关注礼 (GS77, GS79)
  'fo.sm.g.title': ['关注礼', 'Follower gift'], 'fo.sm.g.on': ['开着', 'On'], 'fo.sm.g.off': ['没开', 'Off'],
  'fo.sm.g.what': ['新粉丝关注时自动领到一张券。每位顾客每个品牌只领一次，取消关注再关注不再给。', 'A new follower gets a coupon on following. Each customer gets it once a brand: following again after unfollowing gives no other.'],
  'fo.sm.g.line': ['给新粉丝：{c}，领取后 {n} 天内有效', 'To a new follower: {c}, valid {n} days'],
  'fo.sm.g.day': ['每天最多送 {n} 张，今天已送 {m} 张', 'At most {n} a day; {m} given today'], 'fo.sm.g.day_none': ['每天不限张数，今天已送 {m} 张', 'No limit a day; {m} given today'],
  'fo.sm.g.total': ['一共最多送 {n} 张', 'at most {n} in all'], 'fo.sm.g.total_none': ['总数不限', 'no limit in all'],
  'fo.sm.g.stats': ['已送 {g} 张 · 已用 {u} 张 · 店铺承担 {m}', '{g} given · {u} used · cost you {m}'],
  'fo.sm.g.set': ['设置', 'Set up'], 'fo.sm.g.edit': ['修改', 'Change'], 'fo.sm.g.turn_off': ['关掉', 'Turn off'], 'fo.sm.g.save_on': ['保存并打开', 'Save and turn on'],
  'fo.sm.g.f_day': ['每天最多送几张', 'Most a day'], 'fo.sm.g.f_total': ['一共最多送几张', 'Most in all'], 'fo.sm.g.f_blank': ['不填就是不限', 'Blank: no limit'],
  'fo.sm.g.cost': ['券由店铺承担，和店铺的其他优惠券一样在下单时抵扣。修改不影响已经送出的券。', 'The store bears the coupon, as with its other coupons. Changes leave coupons already given as they are.'],
  'fo.sm.g.saved': ['关注礼已保存，新粉丝关注时就会领到', 'Saved: new followers get it on following'],
  'fo.sm.g.off_done': ['关注礼已关掉。已经送出的券到期前照样能用', 'Turned off. Coupons already given stay usable until they expire'],
  'fo.sm.g.no_right': ['设置关注礼需要“优惠活动和优惠券”的权限。', 'Setting the gift needs the “Offers and coupons” permission.'],
  // on the page of the store's posts
  'fo.sm.w_fans': ['本周新增粉丝', 'New followers this week'], 'fo.sm.w_gone': ['取消 {n}', '{n} unfollowed'],
  'fo.sm.p_views': ['关注页看过 {n}', 'Seen on Following {n}'],
  'fo.sm.compose': ['粉丝 {n} 人会在“关注”里看到这条，不占每天进广场的 1 条。', '{n} followers see this on “Following”; it does not use the day’s one post in the plaza.'],
})
