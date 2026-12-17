// Run with: node --test tests/cashkeys.test.mjs
// The quick amounts of the cash boxes (docs/CASH_CHANGE_DESIGN.md §5.1): the
// examples of the design, worked out by hand.
import test from 'node:test'
import assert from 'node:assert/strict'
import { cashKeys, cashRound } from '../src/cashKeys.ts'

const rule = (country, notes, verified = true) => ({ country, currency: '', notes, coins: [], min_unit: 1, rounding: 'down',
  big_notes: [], float_suggest: 0, habit: '', verified })
const PH = rule('PH', [5000, 10000, 20000, 50000, 100000])
const JP = rule('JP', [100000, 500000, 1000000])
const VN = rule('VN', [100000, 200000, 500000, 1000000, 2000000, 5000000, 10000000, 20000000, 50000000])

test('the notes of a country checked', () => {
  assert.deepEqual(cashKeys(36400, PH), [40000, 50000, 100000]) // ₱364 → 400, 500, 1,000
  assert.deepEqual(cashKeys(238000, JP), [300000, 500000, 1000000]) // ¥2,380 → 3,000, 5,000, 10,000
  assert.deepEqual(cashKeys(18500000, VN), [20000000, 50000000]) // ₫185,000 → 200,000, 500,000
  assert.deepEqual(cashKeys(3600, PH), [5000, 10000, 20000]) // ₱36 → 50, 100, 200
  assert.deepEqual(cashKeys(40000, PH), [50000, 100000]) // ₱400: 400 itself is 刚好, not a key
})

test('a country not checked: round 1, 2 and 5 of the currency', () => {
  assert.deepEqual(cashKeys(36400, null), [40000, 50000, 100000])
  assert.deepEqual(cashKeys(36400, { ...PH, verified: false }), [40000, 50000, 100000])
  assert.deepEqual(cashKeys(19700, null), [20000, 50000, 100000]) // ₱197 → 200, 500, 1,000
  assert.deepEqual(cashKeys(1950, null), [2000, 5000, 10000]) // RM19.50 → 20, 50, 100
})

test('nothing to take, no keys', () => {
  assert.deepEqual(cashKeys(0, PH), [])
  assert.deepEqual(cashKeys(-100, null), [])
})

// docs/CASH_CHANGE_DESIGN.md §5.2 and the samples LQ-S3, LQ-S5, LQ-S10, worked
// out by hand; the rule of pricing.CashRound (Go: TestCashRoundSamples)
test('cash taken to the smallest unit', () => {
  assert.equal(cashRound(36310, 100, 'down'), 10) // ₱363.10 → 363
  assert.equal(cashRound(17448, 100, 'down'), 48) // ₱174.48 → 174
  assert.equal(cashRound(17460, 100, 'nearest'), -40) // ₱174.60 → 175
  assert.equal(cashRound(17450, 100, 'nearest'), -50) // a half goes up
  assert.equal(cashRound(17449, 100, 'nearest'), 49)
  assert.equal(cashRound(22347, 5, 'down'), 2) // RM223.47 → 223.45
  assert.equal(cashRound(22348, 5, 'down'), 3)
  assert.equal(cashRound(22347, 5, 'nearest'), 2) // → 223.45
  assert.equal(cashRound(22348, 5, 'nearest'), -2) // → 223.50
  assert.equal(cashRound(36300, 100, 'down'), 0) // already whole
  assert.equal(cashRound(1235, 10, 'nearest'), -5) // NZ$12.35 → 12.40
  assert.equal(cashRound(18565000, 100000, 'down'), 65000) // ₫185,650 → 185,000
})

test('nothing to round: no unit, none, nothing due', () => {
  assert.equal(cashRound(36310, 0, 'down'), 0)
  assert.equal(cashRound(36310, 1, 'down'), 0)
  assert.equal(cashRound(36310, 100, 'none'), 0)
  assert.equal(cashRound(36310, 100, undefined), 0)
  assert.equal(cashRound(0, 100, 'down'), 0)
  assert.equal(cashRound(-10, 100, 'down'), 0)
})
