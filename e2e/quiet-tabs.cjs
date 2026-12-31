// What the back office asks for by itself (docs/PERFORMANCE_DESIGN.md P15, P16):
//   - the menu's numbers come in one request, those that are due together;
//   - the order desk opens with one read of the orders and one of the riders,
//     and a customer's page asks once who is signed in;
//   - in a tab nobody sees the numbers and the riders are not read, but a new
//     order still rings; back in view everything is read at once;
//   - a page that never rings (cooking progress) reads nothing there, and what
//     happened meanwhile is on it as soon as it is back.
// Usage: BASE_URL=http://localhost:8080 node -r ./e2e/patient-login.cjs e2e/quiet-tabs.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const browser = await chromium.launch()
const tid = id => `[data-testid=${id}]`
const step = s => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const errors = []

async function open(viewport = { width: 1440, height: 900 }) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN' })
  const p = await ctx.newPage()
  p.on('pageerror', e => errors.push(`${p.url()} pageerror: ${e.message}`))
  return p
}
// asked: what a page requested since the last call of take()
function asked(page) {
  let list = []
  page.on('request', r => { const u = new URL(r.url()); if (u.pathname.startsWith('/api/v1')) list.push(u.pathname.slice(7) + u.search) })
  return { take: () => { const l = list; list = []; return l }, count: re => list.filter(x => re.test(x)).length }
}
async function until(what, ok) {
  for (let i = 0; i < 80; i++) { if (await ok()) return; await new Promise(r => setTimeout(r, 100)) }
  throw new Error('waited in vain: ' + what)
}
// hide puts the tab out of sight, or back, as the browser tells the page
const hide = (page, on) => page.evaluate(on => {
  Object.defineProperty(document, 'visibilityState', { get: () => on ? 'hidden' : 'visible', configurable: true })
  Object.defineProperty(document, 'hidden', { get: () => on, configurable: true })
  document.dispatchEvent(new Event('visibilitychange'))
}, on)

// ---- a customer's page asks once who is signed in ----
const cust = await open({ width: 390, height: 844 }), custAsked = asked(cust)
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
await cust.waitForTimeout(500)
expect(custAsked.count(/^\/customer\/session/) === 1, 'the store page asked who is signed in: ' + custAsked.take().join('\n'))
await cust.goto(BASE + `/account/login?next=${encodeURIComponent('/orders')}`)
await cust.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
await cust.check(tid('login-agree'))
await cust.click(tid('login-send'))
await cust.waitForURL(u => u.pathname === '/orders')
step('a customer\'s page asks once who is signed in')

const place = () => cust.evaluate(async () => {
  const call = (path, body) => fetch('/api/v1' + path, { method: 'POST', credentials: 'same-origin',
    headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json', 'Idempotency-Key': 'quiet-' + Date.now() }, body: JSON.stringify(body) }).then(r => r.json())
  const store = await fetch('/api/v1/stores/makati').then(r => r.json())
  const item = store.categories.flatMap(c => c.items).find(i => !i.sold_out && i.left == null && !(i.groups || []).length)
  const q = await call('/stores/makati/quotes', { service_type: 'pickup', items: [{ item_id: item.id, qty: 1 }] })
  return await call('/stores/makati/orders', { quote_id: q.id, customer_name: '王小明' })
})

// ---- the order desk ----
const desk = await open()
await desk.goto(BASE + '/login')
await desk.fill('input[autocomplete=username]', 'owner1')
await desk.fill('input[type=password]', 'demo1234')
await desk.click('button.primary')
await desk.waitForURL(u => u.pathname !== '/login')
// the notes of a chime, counted instead of heard
await desk.addInitScript(() => {
  window.__notes = 0
  const start = OscillatorNode.prototype.start
  OscillatorNode.prototype.start = function (...a) { window.__notes++; return start.apply(this, a) }
})
await desk.clock.install()
const deskAsked = asked(desk)
// hints of whatever came just before would have the page read again: wait them
// out; and what the scripts before this one left may still send one, so open it
// again if anything was read twice
let first = [], n
for (let i = 0; i < 3; i++) {
  await new Promise(r => setTimeout(r, 5500))
  deskAsked.take()
  await desk.goto(BASE + '/merchant/orders')
  await until('the orders', () => deskAsked.count(/\/badges\?/) > 0 && deskAsked.count(/\/riders\?bar=1/) > 0 && deskAsked.count(/\/orders\?(all=1&)?scope=/) > 0)
  await desk.waitForTimeout(1500)
  first = deskAsked.take()
  n = re => first.filter(x => re.test(x)).length
  if (n(/\/orders\?(all=1&)?scope=/) === 1 && n(/\/riders\?bar=1/) === 1) break
}
expect(n(/\/orders\?(all=1&)?scope=/) === 1, 'the orders were read ' + n(/\/orders\?(all=1&)?scope=/) + ' times')
expect(n(/\/riders\?bar=1/) === 1, 'the riders were read ' + n(/\/riders\?bar=1/) + ' times')
expect(n(/\/badges\?/) === 1, 'the numbers: ' + first.filter(x => /badge/.test(x)).join(' '))
const parts = new URL('http://x' + first.find(x => /\/badges\?/.test(x))).searchParams.get('parts').split(',')
expect(['chat', 'groups', 'checklists', 'requests', 'mine', 'comments', 'meetups', 'hires'].every(p => parts.includes(p)), 'the owner\'s numbers: ' + parts)
expect(!first.some(x => /\/chats\?|post-badge|\/work\/checklists/.test(x)), 'read one by one: ' + first.join('\n'))
step('the order desk opens with one read of the orders, the riders and all the numbers')

// every 20 s the chats, every minute more of them, still one request each time
const turns = []
for (let i = 1; i <= 3; i++) {
  await desk.clock.fastForward(20000)
  await until('turn ' + i, () => deskAsked.count(/\/badges\?/) === 1)
  turns.push(new URL('http://x' + deskAsked.take().find(x => /\/badges\?/.test(x))).searchParams.get('parts'))
}
expect(turns[0] === 'chat' && turns[1] === 'chat,fees' && turns[2] === 'chat,groups,checklists,requests,mine', 'the turns: ' + turns.join(' | '))
step('one timer: the chats every 20 s, the platform\'s fees every 40, the groups, checklists and requests every minute')

// ---- out of sight ----
await desk.mouse.click(700, 5) // sound needs a tap on the page first
const progress = await desk.context().newPage(), progAsked = asked(progress)
progress.on('pageerror', e => errors.push(`${progress.url()} pageerror: ${e.message}`))
await progress.goto(BASE + '/merchant/progress')
await until('the progress page', () => progAsked.count(/\/badges\?/) > 0)
await progress.waitForTimeout(1000)
await hide(desk, true)
await hide(progress, true)
deskAsked.take(); progAsked.take()
const notes = await desk.evaluate(() => window.__notes)
const order = await place()
expect(/^\d{20}$/.test(order.order_no || ''), 'placing an order: ' + JSON.stringify(order))
await until('the chime of the new order', () => desk.evaluate(n => window.__notes > n, notes))
await desk.clock.fastForward(60000)
await desk.waitForTimeout(1500)
const hidden = deskAsked.take()
expect(hidden.some(x => /\/orders\?(all=1&)?scope=/.test(x)), 'the desk stopped reading the orders')
expect(!hidden.some(x => /\/badges\?|\/riders\?bar=1/.test(x)), 'asked in a tab nobody sees: ' + hidden.join('\n'))
const still = progAsked.take().filter(x => !/presence|\/auth\/me|fees/.test(x))
expect(!still.length, 'the progress page asked while nobody saw it: ' + still.join('\n'))
step('out of sight: a new order still rings, the numbers, riders and cooking progress are not read')

await hide(desk, false)
await until('the numbers, all of them', () => deskAsked.count(/\/badges\?parts=chat,groups,checklists,requests,mine,comments,meetups,hires/) === 1)
await until('the riders', () => deskAsked.count(/\/riders\?bar=1/) >= 1)
await hide(progress, false)
await until('the progress', () => progAsked.count(/\/progress/) >= 1)
step('back in view: everything is read at once')

expect(!errors.length, errors.join('\n'))
await browser.close()
console.log('quiet-tabs: all good')

})().catch(e => { console.error('✗', e.message); process.exit(1) })
