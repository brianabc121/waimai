// The few words of a group order (docs/USER_GROUP_DESIGN.md §11.2) on pages
// that are not the group's own: the store's page while goods are added to
// one, the checkout its starter orders it on, the order lists and the
// store's order page. Apart from the rest (groupOrders.ts) so that those
// pages do not fetch it.
import { extend } from './i18n'

// who added a line, as the store reads it: A is the one who ordered
export const whoLetter = (who?: number) => who && who >= 1 && who <= 26 ? String.fromCharCode(64 + who) : who ? String(who) : ''

extend({
  'ug.go.title': ['拼单', 'Group order'],
  // the store's page, adding to one
  'ug.go.banner': ['正在给「{group}」的拼单加商品', 'Adding to the group order in "{group}"'],
  'ug.go.banner_closed': ['这张拼单已经不能加商品了', 'This group order no longer takes goods'],
  'ug.go.exit': ['返回拼单', 'Back to the group order'],
  'ug.go.bar': ['加进拼单', 'Add to group order'],
  'ug.go.bar_none': ['不加了，清空我的', 'Take mine out'],
  // the checkout of one
  'ug.go.co_from': ['「{group}」的拼单 · {n} 人', 'Group order in "{group}" · {n} people'],
  'ug.go.co_title': ['每人应给你多少', 'What each person owes you'],
  'ug.go.co_hint': ['你先付整单的钱。下单后每个人在拼单页看到自己那份，请他们自己转给你，平台不经手。',
    'You pay for the whole order. After ordering, everyone sees their part on the group order page and pays you directly; the platform does not handle that money.'],
  'ug.go.co_you': ['你自己那份', 'Your own part'],
  'ug.go.split': ['商品 {goods}，分摊 {share}', 'Goods {goods}, share {share}'],
  'ug.go.split_hint': ['店铺优惠按商品金额分给每个人；配送费、包装费先减平台券和抹零，剩下的按人头平分。',
    'Store offers are shared by the price of each person\'s goods; delivery and packaging fees, less platform coupons and rounding, are split evenly.'],
  'ug.go.back_to': ['回到拼单', 'Back to the group order'],
  // order lists and the store's order page
  'ug.go.tag': ['拼单 · {group}', 'Group order · {group}'],
  'ug.go.m_tag': ['拼单 {n} 人', 'Group order · {n}'],
  'ug.go.m_banner': ['拼单（{n} 人一起点的）。每行前面的字母是谁点的：A 是下单的顾客，B、C… 是一起点的人，方便分装。',
    'A group order ({n} people). The letter before each line says whose it is: A is the customer who ordered, B, C… ordered with them.'],
  'ug.go.e.GORDER_TAKING': ['拼单还在收商品，先回拼单页点“去结算”', 'The group order still takes goods; tap "Check out" on its page first'],
  'ug.go.e.GORDER_OVER': ['这张拼单已经结束了', 'This group order is over'],
  'ug.go.e.GORDER_STARTER': ['只有发起人能这么做', 'Only the starter can do this'],
  'ug.go.e.GORDER_CLOSED': ['拼单已经截止，不能再加了', 'The group order is closed; nothing more can be added'],
  'ug.go.e.GORDER_FULL': ['一张拼单最多 20 人', 'A group order takes 20 people at most'],
  'ug.go.e.GORDER_OPEN': ['群里有一张拼单还没结束，等它下单或取消后再发起', 'The group has a group order open; wait until it is ordered or cancelled'],
  // out of a group (docs/MERCHANT_GROUP_ORDER_DESIGN.md §10)
  'ug.go.co_alone': ['你发起的拼单 · {n} 人', 'Your group order · {n} people'],
  'ug.go.co_treat': ['你请客 · 每个人点了多少', 'Your treat · what each person ordered'],
  'ug.go.co_treat_hint': ['你请客，大家不用给你钱。下面是每个人那份算下来多少，只有你看得到。',
    'It is your treat: nobody owes you anything. Below is what each person\'s part comes to; only you see it.'],
  'ug.go.spent': ['点了 {amt}', 'Ordered {amt}'],
  'ug.go.start_here': ['和朋友拼单', 'Order with friends'],
  // the store's 拼单码 scanned (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ31)
  'ug.go.code_old': ['这个拼单码已经换了。想拼单的话，点店铺页上的“和朋友拼单”', 'This code was changed. To start a group order, tap "Order with friends" on the store page'],
  'ug.go.code_closed': ['店铺现在不接单，营业时再扫码发起拼单', 'The store is not taking orders now; scan again when it is open'],
  'ug.go.e.GORDER_CAP': ['发起人设的每人最多 {amt}', 'The starter set {amt} at most per person'],
  'ug.go.e.GORDER_MANY': ['你已经有 2 张拼单还没结算，先结算或取消一张', 'You have 2 group orders open; order or cancel one first'],
  'ug.go.see_mine': ['去看“{store}”的拼单', 'See the group order at {store}'],
  'ug.go.see_mine_one': ['去看那张拼单', 'See that group order'],
  'ug.go.e.GORDER_OUT': ['发起人把你移出了这张拼单', 'The starter took you out of this group order'],
  'ug.go.e.GORDER_LINK_OFF': ['发起人关掉了这个拼单链接', 'The starter turned this link off'],
  'ug.go.e.GORDER_SENT': ['这张拼单已经发到群里了', 'This group order is already in a group'],
  'ug.go.e.GORDER_NICK': ['拼单昵称要 2–12 个字', 'A name for the group order is 2–12 characters'],
})
