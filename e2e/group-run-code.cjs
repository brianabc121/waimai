// 店铺拼单码 (docs/MERCHANT_GROUP_ORDER_DESIGN.md SJ31, mockup 08): the
// owner opens 拼单 → 拼单码和常用地点 and finds the brand's code with its
// poster "扫码一起点"; turns on the code under receipts, which a receipt then
// prints. Someone not signed in scans it: the store's page asks them to sign
// in and comes back with 发起拼单 open; they start a group order to pick up
// and land on its invitation. The desk counts the scan and the start. A new
// code: the old one opens the store's page with a word, and nothing more.
// Nothing here is money: a group order from the code is one from the page.
// Usage: BASE_URL=http://localhost:8080 node e2e/group-run-code.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport = { width: 390, height: 844 }) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2 })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|EventSource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
const text = async (l) => (await l.innerText()).replace(/\s+/g, ' ').trim()
async function login(p, user) {
  await p.goto(BASE + '/login')
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
const call = (page, method, path, data, headers = {}) => page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
const api = async (page, method, path, data, headers) => {
  const r = await call(page, method, path, data, headers)
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  const t = await r.text()
  return t ? JSON.parse(t) : {}
}
const staff = (page, method, path, data, headers = {}) => api(page, method, path, data, { 'X-Session': 'staff', ...headers })
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const stats = async (page) => {
  const m = (await text(page.locator(tid('sc-stats')))).match(/扫码 (\d+) 次，发起 (\d+) 张拼单，下单 (\d+) 单/)
  expect(m, 'the 30 days line')
  return { scans: Number(m[1]), starts: Number(m[2]), orders: Number(m[3]) }
}

const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
const store = await api(owner, 'GET', '/stores/makati?lang=zh')
const bid = store.branch.id

// ---- 1. the brand's code on the desk, its poster, under the receipts ----
await owner.goto(BASE + '/merchant/group-runs')
await owner.click(tid('gr-to-places'))
await owner.waitForSelector(tid('sc-poster'))
expect((await text(owner.locator('h1'))) === '拼单码和常用地点', 'the page is 拼单码和常用地点')
const code = await owner.locator(tid('sc-link')).getAttribute('data-code')
expect(/^[a-z0-9]{8}$/.test(code), 'the brand has its code: ' + code)
expect((await owner.locator(tid('sc-poster')).getAttribute('data-link')).endsWith(`?start=${code}`), 'the poster leads to the store page with ?start=')
const before = await stats(owner)
await owner.check(tid('sc-receipt'))
await owner.waitForFunction(() => !document.querySelector('[data-testid=sc-receipt]').disabled)
const rc = await staff(owner, 'GET', `/merchant/branches/${bid}/run-code-receipt?brand=0`)
expect(rc.code === code, `the receipt's code: ${JSON.stringify(rc)}`)
await shot(owner, 'grc-01-desk')
const mine = (o) => !o.brand_id || o.brand_id === rc.brand_id
const any = (await staff(owner, 'GET', `/merchant/branches/${bid}/orders`)).orders.find(mine) ??
  (await staff(owner, 'GET', `/merchant/branches/${bid}/orders?scope=history`)).orders.find(mine)
if (any) {
  await owner.goto(`${BASE}/ticket/${any.id}`)
  await owner.waitForSelector(`${tid('ticket-run-code')} img`)
  expect((await text(owner.locator(tid('ticket-run-code')))).includes('扫码一起点'), 'the receipt says what the code is for')
  await shot(owner, 'grc-02-ticket')
}
step(`拼单码和常用地点: the brand's code ${code}, its poster, printed under receipts${any ? ' (order ' + any.id + ')' : ''}`)

// ---- 2. scanned by someone not signed in: sign in, then 发起拼单 ----
const cust = await open()
await cust.goto(`${BASE}/s/makati?start=${code}`)
await cust.waitForURL(u => u.pathname === '/account/login')
expect(decodeURIComponent(cust.url()).includes(`start=${code}`), 'signing in comes back to the code: ' + cust.url())
await cust.fill(tid('login-phone'), phone())
await cust.check(tid('login-agree'))
await cust.click(tid('login-send'))
await cust.waitForSelector(tid('gorder-form'))
expect(new URL(cust.url()).pathname.endsWith('/s/makati'), 'back on the store page: ' + cust.url())
expect((await cust.innerText(tid('gorder-picked'))).includes(store.branch.name), 'the store is this one')
await cust.click(`${tid('gorder-way')}[data-way=pickup]`)
await shot(cust, 'grc-03-form')
await cust.click(tid('gorder-send'))
await cust.waitForURL(u => /^\/group-orders\/\d+\/invite$/.test(u.pathname))
const go = Number(cust.url().match(/group-orders\/(\d+)/)[1])
const v = await api(cust, 'GET', `/customer/group-orders/${go}`)
expect(v.origin === 'store' && v.group_id === 0 && v.state === 'open', 'a group order in no group: ' + JSON.stringify(v))
step('scanned not signed in: sign in, back on the store page with 发起拼单 open; a group order to pick up started, its invitation')

// ---- 3. the desk counts it; a new code puts the old one out ----
await owner.goto(BASE + '/merchant/group-runs/places')
await owner.waitForSelector(tid('sc-stats'))
const after = await stats(owner)
expect(after.scans === before.scans + 1 && after.starts === before.starts + 1, `counted once: ${JSON.stringify(before)} → ${JSON.stringify(after)}`)
await owner.click(tid('sc-reset'))
await owner.waitForSelector(`${tid('sc-link')}:not([data-code="${code}"])`)
const fresh = await owner.locator(tid('sc-link')).getAttribute('data-code')
expect(/^[a-z0-9]{8}$/.test(fresh) && fresh !== code, 'a new code: ' + fresh)
await api(cust, 'POST', `/customer/group-orders/${go}/cancel`, {})
await cust.goto(`${BASE}/s/makati?start=${code}`)
await cust.waitForSelector('.item')
await cust.waitForFunction(() => document.body.innerText.includes('这个拼单码已经换了'))
expect(await cust.locator(tid('gorder-form')).count() === 0, 'the old code starts nothing')
await owner.uncheck(tid('sc-receipt'))
await owner.waitForFunction(() => !document.querySelector('[data-testid=sc-receipt]').disabled)
step(`counted: ${after.scans} scans, ${after.starts} started; 换一个码 ${fresh}: the old code opens the store page with a word`)

expect(!errors.length, 'page errors:\n' + errors.join('\n'))
await browser.close()
console.log('group-run-code: all good')
})().catch(e => { console.error(e); process.exit(1) })
