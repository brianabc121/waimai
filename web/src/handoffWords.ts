// Texts of 出发前核对订单号 (docs/HANDOFF_CHECK_DESIGN.md): the rider's
// phone, the ticket and the dispatch desk's switch. The digits themselves
// and #23 are never translated. What waits for the digits is "等待验证":
// the order is its rider's already, the digits open the customer's details
// and are the departure (docs/RIDER_VERIFY_DESIGN.md).
import { extend } from './i18n'

extend({
  // the rider's list: one box for every bag at the counter (§5.2)
  'hc.counter': ['验证小票，验证一袋带走一袋', 'Check the tickets: each bag you check leaves with you'],
  'hc.left': ['还有 {n} 单等你验证', '{n} more to check'],
  'hc.type': ['输入袋子上小票的订单编号后 3 位', "Type the last 3 digits of the order number on the bag's ticket"],
  'hc.type_one': ['输入 {seq} 小票上的订单编号后 3 位', 'Type the last 3 digits of the order number on the ticket of {seq}'],
  'hc.where': ['小票上框起来的大字 3 位', 'The 3 big digits in the box on the ticket'],
  'hc.todo': ['待验证', 'To check'],
  'hc.opens': ['输对就算出发，并打开顾客信息', "The right digits start the delivery and open the customer's details"],
  'hc.mine_ok': ['{seq} 验证通过，已出发', '{seq} checked: on its way'],
  'hc.mine_bags': ['别忘了一共 {n} 袋', "Don't forget: {n} bag(s) in all"],
  'hc.left_at': ['验证通过，{time} 出发 · 一共 {n} 袋', 'Checked, left at {time} · {n} bag(s) in all'],
  // the customer's details, locked until then (docs/RIDER_VERIFY_DESIGN.md §3)
  'hc.lock': ['验证后显示顾客、电话和详细地址', "The customer, phone and full address show after the check"],
  'hc.lock_t': ['顾客和地址', 'Customer and address'],
  'hc.lock_tag': ['验证后显示', 'After the check'],
  'hc.lock_off': ['没信号：顾客和地址等有信号后显示', "No signal: the customer's details show once back online"],
  'hc.about': ['大约 {n} 公里', 'about {n} km'],
  'hc.by': ['{time} 前送到', 'by {time}'],
  'hc.not_printed': ['这单还没打小票，请店员打印', 'No ticket printed for this order yet: ask the staff to print it'],
  // what the digits were (§5.4)
  'hc.mine_other': ['这是你的另一单 {other} 的小票，{other} 已经算出发。{seq} 还没验证，请找 {seq} 的袋子',
    'That is the ticket of your other order {other}, which is now on its way. {seq} is not checked yet: find the bag of {seq}'],
  'hc.choose': ['{list} 的号一样，你手里是哪一袋？看袋子上的大字', '{list} end in the same digits. Which bag do you hold? Look at the big number on the bag'],
  'hc.choose_btn': ['是 {seq}', 'It is {seq}'],
  'hc.bad.rider': ['你手里的是 {seq}，派给了 {name}，不是你的单，请放回柜台', "You hold {seq}, which is {name}'s, not yours: put it back on the counter"],
  'hc.bad.none': ['你手里的是 {seq}，还没派骑手，请放回柜台或问店员', 'You hold {seq}, which has no rider yet: put it back on the counter or ask the staff'],
  'hc.bad.gone': ['号码不对：这是已经出发或结束的 {seq}。再看一下小票上大字的 3 位', 'Wrong number: that is {seq}, which already left or ended. Look again at the 3 big digits on the ticket'],
  'hc.bad.plain': ['号码不对，再看一下小票上大字的 3 位', 'Wrong number: look again at the 3 big digits on the ticket'],
  'hc.fails': ['已连续输错 {n} 次，连错 5 次要等 1 分钟', '{n} wrong in a row: 5 in a row means waiting a minute'],
  'hc.wait': ['请 {time} 后再试，已通知店员', 'Try again in {time}; the staff have been told'],
  'hc.required': ['先验证小票：输入订单编号后 3 位', 'Check the ticket first: type the last 3 digits of the order number'],
  'hc.nothing': ['没有等你取的单了', 'No order is waiting for you any more'],
  // without signal (§5.5)
  'hc.offline_ok': ['没信号：{seq} 先由手机验证通过，算已出发，有信号后再确认', 'No signal: {seq} was checked on the phone and counts as on its way, confirmed once back online'],
  'hc.offline_bad': ['号码不对（没信号，说不出是哪一单），再看一下小票上大字的 3 位', 'Wrong number (no signal, so no telling whose): look again at the 3 big digits on the ticket'],
  'hc.offline_wrong': ['刚才那一单 {no} 验证没通过，请回店', 'The ticket check of {no} did not pass: go back to the store'],
  // the ticket (§4.1)
  'hc.tk.type': ['骑手出发前输入这 3 位', 'Riders type these 3 digits before leaving'],
  // the switch on the dispatch desk (§7)
  'hc.set.btn': ['出发前核对订单号：{s}', 'Check the order no. before leaving: {s}'],
  'hc.set.on': ['开', 'On'],
  'hc.set.off': ['关', 'Off'],
  'hc.set.hint': ['骑手输对小票上订单编号的后 3 位才算出发，才看得到顾客、电话和详细地址。关了以后派单就算出发', "The right last 3 digits of the order number on the ticket start the delivery and open the customer's details to the rider. Off: an order leaves as soon as it is given to a rider"],
  // the order's change log (§8, 图 06)
  'oe.a.handoff.checked': ['核对小票通过', 'Ticket checked'],
  'oe.a.handoff.check_wrong': ['核对小票没通过，已拦下', 'Ticket check failed: stopped'],
  'hc.l.typed': ['输了 {d}', 'Typed {d}'],
  'hc.l.matched': ['拿的是这一单的袋子', "They held this order's bag"],
  'hc.l.nobody': ['这 3 位不是哪一单的', 'The digits are of no order'],
  'hc.l.tripped': ['连错 5 次，等 1 分钟', '5 wrong in a row: a minute to wait'],
  'hc.l.offline': ['没信号时手机先核对，有信号后确认', 'Checked on the phone without signal, confirmed once back online'],
  // the dispatch desk (§6.2, 图 05)
  'hc.dp.stuck': ['核对 5 次不对', '5 wrong tries'],
  'hc.dp.no_ticket': ['没打小票', 'No ticket printed'],
  'hc.dp.stopped': ['今天拦下拿错 {n} 次', 'Wrong bags stopped today: {n}'],
  'hc.dp.took': ['{time} {who} 拿了这袋，已拦下', '{time} {who} held this bag: stopped'],
  'hc.dp.alert': ['{seq}：{who} 拿了这袋，核对没过，请到柜台看一下', '{seq}: {who} held this bag and did not pass the check. Have a look at the counter'],
  'hc.dp.list_t': ['今天拦下的拿错', 'Wrong bags stopped today'],
  'hc.dp.li': ['{time} {who} 拿了 {bag} 的袋子', '{time} {who} held the bag of {bag}'],
  'hc.dp.li_for': ['，要交的是 {seq}', ', meant for {seq}'],
  'hc.dp.li_typed': ['输了 {d}', 'typed {d}'],
  'hc.dp.list_more': ['只列最近 20 次', 'Only the last 20 are listed'],
  'hc.dp.by.key': ['开放接口', 'The open API'],
  'hc.set.off_q': ['关了以后派单就算出发，骑手马上看到顾客信息，拿错要等顾客投诉才知道。确定关掉吗？',
    "Once off, an order leaves as soon as it is given to a rider, who sees the customer's details at once: a wrong bag is only found out when the customer complains. Turn it off?"],
})
