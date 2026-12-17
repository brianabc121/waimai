// The developers' page (docs/OPEN_API_DESIGN.md §6.9): the endpoints made
// from openapi.json, the examples in five languages, the webhook signature
// samples (run for real here) and the Postman collection.
import { test } from 'node:test'
import assert from 'node:assert/strict'
import crypto from 'node:crypto'
import { execFileSync } from 'node:child_process'
import { mkdtempSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { exampleOf, opID, opsOf, postman, pyLiteral, sample, urlOf, verifySample, LANGS } from '../src/views/developers/devCode.ts'

const accept = {
  summary: 'Accept a pending order', tags: ['orders'], 'x-hippo-limit': 'write', 'x-hippo-permissions': ['order.handle'],
  parameters: [{ name: 'order', in: 'path', required: true }, { name: 'Idempotency-Key', in: 'header', required: true }],
  requestBody: { content: { 'application/json': { schema: { type: 'object', properties: { version: { type: 'integer' }, note: { type: 'string' } } } } } },
}
const spec = {
  info: { description: 'test' },
  paths: {
    '/stores': { get: { summary: 'The stores', tags: ['stores'], 'x-hippo-limit': 'read', 'x-hippo-permissions': [], parameters: [] } },
    '/orders/{order}/accept': { post: accept },
    '/orders/{order}': { get: { summary: 'One order', tags: ['orders'], parameters: [{ name: 'order', in: 'path', required: true }] } },
    '/stores/{store}/orders/{order}/refund': { post: { summary: "It's money", tags: ['money'], 'x-hippo-money': true,
      parameters: [{ name: 'store', in: 'path', required: true }, { name: 'order', in: 'path', required: true }, { name: 'Idempotency-Key', in: 'header', required: true }],
      requestBody: { content: { 'application/json': { schema: { type: 'object', properties: { reason: { type: 'string', example: "the customer's mistake" } } } } } } } },
  },
}
const plat = {
  paths: {
    '/oauth/token': { post: { summary: 'token', security: [], 'x-hippo-limit': 'token',
      requestBody: { content: { 'application/json': { schema: { type: 'object', properties: { client_id: { type: 'string' }, client_secret: { type: 'string' } } } } } } } },
    '/orders/{no}': { get: { summary: 'one', parameters: [{ name: 'no', in: 'path', required: true }] } },
    '/bindings/{shop}': { delete: { summary: 'off', parameters: [{ name: 'shop', in: 'path', required: true }] } },
  },
}

test('the endpoints: by tag, path and method; a route that signs in with nothing', () => {
  const ops = opsOf(spec)
  assert.deepEqual(ops.map(o => o.method + ' ' + o.path), [
    'POST /stores/{store}/orders/{order}/refund', 'GET /orders/{order}', 'POST /orders/{order}/accept', 'GET /stores'])
  const a = ops[2]
  assert.equal(a.tag, 'orders'); assert.deepEqual(a.perms, ['order.handle']); assert.equal(a.limit, 'write')
  assert.equal(a.money, false); assert.equal(ops[0].money, true); assert.equal(a.open, false)
  assert.equal(opsOf(plat).find(o => o.path === '/oauth/token').open, true)
  assert.equal(opID(a), 'op-post-orders-order-accept')
  assert.equal(urlOf('https://x.test/open/v1/', '/stores/{store}/orders/{order}'), 'https://x.test/open/v1/stores/1001/orders/20261215123541482912')
  assert.equal(urlOf('https://x.test/platform/v1', '/bindings/{shop}'), 'https://x.test/platform/v1/bindings/SHOP-1')
  assert.deepEqual(opsOf({}), [])
})

test('a body the schema takes', () => {
  const line = { type: 'object', required: ['ref', 'qty'], properties: {
    ref: { type: 'string' }, qty: { type: 'integer', minimum: 1 }, price: { type: 'integer' },
    pickup: { type: 'string', enum: ['platform_rider', 'customer'] }, at: { type: 'string', format: 'date-time' },
    n: { type: ['integer', 'null'] }, ok: { type: 'boolean' }, q: { type: 'integer', default: 2 } } }
  assert.deepEqual(exampleOf({ type: 'object', properties: { items: { type: 'array', items: line } } }), {
    items: [{ ref: '<ref>', qty: 1, price: 1, pickup: 'platform_rider', at: '2026-01-31T12:00:00Z', n: 1, ok: false, q: 2 }] })
  assert.equal(exampleOf(null), null)
  assert.deepEqual(exampleOf({ type: 'object' }), {})
  assert.equal(pyLiteral({ a: [1, true, null], b: 'x"y' }), '{\n    "a": [\n        1,\n        True,\n        None\n    ],\n    "b": "x\\"y"\n}')
  assert.equal(pyLiteral([]), '[]')
})

test('the examples: the key, a new Idempotency-Key for a write, the body', () => {
  const [refund, , acc, stores] = opsOf(spec)
  for (const l of LANGS) {
    const read = sample(l, stores, 'https://x.test/open/v1')
    assert.match(read, /https:\/\/x\.test\/open\/v1\/stores/, l)
    assert.match(read, /HIPPO_KEY/, l)
    assert.doesNotMatch(read, /Idempotency-Key/, l)
    const write = sample(l, acc, 'https://x.test/open/v1')
    assert.match(write, /Idempotency-Key/, l)
    assert.match(write, /POST/i, l)
    assert.match(write, /version/, l)
    const token = sample(l, opsOf(plat).find(o => o.path === '/oauth/token'), 'https://x.test/platform/v1', 'HIPPO_TOKEN')
    assert.match(token, /client_secret/, l)
    assert.doesNotMatch(token, /Authorization/, l)
  }
  // a key made once for the operation, sent again on a retry
  assert.match(sample('curl', acc, 'https://x.test/open/v1'), /^IDEM_KEY=\$\(uuidgen\).*\ncurl -X POST [^\n]+ \\\n {2}-H "Authorization: Bearer \$HIPPO_KEY" \\\n {2}-H "Idempotency-Key: \$IDEM_KEY"/)
  assert.match(sample('go', acc, 'https://x.test/open/v1'), /key := uuid\.NewString\(\)/)
  // a quote in the body is kept whole in the shell and in PHP
  const curl = sample('curl', refund, 'https://x.test/open/v1')
  assert.ok(curl.includes(`-d '{"reason":"the customer'\\''s mistake"}'`), curl)
  assert.ok(sample('php', refund, 'https://x.test/open/v1').includes(`'{"reason":"the customer\\'s mistake"}'`))
  assert.match(sample('python', refund, 'https://x.test/open/v1'), /json=\{\n {4}"reason": "the customer's mistake"\n\}/)
})

// a message signed as Standard Webhooks, as the server signs it
function signed() {
  const key = crypto.randomBytes(24)
  const secret = 'whsec_' + key.toString('base64')
  const id = 'msg_1', ts = String(Math.floor(Date.now() / 1000))
  const raw = JSON.stringify({ id: 'evt_1', type: 'order.created', data: { object_id: '9' } })
  const sig = crypto.createHmac('sha256', key).update(`${id}.${ts}.${raw}`).digest('base64')
  return { secret, raw, headers: { 'webhook-id': id, 'webhook-timestamp': ts, 'webhook-signature': `v1,${crypto.randomBytes(32).toString('base64')} v1,${sig}` } }
}

test('the JavaScript signature check takes a good message and refuses a changed one', async () => {
  const code = verifySample('js').replace("import crypto from 'node:crypto'", '').replace('export function', 'function')
  const verify = new Function('crypto', 'Buffer', code + '\nreturn verify')(crypto, Buffer)
  const m = signed()
  assert.equal(verify(m.raw, m.headers, m.secret), true)
  assert.equal(verify(m.raw + ' ', m.headers, m.secret), false)
  assert.equal(verify(m.raw, { ...m.headers, 'webhook-timestamp': String(Number(m.headers['webhook-timestamp']) - 600) }, m.secret), false)
})

test('the Python signature check too', t => {
  let py = 'python3'
  try { execFileSync(py, ['--version']) } catch { t.skip('no python3'); return }
  const m = signed()
  const dir = mkdtempSync(join(tmpdir(), 'dv-'))
  writeFileSync(join(dir, 'check.py'), verifySample('python') + `
import json, sys
m = json.loads(sys.argv[1])
print(verify(m["raw"].encode(), m["headers"], m["secret"]), verify((m["raw"] + " ").encode(), m["headers"], m["secret"]))
`)
  assert.equal(execFileSync(py, ['-I', join(dir, 'check.py'), JSON.stringify(m)]).toString().trim(), 'True False')
})

test('every language has a signature check', () => {
  for (const l of LANGS) assert.ok(verifySample(l).length > 50, l)
  assert.match(verifySample('go'), /hmac\.Equal/)
  assert.match(verifySample('php'), /hash_equals/)
})

test('the Postman collection: a folder a tag, the key, new keys for writes, the token saved', () => {
  const c = postman(spec, 'Open', 'https://x.test/open/v1/')
  assert.equal(c.info.schema, 'https://schema.getpostman.com/json/collection/v2.1.0/collection.json')
  assert.deepEqual(c.variable, [{ key: 'baseUrl', value: 'https://x.test/open/v1' }, { key: 'token', value: '' }])
  assert.equal(c.auth.bearer[0].value, '{{token}}')
  assert.deepEqual(c.item.map(f => f.name), ['money', 'orders', 'stores'])
  const acc = c.item[1].item.find(i => i.name === 'POST /orders/{order}/accept')
  assert.deepEqual(acc.request.url.path, ['orders', ':order', 'accept'])
  assert.deepEqual(acc.request.url.variable, [{ key: 'order', value: '20261215123541482912' }])
  assert.deepEqual(acc.request.header, [{ key: 'Idempotency-Key', value: '{{$guid}}' }, { key: 'Content-Type', value: 'application/json' }])
  assert.deepEqual(JSON.parse(acc.request.body.raw), { version: 1, note: '<note>' })

  const p = postman(plat, 'Platform', 'https://x.test/platform/v1', 'POST /oauth/token')
  // no tags: the requests sit at the top
  const tok = p.item.find(i => i.name === 'POST /oauth/token')
  assert.deepEqual(tok.request.auth, { type: 'noauth' })
  assert.match(tok.event[0].script.exec[0], /collectionVariables\.set\('token'/)
  assert.equal(p.item.find(i => i.name === 'DELETE /bindings/{shop}').request.body, undefined)
})
