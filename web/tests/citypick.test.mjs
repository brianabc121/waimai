// Run with: node --test tests/citypick.test.mjs
// The plaza's picker of cities (docs/PLAZA_RADIUS_DESIGN.md §14.4): the
// countries, provinces and cities it lists, which one is looked at, what a
// search finds.
import test from 'node:test'
import assert from 'node:assert/strict'
import { registerHooks } from 'node:module'

// the picker's texts are not what this reads
registerHooks({ resolve: (name, ctx, next) => name === '../../i18n' ? { url: 'data:text/javascript,export const extend = () => {}', shortCircuit: true } : next(name, ctx) })
const { fold, pickFind, pickOf, pickTree } = await import('../src/views/plaza/cityPick.ts')
const { marked } = await import('../src/marked.ts')

const names = { PH: '菲律宾', TH: '泰国', SG: '新加坡' }, nameOf = cc => names[cc] ?? cc
const english = cc => ({ PH: 'Philippines', TH: 'Thailand', SG: 'Singapore' })[cc] ?? cc
const plaza = (id, country, name, spots, open = true) => ({ id, country, name, open, stores: spots.reduce((n, s) => n + s[2], 0), spots: spots.map(([province, city, stores, label]) => ({ province, city, name: label ?? city, stores })) })
const manila = plaza(1, 'PH', '马卡蒂', [['Metro Manila', 'Makati', 12, '马卡蒂'], ['Metro Manila', 'Pasay', 3], ['Metro Manila', 'Parañaque', 1], ['Rizal', 'Cainta', 2]])
const list = { by: '', current: null, countries: [
  { code: 'PH', cities: [plaza(2, 'PH', 'Angeles', [['Pampanga', 'Angeles', 6], ['Pampanga', 'San Fernando', 2]]), manila, plaza(3, 'PH', 'Baguio', [['Benguet', 'Baguio', 1]], false)] },
  { code: 'SG', cities: [plaza(4, 'SG', '新加坡', [['', 'Singapore', 3, '新加坡']])] },
  { code: 'TH', cities: [plaza(5, 'TH', 'Pattaya', [['Chon Buri', 'Pattaya', 40]])] },
] }

test('countries, provinces, cities: the busiest first, the country looked at before the others', () => {
  const tree = pickTree(list, nameOf, 'PH')
  assert.deepEqual(tree.map(c => [c.code, c.cities, c.stores]), [['PH', 7, 27], ['TH', 1, 40], ['SG', 1, 3]])
  assert.deepEqual(pickTree(list, nameOf).map(c => c.code), ['TH', 'PH', 'SG'])
  assert.deepEqual(tree[0].provinces.map(p => [p.name, p.cities.map(c => c.name)]), [
    ['Metro Manila', ['马卡蒂', 'Pasay', 'Parañaque']], ['Pampanga', ['Angeles', 'San Fernando']], ['Rizal', ['Cainta']], ['Benguet', ['Baguio']]])
  // no province in the address: under the country's name
  assert.equal(tree[2].provinces[0].name, '新加坡')
  // the same city of the plaza under each of its cities
  assert.deepEqual(tree[0].provinces[0].cities.map(c => c.plaza.id), [1, 1, 1])
  // one key each, a store's count of its own
  const keys = tree.flatMap(c => c.provinces).flatMap(p => p.cities).map(c => c.key)
  assert.equal(new Set(keys).size, keys.length)
})

test('which of them is looked at', () => {
  const tree = pickTree(list, nameOf)
  const at = seen => { const p = pickOf(tree, seen); return p && [p.city.name, p.city.province, p.tick] }
  assert.deepEqual(at({ ...manila, name: 'Pasay', spot: manila.spots[1] }), ['Pasay', 'Metro Manila', true])
  // by the plaza's own name: the city that has it
  assert.deepEqual(at(manila), ['马卡蒂', 'Metro Manila', true])
  // under a name of none of them, its busiest one's province opens and none is ticked
  assert.deepEqual(at({ ...manila, name: '大马尼拉' }), ['马卡蒂', 'Metro Manila', false])
  assert.equal(at(null), null)
  assert.equal(at({ id: 99, name: 'Gone' }), null)
})

test('a search looks in the names of countries, provinces and cities', () => {
  const tree = pickTree(list, nameOf), found = q => pickFind(tree, q, english).map(c => c.name)
  // the names that start with it first, then the provinces'
  assert.deepEqual(found('pa'), ['Pattaya', 'Pasay', 'Parañaque', 'Angeles', 'San Fernando'])
  assert.deepEqual(found(' paranaque '), ['Parañaque'])
  assert.deepEqual(found('Makati'), ['马卡蒂'], 'the name in the addresses finds it too')
  assert.deepEqual(found('泰国'), ['Pattaya'])
  assert.deepEqual(found('thai'), ['Pattaya'])
  // one not open yet is last
  assert.equal(found('菲律宾').at(-1), 'Baguio')
  assert.deepEqual(found('  '), [])
  assert.deepEqual(found('tokyo'), [])
})

test('what was searched for is marked, whatever its marks', () => {
  const on = (text, q) => marked(text, q, fold).map(p => p.on ? `[${p.text}]` : p.text).join('')
  assert.equal(on('Parañaque', 'rana'), 'Pa[raña]que')
  assert.equal(on('Đà Nẵng', 'da nang'), '[Đà Nẵng]')
  assert.equal(on('กรุงเทพ', 'เทพ'), 'กรุง[เทพ]')
})
