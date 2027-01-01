// Run with: node --test tests/ypspans.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { nextSpan, shownSpan } from '../src/ypSpans.ts'

test('a span added is the evening, or what comes after the day’s last', () => {
  assert.deepEqual(nextSpan([]), ['18:00', '21:00'])
  assert.deepEqual(nextSpan([['09:00', '14:00']]), ['18:00', '21:00'])
  assert.deepEqual(nextSpan([['09:00', '18:00']]), ['18:00', '21:00'])
  // the evening is there already
  assert.deepEqual(nextSpan([['09:00', '14:00'], ['18:00', '21:00']]), ['21:30', '23:30'])
  assert.deepEqual(nextSpan([['09:00', '21:00']]), ['21:30', '23:30'])
  // no room: left to who writes it
  assert.deepEqual(nextSpan([['09:00', '23:00']]), ['', ''])
  assert.deepEqual(nextSpan([['17:00', '02:00']]), ['', ''])
  assert.deepEqual(nextSpan([['00:00', '24:00']]), ['', ''])
  // one not filled in is not looked at
  assert.deepEqual(nextSpan([['09:00', '14:00'], ['', '']]), ['18:00', '21:00'])
})

test('24:00 is shown as midnight, but for the whole day', () => {
  assert.deepEqual(shownSpan(['18:00', '24:00']), ['18:00', '00:00'])
  assert.deepEqual(shownSpan(['00:00', '24:00']), ['00:00', '24:00'])
  assert.deepEqual(shownSpan(['09:00', '21:00']), ['09:00', '21:00'])
})
