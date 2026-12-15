// Run with: node --test tests/limitinput.test.mjs
// The quick 限量 of the goods list (review 5b80f72 F04-5, F07a-2): what is
// not a whole number is not taken, and never clears the limit.
import test from 'node:test'
import assert from 'node:assert/strict'
import { LIMIT_MAX, limitInput } from '../src/limitInput.ts'

test('blank clears the limit, a whole number sets it', () => {
  assert.deepEqual(limitInput(''), { ok: true, limit: null })
  assert.deepEqual(limitInput('   '), { ok: true, limit: null })
  assert.deepEqual(limitInput('10'), { ok: true, limit: 10 })
  assert.deepEqual(limitInput(' 0 '), { ok: true, limit: 0 })
  assert.deepEqual(limitInput('007'), { ok: true, limit: 7 })
  // full-width digits of a Chinese keyboard
  assert.deepEqual(limitInput('１０'), { ok: true, limit: 10 })
  assert.deepEqual(limitInput(String(LIMIT_MAX)), { ok: true, limit: LIMIT_MAX })
})

test('what is not a whole number is not taken: the limit stays', () => {
  // each of these used to be sent as limit: null, "not limited any more"
  for (const v of ['10个', 'abc', '1,000', '1.5', '-3', '1e3', '10 份', '0x10', '１０个', String(LIMIT_MAX + 1), '9999999999'])
    assert.deepEqual(limitInput(v), { ok: false }, v)
})
