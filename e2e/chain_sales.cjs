// Chain stores, second batch second half ⑥ (docs/CHAIN_DESIGN.md §12.2,
// 效果图 13), in a real browser. A merchant of its own with two stores: the
// head office's 酸梅汤 ₱80 handed down to both, 总店's own 奶茶 ₱120, BGC
// 店's own 咖啡 ₱90. A table at each is paid (总店 2 酸梅汤 + 奶茶 in cash,
// BGC 店 酸梅汤 + 咖啡 by card) and BGC 店 takes an order for a customer, 2
// 酸梅汤 to pick up, paid online. At the head office 报表 → 营业报表: by store (each
// its own takings, the sum the two added up), the goods across the stores
// (酸梅汤 5 from both, a row opening each store's part, each store's own goods
// on their own), by channel (dine-in and taken by staff adding up to the
// total), by hour (the peak), the channel narrowing the goods, and the Excel.
// Then 3下② (§24.14): 总店's own brand goes up as 一品湘, and the brand
// filter counts its orders only (总店 ₱280; BGC 店 has no outlet of it).
// Usage: BASE_URL=http://localhost:8080 node e2e/chain_sales.cjs   (needs seed data, OTP_DEV_ECHO)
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
  page.on('dialog', d => d.accept())
  return page
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json',
    'Idempotency-Key': 'lsr-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tag = String(Date.now()).slice(-6)
const OWNER = `e2elsr${tag}`
const CHAIN = `E2E 报表 ${tag}`

// ---- the platform makes a merchant with two stores ----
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
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: CHAIN, branch_name: '总店', slug: `e2elsr-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '陈老板' } }), 'the merchant')
const mid = m.merchant_id
const mainID = m.branch_id
const bgcID = must(await api(admin, 'POST', `/admin/merchants/${mid}/branches`, { name: 'BGC 店', slug: `e2elsr-bgc-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP' }), 'BGC 店').id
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

// ---- the goods: the head office's 酸梅汤 handed down, each store's own ----
const boss = await signIn(OWNER)
await boss.waitForURL('**/login/pick**')
const drinks = must(await api(boss, 'POST', `/hq/${mid}/item-categories`, { name: '饮品' }), 'HQ category').id
const plum = must(await api(boss, 'POST', `/hq/${mid}/items`, { category_id: drinks, code: 'D01', name: '酸梅汤', price: 8000,
  dine_in_available: true, delivery_available: true, pickup_available: true, scope: { all: true, groups: [], stores: [] } }), '酸梅汤').id
must(await api(boss, 'POST', `/hq/${mid}/publish`, {}), 'the hand-down')
async function copyOf(branch) {
  const menu = must(await api(boss, 'GET', `/merchant/branches/${branch}/menu`), 'the menu')
  const it = menu.categories.flatMap(c => c.items).find(i => i.hq?.item_id === plum)
  ok(it && it.price === 8000, `酸梅汤 at ${branch}: ${JSON.stringify(it)}`)
  return it.id
}
async function own(branch, name, price, table) {
  const cat = must(await api(boss, 'POST', `/merchant/branches/${branch}/categories`, { name: '本店' }), 'a category').id
  const item = must(await api(boss, 'POST', `/merchant/branches/${branch}/items`, { category_id: cat, name, price, published: true,
    pickup_available: true, delivery_available: true }), name).id
  const t = must(await api(boss, 'POST', `/merchant/branches/${branch}/tables`, { name: table, active: true, area: '大厅', seats: 4 }), 'a table').id
  return { item, table: t, plum: await copyOf(branch) }
}
async function paidTable(s, items, pay) {
  const bill = must(await api(boss, 'POST', `/merchant/tables/${s.table}/open`, { guests: 2, tags: [] }), 'open the table')
  const b = must(await api(boss, 'POST', `/merchant/table-sessions/${bill.session_id}/batches`, { items }), 'the round')
  for (const it of b.order.items) must(await api(boss, 'POST', `/merchant/bill-items/${it.id}/serve`, {}), 'served')
  const done = must(await api(boss, 'POST', `/merchant/table-sessions/${bill.session_id}/close`, { pay_type: pay,
    amount_received: b.order.totals.total, expected_manifest_version: b.order.manifest_version }), 'paid')
  return done.order.totals.total
}
const main = await own(mainID, '奶茶', 12000, 'A1')
const bgc = await own(bgcID, '咖啡', 9000, 'B1')
// hand-worked: 总店 2 × 80 + 120 = ₱280 in cash; BGC 店 80 + 90 = ₱170 by card
expect(await paidTable(main, [{ item_id: main.plum, qty: 2 }, { item_id: main.item, qty: 1 }], 'cash'), 28000, '总店 table')
expect(await paidTable(bgc, [{ item_id: bgc.plum, qty: 1 }, { item_id: bgc.item, qty: 1 }], 'card'), 17000, 'BGC 店 table')
// paid online when taken (GCash or the like, what the platform offers in the Philippines)
must(await api(boss, 'PUT', `/merchant/branches/${bgcID}/location`, { lat: 14.5509, lng: 121.0503, address: '',
  region: { country_code: 'PH', country: 'Philippines', city: 'Taguig' } }), 'BGC 店 in the Philippines')
const gcash = (must(await api(boss, 'GET', `/merchant/branches/${bgcID}/pay-options`), 'the ways to pay').channels ?? []).find(c => c.enabled !== false)
ok(gcash, 'an online way to pay in the Philippines')
const taken = must(await api(boss, 'POST', `/merchant/branches/${bgcID}/staff-orders`, { member: { phone: '+6391788' + tag, source: 'wechat',
  name: 'E2E 报表' }, service_type: 'pickup', items: [{ item_id: bgc.plum, qty: 2 }], accept: true, pay: { type: 'online', channel_id: gcash.id } }),
'taken for a customer').order
expect(taken.payment_status, 'paid', 'paid when taken')
expect(taken.totals.total, 16000, 'BGC 店 2 × 80')
step('总部 酸梅汤 ₱80 handed down to both; 总店 table ₱280 cash, BGC 店 table ₱170 card, BGC 店 takes 2 酸梅汤 ₱160 for a customer')

// ---- 报表 → 营业报表 ----
await boss.goto(BASE + '/login/pick')
await boss.click(tid('pick-hq'))
await boss.locator(tid('hq-home')).waitFor()
await boss.click(tid('hq-nav-sales'))
const page = boss.locator(tid('hq-sales'))
await page.waitFor()
await boss.click('[data-period="today"]')
const byStore = boss.locator(tid('hq-sales-by-store'))
await byStore.locator(`tr[data-store="${mainID}"] [data-f="total"]:has-text("₱280")`).waitFor()
await byStore.locator(`tr[data-store="${bgcID}"] [data-f="total"]:has-text("₱330")`).waitFor()
await byStore.locator(`tr[data-store="${bgcID}"] [data-f="count"]:has-text("2")`).waitFor()
// LS6: together ₱280 + ₱330 = ₱610 from 3 orders
await boss.locator(`${tid('hq-sales-sum')} [data-f="total"]:has-text("₱610")`).waitFor()
await boss.locator(`${tid('hq-sales-sum')} [data-f="count"]:has-text("3")`).waitFor()
await shot(boss, 'lsr01-by-store')
step('营业报表 按店对比 今天: 总店 ₱280, BGC 店 ₱330 from 2, 2 家店合计 ₱610 from 3')

await boss.click(`${tid('hq-sales-tabs')} [data-tab="items"]`)
const items = boss.locator(tid('hq-sales-items'))
const row = (name) => items.locator(`.hq-sa-item[data-item="${name}"]`)
// new stores take tax 12% inside their prices; the goods are before tax (BK5), hand-worked:
// 总店's table 280 × 12/112 = 30.00 shared 17.142 / 12.857 → 17.14 + 12.85 short 1 cent,
// 奶茶 has the bigger fraction → 17.14 / 12.86: 酸梅汤 160 − 17.14 = 142.86, 奶茶 120 − 12.86 = 107.14;
// BGC 店's table 170 × 12/112 = 18.214 → 18.21 shared 8.569 / 9.640 → 8.56 + 9.64 short 1 cent,
// 酸梅汤 has the bigger fraction → 8.57 / 9.64: 酸梅汤 80 − 8.57 = 71.43, 咖啡 90 − 9.64 = 80.36;
// the order taken 160 × 12/112 = 17.142 → 17.14: 酸梅汤 142.86.
// 酸梅汤 2 at 总店 + 1 + 2 at BGC 店 = 5, 142.86 + 71.43 + 142.86 = ₱357.15
await row('酸梅汤').locator('[data-f="qty"]:has-text("5")').waitFor()
await row('酸梅汤').locator('[data-f="amount"]:has-text("₱357.15")').waitFor()
await row('酸梅汤').locator('em.hq:has-text("总部")').waitFor()
await row('奶茶').locator('em.own:has-text("总店 本地")').waitFor()
await row('奶茶').locator('[data-f="amount"]:has-text("₱107.14")').waitFor()
await row('咖啡').locator('[data-f="amount"]:has-text("₱80.36")').waitFor()
const order = await items.locator('.hq-sa-item').evaluateAll(els => els.map(e => e.getAttribute('data-item')))
expect(order.join(','), '酸梅汤,奶茶,咖啡', 'the most portions first, then what they brought in')
await row('酸梅汤').click()
const parts = items.locator('[data-stores-of="酸梅汤"]')
await parts.locator(`[data-store="${mainID}"] [data-f="qty"]:has-text("2")`).waitFor()
await parts.locator(`[data-store="${bgcID}"] [data-f="qty"]:has-text("3")`).waitFor()
await parts.locator(`[data-store="${mainID}"] [data-f="amount"]:has-text("₱142.86")`).waitFor()
await parts.locator(`[data-store="${bgcID}"] [data-f="amount"]:has-text("₱214.29")`).waitFor()
await boss.locator(tid('hq-sales-legend')).waitFor()
await shot(boss, 'lsr02-by-good')
step('按商品 (不含税): 总部 酸梅汤 5 份 ₱357.15 (总店 2 ₱142.86, BGC 店 3 ₱214.29), then 总店 本地 奶茶 ₱107.14, BGC 店 咖啡 ₱80.36')

await boss.click(`${tid('hq-sales-tabs')} [data-tab="channels"]`)
const chans = boss.locator(tid('hq-sales-channels'))
// dine-in ₱280 + ₱170 = ₱450 from 2; taken by staff ₱160 from 1; together ₱610
await chans.locator('tr[data-channel="dine_in"] [data-f="amount"]:has-text("₱450")').waitFor()
await chans.locator('tr[data-channel="dine_in"] [data-f="count"]:has-text("2")').waitFor()
await chans.locator('tr[data-channel="staff"] [data-f="amount"]:has-text("₱160")').waitFor()
await chans.locator(`tr[data-channel="staff"] [data-store="${mainID}"]:has-text("—")`).waitFor()
await chans.locator('tfoot [data-f="amount"]:has-text("₱610")').waitFor()
await shot(boss, 'lsr03-by-channel')
step('按渠道: 堂食 ₱450 from 2, 代客下单 ₱160 (BGC 店 only), 合计 ₱610')

await boss.click(`${tid('hq-sales-tabs')} [data-tab="hours"]`)
const hours = boss.locator(tid('hq-sales-hours'))
await hours.locator('.hq-sa-chart .col').first().waitFor()
expect(await hours.locator('.hq-sa-chart .col').count(), 24, 'the hours of the day')
await boss.locator(tid('hq-sales-peak')).waitFor()
const counts = await hours.locator('tbody tr [data-f="count"]').allInnerTexts()
expect(counts.reduce((a, b) => a + Number(b), 0), 3, 'the hours add up to the orders')
await shot(boss, 'lsr04-by-hour')
step('按时段: 24 hours, the peak named, the hours adding up to 3 orders')

// the channel narrows the goods: dine-in 酸梅汤 3, 142.86 + 71.43 = ₱214.29
await boss.selectOption(tid('hq-sales-channel'), 'dine_in')
await boss.click(`${tid('hq-sales-tabs')} [data-tab="items"]`)
await row('酸梅汤').locator('[data-f="qty"]:has-text("3")').waitFor()
await row('酸梅汤').locator('[data-f="amount"]:has-text("₱214.29")').waitFor()
await boss.click(`${tid('hq-sales-tabs')} [data-tab="stores"]`)
await boss.locator(`${tid('hq-sales-sum')} [data-f="total"]:has-text("₱610")`).waitFor()
const href = await boss.locator(tid('hq-sales-export')).getAttribute('href')
ok(href.includes('channel=dine_in'), 'the export has the channel')
const xlsx = await boss.evaluate(async (u) => { const r = await fetch(u); return [r.status, r.headers.get('content-type')] }, href)
expect(xlsx[0], 200, 'the export')
ok(/spreadsheet/.test(xlsx[1]), 'an Excel file')
step('渠道 堂食: 酸梅汤 3 份 ₱214.29, 按店对比 still the whole ₱610; Excel export')

// ---- 品牌筛选 (3下②): 总店's own brand goes up as 一品湘; BGC 店 has no outlet of it ----
const mainBrand = must(await api(boss, 'GET', `/merchant/branches/${mainID}/brands`), 'the brands').brands.find(b => b.is_main).id
const chainID = must(await api(boss, 'POST', `/hq/${mid}/brands`, { name: '一品湘', name_en: 'Yi Pin Xiang', code: `R${tag}`,
  from_brand_id: mainBrand }), '一品湘').id
await boss.reload()
await boss.locator(tid('hq-sales')).waitFor()
await boss.click('[data-period="today"]')
await boss.selectOption(tid('hq-sales-brand'), String(chainID))
await byStore.locator(`tr[data-store="${mainID}"] [data-f="total"]:has-text("₱280")`).waitFor()
await boss.locator(`${tid('hq-sales-sum')} [data-f="total"]:has-text("₱280")`).waitFor()
expect(await byStore.locator(`tr[data-store="${bgcID}"]`).count(), 0, 'BGC 店 has no outlet of the brand')
ok((await boss.locator(tid('hq-sales-export')).getAttribute('href')).includes(`brand=${chainID}`), 'the export has the brand')
await shot(boss, 'lsr06-brand')
step('品牌 一品湘: 只算 总店 ₱280, BGC 店 没有这个品牌不列')

// a phone
const phone = await signIn(OWNER, { width: 390, height: 844 })
await phone.goto(BASE + '/login/pick')
await phone.click(tid('pick-hq'))
await phone.goto(BASE + '/hq/sales')
await phone.locator(tid('hq-sales')).waitFor()
await phone.click('[data-period="today"]')
await phone.click(`${tid('hq-sales-tabs')} [data-tab="items"]`)
await phone.locator('.hq-sa-item[data-item="酸梅汤"] [data-f="qty"]:has-text("5")').waitFor()
await shot(phone, 'lsr05-phone')
step('手机: 按商品 fits')

if (errors.length) throw new Error(errors.join('\n'))
await browser.close()
console.log('chain sales report: all good')
})().catch(e => { console.error(e); process.exit(1) })
