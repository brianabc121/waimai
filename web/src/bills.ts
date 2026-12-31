// Words of the bill pages (docs/COUPON_DESIGN.md §8, §9), shared by the
// store's bill page and the platform's.
import { extend, t } from './i18n'
import './coupons'

extend({
  'rc.c.to_credit': ['其中 {v} 存入顾客店铺余额，没有付出现金', '{v} of it went into store balances; no money left the store'],
  'bl.tab_orders': ['订单明细', 'Orders'], 'bl.tab_sum': ['汇总', 'Summary'],
  'bl.p.today': ['今天', 'Today'], 'bl.p.yesterday': ['昨天', 'Yesterday'], 'bl.p.week': ['近 7 天', 'Last 7 days'],
  'bl.p.month': ['本月', 'This month'], 'bl.p.last_month': ['上月', 'Last month'], 'bl.p.custom': ['自选', 'Custom'],
  'bl.export': ['导出 Excel', 'Export to Excel'],
  'bl.hint': ['外卖、自取和服务订单，按下单日期算（服务订单按预约那天）。只有已完成（送达、已取餐、服务已结账）的订单计入合计；取消的单列出来方便对账，金额按 0 算。', 'Delivery, pickup and service orders by the day they were placed (a service order: the day booked for). Only completed orders (delivered, picked up, service paid) count in the totals; cancelled ones are listed for reference at 0.'],
  'bl.f.coupon': ['用了券的单', 'With a coupon'], 'bl.f.none': ['没有优惠的单', 'No discount'],
  'bl.no': ['订单号 / 时间', 'Order / time'], 'bl.type': ['方式', 'Type'], 'bl.food': ['商品原价', 'Food'], 'bl.fee': ['配送费', 'Delivery'],
  'bl.promo': ['活动', 'Promotion'], 'bl.store_coupon': ['商家券', 'Store coupons'], 'bl.fee_coupon': ['配送费券', 'Delivery coupon'],
  'bl.platform': ['平台券', 'Platform coupon'], 'bl.dp': ['外卖平台优惠', "Delivery app's discount"], 'bl.paid': ['顾客实付', 'Customer paid'], 'bl.takings': ['商家应收', 'Store takings'],
  'bl.sum': ['合计（已完成 {n} 单）', 'Total ({n} completed)'],
  'bl.st.completed': ['已完成', 'Completed'], 'bl.st.cancelled': ['已取消', 'Cancelled'], 'bl.st.failed': ['配送异常', 'Not delivered'], 'bl.st.open': ['进行中', 'In progress'],
  'bl.delivery': ['外卖', 'Delivery'], 'bl.pickup': ['自取', 'Pickup'], 'bl.visit': ['到店服务', 'In-store service'], 'bl.home': ['上门服务', 'Home service'],
  'bl.ok.goods': ['商品订单 {n} 单 {v}', 'Goods {n}, {v}'], 'bl.ok.service': ['服务订单 {n} 单 {v}', 'Services {n}, {v}'], 'bl.ok.parcel': ['集运单 {n} 单 {v}', 'Parcels {n}, {v}'],
  'bl.none': ['这段时间没有订单。', 'No orders in this period.'], 'bl.cut': ['只显示最近 {n} 单，全部请导出 Excel。', 'Showing the latest {n}; export to see all.'],
  'bl.src.repurchase': ['复购礼券', 'Welcome-back'], 'bl.src.claim': ['店铺领券', 'Claimed'], 'bl.src.new_customer': ['平台新人券', 'Platform new-customer'],
  'bl.src.manual': ['平台发放', 'Given by the platform'], 'bl.src.follow': ['关注礼', 'Follower gift'],
  // every source a coupon on a bill may be of has a name: these four read as the bare key
  'bl.src.group': ['粉丝群券', 'Fan group coupon'], 'bl.src.topup': ['充值赠送', 'Top-up gift'], 'bl.src.level_up': ['等级升级券', 'Level-up coupon'],
  'bl.src.level_month': ['等级每月券', 'Monthly level coupon'], 'bl.coupon_no': ['券号 {id}', 'Coupon #{id}'],
  'bl.c.orders': ['完成订单', 'Completed orders'], 'bl.c.food': ['商品原价合计', 'Food at full price'], 'bl.c.discount': ['优惠合计', 'Discounts'],
  'bl.c.discount_sub': ['商家 {m} · 平台 {p}', 'Store {m} · platform {p}'], 'bl.c.paid': ['顾客实付合计', 'Customers paid'],
  'bl.c.due': ['平台应补', 'Platform owes'], 'bl.c.takings': ['商家实际收入', 'Store takings'], 'bl.c.refunded': ['已退款', 'Refunded'], 'bl.c.paid_credit': ['店铺余额支付', 'Paid from store balances'], 'bl.c.paid_credit_sub': ['顾客用店铺余额付的部分，钱在退款时已经留在店里', 'Paid from balances: the money stayed in the store when it was refunded'], 'bl.c.refunded_sub': ['这些订单之后按商品退给顾客的钱，未从上面扣除', 'Given back by item on these orders later; not taken off above'], 'bl.c.cancelled': ['另有 {n} 单取消', '{n} more cancelled'],
  'bl.kinds': ['各种优惠', 'Discounts by kind'], 'bl.k.kind': ['种类', 'Kind'], 'bl.k.who': ['谁承担', 'Paid by'], 'bl.k.orders': ['用了多少单', 'Orders'],
  'bl.k.amount': ['合计减了', 'Total off'], 'bl.k.avg': ['平均每单', 'Per order'], 'bl.k.total': ['合计', 'Total'],
  'bl.who.store': ['商家', 'Store'], 'bl.who.platform': ['平台', 'Platform'],
  'bl.rep': ['复购礼券效果', 'Welcome-back coupon'], 'bl.rep_line': ['这段时间送出 {issued} 张，已用 {used} 张（{rate}%），用券订单商品 {sales}', '{issued} given in this period, {used} used ({rate}%), food sold with them {sales}'],
  'bl.settle': ['平台券补贴结算', 'Platform coupon statements'],
  'bl.settle_hint': ['每月 1 号把上个月已完成订单的平台券补贴汇总成一张结算单，用来对账；这些钱在订单完成时已经进了商家余额。',
    'On the 1st, last month\'s completed orders are summed up in a statement for you to check against. Their amounts went into your balance as each order was completed.'],
  'bl.settle_none': ['还没有结算单。', 'No statements yet.'], 'bl.month': ['月份', 'Month'], 'bl.amount': ['金额', 'Amount'],
  'bl.settle_part': ['只算这些品牌的订单；商家余额按整个商户算', 'These brands\' orders only; the balance is the whole merchant\'s'],
  // the merchant's balance: what the platform owes it for its coupons, kept
  // apart from the platform service fees (docs/PLATFORM_FEE_DESIGN.md §13.6)
  'mbal.title': ['商家余额', 'Merchant balance'],
  'mbal.hint': ['平台欠你的平台券补贴，订单一完成就进余额。它和平台服务费是两本独立的账，不会自动抵扣服务费；要提现打款，或转去充服务费，请联系平台。',
    'What the platform owes you for its coupons, added as each order is completed. It is kept apart from the platform service fees and is never set against them by itself: ask the platform to transfer it to you, or to move some of it to your fees.'],
  'mbal.balance': ['余额', 'Balance'],
  'mbal.sums': ['平台券补贴入账 {c} · 已打款 {p} · 转去充服务费 {f}', 'Coupon discounts in {c} · transferred {p} · moved to fees {f}'],
  'mbal.back': ['退款收回 {b}：订单完成后又退款，平台券不再补的部分', 'Refunds took back {b}: what the platform\'s coupons no longer pay for after orders were refunded'],
  'mbal.neg': ['余额不够收回，还差 {v}：以后进来的平台券补贴先补上这部分。', 'The balance did not hold what refunds took back: {v} short. What the platform\'s coupons bring in next fills this first.'],
  'mbal.k.payout': ['提现打款', 'Transferred to you'], 'mbal.k.fee': ['提现充平台服务费', 'Moved to platform fees'], 'mbal.k.tg': ['提现充推广金', 'Moved to ads credit'],
  'mbal.to_tg': ['转去充推广金 {v}', 'Moved to ads credit: {v}'],
  'mbal.ref': ['{d} 转账 · {ref}', 'Transferred {d} · {ref}'], 'mbal.note': ['备注：{v}', 'Note: {v}'],
  'mbal.revoked': ['已撤销', 'Taken back'], 'mbal.revoked_why': ['撤销原因：{v}', 'Why it was taken back: {v}'],
  'mbal.carried': ['之前的结算', 'Settled earlier'],
  'bl.ask': ['有疑问', 'Question'], 'bl.view_orders': ['看订单', 'Orders'], 'bl.days': ['每天', 'By day'], 'bl.day': ['日期', 'Day'],
  // the platform's page
  'abl.stores': ['各店账单', 'Stores'], 'abl.store': ['店铺', 'Store'],
  'abl.mdisc': ['商家承担优惠', 'Store discounts'], 'abl.pdisc': ['平台承担优惠', 'Platform discounts'],
  'abl.open_store': ['看账单', 'Bill'], 'abl.paid_on': ['付款日期', 'Date paid'],
  'abl.ref': ['转账单号', 'Transfer reference'], 'abl.none': ['这段时间没有完成的订单。', 'No completed orders in this period.'],
})

export const sourceName = (s: string) => s ? t('bl.src.' + s) : ''
