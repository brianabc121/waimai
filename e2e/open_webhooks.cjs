// The open API's webhooks, batch 3 (docs/OPEN_API_DESIGN.md §6.8, §9.2,
// mockup 04), in a real browser, at a merchant of its own, with a receiver
// on this machine (the API runs with WEBHOOK_LOCAL=true):
//  - the owner's 设置 › 开放接口 › Webhook: an address for the goods' events,
//    the signing secret shown once with how to check it; 测试 gets through,
//    signed with that secret (Standard Webhooks);
//  - an item sold out: the message comes, signed, the item as the API reads
//    it; 记录 lists it, its detail shows the try and the message as it goes;
//    立刻重发 sends it again with the same webhook-id;
//  - a second address that answers 503: 重试中 with how long until it is
//    turned off, the try and the next one waiting;
//  - the platform's 开放平台 › 调用监控 › Webhook: the merchant's addresses,
//    the failing one first; its deliveries, the message, 替商家重发;
//  - 停用 and 重新启用 with the password; 换密钥 signs with both secrets;
//    deleted, nothing more is sent.
// Usage: BASE_URL=http://localhost:8080 node e2e/open_webhooks.cjs   (API with WEBHOOK_LOCAL=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const http = require('node:http')
const crypto = require('node:crypto')

;(async () => {
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const SOFT = process.env.SOFT === '1'
const failed = []
let parts = 0
const part = async (name, fn) => {
  parts++
  try { await fn() } catch (e) {
    if (!SOFT) throw e
    failed.push(name)
    console.log(`✗ ${name}: ${String(e.message).split('\n')[0]}`)
  }
}

// ---- the receiver: /ok answers 204, /fail 503 ----
const got = []
const receiver = http.createServer((req, res) => {
  const chunks = []
  req.on('data', c => chunks.push(c))
  req.on('end', () => {
    const raw = Buffer.concat(chunks).toString('utf8')
    got.push({ path: req.url, headers: req.headers, raw, body: JSON.parse(raw || 'null') })
    res.writeHead(req.url.startsWith('/fail') ? 503 : 204, { 'Content-Type': 'text/plain' })
    res.end(req.url.startsWith('/fail') ? 'down for a while' : '')
  })
})
await new Promise(r => receiver.listen(0, '127.0.0.1', r))
const HOOK = `http://127.0.0.1:${receiver.address().port}`
const take = (path) => { const out = got.filter(g => g.path === path); for (const g of out) got.splice(got.indexOf(g), 1); return out }
// a message as Standard Webhooks signs it: v1,base64(HMAC-SHA256(key, id.ts.body)), one per secret
function signedBy(g, secret) {
  const key = Buffer.from(secret.replace(/^whsec_/, ''), 'base64')
  const want = crypto.createHmac('sha256', key).update(`${g.headers['webhook-id']}.${g.headers['webhook-timestamp']}.${g.raw}`).digest('base64')
  return String(g.headers['webhook-signature']).split(' ').includes('v1,' + want)
}

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  if (SOFT) page.setDefaultTimeout(8000)
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|ERR_/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user) {
  await page.goto(BASE + '/login')
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().endsWith('/auth/login'))
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 5) break
    await page.waitForTimeout(7000)
  }
  await page.waitForURL(u => !/\/login/.test(u.pathname))
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json' },
    body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const until = async (what, fn, ms = 15000) => {
  const end = Date.now() + ms
  for (;;) {
    const v = await fn()
    if (v) return v
    if (Date.now() > end) throw new Error('waited for ' + what)
    await new Promise(r => setTimeout(r, 250))
  }
}

const tag = String(Date.now()).slice(-5)
const OWNER = `e2ewh${tag}`

// ---- a merchant of its own, its owner signed in with two steps ----
const admin = await open({ width: 1440, height: 900 })
await admin.goto(BASE + '/admin/login')
const first = must(await api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
must(await api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E Webhook ${tag}`, branch_name: '总店', slug: `e2ewh-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '老板' } }), 'the merchant')
const bid = m.branch_id
const B = `/merchant/branches/${bid}`

const desk = await open({ width: 1440, height: 900 })
await login(desk, OWNER)
must(await api(desk, 'POST', `${B}/features/open_api`, { on: true }), '商家 API on')
await desk.goto(BASE + '/merchant/open-api')
await desk.click(tid('oa-two-step-open'))
await desk.click(tid('two-step-start'))
await until('the code', async () => (await desk.inputValue(tid('two-step-code'))).length === 6)
await desk.fill(tid('two-step-password'), 'demo1234')
await desk.click(tid('two-step-save'))
await desk.click(tid('backup-codes-done'))
await desk.locator('.drawer-mask').click({ position: { x: 5, y: 5 } })
await desk.locator(tid('oa-two-step')).waitFor({ state: 'detached' })
const cat = must(await api(desk, 'POST', `${B}/categories`, { name: '饮品' }), 'a category')
const item = must(await api(desk, 'POST', `${B}/items`, { category_id: cat.id, name: '柠檬茶', price: 6900, published: true,
  pickup_available: true, delivery_available: true }), 'an item')

let secret = '', wid = 0, failWid = 0, soldOutDelivery = 0

await part('an address for the goods, its secret once; 测试 gets through, signed', async () => {
  await desk.click(tid('oa-tab-webhooks'))
  await desk.locator(`${tid('wh-list')}`).waitFor()
  await desk.click(tid('wh-new'))
  const form = desk.locator(tid('wh-form'))
  await form.locator(tid('wh-f-url')).fill(`${HOOK}/ok`)
  await form.locator(tid('wh-f-note')).fill('ERP 同步')
  await form.locator('[data-group="item"] .wh-grp-h input').check()
  await form.locator('[data-type="store.status_changed"] input').check()
  expect(await form.locator(tid('wh-f-pii')).isChecked(), false, 'customer contacts off by default')
  await shot(desk, 'owh01-new-address')
  await form.locator(tid('wh-f-password')).fill('demo1234')
  await form.locator(tid('wh-f-save')).click()
  await desk.locator(tid('wh-shown')).waitFor()
  secret = await desk.inputValue(tid('wh-secret'))
  if (!/^whsec_[A-Za-z0-9+/=]{32}$/.test(secret)) throw new Error('the secret: ' + secret)
  if (!(await desk.textContent(tid('wh-verify'))).includes('standardwebhooks')) throw new Error('no way to check the signature')
  await shot(desk, 'owh02-secret-once')
  await desk.click(tid('wh-done'))
  const row = desk.locator(`${tid('wh-list')} tr[data-webhook]`).first()
  wid = Number(await row.getAttribute('data-webhook'))
  expect(await row.locator(tid('wh-types')).textContent(), 'item.* · store.status_changed', 'the events, a whole group as item.*')
  if (!(await row.textContent()).includes('whsec_…' + secret.slice(-4))) throw new Error('the hint in the list')
  expect(await desk.locator(tid('wh-secret')).count(), 0, 'the secret after the window closed')
  expect((await desk.textContent(tid('oa-tab-webhooks'))).trim(), 'Webhook 1', 'the tab counts the addresses')
  step('Webhook: an address for item.* and store.status_changed, the secret shown once with how to check it')

  await row.locator(tid('wh-test')).click()
  await until('the test result', async () => /送到了/.test(await desk.textContent(tid('wh-test-result')).catch(() => '')))
  const [g] = take('/ok')
  expect(g?.body?.type, 'webhook.test', 'the test message')
  if (!signedBy(g, secret)) throw new Error('the test message is not signed with the secret')
  step('测试: the message got through (HTTP 204), signed with the secret')
})

await part('an item sold out comes, in 记录 with its try; 立刻重发 sends it again', async () => {
  must(await api(desk, 'PATCH', `${B}/items/${item.id}`, { sold_out: true }), 'sold out')
  const g = await until('item.sold_out', async () => take('/ok').find(x => x.body.type === 'item.sold_out'))
  if (!signedBy(g, secret)) throw new Error('item.sold_out is not signed with the secret')
  const d = g.body.data
  expect(`${d.object_type} ${d.object_id} ${d.object.sold_out}`, `item ${item.id} true`, 'the item as the API reads it')
  expect(g.headers['webhook-id'], g.body.id, 'webhook-id is the event')
  step(`item.sold_out: signed, the item as the API reads it (${g.body.id})`)

  await desk.locator(`tr[data-webhook="${wid}"] ${tid('wh-records')}`).click()
  const rows = desk.locator(`${tid('wh-d-list')} tr[data-delivery]`)
  await until('the delivery', async () => {
    if (await desk.locator(`${tid('wh-d-list')} tr[data-type="item.sold_out"][data-status="ok"]`).count()) return true
    await desk.click(tid('wh-d-refresh'))
    await desk.waitForTimeout(500)
    return false
  })
  const sold = desk.locator(`${tid('wh-d-list')} tr[data-type="item.sold_out"]`)
  soldOutDelivery = Number(await sold.getAttribute('data-delivery'))
  await sold.click()
  const detail = desk.locator(tid('wh-d-detail'))
  await detail.waitFor()
  await until('the try', async () => (await detail.locator(`${tid('wh-attempts')} tr[data-ok="true"]`).count()) === 1)
  const sample = await desk.textContent(tid('wh-sample'))
  if (!sample.includes(`webhook-id: ${g.body.id}`) || !sample.includes('"type": "item.sold_out"') || !sample.includes(`POST ${HOOK}/ok`)) {
    throw new Error('the message as it goes: ' + sample.slice(0, 200))
  }
  await shot(desk, 'owh03-delivery')
  step(`记录: ${await rows.count()} deliveries; the sold-out one with its try (204) and the message as it goes`)

  await desk.click(tid('wh-resend'))
  const again = await until('sent again', async () => take('/ok').find(x => x.body.type === 'item.sold_out'))
  expect(again.headers['webhook-id'], g.body.id, 'the same webhook-id sent again')
  if (!signedBy(again, secret)) throw new Error('sent again, not signed')
  await until('two tries', async () => {
    await detail.locator(tid('wh-attempts')).waitFor()
    if ((await detail.locator(`${tid('wh-attempts')} tr[data-ok="true"]`).count()) === 2) return true
    await sold.click()
    await desk.waitForTimeout(500)
    return false
  })
  step('立刻重发: the same webhook-id again, a second try in the record')
})

await part('an address that answers 503: retrying, the try and the next one waiting', async () => {
  await desk.click(tid('wh-new'))
  const form = desk.locator(tid('wh-form'))
  await form.locator(tid('wh-f-url')).fill(`${HOOK}/fail`)
  await form.locator('[data-type="item.back_in_stock"] input').check()
  await form.locator(tid('wh-f-password')).fill('demo1234')
  await form.locator(tid('wh-f-save')).click()
  await desk.locator(tid('wh-shown')).waitFor()
  await desk.click(tid('wh-done'))
  const row = desk.locator(`${tid('wh-list')} tr[data-webhook]`).nth(1)
  failWid = Number(await row.getAttribute('data-webhook'))
  must(await api(desk, 'PATCH', `${B}/items/${item.id}`, { sold_out: false }), 'back in stock')
  await until('the 503', async () => take('/fail').length === 1)
  take('/ok')
  await until('retrying', async () => {
    await desk.click(tid('oa-tab-keys')); await desk.click(tid('oa-tab-webhooks'))
    await desk.locator(`tr[data-webhook="${failWid}"]`).waitFor()
    return (await desk.locator(`tr[data-webhook="${failWid}"][data-state="retrying"]`).count()) === 1
  })
  const state = await desk.textContent(`tr[data-webhook="${failWid}"] ${tid('wh-state')}`)
  if (!/重试中 · 还剩 2 天 23 小时|重试中 · 还剩 3 天 0 小时/.test(state)) throw new Error('the state: ' + state)
  await desk.locator(`tr[data-webhook="${failWid}"] ${tid('wh-records')}`).click()
  const pending = desk.locator(`${tid('wh-d-list')} tr[data-status="pending"]`)
  await pending.waitFor()
  await pending.click()
  const detail = desk.locator(tid('wh-d-detail'))
  await detail.locator(`${tid('wh-attempts')} tr[data-ok="false"]`).waitFor()
  if (!(await detail.textContent()).includes('等待')) throw new Error('no next try waiting')
  expect(await desk.locator(tid('wh-resend')).isDisabled(), true, '立刻重发 while it waits')
  await shot(desk, 'owh04-retrying')
  step(`503: ${state.trim()}, the try (503) and the next one waiting`)

})

await part('the platform: the merchant\'s addresses, the failing one first; a delivery sent again', async () => {
  await admin.goto(BASE + `/admin/open-api?tab=webhooks&merchant_id=${m.merchant_id}`)
  const rows = admin.locator(`${tid('oaw-list')} tr[data-webhook]`)
  await until('two addresses', async () => (await rows.count()) === 2)
  expect(Number(await rows.first().getAttribute('data-webhook')), failWid, 'the failing one first')
  expect(await rows.first().getAttribute('data-state'), 'failing', 'its state')
  await admin.locator(tid('oaw-cards')).waitFor()
  await shot(admin, 'owh05-platform-list')
  await admin.click(`${tid('oaw-list')} tr[data-webhook="${wid}"]`)
  const drawer = admin.locator(tid('oaw-hook'))
  await drawer.waitFor()
  await drawer.locator(`${tid('oaw-deliveries')} tr[data-delivery="${soldOutDelivery}"]`).click()
  await until('the message', async () => /"type": "item.sold_out"/.test(await drawer.locator(tid('oaw-message')).textContent().catch(() => '')))
  expect(await drawer.locator(`${tid('oaw-attempts')} tr`).count(), 2, 'its two tries')
  await shot(admin, 'owh06-platform-delivery')
  await drawer.locator(tid('oaw-resend')).click()
  await until('sent again for the merchant', async () => take('/ok').some(x => x.body.type === 'item.sold_out'))
  step('开放平台 › Webhook: the failing address first; a delivery\'s tries and message; 替商家重发 sends it')
})

await part('off and on again with the password; a new secret signs with both', async () => {
  await desk.bringToFront()
  await desk.click(`tr[data-webhook="${failWid}"] ${tid('wh-disable')}`)
  await desk.fill(tid('wh-ask-password'), 'demo1234')
  await desk.click(tid('wh-ask-go'))
  await desk.locator(`tr[data-webhook="${failWid}"][data-state="off"]`).waitFor()
  if (!(await desk.textContent(`tr[data-webhook="${failWid}"] ${tid('wh-off-why')}`)).includes('手动停用')) throw new Error('why it is off')
  await desk.click(`tr[data-webhook="${failWid}"] ${tid('wh-enable')}`)
  expect(await desk.locator(tid('wh-ask-backfill')).isChecked(), true, 'send again what it missed, by default')
  await desk.fill(tid('wh-ask-password'), 'demo1234')
  take('/fail')
  await desk.click(tid('wh-ask-go'))
  await desk.locator(`tr[data-webhook="${failWid}"] ${tid('wh-disable')}`).waitFor()
  // the event that failed, sent again at once
  const back = await until('sent again on', async () => take('/fail').find(x => x.body.type === 'item.back_in_stock'))
  expect(back.body.data.object_id, String(item.id), 'the item sent again')
  step('停用 and 重新启用 with the password, sending again what it missed by default')

  await desk.click(`tr[data-webhook="${wid}"] ${tid('wh-rotate')}`)
  await desk.fill(tid('wh-ask-password'), 'demo1234')
  await desk.click(tid('wh-ask-go'))
  await desk.locator(tid('wh-rot-old')).waitFor()
  const fresh = await desk.inputValue(tid('wh-secret'))
  await desk.click(tid('wh-done'))
  await desk.click(`tr[data-webhook="${wid}"] ${tid('wh-test')}`)
  const g = await until('the test', async () => take('/ok').find(x => x.body.type === 'webhook.test'))
  if (!signedBy(g, fresh) || !signedBy(g, secret)) throw new Error('not signed with both secrets')
  step('换密钥: the new secret shown once; for 7 days both sign')
})

await part('deleted: nothing more is sent', async () => {
  for (const w of [failWid, wid]) {
    await desk.click(`tr[data-webhook="${w}"] ${tid('wh-delete')}`)
    await desk.fill(tid('wh-ask-password'), 'demo1234')
    await desk.click(tid('wh-ask-go'))
    await desk.locator(`tr[data-webhook="${w}"]`).waitFor({ state: 'detached' })
  }
  take('/ok'); take('/fail')
  must(await api(desk, 'PATCH', `${B}/items/${item.id}`, { sold_out: true }), 'sold out again')
  await desk.waitForTimeout(3000)
  expect(got.length, 0, 'messages after the addresses were deleted')
  step('删除: both addresses gone, nothing more is sent')
})

await browser.close()
receiver.close()
if (errors.length) { console.log(errors.join('\n')); process.exitCode = 1 }
if (failed.length) { console.log(`${failed.length} of ${parts} parts failed: ${failed.join(' · ')}`); process.exitCode = 1 }
})().catch(e => { console.error(e); process.exit(1) })
