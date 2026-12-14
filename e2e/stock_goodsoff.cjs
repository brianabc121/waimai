// 下架用到它们的商品 (docs/INVENTORY_DESIGN.md 27.21), in a real browser.
// Before a count the owner ticks two stock items on the overview, 椰果 and
// 纸吸管, and asks for the goods using them: 椰果奶茶 and 椰果冻 (椰果 in the
// recipe) and 柠檬水 (a 纸吸管 in its recipe) are listed ticked; 柠檬茶,
// which takes 椰果 only with “加椰果”, comes last, not ticked. The owner
// unticks 椰果冻 and confirms: 椰果奶茶 and 柠檬水 are off sale, 椰果冻
// still on, and 上下架记录 says they went off from the stock overview.
// Usage: BASE_URL=http://localhost:8080 node e2e/stock_goodsoff.cjs   (needs seed data)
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
    'Idempotency-Key': 'kx-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const ok = (cond, what) => { if (!cond) throw new Error(what) }

const tag = Date.now().toString(36).replace(/[0-9]/g, '').slice(-5)
const NATA = `E2E 椰果 ${tag}`
const STRAW = `E2E 纸吸管 ${tag}`
const G = { tea: `E2E 椰果奶茶 ${tag}`, jelly: `E2E 椰果冻 ${tag}`, lemon: `E2E 柠檬水 ${tag}`, ltea: `E2E 柠檬茶 ${tag}` }
const ADD = `加椰果 ${tag}`
const base = '/merchant/branches/1'
const M = 1000 // quantities are in thousandths of the base unit

const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.waitForURL('**/merchant/orders')
const stockItem = async (name, cls, unit) => must(await api(owner, 'POST', `${base}/stock/items`, { class: cls, name, unit }), name).id
const nata = await stockItem(NATA, 'raw', 'g')
const straw = await stockItem(STRAW, 'pack', 'pc')
const menu = must(await api(owner, 'GET', `${base}/menu`), 'the menu')
const cat = menu.categories[0].id
const good = async (name, extra = {}) => must(await api(owner, 'POST', `${base}/items`, { category_id: cat, name, price: 6000, published: true,
  pickup_available: true, delivery_available: true, ...extra }), name).id
const recipe = async (id, lines) => must(await api(owner, 'PUT', `${base}/items/${id}/stock`, { mode: 'recipe', lines }), 'a recipe')
const ids = {}
ids.tea = await good(G.tea)
await recipe(ids.tea, [{ stock_item_id: nata, qty: 30 * M }])
ids.jelly = await good(G.jelly)
await recipe(ids.jelly, [{ stock_item_id: nata, qty: 100 * M }])
ids.lemon = await good(G.lemon)
await recipe(ids.lemon, [{ stock_item_id: straw, qty: M }])
// 柠檬茶 takes 椰果 only with 加椰果 (+20 g)
const tpl = must(await api(owner, 'POST', `${base}/option-templates`, { purpose: 'addon', name: ADD, title: ADD, priced: true,
  items: [{ name: ADD, price: 1000 }] }), 'the template').id
const choice = must(await api(owner, 'GET', `${base}/option-templates`), 'templates').templates.find(x => x.id === tpl).items[0].id
must(await api(owner, 'PUT', `${base}/option-templates/${tpl}/stock`, { choices: [{ id: choice, lines: [{ stock_item_id: nata, mode: 'add', qty: 20 * M }] }] }), 'its 用料')
ids.ltea = await good(G.ltea, { template_ids: [tpl] })
await recipe(ids.ltea, [{ stock_item_id: await stockItem(`E2E 柠檬 ${tag}`, 'raw', 'pc'), qty: M }])
step(`${NATA} and ${STRAW}; four goods using them, one only with ${ADD}`)

// ---- the overview: tick the two (the pick stays across searches) ----
await owner.goto(BASE + '/merchant/stock')
await owner.locator(tid('stock-items')).waitFor()
const search = owner.locator(tid('stock-search'))
await search.fill(NATA)
await owner.locator(`tr[data-stock="${NATA}"] [data-act=pick]`).check()
await search.fill(STRAW)
await owner.locator(`tr[data-stock="${STRAW}"] [data-act=pick]`).check()
await search.fill(tag)
await owner.locator(`${tid('stock-picked')}:has-text("已选 2 样库存品")`).waitFor()
await owner.screenshot({ path: `${SHOTS}/kx00-picked.png` })
await owner.click(tid('stock-goods-off'))
await owner.waitForURL('**/merchant/stock/offsale?ids=*')
await owner.locator(tid('goods-off-list')).waitFor()
step('ticked on the overview, 下架用到它们的商品… opens the list')

// ---- the list: three ticked, the choice-only one last and not ticked ----
const row = (name) => owner.locator(`${tid('goods-off-list')} tr[data-good="${name}"]`)
for (const k of ['tea', 'jelly', 'lemon']) expect(await row(G[k]).getAttribute('data-ticked'), '1', `${G[k]} ticked`)
expect(await row(G.ltea).getAttribute('data-ticked'), '0', `${G.ltea} not ticked`)
await row(G.tea).locator(`[data-how=recipe]:has-text("配方里有 ${NATA}")`).waitFor()
await row(G.lemon).locator(`[data-how=recipe]:has-text("配方里有 ${STRAW}")`).waitFor()
await row(G.ltea).locator(`[data-how=choice]:has-text("选了“${ADD}”才扣 ${NATA}")`).waitFor()
const names = await owner.locator(`${tid('goods-off-list')} tr[data-good]`).evaluateAll(rs => rs.map(r => r.getAttribute('data-good')))
const mine = names.filter(n => n.endsWith(tag))
expect(mine[mine.length - 1], G.ltea, 'the one taking it only with a choice comes last')
ok(names.indexOf(G.ltea) > names.indexOf(G.tea), 'listed under the others')
await owner.locator(tid('goods-off-choice')).waitFor()
await owner.locator(`${tid('goods-off-for')}:has-text("${NATA}")`).waitFor()
const ticked0 = Number((await owner.locator(tid('goods-off-ticked')).innerText()).match(/\d+/)[0])
ok(ticked0 >= 3, `at least the three ticked: ${ticked0}`)
step(`${G.tea}, ${G.jelly}, ${G.lemon} ticked; ${G.ltea} (only with ${ADD}) last, not ticked`)

// keep 椰果冻 on sale; and only ours: untick all, tick the two
await owner.locator(`${tid('goods-off-bar')} [data-act=none]`).click()
expect(await owner.locator(tid('goods-off-ticked')).innerText(), '已勾 0 件', 'none ticked')
ok(await owner.locator(tid('goods-off-confirm')).isDisabled(), 'nothing to confirm')
await row(G.tea).click()
await row(G.lemon).locator('input[type=checkbox]').click()
await row(G.jelly).locator('input[type=checkbox]').click()
await row(G.jelly).locator('input[type=checkbox]').click()
expect(await row(G.jelly).getAttribute('data-ticked'), '0', `${G.jelly} unticked`)
await owner.locator(`${tid('goods-off-confirm')}:has-text("确认下架 2 件")`).waitFor()
await owner.screenshot({ path: `${SHOTS}/kx01-list.png`, fullPage: true })
await owner.click(tid('goods-off-confirm'))
await owner.locator(`${tid('goods-off-result')}:has-text("已下架 2 件")`).waitFor()
await row(G.tea).locator(`${tid('goods-off-now')}:has-text("已下架")`).waitFor()
await row(G.lemon).locator(`${tid('goods-off-now')}:has-text("已下架")`).waitFor()
ok(await row(G.tea).locator('input[type=checkbox]').isDisabled(), 'off sale now: nothing to tick')
await row(G.jelly).locator(`${tid('goods-off-now')}:has-text("在售")`).waitFor()
const items = must(await api(owner, 'GET', `${base}/menu`), 'the menu').categories.flatMap(c => c.items)
const pub = (id) => items.find(x => x.id === id)?.published
ok(pub(ids.tea) === false && pub(ids.lemon) === false, 'the two are off sale')
ok(pub(ids.jelly) === true && pub(ids.ltea) === true, 'the others still on sale')
step(`确认下架: ${G.tea} and ${G.lemon} off sale, ${G.jelly} and ${G.ltea} still on`)

// ---- 上下架记录: from the stock overview ----
await owner.click(tid('goods-off-log'))
await owner.waitForURL('**/merchant/menu?tab=log')
await owner.locator(tid('sale-log-search')).fill(G.tea)
await owner.locator(`${tid('sale-log')} tr:has-text("${G.tea}"):has-text("库存总览（下架用到的商品）")`).first().waitFor()
step('上下架记录 says they went off from the stock overview')

// tidy: delete the goods made here
must(await api(owner, 'POST', `${base}/items/bulk`, { ids: Object.values(ids), action: 'archive' }), 'tidy')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('stock goods off: all passed')
})().catch(e => { console.error(e); process.exit(1) })
