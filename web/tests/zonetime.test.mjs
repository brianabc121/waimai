// A relay's times on the store's clock, not the browser's (review 5b80f72 F10b-13).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { tomorrowAt, wallOf, wallToIso } from '../src/zoneTime.ts'

test('12:00 in a store at UTC+7 is 05:00 UTC, wherever the browser is', () => {
  assert.equal(wallToIso('2026-12-16T12:00', 'Asia/Bangkok'), '2026-12-16T05:00:00.000Z')
  assert.equal(wallToIso('2026-12-16T12:00', 'Asia/Manila'), '2026-12-16T04:00:00.000Z')
  assert.equal(wallToIso('2026-12-16T00:30', 'America/Los_Angeles'), '2026-12-16T08:30:00.000Z')
})

test('across a change of summer time', () => {
  // 2026-03-29 03:30 in Paris is summer time, UTC+2
  assert.equal(wallToIso('2026-03-29T03:30', 'Europe/Paris'), '2026-03-29T01:30:00.000Z')
  assert.equal(wallToIso('2026-01-10T09:00', 'Europe/Paris'), '2026-01-10T08:00:00.000Z')
})

test('back to the store clock', () => {
  assert.equal(wallOf(new Date('2026-12-16T05:00:00Z'), 'Asia/Bangkok'), '2026-12-16T12:00')
  for (const v of ['2026-12-16T12:00', '2026-06-30T23:45']) assert.equal(wallOf(new Date(wallToIso(v, 'Asia/Manila')), 'Asia/Manila'), v)
})

test('tomorrow on the store clock', () => {
  // 2026-12-15 17:30 UTC is already the 16th in Manila: tomorrow is the 17th
  assert.equal(tomorrowAt(10, 'Asia/Manila', new Date('2026-12-15T17:30:00Z')), '2026-12-17T10:00')
  assert.equal(tomorrowAt(10, 'UTC', new Date('2026-12-31T17:30:00Z')), '2027-01-01T10:00')
})

test('not a time, or a zone it does not know', () => {
  assert.equal(wallToIso('', 'Asia/Manila'), '')
  assert.equal(wallToIso('soon', 'Asia/Manila'), '')
  assert.match(wallToIso('2026-12-16T12:00', 'Mars/Olympus'), /^2026-12-1[56]T/)
})
