// Run with: node --test tests/seekercard.test.mjs
// The job card's sums (docs/SEEKER_CARD_DESIGN.md §4.2, §5, Q8, Q10).
import test from 'node:test'
import assert from 'node:assert/strict'
import { cardDone, contactIn, dayRuns, hasPhrase, langOrder, nextMonday, phrasesFor, presetOf, startsNow, togglePhrase, ymd } from '../src/seekerCard.ts'

const empty = () => ({ name: '', wants: [], kinds: [], days: [], parts: [], start_on: '', area: '', langs: [], experience: [], intro: '' })

test('seven parts count; jobs done do not; the stores\' first looks come first', () => {
  assert.deepEqual(cardDone(empty()), { n: 0, total: 7, missing: ['wants', 'time', 'langs', 'kinds', 'area', 'intro', 'name'] })
  // 小林 in the drawing: a name, two jobs, part time: 3 of 7, the time and the languages next
  const lin = { ...empty(), name: '小林', wants: ['waiter', 'drinks'], kinds: ['part'] }
  assert.deepEqual(cardDone(lin), { n: 3, total: 7, missing: ['time', 'langs', 'area', 'intro'] })
  // days without a shift are not a time yet
  assert.equal(cardDone({ ...lin, days: [6, 7] }).n, 3)
  assert.equal(cardDone({ ...lin, days: [6, 7], parts: ['evening'] }).n, 4)
  const full = { ...lin, days: [6, 7], parts: ['evening'], area: 'Binondo', langs: [{ code: 'zh' }], intro: '能吃苦' }
  assert.deepEqual(cardDone(full), { n: 7, total: 7, missing: [] })
  assert.equal(cardDone({ ...full, experience: [] }).n, 7, 'no jobs done is still a full card')
  assert.equal(cardDone({ ...full, name: '  ' }).missing[0], 'name', 'blank is empty')
})

test('can start now: "now" or the day has come', () => {
  const today = new Date(2026, 11, 1) // Tuesday 1 December 2026
  assert.equal(ymd(today), '2026-12-01')
  assert.equal(startsNow('', today), false)
  assert.equal(startsNow('2026-12-01', today), true)
  assert.equal(startsNow('2026-11-20', today), true)
  assert.equal(startsNow('2026-12-02', today), false)
  assert.equal(nextMonday(today), '2026-12-07')
  assert.equal(nextMonday(new Date(2026, 11, 7)), '2026-12-14', 'a Monday\'s next Monday is a week on')
  assert.equal(nextMonday(new Date(2026, 11, 6)), '2026-12-07', 'Sunday to the next day')
  assert.equal(nextMonday(new Date(2026, 11, 28)), '2027-01-04', 'over the year')
})

test('the days: shortcuts and runs', () => {
  assert.equal(presetOf([7, 6]), 'end')
  assert.equal(presetOf([1, 2, 3, 4, 5]), 'work')
  assert.equal(presetOf([1, 2, 3, 4, 5, 6, 7]), 'all')
  assert.equal(presetOf([1, 2, 3, 4, 5, 6]), '')
  assert.equal(presetOf([]), '')
  assert.deepEqual(dayRuns([1, 2, 3, 4, 5, 6]), [[1, 6]], '周一至周六')
  assert.deepEqual(dayRuns([5, 1, 3]), [[1], [3], [5]], '周一、三、五')
  assert.deepEqual(dayRuns([1, 2, 4, 5, 6, 7]), [[1], [2], [4, 7]], 'two days are not a run')
  assert.deepEqual(dayRuns([]), [])
})

test('languages common where the customer is come first', () => {
  const all = ['zh', 'yue', 'nan', 'hak', 'en', 'tl', 'th', 'vi', 'ms', 'id', 'km', 'my', 'ja', 'ko']
  assert.deepEqual(langOrder(all, 'ph').slice(0, 5), ['tl', 'en', 'zh', 'nan', 'yue'])
  assert.deepEqual(langOrder(all).slice(0, 5), ['zh', 'en', 'yue', 'nan', 'hak'])
  assert.equal(langOrder(all, 'PH').length, all.length, 'every language once')
  assert.deepEqual([...langOrder(all, 'KH')].sort(), [...all].sort())
})

test('ready phrases follow the jobs wanted, and go on and off the text', () => {
  assert.deepEqual(phrasesFor(['cook', 'kitchen_help']), ['fast', 'heat', 'cook', 'night', 'hard', 'long', 'room', 'meals'])
  assert.deepEqual(phrasesFor(['waiter']), ['smile', 'langs', 'weekend', 'hard', 'long', 'room', 'meals'])
  assert.deepEqual(phrasesFor([]), ['hard', 'long', 'room', 'meals'])
  let s = togglePhrase('', '出餐快', '，')
  assert.equal(s, '出餐快')
  s = togglePhrase(s, '能吃苦', '，')
  assert.equal(s, '出餐快，能吃苦')
  assert.equal(hasPhrase('出餐快，能吃苦。', '能吃苦', '，'), true)
  assert.equal(togglePhrase('出餐快，能吃苦。', '能吃苦', '，'), '出餐快')
  assert.equal(togglePhrase('Works fast', 'Hard-working', ', '), 'Works fast, Hard-working')
})

test('contacts are found as the server finds them', () => {
  assert.equal(contactIn('能吃苦，想找包住的'), '')
  assert.equal(contactIn('call 0917 123 4567'), '0917 123 4567')
  assert.equal(contactIn('打０９１７１２３４５６７'), '09171234567', 'full-width digits')
  assert.equal(contactIn('加微 abc12345'), '加微 abc12345')
  assert.equal(contactIn('WhatsApp: kenji_88'), 'whatsapp: kenji_88')
  assert.equal(contactIn('see www.example.com'), 'www.')
  assert.equal(contactIn('做了 6 年'), '')
})
