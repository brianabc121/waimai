// What a group order's page shows (docs/USER_GROUP_DESIGN.md §12), with no
// other imports, so that the tests can load it as it is.

// gorderShows: ordered once it has an order, dead when that order was
// refused or cancelled and nobody owes anything. The server then calls the
// group order cancelled, as its card in the group says; going by that alone
// the page showed it as one not ordered yet, with sums of 0 (review d70f746
// B42-4).
export function gorderShows(v: { state?: string; order?: { status?: string } | null } | null): { ordered: boolean; dead: boolean } {
  const ordered = !!v && (!!v.order || v.state === 'ordered')
  return { ordered, dead: ordered && ['cancelled', 'rejected'].includes(v?.order?.status ?? '') }
}
