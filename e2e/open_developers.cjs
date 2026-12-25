// The open API's developers' page /developers, batch 6 (docs/OPEN_API_DESIGN.md
// §6.9, Q16), in a real browser, signed in as nobody:
//  - quick start, limits as openapi.json says them, error codes, webhook
//    events, every endpoint grouped and searchable;
//  - an endpoint opens with its parameters and the call in five languages,
//    the language kept; copy puts the call on the clipboard; #op-… opens it;
//  - the delivery platforms' endpoints and callbacks from their own
//    openapi.json; the two Postman collections download;
//  - English at a click; on a phone nothing runs off the side.
// Usage: BASE_URL=http://localhost:8080 node e2e/open_developers.cjs
const { chromium } = require('playwright')
const { mkdirSync, readFileSync } = require('node:fs')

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
async function open(viewport, locale = 'zh-CN') {
  const ctx = await browser.newContext({ viewport, locale, acceptDownloads: true, ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  await ctx.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: BASE })
  const page = await ctx.newPage()
  if (SOFT) page.setDefaultTimeout(8000)
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|ERR_/.test(m.text())) errors.push(`console: ${m.text()}`) })
  return page
}
const tid = id => `[data-testid="${id}"]`
const step = s => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: false })
function expect(got, want, what) {
  if (got !== want) throw new Error(`${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`)
}
const spec = await (await fetch(BASE + '/open/v1/openapi.json')).json()
const plat = await (await fetch(BASE + '/platform/v1/openapi.json')).json()
const count = s => Object.values(s.paths).reduce((n, ops) => n + Object.keys(ops).length, 0)

const desk = await open({ width: 1366, height: 900 })
await desk.goto(BASE + '/developers')

await part('the page: quick start, limits, errors, events, every endpoint', async () => {
  await desk.locator('h1', { hasText: '开发者文档' }).waitFor()
  await desk.locator(`${tid('dv-first')}`, { hasText: '/open/v1/stores' }).waitFor()
  expect(await desk.textContent(tid('dv-base')), BASE + '/open/v1', 'the base URL')
  const read = spec['x-hippo-limits'].key.read
  expect((await desk.textContent(`${tid('dv-limits-key')} tr[data-layer="read"] td:last-child`)).trim(),
    `每秒 ${read.rate} 次，最多连发 ${read.burst} 次`, 'the read limit')
  const push = spec['x-hippo-limits'].partner.push
  expect((await desk.textContent(`${tid('dv-limits-partner')} tr[data-layer="push"] td:last-child`)).trim(),
    `每秒 ${push.rate} 次，最多连发 ${push.burst} 次`, 'the push limit')
  if (!(await desk.textContent(`${tid('dv-errors')} tr[data-code="KEY_PAUSED"]`)).includes('403')) throw new Error('KEY_PAUSED is not 403')
  expect(await desk.locator(`${tid('dv-events')} tbody tr`).count(), Object.keys(spec.webhooks).length, 'the events')
  if (!(await desk.textContent(`${tid('dv-events')} tr[data-type="order.created"]`)).includes('新订单')) throw new Error('order.created has no words')
  // 评估 96a6f25 第 7 批: the reports and their exports
  if (!(await desk.textContent(`${tid('dv-events')} tr[data-type="export.ready"]`)).includes('导出的报表做好了')) throw new Error('export.ready has no words')
  if (!(await desk.textContent(`${tid('dv-errors')} tr[data-code="EXPORT_EXPIRED"]`)).includes('410')) throw new Error('EXPORT_EXPIRED is not 410')
  for (const op of ['GET /stores/{store}/reports/reconciliation', 'GET /stores/{store}/reports/bills', 'GET /stores/{store}/reports/shifts/{day}',
    'POST /stores/{store}/exports', 'GET /stores/{store}/exports/{export}/file']) {
    expect(await desk.locator(`#ref .op[data-op="${op}"]`).count(), 1, op)
  }
  // every endpoint of the description, in its group
  expect(await desk.locator('#ref .op').count(), count(spec), 'the endpoints')
  if (!(await desk.textContent('#ref')).includes(`${count(spec)} 个接口`)) throw new Error('no count')
  // the live site: no sandbox tab, no "this is the sandbox"; the sandbox's
  // address only when OPEN_SANDBOX_URL is set (not in CI)
  expect(await desk.locator(tid('sandbox-bar')).count(), 0, 'the sandbox tab on the live site')
  expect(await desk.locator(tid('dv-sandbox')).count() + await desk.locator(tid('dv-try-here')).count(), 0, '"this is the sandbox"')
  expect(await desk.locator(tid('dv-try')).count(), spec.info['x-hippo-sandbox-url'] ? 1 : 0, 'the way to the sandbox')
  if (!(await desk.textContent('#basics')).includes('Bearer hm_live_')) throw new Error('the live site\'s keys are hm_live_')
  await shot(desk, 'dv01-desktop')
  step('/developers: quick start, limits from openapi.json, error codes, events, every endpoint')
})

await part('an endpoint opens with the call in five languages; copy', async () => {
  await desk.fill(tid('dv-search'), 'accept order.handle')
  const accept = desk.locator('#ref .op[data-op="POST /orders/{order}/accept"]')
  await accept.waitFor()
  if (await desk.locator('#ref .op').count() > 4) throw new Error('the search kept too many')
  await accept.locator('.op-head').click()
  const code = accept.locator(tid('dv-sample'))
  await code.waitFor()
  const curl = await code.textContent()
  for (const want of ["curl -X POST '" + BASE + "/open/v1/orders/20261215123541482912/accept'", 'Authorization: Bearer $HIPPO_KEY', 'Idempotency-Key']) {
    if (!curl.includes(want)) throw new Error('curl lacks ' + want + ': ' + curl)
  }
  if (!(await accept.textContent()).includes('order.handle')) throw new Error('no permission shown')
  await desk.click(`${tid('dv-langs')} [data-lang="python"]`)
  await code.locator('text=requests.post(').waitFor()
  await desk.click(`${tid('dv-langs')} [data-lang="go"]`)
  await code.locator('text=http.NewRequest("POST"').waitFor()
  await accept.locator(tid('dv-copy-op-post-orders-order-accept')).click()
  await accept.locator('text=已复制').waitFor()
  expect(await desk.evaluate(() => navigator.clipboard.readText()), await code.textContent(), 'the clipboard')
  // the webhook check follows the language too
  if (!(await desk.textContent(tid('dv-verify'))).includes('hmac.Equal')) throw new Error('the Go signature check is not shown')
  await shot(desk, 'dv02-endpoint')
  // the language is kept; an address with #op-… opens that endpoint (a new
  // load: a change of # alone stays on the page as it is)
  await desk.goto('about:blank')
  await desk.goto(BASE + '/developers#op-get-stores')
  const stores = desk.locator('#ref .op[data-op="GET /stores"]')
  await stores.locator(tid('dv-sample'), { hasText: 'http.NewRequest("GET"' }).waitFor()
  const top = await stores.evaluate(e => e.getBoundingClientRect().top)
  if (top < 0 || top > 300) throw new Error('#op-get-stores is not in view: ' + top)
  step('an endpoint: permission, parameters, curl/Python/Go; copied; the language kept; #op-… opens it')
})

// 评估 96a6f25 第 3 批: an endpoint says what it answers with, a write that
// takes a whole form what goes in it, and the webhooks what object is
await part('an endpoint lists the fields it answers with and the fields of its body', async () => {
  await desk.goto('about:blank')
  await desk.goto(BASE + '/developers#op-get-orders-order')
  const one = desk.locator('#ref .op[data-op="GET /orders/{order}"]')
  const back = one.locator(tid('dv-returns'))
  await back.waitFor()
  const rows = await back.locator('tbody tr').evaluateAll(l => l.map(tr => [...tr.querySelectorAll('td')].map(td => td.textContent.trim())))
  const row = n => rows.find(r => r[0] === n)
  for (const [name, type] of [['data.id', 'string'], ['data.status', 'string'], ['data.amounts.total', 'integer'], ['data.lines[].name', 'string']]) {
    if (!row(name) || row(name)[1] !== type) throw new Error(`the answer's fields lack ${name} ${type}: ${JSON.stringify(row(name))} of ${rows.length}`)
  }
  if (rows.length < 60) throw new Error('an order answers with ' + rows.length + ' fields only')
  if (!(await one.textContent()).includes('200')) throw new Error('the answer does not say its status')
  // the list is in a box that scrolls: a long one does not push the page down
  const box = await one.locator('.fields-box').evaluate(e => ({ h: e.clientHeight, all: e.scrollHeight }))
  if (box.h > 460 || box.all <= box.h) throw new Error('the fields are not in a box that scrolls: ' + JSON.stringify(box))
  await shot(desk, 'dv06-returns')

  await desk.goto('about:blank')
  await desk.goto(BASE + '/developers#op-post-stores-store-manual-orders')
  const manual = desk.locator('#ref .op[data-op="POST /stores/{store}/manual-orders"]')
  const takes = manual.locator(tid('dv-body-fields'))
  await takes.waitFor()
  const fields = await takes.locator('tbody tr').evaluateAll(l => l.map(tr => [...tr.querySelectorAll('td')].map(td => td.textContent.trim())))
  const field = n => fields.find(r => r[0] === n)
  for (const [name, type] of [['items', 'array · 必填'], ['items[].item_id', 'string'], ['items[].qty', 'integer'], ['member.phone', 'string'], ['expected_total', 'integer']]) {
    if (!field(name) || field(name)[1] !== type) throw new Error(`the body's fields lack ${name} ${type}: ${JSON.stringify(field(name))} of ${fields.length}`)
  }
  if (!field('credit')[2].includes('动钱')) throw new Error('paying from the balance does not say it moves money: ' + field('credit')[2])
  // the code to copy sends a body the API takes, not an empty one
  const call = await manual.locator(tid('dv-sample')).textContent()
  if (!call.includes('"service_type"') || !call.includes('"item_id"')) throw new Error('the sample sends no order: ' + call)
  if (!(await manual.textContent()).includes('201')) throw new Error('a manual order does not say it answers 201')
  await shot(desk, 'dv07-body')

  const what = await desk.textContent(tid('dv-w-object'))
  if (!what.includes('发出那一刻') || !what.includes('previous')) throw new Error('the webhooks do not say what object is: ' + what)
  step('GET /orders/{order}: the fields of the answer; a manual order: the fields of its body, a body to copy; what a webhook\'s object is')
})

await part('/v1 is frozen since a day; an endpoint on its way out says since when and what instead', async () => {
  // 评估 96a6f25 第 5 批: nothing is on its way out now
  const version = await desk.textContent(tid('dv-version'))
  const since = spec.info['x-hippo-frozen-since']
  if (!/^\d{4}-\d{2}-\d{2}$/.test(since) || !version.includes(`/v1 从 ${since} 起冻结`)) throw new Error(`the freeze: ${since} / ${version}`)
  if (!version.includes('目前没有要停用的接口') || await desk.locator(tid('dv-retiring-tag')).count()) throw new Error('an endpoint is marked as on its way out')
  expect(await desk.locator(tid('dv-broke')).count(), 3, 'the three changes before the freeze that were not compatible')
  // the same page with one endpoint marked in openapi.json, as the server would
  const page = await open({ width: 1366, height: 900 })
  await page.route('**/open/v1/openapi.json', async route => {
    const marked = JSON.parse(JSON.stringify(spec))
    Object.assign(marked.paths['/stores/{store}/staff'].get, { deprecated: true, 'x-hippo-deprecated-since': '2027-01-01',
      'x-hippo-sunset': '2028-01-01', 'x-hippo-instead': 'GET /stores/{store}/people' })
    await route.fulfill({ json: marked })
  })
  await page.goto(BASE + '/developers#op-get-stores-store-staff')
  const op = page.locator('[data-op="GET /stores/{store}/staff"]')
  await op.locator(tid('dv-retiring-tag')).waitFor()
  expect((await op.locator(tid('dv-retiring')).textContent()).trim(), '2027-01-01 起标为停用，2028-01-01 之后不再可用。请改用 GET /stores/{store}/people。', 'what the endpoint says')
  expect(await page.locator(tid('dv-retiring-tag')).count(), 1, 'one endpoint marked')
  const list = await page.textContent(tid('dv-retiring-list'))
  if (!list.includes('GET /stores/{store}/staff') || !list.includes('2028-01-01')) throw new Error(`the list of what is on its way out: ${list}`)
  await op.scrollIntoViewIfNeeded()
  await shot(page, 'dv08-retiring')
  await page.close()
  step('/v1 frozen since a day; an endpoint on its way out: the mark, the dates, what to call instead')
})

await part('the delivery platforms: endpoints, callbacks, the token without a key', async () => {
  const ops = desk.locator(`${tid('dv-platform-ops')} .op`)
  expect(await ops.count(), count(plat), 'the platform endpoints')
  const token = desk.locator(`${tid('dv-platform-ops')} .op[data-op="POST /oauth/token"]`)
  await token.locator('.op-head').click()
  const code = await token.locator(tid('dv-sample')).textContent()
  if (!code.includes('/platform/v1/oauth/token') || !code.includes('client_secret') || code.includes('Authorization')) throw new Error('the token call: ' + code)
  expect(await desk.locator(`${tid('dv-callbacks')} tbody tr`).count(), Object.keys(plat.webhooks).length, 'the callbacks')
  // acting for the store is the sandbox's: told about, not in the live list
  if (!(await desk.textContent(tid('dv-sim'))).includes('/platform/v1/sandbox/orders/{no}/accept')) throw new Error('the sandbox\'s actions are not told')
  expect(await desk.locator(`${tid('dv-platform-ops')} .op[data-op*="/sandbox/"]`).count(), 0, 'the sandbox\'s actions on the live site')
  step('外卖平台接入: the endpoints and callbacks of /platform/v1/openapi.json')
})

await part('the Postman collections download', async () => {
  for (const [id, base, folders] of [['dv-postman-open', '/open/v1', true], ['dv-postman-plat', '/platform/v1', false]]) {
    const [dl] = await Promise.all([desk.waitForEvent('download'), desk.click(tid(id))])
    const c = JSON.parse(readFileSync(await dl.path(), 'utf8'))
    expect(c.info.schema, 'https://schema.getpostman.com/json/collection/v2.1.0/collection.json', id + ' schema')
    expect(c.variable[0].value, BASE + base, id + ' base')
    const items = folders ? c.item.flatMap(f => f.item) : c.item
    expect(items.length, count(folders ? spec : plat), id + ' requests')
    if (!folders && !items.find(i => i.name === 'POST /oauth/token').event) throw new Error('the token is not saved')
  }
  step('both Postman collections download whole')
})

await part('English at a click; a phone keeps to its width', async () => {
  // the reference reads in Chinese to a reader of Chinese (评估 96a6f25 第 6
  // 批): what an endpoint does, its parameters and the fields of its body,
  // from the Chinese openapi.json carries beside the English
  const accept = desk.locator('#ref .op[data-op="POST /orders/{order}/accept"]')
  const said = () => accept.locator(tid('dv-op-summary')).textContent()
  if ((await said()) !== '接单：待接的订单进后厨') throw new Error(`the summary in Chinese: ${await said()}`)
  if ((await accept.getAttribute('class')).split(' ').includes('open') === false) await accept.locator('.op-head').click()
  await accept.locator(tid('dv-body-fields')).waitFor()
  const zh = await accept.textContent()
  for (const want of ['订单的 id：20 位订单编号', '最长 100 个字符', '你看到的订单版本；这之后订单又变过就回 409 VERSION_CONFLICT']) {
    if (!zh.includes(want)) throw new Error(`the endpoint in Chinese lacks "${want}"`)
  }
  await accept.scrollIntoViewIfNeeded()
  await shot(desk, 'dv09-chinese')
  await desk.click(tid('dv-lang'))
  await desk.locator('h1', { hasText: 'Developer docs' }).waitFor()
  if (!(await desk.textContent(tid('dv-errors'))).includes('The key was revoked')) throw new Error('the errors are not in English')
  if ((await said()) !== 'Accept a pending order: it goes to the kitchen') throw new Error(`the summary in English: ${await said()}`)
  if (!(await accept.textContent()).includes("the order's version you saw")) throw new Error('the fields are not in English')
  await shot(desk, 'dv03-english')
  await desk.click(tid('dv-lang'))
  await desk.locator('h1', { hasText: '开发者文档' }).waitFor()
  if ((await said()) !== '接单：待接的订单进后厨') throw new Error('back in Chinese, the summary is not')
  step('the reference in Chinese to a reader of Chinese (summary, parameters, body fields), in English at a click')

  const phone = await open({ width: 390, height: 844 })
  await phone.goto(BASE + '/developers')
  await phone.locator('#ref .op').first().waitFor()
  await phone.locator('#ref .op .op-head').first().click()
  await phone.locator(`#ref ${tid('dv-sample')}`).first().waitFor()
  const wide = await phone.evaluate(() => document.scrollingElement.scrollWidth - window.innerWidth)
  if (wide > 1) throw new Error(`the page runs ${wide}px off the side`)
  await phone.click(tid('dv-nav-errors'))
  await phone.waitForFunction(() => Math.abs(document.getElementById('errors').getBoundingClientRect().top) < 120)
  await shot(phone, 'dv04-phone')
  await phone.context().close()
  step('English and back; on a phone the page keeps to its width and the contents lead to each part')
})

await desk.context().close()
await browser.close()
if (errors.length) { console.log(errors.join('\n')); process.exit(1) }
if (failed.length) { console.log(`${failed.length} of ${parts} parts failed`); process.exit(1) }
console.log('open developers e2e: all passed')
})().catch(e => { console.error(e); process.exit(1) })
