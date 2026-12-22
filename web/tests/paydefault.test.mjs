// Run with: node --test tests/paydefault.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { allowedPay } from '../src/payDefault.ts'

test('the way of paying starts on one the store takes', () => {
  const cash = { type: 'cash', channel_id: 0 }
  // not read yet, or everything taken: as it is
  assert.equal(allowedPay(null, cash), cash)
  assert.equal(allowedPay({ cash: true, card: true, channels: [] }, cash), cash)
  assert.equal(allowedPay({ card: false, channels: [] }, cash), cash)
  // review 5b80f72 F08-10: no cash at this store
  assert.deepEqual(allowedPay({ cash: false, card: true, channels: [{ id: 7 }] }, cash), { type: 'card', channel_id: 0 })
  assert.deepEqual(allowedPay({ cash: false, card: false, channels: [{ id: 7 }, { id: 9 }] }, cash), { type: 'online', channel_id: 7 })
  // online chosen: a channel the store has
  assert.deepEqual(allowedPay({ cash: true, card: false, channels: [{ id: 7 }, { id: 9 }] }, { type: 'online', channel_id: 0 }), { type: 'online', channel_id: 7 })
  const nine = { type: 'online', channel_id: 9 }
  assert.equal(allowedPay({ cash: true, card: false, channels: [{ id: 7 }, { id: 9 }] }, nine), nine)
  // what else the box holds is kept
  assert.deepEqual(allowedPay({ cash: false, card: true, channels: [] }, { type: 'cash', channel_id: 0, note: 'x' }), { type: 'card', channel_id: 0, note: 'x' })
  // a store that takes nothing: left as it is, the server says why
  assert.equal(allowedPay({ cash: false, card: false, channels: [] }, cash), cash)
})

test('a parcel paid when it is picked up stays so chosen', () => {
  // review 21f1e0c F01-1: 到付 jumped back to cash (or card, or online), and the press wrote the parcel paid
  const cod = { type: 'cod', channel_id: 0, note: '' }
  assert.equal(allowedPay({ cash: true, card: true, channels: [{ id: 7 }] }, cod), cod)
  assert.equal(allowedPay({ cash: true, channels: [] }, cod), cod)
  assert.equal(allowedPay({ cash: false, card: true, channels: [] }, cod), cod)
  assert.equal(allowedPay({ cash: false, card: false, channels: [{ id: 7 }] }, cod), cod)
  assert.equal(allowedPay(null, cod), cod)
  // and back from it to a way the store does not take: the first it does
  assert.deepEqual(allowedPay({ cash: false, card: true, channels: [] }, { type: 'cash', channel_id: 0, note: '' }), { type: 'card', channel_id: 0, note: '' })
})
