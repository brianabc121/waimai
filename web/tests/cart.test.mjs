// Run with: node --test tests/cart.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'

const store = new Map()
globalThis.localStorage = {
  getItem: k => store.has(k) ? store.get(k) : null,
  setItem: (k, v) => { store.set(k, String(v)) },
  removeItem: k => { store.delete(k) },
}
const { addLine, cart, moveCart, useCart } = await import('../src/cart.ts')
const tick = () => new Promise(r => setTimeout(r))

test('an add-on that became a new order joins the store\'s cart once', async () => {
  useCart('shop')
  addLine({ id: 1 }, [], 1, '')
  await tick()
  useCart('shop#add:abc')
  addLine({ id: 1 }, [], 2, '')
  addLine({ id: 2 }, [5], 1, '')
  await tick()
  assert.ok(store.has('cart:shop#add:abc'))

  moveCart('shop')
  await tick()
  assert.equal(cart.slug, 'shop')
  assert.deepEqual(cart.lines.map(l => [l.item_id, l.qty]), [[1, 3], [2, 1]]) // review 58fcf7d L26: not two lines of dish 1
  assert.ok(!store.has('cart:shop#add:abc'), 'the add-on cart is forgotten')
  assert.equal(JSON.parse(store.get('cart:shop')).lines.length, 2)
  useCart('shop#add:abc')
  assert.equal(cart.lines.length, 0)
})
