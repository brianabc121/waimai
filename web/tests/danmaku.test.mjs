// The comments that fly over a video (src/video/danmaku.ts,
// docs/VIDEO_DANMAKU_DESIGN.md §5).
import assert from 'node:assert/strict'
import test from 'node:test'
import { clip, FLIGHT, flightOf, picture, plan, rowsOf, SHARE, together } from '../src/video/danmaku.ts'

// about as wide as a browser draws it
const measure = (s, font, mine) => [...s].reduce((n, c) => n + (c.charCodeAt(0) < 0x2e80 ? 0.55 : 1) * font, 0) + (mine ? 18 : 0)
const lay = (talk, o = {}) => plan(talk, { w: 390, h: 219, secs: 60, measure, ...o })
const where = (p, id) => p.list.find(c => c.id === id)
// x of one at a second: its left edge
const x = (p, w, c, t) => w - (t - c.start) * p.v

test('the rows fit in the top fifth of every screen', () => {
  // docs §5: a phone, a phone upright, turned, a window, a whole screen
  const of = ([w, h]) => { const r = rowsOf(w, h); return [r.font, r.rows] }
  assert.deepEqual([[390, 219], [390, 472], [844, 390], [940, 529], [1920, 1080]].map(of), [[14, 2], [14, 4], [18, 2], [18, 3], [24, 6]])
  for (let w = 320; w < 2600; w += 37) for (const k of [9 / 16, 3 / 4, 16 / 9]) {
    const r = rowsOf(w, w * k)
    assert.ok(r.rows === 1 || r.rows * r.line <= w * k * SHARE, `${w} × ${w * k}`)
  }
})

test('the picture stands between its black bars', () => {
  assert.deepEqual(picture(940, 529, 1280, 720).left, 0)
  const up = picture(940, 540, 720, 1280)
  assert.deepEqual([up.w, up.h, up.left, up.top], [303.75, 540, 318.125, 0], 'filmed upright, on a computer')
  const wide = picture(390, 844, 1280, 720)
  assert.deepEqual([wide.w, Math.round(wide.h), wide.left, Math.round(wide.top)], [390, 219, 0, 312], 'filmed wide, on a phone held upright')
  assert.deepEqual(picture(300, 200, 0, 0), { left: 0, top: 0, w: 300, h: 200 }, 'its size not known')
})

test('one line of thirty characters at most', () => {
  assert.equal(clip('  好香\n\n想去  吃 '), '好香 想去 吃')
  assert.equal(clip('香'.repeat(30)), '香'.repeat(30))
  assert.equal(clip('香'.repeat(31)), '香'.repeat(30) + '…')
  assert.equal(clip('a'.repeat(60)), 'a'.repeat(60), 'a letter is half')
  assert.equal(clip('a'.repeat(61)), 'a'.repeat(60) + '…')
  assert.equal(clip('👨‍👩‍👧‍👦'.repeat(31)), '👨‍👩‍👧‍👦'.repeat(30) + '…', 'a family is one, and is not cut in two')
})

test('the same words within fifteen seconds are one', () => {
  const s = list => together(list).map(c => [c.id, c.n])
  assert.deepEqual(s([{ id: 1, text: '哈哈哈', at: 10 }, { id: 2, text: '哈哈哈！', at: 20 }, { id: 3, text: ' 哈哈 哈', at: 25 }, { id: 4, text: '哈哈哈', at: 26 }]), [[1, 3], [4, 1]])
  assert.deepEqual(s([{ id: 1, text: 'Yum', at: 1 }, { id: 2, text: 'yum!' }, { id: 3, text: 'YUM' }]), [[1, 1], [2, 2]], 'those without a time by themselves')
  assert.deepEqual(s([{ id: 1, text: '香' }, { id: 2, text: '香', mine: true }, { id: 3, text: '香' }]), [[1, 2], [2, 1]], 'one\'s own stays')
  assert.deepEqual(s([{ id: 1, text: '！！' }, { id: 2, text: '？' }]), [[1, 1], [2, 1]], 'only marks: each is itself')
  assert.equal(where(lay([{ id: 1, text: '香', at: 3 }, { id: 2, text: '香', at: 4 }]), 1).s, '香 ×2')
})

test('each at its second, those without one after another from the start', () => {
  const p = lay([{ id: 1, text: '第一条' }, { id: 2, text: '第二条' }, { id: 3, text: '在 0:20', at: 20 }, { id: 4, text: '第三条' }])
  assert.deepEqual([1, 2, 4, 3].map(id => where(p, id).start), [1, 3.5, 6, 20])
  assert.equal(p.v, 390 / FLIGHT)
  assert.equal(where(lay([{ id: 1, text: '最后', at: 59.9 }]), 1).start, 59, 'one at the very end is seen for a second')
  assert.equal(where(lay([{ id: 1, text: '短' }], { secs: 1 }), 1).start, 0)
  assert.deepEqual(lay([]).list, [])
})

test('no free row: three seconds late at most, or left out', () => {
  const p = lay(Array.from({ length: 9 }, (_, i) => ({ id: i + 1, text: '一二三四五六七八九十' + i, at: 10 })))
  assert.ok(p.list.length >= 2 && p.list.length < 9, `${p.list.length} of nine`)
  for (const c of p.list) assert.ok(c.start >= 10 && c.start <= 13, String(c.start))
  // without a time, a short video has no room for all of forty
  assert.ok(lay(Array.from({ length: 40 }, (_, i) => ({ id: i + 1, text: '没有时间 ' + i })), { secs: 20 }).list.length < 12)
})

test('one\'s own comes first, and waits for its row', () => {
  const crowd = Array.from({ length: 30 }, (_, i) => ({ id: i + 1, text: '一二三四五六七八九十' + i, at: 10 }))
  const p = lay([...crowd, { id: 99, text: '我写的', at: 10, mine: true }])
  assert.equal(where(p, 99).start, 10)
  // nothing free while two fly: later than three seconds, but there
  const keep = [0, 1].map(row => ({ id: 200 + row, s: '长', w: 390, row, start: 10 }))
  const late = where(lay([{ id: 99, text: '我写的', at: 10.5, mine: true }, { id: 98, text: '别人的', at: 10.5 }], { keep }), 99)
  assert.ok(late.start > 13.5, String(late.start))
  assert.equal(where(lay([{ id: 98, text: '别人的', at: 10.5 }], { keep }), 98), undefined)
})

test('watched faster they come at the same second and fly no faster', () => {
  const talk = [{ id: 1, text: '香', at: 10 }]
  const one = lay(talk), two = lay(talk, { rate: 2 })
  assert.equal(two.list[0].start, 10)
  // twice as many seconds of the video in the same time on the screen
  assert.equal(two.v * 2, one.v)
  assert.equal(flightOf(two, 390, two.list[0]), flightOf(one, 390, one.list[0]) * 2)
})

test('one comes in while others fly: they stay where they are', () => {
  const talk = Array.from({ length: 12 }, (_, i) => ({ id: i + 1, text: '一条评论 ' + i, at: 5 + i }))
  const was = lay(talk), keep = was.list.filter(c => c.start <= 9 && 9 < c.start + flightOf(was, 390, c))
  assert.ok(keep.length > 1)
  const now = lay([...talk, { id: 99, text: '刚写的', at: 9, mine: true }], { keep })
  for (const k of keep) assert.deepEqual(where(now, k.id), k)
  assert.ok(where(now, 99))
  assert.equal(new Set(now.list.map(c => c.id)).size, now.list.length, 'each once')
})

// a hundred and twenty at random on every screen and speed: never one over
// another, never lower than the fifth
test('never one over another', () => {
  let seed = 20261230
  const rnd = () => (seed = seed * 1103515245 + 12345 & 0x7fffffff) / 0x7fffffff
  const SCREENS = [[360, 203], [390, 219], [390, 472], [844, 390], [940, 529], [1920, 1080]]
  for (let k = 0; k < 120; k++) {
    const [w, h] = SCREENS[k % 6], secs = 10 + Math.floor(rnd() * 170), rate = [1, 1.25, 1.5, 2][Math.floor(rnd() * 4)]
    const talk = Array.from({ length: 5 + Math.floor(rnd() * 150) }, (_, i) => ({ id: i + 1, text: i + '香'.repeat(1 + Math.floor(rnd() * 35)), at: rnd() < 0.5 ? rnd() * secs : undefined, mine: rnd() < 0.05 }))
    const p = plan(talk, { w, h, secs, measure, rate })
    for (const c of p.list) assert.ok(c.row >= 0 && c.row < p.rows && c.start >= 0 && c.start <= Math.max(0, secs - 1))
    for (let r = 0; r < p.rows; r++) {
      const row = p.list.filter(c => c.row === r)
      // the same speed for all: apart when the second comes in, apart for good
      for (let i = 1; i < row.length; i++) assert.ok(x(p, w, row[i - 1], row[i].start) + row[i - 1].w + 47.9 <= w, `round ${k}, row ${r}`)
    }
  }
})

test('a comment that comes in while it plays: those without a time go on from there', () => {
  // review 1184f67 F20…-4: laid from the start again, they were in seconds
  // that were over, and never came
  const old = [1, 2, 3, 4].map(id => ({ id, text: '老评论 ' + id }))
  const first = lay(old)
  const now = where(first, 2).start + 0.5
  const gone = new Set([1]), keep = first.list.filter(c => c.id === 2)
  const p = lay([...old, { id: 9, text: '刚来的' }], { from: now, keep, gone })
  assert.equal(where(p, 1), undefined, 'one that went is not laid again')
  assert.deepEqual(where(p, 2), keep[0], 'the one flying stays where it is')
  for (const id of [3, 4, 9]) assert.ok(where(p, id).start >= now, `${id} at ${where(p, id).start}, now it is ${now}`)
  assert.ok(where(p, 3).start > keep[0].start && where(p, 4).start > where(p, 3).start && where(p, 9).start > where(p, 4).start, 'one after another')
  // one with a time of its own keeps it
  assert.equal(where(lay([...old, { id: 8, text: '第十秒', at: 10 }], { from: now, keep, gone }), 8).start, 10)
})
