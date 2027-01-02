// 员工 off (docs/MERCHANT_FEATURES_DESIGN.md §22.5, GJ31): a new store that signs up has 员工 on with 配送, which needs it.
// Its owner adds a cashier, who keeps 员工 from being turned off; once disabled and 配送 off, it goes off: no 员工 in the
// menu, the page says so, and 设置 has 我的账号 instead, where the owner changes their own name and password. Turned on
// again, the 员工 page is back with the cashier, who is let in again.
// Usage: BASE_URL=http://localhost:8080 node e2e/staff_off.cjs   (needs seed data and OTP_DEV_ECHO=true)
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
const tid = id => `[data-testid=${id}]`
const step = s => console.log('✓ ' + s)
const shot = name => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const local = '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')

// ---- a store of its own: the three screens of the sign-up ----
await page.goto(BASE + '/signup')
await page.waitForSelector(tid('signup') + '[data-step="1"]')
await page.fill(tid('su-phone'), '+63' + local)
await page.locator(tid('su-phone')).blur()
await page.click(tid('su-send'))
await page.waitForSelector(tid('su-sent'))
await page.fill(tid('su-password'), 'password1')
await page.fill(tid('su-name'), '阿芳')
await page.check(tid('su-agree'))
await page.click(tid('su-next'))
await page.waitForSelector(tid('signup') + '[data-step="2"]')
await page.fill(tid('su-store'), '阿芳小馆 ' + local.slice(-4))
await page.click(tid('su-type-quick'))
await page.click(tid('su-next'))
await page.waitForSelector(tid('signup') + '[data-step="3"]')
await page.click(tid('su-place'))
await page.waitForSelector(tid('picker'))
await page.click(tid('pin-confirm') + ':not([disabled])')
await page.waitForSelector(tid('picker'), { state: 'detached' })
// a sign-up sent within 3 seconds of opening the page is a robot's
await page.waitForTimeout(3000)
await page.click(tid('su-create'))
await page.waitForURL(u => u.pathname === '/merchant/start')
const bid = await page.evaluate(() => Number(localStorage.getItem('branch_id') || 0))
expect(bid > 0, 'the store is chosen')
const api = (method, path, body) => page.evaluate(async ([m, u, b]) => {
  const r = await fetch('/api/v1' + u, { method: m, headers: { 'X-Requested-With': 'e2e', 'X-Session': 'staff', 'Content-Type': 'application/json' }, body: b ? JSON.stringify(b) : undefined })
  return { status: r.status, body: await r.json().catch(() => ({})) }
}, [method, path, body])
const base = `/merchant/branches/${bid}`

const row = key => page.locator(tid('feature-row') + `[data-feature=${key}]`)
const cardOf = key => page.locator(tid('feature-off-card') + `[data-feature=${key}]`)
const shut = async key => {
  await row(key).locator(tid('feature-switch')).click()
  await cardOf(key).locator(tid('feature-off-go')).click()
  await cardOf(key).waitFor({ state: 'detached' })
  await row(key).and(page.locator('[data-on=false]')).waitFor()
}

// ---- 员工 is on; the owner adds a cashier ----
const login = 'mei' + local.slice(-6)
let r = await api('POST', base + '/staff', { username: login, password: 'password1', display_name: '小美', role: 'cashier', posts: [] })
expect(r.status === 200, 'the cashier: ' + JSON.stringify(r))
await page.goto(BASE + '/merchant/features')
await row('staff').and(page.locator('[data-on=true]')).waitFor()
expect(await page.locator(tid('nav-staff-row')).count() >= 1, 'the menu has 员工')

// ---- what keeps it on: 配送 needs it, then the cashier still signs in ----
await row('staff').locator(tid('feature-switch')).click()
expect((await cardOf('staff').locator(tid('feature-needed')).innerText()).includes('配送'), 'the card names 配送')
expect(await cardOf('staff').locator(tid('feature-off-go')).count() === 0, 'no turning off what 配送 needs')
await cardOf('staff').locator('.sheet-foot .btn').first().click()
await cardOf('staff').waitFor({ state: 'detached' })
await shut('own_riders')
await row('staff').locator(tid('feature-switch')).click()
const block = cardOf('staff').locator(tid('feature-block') + '[data-kind=staff_active]')
expect((await block.innerText()).includes('小美'), 'the card names who still signs in: ' + await block.innerText())
await shot('staff-01-block')
await block.locator(tid('feature-block-go')).click()
await page.waitForURL(u => u.pathname === '/merchant/staff')
step('员工 waits for 配送, which needs it, then for the cashier who still signs in, and leads to the 员工 page')

// ---- the cashier disabled, 员工 goes off ----
await page.locator(`tr[data-staff=${login}] [data-help=staff-edit]`).click()
await page.click(tid('staff-toggle'))
await page.waitForSelector(tid('staff-form'), { state: 'detached' })
await page.goto(BASE + '/merchant/features')
await shut('staff')
await page.locator(tid('nav-staff-row')).waitFor({ state: 'detached' })
await page.goto(BASE + '/merchant/staff')
await page.locator(tid('feature-off') + '[data-feature=staff]').waitFor()
r = await api('POST', base + '/staff', { username: login + 'b', password: 'password1', display_name: '小丽', role: 'cashier', posts: [] })
expect(r.status === 403 && r.body.error?.code === 'FEATURE_OFF', 'nobody is added: ' + JSON.stringify(r))
await shot('staff-02-page-off')
step('the cashier disabled, 员工 goes off: no 员工 in the menu, its page says so, the server adds nobody')

// ---- 我的账号 on 设置 ----
await page.goto(BASE + '/merchant/settings')
const mine = page.locator(tid('my-account'))
await mine.locator('[name=display_name]').waitFor()
await mine.scrollIntoViewIfNeeded()
expect(await mine.locator('[name=display_name]').inputValue() === '阿芳', 'the card has the owner')
await mine.locator('[name=display_name]').fill('阿芳姐')
await page.click(tid('my-account-save'))
await page.waitForSelector(tid('my-account-done'))
await mine.locator('[name=current_password]').fill('wrong-one')
await mine.locator('[name=new_password]').fill('password2')
await page.click(tid('my-pw-save'))
await page.waitForSelector(tid('my-account-error'))
await mine.locator('[name=current_password]').fill('password1')
await page.click(tid('my-pw-save'))
await page.waitForSelector(tid('my-account-done'))
await shot('staff-03-my-account')
await page.setViewportSize({ width: 390, height: 844 })
await mine.scrollIntoViewIfNeeded()
expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), 'the phone page is not wider than the phone')
await shot('staff-04-my-account-phone')
await page.setViewportSize({ width: 1280, height: 900 })
r = await api('GET', base + '/staff')
expect(r.body.staff.some(m => m.role === 'owner' && m.display_name === '阿芳姐'), 'the new name is kept')
step('the owner changes their own name and password on 设置 → 我的账号; a wrong current password is refused')

// ---- on again ----
await page.goto(BASE + '/merchant/features')
await row('staff').locator(tid('feature-switch')).click()
const onCard = page.locator(tid('feature-on-card') + '[data-feature=staff]')
await onCard.locator(tid('feature-on-go')).click()
await onCard.waitFor({ state: 'detached' })
await page.goto(BASE + '/merchant/staff')
await page.locator(`tr[data-staff=${login}] [data-help=staff-edit]`).click()
await page.click(tid('staff-toggle'))
await page.waitForSelector(tid('staff-form'), { state: 'detached' })
r = await api('GET', base + '/staff')
expect(r.body.staff.some(m => m.username === login && m.active), 'the cashier is let in again')
await page.goto(BASE + '/merchant/settings')
await page.waitForSelector(tid('set-basic') + ', #set-basic, .ox-panel')
expect(await page.locator(tid('my-account')).count() === 0, '我的账号 is on the 员工 page again')
step('turned on again, the 员工 page is back with the cashier, who is let in again')

if (errors.length) throw new Error(errors.join('\n'))
await browser.close()
console.log('PASS staff_off')
})().catch(e => { console.error(e); process.exit(1) })
