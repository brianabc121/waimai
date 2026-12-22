// Run with: node --test tests/stafftime.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { dayOf, hm } from '../src/views/staff/time.ts'

test('minutes round before they are split into hours', () => {
  assert.equal(hm(119.6), '2:00') // review 58fcf7d L28: was 1:00
  assert.equal(hm(59.5), '1:00')
  assert.equal(hm(61.2), '1:01')
  assert.equal(hm(0), '0:00')
})

test('the day is the store\'s, whatever the browser\'s', () => {
  // 15:30 UTC is 23:30 on the 1st in Manila and 04:30 on the 2nd in Auckland
  const at = Date.UTC(2026, 11, 1, 15, 30)
  assert.equal(dayOf(at, 'Asia/Manila'), '2026-12-01')
  assert.equal(dayOf(at, 'Pacific/Auckland'), '2026-12-02')
  assert.equal(dayOf(at, 'America/Los_Angeles'), '2026-12-01')
})

test('a day that is not a date stays as it is when stepped (review 5b80f72 F03-16)', async () => {
  const { addDays } = await import('../src/views/staff/time.ts')
  assert.equal(addDays('2026-12-14', -1), '2026-12-13')
  assert.equal(addDays('2026-12-31', 1), '2027-01-01')
  assert.equal(addDays('', 1), '')
  assert.equal(addDays('not a day', -1), 'not a day')
})

test('a period stepped forward stops at today and keeps its length (review 5b80f72 F03-20)', async () => {
  const { stepPeriod } = await import('../src/views/staff/time.ts')
  // 7 days to yesterday, one step on: would be today + 6 days
  assert.deepEqual(stepPeriod('2026-12-08', '2026-12-14', 1, '2026-12-15'), ['2026-12-09', '2026-12-15'])
  assert.deepEqual(stepPeriod('2026-12-08', '2026-12-14', -1, '2026-12-15'), ['2026-12-01', '2026-12-07'])
  assert.deepEqual(stepPeriod('2026-12-14', '2026-12-14', 1, '2026-12-15'), ['2026-12-15', '2026-12-15'])
  assert.deepEqual(stepPeriod('2026-12-15', '2026-12-15', 1, '2026-12-15'), ['2026-12-15', '2026-12-15'])
})

test('a time started later keeps its end in step (review 5b80f72 F03-19)', async () => {
  const { startAt } = await import('../src/views/staff/time.ts')
  // 09:00–12:00 started at 13:00: was 13:00–12:00; keeps its 3 hours
  assert.deepEqual(startAt(540, 720, 780), [780, 960])
  // started earlier: the end stays
  assert.deepEqual(startAt(540, 720, 480), [480, 720])
  // 22:00–01:00 started at 23:00: still ends at 01:00 the next day
  assert.deepEqual(startAt(1320, 1500, 1380), [1380, 1500])
  // 22:00–01:00 started at 00:30: the same night's 01:00
  assert.deepEqual(startAt(1320, 1500, 30), [30, 60])
})

// review R11 F03-13: one of the two days cleared, then an arrow: nothing moves, nothing throws
test('a period with a day missing stays as it is', async () => {
  const { stepPeriod } = await import('../src/views/staff/time.ts')
  assert.deepEqual(stepPeriod('2026-12-08', '', -1, '2026-12-15'), ['2026-12-08', ''])
  assert.deepEqual(stepPeriod('', '2026-12-14', 1, '2026-12-15'), ['', '2026-12-14'])
  assert.deepEqual(stepPeriod('', '', 1, '2026-12-15'), ['', ''])
  assert.deepEqual(stepPeriod('2026-12-08', 'x', 1, '2026-12-15'), ['2026-12-08', 'x'])
})
