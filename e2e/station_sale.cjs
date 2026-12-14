// 按工作台上下架 (docs/BULK_OFFSALE_DESIGN.md §13), in a real browser. The
// owner has a new station 烧烤台 making 烤鸡翅 and 烤串 (on sale) and 烤排骨
// (off sale already). Nobody works it yet, the card says so. On 商品 → 按工作台
// 上下架 the owner ticks it: the two on sale are ticked, 烤排骨 cannot be;
// 确认下架 2 件 takes them off. 上架回来 ticks the two taken off here, not 烤排骨;
// 确认上架 puts them back, and 上下架记录 says 按工作台上下架.
// Usage: BASE_URL=http://localhost:8080 node e2e/station_sale.cjs   (needs seed data)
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
    'Idempotency-Key': 'sn-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }

const tag = Date.now().toString(36).replace(/[0-9]/g, '').slice(-5)
const ST = `E2E 烧烤台 ${tag}`
const G = { wings: `E2E 烤鸡翅 ${tag}`, skewer: `E2E 烤串 ${tag}`, ribs: `E2E 烤排骨 ${tag}` }
const base = '/merchant/branches/1'

const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')
const station = must(await api(owner, 'POST', `${base}/stations`, { name: ST, active: true, sort: 99 }), 'the station').id
const cat = must(await api(owner, 'GET', `${base}/menu`), 'the menu').categories[0].id
const good = async (name, published) => must(await api(owner, 'POST', `${base}/items`, { category_id: cat, name, price: 6000, published,
  needs_prep: true, station_id: station, pickup_available: true, delivery_available: true }), name).id
const ids = { wings: await good(G.wings, true), skewer: await good(G.skewer, true), ribs: await good(G.ribs, false) }
step(`${ST} makes ${G.wings}, ${G.skewer} (on sale) and ${G.ribs} (off sale)`)

// ---- 商品 → 按工作台上下架: tick the station ----
await owner.goto(BASE + '/merchant/menu')
await owner.click(tid('tab-stations'))
await owner.waitForURL('**/merchant/menu?tab=stations')
const card = owner.locator(`${tid('station-sale')} [data-station="${ST}"]`)
await card.waitFor()
await card.locator(':text("还没有人负责")').waitFor()
await card.locator(':text("2/3 件在售")').waitFor()
await owner.locator(tid('station-sale-pick-first')).waitFor()
await card.locator('[data-act=pick]').check()
const list = owner.locator(tid('station-sale-list'))
await list.waitFor()
const row = (k) => list.locator(`tr[data-good="${G[k]}"]`)
expect(await row('wings').getAttribute('data-ticked'), '1', 'on sale: ticked')
expect(await row('skewer').getAttribute('data-ticked'), '1', 'on sale: ticked')
expect(await row('ribs').getAttribute('data-ticked'), '0', 'off sale already: not ticked')
ok(await row('ribs').locator('input[type=checkbox]').isDisabled(), 'off sale already: cannot be ticked to take off')
await row('ribs').locator(`${tid('station-sale-now')}:text-is("已下架")`).waitFor()
expect(await list.locator('tr[data-good]').count(), 3, 'only its three')
await owner.screenshot({ path: `${SHOTS}/sn00-off.png`, fullPage: true })
await owner.locator(`${tid('station-sale-confirm')}:has-text("确认下架 2 件")`).click()
await owner.locator(`${tid('station-sale-result')}:has-text("已下架 2 件")`).waitFor()
await row('wings').locator(`${tid('station-sale-now')}:has-text("在这里下的")`).waitFor()
await card.locator(':text("0/3 件在售")').waitFor()
let items = must(await api(owner, 'GET', `${base}/menu`), 'the menu').categories.flatMap(c => c.items)
let pub = (id) => items.find(x => x.id === id)?.published
ok(pub(ids.wings) === false && pub(ids.skewer) === false && pub(ids.ribs) === false, 'all three off sale now')
step(`确认下架 2 件: ${G.wings} and ${G.skewer} off sale`)

// ---- 上架回来: the two taken off here are ticked, 烤排骨 is not ----
await owner.locator(`${tid('station-sale-mode')} [data-mode=publish]`).click()
await owner.locator(`${tid('station-sale-confirm')}:has-text("确认上架 2 件")`).waitFor()
expect(await row('wings').getAttribute('data-ticked'), '1', 'taken off here: ticked')
expect(await row('ribs').getAttribute('data-ticked'), '0', 'off for another reason: not ticked')
ok(!(await row('ribs').locator('input[type=checkbox]').isDisabled()), 'but it can be ticked')
await owner.screenshot({ path: `${SHOTS}/sn01-on.png`, fullPage: true })
await owner.click(tid('station-sale-confirm'))
await owner.locator(`${tid('station-sale-result')}:has-text("已上架 2 件")`).waitFor()
items = must(await api(owner, 'GET', `${base}/menu`), 'the menu').categories.flatMap(c => c.items)
pub = (id) => items.find(x => x.id === id)?.published
ok(pub(ids.wings) === true && pub(ids.skewer) === true && pub(ids.ribs) === false, 'the two back on sale, 烤排骨 still off')
step(`上架回来: the two back on sale, ${G.ribs} left off`)

// ---- 上下架记录 ----
await owner.click(tid('tab-log'))
await owner.locator(tid('sale-log-search')).fill(G.wings)
await owner.locator(`${tid('sale-log')} tr:has-text("${G.wings}"):has-text("按工作台上下架")`).first().waitFor()
step('上下架记录 says 按工作台上下架')

// tidy: the goods deleted, the station stopped
must(await api(owner, 'POST', `${base}/items/bulk`, { ids: Object.values(ids), action: 'archive' }), 'tidy goods')
must(await api(owner, 'PUT', `${base}/stations/${station}`, { name: ST, active: false, sort: 99 }), 'tidy station')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('station sale: all passed')
})().catch(e => { console.error(e); process.exit(1) })
