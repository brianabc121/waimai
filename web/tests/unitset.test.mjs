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
// A fourth round of 14000, 2000 each, came with its buildings in Location (section 21): it stays as
// written there, with its spaces, tabs, new lines, zero-width spaces, punctuation and brackets; where
// not to go ("请勿送到31栋", "Do not deliver to Building 32.") is the rider's note, its building too. The
// first three rounds' buildings were put where they are written in the same way (3100 rows).
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { gunzipSync } from 'node:zlib'
import { buildingIn, buildingKey, splitUnit } from '../src/unitSplit.ts'
import { golden, saved } from './unitgolden.mjs'

const rows = JSON.parse(readFileSync(new URL('./fixtures/address-units-7lang.json', import.meta.url), 'utf8'))
const gz = f => JSON.parse(gunzipSync(readFileSync(new URL(`./fixtures/${f}`, import.meta.url))).toString('utf8'))
const round2 = gz('address-units-7lang-r2.json.gz'), round3 = gz('address-units-7lang-r3.json.gz')
const round4 = gz('address-units-7lang-r4.json.gz')
// the store's country for each language's addresses
const COUNTRY = { zh: 'CN', en: 'US', th: 'TH', fr: 'FR', ar: 'AE', my: 'MM', km: 'KH' }
const norm = s => s.normalize('NFKC').replace(/\u200b/g, '').replace(/\s+/g, ' ').trim()

test('the sets have 200, 1000, 2000 and 2000 addresses in each of seven languages', () => {
  for (const lang of Object.keys(COUNTRY)) {
    assert.equal(rows.filter(r => r[0] === lang).length, 200, lang)
    assert.equal(round2.filter(r => r[0] === lang).length, 1000, lang)
    assert.equal(round3.filter(r => r[0] === lang).length, 2000, lang)
    assert.equal(round4.filter(r => r[0] === lang).length, 2000, lang)
  }
})

for (const [name, set] of [['brian\'s test set', rows], ['round 2', round2], ['round 3', round3], ['round 4', round4]]) for (const lang of Object.keys(COUNTRY)) {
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

// The address book keeps one entry a building (section 20): every building of round 4's Locations is
// found with its number ("22号塔楼", "Building E-23", "عمارة رقم 2", "တိုက်အမှတ် 5", "អគារលេខ 24"), 1850 in
// each language (100 have none, 50 a building with a name, "Aster House"); none is found in a unit, the
// one the rider is told to avoid neither. The back end finds the same (address_building_test.go).
test('round 4: the building of each address, none in the units', () => {
  for (const lang of Object.keys(COUNTRY)) {
    const set = round4.filter(r => r[0] === lang)
    const found = set.map(r => buildingIn(r[2])).filter(Boolean)
    assert.equal(found.length, 1850, lang)
    for (const b of found) assert.match(buildingKey(b.s), /^(?:[a-z](?:-?\d{1,4})?|\d{1,4}(?:\/\d{1,3})?)$/, b.s)
    assert.deepEqual(set.filter(r => buildingIn(r[3])).map(r => r[3]), [], lang)
  }
  assert.equal(buildingKey('Building E-23') === buildingKey('Building E-24'), false)
  assert.equal(buildingKey('Building 016'), buildingKey('16栋'))
})

// The back end's copy of the rules (internal/addrtext, docs/ADDRESS_PASTE_DESIGN.md Q1) is checked
// against fixtures/unit-golden.json.gz; the browser still finds what is kept there. A rule changed:
// change it in internal/addrtext/unit.go too, and write the file again (tests/unitgolden.mjs).
test('the back end\'s copy finds what the browser finds', () => {
  const was = saved()
  assert.deepEqual(golden(was.calls.map(c => c.slice(0, -1))), was)
})
