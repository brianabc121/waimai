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
  assert.equal(d.prettyPhone('+8613800138000'), '+86 13800138000')
  assert.equal(d.prettyPhone('hello'), 'hello')
})

test('countries have names in the language shown', () => {
  assert.equal(d.countryName('PH', 'en'), 'Philippines')
  assert.equal(d.countryName('CN', 'zh-CN'), '中国')
  for (const cc of d.COMMON) assert.ok(d.CODES[cc], cc)
})
