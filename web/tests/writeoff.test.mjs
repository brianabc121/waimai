// Run with: node --test tests/writeoff.test.mjs
// 全部过期的一起报损 (review 5b80f72 F05a-16): a write-off holds 20 lines;
// the batches that do not fit are counted, so the form can say so.
import test from 'node:test'
import assert from 'node:assert/strict'
import { WASTE_LINES, writeOff } from '../src/writeOff.ts'

const batch = (i, days = -1) => ({ id: i, stock_item_id: 100 + i, name: 'b' + i, unit: 'g', left: 1000 * i, expires_on: '2026-12-01', days })

test('27 expired batches: 20 on the write-off, 7 said to be left', () => {
  const p = writeOff(Array.from({ length: 27 }, (_, i) => batch(i + 1)))
  assert.equal(WASTE_LINES, 20)
  assert.equal(p.lines.length, 20)
  assert.equal(p.more, 7)
  assert.equal(p.reason, 'expired')
  assert.deepEqual(p.lines[19], { stock_item_id: 120, qty: 20000, batch_id: 20, expires_on: '2026-12-01' })
})

test('what fits has nothing left', () => {
  assert.equal(writeOff([batch(1)]).more, undefined)
  assert.equal(writeOff(Array.from({ length: 20 }, (_, i) => batch(i + 1))).more, undefined)
  // near the date, not past it: no reason chosen
  assert.equal(writeOff([batch(1, 2)]).reason, undefined)
})

// review 21f1e0c F05a+F05b-14: a write-off that waits for a manager moves
// nothing, so its batches are still listed; they are not taken a second time
test('batches on a write-off that waits are left out, the rest written off for what is free', () => {
  const bs = Array.from({ length: 27 }, (_, i) => batch(i + 1))
  // the first 20 went on a write-off that waits: tapping again brings the other 7
  for (const b of bs.slice(0, 20)) b.waiting = b.left
  const p = writeOff(bs)
  assert.deepEqual(p.lines.map(l => l.batch_id), [21, 22, 23, 24, 25, 26, 27])
  assert.equal(p.more, undefined)
  assert.equal(p.held, 20)
  // 3,000 left, 1,200 of it waiting: 1,800 to write off
  const part = writeOff([{ ...batch(3), waiting: 1200 }])
  assert.deepEqual(part.lines, [{ stock_item_id: 103, qty: 1800, batch_id: 3, expires_on: '2026-12-01' }])
  assert.equal(part.held, undefined)
  // nothing free: no line, no reason
  const none = writeOff([{ ...batch(2), waiting: 2000 }])
  assert.deepEqual(none.lines, [])
  assert.equal(none.reason, undefined)
  assert.equal(none.held, 1)
})
