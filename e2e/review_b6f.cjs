// Review 5b80f72, batch 6 (the rest of stock and the head office), the pages
// (PR 下), in a real browser, at merchants of their own:
//  - a count of cola kept in 箱(12瓶): 2 boxes and 3 bottles stay 2 and 3
//    after the line is saved and after the count is opened again (F05a-14:
//    a unit name with digits and brackets did not read back, and the boxes
//    turned into 27 bottles);
//  - a count sheet 轮着盘 with the days box emptied: told to write 2 to 60,
//    nothing saved (F05a-20: '' went to the server and failed with a word
//    nobody could act on);
//  - 设置: 报损超过多少要批 typed and not saved, then a category added: what
//    was typed stays (F05b-14: the reload put the old number back);
//  - the stock item form: Enter from a scanner in a unit's barcode box does
//    not save and close the form (F05b-8); saving a stock item the store
//    marked 本店不用 keeps it so (F05b-9: it went back to used);
//  - a supplier's book: a photo taken for a payment, then 付款 pressed again:
//    the photo goes from the form with what is sent (F05b-2: it still
//    showed and was not sent);
//  - the head office's goods: one picked under one category, then the
//    header box under another: both picked; the header box again: the
//    first still picked (F06-6: the header box put the page in place of
//    what was picked).
// Usage: BASE_URL=http://localhost:8080 node e2e/review_b6f.cjs   (needs seed data, OTP_DEV_ECHO)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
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
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|ERR_FAILED|ERR_CONNECTION/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user) {
  await page.goto(BASE + '/login')
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().endsWith('/auth/login'))
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 5) break
    await page.waitForTimeout(7000)
  }
  await page.waitForURL(u => !u.pathname.endsWith('/login'))
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json',
    'Idempotency-Key': 'b6f-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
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
const OWNER = `e2eb6${tag}`
const BOSS = `e2eb6h${tag}`
const COLA = `可乐 ${tag}`
const SUGAR = `白糖 ${tag}`
const SHEET = `审查六 ${tag}`
const SUP = `E2E 饮料 ${tag}`
const BOX = '箱(12瓶)'
const M = 1000 // quantities are in thousandths of the base unit

// ---- a store of its own (stock on; cola in boxes of 12; sugar 本店不用; a sheet; a supplier),
// and a merchant of two stores with a head office ----
const admin = await open({ width: 1280, height: 800 })
await admin.goto(BASE + '/admin/login')
const first = must(await api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
must(await api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 审查六 ${tag}`, branch_name: '总店', slug: `e2eb6-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '老板' } }), 'the merchant')
const hm = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 审查六连锁 ${tag}`, branch_name: 'T3 店', slug: `e2eb6h-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: BOSS, password: 'demo1234', display_name: '林老板' } }), 'the chain')
must(await api(admin, 'POST', `/admin/merchants/${hm.merchant_id}/branches`, { name: 'Cebu 店', slug: `e2eb6c-${tag}`, timezone: 'Asia/Manila', currency: 'PHP' }), 'Cebu 店')
await admin.context().close()
const bid = m.branch_id
const base = `/merchant/branches/${bid}`

const owner = await open({ width: 1440, height: 900 })
await login(owner, OWNER)
await owner.evaluate(() => { for (const k of Object.keys(localStorage)) if (k.startsWith('kc.draft.')) localStorage.removeItem(k) })
must(await api(owner, 'POST', `${base}/features/stock`, { on: true }), 'stock on'); must(await api(owner, 'PUT', `${base}/stock/settings`, { left_hint: 5, waste_approve: 0 }), 'stock on: settings')
const cola = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'product', name: COLA, unit: 'pc',
  units: [{ name: BOX, factor: 12 * M, buy_default: true }] }), COLA).id
const sugar = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: SUGAR, unit: 'g', units: [], unused: true }), SUGAR).id
const overview = async () => must(await api(owner, 'GET', `${base}/stock`), 'the overview')
const levelOf = async (id) => (await overview()).items.find(x => x.id === id)?.level
if (!(await levelOf(sugar))?.unused) {
  // made first, then marked: 本店不用 is the store's
  const it = (await overview()).items.find(x => x.id === sugar)
  must(await api(owner, 'PUT', `${base}/stock/items/${sugar}`, { class: it.class, name: it.name, unit: it.unit, units: [], unused: true }), 'sugar not used here')
}
ok((await levelOf(sugar))?.unused, `${SUGAR} is 本店不用`)
const sheet = must(await api(owner, 'POST', `${base}/stock/count-sheets`, { name: SHEET, item_ids: [cola], blind: false, auto_post: false }), 'the sheet').id
const sup = must(await api(owner, 'POST', `${base}/stock/suppliers`, { name: SUP, terms: 'month', terms_days: 30 }), SUP).id
step(`a store of its own: ${COLA} in ${BOX}, ${SUGAR} 本店不用, ${SHEET} counts the cola, ${SUP}; a chain of two stores`)

// ---- a count in 箱(12瓶): the boxes read back ----
await part('F05a-14 a unit name with digits', async () => {
const phone = await open({ width: 820, height: 1000 })
await login(phone, OWNER)
await phone.evaluate(() => localStorage.setItem('kc.grid', 'cards'))
await phone.goto(BASE + '/merchant/stock/count')
await phone.locator(`[data-sheet="${SHEET}"] [data-act=start]`).click()
const run = phone.locator(tid('count-run'))
const line = run.locator(`[data-stock="${COLA}"]`)
await line.waitFor()
const saved = () => phone.waitForResponse(r => /\/stock\/counts\/\d+\/lines\//.test(r.url()) && r.request().method() === 'PUT')
let put = saved()
await line.locator(`input[data-unit="${BOX}"]`).fill('2')
await line.locator(`input[data-unit="${BOX}"]`).dispatchEvent('change')
await put
put = saved()
await line.locator('input[data-unit=base]').fill('3')
await line.locator('input[data-unit=base]').dispatchEvent('change')
const back = await (await put).json()
expect(back.lines.find(l => l.stock_item_id === cola).qty, 27 * M, 'the server has 27')
await phone.waitForTimeout(400)
expect(await line.locator(`input[data-unit="${BOX}"]`).inputValue(), '2', `2 in the ${BOX} box after saving`)
expect(await line.locator('input[data-unit=base]').inputValue(), '3', '3 in the bottles box after saving')
await shot(phone, 'b6f01-count')
// opened again from the list
await phone.goto(BASE + '/merchant/stock/count')
await phone.locator(`[data-sheet="${SHEET}"] [data-act=continue]`).click()
await line.waitFor()
expect(await line.locator(`input[data-unit="${BOX}"]`).inputValue(), '2', `2 in the ${BOX} box opened again`)
expect(await line.locator('input[data-unit=base]').inputValue(), '3', '3 in the bottles box opened again')
await phone.context().close()
step(`a count of 2 ${BOX} and 3 bottles: 2 and 3 in the boxes after saving and opened again (27 on the server)`)
})

// ---- a count sheet 轮着盘 with no days ----
await part('F05a-20 轮着盘 with the days emptied', async () => {
await owner.goto(BASE + '/merchant/stock/count')
await owner.click(tid('count-sheet-new'))
const f = owner.locator(tid('count-sheet-form'))
await f.locator(tid('count-sheet-name')).fill(`轮着 ${tag}`)
await f.locator(tid('count-sheet-full')).check()
await f.locator(tid('count-sheet-rotate')).check()
await f.locator(tid('count-sheet-rotate-days')).fill('')
await f.locator(tid('count-sheet-save')).click()
await f.locator(`${tid('count-sheet-error')}:has-text("2 到 60")`).waitFor()
await shot(owner, 'b6f02-rotate')
const sheets = must(await api(owner, 'GET', `${base}/stock/count-sheets`), 'the sheets')
ok(!(sheets.sheets ?? sheets).some(s => s.name === `轮着 ${tag}`), 'nothing saved')
await f.locator(tid('count-sheet-rotate-days')).fill('7')
await f.locator(tid('count-sheet-save')).click()
await owner.locator(`[data-sheet="轮着 ${tag}"] ${tid('count-sheet-rotating')}`).waitFor()
step('轮着盘 with the days emptied: told 2 to 60, nothing saved; 7 days saves')
})

// ---- 设置: what is typed stays while a category is added ----
await part('F05b-14 settings kept while a category is added', async () => {
await owner.goto(BASE + '/merchant/stock/settings')
const wa = owner.locator(tid('stock-set-waste-approve'))
await wa.fill('200')
const reloaded = owner.waitForResponse(r => r.url().endsWith(`${base}/stock`) && r.request().method() === 'GET')
await owner.locator(tid('stock-cat-new')).fill(`冻品 ${tag}`)
await owner.locator(tid('stock-cat-new')).press('Enter')
await reloaded
await owner.waitForTimeout(300)
expect(await wa.inputValue(), '200', 'the 200 typed stays after the category is added')
await owner.click(tid('stock-set-save'))
await until('saved', async () => (await overview()).settings.waste_approve === 20000)
step('报损要批 200 typed, a category added: 200 stays; saved as ₱200')
})

// ---- the stock item form: a scanner's Enter; 本店不用 kept ----
await part('F05b-8 a unit barcode scanned', async () => {
await owner.goto(BASE + '/merchant/stock')
await owner.locator(`${tid('stock-items')} tr[data-stock="${SUGAR}"] [data-act=edit]`).click()
const f = owner.locator(tid('stock-item-form'))
await f.waitFor()
await f.locator(tid('stock-unit-add')).click()
await f.locator(tid('stock-unit-name')).last().fill('袋')
await f.locator(tid('stock-unit-factor')).last().fill('1000')
await f.locator(tid('stock-unit-code')).last().fill('6901234567892')
await f.locator(tid('stock-unit-code')).last().press('Enter')
await owner.waitForTimeout(600)
ok(await f.isVisible(), 'the form stays open after the scanner’s Enter')
await shot(owner, 'b6f03-scan')
await f.locator(tid('stock-item-save')).click()
await f.waitFor({ state: 'detached' })
const it = (await overview()).items.find(x => x.id === sugar)
ok(it.units.some(u => u.name === '袋' && u.barcode === '6901234567892'), 'the bag and its barcode saved')
step('a barcode scanned into a unit’s box: the form stays open; saved with the bag')
})
await part('F05b-9 本店不用 kept', async () => {
await owner.goto(BASE + '/merchant/stock')
await owner.locator(`${tid('stock-items')} tr[data-stock="${SUGAR}"] [data-act=edit]`).click()
const f = owner.locator(tid('stock-item-form'))
await f.waitFor()
await f.locator(tid('stock-item-save')).click()
await f.waitFor({ state: 'detached' })
ok((await levelOf(sugar))?.unused, `${SUGAR} still 本店不用 after the form is saved`)
step(`${SUGAR} saved from the form: still 本店不用`)
})

// ---- a supplier's book: the photo goes with a new payment ----
await part('F05b-2 photos follow what is sent', async () => {
await owner.goto(BASE + '/merchant/stock/buy?v=suppliers')
await owner.locator(`${tid('supplier-row')}[data-supplier="${SUP}"] [data-act=book]`).click()
const book = owner.locator(tid('supplier-book'))
await book.waitFor()
await book.locator(tid('book-pay')).click()
const mf = book.locator(tid('money-form'))
await mf.locator(tid('stock-photo-input')).setInputFiles(await photo(owner, 'PAID 100'))
await mf.locator(tid('stock-photo')).first().waitFor()
// 付款 again: a new payment, nothing of the one before
await book.locator(tid('book-pay')).click()
await owner.waitForTimeout(300)
expect(await mf.locator(tid('stock-photo')).count(), 0, 'no photo shown for the new payment')
await mf.locator(tid('stock-photo-input')).setInputFiles(await photo(owner, 'PAID 200'))
await until('one photo', async () => (await mf.locator(tid('stock-photo')).count()) === 1)
await shot(owner, 'b6f04-book')
step('a supplier’s book: 付款 pressed again, the photo of the one before is gone; a new one shows')
})
await owner.context().close()

// ---- the head office's goods: picking under two categories ----
await part('F06-6 the header box keeps the picked', async () => {
const boss = await open({ width: 1440, height: 900 })
await login(boss, BOSS)
await boss.waitForURL('**/login/pick**')
await boss.click(tid('pick-hq'))
await boss.waitForURL(u => u.pathname === '/hq')
const mid = hm.merchant_id
const catA = must(await api(boss, 'POST', `/hq/${mid}/item-categories`, { name: '招牌' }), '招牌').id
const catB = must(await api(boss, 'POST', `/hq/${mid}/item-categories`, { name: '饮品' }), '饮品').id
const good = async (cat, code, name, price) => must(await api(boss, 'POST', `/hq/${mid}/items`, { category_id: cat, code, name, price,
  pickup_available: true, delivery_available: true, scope: { all: true } }), name).id
const a1 = await good(catA, 'A1', '牛肉饭', 18000)
await good(catA, 'A2', '鸡肉饭', 16000)
await good(catB, 'B1', '奶茶', 9000)
await boss.goto(BASE + '/hq/items')
const list = boss.locator(tid('hq-item-list'))
await boss.locator(`${tid('hq-cats')} [data-cat="${catA}"]`).click()
await list.locator(`tr[data-item="${a1}"] td.ck input`).check()
await boss.locator(`${tid('hq-cats')} [data-cat="${catB}"]`).click()
await list.locator('thead th.ck input').check()
const picked = () => boss.locator(`${tid('hq-pickbar')} b`).innerText()
await until('2 picked', async () => /\b2\b/.test(await picked()))
await shot(boss, 'b6f05-hqpick')
await list.locator('thead th.ck input').uncheck()
await until('1 picked', async () => /\b1\b/.test(await picked()))
await boss.locator(`${tid('hq-cats')} [data-cat="${catA}"]`).click()
ok(await list.locator(`tr[data-item="${a1}"] td.ck input`).isChecked(), '牛肉饭 still picked')
await boss.context().close()
step('总部商品: 牛肉饭 picked under 招牌, the header box under 饮品: 2 picked; unticked: 牛肉饭 still picked')
})

if (SOFT) {
  console.log(`soft run: ${failed.length} of ${parts} parts failed${failed.length ? ': ' + failed.join('; ') : ''}`)
  await browser.close()
  process.exit(failed.length ? 1 : 0)
}
if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('review 5b80f72 batch 6 pages e2e passed')
})().catch(async (e) => { console.error(e); process.exit(1) })
