// Deals the translations out by page (docs/PERFORMANCE_DESIGN.md P13), so that
// a Thai customer who opens the mall downloads the mall's Thai texts and not
// those of the whole system. src/locales/<code>.json stay as they are; the
// build
//   - writes, for every script file that holds texts, a file per language with
//     the translations of just those: assets/texts/th-1a2b3c4d/17.json (the
//     folder's name changes with any of its contents, so browsers keep them
//     for ever, as they do scripts);
//   - puts withTexts() (src/i18n.ts) around every import() in the code, with
//     the numbers of the text files that the page and all it brings along need.
// A text belongs to the file that holds its Chinese and English, and is there
// exactly when that file is: a page cannot get its script without its texts.
import { createHash } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'
import { fileKeys, LANGS } from './i18n.mjs'

const root = join(fileURLToPath(import.meta.url), '../../src')
const file = id => relative(root, id.split('?')[0])
const ASKED = /(["'`])__TEXTS_(\w+)__\1/g

export function splitTexts() {
  const keys = fileKeys()
  let targets, plan // the modules import()ed, by the number in their mark

  // The scripts are known: number the ones with texts, and answer each mark.
  function make(chunks) {
    const all = Object.values(chunks)
    const holds = c => Object.keys(c.modules).flatMap(id => keys[file(id)] ?? [])
    const parts = all.map(c => ({ c, keys: [...new Set(holds(c))].sort() })).filter(p => p.keys.length)
      .sort((a, b) => a.keys[0] < b.keys[0] ? -1 : 1)
    const number = new Map(parts.map((p, i) => [p.c.fileName, i]))
    const needs = from => { // the numbers of the text files of these scripts and those they import
      const seen = new Set(from)
      for (const c of seen) for (const f of c.imports) if (chunks[f]) seen.add(chunks[f])
      return [...seen].map(c => number.get(c.fileName)).filter(n => n !== undefined).sort((a, b) => a - b)
    }
    const first = needs(all.filter(c => c.isEntry))
    const home = new Map(all.flatMap(c => Object.keys(c.modules).concat(c.facadeModuleId ?? []).map(id => [id, c])))
    const answers = { FIRST: first.join('.') }
    targets.forEach((id, i) => {
      answers[i] = home.has(id) ? needs([home.get(id)]).filter(n => !first.includes(n)).join('.') : ''
    })
    const files = {}, dirs = []
    for (const l of LANGS) {
      const tr = JSON.parse(readFileSync(join(root, 'locales', l + '.json'), 'utf8'))
      const out = parts.map(p => JSON.stringify(Object.fromEntries(p.keys.filter(k => k in tr).map(k => [k, tr[k]]))))
      const dir = `${l}-${createHash('sha256').update(out.join('\n')).digest('hex').slice(0, 8)}`
      dirs.push(dir)
      out.forEach((s, i) => { files[`assets/texts/${dir}/${i}.json`] = s })
    }
    answers.DIRS = dirs.join(' ')
    return { answers, files }
  }

  return {
    name: 'split-texts',
    apply: 'build',
    enforce: 'post', // after import.meta.glob is spelled out, before Vite looks at the import()s
    buildStart() { targets = []; plan = undefined },
    async transform(code, id) {
      if (!id.startsWith(root) || file(id) === 'i18n.ts' || !code.includes('import(')) return null
      const found = []
      const walk = n => {
        if (Array.isArray(n)) return n.forEach(walk)
        if (!n || typeof n.type !== 'string') return
        if (n.type === 'ImportExpression' && typeof n.source.value === 'string') found.push(n)
        for (const k in n) if (typeof n[k] === 'object') walk(n[k])
      }
      walk(this.parse(code))
      if (!found.length) return null
      let out = code
      for (const n of found.sort((a, b) => b.start - a.start)) {
        const to = await this.resolve(n.source.value, id)
        const i = targets.push(to?.id ?? '') - 1
        out = `${out.slice(0, n.start)}__withTexts(() => ${out.slice(n.start, n.end)}, "__TEXTS_${i}__")${out.slice(n.end)}`
      }
      return { code: `import { withTexts as __withTexts } from ${JSON.stringify(join(root, 'i18n.ts'))};\n${out}`, map: null }
    },
    renderChunk(code, _chunk, _options, { chunks }) {
      if (!code.includes('__TEXTS_')) return null
      plan ??= make(chunks)
      return { code: code.replace(ASKED, (_, q, i) => JSON.stringify(plan.answers[i])), map: null }
    },
    generateBundle() {
      for (const [fileName, source] of Object.entries(plan.files)) this.emitFile({ type: 'asset', fileName, source })
    },
  }
}
