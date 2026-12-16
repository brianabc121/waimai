// The settings page's day of the number (docs/ORDER_SEQ_DESIGN.md §4.2).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { openSpans, resetWhileOpen } from '../src/seqDay.ts'

test('open hours on a 24-hour line', () => {
  assert.deepEqual(openSpans('10:00', '22:00'), [[600, 1320]])
  assert.deepEqual(openSpans('10:00', '02:00'), [[600, 1440], [0, 120]])
  assert.deepEqual(openSpans('00:00', '00:00'), [[0, 1440]])
})

test('a reset while the store is open is told', () => {
  assert.equal(resetWhileOpen('10:00', '02:00', '04:00'), null)
  assert.deepEqual(resetWhileOpen('10:00', '05:00', '04:00'), ['04:00', '05:00'])
  assert.deepEqual(resetWhileOpen('06:00', '22:00', '07:00'), ['07:00', '22:00'])
  assert.equal(resetWhileOpen('10:00', '22:00', '04:00'), null)
  assert.equal(resetWhileOpen('00:00', '00:00', '04:00'), null)
  assert.equal(resetWhileOpen('10:00', '04:00', '04:00'), null) // closes as it restarts
})
