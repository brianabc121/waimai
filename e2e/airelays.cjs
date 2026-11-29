// The relay pool (docs/AI_RELAY_POOL_DESIGN.md). Two fake token relays run
// inside this script, each with keys that answer as the script says. A
// platform admin adds relay A (main, two keys pasted at once) and relay B
// (standby, half the list price) on the "模型接入" page and tests A. Both of
// A's keys are then rate limited: a test call from the keys page moves on to
// B at once, the page shows A's keys resting, and the usage page shows the
// call's way through the three lines. B's key is refused: it is turned off,
// the page and the side bar flag it, and it is turned back on. A key's
// details, the routing rules and the line record are opened, and the page is
// looked at on a phone. Everything is put back at the end.
// Usage: BASE_URL=http://localhost:8080 node e2e/airelays.cjs   (needs seed data)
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

// ---- two fake relays on one server: /a and /b ----
const stamp = String(Date.now()).slice(-6)
const KEYS = { a1: `sk-e2e-${stamp}-a111`, a2: `sk-e2e-${stamp}-a222`, b1: `sk-e2e-${stamp}-b333` }
const mode = {} // key -> ok, rate, auth
const asked = [] // [relay, key's last four, status]
let n = 0
function stream(res, model) {
  n++
  res.writeHead(200, { 'Content-Type': 'text/event-stream', 'Request-Id': `req_pool_${n}`, 'anthropic-ratelimit-requests-limit': '400', 'anthropic-ratelimit-tokens-limit': '400000' })
  const ev = (name, v) => res.write(`event: ${name}\ndata: ${JSON.stringify(v)}\n\n`)
  ev('message_start', { type: 'message_start', message: { id: `msg_pool_${n}`, type: 'message', role: 'assistant', model, content: [], stop_reason: null, stop_sequence: null, usage: { input_tokens: 24, output_tokens: 1 } } })
  ev('content_block_start', { type: 'content_block_start', index: 0, content_block: { type: 'text', text: '' } })
  ev('content_block_delta', { type: 'content_block_delta', index: 0, delta: { type: 'text_delta', text: 'OK' } })
  ev('content_block_stop', { type: 'content_block_stop', index: 0 })
  ev('message_delta', { type: 'message_delta', delta: { stop_reason: 'end_turn', stop_sequence: null }, usage: { output_tokens: 3 } })
  ev('message_stop', { type: 'message_stop' })
  res.end()
}
function refuse(res, status, message, headers = {}) {
  res.writeHead(status, { 'Content-Type': 'application/json', 'Request-Id': `req_pool_err_${++n}`, ...headers })
  res.end(JSON.stringify({ type: 'error', error: { type: status === 401 ? 'authentication_error' : status === 429 ? 'rate_limit_error' : 'invalid_request_error', message } }))
}
const server = http.createServer((req, res) => {
  let body = ''
  req.on('data', c => { body += c })
  req.on('end', () => {
    const m = /^\/(a|b)(\/.*)$/.exec(req.url)
    if (!m) return refuse(res, 404, 'no such relay')
    const [, relay, path] = m
    const key = req.headers['x-api-key'] || (req.headers.authorization || '').replace(/^Bearer /, '')
    if (!Object.values(KEYS).includes(key)) return refuse(res, 401, 'invalid api key')
    if (req.method === 'GET' && path.startsWith('/v1/models')) {
      res.writeHead(200, { 'Content-Type': 'application/json' })
      return res.end(JSON.stringify({ data: ['claude-sonnet-5-5', 'claude-haiku-5-5'].map(id => ({ id, type: 'model', display_name: id, created_at: '2026-11-01T00:00:00Z' })), has_more: false }))
    }
    if (req.method === 'GET' && path.startsWith('/v1/messages/batches')) {
      res.writeHead(200, { 'Content-Type': 'application/json' })
      return res.end('{"data":[],"has_more":false}')
    }
    if (req.method !== 'POST' || path !== '/v1/messages') return refuse(res, 404, 'no such path')
    const msg = JSON.parse(body)
    const how = mode[key] || 'ok'
    asked.push([relay, key.slice(-4), how])
    if (how === 'rate') return refuse(res, 429, 'rate limited, slow down', { 'retry-after': '45' })
    if (how === 'auth') return refuse(res, 401, 'invalid x-api-key')
    return stream(res, msg.model)
  })
})
await new Promise(r => server.listen(0, '127.0.0.1', r))
const URL_A = `http://127.0.0.1:${server.address().port}/a`, URL_B = `http://127.0.0.1:${server.address().port}/b`
const NAME_A = `测试站A-${stamp}`, NAME_B = `测试站B-${stamp}`

const browser = await chromium.launch()
const errors = []
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1', deviceScaleFactor: Number(process.env.SHOTS_SCALE) || 1 })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  return page
}
async function signIn(page) {
  await page.goto(BASE + '/admin/login')
  await page.fill('input[autocomplete=username]', 'admin')
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
const HA = { 'X-Requested-With': 'waimai-web', 'X-Session': 'admin' }

const admin = await open({ width: 1440, height: 1000 })
await signIn(admin)
const api = async (method, path, data) => {
  const res = await admin.request.fetch(BASE + '/api/v1' + path, { method, headers: HA, data })
  expect(res.ok(), `${method} ${path}: ${res.status()} ${await res.text()}`)
  return res.json()
}
const settings = async () => (await api('GET', '/admin/settings')).items
// Translation is off meanwhile, so that no background job asks the fake
// relays; it and the routing rules are put back at the end.
const tr = (await settings()).find(s => s.key === 'TRANSLATE_PROVIDER')
const ROUTE_KEYS = ['AI_ROUTE_STRATEGY', 'AI_ROUTE_STICKY', 'AI_ROUTE_MAX_SWITCH', 'AI_ROUTE_RATE_COOL', 'AI_ROUTE_ERROR_COOL', 'AI_ROUTE_RESERVE_REALTIME',
  'AI_ROUTE_BUSY_AT', 'AI_ROUTE_MERCHANT_SHARE', 'AI_RELAY_CHECK_MINUTES', 'AI_MODEL_MISMATCH_ALERT']
const restore = { TRANSLATE_PROVIDER: tr?.source === 'admin' && tr.value !== 'off' ? tr.value : '', ...Object.fromEntries(ROUTE_KEYS.map(k => [k, ''])) }
await api('PUT', '/admin/settings', { values: { TRANSLATE_PROVIDER: 'off' } })
const relayOf = async (name) => (await api('GET', '/admin/ai/relays')).relays.find(r => r.name === name)
try {

// ---- adding the relays ----
await admin.goto(BASE + '/admin/ai-relays')
await admin.locator(tid('rp-add')).waitFor()
await admin.click(tid('rp-add'))
const ed = admin.locator(tid('rp-editor'))
await ed.locator(tid('rp-name')).fill(NAME_A)
await ed.locator(tid('rp-base')).fill(URL_A)
await ed.locator(tid('rp-keys')).fill(`${KEYS.a1}\n${KEYS.a2}\n`)
expect((await ed.locator(tid('rp-goes')).textContent()) === URL_A + '/v1/messages', 'the editor says where requests go')
await ed.locator(':text("这个地址是 http")').waitFor()
await ed.locator(':text("2 把")').waitFor()
await admin.screenshot({ path: `${SHOTS}/rp2-editor.png` })
await ed.locator(tid('rp-save')).click()
await ed.waitFor({ state: 'detached' })
const cardA = admin.locator(`[data-relay="${NAME_A}"]`)
await cardA.locator('tr[data-key="a111"]').waitFor()
await cardA.locator('tr[data-key="a222"]').waitFor()
expect(!(await admin.content()).includes(KEYS.a1), 'a key never comes back to the page')

await admin.click(tid('rp-add'))
await ed.locator(tid('rp-name')).fill(NAME_B)
await ed.locator(tid('rp-base')).fill(URL_B)
await ed.locator(tid('rp-keys')).fill(KEYS.b1)
await ed.locator(tid('rp-tier')).selectOption('2')
await ed.locator(tid('rp-ratio')).fill('0.5')
await ed.locator(tid('rp-save')).click()
await ed.waitFor({ state: 'detached' })
const cardB = admin.locator(`[data-tier="2"] [data-relay="${NAME_B}"]`)
await cardB.locator('tr[data-key="b333"]').waitFor()
expect((await cardB.textContent()).includes('倍率 0.5'), 'the standby shows its price ratio')
step('the admin adds a main relay with two keys pasted at once, and a standby at half the list price')

await cardA.locator(tid('rp-test')).click()
const result = admin.locator(tid('rp-test-result'))
await result.locator('[data-test-key="a222"]:has-text("通了")').waitFor({ timeout: 30000 })
await result.locator('[data-test-key="a111"]:has-text("通了")').waitFor()
await result.locator(':text("模型列表（2 个）")').waitFor()
await result.locator(':text("批量 能")').waitFor()
await result.locator('button:has-text("关闭")').click()
await cardA.locator(':text("模型 2 个 · 跟着列表")').waitFor()
step('testing the relay asks each key, reads its model list and finds out what it can do')

// ---- both of A's keys rate limited: the call moves on to B ----
mode[KEYS.a1] = 'rate'; mode[KEYS.a2] = 'rate'
asked.length = 0
await admin.goto(BASE + '/admin/settings')
const card = admin.locator('[data-group=ai]')
await card.locator(`${tid('state')}:has-text("中转站池")`).waitFor()
await card.locator(tid('ai-model')).fill('claude-sonnet-5-5')
await card.locator(tid('ai-test')).click()
await card.locator(`${tid('ai-test-result')}:has-text("连接正常")`).waitFor({ timeout: 30000 })
expect((await card.locator(tid('ai-test-line')).textContent()).includes(NAME_B), 'the standby answered: ' + await card.locator(tid('ai-test-result')).textContent())
expect(asked.length === 3 && asked[0][2] === 'rate' && asked[1][2] === 'rate' && asked[0][1] !== asked[1][1] && asked[2][0] === 'b', 'one call, three lines: ' + JSON.stringify(asked))
step('with both main keys rate limited, a call moves on to the second key, then to the standby, at once')

await admin.goto(BASE + '/admin/ai-relays')
await cardA.locator('tr[data-key="a111"][data-status=cooling]').waitFor()
await cardA.locator('tr[data-key="a222"][data-status=cooling]').waitFor()
expect((await cardA.locator('tr[data-key="a111"]').textContent()).includes('冷却中'), 'the key says it rests')
expect(Number((await admin.locator(tid('rp-switched')).textContent()).match(/\d+/)[0]) >= 1, 'the summary counts the call that moved on')
await admin.screenshot({ path: `${SHOTS}/rp1-pool.png`, fullPage: true })
// while they rest the main keys are not asked
asked.length = 0
await api('POST', '/admin/ai/test', { model: 'claude-sonnet-5-5' })
expect(asked.length === 1 && asked[0][0] === 'b', 'resting lines are passed over: ' + JSON.stringify(asked))
step('the page shows the main keys resting, for as long as the relay asked; calls pass them over meanwhile')

// ---- the usage page: by line, and the call's way ----
const b = await relayOf(NAME_B)
await admin.goto(BASE + '/admin/ai-usage?range=today')
const byLine = admin.locator(tid('ai-by-line'))
await byLine.locator(`tr[data-line="${NAME_A}-a111"]`).waitFor()
await byLine.locator(`tr[data-line="${NAME_B}-b333"]`).click()
await admin.waitForFunction(() => new URL(location.href).searchParams.get('key_id'))
await admin.locator(`${tid('ai-call-list')} tr[data-call]`).first().waitFor()
const lines = await admin.locator(`${tid('ai-call-list')} ${tid('ai-call-line')}`).allTextContents()
expect(lines.length && lines.every(l => l.includes(NAME_B)), 'one line’s calls: ' + lines.join(' | '))
await admin.screenshot({ path: `${SHOTS}/rp5-usage-by-line.png`, fullPage: true })
await admin.locator(`${tid('ai-call-list')} tr[data-call]:has-text("换过 2 次")`).first().click()
const detail = admin.locator(tid('ai-detail'))
const trail = detail.locator(`${tid('ai-trail')} li`)
await trail.nth(2).waitFor()
const steps = await trail.allTextContents()
expect(steps.length === 3 && steps[0].includes(NAME_A) && steps[0].includes('429') && steps[1].includes(NAME_A) && steps[2].includes(NAME_B) && steps[2].includes('成功'),
  'the call’s way: ' + steps.join(' | '))
await detail.screenshot({ path: `${SHOTS}/rp6-call-trail.png` })
await detail.locator('button:has-text("关闭")').click()
expect(b.keys.length === 1, 'B has one key')
step('the usage page sums the calls by line and shows how one call went through three lines')

// ---- a refused key is turned off, flagged and turned back on ----
mode[KEYS.b1] = 'auth'
await admin.goto(BASE + '/admin/ai-relays')
await cardB.locator(tid('rp-test')).click()
await result.locator('[data-test-key="b333"]:has-text("没通")').waitFor({ timeout: 30000 })
await result.locator('button:has-text("关闭")').click()
await admin.locator('[data-alert=disabled]').waitFor()
await cardB.locator('tr[data-key="b333"][data-status=auth]').waitFor()
await admin.reload()
await admin.locator(tid('ai-relays-badge')).waitFor()
expect((await admin.locator('[data-alert=disabled]').textContent()).includes('…b333'), 'the alert names the key')
mode[KEYS.b1] = 'ok'
await admin.locator(`[data-alert=disabled] ${tid('rp-alert-enable')}`).click()
await cardB.locator('tr[data-key="b333"][data-status=ok]').waitFor()
await admin.locator(tid('ai-relays-badge')).waitFor({ state: 'detached', timeout: 70000 })
step('a refused key is turned off and flagged on the page and in the side bar; turned back on, it works again')

// ---- a key's details ----
await cardA.locator('tr[data-key="a111"]').click()
const kd = admin.locator(tid('rp-key'))
await kd.locator(tid('rp-key-today')).waitFor()
await kd.locator('svg').first().waitFor()
await kd.locator(tid('rp-key-rpm')).fill('300')
await kd.locator(tid('rp-key-save')).click()
await kd.locator(':text("已保存，马上生效")').waitFor()
await kd.locator(`${tid('rp-key-events')} tr[data-kind=cool]`).first().waitFor()
await admin.screenshot({ path: `${SHOTS}/rp4-key-detail.png` })
await kd.locator('button:has-text("关闭")').click()
await kd.waitFor({ state: 'detached' })
const a = await relayOf(NAME_A)
expect(a.keys.find(k => k.hint === 'a111').rpm === 300, 'the key’s limit is saved')
step('a key’s details show its last hour and its record; its limits are changed there')

// ---- the rules and the record ----
await admin.click('[data-tab=route]')
await admin.locator(tid('rp-matrix')).waitFor()
await admin.locator(`${tid('rp-matrix')} tr[data-model="claude-sonnet-5-5"]`).waitFor()
await admin.click('[data-strategy=weighted]')
await admin.click(tid('rp-route-save'))
await admin.locator(tid('rp-route-saved')).waitFor()
expect((await api('GET', '/admin/ai/route')).rules.strategy === 'weighted', 'the rule is saved')
await admin.screenshot({ path: `${SHOTS}/rp3-route-rules.png`, fullPage: true })
await admin.click('[data-tab=events]')
await admin.locator(`${tid('rp-events')} tr[data-kind=disabled]`).first().waitFor()
await admin.locator(`${tid('rp-events')} tr[data-kind=cool]`).first().waitFor()
await admin.locator(`${tid('rp-events')} tr[data-kind=recovered]`).first().waitFor()
await admin.screenshot({ path: `${SHOTS}/rp8-events.png`, fullPage: true })
step('the routing rules are changed and saved; the line record lists the rests, the key turned off and back on')

// ---- on a phone ----
const phone = await open({ width: 390, height: 844 })
await signIn(phone)
await phone.goto(BASE + '/admin/ai-relays')
await phone.locator(`[data-relay="${NAME_A}"] tr[data-key="a111"]`).waitFor()
for (const tab of ['pool', 'route', 'events']) {
  await phone.click(`[data-tab=${tab}]`)
  await phone.waitForTimeout(300)
  const wide = await phone.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
  expect(wide <= 1, `the ${tab} tab fits a phone (${wide}px too wide)`)
  if (tab === 'pool') await phone.screenshot({ path: `${SHOTS}/rp7-phone.png`, fullPage: true })
}
step('the page fits a phone')

} finally {
  // ---- put everything back ----
  for (const name of [NAME_A, NAME_B]) {
    const r = await relayOf(name).catch(() => null)
    if (r) await api('DELETE', `/admin/ai/relays/${r.id}`)
  }
  await api('PUT', '/admin/settings', { values: restore })
}
expect(!(await relayOf(NAME_A)) && !(await relayOf(NAME_B)), 'the relays are taken out')

if (errors.length) throw new Error('browser errors:\n' + errors.join('\n'))
console.log('E2E OK')
await browser.close()
server.close()
})().catch(e => { console.error(e); process.exit(1) })
