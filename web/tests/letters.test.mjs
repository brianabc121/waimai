// The letters of 联系人 (src/im/letters.ts, docs/CONTACTS_DESIGN.md LX6).
import assert from 'node:assert/strict'
import { test } from 'node:test'
const { byLetter, letterOf } = await import('../src/im/letters.ts')

test('a Chinese name stands under its pinyin letter', () => {
  const want = { 阿杰: 'A', 白: 'B', 陈太太: 'C', 大熊: 'D', 恩: 'E', 方: 'F', 高: 'G', 何: 'H', 贾: 'J', 孔: 'K', 林小雨: 'L', 马: 'M', 倪: 'N', 欧阳: 'O',
    彭: 'P', 钱: 'Q', 任: 'R', 苏: 'S', 唐: 'T', 吴先生: 'W', 小周: 'X', 杨: 'Y', 张: 'Z', 陳: 'C', 劉: 'L' }
  for (const [name, letter] of Object.entries(want)) assert.equal(letterOf(name), letter, name)
})

test('other names by their own first letter, the rest under #', () => {
  for (const [name, letter] of Object.entries({ ben: 'B', 'Ángel': 'A', ' Ken': 'K', 'ｍａｙ': 'M', Борис: 'Б', สมชาย: 'ส', 김: '김', '9527': '#', '🐻 熊': '#', '“小”': '#', '': '#' })) assert.equal(letterOf(name), letter, name)
})

test('A to Z, then other letters, # last; in order under each', () => {
  const got = byLetter(['Zoe', '张三', '9527', 'Борис', 'amy', '阿杰', '张伟', 'Ann'], x => x, 'zh-CN')
  assert.deepEqual(got.map(g => g.letter), ['A', 'Z', 'Б', '#'])
  assert.deepEqual(got[0].list.length, 3)
  assert.deepEqual(got[1].list.filter(x => x !== 'Zoe'), ['张三', '张伟'])
})
