// "It was ₱80" under an order's total, after the store took something off
// (docs/VOID_ITEM_DESIGN.md §8.6): what the order came to before the voids
// that led, one after another, to the total it has now. Anything else that
// changed the total since (the customer adding to the order) and there is
// nothing to say: an order of 80 with one taken off (60) and 40 added reads
// 100, not "100, was 80" (review 5b80f72 F01-11).
export function wasTotal(voids: { total_before: number; total_after: number }[] | null | undefined, total: number): number | null {
  const vs = voids ?? []
  let i = vs.length - 1
  if (i < 0 || vs[i].total_after !== total) return null
  while (i > 0 && vs[i - 1].total_after === vs[i].total_before) i--
  return vs[i].total_before !== total ? vs[i].total_before : null
}
