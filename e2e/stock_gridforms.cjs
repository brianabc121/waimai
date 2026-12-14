// The order, the return to a supplier and the write-off as pages with a grid
// on a computer (docs/INVENTORY_FORM_DESIGN.md §14.6, the second batch, part
// two), in a real browser. An order: F7 fills each of the supplier's stock
// items up to its usual level (usual − in stock − on the way), the grid shows
// the usual level and what is in stock beside how many to order, the last
// price as the estimate; Enter goes down how many; Ctrl+Enter saves the
// draft, its text for the supplier shows, and sent it is a dialog again. A
// return: what goes back, how many, why (Enter goes through them), a row
// over what is in stock pointed at and fixed, what the supplier takes off (the last price unless typed); the
// supplier paid on the spot offers the money back. A write-off: the reason
// for the whole of it, what each row costs, kept on this computer over a
// reload, Ctrl+Enter writes it off. The columns each person keeps; printing
// on A4.
// Usage: BASE_URL=http://localhost:8080 node e2e/stock_gridforms.cjs   (needs seed data)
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
    'Idempotency-Key': 'kgf-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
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
const HE = `E2E 何记 ${tag}`
const base = '/merchant/branches/1'
const M = 1000 // quantities are in thousandths of the base unit

const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')
await owner.evaluate(() => { localStorage.removeItem('kc.grid'); for (const k of Object.keys(localStorage)) if (k.startsWith('kc.draft.')) localStorage.removeItem(k) })

// ---- taro by the bag (usual 5 bags), coconut by the tin (usual 10), both from 何记 (paid on the spot) ----
const taro = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: TARO, unit: 'g', code: `F${tag}`, par_qty: 5000 * M,
  units: [{ name: '袋', factor: 1000 * M, buy_default: true }] }), 'the taro')
const bag = taro.units[0].id
const coco = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: COCO, unit: '罐', code: `G${tag}`, par_qty: 10 * M }), 'the coconut')
const he = must(await api(owner, 'POST', `${base}/stock/suppliers`, { name: HE, terms: 'cash',
  items: [{ stock_item_id: taro.id, unit_id: bag, main: true }, { stock_item_id: coco.id, main: true }] }), '何记').id
// 1 bag in at ₱100, 4 tins at ₱20
must(await api(owner, 'POST', `${base}/stock/receipts`, { supplier_id: he, lines: [{ stock_item_id: taro.id, unit_id: bag, unit_qty: 1 * M, price: 10000 },
  { stock_item_id: coco.id, unit_qty: 4 * M, price: 2000 }] }), 'the last time')
step(`${TARO} (1 bag in, usual 5) and ${COCO} (4 tins in, usual 10) from ${HE}, last ₱100 a bag and ₱20 a tin`)

const key = (k) => owner.keyboard.press(k)
const focused = (grid, r, c) => owner.waitForFunction(([g, r, c]) => document.activeElement?.getAttribute('data-testid') === c &&
  document.activeElement?.closest(`[data-testid="${g}"] tr`)?.getAttribute('data-row') === String(r), [grid, r, c])
const cellOf = (grid) => (r, c) => owner.locator(`${tid(grid)} tr[data-row="${r}"] ${tid(c)}`)

// ---- an order: F7 fills up to the usual level; Enter goes down how many; Ctrl+Enter saves ----
await owner.goto(BASE + '/merchant/stock/buy?v=orders')
await owner.locator(tid('buy-panel')).waitFor()
await owner.click(tid('order-new'))
const order = owner.locator(`${tid('order-sheet')}[data-mode=grid]`)
await order.waitFor()
await order.locator(tid('order-supplier')).selectOption({ label: HE })
const oc = cellOf('order-grid')
await oc(0, 'grid-item').click()
await key('F7')
const pick = owner.locator(tid('stock-pick'))
await pick.waitFor()
await pick.locator(tid('pick-find')).fill(`F${tag}`)
await pick.locator(tid('pick-fill')).click()
expect(await pick.locator(`${tid('pick-row')}[data-item="${TARO}"] ${tid('pick-qty')}`).inputValue(), '4', '5 − 1 = 4 bags')
await pick.locator(tid('pick-find')).fill(`G${tag}`)
await pick.locator(tid('pick-fill')).click()
expect(await pick.locator(`${tid('pick-row')}[data-item="${COCO}"] ${tid('pick-qty')}`).inputValue(), '6', '10 − 4 = 6 tins')
await pick.locator(tid('pick-in')).click()
await pick.waitFor({ state: 'detached' })
// the picked go in as the list has them: find which row is which
const ti = (await oc(0, 'grid-item').inputValue()) === TARO ? 0 : 1
const ci = 1 - ti
expect(await oc(ci, 'grid-item').inputValue(), COCO, 'the coconut in the other row')
expect(await oc(ti, 'grid-unit').inputValue(), '袋', 'by the bag')
expect(await oc(ti, 'grid-par').innerText(), '5', 'usual 5 bags')
expect(await oc(ti, 'grid-have').innerText(), '1', '1 bag in stock')
expect(await oc(ti, 'grid-qty').inputValue(), '4', '4 bags to order')
expect(await oc(ti, 'grid-price').getAttribute('placeholder'), '100', 'the last price as the estimate')
expect(await oc(ci, 'grid-qty').inputValue(), '6', '6 tins to order')
expect(await oc(ci, 'grid-price').getAttribute('placeholder'), '20', '₱20 a tin last time')
step('F7 按标准量补齐: 4 bags (5 − 1) and 6 tins (10 − 4); the usual level, in stock and the last price beside them')

// Enter goes down how many: 3 bags instead of 4, 5 tins instead of 6
await oc(0, 'grid-qty').click()
await owner.keyboard.type(ti === 0 ? '3' : '5')
await key('Enter')
await focused('order-grid', 1, 'grid-qty')
await owner.keyboard.type(ti === 1 ? '3' : '5')
await key('Tab')
expect(await oc(ti, 'grid-amount').innerText(), '₱300', '3 bags × ₱100')
expect(await oc(ci, 'grid-amount').innerText(), '₱100', '5 tins × ₱20')
expect(await order.locator(`${tid('order-grid')} tfoot [data-col="amount"]`).innerText(), '₱400', '₱300 + ₱100')
await shot(owner, 'kgf01-order')

// ---- the columns kept: one hidden, one moved, one wider; kept for the next time ----
await order.locator(tid('grid-cols')).click()
const colset = order.locator(tid('grid-colset'))
await colset.waitFor()
ok(await colset.locator('[data-col="item"] input').isDisabled(), 'the stock item always shows')
ok(await colset.locator('[data-col="qty"] input').isDisabled(), 'and how many')
await colset.locator('[data-col="par"] input').uncheck()
await colset.locator('[data-col="price"] [data-act=up]').click()
await colset.locator(tid('grid-cols-done')).click()
const heads = () => order.locator(`${tid('order-grid')} thead th[data-col]`).evaluateAll(ths => ths.map(th => th.getAttribute('data-col')).join(','))
expect(await heads(), 'item,unit,have,way,price,qty,amount', 'the usual level hidden, the estimate before how many')
const edge = await order.locator(`${tid('order-grid')} thead th[data-col="unit"] .rs`).boundingBox()
const wide0 = (await order.locator(`${tid('order-grid')} thead th[data-col="unit"]`).boundingBox()).width
await owner.mouse.move(edge.x + 3, edge.y + 5)
await owner.mouse.down()
await owner.mouse.move(edge.x + 63, edge.y + 5, { steps: 4 })
await owner.mouse.up()
const wide1 = (await order.locator(`${tid('order-grid')} thead th[data-col="unit"]`).boundingBox()).width
ok(wide1 > wide0 + 40, `the unit column wider: ${wide0} → ${wide1}`)
const colsKept = await owner.evaluate(() => Object.entries(localStorage).find(([k]) => k.startsWith('kc.cols.') && k.endsWith('.order'))?.[1])
ok(colsKept && JSON.parse(colsKept).hidden.includes('par') && JSON.parse(colsKept).width.unit > 0, `kept for this person: ${colsKept}`)
step('列设置: 标准量 hidden, 估价 moved before 订多少, 单位 dragged wider; kept on this computer for this person')

const saved = owner.waitForResponse(r => r.url().endsWith('/stock/orders') && r.request().method() === 'POST')
await key('Control+Enter')
const po = await (await saved).json()
await order.locator(tid('order-text-box')).waitFor()
await owner.locator(`${tid('order-text')}:has-text("${TARO}")`).waitFor()
expect(await order.getAttribute('data-status'), 'draft', 'a draft saved')
expect(po.lines.length, 2, 'two lines')
expect(po.lines.find(l => l.stock_item_id === taro.id).unit_qty, 3 * M, '3 bags')
expect(po.lines.find(l => l.stock_item_id === coco.id).unit_qty, 5 * M, '5 tins')
step(`Enter went down how many; Ctrl+Enter saved ${po.no} (3 bags, 5 tins, ≈ ₱400) and its text for ${HE} shows`)

// ---- printed on A4: the head, the grid, the lines to sign; not the buttons or the right column ----
await owner.emulateMedia({ media: 'print' })
ok(!(await order.locator('.rp-side').isVisible()), 'the right column is not printed')
ok(!(await order.locator(tid('order-post')).isVisible()), 'nor the buttons')
ok(await order.locator(tid('grid-signs')).isVisible(), 'the lines to sign are')
expect(await order.locator(`${tid('order-grid')} tbody tr:visible`).count(), 2, 'two rows on paper')
await shot(owner, 'kgf04-print')
await owner.emulateMedia({ media: 'screen' })
const pdf = await owner.pdf({ format: 'A4' })
ok(pdf.length > 5000, 'an A4 page')
step('打印: A4 with the head, two rows, 下单人 / 审核 to sign; no buttons, no right column')

await order.locator(tid('order-send')).click()
const sent = owner.locator(`${tid('order-sheet')}[data-status=sent]`)
await sent.waitFor()
expect(await sent.getAttribute('data-mode'), null, 'sent, it is a dialog again')
await owner.locator(`${tid('order-row')}[data-stock="${TARO}"]`).waitFor()
await sent.locator('.sheet-foot button').first().click()
await sent.waitFor({ state: 'detached' })
step(`${po.no} sent: the dialog shows what is still to come`)

// ---- a return: over what is in stock pointed at, why, what the supplier takes off ----
await owner.goto(BASE + '/merchant/stock/buy?v=returns')
await owner.locator(tid('buy-panel')).waitFor()
await owner.click(tid('return-new'))
const ret = owner.locator(`${tid('return-form')}[data-mode=grid]`)
await ret.waitFor()
await ret.locator(tid('return-supplier')).selectOption({ label: HE })
await ret.locator(tid('return-refund')).waitFor()
ok(await ret.locator(tid('return-refund-on')).isChecked(), 'a supplier paid on the spot gives the money back there and then')
const rc = cellOf('return-grid')
await rc(0, 'grid-item').click()
await owner.keyboard.type(`f${tag}`)
await owner.locator(`${tid('return-grid')} ${tid('grid-hits')} li[data-item="${TARO}"]`).waitFor()
await key('Enter')
await focused('return-grid', 0, 'grid-qty')
await owner.keyboard.type('2')
await key('Enter')
await focused('return-grid', 0, 'grid-reason')
await key('Enter')
await focused('return-grid', 1, 'grid-item')
await owner.keyboard.type(`g${tag}`)
await owner.locator(`${tid('return-grid')} ${tid('grid-hits')} li[data-item="${COCO}"]`).waitFor()
await key('Enter')
await focused('return-grid', 1, 'grid-qty')
await owner.keyboard.type('2')
await rc(1, 'grid-reason').selectOption({ label: '过期' })
await rc(1, 'grid-bill').fill('30')
const over = ret.locator(`${tid('grid-watch-item')}[data-row="0"]`)
expect(await over.innerText(), `第 1 行 ${TARO}：比现有的多`, '2 bags back, 1 in stock')
await over.click()
await focused('return-grid', 0, 'grid-qty')
await owner.keyboard.type('0.5')
await key('Tab')
await over.waitFor({ state: 'detached' })
expect(await rc(0, 'grid-bill').getAttribute('placeholder'), '50', 'half a bag at ₱100')
expect(await ret.locator(`${tid('return-grid')} tfoot [data-col="bill"]`).innerText(), '≈ ₱80', '₱50 by the last price + ₱30 typed')
await ret.locator(tid('return-refund-on')).uncheck()
await shot(owner, 'kgf02-return')
const back = owner.waitForResponse(r => r.url().endsWith('/stock/returns') && r.request().method() === 'POST')
await rc(1, 'grid-qty').click()
await key('Control+Enter')
const tg = await (await back).json()
await owner.locator(`${tid('buy-notice')}:has-text("${tg.no}")`).waitFor()
expect(tg.lines[0].unit_qty, 500, 'half a bag')
expect(tg.lines[0].bill, 5000, 'the supplier takes ₱50 off by the last price')
expect(tg.lines[1].bill, 3000, 'and ₱30 as typed')
expect(tg.lines[1].reason, 'expired', 'gone back expired')
step(`${tg.no}: the row over what is in stock pointed at and fixed; ₱50 by the last price + ₱30 typed off the bill`)

// ---- a write-off: one reason, what each row costs, kept here over a reload ----
const reasons = must(await api(owner, 'GET', `${base}/stock/waste-reasons`), 'the reasons').reasons
const reason = reasons.find(r => !r.photo)
await owner.goto(BASE + '/merchant/stock/waste')
await owner.click(tid('stock-waste-new'))
const ws = owner.locator(`${tid('waste-form')}[data-mode=grid]`)
await ws.waitFor()
await ws.locator(`${tid('grid-watch-item')}:has-text("还没选原因")`).waitFor()
const wc = cellOf('waste-grid')
await wc(0, 'grid-item').click()
await owner.keyboard.type(`f${tag}`)
await owner.locator(`${tid('waste-grid')} ${tid('grid-hits')} li[data-item="${TARO}"]`).waitFor()
await key('Enter')
await focused('waste-grid', 0, 'grid-qty')
expect(await wc(0, 'grid-unit').inputValue(), '克', 'by the gram (g shown as 克)')
await owner.keyboard.type('200')
await key('Enter')
await focused('waste-grid', 1, 'grid-item')
await owner.keyboard.type(`g${tag}`)
await owner.locator(`${tid('waste-grid')} ${tid('grid-hits')} li[data-item="${COCO}"]`).waitFor()
await key('Enter')
await focused('waste-grid', 1, 'grid-qty')
await owner.keyboard.type('1')
await key('Enter')
await ws.locator(`[data-reason="${reason.code || reason.name}"]`).click()
await ws.locator(`${tid('grid-watch-item')}:has-text("还没选原因")`).waitFor({ state: 'detached' })
await ws.locator(`${tid('waste-total')}:has-text("₱40")`).waitFor()
expect(await wc(0, 'grid-cost').innerText(), '₱20', '200 g of half a bag at ₱100 a bag')
expect(await wc(1, 'grid-cost').innerText(), '₱20', 'a tin at ₱20')
step(`the write-off: 200 g ₱20 and 1 tin ₱20, ₱40 in all; the reason "${reason.code || reason.name}" for the whole of it`)

await owner.waitForTimeout(1200)
await owner.reload()
await owner.click(tid('stock-waste-new'))
await ws.waitFor()
await ws.locator(tid('grid-draft')).waitFor()
await ws.locator(tid('grid-draft-on')).click()
expect(await wc(0, 'grid-item').inputValue(), TARO, 'the draft’s first row')
expect(await wc(1, 'grid-qty').inputValue(), '1', 'and its quantities')
await ws.locator(`${tid('waste-total')}:has-text("₱40")`).waitFor()
await shot(owner, 'kgf03-waste')
const wasted = owner.waitForResponse(r => r.url().endsWith('/stock/wastes') && r.request().method() === 'POST')
await wc(1, 'grid-qty').click()
await key('Control+Enter')
const w = await (await wasted).json()
expect(w.lines.length, 2, 'two rows written off')
expect(w.total, 4000, '₱40')
await ws.waitFor({ state: 'detached' })
const kept = await owner.evaluate(() => Object.keys(localStorage).filter(k => k.startsWith('kc.draft.waste.')).length)
expect(kept, 0, 'the draft is gone once written off')
step(`a reload: the write-off was there to go on with; Ctrl+Enter wrote off ${w.no} (₱40), the draft gone`)

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('stock grid forms e2e passed')

})().catch(e => { console.error(e); process.exit(1) })
