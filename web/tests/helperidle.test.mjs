// Run with: node --test tests/helperidle.test.mjs
// When the hippo speaks and what it says (src/help/idle.ts, src/help/quiet.ts,
// docs/HELPER_DESIGN.md §12) on a clock of the test's own: how long a stop is
// (ZS39), the quiet pages (ZS40), the order of the tips (ZS42), how many and
// how often (ZS44), what ends a tip (ZS45), a week of quiet (ZS46), 多一点 (ZS50);
// and the real tips files with the catalogs they lead into.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { DAY, ended, fresh, fresh0, limitsOf, localDay, may, MIN, night, pick, said, stopped, WEEK } from '../src/help/idle.ts'
import { pageRe, quietPage } from '../src/help/quiet.ts'

const T0 = Date.UTC(2026, 11, 25, 3, 0, 0)
const LIM = { on: true, idle: 30, gap: 5, day: 5 }
const here = (path, more = {}) => ({ path, day: '2026-12-25', holds: () => false, open: () => true, there: () => true, ...more })

test('a stop: 30 seconds without a move, on a page open 5 seconds; back from 10 minutes away, 5 seconds', () => {
  const c = { act: T0, page: T0, back: 0 }
  assert.equal(stopped(c, 30, T0 + 29_000), false)
  assert.equal(stopped(c, 30, T0 + 30_000), true)
  assert.equal(stopped({ act: T0 - 60_000, page: T0, back: 0 }, 30, T0 + 4000), false, 'a page just opened')
  const back = { act: T0, page: T0 - DAY, back: T0 }
  assert.equal(stopped(back, 30, T0 + 4000), false)
  assert.equal(stopped(back, 30, T0 + 5000), true, 'back from away: 5 seconds will do')
  assert.equal(stopped({ ...back, act: T0 + 1000 }, 30, T0 + 6000), false, 'a move after coming back: the usual stop')
})

test('quiet pages and the pages of tips', () => {
  for (const p of ['/checkout', '/mall/s/abc/checkout', '/login', '/account/login', '/me/addresses', '/o/xyz/append']) assert.ok(quietPage(p), p)
  for (const p of ['/', '/orders', '/merchant/menu', '/mall/s/abc', '/o/xyz']) assert.ok(!quietPage(p), p)
  assert.ok(pageRe('/o/:token').test('/o/k3J9'))
  assert.ok(!pageRe('/o/:token').test('/o/k3J9/append'))
  assert.ok(pageRe('/merchant/menu').test('/merchant/menu/'))
  assert.ok(!pageRe('/merchant/menu').test('/merchant/menus'))
  assert.equal(night(22), true); assert.equal(night(7), true); assert.equal(night(8), false); assert.equal(night(21), false)
  assert.equal(localDay(new Date(2026, 0, 5, 23, 59)), '2026-01-05')
})

test('how many and how often (ZS44, ZS46, ZS50)', () => {
  let m = fresh0()
  assert.equal(may(m, LIM, T0, '2026-12-25'), '')
  assert.equal(may(m, { ...LIM, on: false }, T0, '2026-12-25'), 'off')
  m = said(m, 't.a', T0, '2026-12-25')
  assert.equal(m.today, 1)
  assert.equal(may(m, LIM, T0 + 4 * MIN, '2026-12-25'), 'gap', 'five minutes between two')
  assert.equal(may(m, LIM, T0 + 5 * MIN, '2026-12-25'), '')
  assert.equal(may({ ...m, tips: 'more' }, LIM, T0 + 2.5 * MIN, '2026-12-25'), '', '多一点: half the gap')
  for (let i = 0; i < 4; i++) m = said(m, 't.b' + i, T0 + (i + 1) * 10 * MIN, '2026-12-25')
  assert.equal(m.today, 5)
  assert.equal(may(m, LIM, T0 + DAY / 2, '2026-12-25'), 'day', 'five a day')
  assert.equal(may({ ...m, tips: 'more' }, LIM, T0 + DAY / 2, '2026-12-25'), '', '多一点: two more a day')
  assert.equal(may(m, LIM, T0 + DAY, '2026-12-26'), '', 'a new day of the person’s own')
  assert.equal(said(m, 't.c', T0 + DAY, '2026-12-26').today, 1)
  assert.equal(may({ ...m, tips: 'quiet' }, LIM, T0 + DAY, '2026-12-26'), 'quiet')
  assert.deepEqual(limitsOf(LIM, 'more'), { on: true, idle: 30, gap: 2.5, day: 7 })
})

test('what ends a tip (ZS45) and three nobody heard (ZS46)', () => {
  let m = said(fresh0(), 't.a', T0, '2026-12-25')
  assert.equal(fresh(m.seen['t.a'], T0 + DAY), false, 'said a moment ago')
  const ok = ended(m, 't.a', 'ok', T0)
  assert.equal(fresh(ok.seen['t.a'], T0 + 30 * DAY), false, '知道了: never again')
  assert.equal(fresh(ended(m, 't.a', 'clicked', T0).seen['t.a'], T0 + 30 * DAY), false)
  assert.equal(fresh(ended(m, 't.a', 'never', T0).seen['t.a'], T0 + 30 * DAY), false)
  m = ended(m, 't.a', 'ignored', T0)
  assert.equal(m.ignoredRun, 1)
  assert.equal(fresh(m.seen['t.a'], T0 + WEEK - 1), false, 'not heard: a week later')
  assert.equal(fresh(m.seen['t.a'], T0 + WEEK), true)
  m = ended(said(m, 't.a', T0 + WEEK, '2026-01-01'), 't.a', 'ignored', T0 + WEEK)
  assert.equal(fresh(m.seen['t.a'], T0 + 60 * DAY), false, 'twice not heard: never again')
  assert.equal(m.ignoredRun, 2)
  m = ended(said(m, 't.b', T0 + WEEK, '2026-01-01'), 't.b', 'ignored', T0 + WEEK)
  assert.equal(m.ignoredRun, 0, 'the count starts again')
  assert.equal(m.quietUntil, T0 + 2 * WEEK, 'a week of quiet')
  assert.equal(may(m, LIM, T0 + 2 * WEEK - 1, '2026-01-02'), 'resting')
  assert.equal(may(m, LIM, T0 + 2 * WEEK, '2026-01-08'), '')
  assert.equal(ended({ ...m, ignoredRun: 2 }, 't.c', 'ok', T0).ignoredRun, 0, 'one heard starts the count again')
})

test('which tip: the person’s own first, then this page’s, then any page’s (ZS42)', () => {
  const tips = [
    { id: 't.m.any', kind: 'trick', text: 'x' },
    { id: 't.m.menu', page: '/merchant/menu', kind: 'trick', text: 'x', unless: ['used:menu_import'] },
    { id: 't.m.todo', kind: 'todo', text: 'x', if: ['todo:requests'] },
    { id: 't.m.later', page: '/merchant/menu', kind: 'trick', text: 'x', from: '2027-01-01' },
    { id: 't.m.go', page: '/merchant/orders', kind: 'trick', text: 'x', go: 'm.h.owner_only' },
  ]
  const m = fresh0()
  assert.equal(pick(tips, m, here('/merchant/menu'), T0).id, 't.m.menu')
  assert.equal(pick(tips, m, here('/merchant/menu', { holds: c => c === 'todo:requests' }), T0).id, 't.m.todo')
  assert.equal(pick(tips, m, here('/merchant/menu', { holds: c => c === 'used:menu_import' }), T0).id, 't.m.any', 'used already')
  assert.equal(pick(tips, m, here('/merchant/orders', { open: () => false }), T0).id, 't.m.any', 'one the person may not use is not said')
  assert.equal(pick(tips, m, here('/merchant/orders'), T0).id, 't.m.go')
  assert.equal(pick(tips, m, here('/merchant/orders', { there: t => t.id !== 't.m.go' }), T0).id, 't.m.any', 'what it points at is not on the page')
  const heard = ended(said(m, 't.m.menu', T0, '2026-12-25'), 't.m.menu', 'ok', T0)
  assert.equal(pick(tips, heard, here('/merchant/menu'), T0).id, 't.m.any')
  assert.equal(pick(tips, heard, here('/merchant/menu', { day: '2027-01-02' }), T0).id, 't.m.later', 'from its day on')
  const all = ['t.m.any', 't.m.menu', 't.m.later'].reduce((x, id) => ended(said(x, id, T0, '2027-01-02'), id, 'ok', T0), m)
  assert.equal(pick(tips, all, here('/merchant/menu', { day: '2027-01-02' }), T0), null)
})

// the tips as written, with the catalogs: a tip is about a page of its side,
// leads into an entry of its side, and every side's tips can be picked
const side = s => JSON.parse(readFileSync(new URL(`../../internal/help/tips/${s}.json`, import.meta.url), 'utf8'))
const cat = s => JSON.parse(readFileSync(new URL(`../../internal/help/catalog/${s}.json`, import.meta.url), 'utf8'))
const texts = JSON.parse(readFileSync(new URL('../../internal/help/texts.json', import.meta.url), 'utf8'))

test('the tips as written', () => {
  for (const s of ['customer', 'merchant', 'hq', 'work']) {
    const { tips } = side(s), ids = new Set(cat(s).entries.map(e => e.id))
    assert.ok(tips.length >= 1, s)
    for (const tp of tips) {
      assert.ok(!tp.go || ids.has(tp.go), `${tp.id}: ${tp.go}`)
      assert.equal(Object.keys(texts[tp.text] ?? {}).length, 12, `${tp.id}: twelve languages`)
      for (const l of Object.keys(texts[tp.text])) assert.ok(!/广告|优惠券|下单吧|好久/.test(texts[tp.text][l]), `${tp.id}: no selling (ZS43)`)
    }
    // with nothing heard, on a page of a tip, that page's tip comes first
    for (const tp of tips.filter(x => x.page && !x.if && !x.unless)) {
      const first = pick(tips, fresh0(), here(tp.page.replace(/:\w+/g, 'x')), T0)
      assert.ok(first && (first.page === tp.page), `${tp.id}: ${first?.id}`)
    }
  }
})
