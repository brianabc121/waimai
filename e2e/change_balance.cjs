// 免找零：找零存进店铺余额，第一批 (docs/CHANGE_TO_BALANCE_DESIGN.md §5, §6):
// the platform checks the Philippines' cash table, which turns the keeping of
// change on (at most ₱999 an order); a customer ordering for cash on delivery
// says they pay with a big note and chooses 全部存入店铺余额; on the order's
// page they change it to notes back and the coins kept, and back again; the
// rider's card and door page say what is kept; at the door the customer hands
// over a smaller note than they said, so what is kept is counted from the
// money really given (LQ13), 改成找现金 shows the change to give instead, and
// the order is delivered with the rest kept; the customer's order and balance
// page show it, the store's 对账 has it as cash still with the rider. The
// table is put back as it came for the scripts after this one.
// The demo store's 夜宵九折 (22:00 to 02:00 in Manila) leaves centavos in what
// is due (₱197 by day, ₱183.20 by night); the rider takes whole pesos (LQ4),
// so the change is counted from that, the same at any hour.
// Usage: BASE_URL=http://localhost:8080 node e2e/change_balance.cjs   (needs seed data, OTP_DEV_ECHO=true)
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
// the most the Philippines' notes (₱50 the smallest, every other a multiple of it) make without going over
const notesUpTo = (c) => Math.floor(c / 5000) * 5000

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
const attr = async (loc, name) => Number(await loc.getAttribute(name))

// ---- the platform checks the Philippines' cash table: change may be kept ----
const admin = await open({ width: 1360, height: 900 })
await login(admin, 'admin')
await admin.goto(BASE + '/admin/pay-methods?tab=cash')
await admin.waitForSelector(tid('cash-countries'))
await admin.click('.cr-cc[data-cc=PH]')
await admin.waitForFunction(() => document.querySelector('[data-testid=cash-form] h2')?.textContent.includes('PH'))
await admin.waitForSelector(tid('cash-change'))
const wasChecked = await admin.isChecked(tid('cash-verified'))
if (!wasChecked) {
  expect((await admin.locator(tid('cash-change-state')).innerText()).trim() === '未生效', 'not on before the table is checked')
  await admin.check(tid('cash-verified'))
}
await admin.check(tid('cash-change-on'))
await admin.check(tid('cash-change-notes'))
await admin.click(tid('cash-save'))
await admin.waitForSelector(tid('cash-saved'))
await admin.waitForFunction(() => document.querySelector('[data-testid=cash-change-state]')?.textContent.trim() === '已生效')
const cap = amounts(await admin.locator(tid('cash-change-cap')).innerText())[0]
expect(cap === 999, `at most ₱999 an order (the biggest note less the smallest unit): ${cap}`)
// what a rider takes in cash of an amount to pay (LQ4): rounded to the table's smallest unit, the way the table says
const unit = cents(Number(await admin.inputValue(tid('cash-min')))), rounding = await admin.inputValue(tid('cash-rounding'))
expect(unit === 100 && rounding === 'down', `the Philippines: whole pesos, rounded down: ${unit} ${rounding}`)
const doorOf = (c) => c - c % unit
await shot(admin, 'change-balance-01-table')
step('the platform checked the Philippines\' cash table: change may be kept, at most ₱999 an order')

// ---- the customer says they pay with a big note and keeps the change at the store ----
const cust = await open({ width: 390, height: 844 })
// how cash is rounded at this store's door, as each quote tells the page (LQ4)
let cashRule = null
cust.on('response', async (r) => {
  if (r.request().method() !== 'POST' || !/\/stores\/[^/]+\/quotes$/.test(new URL(r.url()).pathname) || !r.ok()) return
  try { cashRule = (await r.json()).change ?? cashRule } catch { /* the page moved on */ }
})
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
await cust.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await cust.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await cust.click('.bottombar .btn.primary')
await customerLogin(cust, null, { name: '周先生', unit: '9C' })
await cust.waitForSelector('.totals')
await cust.waitForSelector(tid('co-tender-key'))
expect(!(await cust.locator(tid('co-change')).count()), 'nothing to choose before a note is said')
// what is taken at the door: the total, less what the country's cash rule takes off it. The demo store has
// 10% off from 22:00 to 02:00, and the total then has cents (₱183.20, taken as ₱183 where cash is rounded
// down to the peso); at other hours the total is whole and is taken as it is.
const total = amounts(await cust.locator(tid('co-tender-exact')).innerText())[0]
for (let i = 0; i < 50 && !cashRule; i++) await cust.waitForTimeout(100)
expect(cashRule, 'the quote says how cash is rounded and that change may be kept')
const cashOff = (c) => {
  const unit = cashRule.cash_unit, r = unit > 1 ? c % unit : 0
  return cashRule.cash_mode === 'down' ? r : cashRule.cash_mode === 'nearest' ? (2 * r < unit ? r : r - unit) : 0
}
const due = (cents(total) - cashOff(cents(total))) / 100
const keys = (await cust.locator(tid('co-tender-key')).allInnerTexts()).map(s => amounts(s)[0])
expect(keys.length >= 2, `two round notes above ₱${due}: ${keys}`)
const tender = keys[keys.length - 1], given = keys[keys.length - 2]
// the change of a note is what is over the cash taken at the door, not over the amount with its centavos (LQ14)
const door = doorOf(cents(due))
const change = cents(tender) - door, changeNotes = notesUpTo(change)
await cust.click(`${tid('co-tender-key')}:has-text("${tender.toLocaleString('en-US')}")`)
await cust.waitForSelector(tid('co-change'))
expect(await attr(cust.locator(tid('co-change')), 'data-change') === change, `₱${tender} − ₱${door / 100} change (₱${due} to pay)`)
expect(await cust.locator(`${tid('co-change-cash')} input`).isChecked(), 'change in cash unless the customer chooses')
expect(!(await cust.locator(tid('co-change-sum')).count()), 'nothing kept yet')
expect(await cust.locator(tid('co-change-notes')).count() === (changeNotes > 0 && changeNotes < change ? 1 : 0), 'notes back and the rest kept, where there are both')
await cust.click(tid('co-change-credit'))
await cust.waitForSelector(tid('co-change-sum'))
expect(amounts(await cust.locator(tid('co-change-sum')).innerText()).join() === `${tender},${(change / 100)}`,
  `pay ₱${tender}, ₱${change / 100} kept: ${await cust.locator(tid('co-change-sum')).innerText()}`)
await shot(cust, 'change-balance-02-checkout', true)
await cust.locator('.bottombar .btn.primary').click()
await cust.waitForURL('**/o/**')
await cust.waitForSelector(tid('status'))
const orderNo = (await cust.locator(tid('order-no')).innerText()).trim()
const token = new URL(cust.url()).pathname.split('/').pop()
const view = () => cust.evaluate(async (tk) => (await fetch('/api/v1/customer/orders/' + tk)).json(), token)
let placed = await view()
expect(placed.cash_tender === cents(tender) && placed.change_to === 'credit' && placed.tender_change?.store === change && placed.tender_change?.back === 0,
  `kept on the order: ${placed.cash_tender} ${placed.change_to} ${JSON.stringify(placed.tender_change)}`)
step(`customer placed ${orderNo} for ₱${due}, paying with ₱${tender}: ₱${change / 100} to be kept at the store`)

// ---- the order's page: changed to notes back, and back again ----
await cust.waitForSelector(tid('od-change-line'))
expect(await attr(cust.locator(tid('od-change-line')), 'data-store') === change, 'the order page says what is kept')
if (changeNotes > 0 && changeNotes < change) {
  await cust.click(tid('od-change-edit'))
  await cust.click(`${tid('od-change-ways')} button[data-way=notes]`)
  await cust.waitForSelector(tid('od-change-saved'))
  expect(await attr(cust.locator(tid('od-change-line')), 'data-store') === change - changeNotes, `₱${changeNotes / 100} back in notes, ₱${(change - changeNotes) / 100} kept`)
  placed = await view()
  expect(placed.change_to === 'notes' && placed.tender_change.back === changeNotes && placed.tender_change.store === change - changeNotes,
    `notes: ${JSON.stringify(placed.tender_change)}`)
  await shot(cust, 'change-balance-03-order', true)
  await cust.click(tid('od-change-edit'))
  await cust.click(`${tid('od-change-ways')} button[data-way=credit]`)
  await cust.waitForFunction((c) => document.querySelector('[data-testid=od-change-line]')?.getAttribute('data-store') === String(c), change)
  step(`on the order's page: ₱${changeNotes / 100} back in notes and ₱${(change - changeNotes) / 100} kept, then all of it kept again`)
}

// ---- the desk: made and packed; rider1 takes it ----
const desk = await open({ width: 1440, height: 900 })
await login(desk, 'owner1')
placed.id = await deskOrderId(desk, BASE, placed)
await desk.goto(BASE + '/merchant/orders')
await desk.click(`.ord:has-text("${orderNo}")`)
await desk.waitForSelector(tid('order-change-way'))
expect(amounts(await desk.locator(tid('order-change-way')).innerText()).includes(change / 100), `the order page: ${await desk.locator(tid('order-change-way')).innerText()}`)
await desk.click('.detail button:has-text("接单")')
await desk.locator(tid('adj-edit')).waitFor({ state: 'attached' })
const order = await (await desk.request.get(`${BASE}/api/v1/merchant/orders/${placed.id}`, { headers: H })).json()
expect(order.totals.total === cents(due) && (order.cash_due ?? order.totals.total) === door, `₱${due} to pay, ₱${door / 100} to take at the door: ${order.cash_due} ${order.totals.total}`)
for (const it of order.items) {
  const r = await desk.request.post(`${BASE}/api/v1/kitchen/items/${it.id}/ready`, { headers: H, data: {} })
  expect(r.ok(), `item ready: ${r.status()} ${await r.text()}`)
}
const packed = await desk.request.post(`${BASE}/api/v1/kitchen/orders/${placed.id}/pack`, { headers: H,
  data: { bags: 1, manifest_version: order.manifest_version } })
expect(packed.ok(), `packed: ${packed.status()} ${await packed.text()}`)
await desk.selectOption('.detail select', await desk.locator('.detail select option[data-rider=rider1]').getAttribute('value'))
step(`the desk's order page says ₱${change / 100} is kept; packed and given to rider1`)

// with the rider the customer no longer changes it on their page: they say it at the door
await cust.reload()
await cust.waitForSelector(tid('od-change-line'))
expect(!(await cust.locator(tid('od-change-edit')).count()), 'no changing it once a rider has the order')

// ---- the rider: no change to bring; at the door a smaller note than said ----
const rider = await open({ width: 390, height: 844 })
await login(rider, 'rider1', '?next=/work')
await rider.waitForURL('**/work**')
const card = rider.locator(`[data-delivery="${orderNo}"]`)
await card.waitFor()
expect(amounts(await card.locator(tid('rider-way-card')).innerText()).join() === `${tender},${change / 100}`,
  `the rider's card: ${await card.locator(tid('rider-way-card')).innerText()}`)
await card.locator('[data-act=open]').click()
await checkTicket(rider, order.order_no)
await rider.click('[data-act=pickup]')
await rider.click('[data-act=arrive]')
await rider.waitForSelector('[data-act=deliver]')
await rider.waitForSelector(tid('rider-way'))
expect(!(await rider.locator(tid('rider-change')).count()), 'no change to bring for an order that keeps it')
expect(Number(await rider.inputValue('input[name=collected]')) === tender, 'the cash box starts at the note')
const plan = rider.locator(tid('rider-way-plan'))
expect(await attr(plan, 'data-store') === change && await attr(plan, 'data-back') === 0, `as said: ₱${change / 100} kept, nothing back`)
// the customer hands over a smaller note: what is kept is counted from it
const kept = cents(given) - door
await rider.fill('input[name=collected]', String(given))
await rider.waitForFunction((c) => document.querySelector('[data-testid=rider-way-plan]')?.getAttribute('data-store') === String(c), kept)
expect(await attr(plan, 'data-back') === 0, 'nothing back')
// 改成找现金: all of it back in cash, and back to what the customer chose
await rider.click(`${tid('rider-way-pick')} button[data-way=cash]`)
await rider.waitForFunction(() => document.querySelector('[data-testid=rider-way-plan]')?.getAttribute('data-store') === '0')
expect(await attr(plan, 'data-back') === kept, `in cash: ₱${kept / 100} back`)
await rider.click(`${tid('rider-way-pick')} button[data-way=""]`)
await rider.waitForFunction((c) => document.querySelector('[data-testid=rider-way-plan]')?.getAttribute('data-store') === String(c), kept)
await shot(rider, 'change-balance-04-rider')
step(`at the door: said ₱${tender}, handed over ₱${given}: ₱${kept / 100} kept (in cash it would be ₱${kept / 100} back)`)

await rider.click('[data-act=deliver]')
let done
for (let i = 0; i < 20; i++) {
  done = await (await desk.request.get(`${BASE}/api/v1/merchant/orders/${placed.id}`, { headers: H })).json()
  if (done.fulfillment_status === 'delivered') break
  await rider.waitForTimeout(500)
}
expect(done.fulfillment_status === 'delivered' && done.payment_status === 'paid' && done.cash?.amount_collected === door
  && done.cash?.amount_given === cents(given) && done.cash?.change_in === kept && done.cash?.change_cash === 0 && done.cash?.change_to === 'credit',
  `delivered, ₱${door / 100} taken of ₱${given}, ₱${kept / 100} kept: ${done.fulfillment_status} ${JSON.stringify(done.cash)}`)
// the centavos not taken are off the order (现金凑整), none of them in the balance
expect(done.totals.total === door && (done.totals.cash_round ?? 0) === cents(due) - door, `the order comes to ₱${door / 100}: ${done.totals.total} ${done.totals.cash_round}`)
step(`delivered: ₱${door / 100} for the order, ₱${kept / 100} into the customer's balance, no change given`)

// ---- the customer's order and balance ----
await cust.reload()
await cust.waitForSelector(tid('od-change-line'))
expect(await attr(cust.locator(tid('od-change-line')), 'data-store') === kept, 'the order page says what was kept')
await cust.click(tid('od-change-balance'))
await cust.waitForURL('**/me/store-credit/**')
await cust.waitForSelector(tid('credit-total'))
await cust.waitForSelector(tid('credit-entry'))
expect(amounts(await cust.locator(tid('credit-cash')).innerText()).includes(kept / 100), `₱${kept / 100} of cash balance: ${await cust.locator(tid('credit-cash')).innerText()}`)
expect((await cust.locator(tid('credit-entry')).first().innerText()).includes('找零存入'), `the entry: ${await cust.locator(tid('credit-entry')).first().innerText()}`)
expect(await cust.locator(tid('credit-note-change')).count() === 1, 'the page says where change kept goes')
await shot(cust, 'change-balance-05-balance', true)
step(`the customer's balance at the store: ₱${kept / 100} (找零存入)`)

// ---- 对账: the rider still holds the order's cash and the change kept ----
await desk.goto(BASE + '/merchant/reconcile')
await desk.waitForSelector(tid('rc-change-pending'))
expect(amounts(await desk.locator(tid('rc-change-pending')).innerText())[0] >= kept / 100, `对账: ${await desk.locator(tid('rc-change-pending')).innerText()}`)
await shot(desk, 'change-balance-06-reconcile', true)
step('对账 says the change kept is still with the rider')

// ---- 核款: what the rider hands in is the order's cash and the change kept, and the page starts at that ----
await desk.goto(BASE + '/merchant/cash')
const cashRow = desk.locator('table.data tbody tr', { has: desk.locator(tid('cash-change')) }).filter({ hasText: done.public_no })
await cashRow.waitFor()
const owed = door + kept
expect(await attr(cashRow.locator(tid('cash-change')), 'data-owed') === owed, `核款: ₱${owed / 100} to hand in: ${await cashRow.locator(tid('cash-change')).innerText()}`)
expect(cents(Number(await cashRow.locator(tid('cash-back')).inputValue())) === owed, `the box starts at ₱${owed / 100}: ${await cashRow.locator(tid('cash-back')).inputValue()}`)
// the amount as shown is no difference: nothing is asked, and the record is checked
let asked = ''
desk.once('dialog', d => { asked = d.message(); d.dismiss() })
await shot(desk, 'change-balance-07-cash', true)
await cashRow.locator(tid('cash-reconcile')).click()
await desk.waitForFunction((no) => [...document.querySelectorAll('table.data tbody tr')].some(tr => tr.textContent.includes(no) && tr.querySelector('.ox-pill.ok')), done.public_no)
expect(asked === '', `handing in ₱${owed / 100} is not a difference: ${asked}`)
step(`核款: the rider hands in ₱${owed / 100} (₱${door / 100} of the order and ₱${kept / 100} kept), checked with no difference`)

// ---- the table goes back as it came ----
if (!wasChecked) {
  await admin.uncheck(tid('cash-verified'))
  await admin.click(tid('cash-save'))
  await admin.waitForFunction(() => document.querySelector('.cr-cc[data-cc=PH] .tag')?.textContent.trim() === '未核对')
  step('the table is not checked again')
}

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('change_balance e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
