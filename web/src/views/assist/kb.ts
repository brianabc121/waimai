// The message assistant's knowledge (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7,
// docs/MESSAGE_ASSISTANT_COST_DESIGN.md §8–9): what it learnt from the staff,
// what it did not and why, the staff's corrections and tone, the weekly
// report, and the compressions. Nothing here has to be done by anyone.
import { get, post, put } from '../../api'
import { extend, t } from '../../i18n'

export type KBStatus = 'active' | 'watch' | 'review' | 'paused' | 'archived'
export interface KBItem {
  id: number; kind: 'faq' | 'rule'; question: string; answer: string; variants: string[]
  origin: 'manual' | 'learned' | 'corrected'; status: KBStatus; paused_reason: string; paused_at: string | null
  brand_id: number; source_case: number; customer_id: number; taught_by: string
  checks: { checks?: string[]; trials?: number; from?: string } | null; watch_until: string | null
  used_count: number; used_week: number; last_used_at: string | null; can_undo: boolean; sort: number; created_at: string; updated_at: string
}
export interface KBEvent {
  id: number; kind: string; item_id: number; item_kind: 'faq' | 'rule'; reason: string; question: string; answer: string
  case_id: number; customer_id: number; staff: string; actor: string; detail: Record<string, unknown> | null; at: string
  status: string; can_undo: boolean
}
export interface KBLimits {
  preset: string; max_faqs: number; max_tokens: number; max_answer_chars: number; max_rules: number; brief_tokens: number
  max_styles: number; daily_learn: number; compress_at: number; compress_to: number; compress_manual: boolean
  memory_items: number; max_people: number // what it remembers of one customer, and of how many customers (§8.4)
}
export interface KBUsage {
  faqs: number; manual: number; learned: number; rules: number; tokens: number; styles: number; pct: number
  limits: KBLimits; full: boolean; full_since: string | null
  // the customers the store remembers, and how many it forgot this week because it was full
  people: number; people_dropped: number
}
export interface KBGroup {
  n: number; kind: string; ids: number[]; questions: string[]; answers: string[]; question: string; variants: string[]; answer: string
  merged: boolean; ok: boolean; why?: string; undone?: boolean
}
export interface KBRun {
  id: number; branch_id: number; branch: string; trigger: 'auto' | 'admin'; status: 'running' | 'done' | 'failed' | 'undone'
  before: { faqs?: number; rules?: number; tokens?: number; pct?: number }; after: { faqs?: number; rules?: number; tokens?: number; pct?: number }
  groups: KBGroup[]; cleaned: number; archived: number; replay: { asked?: number; same?: number }; still_full: boolean; error: string
  started_at: string; done_at: string | null; undone_at: string | null; can_undo: boolean
}
export interface KBStyle { id: number; text: string; staff: string; at: string }
export interface Knowledge {
  items: KBItem[]; events: KBEvent[]; styles: KBStyle[]; usage: KBUsage; runs: KBRun[]
  week: { learned: number; updated: number; paused: number; blocked: number; reasons: Record<string, number> }
  learn_on: boolean; review: boolean
  // the head office's questions, read as well, not the store's to change (docs/CHAIN_DESIGN.md §24.21)
  hq?: { id: number; question: string; answer: string }[]
}
export interface AssistGap { question: string; count: number; examples: string[] }
export interface AssistWeek {
  week: string; cases: number; direct: number; prev_cases: number; prev_direct: number
  learned: number; updated: number; paused: number; blocked: number; paused_why: Record<string, number>; blocked_why: Record<string, number>
  gaps: AssistGap[]; gaps_lost?: boolean; offered: number; ordered: number; live: boolean; made_at: string | null
}

const sb = (bid: number) => `/merchant/branches/${bid}/assistant`
export const storeKnowledge = (bid: number) => get<Knowledge>(`${sb(bid)}/knowledge`)
export const actOnKB = (bid: number, id: number, d: string, question = '', answer = '') =>
  post<{ item: KBItem | null }>(`${sb(bid)}/knowledge/${id}`, { do: d, question, answer })
export const storeWeekly = (bid: number) => get<{ current: AssistWeek; weeks: AssistWeek[] }>(`${sb(bid)}/weekly`)
export const undoStoreRun = (bid: number, id: number, group = 0) => post<KBRun>(`${sb(bid)}/kb-runs/${id}/undo`, { group })

// the platform's "知识库上限" tab
export interface AdminKBStore {
  branch_id: number; branch: string; merchant: string; usage: KBUsage; own: boolean; last_run: string | null
  state: 'ok' | 'near' | 'full'; learned_today: number; daily_stopped: boolean
}
export const adminKBLimits = () => get<{ defaults: KBLimits; presets: Record<string, [number, number]>; stores: AdminKBStore[] }>('/admin/assistant/kb-limits')
export const saveKBDefaults = (l: KBLimits) => put<KBLimits>('/admin/assistant/kb-limits', l)
export const saveKBStore = (bid: number, l: KBLimits & { reset?: boolean }) => put<KBLimits>(`/admin/assistant/kb-limits/${bid}`, l)
export const compressNow = (bid: number) => post<KBRun>(`/admin/assistant/kb-compress/${bid}`, {})
export const adminKBRuns = (bid = 0) => get<{ runs: KBRun[] }>(`/admin/assistant/kb-runs${bid ? '?branch=' + bid : ''}`)
export const undoAdminRun = (id: number, group = 0) => post<KBRun>(`/admin/assistant/kb-runs/${id}/undo`, { group })

export const reasonText = (r: string) => (r ? t('kb.why.' + r) : '')

extend({
  'kb.tab.settings': ['设置', 'Settings'], 'kb.tab.knowledge': ['知识库', 'Knowledge'], 'kb.tab.weekly': ['周报', 'Weekly report'], 'kb.tab.try': ['试一试', 'Try it'],
  'kb.review': ['学到的东西先给我看再用', 'Show me what it learns before it is used'],
  'kb.review_hint': ['默认关：店员照常回消息，助手自己学，过了自动检查和试答就用。打开后学到的先等你点“采用”。', 'Off by default: the staff answer as usual and the assistant learns by itself once its checks and trials pass. On: what it learns waits for you to adopt it.'],
  'kb.sub': ['店员照常回消息就是在教助手：答了助手答不上的问题、插话纠正了助手，助手都会自己学会。这里的一切都可以不管。', 'Answering customers as usual is the teaching: when the staff answer what the assistant could not, or set it right, it learns by itself. Nothing here needs you.'],
  'kb.learn_off': ['平台暂时关了自动学习，这里只显示以前学到的', 'The platform has turned learning off for now; this shows what was learnt before'],
  'kb.usage': ['已用', 'Used'], 'kb.u_faqs': ['问答 {n} / {max} 条', 'Questions {n} / {max}'], 'kb.u_tokens': ['总量 {n} / {max} token', 'Size {n} / {max} tokens'],
  'kb.u_rules': ['店员纠正 {n} / {max} 条', 'Corrections {n} / {max}'],
  'kb.state.ok': ['正常', 'Fine'], 'kb.state.near': ['快满了，今晚自动整理', 'Nearly full: tidied up tonight'], 'kb.state.full': ['已满，暂停学新的', 'Full: learns nothing new for now'],
  'kb.week': ['这 7 天：学会 {l} 条 · 更新 {u} 条 · 停用 {p} 条 · 没学 {b} 条', 'Last 7 days: {l} learnt · {u} updated · {p} paused · {b} not learnt'],
  'kb.f.events': ['动态', 'Timeline'], 'kb.f.faqs': ['问答', 'Questions'], 'kb.f.rules': ['店员纠正', 'Corrections'], 'kb.f.styles': ['说话风格', 'Tone'],
  'kb.f.off': ['已停用和归档', 'Paused and archived'], 'kb.f.runs': ['整理记录', 'Tidy-ups'],
  'kb.add': ['自己写一条问答', 'Write a question yourself'],
  'kb.o.manual': ['手写', 'Written'], 'kb.o.learned': ['学到的', 'Learnt'], 'kb.o.corrected': ['店员纠正过', 'Set right'],
  'kb.st.active': ['在用', 'In use'], 'kb.st.watch': ['观察中', 'Watched'], 'kb.st.review': ['待确认', 'Waiting'], 'kb.st.paused': ['已停用', 'Paused'], 'kb.st.archived': ['已归档', 'Archived'],
  'kb.used': ['用过 {n} 次 · 这周 {w} 次', 'Used {n} times · {w} this week'], 'kb.variants': ['其他问法：{v}', 'Also asked as: {v}'],
  'kb.see_chat': ['看会话', 'See the chat'],
  'kb.do.edit': ['改', 'Edit'], 'kb.do.pause': ['停用', 'Pause'], 'kb.do.resume': ['恢复', 'Resume'], 'kb.do.undo': ['撤回', 'Undo'], 'kb.do.delete': ['删除', 'Delete'],
  'kb.do.adopt': ['采用', 'Adopt'], 'kb.do.reject': ['不要', 'Reject'],
  'kb.del_confirm': ['删除这一条？助手以后就不知道了。', 'Delete it? The assistant will not know it any more.'],
  'kb.undo_new': ['撤回这条新学到的？这个问题会照旧交给店员。', 'Undo what was just learnt? The question goes to the staff again.'],
  'kb.edit_note': ['你改过的就是“手写”的，以后学习不会再改它。', 'What you edit counts as written by you: learning never changes it.'],
  'kb.empty.events': ['还没有动态。店员回复了助手答不上的问题以后，这里会出现学到的。', 'Nothing yet. When the staff answer what the assistant could not, what it learns shows here.'],
  'kb.empty.faqs': ['还没有问答', 'No questions yet'], 'kb.empty.rules': ['还没有店员纠正', 'No corrections yet'],
  'kb.empty.styles': ['还没有样例。店员发出的回复会自动收几条（只学语气，不学事实）。', 'No samples yet. A few of the staff\'s messages are kept by themselves (tone only, never facts).'],
  'kb.empty.off': ['没有停用或归档的', 'Nothing paused or archived'], 'kb.empty.runs': ['还没整理过。用到 80% 时当晚自动整理到 60%。', 'Never tidied up. At 80% it is tidied up to 60% that night.'],
  'kb.styles_hint': ['只学称呼、长短、语气，不学里面的事实', 'Only the way of writing is taken from these, never the facts'],
  'kb.ev.learned': ['学会了', 'Learnt'], 'kb.ev.updated': ['更新了', 'Updated'], 'kb.ev.blocked': ['没学', 'Not learnt'], 'kb.ev.paused': ['停用了', 'Paused'],
  'kb.ev.resumed': ['恢复了', 'Resumed'], 'kb.ev.archived': ['归档了', 'Archived'], 'kb.ev.bad': ['有一次不好', 'A bad sign'], 'kb.ev.edited': ['改了', 'Edited'],
  'kb.ev.deleted': ['删除了', 'Deleted'], 'kb.ev.undone': ['撤回了', 'Undone'], 'kb.ev.adopted': ['采用了', 'Adopted'], 'kb.ev.rejected': ['不要了', 'Rejected'],
  'kb.ev.restored': ['整理已撤回', 'Tidy-up undone'], 'kb.ev.added': ['新写了', 'Written'], 'kb.ev.merged': ['整理时合并了', 'Merged in a tidy-up'],
  'kb.k.faq': ['问答', 'Question'], 'kb.k.rule': ['店员纠正', 'Correction'], 'kb.by': ['{who} 操作', 'by {who}'],
  'kb.why.not_staff': ['不是店员说的', 'Not the staff\'s own words'], 'kb.why.one_off': ['只对这一单或这位顾客', 'Only for this order or customer'],
  'kb.why.money': ['有金额或承诺', 'Names money or a promise'], 'kb.why.personal': ['有个人信息', 'Has personal details'],
  'kb.why.sensitive': ['一律交给店员的话题', 'A topic that always goes to the staff'], 'kb.why.too_long': ['答案太长', 'Answer too long'],
  'kb.why.live_conflict': ['和后台资料对不上', 'Does not match the back office'], 'kb.why.manual_conflict': ['和你写的问答不一样', 'Differs from your own answer'],
  'kb.why.paused_conflict': ['和你停用的问答相近', 'Close to an answer you turned off'],
  'kb.why.trial_failed': ['试答没通过', 'Failed its trial'], 'kb.why.trial_wrong': ['试答和店员说的不一样', 'Its trial said otherwise than the staff'],
  'kb.why.daily_max': ['今天学够了', 'Learnt enough for today'], 'kb.why.kb_full': ['知识库满了', 'The knowledge is full'], 'kb.why.empty': ['没有内容', 'Empty'],
  'kb.why.known': ['已经知道了', 'Already known'], 'kb.why.item_off': ['提到的商品下架了', 'A product it names is off sale'],
  'kb.why.promo_ended': ['提到的活动结束了', 'An offer it names ended'], 'kb.why.bad': ['两次不好', 'Two bad signs'], 'kb.why.flip': ['说法一周内来回变', 'Changed back and forth within a week'],
  'kb.why.unused': ['90 天没用过', 'Not used for 90 days'], 'kb.why.replaced': ['满了，给新学的让位', 'Made room for a newer one'], 'kb.why.owner': ['你停用的', 'Paused by you'],
  'kb.why.compress': ['整理时归档', 'Archived in a tidy-up'], 'kb.why.customer_wrong': ['顾客说不对', 'The customer said it was wrong'],
  'kb.why.customer_staff': ['顾客要找店员', 'The customer asked for a person'], 'kb.why.rated_bad': ['店员评了不准', 'Rated wrong by the staff'],
  'kb.why.staff_said_otherwise': ['店员说的不一样', 'The staff said otherwise'], 'kb.why.new_fact': ['合并后多出了原来没有的内容', 'The merge added something new'],
  'kb.why.replay': ['回放时答得不一样', 'Answered differently on replay'], 'kb.why.changed': ['整理时有人改过', 'Changed meanwhile'], 'kb.why.unavailable': ['模型暂时没答', 'The model did not answer'],
  'kb.checks': ['通过的检查：{c}', 'Checks passed: {c}'], 'kb.c.staff_only': ['店员说的', 'staff\'s words'], 'kb.c.general': ['对所有顾客', 'for everyone'],
  'kb.c.no_money': ['无金额承诺', 'no money'], 'kb.c.no_personal': ['无个人信息', 'nothing personal'], 'kb.c.no_sensitive': ['非敏感话题', 'not sensitive'],
  'kb.c.matches_store': ['和后台一致', 'matches the store'], 'kb.c.trial': ['试答 {n} 次', '{n} trials'],
  'kb.run.auto': ['夜里自动', 'At night'], 'kb.run.admin': ['平台手动', 'By the platform'],
  'kb.run.line': ['问答 {a} → {b} 条 · 总量 {c} → {d} token', 'Questions {a} → {b} · size {c} → {d} tokens'],
  'kb.run.more': ['合并 {m} 组 · 清理 {c} 条 · 归档 {a} 条 · 回放 {s}/{q} 一样', '{m} groups merged · {c} cleaned · {a} archived · replay {s}/{q} the same'],
  'kb.run.status.running': ['整理中', 'Running'], 'kb.run.status.done': ['完成', 'Done'], 'kb.run.status.failed': ['失败', 'Failed'], 'kb.run.status.undone': ['已撤回', 'Undone'],
  'kb.run.still_full': ['整理完还是满的，暂停学新的', 'Still full afterwards: learns nothing new'],
  'kb.run.undo': ['整次撤回', 'Undo it all'], 'kb.run.undo_group': ['撤回这组', 'Undo this group'], 'kb.run.before': ['原来', 'Before'], 'kb.run.after': ['合并成', 'Became'],
  'kb.run.withdrawn': ['没合并：{why}', 'Not merged: {why}'], 'kb.run.undo_confirm': ['把这次整理合并、归档的全部恢复原样？', 'Put back everything this tidy-up merged and archived?'],
  // the weekly report
  'kb.w.sub': ['每周一早上生成，只是给你看看，不用做任何事', 'Made every Monday morning, just for you to read: nothing to do'],
  'kb.w.now': ['本周到现在', 'This week so far'], 'kb.w.of': ['{d} 那一周', 'Week of {d}'],
  'kb.w.cases': ['接待', 'Requests'], 'kb.w.direct': ['助手直接答完', 'Answered by the assistant'], 'kb.w.vs': ['上周 {n}', 'last week {n}'],
  'kb.w.learn': ['学会 {l} · 更新 {u} · 停用 {p} · 没学 {b}', '{l} learnt · {u} updated · {p} paused · {b} not learnt'],
  'kb.w.gaps': ['顾客常问、还没有店员答过的', 'Asked often, not answered by the staff yet'],
  'kb.w.gaps_hint': ['店员回复一次，助手就会学会', 'Once the staff answer, the assistant learns it'], 'kb.w.gap_n': ['{n} 次', '{n} times'],
  'kb.w.no_gaps': ['没有', 'None'], 'kb.w.gaps_lost': ['这一周的问题现在读不出来，不是没有人问。请联系平台。', 'This week\'s questions cannot be read right now. That does not mean nobody asked. Please contact the platform.'], 'kb.w.offers': ['助手提过活动 {n} 次，之后 24 小时内下单 {o} 次（只是参考）', 'The assistant brought up an offer {n} times; {o} ordered within a day (a hint only)'],
  'kb.w.trend': ['最近 {n} 周', 'Last {n} weeks'],
  'kb.w.empty': ['还没有周报。第一份在下周一早上。', 'No report yet. The first comes next Monday morning.'],
  // the platform's limits tab
  'kb.a.tab': ['知识库上限', 'Knowledge limits'],
  'kb.a.learn_on': ['自动学习', 'Learning'], 'kb.a.learn_on_hint': ['店员回复助手答不上的问题后，助手自己学会（默认开）。关了只用已经学到的。', 'The assistant learns from the staff\'s answers by itself (on by default). Off: it only uses what it learnt before.'],
  'kb.a.sub': ['每家店的知识库按这里的上限保持小而准：用到 80% 当晚自动整理到 60%，整理完还满就暂停学新的（店主不会收到通知）。', 'Each store\'s knowledge keeps to these limits: at 80% it is tidied up to 60% that night; still full afterwards, it learns nothing new (the owner is not told).'],
  'kb.a.defaults': ['平台默认', 'Platform defaults'], 'kb.a.stores': ['各店用量', 'Stores'], 'kb.a.preset': ['预设', 'Preset'],
  'kb.a.p.small': ['小店（100 条 / 1 万 token）', 'Small (100 / 10k tokens)'], 'kb.a.p.normal': ['普通（200 / 2 万）', 'Normal (200 / 20k)'],
  'kb.a.p.large': ['大店和连锁（500 / 5 万）', 'Large and chains (500 / 50k)'], 'kb.a.p.custom': ['自定义', 'Custom'],
  'kb.a.max_faqs': ['问答条数', 'Questions'], 'kb.a.max_tokens': ['总量（token）', 'Size (tokens)'], 'kb.a.max_answer_chars': ['每条答案（字）', 'Answer length (characters)'],
  'kb.a.max_rules': ['店员纠正', 'Corrections'], 'kb.a.brief_tokens': ['店铺要点（token）', 'Store brief (tokens)'], 'kb.a.max_styles': ['说话风格样例', 'Tone samples'],
  'kb.a.daily_learn': ['每天最多自动学', 'Learnt a day at most'], 'kb.a.compress_at': ['开始整理（%）', 'Tidy up at (%)'], 'kb.a.compress_to': ['整理到（%）', 'Tidy up to (%)'],
  'kb.a.compress_manual': ['允许整理店主手写的问答', 'May tidy up the owner\'s own answers'],
  'kb.a.store': ['门店', 'Store'], 'kb.a.used': ['用量', 'Use'], 'kb.a.state': ['状态', 'State'], 'kb.a.last_run': ['上次整理', 'Last tidy-up'],
  'kb.a.own': ['单独设置', 'Own limits'], 'kb.a.follow': ['跟平台默认', 'Platform defaults'], 'kb.a.set': ['设置', 'Set'],
  'kb.a.compress': ['现在整理', 'Tidy up now'], 'kb.a.runs': ['整理记录', 'Tidy-ups'], 'kb.a.reset': ['恢复成平台默认', 'Back to the defaults'],
  'kb.a.today': ['今天学了 {n} 条', '{n} learnt today'], 'kb.a.daily_stopped': ['今天学够了', 'Learnt enough today'],
  'kb.a.started': ['已开始整理，几分钟后看整理记录', 'Started: see the tidy-ups in a few minutes'], 'kb.a.none': ['还没有店用到知识库', 'No store has knowledge yet'],
  'kb.a.busy': ['这家店正在整理', 'This store is being tidied up'],
})
