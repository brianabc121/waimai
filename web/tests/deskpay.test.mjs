// Run with: node --test tests/deskpay.test.mjs
// What a table's checkout panel says about a customer's store balance
// (src/deskPay.ts; review 21f1e0c F02-3, F02-5).
import test from 'node:test'
import assert from 'node:assert/strict'
import { balancePays, mayPay } from '../src/deskPay.ts'

test('the button says what the balance pays of what is still to pay', () => {
  // 1,200.00 held, 900.00 to pay (a 1,000.00 bill at 9 折): 900.00
  assert.equal(balancePays(120000, 90000), 90000)
  // 300.00 held, 900.00 to pay: all of it
  assert.equal(balancePays(30000, 90000), 30000)
  assert.equal(balancePays(30000, 0), 0)
  assert.equal(balancePays(0, 90000), 0)
})

test('only the balance that has paid of a bill pays more of it', () => {
  const a = { customer_id: 7, phone: '+63•••1234', paid: 3000 }
  // nobody's has paid: anyone's may
  assert.equal(mayPay(null, 7), true)
  assert.equal(mayPay(undefined, undefined), true)
  // A's has: A's, a guest or a number looked up; not B's, not a number that is nobody yet
  assert.equal(mayPay(a, 7), true)
  assert.equal(mayPay(a, 8), false)
  assert.equal(mayPay(a, undefined), false)
  assert.equal(mayPay(a, 0), false)
})
