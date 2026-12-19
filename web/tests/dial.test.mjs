// Run with: node --test tests/dial.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import * as d from '../src/dial.ts'

test('the code follows the country, +63 where it is not known', () => {
  assert.equal(d.dialOf('PH'), '63')
  assert.equal(d.dialOf('sg'), '65')
  assert.equal(d.dialOf('US'), '1')
  assert.equal(d.dialOf(''), '63')
  assert.equal(d.dialOf(undefined), '63')
  assert.equal(d.dialOf('ZZ'), '63')
})

test('a saved number splits into its code and the rest', () => {
  assert.deepEqual(d.splitPhone('+639175550123'), { dial: '63', local: '9175550123' })
  assert.deepEqual(d.splitPhone('+8613800138000'), { dial: '86', local: '13800138000' })
  assert.deepEqual(d.splitPhone('+85291234567'), { dial: '852', local: '91234567' })
  assert.deepEqual(d.splitPhone('+12125550123'), { dial: '1', local: '2125550123' })
  assert.equal(d.splitPhone('09175550123'), null)
  assert.equal(d.splitPhone(''), null)
})

test('no code is the start of another, so the split is not ambiguous', () => {
  for (const a of d.DIALS) for (const b of d.DIALS) assert.ok(a === b || !b.startsWith(a), `${a} / ${b}`)
})

test('pretty', () => {
  assert.equal(d.prettyPhone('+639175550123'), '+63 917 555 0123')
  assert.equal(d.prettyPhone('+8613800138000'), '+86 138 0013 8000')
  assert.equal(d.prettyPhone('+6581234567'), '+65 8123 4567')
  assert.equal(d.prettyPhone('+447911123456'), '+44 7911 123456')
  assert.equal(d.prettyPhone('hello'), 'hello')
})

// docs/PHONE_CHECK_DESIGN.md §9: a store sees its own country's numbers as
// dialled there, the 0 in front where the country writes one
test('a number of the store\'s country as it is dialled there', () => {
  assert.equal(d.localPhone('+639668029171', 'PH'), '0966 802 9171')
  assert.equal(d.localPhone('+63281234567', 'PH'), '02 8123 4567')
  assert.equal(d.localPhone('+66812345678', 'TH'), '081 234 5678')
  assert.equal(d.localPhone('+8613800138000', 'CN'), '138 0013 8000')   // a Chinese mobile: no 0
  assert.equal(d.localPhone('+862112345678', 'CN'), '021 1234 5678')
  assert.equal(d.localPhone('+6581234567', 'SG'), '8123 4567')           // Singapore writes no 0
  assert.equal(d.localPhone('+8613800138000', 'PH'), '')                 // of another country
  assert.equal(d.localPhone('0917', 'PH'), '')
  assert.equal(d.phoneCountryOf('+8613800138000'), 'CN')
  assert.equal(d.phoneCountryOf('+12125550123'), 'US')
  assert.equal(d.telHref('+63 917 555 0123'), 'tel:+639175550123')
  assert.equal(d.waHref('+639175550123'), 'https://wa.me/639175550123')
})

test('countries have names in the language shown', () => {
  assert.equal(d.countryName('PH', 'en'), 'Philippines')
  assert.equal(d.countryName('CN', 'zh-CN'), '中国')
  for (const cc of d.COMMON) assert.ok(d.CODES[cc], cc)
})
