// The open API, batch 1 (docs/OPEN_API_DESIGN.md §5.2, §9), in a real
// browser, at a merchant of its own:
//  - the owner's 设置 › 开放接口: no key before two-step sign-in, which is
//    turned on from the page; a key made with 查看订单 only, shown once with
//    a curl line to try; the key reads orders and is refused members (403);
//  - 调用记录 lists the calls, 4xx picks out the refusal, a row opens on
//    its request id; the limits panel counts them;
//  - the platform's 开放平台: the key among the callers, its drawer, a
//    pause with a reason the owner sees (403 KEY_PAUSED), resumed; a rule of
//    1 a second for the key's reads limits the second call (429), removed;
//    API 监控 shows the open API on its own;
//  - 换一把新的: the old key works on with its end shown, the new one works;
//    作废: the key is refused (401); 开发文档 lists the routes;
//  - a second store makes a head office: 总部 › 开放接口 leads to the
//    keys, where the boss ticks 商品库 for one (总部 in the list); it reads
//    /api/v1/hq/…/items, is refused the roles and the promotions (403).
// Usage: BASE_URL=http://localhost:8080 node e2e/open_api.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
// SOFT=1 goes on after a part fails and says which did; without it the first
// failure stops the run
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
  // the refusals the test asks for show in the console as failed loads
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
// a call to the open API with a key, as the merchant's own software makes it
async function call(token, path) {
  const r = await fetch(BASE + '/open/v1' + path, { headers: { Authorization: 'Bearer ' + token } })
  return { status: r.status, body: await r.json().catch(() => null), headers: r.headers }
}
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const until = async (what, fn, ms = 10000) => {
  const end = Date.now() + ms
  for (;;) {
    const v = await fn()
    if (v) return v
    if (Date.now() > end) throw new Error('waited for ' + what)
    await new Promise(r => setTimeout(r, 250))
  }
}

const tag = String(Date.now()).slice(-5)
const OWNER = `e2eoa${tag}`
const KEY = `ERP 同步 ${tag}`

// ---- a merchant of its own ----
const admin = await open({ width: 1440, height: 900 })
await admin.goto(BASE + '/admin/login')
const first = must(await api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
must(await api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 开放接口 ${tag}`, branch_name: '总店', slug: `e2eoa-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '老板' } }), 'the merchant')
const bid = m.branch_id

const desk = await open({ width: 1440, height: 900 })
await login(desk, OWNER)
let token = '', keyId = 0

// 商家 API 的开关 (docs/MERCHANT_FEATURES_DESIGN.md §22.6): in 进阶功能 › 主要模块, off until the owner turns it on
const apiRow = desk.locator(`.gj-group[data-group="main"] ${tid('feature-row')}[data-feature="open_api"]`)
await part('商家 API is off till the owner turns it on', async () => {
  await desk.goto(BASE + '/merchant/features')
  await apiRow.waitFor()
  expect(await apiRow.getAttribute('data-on'), 'false', '商家 API of a store that never switched it')
  expect((await apiRow.locator('b').textContent()).trim(), '商家 API（开放接口）', 'its name')
  expect(await desk.locator(tid('nav-open-api')).count() + await desk.locator(tid('nav-settings-fold')).count(), 0, 'nothing of it in the menu')
  await shot(desk, 'oap00-switch-off')
  await apiRow.locator(tid('feature-switch')).click()
  const card = desk.locator(tid('feature-on-card') + '[data-feature="open_api"]')
  await card.locator(tid('feature-on-go')).click()
  await card.waitFor({ state: 'detached' })
  await desk.locator(`${tid('feature-row')}[data-feature="open_api"][data-on="true"]`).waitFor()
  step('进阶功能 › 主要模块 has 商家 API（开放接口）, off; the owner turns it on')
})

await part('two-step sign-in first, then a key shown once', async () => {
  await desk.goto(BASE + '/merchant/settings')
  // 设置 opens by itself while 开放接口 is new
  await desk.click(tid('nav-open-api'))
  await desk.waitForURL('**/merchant/open-api')
  await desk.locator(tid('oa-two-step')).waitFor()
  expect(await desk.locator(tid('oa-new')).isDisabled(), true, '新建密钥 before two-step sign-in')
  await shot(desk, 'oap01-two-step-first')
  await desk.click(tid('oa-two-step-open'))
  await desk.click(tid('two-step-start'))
  // OTP_DEV_ECHO fills the code in
  await until('the code', async () => (await desk.inputValue(tid('two-step-code'))).length === 6)
  await desk.fill(tid('two-step-password'), 'demo1234')
  await desk.click(tid('two-step-save'))
  await desk.click(tid('backup-codes-done'))
  await desk.locator('.drawer-mask').click({ position: { x: 5, y: 5 } })
  await desk.locator(tid('oa-two-step')).waitFor({ state: 'detached' })
  step('新建密钥 waits for two-step sign-in, turned on from the page')

  await desk.click(tid('oa-new'))
  const form = desk.locator(tid('oa-form'))
  await form.locator(tid('oa-f-name')).fill(KEY)
  await form.locator('[data-perm="order.view"] input').check()
  expect(await desk.locator(tid('oa-f-money')).isChecked(), false, 'money off by default')
  expect(await desk.locator(tid('oa-f-pii')).isChecked(), false, 'customer contacts off by default')
  await shot(desk, 'oap02-new-key')
  await form.locator(tid('oa-f-password')).fill('demo1234')
  await form.locator(tid('oa-f-save')).click()
  const shown = desk.locator(tid('oa-shown'))
  await shown.waitFor()
  token = await desk.inputValue(tid('oa-token'))
  if (!/^hm_(live|test)_[0-9A-Za-z]{40}$/.test(token)) throw new Error('the key: ' + token)
  const curl = await desk.textContent(tid('oa-curl'))
  if (!curl.includes(`/open/v1/stores/${bid}/orders`) || !curl.includes(token)) throw new Error('the curl line: ' + curl)
  await shot(desk, 'oap03-key-shown')
  await desk.click(tid('oa-done'))
  await shown.waitFor({ state: 'detached' })
  const row = desk.locator(`${tid('oa-keys')} tr:has-text("${KEY}")`)
  keyId = Number(await row.getAttribute('data-key'))
  expect(await row.locator(tid('oa-hint')).textContent(), token.slice(0, 8) + '…' + token.slice(-4), 'the hint in the list')
  expect(await desk.locator(tid('oa-token')).count(), 0, 'the key after the window closed')
  step('a key with 查看订单 only, shown once with a curl line; the list shows only its end')
})

await part('the key reads orders, is refused members, and the calls are in the log', async () => {
  // the limits panel counts the key's calls in this 15 minutes of the clock
  // (:00, :15, :30, :45); calls made just before a new one are counted in the
  // last, so start well inside one (the log below takes up to 30 seconds)
  const quarterLeft = () => 900e3 - Date.now() % 900e3
  if (quarterLeft() < 90e3) await new Promise(r => setTimeout(r, quarterLeft() + 2000))
  const orders = await call(token, `/stores/${bid}/orders`)
  expect(orders.status, 200, 'orders with the key')
  if (!orders.headers.get('ratelimit')) throw new Error('no RateLimit header')
  const members = await call(token, `/stores/${bid}/members`)
  expect(members.status, 403, 'members with the key')
  expect(members.body?.error?.code, 'FORBIDDEN', 'the refusal')
  await desk.click(tid('oa-tab-records'))
  const rows = desk.locator(`${tid('oa-records')} tr.oa-row`)
  await desk.selectOption(tid('oa-rec-range'), '1h')
  // the log is written every 10 seconds
  await until('the two calls', async () => {
    if ((await rows.count()) >= 2) return true
    await desk.click(tid('oa-rec-refresh'))
    await desk.waitForTimeout(1000)
    return false
  }, 30000)
  await desk.selectOption(tid('oa-rec-status'), '4')
  await until('only the refusal', async () => (await rows.count()) === 1 && (await rows.first().getAttribute('data-status')) === '403')
  await rows.first().click()
  const detail = desk.locator(tid('oa-rec-detail'))
  await detail.waitFor()
  if (!(await detail.textContent()).includes(members.headers.get('x-request-id'))) throw new Error('the request id in the row')
  await shot(desk, 'oap04-call-log')
  await desk.click(tid('oa-tab-keys'))
  const quarter = await until('the limits panel', async () => {
    const n = await desk.locator(tid('oa-use-quarter')).textContent().catch(() => null)
    return n && Number(n.replace(/,/g, '')) >= 2 ? n : null
  })
  step(`orders 200, members 403, both in 调用记录 (4xx picks the refusal, its request id); ${quarter} counted this 15 minutes`)
})

await part('商家 API off: the key reaches the store no more; on again, the same key works', async () => {
  await desk.goto(BASE + '/merchant/features')
  await apiRow.locator(tid('feature-switch')).click()
  const card = desk.locator(tid('feature-off-card') + '[data-feature="open_api"]')
  const said = card.locator(`${tid('feature-block')}[data-kind="keys_live"]`)
  await said.waitFor()
  if (!(await said.textContent()).includes(KEY)) throw new Error('the card names the key: ' + await said.textContent())
  await shot(desk, 'oap04b-switch-off-card')
  await card.locator(tid('feature-off-go')).click()
  await card.waitFor({ state: 'detached' })
  await desk.locator(tid('nav-open-api')).waitFor({ state: 'detached' })
  const held = await call(token, `/stores/${bid}/orders`)
  expect(`${held.status} ${held.body?.error?.code} ${held.body?.error?.details?.feature}`, '403 FEATURE_OFF open_api', 'the key while it is off')
  must(await api(desk, 'POST', `/merchant/branches/${bid}/features/open_api`, { on: true }), 'on again')
  expect((await call(token, `/stores/${bid}/orders`)).status, 200, 'the same key once it is on')
  step('turned off, its card names the key, the menu loses 开放接口 and the key answers 403 FEATURE_OFF; on again, the same key works')
})

await part('the platform sees the key, pauses it and limits it', async () => {
  await admin.goto(BASE + `/admin/open-api?tab=callers`)
  await admin.fill(tid('oa-callers-q'), KEY)
  await admin.press(tid('oa-callers-q'), 'Enter')
  const row = admin.locator(`${tid('oa-callers')} tr[data-key="${keyId}"]`)
  await row.waitFor()
  await row.click()
  const drawer = admin.locator(tid('oa-caller'))
  await drawer.waitFor()
  await drawer.locator(tid('oa-caller-use')).waitFor()
  await until('both answers in the codes', async () => /403/.test(await drawer.locator(tid('oa-caller-codes')).textContent()))
  await shot(admin, 'oap05-platform-caller')
  await drawer.locator(tid('oa-caller-reason')).fill('调用太频繁，先停一下')
  await drawer.locator(tid('oa-caller-pause')).click()
  await drawer.locator(tid('oa-caller-resume')).waitFor()
  const paused = await call(token, `/stores/${bid}/orders`)
  expect(paused.status, 403, 'a paused key')
  expect(paused.body?.error?.code, 'KEY_PAUSED', 'the refusal of a paused key')
  await desk.goto(BASE + '/merchant/open-api')
  await desk.locator(`tr[data-key="${keyId}"][data-state="paused"]`).waitFor()
  if (!(await desk.textContent(`tr[data-key="${keyId}"] ${tid('oa-pause-why')}`)).includes('调用太频繁')) throw new Error('the owner does not see why')
  await shot(desk, 'oap06-owner-sees-pause')
  await drawer.locator(tid('oa-caller-reason')).fill('已经和商家说好了')
  await drawer.locator(tid('oa-caller-resume')).click()
  await drawer.locator(tid('oa-caller-pause')).waitFor()
  expect((await call(token, `/stores/${bid}/orders`)).status, 200, 'the key resumed')
  step('开放平台: the key among the callers; paused with a reason the owner sees (403 KEY_PAUSED); resumed')

  await admin.goto(BASE + `/admin/open-limits?scope=key&id=${keyId}`)
  const form = admin.locator(tid('ol-form'))
  await form.waitFor()
  expect(await form.locator(tid('ol-scope-id')).inputValue(), String(keyId), 'the key from the caller')
  await form.locator(tid('ol-layer')).selectOption('read')
  await form.locator(tid('ol-rate')).fill('1')
  await form.locator(tid('ol-burst')).fill('1')
  await form.locator(tid('ol-save')).click()
  await admin.locator(tid(`ol-remove-key-${keyId}-read`)).waitFor()
  await shot(admin, 'oap07-limit-rule')
  const a = await call(token, `/stores/${bid}/orders`), b = await call(token, `/stores/${bid}/orders`)
  expect(a.status, 200, 'the first call under 1 a second')
  expect(b.status, 429, 'the second call under 1 a second')
  if (!b.headers.get('retry-after')) throw new Error('no Retry-After on 429')
  await admin.click(tid(`ol-remove-key-${keyId}-read`))
  await admin.locator(tid(`ol-remove-key-${keyId}-read`)).waitFor({ state: 'detached' })
  step('额度规则: 1 a second for the key\'s reads limits the second call (429, Retry-After); removed')

  // 0 is no limit for the 15 minutes; at a time is at least one (review a8647ba A-9)
  await admin.click(tid('ol-add'))
  await form.waitFor()
  await form.locator(tid('ol-layer')).selectOption('quarter')
  if (!(await form.locator(tid('ol-zero-hint')).textContent()).includes('不限')) throw new Error('no hint that 0 is no limit')
  await form.locator(tid('ol-layer')).selectOption('concurrent')
  if (!(await form.locator(tid('ol-zero-hint')).textContent()).includes('至少 1')) throw new Error('no hint that at a time is at least 1')
  await form.locator(tid('ol-rate')).fill('0')
  await form.locator(tid('ol-scope-id')).fill(String(keyId))
  await form.locator(tid('ol-save')).click()
  await form.locator('.banner.bad').waitFor()
  step('额度规则: 0 = 不限 said for the 15 minutes; at a time 0 refused (at least 1)')

  // a rate that is no whole number is said by the page and not sent: read
  // with Number() it went as null and was kept as 0, "no limit" on the 15
  // minutes (review 21f1e0c F13-1)
  await form.locator(tid('ol-layer')).selectOption('quarter')
  await form.locator(tid('ol-rate')).fill('5,000')
  await form.locator(tid('ol-save')).click()
  await until('"5,000" refused by the page', async () => (await form.locator('.banner.bad').textContent()).includes('整数'))
  if (await admin.locator(tid(`ol-remove-key-${keyId}-quarter`)).count()) throw new Error('a rule was made of "5,000"')
  step('额度规则: a rate written "5,000" is refused by the page, no rule made')

  // the request log of one caller starts afresh: page 1, the other filters
  // cleared (review a8647ba G-3)
  await admin.goto(BASE + '/admin/open-api?tab=requests')
  await admin.locator(tid('oa-requests')).waitFor()
  await admin.fill(tid('oa-req-code'), 'NO_SUCH_CODE')
  await admin.click(tid('oa-req-find'))
  await until('nothing with that code', async () => (await admin.locator(`${tid('oa-requests')} tbody tr[data-status]`).count()) === 0)
  await admin.click(tid('oa-tab-callers'))
  await admin.fill(tid('oa-callers-q'), KEY)
  await admin.press(tid('oa-callers-q'), 'Enter')
  await admin.locator(`${tid('oa-callers')} tr[data-key="${keyId}"]`).click()
  await admin.locator(tid('oa-caller-requests')).click()
  await until('the key\'s calls', async () => (await admin.locator(`${tid('oa-requests')} tbody tr[data-status]`).count()) > 0, 40000)
  expect(await admin.inputValue(tid('oa-req-code')), '', 'the code filter cleared')
  step('调用记录 from a caller: its calls, not the code typed before')

  await admin.goto(BASE + '/admin/api')
  await admin.locator(tid('api-source')).waitFor()
  const metrics = admin.waitForResponse(r => r.url().includes('/admin/metrics/api') && r.url().includes('source=open'))
  await admin.selectOption(tid('api-source'), 'open')
  expect((await metrics).status(), 200, 'API 监控 of the open API')
  await shot(admin, 'oap08-api-monitor-open')
  step('API 监控 picks the open API on its own')
})

await part('a key replaced works on a day; revoked it is refused', async () => {
  await desk.goto(BASE + '/merchant/open-api')
  // a key about to expire is marked (评估 96a6f25 第 4 批): none while its
  // end is a year off; set to a week from now, "还有 N 天到期"
  await desk.locator(`tr[data-key="${keyId}"]`).waitFor()
  if (await desk.locator(`tr[data-key="${keyId}"] ${tid('oa-expiring')}`).count()) throw new Error('a key a year from its end is marked')
  await desk.click(`tr[data-key="${keyId}"] ${tid('oa-edit')}`)
  const editing = desk.locator(tid('oa-form'))
  await editing.waitFor()
  await desk.selectOption(tid('oa-f-expiry'), 'date')
  const week = new Date(Date.now() + 7 * 86400000)
  await desk.fill(tid('oa-f-date'), `${week.getFullYear()}-${String(week.getMonth() + 1).padStart(2, '0')}-${String(week.getDate()).padStart(2, '0')}`)
  await desk.fill(tid('oa-f-password'), 'demo1234')
  await editing.locator(tid('oa-f-save')).click()
  const mark = desk.locator(`tr[data-key="${keyId}"] ${tid('oa-expiring')}`)
  await mark.waitFor()
  if (!/还有 [78] 天到期/.test(await mark.textContent())) throw new Error(`the mark of a key a week from its end: ${await mark.textContent()}`)
  if (await desk.locator(`tr[data-key="${keyId}"] ${tid('oa-unused')}`).count()) throw new Error('a key used today is marked unused')
  await shot(desk, 'oap08b-expiring')
  step('a key a week from its end is marked 还有 N 天到期')

  // a read-only key (评估 96a6f25 第 6 批): ticked, 动钱 cannot be; the list
  // marks it 只读; it reads as before and every write answers 403 read_only
  await desk.click(`tr[data-key="${keyId}"] ${tid('oa-edit')}`)
  await editing.waitFor()
  expect(await desk.locator(tid('oa-f-readonly')).isChecked(), false, 'read-only off by default')
  await desk.check(tid('oa-f-readonly'))
  expect(await desk.locator(tid('oa-f-money')).isDisabled(), true, '动钱 cannot be ticked on a read-only key')
  await shot(desk, 'oap08c-read-only')
  await desk.fill(tid('oa-f-password'), 'demo1234')
  await editing.locator(tid('oa-f-save')).click()
  await desk.locator(`tr[data-key="${keyId}"] ${tid('oa-readonly')}`).waitFor()
  expect((await call(token, `/stores/${bid}/orders`)).status, 200, 'a read-only key reads')
  const write = await fetch(`${BASE}/open/v1/orders/1/accept`, { method: 'POST', body: '{}',
    headers: { Authorization: 'Bearer ' + token, 'Idempotency-Key': `e2e-read-only-${tag}`, 'Content-Type': 'application/json' } })
  const refused = await write.json().catch(() => null)
  if (write.status !== 403 || refused?.error?.code !== 'KEY_NOT_ALLOWED' || refused?.error?.details?.why !== 'read_only') {
    throw new Error(`a write with a read-only key: ${write.status} ${JSON.stringify(refused)}`)
  }
  step('只读: the list marks the key, it reads as before and a write answers 403 KEY_NOT_ALLOWED (read_only)')

  await desk.click(`tr[data-key="${keyId}"] ${tid('oa-rotate')}`)
  await desk.fill(tid('oa-ask-password'), 'demo1234')
  await desk.click(tid('oa-ask-go'))
  await desk.locator(tid('oa-shown')).waitFor()
  await desk.locator(tid('oa-rot-old')).waitFor()
  const fresh = await desk.inputValue(tid('oa-token'))
  if (fresh === token) throw new Error('the same key again')
  await desk.click(tid('oa-done'))
  await desk.locator(`tr[data-key="${keyId}"] ${tid('oa-old')}`).waitFor()
  expect((await call(token, `/stores/${bid}/orders`)).status, 200, 'the old key the day after it was replaced')
  expect((await call(fresh, `/stores/${bid}/orders`)).status, 200, 'the new key')
  await shot(desk, 'oap09-replaced')
  step('换一把新的: the new key works and the old one too, its end shown')

  await desk.click(`tr[data-key="${keyId}"] ${tid('oa-revoke')}`)
  await desk.fill(tid('oa-ask-reason'), '换了新的 ERP')
  await desk.fill(tid('oa-ask-password'), 'demo1234')
  await desk.click(tid('oa-ask-go'))
  await desk.locator(`tr[data-key="${keyId}"][data-state="revoked"]`).waitFor()
  expect((await call(fresh, `/stores/${bid}/orders`)).status, 401, 'a revoked key')
  step('作废: the key is refused at once (401)')

  await desk.click(tid('oa-tab-docs'))
  const routes = desk.locator(`${tid('oa-routes')} tbody tr`)
  await until('the routes', async () => (await routes.count()) > 10)
  if (!(await desk.textContent(tid('oa-routes'))).includes('/stores/{store}/orders')) throw new Error('no orders route in the docs')
  // the whole docs are on the developers' page (batch 6)
  if ((await desk.getAttribute(tid('oa-devpage'), 'href')) !== '/developers') throw new Error('no link to /developers')
  await shot(desk, 'oap10-docs')
  step('开发文档 lists the routes from openapi.json')
})

await part('the boss of a chain gives a key head office work', async () => {
  must(await api(admin, 'POST', `/admin/merchants/${m.merchant_id}/branches`, { name: '二店', slug: `e2eoa2-${tag}` }), 'a second store')
  // from the second store on there is a head office; its 设置 leads to the keys
  await desk.goto(BASE + '/hq')
  await desk.click(tid('hq-nav-open-api'))
  await desk.waitForURL('**/merchant/open-api')
  await desk.click(tid('oa-new'))
  const form = desk.locator(tid('oa-form'))
  await form.locator(tid('oa-f-hq')).waitFor()
  // the second store has 商家 API off: ticked, the form says the key does not reach it
  expect(await form.locator(tid('oa-f-api-off')).count(), 0, 'nothing said of the store that has it on')
  await form.locator(tid('oa-f-all')).click()
  if (!(await form.locator(tid('oa-f-api-off')).textContent()).includes('二店')) throw new Error('the form names the store that has it off')
  await form.locator(tid('oa-f-all')).click()
  await form.locator(tid('oa-f-name')).fill(`${KEY} 总部`)
  await form.locator('[data-perm="menu.edit"] input').check()
  await form.locator('[data-hq="hq.items"] input').check()
  await shot(desk, 'oap11-hq-key')
  await form.locator(tid('oa-f-password')).fill('demo1234')
  await form.locator(tid('oa-f-save')).click()
  await desk.locator(tid('oa-shown')).waitFor()
  const hqToken = await desk.inputValue(tid('oa-token'))
  await desk.click(tid('oa-done'))
  await desk.locator(`${tid('oa-keys')} tr:has-text("${KEY} 总部") ${tid('oa-hq')}`).waitFor()
  step('总部 › 开放接口: the boss ticks 商品库 for a key, the list marks it 总部')

  const hq = async (path) => {
    const r = await fetch(`${BASE}/api/v1/hq/${m.merchant_id}${path}`, { headers: { Authorization: 'Bearer ' + hqToken } })
    return { status: r.status, body: await r.json().catch(() => null) }
  }
  expect((await hq('/items')).status, 200, 'the head office goods with the key')
  const roles = await hq('/roles')
  expect(`${roles.status} ${roles.body?.error?.details?.why}`, '403 never', 'the head office roles with the key')
  expect((await hq('/promotions')).status, 403, 'promotions, not ticked')
  step('the key reads the head office goods; roles never, promotions not ticked (403)')
})

await browser.close()
if (errors.length) { console.log(errors.join('\n')); process.exitCode = 1 }
if (failed.length) { console.log(`${failed.length} of ${parts} parts failed: ${failed.join(' · ')}`); process.exitCode = 1 }
})().catch(e => { console.error(e); process.exit(1) })
