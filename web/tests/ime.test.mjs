// The input method's own key presses (review R11 F17-3).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { imeKey } from '../src/ime.ts'

test("the input method's Enter is not the page's", () => {
  assert.equal(imeKey({ isComposing: true, keyCode: 13 }), true) // Chrome, Firefox: still composing
  assert.equal(imeKey({ isComposing: false, keyCode: 229 }), true) // Safari: the composition ended just before
  assert.equal(imeKey({ isComposing: false, keyCode: 13 }), false) // a plain Enter
})
