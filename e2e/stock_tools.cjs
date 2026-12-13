// Inventory, fifth batch second half (docs/INVENTORY_DESIGN.md §9.3, §6, §19),
// in a real browser.
// 供应商票据识别: the platform keeps reading supplier notes on, 20 a store a
// day (a note read into a receipt: e2e/stock_notes.cjs).
// 配方 Excel: a sheet with wrong rows takes nothing; the store's recipes
// downloaded and taken back change nothing.
// 库存起步模板: the platform writes a set for pet groomers (a packing unit of
// 2,000 g, a prepared item of 1,000 g from 800 g of dog food, a reason
// with a photo), kept in thousandths; a kind of store in another set is not
// offered; the set is deleted again.
// Usage: BASE_URL=http://localhost:8080 node e2e/stock_tools.cjs   (needs seed data, MENU_VISION_MODEL=stub)
const { chromium } = require('playwright')
const { mkdirSync, readFileSync } = require('node:fs')
const path = require('node:path')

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
async function login(page, user) {
  const admin = /^admin/.test(user)
  await page.goto(BASE + (admin ? '/admin/login' : '/login'))
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => /\/auth\/(admin\/)?login$/.test(r.url()))
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 5) break
    await page.waitForTimeout(7000)
  }
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
const api = (page, session, method, path, body) => page.evaluate(async ([session, method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'X-Session': session, 'Content-Type': 'application/json',
    'Idempotency-Key': 'kt-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [session, method, path, body])
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }
const must = (r, what) => { ok(r.status < 300, `${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }

const tag = String(Date.now()).slice(-5)
const SET = `E2E 宠物店 ${tag}`
const base = '/merchant/branches/1'
const M = 1000 // quantities are in thousandths of the base unit

try {
  // ---- the platform: the page, reading supplier notes on ----
  const admin = await open({ width: 1440, height: 900 })
  await login(admin, 'admin')
  // a set an earlier run left behind
  for (const s of must(await api(admin, 'admin', 'GET', '/admin/stock-templates'), 'the sets').sets) {
    if (s.name.startsWith('E2E ')) must(await api(admin, 'admin', 'DELETE', `/admin/stock-templates/${s.id}`), 'an old set')
  }
  await admin.goto(BASE + '/admin/stock-templates')
  await admin.locator(tid('stt-page')).waitFor()
  await admin.locator('[data-set="奶茶店"] [data-type="tea"]').waitFor()
  await admin.locator('[data-set="超市"] [data-type="mart"]').waitFor()
  ok(await admin.locator(tid('stt-noline')).count() === 0, 'the picture model is set up (MENU_VISION_MODEL=stub)')
  if (!(await admin.locator(tid('stt-invoice-on')).isChecked())) await admin.locator(tid('stt-invoice-on')).check()
  await admin.locator(tid('stt-invoice-day')).fill('20')
  await admin.click(tid('stt-invoice-save'))
  await admin.locator(tid('stt-done')).waitFor()
  const plat = must(await api(admin, 'admin', 'GET', '/admin/stock-templates'), 'the page').platform
  ok(plat.invoice_on && plat.note_day === 20 && plat.line, 'reading supplier notes is on: ' + JSON.stringify(plat))
  await shot(admin, 'kt01-admin-templates')
  step('the platform keeps reading supplier notes on, 20 a store a day')

  // a supplier's note read into a receipt: e2e/stock_notes.cjs
  const owner = await open({ width: 1440, height: 900 })
  await login(owner, 'owner1')

  // ---- 配方 Excel ----
  await owner.goto(BASE + '/merchant/stock')
  await owner.click(tid('stock-recipes'))
  const sheet = owner.locator(tid('recipe-sheet'))
  await sheet.waitFor()
  const dl = owner.waitForEvent('download')
  await owner.click(tid('recipe-download'))
  const mine = `${SHOTS}/stock-recipes.xlsx`
  await (await dl).saveAs(mine)
  expect(readFileSync(mine).subarray(0, 2).toString(), 'PK', 'the recipes are an xlsx')
  await owner.setInputFiles(tid('recipe-file'), path.join(__dirname, 'fixtures/stock-recipes-wrong.xlsx'))
  await sheet.locator(`${tid('recipe-rows')} tr[data-row="2"][data-result="error"]`).waitFor()
  await sheet.locator(`${tid('recipe-rows')} tr[data-row="3"][data-result="error"]`).waitFor()
  ok((await sheet.locator(tid('recipe-why')).first().innerText()).includes('没有这个编号或名称的商品'), 'a row of no item says so')
  ok(await sheet.locator(tid('recipe-go')).isDisabled(), 'nothing is taken while a row is wrong')
  await sheet.screenshot({ path: `${SHOTS}/kt04-recipes-wrong.png` })
  await owner.setInputFiles(tid('recipe-file'), mine)
  await sheet.locator(tid('recipe-counts')).waitFor()
  ok(await sheet.locator(`${tid('recipe-rows')} tr[data-result="error"]`).count() === 0, 'the store’s own recipes read back with no wrong row')
  const counts = await sheet.locator(tid('recipe-counts')).innerText()
  ok(!/^0 件/.test(counts), 'the demo store has recipes: ' + counts)
  await sheet.screenshot({ path: `${SHOTS}/kt05-recipes-read.png` })
  await owner.click(tid('recipe-go'))
  await owner.locator(`${tid('stock-notice')}:has-text("件商品的配方")`).waitFor()
  // taken: the same sheet downloaded again reads the same
  await owner.click(tid('stock-recipes'))
  await sheet.waitFor()
  const dl2 = owner.waitForEvent('download')
  await owner.click(tid('recipe-download'))
  const after = `${SHOTS}/stock-recipes-after.xlsx`
  await (await dl2).saveAs(after)
  await owner.setInputFiles(tid('recipe-file'), after)
  await sheet.locator(tid('recipe-counts')).waitFor()
  expect(await sheet.locator(tid('recipe-counts')).innerText(), counts, 'the recipes taken back are as they were')
  await owner.locator('button:has-text("取消")').last().click()
  step(`配方 Excel: a sheet with wrong rows takes nothing; the store’s recipes went out and back unchanged (${counts})`)

  // ---- 库存起步模板: a set for pet groomers ----
  await admin.goto(BASE + '/admin/stock-templates')
  await admin.click(tid('stt-new'))
  const f = admin.locator(tid('stt-form'))
  await f.waitFor()
  await f.locator(tid('stt-name')).fill(SET)
  ok(await f.locator('button[data-type="tea"]').isDisabled(), 'a kind of store in another set is not offered')
  await f.locator('button[data-type="pet"]').click()
  await f.locator(tid('stt-add-cat')).click()
  const cat = f.locator(`${tid('stt-cats')} tbody tr`).first()
  await cat.locator('input').nth(0).fill('food')
  await cat.locator('input').nth(1).fill('宠物食品')
  await cat.locator('input').nth(2).fill('Pet food')
  await f.locator(tid('stt-add-item')).click()
  await f.locator(tid('stt-add-item')).click()
  const [kib, mix] = [f.locator('.item').nth(0), f.locator('.item').nth(1)]
  await kib.locator('[data-f=key]').fill('kibble')
  await kib.locator('[data-f=zh]').fill('狗粮')
  await kib.locator('[data-f=en]').fill('Dog food')
  await kib.locator('[data-f=cat]').selectOption('food')
  await kib.locator('[data-act=add-pack]').click()
  const pack = kib.locator('.pack').first()
  await pack.locator('input').nth(0).fill('袋')
  await pack.locator('input').nth(1).fill('bag')
  await pack.locator('input').nth(2).fill('2000')
  await mix.locator('[data-f=key]').fill('mix')
  await mix.locator('[data-f=zh]').fill('拌饭')
  await mix.locator('[data-f=en]').fill('Mixed meal')
  await mix.locator('[data-f=class]').selectOption('semi')
  await mix.locator('[data-f=batch]').fill('1000')
  await mix.locator('button:has-text("用料")').click()
  const part = mix.locator('.pack').last()
  await part.locator('select').selectOption('kibble')
  await part.locator('input').fill('800')
  await f.locator(tid('stt-add-reason')).click()
  const reason = f.locator(`${tid('stt-reasons')} tbody tr`).first()
  await reason.locator('input').nth(0).fill('包装破损')
  await reason.locator('input').nth(1).fill('Torn bag')
  await reason.locator('input').nth(2).check()
  await shot(admin, 'kt06-admin-set')
  await f.locator(tid('stt-save')).click()
  await admin.locator(`${tid('stt-done')}:has-text("${SET}")`).waitFor()
  await admin.locator(`[data-set="${SET}"] [data-type="pet"]`).waitFor()
  const set = must(await api(admin, 'admin', 'GET', '/admin/stock-templates'), 'the sets').sets.find(s => s.name === SET)
  expect(JSON.stringify(set.types), '["pet"]', 'for pet groomers')
  expect(set.items[0].packs[0].factor, 2000 * M, 'a bag is 2,000 g, kept in thousandths')
  expect(set.items[1].batch, 1000 * M, 'one batch makes 1,000 g')
  expect(set.items[1].parts[0].qty, 800 * M, 'from 800 g of dog food')
  ok(set.reasons[0].photo && set.reasons[0].wasted, 'the reason needs a photo and is waste')
  const taken = await api(admin, 'admin', 'PUT', `/admin/stock-templates/${set.id}`, { ...set, types: ['pet', 'tea'] })
  expect(taken.status, 409, 'a kind of store in another set')
  expect(taken.body?.error?.code, 'STARTER_TYPE_TAKEN', 'says so')
  await admin.locator(`[data-set="${SET}"] [data-act=delete]`).click()
  await admin.locator(`${tid('stt-done')}:has-text("已删除")`).waitFor()
  ok(await admin.locator(`[data-set="${SET}"]`).count() === 0, 'the set is gone')
  step(`库存起步模板: ${SET} kept a 2,000 g bag, a 1,000 g batch of 800 g, a reason with a photo; deleted`)

  // ---- the merchant's stores on its detail page: stock on ----
  await admin.goto(BASE + '/admin/merchants/1')
  const cell = admin.locator('[data-branch] [data-col="stock"][data-on="1"]').first()
  await cell.waitFor()
  ok((await cell.innerText()).includes('种库存品'), 'the store with stock on says how many stock items')
  step('the merchant’s detail page: stock on, and its stock items')

  // the platform's switch as it starts, for the other runs
  must(await api(admin, 'admin', 'PUT', '/admin/stock-platform', { invoice_on: true, note_day: 30 }), 'reading as it starts')
} catch (e) {
  console.error('FAILED:', e.message)
  for (const x of errors) console.error(x)
  await browser.close()
  process.exit(1)
}
if (errors.length) {
  console.error('page errors:'); for (const x of errors) console.error(x)
  await browser.close()
  process.exit(1)
}
await browser.close()
console.log('stock_tools ok')
})()
