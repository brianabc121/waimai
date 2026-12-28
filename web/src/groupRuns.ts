// 商家拼单 in the back office (docs/MERCHANT_GROUP_ORDER_DESIGN.md §5–§8.1,
// §14.4): the store's runs, their orders and transfers, the store's pay
// codes, and the texts of these pages (prefix gr.).
import { ApiError, del, get, patch, post, put } from './api'
import { extend, has, money, t, whenText } from './i18n'
import { storeURL } from './site'
import { channelName } from './checkout'
import { runShort } from './runCore'

export type RunMode = 'drop' | 'pickup' | 'own'
export type RunStatus = 'open' | 'closed' | 'failed' | 'cancelled' | 'done'
export interface RunItem { item_id: number; name: string; cap: number | null; taken: number }
export interface GroupRun {
  id: number; code: string; brand_id: number; mode: RunMode
  place_name: string; place_line: string; place_lat: number | null; place_lng: number | null; place_shelf: string
  serve_at: string; closes_at: string; fee: number; min_order: number
  need_orders: number | null; need_amount: number | null; max_orders: number | null
  items: RunItem[]; note: string; on_page: boolean; wait_minutes: number; pay: 'any' | 'first'
  status: RunStatus; end_reason?: string; ended_at?: string
  currency: string; timezone: string; brand_name: string; store_no: number; slug: string; logo?: string
  orders: number; goods: number; created_at: string
  // of them, those that count for it to go ahead (of one paid first: paid, or the transfer waits)
  counted: number; counted_goods: number
  // its saved place, and the day of the place's weekly plan that started it (SJ32, SJ33)
  place_id?: number; plan_day?: string
}
export interface RunItemIn { item_id: number; cap: number | null }
export interface GroupRunIn {
  brand_id: number; mode: RunMode; place_name: string; place_line: string; place_lat: number | null; place_lng: number | null; place_shelf: string
  serve_at: string; closes_at: string | null; fee: number; min_order: number
  need_orders: number | null; need_amount: number | null; max_orders: number | null
  items: RunItemIn[]; note: string; on_page: boolean; wait_minutes: number; pay: 'any' | 'first'
}
export interface PayClaim { id: number; channel_id: number; method: string; amount: number; ref: string; file_id: number; status: 'submitted' | 'confirmed' | 'refused'; created_at: string; decided_at?: string }
export interface RunGood { name: string; opts?: string; qty: number; note?: string }
export interface RunOrder {
  order_id: number; public_no: string; order_no: string; run_no: number; name: string; status: string; total: number; unit: string
  due: number; paid: boolean; claim?: PayClaim; goods: RunGood[]
  // of an order that is off: what is still to go back to the customer
  owed_back?: number
}
export interface PayCode { channel_id: number; name: string; names?: Record<string, string>; icon_url?: string; file_id: number; holder: string; account: string; updated_at?: string }

export const runsBase = (bid: number) => `/merchant/branches/${bid}/group-runs`
export const listRuns = async (bid: number) => (await get<{ runs: GroupRun[] }>(runsBase(bid))).runs
export const getRun = (bid: number, id: number) => get<GroupRun>(`${runsBase(bid)}/${id}`)
export const startRun = (bid: number, x: GroupRunIn, key: string) => post<GroupRun>(runsBase(bid), x, { 'Idempotency-Key': key })
export const editRun = (bid: number, id: number, x: GroupRunIn) => patch<GroupRun>(`${runsBase(bid)}/${id}`, x)
// the goods a brand's group order may name
export const runGoods = async (bid: number, brand: number) => (await get<{ items: number[] }>(`/merchant/branches/${bid}/run-goods/${brand}`)).items
export const runOrders = async (bid: number, id: number) => (await get<{ orders: RunOrder[] }>(`${runsBase(bid)}/${id}/orders`)).orders
export const closeRun = (bid: number, id: number) => post<GroupRun>(`${runsBase(bid)}/${id}/close`)
export const cancelRun = (bid: number, id: number, reason: string) => post<GroupRun>(`${runsBase(bid)}/${id}/cancel`, { reason })
export const postponeRun = (bid: number, id: number, serveAt: string) => post<GroupRun>(`${runsBase(bid)}/${id}/postpone`, { serve_at: serveAt })
// the store's word on the transfer it looked at: which one goes with it
export const decidePay = async (bid: number, id: number, orderId: number, claim: number, ok: boolean) =>
  (await post<{ orders: RunOrder[] }>(`${runsBase(bid)}/${id}/orders/${orderId}/pay`, { claim, ok })).orders
export const payCodes = async (bid: number) => (await get<{ codes: PayCode[] }>(`/merchant/branches/${bid}/pay-codes`)).codes
export const savePayCode = async (bid: number, channel: number, x: { file_id: number; holder: string; account: string }) =>
  (await put<{ codes: PayCode[] }>(`/merchant/branches/${bid}/pay-codes/${channel}`, x)).codes
export const removePayCode = async (bid: number, channel: number) => (await del<{ codes: PayCode[] }>(`/merchant/branches/${bid}/pay-codes/${channel}`)).codes
export const payFilePath = (bid: number, id: number) => `/merchant/branches/${bid}/pay-files/${id}`
export const codeName = (c: PayCode) => channelName({ id: c.channel_id, name: c.name, names: c.names } as never, c.name)

// runLink is the run's link (SJ14): the brand's own page, /go/<code>.
export const runLink = (r: Pick<GroupRun, 'store_no' | 'slug' | 'code'>) => `${storeURL({ store_no: r.store_no, slug: r.slug })}/go/${r.code}`

// runWhen is "今天 12:00" on the store's clock.
export const runWhen = (iso: string, tz: string) => whenText(iso, tz)
// runTitle is what the run is: "今天 12:00 送到 Ayala Tower One", "今天 18:30 到店自取".
export function runTitle(r: Pick<GroupRun, 'mode' | 'place_name' | 'serve_at' | 'timezone'>): string {
  const when = runWhen(r.serve_at, r.timezone)
  return r.mode === 'drop' ? t('gr.title_drop', { when, place: r.place_name }) : t('gr.title_' + r.mode, { when })
}
// what it still needs to go ahead (SJ7): '' when it needs nothing more
export function runNeeds(r: GroupRun): string {
  const x = runShort(r)
  return !x ? '' : x.orders ? t('gr.need_n', { n: x.orders }) : t('gr.need_amount', { s: money(x.amount!, r.currency) })
}
// the run's state in a word or two, for the list
export function runState(r: GroupRun): { text: string; tone: '' | 'ok' | 'warn' | 'bad' } {
  if (r.status === 'open') {
    const needs = runNeeds(r)
    if (needs) return { text: needs, tone: 'warn' }
    if (r.need_orders != null || r.need_amount != null) return { text: t('gr.st.made'), tone: 'ok' }
    return { text: t('gr.st.open'), tone: '' }
  }
  if (r.status === 'failed') return { text: t('gr.st.failed'), tone: 'bad' }
  return { text: t('gr.st.' + r.status), tone: r.status === 'cancelled' ? 'bad' : r.status === 'closed' ? 'ok' : '' }
}
export const liveOrder = (o: RunOrder) => o.status === 'pending' || o.status === 'accepted'

// What the kitchen makes in all, of the orders still on (SJ25): by goods
// and what was chosen of them, most first; the flavours and notes written
// for them after, each with how many ("少糖 ×2 · 不要葱 ×1").
export interface PrepRow { name: string; opts: string; qty: number; notes: string }
export function runPrep(orders: RunOrder[]): PrepRow[] {
  const sum = new Map<string, { name: string; opts: string; qty: number; notes: Map<string, number> }>()
  for (const o of orders) if (liveOrder(o)) for (const g of o.goods) {
    const k = g.name + '\u0000' + (g.opts ?? '')
    const x = sum.get(k) ?? { name: g.name, opts: g.opts ?? '', qty: 0, notes: new Map<string, number>() }
    x.qty += g.qty
    if (g.note) x.notes.set(g.note, (x.notes.get(g.note) ?? 0) + g.qty)
    sum.set(k, x)
  }
  return [...sum.values()].sort((a, b) => b.qty - a.qty || a.name.localeCompare(b.name))
    .map(x => ({ name: x.name, opts: x.opts, qty: x.qty, notes: [...x.notes].map(([n, q]) => `${n} ×${q}`).join(' · ') }))
}
// "07": a run's number as it is called out and printed
export const runNoText = (n: number) => String(n).padStart(2, '0')
// the bag's name (SJ26): the first letter and two stars, "王**"
export const bagName = (name: string) => name ? [...name.trim()][0] + '**' : ''
// the page that prints the run's list to make, or its bags' labels
export const runPrintPath = (bid: number, id: number, what: 'prep' | 'labels') => `/run-print/${id}?b=${bid}&what=${what}`

// runError says what the server refused, in the page's words.
export function runError(e: unknown): string {
  if (e instanceof ApiError) {
    const k = 'gr.e.' + e.code
    if (has(k)) return t(k, { n: Number((e.details as { limit?: number } | undefined)?.limit ?? 10) })
    return e.message
  }
  return (e as Error).message
}

extend({
  'gr.nav': ['拼单', 'Group orders'],
  'gr.sub': ['大家各点各的、各付各的，到点一起做、一起送', 'Everyone orders and pays on their own; all are made and sent together'],
  'gr.head_n': ['进行中 {n}', '{n} open'],
  'gr.new': ['发起拼单', 'New group order'],
  'gr.pay_codes': ['收款码', 'Pay codes'],
  'gr.t.open': ['进行中', 'Open'], 'gr.t.closed': ['已截单', 'Closed'], 'gr.t.done': ['已结束', 'Done'], 'gr.t.cancelled': ['已取消', 'Cancelled'],
  'gr.none': ['还没有拼单。发一个：定好地点和时间，把链接和海报发出去，大家各点各的。', 'No group orders yet. Start one: set the place and time, then share the link and poster.'],
  'gr.none_tab': ['这里没有拼单', 'None here'],
  'gr.pick': ['选一个拼单看名单', 'Pick a group order to see its orders'],
  'gr.rule': ['一个门店同时最多 10 个没截单的拼单；同一个地点、同一个时间只能有一个。', 'A store has at most 10 open group orders, one for a place and time.'],
  'gr.title_drop': ['{when} 送到 {place}', '{when} to {place}'],
  'gr.title_pickup': ['{when} 到店自取', '{when} pickup at the store'],
  'gr.title_own': ['{when} 送到各自地址', '{when} to everyone\'s address'],
  'gr.m.drop': ['送到一个地点', 'To one place'], 'gr.m.pickup': ['到店自取', 'Pickup at the store'], 'gr.m.own': ['送到各自地址', 'To each address'],
  'gr.m.drop_h': ['大家下楼拿', 'Everyone collects it there'], 'gr.m.pickup_h': ['同一个时间来拿', 'Collected at one time'], 'gr.m.own_h': ['配送费照平时', 'Usual delivery fees'],
  'gr.closes': ['{t} 截单', 'Closes {t}'],
  'gr.left_min': ['还剩 {n} 分钟', '{n} min left'],
  'gr.left_h': ['还剩 {h} 小时 {m} 分', '{h} h {m} min left'],
  'gr.fee_each': ['每人配送费 {s}', 'Delivery {s} each'],
  'gr.min_each': ['每单起送 {s}', 'Minimum {s} an order'],
  'gr.need_orders': ['至少 {n} 单成团', 'Needs {n} orders'],
  'gr.need_total': ['合计满 {s} 成团', 'Needs {s} in all'],
  'gr.max': ['最多 {n} 单', 'At most {n} orders'],
  'gr.shelf': ['放餐处：{s}', 'Left at: {s}'],
  'gr.pay_first_tag': ['必须先付款', 'Paid first'],
  'gr.pay_any_tag': ['可以货到付款', 'Pay on arrival'],
  'gr.need_n': ['还差 {n} 单成团', '{n} more orders needed'],
  'gr.need_amount': ['还差 {s} 成团', '{s} more needed'],
  'gr.st.open': ['等截单', 'Taking orders'], 'gr.st.made': ['已成团 · 等截单', 'Going ahead · taking orders'],
  'gr.st.closed': ['已截单', 'Closed'], 'gr.st.done': ['已结束', 'Done'], 'gr.st.cancelled': ['已取消', 'Cancelled'], 'gr.st.failed': ['没成团，已取消', 'Too few orders, cancelled'],
  'gr.a.close': ['现在截单', 'Close now'], 'gr.a.postpone': ['推迟送达', 'Postpone'], 'gr.a.edit': ['改', 'Edit'], 'gr.a.share': ['分享', 'Share'], 'gr.a.cancel': ['取消拼单', 'Cancel it'],
  'gr.close_ask': ['现在截单？截单后不能再下单；{rule}', 'Close it now? No more orders after this; {rule}'],
  'gr.close_short': ['现在{s}：截单会把所有的单都取消。确定现在截单？', 'It is short now ({s}): closing cancels every order. Close it now?'],
  'gr.close_rule': ['成团的单自动接单、整批进后厨，不够就全部取消。', 'if it goes ahead, its orders are accepted and go to the kitchen; if not, all are cancelled.'],
  'gr.close_rule_first': ['付清的单自动接单，没付也没传截图的单取消，传了截图的等你看。', 'paid orders are accepted, unpaid ones without a screenshot are cancelled, screenshots wait for you.'],
  'gr.s.orders': ['单', 'orders'], 'gr.s.orders_need': ['单（{s}）', 'orders ({s})'], 'gr.s.room': ['还能接', 'room left'], 'gr.s.room_any': ['不限单数', 'no limit'],
  'gr.s.goods': ['商品合计', 'goods in all'], 'gr.s.cash_h': ['到了要收现金', 'cash to collect'],
  'gr.s.wait': ['{n} 单', '{n}'], 'gr.s.wait_h': ['等你看转账截图', 'transfers to check'], 'gr.s.unpaid_h': ['还没付', 'not paid yet'],
  'gr.tab.list': ['名单', 'Orders'], 'gr.tab.prep': ['备餐汇总', 'To make'],
  'gr.c.no': ['取餐号', 'No.'], 'gr.c.who': ['顾客 · 怎么找你', 'Customer · where'], 'gr.c.goods': ['商品', 'Items'], 'gr.c.total': ['应付', 'Total'], 'gr.c.pay': ['付款', 'Payment'],
  'gr.p.balance': ['余额已付', 'Paid by balance'], 'gr.p.cash': ['到了付 {s}', 'Pays {s} on arrival'], 'gr.p.paid': ['已付清', 'Paid'],
  'gr.p.due': ['要转 {s}', '{s} to transfer'], 'gr.p.waiting': ['有截图，等你看', 'Screenshot to check'], 'gr.p.refused': ['没收到（可重传）', 'Not received (may resend)'],
  'gr.p.look': ['看截图', 'Check'],
  'gr.p.back': ['要退给顾客 {s}', '{s} to give back'],
  'gr.o.cancelled': ['已取消', 'Cancelled'], 'gr.o.rejected': ['已拒单', 'Rejected'],
  'gr.list_none': ['还没有人下单。把链接和海报发出去吧。', 'No orders yet. Share the link and the poster.'],
  'gr.list_foot': ['取消了的号不补、不重排', 'Numbers of cancelled orders are not reused'],
  'gr.prep_h': ['到现在 {n} 单', '{n} orders so far'],
  'gr.prep_none': ['还没有要做的', 'Nothing to make yet'],
  'gr.print.prep': ['打印备餐单', 'Print the list to make'], 'gr.print.labels': ['打印袋子标签', 'Print the bag labels'],
  'gr.print.labels_h': ['每单一张，贴在袋子上；骑手照着取餐号核对', 'One for each order, on its bag; the rider checks the numbers'],
  'gr.pr.prep_h': ['备餐单', 'To make'], 'gr.pr.orders': ['{n} 单', '{n} orders'], 'gr.pr.closes': ['{at} 截单', 'closes {at}'],
  'gr.pr.nos': ['取餐号：{list}', 'Numbers: {list}'], 'gr.pr.tag': ['拼单', 'Group order'],
  'gr.pr.checking': ['转账等确认，别收现金', 'Transfer being checked: take no cash'], 'gr.pr.unpaid': ['还没付，别收现金', 'Not paid: take no cash'],
  'gr.pr.paid': ['已付清', 'Paid'], 'gr.pr.take': ['到了收 {s}', 'Take {s}'], 'gr.pr.go': ['打印', 'Print'],
  'gr.tip': ['截单前这些单不进“待接单”、不响铃。{t} 截单：{rule}', 'Until it closes these orders stay out of "new orders" and do not ring. At {t}: {rule}'],
  'gr.items_left': ['{name} 还剩 {n} 份', '{name}: {n} left'],
  'gr.items_taken': ['{name} 已点 {n} 份', '{name}: {n} ordered'],
  'gr.end_why': ['原因：{s}', 'Why: {s}'],
  // postpone, cancel
  'gr.pp.title': ['推迟送达', 'Postpone'],
  'gr.pp.h': ['每个人都会收到通知，已下的单预约时间跟着改，金额不变。', 'Everyone is told; their orders move to the new time; no amount changes.'],
  'gr.pp.go': ['推迟', 'Postpone'],
  'gr.cc.title': ['取消整个拼单', 'Cancel the group order'],
  'gr.cc.h': ['所有单都取消：用过的券和店铺余额退回，转账付了的照常提示退款；每个人收到通知和原因。', 'All its orders are cancelled: coupons and balances go back, transfers are refunded as usual; everyone is told why.'],
  'gr.cc.reason': ['原因（顾客会看到）', 'Why (customers see it)'],
  'gr.cc.go': ['取消拼单', 'Cancel it'],
  'gr.back': ['返回', 'Back'],
  // the transfer
  'gr.pc.title': ['{no} 号 · {name} 的转账', 'No. {no} · {name}\'s transfer'],
  'gr.pc.way': ['转到 {s}', 'To {s}'],
  'gr.pc.ref': ['交易号 {s}', 'Reference {s}'],
  'gr.pc.at': ['{t} 传的', 'Sent {t}'],
  'gr.pc.h': ['对着收款账户的到账记录看金额和时间，确认收到再点“已收款”。', 'Check the amount and time against the account before saying it came.'],
  'gr.pc.ok': ['已收款', 'Received'],
  'gr.pc.no': ['没收到', 'Not received'],
  'gr.pc.no_ask': ['没收到这笔转账？截单前顾客可以重传截图；截单后这张单会取消。', 'Not received? Before the deadline the customer may send another; after it, the order is cancelled.'],
  'gr.pc.gone_h': ['这张单已经取消了。对着收款账户看：钱到了点“已收款”，订单会提示把钱退给顾客；没到点“没收到”。', 'This order is off. Check the account: if the money came, say so and the order shows it to give back; if not, say it did not.'],
  'gr.pc.gone_no_ask': ['没收到这笔转账？这张单已经取消，点了就不再提醒退钱。', 'Not received? The order is off: nothing will be shown to give back.'],
  'gr.pc.gone_n': ['有 {n} 笔转账还没看：单已经取消，钱到了要退给顾客。', '{n} transfers not looked at: the orders are off, so money that came goes back.'],
  'gr.pc.moved': ['这张单的转账变了，请重新看截图', 'This order\'s transfer changed: look at the screenshot again'],
  'gr.pc.loading': ['正在打开截图…', 'Opening the screenshot…'],
  // share
  'gr.sh.title': ['分享拼单', 'Share the group order'],
  'gr.sh.tip': ['保存海报打印贴在大堂，或者复制链接发到 WhatsApp、微信群、Facebook。拿到链接的人登录就能下单，不用进粉丝群。', 'Save the poster to print, or copy the link to WhatsApp, WeChat or Facebook. Anyone with it can order after signing in.'],
  'gr.sh.save': ['保存海报', 'Save poster'], 'gr.sh.share': ['分享', 'Share'], 'gr.sh.copy': ['复制链接', 'Copy link'],
  'gr.sh.groups': ['发到客户群', 'Send to the groups'],
  'gr.sh.copied': ['已复制链接', 'Link copied'], 'gr.sh.saved': ['海报已保存', 'Poster saved'], 'gr.sh.drawing': ['正在画海报…', 'Drawing the poster…'],
  'gr.sh.failed': ['海报没画出来，可以先复制链接', 'The poster failed; copy the link instead'],
  'gr.sh.text': ['{brand} 拼单：{title}，{closes}', '{brand} group order: {title}, {closes}'],
  'gr.ps.tag': ['拼单 · 商家发起 · 各付各的', 'Group order · by the store · each pays their own'],
  'gr.ps.scan': ['手机相机扫一扫，登录就能点单', 'Scan with a phone camera to order'],
  'gr.ps.code': ['拼单码 {code}', 'Code {code}'],
  // the form
  'gr.f.new': ['发起拼单', 'New group order'], 'gr.f.edit': ['改拼单', 'Edit group order'],
  'gr.f.mode': ['怎么拿', 'How'], 'gr.f.brand': ['品牌', 'Brand'],
  'gr.f.place': ['地点', 'Place'], 'gr.f.pick': ['在地图上选点', 'Pick on the map'], 'gr.f.repick': ['换个地点', 'Change place'],
  'gr.f.place_name': ['顾客看到的地点名', 'The place\'s name customers see'], 'gr.f.place_name_ph': ['例如 Ayala Tower One 一楼大堂', 'e.g. Ayala Tower One lobby'],
  'gr.f.shelf': ['放餐处：没人来取时放这里（选填）', 'Where to leave food nobody collects (optional)'], 'gr.f.shelf_ph': ['例如 大堂前台左边的架子', 'e.g. the shelf left of the front desk'],
  'gr.f.terms_in': ['在配送范围里 · 这里平时配送费 {fee}、起送 {min}', 'In the delivery area · usual fee {fee}, minimum {min}'],
  'gr.f.terms_out': ['这里不在配送范围，确定送吗？拼单的配送费是你自己定的。', 'This is outside the delivery area. Deliver anyway? You set the fee for the group order.'],
  'gr.f.serve': ['送达时间', 'Time'], 'gr.f.serve_pickup': ['取餐时间', 'Pickup time'],
  'gr.f.closes': ['截单', 'Closes'], 'gr.f.closes_h': ['默认送达前 60 分钟；最晚送达前 20 分钟。截单后不能再下单。', 'An hour before by default, 20 minutes before at the latest. No orders after it.'],
  'gr.f.fee': ['每人配送费', 'Delivery fee each'], 'gr.f.fee_h': ['每张单收这么多；有人下单以后不能改', 'Each order pays this; fixed once someone orders'], 'gr.f.fee_usual': ['平时 {fee}', 'Usually {fee}'],
  'gr.f.min': ['每单起送', 'Minimum each'], 'gr.f.min_h': ['不看店铺和区域的起送', 'Instead of the store\'s and the areas\' minimums'],
  'gr.f.need': ['成团', 'Go ahead if'], 'gr.f.need_none': ['不设', 'Always'], 'gr.f.need_orders': ['至少几单', 'At least N orders'], 'gr.f.need_amount': ['商品合计至少', 'Goods worth at least'],
  'gr.f.need_h': ['截单时不够就所有单自动取消，付过的照拒单退回', 'Too few at the deadline and all orders are cancelled and refunded'],
  'gr.f.max': ['最多几单', 'At most'], 'gr.f.max_h': ['按厨房做得过来的填；满了顾客就下不了单。留空不限', 'What the kitchen can make; empty for no limit'],
  'gr.f.items': ['卖什么', 'What it sells'], 'gr.f.items_all': ['全部外卖商品', 'Everything'], 'gr.f.items_some': ['只卖这几样', 'Only these'],
  'gr.f.items_h': ['只卖这几样时，每样可以限份数', 'Each may have a limit'],
  'gr.f.items_search': ['搜商品', 'Search items'], 'gr.f.cap': ['限份', 'Limit'], 'gr.f.cap_none': ['不限', 'No limit'],
  'gr.f.note': ['一句话', 'A line'], 'gr.f.note_ph': ['例如 中午 12 点送到大堂，每人配送费只要 ₱10，11 点截单～', 'e.g. Lunch at 12 in the lobby, just ₱10 delivery, order by 11'],
  'gr.f.pay': ['付款', 'Payment'], 'gr.f.pay_any': ['可以货到付款', 'Pay on arrival allowed'], 'gr.f.pay_any_h': ['和平时一样', 'As usual'],
  'gr.f.pay_first': ['必须先付款', 'Paid first'], 'gr.f.pay_first_h': ['扫收款码转账或店铺余额，截单时没付的取消', 'By transfer to your pay code or balance; unpaid orders are cancelled at the deadline'],
  'gr.f.no_codes': ['先在“设置 → 收款码”给 GCash 这类线上方式传一张收款码，才能选必须先付款。', 'Upload a pay code for an online way under Settings → Pay codes first.'],
  'gr.f.to_codes': ['去传收款码', 'Upload a code'],
  'gr.f.codes': ['顾客转到：{s}', 'Customers transfer to: {s}'],
  'gr.f.on_page': ['在店铺页显示', 'Show on the store page'], 'gr.f.on_page_h': ['不勾也有链接和海报，发出后马上能拿', 'The link and poster are there either way'],
  'gr.f.locked': ['已经有人下单：地点、配送费、起送、成团和付款方式不能改；送达时间用“推迟送达”改。可以改一句话、加商品、加大上限、延长截单。', 'People have ordered: the place, fee, minimum, condition and payment stay; move the time with Postpone. The line, more items, larger limits and a later deadline may change.'],
  'gr.f.go': ['发出拼单', 'Start it'], 'gr.f.save': ['保存', 'Save'],
  'gr.f.preview': ['顾客看到的样子', 'What customers see'],
  'gr.f.after': ['发出以后', 'Once started'],
  'gr.f.after_link': ['链接', 'Link'], 'gr.f.after_link_v': ['{s}/go/…（发出后生成）', '{s}/go/… (made on start)'],
  'gr.f.after_poster': ['海报', 'Poster'], 'gr.f.after_poster_v': ['店名、地点、送达和截单时间、配送费、二维码，能下载打印', 'Store, place, times, fee and a QR code, to print'],
  'gr.f.after_who': ['谁能下单', 'Who orders'], 'gr.f.after_who_v': ['拿到链接的人登录就能下，不用进粉丝群', 'Anyone with the link, after signing in'],
  'gr.f.card_more': ['我也要', 'Join'],
  'gr.f.card_room': ['已有 {n} 单 · 还能接 {m} 单', '{n} orders · room for {m}'],
  'gr.f.card_n': ['已有 {n} 单', '{n} orders'],
  'gr.f.place_need': ['先在地图上选好地点', 'Pick the place on the map first'],
  'gr.f.items_off': ['{n} 个商品这个品牌不卖，已经去掉', '{n} items this brand does not sell were taken off'],
  'gr.f.items_need': ['选了“只卖这几样”，至少选一样', 'Pick at least one item'],
  // what the server refused
  'gr.e.RUN_NO_CODE': ['必须先付款要先传收款码（设置 → 收款码）', 'Upload a pay code first (Settings → Pay codes)'],
  'gr.e.RUN_LOCKED': ['已经有人下单，这一项不能这样改', 'People have ordered: this cannot change that way'],
  'gr.e.RUN_CLOSED': ['拼单已经截单或取消了', 'The group order has closed or ended'],
  'gr.e.RUN_NOT_FOUND': ['没有这个拼单', 'No such group order'],
  'gr.e.RUN_MANY': ['一个门店同时最多 {n} 个没截单的拼单', 'A store has at most {n} open group orders'],
  'gr.e.RUN_SAME': ['这个地点、这个时间已经有一个拼单了', 'There is a group order for this place and time already'],
  'gr.e.RUN_TIME': ['截单最早是现在 10 分钟后，最晚是送达前 20 分钟；推迟只能往后', 'The deadline is 10+ minutes from now and 20+ minutes before the time; postponing only moves later'],
  'gr.e.SCHEDULE_INVALID': ['这个时间店铺不营业，或者太近、超过 7 天', 'The store is closed then, or it is too soon or over 7 days away'],
  'gr.e.SERVICE_UNAVAILABLE': ['这个品牌没开外卖或自取', 'The brand does not take these orders'],
  'gr.e.RUN_UNPAID': ['这张单要先付清才能接单', 'The order must be paid first'],
  'gr.e.PAY_CHANGED': ['这张单的应付变了，截图的金额对不上', 'The amount due changed; the screenshot no longer matches'],
  'gr.e.RUN_PAY_OTHER': ['顾客又传了一张新截图，请看新的那张', 'The customer sent another screenshot: look at that one'],
  'gr.e.INVALID_STATE': ['这张截图已经处理过了', 'This screenshot was dealt with already'],
  'gr.e.RUN_LEFT': ['有的单已经送出或被取走了，不能再推迟', 'Some orders are already out or picked up: the time cannot move now'],
  'gr.e.RUN_GONE': ['有的单已经出餐或送出了，不能整个取消；在订单里一张张处理', 'Some orders are already out: deal with them one by one in Orders'],
  'gr.e.VALIDATION': ['有一项没填对，看看地点名、时间和数字', 'Something is not right: check the names, times and numbers'],
  // the store's pay codes (SJ43)
  'gr.pk.title': ['收款码', 'Pay codes'],
  'gr.pk.h': ['给“必须先付款”的拼单用：顾客扫你的码转账、传截图，你在拼单页点“已收款”。不公开，只有下了单还没付的顾客在自己的订单页看得到。', 'For group orders paid first: customers scan your code, transfer and send a screenshot; you say it came on the group order\'s page. Only those who still owe see it.'],
  'gr.pk.none': ['店铺没开线上付款方式。在上面的“付款方式”里打开 GCash 这类方式。', 'The store has no online ways open. Turn one on in Payment methods above.'],
  'gr.pk.up': ['传收款码', 'Upload code'], 'gr.pk.change': ['换一张', 'Replace'], 'gr.pk.remove': ['不用了', 'Remove'],
  'gr.pk.remove_ask': ['不用这张收款码了？必须先付款的拼单就不能再选这种方式。', 'Remove this code? Customers can no longer transfer this way.'],
  'gr.pk.holder': ['收款人（选填）', 'Holder (optional)'], 'gr.pk.account': ['账号（选填）', 'Account (optional)'],
  'gr.pk.save': ['保存', 'Save'], 'gr.pk.saved': ['已保存', 'Saved'],
  'gr.pk.no_pic': ['还没传', 'None yet'],
  'gr.pk.pic_h': ['传清楚的二维码图片（JPG/PNG），会转成 JPG、600 KB 以内', 'A clear picture of the code (JPG/PNG), kept under 600 KB'],
  'gr.pk.big': ['图片太大了，换一张小一点的', 'The picture is too large'],
})
