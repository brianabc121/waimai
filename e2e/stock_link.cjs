// A received stock item sold as it is (docs/INVENTORY_DESIGN.md §27.19), in
// a real browser. The owner has a new good 椰子水 at ₱45 and types 椰子水 into
// the goods-in grid: Alt+N opens a new stock item that is a 成品 already,
// with 卖出商品时扣它 ticked for the good; in 瓶 it is saved and 48 bottles
// come in at ₱25. The good's 用料 says it is sold by the piece out of 椰子水,
// 48 there now; a customer buys 2 and the book is 46. 苏打水, sold by the
// piece the old way, counts its own 0 and is sold out though 10 bottles came
// in: its 用料 points at them, one tap takes it out of them, and its own
// empty count is gone from the overview. 气泡水 came in with no good taking
// it: the overview says 还没商品在扣 and 挂到商品 hangs the good on it.
// Usage: BASE_URL=http://localhost:8080 node e2e/stock_link.cjs   (needs seed data)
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
    'Idempotency-Key': 'kl-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }

const tag = String(Date.now()).slice(-5)
// letters only after the name: a number reads as part of a count in the grid
const COCO = `E2E 椰子水 ${tag}`
const SODA = `E2E 苏打水 ${tag}`
const FIZZ = `E2E 气泡水 ${tag}`
const SUP = `E2E 饮料批发 ${tag}`
const base = '/merchant/branches/1'
const M = 1000 // quantities are in thousandths of the base unit

const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')
const overview = async () => must(await api(owner, 'GET', `${base}/stock`), 'the overview')
const tabOf = async (id) => must(await api(owner, 'GET', `${base}/items/${id}/stock`), 'the 用料 tab')
const menu = must(await api(owner, 'GET', `${base}/menu`), 'the menu')
const cat = menu.categories[0].id
const good = async (name) => must(await api(owner, 'POST', `${base}/items`, { category_id: cat, name, price: 4500, published: true,
  pickup_available: true, delivery_available: true }), name).id
const coco = await good(COCO)
const soda = await good(SODA)
const fizz = await good(FIZZ)
const sup = must(await api(owner, 'POST', `${base}/stock/suppliers`, { name: SUP, terms: 'cash' }), 'the supplier').id
step(`three goods at ₱45: ${COCO}, ${SODA}, ${FIZZ}`)

// ---- ③ goods in: Alt+N makes 椰子水 a 成品 sold as the good ----
await owner.goto(BASE + '/merchant/stock/receive')
await owner.locator(tid('receipts-panel')).waitFor()
await owner.click(tid('stock-receive'))
const page = owner.locator(`${tid('receive-form')}[data-mode=grid]`)
await page.waitFor()
await page.locator(tid('receive-supplier-pick')).selectOption({ label: SUP })
const grid = page.locator(tid('receive-grid'))
const cell = (r, c) => grid.locator(`tr[data-row="${r}"] ${tid(c)}`)
const key = (k) => owner.keyboard.press(k)
await cell(0, 'grid-item').click()
await owner.keyboard.type(COCO)
await grid.locator(tid('grid-new')).waitFor()
await key('Alt+n')
const form = owner.locator(tid('stock-item-form'))
await form.waitFor()
expect(await form.locator(tid('stock-item-name')).inputValue(), COCO, 'named as typed')
const sell = form.locator(`${tid('stock-sell')} [data-good="${COCO}"] ${tid('stock-sell-item')}`)
await sell.waitFor()
ok(await sell.isChecked(), 'the good of the same name is ticked')
await form.locator('[data-class=product][aria-checked=true]').waitFor()
expect(await form.locator(tid('stock-item-unit')).inputValue(), '个', 'a 成品 counted in pc (个) to start with')
await form.locator(tid('stock-item-unit')).fill('瓶')
await form.locator(`${tid('stock-sell')}:has-text("卖一份扣 1 瓶")`).waitFor()
ok(await form.locator(tid('stock-item-stop')).isChecked(), 'a 成品 stops selling when it runs out')
await form.locator(tid('stock-sell')).screenshot({ path: `${SHOTS}/kl00-new-sells.png` })
await form.locator(tid('stock-item-save')).click()
await form.waitFor({ state: 'detached' })
await owner.waitForFunction((name) => document.querySelector('[data-testid="receive-grid"] tr[data-row="0"] [data-testid="grid-item"]')?.value === name, COCO)
await owner.waitForFunction(() => document.activeElement?.getAttribute('data-testid') === 'grid-qty')
await owner.keyboard.type('48')
await key('Enter')
await owner.keyboard.type('25')
await key('Enter')
expect(await page.locator(tid('receive-total')).innerText(), '合计 ₱1,200', '48 × 25')
await key('Control+Enter')
await owner.locator(`${tid('stock-notice')}:has-text("RK-")`).waitFor()
const cocoStock = (await overview()).items.find(x => x.name === COCO)
expect(cocoStock.class, 'product', 'a 成品')
expect(cocoStock.level.qty, 48 * M, '48 bottles in')
let tab = await tabOf(coco)
expect(tab.mode, 'count', 'the good is sold by the piece')
expect(tab.stock_item_id, cocoStock.id, 'out of the 椰子水 taken in')
step(`Alt+N made ${COCO} a 成品 in 瓶 sold as the good; 48 came in at ₱25`)

// ---- ① the good's 用料: out of 椰子水, 48 now; a customer buys 2 ----
async function editGood(id) {
  await owner.goto(BASE + '/merchant/menu')
  await owner.locator(tid('item-row-' + id)).locator('button.op', { hasText: '编辑' }).click()
  await owner.locator(tid('item-form')).waitFor()
  await owner.click(tid('item-tab-operations'))
}
await editGood(coco)
await owner.locator(`${tid('item-stock-mode')} [data-mode=count][aria-checked=true]`).waitFor()
expect(await owner.locator(tid('item-stock-src')).inputValue(), String(cocoStock.id), 'the 用料 says which stock item')
await owner.locator(`${tid('item-stock-src-now')}:has-text("现在有 48 瓶")`).waitFor()
ok(!(await owner.locator(tid('item-stock-have')).count()), 'no 现在有几份 to type: the book is kept under 库存')
await owner.locator(tid('item-stock')).screenshot({ path: `${SHOTS}/kl01-item-src.png` })

const cust = await open({ width: 390, height: 780 })
await cust.goto(BASE + '/account/login')
await cust.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
await cust.check(tid('login-agree'))
await cust.click(tid('login-send'))
await cust.waitForURL(u => u.pathname !== '/account/login')
const front = (name) => cust.evaluate(async (name) => (await (await fetch('/api/v1/stores/makati')).json()).categories.flatMap(c => c.items).find(i => i.name === name), name)
ok(!(await front(COCO)).sold_out, 'the storefront sells it')
const bought = await cust.evaluate(async ([id]) => {
  const call = (path, body) => fetch('/api/v1' + path, { method: 'POST', credentials: 'same-origin',
    headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json', 'Idempotency-Key': 'kl-' + Date.now() + Math.random() }, body: JSON.stringify(body) }).then(r => r.json())
  const q = await call('/stores/makati/quotes', { service_type: 'pickup', items: [{ item_id: id, qty: 2, option_ids: [] }] })
  if (!q.id) return { error: JSON.stringify(q) }
  const o = await call('/stores/makati/orders', { quote_id: q.id, customer_name: '挂库存测试' })
  return o.public_no ? { no: o.public_no } : { error: JSON.stringify(o) }
}, [coco])
ok(bought.no, 'buying two bottles: ' + bought.error)
expect((await overview()).items.find(x => x.id === cocoStock.id).level.qty, 46 * M, 'two bottles sold: 46 left')
step(`the 用料 of ${COCO} says 现在有 48 瓶; a customer buys 2 (${bought.no}) and 46 are left`)

// ---- ② 苏打水 the old way: its own 0, sold out; pointed at the bottles that came in ----
must(await api(owner, 'PUT', `${base}/items/${soda}/stock`, { mode: 'count', stock_item_id: 0, qty: null, refill_to: null, lines: [], choices: null }), 'the old way')
const sodaStock = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'product', name: SODA, unit: '瓶', stop: true, stop_default: true }), 'soda')
must(await api(owner, 'POST', `${base}/stock/receipts`, { supplier_id: sup, lines: [{ stock_item_id: sodaStock.id, unit_qty: 10 * M, price: 2000 }] }), '10 bottles in')
ok((await front(SODA)).sold_out, 'its own count is 0: sold out though 10 bottles came in')
let owns = (await overview()).items.filter(x => x.name === SODA)
expect(owns.length, 2, 'two 苏打水 on the overview: its own and the bottles')
// ⑤ the base unit pc reads 个 in Chinese
await owner.goto(BASE + '/merchant/stock')
await owner.fill(tid('stock-search'), SODA)
await owner.locator(`${tid('stock-items')} tr[data-stock="${SODA}"] ${tid('stock-book')}:text-is("0 个")`).waitFor()
await owner.locator(`${tid('stock-items')} tr[data-stock="${SODA}"] ${tid('stock-book')}:text-is("10 瓶")`).waitFor()
await editGood(soda)
expect(await owner.locator(tid('item-stock-src')).inputValue(), '0', 'its own count')
const tip = owner.locator(`${tid('item-stock-src-tip')}:has-text("现有 10 瓶")`)
await tip.waitFor()
await owner.locator(tid('item-stock')).screenshot({ path: `${SHOTS}/kl02-own-tip.png` })
await tip.locator(tid('item-stock-src-use')).click()
expect(await owner.locator(tid('item-stock-src')).inputValue(), String(sodaStock.id), 'now out of the bottles')
await owner.click(`${tid('item-form')} .sheet-foot button.primary`)
await owner.locator(tid('item-form')).waitFor({ state: 'detached' })
tab = await tabOf(soda)
expect(tab.stock_item_id, sodaStock.id, 'saved out of the bottles')
ok(!(await front(SODA)).sold_out, 'and sold again')
owns = (await overview()).items.filter(x => x.name === SODA)
expect(owns.length, 1, 'its own empty count is gone from the overview')
step(`${SODA}: its own 0 pointed at the 10 bottles that came in, one tap, and the empty one gone`)

// ---- ④ the overview: 气泡水 with no good taking it, hung on the good ----
const fizzStock = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'product', name: FIZZ, unit: '瓶', stop: true, stop_default: true }), 'fizz')
await owner.goto(BASE + '/merchant/stock')
await owner.fill(tid('stock-search'), FIZZ)
const row = owner.locator(`${tid('stock-items')} tr[data-stock="${FIZZ}"]`)
await row.locator(`${tid('stock-idle')}:has-text("还没商品在扣")`).waitFor()
await row.locator('[data-act=sell]').click()
const sheet = owner.locator(tid('stock-sell-sheet'))
await sheet.locator(`[data-good="${FIZZ}"] ${tid('stock-sell-go')}`).waitFor()
await shot(owner, 'kl03-sell-sheet')
await sheet.locator(`[data-good="${FIZZ}"] ${tid('stock-sell-go')}`).click()
await sheet.waitFor({ state: 'detached' })
await owner.locator(`${tid('stock-notice')}:has-text("已挂到商品上")`).waitFor()
await owner.locator(`${tid('stock-items')} tr[data-stock="${FIZZ}"]:has-text("1 个商品在用")`).waitFor()
ok(!(await row.locator(tid('stock-idle')).count()), 'no 还没商品在扣 once hung')
tab = await tabOf(fizz)
expect(tab.mode, 'count', 'the good is sold by the piece')
expect(tab.stock_item_id, fizzStock.id, 'out of 气泡水')
step(`${FIZZ} said 还没商品在扣 on the overview; 挂到商品 hung the good on it`)

ok(!errors.length, 'page errors: ' + errors.join('\n'))
await browser.close()
console.log('stock_link: all good')
})().catch(e => { console.error(e); process.exit(1) })
