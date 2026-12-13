// A supplier's note photographed at a receipt (供应商票据拍照识别,
// docs/INVOICE_SCAN_DESIGN.md v0.2): taken on a phone (up to 3 pages), read
// on the server (10–20 seconds; one may go away and come back), the receipt
// filled from it; what is to be looked at is marked (look) and each is
// looked at before the goods are taken in. Quantities in thousandths, money
// in cents.
import { blob } from './api'
import { extend } from './i18n'

// what is to be looked at on a line (§6.2)
export type NoteLook = 'choose' | 'pick' | 'unit' | 'num' | 'noprice'
  // not on the order the note is taken in against (§8): taken or not
  | 'extra'

// a line of a note: qty thousandths of the note's unit (unit_text) at price
// cents for one, amount the line's on the note; put to a stock item (match)
// and so many (unit_qty) of a unit of it (unit_id null: the base unit; ratio
// thousandths of it in one of the note's unit); where it is on the photos
// (page from 1, top and bottom fractions of the height)
export interface NoteLine {
  name: string; unit_text: string; qty: number; price: number | null; amount: number | null; gift: boolean
  stock_item_id: number; unit_id: number | null; ratio: number; unit_qty: number
  match: '' | 'remembered' | 'name' | 'model'; unit_how: 'remembered' | 'same' | 'standard' | 'none' | 'ask'
  look: NoteLook[]; why?: 'sum' | 'blank' | 'fixed' | 'many'; page: number; top: number; bottom: number
}
// an order of the note's supplier waiting for goods, due by today (§8)
export interface NoteOrder { id: number; no: string; due_on: string }
// a receipt the note may be the same as; may: one may say it is another (owners and managers)
export interface NoteDup { doc_id: number; no: string; at: string; by: string; total: number; may: boolean }
export interface StockNote {
  id: number; status: 'reading' | 'ready' | 'failed' | 'used' | 'dropped'; failed?: string; created_at: string; by: string; pages: number[]
  supplier_id: number | null; supplier: string; phone: string; no: string; date: string; total: number | null
  fee: number; discount: number; tax: number; tax_in: boolean; deposit: number; prev: number; paid: boolean
  lines: NoteLine[]; look: number; doc_id?: number; doc_no?: string; dup?: NoteDup; twin?: NoteDup; order?: NoteOrder; left: number
}

// the largest a photo of a note may be sent at (the server takes up to 600 KB)
export const NOTE_PHOTO_BYTES = 590_000
export const NOTE_PHOTO_SIDE = 2576
export const NOTE_PAGES = 3

// a page of a note, fetched once a page (it needs the session)
const pics = new Map<string, Promise<string>>()
export function notePic(base: string, id: number): Promise<string> {
  const k = `${base}/stock/photos/${id}`
  let p = pics.get(k)
  if (!p) {
    p = blob(k)
    p.catch(() => pics.delete(k))
    pics.set(k, p)
  }
  return p
}

extend({
  // taking it (效果图 02)
  'kc.nt.shoot': ['拍票据', 'Photograph the note'],
  'kc.nt.shoot_hint': ['送货单、发票、收据都行，认好了自动填，你看一下就能入库', 'A delivery note, invoice or receipt: it is filled in for you to look over, then take the goods in'],
  'kc.nt.album': ['从相册选', 'From the album'],
  'kc.nt.more': ['再拍一页', 'One more page'],
  'kc.nt.max': ['一张票据最多 3 页', 'A note is up to 3 pages'],
  'kc.nt.go': ['开始认', 'Read it'],
  'kc.nt.reading': ['正在认票据… {s} 秒', 'Reading the note… {s} s'],
  'kc.nt.reading_tip': ['一般 10–20 秒。趁这会儿先点一下数；走开也没事，回到收货页接着看', 'Usually 10–20 seconds. Count the goods meanwhile; you may leave and come back to it here'],
  'kc.nt.ready': ['{name}的票据认好了', 'The note from {name} is read'],
  'kc.nt.ready_any': ['票据认好了', 'A note is read'],
  'kc.nt.look_n': ['{n} 行要看', '{n} lines to look at'],
  'kc.nt.look_none': ['都对上了', 'All matched'],
  'kc.nt.resume': ['接着看', 'Go on'],
  'kc.nt.waiting': ['票据正在认，等一下', 'A note is being read'],
  'kc.nt.drop': ['不要了', 'Drop it'],
  'kc.nt.drop_ask': ['这张票据不用了？', 'Drop this note?'],
  'kc.nt.by_hand': ['手填', 'Fill in by hand'],
  'kc.nt.f.unreadable': ['看不清，请靠近一点、光线亮一点重拍', 'Too hard to read: take it again closer, in better light'],
  'kc.nt.f.not_invoice': ['这张不像供应商的票据，请重拍', 'This does not look like a supplier’s note: take it again'],
  'kc.nt.f.service': ['现在认不了，请照着照片手填', 'It cannot be read now: fill it in from the photo'],
  'kc.nt.f.refused': ['这张认不了，请照着照片手填', 'This one cannot be read: fill it in from the photo'],
  'kc.nt.f.off': ['票据识别没有打开，请照着照片手填', 'Reading notes is not on: fill it in from the photo'],
  // looking at it (效果图 03、04)
  'kc.nt.no': ['票据单号', 'Note number'],
  'kc.nt.printed': ['票据上写的是“{name}”：请选供应商，没有就照写', 'The note says “{name}”: choose the supplier, or write it as it is'],
  'kc.nt.on_note': ['票据上：{name} · {qty} {unit}', 'On the note: {name} · {qty} {unit}'],
  'kc.nt.l.choose': ['选库存品：票据上是“{name}”', 'Choose the stock item: the note says “{name}”'],
  'kc.nt.l.pick': ['是不是{item}？', 'Is it {item}?'],
  'kc.nt.l.unit': ['单位：票据上写“{unit}”', 'Unit: the note says “{unit}”'],
  'kc.nt.l.unit_q': ['1 {unit} =', '1 {unit} ='],
  'kc.nt.l.num.sum': ['数字：数量 × 单价和小计对不上', 'Numbers: quantity × price is not the line’s amount'],
  'kc.nt.l.num.blank': ['数字：有数没认出来', 'Numbers: a number could not be read'],
  'kc.nt.l.num.fixed': ['数字：票据上改过或划过', 'Numbers: changed or crossed on the note'],
  'kc.nt.l.num.many': ['数字：比这家平时多很多，看看是不是认错了', 'Numbers: far more than usual from this supplier: check it'],
  'kc.nt.l.noprice': ['没写价钱：先填了这家上次的价', 'No price on the note: this supplier’s last price is filled in'],
  'kc.nt.l.noprice_none': ['没写价钱：请填单价', 'No price on the note: fill in the price'],
  'kc.nt.ok_pick': ['是{item}', 'It is {item}'],
  'kc.nt.ok': ['看过了，对', 'Looked at: right'],
  'kc.nt.seen': ['看过了', 'Looked at'],
  'kc.nt.skip': ['这行不入库', 'Leave this line out'],
  'kc.nt.skipped': ['不入库：{name}', 'Left out: {name}'],
  'kc.nt.unskip': ['还是入库', 'Take it in'],
  'kc.nt.ok_n': ['没问题的 {n} 行', '{n} lines with nothing to look at'],
  'kc.nt.post_left': ['还有 {n} 行要看', '{n} lines still to look at'],
  'kc.nt.post': ['确认入库', 'Take the goods in'],
  'kc.nt.page': ['第 {n} 页', 'Page {n}'],
  'kc.nt.close': ['关上', 'Close'],
  'kc.nt.not_this': ['不用这张票据', 'Do not use this note'],
  'kc.nt.remember': ['入库后记住这家的叫法和单位，下次直接认', 'Once taken in, this supplier’s names and units are remembered for the next note'],
  // the totals (效果图 05)
  'kc.nt.t.lines': ['各行', 'The lines'],
  'kc.nt.t.fee': ['运费（进货杂费）', 'Delivery (purchase fees)'],
  'kc.nt.t.discount': ['整单优惠，摊进各行', 'Whole-note discount, shared into the lines'],
  'kc.nt.t.tax': ['价外税，摊进各行', 'Tax added, shared into the lines'],
  'kc.nt.t.sum': ['合计 {amount}', 'Total {amount}'],
  'kc.nt.t.same': ['✓ 和票据一样', '✓ Same as the note'],
  'kc.nt.t.off': ['票据合计 {amount}，差 {diff}', 'The note says {amount}: {diff} off'],
  'kc.nt.t.deposit': ['押金 {amount} 不入库', 'Deposit {amount}: not taken in'],
  'kc.nt.t.prev': ['上期欠款 {amount} 不入库', 'Earlier balance {amount}: not taken in'],
  'kc.nt.t.ask': ['合计和票据差 {diff}，还是入库？', 'The total is {diff} off the note’s. Take the goods in anyway?'],
  'kc.nt.t.big': ['优惠比各行加起来还多，请看一下', 'The discount is more than the lines: check it'],
  // the same note twice (§7.4)
  'kc.nt.dup': ['这张 {at} {by} 已经入过库：{no} {amount}', 'This note was taken in at {at} by {by}: {no} {amount}'],
  'kc.nt.dup_go': ['不是同一张，继续', 'Not the same note: go on'],
  'kc.nt.dup_mgr': ['真是另一张的话，请店主或经理来点', 'If it really is another note, ask an owner or manager'],
  'kc.nt.twin': ['{at} {by} 入过一张同一家、合计一样的：{no}，看看是不是同一张', '{by} took in one of the same supplier and total at {at}: {no}. The same note?'],
  // against an order (§8, 效果图 06)
  'kc.nt.o.tip': ['票据上的数已经填进“收到”，你点一下货，对得上就不用改', 'What the note says came is filled in: count the goods, and change nothing if they agree'],
  'kc.nt.o.count': ['点一下是不是 {n} {unit}', 'Count: is it {n} {unit}?'],
  'kc.nt.o.missing': ['票据上没有', 'Not on the note'],
  'kc.nt.l.extra': ['订货单上没有：收下还是不要？', 'Not on the order: take it or not?'],
  'kc.nt.o.take': ['收下', 'Take it'],
  'kc.nt.o.leave': ['不要', 'Do not take it'],
  'kc.nt.o.extra_n': ['没订的，收下 {n} 样', '{n} not ordered, taken'],
  'kc.nt.o.ask': ['{name}有一张订货单 {no} 没到齐，按它收吗？', '{name} has an order {no} not all come: take the goods in against it?'],
  'kc.nt.o.yes': ['按订货单收', 'Against the order'],
  'kc.nt.o.no': ['不按', 'No'],
  'kc.nt.o.gone': ['这张订货单已经收完或关掉了', 'That order is taken in or closed already'],
  'kc.err.NOTE_OFF': ['票据识别没有打开', 'Reading notes is not on'],
  'kc.err.NOTE_LIMIT': ['今天认票据的次数用完了，请照着照片手填', 'No more notes may be read today: fill it in from the photo'],
  'kc.err.NOTE_USED': ['这张票据已经入过库了', 'This note was taken in already'],
  'kc.err.NOTE_DUPLICATE': ['这张票据已经入过库了：{no}', 'This note was taken in already: {no}'],
  'kc.err.NOTE_ADJUST': ['整单优惠比各行加起来还多，请看一下', 'The whole-note discount is more than the lines: check it'],
})
