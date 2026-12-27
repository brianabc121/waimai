// The plaza's list when posts go from it: their writer was blocked, their
// store hidden, they were deleted. No Vue, no DOM (tests/listkeep.test.mjs).

// keptOf: the posts that stay.
export function keptOf<T>(posts: T[], gone: (p: T) => boolean): T[] {
  return posts.filter(p => !gone(p))
}

// goneOf: how many of the posts the server gave for a list are gone from it.
// The list got shorter on the server by as many, and the next page starts as
// many earlier (posts nobody had seen were passed over; review d70f746 F11a-1).
export function goneOf<T extends { id: number }>(given: T[], gone: (p: T) => boolean): number {
  return new Set(given.filter(gone).map(p => p.id)).size
}
