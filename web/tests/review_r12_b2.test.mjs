// Run with: node --test tests/review_r12_b2.test.mjs
// The review of main d70f746, batch 2 (docs/reviews/R12-d70f746.md §7.2).
import test from 'node:test'
import assert from 'node:assert/strict'
import { dropSent, readKept, rowRefused, shelveRow, tryAgain } from '../src/countRows.ts'
import { exactMinor } from '../src/amountText.ts'

// localStorage, as much of it as the count uses
function shelf(rows) {
  const kept = new Map(rows ? [['q', JSON.stringify(rows)]] : [])
  return { getItem: k => kept.get(k) ?? null, setItem: (k, v) => kept.set(k, v), removeItem: k => kept.delete(k), has: k => kept.has(k) }
}

test('F05a+F05b-10: rows counted while the merchant may only look stay on the phone', () => {
  // 402: it owes the platform's fee; 403: a permission taken away for now
  for (const status of [402, 403]) {
    assert.equal(rowRefused({ status }), false, String(status))
    assert.equal(tryAgain({ status }), false, status + ' does not go away by asking again')
  }
  for (const status of [400, 404, 409, 422]) assert.equal(rowRefused({ status }), true, String(status))
  for (const status of [401, 429, 502]) assert.equal(tryAgain({ status }), true, String(status))
})

test('F05a+F05b-7: a count closed and opened again: the old page takes off its own row only', () => {
  const s = shelf()
  const a = { qty: 3000, typed: '3 pc', at: 10 }, b = { qty: 5000, typed: '5 pc', at: 20 }
  shelveRow(s, 'q', 'A', a)
  // opened again: B written with no network by the new page
  shelveRow(s, 'q', 'B', b)
  // the old page's A got there after all
  shelveRow(s, 'q', 'A', undefined, a)
  assert.deepEqual(readKept(s, 'q'), { B: b })
  shelveRow(s, 'q', 'B', undefined, b)
  assert.equal(s.has('q'), false, 'nothing kept, nothing left behind')
})

test('F05a+F05b-6, -7: an answer to an older number does not take the newer one off', () => {
  const old = { qty: 5000, typed: '5 pc', at: 10 }, now = { qty: 8000, typed: '8 pc', at: 30 }
  const s = shelf({ A: now })
  shelveRow(s, 'q', 'A', undefined, old)
  assert.deepEqual(readKept(s, 'q'), { A: now })
  const kept = { A: now }
  dropSent(kept, 'A', old)
  assert.deepEqual(kept, { A: now })
  // the same number kept again while it was on its way: it is there
  dropSent(kept, 'A', { ...now, at: 5 })
  assert.deepEqual(kept, {})
  // refused: whatever is kept of the row goes
  shelveRow(s, 'q', 'A', undefined)
  assert.deepEqual(readKept(s, 'q'), {})
  // what is no list at all is none
  assert.deepEqual(readKept({ getItem: () => 'oops' }, 'q'), {})
})

test('F06…F09b-16: a third decimal is refused, not rounded up into a cent more', () => {
  assert.equal(exactMinor('1250.505'), null)
  assert.equal(exactMinor('1250.50'), 125050)
  assert.equal(exactMinor('1250.500'), 125050)
  assert.equal(exactMinor('1250.5'), 125050)
  assert.equal(exactMinor(''), null)
})
