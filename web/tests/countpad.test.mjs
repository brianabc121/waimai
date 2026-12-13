// Run with: node --test tests/countpad.test.mjs
// The count's keypad (docs/INVENTORY_FORM_DESIGN.md §9, Q9): what each key
// does to the box, worked out as the grid works out a cell.
import test from 'node:test'
import assert from 'node:assert/strict'
import { press, hasOp } from '../src/countPad.ts'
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
