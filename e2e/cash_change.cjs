// A discount after the rider set off, and the amount checked at the door
// (docs/CASH_CHANGE_DESIGN.md §4, batch 1): a customer orders for cash on
// delivery; once the rider is at the door, the desk opens 改结账优惠, which
// now says the rider set off, wants a reason and shows, from the server, what
// is left to take at the door before and after. Saved, the order is marked
// 金额已改, the rider's page says the new amount and why, and the rider taps
// 知道了. A delivery sent with the old amount (a page not refreshed) is
// refused and nothing is recorded; the new amount is collected.
// Usage: BASE_URL=http://localhost:8080 node e2e/cash_change.cjs   (needs seed data, OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin, deskOrderId, checkTicket } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const tid = (id) => `[data-testid=${id}]`
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const H = { 'X-Requested-With': 'waimai-web', 'X-Session': 'staff' }
const amount = (s) => Number(String(s).replace(/[^\d.]/g, ''))
// every amount written in a text, in order ("₱399.00 ₱364.00" → [399, 364])
const amounts = (s) => (String(s).match(/\d[\d,]*(\.\d+)?/g) ?? []).map(x => Number(x.replace(/,/g, '')))
const cents = (v) => Math.round(v * 100)

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: Number(process.env.DPR || 1),
    ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  return page
}
async function login(page, user, next = '') {
  await page.goto(BASE + '/login' + next)
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
const shot = (page, name, full = false) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: full })

// ---- the customer orders, cash on delivery ----
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
await cust.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await cust.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await cust.click('.bottombar .btn.primary')
await customerLogin(cust, null, { name: '许小姐', unit: '12C' })
await cust.waitForSelector('.totals')
await cust.locator('.bottombar .btn.primary').click()
await cust.waitForURL('**/o/**')
await cust.waitForSelector(tid('status'))
const orderNo = (await cust.locator(tid('order-no')).innerText()).trim()
const token = new URL(cust.url()).pathname.split('/').pop()
const mine = await cust.evaluate(async (tk) => (await fetch('/api/v1/customer/orders/' + tk)).json(), token)
step(`customer placed ${orderNo}`)

// ---- the desk takes it; made and packed (the kitchen's own steps); rider1 takes it ----
const desk = await open({ width: 1440, height: 900 })
await login(desk, 'owner1')
const orderId = await deskOrderId(desk, BASE, mine)
await desk.goto(BASE + '/merchant/orders')
await desk.click(`.ord:has-text("${orderNo}")`)
await desk.click('.detail button:has-text("接单")')
await desk.locator(tid('adj-edit')).waitFor({ state: 'attached' }) // under 更多 in the order's window
const before = amount(await desk.locator(`.ord:has-text("${orderNo}") .order-amount`).innerText())
const order = await (await desk.request.get(`${BASE}/api/v1/merchant/orders/${orderId}`, { headers: H })).json()
for (const it of order.items) {
  const r = await desk.request.post(`${BASE}/api/v1/kitchen/items/${it.id}/ready`, { headers: H, data: {} })
  expect(r.ok(), `item ready: ${r.status()} ${await r.text()}`)
}
const packed = await desk.request.post(`${BASE}/api/v1/kitchen/orders/${orderId}/pack`, { headers: H,
  data: { bags: 1, manifest_version: order.manifest_version } })
expect(packed.ok(), `packed: ${packed.status()} ${await packed.text()}`)
await desk.selectOption('.detail select', await desk.locator('.detail select option[data-rider=rider1]').getAttribute('value'))
const rider = await open({ width: 390, height: 844 })
await login(rider, 'rider1', '?next=/work')
await rider.waitForURL('**/work**')
const card = rider.locator(`[data-delivery="${orderNo}"]`)
await card.waitFor()
await card.locator('[data-act=open]').click()
await checkTicket(rider, order.order_no)   // the ticket's last 3 digits (docs/HANDOFF_CHECK_DESIGN.md)
await rider.click('[data-act=pickup]')
await rider.click('[data-act=arrive]')
await rider.waitForSelector('[data-act=deliver]')
expect(amounts(await rider.locator('[data-act=deliver]').innerText()).includes(before), `the rider collects ${before}`)
step(`rider1 set off and is at the door to collect ₱${before}`)

// ---- the desk gives 10% off on the way: a reason, and the door before and after ----
// the rider's 到达 changed the order: the sheet is opened on the order as it is now, or it is
// saved against the order as it was and refused (VERSION_CONFLICT)
await desk.locator('.detail', { hasText: '骑手已到达' }).waitFor()
await desk.click(tid('detail-more'))
await desk.click(tid('adj-edit'))
await desk.waitForSelector(tid('adj-departed'))
expect((await desk.locator(tid('adj-departed')).innerText()).includes('已出发'), 'the sheet says the rider set off')
await desk.locator(tid('adj-pct')).nth(1).click() // 9 折
await desk.waitForSelector(`${tid('adj-collect')} s`)
const door = amounts(await desk.locator(tid('adj-collect')).innerText())
const after = door[1]
expect(door[0] === before && after > 0 && after < before, `at the door ₱${before} → less: ${door}`)
await desk.waitForSelector(tid('adj-more-change'))
expect(await desk.locator(tid('adj-apply')).isDisabled(), 'on the way a discount wants a reason')
await desk.click(`${tid('adj-reason')}:has-text("上得慢")`)
await desk.waitForSelector(tid('adj-apply') + ':not([disabled])') // a reason picked: it can be saved
expect(await desk.locator(tid('adj-clear')).count() === 0, 'on the way the discount cannot be taken away')
await shot(desk, 'cash-change-01-sheet')
await desk.click(tid('adj-apply'))
await desk.waitForSelector(tid('adj-sheet'), { state: 'detached' })
await desk.waitForFunction(([no, want]) => [...document.querySelectorAll('.ord')].some(e => e.textContent.includes(no) &&
  Number(e.querySelector('.order-amount')?.textContent.replace(/[^\d.]/g, '')) === want), [orderNo, after])
await desk.waitForSelector(`.ord:has-text("${orderNo}") ${tid('amount-changed-tag')}`)
const line = await desk.locator(tid('amount-changed')).innerText()
expect(amounts(line).includes(before) && amounts(line).includes(after), `the order says ₱${before} → ₱${after}: ${line}`)
await desk.click(tid('oe-open-place'))   // the change log is the popup's second tab
await desk.click(tid('oe-tab-log'))
await desk.waitForSelector(tid('change-amount'))
const logged = await desk.locator(tid('change-amount')).first().innerText()
expect(amounts(logged).includes(before) && amounts(logged).includes(after), `the change log: ${logged}`)
await shot(desk, 'cash-change-03-log', true)
await desk.click(tid('oe-close'))
step(`10% off on the way: ₱${before} → ₱${after} at the door, the order marked 金额已改 with a line in its change log`)

// ---- the rider is told and collects the new amount ----
await rider.waitForSelector(tid('rider-amount-changed'), { timeout: 15000 })
const told = await rider.locator(tid('rider-amount-changed')).innerText()
expect(amounts(told).includes(before) && amounts(told).includes(after) && told.includes('上得慢'), `the rider's page: ${told}`)
await rider.waitForFunction((want) => {
  const b = document.querySelector('[data-act=deliver]')
  return !!b && (b.textContent.match(/\d[\d,]*(\.\d+)?/g) ?? []).map(x => Number(x.replace(/,/g, ''))).includes(want)
}, after)
await shot(rider, 'cash-change-02-rider')
await rider.click(tid('rider-changes-ok'))
await rider.waitForSelector(tid('rider-changes-seen'))
step('the rider sees what to collect now and why, and taps 知道了')

// a page still showing the old amount is refused at the door, nothing recorded
const onWay = await (await desk.request.get(`${BASE}/api/v1/merchant/orders/${orderId}`, { headers: H })).json()
const stale = await rider.request.post(`${BASE}/api/v1/rider/tasks/${onWay.delivery.id}/deliver`, { headers: H,
  data: { collected_amount: cents(before), expect_due: cents(before) } })
expect(stale.status() === 409, `the old amount: ${stale.status()}`)
const err = (await stale.json()).error
expect(err.code === 'AMOUNT_CHANGED' && err.details.due === cents(after), `refused with the new amount: ${JSON.stringify(err)}`)
const still = await (await desk.request.get(`${BASE}/api/v1/merchant/orders/${orderId}`, { headers: H })).json()
expect(still.payment_status === 'unpaid' && !still.cash, `nothing recorded: ${still.payment_status}`)
step('a delivery with the old amount is refused (AMOUNT_CHANGED), nothing recorded')

await rider.click('[data-act=deliver]')
await rider.waitForSelector(`[data-act=deliver], ${tid('task-error')}`, { state: 'detached' })
let done
for (let i = 0; i < 20; i++) {
  done = await (await desk.request.get(`${BASE}/api/v1/merchant/orders/${orderId}`, { headers: H })).json()
  if (done.fulfillment_status === 'delivered') break
  await rider.waitForTimeout(500)
}
expect(done.fulfillment_status === 'delivered' && done.payment_status === 'paid' && done.cash?.amount_collected === cents(after),
  `delivered, ₱${after} collected: ${done.fulfillment_status} ${done.payment_status} ${JSON.stringify(done.cash)}`)
step(`delivered, ₱${after} collected`)

// ---- delivered: each card's corner says 改动记录, the popup opens on it with 改资料 locked (docs/ORDER_EDIT_POPUP_DESIGN.md Q6) ----
await desk.reload()
await desk.click('.seg.light button:has-text("历史")')
await desk.click(`.ord:has-text("${orderNo}")`)
await desk.waitForSelector(tid('oe-log-contact'))
expect(!(await desk.locator(tid('oe-open-place')).count()), 'no 修改 once delivered')
await desk.click(tid('oe-log-place'))
await desk.waitForSelector(`${tid('oe-tab-log')}[aria-selected=true]`)
expect(await desk.locator(tid('oe-tab-edit')).isDisabled(), 'delivered: the edit tab is locked')
await desk.waitForSelector(`${tid('oe-off')}:has-text("已送达")`)
await desk.waitForSelector(tid('change-amount'))
await desk.click(tid('oe-close'))
step('delivered: the cards say 改动记录, the popup opens on the log with 改资料 locked')

// ---- the customer's page has the new amount ----
await cust.reload()
await cust.waitForFunction((want) => {
  const t = document.querySelector('.totals')
  return !!t && (t.textContent.match(/\d[\d,]*(\.\d+)?/g) ?? []).map(x => Number(x.replace(/,/g, ''))).includes(want)
}, after)
step('the customer page has the new amount')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('cash_change e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
