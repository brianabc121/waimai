// Run with: node --test tests/unitset.test.mjs
// brian's test set (2026-12-07, docs/ADDRESS_UNIT_DESIGN.md section 16): 1400 addresses
// in seven languages, 200 each, with the part that places it (Location) and the unit
// with what the rider is told (Details). Every one is to come out as the set says:
// the unit, and the address left without it. Separators between the parts left are
// not compared (the set joins them its own way).
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { splitUnit } from '../src/unitSplit.ts'

const rows = JSON.parse(readFileSync(new URL('./fixtures/address-units-7lang.json', import.meta.url), 'utf8'))
// the store's country for each language's addresses
const COUNTRY = { zh: 'CN', en: 'US', th: 'TH', fr: 'FR', ar: 'AE', my: 'MM', km: 'KH' }
const norm = s => s.normalize('NFKC').toLowerCase().replace(/[\s\p{P}\p{S}]+/gu, '')

test('the set has 200 addresses in each of seven languages', () => {
  for (const lang of Object.keys(COUNTRY)) assert.equal(rows.filter(r => r[0] === lang).length, 200, lang)
})

for (const lang of Object.keys(COUNTRY)) {
  test(`brian's test set: ${lang}`, () => {
    const wrong = []
    for (const [, text, location, details] of rows.filter(r => r[0] === lang)) {
      const r = splitUnit(text, { country: COUNTRY[lang] })
      const unit = r ? r.unit : '', address = r ? r.address : text
      if (norm(unit) !== norm(details) || norm(address) !== norm(location)) wrong.push({ text, unit, details, address, location })
    }
    assert.deepEqual(wrong, [])
  })
}
