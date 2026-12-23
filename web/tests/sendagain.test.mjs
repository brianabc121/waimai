// What waits on the phone, and pictures read again: which answers drop it
// and which keep it (review 5b80f72 F09a-7, F09b-14).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { refusedStatus, tryAgainStatus } from '../src/httpStatus.ts'
import { fileName } from '../src/fileName.ts'
import { readTimes } from '../src/clockTimes.ts'

test('only a refusal of the request itself drops what waited', () => {
  for (const s of [400, 403, 404, 409, 410, 413, 422]) assert.equal(refusedStatus(s), true, String(s))
  // a deploy (502), the server's trouble, too many, signed out, no signal: kept
  for (const s of [0, 401, 408, 429, 500, 502, 503, 504]) assert.equal(refusedStatus(s), false, String(s))
})

test("a picture is read again after no signal or the server's trouble, not after a refusal", () => {
  for (const s of [0, 408, 429, 500, 502, 503]) assert.equal(tryAgainStatus(s), true, String(s))
  for (const s of [200, 401, 403, 404, 410]) assert.equal(tryAgainStatus(s), false, String(s))
})

test('a long name is cut between characters, never inside an emoji', () => {
  // the ending stays (review 21f1e0c F12-18): of 120, ".mp4" takes 4 and the
  // name keeps 116, the last of them the emoji
  const name = 'a'.repeat(115) + '🎬' + 'tail.mp4'
  assert.equal(name.slice(0, 116).length, 116) // the old cut: half the emoji
  assert.throws(() => encodeURIComponent(name.slice(0, 116)))
  const cut = fileName(name)
  assert.equal([...cut].length, 120)
  assert.equal(cut, 'a'.repeat(115) + '🎬' + '.mp4')
  assert.doesNotThrow(() => encodeURIComponent(cut))
  // a name with no ending: 120 characters of it
  const bare = fileName('a'.repeat(119) + '🎬' + 'tail')
  assert.equal(bare, 'a'.repeat(119) + '🎬')
  assert.doesNotThrow(() => encodeURIComponent(bare))
  assert.equal(fileName('menu.pdf'), 'menu.pdf')
})

test('clock times not read are said, never dropped', () => {
  assert.deepEqual(readTimes('9:00, 13.00, 18:00'), { times: ['09:00', '18:00'], bad: ['13.00'] })
  assert.deepEqual(readTimes('0900 1300'), { times: [], bad: ['0900', '1300'] })
  assert.deepEqual(readTimes('10:00，14:00、 18:30'), { times: ['10:00', '14:00', '18:30'], bad: [] })
  assert.deepEqual(readTimes('25:00 7:75'), { times: [], bad: ['25:00', '7:75'] })
  assert.deepEqual(readTimes('  '), { times: [], bad: [] })
})
