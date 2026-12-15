// F05a-14: unit names with digits, spaces or dots read back from a count
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readCount } from '../src/countSplit.ts'

const box = [{ id: 7, name: '箱(12瓶)' }, { id: 0, name: '瓶' }]
test('a name with digits and brackets', () => {
  assert.deepEqual(readCount('2 箱(12瓶) 3 瓶', box), { 7: '2', 0: '3' })
})
test('a name that starts with a number and one that holds a space', () => {
  const us = [{ id: 3, name: 'big box' }, { id: 4, name: '500ml瓶' }, { id: 0, name: 'ml' }]
  assert.deepEqual(readCount('1 big box 2 500ml瓶 250 ml', us), { 3: '1', 4: '2', 0: '250' })
})
test('the longest name wins', () => {
  const us = [{ id: 1, name: '箱' }, { id: 2, name: '箱子' }, { id: 0, name: 'pc' }]
  assert.deepEqual(readCount('1 箱子 2 箱', us), { 2: '1', 1: '2' })
})
test('decimals, and what does not read', () => {
  const us = [{ id: 0, name: 'kg' }]
  assert.deepEqual(readCount('1.25 kg', us), { 0: '1.25' })
  assert.equal(readCount('1.25 斤', us), null)
  assert.equal(readCount('1 kg 2 kg', us), null)
  assert.equal(readCount('kg', us), null)
  assert.equal(readCount('', us), null)
})
