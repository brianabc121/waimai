// Run with: node --test tests/unitsplit.test.mjs
// The unit typed into an address as one line (docs/ADDRESS_UNIT_DESIGN.md section 4).
import test from 'node:test'
import assert from 'node:assert/strict'
import { inStreet, splitUnit } from '../src/unitSplit.ts'

const at = { places: ['Makati', 'Metro Manila'] }
const split = (s, o = at) => { const r = splitUnit(s, o); return r && [r.address, r.unit] }

test('brian\'s two ways of writing it', () => {
  assert.deepEqual(split('4001 trump tower makati'), ['trump tower makati', '4001'])
  assert.deepEqual(split('makati Trump tower 4001'), ['makati Trump tower', '4001'])
})

test('where the unit is, for the mark over the box', () => {
  const r = splitUnit('makati Trump tower 4001', at)
  assert.equal(r.from, 19); assert.equal(r.to, 23)
  assert.equal(splitUnit('4001 trump tower makati', at).from, 0)
})

test('the units of section 4', () => {
  assert.deepEqual(split('trump tower 4001 makati'), ['trump tower makati', '4001'])
  assert.deepEqual(split('4001A Trump Tower'), ['Trump Tower', '4001A'])
  assert.deepEqual(split('40-01 Trump Tower'), ['Trump Tower', '40-01'])
  assert.deepEqual(split('#4001 trump tower'), ['trump tower', '#4001'])
  assert.deepEqual(split('Unit 4001 Trump Tower'), ['Trump Tower', 'Unit 4001'])
  assert.deepEqual(split('40F trump tower'), ['trump tower', '40F'])
  assert.deepEqual(split('trump tower 40/F'), ['trump tower', '40/F'])
  assert.deepEqual(split('川普大厦 40楼4001室'), ['川普大厦', '40楼4001室'])
  assert.deepEqual(split('Avida Tower 2 2905'), ['Avida Tower 2', '2905'])
  assert.deepEqual(split('Asten Residences Tower 2, 12楼1203室'), ['Asten Residences Tower 2', '12楼1203室'])
  assert.deepEqual(split('40F 4001 trump tower'), ['trump tower', '40F 4001'], 'pieces side by side are one unit')
})

test('what stays in the address', () => {
  for (const s of ['Avida Tower 2', 'Tower B', 'Phase 3', '6750 Ayala Ave', '#12 Jupiter St', '88 Kalayaan Avenue',
    'Salcedo Village Makati 1227', 'Brgy 123', 'Purok 4', 'Zone 5', 'Sitio 2', 'Blk 5 Lot 12', 'Km 21', '4001', '0917 555 0123',
    'near 7-11 Kalayaan', 'Yakal Garden Suites, 45 Yakal St',
    'Century City, Kalayaan Ave, Poblacion, Makati, 1210 Metro Manila, Philippines']) {
    assert.equal(splitUnit(s, at), null, s)
  }
})

test('one only, the first; Chinese, capitals, spaces, full-width digits', () => {
  assert.deepEqual(split('4001 trump tower 4002'), ['trump tower 4002', '4001'])
  assert.deepEqual(split('  4001   TRUMP   tower  '), ['TRUMP tower', '4001'])
  assert.deepEqual(split('４００１ trump tower'), ['trump tower', '4001'])
  assert.deepEqual(split('5栋2单元801室 阳光花园'), ['阳光花园', '5栋2单元801室'])
})

test('a unit said not to be one; a unit kept in front of a place chosen', () => {
  assert.equal(splitUnit('4001 trump tower', { skip: ['4001'] }), null)
  assert.deepEqual(split('40F trump tower 4002', { skip: ['40f'] }), ['40F trump tower', '4002'])
  const r = splitUnit('12 Jupiter St, Bel-Air', { keep: '12' })
  assert.deepEqual([r.address, r.unit, r.from, r.to], ['Jupiter St, Bel-Air', '12', 0, 2])
  assert.equal(splitUnit('12 Jupiter St', { keep: '12', skip: ['12'] }), null)
})

test('the street\'s own number is not a unit', () => {
  assert.equal(inStreet('6750', '6750 Ayala Avenue, Makati'), true)
  assert.equal(inStreet('4001', 'Trump Tower Manila, Century City, Kalayaan Ave, Makati'), false)
  assert.equal(inStreet('#12', '12 Jupiter St'), true)
})
