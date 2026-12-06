// Run with: node --test tests/unitsplit.test.mjs
// The unit typed into an address as one line (docs/ADDRESS_UNIT_DESIGN.md section 4).
import test from 'node:test'
import assert from 'node:assert/strict'
import { inStreet, keptUnit, splitUnit, unitMarks } from '../src/unitSplit.ts'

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

// Section 14: Chinese floors and rooms, taken whole; the street's house number stays.
test('brian\'s Chinese address: the basement floor is one unit, 65号 stays', () => {
  assert.deepEqual(split('福原街65号地下室3楼'), ['福原街65号', '地下室3楼'])
  assert.deepEqual(split('福原街65号 地下室3楼'), ['福原街65号', '地下室3楼'])
  const r = splitUnit('福原街65号地下室3楼', at)
  assert.equal(r.from, 6); assert.equal(r.to, 11)
})

test('Chinese floors and rooms, whole', () => {
  const cases = [
    ['人民路12号3楼301', '人民路12号', '3楼301'],
    ['福原街65号3楼301室', '福原街65号', '3楼301室'],
    ['福原街65号3楼301号', '福原街65号', '3楼301号'],
    ['国贸大厦B1层', '国贸大厦', 'B1层'],
    ['国贸大厦B1楼', '国贸大厦', 'B1楼'],
    ['国贸大厦B1', '国贸大厦', 'B1'],
    ['福原街65号B3', '福原街65号', 'B3'],
    ['国贸大厦5F-2', '国贸大厦', '5F-2'],
    ['忠孝东路四段100号5F-2', '忠孝东路四段100号', '5F-2'],
    ['忠孝东路四段100号5楼之2', '忠孝东路四段100号', '5楼之2'],
    ['中山路88号A座1201', '中山路88号', 'A座1201'],
    ['万达广场3号楼1205', '万达广场', '3号楼1205'],
    ['中山路88号5栋2单元801', '中山路88号', '5栋2单元801'],
    ['阳光小区65号楼3单元502', '阳光小区', '65号楼3单元502'],
    ['福原街65号地下3层', '福原街65号', '地下3层'],
    ['福原街65号地下室', '福原街65号', '地下室'],
    ['福原街65号-1楼', '福原街65号', '-1楼'],
    // Chinese numerals, traditional characters
    ['福原街65号负一楼', '福原街65号', '负一楼'],
    ['福原街65号地下室三楼', '福原街65号', '地下室三楼'],
    ['福原街65号地下一层', '福原街65号', '地下一层'],
    ['福原街65號地下室3樓', '福原街65號', '地下室3樓'],
    ['忠孝东路四段100巷5弄3号2樓', '忠孝东路四段100巷5弄3号', '2樓'],
  ]
  for (const [s, address, unit] of cases) assert.deepEqual(split(s), [address, unit], s)
})

test('a Chinese street\'s house number is not a unit', () => {
  for (const s of ['福原街65号', '福原街 65号', '福原街 65', '人民路 128', '忠孝东路四段 100', '福原街 1065号', '65号 福原街',
    '福原街65号楼下', '鼓楼大街12号', 'Suites Garden']) {
    assert.equal(splitUnit(s, at), null, s)
  }
})

test('marks found twice are one', () => {
  assert.deepEqual(unitMarks('国贸大厦5F-2'), [{ at: 4, s: '5F-2' }])
  assert.deepEqual(unitMarks('40F trump tower'), [{ at: 0, s: '40F' }])
})

test('what stays in front of the place chosen', () => {
  const kept = (s, place) => keptUnit(s, splitUnit(s, at), place)
  assert.equal(kept('福原街65号地下室3楼', '福原街65号, 中正区'), '地下室3楼')
  // not known as a unit, typed after the house number, not said by the place: kept all the same
  assert.equal(kept('福原街65号后门二楼', '福原街65号, 中正区'), '后门二楼')
  assert.equal(kept('人民路12号国贸大厦', '人民路12号, 黄浦区'), '国贸大厦')
  assert.equal(kept('3楼 福原街65号后门', '福原街65号'), '3楼 后门')
  // what the place says is not kept twice
  assert.equal(kept('人民路12号国贸大厦3楼', '国贸大厦, 人民路12号'), '3楼')
  assert.equal(kept('福原街65号3楼, 中正区', '福原街65号, 中正区'), '3楼')
  assert.equal(kept('福原街65号', '福原街65号, 中正区'), '')
  // as before: the unit, unless it is the place's own number
  assert.equal(kept('4001 trump tower makati', 'Trump Tower Manila, Century City, Kalayaan Ave, Makati'), '4001')
  assert.equal(kept('6750 Ayala Ave', '6750 Ayala Avenue, Makati'), '')
})
