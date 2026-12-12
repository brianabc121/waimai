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
