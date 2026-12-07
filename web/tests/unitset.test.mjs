// Run with: node --test tests/unitset.test.mjs
// brian's test sets (2026-12-07, docs/ADDRESS_UNIT_DESIGN.md sections 16 and 18): 1400
// addresses in seven languages, 200 each, and a second round of 7000, 1000 each in 40 ways
// of writing them (kept gzipped), with the part that places it (Location) and the unit
// with what the rider is told (Details, in two places in some). Every one is to come out
// as the set says: the unit, and the address left without it. Separators between the
// parts left are not compared (the set joins them its own way).
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { gunzipSync } from 'node:zlib'
import { splitUnit } from '../src/unitSplit.ts'

const rows = JSON.parse(readFileSync(new URL('./fixtures/address-units-7lang.json', import.meta.url), 'utf8'))
const round2 = JSON.parse(gunzipSync(readFileSync(new URL('./fixtures/address-units-7lang-r2.json.gz', import.meta.url))).toString('utf8'))
// the store's country for each language's addresses
const COUNTRY = { zh: 'CN', en: 'US', th: 'TH', fr: 'FR', ar: 'AE', my: 'MM', km: 'KH' }
const norm = s => s.normalize('NFKC').toLowerCase().replace(/[\s\p{P}\p{S}]+/gu, '')

test('the sets have 200 and 1000 addresses in each of seven languages', () => {
  for (const lang of Object.keys(COUNTRY)) {
    assert.equal(rows.filter(r => r[0] === lang).length, 200, lang)
    assert.equal(round2.filter(r => r[0] === lang).length, 1000, lang)
  }
})

for (const [name, set] of [['brian\'s test set', rows], ['round 2', round2]]) for (const lang of Object.keys(COUNTRY)) {
  test(`${name}: ${lang}`, () => {
    const wrong = []
    for (const [, text, location, details] of set.filter(r => r[0] === lang)) {
      const r = splitUnit(text, { country: COUNTRY[lang] })
      const unit = r ? r.unit : '', address = r ? r.address : text
      if (norm(unit) !== norm(details) || norm(address) !== norm(location)) wrong.push({ text, unit, details, address, location })
    }
    assert.deepEqual(wrong, [])
  })
}
