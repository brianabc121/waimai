// The common reasons of ReasonSheet (reasonPicks.ts): which fit an order, and
// how a tap puts one in the box or takes it out (handNote.ts toggleUsual).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { REASON_MAX, reasonPicks } from '../src/reasonPicks.ts'
import { noteParts, sentNote, toggleUsual } from '../src/handNote.ts'

test('"too far" only for a delivery', () => {
  assert.ok(reasonPicks('cancel', 'delivery').includes('far'))
  assert.ok(reasonPicks('reject', 'delivery').includes('far'))
  assert.ok(!reasonPicks('cancel', 'pickup').includes('far'))
  assert.ok(!reasonPicks('reject', 'dine_in').includes('far'))
  assert.deepEqual(reasonPicks('cancel', 'pickup'), ['customer_asked', 'sold_out', 'too_busy', 'no_answer', 'duplicate'])
  // a table called off has its own (docs/ORDER_ACTIONS_DESIGN.md §12)
  assert.deepEqual(reasonPicks('cancel', 'dine_in'), ['guests_left', 'wrong_table', 'sold_out', 'too_busy', 'duplicate'])
})

test('a failed delivery has its own reasons; after-sales has none', () => {
  assert.deepEqual(reasonPicks('close', 'delivery'), ['no_answer', 'wrong_address', 'refused', 'not_wanted'])
  assert.deepEqual(reasonPicks('resolve', 'delivery'), [])
  assert.deepEqual(reasonPicks('decline', 'pickup'), [])
})

test('tapping reasons fills the box, between commas, and takes them out again', () => {
  let box = toggleUsual('', '商品卖完了', REASON_MAX)
  assert.equal(box, '商品卖完了')
  box = toggleUsual(box, '店里太忙做不过来', REASON_MAX)
  assert.equal(box, '商品卖完了，店里太忙做不过来')
  assert.deepEqual(noteParts(box), ['商品卖完了', '店里太忙做不过来'])
  box = toggleUsual(box, '商品卖完了', REASON_MAX)
  assert.equal(box, '店里太忙做不过来')
  // what was typed stays; a reason goes after it
  assert.equal(toggleUsual('顾客打电话说', 'Sold out', REASON_MAX, ', '), '顾客打电话说, Sold out')
  // what is saved has no comma or space at its ends
  assert.equal(sentNote(' 联系不上顾客， '), '联系不上顾客')
})
