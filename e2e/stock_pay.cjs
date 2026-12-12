// Inventory, third batch, second part (docs/INVENTORY_DESIGN.md §9.5, §9.7,
// §20.4), in a real browser: sugar bought at the market is paid on the spot
// from the drawer as it comes in (₱120, nothing owed); a supplier paid by the
// month is owed ₱400 for two receipts; on its book the owner writes ₱20 off,
// pays the ₱380 by transfer with both receipts ticked, undoes it (paid
// wrong) and pays it from the drawer instead; the month's statement has it
// all and is copied for the supplier; the reconciliation has ₱500 more paid
// from the drawer for goods. The sugar short at the market goes to the cook
// (让员工去买): the cook's purchase request opens filled in, the owner
// approves it, and what was bought is taken in with it (一并入库), owing no
// supplier.
// Usage: BASE_URL=http://localhost:8080 node e2e/stock_pay.cjs   (needs seed data)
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
  // the back office's receipts as cards here (e2e/stock_grid.cjs writes them in the grid)
  await ctx.addInitScript(() => { try { localStorage.setItem('kc.grid', 'cards') } catch { /* none */ } })
  await ctx.grantPermissions(['clipboard-read', 'clipboard-write'])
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
    'Idempotency-Key': 'kp-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = async (p, what) => { const r = await p; if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }

const tag = String(Date.now()).slice(-5)
const SUGAR = `E2E 白糖 ${tag}`
const SUP = `E2E 糖业 ${tag}`
const MARKET = '菜市场 / 零买'
const base = '/merchant/branches/1'
const M = 1000 // quantities are in thousandths of the base unit

const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')
const cook = await open({ width: 390, height: 844 })
await login(cook, 'kitchen1', '?next=/work')
await cook.waitForURL('**/work**')
const today = (await must(api(cook, 'GET', '/work/requests?branch=1'), 'the cook\'s requests')).today
const recon = async () => (await must(api(owner, 'GET', `${base}/reconcile?from=${today}&to=${today}`), 'reconcile'))
const drawerPaid = (r) => (r.suppliers?.pay_cash ?? 0) - (r.suppliers?.pay_back ?? 0)
const before = await recon()
const suppliers = async () => (await must(api(owner, 'GET', `${base}/stock/suppliers`), 'suppliers')).suppliers
const supplier = async (name) => (await suppliers()).find(s => name === MARKET ? s.market : s.name === name)
const sugarOf = async () => (await must(api(owner, 'GET', `${base}/stock`), 'overview')).items.find(x => x.name === SUGAR)

// ---- sugar bought by the kg, 2 kg its alert, 5 kg its par, the market's ----
const made = await must(api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: SUGAR, unit: 'g',
  units: [{ name: 'kg', factor: 1000 * M, buy_default: true }], alert_qty: 2000 * M, par_qty: 5000 * M }), 'the sugar')
const kg = made.units[0].id
const market = await supplier(MARKET)
await must(api(owner, 'PUT', `${base}/stock/suppliers/${market.id}`, { ...market, items: [
  ...market.items.map(x => ({ stock_item_id: x.stock_item_id, code: x.code, name: x.name, unit_id: x.unit_id, min_qty: x.min_qty, main: x.main })),
  { stock_item_id: made.id, unit_id: kg, main: true }] }), 'the market sells sugar')
const sup = await must(api(owner, 'POST', `${base}/stock/suppliers`, { name: SUP, terms: 'month', terms_days: 30 }), 'the sugar supplier')
step('sugar by the kg, bought at the market; a sugar supplier paid by the month')

// ---- 让员工去买: the market's sugar to the cook ----
const cookId = (await must(api(owner, 'GET', `${base}/staff`), 'staff')).staff.find(x => x.username === 'kitchen1').id
await owner.goto(BASE + '/merchant/stock/buy')
const grp = owner.locator(`${tid('suggest-group')}[data-supplier="${MARKET}"]`)
await grp.locator(`${tid('suggest-line')}[data-stock="${SUGAR}"]`).waitFor()
await grp.locator(tid('suggest-ask')).click()
const af = owner.locator(tid('ask-form'))
await af.waitFor()
await af.locator(tid('ask-who')).selectOption(String(cookId))
ok((await af.locator(tid('ask-title')).inputValue()).includes(SUGAR), 'what to buy is filled in')
const what = `${SUGAR} 5 kg`
await af.locator(tid('ask-title')).fill(what)
await af.locator(tid('ask-amount')).fill('300')
await shot(owner, 'kp01-ask')
await af.locator(tid('ask-send')).click()
await owner.locator(`${tid('buy-notice')}:has-text("已发给")`).waitFor()
step('the owner sends the cook to the market for the sugar')

// the push opens the purchase filled in
await cook.goto(BASE + '/work?' + new URLSearchParams({ tab: 'me', buy: '1', title: what, amount: '30000', vendor: '菜市场' }))
await cook.locator(`${tid('rq-sheet')}[data-view=form] ${tid('buy-form')}`).waitFor()
expect(await cook.locator(tid('buy-what')).inputValue(), what, 'what to buy, filled in')
expect(await cook.locator(tid('buy-amount')).inputValue(), '300', 'about how much, filled in')
await shot(cook, 'kp02-cook-buy')
const sent = cook.waitForResponse(r => /\/work\/requests\b/.test(r.url()) && r.request().method() === 'POST')
await cook.click(tid('rq-send'))
const rq = await (await sent).json()
ok(/^CG-/.test(rq.no), 'a purchase is CG-: ' + rq.no)
await must(api(owner, 'POST', `${base}/requests/${rq.id}/decide`, { action: 'approve', note: '' }), 'approve')
step(`the cook's ${rq.no} opened filled in; the owner approves it`)

// ---- 一并入库: what the cook bought, taken in with the purchase ----
const dueBefore = (await supplier(MARKET)).due ?? 0
await owner.goto(BASE + '/merchant/stock/receive')
await owner.click(tid('stock-receive'))
const bf = owner.locator(tid('receive-form'))
await bf.waitFor()
await bf.locator(tid('receive-supplier-pick')).selectOption('-1')
await bf.locator(tid('receive-purchase')).selectOption(String(rq.id))
await bf.locator(tid('receive-item')).selectOption({ label: SUGAR })
await bf.locator(tid('receive-qty')).fill('5')
await bf.locator(tid('receive-price')).fill('60')
ok(!(await bf.locator(tid('receive-pay')).count()), 'nothing to pay: the money is the purchase\'s')
await shot(owner, 'kp03-with-purchase')
await bf.locator(tid('receive-post')).click()
const inWith = owner.locator(`${tid('stock-notice')}:has-text("已入库")`)
await inWith.waitFor()
const rkBuy = (await inWith.textContent()).match(/RK-\d+/)[0]
const doc = (await must(api(owner, 'GET', `${base}/stock/receipts`), 'receipts')).docs.find(d => d.no === rkBuy)
expect(doc.staff_request_id, rq.id, 'taken in with the purchase')
ok(doc.supplier_name.startsWith(rq.no), 'its source is the purchase: ' + doc.supplier_name)
expect((await supplier(MARKET)).due ?? 0, dueBefore, 'no supplier is owed for it')
expect((await sugarOf()).level.qty, 5000 * M, '5 kg on the book')
expect((await must(api(owner, 'GET', `${base}/stock/staff-purchases`), 'waiting')).purchases.some(p => p.id === rq.id), false, 'taken in once')
step(`${rkBuy} took the cook's 5 kg in with ${rq.no}, owing no supplier`)

// ---- the market paid on the spot from the drawer ----
await owner.click(tid('stock-receive'))
const mf = owner.locator(tid('receive-form'))
await mf.waitFor()
await mf.locator(tid('receive-supplier-pick')).selectOption({ label: MARKET })
await mf.locator(tid('receive-item')).selectOption({ label: SUGAR })
await mf.locator(tid('receive-qty')).fill('2')
await mf.locator(tid('receive-price')).fill('60')
ok(await mf.locator(tid('receive-pay-on')).isChecked(), 'a market buy is paid on the spot')
expect(await mf.locator(tid('receive-pay-way')).inputValue(), 'cash', 'from the drawer')
await shot(owner, 'kp04-paid-on-spot')
await mf.locator(tid('receive-post')).click()
const inMkt = owner.locator(`${tid('stock-notice')}:has-text("已入库"):not(:has-text("${rkBuy}"))`)
await inMkt.waitFor()
const rkMkt = (await inMkt.textContent()).match(/RK-\d+/)[0]
const paidDoc = (await must(api(owner, 'GET', `${base}/stock/receipts`), 'receipts')).docs.find(d => d.no === rkMkt)
expect(paidDoc.paid, 12000, '₱120 paid with it')
expect((await supplier(MARKET)).due ?? 0, dueBefore, 'paid: nothing owed')
step(`${rkMkt}: 2 kg at the market, ₱120 paid from the drawer on the spot`)

// ---- the monthly supplier: ₱400 owed, ₱20 off, ₱380 paid ----
for (const qty of [5, 3]) {
  await must(api(owner, 'POST', `${base}/stock/receipts`, { supplier_id: sup.id, lines: [{ stock_item_id: made.id, unit_id: kg, unit_qty: qty * M, price: 5000 }] }), 'a receipt')
}
expect((await supplier(SUP)).due, 40000, '₱250 and ₱150 owed')
await owner.goto(BASE + '/merchant/stock/buy?v=dues')
const row = owner.locator(`${tid('due-row')}[data-supplier="${SUP}"]`)
await row.locator(`${tid('due-amount')}:has-text("400")`).waitFor()
await row.locator('[data-act=book]').click()
const bk = owner.locator(tid('supplier-book'))
await bk.locator(tid('book-bill')).first().waitFor()
expect(await bk.locator(tid('book-bill')).count(), 2, 'two receipts not paid')
await bk.locator(tid('book-discount')).click()
await bk.locator(`${tid('money-form')}[data-kind=discount]`).waitFor()
await bk.locator(tid('money-amount')).fill('20')
await bk.locator(tid('money-save')).click()
await bk.locator(`${tid('book-notice')}:has-text("已折让")`).waitFor()
expect((await supplier(SUP)).due, 38000, '₱20 written off')

await bk.locator(tid('book-pay')).click()
const pf = bk.locator(`${tid('money-form')}[data-kind=pay]`)
await pf.waitFor()
expect(await pf.locator(tid('money-amount')).inputValue(), '380', 'all that is owed')
expect(await pf.locator(`${tid('money-bill')} input:checked`).count(), 2, 'both receipts ticked')
await pf.locator(tid('money-way')).selectOption('bank')
await pf.locator(tid('money-ref')).fill('GCash 0917')
await shot(owner, 'kp05-pay')
await pf.locator(tid('money-save')).click()
await bk.locator(`${tid('book-notice')}:has-text("已付")`).waitFor()
expect((await supplier(SUP)).due, 0, 'paid off')
await bk.locator(`${tid('book-move')}[data-way=bank] [data-act=undo]`).click()
await bk.locator(`${tid('book-notice')}:has-text("已撤销")`).waitFor()
expect((await supplier(SUP)).due, 38000, 'undone: owed again')
await bk.locator(tid('book-pay')).click()
await bk.locator(`${tid('money-form')}[data-kind=pay]`).waitFor()
await bk.locator(tid('money-save')).click()
await bk.locator(`${tid('book-notice')}:has-text("已付")`).waitFor()
expect((await supplier(SUP)).due, 0, 'paid from the drawer')
await bk.locator(`${tid('book-move')}[data-kind=pay][data-way=cash]`).waitFor()
step('₱20 written off, ₱380 paid by transfer, undone, then paid from the drawer')

// ---- the statement, copied for the supplier ----
await bk.locator(tid('book-statement')).click()
const st = bk.locator(tid('statement'))
await st.waitFor()
const stm = await must(api(owner, 'GET', `${base}/stock/suppliers/${sup.id}/statement`), 'statement')
expect(stm.opening, 0, 'nothing owed before')
expect(stm.bought, 40000, '₱400 bought')
expect(stm.off, 2000, '₱20 off')
expect(stm.paid, 38000, '₱380 paid (the transfer undone)')
expect(stm.closing, 0, 'nothing owed now')
await st.locator(`${tid('st-closing')}:has-text("0")`).waitFor()
await st.locator(tid('st-copy')).click()
const clip = await owner.evaluate(() => navigator.clipboard.readText())
ok(clip.includes(SUP) && clip.includes('GCash 0917'), 'the text for the supplier: ' + clip)
await shot(owner, 'kp06-statement')
step('the month\'s statement: bought ₱400, ₱20 off, ₱380 paid, nothing owed; copied')

// ---- the reconciliation: ₱500 more paid from the drawer for goods ----
const after = await recon()
expect(drawerPaid(after) - drawerPaid(before), 50000, '₱120 and ₱380 from the drawer')
expect((after.cash.supplier_out ?? 0) - (before.cash.supplier_out ?? 0), 50000, 'out of the drawer')
expect(after.cash.expected - before.cash.expected, -50000, 'the drawer holds ₱500 less')
await owner.goto(BASE + '/merchant/reconcile')
await owner.locator(tid('rc-stock-pay')).waitFor()
await owner.locator(tid('rc-cash-supplier')).waitFor()
await shot(owner, 'kp07-reconcile')
step('the reconciliation has ₱500 more paid from the drawer for goods')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('stock_pay e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
