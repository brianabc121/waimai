// Run with: node --test tests/retry.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { latest, oneList, openTurns, refused, sameAgain, stableKey } from '../src/retry.ts'

function memory() {
  const m = new Map()
  return { getItem: k => m.get(k) ?? null, setItem: (k, v) => { m.set(k, v) }, removeItem: k => { m.delete(k) } }
}

test('the same content keeps its key, other content gets another', () => {
  const k = stableKey()
  const a = k.for({ items: [{ id: 1, qty: 2 }], note: '' })
  assert.equal(k.for({ items: [{ id: 1, qty: 2 }], note: '' }), a)
  const b = k.for({ items: [{ id: 1, qty: 3 }], note: '' })
  assert.notEqual(b, a)
  // going back to the first content is a new request, not the old one
  assert.notEqual(k.for({ items: [{ id: 1, qty: 2 }], note: '' }), a)
})

test('after done() the same content is a new request', () => {
  const k = stableKey()
  const a = k.for('x')
  k.done()
  assert.notEqual(k.for('x'), a)
})

test('a kept key survives a reload, and is dropped when done', () => {
  const keep = memory()
  const a = stableKey(keep, 'order-key:tea').for({ cart: 1 })
  // the page was reloaded: the same basket finds the same key
  const again = stableKey(keep, 'order-key:tea')
  assert.equal(again.for({ cart: 1 }), a)
  // another store's page has its own
  assert.notEqual(stableKey(keep, 'order-key:noodle').for({ cart: 1 }), a)
  again.done()
  assert.notEqual(stableKey(keep, 'order-key:tea').for({ cart: 1 }), a)
})

test('a late answer is told from the current one', async () => {
  const turn = latest()
  let shown = ''
  const ask = async (what, ms) => {
    const mine = turn.next()
    await new Promise(r => setTimeout(r, ms))
    if (mine()) shown = what
  }
  // the first request answers after the second
  await Promise.all([ask('old', 30), ask('new', 5)])
  assert.equal(shown, 'new')
})

test('one failed read does not hold back the other', async () => {
  const { parts } = await import('../src/retry.ts')
  const r = await parts({ board: () => Promise.reject(new Error('502')), stations: () => Promise.resolve([1, 2]) })
  assert.deepEqual(r.values.stations, [1, 2])
  assert.equal(r.values.board, undefined)
  assert.equal(r.errors.board.message, '502')
  assert.equal(r.errors.stations, undefined)
})

test('a screen that never loaded, or loaded long ago, says so', async () => {
  const { screenState } = await import('../src/retry.ts')
  const t0 = 1_000_000
  assert.equal(screenState(null, false, t0, 90000), 'ok') // first read still running
  assert.equal(screenState(null, true, t0, 90000), 'never') // empty is not "no orders"
  assert.equal(screenState(t0, false, t0 + 30000, 90000), 'ok')
  assert.equal(screenState(t0, true, t0 + 30000, 90000), 'failing')
  assert.equal(screenState(t0, true, t0 + 91000, 90000), 'stale') // old tickets are marked
  assert.equal(screenState(t0, false, t0 + 91000, 90000), 'stale')
})

test('signing out only counts when the server knows', async () => {
  const { signOut } = await import('../src/retry.ts')
  const err = (status, code) => Object.assign(new Error(code), { status, code })
  assert.equal(await signOut(() => Promise.resolve({ ok: true })), true) // normal
  assert.equal(await signOut(() => Promise.reject(err(401, 'UNAUTHENTICATED'))), true) // already expired
  assert.equal(await signOut(() => Promise.reject(err(0, 'NETWORK'))), false) // no network
  assert.equal(await signOut(() => Promise.reject(err(500, 'INTERNAL'))), false) // database error
})

test('a key is spent when the server turned the request down, kept when its answer was lost', () => {
  // review 21f1e0c F14-2: every failure threw the key away, so the second try of a hand-in whose first answer was
  // lost went out as a new request and was told "nothing held" of money the first try had taken
  const k = stableKey()
  const body = { rider: 7, returned: 39900 }
  const first = k.for(body)
  // the answer never came (no status), or the server broke after it may have written
  for (const e of [new TypeError('Failed to fetch'), { status: 500 }, { status: 502 }, { status: 504 }, { status: 408 }, null, undefined, 'x']) {
    assert.equal(refused(e), false)
    if (refused(e)) k.done()
    assert.equal(k.for(body), first)
  }
  // turned down: nothing was written, the next try is a new request
  for (const status of [400, 403, 404, 409, 422, 429]) assert.equal(refused({ status }), true, String(status))
  if (refused({ status: 409 })) k.done()
  assert.notEqual(k.for(body), first)
})

// review R11 F03-9: one time is open, the person scans another; the scan's own store event has the page read the
// open one again, which with one latest() for both threw the person's open away
test("a quiet read never drops the person's open", () => {
  const t = openTurns()
  const a = t.open() // the person opens A
  const ra = t.refresh() // the page reads A again by itself
  const b = t.open() // the person scans B
  const ra2 = t.refresh() // the scan's store event: A (still on the screen) is read again
  assert.equal(b(), true) // B opens
  assert.equal(a(), false)
  assert.equal(ra(), false) // started before the person opened B
  assert.equal(ra2(), true) // the page then drops it by itself, A no longer being the one open
  // of two quiet reads the later counts; closing drops whatever is still on its way
  const r1 = t.refresh(), r2 = t.refresh()
  assert.equal(r1(), false)
  assert.equal(r2(), true)
  t.close()
  assert.equal(r2(), false)
  assert.equal(b(), false)
})

test('sameAgain: after a lost answer the same is sent again, whatever the page shows by then', () => {
  const s = sameAgain()
  const first = s.take({ orders: [1, 2], cash: 81200 })
  assert.equal(s.failed({ status: 0, code: 'NETWORK' }, first), true)
  // the page read again: nothing of the rider's is left to hand in
  assert.deepEqual(s.take({ orders: [], cash: 0 }), first)
  // turned down: nothing was recorded, the next is a new request
  assert.equal(s.failed({ status: 409 }, first), false)
  const next = s.take({ orders: [3], cash: 100 })
  assert.deepEqual(next.body, { orders: [3], cash: 100 })
  assert.notEqual(next.key, first.key)
  s.failed({ status: 502 }, next); s.done()
  assert.notEqual(s.take({ orders: [3], cash: 100 }).key, next.key)
})

// 常用备注: one phrase taken out and the memory switched off right after. The
// answer of the first still had the other phrases and came last: they were
// back on the page, though nothing was kept any more.
test('two changes to one list go one after the other, and only the last answer is kept', async () => {
  const list = oneList()
  let server = ['a', 'b', 'c'], shown = null
  const asked = []
  const ask = (name, ms, change) => () => { asked.push(name); change(); const answer = [...server]
    return new Promise(done => { setTimeout(() => done(answer), ms) }) }
  const keep = v => { shown = v; seen.push(v.join('')) }
  const seen = []
  const one = list.change(ask('drop a', 30, () => { server = server.filter(x => x !== 'a') }), keep)
  const two = list.change(ask('clear', 1, () => { server = [] }), keep)
  await Promise.all([one, two])
  assert.deepEqual(asked, ['drop a', 'clear'])
  assert.deepEqual(shown, [])
  assert.deepEqual(seen, ['']) // "bc", the first answer, never showed
})

test('a read a change overtook is left; one that fails does not stop what comes after it', async () => {
  const list = oneList()
  const seen = []
  const read = list.read(async () => 'old', v => seen.push(v))
  const lost = list.change(async () => { throw new Error('lost') }, v => seen.push(v))
  await read
  await assert.rejects(lost, /lost/)
  await list.read(async () => 'new', v => seen.push(v))
  assert.deepEqual(seen, ['new'])
})
