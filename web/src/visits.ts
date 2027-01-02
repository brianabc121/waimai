// A list kept for the way back to it (App.vue): gone back to, it is the one
// left, with its filters and where one had read to; come to again by a link,
// it is a new one that reads its address. Which it is, by the place of the
// page in the browser's history (vue-router's history.state.position). No Vue,
// no DOM (tests/visits.test.mjs).

const was = new Map<number, { n: number; at: string }>()
let last = 0

// visitOf: which opening of the list the page at pos is. at: its address;
// same: the page before this one was the list too, at this same place, so that
// an address changed in place (another tab of the list) is the same opening still.
// on: the opening this one goes on from, when a link leads from the list to itself
// and its filters stay (黄页, one category to the next); 0: none.
export function visitOf(pos: number, at: string, same: boolean, on = 0): number {
  const w = was.get(pos)
  if (w && (same || w.at === at)) { w.at = at; return w.n }
  // what was further on in the history is gone with a page opened here
  for (const p of was.keys()) if (p > pos) was.delete(p)
  const n = on || ++last
  was.set(pos, { n, at })
  return n
}

// What the pages of things read of them, by their codes, with when: a list
// kept meanwhile shows it on the way back (kept.ts). null: it is gone.
export interface Reads<T> {
  put: (code: string, v: T | null) => void
  // what was read since then; undefined: nothing was
  since: (code: string, t: number) => T | null | undefined
  // one was listed or rewritten: a list left before is read again
  made: () => void
  madeSince: (t: number) => boolean
}
export function reads<T>(): Reads<T> {
  const got = new Map<string, { at: number; v: T | null }>()
  let madeAt = -1
  return {
    put: (code, v) => { got.set(code.toUpperCase(), { at: performance.now(), v }) },
    since: (code, t) => { const r = got.get(code.toUpperCase()); return r && r.at >= t ? r.v : undefined },
    made: () => { madeAt = performance.now() },
    madeSince: t => madeAt >= t,
  }
}
// reading: an answer asked for, written down as it comes; one not found is gone
export async function reading<T>(r: Reads<T>, code: string, ask: Promise<T>): Promise<T> {
  try {
    const v = await ask
    r.put(code, v)
    return v
  } catch (e) {
    if ((e as { status?: number } | null)?.status === 404) r.put(code, null)
    throw e
  }
}
// freshen: the cards of a list left at t, as their pages read them since: the
// fields of keys taken over, those gone (or off) left out
export function freshen<C extends { code: string }, P extends { code: string }>(list: C[], r: Reads<P>, t: number, keys: (keyof C & keyof P)[], off: (p: P) => boolean): C[] {
  return list.filter(c => {
    const p = r.since(c.code, t)
    if (p === undefined) return true
    if (!p || off(p)) return false
    for (const k of keys) (c as Record<PropertyKey, unknown>)[k] = p[k]
    return true
  })
}
