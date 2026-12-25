// 推广金 (docs/MALL_ADS_DESIGN.md §9, the first batch): the owner tops up
// the store's ads credit on 市场营销 → 竞价推广 by transfer, with a
// screenshot, and nothing changes until the platform confirms what arrived
// (here less than said, with why); the platform writes cash it got
// itself; the owner asks for some back,
// the platform records it sent; the record on the store's page adds up, and
// the merchant balance and the platform fees beside it never move.
// Every amount on a page is the server's.
// Usage: BASE_URL=http://localhost:8080 node e2e/tg.cjs   (needs seed data)
const { chromium } = require('playwright')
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
  owner.on('dialog', d => d.accept())
  const admin = await open({ width: 1366, height: 900 })
  const adminApi = await signIn(admin, 'admin')
  const bid = (await ownerApi('GET', '/stores/makati')).branch.id
  const page0 = await ownerApi('GET', `/merchant/branches/${bid}/tg/wallet`)
  const cur = page0.currency
  const wallet = (p) => p.wallets.find(w => w.currency === cur) || { available: 0, balance: 0, paid_in: 0, paid_back: 0 }
  const before = wallet(page0)
  const mbBefore = page0.merchant_balance, feeBefore = page0.fee_due
  const picture = await owner.screenshot({ type: 'jpeg', quality: 70, clip: { x: 0, y: 0, width: 640, height: 480 } })
  const photo = { name: 'p.jpg', mimeType: 'image/jpeg', buffer: picture }
  // an account of the platform's to transfer to (the fees' own)
  const title = 'BDO ' + String(Date.now()).slice(-6)
  await adminApi('POST', '/admin/fees/pay-accounts', { country: 'ph', title, holder: 'Hippo Order Inc.', account_no: '0012 3456 7890', active: true })

  // ---- the owner tops up 500.00 by transfer ----
  await owner.goto(BASE + '/merchant/tg?tab=wallet')
  await owner.waitForSelector(tid('tg-books'))
  await owner.waitForSelector(tid('nav-tg'))
  expect(cents(await text(owner, tid('tg-available'))), before.available, 'the credit available, as the server says')
  await owner.click(tid('tg-pay-open'))
  await owner.waitForSelector(tid('tg-pay-account'))
  await owner.locator(`${tid('tg-pay-way')}:has-text("${title}")`).click()
  expect((await text(owner, tid('tg-pay-account'))).includes('0012 3456 7890'), true, 'the account to transfer to')
  await owner.fill(tid('tg-pay-amount'), '500')
  await owner.click(tid('tg-pay-submit'))
  await owner.waitForSelector(tid('tg-pay-error')) // no reference yet
  await owner.fill(tid('tg-pay-ref'), 'TG81')
  await owner.setInputFiles(tid('tg-pay-photo'), photo)
  await owner.waitForSelector(tid('tg-pay-shot'))
  await shot(owner, 'tg1-merchant-pay')
  await owner.click(tid('tg-pay-submit'))
  await owner.waitForSelector(tid('tg-notice'))
  await owner.waitForSelector(tid('tg-waiting'))
  await owner.locator(`${tid('tg-topup')}[data-status=submitted]:has-text("TG81")`).first().waitFor()
  expect(cents(await text(owner, tid('tg-available'))), before.available, 'sent in: nothing is booked yet')
  step('the owner says 500.00 was transferred, with the reference and a screenshot: it waits, the credit stays')
  const mine = (await ownerApi('GET', `/merchant/branches/${bid}/tg/wallet`)).topups.topups.find(p => p.ref_tail === 'TG81' && p.status === 'submitted')
  expect(JSON.stringify([mine.amount, mine.proof]), JSON.stringify([50000, true]), 'the topup as the server keeps it')

  // ---- the platform confirms 480.00, with why ----
  await admin.goto(BASE + '/admin/tg?tab=topups')
  await admin.waitForSelector(tid('tg-badge'))
  const row = admin.locator(`${tid('atg-topup')}[data-status=submitted]:has-text("TG81")`).first()
  await row.waitFor()
  const proof = await admin.request.get(`${BASE}/api/v1/admin/tg/topups/${mine.id}/proof`)
  expect(proof.ok() && /image\/jpeg/.test(proof.headers()['content-type'] || ''), true, 'the screenshot, to the platform')
  await row.locator(tid('atg-p-confirm')).click()
  await admin.waitForSelector(tid('atg-p-sheet'))
  await admin.fill(tid('atg-p-amount'), '480')
  await admin.click(tid('atg-p-do'))
  await admin.waitForSelector(tid('atg-p-error')) // another amount needs its reason
  await admin.fill(tid('atg-p-note'), '到账少了 20.00 手续费')
  await shot(admin, 'tg2-admin-topups')
  await admin.click(tid('atg-p-do'))
  await admin.waitForSelector(tid('atg-notice'))
  let w = wallet(await ownerApi('GET', `/merchant/branches/${bid}/tg/wallet`))
  expect(w.available, before.available + 48000, 'confirmed: what arrived is in the credit')
  step('the platform confirms 480.00 of the 500.00 said, with why: the credit goes up by 480.00')

  // ---- the platform writes 120.00 it got in cash ----
  await admin.goto(BASE + '/admin/tg')
  const wrow = admin.locator(`${tid('atg-wallet')}[data-merchant="${mine.merchant_id}"][data-currency="${cur}"]`)
  await wrow.waitFor()
  await wrow.locator(tid('atg-receipt-open')).click()
  await admin.fill(tid('atg-r-amount'), '120')
  await admin.click(tid('atg-r-save'))
  await admin.waitForSelector(tid('atg-r-error')) // why is needed
  await admin.fill(tid('atg-r-note'), '业务员当面收')
  await admin.click(tid('atg-r-save'))
  await admin.waitForSelector(tid('atg-notice'))
  w = wallet(await ownerApi('GET', `/merchant/branches/${bid}/tg/wallet`))
  expect(w.available, before.available + 60000, 'the receipt is in the credit at once')
  await wrow.locator(tid('atg-lines-open')).click()
  await admin.waitForSelector(`${tid('atg-line')}[data-kind=tg_pay]`)
  step('the platform writes 120.00 the salesperson got in cash: in the credit at once, on its record')

  // ---- the owner asks 100.00 back; the platform sends it ----
  await owner.goto(BASE + '/merchant/tg?tab=wallet')
  await owner.waitForSelector(tid('tg-books'))
  expect(cents(await text(owner, tid('tg-available'))), before.available + 60000, 'the store reads the new credit')
  await owner.click(tid('tg-ask-open'))
  await owner.fill(tid('tg-ask-amount'), String((before.available + 60001) / 100))
  await owner.fill(tid('tg-ask-to'), 'BDO 林某 0012 3456 7890')
  await owner.click(tid('tg-ask-submit'))
  await owner.waitForSelector(tid('tg-ask-error')) // more than it holds, by one cent
  expect(cents(await text(owner, tid('tg-ask-error'))), before.available + 60000, 'at most what the credit holds')
  await owner.fill(tid('tg-ask-amount'), '100')
  await owner.click(tid('tg-ask-submit'))
  await owner.waitForSelector(tid('tg-notice'))
  await owner.locator(`${tid('tg-refund')}[data-status=asked]`).first().waitFor()
  expect(await owner.locator(tid('tg-ask-open')).isDisabled(), true, 'one request waits at a time')
  await admin.goto(BASE + '/admin/tg?tab=refunds')
  const frow = admin.locator(`${tid('atg-refund')}[data-status=asked][data-merchant="${mine.merchant_id}"]`).first()
  await frow.waitFor()
  await frow.locator(tid('atg-f-pay')).click()
  await admin.waitForSelector(tid('atg-f-sheet'))
  await admin.fill(tid('atg-f-amount'), '100.01')
  await admin.fill(tid('atg-f-ref'), 'BDO-' + String(Date.now()).slice(-6))
  await admin.click(tid('atg-f-do'))
  await admin.waitForSelector(tid('atg-f-error')) // more than asked
  await admin.fill(tid('atg-f-amount'), '100')
  await shot(admin, 'tg3-admin-refunds')
  await admin.click(tid('atg-f-do'))
  await admin.waitForSelector(tid('atg-notice'))
  step('the owner asks for 100.00 back (a cent more than it holds is refused); the platform records it sent (more than asked refused)')

  // ---- the store's page: the record adds up; the other two books never moved ----
  await owner.goto(BASE + '/merchant/tg?tab=wallet')
  await owner.waitForSelector(tid('tg-books'))
  const now = await ownerApi('GET', `/merchant/branches/${bid}/tg/wallet`)
  w = wallet(now)
  expect(w.available, before.available + 50000, 'after 100.00 went back')
  expect(cents(await text(owner, tid('tg-available'))), w.available, 'the page shows it')
  expect(w.balance, w.paid_in + w.from_balance - w.spent - w.paid_back, 'the book adds up (W73)')
  const kinds = await owner.locator(tid('tg-line')).evaluateAll(rs => rs.slice(0, 3).map(r => r.getAttribute('data-kind')))
  expect(JSON.stringify(kinds), JSON.stringify(['tg_refund', 'tg_pay', 'tg_pay']), 'the newest lines first')
  await owner.locator(`${tid('tg-refund')}[data-status=paid]`).first().waitFor()
  await owner.locator(`${tid('tg-topup')}[data-status=confirmed]:has-text("TG81")`).first().waitFor()
  expect(JSON.stringify([now.merchant_balance, now.fee_due]), JSON.stringify([mbBefore, feeBefore]), 'the merchant balance and the fees never moved')
  await shot(owner, 'tg4-merchant-wallet')
  step('the store reads every line, the sum and the three books side by side; the merchant balance and the fees are as they were')

  if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
  console.log('TG E2E PASS')
} catch (e) {
  console.error('TG E2E FAIL:', e.message)
  if (errors.length) console.error(errors.join('\n'))
  process.exitCode = 1
} finally {
  await browser.close()
}
})()
