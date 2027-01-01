// The grid on a computer, its tools (docs/INVENTORY_FORM_DESIGN.md §14.4–
// 14.5, the second batch): a stock item's own code, picking many at once
// (F7), rows pasted from Excel, a new stock item from the grid (Alt+N), the
// grid copied out as a table, a document not sent kept on this computer,
// and what the row's stock item has on the way and its last prices.
import { ApiError } from './api'
import { extend, t } from './i18n'
import type { InvoiceLine } from './stockTools'

// ---- a document not sent, kept on this computer (Q30) ----
// key: the kind of document, the store and which one (an order's id, 0 none)
// idem: the Idempotency-Key it was (or would have been) sent with. A
// document sent whose answer was lost is still kept here: taken up again it
// goes with the same key, so the server gives back the one it has and does
// not take the goods in (or pay) a second time (review 5b80f72 F05a-5).
export interface Draft<T> { at: number; data: T; idem?: string }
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
export function saveDraft<T>(kind: string, branch: number | string, ref: number | string, data: T, idem?: string) {
  try { localStorage.setItem(draftKey(kind, branch, ref), JSON.stringify({ at: Date.now(), data, idem })) } catch { /* full or off */ }
}
export function clearDraft(kind: string, branch: number | string, ref: number | string) {
  try { localStorage.removeItem(draftKey(kind, branch, ref)) } catch { /* off */ }
}

// sentBefore: the server has another document under this form's key (409
// STOCK_DOC_SENT): it went in once, its answer was lost, and what is on the
// page now is not what was sent then. The words to say so, naming that
// document; '' for any other error. The same goods with other photos, another
// payment or template (a draft has none of those) is said to be just that,
// not "something else"; the same goods at another price, given for nothing,
// refused at the door or thrown away for another reason are in the books as
// they were sent then, and that has to be put right there (review bea0966
// B01…B08-1: it said there was nothing more to send, and the price changed
// went nowhere). Pressed again, the form asks (sendAgain) and only
// then takes a new key and sends what is on the page as a new document: a
// second press alone booked the same goods twice (review d70f746
// F05a+F05b-11). The server used
// to answer with the old document and the page said "已入库" of goods that
// were in no book (review 21f1e0c F05a+F05b-3). One voided since (撤销,
// 撤回, turned down) is in no book: that is said, whether or not anything was
// changed, and the form takes a new key at once (sentGone); corrected since
// (更正), the receipt standing for it is named (review 1184f67 F05a-4). A
// return (TG-) is neither corrected nor voided: what may be done about its
// amount is a move written in the supplier's book (F05a-5 there).
export function sentBefore(e: unknown, kind?: 'return'): string {
  if (!(e instanceof ApiError) || e.code !== 'STOCK_DOC_SENT') return ''
  const at = new Date(String(e.details?.at ?? ''))
  const when = Number.isNaN(at.getTime()) ? '' : at.toLocaleString([], { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })
  return t(e.details?.voided ? e.details.now_no ? 'kc.gm.sent_fixed' : 'kc.gm.sent_voided'
    : !e.details?.same_goods ? 'kc.gm.sent_before' : e.details.same_books !== false ? 'kc.gm.sent_same' : kind === 'return' ? 'kc.gm.sent_bill' : 'kc.gm.sent_price',
  { no: String(e.details?.no ?? ''), at: when, now: String(e.details?.now_no ?? '') })
}
// it went in and was voided since: nothing of it is in the books, so what is
// on the page goes as a new document when pressed again, with nothing to confirm
export const sentGone = (e: unknown) => e instanceof ApiError && !!e.details?.voided && !e.details.now_no
// asked before what was sent once goes as another document
export const sendAgain = (no: string) => confirm(t('kc.gm.send_new', { no }))
// all of it is in the books: the draft kept of it is of no more use
export const sentSame = (e: unknown) => e instanceof ApiError && !!e.details?.same_goods && e.details.same_books !== false
export const sentNo = (e: unknown) => e instanceof ApiError ? String(e.details?.now_no ?? e.details?.no ?? '') : ''

// ---- what the server says of the row's stock item (GET …/stock/items/:id/buying) ----
export interface BuyingPrice { doc_no: string; at: string; supplier: string; unit_name: string; unit_qty: number; price: number }
export interface ItemBuying { on_way: number; prices: BuyingPrice[]; costs: boolean }

// a pasted row put to a stock item: how (remembered, name, code, barcode; hand: by a person)
export type PasteMatch = InvoiceLine['match'] | 'hand'

extend({
  'kc.gm.code': ['编号', 'Code'],
  'kc.gm.sent_before': ['这张单之前已经交过一次，记成了 {no}（{at}），只是那次的回应没收到。现在页面上的内容和那张不一样，这次没有交。请先到单据里看一下 {no}；现在的内容确实是另一张的话，再点一次，确认以后按新的一张交',
    'This was sent once before and is in the books as {no} ({at}); only its answer never arrived. What is on the page now is not what was sent then, so nothing was sent this time. Look at {no} among the documents first; if this really is another one, press again and confirm, and it goes as a new document'],
  'kc.gm.sent_same': ['这张单之前已经交过一次，记成了 {no}（{at}），只是那次的回应没收到。商品和数量和那张一样，不用再交；照片、付款或备注要改，请到 {no} 里看',
    'This was sent once before and is in the books as {no} ({at}); only its answer never arrived. The goods and quantities are the same, so there is nothing more to send; for its photos, payment or note look at {no}'],
  'kc.gm.sent_price': ['这张单之前已经交过一次，记成了 {no}（{at}），只是那次的回应没收到。商品和数量一样，但单价、金额、原因或别的地方和那张不一样：账上还是按 {no} 记的，这次改的没有记上，也不要再交一张。请到 {no} 里更正，或撤销了重记',
    'This was sent once before and is in the books as {no} ({at}); only its answer never arrived. The goods and quantities are the same, but a price, an amount, the reason or something else is not: the books have it as {no} says, the change is not in them, and it should not go in as another document. Correct {no}, or void it and enter it again'],
  'kc.gm.sent_bill': ['这张退货单之前已经交过一次，记成了 {no}（{at}），只是那次的回应没收到。商品和数量一样，但供应商认的金额、原因或别的地方和那张不一样：账上还是按 {no} 记的，这次改的没有记上，也不要再交一张。退货单交了不能改：供应商多认了的，到“供应商”里给这家记一笔折让；少认了的，下次收这家的货时把差额写进杂费',
    'This return was sent once before and is in the books as {no} ({at}); only its answer never arrived. The goods and quantities are the same, but what the supplier takes off, the reason or something else is not: the books have it as {no} says, the change is not in them, and it should not go in as another document. A return sent cannot be changed: if the supplier takes off more, write the difference as a discount under Suppliers; if it takes off less, put the difference into the fees the next time goods of this supplier come in'],
  'kc.gm.sent_voided': ['这张单之前已经交过一次，记成了 {no}（{at}），后来撤销了（或没有批准），现在账上没有这一笔。这次还没有交：页面上的内容要记的话，再点一次就按新的一张记',
    'This was sent once before as {no} ({at}) and has been voided since (or was turned down): the books have nothing of it. Nothing was sent this time. To book what is on the page, press again and it goes as a new document'],
  'kc.gm.sent_fixed': ['这张单之前已经交过一次，记成了 {no}（{at}），后来更正成了 {now}，账上按 {now} 记着。这次没有交。请先到单据里看一下 {now}；现在的内容确实是另一批货的话，再点一次，确认以后按新的一张交',
    'This was sent once before as {no} ({at}) and was corrected to {now} since: the books have it as {now} says. Nothing was sent this time. Look at {now} among the documents first; if what is on the page really is other goods, press again and confirm, and it goes as a new document'],
  'kc.gm.send_new': ['{no} 已经记过一张了。现在页面上的确实是另一批货，要按新的一张再记一次吗？', '{no} is in the books already. Is what is on the page really other goods, to be booked as a new document?'],
  'kc.gm.code_ph': ['可不填，如 R001', 'Optional, like R001'],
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
  'kc.gm.over': ['这张单最多 {max} 行，有 {n} 行放不下、没有带进来：先交这一张，剩下的另开一张', 'One document holds {max} rows: {n} did not fit and were left out. Send this one, then put the rest on another'],
  'kc.gm.paste_cut': ['一次最多粘贴 {max} 行，后面 {n} 行没有读进来：分几次粘贴', 'A paste takes {max} rows at a time: the last {n} were not read. Paste them in several goes'],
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
  // the transfer and count grids (§14.6)
  'kc.gd.col.mine': ['本店现有', 'Here'],
  'kc.gd.col.send': ['发出', 'Send'],
  'kc.gd.col.lost': ['少了', 'Short'],
  'kc.gd.col.place': ['位置', 'Place'],
  'kc.gd.col.packs': ['包装单位数', 'Packs'],
  'kc.gd.col.packs2': ['小包装', 'Small packs'],
  'kc.gd.col.loose': ['零头', 'Loose'],
  'kc.gd.col.sum': ['合计', 'Total'],
  'kc.gd.col.book': ['账面', 'Book'],
  'kc.gd.col.diff': ['差', 'Off by'],
  'kc.gd.counted': ['盘了 {n} / {all} 行', '{n} of {all} counted'],
  'kc.gd.w.over': ['第 {row} 行 {name}：比发出的多', 'Row {row} {name}: more than was sent'],
  'kc.gd.w.uncounted': ['第 {row} 行 {name}：还没盘', 'Row {row} {name}: not counted yet'],
  'kc.gd.w.left': ['还有 {n} 行没盘', '{n} more not counted'],
  'kc.gd.w.diff': ['第 {row} 行 {name}：差 {q}', 'Row {row} {name}: off by {q}'],
  // the columns each person keeps, printing (Q29)
  'kc.gd.cols': ['列设置', 'Columns'],
  'kc.gd.cols_title': ['显示哪些列', 'Columns to show'],
  'kc.gd.cols_must': ['必有', 'Always'],
  'kc.gd.cols_up': ['上移', 'Up'],
  'kc.gd.cols_down': ['下移', 'Down'],
  'kc.gd.cols_reset': ['恢复默认', 'Back to default'],
  'kc.gd.cols_done': ['好了', 'Done'],
  'kc.gd.cols_hint': ['拖表头右边可以调宽度；按人存在这台电脑上', 'Drag a heading’s edge to widen it; kept for you on this computer'],
  'kc.gd.print': ['打印', 'Print'],
  'kc.gd.printed': ['打印时间 {time}', 'Printed {time}'],
  'kc.gd.sign.deliver': ['送货人', 'Delivered by'],
  'kc.gd.sign.receive': ['收货人', 'Received by'],
  'kc.gd.sign.handle': ['经手人', 'Handled by'],
  'kc.gd.sign.order': ['下单人', 'Ordered by'],
  'kc.gd.sign.check': ['审核', 'Checked by'],
  'kc.gd.sign.supplier': ['供应商签收', 'Supplier signs'],
  'kc.gd.sign.waste': ['报损人', 'Written off by'],
  'kc.gd.sign.send': ['发货人', 'Sent by'],
  'kc.gd.sign.count': ['盘点人', 'Counted by'],
  'kc.gd.sign.recheck': ['复核人', 'Rechecked by'],
})
