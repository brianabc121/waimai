// The order picture of the order desk (外卖下单 → 复制订单图片): the amounts
// are the quote's, shown as the ticket shows them, none worked out; the words
// under an item; the time on it and the name it is downloaded under.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { extraText, pictureFile, stamp, totalLines } from '../src/views/manual/orderImage.ts'
import { lines } from '../src/canvasText.ts'

const money = v => '₱' + (v / 100).toFixed(2)
const say = k => `[${k}]`
const base = { subtotal: 32000, packaging_fee: 0, delivery_fee: 0, service_charge: 0, tax_amount: 0, tax_inclusive: true, tax_rate_bp: 0,
  discount: 0, total: 32000, promotion_id: 0, promotion_name: '', promotion_name_en: '', merchant_discount: 0, platform_subsidy: 0 }

test('a plain delivery: the subtotal and a free delivery', () => {
  assert.deepEqual(totalLines(base, true, money, say, ''), [
    { label: '[subtotal]', value: '₱320.00' },
    { label: '[delivery_fee]', value: '[vo.free]' },
  ])
})

test('pickup has no delivery line', () => {
  assert.deepEqual(totalLines(base, false, money, say, '').map(l => l.label), ['[subtotal]'])
})

test('every figure the quote has, in the ticket\'s order, the offers taken off', () => {
  const tt = { ...base, packaging_fee: 1500, delivery_fee: 4900, service_charge: 1000, tax_amount: 2400, tax_inclusive: false, tax_rate_bp: 1200,
    discount: 3000, staff_discount: 500, round_off: 120, adj_mode: 'round', total: 32000 + 1500 + 4900 + 1000 + 2400 - 3000 - 500 - 120 }
  assert.deepEqual(totalLines(tt, true, money, say, '满300减30'), [
    { label: '[subtotal]', value: '₱320.00' },
    { label: '[packaging_fee]', value: '₱15.00' },
    { label: '[delivery_fee]', value: '₱49.00' },
    { label: '[service_charge]', value: '₱10.00' },
    { label: '[tax] 12%', value: '₱24.00' },
    { label: '满300减30', value: '−₱30.00', off: true },
    { label: '[ck.staff_disc]', value: '−₱5.00', off: true },
    { label: '[ck.round_off]', value: '−₱1.20', off: true },
  ])
})

test('a tax inside the prices is not a line; a typed total is the staff discount', () => {
  const tt = { ...base, tax_amount: 3429, tax_rate_bp: 1200, discount: 1000, round_off: 300, adj_mode: 'set_total' }
  assert.deepEqual(totalLines(tt, false, money, say, '').map(l => l.label), ['[subtotal]', '[discount]', '[ck.staff_disc]'])
})

test('under the name: choices (two of one as ×2), tags, then the note', () => {
  assert.equal(extraText([{ name: '大份' }, { name: '加蛋', n: 2 }, { name: '加菜', n: 1 }], ['少辣'], ' 不要葱 '), '大份，加蛋 ×2，加菜，少辣，不要葱')
  assert.equal(extraText([], [], ''), '')
})

test('the time in the store\'s zone', () => {
  const at = new Date('2026-12-18T17:53:41Z')
  assert.equal(stamp(at, 'Asia/Manila'), '2026-12-19 01:53')
  assert.equal(pictureFile(at, 'Asia/Manila'), 'order-20261219-015341.png')
  assert.equal(pictureFile(at, 'UTC'), 'order-20261218-175341.png')
})

test('a long name wraps a character at a time, the last line cut', () => {
  const w = s => [...s].length // one unit a character
  assert.deepEqual(lines(w, '台式卤肉饭配溏心蛋和酸菜', 5, 2), ['台式卤肉饭', '配溏心蛋…'])
  assert.deepEqual(lines(w, '卤肉饭，加蛋', 3, 3), ['卤肉饭，', '加蛋'])
})
