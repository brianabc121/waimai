// Run with: node --test tests/maplinks.test.mjs
// The customer's location in what staff paste (docs/MANUAL_ADDRESS_DESIGN.md §6).
import test from 'node:test'
import assert from 'node:assert/strict'
import { findMapLink, plusCode, readMapUrl } from '../src/mapLinks.ts'

const near = (a, b, d = 1e-4) => Math.abs(a - b) < d
const at = (r, lat, lng, d) => { assert.ok(r?.at, 'a point'); assert.ok(near(r.at[0], lat, d) && near(r.at[1], lng, d), `${r.at} ≠ ${lat},${lng}`) }

test('a Google Maps place link: the place itself, not the middle of the map', () => {
  const r = readMapUrl('https://www.google.com/maps/place/Asten+Residences+Tower+2/@14.5639,121.0297,17z/data=!3m1!4b1!4m6!3m5!1s0x0:0x1!8m2!3d14.5641!4d121.0301!16s')
  at(r, 14.5641, 121.0301)
  assert.equal(r.name, 'Asten Residences Tower 2')
  // only the middle of the map
  at(readMapUrl('https://www.google.com.ph/maps/@14.5547,121.0244,17z'), 14.5547, 121.0244)
  // a search for coordinates
  at(readMapUrl('https://www.google.com/maps/search/14.5547,+121.0244?entry=tts'), 14.5547, 121.0244)
})

test('the links WhatsApp, Apple Maps and Waze make', () => {
  at(readMapUrl('https://maps.google.com/?q=14.5547,121.0244'), 14.5547, 121.0244)
  at(readMapUrl('https://maps.google.com/maps?q=14.5547%2C121.0244&z=17&hl=en'), 14.5547, 121.0244)
  at(readMapUrl('https://www.google.com/maps/search/?api=1&query=14.5547,121.0244'), 14.5547, 121.0244)
  const a = readMapUrl('https://maps.apple.com/?ll=14.5547,121.0244&q=Greenbelt%205')
  at(a, 14.5547, 121.0244)
  assert.equal(a.name, 'Greenbelt 5')
  at(readMapUrl('https://maps.apple.com/place?coordinate=14.5547,121.0244&name=Home'), 14.5547, 121.0244)
  at(readMapUrl('https://waze.com/ul?ll=14.5547%2C121.0244&navigate=yes'), 14.5547, 121.0244)
  at(readMapUrl('https://www.waze.com/live-map/directions?to=ll.14.5547%2C121.0244'), 14.5547, 121.0244)
})

test('a short link is left for the server; a link with only a name says the name', () => {
  assert.deepEqual(readMapUrl('https://maps.app.goo.gl/AbC123xyz'), { short: 'https://maps.app.goo.gl/AbC123xyz' })
  assert.deepEqual(readMapUrl('goo.gl/maps/Xy12'), { short: 'https://goo.gl/maps/Xy12' })
  const n = readMapUrl('https://www.google.com/maps/search/?api=1&query=Asten%20Residences')
  assert.equal(n.at, undefined)
  assert.equal(n.name, 'Asten Residences')
})

test('not a map: nothing', () => {
  for (const u of ['https://example.com/?q=14.5547,121.0244', 'https://www.google.com/search?q=14.5547,121.0244', 'https://evilgoogle.com/maps/@14.5,121.0',
    'https://google.com.evil.example/maps/@14.5,121.0', 'https://goo.gl/abc', 'not a url'])
    assert.equal(readMapUrl(u), null, u)
  assert.equal(readMapUrl('https://www.google.com/maps/@0,0,3z'), null)
})

test('Plus Codes: full, and short near the store', () => {
  // the example of the Open Location Code project: Google's office in Zurich
  at({ at: plusCode('8FVC9G8F+6X') }, 47.365562, 8.524813, 2e-4)
  at({ at: plusCode('9G8F+6X', [47.4, 8.6]) }, 47.365562, 8.524813, 2e-4)
  // a short one far from the store means nothing
  assert.equal(plusCode('9G8F+6X', [14.5547, 121.0244]), undefined)
  // a short one without a store means nothing
  assert.equal(plusCode('9G8F+6X'), undefined)
  assert.equal(plusCode('ZZZZ+ZZ', [47.4, 8.6]), undefined)
})

test('in a pasted message: the link and what is left', () => {
  const r = findMapLink('陈志明 0917 555 0123\nAsten Residences Tower 2, 12楼1203室\nhttps://maps.app.goo.gl/AbC123xyz')
  assert.equal(r.short, 'https://maps.app.goo.gl/AbC123xyz')
  assert.ok(r.rest.includes('陈志明 0917 555 0123') && r.rest.includes('12楼1203室') && !r.rest.includes('goo.gl'))
  // WhatsApp's "location" pasted with its words
  const w = findMapLink('I am here: https://maps.google.com/?q=14.5547,121.0244.')
  at(w, 14.5547, 121.0244)
  assert.equal(w.rest, 'I am here:')
  // coordinates written out, never a phone number
  at(findMapLink('14.55470, 121.02440'), 14.5547, 121.0244)
  at(findMapLink('pin: 14.5547 121.0244 blue gate'), 14.5547, 121.0244)
  assert.equal(findMapLink('0917 555 0123'), null)
  assert.equal(findMapLink('Asten Residences Tower 2, 12楼1203室'), null)
  // a Plus Code with its town
  const p = findMapLink('9G8F+6X Zürich', [47.4, 8.6])
  at(p, 47.365562, 8.524813, 2e-4)
  assert.equal(p.plus, true)
  assert.equal(p.rest, 'Zürich')
})
