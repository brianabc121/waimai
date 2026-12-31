// The customer changes their own order (docs/ORDER_EDIT_DESIGN.md §7, second
// batch middle): before the store accepts it, the unit and the note change at
// once; after, a new address in another delivery area (萨尔塞多村, ₱49 → ₱69)
// is a request with the money shown, which the desk turns down (太远了: the
// customer sees why and keeps the change) and then, sent again, accepts at the
// amount the customer saw. Two changes used, the page sends them to the store.
// Usage: BASE_URL=http://localhost:8080 node e2e/order_edit3.cjs   (needs seed data, OTP_DEV_ECHO=true, GOOGLE_MAPS_API_KEY=stub)
const { chromium } = require('playwright')
const { customerLogin, pinAddress } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')

const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
const pages = []
;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const tid = (id) => `[data-testid=${id}]`
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const amount = (s) => Number(String(s).replace(/[^\d.]/g, ''))

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: Number(process.env.DPR || 1),
    ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  pages.push(page)
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  return page
}
async function login(page, user) {
  await page.goto(BASE + '/login')
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
const shot = (page, name, full = false) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: full })
const priceIs = (page, row, want) => page.waitForFunction(([row, want]) =>
  Number(document.querySelector(row)?.querySelector('.order-amount')?.textContent.replace(/[^\d.]/g, '')) === want, [row, want], { timeout: 15000 })

// ---- the customer orders in 马卡蒂 CBD ----
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
await cust.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await cust.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await cust.click('.bottombar .btn.primary')
await customerLogin(cust, null, { name: '林先生', unit: '8B' })
await cust.waitForSelector('.totals')
await cust.locator('.bottombar .btn.primary').click()
await cust.waitForURL('**/o/**')
await cust.waitForSelector(tid('status'))
const orderNo = (await cust.locator(tid('order-no')).innerText()).trim()
step(`customer placed ${orderNo}`)

// ---- before the store accepts it: the change counts at once ----
await cust.click(tid('act-self-edit'))
await cust.waitForSelector(`${tid('self-edit-mode')}[data-mode=direct]`)
await cust.fill(tid('self-edit-unit'), '10F')
await cust.fill(tid('self-edit-note'), '少冰')
await cust.waitForSelector(`${tid('self-edit-money')}:has-text("配送费 ₱49 不变")`)
await shot(cust, 'order-edit-10-customer-direct')
await cust.click(tid('self-edit-save') + ':not([disabled])')
await cust.waitForSelector(`${tid('self-edit-done')}:has-text("已改好")`)
await cust.waitForSelector(`${tid('order-info')}:has-text("10F")`)
await cust.waitForSelector(`${tid('od-order-note')}:has-text("少冰")`)
step('before the store accepts it: unit 8B → 10F and the note 少冰, at once')

// ---- the desk sees it and accepts the order ----
const desk = await open({ width: 1440, height: 900 })
await login(desk, 'owner1')
await desk.goto(BASE + '/merchant/orders')
// its row by the order itself: the numbers begin again each day, and a run over midnight has yesterday's
// Hippo-3 on the desk too (CI, 2026-12-31)
await desk.waitForSelector(`.ord:has-text("${orderNo}")`)
const orderID = Math.max(...await desk.locator(`.ord:has-text("${orderNo}")`).evaluateAll(l => l.map(e => Number(e.dataset.order))))
const row = `.ord[data-order="${orderID}"]`
await desk.click(row)
await desk.waitForSelector('.detail:has-text("10F")')
const before = amount(await desk.locator(`${row} .order-amount`).innerText())
await desk.click('.detail button:has-text("接单")')
await desk.waitForSelector(tid('oe-open-place'))
// the customer's page asks once the store has the order: wait for it accepted
await desk.waitForSelector(`${row}:has-text("已接单")`)
step(`the desk sees 10F and accepts it (${before})`)

// ---- after: a new address in another area is a request with the money ----
await cust.reload()
await cust.waitForSelector(`${tid('act-self-edit')} ~ small:has-text("还能自己改 1 次")`)
await cust.click(tid('act-self-edit'))
await cust.waitForSelector(`${tid('self-edit-mode')}[data-mode=request]`)
expect(await cust.locator(tid('self-edit-note')).isDisabled(), 'the note waits for the store once it has the order')
await cust.click(tid('self-edit-swap'))
await cust.waitForSelector(tid('address-sheet'))
await cust.click(`${tid('address-sheet')} ${tid('address-new')}`)
await cust.waitForSelector(tid('address-form'))
await pinAddress(cust, '14.5640, 121.0200')
await cust.fill(tid('af-name'), '林先生')
await cust.fill(tid('af-unit'), '3F')
await cust.fill(tid('af-phone'), '9171234567')
await cust.click(tid('af-save'))
await cust.waitForSelector(tid('address-sheet'), { state: 'detached' })
await cust.waitForSelector(`${tid('self-edit-money')}:has-text("远了一点")`)
const line = await cust.locator(tid('self-edit-money')).innerText()
expect(line.includes('49') && line.includes('69') && line.includes(String(before + 20)), `the fee ₱49 → ₱69 and ${before} → ${before + 20}: ${line}`)
expect(!(await cust.locator(tid('self-edit-sheet')).innerText()).includes('萨尔塞多村'), 'the customer never sees the area')
expect((await cust.locator(tid('self-edit-unit')).inputValue()) === '3F', 'the address brings its unit')
await shot(cust, 'order-edit-11-customer-request')
await cust.click(tid('self-edit-save') + ':not([disabled])')
await cust.waitForSelector(`${tid('change-request-card')}:has-text("改地址申请 · 等商家确认")`)
await cust.waitForSelector(`${tid('change-request-card-money')}:has-text("${before + 20}")`)
expect(!(await cust.locator(tid('act-self-edit')).count()), 'one request at a time')
step(`the customer asks for 萨尔塞多村: ₱49 → ₱69, ${before} → ${before + 20}, waiting for the store`)

// ---- the desk turns it down: too far ----
await desk.waitForSelector(`${row} ${tid('change-request-tag')}`, { timeout: 15000 })
await desk.waitForSelector(`${tid('change-request-zone')}:has-text("萨尔塞多村")`)
const asked = await desk.locator(tid('change-request-money')).innerText()
expect(asked.includes('69') && asked.includes(String(before + 20)), `the desk sees the money: ${asked}`)
await shot(desk, 'order-edit-12-desk-request')
await desk.click(tid('change-request-reject'))
await desk.click(tid('change-request-r-far'))
await desk.waitForSelector(`${tid('oe-done')}:has-text("不同意")`)
await desk.waitForSelector(tid('change-request'), { state: 'detached' })
await cust.waitForSelector(`${tid('change-request-ended')}:has-text("太远了")`, { timeout: 15000 })
await cust.waitForSelector(`${tid('act-self-edit')} ~ small:has-text("还能自己改 1 次")`)
step('the desk declines (太远了): the customer sees why and keeps the change')

// ---- another address, then the order's own again: all of it back ----
// (review 4985cb9 F1-1: the other address's name and phone stayed, and went
// with the change)
await cust.click(tid('act-self-edit'))
await cust.waitForSelector(`${tid('self-edit-mode')}[data-mode=request]`)
const phoneWas = (await cust.locator(tid('self-edit-phone')).inputValue()).replace(/\D/g, '')
const nameWas = await cust.locator(tid('self-edit-name')).inputValue()
await cust.fill(tid('self-edit-name'), '林生')
await cust.click(tid('self-edit-swap'))
await cust.click(`${tid('address-row')}:has-text("3F")`)
await cust.waitForSelector(`${tid('self-edit-money')}:has-text("远了一点")`)
expect((await cust.locator(tid('self-edit-phone')).inputValue()).replace(/\D/g, '') === '9171234567' && phoneWas !== '9171234567',
  `the other address brings its phone (was ${phoneWas})`)
expect((await cust.locator(tid('self-edit-name')).inputValue()) === '林先生', 'and its name')
await cust.click(tid('self-edit-swap'))
await cust.click(`${tid('address-row')}:has-text("8B")`)
await cust.waitForSelector(tid('address-sheet'), { state: 'detached' })
await cust.waitForSelector(`${tid('self-edit-money')}:not(:has-text("远了一点"))`)
expect((await cust.locator(tid('self-edit-phone')).inputValue()).replace(/\D/g, '') === phoneWas, 'the order\'s own address: its phone back')
expect((await cust.locator(tid('self-edit-name')).inputValue()) === '林生', 'the name as typed before the other address')
expect((await cust.locator(tid('self-edit-unit')).inputValue()) === '10F', 'and its unit')
await cust.fill(tid('self-edit-name'), nameWas)
expect(await cust.locator(tid('self-edit-save')).isDisabled(), 'nothing left to send')
step('another address and back: the name, phone and unit are the order\'s again, nothing to send')

// ---- sent again, accepted at the amount the customer saw ----
await cust.click(tid('self-edit-swap'))
await cust.click(`${tid('address-row')}:has-text("3F")`)
await cust.waitForSelector(`${tid('self-edit-money')}:has-text("远了一点")`)
await cust.click(tid('self-edit-save') + ':not([disabled])')
await cust.waitForSelector(tid('change-request-card'))
await desk.waitForSelector(tid('change-request'), { timeout: 15000 })
// the page reads the order again before the answer to the tap is here, as on a
// slow connection: the bar is gone by then, and "已同意" is said all the same
const slowAnswer = /\/change-requests\/\d+\/accept$/
await desk.route(slowAnswer, async r => {
  const res = await r.fetch()
  await desk.waitForSelector(tid('change-request'), { state: 'detached' })
  await r.fulfill({ response: res })
})
await desk.click(tid('change-request-accept'))
await desk.waitForSelector(`${tid('oe-done')}:has-text("已同意")`)
await desk.unroute(slowAnswer)
await priceIs(desk, row, before + 20)
await desk.waitForSelector('.detail:has-text("3F")')
step(`the desk accepts: the order goes to 萨尔塞多村 at ${before + 20}`)

await cust.waitForSelector(tid('change-request-card'), { state: 'detached', timeout: 15000 })
await cust.waitForSelector(`${tid('order-info')}:has-text("3F")`)
await cust.waitForSelector(`.totals:has-text("${before + 20}")`)
await cust.waitForSelector(tid('self-edit-limit'))
await shot(cust, 'order-edit-13-customer-limit', true)
step('the customer page has the new address and amount; both changes used, it sends them to the store')

await cust.goto(BASE + '/messages/notices')
await cust.waitForSelector('text=商家同意了你改的订单资料')
await cust.waitForSelector('text=商家没有同意你改订单资料，订单不变')
await cust.waitForSelector(`text=/${orderNo}.*太远了/`)
step('the customer has a message for each answer, with the reason')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('order_edit3 e2e passed')
})().catch(async e => {
  console.error(e)
  // what each page showed when it failed
  for (const [i, p] of pages.entries()) await p.screenshot({ path: `${SHOTS}/order-edit3-fail-${i}.png`, fullPage: true }).catch(() => {})
  process.exit(1)
})
