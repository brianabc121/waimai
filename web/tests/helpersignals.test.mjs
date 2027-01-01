// Run with: node --test tests/helpersignals.test.mjs
// What is told to the server after a look-up, and when the hippo may ask
// "刚才问的是这个吗？" (src/help/signals.ts, docs/HELPER_GROW_DESIGN.md ZS51,
// ZS53), on a clock of the test's own: the file itself, with the page, the
// server and the rest of the helper stood in for.
import test, { afterEach, beforeEach, mock } from 'node:test'
import assert from 'node:assert/strict'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'

// the file, its neighbours that need a page replaced
const dir = mkdtempSync(join(tmpdir(), 'signals-'))
const src = p => new URL('../src/help/' + p, import.meta.url)
writeFileSync(join(dir, 'stub.mjs'), `
import { reactive } from ${JSON.stringify(import.meta.resolve('vue'))}
export const sent = [], stored = new Map(), flags = { shared: false, quiet: '' }
export const helper = reactive({ side: 'merchant', who: 's', prefs: { tips: '' }, panel: false, cat: null })
export const bubble = reactive({ teach: null, held: false })
export const walk = { entry: null }
export const onWalkEnd = f => { flags.walkEnd = f }
export const post = async (path, body) => { sent.push({ path, body }) }
export const lastWord = async (_, path, body) => { sent.push({ path, body }) }
export const shared = () => flags.shared
export const quietNow = () => flags.quiet
export const staff = () => helper.who.startsWith('s')
export const base = () => staff() ? '/help' : '/customer/helper'
export const device = () => 'dev'
export const branchOf = () => staff() ? 7 : 0
export const titleOf = (_, e) => e.id
export const reach = () => ({ why: '' })
`)
const stubbed = ['../api', './acts', './ask', './catalog', './helper', './reach', './tips', './walk']
writeFileSync(join(dir, 'signals.ts'), readFileSync(src('signals.ts'), 'utf8').replace(/from '([^']+)'/g, (_, f) =>
  `from '${stubbed.includes(f) ? './stub.mjs' : f === 'vue' ? import.meta.resolve('vue') : src(f.replace('./', '') + '.ts').href}'`))
const S = await import(pathToFileURL(join(dir, 'signals.ts')))
const { bubble, flags, helper, sent } = await import(pathToFileURL(join(dir, 'stub.mjs')))
rmSync(dir, { recursive: true })

const step = (...as) => as.map(anchor => ({ anchor }))
const entries = [
  { id: 'fees', kind: 'howto', page: '/m/settings', steps: step('set-fees', 'set-save') },
  { id: 'pause', kind: 'howto', page: '/m/settings', steps: step('set-pause', 'set-save') },
  { id: 'new', kind: 'howto', page: '/m/menu', steps: step('cat-new') },
  { id: 'p.tg', kind: 'page', page: '/m/tg' },
]
// el: what is pressed, with its data-help
const el = name => { const x = { getAttribute: () => name, parentElement: null }; x.closest = () => x; return x }
const ask = (q = '新增分类', more = {}) => ({ ask: 0, q, page: '/m/orders', lang: 'zh', ...more })
const taught = () => sent.flatMap(x => x.body.picks ?? [{ q: '', ...x.body }]).filter(p => p.taught || p.answer).map(p => p.taught ?? p.answer)
function go(path) { const [p, h] = path.split('#'), [a, s] = p.split('?'); Object.assign(location, { pathname: a, search: s ? '?' + s : '', hash: h ? '#' + h : '' }); S.pageNow(path) }

beforeEach(() => {
  mock.timers.enable({ apis: ['Date', 'setTimeout'], now: Date.UTC(2027, 0, 5, 3) })
  const kept = new Map()
  globalThis.location = { pathname: '/m/menu', search: '', hash: '' }
  globalThis.document = { visibilityState: 'visible', hasFocus: () => true }
  globalThis.localStorage = { getItem: k => kept.get(k) ?? null, setItem: (k, v) => kept.set(k, v), kept }
  Object.assign(helper, { side: 'merchant', who: 's', panel: false, cat: { teach: true, entries }, prefs: { tips: '' } })
  Object.assign(flags, { shared: false, quiet: '' })
  S.foundNow(); bubble.teach = null; bubble.held = false; sent.length = 0
  // every test is another day's: asked once a day
  mock.timers.tick(++days * 86_400_000)
})
let days = 0
afterEach(() => mock.timers.reset())

test('found on one’s own, the hippo asks; not in a tab nobody looks at (F31-2)', () => {
  S.missedNow(ask())
  document.visibilityState = 'hidden'
  S.pressedOn(el('cat-new'))
  S.tickTeach(true)
  assert.equal(bubble.teach, null, 'hidden')
  document.visibilityState = 'visible'
  document.hasFocus = () => false
  S.tickTeach(true)
  assert.equal(bubble.teach, null, 'another window in front')
  document.hasFocus = () => true
  S.tickTeach(true)
  assert.equal(bubble.teach?.title, 'new')
  // the seconds of the question do not count either while nobody looks
  document.visibilityState = 'hidden'
  mock.timers.tick(60_000); S.tickTeach(true)
  assert.ok(bubble.teach && !bubble.teach.answered, 'still there')
  document.visibilityState = 'visible'
  S.answerTeach('yes')
  assert.deepEqual(taught(), ['yes'])
})

test('a page open in a tab nobody looks at is not one stayed on (F31-2)', () => {
  S.missedNow(ask('推广'))
  go('/m/tg')
  document.visibilityState = 'hidden'
  for (let i = 0; i < 60; i++) { mock.timers.tick(1000); S.tickTeach(true) }
  document.visibilityState = 'visible'
  S.tickTeach(true)
  assert.equal(bubble.teach, null)
  for (let i = 0; i < 30 && !bubble.teach; i++) { mock.timers.tick(1000); S.tickTeach(true) }
  assert.equal(bubble.teach?.title, 'p.tg', 'looked at, it is')
})

test('what was typed on one side is told as that side’s (F31-11)', () => {
  const as = S.asNow()
  S.picked({ q: '外卖费', entry: 'fees', rank: 1, page: '/m/orders', lang: 'zh' })
  helper.side = 'work'
  assert.deepEqual(sent.map(x => [x.path, x.body.side, x.body.picks.length]), [['/help/picks', 'merchant', 1]], 'sent as the side changes')
  // the panel goes away after: its words with the side they were typed on
  S.picked({ q: '打印', entry: '', rank: 0, page: '/m/orders', lang: 'zh' }, as)
  S.picked({ q: '排班', entry: '', rank: 0, page: '/w', lang: 'zh' })
  S.flushPicks()
  assert.deepEqual(sent.slice(1).map(x => [x.body.side, x.body.picks.map(p => p.q).join()]), [['merchant', '打印'], ['work', '排班']])
  S.missedNow(ask(), as)
  S.pressedOn(el('cat-new'))
  S.tickTeach(true)
  assert.equal(bubble.teach, null, 'nor asked about on the other side')
})

test('a step pressed counts while only the tab of the page changes (F31-13)', () => {
  go('/m/settings')
  S.missedNow(ask('外卖费'))
  S.pressedOn(el('set-fees'))
  go('/m/settings?tab=fees')
  go('/m/settings?tab=fees#x')
  S.pressedOn(el('set-save'))
  S.tickTeach(true)
  assert.equal(bubble.teach?.title, 'fees')
  bubble.teach = null
  // another page: begun again
  S.missedNow(ask('外卖费'))
  S.pressedOn(el('set-fees'))
  go('/m/orders'); go('/m/settings')
  S.pressedOn(el('set-save'))
  mock.timers.tick(86_400_000)
  S.tickTeach(true)
  assert.equal(bubble.teach, null)
})

test('once a day of a person, also where nothing can be stored; the next person is asked (F31-14)', () => {
  const found = () => { S.missedNow(ask()); S.pressedOn(el('cat-new')); S.tickTeach(true); const asked = !!bubble.teach; if (asked) S.answerTeach('no'); mock.timers.tick(2000); return asked }
  localStorage.getItem = () => { throw new Error('no storage') }
  localStorage.setItem = () => { throw new Error('no storage') }
  assert.equal(found(), true)
  assert.equal(found(), false, 'the same day')
  helper.side = 'work'; helper.cat = { teach: true, entries }
  assert.equal(found(), false, 'on another side, the same person')
  helper.who = 'c'
  assert.equal(found(), true, 'another person')
  assert.deepEqual(taught(), ['no', 'seen', 'seen', 'no'])
})

test('found in the panel, or another thing looked up, the one before is not asked about (F31-15)', () => {
  flags.quiet = 'typing'
  for (const later of [() => S.foundNow(), () => S.missedNow(ask('别的'))]) {
    S.missedNow(ask())
    S.pressedOn(el('cat-new'))
    S.tickTeach(true) // waits for a quiet moment
    later()
    flags.quiet = ''
    S.tickTeach(true)
    assert.equal(bubble.teach, null)
    flags.quiet = 'typing'
  }
})
