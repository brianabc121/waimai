// Run with: node --test tests/sitehosts.test.mjs
// Which addresses the website (site/) takes for a stand-in: built with one it
// says so and keeps out of search engines, and the check after the build
// lets it be (site/src/standInHosts.mjs; review bea0966 X1-2).
import test from 'node:test'
import assert from 'node:assert/strict'
import { madeUpHost, standInHost } from '../../site/src/standInHosts.mjs'

test('nobody’s own website', () => {
  for (const h of ['localhost', 'site.localhost', '127.0.0.1', '10.0.0.5', '[::1]', 'example.com', 'www.example.com', 'order.example.net', 'waimai.test',
    'x.example', 'x.invalid', 'printer.local', 'waimai', 'Example.COM', 'example.com.']) assert.ok(standInHost(h), h)
})
test('real ones', () => {
  for (const h of ['hippo.ph', 'www.hippo-order.com', 'myexample.com', 'example.com.ph', 'test.hippo.ph', 'xn--fiq228c.com'])
    assert.ok(!standInHost(h), h)
})
test('example.com and its like alone are made up', () => {
  assert.ok(madeUpHost('order.example.com'))
  assert.ok(madeUpHost('order.example.com.')) // review 1184f67 X1-5
  assert.ok(!madeUpHost('example.com.ph.'))
  assert.ok(!madeUpHost('localhost') && !madeUpHost('myexample.com'))
})
