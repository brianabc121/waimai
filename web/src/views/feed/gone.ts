// What the lists of posts kept on a page no longer show: the posts of the
// person just blocked, of the stores hidden, and the posts deleted, here in
// this visit. No Vue, no DOM (tests/feedgone.test.mjs).
export interface Gone { blocked: string; dropped: number[]; hiddenBrands: number[] }

// isGone: whether a list should no longer show the post
export function isGone(g: Gone, p: { id: number; brand_id?: number | null; author: { handle?: string } }): boolean {
  return g.dropped.includes(p.id) || (!!p.brand_id && g.hiddenBrands.includes(p.brand_id)) || (!!g.blocked && p.author.handle === g.blocked)
}

// Unblocked, shown again: no longer taken out. Never cleared, they kept
// taking the person's posts (the store's) out of the lists at whatever the
// lists were next gone through for, a post of one's own deleted say, though
// the server gives them again (review 21f1e0c F11a+F11b-5).
export function unblock(g: Gone, handle: string) { if (g.blocked === handle) g.blocked = '' }
export function unhide(g: Gone, brandID: number) {
  const i = g.hiddenBrands.indexOf(brandID)
  if (i >= 0) g.hiddenBrands.splice(i, 1)
}
