// Run with: node --test tests/dhash.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { dbits } from '../src/views/work/proofPhoto.ts'

test('a picture getting darker to the right is all ones, brighter all zeros', () => {
  assert.equal(dbits(x => 100 - x), 'ffffffffffffffff')
  assert.equal(dbits(x => x), '0000000000000000')
})

test('each row is a byte, the left pixel the high bit', () => {
  // row 0: only the first pixel is brighter than its neighbour
  const at = (x, y) => (y === 0 && x === 0 ? 10 : 0)
  assert.equal(dbits(at), '8000000000000000')
  // the last row's last pair
  const last = (x, y) => (y === 7 && x === 7 ? 10 : 0)
  assert.equal(dbits(last), '0000000000000001')
})

test('the same picture a little brighter is the same hash', () => {
  const pic = (x, y) => ((x * 37 + y * 91) % 17) * 10
  assert.equal(dbits((x, y) => pic(x, y) * 1.1 + 5), dbits(pic))
})
