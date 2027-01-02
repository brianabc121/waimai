// 进阶功能 in a real browser (docs/MERCHANT_FEATURES_DESIGN.md §3–§9, §21):
// a store that signs up itself starts on the basics, its side menu has the
// basic pages and 「＋ 进阶功能 0/n」 at the bottom; a page of a feature that
// is off says so and leads to its switch, lit up; the server refuses what the
// page would write (403 FEATURE_OFF). Turning 库存 on: its card, the menu
// grows 库存 with 新 until its page is opened, the writes go through; turning
// it off hides it again and the history says both. A feature that needs
// another (发卡片 needs 会员列表) turns that one on too, and the one needed
// cannot be turned off while the other is on. 班次 has no switch of its own
// in the settings any more: on, its card sets the times; off, it hides.
// Usage: BASE_URL=http://localhost:8080 node e2e/features.cjs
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
await page.fill(tid('su-store'), '阿芳奶茶 ' + local.slice(-4))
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

// ---- the basics: the menu has no page of a feature ----
const feats = (await api('GET', base + '/features')).body
// (what a new store starts with: the switches that only put away what every store had before, GJ28; and 让 TA 帮忙付款,
// which a store that sells goods has from the start, nothing of it seen before a payment code is up: docs/PAY_FOR_ME_DESIGN.md Q11)
const START = ['dine_orders', 'scan_orders', 'delivery_orders', 'online_orders', 'own_riders', 'staff', 'pay_ask']
const on = feats.features.filter(f => f.on).map(f => f.key)
expect(on.join() === START.join() && feats.on === START.length && feats.total > 20, `a new store has every other feature off: ${on}`)
await page.locator(tid('nav-features-n'), { hasText: `${START.length}/${feats.total}` }).waitFor()
for (const n of ['orders', 'settings', 'staff-row']) expect(await page.locator(tid('nav-' + n)).count() >= 1, `the basic menu has nav-${n}`)
for (const n of ['stock', 'training', 'checklists', 'dispatch', 'queue', 'members', 'card-sends', 'riders', 'deco', 'stats', 'progress', 'open-api',
  'marketing', 'topup', 'credit', 'tg', 'requests', 'shifts', 'shift'])
  expect(await page.locator(tid('nav-' + n)).count() === 0, `nav-${n} waits for its feature`)
await shot('feat-01-basic-menu')
step(`a store that signed up itself starts on the basics: the side menu has no page of a feature and ends with 进阶功能 ${START.length}/${feats.total}`)

// ---- a page of a feature that is off, and the server ----
await page.goto(BASE + '/merchant/stock')
await page.locator(tid('feature-off') + '[data-feature=stock]').waitFor()
expect((await page.locator(tid('feature-off')).innerText()).includes('库存'), 'the bar names the feature')
const item = { class: 'raw', name: '抹茶粉 ' + local.slice(-4), unit: 'g' }
let r = await api('POST', base + '/stock/items', item)
expect(r.status === 403 && r.body.error?.code === 'FEATURE_OFF' && r.body.error?.details?.feature === 'stock', 'a write of a feature that is off: 403 FEATURE_OFF ' + JSON.stringify(r))
expect((await api('GET', base + '/stock')).status === 200, 'reading it is fine (the data stays)')
await page.click(tid('feature-off-open'))
await page.waitForURL(u => u.pathname === '/merchant/features' && u.searchParams.get('f') === 'stock')
await page.locator(tid('feature-row') + '[data-feature=stock].lit').waitFor()
await page.locator('[data-help=feat-lit]').waitFor()
await shot('feat-02-lit')
step('a page of a feature that is off says so and leads to its switch, lit up; the server refuses its writes with FEATURE_OFF and still reads')

// ---- turning 库存 on ----
const row = k => page.locator(tid('feature-row') + `[data-feature=${k}]`)
await row('stock').locator(tid('feature-switch')).click()
const onCard = page.locator(tid('feature-on-card') + '[data-feature=stock]')
await onCard.waitFor()
expect((await onCard.innerText()).includes('员工会看到'), 'the card says what staff see')
await shot('feat-03-on-card')
await onCard.locator(tid('feature-on-only')).click()
await onCard.waitFor({ state: 'detached' })
await page.locator(tid('feature-row') + '[data-feature=stock][data-on=true]').waitFor()
await page.locator(tid('nav-features-n'), { hasText: `${START.length + 1}/${feats.total}` }).waitFor()
await page.locator(tid('nav-stock') + ' .navnew').waitFor()
r = await api('POST', base + '/stock/items', item)
expect(r.status === 200, 'once on, the write goes through: ' + JSON.stringify(r))
// (the group of a page that is new opens by itself)
if (await page.locator(tid('nav-stock')).getAttribute('aria-expanded') !== 'true') await page.click(tid('nav-stock'))
await page.click(tid('nav-stock-home'))
await page.waitForURL(u => u.pathname === '/merchant/stock')
expect(await page.locator(tid('feature-off')).count() === 0, 'the page is itself again')
await page.locator(tid('nav-stock') + ' .navnew').waitFor({ state: 'detached' })
step('turning 库存 on: its card says what appears and what staff see, the menu grows 库存 with 新 till its page is opened, and the write goes through')

// ---- turning it off ----
await page.click(tid('nav-features'))
await page.waitForURL(u => u.pathname === '/merchant/features')
await row('stock').locator(tid('feature-switch')).click()
const offCard = page.locator(tid('feature-off-card') + '[data-feature=stock]')
await offCard.locator(tid('feature-off-go')).click()
await offCard.waitFor({ state: 'detached' })
await page.locator(tid('feature-row') + '[data-feature=stock][data-on=false]').waitFor()
await page.locator(tid('nav-stock')).waitFor({ state: 'detached' })
const log = page.locator(tid('features-log') + ' li')
await page.waitForFunction(n => document.querySelectorAll('[data-testid=features-log] li').length === n, START.length + 2)
expect((await log.nth(0).innerText()).includes('关掉了「库存」') && (await log.nth(1).innerText()).includes('打开了「库存」'), 'the history, newest first')
r = await api('GET', base + '/stock')
expect(r.status === 200 && JSON.stringify(r.body).includes(item.name), 'what was made stays while it is off')
step('turning it off hides it from the menu again and keeps its data; the history says both, newest first')

// ---- one that needs another ----
await row('card_sends').locator(tid('feature-switch')).click()
const cs = page.locator(tid('feature-on-card') + '[data-feature=card_sends]')
expect((await cs.locator(tid('feature-also-on')).innerText()).includes('会员'), 'the card says 会员列表 turns on too')
await cs.locator(tid('feature-on-go')).click()
await cs.waitFor({ state: 'detached' })
await page.locator(tid('feature-row') + '[data-feature=members][data-on=true]').waitFor()
await page.locator(tid('feature-row') + '[data-feature=card_sends][data-on=true]').waitFor()
await page.locator(tid('nav-members')).waitFor()
await row('members').locator(tid('feature-switch')).click()
const mc = page.locator(tid('feature-off-card') + '[data-feature=members]')
await mc.locator(tid('feature-needed')).waitFor()
expect(await mc.locator(tid('feature-off-go')).count() === 0, 'no turning off what another needs')
await shot('feat-04-needed')
await mc.locator('button', { hasText: '取消' }).click()
r = await api('POST', base + '/features/members', { on: false })
expect(r.status === 409 && r.body.error?.code === 'FEATURE_NEEDED', 'the server says so too: ' + JSON.stringify(r))
step('发卡片 turns 会员列表 on with it, and 会员列表 cannot be turned off while 发卡片 needs it (409 FEATURE_NEEDED)')

// ---- 设个优惠 on the opening guide turns 优惠活动和券 on (F42) ----
r = await api('POST', base + '/promotions', { name: '满100减10', kind: 'amount_off', threshold: 10000, value: 1000, applies_pickup: true, applies_delivery: true })
expect(r.status === 403 && r.body.error?.details?.feature === 'promos', 'no offer while it is off: ' + JSON.stringify(r))
await page.goto(BASE + '/merchant/start')
await page.click(tid('start-on-promo'))
await page.waitForURL(u => u.pathname === '/merchant/promos')
await page.locator(tid('nav-promos')).waitFor()
expect(await page.locator(tid('feature-off')).count() === 0, 'its page is itself')
r = await api('POST', base + '/promotions', { name: '满100减10', kind: 'amount_off', threshold: 10000, value: 1000, applies_pickup: true, applies_delivery: true })
expect(r.status === 200, 'once on, an offer is made: ' + JSON.stringify(r))
r = await api('POST', base + '/promotions/' + r.body.id + '/status', { status: 'active' })
expect(r.status === 200, 'and started: ' + JSON.stringify(r))
r = await api('POST', base + '/features/promos', { on: false })
expect(r.status === 409 && r.body.error?.code === 'FEATURE_IN_USE' && JSON.stringify(r.body).includes('promos_active'), 'not off while the offer runs: ' + JSON.stringify(r))
await page.click(tid('nav-features'))
await row('promos').locator(tid('feature-switch')).click()
const pc = page.locator(tid('feature-off-card') + '[data-feature=promos]')
const running = pc.locator(tid('feature-block') + '[data-kind=promos_active]')
await running.waitFor()
expect((await running.innerText()).includes('满100减10') && await pc.locator(tid('feature-off-go')).count() === 0, 'the card names the offer still running and does not turn it off')
await shot('feat-05-promo-running')
step('设个优惠 on the opening guide turns 优惠活动和券 on and goes to its page; with an offer running it cannot be turned off (409 FEATURE_IN_USE), and the card names the offer')

// ---- 退款和找零存店铺余额 (F20): the pay settings say it; its one switch is on the features page ----
await page.goto(BASE + '/merchant/settings#set-pay')
const change = page.locator(`${tid('pay-set-change')}, ${tid('pay-set-change-none')}`)
await change.first().waitFor()
if (await page.locator(tid('pay-set-change')).count()) {
  expect(await page.locator(tid('pay-set-change')).getAttribute('data-on') === 'false', 'keeping change as a balance starts off')
  await page.click(tid('pay-set-change-feature'))
  await page.waitForURL(u => u.pathname === '/merchant/features' && u.searchParams.get('f') === 'store_credit')
}
r = await api('PUT', base + '/pay-settings', { cash: true, card: true, off: [], reasons: [], cash_rounding: true, change_credit: true })
expect(r.status === 200 && r.body.change_credit === false, 'the pay settings no longer switch it: ' + JSON.stringify(r.body))
r = await api('POST', base + '/features/store_credit', { on: true })
expect(r.status === 200, 'its switch: ' + JSON.stringify(r))
r = await api('GET', base + '/pay-options')
expect(r.body.change_credit === true, 'on: ' + JSON.stringify(r.body))
step('退款和找零存店铺余额 starts off; the pay settings only say so and lead to its switch, which turns it on')

// ---- 班次和交班点钞 (F14): its switch is the features page's; the settings card sets the times ----
expect(await page.locator(tid('work-shifts')).count() === 0, 'the settings have no 班次 while it is off')
const two = { shifts: [{ name: '早班', start: '09:00', end: '21:00' }, { name: '晚班', start: '21:00', end: '09:00' }] }
r = await api('PUT', base + '/work-shifts', two)
expect(r.status === 403 && r.body.error?.details?.feature === 'work_shifts', 'no times while it is off: ' + JSON.stringify(r))
r = await api('POST', base + '/features/work_shifts', { on: true })
expect(r.status === 200, 'its switch: ' + JSON.stringify(r))
await page.goto(BASE + '/merchant/settings#set-shifts')
const wsCard = page.locator(tid('work-shifts'))
await wsCard.locator(tid('ws-first')).waitFor()
await wsCard.locator(tid('ws-preset-2')).click()
await wsCard.locator(tid('ws-save')).click()
await page.click(tid('ws-confirm-save'))
await wsCard.locator('.banner.ok').waitFor()
await page.locator(tid('nav-shift')).waitFor()
await shot('feat-06-shifts')
// off on its page: nothing counted, so nothing is half done
await page.click(tid('nav-features'))
await page.waitForURL(u => u.pathname === '/merchant/features')
await row('work_shifts').locator(tid('feature-switch')).click()
const wsOff = page.locator(tid('feature-off-card') + '[data-feature=work_shifts]')
expect(await wsOff.locator(tid('feature-block')).count() === 0, 'nothing in use')
await wsOff.locator(tid('feature-off-go')).click()
await wsOff.waitFor({ state: 'detached' })
await page.locator(tid('nav-shift')).waitFor({ state: 'detached' })
await page.click(tid('nav-settings'))
await change.first().waitFor()
expect(await page.locator(tid('work-shifts')).count() === 0, 'off: the card hides at once')
step('班次 starts off with no card in the settings; turned on, the card sets the times and the bar shows the shift; turned off, both hide')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('features: all passed')
})().catch(e => { console.error(e); process.exit(1) })
