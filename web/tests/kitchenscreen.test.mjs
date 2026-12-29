// The kitchen screen's rules (docs/KITCHEN_SCREEN_DESIGN.md, kitchenScreen.ts):
// the timer and its colour, the order of the tickets, how a line reads, the
// summary, the columns and the kept settings.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { atStation, byDue, changeWord, clock, columns, lineBits, readSettings, rushedAt, summary, ticketLines, timerStart, tone } from '../src/kitchenScreen.ts'

const line = (id, more = {}) => ({ id, item_id: id, name: 'n' + id, name_en: '', qty: 1, options: [], note: '', needs_prep: true, prep_status: 'pending',
  station_id: null, station_name: '', batch_seq: 1, batch_source: '', served_at: null, basket: 1, ...more })
const order = (more = {}) => ({ id: 1, service_type: 'pickup', items: [], created_at: '2026-12-29T08:00:00Z', accepted_at: '2026-12-29T08:01:00Z',
  release_at: null, ...more })

test('the header turns yellow at two thirds of the target and red past it (KS3)', () => {
  const min = 60000
  assert.equal(tone(9 * min, 15), 'ok')
  assert.equal(tone(10 * min, 15), 'warn')
  assert.equal(tone(15 * min, 15), 'warn')
  assert.equal(tone(15 * min + 1000, 15), 'late')
  assert.equal(tone(-5000, 15), 'ok')
})

test('the timer reads minutes:seconds', () => {
  assert.equal(clock(845000), '14:05')
  assert.equal(clock(5000), '00:05')
  assert.equal(clock(-1), '00:00')
  assert.equal(clock(101 * 60000), '101′')
})

test('a pickup counts from when it reached the kitchen, a table from its earliest round still cooking (KS4)', () => {
  assert.equal(timerStart(order(), []), Date.parse('2026-12-29T08:01:00Z'))
  assert.equal(timerStart(order({ release_at: '2026-12-29T09:00:00Z' }), []), Date.parse('2026-12-29T09:00:00Z'), 'a scheduled order from when it is due to start')
  const dine = order({ service_type: 'dine_in' })
  const lines = [
    line(1, { prep_status: 'ready', kitchen_at: '2026-12-29T08:10:00Z' }),
    line(2, { kitchen_at: '2026-12-29T08:30:00Z', batch_seq: 2 }),
    line(3, { kitchen_at: '2026-12-29T08:40:00Z', batch_seq: 3 }),
  ]
  assert.equal(timerStart(dine, lines), Date.parse('2026-12-29T08:30:00Z'), 'the first round is made: the second counts')
  assert.equal(timerStart(dine, [lines[0]]), Date.parse('2026-12-29T08:10:00Z'), 'all made: the earliest')
})

test('rushed first, then by when due, then by number; cancelled before all (KS15)', () => {
  const k = (id, more) => ({ id, cancelled: false, rush: null, start: 0, seq: id, ...more })
  const list = [k(1, { start: 300 }), k(2, { start: 100 }), k(3, { start: 900, rush: 50 }), k(4, { start: 100, seq: 1 }), k(5, { cancelled: true, start: 999 }), k(6, { rush: 20, start: 999 })]
  assert.deepEqual(list.sort(byDue).map(x => x.id), [5, 6, 3, 4, 2, 1])
})

test('a rush counts only on a line still to make', () => {
  assert.equal(rushedAt([line(1, { rush_at: '2026-12-29T08:00:00Z', prep_status: 'ready' })]), null)
  assert.equal(rushedAt([line(1, { rush_at: '2026-12-29T08:05:00Z' }), line(2, { rush_at: '2026-12-29T08:02:00Z' })]), Date.parse('2026-12-29T08:02:00Z'))
})

test('a station sees its own lines; "none" the lines to make that no station has', () => {
  const o = order({ items: [line(1, { station_id: 7 }), line(2), line(3, { needs_prep: false, prep_status: 'ready' }), line(4, { prep_status: 'cancelled', station_id: 7 })] })
  assert.deepEqual(ticketLines(o, 7).map(i => i.id), [1])
  assert.deepEqual(ticketLines(o, 'none').map(i => i.id), [2])
  assert.deepEqual(ticketLines(o, 'all').map(i => i.id), [1, 2, 3])
  assert.equal(atStation(line(9, { station_id: 3 }), 'all'), true)
})

test('a line reads its values only, changes and notes in red, extras as additions (KS6, KS7)', () => {
  const w = { option: o => o.name, extra: n => '加 ' + n }
  const bits = lineBits({
    options: [{ group: '辣度', group_en: '', name: '中辣', name_en: '', price_delta: 0 }, { group: '加料', group_en: '', name: '珍珠', name_en: '', price_delta: 1500, topping: true, qty: 2 }],
    note_tags: [{ id: 1, group: '冰量', name: '少冰' }, { id: 2, group: '甜度', name: '正常糖' }, { id: 3, group: '备注', name: '分开装', note: true }],
    note: ' 不要葱 ',
  }, w)
  assert.deepEqual(bits, [
    { text: '中辣', red: false }, { text: '少冰', red: true }, { text: '正常糖', red: false },
    { text: '加 珍珠 ×2', red: true }, { text: '分开装', red: true, note: true }, { text: '不要葱', red: true, note: true },
  ])
  assert.ok(changeWord('No onions') && changeWord('extra cheese') && changeWord('去冰'))
  assert.ok(!changeWord('Large') && !changeWord('中杯') && !changeWord('Medium'))
})

test('the summary counts servings still to make, most first (KS19, KS21)', () => {
  const lines = [line(1, { name: '盐酥鸡', qty: 2 }), line(2, { name: '卤肉饭', qty: 1 }), line(3, { name: '盐酥鸡', qty: 3 }), line(4, { name: '卤肉饭', prep_status: 'ready', qty: 9 }),
    line(5, { name: '水', needs_prep: false, prep_status: 'ready' })]
  assert.deepEqual(summary(lines, i => i.name), [{ name: '盐酥鸡', qty: 5 }, { name: '卤肉饭', qty: 1 }])
})

test('as many columns as fit, or the number set (KS18, KS26)', () => {
  assert.equal(columns(1920, 'l', 0), 5)
  assert.equal(columns(1180, 'm', 0), 3)
  assert.equal(columns(1024, 'm', 0), 3)
  assert.equal(columns(390, 'xl', 0), 1)
  assert.equal(columns(1920, 'l', 4), 4)
})

test('kept settings: anything unreadable is the default; a narrow screen starts on 中', () => {
  assert.deepEqual(readSettings(null), { font: 'l', cols: 0, theme: 'auto', names: 'one', taps: 1, fresh: true, rush: true, void: true })
  assert.equal(readSettings({}, 1024).font, 'm')
  const s = readSettings({ font: 'xl', cols: 9, theme: 'dark', names: 'two', taps: 2, fresh: false, rush: 'x' }, 1024)
  assert.deepEqual(s, { font: 'xl', cols: 0, theme: 'dark', names: 'two', taps: 2, fresh: false, rush: true, void: true })
})
