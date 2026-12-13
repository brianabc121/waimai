// Taking goods in, the new way (docs/INVENTORY_FORM_DESIGN.md §5–§6), in a
// real browser: the owner lets the cook pay cash suppliers from the drawer,
// up to ₱2,000 a time, on the staff page. On the workbench the cook takes
// brown sugar in from 鸿发 (paid on the spot): the price starts from what
// 鸿发 was paid last (₱100 a bag), ₱115 is marked 15% dearer; a pack of
// straws with no price is not taken in until ticked 送的; the cook pays
// ₱115.00 from the drawer, with a photo of the receipt. Against an order of
// 4 bags from the dairy (by the month), one fewer came and one is refused
// as expired with a photo: 2 bags are taken in, the delivery note has to be
// photographed, the cook is told the owner knows and to give the bad bag
// back to the driver; the order still waits for 2 and the store owes ₱200.
// Usage: BASE_URL=http://localhost:8080 node e2e/stock_receive.cjs   (needs seed data)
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
    'Idempotency-Key': 'kr-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
// a photo: a small card drawn in the page
const photo = async (page, words) => {
  const url = await page.evaluate((w) => {
    const c = document.createElement('canvas'); c.width = 480; c.height = 320
    const g = c.getContext('2d'); g.fillStyle = '#fff'; g.fillRect(0, 0, 480, 320)
    g.fillStyle = '#000'; g.font = '22px sans-serif'; g.fillText(w, 20, 50)
    return c.toDataURL('image/jpeg', 0.9)
  }, words)
  return { name: 'p.jpg', mimeType: 'image/jpeg', buffer: Buffer.from(url.split(',')[1], 'base64') }
}

const tag = String(Date.now()).slice(-5)
const SUGAR = `E2E 黑糖 ${tag}`
const STRAW = `E2E 吸管 ${tag}`
const HF = `E2E 鸿发 ${tag}`
const DAIRY = `E2E 乳业 ${tag}`
const base = '/merchant/branches/1'
const M = 1000 // quantities are in thousandths of the base unit

const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')
const overview = async () => (await api(owner, 'GET', `${base}/stock`)).body
const book = async (name) => (await overview()).items.find(x => x.name === name)
const due = async (name) => (await api(owner, 'GET', `${base}/stock/suppliers`)).body.suppliers.find(s => s.name === name).due ?? 0

// ---- brown sugar by the bag, straws by the pack, a cash supplier and a monthly one ----
const sugar = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: SUGAR, unit: 'g',
  units: [{ name: '袋', factor: 1000 * M, buy_default: true }] }), 'the sugar')
const straw = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'pack', name: STRAW, unit: 'pc',
  units: [{ name: '包', factor: 100 * M, buy_default: true }] }), 'the straws')
const bag = sugar.units[0].id
const hf = must(await api(owner, 'POST', `${base}/stock/suppliers`, { name: HF, terms: 'cash' }), '鸿发').id
const dairy = must(await api(owner, 'POST', `${base}/stock/suppliers`, { name: DAIRY, terms: 'month', terms_days: 30 }), 'the dairy').id
// 鸿发 was paid ₱100 a bag last time
must(await api(owner, 'POST', `${base}/stock/receipts`, { supplier_id: hf, lines: [{ stock_item_id: sugar.id, unit_id: bag, unit_qty: 1 * M, price: 10000 }] }), 'the last time')
const hfOwed = await due(HF)
step(`${SUGAR} bought by the bag (₱100 from ${HF} last time), ${STRAW} by the pack`)

// ---- the owner lets the cook pay from the drawer ----
await owner.goto(BASE + '/merchant/staff')
await owner.click('[data-staff=kitchen1] button.op')
await owner.click(tid('staff-stock-all'))
const pays = owner.locator(tid('staff-stock-pay'))
if (!(await pays.getAttribute('class')).includes('on')) await pays.click()
await owner.locator(tid('staff-stock-pay-limit')).fill('2000')
await owner.locator(tid('staff-stock')).screenshot({ path: `${SHOTS}/kr00-staff-pay.png` })
await owner.click(tid('staff-save'))
await owner.waitForSelector(tid('staff-notice'))
const cookRow = (await api(owner, 'GET', `${base}/staff`)).body.staff.find(x => x.username === 'kitchen1')
expect(cookRow.stock_pay_limit, 200000, 'the cook may pay ₱2,000 a time')
step('the owner lets the cook pay cash suppliers from the drawer, ₱2,000 at most a time')

// ---- the cook takes sugar in from 鸿发 and pays from the drawer ----
const cook = await open({ width: 390, height: 844 })
await login(cook, 'kitchen1', '?next=/work')
await cook.waitForURL('**/work**')
await cook.click(tid('tab-me'))
const card = cook.locator(tid('work-stock'))
await card.waitFor()
await card.locator(tid('work-stock-receive')).click()
// orders waiting: 收货 asks which one first (docs/INVENTORY_FORM_DESIGN.md §12)
await cook.locator(`${tid('receive-form')}, ${tid('work-stock-choose')}`).first().waitFor()
if (await cook.locator(tid('work-stock-choose')).count()) await cook.click(`${tid('work-stock-choose')} [data-act=direct]`)
const rf = cook.locator(tid('receive-form'))
await rf.waitFor()
await rf.locator(tid('receive-supplier-pick')).selectOption({ label: HF })
const l0 = rf.locator(tid('receive-line')).first()
await l0.locator(tid('receive-item')).selectOption({ label: SUGAR })
await l0.locator(`${tid('receive-last')}:has-text("默认填这家上次的价")`).waitFor()
expect(await l0.locator(tid('receive-price')).inputValue(), '100', '鸿发’s last price, filled in')
await l0.locator(tid('receive-qty')).fill('1')
await l0.locator(tid('receive-price')).fill('115')
await l0.locator(`${tid('receive-up')}:has-text("15%")`).waitFor()
await l0.locator(`${tid('receive-last')}:has-text("贵了 15%")`).waitFor()
await rf.locator(tid('receive-add')).click()
const l1 = rf.locator(tid('receive-line')).nth(1)
await l1.locator(tid('receive-item')).selectOption({ label: STRAW })
await l1.locator(tid('receive-qty')).fill('1')
await l1.locator(`${tid('receive-last')}:has-text("这家没有上次的价")`).waitFor()
await rf.locator(tid('receive-post')).click()
await rf.locator(`${tid('receive-error')}:has-text("没有单价")`).waitFor()
await l1.locator(tid('receive-noprice')).waitFor()
await l1.locator(tid('receive-gift')).check()
await l1.locator(tid('receive-gift-pill')).waitFor()
const dr = rf.locator(tid('receive-drawer'))
await dr.waitFor()
ok((await dr.innerText()).includes('现结'), 'the drawer box says 鸿发 is paid on the spot')
await dr.locator(tid('receive-pay-on')).check()
await rf.locator(tid('receive-post')).click()
await rf.locator(`${tid('receive-error')}:has-text("收据")`).waitFor()
await dr.locator(tid('stock-photo-input')).setInputFiles(await photo(cook, 'RECEIPT 115.00'))
await dr.locator(tid('stock-photo')).first().waitFor()
ok((await rf.locator(tid('receive-post')).innerText()).includes('付'), 'the button says it pays')
await shot(cook, 'kr01-direct')
await rf.locator(tid('receive-post')).click()
await card.locator(tid('work-stock-notice') + ':has-text("已入库")').waitFor()
const rk = (await card.locator(tid('work-stock-notice')).innerText()).match(/RK-\d+/)[0]
const docs = (await api(owner, 'GET', `${base}/stock/receipts`)).body.docs
const d1 = docs.find(d => d.no === rk)
expect(d1.total, 11500, 'the sugar ₱115.00, the straws ₱0')
expect(d1.paid, 11500, 'paid on the spot')
ok(d1.lines.some(l => l.stock_item_id === straw.id && l.gift && l.amount === 0), 'the straws given for nothing')
expect(await due(HF), hfOwed, '鸿发 is owed nothing more')
expect((await book(STRAW)).level.qty, 100 * M, 'a pack of 100 straws on the book')
const last = (await api(owner, 'GET', `${base}/stock/last-prices?supplier_id=${hf}`)).body.prices
ok(!last.some(p => p.stock_item_id === straw.id), 'straws given for nothing set no last price')
expect(last.find(p => p.stock_item_id === sugar.id).amount, 11500, 'the sugar’s last price is now ₱115')
step(`${rk}: the cook took a bag at ₱115 (15% dearer) and a pack of straws given for nothing, paid ₱115.00 from the drawer with the receipt`)

// ---- an order of 4 bags: one fewer came, one refused ----
const order = must(await api(owner, 'POST', `${base}/stock/orders`, { supplier_id: dairy,
  lines: [{ stock_item_id: sugar.id, unit_id: bag, unit_qty: 4 * M, price: 10000 }] }), 'the order')
must(await api(owner, 'POST', `${base}/stock/orders/${order.id}/send`), 'sent')
const dh = order.no
const owed = await due(DAIRY)
await cook.reload()
await cook.click(tid('tab-me'))
await card.locator(`${tid('work-order')}[data-doc="${dh}"] [data-act=receive]`).click()
const of = cook.locator(`${tid('receive-form')}[data-order="${dh}"]`)
await of.waitFor()
const ol = of.locator(tid('receive-line')).first()
expect(await ol.locator(tid('receive-got')).innerText(), '4', 'as ordered to start with')
await ol.locator(tid('receive-off')).click()
const sh = cook.locator(tid('receive-off-sheet'))
await sh.waitFor()
await sh.locator(tid('receive-off-short')).check()
expect(await sh.locator(tid('receive-came')).inputValue(), '3', 'one fewer to start with')
await sh.locator(tid('receive-off-reject')).check()
await sh.locator(`${tid('receive-reason')}[data-reason=expired]`).click()
await sh.locator(`${tid('receive-off-sum')}:has-text("入库 2 袋")`).waitFor()
await sh.locator(tid('receive-off-ok')).click()
await sh.locator(`${tid('receive-off-error')}:has-text("照片")`).waitFor()
await sh.locator(tid('stock-photo-input')).setInputFiles(await photo(cook, 'EXPIRED'))
await sh.locator(tid('stock-photo')).first().waitFor()
await shot(cook, 'kr02-not-right')
await sh.locator(tid('receive-off-ok')).click()
await sh.waitFor({ state: 'detached' })
await ol.locator(`${tid('receive-short')}:has-text("少送 1")`).waitFor()
await ol.locator(`${tid('receive-rej-pill')}:has-text("拒收 1 · 过期")`).waitFor()
await ol.locator(`${tid('receive-left')}:has-text("还差 2")`).waitFor()
expect(await ol.locator(tid('receive-got')).innerText(), '2', '2 bags taken in')
await of.locator(tid('receive-next')).click()
const ck = of.locator(tid('receive-check'))
await ck.waitFor()
await ck.locator(tid('receive-note-must')).waitFor()
await ck.locator(tid('receive-rest')).waitFor()
await of.locator(tid('receive-post')).click()
await of.locator(`${tid('receive-error')}:has-text("送货单")`).waitFor()
await ck.locator(tid('stock-photo-input')).setInputFiles(await photo(cook, 'DELIVERY NOTE'))
await ck.locator(tid('stock-photo')).first().waitFor()
await shot(cook, 'kr03-check')
await of.locator(tid('receive-post')).click()
await of.locator(tid('receive-done')).waitFor()
await of.locator(tid('receive-driver')).waitFor()
await shot(cook, 'kr04-done')
await of.locator(tid('receive-done-ok')).click()
await card.locator(tid('work-stock-notice') + ':has-text("已入库")').waitFor()
const rk2 = (await card.locator(tid('work-stock-notice')).innerText()).match(/RK-\d+/)[0]
const d2 = (await api(owner, 'GET', `${base}/stock/receipts`)).body.docs.find(d => d.no === rk2)
const line = d2.lines[0]
expect(line.qty, 2000 * M, '2 bags in')
expect(line.short, 1000 * M, 'a bag short')
expect(line.rejected, 1000 * M, 'a bag refused')
expect(line.reject_reason, 'expired', 'as expired')
expect(line.photos.length, 1, 'with its photo')
expect(d2.photos.length, 1, 'the delivery note')
expect(await due(DAIRY), owed + 20000, 'the store owes the dairy for 2 bags')
const po = (await api(owner, 'GET', `${base}/stock/orders`)).body.docs.find(d => d.no === dh)
expect(po.status, 'partial', 'the order still waits for 2')
step(`${rk2} against ${dh}: 1 short, 1 refused as expired with a photo, the delivery note photographed; 2 bags in, ₱200 owed, the order still open`)

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('stock receiving e2e passed')

})().catch(e => { console.error(e); process.exit(1) })
