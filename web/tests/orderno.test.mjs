// Run with: node --test tests/orderno.test.mjs
// The same examples as internal/orderno/orderno_test.go
// (docs/ORDER_NO_DESIGN.md §4.3, worked out by hand with the Damm table).
import test from 'node:test'
import assert from 'node:assert/strict'
import { orderNoCheck, orderNoValid, orderNoText, orderNoDigits, readOrderNo, splitOrderNos } from '../src/orderNo.ts'

test('check digit examples', () => {
  const cases = [
    ['20261215123541482912', true], // the example of the design
    ['20261215123541720657', true],
    ['20261216011205304175', true], // 01:12 the next morning
    ['20261215123541482913', false], // the last digit wrong
    ['20261215123541428912', false], // 82 written 28
    ['20261215123514482912', false], // 41 written 14
    ['20261215123541482921', false], // the last two swapped
    ['2026121512354148291', false], // a digit short
    ['2026121512354148291a', false], // a letter
  ]
  for (const [no, ok] of cases) assert.equal(orderNoValid(no), ok, no)
  assert.equal(orderNoCheck('2026121512354148291'), 2)
})

test('every single wrong digit and every swap of neighbours is caught', () => {
  const good = '20261215123541482912'
  for (let i = 0; i < good.length; i++) {
    for (let d = 0; d <= 9; d++) {
      if (String(d) === good[i]) continue
      const b = good.slice(0, i) + d + good.slice(i + 1)
      assert.equal(orderNoValid(b), false, b)
    }
    if (i + 1 < good.length && good[i] !== good[i + 1]) {
      const b = good.slice(0, i) + good[i + 1] + good[i] + good.slice(i + 2)
      assert.equal(orderNoValid(b), false, b)
    }
  }
})

test('shown in three groups', () => {
  assert.equal(orderNoText('20261215123541482912'), '20261215 123541 482912')
  assert.equal(orderNoText('Hippo-5'), 'Hippo-5')
  assert.equal(orderNoText(undefined), '')
})

test('what people type or paste', () => {
  const cases = [
    ['20261215 123541 482912', 'whole', '20261215123541482912'],
    [' 2026-1215-1235-4148-2912 ', 'whole', '20261215123541482912'],
    ['２０２６１２１５１２３５４１４８２９１２', 'whole', '20261215123541482912'],
    ['٢٠٢٦١٢١٥١٢٣٥٤١٤٨٢٩١٢', 'whole', '20261215123541482912'],
    ['๒๐๒๖๑๒๑๕๑๒๓๕๔๑๔๘๒๙๑๒', 'whole', '20261215123541482912'],
    ['២០២៦១២១៥១២៣៥៤១៤៨២៩១២', 'whole', '20261215123541482912'],
    ['၂၀၂၆၁၂၁၅၁၂၃၅၄၁၄၈၂၉၁၂', 'whole', '20261215123541482912'],
    ['20261215123541482913', 'wrong', '20261215123541482913'],
    ['482912', 'tail', '482912'],
    ['482 912', 'tail', '482912'],
    ['#23', 'none', ''],
    ['Hippo-5', 'none', ''],
    ['0917 123 4567', 'none', '09171234567'],
    ['', 'none', ''],
  ]
  for (const [input, kind, digits] of cases) assert.deepEqual(readOrderNo(input), { kind, digits }, input)
  assert.equal(orderNoDigits('2026 1215'), '20261215')
})

test('order numbers in a message become links where they are right', () => {
  const s = (t) => splitOrderNos(t).map(p => p.no ? `[${p.text}→${p.no}]` : p.text).join('')
  assert.equal(s('我的单 20261215123541482912 还没到'), '我的单 [20261215123541482912→20261215123541482912] 还没到')
  assert.equal(s('单号 20261215 123541 482912。'), '单号 [20261215 123541 482912→20261215123541482912]。')
  assert.equal(s('20261215-123541-482912'), '[20261215-123541-482912→20261215123541482912]')
  assert.equal(s('a 20261215123541482912 and 20261215123541720657'),
    'a [20261215123541482912→20261215123541482912] and [20261215123541720657→20261215123541720657]')
  assert.equal(s('错一位 20261215123541482913'), '错一位 20261215123541482913') // the check digit is wrong
  assert.equal(s('1 20261215123541482912 1'), '1 [20261215123541482912→20261215123541482912] 1')
  assert.equal(s('120261215123541482912'), '120261215123541482912') // a longer run of digits
  assert.equal(s('202612151235414829120'), '202612151235414829120')
  assert.equal(s('Hippo-5 #23'), 'Hippo-5 #23')
  assert.equal(s(''), '')
  assert.deepEqual(splitOrderNos('20261215123541482912'), [{ text: '20261215123541482912', no: '20261215123541482912' }])
})
