// The sums behind the forms of "社区 → 推荐和热度" and "关注" (review
// bea0966 batch 8: F30b-13 to F30b-26): what a box may be, the order of the
// tiers, what is kept of a form changed while it was saving, and an address
// pasted.
import assert from 'node:assert/strict'
import test from 'node:test'
import { autoPct, badHeat, badTier, blanks, fullDays, heatRange, lastPart, pastRange, tierOrder, typedSince } from '../src/views/admin/community/heatForm.ts'
import { boxWhy, ruleRange } from '../src/views/admin/community/recoForm.ts'

const auto = (scope, pct, floor, people, km) => ({ scope, km, auto: true, pct, floor, people, gate: 'auto' })
const fixed = (scope, heat, people, km) => ({ scope, km, heat, people, gate: 'auto' })
const rules = (x = {}) => ({
  points: { open: 1, like: 3, dislike: -1, report: -5 }, half_hours: 48, window_days: 7, new_factor: 0.5, fan_factor: 0.5, far_factor: 1.5,
  q_min: 0.5, q_max: 2, q_pad: 20, q_views: 30, base_default: 0.6, neg_cap: 50, near_km: 100, step_views: 30, step_min: 0.5, stop_days: 30, rank_min: 50,
  far_max: 2, new_share: 60, gamed_days: 30, surge_people: 20, surge_cold: 60, mutual_people: 5, mutual_share: 50,
  tiers: [auto('km', 15, 30, 10, 300), auto('country', 5, 80, 20)], countries: {}, ...x,
})

test('a number past what the server takes is counted, an empty one is not counted twice', () => {
  assert.equal(pastRange(rules()), 0)
  assert.equal(blanks(rules()), 0)
  // the three the page let through: 5000 where 1000 is the most, and so on
  const r = rules({ q_pad: 5000, q_views: 20000, base_default: 15 })
  assert.equal(pastRange(r), 3)
  assert.deepEqual(['q_pad', 'q_views', 'base_default', 'q_max'].map(k => badHeat(r, k)), [true, true, true, false])
  assert.deepEqual(heatRange('q_pad'), [0, 1000])
  assert.equal(pastRange(rules({ q_pad: '' })), 0)
  assert.equal(badHeat(rules({ q_pad: '' }), 'q_pad'), true)
  // what takes off is below nothing, and what adds is above it
  const p = rules({ points: { open: 25, like: 3, dislike: 1, report: -60 } })
  assert.equal(pastRange(p), 3)
  assert.equal(badHeat(p, 'points.open') && badHeat(p, 'points.dislike') && badHeat(p, 'points.report'), true)
  assert.equal(badHeat(p, 'points.like'), false)
})
test('a share nobody is looked for by, and a tier\'s box that does not count, are let be', () => {
  assert.equal(pastRange(rules({ surge_people: 0, surge_cold: 300 })), 0)
  assert.equal(pastRange(rules({ surge_cold: 300 })), 1)
  assert.equal(pastRange(rules({ tiers: [{ ...fixed('country', 100, 10, 9000), pct: 400 }] })), 0)
  assert.equal(pastRange(rules({ tiers: [], countries: { PH: { tiers: [auto('km', 120, 30, 10, 9000)] } } })), 2)
  assert.equal(badTier(auto('km', 120, 30, 10, 9000), 'km') && badTier(auto('km', 120, 30, 10, 9000), 'pct'), true)
})
test('tiers: each goes past the one before', () => {
  assert.equal(tierOrder([]), 0)
  assert.equal(tierOrder([auto('km', 15, 30, 10, 300), auto('country', 5, 80, 20), auto('world', 1, 200, 50)]), 0)
  assert.equal(tierOrder([fixed('km', 100, 10, 100), fixed('km', 200, 10, 300)]), 0)
  // 全国 after 全国, no further, the same share, less heat, fewer people
  assert.equal(tierOrder([fixed('km', 50, 5, 100), fixed('country', 100, 10), fixed('country', 200, 20)]), 3)
  assert.equal(tierOrder([fixed('km', 100, 10, 300), fixed('km', 200, 10, 300)]), 2)
  assert.equal(tierOrder([auto('km', 5, 30, 10, 300), auto('country', 5, 80, 20)]), 2)
  assert.equal(tierOrder([fixed('km', 100, 10, 300), fixed('country', 100, 20)]), 2)
  assert.equal(tierOrder([auto('km', 15, 30, 20, 300), auto('country', 5, 80, 10)]), 2)
  // one of the night beside one of a heat written
  assert.equal(tierOrder([fixed('km', 90, 10, 300), auto('country', 5, 80, 20)]), 2)
  assert.equal(tierOrder([fixed('km', 80, 10, 300), auto('country', 5, 80, 20)]), 0)
  assert.equal(tierOrder([auto('km', 15, 30, 10, 300), fixed('country', 30, 20)]), 0)
  // a row not filled in yet is not judged
  assert.equal(tierOrder([fixed('km', 100, 10, 300), { ...fixed('country', 50, 20), heat: '' }]), 0)
})
test('a tier given back to the night starts from half of the one above', () => {
  const three = [auto('km', 15, 30, 10, 300), auto('country', 5, 80, 20), fixed('world', 200, 50)]
  assert.equal(autoPct(three, 2), 2)
  assert.equal(tierOrder([three[0], three[1], auto('world', autoPct(three, 2), 200, 50)]), 0)
  assert.equal(autoPct([fixed('km', 100, 10, 300), three[1]], 0), 15)
  assert.equal(autoPct([three[0], fixed('country', 100, 20), three[2]], 2), 7)
  // the one above has 1%: there is nothing less to give
  assert.equal(autoPct([three[0], auto('country', 1, 80, 20), three[2]], 2), 0)
})
test('a form that came back saved keeps what was typed meanwhile', () => {
  const sent = { batch: 5, like: 1, points: { open: 1, like: 3 }, tiers: [{ km: 1 }] }
  const got = { batch: 5, like: 1, points: { open: 1, like: 3 }, tiers: [{ km: 1 }] }
  assert.equal(typedSince(structuredClone(sent), sent, got), got)
  assert.deepEqual(typedSince({ ...sent, like: 8 }, sent, got), { ...got, like: 8 })
  assert.deepEqual(typedSince({ ...sent, points: { open: 2, like: 3 } }, sent, { ...got, points: { open: 1, like: 4 } }).points, { open: 2, like: 4 })
  assert.deepEqual(typedSince({ ...sent, tiers: [{ km: 1 }, { km: 2 }] }, sent, got).tiers, [{ km: 1 }, { km: 2 }])
  // another admin's saving under what was changed here: theirs but for the box changed
  assert.deepEqual(typedSince({ batch: 10, like: 2 }, { batch: 10, like: 1 }, { batch: 20, like: 1 }), { batch: 20, like: 2 })
})
test('an address pasted is its last part', () => {
  for (const v of ['abc123', ' https://site/u/abc123 ', 'https://site/u/abc123/', 'https://site/u/abc123?lang=zh', 'https://site/u/abc123/?a=/x#b', '/u/abc123//']) assert.equal(lastPart(v), 'abc123', v)
  assert.equal(lastPart('https://site/mall/s/%E6%9D%8E%E8%AE%B0'), '李记')
  assert.equal(lastPart('100%'), '100%')
})
test('the last seven days are days that are over', () => {
  const days = [1, 2, 3, 4, 5, 6, 7, 8, 9]
  assert.deepEqual(fullDays(days, 7), [2, 3, 4, 5, 6, 7, 8])
  assert.deepEqual(fullDays([9], 7), [])
  assert.deepEqual(fullDays([], 7), [])
})
test('推荐规则: why a box cannot be saved', () => {
  const ranges = { batch: [1, 50], take: [0, 1000], 'take.city': [10, 1000], max_days: [1, 90], trial_hours: [1, 168], trial_widen: [0, 168], books: [0, 1], like_by: [0, 10] }
  const whole = ['batch', 'take', 'max_days', 'trial_hours', 'trial_widen']
  const flat = { batch: 10, 'take.city': 120, 'take.hot': 0, 'max_days.fast': 3, 'max_days.normal': 14, 'max_days.ever': 90, trial_hours: 24, trial_widen: 6, 'books.0': 0.4, 'books.1': 0.4, 'books.2': 0.2, like_by: 1.5 }
  const why = (k, x = {}) => boxWhy({ ...flat, ...x }, k, ranges, whole)
  for (const k of Object.keys(flat)) assert.equal(why(k), '', k)
  assert.equal(why('batch', { batch: '' }), 'blank')
  assert.equal(why('batch', { batch: 10.5 }), 'whole')
  assert.equal(why('batch', { batch: 51 }), 'range')
  assert.equal(why('take.city', { 'take.city': 5 }), 'range')
  assert.equal(why('take.hot', { 'take.hot': 5 }), '')
  assert.deepEqual(ruleRange(ranges, 'take.city'), [10, 1000])
  assert.deepEqual(ruleRange(ranges, 'take.hot'), [0, 1000])
  const odd = { 'max_days.fast': 20 }
  assert.deepEqual(['max_days.fast', 'max_days.normal', 'max_days.ever'].map(k => why(k, odd)), ['order', 'order', ''])
  assert.equal(why('trial_widen', { trial_widen: 30 }), 'widen')
  const none = { 'books.0': 0, 'books.1': 0, 'books.2': 0 }
  assert.equal(why('books.1', none), 'zero')
  assert.equal(why('books.1', { ...none, 'books.2': 1 }), '')
})
