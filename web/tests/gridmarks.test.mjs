// Run with: node --test tests/gridmarks.test.mjs
// The marks of a grid's cells left with a sum that makes no number
// (src/gridMarks.ts; review 21f1e0c F05a+F05b-2).
import test from 'node:test'
import assert from 'node:assert/strict'
import { firstMark, markKey, rowNamer, staleMarks } from '../src/gridMarks.ts'

const mark = (marks, row, col, text) => marks.set(markKey(row, col), { row, col, text })

test('a row keeps its name wherever it stands', () => {
  const name = rowNamer()
  const a = {}, b = {}
  const na = name(a), nb = name(b)
  assert.notEqual(na, nb)
  assert.equal(name(a), na)
  // another list of the same rows, in another order
  assert.deepEqual([b, a].map(name), [nb, na])
})

test('a mark stays through rows added, moved and the list taken anew', () => {
  const name = rowNamer()
  const milk = {}, tea = {}
  const marks = new Map()
  mark(marks, name(milk), 'qty', '3×')
  const cols = ['item', 'qty', 'price']
  // a row added at the bottom (Enter on the last row): the mark is where it was
  const more = {}
  assert.deepEqual(staleMarks(marks, [milk, tea, more].map(name), cols), [])
  assert.deepEqual(firstMark(marks, [milk, tea, more].map(name), cols), { r: 0, c: 1 })
  // the row moved down one: the mark goes with it
  assert.deepEqual(firstMark(marks, [tea, milk, more].map(name), cols), { r: 1, c: 1 })
  // the row taken out: its mark goes, and nothing holds the page back
  assert.deepEqual(staleMarks(marks, [tea, more].map(name), cols), [markKey(name(milk), 'qty')])
  assert.equal(firstMark(marks, [tea, more].map(name), cols), null)
  // its column put away: the same
  assert.deepEqual(staleMarks(marks, [milk, tea].map(name), ['item', 'price']), [markKey(name(milk), 'qty')])
})

test('rows a page names itself keep their marks when made anew', () => {
  // a count's rows are new objects each time a row is saved: named by what they are
  const marks = new Map()
  mark(marks, 'k12:0', 'counted', '2+')
  assert.deepEqual(staleMarks(marks, ['k11:0', 'k12:0'], ['counted']), [])
  assert.deepEqual(firstMark(marks, ['k11:0', 'k12:0'], ['counted']), { r: 1, c: 0 })
})

test('the first marked cell is the topmost, then the leftmost', () => {
  const marks = new Map()
  mark(marks, 'o3', 'price', 'x')
  mark(marks, 'o2', 'price', 'x')
  mark(marks, 'o2', 'qty', 'x')
  assert.deepEqual(firstMark(marks, ['o1', 'o2', 'o3'], ['item', 'qty', 'price']), { r: 1, c: 1 })
})
