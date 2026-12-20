// Run with: node --test tests/themelook.test.mjs
// The owner's look in the template editor (src/views/themes/themeLook.ts,
// docs/STORE_THEME_DESIGN.md §7.3, §7.4).
import test from 'node:test'
import assert from 'node:assert/strict'
import { Steps, cleanLook, fullSections, lookChanges, newSection, sameLook, storeThemeOf, tokensOf } from '../src/views/themes/themeLook.ts'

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

// a template with blocks, as starter 0.2.0 has them
const starter = {
  key: 'starter', version: '0.2.0', channels: ['delivery'], kinds: ['goods'], fit: [], needs: {}, fonts: ['system'],
  presets: [{ key: 'default', tokens: tk('#b4432a') }],
  settings: [{ id: 'columns', type: 'select', options: ['1', '2'], default: '2' }],
  home: ['hello', 'goods'],
  sections: [
    { type: 'hello', max: 2, settings: [{ id: 'title', type: 'text', default: '', max: 40 }, { id: 'boxed', type: 'toggle', default: true }] },
    { type: 'picks', max: 1, settings: [{ id: 'items', type: 'items', default: [], max: 8 }, { id: 'count', type: 'number', default: 4, min: 2, max: 8 }] },
    { type: 'goods', required: true, max: 1, settings: [] },
  ],
}
const slook = (sections = [], more = {}) => ({ theme: 'starter', version: '', preset: 'default', settings: {}, sections, ...more })
const brief = l => l.map(s => s.id + (s.off ? '(off)' : '')).join(' ')

test('the blocks: the template’s start, then the owner’s, all there', () => {
  // none yet: the page's blocks on, the other kinds off
  const start = fullSections(starter, slook(), 'delivery')
  assert.equal(brief(start), 'hello goods picks(off)')
  assert.deepEqual(start[0].settings, { title: '', boxed: true })
  assert.deepEqual(start[2].settings, { items: [], count: 4 })
  // the owner's order kept; a kind left out put in at the end, off; the goods cannot be off;
  // a kind the template does not have and one too many dropped; settings filled in
  const l = fullSections(starter, slook([
    { id: 'goods', type: 'goods', off: true }, { id: 'hello-2', type: 'hello', settings: { title: 'Hi' } },
    { id: 'gone', type: 'gone' }, { id: 'hello', type: 'hello' }, { id: 'hello-3', type: 'hello' },
  ]), 'delivery')
  assert.equal(brief(l), 'goods hello-2 hello picks(off)')
  assert.deepEqual(l[1].settings, { title: 'Hi', boxed: true })
  // a classic look has none
  assert.deepEqual(fullSections(classic, look(), 'delivery'), [])
  // one more of a kind: the next free name, on, its defaults
  const more = newSection(starter, l, 'hello', 'delivery')
  assert.deepEqual(more, { id: 'hello-3', type: 'hello', off: false, settings: { title: '', boxed: true } })
  // a default list is not shared between blocks
  const p = newSection(starter, [], 'picks', 'delivery')
  p.settings.items.push(7)
  assert.deepEqual(newSection(starter, [], 'picks', 'delivery').settings.items, [])
})

test('a look of a template with blocks saves all of them and compares to the server’s copy', () => {
  const c = cleanLook(starter, slook())
  assert.equal(brief(c.sections), 'hello goods picks(off)')
  // the server's copy: the same blocks, settings in another order
  const server = slook([{ id: 'hello', type: 'hello', settings: { boxed: true, title: '' } }, { id: 'goods', type: 'goods', settings: {} },
    { id: 'picks', type: 'picks', off: true, settings: { count: 4, items: [] } }])
  assert.ok(sameLook(c, server))
  assert.ok(!sameLook(c, slook(server.sections.map(s => s.id === 'picks' ? { ...s, off: false } : s))))
  // what a guest's page gets has the blocks too
  assert.equal(brief(storeThemeOf(starter, slook(), 'delivery').sections), 'hello goods picks(off)')
})

test('what changed in the blocks', () => {
  const a = cleanLook(starter, slook())
  const on = { ...a, sections: a.sections.map(s => s.id === 'picks' ? { ...s, off: false } : s) }
  assert.deepEqual(lookChanges(a, on), [{ kind: 'section', what: 'on', type: 'picks', id: 'picks' }])
  const moved = { ...a, sections: [a.sections[1], a.sections[0], a.sections[2]] }
  assert.deepEqual(lookChanges(a, moved), [{ kind: 'order' }])
  const set = { ...a, sections: a.sections.map(s => s.id === 'hello' ? { ...s, settings: { ...s.settings, title: 'Hi' } } : s) }
  assert.deepEqual(lookChanges(a, set), [{ kind: 'section', what: 'set', type: 'hello', id: 'hello' }])
  const added = { ...a, sections: [...a.sections, newSection(starter, a.sections, 'hello', 'delivery')] }
  assert.deepEqual(lookChanges(a, added), [{ kind: 'section', what: 'add', type: 'hello', id: 'hello-2' }])
  assert.deepEqual(lookChanges(added, a), [{ kind: 'section', what: 'remove', type: 'hello', id: 'hello-2' }])
  // from the template's start (no blocks saved yet) nothing is said about them
  assert.deepEqual(lookChanges(slook(), a), [])
})
