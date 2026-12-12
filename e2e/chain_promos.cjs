// Chain stores, fourth batch ① (docs/CHAIN_DESIGN.md §10.1, §24.15, 效果图 11),
// in a real browser. A merchant of its own with two stores and the head
// office's 小炒黄牛肉 ₱400 and 农家小炒肉 ₱320 handed down to both; BGC 店 runs its
// own 满500减50. At the head office 市场营销 → 活动 the boss writes 满500减60 for
// every store, the head office paying, and publishes it: both stores get a
// copy, BGC 店's promotions page shows it marked 总部 and read only. BGC 店
// takes a pickup order for 720.00: the head office's 60 beats the store's 50
// (LS2), ₱660. The sales report splits the discount: 总部出 ₱60, 门店出 ₱0
// (LS4). Then the switch: the stores run only the head office's; BGC 店's
// own is paused and the store can't start it again.
// Usage: BASE_URL=http://localhost:8080 node e2e/chain_promos.cjs   (needs seed data, OTP_DEV_ECHO)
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
  page.on('console', m => {
    // the refused start below is the point (403 HQ_PROMO_LOCAL_OFF)
    if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`)
  })
  page.on('dialog', d => d.accept())
  return page
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json',
    'Idempotency-Key': 'lsh-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tag = String(Date.now()).slice(-6)
const OWNER = `e2elsh${tag}`
const CHAIN = `E2E 活动 ${tag}`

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
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: CHAIN, branch_name: '总店', slug: `e2elsh-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '陈老板' } }), 'the merchant')
const mid = m.merchant_id
const mainID = m.branch_id
const bgcID = must(await api(admin, 'POST', `/admin/merchants/${mid}/branches`, { name: 'BGC 店', slug: `e2elsh-bgc-${tag}`,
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

// ---- the goods, handed down; BGC 店's own 满500减50 ----
const boss = await signIn(OWNER)
await boss.waitForURL('**/login/pick**')
const dishes = must(await api(boss, 'POST', `/hq/${mid}/item-categories`, { name: '湘菜' }), 'HQ category').id
const good = async (code, name, price) => must(await api(boss, 'POST', `/hq/${mid}/items`, { category_id: dishes, code, name, price,
  dine_in_available: true, delivery_available: true, pickup_available: true, scope: { all: true, groups: [], stores: [] } }), name).id
const beefHQ = await good('X01', '小炒黄牛肉', 40000)
const porkHQ = await good('X02', '农家小炒肉', 32000)
must(await api(boss, 'POST', `/hq/${mid}/publish`, {}), 'the hand-down')
const menu = must(await api(boss, 'GET', `/merchant/branches/${bgcID}/menu`), 'BGC 店 menu').categories.flatMap(c => c.items)
const beef = menu.find(i => i.hq?.item_id === beefHQ).id, pork = menu.find(i => i.hq?.item_id === porkHQ).id
const own = must(await api(boss, 'POST', `/merchant/branches/${bgcID}/promotions`, { name: '店庆满500减50', kind: 'amount_off',
  threshold: 50000, value: 5000, applies_delivery: true, applies_pickup: true }), 'BGC 店 own').id
must(await api(boss, 'POST', `/merchant/branches/${bgcID}/promotions/${own}/status`, { status: 'active' }), 'BGC 店 own running')
step('总部 小炒黄牛肉 ₱400, 农家小炒肉 ₱320 handed down to both; BGC 店 runs its own 满500减50')

// ---- 市场营销 → 活动: 满500减60, every store, the head office pays ----
await boss.goto(BASE + '/login/pick')
await boss.click(tid('pick-hq'))
await boss.locator(tid('hq-home')).waitFor()
await boss.click(tid('hq-nav-promos'))
await boss.locator(tid('hq-promo-list')).waitFor()
await boss.locator(`${tid('hq-promo-own')} tr:has-text("店庆满500减50")`).waitFor()
await boss.click(tid('hq-promo-new'))
const form = boss.locator(tid('hq-promo-form'))
await form.waitFor()
await form.locator(tid('hq-promo-name')).fill('总部满500减60')
await form.locator(tid('hq-promo-kind')).selectOption('amount_off')
await form.locator(tid('hq-promo-threshold')).fill('500')
await form.locator(tid('hq-promo-value')).fill('60')
ok(await form.locator(tid('hq-promo-all')).isChecked(), 'every store by default')
ok(await form.locator(tid('hq-promo-funder-hq')).isChecked(), 'the head office pays by default')
await shot(boss, 'lsh01-form')
await form.locator(tid('hq-promo-save')).click()
await form.waitFor({ state: 'detached' })
const row = boss.locator(`${tid('hq-promo-list')} tr:has-text("总部满500减60")`)
await row.locator(tid('hq-promo-publish')).click()
await row.locator(tid('hq-promo-pause')).waitFor()
await row.locator(`${tid('hq-promo-funder')}:has-text("总部出")`).waitFor()
await row.locator('.hp-copies .mk').nth(1).waitFor()
expect(await row.locator('.hp-copies .mk').count(), 2, 'a copy at each store')
await shot(boss, 'lsh02-hq-list')
step('总部 活动: 新建 总部满500减60 (全部门店, 总部出), 发布, 2 家店都有')

// ---- BGC 店's promotions page: marked 总部, read only ----
await boss.goto(BASE + '/login/pick')
await boss.click(`${tid('pick-row')}[data-branch="${bgcID}"]`)
await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
await boss.goto(BASE + '/merchant/promos')
const copy = boss.locator('tr[data-hq]:has-text("总部满500减60")')
await copy.locator(`${tid('promo-hq-tag')}:has-text("总部")`).waitFor()
await copy.locator(`${tid('promo-funder')}:has-text("总部出")`).waitFor()
expect(await copy.locator('button').count(), 0, 'no buttons on the head office copy')
await boss.locator('tr:not([data-hq]):has-text("店庆满500减50")').waitFor()
await shot(boss, 'lsh03-store')
step('BGC 店 优惠: 总部满500减60 标“总部”“总部出”, 没有按钮; 店庆满500减50 照旧')

// ---- an order at BGC 店: 720.00, the head office's 60 (LS2) ----
must(await api(boss, 'PUT', `/merchant/branches/${bgcID}/location`, { lat: 14.5509, lng: 121.0503, address: '',
  region: { country_code: 'PH', country: 'Philippines', city: 'Taguig' } }), 'BGC 店 in the Philippines')
const gcash = (must(await api(boss, 'GET', `/merchant/branches/${bgcID}/pay-options`), 'the ways to pay').channels ?? []).find(c => c.enabled !== false)
ok(gcash, 'an online way to pay in the Philippines')
const taken = must(await api(boss, 'POST', `/merchant/branches/${bgcID}/staff-orders`, { member: { phone: '+6391799' + tag, source: 'wechat',
  name: 'E2E 活动' }, service_type: 'pickup', items: [{ item_id: beef, qty: 1 }, { item_id: pork, qty: 1 }], accept: true,
pay: { type: 'online', channel_id: gcash.id } }), 'taken for a customer').order
// hand-worked: 400.00 + 320.00 = 720.00; 60 > 50, the head office's; 660.00
expect(taken.totals.subtotal, 72000, 'the goods')
expect(taken.totals.total, 66000, '720.00 − 60.00')
expect(taken.payment_status, 'paid', 'paid when taken')
step('BGC 店 代客 自取 小炒黄牛肉 + 农家小炒肉 ₱720: 挑总部的 60 (门店的 50 没用上), 应付 ₱660')

// ---- the sales report: 优惠 · 总部出 ₱60, 门店出 ₱0 (LS4) ----
await boss.goto(BASE + '/login/pick')
await boss.click(tid('pick-hq'))
await boss.locator(tid('hq-home')).waitFor()
await boss.click(tid('hq-nav-sales'))
await boss.locator(tid('hq-sales')).waitFor()
await boss.click('[data-period="today"]')
const bgcRow = boss.locator(`${tid('hq-sales-by-store')} tr[data-store="${bgcID}"]`)
await bgcRow.locator('[data-f="total"]:has-text("₱660")').waitFor()
await bgcRow.locator('[data-f="disc_hq"]:has-text("₱60")').waitFor()
await bgcRow.locator('[data-f="disc_store"]:has-text("₱0")').waitFor()
await boss.locator(`${tid('hq-sales-sum')} [data-f="disc_hq"]:has-text("₱60")`).waitFor()
await boss.locator(tid('hq-disc-note')).waitFor()
await shot(boss, 'lsh04-sales')
step('营业报表: BGC 店 ₱660, 优惠 · 总部出 ₱60, 门店出 ₱0; 合计 总部出 ₱60')

// ---- the stores run only the head office's ----
await boss.click(tid('hq-nav-promos'))
await boss.locator(tid('hq-promo-list')).waitFor()
const sw = boss.locator(tid('hq-promo-local-switch'))
ok(await sw.isChecked(), 'the stores run their own by default')
await sw.uncheck()
await boss.locator(`${tid('hq-promo-notice')}:has-text("暂停了门店的 1 个活动")`).waitFor()
ok(!(await sw.isChecked()), 'switched off')
await shot(boss, 'lsh05-local-off')
await boss.goto(BASE + '/login/pick')
await boss.click(`${tid('pick-row')}[data-branch="${bgcID}"]`)
await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
await boss.goto(BASE + '/merchant/promos')
await boss.locator(tid('promo-hq-only')).waitFor()
expect(await boss.locator(tid('promo-new')).count(), 0, 'no new promotion of the store\'s own')
await boss.locator('tr[data-hq]:has-text("总部满500减60")').waitFor()
const again = await api(boss, 'POST', `/merchant/branches/${bgcID}/promotions/${own}/status`, { status: 'active' })
expect(again.body?.error?.code, 'HQ_PROMO_LOCAL_OFF', 'the store starting its own again')
await shot(boss, 'lsh06-store-off')
step('门店可以自己做活动 关掉: 暂停 BGC 店 1 个; BGC 店 页面写明, 没有新建, 继续报 HQ_PROMO_LOCAL_OFF')

// a phone
const phone = await signIn(OWNER, { width: 390, height: 844 })
await phone.goto(BASE + '/login/pick')
await phone.click(tid('pick-hq'))
await phone.goto(BASE + '/hq/promos')
await phone.locator(`${tid('hq-promo-list')} tr:has-text("总部满500减60")`).waitFor()
await shot(phone, 'lsh07-phone')
step('手机: 总部 活动 fits')

if (errors.length) throw new Error(errors.join('\n'))
await browser.close()
console.log('chain promotions: all good')
})().catch(e => { console.error(e); process.exit(1) })
