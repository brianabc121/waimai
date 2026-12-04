// Run with: node --test tests/scale.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { lineSplitter, parseScale, steadyWeights } from '../src/scale.ts'

test('the lines shop scales send', () => {
  assert.deepEqual(parseScale('ST,GS,+  2.345kg'), { g: 2345, steady: true })
  assert.deepEqual(parseScale('US,NT,+0001.20 kg'), { g: 1200, steady: false })
  assert.deepEqual(parseScale('W:  1250 g'), { g: 1250, steady: null })
  assert.deepEqual(parseScale('   2.50 KG'), { g: 2500, steady: null })
  assert.deepEqual(parseScale('+002.345'), { g: 2345, steady: null })
  assert.deepEqual(parseScale('ST,GS,-  0.015kg'), { g: -15, steady: true })
  assert.deepEqual(parseScale('  5.00 lb'), { g: 2268, steady: null })
  assert.deepEqual(parseScale('ST,NT,+  12.5 oz'), { g: 354, steady: true })
  assert.equal(parseScale('ERR'), null)
  assert.equal(parseScale(''), null)
})

test('a weight counts when steady, or three the same, and only once', () => {
  const w = steadyWeights()
  assert.equal(w({ g: 2345, steady: false }), null)
  assert.equal(w({ g: 2345, steady: true }), 2345)
  assert.equal(w({ g: 2345, steady: true }), null, 'the same weight again is not new')
  assert.equal(w({ g: 0, steady: true }), null)
  assert.equal(w({ g: 2345, steady: true }), 2345, 'taken off and put back: new')
  const q = steadyWeights()
  assert.equal(q({ g: 1250, steady: null }), null)
  assert.equal(q({ g: 1250, steady: null }), null)
  assert.equal(q({ g: 1250, steady: null }), 1250)
  assert.equal(q({ g: 1260, steady: null }), null)
})

test('lines come in pieces', () => {
  const split = lineSplitter()
  assert.deepEqual(split('ST,GS,+  2.3'), [])
  assert.deepEqual(split('45kg\r\nST,GS,+  2.345kg\r\n'), ['ST,GS,+  2.345kg', 'ST,GS,+  2.345kg'])
  assert.deepEqual(split('\n\nW: 10 g\n'), ['W: 10 g'])
})
