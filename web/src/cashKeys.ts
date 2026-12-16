// The quick amounts of a cash box (docs/CASH_CHANGE_DESIGN.md §5.1): kept
// apart from the strings so that it can be tested on its own.

// A country's cash table, as the platform keeps it (amounts in cents).
export interface CashRule {
  country: string; currency: string; notes: number[]; coins: number[]; min_unit: number
  rounding: 'down' | 'nearest' | 'none'; big_notes: number[]; float_suggest: number; habit: string; verified: boolean
  verified_at?: string; verified_by?: string; updated_at?: string; stores?: number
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
