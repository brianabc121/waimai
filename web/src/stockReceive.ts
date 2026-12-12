// Taking goods in, the new way (docs/INVENTORY_FORM_DESIGN.md §5–§6): an
// order's lines as they came with "not right" only where something is off,
// a check before taking in, labelled fields and a price to start from, goods
// given for nothing, a workbench person paying a cash supplier from the
// drawer. Prices in cents; quantities in thousandths.
import { extend, t } from './i18n'
import { MILLI } from './stock'

// the reasons the system gives for refusing goods (the store may write its own)
export const REJECT_CODES = ['broken', 'expired', 'stale', 'wrong']
export const reasonText = (r: string) => REJECT_CODES.includes(r) ? t('kc.rv.why.' + r) : r

// what a receipt starts from (GET …/stock/last-prices): what this supplier
// was last paid for a stock item (own), else what the store last paid anyone
export interface LastPrice { stock_item_id: number; amount: number; qty: number; unit_id?: number; own: boolean }

// unitPrice is a last price in a unit (factor: thousandths of the base unit
// a unit holds; the base unit is MILLI), in cents, not rounded
export const unitPrice = (p: LastPrice, factor: number) => p.qty > 0 ? p.amount * (factor || MILLI) / p.qty : 0

// dearer is how far (whole %) a price is above the last, 0 when not
export function dearer(price: number, last: number): number {
  if (!(last > 0) || !(price > last)) return 0
  return Math.round((price - last) * 100 / last)
}

extend({
  'kc.rv.order_tip': ['数量都按订货单填好了。全对就点底下“全部照单收到”；哪一样不对，点那一行的“不对”。',
    'The quantities are filled in from the order. All right: tap “All as ordered” below; something off: tap “Not right” on its line.'],
  'kc.rv.ordered': ['订 {n}', 'Ordered {n}'],
  'kc.rv.got': ['收到', 'Got'],
  'kc.rv.ok': ['对', 'Right'],
  'kc.rv.left': ['还差 {n}', '{n} to come'],
  'kc.rv.left_why': ['还差 {n} = {parts}', '{n} to come = {parts}'],
  'kc.rv.short': ['少送 {n}', '{n} short'],
  'kc.rv.rejected': ['拒收 {n}', '{n} refused'],
  'kc.rv.sub_to': ['换成 {name}', 'Came as {name}'],
  'kc.rv.price_to': ['单价 {price}', 'Price {price}'],
  'kc.rv.off': ['不对', 'Not right'],
  'kc.rv.all': ['全部照单收到', 'All as ordered'],
  'kc.rv.next': ['下一步：核对', 'Next: check'],
  'kc.rv.sheet': ['{name} · 订 {n}，哪里不对？', '{name} · {n} ordered: what is off?'],
  'kc.rv.o.short': ['少送了', 'Fewer came'],
  'kc.rv.o.short_hint': ['送来的比订的少', 'Less came than was ordered'],
  'kc.rv.delivered': ['实际送来', 'Came'],
  'kc.rv.less': ['少 {n}', '{n} less'],
  'kc.rv.o.reject': ['有坏的，拒收', 'Some are bad: refuse them'],
  'kc.rv.o.reject_hint': ['不入库，退给送货的', 'Not taken in, given back to the driver'],
  'kc.rv.reject_n': ['拒收', 'Refuse'],
  'kc.rv.reject_photo': ['拒收要拍一张，给供应商看', 'Take a photo of what is refused, for the supplier'],
  'kc.rv.o.sub': ['送成别的了', 'Something else came'],
  'kc.rv.o.sub_hint': ['订 A 来了 B', 'Ordered one thing, another came'],
  'kc.rv.o.price': ['价钱和订货单不一样', 'The price is not the order’s'],
  'kc.rv.o.price_hint': ['照送货单上的写', 'As on the delivery note'],
  'kc.rv.sum': ['入库 {n}{calc}。欠供应商只记 {n} 的钱。', 'Taken in: {n}{calc}. Only {n} is owed to the supplier.'],
  'kc.rv.calc': ['（{x}）', ' ({x})'],
  'kc.rv.ok_btn': ['好了', 'Done'],
  'kc.rv.too_many': ['拒收的比送来的多', 'More refused than came'],
  'kc.rv.reject_none': ['写拒收了几', 'Say how many are refused'],
  'kc.sep': ['、', ', '],
  'kc.rv.check_title': ['核对一下再入库', 'Check before taking in'],
  'kc.rv.as_ordered': ['照单收到 {n} 样', '{n} as ordered'],
  'kc.rv.off_n': ['不对 {n} 样', '{n} not right'],
  'kc.rv.rest': ['还差的怎么办？', 'What about what is still to come?'],
  'kc.rv.rest_keep': ['还会补：订货单留着，下次送来再收', 'More will come: the order stays open, taken in when it comes'],
  'kc.rv.rest_close': ['不要了：关掉这张订货单', 'Not wanted: close this order'],
  'kc.rv.rest_hint': ['选“不要了”，订货单就关了，“在途”里也不再算。', '“Not wanted” closes the order: it no longer counts as on the way.'],
  'kc.rv.note': ['送货单', 'Delivery note'],
  'kc.rv.note_must': ['有不对的要拍', 'Something is off: take a photo'],
  'kc.rv.note_done': ['已拍', 'Taken'],
  'kc.rv.back': ['返回改', 'Back to edit'],
  'kc.rv.post_n': ['确认入库 · {n} 样', 'Take in · {n} items'],
  'kc.rv.post_pay': ['确认入库 · 付 {amount}', 'Take in · pay {amount}'],
  'kc.rv.done': ['{no} 已入库', '{no} taken in'],
  'kc.rv.told': ['已经告诉店主', 'The owner has been told'],
  'kc.rv.told_open': ['订货单还开着，等补货。', 'The order stays open for the rest.'],
  'kc.rv.told_closed': ['剩下的不要了，订货单已关。', 'The rest is not wanted: the order is closed.'],
  'kc.rv.driver': ['送货的人还在吗？', 'Is the driver still here?'],
  'kc.rv.driver_hint': ['让他看一眼拒收的东西，带走。拒收的没入库，不用再报损。',
    'Show them what was refused and let them take it back. Refused goods were not taken in: no waste to report.'],
  'kc.rv.fix_later': ['写错了：7 天内经理可以在后台更正一次。', 'Written wrong? A manager can correct it once in the back office within 7 days.'],
  'kc.rv.done_ok': ['好的', 'OK'],
  'kc.rv.qty': ['数量', 'Qty'],
  'kc.rv.price_per': ['单价 / {unit}', 'Price / {unit}'],
  'kc.rv.amount': ['小计', 'Amount'],
  'kc.rv.last_same': ['默认填这家上次的价 {price} · 改了也行', 'This supplier’s last price {price} is filled in · change it if need be'],
  'kc.rv.last_store': ['默认填店里最近的进价 {price} · 照送货单核对一下', 'The store’s last price {price} is filled in · check it against the delivery note'],
  'kc.rv.up': ['上次 {price} · 贵了 {pct}% · 照送货单核对一下', 'Last {price} · {pct}% dearer · check it against the delivery note'],
  'kc.rv.up_pill': ['贵 {pct}%', '+{pct}%'],
  'kc.rv.no_last': ['这家没有上次的价，照送货单填单价或小计；真是送的就勾“送的，不要钱”。',
    'No last price from this supplier: write the price or the amount on the delivery note; if it was given for nothing, tick “Given, free”.'],
  'kc.rv.no_price': ['单价没填', 'No price'],
  'kc.rv.gift': ['送的，不要钱', 'Given, free'],
  'kc.rv.gift_hint': ['勾了才能按 0 入库', 'Only then is it taken in at 0'],
  'kc.rv.gift_pill': ['送的', 'Free'],
  'kc.rv.order_no_price': ['订货单没写价，照送货单填单价', 'The order has no price: write the one on the delivery note'],
  'kc.rv.pay_head': ['{name}是现结 · 合计 {amount}', '{name} is paid on delivery · total {amount}'],
  'kc.rv.pay_me': ['我从钱箱付了 {amount}', 'I paid {amount} from the drawer'],
  'kc.rv.pay_hint': ['拍收据 · 记进钱箱和交班点钞 · 你每次最多能付 {limit}',
    'A photo of the receipt · it goes into the drawer and the shift count · you may pay up to {limit} at a time'],
  'kc.rv.pay_big': ['金额太大（你每次最多能付 {limit}），让店主付', 'Too much for you ({limit} at most at a time): let the owner pay'],
  'kc.rv.pay_receipt': ['收据', 'Receipt'],
  'kc.rv.why.broken': ['破了漏了', 'Broken or leaking'],
  'kc.rv.why.expired': ['过期', 'Expired'],
  'kc.rv.why.stale': ['不新鲜', 'Not fresh'],
  'kc.rv.why.wrong': ['不是订的牌子', 'Not the brand ordered'],
  'kc.rv.reasons': ['拒收原因', 'Reasons to refuse goods'],
  'kc.rv.reasons_hint': ['收货时“有坏的，拒收”给店员点的原因，一行一个，最多 12 个', 'What staff tap when refusing goods: one a line, 12 at most'],
  'kc.rv.reasons_reset': ['恢复默认', 'Back to the defaults'],
  'kc.rv.pay_tick': ['收货时从钱箱付现结货款', 'Pays cash suppliers from the drawer on delivery'],
  'kc.rv.pay_limit': ['每次最多', 'Up to, each time'],
  'kc.rv.pay_tick_hint': ['只付现结的供应商、要拍收据，记进钱箱和交班点钞', 'Cash suppliers only, with a photo of the receipt; it goes into the drawer and the shift count'],
  'kc.err.PRICE_REQUIRED': ['有一行没有单价：照送货单填单价或小计；送的要勾“送的，不要钱”', 'A line has no price: write the price or the amount on the delivery note; tick “Given, free” for goods given for nothing'],
  'kc.err.PAY_PHOTO': ['从钱箱付了钱要拍收据', 'Take a photo of the receipt for money paid from the drawer'],
  'kc.err.NOTE_PHOTO': ['有不对的，要拍送货单', 'Something is off: take a photo of the delivery note'],
  'kc.err.REJECT_PHOTO': ['拒收的要拍一张照片', 'Take a photo of what is refused'],
  'kc.err.PAY_NOT_TOTAL': ['要付这张单的全部金额', 'Pay the whole of this receipt'],
  'kc.err.PAY_OVER_LIMIT': ['超过你每次能付的上限，让店主付', 'More than you may pay at a time: let the owner pay'],
})
