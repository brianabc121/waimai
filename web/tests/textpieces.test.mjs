// Run with: node --test tests/textpieces.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { textPieces } from '../src/textPieces.ts'

const urls = s => textPieces(s).flatMap(p => p.url ? [p.url] : [])

test('words without an address are one piece', () => {
  assert.deepEqual(textPieces('今晚七点见'), [{ t: '今晚七点见' }])
  assert.deepEqual(textPieces('http://localhost is no address'), [{ t: 'http://localhost is no address' }])
})
test('the marks after an address are not part of it', () => {
  assert.deepEqual(textPieces('看 https://a.co/b. 好'), [{ t: '看 ' }, { t: 'https://a.co/b', url: 'https://a.co/b' }, { t: '. 好' }])
  assert.deepEqual(urls('(see https://a.co/b)'), ['https://a.co/b'])
  assert.deepEqual(urls('[https://a.co/b?c=1].'), ['https://a.co/b?c=1'])
})
test('a bracket the address opened itself stays (review d70f746 F21-14)', () => {
  const m = 'https://en.wikipedia.org/wiki/Mango_(fruit)'
  assert.deepEqual(urls(m), [m])
  assert.deepEqual(urls(`(see ${m})`), [m])
  assert.deepEqual(urls(`${m}.`), [m])
  assert.deepEqual(urls('https://a.co/x[1]!'), ['https://a.co/x[1]'])
})
