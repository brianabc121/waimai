// Run with: node --test tests/groupout.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { groupOut } from '../src/im/groupOut.ts'

function box(who = 'c1') {
  let at = 1_000_000, touched = 0
  const s = { who }
  const out = groupOut({ now: () => at, sleep: async ms => { at += ms }, account: () => s.who, touched: () => { touched++ } })
  return { out, s, on: ms => { at += ms }, at: () => at, touched: () => touched }
}
const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(r => setTimeout(r, 0)) }
const msg = id => ({ id: 0, seq: 1e15, client_id: id, kind: 'text', body: id })
const page = (g, log) => ({ g, sent: (m, slow) => log.push(['sent', m.client_id, slow]), failed: (p, e) => log.push(['failed', p.m.client_id, e.code]) })
const err = (code, details) => Object.assign(new Error(code), { code, details })

test('a message that fails once its group was left is there when the group is opened again', async () => {
  const { out } = box()
  let fail
  out.write(msg('a'), 7, () => new Promise((_, no) => { fail = no }))
  await settle()
  const log = [], p7 = page(7, log)
  out.show(p7); out.leave(p7)
  const p8 = page(8, log)
  out.show(p8)
  fail(err('OFFLINE'))
  await settle()
  assert.deepEqual(log, [], 'the group on screen is not told of another one’s')
  assert.deepEqual(out.here(8), [])
  assert.deepEqual(out.here(7).map(p => [p.m.client_id, p.state]), [['a', 'failed']])
  // sent again from the new page
  const again = page(7, log)
  out.show(again)
  out.list[0].again = async () => ({ ...msg('a'), seq: 5 })
  out.post(out.list[0])
  await settle()
  assert.deepEqual(log, [['sent', 'a', 0]])
  assert.equal(out.here(7).length, 0)
})

test('an old page that closes late does not take the new one away', async () => {
  const { out } = box(), log = []
  const old = page(7, []), now = page(7, log)
  out.show(old); out.show(now); out.leave(old)
  out.write(msg('a'), 7, async () => msg('a'))
  await settle()
  assert.deepEqual(log, [['sent', 'a', 0]])
})

test('what one account wrote is neither shown to nor sent as another', async () => {
  const { out, s } = box()
  let went = 0, free
  out.write(msg('a'), 7, () => new Promise(r => { free = r }))
  out.write(msg('b'), 7, async () => { went++; return msg('b') })
  await settle()
  s.who = 'c2'
  assert.deepEqual(out.here(7), [])
  free(msg('a'))
  await settle()
  assert.equal(went, 0)
  assert.equal(out.list.length, 0)
})

test('a poll goes in the group’s turn, and the next message waits for the pause after it', async () => {
  const { out, at } = box(), order = []
  out.slow(7, 30)
  const t0 = at()
  const poll = out.inTurn(7, async () => { order.push(['poll', at() - t0]); return 'p' })
  out.write(msg('b'), 7, async () => { order.push(['b', at() - t0]); return msg('b') })
  assert.deepEqual(await poll, { r: 'p', slow: 30 })
  await settle(); await settle(); await settle(); await settle(); await settle(); await settle()
  assert.equal(order[0][0], 'poll')
  assert.equal(order[1][0], 'b')
  assert.ok(order[1][1] >= 30_000, `b waited ${order[1][1]} ms`)
})

test('a refused poll says why to its form', async () => {
  const { out } = box()
  await assert.rejects(out.inTurn(7, async () => { throw err('TOO_SOON', { wait_secs: 12 }) }), { code: 'TOO_SOON' })
  assert.equal(out.lines.waitOf(7), 12_000)
})

test('a read that began before my last message knows nothing of its pause', async () => {
  const { out, at, on } = box()
  const began = at()
  on(50)
  out.write(msg('a'), 7, async () => msg('a'))
  await settle()
  assert.equal(out.since(7, began), true)
  on(10)
  assert.equal(out.since(7, at()), false)
  assert.equal(out.since(8, began), false)
})

test('a poll written by one account does not go as the next one’s (review bea0966 F06…F11a-4)', async () => {
  const { out, s } = box()
  let went = 0, free
  out.write(msg('a'), 7, () => new Promise(r => { free = r }))
  const poll = out.inTurn(7, async () => { went++ })
  await settle()
  s.who = 'c2'
  free(msg('a'))
  await assert.rejects(poll, /another account/)
  assert.equal(went, 0)
})
