// The back end has a copy of src/unitSplit.ts (internal/addrtext/unit.go, docs/ADDRESS_PASTE_DESIGN.md
// Q1), written again rule for rule. This file keeps what the browser finds for the calls of
// unitsplit.test.mjs and for every address of brian's four test sets (where its unit is, its parts,
// its building) in fixtures/unit-golden.json.gz; unitset.test.mjs checks the browser still finds that,
// internal/addrtext/unit_test.go that the back end does. A rule changed here: change it there too,
// then write the file again with: node tests/unitgolden.mjs --write
import { readFileSync, writeFileSync } from 'node:fs'
import { gzipSync, gunzipSync } from 'node:zlib'
import { buildingIn, buildingKey, inStreet, splitUnit, unitMarks } from '../src/unitSplit.ts'

const FILE = new URL('./fixtures/unit-golden.json.gz', import.meta.url)
export const SETS = ['address-units-7lang.json', 'address-units-7lang-r2.json.gz', 'address-units-7lang-r3.json.gz', 'address-units-7lang-r4.json.gz']
export const COUNTRY = { zh: 'CN', en: 'US', th: 'TH', fr: 'FR', ar: 'AE', my: 'MM', km: 'KH' }

const read = f => {
  const b = readFileSync(new URL(`./fixtures/${f}`, import.meta.url))
  return JSON.parse((f.endsWith('.gz') ? gunzipSync(b) : b).toString('utf8'))
}
const span = r => r && {
  unit: r.unit, address: r.address, from: r.from, to: r.to, parts: r.parts || [], spans: r.spans || [],
  building: r.building || null,
}
const run = ([fn, ...a]) => {
  switch (fn) {
    case 'splitUnit': return span(splitUnit(a[0], a[1]))
    case 'unitMarks': return unitMarks(a[0])
    case 'buildingIn': return buildingIn(a[0])
    case 'buildingKey': return buildingKey(a[0])
    case 'inStreet': return inStreet(a[0], a[1])
  }
  throw new Error(fn)
}

// golden: the calls (each [function, ...arguments]) with what they give now, and for each set, each
// address's unit as [from, to, spans, building] (null: none); the units and addresses themselves are
// the sets' own answers.
export function golden(calls) {
  const sets = {}
  for (const f of SETS) {
    sets[f] = read(f).map(([lang, text]) => {
      const r = splitUnit(text, { country: COUNTRY[lang] })
      return r && [r.from, r.to, r.spans || [], r.building || null]
    })
  }
  return { calls: calls.map(c => [...c, run(c)]), sets }
}

export const saved = () => JSON.parse(gunzipSync(readFileSync(FILE)).toString('utf8'))

if (process.argv.includes('--write')) {
  // the calls: the ones kept before, and those of the file given (a list of [function, ...arguments])
  const given = process.argv.find(a => a.endsWith('.json'))
  let calls = []
  try { calls = saved().calls.map(c => c.slice(0, -1)) } catch { /* the first time */ }
  if (given) calls = [...calls, ...JSON.parse(readFileSync(given, 'utf8'))]
  const seen = new Set()
  calls = calls.filter(c => { const k = JSON.stringify(c); return !seen.has(k) && seen.add(k) })
  writeFileSync(FILE, gzipSync(JSON.stringify(golden(calls)), { level: 9 }))
  console.log(`${calls.length} calls`)
}
