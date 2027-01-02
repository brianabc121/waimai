// Run with: node --test tests/ownsite.test.mjs
// Which addresses a store's own page sends to the platform (src/platformPaths.ts).
import test from 'node:test'
import assert from 'node:assert/strict'
import { platformPage } from '../src/platformPaths.ts'

test('the platform’s channels are the platform’s', () => {
  for (const p of ['/mall', '/mall/s/ab', '/s/ab', '/plaza', '/plaza/42', '/news', '/news/12', '/events', '/events/new', '/events/ph/makati', '/u/9',
    '/me/wallet', '/me/homes', '/me/directory/ABCD2345']) assert.ok(platformPage(p), p)
})
// review bea0966 F06…F11a-8: on a store's own page they were taken for
// pages of its own and showed the whole platform's under its name
test('so are the directory, the homes and the rates', () => {
  for (const p of ['/directory', '/directory/', '/directory/ph/makati', '/directory/search', '/directory/new', '/homes', '/homes/ph', '/homes/wanted',
    '/homes/new', '/homes/buildings/7', '/rates', '/rates/cny-php']) assert.ok(platformPage(p), p)
})
// review 1184f67 F33-3: every forwarder's prices on one store's page, each link of them back to its home
test('so are the forwarders and the jobs a person posts', () => {
  for (const p of ['/ship', '/services', '/ship/ph', '/me/hiring', '/me/hiring/12']) assert.ok(platformPage(p), p)
  for (const p of ['/me/parcels', '/me/parcels/ab', '/me/jobs', '/me/viewings', '/shipping']) assert.ok(!platformPage(p), p)
})
test('an event, an entry or a home by itself opens where it is', () => {
  for (const p of ['/events/ABCD2345', '/directory/ABCD2345', '/directory/ABCD2345/', '/homes/ABCD2345', '/', '/offers', '/o/tok', '/me/orders', '/messages'])
    assert.ok(!platformPage(p), p)
})
