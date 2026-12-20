// What the store page's cart bar shows (docs/STORE_THEME_DESIGN.md §12): the
// cart's sum, what the dish promotions and the best order promotion take off
// it, and the next offer within reach. Moved here unchanged from the store
// page when it became the platform's shell and the classic template; the
// checkout's quote, worked out by the server, is what is paid.
import { dishSavings, isDishPromo } from './dishPromo.ts'
import type { Promotion } from './types'

// A cart line with its unit price on the menu now: null when the item or one
// of its options is gone (cart.ts linePrice).
export interface SumLine { item_id: number; unit: number | null; qty: number }

export interface SumsIn {
  lines: SumLine[]
  // the promotions running right now for the cart's service
  promos: Promotion[]
  // the delivery fee where the customer is (0 when not known or not delivering):
  // free delivery is weighed with it
  deliveryFee: number
  // adding to an order (?append=): its offers are worked out with the whole
  // order on the next page
  append: boolean
}

export interface Sums {
  count: number
  // the goods at their menu prices
  subtotal: number
  // what the dish promotions take off, and what is left for an order promotion's threshold
  dishOff: number
  goods: number
  // the order promotion the cart earns (the one that saves the most) and all it saves with the dish promotions
  promo: Promotion | null
  off: number
  now: number
  // the nearest order promotion not reached yet
  next: Promotion | null
}

// saving is what an order promotion takes off goods worth sub.
export function saving(p: Promotion, sub: number) {
  if (p.kind === 'amount_off') return Math.min(p.value, sub)
  if (p.kind === 'percent_off') return Math.min(Math.round(sub * p.value / 10000), p.max_discount ?? Infinity, sub)
  return 0
}

export function cartSums(i: SumsIn): Sums {
  const count = i.lines.reduce((n, l) => n + l.qty, 0)
  const subtotal = i.lines.reduce((s, l) => s + (l.unit ?? 0) * l.qty, 0)
  // what the dish promotions take off the cart; a promotion on the whole order
  // counts its threshold on what is left (docs/PRICING_REVIEW.md step 4)
  const dishOff = i.append ? 0 : dishSavings(i.promos, i.lines.map(l => ({ item_id: l.item_id, unit: l.unit ?? 0, qty: l.qty })))
  const goods = subtotal - dishOff
  const ahead = i.promos.filter(p => !isDishPromo(p) && p.threshold > goods).sort((a, b) => a.threshold - b.threshold)[0]
  const next = ahead && subtotal > 0 && !i.append ? ahead : null
  // the offer the cart already earns, worked out as the server will at
  // checkout: the one that saves the most; free delivery with the fee not yet
  // known still counts, behind any money off
  let best: Promotion | null = null, bestTotal = -1
  for (const p of i.promos) {
    if (isDishPromo(p) || goods <= 0 || p.threshold > goods) continue
    const total = p.kind === 'free_delivery' ? i.deliveryFee : saving(p, goods)
    if (total > bestTotal || (total === bestTotal && best?.kind === 'free_delivery' && p.kind !== 'free_delivery')) { best = p; bestTotal = total }
  }
  if (i.append) return { count, subtotal, dishOff, goods, promo: null, off: 0, now: goods, next }
  const off = (best && best.kind !== 'free_delivery' ? saving(best, goods) : 0) + dishOff
  return { count, subtotal, dishOff, goods, promo: best, off, now: subtotal - off, next }
}
