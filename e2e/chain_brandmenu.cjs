// Chain stores, third batch middle part (docs/CHAIN_DESIGN.md §8.2, §24.12,
// rule LS13), in a real browser. A merchant of its own with two stores:
// 总店 and T3 店 (机场店 +15% up to ₱5). The head office hands down
// 招牌黄牛肉 ₱380 and 柠檬茶 ₱42; its brand 好吃党 has an outlet at each
// store, each setting its own catalog. At 品牌 → 好吃党 → 商品目录 the head
// office takes the catalog over: 好吃牛肉饭 at a brand price of ₱360 and
// 柠檬茶 at the store's, in 招牌. The preview shows the brand prices through
// each store's plan — T3 ₱415 (360 × 1.15 = 414 → 415) and ₱50, 总店 ₱360
// and ₱42 — then it goes down to both outlets. At T3 店 the outlet's catalog
// is locked; staff orders: T3 好吃党 ₱465, T3 店's own brand ₱490 (the store
// prices), 总店 好吃党 ₱402.
// Usage: BASE_URL=http://localhost:8080 node e2e/chain_brandmenu.cjs   (needs seed data, OTP_DEV_ECHO)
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
    'Idempotency-Key': 'lsm-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tag = String(Date.now()).slice(-6)
const OWNER = `e2elsm${tag}`
const CHAIN = `E2E 品牌目录 ${tag}`
const CODE = `M${tag}`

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
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: CHAIN, branch_name: '总店', slug: `e2elsm-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '陈老板' } }), 'the merchant')
const mid = m.merchant_id
const mainID = m.branch_id
const t3 = must(await api(admin, 'POST', `/admin/merchants/${mid}/branches`, { name: 'T3 店', slug: `e2elsm-t3-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP' }), 'T3 店').id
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

// ---- the goods: 机场店 +15% up to ₱5; 招牌黄牛肉 ₱380 and 柠檬茶 ₱42 handed down ----
const boss = await signIn(OWNER)
await boss.waitForURL('**/login/pick**')
const gid = must(await api(boss, 'POST', `/hq/${mid}/groups`, { name: '机场店', kind: 'type', branches: [t3] }), '机场店').id
must(await api(boss, 'POST', `/hq/${mid}/price-plans`, { group_id: gid, pct_bp: 1500, round_to: 500 }), 'the plan')
const cat = must(await api(boss, 'POST', `/hq/${mid}/item-categories`, { name: '招牌' }), '招牌').id
const hqGood = async (code, name, price) => must(await api(boss, 'POST', `/hq/${mid}/items`, { category_id: cat, code, name, price,
  pickup_available: true, delivery_available: true, scope: { all: true, groups: [], stores: [] } }), name).id
const beef = await hqGood('B01', '招牌黄牛肉', 38000)
const tea = await hqGood('D01', '柠檬茶', 4200)
must(await api(boss, 'POST', `/hq/${mid}/publish`, {}), 'the hand-down')
async function copies(branch) {
  const menu = must(await api(boss, 'GET', `/merchant/branches/${branch}/menu`), 'the menu')
  const all = menu.categories.flatMap(c => c.items)
  const of = (hid) => all.find(i => i.hq?.item_id === hid)
  return { beef: of(beef), tea: of(tea) }
}
const c3 = await copies(t3), cm = await copies(mainID)
// hand-worked: T3 380 × 1.15 = 437 → 440; 42 × 1.15 = 48.30 → 50
expect(`${c3.beef.price},${c3.tea.price},${cm.beef.price},${cm.tea.price}`, '44000,5000,38000,4200', 'the store prices')

// 好吃党: a head office brand with an outlet at each store, each with its own catalog
const chain = must(await api(boss, 'POST', `/hq/${mid}/brands`, { name: '好吃党', code: CODE, color: '#a02c20' }), '好吃党').id
async function outlet(branch, name) {
  must(await api(boss, 'POST', `/hq/${mid}/brands/${chain}/outlets`, { branch_id: branch, how: 'new', name, delivery: true,
    open_time: '09:00', close_time: '21:00' }), name)
  const b = must(await api(boss, 'GET', `/merchant/branches/${branch}/brands`), 'the brands').brands.find(x => x.name === name)
  ok(b, `${name} at ${branch}`)
  return b.id
}
const o3 = await outlet(t3, '好吃党（T3 店）')
const oMain = await outlet(mainID, '好吃党（总店）')
step('两家店: T3 店 (机场店 +15% 向上到 ₱5) 和总店; 招牌黄牛肉 ₱380 (T3 ₱440)、柠檬茶 ₱42 (T3 ₱50); 好吃党 两家分店')

// ---- 品牌 → 好吃党 → 商品目录 ----
await boss.click(tid('pick-hq'))
await boss.locator(tid('hq-home')).waitFor()
await boss.click(tid('hq-nav-brands'))
const card = boss.locator('section.bd-card').filter({ has: boss.locator(`${tid('hq-brand-name')}:has-text("好吃党")`) })
await card.locator(`${tid('hq-brand-menu-state')}:has-text("各分店自己定")`).waitFor()
await card.locator(tid('hq-brand-menu')).click()
const page = boss.locator(tid('hq-brand-menu'))
await page.waitFor()
await page.locator(`${tid('hbm-state')}:has-text("还没下发过")`).waitFor()
await page.locator(tid('hbm-own')).check()
await page.locator(tid('hbm-add-cat')).click()
await page.locator(tid('hbm-cat-name')).fill('招牌')
const row = (hid) => page.locator(`tr[data-good="${hid}"]`)
await row(beef).locator(tid('hbm-pick')).check()
await row(beef).locator(tid('hbm-name')).fill('好吃牛肉饭')
await row(beef).locator(tid('hbm-price')).fill('360')
await row(beef).locator(tid('hbm-cat')).selectOption({ label: '招牌' })
await row(tea).locator(tid('hbm-pick')).check()
await row(tea).locator(tid('hbm-cat')).selectOption({ label: '招牌' })
await page.locator(`${tid('hbm-picked')}:has-text("2")`).waitFor()
await shot(boss, 'lsm01-brand-catalog')
step('总部 好吃党 商品目录: 好吃牛肉饭 品牌价 ₱360、柠檬茶 门店价，都在 招牌')

// ---- 下发到分店: the preview, then both outlets ----
await page.locator(tid('hbm-publish')).click()
const pv = boss.locator(tid('hbm-preview'))
await pv.waitFor()
const at = (o, item) => pv.locator(`[data-outlet="${o}"] [data-item="${item}"]`)
// T3: 360 × 1.15 = 414 → 415; 柠檬茶 at T3's own price ₱50; 总店 ₱360 and ₱42
await at(o3, '好吃牛肉饭').locator(`${tid('hbm-pv-price')}:has-text("415")`).waitFor()
await at(o3, '柠檬茶').locator(`${tid('hbm-pv-price')}:has-text("50")`).waitFor()
await at(oMain, '好吃牛肉饭').locator(`${tid('hbm-pv-price')}:has-text("360")`).waitFor()
await at(oMain, '柠檬茶').locator(`${tid('hbm-pv-price')}:has-text("42")`).waitFor()
expect(await pv.locator('[data-change="add"]').count(), 4, 'two goods added at each outlet')
await shot(boss, 'lsm02-preview')
await pv.locator(tid('hbm-pv-go')).click()
await pv.waitFor({ state: 'detached' })
await page.locator(`${tid('hbm-notice')}:has-text("已下发到 2 家分店")`).waitFor()
await page.locator(`${tid('hbm-state')}:has-text("上次下发")`).waitFor()
await shot(boss, 'lsm03-handed-down')
await boss.click(tid('hq-nav-brands'))
await card.locator(`${tid('hq-brand-menu-state')}:has-text("总部定")`).waitFor()
const again = await api(boss, 'POST', `/hq/${mid}/brands/${chain}/menu/publish`, {})
expect(again.body?.error?.code, 'NOTHING_TO_PUBLISH', 'handing down the same again')
step('下发: 预览 T3 ₱415 / ₱50、总店 ₱360 / ₱42; 下发到 2 家分店; 卡片 商品目录总部定; 再下发 NOTHING_TO_PUBLISH')

// ---- the outlet's catalog at T3 店: locked; the store can't add an HQ good ----
await boss.goto(BASE + '/login/pick')
await boss.click(`${tid('pick-row')}[data-branch="${t3}"]`)
await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
await boss.goto(BASE + `/merchant/brand-menu/${o3}`)
const store = boss.locator(tid('brand-menu'))
await store.locator(`${tid('bm-hq')}:has-text("由总部定")`).waitFor()
const locked = store.locator('tr[data-hq]')
await locked.first().waitFor()
expect(await locked.count(), 2, 'two locked rows')
ok(await store.locator(`tr[data-dish="${c3.beef.id}"] ${tid('bm-price')}`).isDisabled(), 'the brand price is locked')
await shot(boss, 'lsm04-store-locked')
const bm = must(await api(boss, 'GET', `/merchant/branches/${t3}/brands/${o3}/menu`), 'the outlet catalog')
ok(bm.hq && bm.items.length === 2 && bm.items.every(i => i.hq), `the outlet catalog: ${JSON.stringify(bm)}`)
expect(bm.items.find(i => i.item_id === c3.beef.id).price, 41500, '好吃牛肉饭 at T3')
step('T3 店 好吃党 商品目录: 总部定、两行锁住、好吃牛肉饭 ₱415')

// ---- staff orders at the outlet prices (LS13) ----
async function staffOrder(branch, brand, c, phone) {
  return must(await api(boss, 'POST', `/merchant/branches/${branch}/staff-orders`, { brand_id: brand,
    member: { no: 0, phone, source: 'wechat', name: '王小姐' }, service_type: 'pickup',
    items: [{ item_id: c.beef.id, qty: 1 }, { item_id: c.tea.id, qty: 1 }], accept: true }), 'a staff order').order
}
// T3 好吃党 415 + 50 = 465; T3 店's own brand 440 + 50 = 490; 总店 好吃党 360 + 42 = 402
expect((await staffOrder(t3, o3, c3, `+63917730${tag.slice(-4)}`)).totals.total, 46500, 'T3 好吃党')
expect((await staffOrder(t3, 0, c3, `+63917740${tag.slice(-4)}`)).totals.total, 49000, 'T3 店 itself')
expect((await staffOrder(mainID, oMain, cm, `+63917750${tag.slice(-4)}`)).totals.total, 40200, '总店 好吃党')
step('代客单: T3 好吃党 ₱465、T3 店本身 ₱490、总店 好吃党 ₱402')

// a phone
const phone = await signIn(OWNER, { width: 390, height: 844 })
await phone.goto(BASE + '/login/pick')
await phone.click(tid('pick-hq'))
await phone.goto(BASE + `/hq/brands/${chain}/menu`)
await phone.locator(`${tid('hbm-state')}:has-text("上次下发")`).waitFor()
await phone.locator(`tr[data-good="${beef}"] ${tid('hbm-name')}`).waitFor()
await shot(phone, 'lsm05-phone')
step('手机: 品牌商品目录 fits')

if (errors.length) throw new Error(errors.join('\n'))
await browser.close()
console.log('chain brand catalog: all good')
})().catch(e => { console.error(e); process.exit(1) })
