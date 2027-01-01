// Run with: node --test tests/helperidle.test.mjs
// When the hippo speaks and what it says (src/help/idle.ts, src/help/quiet.ts,
// docs/HELPER_DESIGN.md §12) on a clock of the test's own: how long a stop is
// (ZS39), the quiet pages (ZS40), the order of the tips (ZS42), how many and
// how often (ZS44), what ends a tip (ZS45), a week of quiet (ZS46), 多一点 (ZS50),
// news once a week (ZS30), a holiday, a doze, looking for something (ZS29);
// and the real tips files with the catalogs they lead into.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { DAY, dozing, ended, fresh, fresh0, heard, holidayOf, isNews, limitsOf, localDay, looking, may, MIN, news, night, pick, said, stopped, unheard, WEEK } from '../src/help/idle.ts'
import { pageIs, pageRe, quietPage, shortRoute } from '../src/help/quiet.ts'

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
  // a part of the address that may be left out, there and not (review 1184f67 B57d-30)
  assert.ok(pageRe('/me/store-credit/:bid?').test('/me/store-credit'))
  assert.ok(pageRe('/me/store-credit/:bid?').test('/me/store-credit/7'))
  assert.ok(!pageRe('/me/store-credit/:bid?').test('/me/store-credit/7/x'))
  assert.equal(shortRoute('/homes/:tab(sale|biz)?'), '/homes/:tab?')
  assert.equal(shortRoute('/homes/:code((?:H|B)\\w{6})'), '/homes/:code')
  assert.equal(shortRoute('/mall/:cc([a-z]{2})/:city?'), '/mall/:cc/:city?')
  // by the route one is on: a home's own page is not the list with a tab
  assert.ok(pageIs('/homes/:tab?', '/homes', '/homes/:tab(sale|biz)?'))
  assert.ok(!pageIs('/homes/:tab?', '/homes/H123456', '/homes/:code(H\\w+)'))
  assert.ok(pageIs('/homes/:code', '/homes/H123456', '/homes/:code(H\\w+)'))
  assert.ok(pageIs('/o/:token', '/o/k3J9'), 'the route not known: as the address fits')
  assert.ok(pageIs('/merchant/menu', '/merchant/menu/', '/merchant/menu'))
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

test('news: sixty days from its day, one a week, the panel’s list and the placard (ZS30)', () => {
  const n1 = { id: 't.m.news.a', kind: 'news', text: 'x', from: '2026-12-25', go: 'm.p.a' }
  const n2 = { id: 't.m.news.b', kind: 'news', text: 'x', from: '2026-12-25', go: 'm.p.b' }
  const tips = [n1, n2, { id: 't.m.any', kind: 'trick', text: 'x' }]
  assert.equal(isNews(n1, '2026-12-24'), false, 'not before its day')
  assert.equal(isNews(n1, '2027-02-22'), true, 'day 59')
  assert.equal(isNews(n1, '2027-02-23'), false, 'day 60: not news')
  let m = ended(said(fresh0(), 't.m.any', T0, '2026-12-25'), 't.m.any', 'ok', T0)
  assert.equal(pick(tips, m, here('/merchant/menu'), T0).id, 't.m.news.a', 'after the tricks')
  m = ended(said(m, 't.m.news.a', T0, '2026-12-25'), 't.m.news.a', 'ok', T0)
  assert.equal(pick(tips, m, here('/merchant/menu'), T0 + DAY), null, 'one a week')
  assert.equal(pick(tips, m, here('/merchant/menu', { day: '2027-01-01' }), T0 + WEEK).id, 't.m.news.b')
  assert.deepEqual(news(tips, m, '2027-01-01', () => true).map(t => t.id), ['t.m.news.a', 't.m.news.b'], 'the panel lists both')
  assert.deepEqual(news(tips, m, '2027-01-01', go => go !== 'm.p.b').map(t => t.id), ['t.m.news.a'], 'not one the person may not use')
  assert.deepEqual(unheard(news(tips, m, '2027-01-01', () => true), m).map(t => t.id), ['t.m.news.b'], 'the placard: not seen yet')
  const h = heard(m, ['t.m.news.b'], T0 + DAY)
  assert.equal(unheard(news(tips, h, '2027-01-01', () => true), h).length, 0, 'seen in the panel')
  assert.equal(h.today, m.today, 'seen in the panel is not one of the day’s')
  assert.equal(news(tips, ended(h, 't.m.news.a', 'never', T0), '2027-01-01', () => true).length, 1, '这条别再说 leaves the list')
  // the platform's own: not after its last day (§12.9)
  const short = { ...n1, id: 't.m.pf.3', until: '2027-01-10' }
  assert.equal(isNews(short, '2027-01-10'), true, 'its last day')
  assert.equal(isNews(short, '2027-01-11'), false, 'over')
  const trick = { id: 't.m.pf.4', kind: 'trick', text: 'x', until: '2026-12-31' }
  assert.equal(pick([trick], fresh0(), here('/merchant/menu', { day: '2026-12-31' }), T0)?.id, 't.m.pf.4')
  assert.equal(pick([trick], fresh0(), here('/merchant/menu', { day: '2027-01-01' }), T0), null, 'not after until')
})

test('a holiday, a doze, and looking for something (ZS42, ZS29)', () => {
  const hs = [{ id: 'h.christmas', days: ['12-25'], text: 'x' }, { id: 'h.spring', days: ['2027-02-06', '2028-01-26'], text: 'x' }]
  assert.equal(holidayOf(hs, '2026-12-25')?.id, 'h.christmas')
  assert.equal(holidayOf(hs, '2027-12-25')?.id, 'h.christmas', 'every year')
  assert.equal(holidayOf(hs, '2027-02-06')?.id, 'h.spring')
  assert.equal(holidayOf(hs, '2028-02-06'), null, 'a lunar day moves')
  // by country (§12.9): where it is greeted; nowhere known, only the ones of everywhere
  const eid = [{ id: 'h.eid', days: ['2027-03-10'], text: 'x', countries: ['MY', 'ID'] }, { id: 'h.pf.2', days: ['03-10'], text: 'y' }]
  assert.equal(holidayOf(eid, '2027-03-10', 'MY')?.id, 'h.eid')
  assert.equal(holidayOf(eid, '2027-03-10', 'PH')?.id, 'h.pf.2', 'not in the Philippines')
  assert.equal(holidayOf(eid, '2027-03-10')?.id, 'h.pf.2', 'no country known')
  const c = { act: T0, page: T0, back: 0 }
  assert.equal(dozing(c, 'customer', T0 + 2 * MIN - 1), false)
  assert.equal(dozing(c, 'customer', T0 + 2 * MIN), true, 'a customer: two minutes')
  assert.equal(dozing(c, 'merchant', T0 + 2 * MIN), false)
  assert.equal(dozing(c, 'merchant', T0 + 5 * MIN), true, 'the back office: five')
  const at = (k, s) => ({ k, at: T0 + s * 1000 })
  assert.equal(looking([at('group', 0), at('group', 5)], T0 + 6000), false)
  assert.equal(looking([at('group', 0), at('group', 5), at('group', 9)], T0 + 10_000), true, 'three menu groups')
  assert.equal(looking([at('group', 0), at('group', 15), at('group', 25)], T0 + 25_000), false, 'not in 20 seconds')
  assert.equal(looking([at('tab', 0), at('tab', 2), at('tab', 4)], T0 + 5000), false)
  assert.equal(looking([at('tab', 0), at('tab', 2), at('tab', 4), at('tab', 6)], T0 + 7000), true, 'four tabs')
  const stuck = said(fresh0(), 't.any.stuck', T0, '2026-12-25')
  assert.equal(fresh(ended(stuck, 't.any.stuck', 'ok', T0).seen['t.any.stuck'], T0 + MIN, 'stuck'), true, '找什么 again another time')
  assert.equal(fresh(ended(stuck, 't.any.stuck', 'never', T0).seen['t.any.stuck'], T0 + MIN, 'stuck'), false, 'until 这条别再说')
  assert.equal(pick([{ id: 't.any.stuck', kind: 'stuck', text: 'x' }], fresh0(), here('/merchant/menu'), T0), null, 'never picked for a stop')
})

// the tips as written, with the catalogs: a tip is about a page of its side,
// leads into an entry of its side, and every side's tips can be picked
const side = s => JSON.parse(readFileSync(new URL(`../../internal/help/tips/${s}.json`, import.meta.url), 'utf8'))
const cat = s => JSON.parse(readFileSync(new URL(`../../internal/help/catalog/${s}.json`, import.meta.url), 'utf8'))
const texts = JSON.parse(readFileSync(new URL('../../internal/help/texts.json', import.meta.url), 'utf8'))

test('the tips as written', () => {
  const { holidays } = JSON.parse(readFileSync(new URL('../../internal/help/tips/holidays.json', import.meta.url), 'utf8'))
  for (const h of holidays) assert.equal(Object.keys(texts[h.text] ?? {}).length, 12, `${h.id}: twelve languages`)
  assert.equal(holidayOf(holidays, '2026-12-25')?.id, 'h.christmas')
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
