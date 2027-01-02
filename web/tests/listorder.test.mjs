// Run with: node --test tests/listorder.test.mjs
// "上一条" and "下一条" on the page of a post and of a listing (docs/POST_PAGE_DESIGN.md §3, §8)
import test from 'node:test'
import assert from 'node:assert/strict'
import { around, keepOrder, listingTo, postTo, stepFrom } from '../src/listOrder.ts'

const at = state => { globalThis.window = { history: { state } } }
function router(route) {
  const went = []
  return { went, replace: async to => { went.push(to); route.path = to.path; at(to.state) } }
}

test('a card says which list it is in; one in no list says nothing', () => {
  assert.deepEqual(postTo(5, 'plaza', 'feed'), { path: '/p/5', query: { from: 'plaza' }, state: { list: 'feed' } })
  assert.deepEqual(postTo(5, 'detail'), { path: '/p/5', query: { from: 'detail' } })
})

test('what is before and after is of the list it was opened from', () => {
  keepOrder('feed', [3, 2, 1])
  keepOrder('follow', [2, 9], () => undefined)
  at({ list: 'feed' })
  assert.deepEqual([3, 2, 1, 7].map(around), [{ prev: false, next: true }, { prev: true, next: true }, { prev: true, next: false }, { prev: false, next: false }])
  at({ list: 'follow' })
  assert.deepEqual(around(9), { prev: true, next: true }, 'more may be read after the last one')
  for (const s of [null, {}, { list: 'gone' }]) { at(s); assert.deepEqual(around(2), { prev: false, next: false }) }
})

test('going on keeps one entry and the list, and reads more at its end', async () => {
  const route = { path: '/p/2', query: { from: 'plaza' } }, r = router(route)
  let read = 0
  keepOrder('feed', [3, 2, 1], () => { read++; keepOrder('feed', [3, 2, 1, 8]) })
  at({ list: 'feed' })
  await stepFrom(r, route, 2, 1)
  await stepFrom(r, route, 1, 1)
  assert.deepEqual(r.went, [1, 8].map(id => ({ path: `/p/${id}`, query: { from: 'plaza' }, state: { list: 'feed' } })))
  assert.equal(read, 1, 'not read again once there is no more')
  assert.deepEqual(around(8), { prev: true, next: false })
  await stepFrom(r, route, 8, 1)
  assert.equal(r.went.length, 2, 'nothing after the last one')
})

test('leaving while more is read goes nowhere', async () => {
  const route = { path: '/p/1', query: {} }, r = router(route)
  keepOrder('feed', [1], async () => { route.path = '/plaza'; keepOrder('feed', [1, 2]) })
  at({ list: 'feed' })
  await stepFrom(r, route, 1, 1)
  assert.deepEqual(r.went, [])
})

test('a listing goes along its list the same way', async () => {
  assert.deepEqual(listingTo(7, 'market'), { path: '/market/7', state: { list: 'market' } })
  assert.deepEqual(listingTo(7), { path: '/market/7' })
  const route = { path: '/market/7', query: {} }, r = router(route)
  keepOrder('market', [7, 4])
  at({ list: 'market' })
  await stepFrom(r, route, 7, 1)
  assert.deepEqual(r.went, [{ path: '/market/4', query: {}, state: { list: 'market' } }])
  assert.deepEqual(around(4), { prev: true, next: false })
})
