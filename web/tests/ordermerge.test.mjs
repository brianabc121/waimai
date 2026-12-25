// Run with: node --test tests/ordermerge.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { mergeOrders } from '../src/orderMerge.ts'

const o = (id, min, v = 1) => ({ id, v, created_at: `2026-12-24T10:${String(min).padStart(2, '0')}:00.123456Z` })
const at = x => x.created_at
const list = [o(1, 0), o(2, 5), o(3, 10)]

test('a changed order is replaced where it stands', () => {
  assert.deepEqual(mergeOrders(list, [2], [o(2, 5, 2)], at), [o(1, 0), o(2, 5, 2), o(3, 10)])
})

test('an order that did not come back left the list', () => {
  assert.deepEqual(mergeOrders(list, [1, 3], [o(3, 10, 2)], at).map(x => x.id + ':' + x.v), ['2:1', '3:2'])
})

test('a new one goes in by its time, one of another page changes nothing', () => {
  assert.deepEqual(mergeOrders(list, [9], [o(9, 7)], at).map(x => x.id), [1, 2, 9, 3])
  assert.deepEqual(mergeOrders(list, [8], [o(8, 20)], at).map(x => x.id), [1, 2, 3, 8])
  assert.deepEqual(mergeOrders([], [8], [o(8, 20)], at).map(x => x.id), [8])
  assert.deepEqual(mergeOrders(list, [77], [], at), list)
})

test('times are compared as times, not as text', () => {
  const a = { id: 1, created_at: '2026-12-24T10:00:00.5Z' }, b = { id: 2, created_at: '2026-12-24T10:00:00Z' }
  assert.deepEqual(mergeOrders([a], [2], [b], at).map(x => x.id), [2, 1])
})
