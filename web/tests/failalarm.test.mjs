// The failed-delivery bar's chime (review R11 F17-14) and the statistics page's "against the days before"
// (review R11 F17-17).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { newlyLate } from '../src/failAlarm.ts'
import { changePct, sharePct } from '../src/statsMath.ts'

test('an order back on the bar chimes as new while another is still listed', () => {
  const rung = new Set()
  assert.deepEqual(newlyLate(rung, [1, 2]), [1, 2]) // A and B overdue: both chime
  assert.deepEqual(newlyLate(rung, [1, 2]), []) // still listed: only the 30-minute chime
  assert.deepEqual(newlyLate(rung, [2]), []) // A sent out again
  assert.deepEqual(newlyLate(rung, [1, 2]), [1]) // A failed again and is overdue: new, with B still listed
  assert.deepEqual(newlyLate(rung, []), [])
  assert.deepEqual(newlyLate(rung, [2]), [2])
})

test('against the days before: no comparison with nothing or less than nothing before', () => {
  assert.equal(changePct(500, 400), 25)
  assert.equal(changePct(300, 400), -25)
  assert.equal(changePct(400, 400), 0)
  assert.equal(changePct(500, 0), null)
  // the days before came to less than nothing (a waste of earlier undone in them): not "down 350%"
  assert.equal(changePct(500, -200), null)
  assert.equal(sharePct(10, 712), 1.4)
  assert.equal(sharePct(10, 0), null)
})
