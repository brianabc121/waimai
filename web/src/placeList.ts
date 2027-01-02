// The lists on the map of a new address (docs/ADDRESS_PICK_DESIGN.md 5.2,
// 6.3): what is offered around the pin, and for typed words. Kept apart from
// the page and free of imports, so it is tested by itself
// (tests/placelist.test.mjs).

// What a place is to these lists; maps.ts's Place has all of it.
export interface Listed {
  label: string; detail?: string; at?: [number, number]; distance_m?: number; id?: string
  own?: boolean; book?: number; popular?: boolean
}

// Fewer of our own places than this around the pin: Google's nearby places
// make up the number (Q2). Nearby Search is the dearest call Google has.
export const NEARBY_FEW = 5
// at most this many places are listed (the pin's own row comes on top of them)
export const NEARBY_MAX = 12
// The nearest place within this many metres is chosen by itself; further
// away the pin's own row is, so that a name a street away is not kept for
// the spot by mistake.
export const CHOOSE_WITHIN = 150

const bare = (s: string) => s.normalize('NFKC').toLowerCase().replace(/[^\p{L}\p{N}]+/gu, '')

// samePlace: one place listed twice, by Google's id or by the same name.
export const samePlace = (a: Listed, b: Listed) => (!!a.id && a.id === b.id) || (!!bare(a.label) && bare(a.label) === bare(b.label))

// around is the list under the map: a place picked in the search first, then
// ours, nearest first as the server sends them, then Google's while there
// are fewer than NEARBY_FEW. The pin's own row is added by the page, last.
export function around<P extends Listed>(ours: P[], google: P[], kept?: P | null): P[] {
  const out: P[] = []
  const add = (p: P) => { if (!out.some(x => samePlace(x, p))) out.push(p) }
  if (kept) add(kept)
  for (const p of ours) add(p)
  for (const p of google) {
    if (out.length >= NEARBY_FEW) break
    add(p)
  }
  return out.slice(0, NEARBY_MAX)
}

// chooseFirst is the place chosen by itself when the list is made: the one
// picked in the search, else the nearest within CHOOSE_WITHIN, else none
// (the page then chooses the pin's own row).
export function chooseFirst<P extends Listed>(list: P[], kept?: Listed | null): P | null {
  if (kept) return list.find(p => samePlace(p, kept)) ?? null
  let best: P | null = null
  for (const p of list) {
    if (p.distance_m == null || p.distance_m > CHOOSE_WITHIN) continue
    if (!best || p.distance_m < best.distance_m!) best = p
  }
  return best
}

// ---------- the order desk's address box (docs/ADDRESS_BOOK_DESIGN.md section 12) ----------
// Every question to Google is paid for. With this many of our own addresses
// listed the one wanted is likely among them: Google is asked only once staff
// have looked through them, at the end of the list.
export const DESK_ENOUGH = 5
// at least this many letters ("SM" is a mall)
export const DESK_MIN = 2
// googleWhen: when Google is asked for the words typed, with this many of ours listed:
// 'soon' by itself after a pause, 'end' once the end of the list is reached, 'no' not at all.
export function googleWhen(ours: number, q: string): 'soon' | 'end' | 'no' {
  if ([...q.trim()].length < DESK_MIN) return 'no'
  return ours < DESK_ENOUGH ? 'soon' : 'end'
}
// notOurs leaves out of Google's places those already listed as ours: the same
// Google id or, where one has none (a pin put by hand), the same name on the
// same street. The name alone is not enough: a chain has many branches.
export function notOurs<P extends Listed>(ours: Listed[], google: P[]): P[] {
  const repeat = (o: Listed, g: Listed) => o.id && g.id ? o.id === g.id
    : samePlace(o, g) && bare(o.detail ?? '').includes(bare((g.detail ?? '').split(',')[0]))
  return google.filter(g => !ours.some(o => repeat(o, g)))
}
// justCountry: the geocoder made out only the country of what was typed
// ("6789" → "Philippines"). That is no address: its pin is the country's middle.
export const justCountry = (typed: string, r: { formatted_address?: string; types?: string[] }) =>
  !!r.types?.includes('country') && !bare(r.formatted_address ?? '').includes(bare(typed))

// searched is the search page's list: ours first, then Google's that are not
// already among ours (Q5). more: where Google's start.
export function searched<P extends Listed>(ours: P[], google: P[]): { list: P[]; more: number } {
  const list = [...ours]
  for (const p of google) if (!list.some(x => samePlace(x, p))) list.push(p)
  return { list, more: ours.length }
}

// marks cuts a text into pieces, those that match a typed word marked, for
// the search page to show in the accent colour. Letter case does not matter.
export function marks(text: string, q: string): { s: string; on: boolean }[] {
  const lower = text.toLowerCase(), on = new Array<boolean>(text.length).fill(false)
  if (lower.length === text.length) {
    for (const w of q.toLowerCase().split(/\s+/).filter(Boolean)) {
      for (let i = lower.indexOf(w); i >= 0; i = lower.indexOf(w, i + 1)) on.fill(true, i, i + w.length)
    }
  }
  const out: { s: string; on: boolean }[] = []
  for (let i = 0; i < text.length; i++) {
    const last = out[out.length - 1]
    if (last && last.on === on[i]) last.s += text[i]
    else out.push({ s: text[i], on: on[i] })
  }
  return out
}

// far says how far a place is: metres below a kilometre, else kilometres with one decimal.
export function far(m: number): { n: string; km: boolean } {
  return m < 1000 ? { n: String(Math.round(m)), km: false } : { n: (Math.round(m / 100) / 10).toFixed(1), km: true }
}
