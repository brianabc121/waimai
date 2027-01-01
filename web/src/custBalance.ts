// One customer's balance history at the store, from 余额 on the order details (brian 2026-12-29,
// docs/BALANCE_FIRST_DESIGN.md §13.7): topped up, spent, refunded in. It only reads what 财务 → 店铺余额 reads
// (wallet.view), asked by the customer's id so that no number is in an address. Texts are [zh, en].
import { branchCredit, type CreditEntry } from './credit'
import { branchStored, type StoredEntry } from './stored'
import { extend, has, t } from './i18n'

export interface BalanceRow { key: string; at: string; kind: string; order: number; no: string; by: string; note: string; cash: number; bonus: number }
export type BalanceTab = 'all' | 'topup' | 'spend' | 'other'
export const balanceTabs: BalanceTab[] = ['all', 'topup', 'spend', 'other']
export interface BalanceHistory { rows: BalanceRow[]; capped: boolean }

// ---- the rows (web/tests/custbalance.test.mjs) ----
const DAY = 86_400_000
// the server reads at most 366 days at a time, and gives the latest 300 changes of stored value
const YEAR = 364, STORED_MAX = 300
const sameKind: Record<string, string> = { stored_spend: 'spend', stored_return: 'return', stored_refund: 'refund' }
export const tabOf = (kind: string): BalanceTab => kind === 'topup' || kind === 'topup_revoke' || kind === 'stored_cashout' ? 'topup'
  : kind === 'spend' || kind === 'return' ? 'spend' : 'other'

// The refund balance and stored value are booked apart, so an order paid from both is two entries: those of one
// order and one kind within a few seconds are one row. cash is the money the customer paid, bonus what top-ups gave.
export function balanceRows(credit: CreditEntry[], stored: StoredEntry[], now: number): BalanceHistory {
  const capped = stored.length >= STORED_MAX
  // both lists from the same day on: older refunds with no top-ups beside them would tell half of it
  const since = Math.max(now - YEAR * DAY, capped ? Date.parse(stored[stored.length - 1].at) : 0)
  const all: BalanceRow[] = [
    ...credit.map(e => ({ key: 'c' + e.id, at: e.at, kind: sameKind[e.kind] ?? e.kind, order: e.order_id || 0, no: e.public_no, by: e.by ?? '', note: e.note ?? '', cash: e.amount, bonus: 0 })),
    ...stored.map(e => ({ key: 's' + e.id, at: e.at, kind: sameKind[e.kind] ?? e.kind, order: e.order_id || 0, no: e.public_no, by: e.by ?? '', note: e.note ?? '', cash: e.principal, bonus: e.bonus })),
  ].filter(r => Date.parse(r.at) >= since).sort((a, b) => Date.parse(b.at) - Date.parse(a.at))
  const rows: BalanceRow[] = []
  for (const r of all) {
    const had = r.order ? rows.find(x => x.order === r.order && x.kind === r.kind && Date.parse(x.at) - Date.parse(r.at) < 5000) : undefined
    if (had) { had.cash += r.cash; had.bonus += r.bonus; had.by ||= r.by; had.note ||= r.note } else rows.push(r)
  }
  return { rows, capped }
}
// ---- end of the rows ----

export async function customerBalance(bid: number, customer: number): Promise<BalanceHistory> {
  if (!customer) return { rows: [], capped: false } // has never kept money here
  const now = Date.now(), day = (ms: number) => new Date(ms).toISOString().slice(0, 10)
  const [credit, stored] = await Promise.all([branchCredit(bid, { customer, from: day(now - YEAR * DAY), to: day(now + DAY) }), branchStored(bid, customer)])
  return balanceRows(credit.entries, stored.entries, now)
}

export const kindLabel = (kind: string): string => {
  const k = ['sc.k.' + kind, 'sv.k.' + kind].find(has)
  return t(k ?? 'sc.p.balance')
}

extend({
  'cb.title': ['余额记录', 'Balance history'],
  'cb.all': ['全部', 'All'],
  'cb.spend': ['消费', 'Spent'],
  'cb.other': ['退款和其他', 'Refunds and other'],
  'cb.none': ['还没有记录', 'Nothing here yet'],
  'cb.recent': ['只列最近一年的记录', 'The last 12 months only'],
  'cb.recent_n': ['记录较多，只列最近的 {n} 笔', 'Many changes: only the latest {n} are listed'],
  'cb.chain': ['{chain}全部门店共用这个余额；退款余额的变动只列本店的', 'Shared by all {chain} stores; changes of the refund balance are listed for this store only'],
})
