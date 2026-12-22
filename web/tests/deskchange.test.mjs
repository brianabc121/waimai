// Run with: node --test tests/deskchange.test.mjs
// Which change the dispatch desk hands a rider and sends with an order (src/deskChange.ts; review 21f1e0c F14-4).
import test from 'node:test'
import assert from 'node:assert/strict'
import { changeToHand, changeToSend, doorOf } from '../src/deskChange.ts'

// M: 380.00 at the door, ₱500 said: 120.00 of change, 500.00 back
const worked = { change: 12000, given: false, back: 50000 }
// given to Rommel (rider 7)
const given = { change: 12000, given: true, back: 50000 }
// paid from the balance since: nothing at the door, the 120.00 still with Rommel
const paidSince = { change: 12000, given: true, back: 12000 }

test('what is to take at the door is what comes back less the change', () => {
  assert.equal(doorOf(worked), 38000)
  assert.equal(doorOf(paidSince), 0)
})

test('the rider is handed the change shown, once', () => {
  assert.equal(changeToHand(worked, 12000, 0, 7), 12000)
  // typed over what was worked out
  assert.equal(changeToHand(worked, 20000, 0, 7), 20000)
  // theirs already
  assert.equal(changeToHand(given, 12000, 7, 7), 0)
  // from Rommel to Juan: Juan is handed it
  assert.equal(changeToHand(given, 12000, 7, 8), 12000)
  // no change on the board (paid online, a platform's)
  assert.equal(changeToHand(undefined, 0, 0, 7), 0)
})

test('an order paid since its change was given goes to another rider with none', () => {
  assert.equal(changeToHand(paidSince, 12000, 7, 8), 0)
  assert.deepEqual(changeToSend(paidSince, 12000), { change: 0, due: 0 })
})

test('the server is sent the change with what the desk showed was to take', () => {
  assert.deepEqual(changeToSend(worked, 12000), { change: 12000, due: 38000 })
  assert.deepEqual(changeToSend(worked, 20000), { change: 20000, due: 38000 })
  assert.deepEqual(changeToSend(given, 12000), { change: 12000, due: 38000 })
  assert.equal(changeToSend(undefined, 0), null)
})

// docs/CHANGE_TO_BALANCE_DESIGN.md §4.7 (LQ15, LQ16), worked by hand: ₱430.00 to take, the customer says ₱1,000.00.
// All of the change kept at the store: no change to carry, ₱570.00 into the balance, ₱1,000.00 comes back.
// Notes back and the coins kept: ₱550.00 of change to carry, ₱20.00 into the balance, ₱1,000.00 comes back.
test('change the customer keeps at the store comes back and is not to take at the door', () => {
  const keepsAll = { change: 0, given: false, back: 100000, store: 57000 }
  const keepsCoins = { change: 55000, given: false, back: 100000, store: 2000 }
  assert.equal(doorOf(keepsAll), 43000)
  assert.equal(doorOf(keepsCoins), 43000)
  assert.equal(changeToHand(keepsAll, 0, 0, 7), 0)
  assert.equal(changeToHand(keepsCoins, 55000, 0, 7), 55000)
  assert.deepEqual(changeToSend(keepsAll, 0), { change: 0, due: 43000 })
  assert.deepEqual(changeToSend(keepsCoins, 55000), { change: 55000, due: 43000 })
})
