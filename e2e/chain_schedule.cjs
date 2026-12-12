// Chain stores, second batch second half ① (docs/CHAIN_DESIGN.md §7.5, §7.8,
// LS-S1a of docs/PRICING_CHECK.md), in a real browser. A merchant of its own
// with two stores, T3 店 (in 机场店, +15% up to ₱5) and BGC 店, and the head
// office's 小炒黄牛肉 at ₱380 already handed down (T3 ₱440, BGC ₱380). The
// boss sells it at ₱400 from a set time: the drawer's “定个时间”, “定时下发”;
// the goods page and the records show it waiting (T3 ₱440 → ₱460, BGC ₱380 →
// ₱400) while the stores still sell at the old prices and T3 店's goods page
// says from when the price changes. The boss calls it off, hands ₱400 down now,
// then goes back on that hand-down from the records: ₱400 → ₱380, the stores
// at ₱440 and ₱380 again, the record saying what it went back on.
// Usage: BASE_URL=http://localhost:8080 node e2e/chain_schedule.cjs   (needs seed data, OTP_DEV_ECHO)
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
    'Idempotency-Key': 'lss-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }

const tag = String(Date.now()).slice(-6)
const OWNER = `e2elss${tag}`
const CHAIN = `E2E 定时下发 ${tag}`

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
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: CHAIN, branch_name: 'T3 店', slug: `e2elss-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '林老板' } }), 'the merchant')
const mid = m.merchant_id, t3 = m.branch_id
const bgc = must(await api(admin, 'POST', `/admin/merchants/${mid}/branches`, { name: 'BGC 店', slug: `e2elss-bgc-${tag}`,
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

// ---- 机场店 +15% up to ₱5; 小炒黄牛肉 ₱380 handed down: T3 ₱440, BGC ₱380 ----
const boss = await signIn(OWNER)
await boss.waitForURL('**/login/pick**')
const gid = must(await api(boss, 'POST', `/hq/${mid}/groups`, { name: '机场店', kind: 'type', branches: [t3] }), '机场店').id
must(await api(boss, 'POST', `/hq/${mid}/price-plans`, { group_id: gid, pct_bp: 1500, round_to: 500 }), 'the plan')
const cat = must(await api(boss, 'POST', `/hq/${mid}/item-categories`, { name: '招牌' }), '招牌').id
const good = { category_id: cat, code: 'A02', name: '小炒黄牛肉', price: 38000, pickup_available: true, delivery_available: true,
  price_rule: 'range', range_bp: 1000, scope: { all: true } }
const hid = must(await api(boss, 'POST', `/hq/${mid}/items`, good), 'the good').id
must(await api(boss, 'POST', `/hq/${mid}/publish`, {}), 'the first hand-down')
const sells = async (branch) => must(await api(boss, 'GET', `/merchant/branches/${branch}/menu`), 'menu').categories.flatMap(c => c.items).find(i => i.hq)?.price
expect(await sells(t3), 44000, 'T3 sells at ₱440') // 380.00 × 1.15 = 437.00 → 440.00
expect(await sells(bgc), 38000, 'BGC sells at ₱380')
await boss.click(tid('pick-hq'))
await boss.waitForURL(u => u.pathname === '/hq')
step('两家店: T3 店 (机场店 +15% 向上到 ₱5), BGC 店; 小炒黄牛肉 ₱380 已下发 (T3 ₱440, BGC ₱380)')

// ---- ₱400 from a set time ----
await boss.click(tid('hq-nav-items'))
await boss.locator(`${tid('hq-item-list')} [data-testid="hq-item-open"]:has-text("小炒黄牛肉")`).click()
await boss.locator(tid('hq-item-edit')).waitFor()
await boss.fill(tid('hq-item-price'), '400')
await boss.click(tid('hq-item-save-pub'))
const drawer = boss.locator(tid('hq-publish-drawer'))
// 400.00 × 1.15 = 460.00
await drawer.locator(`.hq-ps[data-store="${t3}"] .hq-pl:has-text("₱440"):has-text("₱460")`).waitFor()
await drawer.locator(`.hq-ps[data-store="${bgc}"] .hq-pl:has-text("₱400")`).waitFor()
await drawer.locator(`${tid('hq-pub-when')} [data-when="at"]`).click()
const later = await boss.evaluate(() => {
  const d = new Date(Date.now() + 2 * 3600000); d.setSeconds(0, 0)
  return new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
})
await boss.fill(tid('hq-pub-at'), later)
await drawer.locator(tid('hq-pub-at-hint')).waitFor()
expect((await boss.locator(tid('hq-publish-go')).innerText()).trim(), '定时下发', 'the button says when')
await shot(boss, 'lsd01-schedule')
await boss.click(tid('hq-publish-go'))
await boss.locator(`${tid('hq-item-notice')}:has-text("定好了")`).waitFor()
expect(await sells(t3), 44000, 'T3 still sells at ₱440')
expect(await sells(bgc), 38000, 'BGC still sells at ₱380')
step('改 ₱400 → 下发预览 T3 ₱440 → ₱460, BGC ₱380 → ₱400 → 定个时间 (两小时后) → 定时下发; 门店还是 ₱440 / ₱380')

// ---- the goods page and the records show it waiting ----
await boss.click(tid('hq-nav-items'))
await boss.locator(`${tid('hq-items-scheduled')}:has-text("定时下发 1 件商品")`).waitFor()
await boss.locator(`${tid('hq-item-list')} tr:has-text("小炒黄牛肉") ${tid('hq-item-status')}:has-text("定时下发")`).waitFor()
expect(await boss.locator(tid('hq-items-pending')).count(), 0, 'nothing else waits for 下发')
await shot(boss, 'lsd02-items')
await boss.click(tid('hq-nav-publishes'))
const waiting = boss.locator('.hq-rec[data-status="scheduled"]')
await waiting.locator(`${tid('hq-rec-status')}:has-text("等着下发")`).waitFor()
await waiting.locator(tid('hq-publish-detail')).click()
await waiting.locator(`${tid('hq-publish-will')}:has-text("2 处改动")`).waitFor()
await waiting.locator(`${tid('hq-publish-lines')} tr:has-text("T3 店"):has-text("₱440 → ₱460")`).waitFor()
await waiting.locator(`${tid('hq-publish-lines')} tr:has-text("BGC 店"):has-text("₱380 → ₱400")`).waitFor()
await shot(boss, 'lsd03-records-waiting')
step('总部商品 定时下发 1 件商品 (状态 “… 定时下发”, 不算没下发); 下发记录 等着下发, 明细 T3 ₱440 → ₱460, BGC ₱380 → ₱400')

// ---- T3 店's goods page says from when ----
await boss.click(tid('hq-enter'))
await boss.locator(`${tid('hq-enter-menu')} [data-store="${t3}"]`).click()
await boss.waitForURL(u => u.pathname.startsWith('/merchant'))
await boss.goto(BASE + '/merchant/menu')
await boss.locator(`${tid('menu-hq-upcoming')}:has-text("起：小炒黄牛肉 ₱440 → ₱460")`).waitFor()
await shot(boss, 'lsd04-store-upcoming')
step('T3 店 商品管理: “… 起：小炒黄牛肉 ₱440 → ₱460”')

// ---- called off; ₱400 handed down now ----
await boss.click(tid('nav-hq-back'))
await boss.waitForURL(u => u.pathname === '/hq')
await boss.click(tid('hq-nav-publishes'))
await waiting.locator(tid('hq-publish-cancel')).click()
await boss.locator(`${tid('hq-publishes-notice')}:has-text("取消了")`).waitFor()
await boss.locator(`.hq-rec[data-status="cancelled"] ${tid('hq-rec-status')}:has-text("已取消")`).waitFor()
await boss.click(tid('hq-nav-items'))
await boss.locator(tid('hq-item-list')).waitFor()
expect(await boss.locator(tid('hq-items-scheduled')).count(), 0, 'nothing waits')
await boss.click(tid('hq-publish'))
await drawer.locator(`.hq-ps[data-store="${t3}"] .hq-pl:has-text("₱460")`).waitFor()
await boss.click(tid('hq-publish-go'))
await boss.locator(`${tid('hq-items-notice')}:has-text("下发好了")`).waitFor()
expect(await sells(t3), 46000, 'T3 sells at ₱460')
expect(await sells(bgc), 40000, 'BGC sells at ₱400')
step('取消定时 → 已取消; 立即下发 ₱400: T3 ₱460, BGC ₱400')

// ---- back to the version before ----
await boss.click(tid('hq-nav-publishes'))
const last = boss.locator('.hq-rec[data-status="done"]').first()
await last.locator(tid('hq-publish-back')).click()
await drawer.locator(`${tid('hq-rb-items')} [data-back="${hid}"]:has-text("₱400"):has-text("₱380")`).waitFor()
await drawer.locator(`.hq-ps[data-store="${t3}"] .hq-pl:has-text("₱460"):has-text("₱440")`).waitFor()
await drawer.locator(`.hq-ps[data-store="${bgc}"] .hq-pl:has-text("₱380")`).waitFor()
expect((await boss.locator(tid('hq-publish-go')).innerText()).trim(), '退回并下发', 'going back')
await shot(boss, 'lsd05-rollback')
const firstDone = await last.getAttribute('data-publish')
await boss.click(tid('hq-publish-go'))
await boss.locator(`${tid('hq-publishes-notice')}:has-text("退回好了")`).waitFor()
await boss.locator(`.hq-rec[data-status="done"]`).first().locator(`${tid('hq-rec-back-of')}:has-text("#${firstDone}")`).waitFor()
expect(await sells(t3), 44000, 'T3 sells at ₱440 again')
expect(await sells(bgc), 38000, 'BGC sells at ₱380 again')
const hq = must(await api(boss, 'GET', `/hq/${mid}/items`), 'the goods').items.find(i => i.id === hid)
expect(hq.price, 38000, 'the head office price is ₱380 again')
await shot(boss, 'lsd06-records')
step(`退回上一版: 小炒黄牛肉 ₱400 → ₱380, T3 ₱460 → ₱440, BGC ₱400 → ₱380 → 退回并下发; 记录 “退回 #${firstDone} 那次的上一版”`)

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('chain_schedule: all good')
})().catch(e => { console.error(e); process.exit(1) })
