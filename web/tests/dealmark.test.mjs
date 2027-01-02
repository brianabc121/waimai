// Run with: node --test tests/dealmark.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { dealMark } from '../src/dealMark.ts'

test('every kind the server writes as a last line is a marker, not words', () => {
  // deal_messages' kinds but "text" (internal/db: deal_messages_kind_check), and the tag of one taken back
  for (const k of ['event', 'hired', 'interview', 'phone', 'phone_ask', 'rejected', 'tip']) assert.equal(dealMark(`[${k}]`), 'quiet', k)
  assert.equal(dealMark('[photo]'), 'photo')
  assert.equal(dealMark('[video]'), 'video') // docs/CHAT_VIDEO_DESIGN.md 第 2 批
  assert.equal(dealMark('[meet]'), 'meet')
  assert.equal(dealMark('[viewing]'), 'viewing') // docs/HOMES_DESIGN.md FY35
  assert.equal(dealMark('[payask]'), 'payask') // docs/PAY_FOR_ME_DESIGN.md DF2
  assert.equal(dealMark('[recalled]'), 'recalled')
})

test('what someone wrote in brackets stays words', () => {
  assert.equal(dealMark('[OK]'), '')
  assert.equal(dealMark('[event] tomorrow'), '')
  assert.equal(dealMark('好的'), '')
  assert.equal(dealMark(''), '')
})
