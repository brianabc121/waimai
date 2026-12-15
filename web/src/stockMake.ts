// Batches made (加工单 SC-, docs/INVENTORY_DESIGN.md §6.3, fourth batch): a
// semi-finished item kept in stock (半成品“管库存”) is made in batches; one
// takes its parts out at the average cost and puts the item in at what they
// were worth (KC11). What came out may be less than the recipe says: the
// yield (出成率). Quantities in thousandths of the base unit, amounts in
// cents (null without 看进价和成本).
import { extend } from './i18n'
import type { StockDocLine } from './stock'

export interface MakePart { stock_item_id: number; name: string; unit: string; qty: number }
export interface MakeSemi { id: number; name: string; unit: string; batch_qty: number; parts: MakePart[]; qty: number }
export interface MakeDoc {
  id: number; no: string; status: 'posted' | 'voided'; stock_item_id: number; name: string; unit: string
  batches: number; plan: number; qty: number; yield_bp: number; total: number | null; lines: StockDocLine[]
  note: string; by: string; mine: boolean; created_at: string; voided_at?: string; voided_by?: string; undo_until?: string
}
export interface MakeList { semis: MakeSemi[]; docs: MakeDoc[]; can_cost: boolean }

// 9500 → "95%", 9875 → "98.8%"
export const yieldText = (bp: number) => (bp / 100).toFixed(1).replace(/\.0$/, '') + '%'
// a yield this low is marked
export const LOW_YIELD = 9000

extend({
  'kc.n.make': ['加工', 'Prep batches'],
  'kc.mk.sub': ['半成品选“管库存”的，做了一批就记一张加工单：扣用掉的原料、加做出的半成品，成本按用掉的原料算',
    'For prepared items kept in stock: each batch made takes what it used and adds what came out, at the cost of what was used'],
  'kc.mk.new': ['做了一批', 'Made a batch'],
  'kc.mk.semi': ['做的什么', 'Prepared item'],
  'kc.mk.batches': ['做了几批', 'Batches'],
  'kc.mk.batch_is': ['1 批出 {qty}', '1 batch makes {qty}'],
  'kc.mk.out': ['实际做出', 'Came out'],
  'kc.mk.out_zero': ['“实际做出”不能填 0。整批做坏了就不要记这一批，用掉的原料改记报损；按配方做出来的就留空', 'What came out cannot be 0. A batch all spoiled is not recorded as made: write off what it used instead. Leave it blank for what the recipe makes'],
  'kc.mk.out_hint': ['按配方能出 {qty}；少了就写实际的数，出成率跟着算', 'The recipe says {qty}; write what really came out and the yield follows'],
  'kc.mk.used': ['用掉的', 'Used'],
  'kc.mk.edit_used': ['用量和配方不一样', 'Used other amounts'],
  'kc.mk.reset_used': ['按配方算', 'As the recipe says'],
  'kc.mk.add_used': ['＋ 还用了别的', '＋ Something else'],
  'kc.mk.note': ['备注', 'Note'],
  'kc.mk.note_ph': ['比如：火大了，少出了一点', 'E.g. the heat was too high'],
  'kc.mk.post': ['记下这一批', 'Save the batch'],
  'kc.mk.done': ['{no} 记好了：{name} +{qty}', '{no} saved: {name} +{qty}'],
  'kc.mk.none': ['还没有“管库存”的半成品。在库存总览里编辑半成品，“怎么管”选“管库存”，写好一批出多少、用什么',
    'No prepared item is kept in stock. Edit a prepared item in the overview, choose “kept in stock” and write what one batch makes and takes'],
  'kc.mk.book': ['账面 {qty}', 'On the book {qty}'],
  'kc.mk.list': ['加工单', 'Batches made'],
  'kc.mk.no_docs': ['还没有加工单', 'No batch made yet'],
  'kc.mk.col.no': ['单号', 'No.'],
  'kc.mk.col.when': ['时间', 'When'],
  'kc.mk.col.what': ['半成品', 'Prepared item'],
  'kc.mk.col.plan': ['按配方', 'Recipe says'],
  'kc.mk.col.qty': ['实际做出', 'Came out'],
  'kc.mk.col.yield': ['出成率', 'Yield'],
  'kc.mk.col.cost': ['成本', 'Cost'],
  'kc.mk.col.unit_cost': ['单位成本', 'Unit cost'],
  'kc.mk.col.by': ['谁做的', 'By'],
  'kc.mk.low': ['出成率低于 90%', 'Yield below 90%'],
  'kc.mk.per': ['{amount} / {unit}', '{amount} / {unit}'],
  'kc.mk.undo': ['撤销', 'Undo'],
  'kc.mk.undo_confirm': ['撤销 {no}？用掉的原料按原来的金额加回，做出的半成品按原来的金额扣掉', 'Undo {no}? What was used comes back at what it went out at; what was made goes out at what it came in at'],
  'kc.mk.undone': ['{no} 已撤销', '{no} undone'],
  'kc.mk.st.voided': ['已撤销', 'Undone'],
  'kc.mk.batches_n': ['{n} 批', '{n} batch(es)'],
  'kc.mk.need_semi': ['选做的什么', 'Choose the prepared item'],
  'kc.mk.need_batches': ['写做了几批', 'Write how many batches'],
  'kc.mk.need_used': ['写用掉了什么', 'Write what was used'],
  'kc.mk.no_cost': ['成本按用掉的原料算，后台能看', 'The cost is what was used; the back office sees it'],
  'kc.mv.make_in': ['加工入库', 'Made'],
  'kc.mv.make_out': ['加工用掉', 'Used to make'],
  'kc.rp.f.c.make_in': ['加工入库', 'Made'],
  'kc.rp.f.c.make_out': ['加工用掉', 'Used to make'],
  'kc.err.STOCK_MAKE_NO_RECIPE': ['这个半成品还没写好“一批出多少、用什么”', 'Write what one batch makes and takes first'],
  'kc.err.MAKE_TOO_LATE': ['加工单只能在 7 天内撤销', 'A batch can be undone for 7 days only'],
  'kc.it.semi_mode': ['怎么管', 'Kept how'],
  'kc.it.semi_mode.expand': ['不管库存：卖的时候按配比扣原料', 'Not kept: a sale takes what it is made of'],
  'kc.it.semi_mode.stock': ['管库存：做了一批才扣原料，卖的时候扣半成品自己', 'Kept in stock: a batch made takes its parts; a sale takes the item itself'],
  'kc.it.semi_stock_hint': ['适合保质期短、想知道做多做少的（珍珠、卤汁、面团）；在“库存 → 加工”或工作台“做了一批”记',
    'For things that keep only hours and whose waste you want to see (pearls, braising sauce, dough); write batches in Stock → Prep batches or on the workbench'],
  'kc.wk.make': ['做了一批', 'Made a batch'],
  'kc.wk.make_mine': ['我最近做的', 'My latest batches'],
})
