// Run with: node --test tests/notespread.test.mjs
// A supplier note's discount or tax shared into its lines (KC17,
// docs/INVOICE_SCAN_DESIGN.md §7.3): the same numbers as the server's
// TestStockSampleKCS22Spread, worked out by hand.
import test from 'node:test'
import assert from 'node:assert/strict'
import { spread } from '../src/noteSpread.ts'

const all = n => Array(n).fill(true)

test('KC-S22: −₱20.00 over 生珍珠 240.00, 黑糖 115.00, 椰果 400.00', () => {
  // −2000 × 24000 ÷ 75500 = −635.76…, × 11500 = −304.63…, × 40000 = −1059.60…
  // toward zero −635, −304, −1059 (−1998); the two cents left to .76 and .63
  assert.deepEqual(spread(-2000, [24000, 11500, 40000], all(3)), [-636, -305, -1059])
})

test('KC-S22: 黑糖 all refused takes no part', () => {
  // Σa = 64000: −2000 × 24000 ÷ 64000 = −750, × 40000 = −1250, nothing left
  assert.deepEqual(spread(-2000, [24000, 11500, 40000], [true, false, true]), [-750, 0, -1250])
})

test('tax added is shared the same way', () => {
  // 9060 × 24000 ÷ 75500 = 2880.0…, × 11500 = 1380.0…, × 40000 = 4800.0…
  assert.deepEqual(spread(9060, [24000, 11500, 40000], all(3)), [2880, 1380, 4800])
})

test('the cents left: the largest fraction, then the larger amount, then the earlier line', () => {
  // −1 over three of 100: −0.33… each, all the same: the first
  assert.deepEqual(spread(-1, [100, 100, 100], all(3)), [-1, 0, 0])
  // −2 over 100 and 300: −0.5 and −1.5 → 0 and −1, fractions .5 and .5: the larger amount
  assert.deepEqual(spread(-2, [100, 300], all(2)), [0, -2])
  // 5 over 100 and 300: 1.25 and 3.75 → 1 and 3, the cent to .75
  assert.deepEqual(spread(5, [100, 300], all(2)), [1, 4])
})

test('nothing to share, no line to share it, a line below 0', () => {
  assert.deepEqual(spread(0, [100, 200], all(2)), [0, 0])
  assert.equal(spread(-100, [100, 200], [false, false]), null)
  assert.equal(spread(-100, [0, 0], all(2)), null)
  // −500 over 100 and 300: −125 and −375, both below 0
  assert.equal(spread(-500, [100, 300], all(2)), null)
})

test('large amounts stay exact', () => {
  const out = spread(-123456789, [900000000000, 100000000000, 7], all(3))
  assert.equal(out.reduce((s, x) => s + x, 0), -123456789)
})
