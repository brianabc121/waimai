// Work shifts (docs/SHIFT_DESIGN.md): the owner cuts the store's day into
// named stretches; orders, takings and attendance are told apart by them.
// This file has the texts, the types and the state the back office shares.
import { ref } from 'vue'
import { get } from './api'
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
})

export interface WorkShift { id: number; name: string; color: string; start: string; end: string; start_off: number; end_off: number }
export interface WorkShiftPlan { id: number; effective_day: string; day_start: string; enabled: boolean; shifts: WorkShift[] }
export interface WorkShiftSettings {
  on: boolean; ever: boolean; timezone: string
  current: WorkShiftPlan | null; next: WorkShiftPlan | null
  now: { shift_day: string; shift: WorkShift | null } | null
}
export interface ShiftEntry { name: string; color: string; start: string; end: string }

export const SHIFT_COLORS = ['#d98a1f', '#a02c20', '#3b47b5', '#1f7a35', '#7a3b9c', '#1c7f8a']
export const OUTSIDE_COLOR = '#8a7b6f'

// The store's shifts, read once by the back office's frame and again after a save.
export const workShifts = ref<WorkShiftSettings | null>(null)
export async function loadWorkShifts(branchId: number) {
  try { workShifts.value = await get<WorkShiftSettings>(`/merchant/branches/${branchId}/work-shifts`) } catch { /* the pages work without it */ }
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
