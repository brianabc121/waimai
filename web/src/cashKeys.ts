// The quick amounts of a cash box (docs/CASH_CHANGE_DESIGN.md §5.1): kept
// apart from the strings so that it can be tested on its own.

// A country's cash table, as the platform keeps it (amounts in cents).
export interface CashRule {
  country: string; currency: string; notes: number[]; coins: number[]; min_unit: number
  rounding: 'down' | 'nearest' | 'none'; big_notes: number[]; habit: string; verified: boolean
  verified_at?: string; verified_by?: string; updated_at?: string; stores?: number
  // change of a delivery kept as the customer's balance (docs/CHANGE_TO_BALANCE_DESIGN.md §4.11): the country's
  // switch, the most one order stores as set (0: the biggest note less the smallest unit) and what that comes to
  // (change_cap), whether "the notes back, the rest stored" is offered; whether stored value is on there and the
  // most a customer may hold (0: no cap); change_on: all of it holds, stores may take change into balances
  change_credit?: boolean; change_max?: number; change_notes?: boolean; change_cap?: number; stored?: boolean; stored_cap?: number; change_on?: boolean
}

// round amounts of 1, 2 and 5 of every size, for a country not checked yet
const NICE = Array.from({ length: 13 }, (_, k) => [1, 2, 5].map(n => n * 10 ** k)).flat()

// cashKeys are the quick amounts above what is due, in cents: for each note
// no smaller than a tenth of it, the least amount of that note above it
// (₱364 → ₱400, ₱500, ₱1,000; ¥2,380 → ¥3,000, ¥5,000, ¥10,000;
// ₫185,000 → ₫200,000, ₫500,000), the smallest few.
export function cashKeys(due: number, rule: CashRule | null | undefined, n = 3): number[] {
  if (due <= 0) return []
  const notes = rule?.verified && rule.notes.length ? rule.notes : NICE
  const out = new Set<number>()
  for (const note of notes) {
    if (note * 10 < due) continue
    const v = Math.ceil(due / note) * note
    if (v > due) out.add(v)
  }
  return [...out].sort((a, b) => a - b).slice(0, n)
}

// cashRound is what cash of due is taken off by, the moment it is taken
// (docs/CASH_CHANGE_DESIGN.md §5.2, docs/PRICING_CHECK.md LQ4): to the
// smallest unit of the country's money, down, or to the nearest (a half up),
// less than 0 when rounded up; 0 for none. The same as pricing.CashRound.
export function cashRound(due: number, unit: number | null | undefined, mode: string | null | undefined): number {
  if (due <= 0 || !unit || unit <= 1) return 0
  const r = due % unit
  if (mode === 'down') return r
  if (mode === 'nearest') return 2 * r < unit ? r : r - unit
  return 0
}
