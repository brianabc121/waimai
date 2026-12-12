// The grid on a computer, its tools (docs/INVENTORY_FORM_DESIGN.md §14.4–
// 14.5, the second batch): a stock item's own code, picking many at once
// (F7), rows pasted from Excel, a new stock item from the grid (Alt+N), the
// grid copied out as a table, a document not sent kept on this computer,
// and what the row's stock item has on the way and its last prices.
import { extend } from './i18n'
import type { InvoiceLine } from './stockTools'

// ---- a document not sent, kept on this computer (Q30) ----
// key: the kind of document, the store and which one (an order's id, 0 none)
export interface Draft<T> { at: number; data: T }
const draftKey = (kind: string, branch: number | string, ref: number | string) => `kc.draft.${kind}.${branch}.${ref}`
export function loadDraft<T>(kind: string, branch: number | string, ref: number | string): Draft<T> | null {
  try {
    const s = localStorage.getItem(draftKey(kind, branch, ref))
    if (!s) return null
    const d = JSON.parse(s) as Draft<T>
    // a week old is gone
    if (!d.at || Date.now() - d.at > 7 * 86400_000) { clearDraft(kind, branch, ref); return null }
    return d
  } catch { return null }
}
export function saveDraft<T>(kind: string, branch: number | string, ref: number | string, data: T) {
  try { localStorage.setItem(draftKey(kind, branch, ref), JSON.stringify({ at: Date.now(), data })) } catch { /* full or off */ }
}
export function clearDraft(kind: string, branch: number | string, ref: number | string) {
  try { localStorage.removeItem(draftKey(kind, branch, ref)) } catch { /* off */ }
}

// ---- what the server says of the row's stock item (GET …/stock/items/:id/buying) ----
export interface BuyingPrice { doc_no: string; at: string; supplier: string; unit_name: string; unit_qty: number; price: number }
export interface ItemBuying { on_way: number; prices: BuyingPrice[]; costs: boolean }

// a pasted row put to a stock item: how (remembered, name, code, barcode; hand: by a person)
export type PasteMatch = InvoiceLine['match'] | 'hand'

extend({
  'kc.gm.code': ['编号', 'Code'],
  'kc.gm.code_ph': ['可不填，如 R001', 'Optional, like R001'],
  'kc.err.STOCK_CODE_TAKEN': ['编号 {code} 已经是“{name}”的', 'The code {code} is already on “{name}”'],
  'kc.op.e.item_code': ['编号最多 20 个字母或数字，不能有空格', 'A code is up to 20 letters or digits, without spaces'],
  'kc.op.e.code_taken': ['这个编号是别的库存品的', 'The code is another stock item’s'],
  'kc.op.e.code_differs': ['这个库存品已经有别的编号', 'The stock item has another code'],
  'kc.rs.e.stock_code': ['没有这个编号的库存品', 'No stock item has this code'],
  'kc.rs.e.stock_code_name': ['这个编号的库存品不叫这个名字', 'The stock item of this code has another name'],
  // the list of the stock item cell
  'kc.gm.mine': ['这家供应的', 'This supplier’s'],
  'kc.gm.recent': ['最近用过', 'Used lately'],
  'kc.gm.new': ['新建库存品“{q}”', 'New stock item “{q}”'],
  'kc.gm.keys': ['F7 一次选很多样 · Ctrl+V 从 Excel 粘贴 · Alt+N 新建库存品', 'F7 pick many · Ctrl+V paste from Excel · Alt+N new stock item'],
  // F7
  'kc.gm.pick': ['一次选很多样', 'Pick many'],
  'kc.gm.pick_btn': ['批量选（F7）', 'Pick many (F7)'],
  'kc.gm.p.all': ['全部', 'All'],
  'kc.gm.p.par': ['设了标准量的', 'With a usual level'],
  'kc.gm.p.find': ['搜名称、编号、拼音首字母', 'Find by name, code or initials'],
  'kc.gm.p.have': ['现有', 'In stock'],
  'kc.gm.p.par_col': ['标准量', 'Usual'],
  'kc.gm.p.way': ['在途', 'On the way'],
  'kc.gm.p.qty': ['数量', 'Qty'],
  'kc.gm.p.fill': ['按标准量补齐', 'Fill up to the usual level'],
  'kc.gm.p.fill_hint': ['补齐 = 标准量 − 现有 − 在途，按进货单位往上取整', 'Fill = usual − in stock − on the way, rounded up to the buying unit'],
  'kc.gm.p.in': ['带入表格（{n} 样）', 'Put in the grid ({n})'],
  'kc.gm.p.none': ['没有这样的库存品', 'No stock item like that'],
  'kc.gm.p.added': ['已经在表格里的，数量加上去', 'Those already in the grid get the quantity added'],
  // pasted
  'kc.gm.paste': ['粘贴进来的 {n} 行', '{n} rows pasted'],
  'kc.gm.paste_hint': ['红色的没对上库存品，选好或去掉才能带入；手选的下次自动对上。', 'Red rows found no stock item: pick one or drop the row. What you pick is remembered.'],
  'kc.gm.paste_name': ['粘贴的名称', 'Name pasted'],
  'kc.gm.paste_pick': ['选库存品', 'Pick a stock item'],
  'kc.gm.paste_in': ['带入表格', 'Put in the grid'],
  'kc.gm.paste_drop': ['去掉', 'Drop'],
  'kc.gm.paste_none': ['没认出能用的行：每行要有名称、编号或条码', 'No row to use: each row needs a name, code or barcode'],
  'kc.gm.m.remembered': ['上次这样对的', 'As last time'],
  'kc.gm.m.name': ['名称一样', 'Same name'],
  'kc.gm.m.code': ['编号', 'Code'],
  'kc.gm.m.barcode': ['条码', 'Barcode'],
  'kc.gm.m.hand': ['手选', 'Picked'],
  // copied out
  'kc.gm.copy': ['复制成表格', 'Copy as a table'],
  'kc.gm.copied': ['复制好了，可以贴到 Excel 或发给供应商', 'Copied: paste it into Excel or send it to the supplier'],
  // a draft
  'kc.gm.draft': ['有一张没交的草稿（{time}）', 'A draft not sent ({time})'],
  'kc.gm.draft_on': ['接着填', 'Go on with it'],
  'kc.gm.draft_drop': ['不要了', 'Drop it'],
  'kc.gm.draft_kept': ['没交的会存在这台电脑上', 'Kept on this computer until sent'],
  // the row's stock item
  'kc.gm.r.way': ['在途', 'On the way'],
  'kc.gm.r.prices': ['最近三次进价', 'Last three prices'],
  // the order, return and waste grids (§14.6)
  'kc.gd.col.par': ['标准量', 'Usual'],
  'kc.gd.col.have': ['现有', 'In stock'],
  'kc.gd.col.way': ['在途', 'On the way'],
  'kc.gd.col.order': ['订多少', 'Order'],
  'kc.gd.col.est': ['估价', 'Est. price'],
  'kc.gd.col.back': ['退多少', 'Back'],
  'kc.gd.col.bill': ['供应商认', 'Taken off'],
  'kc.gd.col.waste': ['报多少', 'Wasted'],
  'kc.gd.col.cost': ['成本', 'Cost'],
  'kc.gd.col.batch': ['批次到期', 'Batch expires'],
  'kc.gd.w.noqty': ['第 {row} 行 {name}：数量没填', 'Row {row} {name}: no quantity'],
  'kc.gd.w.twice': ['第 {row} 行 {name}：写了两次', 'Row {row} {name}: written twice'],
  'kc.gd.w.more': ['第 {row} 行 {name}：比现有的多', 'Row {row} {name}: more than in stock'],
  'kc.gd.w.reason': ['还没选原因', 'No reason picked yet'],
  'kc.gd.w.photo': ['这个原因要拍照', 'This reason needs a photo'],
  'kc.gd.w.wait': ['超过本店上限，要等经理批', 'Over the store\'s line: waits for a manager'],
  'kc.gd.max': ['一张最多 {n} 行', 'At most {n} rows on one'],
})
