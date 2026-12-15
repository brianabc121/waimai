// The day a receipt was taken in, on the store's clock (review 5b80f72 F05a-7).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { storeDay } from '../src/storeDay.ts'

test('the store day, not the UTC one', () => {
  // 2026-12-15 17:30 UTC is 12-16 01:30 in Manila
  assert.equal(storeDay('2026-12-15T17:30:00Z', 'Asia/Manila'), '2026-12-16')
  assert.equal(storeDay('2026-12-15T17:30:00Z', 'UTC'), '2026-12-15')
  // west of UTC: still the 14th in Los Angeles
  assert.equal(storeDay('2026-12-15T05:00:00Z', 'America/Los_Angeles'), '2026-12-14')
})

test('a clock it does not know, or a date it cannot read', () => {
  assert.match(storeDay('2026-12-15T12:00:00Z', 'Mars/Olympus'), /^2026-12-1[456]$/)
  assert.equal(storeDay('not a date', 'Asia/Manila'), 'not a date'.slice(0, 10))
})
