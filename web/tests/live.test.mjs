// Coming back to a tab (src/live.ts, docs/MERCHANT_PERF_DESIGN.md SD20): a
// screen that was told of everything meanwhile reads only what it left unread;
// one that may have missed something reads it all.
import assert from 'node:assert/strict'
import { registerHooks } from 'node:module'
import { test } from 'node:test'

const stub = { './api': 'export const apiScope = { admin: false }',
  vue: 'export const ref = v => ({ value: v }); export const onMounted = f => globalThis.mounted.push(f); export const onBeforeUnmount = f => globalThis.gone.push(f); export const onScopeDispose = () => {}' }
registerHooks({ resolve: (name, ctx, next) => stub[name] ? { url: 'data:text/javascript,' + encodeURIComponent(stub[name]), shortCircuit: true } : next(name, ctx) })

globalThis.mounted = []; globalThis.gone = []
globalThis.window = Object.assign(new EventTarget(), { setTimeout: () => 0, clearTimeout: () => {} })
globalThis.document = Object.assign(new EventTarget(), { visibilityState: 'visible' })
globalThis.CustomEvent ??= class extends Event { constructor(t, o) { super(t); this.detail = o?.detail } }
let stream
globalThis.EventSource = class extends EventTarget { static CLOSED = 2; readyState = 1; constructor() { super(); stream = this } close() {} }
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
