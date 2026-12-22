// Run with: node --test tests/groupline.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { groupLines } from '../src/im/groupLine.ts'

// a clock the test moves: sleep moves it on
function clock() {
  let at = 1_000_000
  return { now: () => at, sleep: async ms => { at += ms }, on: ms => { at += ms } }
}
const settle = () => new Promise(r => setTimeout(r, 0))

test('in one group, one after the other in the order written', async () => {
  const c = clock(), l = groupLines(c), out = []
  let free
  const first = new Promise(r => { free = r })
  l.post(1, async () => { await first; out.push('picture') })
  l.post(1, async () => { out.push('caption') })
  await settle()
  assert.deepEqual(out, [], 'the caption waits for its picture')
  free()
  await settle(); await settle()
  assert.deepEqual(out, ['picture', 'caption'])
})

test('another group does not wait for this one', async () => {
  const c = clock(), l = groupLines(c), out = []
  l.post(1, () => new Promise(() => {})) // never done: a picture still going up
  l.post(2, async () => { out.push('to the other group') })
  await settle()
  assert.deepEqual(out, ['to the other group'])
})

test('one that failed does not stop the next', async () => {
  const c = clock(), l = groupLines(c), out = []
  l.post(1, async () => { throw new Error('refused') })
  l.post(1, async () => { out.push('next') })
  await settle(); await settle()
  assert.deepEqual(out, ['next'])
})

test('a slow group is waited for by the message\'s own group, for as long as it asks', async () => {
  const c = clock(), l = groupLines(c), sent = []
  l.hold(7, 30)
  assert.equal(l.waitOf(7), 30_000)
  assert.equal(l.waitOf(8), 0)
  const began = c.now()
  l.post(7, async () => { sent.push(c.now() - began) })
  l.post(8, async () => { sent.push('other') })
  for (let i = 0; i < 300; i++) await settle()
  assert.equal(sent[0], 'other', 'the other group goes at once')
  assert.equal(sent.length, 2)
  assert.ok(sent[1] >= 30_000, `not before the pause is over: ${sent[1]}`)
  assert.ok(sent[1] < 30_600)
})

test('hold 0 takes the pause away', () => {
  const c = clock(), l = groupLines(c)
  l.hold(3, 20); l.hold(3, 0)
  assert.equal(l.waitOf(3), 0)
})
