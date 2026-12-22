// Run with: node --test tests/reconnect.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { nextWait, turnedDown } from '../src/im/reconnect.ts'

test('a sign-in the server turned down is not asked again by itself', () => {
  assert.equal(turnedDown(403), true) // READ_ONLY, no right to messages
  assert.equal(turnedDown(404), true)
  assert.equal(nextWait(0, true), 0)
  assert.equal(nextWait(20000, true), 0)
})

test('no answer, a server error, a timeout and "later" are tried again', () => {
  for (const s of [0, 500, 502, 503, 408, 429]) assert.equal(turnedDown(s), false, String(s))
})

test('5 s first, then twice as long, up to a minute', () => {
  const waits = []
  let w = 0
  for (let i = 0; i < 6; i++) { w = nextWait(w, false); waits.push(w) }
  assert.deepEqual(waits, [5000, 10000, 20000, 40000, 60000, 60000])
})
