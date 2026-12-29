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
  asks: number; sure: number; model: number; local: number; none: number; choose: number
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
}
export interface Taught extends Ref { people: number; strong: number; mid: number; weak: number; against: number }
// 成长 (docs/HELPER_GROW_DESIGN.md §12)
export interface GrowWeek {
  week: string; asks: number; sure: number; found: number; model: number; missed: number
  taught_yes: number; taught_no: number; taught_seen: number; wrong: number; support: number
  picks: number; unpicked: number; walks: number; walk_done: number; walk_missing: number; cost_usd: number | null
}
export interface GrowRef { side: Side; entry: string; title: string; anchor?: string; n: number; people: number }
export interface Grow {
  weeks: GrowWeek[]; ended: Record<string, number>; wrong: Record<string, number>; taught: Record<string, number>
  broken: GrowRef[]; no_button: GrowRef[]; since: string | null; learning: boolean
}
export interface Hard {
  side: Side; entry: string; title: string; where: string; kind: string
  asks: number; people: number; clicked: number; found: number; down: number; support: number
}
export interface Word { id: number; side: Side; entry: string; title: string; lang: string; word: string; by: string; created_at: string }
export interface Card {
  id: number; entry_id: string; side: Side; kind: 'answer' | 'none'
  title: Record<string, string>; say: Record<string, string>; words: Record<string, string[]>
  related: Ref[]; kinds: string[]; by: string; asked: number; created_at: string; updated_at: string
}
export interface Pick { id: string; kind: string; title: string; where: string }
export interface Added { words: Word[]; cards: Card[]; kinds: string[]; langs: string[]; entries: Pick[] }
export interface TipRow {
  id: string; side: Side; page: string; kind: string; text: string; go: string; go_title: string; from: string
  shown: number; clicked: number; ok: number; ignored: number; never: number; quieted: number
  paused: boolean; auto: boolean; paused_at?: string; paused_by?: string
  // the platform wrote it (n: its number), said until that day
  own: boolean; n?: number; until?: string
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

export { ASK_DEFAULT, ASK_KEYS, TIP_DEFAULT, TIP_KEYS, askLimits, askLimitsText, asTestLines, pct, tipLimits, tipLimitsText, wordsOf } from './helperLimits'
export type { AskLimits, TipLimits } from './helperLimits'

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
  'ad.fh.g.keeping': ['现在只记不学：小河马在攒大家查完之后做了什么（点了哪条、带路走到哪、后来自己找到的、👎 的原因、客服标的答案），还不会自己改叫法和答案。攒够两周后下一批才开始学。',
    'Keeping, not learning yet: the hippo keeps what people did after looking something up (what they pressed, where 带我去 ended, what they found on their own, why 👎, the support’s answers). It changes no words or answers by itself yet; the next batch learns, after two weeks of this.'],
  'ad.fh.g.learning': ['小河马在按这些记录学叫法和先后。', 'The hippo learns words and order from these.'],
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
