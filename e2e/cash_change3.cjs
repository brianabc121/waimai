// Cash taken to the smallest unit of the country's money (docs/CASH_CHANGE_DESIGN.md
// §5.2, batch 2 below ①): the platform checks the Philippines' table (₱1,
// down); the store's 付款方式 card says cash is rounded to ₱1. A customer
// orders for cash on delivery; once the rider is at the door the desk types
// an amount to pay with centavos; the rider's door page says the whole pesos
// to take and what was rounded off. Delivered, the order is paid that much,
// its money table and money log have a line 现金凑整, and so does the
// reconciliation. A table's bill with centavos is taken in whole pesos too
// (batch 2 below ②). The table is put back as it came (not checked).
// Usage: BASE_URL=http://localhost:8080 node e2e/cash_change3.cjs   (needs seed data, OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin, deskOrderId, checkTicket } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')
const { randomUUID } = require('node:crypto')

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
const K = () => ({ ...H, 'Idempotency-Key': randomUUID() })
// every amount written in a text, in order ("₱196.00 ₱0.60" → [196, 0.6])
const amounts = (s) => (String(s).match(/\d[\d,]*(\.\d+)?/g) ?? []).map(x => Number(x.replace(/,/g, '')))
const peso = (c) => c / 100

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: Number(process.env.DPR || 1),
    ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  return page
}
async function login(page, user, next = '') {
  await page.goto(BASE + (user === 'admin' ? '/admin/login' : '/login' + next))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
const shot = (page, name, full = false) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: full })

// ---- the platform checks the Philippines' cash table ----
const admin = await open({ width: 1360, height: 900 })
await login(admin, 'admin')
await admin.goto(BASE + '/admin/pay-methods?tab=cash')
await admin.waitForSelector(tid('cash-countries'))
await admin.click('.cr-cc[data-cc=PH]')
await admin.waitForFunction(() => document.querySelector('[data-testid=cash-form] h2')?.textContent.includes('PH'))
await admin.check(tid('cash-verified'))
await admin.click(tid('cash-save'))
await admin.waitForSelector(tid('cash-saved'))
await admin.waitForFunction(() => document.querySelector('.cr-cc[data-cc=PH] .tag')?.textContent.trim() === '已核对')
step('the platform checked the Philippines\' cash table')

try {
  // ---- the store's card: cash rounded to ₱1.00, on ----
  const desk = await open({ width: 1440, height: 900 })
  await login(desk, 'owner1')
  await desk.goto(BASE + '/merchant/settings')
  await desk.waitForSelector(tid('pay-set-round'))
  expect(await desk.isChecked(tid('pay-set-round')), 'rounding cash is on unless turned off')
  const hint = await desk.locator(`${tid('pay-set-round-box')} .muted`).innerText()
  expect(amounts(hint)[0] === 1 && hint.includes('向下'), `₱1, down: ${hint}`)
  await desk.locator('#set-pay').scrollIntoViewIfNeeded()
  await shot(desk, 'cash-change3-01-switch')
  step('the store\'s payment card: cash rounded to ₱1, down')

  // ---- the customer orders, cash on delivery ----
  const cust = await open({ width: 390, height: 844 })
  await cust.goto(BASE + '/s/makati')
  await cust.waitForSelector('.item')
  await cust.click('.item:has-text("冰柠檬茶") .stepper button.fill')
  await cust.click('.item:has-text("冰柠檬茶") .stepper button.fill')
  await cust.click('.bottombar .btn.primary')
  await customerLogin(cust, null, { name: '周先生', unit: '15D' })
  await cust.waitForSelector('.totals')
  await cust.locator('.bottombar .btn.primary').click()
  await cust.waitForURL('**/o/**')
  await cust.waitForSelector(tid('status'))
  const orderNo = (await cust.locator(tid('order-no')).innerText()).trim()
  const token = new URL(cust.url()).pathname.split('/').pop()
  const placed = await cust.evaluate(async (tk) => (await fetch('/api/v1/customer/orders/' + tk)).json(), token)
  step(`customer placed ${orderNo} for ₱${peso(placed.totals.total)}`)
  placed.id = await deskOrderId(desk, BASE, placed)

  // ---- taken, made, packed; rider1 sets off and is at the door ----
  await desk.goto(BASE + '/merchant/orders')
  await desk.click(`.ord:has-text("${orderNo}")`)
  await desk.click('.detail button:has-text("接单")')
  await desk.locator(tid('adj-edit')).waitFor({ state: 'attached' }) // under 更多 in the order's window
  const order = await (await desk.request.get(`${BASE}/api/v1/merchant/orders/${placed.id}`, { headers: H })).json()
  for (const it of order.items) {
    const r = await desk.request.post(`${BASE}/api/v1/kitchen/items/${it.id}/ready`, { headers: H, data: {} })
    expect(r.ok(), `item ready: ${r.status()} ${await r.text()}`)
  }
  const packed = await desk.request.post(`${BASE}/api/v1/kitchen/orders/${placed.id}/pack`, { headers: H,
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
  step('rider1 set off and is at the door')

  // ---- the desk types an amount with centavos: 0.40 less ----
  const typed = placed.totals.total - 40
  const r = await desk.request.put(`${BASE}/api/v1/merchant/orders/${placed.id}/adjust`, { headers: H,
    data: { expected_version: 0, adjust: { mode: 'set_total', amount: typed, reason: '店里算错了' } } })
  expect(r.ok(), `typed ₱${peso(typed)}: ${r.status()} ${await r.text()}`)
  const door = typed - (placed.credit_paid ?? 0)
  const off = door % 100
  const take = door - off
  expect(off > 0, `centavos at the door: ${door}`)
  const adj = await r.json()
  expect(adj.due === door && adj.cash_due === take && adj.cash_off === off,
    `the order: due ${adj.due} cash ${adj.cash_due} off ${adj.cash_off}; ₱${peso(door)} → ₱${peso(take)}`)

  // the rider's page says the whole pesos, and what was rounded off
  await rider.waitForFunction((want) => {
    const b = document.querySelector('[data-testid=rider-due]')
    return !!b && (b.textContent.match(/\d[\d,]*(\.\d+)?/g) ?? []).map(x => Number(x.replace(/,/g, ''))).includes(want)
  }, peso(take), { timeout: 15000 })
  const offLine = await rider.locator(tid('rider-cash-off')).innerText()
  expect(offLine.includes('已抹去') && amounts(offLine).includes(peso(off)), `rounded off ₱${peso(off)}: ${offLine}`)
  // paid online at the door: as it is
  await rider.click(tid('door-online'))
  await rider.waitForFunction((want) => {
    const b = document.querySelector('[data-testid=rider-due]')
    return !!b && (b.textContent.match(/\d[\d,]*(\.\d+)?/g) ?? []).map(x => Number(x.replace(/,/g, ''))).includes(want)
  }, peso(door))
  expect(await rider.locator(tid('rider-cash-off')).count() === 0, 'online is not rounded')
  await rider.click(tid('door-cash'))
  await rider.waitForSelector(tid('rider-cash-off'))
  await rider.fill('input[name=collected]', String(peso(take)))
  await shot(rider, 'cash-change3-02-rider')
  step(`the rider's door page: ₱${peso(take)} in cash, ₱${peso(off)} rounded off; online ₱${peso(door)} as it is`)

  // ---- delivered ----
  await rider.click('[data-act=deliver]')
  let done
  for (let i = 0; i < 20; i++) {
    done = await (await desk.request.get(`${BASE}/api/v1/merchant/orders/${placed.id}`, { headers: H })).json()
    if (done.fulfillment_status === 'delivered') break
    await rider.waitForTimeout(500)
  }
  expect(done.fulfillment_status === 'delivered' && done.payment_status === 'paid' && done.totals.total === typed - off &&
    done.totals.cash_round === off && done.cash?.amount_due === take && done.cash?.amount_collected === take,
    `delivered: ${done.fulfillment_status} ${done.payment_status} total ${done.totals.total} round ${done.totals.cash_round} ${JSON.stringify(done.cash)}`)
  step(`delivered: ₱${peso(take)} taken, the order paid ₱${peso(typed - off)}`)

  // ---- the order's money and the money log say it ----
  await desk.reload()
  await desk.click('.seg.light button:has-text("历史")')
  await desk.click(`.ord:has-text("${orderNo}")`)
  await desk.waitForSelector(tid('cash-round-line'))
  const line = await desk.locator(tid('cash-round-line')).innerText()
  expect(line.includes('现金凑整') && amounts(line).includes(peso(off)), `the money table: ${line}`)
  await desk.click(tid('detail-more'))
  await desk.click(tid('money-log-btn'))
  await desk.waitForSelector(`${tid('money-row')}:has-text("现金凑整")`)
  await shot(desk, 'cash-change3-03-order', true)
  await desk.goto(BASE + '/merchant/reconcile')
  await desk.waitForSelector(tid('rc-cash-round'))
  const rc = await desk.locator(tid('rc-cash-round')).innerText()
  expect(rc.includes('现金凑整') && amounts(rc)[0] >= peso(off), `the reconciliation: ${rc}`)
  step('the order\'s money table, its money log and the reconciliation have a line 现金凑整')

  // ---- a table's bill (batch 2 below ②): 0.40 typed off, paid in cash ----
  const tables = (await (await desk.request.get(`${BASE}/api/v1/merchant/branches/1/tables`, { headers: H })).json()).tables
  const tbl = tables.find(x => x.active && !x.session)
  expect(tbl, 'a free table; reseed the database')
  const opened = await (await desk.request.post(`${BASE}/api/v1/merchant/tables/${tbl.id}/open`, { headers: K(), data: { guests: 2, tags: [] } })).json()
  const round1 = await desk.request.post(`${BASE}/api/v1/merchant/table-sessions/${opened.session_id}/batches`, { headers: K(),
    data: { items: [{ item_id: 4, qty: 1 }] } })   // seed: 卤肉饭
  expect(round1.ok(), `a round: ${round1.status()} ${await round1.text()}`)
  for (const it of (await round1.json()).order.items) {
    if (it.needs_prep) expect((await desk.request.post(`${BASE}/api/v1/kitchen/items/${it.id}/ready`, { headers: K(), data: {} })).ok(), 'ready')
    expect((await desk.request.post(`${BASE}/api/v1/merchant/bill-items/${it.id}/serve`, { headers: K(), data: {} })).ok(), 'served')
  }
  await desk.goto(BASE + '/merchant/order/dine')
  await desk.waitForSelector(tid('dine-desk'))
  await desk.click(tid(`dd-table-${tbl.name}`))
  await desk.click(tid('dd-pay')).catch(() => null)
  await desk.waitForSelector(tid('dd-pay-panel'))
  const billOf = async () => (await (await desk.request.get(`${BASE}/api/v1/merchant/table-sessions/${opened.session_id}`, { headers: H })).json()).order
  const b0 = await billOf()
  const tTyped = b0.totals.total - 40
  await desk.click(tid('dd-adj'))
  await desk.waitForSelector(tid('adj-sheet'))
  await desk.click(tid('adj-mode-set'))
  await desk.fill(tid('adj-set-input'), String(peso(tTyped)))
  await desk.locator(tid('adj-reason')).first().click()
  await desk.waitForFunction(() => /→/.test(document.querySelector('[data-testid=adj-summary]')?.textContent || ''))
  await desk.click(tid('adj-apply'))
  const tOff = (tTyped - (b0.credit_paid ?? 0)) % 100, tTake = tTyped - (b0.credit_paid ?? 0) - tOff
  expect(tOff > 0, `centavos on the bill: ${tTyped}`)
  await desk.waitForSelector(tid('dd-cash-off'))
  const tLine = await desk.locator(tid('dd-cash-off')).innerText()
  expect(tLine.includes('已抹去') && amounts(tLine).includes(peso(tOff)) && amounts(tLine).includes(peso(tTake)),
    `the bill in cash: ${tLine}; ₱${peso(tTake)}, ₱${peso(tOff)} off`)
  expect(amounts(await desk.locator(tid('dd-received')).innerText()).includes(peso(tTake)), 'received: the whole pesos')
  await desk.locator(tid('dd-pay-panel')).screenshot({ path: `${SHOTS}/cash-change3-04-table.png` })
  await desk.click(tid('dd-close'))
  await desk.waitForSelector(tid('dd-closed-cash-round'))
  const closed = await billOf()
  expect(closed.payment_status === 'paid' && closed.pay_type === 'cash' && closed.totals.total === tTyped - tOff &&
    closed.totals.cash_round === tOff && closed.amount_received === tTake,
    `closed: ${closed.payment_status} ${closed.pay_type} total ${closed.totals.total} round ${closed.totals.cash_round} received ${closed.amount_received}`)
  await desk.click(tid('dd-done'))
  step(`a table's bill typed ₱${peso(tTyped)}, taken ₱${peso(tTake)} in cash, ₱${peso(tOff)} rounded off`)
} finally {
  // ---- the table goes back as it came (not checked) ----
  await admin.uncheck(tid('cash-verified'))
  await admin.click(tid('cash-save'))
  await admin.waitForFunction(() => document.querySelector('.cr-cc[data-cc=PH] .tag')?.textContent.trim() === '未核对')
  step('the table is not checked again')
}

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('cash_change3 e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
