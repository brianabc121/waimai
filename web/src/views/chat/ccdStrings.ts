// Texts of a customer's card in the store's back office and the drawer of
// their posts (docs/PROFILE_MOMENTS_DESIGN.md §8). The customer's page's
// own (pf.*) are reused where they say the same.
import { extend } from '../../i18n'
import '../profile/pfStrings'

extend({
  // an account of the platform writing to the store (docs/OPS_API_DESIGN.md YY51)
  'ccd.ops': ['平台运营号', 'Platform account'],
  'ccd.ops_line': ['这是河马平台的运营账号，不是普通顾客。它的消息不算进回复时间，消息助手也不接待。', 'This is an account run by the Hippo platform, not a regular customer. Its messages do not count in your reply time and the message assistant does not answer them.'],
  'ccd.label': ['顾客资料', 'Customer'],
  'ccd.tail': ['尾号 {n}', 'ends {n}'],
  'ccd.nick': ['社区昵称 {name}', 'Community name {name}'],
  'ccd.orders': ['本店 {n} 单', '{n} orders here'],
  'ccd.going': ['进行中 {n}', '{n} under way'],
  'ccd.first': ['第一次 {d}', 'First {d}'],
  'ccd.last': ['最近 {d}', 'Latest {d}'],
  'ccd.no_orders': ['还没在本店下过单', 'No orders here yet'],
  'ccd.brand_orders': ['本品牌 {n} 单', '{n} orders of this brand'],
  'ccd.posts': ['TA 的动态', 'Their posts'],
  'ccd.shown': ['晒过本店 {n} 次', 'Showed this store {n}×'],
  'ccd.reviews': ['评价 {n} 条', '{n} reviews'],
  'ccd.comments': ['在本店动态下评论 {n} 条', '{n} comments on your posts'],
  'ccd.see_all': ['看全部动态', 'See all posts'],
  'ccd.member': ['成员详情', 'Member details'],
  'ccd.why_off': ['这位顾客没有把动态开放给店铺', 'This customer keeps their posts from stores'],
  'ccd.why_none': ['这位顾客还没有社区资料', 'This customer has no community profile yet'],
  'ccd.why_limit': ['今天已经看了 500 位顾客的动态，明天再看', 'You have opened 500 customers’ posts today; try again tomorrow'],
  'ccd.hidden': ['TA 没有公开主页', 'They keep their page to themselves'],
  'ccd.note': ['只读；顾客不会知道你看过。看不到 TA 吃过的别的店、二手和求职', 'Read only; the customer is not told. Other stores they ate at, their listings and job card are never shown'],
  'ccd.tab_all': ['全部 {n}', 'All {n}'],
  'ccd.tab_ours': ['和本店有关 {n}', 'About this store {n}'],
  'ccd.sec_shown': ['晒过本店', 'Showed this store'],
  'ccd.sec_comments': ['评论了你的动态', 'Commented on your posts'],
  'ccd.on_post': ['《{post}》', '“{post}”'],
  'ccd.sec_reviews': ['本店评价', 'Reviews of this store'],
  'ccd.order_no': ['订单 {no}', 'Order {no}'],
  'ccd.none_ours': ['还没有和本店有关的内容', 'Nothing about this store yet'],
  'ccd.more': ['更多', 'More'],
  'ccd.open_new': ['在新标签页打开', 'Opens in a new tab'],
  // the platform's "社区总览": stores opening customers' posts (§8.4)
  'ccd.adm.title': ['店铺查看顾客动态（近 7 天）', 'Stores opening customers’ posts (last 7 days)'],
  'ccd.adm.hint': ['每家店每天最多看 500 位顾客，同一位顾客一天只算一次；“被挡”是到了上限还在点。经常接近上限的店要留意是不是在挨个翻顾客。',
    'Each store can open up to 500 customers a day, each customer counted once a day; “turned away” is taps after the limit. Watch stores that keep coming close to it.'],
  'ccd.adm.store': ['店铺', 'Store'],
  'ccd.adm.day': ['日期', 'Day'],
  'ccd.adm.n': ['看了几位', 'Customers opened'],
  'ccd.adm.refused': ['被挡', 'Turned away'],
  'ccd.adm.none': ['近 7 天没有店铺看过顾客动态', 'No store opened a customer’s posts in the last 7 days'],
})
