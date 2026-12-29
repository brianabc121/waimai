// 竞价推广 第二批 (docs/MALL_ADS_DESIGN.md §18.2, §18.3): the platform turns
// sponsored listings on and the Philippines with them (a higher floor that
// does not wait 7 days is refused); 金黄鸡排's owner starts a campaign at
// ₱3.00 a click, ₱50.00 a day, and the overview says the credit cannot pay
// one click until the platform writes ₱100.00 in. A customer at the Makati
// spot sees 金黄鸡排 second, marked 广告 ⓘ with why; opens it (charged the
// floor: nobody next) and again (the same customer within 24 hours: not
// charged). The owner reads both clicks with the sum and the reason; the
// platform gives the charged one back and the credit is whole again;
// pauses the campaign with why, which the owner reads, and resumes it.
// At the end the campaign and the switch are off again.
// Every amount on a page is the server's.
// Usage: BASE_URL=http://localhost:8080 node e2e/tg_ads.cjs   (needs seed data)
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
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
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

  // ---- the platform turns the ads on, and the Philippines ----
  await admin.goto(BASE + '/admin/tg-ads')
  await admin.waitForSelector(tid('atga-countries'))
  await admin.waitForSelector(tid('nav-tg-ads'))
  if ((await text(admin, tid('atga-switch-state'))) === '关着') {
    await admin.click(tid('atga-switch'))
    await admin.waitForFunction(() => document.querySelector('[data-testid=atga-switch-state]')?.textContent?.trim() === '开着')
  }
  const ph = `${tid('atga-country')}[data-cc=PH]`
  if (!(await admin.locator(`${ph}[data-on="1"]`).count())) await admin.click(`${ph} ${tid('atga-country-flip')}`)
  await admin.waitForSelector(`${ph}[data-on="1"]`)
  // the floor on top, the least budget a day under it, each kind of place its own
  expect(cents(await text(admin, `${ph} td:nth-child(3) > span`)), 100, 'the floor near the customer in the Philippines')
  expect(cents(await text(admin, `${ph} ${tid('atga-min')}[data-kind=nearby]`)), 5000, 'the least budget a day near the customer in the Philippines')
  // a higher floor tomorrow is refused: it waits 7 days at the soonest
  const tomorrow = new Date(Date.now() + 86400000)
  const local = new Date(tomorrow.getTime() - tomorrow.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
  await admin.fill(tid('atga-f-floor'), '2.00')
  await admin.fill(tid('atga-f-min'), '50.00')
  await admin.fill(tid('atga-f-at'), local)
  await admin.fill(tid('atga-f-note'), '试一下提前一天涨价')
  await admin.click(tid('atga-f-save'))
  await admin.waitForSelector(`${tid('atga-f-error')}:has-text("最早 7 天后生效")`)
  await shot(admin, 'tg-ads-admin-setup')
  step('the platform turns sponsored listings on, and the Philippines; a higher floor tomorrow is refused')

  // ---- the owner starts a campaign ----
  await owner.goto(BASE + '/merchant/tg')
  await owner.waitForSelector(tid('tg-o-plans'))
  const row = `${tid('tg-o-plan')}`
  expect(await owner.locator(row).first().getAttribute('data-state'), 'none', 'the brand has no campaign yet')
  await owner.locator(`${row} ${tid('tg-o-edit')}`).first().click()
  await owner.waitForSelector(tid('tg-plan-bid'))
  expect(await owner.inputValue(tid('tg-plan-bid')), '1.00', 'the bid starts at the floor')
  await owner.fill(tid('tg-plan-bid'), '0.50')
  await owner.fill(tid('tg-plan-budget'), '50.00')
  await owner.click(tid('tg-plan-save'))
  await owner.waitForSelector(`${tid('tg-plan-error')}:has-text("不能低于底价 ₱1")`)
  await owner.fill(tid('tg-plan-bid'), '3.00')
  await owner.click(tid('tg-plan-save'))
  await owner.waitForSelector(tid('tg-plan-notice'))
  expect(await text(owner, tid('tg-plan-state')), '投放中', 'the campaign runs')
  expect((await text(owner, tid('tg-plan-preview'))).replace(/\s/g, ''), '广告i金黄鸡排★4.5', 'what the customer sees')
  await shot(owner, 'tg-ads-plan')
  await owner.click(tid('tg-tab-overview'))
  await owner.waitForSelector(`${tid('tg-o-note')}:has-text("不够付一次点击")`)
  step('the owner starts a campaign at ₱3.00 a click, ₱50.00 a day (below the floor refused); the overview says the credit cannot pay a click')

  // ---- the platform writes ₱100.00 in ----
  const plans = await ownerApi('GET', `/merchant/branches/${bid}/tg/plans`)
  const plan = plans.brands.find(b => b.plan).plan
  await adminApi('POST', `/admin/tg/merchants/${plan.merchant_id}/receipt`, { currency: 'PHP', amount: 10000, method: '现金', note: '业务员当面收' },
    { 'Idempotency-Key': 'e2e-tg-ads-' + Date.now() })
  await owner.reload()
  await owner.waitForSelector(tid('tg-o-plans'))
  expect(cents(await text(owner, tid('tg-o-available'))), 10000, 'the credit available')
  expect(await owner.locator(`${row}[data-state=on]`).count(), 1, 'the campaign runs')
  step('the platform writes ₱100.00 in: the campaign runs')

  // ---- a customer at the Makati spot ----
  const spot = { lat: 14.5547, lng: 121.0244 }
  const customer = await open({ width: 390, height: 844 },
    `localStorage.setItem('mall_loc', JSON.stringify({ source: 'place', lat: ${spot.lat}, lng: ${spot.lng}, name: 'Makati 测试点', manual: true }))`)
  await customer.goto(BASE + '/')
  await customer.waitForSelector(tid('mall-stores'))
  const ad = `${tid('mall-store')}[data-ad="1"]`
  await customer.waitForSelector(ad)
  expect(await customer.locator(ad).count(), 1, 'one ad among eight stores that deliver')
  expect(await customer.locator(ad).getAttribute('data-slug'), 'cutlet', 'the ad is 金黄鸡排')
  const slugs = await customer.locator(`${tid('mall-stores')} ${tid('mall-store')}`).evaluateAll(els => els.map(e => e.getAttribute('data-slug')))
  expect(slugs.indexOf('cutlet'), 1, 'the ad is second')
  expect(slugs.filter(s => s === 'cutlet').length, 1, 'the store once on the page')
  expect((await text(customer, `${ad} ${tid('mall-ad')}`)).replace(/\s/g, ''), '广告i', 'the card says 广告 ⓘ')
  await customer.click(`${ad} ${tid('mall-ad')}`)
  await customer.waitForSelector(`${tid('mall-ad-why')}:has-text("付费推广")`)
  expect(new URL(customer.url()).pathname, '/', 'the ⓘ does not open the store')
  await shot(customer, 'tg-ads-why')
  await customer.click(tid('mall-ad-why-ok'))
  await customer.waitForSelector(tid('mall-ad-why'), { state: 'detached' })
  await customer.waitForTimeout(1300) // seen: half on the screen for a second
  const first = customer.waitForResponse(r => r.url().endsWith('/api/v1/mall/tg/click'))
  await customer.click(`${ad} h3`)
  expect((await first).status(), 200, 'the first click is booked') // charged or not: the owner's list below
  await customer.waitForURL(u => u.pathname === '/mall/s/cutlet')
  await customer.goBack()
  await customer.waitForSelector(ad)
  const again = customer.waitForResponse(r => r.url().endsWith('/api/v1/mall/tg/click'))
  await customer.click(`${ad} h3`)
  expect((await again).status(), 200, 'the second click is booked')
  step('the customer sees 金黄鸡排 second, marked 广告 ⓘ with why; the first open is charged, the second is not')

  // ---- the owner reads the clicks ----
  await owner.goto(BASE + '/merchant/tg?tab=clicks')
  await owner.waitForSelector(tid('tg-cl-row'))
  const paid = `${tid('tg-cl-row')}[data-charged="1"]`
  expect(await owner.locator(paid).count(), 1, 'one charged click')
  expect(cents(await text(owner, `${paid} ${tid('tg-cl-price')}`)), 100, 'charged the floor: nobody next')
  expect((await text(owner, paid)).includes('后面没有别的计划，扣底价'), true, 'the reason of the price')
  expect((await text(owner, `${tid('tg-cl-row')}[data-reason=again]`)).includes('24 小时内第二次'), true, 'why the second was not charged')
  await shot(owner, 'tg-ads-clicks')
  await owner.click(tid('tg-tab-overview'))
  await owner.waitForSelector(tid('tg-o-paid'))
  expect(await text(owner, tid('tg-o-paid')), '1', 'paid clicks today')
  expect(cents(await text(owner, tid('tg-o-available'))), 9900, 'the credit available after one click')
  await shot(owner, 'tg-ads-overview')
  step('the owner reads the charged click with its sum and the second with its reason')

  // ---- the platform gives the click back, pauses and resumes ----
  await admin.goto(BASE + `/admin/tg-ads?tab=clicks&plan=${plan.id}`)
  await admin.waitForSelector(`${tid('atga-click')}[data-charged="1"]`)
  await admin.click(`${tid('atga-click')}[data-charged="1"] ${tid('atga-back-open')}`)
  await admin.fill(tid('atga-back-note'), '测试点击，退回')
  await admin.click(tid('atga-back-save'))
  await admin.waitForSelector(`${tid('atga-click')}[data-charged="1"]`, { state: 'detached' })
  await admin.click(tid('atga-tab-plans'))
  const aplan = `${tid('atga-plan')}[data-plan="${plan.id}"]`
  await admin.waitForSelector(aplan)
  await admin.click(`${aplan} ${tid('atga-pause-open')}`)
  await admin.fill(tid('atga-pause-note'), '商品图和店里卖的不一样，请改')
  await admin.click(tid('atga-pause-save'))
  await admin.waitForSelector(`${aplan}[data-state=paused]`)
  await owner.reload()
  await owner.waitForSelector(`${tid('tg-o-note')}:has-text("商品图和店里卖的不一样")`)
  expect(cents(await text(owner, tid('tg-o-available'))), 10000, 'the credit is whole again')
  await owner.goto(BASE + '/merchant/tg?tab=clicks')
  await owner.waitForSelector(`${tid('tg-cl-row')}:has-text("平台退回了：测试点击，退回")`)
  await admin.click(`${aplan} ${tid('atga-resume')}`)
  await admin.waitForSelector(`${aplan}[data-state=on]`)
  step('the platform gives the click back (the credit whole again), pauses the campaign with why the owner reads, and resumes it')

  // ---- off again ----
  await owner.goto(BASE + '/merchant/tg')
  await owner.waitForSelector(`${row}[data-state=on] ${tid('tg-o-stop')}`)
  await owner.click(`${row}[data-state=on] ${tid('tg-o-stop')}`)
  await owner.waitForSelector(`${row}[data-state=off]`)
  await admin.goto(BASE + '/admin/tg-ads')
  await admin.waitForSelector(tid('atga-switch'))
  await admin.click(tid('atga-switch'))
  await admin.waitForFunction(() => document.querySelector('[data-testid=atga-switch-state]')?.textContent?.trim() === '关着')
  step('the owner turns the campaign off and the platform the switch')

  if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
  console.log('tg_ads e2e passed')
  await browser.close()
} catch (e) {
  console.error(e)
  console.error(errors.join('\n'))
  await browser.close()
  process.exit(1)
}
})()
