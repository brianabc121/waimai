// Run with: node --test tests/parcelpick.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { WEIGHTS, parseSize, pickRows, topLine, weightGroups } from '../src/views/parcel/parcelPick.ts'

// 鹏程集运's three lines with the reference prices the server sends (hand-worked in
// internal/app/parcel_market_test.go TestParcelCompareRanks): air 300 + 120 a 0.5 kg,
// sea the least 3 kg at 95.00, bulky 9,000.00 a m³ from 0.1 m³
const air = { id: 1, days_min: 5, days_max: 8, plan: { calc: 'first_extra' }, stats: { count: 64, median: 7, on_time: 92 },
  refs: [{ g: 1000, total: 30000 }, { g: 2000, total: 54000 }, { g: 5000, total: 126000 }, { g: 10000, total: 246000 }] }
const sea = { id: 2, days_min: 15, days_max: 25, plan: { calc: 'tiers' }, stats: { count: 3 },
  refs: [{ g: 1000, total: 28500 }, { g: 2000, total: 28500 }, { g: 5000, total: 47500 }, { g: 10000, total: 95000 }] }
const bulky = { id: 3, days_min: 20, days_max: 30, plan: { calc: 'volume' }, stats: { count: 0 },
  refs: [{ cc: 100000, total: 90000 }, { cc: 500000, total: 450000 }, { cc: 1000000, total: 900000 }] }

test('the weights tapped are the reference prices the server sends', () => {
  assert.deepEqual(WEIGHTS, [1000, 2000, 5000, 10000])
})

test('5 kg: each line its reference price, sea the cheapest, air the quickest', () => {
  const [a, s, b] = pickRows([air, sea, bulky], 5000)
  assert.equal(a.total, 126000); assert.ok(a.fastest); assert.ok(!a.cheapest)
  assert.equal(s.total, 47500); assert.ok(s.cheapest); assert.ok(!s.fastest)
  // by volume: no weight price, its smallest reference instead
  assert.equal(b.total, null); assert.ok(b.byVolume); assert.deepEqual(b.from, { cc: 100000, total: 90000 })
  assert.ok(!b.cheapest && !b.fastest)
})

test('a weight a line has no price for: it cannot take it', () => {
  const heavy = { ...air, refs: air.refs.filter(r => r.g !== 10000) }
  const [a, s] = pickRows([heavy, sea], 10000)
  assert.equal(a.total, null); assert.ok(a.tooBig)
  // one line priced: nothing to compare, no marks
  assert.equal(s.total, 95000); assert.ok(!s.cheapest && !s.fastest)
})

test('the same price and days everywhere: no marks', () => {
  const twin = { ...air, id: 9 }
  const rows = pickRows([air, twin], 1000)
  assert.ok(rows.every(r => !r.cheapest && !r.fastest))
})

test('a parcel described: the server\'s quotes, the line too small marked', () => {
  const q = [{ line_id: 1, charge_g: 5000, total: 126000 }, { line_id: 2, charge_g: 5000, total: 47500 },
    { line_id: 3, charge_g: 3600, cc: 100000, box_cc: 30000, total: 90000 }]
  const [a, s, b] = pickRows([air, sea, bulky], 1000, q)
  assert.equal(a.total, 126000); assert.equal(a.chargeG, 5000)
  assert.equal(b.total, 90000); assert.equal(b.cc, 100000); assert.equal(b.boxCC, 30000)
  assert.ok(s.cheapest && a.fastest)
  const big = pickRows([air, sea], 1000, [{ line_id: 1, charge_g: 31000, total: 800000, too_big: true }])
  assert.ok(big[0].tooBig); assert.equal(big[0].total, null)
  assert.equal(big[1].total, null) // no quote for the line
})

test('the header speaks for the line with real times that shipped the most', () => {
  assert.equal(topLine([sea, air, bulky]), air)
  assert.equal(topLine([sea, bulky]), null)
  const air2 = { ...air, id: 4, stats: { count: 80, median: 9, on_time: 85 } }
  assert.equal(topLine([air, air2]), air2)
})

test('what the customer typed', () => {
  assert.deepEqual(parseSize('3,6', '40', '30', '25'), { kg: '3.6', l: '40', w: '30', h: '25' })
  assert.deepEqual(parseSize('2', '', '', ''), { kg: '2', l: '', w: '', h: '' })
  assert.deepEqual(parseSize('', '40', '30', '25'), { kg: '', l: '40', w: '30', h: '25' })
  assert.equal(parseSize('2', '40', '', ''), 'sides')
  assert.equal(parseSize('', '', '', ''), 'empty')
  assert.equal(parseSize('abc', '', '', ''), 'number')
  assert.equal(parseSize('-1', '', '', ''), 'number')
})

test('more than the server prices is said on the page, in the reader\'s language', () => {
  assert.equal(parseSize('2', '301', '30', '25'), 'long')
  // a side rounds up to whole centimetres first, as the server rounds it
  assert.equal(parseSize('2', '300.5', '30', '25'), 'long')
  assert.deepEqual(parseSize('2', '300', '30', '25'), { kg: '2', l: '300', w: '30', h: '25' })
  assert.equal(parseSize('1000.1', '', '', ''), 'heavy')
  assert.deepEqual(parseSize('1000', '', '', ''), { kg: '1000', l: '', w: '', h: '' })
  // before the other sides are typed too
  assert.equal(parseSize('', '400', '', ''), 'long')
})

test('the volume weight and which weight counts, one group a divisor', () => {
  // 3.6 kg, 40 × 30 × 25 = 30,000 cm³ (hand-worked): ÷ 6000 = 5 kg, heavier; ÷ 10000 = 3 kg, lighter; no divisor: the weight
  const line = (id, calc, divisor) => ({ id, plan: { calc, divisor } })
  const lines = [line(1, 'first_extra', 6000), line(2, 'tiers', 10000), line(3, 'volume', 0), line(4, 'tiers', 6000), line(5, 'tiers', 0), line(6, 'tiers', 6000)]
  const quotes = [{ line_id: 1, charge_g: 5000, volume_g: 5000, by: 'volume', total: 1 }, { line_id: 2, charge_g: 4000, volume_g: 3000, by: 'weight', total: 1 },
    { line_id: 3, charge_g: 0, cc: 100000, box_cc: 30000, total: 1 }, { line_id: 4, charge_g: 5000, volume_g: 5000, by: 'volume', total: 1 },
    { line_id: 5, charge_g: 4000, by: 'weight', total: 1 }]
  assert.deepEqual(weightGroups(lines, quotes), { byVolume: [3], groups: [
    { divisor: 6000, volumeG: 5000, by: 'volume', ids: [1, 4] },
    { divisor: 10000, volumeG: 3000, by: 'weight', ids: [2] },
    { divisor: 0, volumeG: 0, by: 'weight', ids: [5] }] }) // line 6 has no quote: left out
})

test('a row says which weight it was charged by', () => {
  const [a, s] = pickRows([air, sea], 5000, [{ line_id: 1, charge_g: 5000, volume_g: 5000, by: 'volume', total: 126000 },
    { line_id: 2, charge_g: 3000, volume_g: 500, by: 'weight', least: true, total: 28500 }])
  assert.equal(a.by, 'volume'); assert.ok(!a.least)
  assert.equal(s.by, 'weight'); assert.ok(s.least); assert.equal(s.chargeG, 3000)
})

test('only a weight given: a line by volume has no estimate, and is not the cheapest', () => {
  // review 21f1e0c F08+F09a+F09b-4: 20 kg and no size. The server prices the box as 1 cm a side: air 1,500.00, and
  // bulky its least, 0.1 m³ = 900.00, which read "about ₱900, cheapest" for a parcel of a size nobody knows
  const quotes = [{ line_id: 1, charge_g: 20000, total: 150000 }, { line_id: 2, charge_g: 20000, total: 190000 },
    { line_id: 3, charge_g: 0, cc: 100000, box_cc: 1, total: 90000 }]
  const [a, s, b] = pickRows([air, sea, bulky], 5000, quotes, false)
  assert.equal(b.total, null); assert.ok(b.byVolume && !b.cheapest && !b.fastest && !b.tooBig)
  assert.deepEqual(b.from, { cc: 100000, total: 90000 })
  assert.equal(b.cc, undefined)
  // the lines by weight are compared among themselves
  assert.equal(a.total, 150000); assert.ok(a.cheapest && a.fastest)
  assert.equal(s.total, 190000); assert.ok(!s.cheapest)
  // with the three sides the same answer is an estimate, as before
  const sized = pickRows([air, sea, bulky], 5000, quotes, true)
  assert.equal(sized[2].total, 90000); assert.ok(sized[2].cheapest)
  // a box no line takes stays "too big" with or without a size
  const big = pickRows([bulky], 5000, [{ line_id: 3, charge_g: 0, cc: 100000, total: 0, too_big: true }], false)
  assert.ok(big[0].tooBig); assert.equal(big[0].total, null)
})

test('a line that does not take the goods keeps its price, and no mark', () => {
  // air (1) does not take food: of sea and a dearer, slower one only sea is compared
  const slow = { ...sea, id: 4, days_min: 30, days_max: 40, refs: [{ g: 5000, total: 60000 }] }
  const [a, s, c] = pickRows([air, sea, slow], 5000, null, true, [1])
  assert.equal(a.total, 126000); assert.ok(!a.cheapest && !a.fastest)
  assert.ok(s.cheapest && s.fastest)
  assert.ok(!c.cheapest && !c.fastest)
  // the cheapest one out: nothing left to compare
  const rows = pickRows([air, sea], 5000, null, true, [2])
  assert.equal(rows[1].total, 47500)
  assert.ok(rows.every(r => !r.cheapest && !r.fastest))
})
