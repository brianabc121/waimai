// 进阶功能第三批① in a real browser (docs/MERCHANT_FEATURES_DESIGN.md §8,
// GJ9, GJ10, §21.9): a tea shop that signs up is told once, on 全部订单,
// “奶茶咖啡店出单快、等取餐的人多：试试排队叫号”; 看看 opens its card on
// 进阶功能, and 全部订单 does not say it again. 进阶功能 still has it at the
// top; 不用了 puts it away for 30 days. The common set 员工多了要管 turns on
// its six features at once from one card, each still its own switch, and
// the history says 常用组合.
// Usage: BASE_URL=http://localhost:8080 node e2e/features_tips.cjs
//   (needs seed data, OTP_DEV_ECHO=true and GOOGLE_MAPS_API_KEY=stub)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 }, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
const page = await ctx.newPage()
page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
const api = (method, path, body) => page.evaluate(async ([m, u, b]) => {
  const r = await fetch('/api/v1' + u, { method: m, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json' },
    body: b ? JSON.stringify(b) : undefined })
  return { status: r.status, body: await r.json().catch(() => ({})) }
}, [method, path, body])
const tid = id => `[data-testid="${id}"]`
const step = s => console.log('✓ ' + s)
const shot = name => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const local = '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const tag = local.slice(-5)

// ---- a tea shop signs up ----
await page.goto(BASE + '/signup')
await page.waitForSelector(tid('signup') + '[data-step="1"]')
await page.fill(tid('su-phone'), '+63' + local)
await page.locator(tid('su-phone')).blur()
await page.click(tid('su-send'))
await page.waitForSelector(tid('su-sent'))
await page.fill(tid('su-password'), 'password1')
await page.fill(tid('su-name'), '阿青')
await page.check(tid('su-agree'))
await page.click(tid('su-next'))
await page.waitForSelector(tid('signup') + '[data-step="2"]')
await page.fill(tid('su-store'), '青青奶茶 ' + tag)
await page.click(tid('su-type-tea'))
await page.click(tid('su-next'))
await page.waitForSelector(tid('signup') + '[data-step="3"]')
await page.click(tid('su-place'))
await page.waitForSelector(tid('picker'))
await page.click(tid('pin-confirm') + ':not([disabled])')
await page.waitForSelector(tid('picker'), { state: 'detached' })
// a sign-up sent within 3 seconds of opening the page is a robot's
await page.waitForTimeout(3000)
// the back office works today's suggestion out once, when the owner first comes
const [worked] = await Promise.all([
  page.waitForResponse(r => /\/features\/tip$/.test(r.url()) && r.request().method() === 'POST'),
  page.click(tid('su-create')),
])
await page.waitForURL(u => u.pathname === '/merchant/start')
const told = (await worked.json()).tip
expect(told && told.feature === 'queue' && told.why === 'tea' && told.page === 'orders', 'a tea shop is suggested 排队叫号: ' + JSON.stringify(told))
const bid = await page.evaluate(() => Number(localStorage.getItem('branch_id') || 0))
step('a tea shop signs up; its back office works out today\'s suggestion once: 排队叫号, to tell on 全部订单')

// ---- told once on 全部订单 ----
await page.click(tid('nav-orders'))
await page.waitForURL(u => u.pathname === '/merchant/orders')
const bar = page.locator(tid('feature-tip') + '[data-feature="queue"]')
await bar.waitFor()
const said = await bar.innerText()
expect(said.includes('奶茶咖啡店出单快、等取餐的人多：试试排队叫号') && said.includes('看看') && said.includes('不用了'), 'what it says: ' + said)
await shot('gjt-01-orders')
await Promise.all([page.waitForURL(u => u.pathname === '/merchant/features' && u.searchParams.get('f') === 'queue'), bar.locator(tid('feature-tip-look')).click()])
const card = page.locator(tid('feature-on-card') + '[data-feature="queue"]')
await card.waitFor()
await shot('gjt-02-look')
await card.locator('button', { hasText: '取消' }).click()
await card.waitFor({ state: 'detached' })
expect(await page.locator(tid('feature-row') + '[data-feature="queue"][data-on="false"]').count() === 1, 'looked at, not turned on')
step('全部订单 says “奶茶咖啡店出单快、等取餐的人多：试试排队叫号”; 看看 opens its card on 进阶功能 (cancelled: still off)')

// ---- 进阶功能 keeps it; 全部订单 does not say it again ----
const top = page.locator(tid('features-tip') + '[data-feature="queue"]')
await top.waitFor()
expect((await top.innerText()).includes('建议打开：排队叫号'), 'the top of 进阶功能: ' + await top.innerText())
await page.click(tid('nav-orders'))
await page.waitForURL(u => u.pathname === '/merchant/orders')
await page.reload()
await page.locator('.page').first().waitFor()
await page.waitForTimeout(1000)
expect(await page.locator(tid('feature-tip')).count() === 0, '全部订单 says it once')
await page.goto(BASE + '/merchant/features')
await top.waitFor()
// (the page says so at once and sends it after: read the answer only once the server has it)
await Promise.all([page.waitForResponse(x => x.url().endsWith('/features/tip/no') && x.ok()), top.locator(tid('features-tip-no')).click()])
await page.locator(tid('features-tip-gone')).waitFor()
const after = await api('POST', `/merchant/branches/${bid}/features/tip`)
expect(after.status === 200 && after.body.tip === null, 'nothing else today after 不用了: ' + JSON.stringify(after.body))
step('进阶功能 still has it at the top (建议打开：排队叫号), 全部订单 not again after a reload; 不用了 puts it away, nothing else today')

// ---- the common set 员工多了要管 ----
const sets = page.locator(tid('feature-combo'))
await page.locator(tid('feature-combos')).waitFor()
const keys = await sets.evaluateAll(els => els.map(e => e.getAttribute('data-combo')))
expect(keys.includes('staff') && keys.includes('stock') && keys.includes('regulars') && !keys.includes('packs'), 'the sets of a tea shop: ' + keys.join())
await shot('gjt-03-combos')
const staff = page.locator(tid('feature-combo') + '[data-combo="staff"]')
await staff.locator(tid('combo-go')).click()
const sheet = page.locator(tid('combo-card') + '[data-combo="staff"]')
await sheet.waitFor()
const items = await sheet.locator(tid('combo-item')).evaluateAll(els => els.map(e => e.getAttribute('data-feature')))
expect(items.join() === 'training,checklists,rota,requests,attendance,roles', 'the card lists the six: ' + items.join())
expect((await sheet.innerText()).includes('员工多了要管'), 'the card names the set')
await shot('gjt-04-combo-card')
const only = sheet.locator(tid('combo-only'))
const [sent] = await Promise.all([
  page.waitForResponse(r => r.url().endsWith('/features/combos/staff') && r.request().method() === 'POST'),
  (await only.count()) ? only.click() : sheet.locator(tid('combo-send')).click(),
])
expect(sent.ok() && (await sent.json()).skipped.length === 0, 'turned on, none skipped: ' + sent.status())
if (!(await only.count())) await page.goto(BASE + '/merchant/features')
await sheet.waitFor({ state: 'detached' })
for (const k of items) await page.locator(`${tid('feature-row')}[data-feature="${k}"][data-on="true"]`).waitFor()
await staff.locator(tid('combo-on')).waitFor()
const log = await page.locator(tid('features-log')).innerText()
expect(log.includes('常用组合') && log.includes('打开了「培训手册和考试」'), 'the history says 常用组合: ' + log.slice(0, 300))
// each is still its own switch
await page.locator(`${tid('feature-row')}[data-feature="roles"] ${tid('feature-switch')}`).click()
await page.locator(tid('feature-off-card') + '[data-feature="roles"]').waitFor()
await page.locator(tid('feature-off-go')).click()
await page.locator(`${tid('feature-row')}[data-feature="roles"][data-on="false"]`).waitFor()
expect(await staff.locator(tid('combo-go')).count() === 1, 'the set is not all on any more')
await shot('gjt-05-after')
step('员工多了要管 lists its six on one card and turns them on at once (the history says 常用组合); 角色权限 still turns off on its own')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('features_tips: all passed')
})().catch(e => { console.error(e); process.exit(1) })
