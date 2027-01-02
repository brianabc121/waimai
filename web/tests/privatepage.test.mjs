// Run with: node --test tests/privatepage.test.mjs
// The pages search engines keep out of are written down three times: the
// page's own list (src/privatePage.ts), the server's (internal/app/seo.go)
// and Nginx's (deploy/nginx.conf). They were not the same (review bea0966
// F11b+F12-3): here the three are asked
// about the same addresses.
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { isPrivatePage } from '../src/privatePage.ts'

const file = p => readFileSync(new URL('../../' + p, import.meta.url), 'utf8')
const go = new RegExp(/var privatePage = regexp\.MustCompile\(`([^`]+)`\)/.exec(file('internal/app/seo.go'))[1])
const nginx = [...file('deploy/nginx.conf').matchAll(/^\s*"~(\^\(\/\(zh-Hant[^"]+)"\s+"noindex, nofollow";/gm)].map(m => new RegExp(m[1]))

const PRIVATE = ['/merchant', '/merchant/orders', '/admin/stores', '/kitchen', '/work', '/login', '/signup', '/me', '/me/orders', '/messages/s/ab',
  '/orders', '/checkout', '/o/tok', '/t/tok', '/q/ab', '/g/tok', '/groups/4', '/ticket/x', '/go/x', '/group-orders/7', '/pay/abcd2345abcd2345', '/s/ab/checkout',
  '/mall/s/ab/checkout', '/market/new', '/market/12/edit', '/plaza/write', '/plaza/edit/4', '/plaza/following', '/events/new', '/events/ABCD2345/edit',
  '/events/ABCD2345/manage', '/homes/new', '/homes/wanted', '/homes/ABCD2345/edit', '/u/9/follows', '/news/preview/tok', '/directory/new',
  '/directory/search', '/directory/ABCD2345/edit']
const PUBLIC = ['/', '/mall/s/ab', '/s/ab', '/market', '/market/12', '/plaza', '/plaza/42', '/plaza/ph/makati', '/events', '/events/ABCD2345', '/homes',
  '/homes/ph', '/homes/ABCD2345', '/u/9', '/news', '/news/12', '/directory', '/directory/ph', '/directory/ABCD2345', '/rates', '/jobs', '/menu', '/ordering',
  '/meals', '/offers', '/payments']

test('the three lists are read', () => {
  assert.ok(nginx.length >= 8, `${nginx.length} lines of nginx.conf`)
  assert.ok(go.source.length > 100)
})
for (const [name, says] of [['the page', isPrivatePage], ['the server', p => go.test(p)], ['Nginx', p => nginx.some(r => r.test(p))]]) {
  test(`${name}: kept out, and let in`, () => {
    for (const p of PRIVATE) assert.ok(says(p), `${name} lets ${p} be listed`)
    for (const p of PUBLIC) assert.ok(!says(p), `${name} keeps ${p} out`)
  })
}
