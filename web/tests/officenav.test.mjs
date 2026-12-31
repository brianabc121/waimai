// Run with: node --test tests/officenav.test.mjs
// The back office's frame (menu, top bar) comes with every page of it, so it
// brings the words of the menu and its own, not the pages' (stock.ts,
// checkout.ts …: 577 KB of the order desk's 902 came that way, docs/
// MERCHANT_PERF_DESIGN.md SD4). A word the menu needs goes in
// src/officeNav.ts, out of the page's file, which then imports officeNav.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { join, relative, resolve } from 'node:path'
import { broughtBy } from './brought.mjs'

const src = resolve(import.meta.dirname, '../src')
const code = f => readFileSync(f, 'utf8')
const core = broughtBy(join(src, 'main.ts'))   // assets/core.js: every page has it
const frame = broughtBy(join(src, 'views/StaffLayout.vue'))
const own = [...frame.keys()].filter(f => !core.has(f))

// the files with words that belong to the frame
const WORDS = ['officeNav.ts', 'orderKind.ts', 'presence.ts', 'perms.ts', 'workShifts.ts', 'feeLock.ts', 'stickers.ts',
  'help/helpStrings.ts', 'views/parcel/parcelBrief.ts', 'views/signup/signupStrings.ts', 'views/start/startStrings.ts', 'views/start/newStoreStrings.ts']

test("the back office's frame brings no page's words", () => {
  for (const f of own.filter(f => /\bextend\(/.test(code(f)) && !WORDS.includes(relative(src, f)))) {
    const way = []
    for (let x = f; x; x = frame.get(x)) way.push(relative(src, x))
    assert.fail(`${way.join(' ← ')}: every page of the back office would download it. Put the words the frame shows in src/officeNav.ts, or fetch the part that needs them later (lazyPart.ts)`)
  }
})

test('and every word it shows is there', () => {
  const words = new Set(['fh.name']) // the helper's button has it (HelperStub.vue), on every page
  for (const f of new Set([...own, ...core.keys()])) for (const m of code(f).matchAll(/(?:^|[,{])\s*'?([\w.]+)'?: \[/gm)) words.add(m[1])
  const missing = []
  for (const f of own) for (const m of code(f).matchAll(/\bt\('([\w.]+)'/g)) {
    const k = m[1]
    if (!k.endsWith('.') && !words.has(k)) missing.push(`${relative(src, f)}: ${k}`)
  }
  assert.deepEqual([...new Set(missing)], [], 'a word that only a page has: put it in src/officeNav.ts')
})
