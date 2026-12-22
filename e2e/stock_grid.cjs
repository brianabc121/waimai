// Goods in on a computer, as a grid (docs/INVENTORY_FORM_DESIGN.md §14) and
// the back office's 收货入库 page (§7), in a real browser. The owner writes a
// receipt from the keyboard alone: types part of a name and Enter picks it,
// Enter goes on to the quantity, "3×4" makes 12, the price starts from what
// the supplier was paid last (₱100) and ₱115 is marked 15% dearer, F8
// copies the row above, a row with no price is not sent until ticked 送的,
// Ctrl+Enter sends it; the page's total is what the server took in. Against
// an order of 10 bags 8 came and 1 is refused, written in the grid; the
// receipt waits on the right to be looked at, the text for the supplier is
// made, the order is closed; the month's deliveries say 0 of 1 as ordered,
// ₱300.00 off. Narrower than 1024 px the receipt is cards again, and the
// cards or the grid stay as chosen.
// Usage: BASE_URL=http://localhost:8080 node e2e/stock_grid.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user, next = '') {
  await page.goto(BASE + '/login' + next)
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().endsWith('/auth/login'))
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 5) return
    await page.waitForTimeout(7000)
  }
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json',
    'Idempotency-Key': 'kg-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }

const tag = String(Date.now()).slice(-5)
const TARO = `E2E 芋圆粉 ${tag}`
const COCO = `E2E 椰果 ${tag}`
const CUPS = `E2E 纸杯 ${tag}`
const LIN = `E2E 林记 ${tag}`
const DAIRY = `E2E 乳品 ${tag}`
const base = '/merchant/branches/1'
const M = 1000 // quantities are in thousandths of the base unit

const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')

// ---- taro by the bag, coconut by the tin, cups given; 林记 was paid ₱100 a bag ----
const taro = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: TARO, unit: 'g',
  units: [{ name: '袋', factor: 1000 * M, buy_default: true }] }), 'the taro')
const bag = taro.units[0].id
must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: COCO, unit: '罐' }), 'the coconut')
must(await api(owner, 'POST', `${base}/stock/items`, { class: 'pack', name: CUPS, unit: 'pc' }), 'the cups')
const lin = must(await api(owner, 'POST', `${base}/stock/suppliers`, { name: LIN, terms: 'cash' }), '林记').id
const dairy = must(await api(owner, 'POST', `${base}/stock/suppliers`, { name: DAIRY, terms: 'month', terms_days: 30 }), 'the dairy').id
must(await api(owner, 'POST', `${base}/stock/receipts`, { supplier_id: lin, lines: [{ stock_item_id: taro.id, unit_id: bag, unit_qty: 1 * M, price: 10000 }] }), 'the last time')
step(`${TARO} by the bag (₱100 from ${LIN} last time), ${COCO}, ${CUPS}`)

// ---- the grid, from the keyboard ----
await owner.goto(BASE + '/merchant/stock/receive')
await owner.locator(tid('receipts-panel')).waitFor()
await owner.click(tid('stock-receive'))
const page = owner.locator(`${tid('receive-form')}[data-mode=grid]`)
await page.waitFor()
const prices = owner.waitForResponse(r => r.url().includes('/stock/last-prices?supplier_id='))
await page.locator(tid('receive-supplier-pick')).selectOption({ label: LIN })
await prices
const grid = page.locator(tid('receive-grid'))
const cell = (r, c) => grid.locator(`tr[data-row="${r}"] ${tid(c)}`)
const key = (k) => owner.keyboard.press(k)
await cell(0, 'grid-item').click()
await owner.keyboard.type(`芋圆粉 ${tag}`)
await grid.locator(`${tid('grid-hits')} li[data-item="${TARO}"]`).waitFor()
await key('Enter')
await owner.waitForFunction(() => document.activeElement?.getAttribute('data-testid') === 'grid-qty')
await owner.keyboard.type('3×4')
await key('Enter')
expect(await cell(0, 'grid-price').inputValue(), '100', '林记’s last price, filled in')
expect(await cell(0, 'grid-qty').inputValue(), '12', '3×4 is 12')
await owner.keyboard.type('115')
await key('Enter')
await page.locator(`${tid('grid-watch-item')}:has-text("贵 15%")`).waitFor()
// row 2 added by Enter: the coconut, 2+0.5 tins at ₱20
await owner.waitForFunction(() => document.activeElement?.closest('tr')?.getAttribute('data-row') === '1')
await owner.keyboard.type(`椰果 ${tag}`)
await key('Enter')
await owner.keyboard.type('2+0.5')
await key('Enter')
await owner.keyboard.type('20')
await key('Enter')
// row 3: F8 copies the row above, cell by cell
await key('F8')
expect(await cell(2, 'grid-item').inputValue(), COCO, 'F8 copied the coconut')
await key('Enter')
await key('F8')
expect(await cell(2, 'grid-qty').inputValue(), '2.5', 'F8 copied 2.5')
await key('Enter')
await owner.keyboard.type('20')
await key('Enter')
// row 4: cups with no price
await owner.keyboard.type(`纸杯 ${tag}`)
await key('Enter')
await owner.keyboard.type('100')
await key('Enter')
await key('Control+Enter')
await page.locator(`${tid('receive-error')}:has-text("单价")`).waitFor()
await page.locator(`${tid('grid-watch-item')}:has-text("单价没填")`).click()
await owner.waitForFunction(() => document.activeElement?.closest('tr')?.getAttribute('data-row') === '3')
await cell(3, 'grid-gift').check()
expect(await page.locator(tid('receive-total')).innerText(), '合计 ₱1,480', 'the page’s total: 12 × 115 + 2.5 × 20 × 2')
await shot(owner, 'kg00-grid')
// a sum that makes no number stays in its cell, marked, while rows come and go,
// and the page is not sent until it is put right (review 21f1e0c F05a+F05b-2)
await cell(0, 'grid-qty').click()
await owner.keyboard.type('12×')
await cell(1, 'grid-qty').click()
await grid.locator('tr[data-row="0"] td.bad').waitFor()
expect(await cell(0, 'grid-qty').inputValue(), '12×', 'what was typed stays in its cell')
const rowsThen = await grid.locator(tid('grid-row')).count()
await page.locator(tid('receive-add')).click()
await owner.waitForFunction(n => document.querySelectorAll('[data-testid="receive-grid"] [data-testid="grid-row"]').length > n, rowsThen)
expect(await grid.locator('tr[data-row="0"] td.bad').count(), 1, 'the mark is still there after a row was added')
expect(await cell(0, 'grid-qty').inputValue(), '12×', 'and what was typed with it')
await cell(1, 'grid-qty').click()
await key('Control+Enter')
await owner.waitForFunction(() => document.activeElement?.closest('tr')?.getAttribute('data-row') === '0' && document.activeElement?.getAttribute('data-testid') === 'grid-qty')
expect(await owner.locator(`${tid('stock-notice')}:has-text("RK-")`).count(), 0, 'not sent with a cell that makes no number')
await owner.keyboard.press('Control+a')
await owner.keyboard.type('12')
await cell(1, 'grid-qty').click()
await grid.locator('tr[data-row="0"] td.bad').waitFor({ state: 'detached' })
expect(await page.locator(tid('receive-total')).innerText(), '合计 ₱1,480', 'the total as before')
await key('Control+Enter')
await owner.locator(`${tid('stock-notice')}:has-text("RK-")`).waitFor()
const rk = (await owner.locator(tid('stock-notice')).innerText()).match(/RK-\d+/)[0]
const doc = (await api(owner, 'GET', `${base}/stock/receipts`)).body.docs.find(d => d.no === rk)
expect(doc.total, 148000, 'the server took in what the page said')
expect(doc.lines.length, 4, 'four rows')
expect(doc.lines[0].unit_qty, 12 * M, '12 bags')
expect(doc.lines[0].price, 11500, 'at ₱115')
expect(doc.lines[3].gift, true, 'the cups were given')
step(`${rk}: written from the keyboard (search, Enter, 3×4, F8, Ctrl+Enter), ₱1,480.00 on the page and on the server`)

// ---- 收货要你看的: dearer and given; looked at ----
const look = owner.locator(`${tid('look-card')}[data-doc="${rk}"]`)
await look.waitFor()
await look.locator(':text("比上次贵 15%")').waitFor()
await look.locator(':text("是送的")').waitFor()
await look.locator('[data-act=seen]').click()
await look.waitFor({ state: 'detached' })
await owner.locator(`${tid('stock-receipts')} tr[data-doc="${rk}"] ${tid('receipt-up')}`).waitFor()
await owner.locator(`${tid('receipts-tabs')} [data-tab=gift]`).click()
await owner.locator(`${tid('stock-receipts')} tr[data-doc="${rk}"]`).waitFor()
await owner.locator(`${tid('receipts-tabs')} [data-tab=all]`).click()
step(`${rk} waited on the right (15% dearer, given), looked at once`)

// ---- against an order of 10 bags: 8 came, 1 refused, in the grid ----
const order = must(await api(owner, 'POST', `${base}/stock/orders`, { supplier_id: dairy,
  lines: [{ stock_item_id: taro.id, unit_id: bag, unit_qty: 10 * M, price: 10000 }] }), 'the order')
must(await api(owner, 'POST', `${base}/stock/orders/${order.id}/send`), 'sent')
await owner.reload()
await owner.locator(`${tid('stock-waiting')} [data-doc="${order.no}"] [data-act=receive]`).click()
const op = owner.locator(`${tid('receive-form')}[data-mode=grid][data-order="${order.no}"]`)
await op.waitFor()
const og = op.locator(tid('receive-grid'))
expect(await og.locator(`tr[data-row="0"] ${tid('grid-came')}`).inputValue(), '10', 'as ordered to start with')
await og.locator(`tr[data-row="0"] ${tid('grid-came')}`).click()
await owner.keyboard.type('8')
await key('ArrowRight')
await owner.keyboard.type('1')
await og.locator(`tr[data-row="0"] ${tid('grid-short')}:has-text("2")`).waitFor()
await og.locator(`tr[data-row="0"] ${tid('grid-in')}:has-text("7")`).waitFor()
await op.locator(tid('receive-rest')).waitFor()
await shot(owner, 'kg01-order-grid')
await key('Control+Enter')
await op.locator(tid('receive-done')).waitFor()
await op.locator(tid('receive-done-ok')).click()
await owner.locator(`${tid('stock-notice')}:has-text("RK-")`).waitFor()
const rk2 = (await owner.locator(tid('stock-notice')).innerText()).match(/RK-\d+/)[0]
const d2 = (await api(owner, 'GET', `${base}/stock/receipts`)).body.docs.find(d => d.no === rk2)
expect(d2.lines[0].unit_qty, 7 * M, '7 bags in')
expect(d2.lines[0].short, 2000 * M, '2 bags short')
expect(d2.lines[0].rejected, 1000 * M, 'a bag refused')
expect(d2.lines[0].reject_reason, 'broken', 'the first reason')
expect(d2.due_on.length, 10, 'due on the month’s day')
step(`${rk2} against ${order.no}: 8 came, 1 refused in the grid; 7 bags in, 2 short`)

// ---- the supplier told, the order closed, the month's deliveries ----
const l2 = owner.locator(`${tid('look-card')}[data-doc="${rk2}"]`)
await l2.waitFor()
await l2.locator(':text("少送 2 袋")').waitFor()
await l2.locator('[data-act=send]').click()
const text = await l2.locator(tid('look-text')).inputValue()
ok(text.includes(rk2) && text.includes('少送 2 袋') && text.includes('拒收 1 袋'), `the text for the supplier: ${text}`)
await shot(owner, 'kg02-look')
await l2.locator('[data-act=close]').click()
await owner.locator(`${tid('receipts-notice')}:has-text("${order.no}")`).waitFor()
const po = (await api(owner, 'GET', `${base}/stock/orders`)).body.docs.find(d => d.no === order.no)
expect(po.status, 'closed', 'the order closed')
const row = owner.locator(`${tid('delivery-row')}[data-supplier="${DAIRY}"]`)
expect(await row.locator(tid('delivery-exact')).innerText(), '0 / 1', 'not as ordered')
expect(await row.locator(tid('delivery-off')).innerText(), '₱300', '3 bags off at ₱100')
step(`the dairy told what was short and refused, ${order.no} closed; this month 0 of 1 as ordered, ₱300.00 off`)

// ---- narrower than a computer: the cards; the choice is kept ----
await owner.setViewportSize({ width: 900, height: 900 })
await owner.click(tid('stock-receive'))
const cards = owner.locator(tid('receive-form'))
await cards.waitFor()
ok(await cards.getAttribute('data-mode') !== 'grid', 'cards below 1024 px')
await owner.keyboard.press('Escape')
await owner.reload()
await owner.setViewportSize({ width: 1440, height: 900 })
await owner.click(tid('stock-receive'))
await page.waitFor()
await page.locator(tid('receive-mode-cards')).click()
await owner.locator(`${tid('receive-form')}:not([data-mode=grid])`).waitFor()
await owner.reload()
await owner.click(tid('stock-receive'))
await owner.locator(`${tid('receive-form')}:not([data-mode=grid])`).waitFor()
await owner.locator(tid('receive-mode-grid')).click()
await page.waitFor()
step('below 1024 px the cards; grid or cards stay as chosen')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('stock grid e2e passed')

})().catch(e => { console.error(e); process.exit(1) })
