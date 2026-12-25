// Run with: node --test tests/photosend.test.mjs
// Sending the door photos kept on a rider's phone (work/photoSend.ts, review
// d70f746 F02-1, F02-3, F02-7).
import test from 'node:test'
import assert from 'node:assert/strict'
import { photoSender } from '../src/views/work/photoSend.ts'

const NO = status => Object.assign(new Error('refused'), { status })
function phone({ user = 12, photos = {}, waits = [], send, still = async () => true, room = true } = {}) {
  const at = new Map(Object.entries(photos))
  const p = { user, waits, sent: [], room, at }
  const kept = new Set(Object.keys(photos).map(k => Number(k.split(':')[2])))
  p.kept = () => [...kept]
  p.photo = task => at.get(`work-photo:${user}:${task}`) ?? null
  p.s = photoSender({
    keep: { getItem: k => at.get(k) ?? null, setItem(k, v) { if (!p.room) throw new Error('full'); at.set(k, v) }, removeItem: k => at.delete(k) },
    me: () => p.user, waits: t => p.waits.includes(t),
    send: async (task, url) => { p.sent.push([task, url]); await send?.(task, url, p) },
    still, changed: (t, on) => { on ? kept.add(t) : kept.delete(t) },
  })
  return p
}
const two = { 'work-photo:12:345': 'A', 'work-photo:12:346': 'B' }

test('what is kept is sent in turn and gone from the phone', async () => {
  const p = phone({ photos: two })
  await p.s.all([345, 346])
  assert.deepEqual(p.sent, [[345, 'A'], [346, 'B']])
  assert.deepEqual([p.kept(), p.at.size], [[], 0])
})

test('a photo whose delivery has steps waiting on the phone is not sent before them', async () => {
  const p = phone({ photos: two, waits: [345], send: t => { if (t === 345) throw NO(409) } })
  await p.s.all([345, 346])
  assert.deepEqual(p.sent, [[346, 'B']])
  assert.equal(p.photo(345), 'A')
})

test('no answer keeps it, a refusal drops it', async () => {
  const p = phone({ photos: two, send: () => { throw NO(502) } })
  await p.s.all([345, 346])
  assert.equal(p.sent.length, 1)
  assert.equal(p.at.size, 2)
  const q = phone({ photos: two, send: () => { throw NO(409) } })
  await q.s.all([345, 346])
  assert.equal(q.at.size, 0)
})

test('another rider signed in in another tab: the photos stay the first one’s', async () => {
  const p = phone({ photos: two, send: () => { throw NO(403) }, still: async () => false })
  await p.s.all([345, 346])
  assert.equal(p.sent.length, 1)
  assert.equal(p.at.size, 2)
})

test('the account on this page changed between two photos: it stops', async () => {
  const p = phone({ photos: two, send: (t, u, p) => { p.user = 13 } })
  await p.s.all([345, 346])
  assert.deepEqual(p.sent, [[345, 'A']])
  assert.equal(p.at.get('work-photo:12:346'), 'B')
})

test('a new photo is on the phone before it is sent, in the place of the old one', async () => {
  const p = phone({ photos: two, send: (t, u, p) => { assert.equal(p.photo(345), 'A2') } })
  assert.equal(await p.s.fresh(345, 'A2'), 'sent')
  assert.deepEqual(p.sent, [[345, 'A2']])
  assert.equal(p.photo(345), null)
  assert.equal(p.photo(346), 'B') // another delivery's is not waited for nor sent
})

test('without signal the new one stays', async () => {
  const p = phone({ photos: two, send: () => { throw NO(0) } })
  assert.equal(await p.s.fresh(345, 'A2'), 'later')
  assert.equal(p.photo(345), 'A2')
})

test('the server will not have the new photo: the one before is still there', async () => {
  const p = phone({ photos: two, send: () => { throw NO(422) } })
  assert.equal(await p.s.fresh(345, 'bad'), 'refused')
  assert.equal(p.photo(345), 'A')
  assert.deepEqual(p.kept().sort(), [345, 346])
})

test('the new photo reaches the store after the old one that is on its way', async () => {
  let go
  const p = phone({ photos: two, send: (t, u) => u === 'A' ? new Promise(r => { go = r }) : undefined })
  const run = p.s.all([345])
  await new Promise(r => setImmediate(r))
  const fresh = p.s.fresh(345, 'A2')
  await new Promise(r => setImmediate(r))
  assert.deepEqual(p.sent, [[345, 'A']])
  go()
  assert.equal(await fresh, 'sent')
  await run
  assert.deepEqual(p.sent, [[345, 'A'], [345, 'A2']])
  assert.equal(p.photo(345), null)
})

test('no room on the phone: said, and the old one is still there', async () => {
  const p = phone({ photos: two })
  p.room = false
  assert.equal(await p.s.fresh(345, 'A2'), null)
  assert.equal(p.photo(345), 'A')
  assert.deepEqual(p.sent, [])
})
