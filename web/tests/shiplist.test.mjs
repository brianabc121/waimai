// Run with: node --test tests/shiplist.test.mjs
// 寄快递's comparison (docs/MALL_LISTS_DESIGN.md §4–§6): what the address
// keeps, which line is the cheapest and which the quickest, and how a price
// was counted. The prices are the seed's two forwarders, as hand-worked in
// docs/PRICING_CHECK.md S71 (5 kg; then 60 × 50 × 40 cm).
import test from 'node:test'
import assert from 'node:assert/strict'
const { askQuery, counted, groupOffers, nextOf, readAsk, readBox, sameBox, shipMarks, storeQuery, tappedKg } = await import('../src/views/parcel/shipList.ts')

const line = (id, name, a, b, tax, calc = 'tiers', more = {}) => ({ id, name, days_min: a, days_max: b, tax_included: tax, plan: { calc, min_cc: 100000 }, ...more })
const offer = (slug, l, total, more = {}) => ({ slug, line: l, total, charge_g: 5000, by: 'weight', ...more })
const SEA = line(1, '海运普货', 15, 25, true), AIR = line(2, '空运普货', 5, 8, true), BIG = line(3, '海运大件', 20, 30, true, 'volume')
const SEA2 = line(4, '海运普货', 20, 35, false), AIR2 = line(5, '空运特惠', 7, 12, false)
const five = [offer('parcel', SEA, 47500), offer('parcel2', SEA2, 40000), offer('parcel', AIR, 126000), offer('parcel', BIG, 90000, { from: true }), offer('parcel2', AIR2, 114000)]

test('the address keeps what is asked; without one it is 5 kg of general goods', () => {
  const a = readAsk({})
  assert.deepEqual(a, { kg: '5', l: '', w: '', h: '', goods: ['general'], mode: '', sort: '', tax: false, door: false, pickup: false })
  assert.deepEqual(askQuery(a), { kg: '5', goods: 'general' })
  const q = { kg: '3.6', l: '60', w: '50', h: '40', goods: 'general,battery', mode: 'sea', sort: 'price', tax: '1' }
  assert.deepEqual(askQuery(readAsk(q)), q)
  // the store's page gets the parcel and the line, not the order of the list
  assert.deepEqual(storeQuery(readAsk(q), 12), { kg: '3.6', l: '60', w: '50', h: '40', goods: 'general,battery', line: '12' })
  assert.deepEqual(storeQuery(a), { kg: '5', goods: 'general' })
})

test('an address changed by hand gives what of it can be priced', () => {
  assert.equal(readBox({ tab: 'feed' }), null)
  assert.deepEqual(readBox({ kg: '5', l: '60', w: '50' }), { kg: '5', l: '', w: '', h: '' })
  assert.deepEqual(readBox({ l: '60', w: '50', h: '40' }), { kg: '5', l: '60', w: '50', h: '40' })
  for (const kg of ['-1', 'x', '0', '1001', ['5', '6']]) assert.equal(readAsk({ kg }).kg, '5', String(kg))
  const a = readAsk({ goods: 'gold,food,food', sort: 'dear', mode: '<b>', tax: 'yes' })
  assert.deepEqual([a.goods, a.sort, a.mode, a.tax], [['food'], '', '', false])
  assert.ok(tappedKg(readAsk({ kg: '10' })) && !tappedKg(readAsk({ kg: '3.6' })) && !tappedKg(readAsk({ kg: '5', l: '1', w: '1', h: '1' })))
  assert.ok(sameBox(readAsk({ kg: '5.0' }), readAsk({})))
})

test('one card a store, standing where its best placed line does', () => {
  assert.deepEqual(groupOffers(five).map(g => [g.slug, g.lines.map(o => o.line.id)]), [['parcel', [1, 2, 3]], ['parcel2', [4, 5]]])
  assert.deepEqual(groupOffers([]), [])
})

test('the cheapest is looked for among the lines with the duties in (Q6, LB8)', () => {
  // 475.00 with the duties in, 400.00 without: the cheapest of those with them, and it says so
  assert.deepEqual(shipMarks(five), { cheapest: 1, taxOnly: true, fastest: 2 })
  // 60 × 50 × 40 cm by sea: 1,080.00, 1,700.00 and, without the duties, 1,600.00: the cheapest of all
  const sea = [offer('parcel', BIG, 108000), offer('parcel', SEA, 170000), offer('parcel2', SEA2, 160000)]
  assert.deepEqual(shipMarks(sea), { cheapest: 3, taxOnly: false, fastest: 1 })
  // "from 900.00" is no price to compare, nor is a line that refuses the box
  assert.equal(shipMarks([offer('a', BIG, 100, { from: true }), offer('a', SEA, 47500), offer('a', AIR, 126000)]).cheapest, 1)
  assert.equal(shipMarks([offer('a', SEA, 100, { too_big: true }), offer('a', AIR, 126000), offer('b', AIR2, 114000)]).cheapest, 0)
})

test('nothing to compare with, nothing marked', () => {
  const none = { cheapest: 0, taxOnly: false, fastest: 0 }
  assert.deepEqual(shipMarks([]), none)
  assert.deepEqual(shipMarks([offer('a', SEA, 47500)]), none)
  assert.deepEqual(shipMarks([offer('a', SEA2, 40000), offer('b', SEA2, 41000)]), none)
  // one line with the duties in and a cheaper one without: it is the only one of its kind
  assert.deepEqual(shipMarks([offer('a', SEA, 47500), offer('b', SEA2, 40000)]), { ...none, fastest: 1 })
})

test('how a price was counted is said only when it is not the weight given', () => {
  const vol = { by: 'volume', volume_g: 20000, charge_g: 20000 }
  assert.equal(counted(offer('a', SEA, 47500), 5000), null)
  assert.deepEqual(counted(offer('a', SEA, 170000, vol), 5000), { k: 'vol', v: 20000 })
  assert.deepEqual(counted(offer('a', SEA, 1, { ...vol, volume_g: 19600 }), 5000), { k: 'vol_up', v: 20000 })
  assert.deepEqual(counted(offer('a', SEA, 28500, { charge_g: 3000, least: true }), 800), { k: 'least', v: 3000 })
  assert.deepEqual(counted(offer('a', SEA, 1, { charge_g: 4000 }), 3600), { k: 'up', v: 4000 })
  assert.deepEqual(counted(offer('a', BIG, 108000, { by: '', cc: 120000, box_cc: 120000 }), 5000), { k: 'cc', v: 120000 })
  assert.deepEqual(counted(offer('a', BIG, 90000, { by: '', cc: 100000, box_cc: 30000 }), 5000), { k: 'cc_least', v: 100000 })
  assert.equal(counted(offer('a', BIG, 90000, { from: true, cc: 100000, box_cc: 1 }), 5000), null)
})

test('the departure to pay for first', () => {
  const at = (l, on, pay_by, more) => offer('a', { ...l, next: { on, pay_by } }, 1, more)
  const tue = at(SEA, '2027-01-05', '2027-01-04T18:00:00+08:00'), wed = at(AIR, '2027-01-06', '2027-01-05T17:00:00+08:00')
  assert.deepEqual(nextOf([wed, tue]), { o: tue, all: false })
  assert.equal(nextOf([tue, { ...tue }]).all, true)
  assert.equal(nextOf([offer('a', SEA, 1)]), null)
  // a line that refuses the box is not waited for
  assert.equal(nextOf([at(SEA, '2027-01-05', '2027-01-04T18:00:00+08:00', { too_big: true }), wed]).o, wed)
})
