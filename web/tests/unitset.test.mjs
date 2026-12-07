// Run with: node --test tests/unitset.test.mjs
// brian's test sets (2026-12-07, docs/ADDRESS_UNIT_DESIGN.md sections 16, 18 and 19): 1400
// addresses in seven languages, 200 each, a second round of 7000, 1000 each in 40 ways
// of writing them, and a third of 14000, 2000 each (kept gzipped), with the part that places
// it (Location) and the unit with what the rider is told (Details, in two places in some).
// Every one is to come out as the set says, word for word: the unit, and the address left
// without it, its parts joined again with no separator left over ("杭州市拱墅区 : : 松雪街41号"
// went into the address book). Only the forms of letters and digits (NFKC: "５２０" is
// "520") and the spaces are not compared. A building of a compound ("5棟", "Tower D", "مبنى B") is part
// of the address, not the unit (section 20, 2026-12-07): 4590 of them were moved from Details
// into Location, where they are written (Chinese after the house number), the rest as the set had it.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { gunzipSync } from 'node:zlib'
import { splitUnit } from '../src/unitSplit.ts'

const rows = JSON.parse(readFileSync(new URL('./fixtures/address-units-7lang.json', import.meta.url), 'utf8'))
const gz = f => JSON.parse(gunzipSync(readFileSync(new URL(`./fixtures/${f}`, import.meta.url))).toString('utf8'))
const round2 = gz('address-units-7lang-r2.json.gz'), round3 = gz('address-units-7lang-r3.json.gz')
// the store's country for each language's addresses
const COUNTRY = { zh: 'CN', en: 'US', th: 'TH', fr: 'FR', ar: 'AE', my: 'MM', km: 'KH' }
const norm = s => s.normalize('NFKC').replace(/\u200b/g, '').replace(/\s+/g, ' ').trim()

test('the sets have 200, 1000 and 2000 addresses in each of seven languages', () => {
  for (const lang of Object.keys(COUNTRY)) {
    assert.equal(rows.filter(r => r[0] === lang).length, 200, lang)
    assert.equal(round2.filter(r => r[0] === lang).length, 1000, lang)
    assert.equal(round3.filter(r => r[0] === lang).length, 2000, lang)
  }
})

for (const [name, set] of [['brian\'s test set', rows], ['round 2', round2], ['round 3', round3]]) for (const lang of Object.keys(COUNTRY)) {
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
