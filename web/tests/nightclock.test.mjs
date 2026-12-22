// Run with: node --test tests/nightclock.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { clock, running, tonightDeal, within } from '../src/themes/night/clock.ts'

const night = { from: '18:00', to: '02:00' }
const at = (h, m = 0) => h * 3600 + m * 60

test('the hours of the day: inside, and how long is left', () => {
  assert.deepEqual(within(night, at(21, 30)), { inside: true, left: 4.5 * 3600 })
  assert.deepEqual(within(night, at(1)), { inside: true, left: 3600 })
  assert.deepEqual(within(night, at(12)), { inside: false, left: 6 * 3600 })
  assert.equal(clock(4.5 * 3600), '4:30:00')
  assert.equal(clock(125), '2:05')
})

test('an offer counts down only while it runs, and no longer than to its end', () => {
  // review 21f1e0c F15-8: the hours alone counted down an offer that was over, used up or not started
  // 21:30, live, no last day: to the end of tonight's hours
  assert.equal(running(night, at(21, 30), true, null), 4.5 * 3600)
  // it ends in 20 minutes (its last day is over at midnight elsewhere, or the store set an end): 20 minutes
  assert.equal(running(night, at(21, 30), true, 20 * 60), 20 * 60)
  assert.equal(running(night, at(21, 30), true, 20 * 60 + 0.4), 20 * 60)
  // it ends after tonight's hours do: tonight's hours
  assert.equal(running(night, at(21, 30), true, 9 * 3600), 4.5 * 3600)
  // inside the hours but not live (ended, used up, not started): nothing to count down
  assert.equal(running(night, at(21, 30), false, null), null)
  assert.equal(running(night, at(21, 30), true, 0), null)
  assert.equal(running(night, at(21, 30), true, -5), null)
  // outside the hours: nothing, live or not
  assert.equal(running(night, at(12), true, null), null)
})

test("tonight's offer: one with hours that runs first, and none when no offer is on the whole order", () => {
  // review 21f1e0c F15-20: the table page lists the offers itself when this gives nothing
  const a = { label: 'a', daily: null, liveNow: true }
  const b = { label: 'b', daily: night, liveNow: false }
  const c = { label: 'c', daily: night, liveNow: true }
  assert.equal(tonightDeal([a, b, c]), c)
  assert.equal(tonightDeal([a, b]), b)
  assert.equal(tonightDeal([a]), a)
  assert.equal(tonightDeal([{ label: 'd', daily: null, liveNow: false }]), null)
  assert.equal(tonightDeal([]), null)
})
