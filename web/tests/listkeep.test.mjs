// Run with: node --test tests/listkeep.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { endAfter, endOf, goneOf, keptOf } from '../src/views/plaza/listKeep.ts'

// 1 and 2 are the city's own; the card "本城的看完了" stands over 3
const posts = [{ id: 1 }, { id: 2 }, { id: 3 }, { id: 4 }, { id: 5 }]
const of = (...ids) => p => ids.includes(p.id)

test('the card over the posts from afar goes to the next of them', () => {
  assert.equal(endAfter(posts, 3, of(3)), 4)
  assert.equal(endAfter(posts, 3, of(3, 4)), 5)
  assert.equal(endAfter(posts, 3, of(3, 4, 5)), 0, 'none of them is left: no card')
})
test('another post gone leaves the card where it is', () => {
  assert.equal(endAfter(posts, 3, of(1, 5)), 3)
  assert.equal(endAfter(posts, 3, of(9)), 3)
  assert.equal(endAfter(posts, 0, of(1)), 0, 'no card, none after')
  assert.equal(endAfter(posts, 7, of(1)), 7, 'the post is of a batch not shown yet')
})
test('in a batch the card is over the first post from afar that is shown', () => {
  assert.equal(endOf(posts, 2, of()), 3)
  assert.equal(endOf(posts, 2, of(3)), 4)
  assert.equal(endOf(posts, 0, of()), 1, 'the city has none of its own')
  assert.equal(endOf(posts, 2, of(3, 4, 5)), 0, 'all gone: the next batch carries it')
})
test('the posts that stay', () => {
  assert.deepEqual(keptOf(posts, of(1, 5)).map(p => p.id), [2, 3, 4])
  assert.deepEqual(keptOf([{ id: 1 }], of(9)), [{ id: 1 }])
})
test('the next page starts as many earlier as posts are gone, each counted once', () => {
  assert.equal(goneOf([...posts, { id: 2 }], of(2, 5)), 2)
  assert.equal(goneOf(posts, of(9)), 0)
})
