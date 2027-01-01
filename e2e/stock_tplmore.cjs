// 存成模板？ and 复制到别的店 (docs/INVENTORY_FORM_DESIGN.md §13.4, §13.7,
// the third batch, part two a), in a real browser, with a merchant of two
// stores made through the platform's API. 总店 orders the same from 何记
// three times: 库存 → 模板 asks “存成模板？” on top; 存成模板 opens the
// editor filled in from the latest (taro up to its usual level, straws the
// same number), kept as it is, and it is not asked again. Three write-offs
// of the same: 不用, and not asked again after a reload. The order's
// template copied to BGC 店, which keeps no usual level of taro: blank there,
// said so; copied again: BGC 店 has one by that name.
// Usage: BASE_URL=http://localhost:8080 node e2e/stock_tplmore.cjs   (needs seed data)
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
    'Idempotency-Key': 'ktm-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }

const tag = String(Date.now()).slice(-5)
const OWNER = `e2etm${tag}`
const TARO = `E2E 芋圆粉 ${tag}`
const STRAW = `E2E 吸管 ${tag}`
const HE = `E2E 何记 ${tag}`
const M = 1000 // quantities are in thousandths of the base unit

// ---- the platform makes a merchant with two stores ----
const admin = await open({ width: 1280, height: 800 })
await admin.goto(BASE + '/admin/login')
const first = must(await api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
must(await api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 模板复制 ${tag}`, branch_name: '总店', slug: `e2etm-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '老板' } }), 'the merchant')
const hqID = m.branch_id
const bgcID = must(await api(admin, 'POST', `/admin/merchants/${m.merchant_id}/branches`, { name: 'BGC 店', slug: `e2etm-bgc-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP' }), 'BGC 店').id
await admin.context().close()
const base = `/merchant/branches/${hqID}`
const bgcBase = `/merchant/branches/${bgcID}`

const owner = await open({ width: 1440, height: 900 })
await owner.goto(BASE + '/login')
await owner.fill('input[autocomplete=username]', OWNER)
await owner.fill('input[type=password]', 'demo1234')
await owner.click('button.primary')
await owner.waitForURL('**/login/pick**')
await owner.click(`${tid('pick-row')}[data-branch="${hqID}"]`)
await owner.waitForURL(u => !u.pathname.startsWith('/login'))
await owner.evaluate(() => { localStorage.setItem('kc.grid', '1'); for (const k of Object.keys(localStorage)) if (k.startsWith('kc.draft.') || k.startsWith('kc.tpl.no.')) localStorage.removeItem(k) })
for (const b of [base, bgcBase]) { must(await api(owner, 'POST', `${b}/features/stock`, { on: true }), 'stock on'); must(await api(owner, 'PUT', `${b}/stock/settings`, { left_hint: 5 }), 'stock on: settings') }

// ---- taro by the bag (总店 keeps 5, BGC 店 none), straws by the pack; three orders to 何记 of both ----
const taro = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: TARO, unit: 'g', par_qty: 5000 * M,
  units: [{ name: '袋', factor: 1000 * M, buy_default: true }] }), 'the taro')
const bag = taro.units[0].id
const straw = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: STRAW, unit: '包' }), 'the straws')
const he = must(await api(owner, 'POST', `${base}/stock/suppliers`, { name: HE, terms: 'cash',
  items: [{ stock_item_id: taro.id, unit_id: bag, main: true }, { stock_item_id: straw.id, main: true }] }), '何记').id
for (let i = 0; i < 3; i++) {
  must(await api(owner, 'POST', `${base}/stock/orders`, { supplier_id: he, lines: [{ stock_item_id: taro.id, unit_id: bag, unit_qty: 4 * M, price: 10000 },
    { stock_item_id: straw.id, unit_qty: 2 * M, price: 500 }] }), `order ${i + 1}`)
}
// three write-offs of the same, spilled
must(await api(owner, 'POST', `${base}/stock/receipts`, { supplier_id: he, lines: [{ stock_item_id: taro.id, unit_id: bag, unit_qty: 2 * M, price: 10000 },
  { stock_item_id: straw.id, unit_qty: 5 * M, price: 500 }] }), 'goods in')
const spilled = must(await api(owner, 'GET', `${base}/stock/waste-reasons`), 'the reasons').reasons.find(r => r.code === 'spilled')
for (let i = 0; i < 3; i++) {
  must(await api(owner, 'POST', `${base}/stock/wastes`, { reason_id: spilled.id, lines: [{ stock_item_id: taro.id, unit_qty: 100 * M },
    { stock_item_id: straw.id, unit_qty: 1 * M }] }), `write-off ${i + 1}`)
}
step(`总店 ordered ${TARO} and ${STRAW} from ${HE} three times, wrote off both three times; BGC 店 keeps no usual level`)

// ---- 库存 → 模板 asks ----
await owner.goto(BASE + '/merchant/stock/templates')
await owner.locator(tid('tpl-panel')).waitFor()
const sgOrder = owner.locator(`${tid('tpl-suggest')}[data-kind=order]`)
const sgWaste = owner.locator(`${tid('tpl-suggest')}[data-kind=waste]`)
await sgOrder.waitFor()
await sgWaste.waitFor()
const said = await sgOrder.innerText()
ok(said.includes('存成模板？') && said.includes(HE) && said.includes('3 张') && said.includes(TARO) && said.includes(STRAW), `the order asked: ${said}`)
await shot(owner, 'ktm01-suggest')
step(`库存 → 模板 asks: 订货 · ${HE}, 3 much the same in 4 weeks; 报损 · 洒了 too`)

// 存成模板: the editor filled in from the latest
await sgOrder.locator(tid('tpl-suggest-save')).click()
const ed = owner.locator(`${tid('tpl-editor')}[data-mode=grid]`)
await ed.waitFor()
const cell = (r, c) => owner.locator(`${tid('tpl-grid')} tr[data-row="${r}"] ${tid(c)}`)
expect(await ed.locator(tid('tpl-name')).inputValue(), `${HE} · 订货`, 'named for the supplier')
expect(await ed.locator(`${tid('tpl-supplier')} option:checked`).innerText(), HE, 'the supplier')
expect(await cell(0, 'grid-how').inputValue(), '补到标准量', 'taro up to its usual level')
expect(await cell(0, 'grid-today').innerText(), '4 袋', '5,000 − 1,700 g: 4 bags today')
expect(await cell(1, 'grid-how').inputValue(), '固定数', 'straws the same number')
expect(await cell(1, 'grid-qty').inputValue(), '2', '2 packs')
await shot(owner, 'ktm02-seeded')
const made = owner.waitForResponse(r => r.url().endsWith('/stock/templates') && r.request().method() === 'POST')
await cell(1, 'grid-qty').click()
await owner.keyboard.press('Control+Enter')
const tpl = await (await made).json()
await ed.waitFor({ state: 'detached' })
expect(tpl.lines.map(l => `${l.stock_item_id}:${l.how}:${l.unit_qty}`).join(','), `${taro.id}:par:null,${straw.id}:fixed:${2 * M}`, 'kept as filled in')
await owner.locator(`${tid('tpl-row')}[data-name="${tpl.name}"]`).waitFor()
await sgOrder.waitFor({ state: 'detached' })
step(`存成模板: "${tpl.name}" kept (taro up to the usual level, 2 packs of straws); not asked again`)

// 不用: not asked again, after a reload too
await sgWaste.locator(tid('tpl-suggest-no')).click()
await sgWaste.waitFor({ state: 'detached' })
expect(await owner.locator(tid('tpl-notice')).innerText(), '好的，这一组不再提', 'said')
await owner.reload()
await owner.locator(tid('tpl-panel')).waitFor()
await owner.locator(`${tid('tpl-row')}[data-name="${tpl.name}"]`).waitFor()
expect(await owner.locator(tid('tpl-suggest')).count(), 0, 'nothing asked after a reload')
step('不用 on the write-offs: not asked again, after a reload too')

// ---- 复制到别的店 ----
await owner.locator(`${tid('tpl-row')}[data-name="${tpl.name}"] ${tid('tpl-copy')}`).click()
const sheet = owner.locator(tid('tpl-copy-sheet'))
await sheet.waitFor()
await sheet.locator(tid('tpl-copy-go')).click()
expect(await sheet.locator(tid('tpl-copy-error')).innerText(), '选要复制到的店', 'a store first')
await sheet.locator(`${tid('tpl-copy-store')}[data-name="BGC 店"] input`).check()
await shot(owner, 'ktm03-copy')
await sheet.locator(tid('tpl-copy-go')).click()
await sheet.waitFor({ state: 'detached' })
expect(await owner.locator(tid('tpl-notice')).innerText(), '已复制到 BGC 店，其中 1 行那家店没设标准量，改成空着', 'copied, taro blank there')
await shot(owner, 'ktm04-copied')
const there = must(await api(owner, 'GET', `${bgcBase}/stock/templates`), 'BGC 店’s templates').templates
expect(there.length, 1, 'one at BGC 店')
expect(there[0].name, tpl.name, 'the same name')
expect(there[0].supplier_id, he, 'the same supplier')
expect(there[0].lines.map(l => `${l.stock_item_id}:${l.how}:${l.unit_qty}`).join(','), `${taro.id}:blank:null,${straw.id}:fixed:${2 * M}`, 'taro blank, straws 2 packs')
step('复制到别的店: BGC 店 has it, taro blank there (no usual level), straws 2 packs')

// again: BGC 店 has one by that name
await owner.locator(`${tid('tpl-row')}[data-name="${tpl.name}"] ${tid('tpl-copy')}`).click()
await sheet.waitFor()
await sheet.locator(`${tid('tpl-copy-store')}[data-name="BGC 店"] input`).check()
await sheet.locator(tid('tpl-copy-go')).click()
await sheet.waitFor({ state: 'detached' })
expect(await owner.locator(tid('tpl-notice')).innerText(), 'BGC 店 没复制：已经有同名的模板', 'not copied twice')
expect(must(await api(owner, 'GET', `${bgcBase}/stock/templates`), 'BGC 店’s templates').templates.length, 1, 'still one at BGC 店')
step('copied again: BGC 店 has one by that name, left as it is')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('stock template suggestions and copies e2e passed')

})().catch(e => { console.error(e); process.exit(1) })
