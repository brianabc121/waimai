// A hint named the orders that changed and the page read just those again
// (docs/PERFORMANCE_DESIGN.md P14): puts them into the list it has. An order
// asked for that did not come back is no longer on the list; a new one takes
// its place by time, as in the server's list.
export function mergeOrders<T extends { id: number }>(list: T[], asked: number[], got: T[], at: (o: T) => string | null | undefined): T[] {
  const fresh = new Map(got.map(o => [o.id, o]))
  const out: T[] = []
  for (const o of list) {
    const f = fresh.get(o.id)
    if (f) { out.push(f); fresh.delete(o.id) } else if (!asked.includes(o.id)) out.push(o)
  }
  const time = (o: T) => Date.parse(at(o) ?? '') || 0
  for (const o of fresh.values()) {
    const i = out.findIndex(x => time(x) > time(o))
    if (i < 0) out.push(o); else out.splice(i, 0, o)
  }
  return out
}
