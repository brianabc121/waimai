// Run with: node --test tests/runblock.test.mjs
// The dispatch desk's blocks of a 商家拼单 and how many orders go in one
// hand-out (runBlock.ts, review d70f746 F14-3, F14-4).
import test from 'node:test'
import assert from 'node:assert/strict'
import { allIn, blockOf, PICK_MAX, pickMore } from '../src/runBlock.ts'

test('orders of one run on two riders are two blocks, those not given out a third', () => {
  assert.equal(blockOf(7, true, 11), '7:11')
  assert.equal(blockOf(7, true, 12), '7:12')
  assert.equal(blockOf(7, true, 0), '7:back') // brought back by an outside courier: not one still to go out (review bea0966 F14-6)
  assert.equal(blockOf(7, false, 11), '7:0') // picked for somebody, not given yet
  assert.equal(blockOf(0, true, 11), '')
})

const ids = n => Array.from({ length: n }, (_, i) => i + 1)

test('at most as many as the server takes in one hand-out', () => {
  assert.equal(PICK_MAX, 20)
  assert.equal(pickMore([], ids(25)).length, 20)
  assert.deepEqual(pickMore([101, 102], ids(25)).slice(0, 3), [101, 102, 1])
  assert.equal(pickMore([101, 102], ids(25)).length, 20)
  assert.deepEqual(pickMore([1, 2], [2, 3]), [1, 2, 3])
})

test('the box of a block is ticked when all are in, or as many as go', () => {
  assert.equal(allIn([], []), false)
  assert.equal(allIn([1, 2], [1, 2]), true)
  assert.equal(allIn([1], [1, 2]), false)
  assert.equal(allIn(ids(20), ids(25)), true) // the other 5 go with the next
  assert.equal(allIn(ids(20), [30, 31]), false) // none of these are in
})
