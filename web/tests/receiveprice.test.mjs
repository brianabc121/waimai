// Run with: node --test tests/receiveprice.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { ownPrice, priceIn } from '../src/receivePrice.ts'

const line = (over = {}) => ({ order_line: 7, sub: false, priced: false, noPrice: false, price: '50', orderPrice: '50', ...over })

test('an order line comes at the order’s price unless it has its own', () => {
  // as ordered
  assert.equal(ownPrice(true, line()), false)
  assert.equal(priceIn(true, line()), '50')
  // review 5b80f72 F05a-10: the box emptied, or made 0: still the order's 50
  assert.equal(priceIn(true, line({ price: '' })), '50')
  assert.equal(priceIn(true, line({ price: '0' })), '50')
  // the delivery note's price
  assert.equal(ownPrice(true, line({ priced: true, price: '55' })), true)
  assert.equal(priceIn(true, line({ priced: true, price: '55' })), '55')
  // something else came, at its own price
  assert.equal(priceIn(true, line({ sub: true, price: '42' })), '42')
  // the order named no price: the one written now, none until then
  assert.equal(priceIn(true, line({ noPrice: true, price: '', orderPrice: '' })), '')
  assert.equal(priceIn(true, line({ noPrice: true, price: '18', orderPrice: '' })), '18')
})

test('a line of no order comes at what is written', () => {
  assert.equal(priceIn(false, line({ order_line: null, price: '12.5', orderPrice: '' })), '12.5')
  assert.equal(priceIn(false, line({ order_line: null, price: '', orderPrice: '' })), '')
  // a receipt not against the order: the box is the price
  assert.equal(priceIn(false, line({ price: '' })), '')
})
