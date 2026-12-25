// Orders from delivery platforms, entered by staff (docs/ORDER_TYPES_DESIGN.md §7):
// the texts of the 平台下单 page and of the platform block on an order. The
// amounts all come from the server (the quote, the order); the page only shows them.
import { extend, money, t } from './i18n'
import type { Order, PlatformChangedLine, PlatformRevision } from './types'

extend({
  'po.sub': ['照平台平板抄单：价格按这个平台的平台价自动算，不套本店活动和券。', "Copy the order from the platform's tablet. Prices are the platform prices; the store's own offers and coupons don't apply."],
  'po.none': ['本店还没开通外卖平台，请到“设置 → 外卖平台”勾选。', 'The store is not on any delivery platform yet. Turn one on in Settings → Delivery platforms.'],
  'po.platform': ['平台', 'Platform'],
  'po.no': ['平台单号', 'Platform order no.'],
  'po.no_ph': ['照平台平板上的单号抄，如 {s}', "As on the platform's tablet, e.g. {s}"],
  'po.no_bad': ['单号格式和 {s} 不一样，请再核对', "The number doesn't look like {s}; please check it"],
  'po.dup': ['已录过：{t} 录入', 'Entered already at {t}'],
  'po.dup_view': ['查看', 'View'],
  'po.pickup': ['取餐方式', 'Collected by'],
  'po.pk.rider': ['平台骑手取餐', "Platform's rider"],
  'po.pk.customer': ['顾客到店自取', 'Customer picks up'],
  'po.pk.store': ['商家配送', 'Store delivers'],
  'po.when': ['预计取餐', 'Pickup time'],
  'po.asap': ['尽快', 'As soon as possible'],
  'po.customer': ['顾客称呼', 'Customer name'],
  'po.customer_ph': ['选填，平台一般只给名字', 'Optional; platforms usually give a first name'],
  'po.note': ['订单备注', 'Order note'],
  'po.note_ph': ['照抄平台上的顾客备注，打在后厨小票上', "The customer's note on the platform; printed on the kitchen ticket"],
  'po.staff_note': ['店内备注', 'Staff note'],
  'po.dishes': ['选择商品', 'Add items'],
  'po.dish_ph': ['输编号或商品名，回车加入', 'Code or name, Enter to add'],
  'po.empty': ['还没有商品。在右边“选择商品”输编号或商品名。', 'No items yet. Type a code or a name under "Add items".'],
  'po.promos': ['平台优惠', 'Discounts on the platform'],
  'po.merchant': ['商家出资', 'Store-funded'],
  'po.merchant_hint': ['本店在平台上报名的活动，整单减多少', "The store's own offer on the platform, off the whole order"],
  'po.platform_funded': ['平台出资', 'Platform-funded'],
  'po.platform_hint': ['平台补贴的券（不影响本店应收）；免配送费不算', "The platform's voucher (the store still gets it); free delivery doesn't count"],
  'po.packaging': ['包装费', 'Packaging'],
  'po.check': ['核对金额', 'Check the amount'],
  'po.check_ph': ['平台平板上的订单金额', "The order amount on the platform's tablet"],
  'po.check_ok': ['和平台一致', 'Matches the platform'],
  'po.check_diff': ['差 {s}，可能有商品价没同步', 'Off by {s}; an item price may be out of date'],
  'po.commission': ['佣金', 'Commission'],
  'po.commission_rule': ['{r} × {b}', '{r} × {b}'],
  'po.base.after_merchant': ['商家优惠后的商品', 'items after the store discount'],
  'po.base.original': ['原价商品', 'items before discounts'],
  'po.edit_commission': ['改佣金', 'Change'],
  'po.auto_commission': ['恢复自动', 'Back to auto'],
  'po.commission_amt': ['佣金金额', 'Commission amount'],
  'po.reason': ['原因', 'Reason'],
  'po.reason_ph': ['必填，如“合同约定”', 'Required, e.g. "contract rate"'],
  'po.manual': ['手改', 'typed'],
  'po.receivable': ['商家应收', 'Store receives'],
  'po.payout': ['预计到账', 'Expected payout'],
  'po.paid': ['顾客实付', 'Customer paid'],
  'po.subtotal': ['平台价小计', 'Subtotal (platform prices)'],
  'po.count': ['数量', 'Items'],
  'po.confirm': ['确认下单', 'Place order'],
  'po.confirm_bar': ['确认下单 · {no} · {s}', 'Place order · {no} · {s}'],
  'po.need_platform': ['请选择平台', 'Choose the platform'],
  'po.need_no': ['请填平台单号', "Enter the platform's order number"],
  'po.need_items': ['请先加商品', 'Add items first'],
  'po.need_reason': ['改了佣金要写原因', 'Say why the commission was changed'],
  'po.bad_amount': ['金额只能填数字，例如 20.50（不要带逗号、符号或负号）', 'Amounts are numbers only, like 20.50 (no commas, signs or symbols)'],
  'po.done': ['已下单，已接单进后厨', 'Placed and sent to the kitchen'],
  'po.print': ['打印后厨小票', 'Print the kitchen ticket'],
  'po.view': ['查看订单', 'View the order'],
  'po.next': ['再录一单', 'Next order'],
  'po.spec_add': ['加入', 'Add'],
  'po.spec_missing': ['请选：{s}', 'Choose: {s}'],
  'po.flavor': ['口味', 'Flavour'],
  'po.col.no': ['编号', 'Code'], 'po.col.item': ['商品名', 'Item'], 'po.col.qty': ['数量', 'Qty'],
  'po.col.price': ['平台价', 'Platform price'], 'po.col.sum': ['小计', 'Amount'], 'po.col.note': ['口味/加料', 'Notes / add-ons'],
  // errors
  'po.err.PLATFORM_OFF': ['本店没开通这个平台', 'The store is not on this platform'],
  'po.err.DUPLICATE': ['这个平台单号今天已经录过了', 'This platform order was entered already today'],
  'po.err.QUOTE_CHANGED': ['金额变了，请核对后再点确认', 'The amount changed; check it and confirm again'],
  // the platform block on an order
  'po.o.no': ['平台单号', 'Platform order no.'],
  'po.o.fees': ['其他扣费', 'Other charges'],
  'po.o.deducted': ['平台扣款', 'Taken back by the platform'],
  'po.o.credited': ['平台补款', 'Added by the platform'],
  'po.o.credited_in': ['含平台补款 {a}', 'incl. {a} added by the platform'],
  'po.o.add_fee': ['加其他扣费', 'Add a charge'],
  'po.o.fee_ph': ['如“广告费”“活动服务费”', 'e.g. "ads", "promotion fee"'],
  'po.o.deduct': ['记录平台扣款', 'Record a deduction'],
  'po.o.deduct_hint': ['平台因投诉等从结算里扣回的钱，只记录，不退给顾客', 'Money the platform took back (a complaint, say). Recorded only; nothing is paid out here.'],
  'po.o.deduct_ph': ['如“顾客投诉漏送”', 'e.g. "missing item complaint"'],
  'po.o.cancel': ['平台已取消', 'Cancelled on the platform'],
  'po.o.until_rider': ['平台骑手取走前都能加', "Items can be added until the platform's rider collects it"],
  'po.o.deduct_row': ['平台扣款 {s} · {r} · {at}', 'Taken back by the platform {s} · {r} · {at}'],
  'po.o.rider_took': ['平台骑手已取走', "Platform's rider collected it"],
  'po.o.amount': ['金额', 'Amount'],
  'po.o.save': ['保存', 'Save'],
  'po.o.delete': ['删除', 'Delete'],
  'po.o.amount_pos': ['金额要大于 0', 'The amount must be more than 0'],
  'po.o.delete_ask': ['删除这笔费用“{s}”{amt}？删了不能恢复，要再记只能重新添加。', 'Delete the charge "{s}" of {amt}? It cannot be brought back, only added again.'],
})

// ---- the platform's rider (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §8) ----
// riderNow is who comes for the order: the name and, when the platform gave it, the plate.
export function riderNow(o: Order): string {
  const p = o.platform?.push
  const name = p?.rider_name || p?.rider_ref || ''
  return name && p?.rider_plate ? `${name} (${p.rider_plate})` : name
}
// riderWas is the rider before: name, the platform's number of them, plate.
export function riderWas(o: Order): string {
  const w = o.platform?.push?.rider_was
  return w ? [w.name, w.ref, w.plate].filter(Boolean).join(' · ') : ''
}
export const riderWasName = (o: Order) => o.platform?.push?.rider_was?.name || o.platform?.push?.rider_was?.ref || ''
// riderSwapOpen: the rider changed with the bag packed and waiting, and nobody at the desk said they saw it (Q15)
export const riderSwapOpen = (o: Order) => o.fulfillment_status === 'awaiting_pickup' && !!o.platform?.push?.rider_swapped_at &&
  !o.platform.push.rider_swap_seen_at

// changeOpen: the platform changed the order and nobody at the desk said they saw it (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §7.2)
export const changeOpen = (o: Order) => (o.platform?.push?.revision ?? 1) > (o.platform?.push?.revision_seen ?? 1) &&
  (o.acceptance_status === 'pending' || o.acceptance_status === 'accepted') && o.fulfillment_status !== 'delivered' && o.fulfillment_status !== 'picked_up'
// changesUnseen are the platform's changes of the order the desk has not seen yet, oldest first
export const changesUnseen = (o: Order): PlatformRevision[] =>
  (o.platform?.push?.revisions ?? []).filter(v => v.revision > (o.platform?.push?.revision_seen ?? 1))
// changeShown is the newest change on screen: what the desk says it saw. One
// the platform sent a moment ago, not on this page yet, stays unseen (review
// d70f746 F02-9).
export const changeShown = (o: Order) => Math.max(0, ...changesUnseen(o).map(v => v.revision))
// changeWhat says what a change did, in the desk's words: 加 珍珠奶茶 ×1；减 芒果蛋糕 ×1（已做，记损耗）
export function changeWhat(v: PlatformRevision, currency: string): string {
  const list = (ls: PlatformChangedLine[], price: boolean) => ls.map(l => `${l.name} ×${l.qty}` +
    (price ? ` ${money(l.from ?? 0, currency)} → ${money(l.unit_price, currency)}` : '') + (l.made ? t('oa.p.o.chg_made') : '')).join('、')
  const parts: string[] = []
  if (v.added.length) parts.push(t('oa.p.o.chg_added', { list: list(v.added, false) }))
  if (v.removed.length) parts.push(t('oa.p.o.chg_removed', { list: list(v.removed, false) }))
  if (v.repriced.length) parts.push(t('oa.p.o.chg_repriced', { list: list(v.repriced, true) }))
  if (v.fee_to !== v.fee_from) parts.push(t('oa.p.o.chg_fee', { from: money(v.fee_from, currency), to: money(v.fee_to, currency) }))
  return parts.length ? parts.join('；') : t('oa.p.o.chg_money')
}
