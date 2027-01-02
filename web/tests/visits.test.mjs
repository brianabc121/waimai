// Run with: node --test tests/visits.test.mjs
// A list as it was left on the way back, and a new one when come to again; what
// the pages opened from it read meanwhile (docs/POST_PAGE_DESIGN.md §9, §10)
import test from 'node:test'
import assert from 'node:assert/strict'
import { freshen, reading, reads, visitOf } from '../src/visits.ts'

test('gone back to, the list is the one left', () => {
  const a = visitOf(3, '/homes', false)
  assert.equal(visitOf(3, '/homes', false), a)
})

test('another tab changes the address in place: the same list, and the way back finds it there', () => {
  const a = visitOf(10, '/homes', false)
  assert.equal(visitOf(10, '/homes/sale', true), a)
  assert.equal(visitOf(10, '/homes/sale', false), a, 'back from a home')
})

test('come to again by a link it is a new one', () => {
  const a = visitOf(20, '/homes', false), b = visitOf(22, '/homes', false)
  assert.notEqual(a, b)
  assert.equal(visitOf(20, '/homes', false), a, 'the first one is still there to go back to')
  assert.notEqual(visitOf(20, '/homes?alert=4', false), a, 'another address at the same place in the history')
})

test('from one address of it to another by a link: a new one each', () => {
  const a = visitOf(30, '/homes', false)
  assert.notEqual(visitOf(31, '/homes/sale/ph/makati', false), a)
})

test('what was further on is forgotten once another page is opened there', () => {
  const far = visitOf(42, '/homes', false)
  visitOf(41, '/homes/biz', false)
  assert.notEqual(visitOf(42, '/homes', false), far)
})

test('from one category to the next the list goes on as the same one, also on the way back', () => {
  const a = visitOf(50, '/directory/ph/makati/movers', false)
  assert.equal(visitOf(51, '/directory/ph/makati/cleaning', false, a), a)
  assert.equal(visitOf(51, '/directory/ph/makati/cleaning', false), a, 'back from an entry')
  assert.equal(visitOf(50, '/directory/ph/makati/movers', false, a), a)
})

const KEYS = ['going', 'mine']
const off = m => m.phase === 'cancelled'

test('what a page read since the list was left shows in its card, and nothing else of it', () => {
  const r = reads(), t = performance.now()
  r.put('abcd2345', { code: 'ABCD2345', going: 4, mine: 'going', title: 'new', phase: 'signing' })
  const list = freshen([{ code: 'ABCD2345', going: 3, title: 'old' }, { code: 'ZZZZ2345', going: 1 }], r, t, KEYS, off)
  assert.deepEqual(list, [{ code: 'ABCD2345', going: 4, mine: 'going', title: 'old' }, { code: 'ZZZZ2345', going: 1 }])
})

test('what was read before the list was left is older than it', () => {
  const r = reads()
  r.put('ABCD2345', { code: 'ABCD2345', going: 4, phase: 'signing' })
  assert.equal(freshen([{ code: 'ABCD2345', going: 5 }], r, performance.now() + 1, KEYS, off)[0].going, 5)
})

test('one gone, or not to be listed any more, leaves the list', async () => {
  const r = reads(), t = performance.now()
  await assert.rejects(reading(r, 'AAAA2345', Promise.reject(Object.assign(new Error('no such page'), { status: 404 }))))
  await assert.rejects(reading(r, 'CCCC2345', Promise.reject(Object.assign(new Error('the line is down'), { status: 0 }))))
  await reading(r, 'BBBB2345', Promise.resolve({ code: 'BBBB2345', phase: 'cancelled' }))
  const list = [{ code: 'AAAA2345' }, { code: 'BBBB2345' }, { code: 'CCCC2345' }]
  assert.deepEqual(freshen(list, r, t, KEYS, off), [{ code: 'CCCC2345' }])
})

test('something listed since the list was left asks for it to be read again', () => {
  const r = reads(), before = performance.now()
  assert.equal(r.madeSince(before), false)
  r.made()
  assert.equal(r.madeSince(before), true)
  assert.equal(r.madeSince(performance.now() + 1), false)
})
