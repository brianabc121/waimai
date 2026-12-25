// Review d70f746, batch 6: what the pages work out by themselves.
// Run with: node --test tests/review_r12_b6.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { lines } from '../src/canvasText.ts'

test('F12-5: what was seen in one city is sent as seen there, also when another is chosen at once', async () => {
  const sent = []
  globalThis.fetch = async (_, o) => { sent.push(JSON.parse(o.body)); return new Response('{}') }
  const { flush, postEvent, readingCity } = await import('../src/postStats.ts')
  readingCity(3)
  postEvent(10, 'open', 'plaza')
  readingCity(3, [1, 2], 'Makati') // the same city read again: nothing to tell yet
  assert.equal(sent.length, 0)
  readingCity(5)
  postEvent(11, 'view', 'plaza')
  flush()
  assert.deepEqual(sent.map(x => [x.city, x.events.map(e => e.id)]), [[3, [10, 10]], [5, [11]]])
})

test('F12-16: a mark or two hang over a line, no more, and no line is empty', () => {
  const w = s => [...s].length
  assert.deepEqual(lines(w, '太好了！！！！！！', 3, 4), ['太好了！！', '！！！！'])
  assert.deepEqual(lines(w, '卤肉饭，加蛋', 3, 3), ['卤肉饭，', '加蛋'])
  // a letter wider than the line by itself
  const wide = s => [...s].reduce((n, c) => n + (c === '宽' ? 9 : 1), 0)
  assert.deepEqual(lines(wide, '宽ab', 5, 3), ['宽', 'ab'])
  assert.deepEqual(lines(wide, 'ab宽', 5, 3), ['ab', '宽'])
})
