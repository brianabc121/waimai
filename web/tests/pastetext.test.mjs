// Run with: node --test tests/pastetext.test.mjs
// Reading a pasted message on the address form (docs/ADDRESS_PICK_DESIGN.md section 9).
import test from 'node:test'
import assert from 'node:assert/strict'
import { asName, parsePaste } from '../src/pasteParse.ts'

test('the example: name and number, the address with its unit, a note', () => {
  const r = parsePaste('陈志明 0917 555 0123\nAsten Residences Tower 2, 12楼1203室\n到楼下打电话', '63')
  assert.deepEqual(r, { name: '陈志明', title: '', phone: '+639175550123', unit: '12楼1203室', address: 'Asten Residences Tower 2', note: '到楼下打电话' })
})

test('labels, a title, a number with its code', () => {
  const r = parsePaste('收货人：林小姐\n电话：+63 998 210 4567\n地址：Yakal Garden Suites, 45 Yakal St\n备注：放门口', '63')
  assert.equal(r.name, '林'); assert.equal(r.title, 'ms')
  assert.equal(r.phone, '+639982104567')
  assert.equal(r.address, 'Yakal Garden Suites, 45 Yakal St')
  assert.equal(r.note, '放门口')
  assert.equal(r.unit, '')
})

test('English, one line, and the number written without its 0', () => {
  const r = parsePaste('Ms Lisa Wong 9178882468 Unit 1203, Salcedo Tower', '63')
  assert.equal(r.name, 'Lisa Wong'); assert.equal(r.title, 'ms')
  assert.equal(r.phone, '+639178882468')
  assert.equal(r.unit, 'Unit 1203')
  assert.equal(r.address, 'Salcedo Tower')
})

test('Chinese blocks and units; 12F; #12-03', () => {
  assert.equal(parsePaste('5栋2单元801室 阳光花园', '86').unit, '5栋2单元801室')
  assert.equal(parsePaste('Greenbelt Tower 12F', '63').unit, '12F')
  assert.equal(parsePaste('Blk 5 #12-03 Orchard', '65').unit, '#12-03')
  assert.equal(parsePaste('Asten Residences Tower 2', '63').unit, '', 'a tower\'s name stays in the address')
})

test('a number of the store\'s country; a short number is not a phone', () => {
  assert.equal(parsePaste('王先生 138 0013 8000', '86').phone, '+8613800138000')
  assert.equal(parsePaste('王先生 138 0013 8000', '86').name, '王')
  assert.equal(parsePaste('Unit 1203', '63').phone, '')
})

test('a name on a line of its own before the address', () => {
  const r = parsePaste('陈先生\nAyala Tower One\n9175550123', '63')
  assert.equal(r.name, '陈'); assert.equal(r.title, 'mr')
  assert.equal(r.address, 'Ayala Tower One')
  assert.equal(r.phone, '+639175550123')
})

test('nothing to read', () => {
  assert.deepEqual(parsePaste('  \n ', '63'), { name: '', title: '', phone: '', unit: '', address: '', note: '' })
})

test('a building\'s name before the number is not taken for a name', () => {
  const r = parsePaste('Ayala Tower One 9175550123', '63')
  assert.equal(r.name, '')
  assert.equal(r.address, 'Ayala Tower One')
})

test('a number stays on its line: the digits of the next line are not part of it', () => {
  const r = parsePaste('陈小姐 0917 555 9901\n12 Jupiter St', '63')
  assert.equal(r.phone, '+639175559901')
  assert.equal(r.address, '12 Jupiter St')
})

test('a line that can only be a name (beside a pasted map link at the order desk)', () => {
  assert.deepEqual(asName('王小姐'), { name: '王', title: 'ms' })
  assert.deepEqual(asName('Ms Lisa Wong'), { name: 'Lisa Wong', title: 'ms' })
  assert.equal(asName('Blk 9 Lot 3 Sampaguita'), null)
  assert.equal(asName('Rose Garden'), null)
})

test('a bare unit in the address (docs/ADDRESS_UNIT_DESIGN.md)', () => {
  const r = parsePaste('陈先生 0917 555 0123\n4001 Trump Tower Makati\n到了打电话', '63')
  assert.equal(r.unit, '4001'); assert.equal(r.address, 'Trump Tower Makati'); assert.equal(r.note, '到了打电话')
  assert.equal(parsePaste('6750 Ayala Ave, Makati', '63').unit, '', 'a street\'s house number stays')
})

test('Chinese floors and rooms taken whole (docs/ADDRESS_UNIT_DESIGN.md section 14)', () => {
  const r = parsePaste('张三 13800138000\n福原街65号地下室3楼', '86')
  assert.equal(r.unit, '地下室3楼'); assert.equal(r.address, '福原街65号')
  assert.equal(parsePaste('李四 13800138000\n人民路12号3楼301', '86').unit, '3楼301')
  assert.equal(parsePaste('李四 13800138000\n国贸大厦5F-2', '86').unit, '5F-2')
  assert.equal(parsePaste('李四 13800138000\n中山路88号A座1201', '86').address, '中山路88号')
})
