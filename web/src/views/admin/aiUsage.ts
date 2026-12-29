// Texts and small helpers of the token usage page (docs/AI_USAGE_DESIGN.md), [zh, en].
import { extend, has, t } from '../../i18n'

extend({
  'ai.intro': ['每次调用大模型（经过中转站或 Anthropic 直连）都记一行：哪家商户、哪个门店、谁操作、做什么用、用了多少 token。重试和失败也各记一行。费用按 Anthropic 官方价估算，实际扣费以中转站账单为准。', 'Every request to a model (through the relay or Anthropic itself) is one row: which merchant and store, who, what for, and how many tokens. Resends and failures are rows of their own. Costs are estimates at Anthropic’s list prices; the relay bills by its own.'],
  'ai.service_relay': ['现在走中转站 {h}（{p}）', 'Now through the relay {h} ({p})'], 'ai.service_anthropic': ['现在 Anthropic 直连', 'Now Anthropic directly'],
  'ai.service_off': ['现在没有接入模型服务', 'No model service is set up'], 'ai.service_set': ['去设置 →', 'Settings →'],
  'ai.range.today': ['今天', 'Today'], 'ai.range.7d': ['近 7 天', '7 days'], 'ai.range.30d': ['近 30 天', '30 days'], 'ai.range.month': ['本月', 'This month'], 'ai.range.custom': ['自定义', 'Custom'],
  'ai.all_merchants': ['全部商户', 'All merchants'], 'ai.platform': ['平台自己', 'The platform'], 'ai.all_stores': ['全部门店', 'All stores'],
  'ai.all_features': ['全部用途', 'Any use'], 'ai.all_models': ['全部模型', 'Any model'], 'ai.all_status': ['全部状态', 'Any status'],
  'ai.export': ['导出明细（CSV）', 'Export (CSV)'], 'ai.reset': ['清除筛选', 'Clear filters'],
  'ai.k.calls': ['调用次数', 'Calls'], 'ai.k.failed': ['失败 {n} 次', '{n} failed'], 'ai.k.tokens': ['合计 token', 'Tokens'],
  'ai.k.io': ['输入 {i} · 输出 {o}', '{i} in · {o} out'], 'ai.k.cache': ['缓存 token', 'Cache tokens'], 'ai.k.cache_rw': ['读 {r} · 写 {w}', '{r} read · {w} written'],
  'ai.k.cost': ['估算费用（美元）', 'Estimated cost (USD)'], 'ai.k.unpriced': ['{n} 次的模型没有官方价，没算进去', '{n} calls of models without a list price are not counted'],
  'ai.k.last': ['最近一次', 'Last call'], 'ai.k.none': ['还没有', 'None yet'],
  'ai.chart': ['每天的 token', 'Tokens per day'], 'ai.chart_in': ['输入（含缓存）', 'Input (with cache)'], 'ai.chart_out': ['输出', 'Output'],
  'ai.by_merchant': ['按商户', 'By merchant'], 'ai.by_store': ['按门店', 'By store'], 'ai.by_feature': ['按用途', 'By use'], 'ai.by_model': ['按模型', 'By model'],
  'ai.by_hint': ['点一行只看它', 'Click a row to see only it'],
  'ai.c.merchant': ['商户', 'Merchant'], 'ai.c.store': ['门店', 'Store'], 'ai.c.stores': ['门店数', 'Stores'], 'ai.c.feature': ['用途', 'Use'], 'ai.c.model': ['模型', 'Model'],
  'ai.c.calls': ['调用', 'Calls'], 'ai.c.failed': ['失败', 'Failed'], 'ai.c.input': ['输入', 'Input'], 'ai.c.output': ['输出', 'Output'], 'ai.c.cache': ['缓存', 'Cache'],
  'ai.c.tokens': ['合计', 'Total'], 'ai.c.cost': ['估算费用', 'Est. cost'], 'ai.c.last': ['最近', 'Last'], 'ai.c.time': ['时间', 'Time'], 'ai.c.who': ['操作人', 'By'],
  'ai.c.ref': ['关联', 'Linked to'], 'ai.c.millis': ['用时', 'Took'], 'ai.c.status': ['状态', 'Status'],
  'ai.calls': ['调用明细', 'Calls'], 'ai.calls_hint': ['点一行看溯源：同一任务的所有调用、原图和导入结果。明细留 180 天', 'Click a row to trace it: every call of the same task, the pictures and the import. Calls are listed for 180 days'],
  'ai.months': ['更早的用量', 'Earlier months'],
  'ai.months_hint': ['180 天前的调用只留每月每店的合计（月份按 UTC），上面的数里没有算它们；正好跨过 180 天的那个月，两边加起来才是全月', 'Calls older than 180 days stay as a month\'s sum for each store (UTC months) and are in none of the figures above; the month the 180 days fall in is partly in both'],
  'ai.c.month': ['月份', 'Month'],
  'ai.ok': ['成功', 'OK'], 'ai.failed': ['失败', 'Failed'], 'ai.no_calls': ['这段时间没有调用', 'No calls in this period'],
  'ai.f.menu_image_read': ['图片识别导入', 'Import from pictures'], 'ai.f.vision_test': ['识别测试', 'Picture test'], 'ai.f.relay_test': ['连接测试', 'Connection test'],
  'ai.f.translate_menu': ['商品目录翻译', 'Catalog translation'], 'ai.f.translate_platform': ['商城文案翻译', 'Mall text translation'], 'ai.f.translate_ui': ['界面文字翻译', 'Interface translation'],
  'ai.f.chat_assistant': ['店铺消息助手', 'Store message assistant'], 'ai.f.support_assistant': ['平台客服助手', 'Support assistant'], 'ai.f.assistant_debug': ['调试', 'Debug'], 'ai.f.other': ['其他', 'Other'],
  'ai.f.sticker_suggest': ['表情和动图的 AI 建议', 'Sticker suggestions'], 'ai.r.sticker': ['素材 #{id}', 'Sticker #{id}'],
  'ai.a.staff': ['门店员工', 'Store staff'], 'ai.a.admin': ['平台管理员', 'Administrator'], 'ai.a.system': ['系统', 'System'],
  'ai.s.relay': ['中转站', 'Relay'], 'ai.s.anthropic': ['Anthropic 直连', 'Anthropic'], 'ai.s.stub': ['测试替身', 'Test stand-in'], 'ai.s.backfill': ['旧记录补录', 'From earlier records'],
  'ai.r.menu_import': ['图片导入 #{id}', 'Picture import #{id}'], 'ai.r.picture': ['图片 #{id}', 'picture #{id}'],
  'ai.f.community_review': ['社区审核', 'Community review'], 'ai.f.translate_post': ['动态翻译', 'Post translation'], 'ai.f.post_write': ['动态帮写', 'Post writing'],
  // the nightly look at the interest tags (docs/PLAZA_RECO_DESIGN.md §25.11)
  'ai.f.reco_grow': ['兴趣分类自己长', 'Growing interest tags'],
  'ai.f.news_tag': ['新闻采集整理', 'News inbox sorting'], 'ai.f.news_draft': ['新闻初稿', 'News first drafts'], 'ai.f.translate_news': ['新闻翻译', 'News translation'],
  'ai.r.post': ['动态 #{id}', 'Post #{id}'], 'ai.r.comment': ['评论 #{id}', 'Comment #{id}'],
  'ai.f.parcel_label': ['集运读面单', 'Parcel label reading'], 'ai.r.parcel': ['包裹 #{id}', 'Parcel #{id}'],
  // the floating helper's questions (docs/HELPER_DESIGN.md §10): the call's question in the drawer
  'ai.f.helper': ['功能助手', 'Feature helper'], 'ai.r.helper_ask': ['提问 #{id}', 'Question #{id}'], 'ai.r.helper_eval': ['功能助手评测 #{id} 第 {n} 句', 'Helper evaluation #{id}, question {n}'], 'ai.step.helper': ['挑做法', 'Picking how-tos'],
  'ai.step.helper_write': ['写答案', 'Writing answers'], 'ai.r.helper_learn': ['学到的 #{id}', 'Learned #{id}'],
  'ai.h.text': ['问的', 'Asked'], 'ai.h.page': ['页面', 'Page'], 'ai.h.answer': ['回答', 'Answer'], 'ai.h.then': ['后来', 'Then'],
  'ai.h.gone': ['已过 30 天，问句已清空', 'Over 30 days old: the words were cleared'], 'ai.h.follows': ['接着提问 #{id}', 'Goes on from question #{id}'],
  'ai.h.kind.answer': ['一句话 + 做法卡', 'A line and how-tos'], 'ai.h.kind.choose': ['问“你想做哪个？”', 'Asked “which one?”'], 'ai.h.kind.none': ['没找到', 'Found nothing'],
  'ai.h.why.sure': ['浏览器有把握，没问模型', 'Sure in the browser, no model asked'], 'ai.h.why.off': ['没用模型', 'No model'],
  'ai.h.why.limit': ['到了每天上限', 'Day’s limit reached'], 'ai.h.why.budget': ['今天的预算用完了', 'Day’s budget spent'],
  'ai.h.why.failed': ['模型出错或超时', 'The model failed or timed out'], 'ai.h.why.dropped': ['回答不合格，整条丢掉了', 'The answer failed the checks and was dropped'],
  'ai.h.why.none': ['只用了本地搜索', 'Only the browser’s search'],
  'ai.h.res.clicked': ['点了带我去', 'Clicked Take me there'], 'ai.h.res.found': ['带我去找到了', 'Found the place'], 'ai.h.res.support': ['转了人工客服', 'Went to support'],
  'ai.h.res.none': ['没有下文', 'Nothing more'],
  // a pasted address the rules were not sure of (docs/ADDRESS_PASTE_DESIGN.md section 8)
  'ai.f.address_parse': ['整段识别', 'Paste reading'], 'ai.f.staff_translate': ['员工单子翻译', 'Staff letter translation'], 'ai.r.paste': ['粘贴 #{id}', 'Paste #{id}'], 'ai.d.open_paste': ['打开粘贴识别页 →', 'Open paste reading →'],
  // a supplier's delivery note read into a receipt (docs/INVENTORY_DESIGN.md §9.3)
  'ai.f.stock_invoice': ['供应商票据识别', 'Supplier note reading'], 'ai.r.stock_note': ['供应商票据 #{id}', 'Supplier note #{id}'],
  'ai.f.training_write': ['培训手册 AI 帮写', 'Training manual writing help'], 'ai.r.training_manual': ['培训手册 #{id}', 'Training manual #{id}'],
  'ai.f.chat_translate': ['聊天翻译', 'Chat translation'], 'ai.f.job_write': ['职位帮写', 'Job writing help'], 'ai.f.market_fill': ['闲置帮填', 'Second-hand listing help'],
  'ai.f.geo_check': ['AI 抽查', 'AI check'], 'ai.r.geo_check': ['AI 抽查第 {id} 轮', 'AI check run #{id}'], 'ai.r.geo_answer': ['回答 #{id}', 'Answer #{id}'],
  'ai.r.chat_thread': ['店铺会话 #{id}', 'Store conversation #{id}'], 'ai.r.support_thread': ['平台客服会话 #{id}', 'Support conversation #{id}'],
  'ai.r.message': ['顾客消息 #{id}', 'message #{id}'],
  'ai.r.assist_debug_run': ['调试比较 #{id}', 'Comparison #{id}'],
  'ai.r.assist_kb_run': ['知识库整理 #{id}', 'Knowledge tidy-up #{id}'], 'ai.r.assist_branch': ['门店 #{id} 的周报', 'Weekly report of store #{id}'],
  'ai.d.open_kb_run': ['看这家店的知识库整理 →', 'Open this store\'s tidy-ups →'], 'ai.d.open_learning': ['看这家店的学习 →', 'Open this store\'s learning →'],
  'ai.d.open_debug': ['打开这次比较 →', 'Open this comparison →'],
  'ai.step.reply': ['回复顾客', 'reply'], 'ai.step.lookup': ['查商品和订单后回复', 'reply after a lookup'], 'ai.step.summary': ['整理需求', 'summary'], 'ai.step.try': ['试一试', 'try-out'],
  'ai.d.open_chat': ['打开这段会话，定位到这条顾客消息 →', 'Open the conversation at this message →'],
  'ai.d.open_support': ['在平台客服里打开，定位到这条消息 →', 'Open in platform support at this message →'],
  'ai.step.route': ['听懂顾客', 'understanding'], 'ai.step.rolling': ['前面对话的小结', 'earlier, summed up'], 'ai.step.judge': ['裁判打分', 'judge'],
  'ai.step.gate': ['代码先挡', 'the code first'], 'ai.step.learn': ['学习', 'learning'], 'ai.step.memory': ['顾客记忆', 'customer memory'],
  'ai.step.trial': ['自动试答', 'trial answer'], 'ai.step.compress': ['知识库压缩', 'knowledge upkeep'], 'ai.step.weekly': ['周报', 'weekly report'],
  'ai.step.top': ['上半张', 'top half'],
  'ai.tier.s': ['简单', 'simple'], 'ai.tier.m': ['一般', 'normal'], 'ai.tier.l': ['难', 'hard'],
  'ai.as.title': ['消息助手 · 每一步花多少', 'Message assistant · what each step costs'], 'ai.as.hint': ['调试的花费不算进每次咨询', 'Debugging is not counted per inquiry'],
  'ai.as.per': ['每次咨询平均', 'Per inquiry'], 'ai.as.inquiries': ['{n} 次咨询', '{n} inquiries'], 'ai.as.cost': ['花费', 'Cost'],
  'ai.as.gated': ['代码直接处理', 'Closed by the code'], 'ai.as.gated_n': ['{n} 次客套话，没花 token', '{n} pleasantries, no tokens'],
  'ai.as.cache': ['缓存命中', 'Read from the cache'], 'ai.as.cache_hint': ['输入 token 里读缓存的', 'Of the input tokens'],
  'ai.as.batch': ['夜里批量', 'Night batches'], 'ai.as.batch_n': ['{n} 次调用按半价', '{n} calls at half price'],
  'ai.as.calls': ['{n} 次', '{n} calls'], 'ai.step.bottom': ['下半张', 'bottom half'],
  'ai.try': ['第 {n} 次识别', 'try {n}'], 'ai.attempt': ['第 {n} 次请求', 'request {n}'],
  'ai.stop.max_tokens': ['回复被截断（输出到上限）', 'Cut off at the output limit'], 'ai.stop.refusal': ['模型拒绝回答', 'The model declined'],
  'ai.d.title': ['调用 #{id}', 'Call #{id}'], 'ai.d.close': ['关闭', 'Close'],
  'ai.d.when': ['开始 / 结束', 'Started / answered'], 'ai.d.for': ['为谁', 'For'], 'ai.d.use': ['用途', 'Use'], 'ai.d.service': ['服务', 'Service'],
  'ai.d.model': ['模型（要的 → 实际回复的）', 'Model (asked → answered)'], 'ai.d.tokens': ['Token', 'Tokens'], 'ai.d.ids': ['回复编号 / 请求号', 'Response / request id'],
  'ai.d.ids_hint': ['拿请求号去中转站后台查同一条记录', 'Look the request id up in the relay’s console'],
  'ai.d.degraded': ['降级', 'Left out'], 'ai.d.degraded_hint': ['服务不接受完整请求时去掉的部分', 'What the service turned down and this request left out'],
  'ai.d.error': ['错误', 'Error'], 'ai.d.usage_unknown': ['服务没有返回用量，按 0 记', 'The service did not say; counted as 0'],
  'ai.d.trace': ['溯源', 'Trace'], 'ai.d.import': ['图片导入 #{id}', 'Picture import #{id}'],
  'ai.d.import_line': ['{who} 在 {at} 上传 · 状态 {st}', 'Uploaded by {who} at {at} · {st}'],
  'ai.d.import_done': ['新增 {c} 个、更新 {u} 个商品', '{c} created, {u} updated'],
  'ai.d.import_applied': ['已导入 {at}', 'Applied {at}'], 'ai.d.import_undone': ['已撤销 {at}', 'Undone {at}'],
  'ai.d.pictures': ['这次导入的图片', 'Pictures of this import'], 'ai.d.picture_items': ['认出 {n} 行', '{n} rows'], 'ai.d.cached': ['同图复用', 'Reused'],
  'ai.d.nth': ['第 {n} 张', 'Picture {n}'], 'ai.d.cache_rw': ['缓存读 {r} · 缓存写 {w}', 'cache read {r} · written {w}'],
  'ai.d.show': ['看图', 'Show'], 'ai.d.gone': ['原图已清理', 'Picture removed'], 'ai.d.this': ['本条', 'this call'],
  'ai.d.open_items': ['打开这家门店的商品管理 →', 'Open this store’s items →'],
  'ai.d.related': ['同一任务的全部调用（{n} 次）', 'Every call of the same task ({n})'], 'ai.d.related_sum': ['合计 {t} token · {c}', '{t} tokens in all · {c}'],
  'ai.d.only_this': ['只看这个任务的调用', 'Only this task’s calls'],
  'ai.d.related_thread': ['同一会话的全部调用（{n} 次）', 'Every call of the same conversation ({n})'], 'ai.d.only_thread': ['只看这段会话的调用', 'Only this conversation’s calls'],
  'ai.st.pending': ['识别中', 'Reading'], 'ai.st.parsed': ['待确认', 'To review'], 'ai.st.reading': ['识别中', 'Reading'], 'ai.st.applied': ['已导入', 'Applied'], 'ai.st.cancelled': ['已取消', 'Cancelled'], 'ai.st.undone': ['已撤销', 'Undone'],
  'ai.st.done': ['已识别', 'Read'], 'ai.st.failed': ['失败', 'Failed'], 'ai.st.queued': ['排队中', 'Queued'],
})

export const FEATURES = ['menu_image_read', 'vision_test', 'relay_test', 'relay_check', 'translate_menu', 'translate_platform', 'translate_ui', 'chat_assistant', 'support_assistant', 'assistant_debug', 'community_review', 'translate_post', 'sticker_suggest', 'post_write', 'reco_grow', 'news_tag', 'news_draft', 'translate_news', 'geo_check', 'parcel_label', 'address_parse', 'training_write', 'staff_translate', 'stock_invoice', 'helper', 'chat_translate', 'job_write', 'market_fill', 'other']

// a name for a code the page knows, else the code itself
export const label = (prefix: string, code: string) => (code && has(prefix + code) ? t(prefix + code) : code || '—')
export const featureName = (f: string) => label('ai.f.', f)

export interface AICall {
  id: number; started_at: string; created_at: string; feature: string
  merchant_id: number | null; merchant_name: string; branch_id: number | null; branch_name: string; brand_id: number | null
  actor_kind: string; actor_id: number | null; actor_name: string
  ref_kind: string; ref_id: number | null; ref_item_id: number | null; detail: string; step: string; try: number; attempt: number
  source: string; protocol: string; endpoint: string; model: string; served_model: string; response_id: string; request_id: string
  input_tokens: number; output_tokens: number; cache_read_tokens: number; cache_write_tokens: number; tokens: number; usage_known: boolean
  cost_usd: number | null; millis: number; status: 'ok' | 'failed'; stop_reason: string; http_status: number; error_code: string; error: string; degraded: string
  // the relay pool's line (docs/AI_RELAY_POOL_DESIGN.md §8.4)
  relay_id: number | null; key_id: number | null; relay_name: string; key_hint: string; route: string; call_group: string; switched: boolean
  price_ratio: number | null; switches: number
}
export interface Totals {
  calls: number; failed: number; input_tokens: number; output_tokens: number; cache_read_tokens: number; cache_write_tokens: number
  tokens: number; cost_usd: number; unpriced: number; last_at?: string
}
export interface Group extends Totals { key: string; id?: number; name: string; stores?: number }
// the message assistant's calls (docs/MESSAGE_ASSISTANT_COST_DESIGN.md §7): what each inquiry costs
export interface AssistUsage { inquiries: number; gated: number; cache_ratio: number; batch_calls: number; cost_usd: number; per_inquiry_usd: number }
export interface Summary {
  totals: Totals; merchants: Group[]; stores: Group[]; features: Group[]; models: Group[]; steps?: Group[] | null; assistant?: AssistUsage | null
  days: { day: string; calls: number; input_tokens: number; output_tokens: number; tokens: number; cost_usd: number }[]
  service: { source: string; protocol: string; endpoint: string; lines: number }
  lines: Line[]
  months: { month: string; merchant_id: number; merchant_name: string; branch_id: number; branch_name: string; calls: number; failed: number; tokens: number; cost_usd: number }[]
}
export interface Line extends Totals { relay_id: number | null; key_id: number | null; relay_name: string; key_hint: string; endpoint: string; rate: number; switched: number; millis: number }
export interface ImportTrace {
  id: number; branch_id: number; status: string; created_at: string; applied_at: string | null; undone_at: string | null
  uploader: string; created_count: number; updated_count: number
  images: { id: number; seq: number; filename: string; status: string; error: string; item_count: number; cached: boolean; has_content: boolean }[]
}
export interface CallDetail { call: AICall; trail: AICall[]; related: AICall[]; related_totals?: Totals; import?: ImportTrace; helper?: HelperTrace }
// the helper's question the call answered (internal/app/helper_support.go): veiled, its words gone after 30 days
export interface HelperTrace {
  id: number; side: string; page: string; page_title: string; lang: string; text: string; via: string; why: string
  kind: string; say: string; entries: { id: string; title: string }[]; result: string; feedback: string; note: string; follows?: number; created_at: string
}

// the line of a call: "中转站 A · …1359", or the address of a call from before the pool
export const lineName = (c: { relay_name: string; key_hint: string; endpoint: string }) =>
  c.relay_name ? c.relay_name + (c.key_hint ? ' · …' + c.key_hint : '') : c.endpoint ? t('ai.old_line', { h: c.endpoint }) : '—'

// what a call was for, in one line: "图片导入 #12 · 图片 #34 · 上半张"
export function refText(c: AICall): string {
  const out: string[] = []
  if (c.ref_kind === 'menu_import' && c.ref_id) {
    out.push(t('ai.r.menu_import', { id: c.ref_id }))
    if (c.ref_item_id) out.push(t('ai.r.picture', { id: c.ref_item_id }))
  } else if ((c.ref_kind === 'chat_thread' || c.ref_kind === 'support_thread') && c.ref_id) {
    out.push(t('ai.r.' + c.ref_kind, { id: c.ref_id }))
    if (c.ref_item_id) out.push(t('ai.r.message', { id: c.ref_item_id }))
  } else if ((c.ref_kind === 'assist_debug_run' || c.ref_kind === 'assist_kb_run' || c.ref_kind === 'assist_branch' || c.ref_kind === 'sticker') && c.ref_id) {
    out.push(t('ai.r.' + c.ref_kind, { id: c.ref_id }))
  } else if ((c.ref_kind === 'post' || c.ref_kind === 'comment') && c.ref_id) {
    // a store post, or a comment (the post, then the comment under it)
    out.push(t('ai.r.' + c.ref_kind, { id: c.ref_id }))
    if (c.ref_item_id) out.push(t('ai.r.comment', { id: c.ref_item_id }))
  } else if (c.ref_kind === 'parcel' && c.ref_id) {
    // an unclaimed parcel's label (docs/PARCEL_DESIGN.md §20)
    out.push(t('ai.r.parcel', { id: c.ref_id }))
    if (c.ref_item_id) out.push(t('ai.r.picture', { id: c.ref_item_id }))
  } else if (c.ref_kind === 'geo_check' && c.ref_id) {
    // the AI check's run, and the answer (docs/GEO_DESIGN.md §8.3)
    out.push(t('ai.r.geo_check', { id: c.ref_id }))
    if (c.ref_item_id) out.push(t('ai.r.geo_answer', { id: c.ref_item_id }))
  } else if (c.ref_kind === 'stock_note' && c.ref_id) {
    // a supplier's note, its pages (docs/INVOICE_SCAN_DESIGN.md §9)
    out.push(t('ai.r.stock_note', { id: c.ref_id }))
  } else if (c.ref_kind === 'helper_ask' && c.ref_id) {
    // a question of the floating helper (helper_asks; its words go after 30 days)
    out.push(t('ai.r.helper_ask', { id: c.ref_id }))
  } else if (c.ref_kind === 'helper_eval' && c.ref_id) {
    // a question of the test set the platform ran through the model (helper_evals)
    out.push(t('ai.r.helper_eval', { id: c.ref_id, n: c.ref_item_id ?? 0 }))
  } else if (c.ref_kind === 'paste' && c.ref_id) {
    // a paste (address_parses, its words never kept); who: the detail
    out.push(t('ai.r.paste', { id: c.ref_id }))
  } else if (c.ref_kind && c.ref_id) out.push(`${c.ref_kind} #${c.ref_id}`)
  if (c.step) out.push(label('ai.step.', c.step))
  return out.join(' · ')
}

// where in the back office the record a call belongs to is
export function refLink(c: AICall): string {
  if (c.ref_kind === 'menu_import' && c.branch_id) return `/admin/items?merchant_id=${c.merchant_id ?? ''}&branch_id=${c.branch_id}`
  // the message assistant: the conversation, at the customer's message that started the call
  const msg = c.ref_item_id ? `&msg=${c.ref_item_id}` : ''
  if (c.ref_kind === 'chat_thread' && c.ref_id) return `/admin/chats?id=${c.ref_id}${msg}`
  if (c.ref_kind === 'support_thread' && c.ref_id) return `/admin/support?thread=${c.ref_id}${msg}`
  if (c.ref_kind === 'assist_debug_run' && c.ref_id) return `/admin/assistant?tab=debug&run=${c.ref_id}`
  if (c.ref_kind === 'post' && c.ref_id) return `/p/${c.ref_id}`
  // the knowledge's upkeep and the weekly report: the store on the assistant's page
  if (c.ref_kind === 'assist_kb_run' && c.branch_id) return `/admin/assistant?tab=kb&branch=${c.branch_id}`
  if (c.ref_kind === 'assist_branch' && c.ref_id) return `/admin/assistant?tab=learning&branch=${c.ref_id}`
  // a sticker's suggestion: the sticker, opened
  if (c.ref_kind === 'sticker' && c.ref_id) return `/admin/stickers?edit=${c.ref_id}`
  if (c.ref_kind === 'paste') return '/admin/address-paste'
  return ''
}

// what the link to that record says
export function refLinkText(c: AICall): string {
  return c.ref_kind === 'chat_thread' ? t('ai.d.open_chat') : c.ref_kind === 'support_thread' ? t('ai.d.open_support')
    : c.ref_kind === 'assist_debug_run' ? t('ai.d.open_debug') : c.ref_kind === 'assist_kb_run' ? t('ai.d.open_kb_run')
    : c.ref_kind === 'assist_branch' ? t('ai.d.open_learning') : c.ref_kind === 'paste' ? t('ai.d.open_paste') : t('ai.d.open_items')
}

export const usd = (n: number | null | undefined) => (n == null ? '—' : '$' + (n === 0 ? '0' : n < 0.01 ? n.toFixed(4) : n < 1 ? n.toFixed(3) : n.toFixed(2)))
export function tokens(n: number): string {
  if (n >= 1e9) return (n / 1e9).toFixed(2) + 'B'
  if (n >= 1e6) return (n / 1e6).toFixed(n >= 1e7 ? 1 : 2) + 'M'
  if (n >= 1e4) return (n / 1e3).toFixed(n >= 1e5 ? 0 : 1) + 'K'
  return Math.round(n).toLocaleString('en-US')
}
