// Inventory, fourth batch (docs/INVENTORY_DESIGN.md §14.2, 效果图 08), in a
// real browser: a chicken leg counted at 20 (₱18.00 each), 30 more in at
// ₱19.00 (₱18.60 on average), 10 鸡腿饭 sold (one leg each, ₱186.00), one
// spilled (₱18.60), then counted 2 short (₱37.20). 报表 → 理论 vs 实际 shows
// it should have used 10 (₱186.00), it used 13 (₱241.80), 1 was written
// down and 2 nobody can explain (₱37.20, 18.2% of the 11 it should have used:
// red). 进销存 adds up for the day; 商品成本和毛利 has the 10 meals at
// ₱186.00 of cost; 损耗 has the spilled leg; 进货和进价 has the leg's price
// 5.6% up. Each one downloads as Excel.
// Usage: BASE_URL=http://localhost:8080 node e2e/stock_report.cjs   (needs seed data)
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
    'Idempotency-Key': 'kr-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }

const tag = String(Date.now()).slice(-5)
const LEG = `E2E 鸡腿 ${tag}`
const MEAL = `E2E 鸡腿饭 ${tag}`
const base = '/merchant/branches/1'
const M = 1000 // quantities are in thousandths of the base unit

const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')

// ---- the leg, a count sheet for it, counted at 20 ----
const leg = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: LEG, unit: '个' }), 'the leg').id
must(await api(owner, 'POST', `${base}/stock/receipts`, { supplier_name: 'E2E 鸡肉档', lines: [{ stock_item_id: leg, unit_qty: 20 * M, amount: 36000 }] }), 'in 20')
const sheet = must(await api(owner, 'POST', `${base}/stock/count-sheets`, { name: `E2E 报表 ${tag}`, item_ids: [leg], blind: false, auto_post: true }), 'the sheet')
async function count(less) {
  const c = must(await api(owner, 'POST', `${base}/stock/counts`, { sheet_id: sheet.id }), 'a count')
  // what is there: the book and what orders took that the kitchen has not made
  const lv = (await api(owner, 'GET', `${base}/stock`)).body.items.find(x => x.id === leg).level
  const there = lv.qty + (lv.pending ?? 0) - less * M
  must(await api(owner, 'PUT', `${base}/stock/counts/${c.id}/lines/${leg}`, { qty: there }), 'counted')
  let done = must(await api(owner, 'POST', `${base}/stock/counts/${c.id}/submit`), 'handed in')
  // over the store's line it waits: the owner takes it
  if (done.status === 'submitted') done = must(await api(owner, 'POST', `${base}/stock/counts/${c.id}/post`), 'taken')
  expect(done.status, 'posted', 'the count takes effect')
  return done
}
const first = await count(0)

// ---- 30 more in, 10 meals sold, one spilled, counted 2 short ----
must(await api(owner, 'POST', `${base}/stock/receipts`, { supplier_name: 'E2E 鸡肉档', lines: [{ stock_item_id: leg, unit_qty: 30 * M, amount: 57000 }] }), 'in 30')
const menu = must(await api(owner, 'GET', `${base}/menu`), 'the menu')
const meal = must(await api(owner, 'POST', `${base}/items`, { category_id: menu.categories[0].id, name: MEAL, price: 15000, published: true,
  needs_prep: true, pickup_available: true, delivery_available: true }), 'the meal').id
must(await api(owner, 'PUT', `${base}/items/${meal}/stock`, { mode: 'recipe', lines: [{ stock_item_id: leg, qty: M }] }), 'its recipe')
const order = must(await api(owner, 'POST', `${base}/staff-orders`, { member: { phone: '+6391755' + tag, source: 'wechat', name: 'E2E 报表' },
  service_type: 'pickup', items: [{ item_id: meal, qty: 10 }], accept: true }), '10 meals').order
const reasons = must(await api(owner, 'GET', `${base}/stock/waste-reasons`), 'the reasons').reasons
const spilled = reasons.find(r => r.code === 'spilled')
must(await api(owner, 'POST', `${base}/stock/wastes`, { reason_id: spilled.id, lines: [{ stock_item_id: leg, unit_qty: M }] }), 'one spilled')
const second = await count(2)
const book = (await api(owner, 'GET', `${base}/stock`)).body.items.find(x => x.id === leg).level
expect(book.qty, 37 * M, 'the book after the counts')
expect(book.amount, 68820, 'what the legs are worth: 930.00 − 186.00 − 18.60 − 37.20')
step(`${LEG}: counted 20 (${first.no}), 30 more in, ${order.public_no} sold 10 ${MEAL}, 1 spilled, counted 2 short (${second.no}): 37 left, ₱688.20`)

// ---- 报表 → 理论 vs 实际 ----
await owner.click(tid('nav-stock'))
await owner.click(tid('nav-stock-report'))
await owner.waitForURL('**/merchant/stock/report')
await owner.locator(tid('stock-report')).waitFor()
const row = owner.locator(`${tid('gap-row')}[data-stock="${LEG}"]`)
await row.waitFor()
const gap = must(await api(owner, 'GET', `${base}/stock/report/gap`), 'the gap')
expect(gap.from.id, first.id, 'from the first count')
expect(gap.to.id, second.id, 'to the second')
const g = gap.rows.find(r => r.stock_item_id === leg)
for (const [k, q, a] of [['open', 20, 36000], ['in', 30, 57000], ['close', 37, 68820], ['theory', 10, 18600], ['actual', 13, 24180],
  ['waste', 1, 1860], ['unknown', 2, 3720]]) {
  expect(g[k].qty, q * M, `${k} quantity`)
  expect(g[k].amount, a, `${k} amount`)
}
expect(g.pct_bp, 1818, '2 of the 11 it should have used')
ok(g.flag, 'over 5%: red')
ok(await row.evaluate(e => e.classList.contains('flag')), 'the row is red')
expect((await row.locator(tid('gap-unknown-qty')).innerText()).trim(), '+2 个', 'the row says 2 unexplained')
expect(await row.locator(tid('gap-pct')).innerText(), '18.2%', 'and 18.2%')
ok(gap.sales > 0 && gap.theory_bp > 0 && gap.actual_bp >= gap.theory_bp, 'the cost rates: ' + JSON.stringify([gap.sales, gap.theory_bp, gap.actual_bp]))
await owner.locator(tid('gap-fall')).waitFor()
expect(await owner.locator(`${tid('gap-weeks')} tbody tr`).count(), 1, 'one span between the sheet’s counts')
ok((await owner.locator(tid('gap-how')).innerText()).includes(LEG), 'where to look first: the leg')
await shot(owner, 'kr01-gap')
step('理论 vs 实际: should have used 10 (₱186.00), used 13 (₱241.80), 1 written down, 2 unexplained (₱37.20, 18.2%, red)')

// a row opens its moves
await row.click()
await owner.waitForURL(/\/merchant\/stock\/moves\?item=/)
await owner.locator(`${tid('stock-moves')} tr[data-kind=count_loss][data-stock="${LEG}"]`).waitFor()
await owner.goBack()
await owner.locator(tid('stock-report')).waitFor()

// ---- 进销存 of this week ----
await owner.click('.ox-tabs.sub [data-view=flow]')
const frow = owner.locator(`${tid('flow-row')}[data-stock="${LEG}"]`)
await frow.waitFor()
const flow = must(await api(owner, 'GET', `${base}/stock/report/flow`), 'the flow')
const f = flow.rows.find(r => r.stock_item_id === leg)
for (const [c, q, a] of [['in', 50, 93000], ['sale', -10, -18600], ['waste', -1, -1860], ['count', -2, -3720]]) {
  expect(f.cols[c].qty, q * M, `进销存 ${c}`)
  expect(f.cols[c].amount, a, `进销存 ${c} amount`)
}
expect(f.open.qty, 0, 'nothing before the week')
expect(f.close.amount, 68820, 'closing at ₱688.20')
for (const r of flow.rows) {
  const sum = flow.cols.reduce((s, c) => s + r.cols[c].amount, r.open.amount)
  expect(sum, r.close.amount, `KC13 ${r.name}`)
}
ok((await frow.locator(tid('flow-close')).innerText()).includes('37'), 'the row closes at 37')
await owner.click('.chips [data-period=last_week]')
await owner.waitForURL(/p=last_week/)
await owner.locator(`${tid('flow-row')}[data-stock="${LEG}"]`).waitFor({ state: 'detached' })
await owner.click('.chips [data-period=this_week]')
await frow.waitFor()
await shot(owner, 'kr02-flow')
step('进销存: in 50, sold 10, spilled 1, counted 2 short, 37 left; every row adds up (KC13); last week has none of it')

// ---- 商品成本和毛利 ----
await owner.click('.ox-tabs.sub [data-view=margin]')
const mrow = owner.locator(`${tid('margin-row')}[data-item="${MEAL}"]`)
await mrow.waitFor()
const mg = must(await api(owner, 'GET', `${base}/stock/report/margin`), 'the margins')
const m = mg.rows.find(r => r.item_id === meal)
expect(m.qty, 10, 'ten meals')
expect(m.sold_cost, 18600, 'they took ₱186.00 of legs')
expect(m.cost, 1860, 'a meal costs ₱18.60 now')
expect(m.margin, m.sales - 18600, 'the margin')
await shot(owner, 'kr03-margin')
step(`商品成本和毛利: ${MEAL} × 10, cost ₱186.00, sales ₱${m.sales / 100} before tax`)

// ---- 损耗, 进货和进价 ----
await owner.click('.ox-tabs.sub [data-view=waste]')
await owner.locator(`${tid('rw-items')} [data-stock="${LEG}"]`).waitFor()
await owner.click('.ox-tabs.sub [data-view=buy]')
const prow = owner.locator(`${tid('rb-price')}[data-stock="${LEG}"]`)
await prow.waitFor()
expect(await prow.locator(tid('rb-change')).innerText(), '+5.6%', '₱18.00 then ₱19.00')
await shot(owner, 'kr04-buy')
step('损耗 has the spilled leg; 进货和进价 has the leg 5.6% dearer')

// ---- Excel ----
for (const v of ['gap', 'flow', 'margin', 'waste', 'buy']) {
  await owner.click(`.ox-tabs.sub [data-view=${v}]`)
  const href = await owner.locator(tid('report-export')).getAttribute('href')
  const r = await owner.request.get(BASE + href)
  expect(r.status(), 200, `the ${v} sheet`)
  ok(/spreadsheetml/.test(r.headers()['content-type'] ?? ''), `the ${v} sheet is Excel`)
}
step('each report downloads as Excel')

ok(!errors.length, 'browser errors:\n' + errors.join('\n'))
await browser.close()
console.log('stock reports: all good')
})().catch(e => { console.error(e); process.exit(1) })
