// The platform's fee, the fourth batch (docs/PLATFORM_FEE_DESIGN.md §13.4):
// a merchant of its own with two stores. A customer's order from the mall is
// picked up at 总店: 5% of it is owed. The head office's 财务 → 平台服务费
// shows the merchant's one book, the order's fee with its store, nothing for
// BGC 店, and gives the lines, the months and the payments as Excel; the
// boss pays there, the platform confirms, nothing is owed. At 总店 the
// store's own page says the fees are settled by the head office and leads
// there; its 店铺链接 page says what an order through the link is charged.
// The platform reads where the merchant's orders are placed.
// Every amount on a page is the server's (FW10).
// Usage: BASE_URL=http://localhost:8080 node e2e/platform_fee_hq.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json',
    'Idempotency-Key': 'fhq-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${JSON.stringify(want)}, got ${JSON.stringify(got)}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const text = async (page, sel) => (await page.locator(sel).first().innerText()).replace(/\s+/g, ' ').trim()
// the amount a page shows, in cents, whatever the money's sign and separators
const cents = (s) => Math.round(parseFloat(s.replace(/[^0-9.]/g, '')) * 100)
// a file a page links to, read with the page's own sign-in: an Excel file is a zip
async function file(page, sel, what) {
  const href = await page.locator(sel).first().getAttribute('href')
  ok(/format=xlsx/.test(href) && /lang=zh/.test(href), `${what}: the link is ${href}`)
  const r = await page.request.get(BASE + href)
  expect(r.status(), 200, what)
  const body = await r.body()
  ok(body.length > 500 && body.subarray(0, 2).toString() === 'PK' && /\.xlsx/.test(r.headers()['content-disposition'] || ''), `${what} is no Excel file`)
  return href
}
const tag = String(Date.now()).slice(-6)
const OWNER = `e2efhq${tag}`
const CHAIN = `E2E 服务费总部 ${tag}`
const mainSlug = `e2efhq-${tag}`

// ---- the platform makes a merchant with two stores, and an account to be paid into ----
const admin = await open({ width: 1366, height: 900 })
await admin.goto(BASE + '/admin/login')
// sign-ins are rate limited: the scripts before this one may have used them up
async function patient(page, call, what) {
  for (let i = 0; ; i++) {
    const r = await call()
    if (r.status !== 429 || i >= 6) return must(r, what)
    await page.waitForTimeout(10000)
  }
}
const first = await patient(admin, () => api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
await patient(admin, () => api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: CHAIN, branch_name: '总店', slug: mainSlug,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '冯老板' } }), 'the merchant')
const mid = m.merchant_id, mainID = m.branch_id
const bgcID = must(await api(admin, 'POST', `/admin/merchants/${mid}/branches`, { name: 'BGC 店', slug: `e2efhq-bgc-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP' }), 'BGC 店').id
const title = 'GCash 总部 ' + tag
const acct = must(await api(admin, 'POST', '/admin/fees/pay-accounts', { country: 'PH', title, holder: 'Hippo Order Inc.',
  account_no: '0917 000 4321', active: true }), 'the account to pay into').account

async function signIn(user, viewport = { width: 1440, height: 900 }) {
  const page = await open(viewport)
  await page.goto(BASE + '/login')
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().includes('/auth/login') && r.request().method() === 'POST')
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 6) break
    await page.waitForTimeout(10000)
  }
  await page.waitForURL(u => !u.pathname.endsWith('/login'))
  return page
}
try {
  // ---- 总店 open all day for pickup, one thing on sale ----
  const boss = await signIn(OWNER)
  await boss.waitForURL('**/login/pick**')
  for (const [id, name] of [[mainID, '总店'], [bgcID, 'BGC 店']]) {
    must(await api(boss, 'PUT', `/merchant/branches/${id}/settings`, { name, accept_timeout_minutes: 10, delivery_enabled: true, pickup_enabled: true,
      open_time: '00:00', close_time: '00:00' }), `${name} settings`)
  }
  const cat = must(await api(boss, 'POST', `/merchant/branches/${mainID}/categories`, { name: '招牌' }), 'the category').id
  must(await api(boss, 'POST', `/merchant/branches/${mainID}/items`, { category_id: cat, name: '招牌牛腩饭', price: 24000, published: true,
    needs_prep: true, delivery_available: true, pickup_available: true }), 'the item')

  // ---- a customer's order from the mall, picked up: 240.00 × 5% = 12.00 owed ----
  const cust = await open({ width: 390, height: 844 })
  await cust.goto(BASE + `/s/${mainSlug}`)
  await cust.waitForSelector('.item')
  await cust.click('.item:has-text("招牌牛腩饭") .stepper button.fill')
  await cust.click('.cartbar .btn.primary')
  await customerLogin(cust, null, { pickup: true })
  await cust.fill('input[autocomplete=name]', '陈小姐')
  await cust.locator('.bottombar .btn.primary').click()
  await cust.waitForURL('**/o/**')
  const no = (await cust.locator(tid('order-no')).innerText()).trim()
  await cust.context().close()
  let o = must(await api(boss, 'GET', `/merchant/branches/${mainID}/orders?scope=active`), 'the orders').orders.find(x => x.public_no === no)
  o = must(await api(boss, 'POST', `/merchant/orders/${o.id}/accept`, { expected_version: o.version }), 'accept')
  for (const it of o.items.filter(i => i.needs_prep)) o = must(await api(boss, 'POST', `/kitchen/items/${it.id}/ready`, {}), 'ready')
  o = must(await api(boss, 'POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version }), 'pack')
  must(await api(boss, 'POST', `/merchant/orders/${o.id}/handoff`, { expected_version: 0 }), 'handed over')
  const book = async () => {
    const s = must(await api(boss, 'GET', `/hq/${mid}/fees`), 'the book')
    return { sum: s, ...(s.books.find(b => b.currency === 'PHP') || { due: 0, waiting: 0 }) }
  }
  const owed = (await book()).due
  expect(owed, 1200, 'a mall order of 240.00 owes 5%')
  step(`a customer's order from the mall (${no}) is picked up at 总店: 12.00 is owed`)

  // ---- the head office: 财务 → 平台服务费 ----
  await boss.goto(BASE + '/login/pick')
  await boss.click(tid('pick-hq'))
  await boss.locator(tid('hq-home')).waitFor()
  await boss.click(tid('hq-nav-fees'))
  await boss.waitForSelector(tid('fees-cards'))
  expect(cents(await text(boss, `${tid('fees-due')} .v`)), owed, 'the head office: owed')
  ok(/整个商户/.test(await text(boss, tid('fees-page'))), 'the page says the book is the whole merchant\'s')
  expect(await boss.locator(tid('fees-chain')).count(), 0, 'no "settled by the head office" at the head office itself')
  const line = boss.locator(`${tid('fees-line')}:has-text("${no}")`)
  await line.waitFor()
  expect(await text(boss, `${tid('fees-line')}:has-text("${no}") ${tid('fees-line-store')}`), '总店', 'the line names its store')
  ok(/5%/.test(await line.innerText()) && /商城/.test(await line.innerText()), 'the line: a mall order at 5%: ' + await line.innerText())
  await shot(boss, 'feehq1-head-office')
  // one store's fees
  await boss.selectOption(tid('fees-store'), String(bgcID))
  await boss.waitForFunction((n) => !document.body.innerText.includes(n), no)
  expect(await boss.locator(tid('fees-line')).count(), 0, 'BGC 店 has no orders')
  ok(new RegExp(`branch_id=${bgcID}`).test(await file(boss, tid('fees-lines-file'), 'BGC 店\'s lines as a file')), 'the file is the store picked')
  await boss.selectOption(tid('fees-store'), String(mainID))
  await line.waitFor()
  await boss.selectOption(tid('fees-store'), '0')
  await line.waitFor()
  ok(new RegExp(`/hq/${mid}/fees/lines`).test(await file(boss, tid('fees-lines-file'), 'the lines as a file')), 'the lines are the head office\'s')
  await boss.click(tid('fees-tab-statements'))
  await file(boss, tid('fees-statements-file'), 'the months as a file')
  step('the head office reads the merchant\'s one book: the order\'s fee with its store, nothing for BGC 店; the lines and the months come as Excel')

  // ---- the boss pays at the head office; the platform confirms ----
  await boss.click(tid('fees-pay'))
  await boss.waitForSelector(tid('fee-pay-account'))
  await boss.locator(`${tid('fee-pay-way')}:has-text("${title}")`).click()
  ok((await text(boss, tid('fee-pay-memo'))).includes('M-' + mid), 'the note to write on the transfer')
  expect(cents(await text(boss, tid('fee-pay-owed'))), owed, 'the sheet: owed now')
  const picture = await boss.screenshot({ type: 'jpeg', quality: 70, clip: { x: 0, y: 0, width: 640, height: 480 } })
  await boss.fill(tid('fee-pay-ref'), 'HQ88')
  await boss.setInputFiles(tid('fee-pay-photo'), { name: 'p.jpg', mimeType: 'image/jpeg', buffer: picture })
  await boss.waitForSelector(tid('fee-pay-shot'))
  await boss.click(tid('fee-pay-submit'))
  await boss.waitForSelector(tid('fees-notice'))
  await boss.waitForSelector(tid('fees-waiting'))
  const mine = boss.locator(`${tid('fee-payment')}[data-status=submitted]:has-text("HQ88")`).first()
  await mine.waitFor()
  await shot(boss, 'feehq2-paid-at-head-office')
  await file(boss, tid('fees-payments-file'), 'the payments as a file')
  let b = await book()
  expect(JSON.stringify([b.due, b.waiting, b.waiting_amount]), JSON.stringify([owed, 1, owed]), 'sent in: nothing booked yet')
  const sent = must(await api(admin, 'GET', `/admin/fees/payments?merchant_id=${mid}&status=submitted`), 'the platform\'s list').payments
  expect(sent.length, 1, 'the platform has the payment')
  must(await api(admin, 'POST', `/admin/fees/payments/${sent[0].id}/confirm`, {}), 'confirmed')
  b = await book()
  expect(JSON.stringify([b.due, b.waiting]), JSON.stringify([0, 0]), 'confirmed: nothing owed')
  await boss.reload()
  await boss.waitForSelector(tid('fees-cards'))
  expect(cents(await text(boss, `${tid('fees-due')} .v`)), 0, 'the head office: nothing owed')
  await boss.locator(`${tid('fees-line')}[data-kind=fee_pay]`).first().waitFor()
  step('the boss says 12.00 was transferred, at the head office; the platform confirms it and nothing is owed')

  // ---- 总店's own page: settled by the head office; its link page says the rates ----
  await boss.goto(BASE + '/login/pick')
  await boss.click(`${tid('pick-row')}[data-branch="${mainID}"]`)
  await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
  await boss.goto(BASE + '/merchant/fees')
  await boss.waitForSelector(tid('fees-cards'))
  const note = await text(boss, tid('fees-chain'))
  ok(/2 家门店/.test(note) && /总部/.test(note), 'the store\'s page: ' + note)
  await boss.locator(`${tid('fees-line')}:has-text("${no}")`).waitFor()
  expect(await boss.locator(tid('fees-store')).count(), 0, 'a store\'s page has no store to pick')
  await file(boss, tid('fees-lines-file'), 'the store\'s lines as a file')
  await shot(boss, 'feehq3-store-page')
  await boss.goto(BASE + '/merchant/site-link')
  const said = await text(boss, tid('sl-fee'))
  ok(/0\.5%/.test(said) && /5%/.test(said.replace('0.5%', '')), 'the link page says both rates: ' + said)
  await shot(boss, 'feehq4-link-page')
  await boss.click(tid('sl-fee-more'))
  await boss.waitForURL('**/merchant/fees')
  await boss.goto(BASE + '/merchant/fees')
  await boss.waitForSelector(tid('fees-chain'))
  await boss.click(tid('fees-office'))
  await boss.waitForURL(u => u.pathname.startsWith('/hq'))
  step('总店\'s own page says the fees are settled by the head office and leads there; the 店铺链接 page says 0.5% through the link, 5% from the mall')

  // ---- the platform: where the merchant's orders are placed ----
  await admin.goto(BASE + '/admin/fees?tab=sources')
  await admin.waitForSelector(tid('afee-sources-tab'))
  await admin.fill(tid('afee-src-q'), CHAIN)
  const row = admin.locator(`${tid('afee-source')}[data-merchant="${mid}"]`)
  await row.waitFor()
  ok(/1/.test(await row.locator(tid('afee-src-mall')).innerText()) && /240/.test(await row.locator(tid('afee-src-mall')).innerText()),
    'one mall order of 240.00: ' + await row.locator(tid('afee-src-mall')).innerText())
  expect((await row.locator(tid('afee-src-share')).innerText()).trim(), '100%', 'all of them from the mall')
  expect(await row.locator(tid('afee-src-watch')).count(), 0, 'nothing to look at')
  ok(/10/.test(await text(admin, tid('afee-src-rule'))) && /20/.test(await text(admin, tid('afee-src-rule'))), 'the rule is written out')
  await admin.selectOption(tid('afee-src-days'), '7')
  await admin.waitForResponse(r => /\/admin\/fees\/sources\?.*days=7/.test(r.url()))
  await row.waitFor()
  ok(/days=7/.test(await file(admin, tid('afee-src-file'), 'the sources as a file')), 'the file is of the days picked')
  await shot(admin, 'feehq5-admin-sources')
  await admin.goto(BASE + '/admin/fees')
  await file(admin, tid('afee-merchants-file'), 'the merchants as a file')
  step('the platform reads where the merchant\'s orders are placed (1 from the mall, 100%), by 7, 30 or 90 days, and takes its lists as Excel')
} finally {
  // the account is this script's own: later scripts are not offered it
  await api(admin, 'POST', `/admin/fees/pay-accounts/${acct.id}`, { country: 'PH', title, holder: 'Hippo Order Inc.', account_no: '0917 000 4321', active: false }).catch(() => {})
  await browser.close()
}
if (errors.length) throw new Error('browser errors:\n' + errors.join('\n'))
console.log('platform fee head office: all good')
})().catch(e => { console.error(e); process.exit(1) })
