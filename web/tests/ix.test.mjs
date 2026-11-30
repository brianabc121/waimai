// Run with: node --test tests/ix.test.mjs
// How a conversation lays out its messages (docs/IM_UX_DESIGN.md §6.3, §6.4,
// §6.10, §6.15): runs of one sender, the day between messages, pictures sent
// together, where "N new messages" goes and the links in a text.
import test from 'node:test'
import assert from 'node:assert/strict'
import { layoutBy, unreadFrom, piecesBy, snippetBy, RUN_GAP, PHOTO_MAX } from '../src/im/runs.ts'

const MIN = 60000
const at0 = new Date(2026, 10, 30, 12, 0).getTime()
const msg = (who, min, pic = false) => ({ who, at: at0 + min * MIN, pic })
const lay = list => layoutBy(list, m => m.at, m => m.who, m => m.pic, a => new Date(a).getDate() + '日')

test('a run is one sender within 3 minutes: the name on its first, the tail on its last', () => {
  const l = lay([msg('a', 0), msg('a', 1), msg('a', 4.5), msg('b', 5), msg('', 5.5), msg('b', 6)])
  assert.deepEqual(l.head, [true, false, true, true, false, true])
  assert.deepEqual(l.tail, [false, true, true, true, false, true]) // 3.5 minutes after the last is past the gap; a note ends a run and has neither
  assert.equal(RUN_GAP, 3 * MIN)
})

test('the day goes before the first message and where the day changes, and a run stops there', () => {
  const late = new Date(2026, 10, 30, 23, 59).getTime(), early = new Date(2026, 11, 1, 0, 1).getTime()
  const l = layoutBy([{ who: 'a', at: late }, { who: 'a', at: early }], m => m.at, m => m.who, () => false, a => new Date(a).getDate() + '日')
  assert.deepEqual(l.day, ['30日', '1日'])
  assert.deepEqual(l.head, [true, true]) // two minutes apart, but another day
  assert.deepEqual(l.tail, [true, true])
})

test('pictures from one sender within a minute of each other are one album, drawn at the first', () => {
  const l = lay([msg('a', 0, true), msg('a', 0.5, true), msg('a', 1.2, true), msg('a', 3, true), msg('b', 3.2, true), msg('a', 3.4)])
  assert.deepEqual(l.album[0], [0, 1, 2])
  assert.deepEqual(l.inAlbum, [false, true, true, false, false, false])
  assert.deepEqual(l.album[3], []) // two minutes after the last one: by itself
  assert.equal(l.tail[0], l.tail[2])
  // one picture alone is never an album, and words end one
  const w = lay([msg('a', 0, true), msg('a', 0.2), msg('a', 0.3, true)])
  assert.deepEqual(w.album, [[], [], []])
})

test('an album holds at most 30 pictures', () => {
  const l = lay(Array.from({ length: 35 }, (_, i) => msg('a', i * 0.01, true)))
  assert.equal(l.album[0].length, 30)
  assert.deepEqual(l.album[30], [30, 31, 32, 33, 34])
  assert.ok(PHOTO_MAX <= 30)
})

test('"N new messages" goes before the N-th last message of the other side', () => {
  const list = [msg('me', 0), msg('them', 1), msg('me', 2), msg('them', 3), msg('them', 4)]
  const theirs = m => m.who === 'them'
  assert.equal(unreadFrom(list, 0, theirs), -1)
  assert.equal(unreadFrom(list, 1, theirs), 4)
  assert.equal(unreadFrom(list, 2, theirs), 3)
  assert.equal(unreadFrom(list, 3, theirs), 1)
  assert.equal(unreadFrom(list, 9, theirs), 1) // more than are loaded: the first of theirs
  assert.equal(unreadFrom([msg('me', 0)], 2, theirs), -1)
})

test('links are cut out of the words, without the punctuation after them', () => {
  const ours = h => new URL(h).host === 'order.hippo.test'
  const p = piecesBy('看这个 https://order.hippo.test/s/makati?x=1。还有 http://example.com/a, 好吗', ours)
  assert.deepEqual(p, [
    { text: '看这个 ' },
    { text: 'https://order.hippo.test/s/makati?x=1', href: 'https://order.hippo.test/s/makati?x=1', ours: true },
    { text: '。还有 ' },
    { text: 'http://example.com/a', href: 'http://example.com/a', ours: false },
    { text: ', 好吗' },
  ])
})

test('a link with a name and password in it stays words; other schemes are words', () => {
  const p = piecesBy('登录 https://user:pass@bank.example/ 或 javascript:alert(1)', () => false)
  assert.deepEqual(p, [{ text: '登录 https://user:pass@bank.example/ 或 javascript:alert(1)' }])
})

test('a search result shows the words around the match, the match marked', () => {
  assert.deepEqual(snippetBy('老板，剁椒鱼头可以少辣吗？', '鱼头'), { pre: '老板，剁椒', hit: '鱼头', post: '可以少辣吗？' })
  // far from the start: cut before, and after when long
  const long = '这是一段很长很长的话，说了很多很多别的事情，然后才说到 Fish Head 的事情，后面还有很多很多很多很多很多很多很多很多的字'
  const s = snippetBy(long, 'fish head', 6)
  assert.equal(s.hit, 'Fish Head') // as written, whatever the case asked
  assert.equal(s.pre, '…然后才说到 ')
  assert.ok(s.post.endsWith('…') && [...s.post].length === 13)
  // no match (a picture, a card): the start of the text
  assert.deepEqual(snippetBy('  好的\n谢谢  ', '鱼头'), { pre: '好的 谢谢', hit: '', post: '' })
})
