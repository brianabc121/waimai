// 厨房 off (docs/MERCHANT_FEATURES_DESIGN.md §22, GJ25): the BGC store turns
// off 后厨分工 and then 厨房 on 进阶功能; the side menu has no 后厨, the
// kitchen screen says it is off and where to turn it on. A pickup order the
// desk takes waits on the order page with 做好了 (no 退回后厨): one tap makes
// and packs it in 1 bag, then 顾客已取走 finishes it, paid. Turned on again,
// 做好了 is gone and the kitchen is back in the menu (the stations as before).
// Usage: BASE_URL=http://localhost:8080 node e2e/kitchen_off.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { randomUUID } = require('node:crypto')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const tid = (id) => `[data-testid="${id}"]`
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const uniq = String(Date.now()).slice(-7)

const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
const page = await ctx.newPage()
page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
await page.goto(BASE + '/login')
await page.fill('input[autocomplete=username]', 'owner2')
await page.fill('input[type=password]', 'demo1234')
await page.click('button.primary')
await page.waitForURL(u => !/\/login$/.test(u.pathname))
const api = (method, path, body, headers = {}) => page.evaluate(async ([method, path, body, headers]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'e2e', ...headers },
    body: body ? JSON.stringify(body) : undefined })
  const out = await r.json().catch(() => null)
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${JSON.stringify(out)}`)
  return out
}, [method, path, body, headers])
const bid = String((await api('GET', '/auth/me')).roles[0].branch_id)
const base = `/merchant/branches/${bid}`
const feature = (key, on) => api('POST', `${base}/features/${key}`, { on })

// ---- 后厨分工 needs the stations put away, and 厨房 needs 后厨分工 off ----
const stations = (await api('GET', `${base}/stations`)).stations.filter(s => s.active)
for (const s of stations) await api('PUT', `${base}/stations/${s.id}`, { name: s.name, name_en: s.name_en, sort: s.sort, active: false })
await feature('kitchen_plus', false)
await feature('kitchen', false)
await page.goto(BASE + '/merchant/orders')
await page.reload()
await page.locator(tid('nav-orders')).first().waitFor()
expect(await page.locator(tid('nav-kitchen')).count() === 0, 'the menu has no 后厨 with 厨房 off')
await page.goto(BASE + '/kitchen')
await page.locator(tid('feature-off') + '[data-feature=kitchen]').waitFor()
expect((await page.locator(tid('feature-off')).innerText()).includes('厨房'), 'the kitchen screen names the feature that is off')
await page.locator(tid('feature-off-open')).waitFor()
await page.screenshot({ path: `${SHOTS}/kitchen-off-01-screen.png` })
step('厨房 off: no 后厨 in the menu, the kitchen screen says it is off, with the way to turn it on')

// ---- a pickup order: 做好了 on the order page, then taken ----
const menu = await api('GET', `${base}/menu`)
const fries = menu.categories.flatMap(c => c.items).find(i => i.name === '无盐地瓜条')
const o = (await api('POST', `${base}/staff-orders`, {
  member: { phone: `+63917${uniq}1`.slice(0, 13), source: 'wechat', name: 'E2E 不用后厨' },
  service_type: 'pickup', items: [{ item_id: fries.id, qty: 2 }], accept: true }, { 'Idempotency-Key': randomUUID() })).order
await page.goto(BASE + `/merchant/orders?order=${o.id}`)
const made = page.locator(tid('order-made'))
await made.waitFor()
expect(await page.locator(tid('to-cook')).count() === 0, 'no 退回后厨 without the kitchen')
expect(await page.locator(tid('handoff-pickup')).count() === 0, 'not handed over before it is made')
await page.screenshot({ path: `${SHOTS}/kitchen-off-02-made.png` })
await made.click()
await page.locator(tid('handoff-pickup')).waitFor()
await made.waitFor({ state: 'detached' })
const packed = await api('GET', `/merchant/orders/${o.id}`)
expect(packed.packing_status === 'packed' && packed.bags === 1 && packed.items.every(i => i.prep_status === 'ready'), `made and packed: ${packed.packing_status} ${packed.bags}`)
await page.click(tid('handoff-pickup'))
for (let i = 0; i < 50; i++) {
  const x = await api('GET', `/merchant/orders/${o.id}`)
  if (x.fulfillment_status === 'picked_up') { expect(x.payment_status === 'paid', 'paid at the counter'); break }
  if (i === 49) throw new Error(`not picked up: ${x.fulfillment_status}`)
  await new Promise(r => setTimeout(r, 200))
}
step('a pickup order: 做好了 on the order page makes and packs it in 1 bag (no 退回后厨), then 顾客已取走 finishes it, paid')

// ---- on again: as before ----
await feature('kitchen', true)
await feature('kitchen_plus', true)
for (const s of stations) await api('PUT', `${base}/stations/${s.id}`, { name: s.name, name_en: s.name_en, sort: s.sort, active: true })
const o2 = (await api('POST', `${base}/staff-orders`, {
  member: { phone: `+63917${uniq}2`.slice(0, 13), source: 'wechat', name: 'E2E 后厨' },
  service_type: 'pickup', items: [{ item_id: fries.id, qty: 1 }], accept: true }, { 'Idempotency-Key': randomUUID() })).order
await page.goto(BASE + '/merchant/menu')
await page.reload()
await page.locator(tid('nav-kitchen')).waitFor()
await page.goto(BASE + `/merchant/orders?order=${o2.id}`)
await page.locator(tid('order-log-btn')).waitFor({ state: 'attached' })
expect(await page.locator(tid('order-made')).count() === 0, 'no 做好了 with the kitchen on')
// the kitchen makes it and the customer takes it: nothing left open at the store
const lines = { items: o2.items.map(i => i.id), manifest_version: o2.manifest_version }
const r2 = await api('POST', `/kitchen/orders/${o2.id}/ready-lines`, lines)
await api('POST', `/kitchen/orders/${o2.id}/pack`, { bags: 1, manifest_version: r2.manifest_version })
await api('POST', `/merchant/orders/${o2.id}/handoff`, {})
step('厨房 on again: 后厨 is back in the menu and the order page has no 做好了')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
})().catch(e => { console.error(e); process.exit(1) })
