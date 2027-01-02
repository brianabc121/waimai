// Run with: node --test tests/themecheck.test.mjs
// The first gate of a store template (scripts/theme-check.mjs,
// docs/STORE_THEME_DESIGN.md §8.4): every template in src/themes passes it,
// and a copy of the starter template with one thing wrong fails on that rule.
import test from 'node:test'
import assert from 'node:assert/strict'
import { cpSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { THEMES_DIR, checkTheme, contrast, themeFolders } from '../scripts/theme-check.mjs'

test('every template passes', () => {
  const dirs = themeFolders()
  assert.ok(dirs.some(d => d.endsWith('classic')) && dirs.some(d => d.endsWith('starter')))
  for (const d of dirs) {
    const r = checkTheme(d)
    assert.deepEqual(r.found, [], `${r.key}: ${r.found.map(f => `${f.rule} ${f.text}`).join('; ')}`)
  }
})

test('contrast as WCAG works it out', () => {
  assert.equal(contrast('#000000', '#ffffff').toFixed(1), '21.0')
  assert.equal(contrast('#ffffff', '#ffffff').toFixed(1), '1.0')
  // #767676 is the lightest grey that reads on white (4.54:1)
  assert.ok(contrast('#767676', '#ffffff') >= 4.5)
  assert.ok(contrast('#777777', '#ffffff') < 4.5)
})

// a copy of the starter as src/themes/<key> would be, changed by fn
function broken(fn) {
  const root = mkdtempSync(join(tmpdir(), 'theme-'))
  const dir = join(root, 'bad')
  cpSync(join(THEMES_DIR, 'starter'), dir, { recursive: true })
  const edit = (f, g) => writeFileSync(join(dir, f), g(readFileSync(join(dir, f), 'utf8')))
  edit('theme.json', s => s.replace('"key": "starter"', '"key": "bad"'))
  edit('strings.json', s => s.replaceAll('"starter.', '"bad.'))
  for (const f of ['Home.vue', ...readdirSync(join(dir, 'sections')).map(f => 'sections/' + f)]) edit(f, s => s.replaceAll("t('starter.", "t('bad."))
  fn(edit, dir)
  try { return checkTheme(dir).found } finally { rmSync(root, { recursive: true, force: true }) }
}
const rules = found => [...new Set(found.map(f => f.rule))]
const inFile = f => (from, to) => edit => edit(f, s => { assert.ok(s.includes(from), from); return s.replace(from, to) })
const home = inFile('Home.vue')
// the goods are a block of their own (sections/Goods.vue)
const goods = inFile('sections/Goods.vue')
const json = (from, to) => edit => edit('theme.json', s => { assert.ok(s.includes(from), from); return s.replace(from, to) })

test('the copy itself passes', () => {
  assert.deepEqual(broken(() => {}), [])
})

test('MB1: the package', () => {
  assert.deepEqual(rules(broken(edit => edit('theme.json', s => s.replace('"key": "bad"', '"key": "other"')))), ['MB1'])
  assert.deepEqual(rules(broken(edit => edit('theme.json', s => s.replace(/"version": "[^"]+"/, '"version": "1.0"')))), ['MB1'])
  assert.deepEqual(rules(broken(edit => edit('theme.json', s => s.replace(/"sdk": "[^"]+"/, '"sdk": "^2.0"')))), ['MB1'])
  assert.deepEqual(rules(broken(edit => edit('theme.json', s => s.replace('"default": "2"', '"default": "3"')))), ['MB1'])
  // owner_tokens: only its own channels, only the five the owner may change
  const owner = (v) => rules(broken(edit => edit('theme.json', s => s.replace('"fonts": [', `"owner_tokens": ${v},\n  "fonts": [`))))
  assert.deepEqual(owner('{ "delivery": ["brand", "radius"] }'), [])
  assert.deepEqual(owner('{ "qr": ["brand"] }'), ['MB1'])
  assert.deepEqual(owner('{ "delivery": ["ink"] }'), ['MB1'])
  assert.deepEqual(rules(broken(edit => edit('theme.json', s => s.replace('"goods"', '"parcel"')))), ['MB1'])
  assert.deepEqual(rules(broken((edit, dir) => rmSync(join(dir, 'README.md')))), ['MB1'])
  // its README says the version it is (review 1184f67 B38…-7)
  assert.deepEqual(rules(broken(edit => edit('README.md', s => s.replace(/(\d+\.\d+\.)\d+(?=\n)/, '$199')))), ['MB1'])
  assert.deepEqual(rules(broken((edit, dir) => writeFileSync(join(dir, 'screenshot.webp'), 'not a picture'))), ['MB1'])
  assert.deepEqual(rules(broken(edit => edit('presets/default.json', s => s.replace('"radius": 12', '"radius": "12px"')))), ['MB1'])
})

test('MB2: only the SDK, vue and its own files', () => {
  assert.deepEqual(rules(broken(goods("import { computed, ref } from 'vue'", "import { computed, ref } from 'vue'\nimport { get } from '../../api'"))), ['MB2'])
  assert.deepEqual(rules(broken(goods("import { computed, ref } from 'vue'", "import { computed, ref } from 'vue'\nimport dayjs from 'dayjs'"))), ['MB2'])
  assert.deepEqual(rules(broken(goods('current.value = id', "current.value = id; fetch('/api/v1/x')"))), ['MB2'])
  assert.deepEqual(rules(broken(goods('current.value = id', "current.value = id; localStorage.setItem('a', 'b')"))), ['MB2'])
  assert.deepEqual(rules(broken(goods('current.value = id', "current.value = id; window.location.href = '/x'"))), ['MB2'])
  assert.deepEqual(rules(broken(home('<h1>{{ store.name }}</h1>', '<h1 v-html="store.name"></h1>'))), ['MB2'])
})

test('MB3: nothing from elsewhere', () => {
  assert.deepEqual(rules(broken(home('.st { min-height', '@import url(/x.css);\n.st { min-height'))), ['MB3'])
  assert.deepEqual(rules(broken(home('.st { min-height', ".st { background-image: url(https://example.com/a.png); min-height"))), ['MB3'])
  assert.deepEqual(rules(broken((edit, dir) => writeFileSync(join(dir, 'face.woff2'), 'x'))), ['MB3'])
  assert.deepEqual(rules(broken((edit, dir) => writeFileSync(join(dir, 'big.png'), Buffer.alloc(201 * 1024)))), ['MB3'])
})

test('MB4: money is shown, never worked out', () => {
  assert.deepEqual(rules(broken(goods('<HmMoney :value="it.price" />', '<HmMoney :value="it.price * 2" />'))), ['MB4'])
  assert.deepEqual(rules(broken(goods('<HmMoney :value="it.price" />', '<HmMoney :value="it.price" /><b v-if="it.price > 5000">!</b>'))), ['MB4'])
  // a price there or not is no sum
  assert.deepEqual(broken(goods('<HmMoney :value="it.price" />', '<HmMoney v-if="it.price > 0" :value="it.price" />')), [])
})

test('MB5, MB6: what every page has and the marks', () => {
  assert.deepEqual(rules(broken(home('<HmCartBar place="bottom" />', ''))), ['MB5'])
  assert.deepEqual(rules(broken(home('<footer class="st-foot"><HmReportLink /></footer>', ''))), ['MB5'])
  assert.deepEqual(rules(broken(home('<HmSkipLink to="st-goods" />', ''))), ['MB5'])
  assert.deepEqual(rules(broken(edit => { goods(' data-hm="item"', '')(edit); inFile('sections/Picks.vue')(' data-hm="item"', '')(edit) })), ['MB6'])
  // the owner's blocks are drawn
  assert.deepEqual(rules(broken(home('<HmSections :blocks="blocks" />', ''))), ['MB5'])
  // a table's page shows what was ordered
  assert.deepEqual(rules(broken(edit => edit('theme.json', s => s.replace('"delivery"', '"delivery", "qr"')))), ['MB5'])
})

test('MB7: words in every language, none in the code', () => {
  assert.deepEqual(rules(broken(edit => edit('strings.json', s => s.replace(/\s*"ar": "[^"]*"/, '').replace(/,(\s*})/, '$1')))), ['MB7'])
  assert.deepEqual(rules(broken(goods("{{ t('bad.empty') }}", '还没有商品'))), ['MB7'])
  assert.deepEqual(rules(broken(goods("{{ t('bad.empty') }}", 'Nothing here yet'))), ['MB7'])
  assert.deepEqual(rules(broken(goods("t('bad.empty')", "t('bad.nothing')"))), ['MB7'])
  // the owner's page names each setting and choice
  assert.deepEqual(rules(broken(edit => edit('strings.json', s => s.replace('"bad.set.columns.1"', '"bad.set.columns.one"')))), ['MB7'])
})

test('MB1, MB7: the blocks', () => {
  // a block the page needs is on it from the start
  assert.deepEqual(rules(broken(json('"file": "sections/Picks.vue",', '"file": "sections/Picks.vue",\n      "required": true,'))), ['MB1'])
  assert.deepEqual(rules(broken(json('"max": 2,', '"max": 11,'))), ['MB1'])
  assert.deepEqual(rules(broken(json('"hello",\n        "goods"', '"hello",\n        "goods",\n        "footer"'))), ['MB1'])
  assert.deepEqual(rules(broken(json('"file": "sections/Banner.vue"', '"file": "sections/Missing.vue"'))), ['MB1'])
  // each kind of setting starts as it should
  assert.deepEqual(rules(broken(json('"type": "toggle",\n          "default": true', '"type": "toggle",\n          "default": "yes"'))), ['MB1'])
  assert.deepEqual(rules(broken(json('"type": "items",\n          "default": []', '"type": "items",\n          "default": [12]'))), ['MB1'])
  assert.deepEqual(rules(broken(json('"type": "textarea",\n          "default": "",\n          "max": 200', '"type": "textarea",\n          "default": "",\n          "max": 5000'))), ['MB1'])
  assert.deepEqual(rules(broken(json('"type": "media"', '"type": "color"'))), ['MB1'])
  // the owner's page names each block and its settings
  assert.deepEqual(rules(broken(edit => edit('strings.json', s => s.replace('"bad.sec.picks"', '"bad.sec.pick"')))), ['MB7'])
  assert.deepEqual(rules(broken(edit => edit('strings.json', s => s.replace('"bad.sec.hello.align.center"', '"bad.sec.hello.align.middle"')))), ['MB7'])
})

test('MB11: colours that read', () => {
  assert.deepEqual(rules(broken(edit => edit('presets/default.json', s => s.replace('"muted": "#615b55"', '"muted": "#a8a29e"')))), ['MB11'])
  assert.deepEqual(rules(broken(edit => edit('presets/default.json', s => s.replace('"on_brand": "#ffffff"', '"on_brand": "#d08070"')))), ['MB11'])
  // the offers' small tags are written in the accent colour
  assert.deepEqual(rules(broken(edit => edit('presets/default.json', s => s.replace('"accent": "#a35f12"', '"accent": "#d98c2b"')))), ['MB11'])
})

test('MB12: not too much code', () => {
  const lots = Array.from({ length: 2600 }, (_, i) => `.x${i} { color: var(--hm-ink); padding: 1px; }`).join('\n')
  assert.deepEqual(rules(broken(home('</style>', lots + '\n</style>'))), ['MB12'])
})

// MB14 against the template as committed: a change needs a later version, a
// setting or block taken away a major one, and one the platform carries
// (builtin) takes no major version in its folder
test('MB14: versions', async () => {
  const { execFileSync } = await import('node:child_process')
  const root = mkdtempSync(join(tmpdir(), 'theme-git-'))
  const dir = join(root, 'bad')
  const git = (...a) => execFileSync('git', ['-c', 'user.name=t', '-c', 'user.email=t@example.com', ...a], { cwd: root, stdio: 'ignore' })
  try {
    cpSync(join(THEMES_DIR, 'starter'), dir, { recursive: true })
    const edit = (f, g) => writeFileSync(join(dir, f), g(readFileSync(join(dir, f), 'utf8')))
    edit('theme.json', s => s.replace('"key": "starter"', '"key": "bad"'))
    edit('strings.json', s => s.replaceAll('"starter.', '"bad.'))
    for (const f of ['Home.vue', ...readdirSync(join(dir, 'sections')).map(f => 'sections/' + f)]) edit(f, s => s.replaceAll("t('starter.", "t('bad."))
    git('init', '-q')
    git('add', '.')
    git('commit', '-q', '-m', 'bad as it is')
    // starter's version as it is now, and the next one after a fix
    const v0 = JSON.parse(readFileSync(join(dir, 'theme.json'), 'utf8')).version
    const v1 = v0.replace(/\d+$/, n => String(Number(n) + 1))
    const esc = v => v.replaceAll('.', '\\.')
    const version = (from, to) => edit('theme.json', s => { assert.ok(s.includes(`"version": "${from}"`), from); return s.replace(`"version": "${from}"`, `"version": "${to}"`) })
    const mb14 = () => checkTheme(dir, { since: 'HEAD' }).found.filter(f => f.rule === 'MB14').map(f => f.text).join('; ')
    assert.equal(mb14(), '')
    // its README is not what the stores are drawn with
    edit('README.md', s => s + '\n多写一句说明。\n')
    assert.equal(mb14(), '')
    edit('Home.vue', s => s + '\n<!-- a change -->\n')
    assert.match(mb14(), new RegExp(`still version ${esc(v0)}`))
    version(v0, v1)
    assert.equal(mb14(), '')
    // a block taken away: a major version
    edit('theme.json', s => { const m = JSON.parse(s); delete m.sections.banner; return JSON.stringify(m, null, 2) })
    rmSync(join(dir, 'sections/Banner.vue'), { force: true })
    assert.match(mb14(), /section banner.* taken away/)
    version(v1, '1.0.0')
    assert.equal(mb14(), '')
    // a colour scheme taken away: the stores that chose it look otherwise, so
    // a major version as well (review 1184f67 B38…-7)
    git('checkout', '-q', '--', '.')
    const schemes = JSON.parse(readFileSync(join(dir, 'theme.json'), 'utf8')).presets
    writeFileSync(join(dir, 'presets/forest.json'), readFileSync(join(dir, `presets/${schemes[0]}.json`), 'utf8'))
    edit('theme.json', s => { const m = JSON.parse(s); m.presets.push('forest'); return JSON.stringify(m, null, 2) })
    git('add', '.')
    git('commit', '-q', '-m', 'bad with a second scheme')
    edit('theme.json', s => { const m = JSON.parse(s); m.presets.pop(); return JSON.stringify(m, null, 2) })
    rmSync(join(dir, 'presets/forest.json'))
    version(v0, v1)
    assert.match(mb14(), /scheme forest.* taken away/)
    version(v1, '1.0.0')
    assert.equal(mb14(), '')
    // the platform's own: not in its folder
    git('checkout', '-q', '--', '.')
    edit('theme.json', s => s.replace('"builtin": false', '"builtin": true'))
    git('commit', '-q', '-am', 'bad builtin')
    version(v0, '1.0.0')
    assert.match(mb14(), /new template with a new key/)
    version('1.0.0', '0.1.0')
    assert.match(mb14(), new RegExp(`0\\.1\\.0 is before ${esc(v0)}`))
  } finally {
    rmSync(root, { recursive: true, force: true })
  }
})
