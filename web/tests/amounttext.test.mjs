// Run with: node --test tests/amounttext.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { amountMinor, amountText, boxKeeps, boxText } from '../src/amountText.ts'

test('a box of money says an amount or none', () => {
  assert.equal(amountMinor('500'), 50000)
  assert.equal(amountMinor(' 10.05 '), 1005)
  assert.equal(amountMinor('0'), 0)
  assert.equal(amountMinor('.5'), 50)
  assert.equal(amountMinor('10.'), 1000)
  assert.equal(amountMinor(12.5), 1250)
  // review 5b80f72 F01-10: these went out as null, or as nothing at all
  assert.equal(amountMinor('5oo'), null)
  assert.equal(amountMinor(''), null)
  assert.equal(amountMinor('.'), null)
  assert.equal(amountMinor('-5'), null)
  assert.equal(amountMinor('1e3'), null)
  assert.equal(amountMinor('1,000'), null)
})

test('a box of money starts out with its amount', () => {
  assert.equal(amountText(1005), '10.05')
  assert.equal(amountText(1000), '10')
  assert.equal(amountText(0), '')
})

test('what is being typed is left alone while it says the same amount', () => {
  // review 5b80f72 F09b-17: 1, 0, ., 0, 5 is 10.05 — "10.0" is not written over with "10"
  let box = ''
  for (const key of ['1', '0', '.', '0', '5']) {
    const typed = box + key
    box = boxText(typed, amountMinor(typed) ?? 0)
    assert.equal(box, typed)
  }
  assert.equal(box, '10.05')
  // a 0 typed over an amount stays: 0.05 is on its way
  assert.equal(boxText('0', 0), '0')
  assert.equal(boxText('0.', 0), '0.')
  assert.equal(boxText('', 0), '')
  // 10.05 put right to 10.07: the 5 rubbed out leaves "10.0", and the 7 goes after it
  assert.equal(boxText('10.0', amountMinor('10.0')), '10.0')
  assert.equal(boxText('10.07', amountMinor('10.07')), '10.07')
  // set from elsewhere (the form opened for another line): written out
  assert.equal(boxText('10.0', 2500), '25')
  assert.equal(boxText('7', 0), '')
  assert.equal(boxText('', 1005), '10.05')
})

test('a box that may be left open tells empty from 0', () => {
  assert.equal(boxText('', null, true), '')
  assert.equal(boxText('0', 0, true), '0')
  assert.equal(boxText('', 0, true), '0')
  assert.equal(boxText('0', null, true), '')
  assert.equal(boxText('500.0', 50000, true), '500.0')
  assert.equal(boxText('', 50000, true), '500')
})

test('a box of money keeps an amount or nothing', () => {
  // review 21f1e0c F01-15: the number box took these, showed them, and said "no limit" (or 0)
  for (const typed of ['1e3', '1e4', '-5', '-1', '+5', '1,000', '0x10', '5oo']) assert.equal(boxKeeps(typed), false, typed)
  for (const typed of ['', ' ', '0', '10', '10.', '10.0', '10.05', '.5', '1000']) assert.equal(boxKeeps(typed), true, typed)
  // what is kept says the amount it shows
  assert.equal(amountMinor('1000'), 100000)
})
