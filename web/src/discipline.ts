// The store's rules, warnings, fines and rewards (docs/STAFF_REQUEST_DESIGN.md §8):
// what the back office's "奖惩" tab, "设置 → 店规" and the workbench's
// "我的 → 奖惩、店规" share — the shapes the server sends, the words for
// levels and states, the rule templates. Texts [zh, en]; prefix jg.
import { extend, has, t, tIn, type Locale } from './i18n'

export type ActKind = 'warning' | 'fine' | 'reward'
export type ActLevel = 'note' | 'written' | 'final' | 'praise' | 'fine' | 'bonus'
export type ActState = 'draft' | 'explaining' | 'review' | 'confirm' | 'effective' | 'expired' | 'revoked'
// how a fine's or bonus's money moves (§8.3, §8.4)
export type ActHow = '' | 'cash' | 'payroll' | 'record'
export const fineWays = ['cash', 'payroll', 'record'] as const
export const bonusWays = ['cash', 'payroll'] as const
export const warnLevels = ['note', 'written', 'final'] as const
export const ruleCats = ['attendance', 'grooming', 'service', 'hygiene', 'cash', 'safety', 'other'] as const
export type RuleCat = typeof ruleCats[number]

export interface StoreRule {
  id: number; no: number; cat: RuleCat; body: string; suggest: string; body_tr?: string; suggest_tr?: string
  level: '' | 'note' | 'written' | 'final'; branches: number[]; version: number; changed_at: string; active: boolean; here: boolean
  read_at?: string | null; read_old?: boolean; read: number; staff: number
}
export interface StoreRuleInput { cat: RuleCat; body: string; suggest: string; level: StoreRule['level']; branches: number[]; active?: boolean }
export interface MyStoreRules { rules: StoreRule[]; unread: number }
export interface DisciplineSettings {
  note_months: number; written_months: number; final_months: number; explain_days: number | null; explain_default: number
  // late this many times in a month suggests a warning (0: never); the honour board
  late_hint: number; honor_board: boolean
  updated_by: string; updated_at: string | null
}
export interface ActionMark { day: string; start: number; late: number; early: number; absent: boolean }
export interface ActionRule { id: number; no: number; cat: RuleCat; body: string; version: number; read_at: string | null; read_old?: boolean }
export interface StaffAction {
  id: number; no: string; kind: ActKind; level: ActLevel; from_level?: string; status: string; state: ActState
  user_id: number; user_name: string; user_role: string; hired_on: string | null; rule: ActionRule | null
  facts: string; marks: ActionMark[]; expect: string; months: number | null; expires_on: string | null
  sent_at: string | null; effective_at: string | null; explain_until: string | null; explain: string; explained_at: string | null
  review: '' | 'keep' | 'lessen' | 'drop'; review_note: string; reviewed_by: string; reviewed_at: string | null
  ack_at: string | null; refused_at: string | null; witness: string; seen_at: string | null
  issued_by_id: number; issued_by: string; issued_role: string; revoked_by: string; revoked_at: string | null; revoke_note: string
  files: number[]; created_at: string; store: string; country: string; mine: boolean
  amount: number; currency: string; how: ActHow; from_amount: number | null; confirmed_by: string; confirmed_at: string | null; moved: number
  give_back?: number
  // the suggestion it was written from; shown on the honour board (the person's choice)
  hint?: string; public: boolean; can_public?: boolean
  can_edit: boolean; can_review: boolean; can_revoke: boolean; can_refuse: boolean; can_file: boolean; can_ack: boolean; can_explain: boolean
  can_confirm?: boolean; can_collect?: boolean; can_pay?: boolean
}
export interface ActionInput {
  kind: ActKind; level: ActLevel; user_id: number; rule_id: number | null; facts: string; marks: ActionMark[]; expect: string
  months: number | null; amount: number; how: ActHow; hint?: string; send?: boolean
}
export interface ActionBrief { id: number; no: string; level: string; day: string; expires_on: string | null }
export interface ActionHint {
  hired_on: string | null; active: number; rule: ActionRule | null; same: ActionBrief[]; level: string; marks: ActionMark[]
  months: Record<string, number>
}
export interface ActionPerson { id: number; name: string; role: string }
// what the platform set for fines in a country (§8.3)
export interface DisciplineCountry { country: string; fine_money: boolean; law_note: string; stores: number; updated_at: string | null }
export interface ActionBox {
  items: StaffAction[]; review: number; people: ActionPerson[]; settings: DisciplineSettings; today: string; owner: boolean
  currency: string; decides_money: boolean; law: DisciplineCountry | null
}
export interface HonorItem { id: number; name: string; level: ActLevel; reason: string; day: string }
export interface HonorBoard { month: string; items: HonorItem[] }
export interface MyActions { items: StaffAction[]; to_ack: number; unread: number; law: DisciplineCountry | null; honor: HonorBoard | null }
// what the back office is told might be worth a letter (§8.2, §8.4)
export type HintKind = 'late' | 'review' | 'checklist' | 'attendance'
export interface HintReview { id: number; day: string; comment: string; name: string }
export interface DisciplineHint {
  key: string; kind: HintKind; user_id: number; name: string; role: string; month: string; count: number
  days?: string[]; rule_id: number | null; reviews?: HintReview[]
}
export interface ActionText { facts: string; expect: string; rule: string; explain: string }

export const levelIcon: Record<ActLevel, string> = { note: '⚠️', written: '⚠️', final: '⛔', praise: '🏅', fine: '💸', bonus: '🎁' }
export const levelText = (l: string, lang?: Locale) => lang ? tIn(lang, 'jg.level.' + l) : t('jg.level.' + l)
export const ruleText = (r: { body: string; body_tr?: string }) => r.body_tr || r.body
export const ruleName = (r: { no: number; cat: string }) => t('jg.rule_no', { n: r.no }) + ' · ' + t('jg.cat.' + r.cat)
export const stateText = (x: StaffAction) => {
  if (x.kind === 'reward' && x.state === 'effective') return x.seen_at ? t('jg.st.seen') : t('jg.st.sent')
  if (x.kind === 'fine' && x.state === 'effective') return t('jg.st.in_effect')
  if (x.kind === 'warning' && x.state === 'effective') return x.ack_at ? t('jg.st.acked') : x.refused_at ? t('jg.st.refused') : t('jg.st.to_ack')
  return t('jg.st.' + x.state)
}
export const stateClass = (x: StaffAction) => ({
  draft: 'plain', explaining: 'warn', review: 'brand', confirm: 'brand', effective: x.ack_at || x.seen_at || x.kind === 'fine' ? 'ok' : 'warn',
  expired: 'plain', revoked: 'plain',
}[x.state])
const clock = (min: number) => `${String(Math.floor(min / 60) % 24).padStart(2, '0')}:${String(min % 60).padStart(2, '0')}`
export const markStart = (m: ActionMark) => clock(m.start)
export const markOn = (m: ActionMark) => m.absent ? '—' : m.late ? clock(m.start + m.late) : ''
export const markText = (m: ActionMark, lang?: Locale) => {
  const tr = (k: string, v: Record<string, number> = {}) => lang ? tIn(lang, k, v) : t(k, v)
  return [m.late ? tr('jg.m.late', { n: m.late }) : '', m.early ? tr('jg.m.early', { n: m.early }) : '', m.absent ? tr('jg.m.absent') : '']
    .filter(Boolean).join(' · ')
}
export const reviewText = (x: StaffAction) => t(x.kind === 'fine' && x.review === 'lessen' ? 'jg.rv.lessen_fine' : 'jg.rv.' + x.review)
// a fine's or bonus's money in words: how it moves
export const howText = (level: string, how: string) => how ? t(`jg.how.${level}.${how}`) : ''
// what the local law says about fines: the platform's words, or the system's
// for the country (§8.3)
export const lawText = (law: DisciplineCountry | null | undefined, country: string) =>
  law?.law_note || t('jg.law.' + (['PH', 'CN'].includes(country.toUpperCase()) ? country.toUpperCase() : 'other'))
export function jgError(e: unknown): string {
  const err = e as { code?: string; message?: string }
  const k = 'jg.e.' + (err.code ?? '')
  return has(k) ? t(k) : has('rq.e.' + (err.code ?? '')) ? t('rq.e.' + err.code) : err.message ?? String(e)
}

// rule templates by kind of store (§8.1): the words are system texts in every
// language; copied, they are the store's own
export type TplSet = 'food' | 'retail' | 'general'
const common: [RuleCat, StoreRule['level'], number][] = [['attendance', 'note', 1], ['attendance', 'written', 2], ['grooming', 'note', 3],
  ['service', 'note', 4], ['cash', 'written', 5], ['hygiene', 'note', 6], ['safety', 'written', 7]]
export const ruleTemplates: Record<TplSet, [RuleCat, StoreRule['level'], number][]> = {
  food: [...common, ['hygiene', 'written', 8]],
  retail: [...common, ['cash', 'final', 9]],
  general: common,
}
export const templateRules = (set: TplSet): StoreRuleInput[] => ruleTemplates[set].map(([cat, level, n]) =>
  ({ cat, level, body: t(`jg.tpl.${n}.body`), suggest: t(`jg.tpl.${n}.suggest`), branches: [] }))

extend({
  'jg.tab': ['奖惩', 'Discipline'],
  'jg.kind.warning': ['警告信', 'Warnings'],
  'jg.kind.reward': ['表扬', 'Praise'],
  'jg.kind.fine': ['罚款单', 'Fines'],
  'jg.level.fine': ['罚款', 'Fine'],
  'jg.level.bonus': ['奖金', 'Bonus'],
  'jg.st.confirm': ['等店主确认', 'Owner to confirm'],
  'jg.st.in_effect': ['已生效', 'In effect'],
  'jg.how.fine.cash': ['交现金', 'Handed in, cash'],
  'jg.how.fine.payroll': ['从工资扣', 'Off the pay'],
  'jg.how.fine.record': ['只记录', 'Recorded only'],
  'jg.how.bonus.cash': ['现金发', 'Paid in cash'],
  'jg.how.bonus.payroll': ['随工资发', 'With the pay'],
  'jg.d.amount': ['金额', 'Amount'],
  'jg.d.was': ['原为 {n}', 'was {n}'],
  'jg.d.moved_fine': ['已交 {n}', '{n} handed in'],
  'jg.d.moved_bonus': ['已付 {n}', '{n} paid'],
  'jg.d.confirmed': ['{name} 确认', 'Confirmed by {name}'],
  'jg.law.title': ['当地规定', 'Local law'],
  'jg.law.PH': ['劳动法第 113 条：除法律允许的项目外不能从工资里扣钱，罚款一般不能直接扣工资。员工弄坏、弄丢东西要赔的，要先让员工说明、按实际损失，每周扣的不超过当周工资的 20%。系统只做记录，请按当地规定处理。', 'Labor Code Art. 113: no deductions from wages beyond those the law allows, so fines are usually not taken off the pay. Damage or loss is charged only after the worker is heard, at the actual loss, at most 20% of a week\'s wages a week. The app only keeps the record: follow the local law.'],
  'jg.law.CN': ['《工资支付暂行规定》第 16 条：员工原因造成损失可以从工资扣赔偿，每月不超过当月工资 20%，扣完不低于当地最低工资。', 'Wage Payment Rules Art. 16: a loss caused by the worker may be taken off the pay, at most 20% of the month\'s wages, leaving no less than the local minimum wage.'],
  'jg.law.other': ['很多国家不允许用罚款扣工资，请先确认当地规定。', 'Many countries do not allow fines off the pay: check the local law first.'],
  'jg.level.note': ['提醒', 'Reminder'],
  'jg.level.written': ['书面警告', 'Written warning'],
  'jg.level.final': ['最后警告', 'Final warning'],
  'jg.level.praise': ['表扬', 'Praise'],
  'jg.lv.months': ['{n} 个月有效', 'Counts {n} months'],
  'jg.lv.at_once': ['发出就生效', 'counts once sent'],
  'jg.lv.explain_first': ['先给说明期', 'time to explain first'],
  'jg.st.draft': ['草稿', 'Draft'],
  'jg.st.explaining': ['说明期', 'Time to explain'],
  'jg.st.review': ['待复核', 'To review'],
  'jg.st.expired': ['已过期', 'Expired'],
  'jg.st.revoked': ['已撤销', 'Revoked'],
  'jg.st.to_ack': ['待签收', 'Not signed'],
  'jg.st.acked': ['已签收', 'Signed'],
  'jg.st.refused': ['拒签', 'Refused to sign'],
  'jg.st.sent': ['已发出', 'Sent'],
  'jg.st.seen': ['看过了', 'Seen'],
  'jg.cat.attendance': ['考勤', 'Attendance'],
  'jg.cat.grooming': ['仪容', 'Grooming'],
  'jg.cat.service': ['服务', 'Service'],
  'jg.cat.hygiene': ['卫生', 'Hygiene'],
  'jg.cat.cash': ['现金', 'Cash'],
  'jg.cat.safety': ['安全', 'Safety'],
  'jg.cat.other': ['其他', 'Other'],
  'jg.rule_no': ['第 {n} 条', 'Rule {n}'],
  'jg.m.day': ['日期', 'Day'],
  'jg.m.shift': ['排班', 'Shift'],
  'jg.m.on': ['上班打卡', 'Clocked in'],
  'jg.m.what': ['考勤', 'Mark'],
  'jg.m.late': ['迟到 {n} 分', '{n} min late'],
  'jg.m.early': ['早退 {n} 分', 'left {n} min early'],
  'jg.m.absent': ['缺勤', 'absent'],
  // the person's own
  'jg.w.title': ['奖惩和店规', 'Discipline and rules'],
  'jg.w.actions': ['奖惩', 'Warnings and praise'],
  'jg.w.to_ack': ['{n} 张待签收', '{n} to sign'],
  'jg.w.none': ['没有', 'None'],
  'jg.w.rules': ['店规', 'Store rules'],
  'jg.w.unread': ['{n} 条要读', '{n} to read'],
  'jg.w.all_read': ['都读过了', 'All read'],
  'jg.w.from': ['{name} · {when} 发给你', '{name} · sent {when}'],
  'jg.w.ack': ['我已收到（签收）', 'I received it (sign)'],
  'jg.w.ack_note': ['签收只表示你收到了，不表示同意', 'Signing only says you received it, not that you agree'],
  'jg.w.explain': ['我的说明', 'My side'],
  'jg.w.explain_ph': ['选填，店主和经理都看得到', 'Optional: the owner and managers will read it'],
  'jg.w.explain_send': ['提交说明', 'Send my side'],
  'jg.w.explain_left': ['到 {when} 前可以写说明，写了以后店里会复核', 'You may explain until {when}; the store reviews it after'],
  'jg.w.seen': ['知道了', 'Got it'],
  'jg.w.read_all': ['全部已读', 'Mark all read'],
  'jg.w.changed': ['改过，要重读', 'Changed: read again'],
  'jg.w.rules_hint': ['店规改了要重新点“已读”；警告信会写明你读过哪一条', 'When a rule changes, mark it read again; a warning shows which rules you read'],
  'jg.w.empty': ['还没有收到过', 'Nothing yet'],
  'jg.w.read': ['已读', 'Read'],
  'jg.w.no_rules': ['店里还没写店规', 'The store has no rules written yet'],
  'jg.w.you': ['你', 'You'],
  // a warning or praise
  'jg.d.sent': ['{name} {when} 发出', 'Sent by {name}, {when}'],
  'jg.d.acked': ['{when} 签收', 'Signed {when}'],
  'jg.d.refused': ['{when} 当面交给，员工拒签 · 见证人 {name}', 'Given in person {when}, refused to sign · witness {name}'],
  'jg.d.seen': ['{when} 看过了', 'Seen {when}'],
  'jg.d.explain': ['员工的说明', 'Their side'],
  'jg.d.no_explain': ['还没写说明', 'No explanation yet'],
  'jg.d.until': ['说明期到 {when}', 'Time to explain until {when}'],
  'jg.d.reviewed': ['{name} 复核：{result}', 'Reviewed by {name}: {result}'],
  'jg.d.revoked': ['{name} 撤销：{note}', 'Revoked by {name}: {note}'],
  'jg.d.expires': ['有效期到 {day}', 'Counts until {day}'],
  'jg.d.from_level': ['原为{level}', 'was a {level}'],
  'jg.d.read': ['{name} {day} 读过这一条', '{name} read this rule on {day}'],
  'jg.d.read_old': ['{name} 读过旧版本，改了以后还没读', '{name} read an earlier wording, not this one'],
  'jg.d.read_none': ['{name} 还没读过这一条', '{name} has not read this rule'],
  'jg.d.photos': ['照片', 'Photos'],
  'jg.d.translate': ['翻译', 'Translate'],
  'jg.rv.keep': ['维持', 'Keep'],
  'jg.rv.lessen': ['减轻为书面警告', 'Lessen to a written warning'],
  'jg.rv.lessen_fine': ['减轻（改金额）', 'Lessen (a smaller amount)'],
  'jg.rv.drop': ['撤销', 'Drop'],
  // errors
  'jg.e.SELF': ['不能开给自己', 'Not to yourself'],
  'jg.e.OWNER': ['店主不收警告和表扬', 'The owner gets no warnings or praise'],
  'jg.e.OWNER_ONLY': ['只有店主能做（经理的警告也只有店主能开）', 'Only the owner (a manager is warned by the owner only)'],
  'jg.e.TOO_MANY_RULES': ['店规太多了，最多 200 条', 'Too many rules: at most 200'],
  'jg.e.TOO_MANY_PHOTOS': ['最多 6 张照片', 'At most 6 photos'],
  'jg.e.TRANSLATE_OFF': ['平台还没设置翻译', 'Translation is not set up'],
  'jg.e.FINE_NO_MONEY': ['这个国家的罚款不能带金额，只能记录', 'Fines here carry no money: record only'],
  'jg.e.RULES_CHANGED': ['店规刚改过，请看一遍新的再点已读', 'A rule was just changed: read the new words, then mark it read'],
  // templates (§8.1)
  'jg.tpl.1.body': ['按排班准时到店，超过 5 分钟算迟到；有事提前在工作台请假或换班。', 'Arrive on time for your shift; over 5 minutes is late. Ask for leave or a swap in the app ahead of time.'],
  'jg.tpl.1.suggest': ['一个月迟到 3 次：书面警告；5 次：最后警告', '3 times late in a month: written warning; 5: final warning'],
  'jg.tpl.2.body': ['没请假不来上班算旷工。', 'Not coming to work without leave is an absence without notice.'],
  'jg.tpl.2.suggest': ['第一次：书面警告；再犯：最后警告', 'First time: written warning; again: final warning'],
  'jg.tpl.3.body': ['上班穿工作服，头发扎好，按要求戴帽子和口罩。', 'Wear the uniform, keep hair tied back, wear a cap and mask as required.'],
  'jg.tpl.3.suggest': ['提醒，再犯书面警告', 'Reminder; again: written warning'],
  'jg.tpl.4.body': ['对顾客礼貌，不和顾客争吵；有投诉马上告诉当班经理。', 'Be polite to customers and never argue; tell the manager on duty about any complaint at once.'],
  'jg.tpl.4.suggest': ['被顾客投诉：书面警告', 'A customer complaint: written warning'],
  'jg.tpl.5.body': ['收钱当面点清，钱放进钱箱，不私收顾客的钱。', 'Count money in front of the customer, put it in the till, never keep a customer\'s money.'],
  'jg.tpl.5.suggest': ['现金短款：按短款赔偿；私收：最后警告', 'Cash short: make up the shortfall; keeping money: final warning'],
  'jg.tpl.6.body': ['每天按清单打扫，工作台和地面保持干净。', 'Clean by the daily checklist; keep counters and floors clean.'],
  'jg.tpl.6.suggest': ['提醒', 'Reminder'],
  'jg.tpl.7.body': ['下班前关火、关气、关电，锁好门窗。', 'Before leaving, turn off fire, gas and power, and lock doors and windows.'],
  'jg.tpl.7.suggest': ['没关：书面警告', 'Left on: written warning'],
  'jg.tpl.8.body': ['食材生熟分开，过期的不用，开封的写上日期。', 'Keep raw and cooked apart, never use expired food, date anything opened.'],
  'jg.tpl.8.suggest': ['书面警告', 'Written warning'],
  'jg.tpl.9.body': ['商品不私自拿走或吃掉，员工买东西照常付款。', 'Never take or eat goods; staff pay for what they buy like anyone else.'],
  'jg.tpl.9.suggest': ['最后警告', 'Final warning'],
  // the honour board (§8.4)
  'jg.hb.title': ['{month}光荣榜', 'Honour board · {month}'],
  'jg.hb.empty': ['这个月还没有人上光荣榜', 'Nobody on the board this month yet'],
  'jg.hb.put': ['上光荣榜', 'Show on the honour board'],
  'jg.hb.put_note': ['同事在“我的”里能看到这条表扬，不显示金额', 'Colleagues see this praise under “Me”; the money is never shown'],
})
