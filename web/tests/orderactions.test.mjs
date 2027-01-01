// Which of an order's four actions there are now, and why not (orderActions.ts, docs/ORDER_ACTIONS_DESIGN.md).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

// the words need the browser's i18n.ts: only the pure part is read here
const src = readFileSync(new URL('../src/orderActions.ts', import.meta.url), 'utf8')
const { stripTypeScriptTypes } = await import('node:module')
const pure = stripTypeScriptTypes('type Order = any\n' + src.slice(src.indexOf('type Facts')))
const { finishStep, deleteStep, canSwapRider, canSetBags, canUnpack, canCook, tableSteps, canCancelTable, callOffNeeds } = await import('data:text/javascript,' + encodeURIComponent(pure))

const o = (fulfillment_status, more = {}) => ({ acceptance_status: 'accepted', service_type: 'delivery', kind: 'goods', fulfillment_status, ...more })
const rider = { delivery: { rider_id: 7 } }

test('finishing: by where the order is', () => {
  assert.equal(finishStep(o('out_for_delivery', rider)), 'road')
  assert.equal(finishStep(o('arrived', rider)), 'road')
  assert.equal(finishStep(o('awaiting_handoff', rider)), 'leave')
  assert.equal(finishStep(o('awaiting_handoff')), 'no_rider')
  assert.equal(finishStep(o('awaiting_pickup', { service_type: 'pickup' })), 'counter')
  assert.equal(finishStep(o('none')), 'not_packed')
  assert.equal(finishStep(o('delivery_failed', rider)), 'failed')
  for (const s of ['delivered', 'picked_up']) assert.equal(finishStep(o(s)), '')
  assert.equal(finishStep(o('none', { acceptance_status: 'cancelled' })), '')
  assert.equal(finishStep(o('none', { service_type: 'dine_in' })), '')
})

// docs/COURIER_PICKUP_DESIGN.md §5.2: packed (or back from a failed delivery) with a courier written down for it, it
// goes to the courier; "assign a rider first" is what the server refuses (review 1184f67 F14-1)
test('finishing: an outside courier is coming for it', () => {
  const coming = { courier: { status: 'booked' } }
  assert.equal(finishStep(o('awaiting_handoff', coming)), 'courier')
  assert.equal(finishStep(o('delivery_failed', { ...coming, ...rider })), 'courier')
  assert.equal(finishStep(o('none', coming)), 'not_packed')
  assert.equal(finishStep(o('out_for_delivery', { courier: { status: 'active' } })), 'road')
  assert.equal(finishStep(o('awaiting_handoff', { courier: null })), 'no_rider')
})

test('deleting: only what came to nothing; the rest says why', () => {
  assert.equal(deleteStep(o('none', { acceptance_status: 'cancelled' })), 'closed')
  assert.equal(deleteStep(o('none', { acceptance_status: 'rejected' })), 'closed')
  for (const s of ['none', 'awaiting_handoff', 'awaiting_pickup']) assert.equal(deleteStep(o(s)), 'cancel')
  assert.equal(deleteStep(o('out_for_delivery')), 'left')
  assert.equal(deleteStep(o('delivery_failed')), 'failed')
  assert.equal(deleteStep(o('delivered')), 'done')
  assert.equal(deleteStep(o('none', { acceptance_status: 'pending' })), '')
  assert.equal(deleteStep(o('none', { kind: 'parcel' })), '')
})

// a dine-in bill (docs/ORDER_ACTIONS_DESIGN.md §12)
const made = { needs_prep: true, prep_status: 'ready', served_at: null }, waiting = { needs_prep: true, prep_status: 'pending', served_at: null }
const water = { needs_prep: false, prep_status: 'ready', served_at: null }
const table = (more = {}) => o('none', { service_type: 'dine_in', table_id: 8, items: [waiting], ...more })

test('a table: what is done at it, while it is open', () => {
  assert.deepEqual(tableSteps(table()), ['add', 'pay', 'move', 'guests'])
  // nothing was ever ordered: it is released; once ordered, even all taken off, it is called off
  assert.deepEqual(tableSteps(table({ items: [] })), ['add', 'pay', 'move', 'guests', 'release'])
  assert.deepEqual(tableSteps(table({ items: [{ ...made, prep_status: 'cancelled' }] })), ['add', 'pay', 'move', 'guests'])
  assert.deepEqual(tableSteps(table({ fulfillment_status: 'dined' })), [])
  assert.deepEqual(tableSteps(table({ acceptance_status: 'cancelled' })), [])
  assert.deepEqual(tableSteps(table({ table_id: undefined })), [])
  assert.deepEqual(tableSteps(o('none')), [])
  assert.ok(canCancelTable(table()))
  assert.ok(!canCancelTable(table({ items: [] })))
  assert.ok(!canCancelTable(table({ fulfillment_status: 'dined' })))
  assert.ok(!canCancelTable(table({ acceptance_status: 'cancelled' })))
  assert.ok(!canCancelTable(o('none', { items: [waiting] })))
})

test('a dine-in bill is deleted as any order', () => {
  assert.equal(deleteStep(table()), 'cancel')
  assert.equal(deleteStep(table({ acceptance_status: 'cancelled' })), 'closed')
  assert.equal(deleteStep(table({ fulfillment_status: 'dined' })), 'done')
})

test('what calling an order off needs: dishes already made need the permission to void them', () => {
  const has = (...p) => x => p.includes(x)
  assert.equal(callOffNeeds(table(), has('order.cancel')), '')
  assert.equal(callOffNeeds(table(), has()), 'order.cancel')
  // a bottle from the fridge is not lost until it is on the table
  assert.equal(callOffNeeds(table({ items: [water] }), has('order.cancel')), '')
  assert.equal(callOffNeeds(table({ items: [{ ...water, served_at: '2026-12-29T00:00:00Z' }] }), has('order.cancel')), 'order.void')
  for (const s of ['preparing', 'ready']) assert.equal(callOffNeeds(table({ items: [waiting, { ...made, prep_status: s }] }), has('order.cancel')), 'order.void')
  assert.equal(callOffNeeds(table({ items: [{ ...made, prep_status: 'cancelled' }] }), has('order.cancel')), '')
  assert.equal(callOffNeeds(table({ items: [made] }), has('order.cancel', 'order.void')), '')
  assert.equal(callOffNeeds(table({ items: [made] }), has('order.void')), 'order.cancel')
  assert.equal(callOffNeeds(table({ items: [made] }), has()), 'order.void')
  // a delivery as before: the cancel alone
  assert.equal(callOffNeeds(o('none', { items: [made] }), has('order.cancel')), '')
  assert.equal(callOffNeeds(o('none', { items: [made] }), has()), 'order.cancel')
  // called off already: nothing is voided any more
  assert.equal(callOffNeeds(table({ acceptance_status: 'cancelled', items: [made] }), has('order.cancel')), '')
})

test('the rider is handed over only on the road, and only one of ours', () => {
  assert.ok(canSwapRider(o('out_for_delivery', rider)))
  assert.ok(!canSwapRider(o('out_for_delivery'))) // with an outside courier
  assert.ok(!canSwapRider(o('awaiting_handoff', rider)))
})

test('the bags are changed once packed, before the order leaves', () => {
  const packed = { packing_status: 'packed' }
  for (const s of ['awaiting_handoff', 'awaiting_pickup']) assert.ok(canSetBags(o(s, packed)))
  for (const s of ['out_for_delivery', 'delivered', 'picked_up', 'none']) assert.ok(!canSetBags(o(s, packed)))
  assert.ok(!canSetBags(o('awaiting_handoff', { packing_status: 'ready_to_pack' })))
  assert.ok(!canSetBags(o('awaiting_handoff', { ...packed, acceptance_status: 'cancelled' })))
})

test('back to packing: as the bags, but not an order its platform was told is ready', () => {
  const packed = { packing_status: 'packed' }
  assert.ok(canUnpack(o('awaiting_handoff', packed)))
  assert.ok(canUnpack(o('awaiting_pickup', { ...packed, platform: {} })))
  assert.ok(!canUnpack(o('awaiting_pickup', { ...packed, platform: { push: {} } })))
  assert.ok(!canUnpack(o('out_for_delivery', packed)))
})

test('back to the kitchen: packed or not, something made there ready, still at the store', () => {
  const ready = { items: [{ needs_prep: true, prep_status: 'ready' }] }
  assert.ok(canCook(o('awaiting_handoff', { packing_status: 'packed', ...ready })))
  assert.ok(canCook(o('none', { packing_status: 'ready_to_pack', ...ready })))
  assert.ok(!canCook(o('none', { packing_status: 'waiting_items', items: [{ needs_prep: true, prep_status: 'pending' }] })))
  assert.ok(!canCook(o('awaiting_handoff', { packing_status: 'packed', items: [{ needs_prep: false, prep_status: 'ready' }] })))
  assert.ok(!canCook(o('awaiting_handoff', { packing_status: 'packed', platform: { push: {} }, ...ready })))
  assert.ok(!canCook(o('out_for_delivery', { packing_status: 'packed', ...ready })))
})
