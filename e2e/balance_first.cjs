// 付款时优先用余额，第一批（docs/BALANCE_FIRST_DESIGN.md §4.2–§4.4）: a
// customer tops up 1,000 and gets 150 free; the checkout puts the store
// balance first and writes it as cash and bonus; at a table the phone signed
// in pays the bill from the balance (用余额买单), orders another round and
// pays the rest too (用余额付剩下的); the cashier's panel shows it paid and
// the table closes with nothing to take, free again for the next script.
// 第二批（§4.5、§4.6）: the delivery desk shows the number's balance under the
// member and puts 店铺余额优先 first; without the customer's code it asks for
// one, sends it, and places the order 余额待确认; the orders page tags it, the
// order's balance button takes the code sent before (none sent again) and
// it is paid; at another table the cashier looks the number up and is asked
// once before checking out without the balance.
// 第三批（§4.7, Q7, Q8）: on their balance page the customer lets the store
// use it without a code up to ₱100 an order; the delivery desk sees it and
// the order takes ₱100 with no code; then the customer shows a pay code and
// the desk types it in to pay the next order; the page lists the use.
// Review 21f1e0c (F02-3, F02-5): with a discount chosen at a table the
// balance button says the discounted amount, exactly that is taken, the
// discount stays and nothing is left to take.
// Usage: BASE_URL=http://localhost:8080 node e2e/balance_first.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')

// every open page's screen when it fails (CI keeps e2e/shots of a failed group)
let shotAll = async () => {}

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
shotAll = () => Promise.all(browser.contexts().flatMap(c => c.pages()).map((p, i) => p.screenshot({ path: `${SHOTS}/bf-fail-${i}.png` }).catch(() => {})))
const errors = []
async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => { errors.push(`dialog: ${d.message()}`); d.dismiss() })
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const tid = (id) => `[data-testid="${id}"]`
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const expectText = async (loc, re, what) => { const s = await loc.innerText(); if (!re.test(s)) throw new Error(`${what}: "${s}" does not match ${re}`) }
async function login(page, user, next = '/login') {
  await page.goto(BASE + next)
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, credentials: 'same-origin', headers: { 'X-Requested-With': 'waimai-web', 'X-Session': 'staff', 'Content-Type': 'application/json', 'Idempotency-Key': 'e2e-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  const j = await r.json(); if (!r.ok) throw new Error(path + ': ' + JSON.stringify(j)); return j
}, [method, path, body])

// ---- the owner has a top-up offer (the one stored.cjs sets up, or a new one) ----
const owner = await open({ width: 1366, height: 860 })
await login(owner, 'owner1')
await owner.goto(BASE + '/merchant/marketing')
await owner.waitForSelector(tid('marketing-page'))
// the page's data comes after the page: the terms (new demo data) or 新建 once it is there
await owner.waitForSelector(`${tid('mk-terms-ok')}, ${tid('mk-new')}`)
if (await owner.locator(tid('mk-terms-ok')).count()) await owner.click(tid('mk-terms-ok'))
await owner.waitForSelector(tid('mk-new'))
if (!(await owner.locator(tid('mk-campaign')).count())) {
  await owner.click(tid('mk-new'))
  await owner.waitForSelector(tid('campaign-editor'))
  await owner.fill(tid('ce-name'), '充值送 · 开业')
  await owner.click(tid('ce-save'))
  await owner.waitForSelector(tid('campaign-editor'), { state: 'detached' })
}
await owner.waitForSelector(tid('mk-campaign'))
step('the store has a top-up offer')

// ---- a new customer tops up 1,000 and gets 150 ----
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector(tid('offers-bar'))
await cust.click(tid('offers-bar'))
await cust.waitForSelector(tid('offers-topup'))
await cust.locator(tid('offers-tier')).nth(1).click()
await cust.click(tid('offers-go'))
await cust.waitForURL(u => u.pathname === '/account/login')
const local9 = '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
await cust.fill('[data-testid=login-phone]', local9)
await cust.check('[data-testid=login-agree]')
await cust.click('[data-testid=login-send]')
await cust.waitForURL(u => /offers/.test(u.pathname))
await cust.waitForSelector(tid('offers-go'))
await cust.locator(tid('offers-tier')).nth(1).click()
await cust.click(tid('offers-go'))
await cust.waitForSelector(tid('topup-code-digits'))
const code = (await cust.locator(tid('topup-code-digits')).innerText()).replace(/\D/g, '')
await owner.goto(BASE + '/merchant/order/topup')
await owner.waitForSelector(tid('topup-desk'))
await owner.fill(tid('td-code'), code)
await owner.click(tid('td-find'))
await owner.waitForSelector(tid('td-confirm'))
await owner.click(tid('td-ok'))
await owner.waitForSelector(tid('td-done'))
await cust.waitForSelector(tid('topup-paid'), { timeout: 15000 })
await expectText(cust.locator(tid('offers-balance')), /1,?150/, 'the balance')
step('the customer topped up 1,000 and got 150')

// ---- checkout: the balance is the first way to pay, as cash and bonus ----
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
await cust.click('.item:has-text("卤肉饭") .stepper button.fill')
await cust.click('.cartbar .btn.primary')
await customerLogin(cust, null, { pickup: true })
await cust.waitForSelector(tid('use-credit'))
await expectText(cust.locator(tid('use-credit')), /1,?150/, 'the balance row')
await expectText(cust.locator(tid('credit-parts')), /现金\s*₱1,?000.*赠送\s*₱150/, 'cash and bonus apart')
await cust.waitForSelector(tid('credit-off'))
await expectText(cust.locator(tid('co-paywith')), /已用余额付清/, 'nothing left to pay at pickup')
await expectText(cust.locator(tid('co-rest')), /₱0/, 'what is left')
const payCard = cust.locator('.co-pay')
const rows = await payCard.evaluate(el => [...el.querySelectorAll('[data-testid=use-credit], [data-testid=co-paywith]')].map(x => x.dataset.testid))
expect(rows[0] === 'use-credit', 'the balance comes before paying at pickup: ' + rows.join(','))
await payCard.screenshot({ path: `${SHOTS}/bf01-checkout-balance.png` })
// leaving it out this time: the whole order is paid at pickup again
await cust.click(`${tid('use-credit')} input`)
await cust.waitForSelector(tid('co-rest'), { state: 'detached' })
await cust.click(`${tid('use-credit')} input`)
await cust.waitForSelector(tid('co-rest'))
step('checkout: store balance ₱1,150 first (cash ₱1,000 · bonus ₱150), nothing left at pickup')

// ---- a table: the cashier opens it, the signed-in phone orders ----
const pad = await open({ width: 1180, height: 820 })
await login(pad, 'cashier1')
await pad.goto(BASE + '/merchant/order/dine')
await pad.waitForSelector(tid('dine-desk'))
const free = (await api(pad, 'GET', '/merchant/branches/1/tables')).tables.filter(x => x.active && !x.session)
expect(free.length, 'needs a free table; reseed the database')
const table = free[0]
await pad.click(tid(`dd-table-${table.name}`))
await pad.click(tid('dd-guests-2'))
await pad.click(tid('dd-open-only'))
await pad.locator(`${tid(`dd-table-${table.name}`)}:not(.free)`).waitFor()
step(`table ${table.name} opened`)

await cust.goto(`${BASE}/t/${table.qr_token}`)
await cust.waitForSelector('.item')
// the template alone: not the shell's own page (its bar and "加载中") drawn with it (review R11 F02-1)
expect(await cust.locator('[data-test=table-own-page]').count() === 0, "the shell's own page is not drawn with the template")
await cust.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await cust.click('.dbar .btn.primary')
await cust.click('[data-test=send-batch]')
await cust.waitForSelector('[data-test=sent]')
// nothing is taken as the round goes to the kitchen
await cust.waitForSelector(tid('table-credit-pay'))
await expectText(cust.locator(tid('table-credit')), /我的店铺余额\s*₱1,?150/, 'the phone sees its balance')
await expectText(cust.locator(tid('table-credit-pay')), /用余额买单\s*₱69/, 'the button pays what the bill has to pay')
await cust.click(tid('table-credit-pay'))
await expectText(cust.locator(tid('table-credit-ask')), /₱69/, 'the amount to confirm')
await cust.locator('[data-hm=bill]').screenshot({ path: `${SHOTS}/bf02-table-confirm.png` })
await cust.click(tid('table-credit-ok'))
await cust.locator(tid('table-credit-paid')).filter({ hasText: '已用余额付清' }).waitFor()
await expectText(cust.locator(tid('table-credit-paid')), /已用余额付清\s*₱69/, 'paid')
await cust.waitForSelector(tid('credit-paid-line'))
await expectText(cust.locator(tid('due-line')), /₱0/, 'nothing to pay')
step('round 1 (₱69) paid from the balance on the phone')

// round 2: the bill grows, the balance pays what is left
await cust.click('.seg button:not([data-test=tab-bill])')
await cust.waitForSelector('.item')
await cust.click('.item:has-text("冰柠檬茶") .stepper button.fill')
await cust.click('.dbar .btn.primary')
await cust.click('[data-test=send-batch]')
await cust.waitForSelector('[data-test=sent]')
await cust.locator(tid('table-credit-paid')).filter({ hasText: '还要付' }).waitFor()
await expectText(cust.locator(tid('table-credit-paid')), /已用余额付\s*₱69.*还要付\s*₱69/, 'paid so far')
await expectText(cust.locator(tid('table-credit-pay')), /用余额付剩下的\s*₱69/, 'the rest')
await cust.locator('[data-hm=bill]').screenshot({ path: `${SHOTS}/bf03-table-rest.png` })
await cust.click(tid('table-credit-pay'))
await cust.click(tid('table-credit-ok'))
await cust.locator(tid('table-credit-paid')).filter({ hasText: '已用余额付清' }).waitFor()
await expectText(cust.locator(tid('table-credit-paid')), /已用余额付清\s*₱138/, 'all paid')
step('round 2 (₱69 more) paid from the balance too: ₱138 in all')

// ---- the cashier: the bill paid from the balance, nothing to take ----
const sid = (await api(pad, 'GET', '/merchant/branches/1/tables')).tables.find(x => x.id === table.id).session.id
const kitchen = await open({ width: 1280, height: 860 })
await login(kitchen, 'kitchen1', '/login?next=/work')
let bill = await api(pad, 'GET', `/merchant/table-sessions/${sid}`)
for (const it of bill.order.items) {
  if (it.needs_prep && it.prep_status !== 'ready' && it.prep_status !== 'cancelled') await api(kitchen, 'POST', `/kitchen/items/${it.id}/ready`, {})
}
bill = await api(pad, 'GET', `/merchant/table-sessions/${sid}`)
expect(bill.order.credit_paid === 13800 && bill.order.totals.total === 13800, `credit ${bill.order.credit_paid} of ${bill.order.totals.total}`)
await pad.click(tid(`dd-table-${table.name}`))
await pad.click(tid('dd-bill'))
await pad.waitForSelector(tid('dd-credit'))
await expectText(pad.locator(tid('dd-credit')), /₱138/, 'the panel shows the balance paid')
await expectText(pad.locator(tid('dd-due')), /₱0/, 'nothing to take')
expect(!(await pad.locator(tid('dd-use-credit')).count()), 'no balance button when all is paid')
// 顾客余额: the guest who paid from their phone, with what is left (§4.5)
await pad.waitForSelector(tid('dd-balance-guest'))
await expectText(pad.locator(tid('dd-balance-guest')), /已用余额付\s*₱138/, 'the guest at the top of the panel')
expect(!(await pad.locator(tid('dd-balance-pay')).count()), 'nothing left for the balance to pay')
await shot(pad, 'bf04-desk-paid')
const closed = await api(pad, 'POST', `/merchant/table-sessions/${sid}/close`,
  { expected_manifest_version: bill.order.manifest_version, amount_received: 0, pay_type: 'credit', expected_total: bill.order.totals.total })
expect(closed.status === 'closed' && closed.order.payment_status === 'paid', 'closed: ' + closed.status)
step(`the cashier sees ₱138 paid from the balance and closed table ${table.name}`)

// The lines under the number (its balance, "this number has an account")
// come in a moment after it is typed and push 客户来源 down: a press on 微信
// before they are in can land on the row above, and the order is then refused
// for 请选客户来源 (failed on CI this way). Pressed once the page stops moving.
async function pickSource() {
  await owner.waitForSelector(tid('mo-balance'))
  await owner.waitForSelector(tid('mo-phone-account'))
  // a line still coming in can move the row as it is pressed and the press
  // lands elsewhere, 微信 staying off (failed on CI again on 2026-12-22):
  // pressed again while it is off, three times at most (a press can only
  // turn it on while it is off)
  const on = `${tid('mo-src-wechat')}[aria-pressed=true]`
  for (let i = 0; i < 3 && !(await owner.locator(on).count()); i++) {
    await owner.click(tid('mo-src-wechat'))
    await owner.waitForSelector(on, { timeout: 3000 }).catch(() => {})
  }
  await owner.waitForSelector(on, { timeout: 1000 })
}

// ---- 第二批: the delivery desk (§4.6) ----
await owner.goto(BASE + '/merchant/order/delivery')
await owner.waitForSelector(tid('mo-pick'))
await owner.click(tid('mo-pickup'))
await owner.fill(tid('mo-phone'), local9)
await pickSource()
await expectText(owner.locator(tid('mo-balance')), /店铺余额\s*₱1,?012.*现金.*赠送/, 'the balance under the member')
// pressed, what they topped up and spent; closed, the order is as it was (brian 2026-12-29)
await owner.click(tid('mo-balance'))
await owner.waitForSelector(`${tid('cust-balance-row')}[data-kind=topup]`)
await expectText(owner.locator(tid('cust-balance-total')), /1,?012/, 'the same balance in the records')
await owner.screenshot({ path: `${SHOTS}/bf07b-desk-balance-history.png` })
await owner.keyboard.press('Escape')
await owner.waitForSelector(tid('cust-balance'), { state: 'detached' })
expect(await owner.locator(tid('mo-pay')).inputValue() === '-1', 'the balance first by default')
await expectText(owner.locator(`${tid('mo-pay')} option:checked`), /店铺余额优先.*到店付/, 'the pay list')
await owner.fill(tid('mo-pick'), 'b1')
await owner.waitForSelector(`${tid('mo-pick-drop')} .it.on:has-text("卤肉饭")`)
await owner.locator(tid('mo-pick')).press('Enter')
await owner.waitForFunction(() => /₱/.test(document.querySelector('[data-testid=mo-total]')?.textContent || ''))
await owner.waitForSelector(tid('mo-sum-credit'))
const total = Number((await owner.locator(tid('mo-total')).innerText()).replace(/[^\d.]/g, ''))
const cents = Math.round(total * 100)
await expectText(owner.locator(tid('mo-sum-credit')), new RegExp('−₱' + total), 'the balance pays it all')
await expectText(owner.locator(tid('mo-place')), /确认下单 · 余额付清/, 'the button')
// the customer's OK first: placing without the code asks for it
await owner.click(tid('mo-place'))
await owner.waitForSelector(tid('mo-credit-error'))
await owner.click(tid('mo-credit-send'))
await owner.waitForSelector(tid('mo-credit-sent'))
const devCode = await owner.locator(tid('mo-credit-code')).inputValue()
expect(/^\d{6}$/.test(devCode), 'the code (OTP_DEV_ECHO): ' + devCode)
await shot(owner, 'bf05-desk-balance-first')
// they have not read it out yet: placed now, the balance to come
await owner.check(tid('mo-credit-later'))
await owner.waitForSelector(tid('mo-sum-pending'))
await owner.click(tid('mo-place'))
await owner.click(tid('mo-ask-ok'))
await owner.waitForSelector(tid('mo-done'))
const placedNo = (await owner.locator(`${tid('mo-done')} h2`).innerText()).match(/[A-Z][A-Za-z]*-?[0-9]+/)[0]
await owner.click(tid('mo-next'))
step(`the delivery desk: 店铺余额 ₱1,012 under the member, 店铺余额优先 by default, order ${placedNo} placed 余额待确认`)

await owner.goto(BASE + '/merchant/orders')
const placed = (await api(owner, 'GET', '/merchant/branches/1/orders?scope=active')).orders.find(o => o.public_no === placedNo)
expect(placed && placed.credit_wanted === cents && !placed.credit_paid && placed.credit_verify_id, 'placed: ' + JSON.stringify(placed && { w: placed.credit_wanted, p: placed.credit_paid }))
await owner.waitForSelector(tid('credit-pending-tag'))
await owner.goto(`${BASE}/merchant/orders?order=${placed.id}`)
await owner.waitForSelector(tid('detail-credit-pending'))
await owner.click(tid('detail-more'))
await owner.screenshot({ path: `${process.env.SHOTS_DIR || 'e2e/shots'}/balance-first-more.png` })
await owner.click(tid('credit-spend-btn'))
await owner.waitForSelector(tid('credit-spend-before'))
expect(!(await owner.locator(tid('credit-spend-send')).isDisabled()), 'a new code can still be asked for')
await owner.fill(tid('credit-spend-code'), devCode)
await owner.click(tid('credit-spend-ok'))
await owner.waitForSelector(tid('credit-spend'), { state: 'detached' })
const paidNow = (await api(owner, 'GET', '/merchant/branches/1/orders?scope=active')).orders.find(o => o.id === placed.id)
expect(paidNow.credit_paid === cents && !paidNow.credit_wanted, 'paid from the balance: ' + paidNow.credit_paid)
await owner.waitForSelector(tid('detail-credit-pending'), { state: 'detached' })
step('the order\'s balance button took the code sent before and paid ₱' + total)

// 余额 on the customer's card opens their history: this order's payment on top, the top-ups under 充值 (brian 2026-12-29)
await owner.click(tid('od-balance'))
await owner.waitForSelector(tid('cust-balance-row'))
const top = await owner.locator(tid('cust-balance-row')).first().innerText()
expect(top.includes(placedNo) && top.replace(/,/g, '').includes('−₱' + total), 'the payment just made: ' + top)
const left = Number((await owner.innerText(tid('cust-balance-total'))).replace(/[^\d.]/g, ''))
expect(Math.round(left * 100) === 101200 - cents, 'what is left: ' + left)
await shot(owner, 'bf05b-balance-history')
await owner.click(tid('cust-balance-topup'))
expect(await owner.locator(`${tid('cust-balance-row')}[data-kind=topup]`).count() > 0 && await owner.locator(`${tid('cust-balance-row')}[data-kind=spend]`).count() === 0, 'only top-ups under 充值')
await owner.click(tid('cust-balance-close'))
await owner.waitForSelector(tid('cust-balance'), { state: 'detached' })
step('余额 on the order: the payment on top, the top-ups under 充值, ₱' + left + ' left')

// 外卖下单, the same customer found by member number: the balance beside the number, where 已找到会员 was; no last visit (brian 2027-01-02)
await owner.goto(BASE + '/merchant/order/delivery')
await owner.waitForSelector(tid('mo-member'))
await owner.fill(tid('mo-member'), String(placed.member_no))
await owner.press(tid('mo-member'), 'Enter')
const pill = owner.locator(`${tid('mo-found')} ${tid('mo-balance')}`)
await pill.waitFor()
const [noBox, pillBox] = [await owner.locator(`${tid('mo-found')} b`).first().boundingBox(), await pill.boundingBox()]
expect(pillBox.x > noBox.x && pillBox.y < noBox.y + noBox.height && noBox.y < pillBox.y + pillBox.height, 'the balance beside the member number: ' + JSON.stringify([noBox, pillBox]))
const card = await owner.innerText(tid('mo-found'))
expect(!/已找到会员|上次|常点/.test(card) && card.includes('本周'), 'the member card: ' + card)
await shot(owner, 'bf05c-member-card')
await pill.click()
await owner.waitForSelector(tid('cust-balance-row'))
await owner.keyboard.press('Escape')
await owner.waitForSelector(tid('cust-balance'), { state: 'detached' })
step('外卖下单: the balance beside the member number, and pressed it opens the records')

// ---- 第二批: another table, the cashier looks the number up (§4.5, Q9) ----
const free2 = (await api(pad, 'GET', '/merchant/branches/1/tables')).tables.filter(x => x.active && !x.session)
expect(free2.length, 'needs a free table; reseed the database')
const t2 = free2[0]
const opened = await api(pad, 'POST', `/merchant/tables/${t2.id}/open`, { guests: 2, tags: [] })
const round = await api(pad, 'POST', `/merchant/table-sessions/${opened.session_id}/batches`, { items: [{ item_id: 4, qty: 1 }] })   // seed: 卤肉饭
for (const it of round.order.items) if (it.needs_prep) await api(kitchen, 'POST', `/kitchen/items/${it.id}/ready`, {})
await pad.goto(BASE + '/merchant/order/dine')
await pad.waitForSelector(tid('dine-desk'))
await pad.click(tid(`dd-table-${t2.name}`))
await pad.click(tid('dd-bill'))
await pad.waitForSelector(tid('dd-pay-panel'))
await pad.click(tid('dd-balance-look'))
await pad.fill(tid('dd-balance-phone'), local9)
await pad.click(tid('dd-balance-lookup'))
await pad.waitForSelector(tid('dd-balance-looked'))
await expectText(pad.locator(tid('dd-balance-looked')), /顾客\s*\S+.*店铺余额\s*₱/s, 'the number looked up')
await pad.waitForSelector(tid('dd-balance-pay-looked'))
await shot(pad, 'bf06-desk-table-balance')
// checking out in cash: asked once, then it goes
await pad.click(tid('dd-close'))
await pad.waitForSelector(tid('dd-balance-ask'))
await expectText(pad.locator(tid('dd-balance-ask')), /有余额\s*₱.*这次不用余额/, 'asked once')
await pad.click(tid('dd-balance-ask-no'))
await pad.waitForSelector(tid('dd-closed'))
await pad.click(tid('dd-done'))
step(`table ${t2.name}: the cashier looked the number up, was asked once and checked out in cash`)

// ---- 第三批: the standing OK and the pay code (§4.7, Q7, Q8) ----
await cust.goto(BASE + '/me/store-credit/1')
await cust.waitForSelector(tid('credit-auto'))
await cust.fill(tid('credit-auto-cap'), '100')
await cust.click(tid('credit-auto-on'))
await cust.waitForSelector(tid('credit-auto-state'))
await expectText(cust.locator(tid('credit-auto-state')), /已打开.*₱100/, 'the standing OK')
async function deskOrder() {
  await owner.goto(BASE + '/merchant/order/delivery')
  await owner.waitForSelector(tid('mo-pick'))
  await owner.click(tid('mo-pickup'))
  await owner.fill(tid('mo-phone'), local9)
  await pickSource()
  await owner.fill(tid('mo-pick'), 'b1')
  await owner.waitForSelector(`${tid('mo-pick-drop')} .it.on:has-text("卤肉饭")`)
  await owner.locator(tid('mo-pick')).press('Enter')
  await owner.waitForFunction(() => /₱/.test(document.querySelector('[data-testid=mo-total]')?.textContent || ''))
  await owner.waitForSelector(tid('mo-sum-credit'))
}
async function placeDesk() {
  await owner.click(tid('mo-place'))
  await owner.click(tid('mo-ask-ok'))
  await owner.waitForSelector(tid('mo-done'))
  const no = (await owner.locator(`${tid('mo-done')} h2`).innerText()).match(/[A-Z][A-Za-z]*-?[0-9]+/)[0]
  await owner.click(tid('mo-next'))
  return (await api(owner, 'GET', '/merchant/branches/1/orders?scope=active')).orders.find(o => o.public_no === no)
}
await deskOrder()
await owner.waitForSelector(tid('mo-credit-auto'))
expect(await owner.locator(tid('mo-credit-how')).inputValue() === 'auto', 'the standing OK chosen by default')
await expectText(owner.locator(tid('mo-credit-auto')), /每单最多\s*₱100/, 'the standing OK at the desk')
await expectText(owner.locator(tid('mo-sum-credit')), /−₱100/, 'it pays ₱100')
await shot(owner, 'bf07-desk-standing-ok')
const autoPaid = await placeDesk()
expect(autoPaid && autoPaid.credit_paid === 10000, 'the standing OK paid ₱100: ' + (autoPaid && autoPaid.credit_paid))
step(`the delivery desk used the customer's standing OK: ₱100 of order ${autoPaid.public_no}, no code`)

// the pay code: shown on the phone, typed at the desk
await cust.goto(BASE + '/me/store-credit/1')
await cust.click(tid('credit-paycode-show'))
await cust.waitForSelector(tid('credit-paycode-digits'))
const payCode = (await cust.locator(tid('credit-paycode-digits')).innerText()).replace(/\D/g, '')
expect(/^\d{6}$/.test(payCode), 'the pay code: ' + payCode)
await shot(cust, 'bf08-customer-pay-code')
await deskOrder()
await owner.selectOption(tid('mo-credit-how'), 'pay')
await owner.fill(tid('mo-credit-paycode'), payCode)
const payTotal = Math.round(Number((await owner.locator(tid('mo-total')).innerText()).replace(/[^\d.]/g, '')) * 100)
const byCode = await placeDesk()
expect(byCode && byCode.credit_paid === payTotal, `the pay code paid ${byCode && byCode.credit_paid}, want ${payTotal}`)
await cust.reload()
await cust.waitForSelector(tid('credit-auto-use'))
await expectText(cust.locator(tid('credit-auto-use')).first(), new RegExp(autoPaid.public_no + '.*−₱100'), 'the use listed')
step(`the customer's pay code paid order ${byCode.public_no}; their page lists the ₱100 taken without a code`)

// ---- review 21f1e0c F02-3, F02-5: with a discount chosen (saved at checkout only) the
// button says what the balance pays and that is what is taken; the discount stays ----
const free3 = (await api(pad, 'GET', '/merchant/branches/1/tables')).tables.filter(x => x.active && !x.session)
expect(free3.length, 'needs a free table; reseed the database')
const t3 = free3[0]
const opened3 = await api(pad, 'POST', `/merchant/tables/${t3.id}/open`, { guests: 2, tags: [] })
const round3 = await api(pad, 'POST', `/merchant/table-sessions/${opened3.session_id}/batches`, { items: [{ item_id: 4, qty: 2 }] })   // seed: 卤肉饭
for (const it of round3.order.items) if (it.needs_prep) await api(kitchen, 'POST', `/kitchen/items/${it.id}/ready`, {})
const whole = round3.order.totals.total
await owner.goto(BASE + '/merchant/order/dine')
await owner.waitForSelector(tid('dine-desk'))
await owner.click(tid(`dd-table-${t3.name}`))
await owner.click(tid('dd-bill'))
await owner.waitForSelector(tid('dd-pay-panel'))
await owner.click(tid('dd-adj'))
await owner.waitForSelector(tid('adj-sheet'))
await owner.locator(tid('adj-pct')).nth(1).click() // 9 折
if (await owner.locator(tid('adj-reason')).count()) await owner.locator(tid('adj-reason')).first().click()
await owner.waitForSelector(tid('adj-apply') + ':not([disabled])')
await owner.click(tid('adj-apply'))
await owner.waitForSelector(tid('adj-sheet'), { state: 'detached' })
const minor = async (loc) => Math.round(Number((await loc.innerText()).replace(/^.*₱/s, '').replace(/[^\d.]/g, '')) * 100)
const cut = await minor(owner.locator(tid('dd-due')))
expect(cut > 0 && cut < whole, `9 折 of ₱${whole / 100} to take: ₱${cut / 100}`)
await owner.click(tid('dd-balance-look'))
await owner.fill(tid('dd-balance-phone'), local9)
await owner.click(tid('dd-balance-lookup'))
await owner.waitForSelector(tid('dd-balance-pay-looked'))
expect(await minor(owner.locator(tid('dd-balance-pay-looked'))) === cut, 'the button says the discounted amount')
await owner.click(tid('dd-balance-pay-looked'))
await owner.waitForSelector(tid('dd-balance-how'))
await owner.click(tid('dd-balance-paycode'))
await owner.waitForSelector(tid('credit-spend'))
expect(await minor(owner.locator(tid('credit-spend-amount'))) === cut, 'the dialog says the same amount')
await cust.goto(BASE + '/me/store-credit/1')
await cust.click(tid('credit-paycode-show'))
await cust.waitForSelector(tid('credit-paycode-digits'))
await owner.fill(tid('credit-spend-paycode'), (await cust.locator(tid('credit-paycode-digits')).innerText()).replace(/\D/g, ''))
await shot(owner, 'bf09-table-discount-balance')
await owner.click(tid('credit-spend-ok'))
await owner.waitForSelector(tid('credit-spend'), { state: 'detached' })
// exactly that was taken, the discount is still chosen, nothing is left to take
await owner.waitForSelector(tid('dd-credit'))
expect(await minor(owner.locator(tid('dd-credit'))) === cut, 'the bill says what the balance paid')
await owner.waitForSelector(tid('dd-due'))
await expectText(owner.locator(tid('dd-due')), /₱0(\.00)?\s*$/, 'nothing left to take with the discount kept')
expect((await owner.locator(tid('dd-adj')).getAttribute('class')).includes('set'), 'the discount is still chosen')
expect(!(await owner.locator(tid('dd-balance-pay-looked')).count()), 'no button to pay from the balance again')
const mid = (await api(owner, 'GET', `/merchant/table-sessions/${opened3.session_id}`)).order
expect(mid.credit_paid === cut && mid.totals.total === whole, `the balance paid ₱${mid.credit_paid / 100} of a bill saved as ₱${mid.totals.total / 100}`)
await owner.click(tid('dd-close'))
await owner.waitForSelector(tid('dd-closed'))
const closed3 = (await api(owner, 'GET', `/merchant/table-sessions/${opened3.session_id}`)).order
expect(closed3.totals.total === cut && closed3.credit_paid === cut && closed3.payment_status === 'paid',
  `closed at ₱${closed3.totals.total / 100}, ₱${closed3.credit_paid / 100} from the balance`)
await owner.click(tid('dd-done'))
step(`table ${t3.name}: 9 折 chosen, the balance paid the ₱${cut / 100} the button said, the discount stayed and the table closed with nothing more to take`)

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('balance first e2e passed')
})().catch(async e => { console.error(e); await shotAll(); process.exit(1) })
