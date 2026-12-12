// Run with: node --test tests/hqdays.test.mjs
// The head office's report periods go by its first store's clock, not the
// browser's: at 00:15 on Saturday 13 December in Manila it is still Friday
// the 12th in UTC (CI once failed so, the browser being on UTC).
import test from 'node:test'
import assert from 'node:assert/strict'
import { hqSpan } from '../src/hqDays.ts'

const at = new Date('2026-12-12T16:15:00Z') // Manila 2026-12-13 00:15, a Sunday

test('today, yesterday, this week and this month in Manila', () => {
  assert.deepEqual(hqSpan('today', 'Asia/Manila', at), ['2026-12-13', '2026-12-13'])
  assert.deepEqual(hqSpan('yesterday', 'Asia/Manila', at), ['2026-12-12', '2026-12-12'])
  assert.deepEqual(hqSpan('week', 'Asia/Manila', at), ['2026-12-07', '2026-12-13'])
  assert.deepEqual(hqSpan('month', 'Asia/Manila', at), ['2026-12-01', '2026-12-13'])
})

test('the same instant in UTC is still the 12th', () => {
  assert.deepEqual(hqSpan('today', 'UTC', at), ['2026-12-12', '2026-12-12'])
  assert.deepEqual(hqSpan('week', 'UTC', at), ['2026-12-07', '2026-12-12'])
})

test('a month and a year over', () => {
  const nye = new Date('2026-12-31T17:00:00Z') // Manila 2027-01-01 01:00, a Friday
  assert.deepEqual(hqSpan('yesterday', 'Asia/Manila', nye), ['2026-12-31', '2026-12-31'])
  assert.deepEqual(hqSpan('month', 'Asia/Manila', nye), ['2027-01-01', '2027-01-01'])
  assert.deepEqual(hqSpan('week', 'Asia/Manila', nye), ['2026-12-28', '2027-01-01'])
})
