// Run with: node --test tests/csv.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { csvCell, csvPhone } from '../src/csv.ts'

test('a cell is never a formula (review R38)', () => {
  assert.equal(csvCell('=HYPERLINK("http://x","y")'), `"'=HYPERLINK(""http://x"",""y"")"`)
  assert.equal(csvCell('+cmd'), "'+cmd")
  assert.equal(csvCell('@SUM(A1)'), "'@SUM(A1)")
  assert.equal(csvCell('-2+3'), "'-2+3")
  assert.equal(csvCell('\tx'), "'\tx")
})

test('numbers and plain text stay as they are', () => {
  assert.equal(csvCell(-12.5), '-12.5')
  assert.equal(csvCell('-12.50'), '-12.50')
  assert.equal(csvCell('+639170000104'), '+639170000104')
  assert.equal(csvCell('退款 #3'), '退款 #3')
  assert.equal(csvCell('a, b'), '"a, b"')
})

test('a phone number kept whole stays text with its +', () => {
  assert.equal(csvPhone('+639171234567'), '"=""+639171234567"""')
  assert.equal(csvPhone('+63 917 *** 4567'), "'+63 917 *** 4567")
  assert.equal(csvPhone(''), '')
  assert.equal(csvPhone('+63917=1'), "'+63917=1")
})
