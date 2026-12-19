// The dine-in desk: one extra more than once (九层塔 ×3), as on the delivery
// desk (docs/PRICING_CHECK.md S73). A waiter taps 加九层塔 three times and 加蒜
// once on 盐酥鸡, sends the round, the kitchen makes it and the table pays in
// cash, so the table is free again for the next script.
//
// Usage: BASE_URL=http://localhost:8080 node e2e/dineextras.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []

async function open(viewport, touch = true) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2, hasTouch: touch, ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => { errors.push(`dialog: ${d.message()}`); d.dismiss() })
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const tid = (id) => `[data-testid="${id}"]`
async function login(page, user, next = '/login') {
  await page.goto(BASE + next)
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, credentials: 'same-origin', headers: { 'X-Requested-With': 'waimai-web', 'X-Session': 'staff', 'Content-Type': 'application/json' }, body: body ? JSON.stringify(body) : undefined })
  const j = await r.json(); if (!r.ok) throw new Error(path + ': ' + JSON.stringify(j)); return j
}, [method, path, body])
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const expectText = async (loc, re, what) => { const s = await loc.innerText(); if (!re.test(s)) throw new Error(`${what}: "${s}" does not match ${re}`) }

const pad = await open({ width: 1180, height: 820 })
await login(pad, 'cashier1')
const menu = await api(pad, 'GET', '/merchant/branches/1/menu')
const chicken = menu.categories.flatMap(c => c.items).find(i => i.name === '盐酥鸡')
expect(chicken, 'seed: 盐酥鸡')
const extras = chicken.groups.find(g => g.name === '加料')
expect(extras && extras.max_select === 2 && !extras.qty, 'seed: 盐酥鸡 has its own 加料 group, at most two kinds, no portions by the template')
const price = (name) => extras.options.find(o => o.name === name).price_delta

await pad.goto(BASE + '/merchant/order/dine')
await pad.waitForSelector(tid('dine-desk'))
const free = (await api(pad, 'GET', '/merchant/branches/1/tables')).tables.filter(x => x.active && !x.session)
expect(free.length, 'needs a free table; reseed the database')
const table = free[free.length - 1].name
await pad.click(tid(`dd-table-${table}`))
await pad.click(tid('dd-guests-2'))
await pad.click(tid('dd-open-order'))
await pad.waitForSelector(tid('dd-round'))
await pad.locator(`[data-testid^="dd-cat-"]:has-text("炸物")`).click()
await pad.click(tid(`dd-dish-${chicken.id}`))
const sheet = pad.locator(tid('dd-sheet'))
await sheet.waitFor()
await sheet.locator(`${tid('dd-opt')}:has-text("微辣")`).click()
const basil = sheet.locator(`${tid('dd-opt')}:has-text("加九层塔")`)
await expectText(sheet, /再点一下加一份/, 'the extras say a second tap adds one more')
await basil.click()
await basil.click()
await basil.click()
await expectText(basil, /×\s*3/, 'three taps: 加九层塔 ×3')
await sheet.locator(tid('dd-opt-less')).first().click()
await expectText(basil, /×\s*2/, '− takes one off')
await basil.click()
await expectText(basil, /×\s*3/, 'back to three')
await sheet.locator(`${tid('dd-opt')}:has-text("加蒜")`).click()
// one portion: 169 + 3 × 10 + 5 = 204, as S73
const unit = chicken.price + 3 * price('加九层塔') + price('加蒜')
await expectText(pad.locator(tid('dd-sheet-add')), new RegExp(String(unit / 100)), 'the sheet adds one portion at 204')
// what is chosen shows at the top, under the item's name, as the round's line writes it (ItemRows)
const sum = sheet.locator(tid('dd-sheet-sum'))
await expectText(sum, /辣度[\s\S]*微辣/, 'the top says 辣度 微辣')
await expectText(sum, /加九层塔\s*×\s*3[\s\S]*₱\s*30/, 'the top says 加九层塔 ×3 · ₱30')
await expectText(sum, /加蒜\s*×\s*1/, 'the top says 加蒜 ×1')
await shot(pad, 'dx01-sheet')
step('盐酥鸡: 微辣, 加九层塔 three taps (×3, − to ×2, again ×3) and 加蒜: 204 a portion')

await pad.click(tid('dd-sheet-add'))
await expectText(pad.locator(tid('dd-round')), /加九层塔\s*×\s*3/, 'the round line')
await shot(pad, 'dx02-round')
await pad.click(tid('dd-send'))
await pad.waitForSelector(tid('dd-toast'))
const sid = (await api(pad, 'GET', '/merchant/branches/1/tables')).tables.find(x => x.name === table).session.id
const bill = await api(pad, 'GET', `/merchant/table-sessions/${sid}`)
const line = bill.order.items.find(i => i.item_id === chicken.id)
const basilOpt = line?.options.find(o => o.option_id === extras.options.find(x => x.name === '加九层塔').id)
expect(line && line.unit_price === unit && basilOpt?.qty === 3 && basilOpt.price_delta === 3 * price('加九层塔'),
  'the bill keeps 加九层塔 ×3 at 30: ' + JSON.stringify(line))
step('sent to the kitchen: the bill line is 204 with 加九层塔 ×3 (30) and 加蒜')

// the bill shows it the way every page writes a line's extras
await pad.click(tid(`dd-table-${table}`))
await pad.click(tid('dd-bill'))
await pad.waitForSelector(tid('dd-bill-list'))
await expectText(pad.locator(`${tid('dd-bill-item')}:has-text("盐酥鸡")`).first(), /加九层塔\s*×\s*3/, 'the bill line')
await shot(pad, 'dx03-bill')
step('the bill shows 加九层塔 ×3')

// made and paid, so the table is free again
const kitchen = await open({ width: 1280, height: 860 }, false)
await login(kitchen, 'kitchen1', '/login?next=/work')
for (const it of bill.order.items) {
  if (it.needs_prep && it.prep_status !== 'ready' && it.prep_status !== 'cancelled') await api(kitchen, 'POST', `/kitchen/items/${it.id}/ready`, {})
}
const now = await api(pad, 'GET', `/merchant/table-sessions/${sid}`)
const closed = await api(pad, 'POST', `/merchant/table-sessions/${sid}/close`,
  { expected_manifest_version: now.order.manifest_version, amount_received: now.order.totals.total, pay_type: 'cash', expected_total: now.order.totals.total })
expect(closed.status === 'closed' && closed.order.totals.total === now.order.totals.total, 'closed: ' + closed.status)
step(`paid ${now.order.totals.total / 100} in cash and closed table ${table}`)

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('dine-in extras e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
