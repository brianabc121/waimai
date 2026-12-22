// Run with: node --test tests/photokeys.test.mjs
// Whose the door photos kept on a rider's phone are (photoKeys.ts, review
// 21f1e0c F03-3).
import test from 'node:test'
import assert from 'node:assert/strict'
import { photoKey, photoKeysToDrop, photoRefused, photoTasks } from '../src/views/work/photoKeys.ts'

// a shared phone: rider 12 kept deliveries 345 and 346, rider 13 delivery
// 400, and one photo is from before photos had an owner
const keys = ['work-photo:12:345', 'work-photo:12:346', 'work-photo:13:400', 'work-photo:777', 'work-tasks', 'work-ops:12', 'lang']

test('a photo is kept under the account and the delivery', () => {
  assert.equal(photoKey(12, 345), 'work-photo:12:345')
})

test('a rider sees and sends their own photos only', () => {
  assert.deepEqual(photoTasks(keys, 12), [345, 346])
  assert.deepEqual(photoTasks(keys, 13), [400])
  // rider 1 is not shown rider 12's or 13's ("work-photo:1" is a prefix of both)
  assert.deepEqual(photoTasks(keys, 1), [])
  // an old photo is nobody's: delivery 777 is not account 777's delivery ""
  assert.deepEqual(photoTasks(keys, 777), [])
  // signed out: none
  assert.deepEqual(photoTasks(keys, 0), [])
})

test("a sign-out takes the rider's own photos and the ownerless ones, not another rider's", () => {
  assert.deepEqual(photoKeysToDrop(keys, 12), ['work-photo:12:345', 'work-photo:12:346', 'work-photo:777'])
  assert.deepEqual(photoKeysToDrop(keys, 13), ['work-photo:13:400', 'work-photo:777'])
  assert.deepEqual(photoKeysToDrop(keys, 0), ['work-photo:777'])
})

// review R11 F03-1: a kept photo is dropped only when the server said it will never take it
test('a kept photo stays unless the server turned it down for good', () => {
  const err = (status, code) => ({ status, code })
  assert.equal(photoRefused(err(0, 'NETWORK')), false) // no signal
  assert.equal(photoRefused(err(401, 'UNAUTHENTICATED')), false) // the sign-in ran out
  assert.equal(photoRefused(err(408, 'TIMEOUT')), false)
  assert.equal(photoRefused(err(429, 'RATE_LIMITED')), false)
  assert.equal(photoRefused(err(502, 'HTTP_502')), false) // a deploy
  assert.equal(photoRefused(err(500, 'INTERNAL')), false)
  assert.equal(photoRefused(new Error('boom')), false)
  assert.equal(photoRefused(err(404, 'NOT_ASSIGNED')), true) // another rider's now
  assert.equal(photoRefused(err(409, 'INVALID_STATE')), true) // the delivery moved on
  assert.equal(photoRefused(err(400, 'VALIDATION')), true) // not a picture
})
