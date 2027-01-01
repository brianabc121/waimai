// Sending to another store, taking in what it sent and counting as pages
// with a grid on a computer (docs/INVENTORY_FORM_DESIGN.md §14.6, the second
// batch, part three), in a real browser. A merchant of its own with two
// stores (made through the platform's API). 总店 writes a transfer of pearls
// to BGC 店 (no 要货单 since 2026-12-13): what it has and what it costs at
// the average beside how many; BGC 店 takes in 4.8 of the 5 kg: short 200 g shown and
// pointed at; 总店 counts a sheet row after row (4 kg and 300 g loose, 12
// cups), the book and the difference beside it, and hands it in with
// Ctrl+Enter.
// Usage: BASE_URL=http://localhost:8080 node e2e/stock_gridtransfer.cjs   (needs seed data, OTP_DEV_ECHO)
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
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json',
    'Idempotency-Key': 'kgt-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
// a photo of what came, drawn in the page
const photo = async (page, words) => {
  const url = await page.evaluate((w) => {
    const c = document.createElement('canvas'); c.width = 480; c.height = 320
    const g = c.getContext('2d'); g.fillStyle = '#fff'; g.fillRect(0, 0, 480, 320)
    g.fillStyle = '#000'; g.font = '22px sans-serif'; g.fillText(w, 20, 50)
    return c.toDataURL('image/jpeg', 0.9)
  }, words)
  return { name: 'p.jpg', mimeType: 'image/jpeg', buffer: Buffer.from(url.split(',')[1], 'base64') }
}

const tag = String(Date.now()).slice(-6)
const OWNER = `e2egt${tag}`
const RAW = `E2E 生珍珠 ${tag}`
const CUPS = `E2E 杯子 ${tag}`
const SHEET = `E2E 周盘 ${tag}`
const M = 1000 // quantities are in thousandths of the base unit

// ---- the platform makes a merchant with two stores ----
const admin = await open({ width: 1280, height: 800 })
await admin.goto(BASE + '/admin/login')
const first = must(await api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
must(await api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 表格调拨 ${tag}`, branch_name: '总店', slug: `e2egt-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '老板' } }), 'the merchant')
const hqID = m.branch_id
const bgcID = must(await api(admin, 'POST', `/admin/merchants/${m.merchant_id}/branches`, { name: 'BGC 店', slug: `e2egt-bgc-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP' }), 'BGC 店').id
await admin.context().close()
const hqBase = `/merchant/branches/${hqID}`
const bgcBase = `/merchant/branches/${bgcID}`

// the owner in two windows, one on each store
async function ownerAt(branch, viewport) {
  const page = await open(viewport)
  await page.goto(BASE + '/login')
  await page.fill('input[autocomplete=username]', OWNER)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL('**/login/pick**')
  await page.click(`${tid('pick-row')}[data-branch="${branch}"]`)
  await page.waitForURL(u => !u.pathname.startsWith('/login'))
  return page
}
const hq = await ownerAt(hqID, { width: 1440, height: 900 })
const bgc = await ownerAt(bgcID, { width: 1440, height: 900 })
for (const b of [hqBase, bgcBase]) { must(await api(hq, 'POST', `${b}/features/stock`, { on: true }), 'stock on'); must(await api(hq, 'PUT', `${b}/stock/settings`, { left_hint: 5 }), 'stock on: settings') }
// pearls by the kg, BGC 店 keeping 8 kg; cups counted one by one
const raw = must(await api(bgc, 'POST', `${bgcBase}/stock/items`, { class: 'raw', name: RAW, unit: 'g', code: `P${tag}`, par_qty: 8000 * M,
  units: [{ name: 'kg', factor: 1000 * M, buy_default: true }] }), 'the raw pearls').id
const cups = must(await api(hq, 'POST', `${hqBase}/stock/items`, { class: 'pack', name: CUPS, unit: 'pc' }), 'the cups').id
must(await api(hq, 'POST', `${hqBase}/stock/receipts`, { supplier_name: 'E2E 干货', lines: [{ stock_item_id: raw, unit_qty: 10000 * M, amount: 120000 },
  { stock_item_id: cups, unit_qty: 10 * M, amount: 1000 }] }), '总店 in')
must(await api(bgc, 'POST', `${bgcBase}/stock/receipts`, { supplier_name: 'E2E 干货', lines: [{ stock_item_id: raw, unit_qty: 2000 * M, amount: 26000 }] }), 'BGC 店 in')
step('two stores: 总店 10 kg pearls at ₱1,200 and 10 cups, BGC 店 2 kg keeping 8 kg')

const key = (page, k) => page.keyboard.press(k)
const focused = (page, grid, r, c) => page.waitForFunction(([g, r, c]) => document.activeElement?.getAttribute('data-testid') === c &&
  document.activeElement?.closest(`[data-testid="${g}"] tr`)?.getAttribute('data-row') === String(r), [grid, r, c])
const cellOf = (page, grid) => (r, c) => page.locator(`${tid(grid)} tr[data-row="${r}"] ${tid(c)}`)

// ---- 总店 writes the transfer: what it has, what it costs ----
await hq.goto(BASE + '/merchant/stock/transfer')
const hp = hq.locator(tid('transfer-panel'))
await hp.waitFor()
await hp.locator(tid('transfer-new')).click()
const send = hq.locator(`${tid('transfer-form')}[data-kind=transfer][data-mode=grid]`)
await send.waitFor()
await send.locator(tid('transfer-store')).selectOption(String(bgcID))
const sc = cellOf(hq, 'transfer-grid')
await sc(0, 'grid-item').click()
await hq.keyboard.type(`p${tag}`)
await hq.locator(`${tid('transfer-grid')} ${tid('grid-hits')} li[data-item="${RAW}"]`).waitFor()
await key(hq, 'Enter')
await focused(hq, 'transfer-grid', 0, 'grid-qty')
expect(await sc(0, 'grid-unit').inputValue(), '千克', 'by the kg (shown as 千克)')
expect(await sc(0, 'grid-have').innerText(), '10', '总店 has 10 kg')
await hq.keyboard.type('5')
await key(hq, 'Tab')
expect(await sc(0, 'grid-cost').innerText(), '₱600', '5,000 g at ₱0.12')
await shot(hq, 'kgt02-send')
const sent = hq.waitForResponse(r => r.url().endsWith('/stock/transfers') && r.request().method() === 'POST')
await sc(0, 'grid-qty').click()
await key(hq, 'Control+Enter')
const db = await (await sent).json()
expect(db.lines[0].unit_qty, 5 * M, '5 kg sent')
await hp.locator(`${tid('transfer-notice')}:has-text("${db.no}")`).waitFor()
step(`总店 wrote and sent ${db.no} on the grid: 5 kg (has 10), ₱600 at the average`)

// ---- BGC 店 takes in 4.8 kg: short 200 g ----
await bgc.goto(BASE + '/merchant/stock/transfer')
const bp = bgc.locator(tid('transfer-panel'))
await bp.locator(`${tid('transfer-row')}[data-doc="${db.no}"]`).click()
await bp.locator('[data-act=receive]').click()
const rf = bgc.locator(`${tid('transfer-receive')}[data-mode=grid]`)
await rf.waitFor()
const rc = cellOf(bgc, 'transfer-receive-grid')
expect(await rc(0, 'grid-sent').innerText(), '5000', '5,000 g sent')
expect(await rc(0, 'grid-got').inputValue(), '5000', 'what was sent is filled in')
await rc(0, 'grid-got').click()
await bgc.keyboard.type('4800')
await key(bgc, 'Tab')
expect(await rc(0, 'grid-short').innerText(), '200', '200 g short')
await rf.locator(`${tid('grid-watch-item')}:has-text("200 克")`).waitFor()
// short: with a photo of what came (G1)
await rf.locator(tid('stock-photo-input')).setInputFiles(await photo(bgc, 'SHORT 200 G'))
await rf.locator(tid('stock-photo')).waitFor()
await shot(bgc, 'kgt03-receive')
const taken = bgc.waitForResponse(r => r.url().endsWith(`/stock/transfers/${db.id}/receive`))
await rc(0, 'grid-got').click()
await key(bgc, 'Control+Enter')
expect((await taken).status(), 200, 'taken in')
await rf.waitFor({ state: 'detached' })
const lb = (await api(bgc, 'GET', `${bgcBase}/stock`)).body.items.find(x => x.id === raw).level
expect(lb.qty, 6800 * M, 'BGC 店 has 2,000 + 4,800 g')
step(`BGC 店 took in 4,800 g of ${db.no}: 200 g short pointed at`)

// ---- 总店 counts row after row: packs, loose, the book beside it ----
must(await api(hq, 'POST', `${hqBase}/stock/count-sheets`, { name: SHEET, item_ids: [raw, cups], blind: false }), 'the sheet')
await hq.goto(BASE + '/merchant/stock/count')
await hq.locator(`[data-sheet="${SHEET}"] [data-act=start]`).click()
const run = hq.locator(`${tid('count-run')}[data-mode=grid]`)
await run.waitFor()
const cc = cellOf(hq, 'count-grid')
const rowOf = async (name) => (await cc(0, 'grid-item').innerText()).startsWith(name) ? 0 : 1
const ri = await rowOf(RAW)
const ci = 1 - ri
ok(await cc(ci, 'grid-pack0').getAttribute('data-r') === null, 'cups have no pack to write')
// A row's writes go one after another. The grid writes at each key typed
// ("3", "30", "300"): three on their way at once reached the server in any
// order, 4 kg 30 g could be the last taken, and the count went in with it.
// Each write is held a moment here, so that the next key is typed meanwhile.
// (Another row's write goes beside it: counted by the row.)
const flying = {}
let most = 0, writes = 0
const lineWrite = /\/stock\/counts\/\d+\/lines\/\d+$/
await hq.route(lineWrite, async route => {
  const row = route.request().url().split('/').pop()
  flying[row] = (flying[row] || 0) + 1; writes++; most = Math.max(most, flying[row])
  await new Promise(r => setTimeout(r, 150))
  const res = await route.fetch()
  flying[row]--
  await route.fulfill({ response: res })
})
await cc(0, ri === 0 ? 'grid-pack0' : 'grid-loose').click()
if (ri === 0) {
  await hq.keyboard.type('4'); await key(hq, 'Enter')
  await focused(hq, 'count-grid', 0, 'grid-loose')
  await hq.keyboard.type('300'); await key(hq, 'Enter')
  await focused(hq, 'count-grid', 1, 'grid-loose')
  await hq.keyboard.type('12'); await key(hq, 'Enter')
} else {
  await hq.keyboard.type('12'); await key(hq, 'Enter')
  await focused(hq, 'count-grid', 1, 'grid-pack0')
  await hq.keyboard.type('4'); await key(hq, 'Enter')
  await focused(hq, 'count-grid', 1, 'grid-loose')
  await hq.keyboard.type('300'); await key(hq, 'Enter')
}
await run.locator(`${tid('count-progress')}:has-text("2 / 2")`).waitFor()
await hq.locator(`${tid('count-grid')} tr[data-row="${ri}"] ${tid('grid-diff')}:has-text("−700 克")`).waitFor()
while (Object.values(flying).some(n => n > 0)) await hq.waitForTimeout(50)
await hq.unroute(lineWrite)
ok(writes >= 3, `the rows were written: ${writes} writes`)
expect(most, 1, 'writes of one row on their way at once')
expect(await cc(ri, 'grid-loose').inputValue(), '300', 'the box keeps what was typed')
expect(await cc(ri, 'grid-sum').innerText(), '4300 克', '4 kg and 300 g')
expect(await cc(ci, 'grid-sum').innerText(), '12 个', '12 cups')
await hq.locator(`${tid('count-grid')} tr[data-row="${ri}"] ${tid('grid-diff')}:has-text("−700 克")`).waitFor()
expect(await cc(ri, 'grid-book').innerText(), '5000 克', 'the book: 10 kg − 5 kg sent')
await hq.locator(`${tid('count-grid')} tr[data-row="${ci}"] ${tid('grid-diff')}:has-text("+2 个")`).waitFor()
await shot(hq, 'kgt04-count')
const handed = hq.waitForResponse(r => r.url().endsWith('/submit') && r.url().includes('/stock/counts/'))
await cc(ci, 'grid-loose').click()
await key(hq, 'Control+Enter')
const ct = await (await handed).json()
ok(['submitted', 'posted'].includes(ct.status), `handed in: ${ct.status}`)
const raws = ct.lines.find(l => l.stock_item_id === raw)
expect(raws.qty, 4300 * M, 'the server has 4,300 g')
expect(raws.typed, '4 kg 300 g', 'as typed')
step(`总店 counted on the grid: 4 kg + 300 g = 4,300 g (book 5,000 g, −700 g), 12 cups (+2), handed in ${ct.no}`)

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('stock grid transfers and counts e2e passed')

})().catch(e => { console.error(e); process.exit(1) })
