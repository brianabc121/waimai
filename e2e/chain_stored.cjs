// Chain stores, fifth batch ②① (docs/CHAIN_DESIGN.md §9.2, §24.18), in a
// real browser. A merchant of its own with two stores in the Philippines:
// 总店 offers its own 充 ₱500 送 ₱50. The boss puts the stores' wallets
// together, and 总店's own offer stops. At the head office 市场营销 → 储值方案
// the boss turns stored value on for the chain and writes 总部充1000送100
// (the limits count over every store; no brands, no store's approval line).
// 总店's 营销活动 page shows the head office's offer read only, its own one
// paused, and no way to start one. A customer tops up ₱1,000 + ₱100 at BGC
// 店; the head office's page counts it under BGC 店.
// Usage: BASE_URL=http://localhost:8080 node e2e/chain_stored.cjs   (needs seed data, OTP_DEV_ECHO)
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
    'Idempotency-Key': 'lsv-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const text = async (page, sel) => (await page.locator(sel).first().innerText()).replace(/\s+/g, ' ').trim()
const tag = String(Date.now()).slice(-6)
const OWNER = `e2elsv${tag}`
const CHAIN = `E2E 连锁储值 ${tag}`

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
const mainSlug = `e2elsv-${tag}`, bgcSlug = `e2elsv-bgc-${tag}`
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: CHAIN, branch_name: '总店', slug: mainSlug,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '林老板' } }), 'the merchant')
const mid = m.merchant_id
const mainID = m.branch_id
const bgcID = must(await api(admin, 'POST', `/admin/merchants/${mid}/branches`, { name: 'BGC 店', slug: bgcSlug,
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

// ---- in the Philippines, open all day; 总店 offers its own 充 ₱500 送 ₱50 ----
const boss = await signIn(OWNER)
await boss.waitForURL('**/login/pick**')
for (const [id, name, lat, lng, city] of [[mainID, '总店', 14.5547, 121.0244, 'Makati'], [bgcID, 'BGC 店', 14.5509, 121.0503, 'Taguig']]) {
  const b = `/merchant/branches/${id}`
  must(await api(boss, 'PUT', b + '/settings', { name, accept_timeout_minutes: 10, delivery_enabled: true, pickup_enabled: true,
    open_time: '00:00', close_time: '00:00' }), `${name} settings`)
  must(await api(boss, 'PUT', b + '/location', { lat, lng, address: `${name} 1 号`,
    region: { country_code: 'PH', country: 'Philippines', city } }), `${name} location`)
}
must(await api(boss, 'POST', `/merchant/branches/${mainID}/marketing/terms`, {}), 'the stored value terms')
must(await api(boss, 'POST', `/merchant/branches/${mainID}/stored-campaigns`, { name: '总店充500送50',
  tiers: [{ pay: 50000, bonus: 5000 }] }), '总店’s own offer')
// the wallets together (nobody holds anything yet)
must(await api(boss, 'POST', `/hq/${mid}/wallet`, { currency: 'PHP', mode: 'chain' }), 'one wallet for the chain')
step('两家店 (总店、BGC 店) 在菲律宾; 总店自己 充 ₱500 送 ₱50; 钱包改成全连锁通用')

// ---- 市场营销 → 储值方案: turn it on for the chain, write the offer ----
await boss.goto(BASE + '/login/pick')
await boss.click(tid('pick-hq'))
await boss.locator(tid('hq-home')).waitFor()
await boss.click(tid('hq-nav-stored'))
const cur = boss.locator(`${tid('hq-stored-cur')}[data-currency="PHP"]`)
await cur.locator(tid('hq-stored-terms')).waitFor()
ok((await text(boss, `${tid('hq-stored-cur')} ${tid('hq-stored-mode')}`)) === '全连锁通用', 'the currency shares one wallet')
await shot(boss, 'lsv01-hq-terms')
await cur.locator(tid('hq-stored-terms-ok')).click()
await cur.locator(tid('hq-stored-none')).waitFor()
await cur.locator(tid('hq-stored-new')).click()
const ed = boss.locator(tid('campaign-editor'))
await ed.waitFor()
await ed.locator(tid('ce-hq-note')).waitFor()
ok(await ed.locator(tid('ce-approve-over')).count() === 0, 'no store’s approval line at the head office')
await ed.locator(tid('ce-name')).fill('总部充1000送100')
// one tier: drop the two the editor starts with beyond the first
const tiers = ed.locator(tid('ce-tier'))
while (await tiers.count() > 1) await tiers.nth(1).locator('.rm').click()
await tiers.first().locator(tid('ce-pay')).fill('1000')
await tiers.first().locator(tid('ce-bonus')).fill('100')
await tiers.first().locator('label.field.sm input').first().fill('1')
await ed.locator(tid('ce-save')).click()
await ed.waitFor({ state: 'detached' })
const camp = cur.locator(tid('mk-campaign'))
await camp.waitFor()
ok(/总部充1000送100/.test(await camp.innerText()) && /进行中/.test(await camp.innerText()), `the offer is on: ${await camp.innerText()}`)
ok(/₱1,000/.test(await text(boss, `${tid('hq-stored-cur')} ${tid('mk-tier')}`)), 'the tier: pay ₱1,000')
await shot(boss, 'lsv02-hq-offer')
step('总部 市场营销 → 储值方案: 同意开通, 新建 “总部充1000送100” (每人限 1 次, 按全部门店算)')

// ---- 总店's 营销活动: the head office's offer read only, its own paused ----
await boss.goto(BASE + '/login/pick')
await boss.click(`${tid('pick-row')}[data-branch="${mainID}"]`)
await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
await boss.goto(BASE + '/merchant/marketing')
await boss.locator(tid('mk-hq-note')).waitFor()
const hqPanel = boss.locator(tid('mk-hq'))
ok(/总部充1000送100/.test(await hqPanel.innerText()), 'the head office’s offer is listed')
ok(await hqPanel.locator(tid('mk-edit')).count() === 0, 'read only')
const own = boss.locator(`${tid('mk-campaign')}:has-text("总店充500送50")`)
ok(/已暂停/.test(await own.innerText()), `总店’s own offer is paused: ${await own.innerText()}`)
ok(await own.locator(tid('mk-toggle')).count() === 0 && await boss.locator(tid('mk-new')).count() === 0, 'no way to start one')
await shot(boss, 'lsv03-store-marketing')
step('总店 营销活动: 总部的方案只读; 自己的 “总店充500送50” 已暂停, 不能新建或继续')

// ---- a customer tops up ₱1,000 + ₱100 at BGC 店 ----
const cust = await open({ width: 390, height: 844 })
await cust.goto(`${BASE}/mall/s/${bgcSlug}/offers`)
await cust.waitForSelector(tid('offers-tier'))
ok(/1,?000/.test(await text(cust, tid('offers-tier'))), 'BGC 店 offers the head office’s ₱1,000')
await cust.locator(tid('offers-tier')).first().click()
await cust.click(tid('offers-go'))
await cust.waitForURL(u => u.pathname === '/account/login')
await cust.fill('[data-testid=login-phone]', '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
await cust.check('[data-testid=login-agree]')
await cust.click('[data-testid=login-send]')
await cust.waitForURL(u => /offers/.test(u.pathname))
await cust.waitForSelector(tid('offers-go'))
await cust.locator(tid('offers-tier')).first().click()
await cust.click(tid('offers-go'))
await cust.waitForSelector(tid('topup-code-digits'))
const code = (await cust.locator(tid('topup-code-digits')).innerText()).replace(/\D/g, '')
const pending = must(await api(boss, 'GET', `/merchant/branches/${bgcID}/topups?status=pending&code=${code}`), 'the code at the counter').items
ok(pending.length === 1, `BGC 店's counter finds code ${code}`)
must(await api(boss, 'POST', `/merchant/branches/${bgcID}/topups/${pending[0].id}/confirm`, { pay_type: 'cash' }), 'the counter confirms')
await cust.waitForSelector(tid('topup-paid'), { timeout: 15000 })
await cust.waitForSelector(`${tid('offers-balance')} .bal`)
ok(/1,?100/.test(await text(cust, tid('offers-balance'))), 'the customer holds ₱1,100')
await shot(cust, 'lsv04-bgc-topup')
step(`顾客在 BGC 店按总部方案充 ₱1,000 送 ₱100 (code ${code})`)

// ---- the head office's page counts it under BGC 店 ----
await boss.goto(BASE + '/login/pick')
await boss.click(tid('pick-hq'))
await boss.locator(tid('hq-home')).waitFor()
await boss.click(tid('hq-nav-stored'))
const row = boss.locator(`${tid('hq-stored-by-store')} tr[data-store="${bgcID}"]`)
await row.waitFor()
const r = (await row.innerText()).replace(/\s+/g, ' ')
ok(/BGC 店/.test(r) && /\b1\b/.test(r) && /₱1,000/.test(r) && /₱100/.test(r), `BGC 店 sold 1, ₱1,000, ₱100: ${r}`)
await shot(boss, 'lsv05-hq-by-store')
step('总部 储值方案: 各店卖出 BGC 店 1 笔 ₱1,000 送 ₱100')

if (errors.length) throw new Error(errors.join('\n'))
await browser.close()
console.log('chain stored e2e ok')
})().catch(e => { console.error(e); process.exit(1) })
