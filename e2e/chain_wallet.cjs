// Chain stores, fifth batch ① (docs/CHAIN_DESIGN.md §9.2, §24.17, 效果图 10),
// in a real browser. A merchant of its own with two stores in the
// Philippines: 总店 (马卡蒂) offers 充 ₱1,000 送 ₱100, BGC 店 nothing. A
// customer tops up at 总店 on its offers page; the counter confirms. At the
// head office 设置 → 钱包 the boss sees ₱1,000 + ₱100 held at 总店, puts the
// wallets together ("1 位顾客，合计 ₱1,100"), and the page then shows the
// shared wallet and refuses to go back while the customer holds money. The
// customer's 店铺余额 lists one wallet "2 家门店通用", BGC 店's offers page
// shows the same ₱1,100 and says it is good at both stores, and BGC 店's
// stored value page says the balances are the chain's.
// Usage: BASE_URL=http://localhost:8080 node e2e/chain_wallet.cjs   (needs seed data, OTP_DEV_ECHO)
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
    'Idempotency-Key': 'lsw-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const text = async (page, sel) => (await page.locator(sel).first().innerText()).replace(/\s+/g, ' ').trim()
const tag = String(Date.now()).slice(-6)
const OWNER = `e2elsw${tag}`
const CHAIN = `E2E 连锁钱包 ${tag}`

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
const mainSlug = `e2elsw-${tag}`, bgcSlug = `e2elsw-bgc-${tag}`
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

// ---- in the Philippines, open all day; 总店 offers 充 ₱1,000 送 ₱100 ----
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
must(await api(boss, 'POST', `/merchant/branches/${mainID}/stored-campaigns`, { name: '充1000送100',
  tiers: [{ pay: 100000, bonus: 10000 }] }), 'the top-up offer')
step('两家店 (总店、BGC 店) 在菲律宾; 总店 充 ₱1,000 送 ₱100')

// ---- a customer tops up at 总店; the counter takes the cash ----
const cust = await open({ width: 390, height: 844 })
await cust.goto(`${BASE}/mall/s/${mainSlug}/offers`)
await cust.waitForSelector(tid('offers-tier'))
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
const pending = must(await api(boss, 'GET', `/merchant/branches/${mainID}/topups?status=pending&code=${code}`), 'the code at the counter').items
ok(pending.length === 1, `the counter finds code ${code}`)
must(await api(boss, 'POST', `/merchant/branches/${mainID}/topups/${pending[0].id}/confirm`, { pay_type: 'cash' }), 'the counter confirms')
await cust.waitForSelector(tid('topup-paid'), { timeout: 15000 })
ok(/1,?100/.test(await text(cust, tid('offers-balance'))), 'the customer holds ₱1,100 at 总店')
step(`顾客在总店充 ₱1,000 送 ₱100 (code ${code})`)

// ---- 设置 → 钱包: one per store, then one for the chain ----
await boss.goto(BASE + '/login/pick')
await boss.click(tid('pick-hq'))
await boss.locator(tid('hq-home')).waitFor()
await boss.click(tid('hq-nav-wallet'))
const cur = boss.locator(`${tid('hq-wallet-cur')}[data-currency="PHP"]`)
await cur.locator(tid('hq-wallet-stores')).waitFor()
ok((await text(boss, `${tid('hq-wallet-cur')} ${tid('hq-wallet-mode')}`)) === '各店分开', 'one wallet per store to start with')
const mainRow = cur.locator(`${tid('hq-wallet-stores')} tr[data-store="${mainID}"]`)
ok(/1,?000/.test(await mainRow.innerText()) && /100/.test(await mainRow.innerText()), `总店 holds ₱1,000 + ₱100: ${await mainRow.innerText()}`)
await shot(boss, 'lsw01-wallet-store')
await cur.locator(tid('hq-wallet-to-chain')).click()
const confirm = boss.locator(tid('hq-wallet-confirm'))
await confirm.waitFor()
const ask = (await confirm.innerText()).replace(/\s+/g, ' ')
ok(/1 位顾客/.test(ask) && /₱1,100/.test(ask) && /分不回去/.test(ask), `the confirmation says what moves: ${ask}`)
await shot(boss, 'lsw02-wallet-confirm')
await confirm.locator(tid('hq-wallet-confirm-go')).click()
await boss.locator(tid('hq-wallet-notice')).waitFor()
ok(/1 位顾客/.test(await text(boss, tid('hq-wallet-notice'))), 'the notice counts the customer')
await cur.locator(`${tid('hq-wallet-mode')}:has-text("全连锁通用")`).waitFor()
ok(/1,?100/.test(await text(boss, tid('hq-wallet-shared'))) || /1,?000/.test(await text(boss, tid('hq-wallet-shared'))), 'the shared wallet holds it')
ok(await cur.locator(tid('hq-wallet-to-store')).isDisabled(), 'it does not go back while the customer holds money')
await cur.locator(`${tid('hq-wallet-blocked')}:has-text("分不回各店")`).waitFor()
ok((await cur.locator(`${tid('hq-wallet-moves')} tbody tr`).count()) === 1, 'the change is listed')
await shot(boss, 'lsw03-wallet-chain')
step('总部 设置 → 钱包: 改成全连锁通用, 合并 1 位顾客 ₱1,100; 改不回去 (顾客还有钱)')

// ---- the customer: one wallet, good at both stores ----
await cust.goto(BASE + '/me/store-credit')
const row = cust.locator(tid('credit-store'))
await row.first().waitFor()
ok((await row.count()) === 1, 'one wallet')
ok(/2 家门店通用/.test(await row.innerText()), `marked as good at both stores: ${await row.innerText()}`)
await shot(cust, 'lsw04-me-wallet')
await cust.goto(`${BASE}/mall/s/${bgcSlug}/offers`)
await cust.waitForSelector(`${tid('offers-balance')} .bal`)
ok(/1,?100/.test(await text(cust, tid('offers-balance'))), 'BGC 店 shows the same ₱1,100')
await shot(cust, 'lsw05-bgc-offers')
step('顾客 店铺余额: 一个钱包 "2 家门店通用"; BGC 店也看到 ₱1,100')

// ---- BGC 店's stored value page says the balances are the chain's ----
await boss.goto(BASE + '/login/pick')
await boss.click(`${tid('pick-row')}[data-branch="${bgcID}"]`)
await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
await boss.goto(BASE + '/merchant/credit')
await boss.locator(tid('credit-chain')).waitFor()
ok(/2 家门店共用/.test(await text(boss, tid('credit-chain'))), 'the store\'s balances page says the wallet is shared')
await shot(boss, 'lsw06-store-credit')
step('BGC 店 余额页: “全连锁通用：顾客余额是 … 全部 2 家门店共用的”')

if (errors.length) throw new Error(errors.join('\n'))
await browser.close()
console.log('chain wallet e2e ok')
})().catch(e => { console.error(e); process.exit(1) })
