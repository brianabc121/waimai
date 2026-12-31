// "I am here" (src/here.ts, docs/IM_PERF_DESIGN.md LT11): said by a page's
// stream while it has one, by a request it makes anyway when it is time to,
// and by a request of its own only when there is neither.
import assert from 'node:assert/strict'
import { registerHooks } from 'node:module'
import { test } from 'node:test'

const stub = { './api': 'export const apiScope = { admin: false }; export const also = { headers: () => ({}), failed: () => {} }; globalThis.also = also' }
registerHooks({ resolve: (name, ctx, next) => stub[name] ? { url: 'data:text/javascript,' + encodeURIComponent(stub[name]), shortCircuit: true } : next(name, ctx) })
let clock = 1_000_000, tick = null, later = []
Date.now = () => clock
globalThis.window = Object.assign(new EventTarget(), {
  setTimeout: f => { later.push(f); return later.length }, clearTimeout: () => {}, setInterval: f => { tick = f; return 1 }, clearInterval: () => { tick = null } })
globalThis.document = Object.assign(new EventTarget(), { visibilityState: 'visible' })
globalThis.BroadcastChannel = class { constructor() { globalThis.tabs = this } postMessage(m) { said.push('tabs ' + m) } }
let said = [], status = 200, reachable = true
globalThis.fetch = async (url, o) => {
  const b = JSON.parse(o.body)
  said.push((b.away ? 'away ' : 'here ') + url.replace('/api/v1', ''))
  assert.ok(b.page, 'with its name')
  if (!reachable) throw new Error('no signal')
  return { status }
}
const { keepHere, dropHere, hereAs, carriedBy, notCarried, streamOpen, pageName } = await import('../src/here.ts')
const settle = () => new Promise(r => setImmediate(r))
const heard = () => said.splice(0)
const pass = s => { for (let i = 0; i < s; i += 15) { clock += 15_000; tick?.() } }
const see = on => { document.visibilityState = on ? 'visible' : 'hidden'; document.dispatchEvent(new Event('visibilitychange')) }
const C = '/customer/presence'

test('without a stream: every 45 seconds', () => {
  keepHere(C)
  assert.deepEqual(heard(), ['here ' + C])
  pass(30); assert.deepEqual(heard(), [])
  pass(15); assert.deepEqual(heard(), ['here ' + C])
  pass(90); assert.equal(heard().length, 2)
})

test('with a stream: every two and a half minutes, unless a request says it before', () => {
  let well = true
  const me = {}
  carriedBy(me, () => well)
  pass(135); assert.deepEqual(heard(), [])
  pass(15); assert.deepEqual(heard(), ['here ' + C])
  assert.deepEqual(also.headers('/customer/chats/a'), {}, 'just said')
  pass(105)
  assert.deepEqual(also.headers('/stores/a'), {}, "only the customers' addresses take it")
  assert.deepEqual(also.headers('/customer/chats/a'), { 'X-Here': pageName })
  assert.deepEqual(also.headers('/customer/chats/a'), {}, 'once')
  pass(135); assert.deepEqual(heard(), [])
  // that request did not arrive: said again soon
  also.failed(); pass(15)
  assert.deepEqual(heard(), ['here ' + C])
  well = false; pass(45)
  assert.deepEqual(heard(), ['here ' + C], 'the stream was cut: by its own timer')
  well = true; notCarried(me); pass(45)
  assert.deepEqual(heard(), ['here ' + C], 'and without it')
})

test('a stream that opens again after a silence: said first, and not right after it was said', () => {
  streamOpen(); assert.deepEqual(heard(), [])
  clock += 40_000; streamOpen()
  assert.deepEqual(heard(), ['here ' + C])
})

test('out of view: away at once, nothing until it is back', () => {
  see(false)
  assert.deepEqual(heard(), ['away ' + C, 'tabs ' + C])
  pass(300); streamOpen()
  assert.deepEqual(heard(), []); assert.deepEqual(hereAs(C), {})
  see(true)
  assert.deepEqual(heard(), ['here ' + C])
})

test("another tab of theirs goes: this one says it is still there", () => {
  tabs.onmessage({ data: C }); later.splice(0).forEach(f => f())
  assert.deepEqual(heard(), ['here ' + C])
  tabs.onmessage({ data: '/work/presence' }); assert.deepEqual(later, [])
})

test('no signal: again with the next look, not only after 45 seconds', async () => {
  reachable = false; pass(45); assert.equal(heard().length, 1)
  await settle(); reachable = true
  pass(15); assert.deepEqual(heard(), ['here ' + C])
})

test('the server says no: quiet until the page moves elsewhere', async () => {
  status = 403; pass(45); await settle(); heard()
  pass(300); see(false); see(true); assert.deepEqual(heard(), [])
  status = 200
  keepHere('/work/presence'); assert.deepEqual(heard(), ['here /work/presence'])
  dropHere(C); assert.deepEqual(later.splice(0), [], 'another part took over')
  dropHere('/work/presence'); later.splice(0).forEach(f => f())
  assert.deepEqual(heard(), ['away /work/presence', 'tabs /work/presence'])
  assert.equal(tick, null)
})
