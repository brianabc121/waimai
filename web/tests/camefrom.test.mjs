// Run with: node --test tests/camefrom.test.mjs
// Where a visit came from (docs/SEO_DESIGN.md §14).
import test from 'node:test'
import assert from 'node:assert/strict'
import { aiFrom, cameFromNow } from '../src/cameFrom.ts'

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

// AI assistants (docs/GEO_DESIGN.md §5.1): before the search engines, so
// that Gemini on google.com is no search; Google's AI answers stay search.
test('AI assistants', () => {
  for (const [s, r, ai] of [
    ['?utm_source=chatgpt.com', '', 'chatgpt'],
    ['?utm_source=chatgpt.com&utm_medium=organic', '', 'chatgpt'],
    ['', 'https://chatgpt.com/', 'chatgpt'],
    ['', 'https://chat.openai.com/c/1', 'chatgpt'],
    ['', 'https://www.perplexity.ai/search?q=x', 'perplexity'],
    ['?utm_source=perplexity', '', 'perplexity'],
    ['', 'https://gemini.google.com/app', 'gemini'],
    ['', 'https://copilot.microsoft.com/', 'copilot'],
    ['', 'https://claude.ai/', 'claude'],
    ['', 'https://chat.deepseek.com/', 'deepseek'],
    ['', 'https://www.doubao.com/chat/', 'doubao'],
    ['', 'https://yuanbao.tencent.com/', 'yuanbao'],
    ['', 'https://kimi.moonshot.cn/', 'kimi'],
    ['', 'https://grok.com/', 'other_ai'],
  ]) {
    assert.equal(cameFromNow(s, r, here), 'ai', s + r)
    assert.equal(aiFrom(s, r), ai, s + r)
  }
  assert.equal(cameFromNow('', 'https://www.google.com/', here), 'search')
  assert.equal(aiFrom('', 'https://www.google.com/'), '')
  assert.equal(aiFrom('', 'https://notchatgpt.com/'), '')
  assert.equal(cameFromNow('', 'https://notchatgpt.com/', here), 'direct')
  // the store's Google Business Profile link stays its own
  assert.equal(cameFromNow('?utm_source=chatgpt.com&utm_medium=gbp', 'https://chatgpt.com/', here), 'gbp')
  assert.equal(aiFrom('?utm_medium=gbp', 'https://chatgpt.com/'), '')
})
