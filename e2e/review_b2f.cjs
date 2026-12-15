// Review 5b80f72, batch 2 (balances and the books), the pages (PR 下), in a
// real browser. The owner of the demo store:
//  - 店铺余额: a limit being typed stays when other days are looked at
//    (F01-10: every load wrote the saved limit over it); "5oo" is told so and
//    nothing is sent (it went out as null, and the server took it for 0);
//  - 员工 → 奖惩, a new fine: 10.05 typed, the 5 rubbed out and a 7 typed is
//    10.07 (F09b-17: "10.0" was written over with "10", and the 7 made 107);
//    申请设置: the same in a limit that may be left open;
//  - 员工 → 月结单: last month asked for, then this month, last month's
//    answer coming late: the sheet on the page is this month's (F09b-3: the
//    late answer was shown under this month's box, and settled as this month);
//  - 收货 against an order of 10 at ₱50, in the grid: the price box emptied,
//    the line is still ₱500 and so is the total (F05a-10: the page counted
//    the line at nothing while the server booked the order's price).
// Nothing is saved: the limits stay, no letter is sent, the order is closed with nothing taken in.
// Usage: BASE_URL=http://localhost:8080 node e2e/review_b2f.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
try {
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  const tid = s => `[data-testid="${s}"]`
  const step = s => console.log('✓ ' + s)
  const shot = name => page.screenshot({ path: `${SHOTS}/${name}.png` })
  const ok = (cond, what) => { if (!cond) throw new Error(what) }
  const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
  const api = (method, path, body) => page.evaluate(async ([method, path, body]) => {
    const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json',
      'Idempotency-Key': 'b2f-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
    return { status: r.status, body: await r.json().catch(() => null) }
  }, [method, path, body])
  const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
  const base = '/merchant/branches/1'
  const parts = {}

  await page.goto(BASE + '/login')
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', 'owner1')
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().includes('/auth/login') && r.request().method() === 'POST')
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 6) break
    await page.waitForTimeout(10000)
  }
  await page.waitForURL(u => !/\/login$/.test(u.pathname))

  // ---- 店铺余额: the limit being typed stays; "5oo" is no limit ----
  parts.limits = async () => {
    await page.goto(BASE + '/merchant/credit')
    await page.waitForSelector(tid('credit-over'))
    await page.waitForFunction(sel => document.querySelector(sel).value !== '', tid('credit-over'))
    const saved = await page.inputValue(tid('credit-over'))
    const puts = []
    page.on('request', r => { if (r.method() === 'PUT' && r.url().includes('/credit-limits')) puts.push(r.postData()) })
    await page.fill(tid('credit-over'), '777')
    const again = page.waitForResponse(r => r.url().includes(`${base}/credit?`) && r.request().method() === 'GET')
    const from = page.locator('.ox-acts input[type=date]').first()
    const day = await from.inputValue()
    const d = new Date(day + 'T00:00:00Z'); d.setUTCDate(d.getUTCDate() - 1)
    await from.fill(d.toISOString().slice(0, 10))
    await again
    await page.waitForTimeout(300)
    expect(await page.inputValue(tid('credit-over')), '777', 'the limit being typed, after other days were looked at')
    await page.fill(tid('credit-over'), '5oo')
    await page.click(tid('credit-limits-save'))
    await page.locator('.banner.bad', { hasText: '限额要填数字' }).waitFor()
    expect(puts.length, 0, 'limits sent for "5oo"')
    await shot('b2f-01-limit')
    await page.reload()
    await page.waitForFunction(sel => document.querySelector(sel)?.value !== '', tid('credit-over'))
    expect(await page.inputValue(tid('credit-over')), saved, 'the saved limit, untouched')
    step(`店铺余额: 777 typed stays while other days load; "5oo" is refused on the page and nothing is sent; the limit is still ${saved}`)

  }

  // ---- a new fine: 10.05, the 5 rubbed out, a 7: 10.07 ----
  parts.amounts = async () => {
    await page.goto(BASE + '/merchant/requests?tab=discipline')
    await page.waitForSelector(tid('jg-tab'))
    await page.click(tid('jg-new-fine'))
    await page.waitForSelector(`${tid('jg-form')}[data-kind=fine]`)
    await page.click(`${tid('jg-money')} [data-how=cash]`)
    await page.click(tid('jg-amount'))
    for (const k of ['1', '0', '.', '0', '5', 'Backspace', '7']) await page.keyboard.press(k)
    expect(await page.inputValue(tid('jg-amount')), '10.07', 'a fine of 10.05 put right to 10.07')
    await shot('b2f-02-amount')
    // a limit that may be left open: the same, and empty is still empty
    await page.click('[data-tab=settings]')
    await page.waitForSelector(tid('rq-s-owner-over'))
    const over0 = await page.inputValue(tid('rq-s-owner-over'))
    await page.fill(tid('rq-s-owner-over'), '')
    await page.click(tid('rq-s-owner-over'))
    for (const k of ['2', '5', '0', '.', '0', '5', 'Backspace', '7']) await page.keyboard.press(k)
    expect(await page.inputValue(tid('rq-s-owner-over')), '250.07', 'a limit of 250.05 put right to 250.07')
    await page.fill(tid('rq-s-owner-over'), '')
    expect(await page.inputValue(tid('rq-s-owner-over')), '', 'the limit left open')
    step(`a fine typed 10.05 and put right reads 10.07, a limit 250.07 (it was ${over0 || 'open'}; nothing saved)`)

  }

  // ---- 月结单: last month's answer comes late; the sheet is this month's ----
  parts.payroll = async () => {
    await page.goto(BASE + '/merchant/requests?tab=payroll')
    await page.waitForSelector(tid('payroll-deducted'))
    const cur = await page.inputValue(tid('payroll-month'))
    const [y, m] = cur.split('-').map(Number)
    const prev = m === 1 ? `${y - 1}-12` : `${y}-${String(m - 1).padStart(2, '0')}`
    const mine = await page.locator(tid('payroll-deducted')).innerText()
    let late = null
    await page.route(u => u.pathname.endsWith('/payroll') && u.searchParams.get('month') === prev && !u.searchParams.get('format'), async route => {
      const res = await route.fetch()
      const body = await res.json()
      body.deducted = 1234500
      late = new Promise(done => setTimeout(async () => { await route.fulfill({ response: res, json: body }); done() }, 1500))
    })
    const thisMonth = page.waitForResponse(r => new URL(r.url()).pathname.endsWith('/payroll') && r.url().includes(`month=${cur}`))
    await page.fill(tid('payroll-month'), prev)
    await page.fill(tid('payroll-month'), cur)
    await thisMonth
    for (let i = 0; i < 40 && !late; i++) await page.waitForTimeout(100)
    ok(late, 'last month was not asked for')
    await late
    await page.waitForTimeout(400)
    expect(await page.inputValue(tid('payroll-month')), cur, 'the month in the box')
    const shownNow = await page.locator(tid('payroll-deducted')).innerText()
    ok(!shownNow.includes('12,345'), `the sheet under ${cur} is last month's, come late: ${shownNow}`)
    expect(shownNow, mine, `the sheet of ${cur}`)
    await page.unroute(() => true)
    await shot('b2f-03-payroll')
    step(`月结单: ${prev} asked for and then ${cur}; ${prev}'s answer came 1.5 s late and the sheet is still ${cur}'s (${shownNow})`)

  }

  // ---- 收货 against an order: the price box emptied is still the order's price ----
  parts.receive = async () => {
    const tag = String(Date.now()).slice(-5)
    const M = 1000
    const item = must(await api('POST', `${base}/stock/items`, { class: 'raw', name: `E2E 奶盖粉 ${tag}`, unit: 'g',
      units: [{ name: '盒', factor: 1000 * M, buy_default: true }] }), 'the stock item')
    const supplier = must(await api('POST', `${base}/stock/suppliers`, { name: `E2E 月结供应商 ${tag}`, terms: 'month', terms_days: 30 }), 'the supplier').id
    const order = must(await api('POST', `${base}/stock/orders`, { supplier_id: supplier,
      lines: [{ stock_item_id: item.id, unit_id: item.units[0].id, unit_qty: 10 * M, price: 5000 }] }), 'the order')
    must(await api('POST', `${base}/stock/orders/${order.id}/send`), 'the order sent')
    await page.goto(BASE + '/merchant/stock/receive')
    await page.locator(`${tid('stock-waiting')} [data-doc="${order.no}"] [data-act=receive]`).click()
    const form = page.locator(`${tid('receive-form')}[data-mode=grid][data-order="${order.no}"]`)
    await form.waitFor()
    const row = form.locator(`${tid('receive-grid')} tr[data-row="0"]`)
    expect(await row.locator(tid('grid-price')).inputValue(), '50', 'the order’s price to start with')
    expect(await row.locator(tid('grid-amount')).innerText(), '₱500', '10 × ₱50')
    await row.locator(tid('grid-price')).click()
    await page.keyboard.press('Control+A')
    await page.keyboard.press('Backspace')
    expect(await row.locator(tid('grid-price')).inputValue(), '', 'the box emptied')
    expect(await row.locator(tid('grid-amount')).innerText(), '₱500', 'the line with its price box emptied')
    expect(await form.locator(tid('receive-total')).innerText(), '合计 ₱500', 'the total with the price box emptied')
    await row.locator(tid('grid-came')).click()
    expect(await row.locator(tid('grid-price')).inputValue(), '50', 'the box left: the order’s price again')
    await shot('b2f-04-receive')
    // a price of its own still counts
    await row.locator(tid('grid-price')).click()
    await page.keyboard.press('Control+A')
    await page.keyboard.type('55')
    expect(await row.locator(tid('grid-amount')).innerText(), '₱550', '10 × ₱55, the note’s price')
    must(await api('POST', `${base}/stock/orders/${order.id}/close`), 'the order closed')
    step(`${order.no} (10 盒 at ₱50): the price box emptied, the line and the total stay ₱500 and the box shows 50 again; ₱55 typed makes ₱550; the order closed`)
  }

  // B2F_ONLY=limits|amounts|payroll|receive runs one part
  for (const [name, run] of Object.entries(parts)) if (!process.env.B2F_ONLY || process.env.B2F_ONLY === name) await run()

  if (errors.length) throw new Error('browser errors:\n' + errors.join('\n'))
  console.log('review_b2f: all passed')
} catch (e) {
  console.error('FAILED:', e.message)
  if (errors.length) console.error(errors.join('\n'))
  process.exitCode = 1
} finally {
  await browser.close()
}
})()
