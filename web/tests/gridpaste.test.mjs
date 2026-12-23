// node --test tests/gridpaste.test.mjs: rows pasted into the grid
import test from 'node:test'
import assert from 'node:assert/strict'
import { PASTE_MAX, cutPaste, fillRows, parsePaste, manyCells } from '../src/gridPaste.ts'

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

// review 5b80f72 F05b-13: the unit written with the quantity stays when the
// 单位 cell of the row is blank
test('3箱 under a head row with the unit cell blank keeps 箱', () => {
  assert.deepEqual(rows('名称\t数量\t单位\n牛奶\t3箱\t\n糖\t2\t袋\n茶\t5包\t盒\n'), ['牛奶|3|箱||', '糖|2|袋||', '茶|5|盒||'])
  // the unit column before the quantity: the same
  assert.deepEqual(rows('名称\t单位\t数量\n牛奶\t\t3箱\n茶\t盒\t5包\n'), ['牛奶|3|箱||', '茶|5|盒||'])
})

// review 5b80f72 F05b-6: nothing is cut without a word
test('more rows than are read at a time: the first so many, and how many were left', () => {
  const text = Array.from({ length: 230 }, (_, i) => `货${i + 1}\t1`).join('\n')
  const all = parsePaste(text)
  assert.equal(all.length, 230)
  const { rows: first, cut } = cutPaste(all)
  // the server's pasteRowsMax (review 21f1e0c F05a+F05b-9: the page cut at 100 and the server took 200)
  assert.equal(PASTE_MAX, 200)
  assert.equal(first.length, 200)
  assert.equal(cut, 30)
  assert.equal(first[199].name, '货200')
  assert.deepEqual(cutPaste(all.slice(0, 20)), { rows: all.slice(0, 20), cut: 0 })
})

test('a list put into a document that fills up: how many were left out', () => {
  // a write-off holds 20 rows, 1 is free and 19 more can be added: of 30 pasted, 10 are left out
  const doc = { rows: 1, max: 20, free: 1 }
  const put = () => {
    if (doc.free > 0) { doc.free--; return true }
    if (doc.rows >= doc.max) return false
    doc.rows++
    return true
  }
  assert.equal(fillRows(Array.from({ length: 30 }, (_, i) => i), put), 10)
  assert.equal(doc.rows, 20)
  assert.equal(fillRows([1, 2, 3], () => true), 0)
  assert.equal(fillRows([], () => false), 0)
})
