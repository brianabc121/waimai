// The layout of a conversation's messages, without the page around it
// (docs/IM_UX_DESIGN.md §6.3, §6.4, §6.15): msgs.ts adds the words of each
// language and this site's address. Nothing is imported here, so the unit
// tests (tests/ix.test.mjs) load it as it is.

export const DAY = 86400000

// hm is the time on a bubble: 18:32.
export function hm(at: number | string): string {
  const d = new Date(at)
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

export const midnight = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()

export const sameDay = (a: number, b: number) => new Date(a).toDateString() === new Date(b).toDateString()

// A run is what one sender wrote within 3 minutes of their last message,
// on the same day: one tail on its last bubble, the name over its first.
export const RUN_GAP = 3 * 60 * 1000

// Layout of a list of messages, index by index.
export interface Layout {
  day: string[]      // the day's label before this message, '' when the day goes on
  head: boolean[]    // the first of a run: a group shows the name here
  tail: boolean[]    // the last of a run: the bubble's tail, more room after it
  album: number[][]  // pictures sent together, at the index of the first; [] elsewhere
  inAlbum: boolean[] // shown in the album of an earlier message: not drawn by itself
}

// who says whose a message is ('' for the system's notes, which end runs);
// pic says the message is a picture alone (no words), which may go in an album;
// label names a day.
export function layoutBy<T>(list: T[], at: (m: T) => number, who: (m: T) => string, pic: (m: T) => boolean, label: (at: number, now: Date) => string): Layout {
  const n = list.length
  const out: Layout = { day: Array(n).fill(''), head: Array(n).fill(false), tail: Array(n).fill(false), album: Array.from({ length: n }, () => []), inAlbum: Array(n).fill(false) }
  const now = new Date()
  for (let i = 0; i < n; i++) {
    const a = at(list[i]), w = who(list[i])
    const prev = i > 0 ? list[i - 1] : null
    if (!prev || !sameDay(at(prev), a)) out.day[i] = label(a, now)
    const joined = (x: T | null, y: T, ya: number) => !!x && !!who(x) && who(x) === who(y) && ya - at(x) < RUN_GAP && sameDay(at(x), ya)
    out.head[i] = !!w && !joined(prev, list[i], a)
    const next = i + 1 < n ? list[i + 1] : null
    out.tail[i] = !!w && !(next && joined(list[i], next, at(next)))
  }
  // pictures one after another, from one sender within a minute: one block
  for (let i = 0; i < n; i++) {
    if (out.inAlbum[i] || !pic(list[i]) || !who(list[i])) continue
    const group = [i]
    for (let j = i + 1; j < n && group.length < 30; j++) {
      if (!pic(list[j]) || who(list[j]) !== who(list[i]) || at(list[j]) - at(list[j - 1]) > 60000 || out.day[j]) break
      group.push(j)
    }
    if (group.length < 2) continue
    out.album[i] = group
    for (const j of group.slice(1)) out.inAlbum[j] = true
    // the album is one bubble: its tail is the last picture's
    out.tail[i] = out.tail[group[group.length - 1]]
  }
  return out
}

// unreadFrom is where "N new messages" goes when a conversation opens with
// unread ones: before the n-th last message of the other side.
export function unreadFrom<T>(list: T[], n: number, theirs: (m: T) => boolean): number {
  if (n <= 0) return -1
  let seen = 0
  for (let i = list.length - 1; i >= 0; i--) {
    if (!theirs(list[i])) continue
    if (++seen === n) return i
  }
  return seen ? list.findIndex(theirs) : -1
}

// the most pictures sent at once (§6.10)
export const PHOTO_MAX = 9

// ---- links (§6.15) ----
export interface Piece { text: string; href?: string; ours?: boolean }
export const LINK = /\bhttps?:\/\/[^\s<>"'，。、！？）)】]+/gi
// pieces splits a text into words and links; a link to an address with a
// password or an odd scheme stays words.
export function piecesBy(text: string, ours: (href: string) => boolean): Piece[] {
  const out: Piece[] = []
  let last = 0
  for (const m of text.matchAll(LINK)) {
    const at = m.index ?? 0
    let href = m[0].replace(/[.,;:!?]+$/, '')
    try { const u = new URL(href); if (u.username || u.password) continue; href = u.href } catch { continue }
    if (at > last) out.push({ text: text.slice(last, at) })
    out.push({ text: m[0].replace(/[.,;:!?]+$/, ''), href, ours: ours(href) })
    last = at + m[0].replace(/[.,;:!?]+$/, '').length
  }
  if (last < text.length) out.push({ text: text.slice(last) })
  return out
}

// A search result's line (§6.17): the words around the first match, cut to
// about room characters on each side, and the match itself to mark.
export interface Snip { pre: string; hit: string; post: string }
export function snippetBy(text: string, q: string, room = 16): Snip {
  const s = text.replace(/\s+/g, ' ').trim(), n = q.trim()
  const at = n ? s.toLowerCase().indexOf(n.toLowerCase()) : -1
  if (at < 0) { const c = [...s]; return { pre: c.length > room * 3 ? c.slice(0, room * 3).join('') + '…' : s, hit: '', post: '' } }
  const before = [...s.slice(0, at)], after = [...s.slice(at + n.length)]
  return {
    pre: before.length > room ? '…' + before.slice(-room).join('') : before.join(''),
    hit: s.slice(at, at + n.length),
    post: after.length > room * 2 ? after.slice(0, room * 2).join('') + '…' : after.join(''),
  }
}
