// Run with: node --test tests/opslists.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { before, firstAgain } from '../src/opsLists.ts'
import { takedownTarget } from '../src/takedownTarget.ts'

const rows = (...ids) => ids.map(id => ({ id }))
const ids = l => l.map(x => x.id)

test('the next page is asked for from the last one read', () => {
  assert.equal(before([]), '0')
  assert.equal(before(rows(9, 8, 7)), '7')
})

test('the first page read again keeps what was read further down, once', () => {
  // 11 and 10 came in; 8 is on the page still
  assert.deepEqual(ids(firstAgain(rows(9, 8, 7, 6, 5), rows(11, 10, 9, 8), true)), [11, 10, 9, 8, 7, 6, 5])
  // the page is the whole list: what is not in it is gone
  assert.deepEqual(ids(firstAgain(rows(9, 8, 7), rows(9, 7), false)), [9, 7])
  // one that left the first page's stretch is not kept under it
  assert.deepEqual(ids(firstAgain(rows(9, 8, 7, 6), rows(9, 7), true)), [9, 7, 6])
})

test('more came on top than a page holds: the list starts again at the page', () => {
  // 100 to 51 were read; 101 to 170 came in, the page is 170 to 121
  const run = (from, n) => rows(...Array.from({ length: n }, (_, i) => from - i))
  assert.deepEqual(ids(firstAgain(run(100, 50), run(170, 50), true)), ids(run(170, 50)))
  assert.deepEqual(ids(firstAgain(run(100, 50), run(140, 50), true)).length, 90)
})

test('a list by time: one that moved to the top is not kept at its old place too', () => {
  const at = (id, min) => ({ id, at: min })
  const older = (x, last) => x.at < last.at
  const have = [at(1, 50), at(2, 40), at(3, 30), at(4, 20)]
  assert.deepEqual(ids(firstAgain(have, [at(4, 60), at(1, 50)], true, older)), [4, 1, 2, 3])
})

test('what is asked to be taken down: a comment by its number only', () => {
  for (const v of ['123', '#123', ' ＃ 123 ']) assert.deepEqual(takedownTarget('comment', v), { id: 123 })
  for (const v of ['https://site/p/123', '/p/123', 'https://site/u/abc1', 'abc 12', '0', '']) assert.equal(takedownTarget('comment', v), null, v)
  assert.deepEqual(takedownTarget('post', 'https://site/en/p/123?x=5'), { id: 123 })
  assert.deepEqual(takedownTarget('post', '#45'), { id: 45 })
  assert.equal(takedownTarget('post', 'https://site/u/45'), null)
  // review 1184f67 F33-11: 12 of 12abc, and 7 of a pick-up point's code, are no post
  for (const v of ['https://site/p/12abc', 'https://site/go/p/7K2M', 'https://site/go/p/77']) assert.equal(takedownTarget('post', v), null, v)
  assert.deepEqual(takedownTarget('post', 'https://site/p/123 看这条'), { id: 123 })
})

test('an account’s page cut in the middle of a letter is not read, and breaks nothing', () => {
  assert.deepEqual(takedownTarget('account', 'https://site/u/%E6%B2%B3?x=1'), { handle: '河' })
  assert.deepEqual(takedownTarget('account', '@hema'), { handle: 'hema' })
  for (const v of ['https://site/u/%E6%B2', '100%', '%']) assert.equal(takedownTarget('account', v), null, v)
})
