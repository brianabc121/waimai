// Chain stores, fifth batch, middle ② (docs/CHAIN_DESIGN.md §9.3, §24.19; rule W50),
// in a real browser. A merchant of its own with two stores in the
// Philippines. Before the stores share one wallet the head office's
// 报表 → 店间往来 says there is nothing between them. The boss puts the
// wallets together and writes 总部充1000送100; a customer tops up ₱1,000 +
// ₱100 at 总店 and cashes it out at BGC 店 (₱1,000 back, nothing used). The
// page shows 总店 −₱1,000 (holds it for the others), BGC 店 +₱1,000 (the
// others owe it), customers hold the same as before, and the check ₱0 ✓. The
// boss marks the month settled and takes the mark off; the Excel downloads.
// Usage: BASE_URL=http://localhost:8080 node e2e/chain_interstore.cjs   (needs seed data, OTP_DEV_ECHO)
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
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const text = async (page, sel) => (await page.locator(sel).first().innerText()).replace(/\s+/g, ' ').trim()
const tag = String(Date.now()).slice(-6)
const OWNER = `e2elsi${tag}`
const CHAIN = `E2E 店间往来 ${tag}`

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
const mainSlug = `e2elsi-${tag}`, bgcSlug = `e2elsi-bgc-${tag}`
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

const boss = await signIn(OWNER)
await boss.waitForURL('**/login/pick**')
for (const [id, name, lat, lng, city] of [[mainID, '总店', 14.5547, 121.0244, 'Makati'], [bgcID, 'BGC 店', 14.5509, 121.0503, 'Taguig']]) {
  const b = `/merchant/branches/${id}`
  must(await api(boss, 'PUT', b + '/settings', { name, accept_timeout_minutes: 10, delivery_enabled: true, pickup_enabled: true,
    open_time: '00:00', close_time: '00:00' }), `${name} settings`)
  must(await api(boss, 'PUT', b + '/location', { lat, lng, address: `${name} 1 号`,
    region: { country_code: 'PH', country: 'Philippines', city } }), `${name} location`)
}

// ---- 报表 → 店间往来 before the wallets are together: nothing between the stores ----
await boss.goto(BASE + '/login/pick')
await boss.click(tid('pick-hq'))
await boss.locator(tid('hq-home')).waitFor()
await boss.click(tid('hq-nav-interstore'))
await boss.locator(tid('hq-is-none')).waitFor()
await shot(boss, 'lsi01-none')
step('各店钱包分开: 店间往来说还没有全连锁通用的钱包')

// ---- the wallets together, the head office's offer, a top-up at 总店 ----
must(await api(boss, 'POST', `/hq/${mid}/wallet`, { currency: 'PHP', mode: 'chain' }), 'one wallet for the chain')
must(await api(boss, 'POST', `/hq/${mid}/stored/terms`, { currency: 'PHP' }), 'the chain’s stored value terms')
must(await api(boss, 'POST', `/hq/${mid}/stored-campaigns`, { currency: 'PHP', name: '总部充1000送100',
  tiers: [{ pay: 100000, bonus: 10000 }] }), 'the head office’s offer')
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
ok(pending.length === 1, `总店's counter finds code ${code}`)
must(await api(boss, 'POST', `/merchant/branches/${mainID}/topups/${pending[0].id}/confirm`, { pay_type: 'cash' }), 'the counter confirms')
await cust.waitForSelector(tid('topup-paid'), { timeout: 15000 })
const custID = pending[0].customer_id
await cust.close()
step(`顾客在总店按总部方案充 ₱1,000 送 ₱100 (code ${code})`)

// ---- the report: 总店 took ₱1,000 in, customers hold ₱1,000 more ----
await boss.reload()
const row = (id) => boss.locator(`${tid('hq-is-panel')} tr[data-store="${id}"]`)
await row(mainID).waitFor()
const cell = async (id, f) => (await row(id).locator(`[data-f="${f}"]`).innerText()).replace(/\s+/g, ' ').trim()
// Opened, the report first asks for the month to today on the browser's clock
// and then, once it knows the wallet's (Manila), to today on that one. From
// 16:00 to midnight UTC (CI's clock) Manila is a day ahead and the first
// answer, without today's entries, is on the page for a moment: the first
// line is waited for, the same as it is checked, instead of read at once.
const settled = async (good, what) => {
  for (const end = Date.now() + 10000; !(await good());) {
    if (Date.now() > end) ok(false, await what())
    await boss.waitForTimeout(200)
  }
}
await settled(async () => (await cell(mainID, 'in')) === '₱1,000' && /−₱1,000/.test(await cell(mainID, 'net')) && /替别的店拿着/.test(await cell(mainID, 'net')),
  async () => `总店 took ₱1,000 in and holds it: ${await row(mainID).innerText()}`)
ok(/\+₱1,000/.test(await text(boss, `${tid('hq-is-held')} [data-f="more"]`)), 'customers hold ₱1,000 more')
ok(/₱0\s*✓/.test(await text(boss, `${tid('hq-is-check')} [data-f="check"]`)), 'the check is ₱0 ✓')
step('店间往来: 总店 收进 ₱1,000、往来 −₱1,000 (替别的店拿着); 顾客手里多 ₱1,000; 合计 ₱0 ✓')

// ---- cashed out at BGC 店: BGC 店 paid out ₱1,000, the others owe it ----
const q = must(await api(boss, 'GET', `/merchant/branches/${bgcID}/stored/${custID}/cashout?reason=customer`), 'the payback quote')
ok(q.paid_out === 100000 && q.bonus_used === 0, `nothing used, all ₱1,000 back: ${JSON.stringify(q)}`)
must(await api(boss, 'POST', `/merchant/branches/${bgcID}/stored/${custID}/cashout`, { reason: 'customer', pay_type: 'cash',
  consent: 'in_person', expect: 100000 }), 'the payback at BGC 店')
await boss.reload()
await row(bgcID).waitFor()
await settled(async () => (await cell(bgcID, 'out')) === '₱1,000' && /\+₱1,000/.test(await cell(bgcID, 'net')) && /别的店欠本店/.test(await cell(bgcID, 'net')),
  async () => `BGC 店 paid ₱1,000 out and is owed it: ${await row(bgcID).innerText()}`)
ok(/₱0/.test(await text(boss, `${tid('hq-is-sum')} [data-f="net"]`)), 'the stores together ₱0')
ok(/₱0\s*✓/.test(await text(boss, `${tid('hq-is-check')} [data-f="check"]`)), 'the check is ₱0 ✓')
await shot(boss, 'lsi02-report')
step('顾客在 BGC 店退储值 ₱1,000: BGC 店 退出去 ₱1,000、往来 +₱1,000 (别的店欠本店); 门店合计 ₱0, 顾客手里多 ₱0, ✓')

// ---- the Excel, the month marked settled and the mark taken off ----
const href = await boss.locator(tid('hq-is-export')).getAttribute('href')
const xl = await boss.evaluate(async (h) => { const r = await fetch(h); return { status: r.status, type: r.headers.get('content-type') } }, href)
ok(xl.status === 200 && /spreadsheetml/.test(xl.type || ''), `the Excel: ${JSON.stringify(xl)}`)
await boss.click(tid('hq-is-settle'))
await boss.locator(tid('hq-is-settled')).waitFor()
ok(/已结 · 林老板/.test(await text(boss, tid('hq-is-settled'))), `marked: ${await text(boss, tid('hq-is-settled'))}`)
await shot(boss, 'lsi03-settled')
await boss.click(tid('hq-is-unsettle'))
await boss.locator(tid('hq-is-settled')).waitFor({ state: 'detached' })
step('导出 Excel; 标“本月已结”显示谁标的, 再取消标记')

// ---- on a phone ----
const phone = await signIn(OWNER, { width: 390, height: 844 })
await phone.goto(BASE + '/login/pick')
await phone.click(tid('pick-hq'))
await phone.locator(tid('hq-home')).waitFor()
await phone.goto(BASE + '/hq/interstore')
await phone.locator(`${tid('hq-is-panel')} tr[data-store="${bgcID}"]`).waitFor()
await shot(phone, 'lsi04-phone')
step('手机上也能看')

if (errors.length) throw new Error(errors.join('\n'))
await browser.close()
console.log('chain interstore e2e ok')
})().catch(e => { console.error(e); process.exit(1) })
