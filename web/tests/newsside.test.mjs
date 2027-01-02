// Run with: node --test tests/newsside.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { besideNews } from '../src/newsSide.ts'

const c = id => ({ id })
const ids = list => list.map(x => x.id)
const home = { top: c(1), flash: [c(5), c(6)], items: [c(2), c(4), c(3), c(7), c(8), c(9), c(10), c(11), c(12)] }

test('the news being read is not listed beside itself', () => {
  const b = besideNews(2, [c(11)], [c(1), c(4), c(2)], home)
  assert.deepEqual(ids(b.today), [1, 4])
  assert.deepEqual(ids(b.more), [3, 7, 8, 9, 10])
  assert.deepEqual(ids(besideNews(5, [], [], home).flash), [6])
})
test('a news stands beside it once', () => {
  const b = besideNews(9, [c(1), c(7)], [c(1), c(4)], home)
  assert.deepEqual(ids(b.today), [4])
  assert.deepEqual(ids(b.more), [2, 3, 8, 10, 11])
  // the same one on top and in the list, or a brief in the list too
  assert.deepEqual(ids(besideNews(99, [], [], { top: c(1), flash: [c(3)], items: [c(1), c(3), c(2)] }).more), [1, 2])
})
test('without the home (under 1600 wide, or it did not load) the left has nothing', () => {
  assert.deepEqual(besideNews(2, [], [c(2), c(3)], null), { today: [c(3)], flash: [], more: [] })
})
