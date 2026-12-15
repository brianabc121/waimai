// 店员申请退货 (docs/INVENTORY_FORM_DESIGN.md §11, Q13): someone at work
// ticked 申请退货 picks a goods-in of the last 7 days, the line, how many, why,
// photos (a must) and a note; whoever may decide it (确认店员的退货申请,
// managers by default) sends it back to the supplier, writes it off, or says no.
import { extend } from './i18n'

export type AskStatus = 'pending' | 'returned' | 'wasted' | 'rejected'
export interface ReturnAsk {
  id: number; receipt_id: number; receipt_no: string; receipt_at: string; line_id: number
  supplier_id: number; supplier: string; stock_item_id: number; name: string; unit: string
  unit_id: number | null; unit_name: string
  // so many of the line's unit (thousandths), in base thousandths; how many came on the line
  unit_qty: number; qty: number; got: number
  reason: string; note: string; photos: number[]; status: AskStatus; by: string; mine: boolean; at: string
  decided_by?: string; decided_at?: string; reject_note?: string
  doc_id?: number; doc_no?: string; doc_status?: string
  // what the supplier takes it back at unless changed (who may see costs)
  bill?: number
}
export interface AskReceiptLine { id: number; stock_item_id: number; name: string; unit_name: string; unit_qty: number; left: number }
export interface AskReceipt { id: number; no: string; supplier: string; at: string; lines: AskReceiptLine[] }
export interface ReturnAskList { asks: ReturnAsk[]; receipts?: AskReceipt[]; pending: number }

export const ASK_REASONS = ['broken', 'wrong', 'expired', 'quality', 'other']

extend({
  // the workbench
  'kc.ra.ask': ['申请退货', 'Ask to send back'],
  'kc.ra.ask_sub': ['收到坏的、发错的，拍照交给店主', 'Came bad or wrong? Photos for the owner'],
  'kc.ra.title': ['申请退货', 'Ask to send goods back'],
  'kc.ra.pick_receipt': ['哪次收的（最近 7 天）', 'Which goods-in (last 7 days)'],
  'kc.ra.no_receipts': ['最近 7 天没有从供应商收的货', 'Nothing came from a supplier in the last 7 days'],
  'kc.ra.pick_line': ['哪一样', 'Which item'],
  'kc.ra.came': ['收了 {qty}', 'Came: {qty}'],
  'kc.ra.left': ['还能申请 {qty}', 'Up to {qty}'],
  'kc.ra.none_left': ['都申请过了', 'All asked already'],
  'kc.ra.qty': ['退几个', 'How many'],
  'kc.ra.more': ['最多 {qty}', 'At most {qty}'],
  'kc.ra.reason': ['原因', 'Why'],
  'kc.ra.photo': ['拍照（必须）', 'Photos (a must)'],
  'kc.ra.note': ['说明', 'Note'],
  'kc.ra.send': ['交给店主', 'Send to the owner'],
  'kc.ra.sent': ['已交给店主，等确认', 'Sent; waiting for a decision'],
  'kc.ra.need_photo': ['先拍一张照片', 'Take a photo first'],
  'kc.ra.need_qty': ['写退几个，不能超过还能申请的', 'Write how many, up to what may still be asked'],
  'kc.ra.mine': ['我的退货申请', 'My asks to send back'],
  'kc.ra.st.pending': ['等确认', 'Waiting'],
  'kc.ra.st.returned': ['已退回', 'Sent back'],
  'kc.ra.st.wasted': ['记了报损', 'Written off'],
  'kc.ra.st.rejected': ['没同意', 'Not agreed'],
  'kc.ra.no_by': ['{name}：{note}', '{name}: {note}'],
  // the back office
  'kc.ra.box': ['店员申请 · 等你确认', 'Staff asks · waiting for you'],
  'kc.ra.none': ['没有等你确认的申请', 'No asks waiting'],
  'kc.ra.from': ['{no} · {supplier} · {when}收的', '{no} · {supplier} · came {when}'],
  'kc.ra.by': ['{name} {when}申请', 'Asked by {name} {when}'],
  'kc.ra.back': ['确认退回', 'Send back'],
  'kc.ra.waste': ['不退，记报损', 'Write off instead'],
  'kc.ra.reject': ['驳回', 'Say no'],
  'kc.ra.reject_ph': ['为什么不退（店员看得到）', 'Why not (the staff see it)'],
  'kc.ra.waste_hint': ['申请里的照片会带过去；超过本店报损上限的要等经理批', "The ask's photos go with it; over the store's line it waits for a manager"],
  'kc.ra.done_back': ['已退回供应商：{no}', 'Sent back: {no}'],
  'kc.ra.done_waste': ['已记报损：{no}', 'Written off: {no}'],
  'kc.ra.done_no': ['已驳回', 'Refused'],
  'kc.ra.recent': ['最近处理的', 'Decided lately'],
  'kc.ra.photos_go': ['申请里的 {n} 张照片会一起带上', "The ask's {n} photos go with it"],
  'kc.ra.bill_hint': ['默认 = 数量 × 那张入库单的单价；库存按当时的平均成本出库，两个数不一样时差额算进成本',
    "By default so many at the goods-in's price; the stock goes out at its average cost, and any difference counts as cost"],
  'kc.ra.no_buy': ['你可以确认店员的退货申请；自己开退回单要“进货和付款”权限', 'You may decide the staff’s asks; a return of your own needs “Buying and paying”'],
  'kc.err.RETURN_ASK_MORE': ['超过了这次收的（减去已经申请的）', 'More than came, less what was asked already'],
  'kc.err.RETURN_ASK_CLOSED': ['这张申请已经有人处理了', 'Someone decided this ask already'],
  'kc.err.RETURN_ASK_VOIDED': ['这张入库单已经更正过，这张申请只能驳回，请按新的入库单重新申请', 'The receipt was corrected since; this ask can only be turned down. Ask again on the new receipt'],
})
