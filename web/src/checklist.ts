// The daily checklists (docs/CHECKLIST_DESIGN.md): what the back office and
// the workbench share — the shapes the server answers, times in the store's
// zone, and the words for states and ways of proving an item.
import { extend, t } from './i18n'
import { clock } from './views/staff/time'

export type CkMethod = 'tick' | 'photo' | 'text'
export interface CkTarget { kind: string; user_id?: number | null; name?: string }
export interface CkItem {
  id: number; name: string; note: string; at_min: number | null; method: CkMethod
  min_photos: number; max_photos: number; album: boolean; selfie: boolean; refs: number[]
}
export interface Checklist {
  id: number; branch_id: number; name: string; icon: string; status: 'on' | 'off'; split: 'shared' | 'each'
  days_kind: 'daily' | 'weekly' | 'monthly' | 'once'; weekdays: number[]; monthdays: number[]; once_day: string
  start_anchor: 'fixed' | 'open' | 'close' | 'shift_start' | 'shift_end'; start_at: string; start_offset: number; start_shift: string
  times: string[]; every_min: number; every_until: string; due_min: number; due_anchor: boolean; close_min: number; grace_min: number
  remind_start: boolean; remind_at: boolean; remind_before: number; remind_late: boolean; escalate_min: number
  branches: number[]; targets: CkTarget[]; items: CkItem[]
  updated_at?: string; updated_by?: string; off_at?: string | null; editable?: boolean
}
export interface CkStore { id: number; name: string; open: string; close: string; timezone: string; manage: boolean }
export interface CkPerson { id: number; name: string; role: string }
export interface PostName { id: number; name: string; people: number }
export interface CkPage {
  lists: Checklist[]; stores: CkStore[]; stations: string[]; custom_posts: PostName[]; shifts: string[]; staff: CkPerson[]; manage: boolean
}

export type CkState = 'upcoming' | 'todo' | 'soon' | 'late' | 'done' | 'late_done' | 'missed' | 'skipped'
export interface CkMark {
  id: number; item_id: number | null; name: string; note: string; method: CkMethod; min_photos: number; max_photos: number
  album: boolean; selfie: boolean; at_time: string | null; due_at: string; status: string; state: CkState
  done_by: number | null; done_by_name: string; done_at: string | null; late_min: number; text: string
  distance_m: number | null; via: string; photos: number[]; purged: number; refs: number[]; can_undo: boolean
}
export interface CkRun {
  id: number; checklist_id: number; name: string; icon: string; day: string; seq: number; split: 'shared' | 'each'
  user_id: number | null; starts_at: string; due_at: string; closes_at: string; status: string; state: CkState
  done: number; total: number; late_min: number; done_at: string | null; assignees: number[]; doers: number[]
  photos: number; next_at: string | null; marks?: CkMark[]
}
export interface WorkDay {
  now: string; day: string; timezone: string; store: string; runs: CkRun[]; left: number; late: number; next_due: string | null; any: boolean
}
export interface CkCounts { total: number; done: number; on_time: number; late: number; overdue: number; missed: number; skipped: number; photos: number; upcoming: number }
export interface CkPhotoRef { id: number; run_id: number; mark_id: number; list: string; item: string; by: string; taken_at: string; distance_m: number | null }
export interface CkBoard {
  now: string; day: string; timezone: string; open: string; close: string; counts: CkCounts; runs: CkRun[]
  lists: { id: number; name: string; icon: string }[]; people: CkPerson[]; photos: CkPhotoRef[]; any: boolean
}

export const hhmm = (iso: string | null | undefined, tz: string) => iso ? clock(iso, tz) : ''
export const minToHHMM = (m: number) => { const x = ((Math.round(m) % 1440) + 1440) % 1440; return `${String(Math.floor(x / 60)).padStart(2, '0')}:${String(x % 60).padStart(2, '0')}` }
export const hhmmToMin = (s: string) => { const [h, m] = s.split(':').map(Number); return (h || 0) * 60 + (m || 0) }

// what colour a state wears: the same in the back office and on the phone
export const stateClass = (s: CkState) => ({ done: 'ok', late_done: 'warn', late: 'bad', missed: 'dark', skipped: 'plain', soon: 'brand', todo: 'info', upcoming: 'plain' } as const)[s]

// the words of "when": "每天 09:00 开始 · 30 分钟内做完"
export function whenText(c: Checklist): string {
  const days = c.days_kind === 'daily' ? t('dk.days.daily') : c.days_kind === 'weekly' ? c.weekdays.map(d => t('dk.wd.' + d)).join('、')
    : c.days_kind === 'monthly' ? t('dk.days.monthly_n', { days: c.monthdays.join('、') }) : c.once_day
  let start: string
  if (c.times.length) start = c.times.join('、')
  else if (c.start_anchor === 'fixed') start = c.start_at
  else {
    const what = c.start_anchor === 'open' ? t('dk.anchor.open') : c.start_anchor === 'close' ? t('dk.anchor.close')
      : t(c.start_anchor === 'shift_start' ? 'dk.anchor.shift_start_n' : 'dk.anchor.shift_end_n', { shift: c.start_shift })
    start = c.start_offset === 0 ? what : t(c.start_offset < 0 ? 'dk.before_n' : 'dk.after_n', { what, n: Math.abs(c.start_offset) })
  }
  const every = c.every_min ? ' · ' + t('dk.every_n', { n: c.every_min, until: c.every_until }) : ''
  return `${days} · ${start}${every}`
}

export function whoText(c: Checklist, staff: CkPerson[]): string {
  return c.targets.map(x => x.kind === 'user' ? staff.find(p => p.id === x.user_id)?.name ?? '?'
    : x.kind === 'station' || x.kind === 'custom' ? x.name ?? '' : t('dk.who.' + x.kind)).join('、')
}

extend({
  'dk.nav': ['每日清单', 'Daily checklists'],
  'dk.sub': ['写好每天要做的事，员工在工作台上一项项做，系统记谁、几点、有没有晚。', 'Write down what is done every day; staff tick it off on the workbench, and who, when and how late is kept.'],
  'dk.tab.today': ['今天', 'Today'],
  'dk.tab.lists': ['清单', 'Checklists'],
  'dk.tab.settings': ['设置', 'Settings'],
  'dk.new': ['新建清单', 'New checklist'],
  // states
  'dk.st.upcoming': ['没到点', 'Not yet'],
  'dk.st.todo': ['进行中', 'Open'],
  'dk.st.soon': ['快截止', 'Due soon'],
  'dk.st.late': ['逾期', 'Overdue'],
  'dk.st.done': ['完成', 'Done'],
  'dk.st.late_done': ['晚了完成', 'Done late'],
  'dk.st.missed': ['漏做', 'Missed'],
  'dk.st.skipped': ['跳过', 'Skipped'],
  'dk.late_n': ['晚了 {n} 分钟', '{n} min late'],
  'dk.overdue_n': ['逾期 {n} 分钟', '{n} min overdue'],
  // ways of proving an item
  'dk.m.tick': ['打勾', 'Tick'],
  'dk.m.photo': ['拍照', 'Photo'],
  'dk.m.text': ['写一句', 'A line'],
  'dk.photos_n': ['拍 {n} 张', '{n} photo(s)'],
  'dk.photos_range': ['拍 {min}–{max} 张', '{min}–{max} photos'],
  'dk.live_only': ['只能现场拍', 'Taken on the spot'],
  'dk.album_ok': ['可以用相册', 'Album allowed'],
  // when
  'dk.days.daily': ['每天', 'Every day'],
  'dk.days.weekly': ['每周几', 'Some weekdays'],
  'dk.days.monthly': ['每月几号', 'Some days of the month'],
  'dk.days.once': ['只一天', 'One day'],
  'dk.days.monthly_n': ['每月 {days} 号', 'Monthly on {days}'],
  'dk.wd.0': ['周日', 'Sun'], 'dk.wd.1': ['周一', 'Mon'], 'dk.wd.2': ['周二', 'Tue'], 'dk.wd.3': ['周三', 'Wed'],
  'dk.wd.4': ['周四', 'Thu'], 'dk.wd.5': ['周五', 'Fri'], 'dk.wd.6': ['周六', 'Sat'],
  'dk.anchor.fixed': ['固定钟点', 'A clock time'],
  'dk.anchor.open': ['开门', 'Opening'],
  'dk.anchor.close': ['打烊', 'Closing'],
  'dk.anchor.shift_start': ['班次开始', 'Shift start'],
  'dk.anchor.shift_end': ['班次结束', 'Shift end'],
  'dk.anchor.shift_start_n': ['{shift}开始', '{shift} starts'],
  'dk.anchor.shift_end_n': ['{shift}结束', '{shift} ends'],
  'dk.before_n': ['{what}前 {n} 分钟', '{n} min before {what}'],
  'dk.after_n': ['{what}后 {n} 分钟', '{n} min after {what}'],
  'dk.every_n': ['每 {n} 分钟一次，到 {until}', 'every {n} min until {until}'],
  // who
  'dk.who.all': ['全体员工', 'Everyone'],
  'dk.who.packing': ['打包台', 'Packing'],
  'dk.who.rider': ['骑手', 'Riders'],
  'dk.who.warehouse': ['集运仓库', 'Warehouse'],
  'dk.who.pickup_point': ['自提点', 'Pickup point'],
  'dk.who.manager': ['经理', 'Managers'],
  'dk.who.cashier': ['接单员', 'Order takers'],
  'dk.split.shared': ['大家一份', 'One for all'],
  'dk.split.each': ['每人一份', 'One each'],
  'dk.items_n': ['{n} 项', '{n} items'],
  'dk.due_at': ['{at} 截止', 'due {at}'],
  'dk.starts_at': ['{at} 开始', 'starts {at}'],
  'dk.done_of': ['{done}/{total}', '{done}/{total}'],
  'dk.by_at': ['{name} {at}', '{name} {at}'],
  'dk.e.NOT_YET': ['还没到开始时间', 'It has not started yet'],
  'dk.e.CLOSED': ['已经关闭，不能再做了', 'It is closed and can no longer be done'],
  'dk.e.NOT_YOURS': ['这份清单不是发给你的', 'This checklist is not yours'],
  'dk.e.NEED_PHOTOS': ['先拍照（还差 {n} 张）', 'Take the photos first ({n} more)'],
  'dk.e.TOO_MANY_PHOTOS': ['照片已经够了', 'That is enough photos'],
  'dk.e.TOO_LATE_TO_UNDO': ['超过 2 分钟，不能撤回了', 'More than 2 minutes ago: it stays'],
  'dk.e.HAS_RECORDS': ['这份清单已经有人做过，只能停用（记录会留着）', 'It has been done before: turn it off instead (its records stay)'],
  'dk.e.CHECKLIST_ALL_DAY': ['“{store}”全天营业，没有开门时间可以算，请用固定钟点', '"{store}" is open all day, with no opening to count from: use a clock time'],
  'dk.e.CHECKLIST_STORES': ['你不能在这些门店放清单', 'You cannot put checklists in these stores'],
  'dk.e.REMINDED': ['几分钟前刚提醒过', 'They were reminded a few minutes ago'],
  'dk.e.POST_NAME_TAKEN': ['已经有这个岗位了', 'The store already has that post'],
})

// errText words an error of these pages.
export function ckError(e: unknown): string {
  const err = e as { code?: string; message?: string; details?: Record<string, unknown> }
  const k = 'dk.e.' + (err.code ?? '')
  if (t(k) === k) return err.message ?? String(e)
  if (err.code === 'NEED_PHOTOS') return t(k, { n: Number(err.details?.need ?? 1) - Number(err.details?.have ?? 0) })
  if (err.code === 'CHECKLIST_ALL_DAY') return t(k, { store: String(err.details?.store ?? '') })
  return t(k)
}
