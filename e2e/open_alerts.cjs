// The open API's alerts, batch 6 (docs/OPEN_API_DESIGN.md §9.5, Q22), in a
// real browser, at a merchant of its own; the worker runs in the API
// (EMBED_WORKER=true) and looks once a minute:
//  - a key called from three countries in an hour (as the CDN in front says,
//    CF-IPCountry), then revoked and still tried: two alerts open on the
//    platform's 开放平台 › 调用监控, a red dot on 调用监控 in the menu;
//  - 查看 opens the key; 知道了 takes the dot off, the alert stays while it holds;
//  - the owner hears of both in the platform's messages (平台消息);
//  - the request log shows the country a call came from.
// Usage: BASE_URL=http://localhost:8080 node e2e/open_alerts.cjs   (API with EMBED_WORKER=true CF_IPCOUNTRY_TRUSTED=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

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
// the merchant's program, from here
const call = async (token, country) => {
  const r = await fetch(BASE + '/open/v1/me', { headers: { Authorization: 'Bearer ' + token, 'CF-IPCountry': country } })
  return { status: r.status, body: await r.json().catch(() => null) }
}
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const until = async (what, fn, ms = 15000) => {
  const end = Date.now() + ms
  for (;;) {
    const v = await fn()
    if (v) return v
    if (Date.now() > end) throw new Error('waited for ' + what)
    await new Promise(r => setTimeout(r, 500))
  }
}

const tag = String(Date.now()).slice(-5)
const OWNER = `e2eal${tag}`
const MERCHANT = `E2E 告警 ${tag}`
const KEY = `ERP ${tag}`

// ---- a merchant of its own, the owner with two-step sign-in, a key ----
const admin = await open({ width: 1440, height: 900 })
await admin.goto(BASE + '/admin/login')
const first = must(await api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
must(await api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: MERCHANT, branch_name: '总店', slug: `e2eal-${tag}`,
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
const made = must(await api(desk, 'POST', `${B}/open-keys`, { name: KEY, all_branches: true, perms: ['order.view'], no_expiry: true,
  password: 'demo1234' }), 'the key')
const kid = made.key.id
const token = made.token

await part('a key called from three countries, then revoked and still tried: two alerts, a red dot', async () => {
  for (const cc of ['PH', 'SG', 'JP']) must(await call(token, cc), 'a call from ' + cc)
  must(await api(desk, 'POST', `${B}/open-keys/${kid}/revoke`, { reason: '换了新的', password: 'demo1234' }), 'revoked')
  // the key's state is remembered for up to 10 seconds by each process
  await until('refused', async () => (await call(token, 'PH')).body?.error?.code === 'KEY_REVOKED', 20000)
  await call(token, 'PH')
  // the log is written every 10 seconds, the worker looks every minute
  await admin.goto(BASE + '/admin/open-api')
  const row = (kind) => admin.locator(`${tid('oa-alerts')} ${tid('oa-alert')}[data-kind="${kind}"]`).filter({ hasText: KEY })
  await until('the alerts', async () => {
    // the owner is told just after the alerts are written (tellOpenAlerts,
    // after the alert webhook): wait for that too, not only the rows
    if (await row('key_countries').count() && await row('revoked_tried').count() &&
      /已通知店主/.test(await row('key_countries').innerText())) return true
    await admin.reload()
    await admin.locator(tid('oa-alerts')).waitFor()
    return false
  }, 150000)
  const countries = (await row('key_countries').innerText())
  if (!/JP, PH, SG/.test(countries) || !/已通知店主/.test(countries)) throw new Error('the countries: ' + countries)
  const revoked = await row('revoked_tried').innerText()
  if (!/作废的密钥还在被试/.test(revoked) || !/还被试了 \d+ 次/.test(revoked)) throw new Error('the revoked key: ' + revoked)
  await admin.locator(tid('open-alerts-badge')).waitFor()
  await shot(admin, 'oal01-alerts')
  step('two alerts for the key: three countries (JP, PH, SG), revoked yet tried; the owner told; a red dot on 调用监控')
})

await part('查看 opens the key; 知道了 takes the dot off, the alert stays', async () => {
  const row = admin.locator(`${tid('oa-alert')}[data-kind="revoked_tried"]`).filter({ hasText: KEY })
  await row.locator(tid('oa-alert-open')).click()
  await admin.locator('.oa-drawer').filter({ hasText: KEY }).waitFor()
  await admin.keyboard.press('Escape')
  const badge = async () => Number((await admin.locator(tid('open-alerts-badge')).innerText().catch(() => '0')) || 0)
  const before = Number(await admin.locator(tid('oa-alerts-unread')).innerText())
  await row.locator(tid('oa-alert-read')).click()
  await row.locator(tid('oa-alert-read')).waitFor({ state: 'detached' })
  if (await row.count() !== 1) throw new Error('the alert went away')
  await until('one fewer', async () => {
    const n = Number(await admin.locator(tid('oa-alerts-unread')).innerText().catch(() => '0'))
    return n === before - 1 && await badge() === before - 1
  })
  await shot(admin, 'oal02-read')
  step('查看 opened the key; 知道了 left the alert, one less on the red dot')
})

await part('the owner reads both in 平台消息', async () => {
  await desk.goto(BASE + '/merchant/support')
  await until('the notes', async () => {
    const text = await desk.locator('body').innerText()
    if (text.includes(`密钥「${KEY}」1 小时内从 3 个国家调用`) && text.includes(`已经作废的密钥「${KEY}」`)) return true
    await desk.reload()
    await desk.waitForTimeout(1000)
    return false
  }, 30000)
  await shot(desk, 'oal03-owner')
  step('平台消息: the owner told of the countries and the revoked key')
})

await part('the request log shows the country', async () => {
  await admin.goto(BASE + `/admin/open-api?tab=requests&key_id=${kid}`)
  const r = admin.locator('table.data tbody tr').filter({ hasText: '/open/v1/me' }).first()
  await r.waitFor()
  await r.click()
  await admin.locator('dd.mono').filter({ hasText: /· (PH|SG|JP)/ }).first().waitFor()
  step('请求记录: where a call came from, as the CDN said')
})

await browser.close()
if (errors.length) { console.log(errors.join('\n')); if (!SOFT) process.exit(1) }
if (failed.length) { console.log(`${failed.length} of ${parts} parts failed: ${failed.join('; ')}`); process.exit(1) }
console.log('open api alerts: all good')
})().catch(e => { console.error(e); process.exit(1) })
