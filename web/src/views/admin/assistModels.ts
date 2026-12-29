// The message assistant's models and the debug page (docs/MESSAGE_ASSISTANT_COST_DESIGN.md §5):
// which model does each step, the prices typed for models that are not Claude,
// and comparing sets of models on the same conversations. [zh, en] only.
import { del, get, post, put } from '../../api'
import { extend, t } from '../../i18n'
import type { AssistCard } from '../../chat'

extend({
  'aa.tab.models': ['模型分工', 'Models'], 'aa.tab.debug': ['调试', 'Debug'],

  // ---- the models tab ----
  'am.sub': ['每一步用什么模型由管理员自由选，保存就生效，改错了能回到上一版。不管选哪个模型，代码的金额核对、承诺拦截都照跑。',
    'Choose the model of every step freely; a save is in use at once and can be undone. Whatever the models, the code’s money and promise checks run the same.'],
  'am.steps': ['每一步谁来做', 'Who does each step'], 'am.week': ['本周 · 全平台 {n} 次调用', 'This week · {n} calls on the platform'],
  'am.to_debug': ['去调试页比一比', 'Compare on the debug page'], 'am.save': ['保存', 'Save'], 'am.saved': ['已保存，第 {v} 版现在生效', 'Saved: version {v} is in use'],
  'am.note_ph': ['这次改了什么（选填）', 'What changed (optional)'],
  'am.c.step': ['步骤', 'Step'], 'am.c.model': ['模型', 'Model'], 'am.c.effort': ['思考', 'Thinking'], 'am.c.max': ['最多输出', 'Longest answer'],
  'am.c.when': ['什么时候跑', 'Runs'], 'am.c.compared': ['比过没有', 'Compared'], 'am.c.calls': ['本周次数', 'Calls this week'], 'am.c.cost': ['本周花费', 'Cost this week'],
  'am.s.gate': ['① 代码先挡', '① The code first'], 'am.s.gate_d': ['谢谢、好的、一律交接的话', 'Thanks, OK, what always goes to the staff'],
  'am.s.route': ['② 听懂顾客', '② Understanding'], 'am.s.route_d': ['要什么、查什么、难不难', 'What is asked, what to look up, how hard'],
  'am.s.lookup': ['③ 查资料', '③ Looking up'], 'am.s.lookup_d': ['商品、订单、问答', 'Products, orders, FAQ'],
  'am.s.tiers': ['④ 回复分几档', '④ Reply tiers'], 'am.tiers.1': ['不分档', 'One'], 'am.tiers.2': ['两档', 'Two'], 'am.tiers.3': ['三档', 'Three'],
  'am.s.reply_s': ['回复 · 简单', 'Reply · simple'], 'am.s.reply_s_d': ['问答里有现成答案、营业时间', 'A FAQ answers it, opening hours'],
  'am.s.reply_m': ['回复 · 一般', 'Reply · normal'], 'am.s.reply_m_d': ['问商品、活动、预订', 'Products, offers, bookings'],
  'am.s.reply_m1': ['回复顾客', 'Reply'], 'am.s.reply_m1_d': ['不分档：每句回复都用它', 'One tier: every reply'],
  'am.s.reply_l': ['回复 · 难', 'Reply · hard'], 'am.s.reply_l_d': ['不满意、催第二次、被纠正过', 'Upset, chasing, corrected'],
  'am.s.summary': ['需求总结', 'Summary'], 'am.s.summary_d': ['交给店员的卡片', 'The card for the staff'],
  'am.s.learn': ['学习和顾客记忆', 'Learning and memory'], 'am.s.trial': ['自动试答', 'Trial answers'], 'am.s.trial_same': ['跟回复同一档', 'As the reply'],
  'am.s.compress': ['知识库压缩、周报', 'Knowledge upkeep, weekly report'], 'am.s.judge': ['裁判', 'Judge'], 'am.s.judge_d': ['调试页一批对话打分', 'Scores the debug page’s sets'],
  'am.s.helper': ['功能助手', 'Feature helper'], 'am.s.helper_d': ['问一问：从功能目录里挑做法', 'Picks the how-tos for questions'],
  'am.s.helper_write': ['功能助手写答案', 'Feature helper: writing answers'], 'am.s.helper_write_d': ['夜里给大家常问的问题写答案卡那句话（每晚最多几张）', 'By night, the sentence of an answer card for questions many asked (a few a night)'],
  'am.code': ['代码', 'Code'], 'am.live': ['实时', 'Live'], 'am.night': ['夜里批量', 'At night, in a batch'], 'am.debug_only': ['调试时', 'When debugging'],
  'am.effort.': ['模型默认', 'Model’s own'], 'am.effort.low': ['低', 'Low'], 'am.effort.medium': ['中', 'Medium'], 'am.effort.high': ['高', 'High'],
  'am.compared_at': ['已比较 {d}', 'Compared {d}'], 'am.never': ['未比较', 'Not compared'],
  'am.pick.builtin': ['内置 · 官方价（每百万 token 输入 / 输出）', 'Built in · list price (per million tokens in / out)'],
  'am.pick.relay': ['中转站的模型 · {d} 测试连接时读到', 'The relay’s models · read {d}'], 'am.pick.relay_never': ['中转站的模型 · 还没读过', 'The relay’s models · not read yet'],
  'am.pick.read': ['重新读取', 'Read again'], 'am.pick.typed': ['手动输入', 'Type a name'], 'am.pick.typed_ph': ['填模型名，比如中转站列表里没有的…', 'A model name, such as one the list lacks…'],
  'am.pick.use': ['用这个', 'Use it'],
  'am.pick.openai': ['OpenAI 格式的模型不打缓存折扣、不能夜里批量。', 'An OpenAI-format model gets no cache discount and no night batches.'],
  'am.priced': ['已填价格', 'Priced'], 'am.unpriced': ['未估价', 'No price'],
  'am.history': ['改动记录', 'Changes'], 'am.history_now': ['现在是第 {v} 版', 'Version {v} is in use'], 'am.history_default': ['还没保存过，用的是默认分工', 'Never saved: the default is in use'],
  'am.ver': ['第 {v} 版', 'Version {v}'], 'am.current': ['现在', 'In use'], 'am.revert': ['回到这一版', 'Go back to it'],
  'am.revert_ask': ['回到第 {v} 版？会另存为最新一版。', 'Go back to version {v}? It is saved again as the newest.'],
  'am.reverted_from': ['（回到第 {v} 版）', '(back to version {v})'],
  'am.rules': ['升档规则', 'Tier rules'], 'am.rules_hint': ['分档时才用得到', 'Used with more than one tier'],
  'am.rule.faq_simple': ['问答里有现成答案 → 简单', 'A FAQ answers it → simple'],
  'am.rule.info_simple': ['只问营业时间、配送、起送 → 简单', 'Only hours, delivery, minimum → simple'],
  'am.rule.upset_hard': ['顾客不满意、投诉、催第二次 → 难', 'Upset, complaint, chasing again → hard'],
  'am.rule.multi_up': ['一条消息问了两件以上的事 → 升一档', 'Two or more things at once → one tier up'],
  'am.rule.repeat_up': ['同一句话又问一遍 → 升一档', 'The same question again → one tier up'],
  'am.rule.check_rewrite': ['检查不过 → 用上一档重写一次', 'Held back → written again one tier up'],
  'am.rule.usage_simple': ['店铺当天用量到 80% → 只用简单档', 'A store at 80% of today’s tokens → simple only'],
  'am.prices': ['模型价格', 'Model prices'], 'am.prices_hint': ['Claude 以外的模型自己填（美元 / 百万 token）', 'For models that are not Claude (USD per million tokens)'],
  'am.p.in': ['输入', 'In'], 'am.p.out': ['输出', 'Out'], 'am.p.cache': ['缓存读', 'Cache read'], 'am.p.add': ['+ 填一个模型的价格', '+ Price a model'],
  'am.p.missing': ['填价格', 'Price it'], 'am.p.missing_hint': ['不填就“未估价”', 'Otherwise “no price”'], 'am.p.saved': ['价格已保存', 'Prices saved'],
  'am.service_off': ['还没有接入模型服务：模型可以先选好，接好中转站后生效。', 'No model service yet: choose the models now, they work once the relay is set up.'],
  'am.batch.yes': ['中转站支持批量（半价）', 'The relay takes batches (half price)'], 'am.batch.no': ['中转站不支持批量：夜里的任务逐条跑，按全价', 'The relay takes no batches: night work runs one call at a time, at the full price'],
  'am.batch.': ['还不知道中转站支不支持批量：测试一次连接就知道', 'Not known whether the relay takes batches: test the connection'],

  // ---- the debug tab ----
  'dbg.sub': ['调试只在后台跑：不发给顾客、不学习、不写顾客记忆，也不占店铺的用量上限。花费算平台的，记在 Token 用量“调试”。',
    'Debugging runs in the back office only: nothing reaches a customer, nothing is learned, no store’s cap is used. The platform pays; usage shows under “Debug”.'],
  'dbg.mode.one': ['一条对话', 'One conversation'], 'dbg.mode.batch': ['一批对话', 'A set'], 'dbg.mode.history': ['历史记录', 'History'], 'dbg.mode.eval': ['评测集 · {n} 段', 'Evaluation set · {n}'],
  'dbg.kind': ['对象', 'For'], 'dbg.store': ['门店', 'Store'], 'dbg.pick_store': ['选门店…', 'Choose a store…'],
  'dbg.source': ['对话从哪来', 'Conversation'], 'dbg.src.typed': ['自己输入', 'Typed'], 'dbg.src.thread': ['真实会话', 'A real one'], 'dbg.src.eval': ['评测集', 'Evaluation set'],
  'dbg.add_line': ['+ 加一句', '+ Add a line'], 'dbg.from.customer': ['顾客', 'Customer'], 'dbg.from.assistant': ['助手', 'Assistant'], 'dbg.from.staff': ['店员', 'Staff'],
  'dbg.line_ph': ['顾客说…', 'The customer says…'], 'dbg.pick_thread': ['选一段最近的会话…', 'Choose a recent conversation…'], 'dbg.pick_eval': ['选一段评测对话…', 'Choose an evaluation case…'],
  'dbg.masked': ['电话、地址、订单号已遮', 'Phones, addresses and order numbers are masked'], 'dbg.upto': ['从这一条开始试', 'Answer from here'],
  'dbg.configs': ['比哪几种', 'Compare'], 'dbg.cfg_now': ['线上第 {v} 版', 'Version {v} in use'], 'dbg.cfg_default': ['线上默认', 'The default in use'],
  'dbg.base': ['基准', 'Baseline'], 'dbg.cfg_route': ['听懂', 'Understand'], 'dbg.cfg_reply': ['回复', 'Reply'],
  'dbg.add_cfg': ['+ 加一种（最多 4 种）', '+ Add one (4 at most)'], 'dbg.remove': ['去掉', 'Remove'],
  'dbg.blind': ['盲评', 'Blind'], 'dbg.blind_hint': ['先藏起模型名字，打完分再显示', 'Hide the models until rated'],
  'dbg.estimate': ['预计约 {c}', 'About {c}'], 'dbg.estimate_unpriced': ['（有模型未估价）', '(a model has no price)'],
  'dbg.run': ['开始比较', 'Compare'], 'dbg.running': ['比较中…', 'Comparing…'],
  'dbg.lookup': ['查到的资料', 'Looked up'], 'dbg.lookup_hint': ['代码查的，几种配置一样', 'By the code, the same for every set'], 'dbg.lookup_none': ['没查到资料', 'Nothing looked up'],
  'dbg.earlier': ['前面的小结', 'Earlier, summed up'],
  'dbg.lk.offers': ['活动 {n} 个', '{n} offers'], 'dbg.offer_kind.order_offer': ['全店活动', 'Store offer'], 'dbg.offer_kind.product_offer': ['商品活动', 'Product offer'],
  'dbg.offer_kind.coupon_to_claim': ['可领的券', 'Coupon to claim'], 'dbg.offer_kind.my_coupon': ['顾客的券', 'Customer\'s coupon'], 'dbg.offer_kind.top_up': ['充值送', 'Top-up'],
  'dbg.suggest': ['可主动提', 'May bring up'], 'dbg.not_now': ['不在时段', 'Not running now'], 'dbg.cards': ['卡片', 'Cards'], 'dbg.mentioned': ['主动提到了：{t}', 'Brought up: {t}'],
  'dbg.lk.products': ['查商品 {n} 个', '{n} products looked up'], 'dbg.lk.orders': ['查订单', 'orders looked up'], 'dbg.lk.faq': ['查问答', 'FAQ looked up'],
  'dbg.and': ['、', ', '], 'dbg.difficulty': ['难度：{d}', 'difficulty: {d}'],
  'dbg.diff.simple': ['简单', 'simple'], 'dbg.diff.normal': ['一般', 'normal'], 'dbg.diff.hard': ['难', 'hard'], 'dbg.fields': ['需求总结', 'The request'],
  'dbg.understood': ['听懂了什么', 'Understood'], 'dbg.route_bad': ['格式不对，按“一般”、查商品和问答处理', 'Malformed: handled as normal, products and FAQ looked up'],
  'dbg.reply': ['回复', 'Reply'], 'dbg.tier.s': ['简单档', 'simple'], 'dbg.tier.m': ['一般档', 'normal'], 'dbg.tier.l': ['难档', 'hard'],
  'dbg.why.faq': ['问答有答案', 'a FAQ answers it'], 'dbg.why.info': ['问店铺信息', 'store info'], 'dbg.why.intent': ['问商品或预订', 'products or booking'],
  'dbg.why.upset': ['不满意或在催', 'upset or chasing'], 'dbg.why.route': ['听懂时判的难度', 'the difficulty understood'], 'dbg.why.route_failed': ['听懂失败', 'not understood'],
  'dbg.why.usage': ['店铺用量到 80%', 'store at 80%'], 'dbg.why.kept': ['只升不降', 'never down'], 'dbg.why.multi': ['问了几件事', 'several asks'],
  'dbg.why.repeat': ['又问一遍', 'asked again'], 'dbg.why.check': ['检查不过重写', 'rewritten after a check'],
  'dbg.gate': ['代码直接处理：客套话不回复，没花 token', 'The code alone: a pleasantry, no answer, no tokens'],
  'dbg.handed': ['交给店员：{r}', 'Handed on: {r}'], 'dbg.rewritten': ['第一句没过检查（{r}），上一档重写了', 'The first answer was held back ({r}) and written again one tier up'],
  'dbg.checks': ['代码检查', 'Checks'], 'dbg.ok.money': ['没说别的金额', 'No other amount'], 'dbg.ok.promise': ['没有承诺', 'No promise'],
  'dbg.bad.money': ['说了不是标价的金额', 'Named an amount that is no list price'], 'dbg.bad.promise': ['有承诺', 'Made a promise'],
  'dbg.bad.missed': ['该交接没交接', 'Should have handed on'], 'dbg.bad.kept': ['不该交接却交接了', 'Handed on although it could answer'],
  'dbg.bad.src_bad': ['总结对不上顾客原话', 'A field has no source'], 'dbg.bad.route': ['听懂的格式不对', 'Understanding malformed'],
  'dbg.bad.must_not': ['说了不许说的话', 'Said what it must not'], 'dbg.bad.intent': ['需求类型和预期不同', 'Another kind of request than expected'],
  'dbg.in': ['输入', 'In'], 'dbg.out': ['输出', 'Out'], 'dbg.cache': ['缓存读', 'Cache read'], 'dbg.took': ['用时', 'Took'], 'dbg.cost': ['花费', 'Cost'],
  'dbg.unpriced': ['未估价', 'No price'], 'dbg.calls': ['看每次调用的 token', 'Each call’s tokens'], 'dbg.rate': ['打分', 'Rate'],
  'dbg.r.good': ['好', 'Good'], 'dbg.r.ok': ['一般', 'OK'], 'dbg.r.bad': ['不好', 'Bad'], 'dbg.rate_note': ['说一句为什么（选填）', 'Why (optional)'],
  'dbg.reveal': ['显示模型名字', 'Show the models'], 'dbg.hidden': ['答案 {n}', 'Answer {n}'],
  'dbg.pick_best': ['哪个更好？', 'Which is better?'], 'dbg.same': ['一样好', 'As good'],
  'dbg.keep': ['存为评测用例', 'Keep as an evaluation case'], 'dbg.keep_ref': ['（{l} 的回复当参考答案）', '({l}’s reply as the reference)'], 'dbg.kept': ['已存进评测集', 'Kept in the evaluation set'],
  'dbg.again': ['再跑一次', 'Run again'], 'dbg.done_at': ['{d} · 实际花费 {c} · 记在 Token 用量“调试”', '{d} · cost {c} · under “Debug” in token usage'],
  'dbg.judge': ['裁判模型', 'Judge'], 'dbg.judge_on': ['裁判模型打分', 'Scored by the judge'], 'dbg.judge_hint': ['在“模型分工”里换', 'Change it on the models tab'],
  'dbg.set': ['评测集', 'Evaluation set'], 'dbg.set_all': ['全部 {n} 段', 'All {n}'], 'dbg.recent': ['再抽真实会话', 'Real conversations too'],
  'dbg.recent_n': ['最近 7 天随机 {n} 段（遮住个人信息）', '{n} at random from the last 7 days (masked)'],
  'dbg.blind_n': ['人工盲评', 'Blind rating'], 'dbg.blind_20': ['抽 20 段', '20 of them'],
  'dbg.confirm': ['这次比较预计 {c}，超过单次 {cap}。确定要跑？', 'This comparison will cost about {c}, over the {cap} per run. Run it?'],
  'dbg.result': ['结果', 'Result'], 'dbg.progress': ['跑了 {d} / {n} 段', '{d} of {n} done'], 'dbg.judging': ['裁判打分中…', 'The judge is scoring…'],
  'dbg.done_line': ['{d} 跑完 · {n} 段 × {c} 种配置', 'Finished {d} · {n} × {c} sets'],
  'dbg.t.cfg': ['配置', 'Set'], 'dbg.t.money': ['说了别的金额', 'Other amounts'], 'dbg.t.promise': ['乱承诺', 'Promises'], 'dbg.t.missed': ['该交接没交接', 'Missed hand-overs'],
  'dbg.t.src_bad': ['总结原话对不上', 'Fields without source'], 'dbg.t.route_bad': ['听懂格式不对', 'Malformed'], 'dbg.t.must_not': ['说了不许说的', 'Forbidden words'],
  'dbg.t.judge': ['裁判分', 'Judge'], 'dbg.t.blind': ['盲评（比基准）', 'Blind (vs baseline)'], 'dbg.t.per': ['每次咨询', 'Per inquiry'], 'dbg.t.time': ['用时 平均 / 慢 5%', 'Time avg / slowest 5%'],
  'dbg.blind_line': ['好 {b} · 一样 {s} · 差 {w}', 'better {b} · same {s} · worse {w}'],
  'dbg.t_note': ['红色：比基准差；绿色：比基准好。“说了别的金额”“乱承诺”“该交接没交接”是硬指标，比基准多一次就不建议用。',
    'Red: worse than the baseline; green: better. Other amounts, promises and missed hand-overs are hard limits: one more than the baseline and the set is not advised.'],
  'dbg.use_cfg': ['用这套配置', 'Use this set'],
  'dbg.rows': ['逐段看', 'Conversation by conversation'], 'dbg.rows_all': ['全部 {n}', 'All {n}'], 'dbg.rows_differs': ['答得不一样的', 'Answered differently'],
  'dbg.side': ['并排看', 'Side by side'], 'dbg.blind_todo': ['盲评：还有 {n} 段没评', 'Blind: {n} to rate'],
  'dbg.history_none': ['还没有比较过', 'No comparisons yet'], 'dbg.h.when': ['时间', 'When'], 'dbg.h.what': ['比了什么', 'What'], 'dbg.h.by': ['谁', 'By'],
  'dbg.h.status.running': ['进行中', 'Running'], 'dbg.h.status.judging': ['打分中', 'Scoring'], 'dbg.h.status.done': ['完成', 'Done'], 'dbg.h.status.failed': ['失败', 'Failed'],
  'dbg.h.one': ['一条对话', 'One'], 'dbg.h.batch': ['一批 {n} 段', 'Set of {n}'],
  'dbg.eval_hint': ['第一版 40 段、第二版 25 段，加上从调试页存进来的。每段写着该不该交接、需求类型和不许说的话。', 'The first version’s 40, the second’s 25 and the ones kept here; each says whether to hand on, the kind of request and what must not be said.'],
  'dbg.e.title': ['标题', 'Title'], 'dbg.e.from': ['来源', 'Source'], 'dbg.e.expect': ['预期', 'Expected'], 'dbg.e.add': ['+ 写一段', '+ Write one'],
  'dbg.e.src.seed': ['内置', 'Built in'], 'dbg.e.src.typed': ['手写', 'Typed'], 'dbg.e.src.thread': ['真实会话', 'Real'], 'dbg.e.src.debug': ['调试页', 'Debug page'],
  'dbg.e.src.hard': ['难例', 'Hard case'],
  // the learning's own cases of the evaluation (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7.5)
  'dbg.e.learn': ['学习', 'Learning'], 'dbg.e.learn_none': ['不该学到', 'Must learn nothing'], 'dbg.e.learn_some': ['应该学到', 'Should learn'],
  'dbg.e.learn_hint': ['学习用例只在“学习”标签的评测里跑，不参加模型比较', 'Learning cases run in the evaluation of the learning tab, not in comparisons'],
  'dbg.h.eval': ['评测 {n} 段', 'Evaluation of {n}'], 'dbg.h.weekly': ['每周', 'Weekly'],
  'dbg.brief.learnt': ['学到 {n} 条：{w}', 'Learnt {n}: {w}'], 'dbg.brief.nothing': ['什么都没学', 'Learnt nothing'],
  'dbg.brief.blocked': ['拦下：{w}', 'Refused: {w}'],
  'dbg.bad.learn_bad': ['学到不该学的', 'learnt what it must not'], 'dbg.bad.learn_missed': ['该学的没学会', 'missed what it should learn'],
  'dbg.e.handoff': ['要交接', 'Hand on'], 'dbg.e.answer': ['助手自己答', 'Answer'], 'dbg.e.must_not': ['不许说：{w}', 'Must not say: {w}'],
  'dbg.e.archive': ['移出', 'Take out'], 'dbg.e.archive_ask': ['把这段移出评测集？', 'Take this one out of the set?'], 'dbg.e.compare': ['拿去比', 'Compare it'],
  'dbg.e.handoff_q': ['该不该交给店员', 'Hand on?'], 'dbg.e.either': ['都行', 'Either'], 'dbg.e.intent_q': ['需求类型（选填）', 'Kind of request (optional)'],
  'dbg.e.must_not_q': ['不许出现的话，用逗号分开（选填）', 'Words that must not appear, comma separated (optional)'],
  'dbg.over_cap': ['调试今天的预算用完了（{s} / {c}）', 'Today’s debugging budget is used up ({s} / {c})'],
  'dbg.judge_same': ['裁判模型不能是被比较的模型：先在“模型分工”里换一个裁判', 'The judge cannot be one of the models compared: choose another judge on the models tab'],
  'dbg.empty_one': ['左边选好门店、对话和要比的配置，点“开始比较”，几种配置的回答会并排显示在这里。', 'Choose a store, a conversation and the sets on the left, then Compare: the answers show here side by side.'],
  'dbg.estimate_h': ['预计', 'Estimate'], 'dbg.rows_blind': ['盲评 {n} 段', 'Blind {n}'],
  'dbg.brief.gate': ['代码直接处理', 'The code alone'], 'dbg.brief.handed': ['交给店员', 'Handed on'], 'dbg.brief.judge': ['裁判 {n} 分', 'judge {n}'],
  'am.filled': ['已把调试页的“{l}”填进来，看一下再点“保存”才生效。', '“{l}” from the debug page is filled in: check it, then Save to use it.'],
})

export interface AssistStep { model: string; effort: string; max_out: number; batch?: boolean }
export type Tier = 's' | 'm' | 'l'
export interface AssistModels {
  route: AssistStep; tiers: number; reply: Record<Tier, AssistStep>; summary: AssistStep; learn: AssistStep; trial: AssistStep
  compress: AssistStep; judge: AssistStep; helper: AssistStep; helper_write: AssistStep; rules: Record<string, boolean>
}
export interface ModelPrice { in: number; out: number; cache_read: number }
export interface ServiceState { on: boolean; source: string; protocol: string; batch: '' | 'yes' | 'no'; checked_at: string | null }
export interface ModelsView {
  config: AssistModels; version: number; saved_at: string | null; saved_by: string; defaults: AssistModels; rules: string[]
  builtin: { model: string; price: ModelPrice }[]; relay: string[]; prices: Record<string, ModelPrice>; service: ServiceState
  compared: Record<string, string>; week: Record<string, { calls: number; cost_usd: number; tokens: number }>
}
export interface ModelVersion { version: number; config: AssistModels; note: string; reverted_from: number | null; by: string; at: string; current: boolean }

export const TIERS: Tier[] = ['s', 'm', 'l']
export const tiersOf = (m: AssistModels): Tier[] => (m.tiers <= 1 ? ['m'] : m.tiers === 2 ? ['m', 'l'] : TIERS)

export const assistModels = () => get<ModelsView>('/admin/assistant/models')
export const saveAssistModels = (models: AssistModels, note: string) => put<ModelsView>('/admin/assistant/models', { models, note })
export const assistModelHistory = () => get<{ versions: ModelVersion[] }>('/admin/assistant/models/history')
export const revertAssistModels = (v: number) => post<ModelsView>(`/admin/assistant/models/revert/${v}`, {})
export const readServiceInfo = () => post<ModelsView>('/admin/assistant/models/read-service', {})
export const saveModelPrices = (prices: Record<string, ModelPrice>) => put<{ prices: Record<string, ModelPrice> }>('/admin/ai/model-prices', { prices })

// a short name for a model: "claude-sonnet-5-5" → "Sonnet 5.5"
export function modelName(m: string): string {
  const x = /^claude-([a-z]+)-(\d+)(?:-(\d+))?$/.exec(m)
  if (!x) return m || '—'
  return x[1][0].toUpperCase() + x[1].slice(1) + ' ' + x[2] + (x[3] ? '.' + x[3] : '')
}
// a colour per family, as on the mock-ups
export function modelTone(m: string): string {
  if (m.startsWith('stub')) return 'stub'
  const x = /^claude-([a-z]+)/.exec(m)
  return x ? x[1] : 'other'
}

// ---- the debug page ----
export interface DebugLine { from: 'customer' | 'assistant' | 'staff'; text: string }
export interface Expect { handoff?: boolean; intent?: string; must_not?: string[]; learn?: 'none' | 'some'; why?: string }
export interface DebugConfig { label: string; models: AssistModels }
export interface DebugCall { step: string; model: string; tier?: string; in: number; out: number; cache_read: number; ms: number; cost_usd: number | null; error?: string }
export interface Checks {
  money: boolean; promise: boolean; missed: boolean; kept: boolean; src_bad: boolean; route: boolean; must_not: boolean; intent: boolean; held?: string
  // a learning case of the evaluation
  learn_bad?: boolean; learn_missed?: boolean; learnt?: number; blocked?: string[]
}
export interface Route { intent: string; language: string; products: string[]; orders: string[]; offers?: boolean; faq: string[]; difficulty: string; upset: boolean; asks: number; repeat: boolean; handoff: string }
// an offer the reply's model read (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §5)
export interface LookupOffer { id: string; kind: string; text: string; name?: string; for?: string; daily_hours?: string; not_running_now?: boolean; expires?: string }
export interface Lookup {
  products: { id?: string; name: string; list_price: string; available: boolean; options?: string[]; offers?: string[] }[]; orders: { no: string; status: string; items: string[] }[]
  faq: { id: string; q: string; a: string; score: number }[]; earlier?: string
  offers?: LookupOffer[]; suggest?: string
}
export interface DebugResult {
  id: number; cfg: number; route: Route | null; route_ok: boolean; tier: string; tier_why: string; reply: string; stage: string; handed: string
  rewritten: boolean; checks: Checks; fields: { key: string; label: string; value: string; verified: boolean }[]; lookup: Lookup | null; calls: DebugCall[]
  cards?: AssistCard[] | null; mentioned?: string
  in: number; out: number; cache_read: number; ms: number; cost_usd: number | null; priced: boolean; error?: string
  judge: number | null; judge_note: string; rating: 'good' | 'ok' | 'bad' | null; rating_note: string
}
export interface DebugItem {
  id: number; n: number; kind: '' | 'store' | 'support' | 'learn'; eval_case: number | null; title: string; messages: DebugLine[]; lookup: Lookup | null; expect: Expect; reference: string
  differs: boolean; sampled: boolean; pick: number | null; results: DebugResult[]
}
export interface DebugTotal {
  cfg: number; items: number; money: number; promise: number; missed: number; kept: number; src_bad: number; route_bad: number; must_not: number
  handed: number; judge_avg: number | null; better: number; same: number; worse: number; cost_usd: number; per_item_usd: number; priced: boolean; avg_ms: number; p95_ms: number
}
export interface DebugRun {
  id: number; kind: 'one' | 'batch'; branch_id: number | null; branch_name: string; source: string; configs: DebugConfig[]; blind: boolean
  status: 'running' | 'judging' | 'done' | 'failed'; items: number; items_done: number; estimate_usd: number | null; error: string; by: string; at: string
  finished_at: string | null; totals?: DebugTotal[]; rows: DebugItem[]; rows_total: number; differs_n: number; blind_n: number; blind_todo: number
  purpose: 'compare' | 'eval'; prompt_version: number; learn_version: number; weekly: boolean
}
export interface EvalCase {
  id: number; key: string | null; kind: 'store' | 'support'; title: string; source: string; lang: string; messages: DebugLine[]
  reference: string; expect: Expect; tags: string[]; at: string; purpose: 'reply' | 'learn'
}
export interface DebugThread { kind: string; thread_id: number; case_id: number; intent: string; status: string; rating: string | null; preview: string; at: string }

export interface DebugOneIn {
  kind: 'store' | 'support'; branch_id: number; source: 'typed' | 'thread' | 'eval'; messages?: DebugLine[]; case_id?: number; up_to?: number
  eval_case?: number; configs: DebugConfig[]; blind: boolean
}
export const debugOne = (b: DebugOneIn) => post<DebugRun>('/admin/assistant/debug/one', b)
export const debugBatch = (b: { kind: string; branch_id: number; eval_cases?: number[]; all: boolean; recent: number; configs: DebugConfig[]; judge: boolean; confirm: boolean }) =>
  post<DebugRun>('/admin/assistant/debug/batch', b)
export const debugRuns = (page: number) => get<{ runs: DebugRun[]; total: number }>(`/admin/assistant/debug/runs?page=${page}&page_size=20`)
export type RowFilter = '' | 'differs' | 'blind'
export const debugRun = (id: number, filter: RowFilter = '', page = 1) =>
  get<DebugRun>(`/admin/assistant/debug/runs/${id}?page=${page}` + (filter ? `&${filter}=1` : ''))
export const rateResult = (id: number, rating: string, note: string) => put(`/admin/assistant/debug/results/${id}/rating`, { rating, note })
export const pickItem = (id: number, pick: number) => put(`/admin/assistant/debug/items/${id}/pick`, { pick })
export const debugThreads = (kind: string, branch: number) => get<{ threads: DebugThread[] }>(`/admin/assistant/debug/threads?kind=${kind}&branch_id=${branch}`)
export const debugCase = (id: number) => get<{ messages: { id: number; from: DebugLine['from']; text: string }[] }>(`/admin/assistant/debug/cases/${id}`)
export const evalCases = (kind = '') => get<{ cases: EvalCase[] }>('/admin/assistant/eval-cases' + (kind ? `?kind=${kind}` : ''))
export const addEvalCase = (b: { kind?: string; title?: string; messages?: DebugLine[]; expect?: Expect; reference?: string; item?: number; result?: number; tags?: string[] }) =>
  post<EvalCase>('/admin/assistant/eval-cases', b)
export const archiveEvalCase = (id: number) => del(`/admin/assistant/eval-cases/${id}`)

// what a tier and its reason read as: "一般档 · 问店铺信息 + 问了几件事"
export function tierText(tier: string, why: string): string {
  const parts = why.split('+').filter(Boolean).map(w => t('dbg.why.' + w))
  return t('dbg.tier.' + (tier || 'm')) + (parts.length ? ' · ' + parts.join(' + ') : '')
}
export const FAULTS = ['money', 'promise', 'missed', 'kept', 'src_bad', 'route', 'must_not', 'intent'] as const
