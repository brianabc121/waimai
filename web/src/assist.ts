// The message assistant (docs/MESSAGE_ASSISTANT_DESIGN.md): an AI that
// answers a customer first, asks what is needed, and hands a summary to the
// staff. This module holds its API and the texts the store's pages and the
// customer's chat share; the platform's pages add their own.
import { del, get, post, put } from './api'
import { extend, t } from './i18n'
import type { AssistCard } from './chat'

export interface AssistField { key: string; label: string; value: string; src: number[]; verified: boolean }
export interface AssistNext { kind: 'open_order' | 'refund_item' | 'change_address' | 'reply' | 'call'; order?: string; order_id?: number }
export interface AssistSummary {
  title: string; intent: string; urgent: boolean; fields: AssistField[]; missing: string[]; answered: string[]; next: AssistNext[]
  reply: string; reply_store: string; lang: string; inferred?: boolean
}
// AssistCase is one inquiry with what the assistant gathered, as the card shows it.
export interface AssistCase {
  id: number; kind: 'store' | 'support'; status: 'active' | 'confirming' | 'pending' | 'handling' | 'answered' | 'done'
  intent: string; urgent: boolean; lang: string; handoff_reason: string; confirmed: boolean | null; turns: number
  fields: AssistField[]; summary: AssistSummary | null; started_at: string; handed_at: string | null
  taken_by?: string; taken_at: string | null; done_by?: string; done_at: string | null; rating?: '' | 'good' | 'bad'; first_reply_ms: number | null
  msgs: Record<string, string> // this system's message id → the chat's own id (the "original words" link)
  thread_id?: number; store?: string; party?: string
}
export type AssistDo = 'take' | 'done' | 'resume' | 'feedback'

export interface AssistSettings {
  enabled: boolean; mode: 'instant' | 'idle' | 'closed'; idle_minutes: number; name: string; greeting: string
  intents: string[]; booking_questions: string[]; handoff_words: string[]; updated_at?: string | null; updated_by?: string; saved?: boolean
  // it may bring up one offer itself (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §5.3)
  promote: boolean
  // what it learns waits for the owner to adopt it (§7.4, off by default)
  learn_review: boolean
  // it remembers what customers say of themselves (§6, on by default)
  remember: boolean
}
export interface AssistFAQ { id: number; question: string; answer: string; sort: number }
export interface AssistPlatform { on: boolean; max_turns: number; daily_cases: number; memory?: boolean }
export interface AssistTryLine { from: 'customer' | 'assistant'; text: string }
export interface AssistTryOut {
  reply: string; choices: { t: string; a?: string }[]; picker: boolean; stage: string; intent: string; urgent: boolean
  fields: AssistField[]; handed?: string; held?: string
  // gate: closed by the code alone (a pleasantry); tier: the reply's tier (s, m, l)
  gate?: string; tier?: string; rewritten?: boolean
  // the cards under the reply, and the offer it brought up itself (§5.3, §5.4 of the second version)
  cards?: AssistCard[]; mentioned?: string
}
export interface AssistStats {
  from: string; cases: number; handed: number; answered: number; asked_staff: number; rated: number; good: number
  avg_turns: number; avg_first_reply_ms: number
  reasons?: Record<string, number>; days?: { day: string; cases: number; handed: number }[]
  stores?: { branch_id: number; store: string; merchant: string; cases: number; bad: number; tokens: number }[]
  tokens?: number; stores_at_cap?: number
}

// ---- a store ----
const sb = (bid: number) => `/merchant/branches/${bid}`
export const storeAssistant = (bid: number) => get<{ settings: AssistSettings; faqs: AssistFAQ[]; platform: AssistPlatform }>(`${sb(bid)}/assistant`)
export const saveStoreAssistant = (bid: number, s: AssistSettings) => put<AssistSettings>(`${sb(bid)}/assistant`, s)
export const saveStoreFAQ = (bid: number, f: Partial<AssistFAQ>) =>
  f.id ? put<AssistFAQ>(`${sb(bid)}/assistant/faqs/${f.id}`, f) : post<AssistFAQ>(`${sb(bid)}/assistant/faqs`, f)
export const deleteStoreFAQ = (bid: number, id: number) => del(`${sb(bid)}/assistant/faqs/${id}`)
export const storeAssistTry = (bid: number, messages: AssistTryLine[], lang = '', customerId = 0) =>
  post<AssistTryOut>(`${sb(bid)}/assistant/try`, { messages, lang, ...(customerId ? { customer_id: customerId } : {}) })
export const storeAssistStats = (bid: number) => get<AssistStats>(`${sb(bid)}/assistant/stats`)
export const storeChatCases = (bid: number, customerId: number) => get<{ cases: AssistCase[] }>(`${sb(bid)}/chats/${customerId}/cases`)
export const storeAssistAct = (bid: number, id: number, d: AssistDo, rating = '', note = '') => post<AssistCase>(`${sb(bid)}/assist-cases/${id}`, { do: d, rating, note })

// where a learnt piece under an assistant's message came from:
// "学到的 · 小林 11-28 的回复" (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §8.1)
export interface KBSource { id: number; origin: string; taught_by: string; at: string; question: string }
export const kbSources = (bid: number, ids: number[]) => get<{ sources: Record<string, KBSource> }>(`${sb(bid)}/assistant/kb-sources?ids=${ids.join(',')}`)
export function sourceLine(s: KBSource): string {
  const d = new Date(s.at)
  const day = `${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
  return s.taught_by ? t('kb.src_line', { who: s.taught_by, day }) : t('kb.src_line_anon', { day })
}

// ---- what it remembers of the customers (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §6) ----
// diet, allergy, habit, note: what the customer said of themselves; episode:
// one line on an inquiry; summary: older inquiries folded together
export type MemoryKind = 'diet' | 'allergy' | 'habit' | 'note' | 'episode' | 'summary'
export interface MemorySrc { id: number; client_msg_id: string; text: string; at: string }
export interface AssistMemory {
  id: number; kind: MemoryKind; text: string; status: 'active' | 'replaced'
  brand_id: number; brand?: string; branch_id: number; store?: string; case_id: number; said_at: string; created_at: string
  src: MemorySrc[] // the customer's own words it comes from
}
export interface MemoryPerson { customer_id: number; name: string; phone: string; items: number; last_msg_at: string }
export interface MyMemoryStore { branch_id: number; store: string; items: AssistMemory[] }
export const isFact = (m: AssistMemory) => m.kind !== 'episode' && m.kind !== 'summary'
// the card's line: what the customer said of themselves, allergies first, three at most
export const topFacts = (list: AssistMemory[], n = 3) =>
  list.filter(m => isFact(m) && m.status === 'active').sort((a, b) => Number(b.kind === 'allergy') - Number(a.kind === 'allergy') || b.said_at.localeCompare(a.said_at)).slice(0, n)
export const memoryDay = (at: string) => { const d = new Date(at); return `${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}` }
export const storeMemories = (bid: number, customerId: number) => get<{ memories: AssistMemory[]; on: boolean }>(`${sb(bid)}/chats/${customerId}/memories`)
export const deleteStoreMemory = (bid: number, customerId: number, id = 0) => del(`${sb(bid)}/chats/${customerId}/memories${id ? '/' + id : ''}`)
export const storeMemoryPeople = (bid: number) => get<{ people: MemoryPerson[] }>(`${sb(bid)}/assistant/memory-people`)
export const adminSupportMemories = (party: string) => get<{ memories: AssistMemory[]; on: boolean }>(`/admin/support/${party}/memories`)
export const adminDeleteSupportMemory = (party: string, id = 0) => del(`/admin/support/${party}/memories${id ? '/' + id : ''}`)
export const myMemories = () => get<{ stores: MyMemoryStore[] }>('/customer/assistant-memories')
export const forgetMyMemory = (id: number) => del(`/customer/assistant-memories/${id}`)
export const forgetMyStore = (branchId: number) => del(`/customer/assistant-memories?branch=${branchId}`)

// ---- the platform ----
export const adminSupportAssistAct = (party: string, id: number, d: AssistDo, rating = '') => post<AssistCase>(`/admin/support/${party}/cases/${id}`, { do: d, rating })

// The kinds of request, a store's (§5.3) then platform support's (§8.1).
export const STORE_INTENTS = ['order_status', 'aftersale', 'change_order', 'product', 'booking', 'invoice', 'store_info', 'other']
export const intentName = (k: string) => k ? t('ast.i.' + k) : ''
// What a list row says of a conversation's latest inquiry, and its colour.
export function assistTag(a: { status: string; intent: string; urgent: boolean; taken_by?: string } | undefined, kind = intentName): { text: string; cls: string } | null {
  if (!a) return null
  switch (a.status) {
    case 'active': case 'confirming': return { text: t('ast.st.active'), cls: 'bot' }
    case 'pending': return { text: `${t(a.urgent ? 'ast.urgent' : 'ast.st.pending')} · ${kind(a.intent || 'other')}`, cls: a.urgent ? 'urgent' : 'pending' }
    case 'handling': return { text: a.taken_by ? t('ast.st.handling', { name: a.taken_by }) : t('ast.st.handling_any'), cls: 'handling' }
    case 'answered': return { text: t('ast.st.answered'), cls: 'answered' }
  }
  return null
}

extend({
  // the cards under its messages (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §5.4)
  'ast.card.see': ['去看看', 'Have a look'], 'ast.card.order': ['去点单', 'Order now'], 'ast.card.offers': ['查看优惠', 'See offers'],
  'ast.card.off': ['暂时没货', 'Not available now'],
  'ast.card.for_both': ['外卖、自取可用', 'Delivery and pickup'], 'ast.card.for_delivery': ['外卖可用', 'Delivery only'], 'ast.card.for_pickup': ['自取可用', 'Pickup only'],
  // bringing up an offer (§5.3)
  'ast.s.promote': ['主动提活动', 'Mention offers'],
  'ast.s.promote_hint': ['顾客问商品或预订时，助手可以顺带提一个最相关的活动或券，每次咨询最多一次；顾客自己问活动时总会照实回答。',
    'When a customer asks about products or a booking, the assistant may mention the one most relevant offer or coupon, once per conversation. When customers ask about offers, it always answers.'],
  'ast.s.try_mentioned': ['主动提到了：{t}', 'It brought up: {t}'],
  // the customer's chat (§6)
  'ast.ai': ['AI 助手', 'AI assistant'], 'ast.default_name': ['智能助手', 'Assistant'],
  'ast.bar_on': ['智能助手接待中，需求整理好会交给店员', 'The assistant is noting your request for the staff'],
  'ast.bar_on_support': ['智能助手接待中，问题整理好会交给平台客服', 'The assistant is noting your question for support'],
  'ast.bar_handed': ['已交给店员，店员会在这里回复你', 'Handed to the staff. They will answer here.'],
  'ast.bar_handed_support': ['已交给平台客服，客服会在这里回复你', 'Handed to support. They will answer here.'],
  'ast.to_staff': ['找店员', 'Talk to staff'], 'ast.to_support': ['找人工客服', 'Talk to a person'],
  'ast.to_staff_text': ['我要找店员', 'I would like to talk to the staff'], 'ast.to_support_text': ['我要找人工客服', 'I would like to talk to a person'],
  'ast.privacy': ['部分回复由 AI 助手生成。', 'Some answers are written by an AI assistant.'],
  'ast.pick_order': ['点一张订单发给助手', 'Tap an order to send it'],
  'ast.nav': ['消息助手', 'Message assistant'],
  // the store's desk (§7.1)
  'ast.st.active': ['助手接待中', 'Assistant on it'], 'ast.st.pending': ['待处理', 'To handle'],
  'ast.st.handling': ['处理中 · {name}', 'Handling · {name}'], 'ast.st.handling_any': ['处理中', 'Handling'],
  'ast.st.answered': ['助手已答复', 'Assistant answered'], 'ast.st.done': ['已处理', 'Done'],
  'ast.urgent': ['紧急', 'Urgent'], 'ast.normal': ['一般', 'Normal'],
  'ast.f_need': ['待处理需求', 'Requests'], 'ast.f_bot': ['助手接待中', 'With assistant'],
  'ast.i.order_status': ['订单进度', 'Order status'], 'ast.i.aftersale': ['售后', 'After-sales'], 'ast.i.change_order': ['改单', 'Change an order'],
  'ast.i.product': ['商品咨询', 'Products'], 'ast.i.booking': ['预订和大单', 'Bookings and large orders'], 'ast.i.invoice': ['发票', 'Invoices'],
  'ast.i.store_info': ['门店信息', 'Store information'], 'ast.i.other': ['其他', 'Other'],
  'ast.r.confirmed': ['需求已问清', 'Request is clear'], 'ast.r.customer_request': ['顾客要找店员', 'Customer asked for staff'],
  'ast.r.staff': ['店员接手', 'Staff stepped in'], 'ast.r.sensitive': ['敏感话题', 'Sensitive topic'], 'ast.r.turns': ['问了太多轮', 'Too many turns'],
  'ast.r.no_reply': ['顾客没再回复', 'Customer went quiet'], 'ast.r.unsure': ['助手拿不准', 'Assistant unsure'],
  'ast.r.unavailable': ['助手暂时不可用', 'Assistant unavailable'], 'ast.r.not_taken': ['不由助手接待的类型', 'Kind the assistant does not take'],
  'ast.r.needs_staff': ['要店员来答', 'Needs the staff'], 'ast.reason': ['交接原因：{r}', 'Handed on: {r}'],
  'ast.card': ['顾客需求', 'Customer request'], 'ast.card_by': ['{time} 由智能助手整理 · 助手回复 {n} 次', 'Noted by the assistant at {time} · {n} replies'],
  'ast.collecting': ['助手还在问，整理好会提醒你。你一发消息，助手就不再插话。', 'The assistant is still asking and will tell you when it is ready. Once you write, it stops.'],
  'ast.summarizing': ['正在整理需求…', 'Writing up the request…'],
  'ast.fold': ['收起', 'Fold'], 'ast.unfold': ['展开', 'Open'],
  'ast.src': ['原话', 'Their words'], 'ast.inferred': ['助手推断，未核实', 'Inferred, not checked'], 'ast.no_src': ['这条消息已经不在聊天里了', 'That message is no longer in the chat'],
  'ast.missing': ['{what}：顾客没说', '{what}: not given'], 'ast.answered': ['助手已告诉顾客：{what}', 'The assistant told the customer: {what}'],
  'ast.confirmed': ['顾客已确认', 'Customer confirmed'], 'ast.not_confirmed': ['顾客没确认', 'Not confirmed'],
  'ast.next': ['建议下一步：{what}', 'Next step: {what}'], 'ast.n.open_order': ['打开订单 {no}', 'Open order {no}'], 'ast.n.refund_item': ['打开订单 {no} → 退货', 'Open order {no} → return items'],
  'ast.n.change_address': ['打开订单 {no} → 改资料', 'Open order {no} → edit details'], 'ast.n.reply': ['回复顾客', 'Answer the customer'], 'ast.n.call': ['打电话给顾客', 'Call the customer'],
  'ast.open_order': ['打开订单', 'Open order'],
  'ast.edit_order': ['打开订单改资料', 'Open and edit details'],
  'ast.suggest': ['建议回复（只填进输入框，不会自动发）', 'Suggested answer (fills the box, never sent by itself)'], 'ast.suggest_store': ['意思：{t}', 'Meaning: {t}'],
  'ast.fill': ['填入输入框', 'Fill in'], 'ast.copy': ['复制建议回复', 'Copy the answer'], 'ast.copied': ['已复制', 'Copied'],
  'ast.take': ['我来处理', 'I will handle it'], 'ast.done': ['已处理', 'Done'], 'ast.resume': ['让助手继续问', 'Let the assistant ask on'],
  'kb.src_line': ['学到的 · {who} {day} 的回复', 'Learnt · {who}\'s answer of {day}'], 'kb.src_line_anon': ['学到的 · {day} 店员的回复', 'Learnt · the staff\'s answer of {day}'],
  'kb.note_ph': ['写一句对的说法（可不写），助手会学', 'Write what is right (optional): the assistant learns it'],
  'kb.note_send': ['提交', 'Send'], 'kb.note_skip': ['不写了', 'Skip'],
  'ast.rate': ['总结准吗？', 'Was the summary right?'], 'ast.good': ['准', 'Right'], 'ast.bad': ['不准', 'Wrong'], 'ast.rated': ['谢谢，已记下', 'Thanks, noted'],
  'ast.err_state': ['这条需求已经有人处理了，已刷新', 'Someone else already acted on this; refreshed'],
  'ast.history': ['历史需求', 'Earlier requests'], 'ast.taken_line': ['{name} 接手了，智能助手已停止', '{name} took over; the assistant stopped'],
  'ast.staff_line': ['店员接手了，智能助手已停止', 'The staff took over; the assistant stopped'],
  'ast.toast': ['新的顾客需求：{kind}', 'New customer request: {kind}'], 'ast.toast_urgent': ['紧急顾客需求：{kind}', 'Urgent customer request: {kind}'],
  // the store's settings page (§7.4)
  'ast.s.sub': ['顾客发来消息时，智能助手先接待、问清需求，整理好再交给你。助手只读店铺资料、商品目录和订单状态，不会答应退款、优惠或改单。',
    'When a customer writes, the assistant answers first, asks what is needed and hands you a summary. It only reads the store, its products and order status, and never promises refunds, discounts or changes.'],
  'ast.s.on': ['开启消息助手', 'Turn on the message assistant'], 'ast.s.platform_on': ['平台已开通 · 本店每天最多接待 {n} 次', 'On for this platform · up to {n} requests a day here'],
  'ast.s.platform_off': ['平台还没有开通消息助手，开通后这里的设置才生效。', 'The platform has not turned the assistant on yet. These settings take effect once it does.'],
  'ast.s.mode': ['接待方式', 'When it answers'], 'ast.s.mode_instant': ['立即接待', 'Right away'],
  'ast.s.mode_instant_hint': ['顾客停顿 3 秒后回复；店员正在看这个会话时不抢答', 'Answers 3 seconds after the customer stops typing; waits while staff have the chat open'],
  'ast.s.mode_idle': ['没人回复时接待', 'When nobody answers'], 'ast.s.wait': ['等 {n} 分钟', 'after {n} min'],
  'ast.s.mode_closed': ['只在打烊时接待', 'Only while closed'], 'ast.s.mode_closed_hint': ['代替打烊自动回复', 'Instead of the automatic reply while closed'],
  'ast.s.name': ['助手名字', 'Assistant name'], 'ast.s.name_hint': ['顾客看到“店名 · 名字”，“AI 助手”标签一直都在。最多 12 个字。', 'Customers see "store · name", always with the "AI assistant" tag. 12 characters at most.'],
  'ast.s.greeting': ['第一句话', 'First sentence'],
  'ast.s.greeting_hint': ['必须保留“智能助手（AI）”这几个字；留空就用默认的，顾客用别的语言时自动换成对应语言。', 'Must keep the word "AI". Leave it empty for the standard sentence, which follows the customer\'s language.'],
  'ast.s.greeting_default': ['你好，我是{store}的{name}（AI），先帮你把需求记下来，店员会接着处理。', 'Hello, I am {store}\'s {name} (AI). I will note what you need and the staff will take it from there.'],
  'ast.s.needs_ai': ['第一句话必须保留“智能助手（AI）”，让顾客知道是 AI 在回复', 'The first sentence must say it is an AI, so customers know'],
  'ast.s.intents': ['要接待的需求类型', 'Kinds of request it takes'], 'ast.s.intents_hint': ['没勾的，助手只说一句“已记下”就交给店员', 'For the rest it says "noted" and hands over'],
  'ast.s.booking': ['预订和大单还要问：', 'Also ask for bookings:'], 'ast.s.add_q': ['添加问题', 'Add a question'], 'ast.s.q_ph': ['比如：需不需要投影', 'e.g. Do you need a projector?'],
  'ast.s.faqs': ['店铺问答', 'Store questions and answers'], 'ast.s.faqs_hint': ['{n} 条 · 只写门店语言，助手会用顾客的语言回答', '{n} · write them in the store\'s language; the assistant answers in the customer\'s'],
  'ast.s.add_faq': ['添加问答', 'Add one'], 'ast.s.q': ['问题，比如：有停车位吗？', 'Question, e.g. Is there parking?'], 'ast.s.a': ['回答', 'Answer'],
  'ast.s.faq_empty': ['还没有问答。把顾客常问的写进来，比如停车、包间、辣度。', 'None yet. Add what customers often ask: parking, private rooms, spiciness.'],
  'ast.s.faq_del': ['删除这条问答“{q}”？', 'Delete "{q}"?'],
  'ast.s.words': ['一律交给店员的话题', 'Topics that always go to the staff'], 'ast.s.words_hint': ['敏感话题已经默认包含，可以再加关键词（比如“包场”）', 'Sensitive topics are always included; add your own words (e.g. "private party")'],
  'ast.s.locked': ['过敏、食物中毒、受伤、报警、律师', 'Allergies, food poisoning, injuries, police, lawyers'], 'ast.s.add_word': ['添加关键词', 'Add a word'], 'ast.s.word_ph': ['关键词', 'Word'],
  'ast.s.try': ['试一试', 'Try it'], 'ast.s.try_hint': ['不会发给顾客，会计入用量', 'Nothing reaches a customer; counts as use'], 'ast.s.try_reset': ['重新开始', 'Start over'],
  'ast.s.try_empty': ['当自己是顾客，问一句试试。用的是这一页保存过的设置。', 'Ask as if you were a customer. It uses the settings saved on this page.'],
  'ast.s.try_ph': ['当顾客问一句…', 'Ask as a customer…'], 'ast.s.try_wait': ['助手正在想…', 'Thinking…'],
  'ast.s.try_handed': ['到这里会交给店员：{r}', 'Here it would hand over: {r}'],
  'ast.s.try_gate': ['这句是客套话，助手不回复，也不花 token', 'Just a pleasantry: the assistant stays quiet and spends no tokens'], 'ast.s.try_held': ['这句回答提到了金额或承诺，不会发给顾客，会交给店员', 'This answer named money or made a promise: it would not be sent, and the staff would take over'],
  'ast.s.state_off': ['未开启', 'Off'], 'ast.s.unsaved': ['有改动还没保存', 'Unsaved changes'], 'ast.s.more': ['更多设置', 'More settings'],
  'ast.s.preview': ['顾客看到的样子', 'What customers see'], 'ast.s.try_pick': ['点一个问题试试', 'Tap a question to try it'],
  'ast.s.month': ['本月', 'This month'], 'ast.s.st_cases': ['接待次数', 'Requests'], 'ast.s.st_handed': ['交给店员', 'Handed to staff'],
  'ast.s.st_answered': ['助手直接答完', 'Answered by the assistant'], 'ast.s.st_good': ['店员评“总结准”', 'Summaries rated right'],
  'ast.input_desk': ['输入消息，回车发送…（你一发消息，助手就不再插话）', 'Type a message, Enter to send… (once you write, the assistant stops)'],
})

extend({
  // what it remembers of the customers (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §6)
  'ast.mem.title': ['助手记得', 'The assistant remembers'], 'ast.mem.own_words': ['顾客自己说的', 'In their own words'],
  'ast.mem.said_by': ['这位顾客说过', 'This customer said'],
  'ast.mem.k.diet': ['口味', 'Taste'], 'ast.mem.k.allergy': ['过敏 · 只给店员看', 'Allergy · staff only'], 'ast.mem.k.habit': ['习惯', 'Habit'],
  'ast.mem.k.note': ['送餐', 'Delivery'], 'ast.mem.k.episode': ['以往需求的小结', 'An earlier request'], 'ast.mem.k.summary': ['更早的需求', 'Older requests'],
  'ast.mem.replaced': ['后来说法变了', 'Said otherwise later'],
  'ast.mem.del_all': ['全部删除', 'Delete all'], 'ast.mem.del_all_confirm': ['删除助手记得的这位顾客的全部信息？', 'Delete everything the assistant remembers of this customer?'],
  'ast.mem.empty': ['还没有记下什么。顾客在聊天里自己说的口味、忌口、送餐要求会记在这里。', 'Nothing yet. Tastes, things they avoid and delivery wishes the customer mentions in the chat are kept here.'],
  'ast.mem.off': ['现在没有在记：本店或平台关了“记住顾客的偏好”。', 'Not remembering now: the store or the platform turned "remember customers\' preferences" off.'],
  'ast.mem.src_text': ['顾客 {day} 的原话：{text}', 'Their words on {day}: {text}'],
  'ast.mem.hint': ['助手只记顾客自己说过的、和点单有关的事，不读会员备注。它说错了，直接插话纠正就行。', 'It only keeps what the customer said of themselves about ordering, and never reads member notes. If it gets something wrong, just write to the customer.'],
  'ch.info_open': ['顾客资料', 'Customer details'],
  // the customer's chat
  'ast.privacy_mem': ['部分回复由 AI 助手生成，助手会记住你在本店说过的偏好。', 'Some answers are written by an AI assistant, which remembers the preferences you shared with this store.'],
  'ast.privacy_mem_support': ['部分回复由 AI 助手生成，助手会记住你在这里说过的偏好。', 'Some answers are written by an AI assistant, which remembers the preferences you shared here.'],
  'ast.forgot_line': ['已删除助手记得的信息 · {time}', 'What the assistant remembered was deleted · {time}'],
  // the store's settings
  'ast.s.remember': ['记住顾客的偏好', 'Remember customers\' preferences'],
  'ast.s.remember_hint': ['顾客在聊天里自己说的口味、忌口、过敏和送餐要求，助手会记下来，下次少问几句，也在客户消息页右栏给店员看。只在本店用，180 天没再提自动删除；过敏只给店员看。',
    'Tastes, things to avoid, allergies and delivery wishes a customer mentions are kept, so the assistant asks less next time, and the staff see them beside the chat. Only this store uses them; they go after 180 days unless said again. Allergies are for the staff only.'],
  'ast.s.remember_platform_off': ['平台暂时关了顾客记忆，打开后这里才生效。', 'The platform has turned customer memory off for now; this takes effect once it is on.'],
  'ast.s.try_as': ['以某位顾客的身份试', 'Try as a customer'], 'ast.s.try_nobody': ['不带顾客记忆', 'No customer'],
  'ast.s.try_person': ['{name} · {phone} · 记得 {n} 条', '{name} · {phone} · {n} remembered'],
  'ast.s.try_as_hint': ['会带上助手记得的这位顾客的信息，方便你检查', 'Uses what the assistant remembers of them, so you can check it'],
  // the knowledge tab's use line
  'kb.u_people': ['记得的顾客 {n} / {max} 位', 'Customers remembered {n} / {max}'], 'kb.u_dropped': ['这 7 天因为满了删了 {n} 位', '{n} forgotten in the last 7 days as it was full'],
  // the customer's page "我的 > 隐私 > 店铺记得的信息"
  'memo.title': ['店铺记得的信息', 'What stores remember'],
  'memo.explain': ['商家的智能助手会记住你在聊天里自己说过的偏好，用来少问几句、提醒店员。只在那一家店用；180 天没再提会自动删除。',
    'A store\'s assistant remembers the preferences you mentioned in the chat, to ask less and to remind the staff. Only that store uses them; they go after 180 days unless you say them again.'],
  'memo.not': ['不会记：你没说过的推测、付款和金额、别人的信息。', 'Never kept: guesses about you, payments and amounts, other people\'s details.'],
  'memo.said': ['{day} 你说的', 'You said it on {day}'], 'memo.staff_only': ['只给店员看', 'Staff only'],
  'memo.allergy_note': ['助手不会凭这条说“可以吃”', 'The assistant never says "safe to eat" from this'],
  'memo.replaced': ['后来你说法变了，到期自动删除', 'You said otherwise later; it goes when it expires'],
  'memo.asked': ['你问过的事', 'Something you asked'],
  'memo.del_store': ['全部删除', 'Delete all'], 'memo.del_store_confirm': ['删除“{store}”记得的你的全部信息？', 'Delete everything "{store}" remembers of you?'],
  'memo.empty': ['还没有店铺记得你的信息。', 'No store remembers anything of you.'], 'memo.support': ['平台客服', 'Platform support'],
  'memo.deleted': ['已删除', 'Deleted'],
})
