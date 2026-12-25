// Run with: node --test tests/feebar.test.mjs
// The bar at the top of a merchant's pages for its platform fees
// (docs/PLATFORM_FEE_DESIGN.md §4.8, §4.9): which one of them shows.
import test from 'node:test'
import assert from 'node:assert/strict'
import { bookShown, feeBarOf, hideKey } from '../src/feeBar.ts'

const lock = { merchant_id: 7, currency: 'PHP', due: 6500, limit: 5000, why: 'limit', since: '2026-12-23T03:00:00Z' }
const book = (o = {}) => ({ currency: 'PHP', due: 3900, limit: 5000, level: 0, locked: false, ...o })
const state = (o = {}, ...books) => ({ merchant_id: 7, locked: false, stopped: false, books, ...o })

test('nothing owed near a limit: no bar', () => {
  assert.equal(feeBarOf(null, null), null)
  assert.equal(feeBarOf(null, state()), null)
  assert.equal(feeBarOf(undefined, state({}, book())), null)
})

test('stopped: red, from the sign-in for those who do not see the bills', () => {
  assert.deepEqual(feeBarOf(lock, null), { kind: 'locked', tone: 'red', currency: 'PHP', due: 6500, limit: 5000, why: 'limit' })
})

test('stopped: the state read is the newer (an order in hand was finished since)', () => {
  const s = state({ locked: true, stopped: true }, book({ due: 8450, level: 2, locked: true, lock_why: 'limit' }))
  assert.deepEqual(feeBarOf(lock, s), { kind: 'locked', tone: 'red', currency: 'PHP', due: 8450, limit: 5000, why: 'limit' })
  // the sign-in still says stopped, the state says paid off: no bar
  assert.equal(feeBarOf(lock, state()), null)
})

test('let through by the platform: orange, with until when', () => {
  const s = state({ stopped: true, pass_until: '2026-12-25T04:00:00Z' }, book({ due: 6500, level: 2, locked: true, lock_why: 'limit' }))
  assert.deepEqual(feeBarOf(null, s), { kind: 'pass', tone: 'orange', currency: 'PHP', due: 6500, limit: 5000, until: '2026-12-25T04:00:00Z' })
})

test('the reminders: 70% yellow, 90% orange', () => {
  assert.deepEqual(feeBarOf(null, state({}, book({ level: 1 }))), { kind: 'warn1', tone: 'yellow', currency: 'PHP', due: 3900, limit: 5000 })
  assert.deepEqual(feeBarOf(null, state({}, book({ due: 4550, level: 2 }))), { kind: 'warn2', tone: 'orange', currency: 'PHP', due: 4550, limit: 5000 })
})

test('a limit that went down: orange, with the day it stops', () => {
  const b = feeBarOf(null, state({}, book({ due: 3900, limit: 3000, level: 2, grace_until: '2026-12-26T03:00:00Z' })))
  assert.deepEqual(b, { kind: 'grace', tone: 'orange', currency: 'PHP', due: 3900, limit: 3000, until: '2026-12-26T03:00:00Z' })
})

test('the oldest fee standing long: yellow from 15 days left, orange from 5', () => {
  assert.deepEqual(feeBarOf(null, state({}, book({ late_left: 15 }))), { kind: 'late', tone: 'yellow', currency: 'PHP', due: 3900, limit: 5000, left: 15 })
  assert.deepEqual(feeBarOf(null, state({}, book({ late_left: 5 }))), { kind: 'late', tone: 'orange', currency: 'PHP', due: 3900, limit: 5000, left: 5 })
  assert.equal(feeBarOf(null, state({}, book({ late_left: 0 }))).tone, 'orange')
})

test('two books: the more pressing one shows', () => {
  const s = state({}, book({ level: 1 }), book({ currency: 'MYR', due: 14000, limit: 15000, level: 2 }))
  assert.equal(feeBarOf(null, s).currency, 'MYR')
  // 5 days left of one outranks 90% of another; 90% outranks 15 days left
  assert.equal(feeBarOf(null, state({}, book({ level: 2 }), book({ currency: 'MYR', late_left: 3 }))).kind, 'late')
  assert.equal(feeBarOf(null, state({}, book({ late_left: 12 }), book({ currency: 'MYR', level: 2 }))).kind, 'warn2')
  // a merchant with one book stopped and let through: that, not the other's reminder
  const p = state({ stopped: true, pass_until: '2026-12-25T04:00:00Z' }, book({ level: 1 }), book({ currency: 'MYR', due: 16000, limit: 15000, level: 2, locked: true }))
  assert.equal(feeBarOf(null, p).kind, 'pass')
})

test('a yellow bar put away comes back the next day, or when it turns', () => {
  const y = feeBarOf(null, state({}, book({ level: 1 })))
  const o = feeBarOf(null, state({}, book({ level: 2 })))
  assert.equal(hideKey(7, y, '2026-12-23'), 'fee_bar:7:warn1:PHP:2026-12-23')
  assert.notEqual(hideKey(7, y, '2026-12-23'), hideKey(7, y, '2026-12-24'))
  assert.notEqual(hideKey(7, y, '2026-12-23'), hideKey(7, o, '2026-12-23'))
})

// the rate as the fee pages, the link page and the last step of opening a
// store write it (the files write it the same way: feeRate in Go)
test('a rate in basis points reads as a percentage', async () => {
  const { rateText } = await import('../src/feeRate.ts')
  assert.equal(rateText(500), '5%')
  assert.equal(rateText(50), '0.5%')
  assert.equal(rateText(300), '3%')
  assert.equal(rateText(125), '1.25%')
  assert.equal(rateText(0), '0%')
})

test('the fee page opens at the book that stopped the merchant, and pays that one', () => {
  const php = { currency: 'PHP', locked: false }, sgd = { currency: 'SGD', locked: false }
  assert.equal(bookShown([php, sgd], 'PHP'), php)
  assert.equal(bookShown([php, sgd], 'SGD'), sgd)
  // the other country's is the one that stopped it (review d70f746 F18-7)
  const stopped = { ...sgd, locked: true }
  assert.equal(bookShown([php, stopped], 'PHP'), stopped)
  // what the person picked wins; a currency with no book does not
  assert.equal(bookShown([php, stopped], 'PHP', 'PHP'), php)
  assert.equal(bookShown([php, stopped], 'PHP', 'THB'), stopped)
  assert.equal(bookShown([], 'PHP'), null)
})
