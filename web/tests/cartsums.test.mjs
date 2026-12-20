// Run with: node --test tests/cartsums.test.mjs
// The store page's cart bar (src/cartSums.ts), moved out of the store page
// when it became the shell and the classic template (docs/STORE_THEME_DESIGN.md
// §12). The numbers are worked out by hand; the dish promotions are those of
// tests/dishpromo.test.mjs.
import test from 'node:test'
import assert from 'node:assert/strict'
import { cartSums } from '../src/cartSums.ts'

const m2 = { id: 1, kind: 'amount_off', value: 2000, threshold: 20000 }
const free = { id: 2, kind: 'free_delivery', value: 0, threshold: 50000 }
const pct = { id: 3, kind: 'percent_off', value: 1000, threshold: 0, max_discount: 3000 }
const lines = [{ item_id: 1, unit: 16900, qty: 1 }, { item_id: 2, unit: 9900, qty: 2 }] // 169 + 99 × 2 = 367

test('money off once over its threshold, free delivery the next offer', () => {
  const s = cartSums({ lines, promos: [m2, free], deliveryFee: 0, append: false })
  assert.equal(s.count, 3)
  assert.equal(s.subtotal, 36700)
  assert.equal(s.promo, m2)
  assert.equal(s.off, 2000)
  assert.equal(s.now, 34700)
  assert.equal(s.next, free) // 500 not reached: ₱133 more
})

test('the offer that saves the most, a percentage up to its cap', () => {
  const s = cartSums({ lines, promos: [m2, pct], deliveryFee: 0, append: false })
  assert.equal(s.promo, pct) // 10% of 367 = 36.70, capped at 30
  assert.equal(s.off, 3000)
  assert.equal(s.now, 33700)
})

test('free delivery against money off: the fee where the customer is decides, money off on a tie', () => {
  const cheap = { ...free, threshold: 0 }
  let s = cartSums({ lines, promos: [cheap, m2], deliveryFee: 2000, append: false })
  assert.equal(s.promo, m2)
  assert.equal(s.now, 34700)
  s = cartSums({ lines, promos: [cheap, m2], deliveryFee: 5000, append: false })
  assert.equal(s.promo, cheap) // the fee comes off at checkout, not here
  assert.equal(s.off, 0)
  assert.equal(s.now, 36700)
})

test('dish promotions first, the order promotion on what is left', () => {
  const half = { id: 4, kind: 'dish_second', value: 5000, item_ids: [10] }
  const dish = { id: 5, kind: 'dish_percent', value: 2000, item_ids: [11] }
  const m5 = { id: 6, kind: 'amount_off', value: 5000, threshold: 30000 }
  const s = cartSums({ lines: [{ item_id: 10, unit: 6900, qty: 3 }, { item_id: 11, unit: 16900, qty: 1 }], promos: [half, dish, m5], deliveryFee: 0, append: false })
  assert.equal(s.subtotal, 37600) // 69 × 3 + 169
  assert.equal(s.dishOff, 3450 + 3380) // the second tea at half, the chicken at 20% off
  assert.equal(s.goods, 30770)
  assert.equal(s.promo, m5) // 307.70 is over 300
  assert.equal(s.off, 5000 + 6830)
  assert.equal(s.now, 25770)
})

test('a line gone from the menu counts nothing; adding to an order works no offers out', () => {
  let s = cartSums({ lines: [...lines, { item_id: 9, unit: null, qty: 2 }], promos: [m2], deliveryFee: 0, append: false })
  assert.equal(s.count, 5)
  assert.equal(s.subtotal, 36700)
  s = cartSums({ lines, promos: [m2, free], deliveryFee: 0, append: true })
  assert.deepEqual([s.promo, s.off, s.now, s.next], [null, 0, 36700, null])
})

test("a table's round: no offers at the table until checkout, no delivery; the sum of its lines", () => {
  // what the old DineMenu.vue added up, now the table shell's cartSums call
  const s = cartSums({ lines: [{ item_id: 1, unit: 16900, qty: 2 }, { item_id: 2, unit: 9900, qty: 1 }, { item_id: 9, unit: null, qty: 1 }], promos: [], deliveryFee: 0, append: false })
  // 169 × 2 + 99 = 437; the line no longer sold at the table counts nothing
  assert.deepEqual([s.count, s.subtotal, s.dishOff, s.off, s.now, s.promo, s.next], [4, 43700, 0, 0, 43700, null, null])
})
