// Run with: node --test tests/camefrom.test.mjs
// Where a visit came from (docs/SEO_DESIGN.md §14).
import test from 'node:test'
import assert from 'node:assert/strict'
import { cameFromNow } from '../src/cameFrom.ts'

const here = 'order.example.com'

test('the Google Business Profile link says gbp', () => {
  assert.equal(cameFromNow('?utm_source=google&utm_medium=gbp', 'https://www.google.com/', here), 'gbp')
  assert.equal(cameFromNow('', 'https://maps.google.com/', here), 'gbp')
})

test('search engines', () => {
  for (const r of ['https://www.google.com/', 'https://www.google.com.ph/', 'https://www.bing.com/search?q=x', 'https://duckduckgo.com/',
    'android-app://com.google.android.googlequicksearchbox/', 'https://search.yahoo.co.jp/']) {
    assert.equal(cameFromNow('', r, here), 'search', r)
  }
})

test('social networks and chat apps', () => {
  for (const r of ['https://m.facebook.com/', 'https://l.instagram.com/', 'https://www.tiktok.com/', 'https://t.co/abc', 'https://line.me/']) {
    assert.equal(cameFromNow('', r, here), 'social', r)
  }
  assert.equal(cameFromNow('?utm_source=facebook', '', here), 'social')
})

test('straight here, from this site or another', () => {
  assert.equal(cameFromNow('', '', here), 'direct')
  assert.equal(cameFromNow('', 'https://order.example.com/mall', here), 'direct')
  assert.equal(cameFromNow('', 'https://someblog.example.net/', here), 'direct')
})
