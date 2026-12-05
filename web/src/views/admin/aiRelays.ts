// Texts, types and small helpers of the relay pool's page
// (docs/AI_RELAY_POOL_DESIGN.md §8), [zh, en].
import { extend, has, t } from '../../i18n'
import { tokens } from './aiUsage'

extend({
  'rpl.intro': ['所有调用大模型的地方都从这个池子走。系统按层级和权重自动分流，一条线路限流、出错或超时会马上换下一条，顾客感觉不到。', 'Every model call goes through this pool. Calls are spread by tier and weight; when a line is rate limited, fails or times out, the call moves on to the next one at once, and customers never notice.'],
  'rpl.tab.pool': ['中转站池', 'Relays'], 'rpl.tab.route': ['分流规则', 'Routing rules'], 'rpl.tab.events': ['线路记录', 'Line record'],
  'rpl.to_usage': ['Token 用量 →', 'Token usage →'],
  'rpl.env': ['现在还没有中转站，用的是服务器环境变量里的 {src}（{url}）。添加中转站后改走池子。', 'No relay yet: calls use the server’s environment, {src} ({url}). Once a relay is added, calls go through the pool.'],
  'rpl.env_relay': ['中转站', 'relay'], 'rpl.env_anthropic': ['Anthropic 官方密钥', 'Anthropic key'],
  'rpl.empty': ['还没有中转站。添加第一个中转站后，图片识别、翻译、消息助手都从池子调用大模型。', 'No relay yet. Once one is added, picture imports, translation and the message assistant call models through the pool.'],
  // alerts
  'rpl.al.disabled.auth': ['中转站 {r} 的密钥 …{h} 不对或没有权限，已自动停用。', 'The key …{h} of {r} is wrong or not allowed, and was turned off.'],
  'rpl.al.disabled.quota': ['中转站 {r} 的密钥 …{h} 额度用完，已自动停用。每 {m} 分钟自动试一次，充值以后会自动恢复。', 'The key …{h} of {r} is out of quota and was turned off. It is tried every {m} minutes and comes back once topped up.'],
  'rpl.al.unreadable': ['中转站 {r} 的密钥 …{h} 读不出来（服务器的 APP_SECRET 换过），请换一把密钥。', 'The key …{h} of {r} cannot be read (the server’s APP_SECRET changed). Replace it.'],
  'rpl.al.no_line': ['模型 {m} 现在没有可用的线路，在用它的：{f}。', 'No line can serve {m} now. It is used by: {f}.'],
  'rpl.al.busy': ['最近 10 分钟池子一直超过 {p}% 忙：顾客消息优先，其他用途在排队。', 'The pool has been over {p}% busy for 10 minutes: customers’ messages go first, the rest waits.'],
  'rpl.al.mismatch': ['中转站 {r} 最近一天有 {p}% 的回复不是要的模型，可能在偷换模型。', '{p}% of {r}’s answers in the last day came from another model than asked for.'],
  'rpl.al.suggest': ['近 7 天高峰每分钟用掉 {peak} token，池子限额 {limit}，余量 {h}%。', 'The busiest minute of the last 7 days took {peak} tokens of the pool’s {limit}: {h}% to spare.'],
  'rpl.al.suggest_limited': ['近 7 天有请求因为全部线路都在限流而失败。', 'In the last 7 days some calls failed because every line was rate limited.'],
  'rpl.al.add_key': ['建议再加 1 把密钥。', 'Add a key.'],
  'rpl.al.see': ['看记录', 'Record'], 'rpl.al.enable': ['重新启用', 'Turn back on'],
  // summary
  'rpl.k.lines': ['线路', 'Lines'], 'rpl.k.lines_n': ['{n} 条', '{n}'], 'rpl.k.lines_sub': ['正常 {ok} · 冷却 {c} · 停用 {off}', '{ok} ok · {c} resting · {off} off'],
  'rpl.k.minute': ['这一分钟池子用了', 'This minute'], 'rpl.k.minute_sub': ['冷却和停用的不算', 'Resting and turned off lines not counted'],
  'rpl.k.minute_none': ['没有填也没学到限额', 'No limits set or learned'],
  'rpl.k.calls': ['今天请求', 'Calls today'], 'rpl.k.calls_sub': ['最终失败 {f} 次', '{f} failed on every line'],
  'rpl.k.switched': ['今天换线路', 'Moved on today'], 'rpl.k.switched_n': ['{n} 次', '{n}'], 'rpl.k.switched_sub': ['换线路后成功的', 'went through on another line'],
  'rpl.k.cost': ['今天估算费用', 'Estimated today'], 'rpl.k.cost_sub': ['按各中转站倍率算', 'At each relay’s price ratio'],
  // the list
  'rpl.filter.all': ['全部', 'All'], 'rpl.filter.problems': ['有问题的', 'With problems'],
  'rpl.tier_note': ['先用主力，主力都不能用才用备用，再不行用兜底', 'Main first; standby when no main line can; last resort after that'],
  'rpl.test_all': ['测试全部', 'Test all'], 'rpl.add': ['＋ 添加中转站', '＋ Add a relay'],
  'rpl.tier.1': ['主力', 'Main'], 'rpl.tier.2': ['备用', 'Standby'], 'rpl.tier.3': ['兜底', 'Last resort'],
  'rpl.tier_hint.1': ['按权重分：{w}', 'By weight: {w}'], 'rpl.tier_hint.2': ['主力的线路都不能用时才用', 'Used when no main line can take a call'],
  'rpl.tier_hint.3': ['中转站都不能用时才用', 'Used when no relay can take a call'],
  'rpl.kind.relay': ['中转站', 'Relay'], 'rpl.kind.anthropic': ['Anthropic 官方', 'Anthropic'],
  'rpl.weight': ['权重 {n}', 'weight {n}'], 'rpl.ratio': ['倍率 {n}', 'ratio {n}'],
  'rpl.models_all': ['模型 全部', 'any model'], 'rpl.models_all_n': ['模型 {n} 个 · 跟着列表', '{n} models · as the relay lists'],
  'rpl.models_list': ['模型 {n} 个 · 只用这些', '{n} models · only these'],
  'rpl.cap.pdf': ['PDF', 'PDF'], 'rpl.cap.batch': ['批量', 'Batches'],
  // a relay that searches the web (docs/GEO_DESIGN.md §8.3)
  'rpl.web.tag': ['能联网 · {m}', 'Searches · {m}'], 'rpl.web.only': ['只用于 AI 抽查', 'AI check only'],
  'rpl.chat.tag': ['可处理顾客聊天', 'Takes customers\' chats'],
  'rpl.e.chat': ['顾客隐私', 'Customers\' privacy'],
  'rpl.e.chat_ok': ['可处理顾客聊天（消息助手、聊天翻译、读面单、粉丝群图片审核只走勾了的线路）', 'May take customers\' chats (the message assistant, chat translation, parcel labels and fan group pictures only use marked lines)'],
  'rpl.e.chat_hint': ['只给模型厂商官方直连，或书面承诺不保留、不拿去训练数据的中转站勾上。发出去之前电话、邮箱、证件号、门牌号会换成占位符，但聊天其余内容会交给它。Anthropic 官方直连默认就算。',
    'Mark only the makers\' own services, or relays that promised in writing to keep nothing and train on nothing. Phone numbers, e-mail addresses, ID and unit numbers are replaced before sending, but the rest of the chat goes to it. Anthropic itself always counts.'],
  'rpl.web.bad': ['联网测试没有引用网页', 'The web test cited no page'],
  'rpl.e.web': ['联网搜索（AI 抽查用）', 'Web search (for the AI check)'],
  'rpl.e.web_model': ['联网模型', 'Web search model'],
  'rpl.e.web_ph': ['如 claude-sonnet-5-5、gpt-4o-search-preview、sonar-pro；不填就是不联网', 'e.g. claude-sonnet-5-5, gpt-4o-search-preview, sonar-pro; empty: no web search'],
  'rpl.e.web_hint': ['填了的线路会出现在“搜索引擎 → AI 抽查”里。Anthropic 格式用网页搜索工具，OpenAI 格式发 web_search_options（OpenAI 的搜索模型、Perplexity Sonar）。“测试”会问一个要联网才答得上的问题，看有没有引用网页。', 'A relay with one shows in Search engines → AI check. The Anthropic format uses the web search tool; the OpenAI format sends web_search_options (OpenAI\'s search models, Perplexity Sonar). The test asks a question only a search answers and looks for cited pages.'],
  'rpl.e.web_only': ['只用于 AI 抽查（别的功能不走这条线路，比如 Perplexity 的密钥）', 'For the AI check only (no other work goes through it, such as a Perplexity key)'],
  'rpl.t.web': ['联网', 'Web search'], 'rpl.t.web_ok': ['能联网，回答里引用了网页', 'Searches: the answer cited pages'],
  'rpl.t.web_none': ['回答了，但没有引用网页：这个中转站或模型可能不支持联网', 'It answered without citing a page: the relay or model may not search'],
  'rpl.tested_ok': ['测试 {at} 通过', 'tested {at}: ok'], 'rpl.tested_bad': ['测试 {at} 没通过', 'tested {at}: failed'], 'rpl.untested': ['还没测试', 'not tested'],
  'rpl.mismatch': ['模型对不上 {p}%', 'Other model {p}%'], 'rpl.off_tag': ['已关掉', 'Off'],
  'rpl.test': ['测试', 'Test'], 'rpl.testing': ['测试中…', 'Testing…'], 'rpl.edit': ['编辑', 'Edit'], 'rpl.turn_off': ['关掉', 'Turn off'], 'rpl.turn_on': ['打开', 'Turn on'],
  'rpl.delete': ['删除', 'Delete'], 'rpl.delete_confirm': ['删除中转站“{n}”和它的全部密钥？以前的调用记录会保留它的名字。', 'Delete the relay “{n}” and all its keys? Its past calls keep its name.'],
  'rpl.c.key': ['密钥', 'Key'], 'rpl.c.status': ['状态', 'Status'], 'rpl.c.min_req': ['这一分钟 · 请求', 'This minute · requests'], 'rpl.c.min_tok': ['这一分钟 · token', 'This minute · tokens'],
  'rpl.c.today': ['今天 请求 / 失败', 'Today · calls / failed'], 'rpl.c.millis': ['平均用时', 'Avg time'], 'rpl.c.cache': ['缓存命中', 'Cache hits'], 'rpl.c.cost': ['今天费用', 'Today’s cost'],
  'rpl.no_limit': ['没有限额', 'no limit'], 'rpl.told': ['告知 {n}', 'told {n}'], 'rpl.full': ['满', 'full'],
  'rpl.no_keys': ['这个中转站还没有密钥', 'This relay has no key'],
  // a key's status
  'rpl.st.ok': ['正常', 'OK'], 'rpl.st.cooling': ['冷却中 · 还剩 {s} 秒', 'Resting · {s}s left'], 'rpl.st.probe': ['试探中', 'Being tried'],
  'rpl.st.off': ['已关掉', 'Turned off'], 'rpl.st.relay_off': ['中转站已关掉', 'Relay off'], 'rpl.st.auth': ['已停用 · 密钥不对', 'Off · wrong key'],
  'rpl.st.quota': ['已停用 · 额度用完', 'Off · out of quota'], 'rpl.st.unreadable': ['读不出来', 'Unreadable'],
  'rpl.st.next_check': ['{at} 自动再试', 'tried again at {at}'],
  // the editor
  'rpl.e.add': ['添加中转站', 'Add a relay'], 'rpl.e.edit': ['编辑中转站 · {n}', 'Edit · {n}'],
  'rpl.e.name': ['名字', 'Name'], 'rpl.e.name_ph': ['自己看的，比如“中转站 A”', 'For yourself, such as “Relay A”'],
  'rpl.e.kind': ['类型', 'Kind'], 'rpl.e.protocol': ['接口格式', 'API format'], 'rpl.e.base': ['地址（Base URL）', 'Address (base URL)'],
  'rpl.e.goes': ['请求发到：', 'Requests go to: '],
  'rpl.e.keys': ['密钥', 'Keys'], 'rpl.e.keys_ph': ['一行一把，可以一次贴很多把', 'One key a line; paste many at once'],
  'rpl.e.keys_hint': ['保存后只显示后四位。下面的限额对这次贴的每一把都生效，以后可以在密钥详情里单独改。', 'Only the last four characters are shown once saved. The limits below apply to each key pasted here; change them per key later.'],
  'rpl.e.keys_n': ['{n} 把', '{n} keys'], 'rpl.e.add_keys': ['加密钥', 'Add keys'],
  'rpl.e.rpm': ['每分钟请求数', 'Requests a minute'], 'rpl.e.tpm': ['每分钟 token', 'Tokens a minute'], 'rpl.e.daily': ['每天花费上限（美元）', 'Daily cap (USD)'],
  'rpl.e.inflight': ['同时最多几个', 'At once'], 'rpl.e.limit_ph': ['不填=自动学', 'Empty: learn it'],
  'rpl.e.tier': ['层级', 'Tier'], 'rpl.e.weight': ['权重', 'Weight'], 'rpl.e.weight_hint': ['同一层里按权重分；一个中转站的几把密钥平分它的权重', 'Within a tier calls are shared by weight; a relay’s keys share its weight'],
  'rpl.e.models': ['模型', 'Models'], 'rpl.e.models_all': ['跟着中转站的模型列表（测试时自动读）', 'As the relay lists them (read by the test)'],
  'rpl.e.models_list': ['只用下面这些', 'Only these'], 'rpl.e.models_ph': ['一行一个模型名', 'One model a line'],
  'rpl.e.map': ['模型改名（选填）', 'Other names (optional)'], 'rpl.e.map_ph': ['一行一个：我们的名字 = 中转站上的名字', 'One a line: our name = the relay’s name'],
  'rpl.e.ratio': ['倍率', 'Price ratio'], 'rpl.e.ratio_hint': ['官方价的几成，默认 1；估算费用 = 官方价 × 倍率', 'Of the list price, 1 by default: estimate = list price × ratio'],
  'rpl.e.note': ['备注', 'Note'], 'rpl.e.enabled': ['使用这个中转站', 'Use this relay'],
  'rpl.e.save': ['保存', 'Save'], 'rpl.e.cancel': ['取消', 'Cancel'], 'rpl.e.saved': ['已保存，马上生效', 'Saved, in use now'],
  'rpl.e.map_bad': ['第 {n} 行要写成“我们的名字 = 中转站上的名字”', 'Line {n} must read “our name = the relay’s name”'],
  // the test
  'rpl.t.title': ['测试 · {n}', 'Test · {n}'], 'rpl.t.with': ['用 {m} 每把密钥各问一句', 'Each key was asked one line with {m}'],
  'rpl.t.ok': ['通了', 'Works'], 'rpl.t.bad': ['没通', 'Failed'], 'rpl.t.models': ['模型列表（{n} 个）', 'Model list ({n})'],
  'rpl.t.models_err': ['没读到模型列表：{e}', 'No model list: {e}'], 'rpl.t.caps': ['能力', 'Can do'],
  'rpl.t.yes': ['能', 'yes'], 'rpl.t.no': ['不能', 'no'], 'rpl.t.unknown': ['没测出', 'unknown'],
  'rpl.t.model_ph': ['用哪个模型测，空着就用最近用过的', 'Model to test with; empty is the last one used'],
  'rpl.t.again': ['再测一次', 'Test again'], 'rpl.t.close': ['关闭', 'Close'],
  // a key
  'rpl.d.title': ['密钥 …{h} · {r}', 'Key …{h} · {r}'], 'rpl.d.hour': ['最近 60 分钟', 'The last 60 minutes'],
  'rpl.d.req': ['请求', 'Requests'], 'rpl.d.failed': ['失败', 'Failed'], 'rpl.d.tok': ['token', 'Tokens'],
  'rpl.d.limit_rpm': ['限额 {n} 次 / 分钟', 'limit {n} a minute'], 'rpl.d.limit_tpm': ['限额 {n} token / 分钟', 'limit {n} tokens a minute'],
  'rpl.d.today': ['今天：请求 {c} · 失败 {f} · 平均 {ms} · 缓存命中 {h} · {cost}', 'Today: {c} calls · {f} failed · {ms} on average · {h} cache hits · {cost}'],
  'rpl.d.learned': ['中转站告知：每分钟 {rpm} 次请求、{tpm} token', 'The relay says: {rpm} requests and {tpm} tokens a minute'],
  'rpl.d.settings': ['这把密钥的设置', 'This key'], 'rpl.d.new_key': ['换密钥', 'Replace the key'],
  'rpl.d.new_key_ph': ['填了就换成这把，原来的作废', 'Filled in, this key replaces the old one'],
  'rpl.d.enabled': ['使用这把密钥', 'Use this key'], 'rpl.d.events': ['这把密钥的线路记录', 'This key’s record'],
  'rpl.d.delete_confirm': ['删除密钥 …{h}？', 'Delete the key …{h}?'], 'rpl.d.calls': ['看它的调用 →', 'Its calls →'],
  // the rules
  'rpl.r.how': ['挑法', 'How a line is picked'],
  'rpl.r.s.smart': ['智能（推荐）：按权重，也看哪条线路这一分钟剩得多', 'Smart (recommended): by weight and by what each line has left this minute'],
  'rpl.r.s.weighted': ['按权重随机', 'At random by weight'], 'rpl.r.s.round_robin': ['轮流', 'In turn'],
  'rpl.r.s.least_used': ['用得最少的', 'The least used'], 'rpl.r.s.fastest': ['最快的', 'The fastest'],
  'rpl.r.sticky': ['能用缓存的用途同店固定线路（消息助手每家店固定走一条线路，缓存命中高）', 'Keep each store on one line for the uses that read the cache (the message assistant)'],
  'rpl.r.errors': ['出错了怎么办', 'When a request fails'],
  'rpl.r.err.c': ['出了什么错', 'What went wrong'], 'rpl.r.err.line': ['这条线路', 'The line'], 'rpl.r.err.call': ['这次调用', 'The call'],
  'rpl.r.err.rate': ['限流（429）', 'Rate limited (429)'], 'rpl.r.err.rate_line': ['冷却：中转站说了多久就多久（最多 5 分钟），没说就 {s} 秒起、连续翻倍', 'Rests as long as the relay says (5 minutes at most), else {s}s, doubling'],
  'rpl.r.err.auth': ['密钥不对（401、403）', 'Wrong key (401, 403)'], 'rpl.r.err.auth_line': ['自动停用，等管理员处理', 'Turned off until an administrator acts'],
  'rpl.r.err.quota': ['额度用完（402 或“余额不足”）', 'Out of quota (402, “insufficient balance”)'], 'rpl.r.err.quota_line': ['自动停用，每 {m} 分钟自动试一次', 'Turned off, tried every {m} minutes'],
  'rpl.r.err.over': ['官方忙（529）', 'Anthropic busy (529)'], 'rpl.r.err.over_line': ['不冷却，这次跳过同一个中转站', 'No rest; this call skips the relay'],
  'rpl.r.err.nf': ['没有这个模型（404）', 'No such model (404)'], 'rpl.r.err.nf_line': ['这个中转站的这个模型 1 小时不走', 'That model is not sent there for an hour'],
  'rpl.r.err.server': ['出错、连不上、超时', 'Errors, unreachable, timeouts'], 'rpl.r.err.server_line': ['1 分钟里连续 3 次或最近一半失败：冷却 {s} 秒起、连续翻倍（最多 10 分钟）', '3 in a row within a minute, or half of the last ones: rests {s}s, doubling (10 minutes at most)'],
  'rpl.r.err.bad': ['请求本身不对（400）', 'The request itself (400)'], 'rpl.r.err.bad_line': ['不怪线路', 'Not the line’s fault'],
  'rpl.r.err.switch': ['马上换下一条', 'Moves on at once'], 'rpl.r.err.same': ['不换，照原来的降级重试', 'Stays, retried as before'],
  'rpl.r.max_switch': ['一次最多换几条线路', 'Lines a call may move on to'], 'rpl.r.rate_cool': ['限流冷却（秒）', 'Rest after a 429 (s)'],
  'rpl.r.error_cool': ['出错冷却（秒）', 'Rest after errors (s)'],
  'rpl.r.busy': ['忙的时候', 'When busy'], 'rpl.r.reserve': ['给顾客消息（实时）留多少 %', 'Kept for customers’ messages (%)'],
  'rpl.r.busy_at': ['池子用到多少 % 算“忙”', 'The pool is busy at (%)'], 'rpl.r.share': ['单个商户最多占多少 %', 'One merchant at most (%)'],
  'rpl.r.uses': ['每个用途属于哪一档（写在代码里）', 'Each use’s place (set in the code)'],
  'rpl.r.prio.realtime': ['实时', 'Realtime'], 'rpl.r.prio.normal': ['普通', 'Normal'], 'rpl.r.prio.background': ['后台', 'Background'],
  'rpl.r.prio_hint.realtime': ['顾客在等，最先', 'A customer is waiting: first'], 'rpl.r.prio_hint.normal': ['忙时最多等 30 秒', 'Waits up to 30s when busy'],
  'rpl.r.prio_hint.background': ['忙时等不忙了再跑', 'Waits until the pool is not busy'],
  'rpl.r.cacheable': ['同店固定线路', 'one line a store'],
  'rpl.r.recover': ['自动停用和恢复', 'Turning off and back on'], 'rpl.r.check': ['额度用完的密钥每几分钟试一次', 'Try a key out of quota every (minutes)'],
  'rpl.r.mismatch': ['回复不是要的模型超过多少 % 就提醒', 'Flag a relay when this % of answers come from another model'],
  'rpl.r.webhook': ['告警 Webhook（选填）', 'Alert webhook (optional)'], 'rpl.r.webhook_ph': ['https://… 企业微信、钉钉、飞书、Slack 的机器人地址', 'https://… a WeCom, DingTalk, Lark or Slack bot'],
  'rpl.r.webhook_hint': ['密钥被自动停用、模型没有线路时发一条（同一件事 6 小时最多一次），只发中转站名字和密钥后四位', 'Sent when a key is turned off or a model has no line (once in 6 hours for the same thing), with the relay’s name and the key’s last four characters only'],
  'rpl.r.webhook_clear': ['清除', 'Remove'], 'rpl.r.save': ['保存规则', 'Save the rules'], 'rpl.r.saved': ['规则已保存，马上生效', 'Saved, in use now'],
  'rpl.r.matrix': ['模型和线路对照表', 'Models and lines'],
  'rpl.r.matrix_hint': ['打勾是现在能提供这个模型的中转站；只有一个中转站的标黄，一个都没有的标红', 'A tick: the relay can serve the model now. Yellow: only one relay; red: none'],
  'rpl.r.m.model': ['模型', 'Model'], 'rpl.r.m.uses': ['在用它的', 'Used by'], 'rpl.r.m.lines': ['线路', 'Lines'],
  'rpl.r.m.none': ['没有线路', 'No line'], 'rpl.r.m.single': ['没有备用', 'No standby'], 'rpl.r.m.ok': ['{n} 条', '{n}'],
  'rpl.r.m.open': ['跟着列表的中转站（{r}）没读到列表时也会试这些模型', 'Relays that take any model ({r}) are tried for these too'],
  'rpl.r.m.empty': ['还没有模型：测试一次中转站，或者开始用一个模型', 'No models yet: test a relay, or start using a model'],
  // the line record
  'rpl.ev.all_kinds': ['全部类型', 'Any kind'], 'rpl.ev.all_relays': ['全部中转站', 'Any relay'],
  'rpl.ev.c.at': ['时间', 'Time'], 'rpl.ev.c.line': ['线路', 'Line'], 'rpl.ev.c.kind': ['发生了什么', 'What'], 'rpl.ev.c.detail': ['说明', 'Detail'],
  'rpl.ev.c.call': ['调用', 'Call'], 'rpl.ev.c.who': ['操作人', 'By'], 'rpl.ev.none': ['还没有记录', 'Nothing yet'], 'rpl.ev.system': ['系统', 'System'],
  'rpl.ev.cool': ['冷却', 'Resting'], 'rpl.ev.probe_ok': ['试探成功，恢复', 'Tried: works again'], 'rpl.ev.probe_fail': ['试探失败，继续冷却', 'Tried: still failing'],
  'rpl.ev.disabled': ['自动停用', 'Turned off'], 'rpl.ev.recovered': ['恢复使用', 'Back on'], 'rpl.ev.model_off': ['模型暂时不走这里', 'Model left out here'],
  'rpl.ev.limit_learned': ['学到限额', 'Limits learned'], 'rpl.ev.no_line': ['模型没有线路', 'Model without a line'], 'rpl.ev.busy': ['池子忙', 'Pool busy'],
  'rpl.ev.admin': ['管理员操作', 'Administrator'],
  'rpl.ev.d.added': ['添加，带 {n} 把密钥', 'Added with {n} keys'], 'rpl.ev.d.rules': ['改了分流规则（{s}）', 'Rules changed ({s})'],
  'rpl.ev.d.changed': ['修改', 'Changed'], 'rpl.ev.d.key_added': ['加了密钥', 'Key added'], 'rpl.ev.d.new_key': ['换了密钥', 'Key replaced'],
  'rpl.ev.d.key_out': ['删了密钥', 'Key deleted'], 'rpl.ev.d.out': ['删除中转站', 'Relay deleted'], 'rpl.ev.d.on': ['管理员重新启用', 'Turned back on by an administrator'],
  'rpl.ev.d.moved': ['从“密钥设置”迁过来', 'Moved from the keys page'],
  // why a line was picked (the usage page)
  'rpl.route.sticky': ['同店固定线路', 'the store’s line'], 'rpl.route.sticky_n': ['同店固定线路的第 {n} 条', 'the store’s line no. {n}'],
  'rpl.route.weighted': ['按权重', 'by weight'], 'rpl.route.round_robin': ['轮流', 'in turn'], 'rpl.route.least_used': ['用得最少', 'least used'],
  'rpl.route.fastest': ['最快', 'fastest'], 'rpl.route.only': ['唯一线路', 'the only line'], 'rpl.route.pinned': ['指定线路', 'pinned'],
  'rpl.route.probe': ['试探冷却完的线路', 'trying a rested line'], 'rpl.route.soonest': ['全部冷却，挑最快恢复的', 'all resting: the soonest back'],
  'rpl.route.over': ['全部超限额，挑剩得最多的', 'all at their limit: the most left'],
  'ai.service_pool': ['现在走中转站池（{n} 条线路）', 'Now through the relay pool ({n} lines)'],
  'ai.f.relay_check': ['线路自动检查', 'Line check'], 'ai.f.assistant_debug': ['助手调试', 'Assistant debugging'],
  'ai.all_relays': ['全部中转站', 'Any relay'], 'ai.all_keys': ['全部密钥', 'Any key'],
  'ai.by_line': ['按线路', 'By line'], 'ai.by_line_hint': ['点一行只看它', 'Click a row to see only it'],
  'ai.c.relay': ['中转站', 'Relay'], 'ai.c.key': ['密钥', 'Key'], 'ai.c.rate': ['限流', 'Limited'], 'ai.c.switched': ['换走', 'Moved on'],
  'ai.c.hit': ['缓存命中', 'Cache hits'], 'ai.c.line': ['线路', 'Line'],
  'ai.old_line': ['旧记录 · {h}', 'Before the pool · {h}'], 'ai.switches': ['换过 {n} 次', 'moved {n}×'], 'ai.moved_on': ['换走了', 'moved on'],
  'ai.d.trail': ['这次调用的经过', 'How this call went'],
  'ai.d.trail_step': ['第 {n} 次请求发给 {line}（{why}）', 'Request {n} to {line} ({why})'],
  'ai.d.line': ['线路', 'Line'], 'ai.d.ratio': ['倍率 {n}', 'ratio {n}'], 'ai.call_group': ['调用 {g}', 'call {g}'], 'ai.only_call': ['只看这次调用的请求', 'Only this call'],
})

export interface RelayKey {
  id: number; hint: string; note: string; rpm: number | null; tpm: number | null; daily_usd: number | null; max_inflight: number | null
  enabled: boolean; state: string; state_reason: string; state_at: string | null; next_check_at: string | null
  cool_until: string | null; cool_reason: string; learned_rpm: number | null; learned_tpm: number | null; unreadable: boolean
  status: string; cool_left: number; minute_requests: number; minute_tokens: number; limit_rpm: number; limit_tpm: number; inflight: number
  calls: number; failed: number; cost_usd: number; millis: number; cache_hit: number | null; today_spent: number
}
export interface Relay {
  id: number; name: string; kind: 'relay' | 'anthropic'; protocol: 'anthropic' | 'openai'; base_url: string; url: string; plain: boolean
  tier: number; weight: number; models_mode: 'all' | 'list'; models: string[]; model_map: Record<string, string>
  fetched_models: string[]; fetched_at: string | null; price_ratio: number; can_pdf: boolean | null; can_batch: boolean | null
  web_model: string; web_only: boolean; web_ok: boolean | null; chat_ok: boolean
  tested_at: string | null; test_ok: boolean | null; enabled: boolean; note: string; updated_at: string; updated_by: string
  mismatch: number | null; keys: RelayKey[]
}
export interface Rules {
  strategy: string; sticky: boolean; max_switch: number; rate_cool: number; error_cool: number; reserve: number; busy_at: number
  merchant_share: number; check_minutes: number; mismatch: number
}
export interface PoolAlert { kind: string; relay?: string; relay_id?: number; key_id?: number; hint?: string; state?: string; reason?: string; model?: string; features?: string[]; pct?: number }
export interface Pool {
  relays: Relay[]
  summary: { lines: number; ok: number; cooling: number; off: number; minute_tokens: number; minute_limit: number; busy_pct: number
    calls: number; switched: number; failed: number; cost_usd: number; peak_tokens: number; peak_limit: number; headroom: number | null; suggest: boolean }
  alerts: PoolAlert[]
  env?: { source: string; protocol: string; url: string }
  rules: Rules
}
export interface TestResult {
  ok: boolean; error: string; error_code: string; http_status: number; source: string; protocol: string; url: string; model: string
  served_model: string; reply: string; response_id: string; request_id: string; millis: number; input_tokens: number; output_tokens: number
  cost_usd: number | null; key_id?: number; relay_name?: string; key_hint?: string
}
export interface RelayTest { keys: TestResult[]; models: string[]; models_error?: string; can_pdf: boolean | null; can_batch: boolean | null; pool: Pool; tested_with: string; web?: string }
export interface RelayEvent { id: number; at: string; relay_id: number | null; relay_name: string; key_id: number | null; key_hint: string; kind: string; detail: string; model: string; call_id: number | null; actor_name: string }
export interface KeyDetail { key: RelayKey; relay: string; relay_id: number; minutes: { at: string; requests: number; tokens: number; failed: number }[]; events: RelayEvent[] }
export interface RelayBrief { id: number; name: string; tier: number; models_mode: string; lines: number }
export interface ModelLines { model: string; lines: number; relays: number[]; listed: boolean; features: string[] }
export interface RouteView {
  rules: Rules; webhook_set: boolean; webhook: string
  features: { feature: string; priority: 'realtime' | 'normal' | 'background'; cacheable: boolean }[]
  models: { items: ModelLines[]; open: string[]; relays: RelayBrief[] }; relays: RelayBrief[]
}

export const STRATEGIES = ['smart', 'weighted', 'round_robin', 'least_used', 'fastest']
export const EVENT_KINDS = ['cool', 'probe_ok', 'probe_fail', 'disabled', 'recovered', 'model_off', 'limit_learned', 'no_line', 'admin']

// a key's status in words
export function keyStatus(k: RelayKey): string {
  if (k.status === 'cooling') return t('rpl.st.cooling', { s: k.cool_left })
  return has('rpl.st.' + k.status) ? t('rpl.st.' + k.status) : k.status
}
export const statusTone = (s: string) => (s === 'ok' ? 'ok' : s === 'cooling' || s === 'probe' ? 'info' : s === 'off' || s === 'relay_off' ? '' : 'bad')

// why a line was picked
export function routeText(r: string): string {
  if (!r) return ''
  const m = /^sticky:(\d+)$/.exec(r)
  if (m) return t('rpl.route.sticky_n', { n: m[1] })
  return has('rpl.route.' + r) ? t('rpl.route.' + r) : r
}

// what the record says, in words where the server wrote a fixed phrase
export function eventDetail(e: RelayEvent): string {
  const d = e.detail
  const fixed: Record<string, string> = { changed: 'rpl.ev.d.changed', 'key added': 'rpl.ev.d.key_added', 'new key': 'rpl.ev.d.new_key',
    'key taken out': 'rpl.ev.d.key_out', 'taken out': 'rpl.ev.d.out', 'turned back on': 'rpl.ev.d.on', 'moved from the keys page': 'rpl.ev.d.moved' }
  if (fixed[d]) return t(fixed[d])
  let m = /^added with (\d+) keys$/.exec(d)
  if (m) return t('rpl.ev.d.added', { n: m[1] })
  m = /^rules changed: (\w+)$/.exec(d)
  if (m) return t('rpl.ev.d.rules', { s: has('rpl.r.s.' + m[1]) ? t('rpl.r.s.' + m[1]).split('：')[0].split(':')[0] : m[1] })
  if (e.kind === 'no_line') return d.split(',').filter(Boolean).map(f => (has('ai.f.' + f) ? t('ai.f.' + f) : f)).join('、')
  return d
}

// "123 / 400" style numbers of a key's minute
export const limitText = (used: number, limit: number, tok: boolean) => (tok ? tokens(used) : String(used)) + (limit ? ' / ' + (tok ? tokens(limit) : String(limit)) : '')
export const pctOf = (used: number, limit: number) => (limit > 0 ? Math.min(100, Math.round((used * 100) / limit)) : 0)
