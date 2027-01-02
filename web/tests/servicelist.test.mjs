// Run with: node --test tests/servicelist.test.mjs
// 到店服务's list (docs/MALL_LISTS_DESIGN.md): every kind of store the
// server has a name in every language and a picture, and a search marks what
// it found.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { registerHooks } from 'node:module'
import { LANGS, source } from '../scripts/i18n.mjs'

// the page's texts are not what this reads
const stub = `export const locale = { value: 'zh' }, extend = () => {}, t = (k, a) => k + ' ' + JSON.stringify(a)`
registerHooks({ resolve: (name, ctx, next) => name === '../../i18n' ? { url: 'data:text/javascript,' + encodeURIComponent(stub), shortCircuit: true } : next(name, ctx) })
const { KINDS, lengthText, marked } = await import('../src/views/mall/serviceList.ts')

test('every kind of service store has a name and a picture', () => {
  const go = readFileSync(new URL('../../internal/app/service_templates.go', import.meta.url), 'utf8')
  const kinds = [...go.match(/var ServiceTypes = \[\]string\{([^}]*)\}/)[1].matchAll(/"(\w+)"/g)].map(m => m[1])
  assert.ok(kinds.includes('hair') && kinds.includes('service') && kinds.length > 10, kinds.join())
  const own = source()
  for (const k of kinds) {
    assert.ok(own['su.t.' + k]?.zh, `su.t.${k} has no name: the list would show the key`)
    for (const l of LANGS) assert.ok(JSON.parse(readFileSync(new URL(`../src/locales/${l}.json`, import.meta.url), 'utf8'))['su.t.' + k], `${l}: su.t.${k}`)
    assert.ok(KINDS[k], `${k} has no picture`)
  }
})

test('what was searched for is marked', () => {
  const on = (text, q) => marked(text, q).map(p => p.on ? `[${p.text}]` : p.text).join('')
  assert.equal(on('足底按摩', '按摩'), '足底[按摩]')
  assert.equal(on('Foot Spa & foot bath', 'FOOT'), '[Foot] Spa & [foot] bath')
  assert.equal(on('足底按摩', ''), '足底按摩')
  assert.equal(on('足底按摩', '美甲'), '足底按摩')
  // İ is two letters in lower case: nothing is marked rather than the wrong place
  assert.equal(on('İstanbul spa', 'spa'), 'İstanbul spa')
})

test('how long a service takes', () => {
  assert.equal(lengthText(45), 'bk.ms.min {"n":45}')
  assert.equal(lengthText(120), 'bk.ms.h {"h":2}')
  assert.equal(lengthText(90), 'bk.ms.hm {"h":1,"m":30}')
})
