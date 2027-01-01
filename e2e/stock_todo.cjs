// 库存待办, 我的 → 库存's four big buttons and 扫一扫, 半成品“该做了”
// (docs/INVENTORY_FORM_DESIGN.md §10, §12, Q12, Q14, the fifth batch, part
// two), in a real browser, with a merchant made through the platform's API.
// The owner makes 熟珍珠 kept in stock: its alert line starts at half a
// batch. 阿明 (packing, every stock tick) sees on his task page the order
// due today, 熟珍珠 to make and the count he started; one tap records a
// batch; written down below the line again, 已经够了 takes it off for today.
// The order's row opens it to take in under 我的; 我的 → 库存 has the four big
// buttons; 扫一扫 finds the milk by its barcode (查数量, 报损) and the order by
// its number. The owner's order shows its 收货码.
// Usage: BASE_URL=http://localhost:8080 node e2e/stock_todo.cjs   (needs seed data)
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
    'Idempotency-Key': 'kto-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }

const tag = String(Date.now()).slice(-5)
const OWNER = `e2etd${tag}`
const MING = `e2etdm${tag}`
const MILK = `鲜奶 ${tag}`
const PEARL = `熟珍珠 ${tag}`
const RAW = `生珍珠 ${tag}`
const SUGAR = `黑糖 ${tag}`
const SUP = `马尼拉乳业 ${tag}`
const CODE = `6900${tag}1`
const M = 1000 // quantities are in thousandths of the base unit
const today = new Date(Date.now() + 8 * 3600e3).toISOString().slice(0, 10) // Manila

// ---- the platform makes a merchant; the owner turns stock on ----
const admin = await open({ width: 1280, height: 800 })
await admin.goto(BASE + '/admin/login')
const first = must(await api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
must(await api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 库存待办 ${tag}`, branch_name: '总店', slug: `e2etd-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '老板' } }), 'the merchant')
await admin.context().close()
const bid = m.branch_id
const base = `/merchant/branches/${bid}`
const work = `/work/branches/${bid}`

const owner = await open({ width: 1440, height: 900 })
await login(owner, OWNER)
await owner.waitForURL(u => !u.pathname.startsWith('/login'))
await owner.evaluate(() => localStorage.setItem('kc.grid', 'cards'))
must(await api(owner, 'POST', `${base}/features/stock`, { on: true }), 'stock on'); must(await api(owner, 'PUT', `${base}/stock/settings`, { left_hint: 5 }), 'stock on: settings')
const milk = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: MILK, unit: 'ml', barcodes: [CODE] }), 'the milk')
const raw = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: RAW, unit: 'g' }), 'raw pearls')
const sugar = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: SUGAR, unit: 'g' }), 'sugar')
must(await api(owner, 'POST', `${base}/stock/receipts`, { supplier_name: 't', lines: [{ stock_item_id: milk.id, unit_qty: 5000 * M, amount: 50000 },
  { stock_item_id: raw.id, unit_qty: 5000 * M, amount: 60000 }, { stock_item_id: sugar.id, unit_qty: 2000 * M, amount: 20000 }] }), 'goods in')

// ---- 熟珍珠 kept in stock: the alert line starts at half a batch ----
await owner.goto(BASE + '/merchant/stock')
await owner.click(tid('stock-new'))
const form = owner.locator(tid('stock-item-form'))
await form.waitFor()
await form.locator('[data-class=semi]').click()
await owner.fill(tid('stock-item-name'), PEARL)
await owner.fill(tid('stock-item-unit'), 'g')
await form.locator(tid('stock-semi-stock')).check()
await form.locator(tid('stock-semi-unsure')).waitFor()
await owner.fill(tid('stock-semi-batch'), '2000')
for (const [name, qty] of [[RAW, '900'], [SUGAR, '120']]) {
  await owner.click(tid('stock-part-add'))
  await form.locator(tid('stock-part-item')).last().selectOption({ label: name })
  await form.locator(tid('stock-part-qty')).last().fill(qty)
}
await form.locator(tid('stock-item-alert-half')).waitFor()
expect(await form.locator(tid('stock-item-alert')).inputValue(), '1000', 'the alert line: half a batch')
await form.locator(tid('stock-semi')).scrollIntoViewIfNeeded()
await form.screenshot({ path: `${SHOTS}/kto01-semi-half.png` })
await owner.click(tid('stock-item-save'))
await owner.locator(tid('stock-notice') + ':has-text("已保存")').waitFor()
const pearl = must(await api(owner, 'GET', `${base}/stock`), 'the stock').items.find(x => x.name === PEARL)
ok(pearl && pearl.semi_mode === 'stock' && pearl.level?.alert_qty === 1000 * M, 'kept in stock, alerted below 1,000 g: ' + JSON.stringify(pearl))
step('the owner keeps 熟珍珠 in stock: a batch makes 2,000 g, the alert line came as 1,000 g')

// ---- 阿明 packs and may do everything with the stock; an order due today, a count ----
must(await api(owner, 'POST', `${base}/staff`, { username: MING, password: 'demo1234', display_name: '阿明', role: 'staff' }), '阿明')
const mingRow = must(await api(owner, 'GET', `${base}/staff`), 'the staff').staff.find(x => x.username === MING)
must(await api(owner, 'PATCH', `${base}/staff/${mingRow.id}`, { posts: [{ kind: 'packing' }], stock_acts: ['view', 'receive', 'waste', 'count', 'make'] }), '阿明 ticked')
const sup = must(await api(owner, 'POST', `${base}/stock/suppliers`, { name: SUP, terms: 'cash' }), 'the supplier')
const dh = must(await api(owner, 'POST', `${base}/stock/orders`, { supplier_id: sup.id, deliver_on: today,
  lines: [{ stock_item_id: milk.id, unit_qty: 2000 * M }] }), 'the order')
must(await api(owner, 'POST', `${base}/stock/orders/${dh.id}/send`, {}), 'sent')
const SHEET = `收档 ${tag}`
const sheet = must(await api(owner, 'POST', `${base}/stock/count-sheets`, { name: SHEET, item_ids: [milk.id] }), 'a count sheet')

const ming = await open({ width: 390, height: 844 })
await login(ming, MING, '?next=/work')
await ming.waitForURL('**/work**')
must(await api(ming, 'POST', `${work}/stock/counts`, { sheet_id: sheet.id }), 'a count started')
await ming.goto(BASE + '/work')
const todo = ming.locator(tid('stock-todo'))
await todo.waitFor()
const orderRow = todo.locator(`[data-kind=order][data-doc="${dh.no}"]`)
await orderRow.waitFor()
ok((await orderRow.innerText()).includes(SUP), 'the order row names the supplier')
const pearlRow = todo.locator(`[data-kind=make][data-stock="${PEARL}"]`)
expect(await pearlRow.getAttribute('data-why'), 'out', '熟珍珠: none made yet')
await todo.locator(`[data-kind=count][data-sheet="${SHEET}"]`).waitFor()
ok(Number(await ming.locator(`${tid('tab-tasks')} em`).innerText()) >= 3, 'the task tab counts the stock to do')
await shot(ming, 'kto02-todo')
step(`阿明's task page: ${dh.no} due today, 熟珍珠 to make, the count he started`)

// ---- one tap: a batch by the recipe ----
await pearlRow.locator('[data-act=made1]').click()
const made = todo.locator(`${tid('stock-todo-notice')}:has-text("SC-")`)
await made.waitFor()
ok((await made.innerText()).includes('+2000 克'), 'a batch: +2000 g: ' + await made.innerText())
await pearlRow.waitFor({ state: 'detached' })
const rawLeft = must(await api(owner, 'GET', `${base}/stock`), 'the stock').items.find(x => x.id === raw.id).level.qty
expect(rawLeft, 4100 * M, 'the batch took 900 g of raw pearls')
step('做好了，记 1 批: SC- made by the recipe (900 g of raw pearls out), 熟珍珠 off the list')

// ---- below the line again: 已经够了 for today ----
const reasons = must(await api(owner, 'GET', `${base}/stock/waste-reasons`), 'the reasons').reasons
must(await api(owner, 'POST', `${base}/stock/wastes`, { reason_id: reasons.find(r => !r.photo).id, lines: [{ stock_item_id: pearl.id, unit_qty: 1500 * M }] }), 'written off')
await ming.goto(BASE + '/work')
await todo.waitFor()
expect(await pearlRow.getAttribute('data-why'), 'low', '熟珍珠: below the line')
const why = await pearlRow.locator(tid('stock-todo-why')).innerText()
ok(why.includes('500 克') && why.includes('1000 克'), 'what is left and the line: ' + why)
await todo.screenshot({ path: `${SHOTS}/kto03-make-low.png` })
await pearlRow.locator('[data-act=enough]').click()
await todo.locator(`${tid('stock-todo-notice')}:has-text("今天不再提醒")`).waitFor()
await pearlRow.waitFor({ state: 'detached' })
expect(must(await api(ming, 'GET', `${work}/stock/todo`), 'the to-do').makes.length, 0, 'enough for today')
step('written off below the line, 熟珍珠 is back; 已经够了 takes it off for the rest of the day')

// ---- the order's row opens it under 我的 ----
await orderRow.locator('[data-act=receive]').click()
const rf = ming.locator(`${tid('receive-form')}[data-order="${dh.no}"]`)
await rf.waitFor()
ok((await rf.innerText()).includes(MILK), 'the order\'s milk')
await ming.locator('.sheet-mask:has([data-testid="receive-form"])').click({ position: { x: 5, y: 5 } }) // the mask around the form closes it
await rf.waitFor({ state: 'detached' })
step(`收货 on the row opens ${dh.no} under 我的 → 库存`)

// ---- 我的 → 库存: four big buttons ----
const card = ming.locator(tid('work-stock'))
await card.waitFor()
for (const b of ['receive', 'waste', 'count', 'make']) await card.locator(tid('work-stock-' + b)).waitFor()
ok(await card.locator(`${tid('work-stock-receive')}.hot`).count() === 1, '收货 stands out: an order waits')
ok((await card.locator(tid('work-stock-count')).innerText()).includes(SHEET), '盘点 says which count goes on')
await card.screenshot({ path: `${SHOTS}/kto04-big-buttons.png` })
await card.locator(tid('work-stock-receive')).click()
const choose = ming.locator(`${tid('work-stock-choose')}[data-what=receive]`)
await choose.locator(`[data-doc="${dh.no}"]`).waitFor()
await choose.locator('[data-act=direct]').click()
await ming.locator(`${tid('receive-form')}:not([data-order])`).waitFor()
await ming.locator(`${tid('receive-form')} button:text-is("取消")`).last().click()
step('我的 → 库存: 收货 (an order waiting: which one, or none), 报损, 盘点, 做了一批')

// ---- 扫一扫: the milk's barcode, the order's number ----
await card.locator(tid('work-stock-scan')).click()
const scan = ming.locator(tid('stock-scan'))
await scan.locator(tid('stock-scan-code')).fill(CODE)
await scan.locator(tid('stock-scan-go')).click()
const hit = scan.locator(`${tid('stock-scan-hit')}[data-stock="${MILK}"]`)
await hit.waitFor()
await hit.locator('[data-act=look]').click()
// 阿明's blind count of the milk is going on: no number until it is handed in (27.17)
ok((await hit.locator(tid('stock-scan-qty')).innerText()).includes('盘点中'), 'the milk: 盘点中, no number while counted blind')
await scan.screenshot({ path: `${SHOTS}/kto05-scan.png` })
await hit.locator('[data-act=waste]').click()
const wf = ming.locator(tid('waste-form'))
await wf.waitFor()
expect(await wf.locator(tid('waste-item')).first().inputValue(), String(milk.id), 'the write-off starts with the milk')
await wf.locator('button:text-is("取消")').last().click()
await card.locator(tid('work-stock-scan')).click()
await scan.locator(tid('stock-scan-code')).fill('nothing-' + tag)
await scan.locator(tid('stock-scan-go')).click()
await scan.locator(tid('stock-scan-error')).waitFor()
await scan.locator(tid('stock-scan-code')).fill(dh.no.toLowerCase())
await scan.locator(tid('stock-scan-go')).click()
await ming.locator(`${tid('receive-form')}[data-order="${dh.no}"]`).waitFor()
step(`扫一扫: the milk's barcode (查数量 盘点中 while counted blind, 报损 starts with it), an unknown code, ${dh.no} typed opens it to take in`)

// ---- the order's 收货码 in the back office ----
await owner.goto(BASE + '/merchant/stock/buy?v=orders')
await owner.locator(`${tid('order-list')} tr[data-doc="${dh.no}"]`).click()
const qr = owner.locator(`${tid('order-sheet')} ${tid('order-qr')}`)
await qr.waitFor()
ok((await qr.locator('img').getAttribute('src')).startsWith('data:image/png'), 'a code to print')
await qr.screenshot({ path: `${SHOTS}/kto06-order-qr.png` })
step(`${dh.no} shows its 收货码 to print on the order or the delivery note`)

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('stock_todo: all good')
})().catch(e => { console.error(e); process.exit(1) })
