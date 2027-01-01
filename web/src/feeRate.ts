import { storeDay } from './storeDay.ts'

// rateText writes a rate in basis points as a percentage: 500 → 5%, 50 → 0.5%.
// On its own, so a page that only says a rate (opening a store) does not
// carry the fee pages' words.
export function rateText(bp: number): string {
  return String(Math.round(bp) / 100) + '%'
}

// SignupFee is what the server says a store opened in a country now would be
// charged (FeeLinkRates): the rates by where an order is placed, and when
// nothing is charged on the mall's and the store link's orders, the first
// moment a rate saved already charges one of them.
export interface SignupFee { mall_bp: number; web_bp: number; own_bp: number; free_until?: string }

// signupFeeNote picks the words the last step of opening a store says of the
// platform's fee (docs/PLATFORM_FEE_DESIGN.md §4.13): the rates; or, where
// the platform charges nothing (a country made free to win its first
// stores), that it is free, and from which day on the store's clock it is
// charged again when that is saved already, also where the store's own orders
// are charged. None without the rates.
export function signupFeeNote(f: SignupFee | null | undefined, tz: string): { key: string; vars: Record<string, string> } | null {
  if (!f) return null
  if (!f.mall_bp && !f.web_bp && !f.own_bp) {
    return f.free_until ? { key: 'su.fee_free_until', vars: { date: storeDay(f.free_until, tz) } } : { key: 'su.fee_free', vars: {} }
  }
  // free on the mall and the store link, the store's own orders not: until when is said of this one too (review 1184f67 F18-6)
  if (!f.mall_bp && !f.web_bp && f.free_until) return { key: 'su.fee_own_until', vars: { date: storeDay(f.free_until, tz), own: rateText(f.own_bp) } }
  return { key: f.own_bp ? 'su.fee_all' : 'su.fee', vars: { mall: rateText(f.mall_bp), web: rateText(f.web_bp), own: rateText(f.own_bp) } }
}
