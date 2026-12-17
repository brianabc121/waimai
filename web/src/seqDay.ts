// The settings page's day of the store's number (docs/ORDER_SEQ_DESIGN.md §4,
// mockup 07): where on a 24-hour line the store is open and the count
// restarts, and whether it restarts while the store is open.
const mins = (hhmm: string) => { const [h, m] = hhmm.split(':').map(Number); return (h || 0) * 60 + (m || 0) }

// openSpans are the open hours as [from, to) minutes of one day: two spans
// when they cross midnight, the whole day when open and close are the same.
export function openSpans(open: string, close: string): [number, number][] {
  const o = mins(open), c = mins(close)
  if (o === c) return [[0, 1440]]
  return o < c ? [[o, c]] : [[o, 1440], [0, c]]
}

// resetWhileOpen is the open stretch after the reset time, [reset, close),
// when the store is still open then (not open all day); null when it is shut.
export function resetWhileOpen(open: string, close: string, reset: string): [string, string] | null {
  const o = mins(open), c = mins(close), r = mins(reset)
  if (o === c) return null
  const inside = o < c ? r > o && r < c : r > o || r < c
  return inside ? [reset, close] : null
}
