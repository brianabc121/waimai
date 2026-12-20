// The platform's template review page, what it works out of the report
// (src/views/admin/themeAdmin.ts; docs/STORE_THEME_DESIGN.md §17.11).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { alertText, bad, badLine, failures, mix, notesBy, pct, problems, seconds, readable, stateTag, trialChecks, waiting, wall } from '../src/views/admin/themeAdmin.ts'

const run = (fixture, device, preset, found = []) => ({ fixture, device, preset, shot: `shots/x/${fixture}.${device}.${preset}.png`, found })
const report = {
  key: 'x', version: '1.0.0', quick: false, pass: false, at: '2026-12-20T15:00:00Z',
  static: { found: [{ rule: 'MB12', text: 'its code is about 61 KB' }] },
  runs: [run('T01', 'phone', 'dark'), run('T01', 'desktop', 'dark', [{ rule: 'MB8', text: 'the page is 1500 px wide' }]), run('T09', 'phone', 'light')],
  notes: [{ rule: 'MB11', text: '120 add buttons smaller than 40×40' }, { rule: 'MB11', text: '124 add buttons smaller than 40×40' }, { rule: 'MB20', text: 'no lazy pictures' }],
  found: [{ rule: 'MB9', text: 'performance 52 on a phone', device: 'phone' }],
  quality: null,
}

test('what failed, where', () => {
  const f = failures(report)
  assert.deepEqual(f.map(x => [x.rule, x.where]), [['MB12', 'file'], ['MB9', 'phone'], ['MB8', 'T01 · desktop · dark']])
})

test('suggestions alike are one line, counted', () => {
  assert.deepEqual(notesBy(report).map(n => [n.rule, n.n]), [['MB11', 2], ['MB20', 1]])
})

test('the wall keeps what the filter asks for', () => {
  assert.equal(wall(report, { device: '', fixture: '', preset: '', bad: false }).length, 3)
  assert.deepEqual(wall(report, { device: 'phone', fixture: '', preset: '', bad: false }).map(r => r.fixture), ['T01', 'T09'])
  assert.deepEqual(wall(report, { device: '', fixture: '', preset: '', bad: true }).map(r => r.device), ['desktop'])
  assert.equal(wall(report, { device: '', fixture: 'T09', preset: 'dark', bad: false }).length, 0)
})

test('problems, trades and states', () => {
  assert.equal(problems({ MB10: 'ok', MB13: '', MB21: 'copied', MB23: 'typos' }), 2)
  assert.deepEqual(mix(['food', 'food', 'drinks', '']), { n: 4, t: 2 })
  assert.equal(stateTag('blocked'), 'bad')
  assert.equal(stateTag('listed'), 'ok')
})

test('the numbers since it went live (§17.13)', () => {
  const n = (opens, errors, fallbacks) => ({ opens, errors, fallbacks, adds: 0, checkouts: 0, p75_ms: 0 })
  assert.equal(bad(n(200, 1, 3)), 3, 'a template that throws gives way too')
  assert.equal(bad(n(200, 2, 0)), 2, 'classic does not give way')
  assert.equal(badLine(n(200, 0, 3)), true)
  assert.equal(badLine(n(200, 0, 2)), false, '1% is not past the line')
  assert.equal(badLine(n(199, 0, 50)), false, 'fewer than 200 opens')
  assert.equal(pct(3, 200), '1.5%'); assert.equal(pct(1, 3), '33.3%'); assert.equal(pct(1, 0), '')
  assert.equal(seconds(1840), '1.8 s'); assert.equal(seconds(0), '')
})

test('the number on the menu and the alerts in words', () => {
  const themes = [{ review: 'waiting', state: 'new' }, { review: 'waiting', state: 'blocked' }, { review: 'passed', state: 'listed' }, { review: 'waiting', state: 'dev', dev: true }]
  assert.equal(waiting(themes), 1)
  assert.equal(waiting(themes, [{ read_at: null }, { read_at: '2026-12-20T10:00:00Z' }]), 2)
  const tr = (k, v) => k + ' ' + JSON.stringify(v)
  assert.equal(alertText({ kind: 'blocked', version: '1.1.0', facts: { opens: 200, bad: 3, stores: 12 } }, '夜宵', tr),
    'ad.th.al.blocked {"n":"夜宵","v":"1.1.0","o":200,"b":3,"p":"1.5%","s":12}')
  assert.equal(alertText({ kind: 'conversion', version: '1.1.0', facts: { adds: 60, checkouts: 15, week_adds: 40, week_checkouts: 20, drop: 50 } }, '夜宵', tr),
    'ad.th.al.conversion {"n":"夜宵","p":"25.0%","w":"50.0%","d":50}')
})

test('a trial held to classic over the same days (§8.6, §17.14)', () => {
  const n = (o = {}) => ({ opens: 0, errors: 0, fallbacks: 0, adds: 0, checkouts: 0, p75_ms: 0, ...o })
  const classic = n({ opens: 5000, adds: 1000, checkouts: 400 })
  assert.deepEqual(trialChecks(n(), classic), { bad: null, conv: null, p75: null }, 'no numbers yet')
  // 2 of 400 broke = 0.5%: not under it; 1 of 400 is
  assert.equal(trialChecks(n({ opens: 400, errors: 2 }), classic).bad, false)
  assert.equal(trialChecks(n({ opens: 400, fallbacks: 1 }), classic).bad, true)
  // classic 40% from the cart to checkout: 34% is 85% of it, 33% is not
  assert.equal(trialChecks(n({ adds: 100, checkouts: 34 }), classic).conv, true)
  assert.equal(trialChecks(n({ adds: 100, checkouts: 33 }), classic).conv, false)
  assert.equal(trialChecks(n({ adds: 100, checkouts: 33 }), n()).conv, null, 'classic has nothing to hold it to')
  assert.equal(trialChecks(n({ p75_ms: 3000 }), classic).p75, true)
  assert.equal(trialChecks(n({ p75_ms: 3001 }), classic).p75, false)
})

test('a colour scheme is added when every pair reads well (§17.15)', () => {
  const pair = ok => ({ fg: 'ink', bg: 'bg', min: 4.5, ratio: ok ? 7 : 2, ok })
  assert.equal(readable([]), false, 'not checked yet')
  assert.equal(readable([pair(true), pair(true)]), true)
  assert.equal(readable([pair(true), pair(false)]), false)
})
