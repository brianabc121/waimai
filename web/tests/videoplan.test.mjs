// Run with: node --test tests/videoplan.test.mjs
// The sums of a long video (docs/PLAZA_VIDEO_DESIGN.md §5–§6), worked out by hand.
import test from 'node:test'
import assert from 'node:assert/strict'
import { asIs, best, bytesOf, bytesText, clock, here, left, makeOf, outFps, outSize, partsOf, segOf } from '../src/video/plan.ts'

const room = { on: true, plain_secs: 60, off: false, max_secs: 1800, side: 720, fps: 30, kbps: 2000, raw_bytes: 4 * 2 ** 30, seg_secs: 60, seg_bytes: 40 << 20,
  slice_bytes: 32 << 20, day: 5, left_day: 5, day_secs: 7200, left_secs: 7200 }
const file = (o = {}) => ({ secs: 1800, w: 1920, h: 1080, rot: 0, codec: 'hevc', audio: 'aac', fps: 30, hdr: false, mp4: true, can: true, size: 3.86e9, print: 'x', ...o })

test('the size: the short side 720, never larger, always even', () => {
  assert.deepEqual(outSize(3840, 2160, 720), { w: 1280, h: 720 })
  assert.deepEqual(outSize(1080, 1920, 720), { w: 720, h: 1280 })
  assert.deepEqual(outSize(640, 361, 720), { w: 640, h: 362 })
  assert.deepEqual(outSize(1080, 1080, 720), { w: 720, h: 720 })
  // a very wide one is held by its long side: 1280 / 2560 = 1/2
  assert.deepEqual(outSize(2560, 1080, 720), { w: 1280, h: 540 })
})

test('the frames: 60 to 30, 50 to 25, 240 to 30, a phone that says 30.2 stays', () => {
  assert.equal(outFps(60, 30), 30)
  assert.equal(outFps(50, 30), 25)
  assert.equal(outFps(240, 30), 30)
  assert.equal(outFps(120, 30), 30)
  assert.equal(outFps(30.2, 30), 30)
  assert.equal(outFps(24, 30), 24)
  assert.equal(outFps(0, 30), 30)
  assert.ok(Math.abs(outFps(59.94, 30) - 29.97) < 1e-9)
})

test('the rate: 2 Mbps at 720p, less for a smaller picture, never much more than the file has', () => {
  assert.equal(makeOf(file(), room).kbps, 2000)
  // 640×360 is a quarter of 1280×720
  assert.equal(makeOf(file({ w: 640, h: 360 }), room).kbps, 500)
  // 100 MB in 1800 s is 444 kbps; half as much again and a bit, for HEVC made into H.264
  assert.equal(makeOf(file({ size: 1e8 }), room).kbps, 889)
  assert.equal(makeOf(file({ size: 1e8, codec: 'avc' }), room).kbps, 489)
  // half an hour: (2000 + 128) kbit × 1800 s / 8 = 478.8 MB
  assert.equal(bytesOf({ kbps: 2000 }, 1800), 478_800_000)
})

test('the pieces: one a minute, the last one what is left; a file in slices of 32 MB', () => {
  assert.equal(partsOf('local', 1, 1800, room), 30)
  assert.equal(partsOf('local', 1, 60, room), 1)
  assert.equal(partsOf('local', 1, 61, room), 2)
  assert.equal(partsOf('raw', 3.86e9, 1800, room), 116) // 3,860,000,000 / 33,554,432 = 115.04
  assert.equal(partsOf('raw', 32 << 20, 60, room), 1)
  const cut = { start: 130, end: 130 + 150 }
  assert.deepEqual([1, 2, 3].map(n => segOf(n, cut, 60)), [{ start: 130, end: 190 }, { start: 190, end: 250 }, { start: 250, end: 280 }])
})

test('to the standard already: it goes as it is', () => {
  const ok = file({ codec: 'avc', w: 1280, h: 720, size: 4.5e8 }) // 2000 kbps
  const all = { start: 0, end: 1800 }
  assert.equal(asIs(ok, all, room), true)
  assert.equal(asIs(ok, { start: 10, end: 1800 }, room), false)
  for (const o of [{ codec: 'hevc' }, { w: 1920, h: 1080 }, { fps: 60 }, { hdr: true }, { rot: 90 }, { audio: 'opus' }, { mp4: false }, { size: 7e8 }]) {
    assert.equal(asIs({ ...ok, ...o }, all, room), false, JSON.stringify(o))
  }
  assert.equal(asIs({ ...ok, audio: '' }, all, room), true)
})

test('on this phone or the file: whichever does not take much longer', () => {
  // the file at 8 Mbps: 3.86 GB × 8 / 8 = 3860 s; three times as fast as it plays: 600 s
  assert.equal(here(3, 1800, 3.86e9, room), true)
  // a quarter as fast as it plays, 7200 s, against 300 MB: 300 s
  assert.equal(here(0.25, 1800, 3e8, room), false)
  // too large to be sent: here, however long it takes
  assert.equal(here(0.25, 1800, 5e9, room), true)
  // a short one is made here even on a slow phone
  assert.equal(here(0.5, 50, 1e7, room), true)
  assert.equal(here(0, 50, 1e7, room), false)
})

test('what is left: the slower of making and sending', () => {
  assert.equal(left(600, 3, 100e6, 1e6), 200)
  assert.equal(left(600, 3, 300e6, 1e6), 300)
  assert.equal(left(0, 0, 0, 0), 0)
  assert.equal(left(600, 0, 100e6, 1e6), 100)
})

test('covers: no black ones when there are others, the sharpest of each stretch, in order', () => {
  const s = (at, light, sharp) => ({ at, light, sharp })
  const l = [s(1, 3, 0), s(2, 100, 5), s(3, 110, 9), s(4, 120, 2), s(5, 90, 7), s(6, 250, 1)]
  assert.deepEqual(best(l, 2).map(x => x.at), [3, 5])
  assert.deepEqual(best([s(1, 3, 0), s(2, 5, 0)], 8).map(x => x.at), [1, 2])
  assert.deepEqual(best(l, 6).map(x => x.at), [1, 2, 3, 4, 5, 6])
})

test('how it is written', () => {
  assert.equal(clock(0), '0:00')
  assert.equal(clock(1800), '30:00')
  assert.equal(clock(2538.6), '42:18')
  assert.equal(clock(3661), '1:01:01')
  assert.equal(bytesText(3.86e9), '3.9 GB')
  assert.equal(bytesText(478.8e6), '479 MB')
  assert.equal(bytesText(0), '0 MB')
  assert.equal(bytesText(16.9e9), '17 GB')
})
