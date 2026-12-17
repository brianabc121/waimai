// The message assistant on the platform's pages (docs/MESSAGE_ASSISTANT_DESIGN.md §8, §9):
// platform support's kinds of request, and the /admin/assistant page. [zh, en] only.
import { del, get, post, put } from '../../api'
import { extend, has, t } from '../../i18n'
import type { AssistCase, AssistFAQ, AssistStats, AssistTryLine, AssistTryOut } from '../../assist'
import { intentName } from '../../assist'

extend({
  'ast.si.complaint': ['投诉商家', 'Complaint about a store'], 'ast.si.order_issue': ['订单问题', 'Order problem'], 'ast.si.account': ['账号和登录', 'Account and sign-in'],
  'ast.si.payment': ['付款', 'Payment'], 'ast.si.suggestion': ['建议', 'Suggestion'], 'ast.si.other': ['其他', 'Other'],
  'ast.si.onboarding': ['入驻和资料', 'Joining and store details'], 'ast.si.howto': ['后台怎么用', 'Using the back office'], 'ast.si.billing': ['对账和账单', 'Reconciliation and bills'],
  'ast.si.account_staff': ['账号和员工权限', 'Accounts and staff permissions'], 'ast.si.platforms': ['外卖平台对接', 'Delivery platforms'], 'ast.si.bug': ['功能问题和报错', 'Bugs and errors'],
  'aa.title': ['消息助手', 'Message assistant'],
  'aa.sub': ['顾客或商家发来消息时，智能助手先接待、问清需求，整理好再交给店员或平台客服。所有调用都走模型接入（中转站），用量记在“Token 用量”。',
    'The assistant answers customers and stores first, asks what is needed and hands a summary on. Every call goes through the model service and shows in token usage.'],
  'aa.tab.settings': ['设置', 'Settings'], 'aa.tab.faqs': ['平台问答', 'Platform FAQ'], 'aa.tab.quality': ['接待质量', 'Quality'],
  'aa.no_model': ['还没有接入模型服务，助手不会接待。先去“模型接入”填好中转站。', 'No model service is set up, so the assistant will not answer. Set up the relay first.'],
  'aa.to_model': ['去模型接入 →', 'Model service →'],
  'aa.no_chat_line': ['没有勾“可处理顾客聊天”的线路，助手不会接待，顾客消息都交给店员。只给官方直连或书面承诺不保留数据的中转站勾上。', 'No line is marked to take customers\' chats, so the assistant will not answer and every message goes to the staff. Mark only the makers\' own services or relays that promised in writing to keep nothing.'],
  'aa.to_relays': ['去中转站 →', 'Relays →'],
  'aa.store_on': ['店铺消息助手', 'Store message assistant'], 'aa.store_on_hint': ['打开后，所有门店默认开启（门店可以自己关）', 'When on, every store has it unless the store turns it off'],
  'aa.support_on': ['平台客服助手', 'Support assistant'], 'aa.support_on_hint': ['在平台客服会话里先接待顾客和商家', 'Answers customers and stores first in platform support'],
  'aa.model': ['模型', 'Model'], 'aa.models_moved': ['每一步用什么模型改到“模型分工”里选', 'The model of every step is chosen on the models tab'],
  'aa.daily_cases': ['每店每天最多接待', 'Requests per store per day'], 'aa.daily_tokens': ['每店每天 token 上限', 'Tokens per store per day'],
  'aa.monthly_tokens': ['平台每月 token 上限', 'Tokens per month, whole platform'], 'aa.monthly_hint': ['0 表示不限', '0 means no limit'],
  'aa.max_turns': ['一次咨询最多回复', 'Replies per request at most'], 'aa.prompt': ['提示词版本', 'Prompt version'], 'aa.prompt_hint': ['改提示词要发版，不在页面上改', 'Prompts change with a release, not here'],
  'aa.default': ['默认 {v}', 'Default {v}'], 'aa.saved': ['已保存', 'Saved'],
  'aa.learning_moved': ['自动学习、顾客记忆、主动提活动的默认值和提示词版本移到了“学习”标签', 'Learning, customer memory, the offers\' default and the prompt version moved to the learning tab'],
  // what it remembers of the customers (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §6, §10)
  'aa.memory_on': ['顾客记忆', 'Customer memory'],
  'aa.memory_on_hint': ['助手记住顾客自己说过的口味、忌口、过敏和送餐要求（默认开，门店可以自己关）。关了不再记，也不再用已经记下的。',
    'The assistant keeps what customers said of their tastes, allergies and delivery wishes (on by default; a store may turn it off). Off: nothing new is kept and nothing kept is used.'],
  'aa.support_people': ['平台客服最多记住几位顾客', 'Customers support remembers at most'],
  'aa.support_people_hint': ['满了删最久没来聊的那位。门店的上限在“知识库上限”里设。默认 {v}', 'When full, the one who wrote longest ago is forgotten. Stores\' caps are on the knowledge limits tab. Default {v}'],
  'aa.mem_title': ['助手记得', 'The assistant remembers'], 'aa.mem_own': ['顾客自己说的', 'In their own words'],
  'aa.mem_empty': ['平台客服还没有记下这位顾客什么。', 'Support remembers nothing of this customer yet.'],
  'aa.mem_off': ['平台关了顾客记忆，现在不记也不用。', 'Customer memory is off: nothing is kept or used.'],
  'aa.mem_del_all': ['全部删除', 'Delete all'], 'aa.mem_del_all_confirm': ['删除平台客服记得的这位顾客的全部信息？', 'Delete everything support remembers of this customer?'],
  'kb.a.memory_items': ['每位顾客最多记几条', 'Kept per customer at most'], 'kb.a.max_people': ['每店最多记住几位顾客', 'Customers a store remembers at most'],
  'kb.a.people': ['记得 {n} / {max} 位顾客', '{n} / {max} customers remembered'], 'kb.a.dropped': ['这周满了删了 {n} 位', '{n} forgotten this week as it was full'],
  'aa.faq_hint': ['平台客服助手的知识：怎么登录、收不到验证码、怎么入驻、后台功能在哪、付款方式。最多 200 条。', 'What the support assistant knows: signing in, codes, joining, where things are, payment. 200 at most.'],
  'aa.faq_add': ['添加问答', 'Add one'], 'aa.faq_q': ['问题', 'Question'], 'aa.faq_a': ['回答', 'Answer'], 'aa.faq_none': ['还没有平台问答', 'No questions yet'],
  'aa.faq_del': ['删除这条问答？', 'Delete this one?'],
  'aa.try': ['试一试（当顾客问平台客服）', 'Try it (ask support as a customer)'], 'aa.try_ph': ['问一句…', 'Ask something…'],
  'aa.kind': ['对象', 'Who'], 'aa.k.store': ['店铺助手', 'Store assistant'], 'aa.k.support': ['平台客服助手', 'Support assistant'], 'aa.k.all': ['全部', 'All'],
  'aa.days': ['最近 {n} 天', 'Last {n} days'],
  'aa.q.cases': ['接待次数', 'Requests'], 'aa.q.handed': ['交给人的比例', 'Handed on'], 'aa.q.asked': ['顾客主动找人', 'Asked for a person'],
  'aa.q.answered': ['助手直接答完', 'Answered by the assistant'], 'aa.q.turns': ['平均几轮问完', 'Turns per request'], 'aa.q.good': ['店员评“总结准”', 'Summaries rated right'],
  'aa.q.first': ['平均第一条回复用时', 'First reply after'], 'aa.q.tokens': ['本期 token 用量', 'Tokens in this period'], 'aa.q.at_cap': ['今天到上限的门店', 'Stores at today\'s cap'],
  'aa.q.to_usage': ['看用量明细 →', 'Usage details →'],
  'aa.reasons': ['交接原因', 'Why it handed on'], 'aa.by_day': ['按天', 'By day'], 'aa.day': ['日期', 'Day'], 'aa.handed_n': ['交给人', 'Handed on'],
  'aa.stores': ['按门店', 'By store'], 'aa.store': ['门店', 'Store'], 'aa.merchant': ['商户', 'Merchant'], 'aa.bad': ['评“不准”', 'Rated wrong'], 'aa.tokens': ['token', 'Tokens'],
  'aa.cases': ['被评“不准”的咨询', 'Requests rated wrong'], 'aa.cases_all': ['全部咨询', 'All requests'], 'aa.no_cases': ['没有', 'None'],
  'aa.case': ['咨询 #{id}', 'Request #{id}'], 'aa.case_note': ['只读，打开会记进操作记录', 'Read-only; opening it is written to the audit trail'],
  'aa.open_chat': ['在“所有会话”里打开 →', 'Open in all conversations →'], 'aa.open_support': ['在平台客服里打开 →', 'Open in platform support →'],
  'aa.from.customer': ['顾客', 'Customer'], 'aa.from.store': ['门店', 'Store'], 'aa.from.platform': ['平台客服', 'Support'], 'aa.from.assistant': ['助手', 'Assistant'],
  'aa.ms': ['{n} 秒', '{n} s'],
})

// the name of a kind of request in platform support (a store's kinds otherwise)
export const supportIntent = (k: string) => (has('ast.si.' + k) ? t('ast.si.' + k) : intentName(k))

export interface AdminAssistant {
  settings: Record<string, string>; defaults: Record<string, string>; prompt_version: number; model_service: boolean; chat_line: boolean
}
export interface CaseLine { id: number; sender: 'customer' | 'store' | 'platform' | 'assistant'; kind: string; body: string; order_no: string; public_no: string; sent_at: string }
export interface AdminCase extends AssistCase { messages: CaseLine[] }

export const adminAssistant = () => get<AdminAssistant>('/admin/assistant')
export const saveAdminAssistant = (settings: Record<string, string>) => put<AdminAssistant>('/admin/assistant', { settings })
export const adminFAQs = () => get<{ faqs: AssistFAQ[] }>('/admin/assistant/faqs')
export const saveAdminFAQ = (f: Partial<AssistFAQ>) => f.id ? put<AssistFAQ>(`/admin/assistant/faqs/${f.id}`, f) : post<AssistFAQ>('/admin/assistant/faqs', f)
export const deleteAdminFAQ = (id: number) => del(`/admin/assistant/faqs/${id}`)
export const adminAssistStats = (kind: string, days: number) => get<AssistStats>(`/admin/assistant/stats?kind=${kind}&days=${days}`)
export const adminAssistCases = (kind: string, rating: string, page: number) =>
  get<{ cases: AssistCase[]; total: number }>(`/admin/assistant/cases?kind=${kind}&rating=${rating}&page=${page}&page_size=20`)
export const adminAssistCase = (id: number) => get<AdminCase>(`/admin/assistant/cases/${id}`)
export const adminAssistTry = (messages: AssistTryLine[]) => post<AssistTryOut>('/admin/assistant/try', { messages })
export const supportThreadRef = (thread: number, msg: number) => get<{ party: string; client_msg_id?: string }>(`/admin/support-threads/${thread}?msg=${msg}`)
