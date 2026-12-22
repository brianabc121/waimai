// Run with: node --test tests/seencore.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { born, leaveUnread, quiet, told } from '../src/im/seenCore.ts'

test('a page left as unread keeps quiet until it closes; one opened after reports', () => {
  const open = born()
  assert.equal(quiet(open), false)
  leaveUnread()
  // however long the marking takes: no clock is asked
  assert.equal(quiet(open), true)
  // the same conversation opened again, even in the same instant
  const again = born()
  assert.equal(quiet(again), false)
  assert.equal(quiet(open), true)
})

test('a marking that failed takes the quiet back', () => {
  const open = born()
  const stay = leaveUnread()
  assert.equal(quiet(open), true)
  stay()
  assert.equal(quiet(open), false)
  // an older marking's answer does not undo a newer one
  const first = leaveUnread()
  leaveUnread()
  first()
  assert.equal(quiet(open), true)
})

test('what was told is told once; a telling that failed is told again', () => {
  const t = told()
  const back = t.claim(120)
  assert.ok(back)
  assert.equal(t.claim(120), null, 'told already')
  assert.equal(t.claim(100), null, 'earlier ones are read with it')
  back()
  const second = t.claim(120)
  assert.ok(second, 'the report was lost: made again')
  // a later one told meanwhile stands when an earlier telling fails
  const later = t.claim(130)
  assert.ok(later)
  second()
  assert.equal(t.claim(125), null)
  t.reset()
  assert.ok(t.claim(1))
})
