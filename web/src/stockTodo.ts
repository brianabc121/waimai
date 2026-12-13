// 库存待办 on the workbench's task page and 扫一扫 under 我的 → 库存
// (docs/INVENTORY_FORM_DESIGN.md §10, §12, Q12, Q14)
import { extend } from './i18n'
import type { CountSheet, StockDoc } from './stock'
import type { MakePart } from './stockMake'
import type { TransferDoc } from './stockTransfer'

// a semi-finished item due to be made: none left, below its line, or the
// last 7 days' use to closing is more than is left; the amounts to who may
// see how much is left
export interface MakeDue {
  id: number; name: string; unit: string; batch_qty: number; parts: MakePart[]
  why: 'out' | 'low' | 'use'; qty: number | null; line?: number | null; need?: number | null; from?: string; to?: string
}
export interface StockTodo {
  enabled: boolean; orders: StockDoc[]; transfers: TransferDoc[]; makes: MakeDue[]; counts: CountSheet[]
  // the day each order is due (by its id), the store's today
  due: Record<string, string>; today: string; n: number
}

export { scanned, orderLink, type Scanned } from './stockScan'

extend({
  'kc.td.title': ['库存待办', 'Stock to do'],
  'kc.td.order': ['{supplier} 到货', '{supplier} delivers'],
  'kc.td.order_late': ['{supplier} 该到了（{day}）', '{supplier} was due ({day})'],
  'kc.td.transfer': ['{store} 调来', 'From {store}'],
  'kc.td.count': ['在盘：{name}', 'Counting: {name}'],
  'kc.td.count_sub': ['已盘 {done} / {n} 样', '{done} of {n} counted'],
  'kc.td.go_count': ['去盘', 'Count'],
  'kc.td.receive': ['收货', 'Take in'],
  'kc.td.make_title': ['{name}快不够了', '{name} is running short'],
  'kc.td.make_out': ['{name}没有了', '{name} has run out'],
  'kc.td.due': ['该做了', 'Make now'],
  'kc.td.left': ['剩 {qty}（账面）', '{qty} left (book)'],
  'kc.td.below': ['低于提醒线 {qty}', 'below the alert line of {qty}'],
  'kc.td.need': ['最近 7 天 {from}–{to} 平均要用 {qty}', 'the last 7 days used {qty} from {from} to {to} on average'],
  'kc.td.need_blind': ['照最近 7 天的用量，撑不到今天打烊', 'At the last 7 days’ use it will not last till closing'],
  'kc.td.low_blind': ['低于提醒线了', 'Below the alert line'],
  'kc.td.batch': ['1 批出 {qty}', 'a batch makes {qty}'],
  'kc.td.made1': ['做好了，记 1 批', 'Made: record 1 batch'],
  'kc.td.made2': ['做 2 批', '2 batches'],
  'kc.td.enough': ['已经够了', 'Enough for today'],
  'kc.td.other': ['做的量不一样', 'Made a different amount'],
  'kc.td.recipe': ['“做好了”就是“做了一批”：按配方扣{parts}，加{name} {qty}。实际做出的不一样点“做的量不一样”',
    '“Made” records a batch: {parts} taken by the recipe, {qty} of {name} in. Made a different amount? Tap that instead'],
  'kc.td.made_ok': ['记好了 {no}：{name} +{qty}', 'Recorded {no}: {name} +{qty}'],
  'kc.td.made_ok_blind': ['记好了 {no}：{name} {n} 批', 'Recorded {no}: {name}, {n} batch(es)'],
  'kc.td.enough_ok': ['好的，{name}今天不再提醒', 'OK, no more reminders about {name} today'],
  // 我的 → 库存: four big buttons and 扫一扫
  'kc.bb.receive_sub': ['有 {n} 张订货单在等', '{n} purchase orders waiting'],
  'kc.bb.receive_sub0': ['按送货单收', 'As the delivery note says'],
  'kc.bb.waste_sub': ['坏了、洒了、员工餐', 'Spoiled, spilled, staff meals'],
  'kc.bb.count_sub': ['{n} 张盘点表', '{n} count sheets'],
  'kc.bb.count_on': ['在盘：{name}', 'Counting: {name}'],
  'kc.bb.count_none': ['还没有分给你的盘点表', 'No count sheets for you yet'],
  'kc.bb.make_sub': ['{n} 样半成品', '{n} semi-finished items'],
  'kc.bb.pick_order': ['收哪一张？', 'Which one?'],
  'kc.bb.no_order': ['没有订货单，直接收', 'No order: take goods in'],
  'kc.bb.pick_sheet': ['盘哪一张？', 'Which sheet?'],
  'kc.sc.scan': ['扫一扫', 'Scan'],
  'kc.sc.hint': ['扫库存品的条码，选“收货 / 报损 / 查数量”；扫订货单上的码，直接打开那张单收货', 'Scan a stock item’s barcode to take it in, write it off or see how much is left; scan the code on a purchase order to receive it'],
  'kc.sc.type': ['扫不了就输入条码或单号', 'Or type the barcode or the order number'],
  'kc.sc.go': ['查', 'Look up'],
  'kc.sc.no_camera': ['打不开相机，输入条码或单号也行', 'The camera did not open: type the code instead'],
  'kc.sc.not_found': ['没找到“{code}”：不是本店的库存品条码，也不是在等收货的订货单', 'Nothing found for “{code}”: not a stock item’s barcode here, nor an order waiting for goods'],
  'kc.sc.order_done': ['{no} 不在等收货（已收完、关了或不是本店的）', '{no} is not waiting for goods (taken in, closed or not this store’s)'],
  'kc.sc.have': ['现在有 {qty}', '{qty} on the book'],
  'kc.sc.look': ['查数量', 'How much is left'],
  // the purchase order's code, for its paper
  'kc.oq.title': ['收货码', 'Receiving code'],
  'kc.oq.hint': ['打印在订货单上或发给供应商印在送货单上；送到时店员在工作台“我的 → 库存 → 扫一扫”扫一下，直接打开这张单收货',
    'Print it on the order or have the supplier print it on the delivery note: at delivery, Me → Stock → Scan on the workbench opens this order to receive'],
  'kc.oq.save': ['存图片', 'Save image'],
  // a semi-finished item kept in stock: its alert line starts at half a batch (Q12)
  'kc.it.alert_half': ['默认填了半批，可以改；也可以填“够用几天”', 'Half a batch by default: change it, or use “lasts N days”'],
  'kc.it.semi_unsure': ['拿不准、员工记不住点“做了一批”的，选“不管库存”：卖的时候直接扣原料，什么都不用点', 'Unsure, or staff will forget to record batches? Choose “not kept”: sales take the ingredients, nothing to tap'],
})
