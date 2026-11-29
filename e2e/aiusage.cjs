// The model service and its token usage (docs/AI_USAGE_DESIGN.md). A fake
// token relay (Anthropic format) runs inside this script. A platform admin
// adds it to the relay pool, tests the connection on the keys page, lists
// its models and has pictures read through it; the tea store's owner reads two pictures of a
// price list. The admin then finds the calls on the token usage page by
// merchant and store, traces one back to its import, its picture and the
// other request of the same task, and exports the calls. The relay is one
// relay of the pool (docs/AI_RELAY_POOL_DESIGN.md), added through the API
// here (e2e/airelays.cjs goes through its page). The settings and the relay
// are put back at the end. The server must run with MENU_VISION_MODEL=stub and be
// able to reach this script on 127.0.0.1.
// Usage: BASE_URL=http://localhost:8080 node e2e/aiusage.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const http = require('node:http')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const step = (s) => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`

// ---- the fake relay ----
const KEY = 'sk-e2e-relay-' + Date.now()
const seen = []
const priceList = JSON.stringify({ kind: 'price_list', category_notes: [], other: [], items: [
  { code: 'R1', category: '中转站测试', name: '中转站冰美式', name_alt: '', description: '', price_text: '95', variant_group: '', variants: [], box: [10, 10, 300, 40], unsure: [] },
  { code: 'R2', category: '中转站测试', name: '中转站拿铁', name_alt: '', description: '', price_text: '120', variant_group: '', variants: [], box: [10, 50, 300, 80], unsure: [] }] })
let n = 0
function stream(res, text, input, output) {
  n++
  res.writeHead(200, { 'Content-Type': 'text/event-stream', 'Request-Id': `req_e2e_${n}` })
  const ev = (name, v) => res.write(`event: ${name}\ndata: ${JSON.stringify(v)}\n\n`)
  ev('message_start', { type: 'message_start', message: { id: `msg_e2e_${n}`, type: 'message', role: 'assistant', model: 'claude-opus-5-5-20261120',
    content: [], stop_reason: null, stop_sequence: null, usage: { input_tokens: input, output_tokens: 1 } } })
  ev('content_block_start', { type: 'content_block_start', index: 0, content_block: { type: 'text', text: '' } })
  for (let i = 0; i < text.length; i += 60) ev('content_block_delta', { type: 'content_block_delta', index: 0, delta: { type: 'text_delta', text: text.slice(i, i + 60) } })
  ev('content_block_stop', { type: 'content_block_stop', index: 0 })
  ev('message_delta', { type: 'message_delta', delta: { stop_reason: 'end_turn', stop_sequence: null }, usage: { output_tokens: output } })
  ev('message_stop', { type: 'message_stop' })
  res.end()
}
function refuse(res, status, message) {
  res.writeHead(status, { 'Content-Type': 'application/json', 'Request-Id': `req_e2e_err_${++n}` })
  res.end(JSON.stringify({ type: 'error', error: { type: status === 401 ? 'authentication_error' : 'invalid_request_error', message } }))
}
const relay = http.createServer((req, res) => {
  let body = ''
  req.on('data', c => { body += c })
  req.on('end', () => {
    const key = req.headers['x-api-key'] || (req.headers.authorization || '').replace(/^Bearer /, '')
    if (key !== KEY) return refuse(res, 401, 'invalid api key')
    if (req.method === 'GET' && req.url.startsWith('/v1/models')) {
      res.writeHead(200, { 'Content-Type': 'application/json' })
      return res.end(JSON.stringify({ data: ['claude-opus-5-5', 'claude-sonnet-5-5', 'claude-haiku-5-5'].map(id => ({ id, type: 'model', display_name: id, created_at: '2026-11-01T00:00:00Z' })),
        has_more: false, first_id: 'claude-opus-5-5', last_id: 'claude-haiku-5-5' }))
    }
    if (req.method !== 'POST' || !req.url.startsWith('/v1/messages')) return refuse(res, 404, 'no such path')
    const msg = JSON.parse(body)
    seen.push(msg)
    // like many relays, this one does not take the newer output settings
    if (msg.output_config) return refuse(res, 400, 'output_config: Extra inputs are not permitted')
    const blocks = msg.messages[0].content
    if (blocks.some(b => b.type === 'image')) return stream(res, priceList, 1500, 420)
    if (JSON.stringify(blocks).includes('Reply with OK')) return stream(res, 'OK', 24, 3)
    return refuse(res, 400, 'this relay only reads pictures in this test')
  })
})
await new Promise(r => relay.listen(0, '127.0.0.1', r))
const RELAY = `http://127.0.0.1:${relay.address().port}/v1`

const browser = await chromium.launch()
const errors = []
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1', deviceScaleFactor: Number(process.env.SHOTS_SCALE) || 1 })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  return page
}
async function signIn(page, user) {
  await page.goto(BASE + (/^admin/.test(user) ? '/admin/login' : '/login'))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
const H = { 'X-Requested-With': 'waimai-web', 'X-Session': 'staff' }
const HA = { ...H, 'X-Session': 'admin' }

const admin = await open({ width: 1360, height: 900 })
await signIn(admin, 'admin')
const settings = async () => (await (await admin.request.get(BASE + '/api/v1/admin/settings', { headers: HA })).json()).items
const putSettings = async (values) => {
  const res = await admin.request.put(BASE + '/api/v1/admin/settings', { headers: HA, data: { values } })
  expect(res.ok(), `saving settings: ${res.status()} ${await res.text()}`)
}
// Translation is off meanwhile, so that no background job asks the fake
// relay, and put back as it was at the end; the picture model goes back to
// the server's own (stub), whatever happens.
const tr = (await settings()).find(s => s.key === 'TRANSLATE_PROVIDER')
const restore = { MENU_VISION_MODEL: '', TRANSLATE_PROVIDER: tr?.source === 'admin' && tr.value !== 'off' ? tr.value : '' }
await putSettings({ ...restore, TRANSLATE_PROVIDER: 'off' })
const RELAY_NAME = 'E2E 中转站 ' + String(Date.now()).slice(-6)
let relayId = 0
try {

// ---- the relay, and the keys page ----
const made = await admin.request.post(BASE + '/api/v1/admin/ai/relays', { headers: HA, data: { name: RELAY_NAME, base_url: RELAY, keys: [{ key: KEY }] } })
expect(made.ok(), `adding the relay: ${made.status()} ${await made.text()}`)
const pool = await made.json()
relayId = pool.relays.find(r => r.name === RELAY_NAME).id
expect(!JSON.stringify(pool).includes(KEY), 'the key never comes back')
expect(pool.relays.find(r => r.id === relayId).url === RELAY + '/messages', 'the pool says where requests go')
const tested = await (await admin.request.post(`${BASE}/api/v1/admin/ai/relays/${relayId}/test`, { headers: HA, data: { model: 'claude-opus-5-5' } })).json()
expect(tested.keys?.[0]?.ok && tested.models?.length === 3, 'the relay answers and lists its models: ' + JSON.stringify(tested).slice(0, 400))
await admin.goto(BASE + '/admin/settings')
const card = admin.locator('[data-group=ai]')
await card.locator(`${tid('state')}:has-text("中转站池")`).waitFor()
await card.locator(tid('ai-relays-link')).waitFor()
step('the admin adds the token relay to the pool; the keys page says calls go through the pool')

await card.locator(tid('ai-model')).fill('claude-opus-5-5')
await card.locator(tid('ai-test')).click()
const result = card.locator(tid('ai-test-result'))
await result.locator(':text("连接正常")').waitFor({ timeout: 30000 })
const said = await result.textContent()
expect(said.includes('“OK”') && said.includes('claude-opus-5-5-20261120') && said.includes('req_e2e_') && said.includes(RELAY_NAME), 'the test shows the reply, the model that answered, the request id and the line: ' + said)
await card.locator(tid('ai-models')).click()
await card.locator(`${tid('ai-model-list')} button:has-text("claude-sonnet-5-5")`).waitFor()
await card.locator(`${tid('ai-model-list')} button:has-text("claude-opus-5-5")`).click()
await card.screenshot({ path: `${SHOTS}/ai1-relay-settings.png` })
const vision = admin.locator('[data-group=vision]')
expect(await vision.locator(tid('vision-model')).inputValue() === 'claude-opus-5-5', 'picking a model of the list fills in the picture model')
await vision.locator(tid('save')).click()
await vision.locator(`${tid('state')}:has-text("claude-opus-5-5")`).waitFor()
step('the connection test answers through the relay; a model picked from its list reads pictures')

// a typed model name the presets do not have stays as typed
await vision.locator(tid('vision-model')).selectOption('__custom')
await vision.locator(tid('custom-MENU_VISION_MODEL')).fill('relay-vision-x')
expect(await vision.locator(tid('save')).isEnabled(), 'a typed model can be saved')
await vision.locator(tid('vision-model')).selectOption('claude-opus-5-5')
expect(!(await vision.locator(tid('save')).isEnabled()), 'back on the saved model nothing is left to save')

// ---- the tea store reads two pictures through the relay ----
const owner = await open({ width: 1360, height: 900 })
await signIn(owner, 'owner3')
const me = await (await owner.request.get(BASE + '/api/v1/auth/me', { headers: H })).json()
const bid = me.roles[0].branch_id
const api = `${BASE}/api/v1/merchant/branches/${bid}`
for (const r of (await (await owner.request.get(`${api}/imports`, { headers: H })).json()).imports) {
  if (r.kind === 'image' && r.status === 'parsed') await owner.request.post(`${api}/image-imports/${r.id}/cancel`, { headers: H, data: {} })
}
async function draw(title, height) {
  const p = await browser.newPage({ viewport: { width: 600, height } })
  await p.setContent(`<body style="margin:0;background:#fbf6ea;color:#33261c;font:20px serif;padding:30px">${title}<p>R1 中转站冰美式 …… 95</p><p>R2 中转站拿铁 …… 120</p></body>`)
  const buffer = await p.screenshot({ type: 'jpeg', quality: 85 })
  await p.close()
  return buffer
}
const stamp = Date.now() // in the pictures too, so that none is taken from the day's cache
const imp = (await (await owner.request.post(`${api}/image-imports`, { headers: H, data: {} })).json()).id
for (const [i, name] of [`relay-a-${stamp}.jpg`, `relay-b-${stamp}.jpg`].entries()) {
  const res = await owner.request.post(`${api}/image-imports/${imp}/images?filename=${name}`, { headers: { ...H, 'Content-Type': 'image/jpeg' }, data: await draw(`中转站测试 ${i + 1} · ${stamp}`, 300 + i * 20) })
  expect(res.ok(), `upload: ${res.status()} ${await res.text()}`)
}
let got
for (let i = 0; i < 60; i++) {
  got = await (await owner.request.get(`${api}/image-imports/${imp}`, { headers: H })).json()
  if (got.images.length === 2 && got.images.every(x => x.status === 'done' || x.status === 'failed')) break
  await new Promise(r => setTimeout(r, 500))
}
expect(got.images.every(x => x.status === 'done' && x.item_count === 2), 'both pictures were read through the relay: ' + JSON.stringify(got.images.map(x => [x.status, x.error, x.item_count])))
const pictureReads = seen.filter(m => m.messages[0].content.some(b => b.type === 'image'))
expect(pictureReads.length === 2 && pictureReads.every(m => !m.output_config), 'after the test the gateway remembers the relay does not take output settings: ' + JSON.stringify(seen.map(m => [!!m.output_config, m.messages[0].content.map(b => b.type).join('+')])))
step('the tea store reads two pictures through the relay, two rows each')

// ---- the usage page ----
await admin.goto(BASE + '/admin/ai-usage')
await admin.locator(tid('ai-by-merchant')).waitFor()
await admin.locator(`${tid('ai-service')}:has-text("中转站池")`).waitFor()
const tea = (await (await admin.request.get(BASE + '/api/v1/admin/branches', { headers: HA })).json()).branches.find(b => b.id === bid)
const platformRow = admin.locator(`${tid('ai-by-merchant')} tr[data-merchant=platform]`)
await platformRow.waitFor()
expect((await platformRow.textContent()).includes('平台自己'), 'the platform’s own calls (the connection test) are a row of their own')
await admin.screenshot({ path: `${SHOTS}/ai2-usage.png`, fullPage: true })
await admin.locator(`${tid('ai-by-merchant')} tr[data-merchant="${tea.merchant_id}"]`).click()
await admin.locator(`${tid('ai-by-store')} tr[data-store="${bid}"]`).waitFor()
await admin.locator(`${tid('ai-by-features')} tr[data-key=menu_image_read]`).click()
const rows = admin.locator(`${tid('ai-call-list')} tr[data-call]`)
await admin.locator(`${tid('ai-call-list')} tr[data-call]:has-text("relay-b-${stamp}")`).waitFor()
const listed = await rows.allTextContents()
expect(listed.every(r => r.includes('图片识别导入') && r.includes(tea.name)), 'the merchant’s and the use’s filter narrows the calls: ' + listed.slice(0, 3).join(' | '))
step('the usage page sums the calls by merchant; one merchant’s stores and one use narrow the list')

await admin.locator(`${tid('ai-call-list')} tr[data-call]:has-text("relay-a-${stamp}")`).click()
const detail = admin.locator(tid('ai-detail'))
await detail.waitFor()
const text = await detail.textContent()
expect(text.includes(`图片导入 #${imp}`) && text.includes('claude-opus-5-5-20261120') && text.includes('req_e2e_') && text.includes(tea.name), 'the call names its import, the model that answered and the request id')
expect(text.includes('1,500') && text.includes('420'), 'the tokens the relay said: ' + text)
await detail.locator(`${tid('ai-related')} tr`).nth(1).waitFor()
expect(await detail.locator(`${tid('ai-related')} tr`).count() === 2, 'the other picture of the same import is listed with it')
const here = got.images.find(x => x.filename === `relay-a-${stamp}.jpg`)
await detail.locator(tid('ai-pic-' + here.id)).click()
await detail.locator(`[data-picture="${here.id}"] img`).waitFor()
await detail.screenshot({ path: `${SHOTS}/ai3-trace.png` })
await detail.locator(tid('ai-only-task')).click()
await admin.locator(`${tid('ai-task')}:has-text("图片导入 #${imp}")`).waitFor()
await admin.waitForFunction(() => document.querySelectorAll('[data-testid=ai-call-list] tr[data-call]').length === 2)
expect(new URL(admin.url()).searchParams.get('ref_id') === String(imp), 'the traced task is in the address, to be sent on')
step('a call traces back to its import, its picture and every request of the same task')

const [download] = await Promise.all([admin.waitForEvent('download'), admin.click(tid('ai-export'))])
const csv = await (await download.createReadStream()).toArray().then(b => Buffer.concat(b).toString('utf8'))
expect(csv.startsWith('﻿编号,时间,商户') && csv.includes(`relay-a-${stamp}.jpg`) && csv.split('\n').filter(Boolean).length === 3, 'the export has the two calls of the task: ' + csv.slice(0, 300))
step('the calls in view export to a spreadsheet')

const phone = await open({ width: 390, height: 844 })
await signIn(phone, 'admin')
await phone.goto(BASE + '/admin/ai-usage')
await phone.locator(tid('ai-call-list')).waitFor()
const wide = await phone.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
expect(wide <= 1, `the usage page fits a phone (${wide}px too wide)`)
await phone.screenshot({ path: `${SHOTS}/ai4-phone.png` })
step('the usage page fits a phone')

await owner.request.post(`${api}/image-imports/${imp}/cancel`, { headers: H, data: {} })
} finally {
  // ---- put everything back ----
  await putSettings(restore)
  if (relayId) await admin.request.delete(`${BASE}/api/v1/admin/ai/relays/${relayId}`, { headers: HA })
}
const after = Object.fromEntries((await settings()).map(s => [s.key, s.source]))
const left = (await (await admin.request.get(BASE + '/api/v1/admin/ai/relays', { headers: HA })).json()).relays
expect(after.MENU_VISION_MODEL !== 'admin' && !left.some(r => r.name === RELAY_NAME), 'the relay and the settings are cleared')

if (errors.length) throw new Error('browser errors:\n' + errors.join('\n'))
console.log('E2E OK')
await browser.close()
relay.close()
})().catch(e => { console.error(e); process.exit(1) })
