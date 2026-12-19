// Money paid in advance beyond what the order came to (docs/PRICING_CHECK.md
// P6, codex review 979ad91 N3): a staff pickup paid in advance has an item
// taken off, so the order page says how much to give back, but only once
// the customer has the order; it is cancelled, the whole amount is owed and
// the staff record it went back. A rejected one shows on the cash page and
// is recorded there; the reconciliation lists it apart from the takings.
// Usage: BASE_URL=http://localhost:8080 node e2e/overpaid.cjs   (needs seed data)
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

const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: Number(process.env.DPR || 1), locale: 'zh-CN',
  ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
const page = await ctx.newPage()
page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
page.on('dialog', d => d.accept('顾客不要了'))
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
const bid = String((await call('GET', '/auth/me')).body.roles[0].branch_id)
const menu = (await call('GET', `/merchant/branches/${bid}/menu`)).body
const items = menu.categories.flatMap(c => c.items).filter(i => i.published && i.pickup_available !== false && !(i.groups ?? []).some(g => g.min_select > 0))
expect(items.length >= 2, 'two items to order')
const opts = (await call('GET', `/merchant/branches/${bid}/pay-options`)).body
const channel = (opts?.channels ?? []).find(c => c.enabled !== false)
const pay = channel ? { type: 'online', channel_id: channel.id } : { type: 'cash' }

async function placePrepaid(phone, accept = true) {
  const r = await call('POST', `/merchant/branches/${bid}/staff-orders`, {
    member: { phone, source: 'wechat', name: `E2E ${phone.slice(-3)}` },
    service_type: 'pickup', items: [{ item_id: items[0].id, qty: 1 }, { item_id: items[1].id, qty: 1 }], accept, pay,
  }, { 'Idempotency-Key': 'op-' + uniq + '-' + Math.random() })
  expect(r.body?.order, 'could not place an order: ' + JSON.stringify(r.body))
  expect(r.body.order.payment_status === 'paid', 'paid in advance: ' + r.body.order.payment_status)
  return r.body.order
}

// ---- an item taken off before the customer collects ----
let o = await placePrepaid(`+63917${uniq}`)
const paidIn = o.totals.total
const second = o.items.find(i => i.item_id === items[1].id)
const v = await call('POST', `/merchant/order-items/${second.id}/void`, { reason_kind: 'customer', reason: '不要了', expected_version: o.version })
expect(v.status === 200, 'void: ' + JSON.stringify(v.body))
o = v.body.order
const owed = paidIn - o.totals.total
expect(owed > 0 && o.overpaid_owed === owed && !o.overpaid_open, `owed ${o.overpaid_owed}, open ${o.overpaid_open}; want ${owed}, not yet`)
await page.goto(BASE + `/merchant/orders?order=${o.id}`)
await page.waitForSelector(tid('overpaid-owed'))
const text = await page.locator(tid('overpaid-owed')).innerText()
expect(/多收/.test(text) && /顾客取走或送达后/.test(text), 'the order page says it goes back later: ' + text)
expect(await page.locator(tid('overpaid-btn')).count() === 0, 'no "given back" before the customer has it')
await page.locator(tid('overpaid-owed')).scrollIntoViewIfNeeded()
await shot('overpaid-1-not-yet')
step(`item taken off: the order page says ${(owed / 100).toFixed(2)} goes back once collected`)

// ---- cancelled: all of it goes back, recorded from the order page ----
await page.click(tid('detail-more'))
await page.click(tid('cancel-order'))
await page.fill(`${tid('reason-sheet')} textarea`, '顾客不要了')
await page.click(tid('reason-go'))
await page.locator('#desk-order-detail').waitFor({ state: 'hidden' })
await page.click('.seg button:nth-child(2)')
await page.click(`.ord:has-text("${o.public_no}")`)
await page.waitForSelector(tid('overpaid-btn'))
const all = await page.locator(tid('overpaid-owed')).innerText()
expect(/订单已取消/.test(all), 'cancelled: ' + all)
await page.locator(tid('overpaid-owed')).scrollIntoViewIfNeeded()
await shot('overpaid-2-cancelled')
await page.click(tid('overpaid-btn'))
await page.waitForSelector(tid('overpaid-sheet'))
const okText = await page.locator(tid('overpaid-ok')).innerText()
expect(okText.includes(amt(paidIn)), 'the button shows all that was paid in advance: ' + okText)
await page.fill(tid('overpaid-note'), '当面退回')
await shot('overpaid-3-sheet')
await page.click(tid('overpaid-ok'))
await page.waitForSelector(tid('overpaid-row'))
expect(await page.locator(tid('overpaid-owed')).count() === 0, 'nothing owed after it went back')
const row = await page.locator(tid('overpaid-row')).innerText()
expect(row.includes(amt(paidIn)) && row.includes('当面退回'), 'the record: ' + row)
await shot('overpaid-4-recorded')
step(`cancelled: all ${(paidIn / 100).toFixed(2)} recorded as given back`)

// ---- rejected: on the cash page ----
const r = await placePrepaid(`+63918${uniq}`, false)
const rj = await call('POST', `/merchant/orders/${r.id}/reject`, { expected_version: r.version, reason: '售罄' })
expect(rj.status === 200, 'reject: ' + JSON.stringify(rj.body))
await page.goto(BASE + '/merchant/cash')
await page.waitForSelector(tid('overpaid-list'))
const line = page.locator(`${tid('overpaid-cash-row')}:has-text("${r.public_no}")`)
await line.waitFor()
await shot('overpaid-5-cash-page', true)
await line.locator(tid('overpaid-cash-btn')).click()
await page.waitForSelector(tid('overpaid-sheet'))
await page.click(tid('overpaid-ok'))
await page.waitForSelector(`${tid('overpaid-list')} .banner.ok`)
expect(await page.locator(`${tid('overpaid-cash-row')}:has-text("${r.public_no}")`).count() === 0, 'gone from the cash page once given back')
step('rejected: recorded from the cash page, gone from the list')

// ---- the reconciliation lists it apart from the takings ----
await page.goto(BASE + '/merchant/reconcile')
await page.waitForSelector(tid('rc-overpaid'))
await page.locator(tid('rc-overpaid')).scrollIntoViewIfNeeded()
await shot('overpaid-6-reconcile')
step('the reconciliation shows what was taken in too much and given back')

// ---- on a phone ----
await page.setViewportSize({ width: 390, height: 844 })
await page.goto(BASE + `/merchant/orders?order=${o.id}`)
await page.click('.seg button:nth-child(2)')
await page.click(`.ord:has-text("${o.public_no}")`)
await page.waitForSelector(tid('overpaid-row'))
expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), 'the order page fits a phone')
await page.locator(tid('overpaid-row')).scrollIntoViewIfNeeded()
await shot('overpaid-7-phone')
step('fits a phone')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('overpaid: all good')
})().catch(e => { console.error(e); process.exit(1) })
