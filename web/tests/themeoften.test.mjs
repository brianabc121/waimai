// Run with: node --test tests/themeoften.test.mjs
// What the template SDK keeps of how often a customer picked things
// (src/themes/sdk/often.ts: mart's usual buys, quick's often ordered) and how
// it says "x ago" (src/themes/sdk/ago.ts). Review 21f1e0c F15-5, F15-19.
import test from 'node:test'
import assert from 'node:assert/strict'
import { oftenBump, oftenOrder, oftenRead, oftenText } from '../src/themes/sdk/often.ts'
import { agoParts } from '../src/themes/sdk/ago.ts'

const map = (...pairs) => new Map(pairs)

test('what is kept is read back as it was written; what is not a pick is passed over', () => {
  const m = oftenRead('3:2,7:1')
  assert.deepEqual([...m], [[3, 2], [7, 1]])
  assert.equal(oftenText(m), '3:2,7:1')
  assert.deepEqual([...oftenRead('x,5:0,-1:2,4:3')], [[4, 3]])
  assert.deepEqual([...oftenRead('')], [])
})

test('a full list still learns: the one picked least goes, never the one just picked', () => {
  // F15-5: three kept at most; a fourth, picked once, used to come last and go at once
  const full = map([1, 5], [2, 1], [3, 2])
  const a = oftenBump(full, 4, 3)
  assert.deepEqual([...a], [[1, 5], [3, 2], [4, 1]])
  // picked again it climbs, and stays
  const b = oftenBump(a, 4, 3)
  assert.deepEqual([...b], [[1, 5], [3, 2], [4, 2]])
  // what was given is not changed
  assert.deepEqual([...full], [[1, 5], [2, 1], [3, 2]])
})

test('of two picked as little, the one picked longest ago goes', () => {
  assert.deepEqual([...oftenBump(map([1, 1], [2, 1], [3, 5]), 9, 3)], [[2, 1], [3, 5], [9, 1]])
})

test('one already kept counts one more and is the latest', () => {
  assert.deepEqual([...oftenBump(map([1, 2], [2, 3]), 1, 24)], [[2, 3], [1, 3]])
  // room for none is room for the one just picked
  assert.deepEqual([...oftenBump(map([7, 4]), 8, 0)], [[8, 1]])
})

test('the most picked first; of two picked as often, the later one first', () => {
  assert.deepEqual(oftenOrder(map([2, 3], [1, 3], [5, 1])), [1, 2, 5])
  assert.deepEqual(oftenOrder(map()), [])
})

test('"ago" is rounded first, then given its unit', () => {
  // F15-19: 3,590 seconds were "60 minutes ago", 86,000 "24 hours ago"
  assert.deepEqual(agoParts(-3590), [-1, 'hour'])
  assert.deepEqual(agoParts(-86000), [-1, 'day'])
  assert.deepEqual(agoParts(-90), [-2, 'minute'])
  assert.deepEqual(agoParts(-20), [0, 'minute'])
  assert.ok(Object.is(agoParts(-20)[0], 0), 'not minus nothing')
  assert.deepEqual(agoParts(-5400), [-2, 'hour'])
  assert.deepEqual(agoParts(-3 * 86400), [-3, 'day'])
  assert.deepEqual(agoParts(7200), [2, 'hour'])
  assert.deepEqual(agoParts(-59 * 60), [-59, 'minute'])
  assert.deepEqual(agoParts(-23 * 3600), [-23, 'hour'])
})
