// 竞价推广 第三批下 (docs/MALL_ADS_DESIGN.md §18.6): appeals, reports, keeping
// a merchant off, the numbers and the month's bill. The platform turns ads
// on; 金黄鸡排's owner runs a campaign with ₱100.00 the platform wrote in. A
// customer at the Makati spot reports the ad from “why you see this ad”
// (a second report the same day is refused) and opens it (charged). The
// owner appeals the click on 点击明细; the platform's 总览 counts the appeal
// and the report; the platform lets the appeal through (the credit whole
// again) and marks the report done. The owner's 数据 tab and 月账单 agree,
// the given back taken off, and both export to Excel. The platform keeps
// the merchant off: no ad, the owner reads why; lifted, the ad is back. At
// the end the campaign and the switch are off again.
// Every amount on a page is the server's.
// Usage: BASE_URL=http://localhost:8080 node e2e/tg_care.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport, init) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  if (init) await ctx.addInitScript(init)
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => {
    // the second report is refused on purpose (409)
    if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`)
  })
  page.on('dialog', d => d.accept())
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
  const admin = await open({ width: 1366, height: 900 })
  const adminApi = await signIn(admin, 'admin')
  const owner = await open({ width: 1366, height: 900 })
  const ownerApi = await signIn(owner, 'owner6')
  const bid = (await ownerApi('GET', '/stores/cutlet')).branch.id
  const base = `/merchant/branches/${bid}/tg`

  // ---- ads on, a campaign with ₱100.00 ----
  await adminApi('PUT', '/admin/tg/setup', { enabled: true })
  await adminApi('PUT', '/admin/tg/countries/PH', { enabled: true })
  const brand = (await ownerApi('GET', `${base}/plans`)).brands[0].brand_id
  const page0 = await ownerApi('PUT', `${base}/plans/${brand}`, { active: true, daily_budget: 5000, nearby_bid: 300, services_bid: 0, words: [], hours: [] })
  const plan = page0.brands.find(b => b.plan).plan
  await adminApi('POST', `/admin/tg/merchants/${plan.merchant_id}/receipt`, { currency: 'PHP', amount: 10000, method: '现金', note: '业务员当面收' },
    { 'Idempotency-Key': 'e2e-tg-care-' + Date.now() })
  const before = (await ownerApi('GET', `${base}/wallet`)).wallets.find(w => w.currency === 'PHP').available
  step('ads on; 金黄鸡排 runs a campaign at ₱3.00 with ₱100.00 more written in')

  // ---- a customer reports the ad, and opens it ----
  const spot = { lat: 14.5547, lng: 121.0244 }
  const customer = await open({ width: 390, height: 844 },
    `localStorage.setItem('mall_loc', JSON.stringify({ source: 'place', lat: ${spot.lat}, lng: ${spot.lng}, name: 'Makati 测试点', manual: true }))`)
  await customer.goto(BASE + '/')
  const ad = `${tid('mall-store')}[data-ad="1"][data-slug=cutlet]`
  await customer.waitForSelector(ad)
  await customer.click(`${ad} ${tid('mall-ad')}`)
  await customer.click(tid('mall-ad-report'))
  await customer.click(tid('mall-ad-report-send'))
  await customer.waitForSelector(`${tid('mall-ad-report-error')}:has-text("选一个原因")`)
  await customer.check(tid('mall-ad-report-misleading'))
  await customer.fill(tid('mall-ad-report-detail'), '写着免配送费，结账收了')
  await shot(customer, 'tg-care-report')
  await customer.click(tid('mall-ad-report-send'))
  await customer.waitForSelector(tid('mall-ad-report-sent'))
  await customer.click(`${tid('mall-ad-why')} .ok`)
  await customer.click(`${ad} ${tid('mall-ad')}`)
  await customer.click(tid('mall-ad-report'))
  await customer.check(tid('mall-ad-report-other'))
  const refused = errors.length
  await customer.click(tid('mall-ad-report-send'))
  await customer.waitForSelector(`${tid('mall-ad-report-error')}:has-text("今天已经举报过")`)
  errors.splice(refused) // the 409 the page said in its words
  await customer.click(tid('mall-ad-why'), { position: { x: 5, y: 5 } })
  await customer.waitForSelector(tid('mall-ad-why'), { state: 'detached' })
  await customer.waitForTimeout(1300) // seen: half on the screen for a second
  const clicked = customer.waitForResponse(r => r.url().endsWith('/api/v1/mall/tg/click'))
  await customer.click(`${ad} h3`)
  expect((await clicked).status(), 200, 'the click is booked')
  await customer.waitForURL(u => u.pathname === '/mall/s/cutlet')
  step('the customer reports the ad (a second report today refused) and opens it')

  // ---- the owner appeals the click ----
  await owner.goto(BASE + '/merchant/tg?tab=clicks')
  const paid = `${tid('tg-cl-row')}[data-charged="1"]`
  await owner.waitForSelector(`${paid} ${tid('tg-ap-open')}`)
  const price = cents(await text(owner, `${paid} ${tid('tg-cl-price')}`))
  expect(price > 0, true, 'the click was charged')
  await owner.click(`${paid} ${tid('tg-ap-open')}`)
  await owner.fill(tid('tg-ap-note'), 'x')
  await owner.click(tid('tg-ap-send'))
  await owner.waitForSelector(`${tid('tg-ap-error')}:has-text("至少 2 个字")`)
  await owner.fill(tid('tg-ap-note'), '同一个人一分钟内点了好几次')
  await owner.click(tid('tg-ap-send'))
  await owner.waitForSelector(tid('tg-ap-notice'))
  await owner.waitForSelector(`${tid('tg-cl-row')}[data-appeal=asked] ${tid('tg-ap-state')}:has-text("申诉中")`)
  await shot(owner, 'tg-care-appeal')
  step('the owner appeals the charged click (too short a why refused)')

  // ---- the platform: today, the appeal let through, the report done ----
  await admin.goto(BASE + '/admin/tg-ads?tab=overview')
  await admin.waitForSelector(`${tid('atgc-country')}[data-country=PH]`)
  expect(Number(await text(admin, `${tid('atgc-w-appeals')} b`)) >= 1, true, 'an appeal waits')
  expect(Number(await text(admin, `${tid('atgc-w-reports')} b`)) >= 1, true, 'a report waits')
  await shot(admin, 'tg-care-overview')
  await admin.click(tid('atgc-w-appeals'))
  const appeal = `${tid('atgc-appeal')}:has-text("同一个人一分钟内点了好几次")`
  await admin.waitForSelector(appeal)
  await admin.click(`${appeal} ${tid('atgc-ap-open')}`)
  await admin.click(tid('atgc-ap-refuse'))
  await admin.waitForSelector(`${tid('atgc-ap-error')}:has-text("至少 2 个字")`)
  await shot(admin, 'tg-care-appeals')
  await admin.fill(tid('atgc-ap-note'), '核实是同一台手机连点，退回')
  await admin.click(tid('atgc-ap-ok'))
  await admin.waitForSelector(tid('atgc-notice'))
  await admin.waitForSelector(appeal, { state: 'detached' })
  await admin.click(tid('atga-tab-reports'))
  const report = `${tid('atgc-report')}:has-text("写着免配送费，结账收了")`
  await admin.waitForSelector(report)
  await admin.click(`${report} ${tid('atgc-rp-handle')}`)
  await admin.fill(tid('atgc-rp-note'), '看过，配送费写的是满额免，没问题')
  await admin.click(tid('atgc-rp-mark'))
  await admin.waitForSelector(report, { state: 'detached' })
  const after = (await ownerApi('GET', `${base}/wallet`)).wallets.find(w => w.currency === 'PHP').available
  expect(after, before, 'the credit is whole again')
  await owner.reload()
  await owner.waitForSelector(`${tid('tg-cl-row')}[data-appeal=backed] ${tid('tg-ap-state')}:has-text("核实是同一台手机连点")`)
  step('the platform counts the appeal and the report, lets the appeal through (the credit whole again), marks the report done')

  // ---- the numbers and the month's bill agree ----
  await owner.click(tid('tg-tab-data'))
  await owner.waitForSelector(tid('tg-d-total'))
  expect(await owner.locator(tid('tg-d-row')).count(), 7, 'seven days')
  await owner.waitForSelector(tid('tg-bl-total'))
  const data = await ownerApi('GET', `${base}/data`), bill = await ownerApi('GET', `${base}/bill`)
  expect(cents(await text(owner, tid('tg-d-spent'))), data.total.spent, 'the page: spent in the seven days')
  expect(cents(await text(owner, tid('tg-bl-spent'))), bill.total.spent, 'the page: spent on the bill')
  // the bill is one month's, and in a month's first days the seven days have some of the month before (CI over
  // midnight on 2026-12-31: tg_search.cjs had just spent there)
  const ofMonth = data.rows.filter(r => r.day.startsWith(bill.month)).reduce((n, r) => n + r.spent, 0)
  expect(ofMonth, bill.total.spent, 'the numbers spent the same as the bill')
  expect(bill.total.spent, bill.total.taken - bill.total.back, 'the bill: taken − given back')
  expect(bill.total.back >= price, true, 'the click given back is on the bill')
  await shot(owner, 'tg-care-data')
  for (const sel of [tid('tg-d-export'), tid('tg-bl-export')]) {
    const href = await owner.getAttribute(sel, 'href')
    const r = await owner.request.get(BASE + href)
    expect(r.status(), 200, `${sel} exports`)
    expect(/spreadsheet/.test(r.headers()['content-type'] ?? ''), true, `${sel} is an Excel file`)
  }
  await owner.click(tid('tg-d-by-place'))
  await owner.waitForSelector(`${tid('tg-d-row')}[data-kind=nearby]`)
  step('the numbers and the month’s bill agree with the click given back taken off, by day and by place, and both export')

  // ---- kept off, then lifted ----
  await admin.click(tid('atga-tab-blocks'))
  await admin.waitForSelector(tid('atgc-bk-form'))
  await admin.fill(tid('atgc-bk-merchant'), String(plan.merchant_id))
  await admin.fill(tid('atgc-bk-note'), '广告图片和店里不符，请更换')
  await admin.click(tid('atgc-bk-add'))
  const standing = `${tid('atgc-block')}[data-merchant="${plan.merchant_id}"][data-standing="1"]`
  await admin.waitForSelector(standing)
  await customer.goto(BASE + '/')
  await customer.waitForSelector(`${tid('mall-store')}[data-slug=cutlet]`)
  expect(await customer.locator(ad).count(), 0, 'no ad while kept off')
  await owner.click(tid('tg-tab-overview'))
  await owner.waitForSelector(`${tid('tg-o-note')}:has-text("广告图片和店里不符，请更换")`)
  expect(await owner.locator(`${tid('tg-o-plan')}[data-state=blocked]`).count(), 1, 'the campaign reads kept off')
  await shot(owner, 'tg-care-blocked')
  await admin.click(`${standing} ${tid('atgc-bk-lift-open')}`)
  await admin.fill(tid('atgc-bk-lift-note'), '商家已更换图片')
  await admin.click(tid('atgc-bk-lift-save'))
  await admin.waitForSelector(standing, { state: 'detached' })
  await customer.goto(BASE + '/')
  await customer.waitForSelector(ad)
  step('the platform keeps the merchant off: no ad, the owner reads why; lifted, the ad is back')

  // ---- off again ----
  await ownerApi('POST', `${base}/plans/${brand}/stop`)
  await adminApi('PUT', '/admin/tg/setup', { enabled: false })
  step('the campaign and the switch off again')

  if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
  console.log('tg_care e2e passed')
  await browser.close()
} catch (e) {
  console.error(e)
  console.error(errors.join('\n'))
  await browser.close()
  process.exit(1)
}
})()
