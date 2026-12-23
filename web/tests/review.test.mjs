// A review of an order (docs/STORE_REVIEW_DESIGN.md): which scores it asks
// for, when it may be sent, how a written one reads.
import test from 'node:test'
import assert from 'node:assert/strict'
import { barWidth, draftBody, newDraft, reviewParts, reviewScores, scoreKey, scoresReady, starWord } from '../src/review.ts'

test('what a review asks for besides the overall stars', () => {
  assert.deepEqual(reviewScores({}, true), ['taste', 'packaging', 'delivery'])
  assert.deepEqual(reviewScores({}, false), ['taste', 'packaging'], 'a pickup has no delivery to rate')
  assert.deepEqual(reviewScores({ service: true }, false), [], 'a service order: its people get stars of their own')
  assert.deepEqual(reviewScores({ parcel: true }, true), ['speed', 'packaging', 'service'], 'a shipment')
})

test('the names of the scores', () => {
  assert.equal(scoreKey('taste'), 'sf.taste')
  assert.equal(scoreKey('packaging'), 'sf.packaging')
  assert.equal(scoreKey('packaging', true), 'jy.rv.packing', "a shipment's packing")
  assert.equal(scoreKey('delivery'), 'sf.delivery_score')
  assert.equal(scoreKey('speed', true), 'jy.rv.speed')
  assert.equal(scoreKey('rating'), 'rv.overall')
})

test('every score asked for is given before a review is sent', () => {
  const d = newDraft()
  const wanted = reviewScores({}, false)
  assert.equal(scoresReady(wanted, d), false, 'nothing given')
  d.rating = 5
  assert.equal(scoresReady(wanted, d), false, 'the overall stars alone')
  d.taste = 5; d.packaging = 4
  assert.equal(scoresReady(wanted, d), true)
  assert.equal(scoresReady(reviewScores({}, true), d), false, 'a delivered order wants its delivery rated too')
  d.delivery = 3
  assert.equal(scoresReady(reviewScores({}, true), d), true)
  d.taste = 6
  assert.equal(scoresReady(wanted, d), false, 'six stars is not a score')
  const s = newDraft(); s.rating = 4
  assert.equal(scoresReady(reviewScores({ service: true }, false), s), true, 'a service order: the overall stars are enough')
})

test('the parts of a written review', () => {
  assert.deepEqual(reviewParts({ taste: 5, packaging: 4, delivery: 5 }), [{ key: 'sf.taste', n: 5 }, { key: 'sf.packaging', n: 4 }, { key: 'sf.delivery_score', n: 5 }])
  assert.deepEqual(reviewParts({ taste: 5, packaging: 5, delivery: null }), [{ key: 'sf.taste', n: 5 }, { key: 'sf.packaging', n: 5 }], 'picked up: no delivery')
  assert.deepEqual(reviewParts({ taste: 0, packaging: 0, delivery: null }), [], 'a service order has none')
  assert.deepEqual(reviewParts({ taste: 0, packaging: 4, delivery: null, speed: 3, service: 5 }),
    [{ key: 'jy.rv.speed', n: 3 }, { key: 'jy.rv.packing', n: 4 }, { key: 'jy.rv.service', n: 5 }], 'a shipment')
})

test('the word under the stars and the bars of the summary', () => {
  assert.deepEqual([1, 2, 3, 4, 5].map(starWord), ['rv.w1', 'rv.w2', 'rv.w3', 'rv.w4', 'rv.w5'])
  assert.equal(starWord(0), '')
  assert.equal(starWord(6), '')
  assert.equal(starWord(4.5), '')
  assert.equal(barWidth(5), 100)
  assert.equal(barWidth(4.7), 94)
  assert.equal(barWidth(0), 0)
  assert.equal(barWidth(9), 100)
})

test('a draft as the server takes it', () => {
  const d = newDraft()
  Object.assign(d, { rating: 5, taste: 5, packaging: 4, comment: '很好' })
  d.staff[7] = 5; d.staff[8] = 0
  assert.deepEqual(draftBody(d), { rating: 5, taste: 5, packaging: 4, delivery: 0, speed: 0, service: 0, comment: '很好', staff: [{ staff_id: 7, stars: 5 }] })
})
