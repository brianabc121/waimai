// 堂食下单, 扫码下单 and 外卖下单 are switched one by one (docs/MERCHANT_FEATURES_DESIGN.md §22.2, GJ27, GJ29):
// the Makati store's 进阶功能 page lists them first, in 主要模块. 外卖下单 off: no such page in the menu, no button on the
// orders page, and the page itself says so. 堂食下单 off: the menu has no 堂食下单; a table is opened from 桌台 without
// taking an order there, the guest scans and orders, and the bill is paid at the desk. 扫码下单 off: 桌台 has no code and no
// tablet to pair, a guest who scans is told to ask the staff, and the staff still order. All on again at the end.
// Usage: BASE_URL=http://localhost:8080 node e2e/order_modules.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const tid = (id) => `[data-testid="${id}"]`
const expect = (ok, what) => { if (!ok) throw new Error(what) }

async function open (viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const desk = await open({ width: 1440, height: 900 })
await desk.goto(BASE + '/login')
await desk.fill('input[autocomplete=username]', 'owner1')
await desk.fill('input[type=password]', 'demo1234')
await desk.click('button.primary')
await desk.waitForURL(u => !/\/login$/.test(u.pathname))
const api = (method, path, body) => desk.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'e2e' }, body: body ? JSON.stringify(body) : undefined })
  const out = await r.json().catch(() => null)
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${JSON.stringify(out)}`)
  return out
}, [method, path, body])
const bid = String((await api('GET', '/auth/me')).roles[0].branch_id)
const base = `/merchant/branches/${bid}`
const MODULES = ['dine_orders', 'scan_orders', 'delivery_orders']
// the switch as the 进阶功能 page sends it; the sign-in is read again with the page
const feature = (key, on) => api('POST', `${base}/features/${key}`, { on })
async function go (path) { // another path, read anew: the menu and the switches as they are now
  await desk.goto(BASE + path)
  await desk.reload()
}
// the group 点单 shut or open, its entries
async function posMenu () {
  const group = desk.locator(tid('nav-pos'))
  if (!(await group.count())) return []
  if (await group.getAttribute('aria-expanded') === 'false') await group.click()
  return desk.locator('[data-testid^="nav-pos-"]').evaluateAll(xs => xs.map(x => x.dataset.testid.slice(8)))
}

// ---- 进阶功能: the modules come first ----
await go('/merchant/features')
await desk.locator(tid('feature-row')).first().waitFor()
const first = await desk.locator(tid('feature-row')).evaluateAll(xs => xs.slice(0, 6).map(x => `${x.dataset.feature} ${x.dataset.on}`))
expect(MODULES.every((k, i) => first[i] === `${k} true`), `the modules first, all on: ${first}`)
await desk.screenshot({ path: `${SHOTS}/order-modules-01-page.png` })
step(`进阶功能 lists 主要模块 first: ${first.join(', ')}`)

// ---- 外卖下单 off ----
await feature('delivery_orders', false)
await go('/merchant/orders')
await desk.locator(tid('nav-orders')).first().waitFor()
let menu = await posMenu()
expect(menu.includes('dine') && !menu.includes('delivery'), `点单 without 外卖下单: ${menu}`)
expect(await desk.locator(tid('manual-order-new')).count() === 0, 'no button to take one on the orders page')
await go('/merchant/order/delivery')
await desk.locator(`${tid('feature-off')}[data-feature="delivery_orders"]`).waitFor()
await desk.screenshot({ path: `${SHOTS}/order-modules-02-delivery-off.png` })
await feature('delivery_orders', true)
step('外卖下单 off: not in the menu, no button on the orders page, the page says so; 堂食下单 is still there')

// ---- 堂食下单 off: 桌台 opens and bills, the guest orders by the code ----
await feature('dine_orders', false)
await go('/merchant/tables')
const room = (await api('GET', `${base}/tables`)).tables.find(x => x.active && !x.session && !x.reservation)
expect(room, 'a free table')
const card = desk.locator(`[data-table="${room.name}"]`)
await card.waitFor()
menu = await posMenu()
expect(!menu.includes('dine') && menu.includes('delivery'), `点单 without 堂食下单: ${menu}`)
await desk.screenshot({ path: `${SHOTS}/order-modules-03-tables.png` })
await card.locator('.gear').click()
const link = (await desk.locator('[data-test=table-link]').innerText()).trim()
await desk.click('.sheet-head .btn.link')
await card.click()
await desk.waitForSelector(tid('dd-open'))
expect(await desk.locator(tid('dd-open-order')).count() === 0, 'nothing to open and order with')
await desk.screenshot({ path: `${SHOTS}/order-modules-04-open.png` })
await desk.click(tid('dd-open-only'))
await desk.locator(`${tid(`dd-table-${room.name}`)}:not(.free)`).waitFor()
await desk.click(tid(`dd-table-${room.name}`))
await desk.waitForSelector(tid('dd-scan-side'))
await desk.screenshot({ path: `${SHOTS}/order-modules-05-opened.png` })

const phone = await open({ width: 390, height: 844 })
await phone.goto(link)
await phone.locator('.item:has-text("瓶装水")').waitFor()
await phone.click('.item:has-text("瓶装水") .stepper button.fill')
await phone.click('.dbar .btn.primary')
await phone.click('[data-test=send-batch]')
await phone.waitForSelector('[data-test=sent]')
step(`堂食下单 off: 桌台 opens table ${room.name} without an order, the guest scans and orders`)

await go('/merchant/tables')
await card.click()
await desk.waitForSelector(tid('dd-pay-panel'))
await desk.locator(`${tid('dd-bill-item')}:has-text("瓶装水")`).waitFor()
expect(await desk.locator(`${tid('dd-bill-add')}, ${tid('dd-again')}`).count() === 0, 'nothing to add at the desk')
await desk.screenshot({ path: `${SHOTS}/order-modules-06-bill.png` })
await desk.click(tid('dd-close'))
await desk.waitForSelector(tid('dd-closed'))
await desk.click(tid('dd-done'))
await feature('dine_orders', true)
step('the bill shows what the guest ordered, nothing to add at the desk, and is paid there')

// ---- 扫码下单 off: no codes; the staff order ----
await feature('scan_orders', false)
await phone.goto(link)
await phone.waitForSelector(tid('table-scan-off'))
await phone.screenshot({ path: `${SHOTS}/order-modules-07-scan-off.png` })
await go('/merchant/tables')
await card.locator(tid('table-setup')).click()
await desk.locator('[data-test=edit-table]').waitFor()
expect(await desk.locator('[data-test=table-link], [data-test=pair-tablet]').count() === 0, 'no code to print, no tablet to pair')
await desk.screenshot({ path: `${SHOTS}/order-modules-08-no-code.png` })
await desk.click('.sheet-head .btn.link')
menu = await posMenu()
expect(menu.includes('dine'), `堂食下单 is there: ${menu}`)
await go('/merchant/order/dine')
await desk.click(tid(`dd-table-${room.name}`))
await desk.waitForSelector(tid('dd-open-order'))
step('扫码下单 off: a guest who scans is told to ask the staff; 桌台 has no code and no tablet; the staff still order')

// ---- all on again ----
await feature('scan_orders', true)
await phone.goto(link)
await phone.waitForSelector('[data-test=not-open]')
await go('/merchant/features')
await desk.locator(tid('feature-row')).first().waitFor()
for (const k of MODULES) expect(await desk.locator(`${tid('feature-row')}[data-feature="${k}"]`).getAttribute('data-on') === 'true', `${k} is on again`)
step('on again: the code of a table not open says so, as before')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('order_modules: all good')
})().catch(e => { console.error(e); process.exit(1) })
