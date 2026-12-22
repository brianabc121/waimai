// Run with: node --test tests/aftersend.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { leftAfter } from '../src/im/afterSend.ts'

test('what was sent goes; what was typed after it stays, alone', () => {
  assert.equal(leftAfter('hello', 'hello'), '')
  assert.equal(leftAfter('hello are you free', 'hello'), 'are you free')
  assert.equal(leftAfter('hello\nsecond line', 'hello'), 'second line')
})

test('words rewritten while it went are left as the person has them', () => {
  assert.equal(leftAfter('hi there', 'hello'), 'hi there')
  assert.equal(leftAfter('', 'hello'), '')
  assert.equal(leftAfter('something', ''), 'something')
})
