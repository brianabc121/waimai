// Changing an order's address moves its money (docs/ORDER_EDIT_DESIGN.md §6,
// §12, second batch above): the customer orders in 马卡蒂 CBD (₱49); the desk
// moves the order to 萨尔塞多村 on the map and the panel shows, from the
// server, the area, ₱49 → ₱69 and the amount to pay 20 more before it is
// saved; the order, the change log and the money history say so. The rider
// then sets off with it, and the address changes again: the fee is now typed
// by the desk (GZ9, brian 2026-12-16), ₱80, and the rider is told.
// Usage: BASE_URL=http://localhost:8080 node e2e/order_edit2.cjs   (needs seed data, OTP_DEV_ECHO=true, GOOGLE_MAPS_API_KEY=stub)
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
// the new place, picked on the map of the panel by its coordinates
async function pickAt(page, at) {
  await page.click(tid('oe-map'))
  await page.waitForSelector(tid('picker'))
  await page.fill(tid('pin-search'), at)
  await page.click(`${tid('picker')} ${tid('pin-place')}:has-text("${at}")`)
  await page.click(tid('pin-confirm') + ':not([disabled])')
  await page.waitForSelector(tid('picker'), { state: 'detached' })
}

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
const token = new URL(cust.url()).pathname.split('/').pop()
const mine = await cust.evaluate(async (tk) => (await fetch('/api/v1/customer/orders/' + tk)).json(), token)
step(`customer placed ${orderNo}`)

// ---- the desk moves it to 萨尔塞多村: the money shows before saving ----
const desk = await open({ width: 1440, height: 900 })
await login(desk, 'owner1')
const orderId = await deskOrderId(desk, BASE, mine)
await desk.goto(BASE + '/merchant/orders')
await desk.click(`.ord:has-text("${orderNo}")`)
await desk.click('.detail button:has-text("接单")')
// the panel takes the order as the desk has it: wait for the accepted one,
// or the save is refused as changed meanwhile (VERSION_CONFLICT)
await desk.waitForSelector(`.ord:has-text("${orderNo}"):has-text("已接单")`)
await desk.waitForSelector(tid('oe-open-place'))
const before = amount(await desk.locator(`.ord:has-text("${orderNo}") .order-amount`).innerText())
await desk.click(tid('oe-open-place'))
await desk.waitForSelector(tid('oe-move'))
await desk.click(tid('oe-move'))
await pickAt(desk, '14.5640, 121.0200')
await desk.waitForSelector(`${tid('oe-m-zone')}:has-text("萨尔塞多村")`)
expect((await desk.locator(tid('oe-m-zone')).innerText()).includes('马卡蒂 CBD'), 'the area it was in')
const fee = await desk.locator(tid('oe-m-fee')).innerText()
expect(fee.includes('49') && fee.includes('69'), `the fee ₱49 → ₱69: ${fee}`)
const total = await desk.locator(tid('oe-m-total')).innerText()
expect(total.includes(String(before)) && total.includes(String(before + 20)), `the amount to pay ${before} → ${before + 20}: ${total}`)
await desk.waitForSelector(`${tid('oe-m-collect')}:has-text("${before + 20}")`)
await desk.waitForSelector(`${tid('oe-sum')}:has-text("应付变成")`)
await desk.click(`${tid('oe-reasons')} [data-reason=call]`)
await shot(desk, 'order-edit-06-money')
await desk.click(tid('oe-save'))
await desk.waitForSelector(tid('oe-done'))
await desk.waitForFunction(([no, want]) => [...document.querySelectorAll('.ord')].some(e => e.textContent.includes(no) &&
  Number(e.querySelector('.order-amount')?.textContent.replace(/[^\d.]/g, '')) === want), [orderNo, before + 20])
step(`moved to 萨尔塞多村: ₱49 → ₱69, ${before} → ${before + 20}, shown before saving`)

// the address card says 已改 1 次; it opens the change log in the popup (docs/ORDER_EDIT_POPUP_DESIGN.md §2.3)
await desk.click(`${tid('changed-place')}:has-text("1")`)
await desk.waitForSelector(`${tid('change-zone')}:has-text("萨尔塞多村")`)
await desk.waitForSelector(`${tid('change-money')}:has-text("${before + 20}")`)
await desk.click(tid('oe-close'))
await desk.waitForSelector(tid('oe-panel'), { state: 'detached' })
await desk.click(tid('detail-more'))
await desk.click(tid('money-log-btn'))
await desk.waitForSelector(`${tid('money-row')}:has-text("改地址"):has-text("+₱20")`)
await shot(desk, 'order-edit-07-logs', true)
step('the change log has the area and the money, the money history a line 改地址 +₱20')

// ---- made and packed (the kitchen's own steps), rider1 takes it and sets off ----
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
// the desk is already moving the address when the rider sets off
await desk.click(tid('oe-open-place'))
await desk.click(tid('oe-move'))
await pickAt(desk, '14.5550, 121.0240')
await desk.waitForSelector(tid('oe-m-total'))
await desk.click(`${tid('oe-reasons')} [data-reason=message]`)
await desk.waitForSelector(`${tid('oe-save')}:enabled`)
await checkTicket(rider, order.order_no)   // the ticket's last 3 digits (docs/HANDOFF_CHECK_DESIGN.md)
await rider.click('[data-act=pickup]')
await rider.waitForSelector('[data-act=arrive]')
step('rider1 picked it up and set off')

// ---- on the way: the address changes at a fee the desk types (GZ9) ----
// The panel was opened before that: the save is refused, the order is read
// again and the new address stays; now it asks for the fee. It said 已刷新
// and kept the old order: every save after was refused too.
const refused = desk.waitForResponse(r => r.url().endsWith(`/merchant/orders/${orderId}/details`) && r.request().method() === 'POST')
await desk.click(tid('oe-save'))
expect((await refused).status() === 409, 'the order changed since the panel was opened')
await desk.waitForSelector(`${tid('oe-error')}:has-text("已刷新")`)
await desk.waitForSelector(tid('oe-fee-hint'))
await desk.waitForSelector(tid('oe-fee-input'))
expect(await desk.locator(tid('oe-line')).count() === 1, 'the new address is still in the panel')
expect(await desk.locator(tid('oe-save')).isDisabled(), 'no fee typed: nothing to save')
await desk.fill(tid('oe-fee-input'), '80')
await desk.waitForSelector(`${tid('oe-m-fee')}:has-text("店员填的")`)
const typed = await desk.locator(tid('oe-m-total')).innerText()
expect(typed.includes(String(before + 31)), `the amount to pay with ₱80: ${typed}`)
await shot(desk, 'order-edit-08-typed-fee')
await desk.click(tid('oe-save'))
await desk.waitForSelector(`${tid('old-address')}.marked`)
await desk.waitForFunction(([no, want]) => [...document.querySelectorAll('.ord')].some(e => e.textContent.includes(no) &&
  Number(e.querySelector('.order-amount')?.textContent.replace(/[^\d.]/g, '')) === want), [orderNo, before + 31])
step(`after the rider set off: the desk typed ₱80, ${before + 20} → ${before + 31}, the order marked 地址已改`)

// ---- the rider is told, and collects the new amount ----
await rider.waitForSelector(tid('rider-addr-changed'), { timeout: 15000 })
await rider.waitForSelector(`${tid('rider-fee-changed')}:has-text("₱80")`)
// on the delivery itself: the page keeps the other tabs too, where a checklist’s name may hold the same digits
await rider.waitForSelector(`${tid('work-rider')} b.amt:has-text("${before + 31}")`)
await shot(rider, 'order-edit-09-rider-new-amount')
await rider.click(tid('rider-changes-ok'))
await rider.waitForSelector(tid('rider-changes-seen'))
step('the rider sees the new address and the new amount, and taps 知道了')

// ---- the customer's page has the new amount ----
await cust.reload()
await cust.waitForSelector(`.totals:has-text("${before + 31}")`)
step('the customer page shows the new amount')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('order_edit2 e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
