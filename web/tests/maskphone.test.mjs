// Run with: node --test tests/maskphone.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { maskPhone } from '../src/maskPhone.ts'

test('the head office sees the last four digits only', () => {
  assert.equal(maskPhone('+63 917 555 0123'), '••• 0123')
  // review 5b80f72 F06-14: short numbers were shown whole
  assert.equal(maskPhone('91234567'), '••• 4567')
  assert.equal(maskPhone('1234567'), '••• 4567')
  assert.equal(maskPhone('1234'), '•••')
  assert.equal(maskPhone(''), '•••')
})
