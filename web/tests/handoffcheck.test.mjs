// 出发前核对订单号 (docs/HANDOFF_CHECK_DESIGN.md): the phone's check without
// signal works the same hash out as the server (internal/app
// TestHandoffCheckHash has the same three).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { fnv1a, maskedNo, printOk, ticketCheckNo, typedDigits, waitLeft } from '../src/handoffCheck.ts'

test('the same hash as the server', () => {
  assert.equal(fnv1a('a1b2c3d4919'), 'c5bca79a')
  assert.equal(fnv1a('0f3e9a77000'), 'b5babfa5')
  assert.equal(fnv1a('5c2d1b90583'), 'be5ee865')
})

test('a print takes its own 3 digits only', () => {
  const print = 'a1b2c3d4.c5bca79a'
  assert.ok(printOk(print, '919'))
  let n = 0
  for (let i = 0; i < 1000; i++) if (printOk(print, String(i).padStart(3, '0'))) n++
  assert.equal(n, 1)
  assert.ok(!printOk('', '919'))
  assert.ok(!printOk(undefined, '919'))
  assert.ok(!printOk(print, '91'))
})

test('digits of any script, nothing else, at most 3', () => {
  assert.equal(typedDigits('919'), '919')
  assert.equal(typedDigits('９１９'), '919')
  assert.equal(typedDigits('٩١٩'), '919')
  assert.equal(typedDigits('9a1-9'), '919')
  assert.equal(typedDigits('91934'), '919')
  assert.equal(typedDigits(''), '')
})

test('the ticket of a delivery the store takes prints the last 3 big', () => {
  const no = '20261218123104583919'
  assert.deepEqual(ticketCheckNo({ order_no: no, kind: 'goods', service_type: 'delivery' }), { head: '20261218 123104 583', tail: '919' })
  assert.deepEqual(ticketCheckNo({ order_no: no, service_type: 'delivery', order_type: 'platform', platform: { pickup: 'self' } }),
    { head: '20261218 123104 583', tail: '919' })
  assert.equal(ticketCheckNo({ order_no: no, kind: 'goods', service_type: 'pickup' }), null)
  assert.equal(ticketCheckNo({ order_no: no, kind: 'goods', service_type: 'dine_in' }), null)
  assert.equal(ticketCheckNo({ order_no: no, kind: 'parcel', service_type: 'delivery' }), null)
  assert.equal(ticketCheckNo({ order_no: no, service_type: 'delivery', order_type: 'platform', platform: { pickup: 'rider' } }), null)
  assert.equal(ticketCheckNo({ order_no: '', service_type: 'delivery' }), null)
})

test('the rider sees the number without its last 3', () => {
  assert.equal(maskedNo('20261218123104583'), '20261218 123104 583···')
  assert.equal(maskedNo(''), '')
})

test('the wait left', () => {
  const now = Date.parse('2026-12-18T12:00:00Z')
  assert.equal(waitLeft('2026-12-18T12:00:48Z', now), '0:48')
  assert.equal(waitLeft('2026-12-18T12:01:00Z', now), '1:00')
  assert.equal(waitLeft('2026-12-18T11:59:00Z', now), '0:00')
  assert.equal(waitLeft(undefined, now), '')
})
