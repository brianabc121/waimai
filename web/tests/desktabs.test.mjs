// The filters over the store's list of conversations: which fit in the one row, which go under its button.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { fitTabs } from '../src/views/chat/deskTabs.ts'

// as the customer messages in Chinese: 全部 未读 已读未回 待处理 助手接待 有订单, 2 between, a button of 30
const W = [43, 43, 70, 57, 70, 57]
const fit = (room, chosen, w = W) => fitTabs(w, 2, room, 30, chosen)

test('all show when they fit, with no button', () => {
  // 43+43+70+57+70+57 = 340, five spaces of 2: 350
  assert.deepEqual(fit(350, 0), [0, 1, 2, 3, 4, 5])
  assert.deepEqual(fit(400, 5), [0, 1, 2, 3, 4, 5])
})

test('one pixel short: the button takes its room, the end of the row goes under it', () => {
  // the first five 43+43+70+57+70 = 283, four spaces 8, the button 30: 321
  assert.deepEqual(fit(349, 0), [0, 1, 2, 3, 4])
  assert.deepEqual(fit(321, 0), [0, 1, 2, 3, 4])
  assert.deepEqual(fit(320, 0), [0, 1, 2, 3])
})

test('the chosen one always shows, in its own place', () => {
  // 有订单 57, then 43+43+70+57 = 213, four spaces 8, the button 30: 308; 助手接待 needs 72 more
  assert.deepEqual(fit(323, 5), [0, 1, 2, 3, 5])
  assert.deepEqual(fit(308, 5), [0, 1, 2, 3, 5])
  assert.deepEqual(fit(307, 5), [0, 1, 2, 5])
  assert.deepEqual(fit(321, 4), [0, 1, 2, 3, 4])
})

test('a short one after the first that does not fit stays under the button too', () => {
  // 175 less the button 30 and 100 leaves 45: 2+90 does not fit, 2+20 would
  assert.deepEqual(fit(175, 0, [100, 90, 20]), [0])
})

test('no room at all: the chosen one alone; nothing chosen, nothing breaks', () => {
  assert.deepEqual(fit(40, 2), [2])
  assert.deepEqual(fit(40, -1), [])
  assert.deepEqual(fitTabs([], 2, 100, 30, 0), [])
})
