// Buying (docs/INVENTORY_DESIGN.md §9, third batch): suppliers, purchase
// orders and what to order, goods in against an order and their correction,
// returns to a supplier and what the store owes each supplier. Amounts in
// cents; a supplier item's last price in thousandths of a cent per base unit.
import { extend, t } from './i18n'
import { LANGS } from './langs'
import { MILLI, qtyNum, type StockDoc, type StockDocLine } from './stock'

export type Chat = '' | 'whatsapp' | 'wechat' | 'line' | 'telegram' | 'viber'
export const CHATS: Chat[] = ['whatsapp', 'wechat', 'line', 'telegram', 'viber']
export interface SupplierItem {
  stock_item_id: number; item: string; unit: string; code: string; name: string; unit_id: number | null; unit_name: string
  factor: number; min_qty: number; main: boolean; last_price: number | null
}
export interface Supplier {
  id: number; name: string; contact: string; phone: string; chat: Chat; chat_id: string; lang: string
  terms: 'cash' | 'month'; terms_days: number; deliver_days: number; order_before: string; min_amount: number; note: string
  market: boolean; archived?: boolean; next_delivery?: string; due?: number; items: SupplierItem[]
}
export interface SuggestLine {
  stock_item_id: number; name: string; unit: string; unit_id: number | null; unit_name: string; unit_qty: number
  book: number; transit: number; target: number; status: string; amount: number | null
}
export interface SuggestGroup { supplier: Supplier | null; next_delivery?: string; lines: SuggestLine[]; amount: number | null; short?: boolean }
export interface SupplierEntry { at: string; kind: string; amount: number; balance: number; doc_id?: number; doc_no?: string; note: string; by: string }
export interface SupplierBook { supplier: Supplier; due: number; entries: SupplierEntry[] }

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
  'kc.err.SUPPLIER_OWED': ['还欠这个供应商钱，先结清再停用', 'The store still owes this supplier; settle up first'],
  'kc.err.STOCK_FIX_LATE': ['入库单只能在 7 天内更正', 'A receipt can be corrected for 7 days only'],
})
// a price above the last: 15 → "+15%"
export const pctUp = (n: number) => `+${n}%`
