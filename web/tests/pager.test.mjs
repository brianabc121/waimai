// Run with: node --test tests/pager.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { numberIn, pager } from '../src/pager.ts'

// a server that answers when told to
function server() {
  const asked = []
  return { asked, read: (q, before) => new Promise((ok, no) => { asked.push({ q, before, ok, no }) }) }
}
const rows = (ids, more) => ({ rows: ids.map(id => ({ id })), more })
const make = (s, ask, failed = () => {}) => pager({ ask, read: s.read, last: l => l.rows.at(-1)?.id, join: (a, b) => ({ ...b, rows: [...a.rows, ...b.rows] }), failed })
const ids = p => p.list.value.rows.map(r => r.id)
const settle = () => new Promise(r => setImmediate(r))

test('a second press while the next page is on its way adds nothing twice', async () => {
  const s = server(), p = make(s, () => 'all')
  p.load(); s.asked[0].ok(rows([9, 8], true)); await settle()
  p.load(true); p.load(true)
  assert.equal(s.asked.length, 2)
  assert.equal(s.asked[1].before, 8)
  s.asked[1].ok(rows([7], false)); await settle()
  assert.deepEqual(ids(p), [9, 8, 7])
})

test('the next page goes on with what the list was asked with, not what the filter says by now', async () => {
  let merchant = 0
  const s = server(), p = make(s, () => ({ merchant }))
  p.load(); s.asked[0].ok(rows([9, 8], true)); await settle()
  merchant = 12 // typed, not searched for yet
  p.load(true)
  assert.deepEqual(s.asked[1].q, { merchant: 0 })
})

test('an answer that comes after a newer question is dropped, whichever comes last', async () => {
  let status = 'submitted'
  const s = server(), p = make(s, () => status)
  p.load(); status = ''; p.load(); status = 'confirmed'; p.load()
  s.asked[2].ok(rows([3], false)); await settle()
  s.asked[1].ok(rows([5, 4], true)); await settle()
  assert.deepEqual(ids(p), [3])
  assert.equal(p.busy.value, false)
})

test('a list that could not be read keeps what it showed and what it was asked with', async () => {
  let status = 'a', said = 0
  const s = server(), p = make(s, () => status, () => { said++ })
  p.load(); s.asked[0].ok(rows([9], true)); await settle()
  status = 'b'; p.load(); s.asked[1].no(new Error('network')); await settle()
  assert.equal(said, 1)
  assert.deepEqual(ids(p), [9])
  p.load(true)
  assert.equal(s.asked[2].q, 'a', 'more of the list on the screen')
})

test('every row dealt with and taken off: what is left is read from the start, as it was asked', async () => {
  let status = 'asked'
  const s = server(), p = make(s, () => status)
  p.load(); s.asked[0].ok(rows([9, 8], true)); await settle()
  p.list.value.rows = []
  status = 'done' // chosen, not asked for yet
  p.load(true)
  assert.equal(s.asked.length, 2, 'it is asked for')
  assert.deepEqual([s.asked[1].q, s.asked[1].before], ['asked', 0])
  s.asked[1].ok(rows([7, 6], false)); await settle()
  assert.deepEqual(ids(p), [7, 6])
})

test('nothing is read for filters that do not say it right', async () => {
  const s = server(), p = make(s, () => null)
  assert.equal(await p.load(), false)
  assert.equal(s.asked.length, 0)
})

test('a number as it is typed or copied', () => {
  assert.equal(numberIn(''), 0)
  assert.equal(numberIn(' 12 '), 12)
  assert.equal(numberIn('#12'), 12)
  for (const s of ['abc', '12a', '0', '-3', '#', '1.5']) assert.equal(numberIn(s), null, s)
})
