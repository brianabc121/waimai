// 付款时优先用余额，第一批（docs/BALANCE_FIRST_DESIGN.md §4.2–§4.4）: a
// customer tops up 1,000 and gets 150 free; the checkout puts the store
// balance first and writes it as cash and bonus; at a table the phone signed
// in pays the bill from the balance (用余额买单), orders another round and
// pays the rest too (用余额付剩下的); the cashier's panel shows it paid and
// the table closes with nothing to take, free again for the next script.
// Usage: BASE_URL=http://localhost:8080 node e2e/balance_first.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
  page.on('dialog', d => { errors.push(`dialog: ${d.message()}`); d.dismiss() })
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const tid = (id) => `[data-testid="${id}"]`
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const expectText = async (loc, re, what) => { const s = await loc.innerText(); if (!re.test(s)) throw new Error(`${what}: "${s}" does not match ${re}`) }
async function login(page, user, next = '/login') {
  await page.goto(BASE + next)
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, credentials: 'same-origin', headers: { 'X-Requested-With': 'waimai-web', 'X-Session': 'staff', 'Content-Type': 'application/json' }, body: body ? JSON.stringify(body) : undefined })
  const j = await r.json(); if (!r.ok) throw new Error(path + ': ' + JSON.stringify(j)); return j
}, [method, path, body])

// ---- the owner has a top-up offer (the one stored.cjs sets up, or a new one) ----
const owner = await open({ width: 1366, height: 860 })
await login(owner, 'owner1')
await owner.goto(BASE + '/merchant/marketing')
await owner.waitForSelector(tid('marketing-page'))
if (await owner.locator(tid('mk-terms-ok')).count()) await owner.click(tid('mk-terms-ok'))
await owner.waitForSelector(tid('mk-new'))
if (!(await owner.locator(tid('mk-campaign')).count())) {
  await owner.click(tid('mk-new'))
  await owner.waitForSelector(tid('campaign-editor'))
  await owner.fill(tid('ce-name'), '充值送 · 开业')
  await owner.click(tid('ce-save'))
  await owner.waitForSelector(tid('campaign-editor'), { state: 'detached' })
}
await owner.waitForSelector(tid('mk-campaign'))
step('the store has a top-up offer')

// ---- a new customer tops up 1,000 and gets 150 ----
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector(tid('offers-bar'))
await cust.click(tid('offers-bar'))
await cust.waitForSelector(tid('offers-topup'))
await cust.locator(tid('offers-tier')).nth(1).click()
await cust.click(tid('offers-go'))
await cust.waitForURL(u => u.pathname === '/account/login')
await cust.fill('[data-testid=login-phone]', '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
await cust.check('[data-testid=login-agree]')
await cust.click('[data-testid=login-send]')
await cust.waitForURL(u => /offers/.test(u.pathname))
await cust.waitForSelector(tid('offers-go'))
await cust.locator(tid('offers-tier')).nth(1).click()
await cust.click(tid('offers-go'))
await cust.waitForSelector(tid('topup-code-digits'))
const code = (await cust.locator(tid('topup-code-digits')).innerText()).replace(/\D/g, '')
await owner.goto(BASE + '/merchant/order/topup')
await owner.waitForSelector(tid('topup-desk'))
await owner.fill(tid('td-code'), code)
await owner.click(tid('td-find'))
await owner.waitForSelector(tid('td-confirm'))
await owner.click(tid('td-ok'))
await owner.waitForSelector(tid('td-done'))
await cust.waitForSelector(tid('topup-paid'), { timeout: 15000 })
await expectText(cust.locator(tid('offers-balance')), /1,?150/, 'the balance')
step('the customer topped up 1,000 and got 150')

// ---- checkout: the balance is the first way to pay, as cash and bonus ----
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
await cust.click('.item:has-text("卤肉饭") .stepper button.fill')
await cust.click('.cartbar .btn.primary')
await customerLogin(cust, null, { pickup: true })
await cust.waitForSelector(tid('use-credit'))
await expectText(cust.locator(tid('use-credit')), /1,?150/, 'the balance row')
await expectText(cust.locator(tid('credit-parts')), /现金\s*₱1,?000.*赠送\s*₱150/, 'cash and bonus apart')
await cust.waitForSelector(tid('credit-off'))
await expectText(cust.locator(tid('co-paywith')), /已用余额付清/, 'nothing left to pay at pickup')
await expectText(cust.locator(tid('co-rest')), /₱0/, 'what is left')
const payCard = cust.locator('.co-pay')
const rows = await payCard.evaluate(el => [...el.querySelectorAll('[data-testid=use-credit], [data-testid=co-paywith]')].map(x => x.dataset.testid))
expect(rows[0] === 'use-credit', 'the balance comes before paying at pickup: ' + rows.join(','))
await payCard.screenshot({ path: `${SHOTS}/bf01-checkout-balance.png` })
// leaving it out this time: the whole order is paid at pickup again
await cust.click(`${tid('use-credit')} input`)
await cust.waitForSelector(tid('co-rest'), { state: 'detached' })
await cust.click(`${tid('use-credit')} input`)
await cust.waitForSelector(tid('co-rest'))
step('checkout: store balance ₱1,150 first (cash ₱1,000 · bonus ₱150), nothing left at pickup')

// ---- a table: the cashier opens it, the signed-in phone orders ----
const pad = await open({ width: 1180, height: 820 })
await login(pad, 'cashier1')
await pad.goto(BASE + '/merchant/order/dine')
await pad.waitForSelector(tid('dine-desk'))
const free = (await api(pad, 'GET', '/merchant/branches/1/tables')).tables.filter(x => x.active && !x.session)
expect(free.length, 'needs a free table; reseed the database')
const table = free[0]
await pad.click(tid(`dd-table-${table.name}`))
await pad.click(tid('dd-guests-2'))
await pad.click(tid('dd-open-only'))
await pad.locator(`${tid(`dd-table-${table.name}`)}:not(.free)`).waitFor()
step(`table ${table.name} opened`)

await cust.goto(`${BASE}/t/${table.qr_token}`)
await cust.waitForSelector('.item')
await cust.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await cust.click('.dbar .btn.primary')
await cust.click('[data-test=send-batch]')
await cust.waitForSelector('[data-test=sent]')
// nothing is taken as the round goes to the kitchen
await cust.waitForSelector(tid('table-credit-pay'))
await expectText(cust.locator(tid('table-credit')), /我的店铺余额\s*₱1,?150/, 'the phone sees its balance')
await expectText(cust.locator(tid('table-credit-pay')), /用余额买单\s*₱69/, 'the button pays what the bill has to pay')
await cust.click(tid('table-credit-pay'))
await expectText(cust.locator(tid('table-credit-ask')), /₱69/, 'the amount to confirm')
await cust.locator('[data-hm=bill]').screenshot({ path: `${SHOTS}/bf02-table-confirm.png` })
await cust.click(tid('table-credit-ok'))
await cust.locator(tid('table-credit-paid')).filter({ hasText: '已用余额付清' }).waitFor()
await expectText(cust.locator(tid('table-credit-paid')), /已用余额付清\s*₱69/, 'paid')
await cust.waitForSelector(tid('credit-paid-line'))
await expectText(cust.locator(tid('due-line')), /₱0/, 'nothing to pay')
step('round 1 (₱69) paid from the balance on the phone')

// round 2: the bill grows, the balance pays what is left
await cust.click('.seg button:not([data-test=tab-bill])')
await cust.waitForSelector('.item')
await cust.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await cust.click('.dbar .btn.primary')
await cust.click('[data-test=send-batch]')
await cust.waitForSelector('[data-test=sent]')
await cust.locator(tid('table-credit-paid')).filter({ hasText: '还要付' }).waitFor()
await expectText(cust.locator(tid('table-credit-paid')), /已用余额付\s*₱69.*还要付\s*₱69/, 'paid so far')
await expectText(cust.locator(tid('table-credit-pay')), /用余额付剩下的\s*₱69/, 'the rest')
await cust.locator('[data-hm=bill]').screenshot({ path: `${SHOTS}/bf03-table-rest.png` })
await cust.click(tid('table-credit-pay'))
await cust.click(tid('table-credit-ok'))
await cust.locator(tid('table-credit-paid')).filter({ hasText: '已用余额付清' }).waitFor()
await expectText(cust.locator(tid('table-credit-paid')), /已用余额付清\s*₱138/, 'all paid')
step('round 2 (₱69 more) paid from the balance too: ₱138 in all')

// ---- the cashier: the bill paid from the balance, nothing to take ----
const sid = (await api(pad, 'GET', '/merchant/branches/1/tables')).tables.find(x => x.id === table.id).session.id
const kitchen = await open({ width: 1280, height: 860 })
await login(kitchen, 'kitchen1', '/login?next=/work')
let bill = await api(pad, 'GET', `/merchant/table-sessions/${sid}`)
for (const it of bill.order.items) {
  if (it.needs_prep && it.prep_status !== 'ready' && it.prep_status !== 'cancelled') await api(kitchen, 'POST', `/kitchen/items/${it.id}/ready`, {})
}
bill = await api(pad, 'GET', `/merchant/table-sessions/${sid}`)
expect(bill.order.credit_paid === 13800 && bill.order.totals.total === 13800, `credit ${bill.order.credit_paid} of ${bill.order.totals.total}`)
await pad.click(tid(`dd-table-${table.name}`))
await pad.click(tid('dd-bill'))
await pad.waitForSelector(tid('dd-credit'))
await expectText(pad.locator(tid('dd-credit')), /₱138/, 'the panel shows the balance paid')
await expectText(pad.locator(tid('dd-due')), /₱0/, 'nothing to take')
expect(!(await pad.locator(tid('dd-use-credit')).count()), 'no balance button when all is paid')
await shot(pad, 'bf04-desk-paid')
const closed = await api(pad, 'POST', `/merchant/table-sessions/${sid}/close`,
  { expected_manifest_version: bill.order.manifest_version, amount_received: 0, pay_type: 'credit', expected_total: bill.order.totals.total })
expect(closed.status === 'closed' && closed.order.payment_status === 'paid', 'closed: ' + closed.status)
step(`the cashier sees ₱138 paid from the balance and closed table ${table.name}`)

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('balance first e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
