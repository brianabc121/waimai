// The plaza's list when posts go from it: their writer was blocked, their
// store hidden, they were deleted. No Vue, no DOM (tests/listkeep.test.mjs).

// keptOf: the posts that stay.
export function keptOf<T>(posts: T[], gone: (p: T) => boolean): T[] {
  return posts.filter(p => !gone(p))
}

// endAfter: the post the card "本城的看完了" stands over (endId: the first of
// those from past the city, docs/PLAZA_RECO_DESIGN.md RC11) once posts go:
// when that one goes the next that stays takes it, so the posts after it do
// not read as the city's own (review d70f746 F12-12); 0 when none is left.
export function endAfter<T extends { id: number }>(posts: T[], endId: number, gone: (p: T) => boolean): number {
  const at = posts.findIndex(p => p.id === endId)
  if (at < 0 || !gone(posts[at])) return endId
  return posts.slice(at + 1).find(p => !gone(p))?.id ?? 0
}

// endOf: in a batch of "推荐" whose city's own end before the post at place
// `at`, the post that carries the card: the first from there on that is
// shown; 0 when all of them are gone (the next batch's first carries it).
export function endOf<T extends { id: number }>(batch: T[], at: number, gone: (p: T) => boolean): number {
  return batch.slice(at).find(p => !gone(p))?.id ?? 0
}

// goneOf: how many of the posts the server gave for a list are gone from it.
// The list got shorter on the server by as many, and the next page starts as
// many earlier (posts nobody had seen were passed over; review d70f746 F11a-1).
export function goneOf<T extends { id: number }>(given: T[], gone: (p: T) => boolean): number {
  return new Set(given.filter(gone).map(p => p.id)).size
}
