// Run with: node --test tests/cashkeys.test.mjs
// The quick amounts of the cash boxes (docs/CASH_CHANGE_DESIGN.md §5.1): the
// examples of the design, worked out by hand.
import test from 'node:test'
import assert from 'node:assert/strict'
import { cashKeys } from '../src/cashKeys.ts'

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
