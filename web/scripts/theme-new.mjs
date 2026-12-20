// Begin a new store template from the starter one (docs/STORE_THEME_API.md §9):
//
//   node scripts/theme-new.mjs gallery "画廊" ["Gallery"]
//   make theme-new KEY=gallery NAME=画廊 [NAME_EN=Gallery]
//
// copies src/themes/starter to src/themes/<key>, gives it its key, names and
// version 0.1.0, and moves the starter's words (starter.*) to the new key, so
// that `make theme-check THEME=<key>` passes before anything is changed. The
// screenshot is the starter's until the template has one of its own.
import { cpSync, existsSync, readdirSync, readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { THEMES_DIR, checkTheme } from './theme-check.mjs'

const [key, name, nameEn] = process.argv.slice(2)
if (!key || !name) {
  console.error('usage: node scripts/theme-new.mjs <key> <名字> [English name]')
  process.exit(2)
}
if (!/^[a-z][a-z0-9_]{1,30}$/.test(key)) {
  console.error(`key "${key}": lower case letters, digits and _, starting with a letter (2–31 of them)`)
  process.exit(2)
}
const to = join(THEMES_DIR, key)
if (existsSync(to) || ['sdk', 'fixtures', 'starter'].includes(key)) {
  console.error(`src/themes/${key} is taken`)
  process.exit(2)
}

cpSync(join(THEMES_DIR, 'starter'), to, { recursive: true })

const edit = (f, fn) => { const p = join(to, f); writeFileSync(p, fn(readFileSync(p, 'utf8'))) }
edit('theme.json', s => {
  const m = JSON.parse(s)
  m.key = key
  m.version = '0.1.0'
  m.name = { zh: name, en: nameEn || key }
  m.summary = { zh: '（一句话说清这套模板适合谁、长什么样）', en: '(who this template is for and how it looks, in a sentence)' }
  m.builtin = false
  return JSON.stringify(m, null, 2) + '\n'
})
// the starter's own words become the new template's
edit('strings.json', s => s.replaceAll('"starter.', `"${key}.`))
edit('Home.vue', s => s.replace(/^\/\/ The starter template[\s\S]*?\n(?=import )/m, `// The ${key} template's store page (started from the starter one).\n`))
for (const f of ['Home.vue', ...readdirSync(join(to, 'sections')).filter(f => f.endsWith('.vue')).map(f => 'sections/' + f)]) {
  edit(f, s => s.replaceAll("t('starter.", `t('${key}.`))
}
edit('README.md', () => `# ${name}（${key}）0.1.0

从入门模板（starter）抄来的，改成自己的样子以后把这一页写清楚：长什么样、设置、要准备的图、文件。照着 [classic/README.md](../classic/README.md) 写。

改完跑 \`make theme-check THEME=${key}\`，规矩见 [STORE_THEME_API.md](../../../../docs/STORE_THEME_API.md)。
`)

const r = checkTheme(to)
console.log(`src/themes/${key} made from the starter template`)
for (const f of r.found) console.log(`    ${f.rule}  ${f.text}`)
process.exit(r.found.length ? 1 : 0)
