import assert from 'node:assert/strict'
import test from 'node:test'
import { smallOf, vSmall } from '../src/pics.ts'

const here = '/api/v1/images/0123456789abcdef01234567'
const cdn = 'https://img.example.com/p/0123456789abcdef0123456789abcdef'

test('the address of the small copy', () => {
  assert.equal(smallOf(here), here + '/s')
  assert.equal(smallOf('https://order.example.com' + here), 'https://order.example.com' + here + '/s')
  assert.equal(smallOf(cdn + '.jpg'), cdn + '-s.jpg')
  assert.equal(smallOf(here, 'm'), here + '/m')
  assert.equal(smallOf(cdn + '.jpg', 'm'), cdn + '-m.jpg')
  // a picture of a conversation has one small copy (docs/IM_PERF_DESIGN.md LT12)
  for (const kind of ['chat-images', 'group-images', 'rider-media']) {
    const own = `/api/v1/${kind}/0123456789abcdef01234567`
    assert.equal(smallOf(own), own + '?small=1')
    assert.equal(smallOf(own, 'm'), own + '?small=1')
    assert.equal(smallOf(own + '?small=1'), '')
  }
  for (const other of ['', null, undefined, here + '/s', here + '?x=1', cdn + '-s.jpg', cdn + '.png', 'https://other.example.com/a.jpg',
    '/api/v1/people/ann/avatar', '/api/v1/media/0123456789abcdef', '/api/v1/chat-media/0123456789abcdef01234567/poster', 'blob:x', 'data:image/png;base64,aa']) {
    assert.equal(smallOf(other), '', String(other))
  }
})

test('v-small on a picture, on another, and off', () => {
  const at = {}
  const el = {
    set sizes(v) { at.sizes = v }, set srcset(v) { at.srcset = v },
    hasAttribute: n => n in at, removeAttribute: n => { delete at[n] },
  }
  const node = src => ({ props: { src } })
  vSmall.created(el, { value: 84, modifiers: {} }, node(here))
  assert.deepEqual(at, { sizes: '84px', srcset: `${here}/s 320w, ${here}/m 480w` })
  // another picture, one with no small copy, and back
  vSmall.beforeUpdate(el, { modifiers: {}, value: 84, oldValue: 84 }, node(cdn + '.jpg'), node(here))
  assert.equal(at.srcset, `${cdn}-s.jpg 320w, ${cdn}-m.jpg 480w`)
  // shown wide, the picture itself is offered too
  vSmall.beforeUpdate(el, { modifiers: {}, value: 340, oldValue: 84 }, node(cdn + '.jpg'), node(cdn + '.jpg'))
  assert.equal(at.srcset, `${cdn}-s.jpg 320w, ${cdn}-m.jpg 480w, ${cdn}.jpg 800w`)
  vSmall.beforeUpdate(el, { modifiers: {}, value: 84, oldValue: 340 }, node(cdn + '.jpg'), node(cdn + '.jpg'))
  // a conversation's: its one copy, and once sent, not the browser's own of before
  const own = '/api/v1/group-images/0123456789abcdef01234567', asis = { asis: true }
  vSmall.beforeUpdate(el, { modifiers: {}, value: 130, oldValue: 130 }, node(own), node('blob:x'))
  assert.deepEqual(at, { sizes: '130px', srcset: own + '?small=1 480w' })
  vSmall.beforeUpdate(el, { modifiers: asis }, node('blob:x'), node(own))
  assert.deepEqual(at, {})
  // in a bubble, at the size it has
  vSmall.beforeUpdate(el, { modifiers: asis }, node(own), node('blob:x'))
  assert.deepEqual(at, { srcset: own + '?small=1 1x' })
  vSmall.beforeUpdate(el, { modifiers: asis }, node(cdn + '.jpg'), node(own))
  assert.deepEqual(at, { srcset: cdn + '-m.jpg 1x' })
  vSmall.beforeUpdate(el, { modifiers: {}, value: 84, oldValue: 84 }, node('/x.jpg'), node(cdn + '.jpg'))
  assert.deepEqual(at, {})
  vSmall.beforeUpdate(el, { modifiers: {}, value: undefined, oldValue: 84 }, node(here), node('/x.jpg'))
  assert.deepEqual(at, {})
})
