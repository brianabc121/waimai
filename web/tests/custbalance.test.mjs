// The rows of a customer's balance history on the order details (custBalance.ts, docs/BALANCE_FIRST_DESIGN.md §13.7).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

// the words and the reads need the browser's i18n.ts: only the pure part is read here
const src = readFileSync(new URL('../src/custBalance.ts', import.meta.url), 'utf8')
const { stripTypeScriptTypes } = await import('node:module')
const types = src.slice(src.indexOf('export interface BalanceRow'), src.indexOf('// ---- the rows'))
const pure = stripTypeScriptTypes('type CreditEntry = any; type StoredEntry = any\n' + types + src.slice(src.indexOf('const DAY'), src.indexOf('// ---- end of the rows')))
const { balanceRows, tabOf } = await import('data:text/javascript,' + encodeURIComponent(pure))

const now = Date.parse('2026-12-29T07:00:00Z')
const c = (id, at, kind, amount, order_id = 0) => ({ id, at, kind, amount, order_id, public_no: order_id ? 'MAK00000' + order_id : '' })
const s = (id, at, kind, principal, bonus, order_id = 0) => ({ id, at, kind, principal, bonus, order_id, public_no: order_id ? 'MAK00000' + order_id : '', by: 'owner1' })

test('an order paid from both balances is one row, newest first', () => {
  // by hand: 充 100 送 20; an order of 90 takes 30 of refund balance, then 50 principal and 10 bonus
  const { rows, capped } = balanceRows(
    [c(5, '2026-12-28T10:00:00.2Z', 'spend', -3000, 7), c(1, '2026-12-20T09:00:00Z', 'refund', 3000, 3)],
    [s(6, '2026-12-28T10:00:00.3Z', 'stored_spend', -5000, -1000, 7), s(4, '2026-12-27T08:00:00Z', 'topup', 10000, 2000)], now)
  assert.equal(capped, false)
  assert.deepEqual(rows.map(r => [r.kind, r.no, r.cash, r.bonus]), [
    ['spend', 'MAK000007', -8000, -1000], ['topup', '', 10000, 2000], ['refund', 'MAK000003', 3000, 0]])
  // all of them add up to what is held: 100 + 20 + 30 - 90 = 60
  assert.equal(rows.reduce((n, r) => n + r.cash + r.bonus, 0), 6000)
  assert.equal(rows[0].by, 'owner1')
})

test('two top-ups in a row, and an order paid twice, stay apart', () => {
  const { rows } = balanceRows([], [s(4, '2026-12-27T08:00:09Z', 'stored_spend', -100, 0, 7), s(3, '2026-12-27T08:00:02Z', 'stored_spend', -200, 0, 7),
    s(2, '2026-12-27T08:00:01Z', 'topup', 500, 0), s(1, '2026-12-27T08:00:00Z', 'topup', 500, 0)], now)
  assert.deepEqual(rows.map(r => r.cash), [-100, -200, 500, 500])
})

test('the times compare as times, whatever their zone', () => {
  const { rows } = balanceRows([c(1, '2026-12-28T18:00:00+08:00', 'refund', 1, 1)], [s(2, '2026-12-28T11:00:00Z', 'topup', 2, 0)], now)
  assert.deepEqual(rows.map(r => r.cash), [2, 1])
})

test('both lists cover the same days', () => {
  assert.deepEqual(balanceRows([], [s(2, '2026-12-01T00:00:00Z', 'topup', 2, 0), s(1, '2025-12-01T00:00:00Z', 'topup', 1, 0)], now).rows.map(r => r.cash), [2])
  // 300 changes of stored value are all the server gives: nothing older of the refund balance either
  const many = Array.from({ length: 300 }, (_, i) => s(1000 - i, new Date(now - (i + 1) * 3_600_000).toISOString(), 'topup', 1, 0))
  const { rows, capped } = balanceRows([c(1, new Date(now - 400 * 3_600_000).toISOString(), 'refund', 9, 1)], many, now)
  assert.deepEqual([rows.length, capped], [300, true])
})

test('the tabs', () => {
  assert.deepEqual(['topup', 'topup_revoke', 'stored_cashout', 'spend', 'return', 'refund', 'revoke', 'change_in'].map(tabOf),
    ['topup', 'topup', 'topup', 'spend', 'spend', 'other', 'other', 'other'])
})
