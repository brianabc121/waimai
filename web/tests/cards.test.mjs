// Run with: node --test tests/cards.test.mjs
// Card messages carry kinds and numbers only (docs/CARD_MESSAGE_DESIGN.md §13.1),
// and "copy card" never puts an order's own address on the clipboard (§6.6.2).
import test from 'node:test'
import assert from 'node:assert/strict'
import { CARD_MAX, cardKey, clipLinkFor, readRefs } from '../src/cardRefs.ts'

test('readRefs keeps known kinds with numbers, each once, six at most', () => {
  const raw = [
    { k: 'item', id: 12, b: 3, p: 999, name: 'cheap' }, { k: 'item', id: 12, b: 3 }, { k: 'item', id: 12 },
    { k: 'promo', id: 5, b: 7 }, { k: 'nope', id: 1 }, { k: 'coupon', id: -4 }, { k: 'coupon', id: 'x' }, null,
    { k: 'store', id: 2, b: 9 }, { k: 'tier', id: 8 }, { k: 'mycoupon', id: 881 }, { k: 'order', id: 31 }, { k: 'coupon', id: 6 },
  ]
  const got = readRefs(raw)
  assert.equal(got.length, CARD_MAX)
  assert.deepEqual(got[0], { k: 'item', id: 12, b: 3 }) // no price from the sender
  assert.deepEqual(got[1], { k: 'item', id: 12 }) // another brand is another card
  assert.deepEqual(got[2], { k: 'promo', id: 5 }) // a brand only for products and stores
  assert.deepEqual(got[3], { k: 'store', id: 2, b: 9 })
  assert.deepEqual(readRefs('[{"k":"item","id":1}]'), [])
  assert.deepEqual(readRefs([{ k: 'item', id: 1 }, { k: 'item', id: 2 }], 1), [{ k: 'item', id: 1 }])
  assert.equal(cardKey({ k: 'item', id: 12 }), cardKey({ k: 'item', id: 12, b: 0 }))
  // an order card goes by its order number only, never by our running number (docs/ORDER_NO_DESIGN.md §5.2)
  assert.deepEqual(readRefs([{ k: 'order', id: 31 }, { k: 'order', id: 31, n: '20261215123541482912' }, { k: 'order', n: '2026' }]),
    [{ k: 'order', id: 0, n: '20261215123541482912' }])
})

test('the copied link of an order is its number, never the order page', () => {
  const at = { store: '/mall/s/yipinxiang', offers: '/mall/s/yipinxiang/offers' }
  const o = 'https://order.example.com'
  const order = clipLinkFor(o, { k: 'order', id: 0, n: '20261215123541482912' }, at)
  assert.equal(order, 'https://order.example.com/orders?no=20261215123541482912')
  assert.ok(!order.includes('/o/'))
  assert.equal(clipLinkFor(o, { k: 'item', id: 12, b: 3 }, at), 'https://order.example.com/mall/s/yipinxiang?item=12')
  assert.equal(clipLinkFor(o, { k: 'coupon', id: 5 }, at), 'https://order.example.com/mall/s/yipinxiang/offers?coupon=5')
  assert.equal(clipLinkFor(o, { k: 'mycoupon', id: 881 }, at), 'https://order.example.com/me/coupons?c=881')
  // on the store's own site the link stays on it
  assert.equal(clipLinkFor('https://yipinxiang.example.com', { k: 'item', id: 12 }, { store: '/', offers: '/offers' }), 'https://yipinxiang.example.com/?item=12')
})

test('a listing and a job are their pages, with no brand', () => {
  const at = { store: '/mall/s/yipinxiang', offers: '/mall/s/yipinxiang/offers' }
  const o = 'https://order.example.com'
  assert.equal(clipLinkFor(o, { k: 'listing', id: 44 }, at), 'https://order.example.com/market/44')
  assert.equal(clipLinkFor(o, { k: 'job', id: 7 }, at), 'https://order.example.com/jobs/7')
  assert.deepEqual(readRefs([{ k: 'listing', id: 44, b: 3 }, { k: 'job', id: 7 }]), [{ k: 'listing', id: 44 }, { k: 'job', id: 7 }])
})

test('a booking card keeps its day, or its day and time, and nothing else does', () => {
  const got = readRefs([
    { k: 'svc', id: 3, b: 2, d: '2026-12-05 14:00' },
    { k: 'svc', id: 3, b: 2, d: '2026-12-06' },
    { k: 'svc', id: 4, d: 'tomorrow' },
    { k: 'item', id: 1, d: '2026-12-05' },
  ])
  assert.deepEqual(got, [
    { k: 'svc', id: 3, b: 2, d: '2026-12-05 14:00' },
    { k: 'svc', id: 3, b: 2, d: '2026-12-06' },
    { k: 'svc', id: 4 },
    { k: 'item', id: 1 },
  ])
  assert.notEqual(cardKey(got[0]), cardKey(got[1]))
  assert.equal(cardKey({ k: 'svc', id: 3, b: 2 }), 'svc:3:2')
})

test('a meetup card keeps the code of its link, and links to its page (docs/MEETUP_DESIGN.md HZ33)', () => {
  const got = readRefs([{ k: 'meetup', id: 9, n: 'AB12CD34', b: 3 }, { k: 'meetup', id: 10, n: 'ab12cd34' }, { k: 'meetup', id: 11, n: 'AB12CD3' }])
  assert.deepEqual(got, [{ k: 'meetup', id: 9, n: 'AB12CD34' }, { k: 'meetup', id: 10 }, { k: 'meetup', id: 11 }])
  const at = { store: '/mall/s/yipinxiang', offers: '/mall/s/yipinxiang/offers' }
  assert.equal(clipLinkFor('https://order.example.com', got[0], at), 'https://order.example.com/events/AB12CD34')
  assert.equal(clipLinkFor('https://order.example.com', got[1], at), 'https://order.example.com/events')
})

test('a home card keeps the code of its page, and links to it (docs/HOMES_DESIGN.md FY18)', () => {
  const got = readRefs([{ k: 'house', id: 31, n: 'H7K2M9QA', b: 4 }, { k: 'house', id: 32, n: 'h7k2m9qa' }])
  assert.deepEqual(got, [{ k: 'house', id: 31, n: 'H7K2M9QA' }, { k: 'house', id: 32 }])
  const at = { store: '/mall/s/x', offers: '/offers/x' }
  assert.equal(clipLinkFor('https://order.example.com', got[0], at), 'https://order.example.com/homes/H7K2M9QA')
  assert.equal(clipLinkFor('https://order.example.com', got[1], at), 'https://order.example.com/homes')
})
