// The takeover cards of the rider sent to meet one who broke down (review R11 F03-4).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { takeGroups } from '../src/takeover.ts'

const line = (id, status, more = {}) => ({ id, trouble_id: 7, status, meet_note: '', meet_lat: null, meet_lng: null, lost_at: null, ...more })

test('the top of the card is of a line still going, not of one called off before it', () => {
  // called off at the 7-Eleven, arranged again at the Petron
  const [g] = takeGroups([line(1, 'cancelled', { meet_note: '7-Eleven', meet_lat: 14.5, meet_lng: 121.0 }), line(2, 'going', { meet_note: 'Petron', meet_lat: 14.6, meet_lng: 121.1 })])
  assert.equal(g.first.meet_note, 'Petron')
  assert.equal(g.first.meet_lat, 14.6)
  assert.equal(g.n, 1) // one order to take, not two
  assert.equal(g.going.length, 1)
  assert.equal(g.allTaken, false)
})

test('all taken over only when none was left as not taken', () => {
  assert.equal(takeGroups([line(1, 'done'), line(2, 'done')])[0].allTaken, true)
  assert.equal(takeGroups([line(1, 'done'), line(2, 'cancelled')])[0].allTaken, true)
  assert.equal(takeGroups([line(1, 'done'), line(2, 'missed')])[0].allTaken, false) // one bag was not there
  assert.equal(takeGroups([line(1, 'done'), line(2, 'going')])[0].allTaken, false)
  assert.equal(takeGroups([line(1, 'cancelled')])[0].allTaken, false)
  // nothing to take any more: the card still names the lines it shows
  assert.equal(takeGroups([line(1, 'cancelled'), line(2, 'missed')])[0].n, 2)
  assert.equal(takeGroups([line(1, 'done'), line(2, 'missed'), line(3, 'going')])[0].n, 2)
})

test('a card for each rider who broke down; "cannot be found" is of a line still going', () => {
  const gs = takeGroups([line(1, 'going'), line(2, 'going', { trouble_id: 8, lost_at: '2026-12-22T10:00:00Z' }), line(3, 'done', { lost_at: '2026-12-22T09:00:00Z' })])
  assert.deepEqual(gs.map(g => [g.id, g.lines.length, g.lost]), [[7, 2, false], [8, 1, true]])
})
