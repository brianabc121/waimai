// Run with: node --test tests/review_b11f.test.mjs
// The small pure parts of the fixes for the pages of review 5b80f72 batch 11
// (docs/DESIGN.md §30).
import test from 'node:test'
import assert from 'node:assert/strict'
import { fmtArea, parseLatLng } from '../src/geo.ts'
import { metresText } from '../src/metres.ts'
import { knownSecs } from '../src/mediaTime.ts'
import { goneStatus } from '../src/httpStatus.ts'

test('F11a-22, F11b-28, F12-18: just under a kilometre is 1.0 km', () => {
  assert.equal(metresText(996), '1.0 km')
  assert.equal(metresText(994), '990 m')
  assert.equal(metresText(1001), '1.0 km')
  assert.equal(metresText(3), '10 m')
  assert.equal(metresText(2549), '2.5 km')
})

test('F12-19: a small area keeps its tens or ones', () => {
  assert.equal(fmtArea(40), '40 m²')
  assert.equal(fmtArea(4), '4 m²')
  assert.equal(fmtArea(437), '440 m²')
  assert.equal(fmtArea(4370), '4400 m²')
  assert.equal(fmtArea(2.5e6), '2.5 km²')
})

test('F12-15: two small numbers with a space are not a point', () => {
  assert.equal(parseLatLng('12 34'), null)
  assert.equal(parseLatLng('3 7'), null)
  assert.deepEqual(parseLatLng('14.5547, 121.0244'), [14.5547, 121.0244])
  assert.deepEqual(parseLatLng('14.5547 121.0244'), [14.5547, 121.0244])
  assert.deepEqual(parseLatLng('14，121'), [14, 121])
  assert.deepEqual(parseLatLng('-33.86,151.2'), [-33.86, 151.2])
  assert.equal(parseLatLng('95.1, 10.2'), null)
})

test('F11a-10: a length the browser cannot tell is unknown, not too long', () => {
  assert.equal(knownSecs(Infinity), 0)
  assert.equal(knownSecs(NaN), 0)
  assert.equal(knownSecs(-1), 0)
  assert.equal(knownSecs(12.5), 12.5)
})

test('F11a-23: only "not there" is not found; a dropped line is trouble reading', () => {
  assert.equal(goneStatus(404, 'BRAND_UNKNOWN'), true)
  assert.equal(goneStatus(404), true)
  assert.equal(goneStatus(400, 'CITY_NOT_FOUND'), true)
  assert.equal(goneStatus(0, 'NETWORK'), false)
  assert.equal(goneStatus(500, 'INTERNAL'), false)
  assert.equal(goneStatus(429, 'RATE_LIMITED'), false)
})
