// Run with: node --test tests/contacts.test.mjs
// The contacts offered on the address form (docs/ADDRESS_PICK_DESIGN.md 8.2–8.4).
import test from 'node:test'
import assert from 'node:assert/strict'
import { contactsOf, peopleFor, personKey, phonesFor, saysTitle, who } from '../src/contacts.ts'

const at = (d) => `2026-12-0${d}T10:00:00Z`
// the example of section 8.2: five addresses, three people, three numbers
const book = [
  { contact_name: '陈志明', title: 'mr', phone: '+639175550123', last_used_at: at(5) },   // Asten Residences · Tower 2
  { contact_name: '陈志明', title: 'mr', phone: '+639175550123', last_used_at: at(4) },   // 公司 · Ayala Tower One: the same, merged
  { contact_name: '陈志明', title: 'mr', phone: '+639982104567', last_used_at: at(3) },   // 父母家: his second number
  { contact_name: 'Lisa Wong', title: 'ms', phone: '+639178882468', last_used_at: at(2) },
  { contact_name: '林女士', title: 'ms', phone: '+639175550123', last_used_at: at(1) },    // shares 陈志明's number
]

test('five addresses make three people and three numbers', () => {
  const c = contactsOf(book, '+639175550123')
  assert.deepEqual(c.people.map(p => [p.name, p.title, p.phones]), [
    ['陈志明', 'mr', ['+639175550123', '+639982104567']],
    ['Lisa Wong', 'ms', ['+639178882468']],
    ['林女士', 'ms', ['+639175550123']],
  ])
  assert.deepEqual(c.phones.map(p => [p.phone, p.people.length, p.login]), [
    ['+639175550123', 2, true], ['+639982104567', 1, false], ['+639178882468', 1, false],
  ])
})

test('the most recently used first, whatever order the addresses came in', () => {
  const c = contactsOf([...book].reverse(), '')
  assert.deepEqual(c.people.map(p => p.name), ['陈志明', 'Lisa Wong', '林女士'])
})

test('朱 with Mr and 朱先生 with Mr are one person; width, spaces and case do not matter', () => {
  assert.equal(personKey('朱', 'mr'), personKey('朱先生', 'mr'))
  assert.equal(personKey('Lisa  Wong', 'ms'), personKey('ｌｉｓａ wong', 'ms'))
  assert.notEqual(personKey('朱', 'mr'), personKey('朱', 'ms'))
  assert.deepEqual(who('陈先生', ''), { base: '陈', title: 'mr' })
  assert.deepEqual(who('先生', 'mr'), { base: '先生', title: 'mr' })   // a name that is only the title stays
  const c = contactsOf([
    { contact_name: '朱', title: 'mr', phone: '+639170000001' },
    { contact_name: '朱先生', title: 'mr', phone: '+639170000002' },
  ], '')
  assert.equal(c.people.length, 1)
  assert.deepEqual(c.people[0].phones, ['+639170000001', '+639170000002'])
})

test('at most five names and three numbers a name; the login number even when unused', () => {
  const many = Array.from({ length: 8 }, (_, i) => ({ contact_name: 'P' + i, title: 'mr', phone: '+63917000000' + i }))
  const five = Array.from({ length: 5 }, (_, i) => ({ contact_name: '王', title: 'ms', phone: '+63918000000' + i }))
  assert.equal(contactsOf(many, '').people.length, 5)
  assert.equal(contactsOf(five, '').people[0].phones.length, 3)
  const c = contactsOf([], '+639179999999')
  assert.deepEqual(c.people, [])
  assert.deepEqual(c.phones, [{ phone: '+639179999999', people: [], login: true }])
})

test('the name box: everyone while empty, those that match while typing, none once it is one of them', () => {
  const c = contactsOf(book, '')
  assert.equal(peopleFor(c.people, '').length, 3)
  assert.deepEqual(peopleFor(c.people, '陈').map(p => p.name), ['陈志明'])
  assert.deepEqual(peopleFor(c.people, 'lisa').map(p => p.name), ['Lisa Wong'])
  assert.deepEqual(peopleFor(c.people, '陈志明'), [])
  assert.deepEqual(peopleFor(c.people, '赵'), [])
})

test('the phone box: the named person\'s numbers first, filtered by the digits typed', () => {
  const c = contactsOf(book, '+639175550123')
  const r = phonesFor(c, '陈志明', 'mr', '')
  assert.deepEqual(r.mine.map(p => p.phone), ['+639175550123', '+639982104567'])
  assert.deepEqual(r.others.map(p => p.phone), ['+639178882468'])
  const nobody = phonesFor(c, '', 'mr', '')
  assert.equal(nobody.mine.length, 0)
  assert.equal(nobody.others.length, 3)
  assert.deepEqual(phonesFor(c, '', 'mr', '0917 888').others.map(p => p.phone), ['+639178882468'])
  // a box holding one of them already (the login number) offers them all
  assert.equal(phonesFor(c, '', 'mr', '9175550123').others.length, 3)
  // a whole number that is none of them: nothing
  assert.deepEqual(phonesFor(c, '', 'mr', '917 000 1111'), { mine: [], others: [] })
})

test('a name that says Mr or Ms itself', () => {
  assert.equal(saysTitle('陈志明先生'), true)
  assert.equal(saysTitle('林小姐'), true)
  assert.equal(saysTitle('Lisa Wong (Ms)'), true)
  assert.equal(saysTitle('陈志明'), false)
  assert.equal(saysTitle('先生'), false) // only a title, no name before it
})

// review 5b80f72 F12-1: Mr / Ms only as a word of their own
test('a name that only ends in the letters of a title', () => {
  assert.deepEqual(who('John Williams', ''), { base: 'john williams', title: '' })
  assert.deepEqual(who('Adams', 'mr'), { base: 'adams', title: 'mr' })
  assert.equal(saysTitle('John Williams'), false)
  assert.equal(saysTitle('Amr'), false)
  assert.notEqual(personKey('Amr', 'mr'), personKey('A', 'mr'))
  // the words of their own still count
  assert.deepEqual(who('Lisa Ms', ''), { base: 'lisa', title: 'ms' })
  assert.deepEqual(who('Lisa Wong (Ms)', ''), { base: 'lisa wong', title: 'ms' })
  assert.deepEqual(who('Tom Mr.', ''), { base: 'tom', title: 'mr' })
  assert.deepEqual(who('Anna Miss', ''), { base: 'anna', title: 'ms' })
  assert.equal(saysTitle('陈小姐'), true)
})
