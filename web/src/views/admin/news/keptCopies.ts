// What a story's page keeps on this device until it is saved. A copy found
// when the page opens is offered back; until it is used or dropped, what is
// typed meanwhile has a place of its own, and the copy stays: the page said
// "kept on this device" while nothing was, and a save took the offered copy
// away unasked (review d70f746 F24-16, -17). Three places a story: more
// unanswered copies than that, and the oldest makes room.
export interface Copy<T> { key: string; at: string; v: T }
export const placesOf = (base: string) => [base, base + ':2', base + ':3']

// sortCopies looks at a story's places: those saying what the page says are
// done with (drop); offer are the others, the newest first; mine is where the
// page keeps what is typed now (own: its place so far, not offered).
export function sortCopies<T>(base: string, read: (key: string) => { at: string; v: T } | null, same: (v: T) => boolean, own = ''):
  { offer: Copy<T>[]; drop: string[]; mine: string } {
  const offer: Copy<T>[] = [], drop: string[] = [], free: string[] = []
  for (const key of placesOf(base)) {
    if (key === own) { free.unshift(key); continue }
    const c = read(key)
    if (!c || same(c.v)) { free.push(key); if (c) drop.push(key) } else offer.push({ key, ...c })
  }
  offer.sort((a, b) => a.at < b.at ? 1 : a.at > b.at ? -1 : 0)
  return { offer, drop, mine: free[0] ?? offer.pop()!.key }
}
