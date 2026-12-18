// What was chosen with an item, written the same on every page (itemRows.ts;
// brian 2026-12-19, as 外卖下单's table shows it).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { pickedRows, ranked, rowsText, savedRows, tagRows, withQty } from '../src/itemRows.ts'

const words = {
  option: o => o.name, group: o => o.group, tag: x => x.name, tagGroup: x => x.group,
  sep: '、', note: '备注', money: v => '₱' + v / 100,
}
const opt = (group, name, price_delta = 0, more = {}) => ({ group, group_en: '', name, name_en: '', price_delta, ...more })

test('a kept line: specs and tags first, the extras with their price, the note last', () => {
  const it = {
    options: [opt('杯型', '大杯', 2000), opt('加料', '珍珠', 1500, { topping: true, option_id: 7 }), opt('加料', '椰果 ×2', 2000, { topping: true, qty: 2 })],
    note_tags: [{ id: 1, group: '甜度', name: '少糖' }, { id: 2, group: '冰量', name: '少冰' }, { id: 3, group: '备注', name: '分开装', note: true }],
    note: ' 不要吸管 ',
  }
  const rows = savedRows(it, words, o => o.option_id === 7 ? 'J1' : undefined)
  assert.deepEqual(rows.map(r => r.title), ['杯型', '甜度', '冰量', '加料', '备注'])
  assert.equal(rows[0].value, '大杯') // a spec's price is in the item's, not written
  assert.deepEqual(rows[3].value, [
    { id: 0, code: 'J1', label: '珍珠 ×1', qty: 1, amount: '₱15' },
    { id: 1, code: undefined, label: '椰果 ×2', qty: 2, amount: '₱20' }, // the server's name already says ×2
  ])
  assert.equal(rows[4].value, '分开装、不要吸管')
  assert.equal(rows[4].note, true)
  assert.equal(rowsText(rows), '杯型 大杯；甜度 少糖；冰量 少冰；加料 珍珠 ×1 ₱15、椰果 ×2 ₱20；备注 分开装、不要吸管')
})

test('no prices on the kitchen: the extras keep their lines, no amount', () => {
  const rows = savedRows({ options: [opt('加料', '加蒜', 500, { topping: true })] }, { ...words, money: undefined })
  assert.deepEqual(rows[0].value, [{ id: 0, code: undefined, label: '加蒜 ×1', qty: 1, amount: undefined }])
})

test('a free extra shows no ₱0; two choices of one group are joined', () => {
  const rows = savedRows({ options: [opt('任选两款', '地瓜条'), opt('任选两款', '鸡排', 2000), opt('加料', '加葱', 0, { topping: true })] }, words)
  assert.equal(rows[0].value, '地瓜条、鸡排')
  assert.equal(rows[1].value[0].amount, undefined)
})

test('a typed note with no note tags is titled 备注', () => {
  assert.deepEqual(tagRows([], '  少辣 ', words), [{ key: 'note', title: '备注', value: '少辣', note: true }])
  assert.deepEqual(savedRows({ options: [] }, words), [])
})

test('a line not ordered yet: picks counted, the same rule for extras as the server', () => {
  const item = {
    id: 1, name: '珍珠奶茶', price: 11900,
    groups: [
      { id: 10, name: '加料', name_en: '', min_select: 0, max_select: 3, template_id: 5, options: [{ id: 101, name: '珍珠', name_en: '', price_delta: 1500, code: 'J1' }] },
      { id: 11, name: '杯型', name_en: '', min_select: 1, max_select: 1, template_id: 6, options: [{ id: 111, name: '大杯', name_en: '', price_delta: 2000 }] },
      { id: 12, name: '辣度', name_en: '', min_select: 0, max_select: 1, options: [{ id: 121, name: '微辣', name_en: '', price_delta: 0 }] },
    ],
    notes: [
      { id: 20, name: '甜度', name_en: '', multi: false, pos: 1, tags: [{ id: 201, name: '少糖', name_en: '' }] },
      { id: 21, name: '备注', name_en: '', multi: true, pos: 9, free: true, tags: [{ id: 211, name: '分开装', name_en: '' }] },
    ],
  }
  const rows = pickedRows(item, { 101: 2, 111: 1, 121: 1 }, [201, 211], '不要吸管', words, { option: o => o.name, code: true })
  assert.deepEqual(rows.map(r => r.title), ['杯型', '辣度', '甜度', '加料', '备注'])
  assert.deepEqual(rows[3].value, [{ id: 101, code: 'J1', label: '珍珠 ×2', qty: 2, amount: '₱30' }])
  assert.equal(rows[4].value, '分开装、不要吸管')
})

test('withQty does not say ×2 twice; ranked keeps each kind in order', () => {
  assert.equal(withQty('珍珠 ×2', 2), '珍珠 ×2')
  assert.equal(withQty('珍珠', 1), '珍珠 ×1')
  const r = ranked([{ key: 'n', title: 'n', value: 'x', note: true }, { key: 'e', title: 'e', value: [] }, { key: 'a', title: 'a', value: 'a' }, { key: 'b', title: 'b', value: 'b' }])
  assert.deepEqual(r.map(x => x.key), ['a', 'b', 'e', 'n'])
})
