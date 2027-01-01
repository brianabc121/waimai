// Review 1184f67 (R14), batch 7: small things of the plaza and the chat that
// are right only when two things happen in an unlucky order.
import assert from 'node:assert/strict'
import { registerHooks } from 'node:module'
import { test } from 'node:test'

// what the server is asked for waits here until the test answers it
globalThis.asks = []
const stub = {
  './api': 'export const get = url => new Promise((ok, no) => globalThis.asks.push({ url, ok, no }))',
  './mall': 'export const mall = { loc: null }',
  './i18n': 'export const extend = () => {}',
  './site': 'export const ownSite = () => false; export const ownSlug = () => ""',
  './views/me/me': 'export const me = { profile: { inbox_unread: 0, unread: 0, chat_unread: 0 } }; export const loadProfile = async () => me.profile; globalThis.me = me',
  './im/notes': 'export const closeNotes = () => {}',
}
registerHooks({ resolve: (name, ctx, next) => stub[name] ? { url: 'data:text/javascript,' + encodeURIComponent(stub[name]), shortCircuit: true } : next(name, ctx) })
let later = []
globalThis.window = Object.assign(new EventTarget(), {
  setTimeout: (f, ms, ...a) => { later.push(() => f(...a)); return later.length }, clearTimeout: n => { later[n - 1] = undefined } })
const run = () => { const fs = later; later = []; for (const f of fs) f?.() }
const settle = async () => { for (let i = 0; i < 5; i++) await new Promise(r => setImmediate(r)) }
const asked = () => globalThis.asks.splice(0)

test('F20…-3: a page held twice scrolls again once both let go, in any order', async () => {
  globalThis.document = { documentElement: { style: { overflow: '' } } }
  const at = () => document.documentElement.style.overflow
  const { holdPage } = await import('../src/holdPage.ts')
  // the window opens, a video in it fills the screen; the window goes first
  const post = holdPage(), video = holdPage()
  assert.equal(at(), 'hidden')
  post(); assert.equal(at(), 'hidden')
  post(); assert.equal(at(), 'hidden', 'let go twice counts once')
  video(); assert.equal(at(), '')
  document.documentElement.style.overflow = 'clip'
  const one = holdPage()
  assert.equal(at(), 'hidden')
  one(); assert.equal(at(), 'clip', 'as it was')
  delete globalThis.document // (vue takes it for a page)
})

test('F06…-3: the channels of a country are asked for again after a failure, and once otherwise', async () => {
  const { channels, checkChannels } = await import('../src/plazaChannels.ts')
  checkChannels('PH'); checkChannels('PH')
  const [first, more] = asked()
  assert.match(first.url, /country=PH$/); assert.equal(more, undefined)
  first.no(new Error('no signal')); await settle()
  assert.ok(channels.jobs, 'all show until the answer comes')
  checkChannels('PH')
  const [again] = asked()
  assert.ok(again, 'the next page asks again')
  again.ok({ jobs: false }); await settle()
  assert.equal(channels.jobs, false)
  checkChannels('PH'); assert.deepEqual(asked(), [])
  // one country's failure comes after another is asked for: that one is not asked twice
  checkChannels('TH'); checkChannels('VN')
  const [th, vn] = asked()
  th.no(new Error('no signal')); await settle()
  checkChannels('VN'); assert.deepEqual(asked(), [])
  vn.ok({ jobs: true }); await settle()
  assert.equal(channels.jobs, true)
})

test('F06…-5: the number of an earlier reading does not come back over a later one', async () => {
  const { refreshCount, setCount, countSoon, inboxCount } = await import('../src/inboxBadge.ts')
  void refreshCount(); await settle()
  const [early] = asked()
  // a conversation is read meanwhile: the number is read again
  countSoon(); run(); await settle()
  const [late] = asked()
  late.ok({ total: 1, notices: 0 }); await settle()
  assert.equal(globalThis.me.profile.inbox_unread, 1)
  early.ok({ total: 4, notices: 0 }); await settle()
  assert.equal(globalThis.me.profile.inbox_unread, 1, 'four was before it was read')
  // and so with the number the inbox itself says
  countSoon(); run(); await settle()
  const [slow] = asked()
  setCount(0); slow.ok({ total: 1, notices: 0 }); await settle()
  assert.equal(globalThis.me.profile.inbox_unread, 0)
  assert.ok(inboxCount)
})

test('F06…-7: a list that is closed reads nothing more, also with a read on its way', async () => {
  const { rowReads } = await import('../src/im/rowReads.ts')
  let ends, reads = []
  const o = { whole: () => undefined, ready: () => true, most: 5, all: async () => { reads.push('all') }, some: keys => { reads.push(keys.join()); return new Promise(r => { ends = r }) } }
  const rows = rowReads(o)
  rows.want(['store:1']); run(); await settle()
  assert.deepEqual(reads, ['store:1'])
  // another message comes, and the page is closed before the first is read
  rows.want(['store:2']); rows.stop(); ends(true); await settle()
  run(); await settle()
  assert.deepEqual(reads, ['store:1'])
  rows.want(['store:3']); rows.want(); run(); await settle()
  assert.deepEqual(reads, ['store:1'])
  // closed while it waits for the whole list
  let listed; const whole = new Promise(r => { listed = r })
  reads = []
  const second = rowReads({ ...o, whole: () => whole })
  second.want(['store:1']); run(); await settle()
  second.stop(); listed(); await settle()
  assert.deepEqual(reads, [])
})
