// The platform's "粘贴识别" page (docs/ADDRESS_PASTE_DESIGN.md section 12):
// what the server sends, and the page's words (the back office is in
// Chinese and English only).
import { extend } from '../../i18n'
import type { PasteField, PasteForce, PasteResult } from '../../paste'

export type FieldKey = 'name' | 'phone' | 'address' | 'unit' | 'note'
export const FIELDS: FieldKey[] = ['name', 'phone', 'address', 'unit', 'note']

export interface PasteSettings { model_on: boolean; model: string; customer_day: number; store_day: number; chat_line: boolean; updated_at?: string }
export interface PasteRow { key: string; n: number; saved: number; changed: Record<FieldKey, number> }
export interface PasteStats {
  days: number; total: number; customer: number; desk: number; saved: number; unchanged: number
  model: number; model_ok: number; limited: number; cost_usd: number; millis: number; model_millis: number; reported: number
  found: Record<FieldKey | 'point', number>; langs: PasteRow[]; countries: PasteRow[]; settings: PasteSettings; cases: number
}
export interface PasteWant { name: string; title: string; phone: string; alt: string[]; address: string; details: string; unit: string; note: string; point: number[] | null }
export interface PasteFinal { name: string; phone: string; place: string; unit: string; note: string }
export interface PasteReport {
  id: number; parse_id: number; at: string; expires: string; customer: string; store: string; city: string; changed: string[]
  text: string; country: string; lang: string; kinds: PasteForce[]; said: PasteForce[] | null
  fields: PasteResult['fields']; alt: PasteField[] | null; unused: [number, number][] | null; final: PasteFinal | null
  draft: { text: string; country: string; want: PasteWant; from: number }
}
export interface PasteCase { id: number; lang: string; country: string; text: string; want: PasteWant; added_at: string; got: PasteResult['fields']; wrong: string }

// a report as a reading, for the colours (paste.ts parts)
export const asResult = (r: PasteReport): PasteResult => ({
  fields: r.fields, alt: r.alt, unused: r.unused, places: [], member: null, cut: false, n: r.text.length,
})

// the languages by their own names (address_parse_stats.go pasteLang)
const LANGS: Record<string, string> = {
  zh: '中文', en: 'English', ja: '日本語', ko: '한국어', th: 'ไทย', ar: 'العربية', my: 'မြန်မာ', km: 'ខ្មែរ', vi: 'Tiếng Việt', fr: 'Français',
}
export const langName = (k: string) => LANGS[k] ?? ''

export const pct = (a: number, b: number) => (b ? (Math.round((a * 1000) / b) / 10).toFixed(1) + '%' : '—')
export const secs = (ms: number) => (ms / 1000).toFixed(2)

extend({
  'ad.paste.nav': ['粘贴识别', 'Paste reading'],
  'ad.paste.d7': ['最近 7 天', 'Last 7 days'], 'ad.paste.d30': ['30 天', '30 days'],
  'ad.paste.model': ['模型兜底', 'Model fallback'], 'ad.paste.limits': ['每人每天 {c} 次 · 每店每天 {s} 次', '{c} a customer a day · {s} a store a day'],
  'ad.paste.edit': ['修改', 'Change'], 'ad.paste.save': ['保存', 'Save'], 'ad.paste.cancel': ['取消', 'Cancel'],
  'ad.paste.model_name': ['模型', 'Model'], 'ad.paste.c_day': ['每个顾客每天', 'A customer a day'], 'ad.paste.s_day': ['每家店每天', 'A store a day'],
  'ad.paste.model_hint': ['规则拿不准时才问模型（号码先换成占位符，只走勾了“可处理顾客聊天”的线路）；模型给的都标“请核对”，超了上限只用规则。',
    'The model is asked only when the rules are not sure (numbers hidden, only lines marked for customers’ chats); what it gives is marked “Check”; past the limits only the rules read.'],
  'ad.paste.no_line': ['模型兜底开着，但没有勾了“可处理顾客聊天”的线路，现在不会问模型。去“模型接入”勾一条。',
    'The fallback is on but no line is marked for customers’ chats, so the model is not asked. Mark one under Model lines.'],
  'ad.paste.n_total': ['识别次数', 'Pastes read'], 'ad.paste.n_total_sub': ['顾客 {c} · 店员 {d}', 'customers {c} · staff {d}'],
  'ad.paste.n_unchanged': ['保存前没改', 'Saved unchanged'], 'ad.paste.n_unchanged_sub': ['至少一项被改：{p} · 保存了 {n} 次', 'at least one changed: {p} · {n} saved'],
  'ad.paste.n_model': ['用了模型', 'Model asked'], 'ad.paste.n_model_sub': ['占 {p} · 花费 {c}', '{p} of all · cost {c}'],
  'ad.paste.n_limited': ['超上限没问 {n} 次', '{n} not asked (limit)'], 'ad.paste.usage': ['看 Token 用量', 'Token usage'],
  'ad.paste.n_time': ['平均用时', 'Average time'], 'ad.paste.n_time_v': ['{s} 秒', '{s} s'], 'ad.paste.n_time_sub': ['用模型的 {s} 秒', 'with the model {s} s'],
  'ad.paste.n_reports': ['识别得不对', 'Read wrong'], 'ad.paste.n_reports_sub': ['原文加密，7 天后删', 'Text sealed, deleted after 7 days'],
  'ad.paste.found': ['认出率', 'Found'], 'ad.paste.point': ['地图链接/坐标', 'Map link'],
  'ad.paste.changed': ['保存前被改掉的比例', 'Changed before saving'], 'ad.paste.by_lang': ['按语言', 'By language'], 'ad.paste.by_country': ['按国家', 'By country'],
  'ad.paste.c_key_lang': ['语言', 'Language'], 'ad.paste.c_key_country': ['国家', 'Country'], 'ad.paste.c_n': ['次数', 'Pastes'], 'ad.paste.c_saved': ['保存', 'Saved'],
  'ad.paste.f.name': ['姓名', 'Name'], 'ad.paste.f.phone': ['手机号', 'Phone'], 'ad.paste.f.unit': ['门牌', 'Unit'], 'ad.paste.f.address': ['地址（没选候选）', 'Address (not a suggestion)'],
  'ad.paste.f.note': ['备注', 'Note'], 'ad.paste.other': ['其他', 'Other'], 'ad.paste.none': ['这段时间还没有人用粘贴识别', 'Nobody pasted in this time'],
  'ad.paste.changed_hint': ['按保存了的算：顾客保存地址、店员下单前改了这一项的比例。', 'Of the pastes saved (an address saved, an order placed): how often this field was changed by hand.'],
  'ad.paste.reports': ['识别得不对（顾客反馈）', 'Read wrong (customers said)'], 'ad.paste.no_reports': ['没有顾客反馈', 'No reports'],
  'ad.paste.customer': ['顾客 {p}', 'Customer {p}'], 'ad.paste.expires': ['{d} 删除', 'deleted {d}'],
  'ad.paste.final': ['顾客最后存的：', 'The customer saved: '], 'ad.paste.no_final': ['顾客还没保存', 'Not saved yet'],
  'ad.paste.final_place': ['地点 {v}', 'place {v}'], 'ad.paste.final_unit': ['门牌 {v}', 'unit {v}'], 'ad.paste.final_name': ['姓名 {v}', 'name {v}'],
  'ad.paste.final_note': ['备注 {v}', 'note {v}'], 'ad.paste.changed_f': ['保存前改了：{f}', 'Changed before saving: {f}'],
  'ad.paste.to_case': ['加进测试集', 'Add to cases'], 'ad.paste.delete': ['删掉', 'Delete'], 'ad.paste.delete_q': ['删掉这条反馈？原文马上删除。', 'Delete this report? Its text goes at once.'],
  'ad.paste.case_title': ['加进测试集：写出正确答案', 'Add to cases: the right reading'],
  'ad.paste.case_hint': ['号码已经换成假的。测试集会一直保存：名字、门牌如果是真的，请改成假的再加（正确答案跟着改）。加好后这条反馈就删掉。',
    'The numbers are made up already. Cases are kept: change a real name or unit to a made-up one (and the answer with it) before adding. The report is deleted then.'],
  'ad.paste.case_text': ['原文', 'Text'], 'ad.paste.case_country': ['店铺国家', 'Store’s country'], 'ad.paste.w.alt': ['其他号码（空格分开）', 'Other numbers (spaces between)'],
  'ad.paste.w.phone': ['手机号（+区号）', 'Phone (with +code)'], 'ad.paste.w.address': ['地址（不含门牌）', 'Address (no unit)'],
  'ad.paste.cases': ['测试集（平台自己的）', 'The platform’s cases'], 'ad.paste.cases_sum': ['{n} 条，现在的规则对 {ok} 条', '{n} cases, {ok} read right now'],
  'ad.paste.export': ['导出（给开发加进自动测试）', 'Export (for the automatic tests)'], 'ad.paste.no_cases': ['还没有。顾客反馈里点“加进测试集”。', 'None yet. Use “Add to cases” on a report.'],
  'ad.paste.ok': ['对', 'Right'], 'ad.paste.wrong': ['不对：{w}', 'Wrong: {w}'], 'ad.paste.delete_case_q': ['删掉这个测试？', 'Delete this case?'],
  'ad.paste.saved_ok': ['已保存', 'Saved'], 'ad.paste.case_added': ['已加进测试集', 'Added'],
})
