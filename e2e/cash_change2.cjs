// The cash tables of the countries and what the customer says they pay with
// (docs/CASH_CHANGE_DESIGN.md §5.1, §5.3, batch 2 above): the platform checks
// the Philippines' table on 付款方式 → 现金和零钱; a customer ordering for
// cash on delivery says they pay with a round note; the desk's order page and
// the rider's card say it and the change to bring; at the door the rider's
// cash box starts at that note, with the quick amounts of the country's
// notes; delivered, what is kept is the amount due (P13), rounded to the
// smallest coin once the table is checked (LQ4: from 22:00 to 02:00 the demo
// store's 夜宵九折 leaves centavos, so the change is counted from the rounded
// cash). The table is put back as it came (not checked) for the scripts after
// this one.
// Usage: BASE_URL=http://localhost:8080 node e2e/cash_change2.cjs   (needs seed data, OTP_DEV_ECHO=true)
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
// every amount written in a text, in order ("₱400.00 ₱36.00" → [400, 36])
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
expect(await admin.locator('.cr-cc[data-cc=PH] .tag').innerText() === '未核对', 'the first version is not checked')
expect((await admin.inputValue(tid('cash-notes'))).replace(/\s/g, '') === '50,100,200,500,1000', 'PH notes 50–1,000')
const sample = await admin.locator(tid('cash-sample')).innerText()
expect(sample.includes('364') && amounts(sample).slice(0, 4).join() === '364,400,500,1000', `₱364 → 400 / 500 / 1,000: ${sample}`)
await admin.check(tid('cash-verified'))
await admin.click(tid('cash-save'))
await admin.waitForSelector(tid('cash-saved'))
await admin.waitForFunction(() => document.querySelector('.cr-cc[data-cc=PH] .tag')?.textContent.trim() === '已核对')
await shot(admin, 'cash-change2-01-table')
step('the platform checked the Philippines\' cash table')

// ---- the customer says they pay with a round note ----
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
await cust.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await cust.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await cust.click('.bottombar .btn.primary')
await customerLogin(cust, null, { name: '林先生', unit: '8B' })
await cust.waitForSelector('.totals')
await cust.waitForSelector(tid('co-tender-key'))
const exact = amounts(await cust.locator(tid('co-tender-exact')).innerText())[0]
const keys = (await cust.locator(tid('co-tender-key')).allInnerTexts()).map(s => amounts(s)[0])
expect(keys.length >= 2 && keys.every(k => k > exact && k % 50 === 0), `round notes above ₱${exact}: ${keys}`)
// "其他金额" below what is due is refused before it is sent
await cust.click(tid('co-tender-other'))
await cust.fill(tid('co-tender-input'), String(Math.floor(exact) - 1))
await cust.waitForSelector(tid('co-tender-short'))
const tender = keys[keys.length - 1]
await cust.click(`${tid('co-tender-key')}:has-text("${tender.toLocaleString('en-US')}")`)
await cust.waitForSelector(tid('co-tender-short'), { state: 'detached' })
await shot(cust, 'cash-change2-02-checkout', true)
await cust.locator('.bottombar .btn.primary').click()
await cust.waitForURL('**/o/**')
await cust.waitForSelector(tid('status'))
const orderNo = (await cust.locator(tid('order-no')).innerText()).trim()
const token = new URL(cust.url()).pathname.split('/').pop()
const placed = await cust.evaluate(async (tk) => (await fetch('/api/v1/customer/orders/' + tk)).json(), token)
// what is left to take at the door: the total less the store balance used, if the customer has some
const door = placed.totals.total - (placed.credit_paid ?? 0)
expect(placed.cash_tender === cents(tender) && door === cents(exact),
  `kept ₱${tender}, in no amount (₱${exact} at the door): ${placed.cash_tender} ${placed.totals.total} ${placed.credit_paid}`)
step(`customer placed ${orderNo} for ₱${exact}, saying they pay with ₱${tender}`)

// ---- the desk sees it; made and packed; rider1 takes it ----
const desk = await open({ width: 1440, height: 900 })
await login(desk, 'owner1')
placed.id = await deskOrderId(desk, BASE, placed)
// the cash taken at the door: with the table checked it is rounded to the
// smallest coin (LQ4, cash_due), so a total with centavos (夜宵九折 from 22:00
// to 02:00 makes ₱183.2) is taken as ₱183 and the change counted from that
const first = await (await desk.request.get(`${BASE}/api/v1/merchant/orders/${placed.id}`, { headers: H })).json()
const cash = (first.cash_due ?? door) / 100
const change = Math.round((tender - cash) * 100) / 100
await desk.goto(BASE + '/merchant/orders')
await desk.click(`.ord:has-text("${orderNo}")`)
await desk.waitForSelector(tid('order-tender'))
const deskLine = await desk.locator(tid('order-tender')).innerText()
expect(amounts(deskLine).join() === `${tender},${change}`, `the order page: ${deskLine}`)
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
step(`the order page says ₱${tender}, ₱${change} change; packed and given to rider1`)

// ---- the rider brings the change; the cash box starts at the note ----
const rider = await open({ width: 390, height: 844 })
await login(rider, 'rider1', '?next=/work')
await rider.waitForURL('**/work**')
const card = rider.locator(`[data-delivery="${orderNo}"]`)
await card.waitFor()
const cardLine = await card.locator(tid('rider-tender-card')).innerText()
expect(amounts(cardLine).join() === `${tender},${change}`, `the rider's card: ${cardLine}`)
await card.locator('[data-act=open]').click()
await checkTicket(rider, order.order_no)   // the ticket's last 3 digits (docs/HANDOFF_CHECK_DESIGN.md)
await rider.click('[data-act=pickup]')
await rider.click('[data-act=arrive]')
await rider.waitForSelector('[data-act=deliver]')
expect(amounts(await rider.locator(tid('rider-tender')).innerText()).join() === `${tender},${change}`, 'the door page says it too')
expect(Number(await rider.inputValue('input[name=collected]')) === tender, 'the cash box starts at the note')
const quick = (await rider.locator('[data-quick]').evaluateAll(bs => bs.map(b => Number(b.getAttribute('data-quick')))))
expect(quick.length === 3 && quick.every(v => v > exact && v % 50 === 0), `three round notes above ₱${exact}: ${quick}`)
expect(amounts(await rider.locator(tid('change')).innerText()).includes(change), `₱${change} change`)
await shot(rider, 'cash-change2-03-rider')
step(`the rider's card and door page say ₱${tender}, ₱${change} change; the box starts at ₱${tender}; quick ${quick.join(' / ')}`)

await rider.click('[data-act=deliver]')
let done
for (let i = 0; i < 20; i++) {
  done = await (await desk.request.get(`${BASE}/api/v1/merchant/orders/${placed.id}`, { headers: H })).json()
  if (done.fulfillment_status === 'delivered') break
  await rider.waitForTimeout(500)
}
expect(done.fulfillment_status === 'delivered' && done.payment_status === 'paid' && done.cash?.amount_collected === cents(cash)
  && done.totals.total === placed.totals.total - (door - cents(cash)) && (done.totals.cash_round ?? 0) === door - cents(cash),
  `delivered, ₱${cash} taken of ₱${exact}: ${done.fulfillment_status} ${JSON.stringify(done.cash)} ${JSON.stringify(done.totals)}`)
step(`delivered: ₱${cash} taken of ₱${exact} (rounded off ₱${Math.round((exact - cash) * 100) / 100}), the note was only the customer's word`)

// ---- the table goes back as it came (not checked) ----
await admin.uncheck(tid('cash-verified'))
await admin.click(tid('cash-save'))
await admin.waitForFunction(() => document.querySelector('.cr-cc[data-cc=PH] .tag')?.textContent.trim() === '未核对')
step('the table is not checked again')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('cash_change2 e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
