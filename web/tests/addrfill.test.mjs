// Run with: node --test tests/addrfill.test.mjs
// What picking a saved address writes into the customer's form, and takes
// back (addrFill.ts, review d70f746 F14-5).
import test from 'node:test'
import assert from 'node:assert/strict'
import { addrFill } from '../src/addrFill.ts'

const form = { customer_name: '王小姐', phone: '09170000001', address_unit: '12B', address_note: '走后门' }
const B = { customer_name: 'Ben', phone: '09170000002', address_unit: '3F', address_note: '' }
const C = { customer_name: '', phone: '', address_unit: '8A', address_note: '按两下' }

test('picking an address writes it, picking the order’s own takes it back', () => {
  const fill = addrFill()
  const b = fill(form, B)
  assert.deepEqual(b, { customer_name: 'Ben', phone: '09170000002', address_unit: '3F', address_note: '' })
  assert.deepEqual(fill(b, null), form)
})

test('an address without a name gives back those of the order, with its own unit', () => {
  const fill = addrFill()
  assert.deepEqual(fill(fill(form, B), C), { customer_name: '王小姐', phone: '09170000001', address_unit: '8A', address_note: '按两下' })
})

test('a phone typed by hand after picking stays with the next address', () => {
  const fill = addrFill()
  const typed = { ...fill(form, B), phone: '09179999999' }
  const c = fill(typed, C)
  assert.equal(c.phone, '09179999999')
  assert.equal(c.customer_name, '王小姐') // still what B wrote: gone back
  assert.equal(fill(c, null).phone, '09179999999')
})

test('the form handed in is not written on', () => {
  const was = { ...form }
  addrFill()(was, B)
  assert.deepEqual(was, form)
})
