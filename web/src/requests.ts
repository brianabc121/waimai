// Staff requests (docs/STAFF_REQUEST_DESIGN.md): what the back office's
// "申请审批" and the workbench's "我的" block share — the shapes the server
// sends, the words for kinds, states and steps, and how a leave is said.
import { extend, has, intlTag, t } from './i18n'
import type { LeaveShift } from './rota'

export type RqKind = 'leave' | 'punch' | 'other'
export type RqStatus = 'pending' | 'returned' | 'approved' | 'rejected' | 'withdrawn' | 'revoked'
export const rqKinds: RqKind[] = ['leave', 'punch', 'other']

export interface LeaveType {
  id: number; code: string; name: string; color: string; paid: boolean; unit: 'day' | 'hour'; hours_ok: boolean
  yearly: number | null; after_months: number; each_max: number | null; proof_over: number | null; carry_max: number
  grant_on: 'jan1' | 'hired'; from_overtime: boolean; sort: number; active: boolean
}
export interface LeaveBalance { type: LeaveType; left: number | null; pending: number; used: number; granted: number; eligible: boolean; eligible_on?: string }
export interface Blackout { from: string; to: string; note: string }
export interface LeaveBooking { order_id: number; no: string; customer: string; service: string; starts_at: string; ends_at: string }
export interface LeaveLook {
  days: number; work_days: string[]; scheduled: boolean; left: number | null; left_after: number | null; over: number
  eligible: boolean; eligible_on?: string; notice_days: number; ahead: number; notice_short: boolean; blackout: Blackout[]
  proof_needed: boolean; proof_due?: string; recent: number; bookings: LeaveBooking[]
  // the person's shifts on the rota the leave takes (§6.4)
  shifts?: LeaveShift[]
}
export interface RequestLeave {
  type_id: number; type_code: string; type_name: string; paid: boolean; quota_unit: 'day' | 'hour'; unit: 'day' | 'half' | 'hour'; half: string
  from: string; to: string; starts_at: string; ends_at: string; start?: string; end?: string; amount: number; status: string; back_on: string
  cover_id: number | null; cover_name: string; look?: LeaveLook
}
export interface PunchAsk { day: string; which: 'on' | 'off' | 'both'; on: string; off: string }
export interface PunchLook {
  shift_id: number | null; started_at: string | null; ended_at: string | null; end_reason: string; change: 'edit' | 'add'; problem?: string
  month: number; flag: boolean
}
export interface RequestFile { id: number; by: string; mine: boolean; purged: boolean; at: string }
export interface RequestStep { action: string; by: string; by_id: number | null; note: string; at: string }
export interface StaffRequest {
  id: number; branch_id: number; branch_name: string; kind: RqKind; no: string; user_id: number; user_name: string; role: string
  posts: { kind: string; station_name?: string; custom_name?: string }[]; hired_on: string; status: RqStatus; approver: 'any' | 'owner'
  title: string; body: string; leave?: RequestLeave; punch?: PunchAsk; punch_look?: PunchLook
  revoke?: { asked_at: string; from: string; note: string }; filed_by: string; decided_by: string; decided_at: string | null
  submitted_at: string; updated_at: string; file_count: number; files?: RequestFile[]; steps?: RequestStep[]
  mine: boolean; can_decide: boolean; can_withdraw: boolean; can_revoke: boolean; can_edit: boolean; can_file: boolean
}
export interface RequestPerson { id: number; name: string; role: string }
export interface LeaveNow { request_id: number; type_code: string; type_name: string; ends_at: string; last: string }
export interface MyRequests {
  kinds: RqKind[]; items: StaffRequest[]; open: number; todo: number; on_leave: LeaveNow | null; mates: RequestPerson[]
  approvers: string[]; owner: boolean; today: string; notice_days: number
}
export interface RequestBox { items: StaffRequest[]; counts: Record<string, number>; todo: number; people: RequestPerson[]; today: string }
export interface RequestSettings {
  kinds: Record<RqKind, { on: boolean; approver: 'any' | 'owner' }>; notice_days: number; blackout: Blackout[]; punch_flag: number
  proof_days: number; day_hours: number; updated_by: string; updated_at: string | null
}
export interface LeavePerson { user_id: number; name: string; role: string; hired_on: string; balances: LeaveBalance[] }
export interface LeaveOff { request_id: number; no: string; user_id: number; name: string; type_id: number; first: string; last: string; starts_at: string; ends_at: string; unit: string }
export interface LeavePeople { types: LeaveType[]; people: LeavePerson[]; off: LeaveOff[]; today: string }
export interface LeaveEntry { type_id: number; kind: string; amount: number; no?: string; by: string; note: string; at: string }
// what the leave form sends
export interface LeaveAsk { type_id: number; unit: 'day' | 'half' | 'hour'; from: string; to: string; half: 'am' | 'pm' | ''; start: string; end: string; cover_id: number | null }

export const kindIcon: Record<RqKind, string> = { leave: '🏖️', punch: '🕘', other: '📝' }
// a pill's colour for a state: the same in the back office and on the phone
export const statusClass = (s: RqStatus) => ({ pending: 'warn', returned: 'bad', approved: 'ok', rejected: 'bad', withdrawn: 'plain', revoked: 'plain' } as const)[s]

export const leaveName = (code: string, name: string) => name || (code && has('rq.lt.' + code) ? t('rq.lt.' + code) : code)
const trim = (n: number) => String(Math.round(n * 100) / 100)
export const amountText = (n: number, unit: 'day' | 'hour') => t(unit === 'hour' ? 'rq.n_hours' : 'rq.n_days', { n: trim(n) })

// "12-12 周六": a store day as the person reads it
export function dayText(day: string): string {
  if (!day) return ''
  const d = new Date(day + 'T00:00:00Z')
  return d.toLocaleDateString(intlTag(), { timeZone: 'UTC', month: 'numeric', day: 'numeric', weekday: 'short' })
}
// when a leave is: two days, half a day, some hours
export function leaveWhen(l: Pick<RequestLeave, 'unit' | 'half' | 'from' | 'to' | 'start' | 'end'>): string {
  if (l.unit === 'half') return `${dayText(l.from)} ${t(l.half === 'pm' ? 'rq.pm' : 'rq.am')}`
  if (l.unit === 'hour') return `${dayText(l.from)} ${l.start ?? ''}–${l.end ?? ''}`
  return l.from === l.to ? dayText(l.from) : `${dayText(l.from)} – ${dayText(l.to)}`
}
// a request's line in a list: "请假 · 年假 2 天", "补卡 · 12-07 下班", or its own title
export function rqTitle(r: StaffRequest): string {
  if (r.kind === 'leave' && r.leave) return `${t('rq.kind.leave')} · ${leaveName(r.leave.type_code, r.leave.type_name)} ${amountText(r.leave.amount, r.leave.quota_unit)}`
  if (r.kind === 'punch' && r.punch) return `${t('rq.kind.punch')} · ${dayText(r.punch.day)} ${t('rq.punch.' + r.punch.which)}`
  return r.title || t('rq.kind.' + r.kind)
}
// the state as said to the person; a pending one says who decides
export function statusText(r: StaffRequest): string {
  if (r.status === 'approved' && r.revoke) return t('rq.st.revoke_asked')
  if (r.status === 'pending') return t(r.approver === 'owner' ? 'rq.st.pending_owner' : 'rq.st.pending')
  return t('rq.st.' + r.status)
}
export function rqError(e: unknown): string {
  const err = e as { code?: string; message?: string }
  const k = 'rq.e.' + (err.code ?? '')
  return has(k) ? t(k) : err.message ?? String(e)
}
// the person's posts in a line ("饮品台、打包")
export const postsText = (r: StaffRequest) => r.posts.map(p => p.kind === 'station' ? p.station_name ?? '' : p.kind === 'custom' ? p.custom_name ?? ''
  : has('rq.post.' + p.kind) ? t('rq.post.' + p.kind) : p.kind).filter(Boolean).join('、')

extend({
  'rq.kind.leave': ['请假', 'Leave'],
  'rq.kind.punch': ['补卡', 'Missed clocking'],
  'rq.kind.other': ['其他', 'Other'],
  'rq.kind_hint.leave': ['休息、病假、调休', 'Time off, sick, overtime off'],
  'rq.kind_hint.punch': ['忘了打卡', 'Forgot to clock'],
  'rq.kind_hint.other': ['调岗、领东西……', 'Change of post, things to take…'],
  'rq.lt.annual': ['年假', 'Annual leave'],
  'rq.lt.sick': ['病假', 'Sick leave'],
  'rq.lt.personal': ['事假', 'Personal leave'],
  'rq.lt.comp': ['调休', 'Time off in lieu'],
  'rq.lt.maternity': ['产假', 'Maternity leave'],
  'rq.lt.paternity': ['陪产假', 'Paternity leave'],
  'rq.lt.solo_parent': ['单亲假', 'Solo parent leave'],
  'rq.lt.bereavement': ['丧假', 'Bereavement leave'],
  'rq.lt.marriage': ['婚假', 'Marriage leave'],
  'rq.n_days': ['{n} 天', '{n} day(s)'],
  'rq.n_hours': ['{n} 小时', '{n} hour(s)'],
  'rq.am': ['上午', 'morning'],
  'rq.pm': ['下午', 'afternoon'],
  'rq.punch.on': ['上班', 'clocking on'],
  'rq.punch.off': ['下班', 'clocking off'],
  'rq.punch.both': ['整个班', 'the whole shift'],
  'rq.post.packing': ['打包', 'Packing'],
  'rq.post.rider': ['骑手', 'Rider'],
  'rq.st.pending': ['待审批', 'Waiting'],
  'rq.st.pending_owner': ['待店主批', 'Waiting for the owner'],
  'rq.st.returned': ['退回补充', 'Sent back'],
  'rq.st.approved': ['已批准', 'Approved'],
  'rq.st.rejected': ['已驳回', 'Turned down'],
  'rq.st.withdrawn': ['已撤回', 'Withdrawn'],
  'rq.st.revoked': ['已撤销', 'Called off'],
  'rq.st.revoke_asked': ['申请撤销中', 'Asked to call off'],
  'rq.step.submit': ['提交', 'Sent'],
  'rq.step.resubmit': ['改好再交', 'Sent again'],
  'rq.step.filed': ['替员工记下（直接生效）', 'Written down for the person (in force)'],
  'rq.step.approve': ['批准', 'Approved'],
  'rq.step.reject': ['驳回', 'Turned down'],
  'rq.step.return': ['退回补充', 'Sent back'],
  'rq.step.forward': ['转给店主', 'Passed to the owner'],
  'rq.step.comment': ['留言', 'Comment'],
  'rq.step.withdraw': ['撤回', 'Withdrawn'],
  'rq.step.revoke_ask': ['申请撤销或提前回来', 'Asked to call off or come back early'],
  'rq.step.revoke': ['同意撤销', 'Called off'],
  'rq.step.revoke_no': ['不同意撤销', 'Call-off refused'],
  'rq.step.file': ['加了照片', 'Added a photo'],
  'rq.e.KIND_OFF': ['店里没开这种申请', 'The store does not take this kind of request'],
  'rq.e.OWNER_NO_REQUEST': ['店主不用提申请', 'The owner does not need to ask'],
  'rq.e.NOT_YOURS': ['这是别人的申请', 'This is someone else\'s request'],
  'rq.e.CANNOT_DECIDE': ['这张单不归你批', 'This request is not yours to decide'],
  'rq.e.OWN_REQUEST': ['自己的申请不能自己批', 'You cannot decide your own request'],
  'rq.e.LEAVE_TYPE': ['这种假期停用了', 'This kind of leave is off'],
  'rq.e.LEAVE_OVERLAP': ['这段时间你已经请过假了', 'You already have leave at this time'],
  'rq.e.LEAVE_BLACKOUT': ['这几天店里不批假（比如店庆、节日）', 'The store takes no leave on these days (a holiday, say)'],
  'rq.e.LEAVE_NO_HOURS': ['这种假不能按小时请', 'This kind of leave is not taken by the hour'],
  'rq.e.PUNCH_NO_SHIFT': ['那天找不到对应的打卡记录，改选“整个班”', 'No clocking found that day; choose "the whole shift"'],
  'rq.e.PUNCH_OVERLAP': ['这段时间和已有的打卡记录重叠', 'This overlaps a shift already recorded'],
  'rq.e.PUNCH_FUTURE': ['补卡的时间还没到', 'That time has not come yet'],
  'rq.e.TOO_MANY_PHOTOS': ['最多 6 张照片', 'At most 6 photos'],
  'rq.e.OWNER_ONLY': ['只有店主能改', 'Only the owner can change this'],
  'rq.e.INVALID_STATE': ['这张单的状态变了，刷新看看', 'This request has changed; refresh to see'],
})
