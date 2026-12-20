// The platform's template review page, what it works out of the report
// (src/views/admin/themeAdmin.ts; docs/STORE_THEME_DESIGN.md §17.11).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { failures, mix, notesBy, problems, stateTag, wall } from '../src/views/admin/themeAdmin.ts'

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
