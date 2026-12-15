// Run with: node --test tests/keep.test.mjs
// Browser storage that is off or full must not stop a page (review 5b80f72
// F01-6, F02-26): writes are skipped, reads are nothing.
import test from 'node:test'
import assert from 'node:assert/strict'
import { keepDrop, keepGet, keepJSON, keepSet, keeper } from '../src/keep.ts'

function fakeStore() {
  const m = new Map()
  return { getItem: k => m.has(k) ? m.get(k) : null, setItem: (k, v) => m.set(k, String(v)), removeItem: k => m.delete(k) }
}
const broken = { getItem() { throw new Error('SecurityError') }, setItem() { throw new Error('QuotaExceededError') }, removeItem() { throw new Error('SecurityError') } }

test('kept values are read back, from the storage asked for', () => {
  globalThis.localStorage = fakeStore(); globalThis.sessionStorage = fakeStore()
  keepSet('a', '1'); keepSet('a', '2', 'session')
  assert.equal(keepGet('a'), '1')
  assert.equal(keepGet('a', 'session'), '2')
  keepDrop('a')
  assert.equal(keepGet('a'), null)
  keepSet('j', '{"x":3}')
  assert.deepEqual(keepJSON('j', {}), { x: 3 })
  keepSet('bad', '{x')
  assert.deepEqual(keepJSON('bad', { y: 1 }), { y: 1 })
})

test('storage that throws is skipped, not thrown', () => {
  globalThis.localStorage = broken; globalThis.sessionStorage = broken
  assert.doesNotThrow(() => keepSet('a', '1'))
  assert.equal(keepGet('a'), null)
  assert.doesNotThrow(() => keepDrop('a'))
  assert.deepEqual(keepJSON('a', [1]), [1])
  const k = keeper('session')
  assert.doesNotThrow(() => k.setItem('x', 'y'))
  assert.equal(k.getItem('x'), null)
})

test('storage that cannot even be named is skipped too', () => {
  Object.defineProperty(globalThis, 'localStorage', { configurable: true, get() { throw new Error('SecurityError') } })
  assert.equal(keepGet('a'), null)
  assert.doesNotThrow(() => keepSet('a', '1'))
  delete globalThis.localStorage
})
