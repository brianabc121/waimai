// Run with: node --test tests/themelook.test.mjs
// The owner's look in the template editor (src/views/themes/themeLook.ts,
// docs/STORE_THEME_DESIGN.md §7.3, §7.4).
import test from 'node:test'
import assert from 'node:assert/strict'
import { Steps, cleanLook, filledLook, fullSections, lookChanges, newSection, sameLook, settingSaid, storeThemeOf, tokensOf, typedHex } from '../src/views/themes/themeLook.ts'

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

// ---- review 21f1e0c, batch 5 (F16) ----

test('the look to save is the look the server keeps: words tidied, a font as named, no setting the template dropped', () => {
  const wordy = { ...classic, fonts: ['system', 'Serif'],
    settings: [...classic.settings, { id: 'hello', type: 'text', default: '' }, { id: 'story', type: 'textarea', default: '' }],
    sections: [{ type: 'note', max: 1, settings: [{ id: 'words', type: 'text', default: '' }] }], home: ['note'] }
  // F16-4: the server cuts the spaces around words; left on, the look never compared equal to the published one
  const typed = look({ settings: { hello: 'Welcome ', story: ' line one\r\nline two \n' }, sections: [{ id: 'note', type: 'note', off: false, settings: { words: '  hi ' } }] })
  const kept = cleanLook(wordy, typed)
  assert.deepEqual(kept.settings, { hello: 'Welcome', story: 'line one\nline two' })
  assert.equal(kept.sections[0].settings.words, 'hi')
  const published = look({ settings: { hello: 'Welcome', story: 'line one\nline two' }, sections: [{ id: 'note', type: 'note', off: false, settings: { words: 'hi' } }] })
  assert.ok(sameLook(kept, cleanLook(wordy, published)))
  // what is typed stays as typed on the screen
  assert.equal(typed.settings.hello, 'Welcome ')
  // F16-16: only colours go to small letters
  assert.deepEqual(cleanLook(wordy, look({ tokens: { font: 'Serif', brand: '#AA2211' } })).tokens, { brand: '#aa2211', font: 'Serif' })
  // F16-19: a page setting the template no longer has is left out (the server refuses it)
  assert.deepEqual(cleanLook(classic, look({ settings: { layout: 'grid', columns: '2' } })).settings, { layout: 'grid' })
  // nothing picked stays nothing: no default is written in for it
  assert.deepEqual(cleanLook(classic, look()).settings, {})
})

test('a colour as typed', () => {
  // F16-8
  assert.equal(typedHex('#A02C20'), '#a02c20')
  assert.equal(typedHex('a02c20'), '#a02c20')
  assert.equal(typedHex(' #abc '), '#aabbcc')
  assert.equal(typedHex('ABC'), '#aabbcc')
  for (const bad of ['', '#a02c2', 'a02c2', '#a02c200', 'red', '#ggg', '#12345g']) assert.equal(typedHex(bad), null, bad)
})

test('a change that is not yet a step', () => {
  // F16-2: the editor keeps the look on the screen as a step before it goes back
  const s = new Steps()
  const a = look(), b = look({ preset: 'teal' }), c = look({ preset: 'teal', tokens: { radius: 4 } })
  s.push(a); s.push(b)
  assert.ok(s.isAt(b))
  assert.ok(!s.isAt(c))
  s.push(c)
  assert.deepEqual(s.undo(), b) // one step back, not two
  assert.deepEqual(s.redo(), c) // and the change can be had again
})

test('a setting’s change in the history, by the kind of setting', () => {
  // F16-15: a switch read "true", goods "12,15,18", words in full
  assert.deepEqual(settingSaid('toggle', true), { as: 'on' })
  assert.deepEqual(settingSaid('toggle', false), { as: 'off' })
  assert.deepEqual(settingSaid('items', [12, 15, 18]), { as: 'goods', n: 3 })
  assert.deepEqual(settingSaid('items', []), { as: 'goods', n: 0 })
  assert.deepEqual(settingSaid('category', 7), { as: 'picked' })
  assert.deepEqual(settingSaid('media', 0), { as: 'unpicked' })
  assert.deepEqual(settingSaid('number', 6), { as: 'number', n: 6 })
  assert.deepEqual(settingSaid('select', 'grid'), { as: 'option', value: 'grid' })
  assert.deepEqual(settingSaid('text', '  '), { as: 'own_words' })
  assert.deepEqual(settingSaid('text', 'Welcome'), { as: 'words', text: 'Welcome' })
  assert.deepEqual(settingSaid('textarea', 'one two three four\nfive six seven'), { as: 'words', text: 'one two three four f…' })
  assert.deepEqual(settingSaid('textarea', '欢迎光临本店今天全场商品八折优惠先到先得卖完为止'), { as: 'words', text: '欢迎光临本店今天全场商品八折优惠先到先得…' })
  // a template the page does not know: the value says what it is
  assert.deepEqual(settingSaid(undefined, true), { as: 'on' })
  assert.deepEqual(settingSaid(undefined, [1, 2]), { as: 'goods', n: 2 })
  assert.deepEqual(settingSaid(undefined, 3), { as: 'number', n: 3 })
  assert.deepEqual(settingSaid(undefined, 'grid'), { as: 'option', value: 'grid' })
  // the raw value comes with the change
  assert.deepEqual(lookChanges(look(), look({ settings: { on: true, picks: [12, 15] } })),
    [{ kind: 'setting', id: 'on', value: true }, { kind: 'setting', id: 'picks', value: [12, 15] }])
  // only the version went up: said, not "no changes"
  assert.deepEqual(lookChanges(look({ version: '1.0.0' }), look({ version: '1.0.1' })), [{ kind: 'version', version: '1.0.1' }])
  assert.deepEqual(lookChanges(look({ version: '1.0.0' }), look({ version: '1.0.1', preset: 'teal' })), [{ kind: 'preset', preset: 'teal' }])
})

// review 1184f67 F15-1: the draft the server has with a setting the template
// dropped is not the look cleaned of it, so it is written anew before publishing
test('a draft with a setting the template dropped is not taken for the cleaned one', () => {
  const kept = look({ settings: { layout: 'grid', old: true } })
  const mine = filledLook(classic, cleanLook(classic, kept))
  assert.equal(mine.settings.old, undefined)
  assert.equal(sameLook(mine, filledLook(classic, kept)), false)
  assert.equal(sameLook(mine, filledLook(classic, mine)), true)
})

// review bea0966 F15+F16-4: compared as they are written, a look with a
// setting filled in at the end was another one, and "undo" stayed lit
test('a look filled in is written as it is cleaned: in the template’s order', () => {
  const two = { ...classic, settings: [{ id: 'cover', type: 'toggle', default: true }, ...classic.settings] }
  const l = look({ settings: { layout: 'grid' } })
  assert.equal(JSON.stringify(filledLook(two, l).settings), '{"cover":true,"layout":"grid"}')
  assert.equal(JSON.stringify(filledLook(two, l)), JSON.stringify(filledLook(two, filledLook(two, l))))
  assert.deepEqual(Object.keys(cleanLook(two, filledLook(two, l)).settings), Object.keys(filledLook(two, cleanLook(two, filledLook(two, l))).settings))
})
