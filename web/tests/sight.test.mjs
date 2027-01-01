// Run with: node --test tests/sight.test.mjs
// The band of the page the category in sight is in (src/themes/sdk/sight.ts,
// docs/STORE_THEME_API.md useSight).
import test from 'node:test'
import assert from 'node:assert/strict'
import { SIGHT_MIN, sightMargin } from '../src/themes/sdk/sight.ts'

// the height the margin leaves of a window
const band = (margin, height) => {
  const [top, , bottom] = margin.split(' ')
  const px = s => s.endsWith('%') ? -parseFloat(s) * height / 100 : -parseFloat(s)
  return height - px(top) - px(bottom)
}
test('a window upright: as asked', () => {
  assert.equal(sightMargin(150, 55, 844), '-150px 0px -55% 0px')
})
test('a phone held sideways still has one in sight (review bea0966 F15+F16-6)', () => {
  // 390 × 45 % is 175.5, less 150 for the bars: 25 pixels, and on 320 none
  for (const h of [390, 360, 320, 220]) {
    const b = band(sightMargin(150, 55, h), h)
    assert.ok(Math.abs(b - SIGHT_MIN) <= 1, `${h}: ${b}`)
  }
})
test('a window lower than the bars and the band: the bars give way, the band does not (review 1184f67 F15-4)', () => {
  assert.equal(sightMargin(150, 55, 180), '-120px 0px -0px 0px')
  for (const [top, h] of [[180, 180], [180, 120], [130, 70]]) assert.equal(band(sightMargin(top, 65, h), h), SIGHT_MIN, `${top} in ${h}`)
  // lower than the band itself: all of it
  assert.equal(band(sightMargin(180, 65, 40), 40), 40)
})
