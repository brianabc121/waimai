// How often a customer picked things on this device, for a template's
// "usual" shelf (mart's usual buys, quick's often ordered): the most picked
// few are kept with remember(). Nothing here needs the page: the functions
// are tried by themselves (tests/themeoften.test.mjs).

// oftenRead reads what oftenText wrote ("id:n,id:n"): in the order they
// were last picked, the latest last.
export function oftenRead(kept: string): Map<number, number> {
  const out = new Map<number, number>()
  for (const part of kept.split(',')) {
    const [id, n] = part.split(':').map(Number)
    if (id > 0 && n > 0) out.set(id, n)
  }
  return out
}

export const oftenText = (counts: Map<number, number>): string => [...counts].map(([i, n]) => `${i}:${n}`).join(',')

// oftenBump counts one more pick of id and keeps `most` at most. One too
// many: the one picked least goes, of those the one picked longest ago,
// and never the one just picked. (Sorted by count and cut, a new one came
// last and went at once, so the list stopped learning when it was full:
// review 21f1e0c F15-5.)
export function oftenBump(counts: Map<number, number>, id: number, most: number): Map<number, number> {
  const m = new Map(counts)
  const n = (m.get(id) ?? 0) + 1
  m.delete(id)
  m.set(id, n) // the latest picked is last
  while (m.size > Math.max(1, most)) {
    let out = 0, least = Infinity
    for (const [i, c] of m) if (i !== id && c < least) { out = i; least = c }
    m.delete(out)
  }
  return m
}

// oftenOrder is the ids by how often they were picked, the most first; of
// two picked as often, the one picked later first.
export const oftenOrder = (counts: Map<number, number>): number[] =>
  [...counts].map(([i, n], at) => ({ i, n, at })).sort((a, b) => b.n - a.n || b.at - a.at).map(x => x.i)
