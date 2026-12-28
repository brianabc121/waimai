// Run with: node --test tests/ratenumber.test.mjs
// The rates pages' numbers (docs/EXCHANGE_RATE_DESIGN.md §9, §15): how many
// decimals, and what was typed in the converter (review bea0966 F28-10, -14, -25).
import test from 'node:test'
import assert from 'node:assert/strict'
import { places, readNumber } from '../src/rateNumber.ts'

test('places: n figures, counted after rounding', () => {
  const as = (v, n) => v.toFixed(places(v, n))
  assert.equal(as(9.58862, 5), '9.5886')
  assert.equal(as(64.1684, 5), '64.168')
  assert.equal(as(26050.4, 5), '26050')
  assert.equal(as(9.99996, 5), '10.000')
  assert.equal(as(99.996, 4), '100.0')
  assert.equal(as(0.0003837, 4), '0.0003837')
  assert.equal(as(1234567, 4), '1234567')
})

test('readNumber: the keyboard follows the phone, not the page', () => {
  // vi, fr, es write 1,5; the phone's keyboard may give 1.5
  assert.equal(readNumber('1.5', ','), 1.5)
  assert.equal(readNumber('1,5', '.'), 1.5)
  assert.equal(readNumber('1,50', '.'), 1.5)
  // three figures after one mark: the thousands of that language
  assert.equal(readNumber('1.500', ','), 1500)
  assert.equal(readNumber('1,500', '.'), 1500)
  assert.equal(readNumber('1,500', ','), 1.5)
  assert.equal(readNumber('1.500', '.'), 1.5)
  // that cannot be thousands
  assert.equal(readNumber('0.125', ','), 0.125)
  assert.equal(readNumber('1234.567', ','), 1234.567)
  // both marks: the last is the decimal one
  assert.equal(readNumber('1,000.5', ','), 1000.5)
  assert.equal(readNumber('1.000,5', '.'), 1000.5)
  assert.equal(readNumber('1,234,567', '.'), 1234567)
  assert.equal(readNumber('1 000,5', ','), 1000.5)
  assert.equal(readNumber('1\u202f000', ','), 1000)
})

test('readNumber: digits of the reader\'s own', () => {
  assert.equal(readNumber('၁၀၀', '.'), 100)
  assert.equal(readNumber('១២៣', '.'), 123)
  assert.equal(readNumber('١٢٫٥', '.'), 12.5)
  assert.equal(readNumber('๑๐', '.'), 10)
  assert.equal(readNumber('１００．５', '.'), 100.5)
})

test('readNumber: nothing, or no number', () => {
  for (const s of ['', ' ', '.', 'abc', '-5']) assert.ok(Number.isNaN(readNumber(s, '.')), s)
})
