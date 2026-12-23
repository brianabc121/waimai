// 营业中盘点 (docs/INVENTORY_DESIGN.md 27.18): what the count page lists. A
// stock item kept in several places is counted in each: a row for each of
// its places (a part), keyed "item:place"; any other line is one row, keyed
// by its stock item. A row written with no network is kept on the phone with
// when it was written, and sent with how long ago that was (the phone's
// clock both times, so a phone set wrong does not matter).

export interface CountPart {
  place_id: number; place: string; qty: number | null; typed: string; counted_at?: string; counted_by?: string
  written_at?: string; late?: boolean
}
// something to look at before counting: goods on the way in not taken in,
// sent away and maybe still here, an order due and not received, what staff
// bought and nobody took in, a waste waiting to be approved
export interface CountHint {
  kind: 'transfer_in' | 'transfer_out' | 'order_due' | 'staff_buy' | 'waste'; no: string; who?: string; qty?: number; items?: number
}

interface LineLike {
  stock_item_id: number; place: string; place_id: number; qty: number | null; typed: string; counted_at?: string; counted_by?: string
  written_at?: string; late?: boolean; parts?: CountPart[]
}
interface PlaceLike { place_id: number }

// a row: the line, or one place of it; part is the place of a part
export type CountRow<L extends LineLike> = L & { key: string; part: number | null; line: L }

export const keyOf = (item: number, part: number | null) => part == null ? String(item) : `${item}:${part}`
export function parseKey(key: string): { item: number; part: number | null } {
  const [a, b] = key.split(':')
  return { item: Number(a), part: b == null ? null : Number(b) }
}

// the rows of a count's lines, in their order (a line's parts together)
export function countRows<L extends LineLike>(lines: L[]): CountRow<L>[] {
  const out: CountRow<L>[] = []
  for (const l of lines) {
    if (!l.parts?.length) { out.push({ ...l, key: keyOf(l.stock_item_id, null), part: null, line: l }); continue }
    for (const p of l.parts) {
      out.push({ ...l, key: keyOf(l.stock_item_id, p.place_id), part: p.place_id, line: l, place: p.place, place_id: p.place_id,
        qty: p.qty, typed: p.typed, counted_at: p.counted_at, counted_by: p.counted_by, written_at: p.written_at, late: p.late })
    }
  }
  return out
}

// the rows place by place in the order of the count's places (a place's rows
// as the lines are); a place the count does not list goes last
export function walkRows<R extends { place_id: number }>(rows: R[], places: PlaceLike[]): R[] {
  const rank = new Map(places.map((p, i) => [p.place_id, i]))
  return rows.map((r, i) => ({ r, i })).sort((x, y) =>
    (rank.get(x.r.place_id) ?? places.length) - (rank.get(y.r.place_id) ?? places.length) || x.i - y.i).map(x => x.r)
}

// a code scanned for a stock item: the row of the place in hand, else its
// first row not written yet, else its first
export function scanRow<R extends { stock_item_id: number; place_id: number; key: string }>(rows: R[], item: number,
  place: number | null, written: (r: R) => boolean): R | undefined {
  const mine = rows.filter(r => r.stock_item_id === item)
  return mine.find(r => place != null && r.place_id === place) ?? mine.find(r => !written(r)) ?? mine[0]
}

// the other places of a row's stock item and whether each is counted
// ("鲜奶还放在：后仓（还没数）")
export function otherPlaces(row: { part: number | null; line: LineLike }): { place: string; qty: number | null }[] {
  if (row.part == null) return []
  return (row.line.parts ?? []).filter(p => p.place_id !== row.part).map(p => ({ place: p.place, qty: p.qty }))
}

// how long before now (ms) something written at `at` was, for sending; a
// write with no time (kept by an older page) is now
export const agoOf = (at: number | undefined, now: number) => at == null ? undefined : Math.max(0, Math.round(now - at))

// lostNet: the request never got an answer of the server, so the row is kept
// on the phone and sent later. api() gives a failed fetch as an ApiError of
// status 0 and code NETWORK (review 5b80f72 F05a-1: only what was no
// ApiError counted, which a failed fetch never is); anything that is no
// answer of the server at all counts too.
export function lostNet(e: unknown): boolean {
  const x = e as { status?: unknown; code?: unknown } | null
  return !x || typeof x.status !== 'number' || x.status === 0 || x.code === 'NETWORK'
}

// rowRefused: the server answered and will not take this row as it is (the
// count was handed in, the line is gone, the number is not one). Only then
// is a row kept on the phone dropped when it is sent later. A sign-in that
// ran out (401), a wait asked for (408, 425, 429) and a server that is down
// (5xx) say nothing about the row: it stays kept and is tried again (review
// 21f1e0c F05a+F05b-4: ten rows counted in the cold room were deleted by one
// 502 when the phone came back online).
export function rowRefused(e: unknown): boolean {
  if (lostNet(e)) return false
  const s = (e as { status: number }).status
  return s >= 400 && s < 500 && ![401, 408, 425, 429].includes(s)
}

// inTime waits for p so long and no longer: its answer, or LATE when it did
// not come in time (p goes on by itself; a failure after that is nobody's).
// For a request on a line that neither answers nor fails, which a page must
// not hang on (review 21f1e0c F05a+F05b-10).
export const LATE = Symbol('late')
export function inTime<T>(p: Promise<T>, ms: number): Promise<T | typeof LATE> {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => { p.catch(() => undefined); resolve(LATE) }, ms)
    p.then(v => { clearTimeout(timer); resolve(v) }, e => { clearTimeout(timer); reject(e) })
  })
}

// inTurn: what is asked for a key waits for what was asked for it before,
// whether that worked or not; other keys go beside it. A row's writes go
// through it: the grid writes at each key typed, and three writes of one row
// on their way at once reached the server in any order. An older number came
// last, the answer to a newer write was read after it and put the older
// number back in the box, and the count was handed in with it (4 kg 30 g for
// 4 kg 300 g). With nothing before it, fn begins at once, as it did.
export function inTurn(): <T>(key: string, fn: () => Promise<T>) => Promise<T> {
  const last = new Map<string, Promise<unknown>>()
  return <T>(key: string, fn: () => Promise<T>): Promise<T> => {
    const prev = last.get(key)
    const run = (async () => {
      if (prev) await prev.then(() => undefined, () => undefined)
      return fn()
    })()
    last.set(key, run)
    const done = () => { if (last.get(key) === run) last.delete(key) }
    run.then(done, done)
    return run
  }
}
