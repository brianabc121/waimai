// 配送 off (docs/MERCHANT_FEATURES_DESIGN.md §22.3, GJ27): the Makati store turns off what needs its own riders
// (配送调度, 核对后 3 位, 骑手会话, 骑手位置) and then 配送 itself on 进阶功能. The order page has no rider bar and gives no
// order to a rider; a delivery taken at the desk shows 叫跑腿 instead, written down while it is still being made, handed
// to the courier once packed with the cash it collects at the door, and delivered. The staff form has no 骑手 post.
// Turned on again, the rider bar is back (the features as they were).
// Usage: BASE_URL=http://localhost:8080 node e2e/own_riders_off.cjs   (needs seed data)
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
page.on('dialog', d => d.accept())
await page.goto(BASE + '/login')
await page.fill('input[autocomplete=username]', 'owner1')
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
const until = async (what, fn) => {
  for (let i = 0; i < 50; i++) {
    const x = await fn()
    if (x) return x
    await new Promise(r => setTimeout(r, 200))
  }
  throw new Error('waited for ' + what)
}

// ---- what needs the riders first (GJ23), then 配送 ----
const NEED = ['dispatch', 'handoff_check', 'rider_chat', 'riders']
const was = Object.fromEntries((await api('GET', `${base}/features`)).features.filter(f => NEED.includes(f.key)).map(f => [f.key, f.on]))
for (const k of NEED) await feature(k, false)
await feature('own_riders', false)
await page.goto(BASE + '/merchant/menu')
await page.reload()
// the bar is read after the list: looked at once it came
const barRead = page.waitForResponse(r => r.url().includes('/riders?bar=1'))
await page.goto(BASE + '/merchant/orders')
await barRead
await page.locator(tid('nav-orders')).first().waitFor()
expect(await page.locator(tid('orb')).count() === 0, 'no rider bar with 配送 off')
step('配送 off: the order page has no rider bar')

// ---- a delivery at the desk: 叫跑腿 while it is being made, no rider to give it to ----
const menu = await api('GET', `${base}/menu`)
const item = menu.categories.flatMap(c => c.items).find(i => /瓶装水/.test(i.name))
expect(item, 'bottled water to order')
const o = (await api('POST', `${base}/staff-orders`, {
  member: { phone: `+63916${uniq}3`.slice(0, 13), source: 'wechat', name: 'E2E 叫跑腿', address_line: 'Ayala Tower One', lat: 14.5547, lng: 121.0244, pin_source: 'staff' },
  service_type: 'delivery', accept: true, items: [{ item_id: item.id, qty: 2 }] }, { 'Idempotency-Key': randomUUID() })).order
expect(o.payment_status === 'unpaid', 'cash on delivery')
await page.goto(BASE + `/merchant/orders?order=${o.id}`)
const call = page.locator(tid('order-courier-call'))
await call.waitFor()
await page.locator(tid('detail-more')).click()
expect(await page.locator(tid('assign-rider')).count() === 0 && await page.locator(tid('assign-after-pack')).count() === 0, 'no rider to give it to')
await page.locator(tid('detail-more')).click()
await page.screenshot({ path: `${SHOTS}/own-riders-off-01-call.png` })
await call.click()
const sheet = page.locator(tid('dp-courier-sheet'))
await sheet.waitFor()
await sheet.locator(tid('dp-courier-name')).fill('Lalamove')
await sheet.locator(tid('dp-courier-rider')).fill('Rico 0917')
await sheet.locator(tid('dp-courier-fee')).fill('10')
await page.screenshot({ path: `${SHOTS}/own-riders-off-02-sheet.png` })
await sheet.locator(tid('dp-courier-go')).click()
await sheet.waitFor({ state: 'detached' })
await page.locator(tid('od-courier') + '[data-status=booked]').waitFor()
await call.waitFor({ state: 'detached' })
let x = await api('GET', `/merchant/orders/${o.id}`)
expect(x.courier?.service === 'Lalamove' && x.courier.status === 'booked' && x.courier.fee === 1000 && x.payment_status === 'unpaid', 'written down, nothing paid')
step(`${o.public_no}: 叫跑腿 on the order page writes the courier down while it is made; no rider to give it to`)

// ---- packed: handed to the courier, who pays in what the customer owes; delivered ----
await api('POST', `/kitchen/orders/${o.id}/pack`, { bags: 1, manifest_version: x.manifest_version })
await page.reload()
const hand = page.locator(tid('od-courier-hand'))
await hand.waitFor()
await until('the bag packed', async () => !(await hand.isDisabled()))
await hand.click()
const handSheet = page.locator(tid('courier-hand-sheet'))
await handSheet.waitFor()
await handSheet.locator(tid('courier-hand-go')).click()
x = await until('handed over', async () => { const y = await api('GET', `/merchant/orders/${o.id}`); return y.fulfillment_status === 'out_for_delivery' && y })
expect(x.payment_status === 'paid' && x.courier?.status === 'active', `handed over and paid: ${x.payment_status}`)
await page.locator(tid('od-courier-done')).click()
x = await until('delivered', async () => { const y = await api('GET', `/merchant/orders/${o.id}`); return y.fulfillment_status === 'delivered' && y })
expect(x.payment_status === 'paid', 'delivered, paid')
step(`${o.public_no}: packed, handed to Lalamove with the cash, delivered`)

// ---- the staff form has no 骑手 post ----
await page.goto(BASE + '/merchant/staff')
await page.locator(tid('staff-new')).click()
await page.locator(tid('kitchen-posts')).waitFor()
expect(await page.locator(tid('rider-posts')).count() === 0, 'no 骑手 post to give with 配送 off')
step('the staff form has no 骑手 post')

// ---- on again: the rider bar is back ----
await feature('own_riders', true)
for (const k of NEED) if (was[k]) await feature(k, true)
await page.goto(BASE + '/merchant/menu')
await page.reload()
await page.goto(BASE + '/merchant/orders')
await page.locator(tid('orb')).waitFor()
step('配送 on again: the rider bar is back')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
})().catch(e => { console.error(e); process.exit(1) })
