// Chain stores, second batch second half ③ (docs/CHAIN_DESIGN.md §7.7,
// LS-S1c of docs/PRICING_CHECK.md), in a real browser. A merchant of its own
// with T3 店 (managing stock) and BGC 店 (not). On the head office's template
// page the boss writes what 加料's 珍珠 takes (40 g of pearls); on 珍珠奶茶 the
// recipe (tea 10 g, milk 80 / 120 ml by 杯型, a lid) with its own 珍珠 50 g,
// and hands it down. At T3 店 the 用料 of 珍珠奶茶 is the head office's, locked
// (no saving), the copy of 加料 shows 珍珠 +40 g with no editing; 瓶装水 (by
// the piece, its own stock item) takes T3's 20. At BGC 店, which does not
// manage stock, the store sells only 5 of 珍珠奶茶 (本店限量).
// Usage: BASE_URL=http://localhost:8080 node e2e/chain_stock.cjs   (needs seed data, OTP_DEV_ECHO)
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
    'Idempotency-Key': 'lsk-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }

const tag = String(Date.now()).slice(-6)
const OWNER = `e2elsk${tag}`
const CHAIN = `E2E 总部用料 ${tag}`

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
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: CHAIN, branch_name: 'T3 店', slug: `e2elsk-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '林老板' } }), 'the merchant')
const mid = m.merchant_id, t3 = m.branch_id
must(await api(admin, 'POST', `/admin/merchants/${mid}/branches`, { name: 'BGC 店', slug: `e2elsk-bgc-${tag}`,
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

// ---- T3 manages stock; the merchant's stock items; the head office's templates and goods by the API ----
const boss = await signIn(OWNER)
await boss.waitForURL('**/login/pick**')
const sT3 = `/merchant/branches/${t3}`
const set = must(await api(boss, 'GET', `${sT3}/stock/settings`), 'T3 stock settings')
must(await api(boss, 'PUT', `${sT3}/stock/settings`, { ...set, enabled: true }), 'T3 manages stock')
const sid = {}
for (const [k, name, cls, unit] of [['tea', '红茶叶', 'raw', 'g'], ['milk', '鲜奶', 'raw', 'ml'], ['pearl', '珍珠粒', 'raw', 'g'],
  ['lid', '杯盖', 'pack', 'pc']]) sid[k] = must(await api(boss, 'POST', `${sT3}/stock/items`, { class: cls, name, unit }), name).id
must(await api(boss, 'POST', `/hq/${mid}/option-templates`, { purpose: 'spec', name: '杯型', title: '杯型', priced: true, min_select: 1, max_select: 1,
  items: [{ name: '中杯', price: 0 }, { name: '大杯', price: 500 }] }), '杯型')
must(await api(boss, 'POST', `/hq/${mid}/option-templates`, { purpose: 'addon', name: '加料', title: '加料', priced: true,
  items: [{ name: '珍珠', price: 1000 }] }), '加料')
const tpls = must(await api(boss, 'GET', `/hq/${mid}/option-templates`), 'templates').templates
const size = tpls.find(x => x.name === '杯型'), add = tpls.find(x => x.name === '加料')
const cat = must(await api(boss, 'POST', `/hq/${mid}/item-categories`, { name: '奶茶' }), '奶茶').id
const hid = must(await api(boss, 'POST', `/hq/${mid}/items`, { category_id: cat, name: '珍珠奶茶', price: 12000, pickup_available: true,
  delivery_available: true, price_rule: 'range', range_bp: 1000, scope: { all: true }, template_ids: [size.id, add.id] }), '珍珠奶茶').id
const wid = must(await api(boss, 'POST', `/hq/${mid}/items`, { category_id: cat, name: '瓶装水', price: 3000, pickup_available: true,
  delivery_available: true, price_rule: 'range', range_bp: 1000, scope: { all: true },
  stock: { mode: 'count', stock_item_id: 0, lines: [], choices: [] } }), '瓶装水').id
await boss.click(tid('pick-hq'))
await boss.waitForURL(u => u.pathname === '/hq')

// ---- what 加料's 珍珠 takes, on the head office's template page ----
await boss.click(tid('hq-nav-templates'))
await boss.locator(tid('ot-item-加料')).click()
await boss.click(tid('ot-stock-edit'))
const pearlTpl = boss.locator(`${tid('ot-stock')} .ch[data-choice="珍珠"]`)
await pearlTpl.locator(tid('ot-stock-add')).click()
await pearlTpl.locator(tid('ot-stock-item')).selectOption({ label: '珍珠粒' })
await pearlTpl.locator(tid('ot-stock-qty')).fill('40')
await shot(boss, 'lsk01-hq-template-stock')
await boss.click(tid('ot-stock-save'))
await boss.locator(tid('ot-stock-notice')).waitFor()
await boss.locator(`${tid('ot-stock')} [data-choice="珍珠"]:has-text("+40 g 珍珠粒")`).waitFor()
const ts = must(await api(boss, 'GET', `/hq/${mid}/option-templates/${add.id}/stock`), 'the template’s 用料')
expect(ts.choices[0].lines[0].qty, 40000, '珍珠 adds 40 g')
step('总部 选项模板 “加料” → 用料: 珍珠 加 40 g 珍珠粒')

// ---- 珍珠奶茶's recipe and its own 珍珠, handed down ----
await boss.click(tid('hq-nav-items'))
await boss.locator(`${tid('hq-item-list')} ${tid('hq-item-open')}:has-text("珍珠奶茶")`).click()
const st = boss.locator(tid('hq-item-stock'))
await st.waitFor()
await st.locator(`${tid('hq-item-stock-mode')} [data-mode=recipe]`).click()
const rowsIn = [['红茶叶', '10', null], ['鲜奶', '80', '中杯'], ['鲜奶', '120', '大杯'], ['杯盖', '1', null]]
for (let i = 0; i < rowsIn.length; i++) {
  await st.locator(tid('hq-item-stock-add')).click()
  const r = st.locator(tid('hq-item-stock-row')).nth(i)
  await r.locator(tid('hq-item-stock-pick')).selectOption({ label: rowsIn[i][0] })
  await r.locator(tid('hq-item-stock-qty')).fill(rowsIn[i][1])
  if (rowsIn[i][2]) await r.locator(tid('hq-item-stock-spec')).selectOption({ label: rowsIn[i][2] })
}
const ownPearl = st.locator('[data-choice="珍珠"]')
await ownPearl.locator('.muted:has-text("加 40 g 珍珠粒")').waitFor()
await ownPearl.locator(tid('hq-item-stock-own')).click()
await ownPearl.locator(tid('hq-item-stock-own-qty')).fill('50')
await shot(boss, 'lsk02-hq-item-stock')
await boss.click(tid('hq-item-save-pub'))
const drawer = boss.locator(tid('hq-publish-drawer'))
await drawer.locator(`.hq-ps[data-store="${t3}"]`).waitFor()
await boss.click(tid('hq-publish-go'))
await boss.locator(tid('hq-item-notice')).waitFor()
const hqItem = must(await api(boss, 'GET', `/hq/${mid}/items`), 'HQ goods').items.find(x => x.id === hid)
expect(hqItem.stock.mode, 'recipe', 'by recipe')
expect(hqItem.stock.lines.length, 4, 'four rows')
expect(hqItem.stock.choices[0].lines[0].qty, 50000, 'its own 珍珠 50 g')
// 瓶装水 too (the hand-down above was of 珍珠奶茶 only)
must(await api(boss, 'POST', `/hq/${mid}/publish`, { item_ids: [wid] }), '瓶装水 down')
const copyAt = async (branch, name) => must(await api(boss, 'GET', `/merchant/branches/${branch}/menu`), 'menu').categories
  .flatMap(c => c.items).find(i => i.hq && i.name === name)
step('总部商品 珍珠奶茶 → 用料: 按配方（红茶叶 10 g、鲜奶 中杯 80 ml / 大杯 120 ml、杯盖 1），珍珠单独改 50 g → 保存并下发')

// ---- at T3 店: the head office's 用料, locked ----
await boss.click(tid('hq-enter'))
await boss.locator(`${tid('hq-enter-menu')} [data-store="${t3}"]`).click()
await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
await boss.goto(BASE + '/merchant/menu')
const milkT3 = await copyAt(t3, '珍珠奶茶')
expect(milkT3.stock_mode, 'recipe', 'T3 takes the recipe')
const tab = must(await api(boss, 'GET', `${sT3}/items/${milkT3.id}/stock`), 'T3’s 用料')
expect(tab.hq, 'recipe', 'the head office’s recipe')
expect(tab.lines.length, 4, 'its four rows')
await boss.click(tid('item-more-' + milkT3.id))
await boss.click(tid('item-hq-stock'))
const hs = boss.locator(tid('hq-item-stock'))
await hs.locator(`${tid('item-stock-hq')}:has-text("本店开了库存")`).waitFor()
expect(await hs.locator(tid('item-stock-row')).count(), 4, 'the four rows shown')
ok(await hs.locator(tid('item-stock-item')).first().isDisabled(), 'the rows are locked')
expect(await hs.locator(tid('hq-item-stock-save')).count(), 0, 'nothing to save')
await shot(boss, 'lsk03-store-recipe-locked')
await hs.locator('button.btn:has-text("关闭")').click()
await hs.waitFor({ state: 'detached' })
await boss.goto(BASE + '/merchant/menu?tab=templates')
await boss.locator(`${tid('ot-item-加料')} ${tid('ot-hq-tag')}`).click()
await boss.locator(`${tid('ot-stock')} [data-choice="珍珠"]:has-text("+40 g 珍珠粒")`).waitFor()
expect(await boss.locator(tid('ot-stock-edit')).count(), 0, 'the copy’s 用料 is the head office’s')
step('T3 店（开了库存）: 珍珠奶茶 用料是总部的配方，锁住不能存；“加料”副本的用料 珍珠 +40 g 不能编辑')

// ---- 瓶装水 by the piece: T3 says it has 20 ----
await boss.goto(BASE + '/merchant/menu')
const waterT3 = await copyAt(t3, '瓶装水')
await boss.click(tid('item-more-' + waterT3.id))
await boss.click(tid('item-hq-stock'))
await hs.locator(`${tid('item-stock-hq')}:has-text("按件卖")`).waitFor()
ok(await hs.locator(`${tid('item-stock-mode')} [data-mode=none]`).isDisabled(), 'not counting is not the store’s to pick')
await hs.locator(tid('item-stock-have')).fill('20')
await boss.click(tid('hq-item-stock-save'))
await hs.waitFor({ state: 'detached' })
expect((await copyAt(t3, '瓶装水')).left, 20, 'T3 has 20')
step('T3 店 瓶装水（总部定按件，自己的库存品）: 只能填有几份 → 20')

// ---- at BGC 店 (no stock): its own 仅剩 5 份 ----
await boss.click(tid('nav-hq-back'))
await boss.waitForURL(u => u.pathname === '/hq')
const bgc = must(await api(boss, 'GET', `/hq/${mid}/items`), 'stores').stores.find(s => s.id !== t3).id
await boss.click(tid('hq-enter'))
await boss.locator(`${tid('hq-enter-menu')} [data-store="${bgc}"]`).click()
await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
await boss.goto(BASE + '/merchant/menu')
const milkB = await copyAt(bgc, '珍珠奶茶')
await boss.click(tid('item-more-' + milkB.id))
await boss.click(tid('item-hq-stock'))
await hs.locator(`${tid('item-stock-hq')}:has-text("本店没开库存")`).waitFor()
await hs.locator(`${tid('item-stock-mode')} [data-mode=count]:has-text("本店限量")`).click()
await hs.locator(tid('item-stock-have')).fill('5')
await shot(boss, 'lsk04-store-own-limit')
await boss.click(tid('hq-item-stock-save'))
await hs.waitFor({ state: 'detached' })
const after = await copyAt(bgc, '珍珠奶茶')
expect(after.left, 5, 'BGC sells only 5')
const tabB = must(await api(boss, 'GET', `/merchant/branches/${bgc}/items/${milkB.id}/stock`), 'BGC’s 用料')
expect(tabB.lines.length, 4, 'the head office’s rows stay for the day BGC manages stock')
step('BGC 店（没开库存）: 珍珠奶茶 选“本店限量”仅剩 5 份，总部配方留着')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('chain_stock: all good')
})().catch(e => { console.error(e); process.exit(1) })
