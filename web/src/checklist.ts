// The daily checklists (docs/CHECKLIST_DESIGN.md): what the back office and
// the workbench share — the shapes the server answers, times in the store's
// zone, and the words for states and ways of proving an item.
import { tryAgainStatus } from './httpStatus'
import { extend, t } from './i18n'
import { clock } from './views/staff/time'

export type CkMethod = 'tick' | 'photo' | 'text' | 'number' | 'okfail' | 'scan' | 'count' | 'receive' | 'template'
// the kinds of stock document a "按模板做一张单" item makes (docs/INVENTORY_FORM_DESIGN.md §13.6)
export type CkTplKind = 'receive' | 'waste' | 'transfer'
export const CK_TPL_KINDS: CkTplKind[] = ['receive', 'waste', 'transfer']
export interface CkTarget { kind: string; user_id?: number | null; name?: string }
export interface CkItem {
  id: number; name: string; note: string; at_min: number | null; method: CkMethod
  min_photos: number; max_photos: number; album: boolean; selfie: boolean; refs: number[]
  unit: string; low: number | null; high: number | null; fixes: string[]; retest_min: number; tell_boss: boolean
  skippable: boolean; skip_reasons: string[]
  // a scan item's code, made when it is saved
  scan_code?: string
  // "怎么做" (§5.4): a training manual of the merchant's, or one of its steps
  manual_id: number | null; manual_step: number | null
  // a count item's count sheet, by its name in each store ("" any)
  count_sheet: string
  // a template item's kind and template, by its name in each store
  tpl_kind: CkTplKind | ''; tpl_name: string
}
// a manual to hang on an item, on the editor
export interface CkManualRef { id: number; title: string; status: 'draft' | 'published' | 'off'; see_all: boolean; steps: { id: number; title: string }[] }
// an item's "怎么做" as the person doing it gets it (only where they may read the manual)
export interface CkHow { manual_id: number; title: string; step?: number; step_no?: number; step_title?: string }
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

// awayOf is how far from the store a piece of work was done, when the server
// marked it "not in the store" (farther than the store's own away_m; flag
// `away`): null for work done in the store. The pages said "离店 N 米" for
// every tick that carried a position, 12 m from the fryer too (review 21f1e0c
// F08+F09a+F09b-11); a fixed 300 m before that was not the store's line.
export const awayOf = (m: { distance_m: number | null; flags?: string[] | null }): number | null =>
  m.distance_m !== null && (m.flags ?? []).includes('away') ? m.distance_m : null
export type CkState = 'upcoming' | 'todo' | 'soon' | 'late' | 'done' | 'late_done' | 'missed' | 'skipped' | 'abnormal' | 'returned'
export interface CkMark {
  id: number; item_id: number | null; name: string; note: string; method: CkMethod; min_photos: number; max_photos: number
  album: boolean; selfie: boolean; at_time: string | null; due_at: string; status: string; state: CkState
  done_by: number | null; done_by_name: string; done_at: string | null; late_min: number; text: string
  distance_m: number | null; via: string; photos: number[]; purged: number; refs: number[]; can_undo: boolean
  unit: string; low: number | null; high: number | null; fixes: string[]; retest_min: number; skippable: boolean; skip_reasons: string[]
  value: number | null; ok: boolean | null; abnormal: boolean; fix: string; retest_of: number | null; redo_of: number | null
  review: '' | 'ok' | 'redo'; review_by: string; review_at: string | null; review_note: string
  // what looks wrong (managers only); the person sees "watched"; sent later from a phone without signal
  flags?: CkFlag[]; watched?: boolean; offline: boolean
  how?: CkHow
  // a count or goods-in item: the store keeps stock (else it is a tick), its sheet here, what ticked it
  stock?: CkStock
}
export interface CkStock {
  on: boolean; sheet: string; sheet_id: number | null; doc_id: number | null; doc_no: string
  // a template item: the kind and name, and this store's template of them (none: the store has no such template)
  tpl_kind?: CkTplKind; tpl_name?: string; tpl_id?: number | null
}
const STOCK_METHODS: CkMethod[] = ['count', 'receive', 'template']
// an item done by counting, taking goods in or a document from a template, in a store that keeps stock
export const stockItem = (m: CkMark) => STOCK_METHODS.includes(m.method) && !!m.stock?.on
// an item done with one tap: a tick, or a stock item where there is no stock
export const tickItem = (m: CkMark) => m.method === 'tick' || (STOCK_METHODS.includes(m.method) && !m.stock?.on)
// a template item ticked with 今天没有: done, with no document
export const noneToday = (m: CkMark) => m.method === 'template' && m.status === 'done' && !!m.stock?.on && !m.stock.doc_id
export type CkFlag = 'away' | 'no_pos' | 'fast' | 'same_photo' | 'not_live' | 'same_number' | 'offline'
// the flags that are more than "sent later"
export const suspectFlags = (fs: CkFlag[] | undefined) => (fs ?? []).filter(f => f !== 'offline')
export interface CkRun {
  id: number; checklist_id: number; name: string; icon: string; day: string; seq: number; split: 'shared' | 'each'
  user_id: number | null; starts_at: string; due_at: string; closes_at: string; status: string; state: CkState
  done: number; total: number; late_min: number; done_at: string | null; assignees: number[]; doers: number[]
  photos: number; next_at: string | null; marks?: CkMark[]
  skip_kind: '' | 'run' | 'day'; skip_reason: string; abnormal: number; unseen: number
}
export interface WorkDay {
  now: string; day: string; timezone: string; store: string; runs: CkRun[]; left: number; late: number; next_due: string | null; any: boolean
}
export interface CkCounts {
  total: number; done: number; on_time: number; late: number; overdue: number; missed: number; skipped: number; photos: number; upcoming: number
  abnormal: number; unseen: number; to_look: number
}
export interface CkPhotoRef { id: number; run_id: number; mark_id: number; list: string; item: string; by: string; taken_at: string; distance_m: number | null }
export interface CkBoard {
  now: string; day: string; timezone: string; open: string; close: string; counts: CkCounts; runs: CkRun[]
  lists: { id: number; name: string; icon: string }[]; people: CkPerson[]; photos: CkPhotoRef[]; any: boolean
  day_off: { day: string; reason: string; by: string } | null
}
export interface CkTemplate { key: string; kind: string; fits: boolean; list: Checklist }
export interface CkSettings { photo_days: number; objects: boolean; kitchen_bar: boolean; summary: boolean; away_m: number }

// the records (§9.3), the photo wall, the numbers (§9.4), several stores (§9.5)
export interface CkRecord extends CkRun { redo: number; flagged: number; offline: number; skipped: number }
export interface CkRecords {
  from: string; to: string; timezone: string; records: CkRecord[]; people: CkPerson[]; lists: { id: number; name: string; icon: string }[]; more: boolean
}
export interface CkWallPhoto extends CkPhotoRef { day: string; flags: CkFlag[]; review: string; status: string }
export interface CkPersonStat {
  id: number; name: string; should: number; done: number; on_time: number; late: number; late_avg: number; missed: number
  abnormal: number; redo: number; flagged: number; rate: number | null
}
export interface CkStats {
  from: string; to: string; days: string[]; timezone: string; totals: CkPersonStat; people: CkPersonStat[]
  lists: { id: number; name: string; icon: string; rate: number | null; missed: number; days: { day: string; rate: number | null; missed: number; off: boolean }[] }[]
  hours: { hour: number; due: number; late: number; missed: number }[]
}
export interface CkStoreRow { id: number; name: string; counts: CkCounts; rate: number | null; any: boolean; day_off: boolean; timezone: string }

export const hhmm = (iso: string | null | undefined, tz: string) => iso ? clock(iso, tz) : ''
export const minToHHMM = (m: number) => { const x = ((Math.round(m) % 1440) + 1440) % 1440; return `${String(Math.floor(x / 60)).padStart(2, '0')}:${String(x % 60).padStart(2, '0')}` }
export const hhmmToMin = (s: string) => { const [h, m] = s.split(':').map(Number); return (h || 0) * 60 + (m || 0) }

// what colour a state wears: the same in the back office and on the phone
export const stateClass = (s: CkState) => ({ done: 'ok', late_done: 'warn', late: 'bad', missed: 'dark', skipped: 'plain', soon: 'brand', todo: 'info', upcoming: 'plain', abnormal: 'abn', returned: 'bad' } as const)[s]

// a number with its unit, and a normal range: "8.5 °C", "0–5 °C", "≤ -18 °C"
export const withUnit = (v: number | null, unit: string) => v === null ? '' : unit ? `${v} ${unit}` : String(v)
export function rangeText(low: number | null, high: number | null, unit: string): string {
  const u = unit ? ' ' + unit : ''
  if (low !== null && high !== null) return `${low}–${high}${u}`
  if (low !== null) return `≥ ${low}${u}`
  if (high !== null) return `≤ ${high}${u}`
  return ''
}
export const outOfRange = (v: number, low: number | null, high: number | null) => (low !== null && v < low) || (high !== null && v > high)
// what an item done says: "8.5 °C · 调低温度", "异常 · 有点味道", "“3℃”"
export function answerText(m: CkMark): string {
  const parts: string[] = []
  if (m.method === 'number' && m.value !== null) parts.push(withUnit(m.value, m.unit))
  if (m.method === 'okfail' && m.ok !== null) parts.push(t(m.ok ? 'dk.ok' : 'dk.abn'))
  if (noneToday(m)) parts.push(t('dk.w.none_today'))
  if (m.fix) parts.push(m.fix)
  if (m.text) parts.push(m.status === 'skipped' ? t('dk.skip_why', { why: m.text }) : `“${m.text}”`)
  return parts.join(' · ')
}
// a follow-up's name: "复测：冷藏柜温度", "重做：门口地面"
export const markName = (m: CkMark) => m.retest_of ? t('dk.retest_of', { name: m.name }) : m.redo_of ? t('dk.redo_of', { name: m.name }) : m.name

// what needs a manager's look (§9.1): times overdue (remind them), answers
// abnormal not looked at, items missed with no line yet
export interface CkAttention { key: string; kind: 'late' | 'abnormal' | 'missed'; run: CkRun; mark: CkMark | null }
export function ckAttention(runs: CkRun[]): CkAttention[] {
  const out: CkAttention[] = []
  for (const r of runs) {
    if (r.state === 'late') out.push({ key: 'r' + r.id, kind: 'late', run: r, mark: null })
    for (const m of r.marks ?? []) {
      if (m.abnormal && !m.review) out.push({ key: 'm' + m.id, kind: 'abnormal', run: r, mark: m })
      else if (m.status === 'missed' && !m.review_note) out.push({ key: 'm' + m.id, kind: 'missed', run: r, mark: m })
    }
  }
  const rank = { late: 0, abnormal: 1, missed: 2 }
  return out.sort((a, b) => rank[a.kind] - rank[b.kind] || a.run.due_at.localeCompare(b.run.due_at))
}

// a blank item, as the editor adds one
export const blankItem = (): CkItem => ({ id: 0, name: '', note: '', at_min: null, method: 'tick', min_photos: 1, max_photos: 3, album: false, selfie: false,
  refs: [], unit: '', low: null, high: null, fixes: [], retest_min: 0, tell_boss: true, skippable: false, skip_reasons: [], scan_code: '',
  manual_id: null, manual_step: null, count_sheet: '', tpl_kind: '', tpl_name: '' })

// the link a scan item's code opens on the workbench
export const scanURL = (code: string) => `${location.origin}/work?tab=checklist&scan=${code}`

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
  'dk.st.abnormal': ['异常', 'Abnormal'],
  'dk.st.returned': ['打回', 'Sent back'],
  'dk.late_n': ['晚了 {n} 分钟', '{n} min late'],
  'dk.overdue_n': ['逾期 {n} 分钟', '{n} min overdue'],
  // ways of proving an item
  'dk.m.tick': ['打勾', 'Tick'],
  'dk.m.photo': ['拍照', 'Photo'],
  'dk.m.text': ['写一句', 'A line'],
  'dk.m.number': ['填数字', 'A number'],
  'dk.m.okfail': ['正常/异常', 'OK / not OK'],
  'dk.ok': ['正常', 'OK'],
  'dk.abn': ['异常', 'Not OK'],
  'dk.skip_why': ['没做：{why}', 'Not done: {why}'],
  'dk.retest': ['复测', 'Check again'],
  'dk.redo': ['重做', 'Redo'],
  'dk.retest_of': ['复测：{name}', 'Check again: {name}'],
  'dk.redo_of': ['重做：{name}', 'Redo: {name}'],
  'dk.sent_back': ['{who}打回：{why}', '{who} sent it back: {why}'],
  'dk.looked_ok': ['{who}看过，合格', '{who}: fine'],
  // the back office's "我的清单" drawer (§7.5)
  'dk.desk.mine': ['我的清单', 'My checklist'],
  'dk.desk.hint': ['发给你的清单在这里做；要拍照的项用手机扫码拍。', 'Do your checklists here; items with photos are taken on your phone by scanning the code.'],
  // the kitchen screen's line (§7.6)
  'dk.k.late': ['逾期', 'Overdue'],
  'dk.k.on_phone': ['请在自己手机的工作台上做（大屏大家共用，不知道是谁做的）', 'Do it on your own phone\'s workbench (the screen is shared, so it cannot tell who did it)'],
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
  'dk.e.NEED_FIX': ['选一个处理办法，或写一句做了什么', 'Pick what was done about it, or write a line'],
  'dk.e.NOT_DONE': ['这一项还没做完，或者已经打回了', 'This item is not done, or it was sent back already'],
  'dk.e.RUN_SKIPPED': ['这一次已经标了“这次不做”，先收回再打回重做', 'This time is marked not to be done: take that back before sending an item back'],
  // the third batch: scanning, offline, what looks wrong (§10)
  'dk.m.scan': ['扫码', 'Scan'],
  'dk.e.OFFLINE_TOO_OLD': ['没网时做的太久以前了（或手机时间不对），请联网后重做', 'Done offline too long ago (or the phone\'s clock is off): do it again with signal'],
  'dk.e.NOTHING_TO_SCAN': ['这个码现在没有要做的事项', 'Nothing of this code is to be done now'],
  'dk.flag.away': ['不在店里', 'Away from the store'],
  'dk.flag.no_pos': ['没有位置', 'No position'],
  'dk.flag.fast': ['太快', 'Too fast'],
  'dk.flag.same_photo': ['同一张照片', 'Same photo'],
  'dk.flag.not_live': ['不是现拍', 'Not taken now'],
  'dk.flag.same_number': ['数字一样', 'Same number'],
  'dk.flag.offline': ['离线补交', 'Sent later (offline)'],
  'dk.watched': ['经理会查看', 'The manager will look at it'],
})

// retryPhoto: a picture that could not be read for now (no signal, the
// server's own trouble, too many at once) is read again next time; one
// purged or not allowed is not (review 5b80f72 F09b-14).
export function retryPhoto(e: unknown): boolean {
  const status = (e as { status?: number })?.status
  return typeof status !== 'number' || tryAgainStatus(status)
}

// errText words an error of these pages.
export function ckError(e: unknown): string {
  const err = e as { code?: string; message?: string; details?: Record<string, unknown> }
  const k = 'dk.e.' + (err.code ?? '')
  if (t(k) === k) return err.message ?? String(e)
  if (err.code === 'NEED_PHOTOS') return t(k, { n: Number(err.details?.need ?? 1) - Number(err.details?.have ?? 0) })
  if (err.code === 'CHECKLIST_ALL_DAY') return t(k, { store: String(err.details?.store ?? '') })
  return t(k)
}
