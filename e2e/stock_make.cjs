// Inventory, fourth batch second half (docs/INVENTORY_DESIGN.md §6.3, §13,
// 效果图 11), in a real browser. 半成品管库存: cooked pearls kept in stock,
// one batch of 2,000 g takes 900 g of raw pearls (₱0.12 a gram). The owner
// makes a batch on 库存 → 加工 that comes out at 1,900 g (yield 95%, ₱108.00
// in), undoes it (everything back), and the cook makes one batch on the
// workbench without seeing a cost. 保质期: the owner keeps the raw pearls by
// their expiry, takes 500 g in that expired yesterday; the overview shows
// it under 临期和过期, and 报损 there opens the write-off with that batch and
// the reason 过期 already chosen; with a photo it goes off the book and the
// batch is gone.
// Usage: BASE_URL=http://localhost:8080 node e2e/stock_make.cjs   (needs seed data)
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
    'Idempotency-Key': 'km-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }

const tag = String(Date.now()).slice(-5)
const RAW = `E2E 生珍珠 ${tag}`
const PEARL = `E2E 熟珍珠 ${tag}`
const base = '/merchant/branches/1'
const M = 1000 // quantities are in thousandths of the base unit

const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')
const level = async (id) => (await api(owner, 'GET', `${base}/stock`)).body.items.find(x => x.id === id).level

// ---- the raw pearls at ₱0.12 a gram, the cooked ones kept in stock ----
const raw = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: RAW, unit: 'g' }), 'the raw pearls').id
must(await api(owner, 'POST', `${base}/stock/receipts`, { supplier_name: 'E2E 干货', lines: [{ stock_item_id: raw, unit_qty: 1000 * M, amount: 12000 }] }), 'in 1,000 g')
const pearl = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'semi', name: PEARL, unit: 'g', semi_mode: 'stock',
  batch_qty: 2000 * M, parts: [{ stock_item_id: raw, qty: 900 * M }] }), 'the cooked pearls').id

// ---- 加工: one batch, 1,900 g came out ----
await owner.goto(BASE + '/merchant/stock/make')
const panel = owner.locator(tid('make-panel'))
const card = panel.locator(`[data-semi="${PEARL}"]`)
await card.waitFor()
await card.locator('[data-act=make]').click()
const mf = owner.locator(tid('make-form'))
await mf.waitFor()
ok(await mf.locator(`[data-semi="${PEARL}"].on`).count() === 1, 'the form has the cooked pearls chosen')
await mf.locator(tid('make-used')).filter({ hasText: RAW }).filter({ hasText: '900' }).waitFor()
await mf.locator(tid('make-out')).fill('1900')
await mf.locator(`${tid('make-yield')}:has-text("95")`).waitFor()
await mf.locator(tid('make-note')).fill('火大了')
await shot(owner, 'km01-make')
await mf.locator(tid('make-post')).click()
const notice = panel.locator(tid('make-notice'))
await notice.waitFor()
const no = (await notice.innerText()).match(/SC-\d+/)?.[0]
ok(no, 'the notice names the batch: ' + await notice.innerText())
const row = panel.locator(`${tid('make-row')}[data-doc="${no}"]`)
await row.locator(`${tid('make-yield-cell')}:has-text("95")`).waitFor()
await row.locator(`${tid('make-total')}:has-text("108")`).waitFor()
let p = await level(pearl)
expect(p.qty, 1900 * M, 'the batch: 1,900 g of cooked pearls')
expect(p.amount, 10800, 'the batch came in at what it used, ₱108.00 (KC11)')
let r = await level(raw)
expect(r.qty, 100 * M, 'the batch took 900 g of raw pearls')
expect(r.amount, 1200, '100 g of raw pearls left at ₱12.00')
await shot(owner, 'km02-made')
step(`${no}: 1,900 g of cooked pearls from 900 g of raw (yield 95%, ₱108.00 in)`)

await row.locator('[data-act=undo]').click()
await panel.locator(`${tid('make-row')}[data-doc="${no}"][data-status="voided"]`).waitFor()
p = await level(pearl)
r = await level(raw)
expect(p.qty, 0, 'undone: no cooked pearls')
expect(p.amount, 0, 'undone: nothing worth')
expect(r.qty, 1000 * M, 'undone: the raw pearls are back')
expect(r.amount, 12000, 'undone: at what they went out at')
step(`${no} undone: everything back where it was`)

// ---- the cook makes a batch on the workbench, no cost shown ----
await owner.goto(BASE + '/merchant/staff')
await owner.click('[data-staff=kitchen1] button.op')
await owner.click(tid('staff-stock-all'))
await owner.click(tid('staff-save'))
await owner.waitForSelector(tid('staff-notice'))
const cook = await open({ width: 390, height: 844 })
await login(cook, 'kitchen1', '?next=/work')
await cook.waitForURL('**/work**')
await cook.click(tid('tab-me'))
const work = cook.locator(tid('work-stock'))
await work.waitFor()
await work.locator(tid('work-stock-make')).click()
const wf = cook.locator(tid('make-form'))
await wf.waitFor()
await wf.locator(`[data-semi="${PEARL}"]`).click()
await wf.locator(tid('make-used')).filter({ hasText: RAW }).waitFor()
ok(!/₱/.test(await wf.innerText()), 'the workbench shows no cost of a batch')
await shot(cook, 'km03-work-make')
await wf.locator(tid('make-post')).click()
await work.locator(`${tid('work-stock-notice')}:has-text("记好了")`).waitFor()
await work.locator(`${tid('work-make')}:has-text("${PEARL}")`).first().waitFor()
p = await level(pearl)
expect(p.qty, 2000 * M, 'the cook made a batch as the recipe says')
expect(p.amount, 10800, 'at what it used')
step('the cook made a batch of 2,000 g on the workbench, no cost shown')

// ---- 保质期: the raw pearls kept by their expiry ----
await owner.goto(BASE + '/merchant/stock')
await owner.locator(tid('stock-search')).fill(RAW)
await owner.locator(`[data-stock="${RAW}"] [data-act=edit]`).click()
const sf = owner.locator(tid('stock-item-form'))
await sf.waitFor()
await sf.locator(tid('stock-expiry-on')).check()
await sf.locator(tid('stock-near')).fill('3')
await sf.locator(tid('stock-item-save')).click()
await owner.locator(`${tid('stock-notice')}`).waitFor()
step('the owner keeps the raw pearls by their expiry')

// 500 g in that expired yesterday (the store's day, Manila)
const yesterday = new Date(Date.now() - 86400000).toLocaleDateString('en-CA', { timeZone: 'Asia/Manila' })
await owner.click(tid('stock-receive'))
const rf = owner.locator(tid('receive-form'))
await rf.waitFor()
await rf.locator(tid('receive-supplier')).fill('E2E 干货')
await rf.locator(tid('receive-item')).first().selectOption({ label: RAW })
// the last price comes a moment after the pick, fills the price in and redraws
// the amount: typed before it, the amount would read 60.0060. The price is
// what to wait for: the hint under the line is there before the prices are
// too, saying there is none
await owner.waitForFunction(sel => !!document.querySelector(sel)?.value, `${tid('receive-form')} ${tid('receive-price')}`)
await rf.locator(tid('receive-qty')).first().fill('500')
await rf.locator(tid('receive-amount')).first().fill('60')
expect(await rf.locator(tid('receive-amount')).first().inputValue(), '60', 'the amount as typed')
await rf.locator(tid('receive-expiry')).waitFor()
await rf.locator(tid('receive-expires')).first().fill(yesterday)
await shot(owner, 'km04-receive-expiry')
await rf.locator(tid('receive-post')).click()
await owner.locator(`${tid('stock-notice')}:has-text("已入库")`).waitFor()

const exp = owner.locator(tid('stock-expiring'))
const line = exp.locator(`[data-stock="${RAW}"][data-status="expired"]`)
await line.waitFor()
ok((await line.innerText()).includes('过期 1 天'), 'the batch shows it expired a day ago: ' + await line.innerText())
ok(Number(await owner.locator(tid('stock-expired')).innerText()) >= 1, 'the overview counts it expired')
const batch = Number(await line.getAttribute('data-batch'))
await shot(owner, 'km05-expiring')
step(`500 g of raw pearls in that expired ${yesterday}: 临期和过期 shows it`)

// ---- 报损 from there: the batch and the reason are already in ----
await line.locator('[data-act=write-off]').click()
const ws = owner.locator(tid('waste-form'))
await ws.waitFor()
await ws.locator(`${tid('waste-batch')}:has-text("${yesterday}")`).waitFor()
expect(await ws.locator(tid('waste-qty')).first().inputValue(), '500', 'the write-off takes all that is left of the batch')
await ws.locator('[data-reason=expired].on').waitFor()
const picture = await owner.screenshot({ type: 'jpeg', quality: 70, clip: { x: 0, y: 0, width: 640, height: 480 } })
await owner.setInputFiles(`${tid('waste-form')} ${tid('waste-photo-input')}`, { name: 'p.jpg', mimeType: 'image/jpeg', buffer: picture })
await ws.locator(tid('waste-photo')).waitFor()
await shot(owner, 'km06-write-off')
await ws.locator(tid('waste-post')).click()
await owner.locator(`${tid('stock-notice')}:has-text("已报损")`).waitFor()
await exp.locator(`[data-batch="${batch}"]`).waitFor({ state: 'detached' })
r = await level(raw)
expect(r.qty, 100 * M, 'the expired 500 g are off the book, the 100 g from before are left')
const left = must(await api(owner, 'GET', `${base}/stock/items/${raw}/batches`), 'the batches').batches
expect(left.length, 1, 'one batch left')
expect(left[0].expires_on, '', 'the one from before expiry was on has no date')
expect(left[0].left, 100 * M, 'it has the 100 g')
step('报损 from 临期和过期: the expired batch with 过期 chosen, off the book with a photo; the undated 100 g are left')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('stock make and expiry e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
