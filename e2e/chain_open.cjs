// Chain stores, first batch second half ① (docs/CHAIN_DESIGN.md §6.3, §6.4,
// §15, 效果图 03), in a real browser. A merchant of its own with two stores,
// 总店 (a milk tea at ₱120, a table, an order taker 小林 and a rider 阿杰)
// and BGC 店. The boss opens “Alabang 店” from the head office in three
// steps: on the map, copying 总店's settings, goods, templates, permissions
// and tables, a new manager 阿成 and 小林 and 阿杰 brought along; it is
// getting ready, the milk tea at the same ₱120, 阿杰 rides there too, and the
// boss goes into its opening guide. BGC 店 is closed after nothing open is
// found, and listed as closed. The platform sees the chain block, stops the
// merchant opening stores (the button goes grey), and looks at the head
// office read-only.
// Usage: BASE_URL=http://localhost:8080 node e2e/chain_open.cjs   (needs seed data, OTP_DEV_ECHO)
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
    'Idempotency-Key': 'lso-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }

const tag = String(Date.now()).slice(-6)
const OWNER = `e2elso${tag}`
const LIN = `e2elsolin${tag}`
const JIE = `e2elsojie${tag}`
const MGR = `e2elsomgr${tag}`
const CHAIN = `E2E 开店 ${tag}`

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
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: CHAIN, branch_name: '总店', slug: `e2elso-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '陈老板' } }), 'the merchant')
const mainID = m.branch_id
const bgcID = must(await api(admin, 'POST', `/admin/merchants/${m.merchant_id}/branches`, { name: 'BGC 店', slug: `e2elso-bgc-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP' }), 'BGC 店').id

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

// ---- 总店: a milk tea at ₱120, a table, 小林 and a rider ----
const boss = await signIn(OWNER)
await boss.waitForURL('**/login/pick**')
const cat = must(await api(boss, 'POST', `/merchant/branches/${mainID}/categories`, { name: '饮品' }), 'a category').id
must(await api(boss, 'POST', `/merchant/branches/${mainID}/items`, { category_id: cat, name: '珍珠奶茶', price: 12000, published: true,
  pickup_available: true, delivery_available: true }), 'the milk tea')
must(await api(boss, 'POST', `/merchant/branches/${mainID}/tables`, { name: 'A1', active: true, area: '大厅', seats: 6 }), 'a table')
must(await api(boss, 'POST', `/merchant/branches/${mainID}/staff`, { username: LIN, password: 'demo1234', display_name: '小林', role: 'cashier' }), '小林')
must(await api(boss, 'POST', `/merchant/branches/${mainID}/staff`, { username: JIE, password: 'demo1234', display_name: '阿杰', role: 'rider' }), '阿杰')
await boss.click(tid('pick-hq'))
await boss.waitForURL(u => u.pathname === '/hq')
await boss.click(tid('hq-nav-stores'))
await boss.locator(`${tid('hq-store-list')} tr[data-store="${bgcID}"]`).waitFor()
await boss.locator(`${tid('hq-rules')}:has-text("已开")`).waitFor()
await boss.locator(`${tid('hq-closed')}:has-text("还没有关过店")`).waitFor()
step('门店: two stores, 开店规则 says opening stores yourselves is on, no store closed yet')

// ---- 开分店, step 1: the details ----
await boss.click(tid('hq-open-store'))
const drawer = boss.locator(tid('hq-open'))
await drawer.waitFor()
await boss.click(tid('hq-open-next'))
await boss.locator(`${tid('hq-open-error')}:has-text("写上门店名")`).waitFor()
await boss.fill(tid('hq-open-name'), 'Alabang 店')
await boss.click(tid('hq-open-next'))
await boss.locator(`${tid('hq-open-error')}:has-text("地图")`).waitFor()
await boss.click(tid('hq-open-place'))
await boss.waitForSelector(tid('picker'))
await boss.click(tid('pin-confirm') + ':not([disabled])')
await boss.waitForSelector(tid('picker'), { state: 'detached' })
await boss.locator(`${tid('hq-open-region')}:has-text("Philippines")`).waitFor()
await boss.locator(`${tid('hq-open-where')}:has-text("PHP")`).waitFor()
await drawer.locator('input[data-mode="dine_in"]').check()
await shot(boss, 'lso01-open-details')
await boss.click(tid('hq-open-next'))
step('开分店 ① 基本信息: the name asked for, the place picked on the map (Philippines, PHP), 外卖 自取 堂食')

// ---- step 2: what to copy from 总店 ----
await drawer.locator('[data-step="2"]').waitFor().catch(() => {})
await boss.selectOption(tid('hq-open-from'), String(mainID))
await drawer.locator('.hq-ck:has-text("1 件商品")').waitFor()
await drawer.locator('.hq-ck:has-text("1 张桌")').waitFor()
ok(await drawer.locator('input[data-copy="settings"]').isChecked(), 'settings ticked to start with')
ok(await drawer.locator('input[data-copy="items"]').isChecked(), 'goods ticked')
ok(!(await drawer.locator('input[data-copy="tables"]').isChecked()), 'tables not ticked to start with')
await drawer.locator('input[data-copy="tables"]').check()
await shot(boss, 'lso02-open-copy')
await boss.click(tid('hq-open-next'))
step('开分店 ② 复制什么: from 总店, its 1 goods and 1 table; settings, goods, templates, permissions ticked, the tables ticked too')

// ---- step 3: the people ----
await drawer.locator('input[data-mgr="new"]').check()
await boss.click(tid('hq-open-create'))
await boss.locator(`${tid('hq-open-error')}:has-text("登录名")`).waitFor()
await boss.fill(tid('hq-open-mgr-name'), '阿成')
await boss.fill(tid('hq-open-mgr-user'), MGR)
await boss.fill(tid('hq-open-mgr-pass'), 'demo1234')
const people = must(await api(boss, 'GET', `/hq/${m.merchant_id}/people`), 'people').people
const lin = people.find(p => p.username === LIN), jie = people.find(p => p.username === JIE)
ok(lin && jie, '小林 and 阿杰 are people of the stores')
await drawer.locator(`[data-person="${lin.user_id}"] input[type=checkbox]`).check()
await drawer.locator(`[data-person="${jie.user_id}"] input[type=checkbox]`).check()
expect(await drawer.locator(`[data-person="${jie.user_id}"] select`).inputValue(), 'staff', '阿杰 goes as staff')
await shot(boss, 'lso03-open-people')
await boss.click(tid('hq-open-create'))
await boss.locator(`${tid('hq-open-done')}:has-text("Alabang 店 开好了")`).waitFor()
await boss.locator(`${tid('hq-open-done')}:has-text("复制了 1 件商品")`).waitFor()
await boss.locator(`${tid('hq-open-done')}:has-text("带过去 3 人")`).waitFor()
await shot(boss, 'lso04-open-done')
step('开分店 ③ 人: a new manager 阿成 (asked for a sign-in name first), 小林 and 阿杰 brought along; done, 1 goods copied, 3 people')

// ---- the new store: getting ready, the same price, its people ----
const st = must(await api(boss, 'GET', `/hq/${m.merchant_id}/stores`), 'stores')
const ala = st.stores.find(s => s.name === 'Alabang 店')
ok(ala, 'Alabang 店 is listed')
expect(ala.status, 'preparing', 'getting ready (筹备中)')
const menu = must(await api(boss, 'GET', `/merchant/branches/${ala.id}/menu`), 'its goods')
const tea = menu.categories.flatMap(c => c.items).find(i => i.name === '珍珠奶茶')
ok(tea, 'the milk tea is there')
expect(tea.price, 12000, 'at the same ₱120')
const staff = must(await api(boss, 'GET', `/merchant/branches/${ala.id}/staff`), 'its staff').staff
expect(staff.find(s => s.username === MGR)?.role, 'manager', '阿成 manages it')
expect(staff.find(s => s.username === LIN)?.role, 'cashier', '小林 takes orders there')
ok((staff.find(s => s.username === JIE)?.posts ?? []).some(p => p.kind === 'rider'), '阿杰 rides there too')
const tables = must(await api(boss, 'GET', `/merchant/branches/${ala.id}/tables`), 'its tables')
ok(JSON.stringify(tables).includes('"A1"'), 'the table A1 came along')
await boss.click(tid('hq-open-go'))
await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
await boss.locator(tid('nav-hq-back')).waitFor()
await shot(boss, 'lso05-new-store')
await boss.click(tid('nav-hq-back'))
await boss.waitForURL(u => u.pathname === '/hq')
step('Alabang 店 is 筹备中 with the milk tea at ₱120, the table A1, 阿成 its manager, 小林 an order taker, 阿杰 a rider; into its back office and back')

// ---- closing BGC 店 ----
await boss.click(tid('hq-nav-stores'))
await boss.locator(`${tid('hq-store-list')} tr[data-store="${bgcID}"] ${tid('hq-store-close')}`).click()
await boss.locator(`${tid('hq-close')}:has-text("关掉 BGC 店？")`).waitFor()
await boss.locator(tid('hq-close-ok')).waitFor()
await shot(boss, 'lso06-close')
await boss.click(tid('hq-close-confirm'))
await boss.locator(tid('hq-close')).waitFor({ state: 'detached' })
await boss.locator(`${tid('hq-closed')} [data-closed="${bgcID}"]:has-text("BGC 店")`).waitFor()
expect(await boss.locator(`${tid('hq-store-list')} tr[data-store="${bgcID}"]`).count(), 0, 'BGC 店 is off the list')
step('关店: BGC 店 has nothing open, closes, and is listed under 关店 as closed')

// ---- the platform: the chain block, stopping it, a read-only look ----
await admin.goto(`${BASE}/admin/merchants/${m.merchant_id}`)
const block = admin.locator(tid('merchant-chain'))
await block.locator('[data-f="self"]:has-text("允许")').waitFor()
await block.locator('[data-f="closed"]:has-text("BGC 店")').waitFor()
await block.locator('[data-f="people"]:has-text("陈老板")').waitFor()
await admin.click(tid('chain-edit'))
await admin.locator(`${tid('chain-form')} input[data-f="self"]`).uncheck()
await admin.fill(`${tid('chain-form')} input[data-f="max"]`, '5')
await admin.click(tid('chain-save'))
await block.locator('[data-f="self"]:has-text("不允许")').waitFor()
await block.locator('[data-f="max"]:has-text("5 家（已开 2 家）")').waitFor()
await shot(admin, 'lso07-admin-chain')
await boss.reload()
await boss.locator(`${tid('hq-rule-self')}:has-text("平台关了")`).waitFor()
ok(await boss.locator(tid('hq-open-store')).isDisabled(), '开分店 is greyed out')
const refused = await api(boss, 'POST', `/hq/${m.merchant_id}/stores`, { name: 'x', modes: ['pickup'], from: mainID,
  place: { country_code: 'PH', country: 'Philippines', city: 'Makati', address: '1 Ayala Ave', lat: 14.55, lng: 121.02 }, copy: {} })
expect(refused.status, 403, 'nor through the API')
expect(refused.body.error.code, 'SELF_OPEN_OFF', 'the platform stopped it')
step('平台 商户详情 “连锁”: 允许, 陈老板, BGC 店 closed; turned off with at most 5 stores; the boss sees 平台关了 and 开分店 greyed out (SELF_OPEN_OFF)')

await admin.click(tid('view-hq'))
await admin.waitForURL(u => u.pathname === '/hq')
await admin.locator(tid('admin-viewing')).waitFor()
await admin.locator(`${tid('hq-name')}:has-text("${CHAIN}")`).waitFor()
await admin.click(tid('hq-nav-stores'))
await admin.locator(`${tid('hq-store-list')} tr[data-store="${mainID}"]`).waitFor()
expect(await admin.locator(tid('hq-open-store')).count(), 0, 'no 开分店 for the platform')
expect(await admin.locator(tid('hq-group-new')).count(), 0, 'nor 新建门店组')
await shot(admin, 'lso08-admin-hq')
step('平台 只读进入总部: the head office of ' + CHAIN + ' with the read-only bar, its stores, nothing to change')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('chain_open: all good')
})().catch(e => { console.error(e); process.exit(1) })
