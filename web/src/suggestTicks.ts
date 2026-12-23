// The ticks of the buying suggestions (BuyPanel): which lines go into the
// order and how much of each. Free of imports, tested by itself
// (tests/review_r11_b8.test.mjs).

// One line's tick: on, the quantity in the box, and the suggestion as the
// server gave it when the box was filled (was, in the unit `unit`).
export interface Tick { on: boolean; qty: string | number; was: string; unit: number | null }
// A suggested line as the server gives it now: its key, its quantity as the
// box shows it, and the supplier's unit it is counted in.
export interface Suggested { key: string; qty: string; unit: number | null }

// nextTicks: the ticks after the suggestions were read again. A line keeps
// its tick; it keeps its quantity only when the person changed it. One left
// as suggested follows the new suggestion, and so does any line whose unit
// changed (8 cartons must not become 8 bottles): the order is made with the
// number in the box (review 21f1e0c F05a+F05b-5). New lines come ticked,
// lines gone go (review 5b80f72 F05a-9).
export function nextTicks(was: Record<string, Tick>, lines: Suggested[]): Record<string, Tick> {
  const now: Record<string, Tick> = {}
  for (const l of lines) {
    const t = was[l.key]
    if (!t) { now[l.key] = { on: true, qty: l.qty, was: l.qty, unit: l.unit }; continue }
    const changed = String(t.qty) !== t.was
    now[l.key] = changed && t.unit === l.unit ? { ...t } : { on: t.on, qty: l.qty, was: l.qty, unit: l.unit }
  }
  return now
}

// afterOrder: the ticks once an order was made of some lines of a group.
// The lines ordered go; a line of the group left out on purpose stays as it
// was left, unticked, and does not come back ticked with the next reading
// (review 21f1e0c F05a+F05b-11).
export function afterOrder(was: Record<string, Tick>, ordered: string[]): Record<string, Tick> {
  const now = { ...was }
  for (const k of ordered) delete now[k]
  return now
}
