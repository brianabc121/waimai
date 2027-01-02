// 客户端下单 off (docs/MERCHANT_FEATURES_DESIGN.md §22.4, GJ30): the Makati store turns off 拼单 (it needs 客户端下单)
// and then 客户端下单 on 进阶功能. The store page is to look at: the goods with their prices, no plus, no cart bar, a line that
// says how to order and, on a computer, the store's phone where the cart was; an item opens without an add button. The mall
// does not list the store. The staff take an order at the desk as before. Turned on again, the plus and the store in the
// mall are back.
// Usage: BASE_URL=http://localhost:8080 node e2e/online_orders_off.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { randomUUID } = require('node:crypto')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const tid = (id) => `[data-testid="${id}"]`
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const uniq = String(Date.now()).slice(-7)

// Legazpi Village, Makati: the store delivers there
const HERE = { geolocation: { latitude: 14.5547, longitude: 121.0244 }, permissions: ['geolocation'] }
async function open (viewport, more = {}) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1', ...more })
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
const api = (method, path, body, headers = {}) => desk.evaluate(async ([method, path, body, headers]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'e2e', ...headers },
    body: body ? JSON.stringify(body) : undefined })
  const out = await r.json().catch(() => null)
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${JSON.stringify(out)}`)
  return out
}, [method, path, body, headers])
const bid = String((await api('GET', '/auth/me')).roles[0].branch_id)
const base = `/merchant/branches/${bid}`
const WATER = '.item:has-text("瓶装水")'
const inMall = async page => {
  await page.goto(BASE + '/')
  await page.waitForSelector(`${tid('mall-stores')} [data-slug="tea"]`) // another store that delivers here
  return await page.locator('[data-slug="makati"]').count() > 0
}
const row = key => desk.locator(`${tid('feature-row')}[data-feature="${key}"]`)
const phone = await open({ width: 390, height: 844 }, HERE)

// ---- on: customers order here, and the mall has the store ----
expect(await inMall(phone), 'the store is in the mall with 客户端下单 on')
await phone.goto(BASE + '/s/makati')
await phone.locator(`${WATER} .stepper button.fill`).first().waitFor()

// ---- turned off on 进阶功能: 拼单 (F24) first, which needs it (GJ23) ----
const runs = (await api('GET', `${base}/features`)).features.find(f => f.key === 'group_runs').on
await desk.goto(BASE + '/merchant/features')
await row('online_orders').locator(tid('feature-switch')).click()
const card = desk.locator(`${tid('feature-off-card')}[data-feature="online_orders"]`)
if (runs) {
  await card.locator(tid('feature-needed')).waitFor()
  expect(await card.locator(tid('feature-off-go')).count() === 0 || await card.locator(tid('feature-off-go')).isDisabled(), '客户端下单 stays on while 拼单 needs it')
  await api('POST', `${base}/features/group_runs`, { on: false })
  await desk.reload()
  await row('online_orders').locator(tid('feature-switch')).click()
}
await card.locator(tid('feature-off-go')).click()
await desk.locator(`${tid('feature-row')}[data-feature="online_orders"][data-on="false"]`).waitFor()
await desk.screenshot({ path: `${SHOTS}/online-off-01-features.png` })
step(`客户端下单 turned off on 进阶功能${runs ? ', after 拼单 which needs it' : ''}`)

// ---- the store page is to look at ----
await phone.goto(BASE + '/s/makati')
await phone.reload()
await phone.locator(WATER).first().waitFor()
await phone.locator(tid('look-only')).waitFor()
expect(/₱/.test(await phone.locator(WATER).first().innerText()), 'the goods keep their prices')
// (the card beside the goods is there for a computer only)
expect(await phone.locator('.stepper, [data-testid=choose], .cartbar, [data-hm=cart]:visible').count() === 0, 'no plus, no choose, no cart bar')
await phone.screenshot({ path: `${SHOTS}/online-off-02-phone.png` })
await phone.locator(`${WATER}`).first().click()
await phone.locator(tid('dish-look-only')).waitFor()
await phone.screenshot({ path: `${SHOTS}/online-off-03-item.png` })
const pc = await open({ width: 1440, height: 900 }, HERE)
await pc.goto(BASE + '/s/makati')
await pc.locator(tid('side-look-only')).waitFor()
expect(await pc.locator(`${tid('side-look-only')} a[href^="tel:"]`).count() === 1, 'the phone where the cart was')
await pc.screenshot({ path: `${SHOTS}/online-off-04-pc.png` })
step('the store page shows the goods and prices, no plus and no cart, and says to order with the staff; the phone on a computer')
expect(!(await inMall(phone)), 'the mall does not list the store')
step('the mall does not list the store')

// (and 设置 → 商城展示 says why)
await desk.goto(BASE + '/merchant/settings')
await desk.reload()
await desk.locator(tid('mall-listing-online')).waitFor()
await desk.locator(tid('mall-listing')).scrollIntoViewIfNeeded()
await desk.screenshot({ path: `${SHOTS}/online-off-05-settings.png` })

// ---- the staff still take an order ----
const menu = await api('GET', `${base}/menu`)
const item = menu.categories.flatMap(c => c.items).find(i => /瓶装水/.test(i.name))
const o = (await api('POST', `${base}/staff-orders`, {
  member: { phone: `+63917${uniq}4`.slice(0, 13), source: 'wechat', name: 'E2E 客户端下单关着' },
  service_type: 'pickup', accept: true, items: [{ item_id: item.id, qty: 1 }] }, { 'Idempotency-Key': randomUUID() })).order
expect(o.acceptance_status === 'accepted' && o.payment_status === 'unpaid', `the staff take an order: ${o.acceptance_status}`)
step('the staff take an order at the desk as before')

// ---- on again ----
await api('POST', `${base}/features/online_orders`, { on: true })
if (runs) await api('POST', `${base}/features/group_runs`, { on: true })
await phone.goto(BASE + '/s/makati')
await phone.reload()
await phone.locator(`${WATER} .stepper button.fill`).first().click()
await phone.locator('.cartbar').waitFor()
expect(await phone.locator(tid('look-only')).count() === 0, 'nothing says to look only')
expect(await inMall(phone), 'the mall has the store again')
step('on again: the plus, the cart and the store in the mall are back')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('online_orders_off: all good')
})().catch(e => { console.error(e); process.exit(1) })
