// Review 5b80f72, batch 3 (stock quantities and cost), the pages (PR 下), in
// a real browser, at a merchant of its own:
//  - 商品管理, the quick 限量: "10个" is told so and the 5 left stay (F04-5:
//    it went out as null, "not limited any more"); "１０" is 10;
//  - 加工: a batch with 实际做出 0 is not taken (F05a-6: the server took 0 as
//    not written and booked the whole batch);
//  - the grid of a write-off on a computer: a row taken out with Ctrl+Delete,
//    then Esc, leaves the row that came up as it is (F05b-1: it got the
//    quantity of the row taken out); a sum that makes no number ("10x") stays
//    in its cell, marked, when the cell is left, and the page does not send
//    it (F05b-20: the cell showed 10 and 10 was sent); 25 rows pasted into a
//    write-off of 20 rows: 6 said to be left out (F05b-6: not a word);
//  - 收货入库 kept on this computer: the answer of the server lost, the page
//    read again, the draft taken up and sent again: one receipt, not two
//    (F05a-5: the draft came back with a new key);
//  - 阿明 counts on the workbench's keypad: a row written with no network is
//    kept on the phone and sent when it is back (F05a-1: it was shown as an
//    error and lost); a row changed on the keypad and handed in at once goes
//    as changed (F05a-2: it went as it was before); the count handed in, the
//    big 盘点 button says so and does not open it again (F03-30).
// Usage: BASE_URL=http://localhost:8080 node e2e/review_b3f.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
// what a prompt is answered with (the quick 限量)
let answer = null
// SOFT=1 goes on after a part fails and says which did (to show what the
// pages before the fix get wrong); without it the first failure stops the run
const SOFT = process.env.SOFT === '1'
const failed = []
let parts = 0
const part = async (name, fn) => {
  parts++
  try { await fn() } catch (e) {
    if (!SOFT) throw e
    failed.push(name)
    console.log(`✗ ${name}: ${String(e.message).split('\n')[0]}`)
  }
}

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  if (SOFT) page.setDefaultTimeout(8000)
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|ERR_INTERNET_DISCONNECTED|ERR_FAILED|ERR_CONNECTION/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.type() === 'prompt' && answer != null ? d.accept(answer) : d.accept())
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
    'Idempotency-Key': 'b3f-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const until = async (what, fn, ms = 10000) => {
  const end = Date.now() + ms
  for (;;) {
    const v = await fn()
    if (v) return v
    if (Date.now() > end) throw new Error('waited for ' + what)
    await new Promise(r => setTimeout(r, 250))
  }
}

const tag = String(Date.now()).slice(-5)
const OWNER = `e2eb3${tag}`
const MING = `e2eb3m${tag}`
const MILK = `鲜奶 ${tag}`
const TEA = `红茶叶 ${tag}`
const RAW = `生珍珠 ${tag}`
const PEARL = `熟珍珠 ${tag}`
const GOOD = `限量茶 ${tag}`
const SHEET = `审查三 ${tag}`
const SUP = `E2E 乳业 ${tag}`
const M = 1000 // quantities are in thousandths of the base unit

// ---- a merchant of its own; stock on; milk, tea, pearls to cook; a sheet; 阿明 counts ----
const admin = await open({ width: 1280, height: 800 })
await admin.goto(BASE + '/admin/login')
const first = must(await api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
must(await api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 审查三 ${tag}`, branch_name: '总店', slug: `e2eb3-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '老板' } }), 'the merchant')
await admin.context().close()
const bid = m.branch_id
const base = `/merchant/branches/${bid}`

const owner = await open({ width: 1440, height: 900 })
await login(owner, OWNER)
await owner.waitForURL(u => !u.pathname.startsWith('/login'))
await owner.evaluate(() => { localStorage.removeItem('kc.grid'); for (const k of Object.keys(localStorage)) if (k.startsWith('kc.draft.')) localStorage.removeItem(k) })
must(await api(owner, 'POST', `${base}/features/stock`, { on: true }), 'stock on'); must(await api(owner, 'PUT', `${base}/stock/settings`, { left_hint: 5, waste_approve: 0 }), 'stock on: settings')
const mingID = must(await api(owner, 'POST', `${base}/staff`, { username: MING, password: 'demo1234', display_name: '阿明', role: 'staff' }), '阿明').id
must(await api(owner, 'PATCH', `${base}/staff/${mingID}`, { stock_acts: ['view', 'count'] }), '阿明 counts')
const item = {}
for (const [name, unit] of [[MILK, 'ml'], [TEA, 'g'], [RAW, 'g']])
  item[name] = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name, unit, units: [] }), name).id
item[PEARL] = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'semi', name: PEARL, unit: 'g', semi_mode: 'stock',
  batch_qty: 2000 * M, parts: [{ stock_item_id: item[RAW], qty: 900 * M }] }), 'the cooked pearls').id
must(await api(owner, 'POST', `${base}/stock/receipts`, { supplier_name: 't', lines: [
  { stock_item_id: item[MILK], unit_qty: 3000 * M, amount: 28500 },
  { stock_item_id: item[TEA], unit_qty: 1000 * M, amount: 120000 },
  { stock_item_id: item[RAW], unit_qty: 1000 * M, amount: 12000 }] }), 'goods in')
const sup = must(await api(owner, 'POST', `${base}/stock/suppliers`, { name: SUP, terms: 'month', terms_days: 30 }), SUP).id
const sheet = must(await api(owner, 'POST', `${base}/stock/count-sheets`, { name: SHEET, item_ids: [item[MILK], item[TEA]], blind: false, auto_post: false }), 'the sheet')
const cat = must(await api(owner, 'POST', `${base}/categories`, { name: '茶' }), 'a category').id
const good = must(await api(owner, 'POST', `${base}/items`, { category_id: cat, name: GOOD, price: 4500, published: true,
  pickup_available: true, delivery_available: true }), GOOD).id
const levelOf = async (name) => must(await api(owner, 'GET', `${base}/stock`), 'the overview').items.find(x => x.id === item[name]).level
const leftOf = async () => {
  const menu = must(await api(owner, 'GET', `${base}/menu`), 'the menu')
  const all = (menu.items ?? menu.categories.flatMap(c => c.items ?? []))
  return all.find(x => x.id === good).left ?? null
}
step(`a merchant of its own: ${MILK} 3,000 ml, ${TEA} 1,000 g, ${RAW} 1,000 g for ${PEARL}; ${SHEET} counts the milk and the tea; ${GOOD} on the menu`)

// ---- 商品管理: the quick 限量 takes whole numbers only ----
await part('F04-5 quick limit', async () => {
await owner.goto(BASE + '/merchant/menu')
const limit = async (typed) => {
  answer = typed
  await owner.click(tid('item-more-' + good))
  await owner.locator(`${tid('item-menu')} button:has-text("设置限量库存")`).click()
}
const saved = () => owner.waitForResponse(r => r.url().endsWith(`/items/${good}`) && r.request().method() === 'PATCH')
await owner.locator(tid('item-row-' + good)).waitFor()
let patched = saved()
await limit('5')
await patched
expect(await until('5 left', leftOf), 5, '限量 5')
await limit('10个')
await owner.locator('.banner.bad:has-text("不是整数")').waitFor()
ok((await owner.locator('.banner.bad').innerText()).includes('10个'), 'what was typed is named')
await shot(owner, 'b3f01-limit')
await owner.waitForTimeout(500)
expect(await leftOf(), 5, '“10个” is not taken: the 5 left stay')
await limit('abc')
await owner.waitForTimeout(300)
expect(await leftOf(), 5, '“abc” is not taken')
patched = saved()
await limit('１０')
await patched
expect(await until('10 left', async () => (await leftOf()) === 10 && 10), 10, 'full-width digits are digits')
patched = saved()
await limit('')
await patched
expect(await until('not limited', async () => (await leftOf()) == null), true, 'blank clears the limit')
step('the quick 限量: 5 set; “10个” and “abc” told so, the 5 left staying; “１０” is 10; blank clears it')
})
answer = null

// ---- 加工: a batch that made nothing is not a batch ----
await part('F05a-6 a batch of 0', async () => {
await owner.goto(BASE + '/merchant/stock/make')
const panel = owner.locator(tid('make-panel'))
await panel.locator(`[data-semi="${PEARL}"] [data-act=make]`).click()
const mf = owner.locator(tid('make-form'))
await mf.waitFor()
await mf.locator(tid('make-out')).fill('0')
await mf.locator(tid('make-post')).click()
await mf.locator(`${tid('make-error')}:has-text("不能填 0")`).waitFor()
await shot(owner, 'b3f02-make')
await owner.waitForTimeout(400)
expect((await levelOf(PEARL))?.qty ?? 0, 0, 'no cooked pearls booked')
expect((await levelOf(RAW)).qty, 1000 * M, 'no raw pearls used')
step('加工 with 实际做出 0: told to write off what was used instead; nothing booked')
})

// ---- the grid of a write-off: Ctrl+Delete then Esc; a sum that makes no number; 25 rows pasted ----
const key = (k) => owner.keyboard.press(k)
const focused = (grid, r, c) => owner.waitForFunction(([g, r, c]) => document.activeElement?.getAttribute('data-testid') === c &&
  document.activeElement?.closest(`[data-testid="${g}"] tr`)?.getAttribute('data-row') === String(r), [grid, r, c])
const cellOf = (grid) => (r, c) => owner.locator(`${tid(grid)} tr[data-row="${r}"] ${tid(c)}`)
const reasons = must(await api(owner, 'GET', `${base}/stock/waste-reasons`), 'the reasons').reasons
const reason = reasons.find(r => !r.photo)
const ws = owner.locator(`${tid('waste-form')}[data-mode=grid]`)
const wc = cellOf('waste-grid')
const put = async (r, name, qty) => {
  await owner.keyboard.type(name)
  await owner.locator(`${tid('waste-grid')} ${tid('grid-hits')} li[data-item="${name}"]`).waitFor()
  await key('Enter')
  await focused('waste-grid', r, 'grid-qty')
  await owner.keyboard.type(qty)
  await key('Enter')
}
// a new write-off in the grid, nothing kept from the one before
const newWaste = async () => {
  await owner.goto(BASE + '/merchant/stock/waste')
  await owner.evaluate(() => { for (const k of Object.keys(localStorage)) if (k.startsWith('kc.draft.')) localStorage.removeItem(k) })
  await owner.click(tid('stock-waste-new'))
  await ws.waitFor()
  await wc(0, 'grid-item').click()
}
await part('F05b-1 Esc after a row is taken out', async () => {
await newWaste()
await put(0, MILK, '100')
await focused('waste-grid', 1, 'grid-item')
await put(1, TEA, '7')
await wc(0, 'grid-qty').click()
await focused('waste-grid', 0, 'grid-qty')
await key('Control+Delete')
await owner.waitForFunction(([g, name]) => document.querySelector(`[data-testid="${g}"] tr[data-row="0"] [data-testid="grid-item"]`)?.value === name, ['waste-grid', TEA])
await key('Escape')
await owner.waitForTimeout(200)
expect(await wc(0, 'grid-qty').inputValue(), '7', 'Esc after the row above was taken out: the tea keeps its 7')
expect(await wc(0, 'grid-item').inputValue(), TEA, 'and is still the tea')
step('the write-off grid: the milk row taken out with Ctrl+Delete, Esc leaves the tea at 7')
})

await part('F05b-20 a sum that makes no number', async () => {
await newWaste()
await put(0, TEA, '7')
await wc(0, 'grid-item').click()
await wc(0, 'grid-qty').click()
await focused('waste-grid', 0, 'grid-qty')
await owner.keyboard.type('10x')
await ws.locator(`[data-reason="${reason.code || reason.name}"]`).click()
expect(await wc(0, 'grid-qty').inputValue(), '10x', 'the sum that makes no number stays in the cell')
await owner.locator(`${tid('waste-grid')} tr[data-row="0"] td.bad`).waitFor()
let sent = 0
const count = (r) => { if (r.url().endsWith('/stock/wastes') && r.method() === 'POST') sent++ }
owner.on('request', count)
await owner.click(tid('waste-post'))
await focused('waste-grid', 0, 'grid-qty')
await owner.waitForTimeout(600)
owner.off('request', count)
expect(sent, 0, 'the page does not send with the sum still wrong')
await shot(owner, 'b3f03-sum')
await key('Escape')
await owner.waitForTimeout(200)
expect(await wc(0, 'grid-qty').inputValue(), '7', 'Esc: the 7 it had')
expect(await owner.locator(`${tid('waste-grid')} td.bad`).count(), 0, 'and no mark')
step('“10x” left in a cell: kept there and marked, 报损 not sent; Esc gives the 7 back')
})

await part('F05b-6 more rows pasted than fit', async () => {
await newWaste()
await put(0, TEA, '7')
const text = Array.from({ length: 25 }, (_, i) => `${i % 2 ? TEA : MILK}\t1`).join('\n')
await wc(1, 'grid-item').click()
await wc(1, 'grid-item').evaluate((el, text) => {
  const dt = new DataTransfer()
  dt.setData('text/plain', text)
  el.dispatchEvent(new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true }))
}, text)
const paste = owner.locator(tid('stock-paste'))
await paste.waitFor()
await paste.locator(tid('paste-in')).click()
await paste.waitFor({ state: 'detached' })
const over = owner.locator(`${tid('waste-error')}:has-text("放不下")`)
await over.waitFor()
ok((await over.innerText()).includes('最多 20 行') && (await over.innerText()).includes('有 6 行'), 'how many were left out: ' + await over.innerText())
expect(await owner.locator(`${tid('waste-grid')} tr[data-testid="grid-row"]`).count(), 20, 'the write-off is full at 20 rows')
await shot(owner, 'b3f04-paste')
step('25 rows pasted into a write-off with 1 row: 19 went in, 6 said to be left out')
})
await owner.goto(BASE + '/merchant/stock/receive')
await owner.evaluate(() => { for (const k of Object.keys(localStorage)) if (k.startsWith('kc.draft.')) localStorage.removeItem(k) })

// ---- 收货入库: sent, the answer lost, taken up again after a reload: one receipt ----
const receiptsOf = async () => must(await api(owner, 'GET', `${base}/stock/receipts`), 'the receipts').docs.filter(d => d.supplier_id === sup)
await part('F05a-5 a draft sent again', async () => {
await owner.goto(BASE + '/merchant/stock/receive')
await owner.locator(tid('receipts-panel')).waitFor()
await owner.click(tid('stock-receive'))
const rf = owner.locator(`${tid('receive-form')}[data-mode=grid]`)
await rf.waitFor()
const prices = owner.waitForResponse(r => r.url().includes('/stock/last-prices?supplier_id='))
await rf.locator(tid('receive-supplier-pick')).selectOption({ label: SUP })
await prices
const rc = cellOf('receive-grid')
await rc(0, 'grid-item').click()
await owner.keyboard.type(MILK)
await owner.locator(`${tid('receive-grid')} ${tid('grid-hits')} li[data-item="${MILK}"]`).waitFor()
await key('Enter')
await focused('receive-grid', 0, 'grid-qty')
await owner.keyboard.type('2000')
await key('Enter')
await owner.keyboard.type('0.1')
await rc(0, 'grid-qty').click()
const draft = await until('the draft kept', () => owner.evaluate(() => {
  const k = Object.keys(localStorage).find(k => k.startsWith('kc.draft.receive.'))
  return k ? JSON.parse(localStorage.getItem(k)) : null
}))
ok(typeof draft.idem === 'string' && draft.idem.length > 8, 'the draft is kept with its key: ' + JSON.stringify(Object.keys(draft)))
// the server takes it in; its answer never reaches the page
await owner.route('**/stock/receipts', async (route) => {
  if (route.request().method() !== 'POST') return route.continue()
  await route.fetch()
  await route.abort('connectionfailed')
})
await key('Control+Enter')
await rf.locator(tid('receive-error')).waitFor()
await owner.unroute('**/stock/receipts')
const once = await until('the receipt on the server', async () => { const d = await receiptsOf(); return d.length === 1 && d })
await owner.reload()
await owner.locator(tid('receipts-panel')).waitFor()
await owner.click(tid('stock-receive'))
await rf.waitFor()
await rf.locator(tid('grid-draft')).waitFor()
await rf.locator(tid('grid-draft-on')).click()
expect(await rc(0, 'grid-item').inputValue(), MILK, 'the draft taken up again')
await shot(owner, 'b3f05-draft')
const again = owner.waitForResponse(r => r.url().endsWith('/stock/receipts') && r.request().method() === 'POST')
await rc(0, 'grid-qty').click()
await key('Control+Enter')
const back = await (await again).json()
expect(back.no, once[0].no, 'the server gives back the receipt it has')
await rf.waitFor({ state: 'detached' })
expect((await receiptsOf()).length, 1, 'one receipt, not two')
expect((await levelOf(MILK)).qty, 5000 * M, 'the milk taken in once: 3,000 + 2,000 ml')
step(`收货入库 ${back.no}: the answer lost, the draft taken up after a reload and sent again with its key: still one receipt, 5,000 ml`)
})
await owner.unroute('**/stock/receipts').catch(() => {})

// ---- 阿明 counts on the workbench keypad: no network, a row changed and handed in at once, handed in ----
const ming = await open({ width: 390, height: 844 })
await login(ming, MING, '?next=/work')
await ming.waitForURL('**/work**')
await ming.goto(BASE + '/work')
await ming.locator(`${tid('work-stock')}, ${tid('tab-me')}`).first().waitFor()
if (await ming.locator(tid('tab-me')).count()) await ming.click(tid('tab-me'))
await ming.locator(`${tid('work-stock')} [data-sheet="${SHEET}"] [data-act=count]`).click()
const run = ming.locator(tid('count-run'))
const line = (name) => run.locator(`[data-stock="${name}"]`)
await line(MILK).waitFor()
const pad = run.locator(tid('count-pad'))
const keys = async (s) => { for (const k of s) await pad.locator(`[data-key="${k}"]`).click() }
const countID = must(await api(owner, 'GET', `${base}/stock/count-sheets`), 'the sheets').sheets.find(s => s.id === sheet.id).open.id
const getCount = async () => must(await api(owner, 'GET', `${base}/stock/counts/${countID}`), 'the count')
const qtyOf = (c, name) => c.lines.find(l => l.stock_item_id === item[name]).qty
await line(MILK).locator('input[data-unit=base]').click()
await keys('12')
await run.locator(tid('count-next')).click()
await until('the milk written', async () => qtyOf(await getCount(), MILK) === 12 * M)
// the tea with no network
await part('F05a-1 a row written with no network', async () => {
try {
await line(TEA).locator('input[data-unit=base]').click()
await ming.context().setOffline(true)
await keys('500')
await run.locator(tid('count-next')).click()
await run.locator(`${tid('count-note')}:has-text("没网")`).waitFor()
const queued = await ming.evaluate(() => Object.keys(localStorage).filter(k => k.startsWith('kc-count:')).map(k => localStorage.getItem(k)).join(''))
ok(queued.includes('"qty":500000'), 'the tea is kept on the phone: ' + queued)
expect(qtyOf(await getCount(), TEA), null, 'and not on the server yet')
await shot(ming, 'b3f06-offline')
} finally { await ming.context().setOffline(false) }
await ming.evaluate(() => window.dispatchEvent(new Event('online')))
await until('the tea sent once the network is back', async () => qtyOf(await getCount(), TEA) === 500 * M)
step('阿明 on the keypad: the milk 12; the tea 500 written with no network kept on the phone, sent when it was back')
})

// the milk changed on the keypad to 21, handed in at once
await part('F05a-2 the box in hand handed in', async () => {
await line(MILK).locator('input[data-unit=base]').click()
await pad.locator('[data-key=back]').click()
await pad.locator('[data-key=back]').click()
await keys('21')
expect(await line(MILK).locator('input[data-unit=base]').inputValue(), '21', 'the box says 21')
await run.locator(tid('count-submit')).click()
const handed = await until('handed in', async () => { const c = await getCount(); return c.status === 'submitted' && c })
expect(qtyOf(handed, MILK), 21 * M, 'handed in with the 21 in the box, not the 12 before it')
await run.waitFor({ state: 'detached' })
step('the milk changed to 21 on the keypad and handed in at once: 21 on the server')
})

// handed in: the big button does not open it again
await part('F03-30 a count handed in', async () => {
if (await run.count()) await run.locator(tid('count-back')).click().catch(() => {})
await ming.locator(`${tid('work-stock')} [data-sheet="${SHEET}"]:has-text("待确认")`).waitFor()
await ming.click(tid('work-stock-count'))
await ming.locator(`${tid('work-stock-notice')}:has-text("已经交上去了")`).waitFor()
expect(await ming.locator(tid('count-run')).count(), 0, 'the count handed in is not opened again')
await shot(ming, 'b3f07-handed')
step('the count handed in: the big 盘点 button says so and opens nothing')
})

if (SOFT) {
  console.log(`soft run: ${failed.length} of ${parts} parts failed${failed.length ? ': ' + failed.join('; ') : ''}`)
  await browser.close()
  process.exit(failed.length ? 1 : 0)
}
if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('review 5b80f72 batch 3 pages e2e passed')
})().catch(async (e) => { console.error(e); process.exit(1) })
