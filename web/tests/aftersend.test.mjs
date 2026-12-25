// Run with: node --test tests/aftersend.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { backIn } from '../src/im/afterSend.ts'

test('words that did not go are in the box again', () => {
  assert.equal(backIn('', 'hello'), 'hello')
  assert.equal(backIn('  \n', 'hello'), 'hello')
})

test('what was typed meanwhile stays after them, whatever it begins with', () => {
  assert.equal(backIn('are you free', 'hello'), 'hello\nare you free')
  assert.equal(backIn('hello again', 'hello'), 'hello\nhello again')
})
