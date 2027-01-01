// The dispatch desk (docs/DISPATCH_DESIGN.md): its texts, and which column an
// order is in, when it was promised, how late it is.
import { extend, t } from './i18n'
import type { Order, QueuedRider } from './types'
import { withRider } from './riderVerify'
import './riderSwap' // the trouble warning's text

extend({
  'dsp.title': ['配送调度', 'Dispatch'],
  'dsp.sub': ['备餐进度、派单与配送状态', 'Preparation, dispatch and delivery status'],
  'dsp.live': ['实时', 'Live'],
  'dsp.offline': ['正在重连', 'Reconnecting'],
  'dsp.sound_on': ['声音开', 'Sound on'],
  'dsp.sound_off': ['声音关', 'Sound off'],
  'dsp.to_orders': ['订单列表', 'Orders'],
  'dsp.settings': ['调度设置', 'Dispatch settings'],
  'dsp.queue.title': ['骑手排队', 'Rider queue'],
  'dsp.queue.next': ['下一位骑手', 'Next rider'],
  'dsp.queue.positions': ['第 {from} 位 → 第 {to} 位 · {reason}', 'Position {from} → {to} · {reason}'],
  'dsp.queue.reason': ['为什么调整？', 'Why the change?'],
  'dsp.queue.placeholder': ['或者写别的原因', 'Or type another reason'],
  'dsp.queue.meal': ['吃饭', 'Meal break'],
  'dsp.queue.restroom': ['上厕所', 'Restroom break'],
  'dsp.queue.away': ['临时离开', 'Stepped away'],
  'dsp.queue.save': ['保存顺序', 'Save order'],
  'dsp.queue.saved': ['骑手顺序已保存', 'Rider order saved'],
  'dsp.queue.stale': ['队列已变化，请载入最新顺序后再调整。', 'The queue changed. Load the latest order before editing.'],
  'dsp.queue.save_first': ['先保存或撤销刚改的顺序', 'Save or undo the new order first'],
  'dsp.queue.reload': ['载入最新顺序', 'Load latest order'],
  // riders in the queue, riders still out, and off-duty riders (§25)
  'dsp.queue.hint': ['在店里等得最久的先派', 'Whoever has waited longest at the store goes first'],
  'dsp.queue.hint_drag': ['在店里等得最久的先派，拖动 ⠿ 可以调整顺序', 'Whoever has waited longest at the store goes first. Drag ⠿ to change the order.'],
  'dsp.queue.unavailable': ['暂无可派骑手', 'No riders available'],
  'dsp.queue.not_back': ['未回店', 'Not back yet'],
  'dsp.queue.off_duty': ['未上班', 'Off duty'],
  'dsp.queue.delivering': ['配送中 · {n} 单', 'Delivering · {n}'],
  'dsp.queue.returning': ['待回店', 'Awaiting return'],
  'dsp.queue.return_dispatch': ['返回调度', 'Back to dispatch'],
  'dsp.queue.first': ['下一位', 'Next'],
  'dsp.queue.was': ['原来第 {n} 位', 'was {n}'],
  'dsp.queue.adjusted': ['调过 · {reason}', 'Moved · {reason}'],
  'dsp.queue.undo': ['撤销', 'Undo'],
  'dsp.queue.drag': ['拖动或按 ↑↓ 调整{name}的位置', 'Drag, or press ↑ or ↓, to move {name}'],
  'dsp.queue.waited': ['在店里等了 {n} 分钟', 'Waiting at the store {n} min'],
  // the counts on top
  'dsp.s.pending': ['待接单', 'To accept'],
  'dsp.s.making': ['还在做', 'Being made'],
  'dsp.s.waiting': ['等骑手', 'Waiting'],
  'dsp.s.unassigned': ['没派 {n}', '{n} unassigned'],
  'dsp.s.road': ['在路上', 'On the road'],
  'dsp.s.late': ['超时', 'Late'],
  'dsp.s.done': ['今天已送达', 'Delivered today'],
  // the riders
  'dsp.r.next': ['下一个', 'Next'],
  'dsp.r.in': ['在店 · {time} 回店', 'At the store · back {time}'],
  'dsp.r.waited': ['等了 {n} 分', 'waiting {n} min'],
  'dsp.r.away': ['不在店 · 离店 {d}', 'Away · {d} from the store'],
  'dsp.r.out': ['在路上 {n} 单 · 出发 {m} 分', 'Out with {n} · left {m} min ago'],
  'dsp.r.back_at': ['预计 {time} 回店', 'back about {time}'],
  'dsp.r.lost': ['定位断了 {n} 分钟', 'No position for {n} min'],
  'dsp.r.no_pos': ['没有定位', 'No position'],
  'dsp.r.waiting': ['{n} 单等验证', '{n} to check'],
  'dsp.r.off_n': ['没上班 {n}', 'Off duty {n}'],
  'dsp.r.off': ['没上班', 'Off duty'],
  // on a trip for another store they ride for (docs/ORDERS_RIDER_BAR_DESIGN.md Q9): not free here
  'dsp.r.elsewhere': ['在 {store} 送单', 'Delivering for {store}'],
  'dsp.r.none': ['还没有骑手。先在“员工”里给员工加上骑手岗位。', 'No riders yet. Give someone the rider post under Staff.'],
  // the columns
  'dsp.c.left': ['待配送', 'To deliver'],
  'dsp.c.left_sub': ['还在做', 'being made'],
  'dsp.c.left_hint': ['打包好了才能派骑手', 'A rider once it is packed'],
  'dsp.c.mid': ['等待配送', 'Waiting'],
  'dsp.c.mid_sub': ['打包好了，还没派骑手', 'packed, no rider yet'],
  'dsp.c.right': ['配送中', 'Out for delivery'],
  'dsp.c.right_sub': ['已经派给骑手的单', 'given to a rider'],
  'dsp.c.right_wait': ['等待验证 {n}', 'To check {n}'],
  'dsp.h.time': ['时间', 'Time'],
  'dsp.h.no': ['订单号', 'Order'],
  'dsp.h.zone': ['区域 · 进度 · 其他', 'Area · progress · other'],
  'dsp.h.due': ['门口要收', 'To collect'],
  'dsp.h.addr': ['地址', 'Address'],
  'dsp.h.edit': ['改', 'Edit'],
  'dsp.h.back': ['退回', 'Back'],
  'dsp.min': ['{n} 分', '{n} min'],
  'dsp.before': ['{time} 前', 'by {time}'],
  'dsp.over': ['超 {n} 分', '{n} min late'],
  'dsp.paid': ['已付', 'Paid'],
  'dsp.ready': ['{r}/{n} 做好', '{r}/{n} ready'],
  'dsp.addon': ['加单中', 'Add-on pending'],
  'dsp.has_note': ['有备注', 'Note'],
  'dsp.rider_kept': ['已派 {name} · 等重新打包', '{name} has it · repacking'],
  'dsp.later': ['稍后的预约单 {n}', 'Scheduled for later: {n}'],
  'dsp.no_rider': ['没派', 'Unassigned'],
  'dsp.left_n': ['已出发 {n} 分', 'Left {n} min ago'],
  'dsp.platform_rider': ['平台骑手来取', "Platform's rider"],
  'dsp.platform_due': ['平台单', 'Platform'],
  'dsp.platform_took': ['平台骑手已取走', 'Platform rider took it'],
  'dsp.failed': ['送失败带回', 'Came back'],
  'dsp.redeliver': ['重新配送', 'Send again'],
  'dsp.redeliver_to': ['重新配送给 {name}', 'Send again with {name}'],
  'dsp.close_failed': ['关闭', 'Close'],
  'dsp.arrived': ['已到门口 {n} 分', 'At the door {n} min'],
  'dsp.total': ['共 {n} 单', '{n} orders'],
  'dsp.sched_n': ['预约 {n}', '{n} scheduled'],
  'dsp.unassigned_n': ['没派 {n}', '{n} unassigned'],
  'dsp.late_n': ['超时 {n}', '{n} late'],
  'dsp.empty': ['没有单', 'None'],
  'dsp.call': ['打电话', 'Call'],
  'dsp.unseen_n': ['{n} 单改地址没看', '{n} address change not seen'],
  // giving orders to a rider
  'dsp.picked': ['已选 {n} 单', '{n} picked'],
  'dsp.next_rider': ['下一个骑手', 'Next rider'],
  'dsp.assign': ['派单 {n}', 'Assign {n}'],
  'dsp.assign_go': ['派单并出发', 'Assign and hand over'],
  'dsp.assign_go_hint': ['骑手就站在柜台：派单和交给骑手一次做完', 'The rider is at the counter: assign and hand over at once'],
  'dsp.pick_rider': ['选骑手', 'Pick a rider'],
  'dsp.w.trip': ['{name} 这趟会有 {n} 单，超过每趟 {max} 单。照样能派。', '{name} would have {n} orders this trip, over {max}. You can still assign.'],
  'dsp.w.out': ['{name} 还在送，预计 {time} 回店，回来就取。', '{name} is still out, back about {time}; they collect then.'],
  'dsp.w.out_nt': ['{name} 还在送，回来就取。', '{name} is still out; they collect when back.'],
  'dsp.w.lost': ['{name} 定位断了，可能看不到推送。', '{name} has no position: they may not see the push.'],
  'dsp.w.off': ['{name} 没上班，看不到推送。', '{name} is off duty and will not see the push.'],
  'dsp.w.elsewhere': ['{name} 正在给 {store} 送单，回来才能取。', '{name} is on a trip for {store}; they collect when back.'],
  'dsp.done': ['已派给 {name} {n} 单，已推送到骑手手机', '{n} given to {name}; their phone was told'],
  'dsp.done_go': ['已派给 {name} {n} 单，已出发', '{n} given to {name} and on the way'],
  'dsp.taken': ['{no} 刚被派给 {name} 了，已刷新', '{no} was just given to {name}; refreshed'],
  'dsp.taken_off': ['{no} 刚被撤回了派单，已刷新', '{no} was just taken off its rider; refreshed'],
  'dsp.err_no': ['{no}：{s}', '{no}: {s}'],
  // the board could not be read (review 21f1e0c F14-10)
  'dsp.load_never': ['订单没读出来，不是没有订单。', 'The orders could not be read. That does not mean there are none.'],
  'dsp.load_stale': ['没能更新，下面是上一次读到的。', 'Could not refresh: below is what was read last.'],
  'dsp.load_again': ['再读一次', 'Read again'],
  'dsp.trip_max': ['每趟最多 {n} 单', 'At most {n} a trip'],
  'dsp.trip_max_q': ['每趟最多几单（超过只提醒，不拦）', 'At most how many orders a trip (going over only warns)'],
  'dsp.trip_max_bad': ['请填 1 到 20', 'Enter 1 to 20'],
  // taking back
  'dsp.after_pack': ['打包好了才能派骑手', 'A rider can be assigned once it is packed'],
  'dsp.unassign': ['撤回派单', 'Take off the rider'],
  'dsp.unassign_q': ['把 {no} 从 {name} 手里撤回？骑手会收到“这单不用你送了”。', 'Take {no} off {name}? They are told they no longer deliver it.'],
  'dsp.undo': ['撤回出发', 'Undo handover'],
  'dsp.undo_q': ['{name} 还没离店：把 {no} 放回“等待配送”？', '{name} has not left: put {no} back to waiting?'],
  'dsp.fail': ['送失败带回', 'Report failed'],
  'dsp.fail_title': ['替骑手点送失败 · {no}', 'Report failed for the rider · {no}'],
  'dsp.fail_hint': ['骑手手机没电、打电话说送不了时用。单子回到“等待配送”黄底，再重新配送或关闭。', "When the rider's phone died or they called. The order goes back to waiting, to send again or close."],
  'dsp.fail_note': ['写一句', 'Say what happened'],
  'dsp.fail_go': ['确认送失败', 'Report failed'],
  'dsp.cancel': ['取消', 'Cancel'],
  'dsp.platform_order': ['平台下单', 'Platform order'],
  'dsp.close': ['关闭', 'Close'],
  'dsp.sched_at': ['预约 {time}', 'For {time}'],
  'dsp.rushed1': ['顾客催了', 'Customer chased'],
  'dsp.parcel': ['集运', 'Parcel'],
  'dsp.platform_no': ['平台单号 {s}', 'Platform no. {s}'],
  'dsp.g.meta': ['{n} 单 · 出发 {m} 分', '{n} orders · left {m} min ago'],
  // none of the rider's orders left yet; some did (docs/RIDER_VERIFY_DESIGN.md §6)
  'dsp.g.wait': ['{n} 单 · 都在等验证', '{n} orders · all to check'],
  'dsp.g.mix': ['路上 {a} 单 · 等验证 {b} 单', '{a} on the road · {b} to check'],
  'dsp.at_store': ['还在店里', 'Still at the store'],
  'dsp.tab.left': ['还在做 {n}', 'Making {n}'],
  'dsp.tab.mid': ['待派 {n}', 'To assign {n}'],
  'dsp.tab.right': ['骑手名下 {n}', 'With riders {n}'],
  // a rider back at the store, the cash they hold (§8, Q11, §19)
  'dsp.due_sum': ['门口要收合计 {s}', 'To collect {s}'],
  'dsp.bk.delivered': ['送到了', 'Delivered'],
  'dsp.bk.cash': ['现金', 'Cash'],
  'dsp.bk.online': ['门口在线付', 'Paid online at the door'],
  'dsp.bk.got': ['收了', 'Took'],
  'dsp.bk.short': ['少收 {s}', '{s} short'],
  'dsp.bk.changed': ['{no} 的门口要收刚变了，已刷新，请再看一遍', '{no}: what is due at the door just changed. Refreshed; look again'],
  'dsp.bk.skipped': ['{nos} 金额验算不对，没有记送达和收款，单子还在路上，请先联系平台；其他 {n} 单已确认', '{nos}: the amounts do not check, so nothing was recorded and it stays on the road; ask the platform. The other {n} were confirmed.'],
  'dsp.bk.returned': ['实交', 'Counted'],
  'dsp.bk.to_cash': ['去核款页', 'Go to the cash page'],
  // 配送中“完成” (docs/RIDER_FINISH_DESIGN.md §4.2, §4.3)
  'dsp.fin.btn': ['完成', 'Finish'],
  'dsp.fin.pick': ['哪位骑手回来了？', 'Which rider is back?'],
  'dsp.fin.pick_row': ['{n} 单 · 应交回 {s}', '{n} orders · hands in {s}'],
  'dsp.fin.title': ['{name} 完成 · {n} 单', '{name} · {n} orders'],
  'dsp.fin.owed': ['应交回', 'To hand in'],
  'dsp.fin.hint': ['默认都送到了、收齐。没送到点“没送到”，收少了或门口在线付点“改”。', 'All delivered and paid in full by default. Tap “Not delivered” for one that was not, “Edit” for less taken or paid online at the door.'],
  'dsp.fin.h_no': ['单号', 'Order'],
  'dsp.fin.h_door': ['门口收', 'At the door'],
  'dsp.fin.h_change': ['备零钱', 'Change'],
  'dsp.fin.h_back': ['带回', 'Brings back'],
  'dsp.fin.failed': ['没送到', 'Not delivered'],
  'dsp.fin.edit': ['改', 'Edit'],
  'dsp.fin.before': ['以前收了还没交的', 'Taken before, not handed in'],
  'dsp.fin.go': ['确认完成', 'Finish'],
  'dsp.fin.go_orders': ['确认送到 {n} 单', 'Confirm {n} delivered'],
  'dsp.fin.no_perm': ['应交回 {s}。收钱要“核款”权限：这里只确认送到，钱交给店主或经理收。', 'To hand in: {s}. Taking cash in needs the cash permission: this confirms the deliveries; the owner or a manager takes the cash.'],
  'dsp.fin.diff': ['送到已记。实交 {got}，应交回 {owed}，差 {s}，钱没收，请到核款页一单一单核。', 'The deliveries are recorded. Counted {got} of {owed}, {s} apart: no cash was taken in. Check it order by order on the cash page.'],
  'dsp.fin.done': ['{name} 完成：送到 {n} 单，交回 {s}（含零钱 {f}）', '{name} finished: {n} delivered, {s} handed in ({f} of change)'],
  'dsp.fin.change_cash': ['这一单的找零存不进顾客的余额了，改成找现金：核对金额，再确认一次', 'The change of this order can no longer go into the customer\'s balance and is given in cash: check the amounts and confirm once more'],
  'dsp.fin.lost': ['没收到服务器的回应，这次可能已经记上了。先别改，网好了再点一次：发的还是同一份，不会记两次', 'No answer from the server: this may have gone through already. Leave the sheet as it is and tap again once online: the same is sent, and nothing is recorded twice'],
  'dsp.fin.lost_shut': ['还不知道刚才那次记上没有。关掉以后就不能原样再发了，要先看看板和核款页记上没有。还是要关掉吗？', 'It is not known whether that went through. Once closed, the same cannot be sent again: look at the board and the cash page first. Close it all the same?'],
  'dsp.pick_max': ['一次最多派 {n} 单', 'At most {n} orders at a time'],
  'dsp.fin.done_none': ['已替 {name} 确认 {n} 单，没有要交回的钱', '{n} confirmed for {name}; nothing to hand in'],
  'dsp.fin.done_orders': ['已替 {name} 确认 {n} 单，应交回 {s} 等有核款权限的人收', '{n} confirmed for {name}; {s} to hand in, for someone with the cash permission'],
  // how busy the store is (§20, Q14, PS7)
  'dsp.busy': ['忙碌程度', 'How busy'],
  'dsp.busy.0': ['不忙', 'Quiet'],
  'dsp.busy.1': ['正常', 'Normal'],
  'dsp.busy.2': ['忙', 'Busy'],
  'dsp.busy.3': ['很忙', 'Very busy'],
  'dsp.busy.hint': ['只改承诺送达时间（超时颜色）和顾客看到的预计送达时间，不改配送费和起送价', 'Moves the promised times (the late colours) and the time customers are told; never the delivery fee or the minimum order'],
  'dsp.busy.edit': ['改分钟', 'Minutes'],
  'dsp.busy.edit_q': ['四档各加几分钟（不忙, 正常, 忙, 很忙），用逗号隔开；−60 到 120，越忙不能越少', 'Minutes each level adds (quiet, normal, busy, very busy), comma separated; −60 to 120, a busier level no fewer'],
  'dsp.busy.bad': ['要四个整数，−60 到 120，越忙不能越少', 'Four whole numbers, −60 to 120, a busier level no fewer'],
  // the orders on the same way (Q7)
  'dsp.near': ['顺', 'Near'],
  'dsp.near.zone': ['和 {no} 同区', 'Same area as {no}'],
  'dsp.near.m': ['和 {no} 相距 {d}', '{d} from {no}'],
  // an outside courier (§20, Q13, PS5, PS6)
  // booked first, handed over when it comes (docs/COURIER_PICKUP_DESIGN.md §3)
  'dsp.cr.btn': ['叫外部跑腿', 'Call a courier'],
  'dsp.cr.title': ['叫外部跑腿 · {no}', 'Call a courier · {no}'],
  'dsp.cr.hint': ['在跑腿平台叫好车后，把平台、骑手和跟踪链接记在这里。单子留在柜台，跑腿到了再点“交给跑腿”。', 'Booked it in a courier app? Write down the platform, the rider and the tracking link. The bag stays at the counter: press “Hand to courier” when they come.'],
  'dsp.cr.call': ['叫跑腿', 'Courier'],
  'dsp.cr.edit_title': ['改跑腿 · {no}', 'Edit courier · {no}'],
  'dsp.cr.service': ['跑腿平台名称', 'Courier platform'],
  'dsp.cr.service_ph': ['跑腿平台的名字', 'The courier\'s name'],
  'dsp.cr.used': ['用过的：', 'Used before:'],
  'dsp.cr.rider': ['骑手信息（可不填）', 'Rider (optional)'],
  'dsp.cr.rider_ph': ['姓名、电话、车牌', 'Name, phone, plate'],
  'dsp.cr.fee': ['跑腿费（可不填）', 'Fee (optional)'],
  // who pays the courier's fee (§14.1)
  'dsp.cr.fee_by': ['谁付跑腿费', 'Who pays the courier'],
  'dsp.cr.fee_by.store_cash': ['店付现金', 'Store pays cash'],
  'dsp.cr.fee_by.store_app': ['店已在跑腿 App 付', 'Store paid in the app'],
  'dsp.cr.fee_by.customer': ['顾客付', 'Customer pays'],
  'dsp.cr.fee_twice': ['这单还收配送费 {s}，顾客等于付两次；要免掉先在订单里改配送费。', 'This order also charges {s} of delivery: the customer would pay twice. To waive it, change the delivery fee on the order first.'],
  'dsp.cr.fee_line': ['跑腿费 {s} · {by}', 'Fee {s} · {by}'],
  'dsp.cr.fee_at_door': ['跑腿费 {s} 到门口向顾客收', 'Courier fee {s} collected from the customer at the door'],
  'dsp.cr.track': ['跟踪链接（可不填）', 'Tracking link (optional)'],
  'dsp.cr.copy': ['复制地址和电话，贴到跑腿 App', 'Copy the address and phone for the courier app'],
  'dsp.cr.copied': ['已复制', 'Copied'],
  'dsp.cr.collect': ['门口收 {s}', 'Collect {s} at the door'],
  'dsp.cr.pay_first': ['跑腿先交 {s}', 'Courier pays {s} first'],
  'dsp.cr.pay_hint': ['门口要收的钱由跑腿出发时先交给店里，确认交出后这单记已付（现金）。', 'The courier pays the store what is to collect at the door as it leaves: once sent, the order is paid in cash.'],
  'dsp.cr.has_rider': ['{nos} 已经派了骑手，要交跑腿先撤回派单。', '{nos}: a rider has it; take it back from them first.'],
  'dsp.cr.one': ['一次只能交一单，请只勾一单。', 'One order at a time: pick just one.'],
  'dsp.cr.go': ['登记，等跑腿来取', 'Save, wait for the courier'],
  'dsp.cr.go_hand': ['跑腿已经到了，直接交出', 'The courier is here: hand it over'],
  'dsp.cr.go_hand_no': ['还没打包，跑腿到了打包好再交出', 'Not packed yet: hand it over once packed'],
  'dsp.cr.save': ['保存', 'Save'],
  'dsp.cr.booked': ['{no} 登记了 {s}，跑腿到了点“交给跑腿”', '{no}: {s} written down. Press “Hand to courier” when they come'],
  'dsp.cr.edited': ['{no} 的跑腿改好了', '{no}: courier updated'],
  'dsp.cr.need': ['请填跑腿平台的名字', 'Type the courier platform\'s name'],
  'dsp.cr.bad_fee': ['跑腿费要填 0 或以上的数字，不知道就空着', 'The fee is a number, 0 or more; leave it empty when not known'],
  'dsp.cr.bad_url': ['跟踪链接要以 https:// 开头', 'The tracking link starts with https://'],
  'dsp.cr.sent': ['{no} 交给 {s} 了', '{no} sent with {s}'],
  'dsp.cr.group': ['外部跑腿 · {s}', 'Courier · {s}'],
  'dsp.cr.group_meta': ['{n} 单 · 跑腿费 {fee}', '{n} · fee {fee}'],
  'dsp.cr.delivered': ['已送达', 'Delivered'],
  // the courier did not come for it or called it off (原来叫“取消了”; one that came back undelivered is 送失败带回, sb.cf.*)
  'dsp.cr.cancel': ['没来取', "Didn't come"],
  'dsp.cr.delivered_q': ['{s} 已经把 {no} 送到了？', 'Has {s} delivered {no}?'],
  // the courier handed over more than the order comes to now (PS12): it goes back to the courier once it delivered
  'dsp.cr.over': ['跑腿多交 {s}', 'Courier overpaid {s}'],
  'dsp.cr.over_q': ['跑腿出发时多交了 {s}，送达后用现金退给跑腿。', 'The courier handed over {s} too much as it left: give it back in cash once it delivered.'],
  'dsp.cr.over_done': ['{no} 已送达。把跑腿多交的 {s} 用现金退给跑腿，再到订单页或现金页点“已退给跑腿”', '{no} delivered. Give the courier back {s} in cash, then press “Given back to courier” on the order page or the cash page'],
  'dsp.cr.track_link': ['跟踪', 'Track'],
  // the courier written down on the order, for the packer (§4, §5.2)
  'dsp.cr.tag': ['跑腿', 'Courier'],
  'dsp.cr.card': ['外部跑腿', 'Outside courier'],
  'dsp.cr.no_rider': ['司机还没定', 'Driver not known yet'],
  'dsp.cr.booked_at': ['{time} 叫车', 'Called {time}'],
  'dsp.cr.booked_by': ['{name} 登记', 'by {name}'],
  'dsp.cr.waited': ['等了 {n} 分钟', 'waited {n} min'],
  'dsp.cr.packed_wait': ['打包好 {n} 分钟', 'packed {n} min ago'],
  'dsp.cr.handed_at': ['{time} 交出', 'Handed {time}'],
  'dsp.cr.state.booked': ['等跑腿来取', 'Courier coming'],
  'dsp.cr.hand': ['交给跑腿', 'Hand to courier'],
  'dsp.cr.hand_no': ['还没打包', 'Not packed yet'],
  'dsp.cr.edit': ['改跑腿', 'Edit courier'],
  'dsp.cr.not_pick': ['跑腿会来取，不能派自己的骑手；要改派先点“没来取”', "A courier is coming for it: to give it to a rider, press “Didn't come” first"],
  'dsp.cr.waiting': ['等跑腿来取', 'Couriers coming'],
  'dsp.cr.bags': ['已打包 {n} 袋', '{n} bags packed'],
  'dsp.cr.cooking': ['还在做', 'Still cooking'],
  'dsp.cr.cancel_booked_q': ['{s} 没来取 {no}？跑腿信息撤掉，单子留在这里，可以再叫或派自己的骑手；钱不动，顾客不会收到通知。跑腿费填多少（没收就填 0）：', "{s} didn't come for {no}? The courier is taken off and the order stays here: call another or give it to a rider. No money moves, the customer is not told. What did they charge (0 if nothing)?"],
  'dsp.cr.cancelled': ['{no} 的 {s} 撤掉了', '{no}: {s} taken off'],
  // handing the bag over (§3.4, picture 03)
  'dsp.cr.hand_title': ['交给跑腿 · {no}', 'Hand to courier · {no}'],
  'dsp.cr.who': ['该来的是', 'Who should come'],
  'dsp.cr.mismatch': ['名字或车牌对不上？先改跑腿信息，别交。', "Name or plate doesn't match? Edit the courier first, don't hand it over."],
  'dsp.cr.hand_door': ['门口要收（顾客在门口付给跑腿）', 'Due at the door (the customer pays the courier)'],
  'dsp.cr.hand_cash_fee': ['跑腿费 · 店付现金', 'Courier fee · store pays cash'],
  'dsp.cr.hand_take': ['跑腿实际交给店里', 'The courier hands the store'],
  'dsp.cr.hand_extra': ['店里另付给跑腿', 'The store pays the courier besides'],
  'dsp.cr.hand_pay': ['店里付给跑腿', 'The store pays the courier'],
  'dsp.cr.hand_out': ['店里付给跑腿 {s}：从钱箱出，对账记在“跑腿费（店付现金）”', 'The store pays the courier {s}: out of the drawer, under “Courier fees paid in cash”'],
  'dsp.cr.hand_short': ['少收的 {s} 记成店里付给跑腿：从钱箱出，订单照旧按全额已付', 'The {s} not handed over counts as paid to the courier: out of the drawer, the order paid in full all the same'],
  'dsp.cr.hand_go_paid': ['付了 {s}，交出', 'Paid {s}, hand over'],
  'dsp.cr.hand_bad': ['跑腿交给店里的填 0 到 {s}', 'Type 0 to {s} for what the courier hands over'],
  'dsp.cr.fee_paid': ['交出时店里已付 {s}，跑腿费和谁付不能再改；送失败带回时可以改', 'The store paid {s} at the hand-over: the fee and who pays stay as they are; the fee can be changed when the courier brings the order back'],
  'dsp.cr.hand_paid': ['已付，不用收钱', 'Paid: nothing to collect'],
  'dsp.cr.hand_go_cash': ['收到 {s}，交出', 'Got {s}, hand over'],
  'dsp.cr.hand_go': ['交出', 'Hand over'],
  'dsp.cr.hand_moved': ['应收或跑腿费刚刚变了，下面的数已经按新的重新填好，看清楚再交出', 'What is due or the fee just changed: the amounts below are filled in anew, look again before handing over'],
  'dsp.cr.hand_gone': ['{no} 已经交给 {s} 了（别的柜台记的），不用再交', '{no} has been handed to {s} already (at another desk): nothing more to do'],
  'dsp.cr.hand_over': ['{no} 的 {s} 已经结束或撤掉了，关掉后看看这一单现在的情况', "{no}: {s} is over or was taken off. Close this and look at the order as it is now"],
  'dsp.cr.e.changed': ['{no} 的跑腿费或谁付刚被改过，这次没有记，请看一下新的数再交出', "{no}: the courier's fee or who pays it was just changed. Nothing was recorded; look at the new amounts first"],
  'dsp.cr.e.handed': ['{no} 之前已经交给 {s} 了：记的是跑腿交给店里 {take}、店里付给跑腿 {fee}。这次填的没有记；实际的钱不一样的话，点钞时写明差多少', '{no} was handed to {s} before: {take} handed to the store, {fee} paid to the courier. What you typed now was not recorded; if the cash was different, note it when counting the drawer'],
  'dsp.cr.e.already': ['{no} 已经登记了跑腿：{s}（{by} 登记）。这次填的没有记；要改点“改跑腿”，换一家先点“没来取”', "{no} has a courier already: {s} (by {by}). What you typed now was not recorded; press “Edit courier” to change it, or “Didn't come” first to call another"],
  'dsp.cr.e.not_ready': ['{no} 还没打包好，打包好再交给跑腿', '{no} is not packed yet: hand it over once packed'],
  'dsp.cr.e.none': ['{no} 现在没有跑腿：可能别的柜台已经撤掉或记完了，看看这一单现在的情况', '{no} has no courier now: another desk may have taken it off or finished it. Look at the order as it is now'],
  'dsp.cr.e.not_handed': ['{no} 还没交给跑腿，先点“交给跑腿”', '{no} has not been handed to the courier yet: press “Hand to courier” first'],
  'dsp.cr.e.fee_paid': ['交出时店里已经付过跑腿现金，跑腿费和谁付不能再改', 'The store paid the courier in cash at the hand-over: the fee and who pays stay as they are'],
  // the reconciliation (PS5)
  'dsp.recon.courier': ['外部跑腿费（参考）', 'Outside couriers (reference)'],
  'dsp.recon.courier_n': ['{n} 单', '{n} orders'],
  'dsp.recon.courier_hint': ['所有跑腿费都列在这里做参考，不算进任何合计；店里用现金付的另在“钱箱应有”里单列', 'Every courier fee, for reference: in no total. What the store paid in cash is on its own line in the drawer'],
})

// which column an order is in (§6): still being made; packed and nobody has
// it (or come back); given to a rider, to check or on the road
// (docs/RIDER_VERIFY_DESIGN.md §6)
export type Column = 'left' | 'mid' | 'right' | 'later'
export function columnOf(o: Order, now: number): Column | null {
  if (o.acceptance_status !== 'accepted') return null
  const f = o.fulfillment_status
  if (f === 'none') return o.release_at && new Date(o.release_at).getTime() > now ? 'later' : 'left'
  if (withRider(o)) return 'right'
  if (f === 'awaiting_handoff' || f === 'delivery_failed' || f === 'awaiting_pickup') return 'mid'
  if (f === 'out_for_delivery' || f === 'arrived') return 'right'
  return null
}

// late: past the promised time; soon: within ten minutes of it
export function lateness(promise: string | undefined, now: number): '' | 'soon' | 'late' {
  if (!promise) return ''
  const d = new Date(promise).getTime() - now
  return d < 0 ? 'late' : d < 10 * 60000 ? 'soon' : ''
}

// hm is a time of day on the store's clock
export const hm = (iso: string | null | undefined, tz?: string) =>
  iso ? new Date(iso).toLocaleTimeString('en-GB', { timeZone: tz, hour: '2-digit', minute: '2-digit' }) : ''

export const minsFrom = (iso: string | null | undefined, now: number) =>
  iso ? Math.max(0, Math.floor((now - new Date(iso).getTime()) / 60000)) : 0

// the rider a warning is about, when one is picked (§7.1): over the trip's
// orders, still out, out of contact, off duty
export function riderWarnings(r: QueuedRider | undefined, picked: number, tripMax: number, tz?: string): string[] {
  if (!r) return []
  const out: string[] = []
  const n = r.carrying + r.waiting + picked
  if (picked > 0 && n > tripMax) out.push(t('dsp.w.trip', { name: r.display_name, n, max: tripMax }))
  if (r.state === 'out') out.push(r.back_at ? t('dsp.w.out', { name: r.display_name, time: hm(r.back_at, tz) }) : t('dsp.w.out_nt', { name: r.display_name }))
  if (r.state === 'lost') out.push(t('dsp.w.lost', { name: r.display_name }))
  if (r.state === 'off') out.push(t('dsp.w.off', { name: r.display_name }))
  if (r.state === 'elsewhere') out.push(t('dsp.w.elsewhere', { name: r.display_name, store: r.elsewhere ?? '' }))
  // a breakdown not cleared (docs/RIDER_SWAP_DESIGN.md §4.5): out of the queue till fixed or back
  if (r.state === 'trouble') out.push(t('jj.d.w_trouble', { name: r.display_name }))
  return out
}
