// 快递集运第一批 (docs/PARCEL_DESIGN.md, rules JY, PRICING_CHECK.md S54–S57).
// The seed's parcel forwarder (parcel, owner15 鹏程集运) has a warehouse in
// Guangzhou, the lines air general / sea general / sea bulky and a pickup
// point in Binondo; warehouse1 holds the warehouse post, point1 the pickup
// point's. A customer signs in, joins (gets the mark and the warehouse
// address) and forecasts a parcel; the warehouse takes it in from the work
// app, and a second one nobody forecast by the mark on its label. The
// customer asks to pack both on air general for the pickup point; the owner
// packs them into one box 3.70 kg 30 × 20 × 20: volume 2,000 g, charged
// 4,000 g, 300.00 + 6 × 120.00 = 1,020.00. The customer pays by transfer, the
// owner sees the money, loads the box into a batch and ships it; the pickup
// point scans the box in and the customer gets a pickup code, which the point
// takes when they come. The order is under 订单 → 集运, and the customer
// reviews it (overall, speed, packing, service).
// Usage: BASE_URL=http://localhost:8080 node e2e/parcel.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const tid = (id) => `[data-testid="${id}"]`
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const minor = (s) => Math.round(Number(s.replace(/[^\d.]/g, '')) * 100)
const stamp = Date.now().toString().slice(-9)
const T1 = 'SFE2E' + stamp + '1', T2 = 'YTE2E' + stamp + '2'

async function open(viewport, more = {}) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: Number(process.env.DPR || 1), ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1', ...more })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|navigator.vibrate/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user, next = '') {
  await page.goto(BASE + '/login' + (next ? '?next=' + next : ''))
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().endsWith('/auth/login'))
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 5) break
    await page.waitForTimeout(7000)
  }
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}

try {
  // ---- the customer joins and forecasts ----
  const cust = await open({ width: 390, height: 844 })
  await cust.goto(BASE + '/account/login?store=parcel&next=' + encodeURIComponent('/me/parcels/parcel'))
  await cust.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
  await cust.check(tid('login-agree'))
  await cust.click(tid('login-send'))
  await cust.waitForURL(u => u.pathname === '/me/parcels/parcel')
  await cust.fill(tid('ps-join-name'), 'E2E 集运')
  await cust.click(tid('ps-join-go'))
  const mark = (await cust.locator(tid('ps-mark')).innerText()).trim()
  expect(/^[A-Z0-9]+$/.test(mark), 'the mark is the brand code and the member number: ' + mark)
  await cust.click('[data-tab="address"]')
  const addr = await cust.locator(tid('ps-address')).first().innerText()
  expect(addr.includes(mark) && addr.includes('白云大道北'), 'the warehouse address carries the mark: ' + addr)
  await shot(cust, 'parcel-01-address')
  await cust.fill(tid('fc-trackings'), T1)
  await cust.fill(tid('fc-goods'), '衣服')
  await cust.fill(tid('fc-value'), '300')
  await cust.check(tid('fc-ok'))
  await cust.click(tid('fc-go'))
  await cust.waitForSelector(tid('ps-notice'))
  step(`the customer joined (${mark}), got the warehouse address and forecast ${T1}`)

  // ---- the warehouse takes both in from the work app ----
  const wh = await open({ width: 390, height: 844 })
  await login(wh, 'warehouse1', '/work/parcel/desk')
  await wh.goto(BASE + '/work/parcel/desk')
  await wh.waitForSelector(tid('work-parcel'))
  await wh.fill(tid('desk-tracking'), T1)
  await wh.press(tid('desk-tracking'), 'Enter')
  await wh.waitForSelector(tid('desk-forecast'))
  // the mark on the label is checked against who forecast it
  await wh.fill(tid('desk-check-mark'), mark)
  await wh.fill(tid('desk-kg'), '2.5')
  await wh.fill(tid('desk-shelf'), 'A-09')
  await wh.click(tid('desk-save'))
  await wh.waitForSelector(`${tid('desk-notice')}:has-text("${T1}")`)
  // not forecast: the mark read off the label puts it under the member
  await wh.fill(tid('desk-tracking'), T2)
  await wh.press(tid('desk-tracking'), 'Enter')
  await wh.waitForSelector(tid('desk-mark'))
  expect(!(await wh.locator(tid('desk-forecast')).count()), 'the second parcel was not forecast')
  await wh.fill(tid('desk-mark'), mark)
  await wh.fill(tid('desk-kg'), '1.2')
  await wh.fill(tid('desk-shelf'), 'A-10')
  await wh.click(tid('desk-save'))
  await wh.waitForSelector(`${tid('desk-notice')}:has-text("${T2}")`)
  await shot(wh, 'parcel-02-desk')
  step('the warehouse took in the forecast parcel and one by the mark on its label')

  // ---- the customer asks to pack both ----
  await cust.goto(BASE + '/me/parcels/parcel?tab=parcels')
  await cust.click('[data-ptab="stored"]')
  for (const tr of [T1, T2]) {
    const card = cust.locator(`${tid('ps-parcel')}[data-tracking="${tr}"]`)
    await card.waitFor()
    expect(await card.getAttribute('data-status') === 'stored', tr + ' is in the warehouse')
    await card.locator('input[type=checkbox]').check()
  }
  await cust.click(tid('ps-pack'))
  await cust.waitForSelector(tid('ps-pack-sheet'))
  await cust.locator('label[data-line="空运普货"] input').check()
  await shot(cust, 'parcel-03-ask')
  await cust.click(tid('pk-submit'))
  await cust.waitForURL(u => /^\/o\//.test(u.pathname))
  const orderURL = cust.url()
  await cust.waitForSelector(`${tid('parcel-status')}:has-text("待打包")`)
  step('the customer asked to pack both parcels on air general, to the pickup point')

  // ---- the owner packs and quotes ----
  const own = await open({ width: 1366, height: 900 })
  await login(own, 'owner15')
  await own.goto(BASE + '/merchant/parcel/pack')
  const row = own.locator(tid('ship-row'), { hasText: mark }).first()
  await row.click()
  await own.waitForSelector(tid('pack-form'))
  const box = own.locator(tid('pack-box')).first()
  await box.locator('[data-f=kg]').fill('3.7')
  await box.locator('[data-f=l]').fill('30')
  await box.locator('[data-f=w]').fill('20')
  await box.locator('[data-f=h]').fill('20')
  await own.click(tid('pack-quote'))
  await own.waitForSelector(`${tid('panel-state')}:has-text("待付款")`)
  const fees = await own.locator(tid('panel-fee')).allInnerTexts()
  expect(fees.length === 1 && minor(fees[0].split('\n').pop()) === 102000, 'air general 4,000 g is 1,020.00: ' + fees.join(' | '))
  const code = (await own.locator(`${tid('panel-box')} td.mono`).first().innerText()).trim()
  await shot(own, 'parcel-04-packed')
  step(`the owner packed one box (${code}) and quoted 1,020.00`)

  // ---- the customer pays by transfer, the owner sees the money ----
  await cust.goto(orderURL)
  await cust.waitForSelector(tid('parcel-pay'))
  expect(minor(await cust.locator(tid('parcel-due')).innerText()) === 102000, 'to pay 1,020.00')
  await cust.check(tid('parcel-way-transfer'))
  await cust.selectOption(tid('parcel-channel'), { index: 0 })
  await cust.fill(tid('parcel-ref'), 'E2E' + stamp)
  await shot(cust, 'parcel-05-pay')
  await cust.click(tid('parcel-pay-go'))
  await cust.waitForSelector(tid('parcel-claimed'))
  await own.goto(BASE + '/merchant/parcel/orders')
  await own.locator(tid('ship-row'), { hasText: mark }).first().click()
  await own.click(tid('claim-ok'))
  await own.waitForSelector(`${tid('panel-state')}:has-text("待出库")`)
  step('the customer paid by transfer and the owner confirmed the money')

  // ---- a batch: the box loaded, shipped ----
  await own.goto(BASE + '/merchant/parcel/batches')
  await own.click(tid('batch-new'))
  await own.selectOption(tid('nb-line'), { label: '空运普货' })
  await own.click(tid('nb-create'))
  await own.waitForSelector(tid('batch-panel'))
  await own.fill(tid('batch-scan'), code)
  await own.press(tid('batch-scan'), 'Enter')
  await own.waitForSelector(`${tid('batch-notice')}:has-text("${code}")`)
  await own.click(tid('batch-depart'))
  await own.waitForSelector(`${tid('batch-row')} :text("已出库")`)
  await shot(own, 'parcel-06-batch')
  await cust.goto(orderURL)
  await cust.waitForSelector(`${tid('parcel-status')}:has-text("运输中")`)
  step('the owner loaded the box into a batch and shipped it; the customer sees it on the way')

  // ---- the pickup point: arrival and handing over ----
  const pt = await open({ width: 390, height: 844 })
  await login(pt, 'point1', '/work/parcel/arrivals')
  await pt.goto(BASE + '/work/parcel/arrivals')
  await pt.fill(tid('arr-scan'), code)
  await pt.fill(tid('arr-shelf'), 'P-1')
  await pt.click(tid('arr-go'))
  await pt.waitForSelector(tid('arr-notice'))
  await cust.goto(orderURL)
  const pickup = ((await cust.locator(tid('parcel-code')).innerText()).match(/\d{6}/) || [])[0]
  expect(!!pickup, 'the customer has a pickup code')
  await shot(cust, 'parcel-07-code')
  await pt.fill(tid('pick-code'), pickup)
  await pt.click(tid('pick-find'))
  await pt.waitForSelector(tid('pick-found'))
  await pt.click(tid('pick-hand'))
  await pt.waitForSelector(`${tid('arr-notice')}:has-text("已取件")`)
  await cust.goto(orderURL)
  await cust.waitForSelector(`${tid('parcel-status')}:has-text("已签收")`)
  step('the pickup point scanned the box in and handed it over by the pickup code')

  // ---- the customer's orders: 集运 ----
  await cust.goto(BASE + '/orders')
  await cust.waitForSelector('text=鹏程集运')
  await shot(cust, 'parcel-08-orders')
  step('the shipment is under 订单 → 集运')

  // ---- the customer reviews it: overall, speed, packing, service (第二批) ----
  await cust.goto(orderURL)
  await cust.click(`${tid('rate-quick')} .starpick button:nth-child(5)`)
  await cust.waitForSelector(tid('review-form'))
  expect(await cust.locator(`${tid('review-form')} [data-score]`).count() === 4, 'a parcel review asks for overall, speed, packing and service')
  for (const k of ['speed', 'packaging', 'service']) await cust.click(`${tid('review-form')} [data-score=${k}] .starpick button:nth-child(4)`)
  await cust.locator(`${tid('review-form')} button.primary`).click()
  await cust.waitForSelector(tid('review-done'))
  await cust.goto(BASE + '/mall/s/parcel')
  await cust.waitForSelector(tid('ph-reviews'))
  // a member: the mark and the warehouse address come first on the store's page (§23)
  expect((await cust.locator(tid('ph-mark')).innerText()).trim() === mark, 'the store\'s page shows the member\'s mark')
  expect((await cust.locator(tid('ph-addr')).innerText()).includes('白云大道北'), 'and the warehouse address to copy')
  await shot(cust, 'parcel-09-reviewed')
  step('the customer reviewed the shipment; the store\'s parcel page shows the parcel reviews, the mark and the address')

  if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
  console.log('parcel e2e passed')
} catch (e) {
  console.error(e)
  if (errors.length) console.error(errors.join('\n'))
  process.exitCode = 1
} finally {
  await browser.close()
}

})()
