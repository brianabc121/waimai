// Run with: node --test tests/countrows.test.mjs
// 营业中盘点 (docs/INVENTORY_DESIGN.md 27.18): a stock item kept in several
// places is a row in each; rows place by place; a code scanned goes to the
// place in hand; what was written with no network is sent with how long ago.
import test from 'node:test'
import assert from 'node:assert/strict'
import { agoOf, countRows, inTurn, keyOf, lostNet, otherPlaces, parseKey, scanRow, walkRows } from '../src/countRows.ts'

const milk = {
  stock_item_id: 7, place: '吧台冰箱', place_id: 1, qty: null, typed: '', parts: [
    { place_id: 1, place: '吧台冰箱', qty: 1000000, typed: '1000 ml' },
    { place_id: 2, place: '后仓', qty: null, typed: '' }],
}
const tea = { stock_item_id: 3, place: '吧台冰箱', place_id: 1, qty: 900000, typed: '900 g' }
const sugar = { stock_item_id: 4, place: '后仓', place_id: 2, qty: null, typed: '' }

test('a row a line, a row a place of a line kept in several', () => {
  const rows = countRows([milk, tea, sugar])
  assert.deepEqual(rows.map(r => r.key), ['7:1', '7:2', '3', '4'])
  assert.equal(rows[0].qty, 1000000)
  assert.equal(rows[1].place, '后仓')
  assert.equal(rows[1].qty, null)
  assert.equal(rows[1].line, milk)
  assert.equal(rows[2].part, null)
  assert.deepEqual(parseKey('7:2'), { item: 7, part: 2 })
  assert.deepEqual(parseKey('3'), { item: 3, part: null })
  assert.equal(keyOf(7, 2), '7:2')
  assert.equal(keyOf(3, null), '3')
})

test('place by place, in the order of the places', () => {
  const rows = walkRows(countRows([milk, tea, sugar]), [{ place_id: 1 }, { place_id: 2 }])
  assert.deepEqual(rows.map(r => r.key), ['7:1', '3', '7:2', '4'])
  const back = walkRows(countRows([milk, tea, sugar]), [{ place_id: 2 }, { place_id: 1 }])
  assert.deepEqual(back.map(r => r.key), ['7:2', '4', '7:1', '3'])
})

test('a code scanned: the place in hand, else not written yet', () => {
  const rows = countRows([milk, tea])
  const written = r => r.qty != null
  assert.equal(scanRow(rows, 7, 2, written).key, '7:2')
  assert.equal(scanRow(rows, 7, null, written).key, '7:2')
  assert.equal(scanRow(rows, 3, 2, written).key, '3')
  assert.equal(scanRow(rows, 9, null, written), undefined)
})

test('the other places of a part', () => {
  const rows = countRows([milk, tea])
  assert.deepEqual(otherPlaces(rows[0]), [{ place: '后仓', qty: null }])
  assert.deepEqual(otherPlaces(rows[1]), [{ place: '吧台冰箱', qty: 1000000 }])
  assert.deepEqual(otherPlaces(rows[2]), [])
})

test('how long ago it was written', () => {
  assert.equal(agoOf(1000, 61000), 60000)
  assert.equal(agoOf(5000, 1000), 0)
  assert.equal(agoOf(undefined, 1000), undefined)
})

// review 5b80f72 F05a-1: api() gives a failed fetch as an ApiError of status
// 0, code NETWORK. That is no network: the row is kept on the phone. An
// answer of the server (422, 409, 500) is not.
test('a request that got no answer is no network', () => {
  class ApiError extends Error {
    constructor(status, code, message) { super(message); this.status = status; this.code = code }
  }
  assert.equal(lostNet(new ApiError(0, 'NETWORK', 'network error')), true)
  assert.equal(lostNet(new TypeError('Failed to fetch')), true)
  assert.equal(lostNet(undefined), true)
  assert.equal(lostNet(new ApiError(422, 'VALIDATION', 'no')), false)
  assert.equal(lostNet(new ApiError(409, 'COUNT_CLOSED', 'handed in')), false)
  assert.equal(lostNet(new ApiError(500, 'INTERNAL', 'oops')), false)
})

// A row's writes go one after another. The grid writes at each key typed
// ("3", "30", "300" beside 4 kg): side by side they reached the server in
// any order, 4 kg 30 g last, and the count was handed in with it.
test('what is asked for a row waits for what was asked before', async () => {
  const turn = inTurn()
  const log = []
  let flying = 0, most = 0
  const write = (name, ms) => async () => {
    flying++; most = Math.max(most, flying)
    log.push('begin ' + name)
    await new Promise(r => setTimeout(r, ms))
    log.push('end ' + name)
    flying--
    return name
  }
  // the first begins at once; the slowest first, so that side by side the last would end first
  const a = turn('7', write('3', 30))
  assert.deepEqual(log, ['begin 3'])
  const b = turn('7', write('30', 15))
  const c = turn('7', write('300', 1))
  assert.deepEqual(await Promise.all([a, b, c]), ['3', '30', '300'])
  assert.deepEqual(log, ['begin 3', 'end 3', 'begin 30', 'end 30', 'begin 300', 'end 300'])
  assert.equal(most, 1)
})

test('another row goes beside it, and one that failed does not hold the next', async () => {
  const turn = inTurn()
  const log = []
  const slow = turn('7', async () => { await new Promise(r => setTimeout(r, 20)); log.push('7 done'); return 1 })
  const other = turn('8', async () => { log.push('8 done'); return 2 })
  assert.equal(await other, 2)
  assert.deepEqual(log, ['8 done'])
  assert.equal(await slow, 1)
  const bad = turn('7', async () => { throw new Error('refused') })
  const next = turn('7', async () => 'taken')
  await assert.rejects(bad, /refused/)
  assert.equal(await next, 'taken')
  // nothing waits behind: the next begins at once again
  let began = false
  const again = turn('7', async () => { began = true })
  assert.equal(began, true)
  await again
})
