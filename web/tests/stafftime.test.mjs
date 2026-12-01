// Run with: node --test tests/stafftime.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { dayOf, hm } from '../src/views/staff/time.ts'

test('minutes round before they are split into hours', () => {
  assert.equal(hm(119.6), '2:00') // review 58fcf7d L28: was 1:00
  assert.equal(hm(59.5), '1:00')
  assert.equal(hm(61.2), '1:01')
  assert.equal(hm(0), '0:00')
})

test('the day is the store\'s, whatever the browser\'s', () => {
  // 15:30 UTC is 23:30 on the 1st in Manila and 04:30 on the 2nd in Auckland
  const at = Date.UTC(2026, 11, 1, 15, 30)
  assert.equal(dayOf(at, 'Asia/Manila'), '2026-12-01')
  assert.equal(dayOf(at, 'Pacific/Auckland'), '2026-12-02')
  assert.equal(dayOf(at, 'America/Los_Angeles'), '2026-12-01')
})
