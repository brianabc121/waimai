// Every language other than Chinese and English must have every text of the
// customer, store and staff pages, with the same {placeholders} as English.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { check, offers, offersFile } from '../scripts/i18n.mjs'

test('every language is complete and keeps the placeholders', () => {
  assert.deepEqual(check(), [])
})

// The message assistant says offers in the pages' words: the server's copy of
// them is written by `node scripts/i18n.mjs offers` and must be up to date.
test('the server has the offer texts as they are', () => {
  assert.equal(readFileSync(offersFile, 'utf8'), offers(), 'run: cd web && node scripts/i18n.mjs offers')
})
