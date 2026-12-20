// The template market's filters and order (src/views/themes/market.ts).
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { covers, industryOf, inIndustry, marketList } from '../src/views/themes/market.ts'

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
