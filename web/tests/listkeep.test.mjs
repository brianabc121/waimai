// Run with: node --test tests/listkeep.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { goneOf, keptOf } from '../src/views/plaza/listKeep.ts'

const posts = [{ id: 1 }, { id: 2 }, { id: 3, far_head: true }, { id: 4 }, { id: 5 }]
const of = (...ids) => p => ids.includes(p.id)

test('the line over the far posts goes to the next of them', () => {
  assert.deepEqual(keptOf(posts, of(3)).map(p => [p.id, !!p.far_head]), [[1, false], [2, false], [4, true], [5, false]])
  assert.deepEqual(keptOf(posts, of(3, 4)).map(p => [p.id, !!p.far_head]), [[1, false], [2, false], [5, true]])
  assert.deepEqual(keptOf(posts, of(3, 4, 5)).map(p => p.id), [1, 2])
  assert.equal(posts[3].far_head, undefined, 'the post itself is not changed')
})
test('another post gone leaves the line where it is', () => {
  assert.deepEqual(keptOf(posts, of(1, 5)).map(p => [p.id, !!p.far_head]), [[2, false], [3, true], [4, false]])
  assert.deepEqual(keptOf([{ id: 1 }], of(9)), [{ id: 1 }])
})
test('the next page starts as many earlier as posts are gone, each counted once', () => {
  assert.equal(goneOf([...posts, { id: 2 }], of(2, 5)), 2)
  assert.equal(goneOf(posts, of(9)), 0)
})
