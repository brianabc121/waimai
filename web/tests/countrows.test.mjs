// Run with: node --test tests/countrows.test.mjs
// 营业中盘点 (docs/INVENTORY_DESIGN.md 27.18): a stock item kept in several
// places is a row in each; rows place by place; a code scanned goes to the
// place in hand; what was written with no network is sent with how long ago.
import test from 'node:test'
import assert from 'node:assert/strict'
import { agoOf, countRows, keyOf, otherPlaces, parseKey, scanRow, walkRows } from '../src/countRows.ts'

const milk = {
  stock_item_id: 7, place: '吧台冰箱', place_id: 1, qty: null, typed: '', parts: [
    { place_id: 1, place: '吧台冰箱', qty: 1000000, typed: '1000 ml' },
    { place_id: 2, place: '后仓', qty: null, typed: '' }],
}
const tea = { stock_item_id: 3, place: '吧台冰箱', place_id: 1, qty: 900000, typed: '900 g' }
const sugar = { stock_item_id: 4, place: '后仓', place_id: 2, qty: null, typed: '' }

test('a row a line, a row a place of a line kept in several', () => {
  const rows = countRows([milk, tea, sugar])
  assert.deepEqual(rows.map(r => r.key), ['7:1', '7:2', '3', '4'])
  assert.equal(rows[0].qty, 1000000)
  assert.equal(rows[1].place, '后仓')
  assert.equal(rows[1].qty, null)
  assert.equal(rows[1].line, milk)
  assert.equal(rows[2].part, null)
  assert.deepEqual(parseKey('7:2'), { item: 7, part: 2 })
  assert.deepEqual(parseKey('3'), { item: 3, part: null })
  assert.equal(keyOf(7, 2), '7:2')
  assert.equal(keyOf(3, null), '3')
})

test('place by place, in the order of the places', () => {
  const rows = walkRows(countRows([milk, tea, sugar]), [{ place_id: 1 }, { place_id: 2 }])
  assert.deepEqual(rows.map(r => r.key), ['7:1', '3', '7:2', '4'])
  const back = walkRows(countRows([milk, tea, sugar]), [{ place_id: 2 }, { place_id: 1 }])
  assert.deepEqual(back.map(r => r.key), ['7:2', '4', '7:1', '3'])
})

test('a code scanned: the place in hand, else not written yet', () => {
  const rows = countRows([milk, tea])
  const written = r => r.qty != null
  assert.equal(scanRow(rows, 7, 2, written).key, '7:2')
  assert.equal(scanRow(rows, 7, null, written).key, '7:2')
  assert.equal(scanRow(rows, 3, 2, written).key, '3')
  assert.equal(scanRow(rows, 9, null, written), undefined)
})

test('the other places of a part', () => {
  const rows = countRows([milk, tea])
  assert.deepEqual(otherPlaces(rows[0]), [{ place: '后仓', qty: null }])
  assert.deepEqual(otherPlaces(rows[1]), [{ place: '吧台冰箱', qty: 1000000 }])
  assert.deepEqual(otherPlaces(rows[2]), [])
})

test('how long ago it was written', () => {
  assert.equal(agoOf(1000, 61000), 60000)
  assert.equal(agoOf(5000, 1000), 0)
  assert.equal(agoOf(undefined, 1000), undefined)
})
