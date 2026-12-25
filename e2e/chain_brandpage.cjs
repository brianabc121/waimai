// Chain stores, third batch last part ① (docs/CHAIN_DESIGN.md §8.3, §24.13),
// the customer's side, in a real browser. A merchant of its own with three
// stores and their head office brand 一品湘: 马卡蒂 500 m south of the
// customer (does not deliver there), BGC 1 km north (delivers, ₱49, from
// ₱300) and 宿务 200 km away. The mall shows one card for the brand, BGC's,
// with one more outlet; the card opens the brand page, which lists BGC then
// 马卡蒂 (宿务 too far), BGC picked. The customer takes 马卡蒂 for pickup with
// a cart of five lines; 换分店 to BGC carries three of them — the head office
// 小炒黄牛肉 by its copy, 卤蛋 E1 by its code (BGC's 茶叶蛋 ₱15), 辣子鸡 hot by
// names (BGC ₱179 + ₱12) — and drops 凉茶 (BGC does not sell it) and 辣子鸡
// 特辣 (no such choice at BGC): ₱380 + ₱15 + ₱179 + ₱12 = ₱586 at BGC.
// Then 3下② (§24.14): the customer keeps the brand on its page, which keeps
// it at every outlet, once in 我的关注 and 常点的店; the brand page's first
// screen in plain HTML lists the outlets with the brand's structured data.
// Usage: BASE_URL=http://localhost:8080 node e2e/chain_brandpage.cjs   (needs seed data, OTP_DEV_ECHO)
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
    'Idempotency-Key': 'lsp-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tag = String(Date.now()).slice(-6)
const OWNER = `e2elsp${tag}`
const CODE = `P${tag}`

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
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 一品湘 ${tag}`, branch_name: '马卡蒂店', slug: `e2elsp-a-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '湘老板' } }), 'the merchant')
const mid = m.merchant_id
const A = m.branch_id
const branch = async (name, slug) => must(await api(admin, 'POST', `/admin/merchants/${mid}/branches`, { name, slug,
  timezone: 'Asia/Manila', currency: 'PHP' }), name).id
const S = await branch('BGC 店', `e2elsp-s-${tag}`)
const U = await branch('宿务店', `e2elsp-u-${tag}`)
const slugA = `e2elsp-a-${tag}`, slugS = `e2elsp-s-${tag}`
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

// ---- where they are: out at sea, where no other store is ----
const boss = await signIn(OWNER)
await boss.waitForURL('**/login/pick**')
const n = Number(tag)
const spot = { lat: -31 - (n % 300) / 100, lng: 152 + (n % 997) / 1000 }
const north = (m) => ({ lat: spot.lat + m / 111320, lng: spot.lng })
const region = { country_code: 'PH', country: 'Philippines', province: 'Cebu', city: `E2E 湘城 ${tag}`, district: 'Lahug' }
for (const [id, name, at] of [[A, '马卡蒂店', north(-500)], [S, 'BGC 店', north(1000)], [U, '宿务店', north(200000)]]) {
  const b = `/merchant/branches/${id}`
  must(await api(boss, 'PUT', b + '/settings', { name, accept_timeout_minutes: 10, delivery_enabled: true, pickup_enabled: true,
    open_time: '00:00', close_time: '00:00' }), `${name} settings`)
  must(await api(boss, 'PUT', b + '/location', { lat: at.lat, lng: at.lng, address: `${name} 1 号`, region }), `${name} location`)
  must(await api(boss, 'PUT', b + '/zone-mode', { zone_mode: 'map', zone_tolerance_m: 200 }), `${name} zone mode`)
}
// BGC delivers within about 3 km of the customer: ₱49, from ₱300
const d = 0.027, e = 0.032
must(await api(boss, 'POST', `/merchant/branches/${S}/zones`, { name: 'BGC 周边', fee: 4900, min_order: 30000, active: true, eta_minutes: 25,
  color: '#2a78d6', polygon: [[spot.lat - d, spot.lng - e], [spot.lat - d, spot.lng + e], [spot.lat + d, spot.lng + e], [spot.lat + d, spot.lng - e]] }), 'the zone')

// ---- the goods: the head office's 小炒黄牛肉; each store's 卤蛋 E1 and 辣子鸡; 马卡蒂's 凉茶 ----
const cat = must(await api(boss, 'POST', `/hq/${mid}/item-categories`, { name: '招牌' }), '招牌').id
const beef = must(await api(boss, 'POST', `/hq/${mid}/items`, { category_id: cat, code: 'B01', name: '小炒黄牛肉', price: 38000,
  pickup_available: true, delivery_available: true, scope: { all: true, groups: [], stores: [] } }), '小炒黄牛肉').id
must(await api(boss, 'POST', `/hq/${mid}/publish`, {}), 'the hand-down')
async function good(bid, code, name, price, groups = []) {
  const c = must(await api(boss, 'POST', `/merchant/branches/${bid}/categories`, { name: `本店 ${name}` }), 'a category').id
  return must(await api(boss, 'POST', `/merchant/branches/${bid}/items`, { category_id: c, code, name, price, published: true,
    delivery_available: true, pickup_available: true, groups }), name).id
}
const spice = (hot, ...more) => [{ name: '辣度', min_select: 1, max_select: 1, options: [{ name: '微辣', price_delta: 0 },
  { name: '中辣', price_delta: hot }, ...more.map(x => ({ name: x, price_delta: 2000 }))] }]
const aEgg = await good(A, 'E1', '卤蛋', 1200)
const aChicken = await good(A, '', '辣子鸡', 16900, spice(1000, '特辣'))
const aTea = await good(A, '', '凉茶', 4000)
await good(S, 'E1', '茶叶蛋', 1500)
await good(S, '', '辣子鸡', 17900, spice(1200))
const menuA = must(await api(boss, 'GET', `/merchant/branches/${A}/menu`), 'the menu').categories.flatMap(c => c.items)
const aBeef = menuA.find(i => i.hq?.item_id === beef).id
const opt = (item, name) => menuA.find(i => i.id === item).groups.flatMap(g => g.options).find(o => o.name === name).id

// ---- 一品湘: 马卡蒂's own brand goes up, BGC and 宿务 open it as themselves ----
const mainA = must(await api(boss, 'GET', `/merchant/branches/${A}/brands`), 'the brands').brands.find(b => b.is_main).id
const chain = must(await api(boss, 'POST', `/hq/${mid}/brands`, { name: '一品湘', name_en: 'Yi Pin Xiang', code: CODE, color: '#a02c20',
  intro: '湘菜小炒，现点现做', from_brand_id: mainA }), '一品湘').id
for (const b of [S, U]) must(await api(boss, 'POST', `/hq/${mid}/brands/${chain}/outlets`, { branch_id: b, how: 'main', name: '一品湘',
  delivery: true, dine_in: true }), `the outlet at ${b}`)
const slug = must(await api(boss, 'GET', `/hq/${mid}/brands`), 'the chain brands').brands.find(b => b.id === chain).slug
ok(slug, 'the brand has a slug')
step('三家店: 马卡蒂 (南 500 米, 不送这里)、BGC (北 1 公里, 送, ₱49 起送 ₱300)、宿务 (200 公里); 一品湘 三家分店')

// ---- the customer: the mall shows one card for the brand ----
const cust = await open({ width: 1280, height: 860 })
await cust.addInitScript(([lat, lng]) => {
  localStorage.setItem('mall_loc', JSON.stringify({ source: 'place', lat, lng, name: 'BGC 测试点', manual: true }))
}, [spot.lat, spot.lng])
await cust.goto(BASE + '/')
const card = cust.locator(`${tid('mall-store')}[data-chain="${slug}"]`)
await card.first().waitFor()
expect(await card.count(), 1, 'one card for the brand')
expect(await card.getAttribute('data-slug'), slugS, 'the card is BGC’s')
await card.locator(`${tid('mall-chain-more')}:has-text("还有 1 家分店")`).waitFor()
await card.locator(`${tid('mall-outlet')}:has-text("BGC 店")`).waitFor()
await card.scrollIntoViewIfNeeded()
await cust.screenshot({ path: `${SHOTS}/lsp01-mall-card.png` })
step('商城: 一品湘 一张卡 (BGC 店), 还有 1 家分店')

// ---- the brand page: BGC picked, 马卡蒂 after it, 宿务 too far ----
await card.click()
await cust.waitForURL(`**/mall/b/${slug}`)
const bp = cust.locator(tid('brand-page'))
await bp.waitFor()
expect(await bp.getAttribute('data-pick'), slugS, 'the picked outlet')
const outlets = cust.locator(tid('brand-outlet'))
expect((await outlets.evaluateAll(xs => xs.map(x => x.dataset.slug))).join(','), `${slugS},${slugA}`, 'the outlets, in order')
await cust.locator(`${tid('brand-outlets')}:has-text("3 家分店")`).waitFor()
await cust.locator(`${tid('brand-outlet')}[data-slug="${slugA}"] ${tid('brand-outlet-far')}:has-text("自取")`).waitFor()
await cust.locator(`${tid('brand-outlet')}[data-slug="${slugS}"] ${tid('brand-picked')}`).waitFor()
await cust.locator('.bp-note:has-text("还有 1 家分店离你太远")').waitFor()
await shot(cust, 'lsp02-brand-page')
step('品牌页: BGC 店 (帮你选的) → 马卡蒂店 (送不到这里 · 可以自取); 宿务太远没列')

// ---- 马卡蒂 for pickup, with a cart already in it ----
await cust.locator(`${tid('brand-outlet')}[data-slug="${slugA}"]`).click()
expect(await cust.locator(`${tid('brand-outlet')}[data-slug="${slugA}"]`).getAttribute('aria-pressed'), 'true', '马卡蒂 chosen')
const line = (item_id, option_ids, qty = 1) => ({ key: `${item_id}`, item_id, qty, option_ids, note: '', basket: 1, note_tags: [] })
await cust.evaluate(([slug, lines]) => localStorage.setItem('cart:' + slug, JSON.stringify({ slug, service: 'delivery', lines })),
  [slugA, [line(aBeef, []), line(aEgg, []), line(aChicken, [opt(aChicken, '中辣')]), line(aTea, []), line(aChicken, [opt(aChicken, '特辣')])]])
await cust.locator(tid('brand-go')).click()
await cust.waitForURL(`**/mall/s/${slugA}`)
expect(await cust.evaluate((s) => JSON.parse(localStorage.getItem('cart:' + s)).service, slugA), 'pickup', 'pickup at an outlet that does not deliver here')
// 380 + 12 + (169 + 10) + 40 + (169 + 20) = 800
await cust.locator(`${tid("cart-total")}:has-text("800")`).waitFor({ state: "attached" })

// ---- 换分店 to BGC: three lines go, two are dropped ----
await cust.locator(tid('outlet-switch-open')).click()
const sheet = cust.locator(tid('outlet-switch'))
await sheet.waitFor()
// the outlets come after the sheet opens: wait for them before counting
await sheet.locator(tid('outlet-option')).first().waitFor()
expect(await sheet.locator(tid('outlet-option')).count(), 1, 'one other outlet near (宿务 too far)')
await sheet.locator(`${tid('outlet-option')}[data-slug="${slugS}"]`).click()
await sheet.locator(tid('outlet-line')).nth(4).waitFor()
await sheet.locator(`${tid('outlet-goods')}:has-text("586")`).waitFor()
expect((await sheet.locator(tid('outlet-line')).evaluateAll(xs => xs.map(x => x.dataset.missing || '-'))).join(','), '-,-,-,item,option',
  'which lines go')
await shot(cust, 'lsp03-switch')
await sheet.locator(tid('outlet-go')).click()
await cust.waitForURL(`**/mall/s/${slugS}`)
// BGC: 380 + 15 + (179 + 12) = 586
await cust.locator(`${tid("cart-total")}:has-text("586")`).waitFor({ state: "attached" })
await cust.locator(`${tid("outlet-name")}:has-text("BGC 店")`).waitFor()
const carried = await cust.evaluate((s) => JSON.parse(localStorage.getItem('cart:' + s)), slugS)
expect(carried.lines.length, 3, 'three lines at BGC')
expect(carried.service, 'pickup', 'the service goes along')
ok((await cust.evaluate((s) => JSON.parse(localStorage.getItem('cart:' + s)), slugA)).lines.length === 5, '马卡蒂’s cart is kept')
await shot(cust, 'lsp04-at-bgc')
step('换分店 到 BGC: 牛肉/卤蛋→茶叶蛋/辣子鸡中辣 带过去, 凉茶和特辣拿掉; 购物车 ₱800 → ₱586')

// ---- 关注品牌 (3下②, “收藏” until docs/FOLLOW_DESIGN.md GS3): kept on the brand page, kept at every outlet, once in 我的关注 ----
await cust.goto(BASE + `/mall/b/${slug}`)
await cust.locator(tid('brand-favorite')).click()
await cust.waitForURL(u => u.pathname === '/account/login')
await cust.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
await cust.check(tid('login-agree'))
await cust.click(tid('login-send'))
await cust.waitForURL(`**/mall/b/${slug}`)
await cust.locator(`${tid('brand-favorite')}[aria-pressed="false"]`).click()
await cust.locator(`${tid('brand-toast')}:has-text("已关注一品湘，所有分店都算")`).waitFor()
await cust.locator(`${tid('brand-favorite')}[aria-pressed="true"]`).waitFor()
await shot(cust, 'lsp06-kept')
// 马卡蒂, never kept there itself, shows kept
await cust.goto(BASE + `/mall/s/${slugA}`)
await cust.locator(`${tid('favorite')}[aria-pressed="true"]`).waitFor()
await cust.goto(BASE + '/me/favorites')
const kept = cust.locator(tid('fav-store'))
await kept.first().waitFor()
expect(await kept.count(), 1, 'the brand once in 我的关注')
expect(await kept.getAttribute('data-chain'), slug, 'kept as the brand')
await kept.locator('b:has-text("一品湘")').waitFor()
await kept.locator('.small:has-text("3 家分店")').waitFor()
await shot(cust, 'lsp07-favorites')
await kept.locator('a').click()
await cust.waitForURL(`**/mall/b/${slug}`)
// the mall's 常点的店: the brand once, by its card (BGC's)
await cust.goto(BASE + '/')
const freq = cust.locator(`${tid('mall-frequent')} div > a`)
await freq.first().waitFor()
expect(await freq.count(), 1, 'the brand once among 常点的店')
ok((await freq.getAttribute('href')).endsWith(`/mall/s/${slugS}`), 'by the brand’s card')
step('关注品牌: 品牌页点关注 → 马卡蒂店也显示已关注; 我的关注 一条 一品湘 · 3 家分店 → 品牌页; 常点的店 一个')

// ---- 品牌页 SEO: the first screen in plain HTML, the outlets, the structured data ----
const zh = { headers: { 'Accept-Language': 'zh-CN,zh;q=0.9' } }
const raw = await cust.request.get(BASE + `/mall/b/${slug}`, zh)
expect(raw.status(), 200, 'the brand page for search engines')
const html = await raw.text()
for (const want of ['<h1>一品湘</h1>', '湘菜小炒，现点现做', 'BGC 店', '马卡蒂店', '宿务店', '"@type":"Organization"', '"subOrganization"',
  `/mall/b/${slug}#brand`]) ok(html.includes(want), `want ${want} in the brand page's HTML`)
const outletRaw = await (await cust.request.get(BASE + `/mall/s/${slugA}`, zh)).text()
ok(outletRaw.includes('"parentOrganization"') && outletRaw.includes(`/mall/b/${slug}`), '马卡蒂’s page names its brand')
expect((await cust.request.get(BASE + `/mall/b/no-such-${tag}`)).status(), 404, 'no such brand')
step('品牌页 SEO: 首屏 HTML 列出三家分店, Organization + subOrganization; 分店页 parentOrganization; 没有的品牌 404')

// a phone
const phone = await open({ width: 390, height: 844 })
await phone.addInitScript(([lat, lng]) => {
  localStorage.setItem('mall_loc', JSON.stringify({ source: 'place', lat, lng, name: 'BGC 测试点', manual: true }))
}, [spot.lat, spot.lng])
await phone.goto(BASE + `/mall/b/${slug}`)
await phone.locator(`${tid('brand-page')}[data-pick="${slugS}"]`).waitFor()
await phone.locator(tid('brand-go')).waitFor()
await shot(phone, 'lsp05-phone')
step('手机: 品牌页 fits')

if (errors.length) throw new Error(errors.join('\n'))
await browser.close()
console.log('chain brand page: all good')
})().catch(e => { console.error(e); process.exit(1) })
