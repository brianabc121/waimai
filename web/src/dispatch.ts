// The dispatch desk (docs/DISPATCH_DESIGN.md): its texts, and which column an
// order is in, when it was promised, how late it is.
import { extend, t } from './i18n'
import type { Order, QueuedRider } from './types'

extend({
  'dp.nav': ['配送调度', 'Dispatch'],
  'dp.title': ['配送调度', 'Dispatch'],
  'dp.sub': ['外卖单从做好到送到，一屏看完 · 实时刷新', 'Deliveries from the kitchen to the door, on one screen · live'],
  'dp.live': ['实时', 'Live'],
  'dp.offline': ['正在重连', 'Reconnecting'],
  'dp.sound_on': ['声音开', 'Sound on'],
  'dp.sound_off': ['声音关', 'Sound off'],
  'dp.to_orders': ['去商品订单', 'Go to orders'],
  // the counts on top
  'dp.s.pending': ['待接单', 'To accept'],
  'dp.s.making': ['还在做', 'Being made'],
  'dp.s.waiting': ['等骑手', 'Waiting'],
  'dp.s.unassigned': ['没派 {n}', '{n} unassigned'],
  'dp.s.road': ['在路上', 'On the road'],
  'dp.s.late': ['超时', 'Late'],
  'dp.s.done': ['今天已送达', 'Delivered today'],
  // the riders
  'dp.r.next': ['下一个', 'Next'],
  'dp.r.in': ['在店 · {time} 回店', 'At the store · back {time}'],
  'dp.r.waited': ['等了 {n} 分', 'waiting {n} min'],
  'dp.r.away': ['不在店 · 离店 {d}', 'Away · {d} from the store'],
  'dp.r.out': ['在路上 {n} 单 · 出发 {m} 分', 'Out with {n} · left {m} min ago'],
  'dp.r.back_at': ['预计 {time} 回店', 'back about {time}'],
  'dp.r.lost': ['定位断了 {n} 分钟', 'No position for {n} min'],
  'dp.r.no_pos': ['没有定位', 'No position'],
  'dp.r.waiting': ['{n} 单等取餐', '{n} to collect'],
  'dp.r.off_n': ['没上班 {n}', 'Off duty {n}'],
  'dp.r.off': ['没上班', 'Off duty'],
  'dp.r.none': ['还没有骑手。先在“员工”里给员工加上骑手岗位。', 'No riders yet. Give someone the rider post under Staff.'],
  'dp.r.g.queue': ['排队顺序（在店里的按回店先后）', 'In turn (at the store: who came back first)'],
  'dp.r.g.out': ['在路上（按预计回店）', 'On the road (by when they are back)'],
  'dp.r.g.lost': ['联系不上 / 没上班', 'Out of contact / off duty'],
  // the columns
  'dp.c.left': ['待配送', 'To deliver'],
  'dp.c.left_sub': ['还在做', 'being made'],
  'dp.c.left_hint': ['打包好了才能派骑手', 'A rider once it is packed'],
  'dp.c.mid': ['等待配送', 'Waiting'],
  'dp.c.mid_sub': ['打包好了等骑手', 'packed, for a rider'],
  'dp.c.right': ['配送中', 'Out for delivery'],
  'dp.c.right_sub': ['骑手在路上', 'riders on the road'],
  'dp.c.all': ['全部', 'All'],
  'dp.h.time': ['时间', 'Time'],
  'dp.h.no': ['订单号', 'Order'],
  'dp.h.zone': ['区域 · 进度 · 其他', 'Area · progress · other'],
  'dp.h.due': ['门口要收', 'To collect'],
  'dp.h.addr': ['地址', 'Address'],
  'dp.h.edit': ['改', 'Edit'],
  'dp.h.rider': ['骑手', 'Rider'],
  'dp.h.back': ['退回', 'Back'],
  'dp.h.left': ['出发', 'Left'],
  'dp.min': ['{n} 分', '{n} min'],
  'dp.before': ['{time} 前', 'by {time}'],
  'dp.over': ['超 {n} 分', '{n} min late'],
  'dp.paid': ['已付', 'Paid'],
  'dp.unit': ['门牌 {s}', 'Unit {s}'],
  'dp.ready': ['{r}/{n} 做好', '{r}/{n} ready'],
  'dp.rushed': ['催了 {n} 次', 'Rushed {n}×'],
  'dp.addon': ['加单中', 'Add-on pending'],
  'dp.has_note': ['有备注', 'Note'],
  'dp.rider_kept': ['已派 {name} · 等重新打包', '{name} has it · repacking'],
  'dp.later': ['稍后的预约单 {n}', 'Scheduled for later: {n}'],
  'dp.no_rider': ['没派', 'Unassigned'],
  'dp.collect': ['等取餐 {n} 分', 'to collect · {n} min'],
  'dp.seen': ['已看', 'Seen'],
  'dp.unseen': ['没看', 'Not seen'],
  'dp.platform_rider': ['平台骑手来取', "Platform's rider"],
  'dp.platform_due': ['平台单', 'Platform'],
  'dp.platform_took': ['平台骑手已取走', 'Platform rider took it'],
  'dp.code': ['取餐码 {s}', 'Code {s}'],
  'dp.failed': ['送失败带回', 'Came back'],
  'dp.redeliver': ['重新配送', 'Send again'],
  'dp.close_failed': ['关闭', 'Close'],
  'dp.arrived': ['已到门口 {n} 分', 'At the door {n} min'],
  'dp.total': ['共 {n} 单', '{n} orders'],
  'dp.total_due': ['门口要收合计 {s}', 'To collect {s}'],
  'dp.sched_n': ['预约 {n}', '{n} scheduled'],
  'dp.unassigned_n': ['没派 {n}', '{n} unassigned'],
  'dp.late_n': ['超时 {n}', '{n} late'],
  'dp.empty': ['没有单', 'None'],
  'dp.call': ['打电话', 'Call'],
  'dp.chat': ['骑手会话', 'Rider chat'],
  'dp.unseen_n': ['{n} 单改地址没看', '{n} address change not seen'],
  // giving orders to a rider
  'dp.picked': ['已选 {n} 单', '{n} picked'],
  'dp.next_rider': ['下一个骑手', 'Next rider'],
  'dp.assign': ['派单 {n}', 'Assign {n}'],
  'dp.assign_go': ['派单并出发', 'Assign and hand over'],
  'dp.assign_go_hint': ['骑手就站在柜台：派单和交给骑手一次做完', 'The rider is at the counter: assign and hand over at once'],
  'dp.pick_rider': ['选骑手', 'Pick a rider'],
  'dp.w.trip': ['{name} 这趟会有 {n} 单，超过每趟 {max} 单。照样能派。', '{name} would have {n} orders this trip, over {max}. You can still assign.'],
  'dp.w.out': ['{name} 还在送，预计 {time} 回店，回来就取。', '{name} is still out, back about {time}; they collect then.'],
  'dp.w.out_nt': ['{name} 还在送，回来就取。', '{name} is still out; they collect when back.'],
  'dp.w.lost': ['{name} 定位断了，可能看不到推送。', '{name} has no position: they may not see the push.'],
  'dp.w.off': ['{name} 没上班，看不到推送。', '{name} is off duty and will not see the push.'],
  'dp.done': ['已派给 {name} {n} 单，推送到他的手机', '{n} given to {name}; their phone was told'],
  'dp.done_go': ['已派给 {name} {n} 单，已出发', '{n} given to {name} and on the way'],
  'dp.taken': ['{no} 刚被派给 {name} 了，已刷新', '{no} was just given to {name}; refreshed'],
  'dp.taken_off': ['{no} 刚被撤回了派单，已刷新', '{no} was just taken off its rider; refreshed'],
  'dp.err_no': ['{no}：{s}', '{no}: {s}'],
  'dp.trip_max': ['每趟最多 {n} 单', 'At most {n} a trip'],
  'dp.trip_max_q': ['每趟最多几单（超过只提醒，不拦）', 'At most how many orders a trip (going over only warns)'],
  'dp.trip_max_bad': ['请填 1 到 20', 'Enter 1 to 20'],
  // taking back
  'dp.after_pack': ['打包好了才能派骑手', 'A rider can be assigned once it is packed'],
  'dp.unassign': ['撤回派单', 'Take off the rider'],
  'dp.unassign_q': ['把 {no} 从 {name} 手里撤回？他会收到“这单不用你送了”。', 'Take {no} off {name}? They are told they no longer deliver it.'],
  'dp.undo': ['撤回出发', 'Undo handover'],
  'dp.undo_q': ['{name} 还没离店：把 {no} 放回“等待配送”？', '{name} has not left: put {no} back to waiting?'],
  'dp.fail': ['送失败带回', 'Report failed'],
  'dp.fail_title': ['替骑手点送失败 · {no}', 'Report failed for the rider · {no}'],
  'dp.fail_hint': ['骑手手机没电、打电话说送不了时用。单子回到“等待配送”黄底，再重新配送或关闭。', "When the rider's phone died or they called. The order goes back to waiting, to send again or close."],
  'dp.fail_r.unreachable': ['联系不上顾客', 'Cannot reach the customer'],
  'dp.fail_r.not_found': ['地址找不到', 'Cannot find the address'],
  'dp.fail_r.refused': ['顾客不要了', 'The customer refused it'],
  'dp.fail_r.other': ['其他', 'Other'],
  'dp.fail_note': ['写一句', 'Say what happened'],
  'dp.fail_go': ['确认送失败', 'Report failed'],
  'dp.cancel': ['取消', 'Cancel'],
  'dp.back_menu': ['退回', 'Back'],
  'dp.platform_order': ['平台下单', 'Platform order'],
  'dp.close': ['关闭', 'Close'],
  'dp.tab.left': ['还在做 {n}', 'Making {n}'],
  'dp.tab.mid': ['等骑手 {n}', 'Waiting {n}'],
  'dp.tab.right': ['在路上 {n}', 'Out {n}'],
})

// which column an order is in (§6): still being made, packed and waiting for
// a rider (or come back), on the road
export type Column = 'left' | 'mid' | 'right' | 'later'
export function columnOf(o: Order, now: number): Column | null {
  if (o.acceptance_status !== 'accepted') return null
  const f = o.fulfillment_status
  if (f === 'none') return o.release_at && new Date(o.release_at).getTime() > now ? 'later' : 'left'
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
  if (picked > 0 && n > tripMax) out.push(t('dp.w.trip', { name: r.display_name, n, max: tripMax }))
  if (r.state === 'out') out.push(r.back_at ? t('dp.w.out', { name: r.display_name, time: hm(r.back_at, tz) }) : t('dp.w.out_nt', { name: r.display_name }))
  if (r.state === 'lost') out.push(t('dp.w.lost', { name: r.display_name }))
  if (r.state === 'off') out.push(t('dp.w.off', { name: r.display_name }))
  return out
}
