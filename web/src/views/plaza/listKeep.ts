// The plaza's list when posts go from it: their writer was blocked, their
// store hidden, they were deleted. No Vue, no DOM (tests/listkeep.test.mjs).

// keptOf: the posts that stay. "外地热门" stands over the first post that
// carries far_head; when that one goes, the next takes the mark: the posts
// after it read as the city's own (review d70f746 F12-12).
export function keptOf<T extends { far_head?: boolean }>(posts: T[], gone: (p: T) => boolean): T[] {
  const at = posts.findIndex(p => p.far_head)
  const kept = posts.filter(p => !gone(p))
  if (at < 0 || !gone(posts[at])) return kept
  const next = posts.slice(at + 1).find(p => !gone(p))
  return next ? kept.map(p => p === next ? { ...p, far_head: true } : p) : kept
}

// goneOf: how many of the posts the server gave for a list are gone from it.
// The list got shorter on the server by as many, and the next page starts as
// many earlier (posts nobody had seen were passed over; review d70f746 F11a-1).
export function goneOf<T extends { id: number }>(given: T[], gone: (p: T) => boolean): number {
  return new Set(given.filter(gone).map(p => p.id)).size
}
