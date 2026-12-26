// Templates of the stock documents written again and again (出入库模板,
// docs/INVENTORY_FORM_DESIGN.md §13, the third batch, part one), in a real
// browser. Goods in 照上次: the supplier's last receipt filled in. A template
// made in the back office (库存 → 模板): an order to 何记, the stock items
// typed in the grid, each filled up to its usual level or a fixed number,
// what it fills today beside it, the rows put in shelf order with Alt+↑. An
// order from it: one tap fills the supplier and the rows; a number changed
// and 下次也这样 changes the template. A write-off with no template: 存成模板？
// under it, kept blank; used the next time its rows come with nothing
// filled. The list by kind; on a phone the editor is cards.
// Usage: BASE_URL=http://localhost:8080 node e2e/stock_templates.cjs   (needs seed data)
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
    'Idempotency-Key': 'ktp-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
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
const STRAW = `E2E 吸管 ${tag}`
const HE = `E2E 何记 ${tag}`
const NAME = `何记 · 周一 ${tag}`
const base = '/merchant/branches/1'
const M = 1000 // quantities are in thousandths of the base unit

const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')
await owner.evaluate(() => { localStorage.setItem('kc.grid', '1'); for (const k of Object.keys(localStorage)) if (k.startsWith('kc.draft.') || k.startsWith('kc.tpl.no.')) localStorage.removeItem(k) })

// ---- taro by the bag (usual 5), coconut by the tin (usual 10), straws by the pack (no usual level), all from 何记 ----
const taro = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: TARO, unit: 'g', code: `F${tag}`, par_qty: 5000 * M,
  units: [{ name: '袋', factor: 1000 * M, buy_default: true }] }), 'the taro')
const bag = taro.units[0].id
const coco = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: COCO, unit: '罐', code: `G${tag}`, par_qty: 10 * M }), 'the coconut')
const straw = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: STRAW, unit: '包', code: `H${tag}` }), 'the straws')
const he = must(await api(owner, 'POST', `${base}/stock/suppliers`, { name: HE, terms: 'cash',
  items: [{ stock_item_id: taro.id, unit_id: bag, main: true }, { stock_item_id: coco.id, main: true }, { stock_item_id: straw.id, main: true }] }), '何记').id
const last = must(await api(owner, 'POST', `${base}/stock/receipts`, { supplier_id: he, lines: [{ stock_item_id: taro.id, unit_id: bag, unit_qty: 1 * M, price: 10000 },
  { stock_item_id: coco.id, unit_qty: 4 * M, price: 2000 }, { stock_item_id: straw.id, unit_qty: 1 * M, price: 500 }] }), 'the last time')
step(`${TARO} (1 bag in, usual 5), ${COCO} (4 tins in, usual 10), ${STRAW} (1 pack in) from ${HE}: ${last.no}`)

const key = (k) => owner.keyboard.press(k)
const focused = (grid, r, c) => owner.waitForFunction(([g, r, c]) => document.activeElement?.getAttribute('data-testid') === c &&
  document.activeElement?.closest(`[data-testid="${g}"] tr`)?.getAttribute('data-row') === String(r), [grid, r, c])
const cellOf = (grid) => (r, c) => owner.locator(`${tid(grid)} tr[data-row="${r}"] ${tid(c)}`)
async function typeItem(grid, r, code, name) {
  await cellOf(grid)(r, 'grid-item').click()
  await owner.keyboard.type(code)
  await owner.locator(`${tid(grid)} ${tid('grid-hits')} li[data-item="${name}"]`).waitFor()
  await key('Enter')
}
const rowsOf = async (grid) => owner.locator(`${tid(grid)} tbody tr[data-row]`).evaluateAll(trs => trs.map(tr =>
  [tr.querySelector('[data-testid="grid-item"]')?.value ?? '', tr.querySelector('[data-testid="grid-qty"]')?.value ?? '']).filter(x => x[0]))

// ---- goods in 照上次: 何记's last receipt, as it was ----
await owner.goto(BASE + '/merchant/stock/receive')
await owner.locator(tid('receipts-panel')).waitFor()
await owner.click(tid('stock-receive'))
const rc = owner.locator(`${tid('receive-form')}[data-mode=grid]`)
await rc.waitFor()
const prices = owner.waitForResponse(r => r.url().includes('/stock/last-prices?supplier_id='))
await rc.locator(tid('receive-supplier-pick')).selectOption({ label: HE })
await prices
await rc.locator(`${tid('tpl-bar')}[data-kind=receive]`).waitFor()
await rc.locator(tid('tpl-last')).click()
await rc.locator(`${tid('receive-tpl-note')}:has-text("${last.no}")`).waitFor()
const got = await rowsOf('receive-grid')
expect(got.length, 3, 'three rows as last time')
expect(JSON.stringify(got.find(x => x[0] === TARO)), JSON.stringify([TARO, '1']), '1 bag of taro')
expect(JSON.stringify(got.find(x => x[0] === COCO)), JSON.stringify([COCO, '4']), '4 tins')
expect(JSON.stringify(got.find(x => x[0] === STRAW)), JSON.stringify([STRAW, '1']), '1 pack')
const ti = got.findIndex(x => x[0] === TARO)
expect(await cellOf('receive-grid')(ti, 'grid-unit').inputValue(), '袋', 'by the bag')
expect(await cellOf('receive-grid')(ti, 'grid-price').inputValue(), '100', '何记’s last price')
step(`照上次: ${last.no} filled in again (1 bag, 4 tins, 1 pack), the last prices with them; nothing sent`)
await rc.locator(tid('receive-close')).click()
await rc.waitFor({ state: 'detached' })

// ---- the back office: an order template for 何记 ----
await owner.goto(BASE + '/merchant/stock/templates')
await owner.locator(tid('tpl-panel')).waitFor()
await owner.click(tid('tpl-new'))
const ed = owner.locator(`${tid('tpl-editor')}[data-mode=grid]`)
await ed.waitFor()
await ed.locator(tid('tpl-kind')).selectOption('order')
await ed.locator(tid('tpl-name')).fill(NAME)
await ed.locator(tid('tpl-supplier')).selectOption({ label: HE })
const ec = cellOf('tpl-grid')
await typeItem('tpl-grid', 0, `f${tag}`, TARO)
await focused('tpl-grid', 0, 'grid-how')
expect(await ec(0, 'grid-how').inputValue(), '补到标准量', 'taro has a usual level: up to it')
expect(await ec(0, 'grid-today').innerText(), '4 袋', '5 − 1 = 4 bags today')
// Enter goes on: past up to the usual level to a new row
async function typeHere(grid, code, name) {
  await owner.keyboard.type(code)
  await owner.locator(`${tid(grid)} ${tid('grid-hits')} li[data-item="${name}"]`).waitFor()
  await key('Enter')
}
await key('Enter')
await focused('tpl-grid', 1, 'grid-item')
await typeHere('tpl-grid', `g${tag}`, COCO)
await focused('tpl-grid', 1, 'grid-how')
expect(await ec(1, 'grid-today').innerText(), '6 罐', '10 − 4 = 6 tins today')
await key('Enter')
await focused('tpl-grid', 2, 'grid-item')
await typeHere('tpl-grid', `h${tag}`, STRAW)
await focused('tpl-grid', 2, 'grid-how')
expect(await ec(2, 'grid-how').inputValue(), '固定数', 'no usual level: a fixed number')
await key('Enter')
await focused('tpl-grid', 2, 'grid-qty')
await owner.keyboard.type('2')
await key('Tab')
expect(await ec(2, 'grid-today').innerText(), '2 包', '2 packs')
// shelf order: the straws before the coconut
await ec(2, 'grid-qty').click()
await key('Alt+ArrowUp')
expect(await ec(1, 'grid-item').inputValue(), STRAW, 'the straws moved up')
expect(await ec(2, 'grid-item').inputValue(), COCO, 'the coconut after them')
// up to the usual level where there is none is pointed at
await ec(1, 'grid-how').selectOption({ label: '补到标准量' })
await ed.locator(`${tid('grid-watch-item')}:has-text("还没设标准量")`).waitFor()
await ec(1, 'grid-how').selectOption({ label: '固定数' })
await ed.locator(`${tid('grid-watch-item')}:has-text("还没设标准量")`).waitFor({ state: 'detached' })
expect(await ec(1, 'grid-qty').inputValue(), '2', 'the number kept')
await shot(owner, 'ktp01-editor')
const made = owner.waitForResponse(r => r.url().endsWith('/stock/templates') && r.request().method() === 'POST')
await ec(1, 'grid-qty').click()
await key('Control+Enter')
const tpl = await (await made).json()
await ed.waitFor({ state: 'detached' })
expect(tpl.lines.map(l => `${l.stock_item_id}:${l.how}:${l.unit_qty}`).join(','), `${taro.id}:par:null,${straw.id}:fixed:${2 * M},${coco.id}:par:null`, 'the rows as kept')
await owner.locator(`${tid('tpl-row')}[data-name="${NAME}"]`).waitFor()
step(`库存 → 模板: "${NAME}" for ${HE}: taro and coconut up to the usual level (4 bags, 6 tins today), 2 packs of straws, in shelf order`)

// ---- an order from it: one tap; a number changed, 下次也这样 ----
await owner.goto(BASE + '/merchant/stock/buy?v=orders')
await owner.locator(tid('buy-panel')).waitFor()
await owner.click(tid('order-new'))
const order = owner.locator(`${tid('order-sheet')}[data-mode=grid]`)
await order.waitFor()
await order.locator(`${tid('tpl-use')}[data-name="${NAME}"]`).click()
await order.locator(`${tid('order-notice')}:has-text("${NAME}")`).waitFor()
expect(await order.locator(tid('order-supplier')).inputValue(), String(he), 'the supplier filled in')
expect(JSON.stringify(await rowsOf('order-grid')), JSON.stringify([[TARO, '4'], [STRAW, '2'], [COCO, '6']]), 'the rows in shelf order, filled up')
const oc = cellOf('order-grid')
await oc(1, 'grid-qty').click()
await owner.keyboard.press('Control+A')
await owner.keyboard.type('3')
await key('Tab')
const saved = owner.waitForResponse(r => r.url().endsWith('/stock/orders') && r.request().method() === 'POST')
await key('Control+Enter')
const po = await (await saved).json()
expect(po.template_id, tpl.id, 'the order remembers its template')
await order.locator(tid('tpl-keep')).waitFor()
await order.locator(`${tid('tpl-keep')} input`).check()
await shot(owner, 'ktp02-order')
await order.locator(tid('order-send')).click()
const sent = owner.locator(`${tid('order-sheet')}[data-status=sent]`)
await sent.waitFor()
await owner.locator(`${tid('buy-notice')}:has-text("改好了")`).waitFor()
const after = must(await api(owner, 'GET', `${base}/stock/templates?kind=order`), 'the templates').templates.find(x => x.id === tpl.id)
expect(after.uses, 1, 'used once')
expect(after.lines.find(l => l.stock_item_id === straw.id).unit_qty, 3 * M, '3 packs next time')
expect(after.lines.find(l => l.stock_item_id === taro.id).how, 'par', 'taro still up to the usual level')
step(`用模板: ${po.no} filled in one tap (4 bags, 2 → 3 packs, 6 tins); sent with 下次也这样 it changed the template to 3 packs`)
await sent.locator('.sheet-foot button').first().click()
await sent.waitFor({ state: 'detached' })

// ---- a write-off with no template: 存成模板？ kept blank; used next time ----
const reason = must(await api(owner, 'GET', `${base}/stock/waste-reasons`), 'the reasons').reasons.find(r => !r.photo && !r.archived)
for (const x of must(await api(owner, 'GET', `${base}/stock/templates?kind=waste`), 'the write-off templates').templates)
  if (x.reason_id === reason.id) must(await api(owner, 'DELETE', `${base}/stock/templates/${x.id}`), 'an older one gone')
await owner.goto(BASE + '/merchant/stock/waste')
await owner.click(tid('stock-waste-new'))
const ws = owner.locator(`${tid('waste-form')}[data-mode=grid]`)
await ws.waitFor()
await typeItem('waste-grid', 0, `h${tag}`, STRAW)
await focused('waste-grid', 0, 'grid-qty')
await owner.keyboard.type('1')
await ws.locator(`[data-reason="${reason.code || reason.name}"]`).click()
const wasted = owner.waitForResponse(r => r.url().endsWith('/stock/wastes') && r.request().method() === 'POST')
await cellOf('waste-grid')(0, 'grid-qty').click()
await key('Control+Enter')
const w = await (await wasted).json()
await ws.waitFor({ state: 'detached' })
const offer = owner.locator(`${tid('tpl-offer')}[data-kind=waste]`)
await offer.waitFor()
const wname = await offer.locator(tid('tpl-offer-name')).inputValue()
ok(wname.length > 0, 'named after the reason')
ok(await offer.locator(`${tid('tpl-offer-blank')}.on`).isVisible(), 'a write-off is kept blank')
await shot(owner, 'ktp03-offer')
const kept = owner.waitForResponse(r => r.url().endsWith('/stock/templates') && r.request().method() === 'POST')
await offer.locator(tid('tpl-offer-save')).click()
const wt = await (await kept).json()
await offer.locator(tid('tpl-offer-done')).waitFor()
expect(wt.reason_id, reason.id, 'its reason kept')
expect(wt.lines.map(l => l.how).join(), 'blank', 'its row blank')
step(`${w.no} written off; 存成模板？ kept "${wname}" with its row blank`)

// the template used before the reasons are read: its reason is picked once they are
let reasonsRead
const gate = new Promise(done => { reasonsRead = done })
const holdReasons = async r => { await gate; await r.fallback() }
await owner.route('**/stock/waste-reasons', holdReasons)
await owner.click(tid('stock-waste-new'))
await ws.waitFor()
await ws.locator(`${tid('tpl-use')}[data-name="${wname}"]`).click()
await ws.locator(`${tid('waste-notice')}:has-text("${wname}")`).waitFor()
reasonsRead()
await owner.unroute('**/stock/waste-reasons', holdReasons)
expect(JSON.stringify(await rowsOf('waste-grid')), JSON.stringify([[STRAW, '']]), 'the straws with nothing filled')
await ws.locator(`${tid('grid-watch-item')}:has-text("还没选原因")`).waitFor({ state: 'detached' })
await ws.locator(tid('waste-close')).click()
await ws.waitFor({ state: 'detached' })
step(`the write-off from "${wname}": the straws listed with nothing filled, the reason chosen`)

// ---- the list by kind ----
await owner.goto(BASE + '/merchant/stock/templates')
await owner.locator(`${tid('tpl-row')}[data-name="${NAME}"]`).waitFor()
ok(await owner.locator(`${tid('tpl-row')}[data-name="${wname}"][data-kind=waste]`).isVisible(), 'the write-off template listed')
expect((await owner.locator(`${tid('tpl-row')}[data-name="${NAME}"]`).innerText()).includes('用了 1 次'), true, 'used once')
await shot(owner, 'ktp04-list')
await owner.locator('[data-filter=waste]').click()
expect(await owner.locator(`${tid('tpl-row')}[data-kind=order]`).count(), 0, 'only write-offs')
await owner.locator(`${tid('tpl-row')}[data-name="${wname}"] ${tid('tpl-drop')}`).click()
await owner.locator(tid('tpl-notice')).waitFor()
await owner.locator(`${tid('tpl-row')}[data-name="${wname}"]`).waitFor({ state: 'detached' })
step('模板页: by kind, who for, how many, how filled and when last used; one deleted')

// ---- a phone: the editor as cards ----
await owner.setViewportSize({ width: 390, height: 844 })
await owner.locator('[data-filter=all]').click()
await owner.locator(`${tid('tpl-row')}[data-name="${NAME}"]`).click()
const card = owner.locator(`${tid('tpl-editor')}:not([data-mode=grid])`)
await card.waitFor()
expect(await card.locator(tid('tpl-line')).count(), 3, 'three rows')
expect(await card.locator(tid('tpl-qty')).nth(1).inputValue(), '3', '3 packs')
await shot(owner, 'ktp05-phone')
step('on a phone the template is cards: each row its stock item, unit, how, number and what it fills today')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('stock templates e2e passed')

})().catch(e => { console.error(e); process.exit(1) })
