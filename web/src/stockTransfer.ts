// Transfers and requests between the stores of one merchant (调拨 DB-,
// 要货 YH-, docs/INVENTORY_DESIGN.md §12, 效果图 09, fifth batch) and 全部门店
// (§17). A transfer leaves the sending store at its average cost, is on the
// way until the other store takes in what came, and what did not come is
// lost on the way (KC10). Quantities in thousandths of the base unit,
// amounts in cents (null without 看进价和成本).
import { extend, t } from './i18n'
import { qtyText, type StockDocLine } from './stock'

export interface StockStore { id: number; name: string; enabled: boolean }
export interface TransferDoc {
  id: number; no: string; kind: 'transfer' | 'request'; status: string
  // a request's from is the store asked, its to the one asking
  from_id: number; from_name: string; to_id: number; to_name: string
  // this store's own: it sends, or it asks
  mine: boolean
  lines: StockDocLine[]
  total: number | null; got_total?: number; loss_total?: number; loss_by?: 'from' | 'to'
  note: string; reject_note?: string; by: string; created_at: string; received_at?: string; received_by?: string
  request_id?: number; request_no?: string; transfer_no?: string
  // whole days on the way so far
  days: number
}
export interface TransferList { stores: StockStore[]; docs: TransferDoc[]; requests: TransferDoc[]; can_cost: boolean }
export interface StoreRow {
  id: number; name: string; here: boolean; enabled: boolean; counts: Record<string, number>
  amount: number | null; purchases: number | null; waste: number | null; sales: number | null; cost: number | null; cost_bp: number | null
  transit_in: number; transit_out: number
}
export interface StoreList { preset: string; from: string; to: string; stores: StoreRow[] }
// what a transfer, a request or the form starts from
export interface TransferPrefill {
  // tpl: a template to fill at once (a checklist item's, docs/INVENTORY_FORM_DESIGN.md §13.6)
  kind: 'transfer' | 'request'; store?: number; request_id?: number; tpl?: number | null
  lines: { stock_item_id: number; unit_id?: number | null; unit_qty: number }[]
}

// on the way past this many days, both stores are told
export const TRANSIT_DAYS = 3

// what is short of a line, a transfer (base thousandths)
export const shortOf = (l: StockDocLine) => l.got == null ? 0 : l.qty - l.got
export const shortLines = (d: TransferDoc) => d.lines.filter(l => shortOf(l) > 0)

export function statusText(d: TransferDoc): string {
  if (d.kind === 'request') return t('kc.tf.rq.' + d.status)
  if (d.status === 'sent') return d.days > 0 ? t('kc.tf.st.sent_days', { n: d.days }) : t('kc.tf.st.sent')
  if (d.status === 'done') {
    const s = shortLines(d)
    return s.length === 1 ? t('kc.tf.st.short', { qty: qtyText(shortOf(s[0]), s[0].unit) })
      : s.length > 1 ? t('kc.tf.st.short_n', { n: s.length }) : t('kc.tf.st.done')
  }
  return t('kc.tf.st.' + d.status)
}
// the pill's look: on the way too long, short, done, closed
export function statusTone(d: TransferDoc): string {
  if (d.kind === 'request') return d.status === 'sent' ? 'warn' : d.status === 'done' ? 'ok' : 'mute'
  if (d.status === 'sent') return d.days >= TRANSIT_DAYS ? 'bad' : 'info'
  if (d.status === 'done') return shortLines(d).length ? 'warn' : 'ok'
  return 'mute'
}

extend({
  'kc.n.transfer': ['调拨', 'Transfers'],
  'kc.tf.sub': ['同一个老板的门店之间调货和要货：发出 → 在途 → 收货。按调出店的平均成本调，不加价', 'Goods between the owner’s stores: sent → on the way → taken in, at the sending store’s average cost, no markup'],
  'kc.tf.new': ['新建调拨', 'New transfer'],
  'kc.tf.ask': ['要货', 'Ask for goods'],
  'kc.tf.stores': ['全部门店', 'All stores'],
  'kc.tf.f.all': ['全部', 'All'],
  'kc.tf.f.out': ['调出', 'Sent'],
  'kc.tf.f.in': ['调入', 'Coming in'],
  'kc.tf.f.req': ['要货', 'Requests'],
  'kc.tf.none': ['还没有调拨单和要货单', 'No transfers or requests yet'],
  'kc.tf.no_stores': ['这个商户只有一家门店。开了分店或中央厨房，就能在门店之间调货、要货', 'This merchant has one store. With another store or a central kitchen, goods can move between them'],
  'kc.tf.route': ['{from} → {to}', '{from} → {to}'],
  'kc.tf.ask_route': ['{to} 向 {from} 要货', '{to} asks {from}'],
  'kc.tf.items_n': ['{n} 样', '{n} item(s)'],
  'kc.tf.st.sent': ['在途', 'On the way'],
  'kc.tf.st.sent_days': ['在途 {n} 天', 'On the way {n} d'],
  'kc.tf.st.done': ['已收', 'Taken in'],
  'kc.tf.st.short': ['已收 · 少 {qty}', 'Taken in · {qty} short'],
  'kc.tf.st.short_n': ['已收 · {n} 样少了', 'Taken in · {n} short'],
  'kc.tf.st.voided': ['已撤回', 'Called back'],
  'kc.tf.rq.sent': ['等发货', 'Waiting'],
  'kc.tf.rq.done': ['已发货', 'Sent'],
  'kc.tf.rq.rejected': ['不发', 'Said no'],
  'kc.tf.rq.closed': ['已撤销', 'Withdrawn'],
  'kc.tf.late': ['{no} 在途 {n} 天还没收货（{from} 发出）。超过 3 天两边都会收到提醒', '{no} has been on the way {n} days (from {from}). Both stores are told after 3 days'],
  'kc.tf.to_take': ['有 {n} 张调拨单等本店收货', '{n} transfer(s) to take in here'],
  'kc.tf.to_send': ['有 {n} 张要货单等本店发货', '{n} request(s) waiting for this store'],
  'kc.tf.pick': ['点左边一张看明细', 'Pick one on the left to see it'],
  'kc.tf.doc': ['调拨单 {no}', 'Transfer {no}'],
  'kc.tf.req_doc': ['要货单 {no}', 'Request {no}'],
  'kc.tf.from_req': ['来源 要货单 {no}', 'For request {no}'],
  'kc.tf.sent_as': ['已发出 {no}', 'Sent as {no}'],
  'kc.tf.step.ask': ['要货', 'Asked'],
  'kc.tf.step.send': ['发出', 'Sent'],
  'kc.tf.step.take': ['收货', 'Taken in'],
  'kc.tf.step.at': ['{when} · {store}', '{when} · {store}'],
  'kc.tf.col.item': ['库存品', 'Stock item'],
  'kc.tf.col.want': ['要', 'Asked'],
  'kc.tf.col.sent': ['发出', 'Sent'],
  'kc.tf.col.got': ['实收', 'Came'],
  'kc.tf.col.out_amt': ['调出金额', 'Sent at'],
  'kc.tf.col.in_amt': ['调入金额', 'Taken in at'],
  'kc.tf.col.loss': ['途中损耗', 'Lost on the way'],
  'kc.tf.total': ['合计', 'Total'],
  'kc.tf.loss_from': ['途中损耗算调出店（{store}），进那家店的损耗', 'Lost on the way: the sending store’s ({store}), in its waste'],
  'kc.tf.loss_to': ['途中损耗算调入店（{store}），进那家店的损耗', 'Lost on the way: the receiving store’s ({store}), in its waste'],
  'kc.tf.locked': ['收货以后不能撤销。收错了开一张反向调拨', 'Once taken in it cannot be undone. If it was wrong, transfer it back'],
  'kc.tf.reverse': ['开反向调拨', 'Transfer back'],
  'kc.tf.receive': ['收货', 'Take in'],
  'kc.tf.back': ['撤回', 'Call back'],
  'kc.tf.back_confirm': ['撤回 {no}？货按发出时的金额回到本店账上', 'Call {no} back? The goods come back into this store at what they went out at'],
  'kc.tf.backed': ['{no} 已撤回', '{no} called back'],
  'kc.tf.send_for': ['照单发货', 'Send for it'],
  'kc.tf.say_no': ['不发', 'Say no'],
  'kc.tf.say_no_why': ['为什么不发？对方会看到', 'Why not? The other store sees it'],
  'kc.tf.withdraw': ['撤销要货', 'Withdraw'],
  'kc.tf.withdraw_confirm': ['撤销 {no}？', 'Withdraw {no}?'],
  'kc.tf.reject_note': ['不发的原因：{note}', 'Why not: {note}'],
  'kc.tf.sent_ok': ['{no} 已发出，{store} 收货前都算在途', '{no} sent; it is on the way until {store} takes it in'],
  'kc.tf.asked_ok': ['{no} 已发给 {store}', '{no} sent to {store}'],
  'kc.tf.taken_ok': ['{no} 已收货', '{no} taken in'],
  'kc.tf.closed_ok': ['{no} 已关闭', '{no} closed'],
  'kc.tf.expires': ['到期 {day}', 'Expires {day}'],
  'kc.tf.form.to': ['调到哪家店', 'To store'],
  'kc.tf.form.from': ['向哪家店要', 'Ask which store'],
  'kc.tf.form.pick': ['选门店', 'Choose a store'],
  'kc.tf.form.need': ['选门店，至少写一行', 'Choose a store and write at least one line'],
  'kc.tf.form.send': ['发出', 'Send'],
  'kc.tf.form.ask': ['发要货单', 'Send the request'],
  'kc.tf.form.hint': ['发出后本店账面马上减，按现在的平均成本；对方收货前算在途', 'Once sent it leaves this store’s book at today’s average cost; it is on the way until taken in'],
  'kc.tf.form.ask_hint': ['对方有库存管理权限的人会收到提醒，照单发货或说明原因', 'Who manages stock there is told, and sends it or says why not'],
  'kc.tf.form.off': ['{name}（没开库存）', '{name} (stock off)'],
  'kc.tf.rc.title': ['收货 {no}', 'Take in {no}'],
  'kc.tf.rc.hint': ['照实写收到多少，少了的记途中损耗', 'Write what actually came; what did not is lost on the way'],
  'kc.tf.rc.loss_by': ['途中损耗算谁的', 'Who bears what was lost'],
  'kc.tf.rc.by_from': ['调出店（{store}）', 'The sending store ({store})'],
  'kc.tf.rc.by_to': ['本店', 'This store'],
  'kc.tf.rc.short': ['少了 {qty}', '{qty} short'],
  'kc.tf.rc.ok': ['确认收货', 'Take it in'],
  'kc.tf.wk.title': ['调拨收货', 'Transfers to take in'],
  'kc.tf.wk.from': ['{store} 发来', 'From {store}'],
  'kc.st2.title': ['全部门店', 'All stores'],
  'kc.st2.col.store': ['门店', 'Store'],
  'kc.st2.col.worth': ['库存金额', 'Stock worth'],
  'kc.st2.col.buy': ['进货', 'Bought'],
  'kc.st2.col.waste': ['损耗', 'Waste'],
  'kc.st2.col.sales': ['销售', 'Sales'],
  'kc.st2.col.rate': ['成本率', 'Cost rate'],
  'kc.st2.col.low': ['要补货', 'Low'],
  'kc.st2.col.out': ['缺货', 'Out'],
  'kc.st2.col.transit': ['在途 进 / 出', 'On the way in / out'],
  'kc.st2.here': ['本店', 'This store'],
  'kc.st2.off': ['没开库存', 'Stock off'],
  'kc.st2.hint': ['每家店按自己的日期算；损耗含算在这家店的途中损耗；成本率 = 销售成本 ÷ 销售额', 'Each store by its own days; waste includes what was lost on the way that it bears; cost rate = cost of sales ÷ sales'],
  'kc.mv.transfer_out': ['调出', 'Sent to a store'],
  'kc.mv.transfer_in': ['调入', 'From a store'],
  'kc.rp.f.c.transfer': ['调入调出', 'Transfers'],
  'kc.err.TRANSFER_CLOSED': ['这张调拨单已经收货或撤回了', 'This transfer was taken in or called back already'],
  'kc.err.REQUEST_CLOSED': ['这张要货单已经发货、撤销或不发了', 'This request was sent, withdrawn or said no to already'],
  'kc.err.STORE_NO_STOCK': ['那家店还没打开库存', 'That store has not turned stock on'],
})
