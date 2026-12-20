// The template market's filters and order (src/views/themes/market.ts).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { covers, industryOf, inIndustry, marketList, offeredPresets } from '../src/views/themes/market.ts'

const def = (key, o = {}) => ({ key, version: '1.0.0', channels: ['delivery', 'qr'], kinds: ['goods'], fit: [], needs: {}, fonts: ['system'],
  presets: [], settings: [], stores: 0, ...o })
const classic = def('classic', { channels: ['delivery', 'qr', 'ipad'], kinds: ['goods', 'service', 'parcel'], stores: 40 })
const gallery = def('gallery', { fit: ['tea', 'bakery'], stores: 3 })
const quick = def('quick', { fit: ['quick'], stores: 9 })
const tablet = def('tablet', { channels: ['ipad', 'qr'], stores: 1 })
const all = [classic, gallery, quick, tablet]
const tea = { businessType: 'tea', kinds: ['goods'] }
const name = d => d.key

test('industries', () => {
  assert.equal(industryOf('tea'), 'drinks')
  assert.equal(industryOf('hair'), 'service')
  assert.equal(industryOf('parcel'), '')
  assert.ok(inIndustry(classic, 'mart'), 'no fit suits every store')
  assert.ok(inIndustry(gallery, 'drinks') && !inIndustry(gallery, 'quick'))
  assert.ok(!inIndustry(def('x'), 'service'), 'a goods-only template is not for services')
})

test('what the store sells', () => {
  assert.ok(covers(classic, ['goods', 'service']))
  assert.ok(!covers(gallery, ['goods', 'service']))
  const salon = marketList(all, { industry: 'all', channel: 'delivery', text: '', sort: 'rec' }, { businessType: 'hair', kinds: ['service'] }, name)
  assert.deepEqual(salon.map(d => d.key), ['classic'])
})

test('suggested first, then by use', () => {
  const q = { industry: 'all', channel: 'delivery', text: '', sort: 'rec' }
  assert.deepEqual(marketList(all, q, tea, name).map(d => d.key), ['gallery', 'classic', 'quick'])
  assert.deepEqual(marketList(all, { ...q, sort: 'used' }, tea, name).map(d => d.key), ['classic', 'quick', 'gallery'])
  assert.deepEqual(marketList(all, { ...q, channel: 'ipad' }, tea, name).map(d => d.key), ['classic', 'tablet'])
  assert.deepEqual(marketList(all, { ...q, industry: 'quick' }, tea, name).map(d => d.key), ['classic', 'quick'])
  assert.deepEqual(marketList(all, { ...q, text: 'GAL' }, tea, name).map(d => d.key), ['gallery'])
})

test('the newest listed first, on trial before them (§17.14)', () => {
  const themes = [
    def('classic', { listed_at: '2026-12-01T00:00:00Z', stores: 40 }),
    def('old', { listed_at: '2026-10-01T00:00:00Z', stores: 9 }),
    def('fresh', { listed_at: '2026-12-19T00:00:00Z', stores: 1, new: true }),
    def('trying', { trial: true }),
    def('trying2', { trial: true, stores: 2 }),
  ]
  const q = { industry: 'all', channel: 'delivery', text: '', sort: 'new' }
  assert.deepEqual(marketList(themes, q, tea, name).map(d => d.key), ['trying2', 'trying', 'fresh', 'classic', 'old'])
  assert.deepEqual(marketList(themes, { ...q, sort: 'used' }, tea, name).map(d => d.key), ['classic', 'old', 'trying2', 'fresh', 'trying'])
})

test('a colour scheme the platform put away is offered only to a look that has it (§17.15)', () => {
  const ps = [{ key: 'orange' }, { key: 'p1', platform: true }, { key: 'p2', platform: true, hidden: true }]
  assert.deepEqual(offeredPresets(ps).map(p => p.key), ['orange', 'p1'])
  assert.deepEqual(offeredPresets(ps, 'p2').map(p => p.key), ['orange', 'p1', 'p2'])
})
