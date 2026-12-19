// The number checks of the pages give the same answers as the server's
// (internal/phone): both run internal/phone/testdata/cases.json
// (docs/PHONE_CHECK_DESIGN.md §13).
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { checkPhone, groupDigits, samplePhone, splitE164, mainCountry } from '../src/phone.ts'

const cases = JSON.parse(readFileSync(new URL('../../internal/phone/testdata/cases.json', import.meta.url), 'utf8'))

// what a case compares: the number only when it can be kept
function project(r) {
  const m = {}
  if (!r.error && r.e164) m.e164 = r.e164
  for (const k of ['ext', 'country', 'kind', 'error', 'warn', 'suggest', 'suggest_country']) if (r[k]) m[k] = r[k]
  if (r.need) m.need = r.need
  if (r.fixes?.length) m.fixes = r.fixes
  return m
}

test('the hand-written cases', () => {
  assert.ok(cases.core.length >= 40)
  for (const c of cases.core) {
    const got = project(checkPhone(c.in, c.region, c.use))
    const say = `${c.note}: ${JSON.stringify(c.in)} ${c.region} ${c.use} → ${JSON.stringify(got)}`
    assert.equal(got.error, c.want.error, say)
    assert.equal(got.warn, c.want.warn, say)
    for (const k in c.want) assert.deepEqual(got[k], c.want[k], say)
  }
})

test('27 countries, 30 ways each, as the server reads them', () => {
  assert.ok(cases.countries.length >= 27 * 30)
  for (const c of cases.countries) {
    assert.deepEqual(project(checkPhone(c.in, c.region, c.use)), c.want, `${c.note}: ${JSON.stringify(c.in)} ${c.region} ${c.use}`)
  }
})

test('the box groups the digits after the code the way the country writes them', () => {
  assert.equal(groupDigits('63', '9668029171'), '966 802 9171')
  assert.equal(groupDigits('86', '13812345678'), '138 1234 5678')
  assert.equal(groupDigits('65', '91234567'), '9123 4567')
  assert.equal(groupDigits('63', '966'), '966')
  assert.equal(groupDigits('63', ''), '')
})

test('a sample number for the empty box', () => {
  assert.equal(samplePhone('PH'), '905 123 4567')
  assert.match(samplePhone('CN'), /^1\d{2} \d{4} \d{4}$/)
  assert.equal(samplePhone('XX'), '')
})

test('a kept number splits into its code and the rest', () => {
  assert.deepEqual(splitE164('+639668029171'), { dial: '63', national: '9668029171', country: 'PH' })
  assert.deepEqual(splitE164('+8613812345678'), { dial: '86', national: '13812345678', country: 'CN' })
  assert.equal(splitE164('nonsense'), null)
  assert.equal(mainCountry('1'), 'US')
  assert.equal(mainCountry('44'), 'GB')
})
