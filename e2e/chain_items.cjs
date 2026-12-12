// Chain stores, second batch first half (docs/CHAIN_DESIGN.md §7, 效果图 04–07,
// LS-S1 of docs/PRICING_CHECK.md), in a real browser. A merchant of its own
// with four stores: T3 店 (airport), Cebu 店 (which already sells its own
// 牛肉, code A02, at ₱350), BGC 店 and a Singapore store in SGD. At the head
// office the boss makes two price plans (机场店 +15% up to ₱5, 宿务区 −5% up
// to ₱5), writes 小炒黄牛肉 A02 at ₱380 with its spiciness, sees each
// store's price while writing it (T3 ₱440, Cebu ₱365, BGC ₱380, Singapore
// not handed down), previews and hands it down (Cebu's own 牛肉 is taken
// over). At T3 店 the good says it comes from the head office; the store
// sets its own price, ₱490 is refused (over ₱484) and ₱470 kept. The head
// office then sells it at ₱400: the preview keeps T3's ₱470 (plan ₱460,
// range ₱414–₱506), Cebu ₱380, BGC ₱400; the goods page shows the prices
// differ and T3's own; the records list both hand-downs. Last, stores may
// sell only the head office's goods: T3 店 adds none of its own.
// Usage: BASE_URL=http://localhost:8080 node e2e/chain_items.cjs   (needs seed data, OTP_DEV_ECHO)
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
    'Idempotency-Key': 'lsi-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }

const tag = String(Date.now()).slice(-6)
const OWNER = `e2elsi${tag}`
const CHAIN = `E2E 商品库 ${tag}`

// ---- the platform makes a merchant with four stores ----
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
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: CHAIN, branch_name: 'T3 店', slug: `e2elsi-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '林老板' } }), 'the merchant')
const mid = m.merchant_id, t3 = m.branch_id
const branch = async (name, slug, currency, timezone) => must(await api(admin, 'POST', `/admin/merchants/${mid}/branches`,
  { name, slug: `e2elsi-${slug}-${tag}`, timezone, currency }), name).id
const cebu = await branch('Cebu 店', 'cebu', 'PHP', 'Asia/Manila')
const bgc = await branch('BGC 店', 'bgc', 'PHP', 'Asia/Manila')
const sg = await branch('Singapore 店', 'sg', 'SGD', 'Asia/Singapore')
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

// ---- Cebu 店 sells its own 牛肉 (A02, ₱350); two store groups ----
const boss = await signIn(OWNER)
await boss.waitForURL('**/login/pick**')
const cebuCat = must(await api(boss, 'POST', `/merchant/branches/${cebu}/categories`, { name: '本店' }), 'a category').id
const own = must(await api(boss, 'POST', `/merchant/branches/${cebu}/items`, { category_id: cebuCat, code: 'A02', name: '牛肉', price: 35000,
  published: true, pickup_available: true }), '牛肉').id
must(await api(boss, 'POST', `/hq/${mid}/groups`, { name: '机场店', kind: 'type', branches: [t3] }), '机场店')
must(await api(boss, 'POST', `/hq/${mid}/groups`, { name: '宿务区', kind: 'area', branches: [cebu] }), '宿务区')
must(await api(boss, 'POST', `/hq/${mid}/item-categories`, { name: '招牌' }), '招牌')
await boss.click(tid('pick-hq'))
await boss.waitForURL(u => u.pathname === '/hq')
step('四家店: T3 店, Cebu 店 (自己的 牛肉 A02 ₱350), BGC 店, Singapore 店 (SGD); 门店组 机场店, 宿务区')

// ---- 价格方案: 机场店 +15% up to ₱5, 宿务区 −5% up to ₱5 ----
await boss.click(tid('hq-nav-plans'))
await boss.locator(`${tid('hq-plan-list')} .ox-empty`).waitFor()
async function plan(group, pct) {
  await boss.click(tid('hq-plan-new'))
  const f = boss.locator(tid('hq-plan-form'))
  await f.waitFor()
  await boss.selectOption(tid('hq-plan-group'), { label: group })
  await boss.fill(tid('hq-plan-pct'), String(pct))
  await boss.selectOption(tid('hq-plan-round'), '500')
  await boss.click(tid('hq-plan-save'))
  await f.waitFor({ state: 'detached' })
}
await plan('机场店', 15)
await plan('宿务区', -5)
await boss.locator(`${tid('hq-plan-list')} tbody tr:nth-child(1):has-text("机场店"):has-text("+15%"):has-text("₱5")`).waitFor()
await boss.locator(`${tid('hq-plan-list')} tbody tr:nth-child(2):has-text("宿务区"):has-text("−5%")`).waitFor()
await shot(boss, 'lsi01-plans')
step('价格方案: 1. 机场店 +15% 向上到 ₱5, 2. 宿务区 −5% 向上到 ₱5')

// ---- 总部商品: 小炒黄牛肉 A02 ₱380 with 辣度; each store's price while it is written ----
await boss.click(tid('hq-nav-items'))
await boss.locator(`${tid('hq-item-list')} .ox-empty`).waitFor()
await boss.click(tid('hq-item-new'))
await boss.locator(tid('hq-item-edit')).waitFor()
await boss.fill(tid('hq-item-name'), '小炒黄牛肉')
await boss.fill(tid('hq-item-code'), 'a02')
await boss.click(tid('hq-group-add'))
await boss.fill(tid('hq-group-name'), '辣度')
await boss.locator(tid('hq-opt-name')).first().fill('微辣')
await boss.click(tid('hq-opt-add'))
await boss.locator(tid('hq-opt-name')).nth(1).fill('特辣')
await boss.fill(tid('hq-item-price'), '380')
const prices = boss.locator(tid('hq-item-prices'))
// hand-worked: 380.00 × 1.15 = 437.00 → 440.00; 380.00 × 0.95 = 361.00 → 365.00; BGC no plan 380.00
await prices.locator(`tr[data-store="${t3}"] [data-col="sell"]:has-text("₱440")`).waitFor()
await prices.locator(`tr[data-store="${cebu}"] [data-col="sell"]:has-text("₱365")`).waitFor()
await prices.locator(`tr[data-store="${bgc}"] [data-col="sell"]:has-text("₱380")`).waitFor()
await prices.locator(`tr[data-store="${sg}"]:has-text("币种不同")`).waitFor()
await shot(boss, 'lsi02-item')
step('编辑总部商品: ₱380 → T3 ₱440, Cebu ₱365, BGC ₱380, Singapore 币种不同 (worked out while written)')

await boss.click(tid('hq-item-save-pub'))
const drawer = boss.locator(tid('hq-publish-drawer'))
await drawer.locator('.hq-pl').first().waitFor()
await drawer.locator(`.hq-ps[data-store="${t3}"] .hq-pl[data-action="add"]:has-text("₱440")`).waitFor()
await drawer.locator(`.hq-ps[data-store="${cebu}"] .hq-pl[data-action="link"]:has-text("关联本店的“牛肉”"):has-text("₱365")`).waitFor()
await drawer.locator(`.hq-ps[data-store="${bgc}"] .hq-pl[data-action="add"]:has-text("₱380")`).waitFor()
await drawer.locator(`.hq-ps[data-store="${sg}"] .hq-pl[data-action="currency"]`).waitFor()
expect(await drawer.locator(tid('hq-pk-change')).innerText(), '3', 'three stores change')
await shot(boss, 'lsi03-preview')
await boss.click(tid('hq-publish-go'))
await boss.locator(`${tid('hq-item-notice')}:has-text("下发好了")`).waitFor()
step('下发预览: T3 新加 ₱440, Cebu 关联本店的“牛肉” ₱350 → ₱365, BGC 新加 ₱380, Singapore 币种不同 → 立即下发')

// ---- T3 店: from the head office, its own price within ₱396–₱484 ----
await boss.click(tid('hq-enter'))
await boss.locator(`${tid('hq-enter-menu')} [data-store="${t3}"]`).click()
await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
await boss.goto(BASE + '/merchant/menu')
await boss.locator(`${tid('menu-hq')}:has-text("总部商品 1 件")`).waitFor()
const beefT3 = must(await api(boss, 'GET', `/merchant/branches/${t3}/menu`), 'T3 menu').categories.flatMap(c => c.items).find(i => i.hq)
ok(beefT3 && beefT3.price === 44000 && beefT3.code === 'A02', 'T3 sells it at ₱440')
const row = boss.locator(tid(`item-row-${beefT3.id}`))
await row.locator(`${tid('item-src')}:has-text("总部")`).waitFor()
await row.locator(`${tid('item-plan')}:has-text("方案价 ₱440 · ±10%")`).waitFor()
expect(await row.locator('button.op:has-text("编辑")').count(), 0, 'no editing a head office good')
const refused = await api(boss, 'PUT', `/merchant/branches/${t3}/items/${beefT3.id}`, { category_id: beefT3.category_id, name: '改名', price: 100 })
expect(refused.body?.error?.code, 'HQ_ITEM', 'the store does not rename it')
await row.locator(tid('item-local-price')).click()
const lp = boss.locator(tid('local-price'))
await lp.locator(`${tid('local-price-range')}:has-text("₱396 – ₱484")`).waitFor()
await boss.fill(tid('local-price-input'), '490')
await lp.locator(`${tid('local-price-bad')}:has-text("₱484")`).waitFor()
ok(await boss.locator(tid('local-price-save')).isDisabled(), '₱490 cannot be saved')
await boss.fill(tid('local-price-input'), '470')
await shot(boss, 'lsi04-local-price')
await boss.click(tid('local-price-save'))
await lp.waitFor({ state: 'detached' })
await row.locator(`${tid('item-own-price')}`).waitFor()
await row.locator('.c-price:has-text("₱470")').waitFor()
const over = await api(boss, 'PUT', `/merchant/branches/${t3}/items/${beefT3.id}/local-price`, { price: 49000 })
expect(over.body?.error?.code, 'HQ_PRICE_RANGE', 'the server refuses ₱490 too')
await shot(boss, 'lsi05-store-menu')
const cebuBeef = must(await api(boss, 'GET', `/merchant/branches/${cebu}/menu`), 'Cebu menu').categories.flatMap(c => c.items).find(i => i.id === own)
ok(cebuBeef?.hq && cebuBeef.name === '小炒黄牛肉' && cebuBeef.price === 36500, `Cebu's own 牛肉 taken over at ₱365: ${JSON.stringify(cebuBeef)}`)
step('T3 店 商品管理: 🔒 总部, 方案价 ₱440 · ±10%, no 编辑 (HQ_ITEM); 改价 ₱490 refused (over ₱484), ₱470 saved (本店价); Cebu 店 牛肉 is now 小炒黄牛肉 ₱365')

// ---- the head office sells it at ₱400: T3's ₱470 stays (Q9) ----
await boss.click(tid('nav-hq-back'))
await boss.waitForURL(u => u.pathname === '/hq')
await boss.click(tid('hq-nav-items'))
await boss.locator(`${tid('hq-item-list')} [data-testid="hq-item-open"]:has-text("小炒黄牛肉")`).click()
await boss.locator(tid('hq-item-edit')).waitFor()
await boss.fill(tid('hq-item-price'), '400')
// 400.00 × 1.15 = 460.00, range 414.00–506.00: ₱470 stays
await prices.locator(`tr[data-store="${t3}"].keep [data-col="sell"]:has-text("₱470")`).waitFor()
await prices.locator(`tr[data-store="${cebu}"] [data-col="sell"]:has-text("₱380")`).waitFor()
await boss.click(tid('hq-item-save-pub'))
await drawer.locator(`.hq-ps[data-store="${t3}"] .hq-pl.keep:has-text("门店改过 · 保留 ₱470")`).waitFor()
await drawer.locator(`.hq-ps[data-store="${t3}"] .hq-pl:has-text("方案价 ₱440 → ₱460")`).waitFor()
await drawer.locator(`.hq-ps[data-store="${cebu}"] .hq-pl:has-text("₱380")`).waitFor()
await drawer.locator(`.hq-ps[data-store="${bgc}"] .hq-pl:has-text("₱400")`).waitFor()
expect(await drawer.locator(tid('hq-pk-kept')).innerText(), '1', 'one store price kept')
await shot(boss, 'lsi06-preview-kept')
await boss.click(tid('hq-publish-go'))
await boss.locator(`${tid('hq-item-notice')}:has-text("下发好了")`).waitFor()
step('总部价 ₱400: 预览 T3 门店改过 · 保留 ₱470 (方案价 ₱440 → ₱460), Cebu ₱380, BGC ₱400 → 下发')

// ---- 总部商品 list: the prices differ, T3's own ----
await boss.click(tid('hq-nav-items'))
const itemRow = boss.locator(`${tid('hq-item-list')} tr:has-text("小炒黄牛肉")`)
await itemRow.locator(`${tid('hq-item-local')}:has-text("T3 店 ₱470")`).waitFor()
await itemRow.locator(`${tid('hq-item-status')}:has-text("已下发")`).waitFor()
await itemRow.locator(tid('hq-item-diff')).hover()
const pop = boss.locator(tid('hq-item-pop'))
await pop.locator(`[data-store="${t3}"]:has-text("门店改过"):has-text("₱470")`).waitFor()
await pop.locator(`[data-store="${cebu}"]:has-text("₱380")`).waitFor()
await pop.locator(`[data-store="${sg}"]:has-text("币种不同")`).waitFor()
await shot(boss, 'lsi07-items')
step('总部商品: 各店不同 (T3 ₱470 门店改过, Cebu ₱380, Singapore 币种不同), 门店改过 · T3 店 ₱470, 已下发')

// ---- 下发记录 ----
await boss.click(tid('hq-nav-publishes'))
const recs = boss.locator('.hq-rec')
await recs.nth(1).waitFor()
expect(await recs.count(), 2, 'two hand-downs')
await recs.nth(1).locator(tid('hq-publish-detail')).click()
const lines = recs.nth(1).locator(`${tid('hq-publish-lines')} tbody tr`)
await lines.nth(2).waitFor()
expect(await lines.count(), 3, 'the first hand-down reached three stores')
await recs.nth(1).locator('tr[data-action="link"]:has-text("₱350 → ₱365")').waitFor()
await shot(boss, 'lsi08-records')
step('下发记录: 2 次; 第一次 3 家店, Cebu 店 关联本店已有的 ₱350 → ₱365')

// ---- only the head office's goods: T3 店 adds none of its own ----
await boss.click(tid('hq-nav-items'))
await boss.click(`${tid('hq-local-items')} [data-local="off"]`)
await boss.locator(`${tid('hq-local-items')}:has-text("门店只卖总部的商品")`).waitFor()
const none = await api(boss, 'POST', `/merchant/branches/${t3}/items`, { category_id: beefT3.category_id, name: '本地奶茶', price: 12000 })
expect(none.body?.error?.code, 'HQ_LOCAL_OFF', 'no goods of the store’s own')
await boss.click(tid('hq-enter'))
await boss.locator(`${tid('hq-enter-menu')} [data-store="${t3}"]`).click()
await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
await boss.goto(BASE + '/merchant/menu')
await boss.locator(`${tid('menu-hq')}:has-text("本店不能加本地商品")`).waitFor()
expect(await boss.locator('[data-guide="item-new"]').count(), 0, 'no 新建商品 at the store')
step('门店可以加本地商品 → 只卖总部的: T3 店 no 新建商品, HQ_LOCAL_OFF')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('chain_items: all good')
})().catch(e => { console.error(e); process.exit(1) })
