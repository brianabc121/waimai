// The platform's fee on orders (docs/PLATFORM_FEE_DESIGN.md §13.1, the first
// batch): an order placed in the mall owes the platform 5% of what the store
// sold once it is picked up. The store reads what to expect on the order,
// then what it owes on 财务 → 平台服务费, on the bill and in the takings; the
// platform sees the merchant, its lines and sets a rate to come, told a week
// ahead. Every amount on a page is the server's (FW10).
// Usage: BASE_URL=http://localhost:8080 node e2e/platform_fee.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`) }
const tid = (id) => `[data-testid=${id}]`
const text = async (page, sel) => (await page.locator(sel).first().innerText()).replace(/\s+/g, ' ').trim()
// the amount a page shows, in cents, whatever the money's sign and separators
const cents = (s) => Math.round(parseFloat(s.replace(/[^0-9.]/g, '')) * 100)
async function signIn(page, user) {
  await page.goto(BASE + (/^admin/.test(user) ? '/admin/login' : '/login'))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
  return async (method, path, data, headers = {}) => {
    const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
    if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
    return r.json()
  }
}
try {
  const owner = await open({ width: 1366, height: 900 })
  const ownerApi = await signIn(owner, 'owner1')
  const admin = await open({ width: 1366, height: 900 })
  await signIn(admin, 'admin')
  admin.on('dialog', d => d.accept())
  const store = await ownerApi('GET', '/stores/makati')
  const bid = store.branch.id
  const owed = async () => {
    const s = await ownerApi('GET', `/merchant/branches/${bid}/fees`)
    return { sum: s, due: (s.books.find(b => b.currency === s.currency) || { due: 0 }).due }
  }
  const before = await owed()

  // a customer orders in the mall and picks it up at the store
  const cust = await open({ width: 390, height: 844 })
  await cust.goto(BASE + '/s/makati')
  await cust.waitForSelector('.item')
  for (const d of ['卤肉饭', '卤肉饭', '冰柠檬茶']) await cust.click(`.item:has-text("${d}") .stepper button.fill`)
  await cust.click('.cartbar .btn.primary')
  await customerLogin(cust, '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'), { pickup: true })
  await cust.fill('input[autocomplete=name]', '陈小姐')
  await cust.locator('.bottombar .btn.primary').click()
  await cust.waitForURL('**/o/**')
  const no = (await cust.locator(tid('order-no')).innerText()).trim()
  let o = (await ownerApi('GET', `/merchant/branches/${bid}/orders?scope=active`)).orders.filter(x => x.public_no === no).sort((p, q) => q.id - p.id)[0]

  // before it is picked up: what to expect, nothing owed yet
  const est = (await ownerApi('GET', `/merchant/orders/${o.id}/fee`)).fee
  // 5% of what the store is to take for the order (picked up: no delivery fee, the tax is in the prices)
  const feeOf = (base) => Math.round(base * 500 / 10000)
  expect(JSON.stringify([est.state, est.source, est.rate_bp, est.base, est.fee]), JSON.stringify(['estimate', 'mall', 500, o.totals.total, feeOf(o.totals.total)]), 'the estimate')
  expect((await owed()).due, before.due, 'owed before the order is picked up')
  await owner.goto(BASE + `/merchant/orders?order=${o.id}`)
  await owner.waitForSelector(`${tid('order-fee')}[data-state=estimate]`)
  const line = await text(owner, tid('order-fee'))
  expect(line.includes('商城单 5%') && cents(line.split('·')[0]) === est.fee, true, 'the order says what to expect: ' + line)
  await shot(owner, 'fee1-order-estimate')
  step(`order ${no} from the mall: the store is told the fee to expect, nothing is owed yet`)

  // picked up: the fee is owed
  o = await ownerApi('POST', `/merchant/orders/${o.id}/accept`, { expected_version: o.version })
  for (const it of o.items.filter(i => i.needs_prep)) o = await ownerApi('POST', `/kitchen/items/${it.id}/ready`, {})
  o = await ownerApi('POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
  const done = await ownerApi('POST', `/merchant/orders/${o.id}/handoff`, { expected_version: 0 })
  const fee = (await ownerApi('GET', `/merchant/orders/${o.id}/fee`)).fee
  // charged of what was taken at the counter. In cash an amount with cents is rounded where the country's cash
  // is (the demo store's 10% off from 22:00 to 02:00 leaves ₱358.30, taken as ₱358: ₱17.90, where ₱17.92 was
  // expected); an amount taken whole is charged what was expected.
  const took = done.totals.total
  expect(took <= o.totals.total && o.totals.total - took < 100, true, `taken at the counter: ${took} of ${o.totals.total}`)
  expect(JSON.stringify([fee.state, fee.base, fee.fee, fee.charged, fee.returned]), JSON.stringify(['charged', took, feeOf(took), feeOf(took), 0]), 'the fee charged')
  if (took === o.totals.total) expect(fee.fee, est.fee, 'charged what was expected')
  const after = await owed()
  expect(after.due, before.due + fee.fee, 'owed after the order is picked up')

  // ---- 财务 → 平台服务费 ----
  await owner.goto(BASE + '/merchant/fees')
  await owner.waitForSelector(`${tid('fees-line')}:has-text("${no}")`)
  expect(cents(await text(owner, `${tid('fees-due')} .v`)), after.due, 'the page: owed now')
  const first = await text(owner, `${tid('fees-line')}:has-text("${no}")`)
  expect(first.includes('5%') && first.includes('商城单'), true, 'the line: ' + first)
  const rates = await text(owner, tid('fees-rates'))
  expect(rates.includes('商城单 5%') && rates.includes('店铺链接单 0.5%'), true, 'the rates: ' + rates)
  await shot(owner, 'fee2-merchant-fees')
  step('平台服务费 shows what is owed, the rates and the order\'s line')

  // ---- the bill and the takings ----
  await owner.goto(BASE + '/merchant/bills')
  await owner.waitForSelector(tid('bill-table'))
  // from the order's own day on: the page opens on this month, and a run over midnight on a month's last day
  // has the order in the month before (CI, 2026-12-31)
  await owner.click('.periods [data-preset=custom]')
  await owner.locator('.periods .custom input').first().fill(new Date(o.created_at).toLocaleDateString('en-CA', { timeZone: 'Asia/Manila' }))
  // by the order itself: the month's bill has a "Hippo-1" for every day (the numbers begin again each day),
  // and "Hippo-1" over its day "12-23" reads "Hippo-112-23" too
  const row = owner.locator(`${tid('bill-row')}[data-order="${o.id}"]`)
  await row.waitFor()
  expect((await row.locator('.ox-code').innerText()).trim(), no, 'the bill\'s row of the order')
  await owner.waitForSelector(tid('bill-fee-col'))
  expect(cents(await row.locator(tid('bill-fee')).innerText()), fee.fee, 'the bill\'s column')
  await owner.goto(BASE + '/merchant/reconcile')
  await owner.waitForSelector(tid('rc-fees'))
  expect(cents(await text(owner, tid('rc-fees-due'))), after.due, 'the takings: owed now')
  await owner.locator(tid('rc-fees')).scrollIntoViewIfNeeded()
  await shot(owner, 'fee3-takings')
  step('the bill has the fee in a column, the takings a section that says it is no part of them')

  // ---- the platform ----
  await admin.goto(BASE + '/admin/fees')
  const mine = admin.locator(`${tid('afee-merchant')}[data-merchant="${after.sum.merchant_id}"]`)
  await mine.waitFor()
  // the amount alone: the cell has the limit under it once the currency has one
  expect(cents(await mine.locator(`${tid('afee-due')} > :first-child`).innerText()), after.due, 'the platform: what the merchant owes')
  await shot(admin, 'fee4-admin-merchants')
  await mine.locator(tid('afee-open')).click()
  await admin.waitForSelector(`${tid('afee-line')}:has-text("${no}")`)
  await admin.waitForSelector(tid('afee-book'))
  step('the platform lists the merchant with what it owes and reads its lines')

  // a rate for orders that have none: a higher rate, so told a week ahead
  await admin.click(tid('afee-tab-rates'))
  await admin.waitForSelector(`${tid('afee-rate')}[data-scope=default]`)
  await admin.selectOption(tid('afee-f-scope'), 'merchant')
  await admin.fill(tid('afee-f-merchant'), String(after.sum.merchant_id))
  await admin.selectOption(tid('afee-f-source'), 'platform')
  await admin.uncheck(tid('afee-f-kind-service'))
  await admin.uncheck(tid('afee-f-kind-parcel'))
  await admin.fill(tid('afee-f-rate'), '1')
  await admin.fill(tid('afee-f-note'), 'e2e')
  await admin.click(tid('afee-f-save'))
  await admin.waitForSelector(tid('afee-error'))
  const d = new Date(Date.now() + 8 * 86400e3)
  const p2 = (n) => String(n).padStart(2, '0')
  await admin.fill(tid('afee-f-from'), `${d.getFullYear()}-${p2(d.getMonth() + 1)}-${p2(d.getDate())}T10:00`)
  await admin.click(tid('afee-f-save'))
  const next = admin.locator(`${tid('afee-rates')} ${tid('afee-rate')}[data-scope=merchant][data-state=next]`)
  await next.waitFor()
  expect((await next.innerText()).includes('1%'), true, 'the rate to come')
  await shot(admin, 'fee5-admin-rates')
  // called off before it begins: nothing changes for the store
  await next.locator(tid('afee-rate-cancel')).click()
  await next.waitFor({ state: 'detached' })
  await admin.waitForSelector(`${tid('afee-rates-past')} ${tid('afee-rate')}[data-scope=merchant][data-state=off]`)
  step('a higher rate is refused unless it begins a week ahead; one to come is listed and can be called off')
} finally {
  await browser.close()
}
if (errors.length) throw new Error('browser errors:\n' + errors.join('\n'))
console.log('platform fee: all good')
})().catch(e => { console.error(e); process.exit(1) })
