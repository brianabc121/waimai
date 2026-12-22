// Run with: node --test tests/albumday.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { albumDayKind } from '../src/albumDay.ts'

test('yesterday is yesterday also across the new year', () => {
  const now = new Date(2027, 0, 1, 9, 0)
  assert.equal(albumDayKind(new Date(2027, 0, 1, 0, 5), now), 'today')
  assert.equal(albumDayKind(new Date(2026, 11, 31, 23, 50), now), 'yesterday')
  assert.equal(albumDayKind(new Date(2026, 11, 30, 12, 0), now), 'date-year')
})

test('a day of this year is a date; of another year, a date with its year', () => {
  const now = new Date(2026, 5, 15, 12, 0)
  assert.equal(albumDayKind(new Date(2026, 5, 14, 23, 0), now), 'yesterday')
  assert.equal(albumDayKind(new Date(2026, 5, 1, 8, 0), now), 'date')
  assert.equal(albumDayKind(new Date(2025, 5, 15, 12, 0), now), 'date-year')
})
