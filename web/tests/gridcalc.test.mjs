// Run with: node --test tests/gridcalc.test.mjs
// A quantity typed in a grid cell (docs/INVENTORY_FORM_DESIGN.md §14.3).
import test from 'node:test'
import assert from 'node:assert/strict'
import { calcQty } from '../src/gridCalc.ts'

test('plain numbers', () => {
  assert.equal(calcQty('36'), 36)
  assert.equal(calcQty(' 2.5 '), 2.5)
  assert.equal(calcQty('.5'), 0.5)
  assert.equal(calcQty('0'), 0)
  assert.equal(calcQty('1.234'), 1.234)
})

test('sums and products', () => {
  assert.equal(calcQty('3×12'), 36)
  assert.equal(calcQty('3x12'), 36)
  assert.equal(calcQty('3*12+2'), 38)
  assert.equal(calcQty('2+0.5'), 2.5)
  assert.equal(calcQty('10-1.5'), 8.5)
  assert.equal(calcQty('10−1.5'), 8.5)
  assert.equal(calcQty('2×1.5×3'), 9)
  assert.equal(calcQty('0.1+0.2'), 0.3)
  assert.equal(calcQty('1.333×3'), 3.999)
})

test('not a quantity', () => {
  for (const s of ['', ' ', 'abc', '3×', '+', '1..2', '1.2345', '2-3', '3/4', '1,5', '×2']) assert.equal(calcQty(s), null, s)
})
