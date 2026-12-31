// One row of the inbox read by name goes where the server's whole list has
// it (src/im/inboxRows.ts, docs/IM_PERF_DESIGN.md LT9).
import assert from 'node:assert/strict'
import { test } from 'node:test'
const { convKey, fullKey, mergeInbox } = await import('../src/im/inboxRows.ts')

const row = (kind, id, min, more = {}) => ({ kind, id, at: new Date(1_800_000_000_000 + min * 60_000).toISOString(), pinned: false, ...more })
const names = l => l.rows.map(convKey).join(' ')
const list = (...rows) => ({ rows, unread: 1, archived_unread: 0, pins: 0 })
const before = () => list(row('store', 1, 5, { pinned: true }), row('rider', 0, 3, { key: 'HM7', pinned: true }), row('deal', 2, 90), row('store', 3, 80), row('notices', 0, 70), row('dm', 4, 60))

test('a message moves its row to the top; the pinned ones keep their place', () => {
  const got = { ...list(row('dm', 4, 100, { unread: 1 })), unread: 2 }
  const l = mergeInbox(before(), got, ['dm:4'])
  assert.equal(names(l), 'store:1 rider:HM7 dm:4 deal:2 store:3 notices:0')
  assert.equal(l.unread, 2)
  assert.equal(l.rows[2].unread, 1)
  const pin = mergeInbox(before(), list(row('rider', 0, 200, { key: 'HM7', pinned: true, unread: 3 })), ['rider:HM7'])
  assert.equal(names(pin), names(before()))
  assert.equal(pin.rows[1].unread, 3)
})

test('a new conversation comes in, one that is no longer on the list goes out', () => {
  assert.equal(names(mergeInbox(before(), list(row('group', 9, 75)), ['group:9'])), 'store:1 rider:HM7 deal:2 store:3 group:9 notices:0 dm:4')
  assert.equal(names(mergeInbox(before(), list(), ['store:3', 'store:1'])), 'rider:HM7 deal:2 notices:0 dm:4')
})

test('the notices go by one name', () => {
  assert.equal(fullKey('notices'), 'notices:0')
  assert.equal(names(mergeInbox(before(), list(row('notices', 0, 99)), ['notices'])), 'store:1 rider:HM7 notices:0 deal:2 store:3 dm:4')
  assert.equal(names(mergeInbox(before(), list(), ['notices'])), 'store:1 rider:HM7 deal:2 store:3 dm:4')
})

test('pinned or unpinned on another device: the whole list is read', () => {
  assert.equal(mergeInbox(before(), list(row('dm', 4, 60, { pinned: true })), ['dm:4']), null)
  assert.equal(mergeInbox(before(), list(row('store', 1, 5)), ['store:1']), null)
  assert.equal(mergeInbox(before(), list(row('group', 9, 5, { pinned: true })), ['group:9']), null)
})

test('any row at any time: as sorting the whole list does', () => {
  let seed = 7
  const rnd = n => (seed = (seed * 1103515245 + 12345) % 2147483648) % n
  for (let i = 0; i < 300; i++) {
    let rows = Array.from({ length: 12 }, (_, k) => row('store', k + 1, k * 1000 + rnd(900)))
    rows.sort((a, b) => Date.parse(b.at) - Date.parse(a.at))
    const id = 1 + rnd(12), fresh = row('store', id, rnd(12_000) + 0.5)
    const want = [...rows.filter(r => r.id !== id), fresh].sort((a, b) => Date.parse(b.at) - Date.parse(a.at))
    assert.equal(names(mergeInbox(list(...rows), list(fresh), ['store:' + id])), names({ rows: want }))
  }
})
