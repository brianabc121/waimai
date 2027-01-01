// The first gate of a store template (docs/STORE_THEME_DESIGN.md §8.4, step 1):
// what can be told from its files alone. Drawing it on the test stores, the
// quality scores and the screenshot wall are scripts/theme-render.mjs, which
// `make theme-check` runs after this.
//
//   node scripts/theme-check.mjs              every template under src/themes
//   node scripts/theme-check.mjs gallery      one (a key, or a folder's path)
//   node scripts/theme-check.mjs --json …     the findings as JSON
//   node scripts/theme-check.mjs --since origin/main …
//                                             MB14 against the templates there
//
// A finding of a rule that must pass (MB1–MB7, MB11, MB12, MB14) makes it
// fail; the size is shown as well. `make theme-check THEME=gallery` runs this.
import { execFileSync } from 'node:child_process'
import { existsSync, readdirSync, readFileSync, statSync } from 'node:fs'
import { basename, dirname, extname, join, relative, resolve, sep } from 'node:path'
import { fileURLToPath } from 'node:url'

const here = dirname(fileURLToPath(import.meta.url))
export const THEMES_DIR = resolve(here, '../src/themes')
// folders under src/themes that are not templates
const NOT_THEMES = new Set(['sdk', 'fixtures'])
export const LANGS = ['zh', 'zh-Hant', 'en', 'vi', 'th', 'my', 'km', 'fr', 'es', 'ru', 'ja', 'ar']
const TOKENS = { bg: 'color', surface: 'color', ink: 'color', muted: 'color', line: 'color', brand: 'color', on_brand: 'color', accent: 'color',
  radius: 'number', font: 'font', density: 'density' }
const FONTS = ['system', 'rounded', 'serif', 'condensed']
// what the owner may change on top of a colour scheme (docs/STORE_THEME_API.md §6.3)
const OWNER_TOKENS = ['brand', 'accent', 'font', 'radius', 'density']
const SETTING_TYPES = ['text', 'textarea', 'select', 'toggle', 'number', 'color', 'media', 'items', 'category']
// the kinds of setting the platform takes now (color later), and the most a
// text, a textarea and an items setting may hold (internal/app/store_themes_sections.go)
const TAKEN_TYPES = ['text', 'textarea', 'select', 'toggle', 'number', 'media', 'items', 'category']
const MOST = { text: 200, textarea: 1000, items: 24 }
// how many of one block a page may have at most
const MAX_REPEAT = 10
const CHANNELS = ['delivery', 'qr', 'ipad']
const KINDS = ['goods', 'service', 'parcel']
// MB12: the template's own code and styles, minified
const MAX_CODE = 60 * 1024, MAX_STYLE = 30 * 1024
// MB3: pictures a template brings
const MAX_ASSET = 200 * 1024, MAX_ASSETS = 1024 * 1024

// the SDK's version, which a template's "sdk" must be met by (R10)
function sdkVersion() {
  const m = readFileSync(join(THEMES_DIR, 'sdk', 'index.ts'), 'utf8').match(/SDK_VERSION = '(\d+)\.(\d+)\.(\d+)'/)
  return m ? [Number(m[1]), Number(m[2])] : [1, 0]
}

export function themeFolders() {
  return readdirSync(THEMES_DIR).filter(d => !NOT_THEMES.has(d) && statSync(join(THEMES_DIR, d)).isDirectory() && existsSync(join(THEMES_DIR, d, 'theme.json')))
    .map(d => join(THEMES_DIR, d))
}

function walk(dir) {
  const out = []
  for (const f of readdirSync(dir)) {
    const p = join(dir, f)
    if (statSync(p).isDirectory()) out.push(...walk(p))
    else out.push(p)
  }
  return out
}

// ---- reading code without its comments ----

function stripComments(src, kind) {
  if (kind === 'html') return src.replace(/<!--[\s\S]*?-->/g, '')
  // block and line comments, leaving strings alone enough for these checks
  return src.replace(/\/\*[\s\S]*?\*\//g, '').replace(/(^|[^:'"`\\])\/\/[^\n]*/g, '$1')
}

// a .vue file's three parts; a .ts/.js file is all script
function parts(file, src) {
  if (extname(file) !== '.vue') return { script: stripComments(src, 'js'), template: '', style: '' }
  const take = re => [...src.matchAll(re)].map(m => m[1]).join('\n')
  return {
    script: stripComments(take(/<script\b[^>]*>([\s\S]*?)<\/script>/g), 'js'),
    template: stripComments(take(/<template>([\s\S]*)<\/template>/g), 'html'),
    style: stripComments(take(/<style\b[^>]*>([\s\S]*?)<\/style>/g), 'js'),
  }
}
// what is left once the whitespace is squeezed: near enough to the minified size
const squeezed = s => s.replace(/\s+/g, ' ').replace(/ ?([{}:;,()<>=]) ?/g, '$1').trim().length

// ---- colours ----

function lum(hex) {
  const c = [1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16) / 255).map(x => x <= 0.03928 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4)
  return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2]
}
export function contrast(a, b) {
  const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p)
  return (x + 0.05) / (y + 0.05)
}
// MB11: text on the page and on cards at 4.5:1, the accent colour too (the
// offers' small tags are written in it); the main colour's buttons and the
// main colour on cards (prices, icons, borders: bold or large) at 3:1. The
// platform checks the same pairs before an owner's colours go live
// (internal/app/store_themes_owner.go themePairs).
export const PAIRS = [['ink', 'bg', 4.5], ['ink', 'surface', 4.5], ['muted', 'bg', 4.5], ['muted', 'surface', 4.5],
  ['on_brand', 'brand', 3], ['brand', 'surface', 3], ['accent', 'surface', 4.5]]

// a WebP's size from its header: photographs (VP8), lossless (VP8L), with more in it (VP8X)
export function webpSize(file) {
  const b = readFileSync(file)
  if (b.length < 30 || b.toString('ascii', 0, 4) !== 'RIFF' || b.toString('ascii', 8, 12) !== 'WEBP') return null
  switch (b.toString('ascii', 12, 16)) {
    case 'VP8 ': return { w: b.readUInt16LE(26) & 0x3fff, h: b.readUInt16LE(28) & 0x3fff }
    case 'VP8L': { const n = b.readUInt32LE(21); return { w: (n & 0x3fff) + 1, h: ((n >>> 14) & 0x3fff) + 1 } }
    case 'VP8X': return { w: b.readUIntLE(24, 3) + 1, h: b.readUIntLE(27, 3) + 1 }
  }
  return null
}
const SHOT_MAX = 150 * 1024

// ---- one template ----

export function checkTheme(dir, opt = {}) {
  const found = []
  const bad = (rule, text) => found.push({ rule, text })
  const key = basename(dir)
  const read = f => JSON.parse(readFileSync(join(dir, f), 'utf8'))
  let m
  try { m = read('theme.json') } catch (e) { bad('MB1', `theme.json: ${e.message}`); return { key, version: '', found, size: null } }

  // MB1: the package
  const need = ['key', 'version', 'sdk', 'name', 'summary', 'author', 'channels', 'kinds', 'presets', 'settings', 'pages', 'sections']
  for (const k of need) if (!(k in m)) bad('MB1', `theme.json has no "${k}"`)
  const known = new Set([...need, '$schema', 'builtin', 'fit', 'needs', 'fonts', 'owner_tokens', 'migrate'])
  for (const k of Object.keys(m)) if (!known.has(k)) bad('MB1', `theme.json: unknown "${k}"`)
  // MB14: the platform does not move an owner's saved settings to new names
  // yet (one copy of a template in the build: §17.11), so this stays empty
  if (m.migrate && Object.keys(m.migrate).length) bad('MB14', 'migrate: the platform does not move saved settings yet; leave it {}')
  if (m.key !== key) bad('MB1', `key "${m.key}" is not its folder's name "${key}"`)
  if (!/^[a-z][a-z0-9_]{1,30}$/.test(m.key ?? '')) bad('MB1', `key "${m.key}": lower case letters, digits and _`)
  if (!/^\d+\.\d+\.\d+$/.test(m.version ?? '')) bad('MB1', `version "${m.version}" is not major.minor.patch`)
  const sdk = /^\^(\d+)\.(\d+)$/.exec(m.sdk ?? '')
  const [sMaj, sMin] = sdkVersion()
  if (!sdk) bad('MB1', `sdk "${m.sdk}" is not like ^1.0`)
  else if (Number(sdk[1]) !== sMaj || Number(sdk[2]) > sMin) bad('MB1', `sdk ${m.sdk}: the SDK is ${sMaj}.${sMin}`)
  for (const f of ['name', 'summary']) if (!m[f]?.zh || !m[f]?.en) bad('MB1', `${f} needs zh and en`)
  if (!Array.isArray(m.channels) || !m.channels.length || m.channels.some(c => !CHANNELS.includes(c))) bad('MB1', `channels: some of ${CHANNELS.join(', ')}`)
  if (!Array.isArray(m.kinds) || !m.kinds.length || m.kinds.some(c => !KINDS.includes(c))) bad('MB1', `kinds: some of ${KINDS.join(', ')}`)
  if (m.kinds?.includes('parcel') && m.key !== 'classic') bad('MB1', 'kinds: parcel forwarders keep the classic template (Q9)')
  if (m.fonts?.some(f => !FONTS.includes(f))) bad('MB1', `fonts: some of ${FONTS.join(', ')}`)
  // owner_tokens: what of the owner's changes each channel's page takes (left out: all five)
  for (const [ch, list] of Object.entries(m.owner_tokens ?? {})) {
    if (!m.channels?.includes(ch)) bad('MB1', `owner_tokens: "${ch}" is not one of its channels`)
    if (!Array.isArray(list) || list.some(k => !OWNER_TOKENS.includes(k)) || new Set(list).size !== list.length) bad('MB1', `owner_tokens.${ch}: some of ${OWNER_TOKENS.join(', ')}`)
  }
  const checkSettings = (list, where) => {
    const ids = new Set()
    for (const s of list ?? []) {
      if (!/^[a-z][a-z0-9_]*$/.test(s.id ?? '')) bad('MB1', `${where} setting "${s.id}": lower case id`)
      if (ids.has(s.id)) bad('MB1', `${where} setting "${s.id}" twice`)
      ids.add(s.id)
      if (!SETTING_TYPES.includes(s.type)) bad('MB1', `${where} setting "${s.id}": type ${s.type}`)
      else if (!TAKEN_TYPES.includes(s.type)) bad('MB1', `${where} setting "${s.id}": the platform does not take ${s.type} settings yet`)
      const d = s.default
      if ((s.type === 'text' || s.type === 'textarea') && typeof d !== 'string') bad('MB1', `${where} setting "${s.id}": the default of words is words ("" for the template's own)`)
      if (s.type === 'toggle' && typeof d !== 'boolean') bad('MB1', `${where} setting "${s.id}": a toggle's default is true or false`)
      if (s.type === 'items' && !(Array.isArray(d) && d.length === 0)) bad('MB1', `${where} setting "${s.id}": an items setting starts empty ([])`)
      if ((s.type === 'category' || s.type === 'media') && d !== undefined && d !== 0) bad('MB1', `${where} setting "${s.id}": starts with 0 (none chosen)`)
      if (s.type in MOST && s.max !== undefined && !(Number.isInteger(s.max) && s.max >= 1 && s.max <= MOST[s.type])) bad('MB1', `${where} setting "${s.id}": max 1–${MOST[s.type]}`)
      if (s.type === 'select') {
        if (!Array.isArray(s.options) || s.options.length < 2) bad('MB1', `${where} setting "${s.id}": a select needs two options or more`)
        else {
          if (!s.options.includes(s.default)) bad('MB1', `${where} setting "${s.id}": default "${s.default}" is not an option`)
          for (const [ch, v] of Object.entries(s.channel_default ?? {})) if (!s.options.includes(v) || !CHANNELS.includes(ch)) bad('MB1', `${where} setting "${s.id}": channel_default ${ch}=${v}`)
        }
      }
      if (s.type === 'number' && !(typeof s.min === 'number' && typeof s.max === 'number' && s.default >= s.min && s.default <= s.max)) bad('MB1', `${where} setting "${s.id}": min ≤ default ≤ max`)
    }
  }
  checkSettings(m.settings, 'page')
  const home = m.pages?.home
  if (!home?.file || !existsSync(join(dir, home.file))) bad('MB1', `pages.home.file ${home?.file} is missing`)
  for (const [id, s] of Object.entries(m.sections ?? {})) {
    if (!/^[a-z][a-z0-9_]{0,30}$/.test(id)) bad('MB1', `section "${id}": lower case letters, digits and _`)
    if (!s.file || !existsSync(join(dir, s.file))) bad('MB1', `section ${id}: ${s.file} is missing`)
    if (s.max !== undefined && !(Number.isInteger(s.max) && s.max >= 1 && s.max <= MAX_REPEAT)) bad('MB1', `section ${id}: max 1–${MAX_REPEAT}`)
    // a block the page needs is on it from the start
    if (s.required && !home?.sections?.includes(id)) bad('MB1', `section ${id} is required: put it in pages.home.sections`)
    checkSettings(s.settings, `section ${id}`)
  }
  for (const id of home?.sections ?? []) if (!m.sections?.[id]) bad('MB1', `pages.home.sections: no section "${id}"`)
  if (new Set(home?.sections ?? []).size !== (home?.sections ?? []).length) bad('MB1', 'pages.home.sections: a block twice')
  if (!Array.isArray(m.presets) || !m.presets.length) bad('MB1', 'presets: one colour scheme or more')
  for (const p of m.presets ?? []) {
    let pr
    try { pr = read(join('presets', p + '.json')) } catch { bad('MB1', `presets/${p}.json is missing`); continue }
    if (pr.key !== p) bad('MB1', `presets/${p}.json: key "${pr.key}"`)
    if (!pr.name?.zh || !pr.name?.en) bad('MB1', `presets/${p}.json: name needs zh and en`)
    const t = pr.tokens ?? {}
    for (const [k, kind] of Object.entries(TOKENS)) {
      const v = t[k]
      const ok = kind === 'color' ? typeof v === 'string' && /^#[0-9a-f]{6}$/i.test(v) : kind === 'number' ? typeof v === 'number' && v >= 0 && v <= 32
        : kind === 'font' ? FONTS.includes(v) : ['compact', 'normal', 'airy'].includes(v)
      if (!ok) bad('MB1', `presets/${p}.json: token ${k} = ${JSON.stringify(v)}`)
    }
    for (const k of Object.keys(t)) if (!(k in TOKENS)) bad('MB1', `presets/${p}.json: unknown token ${k}`)
    // MB11
    for (const [a, b, min] of PAIRS) {
      if (!/^#[0-9a-f]{6}$/i.test(t[a] ?? '') || !/^#[0-9a-f]{6}$/i.test(t[b] ?? '')) continue
      const r = contrast(t[a], t[b])
      if (r < min) bad('MB11', `presets/${p}.json: ${a} on ${b} is ${r.toFixed(2)}:1, under ${min}:1`)
    }
  }
  if (!existsSync(join(dir, 'README.md'))) bad('MB1', 'README.md is missing')
  else {
    const head = readFileSync(join(dir, 'README.md'), 'utf8').split('\n')[0]
    if (!head.endsWith(` ${m.version}`) && !head.endsWith(`）${m.version}`)) bad('MB1', `README.md: its first line ends with "${head.slice(-8)}", the version is ${m.version}`)
  }
  const shot = join(dir, 'screenshot.webp')
  if (!existsSync(shot)) bad('MB1', 'screenshot.webp is missing')
  else {
    const s = webpSize(shot), size = statSync(shot).size
    if (!s || s.w !== 1200 || s.h !== 900) bad('MB1', `screenshot.webp is ${s ? `${s.w}×${s.h}` : 'not a WebP'}, not 1200×900`)
    else if (size > SHOT_MAX) bad('MB1', `screenshot.webp is ${Math.round(size / 1024)} KB, over ${SHOT_MAX / 1024} KB: the market shows every template's`)
  }

  // MB7: the template's words, in every language
  let strings = {}
  try { strings = read('strings.json') } catch (e) { bad('MB7', `strings.json: ${e.message}`) }
  for (const [k, v] of Object.entries(strings)) {
    const miss = LANGS.filter(l => !(typeof v?.[l] === 'string' && v[l].trim()))
    if (miss.length) bad('MB7', `strings.json "${k}" has no ${miss.join(', ')}`)
  }
  // the owner's page names each setting and choice in their language:
  // <key>.set.<id> and <key>.set.<id>.<option>
  const named = (list, at) => {
    for (const st of list ?? []) {
      for (const k of [`${at}.${st.id}`, ...(st.type === 'select' ? (st.options ?? []).map(o => `${at}.${st.id}.${o}`) : [])]) {
        if (!strings[k]) bad('MB7', `strings.json has no "${k}" (the setting's name on the owner's page)`)
      }
    }
  }
  named(m.settings, `${key}.set`)
  // and each block and its settings: <key>.sec.<block>, <key>.sec.<block>.<id>[.<option>]
  for (const [id, sec] of Object.entries(m.sections ?? {})) {
    if (!strings[`${key}.sec.${id}`]) bad('MB7', `strings.json has no "${key}.sec.${id}" (the block's name on the owner's page)`)
    named(sec.settings, `${key}.sec.${id}`)
  }

  // the code
  const files = walk(dir)
  const code = files.filter(f => ['.vue', '.ts', '.js', '.mjs'].includes(extname(f)))
  let codeSize = 0, styleSize = 0
  const all = { template: '', script: '' }
  for (const f of code) {
    const rel = relative(dir, f)
    const src = readFileSync(f, 'utf8')
    const p = parts(f, src)
    codeSize += squeezed(p.script) + squeezed(p.template); styleSize += squeezed(p.style)
    all.template += p.template; all.script += p.script
    // MB2: the SDK, vue and its own files only
    for (const im of p.script.matchAll(/(?:^|[;\s])import\s+(?:type\s+)?(?:[\s\S]*?\sfrom\s+)?['"]([^'"]+)['"]|import\(\s*['"]([^'"]+)['"]\s*\)/g)) {
      const spec = im[1] ?? im[2]
      if (spec === '@hm/theme' || spec === 'vue') continue
      if (spec.startsWith('./') || spec.startsWith('../')) {
        const to = resolve(dirname(f), spec)
        if (to !== dir && !to.startsWith(dir + sep)) bad('MB2', `${rel}: imports ${spec}, outside the template`)
        continue
      }
      bad('MB2', `${rel}: imports ${spec}; only @hm/theme, vue and the template's own files`)
    }
    if (/\bimport\s*\(/.test(p.script.replace(/import\(\s*['"]\.\.?\/[^'"]+['"]\s*\)/g, ''))) bad('MB2', `${rel}: a dynamic import of something not its own`)
    const banned = [
      [/\bfetch\s*\(/, 'fetch'], [/\bXMLHttpRequest\b/, 'XMLHttpRequest'], [/\bWebSocket\b/, 'WebSocket'], [/\bEventSource\b/, 'EventSource'],
      [/\bsendBeacon\b/, 'navigator.sendBeacon'], [/document\s*\.\s*cookie/, 'document.cookie'], [/\blocalStorage\b/, 'localStorage (use remember)'],
      [/\bsessionStorage\b/, 'sessionStorage'], [/\bindexedDB\b/, 'indexedDB'], [/\beval\s*\(/, 'eval'], [/\bnew\s+Function\b/, 'new Function'],
      [/\binnerHTML\b|\bouterHTML\b|insertAdjacentHTML/, 'innerHTML'], [/(?:window|document)\s*\.\s*location|\blocation\s*\.\s*(?:href|assign|replace)/, 'location (use the SDK\'s links)'],
      [/\bwindow\s*\.\s*open\b/, 'window.open'], [/\bpostMessage\b/, 'postMessage'], [/\bimportScripts\b|\bWorker\s*\(/, 'workers'],
    ]
    for (const [re, what] of banned) if (re.test(p.script) || re.test(p.template)) bad('MB2', `${rel}: ${what}`)
    if (/\bv-html\b/.test(p.template)) bad('MB2', `${rel}: v-html`)
    // MB3: nothing from elsewhere
    for (const u of (p.script + p.template + p.style).matchAll(/(?:https?:)?\/\/(?:[a-z0-9-]+\.)+[a-z]{2,}[^\s'"`)]*/gi)) bad('MB3', `${rel}: ${u[0]}`)
    if (/@import\b/.test(p.style)) bad('MB3', `${rel}: @import in the styles`)
    if (/@font-face\b/.test(p.style)) bad('MB3', `${rel}: @font-face (fonts come from the platform)`)
    // MB4: no money worked out: no sums, differences or comparisons of the price fields
    const money = '(?:price|amount|total|threshold|original|saved|gap|belowMin|fee|subtotal|value_off)'
    const math = new RegExp(`\\.${money}\\b\\s*(?:[-+*/%]|[<>]=?(?!\\s*0\\b))|(?:[-+*/%]|(?<!=)[<>]=?)\\s*[\\w.]*\\.${money}\\b`)
    for (const [n, line] of (p.script + '\n' + p.template).split('\n').entries()) {
      if (math.test(line)) bad('MB4', `${rel}: works out money: ${line.trim().slice(0, 100)}`)
      void n
    }
    // MB7: no words written into the page (they go in strings.json)
    const text = p.template.replace(/\{\{[\s\S]*?\}\}/g, '').replace(/<[^>]*>/g, ' ')
    const cjk = (p.script + text).match(/[\u3400-\u9fff\uac00-\ud7af\u3040-\u30ff]+/)
    if (cjk) bad('MB7', `${rel}: "${cjk[0]}" written in the code; put it in strings.json`)
    const words = text.match(/[A-Za-z]{3,}(?:\s+[A-Za-z]{2,})+/)
    if (words) bad('MB7', `${rel}: "${words[0]}" written in the page; put it in strings.json`)
    // the template's own words used are there
    for (const tk of (p.script + p.template).matchAll(/\bt\(\s*['"]([\w.-]+)['"]/g)) {
      if (tk[1].startsWith(key + '.') && !strings[tk[1]]) bad('MB7', `${rel}: t('${tk[1]}') is not in strings.json`)
    }
  }
  // MB5, MB6: what every page shows and the marks the tests go by
  const src = all.script + all.template
  const must = [['HmPage', 'the page root <HmPage>'], ['HmStatusBar', 'the store\'s state <HmStatusBar>'], ['HmCartBar', 'the cart bar <HmCartBar>'],
    ['HmLangButton', 'the language button <HmLangButton>']]
  if (m.channels?.includes('delivery')) must.push(['HmReportLink', 'the way to report <HmReportLink>'], ['HmSkipLink', '"skip to the goods" <HmSkipLink>'])
  if (m.channels?.some(c => c === 'qr' || c === 'ipad')) must.push(['HmBill', 'what the table ordered <HmBill>'])
  for (const [c, what] of must) if (!new RegExp(`<${c}\\b`).test(all.template)) bad('MB5', `no ${what}`)
  if (!/useStore\s*\(/.test(src)) bad('MB5', 'the store\'s name: useStore()')
  // the owner's blocks are drawn
  if (Object.keys(m.sections ?? {}).length && !/<HmSections\b/.test(all.template) && !/useSections\s*\(/.test(src)) bad('MB5', 'it has blocks but does not draw them: <HmSections> or useSections()')
  for (const mark of ['item', 'cat']) if (!new RegExp(`data-hm="${mark}"`).test(all.template)) bad('MB6', `no data-hm="${mark}"`)
  if (!/data-hm="add"/.test(all.template) && !/<HmAdd\b/.test(all.template)) bad('MB6', 'no data-hm="add" (or <HmAdd>)')

  // MB3: the pictures it brings (its screenshot is the market's, not the page's)
  let assets = 0
  for (const f of files) {
    const ext = extname(f).toLowerCase()
    if (['.woff', '.woff2', '.ttf', '.otf'].includes(ext)) bad('MB3', `${relative(dir, f)}: fonts come from the platform`)
    if (!['.png', '.jpg', '.jpeg', '.webp', '.gif', '.svg', '.avif'].includes(ext) || f === shot) continue
    const n = statSync(f).size
    assets += n
    if (n > MAX_ASSET) bad('MB3', `${relative(dir, f)} is ${Math.round(n / 1024)} KB, over 200 KB`)
  }
  if (assets > MAX_ASSETS) bad('MB3', `the pictures add up to ${Math.round(assets / 1024)} KB, over 1 MB`)
  // MB12
  if (codeSize > MAX_CODE) bad('MB12', `its code is about ${Math.round(codeSize / 1024)} KB, over 60 KB`)
  if (styleSize > MAX_STYLE) bad('MB12', `its styles are about ${Math.round(styleSize / 1024)} KB, over 30 KB`)
  if (opt.since) checkVersion(dir, m, opt.since, bad)
  return { key, version: m.version, found, size: { code: codeSize, style: styleSize } }
}

// ---- MB14: versions ----

const git = (args, cwd) => execFileSync('git', args, { cwd, stdio: ['ignore', 'pipe', 'ignore'] }).toString()
const semver = v => (/^(\d+)\.(\d+)\.(\d+)$/.exec(v ?? '') ?? []).slice(1).map(Number)
function later(a, b) {
  const [x, y] = [semver(a), semver(b)]
  for (let i = 0; i < 3; i++) if (x[i] !== y[i]) return x[i] > y[i]
  return false
}

// what an owner may have saved for a template: its settings (and their
// options) and its blocks with theirs, by name
function savedNames(m) {
  const out = new Set()
  const settings = (list, at) => {
    for (const s of list ?? []) {
      out.add(`${at}${s.id}`)
      for (const o of s.type === 'select' ? s.options ?? [] : []) out.add(`${at}${s.id}=${o}`)
    }
  }
  settings(m.settings, '')
  for (const [id, sec] of Object.entries(m.sections ?? {})) {
    out.add(`section ${id}`)
    settings(sec.settings, `section ${id} · `)
  }
  for (const p of m.presets ?? []) out.add(`scheme ${p}`)
  return out
}

// MB14 against the template as it is at `since` (a git ref): changed means a
// later version; a name an owner may have saved (a setting, an option, a
// block) taken away means a major one, and a template the platform carries
// (builtin) takes no major version in its folder: the build has one copy of
// it, so the stores using it would lose their settings at once. It is made
// again under a new key, which the owners change to themselves
// (docs/STORE_THEME_DESIGN.md §17.11).
export function checkVersion(dir, m, since, bad) {
  const key = basename(dir)
  const top = git(['rev-parse', '--show-toplevel'], dir).trim()
  const rel = relative(top, dir).split(sep).join('/')
  let before
  try { before = JSON.parse(git(['show', `${since}:${rel}/theme.json`], top)) } catch { return } // new at since: nothing to compare
  // the README is not part of what the stores are drawn with
  const files = [git(['diff', '--name-only', since, '--', rel], top), git(['ls-files', '--others', '--exclude-standard', '--', rel], top)].join('\n').split('\n')
  const changed = files.some(f => f && f !== `${rel}/README.md`)
  if (changed && !later(m.version, before.version)) bad('MB14', `changed since ${since} but still version ${m.version}: raise it (${before.version} → a later one)`)
  else if (!changed && m.version !== before.version) bad('MB14', `version ${before.version} → ${m.version} with nothing changed`)
  if (later(before.version, m.version)) bad('MB14', `version ${m.version} is before ${before.version}`)
  const gone = [...savedNames(before)].filter(n => !savedNames(m).has(n))
  const major = semver(m.version)[0] > semver(before.version)[0]
  if (gone.length && !major) bad('MB14', `${gone.join(', ')} taken away: owners may have saved them, so it is a major version`)
  if (major && before.builtin) bad('MB14', `${key} is one the platform carries: a major version (${before.version} → ${m.version}) is made as a new template with a new key, not in this folder`)
}

// ---- the command ----

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const args = process.argv.slice(2)
  const json = args.includes('--json')
  const at = args.indexOf('--since')
  const since = at >= 0 ? args[at + 1] : ''
  const which = args.filter((a, i) => a !== '--json' && (at < 0 || (i !== at && i !== at + 1)))
  const dirs = which.length ? which.map(a => existsSync(a) ? resolve(a) : join(THEMES_DIR, a)) : themeFolders()
  let failed = 0
  const out = []
  for (const d of dirs) {
    if (!existsSync(join(d, 'theme.json'))) { console.error(`${d}: no theme.json`); failed++; continue }
    const r = checkTheme(d, { since })
    out.push(r)
    if (r.found.length) failed++
    if (!json) {
      const size = r.size ? ` · code ~${(r.size.code / 1024).toFixed(1)} KB, styles ~${(r.size.style / 1024).toFixed(1)} KB` : ''
      console.log(`${r.found.length ? '✗' : '✓'} ${r.key} ${r.version}${size}`)
      for (const f of r.found) console.log(`    ${f.rule}  ${f.text}`)
    }
  }
  if (json) console.log(JSON.stringify(out, null, 2))
  process.exit(failed ? 1 : 0)
}
