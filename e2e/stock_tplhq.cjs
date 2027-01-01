// 总部模板 (docs/INVENTORY_FORM_DESIGN.md §13.7, the third batch, part two
// b), in a real browser, with a merchant of three stores made through the
// platform's API. The boss, on 总店's 库存 → 模板, makes a goods-in template
// “for the head office”, for the group 马尼拉区 (BGC 店): taro up to each
// store's own level, 2 packs of straws. It is listed at 总店 as not for it.
// BGC 店's manager sees it marked 总部, cannot change it, uses it on goods in
// (taro up to BGC 店's 5 bags); the boss changes it and BGC 店 opens the new
// one; the manager makes a copy (复制一份), BGC 店's own from then on.
// Ortigas 店, not of the group, has none.
// Usage: BASE_URL=http://localhost:8080 node e2e/stock_tplhq.cjs   (needs seed data)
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
    'Idempotency-Key': 'kth-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }

const tag = String(Date.now()).slice(-5)
const OWNER = `e2eth${tag}`
const MGR = `e2ethm${tag}`
const TARO = `E2E 芋圆粉 ${tag}`
const STRAW = `E2E 吸管 ${tag}`
const GROUP = `E2E 马尼拉区 ${tag}`
const NAME = `菜市场早上 ${tag}`
const M = 1000 // quantities are in thousandths of the base unit

// ---- the platform makes a merchant with three stores ----
const admin = await open({ width: 1280, height: 800 })
await admin.goto(BASE + '/admin/login')
const first = must(await api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
must(await api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 总部模板 ${tag}`, branch_name: '总店', slug: `e2eth-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '老板' } }), 'the merchant')
const hqID = m.branch_id
const bgcID = must(await api(admin, 'POST', `/admin/merchants/${m.merchant_id}/branches`, { name: 'BGC 店', slug: `e2eth-bgc-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP' }), 'BGC 店').id
const ortID = must(await api(admin, 'POST', `/admin/merchants/${m.merchant_id}/branches`, { name: 'Ortigas 店', slug: `e2eth-ort-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP' }), 'Ortigas 店').id
await admin.context().close()
const base = `/merchant/branches/${hqID}`
const bgcBase = `/merchant/branches/${bgcID}`
const ortBase = `/merchant/branches/${ortID}`

const owner = await open({ width: 1440, height: 900 })
await owner.goto(BASE + '/login')
await owner.fill('input[autocomplete=username]', OWNER)
await owner.fill('input[type=password]', 'demo1234')
await owner.click('button.primary')
await owner.waitForURL('**/login/pick**')
await owner.click(`${tid('pick-row')}[data-branch="${hqID}"]`)
await owner.waitForURL(u => !u.pathname.startsWith('/login'))
await owner.evaluate(() => { localStorage.setItem('kc.grid', '1'); for (const k of Object.keys(localStorage)) if (k.startsWith('kc.draft.')) localStorage.removeItem(k) })
for (const b of [base, bgcBase, ortBase]) { must(await api(owner, 'POST', `${b}/features/stock`, { on: true }), 'stock on'); must(await api(owner, 'PUT', `${b}/stock/settings`, { left_hint: 5 }), 'stock on: settings') }
must(await api(owner, 'POST', `/hq/${m.merchant_id}/groups`, { name: GROUP, kind: 'area', branches: [bgcID] }), 'the group')
// taro by the bag, BGC 店 keeping 5 (总店 none); straws by the pack
const taro = must(await api(owner, 'POST', `${bgcBase}/stock/items`, { class: 'raw', name: TARO, unit: 'g', code: `T${tag}`, par_qty: 5000 * M,
  units: [{ name: '袋', factor: 1000 * M, buy_default: true }] }), 'the taro')
const straw = must(await api(owner, 'POST', `${base}/stock/items`, { class: 'raw', name: STRAW, unit: '包', code: `S${tag}` }), 'the straws')
must(await api(owner, 'POST', `${bgcBase}/staff`, { username: MGR, password: 'demo1234', display_name: 'BGC 经理', role: 'manager' }), 'BGC 店’s manager')
step(`three stores; ${GROUP} is BGC 店; ${TARO} kept at 5 bags at BGC 店 only; BGC 店 has a manager`)

// ---- the boss makes a head office template for 马尼拉区 ----
const cell = (page, grid) => (r, c) => page.locator(`${tid(grid)} tr[data-row="${r}"] ${tid(c)}`)
async function typeItem(page, grid, r, code, name) {
  await cell(page, grid)(r, 'grid-item').click()
  await page.keyboard.type(code)
  await page.locator(`${tid(grid)} ${tid('grid-hits')} li[data-item="${name}"]`).waitFor()
  await page.keyboard.press('Enter')
}
await owner.goto(BASE + '/merchant/stock/templates')
await owner.locator(tid('tpl-panel')).waitFor()
await owner.click(tid('tpl-new'))
const ed = owner.locator(`${tid('tpl-editor')}[data-mode=grid]`)
await ed.waitFor()
await ed.locator(tid('tpl-kind')).selectOption('receive')
await ed.locator(tid('tpl-name')).fill(NAME)
await ed.locator(tid('tpl-for')).selectOption({ label: '总部模板（几家店一起用）' })
await ed.locator(tid('tpl-scope-all')).uncheck()
await ed.locator(`${tid('tpl-scope-group')}[data-name="${GROUP}"] input`).check()
await ed.locator(tid('tpl-supplier-name')).fill('菜市场')
const ec = cell(owner, 'tpl-grid')
await typeItem(owner, 'tpl-grid', 0, `t${tag}`, TARO)
await ec(0, 'grid-how').selectOption({ label: '补到标准量' })
await ed.locator(tid('tpl-add')).click()
await typeItem(owner, 'tpl-grid', 1, `s${tag}`, STRAW)
await ec(1, 'grid-how').selectOption({ label: '固定数' })
await ec(1, 'grid-qty').click()
await owner.keyboard.type('2')
expect(await ed.locator(`${tid('grid-watch-item')}:has-text("还没设标准量")`).count(), 0, 'no usual level at 总店 is no fault for the head office')
await shot(owner, 'kth01-editor')
const made = owner.waitForResponse(r => r.url().endsWith('/stock/templates') && r.request().method() === 'POST')
await owner.keyboard.press('Control+Enter')
const tpl = await (await made).json()
await ed.waitFor({ state: 'detached' })
ok(tpl.hq && !tpl.here && tpl.scope && !tpl.scope.all, `the head office's: ${JSON.stringify(tpl)}`)
expect(tpl.lines.map(l => `${l.stock_item_id}:${l.how}:${l.unit_qty}`).join(','), `${taro.id}:par:null,${straw.id}:fixed:${2 * M}`, 'its rows')
const row = owner.locator(`${tid('tpl-row')}[data-name="${NAME}"]`)
await row.waitFor()
await row.locator(tid('tpl-hq')).waitFor()
expect(await row.locator(tid('tpl-scope')).innerText(), `${GROUP} · 不用于本店`, 'for 马尼拉区, not 总店')
await shot(owner, 'kth02-list')
step(`the boss's "${NAME}" for ${GROUP}: taro up to each store's own level, 2 packs; listed at 总店 as not for it`)

// ---- BGC 店's manager: marked 总部, used as it is ----
const mgr = await open({ width: 1440, height: 900 })
await mgr.goto(BASE + '/login')
await mgr.fill('input[autocomplete=username]', MGR)
await mgr.fill('input[type=password]', 'demo1234')
await mgr.click('button.primary')
await mgr.waitForURL('**/merchant/**')
await mgr.evaluate(() => { localStorage.setItem('kc.grid', '1'); for (const k of Object.keys(localStorage)) if (k.startsWith('kc.draft.')) localStorage.removeItem(k) })
await mgr.goto(BASE + '/merchant/stock/templates')
await mgr.locator(tid('tpl-panel')).waitFor()
const mrow = mgr.locator(`${tid('tpl-row')}[data-name="${NAME}"]`)
await mrow.locator(tid('tpl-hq')).waitFor()
expect(await mrow.locator(tid('tpl-edit')).count(), 0, 'not changed by the store')
await mrow.locator(tid('tpl-own')).waitFor()
await shot(mgr, 'kth03-store')
await mgr.goto(BASE + '/merchant/stock/receive')
await mgr.locator(tid('receipts-panel')).waitFor()
await mgr.click(tid('stock-receive'))
const rc = mgr.locator(`${tid('receive-form')}[data-mode=grid]`)
await rc.waitFor()
const use = rc.locator(`${tid('tpl-use')}[data-name="${NAME}"]`)
await use.locator(tid('tpl-use-hq')).waitFor()
await use.click()
const rcell = cell(mgr, 'receive-grid')
await rcell(0, 'grid-item').waitFor()
await mgr.waitForFunction(([t]) => [...document.querySelectorAll('[data-testid="receive-grid"] [data-testid="grid-item"]')].some(e => e.value === t), [STRAW])
const rows = await mgr.locator(`${tid('receive-grid')} tbody tr[data-row]`).evaluateAll(trs => trs.map(tr =>
  [tr.querySelector('[data-testid="grid-item"]')?.value ?? '', tr.querySelector('[data-testid="grid-qty"]')?.value ?? '']).filter(x => x[0]))
expect(JSON.stringify(rows), JSON.stringify([[TARO, '5'], [STRAW, '2']]), 'taro up to BGC 店’s 5 bags, 2 packs')
await shot(mgr, 'kth04-use')
await rc.locator(tid('receive-close')).click()
step('BGC 店: marked 总部, no 编辑 but 复制一份; on goods in it fills taro up to BGC 店’s 5 bags and 2 packs')

// ---- the boss changes it: BGC 店 opens the new one ----
must(await api(owner, 'PUT', `${base}/stock/templates/${tpl.id}`, { name: NAME, supplier_name: '菜市场',
  lines: [{ stock_item_id: taro.id, how: 'par' }, { stock_item_id: straw.id, how: 'fixed', unit_qty: 3 * M }] }), 'changed')
const fill = must(await api(mgr, 'GET', `${bgcBase}/stock/templates/${tpl.id}/fill`), 'BGC 店’s fill')
expect(fill.lines.find(l => l.stock_item_id === straw.id).unit_qty, 3 * M, '3 packs now')
// Ortigas 店 is not of 马尼拉区
expect(must(await api(owner, 'GET', `${ortBase}/stock/templates`), 'Ortigas 店’s').templates.length, 0, 'none at Ortigas 店')
step('the boss changed it to 3 packs: BGC 店 opens 3; Ortigas 店 has none')

// ---- 复制一份: BGC 店's own from now on ----
await mgr.goto(BASE + '/merchant/stock/templates')
await mrow.locator(tid('tpl-own')).click()
expect(await mgr.locator(tid('tpl-notice')).innerText(), '复制好了，本店以后用自己这份，可以改', 'copied')
await mrow.locator(tid('tpl-edit')).waitFor()
expect(await mrow.locator(tid('tpl-hq')).count(), 0, 'its own now')
await shot(mgr, 'kth05-own')
const own = must(await api(mgr, 'GET', `${bgcBase}/stock/templates?kind=receive`), 'BGC 店’s').templates
expect(own.length, 1, 'one there: its own in the head office’s place')
ok(!own[0].hq && own[0].id !== tpl.id && own[0].lines[1].unit_qty === 3 * M, `BGC 店’s own: ${JSON.stringify(own[0])}`)
step('复制一份: BGC 店 has its own (3 packs) in the head office’s place, and can change it')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('stock head office templates e2e passed')

})().catch(e => { console.error(e); process.exit(1) })
