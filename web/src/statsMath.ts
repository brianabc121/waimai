// The statistics page's two ratios (docs/FAIL_WASTE_STATS_DESIGN.md §4): of counts and totals the server sent,
// never an amount of an order.

// how much more (or less) than before, in percent with one decimal; nothing
// before is no comparison, and neither is less than nothing (a period whose
// wastes were undone more than made: the direction would come out reversed,
// review R11 F17-17)
export function changePct(now: number, before: number): number | null {
  if (!(before > 0)) return null
  return Math.round(((now - before) * 1000) / before) / 10
}

// a share in percent with one decimal: 10 of 712 is 1.4
export function sharePct(n: number, of: number): number | null {
  if (!of) return null
  return Math.round((n * 1000) / of) / 10
}
