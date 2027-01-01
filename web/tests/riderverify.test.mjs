// An order given to a rider is theirs at once and waits for the ticket's last 3 digits (docs/RIDER_VERIFY_DESIGN.md
// §6): which column of the dispatch desk it is in, what it says, and the rider bar's tag and counts.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { chipOf, counts } from '../src/riderBar.ts'

// the words need the browser's i18n.ts: a text here is its key and its values
const read = f => readFileSync(new URL('../src/' + f, import.meta.url), 'utf8').replaceAll('\r\n', '\n')
const { stripTypeScriptTypes } = await import('node:module')
const words = read('riderVerify.ts'), desk = read('dispatch.ts')
const column = desk.slice(desk.indexOf('export function columnOf'))
const pure = stripTypeScriptTypes('type Order = any; type Column = any\nconst t = (k, v) => k + JSON.stringify(v)\n' +
  words.slice(words.indexOf('export type Waits')) + column.slice(0, column.indexOf('\n}\n') + 3))
const { columnOf, toVerify, waitText, withRider } = await import('data:text/javascript,' + encodeURIComponent(pure))

const now = Date.parse('2027-01-01T10:00:00Z')
const at = (m) => new Date(now + m * 60000).toISOString()
const order = (more = {}) => ({ id: 1, kind: 'goods', service_type: 'delivery', acceptance_status: 'accepted', packing_status: 'packed',
  fulfillment_status: 'awaiting_handoff', delivery: null, ...more })
const given = (more = {}) => order({ delivery: { rider_id: 7, status: 'assigned', assigned_at: at(-3) }, ...more })

test('given to a rider it is in the riders\' column at once, without one in the middle', () => {
  assert.equal(columnOf(order()), 'mid')
  assert.equal(columnOf(given()), 'right')
  assert.equal(columnOf(given({ fulfillment_status: 'out_for_delivery', delivery: { rider_id: 7, status: 'picked_up', assigned_at: at(-3) } })), 'right')
  // assigned, then back in the kitchen for an add-on: still being made
  assert.equal(columnOf(given({ fulfillment_status: 'none', packing_status: 'preparing' })), 'left')
  // brought back: the middle again
  assert.equal(columnOf(given({ fulfillment_status: 'delivery_failed', delivery: { rider_id: 7, status: 'failed', assigned_at: at(-30) } })), 'mid')
})

test('what it waits for, and since when', () => {
  assert.ok(withRider(given())); assert.ok(!withRider(order()))
  assert.ok(toVerify(given()))
  assert.equal(waitText(given(), now), 'vf.wait_n{"n":3}')
  // a parcel has no ticket to check, nor has any order of a store that does not check
  assert.ok(!toVerify(given({ kind: 'parcel' }))); assert.ok(!toVerify(given(), false))
  assert.equal(waitText(given({ kind: 'parcel' }), now), 'vf.collect_n{"n":3}')
  assert.equal(waitText(given(), now, false), 'vf.collect_n{"n":3}')
})

test('the rider bar: its tag, and every order waiting counted, those of a rider on the road too', () => {
  const bar = (id, status, more = {}) => ({ id, public_no: 'A' + id, brand_color: '', zone_name: '', address_line: '', customer_name: '', status,
    repacking: false, verify: status === 'assigned', assigned_at: at(-3), seen_at: null, picked_up_at: null, arrived_at: null, promise: null, ...more })
  assert.equal(chipOf(bar(1, 'assigned'), now).tag, 'verify')
  assert.equal(chipOf(bar(1, 'assigned', { verify: false }), now).tag, 'packed')
  assert.equal(chipOf(bar(1, 'assigned', { verify: false, repacking: true }), now).tag, 'repack')
  const juan = { id: 1, on_duty: true, lane: 'wait', orders: [bar(1, 'assigned'), bar(2, 'assigned')] }
  const maria = { id: 2, on_duty: true, lane: 'out', orders: [bar(3, 'picked_up'), bar(4, 'assigned')] }
  const c = counts([juan, maria], [], now)
  assert.equal(c.wait, 1); assert.equal(c.waitOrders, 3); assert.equal(c.outOrders, 1)
})
