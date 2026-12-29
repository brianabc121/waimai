// Buying (docs/INVENTORY_DESIGN.md §9, third batch): suppliers, purchase
// orders and what to order, goods in against an order and their correction,
// returns to a supplier and what the store owes each supplier. Amounts in
// cents; a supplier item's last price in thousandths of a cent per base unit.
import { extend, t } from './i18n'
import { LANGS } from './langs'
import { MILLI, qtyNum, type StockDoc, type StockDocLine } from './stock'
import { ApiError } from './api'
import { rowShown } from './sentRows'

export type Chat = '' | 'whatsapp' | 'wechat' | 'line' | 'telegram' | 'viber'
export const CHATS: Chat[] = ['whatsapp', 'wechat', 'line', 'telegram', 'viber']
export interface SupplierItem {
  stock_item_id: number; item: string; unit: string; code: string; name: string; unit_id: number | null; unit_name: string
  factor: number; min_qty: number; main: boolean; last_price: number | null
}
export interface Supplier {
  id: number; name: string; contact: string; phone: string; phone_ext?: string; chat: Chat; chat_id: string; lang: string
  terms: 'cash' | 'month'; terms_days: number; deliver_days: number; order_before: string; min_amount: number; note: string
  market: boolean; archived?: boolean; next_delivery?: string; due?: number; items: SupplierItem[]
  // what is owed by when (月结): late, due within 3 days, the first open receipt's day
  due_soon?: number; due_late?: number; due_on?: string
}
export interface SuggestLine {
  stock_item_id: number; name: string; unit: string; unit_id: number | null; unit_name: string; unit_qty: number
  book: number; transit: number; target: number; status: string; amount: number | null
}
export interface SuggestGroup { supplier: Supplier | null; next_delivery?: string; lines: SuggestLine[]; amount: number | null; short?: boolean }
export interface SupplierEntry {
  at: string; kind: string; amount: number; balance: number; doc_id?: number; doc_no?: string
  move_id?: number; move_kind?: MoveKind; way?: PayWay; ref?: string; note: string; by: string
  // a receipt: what of it was short, refused or something else (§7)
  off?: EntryOff[]
}
export interface EntryOff { name: string; unit: string; short?: number; rejected?: number; reason?: string; sub_for?: string }
// paying a supplier (third batch, second part): from the drawer, by transfer,
// or the owner's own money; money given back; a discount
export type MoveKind = 'pay' | 'refund' | 'discount'
export type PayWay = 'cash' | 'bank' | 'owner'
export const PAY_WAYS: PayWay[] = ['cash', 'bank', 'owner']
export interface SupplierMove {
  id: number; supplier_id: number; kind: MoveKind; amount: number; currency: string; way: PayWay | ''; ref: string; note: string
  doc_no?: string; doc_nos: string[]; photos: number[]; by: string; at: string; undone_at?: string; undone_by?: string; may_undo: boolean
}
// a receipt not paid off yet: the newest are paid first
export interface SupplierBill { doc_id: number; no: string; at: string; amount: number; open: number; due_on: string; late: boolean; soon: boolean }
export interface SupplierBook { supplier: Supplier; due: number; bills: SupplierBill[]; moves: SupplierMove[]; entries: SupplierEntry[] }
export interface SupplierStatement {
  supplier: Supplier; from: string; to: string; opening: number; closing: number; entries: SupplierEntry[]
  bought: number; back: number; off: number; paid: number
}
export interface BuyPerson { user_id: number; name: string; role: string }
export interface StaffPurchase { id: number; no: string; title: string; vendor: string; name: string; at: string }
// what a book line is: a payment's way shows with it
export function entryKind(e: SupplierEntry): string {
  if (e.move_kind) {
    const k = t('kc.b.d.k.' + e.move_kind)
    if (e.kind === 'supplier_reverse') return t('kc.b.p.undone_k', { what: k })
    return e.way ? `${k} · ${t('kc.b.p.w.' + e.way)}` : k
  }
  return t('kc.b.d.k.' + e.kind)
}

// 菜市场 / 零买 has no name of its own
export const supplierName = (s: { name: string; market?: boolean } | null | undefined) =>
  !s ? t('kc.b.no_supplier') : s.market ? t('kc.b.market') : s.name
export const docSupplier = (d: StockDoc) => d.market ? t('kc.b.market') : d.supplier_name || '—'

// the delivery days, Sunday first as the server counts them (bit 0 = Sunday)
export const WEEKDAYS = [1, 2, 3, 4, 5, 6, 0]
export const dayName = (d: number) => t('kc.b.wd.' + d)
export function daysText(mask: number): string {
  if (!mask || mask === 127) return t('kc.b.every_day')
  return WEEKDAYS.filter(d => mask & (1 << d)).map(dayName).join('、')
}
export function termsText(s: Supplier): string {
  return s.terms === 'month' ? t('kc.b.terms_month_n', { n: s.terms_days }) : t('kc.b.terms_cash')
}
// "12-10 周四"
export function dayText(iso?: string | null): string {
  if (!iso) return ''
  const d = new Date(iso.slice(0, 10) + 'T00:00:00')
  return `${iso.slice(5, 10)} ${dayName(d.getDay())}`
}

// what is left to come of an order line, in its own unit
export function leftOf(l: StockDocLine): number {
  if (!l.qty) return 0
  const got = l.received ?? 0
  if (l.subbed || got >= l.qty) return 0
  return Math.round((l.qty - got) * l.unit_qty / l.qty)
}
export const unitNum = (q: number) => qtyNum(q)
export const factorOf = (l: { qty: number; unit_qty: number }) => l.unit_qty ? Math.round(l.qty * MILLI / l.unit_qty) : MILLI

export const orderPill = (s: string) => s === 'draft' ? 'info' : s === 'sent' ? 'warn' : s === 'partial' ? 'warn' : s === 'done' ? 'ok' : 'bad'
export const LANG_CHOICES = LANGS.map(l => ({ code: l.code, name: l.name }))

extend({
  'kc.n.buy': ['进货', 'Buying'],
  'kc.b.sub': ['向供应商订货、退回供应商；订货建议按预警量和标准量算，一个供应商一张', 'Order from suppliers and send goods back; suggestions follow the alert and par levels, one order per supplier'],
  'kc.b.v.suggest': ['订货建议', 'To order'],
  'kc.b.v.orders': ['订货单', 'Orders'],
  'kc.b.v.returns': ['退回供应商', 'Returns'],
  'kc.b.v.suppliers': ['供应商', 'Suppliers'],
  'kc.b.v.dues': ['欠供应商', 'Owed'],
  'kc.b.market': ['菜市场 / 零买', 'Market / loose buys'],
  'kc.b.market_hint': ['没有固定供应商的东西，现结', 'For what has no supplier of its own; paid on the spot'],
  'kc.b.no_supplier': ['还没定供应商', 'No supplier yet'],
  'kc.b.terms_cash': ['现结', 'Paid on the spot'],
  'kc.b.terms_month': ['月结', 'By the month'],
  'kc.b.terms_month_n': ['月结 {n} 天', 'Monthly, {n} days'],
  'kc.b.every_day': ['每天送', 'Every day'],
  'kc.b.wd.0': ['周日', 'Sun'],
  'kc.b.wd.1': ['周一', 'Mon'],
  'kc.b.wd.2': ['周二', 'Tue'],
  'kc.b.wd.3': ['周三', 'Wed'],
  'kc.b.wd.4': ['周四', 'Thu'],
  'kc.b.wd.5': ['周五', 'Fri'],
  'kc.b.wd.6': ['周六', 'Sat'],
  'kc.b.next': ['下次送货 {day}', 'Next delivery {day}'],
  'kc.b.before': ['{time} 前下单', 'Order by {time}'],
  'kc.b.min': ['起送 {amount}', 'Minimum {amount}'],
  'kc.b.short': ['不够起送金额', 'Below the minimum'],
  // suggestions
  'kc.b.sg.hint': ['建议订 = 标准量 − 账面 − 在途，按进货单位向上取整。数量可以改，不想订的取消勾选。', 'To order = par − book − on the way, rounded up to the buying unit. Change the numbers; untick what you do not want.'],
  'kc.b.sg.none': ['现在没有低于预警的库存品', 'Nothing is below its alert now'],
  'kc.b.sg.col.book': ['账面 + 在途', 'Book + on the way'],
  'kc.b.sg.col.target': ['标准量', 'Par'],
  'kc.b.sg.col.qty': ['建议订', 'To order'],
  'kc.b.sg.col.amount': ['预计', 'About'],
  'kc.b.sg.n': ['{n} 样', '{n} items'],
  'kc.b.sg.make': ['生成订货单', 'Make the order'],
  'kc.b.sg.made': ['{no} 已生成，确认后发给供应商', '{no} made; check it and send it to the supplier'],
  'kc.b.sg.no_sup': ['这些还没定主要供应商：在“供应商”里加上它们，或直接收货', 'These have no main supplier yet: add them under Suppliers, or just take them in'],
  // orders
  'kc.b.o.new': ['新建订货单', 'New order'],
  'kc.b.o.none': ['还没有订货单', 'No orders yet'],
  'kc.b.o.title': ['订货单 {no}', 'Order {no}'],
  'kc.b.o.deliver': ['送货日', 'Delivery day'],
  'kc.b.o.lang': ['语言', 'Language'],
  'kc.b.o.lang_sup': ['（供应商设的）', '(the supplier’s)'],
  'kc.b.o.text': ['发给供应商的文字', 'The text for the supplier'],
  'kc.b.o.copy': ['复制到 WhatsApp / 微信 / LINE', 'Copy for WhatsApp / WeChat / LINE'],
  'kc.b.o.copied': ['已复制', 'Copied'],
  'kc.b.o.copy_again': ['订货单已保存，再点一次“复制”', 'The order is saved: press Copy once more'],
  'kc.b.o.leave_unsaved': ['这张订货单改过还没保存。不存了，打开另一张？', 'This order has changes that are not saved. Leave them and open the other one?'],
  'kc.b.o.text_stale': ['改过还没保存：先保存，文字才会跟着改，再复制给供应商', 'Changed since it was saved: save it first so the text follows, then copy it'],
  'kc.b.o.save': ['保存草稿', 'Save the draft'],
  'kc.b.o.saved': ['已保存', 'Saved'],
  'kc.b.o.send': ['已发出', 'Sent'],
  'kc.b.o.send_hint': ['系统不直接对接供应商：复制文字发过去后点“已发出”，这些数量就算“在途”，订货建议不再重复建议。', 'The system does not reach the supplier: copy the text, send it, then press Sent. The quantities count as on the way and are not suggested again.'],
  'kc.b.o.close': ['剩下的不要了，关闭', 'Close: no more to come'],
  'kc.b.o.close_confirm': ['关闭 {no}？没到的不再算在途', 'Close {no}? What has not come stops counting as on the way'],
  'kc.b.o.drop': ['作废草稿', 'Drop the draft'],
  'kc.b.o.drop_confirm': ['作废草稿 {no}？', 'Drop the draft {no}?'],
  'kc.b.o.receive': ['收货', 'Take in'],
  'kc.b.o.col.ordered': ['订', 'Ordered'],
  'kc.b.o.col.got': ['已到', 'Came'],
  'kc.b.o.col.left': ['还差', 'To come'],
  'kc.b.o.st.draft': ['草稿', 'Draft'],
  'kc.b.o.st.sent': ['已发出', 'Sent'],
  'kc.b.o.st.partial': ['部分到货', 'Partly in'],
  'kc.b.o.st.done': ['到齐', 'All in'],
  'kc.b.o.st.closed': ['已关闭', 'Closed'],
  'kc.b.o.st.voided': ['已作废', 'Dropped'],
  'kc.b.o.need': ['选供应商，至少一行', 'Pick a supplier and add at least one line'],
  'kc.b.o.waiting': ['等着收货的订货单', 'Orders waiting for goods'],
  'kc.b.o.line_n': ['{n} 样', '{n} lines'],
  'kc.b.o.sent_at': ['{when} 发出', 'Sent {when}'],
  // receipts against an order, corrections
  'kc.b.r.title': ['收货 · {name}', 'Goods in · {name}'],
  'kc.b.r.pick': ['选供应商', 'Pick a supplier'],
  'kc.b.r.other': ['其他（写名字）', 'Someone else (type the name)'],
  'kc.b.r.got': ['实收', 'Came'],
  'kc.b.r.rejected': ['拒收', 'Refused'],
  'kc.b.r.short': ['短 {n}', '{n} short'],
  'kc.b.r.sub': ['换成别的', 'Came as something else'],
  'kc.b.r.sub_for': ['替 {name}', 'In place of {name}'],
  'kc.b.r.price_order': ['按订货单', 'As ordered'],
  'kc.b.r.fee': ['进货杂费（运费等，不摊进单价）', 'Delivery and other fees (not in the unit prices)'],
  'kc.b.r.photos': ['送货单 / 发票照片', 'Delivery note or invoice'],
  'kc.b.r.photo_add': ['拍照', 'Take a photo'],
  'kc.b.r.up': ['贵了 {pct}', 'Up {pct}'],
  'kc.b.r.fix': ['更正', 'Correct'],
  'kc.b.r.fix_title': ['更正 {no}', 'Correct {no}'],
  'kc.b.r.fix_hint': ['按实际的重新填一遍：原单冲掉、按新的再入一次，原单不改。7 天内可以更正。', 'Fill it in as it really was: the old one is reversed and this goes in again; the old one stays as it was. Possible for 7 days.'],
  'kc.b.r.fixed': ['{no} 已更正为 {new}', '{no} is corrected by {new}'],
  'kc.b.r.corrects': ['更正 {no}', 'Corrects {no}'],
  'kc.b.r.corrected': ['已被 {no} 更正', 'Corrected by {no}'],
  'kc.b.r.from_order': ['来源 订货单 {no}', 'From order {no}'],
  'kc.b.r.fee_name': ['进货杂费', 'Fees'],
  'kc.b.r.fix_until': ['{when} 前可以更正', 'Can be corrected until {when}'],
  // returns
  'kc.b.t.new': ['退回供应商', 'Send back'],
  'kc.b.t.none': ['还没有退回供应商的', 'Nothing sent back yet'],
  'kc.b.t.bill': ['供应商认的金额', 'What the supplier takes off'],
  'kc.b.t.bill_hint': ['默认这件东西从这个供应商最近一次的进价；库存按当时的平均成本出库，两个数不一样时差额算进成本', 'By default the last price paid this supplier; the stock goes out at its average cost, and any difference counts as cost'],
  'kc.b.t.reason': ['原因', 'Why'],
  'kc.b.t.r.broken': ['坏了', 'Damaged'],
  'kc.b.t.r.wrong': ['发错了', 'Wrong goods'],
  'kc.b.t.r.expired': ['过期', 'Expired'],
  'kc.b.t.r.quality': ['质量不好', 'Poor quality'],
  'kc.b.t.r.other': ['其他', 'Other'],
  'kc.b.t.post': ['确认退回', 'Send back'],
  'kc.b.t.posted': ['{no} 已退回', '{no} sent back'],
  'kc.b.t.need': ['选供应商，至少一行，每行选库存品、填数量', 'Pick a supplier and add at least one line with a stock item and a quantity'],
  'kc.b.t.back_zero': ['当场退钱的金额不能填 0：供应商没退钱就取消勾选“当场退钱”，全额退就把金额留空', 'The money given back cannot be 0: untick it if the supplier gave nothing back, or leave the amount blank for all of it'],
  // suppliers
  'kc.b.s.new': ['新建供应商', 'New supplier'],
  'kc.b.s.edit': ['改供应商', 'Edit supplier'],
  'kc.b.s.name': ['名字', 'Name'],
  'kc.b.s.contact': ['联系人', 'Contact'],
  'kc.b.s.phone': ['电话', 'Phone'],
  'kc.b.s.chat': ['聊天软件', 'Chat app'],
  'kc.b.s.chat_none': ['不用', 'None'],
  'kc.b.s.chat.whatsapp': ['WhatsApp', 'WhatsApp'],
  'kc.b.s.chat.wechat': ['微信', 'WeChat'],
  'kc.b.s.chat.line': ['LINE', 'LINE'],
  'kc.b.s.chat.telegram': ['Telegram', 'Telegram'],
  'kc.b.s.chat.viber': ['Viber', 'Viber'],
  'kc.b.s.chat_id': ['账号或号码', 'Account or number'],
  'kc.b.s.lang': ['用哪种语言联系', 'Language to write in'],
  'kc.b.s.lang_same': ['和我一样', 'Same as mine'],
  'kc.b.s.terms': ['怎么结账', 'How you pay'],
  'kc.b.s.terms_days': ['月结几天', 'Days to pay'],
  'kc.b.s.days': ['送货日', 'Delivery days'],
  'kc.b.s.days_hint': ['都不选 = 每天送', 'None ticked: every day'],
  'kc.b.s.before': ['几点前要下单（当天下单第二天到）', 'Order before (for delivery the next day)'],
  'kc.b.s.min': ['起送金额', 'Minimum order'],
  'kc.b.s.note': ['备注', 'Note'],
  'kc.b.s.items': ['供应的东西', 'What they supply'],
  'kc.b.s.items_hint': ['对方的货号和品名会写进订货单；“主要”的供应商才进订货建议', 'Their code and name go on the order; only the main supplier of an item gets its suggestions'],
  'kc.b.s.code': ['货号', 'Code'],
  'kc.b.s.their_name': ['对方的品名', 'Their name'],
  'kc.b.s.min_qty': ['最低起订', 'Least order'],
  'kc.b.s.main': ['主要', 'Main'],
  'kc.b.s.add_item': ['加一样', 'Add an item'],
  'kc.b.s.saved': ['供应商已保存', 'Supplier saved'],
  'kc.b.s.archive': ['不再合作', 'Stop using'],
  'kc.b.s.archive_confirm': ['{name} 不再合作？草稿订货单会作废', 'Stop using {name}? Draft orders are dropped'],
  'kc.b.s.none': ['还没有供应商', 'No suppliers yet'],
  'kc.b.s.items_n': ['{n} 样', '{n} items'],
  'kc.b.s.last': ['上次 {price}', 'Last {price}'],
  // what the store owes
  'kc.b.d.none': ['现在不欠供应商钱', 'Nothing is owed to suppliers'],
  'kc.b.d.book': ['账本', 'Book'],
  'kc.b.d.book_title': ['{name} 的账', 'Account with {name}'],
  'kc.b.d.due': ['欠 {amount}', 'Owed {amount}'],
  'kc.b.d.col.amount': ['金额', 'Amount'],
  'kc.b.d.col.balance': ['欠款', 'Owed'],
  'kc.b.d.k.supplier_bill': ['入库', 'Goods in'],
  'kc.b.d.k.supplier_return': ['退回', 'Sent back'],
  'kc.b.d.k.supplier_reverse': ['更正冲回', 'Corrected'],
  // settings and moves
  'kc.set.price': ['进价提醒', 'Price alert'],
  'kc.set.price_alert': ['比上次进价贵百分之几标黄', 'Mark a price up by this % on the last'],
  'kc.set.price_hint': ['入库后推送给能看进价的人；设 0 不提醒', 'People who may see costs get a push after the goods are in; 0: no alert'],
  'kc.mv.receive_back': ['入库更正冲回', 'Goods in corrected'],
  'kc.mv.supplier_return': ['退回供应商', 'Sent back to supplier'],
  // paying suppliers
  'kc.b.d.k.pay': ['付款', 'Paid'],
  'kc.b.d.k.refund': ['供应商退钱', 'Money back'],
  'kc.b.d.k.discount': ['供应商折让', 'Discount'],
  'kc.b.d.k.supplier_discount': ['供应商折让', 'Discount'],
  'kc.b.d.k.supplier_pay': ['付款', 'Paid'],
  'kc.b.d.k.supplier_refund': ['供应商退钱', 'Money back'],
  'kc.b.p.pay': ['付款', 'Pay'],
  'kc.b.p.refund': ['供应商退钱', 'Money back'],
  'kc.b.p.discount': ['折让', 'Discount'],
  'kc.b.p.statement': ['对账单', 'Statement'],
  'kc.b.p.title.pay': ['付给 {name}', 'Pay {name}'],
  'kc.b.p.title.refund': ['{name} 退钱给店里', '{name} gives money back'],
  'kc.b.p.title.discount': ['{name} 折让', 'Discount from {name}'],
  'kc.b.p.amount': ['金额', 'Amount'],
  'kc.b.p.way': ['怎么付', 'How'],
  'kc.b.p.way_back': ['退到哪', 'Into'],
  'kc.b.p.w.cash': ['钱箱现金', 'Cash from the drawer'],
  'kc.b.p.w.bank': ['转账', 'Transfer'],
  'kc.b.p.w.owner': ['店主自己付', 'The owner’s own money'],
  'kc.b.p.w_hint.cash': ['进对账页钱箱和交班点钞的应有，按付钱这一刻算日子和班次', 'Counts in the drawer on the reconciliation and in the shift count, by the moment paid'],
  'kc.b.p.w_hint.bank': ['GCash、银行转账：填参考号，可以拍截图；不进钱箱', 'GCash or bank: type the reference, add a screenshot; not the drawer'],
  'kc.b.p.w_hint.owner': ['不进钱箱，只记下来', 'Not the drawer; only noted'],
  'kc.b.p.ref': ['参考号', 'Reference'],
  'kc.b.p.note': ['备注', 'Note'],
  // docs/INVENTORY_FORM_DESIGN.md §3 (8), §12: what is photographed when paying is the payment
  'kc.b.p.shot': ['付款截图', 'Payment screenshot'],
  'kc.b.p.shot_back': ['退款截图', 'Refund screenshot'],
  'kc.b.p.bills': ['付的是哪几张入库单', 'The receipts paid'],
  'kc.b.p.bills_hint': ['勾上的合计带进金额，可以改成部分付', 'The ticked add up to the amount; change it to pay part'],
  'kc.b.p.discount_hint': ['供应商同意抹掉的零头、补偿：冲减欠款，进货成本跟着少', 'What the supplier agrees to take off: owed less, and the cost of buying'],
  'kc.b.p.refund_hint': ['多付了、退了货的钱，供应商退回来', 'Paid too much or goods sent back: the supplier gives the money back'],
  'kc.b.p.most': ['最多 {amount}', 'At most {amount}'],
  'kc.b.p.save': ['确认', 'Confirm'],
  'kc.b.p.done.pay': ['已付 {amount}', '{amount} paid'],
  'kc.b.p.done.refund': ['已收回 {amount}', '{amount} back'],
  'kc.b.p.done.discount': ['已折让 {amount}', '{amount} off'],
  'kc.b.p.undo': ['撤销', 'Undo'],
  'kc.b.p.undo_confirm': ['撤销这笔 {amount}？欠款和钱箱都按撤销那一刻改回去', 'Undo {amount}? What is owed and the drawer change back as of now'],
  'kc.b.p.undone': ['已撤销', 'Undone'],
  'kc.b.p.undone_k': ['撤销{what}', '{what} undone'],
  'kc.b.p.undo_hint': ['付错了 7 天内可以撤销，撤销也记一笔', 'Paid wrong? Undo within 7 days; the undoing is noted too'],
  'kc.b.p.moves': ['付款记录', 'Payments'],
  'kc.b.p.open': ['没付清的入库单', 'Receipts not paid off'],
  'kc.b.p.open_none': ['入库单都付清了', 'All receipts paid'],
  'kc.b.p.open_amt': ['未付 {amount}', '{amount} to pay'],
  'kc.b.p.due_on': ['{day} 到期', 'Due {day}'],
  'kc.b.p.late': ['已过期', 'Overdue'],
  'kc.b.p.soon': ['快到期', 'Due soon'],
  'kc.b.p.late_amt': ['过期 {amount}', '{amount} overdue'],
  'kc.b.p.soon_amt': ['3 天内到期 {amount}', '{amount} due in 3 days'],
  'kc.b.p.owes_us': ['供应商欠店里 {amount}', 'The supplier owes the store {amount}'],
  'kc.b.p.on_spot': ['当场付', 'Pay now'],
  'kc.b.p.on_spot_hint': ['现结的收货时就付掉；不付的记欠供应商', 'Paid on the spot as the goods come; unpaid is owed to the supplier'],
  'kc.b.p.refund_now': ['供应商当场退钱', 'The supplier gives the money back now'],
  // the statement
  'kc.b.st.title': ['{name} 对账单', 'Statement · {name}'],
  'kc.b.st.from': ['从', 'From'],
  'kc.b.st.to': ['到', 'To'],
  'kc.b.st.opening': ['期初欠款', 'Owed at the start'],
  'kc.b.st.closing': ['期末欠款', 'Owed at the end'],
  'kc.b.st.bought': ['进货', 'Bought'],
  'kc.b.st.back': ['退回', 'Sent back'],
  'kc.b.st.off': ['折让', 'Discounts'],
  'kc.b.st.paid': ['已付', 'Paid'],
  'kc.b.st.show': ['查看', 'Show'],
  'kc.b.st.copy': ['复制发给供应商', 'Copy for the supplier'],
  'kc.b.st.print': ['打印', 'Print'],
  'kc.b.st.none': ['这段时间没有往来', 'Nothing in this time'],
  // 让员工去买
  'kc.b.ask.go': ['让员工去买', 'Send someone to buy'],
  'kc.b.ask.title': ['让员工去买', 'Send someone to buy'],
  'kc.b.ask.hint': ['对方手机收到推送，点开就是填好的“采购申请”，照员工申请批钱、交收据，交收据时一并入库', 'They get a push that opens a purchase request filled in; it is approved and paid as staff requests are, and the goods are taken in with the receipts'],
  'kc.b.ask.who': ['谁去买', 'Who goes'],
  'kc.b.ask.what': ['买什么', 'What to buy'],
  'kc.b.ask.amount': ['预计多少钱', 'About how much'],
  'kc.b.ask.vendor': ['在哪买', 'Where'],
  'kc.b.ask.send': ['发过去', 'Send'],
  'kc.b.ask.sent': ['已发给 {name}', 'Sent to {name}'],
  'kc.b.ask.nobody': ['店里还没有别的员工', 'No other staff at the store yet'],
  // 一并入库
  'kc.b.r.from_buy': ['员工采购（一并入库）', 'A staff purchase (take in with it)'],
  'kc.b.r.buy_hint': ['钱照旧在员工往来，不记欠供应商', 'The money stays with the staff accounts; nothing owed to a supplier'],
  'kc.err.SUPPLIER_DISCOUNT_OVER': ['折让不能超过欠款和进货额', 'A discount cannot be more than is owed'],
  'kc.err.SUPPLIER_REFUND_OVER': ['退的钱不能超过供应商欠店里的', 'Money back cannot be more than the supplier owes the store'],
  'kc.err.SUPPLIER_UNDO_LATE': ['只能在 7 天内撤销', 'Only within 7 days'],
  'kc.err.PURCHASE_TAKEN_IN': ['这张采购的东西已经入库了', 'What this purchase bought is in already'],
  'kc.err.BUY_PERSON': ['选店里的员工（不能是店主）', 'Pick someone of the staff (not the owner)'],
  'kc.err.SUPPLIER_OWED': ['还欠这个供应商钱，先结清再停用', 'The store still owes this supplier; settle up first'],
  'kc.err.SUPPLIER_ORDERS': ['发给这家供应商的订货单还没收完（{nos}），先收货或关闭订货单再停用', 'Orders sent to this supplier are not all in ({nos}); take them in or close them first'],
  'kc.err.STOCK_FIX_LATE': ['入库单只能在 7 天内更正', 'A receipt can be corrected for 7 days only'],
  'kc.err.STOCK_AMOUNT_BIG': ['第 {n} 行的金额太大了，检查单价和数量', 'Line {n}: the amount is too large; check the price and the quantity'],
})
// amountBig: STOCK_AMOUNT_BIG said with the row as the page numbers it (the
// server counts the rows sent, and the empty ones were not; sentRows.ts).
// null when the error is another, or names no row that went.
export function amountBig<T>(e: unknown, all: T[], sent: T[]): string | null {
  if (!(e instanceof ApiError) || e.code !== 'STOCK_AMOUNT_BIG') return null
  const n = rowShown(all, sent, (e.details as { line?: unknown } | undefined)?.line)
  return n ? t('kc.err.STOCK_AMOUNT_BIG', { n }) : null
}
// a price above the last: 15 → "+15%"
export const pctUp = (n: number) => `+${n}%`
