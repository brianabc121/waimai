// Which of the overdue failed deliveries the red bar chimes for as new (docs/DELIVERY_FAIL_DESIGN.md §4.3): the
// ones not on the bar at the last look. rung is kept to what is listed now, so an order that left the bar (sent out
// again) and comes back (failed again, past the minutes) chimes as a new one even while others are still listed
// (review R11 F17-14).
export function newlyLate(rung: Set<number>, ids: number[]): number[] {
  const fresh = ids.filter(id => !rung.has(id))
  rung.clear()
  for (const id of ids) rung.add(id)
  return fresh
}
