// Run with: node --test tests/paste.test.mjs
// The parts of a pasted message shown in colour, and the kinds said of them
// (docs/ADDRESS_PASTE_DESIGN.md 5.2). The reading itself is the server's.
import test from 'node:test'
import assert from 'node:assert/strict'
import { changedFields, cutText, filled, noteWith, nothing, partKind, parts, pointOf, retype, unsure } from '../src/paste.ts'

const text = '收货人：林美玲\n手机号码：0917 555 0123\n详细地址：Asten Residences Tower 2, Unit 1203\n备注：到楼下打电话'
const at = (s) => { const i = text.indexOf(s); return [i, i + s.length] }
const field = (s, sure = true) => ({ v: s, at: [at(s)], sure, by: 'rule' })
const result = {
  fields: {
    name: field('林美玲'), phone: { v: '+639175550123', at: [at('0917 555 0123')], sure: true, by: 'rule' },
    address: { v: 'Asten Residences Tower 2', at: [at('Asten Residences Tower 2, Unit 1203')], sure: true, by: 'rule' },
    building: null, unit: field('Unit 1203'), note: field('到楼下打电话', false), point: null,
  },
  alt: null, unused: null, places: null, member: null, cut: false, n: text.length,
}

test('the text is cut into runs of one kind, every letter in one of them', () => {
  const p = parts(text, result)
  assert.equal(p.map(x => x.s).join(''), text)
  const of = (k) => p.filter(x => x.kind === k).map(x => x.s)
  assert.deepEqual(of('name'), ['林美玲'])
  assert.deepEqual(of('phone'), ['0917 555 0123'])
  // the unit inside the address shows as the unit, the address around it as the address
  assert.deepEqual(of('address'), ['Asten Residences Tower 2, '])
  assert.deepEqual(of('unit'), ['Unit 1203'])
  assert.deepEqual(of('note'), ['到楼下打电话'])
  // the labels are nothing of their own
  assert.ok(p.some(x => x.kind === '' && x.s.includes('收货人：')))
  // what the rules are not sure of says so
  assert.equal(p.find(x => x.kind === 'note').unsure, true)
  assert.equal(p.find(x => x.kind === 'name').unsure, undefined)
})

test('what was used for nothing and what the customer said is nothing show as such', () => {
  const t2 = 'Hi po! Kuya Ben 09175550123'
  const r = { ...result, fields: { ...result.fields, name: { v: 'Kuya Ben', at: [[7, 15]], sure: false, by: 'rule' }, phone: { v: '+639175550123', at: [[16, 27]], sure: true, by: 'rule' }, address: null, unit: null, note: null },
    unused: [[0, 6]] }
  const p = parts(t2, r)
  assert.deepEqual(p.map(x => [x.s, x.kind]), [['Hi po!', 'unused'], [' ', ''], ['Kuya Ben', 'name'], [' ', ''], ['09175550123', 'phone']])
  const q = parts(t2, r, [{ at: [0, 6], kind: 'none' }])
  assert.equal(q[0].kind, 'none')
})

test('a second number and a map link are painted', () => {
  const t3 = '0917 555 0123 / 0998 210 4567 https://maps.app.goo.gl/abc'
  const r = { ...result, fields: { ...result.fields, name: null, address: null, unit: null, note: null, phone: { v: '+639175550123', at: [[0, 13]], sure: true, by: 'rule' },
    point: { lat: 14.5, lng: 121, link: true, at: [[30, 57]] } }, alt: [{ v: '+639982104567', at: [[16, 29]], sure: true, by: 'rule' }] }
  const p = parts(t3, r)
  assert.deepEqual(p.filter(x => x.kind).map(x => [x.s, x.kind]), [['0917 555 0123', 'phone'], ['0998 210 4567', 'alt'], ['https://maps.app.goo.gl/abc', 'point']])
  assert.equal(partKind(p.find(x => x.kind === 'alt')), 'phone')
  assert.equal(partKind(p.find(x => x.kind === 'point')), 'address')
  assert.deepEqual(pointOf(r), [14.5, 121])
  assert.equal(pointOf({ ...r, fields: { ...r.fields, point: { ...r.fields.point, failed: true } } }), null)
  assert.equal(noteWith(r, '备用电话'), '备用电话 +639982104567')
  assert.equal(noteWith({ ...r, fields: { ...r.fields, note: { v: '到了打电话' } } }, '备用电话'), '到了打电话；备用电话 +639982104567')
})

test('saying a part is something: trimmed, the newest word wins, saying what it is takes it back', () => {
  let k = retype([], text, [3, 8], 'note')
  assert.deepEqual(k, [{ at: [4, 7], kind: 'note' }])
  // a word over it replaces it; one beside it stays
  k = retype([...k, { at: [20, 25], kind: 'unit' }], text, [4, 7], 'none')
  assert.deepEqual(k, [{ at: [20, 25], kind: 'unit' }, { at: [4, 7], kind: 'none' }])
  // the part is already what it is said to be: only what was said of it goes
  assert.deepEqual(retype(k, text, [4, 7], 'name', true), [{ at: [20, 25], kind: 'unit' }])
  // only spaces: nothing to say
  assert.deepEqual(retype([], 'a  b', [1, 3], 'note'), [])
})

test('what was found, what is not sure, and nothing at all', () => {
  assert.deepEqual(filled(result), ['name', 'phone', 'unit', 'note'])
  assert.deepEqual([...unsure(result)], ['note'])
  assert.equal(nothing(result), false)
  const none = { ...result, fields: { name: null, phone: null, address: null, building: null, unit: null, note: null, point: null } }
  assert.equal(nothing(none), true)
  assert.equal(nothing({ ...none, fields: { ...none.fields, point: { lat: 1, lng: 2, at: null } } }), false)
})

// docs/ADDRESS_PASTE_DESIGN.md section 9: which fields were changed by hand
// before saving (their names only go to the server)
test('changedFields', () => {
  const pasted = { name: 'Lisa', phone: '+639175550123', unit: 'Unit 5', note: '' }
  assert.deepEqual(changedFields(pasted, { name: 'Lisa', phone: '+639175550123', unit: 'unit  5', note: '' }, ['name', 'phone', 'unit', 'note']), [])
  assert.deepEqual(changedFields(pasted, { name: 'Lisa Tan', phone: '+639175550123', unit: 'Unit 5', note: 'gate 2' }, ['name', 'phone', 'unit', 'note']), ['name', 'note'])
  // found nothing, typed in: changed too
  assert.deepEqual(changedFields({ name: '' }, { name: 'Joy' }, ['name']), ['name'])
})

// review 5b80f72 F02-41: an emoji is two UTF-16 units; neither a cut to
// length nor a run of one kind leaves half of one.
test('an emoji is never cut in two', () => {
  assert.equal(cutText('ab😀', 3), 'ab')
  assert.equal(cutText('ab😀', 4), 'ab😀')
  assert.equal(cutText('abc', 2), 'ab')
  const s = 'x😀y'
  // the kind changes between the emoji's two halves: the run keeps both
  const r = { fields: { name: { v: 'x', at: [[0, 2]], sure: true, by: 'rule' } }, alt: null, unused: null, places: null, member: null, cut: false, n: s.length }
  const ps = parts(s, r)
  assert.equal(ps.map(p => p.s).join(''), s)
  for (const p of ps) assert.ok(!/[\uD800-\uDBFF]$/.test(p.s) && !/^[\uDC00-\uDFFF]/.test(p.s), JSON.stringify(ps))
})
