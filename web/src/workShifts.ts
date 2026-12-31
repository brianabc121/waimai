// Work shifts (docs/SHIFT_DESIGN.md): the owner cuts the store's day into
// named stretches; orders, takings and attendance are told apart by them.
// This file has the texts, the types and the state the back office shares.
import { ref } from 'vue'
import { once } from './api'
import { extend, t } from './i18n'

extend({
  'ws.title': ['班次', 'Work shifts'],
  'ws.sub': ['把一天分成几个班（早班、中班、晚班……）。开启后，订单、收款和员工考勤都会标上班次，财务里可以按班次看销售。', 'Cut the day into shifts (morning, evening, night ...). Once on, orders, payments and attendance carry their shift, and finance can look at sales by shift.'],
  'ws.on': ['已开启', 'On'],
  'ws.off': ['未开启', 'Off'],
  'ws.owner_only': ['只有店主能开启、关闭和修改班次。', 'Only the owner can switch shifts on or off and change them.'],
  'ws.note_off': ['不开启，系统和现在完全一样。开启、关闭、改时间都不会改动任何订单的金额。', 'While off, everything works as before. Switching on or off, or changing the times, never changes the amount of any order.'],
  'ws.times': ['班次时间', 'Shift times'],
  'ws.tz': ['时间按门店时区（{tz}）', 'Times are in the store\'s time zone ({tz})'],
  'ws.preset2': ['两班', 'Two shifts'],
  'ws.preset3': ['三班', 'Three shifts'],
  'ws.m1': ['早班', 'Morning'],
  'ws.m2': ['中班', 'Evening'],
  'ws.m3': ['晚班', 'Night'],
  'ws.name': ['班次名称', 'Shift name'],
  'ws.start': ['开始', 'Start'],
  'ws.end': ['结束', 'End'],
  'ws.to': ['至', 'to'],
  'ws.next_day': ['次日', 'next day'],
  'ws.hours': ['共 {h} 小时', '{h} h'],
  'ws.hours_m': ['共 {h} 小时 {m} 分', '{h} h {m} min'],
  'ws.add': ['加一个班', 'Add a shift'],
  'ws.remove': ['删除', 'Remove'],
  'ws.day_hint': ['第 1 个班的开始时间就是“班次日”的开始：从 {t} 到第二天 {t} 算同一天。', 'The first shift\'s start is the start of the shift day: {t} to {t} the next day counts as one day.'],
  'ws.full': ['24 小时都有班，没有重叠', 'All 24 hours are covered, nothing overlaps'],
  'ws.gap': ['{t} 没有安排班次。这段时间的订单和收款会记在“班次外”，合计不会少。', '{t} has no shift. Orders and payments in that time are listed as "outside the shifts"; the totals still include them.'],
  'ws.overlap': ['班次时间有重叠，或者没有按一天的先后顺序排', 'The shifts overlap, or are not in the order of the day'],
  'ws.too_long': ['所有班加起来超过了 24 小时', 'The shifts together are longer than 24 hours'],
  'ws.need_name': ['每个班都要有名字，而且不能重名', 'Every shift needs a name, and no two the same'],
  'ws.count': ['班次要 2 到 6 个', 'A store has 2 to 6 shifts'],
  'ws.confirm_title': ['保存班次设置？', 'Save the shifts?'],
  'ws.confirm_now': ['班次从现在这个班次日开始生效。之前的订单没有班次。', 'Shifts start with the shift day that is running now. Earlier orders have no shift.'],
  'ws.confirm_next': ['新时间从下一个班次日生效，正在进行的班按原时间结束。今天和以前的订单、报表不变。', 'The new times start with the next shift day; the running shift ends as it was set. Today\'s and earlier orders and reports stay as they are.'],
  'ws.confirm_off': ['班次从下一个班次日起关闭。以前的班次数据照常能看。', 'Shifts stop with the next shift day. Earlier shift data stays readable.'],
  'ws.pending': ['已保存的新时间从 {day} {t} 起生效', 'The saved new times start on {day} at {t}'],
  'ws.pending_off': ['班次将从 {day} {t} 起关闭', 'Shifts stop on {day} at {t}'],
  'ws.outside': ['班次外', 'Outside the shifts'],
  'ws.now': ['当前班次', 'Shift now'],
  'ws.all': ['全部班次', 'All shifts'],
  // the shift report under Finance (docs/SHIFT_DESIGN.md §6)
  'wr.nav': ['班次报表', 'Shift report'],
  'wr.sub': ['每个班卖了多少、收了多少。销售按下单时间算，收款按收到钱的时间算。', 'What each shift sold and took in. Sales go by when the order was placed, takings by when the money came in.'],
  'wr.mode_day': ['按天', 'One day'],
  'wr.mode_range': ['按时间段', 'A period'],
  'wr.prev': ['前一天', 'Day before'],
  'wr.next': ['后一天', 'Day after'],
  'wr.stretch': ['班次日：{a} 至 {b}', 'Shift day: {a} to {b}'],
  'wr.whole_day': ['全天合计', 'Whole day'],
  'wr.total': ['合计', 'Total'],
  'wr.n_shifts': ['{n} 个班', '{n} shifts'],
  'wr.orders_n': ['{n} 单', '{n} orders'],
  'wr.paid_n': ['{n} 笔', '{n} paid'],
  'wr.avg': ['客单价 {v}', '{v} an order'],
  'wr.sales_h': ['销售（按下单时间）', 'Sales (by when the order was placed)'],
  'wr.orders': ['订单数', 'Orders'],
  'wr.cancelled': ['取消和拒单', 'Cancelled and rejected'],
  'wr.subtotal': ['商品原价', 'Goods at full price'],
  'wr.sales': ['销售额', 'Sales'],
  'wr.discount': ['优惠合计', 'Discounts'],
  'wr.takings_h': ['收款（按收到钱的时间）', 'Takings (by when the money came in)'],
  'wr.takings': ['收款合计', 'Takings'],
  'wr.refunds': ['退款', 'Refunds'],
  'wr.net': ['净收款', 'Net takings'],
  'wr.stored': ['储值充值（不算收款）', 'Stored value sold (not takings)'],
  'wr.drawer_h': ['钱箱', 'Cash drawer'],
  'wr.counter': ['店里收的现金', 'Cash taken at the store'],
  'wr.rider': ['骑手已交回', 'Handed in by riders'],
  'wr.cash_refund': ['现金退款', 'Cash refunds'],
  'wr.stored_cash': ['储值收的现金', 'Cash for stored value'],
  'wr.expected': ['钱箱应有现金', 'Cash the drawer should hold'],
  'wr.detail': ['看明细', 'Details'],
  'wr.detail_of': ['{name} 明细', '{name}: details'],
  'wr.by_type': ['销售按订单类型', 'Sales by order type'],
  'wr.by_method': ['收款按付款方式', 'Takings by payment method'],
  'wr.note': ['销售按下单时间算，收款按收到钱的时间算，所以同一个班的两个数可以不一样（例如 16:50 下单、17:10 结账，销售算前一个班，收款算后一个班）。各班相加等于全天合计。', 'Sales go by when the order was placed and takings by when the money came in, so the two can differ within one shift (an order placed at 16:50 and paid at 17:10 is sold in one shift and paid in the next). The shifts add up to the whole day.'],
  'wr.no_shifts_day': ['这天还没有开启班次。', 'The store had no shifts on this day.'],
  'wr.no_shifts_range': ['这段时间还没有开启班次。', 'The store had no shifts in this period.'],
  'wr.first_day': ['班次从 {d} 开始有数据。', 'Shifts have figures from {d} on.'],
  'wr.never': ['还没有开启班次。在“设置”里开启班次后，这里可以按班次看销售和收款。', 'Shifts are not on yet. Switch them on in Settings to see sales and takings by shift here.'],
  'wr.to_settings': ['去设置', 'Open Settings'],
  'wr.share': ['占 {p}%', '{p}% of all'],
  'wr.per_day': ['平均每天 {v}', '{v} a day'],
  'wr.days_n': ['{n} 天', '{n} days'],
  'wr.chart': ['每天各班销售额', 'Sales of each shift by day'],
  'wr.day': ['班次日', 'Shift day'],
  'wr.see_day': ['看这天', 'See this day'],
  'wr.day_off': ['这天没有开启班次', 'No shifts that day'],
  // who worked a shift, and the count at its end (docs/SHIFT_DESIGN.md §5.2, §5.5)
  'wr.staff_n': ['当班 {n} 人', '{n} at work'],
  'wr.staff_h': ['当班员工', 'Staff of the shift'],
  'wr.staff_none': ['这个班没有人打卡，也没有人下单、出品或送达。', 'Nobody clocked on in this shift, placed an order, got goods ready or delivered.'],
  'wr.st.name': ['员工', 'Staff'],
  'wr.st.time': ['上班 – 下班', 'On – off'],
  'wr.st.hours': ['当班时长', 'Time in the shift'],
  'wr.st.orders': ['下单', 'Orders placed'],
  'wr.st.ready': ['做好商品', 'Goods ready'],
  'wr.st.delivered': ['送达', 'Delivered'],
  'wr.st.no_clock': ['没打卡', 'Not clocked on'],
  'wr.st.at_work': ['在岗', 'At work'],
  'wr.count_row': ['交班点钞', 'Count at the end of the shift'],
  'wc.title': ['交班点钞', 'Count the drawer'],
  'wc.hint': ['班结束时点一下钱箱，填实际点到的现金。不点也不影响收款和售后，只是多一条记录。', 'Count the drawer when a shift ends and enter the cash that is in it. Not counting stops nothing; a count is only a note.'],
  'wc.none': ['现在没有班次。', 'There are no shifts right now.'],
  'wc.not_started': ['还没开始', 'Not started'],
  'wc.not_counted': ['还没点', 'Not counted'],
  'wc.counted': ['已点', 'Counted'],
  'wc.even': ['相符', 'matches'],
  'wc.short': ['少 {v}', '{v} short'],
  'wc.over': ['多 {v}', '{v} over'],
  'wc.running': ['这个班还没结束', 'the shift is still running'],
  'wc.by': ['{name} 在 {at} 点了 {v}', '{name} counted {v} at {at}'],
  'wc.corrected': ['更正过 {n} 次', 'corrected {n} times'],
  'wc.amount': ['实点现金', 'Cash counted'],
  'wc.note': ['备注（可不填）', 'Note (optional)'],
  'wc.need_amount': ['请填实点的现金', 'Enter the cash you counted'],
  'wc.count': ['点钞', 'Count'],
  'wc.correct': ['更正', 'Correct'],
  'wc.sum': ['当天各班点钞合计：{n} 个班，实点 {v}，{d}', 'Counts of the day\'s shifts: {n} shifts, {v} counted, {d}'],
  'wc.filter': ['班次', 'Shift'],
  'rp.p.cash.count': ['交班点钞', 'Count the drawer after a shift'],
  'rp.d.cash.count': ['班结束时点钱箱、填实点金额。更正已经点过的要有“对账”权限', 'Count the drawer when a shift ends. Putting a count right needs the reconciliation permission'],
})

export interface WorkShift { id: number; name: string; color: string; start: string; end: string; start_off: number; end_off: number }
export interface WorkShiftPlan { id: number; effective_day: string; day_start: string; enabled: boolean; shifts: WorkShift[] }
export interface WorkShiftSettings {
  on: boolean; ever: boolean; timezone: string
  current: WorkShiftPlan | null; next: WorkShiftPlan | null
  now: { shift_day: string; shift: WorkShift | null } | null
}
export interface ShiftEntry { name: string; color: string; start: string; end: string }

// The shift report (docs/SHIFT_DESIGN.md §6).
export interface ShiftTakingsRow { pay_type: string; channel_id: number; platform_id: number; name: string; names: Record<string, string>; count: number; amount: number }
export interface ShiftTakings {
  count: number; total: number; net: number; rows: ShiftTakingsRow[]
  refunds: { count: number; total: number; cash: number }
  cash: { counter: number; rider_returned: number; refunded: number; expected: number; stored_in?: number; stored_out?: number
    packs_in?: number; packs_out?: number; tips?: number; claims_out?: number; staff_out?: number; staff_in?: number; supplier_out?: number; supplier_in?: number
    float_out?: number; float_in?: number
    // change customers kept as their balance, handed in by the riders (docs/CHANGE_TO_BALANCE_DESIGN.md §4.8)
    change_in?: number
    // money held beyond the takings: a prepaid order made smaller (P6) and what an
    // outside courier handed over beyond the amount (PS12), each less what went back
    overpaid?: number; courier_over?: number
    // what the store paid outside couriers in cash at the counter, less what came back (PS13)
    courier_fee?: number }
  stored?: { count: number; paid: number; change_in?: number; change_count?: number }
  // session cards sold and tips held for the staff (service orders): not takings
  packs?: { sold: number; sold_paid: number }; tips?: { count: number; total: number }
}
export interface ShiftSales { orders: number; cancelled: number; subtotal: number; discount: number; total: number; types: { type: string; orders: number; total: number }[] }
// id: a shift's own, -1 the time outside the shifts, 0 the whole day
export interface ShiftStaff { user_id: number; name: string; from: string | null; to: string | null; minutes: number; orders: number; ready: number; delivered: number }
export interface ShiftCashCount { day: string; expected: number; counted: number; note: string; counted_by: string; at: string; corrections?: number }
export interface ShiftColumn {
  id: number; name: string; color: string; start: string; end: string; from: string; to: string; sales: ShiftSales; takings: ShiftTakings
  staff: ShiftStaff[] | null; count: ShiftCashCount | null
}
export interface ShiftCountSheet {
  day: string; timezone: string; currency: string
  shifts: { id: number; name: string; color: string; start: string; end: string; from: string; to: string; started: boolean; running: boolean; expected: number; count: ShiftCashCount | null }[]
  // deliveries that failed and wait for the store now, handed over with the shift (docs/DELIVERY_FAIL_DESIGN.md §4.3)
  failed?: { order_id: number; public_no: string; code: string; failed_at: string | null; rider: string }[]
}
// a stretch of attendance within one shift
export interface WorkShiftSpan { day: string; shift_id: number; name: string; color: string; minutes: number }
export interface ShiftDayReport { day: string; timezone: string; currency: string; enabled: boolean; first_day: string; whole: boolean; shifts: ShiftColumn[]; total: ShiftColumn }
export interface ShiftRangeShift { name: string; color: string; outside: boolean; orders: number; total: number }
export interface ShiftRangeReport {
  from: string; to: string; timezone: string; currency: string; first_day: string; days_on: number; orders: number; total: number
  shifts: ShiftRangeShift[]; days: { day: string; enabled: boolean; orders: number; total: number; shifts: ShiftRangeShift[] }[]
}

export const SHIFT_COLORS = ['#d98a1f', '#a02c20', '#3b47b5', '#1f7a35', '#7a3b9c', '#1c7f8a']
export const OUTSIDE_COLOR = '#8a7b6f'

// The store's shifts, read once by the back office's frame and again after a save.
// Says whether it was read: the pages work without it, the form that changes it does not.
export const workShifts = ref<WorkShiftSettings | null>(null)
export async function loadWorkShifts(branchId: number): Promise<boolean> {
  try { workShifts.value = await once<WorkShiftSettings>(`/merchant/branches/${branchId}/work-shifts`); return true } catch { return false }
}

const mins = (s: string) => { const [h, m] = s.split(':').map(Number); return h * 60 + m }
const mod = (n: number) => ((n % 1440) + 1440) % 1440
export const hhmm = (m: number) => { const x = mod(m); return `${String(Math.floor(x / 60)).padStart(2, '0')}:${String(x % 60).padStart(2, '0')}` }

export interface ShiftBlock { name: string; color: string; from: number; to: number; gap?: boolean }
// layout turns what the owner typed into blocks along the shift day, the same
// way the server does: the first start is the start of the day.
export function layout(list: ShiftEntry[]): { dayStart: number; blocks: ShiftBlock[]; error: string } {
  const out: ShiftBlock[] = []
  if (list.length < 2 || list.length > 6) return { dayStart: 0, blocks: out, error: 'ws.count' }
  const names = new Set<string>()
  for (const e of list) {
    const n = e.name.trim().toLowerCase()
    if (!n || n.length > 20 || names.has(n)) return { dayStart: 0, blocks: out, error: 'ws.need_name' }
    names.add(n)
  }
  const dayStart = mins(list[0].start)
  let end = 0
  for (const e of list) {
    const from = mod(mins(e.start) - dayStart)
    const len = mod(mins(e.end) - mins(e.start)) || 1440
    if (from < end) return { dayStart, blocks: out, error: 'ws.overlap' }
    if (from + len > 1440) return { dayStart, blocks: out, error: 'ws.too_long' }
    if (from > end) out.push({ name: t('ws.outside'), color: OUTSIDE_COLOR, from: end, to: from, gap: true })
    out.push({ name: e.name, color: e.color, from, to: from + len })
    end = from + len
  }
  if (end < 1440) out.push({ name: t('ws.outside'), color: OUTSIDE_COLOR, from: end, to: 1440, gap: true })
  return { dayStart, blocks: out, error: '' }
}

// how long a shift is, in words
export function lengthText(e: ShiftEntry): string {
  const len = mod(mins(e.end) - mins(e.start)) || 1440
  return len % 60 ? t('ws.hours_m', { h: Math.floor(len / 60), m: len % 60 }) : t('ws.hours', { h: len / 60 })
}
export const endsNextDay = (e: ShiftEntry) => mins(e.end) <= mins(e.start)
