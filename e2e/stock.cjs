// Inventory, first batch, in a real browser (docs/INVENTORY_DESIGN.md):
// the owner opens 库存 and sees the demo store's stock items; adds a new
// ingredient bought by the tin; takes two tins in at ₱250 a tin and sees the
// book and the average cost; the goods-in note lists the line. A customer
// buys a large milk tea and its recipe takes 120 ml of milk, shown in the
// stock moves with the order's number. The owner puts the bottled water on
// "by the piece" with one left; a customer buys it and it sells out by itself,
// on the storefront and on the stock overview; at a table the owner sells one
// more anyway (仍然卖) and the move says so; the owner takes more in and it
// is back. Every takeout order also takes a bag, set on the settings page.
// Scanning the water's case code takes cases in; the milk tea takes its own
// amount of pearls (个别商品单独改). Excel 期初: the template as it is shows
// its wrong row and takes nothing; a good sheet makes a syrup and adds milk
// in one opening document, which the owner then undoes. The owner ticks the
// cook on the staff page; the cook finds 库存 on the workbench, quantities
// only, and takes milk in there. 盘点: the owner sets a blind count sheet;
// the cook counts it on the phone; the owner sees the differences, has the
// matcha counted again and takes the count; the cook's closing checklist
// has the count and the goods in, ticked by themselves. 损耗: the cook writes off milk
// (at once) and the matcha (with a photo, waiting); the owner approves it,
// writes off milk teas by the recipe and undoes the matcha.
// Usage: BASE_URL=http://localhost:8080 node e2e/stock.cjs   (needs seed data)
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
    'Idempotency-Key': 'kc-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }

const tag = String(Date.now()).slice(-5)
const MATCHA = `E2E 抹茶粉 ${tag}`
const base = '/merchant/branches/1'
const M = 1000 // quantities are in thousandths of the base unit

const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')
const overview = async () => (await api(owner, 'GET', `${base}/stock`)).body
const book = async (name) => (await overview()).items.find(x => x.name === name)

// ---- the stock page: the demo store's items ----
await owner.click(tid('nav-stock'))
await owner.click(tid('nav-stock-home'))
await owner.waitForURL('**/merchant/stock')
await owner.locator(tid('stock-page')).waitFor()
await owner.locator(`${tid('stock-items')} tr[data-stock="鲜奶"]`).waitFor()
ok(!(await owner.locator(tid('stock-off')).count()), 'the demo store has stock on')
await owner.locator(tid('stock-worth')).waitFor()
await shot(owner, 'k01-overview')
step('the owner opens 库存 and sees the demo store\'s stock items, the value on the book')

// ---- a new ingredient bought by the tin ----
await owner.click(tid('stock-new'))
await owner.locator(tid('stock-item-form')).waitFor()
await owner.click(`${tid('stock-item-form')} [data-class=raw]`)
await owner.fill(tid('stock-item-name'), MATCHA)
await owner.fill(tid('stock-item-unit'), 'g')
await owner.click(tid('stock-unit-add'))
await owner.fill(tid('stock-unit-name'), '罐')
await owner.fill(tid('stock-unit-factor'), '500')
await owner.click(tid('stock-item-save'))
await owner.locator(tid('stock-notice') + ':has-text("已保存")').waitFor()
const row = owner.locator(`${tid('stock-items')} tr[data-stock="${MATCHA}"]`)
await row.waitFor()
expect(await row.getAttribute('data-status'), 'out', 'a new stock item has nothing on the book')
step('the owner adds an ingredient counted in grams and bought by the 500 g tin')

// ---- goods in: two tins at ₱250 ----
await owner.click(tid('stock-receive'))
await owner.locator(tid('receive-form')).waitFor()
await owner.fill(tid('receive-supplier'), 'E2E 市场')
await owner.selectOption(tid('receive-item'), { label: MATCHA })
await owner.fill(tid('receive-qty'), '2')
await owner.selectOption(tid('receive-unit'), { label: '罐' })
await owner.fill(tid('receive-price'), '250')
await owner.locator(tid('receive-total') + ':has-text("500")').waitFor()
await shot(owner, 'k02-receive')
await owner.click(tid('receive-post'))
const posted = owner.locator(tid('stock-notice') + ':has-text("已入库")')
await posted.waitFor()
const docNo = (await posted.innerText()).match(/RK[-\w]+/)?.[0]
ok(docNo, 'the notice names the goods-in note: ' + await posted.innerText())
let m = await book(MATCHA)
expect(m.level.qty, 1000 * M, 'two tins of 500 g are 1000 g on the book')
expect(m.level.amount, 50000, 'two tins at ₱250 are worth ₱500')
expect(m.level.avg_price, 50000, 'the average cost is ₱0.50 a gram (thousandths of a cent)')
await owner.locator(`${tid('stock-items')} tr[data-stock="${MATCHA}"][data-status=ok]`).waitFor()
ok((await row.locator(tid('stock-book')).innerText()).includes('1000 克'), 'the book shows 1000 g as 1000 克')

await owner.click('.ox-tabs button[data-tab=receive], button[data-tab=receive]')
await owner.waitForURL('**/merchant/stock/receive')
const doc = owner.locator(`${tid('stock-receipts')} tr[data-doc="${docNo}"]`)
await doc.click()
const lines = owner.locator(`${tid('stock-receipts')} tr.lines`)
await lines.waitFor()
const linesText = await lines.innerText()
ok(linesText.includes(MATCHA) && linesText.includes('2 罐') && linesText.includes('1000 克'), 'the note lists 2 tins = 1000 g: ' + linesText)
await shot(owner, 'k03-receipts')
step(`two tins are taken in at ₱250 (${docNo}): 1000 g on the book at ₱0.50 a gram, worth ₱500`)

// ---- a customer buys a large milk tea: the recipe takes 120 ml of milk ----
const cust = await open({ width: 390, height: 780 })
await cust.goto(BASE + '/account/login')
await cust.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
await cust.check(tid('login-agree'))
await cust.click(tid('login-send'))
await cust.waitForURL(u => u.pathname !== '/account/login')
const buy = (name, pick = {}) => cust.evaluate(async ([name, pick]) => {
  const call = (path, body) => fetch('/api/v1' + path, { method: 'POST', credentials: 'same-origin',
    headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json', 'Idempotency-Key': 'kc-' + Date.now() + Math.random() }, body: JSON.stringify(body) }).then(r => r.json())
  const store = await fetch('/api/v1/stores/makati').then(r => r.json())
  const item = store.categories.flatMap(c => c.items).find(i => i.name === name)
  const ids = []
  for (const g of item.groups || []) {
    const want = g.options.find(o => o.name === pick[g.name]) ?? (g.min_select > 0 ? (g.options.find(o => o.preset) ?? g.options[0]) : null)
    if (want) ids.push(want.id)
  }
  const q = await call('/stores/makati/quotes', { service_type: 'pickup', items: [{ item_id: item.id, qty: 1, option_ids: ids }] })
  if (!q.id) return { error: JSON.stringify(q) }
  const o = await call('/stores/makati/orders', { quote_id: q.id, customer_name: '库存测试' })
  return o.public_no ? { no: o.public_no } : { error: JSON.stringify(o) }
}, [name, pick])

const milkWas = (await book('鲜奶')).level.qty
const tea = await buy('珍珠奶茶', { '杯型': '大杯' })
ok(tea.no, 'ordering the milk tea: ' + tea.error)
expect((await book('鲜奶')).level.qty, milkWas - 120 * M, 'a large milk tea takes 120 ml of milk')
await owner.click('button[data-tab=moves]')
await owner.waitForURL('**/merchant/stock/moves')
await owner.selectOption(tid('moves-kind'), 'sale')
const sold = owner.locator(`${tid('stock-moves')} tr:has-text("${tea.no}"):has-text("鲜奶")`)
await sold.first().waitFor()
ok((await sold.first().locator(tid('move-qty')).innerText()).includes('-120 毫升'), 'the move takes 120 ml (毫升)')
await shot(owner, 'k04-moves')
step(`a customer buys a large milk tea (${tea.no}); its recipe takes 120 ml of milk, shown in the moves`)
// the moves opened by their address, reloaded, and by a link with the item
// (docs/MERCHANT_PERF_DESIGN.md SD1): not only by the tab
await owner.goto(BASE + '/merchant/stock/moves')
await sold.first().waitFor()
await owner.reload()
await sold.first().waitFor()
await owner.goto(`${BASE}/merchant/stock/moves?item=${(await book('鲜奶')).id}`)
await sold.first().waitFor()
expect(await owner.locator(`${tid('stock-moves')} tbody tr:not(:has-text("鲜奶"))`).count(), 0, 'the link shows the milk only')
step('库存流水 opened by its address, reloaded and by a link with the item has its moves')

// ---- by the piece: the bottled water sells out by itself ----
await owner.goto(BASE + '/merchant/menu')
const menu = (await api(owner, 'GET', `${base}/menu`)).body
const water = (menu.categories || []).flatMap(c => c.items).find(i => i.name === '瓶装水')
ok(water, 'the menu has the bottled water')
await owner.locator(tid('item-row-' + water.id)).locator('button.op', { hasText: '编辑' }).click()
await owner.locator(tid('item-form')).waitFor()
await owner.click(tid('item-tab-operations'))
await owner.locator(`${tid('item-stock-mode')} [data-mode=count][aria-checked=true]`).waitFor()
await owner.fill(tid('item-stock-have'), '1')
await shot(owner, 'k05-item-stock')
await owner.click(`${tid('item-form')} .sheet-foot button.primary`)
await owner.locator(tid('item-form')).waitFor({ state: 'detached' })
let tab = (await api(owner, 'GET', `${base}/items/${water.id}/stock`)).body
expect(tab.qty, 1 * M, 'one bottle left')

const w1 = await buy('瓶装水')
ok(w1.no, 'buying the last bottle: ' + w1.error)
const front = await cust.evaluate(async () => (await (await fetch('/api/v1/stores/makati')).json()).categories.flatMap(c => c.items).find(i => i.name === '瓶装水'))
ok(front.sold_out, 'the storefront shows the water sold out')
ok(!('out_why' in front) && !('stock_mode' in front), 'customers are not told why')
const w2 = await buy('瓶装水')
ok(!w2.no && /ITEM_UNAVAILABLE|SOLD_OUT|sold/i.test(w2.error), 'a second bottle is refused: ' + JSON.stringify(w2))

await owner.goto(BASE + '/merchant/stock')
const out = owner.locator(`${tid('stock-soldout')}:has-text("瓶装水")`)
await out.waitFor()
await shot(owner, 'k06-soldout')
step('the bottled water goes "by the piece" with one left; a customer buys it, it sells out by itself, a second is refused')

// ---- 仍然卖: at a table the owner sells the sold-out water anyway ----
const free = (await api(owner, 'GET', `${base}/tables`)).body.tables.filter(x => x.active && !x.session)
const T = free[free.length - 1]?.name
ok(T, 'a free table')
await owner.goto(BASE + '/merchant/order/dine')
await owner.locator(tid(`dd-table-${T}`)).click()
await owner.waitForSelector(tid('dd-open'))
await owner.click(tid('dd-guests-2'))
await owner.click(tid('dd-open-order'))
await owner.waitForSelector(tid('dd-round'))
const waterCat = (menu.categories || []).find(c => c.items.some(i => i.id === water.id))
await owner.click(tid(`dd-cat-${waterCat.id}`))
ok(/仍然卖/.test(await owner.locator(tid(`dd-dish-${water.id}`)).innerText()), 'the sold-out water offers 仍然卖')
await owner.click(tid(`dd-dish-${water.id}`)) // the question is answered yes
await owner.locator(tid('dd-forced')).waitFor()
await shot(owner, 'k07-force')
await owner.click(tid('dd-send'))
await owner.waitForSelector(tid('dd-toast'))
const sess = (await api(owner, 'GET', `${base}/tables`)).body.tables.find(x => x.name === T).session
const bill = (await api(owner, 'GET', `/merchant/table-sessions/${sess.id}`)).body
ok(bill.order.items.some(i => i.item_id === water.id), 'the table has the water')
const forced = (await api(owner, 'GET', `${base}/stock/moves?item=${(await overview()).items.find(x => x.for_item === water.id).id}&kind=sale`)).body.moves
  .find(x => x.order_no === bill.order.public_no)
ok(forced && forced.forced && forced.qty === -M, 'the move says it was sold anyway: ' + JSON.stringify(forced))
expect((await overview()).items.find(x => x.for_item === water.id).level.qty, -M, 'the water is one below zero')
const closed = await api(owner, 'POST', `/merchant/table-sessions/${sess.id}/close`,
  { expected_manifest_version: bill.order.manifest_version, amount_received: bill.order.totals.total })
expect(closed.status, 200, 'the table pays and closes: ' + JSON.stringify(closed.body))
step(`at table ${T} the owner sells the sold-out water anyway; the move is marked 仍然卖 and the book is −1`)

// ---- taking more in brings it back ----
const ov = await overview()
const piece = ov.items.find(x => x.for_item === water.id)
ok(piece, 'the water has its own stock item')
const back = await api(owner, 'POST', `${base}/stock/receipts`, { supplier_name: 'E2E 饮料批发', lines: [{ stock_item_id: piece.id, unit_qty: 499 * M, amount: 99800 }] })
expect(back.status, 200, 'taking the water in: ' + JSON.stringify(back.body))
await owner.goto(BASE + '/merchant/stock')
await owner.locator(`${tid('stock-items')} tr[data-stock="${piece.name}"][data-status=ok]`).waitFor()
ok(!(await owner.locator(`${tid('stock-soldout')}:has-text("瓶装水")`).count()), 'the water is no longer sold out')
const again = await cust.evaluate(async () => (await (await fetch('/api/v1/stores/makati')).json()).categories.flatMap(c => c.items).find(i => i.name === '瓶装水'))
ok(!again.sold_out, 'the storefront sells the water again')
step('the owner takes 499 bottles in and the water is back on the storefront')

// ---- every takeout order also takes a bag ----
await owner.goto(BASE + '/merchant/stock/settings')
await owner.locator(tid('stock-set-extras')).waitFor()
const bag = (await overview()).items.find(x => x.name === '外卖袋' && !x.for_item)
ok(bag, 'the demo store has bags')
await owner.click(tid('stock-extra-add'))
await owner.selectOption(`${tid('stock-extra')} >> nth=-1 >> ${tid('stock-extra-item')}`, String(bag.id))
await owner.fill(`${tid('stock-extra')} >> nth=-1 >> ${tid('stock-extra-qty')}`, '1')
await shot(owner, 'k08-extras')
await owner.click(tid('stock-set-save'))
await owner.locator(tid('stock-notice')).waitFor()
const set = (await api(owner, 'GET', `${base}/stock/settings`)).body
ok((set.takeout_extras || []).some(x => x.stock_item_id === bag.id && x.qty === M), 'saved: ' + JSON.stringify(set))
const bagsWas = (await book('外卖袋')).level.qty
const w3 = await buy('瓶装水')
ok(w3.no, 'buying a water to take away: ' + w3.error)
expect((await book('外卖袋')).level.qty, bagsWas - M, 'the pickup order takes one bag')
step(`every takeout order takes a bag, set on the settings page; order ${w3.no} took one`)
await api(owner, 'PUT', `${base}/stock/settings`, { ...set, takeout_extras: [] })

// ---- 扫条码: the water's case code is one case of 24 ----
await owner.goto(BASE + '/merchant/stock')
await owner.click(tid('stock-receive'))
await owner.locator(tid('receive-form')).waitFor()
const caseUnit = piece.units.find(u => u.barcode === '14800016644297')
ok(caseUnit && (piece.barcodes || []).includes('4800016644290'), 'the demo water has its codes: ' + JSON.stringify(piece))
for (let i = 0; i < 2; i++) {
  await owner.fill(tid('receive-scan'), '14800016644297')
  await owner.press(tid('receive-scan'), 'Enter')
}
await owner.locator(tid('receive-scan-note') + ':has-text("瓶装水")').waitFor()
const scannedLine = owner.locator(tid('receive-line')).first()
await owner.waitForFunction(([sel]) => document.querySelector(sel)?.value === '2', [`${tid('receive-line')} ${tid('receive-qty')}`])
expect(await scannedLine.locator(tid('receive-unit')).inputValue(), String(caseUnit.id), 'scanned in cases')
await scannedLine.locator(tid('receive-price')).fill('240')
await owner.fill(tid('receive-scan'), '0000000')
await owner.press(tid('receive-scan'), 'Enter')
await owner.locator(tid('receive-scan-note') + ':has-text("0000000")').waitFor()
const waterBook = (await overview()).items.find(x => x.id === piece.id).level.qty
await shot(owner, 'k09-scan')
await owner.click(tid('receive-post'))
await owner.locator(tid('stock-notice') + ':has-text("已入库")').waitFor()
expect((await overview()).items.find(x => x.id === piece.id).level.qty, waterBook + 48 * M, 'two cases are 48 bottles')
step('scanning the water\'s case code twice takes 2 cases (48 bottles) in; an unknown code says so')

// ---- the milk tea's own 用料 of a choice (个别商品单独改) ----
const milkTeaItem = (menu.categories || []).flatMap(c => c.items).find(i => i.name === '珍珠奶茶')
await owner.goto(BASE + '/merchant/menu')
await owner.locator(tid('item-row-' + milkTeaItem.id)).locator('button.op', { hasText: '编辑' }).click()
await owner.locator(tid('item-form')).waitFor()
await owner.click(tid('item-tab-operations'))
const pearlChoice = owner.locator(`${tid('item-stock-choices')} [data-choice="珍珠"]`)
await pearlChoice.waitFor()
await pearlChoice.locator(tid('item-stock-own')).click()
await pearlChoice.locator(tid('item-stock-own-qty')).first().fill('60')
await owner.locator(tid('item-stock-choices')).scrollIntoViewIfNeeded()
await owner.locator(tid('item-stock-choices')).screenshot({ path: `${SHOTS}/k10-own-choice.png` })
await owner.click(`${tid('item-form')} .sheet-foot button.primary`)
await owner.locator(tid('item-form')).waitFor({ state: 'detached' })
tab = (await api(owner, 'GET', `${base}/items/${milkTeaItem.id}/stock`)).body
const own = tab.choices.find(c => c.name === '珍珠')
ok(own.own && own.lines[0].qty === 60 * M && own.base[0].qty === 40 * M, 'the milk tea takes 60 g of pearls, the template 40 g: ' + JSON.stringify(own))
const pearlWas = (await book('生珍珠')).level.qty
const tea2 = await buy('珍珠奶茶', { '杯型': '中杯', '加料': '珍珠' })
ok(tea2.no, 'ordering the milk tea with pearls: ' + tea2.error)
// the recipe's own 40 g and the topping's 60 g: 100 g of cooked pearls are 45 g of raw ones
expect((await book('生珍珠')).level.qty, pearlWas - 45 * M, '100 g of cooked pearls are 45 g of raw pearls')
// back to the template's
await api(owner, 'PUT', `${base}/items/${milkTeaItem.id}/stock`, { mode: 'recipe', lines: tab.lines, choices: [{ id: own.id, own: false, lines: [] }] })
step(`the milk tea's own 珍珠 takes 60 g (the template 40 g); order ${tea2.no} took 45 g of raw pearls`)

// ---- Excel 期初: the template as it is, then a good sheet, undone ----
const path = require('node:path')
const { readFileSync } = require('node:fs')
await owner.goto(BASE + '/merchant/stock')
await owner.click(tid('stock-opening'))
await owner.locator(tid('opening-sheet')).waitFor()
const dlTpl = owner.waitForEvent('download')
await owner.click(tid('opening-template'))
const tplPath = `${SHOTS}/stock-opening-template.xlsx`
await (await dlTpl).saveAs(tplPath)
expect(readFileSync(tplPath).subarray(0, 2).toString(), 'PK', 'the template is an xlsx')
await owner.setInputFiles(tid('opening-file'), tplPath)
// the template's milk is the demo store's; its bottled water is sold by the piece
await owner.locator(`${tid('opening-rows')} tr[data-row="3"][data-result="error"]`).waitFor()
await owner.locator(`${tid('opening-rows')} tr[data-row="2"][data-result="exists"]`).waitFor()
ok((await owner.locator(tid('opening-why')).innerText()).includes('按件'), 'the water row says it is sold by the piece')
ok(await owner.locator(tid('opening-go')).isDisabled(), 'nothing is taken while a row is wrong')
await owner.locator(tid('opening-sheet')).screenshot({ path: `${SHOTS}/k11-opening-wrong.png` })
const SYRUP = 'E2E 期初糖浆'
const syrupWas = (await book(SYRUP))?.level?.qty ?? 0
const milkOpen = (await book('鲜奶')).level.qty
await owner.setInputFiles(tid('opening-file'), path.join(__dirname, 'fixtures/stock-opening.xlsx'))
await owner.locator(`${tid('opening-rows')} tr[data-row="3"][data-result="exists"]`).waitFor()
ok(await owner.locator(tid('opening-total')).innerText().then(x => x.includes('1,620')), 'the sheet is worth ₱480 + ₱1,140')
await shot(owner, 'k12-opening-read')
await owner.click(tid('opening-go'))
await owner.locator(tid('stock-notice') + ':has-text("QC-")').waitFor()
const qcNo = (await owner.locator(tid('stock-notice')).innerText()).match(/QC-\d+/)[0]
expect((await book(SYRUP)).level.qty, syrupWas + 3000 * M, 'four bottles of syrup are 3,000 ml')
expect((await book('鲜奶')).level.qty, milkOpen + 12000 * M, 'twelve boxes of milk are 12,000 ml')
await owner.goto(BASE + '/merchant/stock/receive')
const qcRow = owner.locator(`${tid('stock-openings')} [data-doc="${qcNo}"]`)
await qcRow.locator('[data-act=undo]').click()
await owner.locator(`${tid('stock-openings')} [data-doc="${qcNo}"][data-status="voided"]`).waitFor()
await shot(owner, 'k12-opening-undone')
expect((await book(SYRUP)).level.qty, syrupWas, 'undone: the syrup is back where it was')
expect((await book('鲜奶')).level.qty, milkOpen, 'undone: the milk is back where it was')
step(`Excel 期初: the template's wrong row stops it; the sheet made ${qcNo} (syrup 3,000 ml, milk 12,000 ml), undone as a whole`)

// ---- 每日清单挂库存 (§27.7): the cook's closing checklist counts the sheet
// and takes goods in; both tick themselves ----
const SHEET = `E2E 收档 ${tag}`
const CK = `E2E 收档清单 ${tag}`
const cookId = (await api(owner, 'GET', `${base}/staff`)).body.staff.find(x => x.username === 'kitchen1').id
const ckList = await api(owner, 'POST', `${base}/checklists`, { name: CK, icon: '📦', status: 'on', split: 'shared', days_kind: 'daily',
  start_anchor: 'fixed', start_at: '00:00', due_min: 1439, close_min: 0, grace_min: 10, branches: [1],
  targets: [{ kind: 'user', user_id: cookId }], items: [{ name: '盘贵的', method: 'count', count_sheet: SHEET }, { name: '收货', method: 'receive' }] })
expect(ckList.status, 200, 'the closing checklist: ' + JSON.stringify(ckList.body))
// the item of the checklist's open times, as the cook's phone has them
const ckMark = async (name) => {
  const day = (await api(cook, 'GET', '/work/checklists?branch=1')).body
  const out = []
  for (const r of day.runs.filter(x => x.name === CK && x.id && x.state !== 'missed')) {
    out.push(...(await api(cook, 'GET', `/work/checklist-runs/${r.id}`)).body.marks.filter(m => m.name === name))
  }
  return out
}

// ---- the workbench's 库存: the owner ticks the cook ----
await owner.goto(BASE + '/merchant/staff')
await owner.click('[data-staff=kitchen1] button.op')
await owner.click(tid('staff-stock-all'))
await owner.click(tid('staff-save'))
await owner.waitForSelector(tid('staff-notice'))
const cook = await open({ width: 390, height: 844 })
await login(cook, 'kitchen1', '?next=/work')
await cook.waitForURL('**/work**')
await cook.click(tid('tab-me'))
const card = cook.locator(tid('work-stock'))
await card.waitFor()
await card.locator(tid('work-stock-search')).fill('鲜奶')
const milkLine = card.locator('[data-stock="鲜奶"]')
await milkLine.waitFor()
ok(!/₱/.test(await card.innerText()), 'the workbench shows no costs')
await card.locator(tid('work-stock-receive')).click()
// orders waiting: 收货 asks which one first (docs/INVENTORY_FORM_DESIGN.md §12)
await cook.locator(`${tid('receive-form')}, ${tid('work-stock-choose')}`).first().waitFor()
if (await cook.locator(tid('work-stock-choose')).count()) await cook.click(`${tid('work-stock-choose')} [data-act=direct]`)
const rf = cook.locator(tid('receive-form'))
await rf.waitFor()
const milkBook = await book('鲜奶')
await rf.locator(tid('receive-item')).first().selectOption(String(milkBook.id))
await rf.locator(tid('receive-qty')).first().fill('2')
await rf.locator(tid('receive-price')).first().fill('95')
await shot(cook, 'k13-work-receive')
await rf.locator(tid('receive-post')).click()
await card.locator(tid('work-stock-notice') + ':has-text("已入库")').waitFor()
expect((await book('鲜奶')).level.qty, milkBook.level.qty + 2000 * M, 'two boxes taken in on the workbench')
await card.locator(tid('work-stock-search')).fill('鲜奶')
await card.scrollIntoViewIfNeeded()
await card.screenshot({ path: `${SHOTS}/k13-work-stock.png` })
const rkTick = (await ckMark('收货')).find(m => m.status === 'done')
ok(rkTick && /^RK-/.test(rkTick.text) && rkTick.stock.doc_no === rkTick.text, 'goods in ticked the checklist\'s 收货: ' + JSON.stringify(rkTick))
step(`the cook, ticked on the staff page, sees 库存 on the workbench (no costs) and took 2 boxes of milk in; ${rkTick.text} ticked 收货 on the closing checklist`)

// ---- 盘点 (§10): the owner sets a blind count sheet; the cook counts it on
// the phone without the book; the owner sees the differences, has the
// matcha counted again, and takes it ----
await owner.goto(BASE + '/merchant/stock/count')
await owner.click(tid('count-sheet-new'))
const sf = owner.locator(tid('count-sheet-form'))
await sf.locator(tid('count-sheet-name')).fill(SHEET)
await sf.locator('[data-stock="鲜奶"] input').check()
await sf.locator(`[data-stock="${MATCHA}"] input`).check()
ok(await sf.locator(tid('count-sheet-blind')).isChecked(), 'a count sheet is blind by default')
await sf.screenshot({ path: `${SHOTS}/k14-count-sheet.png` })
await sf.locator(tid('count-sheet-save')).click()
await owner.locator(`${tid('count-sheets')} [data-sheet="${SHEET}"]`).waitFor()

const milkNow = await book('鲜奶')
const matchaNow = await book(MATCHA)
expect(matchaNow.level.qty, 1000 * 1000, 'the matcha before counting')
// counted: 200 ml of milk short, in boxes and what is left; 200 g of matcha more
const box = [...milkNow.units].sort((a, b) => b.factor - a.factor)[0]
const milkCounted = milkNow.level.qty - 200 * M
const boxes = Math.floor(milkCounted / box.factor)
// the cook starts from the closing checklist: its item opens the sheet
await cook.goto(BASE + '/work')
await cook.click(tid('tab-checklist'))
await cook.locator(`[data-testid=work-checklist] [data-name="${CK}"]:not([data-state=missed])`).first().click()
await cook.locator('[data-mark="盘贵的"] [data-act=count]').click()
await cook.locator(`${tid('ck-stock-hint')}:has-text("${SHEET}")`).waitFor()
await shot(cook, 'k21-ck-count')
await cook.click(tid('ck-go-stock'))
const sheetLine = cook.locator(`${tid('work-stock')} [data-sheet="${SHEET}"]`)
const run = cook.locator(tid('count-run'))
await run.locator(tid('count-blind')).waitFor()
ok(await run.locator(tid('count-book')).count() === 0, 'a blind count shows no book')
const milkRow = run.locator('[data-stock="鲜奶"]')
await milkRow.locator(`input[data-unit="${box.name}"]`).fill(String(boxes))
await milkRow.locator('input[data-unit=base]').fill(String((milkCounted - boxes * box.factor) / M))
await milkRow.locator('input[data-unit=base]').press('Enter')
await run.locator('[data-stock="鲜奶"].on').waitFor()
const matchaRow = run.locator(`[data-stock="${MATCHA}"]`)
await matchaRow.locator('input[data-unit=base]').fill('1200')
await matchaRow.locator('input[data-unit=base]').press('Enter')
await run.locator(`[data-stock="${MATCHA}"].on`).waitFor()
await shot(cook, 'k15-count-run')
await run.locator(tid('count-submit')).click()
await cook.locator(`${tid('work-stock-notice')}:has-text("已交上")`).waitFor()
await cook.click(tid('tab-checklist'))
if (!(await cook.locator(tid('ck-back')).isVisible())) await cook.locator(`[data-testid=work-checklist] [data-name="${CK}"]:not([data-state=missed])`).first().click()
await cook.locator('[data-mark="盘贵的"][data-state=done]').waitFor()
const pdTick = (await ckMark('盘贵的')).find(m => m.status === 'done')
ok(pdTick && /^PD-/.test(pdTick.text), 'handing the count in ticked 盘贵的: ' + JSON.stringify(pdTick))
await shot(cook, 'k22-ck-ticked')
step(`the cook counted ${SHEET} blind on the phone from the closing checklist: milk ${boxes} ${box.name} + the rest, matcha 1200 g, and handed it in; ${pdTick.text} ticked the item`)

await owner.reload()
const docRow = owner.locator(`${tid('count-list')} tr[data-status=submitted]`).first()
await docRow.click()
const rv = owner.locator(tid('count-review'))
await rv.locator(`tr[data-stock="${MATCHA}"][data-over="1"]`).waitFor()
const countId = (await api(owner, 'GET', `${base}/stock/counts`)).body.counts.find(x => x.name === SHEET).id
let one = (await api(owner, 'GET', `${base}/stock/counts/${countId}`)).body
const lineOf = (name) => one.lines.find(x => x.name === name)
// the milk: 200 ml short of what there should have been (the book then and
// what orders not made yet held then)
expect(lineOf('鲜奶').diff, milkCounted - lineOf('鲜奶').book - lineOf('鲜奶').pending, 'the milk\'s difference')
expect(lineOf('鲜奶').book, milkNow.level.qty, 'the milk\'s book when written')
expect(lineOf(MATCHA).diff, 200 * M, 'the matcha: 200 g more')
expect(lineOf(MATCHA).pct, 200, 'the matcha: 20% of the book, past the 10% line')
expect(lineOf(MATCHA).amount, 10000, 'the matcha: 200 g at ₱0.50 is ₱100.00')
await shot(owner, 'k16-count-review')
// the matcha again, by the cook (the lines past the line come ticked)
await rv.locator('tr[data-stock="鲜奶"] input[type=checkbox]').uncheck()
await rv.locator(`tr[data-stock="${MATCHA}"] input[type=checkbox]`).check()
await rv.locator(tid('count-recount-who')).selectOption(String(cookId))
await rv.locator(tid('count-recount')).click()
await owner.locator(`${tid('stock-notice')}:has-text("复盘")`).waitFor()
await cook.goto(BASE + '/work')
await cook.click(tid('tab-me'))
await sheetLine.locator('[data-act=count]').click()
await run.locator(tid('count-recounting')).waitFor()
ok(await run.locator('[data-stock="鲜奶"]').count() === 0, 'only the matcha is counted again')
await matchaRow.locator('input[data-unit=base]').fill('1050')
await matchaRow.locator('input[data-unit=base]').press('Enter')
await run.locator(`[data-stock="${MATCHA}"].on`).waitFor()
await run.locator(tid('count-submit')).click()
await cook.locator(`${tid('work-stock-notice')}:has-text("已交上")`).waitFor()

await owner.reload()
await owner.locator(`${tid('count-list')} tr[data-status=submitted]`).first().click()
await rv.locator(`tr[data-stock="${MATCHA}"][data-over="0"]`).waitFor()
one = (await api(owner, 'GET', `${base}/stock/counts/${countId}`)).body
expect(lineOf(MATCHA).first_qty, 1200 * M, 'the first count is kept')
expect(lineOf(MATCHA).diff, 50 * M, 'counted again: 50 g more')
await rv.locator(tid('count-post')).click()
await owner.locator(`${tid('count-list')} tr[data-doc="${one.no}"][data-status=posted]`).waitFor()
expect((await book(MATCHA)).level.qty, 1050 * M, 'the matcha\'s book is what was counted')
expect((await book('鲜奶')).level.qty, milkCounted - lineOf('鲜奶').pending, 'the milk\'s book: counted, less what orders not made yet hold')
const mv = (await api(owner, 'GET', `${base}/stock/moves?kind=count_gain&item=${matchaNow.id}&before=0&limit=5`)).body.moves[0]
ok(mv && mv.qty === 50 * M && mv.doc_no === one.no, 'the matcha\'s 盘盈 move: ' + JSON.stringify(mv))
step(`${one.no}: the owner saw milk ${lineOf('鲜奶').diff / M} ml and matcha +200 g (20%, past the line), had the matcha counted again (+50 g) and took it`)
// ---- 损耗 (§11): the cook writes off spilled milk on the phone and it counts
// at once; the old matcha, over the store's ₱500 line, needs its photo and
// waits; the owner approves it, sees the week by reason and by stock item,
// writes off two large milk teas made wrong (taken apart by the recipe) and
// undoes the matcha ----
await cook.goto(BASE + '/work')
await cook.click(tid('tab-me'))
const milkBefore = await book('鲜奶')
await card.locator(tid('work-stock-waste')).click()
const wf = cook.locator(tid('waste-form'))
await wf.locator(tid('waste-item')).first().selectOption(String(milkBefore.id))
await wf.locator(tid('waste-qty')).first().fill('300')
await wf.locator('[data-reason=spilled]').click()
await wf.locator(tid('waste-note')).fill('摇杯时盖子没盖紧，洒了')
await wf.locator(tid('waste-cost')).waitFor()
ok(await wf.locator(tid('waste-total')).count() === 0, 'the workbench shows no cost of a write-off')
await shot(cook, 'k17-work-waste')
await wf.locator(tid('waste-post')).click()
await wf.locator(tid('waste-done')).waitFor()
await wf.locator(tid('waste-done-ok')).click()
await card.locator(`${tid('work-stock-notice')}:has-text("已报损")`).waitFor()
expect((await book('鲜奶')).level.qty, milkBefore.level.qty - 300 * M, 'the spilled milk is off the book at once')

const matchaOld = await book(MATCHA)
await card.locator(tid('work-stock-waste')).click()
await wf.locator(tid('waste-item')).first().selectOption(String(matchaOld.id))
await wf.locator(tid('waste-qty')).first().fill(String(matchaOld.level.qty / M))
await wf.locator('[data-reason=expired]').click()
await wf.locator(tid('waste-post')).click()
await wf.locator(`${tid('waste-error')}:has-text("拍照")`).waitFor()
const picture = await owner.screenshot({ type: 'jpeg', quality: 70, clip: { x: 0, y: 0, width: 640, height: 480 } })
await cook.setInputFiles(`${tid('waste-form')} ${tid('waste-photo-input')}`, { name: 'p.jpg', mimeType: 'image/jpeg', buffer: picture })
await wf.locator(tid('waste-photo')).waitFor()
await wf.locator(`${tid('waste-cost')}:has-text("经理批")`).waitFor()
await wf.locator(tid('waste-post')).click()
await wf.locator(`${tid('waste-done-head')}[data-status=waiting]`).waitFor()
await wf.locator(tid('waste-done-ok')).click()
await card.locator(`${tid('work-stock-notice')}:has-text("交给经理批")`).waitFor()
const waitLine = card.locator('[data-status=waiting]').first()
const wno = await waitLine.getAttribute('data-doc')
ok(/^BS-/.test(wno), 'a write-off is numbered BS-: ' + wno)
expect((await book(MATCHA)).level.qty, matchaOld.level.qty, 'waiting: the book is as it was')
step(`the cook wrote off 300 ml of spilled milk (counted at once) and ${wno}, the matcha with a photo, waiting for a manager`)

await owner.goto(BASE + '/merchant/stock/waste')
const panel = owner.locator(tid('waste-panel'))
const waitCard = panel.locator(`[data-wait="${wno}"]`)
await waitCard.locator('img.wph').waitFor()
ok((await waitCard.innerText()).includes('₱525'), 'the owner sees what it costs: 1,050 g at ₱0.50')
await shot(owner, 'k18-waste-wait')
await waitCard.locator('[data-act=approve]').click()
await panel.locator(`${tid('waste-notice')}:has-text("已批准")`).waitFor()
expect((await book(MATCHA)).level.qty, 0, 'approved: the matcha is off the book')
const report = (await api(owner, 'GET', `${base}/stock/waste-report`)).body
const matchaWaste = report.items.find(x => x.name === MATCHA)
ok(matchaWaste && matchaWaste.amount === 52500 && matchaWaste.qty === matchaOld.level.qty, 'the week by stock item: ' + JSON.stringify(matchaWaste))
ok(report.reasons.some(x => x.reason.code === 'expired' && x.amount >= 52500) && report.reasons.some(x => x.reason.code === 'spilled'), 'the week by reason')

// two large milk teas made wrong: the recipe's 240 ml of milk and the rest
const milkMid = (await book('鲜奶')).level.qty
await owner.click(tid('stock-waste-new'))
const of = owner.locator(tid('waste-form'))
await of.locator('[data-mode=item]').click()
await of.locator(tid('waste-product')).selectOption({ label: '珍珠奶茶' })
await of.locator('[data-choice="大杯"]').click()
await of.locator(tid('waste-portions')).fill('2')
await of.locator('[data-reason=botched]').click()
await of.locator(`${tid('waste-takes')}:has-text("鲜奶 240 毫升")`).waitFor()
await of.locator(tid('waste-total')).waitFor()
await of.screenshot({ path: `${SHOTS}/k19-waste-item.png` })
await of.locator(tid('waste-post')).click()
await owner.locator(`${tid('stock-notice')}:has-text("已报损")`).waitFor()
expect((await book('鲜奶')).level.qty, milkMid - 240 * M, 'two large milk teas made wrong take 240 ml of milk')
await panel.locator(`${tid('waste-items')} [data-stock="鲜奶"]`).waitFor()
await shot(owner, 'k20-waste-week')

// the matcha undone: back at what it went out at
await panel.locator(`${tid('waste-list')} tr[data-doc="${wno}"]`).click()
await panel.locator(`${tid('waste-list')} [data-act=undo]`).click()
await panel.locator(`${tid('waste-list')} tr[data-doc="${wno}"][data-status=voided]`).waitFor()
expect((await book(MATCHA)).level.qty, matchaOld.level.qty, 'undone: the matcha is back')
expect((await book(MATCHA)).level.amount, matchaOld.level.amount, 'undone: at what it went out at')
step(`the owner approved ${wno} (₱525), wrote off two large milk teas made wrong by the recipe, and undid ${wno}`)
await api(owner, 'PATCH', `${base}/staff/${cookId}`, { stock_acts: [] })
await api(owner, 'DELETE', `${base}/stock/count-sheets/${(await api(owner, 'GET', `${base}/stock/count-sheets`)).body.sheets.find(x => x.name === SHEET).id}`)
const ckGone = await api(owner, 'DELETE', `${base}/checklists/${ckList.body.id}`)
if (ckGone.status !== 204 && ckGone.status !== 200) await api(owner, 'POST', `${base}/checklists/${ckList.body.id}/status`, { on: false })

// leave the new ingredient out of later runs' way
await api(owner, 'DELETE', `${base}/stock/items/${m.id}`)

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('stock e2e passed')

})().catch(e => { console.error(e); process.exit(1) })
