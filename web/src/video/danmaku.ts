// The comments that fly over a post's video (弹幕, docs/VIDEO_DANMAKU_DESIGN.md
// §5): which comment, in which row, from which second of the video. Nothing
// here touches the page, so that it can be tried alone
// (tests/danmaku.test.mjs). Where one is follows from the video's own time:
// stopped, dragged or played faster, nothing else has to be kept.

// Talk is a comment to fly. at: the second it was written about; without one
// it goes after the start, one after another. mine: the reader's own; just:
// sent a moment ago, which goes at once (DK17).
export interface Talk { id: number; text: string; at?: number; mine?: boolean; just?: boolean }
// Flying is one with its place: start is the second of the video it comes in at
export interface Flying { id: number; s: string; w: number; mine?: boolean; row: number; start: number }
export interface Rows { font: number; line: number; rows: number }
export interface Plan extends Rows { list: Flying[]; v: number }

// SHARE of the picture's height, from its top, is all they take (DK1)
export const SHARE = 1 / 5
// FLIGHT: seconds from the right edge to the left one, for all the same (DK5)
export const FLIGHT = 8
const GAP = 48 // between two in a row (DK6)
const WAIT = 3 // seconds one waits for a row, and is left out after (DK6)
const EVERY = 2.5 // seconds between two without a time (DK4)
const MOST = 30 // characters, a letter counts half (DK7)
const SAME = 15 // seconds within which the same words are one (DK8)

// rowsOf: how large the words are and how many rows fit (DK2)
export function rowsOf(w: number, h: number): Rows {
  const [font, line] = w < 600 ? [14, 20] : w < 1200 ? [18, 27] : [24, 36]
  return { font, line, rows: Math.max(1, Math.floor(h * SHARE / line)) }
}

// picture: where a video of vw × vh stands in a box of cw × ch: between the
// black bars, not on them (DK1)
export function picture(cw: number, ch: number, vw: number, vh: number) {
  if (!(cw > 0 && ch > 0 && vw > 0 && vh > 0)) return { left: 0, top: 0, w: cw, h: ch }
  const k = Math.min(cw / vw, ch / vh), w = vw * k, h = vh * k
  return { left: (cw - w) / 2, top: (ch - h) / 2, w, h }
}

// letters: a text as its reader counts it, an emoji of several parts or a
// letter with its marks as one, where the browser knows how
interface Cutter { segment(s: string): Iterable<{ segment: string }> }
const Cut = (Intl as unknown as { Segmenter?: new (l: undefined, o: { granularity: 'grapheme' }) => Cutter }).Segmenter
const cutter = Cut ? new Cut(undefined, { granularity: 'grapheme' }) : null
const letters = (s: string) => cutter ? [...cutter.segment(s)].map(x => x.segment) : [...s]

// clip: one line, thirty characters at most (DK7)
export function clip(text: string, most = MOST): string {
  let n = 0, out = ''
  for (const c of letters(text.replace(/\s+/g, ' ').trim())) {
    n += c.charCodeAt(0) < 0x2e80 ? 0.5 : 1
    if (n > most) return out + '…'
    out += c
  }
  return out
}

// together: the same words within fifteen seconds are one, "哈哈哈 ×3" (DK8);
// those without a time are one wherever they were written. One's own stays.
export function together(list: Talk[]): (Talk & { n: number })[] {
  const out: (Talk & { n: number; key: string })[] = []
  for (const c of list) {
    const key = c.text.replace(/[\s\p{P}]/gu, '').toLowerCase()
    const old = key && !c.mine ? out.find(o => o.key === key && !o.mine && (o.at === undefined ? c.at === undefined : c.at !== undefined && Math.abs(o.at - c.at) <= SAME)) : undefined
    if (old) old.n++
    else out.push({ ...c, key, n: 1 })
  }
  return out
}

// plan gives each a row and a second. Those with a time come first; one that
// finds no free row within three seconds is left out (it stays among the
// comments). The rest fill what is free from the start on (DK4–DK6).
// keep: those flying now stay where they are while a comment comes in. from,
// then: the second it is at; of those without a time gone ones (gone) are not
// laid again and the others go on from there, not from the start: laid in
// seconds that were over they never came (review 1184f67 F20…-4).
export function plan(talk: Talk[], o: { w: number; h: number; secs: number; measure: (s: string, font: number, mine: boolean) => number; rate?: number; keep?: Flying[]; from?: number; gone?: Set<number> }): Plan {
  const { rows, font, line } = rowsOf(o.w, o.h), rate = o.rate ?? 1, keep = o.keep ?? []
  // pixels in a second of the video: played twice as fast, they go no faster
  const v = o.w / FLIGHT / rate
  const held = new Set(keep.map(k => k.id))
  const list = together(talk).filter(c => !held.has(c.id)).map(c => {
    const s = clip(c.text) + (c.n > 1 ? ' ×' + c.n : '')
    return { id: c.id, at: c.at, mine: c.mine, s, w: o.measure(s, font, !!c.mine) }
  })
  // when each row is taken: from one's coming in until the next may follow
  const busy: [number, number][][] = Array.from({ length: rows }, () => [])
  const long = (w: number) => (w + GAP) / v
  const out: Flying[] = []
  for (const k of keep) if (k.row < rows) { busy[k.row].push([k.start, k.start + long(k.w)]); out.push(k) }
  const free = (r: number, a: number, b: number) => busy[r].every(([x, y]) => b <= x || a >= y)
  const since = (r: number, at: number) => Math.max(-1, ...busy[r].filter(([, y]) => y <= at).map(([, y]) => y))
  function put(c: (typeof list)[number], from: number, wait: number): number {
    for (let at = from; at <= from + wait && at <= o.secs - 1; at += 0.25) {
      // the row empty for longest, so that they do not all go in the first
      let row = -1
      for (let r = 0; r < rows; r++) if (free(r, at, at + long(c.w)) && (row < 0 || since(r, at) < since(row, at))) row = r
      if (row < 0) continue
      busy[row].push([at, at + long(c.w)])
      out.push({ id: c.id, s: c.s, w: c.w, mine: c.mine, row, start: at })
      return at
    }
    return -1
  }
  // one's own first, and it waits for as long as it takes: its writer looks for it
  const timed = list.filter(c => c.at !== undefined).sort((a, b) => Number(!!b.mine) - Number(!!a.mine) || a.at! - b.at!)
  for (const c of timed) put(c, Math.max(0, Math.min(c.at!, o.secs - 1)), c.mine ? 60 : WAIT * rate)
  let next = Math.min(1, Math.max(0, o.secs - 1))
  if (o.from !== undefined) {
    const loose = new Set(talk.filter(c => c.at === undefined).map(c => c.id))
    next = Math.max(next, o.from, ...keep.filter(k => loose.has(k.id)).map(k => k.start + EVERY * rate))
  }
  for (const c of list) {
    if (c.at !== undefined || o.gone?.has(c.id)) continue
    const at = put(c, next, o.secs)
    if (at < 0) break
    next = at + EVERY * rate
  }
  return { rows, font, line, v, list: out.sort((a, b) => a.start - b.start) }
}

// flightOf: the seconds of the video one is on it, its tail and all
export const flightOf = (p: Plan, w: number, c: Flying) => (w + c.w) / p.v
