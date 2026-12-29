// The common reasons offered when staff say why they cancel, reject or close
// an order (ReasonSheet). A tap puts the reason's words in the box, or takes
// them out again; what is in the box is what is saved and what the customer
// reads. Pure, for web/tests/reasonpicks.test.mjs; the words are in
// reasonWords.ts.

export type ReasonKind = 'cancel' | 'reject' | 'close' | 'resolve' | 'decline'

const PICKS: Record<ReasonKind, string[]> = {
  reject: ['sold_out', 'too_busy', 'far', 'closing', 'customer_asked', 'duplicate'],
  cancel: ['customer_asked', 'sold_out', 'too_busy', 'far', 'no_answer', 'duplicate'],
  // a delivery that failed, closed instead of sent out again
  close: ['no_answer', 'wrong_address', 'refused', 'not_wanted'],
  // after-sales: what was agreed is the store's own words
  resolve: [],
  decline: [],
}

// reasonPicks are the reasons that fit the order: "too far" only for a delivery; a table called off has its own.
export function reasonPicks(kind: ReasonKind, serviceType: string): string[] {
  if (kind === 'cancel' && serviceType === 'dine_in') return ['guests_left', 'wrong_table', 'sold_out', 'too_busy', 'duplicate']
  return PICKS[kind].filter(k => k !== 'far' || serviceType === 'delivery')
}

// the box holds at most this many characters
export const REASON_MAX = 200
