// Every language other than Chinese and English must have every text of the
// customer, store and staff pages, with the same {placeholders} as English.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { check, fileKeys, helpFile, helpTexts, offers, offersFile, slashes, source } from '../scripts/i18n.mjs'

// Only the first 50: to show how two lists differ, node takes memory by the
// square of their length, outside the heap that --max-old-space-size limits. A
// list of 99,340 took 68 GB and froze a computer (2026-12-29).
test('every language is complete and keeps the placeholders', () => {
  assert.deepEqual(check().slice(0, 50), [])
})

// Windows writes views\admin\…: the back office's texts, not translated, are
// left out there as well.
test('the back office is told apart by its path on Windows too', () => {
  assert.equal(slashes('views\\admin\\strings.ts'), 'views/admin/strings.ts')
  const files = [...new Set(Object.values(source()).map(t => t.file)), ...Object.keys(fileKeys())]
  assert.ok(files.length > 50)
  assert.deepEqual(files.filter(f => f.includes('\\') || /^(views\/(admin|developers)|locales)/.test(f)).slice(0, 50), [])
})

// a checkout on Windows may have CRLF line ends; and yes or no, not the whole
// difference, for the reason above
const same = (file, text) => readFileSync(file, 'utf8').replaceAll('\r\n', '\n') === text

// The message assistant says offers in the pages' words: the server's copy of
// them is written by `node scripts/i18n.mjs offers` and must be up to date.
test('the server has the offer texts as they are', () => {
  assert.ok(same(offersFile, offers()), 'run: cd web && node scripts/i18n.mjs offers')
})

// The helper names pages and buttons as the screen does (internal/help): the
// server's copy of those texts is written by `node scripts/i18n.mjs help`.
test('the server has the texts the helper names as they are', () => {
  assert.ok(same(helpFile, helpTexts()), 'run: cd web && node scripts/i18n.mjs help')
})
