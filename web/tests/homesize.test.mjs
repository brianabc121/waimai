// Run with: node --test tests/homesize.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { sizeBox } from '../src/homeSize.ts'

test('a size typed before the place is picked is said in that country’s unit', () => {
  const b = sizeBox()
  // 50 typed in ㎡, then a place in Dubai (sq ft)
  assert.equal(b.unit('50', true), '538')
  assert.equal(b.out('538'), 50)
  // and back to a place in Manila
  assert.equal(b.unit('538', false), '50')
  assert.equal(b.out('50'), 50)
})

test('one read goes back as it was, one typed again is read in the box’s unit', () => {
  const b = sizeBox()
  assert.equal(b.read(52.3), '52.3')
  assert.equal(b.unit('52.3', true), '563')
  assert.equal(b.out('563'), 52.3) // not 563 ft² back: 52.3
  assert.equal(b.out('600'), 55.7)
  assert.equal(b.unit('600', false), '55.7')
  assert.equal(b.out('55.7'), 55.7)
})

test('the same unit again changes nothing typed, an empty box stays so', () => {
  const b = sizeBox()
  assert.equal(b.unit('', true), '')
  assert.equal(b.out(''), 0)
  assert.equal(b.unit('1200', true), '1200')
  assert.equal(b.out('1200'), 111.5)
  assert.equal(sizeBox().unit('80', false), '80')
})
