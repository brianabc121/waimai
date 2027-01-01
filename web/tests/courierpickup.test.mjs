// The outside courier coming for the bag, as the desk reads it (courierPickup.ts, deliveryFail.ts;
// docs/COURIER_PICKUP_DESIGN.md §4, §6): when it is late, and which failed deliveries still wait for somebody.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

// the words need the browser's i18n.ts: only the parts that count are read here
const { stripTypeScriptTypes } = await import('node:module')
const part = (file, from, to) => {
  const src = readFileSync(new URL('../src/' + file, import.meta.url), 'utf8')
  const a = src.indexOf(from), b = to ? src.indexOf(to, a) : src.length
  assert.ok(a >= 0 && b > a, file + ': ' + from)
  return src.slice(a, b)
}
const types = 'type Order = any; type CourierJob = any; type Fail = any\n'
const load = code => import('data:text/javascript,' + encodeURIComponent(stripTypeScriptTypes(types + code)))
const { courierLate } = await load(part('courierPickup.ts', 'export const COURIER_LATE_MIN', '// "跑腿费'))
const { overdue } = await load('const at = (s: any) => s ? new Date(s).getTime() : NaN\nconst failNow = (o: any) => o.fail\n' + part('deliveryFail.ts', 'export const overdue'))

const now = Date.parse('2027-01-01T04:00:00Z')
const ago = min => new Date(now - min * 60000).toISOString()
const bag = (packed, called, more = {}) => [{ fulfillment_status: 'awaiting_handoff', packed_at: ago(packed), ...more }, { status: 'booked', created_at: ago(called) }, now]

test('late: 15 minutes since it is packed and called, whichever came last', () => {
  assert.equal(courierLate(...bag(15, 40)), true)
  assert.equal(courierLate(...bag(14, 40)), false)
  // packed an hour ago, the courier called just now: not late yet (review 1184f67 F17-6)
  assert.equal(courierLate(...bag(60, 0)), false)
  assert.equal(courierLate(...bag(60, 15)), true)
  // back from a failed delivery, packed long ago
  assert.equal(courierLate(...bag(90, 3, { fulfillment_status: 'delivery_failed' })), false)
  // cooking, or gone with it
  assert.equal(courierLate(...bag(60, 60, { fulfillment_status: 'none' })), false)
  assert.equal(courierLate({ fulfillment_status: 'awaiting_handoff', packed_at: ago(60) }, { status: 'active', created_at: ago(60) }, now), false)
  assert.equal(courierLate({ fulfillment_status: 'awaiting_handoff', packed_at: ago(60) }, null, now), false)
})

test('a failed delivery a courier is coming for is being seen to', () => {
  const o = (id, more) => ({ id, fulfillment_status: 'delivery_failed', display_status: 'delivery_failed', fail: { remind_at: ago(1) }, ...more })
  const list = [o(1), o(2, { courier: { status: 'booked' } }), o(3, { fail: { remind_at: ago(-5) } }), o(4, { courier: null }), o(5, { display_status: 'cancelled' })]
  assert.deepEqual(overdue(list, now).map(x => x.id), [1, 4])
})
