// 快递集运第三批 售后风控 (docs/PARCEL_DESIGN.md §4.9, §5.7, §18; rules JY6,
// JY12, W26–W27; PRICING_CHECK.md S58, BALANCE_CHECK.md B-S22).
// On the seed's forwarder (parcel, owner15 鹏程集运; sending back costs 150.00):
// a customer forecasts two parcels at ¥300 each; the warehouse takes both in
// as problem parcels (one broken, one to confirm). The customer sees by when
// to decide; sends the broken one back to its seller (150.00, nothing for
// storage inside the 30 free days), pays by transfer, and the owner sends it
// back with a courier's number; ships the other as normal. That one goes on
// air general in one box 2.50 kg 20 × 20 × 20 (volume 1,334 g, charged
// 2,500 g: 300.00 + 3 × 120.00 = 660.00) and is lost on the way: the
// customer asks for a claim, the store is offered 660.00 × 3 = 1,980.00
// (under ¥300 × 7.5 = 2,250.00), pays it into the customer's balance here,
// then gives 500.00 of it as cash instead; the customer's balance at the
// store shows 1,480.00 more and the shipment ends lost and paid. The
// platform's parcel watch counts the lost shipment.
// Usage: BASE_URL=http://localhost:8080 node e2e/parcelaftersale.cjs   (needs seed data)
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
// an amount as money() writes it (₱1,980, ₱1,980.50), not part of a bigger number
const shows = (text, amount) => new RegExp(`(^|[^\\d,.])${amount.replace(/[.,]/g, '\\$&')}(?![\\d,]|\\.\\d)`).test(text)
const stamp = Date.now().toString().slice(-9)
const T1 = 'SFAS' + stamp + '1', T2 = 'YTAS' + stamp + '2'

async function open(viewport, more = {}) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: Number(process.env.DPR || 1), ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1', ...more })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|navigator.vibrate/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user, path = '/login') {
  await page.goto(BASE + path)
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
async function payByTransfer(page, url) {
  await page.goto(url)
  await page.waitForSelector(tid('parcel-pay'))
  const due = minor(await page.locator(tid('parcel-due')).innerText())
  await page.check(tid('parcel-way-transfer'))
  await page.selectOption(tid('parcel-channel'), { index: 0 })
  await page.fill(tid('parcel-ref'), 'AS' + stamp + Math.floor(Math.random() * 1000))
  await page.click(tid('parcel-pay-go'))
  await page.waitForSelector(tid('parcel-claimed'))
  return due
}

try {
  // ---- the customer joins and forecasts two parcels ----
  const cust = await open({ width: 390, height: 844 })
  await cust.goto(BASE + '/account/login?store=parcel&next=' + encodeURIComponent('/me/parcels/parcel'))
  await cust.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
  await cust.check(tid('login-agree'))
  await cust.click(tid('login-send'))
  await cust.waitForURL(u => u.pathname === '/me/parcels/parcel')
  await cust.fill(tid('ps-join-name'), 'E2E 售后')
  await cust.click(tid('ps-join-go'))
  const mark = (await cust.locator(tid('ps-mark')).innerText()).trim()
  await cust.click('[data-tab="address"]')
  await cust.fill(tid('fc-trackings'), T1 + '\n' + T2)
  await cust.fill(tid('fc-goods'), '衣服')
  await cust.fill(tid('fc-value'), '300')
  await cust.check(tid('fc-ok'))
  await cust.click(tid('fc-go'))
  await cust.waitForSelector(tid('ps-notice'))
  step(`the customer joined (${mark}) and forecast ${T1} and ${T2} at ¥300 each`)

  // ---- the warehouse takes both in as problem parcels ----
  const wh = await open({ width: 390, height: 844 })
  await login(wh, 'warehouse1', '/login?next=/work/parcel/desk')
  await wh.goto(BASE + '/work/parcel/desk')
  await wh.waitForSelector(tid('work-parcel'))
  for (const [tr, kg, shelf, problem, note] of [[T1, '1', 'B-01', 'damaged', '外箱压坏，里面衣服湿了'], [T2, '2.5', 'B-02', 'confirm', '颜色和预报不一样，请确认']]) {
    await wh.fill(tid('desk-tracking'), tr)
    await wh.press(tid('desk-tracking'), 'Enter')
    await wh.waitForSelector(tid('desk-forecast'))
    await wh.fill(tid('desk-check-mark'), mark)
    await wh.fill(tid('desk-kg'), kg)
    await wh.fill(tid('desk-shelf'), shelf)
    await wh.selectOption(tid('desk-problem'), problem)
    await wh.fill(tid('desk-problem-note'), note)
    await wh.click(tid('desk-save'))
    await wh.waitForSelector(`${tid('desk-notice')}:has-text("${tr}")`)
  }
  step('the warehouse took both in as problem parcels: one broken, one to confirm')

  // ---- the customer decides: the broken one back to its seller, the other on as normal ----
  await cust.goto(BASE + '/me/parcels/parcel?tab=parcels')
  await cust.click('[data-ptab="problem"]')
  const card = (tr) => cust.locator(`${tid('ps-parcel')}[data-tracking="${tr}"]`)
  for (const tr of [T1, T2]) {
    await card(tr).waitFor()
    expect(await card(tr).getAttribute('data-status') === 'problem', tr + ' waits for the customer')
    const by = await card(tr).locator(tid('ps-decide-by')).innerText()
    expect(by.includes('前不选择') && by.includes('弃件'), 'the card says by when, and the store\'s default (let go): ' + by)
  }
  await shot(cust, 'parcelas-01-problems')
  await card(T2).locator(tid('ps-ship')).click()
  await card(T2).waitFor({ state: 'detached' })
  await card(T1).locator(tid('ps-return')).click()
  await cust.waitForSelector(tid('return-sheet'))
  expect((await cust.locator(tid('return-sheet')).innerText()).includes('150'), 'the sheet says what sending back costs')
  await cust.fill(tid('rt-name'), '淘宝 E2E 旗舰店')
  await cust.fill(tid('rt-phone'), '13900000000')
  await cust.fill(tid('rt-address'), '浙江省杭州市余杭区文一西路 969 号 退货组')
  await shot(cust, 'parcelas-02-return')
  await cust.click(tid('rt-submit'))
  await cust.waitForURL(u => /^\/o\//.test(u.pathname))
  const returnURL = cust.url()
  await cust.waitForSelector(tid('parcel-return-to'))
  const paid = await payByTransfer(cust, returnURL)
  expect(paid === 15000, 'sending back is the store\'s 150.00, nothing for storage within the free days (JY6, JY7): ' + paid)
  step('the customer sent the broken parcel back to its seller and paid 150.00 by transfer; the other goes on as normal')

  // ---- the owner sees the money and sends it back ----
  const own = await open({ width: 1366, height: 900 })
  await login(own, 'owner15')
  await own.goto(BASE + '/merchant/parcel/orders?view=returns')
  await own.locator(tid('ship-row'), { hasText: mark }).first().click()
  await own.click(tid('claim-ok'))
  await own.waitForSelector(tid('panel-return'))
  await own.fill(tid('return-courier'), '中通')
  await own.fill(tid('return-tracking'), 'ZTRT' + stamp)
  await own.click(tid('return-sent'))
  await own.waitForSelector(`${tid('panel-state')}:has-text("已退回")`)
  await shot(own, 'parcelas-03-sent-back')
  await cust.goto(returnURL)
  await cust.waitForSelector(`${tid('parcel-status')}:has-text("已退回卖家")`)
  expect((await cust.locator('.od-card').first().innerText()).includes('ZTRT' + stamp), 'the customer sees the courier\'s number')
  step('the owner confirmed the money and sent the parcel back with 中通; the customer sees it sent back')

  // ---- the other parcel: packed, paid, shipped ----
  await cust.goto(BASE + '/me/parcels/parcel?tab=parcels')
  await cust.click('[data-ptab="stored"]')
  await card(T2).waitFor()
  await card(T2).locator('input[type=checkbox]').check()
  await cust.click(tid('ps-pack'))
  await cust.waitForSelector(tid('ps-pack-sheet'))
  await cust.locator('label[data-line="空运普货"] input').check()
  await cust.click(tid('pk-submit'))
  await cust.waitForURL(u => /^\/o\//.test(u.pathname))
  const orderURL = cust.url()
  await own.goto(BASE + '/merchant/parcel/pack')
  await own.locator(tid('ship-row'), { hasText: mark }).first().click()
  await own.waitForSelector(tid('pack-form'))
  const box = own.locator(tid('pack-box')).first()
  await box.locator('[data-f=kg]').fill('2.5')
  for (const f of ['l', 'w', 'h']) await box.locator(`[data-f=${f}]`).fill('20')
  await own.click(tid('pack-quote'))
  await own.waitForSelector(`${tid('panel-state')}:has-text("待付款")`)
  const code = (await own.locator(`${tid('panel-box')} td.mono`).first().innerText()).trim()
  const freight = await payByTransfer(cust, orderURL)
  expect(freight === 66000, 'air general, 2,500 g charged: 660.00: ' + freight)
  await own.goto(BASE + '/merchant/parcel/orders')
  await own.locator(tid('ship-row'), { hasText: mark }).first().click()
  await own.click(tid('claim-ok'))
  await own.waitForSelector(`${tid('panel-state')}:has-text("待出库")`)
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
  step(`the parcel went on air general in one box (${code}), 660.00 paid, and left`)

  // ---- lost on the way: the customer asks for a claim ----
  await cust.goto(orderURL)
  await cust.waitForSelector(`${tid('parcel-status')}:has-text("运输中")`)
  await cust.click(tid('parcel-claim'))
  await cust.waitForSelector(tid('parcel-claim-form'))
  expect(await cust.locator(`${tid('parcel-claim-form')} [data-kind]`).count() === 1, 'on the way, only lost can be asked for')
  await cust.fill(tid('claim-note'), '航班已到两周还没有到自提点')
  await cust.click(tid('claim-submit'))
  const claimCard = cust.locator(tid('parcel-claim-card'))
  await claimCard.waitFor()
  expect(await claimCard.getAttribute('data-status') === 'open', 'the claim is being handled')
  const asked = await claimCard.innerText()
  expect(shows(asked, '1,980') && asked.includes('× 3'), 'suggested 660.00 × 3 = 1,980.00, under the ¥300 declared (JY12): ' + asked)
  await shot(cust, 'parcelas-04-claim')
  step('the shipment was lost; the customer asked for a claim, suggested 1,980.00')

  // ---- the store pays it into the balance, then 500.00 of it as cash ----
  await own.goto(BASE + '/merchant/parcel/claims')
  await own.locator(tid('claim-row'), { hasText: mark }).first().click()
  const panel = own.locator(tid('claim-panel'))
  await panel.waitFor()
  expect(shows(await own.locator(tid('claim-suggested')).innerText(), '1,980'), 'the store is offered 1,980.00')
  expect(minor(await own.locator(tid('dc-amount')).inputValue()) === 198000, 'the amount starts at the suggestion')
  expect(await own.locator(tid('dc-balance')).isChecked(), 'the customer has an account: into the balance here')
  await own.click(tid('dc-go'))
  await own.waitForSelector(tid('claim-paid'))
  await own.waitForSelector(tid('claim-revoke'))
  await own.fill(tid('rv-amount'), '2000')
  expect(await own.locator(tid('rv-go')).isDisabled(), 'no more than what is left of it can be given as cash')
  await own.fill(tid('rv-amount'), '500')
  await own.click(tid('rv-go'))
  await own.waitForSelector(`${tid('claim-paid')}:has-text("500")`)
  await shot(own, 'parcelas-05-claims')
  step('the store paid 1,980.00 into the customer\'s balance (claim_credit), then 500.00 of it in cash (claim_revoke)')

  // ---- the customer: lost and paid, the balance ----
  await cust.goto(orderURL)
  await cust.waitForSelector(`${tid('parcel-status')}:has-text("丢件，已赔付")`)
  const paidText = await cust.locator(tid('parcel-claim-paid')).innerText()
  expect(shows(paidText, '1,980') && shows(paidText, '500'), 'paid 1,980.00 into the balance, 500.00 of it in cash: ' + paidText)
  const lostHint = await cust.locator(tid('parcel-hint')).innerText()
  expect(lostHint.includes('退') && !/parcel_lost/.test(lostHint), 'the lost order says what was paid can be refunded: ' + lostHint)
  await shot(cust, 'parcelas-06-lost')
  await cust.goto(BASE + '/me/store-credit')
  await cust.locator(tid('credit-store'), { hasText: '鹏程集运' }).first().click()
  await cust.waitForSelector(tid('credit-total'))
  expect(shows(await cust.locator(tid('credit-total')).innerText(), '1,480'), 'the balance here is 1,980.00 − 500.00 = 1,480.00')
  // the total comes from the list of stores, already loaded; the entries load after it
  await cust.waitForSelector(tid('credit-entry'))
  const entries = await cust.locator(tid('credit-entries')).innerText()
  expect(entries.includes('集运理赔') && entries.includes('理赔改付现金'), 'the entries name the claim and the cash: ' + entries)
  await shot(cust, 'parcelas-07-balance')
  step('the customer sees the shipment lost and paid, 1,480.00 in the balance at the store')

  // ---- the platform's parcel watch counts the lost shipment ----
  const admin = await open({ width: 1366, height: 900 })
  await login(admin, 'admin', '/admin/login')
  await admin.goto(BASE + '/admin/parcel-watch')
  await admin.waitForSelector(tid('admin-parcel-watch'))
  // one lost of a few shipped is not a flag yet (3 % of at least 20): untick to see all
  await admin.uncheck(tid('jw-flagged'))
  const row = admin.locator(`${tid('jw-row')}[data-name="鹏程集运"]`)
  await row.waitFor()
  const lost = Number(((await row.locator('td').nth(4).innerText()).match(/^\s*(\d+)/) || [])[1])
  expect(lost >= 1, 'the lost shipment is counted: ' + lost)
  expect(minor(await row.locator('td').nth(1).innerText()) >= 148000, 'the balances held include the 1,480.00')
  await shot(admin, 'parcelas-08-watch')
  step(`the platform's parcel watch counts ${lost} lost shipment(s) at 鹏程集运`)

  if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
  console.log('parcel after-sale e2e passed')
} catch (e) {
  console.error(e)
  if (errors.length) console.error(errors.join('\n'))
  process.exitCode = 1
} finally {
  await browser.close()
}

})()
