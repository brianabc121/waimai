// Run with: node --test tests/themeblocks.test.mjs
// The owner's blocks of a template's page and the owner's words in them, as
// the SDK gives them to a template (src/themes/sdk/blocks.ts,
// docs/STORE_THEME_API.md §4.6).
import test from 'node:test'
import assert from 'node:assert/strict'
import { idList, sectionsOf, withWords } from '../src/themes/sdk/blocks.ts'

const look = {
  settings: { tagline: '好吃不贵', columns: '2' },
  sections: [
    { id: 'goods', type: 'goods', settings: {} },
    { id: 'hello', type: 'hello', settings: { title: '本店招牌', body: '每天现做', align: 'center' } },
    { id: 'hello-2', type: 'hello', off: true, settings: { title: '关着的' } },
    { type: 'picks', settings: { items: [3, 1] } },
  ],
  texts_tr: { tagline: 'Good and cheap', 'hello.title': 'Our signature', 'hello-2.title': 'Off' },
}

test('the blocks that are on, in the owner\'s order, with the words in the customer\'s language', () => {
  const s = sectionsOf(look, false)
  assert.deepEqual(s.map(x => x.id), ['goods', 'hello', 'picks'])
  assert.deepEqual(s[1].settings, { title: 'Our signature', body: '每天现做', align: 'center' })
  // a block saved before blocks had names goes by its kind
  assert.equal(s[2].id, 'picks')
})

test('the original words when the customer asks for them, or none are translated', () => {
  assert.equal(sectionsOf(look, true)[1].settings.title, '本店招牌')
  assert.equal(sectionsOf({ ...look, texts_tr: undefined }, false)[1].settings.title, '本店招牌')
  assert.deepEqual(sectionsOf(null, false), [])
  assert.deepEqual(sectionsOf({ sections: [] }, false), [])
})

test('the page\'s own settings take their words the same way', () => {
  assert.deepEqual(withWords(look.settings, look.texts_tr, '', false), { tagline: 'Good and cheap', columns: '2' })
  assert.deepEqual(withWords(look.settings, look.texts_tr, '', true), look.settings)
  // a block's words are not the page's
  assert.equal(withWords({ title: 'x' }, { 'hello.title': 'y' }, '', false).title, 'x')
})

test('an items setting is the goods\' numbers in order', () => {
  assert.deepEqual(idList([3, '1', 0, -2, 'x', 2.5]), [3, 1])
  assert.deepEqual(idList(undefined), [])
  assert.deepEqual(idList('3'), [])
})

// review 21f1e0c F15-22: the tier a store's page names gives money
import { bestTier } from '../src/themes/sdk/blocks.ts'
test('the top-up tier named on the page is one that gives money', () => {
  // 500 gives 50 (10%), 1,000 gives 200 (20%): the second
  assert.deepEqual(bestTier([{ pay: 50000, bonus: 5000 }, { pay: 100000, bonus: 20000 }]), { pay: 100000, bonus: 20000 })
  // the better one is used up for this customer: the other
  assert.deepEqual(bestTier([{ pay: 50000, bonus: 5000 }, { pay: 100000, bonus: 20000, closed: 'first_only' }]), { pay: 50000, bonus: 5000 })
  // coupons only: no tier to name ("充 ₱500 送 ₱0" was said)
  assert.equal(bestTier([{ pay: 50000, bonus: 0 }, { pay: 100000, bonus: 0 }]), null)
  // the one that gave money is used up, the one left gives a coupon
  assert.equal(bestTier([{ pay: 50000, bonus: 0 }, { pay: 100000, bonus: 20000, closed: 'quota' }]), null)
  assert.equal(bestTier([]), null)
  assert.equal(bestTier(null), null)
})
