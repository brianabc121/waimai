// Run with: node --test tests/pagemerge.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { addPage } from '../src/im/pageMerge.ts'

const id = x => x.id

test('a post that came in between two pages does not show the last one twice', () => {
  // the server's list, newest first, two a page
  let server = [{ id: 5 }, { id: 4 }, { id: 3 }, { id: 2 }, { id: 1 }]
  let shown = server.slice(0, 2), given = 2
  server = [{ id: 6 }, ...server] // the store posts
  const page = server.slice(given, given + 2) // 4 again, then 3
  shown = addPage(shown, page, id); given += page.length
  assert.deepEqual(shown.map(id), [5, 4, 3])
  const next = server.slice(given, given + 2)
  shown = addPage(shown, next, id)
  assert.deepEqual(shown.map(id), [5, 4, 3, 2, 1], 'none twice, none left out')
})

test('a page of new ones is added as it is, in its order', () => {
  assert.deepEqual(addPage([{ id: 'a' }], [{ id: 'b' }, { id: 'c' }], id).map(id), ['a', 'b', 'c'])
  assert.deepEqual(addPage([], [{ id: 1 }, { id: 1 }], id).map(id), [1], 'nor twice within a page')
})
