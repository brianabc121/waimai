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
  assert.equal(keys('1.5+.5'), '1.5+.5')
  assert.equal(press('120', 'back'), '12')
  assert.equal(press('', 'back'), '')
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
