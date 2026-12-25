// The pages' own small rules changed by the first batch of review R12
// (docs/reviews/R12-d70f746.md): a box of money that may stay empty, what a
// run is short of, what a bag's label asks for, a transfer that is still
// waited on, and a group order whose order was called off.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { amountOr } from '../src/amountText.ts'
import { gorderShows } from '../src/gorderState.ts'
import { bagPay, claimWaits, runShort } from '../src/runCore.ts'

test('F18-2: only an empty box is "none"; what cannot be read is not', () => {
  assert.equal(amountOr('', 0), 0)
  assert.equal(amountOr('  ', 0), 0)
  assert.equal(amountOr('5000', 0), 500000)
  assert.equal(amountOr('5000.50', 0), 500050)
  assert.equal(amountOr('0', 0), 0)
  for (const x of ['5,000', '₱5000', '５０００', '5 000', '5oo', '-1', '1e3', '.']) assert.equal(amountOr(x, 0), null, x)
})

test('F19-6: a run paid first is short of what nobody paid yet', () => {
  // needs 5 orders: 6 are in, 3 of them paid
  assert.deepEqual(runShort({ need_orders: 5, counted: 3, counted_goods: 90000 }), { orders: 2 })
  assert.equal(runShort({ need_orders: 5, counted: 5, counted_goods: 0 }), null)
  // needs goods of 1,500.00: 1,320.00 count
  assert.deepEqual(runShort({ need_amount: 150000, counted: 9, counted_goods: 132000 }), { amount: 18000 })
  assert.equal(runShort({ need_amount: 150000, counted: 9, counted_goods: 150000 }), null)
  assert.equal(runShort({ need_orders: null, need_amount: null, counted: 0, counted_goods: 0 }), null)
})

test('F19-5: the bag of a run paid first never says "take it at the door"', () => {
  assert.equal(bagPay('any', { paid: false }), 'take')
  assert.equal(bagPay('any', { paid: true }), 'paid')
  assert.equal(bagPay('first', { paid: false }), 'unpaid')
  assert.equal(bagPay('first', { paid: false, claim: { status: 'rejected' } }), 'unpaid')
  assert.equal(bagPay('first', { paid: false, claim: { status: 'submitted' } }), 'checking')
  assert.equal(bagPay('first', { paid: true, claim: { status: 'confirmed' } }), 'paid')
})

test('F19-3: a transfer is answered only while it is the one waited on', () => {
  const orders = [{ order_id: 1, claim: { id: 7, status: 'submitted' } }, { order_id: 2, claim: { id: 8, status: 'confirmed' } }, { order_id: 3 }]
  assert.equal(claimWaits(orders, 1, 7), true)
  assert.equal(claimWaits(orders, 1, 6), false) // another was sent since
  assert.equal(claimWaits(orders, 2, 8), false) // somebody answered it
  assert.equal(claimWaits(orders, 3, 9), false)
  assert.equal(claimWaits(orders, 4, 7), false)
})

test('B42-4: a group order whose order was called off was ordered all the same', () => {
  assert.deepEqual(gorderShows(null), { ordered: false, dead: false })
  assert.deepEqual(gorderShows({ state: 'open' }), { ordered: false, dead: false })
  assert.deepEqual(gorderShows({ state: 'ordered', order: { status: 'preparing' } }), { ordered: true, dead: false })
  assert.deepEqual(gorderShows({ state: 'cancelled', order: { status: 'rejected' } }), { ordered: true, dead: true })
  assert.deepEqual(gorderShows({ state: 'cancelled', order: { status: 'cancelled' } }), { ordered: true, dead: true })
  assert.deepEqual(gorderShows({ state: 'cancelled' }), { ordered: false, dead: false }) // called off before anything was ordered
})
