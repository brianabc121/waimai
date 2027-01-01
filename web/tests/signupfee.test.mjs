// What the last step of opening a store says of the platform's fee
// (docs/PLATFORM_FEE_DESIGN.md §4.13): the rates; where nothing is charged
// (a place made free to win its first stores, brian 2026-12-29), "free",
// and from which day on the store's clock it is charged again when that is
// saved already.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { signupFeeNote } from '../src/feeRate.ts'

test('the rates, as before', () => {
  assert.deepEqual(signupFeeNote({ mall_bp: 500, web_bp: 50, own_bp: 0 }, 'Asia/Manila'),
    { key: 'su.fee', vars: { mall: '5%', web: '0.5%', own: '0%' } })
  assert.deepEqual(signupFeeNote({ mall_bp: 500, web_bp: 50, own_bp: 100 }, 'Asia/Manila'),
    { key: 'su.fee_all', vars: { mall: '5%', web: '0.5%', own: '1%' } })
  // the mall free but not the link: still the rates, not "free"
  assert.equal(signupFeeNote({ mall_bp: 0, web_bp: 50, own_bp: 0 }, 'Asia/Manila').key, 'su.fee')
  assert.equal(signupFeeNote(null, 'Asia/Manila'), null)
})

test('free, and until when', () => {
  assert.deepEqual(signupFeeNote({ mall_bp: 0, web_bp: 0, own_bp: 0 }, 'Asia/Manila'), { key: 'su.fee_free', vars: {} })
  // 2027-06-30 16:00 UTC is 07-01 00:00 in Manila: charged from the 1st there
  assert.deepEqual(signupFeeNote({ mall_bp: 0, web_bp: 0, own_bp: 0, free_until: '2027-06-30T16:00:00Z' }, 'Asia/Manila'),
    { key: 'su.fee_free_until', vars: { date: '2027-07-01' } })
  assert.equal(signupFeeNote({ mall_bp: 0, web_bp: 0, own_bp: 0, free_until: '2027-06-30T16:00:00Z' }, 'UTC').vars.date, '2027-06-30')
  // the store's own orders charged 1% all along: the day the rest is charged again is said too, and the 1% (review
  // 1184f67 F18-6: "0%, 0%, up to 1%", nothing of July)
  assert.deepEqual(signupFeeNote({ mall_bp: 0, web_bp: 0, own_bp: 100, free_until: '2027-06-30T16:00:00Z' }, 'Asia/Manila'),
    { key: 'su.fee_own_until', vars: { date: '2027-07-01', own: '1%' } })
  assert.equal(signupFeeNote({ mall_bp: 0, web_bp: 0, own_bp: 100 }, 'Asia/Manila').key, 'su.fee_all')
})
