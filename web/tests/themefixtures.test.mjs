// Run with: node --test tests/themefixtures.test.mjs
// The test stores every template is drawn on (src/themes/fixtures/stores.mjs,
// docs/STORE_THEME_DESIGN.md §8.3) and the looks the template lab gives them
// (scripts/theme-lab.mjs): what each store is for holds, and each good has
// the same fields. The browser checks themselves are scripts/theme-render.mjs
// (make theme-check, e2e/theme_check.cjs).
import test from 'node:test'
import assert from 'node:assert/strict'
import { FIXTURES, T01_ADD, fixtureOf, fixtureBooking, fixtureSoon, fixtureStore, fixtureTable } from '../src/themes/fixtures/stores.mjs'
import { labSlug, look, parseSlug } from '../scripts/theme-lab.mjs'

const goods = s => s.categories.flatMap(c => c.items)

test('T01 to T16 are there, each once', () => {
  const ids = FIXTURES.map(f => f.id)
  for (let n = 1; n <= 16; n++) assert.ok(ids.includes(`T${String(n).padStart(2, '0')}`), `T${n}`)
  assert.equal(new Set(ids).size, ids.length)
  for (const f of FIXTURES) assert.ok(f.what.zh && f.what.en, f.id)
})

test('each store is what it is for', () => {
  const t01 = fixtureStore('T01')
  assert.equal(t01.categories.length, 12)
  assert.equal(goods(t01).length, 120)
  const pics = goods(t01).filter(i => i.image_url).length
  assert.ok(pics >= 90 && pics <= 100, `about eight in ten with pictures: ${pics}`)
  assert.equal(t01.promotions.filter(p => p.kind === 'amount_off').length, 3)
  assert.equal(t01.promotions.filter(p => p.kind.startsWith('dish_')).length, 2)
  assert.equal(t01.media.length, 5)
  assert.ok(t01.rating.count > 0 && t01.feed.count > 0)
  // the good the checks add twice: ₱45.00, no choices
  const add = goods(t01).find(i => i.id === T01_ADD.id)
  assert.equal(add.price, 4500)
  assert.deepEqual(add.groups, [])
  assert.equal(goods(fixtureStore('T02')).length, 0)
  assert.ok(fixtureStore('T02').branch.preparing)
  assert.equal(goods(fixtureStore('T03')).length, 1)
  const t04 = fixtureStore('T04')
  assert.equal(t04.categories.length, 60)
  assert.equal(goods(t04).length, 1500)
  assert.ok(goods(fixtureStore('T05')).every(i => !i.image_url) && !fixtureStore('T05').cover)
  assert.ok(goods(fixtureStore('T06')).every(i => i.image_url.includes('missing')))
  assert.ok(goods(fixtureStore('T07')).every(i => [...i.name].length === 60))
  assert.equal(fixtureOf('T08').lang, 'my')
  assert.equal(fixtureOf('T09').lang, 'ar')
  assert.equal(fixtureStore('T10').branch.currency, 'VND')
  assert.equal(fixtureStore('T10b').branch.currency, 'USD')
  assert.ok(!fixtureStore('T11').branch.open_now && fixtureStore('T11b').branch.paused && fixtureStore('T11c').branch.preparing && fixtureStore('T11d').try_mode)
  const t12 = fixtureStore('T12')
  assert.ok(t12.categories[1].items.every(i => i.sold_out))
  assert.ok(t12.categories[3].required)
  assert.ok(t12.item_limits.length && t12.item_gifts.length && t12.promotions.some(p => p.kind === 'dish_second'))
  assert.equal(goods(fixtureStore('T13'))[0].groups.length, 4)
  assert.ok(fixtureStore('T14').chain && !fixtureStore('T14').brand.is_main)
  assert.equal(fixtureOf('T15').channel, 'qr')
  assert.ok(goods(fixtureStore('T16')).every(i => i.kind === 'service'))
  assert.equal(fixtureBooking(fixtureStore('T16')).staff.length, 3)
  const soon = fixtureSoon(fixtureStore('T16'))
  assert.ok(soon.days.length === 7 && soon.days.some(d => d.full) && goods(fixtureStore('T16')).some(i => i.id === soon.item_id))
})

test('every good has the same fields, and the ids are unique', () => {
  const keys = Object.keys(goods(fixtureStore('T01'))[0]).filter(k => k !== 'service').sort()
  for (const f of FIXTURES) {
    const s = f.build()
    const ids = goods(s).map(i => i.id)
    assert.equal(new Set(ids).size, ids.length, f.id)
    for (const it of goods(s)) assert.deepEqual(Object.keys(it).filter(k => k !== 'service').sort(), keys, `${f.id} item ${it.id}`)
  }
})

test('the table has a round sent, its sums the lines', () => {
  const s = fixtureStore('T15')
  const t = fixtureTable('t15~classic', s)
  const lines = t.bill.order.items
  assert.equal(lines.length, 2)
  assert.equal(t.bill.order.totals.subtotal, lines.reduce((n, l) => n + l.unit_price * l.qty, 0))
})

test('the lab gives a template its scheme, its settings and its blocks', () => {
  assert.deepEqual(parseSlug(labSlug('T01', 'starter', 'default', true)), { fixture: fixtureOf('T01'), key: 'starter', preset: 'default', allBlocks: true })
  const s = fixtureStore('T01')
  const l = look('starter', '', 'delivery', s)
  assert.equal(l.preset, 'default')
  assert.equal(l.settings.columns, '2')
  // the page's blocks on, the others off, as a new look starts
  assert.deepEqual(l.sections.map(x => [x.type, !x.off]), [['hello', true], ['goods', true], ['picks', false], ['banner', false]])
  // every block on, with picks from the store
  const all = look('starter', 'default', 'delivery', s, true)
  assert.ok(all.sections.every(x => !x.off))
  assert.deepEqual(all.sections.find(x => x.type === 'picks').settings.items, [1, 2, 3, 4])
  assert.equal(all.sections.find(x => x.type === 'banner').settings.picture, s.media[0].id)
  assert.equal(look('classic', 'teal', 'ipad', s).settings.layout, 'grid')
})
