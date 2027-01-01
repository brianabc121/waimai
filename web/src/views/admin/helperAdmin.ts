// The platform's page of the helper, "系统 → 功能助手" (docs/HELPER_DESIGN.md §13,
// 第四批上): its types, its texts ([zh, en] only, like the other pages of the
// platform's back office) and the reading and writing of its two settings
// with numbers in them.
import { extend } from '../../i18n'

export type Side = 'customer' | 'merchant' | 'hq' | 'work' | 'admin'
export const SIDES: Side[] = ['customer', 'merchant', 'hq', 'work', 'admin']
// the sides the hippo says tips on: not the platform's own back office (help.TipSides)
export const TIP_SIDES: Side[] = ['customer', 'merchant', 'hq', 'work']

export interface Counts {
  asks: number; sure: number; model: number; card: number; local: number; none: number; choose: number
  clicked: number; found: number; support: number; up: number; down: number
}
export interface Period extends Counts { days: number; cost_usd: number }
export interface Row extends Counts { key: string }
export interface Overview {
  periods: Period[]; days: number; sides: Row[]; langs: Row[]; why: Record<string, number>
  model: boolean; tips: boolean; budget_usd: number
}
export interface Ref { id: string; title: string }
export interface Miss {
  side: Side; lang: string; text: string; n: number; people: number; why: Record<string, number>
  // gave: what it was given; related: what an answer to it may point to
  pages: string[]; gave: Ref[]; related: Ref[]; notes: string[]; also: string[]; asks: number[]; last: string
  // what people found on their own after and the support's answers, as people (docs/HELPER_GROW_DESIGN.md ZS56)
  taught?: Taught[]
  // what the learning made of it (第二批, §12 2.): the thing learned of its
  // phrase, or how many more people it wants
  learn?: MissLearn
}
export interface MissLearn { id?: number; kind?: LearnKind; status?: LearnStatus; why?: string; entry?: Ref; short: number; phrase: string }
export interface Taught extends Ref { people: number; strong: number; mid: number; weak: number; against: number }
// 成长 (docs/HELPER_GROW_DESIGN.md §12)
export interface GrowWeek {
  week: string; asks: number; sure: number; found: number; model: number; card: number; missed: number
  taught_yes: number; taught_no: number; taught_seen: number; wrong: number; support: number
  picks: number; unpicked: number; walks: number; walk_done: number; walk_missing: number; cost_usd: number | null
  // 第三批下: what the nights learned (ZS79)
  learned: number; promoted: number; withdrawn: number; held: number
}
export interface GrowRef { side: Side; entry: string; title: string; anchor?: string; n: number; people: number }
export interface Grow {
  weeks: GrowWeek[]; ended: Record<string, number>; wrong: Record<string, number>; taught: Record<string, number>
  broken: GrowRef[]; no_button: GrowRef[]; since: string | null; learning: boolean
  // 第二批: when it learns (Manila), and the last learning's
  learn_at: string; last_run: LearnRun | null
  // 第三批下: the weekly check (ZS78), whether it stopped the learning, the
  // wishes most wanted and the list's new things this week (ZS79)
  weekly: Weekly | null; frozen: boolean; frozen_why: WeekWorse[]; top_wishes: Wish[]; fixes_new: number
}
// the weekly check (docs/HELPER_GROW_DESIGN.md ZS78, 效果图 10)
export interface WeekSearch { n: number; top1: number; top3: number }
export interface WeekModel { eval_id: number; n: number; right: number; choose: number; none: number; wrong: number; failed: number; lost: number }
export interface WeekLearnt { id: number; kind: LearnKind; phrase: string; status: LearnStatus | 'gone'; entries: Ref[] }
export interface WeekLost { side: Side; lang: string; q: string; want: Ref[]; top: Ref[]; culprits: WeekLearnt[] }
export type WeekWorse = 'top1' | 'top3' | 'lost' | 'model_right' | 'model_wrong' | 'model_lost'
export interface WeekCheck {
  // before, same: the week before's and this one's of the sentences both have; new: of those added since
  search: WeekSearch; before?: WeekSearch; same?: WeekSearch; new?: WeekSearch; lost: WeekLost[]; lost_n: number
  model?: WeekModel; model_before?: WeekModel; model_why?: '' | 'no_model' | 'running' | 'stopped' | 'errors' | 'failed'; worse: WeekWorse[]; fixes: number
}
export interface Weekly { id: number; day: string; started_at: string; ended_at: string | null; check: WeekCheck; frozen: boolean; resumed_at: string | null; resumed_by: string }
export interface LearnRun { id: number; day: string; started_at: string; ended_at: string | null; counts: Record<string, number>; held: Record<string, number> }
// what was learned (docs/HELPER_GROW_DESIGN.md §12 1., 效果图 04、05)
// 第三批: card an answer, choose a 你想做哪个？ (ZS59); trial tried on half (ZS74),
// waiting for the platform's 用上 (ZS80); wish (ZS63) only on 没找到的问题
// (第三批下) tip a tip on the page people ask on (ZS61)
export type LearnKind = 'word' | 'order' | 'card' | 'choose' | 'tip' | 'wish'
export type LearnStatus = 'checking' | 'hold' | 'waiting' | 'trial' | 'watch' | 'live' | 'withdrawn' | 'merged'
export const LEARN_STATUSES: LearnStatus[] = ['waiting', 'trial', 'watch', 'live', 'checking', 'hold', 'withdrawn', 'merged']
export const LEARN_KINDS_SHOWN: LearnKind[] = ['word', 'order', 'card', 'choose', 'tip']
// how an answer in trial goes (ZS74)
export interface TrialCount { a: number; b: number; a_found: number; b_found: number; a_bad: number; b_bad: number; round: number }
export interface Learned {
  id: number; side: Side; lang: string; kind: LearnKind; phrase: string; entries: Ref[]
  status: LearnStatus; why: string; why_entry?: Ref; red: boolean; locked: boolean
  people: number; stores: number; uses: number; good: number; bad: number; withdrawals: number
  live_at: string | null; watch_until: string | null; cool_until: string | null; by: string; created_at: string; updated_at: string
  // of an answer: the card it wrote, its trial, and till when it waits for 用上
  card?: { id: number; entry_id: string; title: Record<string, string>; say: Record<string, string> }
  trial?: TrialCount; trial_until?: string | null; wait_until?: string | null
  // of a tip: what it says on its page (the phrase), and its id among the tips
  tip?: string; tip_id?: string
}
export interface LearnedList { items: Learned[]; counts: Record<string, number> }
export interface LearnCount {
  people: number; merchants: number; devices: number; nets: number; strong: number; mid: number; weak: number; against: number
  support: boolean; new: number; same_net: number; units: number; for: number
}
export interface LearnChecks {
  people: string; phrase: string; name: string; banned: string; conflict: string; regress: string
  lost?: { side: Side; lang: string; q: string; want: string[] }[]; was: number; now: number; model: string; restored?: boolean
  // of an answer: about money (ZS71), the card it says again (ZS67), what checking what the model wrote said
  money?: string; same?: string; write?: string
}
export interface LearnedOf extends Learned {
  count: LearnCount; chose: Record<string, number>; checks: LearnChecks; asked: { text: string; page: string; at: string }[]
}
// the hold's and withdrawal's reasons the page has words for; any other is
// the entry the phrase leads to already
export const LEARN_WHYS = ['week', 'against', 'suspect', 'devices', 'stores', 'people', 'empty', 'veiled', 'link', 'digits', 'little', 'long', 'name',
  'banned', 'sensitive', 'regress', 'no_model', 'model_no', 'model_unsure', 'model_failed', 'limit', 'admin', 'bad', 'faded', 'gone',
  'money', 'same', 'write_failed', 'write_dropped', 'unused', 'trial_bad', 'trial_worse', 'trial_few', 'tip_paused', 'tip_done', 'frozen']
export const learnWhy = (w: string) => LEARN_WHYS.includes(w) ? w : 'conflict'
export interface Word { id: number; side: Side; entry: string; title: string; lang: string; word: string; by: string; created_at: string
  // src: the platform's, or learned (第二批), the thing it was learned as
  src: 'admin' | 'auto'; learned_id?: number }
export interface Hard {
  side: Side; entry: string; title: string; where: string; kind: string
  asks: number; people: number; clicked: number; found: number; down: number; support: number
}
export interface Card {
  id: number; entry_id: string; side: Side; kind: 'answer' | 'none'
  title: Record<string, string>; say: Record<string, string>; words: Record<string, string[]>
  related: Ref[]; kinds: string[]; by: string; asked: number; created_at: string; updated_at: string
  // src: the platform's, or one the hippo wrote (第三批, ZS59)
  src: 'admin' | 'auto'; learned_id?: number; learned_status?: LearnStatus; learned_kind?: 'card' | 'choose'
}
// 想要的功能 (docs/HELPER_GROW_DESIGN.md ZS63, 效果图 07)
export type WishStatus = 'new' | 'none_card' | 'planned' | 'ignored'
export const WISH_STATUSES: WishStatus[] = ['new', 'planned', 'none_card', 'ignored']
export interface Wish {
  id: number; side: Side; lang: string; phrase: string; asked: { text: string; page: string; at: string }[]; pages: string[]
  people: number; stores: number; support: boolean; status: WishStatus; card?: Ref; by: string; first_at: string; last_at: string; updated_at: string
}
export interface Pick { id: string; kind: string; title: string; where: string }
export interface Added { words: Word[]; cards: Card[]; kinds: string[]; langs: string[]; entries: Pick[] }
export interface TipRow {
  id: string; side: Side; page: string; kind: string; text: string; go: string; go_title: string; from: string
  shown: number; clicked: number; ok: number; ignored: number; never: number; quieted: number
  paused: boolean; auto: boolean; paused_at?: string; paused_by?: string
  // the platform wrote it (n: its number), said until that day
  own: boolean; n?: number; until?: string
  // the hippo wrote it (第三批下, ZS61): its thing learned
  learned?: number
}

// the platform's own tip (docs/HELPER_DESIGN.md §12.9) and what one can pick
export interface OwnTip {
  id: number; tip_id: string; side: Side; kind: 'trick' | 'news'; page: string; if: string[]; unless: string[]
  text: Record<string, string>; go: string; go_title: string; kinds: string[]; from: string; until: string; by: string; updated_at: string
}
export interface OwnTipForm {
  tips: OwnTip[]; pages: { page: string; title: string }[]; conds: string[]; entries: Pick[]; kinds: string[]; langs: string[]
}
// a holiday of the calendar: the files' (off, other countries) or the platform's own
export interface Holiday {
  id: string; n?: number; own: boolean; days: string[]; hat: string; text: Record<string, string>
  countries: string[]; file_countries: string[]; set: boolean; off: boolean; next: string; by: string; updated_at?: string
}
// countriesOf: what the platform types, "PH, my sg" → ["MY", "PH", "SG"]
export const countriesOf = (s: string) => [...new Set(s.split(/[\s,，、;]+/).map(x => x.trim().toUpperCase()).filter(Boolean))].sort()
// the model evaluation (docs/HELPER_DESIGN.md 11.3, 第四批下之二): a run,
// each question of the test set, and the questions people asked that the
// platform mended, as lines of the test set
export interface EvalRun {
  id: number; by: string; status: 'running' | 'done' | 'failed'; model: string; catalog: string; platform_v: number
  n: number; done: number; top1: number; top3: number; in_cands: number
  right: number; choose: number; none: number; wrong: number; failed: number
  cost_usd: number; calls: number; error: string; created_at: string; finished_at: string | null
  // the weekly check ran it (第三批下, ZS78)
  auto?: boolean
  results?: EvalRow[]
}
export interface EvalRow {
  n: number; side: Side; lang: string; q: string; want: string[]; from?: string
  top: string[]; in_cands: boolean; kind: '' | 'answer' | 'choose' | 'none' | 'failed'; got: string[]; right: boolean
}
export interface Evals { runs: EvalRun[]; model: string; questions: number; real: number }
export interface RealQuestion { side: Side; lang: string; q: string; want: string[]; from: string; ask: number; at: string }

// daysOf: "01-01, 2027-03-10" → the days as typed
export const daysOf = (s: string) => [...new Set(s.split(/[\s,，、;]+/).map(x => x.trim()).filter(Boolean))]

// the app's languages by their own names
export const LANG_NAMES: Record<string, string> = {
  zh: '中文', 'zh-Hant': '繁體中文', en: 'English', ja: '日本語', fr: 'Français', es: 'Español',
  ru: 'Русский', vi: 'Tiếng Việt', th: 'ไทย', ar: 'العربية', my: 'မြန်မာ', km: 'ខ្មែរ',
}
export const langName = (k: string) => LANG_NAMES[k] ?? k

export { ASK_DEFAULT, ASK_KEYS, FIX_KINDS, LEARN_DEFAULT, LEARN_KEYS, LEARN_KINDS, TIP_DEFAULT, TIP_KEYS, askLimits, askLimitsText, asTestLines, fixLine, fixesMarkdown, learnKinds, learnKindsText, learnLimits, learnLimitsText, pct, points, tipLimits, tipLimitsText, wordsOf } from './helperLimits'
export type { AskLimits, Fix, FixKind, LearnLimits, TipLimits } from './helperLimits'

extend({
  'ad.fh.sub': ['顾客、商家后台、总部、工作台和平台后台右下角的“问一问”和小河马：大家问了什么、哪里没找到、平台补的叫法和答案、开关、提示和模型评测。',
    'The “Ask” button and the hippo of the customers, the back office, the head office, the workbench and this back office: what people asked, what was not found, the platform’s own words and answers, the switches, the tips and the model’s evaluation.'],
  // 评测
  'ad.fh.e.about': ['拿常见问题测试集（{n} 句）一句一句问服务器挑的候选和模型，看第一条就对、前三条里有、模型答对多少，花了多少。手动跑，一次只跑一个，不进 CI；花的钱记在 Token 用量里（功能助手评测），不占每天的预算。',
    'Asks the {n} common questions of the test set one by one, through the server’s candidates and the model: how often the first is right, the first three have it, the model answers right, and what it cost. Run by hand, one at a time, never in CI; its cost is on Token usage (helper evaluation), outside the day’s budget.'],
  'ad.fh.e.model': ['现在问的模型：{m}', 'The model asked now: {m}'],
  'ad.fh.e.no_model': ['现在不问模型（设置里关了，或者模型接入里没有能用的线路），跑不了评测。', 'No model is asked now (switched off in Settings, or no line on Model relays): nothing to evaluate.'],
  'ad.fh.e.run': ['跑一次评测', 'Run an evaluation'], 'ad.fh.e.running': ['正在跑：{d} / {n}', 'Running: {d} of {n}'],
  'ad.fh.e.runs': ['跑过的', 'Runs'], 'ad.fh.e.none': ['还没跑过。', 'No run yet.'],
  'ad.fh.e.at': ['时间', 'When'], 'ad.fh.e.by': ['谁跑的', 'By'], 'ad.fh.e.version': ['模型和版本', 'Model and version'],
  'ad.fh.e.top1': ['第一条就对', 'First right'], 'ad.fh.e.top3': ['前三条里有', 'In the first three'], 'ad.fh.e.cands': ['候选里有', 'Among candidates'],
  'ad.fh.e.right': ['模型答对', 'Model right'], 'ad.fh.e.choose': ['给选项里有', 'In its choices'], 'ad.fh.e.said_none': ['说没有', 'Said none'],
  'ad.fh.e.wrong': ['答错', 'Wrong'], 'ad.fh.e.failed': ['出错或丢掉', 'Failed or dropped'], 'ad.fh.e.cost': ['花了', 'Cost'],
  'ad.fh.e.catalog': ['目录 {c} · 平台补的 v{v}', 'catalog {c} · platform’s v{v}'],
  'ad.fh.e.status.running': ['在跑', 'Running'], 'ad.fh.e.status.done': ['跑完', 'Done'], 'ad.fh.e.status.failed': ['中断', 'Stopped'],
  'ad.fh.e.open': ['看每一句', 'Each question'], 'ad.fh.e.only_bad': ['只看没答对的', 'Only those not right'],
  'ad.fh.e.q': ['问句', 'Question'], 'ad.fh.e.want': ['应该是', 'Should be'], 'ad.fh.e.server': ['服务器前三条', 'The server’s first three'],
  'ad.fh.e.got': ['模型给的', 'The model gave'], 'ad.fh.e.kind.answer': ['回答', 'Answer'], 'ad.fh.e.kind.choose': ['给选项', 'Choices'],
  'ad.fh.e.kind.none': ['说没有', 'None'], 'ad.fh.e.kind.failed': ['出错', 'Failed'], 'ad.fh.e.asked': ['真问题', 'Asked'],
  'ad.fh.e.real': ['从真问题补测试句', 'Test questions from real ones'],
  'ad.fh.e.real_about': ['“没找到的问题”里加成同义词或写成答案的那些（30 天内、测试集里还没有的），可以复制成测试句，贴进 internal/help/testdata/questions.json 的 questions 里，再跑 make help-check：搜不到就补目录的叫法，不改问句。平台自己写的答案不在文件里，只留它指向的目录条目。',
    'The questions not found that became a word or an answer (in the last 30 days, not in the test set yet) can be copied as test questions: paste them into the questions of internal/help/testdata/questions.json and run make help-check; a miss is mended in the catalog’s words, never in the question. The platform’s own answers are not in the files: only the entries they point to are kept.'],
  'ad.fh.e.real_n': ['有 {n} 句可以补', '{n} to add'], 'ad.fh.e.real_none': ['现在没有可以补的。', 'None to add now.'],
  'ad.fh.e.copy': ['复制成测试句', 'Copy as test questions'], 'ad.fh.e.copied': ['已复制 {n} 句', '{n} copied'],
  'ad.fh.e.not_copied': ['浏览器不让复制，{n} 句都在下面的框里，请自己选中复制', 'The browser would not copy them: all {n} are in the box below, to copy by hand'],
  'ad.fh.e.err.HELPER_EVAL_RUNNING': ['已经有一次在跑，等它跑完。', 'One is running: wait for it to end.'],
  'ad.fh.e.err.HELPER_NO_MODEL': ['现在不问模型，跑不了评测。', 'No model is asked now: nothing to evaluate.'],
  'ad.fh.tab.overview': ['概况', 'Overview'], 'ad.fh.tab.misses': ['没找到的问题', 'Not found'], 'ad.fh.tab.hard': ['最难找的地方', 'Hardest to find'],
  'ad.fh.tab.added': ['同义词和答案', 'Words and answers'], 'ad.fh.tab.settings': ['设置', 'Settings'], 'ad.fh.tab.tips': ['提示', 'Tips'],
  'ad.fh.tab.eval': ['评测', 'Evaluation'], 'ad.fh.tab.grow': ['成长', 'Growing'],
  // 成长 (docs/HELPER_GROW_DESIGN.md §12)
  'ad.fh.g.keeping': ['自动学关了：小河马只攒大家查完之后做了什么（点了哪条、带路走到哪、后来自己找到的、👎 的原因、客服标的答案），不自己改叫法和先后。在“设置 → 自动学”里打开。',
    'Learning is off: the hippo only keeps what people did after looking something up (what they pressed, where 带我去 ended, what they found on their own, why 👎, the support’s answers), and changes no words or order by itself. Switch it on in Settings → Learning.'],
  'ad.fh.g.learning': ['小河马每天马尼拉时间 {at} 按这些记录学一次叫法和先后。', 'The hippo learns words and order from these every day at {at}, Manila time.'],
  'ad.fh.g.last_run': ['上次 {d}：学会 {n} 样，扣下 {h} 样，撤回 {w} 样。', ' Last on {d}: {n} learned, {h} held, {w} taken back.'],
  'ad.fh.g.running': ['正在学（{d} 开始）。', ' Learning now (since {d}).'],
  'ad.fh.g.since': ['从 {d} 开始记。', ' Kept since {d}.'],
  'ad.fh.g.report': ['周报', 'The week'], 'ad.fh.g.week_of': ['{d} 那一周', 'The week of {d}'],
  'ad.fh.g.report_hint': ['上一整周和再前一周比。绿色是变好，红色是变差。', 'The last whole week against the one before: green is better, red worse.'],
  'ad.fh.g.this': ['上周', 'Last week'], 'ad.fh.g.before': ['前一周', 'The week before'],
  'ad.fh.g.weeks': ['12 周走势', '12 weeks'], 'ad.fh.g.week': ['周一', 'Monday'],
  'ad.fh.g.k.asks': ['提问', 'Questions'], 'ad.fh.g.k.found': ['找到了', 'Found'], 'ad.fh.g.k.missed': ['没找到', 'Not found'],
  'ad.fh.g.k.taught_yes': ['后来自己找到，说“是”', 'Found after, said yes'], 'ad.fh.g.k.wrong': ['👎 说了原因', '👎 with a reason'],
  'ad.fh.g.k.support': ['转人工', 'To support'], 'ad.fh.g.k.walk_done': ['带路走到最后', '带我去 to the end'],
  'ad.fh.g.k.picks': ['打字查', 'Typed'], 'ad.fh.g.k.unpicked': ['查了没点', 'Typed, none pressed'],
  'ad.fh.g.k.taught': ['是这个吗', 'Was it this'], 'ad.fh.g.k.walks': ['带路', '带我去'], 'ad.fh.g.k.walk_missing': ['页面上没有', 'Not on the page'],
  'ad.fh.g.taught_cols': ['“是这个吗”三个数：是 / 不是 / 没理。', '“Was it this”: yes / no / let go.'],
  'ad.fh.g.c.ended': ['带路怎么结束的（30 天）', 'How 带我去 ended (30 days)'],
  'ad.fh.g.c.wrong': ['👎 的原因（30 天）', 'Why 👎 (30 days)'],
  'ad.fh.g.c.taught': ['后来自己找到（30 天）', 'Found after (30 days)'],
  'ad.fh.g.ended.done': ['走到最后一步', 'To the last step'], 'ad.fh.g.ended.left': ['中途去了别的页面', 'Went to another page'],
  'ad.fh.g.ended.esc': ['自己关了', 'Closed it'], 'ad.fh.g.ended.timeout': ['等太久', 'Waited too long'], 'ad.fh.g.ended.missing': ['页面上找不到那一步', 'A step not on the page'],
  'ad.fh.g.wrong.not_this': ['不是这个', 'Not this'], 'ad.fh.g.wrong.no_button': ['按钮不在那', 'The button is not there'],
  'ad.fh.g.wrong.unclear': ['看了还是不会', 'Still unclear'], 'ad.fh.g.wrong.other': ['别的', 'Something else'],
  'ad.fh.g.taught.yes': ['是', 'Yes'], 'ad.fh.g.taught.no': ['不是', 'No'], 'ad.fh.g.taught.seen': ['没理（只算弱信号）', 'Let go (a weak sign)'],
  'ad.fh.g.broken': ['带路断了', 'Where 带我去 broke'],
  'ad.fh.g.broken_hint': ['带路时页面上找不到这一步的按钮（30 天），多半是按钮改了名字或挪了位置，目录没跟着改。', 'Steps whose button was not on the page (30 days): mostly a button renamed or moved, the catalog not changed with it.'],
  'ad.fh.g.no_button': ['有人说“按钮不在那”', '“The button is not there”'],
  'ad.fh.g.no_button_hint': ['👎 时选了“按钮不在那”的条目（30 天）。', 'Entries 👎 as “the button is not there” (30 days).'],
  'ad.fh.g.anchor': ['哪一步', 'Step'], 'ad.fh.g.n': ['次数', 'Times'],
  'ad.fh.m.taught': ['后来找到的', 'Found after'], 'ad.fh.m.taught_one': ['攒了 {n} 人 →「{e}」', '{n} people → “{e}”'],
  'ad.fh.m.taught_how': ['强 {s}、中 {m}、弱 {w}、反面 {a}', 'Strong {s}, middle {m}, weak {w}, against {a}'],
  'ad.fh.s.teach': ['问“刚才问的是这个吗？”', 'Ask “Was it this?”'],
  'ad.fh.s.teach_hint': ['没找到之后 10 分钟内自己找到了，小河马问一句，一人一天最多一次，5 秒没理就收起；提示设成“安静”的人不问',
    'Found on one’s own within 10 minutes after nothing was found: the hippo asks once, at most once a day, gone in 5 seconds; never those whose tips are quiet'],
  // 学到的 (docs/HELPER_GROW_DESIGN.md §12, 第二批)
  'ad.fh.l.title': ['学到的', 'What it learned'], 'ad.fh.l.n': ['共 {n} 样', '{n} in all'], 'ad.fh.l.run': ['立刻学一次', 'Learn now'],
  'ad.fh.l.hint': ['小河马每晚自己学的叫法（大家怎么叫一个功能）和先后（同一句话大家最后选的排第一）。每样都过了八道检查才用上，用上后观察 14 天或 30 次，两次不好自动撤回。点开一行看来龙去脉；平台不用做任何事，想管的话可以撤回、锁住或恢复。',
    'The words (what people call a feature) and orders (what people chose last for a question goes first) the hippo learned by night. Each passed the eight checks before it was used, and is watched 14 days or 30 uses once in use: two bad ones take it back. Open a row to see where it came from; nothing needs the platform, which may withdraw, lock or restore it.'],
  'ad.fh.l.all': ['全部', 'All'], 'ad.fh.l.any_kind': ['全部种类', 'Every kind'], 'ad.fh.l.any_lang': ['全部语言', 'Every language'],
  'ad.fh.l.k.word': ['叫法', 'Word'], 'ad.fh.l.k.order': ['先后', 'Order'],
  'ad.fh.l.empty': ['还没学到东西。', 'Nothing learned yet.'],
  'ad.fh.l.kind': ['哪一样', 'Kind'], 'ad.fh.l.what': ['说法 → 指向', 'Phrase → where'], 'ad.fh.l.where': ['端 · 语言', 'Side · language'],
  'ad.fh.l.taught': ['谁教的', 'Taught by'], 'ad.fh.l.status': ['状态', 'Status'], 'ad.fh.l.used': ['用了 · 不好', 'Used · bad'],
  'ad.fh.l.st.checking': ['在核对', 'Checking'], 'ad.fh.l.st.hold': ['扣下', 'Held'], 'ad.fh.l.st.watch': ['观察中', 'Watched'],
  'ad.fh.l.st.live': ['已用上', 'In use'], 'ad.fh.l.st.withdrawn': ['已撤回', 'Withdrawn'], 'ad.fh.l.st.merged': ['已并进目录', 'In the catalog'],
  'ad.fh.l.watch_days': ['观察中 {d}/{n} 天', 'Watched, day {d} of {n}'],
  'ad.fh.l.who': ['{p} 人 · {s} 个商户', '{p} people · {s} merchants'], 'ad.fh.l.who_c': ['{p} 人 · {s} 台设备', '{p} people · {s} devices'],
  'ad.fh.l.chose': ['{p} 人选过', 'chosen by {p}'], 'ad.fh.l.first': ['第一条改成「{e}」', '“{e}” first'], 'ad.fh.l.as_found': ['（搜索原来的顺序）', '(as the search found it)'],
  'ad.fh.l.locked': ['锁住了：不会自动撤回', 'Locked: never withdrawn by itself'],
  'ad.fh.l.since': ['{d} 学会', 'learned {d}'], 'ad.fh.l.to': ['指向', 'Leads to'], 'ad.fh.l.order_is': ['排成这样', 'In this order'],
  'ad.fh.l.who_h': ['谁教的（强 {s} · 中 {m} · 弱 {w} · 反面 {a}）', 'Taught by (strong {s} · middle {m} · weak {w} · against {a})'],
  'ad.fh.l.new': ['{n} 个是一天内新注册的号', '{n} signed up in the day before'],
  'ad.fh.l.same_net': ['同一个网络最多 {n}/{of}', 'one network at most {n} of {of}'], 'ad.fh.l.support': ['有客服标的答案', 'the support marked it'],
  'ad.fh.l.asked_hint': ['问句是打码后的，原话 30 天后清空，只留次数。', 'Questions are shown masked; their words go after 30 days, only the counts stay.'],
  'ad.fh.l.checks': ['检查', 'Checks'],
  'ad.fh.l.c.people': ['够多人', 'Enough people'], 'ad.fh.l.c.phrase': ['说法干净', 'A clean phrase'], 'ad.fh.l.c.name': ['不是店名人名', 'No store or person’s name'],
  'ad.fh.l.c.banned': ['没有禁用词', 'No banned word'], 'ad.fh.l.c.conflict': ['不抢', 'Not another’s'], 'ad.fh.l.c.regress': ['测试句不掉', 'No test question lost'],
  'ad.fh.l.c.model': ['模型核一遍', 'The model’s check'], 'ad.fh.l.c.not_run': ['前面一道没过，没查', 'Not checked: held before it'],
  'ad.fh.l.c.people_ok': ['{p} 人、{s} 个商户或设备，出力的人这周都没超过上限', '{p} people of {s} merchants or devices, none over the week’s limit'],
  'ad.fh.l.c.people_order': ['{p} 人选过，第一条过了六成', 'Chosen by {p}, the first by over 60%'],
  'ad.fh.l.c.phrase_ok': ['长短合适，没有数字、链接、打码的东西', 'Not too short or long; no digits, links or masked things'],
  'ad.fh.l.c.name_ok': ['不是哪家店、商品或人的名字', 'Not a store’s, a product’s or a person’s name'],
  'ad.fh.l.c.banned_ok': ['不碰禁用词和敏感词', 'No banned or sensitive word'],
  'ad.fh.l.c.conflict_ok': ['没有别的条目叫“{w}”', 'No other entry is called “{w}”'],
  'ad.fh.l.c.regress_n': ['测试句搜得到的 {a} → {b} 句', 'Test questions found: {a} → {b}'], 'ad.fh.l.c.lost': ['，会掉 {n} 句', ', {n} would be lost'],
  'ad.fh.l.m.yes': ['模型说是', 'The model said yes'], 'ad.fh.l.m.no': ['模型说不是', 'The model said no'], 'ad.fh.l.m.unsure': ['模型说拿不准', 'The model was unsure'],
  'ad.fh.l.m.asking': ['在等模型回答', 'Waiting for the model'], 'ad.fh.l.m.no_model': ['没有能用的模型，每晚再试', 'No model to ask: tried again each night'],
  'ad.fh.l.m.failed': ['问模型出错，明晚再问', 'Asking the model failed: asked again tomorrow night'],
  'ad.fh.l.why.week': ['人够了，但有人这周教得太多，先不算', 'Enough, but some taught too much this week'],
  'ad.fh.l.why.people': ['人还不够', 'Not enough people'], 'ad.fh.l.why.stores': ['都是同一个商户的人', 'All of one merchant'],
  'ad.fh.l.why.devices': ['都是同一台设备', 'All of one device'], 'ad.fh.l.why.against': ['说“不是”的人多', 'More said no'],
  'ad.fh.l.why.suspect': ['可疑：多半是新注册的号或同一个网络', 'Suspect: mostly new accounts or one network'],
  'ad.fh.l.why.empty': ['说法是空的', 'An empty phrase'], 'ad.fh.l.why.veiled': ['说法里有打码的东西', 'Something masked in it'],
  'ad.fh.l.why.link': ['说法里有链接', 'A link in it'], 'ad.fh.l.why.digits': ['说法里有数字', 'Digits in it'],
  'ad.fh.l.why.little': ['说法太短', 'Too short'], 'ad.fh.l.why.long': ['说法太长', 'Too long'],
  'ad.fh.l.why.name': ['像店名、商品名或人名', 'Like a store’s, a product’s or a person’s name'],
  'ad.fh.l.why.banned': ['有禁用词', 'A banned word'], 'ad.fh.l.why.sensitive': ['有敏感词', 'A sensitive word'],
  'ad.fh.l.why.conflict': ['已经指向「{e}」', 'It leads to “{e}” already'], 'ad.fh.l.why.conflict_any': ['已经指向别的条目', 'It leads to another entry already'],
  'ad.fh.l.why.regress': ['会让测试句搜不到', 'Test questions would be lost'],
  'ad.fh.l.why.no_model': ['没有能用的模型', 'No model to ask'], 'ad.fh.l.why.model_no': ['模型说不是', 'The model said no'],
  'ad.fh.l.why.model_unsure': ['模型拿不准', 'The model was unsure'], 'ad.fh.l.why.model_failed': ['问模型出错', 'Asking the model failed'],
  'ad.fh.l.why.limit': ['到了每晚上限', 'The night’s limit'], 'ad.fh.l.why.admin': ['平台撤回的', 'Withdrawn by the platform'],
  'ad.fh.l.why.bad': ['观察期里不好的多', 'Bad too often while watched'], 'ad.fh.l.why.faded': ['大家不再这么选了', 'People no longer chose so'],
  'ad.fh.l.why.gone': ['目录里没有这一条了', 'The entry is gone from the catalog'],
  'ad.fh.l.watch_h': ['观察期', 'The watch'], 'ad.fh.l.uses': ['用了', 'Used'], 'ad.fh.l.good': ['找到', 'Found'], 'ad.fh.l.bad': ['不好', 'Bad'],
  'ad.fh.l.watch_until': ['观察到 {d}（或用够次数）。两次不好就自动撤回；到了就转正，变成一句测试句。', 'Watched until {d} (or enough uses). Two bad ones take it back; then it is in use for good, and a test question.'],
  'ad.fh.l.live_hint': ['已转正。之后 30 天里三次不好也会自动撤回，锁住的不会。', 'In use for good. Three bad ones in 30 days still take it back, unless locked.'],
  'ad.fh.l.cool': ['{d} 以前不再自动学', 'Not learned again before {d}'], 'ad.fh.l.for_good': ['撤回两次了，以后不再自动学', 'Withdrawn twice: never learned by itself again'],
  'ad.fh.l.by': ['{u} 改过 · {d}', 'Changed by {u} · {d}'],
  'ad.fh.l.withdraw': ['撤回', 'Withdraw'], 'ad.fh.l.lock': ['锁住（以后不自动撤回）', 'Lock (never withdrawn by itself)'], 'ad.fh.l.unlock': ['解锁', 'Unlock'],
  'ad.fh.l.restore': ['恢复使用', 'Use it'], 'ad.fh.l.act_hint': ['撤回以后 90 天不再自动学', 'Withdrawn, it is not learned again for 90 days'],
  'ad.fh.l.withdraw_q': ['撤回「{p}」？撤回以后 90 天不再自动学。', 'Withdraw “{p}”? It is not learned again for 90 days.'],
  'ad.fh.l.done.withdraw': ['撤回了', 'Withdrawn'], 'ad.fh.l.done.lock': ['锁住了', 'Locked'], 'ad.fh.l.done.unlock': ['解锁了', 'Unlocked'], 'ad.fh.l.done.restore': ['恢复使用了', 'In use'],
  'ad.fh.l.ran': ['学完了：学会 {n} 样，扣下 {h} 样。', 'Done: {n} learned, {h} held.'],
  'ad.fh.l.err.HELPER_WORD_TAKEN': ['没有恢复：这个说法现在已经是别的条目的叫法了。', 'Not restored: the phrase is another entry’s word now.'],
  'ad.fh.l.not_used': ['没有用上：{why}', 'Not in use: {why}'],
  'ad.fh.l.err.HELPER_LEARNING': ['正在学，等它学完再试。', 'It is learning now: try again when it is done.'],
  'ad.fh.m.learn': ['小河马在学', 'The hippo learns'],
  'ad.fh.m.l.short': ['还差 {n} 人', '{n} more people'], 'ad.fh.m.l.enough': ['人够了，今晚学', 'Enough: learned tonight'],
  'ad.fh.m.l.checking': ['在核对', 'Being checked'], 'ad.fh.m.l.hold': ['扣下了（{why}）', 'Held ({why})'],
  'ad.fh.m.l.watch': ['已学会 →「{e}」', 'Learned → “{e}”'], 'ad.fh.m.l.live': ['已学会 →「{e}」', 'Learned → “{e}”'],
  'ad.fh.m.l.withdrawn': ['撤回了（{why}）', 'Withdrawn ({why})'], 'ad.fh.m.l.merged': ['已并进目录', 'In the catalog'],
  'ad.fh.m.l.trial': ['写了答案，在试用', 'An answer, in trial'], 'ad.fh.m.l.waiting': ['写了答案，等你看', 'An answer, waiting for you'],
  'ad.fh.m.l.wish': ['想要的功能 · {s}', 'Wanted · {s}'],
  'ad.fh.a.card_auto_hint': ['小河马写的；改了就变成平台的，删掉就是平台撤回，90 天不再写', 'Written by the hippo; changed, it is the platform’s; deleted, it is withdrawn and not written again for 90 days'],
  'ad.fh.a.auto': ['自动', 'Auto'], 'ad.fh.a.by_hippo': ['小河马学的', 'learned by the hippo'], 'ad.fh.a.auto_hint': ['小河马自己学的；删掉就是平台撤回，90 天不再学', 'Learned by the hippo; deleting it withdraws it, not learned again for 90 days'],
  'ad.fh.s.learn': ['自动学', 'Learning'],
  'ad.fh.s.learn_on': ['自动学', 'Learn by itself'],
  'ad.fh.s.learn_on_hint': ['每晚按大家查完之后做了什么，学叫法和先后；关了只记不学，已经学到的照用', 'Each night, words and order from what people did after looking something up; off, it only keeps, and what it learned stays in use'],
  'ad.fh.s.learn_kinds': ['学哪几样', 'What it learns'],
  'ad.fh.s.learn_kinds_hint': ['叫法：大家怎么叫一个功能；先后：同一句话大家最后选的排第一；经验：问模型时带上以前问对的例子', 'Words: what people call a feature; order: what people chose last goes first; experience: past right answers given to the model as examples'],
  'ad.fh.s.lk.word': ['叫法', 'Words'], 'ad.fh.s.lk.order': ['先后', 'Order'], 'ad.fh.s.lk.exp': ['经验', 'Experience'],
  'ad.fh.s.learn_nums': ['几个数', 'Numbers'],
  'ad.fh.s.learn_nums_hint': ['叫法要几个人、几个商户（同一连锁算一个）；先后要几个人、第一条占几成；每晚最多学几样；一个号一周最多算几样；观察几天或几次', 'A word wants so many people of so many merchants (a chain is one); an order so many people, the first chosen by so many in a hundred; at most so many a night; one account counts for so many a week; watched so many days or uses'],
  'ad.fh.s.ln.people': ['叫法几个人', 'Word: people'], 'ad.fh.s.ln.stores': ['几个商户', 'Merchants'], 'ad.fh.s.ln.order_people': ['先后几个人', 'Order: people'],
  'ad.fh.s.ln.order_share': ['第一条占（%）', 'First (%)'], 'ad.fh.s.ln.words': ['每晚叫法', 'Words a night'], 'ad.fh.s.ln.orders': ['每晚先后', 'Orders a night'],
  'ad.fh.s.ln.week': ['一个号一周', 'One account a week'], 'ad.fh.s.ln.watch_days': ['观察天数', 'Watch days'], 'ad.fh.s.ln.watch_uses': ['观察次数', 'Watch uses'],
  'ad.fh.s.learn_at': ['每天几点学', 'When it learns'], 'ad.fh.s.learn_at_hint': ['马尼拉时间，默认 03:00', 'Manila time, 03:00 if empty'],
  // 第三批上 (docs/HELPER_GROW_DESIGN.md ZS59, ZS63, ZS74, ZS80)
  'ad.fh.s.lk.card': ['答案和选项', 'Answers and choices'],
  'ad.fh.s.learn_card_hint': ['答案和选项：一组意思相近的问题，很多人后来在几条里找到了，就写一张答案卡（或“你想做哪个？”），先给一半人试 14 天',
    'Answers and choices: a group of questions alike that many later found in a few places gets an answer card (or “Which one?”), tried on half the people for 14 days'],
  'ad.fh.s.ln.card_people': ['答案几个人', 'Answer: people'], 'ad.fh.s.ln.card_stores': ['答案几个商户', 'Answer: merchants'], 'ad.fh.s.ln.cards': ['每晚答案', 'Answers a night'],
  'ad.fh.s.ln.trial_days': ['试用天数', 'Trial days'], 'ad.fh.s.ln.trial_uses': ['试用次数', 'Trial uses'],
  'ad.fh.s.review': ['自动学到的先给我看再用', 'Show me before it is used'],
  'ad.fh.s.review_hint': ['打开以后，过了检查的先进“学到的 → 等你看”，平台点“用上”才用，14 天没人点就作废；默认关', 'On, what passed the checks waits under 学到的 for the platform’s “Use it”, and goes after 14 days unused; off if empty'],
  'ad.fh.l.k.card': ['答案', 'Answer'], 'ad.fh.l.k.choose': ['你想做哪个', 'Which one'],
  'ad.fh.l.st.waiting': ['等你看', 'Waiting for you'], 'ad.fh.l.st.trial': ['试用中', 'In trial'],
  'ad.fh.l.trial_n': ['试用中 A {a} 次 · B {b} 次', 'In trial: A {a} · B {b}'],
  'ad.fh.l.card': ['小河马写的答案', 'The answer the hippo wrote'],
  'ad.fh.l.trial_h': ['试用对比', 'The trial'],
  'ad.fh.l.trial_hint': ['按提问编号一人一半：A 看到这张卡，B 照旧。A 问够次数（设置里的“试用次数”）以后，找到率不低于 B、“不好”不超过 1 次就转正；A 有 2 次不好，或找到率比 B 低 10 个点以上就撤回。试到 {d}。',
    'Half the people by question number: A sees this card, B what they would have. After enough of A (the settings’ trial uses), found no less than B with at most one bad one: everyone’s; two bad ones of A, or found ten points less than B: taken back. Tried until {d}.'],
  'ad.fh.l.trial_round2': ['第一轮 14 天里 A 问的人不够，这是第二轮。', 'Too few asked in the first 14 days: this is the second round.'],
  'ad.fh.l.trial_a': ['A 新答案', 'A: the new answer'], 'ad.fh.l.trial_b': ['B 照旧', 'B: as before'],
  'ad.fh.l.trial_asks': ['问了', 'Asked'], 'ad.fh.l.trial_found': ['找到率', 'Found'], 'ad.fh.l.trial_bad': ['不好', 'Bad'],
  'ad.fh.l.wait_h': ['等你看', 'Waiting for you'],
  'ad.fh.l.wait_hint': ['“先给我看再用”开着：点“用上”才用（答案先试用 14 天），{d} 以前没人点就作废。', '“Show me before it is used” is on: it is used once you press “Use it” (an answer is tried first), and goes on {d} unused.'],
  'ad.fh.l.use': ['用上', 'Use it'], 'ad.fh.l.done.use': ['用上了', 'In use'],
  'ad.fh.l.c.money': ['不说钱', 'Not about money'], 'ad.fh.l.c.money_ok': ['不是问钱、退款、赔偿、送达时间的', 'Not about money, refunds, compensation or delivery times'],
  'ad.fh.l.c.same': ['不和已有的答案重复', 'Not an answer there is'], 'ad.fh.l.c.same_ok': ['没有说同一件事的答案', 'No answer says the same'],
  'ad.fh.l.c.write': ['写的那句话过关', 'What was written passes'], 'ad.fh.l.c.write_ok': ['没有网址、数字、金额、承诺，只说这几条', 'No links, numbers, amounts or promises; only these places'],
  'ad.fh.l.c.people_card': ['{p} 人、{s} 个商户或设备问过，后来找到的够多', 'Asked by {p} people of {s} merchants or devices, and enough found it later'],
  'ad.fh.l.w.asking': ['在等模型写', 'Waiting for the model to write it'], 'ad.fh.l.w.no_model': ['没有能写的模型（消息助手 → 模型分工 → 写答案）', 'No model to write it (message assistant → models → writing answers)'],
  'ad.fh.l.w.failed': ['写的时候出错，明晚再写', 'Writing failed: written again tomorrow night'], 'ad.fh.l.w.dropped': ['写的不过关：{why}', 'What was written did not pass: {why}'],
  'ad.fh.l.why.money': ['问的是钱、退款或送达时间，不写答案', 'About money, refunds or delivery times: no answer'],
  'ad.fh.l.why.same': ['和「{e}」说的是同一件事', 'It says what “{e}” says'], 'ad.fh.l.why.same_any': ['和已有的一张卡说的是同一件事', 'It says what another card says'],
  'ad.fh.l.why.write_failed': ['写的时候出错', 'Writing it failed'], 'ad.fh.l.why.write_dropped': ['写的那句话没过关', 'What was written did not pass'],
  'ad.fh.l.why.unused': ['14 天没人点“用上”', 'Nobody pressed “Use it” in 14 days'],
  'ad.fh.l.why.frozen': ['做好的时候自动学停着，继续学以后会再来', 'The learning was stopped when it was ready: it comes again once it goes on'],
  'ad.fh.l.why.trial_bad': ['试用时 A 有两次不好', 'Two bad ones of A in its trial'], 'ad.fh.l.why.trial_worse': ['试用时找到率比照旧的低', 'Found less often than before in its trial'],
  'ad.fh.l.why.trial_few': ['试了两轮问的人还是太少', 'Too few asked in two rounds of trial'],
  // 第三批下 (docs/HELPER_GROW_DESIGN.md ZS61, ZS64, ZS78, ZS79)
  'ad.fh.s.lk.tip': ['自动提示', 'Tips'], 'ad.fh.s.ln.tips': ['每晚提示', 'Tips a night'],
  'ad.fh.s.learn_tip_hint': ['自动提示：最难找的做法如果大家多半在同一页问，就在那一页加一条发呆提示（用目录里的标题和在哪拼，不用模型，一页最多一条）',
    'Tips: one of the hardest to find, asked mostly on one page, gets a tip there (the catalog’s title and place in a pattern, no model; one a page)'],
  'ad.fh.l.k.tip': ['提示', 'Tip'], 'ad.fh.l.tip_on': ['在', 'On'],
  'ad.fh.l.tip_h': ['小河马在这一页说', 'What the hippo says on the page'], 'ad.fh.l.tip_where': ['在 {p} 停下来时说，照发呆提示的规矩（每天几句、没人理就暂停）', 'Said when someone stops on {p}, by the tips’ rules (a few a day, paused when nobody hears it)'],
  'ad.fh.l.c.tip_page': ['多半在这一页问', 'Mostly asked on this page'], 'ad.fh.l.c.tip_page_ok': ['问它的人一半以上在这一页问，这一页还没有别的自动提示', 'More than half who asked for it did on this page, which has no other tip of the hippo’s'],
  'ad.fh.l.c.tip_text': ['话用目录里的字拼', 'Put together from the catalog'], 'ad.fh.l.c.tip_text_ok': ['标题和在哪都是目录里的原字，12 种语言现成，不超过 40 个字', 'The catalog’s own title and place, in all 12 languages, at most 40 characters'],
  'ad.fh.l.why.tip_paused': ['显示了很多次没人理，自动暂停了', 'Shown often and heard by nobody: paused by itself'],
  'ad.fh.l.why.tip_done': ['用了 30 天，那一页不再常问它，自动收起', 'In use 30 days, and its page no longer asks for it much: put away'],
  'ad.fh.e.auto': ['每周一体检', 'Weekly check'],
  'ad.fh.g.k.sure': ['本地直接答', 'Answered at once'], 'ad.fh.g.k.model': ['问模型', 'Model asked'], 'ad.fh.g.k.card': ['试用的答案答了', 'Answered by one in trial'], 'ad.fh.g.k.cost': ['花了（上周 / 前一周）', 'Cost (last week / before)'],
  'ad.fh.g.k.learned': ['学会', 'Learned'], 'ad.fh.g.k.promoted': ['转正', 'Everyone’s now'], 'ad.fh.g.k.withdrawn': ['撤回', 'Taken back'], 'ad.fh.g.k.held': ['扣下', 'Held'],
  'ad.fh.g.top_wishes': ['想要的功能前 5 条', 'The 5 most wanted'], 'ad.fh.g.fixes_new': ['改进单这周新多出来的', 'New on the list this week'], 'ad.fh.g.check': ['体检', 'The check'],
  // 每周一体检 (ZS78, 效果图 10)
  'ad.fh.wk.title': ['每周一体检', 'The weekly check'], 'ad.fh.wk.run': ['立刻体检一次', 'Check now'],
  'ad.fh.wk.hint': ['每周一马尼拉时间 04:00 自动跑：本地搜索跑一遍代码里的测试句和活的测试句，模型评测也自动跑一次（花的钱记在评测里，不占每天的预算），和上周比（只比两周都有的句子）。任何一项差 2 个点以上，或者上周对的这周有 5 句以上不对了，自动学就先停一停：已经学会的照常用，夜里不学新的，等平台点“看过了，继续学”。',
    'Each Monday at 04:00 Manila: the server’s search on the code’s test sentences and the live ones, and the model’s evaluation by itself (its cost the evaluation’s, not the day’s budget), against the week before. Two points worse in anything, or five that were right and are not, and the learning stops for a while: what it learned stays in use, nothing new is learned by night, until the platform says to go on.'],
  'ad.fh.wk.none': ['还没体检过。', 'Not checked yet.'],
  'ad.fh.wk.when': ['{d} 那一周（{at}）', 'The week of {d} ({at})'], 'ad.fh.wk.n': ['· {n} 句测试句', '· {n} test sentences'],
  'ad.fh.wk.now': ['这周', 'This week'], 'ad.fh.wk.before': ['上周', 'The week before'],
  'ad.fh.wk.k.top1': ['本地搜索第一条就对', 'Search: the first right'], 'ad.fh.wk.k.top3': ['本地搜索前 3 条里有', 'Search: in the first three'],
  'ad.fh.wk.k.model_right': ['模型答对（含选项里有）', 'Model right (or among its choices)'], 'ad.fh.wk.k.model_wrong': ['模型答错', 'Model wrong'],
  'ad.fh.wk.model_why.no_model': ['现在不问模型，模型评测没跑。', 'No model is asked now: no evaluation.'],
  'ad.fh.wk.new': ['· 新加的 {n} 句不拿来比，其中 {k} 句搜得到', '· {n} added since are not compared, {k} of them found'],
  'ad.fh.wk.model_failed': ['模型有 {n} 句没答上来（出错），不算对也不算错。', 'The model gave no answer to {n} (errors): neither right nor wrong.'],
  'ad.fh.wk.model_why.running': ['体检时已经有一次评测在跑，等它跑完会自动再跑。', 'Another evaluation was running: it runs by itself after that.'],
  'ad.fh.wk.model_why.stopped': ['模型评测跑到一半被重启打断了，会自动再跑（一周最多 3 次）。', 'The evaluation was cut off by a restart: it runs again by itself (three times a week at most).'],
  'ad.fh.wk.model_why.errors': ['模型评测有五分之一以上没答上来（多半是模型服务出故障），这次不算；过一小时自动再跑（一周最多 3 次）。', 'More than one in five got no answer (the model’s service was down, most likely), so it does not count: it runs again in an hour (three times a week at most).'],
  'ad.fh.wk.model_why.failed': ['模型评测没跑完，会自动再跑（一周最多 3 次）。', 'The evaluation did not finish: it runs again by itself (three times a week at most).'],
  'ad.fh.wk.first': ['第一次体检，下周开始和上周比。', 'The first check: compared from next week.'],
  'ad.fh.wk.fine': ['和上周比没有变差。', 'No worse than the week before.'], 'ad.fh.wk.fine_short': ['没有变差', 'No worse'],
  'ad.fh.wk.worse': ['比上周差：{w}', 'Worse than the week before: {w}'],
  'ad.fh.wk.w.top1': ['本地搜索第一条就对的少了', 'fewer first right'], 'ad.fh.wk.w.top3': ['本地搜索前 3 条里有的少了', 'fewer in the first three'],
  'ad.fh.wk.w.lost': ['上周搜得到的有 5 句以上搜不到了', 'five or more found before are not'],
  'ad.fh.wk.w.model_right': ['模型答对的少了', 'the model right less often'], 'ad.fh.wk.w.model_wrong': ['模型答错的多了', 'the model wrong more often'],
  'ad.fh.wk.w.model_lost': ['上周模型答对的有 5 句以上答错了', 'five or more the model had right are not'],
  'ad.fh.wk.frozen': ['自动学先停一停了：{w}。已经学会的照常用，夜里不学新的。看看下面体检里是哪几句。', 'The learning stopped for a while: {w}. What it learned stays in use; nothing new is learned by night. See which sentences in the check below.'],
  'ad.fh.wk.frozen_any': ['自动学先停一停了。已经学会的照常用，夜里不学新的。', 'The learning stopped for a while. What it learned stays in use; nothing new is learned by night.'],
  'ad.fh.wk.resume': ['看过了，继续学', 'Seen it, go on learning'],
  'ad.fh.wk.lost': ['上周搜得到、这周搜不到的（{n} 句）', 'Found the week before, not now ({n})'],
  'ad.fh.wk.want': ['应该是：{w}', 'Should be: {w}'], 'ad.fh.wk.top': ['· 现在前 3 条：{w}', '· the first three now: {w}'],
  'ad.fh.wk.no_culprit': ['不是这周学到的东西让它变的（可能是目录或平台补的改了）。', 'Nothing learned since did it (the catalog or the platform’s words may have changed).'],
  'ad.fh.wk.culprit': ['没有这一样就又搜得到：{k}「{p}」→ {e}', 'Found again without: {k} “{p}” → {e}'],
  'ad.fh.wk.withdraw_q': ['撤回「{p}」？撤回以后 90 天不再自动学。', 'Withdraw “{p}”? It is not learned again for 90 days.'],
  // 给开发的改进单 (ZS64)
  'ad.fh.fx.title': ['给开发的改进单', 'For the people who write the code'],
  'ad.fh.fx.hint': ['每周一自动生成：带路断了、按钮不在那（7 天至少 3 个人）、最难找的前 10 条、该抄进测试集的测试句、想要的功能前 10 条。可以复制成一段话交给写代码的人（或贴进 Claude、codex 的对话）；改好了的下周还在出就重新列出来，忽略的不再列。',
    'Made each Monday: ways that broke and buttons not there (3 people in 7 days at least), the 10 hardest to find, the live sentences to copy into the test set, the 10 most wanted. Copy it as one text for the people who write the code (or a Claude or codex conversation); one done that comes again next week is listed again, one ignored is not.'],
  'ad.fh.fx.copy': ['复制成一段话', 'Copy as text'], 'ad.fh.fx.copied': ['已复制 {n} 条', '{n} copied'],
  'ad.fh.fx.not_copied': ['浏览器不让复制，{n} 条都在下面的框里，请自己选中复制', 'The browser would not copy them: all {n} are in the box below, to copy by hand'],
  'ad.fh.fx.empty': ['现在没有要改的。', 'Nothing to change now.'],
  'ad.fh.fx.k.broken_step': ['带路断了', 'Ways that broke'], 'ad.fh.fx.k.no_button': ['按钮不在那', 'Button not there'], 'ad.fh.fx.k.hard': ['最难找', 'Hardest to find'],
  'ad.fh.fx.k.test': ['测试句', 'Test sentences'], 'ad.fh.fx.k.wish': ['想要的功能', 'Wanted'],
  'ad.fh.fx.k_hint.broken_step': ['目录的位置和页面对不上了，或者手机上藏起来了：改目录或页面', 'The catalog’s place and the page differ, or it hides on phones: mend the catalog or the page'],
  'ad.fh.fx.k_hint.no_button': ['按钮改名或挪了没同步目录', 'A button renamed or moved, the catalog not with it'],
  'ad.fh.fx.k_hint.hard': ['改界面：按钮挪个地方、改个名字', 'Mend the screen: move or rename the button'],
  'ad.fh.fx.k_hint.test': ['抄进 internal/help/testdata/questions.json，CI 就管住了', 'Copy into internal/help/testdata/questions.json, and CI keeps them'],
  'ad.fh.fx.k_hint.wish': ['排开发', 'Plan them'],
  'ad.fh.fx.people': ['{n} 人', '{n} people'], 'ad.fh.fx.week': ['{d} 那周', 'Week of {d}'], 'ad.fh.fx.again': ['又出现了', 'Again'],
  'ad.fh.fx.done': ['改好了', 'Done'], 'ad.fh.fx.ignored': ['忽略', 'Ignore'], 'ad.fh.fx.handled': ['处理过的（{n}）', 'Handled ({n})'],
  'ad.fh.fx.st.done': ['改好了', 'Done'], 'ad.fh.fx.st.ignored': ['忽略', 'Ignored'], 'ad.fh.fx.st.new': ['没改', 'Open'],
  // 想要的功能 (ZS63, 效果图 07)
  'ad.fh.wi.title': ['想要的功能', 'What people want'],
  'ad.fh.wi.hint': ['大家在找、系统里确实没有的：一组问题至少 3 个人、2 个商户问过，谁都没找到过，客服也没标过答案（或者客服标了“系统没有”）。小河马回答这组问题时会多说一句“已经帮你记下了”。',
    'What people look for and the app does not have: a group asked by at least 3 people of 2 merchants that nobody found anything for and the support marked no answer to (or marked “no such feature”). The hippo tells those who ask it that it was noted.'],
  'ad.fh.wi.empty': ['还没有。', 'Nothing yet.'],
  'ad.fh.wi.what': ['问法', 'Asked as'], 'ad.fh.wi.people': ['人', 'People'], 'ad.fh.wi.stores': ['商户', 'Merchants'], 'ad.fh.wi.devices': ['设备', 'Devices'],
  'ad.fh.wi.where': ['端 · 问的页面', 'Side · page asked on'], 'ad.fh.wi.when': ['第一次 · 最近', 'First · last'], 'ad.fh.wi.act': ['处理', 'Done'],
  'ad.fh.wi.st.new': ['新的', 'New'], 'ad.fh.wi.st.none_card': ['记成“没有”', 'Marked “not there”'], 'ad.fh.wi.st.planned': ['排进开发', 'Planned'], 'ad.fh.wi.st.ignored': ['忽略', 'Ignored'],
  'ad.fh.wi.none': ['记成“没有”', 'Mark “not there”'], 'ad.fh.wi.planned': ['排进开发', 'Plan it'], 'ad.fh.wi.ignored': ['忽略', 'Ignore'], 'ad.fh.wi.new': ['恢复', 'Undo'],
  'ad.fh.wi.none_q': ['会写一张“没有”卡：问到的人看到这个标题和“现在还没有这个功能，已经帮你记下了”。这一端的人都看得到，标题里别写店名、人名和电话。', 'A “not there” card: those who ask see this title and “The app can’t do this yet. It has been noted.” Everybody of that side can read it: no store’s or person’s name and no phone number in the title.'],
  'ad.fh.wi.none_t': ['“没有”卡的标题（中文）', 'The card’s title (in Chinese)'], 'ad.fh.wi.none_ok': ['写这张卡', 'Write the card'],
  'ad.fh.wi.card': ['“没有”卡：{t}', '“Not there” card: {t}'], 'ad.fh.wi.support': ['客服标了“系统没有”', 'The support marked “no such feature”'],
  'ad.fh.wi.by': ['{u} 处理', 'by {u}'],
  // a helper question taken to the platform's support (ZS55)
  'ad.fh.sp.answer': ['答案是…', 'The answer is…'], 'ad.fh.sp.change': ['改答案', 'Change the answer'],
  'ad.fh.sp.find': ['搜功能，选 1–3 条', 'Search, pick 1–3'], 'ad.fh.sp.drop': ['去掉', 'Remove'],
  'ad.fh.sp.save': ['就是这些', 'These'], 'ad.fh.sp.none_btn': ['系统没有这个功能', 'The system has no such feature'],
  'ad.fh.sp.bug_btn': ['是故障', 'It is a fault'], 'ad.fh.sp.clear': ['清除', 'Clear'],
  'ad.fh.sp.is': ['客服标的答案：{e}', 'Support’s answer: {e}'], 'ad.fh.sp.none': ['客服标：系统没有这个功能', 'Support: the system has no such feature'],
  'ad.fh.sp.bug': ['客服标：是故障', 'Support: it is a fault'],
  'ad.fh.sp.hint': ['回复里的链接是「{e}」，是这条吗？', 'The link in the reply is “{e}”. This one?'],
  'ad.fh.sp.wrong': ['👎 原因：{w}', '👎: {w}'],
  'ad.fh.w.not_this': ['不是这个', 'Not this'], 'ad.fh.w.no_button': ['按钮不在那', 'The button is not there'],
  'ad.fh.w.unclear': ['看了还是不会', 'Still unclear'], 'ad.fh.w.other': ['别的', 'Something else'],
  'ad.fh.sp.taught_yes': ['后来自己找到「{e}」，说“是”', 'Found “{e}” after, said yes'],
  'ad.fh.sp.taught_no': ['后来去了「{e}」，说“不是”', 'Went to “{e}” after, said no'],
  'ad.fh.sp.taught_seen': ['后来去了「{e}」，没回答', 'Went to “{e}” after, no answer'],
  'ad.fh.d1': ['今天', 'Today'], 'ad.fh.d7': ['7 天', '7 days'], 'ad.fh.d30': ['30 天', '30 days'],
  'ad.fh.all_sides': ['所有端', 'Every side'],
  'ad.fh.side.customer': ['顾客端', 'Customers'], 'ad.fh.side.merchant': ['商家后台', 'Back office'], 'ad.fh.side.hq': ['总部', 'Head office'], 'ad.fh.side.work': ['工作台', 'Workbench'],
  'ad.fh.side.admin': ['平台后台', 'Platform'],
  'ad.fh.model_off': ['问模型关着：现在只按关键词在目录里找。', 'Asking the model is off: the helper only searches the catalog by words.'],
  'ad.fh.tips_off': ['小河马的提示关着。', 'The hippo’s tips are off.'],
  // 概况
  'ad.fh.c.asks': ['提问', 'Questions'], 'ad.fh.c.sure': ['直接打开', 'Opened at once'], 'ad.fh.c.model': ['问了模型', 'Model answered'],
  'ad.fh.c.card': ['试用的答案', 'An answer in trial'],
  'ad.fh.c.local': ['只按关键词', 'Words only'], 'ad.fh.c.none': ['没找到', 'Nothing found'], 'ad.fh.c.found': ['找到率', 'Found'],
  'ad.fh.c.clicked': ['点了带我去', 'Took me there'], 'ad.fh.c.support': ['转人工', 'To a person'], 'ad.fh.c.votes': ['👍 / 👎', '👍 / 👎'],
  'ad.fh.c.cost': ['模型花费', 'Model cost'], 'ad.fh.c.budget': ['每天预算 ${v}', 'Budget ${v} a day'],
  'ad.fh.found_hint': ['找到率 = 点了“带我去”并且走到了那一步的提问 ÷ 全部提问', 'Found = questions whose “Take me there” reached its step ÷ all questions'],
  'ad.fh.by_side': ['按端', 'By side'], 'ad.fh.by_lang': ['按语言', 'By language'], 'ad.fh.why': ['没问模型的原因', 'Why the model was not asked'],
  'ad.fh.why.off': ['关着或没有能用的线路', 'Off, or no line may take it'], 'ad.fh.why.limit': ['到了每人每天上限', 'Daily limit reached'],
  'ad.fh.why.budget': ['平台今天的预算用完', 'Today’s budget used up'], 'ad.fh.why.failed': ['模型出错或超时', 'The model failed or timed out'],
  'ad.fh.why.dropped': ['回答不合格被丢掉', 'Its answer was dropped by the checks'],
  'ad.fh.nothing': ['这段时间还没有提问', 'No questions in these days'],
  // 没找到的问题
  'ad.fh.m.sub': ['模型没找到、被点 👎、转了人工、或者显示的结果一个都没点的提问（已打码），相似的合在一起，问得多的在前。处理过的不再显示；问句 30 天后清空。',
    'Questions the model found nothing for, got a 👎, went to a person, or whose results nobody pressed (veiled), the alike together, the most asked first. Those dealt with go; the words are cleared after 30 days.'],
  'ad.fh.m.n': ['{n} 次 · {p} 人', '{n} times · {p} people'],
  'ad.fh.m.why.none': ['模型没找到', 'Model found nothing'], 'ad.fh.m.why.down': ['👎', '👎'], 'ad.fh.m.why.support': ['转了人工', 'To a person'], 'ad.fh.m.why.unclicked': ['没点结果', 'Nothing pressed'],
  'ad.fh.m.pages': ['在哪问的', 'Asked on'], 'ad.fh.m.gave': ['助手给了', 'The helper gave'], 'ad.fh.m.also': ['也有人这样问', 'Also asked as'], 'ad.fh.m.notes': ['哪里不对', 'What was wrong'],
  'ad.fh.m.word': ['加成同义词', 'Add as a word'], 'ad.fh.m.answer': ['写一条答案', 'Write an answer'], 'ad.fh.m.none': ['记成“没有”', 'Mark as “not there”'],
  'ad.fh.m.ignore': ['忽略', 'Ignore'], 'ad.fh.m.ignored': ['已忽略 {n} 条', '{n} ignored'],
  'ad.fh.m.empty': ['没有没找到的问题', 'Nothing left unfound'],
  // 最难找的地方
  'ad.fh.h.sub': ['大家要问才找到的目录条目（模型给的第一张卡，或者搜到直接打开的那条），按问的人数排。排在前面的，多半是按钮或页面放得不好，给改界面参考。',
    'The catalog’s entries people had to ask for (the model’s first card, or the hit opened at once), by how many people asked. Those on top likely have a button or page in a poor place.'],
  'ad.fh.h.entry': ['条目', 'Entry'], 'ad.fh.h.people': ['问的人', 'People'], 'ad.fh.h.asks': ['次数', 'Times'],
  'ad.fh.h.how': ['大家是怎么问的', 'How people asked'], 'ad.fh.h.gone': ['问句已过 30 天清空', 'The words are cleared after 30 days'],
  'ad.fh.kind.page': ['页面', 'Page'], 'ad.fh.kind.place': ['位置', 'Place'], 'ad.fh.kind.howto': ['做法', 'How-to'], 'ad.fh.kind.faq': ['问答', 'Q&A'], 'ad.fh.kind.none': ['没有', 'Not there'],
  // 同义词和答案
  'ad.fh.a.sub': ['平台只能补叫法和写好的答案，页面和步骤跟着代码改（ZS28）。改了以后各人的浏览器半小时内拿到。',
    'The platform adds only words and written answers; pages and steps change with the code (ZS28). Browsers get the changes within half an hour.'],
  'ad.fh.a.cards': ['写好的答案和“没有”', 'Written answers and “not there”'], 'ad.fh.a.words': ['平台补的同义词', 'The platform’s words'],
  'ad.fh.a.new': ['写一条', 'Write one'], 'ad.fh.a.kind.answer': ['答案', 'Answer'], 'ad.fh.a.kind.none': ['没有', 'Not there'],
  'ad.fh.a.kind_hint.answer': ['一句话说明，下面列出指向的目录条目（最多 5 条）', 'A sentence, then the catalog entries it points to (at most 5)'],
  'ad.fh.a.kind_hint.none': ['常被问但系统没有的：写一句“现在没有这个功能”', 'Often asked for and not in the system: say so in a sentence'],
  'ad.fh.a.title': ['标题（问题）', 'Title (the question)'], 'ad.fh.a.say': ['回答', 'Answer'], 'ad.fh.a.more_langs': ['其他语言（空着的保存时自动翻译）', 'Other languages (empty ones are translated on saving)'],
  'ad.fh.a.words_box': ['大家的叫法（一行一个或用逗号分开）', 'What people call it (one a line, or apart by commas)'],
  'ad.fh.a.related': ['指向', 'Points to'], 'ad.fh.a.find': ['搜目录条目…', 'Search the catalog…'], 'ad.fh.a.kinds': ['只给这几种店（不选是都给）', 'Only these kinds of store (none: all)'],
  'ad.fh.a.asked': ['30 天里用到 {n} 次', 'Used {n} times in 30 days'], 'ad.fh.a.by': ['{by} · {at}', '{by} · {at}'],
  'ad.fh.a.delete_q': ['删掉这一条？', 'Delete this one?'], 'ad.fh.a.saved': ['已保存', 'Saved'],
  'ad.fh.a.word': ['叫法', 'Word'], 'ad.fh.a.lang': ['语言', 'Language'], 'ad.fh.a.entry': ['指向的条目', 'Entry'],
  'ad.fh.a.add_word': ['加同义词', 'Add a word'], 'ad.fh.a.no_cards': ['还没有', 'None yet'], 'ad.fh.a.no_words': ['还没有', 'None yet'],
  'ad.fh.a.from_miss': ['来自“没找到的问题”的 {n} 条提问，保存后不再显示在那里', 'From {n} questions of “Not found”; they leave that list once saved'],
  'ad.fh.kinds.goods': ['商品', 'Goods'], 'ad.fh.kinds.services': ['服务', 'Services'], 'ad.fh.kinds.parcel': ['集运', 'Parcels'], 'ad.fh.kinds.home': ['上门', 'Home visits'],
  'ad.fh.kinds.classes': ['课程', 'Classes'], 'ad.fh.kinds.tables': ['计时场地', 'Timed spaces'], 'ad.fh.kinds.hire': ['招人', 'Hiring'], 'ad.fh.kinds.nohire': ['不招人', 'Not hiring'],
  // 设置
  'ad.fh.s.on': ['哪些端有功能助手', 'Where the helper is'], 'ad.fh.s.on_hint': ['关掉的端不出按钮，也一个字节都不下载；每个人还能自己关', 'A side switched off shows no button and loads nothing; each person may also close it'],
  'ad.fh.s.merchant_hint': ['总部跟着商家后台', 'The head office goes with the back office'],
  'ad.fh.s.model': ['问模型', 'Ask the model'], 'ad.fh.s.model_hint': ['关了就只按关键词在目录里找。用哪个模型在“消息助手 → 模型分工”里配', 'Off: the helper only searches by words. The model is chosen on 消息助手 → models'],
  'ad.fh.s.look': ['默认样子', 'Default look'], 'ad.fh.s.look.pet': ['小河马', 'The hippo'], 'ad.fh.s.look.plain': ['简洁按钮', 'A plain button'],
  'ad.fh.s.look_hint': ['自己选过的人不变', 'Those who chose keep theirs'],
  'ad.fh.s.limits': ['每天问模型的上限（ZS24）', 'Model questions a day (ZS24)'],
  'ad.fh.s.limits_hint': ['到了上限只用本地搜索。访客按设备算，同一个网络地址最多 4 台设备的量', 'Past the limit only the local search. Visitors by device, at most 4 devices’ worth from one address'],
  'ad.fh.s.l.visitor': ['访客', 'Visitor'], 'ad.fh.s.l.customer': ['顾客', 'Customer'], 'ad.fh.s.l.staff': ['员工', 'Staff member'], 'ad.fh.s.l.store': ['每家门店合计', 'Each store, all its staff'],
  'ad.fh.s.budget': ['平台每天预算（美元）', 'Platform’s budget a day (USD)'], 'ad.fh.s.budget_hint': ['用完了今天只用本地搜索；到八成提醒一次', 'Used up: only the local search today; a note at 80%'],
  'ad.fh.s.none': ['设置没读出来，先不能改', 'The settings did not come, so they cannot be changed yet'],
  'ad.fh.s.saved': ['已保存，各人的浏览器半小时内拿到', 'Saved; browsers get it within half an hour'],
  // 提示
  'ad.fh.t.on': ['小河马的提示', 'The hippo’s tips'], 'ad.fh.t.on_hint': ['页面上停下来时偶尔说一句有用的（不推销、不报金额）；每个人还能自己设成安静', 'A useful line now and then when someone stops (no selling, no amounts); each person may set it quiet'],
  'ad.fh.t.limits': ['多久没动算停下、两句隔多久、一天几句', 'Stopped after, between two, a day'],
  'ad.fh.t.idle': ['停下多少秒', 'Seconds still'], 'ad.fh.t.gap': ['两句至少隔几分钟', 'Minutes between'], 'ad.fh.t.day': ['一天最多几句', 'A day at most'],
  'ad.fh.t.col.customer': ['顾客端', 'Customers'], 'ad.fh.t.col.back': ['商家后台和总部', 'Back office and head office'], 'ad.fh.t.col.work': ['工作台', 'Workbench'],
  'ad.fh.t.rules': ['一条提示显示超过 {n} 次、没理的超过 {p}，自动暂停（ZS47），标红等人改；恢复以后从那天重新数。只算登录的人报的。',
    'A tip shown over {n} times and heard by nobody over {p} of them pauses itself (ZS47) and shows red; once let go it is counted from that day. Only signed-in people count.'],
  'ad.fh.t.text': ['提示', 'Tip'], 'ad.fh.t.page': ['哪一页', 'Page'], 'ad.fh.t.any_page': ['哪页都行', 'Any page'],
  'ad.fh.t.shown': ['显示', 'Shown'], 'ad.fh.t.clicked': ['点了', 'Pressed'], 'ad.fh.t.ok': ['知道了', 'Got it'], 'ad.fh.t.ignored': ['没理', 'Ignored'],
  'ad.fh.t.never': ['别再说', 'Never again'], 'ad.fh.t.quieted': ['让人安静了', 'Made quiet'], 'ad.fh.t.rate': ['没理率', 'Ignored'],
  'ad.fh.t.auto': ['自动暂停', 'Paused itself'], 'ad.fh.t.paused': ['暂停了', 'Paused'], 'ad.fh.t.saying': ['在说', 'On'],
  'ad.fh.t.pause': ['暂停', 'Pause'], 'ad.fh.t.resume': ['恢复', 'Let go'],
  'ad.fh.t.kind.todo': ['没办完的事', 'To do'], 'ad.fh.t.kind.trick': ['小技巧', 'Trick'], 'ad.fh.t.kind.news': ['新功能', 'New'],
  'ad.fh.t.goes': ['带去：{v}', 'Leads to: {v}'],
  // the platform's own tips and the holiday calendar (§12.9, 第四批下)
  'ad.fh.o.new': ['写一条提示', 'Write a tip'], 'ad.fh.o.own': ['平台写的', 'Platform’s'], 'ad.fh.o.until': ['说到 {d}', 'Until {d}'],
  'ad.fh.o.form': ['平台自己的提示', 'The platform’s own tip'],
  'ad.fh.o.hint': ['只能挑这一端现成的页面、条件和目录条目；不推销、不报金额。中文最多 40 个字，其他语言空着的保存时自动翻译（配了翻译服务），存好了再看一眼。',
    'Pick a page, conditions and an entry the side has; no selling, no amounts. At most 40 characters in Chinese; empty languages are translated on save (with a translation service): look them over after.'],
  'ad.fh.o.side': ['哪一端', 'Side'], 'ad.fh.o.kind': ['种类', 'Kind'],
  'ad.fh.o.kind_hint.trick': ['这一页的小技巧：人在页面上停下来时说', 'A trick of the page: said when someone stops on it'],
  'ad.fh.o.kind_hint.news': ['新功能公告：从上线那天起 60 天算新功能，每周最多说一次，面板“新功能”一栏照样看得到', 'News: new for 60 days from its day, said once a week at most, and listed in the panel’s What’s new'],
  'ad.fh.o.page': ['在哪一页说', 'Said on'], 'ad.fh.o.if': ['都要满足', 'Only when'], 'ad.fh.o.unless': ['有一条就不说', 'Not when'],
  'ad.fh.o.text': ['说什么', 'What it says'], 'ad.fh.o.go': ['带我去 / 看看在哪 指向', '带我去 / 看看在哪 lead to'], 'ad.fh.o.no_go': ['不带按钮', 'No button'],
  'ad.fh.o.kinds': ['只给这几种店（不选是都给）', 'Only these stores (none: all)'],
  'ad.fh.o.from': ['从哪天起', 'From'], 'ad.fh.o.from_news': ['上线日期', 'Launch day'], 'ad.fh.o.to': ['说到哪天（可空）', 'Until (may be empty)'],
  'ad.fh.o.count': ['{n}/40 字', '{n}/40'],
  'ad.fh.cond.desktop': ['电脑（宽屏、鼠标）', 'A computer (wide, a mouse)'], 'ad.fh.cond.phone': ['手机（窄屏）', 'A phone (narrow)'],
  'ad.fh.cond.installed': ['从主屏幕打开的', 'Opened from the home screen'], 'ad.fh.cond.push': ['开了消息提醒', 'Notifications on'],
  'ad.fh.cond.signed_in': ['登录了', 'Signed in'], 'ad.fh.cond.has:orders': ['下过单', 'Has ordered'], 'ad.fh.cond.used:menu_import': ['这家店批量导入过商品', 'The store imported items'],
  'ad.fh.h.open': ['节日日历', 'Holiday calendar'],
  'ad.fh.h.hint': ['节日当天小河马戴上帽子，第一次停下时问候一句（不带链接、不算当天的句数）。按国家：后台按店铺所在国家，顾客端按顾客所在的地方；不填国家是所有国家。',
    'On the day the hippo wears its hat and greets at the first stop (no link, not one of the day’s). By country: the store’s in the back office, where the customer is on the customer side; no countries: everywhere.'],
  'ad.fh.h.next': ['下一次', 'Next'], 'ad.fh.h.days': ['日子', 'Days'], 'ad.fh.h.hat': ['帽子', 'Hat'], 'ad.fh.h.greet': ['问候', 'Greeting'],
  'ad.fh.h.countries': ['国家（两个字母，逗号隔开）', 'Countries (two letters, commas)'], 'ad.fh.h.everywhere': ['所有国家', 'Everywhere'],
  'ad.fh.h.file': ['代码里带的', 'Built in'], 'ad.fh.h.own': ['平台加的', 'Platform’s'], 'ad.fh.h.off': ['关了', 'Off'], 'ad.fh.h.on': ['开着', 'On'],
  'ad.fh.h.turn_off': ['关掉', 'Turn off'], 'ad.fh.h.turn_on': ['打开', 'Turn on'], 'ad.fh.h.as_file': ['照代码里的（{v}）', 'As built in ({v})'],
  'ad.fh.h.changed': ['改过国家', 'Countries changed'], 'ad.fh.h.past': ['都过了', 'All past'],
  'ad.fh.h.new': ['加一个节日', 'Add a holiday'], 'ad.fh.h.days_hint': ['每年同一天写 MM-DD（12-25），农历这种每年不同的写日期（2027-02-06），逗号隔开', 'Every year MM-DD (12-25); ones that move as dates (2027-02-06); commas between'],
  'ad.fh.h.hat.santa': ['圣诞帽', 'Santa hat'], 'ad.fh.h.hat.party': ['派对帽', 'Party hat'],
})

// copyText: to the clipboard; false where the browser does not let it, or
// has none (a page opened by http on the local network: review 1184f67 F31-19)
export const copyText = async (s: string) => {
  try { await navigator.clipboard.writeText(s); return true } catch { return false }
}
