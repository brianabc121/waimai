// 用户等级, the customer's side (docs/USER_LEVEL_DESIGN.md §9, DJ41, brian
// 2026-12-24: "用户端如何提升等级只需要写一个大概"). A customer reads their
// level, their growth all together, how far the next level is and whether
// the level is safe; each level's threshold and perks; and which kinds of
// things make them grow. Never what a thing is worth: the server does not
// say it either.
import { get, post, put } from '../api'
import { couponTitle } from '../coupons'
import { extend, intlTag, t } from '../i18n'

// a level coupon (§8.2, DJ35): a platform coupon of the reader's country, so much off an order of so much (0: any)
export interface LvCoupon { value: number; min: number }
export interface LvPerks { frame: boolean; posts: number; comments: number; meetups: number; support: boolean }
export interface LvNext { level: number; min: number; gap: number; orders: number; reviews: number; confirm: boolean }
export interface LvKeep { review_at: string; safe: boolean; gap: number; orders: number; reviews: number; down_at: string | null; down_to: number }
export interface MyLevel {
  on: boolean; level: number; levels: number; color: string; min: number; growth: number; orders: number; reviews: number
  next: LvNext | null; top_wait: boolean; updated_at: string | null; next_run: string
  window: 'rolling' | 'total'; keep: LvKeep | null; expiring: number; frozen: boolean; frozen_until: string | null
  perks: LvPerks; shown: boolean; cheer: number; ways: LvWay[]
  // gift: the upgrade coupon that came with the level to cheer; month: what the level gets each month; both in currency
  gift: LvCoupon | null; month: LvCoupon | null; currency?: string
}
export type LvWay = 'spend' | 'review' | 'meetup' | 'group' | 'plaza'
export interface LvStep { level: number; color: string; min: number; orders: number; reviews: number; confirm: boolean; perks: LvPerks; up: LvCoupon | null; month: LvCoupon | null }
export interface LvLadder { on: boolean; window: 'rolling' | 'total'; hour: number; steps: LvStep[]; max_down: number; hold_days: number; notice: boolean; ways: LvWay[]
  // the money of the level coupons of the reader's country ('' for none), and the days an upgrade coupon lasts
  currency: string; coupon_days: number }

// The colour of a level's badge where the page was not told one (look.ts).
export { lvColor } from './look'

export const myLevel = (brief = false) => get<MyLevel>('/customer/level' + (brief ? '?brief=1' : ''))
export const levelLadder = () => get<LvLadder>('/customer/level/ladder')
export const setLevelShown = (shown: boolean) => put<MyLevel>('/customer/level/shown', { shown })
export const levelSeen = () => post<{ ok: boolean }>('/customer/level/seen', {})

// One perk of a level as a line of text: what it is, and a sentence about it.
export interface PerkLine { key: 'badge' | 'frame' | 'speak' | 'meetups' | 'support' | 'coupon_up' | 'coupon_month'; title: string; sub: string; icon: string }
// the coupons of a level, in the money they are given in
export interface LvGifts { up?: LvCoupon | null; month?: LvCoupon | null; currency?: string; days?: number }
const ICONS: Record<PerkLine['key'], string> = {
  badge: 'M6 4.500h12l3 4.500-9 10.500L3 9zM3 9h18M9.500 4.500 8 9l4 10.500L16 9l-1.500-4.500',
  frame: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM12 12.500a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM6.500 18.500c1-2.500 3-3.500 5.500-3.500s4.500 1 5.500 3.500',
  speak: 'M4.500 6.500A2.500 2.500 0 0 1 7 4h10a2.500 2.500 0 0 1 2.500 2.500v7A2.500 2.500 0 0 1 17 16h-5l-4.500 4v-4H7a2.500 2.500 0 0 1-2.500-2.500z',
  meetups: 'M5 6.500h14v13H5zM5 10.500h14M8.500 4v4M15.500 4v4',
  support: 'M5 13v-1a7 7 0 0 1 14 0v1M5 13h2.500v5H6a1 1 0 0 1-1-1zM19 13h-2.500v5H18a1 1 0 0 0 1-1zM16.500 18c0 1.700-1.500 2.500-3.500 2.500',
  coupon_up: 'M3.500 6.500h17v3a2.500 2.500 0 0 0 0 5v3h-17v-3a2.500 2.500 0 0 0 0-5zM9.500 7v10',
  coupon_month: 'M3.500 6.500h17v3a2.500 2.500 0 0 0 0 5v3h-17v-3a2.500 2.500 0 0 0 0-5zM9.500 7v10',
}
export const lvCouponText = (c: LvCoupon, currency: string) => couponTitle({ kind: 'platform_free', value: c.value, threshold: c.min }, currency)
// perkLines: what a level gives. The badge is every level's; the coupons are the reader's country's, where it has them.
export function perkLines(level: number, p: LvPerks, g?: LvGifts): PerkLine[] {
  const out: PerkLine[] = [{ key: 'badge', title: t('lv.p.badge', { lv: level }), sub: t('lv.p.badge_sub'), icon: ICONS.badge }]
  if (p.frame) out.push({ key: 'frame', title: t('lv.p.frame'), sub: t('lv.p.frame_sub'), icon: ICONS.frame })
  if (p.posts > 0 || p.comments > 0) {
    out.push({ key: 'speak', title: p.posts > 0 && p.comments > 0 ? t('lv.p.speak', { posts: p.posts, comments: p.comments })
      : p.posts > 0 ? t('lv.p.posts', { n: p.posts }) : t('lv.p.comments', { n: p.comments }), sub: t('lv.p.speak_sub'), icon: ICONS.speak })
  }
  if (p.meetups > 0) out.push({ key: 'meetups', title: t('lv.p.meetups', { n: p.meetups }), sub: t('lv.p.meetups_sub'), icon: ICONS.meetups })
  if (p.support) out.push({ key: 'support', title: t('lv.p.support'), sub: t('lv.p.support_sub'), icon: ICONS.support })
  if (g?.currency && g.up) out.push({ key: 'coupon_up', title: t('lv.p.coupon_up', { coupon: lvCouponText(g.up, g.currency) }), sub: t('lv.p.coupon_up_sub', { n: g.days || 30 }), icon: ICONS.coupon_up })
  if (g?.currency && g.month) out.push({ key: 'coupon_month', title: t('lv.p.coupon_month', { coupon: lvCouponText(g.month, g.currency) }), sub: t('lv.p.coupon_month_sub'), icon: ICONS.coupon_month })
  return out
}
// newPerks: the lines of a level that the level below does not have, or has less of.
export function newPerks(level: number, p: LvPerks, below: LvPerks | null, g?: LvGifts, gBelow?: LvGifts): PerkLine['key'][] {
  if (!below) return []
  const out: PerkLine['key'][] = []
  if ((g?.up?.value ?? 0) > (gBelow?.up?.value ?? 0)) out.push('coupon_up')
  if ((g?.month?.value ?? 0) > (gBelow?.month?.value ?? 0)) out.push('coupon_month')
  if (p.frame && !below.frame) out.push('frame')
  if (p.posts > below.posts || p.comments > below.comments) out.push('speak')
  if (p.meetups > below.meetups) out.push('meetups')
  if (p.support && !below.support) out.push('support')
  return out
}

// The kinds of things that make a customer grow, each with where it leads.
export const LV_WAYS: Record<LvWay, { to: string; icon: string }> = {
  spend: { to: '/', icon: 'M6 8h12l-1 11.500H7zM9 8V6.500a3 3 0 0 1 6 0V8' },
  review: { to: '/orders', icon: 'M14.500 5.500l4 4L9 19H5v-4zM12.500 7.500l4 4' },
  group: { to: '/messages', icon: 'M9 11a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM3.500 19a5.500 5.500 0 0 1 11 0M16 11.500a2.500 2.500 0 1 0 0-5M17 14.500c2 .500 3.500 2 3.500 4.500' },
  meetup: { to: '/events', icon: ICONS.meetups },
  plaza: { to: '/plaza', icon: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM3 12h18M12 3c2.500 2.500 3.500 5.500 3.500 9s-1 6.500-3.500 9c-2.500-2.500-3.500-5.500-3.500-9s1-6.500 3.500-9z' },
}

const num = (n: number) => n.toLocaleString(intlTag())
export const lvNum = num
// the day of a review: Manila's, where the platform's day turns, as the
// messages about it say (west of it the 1st read as the 31st, review d70f746 F23-11)
export const lvDay = (iso: string) => new Date(iso).toLocaleDateString(intlTag(), { month: 'short', day: 'numeric', timeZone: 'Asia/Manila' })
// a moment, in the reader's language and clock
export function lvWhen(iso: string): string {
  const d = new Date(iso), now = new Date()
  const time = d.toLocaleTimeString(intlTag(), { hour: '2-digit', minute: '2-digit' })
  if (d.toDateString() === now.toDateString()) return t('lv.today', { time })
  const tomorrow = new Date(now.getTime() + 86400000), yesterday = new Date(now.getTime() - 86400000)
  if (d.toDateString() === tomorrow.toDateString()) return t('lv.tomorrow', { time })
  if (d.toDateString() === yesterday.toDateString()) return t('lv.yesterday', { time })
  return d.toLocaleString(intlTag(), { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })
}

extend({
  'lv.growth': ['成长值 {n}', 'Growth {n}'],
  'lv.growth_label': ['成长值', 'Growth'],
  'lv.of': ['共 {n} 级', 'of {n} levels'],
  'lv.window': ['最近 12 个月', 'Last 12 months'],
  'lv.window_total': ['累计', 'All time'],
  'lv.gap': ['还差 {n} 成长值升 Lv{lv}', '{n} more growth to reach Lv{lv}'],
  'lv.gap_met': ['成长值已经够 Lv{lv}', 'Enough growth for Lv{lv}'],
  'lv.need_orders': ['还要完成 {n} 张订单', '{n, plural, one {# more completed order} other {# more completed orders}} needed'],
  'lv.need_reviews': ['还要写 {n} 条 15 字以上的评价', '{n, plural, one {# more review} other {# more reviews}} of 15+ characters needed'],
  'lv.need_confirm': ['达到后要平台确认才点亮', 'Once reached, it shows after the platform confirms it'],
  'lv.top': ['已经是最高等级', 'You are at the top level'],
  'lv.top_wait': ['成长值已经够 Lv{lv}，等平台确认后点亮', 'You have the growth for Lv{lv}; it shows once the platform confirms it'],
  'lv.daily': ['每天更新一次', 'Updated once a day'],
  'lv.updated': ['{when} 更新', 'Updated {when}'],
  'lv.not_yet': ['下一次更新：{when}', 'Next update: {when}'],
  'lv.today': ['今天 {time}', 'today {time}'],
  'lv.tomorrow': ['明天 {time}', 'tomorrow {time}'],
  'lv.yesterday': ['昨天 {time}', 'yesterday {time}'],
  'lv.keep_safe': ['{day} 复核等级，按现在的成长值不会降', 'Levels are reviewed on {day}. With your growth now, yours stays'],
  'lv.keep_risk': ['按现在的成长值，{day} 复核时会降到 Lv{to}。还差 {n} 成长值保住 Lv{lv}', 'With your growth now, the review on {day} takes you down to Lv{to}. {n} more growth keeps Lv{lv}'],
  'lv.keep_risk_cond': ['按现在的情况，{day} 复核时会降到 Lv{to}', 'As things stand, the review on {day} takes you down to Lv{to}'],
  'lv.keep_low': ['现在的成长值不够保住 Lv{lv}，还差 {n}', 'Your growth now does not keep Lv{lv}: {n} more needed'],
  'lv.expiring': ['{day} 前会有 {n} 成长值过期（只算最近 12 个月）', '{n} growth expires by {day} (only the last 12 months count)'],
  'lv.frozen': ['你的等级被平台暂时冻结到 {day}，期间不升不降。有疑问请联系平台客服', 'The platform froze your level until {day}; it does not move meanwhile. Contact platform support with any question'],
  'lv.frozen_forever': ['你的等级被平台冻结了，期间不升不降。有疑问请联系平台客服', 'The platform froze your level; it does not move meanwhile. Contact platform support with any question'],
  'lv.my_perks': ['我的权益', 'My perks'],
  'lv.all_perks': ['全部权益', 'All perks'],
  'lv.p.badge': ['Lv{lv} 徽章', 'Lv{lv} badge'],
  'lv.p.badge_sub': ['显示在名字旁边，可以在隐私设置里关掉', 'Shown next to your name; you can turn it off in Privacy'],
  'lv.p.frame': ['头像框', 'Avatar frame'],
  'lv.p.frame_sub': ['广场和资料卡里，头像外面一圈颜色', 'A ring of colour around your avatar in the plaza and on your card'],
  'lv.p.speak': ['每天多发 {posts} 条动态、{comments} 条评论', '{posts} more posts and {comments} more comments a day'],
  'lv.p.posts': ['每天多发 {n} 条动态', '{n} more posts a day'],
  'lv.p.comments': ['每天多发 {n} 条评论', '{n} more comments a day'],
  'lv.p.speak_sub': ['在广场每天能发的数量之上', 'On top of what the plaza lets everyone write a day'],
  'lv.p.meetups': ['同时 {n} 个活动', '{n} open meetups at once'],
  'lv.p.meetups_sub': ['你发起的、还没结束的活动可以有这么多个', 'Meetups you host that are not over yet'],
  'lv.p.support': ['平台客服优先', 'Priority support'],
  'lv.p.support_sub': ['联系平台客服时排在前面', 'You are answered first when you contact platform support'],
  'lv.p.coupon_up': ['升级券：{coupon}', 'Upgrade coupon: {coupon}'],
  'lv.p.coupon_up_sub': ['第一次升到这一级时送一张平台券，{n} 天内有效', 'A platform coupon the first time you reach this level, valid for {n, plural, one {# day} other {# days}}'],
  'lv.p.coupon_month': ['每月券：{coupon}', 'Monthly coupon: {coupon}'],
  'lv.p.coupon_month_sub': ['在这一级时每月送一张平台券，当月有效', 'A platform coupon each month while you are at this level, valid that month'],
  'lv.how': ['怎么升级', 'How to level up'],
  'lv.w.spend': ['下单消费', 'Order'],
  'lv.w.spend_sub': ['完成的订单都算，退款的不算', 'Every completed order counts; refunded ones do not'],
  'lv.w.spend_go': ['去逛逛', 'Browse'],
  'lv.w.review': ['写评价', 'Write reviews'],
  'lv.w.review_sub': ['写得用心，成长更快', 'Reviews written with care grow you faster'],
  'lv.w.review_go': ['去评价', 'Review'],
  'lv.w.group': ['发起或参加拼单', 'Start or join a group order'],
  'lv.w.group_sub': ['叫上朋友一起下单', 'Order together with friends'],
  'lv.w.group_go': ['去群里', 'Groups'],
  'lv.w.meetup': ['发起或参加活动', 'Host or join a meetup'],
  'lv.w.meetup_sub': ['到场签到才算', 'It counts once you check in'],
  'lv.w.meetup_go': ['去看看', 'Explore'],
  'lv.w.plaza': ['在广场发言、晒单', 'Post in the plaza'],
  'lv.w.plaza_sub': ['内容受欢迎，成长更快', 'Posts people like grow you faster'],
  'lv.w.plaza_go': ['去广场', 'Plaza'],
  'lv.how_note': ['做得越多、越用心，成长越快。成长值每天更新一次，做过的事下一次更新后能看到。刷单、刷评价、互刷点赞不算，还会被扣成长值。',
    'The more you do, and the more care you put in, the faster you grow. Growth is updated once a day: what you do shows after the next update. Fake orders, fake reviews and traded likes do not count, and cost you growth.'],
  'lv.rules': ['等级说明', 'About levels'],
  'lv.rules_short': ['说明', 'About'],
  'lv.r.from': ['成长值怎么来', 'Where growth comes from'],
  'lv.r.from_p': ['成长值看你最近 12 个月在平台上做的这几类事，综合计算：', 'Growth looks at these kinds of things you did on the platform in the last 12 months, taken together:'],
  'lv.r.from_p_total': ['成长值看你在平台上做的这几类事，综合计算：', 'Growth looks at these kinds of things you did on the platform, taken together:'],
  'lv.r.from_note': ['做得越多、越用心，成长越快。具体算法由平台决定，会不定期调整。', 'The more you do, and the more care you put in, the faster you grow. How it is worked out is the platform’s to decide, and changes from time to time.'],
  'lv.r.when': ['什么时候更新、怎么升降', 'Updates, going up and down'],
  'lv.r.when_daily': ['成长值和等级每天更新一次，做过的事下一次更新后能看到。', 'Growth and levels are updated once a day: what you do shows after the next update.'],
  'lv.r.when_up': ['成长值够了、条件满足就升。每一级要多少，在“全部权益”里看。', 'You go up as soon as you have the growth and meet the conditions. “All perks” says what each level takes.'],
  'lv.r.when_review': ['每月 1 号复核一次，不够才降，一次最多降 {n} 级，刚升上来 {days} 天内不降。', 'Levels are reviewed on the 1st of each month. You go down only when your growth no longer reaches your level, at most {n, plural, one {# level} other {# levels}} at a time, and never within {days} days of going up.'],
  'lv.r.when_notice': ['会降的话，提前一个月通知你。', 'You are told a month before a level would go down.'],
  'lv.r.never_down': ['等级只升不降。', 'Levels only go up.'],
  'lv.r.not': ['哪些不算', 'What does not count'],
  'lv.r.not_p': ['退款的订单、删掉的评价和动态不算。刷单、刷评价、互刷点赞和违规被删除的内容，会被扣成长值，严重的冻结等级。', 'Refunded orders and deleted reviews and posts do not count. Fake orders, fake reviews, traded likes and content removed for breaking the rules cost you growth; serious cases freeze your level.'],
  'lv.perks_title': ['等级权益', 'Level perks'],
  'lv.me': ['我', 'Me'],
  'lv.st_mine': ['现在的等级', 'Your level'],
  'lv.st_reached': ['已达到', 'Reached'],
  'lv.st_locked': ['还没到', 'Not yet'],
  'lv.need_title': ['升到 Lv{lv} 要同时满足（最近 12 个月）：', 'Lv{lv} takes all of these (last 12 months):'],
  'lv.need_title_total': ['升到 Lv{lv} 要同时满足：', 'Lv{lv} takes all of these:'],
  'lv.need_none': ['注册就是 Lv1', 'Everyone starts at Lv1'],
  'lv.c.growth': ['成长值 {n}', 'Growth {n}'],
  'lv.c.orders': ['完成的订单 {n} 张', '{n, plural, one {# completed order} other {# completed orders}}'],
  'lv.c.reviews': ['15 字以上的评价 {n} 条', '{n, plural, one {# review} other {# reviews}} of 15+ characters'],
  'lv.c.confirm': ['平台确认', 'Confirmed by the platform'],
  'lv.you': ['你 {n}', 'You: {n}'],
  'lv.perks_of': ['Lv{lv} 的权益', 'Lv{lv} perks'],
  'lv.new': ['新', 'New'],
  'lv.cheer': ['恭喜升到', 'You reached'],
  'lv.cheer_sub': ['成长值 {n} · 下一级 Lv{lv} 要 {min}', 'Growth {n} · Lv{lv} takes {min}'],
  'lv.cheer_top': ['成长值 {n} · 已经是最高等级', 'Growth {n} · the top level'],
  'lv.cheer_perks': ['这一级的权益', 'What this level gives'],
  'lv.cheer_gift': ['升级券已放进“我的优惠”：{coupon}', 'Your upgrade coupon is in My offers: {coupon}'],
  'lv.cheer_see': ['看看我的等级', 'See my level'],
  'lv.cheer_ok': ['知道了', 'OK'],
  'lv.shown': ['别人能看到我的等级', 'Others can see my level'],
  'lv.shown_sub': ['评价、广场、活动名单、拼单、群里的资料卡，名字旁边显示等级徽章，商家在订单里也能看到。关掉以后都不显示，你自己照样能看到，权益照常。',
    'A level badge shows next to your name in reviews, the plaza, meetup lists, group orders and group cards, and stores see it on your orders. Turned off, it shows nowhere; you still see it and keep your perks.'],
  'lv.load_failed': ['没读到，请重试', 'Could not load. Please try again'],
  'lv.off': ['等级还没有开放', 'Levels are not open yet'],
})
