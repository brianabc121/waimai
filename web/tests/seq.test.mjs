// The store's number of the day (docs/ORDER_SEQ_DESIGN.md §3.4).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { bySeq, seqDay, seqMatch, seqText } from '../src/seq.ts'

test('today plain, another day with its date, none empty', () => {
  assert.equal(seqText({ day_seq: 23, seq_day: '2026-12-17', seq_today: true }), '#23')
  assert.equal(seqText({ day_seq: 2, seq_day: '2026-12-18' }), '12-18 #2')
  assert.equal(seqText({}), '')
  assert.equal(seqText(null), '')
})

test('the date of another day\'s number on its own, none for today\'s', () => {
  assert.equal(seqDay({ day_seq: 1, seq_day: '2026-12-19' }), '12-19')
  assert.equal(seqDay({ day_seq: 23, seq_day: '2026-12-17', seq_today: true }), '')
  assert.equal(seqDay({ seq_day: '2026-12-19' }), '')
  assert.equal(seqDay(null), '')
})

test('"23" and "#23" find today\'s #23 only', () => {
  const today = { day_seq: 23, seq_day: '2026-12-17', seq_today: true }
  assert.ok(seqMatch(today, '23'))
  assert.ok(seqMatch(today, ' #23 '))
  assert.ok(!seqMatch(today, '2'))
  assert.ok(!seqMatch(today, 'GF-23'))
  assert.ok(!seqMatch({ day_seq: 23, seq_day: '2026-12-18' }, '23'))
  assert.ok(!seqMatch({}, '23'))
})

test('in number order: today, then other days, then none', () => {
  const l = [{ day_seq: 3, seq_today: true }, {}, { day_seq: 1, seq_day: '2026-12-18' }, { day_seq: 1, seq_today: true }]
  assert.deepEqual(l.sort(bySeq).map(o => seqText({ ...o, seq_day: o.seq_day ?? '2026-12-17' })), ['#1', '#3', '12-18 #1', ''])
})
