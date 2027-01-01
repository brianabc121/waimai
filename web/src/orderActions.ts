// The four actions at the bottom of an order's window (docs/ORDER_ACTIONS_DESIGN.md): change the amount, change the
// rider, finish it, delete it. What each does is the server's as before (the discount at checkout, the change of rider,
// the rider's finish sheet, the cancel); here is which of them an order has now and why not. Pure but for the words,
// for web/tests/orderactions.test.mjs. A dine-in bill has its own (§12): what is done at its table opens there, calling
// the whole table off and deleting it are done here.
import { extend } from './i18n'
import type { Order } from './types'

extend({
  'oq.amount': ['修改金额', 'Change amount'],
  'oq.rider': ['更换骑手', 'Change rider'],
  'oq.bags': ['修改袋数', 'Change bags'],
  'oq.no_riders': ['店里还没有骑手，先在“员工”里添加', 'No riders yet: add one under Staff'],
  'oq.riders_unread': ['骑手名单没读到，再试一次', 'The riders could not be read. Try again'],
  'oq.to_counter': ['退回到待交骑手', 'Back to waiting for rider'],
  'oq.to_counter_q': ['把 {no} 退回到待交骑手？骑手 {name} 会收到通知，先别走。', 'Put {no} back to waiting for its rider? {name} is told to wait.'],
  'oq.to_counter_left': ['骑手 {name} 已经离店。确定 {no} 的袋子已经拿回店里了吗？没拿回来请不要退回，顾客没收到的话用“完成订单”里的“没送到”。', '{name} has left the store. Is the bag of {no} back at the store? If it is not, do not put the order back; if it was not delivered, use “Not delivered” under “Finish order”.'],
  'oq.to_cook': ['退回备餐', 'Back to the kitchen'],
  'oq.to_cook_q': ['把 {no} 退回备餐？已经做好的商品都改回“制作中”，打包和袋数清掉，后厨要重新做好、重新打包。', 'Send {no} back to the kitchen? Everything ready is being made again, and it is packed anew.'],
  'oq.to_pack': ['退回到待打包', 'Back to packing'],
  'oq.to_pack_q': ['把 {no} 退回到待打包？袋数会清掉，后厨要重新核对打包。', 'Put {no} back to packing? The bag count is cleared, and the kitchen checks and packs it again.'],
  'oq.finish': ['完成订单', 'Finish order'],
  'oq.delete': ['删除订单', 'Delete order'],
  'oq.restore': ['恢复订单', 'Restore order'],
  'oq.deleted': ['已删除', 'Deleted'],
  'oq.deleted_by': ['{time} 由 {name} 删除：不在订单列表里，金额和账目都没有动，可以恢复。', 'Deleted {time} by {name}: off the order lists; no amount or account changed. It can be restored.'],
  'oq.deleted_ok': ['{no} 已删除，在“已删除”里可以恢复', '{no} deleted. Restore it under “Deleted”.'],
  'oq.restored_ok': ['{no} 已恢复到历史订单', '{no} is back in the history'],
  'oq.delete_q': ['删除 {no}？订单从列表里收起来，金额和账目不变，之后可以恢复。', 'Delete {no}? It leaves the lists; amounts and accounts stay as they are, and it can be restored.'],
  'oq.delete_go': ['取消并删除订单', 'Cancel and delete'],
  'oq.took_q': ['平台骑手已经取走 {no}？', "Has the platform's rider taken {no}?"],
  'oq.picked_q': ['{no} 顾客已经取走，应收的钱已经收到？', 'Has the customer collected {no} and paid what is due?'],
  // a dine-in bill (§12)
  'oq.t.pay': ['结账（打折、改实收也在这里）', 'Check out (discounts too)'],
  'oq.t.cancel': ['取消整桌', 'Cancel the whole table'],
  'oq.t.go': ['取消整桌', 'Cancel the table'],
  'oq.t.note': ['整桌的商品都退掉，桌台空出来，不算营业额。已经开做的商品算报损，用余额付的钱退回顾客余额。', 'Everything is taken off the bill, the table is free and nothing counts as sales. Dishes already started are written off; what a balance paid goes back to it.'],
  'oq.t.cancelled_ok': ['桌台 {table} 已取消，桌台空出来了', 'Table {table} is cancelled and free again'],
  'oq.t.made': ['后厨刚开始做这桌的商品，取消要有“退已做的商品”权限，请经理授权。', 'The kitchen has just started on this table: calling it off needs a manager to approve voiding made dishes.'],
  // why not now
  'oq.f.not_packed': ['还没打包，不能完成。先打包，再派骑手或交给顾客。', 'Not packed yet. Pack it first, then give it to a rider or the customer.'],
  'oq.f.no_rider': ['还没派骑手，不能完成。先在“更多”里指派骑手。', 'No rider yet. Assign one under “More” first.'],
  'oq.f.failed': ['这单送失败了：重新配送，或者关闭订单。', 'This delivery failed: send it again or close the order.'],
  'oq.no_dispatch': ['需要“配送调度”权限，请找店长处理。', 'This needs the dispatch permission: ask your manager.'],
  'oq.swap_going': ['已经安排了换骑手，在配送调度里查看或撤回。', 'A change of rider is under way: see it or call it off on the dispatch desk.'],
  'oq.d.left': ['骑手已经出发，不能直接删除。没送到的话：点“完成订单”选“没送到”，关闭订单后就能删除。', 'It is on its way and cannot be deleted. If it was not delivered: tap “Finish order”, choose “Not delivered”, close the order, then delete it.'],
  'oq.d.done': ['已完成的订单算营业额，不能删除。钱要退的话请用退款。', 'A finished order counts as sales and cannot be deleted. To give money back, use a refund.'],
  'oq.d.failed': ['先关闭这张送失败的订单，再删除。', 'Close this failed delivery first, then delete it.'],
  'oq.d.kept': ['关闭时店里留了一部分钱，算营业额，不能删除。', 'The store kept part of the money, which counts as sales: it cannot be deleted.'],
  'oq.d.owed': ['顾客或跑腿已经付的钱要先退：先取消订单、退完钱，再删除。', 'Money already paid must go back first: cancel the order, give the money back, then delete it.'],
  'oq.d.transfer': ['顾客的转账还没核对，先在订单里核对或驳回，再删除。', 'The customer’s transfer has not been checked yet: confirm or turn it down in the order first, then delete it.'],
  'oq.d.aftersale': ['有售后申请还没处理，先处理再删除。', 'An after-sales request is still open: settle it first.'],
})

type Facts = Pick<Order, 'acceptance_status' | 'fulfillment_status' | 'service_type'> & { delivery?: { rider_id?: number } | null; kind?: string
  courier?: { status: string } | null }
type Line = { needs_prep?: boolean; prep_status: string; served_at?: string | null }

const ours = (o: Facts) => o.service_type !== 'dine_in' && (!o.kind || o.kind === 'goods')
const onRoad = (o: Facts) => o.fulfillment_status === 'out_for_delivery' || o.fulfillment_status === 'arrived'

/** Finishing an order: how it is done now (road: the rider's or the courier's sheet; leave: handed to its rider first;
 *  courier: to the outside courier written down for it, when it comes (docs/COURIER_PICKUP_DESIGN.md §5.2; it was told
 *  to assign a rider first, which the server refuses: review 1184f67 F14-1); counter: the customer collects it), or why
 *  it cannot be; '' when the order is over. */
export function finishStep(o: Facts): 'road' | 'leave' | 'courier' | 'counter' | 'not_packed' | 'no_rider' | 'failed' | '' {
  if (!ours(o) || o.acceptance_status !== 'accepted') return ''
  const coming = o.courier?.status === 'booked'
  switch (o.fulfillment_status) {
    case 'out_for_delivery': case 'arrived': return 'road'
    case 'awaiting_handoff': return o.delivery?.rider_id ? 'leave' : coming ? 'courier' : 'no_rider'
    case 'awaiting_pickup': return 'counter'
    case 'delivery_failed': return coming ? 'courier' : 'failed'
    case 'none': return 'not_packed'
  }
  return ''
}

/** A rider on the road is changed by a hand-over; one still to collect is changed in the riders' list under 更多. */
export const canSwapRider = (o: Facts) => ours(o) && o.acceptance_status === 'accepted' && onRoad(o) && !!o.delivery?.rider_id

/** Deleting: at once (closed), with the cancel and its reason (cancel), or why not. The server decides again. */
export function deleteStep(o: Facts): 'closed' | 'cancel' | 'left' | 'done' | 'failed' | '' {
  if (!ours(o) && o.service_type !== 'dine_in' || o.acceptance_status === 'pending') return ''
  if (o.acceptance_status !== 'accepted') return 'closed'
  if (['none', 'awaiting_handoff', 'awaiting_pickup'].includes(o.fulfillment_status)) return 'cancel'
  if (o.fulfillment_status === 'delivery_failed') return 'failed'
  return onRoad(o) ? 'left' : 'done'
}

// a dine-in bill whose guests are still at the table
const atTable = (o: Facts) => o.service_type === 'dine_in' && o.acceptance_status === 'accepted' && o.fulfillment_status !== 'dined'

/** What is done at the table of a dine-in bill, in the order shown; each opens the dine-in desk at it. A table is
 *  released (退桌) only while nothing was ever ordered: after that it is called off. */
export type TableStep = 'add' | 'pay' | 'move' | 'guests' | 'release'
export const tableSteps = (o: Facts & { table_id?: number; items?: Line[] }): TableStep[] =>
  !atTable(o) || !o.table_id ? [] : ['add', 'pay', 'move', 'guests', ...(o.items?.length ? [] : ['release' as const])]

/** Calling a whole table off: once something was ordered, until it is paid. */
export const canCancelTable = (o: Facts & { items?: Line[] }) => atTable(o) && !!o.items?.length

/** The permission a manager has to approve before this order is called off (or cancelled and deleted), '' for none: to
 *  cancel, and for a table with dishes the kitchen started, to void those as well (the server's voidLine). */
export function callOffNeeds(o: Facts & { items?: Line[] }, can: (perm: 'order.cancel' | 'order.void') => boolean): '' | 'order.cancel' | 'order.void' {
  const lost = atTable(o) && !!o.items?.some(i => i.prep_status !== 'cancelled' && (!!i.served_at || i.needs_prep !== false && i.prep_status !== 'pending'))
  if (lost && !can('order.void')) return 'order.void'
  return can('order.cancel') ? '' : 'order.cancel'
}

/** The bags can be counted again once packed and until the order leaves the store; then the count is what was taken. */
export const canSetBags = (o: Facts & { packing_status?: string }) => ours(o) && o.acceptance_status === 'accepted' && o.packing_status === 'packed' &&
  (o.fulfillment_status === 'awaiting_handoff' || o.fulfillment_status === 'awaiting_pickup')

/** Back to packing: packed and at the store, and not an order its platform was told is ready. */
export const canUnpack = (o: Facts & { packing_status?: string; platform?: { push?: unknown } | null }) => canSetBags(o) && !o.platform?.push

/** Back to the kitchen: at the store, packed or not, with something the kitchen made ready; once packed not an order its platform was told is ready. */
export const canCook = (o: Facts & { packing_status?: string; platform?: { push?: unknown } | null; items?: { needs_prep?: boolean; prep_status: string }[] }) =>
  ours(o) && o.acceptance_status === 'accepted' && (o.packing_status === 'packed' ? canUnpack(o) : o.fulfillment_status === 'none') &&
  !!o.items?.some(i => i.needs_prep !== false && i.prep_status === 'ready')
