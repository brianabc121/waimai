// What two desks say of one outside courier, in a real browser (docs/COURIER_PICKUP_DESIGN.md §15.4, review 1184f67
// batch 1; docs/PRICING_CHECK.md PS13, PS-S21 v0.3). The "交给跑腿" sheet open at one desk follows what another one
// changes: the fee and who pays it fill the boxes anew and it says so; an empty box is not 0; handed over at the other
// desk, it says that and cannot be pressed. A paid order with no fee written down has a box for what the store pays the
// courier. 改跑腿 with the driver changed here keeps the link typed there. "完成订单" of a packed order with a courier
// coming opens the hand-over. Brought back with a higher fee, the store pays the difference, out of today's drawer.
// Usage: BASE_URL=http://localhost:8080 node e2e/courier_sheet.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
const uniq = String(Date.now()).slice(-7)
const amt = v => (v / 100).toFixed(2)
// as the pages show an amount: 248 or 139.50
const said = v => amt(v).replace(/\.00$/, '')

const ctx = await browser.newContext({ viewport: { width: 1600, height: 950 }, deviceScaleFactor: Number(process.env.DPR || 1), locale: 'zh-CN',
  ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
const page = await ctx.newPage()
page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
page.on('dialog', d => d.accept())
await page.goto(BASE + '/login')
await page.fill('input[autocomplete=username]', 'owner1')
await page.fill('input[type=password]', 'demo1234')
await page.click('button.primary')
await page.waitForURL(u => !/\/login$/.test(u.pathname))
const shot = (name) => page.screenshot({ path: `${SHOTS}/${name}.png` })

// the other desk: the same store, its own requests
const call = (method, path, body, headers = {}) => page.evaluate(async ([method, path, body, headers]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'fetch', ...headers },
    body: body ? JSON.stringify(body) : undefined, credentials: 'include' })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body, headers])
const ok = async (...a) => { const r = await call(...a); expect(r.status === 200, `${a[0]} ${a[1]}: ${r.status} ${JSON.stringify(r.body).slice(0, 300)}`); return r.body }
const key = () => ({ 'Idempotency-Key': 'cs-' + uniq + '-' + Math.random() })
const bid = String((await call('GET', '/auth/me')).body.roles[0].branch_id)
const menu = (await call('GET', `/merchant/branches/${bid}/menu`)).body
// bottled water needs no cooking: packed straight away
const item = menu.categories.flatMap(c => c.items).find(i => /瓶装水/.test(i.name))
expect(item, 'bottled water to order')
const opts = await ok('GET', `/merchant/branches/${bid}/pay-options`)
const day = new Date().toLocaleDateString('en-CA', { timeZone: 'Asia/Manila' })
const recon = async () => (await ok('GET', `/merchant/branches/${bid}/reconcile?from=${day}&to=${day}`)).cash

// an order taken at the desk and packed: cash on delivery, or paid online
async function place(n, pay) {
  const r = await call('POST', `/merchant/branches/${bid}/staff-orders`, {
    member: { phone: `+63916${uniq.slice(0, 5)}${n}${n}`, source: 'wechat', name: 'E2E 跑腿弹窗 ' + n, address_line: 'Ayala Tower One', lat: 14.5547, lng: 121.0244, pin_source: 'staff' },
    service_type: 'delivery', accept: true, items: [{ item_id: item.id, qty: 2 }], ...(pay ? { pay } : {}) }, key())
  const o = r.body?.order
  expect(o?.payment_status === (pay ? 'paid' : 'unpaid'), 'placed: ' + JSON.stringify(r.body).slice(0, 300))
  await ok('POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
  return ok('GET', `/merchant/orders/${o.id}`)
}
const courier = (o, body) => ok('POST', `/merchant/orders/${o.id}/courier`, body)

// ---- A, cash on delivery, the store to pay Lalamove 10.00 in cash ----
const fee = 1000
let A = await courier(await place(1), { service: 'Lalamove', rider: 'Rico', fee, fee_by: 'store_cash' })
const due = A.cash_due ?? A.due
expect(due > 3000, `what is due at the door ${due} is more than the fees used here`)
const cash0 = await recon()

await page.goto(BASE + '/merchant/orders')
const rowA = page.locator(`tr.ord[data-order="${A.id}"]`)
await rowA.locator(tid('ord-courier')).waitFor()

// ---- "完成订单" of a packed order with a courier coming: the hand-over, not "assign a rider first" (F14-1) ----
await rowA.locator('button', { hasText: '详情' }).click()
await page.locator(tid('detail-more')).click()
await page.locator(tid('quick-finish')).click()
const sheet = page.locator(tid('courier-hand-sheet'))
await sheet.waitFor()
const take = sheet.locator(tid('courier-hand-take'))
expect(await take.inputValue() === amt(due - fee), `the courier hands over ${amt(due - fee)} at first: ${await take.inputValue()}`)
step(`完成订单 of ${A.public_no} opens 交给跑腿: ${amt(due - fee)} to come in`)

// ---- an empty box is not 0: the whole of it would go down as paid to the courier (F17-3) ----
await take.fill('')
await sheet.locator(tid('courier-hand-go')).click()
await sheet.locator(tid('courier-hand-error')).filter({ hasText: '跑腿交给店里的' }).waitFor()
expect((await ok('GET', `/merchant/orders/${A.id}`)).payment_status === 'unpaid', 'an empty box records nothing')

// ---- the other desk types 25.00, then that it was paid in the app: the boxes follow (F14-2) ----
await ok('PATCH', `/merchant/orders/${A.id}/courier`, { job_id: A.courier.id, fee: 2500 })
await sheet.locator(tid('courier-hand-moved')).waitFor()
expect(await take.inputValue() === amt(due - 2500), `the fee is 25.00 now: ${await take.inputValue()} to come in, not ${amt(due - 2500)}`)
await shot('courier-sheet-01-moved')
await ok('PATCH', `/merchant/orders/${A.id}/courier`, { job_id: A.courier.id, fee_by: 'store_app' })
await page.waitForFunction(([sel, v]) => document.querySelector(sel)?.value === v, [tid('courier-hand-take'), amt(due)])
expect(await sheet.locator(tid('courier-hand-cash-fee')).count() === 0, 'paid in the app: nothing out of the drawer')
step(`another desk's fee (25.00, then paid in the app) fills the box anew: ${amt(due - 2500)}, ${amt(due)}`)

// ---- handed over at the other desk: the sheet says so and cannot be pressed (F17-12) ----
await ok('PATCH', `/merchant/orders/${A.id}/courier`, { job_id: A.courier.id, fee, fee_by: 'store_cash' })
await page.waitForFunction(([sel, v]) => document.querySelector(sel)?.value === v, [tid('courier-hand-take'), amt(due - fee)])
await ok('POST', `/merchant/orders/${A.id}/courier/hand`, { job_id: A.courier.id, due, fee_cash: fee, fee, fee_by: 'store_cash' })
await sheet.locator(tid('courier-hand-gone')).filter({ hasText: 'Lalamove' }).waitFor()
expect(await sheet.locator(tid('courier-hand-go')).isDisabled(), 'handed over already: nothing to press')
await shot('courier-sheet-02-gone')
await sheet.locator(tid('courier-hand-cancel')).click()
// the same hand-over with other amounts is refused with what is written down (F17-5)
const again = await call('POST', `/merchant/orders/${A.id}/courier/hand`, { job_id: A.courier.id, due, fee_cash: 0 })
expect(again.status === 409 && again.body.error.code === 'COURIER_HANDED' && again.body.error.details.hand_over === due - fee, 'handed over with other amounts: ' + JSON.stringify(again.body))
let c = await recon()
expect(c.expected - cash0.expected === due - fee && (c.courier_fee ?? 0) - (cash0.courier_fee ?? 0) === fee, `the drawer +${amt(due - fee)}: ${cash0.expected} → ${c.expected}`)
step(`handed over at another desk: the sheet says so; the drawer +${amt(due - fee)}, ${amt(fee)} of it paid to the courier`)

// ---- its log: 登记跑腿, 改跑腿信息 with what was typed (F14-7) ----
await page.locator(tid('detail-more')).click()
await page.locator(tid('order-log-btn')).click()
const log = page.locator(tid('order-log'))
await log.locator('[data-action="courier.booked"]').filter({ hasText: '登记跑腿' }).filter({ hasText: 'Lalamove' }).waitFor()
await log.locator('[data-action="courier.edited"]').first().filter({ hasText: '改跑腿信息' }).waitFor()
await shot('courier-sheet-03-log')
await page.locator(tid('order-log-close')).click()
step('the order log names the courier written down and its changes')

// ---- brought back asking 20.00 more: the store pays it, out of today's drawer (F17-8) ----
await page.goto(BASE + '/merchant/dispatch')
const right = page.locator(`[data-col=right][data-order="${A.public_no}"]`)
await right.locator(tid('dp-courier-fail')).click()
const back = page.locator(tid('cf-sheet'))
await back.locator(tid('cf-settle')).filter({ hasText: said(due) }).waitFor()
await back.locator(tid('cf-fee')).fill(amt(fee + 2000))
await back.locator(tid('cf-more')).filter({ hasText: '再付跑腿' }).filter({ hasText: said(2000) }).waitFor()
await back.locator(tid('cf-settle')).filter({ hasText: said(due + 2000) }).waitFor()
await back.locator(`${tid('cf-code')}[data-code=refused]`).click()
await shot('courier-sheet-04-more')
await back.locator(tid('cf-go')).click()
await back.waitFor({ state: 'detached' })
A = await ok('GET', `/merchant/orders/${A.id}`)
expect(A.fulfillment_status === 'delivery_failed' && A.payment_status === 'unpaid', `back: ${A.fulfillment_status} ${A.payment_status}`)
c = await recon()
expect(c.expected - cash0.expected === -(fee + 2000) && (c.courier_fee ?? 0) - (cash0.courier_fee ?? 0) === fee + 2000,
  `the drawer −${amt(fee + 2000)} in all: ${cash0.expected} → ${c.expected}, fees ${cash0.courier_fee} → ${c.courier_fee}`)
step(`brought back asking 20.00 more: the store hands it ${amt(due + 2000)}, the drawer −${amt(fee + 2000)} in all`)

// ---- 改跑腿: the driver typed here keeps the link typed at the other desk meanwhile (F14-4) ----
let B = await courier(await place(2, { type: 'online', channel_id: opts.channels[0].id }), { service: 'GrabExpress', rider: '', fee_by: 'store_cash' })
const mid = page.locator(`[data-col=mid][data-order="${B.public_no}"]`)
await mid.locator(tid('courier-info')).waitFor()
await mid.locator(tid('dp-courier-edit')).click()
const edit = page.locator(tid('dp-courier-sheet'))
await edit.locator(tid('dp-courier-rider')).fill('Ben 0918')
await ok('PATCH', `/merchant/orders/${B.id}/courier`, { job_id: B.courier.id, track_url: 'https://share.grab.com/e2e' })
await page.waitForFunction(sel => document.querySelector(sel)?.value === 'https://share.grab.com/e2e', tid('dp-courier-track'))
expect(await edit.locator(tid('dp-courier-rider')).inputValue() === 'Ben 0918', 'what is typed here stays')
await edit.locator(tid('dp-courier-save')).click()
await edit.waitFor({ state: 'detached' })
B = await ok('GET', `/merchant/orders/${B.id}`)
expect(B.courier.rider === 'Ben 0918' && B.courier.track_url === 'https://share.grab.com/e2e' && B.courier.fee_by === 'store_cash', 'both changes kept: ' + JSON.stringify(B.courier))
step('改跑腿 at two desks: the driver typed at one, the link at the other, both kept')

// ---- B is paid and no fee is written down: a box for what the store pays the courier (F17-2) ----
await mid.locator(tid('dp-courier-hand')).click()
await sheet.locator(tid('courier-hand-paid')).waitFor()
await sheet.locator(tid('courier-hand-pay')).fill('80')
await sheet.locator(tid('courier-hand-out')).filter({ hasText: said(8000) }).waitFor()
await shot('courier-sheet-05-paid')
const cash1 = await recon()
await sheet.locator(tid('courier-hand-go')).click()
await sheet.waitFor({ state: 'detached' })
B = await ok('GET', `/merchant/orders/${B.id}`)
expect(B.courier?.status === 'active' && B.courier.fee_cash === 8000 && B.courier.fee === 8000, '80.00 paid to the courier: ' + JSON.stringify(B.courier))
c = await recon()
expect(c.expected - cash1.expected === -8000, `the drawer −80.00: ${cash1.expected} → ${c.expected}`)
step(`${B.public_no}, paid, no fee typed: 80.00 paid to the courier at the counter, the drawer −80.00`)
await ok('POST', `/merchant/orders/${B.id}/courier/done`, { job_id: B.courier.id })

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
console.log('courier sheet e2e passed')
await browser.close()
})().catch(e => { console.error(e); process.exit(1) })
