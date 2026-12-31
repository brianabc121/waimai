// Staff requests (docs/STAFF_REQUEST_DESIGN.md): what the back office's
// "申请审批" and the workbench's "我的" block share — the shapes the server
// sends, the words for kinds, states and steps, and how a leave is said.
import { extend, has, intlTag, money, t } from './i18n'
import { spanClock, spanLabel } from './rota'
import type { LeaveShift } from './rota'

export type RqKind = 'leave' | 'punch' | 'swap' | 'overtime' | 'advance' | 'expense' | 'purchase' | 'resign' | 'other'
export type RqStatus = 'peer' | 'pending' | 'returned' | 'approved' | 'rejected' | 'withdrawn' | 'revoked' | 'expired'
export const rqKinds: RqKind[] = ['leave', 'punch', 'swap', 'overtime', 'advance', 'expense', 'purchase', 'resign', 'other']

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
// a swap, a shift given away, an open shift picked up (§6.7); overtime (§6.8)
export interface SwapShift { id: number; day: string; start: number; end: number; label: string; post: string; who: string }
export interface SwapView {
  mode: 'swap' | 'give' | 'pickup'; shift_id: number; with_id?: number; to?: number; shift?: SwapShift; with?: SwapShift
  peer_id?: number; same_post: boolean; peer_name: string; to_name: string; can_answer: boolean
}
// what the swap form sends
export interface SwapInput { mode: 'swap' | 'give' | 'pickup'; shift_id: number; with_id: number; to: number }
export interface OvertimeAsk { day: string; start: string; end: string; pay: 'comp' | 'pay'; hours?: number; shift_id?: number }
// money (§7): borrowing, a claim's receipts, money paid and handed back
export type Repay = 'cash' | 'payroll' | 'expense'
export interface AdvanceAsk { amount: number; repay: Repay; per_month: number; by_day: string }
export const receiptCats = ['food', 'supplies', 'transport', 'repair', 'other'] as const
export type ReceiptCat = typeof receiptCats[number]
export interface ReceiptIn { id?: number; amount: number; day: string; vendor: string; category: ReceiptCat }
export interface StaffReceipt { id: number; amount: number; day: string; vendor: string; category: ReceiptCat; photo: boolean; photo_v?: number; ok: boolean | null; note: string; same: string[] }
export type MoneyWay = 'cash' | 'bank' | 'owner'
export interface StaffMove {
  id: number; user_id: number; user_name: string; request_id: number | null; request_no: string; kind: 'advance' | 'pay' | 'receive'
  amount: number; currency: string; way: MoneyWay; ref: string; note: string; by: string; at: string
  received_at: string | null; disputed_at: string | null; cancelled_at: string | null
  // paid a week ago and not said to be got (§7.4)
  stale?: boolean
}
export interface RequestMoney {
  currency: string; asked: number; approved: number; paid: number; may_pay: number; to_pay: number; due: number; borrowed: number; cap: number | null
  moves: StaffMove[]
  // owed to the person for a week and not paid (§7.4)
  late?: boolean
}
// buying for the store (§7.3): money given before, the person's own, or the
// store paying the supplier; a budget, a line over it the approver looks at
export type PurchaseHow = 'advance' | 'self' | 'supplier'
export const purchaseHows: PurchaseHow[] = ['advance', 'self', 'supplier']
export interface PurchaseAsk { amount: number; how: PurchaseHow; vendor: string }
export interface SupplierPay { id: number; request_id: number; amount: number; currency: string; way: MoneyWay; vendor: string; ref: string; note: string; by: string; at: string; cancelled_at: string | null }
export interface PurchaseView {
  how: PurchaseHow; vendor: string; budget: number; over: number; line: number; settle: '' | 'check' | 'done'; spent: number | null; done_at: string | null
  advanced: number; supplier: SupplierPay[]; supplier_paid: number; supplier_left: number; may_supplier: boolean
  may_call_off: boolean; can_settle: boolean; can_check: boolean
}
// leaving (§7.7): the last day worked; the account then, the shifts given up
export interface ResignAsk { last_day: string }
export interface ResignView { last_day: string; currency: string; due: number; shifts: number; done_at: string | null; unsettled: number | null }
// the month's sheet (§7.6): what comes off the pay and what goes with it
export interface PayrollSettled { id: number; deduct: number; with_pay: number; note: string; by: string; at: string }
export interface PayrollLine {
  user_id: number; name: string; role: string; gone: boolean; deduct: number; with_pay: number; fines: number; bonuses: number; month_end: number; due: number
  days: number; hours: number; overtime: number; leave_days: number; late: number; early: number; absent: number; settled: PayrollSettled | null
}
export interface PayrollSheet { month: string; currency: string; timezone: string; lines: PayrollLine[]; deducted: number; paid_with: number; settled: number; can_settle: boolean }
export interface ReceiptCall { id: number; ok: boolean; note: string }
// a receipt being written on the phone: its photo goes up once the claim is sent
export interface ReceiptDraft extends ReceiptIn { file?: Blob | null; url?: string; photo?: boolean }
export interface LedgerLine { user_id: number; name: string; role: string; gone: boolean; currency: string; due: number; to_pay: number; unconfirmed: number; disputed: number }
export interface LedgerEntry { at: string; kind: string; amount: number; balance: number; request_no: string; way: string; move_id: number | null; note: string }
export interface StaffLedger { currency: string; lines: LedgerLine[]; owed: number; owing: number; can_pay: boolean }
export interface LedgerOfPerson extends LedgerLine { entries: LedgerEntry[]; moves: StaffMove[]; open: StaffRequest[] }
export interface RequestFile { id: number; by: string; mine: boolean; purged: boolean; at: string }
export interface RequestStep { action: string; by: string; by_id: number | null; note: string; at: string }
export interface StaffRequest {
  id: number; branch_id: number; branch_name: string; kind: RqKind; no: string; user_id: number; user_name: string; role: string
  posts: { kind: string; station_name?: string; custom_name?: string }[]; hired_on: string; status: RqStatus; approver: 'any' | 'owner'
  title: string; body: string; leave?: RequestLeave; punch?: PunchAsk; punch_look?: PunchLook; swap?: SwapView; overtime?: OvertimeAsk
  advance?: AdvanceAsk; amount: number; currency: string; receipts?: StaffReceipt[]; money?: RequestMoney; can_pay?: boolean
  purchase?: PurchaseView; resign?: ResignView
  revoke?: { asked_at: string; from: string; note: string }; filed_by: string; decided_by: string; decided_at: string | null
  submitted_at: string; updated_at: string; file_count: number; files?: RequestFile[]; steps?: RequestStep[]
  mine: boolean; can_decide: boolean; can_withdraw: boolean; can_revoke: boolean; can_edit: boolean; can_file: boolean; can_answer?: boolean
}
export interface RequestPerson { id: number; name: string; role: string }
export interface LeaveNow { request_id: number; type_code: string; type_name: string; ends_at: string; last: string }
export interface MyRequests {
  kinds: RqKind[]; items: StaffRequest[]; asks: StaffRequest[]; open: number; todo: number; on_leave: LeaveNow | null; mates: RequestPerson[]
  approvers: string[]; owner: boolean; today: string; notice_days: number
  currency: string; due: number; advance_cap: number | null; unconfirmed: number
}
export interface RequestBox { items: StaffRequest[]; counts: Record<string, number>; todo: number; to_pay: number; people: RequestPerson[]; today: string; currency: string }
export interface RequestSettings {
  kinds: Record<RqKind, { on: boolean; approver: 'any' | 'owner' | 'none' }>; notice_days: number; blackout: Blackout[]; punch_flag: number
  proof_days: number; day_hours: number; owner_over: number | null; owner_over_default?: number; advance_cap: number | null; purchase_over: number; updated_by: string; updated_at: string | null
}
export interface LeavePerson { user_id: number; name: string; role: string; hired_on: string; balances: LeaveBalance[] }
export interface LeaveOff { request_id: number; no: string; user_id: number; name: string; type_id: number; first: string; last: string; starts_at: string; ends_at: string; unit: string }
export interface LeavePeople { types: LeaveType[]; people: LeavePerson[]; off: LeaveOff[]; today: string }
export interface LeaveEntry { type_id: number; kind: string; amount: number; no?: string; by: string; note: string; at: string }
// what the leave form sends
export interface LeaveAsk { type_id: number; unit: 'day' | 'half' | 'hour'; from: string; to: string; half: 'am' | 'pm' | ''; start: string; end: string; cover_id: number | null }

export const kindIcon: Record<RqKind, string> = { leave: '🏖️', punch: '🕘', swap: '🔁', overtime: '⏱️', advance: '💵', expense: '🧾', purchase: '🛒', resign: '👋', other: '📝' }
// a pill's colour for a state: the same in the back office and on the phone
export const statusClass = (s: RqStatus) => ({ peer: 'warn', pending: 'warn', returned: 'bad', approved: 'ok', rejected: 'bad', withdrawn: 'plain',
  revoked: 'plain', expired: 'plain' } as const)[s]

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
// a shift of a swap: "12-28 周一 早班 09:00–17:00"
export const swapShiftText = (s: SwapShift) => [dayText(s.day), spanLabel(s), spanClock(s)].filter(Boolean).join(' ')
// what a swap asks: "换班 · 周一 ↔ 周六", "让班给阿成 · 周三", "放出去 · 周四", "认领缺人班 · 周四"
export function swapWhat(s: SwapView): string {
  const day = s.shift ? dayText(s.shift.day) : ''
  switch (s.mode) {
    case 'swap': return `${t('rq.kind.swap')} · ${day} ↔ ${s.with ? dayText(s.with.day) : ''}`
    case 'give': return `${s.to ? t('rq.sw.give_to', { name: s.to_name }) : t('rq.sw.give_up')} · ${day}`
  }
  return `${t('rq.sw.pickup')} · ${day}`
}
// overtime in a line: "加班 · 12-28 周一 18:00–20:30（2.5 小时，记调休）"
export const overtimeText = (o: OvertimeAsk) =>
  `${dayText(o.day)} ${o.start}–${o.end}${o.end <= o.start ? ' ' + t('rq.ot.next_day') : ''} · ${amountText(o.hours ?? 0, 'hour')} · ${t('rq.ot.' + o.pay)}`
// a request's line in a list: "请假 · 年假 2 天", "补卡 · 12-07 下班", or its own title
export function rqTitle(r: StaffRequest): string {
  if (r.kind === 'leave' && r.leave) return `${t('rq.kind.leave')} · ${leaveName(r.leave.type_code, r.leave.type_name)} ${amountText(r.leave.amount, r.leave.quota_unit)}`
  if (r.kind === 'punch' && r.punch) return `${t('rq.kind.punch')} · ${dayText(r.punch.day)} ${t('rq.punch.' + r.punch.which)}`
  if (r.kind === 'swap' && r.swap) return swapWhat(r.swap)
  if (r.kind === 'overtime' && r.overtime) return `${t('rq.kind.overtime')} · ${dayText(r.overtime.day)} ${amountText(r.overtime.hours ?? 0, 'hour')}`
  if ((r.kind === 'advance' || r.kind === 'expense') && r.amount) return `${t('rq.kind.' + r.kind)} · ${money(r.amount, r.currency)}`
  if (r.kind === 'purchase') return `${t('rq.kind.purchase')} · ${r.title}`
  if (r.kind === 'resign' && r.resign) return `${t('rq.kind.resign')} · ${t('rq.rs.last', { day: dayText(r.resign.last_day) })}`
  return r.title || t('rq.kind.' + r.kind)
}
// the state as said to the person; a pending one says who decides
export function statusText(r: StaffRequest): string {
  if (r.status === 'approved' && r.revoke) return t('rq.st.revoke_asked')
  if (r.status === 'pending') return t(r.approver === 'owner' ? 'rq.st.pending_owner' : 'rq.st.pending')
  if (r.status === 'peer') return t('rq.st.peer', { name: r.swap?.peer_name ?? '' })
  return t('rq.st.' + r.status)
}
// currency: the store's, for the amounts an error names
export function rqError(e: unknown, currency?: string): string {
  const err = e as { code?: string; message?: string; details?: { name?: string; cap?: number; owed?: number; left?: number; due?: number } }
  const k = 'rq.e.' + (err.code ?? '')
  const d = err.details ?? {}
  const m = (v?: number) => v === undefined ? '' : money(v, currency)
  const due = d.due === undefined ? '' : d.due < 0 ? t('rq.rs.owes', { n: m(-d.due) }) : t('rq.rs.owed', { n: m(d.due) })
  return has(k) ? t(k, { name: d.name ?? '', cap: m(d.cap), owed: m(d.owed), left: m(d.left), due }) : err.message ?? String(e)
}
// the person's posts in a line ("饮品台、打包")
export const postsText = (r: StaffRequest) => r.posts.map(p => p.kind === 'station' ? p.station_name ?? '' : p.kind === 'custom' ? p.custom_name ?? ''
  : has('rq.post.' + p.kind) ? t('rq.post.' + p.kind) : p.kind).filter(Boolean).join('、')

extend({
  'rq.kind.leave': ['请假', 'Leave'],
  'rq.kind.punch': ['补卡', 'Missed clocking'],
  'rq.kind.other': ['其他', 'Other'],
  'rq.kind.swap': ['换班', 'Shift swap'],
  'rq.kind.overtime': ['加班', 'Overtime'],
  'rq.kind.advance': ['借钱', 'Borrow'],
  'rq.kind.expense': ['报销', 'Expense claim'],
  'rq.kind_hint.advance': ['借支、预支工资', 'An advance on your pay'],
  'rq.kind.purchase': ['采购', 'Purchase'],
  'rq.kind.resign': ['离职', 'Leaving'],
  'rq.kind_hint.purchase': ['先批再买店里的东西', 'Ask before buying for the store'],
  'rq.kind_hint.resign': ['定最后上班的一天', 'Your last day at work'],
  'rq.rs.last': ['最后一天 {day}', 'last day {day}'],
  'rq.rs.owes': ['欠店里 {n}', 'owes the store {n}'],
  'rq.rs.owed': ['店里欠 {n}', 'is owed {n}'],
  'rq.e.STAFF_UNSETTLED': ['钱还没结清（{due}），先在“往来账”收回或付清', 'The money is not square yet ({due}); settle it under "Accounts" first'],
  'rq.e.PAYROLL_SETTLED': ['这个月已经结过了，先撤销再结', 'This month is settled already; undo it first'],
  'rq.kind_hint.expense': ['自己垫钱买了店里的东西', 'You paid for the store'],
  'rq.e.ADVANCE_CAP': ['店里每人最多同时欠 {cap}，你现在欠和在借的一共 {owed}', 'One person may owe the store at most {cap}; you owe and ask {owed} already'],
  'rq.e.RECEIPT_PHOTO': ['还有收据没传照片', 'A receipt has no photo yet'],
  'rq.e.PAY_TOO_MUCH': ['超过要付的了，最多 {left}', 'More than is to be paid: at most {left}'],
  'rq.e.NOTHING_OWED': ['他欠店里的没这么多，最多 {owed}', 'They owe the store less than that: at most {owed}'],
  'rq.e.IDEMPOTENCY_CONFLICT': ['这一笔刚才已经按另一个数记过了，刷新看看', 'This was just recorded with another amount; refresh to see'],
  'rq.e.WALLET_DUPLICATE': ['这一笔已经记过了，刷新看看', 'This was recorded already; refresh to see'],
  'rq.kind_hint.swap': ['换班、让班、认领缺人班', 'Swap, give away or take a shift'],
  'rq.kind_hint.overtime': ['记调休或算加班费', 'As time off or paid'],
  'rq.sw.give_to': ['让班给{name}', 'Shift to {name}'],
  'rq.sw.give_up': ['放出去', 'Shift given up'],
  'rq.sw.pickup': ['认领缺人班', 'Open shift taken'],
  'rq.ot.comp': ['记调休', 'as time off'],
  'rq.ot.pay': ['算加班费', 'paid'],
  'rq.ot.next_day': ['（到次日）', '(next day)'],
  'rq.st.peer': ['等{name}同意', 'Waiting for {name}'],
  'rq.st.expired': ['已作废', 'Lapsed'],
  'rq.step.peer_yes': ['同意了', 'Said yes'],
  'rq.step.peer_no': ['不同意', 'Said no'],
  'rq.step.auto': ['自动生效（同岗位换班不用批）', 'Went through by itself (a swap within the post)'],
  'rq.step.expire': ['一天没人回复，作废', 'Nobody answered in a day; lapsed'],
  'rq.step.taken': ['这个班给了别人', 'The shift went to someone else'],
  'rq.e.SHIFT_NOT_YOURS': ['这个班现在不是你的', 'This shift is not yours now'],
  'rq.e.SHIFT_STARTED': ['这个班已经开始了', 'This shift has started'],
  'rq.e.SHIFT_CHANGED': ['排班改过了，和申请时不一样，请重新提', 'The rota changed since it was asked; ask again'],
  'rq.e.SHIFT_TAKEN': ['这个班已经有人了', 'Somebody has this shift now'],
  'rq.e.SHIFT_GONE': ['排班上已经没有这个班了', 'The shift is no longer on the rota'],
  'rq.e.SWAP_ASKED': ['这个班已经在申请中了', 'This shift is asked about already'],
  'rq.e.SWAP_BUSY': ['{name}那时有别的班', '{name} has another shift then'],
  'rq.e.SWAP_LEAVE': ['{name}那时在休假', '{name} is on leave then'],
  'rq.e.NO_COMP_TYPE': ['店里没有“调休”这种假期，只能算加班费', 'The store has no time off in lieu; overtime can only be paid'],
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
  'rq.e.LEAVE_UNIT_IN_USE': ['这种假已经发过或请过，不能再改按天还是按小时', 'This kind of leave has been given or taken: day or hour stays as it is'],
  'rq.e.PUNCH_NO_SHIFT': ['那天找不到对应的打卡记录，改选“整个班”', 'No clocking found that day; choose "the whole shift"'],
  'rq.e.PUNCH_OVERLAP': ['这段时间和已有的打卡记录重叠', 'This overlaps a shift already recorded'],
  'rq.e.PUNCH_FUTURE': ['补卡的时间还没到', 'That time has not come yet'],
  'rq.e.TOO_MANY_PHOTOS': ['最多 6 张照片', 'At most 6 photos'],
  'rq.e.OWNER_ONLY': ['只有店主能改', 'Only the owner can change this'],
  'rq.e.INVALID_STATE': ['这张单的状态变了，刷新看看', 'This request has changed; refresh to see'],
})
