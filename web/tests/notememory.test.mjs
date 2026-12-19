// Which phrases one person wrote before a note shows (noteMemory.ts,
// docs/NOTE_MEMORY_DESIGN.md §5, §7, §9).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { MEM_LIMIT, forgetLocal, memSections, memShown, storeFill } from '../src/noteMemory.ts'

const row = (text, item_id, uses = 1, score = uses, last_at = '2026-12-18T10:00:00Z') => ({ text, item_id, uses, score, last_at })
// 小陈: 炸脆一点 and 鸡皮另外装 on the chicken (1), 少放辣 on the chicken and the
// noodles (2), 打包带走 on the noodles; the server sends the most written first
const mem = {
  item: [row('少放辣', 2, 9), row('炸脆一点', 1, 6), row('少放辣', 1, 4), row('打包带走', 2, 3), row('鸡皮另外装', 1, 2, 2, '2026-12-12T10:00:00Z')],
  round: [row('8点前上完', 0, 3), row('小孩的先上', 0, 1)],
  order: [row('到了打电话', 0, 5), row('放保安亭', 0, 2)],
  inner: [],
}

test("an item note shows this item's phrases first, then the other items', each once", () => {
  assert.deepEqual(memShown(mem, 'item', { itemId: 1 }), ['炸脆一点', '少放辣', '鸡皮另外装', '打包带走'])
  assert.deepEqual(memShown(mem, 'item', { itemId: 2 }), ['少放辣', '打包带走', '炸脆一点', '鸡皮另外装'])
  // an item nobody wrote on: everything, the most written first
  assert.deepEqual(memShown(mem, 'item', { itemId: 9 }), ['少放辣', '炸脆一点', '打包带走', '鸡皮另外装'])
})

test("the store's own tags are not shown; nor more than the note's limit", () => {
  assert.deepEqual(memShown(mem, 'item', { itemId: 1, skip: ['少放辣', ' 打包带走 '] }), ['炸脆一点', '鸡皮另外装'])
  assert.deepEqual(memShown(mem, 'item', { itemId: 1, limit: 2 }), ['炸脆一点', '少放辣'])
  const many = { item: [], order: Array.from({ length: 12 }, (_, i) => row(`第${i + 1}句`, 0, 12 - i)) }
  assert.equal(memShown(many, 'order').length, MEM_LIMIT.order)
  assert.equal(MEM_LIMIT.item, 6)
  assert.equal(MEM_LIMIT.round, 4)
  assert.deepEqual(memShown(mem, 'round'), ['8点前上完', '小孩的先上'])
  assert.deepEqual(memShown(mem, 'table'), [])
  assert.deepEqual(memShown(null, 'item', { itemId: 1 }), [])
})

test("the store's 常写的 fill the row up to six after one's own, none twice", () => {
  const mine = memShown(mem, 'item', { itemId: 1 })
  assert.deepEqual(storeFill(mine, ['炸老一点', '炸脆一点', '少放盐', '不要葱', '汤分开'], 6, ['不要葱']), ['炸老一点', '少放盐'])
  // six of one's own: none of the store's
  assert.deepEqual(storeFill(['a', 'b', 'c', 'd', 'e', 'f'], ['炸老一点'], 6), [])
  // a new member of staff: the store's alone
  assert.deepEqual(storeFill([], ['炸老一点', '少放盐'], 6), ['炸老一点', '少放盐'])
})

test('管理 groups the phrases by note; an item note splits into this item and the others', () => {
  const s = memSections(mem, ['item', 'round', 'table', 'order', 'inner'], 1)
  assert.deepEqual(s.map(x => x.key), ['item_this', 'item_other', 'round', 'order'])
  assert.deepEqual(s[0].lines.map(l => `${l.text}×${l.uses}`), ['炸脆一点×6', '少放辣×4', '鸡皮另外装×2'])
  // 少放辣 is this item's already, so the others' list leaves it out
  assert.deepEqual(s[1].lines.map(l => `${l.text}×${l.uses}`), ['打包带走×3'])
  // no item open: one list, a phrase on two items one line with its uses added
  const all = memSections(mem, ['item'])
  assert.deepEqual(all[0].lines.map(l => `${l.text}×${l.uses}`), ['少放辣×13', '炸脆一点×6', '打包带走×3', '鸡皮另外装×2'])
  assert.equal(all[0].lines[0].last_at, '2026-12-18T10:00:00Z')
})

test('a phrase taken out goes from every item at once', () => {
  const m = forgetLocal(mem, 'item', '少放辣')
  assert.deepEqual(m.item.map(r => r.text), ['炸脆一点', '打包带走', '鸡皮另外装'])
  assert.equal(mem.item.length, 5) // the old list is left as it was
  assert.equal(forgetLocal(mem, 'inner', 'x').inner.length, 0)
})
