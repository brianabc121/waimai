// Run with: node --test tests/placelist.test.mjs
// The lists on the map of a new address (docs/ADDRESS_PICK_DESIGN.md 5.2, 6.3).
import test from 'node:test'
import assert from 'node:assert/strict'
import { around, chooseFirst, far, googleWhen, justCountry, marks, notOurs, samePlace, searched } from '../src/placeList.ts'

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

// The order desk's address box (docs/ADDRESS_BOOK_DESIGN.md section 12, brian 2027-01-02).
test('the desk asks Google by itself with few of ours, at the end of the list with enough', () => {
  assert.equal(googleWhen(0, '6789'), 'soon')
  assert.equal(googleWhen(4, '6789'), 'soon')
  assert.equal(googleWhen(5, '6789'), 'end')
  assert.equal(googleWhen(10, '6789'), 'end')
  // two letters are enough ("SM"), one is not, however few or many of ours there are
  assert.equal(googleWhen(0, ' SM '), 'soon')
  assert.equal(googleWhen(0, '太古'), 'soon')
  assert.equal(googleWhen(0, ' S '), 'no')
  assert.equal(googleWhen(6, 'S'), 'no')
  assert.equal(googleWhen(0, '   '), 'no')
})

test('a place of ours is not listed again under Google', () => {
  const tower = { label: 'Tower 6789', detail: 'Ayala Avenue, Makati City, Metro Manila, Philippines', id: 'p1' }
  const g = [
    { label: '6789 Ayala Avenue', detail: 'Makati City, Metro Manila', id: 'p0' },
    { label: 'Tower 6789', detail: 'Ayala Avenue, Makati City, Metro Manila', id: 'p1' },
  ]
  assert.deepEqual(notOurs([tower], g).map(p => p.id), ['p0'])
  // ours kept without Google's id (put on the map by hand): the same name on the same street
  assert.deepEqual(notOurs([{ ...tower, id: undefined }], g).map(p => p.id), ['p0'])
  assert.deepEqual(notOurs([], g), g)
})

test('another branch of a chain is another place, not a repeat', () => {
  const ours = { label: 'Jollibee', detail: 'Ayala Avenue, Makati City', id: 'j1' }
  const other = { label: 'Jollibee', detail: 'Taft Avenue, Pasay City', id: 'j2' }
  assert.deepEqual(notOurs([ours], [other]), [other])
  assert.deepEqual(notOurs([{ ...ours, id: undefined }], [other]), [other])
})

test('an answer that only knows the country is no address', () => {
  const ph = { formatted_address: 'Philippines', types: ['country', 'political'] }
  assert.ok(justCountry('6789', ph))
  assert.ok(justCountry('6789 tower', ph))
  // asked for by name, as on the map's search
  assert.ok(!justCountry('philippines', ph))
  assert.ok(!justCountry('6789', { formatted_address: '6789 Ayala Ave, Makati, Philippines', types: ['street_address'] }))
  assert.ok(!justCountry('6789', { formatted_address: 'Makati' }))
})
