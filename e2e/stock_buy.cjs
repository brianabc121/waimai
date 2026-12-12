// Inventory, third batch (docs/INVENTORY_DESIGN.md §9), in a real browser:
// the owner adds a coconut cream bought by the box with a par of 12 boxes,
// and a supplier paid by the month that supplies it; 订货建议 suggests 12
// boxes from that supplier; the owner makes the order, sets ₱80 a box,
// sees the text for the supplier and marks it sent, and it is no longer
// suggested. Goods come in against the order: 11 of 12 boxes, 1 refused at the
// door, 2 short, with ₱20 of delivery: the book is 10 boxes at ₱800 and the
// store owes the supplier ₱820. The receipt is corrected to ₱78 a box (the
// old one reversed, a new one in): ₱780 on the book, ₱800 owed. A damaged
// box goes back at the last price paid (₱78): ₱722 owed. A box at ₱90 is
// marked 15% dearer. The order is closed with 2 boxes never coming; the
// supplier's book has every entry.
// Usage: BASE_URL=http://localhost:8080 node e2e/stock_buy.cjs   (needs seed data)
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
    'Idempotency-Key': 'kb-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }

const tag = String(Date.now()).slice(-5)
const COCO = `E2E 椰浆 ${tag}`
const SUP = `E2E 椰子行 ${tag}`
const base = '/merchant/branches/1'
const M = 1000 // quantities are in thousandths of the base unit

const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')
const overview = async () => (await api(owner, 'GET', `${base}/stock`)).body
const book = async (name) => (await overview()).items.find(x => x.name === name)
const supplier = async () => (await api(owner, 'GET', `${base}/stock/suppliers`)).body.suppliers.find(s => s.name === SUP)

// ---- a coconut cream bought by the box, 12 boxes its par ----
const made = await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: COCO, unit: 'ml',
  units: [{ name: '盒', factor: 1000 * M, buy_default: true }], alert_qty: 5000 * M, par_qty: 12000 * M })
ok(made.status < 300, 'the coconut cream is made: ' + JSON.stringify(made.body))
const coco = made.body.id

// ---- the suppliers: the demo's two, and a new one paid by the month ----
await owner.click(tid('nav-stock'))
await owner.click(tid('nav-stock-buy'))
await owner.waitForURL('**/merchant/stock/buy')
await owner.locator(tid('buy-panel')).waitFor()
await owner.click('.ox-tabs.sub [data-view=suppliers]')
await owner.locator(`${tid('supplier-row')}[data-supplier="马尼拉乳业"]`).waitFor()
await owner.locator(`${tid('supplier-row')}[data-supplier="菜市场 / 零买"]`).waitFor()
await owner.click(tid('supplier-new'))
const sf = owner.locator(tid('supplier-form'))
await sf.waitFor()
await sf.locator(tid('supplier-name')).fill(SUP)
await sf.locator(tid('supplier-month')).check()
await sf.locator(tid('supplier-days')).fill('15')
await sf.locator('[data-day="3"]').click()
await sf.locator(tid('supplier-min')).fill('500')
await sf.locator(tid('supplier-item-add')).selectOption({ label: COCO })
await sf.locator(`${tid('supplier-item')}[data-stock="${COCO}"]`).waitFor()
await shot(owner, 'kb01-supplier')
await sf.locator(tid('supplier-save')).click()
await owner.locator(`${tid('buy-notice')}:has-text("供应商已保存")`).waitFor()
await owner.locator(`${tid('supplier-row')}[data-supplier="${SUP}"]:has-text("月结 15 天")`).waitFor()
const sup = await supplier()
expect(sup.items[0].main, true, 'the new supplier is the coconut cream\'s main one')
step('the owner adds a supplier paid by the month, delivering on Wednesdays, that supplies the coconut cream')

// ---- 订货建议: 12 boxes, made into an order at ₱80 a box and sent ----
await owner.click('.ox-tabs.sub [data-view=suggest]')
const grp = owner.locator(`${tid('suggest-group')}[data-supplier="${SUP}"]`)
await grp.waitFor()
const sline = grp.locator(`${tid('suggest-line')}[data-stock="${COCO}"]`)
expect(await sline.locator(tid('suggest-qty')).inputValue(), '12', '12 boxes to reach the par')
await shot(owner, 'kb02-suggest')
await grp.locator(tid('suggest-make')).click()
const os = owner.locator(`${tid('order-sheet')}[data-status=draft]`)
await os.waitFor()
const dh = await os.getAttribute('data-no')
ok(/^DH-/.test(dh), 'an order is DH-: ' + dh)
await os.locator(tid('order-price')).first().fill('80')
await os.locator(`${tid('order-text')}:has-text("12 盒")`).waitFor()
await os.locator(tid('order-copy')).click()
await os.locator(`${tid('order-copy')}:has-text("已复制")`).waitFor()
await shot(owner, 'kb03-order')
await os.locator(tid('order-send')).click()
await owner.locator(`${tid('order-sheet')}[data-status=sent]`).waitFor()
await owner.click(`${tid('order-sheet')} .sheet-foot button:text-is("关闭")`)
await owner.locator(tid('buy-notice')).waitFor()
const left = await api(owner, 'GET', `${base}/stock/suggest`)
ok(!left.body.groups.some(g => g.lines.some(l => l.stock_item_id === coco)), 'sent: the boxes are on the way, not suggested again')
step(`the owner made ${dh} from the suggestion (12 boxes at ₱80), copied the text and marked it sent`)

// ---- goods in against the order: 10 came, 1 refused, 2 short, ₱20 of delivery ----
await owner.goto(BASE + '/merchant/stock/receive')
await owner.locator(`${tid('stock-waiting')} [data-doc="${dh}"] [data-act=receive]`).click()
const rf = owner.locator(`${tid('receive-form')}[data-order="${dh}"]`)
await rf.waitFor()
const rl = rf.locator(tid('receive-line')).first()
expect(await rl.locator(tid('receive-got')).innerText(), '12', 'what is still to come')
// not right: 11 came, 1 of them refused (docs/INVENTORY_FORM_DESIGN.md §5)
await rl.locator(tid('receive-off')).click()
const sh = owner.locator(tid('receive-off-sheet'))
await sh.locator(tid('receive-off-short')).check()
await sh.locator(tid('receive-came')).fill('11')
await sh.locator(tid('receive-off-reject')).check()
await sh.locator(tid('receive-rejected')).fill('1')
await sh.locator(`${tid('receive-reason')}[data-reason=broken]`).click()
await sh.locator(`${tid('receive-off-sum')}:has-text("入库 10 盒")`).waitFor()
await sh.locator(tid('receive-off-ok')).click()
await sh.waitFor({ state: 'detached' })
await rl.locator(`${tid('receive-short')}:has-text("少送 1")`).waitFor()
await rl.locator(`${tid('receive-left')}:has-text("还差 2")`).waitFor()
await rf.locator(tid('receive-fee')).fill('20')
await rf.locator(tid('receive-next')).click()
await rf.locator(tid('receive-check')).waitFor()
await rf.locator(`${tid('receive-total')}:has-text("820")`).waitFor()
await shot(owner, 'kb04-receive')
await rf.locator(tid('receive-post')).click()
// something was off: what came of it, the owner told
await rf.locator(tid('receive-done')).waitFor()
await rf.locator(tid('receive-done-ok')).click()
const posted = owner.locator(`${tid('stock-notice')}:has-text("已入库")`)
await posted.waitFor()
const rk = (await posted.textContent()).match(/RK-\d+/)[0]
let it = await book(COCO)
expect(it.level.qty, 10000 * M, '10 boxes on the book')
expect(it.level.amount, 80000, '10 boxes at ₱80')
expect((await supplier()).due, 82000, 'the store owes ₱800 and ₱20 of delivery')
const po = (await api(owner, 'GET', `${base}/stock/orders`)).body.docs.find(d => d.no === dh)
expect(po.status, 'partial', 'the order is partly in')
step(`${rk} took 10 boxes in against ${dh} (1 refused, 2 short) with ₱20 delivery: ₱820 owed`)

// ---- the receipt corrected to ₱78 a box ----
await owner.locator(`${tid('stock-receipts')} tr[data-doc="${rk}"]`).click()
await owner.locator(`${tid('stock-receipts')} [data-act=fix]`).click()
const ff = owner.locator(tid('receive-form'))
await ff.waitFor()
expect(await ff.locator(tid('receive-price')).first().inputValue(), '80', 'the correction starts from the receipt')
await ff.locator(tid('receive-price')).first().fill('78')
await ff.locator(tid('receive-post')).click()
await owner.locator(`${tid('stock-notice')}:has-text("已更正为")`).waitFor()
await owner.locator(`${tid('stock-receipts')} tr[data-doc="${rk}"][data-status=voided]`).waitFor()
it = await book(COCO)
expect(it.level.qty, 10000 * M, 'corrected: still 10 boxes')
expect(it.level.amount, 78000, 'corrected: 10 boxes at ₱78')
expect((await supplier()).due, 80000, 'corrected: ₱780 and ₱20 owed')
await shot(owner, 'kb05-corrected')
step(`${rk} corrected to ₱78 a box: the old one reversed, ₱800 owed`)

// ---- a damaged box back to the supplier, at the last price paid ----
await owner.goto(BASE + '/merchant/stock/buy?v=returns')
await owner.click(tid('return-new'))
const tf = owner.locator(tid('return-form'))
await tf.waitFor()
await tf.locator(tid('return-supplier')).selectOption({ label: SUP })
await tf.locator(tid('return-item')).selectOption({ label: COCO })
await tf.locator(tid('return-qty')).fill('1')
await tf.locator(tid('return-reason')).selectOption('broken')
await tf.locator(tid('return-post')).click()
const back = owner.locator(`${tid('buy-notice')}:has-text("已退回")`)
await back.waitFor()
const tg = (await back.textContent()).match(/TG-\d+/)[0]
await owner.locator(`${tid('return-list')} tr[data-doc="${tg}"]`).waitFor()
it = await book(COCO)
expect(it.level.qty, 9000 * M, 'a box went back')
expect(it.level.amount, 70200, 'out at the average cost, ₱78')
expect((await supplier()).due, 72200, 'the supplier takes ₱78 off')
step(`${tg} sent a damaged box back: ₱722 owed`)

// ---- a box at ₱90 is 15% dearer than the last ₱78 ----
await owner.goto(BASE + '/merchant/stock/receive')
await owner.click(tid('stock-receive'))
const df = owner.locator(tid('receive-form'))
await df.waitFor()
await df.locator(tid('receive-supplier-pick')).selectOption({ label: SUP })
await df.locator(tid('receive-item')).selectOption({ label: COCO })
await df.locator(tid('receive-qty')).fill('1')
await df.locator(tid('receive-price')).fill('90')
await df.locator(tid('receive-post')).click()
const up = owner.locator(`${tid('stock-notice')}:has-text("已入库")`)
await up.waitFor()
const rk2 = (await up.textContent()).match(/RK-\d+/)[0]
await owner.locator(`${tid('stock-receipts')} tr[data-doc="${rk2}"] ${tid('receipt-up')}:has-text("+15%")`).waitFor()
expect((await supplier()).due, 81200, 'the box at ₱90 is owed too')
step(`${rk2}: a box at ₱90 is marked 15% dearer`)

// ---- the order closed, the supplier's book ----
await owner.goto(BASE + '/merchant/stock/buy?v=orders')
await owner.locator(`${tid('order-list')} tr[data-doc="${dh}"]`).click()
await owner.locator(`${tid('order-sheet')}[data-status=partial] ${tid('order-left')}:has-text("2 盒")`).waitFor()
await owner.locator(tid('order-close')).click()
await owner.locator(`${tid('order-list')} tr[data-doc="${dh}"][data-status=closed]`).waitFor()
await owner.click('.ox-tabs.sub [data-view=dues]')
const due = owner.locator(`${tid('due-row')}[data-supplier="${SUP}"]`)
await due.locator(`${tid('due-amount')}:has-text("812")`).waitFor()
await due.locator('[data-act=book]').click()
const bk = owner.locator(tid('supplier-book'))
await bk.waitFor()
// the sheet opens at once and fills in when the book is read
await bk.locator(tid('book-due')).waitFor()
expect(await bk.locator(tid('book-entry')).count(), 5, 'bill, reversal, bill, return, bill')
expect(await bk.locator(`${tid('book-entry')}[data-kind=supplier_reverse]`).count(), 1, 'one reversal')
await shot(owner, 'kb06-book')
step(`${dh} closed with 2 boxes never coming; the supplier's book has its five entries, ₱812 owed`)

// the moves show the correction and the return
const mv = (await api(owner, 'GET', `${base}/stock/moves?kind=&item=${coco}&before=0&limit=100`)).body.moves.map(m => m.kind)
for (const k of ['receive', 'receive_back', 'supplier_return']) ok(mv.includes(k), 'the moves have ' + k)

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('stock buying e2e passed')

})().catch(e => { console.error(e); process.exit(1) })
