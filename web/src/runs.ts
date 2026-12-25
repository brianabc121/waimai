// 商家拼单 as customers see it (docs/MERCHANT_GROUP_ORDER_DESIGN.md §6, §7,
// §8.1): a run's page by its link, the store's page while ordering in one
// (?run=), its strip on the store's page, checkout and the order's page.
// The amounts are all the server's: the pages here add nothing up. The
// store's own pages are in groupRuns.ts (prefix gr.); these words are rn.
import { ApiError, get, post, upload } from './api'
import { extend, has, money, t, whenText } from './i18n'
import { serverNow } from './serverClock'
import { runShort } from './runCore'

export type RunMode = 'drop' | 'pickup' | 'own'
export type RunStatus = 'open' | 'closed' | 'failed' | 'cancelled' | 'done'
export interface RunItem { item_id: number; name: string; cap: number | null; taken: number }
export interface RunLine { no: number; who: string; goods: string; mine?: boolean }
// a run as anyone with its link reads it (SJ15)
export interface RunPublic {
  id: number; code: string; slug: string; store: string; logo: string; mode: RunMode
  place_name?: string; place_line?: string
  serve_at: string; closes_at: string; fee: number; min_order: number; currency: string; timezone: string
  need_orders?: number; need_amount?: number; max_orders?: number
  orders: number; goods: number; items: RunItem[]; note?: string
  // of them, those that count for it to go ahead (of one paid first: paid, or the transfer waits)
  counted: number; counted_goods: number
  status: RunStatus; end_reason?: string; lines: RunLine[]
  my_order?: number; my_run_no?: number; my_token?: string
  brand_id: number; wait_minutes: number; pay: 'any' | 'first'
  place_code?: string
}
// a run on the store's page (SJ17)
export interface RunStrip { code: string; mode: RunMode; place_name?: string; serve_at: string; closes_at: string; fee: number }
// the run of a quote or an order
export interface RunBrief { id: number; code: string; mode: RunMode; place_name?: string; serve_at: string; closes_at: string; fee: number; min_order: number; pay: 'any' | 'first'; status?: RunStatus }
export interface RunPayWay { channel_id: number; name: string; names?: Record<string, string>; icon_url?: string; holder: string; account: string; pic?: number }
export interface RunClaim { id: number; channel_id: number; method: string; amount: number; ref: string; file_id: number; status: 'submitted' | 'confirmed' | 'refused'; created_at: string }
export interface RunPay { due: number; paid: boolean; ways: RunPayWay[]; claim?: RunClaim; closes_at: string }

// a store's saved place by its lasting code, /go/p/<code> (SJ32): the runs
// there now, when the next is, and whether one is told; never its address
export interface PlacePublic {
  code: string; name: string; store: string; slug: string; store_no: number; logo?: string; currency: string; timezone: string
  runs: RunStrip[]; days: number[]; next?: string; watching: boolean; watchers: number
}
export const placeByCode = (code: string) => get<PlacePublic>(`/run-places/${encodeURIComponent(code)}`)
export const watchPlace = async (code: string, on: boolean) =>
  (await post<{ watching: boolean }>(`/customer/run-places/${encodeURIComponent(code)}/watch`, { on })).watching

export async function runByCode(code: string): Promise<RunPublic> {
  const v = await get<{ seat: string; run?: RunPublic }>(`/go-links/${encodeURIComponent(code)}`)
  if (v.seat !== 'run' || !v.run) throw new ApiError(404, 'RUN_NOT_FOUND', 'not a group order of a store')
  return v.run
}
export const storeRuns = async (slug: string) => (await get<{ runs: RunStrip[] }>(`/stores/${encodeURIComponent(slug)}/runs`)).runs
// the customer's side of paying first (SJ45), under the order's link
export const runCodePath = (token: string, channel: number) => `/customer/orders/${token}/run-pay/codes/${channel}`
export const sendRunProof = (token: string, jpeg: Blob) => upload<{ id: number }>(`/customer/orders/${token}/run-pay/proofs`, jpeg)
export const claimRunPay = (token: string, x: { channel_id: number; proof_id: number; ref: string; amount: number }) =>
  post(`/customer/orders/${token}/run-pay`, x)

// a weekly plan's days: "周一到周五", "周二、周四", "每天"
export function daysText(days: number[]): string {
  const d = [...days].sort((a, b) => a - b)
  if (!d.length) return ''
  if (d.length === 7) return t('rn.pl.every_day')
  const wd = t('rn.pl.wd').split(',')
  const run = d.every((x, i) => i === 0 || x === d[i - 1] + 1)
  if (run && d.length >= 3) return t('rn.pl.days_range', { a: wd[d[0] - 1], b: wd[d[d.length - 1] - 1] })
  return d.map(x => t('rn.pl.day', { d: wd[x - 1] })).join(t('rn.pl.sep'))
}

// still taking orders: open, and its deadline not passed (the clock closes it a little after)
// by the server's clock: a phone 12 minutes fast closed it early (review d70f746 F17-9)
export const runOpen = (r: { status?: RunStatus; closes_at: string }, now = serverNow()) => (r.status ?? 'open') === 'open' && Date.parse(r.closes_at) > now

// "今天 12:00 送到 Ayala Tower One", "今天 18:30 到店自取"
export function runTitle(r: { mode: RunMode; place_name?: string; serve_at: string }, tz?: string): string {
  const time = whenText(r.serve_at, tz)
  if (r.mode === 'drop') return t('rn.title_drop', { time, place: r.place_name ?? '' })
  return t(r.mode === 'pickup' ? 'rn.title_pickup' : 'rn.title_own', { time })
}
// what is left before the deadline: "38 分钟", "2 小时 5 分"
export function runLeft(closes: string, now = serverNow()): string {
  const m = Math.max(0, Math.ceil((Date.parse(closes) - now) / 60000))
  return m < 60 ? t('rn.min', { n: m }) : t('rn.hm', { h: Math.floor(m / 60), m: m % 60 })
}
// "还差 2 单成团", "还差 ₱120 成团", "已成团", '' (no condition)
export function runNeeds(r: Pick<RunPublic, 'need_orders' | 'need_amount' | 'counted' | 'counted_goods' | 'currency'>): { text: string; met: boolean } | null {
  if (!r.need_orders && !r.need_amount) return null
  const x = runShort(r)
  return { text: !x ? t('rn.met') : x.orders ? t('rn.need_n', { n: x.orders }) : t('rn.need_amt', { s: money(x.amount!, r.currency) }), met: !x }
}
// an item the run sells, with how many are left ('' none set, 0 none left)
export function runItemLeft(r: Pick<RunPublic, 'items'> | null, itemId: number): number | '' | null {
  if (!r || !r.items.length) return ''
  const it = r.items.find(i => i.item_id === itemId)
  if (!it) return null
  return it.cap == null ? '' : Math.max(0, it.cap - it.taken)
}
export function runError(e: unknown, cur?: string): string {
  if (e instanceof ApiError) {
    const k = 'rn.e.' + e.code
    if (has(k)) return t(k, { n: Number(e.details?.left ?? 0), name: String(e.details?.name ?? ''), s: money(Number(e.details?.minimum ?? 0), cur) })
    return e.message
  }
  return String(e)
}

extend({
  'rn.tag': ['拼单 · 商家发起 · 各付各的', 'Group order · by the store · each pays their own'],
  'rn.title_drop': ['{time} 送到 {place}', '{time} to {place}'],
  'rn.title_pickup': ['{time} 到店自取', '{time} pick up at the store'],
  'rn.title_own': ['{time} 送到各自地址', '{time} to each one\'s address'],
  'rn.closes': ['{time} 截单', 'Closes {time}'],
  'rn.left': ['还剩 {s}', '{s} left'],
  'rn.min': ['{n} 分钟', '{n} min'],
  'rn.hm': ['{h} 小时 {m} 分', '{h} h {m} min'],
  'rn.fee': ['每人配送费 {s}', 'Delivery {s} each'],
  'rn.min_order': ['每单起送 {s}', 'Minimum {s} an order'],
  'rn.need_n': ['还差 {n} 单成团', '{n} more orders to go ahead'],
  'rn.need_amt': ['还差 {s} 成团', '{s} more to go ahead'],
  'rn.met': ['已成团', 'Going ahead'],
  'rn.orders': ['已有 {n} 单', '{n} orders'],
  'rn.room': ['还能接 {n} 单', 'Room for {n} more'],
  'rn.full': ['满了', 'Full'],
  'rn.items': ['只卖这几样', 'Only these'],
  'rn.item_left': ['还剩 {n} 份', '{n} left'],
  'rn.item_out': ['卖完了', 'Sold out'],
  'rn.list': ['大家点了什么', 'What people ordered'],
  'rn.list_none': ['还没有人下单，你来第一个', 'Nobody has ordered yet: be the first'],
  'rn.mine_tag': ['我', 'Me'],
  'rn.pay_first': ['必须先付款：下单后扫商家的收款码转账、传截图，店铺余额够的直接扣', 'Paid first: after ordering, transfer to the store\'s code and send the screenshot; a store balance that covers it pays it'],
  'rn.pay_first_short': ['必须先付款', 'Paid first'],
  'rn.pay_any': ['可以货到付款，和平时一样', 'Pay on delivery as usual'],
  'rn.go': ['我也要', 'Count me in'],
  'rn.sign_in': ['登录后下单', 'Sign in to order'],
  'rn.mine': ['看我的订单 · 取餐号 {no}', 'My order · No. {no}'],
  'rn.st_closed': ['已截单 · {n} 单', 'Closed · {n} orders'],
  'rn.st_failed': ['没凑够，这次拼单取消了', 'Not enough orders: it is off'],
  'rn.st_cancelled': ['这次拼单取消了', 'This group order is off'],
  'rn.st_done': ['已结束', 'Over'],
  'rn.why': ['原因：{s}', 'Why: {s}'],
  'rn.store': ['去店铺看看', 'See the store'],
  'rn.share': ['分享', 'Share'],
  'rn.copied': ['链接已复制', 'Link copied'],
  'rn.login_h': ['不用进粉丝群，登录就能下单', 'No group to join: sign in and order'],
  // the store's page
  'rn.banner': ['拼单 · {title} · {closes} 截单（还剩 {left}）', 'Group order · {title} · closes {closes} ({left} left)'],
  'rn.banner_closed': ['这个拼单不能再下单了', 'This group order takes no more orders'],
  'rn.banner_back': ['拼单页', 'Its page'],
  'rn.bar_fee': ['每人配送费 {fee} · 起送 {min}', 'Delivery {fee} each · minimum {min}'],
  'rn.bar_min': ['起送 {min}', 'Minimum {min}'],
  'rn.strip': ['拼单 · {title} · {closes} 截单', 'Group order · {title} · closes {closes}'],
  'rn.closed_short': ['已截单', 'Closed'],
  'rn.o.arrived': ['已送到 {place}，凭取餐号 {no} 来拿', 'At {place}: come with number {no}'], 'rn.o.delivered': ['已送达', 'Delivered'],
  // checkout
  'rn.co.head': ['拼单 · {title}', 'Group order · {title}'],
  'rn.co.locked': ['地点和时间是拼单定的，不能改', 'The place and time are the group order\'s'],
  'rn.co.name': ['你的名字', 'Your name'],
  'rn.co.find': ['怎么找你', 'How to find you'],
  'rn.co.find_ph': ['公司、楼层、工位（选填，只有商家和骑手看到）', 'Company, floor, desk (optional, only the store and the rider see it)'],
  'rn.co.pay_first': ['这个拼单必须先付款：下单后在订单页扫码转账、传截图；截单时还没付的单会自动取消', 'This group order is paid first: after ordering, transfer on the order\'s page and send the screenshot; orders unpaid at the deadline are cancelled'],
  'rn.co.pay_transfer': ['转账付款', 'Bank or e-wallet transfer'],
  'rn.co.pay_transfer_h': ['下单后在订单页付', 'Paid on the order\'s page after ordering'],
  'rn.co.back': ['拼单页', 'Its page'],
  'rn.co.due': ['还要转账', 'To transfer'],
  // the order's page
  'rn.o.no': ['取餐号', 'Pickup No.'],
  'rn.o.wait': ['拼单 · 等截单 · {closes} 截单后开始做', 'Group order · {closes} deadline, made after it'],
  'rn.o.closed': ['拼单已截单，到点一起做、一起送', 'Closed: made and brought together'],
  'rn.o.failed': ['这次拼单没凑够，订单取消了', 'Not enough orders: the order is off'],
  'rn.o.cancelled': ['这次拼单取消了', 'The group order is off'],
  'rn.o.page': ['拼单页', 'Its page'],
  'rn.o.pay': ['先付款', 'Pay first'],
  'rn.o.due': ['还要付 {s}', '{s} to pay'],
  'rn.o.paid': ['已付清', 'Paid'],
  'rn.o.deadline': ['{closes} 截单前没付清的单会自动取消', 'Orders unpaid at {closes} are cancelled'],
  'rn.o.way': ['转到', 'Transfer to'],
  'rn.o.code_h': ['扫码或照账号转 {s}，转完传付款截图', 'Scan or use the account to send {s}, then send the screenshot'],
  'rn.o.holder': ['收款人 {s}', 'Name {s}'],
  'rn.o.account': ['账号 {s}', 'Account {s}'],
  'rn.o.save_code': ['长按图片保存收款码', 'Press and hold to save the code'],
  'rn.o.proof': ['付款截图', 'Screenshot'],
  'rn.o.pick': ['选截图', 'Choose the screenshot'],
  'rn.o.repick': ['换一张', 'Another'],
  'rn.o.ref': ['交易号（选填）', 'Reference (optional)'],
  'rn.o.send': ['提交，等商家确认', 'Send to the store'],
  'rn.o.sent': ['已传截图，等商家确认', 'Sent: the store is checking it'],
  'rn.o.sent_h': ['商家看了会点“已收款”，这张单就付清了', 'Once the store sees it came, the order is paid'],
  'rn.o.refused': ['商家说没收到这笔转账；截单前可以重新传', 'The store did not receive that transfer; send it again before the deadline'],
  'rn.o.off_sent': ['订单取消了。你传的转账截图商家还没看：钱到了，商家会退给你', 'The order is off. The store has not checked your transfer yet: money that came is given back'],
  'rn.o.off_refused': ['订单取消了。商家说没收到这笔转账；转了的话请联系商家', 'The order is off. The store did not receive that transfer: if you sent it, contact the store'],
  'rn.o.no_way': ['商家暂时没有可以转账的收款码，请联系商家', 'The store has no code to transfer to right now: contact the store'],
  'rn.o.too_big': ['图片太大了，换一张小一点的截图', 'The picture is too large: choose a smaller screenshot'],
  // errors
  'rn.e.RUN_CLOSED': ['这个拼单已经截单或取消了', 'The group order has closed or is off'],
  'rn.e.RUN_FULL': ['拼单满了', 'The group order is full'],
  'rn.e.RUN_ORDERED': ['你在这个拼单里已经下过单了；要加东西就在订单页加单', 'You have an order on it already: add to it on its page'],
  'rn.e.RUN_ONLY': ['这个拼单不卖“{name}”', 'The group order does not sell {name}'],
  'rn.e.RUN_ITEM_FULL': ['“{name}”只剩 {n} 份了', 'Only {n} of {name} left'],
  'rn.e.RUN_NOT_FOUND': ['没有这个拼单', 'No such group order'],
  'rn.e.RUN_PAID': ['已经付了或传了截图的拼单订单不能再加单', 'A paid order, or one whose transfer is being checked, takes nothing more'],
  'rn.e.RUN_PAY_WAITING': ['商家正在看你上一张截图', 'The store is checking your last screenshot'],
  'rn.e.PAY_CHANGED': ['订单金额变了，请按新的金额转账', 'The amount changed: transfer the new amount'],
  'rn.e.BELOW_MINIMUM': ['还没到起送 {s}', 'Below the minimum of {s}'],
  // a saved place's page, /go/p/<code> (SJ32)
  'rn.pl.wd': ['一,二,三,四,五,六,日', 'Mon,Tue,Wed,Thu,Fri,Sat,Sun'],
  'rn.pl.day': ['周{d}', '{d}'],
  'rn.pl.sep': ['、', ', '],
  'rn.pl.days_range': ['周{a}到周{b}', '{a}–{b}'],
  'rn.pl.every_day': ['每天', 'Every day'],
  'rn.pl.title': ['送到 {place} 的拼单', 'Group orders to {place}'],
  'rn.pl.today': ['现在可以加入', 'Open now'],
  'rn.pl.go': ['去点单', 'Order'],
  'rn.pl.closes': ['{t} 截单', 'closes {t}'],
  'rn.pl.none': ['现在没有送到这里的拼单', 'No group order to here right now'],
  'rn.pl.next': ['下一次：{t} 送到', 'Next: delivered {t}'],
  'rn.pl.days': ['{days}都有', 'Every week: {days}'],
  'rn.pl.watch': ['有拼单时提醒我', 'Tell me when there is one'],
  'rn.pl.watching': ['有拼单时会提醒你 · 取消', 'You will be told · Stop'],
  'rn.pl.watch_h': ['{n} 人在关注这里', '{n} watching this place'],
  'rn.pl.watch_tip': ['商家在这里发起拼单时，发消息和推送给你；随时可以取消。', 'When the store starts one here you get a message and a notification; stop any time.'],
  'rn.pl.gone': ['这个地点码已经失效了', 'This place code no longer works'],
  'rn.pl.store': ['去店铺看看', 'See the store'],
  'rn.pl.place_link': ['{place} 的地点码 · 有拼单时提醒我', '{place}: tell me when there is one'],
})
