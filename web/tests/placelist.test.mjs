// Run with: node --test tests/placelist.test.mjs
// The lists on the map of a new address (docs/ADDRESS_PICK_DESIGN.md 5.2, 6.3).
import test from 'node:test'
import assert from 'node:assert/strict'
import { around, chooseFirst, far, marks, samePlace, searched } from '../src/placeList.ts'

const ours = (label, m, extra = {}) => ({ label, distance_m: m, own: true, ...extra })
const google = (label, m, id) => ({ label, distance_m: m, id })

test('ours first; Google only makes up five', () => {
  const book = [ours('Asten Tower 2', 60), ours('Asten Tower 1', 90), ours('Yakal Garden', 200)]
  const g = [google('Asten Tower 2', 61, 'g1'), google('7-Eleven Yakal', 30, 'g2'), google('Shell', 80, 'g3'), google('Jollibee', 120, 'g4')]
  assert.deepEqual(around(book, g).map(p => p.label), ['Asten Tower 2', 'Asten Tower 1', 'Yakal Garden', '7-Eleven Yakal', 'Shell'])
  // five of ours: no Google at all
  const five = [1, 2, 3, 4, 5].map(i => ours('T' + i, i * 10))
  assert.deepEqual(around(five, g).map(p => p.label), ['T1', 'T2', 'T3', 'T4', 'T5'])
  // at most twelve
  assert.equal(around([...Array(20)].map((_, i) => ours('P' + i, i)), []).length, 12)
})

test('a place picked in the search comes first and is not listed twice', () => {
  const kept = { label: 'Asten Tower 1', detail: 'Yakal St', id: 'g9' }
  const list = around([ours('Asten Tower 2', 60), ours('asten tower 1', 90)], [], kept)
  assert.deepEqual(list.map(p => p.label), ['Asten Tower 1', 'Asten Tower 2'])
  assert.equal(chooseFirst(list, kept), list[0])
})

test('the nearest within 150 m is chosen by itself, else none', () => {
  const list = [ours('A', 200), ours('B', 120), google('C', 40, 'c')]
  assert.equal(chooseFirst(list).label, 'C')
  assert.equal(chooseFirst([ours('A', 200), ours('B', 151)]), null)
  assert.equal(chooseFirst([{ label: 'no distance' }]), null)
})

test('one place by Google id or by name', () => {
  assert.ok(samePlace({ label: 'X', id: 'p1' }, { label: 'Y', id: 'p1' }))
  assert.ok(samePlace({ label: 'Ayala Tower One' }, { label: 'ayala  tower-one' }))
  assert.ok(!samePlace({ label: '' }, { label: '' }))
  assert.ok(!samePlace({ label: 'A', id: 'p1' }, { label: 'B', id: 'p2' }))
})

test('the search page: ours, then what Google adds', () => {
  const r = searched([ours('Asten Residences', 800, { id: 'p1' })], [google('Asten Residences', 0, 'p1'), google('Asten Hotel', 0, 'p2')])
  assert.deepEqual(r.list.map(p => p.label), ['Asten Residences', 'Asten Hotel'])
  assert.equal(r.more, 1)
})

test('typed words are marked wherever they appear, in any case', () => {
  assert.deepEqual(marks('Asten Residences', 'asten'), [{ s: 'Asten', on: true }, { s: ' Residences', on: false }])
  assert.deepEqual(marks('Tower 2 Tower', 'tower 2').filter(p => p.on).map(p => p.s), ['Tower', '2', 'Tower'])
  assert.deepEqual(marks('abc', ''), [{ s: 'abc', on: false }])
})

test('how far: metres, then kilometres', () => {
  assert.deepEqual(far(60), { n: '60', km: false })
  assert.deepEqual(far(999.4), { n: '999', km: false })
  assert.deepEqual(far(1260), { n: '1.3', km: true })
})
