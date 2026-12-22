// Run with: node --test tests/feedgone.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { isGone, unblock, unhide } from '../src/views/feed/gone.ts'

const post = (id, handle, brand) => ({ id, brand_id: brand ?? null, author: { handle } })

test('someone unblocked is no longer taken out of the lists', () => {
  const g = { blocked: 'may', dropped: [], hiddenBrands: [] }
  assert.equal(isGone(g, post(1, 'may')), true)
  unblock(g, 'may')
  // the lists are gone through again for something else: a post of one's own deleted
  g.dropped.push(9)
  assert.equal(isGone(g, post(1, 'may')), false)
  assert.equal(isGone(g, post(9, 'me')), true)
})

test('unblocking someone else leaves the one blocked here', () => {
  const g = { blocked: 'may', dropped: [], hiddenBrands: [] }
  unblock(g, 'lin')
  assert.equal(isGone(g, post(1, 'may')), true)
})

test('a store shown again is no longer taken out', () => {
  const g = { blocked: '', dropped: [], hiddenBrands: [7, 8] }
  assert.equal(isGone(g, post(2, '', 7)), true)
  unhide(g, 7)
  assert.equal(isGone(g, post(2, '', 7)), false)
  assert.equal(isGone(g, post(3, '', 8)), true)
  unhide(g, 99) // not hidden here: nothing
  assert.deepEqual(g.hiddenBrands, [8])
})
