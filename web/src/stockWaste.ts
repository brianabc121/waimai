// 常报的 and 报错了自己撤 (docs/INVENTORY_FORM_DESIGN.md §8, Q7, Q8): the
// first cells of a write-off, the amounts the store usually writes, and the
// person's write-offs of today with the 10 minutes they undo them in.
import { extend } from './i18n'
import type { Waste } from './stock'

export interface QuickAmount { unit_id: number | null; unit_qty: number; unit_name: string }
export interface QuickCell { stock_item_id?: number; item_id?: number; name: string; unit: string; pinned: boolean; amounts: QuickAmount[] }
export interface WasteQuick { cells: QuickCell[]; mine: Waste[] }
export const CELLS = 8

// m:ss left until a time, '' once past
export function leftText(until: string | undefined, now: number): string {
  if (!until) return ''
  const s = Math.floor((new Date(until).getTime() - now) / 1000)
  if (s <= 0) return ''
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
}

extend({
  'kc.wq.title': ['常报的', 'Often written off'],
  'kc.wq.hint': ['这家店最近 30 天报得最多的 + 店主钉住的', 'The store\'s most written off in 30 days, and those pinned'],
  'kc.wq.other': ['找别的', 'Something else'],
  'kc.wq.other_sub': ['全部库存品', 'All stock items'],
  'kc.wq.stock': ['库存品', 'Stock item'],
  'kc.wq.item': ['商品', 'Product'],
  'kc.wq.have': ['账面 {qty}', 'Book {qty}'],
  'kc.wq.amt_other': ['其他…', 'Other…'],
  'kc.wq.amt_hint': ['常用份量照这家店以前报的{name}排', 'The amounts the store usually wrote off of {name}'],
  'kc.wq.pin': ['钉在常报的', 'Pin to the cells'],
  'kc.wq.unpin': ['取消钉住', 'Unpin'],
  'kc.wq.pin_full': ['最多钉 8 个，先取消一个', '8 at most are pinned; unpin one first'],
  'kc.wq.pinned': ['已钉住 {name}', '{name} pinned'],
  'kc.wq.unpinned': ['已取消钉住 {name}', '{name} unpinned'],
  'kc.wq.send': ['报损 · {what}', 'Write off · {what}'],
  'kc.wq.n_lines': ['{n} 样', '{n} items'],
  'kc.wq.done': ['{no} 已报损', '{no} written off'],
  'kc.wq.done_wait': ['{no} 交给经理批了', '{no} sent to a manager'],
  'kc.wq.undo_bar': ['报错了？10 分钟内你自己能撤', 'Wrote it wrong? You can undo it yourself for 10 minutes'],
  'kc.wq.undo_left': ['撤销 · {left}', 'Undo · {left}'],
  'kc.wq.mine': ['我今天报的', 'Mine today'],
  'kc.wq.late': ['过了 10 分钟要撤，找经理（7 天内）。超过店里那条线的报损还是要经理批了才扣。', 'Past 10 minutes, a manager undoes it (within 7 days). A write-off over the store\'s line still waits for a manager.'],
  'kc.wq.expiring': ['临期和过期', 'Near and past expiry'],
  'kc.wq.again': ['再报一笔', 'Write off another'],
  'kc.wq.ok': ['完成', 'Done'],
  'kc.err.WASTE_UNDO_LATE': ['过了 10 分钟，要找经理撤销', 'Past 10 minutes: a manager undoes it'],
})
