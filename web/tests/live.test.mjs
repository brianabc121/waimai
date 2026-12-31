// Coming back to a tab (src/live.ts, docs/MERCHANT_PERF_DESIGN.md SD20): a
// screen that was told of everything meanwhile reads only what it left unread;
// one that may have missed something reads it all.
import assert from 'node:assert/strict'
import { registerHooks } from 'node:module'
import { test } from 'node:test'

const stub = { './api': 'export const apiScope = { admin: false }',
  './here': 'export const pageName = "p1"; export const carriedBy = (s, well) => carried.set(s, well); export const notCarried = s => carried.delete(s); export const streamOpen = () => { opened++ }',
  vue: 'export const ref = v => ({ value: v }); export const onMounted = f => globalThis.mounted.push(f); export const onBeforeUnmount = f => globalThis.gone.push(f); export const onScopeDispose = () => {}' }
registerHooks({ resolve: (name, ctx, next) => stub[name] ? { url: 'data:text/javascript,' + encodeURIComponent(stub[name]), shortCircuit: true } : next(name, ctx) })

globalThis.mounted = []; globalThis.gone = []; globalThis.carried = new Map(); globalThis.opened = 0
globalThis.window = Object.assign(new EventTarget(), { setTimeout: () => 0, clearTimeout: () => {} })
globalThis.document = Object.assign(new EventTarget(), { visibilityState: 'visible' })
globalThis.CustomEvent ??= class extends Event { constructor(t, o) { super(t); this.detail = o?.detail } }
let stream
globalThis.EventSource = class extends EventTarget { static CLOSED = 2; readyState = 1; constructor(url) { super(); stream = this; this.url = url } close() {} }
let clock = 1_000_000
Date.now = () => clock
const { useLive } = await import('../src/live.ts')

const says = (type, data) => stream.dispatchEvent(Object.assign(new Event(type), { data: JSON.stringify(data) }))
const settle = () => new Promise(r => setImmediate(r))
const see = async on => { document.visibilityState = on ? 'visible' : 'hidden'; document.dispatchEvent(new Event('visibilitychange')); await settle() }

// a screen that is open, told by a heartbeat that hints arrive, then out of sight
async function away(opt = {}) {
  gone.splice(0).forEach(f => f())
  document.visibilityState = 'visible'
  const reads = []
  useLive(() => '/events', async () => { reads.push('all') }, { quiet: true, told: true, orders: async ids => { reads.push(ids.join()) }, ...opt })
  mounted.splice(0).forEach(f => f())
  await settle()
  says('ready', { unchanged_s: 60 })
  says('beat', { n: 0, hears: true })
  await settle()
  assert.deepEqual(reads, ['all'], 'read as it opened')
  reads.length = 0
  await see(false)
  return reads
}

test('nothing happened: nothing is read', async () => {
  const reads = await away()
  clock += 20_000; says('beat', { n: 0, hears: true })
  await see(true)
  assert.deepEqual(reads, [])
})

test('two orders changed: just those', async () => {
  const reads = await away()
  says('refresh', { n: 1, orders: [7] }); says('refresh', { n: 2, orders: [9, 7] })
  await settle()
  assert.deepEqual(reads, [], 'nothing read where nobody sees it')
  await see(true)
  assert.deepEqual(reads, ['7,9'])
  await see(false); await see(true)
  assert.deepEqual(reads, ['7,9'], 'and once')
})

test('something else changed, or a hint was missed: everything', async () => {
  for (const hint of [{ n: 1 }, { n: 2, orders: [7] }]) {
    const reads = await away()
    says('refresh', hint)
    await see(true)
    assert.deepEqual(reads, ['all'])
  }
  const reads = await away()
  says('beat', { n: 3, hears: true })
  await see(true)
  assert.deepEqual(reads, ['all'], 'the heartbeat said so')
})

test('the line was cut, the heartbeat went silent, the server hears nothing, five minutes went by: everything', async () => {
  for (const [what, happens] of Object.entries({
    cut: () => stream.onerror(),
    silent: () => { clock += 50_000 },
    deaf: () => says('beat', { n: 0, hears: false }),
    old: () => { clock += 5 * 60_000; says('beat', { n: 0, hears: true }) },
  })) {
    const reads = await away()
    happens()
    await see(true)
    assert.deepEqual(reads, ['all'], what)
  }
})

test('a screen not told of everything reads as before; one that rings read it already', async () => {
  let reads = await away({ told: false })
  await see(true)
  assert.deepEqual(reads, ['all'])
  reads = await away({ quiet: false })
  says('refresh', { n: 1, orders: [7] })
  await settle()
  assert.deepEqual(reads, ['7'])
  await see(true)
  assert.deepEqual(reads, ['7'])
})

// ---- the customer's conversations (docs/IM_PERF_DESIGN.md LT7, LT9) ----
const { chatsTold } = await import('../src/live.ts')
let behinds = 0
window.addEventListener('live-behind', () => { behinds++ })
async function open(opt) {
  gone.splice(0).forEach(f => f())
  document.visibilityState = 'visible'
  const reads = []
  useLive(() => '/customer/events', async () => { reads.push('all') }, { told: true, ...(typeof opt === 'function' ? opt(reads) : opt) })
  mounted.splice(0).forEach(f => f())
  await settle()
  says('ready', { unchanged_s: 60, chats: true })
  await settle()
  reads.length = 0; behinds = 0
  return reads
}

test('the inbox is given the conversations a hint names; a gap, and it reads everything', async () => {
  const reads = await open(r => ({ convs: keys => r.push(keys.join()) }))
  let hint
  window.addEventListener('live-refresh', e => { hint = e.detail })
  says('refresh', { n: 1, convs: ['deal:12', 'notices'] }); await settle()
  assert.deepEqual(reads, ['deal:12,notices'])
  assert.deepEqual(hint, { orders: undefined, convs: ['deal:12', 'notices'], from: '/customer/events' })
  says('refresh', { n: 2 }); await settle()
  assert.deepEqual(reads.splice(0), ['deal:12,notices', 'all'])
  says('refresh', { n: 4, convs: ['deal:12'] }); await settle()
  assert.deepEqual(reads, ['all'], 'the third was lost')
  assert.equal(hint.convs, undefined, 'and nobody is told that it was only one')
})

test('an open conversation reads only what is about it', async () => {
  const reads = await open({ quiet: true, about: c => c === 'dm:7' })
  says('refresh', { n: 1, convs: ['deal:12', 'dm:70'] }); await settle()
  assert.deepEqual(reads, [])
  says('refresh', { n: 2, convs: ['deal:12', 'dm:7'] }); await settle()
  says('refresh', { n: 3 }); await settle()
  assert.deepEqual(reads, ['all', 'all'])
})

test('the chats are not asked by the clock while a stream that tells of them is well', async () => {
  await open({})
  assert.equal(chatsTold(), false, 'no heartbeat yet')
  says('beat', { n: 0, hears: true })
  assert.equal(chatsTold(), true)
  assert.equal(chatsTold('/customer/events'), true)
  assert.equal(chatsTold('/rider/events'), false, 'by that stream')
  says('beat', { n: 0, hears: false })
  assert.equal(chatsTold(), false, 'the server hears nothing')
  says('beat', { n: 0, hears: true }); clock += 50_000
  assert.equal(chatsTold(), false, 'no heartbeat for a while')
  says('beat', { n: 0, hears: true }); stream.onerror()
  assert.equal(chatsTold(), false, 'the line was cut')
  // a queue screen's stream says nothing of chats
  gone.splice(0).forEach(f => f())
  useLive(() => '/queue/events', async () => {}, {})
  mounted.splice(0).forEach(f => f()); await settle()
  says('ready', {}); says('beat', { n: 0, hears: true })
  assert.equal(chatsTold(), false)
})

test('a missed hint and a stream that comes back are told to the chats', async () => {
  await open({})
  says('beat', { n: 0, hears: true }); assert.equal(behinds, 0)
  says('beat', { n: 1, hears: true }); assert.equal(behinds, 1)
  clock += 90_000
  says('ready', { unchanged_s: 60, chats: true }); assert.equal(behinds, 2, 'more may have happened than the server knows of')
})

test('`whole`: how old a told screen may get', async () => {
  const reads = await open({ quiet: true, whole: 120_000 })
  says('beat', { n: 0, hears: true })
  await see(false); clock += 100_000; says('beat', { n: 0, hears: true }); await see(true)
  assert.deepEqual(reads, [])
  await see(false); clock += 30_000; says('beat', { n: 0, hears: true }); await see(true)
  assert.deepEqual(reads, ['all'])
})

test('a read that failed without signal goes again as the signal is back', async () => {
  let down = false
  const reads = await open({})
  gone.splice(0).forEach(f => f())
  const tried = []
  useLive(() => '/customer/events', async () => { tried.push(down ? 'failed' : 'read'); if (down) throw new Error('no signal') }, { told: true })
  mounted.splice(0).forEach(f => f()); await settle()
  assert.deepEqual(tried.splice(0), ['read'])
  window.dispatchEvent(new Event('online')); await settle()
  assert.deepEqual(tried, [], 'nothing was missed')
  down = true; says('refresh', { n: 1 }); await settle()
  down = false; window.dispatchEvent(new Event('online')); await settle()
  assert.deepEqual(tried, ['failed', 'read'])
  assert.deepEqual(reads, [])
})

// ---- the store's conversations, and who is online (docs/IM_PERF_DESIGN.md LT8, LT11) ----

test('a hint that names only conversations is nothing to a screen that shows none', async () => {
  const reads = await open(r => ({ orders: async ids => { r.push(ids.join()) } }))
  const hints = []
  const hear = e => hints.push(e.detail)
  window.addEventListener('live-refresh', hear)
  says('refresh', { n: 1, convs: ['store:7'] }); await settle()
  assert.deepEqual(reads, [], 'the orders did not change')
  assert.deepEqual(hints.map(h => h.convs), [['store:7']], 'the menu beside it hears of it')
  says('refresh', { n: 2, orders: [4], convs: ['store:7'] }); await settle()
  assert.deepEqual(reads.splice(0), ['4'], 'and of the two only the order')
  says('refresh', { n: 4, convs: ['store:7'] }); await settle()
  assert.deepEqual(reads, ['all'], 'the third was lost')
  window.removeEventListener('live-refresh', hear)
})

test('the message desk is given both: the orders, and the conversations', async () => {
  const reads = await open(r => ({ orders: async ids => { r.push('orders ' + ids.join()) }, convs: keys => r.push('convs ' + keys.join()) }))
  says('refresh', { n: 1, orders: [4], convs: ['store:7', 'store:9'] }); await settle()
  assert.deepEqual(reads.sort(), ['convs store:7,store:9', 'orders 4'])
})

test('a screen without its own reading of orders reads everything for one, for a conversation nothing', async () => {
  const reads = await open({})
  says('refresh', { n: 1, convs: ['support'] }); await settle()
  assert.deepEqual(reads, [])
  says('refresh', { n: 2, orders: [4] }); await settle()
  assert.deepEqual(reads, ['all'])
})

test('the stream carries the page while it is open and heard', async () => {
  gone.splice(0).forEach(f => f()); carried.clear(); opened = 0
  useLive(() => '/customer/events?x=1', async () => {}, {})
  mounted.splice(0).forEach(f => f()); await settle()
  const well = () => [...carried.values()].some(f => f())
  assert.equal(stream.url, '/api/v1/customer/events?x=1&page=p1')
  assert.equal(well(), false, 'not open yet')
  says('ready', { page: true })
  assert.equal(well(), true); assert.equal(opened, 1, 'and the page is told')
  clock += 50_000
  assert.equal(well(), false, 'silent for 50 seconds')
  says('beat', { n: 0, hears: true })
  assert.equal(well(), true)
  stream.onerror()
  assert.equal(well(), false, 'cut')
  says('ready', {})
  assert.equal(well(), false, 'nobody signed in: the server does not know whose page it is')
  gone.splice(0).forEach(f => f())
  assert.equal(carried.size, 0)
})
