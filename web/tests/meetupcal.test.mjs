// Run with: node --test tests/meetupcal.test.mjs
// A meetup goes to one's calendar as an .ics file or Google Calendar's link
// (docs/MEETUP_DESIGN.md HZ24): the same UID each time, a SEQUENCE that
// grows with its moves, so adding it again updates it.
import test from 'node:test'
import assert from 'node:assert/strict'
import { esc, fold, googleCalUrl, icsOf, stamp } from '../src/meetupCal.ts'

const m = { id: 42, code: 'AB12CD34', title: '周六下午 BGC 羽毛球双打', starts_at: '2026-12-26T07:00:00Z', ends_at: '2026-12-26T09:00:00Z',
  place: 'BGC 羽毛球馆 3 号场, Taguig' }
const url = 'https://order.example.com/events/AB12CD34'

test('times in UTC, the way calendars read them', () => {
  assert.equal(stamp('2026-12-26T07:00:00Z'), '20261226T070000Z')
  assert.equal(stamp('2026-12-26T15:00:00+08:00'), '20261226T070000Z')
})

test('the file: one event, its UID kept, moved twice is SEQUENCE 2', () => {
  const ics = icsOf({ ...m, moves: 2 }, url, 'order.example.com', new Date('2026-12-24T01:02:03Z'))
  const lines = ics.split('\r\n')
  assert.equal(lines[0], 'BEGIN:VCALENDAR')
  assert.ok(ics.endsWith('END:VCALENDAR\r\n'))
  assert.ok(lines.includes('UID:meetup-42@order.example.com'))
  assert.ok(lines.includes('SEQUENCE:2'))
  assert.ok(lines.includes('DTSTAMP:20261224T010203Z'))
  assert.ok(lines.includes('DTSTART:20261226T070000Z'))
  assert.ok(lines.includes('DTEND:20261226T090000Z'))
  assert.ok(lines.includes('STATUS:CONFIRMED'))
  // the comma of the place is written as the format wants
  assert.ok(ics.replace(/\r\n /g, '').includes('LOCATION:BGC 羽毛球馆 3 号场\\, Taguig'))
  assert.equal(icsOf({ ...m, cancelled: true }, url, 'x').includes('STATUS:CANCELLED'), true)
  // a private place not shown: no LOCATION at all
  assert.equal(icsOf({ ...m, place: '' }, url, 'x').includes('LOCATION'), false)
})

test('long lines fold at 75 bytes, never inside a character', () => {
  const long = 'SUMMARY:' + '羽'.repeat(40) // 8 + 120 bytes
  const f = fold(long)
  const parts = f.split('\r\n')
  assert.ok(parts.length > 1)
  const enc = new TextEncoder()
  for (const [i, p] of parts.entries()) {
    assert.ok(enc.encode(p).length <= 75, `line ${i} is ${enc.encode(p).length} bytes`)
    if (i > 0) assert.equal(p[0], ' ')
  }
  assert.equal(parts.map((p, i) => i ? p.slice(1) : p).join(''), long)
  assert.equal(fold('SHORT:1'), 'SHORT:1')
})

test('text values: backslash, semicolon, comma, new lines', () => {
  assert.equal(esc('a;b,c\\d\ne'), 'a\\;b\\,c\\\\d\\ne')
})

test('Google Calendar: the title, the times, where, the page', () => {
  const u = new URL(googleCalUrl(m, url))
  assert.equal(u.origin + u.pathname, 'https://calendar.google.com/calendar/render')
  assert.equal(u.searchParams.get('action'), 'TEMPLATE')
  assert.equal(u.searchParams.get('text'), m.title)
  assert.equal(u.searchParams.get('dates'), '20261226T070000Z/20261226T090000Z')
  assert.equal(u.searchParams.get('location'), m.place)
  assert.equal(u.searchParams.get('details'), url)
  assert.equal(new URL(googleCalUrl({ ...m, place: undefined }, url)).searchParams.has('location'), false)
})
