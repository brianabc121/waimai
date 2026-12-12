// 店间往来 (docs/CHAIN_DESIGN.md §9.3, §24.19; rule W50): while the stores of
// a currency share one wallet, what each store took in, used, paid out and
// is given of the clawback, and its net with the other stores; the stores'
// nets with what customers came to hold add up to 0. A report only: no money
// moves between the stores. Texts ([zh, en]; the other languages are in
// locales/) and what the page reads.
import { extend } from './i18n'

export interface InterFlows { in: number; used: number; out: number; clawback: number; net: number }
export interface HQInterStoreRow extends InterFlows { branch_id: number; name: string; closed: boolean }
export interface HQInterCurrency { currency: string; mode: 'store' | 'chain'; stores: number }
export interface HQInterSettled { month: string; by: string; at: string; changed: boolean }
export interface HQInterStore {
  currencies: HQInterCurrency[]; currency: string; from: string; to: string; timezone: string; partial: boolean
  stores: HQInterStoreRow[]; sum: InterFlows; held_from: number; held_to: number
  month: string; settled: HQInterSettled | null; can_settle: boolean
}

extend({
  'ls.nav.interstore': ['店间往来', 'Between stores'],
  'ls.is.title': ['店间往来', 'Between stores'],
  'ls.is.sub': ['全连锁通用的储值和退款余额：哪家店收的钱、哪家店出的货 · 只出表，不在门店之间转钱', 'The stored value and refund balances the chain shares: which store took the money, which handed over the goods · a report only, no money moves between the stores'],
  'ls.is.panel': ['{from} – {to} · {cur} · {n} 家门店', '{from} – {to} · {cur} · {n} stores'],
  'ls.is.c.store': ['门店', 'Store'],
  'ls.is.c.in': ['本店收进的', 'Taken in here'],
  'ls.is.c.used': ['本店用掉的', 'Used here'],
  'ls.is.c.out': ['本店退出去的', 'Paid out here'],
  'ls.is.c.claw': ['分给本店的扣回', 'Clawback shared to it'],
  'ls.is.c.net': ['往来', 'Net'],
  'ls.is.owed': ['别的店欠本店', 'The other stores owe it'],
  'ls.is.holds': ['替别的店拿着', 'Holds it for the others'],
  'ls.is.closed': ['已关', 'Closed'],
  'ls.is.sum': ['门店合计', 'The stores together'],
  'ls.is.held': ['顾客手里还有的（本金 + 退款余额）', 'Customers hold (principal + refund balance)'],
  'ls.is.held_span': ['期初 {from} → 期末 {to}', 'Start {from} → end {to}'],
  'ls.is.check': ['门店往来 + 顾客手里多的', 'The stores\' net + what customers came to hold'],
  'ls.is.check_bad': ['对不上，请联系平台客服', 'Does not add up: tell the platform'],
  'ls.is.partial': ['只列你管的门店；门店合计和顾客手里的，看全部门店时才显示', 'Only the stores you look after; the totals and what customers hold show to someone who sees every store'],
  'ls.is.none': ['还没有全连锁通用的钱包：各店钱包分开时，钱都在本店，没有店间往来', 'No shared wallet yet: while each store keeps its own wallet, the money stays at the store and nothing passes between them'],
  'ls.is.mode_store': ['这个币种现在各店钱包分开；下面是全连锁通用那段时间的往来', 'Each store of this currency keeps its own wallet now; below is what passed while they shared one'],
  'ls.is.settle': ['标“{month} 已结”', 'Mark {month} settled'],
  'ls.is.settle_hint': ['只是标记，不动钱；标的时候记下各店的往来', 'Only a mark, no money moves; each store\'s net is kept as it is now'],
  'ls.is.month_only': ['选一个月以内的日期才能标“已结”', 'Pick days within one month to mark it settled'],
  'ls.is.settled': ['{month} 已结 · {by} · {at}', '{month} settled · {by} · {at}'],
  'ls.is.changed': ['标记以后这个月又有变动，可以再标一次', 'The month changed after it was marked: mark it again'],
  'ls.is.unsettle': ['取消标记', 'Take the mark off'],
  'ls.is.how_t': ['往来怎么算', 'How the net works'],
  'ls.is.how': ['往来 = 用掉的 + 退出去的 + 分给的扣回 − 收进的。正数：别的店欠本店（出了货没收到钱）；负数：本店替别的店拿着钱。', 'Net = used + paid out + clawback shared to it − taken in. Above 0: the other stores owe it (it handed over goods it was not paid for); below 0: it holds money for the others.'],
  'ls.is.claw_t': ['扣回分给谁', 'Who gets the clawback'],
  'ls.is.claw': ['顾客退储值时扣回的赠送，按各店用掉的赠送分给用的那家店（谁送出了赠送的货，谁拿回这部分）；分不尽的一分给用得最多的店。', 'When a customer cashes out, the bonus kept back goes to the stores where the bonus was used, by how much each used; the cent left over goes to the store that used the most.'],
  'ls.is.eg_t': ['一个顾客的例子', 'One customer\'s example'],
  'ls.is.eg': ['A 店充 1,000 送 100 → B 店用 330 → C 店退 670：A 店 −1,000、B 店 +330、C 店 +670，合计 0。', 'Tops up 1,000 + 100 at store A → spends 330 at B → cashes out 670 at C: A −1,000, B +330, C +670, together 0.'],
})
