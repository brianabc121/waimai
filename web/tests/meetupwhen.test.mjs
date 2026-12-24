// Run with: node --test tests/meetupwhen.test.mjs
// A meetup's times are read on its place's clock, wherever the one looking
// is, and its card says how far it got (docs/MEETUP_DESIGN.md HZ5, HZ28).
import test from 'node:test'
import assert from 'node:assert/strict'
import { byDay, clockOf, daysBetween, localDay, minutesBetween, progressOf } from '../src/meetupWhen.ts'

test('a time is its place\'s: Manila\'s evening is the next day in Tokyo, not in London', () => {
  const at = '2026-12-26T15:30:00Z' // 23:30 in Manila, 00:30 the next day in Tokyo
  assert.equal(localDay(at, 'Asia/Manila'), '2026-12-26')
  assert.equal(localDay(at, 'Asia/Tokyo'), '2026-12-27')
  assert.equal(localDay(at, 'Europe/London'), '2026-12-26')
  assert.equal(clockOf(at, 'Asia/Manila', 'en'), '23:30')
  assert.equal(clockOf(at, 'Asia/Tokyo', 'en'), '00:30')
  // a clock the browser does not know: the day in UTC, not an error
  assert.equal(localDay(at, 'Mars/Olympus'), '2026-12-26')
})

test('days between and how long', () => {
  assert.equal(daysBetween('2026-12-24', '2026-12-26'), 2)
  assert.equal(daysBetween('2026-12-31', '2027-01-01'), 1)
  assert.equal(daysBetween('2026-12-26', '2026-12-26'), 0)
  assert.equal(minutesBetween('2026-12-26T07:00:00Z', '2026-12-26T09:00:00Z'), 120)
})

test('how far it got: full, on, how many it still needs, the last places', () => {
  const c = { going: 4, max_people: 10, min_people: 6, waiting: 0, on: false, phase: 'signing' }
  assert.deepEqual(progressOf(c), { k: 'need', n: 2 })
  assert.deepEqual(progressOf({ ...c, going: 6 }), { k: 'none', n: 0 })
  assert.deepEqual(progressOf({ ...c, going: 8 }), { k: 'left', n: 2 })
  assert.deepEqual(progressOf({ ...c, going: 8, on: true }), { k: 'on', n: 0 })
  assert.deepEqual(progressOf({ ...c, going: 10, waiting: 3, phase: 'full' }), { k: 'full', n: 3 })
  // no minimum: only the last three places are said
  assert.deepEqual(progressOf({ going: 2, max_people: 20, waiting: 0, on: false, phase: 'signing' }), { k: 'none', n: 0 })
  assert.deepEqual(progressOf({ going: 17, max_people: 20, waiting: 0, on: false, phase: 'signing' }), { k: 'left', n: 3 })
})

test('the channel groups by day on each meetup\'s clock, counted from today there', () => {
  const now = new Date('2026-12-24T02:00:00Z') // 10:00 on the 24th in Manila
  const list = [
    { id: 1, starts_at: '2026-12-24T10:00:00Z', tz: 'Asia/Manila' }, // 18:00 today
    { id: 2, starts_at: '2026-12-24T15:30:00Z', tz: 'Asia/Manila' }, // 23:30 today
    { id: 3, starts_at: '2026-12-24T16:30:00Z', tz: 'Asia/Manila' }, // 00:30 tomorrow
    { id: 4, starts_at: '2026-12-26T01:00:00Z', tz: 'Asia/Manila' },
  ]
  const g = byDay(list, now)
  assert.deepEqual(g.map(x => [x.day, x.d, x.items.map(m => m.id)]), [
    ['2026-12-24', 0, [1, 2]], ['2026-12-25', 1, [3]], ['2026-12-26', 2, [4]],
  ])
})
