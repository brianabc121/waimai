// Run with: node --test tests/listkeep.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { goneOf, keptOf } from '../src/views/plaza/listKeep.ts'

const posts = [{ id: 1 }, { id: 2 }, { id: 3 }, { id: 4 }, { id: 5 }]
const of = (...ids) => p => ids.includes(p.id)

test('the posts that stay', () => {
  assert.deepEqual(keptOf(posts, of(1, 5)).map(p => p.id), [2, 3, 4])
  assert.deepEqual(keptOf([{ id: 1 }], of(9)), [{ id: 1 }])
})
test('the next page starts as many earlier as posts are gone, each counted once', () => {
  assert.equal(goneOf([...posts, { id: 2 }], of(2, 5)), 2)
  assert.equal(goneOf(posts, of(9)), 0)
})
