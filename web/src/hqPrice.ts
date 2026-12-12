// What a store sells a head office good for (docs/CHAIN_DESIGN.md §7.4, rule
// LS1 of docs/PRICING_CHECK.md §2.2h), as internal/pricing/chain.go works it
// out, for the head office's editor to show while it is being written; the
// server works it out again when the good is handed down. Whole minor units,
// no floats (tests/hqprice.test.mjs has the numbers of LS-S1).

// planPrice: the head office's price moved by the plan's percentage pctBP
// (+1500 is +15%) and rounded up to a multiple of roundTo minor units; a
// price written for the good in the plan (fixed) is taken as it is.
export function planPrice(hq: number, pctBP: number, roundTo: number, fixed?: number | null): number {
  if (fixed != null) return fixed
  const r = BigInt(Math.max(1, roundTo))
  const num = BigInt(hq) * BigInt(10000 + pctBP)
  if (num <= 0n) return 0
  const den = 10000n * r
  return Number((num + den - 1n) / den * r)
}

// priceRange: what a store may set its own price to under ±rangeBP of the
// plan price; low rounded up, high down.
export function priceRange(plan: number, rangeBP: number): [number, number] {
  const p = BigInt(plan)
  let low = (p * BigInt(10000 - rangeBP) + 9999n) / 10000n
  if (low < 0n) low = 0n
  return [Number(low), Number(p * BigInt(10000 + rangeBP) / 10000n)]
}

export function localPriceOK(rule: string, plan: number, rangeBP: number, local: number): boolean {
  if (rule === 'free') return local >= 0
  if (rule === 'range') { const [lo, hi] = priceRange(plan, rangeBP); return local >= lo && local <= hi }
  return false
}
