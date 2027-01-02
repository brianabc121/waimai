// Run with: node --test tests/svclook.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { bareName, cardName, cardsOf, dropPick, eachText, emptyPick, few, finds, itemTexts, lengthGroup, lensOf, linesText, metres, nextTimes, partsOf, pickOf, pickQuery, readEach, readLines, topCard, withLen } from '../src/views/service/svcLook.ts'

const svc = (id, name, min, more = {}) => ({ id, name, name_en: '', price: id * 100, groups: [], sold: more.sold ?? 0, description: more.description ?? '',
  name_tr: more.tr, service: { dur_do: min, dur_wait: 0, dur_do2: 0, where: more.where, book_shape: more.shape, staff_need: more.need ?? 1 } })
const mins = i => i.service.dur_do
const shown = i => i.name_tr || i.name
const cards = items => cardsOf(items, shown, mins).map(c => [c.name, c.items.map(i => i.id)])

test('a length is taken off the end or the start of a name, in the languages of the pages', () => {
  for (const [name, bare] of [
    ['全身推拿 60 分钟', '全身推拿'], ['全身推拿90分钟', '全身推拿'], ['足底按摩（60分鐘）', '足底按摩'], ['60分钟全身推拿', '全身推拿'], ['全身按摩 1.5 小时', '全身按摩'],
    ['全身按摩 1 小时 30 分钟', '全身按摩'], ['Full body massage 60 min', 'Full body massage'], ['60-Minute Full Body Massage', 'Full Body Massage'],
    ['Full body massage (90 mins)', 'Full body massage'], ['Masaje de cuerpo entero de 60 minutos', 'Masaje de cuerpo entero'], ['Massage complet – 60 minutes', 'Massage complet'],
    ['Массаж всего тела, 60 минут', 'Массаж всего тела'], ['Mát-xa toàn thân 60 phút', 'Mát-xa toàn thân'], ['นวดตัว 60 นาที', 'นวดตัว'], ['ម៉ាស្សាពេញខ្លួន ៦០ នាទី', 'ម៉ាស្សាពេញខ្លួន'],
    ['တစ်ကိုယ်လုံးနှိပ်နယ် မိနစ် ၆၀', 'တစ်ကိုယ်လုံးနှိပ်နယ်'], ['全身マッサージ 60分', '全身マッサージ'], ['تدليك كامل الجسم 60 دقيقة', 'تدليك كامل الجسم'],
  ]) assert.equal(bareName(name), bare, name)
})
test('a name without a length, or that is only one, has no bare name', () => {
  for (const n of ['全身推拿', '60 分钟', 'Haircut for men', '3D 美甲', 'Hydra 2 facial', '60 Minerals facial', '4 手按摩']) assert.equal(bareName(n), '', n)
})

test('60 and 90 minutes of a service are one card, the shortest first, where the first stood', () => {
  assert.deepEqual(cards([svc(1, '肩颈放松 30 分钟', 30), svc(2, '全身推拿 90 分钟', 90), svc(3, '足底按摩 60 分钟', 60), svc(4, '全身推拿 60 分钟', 60)]),
    [['肩颈放松', [1]], ['全身推拿', [4, 2]], ['足底按摩', [3]]])
})
test('a card\'s chip says its length: the name drops it only where the two agree', () => {
  const same = [['足底按摩 60 分钟', 60, '足底按摩'], ['90分钟全身推拿', 90, '全身推拿'], ['Hot Stone 1.5 hours', 90, 'Hot Stone'], ['Facial 1 h 30 min', 90, 'Facial'], ['အနှိပ် မိနစ် 60', 60, 'အနှိပ်']]
  for (const [n, m, want] of same) assert.equal(cardName(n, m), want, n)
  for (const [n, m] of [['足底按摩 60 分钟', 90], ['นวดไทย ๖๐ นาที', 60], ['全身推拿', 60], ['60 分钟', 60]]) assert.equal(cardName(n, m), n)
  assert.deepEqual(cards([svc(1, '全身推拿 60 分钟', 60), svc(2, '全身推拿 60分钟', 60)]), [['全身推拿 60 分钟', [1]], ['全身推拿 60分钟', [2]]])
})
// the option templates 时长 and 体型 (internal/app/option_templates.go)
const choice = (id, opts, more = {}) => ({ id, name: '时长', name_en: '', min_select: 1, max_select: 1, options: opts.map(([oid, name, extra_min, sold_out]) => ({ id: oid, name, name_en: '', price_delta: 0, sold_out: !!sold_out, extra_min })), ...more })
test('a choice of lengths is offered as the lengths of the card, the other choices kept', () => {
  const extras = choice(8, [[81, '热石', 15], [82, '刮痧', 15]], { min_select: 0, max_select: 2 })
  const it = { ...svc(1, '全身推拿', 60), groups: [extras, choice(7, [[71, '60 分钟', 0], [72, '90 分钟', 30], [73, '120 分钟', 60, true]])] }
  assert.equal(lengthGroup(it).id, 7)
  const lens = lensOf([it])
  assert.deepEqual(lens.map(l => l.opt), [71, 72]) // one sold out is not offered
  assert.deepEqual(withLen(lens[1], [81, 71]), [81, 72])
  // a pet's size adds minutes too and is no length; nor is a choice that says another length than it takes, nor one that may be left out
  for (const g of [choice(7, [[71, '小型', 0], [72, '大型', 60]]), choice(7, [[71, '60 分钟', 0], [72, '90 分钟', 20]]), choice(7, [[71, '60 分钟', 0], [72, '90 分钟', 30]], { min_select: 0 })])
    assert.equal(lengthGroup({ ...it, groups: [g] }), null)
  // items of their own stay what they are
  const two = [svc(4, '全身推拿 60 分钟', 60), svc(2, '全身推拿 90 分钟', 90)]
  assert.deepEqual(lensOf(two).map(l => [l.item.id, l.opt]), [[4, 0], [2, 0]])
  assert.deepEqual(withLen(lensOf(two)[1], [5]), [5])
})
test('another name, another place, as many people, the same length twice: cards of their own', () => {
  assert.equal(cards([svc(1, '全身推拿 60 分钟', 60), svc(2, '全身推拿（重手法）90 分钟', 90)]).length, 2)
  assert.equal(cards([svc(1, '全身推拿 60 分钟', 60), svc(2, '全身推拿 90 分钟', 90, { where: 'home' })]).length, 2)
  assert.equal(cards([svc(1, '全身推拿 60 分钟', 60), svc(2, '全身推拿 90 分钟', 90, { need: 2 })]).length, 2)
  assert.equal(cards([svc(1, '全身推拿 60 分钟', 60), svc(2, '全身推拿 60分钟', 60)]).length, 2)
  assert.equal(cards([svc(1, '全身推拿', 60), svc(2, '全身推拿 90 分钟', 90)]).length, 2)
})
test('a translation the length cannot be taken out of, or that differs, keeps them apart', () => {
  const two = (a, b) => cards([svc(1, '全身推拿 60 分钟', 60, { tr: a }), svc(2, '全身推拿 90 分钟', 90, { tr: b })])
  assert.deepEqual(two('60-Minute Full Body Massage', '90-Minute Full Body Massage'), [['Full Body Massage', [1, 2]]])
  assert.equal(two('One hour full body massage', 'Full body massage, an hour and a half').length, 2)
  assert.equal(two('Full Body Massage 60 min', 'Whole Body Massage 90 min').length, 2)
})
test('the card booked most: ten times or more, and alone at the top', () => {
  const of = (...sold) => topCard(cardsOf(sold.map((n, i) => svc(i + 1, 'x' + i, 30, { sold: n })), shown, mins))
  assert.equal(of(67, 28, 19), 1)
  assert.equal(of(9, 3), 0)
  assert.equal(of(20, 20), 0)
  assert.equal(of(50), 0)
  // the lengths of one service count together: 40 + 27 over 60
  assert.equal(topCard(cardsOf([svc(1, '推拿 60 分钟', 60, { sold: 40 }), svc(2, '足疗', 60, { sold: 60 }), svc(3, '推拿 90 分钟', 90, { sold: 27 })], shown, mins)), 1)
})

test('search finds services by any of their names and what they say', () => {
  const foot = svc(1, '足底按摩 60 分钟', 60, { tr: 'Foot massage', description: '先泡脚' })
  assert.ok(finds('足底', itemTexts(foot)))
  assert.ok(finds(' FOOT mass ', itemTexts(foot)))
  assert.ok(finds('泡脚', itemTexts(foot)))
  assert.ok(!finds('全身', itemTexts(foot)))
  assert.ok(finds('', itemTexts(foot)))
})

test('what was picked goes to the booking page and back', () => {
  const lines = [{ guest: 1, item_id: 12, option_ids: [33, 34] }, { guest: 1, item_id: 15, option_ids: [] }]
  assert.equal(linesText(lines), '12:33.34,15:')
  assert.deepEqual(readLines('12:33.34,15:'), lines)
  // a plain list of ids says nothing of their choices
  assert.deepEqual(readLines('7,x,,9'), [{ guest: 1, item_id: 7, option_ids: null }, { guest: 1, item_id: 9, option_ids: null }])
  // the guests one after another, numbered without gaps
  const two = [...lines, { guest: 2, item_id: 15, option_ids: [8] }]
  assert.equal(linesText(two), '12:33.34,15:~15:8')
  assert.deepEqual(readLines('12:33.34,15:~15:8'), two)
  assert.deepEqual(readLines('~x~15:8'), [{ guest: 1, item_id: 15, option_ids: [8] }])
  assert.equal(eachText([5, 0, 7]), '5~0~7')
  assert.equal(eachText([0, undefined]), '')
  assert.deepEqual(readEach('f~0~m'), ['f', '', 'm'])
  assert.deepEqual(pickQuery(emptyPick()), {})
  assert.deepEqual(pickQuery({ lines, staff: 4, day: '2027-01-02', time: '17:30' }), { s: '12:33.34,15:', staff: '4', day: '2027-01-02', t: '17:30' })
  assert.equal(pickQuery({ lines, staff: 0, day: '', time: '' }, true).more, '1')
  assert.equal(pickQuery(emptyPick(), true).more, undefined)
  // a store that only comes to homes: the address goes along
  assert.deepEqual(pickQuery({ ...emptyPick(), addr: 7 }), { where: 'home', addr: '7' })
  // a time without its day says nothing
  assert.deepEqual(pickQuery({ lines: [], staff: 0, day: '', time: '17:30' }), {})
})
test('metres on the ground: Makati to BGC is about 2.6 km', () => {
  assert.equal(Math.round(metres({ lat: 14.5547, lng: 121.0244 }, { lat: 14.5507, lng: 121.0484 }) / 100), 26)
})

test('a store\'s pick is kept until it is booked', () => {
  const p = pickOf('spa')
  p.lines = [{ item_id: 1, option_ids: [] }]
  assert.equal(pickOf('spa').lines.length, 1)
  assert.equal(pickOf('salon').lines.length, 0)
  dropPick('spa')
  assert.equal(pickOf('spa').lines.length, 0)
})
test('a day\'s times by the part of the day', () => {
  assert.deepEqual(partsOf(['00:30', '05:45', '06:00', '11:45', '12:00', '17:45', '18:00', '23:45']).map(p => [p.part, p.times.length]),
    [['night', 2], ['am', 2], ['pm', 2], ['eve', 2]])
  assert.deepEqual(partsOf(['10:00']).map(p => p.part), ['am'])
  assert.deepEqual(partsOf([]), [])
  assert.deepEqual([0, 1, 3, 4].map(few), [false, true, true, false])
})
test('each person\'s first time, by guest and person', () => {
  const m = nextTimes([{ guest: 1, id: 0, next: '2027-01-02 17:15' }, { guest: 2, id: 7, next: '' }])
  assert.equal(m.get('1.0'), '2027-01-02 17:15')
  assert.equal(m.get('2.7'), '')
  assert.equal(m.get('2.8'), undefined)
})
