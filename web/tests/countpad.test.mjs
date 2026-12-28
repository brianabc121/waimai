// Run with: node --test tests/countpad.test.mjs
// The count's keypad (docs/INVENTORY_FORM_DESIGN.md §9, Q9): what each key
// does to the box, worked out as the grid works out a cell.
import test from 'node:test'
import assert from 'node:assert/strict'
import { press, hasOp, inOrder } from '../src/countPad.ts'
import { calcQty } from '../src/gridCalc.ts'

const keys = (s, from = '') => [...s].reduce((t, k) => press(t, k), from)

test('digits, a point once a number, back', () => {
  assert.equal(keys('93'), '93')
  assert.equal(keys('2.5.'), '2.5')
  assert.equal(keys('1.5+.5'), '1.5+0.5')
  assert.equal(press('120', 'back'), '12')
  assert.equal(press('', 'back'), '')
})

test('R12 F05a+F05b-14: a point first is 0. and something, never "." alone', () => {
  assert.equal(press('', '.'), '0.')
  assert.equal(calcQty(press('', '.')), 0)
  assert.equal(keys('.5'), '0.5')
  assert.equal(keys('3×.5'), '3×0.5')
})

test('+ × − between numbers only, the last one pressed counts', () => {
  assert.equal(keys('×3'), '3')
  assert.equal(keys('3×+3'), '3+3')
  assert.equal(keys('3×3'), '3×3')
  assert.equal(keys('24+5−1'), '24+5−1')
})

test('没有了 is 0, not empty', () => {
  assert.equal(press('12', 'none'), '0')
  assert.equal(calcQty(press('', 'none')), 0)
})

test('worked out: 3×3 = 9, 24+5 = 29, 2000+500 = 2500', () => {
  assert.ok(hasOp('3×3') && hasOp('2+0.5') && !hasOp('93') && !hasOp('0'))
  assert.equal(calcQty(keys('3×3')), 9)
  assert.equal(calcQty(keys('24+5')), 29)
  assert.equal(calcQty(keys('2000+500')), 2500)
  assert.equal(calcQty(keys('10−1.5')), 8.5)
  assert.equal(calcQty(keys('1−3')), null)
})

// 下一个 sends the row in hand before moving on; on a slow line the digits
// pressed meanwhile went into that row (2026-12-24). The presses now go one
// after another: they wait for 下一个 and land in the row moved to.
test('presses after a slow 下一个 wait for it and keep their order', async () => {
  const rows = { 杯子: '', 生珍珠: '' }
  let at = '杯子'
  let answer
  const tap = inOrder(k => {
    if (k !== 'next') { rows[at] += k; return }
    // the row's answer comes when the test says so, then the next row is in hand
    return new Promise(r => { answer = r }).then(() => { at = '生珍珠' })
  })
  // each tap a click of its own: with nothing before it a digit goes in at once
  for (const k of '120') {
    const done = tap(k)
    assert.ok(rows.杯子.endsWith(k), 'in the box before the next tap')
    await done
  }
  assert.equal(rows.杯子, '120')
  const all = [tap('next'), ...[...'2000+500'].map(k => tap(k))]
  await new Promise(r => setTimeout(r, 20))
  assert.equal(rows.杯子, '120', 'nothing more into the row being sent')
  assert.equal(rows.生珍珠, '')
  answer()
  await Promise.all(all)
  assert.equal(rows.杯子, '120')
  assert.equal(rows.生珍珠, '2000+500', 'in their order into the row moved to')
  tap('9')
  assert.equal(rows.生珍珠, '2000+5009', 'and at once again once nothing waits')
})

test('a press that fails does not stop the ones after it', async () => {
  const got = []
  const was = console.error
  console.error = () => {}
  try {
    const tap = inOrder(async k => { if (k === 'x') throw new Error('x'); got.push(k) })
    await Promise.all([tap('1'), tap('x'), tap('2')])
  } finally { console.error = was }
  assert.deepEqual(got, ['1', '2'])
})

// The count page's keypad on a slow line, as CountRun.vue drives it: rows, the
// box in hand, 下一个 (n) and 没有了 (z) waiting for the row's answer.
function slowPad(...names) {
  const box = Object.fromEntries(names.map(n => [n, '']))
  const p = { box, at: names[0], busy: false, sent: [], answer: null, stay: false }
  const go = async () => {
    p.sent.push(p.at)
    await new Promise(r => { p.answer = r })
    if (p.stay) return false
    p.at = names[names.indexOf(p.at) + 1]
  }
  p.tap = inOrder(k => {
    if (k === 'n') return go()
    if (k === 'z') { box[p.at] = '0'; return go() }
    box[p.at] = press(box[p.at], k)
  }, k => k === 'n' || k === 'z', on => { p.busy = on }, (last, k) => last === 'n' && k === 'z')
  return p
}
const tick = () => new Promise(r => setTimeout(r, 0))

test('R12 F05a+F05b-1: 没有了 pressed twice on a slow line is one 0, not one for the next row too', async () => {
  const p = slowPad('A', 'B', 'C')
  const done = [p.tap('z'), p.tap('z')]
  assert.equal(p.busy, true, 'the page can show that it is at it')
  await tick()
  p.answer()
  await Promise.all(done)
  assert.deepEqual([p.box, p.at, p.busy], [{ A: '0', B: '', C: '' }, 'B', false])
  // the same of 下一个 twice, and of 下一个 after 没有了 (which went on already);
  // 没有了 after 下一个 is of the next row: the test below
  for (const [a, b] of ['nn', 'zn']) {
    const q = slowPad('A', 'B', 'C')
    const all = [q.tap(a), q.tap(b)]
    await tick(); q.answer(); await Promise.all(all)
    assert.equal(q.at, 'B', a + b)
    assert.equal(q.box.B, '', a + b)
  }
})

test('R12 F05a+F05b-1: with a number typed for the next row in between, the second one is of that row', async () => {
  const p = slowPad('A', 'B', 'C')
  const all = ['n', '5', 'n', '3'].map(k => p.tap(k))
  await tick(); p.answer(); await tick(); await tick(); p.answer()
  await Promise.all(all)
  assert.deepEqual([p.box, p.sent], [{ A: '', B: '5', C: '3' }, ['A', 'B']])
})

test('R12 F05a+F05b-3: what waited is handed over when the person goes to another box, and nothing comes after it', async () => {
  const p = slowPad('A', 'B', 'C')
  p.tap('n'); p.tap('1'); p.tap('2')
  assert.deepEqual(p.tap.take(), ['1', '2'])
  p.answer()
  await p.tap.idle()
  assert.equal(p.box.B, '', 'taken off the line')
  await p.tap('7')
  assert.equal(p.box.B, '7')
})

test('R12: a row that does not leave (its sum does not work out) drops what was typed for the next one', async () => {
  const p = slowPad('A', 'B')
  p.stay = true
  const all = ['4', 'n', '5'].map(k => p.tap(k))
  await tick(); p.answer(); await Promise.all(all)
  assert.deepEqual([p.box, p.at], [{ A: '4', B: '' }, 'A'])
})

// brian 2026-12-28: "that one is done, there is none of the next one"
test('R13 F05a+F05b-4: 没有了 right after 下一个 is 0 for the row moved to, and the number after it is of the row after that', async () => {
  const p = slowPad('A', 'B', 'C', 'D')
  const all = ['4', 'n', 'z', 'z', '6'].map(k => p.tap(k))
  await tick(); p.answer(); await tick(); await tick(); p.answer()
  await Promise.all(all)
  // the second 没有了 is a second tap of the first, as before
  assert.deepEqual([p.box, p.at, p.sent], [{ A: '4', B: '0', C: '6', D: '' }, 'C', ['A', 'B']])
})
