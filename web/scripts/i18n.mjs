// Texts in languages other than Chinese and English (docs/I18N_DESIGN.md §8.3).
//
// The Chinese and English texts live in the code, as [zh, en] pairs in
// i18n.ts and the files that extend() it. Every other language has
// src/locales/<code>.json: key -> text. This script
//
//   node scripts/i18n.mjs source         prints every key with its Chinese and English (JSON)
//   node scripts/i18n.mjs zh-Hant        writes zh-Hant.json, converted from the Chinese (OpenCC)
//   node scripts/i18n.mjs check          lists missing keys, stray keys and broken {placeholders}
//   node scripts/i18n.mjs offers         writes the offer texts and money shapes the server uses
//                                        (internal/app/systexts/offer_texts.json, src/offerText.ts)
//   node scripts/i18n.mjs help           writes the texts the helper's catalog names (internal/help/texts.json)
//
// The platform back office (src/views/admin) and the open API's developers'
// page (src/views/developers) speak Chinese and English only, so their texts
// are left out.
import { readFileSync, writeFileSync, readdirSync, statSync } from 'node:fs'
import { join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'
import { moneyShape } from '../src/moneyFmt.ts'
import { offerKeys } from '../src/offerText.ts'

const root = join(fileURLToPath(import.meta.url), '../../src')
// srcPath: a file's path under src as the code writes it, with / on Windows too
// (there relative() gives views\admin\…, and the back office's texts were not
// told apart: 99,340 texts "missing", 2026-12-29).
export const slashes = p => p.replaceAll('\\', '/')
export const srcPath = f => slashes(relative(root, f))
export const LANGS = ['zh-Hant', 'th', 'vi', 'fr', 'ar', 'es', 'ru', 'ja', 'my', 'km']

function files(dir) {
  return readdirSync(dir).flatMap(n => {
    const p = join(dir, n)
    return statSync(p).isDirectory() ? files(p) : /\.(ts|vue)$/.test(n) ? [p] : []
  })
}

const lit = String.raw`(?:'(?:\\.|[^'\\])*'|"(?:\\.|[^"\\])*")`
const entry = new RegExp(String.raw`(?:'([^']+)'|([A-Za-z_]\w*))\s*:\s*\[\s*(${lit})\s*,\s*(${lit})\s*\]`, 'g')
const str = s => Function(`"use strict"; return (${s})`)()

// source: key -> { zh, en, file }, from i18n.ts and every file that extend()s it.
export function source() {
  const out = {}
  for (const [file, key, zh, en] of texts()) out[key] = { zh: str(zh), en: str(en), file }
  return out
}

// fileKeys: file -> the keys of the texts it holds, for the build (texts.mjs).
export function fileKeys() {
  const out = {}
  for (const [file, key] of texts()) (out[file] ??= []).push(key)
  return out
}

// adminSource: the platform's back office's texts, which have Chinese and
// English only (they are not translated): key -> { zh, en, file }.
export function adminSource() {
  const out = {}
  for (const [file, key, zh, en] of texts(true)) out[key] = { zh: str(zh), en: str(en), file }
  return out
}

function* texts(admin = false) {
  for (const f of files(root)) {
    const rel = srcPath(f)
    if (admin !== rel.startsWith('views/admin') || rel.startsWith('views/developers') || rel.startsWith('locales')) continue
    const s = readFileSync(f, 'utf8')
    if (rel !== 'i18n.ts' && !s.includes('extend(')) continue
    const body = rel === 'i18n.ts' ? s.slice(s.indexOf('const dict'), s.indexOf('export function extend')) : s
    for (const m of body.matchAll(entry)) yield [rel, m[1] ?? m[2], m[3], m[4]]
  }
}

const holes = s => [...String(s).matchAll(/\{(@[\w.>-]+|\w+)(?:, plural,)?/g)].map(m => m[1]).filter((v, i, a) => a.indexOf(v) === i).sort().join(',')

export function check() {
  const src = source()
  const problems = []
  for (const l of LANGS) {
    let tr = {}
    try { tr = JSON.parse(readFileSync(join(root, 'locales', l + '.json'), 'utf8')) } catch { problems.push(`${l}: no file`); continue }
    for (const k in src) {
      if (!(k in tr)) { problems.push(`${l}: missing ${k}`); continue }
      const want = holes(src[k].en), got = holes(tr[k])
      if (want !== got && got !== holes(src[k].zh)) problems.push(`${l}: ${k} has {${got}} but the English has {${want}}`)
    }
    for (const k in tr) if (!(k in src)) problems.push(`${l}: stray key ${k}`)
  }
  return problems
}

// offers: what the message assistant needs to say offers as the pages do
// (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §5.2): the offer texts in every
// language, and how each currency a store can have is shown.
export const offersFile = join(root, '../../internal/app/systexts/offer_texts.json')
export function offers() {
  const src = source(), texts = {}
  const tr = Object.fromEntries(LANGS.map(l => [l, JSON.parse(readFileSync(join(root, 'locales', l + '.json'), 'utf8'))]))
  for (const k of offerKeys) {
    if (!src[k]) throw new Error('offer text ' + k + ' is not in the code')
    texts[k] = { zh: src[k].zh, en: src[k].en }
    for (const l of LANGS) if (tr[l][k]) texts[k][l] = tr[l][k]
  }
  const go = readFileSync(join(root, '../../internal/app/currency.go'), 'utf8')
  const codes = [...new Set([...go.matchAll(/:\s*"([A-Z]{3})"/g)].map(m => m[1]))].sort()
  const money = {}
  for (const c of codes) { const s = moneyShape(c); money[c] = [s.symbol, s.digits] }
  const lines = o => '{\n' + Object.entries(o).map(([k, v]) => ' ' + JSON.stringify(k) + ': ' + JSON.stringify(v)).join(',\n') + '\n}'
  return '{\n"texts": ' + lines(texts) + ',\n"money": ' + lines(money) + '\n}\n'
}

// help: the texts the helper's catalog names by key (docs/HELPER_DESIGN.md
// 18.1): a page's name in the side menu, the button a step lights up (those of
// the platform's back office in Chinese and English only, as it has them). The
// helper shows them as the screen does, in every language, on any page,
// whether or not that page's texts are loaded; the server sends them with the
// catalog (internal/help/texts.json).
export const helpFile = join(root, '../../internal/help/texts.json')
export function helpTexts() {
  // the platform's back office's catalog (admin.json) names its pages' own
  // texts, in Chinese and English as its pages have them
  const src = { ...adminSource(), ...source() }, dir = join(root, '../../internal/help/catalog'), keys = new Set()
  for (const n of readdirSync(dir).filter(n => n.endsWith('.json')).sort()) {
    for (const e of JSON.parse(readFileSync(join(dir, n), 'utf8')).entries) {
      if (e.label) keys.add(e.label)
      for (const k of e.nav ?? []) keys.add(k)
      for (const st of e.steps ?? []) {
        if (st.label) keys.add(st.label)
        if (typeof st.text === 'string') keys.add(st.text)
      }
      for (const x of [e.say, e.note]) if (typeof x === 'string') keys.add(x)
    }
  }
  // what the hippo says (internal/help/tips, docs/HELPER_DESIGN.md §12.5)
  const tips = join(root, '../../internal/help/tips')
  for (const n of readdirSync(tips).filter(n => n.endsWith('.json')).sort()) {
    const f = JSON.parse(readFileSync(join(tips, n), 'utf8'))
    for (const tip of f.tips ?? []) keys.add(tip.text)
    for (const h of f.holidays ?? []) keys.add(h.text)
  }
  // and the texts those name: {@mx.restore}, {@settings>stations} (src/help/catalog.ts fill)
  for (const k of keys) for (const m of String(src[k]?.zh ?? '').matchAll(/\{@([\w.>-]+)\}/g)) for (const r of m[1].split('>')) keys.add(r)
  const tr = Object.fromEntries(LANGS.map(l => [l, JSON.parse(readFileSync(join(root, 'locales', l + '.json'), 'utf8'))]))
  const texts = {}
  for (const k of [...keys].sort()) {
    if (!src[k]) throw new Error(`help text ${k} is not in the code`)
    texts[k] = { zh: src[k].zh, en: src[k].en }
    for (const l of LANGS) if (tr[l][k]) texts[k][l] = tr[l][k]
  }
  return '{\n' + Object.entries(texts).map(([k, v]) => JSON.stringify(k) + ': ' + JSON.stringify(v)).join(',\n') + '\n}\n'
}

async function zhHant() {
  const OpenCC = await import('opencc-js')
  const conv = OpenCC.Converter({ from: 'cn', to: 'twp' })
  const out = {}
  // 项目 here is something a store does (or a line, an entry), 項目; the
  // converter takes it for a project, 專案, which only an open-source one is
  for (const [k, v] of Object.entries(source())) out[k] = conv(v.zh).replace(/(?<!開源)專案/g, '項目')
  writeFileSync(join(root, 'locales', 'zh-Hant.json'), JSON.stringify(out, null, 0).replace(/","/g, '",\n"').replace(/^\{/, '{\n').replace(/\}$/, '\n}\n'))
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const cmd = process.argv[2]
  if (cmd === 'source') console.log(JSON.stringify(source(), null, 1))
  else if (cmd === 'zh-Hant') await zhHant()
  else if (cmd === 'offers') writeFileSync(offersFile, offers())
  else if (cmd === 'help') writeFileSync(helpFile, helpTexts())
  else if (cmd === 'check') {
    const p = check()
    console.log(p.length ? p.join('\n') : 'all languages complete')
    process.exitCode = p.length ? 1 : 0
  } else console.log('usage: node scripts/i18n.mjs source|zh-Hant|check|offers|help')
}
