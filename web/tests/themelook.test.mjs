// Run with: node --test tests/themelook.test.mjs
// The owner's look in the template editor (src/views/themes/themeLook.ts,
// docs/STORE_THEME_DESIGN.md §7.3, §7.4).
import test from 'node:test'
import assert from 'node:assert/strict'
import { Steps, cleanLook, lookChanges, sameLook, storeThemeOf, tokensOf } from '../src/views/themes/themeLook.ts'

const tk = brand => ({ bg: '#f6f6f4', surface: '#ffffff', ink: '#1f2328', muted: '#636b78', line: '#e5e7eb', brand, on_brand: '#ffffff',
  accent: '#c2410c', radius: 12, font: 'system', density: 'normal' })
const classic = {
  key: 'classic', version: '1.0.0', channels: ['delivery', 'qr', 'ipad'], kinds: ['goods'], fit: [], needs: {}, fonts: ['system'],
  presets: [{ key: 'orange', tokens: tk('#d9480f') }, { key: 'teal', tokens: tk('#0b7285') }],
  settings: [{ id: 'layout', type: 'select', options: ['list', 'featured', 'grid'], default: 'list', channel_default: { ipad: 'grid' } }],
}
const look = (more = {}) => ({ theme: 'classic', version: '', preset: 'orange', settings: {}, sections: [], ...more })

test('the page is painted with the scheme and the owner’s changes', () => {
  assert.equal(tokensOf(classic, look()).brand, '#d9480f')
  const t = tokensOf(classic, look({ preset: 'teal', tokens: { brand: '#1a5fb4', radius: 0 } }))
  assert.equal(t.brand, '#1a5fb4')
  assert.equal(t.radius, 0)
  assert.equal(t.bg, '#f6f6f4')
  // a scheme taken away: the first one
  assert.equal(tokensOf(classic, look({ preset: 'gone' })).brand, '#d9480f')
})

test('what a guest’s page gets: settings filled in for the channel', () => {
  const th = storeThemeOf(classic, look(), 'ipad')
  assert.deepEqual(th.settings, { layout: 'grid' })
  assert.equal(th.version, '1.0.0')
  assert.equal(th.key, 'classic')
  assert.deepEqual(storeThemeOf(classic, look({ settings: { layout: 'featured' } }), 'ipad').settings, { layout: 'featured' })
})

test('the scheme’s own values are not kept as changes', () => {
  const l = cleanLook(classic, look({ preset: 'teal', tokens: { brand: '#0B7285', accent: '#A35F12', radius: 12, density: '' } }))
  assert.deepEqual(l.tokens, { accent: '#a35f12' })
  assert.equal(cleanLook(classic, look({ tokens: { brand: '#d9480f' } })).tokens, undefined)
})

test('the same look, whatever the order of its parts', () => {
  assert.ok(sameLook(look({ settings: { a: '1', b: '2' } }), look({ settings: { b: '2', a: '1' } })))
  assert.ok(!sameLook(look(), look({ tokens: { radius: 4 } })))
  assert.ok(sameLook(look({ version: undefined }), look()))
  assert.ok(!sameLook(null, look()))
})

test('what changed between two published looks', () => {
  assert.deepEqual(lookChanges(null, look()), [{ kind: 'first' }])
  assert.deepEqual(lookChanges(look(), look({ theme: 'gallery', version: '1.0.2' })), [{ kind: 'theme', theme: 'gallery', version: '1.0.2' }])
  assert.deepEqual(lookChanges(look({ tokens: { radius: 4 } }), look({ preset: 'teal', tokens: { brand: '#1a5fb4' }, settings: { layout: 'grid' } })), [
    { kind: 'preset', preset: 'teal' },
    { kind: 'token', token: 'brand', value: '#1a5fb4' },
    { kind: 'token', token: 'radius', value: null },
    { kind: 'setting', id: 'layout', value: 'grid' },
  ])
  assert.deepEqual(lookChanges(look(), look()), [])
})

test('undo and redo', () => {
  const s = new Steps(3)
  assert.equal(s.canUndo, false)
  s.push(look())
  s.push(look()) // the same: not a step
  assert.equal(s.canUndo, false)
  s.push(look({ preset: 'teal' }))
  s.push(look({ preset: 'teal', tokens: { radius: 4 } }))
  assert.equal(s.undo().tokens, undefined)
  assert.equal(s.undo().preset, 'orange')
  assert.equal(s.undo(), null)
  assert.equal(s.redo().preset, 'teal')
  // a new step drops what could be redone
  s.push(look({ preset: 'teal', tokens: { radius: 20 } }))
  assert.equal(s.canRedo, false)
  assert.equal(s.undo().preset, 'teal')
  // only the last three are kept
  s.push(look({ settings: { layout: 'grid' } }))
  s.push(look({ settings: { layout: 'list' } }))
  assert.ok(s.undo() && s.undo())
  assert.equal(s.undo(), null)
})
