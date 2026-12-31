// Putting rows of the store's message desk that were read by name into the
// list the page has (docs/IM_PERF_DESIGN.md LT8; tests/deskrows.test.mjs).

interface Row { customer_id?: number; last_at: string; rank?: number }

// the list holds this many (internal/app/chat.go StoreChats)
const MOST = 300

// mergeDesk puts each row that came in the place the server would give it (a
// need the assistant gathered first, then an order under way, then the
// latest), and takes out the customers asked for that did not come back.
export function mergeDesk<R extends Row>(was: R[], got: R[], asked: number[]): R[] {
  const gone = new Set<number | undefined>([...asked, ...got.map(r => r.customer_id)])
  const out = [...got, ...was.filter(r => !gone.has(r.customer_id))]
  const at = new Map(out.map(r => [r, Date.parse(r.last_at) || 0]))
  return out.sort((x, y) => (y.rank ?? 0) - (x.rank ?? 0) || at.get(y)! - at.get(x)!).slice(0, MOST)
}
