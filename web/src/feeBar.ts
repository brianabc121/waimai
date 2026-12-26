// Which bar the top of a merchant's pages shows for its platform fees
// (docs/PLATFORM_FEE_DESIGN.md §4.8, §4.9): stopped (red), let through,
// given days after its limit went down, its oldest fee about to have stood
// too long, near the limit (orange, yellow). Pure, so it is tested by
// itself (tests/feebar.test.mjs); nothing is worked out of amounts here,
// the server says which reminder was reached (FW10).

// FeeLock comes with who is signed in (a role's fee_lock): everyone at a
// stopped merchant has it.
export interface FeeLock { merchant_id: number; currency: string; due: number; limit: number; why: string; since: string }
// FeeState is read by those who see the bills (…/fees/state).
export interface FeeStateBook {
  currency: string; due: number; limit: number; level: number; locked: boolean; lock_why?: string; grace_until?: string; late_left?: number
}
// timezone: the one the merchant's fee book counts its days in
export interface FeeState { merchant_id: number; locked: boolean; stopped: boolean; pass_until?: string; timezone?: string; books: FeeStateBook[] }

export type FeeBarKind = 'locked' | 'pass' | 'grace' | 'late' | 'warn2' | 'warn1'
export interface FeeBar {
  kind: FeeBarKind; tone: 'red' | 'orange' | 'yellow'; currency: string; due: number; limit: number
  why?: string; until?: string; left?: number
}

// the days before the oldest fee has stood too long from which the bar is orange
export const LATE_SOON = 5

function bookBar(b: FeeStateBook): FeeBar | null {
  const of = { currency: b.currency, due: b.due, limit: b.limit }
  if (b.grace_until) return { kind: 'grace', tone: 'orange', until: b.grace_until, ...of }
  if (b.late_left != null && b.late_left <= LATE_SOON) return { kind: 'late', tone: 'orange', left: b.late_left, ...of }
  if (b.level >= 2) return { kind: 'warn2', tone: 'orange', ...of }
  if (b.late_left != null) return { kind: 'late', tone: 'yellow', left: b.late_left, ...of }
  if (b.level === 1) return { kind: 'warn1', tone: 'yellow', ...of }
  return null
}

const ORDER: FeeBarKind[] = ['locked', 'pass', 'grace', 'late', 'warn2', 'warn1']
const rank = (x: FeeBar) => (x.tone === 'orange' ? 0 : 10) + ORDER.indexOf(x.kind)

// feeBarOf picks the one bar: what was read of the state when there is one
// (it is the newer), else what came with the sign-in.
export function feeBarOf(lock: FeeLock | null | undefined, state: FeeState | null | undefined): FeeBar | null {
  const fromLock = (l: FeeLock): FeeBar => ({ kind: 'locked', tone: 'red', currency: l.currency, due: l.due, limit: l.limit, why: l.why })
  if (!state) return lock ? fromLock(lock) : null
  const stopped = state.books.find(b => b.locked)
  if (state.locked) {
    if (stopped) return { kind: 'locked', tone: 'red', currency: stopped.currency, due: stopped.due, limit: stopped.limit, why: stopped.lock_why }
    return lock ? fromLock(lock) : { kind: 'locked', tone: 'red', currency: '', due: 0, limit: 0 }
  }
  if (state.stopped && state.pass_until && stopped) {
    return { kind: 'pass', tone: 'orange', currency: stopped.currency, due: stopped.due, limit: stopped.limit, until: state.pass_until }
  }
  let best: FeeBar | null = null
  for (const b of state.books) {
    const x = b.locked ? null : bookBar(b)
    if (x && (!best || rank(x) < rank(best))) best = x
  }
  return best
}

// hideKey names a yellow bar put away for the day: it comes back the next
// day, or at once when it turns orange or red.
export function hideKey(merchant: number, bar: FeeBar, day: string): string {
  return `fee_bar:${merchant}:${bar.kind}:${bar.currency}:${day}`
}

// bookShown is the book the fee page shows, pays and lists the months of:
// the one picked, else the one that stopped the merchant (that is the one to
// pay), else the store's own currency. A merchant with stores in two
// countries owes in two: the page knew only the first store's, and paying it
// did not start a merchant the other had stopped (review d70f746 F18-7).
export function bookShown<B extends { currency: string; locked: boolean }>(books: readonly B[], own: string, picked = ''): B | null {
  return books.find(b => b.currency === picked) ?? books.find(b => b.locked) ?? books.find(b => b.currency === own) ?? null
}
