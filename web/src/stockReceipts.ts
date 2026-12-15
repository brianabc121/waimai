// The back office's 收货入库 (docs/INVENTORY_FORM_DESIGN.md §7) and the
// grid a computer writes documents in (§14): what is off on a receipt, how
// it was paid, what to look at, the text sent to the supplier, how each
// supplier delivered. Quantities in thousandths, amounts in cents.
import { extend, money, t } from './i18n'
import { qtyNum, unitLabel, type StockDoc, type StockDocLine } from './stock'
import { reasonText } from './stockReceive'
import { docSupplier, pctUp, type EntryOff } from './stockBuy'
import { storeDay } from './storeDay'

export const RECEIPT_TABS = ['all', 'off', 'up', 'gift', 'paid'] as const
export type ReceiptTab = (typeof RECEIPT_TABS)[number]

const shortL = (l: StockDocLine) => (l.short ?? 0) > 0
const rejL = (l: StockDocLine) => (l.rejected ?? 0) > 0
export const docOff = (d: StockDoc) => d.lines.some(l => shortL(l) || rejL(l) || !!l.sub_for)
export const docUp = (d: StockDoc) => d.lines.some(l => (l.price_up ?? 0) > 0)
export const docGift = (d: StockDoc) => d.lines.some(l => !!l.gift)
export const docPaid = (d: StockDoc) => !!d.pay_way
// paid from the drawer by someone on the workbench: a photo of the money's receipt
export const docDrawer = (d: StockDoc) => d.pay_way === 'cash' && !!d.pay_photos?.length
export function inTab(d: StockDoc, tab: ReceiptTab): boolean {
  switch (tab) {
    case 'off': return docOff(d)
    case 'up': return docUp(d)
    case 'gift': return docGift(d)
    case 'paid': return docPaid(d)
    default: return true
  }
}
// to look at (收货要你看的): taken in, not looked at, something to see
export const toLook = (d: StockDoc) => d.status === 'posted' && !d.seen_at && (docOff(d) || docUp(d) || docGift(d) || docDrawer(d))

// so much of a line in its own unit ("1 盒"), else the stock item's
export function inUnit(milli: number, l: StockDocLine): string {
  if (l.qty > 0 && l.unit_qty > 0) return `${qtyNum(Math.round(milli * l.unit_qty / l.qty))} ${unitLabel(l.unit_name)}`
  return `${qtyNum(milli)} ${unitLabel(l.unit)}`
}

// the pills of a receipt in the list (差异 / 提醒)
export function docPills(d: StockDoc): { text: string; kind: string; id: string }[] {
  const n = (f: (l: StockDocLine) => boolean) => d.lines.filter(f).length
  const out: { text: string; kind: string; id: string }[] = []
  if (n(shortL)) out.push({ text: t('kc.rp.p.short', { n: n(shortL) }), kind: 'warn', id: 'short' })
  if (n(rejL)) out.push({ text: t('kc.rp.p.rejected', { n: n(rejL) }) + (d.lines.some(l => rejL(l) && l.photos?.length) ? ' 📷' : ''), kind: 'bad', id: 'rejected' })
  if (n(l => !!l.sub_for)) out.push({ text: t('kc.rp.p.sub', { n: n(l => !!l.sub_for) }), kind: 'info', id: 'sub' })
  const up = Math.max(0, ...d.lines.map(l => l.price_up ?? 0))
  if (up > 0) out.push({ text: t('kc.b.r.up', { pct: pctUp(up) }), kind: 'warn', id: 'up' })
  if (n(l => !!l.gift)) out.push({ text: t('kc.rp.p.gift', { n: n(l => !!l.gift) }), kind: 'info', id: 'gift' })
  return out
}

// how a receipt was paid (付钱)
export function payText(d: StockDoc, cur: string): string {
  if (d.staff_request_id) return t('kc.rp.pay.buy')
  if (d.pay_way) return t('kc.rp.pay.' + d.pay_way, { name: d.pay_by || '—' })
  if (d.due_on && d.status === 'posted') return t('kc.rp.pay.due', { day: d.due_on.slice(5) })
  if (d.total != null && d.total + (d.fee ?? 0) > 0 && d.status === 'posted') return t('kc.rp.pay.none')
  if (d.paid) return money(d.paid, cur)
  return ''
}

// what to look at on a receipt, line by line
export function lookLines(d: StockDoc, cur: string): { text: string; kind: string }[] {
  const out: { text: string; kind: string }[] = []
  for (const l of d.lines) {
    if (shortL(l)) out.push({ kind: 'warn', text: t('kc.rp.l.short', { name: l.name, n: inUnit(l.short ?? 0, l) }) })
    if (rejL(l)) {
      out.push({ kind: 'bad', text: t('kc.rp.l.rejected', { name: l.name, n: inUnit(l.rejected ?? 0, l) }) +
        (l.reject_reason ? t('kc.rp.l.why', { why: reasonText(l.reject_reason) }) : '') + (l.photos?.length ? ' 📷' : '') })
    }
    if (l.sub_for) out.push({ kind: 'info', text: t('kc.rp.l.sub', { from: l.sub_for_name ?? '', to: l.name }) })
    if ((l.price_up ?? 0) > 0) out.push({ kind: 'warn', text: t('kc.rp.l.up', { name: l.name, pct: l.price_up ?? 0 }) })
    if (l.gift) out.push({ kind: 'info', text: t('kc.rp.l.gift', { name: l.name, n: inUnit(l.qty, l) }) })
  }
  if (docDrawer(d)) out.push({ kind: 'info', text: t('kc.rp.l.drawer', { name: d.pay_by ?? '', amount: d.paid != null ? money(d.paid, cur) : '' }) })
  return out
}

// what is sent to the supplier (发给供应商): what was short and refused,
// with links to the photos
export function supplierText(d: StockDoc, links: string[], closed: boolean, tz?: string): string {
  const rows = d.lines.flatMap(l => [
    ...(shortL(l) ? [`· ${l.name} ${t('kc.rv.short', { n: inUnit(l.short ?? 0, l) })}`] : []),
    ...(rejL(l) ? [`· ${l.name} ${t('kc.rv.rejected', { n: inUnit(l.rejected ?? 0, l) })}${l.reject_reason ? t('kc.rp.l.why', { why: reasonText(l.reject_reason) }) : ''}`] : []),
    ...(l.sub_for ? [`· ${t('kc.rp.l.sub', { from: l.sub_for_name ?? '', to: l.name })}`] : []),
  ])
  // the store's day it was taken in, not the server's (UTC) one (review 5b80f72 F05a-7)
  const day = storeDay(d.created_at, tz)
  const head = d.order_no ? t('kc.rp.s.head_order', { name: docSupplier(d), day, no: d.no, order: d.order_no }) : t('kc.rp.s.head', { name: docSupplier(d), day, no: d.no })
  return [head,
    ...rows, ...(links.length ? [t('kc.rp.s.photos'), ...links] : []),
    d.lines.some(shortL) || d.lines.some(rejL) ? (closed ? t('kc.rp.s.closed') : t('kc.rp.s.left')) : ''].filter(Boolean).join('\n')
}

// what was off of a receipt on the supplier's statement
export const entryOffText = (o: EntryOff) => [
  o.sub_for ? t('kc.rp.l.sub', { from: o.sub_for, to: o.name }) : o.name,
  o.short ? t('kc.rv.short', { n: `${qtyNum(o.short)} ${unitLabel(o.unit)}` }) : '',
  o.rejected ? t('kc.rv.rejected', { n: `${qtyNum(o.rejected)} ${unitLabel(o.unit)}` }) + (o.reason ? t('kc.rp.l.why', { why: reasonText(o.reason) }) : '') : '',
].filter(Boolean).join(' · ')

// how a supplier delivered in a month (GET …/stock/deliveries)
export interface SupplierDelivery {
  supplier_id: number; name: string; market?: boolean; receipts: number; ordered: number; exact: number
  short: number; rejected: number; sub: number; up: number; off?: number
}

extend({
  // the receipts page (§7)
  'kc.rp.t.all': ['全部', 'All'],
  'kc.rp.t.off': ['有差异', 'Something off'],
  'kc.rp.t.up': ['涨价', 'Dearer'],
  'kc.rp.t.gift': ['送的', 'Given'],
  'kc.rp.t.paid': ['现结当场付', 'Paid on the spot'],
  'kc.rp.col.off': ['差异 / 提醒', 'Off / notes'],
  'kc.rp.col.pay': ['付钱', 'Payment'],
  'kc.rp.p.short': ['少送 {n} 样', '{n} short'],
  'kc.rp.p.rejected': ['拒收 {n} 样', '{n} refused'],
  'kc.rp.p.sub': ['换货 {n} 样', '{n} swapped'],
  'kc.rp.p.gift': ['送的 {n} 样', '{n} given'],
  'kc.rp.pay.cash': ['{name} 从钱箱付了', '{name} paid from the drawer'],
  'kc.rp.pay.bank': ['{name} 转账付了', '{name} paid by transfer'],
  'kc.rp.pay.owner': ['店主自己付了', 'The owner paid'],
  'kc.rp.pay.due': ['月结 · {day} 到期', 'On account · due {day}'],
  'kc.rp.pay.none': ['还没付', 'Not paid'],
  'kc.rp.pay.buy': ['员工采购', 'Staff purchase'],
  'kc.rp.look': ['收货要你看的', 'Goods in to look at'],
  'kc.rp.look_hint': ['看过点“知道了”，就不再列在这里。', 'Tap “Seen” once you have looked and it leaves this list.'],
  'kc.rp.l.short': ['{name} 少送 {n}', '{name}: {n} short'],
  'kc.rp.l.rejected': ['{name} 拒收 {n}', '{name}: {n} refused'],
  'kc.rp.l.why': ['（{why}）', ' ({why})'],
  'kc.rp.l.sub': ['{from} → {to}', '{from} → {to}'],
  'kc.rp.l.up': ['{name} 比上次贵 {pct}%', '{name} {pct}% dearer than last time'],
  'kc.rp.l.gift': ['{name} {n} 是送的', '{name} {n} given for nothing'],
  'kc.rp.l.drawer': ['{name} 从钱箱付了 {amount}，看看收据', '{name} paid {amount} from the drawer: see the receipt'],
  'kc.rp.seen': ['知道了', 'Seen'],
  'kc.rp.ok': ['没问题', 'All right'],
  'kc.rp.send': ['发给供应商', 'Tell the supplier'],
  'kc.rp.close': ['不等了，关掉', 'Stop waiting, close'],
  'kc.rp.close_confirm': ['订货单 {no} 剩下的不等了？关掉以后不能再按这张订货单收货。', 'Stop waiting for the rest of order {no}? Once closed, no more goods come in against it.'],
  'kc.rp.closed': ['订货单 {no} 关掉了', 'Order {no} closed'],
  'kc.rp.copy': ['复制', 'Copy'],
  'kc.rp.copied': ['复制好了，去 WhatsApp / 微信粘贴发给供应商', 'Copied: paste it to the supplier on WhatsApp or WeChat'],
  'kc.rp.s.head': ['{name} 您好，{day} 送来的货（入库单 {no}）有这些不对：', 'Hello {name}, the goods of {day} (receipt {no}) were not right:'],
  'kc.rp.s.head_order': ['{name} 您好，{day} 送来的货（入库单 {no}，订货单 {order}）有这些不对：', 'Hello {name}, the goods of {day} (receipt {no}, order {order}) were not right:'],
  'kc.rp.s.photos': ['照片：', 'Photos:'],
  'kc.rp.s.left': ['还差的请下次补上，谢谢。', 'Please bring what is missing next time. Thank you.'],
  'kc.rp.s.closed': ['还差的不用再送了，谢谢。', 'No need to bring the rest. Thank you.'],
  'kc.rp.photo': ['照片', 'Photo'],
  'kc.rp.receipt_photo': ['收据', 'Receipt'],
  'kc.rp.d.title': ['这个月各家送货准不准', 'How each supplier delivered this month'],
  'kc.rp.d.hint': ['照单 = 按订货单送来、一样不差；少送、拒收、换货、涨价按行数算；差异金额按订货单的价算。', 'As ordered: against an order, nothing off. Short, refused, swapped and dearer count lines; the amount off is at the order’s price.'],
  'kc.rp.d.sup': ['供应商', 'Supplier'],
  'kc.rp.d.n': ['送货', 'Deliveries'],
  'kc.rp.d.exact': ['照单', 'As ordered'],
  'kc.rp.d.exact_of': ['{n} / {of}', '{n} / {of}'],
  'kc.rp.d.off': ['差异金额', 'Amount off'],
  'kc.rp.d.none': ['这个月还没有收货', 'No goods in this month yet'],
  'kc.rp.d.month': ['月份', 'Month'],
  // the grid (§14)
  'kc.gd.table': ['表格', 'Grid'],
  'kc.gd.cards': ['卡片', 'Cards'],
  'kc.gd.back': ['返回', 'Back'],
  'kc.gd.find': ['打字找库存品', 'Type to find'],
  'kc.gd.none': ['没有找到“{q}”', 'Nothing found for “{q}”'],
  'kc.gd.calc_bad': ['算式写得不对：只能写数字和 + − ×', 'Not a sum: only numbers and + − ×'],
  'kc.gd.col.item': ['库存品', 'Stock item'],
  'kc.gd.col.unit': ['单位', 'Unit'],
  'kc.gd.col.qty': ['数量', 'Qty'],
  'kc.gd.col.price': ['单价', 'Price'],
  'kc.gd.col.amount': ['小计', 'Amount'],
  'kc.gd.col.last': ['上次价', 'Last price'],
  'kc.gd.col.expires': ['到期日', 'Expires'],
  'kc.gd.col.gift': ['送的', 'Given'],
  'kc.gd.col.ordered': ['订了', 'Ordered'],
  'kc.gd.col.came': ['送来', 'Came'],
  'kc.gd.col.short': ['少送', 'Short'],
  'kc.gd.col.rejected': ['拒收', 'Refused'],
  'kc.gd.col.reason': ['原因', 'Why'],
  'kc.gd.col.in': ['入库', 'In'],
  'kc.gd.lines': ['{n} 样', '{n} items'],
  'kc.gd.watch': ['要注意的', 'To look at'],
  'kc.gd.w.none': ['没有要注意的', 'Nothing to look at'],
  'kc.gd.w.noprice': ['第 {row} 行 {name}：单价没填', 'Row {row} {name}: no price'],
  'kc.gd.w.up': ['第 {row} 行 {name}：比上次贵 {pct}%', 'Row {row} {name}: {pct}% dearer than last time'],
  'kc.gd.w.gift': ['第 {row} 行 {name}：送的', 'Row {row} {name}: given for nothing'],
  'kc.gd.w.short': ['第 {row} 行 {name}：少送 {n}', 'Row {row} {name}: {n} short'],
  'kc.gd.w.rejected': ['第 {row} 行 {name}：拒收 {n}（{why}）', 'Row {row} {name}: {n} refused ({why})'],
  'kc.gd.row': ['第 {n} 行', 'Row {n}'],
  'kc.gd.r.have': ['现有', 'In stock'],
  'kc.gd.r.par': ['标准量', 'Usual level'],
  'kc.gd.r.last': ['上次价', 'Last price'],
  'kc.gd.r.store': ['店里最近一次', 'the store’s last'],
  'kc.gd.off': ['不对…（换货、拍照）', 'Not right… (swap, photo)'],
  'kc.gd.off_hint': ['送来、拒收直接在表格里改；换成别的东西或拍拒收的照片点这里。', 'Change came and refused in the grid; for something else instead or a photo of what was refused, tap here.'],
  'kc.gd.keys': ['回车 下一格 · Shift+回车 上一格 · ↑↓ 换行 · F8 复制上一行 · Ctrl+Delete 删行 · Ctrl+Enter 交单 · 数量可以写 3×12',
    'Enter next cell · Shift+Enter back · ↑↓ rows · F8 copy the row above · Ctrl+Delete remove a row · Ctrl+Enter send · a quantity may be 3×12'],
})
