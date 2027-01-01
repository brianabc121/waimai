// The kitchen screen's rules (docs/KITCHEN_SCREEN_DESIGN.md, kitchenScreen.ts):
// the timer and its colour, the order of the tickets, how a line reads, the
// summary, the columns and the kept settings.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'
import { allDay, allergyParts, atStation, byDue, changeWord, clock, columns, darkOn, expoColumns, goneHere, hasAllergy, lineBits, listener, nextAfter, pickVoice, readPick, readSettings, recallable, rushedAt, sameOrder, samePick, sharedNotes, spokenNo, stationDots, summary, ticketLines, timerStart, tone, voidHere } from '../src/kitchenScreen.ts'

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
  // accepted after that: from then, not already late as it appears (review 1184f67 F32-9)
  assert.equal(timerStart(order({ release_at: '2026-12-29T07:46:00Z' }), []), Date.parse('2026-12-29T08:01:00Z'), 'due to start at 07:46, accepted at 08:01')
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

test('a screen sees the lines of its stations; null the lines to make that no station has (KS1)', () => {
  const o = order({ items: [line(1, { station_id: 7 }), line(2), line(3, { needs_prep: false, prep_status: 'ready' }), line(4, { prep_status: 'cancelled', station_id: 7 }), line(5, { station_id: 8 })] })
  assert.deepEqual(ticketLines(o, [7]).map(i => i.id), [1])
  assert.deepEqual(ticketLines(o, [null]).map(i => i.id), [2])
  assert.deepEqual(ticketLines(o, [7, 8]).map(i => i.id), [1, 5])
  assert.deepEqual(ticketLines(o, [8, null]).map(i => i.id), [2, 5])
  assert.deepEqual(ticketLines(o, 'all').map(i => i.id), [1, 2, 3, 5])
  assert.equal(atStation(line(9, { station_id: 3 }), 'all'), true)
  assert.ok(samePick([7, 8], [8, 7]) && samePick('all', 'all') && !samePick('all', [7]) && !samePick([7], [7, null]))
})

test('a kept pick: one station of an older screen, a list, or all when nothing known is left', () => {
  assert.deepEqual(readPick('none'), [null])
  assert.deepEqual(readPick(7), [7])
  assert.deepEqual(readPick([7, null, 7, 'x']), [7, null])
  assert.equal(readPick('all'), 'all')
  assert.equal(readPick([]), 'all')
  assert.deepEqual(readPick([7, 9], [9]), [9])
  assert.equal(readPick([7], [9]), 'all')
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

test('a name that only begins like a change is not one (review 1184f67 F32-25)', () => {
  for (const x of ['去骨鸡腿', '去壳虾仁', '多肉葡萄', '多多绿茶', '多春鱼', '加州卷', '加大', '加长', '无骨鸡爪', '無骨雞爪', '无花果', '少年套餐', '走地鸡', '免费汤', 'Extra large', 'No. 1 set', 'Norway salmon'])
    assert.equal(changeWord(x), false, x)
  for (const x of ['去冰', '去葱', '去皮', '多糖', '多冰', '多加辣', '加辣', '加蛋', '加量', '少辣', '少冰', '无糖', '無糖', '走葱', '免辣', '别放香菜', '不要葱', 'No ice', 'no onion', 'Extra spicy', 'Less sugar'])
    assert.equal(changeWord(x), true, x)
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
  assert.deepEqual(readSettings(null), { kind: 'all', font: 'l', cols: 0, theme: 'auto', names: 'one', taps: 1, fresh: true, rush: true, void: true, voice: false })
  assert.equal(readSettings({}, 1024).font, 'm')
  const s = readSettings({ kind: 'expo', font: 'xl', cols: 9, theme: 'dark', names: 'two', taps: 2, fresh: false, rush: 'x' }, 1024)
  assert.deepEqual(s, { kind: 'expo', font: 'xl', cols: 0, theme: 'dark', names: 'two', taps: 2, fresh: false, rush: true, void: true, voice: false })
})

test('a station\'s screen is dark unless set light; the others light unless set dark (Q5)', () => {
  assert.equal(darkOn({ kind: 'cook', theme: 'auto' }), true)
  assert.equal(darkOn({ kind: 'cook', theme: 'light' }), false)
  assert.equal(darkOn({ kind: 'all', theme: 'auto' }), false)
  assert.equal(darkOn({ kind: 'expo', theme: 'dark' }), true)
})

test('the summary view: one card a good, the same choices together, a note on its own row, where each comes from (KS20)', () => {
  const w = { name: i => i.name, label: o => '#' + o.day_seq, bits: i => lineBits(i, { option: o => o.name, extra: n => '加 ' + n }) }
  const spicy = [{ group: '辣度', group_en: '', name: '中辣', name_en: '', price_delta: 0 }]
  const mild = [{ group: '辣度', group_en: '', name: '微辣', name_en: '', price_delta: 0 }]
  const a = order({ id: 1, day_seq: 3, items: [line(1, { name: '盐酥鸡', qty: 2, options: spicy }), line(2, { name: '卤肉饭', qty: 3 })] })
  const b = order({ id: 2, day_seq: 4, items: [line(3, { name: '盐酥鸡', options: spicy, prep_status: 'preparing' }), line(4, { name: '盐酥鸡', options: mild }),
    line(5, { name: '盐酥鸡', options: mild, note: '不要九层塔' }), line(6, { name: '卤肉饭', prep_status: 'ready', qty: 5 })] })
  const c = order({ id: 3, day_seq: 5, items: [line(7, { name: '卤肉饭', qty: 2 })] })
  const cards = allDay([{ o: a, lines: a.items, start: 100 }, { o: b, lines: b.items, start: 50 }, { o: c, lines: c.items, start: 10 }], w)
  assert.deepEqual(cards.map(x => [x.name, x.qty]), [['卤肉饭', 5], ['盐酥鸡', 5]])   // 5 each: the rice of #5 has waited longest (10)
  const [rice, chicken] = cards
  assert.equal(chicken.since, 50)
  assert.deepEqual(chicken.rows.map(r => [r.label, r.qty, r.red]), [['中辣', 3, false], ['微辣', 1, false], ['微辣 ✎不要九层塔', 1, true]])
  assert.deepEqual(chicken.rows[0].refs, [{ order: 1, label: '#3', qty: 2, started: false }, { order: 2, label: '#4', qty: 1, started: true }])
  assert.deepEqual(rice.rows.map(r => [r.label, r.qty, r.refs.map(x => x.label + '×' + x.qty)]), [['', 5, ['#3×3', '#5×2']]])
})

test('the summary view says the note of a whole round and of a whole order: with the good, apart from the plain ones (review 1184f67 F32-10)', () => {
  const w = { name: i => i.name, label: o => '#' + o.day_seq, bits: (i, o) => [...lineBits(i, { option: x => x.name, extra: n => '加 ' + n }), ...sharedNotes(i, o.note ?? '')] }
  const rice = (id, qty, more) => line(id, { name: '卤肉饭', qty, ...more })
  const a = order({ id: 1, day_seq: 3, service_type: 'dine_in', items: [rice(1, 1, { round_tags: ['花生过敏'] }), rice(2, 1, { round_tags: ['花生过敏'] })] })
  const b = order({ id: 2, day_seq: 5, items: [rice(3, 3)] })
  const c = order({ id: 3, day_seq: 6, note: '少放油', items: [rice(4, 2), rice(5, 1, { note: '不要葱' })] })
  const [card] = allDay([a, b, c].map(o => ({ o, lines: o.items, start: 0 })), w)
  assert.equal(card.qty, 8)
  assert.deepEqual(card.rows.map(r => [r.label, r.qty, r.red, r.allergy, r.refs.map(x => `${x.label}×${x.qty}`)]), [
    ['', 3, false, false, ['#5×3']],
    ['✎花生过敏', 2, true, true, ['#3×2']],
    ['✎少放油', 2, true, false, ['#6×2']],
    ['✎不要葱 ✎少放油', 1, true, false, ['#6×1']],
  ])
})

test('同单还有: the lines to make at other stations by station, and those made (KS13)', () => {
  const o = order({ items: [line(1, { station_id: 7 }), line(2, { station_id: 8, qty: 2 }), line(3, { station_id: 8 }), line(4, { station_id: 9, prep_status: 'ready' }),
    line(5, { needs_prep: false, prep_status: 'ready' }), line(6, { prep_status: 'cancelled', station_id: 8 })] })
  const s = sameOrder(o, [7])
  assert.deepEqual(s.open.map(g => [g.station, g.lines.map(i => i.id)]), [[8, [2, 3]]])
  assert.deepEqual(s.made.map(i => i.id), [4])
  assert.deepEqual(sameOrder(o, 'all'), { open: [], made: [] })
  assert.deepEqual(sameOrder(order({ items: [line(1, { station_id: 7 })] }), [7]), { open: [], made: [] })
})

test('↶ 刚做好: the tickets made here last and not packed or served, the latest first, ten at most (KS14)', () => {
  const at = m => `2026-12-29T08:${String(m).padStart(2, '0')}:00Z`
  const o = (id, more, items) => order({ id, acceptance_status: 'accepted', packing_status: 'ready_to_pack', items, ...more })
  const list = [
    o(1, {}, [line(1, { station_id: 7, prep_status: 'ready', ready_at: at(5) })]),
    o(2, {}, [line(2, { station_id: 7, prep_status: 'ready', ready_at: at(9) }), line(3, { station_id: 8 })]),
    o(3, { packing_status: 'packed' }, [line(4, { station_id: 7, prep_status: 'ready', ready_at: at(10) })]),
    o(4, {}, [line(5, { station_id: 7, prep_status: 'ready', ready_at: at(11) }), line(6, { station_id: 7 })]),
    o(5, { service_type: 'dine_in', packing_status: 'none' }, [line(7, { station_id: 7, prep_status: 'ready', ready_at: at(7) }), line(8, { station_id: 7, prep_status: 'ready', served_at: at(8) })]),
    o(6, { acceptance_status: 'cancelled' }, [line(9, { station_id: 7, prep_status: 'ready', ready_at: at(12) })]),
  ]
  assert.deepEqual(recallable(list, [7]).map(x => [x.o.id, x.lines.map(i => i.id)]), [[2, [2]], [5, [7]], [1, [1]]])
  assert.deepEqual(recallable(list, [7], 1).map(x => x.o.id), [2])
})

test('the packing counter: a dot a station, the order waiting, packed, handed over, the tables to serve (KS23–KS25)', () => {
  const o = order({ items: [line(1, { station_id: 7, prep_status: 'ready' }), line(2, { station_id: 8, prep_status: 'preparing' }), line(3, { station_id: 8 }),
    line(4, { station_id: 9 }), line(5), line(6, { needs_prep: false, prep_status: 'ready' })] })
  assert.deepEqual(stationDots(o, [9, 8, 7, 6]), [{ station: 9, dot: 'todo' }, { station: 8, dot: 'doing' }, { station: 7, dot: 'done' }, { station: null, dot: 'todo' }])
  const st = (id, more) => order({ id, acceptance_status: 'accepted', ...more })
  const cols = expoColumns([st(1, { packing_status: 'waiting_items' }), st(2, { packing_status: 'ready_to_pack' }), st(3, { packing_status: 'packed' }),
    st(4, { packing_status: 'packed', acceptance_status: 'cancelled' }), st(5, { service_type: 'dine_in', packing_status: 'none', items: [line(9, { prep_status: 'ready' })] }),
    st(6, { service_type: 'dine_in', packing_status: 'none', items: [line(10)] })])
  assert.deepEqual(Object.fromEntries(Object.entries(cols).map(([k, v]) => [k, v.map(x => x.id)])), { wait: [1], pack: [2], hand: [3], serve: [5] })
  // the tables rushed come first, the one rushed earliest before (review 1184f67 F32-29)
  const made = (id, rush_at) => st(id, { service_type: 'dine_in', packing_status: 'none', items: [line(id * 10, { prep_status: 'ready', rush_at })] })
  assert.deepEqual(expoColumns([made(1, null), made(2, '2026-12-29T08:20:00Z'), made(3, null), made(4, '2026-12-29T08:10:00Z')]).serve.map(o => o.id), [4, 2, 1, 3])
})

// ---- what a screen is told of (review 1184f67 F32-3 to F32-6, F32-16, F32-17) ----

const FRY = 7, HOT = 8
const live = (id, items, more = {}) => order({ id, day_seq: id, acceptance_status: 'accepted', packing_status: 'waiting_items', items, ...more })
const can = id => line(id, { needs_prep: false, prep_status: 'ready' })
const RUSH = '2026-12-29T08:30:00Z'
// said: what a board tells this screen, in short
const said = n => [...n.fresh.map(x => `${x.kind} ${x.o.id}`), ...n.rush.map(x => `rush ${x.it.id}`), ...n.voids.map(x => `void ${x.v.id}`), ...n.gone.map(o => `gone ${o.id}`)]
const ears = () => { const hear = listener(); return (orders, st = 'all', pass = true) => said(hear(orders, st, pass, [FRY, HOT])) }

test('the first board is only remembered; then a new order is told once', () => {
  const hear = ears(), a = live(1, [line(1)])
  assert.deepEqual(hear([a]), [])
  assert.deepEqual(hear([a, live(2, [line(2), line(3)])]), ['new 2'])
  assert.deepEqual(hear([a, live(2, [line(2), line(3)])]), [])
})

test('other stations picked: what was there long ago is not told as new, nor an old rush (F32-3)', () => {
  const hear = ears()
  const board = [live(1, [line(1, { station_id: FRY })]), live(2, [line(2, { station_id: HOT, rush_at: RUSH })]), live(3, [line(3, { station_id: HOT })])]
  assert.deepEqual(hear([], [FRY], false), [])
  assert.deepEqual(hear(board, [FRY], false), ['new 1'], 'the other station\'s are not this screen\'s')
  assert.deepEqual(hear(board, [HOT], false), [], 'and were there before it was picked')
  assert.deepEqual(hear(board, 'all', false), [])
  assert.deepEqual(hear([...board, live(4, [line(4, { station_id: HOT })])], [HOT], false), ['new 4'])
})

test('a line made and taken back tells neither its order nor its rush again (F32-3)', () => {
  const hear = ears(), at = prep_status => [live(1, [line(1, { rush_at: RUSH, prep_status })])]
  hear([])
  assert.deepEqual(hear(at('pending')), ['new 1', 'rush 1'])
  assert.deepEqual(hear(at('ready')), [])
  assert.deepEqual(hear(at('preparing')), [])
  assert.deepEqual(hear([live(1, [line(1, { rush_at: '2026-12-29T08:45:00Z', prep_status: 'preparing' })])]), ['rush 1'], 'rushed once more')
})

test('a table\'s next round, an add-on and an order sent back to the kitchen are told (F32-4, as brian chose)', () => {
  const hear = ears()
  const table = (...items) => live(1, items, { service_type: 'dine_in', packing_status: 'none' })
  hear([table(line(1))])
  assert.deepEqual(hear([table(line(1, { prep_status: 'ready', served_at: '2026-12-29T08:20:00Z' }))]), [])
  assert.deepEqual(hear([table(line(1, { prep_status: 'ready', served_at: '2026-12-29T08:20:00Z' }), line(2, { batch_seq: 2 }))]), ['new 1'], 'round 2 is a ticket of its own')
  const rest = [table(line(2, { batch_seq: 2 }))]
  assert.deepEqual(hear([...rest, live(5, [line(50)])]), ['new 5'])
  assert.deepEqual(hear([...rest, live(5, [line(50), line(51, { batch_seq: 2 })])]), ['add 5'])
  const back = at => live(5, [line(50, { prep_status: 'preparing' }), line(51, { prep_status: 'preparing' })], { sent_back: { to: 'kitchen', at, by: '' } })
  assert.deepEqual(hear([...rest, back('2026-12-29T09:00:00Z')]), ['back 5'])
  assert.deepEqual(hear([...rest, back('2026-12-29T09:00:00Z')]), [], 'once')
  assert.deepEqual(hear([...rest, back('2026-12-29T09:30:00Z')]), ['back 5'], 'and the next time it is sent back')
  assert.deepEqual(hear([...rest, live(5, [line(50, { prep_status: 'ready' }), line(51, { prep_status: 'ready' })], { sent_back: { to: 'pack', at: '2026-12-29T09:40:00Z', by: '' } })]), [], 'only to be packed again')
})

test('a line moved here from another station is new here, not where everything is shown', () => {
  const at = station_id => [live(1, [line(1, { station_id })])]
  for (const [pick, want] of [[[HOT], ['new 1']], ['all', []], [[FRY, HOT], []], [[FRY], []]]) {
    const hear = ears()
    hear(at(FRY), pick, false)
    assert.deepEqual(hear(at(HOT), pick, false), want, String(pick))
  }
})

test('an order of cans only is told where the pass is, not at a station; one with goods to make only once (F32-16)', () => {
  const cans = live(1, [can(1), can(2)], { packing_status: 'ready_to_pack' }), mixed = live(2, [line(3, { station_id: HOT }), can(4)])
  const pass = ears(), cook = ears(), all = ears()
  for (const h of [pass, cook, all]) h([])
  assert.deepEqual(pass([cans, mixed]), ['new 1', 'new 2'])
  assert.deepEqual(cook([cans, mixed], 'all', false), ['new 2'])
  assert.deepEqual(all([cans, mixed], [FRY], true), ['new 1'], 'the all-in-one screen looking at the fryer: the cans wait on its other side')
  const made = live(2, [line(3, { station_id: HOT, prep_status: 'ready' }), can(4)])
  assert.deepEqual(all([cans, made], [FRY], true), [], 'its can is no news once the rest is made')
  const drinks = live(3, [line(5, { station_id: HOT }), can(6)], { service_type: 'dine_in', packing_status: 'none' })
  assert.deepEqual(all([cans, made, drinks], [FRY], true), ['new 3'], 'a table\'s can waits for nothing: it goes to the table now')
})

test('a void is told at its station, everywhere when no screen has its station (F32-6)', () => {
  const v = (id, station_id) => ({ id, station_id, needs_ack: true, ack_at: null })
  for (const [at, pick, here] of [[HOT, [FRY], false], [HOT, [HOT], true], [HOT, [FRY, HOT], true], [HOT, 'all', true], [null, [FRY], true], [99, [FRY], true]])
    assert.equal(voidHere(v(1, at), pick, [FRY, HOT]), here, `${at} at ${pick}`)
  const hear = ears(), board = (...voids) => [live(1, [line(1, { station_id: FRY })], { voids })]
  hear(board(), [FRY], false)
  assert.deepEqual(hear(board(v(1, HOT)), [FRY], false), [], 'the hot kitchen\'s noodles are not the fryer\'s')
  assert.deepEqual(hear(board(v(1, HOT), v(2, FRY), v(3, null)), [FRY], false), ['void 2', 'void 3'])
  assert.deepEqual(hear(board({ ...v(4, FRY), needs_ack: false }), [FRY], false), [], 'not started: nobody has to say got it')
})

test('a cancelled order is told where something of it was made, and of cans only where the pass is (F32-5, F32-6, F32-17)', () => {
  const off = (id, ...items) => live(id, items, { acceptance_status: 'cancelled' })
  const hot = off(1, line(1, { station_id: HOT })), cans = off(2, can(2))
  for (const [o, pick, pass, want] of [[hot, [FRY], false, false], [hot, [HOT], false, true], [hot, [FRY], true, false], [hot, 'all', true, true], [cans, 'all', false, false], [cans, 'all', true, true], [cans, [FRY], true, true]])
    assert.equal(goneHere(o, pick, pass), want, `order ${o.id} at ${pick}, pass ${pass}`)
  assert.equal(goneHere(live(3, [line(3)]), 'all', true), false, 'not cancelled')
  const hear = ears()
  hear([live(1, [line(1, { station_id: HOT })])], [FRY], false)
  assert.deepEqual(hear([hot, cans], [FRY], false), [], 'what is rung for is on the screen, and nothing else rings')
  const pass = ears()
  pass([])
  assert.deepEqual(pass([hot, cans]), ['gone 1', 'gone 2'])
  assert.deepEqual(pass([hot, cans]), [])
})

test('超时: the next page with a late ticket after this one, then from the top (F32-18)', () => {
  const late = [0, 2, 1, 1]
  assert.equal(nextAfter(late, 0), 1)
  assert.equal(nextAfter(late, 1), 2)
  assert.equal(nextAfter(late, 2), 0)
  assert.equal(nextAfter([1], 1), 1)
  assert.equal(nextAfter([], 1), undefined)
})

test('an allergy in any of the languages, in any case; a sentence of it marked, not one cut at a comma (KS8, Q7)', () => {
  for (const x of ['花生过敏', '對蝦過敏', 'Peanut ALLERGY', 'allergic to nuts', 'alergia al maní', 'аллергия на орехи', 'エビアレルギー', 'แพ้กุ้ง', 'dị ứng tôm', 'حساسية الفول السوداني'])
    assert.ok(hasAllergy(x), x)
  for (const x of ['少辣', 'no ice', '不要香菜', 'gluten free']) assert.ok(!hasAllergy(x), x)
  assert.equal(allergyParts('少辣'), null)
  assert.deepEqual(allergyParts('少辣，花生、虾过敏'), [{ text: '少辣，花生、虾过敏', allergy: true }])
  assert.deepEqual(allergyParts('少辣。花生过敏！不要葱'), [{ text: '少辣。', allergy: false }, { text: '花生过敏！', allergy: true }, { text: '不要葱', allergy: false }])
  assert.deepEqual(allergyParts('No ice.\nAllergic to shellfish'), [{ text: 'No ice.\n', allergy: false }, { text: 'Allergic to shellfish', allergy: true }])
  const bits = lineBits({ options: [{ name: '中辣', name_en: '' }], note_tags: [{ name: '花生过敏', note: true }], note: '不要葱' }, { option: o => o.name, extra: n => '加 ' + n })
  assert.deepEqual(bits.map(b => [b.text, !!b.allergy]), [['中辣', false], ['花生过敏', true], ['不要葱', false]])
  const w = { name: i => i.name, label: o => '#' + o.day_seq, bits: i => lineBits(i, { option: o => o.name, extra: n => '加 ' + n }) }
  const cards = allDay([{ o: order({ id: 1, day_seq: 1 }), start: 0, lines: [line(1, { name: '盐酥鸡', note: '花生过敏' }), line(2, { name: '盐酥鸡' })] }], w)
  assert.deepEqual(cards[0].rows.map(r => [r.label, r.allergy]), [['', false], ['✎花生过敏', true]])
})

test('read out loud: the voice of the screen\'s language, Taiwan\'s for Traditional Chinese, none rather than a wrong one (KS22)', () => {
  const vs = [{ lang: 'en-GB' }, { lang: 'zh-CN' }, { lang: 'zh_HK' }, { lang: 'th-TH' }, { lang: 'es-MX' }]
  assert.equal(pickVoice(vs, 'zh').lang, 'zh-CN')
  assert.equal(pickVoice(vs, 'zh-Hant').lang, 'zh_HK')
  assert.equal(pickVoice(vs, 'en').lang, 'en-GB')
  assert.equal(pickVoice(vs, 'es').lang, 'es-MX')
  assert.equal(pickVoice(vs, 'km'), null)
  assert.equal(pickVoice([{ lang: 'zh-CN' }], 'zh-Hant'), null)
  assert.equal(spokenNo('#12'), '12')
  assert.equal(spokenNo('MAK000003'), 'MAK000003')
  assert.equal(readSettings({}).voice, false)
  assert.equal(readSettings({ voice: true }).voice, true)
})

test('read out loud: a device with voices but none of the language says nothing, and says so; one whose voices are not read yet is asked (review 1184f67 F32-11)', async () => {
  // ksVoice.ts itself, its one import named with its ending for node
  const dir = mkdtempSync(join(tmpdir(), 'voice-')), src = p => new URL('../src/' + p, import.meta.url)
  writeFileSync(join(dir, 'ksVoice.ts'), readFileSync(src('views/kitchen/ksVoice.ts'), 'utf8').replace("'../../kitchenScreen'", `'${src('kitchenScreen.ts').href}'`))
  const { say } = await import(pathToFileURL(join(dir, 'ksVoice.ts')))
  rmSync(dir, { recursive: true })
  const spoken = []
  let voices = [{ lang: 'en-US' }, { lang: 'zh-CN' }]
  globalThis.SpeechSynthesisUtterance = class { constructor(text) { this.text = text } }
  globalThis.window = { speechSynthesis: { getVoices: () => voices, speak: u => spoken.push([u.text, u.lang, u.voice?.lang]) } }
  try {
    assert.equal(say('新外卖，12 号', 'zh'), true)
    assert.equal(say('មានការបញ្ជាទិញថ្មី', 'km'), false)
    assert.equal(say('新外賣，12 號', 'zh-Hant'), false, 'the Mainland\'s voice is not Taiwan\'s')
    voices = []
    assert.equal(say('មានការបញ្ជាទិញថ្មី', 'km'), true)
  } finally { delete globalThis.window; delete globalThis.SpeechSynthesisUtterance }
  assert.deepEqual(spoken, [['新外卖，12 号', 'zh-CN', 'zh-CN'], ['មានការបញ្ជាទិញថ្មី', 'km-KH', undefined]])
})
