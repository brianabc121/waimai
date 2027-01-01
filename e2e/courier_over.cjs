// What an outside courier handed over too much, in a real browser
// (docs/PRICING_CHECK.md PS12; brian 2026-12-23): a cash-on-delivery order
// leaves with a courier that hands the store what is to collect at the
// door; on the way the address moves at a lower fee typed, so the courier
// handed over more than the order comes to. The edit says so before it is
// saved, the order page and the dispatch desk show it but nothing can be
// recorded before the courier delivered; marked delivered, the desk says to
// give it back, the order page records part of it and the cash page the
// rest; the reconciliation lists it apart from the takings.
// Usage: BASE_URL=http://localhost:8080 node e2e/courier_over.cjs   (needs seed data)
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
// how the pages show an amount: 248 or 139.50
const amt = v => (v / 100).toFixed(2).replace(/\.00$/, '')
const dialogs = []

const ctx = await browser.newContext({ viewport: { width: 1600, height: 950 }, deviceScaleFactor: Number(process.env.DPR || 1), locale: 'zh-CN',
  ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
const page = await ctx.newPage()
page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
page.on('dialog', d => { dialogs.push(d.message()); return d.accept() })
await page.goto(BASE + '/login')
await page.fill('input[autocomplete=username]', 'owner1')
await page.fill('input[type=password]', 'demo1234')
await page.click('button.primary')
await page.waitForURL(u => !/\/login$/.test(u.pathname))
const shot = (name, full = false) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: full })

const call = (method, path, body, headers = {}) => page.evaluate(async ([method, path, body, headers]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'fetch', ...headers },
    body: body ? JSON.stringify(body) : undefined, credentials: 'include' })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body, headers])
const key = () => ({ 'Idempotency-Key': 'co-' + uniq + '-' + Math.random() })
const bid = String((await call('GET', '/auth/me')).body.roles[0].branch_id)
const menu = (await call('GET', `/merchant/branches/${bid}/menu`)).body
// bottled water needs no cooking: packed straight away
const item = menu.categories.flatMap(c => c.items).find(i => /瓶装水/.test(i.name))
expect(item, 'bottled water to order')

// ---- cash on delivery, packed, out with a courier that hands over what is to collect ----
const placed = await call('POST', `/merchant/branches/${bid}/staff-orders`, {
  member: { phone: `+63917${uniq}`, source: 'wechat', name: 'E2E 跑腿多交', address_line: 'Ayala Tower One', lat: 14.5547, lng: 121.0244, pin_source: 'staff' },
  service_type: 'delivery', accept: true, items: [{ item_id: item.id, qty: 1 }] }, key())
let o = placed.body?.order
expect(o?.payment_status === 'unpaid' && o.totals.delivery_fee >= 2000, 'cash on delivery with a fee of 20.00 or more: ' + JSON.stringify(placed.body).slice(0, 300))
const ready = await call('POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: o.manifest_version })
expect(ready.status === 200, 'packed: ' + JSON.stringify(ready.body))
o = (await call('GET', `/merchant/orders/${o.id}`)).body
const handed = o.cash_due ?? o.due
const out = await call('POST', `/merchant/orders/${o.id}/courier`, { service: 'Lalamove', rider: 'Rico', fee: 0, hand: true, due: handed })
expect(out.status === 200 && out.body.payment_status === 'paid' && !out.body.courier_over, 'with the courier, paid, nothing too much: ' + JSON.stringify(out.body).slice(0, 300))
o = out.body
step(`${o.public_no} left with a courier that handed over ${amt(handed)}`)

// ---- on the way the address moves at a fee typed 10.00 lower: the quote says whose money it is ----
const lower = 1000
const move = { address_line: 'Ayala Tower Two', lat: 14.5551, lng: 121.0247, pin_source: 'staff', delivery_fee: o.totals.delivery_fee - lower, reason: 'call' }
const q = await call('POST', `/merchant/orders/${o.id}/details/quote`, move)
expect(q.status === 200 && q.body.money?.courier_over_to === lower && q.body.money.courier_over_from === 0 && q.body.money.overpaid_to === 0,
  'the quote says the courier handed over 10.00 too much: ' + JSON.stringify(q.body).slice(0, 400))
const moved = await call('POST', `/merchant/orders/${o.id}/details`, move, key())
expect(moved.status === 200, 'moved: ' + JSON.stringify(moved.body).slice(0, 300))
o = moved.body
expect(o.totals.total === handed - lower && o.payment_status === 'paid' && o.courier_over === lower && o.courier_over_owed === lower && !o.courier_over_open &&
  !o.overpaid_owed, `lowered on the way: total ${o.totals.total} ${o.payment_status}, the courier's ${o.courier_over} owed ${o.courier_over_owed} open ${o.courier_over_open}`)
const early = await call('POST', `/merchant/orders/${o.id}/overpaid-refunds`, { to: 'courier' }, key())
expect(early.status === 409 && early.body?.error?.code === 'OVERPAID_NOT_YET', 'nothing recorded before the courier delivered: ' + JSON.stringify(early.body))

// the order page: whose money, how much, and no button yet
await page.goto(BASE + `/merchant/orders?order=${o.id}`)
await page.waitForSelector(tid('courier-over-owed'))
let text = await page.locator(tid('courier-over-owed')).innerText()
expect(text.includes('跑腿多交了') && text.includes(amt(lower)) && text.includes('Lalamove') && text.includes(amt(handed)) && /送达后用现金退给跑腿/.test(text),
  'the order page says what goes back to the courier, later: ' + text)
expect(await page.locator(tid('courier-over-btn')).count() === 0, 'no "given back to courier" before it delivered')
expect(await page.locator(tid('overpaid-owed')).count() === 0, 'nothing is the customer\'s')
await page.locator(tid('courier-over-owed')).scrollIntoViewIfNeeded()
await shot('courier-over-1-not-yet')
step(`a lower fee typed on the way: the order page says ${amt(lower)} goes back to the courier once delivered`)

// ---- the dispatch desk: a tag on the order, said again when it is marked delivered ----
await page.goto(BASE + '/merchant/dispatch')
const row = page.locator(`[data-col=right][data-order="${o.public_no}"]`)
await row.locator(tid('dp-courier-over')).waitFor()
text = await row.locator(tid('dp-courier-over')).innerText()
expect(text.includes('跑腿多交') && text.includes(amt(lower)), 'the desk\'s tag: ' + text)
await row.scrollIntoViewIfNeeded()
await shot('courier-over-2-desk')
dialogs.length = 0
await row.locator(tid('dp-courier-done')).click()
await page.waitForFunction(s => [...document.querySelectorAll('body *')].some(e => e.children.length === 0 && e.textContent.includes(s)), '已退给跑腿')
expect(dialogs.length === 1 && dialogs[0].includes('多交了') && dialogs[0].includes(amt(lower)), 'the question before it is marked delivered: ' + JSON.stringify(dialogs))
await shot('courier-over-3-desk-delivered')
o = (await call('GET', `/merchant/orders/${o.id}`)).body
expect(o.fulfillment_status === 'delivered' && o.courier_over_open && o.courier_over_owed === lower, `delivered: ${o.fulfillment_status}, open ${o.courier_over_open}, owed ${o.courier_over_owed}`)
step('marked delivered on the desk: it says to give the money back to the courier')

// ---- the cash page lists it; 4.00 is recorded there, with a note ----
await page.goto(BASE + '/merchant/cash')
await page.waitForSelector(tid('courier-over-list'))
const line = page.locator(`${tid('courier-over-cash-row')}:has-text("${o.public_no}")`)
await line.waitFor()
text = await line.innerText()
expect(text.includes('Lalamove') && text.includes(amt(handed)) && text.includes(amt(handed - lower)) && text.includes(amt(lower)), 'the cash page\'s line: ' + text)
await shot('courier-over-4-cash-page', true)
await line.locator(tid('courier-over-cash-btn')).click()
await page.waitForSelector(tid('overpaid-sheet'))
text = await page.locator(tid('overpaid-sheet')).innerText()
expect(text.includes('退跑腿多交的钱') && text.includes('不用退给顾客'), 'the sheet is the courier\'s: ' + text)
await page.fill(tid('overpaid-amount'), '4')
await page.fill(tid('overpaid-note'), '先退 4 块')
await shot('courier-over-5-sheet')
await page.click(tid('overpaid-ok'))
await page.waitForSelector(`${tid('courier-over-list')} .banner.ok`)
text = await page.locator(`${tid('courier-over-list')} .banner.ok`).innerText()
expect(text.includes('已记录退给跑腿') && text.includes(amt(400)), 'recorded on the cash page: ' + text)
// the banner comes first, the list is read again after it (CashView gave): wait for the row to say what went back
await line.filter({ hasText: '已退跑腿' }).waitFor()
expect((await line.innerText()).includes(amt(lower - 400)), 'the rest is still listed: ' + await line.innerText())
step('the cash page lists it: 4.00 recorded as given back to the courier, 6.00 left')

// ---- the reconciliation: apart from the takings, in the drawer until it went back ----
await page.goto(BASE + '/merchant/reconcile')
await page.waitForSelector(tid('rc-courier-over'))
text = await page.locator(tid('rc-courier-over')).innerText()
expect(text.includes('跑腿多交') && text.includes('不算营业额') && text.includes('还要退跑腿'), 'the reconciliation: ' + text)
await page.waitForSelector(tid('rc-cash-courier-over'))
await page.locator(tid('rc-courier-over')).scrollIntoViewIfNeeded()
await shot('courier-over-6-reconcile', true)
step('the reconciliation lists what couriers handed over too much apart from the takings')

// ---- the rest from the order page (a delivered order is in the history) ----
await page.goto(BASE + '/merchant/orders')
await page.click('.seg button:nth-child(2)')
await page.click(`.ord:has-text("${o.public_no}")`)
await page.waitForSelector(tid('courier-over-btn'))
expect((await page.locator(tid('courier-over-row')).innerText()).includes('先退 4 块'), 'the first part shows on the order')
await page.click(tid('courier-over-btn'))
await page.waitForSelector(tid('overpaid-sheet'))
text = await page.locator(tid('overpaid-ok')).innerText()
expect(text.includes(amt(lower - 400)), 'the button shows the rest: ' + text)
await page.click(tid('overpaid-ok'))
await page.locator(tid('courier-over-owed')).waitFor({ state: 'detached' })
expect(await page.locator(tid('courier-over-row')).count() === 2, 'two records on the order')
await page.locator(tid('courier-over')).scrollIntoViewIfNeeded()
await shot('courier-over-7-recorded')
o = (await call('GET', `/merchant/orders/${o.id}`)).body
expect(o.courier_over_back === lower && o.courier_over_owed === 0 && o.courier_over_refunds.length === 2 && !(o.overpaid_refunds ?? []).length,
  `all back: ${o.courier_over_back} owed ${o.courier_over_owed}, ${o.courier_over_refunds.length} records`)
const again = await call('POST', `/merchant/orders/${o.id}/overpaid-refunds`, { to: 'courier' }, key())
expect(again.status === 409 && again.body?.error?.code === 'NOT_OVERPAID', 'nothing more to give back: ' + JSON.stringify(again.body))
const cash = (await call('GET', `/merchant/branches/${bid}/cash-collections`)).body
expect(!(cash.overpaid ?? []).some(x => x.order_id === o.id), 'gone from the cash page')
step('the rest recorded from the order page: nothing owed, gone from the cash page')

expect(errors.length === 0, 'page errors:\n' + errors.join('\n'))
await browser.close()
console.log('courier_over: all passed')

})().catch(e => { console.error(e); process.exit(1) })
