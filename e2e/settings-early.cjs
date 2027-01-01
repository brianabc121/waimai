// A settings page opened on a slow line: until what the store has now is
// read there is nothing to fill in and nothing to save. The form used to be
// there at once with its own starting values, and 保存 sent those: a store's
// work shifts went off, a brand lost the goods and prices it sells, the
// parcel store's storage fee and insurance were emptied, the staff levels
// were deleted. Here the read each page waits for is held back, the page is
// looked at, and the read is let go: the form comes with the store's own.
// A merchant of its own with two stores and a head office brand; the parcel
// and salon demo stores are only looked at.
// Usage: BASE_URL=http://localhost:8080 node e2e/settings-early.cjs   (needs seed data, OTP_DEV_ECHO)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
;(async () => {
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
async function open(viewport = { width: 1440, height: 900 }) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  return page
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json',
    'Idempotency-Key': 'early-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tag = String(Date.now()).slice(-6)

// early opens url with every GET of path held back: once the page (mark) is
// there and has asked, none of the save controls is; then the read goes on
// and the first of them comes.
async function early(page, what, url, path, mark, saves) {
  let go, asked
  const gate = new Promise(r => { go = r }), ask = new Promise(r => { asked = r })
  const mine = u => u.pathname === '/api/v1' + path
  const hold = async r => {
    if (r.request().method() !== 'GET') return r.fallback()
    asked(); await gate
    await r.fallback().catch(() => { /* the page moved on */ })
  }
  await page.route(mine, hold)
  await page.goto(BASE + url)
  await page.locator(mark).first().waitFor()
  await ask
  await page.evaluate(() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r))))
  for (const s of saves) expect(await page.locator(tid(s)).count(), 0, `${what}: ${s} before it is read`)
  await page.screenshot({ path: `${SHOTS}/early-${what}.png` })
  go()
  await page.locator(`${tid(saves[0])}:enabled`).waitFor()
  await page.unroute(mine, hold)
}
async function signIn(page, user) {
  await page.goto(BASE + '/login')
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !u.pathname.endsWith('/login'))
}

// ---- the platform: the words the stores read about membership ----
const admin = await open()
await admin.goto(BASE + '/admin/login')
const first = must(await api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
must(await api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const was = must(await api(admin, 'GET', '/admin/memberships?status=all&page=1'), 'the words').settings
const words = `一年 ₱3,000（${tag}）`
must(await api(admin, 'PUT', '/admin/membership-settings', { price_note: words, wechat: was.wechat }), 'the words written')
await early(admin, 'membership', '/admin/memberships', '/admin/memberships', '.page', ['mbs-settings-save', 'mbs-price-note'])
expect(await admin.locator(tid('mbs-price-note')).inputValue(), words, 'the price note')
must(await api(admin, 'PUT', '/admin/membership-settings', { price_note: was.price_note, wechat: was.wechat }), 'the words as they were')
step('商家会员: 价格说明 only once it is read')

// ---- a merchant with two stores and a head office brand ----
const OWNER = `e2early${tag}`
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 设置 ${tag}`, branch_name: '总店', slug: `e2early-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '周老板' } }), 'the merchant')
const mid = m.merchant_id, bid = m.branch_id
must(await api(admin, 'POST', `/admin/merchants/${mid}/branches`, { name: 'T3 店', slug: `e2early-t3-${tag}`, timezone: 'Asia/Manila', currency: 'PHP' }), 'T3 店')
await admin.close()

const boss = await open()
await signIn(boss, OWNER)
await boss.waitForURL('**/login/pick**')
const store = `/merchant/branches/${bid}`
must(await api(boss, 'POST', store + '/features/work_shifts', { on: true }), '班次 on')
must(await api(boss, 'PUT', store + '/work-shifts', { shifts: [
  { name: '早班', color: '#2f7d5b', start: '09:00', end: '21:00' }, { name: '晚班', color: '#8f251b', start: '21:00', end: '09:00' }] }), 'the shifts')
const cat = must(await api(boss, 'POST', store + '/categories', { name: '主食' }), 'a category').id
const rice = must(await api(boss, 'POST', store + '/items', { category_id: cat, code: 'A01', name: '牛肉饭', price: 20000,
  published: true, pickup_available: true, delivery_available: true }), '牛肉饭').id
const brand = must(await api(boss, 'POST', store + '/brands', { name: '好吃饭', code: `E${tag}`, delivery: true, open_time: '09:00', close_time: '21:00' }), '好吃饭').id
must(await api(boss, 'PUT', `${store}/brands/${brand}/menu`, { own_menu: true, categories: [{ key: 'n1', name: '招牌', name_en: '' }],
  items: [{ item_id: rice, category_key: 'n1', name: '招牌牛肉饭', name_en: '', image_url: '', price: 23500, published: true }] }), 'its goods')
must(await api(boss, 'POST', store + '/staff', { username: `e2earlyc${tag}`, password: 'password1', display_name: '小周', role: 'cashier' }), 'a cashier')
const chain = must(await api(boss, 'POST', `/hq/${mid}/brands`, { name: '好吃党', code: `F${tag}`, color: '#a02c20' }), '好吃党').id
await boss.click(`${tid('pick-row')}[data-branch="${bid}"]`)
await boss.waitForURL(u => !u.pathname.startsWith('/login'))

await early(boss, 'shifts', '/merchant/settings', store + '/work-shifts', tid('work-shifts'), ['ws-save', 'ws-preset-2', 'ws-row-0'])
expect(await boss.locator('[data-testid^="ws-row-"]').count(), 2, 'the shifts')
// not read at all: said, and read again by hand
const lost = r => r.request().method() === 'GET' ? r.fulfill({ status: 500, json: { error: { code: 'INTERNAL', message: 'down' } } }) : r.fallback()
await boss.route('**/api/v1' + store + '/work-shifts', lost)
await boss.reload()
await boss.locator(tid('ws-failed')).waitFor()
expect(await boss.locator(tid('ws-save')).count(), 0, '保存 when the shifts could not be read')
await boss.unroute('**/api/v1' + store + '/work-shifts', lost)
await boss.locator(`${tid('ws-failed')} button`).click()
await boss.locator(tid('ws-save')).waitFor()
expect(await boss.locator('[data-testid^="ws-row-"]').count(), 2, 'the shifts after 重试')
step('设置 → 班次: no 保存 until the shifts are read; not read says so, 重试 reads them, the times as saved')

await early(boss, 'brandmenu', `/merchant/brand-menu/${brand}`, `${store}/brands/${brand}/menu`, tid('brand-menu'), ['bm-save', 'bm-own'])
ok(await boss.locator(tid('bm-own')).isChecked(), 'the brand sells its own goods')
await boss.click(tid('bm-save'))
await boss.locator(tid('bm-notice')).waitFor()
const menu = must(await api(boss, 'GET', `${store}/brands/${brand}/menu`), 'the brand')
expect(`${menu.own_menu} ${menu.items.map(i => `${i.name} ${i.price}`)}`, 'true 招牌牛肉饭 23500', 'the brand after 保存')
step('品牌商品目录: 好吃饭 keeps 招牌牛肉饭 ₱235 when it is saved right after it is read')

await early(boss, 'trainers', '/merchant/training?tab=settings', store + '/training/trainers', tid('training-trainers'), ['trainer-add'])
step('培训 → 设置: 加带教人 only once the others are read')

await boss.goto(BASE + '/login/pick')
await boss.click(tid('pick-hq'))
await boss.locator(tid('hq-home')).waitFor()
await early(boss, 'hqbrand', `/hq/brands/${chain}/menu`, `/hq/${mid}/brands/${chain}/menu`, tid('hq-brand-menu'), ['hbm-save', 'hbm-own', 'hbm-publish'])
step('总部品牌商品目录: 保存 and 下发 only once it is read')
await boss.close()

// ---- the parcel store and the salon of the demo data, only looked at ----
const parcel = await open()
await signIn(parcel, 'owner15')
const now = must(await api(parcel, 'GET', '/merchant/branches/15/parcel/settings'), 'the parcel settings')
await early(parcel, 'parcel', '/merchant/parcel/setup?tab=settings', '/merchant/branches/15/parcel/settings', tid('parcel-setup'), ['st-save', 'st-per-day', 'st-rate'])
expect(await parcel.locator(tid('st-per-day')).inputValue(), String(now.per_day / 100), 'the storage fee')
expect(await parcel.locator(tid('st-rate')).inputValue(), now.cny_rate ? String(now.cny_rate / 1000) : '', 'the rate')
await parcel.close()
step('集运设置: no form until the storage fee and the rate are read')

const salon = await open()
await signIn(salon, 'owner10')
const levels = must(await api(salon, 'GET', '/merchant/branches/10/staff-levels'), 'the levels').levels.length
ok(levels > 0, 'the salon has levels')
await early(salon, 'levels', '/merchant/schedule?tab=levels', '/merchant/branches/10/staff-levels', tid('sch-tab-levels'), ['sch-levels-save', 'sch-level-add'])
expect(await salon.locator(tid('sch-level')).count(), levels, 'the levels')
step('技师等级: no 保存 until the levels are read')

if (errors.length) throw new Error(errors.join('\n'))
await browser.close()
console.log('settings on a slow line: all good')
})().catch(e => { console.error(e); process.exit(1) })
