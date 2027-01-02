// Run with: node --test tests/jobfit.test.mjs
// The sums of the jobs' new pages (docs/JOBS_RESEARCH_DESIGN.md §3): what a
// one-off job comes to, its days, the calendar, and a job set against one's card.
import test from 'node:test'
import assert from 'node:assert/strict'
import { byDay, chipsOf, dateRuns, dayRow, gigHours, gigTotal, groupFits, matchRows, nextDate, onDay } from '../src/jobFit.ts'

const gig = (id, dates, more = {}) => ({ id, kind: 'gig', pay_unit: 'day', pay_min: 90000, pay_max: 110000, gig_dates: dates.map(date => ({ date, start: '09:00', end: '17:00' })), ...more })

test('a one-off job paid by the day, over several days: the days times the pay', () => {
  // ₱900–1,100 a day, 9, 10, 16 and 17 January: 4 × 900 = 3,600 and 4 × 1,100 = 4,400
  const j = gig(1, ['2027-01-09', '2027-01-10', '2027-01-16', '2027-01-17'])
  assert.deepEqual(gigTotal(j), { days: 4, min: 360000, max: 440000 })
  // one pay, no range: 3 × 1,250.50 = 3,751.50
  assert.deepEqual(gigTotal(gig(1, ['2027-01-09', '2027-01-10', '2027-01-11'], { pay_min: 125050, pay_max: 125050 })), { days: 3, min: 375150, max: 375150 })
  // no top pay given: the least is the most too
  assert.deepEqual(gigTotal(gig(1, ['2027-01-09', '2027-01-10'], { pay_min: 50000, pay_max: 0 })), { days: 2, min: 100000, max: 100000 })
  // one day: the pay is the total already
  assert.equal(gigTotal(gig(1, ['2027-01-09'])), null)
  // by the job or by the hour: never multiplied
  assert.equal(gigTotal({ ...j, pay_unit: 'job' }), null)
  assert.equal(gigTotal({ ...j, pay_unit: 'hour' }), null)
  // not a one-off job
  assert.equal(gigTotal({ ...j, kind: 'part' }), null)
})

test('days in a row are said together', () => {
  assert.deepEqual(dateRuns(['2027-01-10', '2027-01-11', '2027-01-12']), [['2027-01-10', '2027-01-12']])
  assert.deepEqual(dateRuns(['2027-01-09', '2027-01-10', '2027-01-16', '2027-01-17']), [['2027-01-09', '2027-01-10'], ['2027-01-16', '2027-01-17']])
  assert.deepEqual(dateRuns(['2027-01-31', '2027-02-01', '2027-02-03']), [['2027-01-31', '2027-02-01'], ['2027-02-03', '2027-02-03']])
  assert.deepEqual(dateRuns([]), [])
})

// 2 January: a began on the 1st and goes on the 3rd and 4th; b is on the 4th; c on the 4th and the 20th
const a = gig(1, ['2027-01-01', '2027-01-03', '2027-01-04']), b = gig(2, ['2027-01-04']), c = gig(3, ['2027-01-04', '2027-01-20'])
const over = gig(4, ['2027-01-01'])

test('the next day of a job is the first of its days from today', () => {
  assert.equal(nextDate(a, '2027-01-02'), '2027-01-03')
  assert.equal(nextDate(a, '2027-01-03'), '2027-01-03')
  assert.equal(nextDate(c, '2027-01-05'), '2027-01-20')
  assert.equal(nextDate(over, '2027-01-02'), '')
})

test('the calendar: under the first day each has left, with those of earlier days that go on', () => {
  const g = byDay([c, a, b, over], '2027-01-02')
  assert.deepEqual(g.map(x => [x.date, x.jobs.map(j => j.id), x.also.map(j => j.id)]), [
    ['2027-01-03', [1], []],
    ['2027-01-04', [3, 2], [1]],
  ])
  // one day picked: every job that works it, those that begin there first
  assert.deepEqual(onDay([c, a, b, over], '2027-01-04', '2027-01-02').map(j => j.id), [3, 2, 1])
  assert.deepEqual(onDay([c, a, b, over], '2027-01-20', '2027-01-02').map(j => j.id), [3])
})

test('the row of days: from the first with work, a week at least, to the last, each with how many', () => {
  const r = dayRow([a, b, c, over], '2027-01-02')
  assert.equal(r[0].date, '2027-01-03')
  assert.equal(r[r.length - 1].date, '2027-01-20')
  assert.equal(r.length, 18)
  assert.deepEqual(r.slice(0, 3).map(x => x.n), [1, 3, 0])
  assert.equal(r[17].n, 1)
  // one day of work: the week from it
  assert.deepEqual(dayRow([b], '2027-01-02').map(x => x.date), ['2027-01-04', '2027-01-05', '2027-01-06', '2027-01-07', '2027-01-08', '2027-01-09', '2027-01-10'])
  // never more than 30 days
  assert.equal(dayRow([gig(5, ['2027-01-03', '2027-06-01'])], '2027-01-02').length, 30)
  assert.deepEqual(dayRow([], '2027-01-02'), [])
})

test('what fits is cut in two where the first misses something', () => {
  const list = [{ id: 1, fit: { miss: 0 } }, { id: 2, fit: { miss: 0 } }, { id: 3, fit: { miss: 1 } }]
  assert.deepEqual(groupFits(list).map(g => [g.miss, g.jobs.map(j => j.id)]), [[0, [1, 2]], [1, [3]]])
  assert.deepEqual(groupFits(list.slice(2)).map(g => g.miss), [1])
  assert.deepEqual(groupFits([]), [])
})

test('a job against one\'s card: what matches, what does not, what to ask; the right to work is always one\'s own to check', () => {
  const yes = { cat: 'yes', kind: 'yes', lang: 'yes', time: 'yes', part: 'evening', miss: 0 }
  const r = matchRows(yes, { m: 740, card: true, near: true })
  assert.deepEqual(r.rows, [{ k: 'cat', ok: 'yes' }, { k: 'time', ok: 'yes' }, { k: 'kind', ok: 'yes' }, { k: 'lang', ok: 'yes' }, { k: 'far', ok: 'yes' }, { k: 'permit', ok: 'ask' }])
  assert.deepEqual([r.yes, r.rows.length], [5, 6])
  // no place on the card and none known: nothing said of the distance
  const near = matchRows({ ...yes, time: '', lang: 'no' }, undefined)
  assert.deepEqual(near.rows.map(x => x.k + ':' + x.ok), ['cat:yes', 'time:ask', 'kind:yes', 'lang:no', 'permit:ask'])
  assert.equal(near.yes, 2)
  assert.equal(matchRows(yes, { m: 12300, near: false }).rows[4].ok, 'no')
})

test('how long a day of a one-off job is', () => {
  assert.equal(gigHours({ date: '2027-01-09', start: '09:00', end: '17:00' }), 8)
  assert.equal(gigHours({ date: '2027-01-09', start: '09:00', end: '12:30' }), 3.5)
  // past midnight: 22:00 to 02:00
  assert.equal(gigHours({ date: '2027-01-09', start: '22:00', end: '02:00' }), 4)
})

const marks = j => chipsOf(j).map(c => `${c.k}${c.v ? '=' + c.v : ''}${c.tone ? ':' + c.tone : ''}`)
const job = { category: 'waiter', kind: 'full', perks: ['meals', 'tips'], langs: [{ code: 'zh', level: 'speak' }], experience: 'any' }

test('the marks of a job: what matches first, then what does not, then meals and housing', () => {
  const fit = { cat: 'yes', kind: 'yes', lang: 'yes', time: 'yes', part: 'evening', miss: 0 }
  assert.deepEqual(marks({ ...job, fit }), ['cat=waiter:yes', 'kind=full:yes', 'part=evening:yes', 'langs:yes', 'perk=meals:hot'])
  assert.deepEqual(marks({ ...job, fit: { ...fit, cat: 'no', miss: 1 } }), ['kind=full:yes', 'part=evening:yes', 'langs:yes', 'cat=waiter:off', 'perk=meals:hot'])
  assert.deepEqual(marks({ ...job, fit: { ...fit, time: 'no', why: 'days', part: undefined, miss: 1 } }), ['cat=waiter:yes', 'kind=full:yes', 'langs:yes', 'time:off', 'perk=meals:hot'])
  // what one of the two does not say is plain: neither a tick nor a miss
  assert.deepEqual(marks({ ...job, experience: '1y', fit: { cat: '', kind: 'yes', lang: '', time: '', miss: 0 } }), ['kind=full:yes', 'perk=meals:hot', 'cat=waiter', 'langs', 'exp=1y'])
  // no languages asked for: nothing to say of them
  assert.deepEqual(marks({ ...job, langs: [], fit }), ['cat=waiter:yes', 'kind=full:yes', 'part=evening:yes', 'perk=meals:hot'])
})
test('the marks of a one-off job say its days', () => {
  const g = { ...job, kind: 'gig', langs: [], gig_dates: [{ date: '2027-01-09', start: '09:00', end: '17:00' }] }
  const fit = { cat: 'yes', kind: 'yes', lang: 'yes', time: 'yes', miss: 0 }
  assert.deepEqual(marks({ ...g, fit }), ['cat=waiter:yes', 'kind=gig:yes', 'dates:yes', 'perk=meals:hot'])
  assert.deepEqual(marks({ ...g, fit: { ...fit, time: 'no', miss: 1 } }), ['cat=waiter:yes', 'kind=gig:yes', 'time:off', 'perk=meals:hot', 'dates'])
  assert.deepEqual(marks(g), ['kind=gig', 'dates', 'perk=meals:hot'])
})
test('without a card the marks are as they were', () => {
  assert.deepEqual(marks({ ...job, live_in: true, experience: '3y', perks: ['housing'] }), ['kind=full', 'live_in:hot', 'perk=housing:hot', 'langs', 'exp=3y'])
})
