// Run with: node --test tests/videorules.test.mjs
// What a video on its way does next (src/video/rules.ts; review d70f746 F22).
import test from 'node:test'
import assert from 'node:assert/strict'
import { ahead, isWifi, keptName, newAwake, noUse, readName, silent, stands } from '../src/video/rules.ts'
import { printOf } from '../src/video/print.ts'
import { tidy } from '../src/video/plan.ts'

test('the queue: only what goes on by itself is waited for', () => {
  // the first is made, the second and the third wait: 0, 1 and 2 before them
  const three = ['run', 'wait', 'wait']
  assert.deepEqual([0, 1, 2].map(k => ahead(three, k)), [0, 1, 2])
  // one that needs its file again, asks for a part, or for a "yes", stands
  // before nobody (F22-2)
  for (const s of ['left', 'cut', 'ask', 'busy', 'sent', 'ready', 'failed', '']) assert.equal(ahead([s, 'wait'], 1), 0, s)
  for (const s of ['look', 'try', 'wait', 'run']) assert.equal(ahead([s, 'wait'], 1), 1, s)
  // its part chosen, the first comes back while the second is made: it waits
  // for that one, and not for the third, which waits for it
  assert.equal(ahead(['wait', 'run', 'wait'], 0), 1)
  assert.equal(ahead(['wait', 'wait', 'wait'], 0), 0)
})

test('one stands aside for the next only once there is nothing of it to make', () => {
  const j = { step: 'run', paused: false, hold: false, unmade: true }
  assert.ok(!stands(j))
  // kept for the Wi-Fi: its pieces are still made, also between two of them
  // (review 1184f67 F20…-12: the next one began in each such gap)
  assert.ok(!stands({ ...j, hold: true }))
  assert.ok(stands({ ...j, hold: true, unmade: false }))
  assert.ok(stands({ ...j, paused: true }))
  assert.ok(!stands({ ...j, step: 'left', paused: true, unmade: false }))
})

test('no use asking again: a refusal, the day\'s limits; not a server too busy', () => {
  assert.ok(noUse(409, 'VIDEO_STATE'))
  assert.ok(noUse(403, 'FORBIDDEN'))
  assert.ok(noUse(429, 'VIDEO_DAY')) // F22-10: it said the net was down, for ever
  assert.ok(noUse(429, 'UPLOAD_LIMIT'))
  assert.ok(!noUse(429, 'RATE_LIMITED'))
  assert.ok(!noUse(408, 'TIMEOUT'))
  assert.ok(!noUse(409, 'UPLOAD_MISSING'))
  assert.ok(!noUse(503, 'BUSY'))
})

test('a worker is dead after 45 seconds of nothing, or 15 since the page is back', () => {
  assert.ok(!silent(100_000, 60_000, 0)) // 40 s
  assert.ok(silent(106_000, 60_000, 0)) // 46 s
  // put away for ten minutes and back a second ago: it is given its 15 s
  assert.ok(!silent(700_000, 60_000, 699_000))
  assert.ok(silent(715_000, 60_000, 699_000)) // 16 s after
  // heard since: the longer wait again
  assert.ok(!silent(740_000, 700_000, 699_000)) // 40 s
})

test('kept for the Wi-Fi: no net at all is not one', () => {
  assert.deepEqual(['wifi', 'ethernet', 'cellular', 'none', 'unknown', undefined].map(isWifi), [true, true, false, false, false, false])
})

test('a kept piece says which it is and how long', () => {
  assert.equal(keptName(12, 3, 4096), '12-3-4096.mp4')
  assert.deepEqual(readName('12-3-4096.mp4'), { id: 12, n: 3, size: 4096 })
  // one of the old kind, whose length nobody knows
  assert.equal(readName('12-3.mp4'), null)
})

test('a part of one second stays one second', () => {
  // 0.13 to 1.13: in the machine's numbers 0.9999999999999999, refused
  assert.ok(1.13 - 0.13 < 1)
  const a = tidy({ start: 0.13, end: 1.13 }, 20)
  assert.ok(a.end - a.start >= 1 && a.end - a.start < 1.03 && a.start === 0.13, JSON.stringify(a))
  // at the end of the file there is no more behind: it begins earlier
  const b = tidy({ start: 0.13, end: 1.13 }, 1.13)
  assert.ok(b.end - b.start >= 1 && b.end <= 1.13 && b.start >= 0, JSON.stringify(b))
  assert.deepEqual(tidy({ start: 2.004, end: 62.0049 }, 300), { start: 2, end: 62 })
})

test('the same file has the same print, on the page as in the worker', async () => {
  // size + both ends, SHA-256, the first 16 bytes: of "3abcabc"
  const { createHash } = await import('node:crypto')
  assert.equal(await printOf(new Blob(['abc'])), createHash('sha256').update('3abcabc').digest('hex').slice(0, 32))
})

test('the screen is kept on by one lock, let go once nobody wants it', async () => {
  let want = true, given = 0, freed = 0
  const waiting = []
  const awake = newAwake(() => want, () => new Promise(done => waiting.push(() => { given++; done({ release: async () => { freed++ } }) })))
  // asked for twice before the first is given: one lock (F22-17)
  const a = awake(), b = awake()
  assert.equal(waiting.length, 1)
  waiting.shift()()
  await Promise.all([a, b])
  assert.deepEqual([given, freed], [1, 0])
  want = false
  await awake()
  assert.equal(freed, 1)
  // it ended while the lock was on its way: let go as it comes
  want = true
  const c = awake()
  want = false
  await awake()
  waiting.shift()()
  await c
  assert.deepEqual([given, freed], [2, 2])
})
