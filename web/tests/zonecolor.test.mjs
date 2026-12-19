// Delivery area colours (docs/MAP_ZONES_DESIGN.md §11): one palette for the
// map page and the server, grey for an area that is gone, a free colour for a
// new area.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { NO_ZONE_COLOR, ZONE_COLORS, freeZoneColor, zoneColor } from '../src/zoneColor.ts'

test('the server gives new areas the same palette, in the same order', () => {
  const go = readFileSync(new URL('../../internal/app/menu.go', import.meta.url), 'utf8')
  const m = go.match(/var ZonePalette = \[\]string\{([^}]*)\}/)
  assert.ok(m, 'app.ZonePalette in internal/app/menu.go')
  assert.deepEqual([...m[1].matchAll(/"(#[0-9a-f]{6})"/gi)].map(x => x[1]), ZONE_COLORS)
  const sql = readFileSync(new URL('../../internal/db/migrations/00308_zone_color.sql', import.meta.url), 'utf8')
  assert.deepEqual([...sql.matchAll(/'(#[0-9a-f]{6})'/gi)].map(x => x[1]), ZONE_COLORS)
})

test('an area shows its own colour, grey when it has none', () => {
  assert.equal(zoneColor('#2A78D6'), '#2a78d6')
  assert.equal(zoneColor('#2563eb'), '#2563eb') // a colour from before the palette
  assert.equal(zoneColor(''), NO_ZONE_COLOR)
  assert.equal(zoneColor(undefined), NO_ZONE_COLOR)
  assert.equal(zoneColor('red'), NO_ZONE_COLOR)
})

test('a new area takes the first colour no other area has', () => {
  assert.equal(freeZoneColor([]), '#2a78d6')
  assert.equal(freeZoneColor(['#2A78D6', '#7c3aed']), '#18794e')
  assert.equal(freeZoneColor(ZONE_COLORS), ZONE_COLORS[0]) // all taken: round again
  assert.equal(freeZoneColor([...ZONE_COLORS, '#2a78d6']), ZONE_COLORS[1])
})
