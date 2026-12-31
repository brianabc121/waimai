// The store's message desk reads only the rows a hint names
// (src/im/deskRows.ts, src/im/rowReads.ts, docs/IM_PERF_DESIGN.md LT8).
import assert from 'node:assert/strict'
import { test } from 'node:test'
globalThis.window = { setTimeout: f => { queue.push(f); return queue.length }, clearTimeout: () => { queue.length = 0 } }
const queue = []
const { mergeDesk } = await import('../src/im/deskRows.ts')
const { rowReads } = await import('../src/im/rowReads.ts')

const row = (customer_id, min, more = {}) => ({ customer_id, last_at: new Date(1_800_000_000_000 + min * 60_000).toISOString(), ...more })
const names = l => l.map(r => r.customer_id).join(' ')
const before = () => [row(1, 3, { rank: 4 }), row(2, 50, { rank: 1 }), row(3, 20, { rank: 1 }), row(4, 90), row(5, 80)]

test('a message moves its row, an order under way goes before the time, a need before both', () => {
  assert.equal(names(mergeDesk(before(), [row(5, 100)], [5])), '1 2 3 5 4')
  assert.equal(names(mergeDesk(before(), [row(5, 100, { rank: 1 })], [5])), '1 5 2 3 4')
  assert.equal(names(mergeDesk(before(), [row(4, 90, { rank: 2 })], [4])), '1 4 2 3 5')
  assert.equal(names(mergeDesk(before(), [row(1, 3)], [1])), '2 3 4 5 1', 'the need was dealt with')
})

test('a new conversation comes in, also one asked for by its order; one that is not there any more goes out', () => {
  assert.equal(names(mergeDesk(before(), [row(9, 85)], [])), '1 2 3 4 9 5')
  assert.equal(names(mergeDesk(before(), [], [4])), '1 2 3 5')
  assert.equal(names(mergeDesk([], [row(9, 1)], [9])), '9')
})

test('the list keeps to 300', () => {
  const many = Array.from({ length: 300 }, (_, i) => row(i + 1, 1000 - i))
  const l = mergeDesk(many, [row(900, 2000)], [900])
  assert.equal(l.length, 300); assert.equal(l[0].customer_id, 900); assert.equal(l.at(-1).customer_id, 299)
})

test('any rows at any time: as the server sorts the whole list', () => {
  let seed = 7
  const rnd = n => (seed = (seed * 48271) % 2147483647) % n
  const truth = new Map(Array.from({ length: 40 }, (_, i) => [i + 1, row(i + 1, i * 7, { rank: rnd(6) })]))
  const sorted = () => [...truth.values()].sort((a, b) => b.rank - a.rank || Date.parse(b.last_at) - Date.parse(a.last_at))
  let list = sorted()
  for (let turn = 0; turn < 300; turn++) {
    const ids = [1 + rnd(45), 1 + rnd(45)]
    for (const id of ids) if (rnd(9) === 0) truth.delete(id); else truth.set(id, row(id, 1000 + turn * 5 + id / 100, { rank: rnd(6) }))
    list = mergeDesk(list, ids.map(i => truth.get(i)).filter(Boolean).filter((r, i, l) => l.indexOf(r) === i), ids)
    assert.equal(names(list), names(sorted()))
  }
})

// ---- which rows are read, and when ----
const settle = () => new Promise(r => setImmediate(r))
const fire = async () => { queue.splice(0).forEach(f => f()); await settle() }
function desk(more = {}) {
  queue.length = 0
  const log = []
  const r = rowReads({ whole: () => null, ready: () => true, most: 3, all: async () => { log.push('all') }, some: async keys => { log.push(keys.join()); return true }, ...more })
  return { ...r, log }
}

test('hints of a moment are one read, each row once', async () => {
  const d = desk()
  d.want(['a']); d.want(['b', 'a']); d.want(['c'])
  assert.deepEqual(d.log, [], 'gathered first')
  await fire()
  assert.deepEqual(d.log, ['a,b,c'])
  await fire()
  assert.deepEqual(d.log, ['a,b,c'], 'and nothing more')
})

test('too many, no name, no list yet, or a row that cannot be placed: the whole list', async () => {
  for (const [what, d, keys] of [['too many', desk(), ['a', 'b', 'c', 'd']], ['no name', desk(), undefined], ['no list', desk({ ready: () => false }), ['a']]]) {
    d.want(keys); await fire()
    assert.deepEqual(d.log, ['all'], what)
  }
  const d = desk({ some: async () => false })
  d.want(['a']); await fire()
  assert.deepEqual(d.log, ['all'])
})

test('what is named while a read is under way is read after it, not beside it', async () => {
  let done
  const log = []
  const d = desk({ some: keys => { log.push(keys.join()); return new Promise(r => { done = () => r(true) }) } })
  d.want(['a']); await fire()
  d.want(['b']); await fire()
  assert.deepEqual(log, ['a'])
  done(); await settle(); await fire()
  assert.deepEqual(log, ['a', 'b'])
  done(); await settle()
})

test('a read of the whole list is waited for: the row then goes into it', async () => {
  let got
  let whole = new Promise(r => { got = r })
  const d = desk({ whole: () => whole })
  d.want(['a']); await fire()
  assert.deepEqual(d.log, [])
  const second = Promise.resolve(); whole = second
  got(); await settle(); await settle()
  assert.deepEqual(d.log, ['a'])
})
