// Run with: node --test tests/brandno.test.mjs
// A member number typed with a brand's code in front (docs/MULTI_BRAND_DESIGN.md §6):
// the store makati with its main brand MAK and the delivery brands HCD and JXC.
import test from 'node:test'
import assert from 'node:assert/strict'
import { brandMemberNo } from '../src/brandNo.ts'

const brands = [{ id: 1, code: 'MAK' }, { id: 17, code: 'HCD' }, { id: 18, code: 'JXC' }, { id: 19, code: '' }]

test('the order number of a staff order gives the brand and the member', () => {
  assert.deepEqual(brandMemberNo('HCD000002', brands), { brand: 17, no: 2 })
  assert.deepEqual(brandMemberNo('hcd000002', brands), { brand: 17, no: 2 })
  assert.deepEqual(brandMemberNo(' JXC 000123 ', brands), { brand: 18, no: 123 })
  assert.deepEqual(brandMemberNo('MAK000001', brands), { brand: 1, no: 1 })
  // the member's second order that day
  assert.deepEqual(brandMemberNo('HCD000002-2', brands), { brand: 17, no: 2 })
  // a short number is the same member
  assert.deepEqual(brandMemberNo('HCD2', brands), { brand: 17, no: 2 })
})

test('anything else is not a brand number', () => {
  for (const q of ['000002', '9175550188', '+639175550188', '王先生', 'HCD', 'HCD0', 'HCD000002-', 'HCDX2', 'ABC000002', 'HCD123456789']) {
    assert.equal(brandMemberNo(q, brands), null, q)
  }
})

test('the longest code that fits wins', () => {
  const two = [{ id: 5, code: 'HC' }, { id: 6, code: 'HCD' }]
  assert.deepEqual(brandMemberNo('HCD000002', two), { brand: 6, no: 2 })
  assert.deepEqual(brandMemberNo('HC000002', two), { brand: 5, no: 2 })
})

test('a code of digits only is left out: a phone could start with it', () => {
  assert.equal(brandMemberNo('9175550188', [{ id: 7, code: '91' }]), null)
  assert.deepEqual(brandMemberNo('A1000002', [{ id: 8, code: 'A1' }]), { brand: 8, no: 2 })
})
