// 商家拼单's saved places (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ32, SJ33,
// mockup 08): the store's places, their lasting codes and weekly plans in
// the back office, and a place's code as whoever scans it reads it
// (/go/p/<code>). These words are gp.; the run's own are gr. (groupRuns.ts)
// and rn. (runs.ts).
import { ApiError, del, get, post, put } from './api'
import { extend, has, money, t, whenText } from './i18n'
import { storeStartURL, storeURL } from './site'
import type { RunItemIn } from './groupRuns'
import { daysText } from './runs'

export interface RunPlanRun {
  fee: number; min_order: number; need_orders: number | null; need_amount: number | null; max_orders: number | null
  items: RunItemIn[]; note: string; on_page: boolean; wait_minutes: number; pay: 'any' | 'first'
}
export interface RunPlan {
  days: number[]; serve: string; close_before: number; post: string; groups: number[]; tell: boolean
  run: RunPlanRun; skips: string[]; paused: boolean
}
export interface RunPlace {
  id: number; brand_id: number; code: string; name: string; line: string; lat: number; lng: number; shelf: string
  plan: RunPlan; next?: string; last_on?: string; last_run?: number; last_why?: string
  watchers: number; avg?: number
  brand_name: string; store_no: number; slug: string; logo?: string
}
export interface RunPlaceIn { brand_id?: number; name: string; line: string; lat: number | null; lng: number | null; shelf: string }

const P = (bid: number) => `/merchant/branches/${bid}/run-places`
export const listPlaces = async (bid: number) => (await get<{ places: RunPlace[] }>(P(bid))).places
export const addPlace = (bid: number, x: RunPlaceIn) => post<RunPlace>(P(bid), x)
export const savePlace = (bid: number, id: number, x: RunPlaceIn) => put<RunPlace>(`${P(bid)}/${id}`, x)
export const removePlace = (bid: number, id: number) => del(`${P(bid)}/${id}`)
export const savePlan = (bid: number, id: number, x: RunPlan) => put<RunPlace>(`${P(bid)}/${id}/plan`, x)

// 店铺拼单码 (SJ31): one a brand; scanned, the store's page opens with 发起拼单
export interface RunCode {
  brand_id: number; brand: string; code: string; receipt: boolean; slug: string; store_no: number; logo?: string
  scans: number; starts: number; orders: number
}
const C = (bid: number) => `/merchant/branches/${bid}/run-codes`
export const listCodes = async (bid: number) => (await get<{ codes: RunCode[] }>(C(bid))).codes
export const resetCode = (bid: number, brand: number) => post<RunCode>(`${C(bid)}/${brand}/reset`, {})
export const setCodeReceipt = (bid: number, brand: number, receipt: boolean) => put<RunCode>(`${C(bid)}/${brand}`, { receipt })
export const codeLink = (c: Pick<RunCode, 'store_no' | 'slug' | 'code'>) => storeStartURL({ store_no: c.store_no, slug: c.slug }, c.code)

// the poster's link, on the brand's own page
export const placeLink = (p: Pick<RunPlace, 'store_no' | 'slug' | 'code'>) => `${storeURL({ store_no: p.store_no, slug: p.slug })}/go/p/${p.code}`

export { daysText }
// "12:00 送 · 11:00 截单 · 9:00 发"
export function planText(p: RunPlan): string {
  const [h, m] = p.serve.split(':').map(Number)
  const c = h * 60 + m - p.close_before
  const closes = `${String(Math.floor(c / 60)).padStart(2, '0')}:${String(c % 60).padStart(2, '0')}`
  return t('gp.plan_line', { serve: p.serve, closes, post: p.post })
}
export const nextText = (iso: string, tz?: string) => whenText(iso, tz)
export const feeText = (fee: number, cur: string) => t('gr.fee_each', { s: money(fee, cur) })

export function placeError(e: unknown): string {
  if (e instanceof ApiError) {
    const d = (e.details ?? {}) as { limit?: number; from?: number; to?: number }
    for (const k of ['gp.e.' + e.code, 'gr.e.' + e.code]) if (has(k)) return t(k, { n: Number(d.limit ?? 50), from: d.from ?? '', to: d.to ?? '' })
    return e.message
  }
  return (e as Error).message
}

extend({
  'gp.nav': ['常用地点', 'Saved places'],
  'gp.title': ['拼单码和常用地点', 'Group order codes and places'],
  'gp.title_sub': ['店铺拼单码让顾客扫码发起拼单；常用地点给商家拼单用', 'The store code lets customers start a group order by scanning; saved places are for the store\'s own group orders'],
  'gp.sc.title': ['店铺拼单码', 'Store group order code'],
  'gp.sc.sub': ['扫了在本店发起拼单', 'Scan to start a group order here'],
  'gp.sc.reset': ['换一个码', 'New code'],
  'gp.sc.reset_ask': ['换了以后，旧海报和小票上的码扫了只打开店铺页，不再弹出“发起拼单”。要换吗？', 'After this, old posters and receipts only open the store page and no longer start a group order. Change it?'],
  'gp.sc.reset_done': ['已换成新码，记得重新打印海报', 'New code made; print the poster again'],
  'gp.sc.receipt': ['印在小票上', 'Print on receipts'],
  'gp.sc.stats': ['最近 30 天：扫码 {scans} 次，发起 {starts} 张拼单，下单 {orders} 单', 'Last 30 days: scanned {scans} times, {starts} group orders started, {orders} ordered'],
  'gp.sc.hint': ['一个品牌一张码，贴在店里桌上或写字楼都行。顾客扫了打开店铺页，登录后直接弹出“发起拼单”，大家往一张单里加。', 'One code a brand, for a table in the store or an office. Scanned, the store page opens and, once signed in, starts a group order everyone adds to.'],
  'gp.sc.none': ['没有外卖品牌，用不了拼单码', 'No delivery brand to make a code for'],
  'gp.sc.ps_title': ['扫码一起点', 'Scan to order together'],
  'gp.sc.ps_line': ['一个人发起 · 大家各加各的', 'One starts · everyone adds their own'],
  'gp.sc.ps_note': ['叫上同事朋友，一张单一起送，配送费大家分', 'Bring colleagues and friends: one order, delivered together, the delivery fee shared'],
  'gp.sc.ps_tag': ['拼单 · 顾客发起 · 一张单一起送', 'Group order · started by you · one delivery'],
  'gp.sc.ps_scan': ['手机相机扫一扫，发起拼单', 'Scan with your phone camera to start a group order'],
  'gp.sc.ps_code': ['拼单码 {code}', 'Code {code}'],
  'gp.sub': ['发起拼单时直接选；每个地点有一张长期的地点码，贴在大堂，扫了看今天送到这里的拼单', 'Pick one when starting a group order; each has a lasting code for the lobby showing today\'s group orders there'],
  'gp.add': ['加地点', 'Add a place'],
  'gp.none': ['还没有常用地点。常送的写字楼、学校、小区存下来，以后发起拼单直接选，还能每周自动发。', 'No saved places yet. Save the offices, schools and estates you often deliver to: pick them when starting, or send each week by themselves.'],
  'gp.col.place': ['地点', 'Place'],
  'gp.col.shelf': ['放餐处', 'Left at'],
  'gp.col.plan': ['每周自动发', 'Each week'],
  'gp.col.watchers': ['关注的人', 'Watching'],
  'gp.col.avg': ['最近 4 周平均', 'Last 4 weeks'],
  'gp.col.code': ['地点码', 'Place code'],
  'gp.avg': ['{n} 单', '{n} orders'],
  'gp.no_plan': ['不自动发', 'Off'],
  'gp.paused': ['已暂停', 'Paused'],
  'gp.next': ['下一次 {t}', 'Next {t}'],
  'gp.last.late': ['{d} 没发：那时系统没在运行，过了时间', '{d} not sent: the system was down at the time'],
  'gp.last.closed': ['{d} 没发：店铺暂停或那天不营业', '{d} not sent: the store was paused or closed that day'],
  'gp.last.sender_gone': ['{d} 没发：设置的人已经不能管这个品牌，请重新保存', '{d} not sent: whoever set it can no longer run this brand; save it again'],
  'gp.last.same': ['{d} 没发：这个地点、这个时间已经有一个拼单', '{d} not sent: there was one for this place and time'],
  'gp.last.many': ['{d} 没发：没截单的拼单已经太多', '{d} not sent: too many open group orders'],
  'gp.last.not_sent': ['{d} 建好了，但没发进群（群暂停、夜间或当天优惠已满）', '{d} started, but not sent to the groups (paused, night hours or the day\'s offers used)'],
  'gp.last.error': ['{d} 没发：设置不对，请打开检查', '{d} not sent: check the settings'],
  'gp.poster': ['海报', 'Poster'],
  'gp.edit': ['改', 'Edit'],
  'gp.start': ['发起拼单', 'Start one'],
  'gp.remove': ['删除', 'Remove'],
  'gp.remove_ask': ['删除“{name}”？地点码就失效了，关注的人也不会再收到提醒；已经发的拼单不受影响。', 'Remove "{name}"? Its code stops working and its watchers are no longer told; group orders already started stay.'],
  'gp.f.new': ['加常用地点', 'New place'],
  'gp.f.edit': ['改地点', 'Edit place'],
  'gp.f.brand': ['品牌', 'Brand'],
  'gp.f.save': ['保存', 'Save'],
  'gp.plan.title': ['{name} · 每周自动发', '{name} · each week'],
  'gp.plan.days': ['星期', 'Days'],
  'gp.plan.time': ['时间', 'Times'],
  'gp.plan.serve': ['送达', 'delivered'],
  'gp.plan.before': ['分钟前截单', 'min before, orders close'],
  'gp.plan.post': ['自动发出', 'sent'],
  'gp.plan.to': ['发到', 'Send to'],
  'gp.plan.tell': ['提醒关注这里的 {n} 人', 'Tell the {n} watching here'],
  'gp.plan.no_groups': ['这个品牌还没有粉丝群', 'The brand has no fan groups yet'],
  'gp.plan.rest': ['其余', 'The rest'],
  'gp.plan.rest_v': ['每人配送费 {fee} · 起送 {min} · {need} · {max} · {items}', 'Delivery {fee} each · minimum {min} · {need} · {max} · {items}'],
  'gp.plan.need_none': ['不设成团', 'no minimum count'],
  'gp.plan.need_n': ['至少 {n} 单成团', 'goes ahead with {n}+ orders'],
  'gp.plan.max_none': ['不限单数', 'no limit'],
  'gp.plan.max_n': ['最多 {n} 单', 'at most {n} orders'],
  'gp.plan.items_all': ['全部外卖商品', 'all delivery goods'],
  'gp.plan.items_n': ['只卖 {n} 样', '{n} goods only'],
  'gp.plan.fee': ['每人配送费', 'Delivery each'],
  'gp.plan.min': ['每单起送', 'Minimum each'],
  'gp.plan.need': ['至少几单成团', 'Goes ahead with'],
  'gp.plan.max': ['最多几单', 'At most'],
  'gp.plan.note': ['一句话', 'A line'],
  'gp.plan.pay_first': ['必须先付款', 'Paid first'],
  'gp.plan.on_page': ['店铺页显示', 'On the store page'],
  'gp.plan.skips': ['跳过', 'Skip'],
  'gp.plan.skip_add': ['+ 跳过一天', '+ Skip a day'],
  'gp.plan.pause': ['暂停', 'Pause'],
  'gp.plan.resume': ['恢复', 'Resume'],
  'gp.plan.off': ['不自动发', 'Turn off'],
  'gp.plan.save': ['保存设置', 'Save'],
  'gp.plan.saved': ['已保存', 'Saved'],
  'gp.plan.tip': ['每天 {post} 系统照这些设置建当天的拼单、发到群里、提醒关注的人；建好的和手动发的一样，能改能取消。发群仍然算当天 1 条优惠。', 'At {post} each of these days the system starts the day\'s group order, sends it to the groups and tells the watchers; it is like one started by hand and can be changed or called off. Each send counts as one of the day\'s offers.'],
  'gp.plan.none_tip': ['选几天就会每周自动发；一天也不选就不自动发。', 'Pick days to send each week; none, and it is not sent by itself.'],
  'gp.plan_line': ['{serve} 送 · {closes} 截单 · {post} 发', 'Delivered {serve} · closes {closes} · sent {post}'],
  'gp.ps.title': ['{days} {serve} 送到这里', '{days} {serve}, delivered here'],
  'gp.ps.note': ['没有的话可以点“有拼单时提醒我”', 'None today? Tap "Tell me when there is one"'],
  'gp.ps.scan': ['手机相机扫一扫，看今天的拼单', 'Scan with a phone camera to see today\'s group orders'],
  'gp.ps.code': ['地点码 {code}', 'Place code {code}'],
  'gp.from_map': ['地图上选新地点', 'A new place on the map'],
  'gp.tell': ['提醒关注这里的 {n} 人', 'Tell the {n} watching here'],
  'gp.e.RUN_PLAN_TIME': ['自动发出要比截单早 10 分钟以上，并且留够出餐时间', 'It is sent 10+ minutes before the deadline, leaving time to make the goods'],
  'gp.e.SCHEDULE_QUIET': ['晚上 {from} 点到早上 {to} 点不往群里发。换个发出时间，或者不选群', 'Nothing goes to groups from {from}:00 to {to}:00. Pick another time to send it, or no groups'],
  'gp.e.RUN_PLACES_MANY': ['一个门店最多存 {n} 个常用地点', 'A store saves at most {n} places'],
  'gp.e.RUN_PLACE_NOT_FOUND': ['没有这个地点', 'No such place'],
})
