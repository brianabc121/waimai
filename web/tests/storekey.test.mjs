// Run with: node --test tests/storekey.test.mjs
// The key of a store's page (storeKey.ts, review d70f746 F17-10).
import test from 'node:test'
import assert from 'node:assert/strict'
import { storeKey } from '../src/storeKey.ts'

test('a 拼单, a group order and an add-on are pages of their own', () => {
  assert.equal(storeKey('/s/tea', {}), '/s/tea')
  assert.equal(storeKey('/s/tea', { run: 'abc' }), '/s/tea?run=abc')
  assert.notEqual(storeKey('/s/tea', { run: 'abc' }), storeKey('/s/tea', { run: 'xyz' }))
  assert.equal(storeKey('/s/tea', { gorder: 'g1' }), '/s/tea?gorder=g1')
  assert.equal(storeKey('/s/tea', { append: '9' }), '/s/tea?append=9')
})

test('what else the address carries opens no new page', () => {
  assert.equal(storeKey('/s/tea', { tab: 'posts', lang: 'en', run: '' }), '/s/tea')
  assert.equal(storeKey('/s/tea', { run: ['a', 'b'] }), '/s/tea')
})
