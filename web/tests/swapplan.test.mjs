// The "换骑手" sheet's choices (docs/RIDER_SWAP_DESIGN.md §4.3; review R11 F17-1, F17-2): what it opens with, and
// what stays when the server refuses and the choices are read again.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { firstChoice, keptChoice, waitRiders } from '../src/swapPlan.ts'

const rider = (id, name, where, next = false) => ({ rider_id: id, name, phone: '', where, next, distance_m: 100, meet_minutes: 5, carrying: 0, own: null, own_late: 0, drops: null })
const order = (id, more = {}) => ({ order_id: id, public_no: 'MAK0000' + id, address: 'Ayala Ave', lat: null, lng: null, due: 0, change: 0, promise: '', bags: 1, remake: true, ...more })
const opts = (riders, orders, more = {}) => ({ trouble: { place_note: '7-Eleven 门口', food: 'ok' }, store: null, meet: null, orders, waiting: [{ order_id: 9, public_no: 'MAK00009', address: '' }], riders, now: '', ...more })

test('opens with the next in turn; the orders not collected yet only go to a rider at the store', () => {
  // only a rider on the road is offered: he comes, and the orders not collected yet stay where they are
  const road = opts([rider(2, 'B', 'road')], [order(1)])
  assert.deepEqual(waitRiders(road), [])
  assert.deepEqual(firstChoice(road).plan, { rider: 2, split: false, note: '7-Eleven 门口', tell: true, waitTo: 0 })
  // one on the road first in the list, two at the store, the second of them next in turn
  const mixed = opts([rider(2, 'B', 'road'), rider(3, 'C', 'in'), rider(4, 'D', 'in', true)], [order(1)])
  assert.equal(firstChoice(mixed).plan.rider, 4)
  assert.equal(firstChoice(mixed).plan.waitTo, 4)
  // nobody next in turn: the first listed comes, the first at the store takes the ones not collected
  const none = opts([rider(2, 'B', 'road'), rider(3, 'C', 'in')], [order(1)])
  assert.equal(firstChoice(none).plan.rider, 2)
  assert.equal(firstChoice(none).plan.waitTo, 3)
  // nobody at all: back to the store
  assert.deepEqual(firstChoice(opts([], [order(1)])).rows[1], { mode: 'back', rider: 0, float: true, old: 'bring' })
  // spilled: made again where the store makes it, else back
  const spilled = opts([rider(3, 'C', 'in')], [order(1), order(2, { remake: false })], { trouble: { place_note: '', food: 'damaged' } })
  assert.equal(firstChoice(spilled).rows[1].mode, 'remake')
  assert.equal(firstChoice(spilled).rows[2].mode, 'back')
})

test('read again after a refusal: what staff set stays', () => {
  const before = opts([rider(2, 'A', 'road', true), rider(3, 'C', 'in'), rider(4, 'D', 'in')], [order(1), order(2), order(3)])
  const was = firstChoice(before)
  // staff: a line about the place, order 1 back, order 2 to C with the change left behind, order 3 made again
  // with the old one thrown away; the ones not collected to D; the customers not told
  was.plan.note = '在加油站对面'; was.plan.split = true; was.plan.tell = false; was.plan.waitTo = 4; was.plan.rider = 3
  was.rows[1].mode = 'back'
  was.rows[2] = { mode: 'meet', rider: 3, float: false, old: 'bring' }
  was.rows[3] = { mode: 'remake', rider: 2, float: true, old: 'toss' }
  // read again: A is now too far and no longer offered, order 3 was taken by someone else meanwhile, order 4 is new
  const after = opts([rider(3, 'C', 'in', true), rider(4, 'D', 'in')], [order(1), order(2), order(4)])
  const kept = keptChoice(after, was)
  assert.deepEqual(kept.plan, { rider: 3, split: true, note: '在加油站对面', tell: false, waitTo: 4 })
  assert.deepEqual(kept.rows, {
    1: { mode: 'back', rider: 3, float: true, old: 'bring' }, // A, the rider it had, is gone: the one who comes now
    2: { mode: 'meet', rider: 3, float: false, old: 'bring' },
    4: { mode: 'meet', rider: 3, float: true, old: 'bring' },
  })
})

test('read again: a rider who left gives way, never to someone staff did not pick for the waiting orders', () => {
  const before = opts([rider(3, 'C', 'in', true), rider(4, 'D', 'in')], [order(1), order(2)])
  const was = firstChoice(before)
  was.plan.rider = 4; was.plan.waitTo = 4; was.plan.split = true
  was.rows[1] = { mode: 'meet', rider: 4, float: true, old: 'bring' }
  was.rows[2] = { mode: 'remake', rider: 4, float: true, old: 'bring' }
  // D went off duty; the store no longer makes order 2 again
  const after = opts([rider(3, 'C', 'in', true)], [order(1), order(2, { remake: false })])
  const kept = keptChoice(after, was)
  assert.equal(kept.plan.rider, 3)
  assert.equal(kept.plan.split, false) // one rider left: nothing to split
  assert.equal(kept.plan.waitTo, 0) // not C: staff did not pick C for them
  assert.deepEqual(kept.rows[1], { mode: 'meet', rider: 3, float: true, old: 'bring' })
  assert.equal(kept.rows[2].mode, 'meet')
  // nobody left to come: an order set to meet goes back to the store
  const empty = keptChoice(opts([], [order(1)]), was)
  assert.equal(empty.rows[1].mode, 'back')
  assert.equal(empty.plan.rider, 0)
})

test('one order left of those that went each their way: its own rider comes, not the one picked for all before', () => {
  const riders = [rider(3, 'C', 'in', true), rider(4, 'D', 'road')]
  const was = firstChoice(opts(riders, [order(1), order(2)]))
  was.plan.rider = 3; was.plan.split = true
  was.rows[1] = { mode: 'meet', rider: 3, float: true, old: 'bring' }
  was.rows[2] = { mode: 'meet', rider: 4, float: true, old: 'bring' }
  // order 1 was cancelled meanwhile
  const kept = keptChoice(opts(riders, [order(2)]), was)
  assert.equal(kept.plan.split, false)
  assert.equal(kept.plan.rider, 4)
  // or gone on its way already: it is on the sheet, but nobody is asked for it
  const going = keptChoice(opts(riders, [order(1, { going: true }), order(2)]), was)
  assert.equal(going.plan.rider, 4)
})
