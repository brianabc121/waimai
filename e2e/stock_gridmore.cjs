// The grid's tools on a computer (docs/INVENTORY_FORM_DESIGN.md §14.4–14.5,
// the second batch), in a real browser. A stock item is found by its own
// code and by the initials of its name's pinyin; the row says what is on
// the way and the last prices; F7 picks many at once and 按标准量补齐 fills
// each up (usual − in stock − on the way, by the buying unit), adding to the
// rows already there; rows copied from Excel are pasted: by name, by a
// barcode, and a name nobody knew put by hand (and found by itself the next
// time); the grid is copied out as a table; a receipt not sent is kept on
// this computer and taken up again after a reload; Alt+N makes a new stock
// item of what was typed and puts it in the row; Ctrl+Enter sends it all.
// Usage: BASE_URL=http://localhost:8080 node e2e/stock_gridmore.cjs   (needs seed data)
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
  await ctx.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: BASE })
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
    'Idempotency-Key': 'kgm-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }

const tag = String(Date.now()).slice(-5)
// the digits as Chinese numerals: a name whose pinyin initials are this run's own
const cn = [...tag].map(d => '零一二三四五六七八九'[d]).join('')
const ini = [...tag].map(d => 'lyesswlqbj'[d]).join('')
const TARO = `E2E 芋圆粉 ${tag}`
const COCO = `E2E 椰果${cn}`
const CUPS = `E2E 纸杯 ${tag}`
const NEW = `E2E 新到的料 ${tag}`
const ODD = `纸杯大号${tag}`
const BAR = `69${tag}0001`
const LIN = `E2E 林记 ${tag}`
const base = '/merchant/branches/1'
const M = 1000 // quantities are in thousandths of the base unit

const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')

// ---- taro by the bag (usual 5 bags), coconut (usual 10 tins), cups with a barcode ----
const taro = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: TARO, unit: 'g', code: `T${tag}`, par_qty: 5000 * M,
  units: [{ name: '袋', factor: 1000 * M, buy_default: true }] }), 'the taro')
const bag = taro.units[0].id
const coco = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: COCO, unit: '罐', code: `C${tag}`, par_qty: 10 * M }), 'the coconut')
const cups = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'pack', name: CUPS, unit: 'pc', barcodes: [BAR] }), 'the cups')
const lin = must(await api(owner, 'POST', `${base}/stock/suppliers`, { name: LIN, terms: 'cash' }), '林记').id
// 1 bag in at ₱100; 2 bags ordered and on the way
must(await api(owner, 'POST', `${base}/stock/receipts`, { supplier_id: lin, lines: [{ stock_item_id: taro.id, unit_id: bag, unit_qty: 1 * M, price: 10000 }] }), 'the last time')
const po = must(await api(owner, 'POST', `${base}/stock/orders`, { supplier_id: lin,
  lines: [{ stock_item_id: taro.id, unit_id: bag, unit_qty: 2 * M, price: 10000 }] }), 'the order')
must(await api(owner, 'POST', `${base}/stock/orders/${po.id}/send`), 'sent')
step(`${TARO} (T${tag}, 1 bag in, 2 on the way, usual 5), ${COCO} (C${tag}, usual 10), ${CUPS} (barcode ${BAR})`)

// ---- found by the code and by the pinyin's initials; the row's buying ----
await owner.goto(BASE + '/merchant/stock/receive')
await owner.locator(tid('receipts-panel')).waitFor()
await owner.evaluate(() => { for (const k of Object.keys(localStorage)) if (k.startsWith('kc.draft.receive.')) localStorage.removeItem(k) })
await owner.click(tid('stock-receive'))
const page = owner.locator(`${tid('receive-form')}[data-mode=grid]`)
await page.waitFor()
const prices = owner.waitForResponse(r => r.url().includes('/stock/last-prices?supplier_id='))
await page.locator(tid('receive-supplier-pick')).selectOption({ label: LIN })
await prices
const grid = page.locator(tid('receive-grid'))
const cell = (r, c) => grid.locator(`tr[data-row="${r}"] ${tid(c)}`)
const key = (k) => owner.keyboard.press(k)
const focused = (r, c) => owner.waitForFunction(([r, c]) => document.activeElement?.getAttribute('data-testid') === c &&
  document.activeElement?.closest('tr')?.getAttribute('data-row') === String(r), [r, c])
await cell(0, 'grid-item').click()
await owner.keyboard.type(`t${tag}`)
const hit = grid.locator(`${tid('grid-hits')} li`).first()
await hit.waitFor()
expect(await hit.getAttribute('data-item'), TARO, 'the code (any case) finds the taro first')
await key('Enter')
await focused(0, 'grid-qty')
await owner.keyboard.type('2')
await key('Enter')
expect(await cell(0, 'grid-price').inputValue(), '100', 'the last price')
await page.locator(`${tid('grid-row-way')}:has-text("2 袋")`).waitFor()
await page.locator(`${tid('grid-row-prices')}:has-text("₱100")`).waitFor()
await key('Enter')
await focused(1, 'grid-item')
await owner.keyboard.type('yg' + ini)
await grid.locator(`${tid('grid-hits')} li[data-item="${COCO}"]`).waitFor()
await key('Enter')
await focused(1, 'grid-qty')
await owner.keyboard.type('3')
await key('Enter')
await owner.keyboard.type('20')
await key('Enter')
step(`t${tag} found ${TARO}, yg${ini} found ${COCO}; the row says 2 bags on the way and ₱100 last`)

// ---- F7: fill up to the usual level, added to the rows there ----
await key('F7')
const pick = owner.locator(tid('stock-pick'))
await pick.waitFor()
await pick.locator(`${tid('pick-tab')}[data-tab=recent]`).waitFor()
await pick.locator(tid('pick-find')).fill(`T${tag}`)
await pick.locator(tid('pick-fill')).click()
expect(await pick.locator(`${tid('pick-row')}[data-item="${TARO}"] ${tid('pick-qty')}`).inputValue(), '2', '5 − 1 − 2 = 2 bags')
await pick.locator(tid('pick-find')).fill(`C${tag}`)
await pick.locator(tid('pick-fill')).click()
expect(await pick.locator(`${tid('pick-row')}[data-item="${COCO}"] ${tid('pick-qty')}`).inputValue(), '10', '10 tins')
await shot(owner, 'kgm00-pick')
await pick.locator(tid('pick-in')).click()
await pick.waitFor({ state: 'detached' })
expect(await cell(0, 'grid-qty').inputValue(), '4', 'the taro: 2 + 2 bags')
expect(await cell(1, 'grid-qty').inputValue(), '13', 'the coconut: 3 + 10 tins')
step('F7: 按标准量补齐 gave 2 bags (5 − 1 − 2) and 10 tins, added to the rows there (4 bags, 13 tins)')

// ---- pasted from Excel: by name, by barcode, one put by hand ----
const pasteAt = async (r, text) => {
  const target = cell(r, 'grid-item')
  await target.click()
  await target.evaluate((el, text) => {
    const dt = new DataTransfer()
    dt.setData('text/plain', text)
    el.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true }))
  }, text)
}
const rows = await grid.locator('tr[data-row]').count()
await pasteAt(rows - 1, `名称\t数量\t单位\t单价\n${CUPS}\t100\tpc\t0.5\n${BAR}\t50\t\t0.5\n${ODD}\t20\t\t0.5`)
const paste = owner.locator(tid('stock-paste'))
await paste.waitFor()
expect(await paste.locator(`${tid('paste-row')}[data-row="0"] ${tid('paste-match')}`).innerText(), '名称一样', 'by its name')
expect(await paste.locator(`${tid('paste-row')}[data-row="1"] ${tid('paste-match')}`).innerText(), '条码', 'by its barcode')
ok(await paste.locator(tid('paste-in')).isDisabled(), 'a red row keeps them out')
await paste.locator(`${tid('paste-row')}[data-row="2"] ${tid('paste-item')}`).selectOption({ label: CUPS })
await shot(owner, 'kgm01-paste')
const named = owner.waitForResponse(r => r.url().endsWith('/stock/paste/names'))
await paste.locator(tid('paste-in')).click()
expect((await named).status(), 200, 'the name put by hand is remembered')
expect(await cell(rows - 1, 'grid-item').inputValue(), CUPS, 'pasted where it was pasted')
expect(await cell(rows - 1, 'grid-qty').inputValue(), '100', '100 cups')
expect(await cell(rows, 'grid-qty').inputValue(), '50', '50 by the barcode')
expect(await cell(rows + 1, 'grid-qty').inputValue(), '20', '20 put by hand')
expect(await cell(rows + 1, 'grid-price').inputValue(), '0.5', 'at its price')
step('pasted 3 rows from Excel: by name, by barcode, one picked by hand')

// ---- copied out as a table ----
await page.locator(tid('grid-copy')).click()
await page.locator(tid('grid-copied')).waitFor()
const copied = await owner.evaluate(() => navigator.clipboard.readText())
ok(copied.split('\n')[0].includes('库存品') && copied.includes(`${TARO}\t`) && copied.split('\n').length === 6, `the table copied: ${copied}`)
step('the grid copied out as a table (a head and 5 rows)')

// ---- kept on this computer: after a reload it is taken up again ----
await owner.waitForTimeout(1200)
await owner.reload()
await owner.locator(tid('receipts-panel')).waitFor()
await owner.click(tid('stock-receive'))
await page.waitFor()
await page.locator(tid('grid-draft')).waitFor()
await page.locator(tid('grid-draft-on')).click()
await page.locator(tid('grid-draft')).waitFor({ state: 'detached' })
expect(await cell(0, 'grid-item').inputValue(), TARO, 'the draft’s first row')
expect(await cell(1, 'grid-qty').inputValue(), '13', 'and its quantities')
// the draft is on this computer, the names of the suppliers come from the server: shown once they are here
await page.locator(`${tid('receive-supplier-pick')} option[value="${lin}"]`).waitFor({ state: 'attached' })
expect(await page.locator(tid('receive-supplier-pick')).inputValue(), String(lin), 'and its supplier')
step('a reload: the receipt not sent was there to go on with')

// ---- Alt+N: a new stock item of what was typed ----
await page.locator(tid('receive-add')).click()
const at = (await grid.locator('tr[data-row]').count()) - 1
await cell(at, 'grid-item').click()
await owner.keyboard.type(NEW)
await grid.locator(tid('grid-new')).waitFor()
await key('Alt+n')
const form = owner.locator(tid('stock-item-form'))
await form.waitFor()
expect(await form.locator(tid('stock-item-name')).inputValue(), NEW, 'named as typed')
await form.locator(tid('stock-item-unit')).fill('kg')
await form.locator(tid('stock-item-save')).click()
await form.waitFor({ state: 'detached' })
await owner.waitForFunction(([at, name]) => document.querySelector(`[data-testid="receive-grid"] tr[data-row="${at}"] [data-testid="grid-item"]`)?.value === name, [at, NEW])
await focused(at, 'grid-qty')
await owner.keyboard.type('1')
await key('Enter')
await owner.keyboard.type('5')
await key('Enter')
step(`Alt+N made ${NEW} and put it in row ${at + 1}`)

// ---- sent: what the page said; the draft gone ----
expect(await page.locator(tid('receive-total')).innerText(), '合计 ₱750', '4 × 100 + 13 × 20 + 170 × 0.5 + 5')
await shot(owner, 'kgm02-grid')
await key('Control+Enter')
await owner.locator(`${tid('stock-notice')}:has-text("RK-")`).waitFor()
const rk = (await owner.locator(tid('stock-notice')).innerText()).match(/RK-\d+/)[0]
const doc = (await api(owner, 'GET', `${base}/stock/receipts`)).body.docs.find(d => d.no === rk)
expect(doc.total, 75000, 'the server took in ₱750')
expect(doc.lines.length, 6, 'six rows')
expect(doc.lines[0].unit_qty, 4 * M, '4 bags')
expect(doc.lines[2].invoice_name, CUPS, 'the name as pasted')
const kept = await owner.evaluate(() => Object.keys(localStorage).filter(k => k.startsWith('kc.draft.receive.')).length)
expect(kept, 0, 'the draft is gone once sent')
step(`${rk}: ₱750.00 on the page and on the server; the draft gone`)

// ---- the name put by hand is found by itself the next time ----
await owner.click(tid('stock-receive'))
await page.waitFor()
await pasteAt(0, `${ODD}\t5\n${CUPS}\t1`)
await paste.waitFor()
expect(await paste.locator(`${tid('paste-row')}[data-row="0"] ${tid('paste-match')}`).innerText(), '上次这样对的', 'remembered')
expect(await paste.locator(`${tid('paste-row')}[data-row="0"] ${tid('paste-item')}`).inputValue(), String(cups.id), 'the cups')
await paste.locator(tid('paste-in')).click()
expect(await cell(0, 'grid-item').inputValue(), CUPS, 'in the grid')
step(`${ODD} was put to ${CUPS} by itself the next time`)

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('stock grid tools e2e passed')

})().catch(e => { console.error(e); process.exit(1) })
