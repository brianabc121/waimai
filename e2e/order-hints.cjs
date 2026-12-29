// A change of one order is one order's read (docs/PERFORMANCE_DESIGN.md P14):
// the order desk, the dispatch desk and the cooking progress stay open while
// orders come in and move on by other hands.
//   - each page asks for the order the hint named (…&ids=N), not for its list,
//     and shows the same as the server's whole list;
//   - an order that is done leaves the pages;
//   - nothing changed: nothing is read (docs/RECOMPUTE_DESIGN.md CF15); a
//     heartbeat that says a hint was missed, a stream gone quiet, and one that
//     was cut have the whole list read again.
// Usage: BASE_URL=http://localhost:8080 node -r ./e2e/patient-login.cjs e2e/order-hints.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const browser = await chromium.launch()
const tid = id => `[data-testid=${id}]`
const step = s => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const errors = []
const sleep = ms => new Promise(r => setTimeout(r, ms))

async function open(viewport = { width: 1440, height: 900 }) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN' })
  const p = await ctx.newPage()
  p.on('pageerror', e => errors.push(`${p.url()} pageerror: ${e.message}`))
  return p
}
async function until(what, ok) {
  for (let i = 0; i < 80; i++) { if (await ok()) return; await sleep(100) }
  throw new Error('waited in vain: ' + what)
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, credentials: 'same-origin', body: body && JSON.stringify(body),
    headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json', 'X-Session': 'staff', 'Idempotency-Key': 'hint-' + Date.now() + Math.random() } })
  const out = await r.json()
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${JSON.stringify(out)}`)
  return out
}, [method, path, body])

// ---- someone who orders, and a colleague who works by other means than these pages ----
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + `/account/login?next=${encodeURIComponent('/orders')}`)
await cust.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
await cust.check(tid('login-agree'))
await cust.click(tid('login-send'))
await cust.waitForURL(u => u.pathname === '/orders')
async function place() {
  const store = await api(cust, 'GET', '/stores/makati')
  const item = store.categories.flatMap(c => c.items).find(i => !i.sold_out && i.left == null && !(i.groups || []).length)
  const q = await api(cust, 'POST', '/stores/makati/quotes', { service_type: 'pickup', items: [{ item_id: item.id, qty: 1 }] })
  return (await api(cust, 'POST', '/stores/makati/orders', { quote_id: q.id, customer_name: '王小明' })).order_no
}
async function signIn(page, user) {
  await page.goto(BASE + '/login')
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => u.pathname !== '/login')
}
const mate = await open(), desk = await open()
await Promise.all([signIn(mate, 'cashier1'), signIn(desk, 'owner1')])
const bid = 1
const listed = async (path = '/orders?scope=active') => (await api(mate, 'GET', `/merchant/branches/${bid}${path}`)).orders

// ---- the three pages, and what they ask for ----
const pages = {}
for (const [name, path, re] of [['orders', '/merchant/orders', /\/orders\?(all=1&)?scope=active/], ['dispatch', '/merchant/dispatch', /\/dispatch(\?|$)/], ['progress', '/merchant/progress', /\/progress(\?|$)/]]) {
  const page = await desk.context().newPage()
  page.on('pageerror', e => errors.push(`${name} pageerror: ${e.message}`))
  await page.clock.install()
  await page.addInitScript(() => {
    const Real = window.EventSource
    // the heartbeats are this script's own (beat below): the server's come when they like
    window.EventSource = class extends Real {
      constructor(...a) { super(...a); window.stream = this }
      addEventListener(type, fn, ...o) { if (type === 'beat') window.beat = fn; else super.addEventListener(type, fn, ...o) }
    }
  })
  const row = pages[name] = { page, asked: [], got: {} }
  page.on('response', async r => {
    const u = r.url().replace(/^.*\/api\/v1/, '')
    if (!re.test(u)) return
    row.asked.push(u)
  })
  await page.goto(BASE + path)
  await until(name + ' opened', () => row.asked.length > 0)
}
await desk.close()
// open and quiet: nothing more asked for 2 s
for (let n = -1, now = 0; n !== now;) { n = now; await sleep(2000); now = Object.values(pages).reduce((s, r) => s + r.asked.length, 0) }
const clear = () => { for (const r of Object.values(pages)) r.asked = [] }
const some = (name, id) => pages[name].asked.some(u => new URL('http://x' + u).searchParams.get('ids')?.split(',').includes(String(id)))
const whole = name => pages[name].asked.filter(u => !/ids=/.test(u)).length

clear()
const no = await place()
let o
await until('the order in the list', async () => (o = (await listed()).find(x => x.order_no === no)))
const card = pages.orders.page.locator('.ord', { hasText: o.public_no }).first()
await card.waitFor()
await until('the desk asked for it', () => some('orders', o.id))
expect(!whole('orders') && !whole('dispatch') && !whole('progress'), 'a new order had a whole list read: ' + JSON.stringify(Object.values(pages).map(p => p.asked)))
step('a new order is on the desk with one order read')

clear()
await api(mate, 'POST', `/merchant/orders/${o.id}/accept`, {})
const cooking = pages.progress.page.getByText(o.public_no).first()
await cooking.waitFor()
await until('the desk again', () => some('orders', o.id))
expect(!whole('orders') && !whole('dispatch') && !whole('progress'), 'accepting had a whole list read: ' + JSON.stringify(Object.values(pages).map(p => p.asked)))
step('accepted by a colleague: on the cooking progress, by one order read')

// what the desk shows is what the server lists, in its order
const second = await place()
await until('the second order', async () => (await listed()).some(x => x.order_no === second))
const b = (await listed()).find(x => x.order_no === second)
await pages.orders.page.locator('.ord', { hasText: b.public_no }).first().waitFor()

clear()
await api(mate, 'POST', `/merchant/orders/${o.id}/cancel`, { reason: 'e2e' })
await card.waitFor({ state: 'detached' })
await until('the desk read it', () => some('orders', o.id))
expect(!whole('orders'), 'cancelling had the whole list read')
expect(await pages.orders.page.locator('.ord', { hasText: b.public_no }).count(), 'the other order is gone too')
step('cancelled by a colleague: gone from the desk, the other order stays')

// ---- the minute's check, a missed hint, and a stream that was cut ----
const beat = (page, n) => page.evaluate(n => window.beat(new MessageEvent('beat', { data: `{"n":${n},"hears":true}` })), n)
clear()
await beat(pages.orders.page, 999)
await until('the whole list after a missed hint', () => whole('orders') >= 1)
await sleep(500)
clear()
for (let i = 0; i < 3; i++) { await beat(pages.orders.page, 999); await pages.orders.page.clock.fastForward(30000) }
await sleep(500)
expect(!pages.orders.asked.length, 'nothing changed, and it read: ' + pages.orders.asked)
await pages.orders.page.clock.fastForward(61000)
await until('the whole list once no heartbeat comes', () => whole('orders') >= 1)
step('nothing changed: nothing read; a hint missed, or no heartbeat: the whole list')
clear()
await pages.dispatch.page.evaluate(() => { // the line cut, and back
  window.stream.dispatchEvent(new Event('error'))
  window.stream.dispatchEvent(new MessageEvent('ready', { data: '{}' }))
})
await until('the whole board after the line was cut', () => whole('dispatch') >= 1)
step('the whole board after the line was cut')

await api(mate, 'POST', `/merchant/orders/${b.id}/reject`, { reason: 'e2e' })
expect(!errors.length, errors.join('\n'))
await browser.close()
console.log('order-hints: all good')

})().catch(e => { console.error('✗', e.message); process.exit(1) })
