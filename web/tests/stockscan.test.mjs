// Run with: node --test tests/stockscan.test.mjs
// 扫一扫 (docs/INVENTORY_FORM_DESIGN.md §12, Q14): what a code scanned on the
// workbench's 我的 → 库存 names.
import test from 'node:test'
import assert from 'node:assert/strict'
import { orderLink, scanned } from '../src/stockScan.ts'

test('the code on a purchase order: its link or its number', () => {
  assert.deepEqual(scanned(orderLink('https://order.example.com', 31)), { order: 31 })
  assert.deepEqual(scanned(' https://x.test/work?tab=me&stock=order:7 '), { order: 7 })
  assert.deepEqual(scanned('DH-0031'), { orderNo: 'DH-0031' })
  assert.deepEqual(scanned('dh31'), { orderNo: 'DH-0031' })
  assert.deepEqual(scanned('DH - 12345'), { orderNo: 'DH-12345' })
})

test('a stock item barcode, or nothing', () => {
  assert.deepEqual(scanned('4800016644290'), { code: '4800016644290' })
  assert.deepEqual(scanned('MILK-1L'), { code: 'MILK-1L' })
  assert.equal(scanned(''), null)
  assert.equal(scanned('https://example.com/menu'), null)
  assert.equal(scanned('鲜奶 一盒'), null)
  assert.equal(scanned('ab'), null)
})
