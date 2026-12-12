// node --test tests/gridpaste.test.mjs: rows pasted into the grid
import test from 'node:test'
import assert from 'node:assert/strict'
import { parsePaste, manyCells } from '../src/gridPaste.ts'

const rows = (text) => parsePaste(text).map(r => [r.name, r.qty, r.unit, r.price, r.amount].join('|'))

test('Excel rows with a head row, by the heads', () => {
  const text = '编号\t品名\t数量\t单位\t单价\t金额\r\nR001\t芋圆粉\t3\t袋\t₱115.00\t345\r\n\t椰果\t2.5\t罐\t20\t50\r\n'
  assert.deepEqual(rows(text), ['R001|3|袋|115.00|345', '椰果|2.5|罐|20|50'])
  assert.equal(parsePaste(text)[0].label, '芋圆粉')
})

test('rows without heads, by how the cells look', () => {
  assert.deepEqual(rows('芋圆粉\t3\t袋\t115\n纸杯\t100\n鲜奶\t12盒\t95\n'), ['芋圆粉|3|袋|115|', '纸杯|100|||', '鲜奶|12|盒|95|'])
  assert.deepEqual(rows('Coconut cream\t1,200\tml\t0.08\t96'), ['Coconut cream|1200|ml|0.08|96'])
})

test('a chat table without tabs is split at the spaces', () => {
  assert.deepEqual(rows('E2E 芋圆粉 3 袋 115\n椰果  2.5  罐\n吸管 2包'), ['E2E 芋圆粉|3|袋|115|', '椰果|2.5|罐||', '吸管|2|包||'])
})

test('one cell is not a paste for the grid; empty and nameless rows left out', () => {
  assert.equal(manyCells('115'), false)
  assert.equal(manyCells('115\t3'), true)
  assert.equal(manyCells('a\nb'), true)
  assert.deepEqual(rows('\n\n3\t4\n'), [])
})
