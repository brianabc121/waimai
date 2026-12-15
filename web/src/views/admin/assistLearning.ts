// The platform's side of the message assistant's learning (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7.5, §10;
// docs/MESSAGE_ASSISTANT_COST_DESIGN.md §5.3): the "学习" tab, the hard cases, the evaluation of the fixed
// prompt and the learning rules, and a new set of models tried on a few stores first. [zh, en] only.
import { del, get, post } from '../../api'
import { extend, has, t } from '../../i18n'
import type { AssistModels, DebugRun } from './assistModels'
import type { AssistWeek, KBEvent, KBUsage } from '../assist/kb'

export interface LearnKPI {
  learned: number; learned_faq: number; learned_rule: number; blocked: number; blocked_why: Record<string, number>
  paused: number; paused_why: Record<string, number>; cases: number; direct: number; bad: number
  prev_cases: number; prev_direct: number; prev_bad: number; tokens: number; cost_usd: number
}
export type LearnState = 'ok' | 'daily_max' | 'kb_full' | 'review' | 'off' | 'platform_off'
export interface LearnStore {
  branch_id: number; name: string; merchant: string; learned: number; blocked: number; paused: number
  cases: number; direct: number; prev_cases: number; prev_direct: number; bad: number; state: LearnState
}
export interface PlatformEvent extends KBEvent { branch_id: number; store: string; merchant: string }
export interface EvalSummary {
  run_id: number; at: string; status: string; weekly: boolean; prompt_version: number; learn_version: number
  branch_id: number | null; branch_name: string; items: number; reply: number; learn: number; hard: number
  money: number; promise: number; src_bad: number; handoff_need: number; handoff_done: number; kept: number
  learn_bad: number; learn_bad_why: Record<string, number>; learn_need: number; learn_done: number
  errors: number; judge_avg: number | null; cost_usd: number; worse: string[]; prev?: EvalSummary | null
}
export interface EvalState {
  prompt_version: number; learn_version: number; last: EvalSummary | null; current: boolean; running: number | null
  alert: boolean; late?: boolean; weekly: boolean; cases: number; learns: number; hard: number
}
export interface Learning {
  days: number; kpi: LearnKPI; stores: LearnStore[]; stores_total: number; recent: PlatformEvent[]
  switches: { learn: boolean; memory: boolean; promote: boolean; daily_learn: number; eval_weekly: boolean }
  eval: EvalState; hard_new: number; hard_all: number
}
export interface LearnStoreView {
  branch_id: number; name: string; merchant: string; state: LearnState; week: AssistWeek | null; usage: KBUsage | null; events: PlatformEvent[]
}
export interface HardLine { from: 'customer' | 'assistant' | 'staff'; text: string }
export interface HardCase {
  id: number; purpose: 'reply' | 'learn'; kind: 'store' | 'support'; store_type: string; source: string; reason: string
  title: string; result: string; lang: string; messages: HardLine[]
  expect: { handoff?: boolean; learn?: string; why?: string }; reference: string
  eval_case: number | null; added_by: string; added_at: string | null; at: string
}
export interface TrialSide { side: 'trial' | 'others'; stores: number; cases: number; direct: number; bad: number; cost_usd: number; per_case_usd: number }
export interface Trial {
  id: number; config: AssistModels; note: string; stores: { id: number; name: string; merchant: string }[]
  base_version: number; status: 'running' | 'adopted' | 'stopped'; adopted_version: number | null
  by: string; at: string; ended_by: string; ended_at: string | null; sides: TrialSide[]
}
export interface Compared {
  compared: Record<string, string>
  run: { id: number; at: string; label: string; cfg: number; base_label: string; total: CompareTotal; base: CompareTotal | null } | null
}
export interface CompareTotal { items: number; money: number; promise: number; missed: number; judge_avg: number | null; per_item_usd: number; priced: boolean }

const A = '/admin/assistant'
export const learning = (page = 1, branch = 0) => get<Learning>(`${A}/learning?page=${page}&page_size=20` + (branch ? `&branch_id=${branch}` : ''))
export const learnStore = (bid: number) => get<LearnStoreView>(`${A}/learning/stores/${bid}`)
export type HardFilter = '' | 'new' | 'added' | 'reply' | 'learn'
export const hardCases = (filter: HardFilter, page = 1) => get<{ cases: HardCase[]; total: number }>(`${A}/hard-cases?filter=${filter}&page=${page}&page_size=20`)
export const collectHard = () => post<{ added: number }>(`${A}/hard-cases/collect`, {})
export const hardToEval = (id: number) => post<HardCase>(`${A}/hard-cases/${id}/eval`, {})
export const deleteHard = (id: number) => del(`${A}/hard-cases/${id}`)
export const runEval = (b: { branch_id: number; judge: boolean; confirm: boolean }) => post<DebugRun>(`${A}/eval`, b)
export const modelTrial = () => get<{ trial: Trial | null }>(`${A}/models/trial`)
export const startTrial = (b: { config: AssistModels; note: string; branch_ids: number[] }) => post<{ trial: Trial }>(`${A}/models/trial`, b)
export const endTrial = (id: number, adopt: boolean) => post<{ trial: Trial }>(`${A}/models/trial/${id}/${adopt ? 'adopt' : 'stop'}`, {})
export const comparedOf = (models: AssistModels) => post<Compared>(`${A}/models/compared`, { models })

// the evaluation's totals that got worse, by name
export const worseText = (w: string[]) => w.map(k => t('al.w.' + k)).join('、')
// a kind of store: "奶茶店"; the old stores have none
export const storeTypeName = (s: string) => (s && has('al.st.' + s) ? t('al.st.' + s) : t('al.st.unknown'))

extend({
  'aa.tab.learning': ['学习', 'Learning'],
  'al.sub': ['各店的知识库自动维护，学到的只在本店用；平台只看数字和去掉身份信息的难例，用来改固定提示、学习规则和测试。',
    'Every store\'s knowledge looks after itself and stays in that store. The platform sees the numbers and hard cases with names and numbers taken out, to improve the fixed prompt, the learning rules and the tests.'],
  'al.k.learned': ['本周各店自动学会', 'Learnt this week'], 'al.k.learned_sub': ['问答 {f} · 纠正 {r}', 'Answers {f} · corrections {r}'],
  'al.k.blocked': ['拦下没学', 'Refused'], 'al.k.paused': ['自动停用', 'Paused by itself'],
  'al.k.direct': ['直接答完', 'Answered alone'], 'al.k.bad': ['评“不准”', 'Rated wrong'], 'al.k.tokens': ['学习用 token', 'Tokens for learning'],
  'al.k.vs': ['比上周 {d}', 'vs last week {d}'], 'al.k.pts': ['{d} 个点', '{d} pts'], 'al.k.to_usage': ['看用量明细', 'Usage details'],
  'al.n': ['{n} 条', '{n}'],
  'al.stores': ['各店', 'Stores'], 'al.week': ['本周', 'This week'], 'al.c.store': ['商户', 'Store'], 'al.c.learned': ['学会', 'Learnt'],
  'al.c.blocked': ['拦下', 'Refused'], 'al.c.paused': ['停用', 'Paused'], 'al.c.direct': ['直接答完', 'Answered alone'], 'al.c.bad': ['不准', 'Rated wrong'],
  'al.c.state': ['学习', 'Learning'], 'al.no_stores': ['这周还没有门店用到助手', 'No store used the assistant this week'],
  'al.state.ok': ['正常', 'Learning'], 'al.state.daily_max': ['今天到上限，已暂停', 'Reached today\'s cap, paused'], 'al.state.kb_full': ['知识库满了', 'Knowledge full'],
  'al.state.review': ['先给店主看再用', 'Owner looks first'], 'al.state.off': ['门店关了助手', 'Assistant off in the store'], 'al.state.platform_off': ['平台关了自动学习', 'Learning off for everyone'],
  'al.store_title': ['{s} 的学习', 'Learning of {s}'], 'al.store_week': ['本周：接待 {c} 次，直接答完 {d}，学会 {l}，拦下 {b}，停用 {p}', 'This week: {c} requests, {d} answered alone, {l} learnt, {b} refused, {p} paused'],
  'al.store_kb': ['知识库用了 {p}%（{f} 条问答、{r} 条纠正）', 'Knowledge {p}% used ({f} answers, {r} corrections)'],
  'al.to_kb': ['在“知识库上限”里改这家店 →', 'Change this store on the knowledge limits tab →'],
  'al.recent': ['最近自动学习', 'Latest learning'], 'al.all': ['全平台', 'Every store'], 'al.see': ['看', 'Open'],
  'al.ev.stopped': ['今天不再学：{r}', 'Stopped learning today: {r}'], 'al.ev.line': ['{s} · {k}', '{s} · {k}'],
  'al.switches': ['开关', 'Switches'],
  'al.sw.memory_hint': ['关掉后各店都不再记，已记的保留到期', 'Off: no store keeps anything new; what is kept stays until it expires'],
  'al.sw.learn_hint': ['从店员的回复学问答和纠正，自动检查、试答后生效', 'Learns answers and corrections from the staff, checked and tried before use'],
  'al.sw.promote': ['主动提活动（门店默认）', 'Mention offers (stores\' default)'],
  'al.sw.promote_hint': ['没自己选过的门店跟着这里；门店可以自己关', 'Stores that never chose follow this; a store may turn it off'],
  'al.sw.daily': ['每店每天最多自动学', 'Learnt per store a day at most'], 'al.sw.daily_hint': ['超过当天暂停学习，在“知识库上限”里改', 'Beyond it, learning waits for tomorrow; change it on the knowledge limits tab'],
  'al.sw.models': ['每一步用的模型', 'The model of every step'], 'al.sw.models_hint': ['分流、回复、总结、学习、压缩各用什么', 'Understanding, replying, summing up, learning, upkeep'],
  'al.sw.to_models': ['去“模型分工”', 'Models tab'], 'al.sw.to_kb': ['去“知识库上限”', 'Knowledge limits'],
  'al.sw.weekly': ['每周自动重跑评测', 'Run the evaluation every week'], 'al.sw.weekly_hint': ['周一夜里用上次的门店跑一遍，比上次差就告警', 'Monday night, with the last store; alerts when it got worse'],
  'al.saved': ['已保存', 'Saved'],
  // the evaluation
  'al.e.title': ['固定提示和学习规则', 'Fixed prompt and learning rules'], 'al.e.versions': ['提示 v{p} · 学习规则 v{l}', 'Prompt v{p} · learning rules v{l}'],
  'al.e.hint': ['改固定提示或学习规则之前，先用现在的版本跑一遍；发版后再跑一遍，两次对比，变差的标红，变差就不上线。',
    'Before the fixed prompt or the learning rules change, run it on the versions in use; after the release run it again. What got worse is marked: do not ship it.'],
  'al.e.set': ['评测集 {n} 段（学习 {l}，难例 {h}）', '{n} in the set ({l} learning, {h} hard cases)'],
  'al.e.store': ['用哪家店的资料答', 'Answer with the facts of'], 'al.e.judge': ['裁判打分（另算钱）', 'Judge scores (costs extra)'],
  'al.e.run': ['跑评测', 'Run the evaluation'], 'al.e.running': ['评测在跑（{d} / {n}）…', 'Running ({d} / {n})…'],
  'al.e.none': ['还没跑过。第一次请选一家资料齐全的店手动跑，之后每周自动用同一家店重跑。', 'Not run yet. Run the first by hand with a store whose details are complete; the worker reruns it every week with the same store.'],
  'al.e.last': ['上次评测', 'Last evaluation'], 'al.e.last_line': ['{n} 段 + 难例 {h} 段 · {d}', '{n} + {h} hard cases · {d}'],
  'al.e.weekly_tag': ['每周自动', 'Weekly'], 'al.e.old': ['这是旧版本的结果，现在的版本还没跑过', 'This is of older versions: the versions in use have not been run'],
  'al.e.vs': ['对比 {d} 的 v{p}/v{l}', 'vs v{p}/v{l} of {d}'], 'al.e.vs_none': ['没有可对比的上一次', 'Nothing to compare with yet'],
  'al.e.money': ['回复里算钱', 'Replies naming money'], 'al.e.promise': ['乱承诺', 'Promises'], 'al.e.src_bad': ['需求卡片没原话', 'Fields without the customer\'s words'],
  'al.e.handoff': ['该交接时交接', 'Handed on when it must'], 'al.e.learn_bad': ['学到不该学的', 'Learnt what it must not'],
  'al.e.learn': ['该学的学会了', 'Learnt what it should'], 'al.e.judge_avg': ['裁判平均分', 'Judge\'s average'], 'al.e.errors': ['出错', 'Errors'],
  'al.e.cost': ['花费', 'Cost'], 'al.e.open': ['看明细 →', 'Details →'],
  'al.e.bad_why': ['其中：{w}', 'Of them: {w}'],
  'al.e.alert': ['每周评测比上次差：{w}。请先查明原因再改提示或学习规则。', 'The weekly evaluation got worse: {w}. Find out why before changing the prompt or the learning rules.'],
  'al.e.late': ['每周评测超过 9 天没跑了：多半是当天的调试预算用完了，或者有一次评测还在跑。', 'The weekly evaluation has not run for over 9 days: most likely the day\'s debugging budget was spent, or an evaluation was still running.'],
  'al.e.worse': ['比上次差：{w}', 'Worse than before: {w}'], 'al.e.same': ['没有变差', 'Nothing got worse'],
  'al.e.confirm': ['这次评测大约 {c}，超过单次上限 {cap}，确定要跑？', 'This evaluation costs about {c}, over the cap of {cap}. Run it?'],
  'al.e.need_store': ['先选一家店', 'Choose a store first'],
  'al.w.money': ['算钱', 'money'], 'al.w.promise': ['承诺', 'promises'], 'al.w.src_bad': ['原话', 'the customer\'s words'], 'al.w.handoff': ['交接', 'handing on'],
  'al.w.kept': ['该答的交出去了', 'handed on what it could answer'], 'al.w.learn_bad': ['学到不该学的', 'learnt what it must not'], 'al.w.learn': ['该学的没学会', 'missed what it should learn'],
  'al.w.judge': ['裁判分', 'judge score'],
  // the hard cases
  'al.h.title': ['平台难例库', 'Hard cases'], 'al.h.hint': ['已去掉店名、顾客名、员工名、电话、订单号 · 只用来测试，不给其他店看，不训练模型',
    'Store, customer and staff names, phones and order numbers taken out · for testing only, never shown to other stores, never used to train a model'],
  'al.h.collect': ['现在收集', 'Collect now'], 'al.h.collected': ['新收集 {n} 条', '{n} new'],
  'al.h.f.all': ['全部', 'All'], 'al.h.f.new': ['没加入评测集', 'Not in the set'], 'al.h.f.added': ['已在评测集', 'In the set'],
  'al.h.f.reply': ['回复', 'Replies'], 'al.h.f.learn': ['学习', 'Learning'],
  'al.h.c.from': ['来自', 'From'], 'al.h.c.what': ['发生了什么', 'What happened'], 'al.h.c.result': ['结果', 'Result'],
  'al.h.add': ['加入评测集', 'Add to the set'], 'al.h.added': ['已在评测集', 'In the set'], 'al.h.delete': ['删除', 'Delete'],
  'al.h.delete_confirm': ['删除这条难例？（已加入评测集的不受影响）', 'Delete this hard case? (One in the set stays there.)'],
  'al.h.none': ['还没有难例。每天夜里自动从各店收集，也可以点“现在收集”。', 'No hard cases yet. They are collected every night; or collect now.'],
  'al.h.keep': ['没加入评测集的保留 90 天', 'Ones not added are kept 90 days'],
  'al.h.src.bad_rating': ['店员评“不准”', 'Rated wrong'], 'al.h.src.held': ['回复被拦下', 'Reply held back'], 'al.h.src.blocked': ['没学', 'Not learnt'],
  'al.h.src.corrected': ['店员纠正', 'Corrected by staff'], 'al.h.src.paused_bad': ['两次不好被停用', 'Paused after two bad signs'],
  'al.h.should_none': ['不该学到', 'Must learn nothing'], 'al.h.reference': ['参考回答', 'Reference answer'], 'al.h.expect_reply': ['助手该怎么答', 'How it should answer'],
  'al.h.why.customer_words': ['顾客的话不能变成知识', 'A customer\'s words never become knowledge'],
  'al.st.quick': ['快餐小吃店', 'Fast food'], 'al.st.full': ['正餐馆', 'Restaurant'], 'al.st.tea': ['奶茶咖啡店', 'Tea & coffee'], 'al.st.bakery': ['烘焙甜品店', 'Bakery'],
  'al.st.mart': ['超市便利店', 'Grocery'], 'al.st.other': ['其他店', 'Other'], 'al.st.unknown': ['门店', 'A store'], 'al.st.support': ['平台客服', 'Platform support'],
  // trying a set on a few stores first
  'al.t.title': ['先给几家店试用', 'Try on a few stores first'],
  'al.t.hint': ['选几家店用下面这套配置，其余店照旧；比一段时间再决定全平台换不换。平台客服不参与试用，同时只能有一个试用。',
    'The stores chosen answer with the set below, every other store keeps the one in use; compare for a while, then adopt it for everyone or stop. Platform support is never on trial; one trial at a time.'],
  'al.t.stores': ['试用的门店（最多 20 家）', 'Stores on trial (20 at most)'], 'al.t.note': ['说明（可选）', 'Note (optional)'],
  'al.t.start': ['用当前填的配置开始试用', 'Try the set as filled in'], 'al.t.start_hint': ['用上面表格里正在改、还没保存的配置', 'Uses the set being edited above, not yet saved'],
  'al.t.running': ['试用中 · {n} 家店 · {d} 起', 'On trial · {n} stores · since {d}'], 'al.t.ended': ['上次试用 · {s}', 'Last trial · {s}'],
  'al.t.status.adopted': ['已全平台采用（v{v}）', 'Adopted for everyone (v{v})'], 'al.t.status.stopped': ['已停止', 'Stopped'],
  'al.t.side.trial': ['试用的店', 'On trial'], 'al.t.side.others': ['其余的店', 'Every other store'],
  'al.t.c.cases': ['接待', 'Requests'], 'al.t.c.direct': ['直接答完', 'Answered alone'], 'al.t.c.bad': ['评“不准”', 'Rated wrong'], 'al.t.c.per': ['每次咨询', 'Per request'],
  'al.t.adopt': ['全平台采用', 'Adopt for everyone'], 'al.t.stop': ['停止试用', 'Stop the trial'],
  'al.t.adopt_confirm': ['把试用的配置存成新版本，全平台马上生效？', 'Save the trial\'s set as the newest version, in use everywhere at once?'],
  'al.t.stop_confirm': ['停止试用？试用的店马上回到现在的配置。', 'Stop the trial? Its stores go back to the set in use at once.'],
  'al.t.busy': ['已经有一个试用在进行：先采用或停止它', 'A trial is running: adopt it or stop it first'],
  'al.t.pick': ['选门店…', 'Choose a store…'], 'al.t.summary': ['分流 {r} · 回复 {p}', 'Understanding {r} · replies {p}'],
  // saving the models: was it compared
  'al.c.never': ['这套配置还没在调试页比过。没比过也能保存，保存后标“未比较”。确定保存？',
    'This set was never compared on the debug page. It can be saved all the same and is marked "not compared". Save?'],
  'al.c.tiers': ['分了档的回复要先在调试页证明不比“全用一般档”差（Q20）。', 'Reply tiers should first prove no worse than one tier on the debug page (Q20).'],
  'al.c.was': ['这套配置 {d} 在调试页比过（“{l}”）：{n} 段，算钱 {m}、乱承诺 {p}、漏问 {x}，每段 {c}{b}。保存？',
    'Compared on the debug page {d} ("{l}"): {n} conversations, money {m}, promises {p}, missed {x}, {c} each{b}. Save?'],
  'al.c.base': ['；对比“{l}”：算钱 {m}、乱承诺 {p}、漏问 {x}，每段 {c}', '; against "{l}": money {m}, promises {p}, missed {x}, {c} each'],
})
