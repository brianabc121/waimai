// The kitchen screen's rules (docs/KITCHEN_SCREEN_DESIGN.md, kitchenScreen.ts):
// the timer and its colour, the order of the tickets, how a line reads, the
// summary, the columns and the kept settings.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { allDay, allergyParts, atStation, byDue, changeWord, clock, columns, darkOn, expoColumns, hasAllergy, lineBits, pickVoice, readPick, readSettings, recallable, rushedAt, sameOrder, samePick, spokenNo, stationDots, summary, ticketLines, timerStart, tone } from '../src/kitchenScreen.ts'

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

