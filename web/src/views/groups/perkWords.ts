// The words of the store's side of group perks (docs/CUSTOMER_GROUP_DESIGN.md
// §9.3, §9.5, §9.6, §10, §11.1, mockups 08 and 09): the perks page, the
// calendar and the numbers. Prefix grpd.pk.
import { couponTitle } from '../../coupons'
import { extend, money, t } from '../../i18n'
import { whenShort, type OfferRoom, type PerkCheck, type PerkView } from '../../groups'
import { runTitle } from '../../runs'

// perkLine names a perk in one line: "群专享 满₱250减₱30", "抢券 ₱50 · 30 张", "投票：下周新品选哪个"
export function perkLine(p: PerkView): string {
  if (p.kind === 'poll') return t('grpd.pk.line_poll', { q: p.question ?? '' })
  if (p.kind === 'run') return t('grpd.run.line', { q: p.run ? runTitle(p.run, p.run.timezone) : p.question ?? '' })
  const what = p.name || couponTitle({ kind: p.coupon_kind ?? 'store_free', value: p.value ?? 0, threshold: p.threshold ?? 0 }, p.currency ?? '')
  return t(p.kind === 'rush' ? 'grpd.pk.line_rush' : 'grpd.pk.line_coupon', { what, n: p.total ?? '∞' })
}

// perkState: how a perk stands; a group order's end in the words of its own page
export const perkState = (p: PerkView) => p.kind === 'run' && p.run && p.state === 'ended' ? t('grpd.run.st.' + (p.run.status === 'open' ? 'closed' : p.run.status))
  : t(p.kind === 'run' && p.state === 'gone' ? 'rn.full' : 'grpd.pk.st.' + p.state)
// perkClaims: how many took it
export const perkClaims = (p: PerkView) => p.kind === 'poll' ? t('grp.pk.voters', { n: p.voters ?? 0 })
  : p.kind === 'run' ? t('grpd.run.orders', { n: p.run?.orders ?? 0 }) + (p.run?.max_orders ? ' / ' + p.run.max_orders : '')
  : (p.claims ?? 0) + (p.total ? ' / ' + p.total : '')

// whyLine says why a group can take no offer now, or why a schedule did not send
export function whyNot(why: string, until?: string, day = 0): string {
  const k = 'grpd.pk.why.' + why, s = t(k, { t: until ? whenShort(until) : '', n: day })
  return s === k ? t('grpd.pk.why.error') : s
}

// offerLine is what stands over the desk's box: "今天还能发 2 条优惠"
export function offerLine(r: OfferRoom): string {
  if (r.why) return whyNot(r.why, r.until, r.day)
  return t('grpd.pk.left_today', { n: r.left, day: r.day })
}

// polls: the platform's limit of polls at once, the number a poll refused names (review 5b80f72 F10b-17)
export const checkLine = (c: PerkCheck, polls = 3) => c.ok ? t('grpd.pk.check_ok', { name: c.name, n: c.left })
  : `${c.name}：${whyNot(c.why ?? '', c.until, c.why === 'polls' ? polls : 0)}`

export const spentLine = (n: number, cur: string) => money(n, cur)

extend({
  'grpd.pk.menu': ['福利', 'Perks'],
  'grpd.pk.schedule': ['定时', 'Schedule'],
  'grpd.pk.t_gift': ['进群礼', 'Joining gift'],
  'grpd.pk.t_coupon': ['群专享券', 'Group coupon'],
  'grpd.pk.t_rush': ['限时抢券', 'Flash coupon'],
  'grpd.pk.t_poll': ['投票', 'Poll'],
  'grpd.pk.t_run': ['拼单', 'Group order'],
  // a 商家拼单 sent to the groups (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ10, SJ13)
  'grpd.run.line': ['拼单：{q}', 'Group order: {q}'],
  'grpd.run.pick': ['发哪个拼单', 'Which group order'],
  'grpd.run.pick_h': ['先选一个进行中的拼单', 'Pick an open group order first'],
  'grpd.run.none': ['这个品牌没有进行中的拼单，先发起一个', 'This brand has no open group order. Start one first'],
  'grpd.run.new': ['发起拼单', 'Start a group order'],
  'grpd.run.orders': ['{n} 单', '{n} orders'],
  'grpd.run.tip': ['群里的人点卡片进拼单页，各点各的、各付各的。拼单卡算今天的一条优惠，夜里不发，不能定时发；截单、取消、推迟送达在拼单页做，群里的卡跟着变。', 'Members tap the card to open its page and each orders and pays on their own. The card counts as one of the day\'s offers, is not sent at night and cannot be scheduled; close, call off or postpone it on its page, and the card follows.'],
  'grpd.run.st.closed': ['已截单', 'Closed'],
  'grpd.run.st.failed': ['没成团', 'Not enough'],
  'grpd.run.st.cancelled': ['已取消', 'Called off'],
  'grpd.run.st.done': ['已送完', 'Done'],
  'grpd.pk.send': ['发福利', 'Send a perk'],
  'grpd.pk.plan': ['福利日历和数据', 'Calendar and numbers'],
  'grpd.pk.none': ['还没有发过福利', 'No perks yet'],
  'grpd.pk.line_coupon': ['群专享 {what}', 'Group coupon {what}'],
  'grpd.pk.line_rush': ['抢券 {what} · {n} 张', 'Flash {what} · {n}'],
  'grpd.pk.line_poll': ['投票：{q}', 'Poll: {q}'],
  'grpd.pk.st.ok': ['进行中', 'Running'],
  'grpd.pk.st.early': ['未开抢', 'Not open yet'],
  'grpd.pk.st.gone': ['已抢光', 'All gone'],
  'grpd.pk.st.ended': ['已结束', 'Ended'],
  'grpd.pk.gone_in': ['{s} 秒抢光', 'gone in {s}s'],
  'grpd.pk.end_confirm': ['结束后顾客就领不了了，已经领的照样能用。确定结束？', 'Customers can no longer claim it; coupons already claimed still work. End it?'],
  'grpd.pk.ended': ['已结束', 'Ended'],
  'grpd.pk.result_sent': ['投票结果已发到群里', 'The results were posted in the group'],
  'grpd.pk.left_today': ['今天还能发 {n} 条优惠（每天 {day} 条）', '{n} of {day} offers left today'],
  'grpd.pk.why.paused': ['平台暂停了这个群发优惠，到 {t}', 'The platform paused offers here until {t}'],
  'grpd.pk.why.auto_paused': ['退群和举报的人多，这个群的优惠自动暂停到 {t}', 'Many left or reported; offers here stop until {t}'],
  'grpd.pk.why.quiet': ['夜间不发优惠，{t} 后可以发', 'No offers at night; you can send after {t}'],
  'grpd.pk.why.day_limit': ['今天的 {n} 条优惠已发完，{t} 后可以发', "Today's {n} offers are used; you can send after {t}"],
  'grpd.pk.why.polls': ['进行中的投票已经有 {n} 个了', 'This group already has as many polls running as it may'],
  'grpd.pk.why.dissolved': ['群已解散', 'The group was closed'],
  'grpd.pk.why.meetup': ['活动群里不发群专享券和抢券', 'No group coupons in an event group'],
  'grpd.pk.why.closed': ['当地粉丝群已关闭', 'Groups are closed here'],
  'grpd.pk.why.closed_country': ['当地粉丝群已关闭', 'Groups are closed here'],
  'grpd.pk.why.late': ['到点时系统没在运行，过了 30 分钟就不补发', 'The system was down at the time; not sent late'],
  'grpd.pk.why.sender_gone': ['设这条的店员已经没有权限', 'Whoever set it may no longer send'],
  'grpd.pk.why.card_gone': ['卡片里的券或商品已经没了', 'The coupon or product on the card is gone'],
  'grpd.pk.why.error': ['没发出去', 'Not sent'],
  'grpd.pk.check_ok': ['{name}：可以发（今天还能发 {n} 条）', '{name}: can take it ({n} left today)'],
  // the perks page (mockup 08)
  'grpd.pk.title': ['发福利', 'Send a perk'],
  'grpd.pk.hint': ['群里的券就是店铺券，只是只能在群里领；结算、叠加、门槛都和店铺券一样。', 'Group coupons are store coupons claimed only in the group; checkout, stacking and minimums work the same.'],
  'grpd.pk.kind': ['券种', 'Kind'],
  'grpd.pk.value': ['面额', 'Amount off'],
  'grpd.pk.threshold': ['门槛（满多少可用）', 'Minimum spend'],
  'grpd.pk.threshold_h': ['按商品原价算，和店铺券一样', 'Counted on the items, as for store coupons'],
  'grpd.pk.total': ['总张数', 'Number of coupons'],
  'grpd.pk.total_h': ['不填就不限', 'Blank: no limit'],
  'grpd.pk.total_rush': ['抢券必须填；每人限 1 张', 'Required for a flash coupon; one each'],
  'grpd.pk.per': ['每人限领', 'Each customer may claim'],
  'grpd.pk.days': ['领取后有效天数', 'Days valid after claiming'],
  'grpd.pk.name': ['券名（选填）', 'Name (optional)'],
  'grpd.pk.starts_in': ['多久后开抢', 'Opens in'],
  'grpd.pk.starts_h': ['最多提前 24 小时发预告；点了“提醒我”的顾客开抢前 1 分钟收到提醒', 'Announce up to 24 hours ahead; those who tapped “Remind me” hear a minute before'],
  'grpd.pk.opens_at': ['{t} 开抢（店铺时间）', 'Opens {t} (store time)'],
  'grpd.pk.mins': ['{n} 分钟', '{n} min'],
  'grpd.pk.hours': ['{n} 小时', '{n} h'],
  'grpd.pk.note': ['一句话（发在卡片上面，选填）', 'A line above the card (optional)'],
  'grpd.pk.to': ['发到', 'Send to'],
  'grpd.pk.question': ['问题', 'Question'],
  'grpd.pk.options': ['选项（2–6 个）', 'Answers (2 to 6)'],
  'grpd.pk.option_ph': ['选项 {n}', 'Answer {n}'],
  'grpd.pk.add_option': ['＋ 加一个选项', '＋ Add an answer'],
  'grpd.pk.pick_item': ['选商品', 'Pick a product'],
  'grpd.pk.multi_ok': ['可以多选', 'Several answers allowed'],
  'grpd.pk.poll_hours': ['多久截止', 'Closes after'],
  'grpd.pk.poll_rules': ['投票不算优惠消息；匿名，谁投了什么店员也看不到；同一个群同时最多 {n} 个投票。', 'Polls are not offers; votes are anonymous, staff included; a group runs at most {n} at once.'],
  'grpd.pk.law': ['各国对促销的规定不同（例如菲律宾的折扣、赠品要先向 DTI 申请促销许可），请按当地规定办理。平台不提供抽奖、现金红包。', 'Promotion rules differ by country (in the Philippines, for example, some need a DTI permit). Follow the local rules. The platform offers no draws or cash.'],
  'grpd.pk.check': ['检查一下', 'Check'],
  'grpd.pk.go': ['现在发出', 'Send now'],
  'grpd.pk.go_later': ['定时发送', 'Schedule'],
  'grpd.pk.sent': ['已发到 {n} 个群', 'Sent to {n} groups'],
  'grpd.pk.blocked': ['有的群现在不能发，都能发才会发出：', 'Some groups cannot take it now; it goes only when all can:'],
  'grpd.pk.checked': ['检查过了，都可以发', 'Checked: all can take it'],
  'grpd.pk.preview': ['顾客看到的样子', 'What customers see'],
  'grpd.pk.running': ['进行中的福利', 'Perks'],
  'grpd.pk.c_perk': ['福利', 'Perk'],
  'grpd.pk.c_groups': ['群', 'Groups'],
  'grpd.pk.c_claims': ['领取 / 参与', 'Claimed / took part'],
  'grpd.pk.c_used': ['已用', 'Used'],
  'grpd.pk.c_state': ['状态', 'State'],
  'grpd.pk.all_groups': ['所有群', 'All groups'],
  'grpd.pk.offer_room': ['今天还能发 {n} 条', '{n} left today'],
  'grpd.pk.no_groups': ['还没有群，先去建一个', 'No groups yet. Create one first'],
  'grpd.pk.no_offer_now': ['暂停发优惠', 'Offers paused'],
  // the joining gift (§10.1)
  'grpd.pk.gift_on': ['送进群礼', 'Give a joining gift'],
  'grpd.pk.gift_h': ['顾客第一次进这个品牌的任何一个群时自动发，每人一辈子一次；换群、退了再进都不再送。只能用在外卖和自取。', 'Given when a customer first joins any group of the brand, once in a lifetime; moving or coming back gives nothing more. Delivery and pickup only.'],
  'grpd.pk.gift_budget': ['最多送几张（选填）', 'At most this many (optional)'],
  'grpd.pk.gift_saved': ['进群礼已保存', 'Joining gift saved'],
  'grpd.pk.gift_stats': ['已送 {g} 张 · 已用 {u} 张 · 用券减了 {m}', '{g} given · {u} used · {m} taken off'],
  'grpd.pk.save': ['保存', 'Save'],
  // the calendar (§9.5, mockup 09)
  'grpd.pl.title': ['福利日历和数据', 'Calendar and numbers'],
  'grpd.pl.hint': ['定时发送可以每周重复。优惠消息每个群每天最多 {n} 条，晚上 {from} 点到早上 {to} 点不能发。', 'Scheduled sends can repeat weekly. A group gets at most {n} offers a day, none from {from}:00 to {to}:00.'],
  'grpd.pl.hint_all': ['定时发送可以每周重复。优惠消息每个群每天最多 {n} 条。', 'Scheduled sends can repeat weekly. A group gets at most {n} offers a day.'],
  'grpd.pl.new': ['＋ 定时发送', '＋ Schedule'],
  'grpd.pl.template': ['套用模板', 'Use a template'],
  'grpd.pl.tpl.lunch': ['餐馆午市晚市', 'Lunch and dinner'],
  'grpd.pl.tpl.tea': ['奶茶下午茶', 'Afternoon tea'],
  'grpd.pl.tpl.weekend': ['周末家庭套餐', 'Weekend family meals'],
  'grpd.pl.tpl_hint': ['模板只是先填好表单，看过再保存', 'A template only fills the form; check it, then save'],
  'grpd.pl.tpl.lunch_1': ['午市开始啦，今天想吃什么？', 'Lunch is on. What are you having today?'],
  'grpd.pl.tpl.lunch_2': ['晚市新品上架，来看看', 'New for dinner tonight'],
  'grpd.pl.tpl.tea_1': ['下午茶时间到，来一杯？', 'Tea time. Fancy a cup?'],
  'grpd.pl.tpl.weekend_1': ['周末家庭套餐，一家人一起吃', 'Weekend family meals for everyone'],
  'grpd.pl.night': ['不发优惠', 'No offers'],
  'grpd.pl.legend_offer': ['优惠 算每天 {n} 条', 'Offer: counts toward {n} a day'],
  'grpd.pl.legend_poll': ['投票 不算', 'Poll: does not count'],
  'grpd.pl.legend_text': ['普通消息 不算', 'Message: does not count'],
  'grpd.pl.legend_skip': ['没发 发之前再检查一次：券领完了、那天不营业就跳过', 'Not sent: checked again before it goes; skipped when the coupon is gone or the store is closed that day'],
  'grpd.pl.what': ['发什么', 'What'],
  'grpd.pl.w.text': ['一段话', 'A message'],
  'grpd.pl.w.coupon': ['群专享券', 'Group coupon'],
  'grpd.pl.w.rush': ['限时抢券', 'Flash coupon'],
  'grpd.pl.w.poll': ['投票', 'Poll'],
  'grpd.pl.w.run': ['拼单', 'Group order'],
  'grpd.pl.body': ['内容', 'Text'],
  'grpd.pl.at': ['时间（店铺时间）', 'Time (store time)'],
  'grpd.pl.once': ['只发一次', 'Once'],
  'grpd.pl.weekly': ['每周重复', 'Every week'],
  'grpd.pl.day': ['哪天', 'Day'],
  'grpd.pl.days': ['周几', 'Days'],
  'grpd.pl.wd': ['一,二,三,四,五,六,日', 'Mon,Tue,Wed,Thu,Fri,Sat,Sun'],
  'grpd.pl.save': ['保存', 'Save'],
  'grpd.pl.saved': ['已保存，到点自动发', 'Saved. It goes out on time'],
  'grpd.pl.cancel': ['取消这条', 'Cancel it'],
  'grpd.pl.cancel_confirm': ['取消后不再发。确定？', 'It will no longer be sent. Cancel it?'],
  'grpd.pl.cancelled': ['已取消', 'Cancelled'],
  'grpd.pl.edit': ['修改', 'Edit'],
  'grpd.pl.next': ['下次 {t}', 'Next {t}'],
  'grpd.pl.last': ['上次 {t}：{r}', 'Last {t}: {r}'],
  'grpd.pl.r.sent': ['已发', 'sent'],
  'grpd.pl.r.partly': ['部分群没发', 'not sent to some groups'],
  'grpd.pl.r.skipped': ['没发', 'not sent'],
  'grpd.pl.by': ['{who} 设的', 'set by {who}'],
  'grpd.pl.none': ['还没有定时发送', 'Nothing scheduled'],
  'grpd.pl.list': ['定时发送', 'Scheduled'],
  'grpd.pl.st.active': ['等待发送', 'Waiting'],
  'grpd.pl.st.done': ['已完成', 'Done'],
  'grpd.pl.st.cancelled': ['已取消', 'Cancelled'],
  'grpd.pl.e.SCHEDULE_QUIET': ['晚上 {from} 点到早上 {to} 点不能发优惠，换个时间', 'No offers from {from}:00 to {to}:00. Pick another time'],
  'grpd.pl.e.SCHEDULE_TOO_MANY': ['那天这个群已经排了 {n} 条优惠，超过每天的上限', 'That day the group already has {n} offers set, the most it may get'],
  'grpd.pl.image_note': ['图片不能定时发；要发图片请在群里直接发', 'Pictures cannot be scheduled; send them in the group'],
  // the numbers (§9.6)
  'grpd.st.title': ['数据', 'Numbers'],
  'grpd.st.range': ['最近 {n} 天', 'Last {n} days'],
  'grpd.st.members': ['群人数', 'Members'],
  'grpd.st.members_d': ['（+{j} / −{l}）', '(+{j} / −{l})'],
  'grpd.st.leave_rate': ['退群率', 'Leave rate'],
  'grpd.st.speakers': ['说过话的顾客', 'Customers who spoke'],
  'grpd.st.member_orders': ['群成员下的单', 'Orders by members'],
  'grpd.st.group_orders': ['点群里卡片后 24 小时内的单', 'Orders within 24h of opening a card'],
  'grpd.st.again': ['复购率：群成员和其他顾客', 'Ordering again: members and the others'],
  'grpd.st.again_members': ['群成员', 'Members'],
  'grpd.st.again_others': ['其他顾客', 'Other customers'],
  'grpd.st.again_n': ['{n} 人里 {a} 人 30 天内又下单', '{a} of {n} ordered again within 30 days'],
  'grpd.st.again_h': ['这段时间在本品牌下过单的顾客，第一单之后 30 天内又下单的比例；下第一单时在群里的算群成员', 'Of the customers who ordered at the brand in these days, how many ordered again within 30 days of their first order; one in the groups at that first order is a member'],
  'grpd.st.coupons_used': ['群券用了（共 {n} 张）', 'Group coupons used ({n} given)'],
  'grpd.st.joins_leaves': ['每天进群和退群', 'Joins and leaves a day'],
  'grpd.st.joins': ['进群', 'Joined'],
  'grpd.st.leaves': ['退群', 'Left'],
  'grpd.st.coupons': ['券', 'Coupons'],
  'grpd.st.k.gift': ['进群礼', 'Joining gift'],
  'grpd.st.k.coupons': ['群专享券', 'Group coupons'],
  'grpd.st.k.rush': ['限时抢券', 'Flash coupons'],
  'grpd.st.c_given': ['领取', 'Claimed'],
  'grpd.st.c_used': ['已用', 'Used'],
  'grpd.st.c_off': ['减了', 'Taken off'],
  'grpd.st.c_sales': ['用券订单金额', 'Orders with them'],
  'grpd.st.offers': ['优惠消息', 'Offers sent'],
  'grpd.st.taps': ['{n} 人点开', '{n} opened'],
  'grpd.st.note': ['订单金额只是把订单上的金额加起来，不进对账和账单。“点卡片后 24 小时内的单”不一定是因为这张卡片。', 'Order amounts only add up what the orders say; they are not in reconciliation or bills. An order after a card is not always because of it.'],
  'grpd.st.all': ['全部群合计', 'All groups'],
})
