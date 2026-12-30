// Watching a post's video (src/video/watch.ts, docs/PLAZA_VIDEO_DESIGN.md §9).
import assert from 'node:assert/strict'
import test from 'node:test'
import { rises, startFor, timesIn } from '../src/video/watch.ts'

const half = 1800, big = 470e6 // half an hour at 2.1 Mbps

test('auto takes the copy at 480p on a slow network', () => {
  assert.equal(startFor({ saveData: true, effectiveType: '4g', downlink: 10 }, big, half), 'small', 'asked to save data')
  assert.equal(startFor({ saveData: true }, big, half), 'small', 'and nothing else said')
  assert.equal(startFor({ effectiveType: '3g', downlink: 10 }, big, half), 'small')
  assert.equal(startFor({ effectiveType: '4g', downlink: 3 }, big, half), 'small', 'less than half as fast again')
  assert.equal(startFor({ effectiveType: '4g', downlink: 3.3 }, big, half), 'full')
  assert.equal(startFor({ effectiveType: '4g', downlink: 10 }, big, 0), 'full', 'its length not known')
})

test('a browser that does not say how fast the network is starts with the copy, and goes up once it plays well', () => {
  assert.equal(startFor(undefined, big, half), 'try', 'an iPhone')
  assert.equal(startFor({}, big, half), 'try')
  assert.equal(rises(19, 60, 600), false, 'not long enough yet')
  assert.equal(rises(20, 60, 600), true)
  assert.equal(rises(20, 4, 600), false, 'only just keeping up')
  assert.equal(rises(40, 20, 20), false, 'nearly over')
})

const links = (text, secs = half) => timesIn(text, secs).filter(x => typeof x !== 'string').map(x => x.at)

test('a time in a comment is a place in the video', () => {
  assert.deepEqual(timesIn('面摊是哪一家？08:20 那个看着好香', half), ['面摊是哪一家？', { s: '08:20', at: 500 }, ' 那个看着好香'])
  assert.deepEqual(timesIn('21:05这家奶茶', half), [{ s: '21:05', at: 1265 }, '这家奶茶'])
  assert.deepEqual(links('0:30 面 3：15 烧烤'), [30, 195], 'a full-width colon too')
  assert.deepEqual(links('1:02:03 到了', 7200), [3723])
  assert.deepEqual(timesIn('好香', half), ['好香'])
  assert.deepEqual(timesIn('', half), [''])
})

test('what is not a place in the video stays text', () => {
  assert.deepEqual(links('31:00 之后呢'), [], 'past its end')
  assert.deepEqual(links('08:20', 0), [], 'no video')
  assert.deepEqual(links('下午 5:30 开门，晚上8:00 关'), [])
  assert.deepEqual(links('open 9:00-18:00, or 7:30 pm'), [])
  assert.deepEqual(links('比分 3:75，编号 12:34:56:78，2024.10:20'), [])
})

test('nothing of the text is lost', () => {
  for (const s of ['a 1:00 b 2:00 c', '1:00', '1:002:00', '全 1:00 部 99:99 都在'])
    assert.equal(timesIn(s, half).map(x => typeof x === 'string' ? x : x.s).join(''), s)
})
