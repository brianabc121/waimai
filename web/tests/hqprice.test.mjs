// Run with: node --test tests/hqprice.test.mjs
// The head office's editor works a store's price out as
// internal/pricing/chain.go does (LS-S1 of docs/PRICING_CHECK.md §4, the same
// numbers as TestPricingCheckSamplesChain).
import test from 'node:test'
import assert from 'node:assert/strict'
import { localPriceOK, planPrice, priceRange } from '../src/hqPrice.ts'

test('plan prices, rounded up', () => {
  assert.equal(planPrice(38000, 1500, 500), 44000) // 437.00 → 440.00
  assert.equal(planPrice(38000, -500, 500), 36500) // 361.00 → 365.00
  assert.equal(planPrice(38000, 0, 1), 38000)
  assert.equal(planPrice(38000, 1500, 500, 41000), 41000) // written in the plan
  assert.equal(planPrice(40000, 1500, 500), 46000)
  assert.equal(planPrice(40000, -500, 500), 38000)
  assert.equal(planPrice(9999, 700, 1), 10699) // 106.9893 → 106.99
})

test('the store\'s own price', () => {
  assert.deepEqual(priceRange(44000, 1000), [39600, 48400])
  assert.deepEqual(priceRange(36500, 1000), [32850, 40150])
  assert.deepEqual(priceRange(46000, 1000), [41400, 50600])
  assert.ok(localPriceOK('range', 44000, 1000, 47000))
  assert.ok(!localPriceOK('range', 44000, 1000, 49000))
  assert.ok(!localPriceOK('range', 36500, 1000, 32000))
  assert.ok(localPriceOK('range', 36500, 1000, 32850))
  assert.ok(!localPriceOK('locked', 44000, 1000, 44000))
  assert.ok(localPriceOK('free', 44000, 1000, 1))
})

// LS-S1b: the store's own price of a choice of a head office template, around
// the head office's price of the choice (a plan does not touch it)
test('the store\'s own price of a choice', () => {
  assert.equal(planPrice(12000, 1500, 500), 14000) // 珍珠奶茶 138.00 → 140.00
  assert.equal(planPrice(8000, 1500, 500), 9500) // 红茶 92.00 → 95.00
  assert.deepEqual(priceRange(1000, 1000), [900, 1100]) // 珍珠 10.00
  assert.ok(localPriceOK('range', 1000, 1000, 950))
  assert.deepEqual(priceRange(1500, 1000), [1350, 1650]) // 芝士奶盖 15.00
  assert.ok(!localPriceOK('range', 1500, 1000, 1700))
  assert.ok(localPriceOK('range', 1500, 1000, 1600))
  assert.deepEqual(priceRange(1200, 1000), [1080, 1320]) // 珍珠 12.00: 9.50 goes back
  assert.ok(!localPriceOK('range', 1200, 1000, 950))
})
