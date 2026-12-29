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
test('words written without spaces go on after the address (review bea0966 F11b…-6)', () => {
  assert.deepEqual(urls('看https://a.co/b快来'), ['https://a.co/b'])
  assert.deepEqual(textPieces('看https://a.co/b快来').map(p => p.t), ['看', 'https://a.co/b', '快来'])
  assert.deepEqual(urls('ดูhttps://a.co/bมาเร็ว'), ['https://a.co/b'])
  assert.deepEqual(urls('https://a.co/bមក'), ['https://a.co/b'])
  assert.deepEqual(urls('https://a.co/bလာပါ'), ['https://a.co/b'])
  assert.deepEqual(urls('https://a.co/bです'), ['https://a.co/b'])
  // an address with coded letters, and one with letters of a script with spaces, are whole
  assert.deepEqual(urls('https://a.co/%E5%A5%BD?q=1#x'), ['https://a.co/%E5%A5%BD?q=1#x'])
  assert.deepEqual(urls('https://a.co/é/привет'), ['https://a.co/é/привет'])
})
