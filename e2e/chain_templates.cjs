// Chain stores, second batch second half ② (docs/CHAIN_DESIGN.md §7.6,
// LS-S1b of docs/PRICING_CHECK.md), in a real browser. A merchant of its own
// with T3 店 (in 机场店, +15% up to ₱5) and BGC 店. The boss writes the head
// office's option template 加料 (珍珠 +₱10, 芝士奶盖 +₱15) on the head
// office's template page, puts it and 杯型 (中杯, 大杯 +₱5) on 珍珠奶茶 ₱120
// in the good's editor with 大杯 at +₱6 on this good, and hands it down: T3
// sells it at ₱140 (138.00 → 140.00) with the choices at the head office's
// prices (a plan does not touch them). At T3 店 the copy of 加料 is marked
// 总部 and locked; the store prices its own 珍珠 ₱9.50 and 芝士奶盖 ₱16
// (±10%; ₱17 is refused). The head office makes 珍珠 ₱12: the hand-down
// says one of the store's own prices of choices goes back (9.50 is out of
// 10.80–13.20) and one stays (16.00).
// Usage: BASE_URL=http://localhost:8080 node e2e/chain_templates.cjs   (needs seed data, OTP_DEV_ECHO)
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
    'Idempotency-Key': 'lsq-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }

const tag = String(Date.now()).slice(-6)
const OWNER = `e2elsq${tag}`
const CHAIN = `E2E 总部选项模板 ${tag}`

// ---- the platform makes a merchant with two stores ----
const admin = await open({ width: 1280, height: 800 })
await admin.goto(BASE + '/admin/login')
async function patient(page, call, what) {
  for (let i = 0; ; i++) {
    const r = await call()
    if (r.status !== 429 || i >= 6) return must(r, what)
    await page.waitForTimeout(10000)
  }
}
const first = await patient(admin, () => api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
await patient(admin, () => api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: CHAIN, branch_name: 'T3 店', slug: `e2elsq-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '林老板' } }), 'the merchant')
const mid = m.merchant_id, t3 = m.branch_id
must(await api(admin, 'POST', `/admin/merchants/${mid}/branches`, { name: 'BGC 店', slug: `e2elsq-bgc-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP' }), 'BGC 店')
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

// ---- 机场店 +15% up to ₱5; 杯型 by the API ----
const boss = await signIn(OWNER)
await boss.waitForURL('**/login/pick**')
const gid = must(await api(boss, 'POST', `/hq/${mid}/groups`, { name: '机场店', kind: 'type', branches: [t3] }), '机场店').id
must(await api(boss, 'POST', `/hq/${mid}/price-plans`, { group_id: gid, pct_bp: 1500, round_to: 500 }), 'the plan')
must(await api(boss, 'POST', `/hq/${mid}/option-templates`, { purpose: 'spec', name: '杯型', title: '杯型', priced: true, min_select: 1, max_select: 1,
  items: [{ name: '中杯', price: 0 }, { name: '大杯', price: 500 }] }), '杯型')
const cat = must(await api(boss, 'POST', `/hq/${mid}/item-categories`, { name: '奶茶' }), '奶茶').id
const hid = must(await api(boss, 'POST', `/hq/${mid}/items`, { category_id: cat, name: '珍珠奶茶', price: 12000, pickup_available: true,
  delivery_available: true, price_rule: 'range', range_bp: 1000, scope: { all: true } }), '珍珠奶茶').id
await boss.click(tid('pick-hq'))
await boss.waitForURL(u => u.pathname === '/hq')

// ---- 加料 on the head office's template page ----
await boss.click(tid('hq-nav-templates'))
await boss.locator(tid('hq-templates')).waitFor()
await boss.locator(`${tid('ot-item-杯型')}`).waitFor()
expect(await boss.locator(tid('ot-starters')).count(), 0, 'no ready-made templates at the head office')
await boss.click(tid('ot-new'))
expect(await boss.locator(tid('ot-start-order_note')).count(), 0, 'no note for the whole order at the head office')
await boss.click(tid('ot-start-addon'))
await boss.fill(tid('ot-name'), '加料')
await boss.fill(tid('ot-title'), '加料')
const rows = boss.locator(tid('ot-row'))
await rows.nth(0).locator(tid('ot-row-name')).fill('珍珠')
await rows.nth(0).locator(tid('ot-price')).fill('10')
await rows.nth(1).locator(tid('ot-row-name')).fill('芝士奶盖')
await rows.nth(1).locator(tid('ot-price')).fill('15')
expect(await boss.locator(tid('ot-sold')).count(), 0, 'sold out is the stores’')
await shot(boss, 'lsq01-hq-template')
await boss.click(tid('ot-save'))
await boss.locator(tid('ot-notice')).waitFor()
await boss.locator(tid('ot-item-加料')).waitFor()
step('总部 选项模板: 写“加料”（珍珠 +₱10、芝士奶盖 +₱15），没有“常用模板”、整单备注和售罄栏')

// ---- on 珍珠奶茶, 大杯 +₱6 on this good, handed down ----
await boss.click(tid('hq-nav-items'))
await boss.locator(`${tid('hq-item-list')} ${tid('hq-item-open')}:has-text("珍珠奶茶")`).click()
await boss.locator(tid('hq-item-edit')).waitFor()
for (const name of ['杯型', '加料']) {
  await boss.click(tid('hq-item-tpl-add'))
  const pick = boss.locator(tid('hq-item-tpl-pick'))
  const value = await pick.locator(`option:has-text("${name}")`).getAttribute('value')
  await pick.selectOption(value)
  await boss.locator(tid(`hq-item-tpl-${name}`)).waitFor()
}
await boss.locator(`${tid('hq-item-ov-row-大杯')} ${tid('hq-item-ov-price')}`).fill('6')
await shot(boss, 'lsq02-hq-item-templates')
await boss.click(tid('hq-item-save-pub'))
const drawer = boss.locator(tid('hq-publish-drawer'))
await drawer.locator(`.hq-ps[data-store="${t3}"] .hq-pl:has-text("₱140")`).waitFor()
await boss.click(tid('hq-publish-go'))
await boss.locator(`${tid('hq-item-notice')}`).waitFor()
const milkAt = async (branch) => must(await api(boss, 'GET', `/merchant/branches/${branch}/menu`), 'menu').categories.flatMap(c => c.items).find(i => i.hq)
const opt = (it, group, name) => it.groups.find(g => g.name === group)?.options.find(o => o.name === name)
let milk = await milkAt(t3)
expect(milk.price, 14000, 'T3 sells 珍珠奶茶 at ₱140') // 120.00 × 1.15 = 138.00 → 140.00
expect(opt(milk, '杯型', '大杯').price_delta, 600, '大杯 +₱6 on this good')
expect(opt(milk, '加料', '珍珠').price_delta, 1000, '珍珠 +₱10 (a plan does not touch choices)')
step('珍珠奶茶 套“杯型”“加料”，大杯这件商品 +₱6 → 保存并下发: T3 ₱140，大杯 +₱6，珍珠 +₱10')

// ---- at T3 店: the copy is the head office's and locked ----
await boss.click(tid('hq-enter'))
await boss.locator(`${tid('hq-enter-menu')} [data-store="${t3}"]`).click()
await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
await boss.goto(BASE + '/merchant/menu?tab=templates')
await boss.locator(`${tid('ot-item-加料')} ${tid('ot-hq-tag')}:has-text("总部")`).click()
await boss.locator(`${tid('ot-hq-locked')}:has-text("只有总部能改")`).waitFor()
ok(await boss.locator(tid('ot-name')).isDisabled(), 'the name is the head office’s')
ok(await boss.locator(tid('ot-price')).first().isDisabled(), 'so are the prices')
ok(!(await boss.locator(tid('ot-sold')).first().isDisabled()), 'sold out is the store’s')
expect(await boss.locator(tid('ot-delete')).count(), 0, 'no deleting it')
await shot(boss, 'lsq03-store-copy')
step('T3 店 商品管理 → 选项模板: “加料”标“总部”，名字和价格锁住，只能点售罄，不能删')

// ---- the store's own prices of choices: 珍珠 ₱9.50, 芝士奶盖 ₱16 (₱17 refused) ----
await boss.goto(BASE + '/merchant/menu')
await boss.locator(`${tid(`item-row-${milk.id}`)} ${tid('item-local-price')}`).click()
const lp = boss.locator(tid('local-price'))
await lp.locator(tid('local-price-opts')).waitFor()
await lp.locator(`${tid('local-price-opt-芝士奶盖')}:has-text("₱13.50 – ₱16.50")`).waitFor()
await lp.locator(`${tid('local-price-opt-芝士奶盖')} ${tid('local-price-opt')}`).fill('17')
await lp.locator(`${tid('local-price-opt-bad')}:has-text("芝士奶盖")`).waitFor()
ok(await boss.locator(tid('local-price-save')).isDisabled(), '₱17 cannot be saved')
await lp.locator(`${tid('local-price-opt-芝士奶盖')} ${tid('local-price-opt')}`).fill('16')
await lp.locator(`${tid('local-price-opt-珍珠')} ${tid('local-price-opt')}`).fill('9.5')
await shot(boss, 'lsq04-store-option-prices')
await boss.click(tid('local-price-save'))
await lp.waitFor({ state: 'detached' })
milk = await milkAt(t3)
expect(opt(milk, '加料', '珍珠').price_delta, 950, 'T3’s own 珍珠 ₱9.50')
expect(opt(milk, '加料', '芝士奶盖').price_delta, 1600, 'T3’s own 芝士奶盖 ₱16')
expect(milk.price, 14000, 'the good’s price stays ₱140')
step('T3 店 改价: 选项本店价 芝士奶盖 ₱17 超出 ₱13.50–₱16.50 不能存；珍珠 ₱9.50、芝士奶盖 ₱16 保存')

// ---- 珍珠 ₱12 at the head office: T3's ₱9.50 goes back, ₱16 stays ----
await boss.click(tid('nav-hq-back'))
await boss.waitForURL(u => u.pathname === '/hq')
const add = must(await api(boss, 'GET', `/hq/${mid}/option-templates`), 'templates').templates.find(x => x.name === '加料')
must(await api(boss, 'PUT', `/hq/${mid}/option-templates/${add.id}`, { name: '加料', title: '加料', priced: true, allow_qty: true,
  items: add.items.map(i => ({ id: i.id, name: i.name, price: i.name === '珍珠' ? 1200 : i.price })) }), '珍珠 ₱12')
await boss.click(tid('hq-nav-items'))
await boss.locator(tid('hq-item-list')).waitFor()
await boss.click(tid('hq-publish'))
const line = drawer.locator(`.hq-ps[data-store="${t3}"] .hq-pl[data-item="${hid}"]`)
await line.locator(`${tid('hq-pub-opt-reset')}:has-text("1")`).waitFor()
await line.locator(`${tid('hq-pub-opt-kept')}:has-text("1")`).waitFor()
await line.locator(tid('hq-pub-over')).waitFor()
await shot(boss, 'lsq05-publish-options')
await boss.click(tid('hq-publish-go'))
await boss.locator(`${tid('hq-items-notice')}:has-text("下发好了")`).waitFor()
milk = await milkAt(t3)
expect(opt(milk, '加料', '珍珠').price_delta, 1200, '珍珠 back to the head office’s ₱12')
expect(opt(milk, '加料', '芝士奶盖').price_delta, 1600, 'T3’s ₱16 stays')
step('总部把珍珠改 ₱12 → 下发预览 T3 “门店选项价改回 1 个”“保留 1 个” → 下发: 珍珠 ₱12，芝士奶盖仍 ₱16')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('chain_templates: all good')
})().catch(e => { console.error(e); process.exit(1) })
