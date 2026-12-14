// Goods on and off sale in bulk, second batch (docs/BULK_OFFSALE_DESIGN.md
// §6, §12, 效果图 07–10), in a real browser. A merchant of its own with three
// stores: 总店, BGC 店 and Cebu 店, 总店 and BGC 店 in the store group 马尼拉.
// The head office hands down 酸梅汤, 柠檬茶 (必卖) and 芒果冰; 总店 sells its
// own 本店奶茶 too. At the head office the boss ticks 酸梅汤 and 柠檬茶 and
// takes them off sale at 马尼拉 (2 stores, 4 goods), at once. At 总店 the
// goods page says so on top and marks both 🔒 总部下架; the store's 上架
// skips them with the reason, and the store takes 本店奶茶 off sale itself.
// 上下架记录 lists every change with who and from where (总部下发, 总部在门店
// 下架, 批量操作); one line a good, the page ticked, 上架 puts 本店奶茶 back,
// says 芒果冰 already was and skips the two HQ took off. The head office puts
// them back on sale everywhere, then stops 芒果冰: the hand-down preview opens
// with 从门店删除 at the three stores, handed down; the records show the two
// kinds; 总店's log has 芒果冰 deleted by the hand-down. Last, the log on a
// phone.
// Usage: BASE_URL=http://localhost:8080 node e2e/bulk_offsale2.cjs   (needs seed data, OTP_DEV_ECHO)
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
    'Idempotency-Key': 'bo2-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }

const tag = String(Date.now()).slice(-6)
const OWNER = `e2ebo2${tag}`

// ---- the platform makes a merchant with three stores ----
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
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 批量下架 ${tag}`, branch_name: '总店', slug: `e2ebo2-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '林老板' } }), 'the merchant')
const mid = m.merchant_id, main = m.branch_id
const branch = async (name, slug) => must(await api(admin, 'POST', `/admin/merchants/${mid}/branches`,
  { name, slug: `e2ebo2-${slug}-${tag}`, timezone: 'Asia/Manila', currency: 'PHP' }), name).id
const bgc = await branch('BGC 店', 'bgc')
const cebu = await branch('Cebu 店', 'cebu')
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

// ---- 总店's own 本店奶茶; the head office's three goods handed down ----
const boss = await signIn(OWNER)
await boss.waitForURL('**/login/pick**')
const ownCat = must(await api(boss, 'POST', `/merchant/branches/${main}/categories`, { name: '本店' }), 'a category').id
const tea = must(await api(boss, 'POST', `/merchant/branches/${main}/items`, { category_id: ownCat, name: '本店奶茶', price: 12000,
  published: true, pickup_available: true }), '本店奶茶').id
must(await api(boss, 'POST', `/hq/${mid}/groups`, { name: '马尼拉', kind: 'area', branches: [main, bgc] }), '马尼拉')
const drinks = must(await api(boss, 'POST', `/hq/${mid}/item-categories`, { name: '饮品' }), 'HQ category').id
const hqItem = async (code, name, price, must_sell = false) => must(await api(boss, 'POST', `/hq/${mid}/items`, { category_id: drinks, code, name, price,
  must_sell, dine_in_available: true, pickup_available: true, scope: { all: true, groups: [], stores: [] } }), name).id
const plum = await hqItem('D01', '酸梅汤', 8000)
const lemon = await hqItem('D02', '柠檬茶', 9000, true)
const mango = await hqItem('D03', '芒果冰', 12000)
must(await api(boss, 'POST', `/hq/${mid}/publish`, {}), 'the hand-down')
const copies = async (branchID) => Object.fromEntries(must(await api(boss, 'GET', `/merchant/branches/${branchID}/menu`), 'the menu')
  .categories.flatMap(c => c.items).filter(i => i.hq).map(i => [i.hq.item_id, i]))
const at = await copies(main)
ok(at[plum]?.published && at[lemon]?.published && at[mango]?.published, '总店 sells the three')
step('三家店（总店、BGC 店、Cebu 店，门店组 马尼拉 = 总店 + BGC 店）；总部下发 酸梅汤、柠檬茶（必卖）、芒果冰；总店自己的 本店奶茶')

// ---- 总部商品: tick two, 在门店下架 at 马尼拉 ----
await boss.click(tid('pick-hq'))
await boss.waitForURL(u => u.pathname === '/hq')
await boss.click(tid('hq-nav-items'))
const list = boss.locator(tid('hq-item-list'))
await list.locator(`tr[data-item="${plum}"]`).waitFor()
await list.locator(`tr[data-item="${plum}"] td.ck input`).check()
await list.locator(`tr[data-item="${lemon}"] td.ck input`).check()
await boss.locator(`${tid('hq-pickbar')}:has-text("已选 2 件")`).waitFor()
await boss.click(tid('hq-store-off'))
const sheet = boss.locator(tid('hq-store-sale'))
await sheet.waitFor()
await sheet.locator(':has-text("在门店下架 2 件商品")').first().waitFor()
await boss.check(tid('hq-so-pick'))
await sheet.locator(`[data-group]:has-text("马尼拉") input`).check()
await sheet.locator(`${tid('hq-so-count')}:has-text("会改 2 家店的 4 件商品")`).waitFor()
await sheet.locator(':has-text("总部定了“必卖”的商品也能在这里下架")').first().waitFor()
await shot(boss, 'bo2-01-store-off')
await boss.click(tid('hq-so-go'))
await sheet.waitFor({ state: 'detached' })
await boss.locator(`${tid('hq-items-notice')}:has-text("在 2 家店下架了 4 件商品")`).waitFor()
await list.locator(`tr[data-item="${plum}"] ${tid('hq-item-sale')}:has-text("1 家在售"):has-text("2 家总部下架")`).waitFor()
await list.locator(`tr[data-item="${lemon}"] ${tid('hq-item-sale')}:has-text("2 家总部下架")`).waitFor()
await shot(boss, 'bo2-02-hq-items')
step('总部商品 勾 酸梅汤、柠檬茶 → 在门店下架… → 门店组 马尼拉：会改 2 家店的 4 件商品（必卖也能下）→ 马上下架；状态 1 家在售 · 2 家总部下架')

// ---- 总店: 🔒 总部下架, the store cannot put them back ----
await boss.click(tid('hq-enter'))
await boss.locator(`${tid('hq-enter-menu')} [data-store="${main}"]`).click()
await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
await boss.goto(BASE + '/merchant/menu')
await boss.locator(`${tid('menu-hq-off')}:has-text("让本店下架了 2 件")`).waitFor()
await boss.locator(`${tid('item-row-' + at[plum].id)} ${tid('item-hq-off')}`).waitFor()
await boss.locator(`${tid('item-row-' + at[lemon].id)} ${tid('item-hq-off')}`).waitFor()
expect((await api(boss, 'PATCH', `/merchant/branches/${main}/items/${at[plum].id}`, { published: true })).body?.error?.code, 'HQ_OFF', 'the store cannot put it back')
await boss.locator(`${tid('item-row-' + at[plum].id)} td.c-ck input`).check()
await boss.locator(`${tid('menu-bulk-hints')} [data-hint="hq_off"]`).waitFor()
await boss.click(`${tid('menu-bulk')} [data-act="publish"]`)
await boss.locator(`${tid('menu-bulk-result')} [data-why="hq_off"]:has-text("总部在本店下架了")`).waitFor()
await shot(boss, 'bo2-03-store')
await boss.click(tid('menu-pick-clear'))
// the store takes its own 本店奶茶 off sale
await boss.locator(`${tid('item-row-' + tea)} td.c-ck input`).check()
await boss.click(`${tid('menu-bulk')} [data-act="unpublish"]`)
await boss.locator(`${tid('menu-bulk-result')}:has-text("已下架 1 件")`).waitFor()
step('总店 商品管理：顶上“总部在 … 让本店下架了 2 件”，两件 🔒 总部下架；门店点上架被跳过（总部在本店下架了），改不了（HQ_OFF）；本店奶茶自己下架')

// ---- 上下架记录 ----
await boss.click(tid('tab-log'))
const log = boss.locator(tid('sale-log'))
await log.waitFor()
const table = boss.locator(tid('sale-log-table'))
// 4 新建 (3 by the hand-down, 本店奶茶 from its form), 2 总部在门店下架, 1 批量下架
await boss.locator(`${tid('sale-log-total')}:has-text("共 7 条")`).waitFor()
const firstRow = table.locator('tbody tr').first()
expect(await firstRow.getAttribute('data-item'), String(tea), 'the newest: 本店奶茶')
expect(await firstRow.getAttribute('data-via'), 'bulk', 'from the bulk bar')
await firstRow.locator(`${tid('sale-who')}:has-text("林老板")`).waitFor()
await firstRow.locator(`${tid('sale-via')}:has-text("批量操作")`).waitFor()
expect(await table.locator('tr[data-via="hq_store_off"][data-change="off"]').count(), 2, '总部在门店下架 ×2')
expect(await table.locator('tr[data-via="hq_publish"][data-change="new_on"]').count(), 3, '总部下发 ×3')
expect(await table.locator('tr[data-via="form"][data-change="new_on"]').count(), 1, '本店奶茶 new from its form')
await table.locator(`tr[data-item="${at[plum].id}"][data-via="hq_store_off"] ${tid('sale-now')}:has-text("总部下架")`).waitFor()
await boss.locator(`${tid('sale-log-tip')}:has-text("最近 3 天"):has-text("最多 5000 条")`).waitFor()
await shot(boss, 'bo2-04-log')
// a kind of change; then one line a good, the page ticked, 上架
await boss.selectOption(tid('sale-log-change'), 'off')
await boss.locator(`${tid('sale-log-total')}:has-text("共 3 条")`).waitFor()
await boss.selectOption(tid('sale-log-change'), '')
await boss.check(tid('sale-log-latest'))
await boss.locator(`${tid('sale-log-total')}:has-text("共 4 条")`).waitFor()
await boss.check(tid('sale-log-page'))
await boss.locator(`${tid('sale-log-picked')}:has-text("已选 4 件")`).waitFor()
await boss.locator(`${tid('sale-log-hints')} [data-hint="hq_off"]:has-text("2 件总部下架")`).waitFor()
await boss.click(`${tid('sale-log-bulk')} [data-act="publish"]`)
const res = boss.locator(tid('sale-log-result'))
await res.locator(':has-text("已上架 1 件。 1 件本来就在售。 跳过 2 件：")').first().waitFor()
expect(await res.locator('[data-why="hq_off"]').count(), 2, 'the two HQ took off are skipped')
await boss.locator(`${tid('sale-log-picked')}:has-text("已选 2 件")`).waitFor()
await table.locator(`tr[data-item="${tea}"][data-change="on"][data-via="bulk"]`).first().waitFor()
await shot(boss, 'bo2-05-log-bulk')
await boss.click(tid('sale-log-clear'))
step('上下架记录：共 7 条（批量下架 林老板、总部在门店下架 ×2、总部下发 ×3、商品编辑新建），选“下架”3 条；每件只看最近一条 4 条 → 勾本页 → 上架：已上架 1 件，1 件本来就在售，跳过 2 件（总部下架）')

// ---- the head office: back on sale everywhere, then 芒果冰 stopped ----
await boss.goto(BASE + '/login/pick')
await boss.click(tid('pick-hq'))
await boss.waitForURL(u => u.pathname === '/hq')
await boss.click(tid('hq-nav-items'))
await list.locator(`tr[data-item="${plum}"] td.ck input`).check()
await list.locator(`tr[data-item="${lemon}"] td.ck input`).check()
await boss.click(tid('hq-store-on'))
await sheet.waitFor()
await sheet.locator(`${tid('hq-so-count')}:has-text("会改 2 家店的 4 件商品")`).waitFor()
await boss.click(tid('hq-so-go'))
await sheet.waitFor({ state: 'detached' })
await boss.locator(`${tid('hq-items-notice')}:has-text("在 2 家店上架了 4 件商品")`).waitFor()
await list.locator(`tr[data-item="${plum}"] ${tid('hq-item-sale')}:has-text("3 家在售")`).waitFor()
step('在门店上架… 全部门店：只改 2 家店的 4 件 → 3 家在售')

await list.locator(`tr[data-item="${mango}"] td.ck input`).check()
await boss.click(tid('hq-stop'))
const drawer = boss.locator(tid('hq-publish-drawer'))
await drawer.waitFor()
await boss.locator(`${tid('hq-publish-stopped')}:has-text("刚停用 1 件：D03 芒果冰")`).waitFor()
expect(await drawer.locator(`[data-item="${mango}"][data-action="off"]`).count(), 3, '从门店删除 at the three stores')
await drawer.locator(`[data-action="off"]:has-text("从门店删除")`).first().waitFor()
await shot(boss, 'bo2-06-stop')
await boss.click(tid('hq-publish-go'))
await drawer.waitFor({ state: 'detached' })
await boss.locator(`${tid('hq-items-notice')}:has-text("下发好了")`).waitFor()
step('停用… 芒果冰 → 下发预览：刚停用 1 件，三家店 从门店删除 → 下发')

await boss.click(tid('hq-nav-publishes'))
const recs = boss.locator(tid('hq-publishes'))
await recs.locator(`${tid('hq-rec-kind')}:has-text("在门店上架")`).waitFor()
await recs.locator(`${tid('hq-rec-kind')}:has-text("在门店下架")`).waitFor()
expect(await recs.locator('.hq-rec').count(), 4, 'two hand-downs and the two at the stores')
await shot(boss, 'bo2-07-records')
step('下发记录：下发 ×2、在门店上架、在门店下架')

// ---- 总店's log: back on sale by HQ, 芒果冰 deleted by the hand-down ----
await boss.click(tid('hq-enter'))
await boss.locator(`${tid('hq-enter-menu')} [data-store="${main}"]`).click()
await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
await boss.goto(BASE + '/merchant/menu?tab=log')
await log.waitFor()
await table.locator(`tr[data-item="${at[mango].id}"][data-change="delete"][data-via="hq_publish"]`).waitFor()
expect(await table.locator('tr[data-via="hq_store_on"][data-change="on"]').count(), 2, '总部在门店上架 ×2')
await table.locator(`tr[data-item="${at[mango].id}"] td.c-ck input:disabled`).first().waitFor()
await boss.locator(tid('tab-items')).click()
expect(await boss.locator(tid('menu-hq-off')).count(), 0, 'nothing off sale by HQ any more')
step('总店 上下架记录：总部在门店上架 ×2，芒果冰 删除（总部下发，不能勾）；顶上的总部下架提示没了')

// ---- the log on a phone ----
const phone = await signIn(OWNER, { width: 390, height: 844 })
await phone.waitForURL('**/login/pick**')
await phone.click(`${tid('pick-row')}[data-branch="${main}"]`)
const pw = phone.locator(tid('pick-password'))
await Promise.race([phone.waitForURL(u => u.pathname.startsWith('/merchant')), pw.waitFor()])
if (await pw.isVisible()) { await pw.fill('demo1234'); await phone.click(tid('pick-enter')); await phone.waitForURL(u => u.pathname.startsWith('/merchant')) }
await phone.goto(BASE + '/merchant/menu?tab=log')
await phone.locator(tid('sale-log-table')).waitFor()
await phone.locator(`${tid('sale-log-table')} tbody tr`).first().waitFor()
await shot(phone, 'bo2-08-phone')
step('手机：上下架记录一行一张卡')

ok(!errors.length, 'errors in the pages:\n' + errors.join('\n'))
await browser.close()
console.log('bulk_offsale2: all passed')
})().catch(e => { console.error(e); process.exit(1) })
