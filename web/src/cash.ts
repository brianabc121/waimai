// The cash tables of the countries (docs/CASH_CHANGE_DESIGN.md §5.1, batch
// 2): the quick amounts of every cash box come from the notes of the store's
// country, once the platform checked its table; before that from the
// currency (round tens, hundreds). And what the customer says they will pay
// with (§5.3): only their word, the rider works out the change from it.
import { get } from './api'
import { extend, money, t } from './i18n'
import { cashRound, type CashRule } from './cashKeys'
import type { PayOptions } from './types'

export { cashKeys, cashRound, type CashRule } from './cashKeys'

extend({
  // the customer's "what will you pay with" (mockup 04), the desk's too
  'cc.tender': ['你会用多少钱付？', 'What will you pay with?'],
  'cc.tender_hint': ['骑手好准备零钱，不选也可以', 'So the rider brings change; you can skip it'],
  'cc.tender_staff': ['顾客用多少钱付', 'Customer pays with'],
  'cc.exact': ['刚好 {s}', 'Exact {s}'],
  'cc.other': ['其他金额', 'Other'],
  'cc.other_ph': ['不少于 {s}', 'At least {s}'],
  'cc.none': ['不说', 'Skip'],
  'cc.short': ['不能少于 {s}', 'At least {s}'],
  'cc.unread': ['金额只写数字，不要逗号和货币符号，例如 1000', 'Digits only, with no comma or currency sign, like 1000'],
  // what the rider and the desk see
  'cc.says': ['顾客说用 {s} 付，要找 {c}', 'Customer pays with {s}: {c} change'],
  'cc.says_exact': ['顾客说用 {s} 付，刚好', 'Customer pays with {s}: exact'],
  'cc.says_short': ['顾客说用 {s} 付，不够了，还差 {c}，先联系顾客', 'Customer said {s}: {c} short now, call them first'],
  'cc.err.TENDER_SHORT': ['应付变了，用来付的钱不能少于 {s}', 'The amount changed: pay with at least {s}'],
  // cash taken to the smallest unit (§5.2)
  'cc.off': ['现金凑整，已抹去 {s}', 'Cash rounded: {s} off'],
  'cc.up': ['按当地规则凑整，多收 {s}', 'Rounded up by the local rule: {s} more'],
  'cc.rc': ['现金凑整', 'Cash rounding'],
  'cc.take': ['现金收 {s}', 'Take {s} in cash'],
  // the store's switch (pay settings)
  'cc.set_round': ['现金收款凑整', 'Round cash payments'],
  'cc.set_round_hint': ['收现金时凑到 {unit}（{mode}）。凑掉的钱由店里出，对账里单独一行“现金凑整”；扫码、刷卡、余额付不凑。', 'Cash is taken to {unit} ({mode}). What is rounded off is the store\'s, shown on its own line in the reconciliation; online, card and balance payments are not rounded.'],
  'cc.mode.down': ['向下，顾客不多付', 'down: the customer never pays more'],
  'cc.mode.nearest': ['按当地规则四舍五入', 'to the nearest, as the local rule says'],
  'cc.set_round_none': ['平台还没核对本国的现金表，现在收现金不凑整。', 'The platform has not checked this country\'s cash table yet: cash is not rounded for now.'],
})

// cashOffLine says by how much the cash was (or will be) rounded: off, or more when rounded up
export function cashOffLine(off: number, currency: string): string {
  return off > 0 ? t('cc.off', { s: money(off, currency) }) : off < 0 ? t('cc.up', { s: money(-off, currency) }) : ''
}


// cashTakeLine is what the desk reads of an unpaid order paid in cash, when
// taking it to the smallest unit changes it: "现金收 ₱174.00 · 已抹去 ₱0.48".
export function cashTakeLine(o: { payment_status: string; pay_type?: string; cash_due?: number; cash_off?: number; currency: string }): string {
  if (o.payment_status !== 'unpaid' || !o.cash_off || o.cash_due == null || (o.pay_type && o.pay_type !== 'cash')) return ''
  return `${t('cc.take', { s: money(o.cash_due, o.currency) })} · ${cashOffLine(o.cash_off, o.currency)}`
}

// payCashOff is what cash of due is taken off by at a counter of the store
// whose pay options these are (§5.2, LQ4): 0 when the store turned it off or
// the platform has not checked its country's table.
export function payCashOff(due: number, o: PayOptions | null | undefined): number {
  return o?.cash_rounding ? cashRound(due, o.cash_unit, o.cash_mode) : 0
}

// a store's table, asked once a page
const rules = new Map<number, Promise<CashRule | null>>()
export function cashRule(branchId: number): Promise<CashRule | null> {
  let r = rules.get(branchId)
  if (!r) {
    r = get<CashRule>(`/cash-rules?branch_id=${branchId}`).catch(() => { rules.delete(branchId); return null })
    rules.set(branchId, r)
  }
  return r
}


// tenderLine is what the rider and the desk read of the customer's word, or
// '' when they said nothing; short when it no longer covers what is due.
export function tenderLine(tender: number | null | undefined, due: number, currency: string): { text: string; short: boolean } {
  if (!tender || due <= 0) return { text: '', short: false }
  const s = money(tender, currency)
  if (tender < due) return { text: t('cc.says_short', { s, c: money(due - tender, currency) }), short: true }
  if (tender === due) return { text: t('cc.says_exact', { s }), short: false }
  return { text: t('cc.says', { s, c: money(tender - due, currency) }), short: false }
}
