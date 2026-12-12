// Chain stores, fourth batch ② (docs/CHAIN_DESIGN.md §10.2, §24.16, 效果图 11),
// in a real browser. A merchant of its own with three stores: 总店 (马卡蒂),
// BGC 店 and 宿务店; 马尼拉区 is 总店 and BGC 店. The head office's 小炒黄牛肉
// ₱400 and 农家小炒肉 ₱320 are handed down to all three. At the head office
// 市场营销 → 优惠券 the boss makes 满300减40 for 马尼拉区, the head office paying.
// BGC 店's coupon page lists it read only, marked 总部; 宿务店's does not. A
// customer claims it on 总店's page ("马尼拉区 2 家店可用"), sees it in 我的优惠,
// and pays ₱680 for ₱720 at BGC 店 with it; at 宿务店 it is listed but cannot
// be used: "这张券只能在马尼拉区 2 家店用" (LS3). The head office's page counts
// it: claimed at 总店, used at BGC 店.
// Usage: BASE_URL=http://localhost:8080 node e2e/chain_coupons.cjs   (needs seed data, OTP_DEV_ECHO)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { customerLogin } = require('./lib.cjs')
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
    'Idempotency-Key': 'lsc-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const text = async (page, sel) => (await page.locator(sel).first().innerText()).replace(/\s+/g, ' ').trim()
const tag = String(Date.now()).slice(-6)
const OWNER = `e2elsc${tag}`
const CHAIN = `E2E 连锁券 ${tag}`

// ---- the platform makes a merchant with three stores ----
const admin = await open({ width: 1280, height: 800 })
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
const mainSlug = `e2elsc-${tag}`, bgcSlug = `e2elsc-bgc-${tag}`, cebuSlug = `e2elsc-cebu-${tag}`
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: CHAIN, branch_name: '总店', slug: mainSlug,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '陈老板' } }), 'the merchant')
const mid = m.merchant_id
const mainID = m.branch_id
const branch = async (name, slug) => must(await api(admin, 'POST', `/admin/merchants/${mid}/branches`, { name, slug,
  timezone: 'Asia/Manila', currency: 'PHP' }), name).id
const bgcID = await branch('BGC 店', bgcSlug)
const cebuID = await branch('宿务店', cebuSlug)
await admin.close()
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

// ---- open all day for pickup, in the Philippines; the goods handed down; 马尼拉区 ----
const boss = await signIn(OWNER)
await boss.waitForURL('**/login/pick**')
for (const [id, name, lat, lng, city] of [[mainID, '总店', 14.5547, 121.0244, 'Makati'], [bgcID, 'BGC 店', 14.5509, 121.0503, 'Taguig'],
  [cebuID, '宿务店', 10.3157, 123.8854, 'Cebu City']]) {
  const b = `/merchant/branches/${id}`
  must(await api(boss, 'PUT', b + '/settings', { name, accept_timeout_minutes: 10, delivery_enabled: true, pickup_enabled: true,
    open_time: '00:00', close_time: '00:00' }), `${name} settings`)
  must(await api(boss, 'PUT', b + '/location', { lat, lng, address: `${name} 1 号`,
    region: { country_code: 'PH', country: 'Philippines', city } }), `${name} location`)
}
const dishes = must(await api(boss, 'POST', `/hq/${mid}/item-categories`, { name: '湘菜' }), 'HQ category').id
const good = async (code, name, price) => must(await api(boss, 'POST', `/hq/${mid}/items`, { category_id: dishes, code, name, price,
  dine_in_available: true, delivery_available: true, pickup_available: true, scope: { all: true, groups: [], stores: [] } }), name).id
await good('X01', '小炒黄牛肉', 40000)
await good('X02', '农家小炒肉', 32000)
must(await api(boss, 'POST', `/hq/${mid}/publish`, {}), 'the hand-down')
const manila = must(await api(boss, 'POST', `/hq/${mid}/groups`, { name: '马尼拉区', branches: [mainID, bgcID] }), '马尼拉区').id
step('三家店 (总店、BGC 店、宿务店) 自取全天; 小炒黄牛肉 ₱400、农家小炒肉 ₱320 下发; 马尼拉区 = 总店 + BGC 店')

// ---- 市场营销 → 优惠券: 满300减40 for 马尼拉区, the head office pays ----
await boss.goto(BASE + '/login/pick')
await boss.click(tid('pick-hq'))
await boss.locator(tid('hq-home')).waitFor()
await boss.click(tid('hq-nav-coupons'))
await boss.locator(tid('hq-coupon-list')).waitFor()
await boss.click(tid('hq-coupon-new'))
const form = boss.locator(tid('hq-coupon-form'))
await form.waitFor()
await form.locator(tid('hq-coupon-name')).fill('连锁满300减40')
await form.locator(tid('hq-coupon-kind')).selectOption('store_threshold')
await form.locator(tid('hq-coupon-threshold')).fill('300')
await form.locator(tid('hq-coupon-value')).fill('40')
await form.locator(tid('hq-coupon-days')).fill('7')
await form.locator(tid('hq-coupon-quota')).fill('100')
await form.locator(tid('hq-coupon-all')).uncheck()
await form.locator(`[data-group="${manila}"]`).check()
ok(await form.locator(tid('hq-coupon-funder-hq')).isChecked(), 'the head office pays by default')
ok(await form.locator(tid('hq-coupon-main')).isChecked(), 'each store\'s main brand by default')
await shot(boss, 'lsc01-form')
await form.locator(tid('hq-coupon-save')).click()
await form.waitFor({ state: 'detached' })
const row = boss.locator(`${tid('hq-coupon-list')} tr:has-text("连锁满300减40")`)
await row.locator(`${tid('hq-coupon-funder')}:has-text("总部出")`).waitFor()
await row.locator(`${tid('hq-coupon-status')}:has-text("领取中")`).waitFor()
await row.locator(`${tid('hq-coupon-stores')}:has-text("马尼拉区")`).waitFor()
await shot(boss, 'lsc02-hq-list')
step('总部 优惠券: 新建 连锁满300减40 (马尼拉区, 总部出), 领取中')

// ---- the stores' coupon pages: BGC 店 lists it read only, 宿务店 does not ----
const storeCoupons = async (id) => {
  await boss.goto(BASE + '/login/pick')
  await boss.click(`${tid('pick-row')}[data-branch="${id}"]`)
  await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
  await boss.goto(BASE + '/merchant/promos?tab=coupons')
  await boss.locator(tid('claim-batches')).waitFor()
}
await storeCoupons(cebuID)
expect(await boss.locator(tid('claim-hq-row')).count(), 0, '宿务店 is not in 马尼拉区')
await storeCoupons(bgcID)
const hqRow = boss.locator(`${tid('claim-hq-row')}:has-text("连锁满300减40")`)
await hqRow.locator(`${tid('claim-hq-tag')}:has-text("总部")`).waitFor()
expect(await hqRow.locator('button').count(), 0, 'no buttons on the head office coupon')
await hqRow.locator(':text("总部出")').waitFor()
await hqRow.scrollIntoViewIfNeeded()
await shot(boss, 'lsc03-store')
step('BGC 店 优惠券: 总部发的券 连锁满300减40 标“总部”“总部出”, 没有按钮; 宿务店 没有')

// ---- a customer claims it on 总店's page ----
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + `/s/${mainSlug}`)
const ticket = cust.locator(`${tid('store-coupon')}:has-text("马尼拉区 2 家店可用")`)
await ticket.waitFor()
await ticket.locator(tid('claim-btn')).click()
await cust.waitForURL(u => u.pathname === '/account/login')
await cust.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
await cust.check(tid('login-agree'))
await cust.click(tid('login-send'))
await cust.waitForURL(u => u.pathname.endsWith(`/s/${mainSlug}`))
await ticket.locator(tid('claim-btn')).click()
await cust.locator(tid('claim-note')).waitFor()
await ticket.locator(`${tid('claim-btn')}:has-text("已领取")`).waitFor()
await shot(cust, 'lsc04-claim')
await cust.goto(BASE + '/me/coupons')
const mine = cust.locator(`${tid('my-coupon')}:has-text("连锁满300减40")`)
await mine.waitFor()
ok((await mine.innerText()).includes('马尼拉区 2 家店可用'), 'my coupon says where it works: ' + await mine.innerText())
await shot(cust, 'lsc05-my-coupons')
step('顾客在 总店 页面领 连锁满300减40 (马尼拉区 2 家店可用); 我的优惠 写着 马尼拉区 2 家店可用')

// ---- used at BGC 店: 720.00 − 40.00 = 680.00 ----
async function toCheckout(slug) {
  await cust.goto(BASE + `/s/${slug}`)
  await cust.waitForSelector('.item')
  for (const d of ['小炒黄牛肉', '农家小炒肉']) await cust.click(`.item:has-text("${d}") .stepper button.fill`)
  await cust.click('.cartbar .btn.primary')
  await customerLogin(cust, null, { pickup: true })
  await cust.fill('input[autocomplete=name]', '陈小姐')
  await cust.waitForSelector(tid('checkout-total'))
}
await toCheckout(bgcSlug)
await cust.locator(`${tid('coupon-row')}:has-text("已选 1 张")`).waitFor()
await cust.locator(`${tid('checkout-total')}:has-text("680")`).waitFor()
await shot(cust, 'lsc06-bgc-checkout')
await cust.locator('.bottombar .btn.primary').click()
await cust.waitForURL('**/o/**')
await cust.waitForSelector(tid('status'))
step('BGC 店 自取 ₱720: 连锁券自动用上, 应付 ₱680')

await cust.goto(BASE + '/me/coupons')
await cust.click(tid('coupon-tab-used'))
await cust.locator(`${tid('my-coupon')}:has-text("连锁满300减40")`).waitFor()
step('我的优惠: 连锁满300减40 已使用')

// ---- at 宿务店 it is listed, not usable ----

// another coupon for the same customer is not possible (one each): the head office raises it to two each
const hqList = must(await api(boss, 'GET', `/hq/${mid}/coupons`), 'the head office coupons')
const hc = hqList.coupons[0]
must(await api(boss, 'PUT', `/hq/${mid}/coupons/${hc.id}`, { currency: 'PHP', name: hc.name, kind: hc.kind, value: hc.value,
  threshold: hc.threshold, valid_days: hc.valid_days, total_quota: hc.total_quota, per_customer: 2, order_kinds: hc.order_kinds,
  stores: { all: false, groups: [manila], stores: [] }, main_brand: true, chain_brand_ids: [], hq_funded: true }), 'two each')
await cust.goto(BASE + `/s/${bgcSlug}`)
const bgcTicket = cust.locator(`${tid('store-coupon')}:has-text("马尼拉区 2 家店可用")`)
await bgcTicket.locator(tid('claim-btn')).click()
await cust.locator(tid('claim-note')).waitFor()
await toCheckout(cebuSlug)
await cust.locator(`${tid('coupon-row')}:has-text("这单用不了")`).waitFor()
await cust.click(tid('coupon-row'))
const sheet = cust.locator(tid('coupon-sheet'))
await sheet.waitFor()
await sheet.locator(':text("这张券只能在马尼拉区 2 家店用")').waitFor()
await shot(cust, 'lsc07-cebu-sheet')
await cust.click(tid('coupon-done'))
await cust.locator(`${tid('checkout-total')}:has-text("720")`).waitFor()
step('在 BGC 店 再领一张; 宿务店 结算: 列出来但不能用, “这张券只能在马尼拉区 2 家店用”, 应付 ₱720')

// ---- the head office's page: claimed at 总店 and BGC 店, used at BGC 店 ----
await boss.goto(BASE + '/login/pick')
await boss.click(tid('pick-hq'))
await boss.locator(tid('hq-home')).waitFor()
await boss.click(tid('hq-nav-coupons'))
await row.locator(`${tid('hq-coupon-claimed')}:has-text("2")`).waitFor()
await row.locator(`${tid('hq-coupon-by-store')}:has-text("总店：领 1 · 用 0")`).waitFor()
await row.locator(`${tid('hq-coupon-by-store')}:has-text("BGC 店：领 1 · 用 1")`).waitFor()
await shot(boss, 'lsc08-hq-counts')
step('总部 优惠券: 已领 2, 总店 领 1 · 用 0, BGC 店 领 1 · 用 1')

// a phone
const phone = await signIn(OWNER, { width: 390, height: 844 })
await phone.goto(BASE + '/login/pick')
await phone.click(tid('pick-hq'))
await phone.goto(BASE + '/hq/coupons')
await phone.locator(`${tid('hq-coupon-list')} tr:has-text("连锁满300减40")`).waitFor()
await shot(phone, 'lsc09-phone')
step('手机: 总部 优惠券 fits')

if (errors.length) throw new Error(errors.join('\n'))
await browser.close()
console.log('chain coupons: all good')
})().catch(e => { console.error(e); process.exit(1) })
