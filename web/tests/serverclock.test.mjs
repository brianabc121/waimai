// Run with: node --test tests/serverclock.test.mjs
// The server's clock as this device can tell it (src/serverClock.ts): what a
// wait written by the server is counted against (review 21f1e0c F01-13).
import test from 'node:test'
import assert from 'node:assert/strict'
import { clockOff, heard, serverNow } from '../src/serverClock.ts'

const T = Date.parse('2026-12-22T04:00:00Z') // the server's time
const header = new Date(T).toUTCString()

test('a clock near the server’s is left alone', () => {
  heard(header, null, T + 1800) // the answer came 1.8 s after the header's second began
  assert.equal(clockOff(), 0)
  assert.equal(serverNow(T + 60000), T + 60000)
})

test('a phone 12 minutes fast: the 10 minutes after "I’m in" are still 10 minutes', () => {
  const fast = 12 * 60000
  heard(header, null, T + fast) // the phone says 04:12 when the server says 04:00
  // asked at 04:00 on the server; one minute later (04:13 on the phone) nine minutes are left
  const asked = T, every = 10 * 60000
  const left = asked + every - serverNow(T + fast + 60000)
  assert.ok(Math.abs(left - 9 * 60000) <= 500, String(left))
  // by the phone's own clock the wait would have been over before it began
  assert.ok(asked + every - (T + fast + 60000) < 0)
})

test('a phone 12 minutes slow: not 22 minutes', () => {
  const slow = -12 * 60000
  heard(header, null, T + slow)
  const left = T + 10 * 60000 - serverNow(T + slow + 60000)
  assert.ok(Math.abs(left - 9 * 60000) <= 500, String(left))
})

test('an answer that says no time, or an old one kept on the way, changes nothing', () => {
  heard(header, null, T + 12 * 60000)
  const off = clockOff()
  heard(null, null, T)
  heard('not a date', null, T)
  heard(header, '120', T) // kept for two minutes somewhere: its Date is old
  assert.equal(clockOff(), off)
  // the clock put right again
  heard(header, null, T)
  assert.equal(clockOff(), 0)
})
