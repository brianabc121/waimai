// The rota (docs/STAFF_REQUEST_DESIGN.md §6.2): the shapes the back office's
// "员工 → 排班" and the workbench's "我的排班" read, and how a shift is said.
import { extend, has, t } from './i18n'

export interface RotaSpan { start: number; end: number; label: string; post: string }
export interface RotaShift extends RotaSpan {
  id: number; day: string; who: string; open: boolean; from_who?: string; source: string; leave_request_id?: number; changed?: boolean
}
export interface RotaPost { kind: string; station_id?: number | null; station_name?: string; custom_post_id?: number | null; custom_name?: string }
export interface RotaPerson {
  who: string; user_id: number | null; staff_id: number | null; name: string; role: string; posts: RotaPost[]; group: string; hours: number; over: boolean
}
export interface RotaGroup { key: string; kind: string; name: string }
export interface RotaChoice extends RotaSpan { color: string }
export interface RotaMin { id: number; post: string; days: number; start: number; end: number; label: string; min: number }
export interface RotaShort { day: string; post: string; start: number; end: number; label: string; have: number; min: number }
export interface RotaLeave {
  who: string; request_id: number; no?: string; type_code?: string; type_name?: string; first: string; last: string; unit: string
  starts_at: string; ends_at: string; approved: boolean
}
export interface RotaClash { who: string; day: string; start: number; store: string }
export interface RotaWeek {
  monday: string; days: string[]; today: string; made: boolean; people: RotaPerson[]; groups: RotaGroup[]; shifts: RotaShift[]
  leaves: RotaLeave[]; short: RotaShort[]; clashes: RotaClash[]; choices: RotaChoice[]; mins: RotaMin[]; hours_max: number; grace: number
  published_at: string | null; published_by: string; changes: number; changed_cells: string[]; asks: RotaLeave[]
  has_template: boolean; service: boolean
}
export interface RotaTemplate { people: RotaPerson[]; groups: RotaGroup[]; week: Record<string, RotaSpan[][]>; choices: RotaChoice[] }
// id: the shift on the rota now (0: changed since sent); ask: the person's request about it
export interface MyRotaShift { id: number; day: string; start: number; end: number; label: string; post: string; ask?: string }
export interface MyRotaPerson { who: string; name: string; group: string; shifts: MyRotaShift[] }
export interface MyRota {
  monday: string; days: string[]; today: string; published: boolean; published_at: string | null; mine: MyRotaShift[]; hours: number
  people: MyRotaPerson[]; groups: RotaGroup[]; open: MyRotaShift[]; leaves: RotaLeave[]; uses: boolean; swaps: boolean
}
// a leave's shift and what the approver does with it (§6.4)
export interface LeaveCandidate { who: string; name: string; hours: number; over: boolean }
export interface LeaveShift extends RotaSpan {
  id: number; day: string; others: number; min: number; how?: 'open' | 'assign' | 'keep'; to?: string; candidates?: LeaveCandidate[]
}
export interface ShiftChoice { how: 'open' | 'assign' | 'keep'; who: string }

// "09:30"; past midnight "次日 02:00"; midnight at the end of the day "24:00"
export function clock(m: number): string {
  if (m === 1440) return '24:00'
  const d = Math.floor(m / 1440), x = m % 1440
  const s = `${String(Math.floor(x / 60)).padStart(2, '0')}:${String(x % 60).padStart(2, '0')}`
  return d ? t('ro.next_day', { at: s }) : s
}
// "10–16", "10:30–16", "0–24"; the short form in a cell
function short(m: number, end = false): string {
  if (end && m === 1440) return '24'
  const x = m % 1440, h = Math.floor(x / 60), mm = x % 60
  return mm ? `${h}:${String(mm).padStart(2, '0')}` : String(h)
}
export const spanTimes = (s: { start: number; end: number }) => `${short(s.start)}–${short(s.end, true)}`
export const spanClock = (s: { start: number; end: number }) => `${clock(s.start)}–${clock(s.end)}`
// a shift's name: the store's (早班), 全天, or none
export const spanLabel = (s: { label: string }) => s.label === '@all' ? t('ro.all_day') : s.label
export const hoursOf = (s: { start: number; end: number }) => (s.end - s.start) / 60
export const trimHours = (n: number) => String(Math.round(n * 10) / 10)

// a group's or a post's name
export function groupName(g: Pick<RotaGroup, 'kind' | 'name'>): string {
  if (g.name) return g.name
  return has('ro.g.' + g.kind) ? t('ro.g.' + g.kind) : g.kind
}
export function postName(key: string, groups: RotaGroup[]): string {
  if (!key) return ''
  const g = groups.find(x => x.key === key)
  return g ? groupName(g) : has('ro.g.' + key) ? t('ro.g.' + key) : key
}

// Monday n weeks from the Monday of day (both YYYY-MM-DD)
export function weekFrom(day: string, n: number): string {
  const d = new Date(day + 'T00:00:00Z')
  d.setUTCDate(d.getUTCDate() + 7 * n)
  return d.toISOString().slice(0, 10)
}
export const weekday = (day: string) => new Date(day + 'T00:00:00Z').getUTCDay()
// a colour for a shift: the store's for its name, else by when it starts
export function spanColor(s: RotaSpan, choices: RotaChoice[]): string {
  const c = choices.find(x => x.label && x.label === s.label && x.color)
  if (c) return c.color
  if (s.label === '@all' || s.end - s.start >= 600) return 'all'
  return s.start % 1440 < 15 * 60 ? 'early' : 'late'
}
export function rotaError(e: unknown): string {
  const err = e as { code?: string; message?: string }
  const k = 'ro.e.' + (err.code ?? '')
  return has(k) ? t(k) : err.message ?? String(e)
}

extend({
  'ro.tally.leave': ['请假 {n} 天', 'Leave {n} d'],
  'ro.tally.late': ['迟到 {n} 次', 'Late ×{n}'],
  'ro.tally.early': ['早退 {n} 次', 'Early ×{n}'],
  'ro.tally.absent': ['缺勤 {n} 次', 'Absent ×{n}'],
})
// What the work summaries add per person (§6.5, §6.9): days of leave in the
// period and the times late, early, absent; only the ones that happened.
export interface StaffTally { leave_days: number; late: number; early: number; absent: number }
export function tallyText(x: StaffTally): string {
  const parts: string[] = []
  if (x.leave_days) parts.push(t('ro.tally.leave', { n: Math.round(x.leave_days * 10) / 10 }))
  if (x.late) parts.push(t('ro.tally.late', { n: x.late }))
  if (x.early) parts.push(t('ro.tally.early', { n: x.early }))
  if (x.absent) parts.push(t('ro.tally.absent', { n: x.absent }))
  return parts.join(' · ')
}

// how a shift is said, wherever it is (the requests, the tables of the staff)
extend({
  'ro.all_day': ['全天', 'All day'],
  'ro.next_day': ['次日 {at}', '{at} next day'],
})
