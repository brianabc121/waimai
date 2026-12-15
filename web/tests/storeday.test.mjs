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

// A sticker's 开始显示 day (review 5b80f72 F07b-3): saved as this computer's
// midnight, read back on this computer's clock, the same day east of UTC.
test('a day saved as local midnight reads back as that day', () => {
  const was = process.env.TZ
  process.env.TZ = 'Asia/Manila'
  try {
    const saved = new Date('2026-05-10T00:00:00').toISOString()
    assert.equal(saved, '2026-05-09T16:00:00.000Z')
    assert.equal(storeDay(saved), '2026-05-10')
  } finally { if (was === undefined) delete process.env.TZ; else process.env.TZ = was }
})
