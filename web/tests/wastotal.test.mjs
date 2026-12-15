// Run with: node --test tests/wastotal.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { wasTotal } from '../src/wasTotal.ts'

test('what the order was before the store took things off', () => {
  const v = (total_before, total_after) => ({ total_before, total_after })
  assert.equal(wasTotal([], 8000), null)
  assert.equal(wasTotal(null, 8000), null)
  // one taken off: 80 → 60
  assert.equal(wasTotal([v(8000, 6000)], 6000), 8000)
  // two in a row: 80 → 60 → 50 was 80
  assert.equal(wasTotal([v(8000, 6000), v(6000, 5000)], 5000), 8000)
  // review 5b80f72 F01-11: 80 → 60, then the customer added 40: it reads 100, with no "was 80"
  assert.equal(wasTotal([v(8000, 6000)], 10000), null)
  // added in between: 80 → 60, +40 = 100, → 70: it was 100
  assert.equal(wasTotal([v(8000, 6000), v(10000, 7000)], 7000), 10000)
  // a void that changed nothing (a free gift)
  assert.equal(wasTotal([v(8000, 8000)], 8000), null)
})
