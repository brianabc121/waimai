// Transfers between the stores of one merchant (调拨 DB-, written by the
// sending store; no 要货单 since 2026-12-13, docs/INVENTORY_DESIGN.md §12,
// 效果图 09, fifth batch) and 全部门店 (§17). A transfer is held at the
// sending store (待扣减) while it is on the way; only when the other store
// takes in what came does it leave the sending store's book, at its average
// cost then (2026-12-13), and what did not come is lost on the way (KC10).
// On the way, its amounts are an estimate (estimated) at today's average. Quantities in thousandths of the base unit,
// amounts in cents (null without 看进价和成本).
import { extend, t } from './i18n'
import { qtyText, type StockDocLine } from './stock'

// currency: goods go only between stores of the same money (E1, 2026-12-13)
export interface StockStore { id: number; name: string; enabled: boolean; currency?: string }
export interface TransferDoc {
  id: number; no: string; status: string
  from_id: number; from_name: string; to_id: number; to_name: string
  // this store's own: it sends
  mine: boolean
  lines: StockDocLine[]
  total: number | null; got_total?: number; loss_total?: number; loss_by?: 'from' | 'to'
  // on the way: total and the lines' amounts are what the sending store's book would give now
  estimated?: boolean
  note: string; by: string; created_at: string; received_at?: string; received_by?: string
  // whole days on the way so far
  days: number
  // photos of what came (taken when something came short)
  photos?: number[]
  // what came short, the sending store to bear it (G1, 2026-12-13): it says
  // whether it agrees (认); one it does not is for the head office to decide
  loss_state?: 'asked' | 'agreed' | 'disputed' | 'decided'
  loss_note?: string; loss_answered_by?: string; loss_answered_at?: string; loss_decided_by?: string; loss_decided_at?: string
}
// can_decide: the person says who bears what the sending store did not agree to (the head office)
export interface TransferList { stores: StockStore[]; docs: TransferDoc[]; can_cost: boolean; can_decide?: boolean }
export interface StoreRow {
  id: number; name: string; here: boolean; enabled: boolean; counts: Record<string, number>
  amount: number | null; purchases: number | null; waste: number | null; sales: number | null; cost: number | null; cost_bp: number | null
  transit_in: number; transit_out: number
  // each store's own money
  currency?: string
}
export interface StoreList { preset: string; from: string; to: string; stores: StoreRow[] }
// what the form starts from
export interface TransferPrefill {
  // tpl: a template to fill at once (a checklist item's, docs/INVENTORY_FORM_DESIGN.md §13.6)
  store?: number; tpl?: number | null
  lines: { stock_item_id: number; unit_id?: number | null; unit_qty: number }[]
}

// on the way past this many days, both stores are told
export const TRANSIT_DAYS = 3

// what is short of a line, a transfer (base thousandths)
export const shortOf = (l: StockDocLine) => l.got == null ? 0 : l.qty - l.got
export const shortLines = (d: TransferDoc) => d.lines.filter(l => shortOf(l) > 0)

export function statusText(d: TransferDoc): string {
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
  if (d.status === 'sent') return d.days >= TRANSIT_DAYS ? 'bad' : 'info'
  if (d.status === 'done') return shortLines(d).length ? 'warn' : 'ok'
  return 'mute'
}

extend({
  'kc.n.transfer': ['调拨', 'Transfers'],
  'kc.tf.sub': ['同一个老板的门店之间调货：调出店写调拨单发出 → 在途（调出店记“待扣减”）→ 对方确认收货才从调出店扣。按那一刻调出店的平均成本调，不加价', 'Goods between the owner’s stores: the sending store writes the transfer → on the way (held there, to deduct) → it leaves the sending store only when taken in, at its average cost then, no markup'],
  'kc.tf.new': ['新建调拨', 'New transfer'],
  'kc.tf.stores': ['全部门店', 'All stores'],
  'kc.tf.f.all': ['全部', 'All'],
  'kc.tf.f.out': ['调出', 'Sent'],
  'kc.tf.f.in': ['调入', 'Coming in'],
  'kc.tf.none': ['还没有调拨单', 'No transfers yet'],
  'kc.tf.no_stores': ['这个商户只有一家门店。开了分店或中央厨房，就能在门店之间调货', 'This merchant has one store. With another store or a central kitchen, goods can move between them'],
  'kc.tf.route': ['{from} → {to}', '{from} → {to}'],
  'kc.tf.items_n': ['{n} 样', '{n} item(s)'],
  'kc.tf.st.sent': ['在途', 'On the way'],
  'kc.tf.st.sent_days': ['在途 {n} 天', 'On the way {n} d'],
  'kc.tf.st.done': ['已收', 'Taken in'],
  'kc.tf.st.short': ['已收 · 少 {qty}', 'Taken in · {qty} short'],
  'kc.tf.st.short_n': ['已收 · {n} 样少了', 'Taken in · {n} short'],
  'kc.tf.st.voided': ['已撤回', 'Called back'],
  'kc.tf.late': ['{no} 在途 {n} 天还没收货（{from} 发出）。超过 3 天两边都会收到提醒', '{no} has been on the way {n} days (from {from}). Both stores are told after 3 days'],
  'kc.tf.to_take': ['有 {n} 张调拨单等本店收货', '{n} transfer(s) to take in here'],
  'kc.tf.pick': ['点左边一张看明细', 'Pick one on the left to see it'],
  'kc.tf.doc': ['调拨单 {no}', 'Transfer {no}'],
  'kc.tf.step.send': ['发出', 'Sent'],
  'kc.tf.step.take': ['收货', 'Taken in'],
  'kc.tf.step.at': ['{when} · {store}', '{when} · {store}'],
  'kc.tf.col.item': ['库存品', 'Stock item'],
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
  'kc.tf.back_confirm': ['撤回 {no}？本店的待扣减放开，账面本来就没扣', 'Call {no} back? What it holds here is let go; the book was never taken from'],
  'kc.tf.about': ['约 {v}', '≈ {v}'],
  'kc.tf.est_hint': ['在途：金额按调出店现在的平均成本估的，对方确认收货那一刻才从调出店账面扣，按那时的平均成本', 'On the way: the amounts are an estimate at the sending store’s average cost today; the goods leave its book when they are taken in, at the average cost then'],
  'kc.tf.backed': ['{no} 已撤回', '{no} called back'],
  'kc.tf.sent_ok': ['{no} 已发出，{store} 收货前都算在途', '{no} sent; it is on the way until {store} takes it in'],
  'kc.tf.taken_ok': ['{no} 已收货', '{no} taken in'],
  'kc.tf.expires': ['到期 {day}', 'Expires {day}'],
  'kc.tf.form.to': ['调到哪家店', 'To store'],
  'kc.tf.form.pick': ['选门店', 'Choose a store'],
  'kc.tf.form.need': ['选门店，至少写一行', 'Choose a store and write at least one line'],
  'kc.tf.form.send': ['发出', 'Send'],
  'kc.tf.form.hint': ['只能调到同币种的门店，最多发本店能用的。发出后本店记“待扣减”，账面不动，能用的少了；对方确认收货才从账面扣，按那一刻的平均成本', 'Only to a store of the same money, at most what this store has to use. Once sent it is held here (to deduct): the book stays, less is free to use; it leaves the book when the other store takes it in, at the average cost then'],
  'kc.tf.form.off': ['{name}（没开库存）', '{name} (stock off)'],
  'kc.tf.form.money': ['{name}（币种不同：{cur}）', '{name} (another money: {cur})'],
  'kc.tf.form.over': ['第 {row} 行 {name}：本店能用的只有 {have}，发不了这么多', 'Row {row} {name}: this store has only {have} to use; that many cannot go'],
  'kc.tf.rc.title': ['收货 {no}', 'Take in {no}'],
  'kc.tf.rc.hint': ['照实写收到多少，少了的记途中损耗', 'Write what actually came; what did not is lost on the way'],
  'kc.tf.rc.loss_by': ['途中损耗算谁的', 'Who bears what was lost'],
  'kc.tf.rc.by_from': ['调出店（{store}）', 'The sending store ({store})'],
  'kc.tf.rc.by_to': ['本店', 'This store'],
  'kc.tf.rc.short': ['少了 {qty}', '{qty} short'],
  'kc.tf.rc.ok': ['确认收货', 'Take it in'],
  'kc.tf.rc.photo': ['少了要拍照：拍下收到的货', 'Something came short: take a photo of what came'],
  'kc.tf.rc.ask_hint': ['少了的算调出店的，会请调出店确认', 'What came short is the sending store’s; it will be asked to agree'],
  'kc.tf.photos': ['收货照片', 'Photos of what came'],
  'kc.tf.ls.asked': ['少收的等 {store} 认', 'What came short waits for {store} to agree'],
  'kc.tf.ls.agreed': ['{store} 认了少收的', '{store} agreed to what came short'],
  'kc.tf.ls.disputed': ['{store} 不认：{note}。等总部定算谁的', '{store} does not agree: {note}. The head office says who bears it'],
  'kc.tf.ls.decided': ['总部定了：途中损耗算 {store}', 'The head office decided: {store} bears what was lost'],
  'kc.tf.ls.by': ['{who} · {when}', '{who} · {when}'],
  'kc.tf.ls.agree': ['认', 'Agree'],
  'kc.tf.ls.dispute': ['不认', 'Do not agree'],
  'kc.tf.ls.why': ['为什么不认（必填）', 'Why not (required)'],
  'kc.tf.ls.send': ['提交', 'Send'],
  'kc.tf.ls.decide_by': ['算 {store}', '{store} bears it'],
  'kc.tf.ls.decide_confirm': ['途中损耗定为算 {store}？定了不能再改', 'Put what was lost on {store}? It cannot be changed afterwards'],
  'kc.tf.ls.agree_confirm': ['认了 {no} 少收的？途中损耗算本店', 'Agree to what came short of {no}? This store bears it'],
  'kc.tf.ls.wait': ['有 {n} 张调拨单少收了，等本店认', '{n} transfer(s) came short: this store is to agree'],
  'kc.tf.ls.answered': ['{no} 已回复', '{no} answered'],
  'kc.tf.ls.decided_ok': ['{no} 已定算谁的', '{no} decided'],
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
  'kc.err.STORE_NO_STOCK': ['那家店还没打开库存', 'That store has not turned stock on'],
  'kc.err.TRANSFER_CURRENCY': ['那家店的币种和本店不同，不能调货', 'That store keeps another money: goods cannot go there'],
  'kc.err.TRANSFER_OVER': ['{name} 本店能用的只有 {have}，发不了 {want}。先记收货、做了一批或盘点', '{name}: this store has only {have} to use, not {want}. Take in, make a batch or count first'],
  'kc.err.TRANSFER_PHOTO': ['少了要拍照：拍下收到的货再确认收货', 'Something came short: take a photo of what came first'],
  'kc.err.TRANSFER_LOSS_CLOSED': ['这张调拨单已经回复过了', 'This was answered already'],
})
