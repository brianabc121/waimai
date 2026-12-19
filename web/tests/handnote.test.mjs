// The handwritten note of a line at the dine-in desk (handNote.ts,
// docs/DINE_IN_ORDER_DESIGN.md §14).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { dropTyping, findTag, noteParts, sentNote, toggleUsual, typingPart, usualShown } from '../src/handNote.ts'

test('parts between Chinese or English commas, trimmed, the empty left out', () => {
  assert.deepEqual(noteParts(' 炸老一点 ，少放盐,, no onion '), ['炸老一点', '少放盐', 'no onion'])
  assert.deepEqual(noteParts(''), [])
  // 、 is part of the words: 葱、蒜都不要 stays one part
  assert.deepEqual(noteParts('葱、蒜都不要，炸老一点'), ['葱、蒜都不要', '炸老一点'])
})

test('a usual part goes in after the others and comes out again', () => {
  assert.equal(toggleUsual('', '炸老一点', 50), '炸老一点')
  assert.equal(toggleUsual('少放盐', '炸老一点', 50), '少放盐，炸老一点')
  assert.equal(toggleUsual('少放盐，炸老一点', '炸老一点', 50), '少放盐')
  assert.equal(toggleUsual('extra crispy', 'no onion', 50, ', '), 'extra crispy, no onion')
  // words are never cut: a part that does not fit is not put in (少放盐，炸老一点 is 8)
  assert.equal(toggleUsual('少放盐', '炸老一点', 7), '少放盐')
  assert.equal(toggleUsual('少放盐', '炸老一点', 8), '少放盐，炸老一点')
})

test('what is being typed is after the last comma; Enter drops it from the box', () => {
  assert.equal(typingPart('炸老一点，葱'), '葱')
  assert.equal(typingPart('葱'), '葱')
  assert.equal(typingPart('炸老一点，'), '')
  assert.equal(typingPart('a, b'), 'b')
  assert.equal(dropTyping('炸老一点，葱'), '炸老一点')
  assert.equal(dropTyping('葱'), '')
})

test('the note sent has no commas or spaces at its ends', () => {
  assert.equal(sentNote(' ，炸老一点，少放盐， '), '炸老一点，少放盐')
  assert.equal(sentNote('no onion, '), 'no onion')
  assert.equal(sentNote('，'), '')
})

test('usual words that are a tag of the store already are left out', () => {
  const u = [{ text: '不要葱', n: 9 }, { text: '炸老一点', n: 4 }]
  assert.deepEqual(usualShown(u, ['分开装', '不要葱']), [{ text: '炸老一点', n: 4 }])
  assert.deepEqual(usualShown(undefined, []), [])
})

test('typed words find the first tag holding them, case aside', () => {
  const tags = [{ n: '分开装' }, { n: '不要葱' }, { n: 'No Onion' }]
  assert.equal(findTag(tags, x => x.n, '葱')?.n, '不要葱')
  assert.equal(findTag(tags, x => x.n, 'onion')?.n, 'No Onion')
  assert.equal(findTag(tags, x => x.n, ' '), null)
  assert.equal(findTag(tags, x => x.n, '辣'), null)
})
