// The platform's 订单查询 page (docs/ORDER_NO_DESIGN.md §6.3, Q10) in a real
// browser: support pastes an order number with spaces and the order opens
// read only, the customer's phone cut; seeing it whole asks why and is kept on
// 查看记录; a wrong check digit is caught before anything is looked up; the
// last 6 digits alone ask for more, with the day they list the order. The
// number in a customer's message to support is a link there, the support
// inbox finds the conversation by it, and the customer's receipt prints it.
// Usage: BASE_URL=http://localhost:8080 node e2e/adminorders.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { deskOrderId } = require('./lib.cjs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })

const browser = await chromium.launch()
const errors = []
const opts = { locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' }
const tid = id => `[data-testid=${id}]`
const step = s => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const open = async () => {
  const ctx = await browser.newContext({ viewport: { width: 1360, height: 900 }, deviceScaleFactor: 2, ...opts })
  const p = await ctx.newPage()
  p.on('pageerror', e => errors.push(`pageerror: ${e.stack || e.message}`))
  p.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  return p
}
const signIn = async (p, user) => {
  await p.goto(BASE + (/^admin/.test(user) ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}

// a customer orders at the demo store (through the API, the order pages have
// tests of their own); the platform is told the number, as on the phone
const local = '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const cust = await open()
await cust.goto(BASE + `/account/login?next=${encodeURIComponent('/orders')}`)
await cust.fill(tid('login-phone'), local)
await cust.check(tid('login-agree'))
await cust.click(tid('login-send'))
await cust.waitForURL(u => u.pathname === '/orders')
const placed = await cust.evaluate(async () => {
  const call = (path, body) => fetch('/api/v1' + path, { method: 'POST', credentials: 'same-origin',
    headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json', 'Idempotency-Key': 'ord-' + Date.now() }, body: JSON.stringify(body) }).then(r => r.json())
  const store = await fetch('/api/v1/stores/makati').then(r => r.json())
  const item = store.categories.flatMap(c => c.items).find(i => !i.sold_out && i.left == null && !(i.groups || []).length)
  const q = await call('/stores/makati/quotes', { service_type: 'pickup', items: [{ item_id: item.id, qty: 1 }] })
  return await call('/stores/makati/orders', { quote_id: q.id, customer_name: '王小明' })
})
expect(/^\d{20}$/.test(placed.order_no || ''), 'placing an order: ' + JSON.stringify(placed))
const desk = await open()
await signIn(desk, 'owner1')
const o = { id: await deskOrderId(desk, BASE, { branch_id: 1, order_no: placed.order_no }), order_no: placed.order_no, public_no: placed.public_no }
const phone = local
const spaced = o.order_no.replace(/^(\d{8})(\d{6})(\d{6})$/, '$1 $2 $3')

// ---- the whole number, with spaces: straight to the order ----
const admin = await open()
await signIn(admin, 'admin')
await admin.click(tid('nav-orders'))
await admin.waitForSelector(tid('ord-find'))
await admin.fill(tid('ord-q'), spaced)
await admin.press(tid('ord-q'), 'Enter')
await admin.waitForSelector(`${tid('ord-card')}[data-id="${o.id}"]`)
expect((await admin.locator(tid('ord-no')).innerText()).trim() === spaced, 'the number shows in three groups')
expect((await admin.locator(tid('ord-public-no')).innerText()).trim() === o.public_no, "the store's own number is under it")
const cut = await admin.locator(tid('ord-phone-shown')).innerText()
expect(cut.includes('•') && !cut.replace(/\D/g, '').includes(phone.slice(0, 6)), 'the phone is cut: ' + cut)
expect((await admin.locator(tid('ord-timeline')).innerText()).includes('下单'), 'what happened starts with the order placed')
expect(await admin.locator(tid('ord-total')).count() === 1, 'the amounts are there')
expect(await admin.locator(`${tid('ord-card')} input, ${tid('ord-card')} textarea, ${tid('ord-card')} select`).count() === 0, 'nothing on the order can be changed here')
await admin.screenshot({ path: `${SHOTS}/admin-order.png` })
step('a number pasted with spaces opens its order, read only, the phone cut')

// ---- the contacts whole: say why ----
await admin.click(tid('ord-see-contacts'))
await admin.waitForSelector(tid('view-reason'))
expect((await admin.locator(tid('view-reason')).innerText()).includes('联系方式'), 'the dialog says what is looked at')
expect(await admin.locator(tid('view-reason-open')).isDisabled(), 'a reason is needed')
await admin.click(tid('view-reason-dispute'))
await admin.click(tid('view-reason-open'))
await admin.waitForSelector(tid('ord-contacts'))
expect((await admin.locator(tid('ord-phone-shown')).innerText()).replace(/\D/g, '').endsWith(phone), 'the phone shows whole')
await admin.goto(BASE + '/admin/view-logs')
const seen = `${tid('view-logs')} tr[data-kind=order]:has-text("#${o.id}")`
await admin.waitForSelector(seen)
expect((await admin.locator(seen).first().innerText()).includes('处理纠纷'), 'the look is kept with its reason on 查看记录')
await admin.click(`${seen} >> text=打开订单`)
await admin.waitForSelector(`${tid('ord-card')}[data-id="${o.id}"]`)
step('seeing the contacts whole asks why and is kept on 查看记录')

// ---- a wrong check digit, a tail alone, a tail with the day ----
await admin.goto(BASE + '/admin/orders')
const last = Number(o.order_no[19])
await admin.fill(tid('ord-q'), o.order_no.slice(0, 19) + String((last + 1) % 10))
await admin.click(tid('ord-go'))
await admin.waitForSelector(`${tid('ord-error')}:has-text("有误")`)
step('a number with a wrong check digit is caught')

const tail = o.order_no.slice(-6)
await admin.fill(tid('ord-q'), tail)
await admin.click(tid('ord-go'))
await admin.waitForSelector(`${tid('ord-error')}:has-text("日期")`)
const day = `${o.order_no.slice(0, 4)}-${o.order_no.slice(4, 6)}-${o.order_no.slice(6, 8)}`
await admin.fill(tid('ord-date'), day)
await admin.click(tid('ord-go'))
await admin.waitForSelector(`${tid('ord-hits')} tr[data-no="${o.order_no}"], ${tid('ord-card')}[data-id="${o.id}"]`)
if (await admin.locator(tid('ord-hits')).count()) {
  await admin.click(`${tid('ord-hits')} tr[data-no="${o.order_no}"]`)
  await admin.waitForSelector(`${tid('ord-card')}[data-id="${o.id}"]`)
}
step('the last 6 digits ask for the day, with it the order is found')

// ---- the whole phone with the day; its last digits are not enough ----
// (review 4985cb9 D-1: the hits show the last 4 digits, and by its ending
// the hidden ones were found one at a time)
await admin.goto(BASE + '/admin/orders')
await admin.fill(tid('ord-phone'), phone.slice(-6))
await admin.fill(tid('ord-date'), day)
await admin.click(tid('ord-go'))
await admin.waitForSelector(`${tid('ord-error')}:has-text("完整")`)
await admin.fill(tid('ord-phone'), '0' + phone)
await admin.click(tid('ord-go'))
await admin.waitForSelector(`${tid('ord-hits')} tr[data-no="${o.order_no}"], ${tid('ord-card')}[data-id="${o.id}"]`)
step('the whole phone (dialled with its 0) and the day find it; its last digits ask for the whole number')

// ---- the number in a message to support: the inbox finds it, it opens 订单查询 ----
await cust.goto(BASE + '/me/support')
await cust.click(tid('support-online'))
await cust.waitForSelector(tid('chat-pane') + '[data-state=on]')
const said = `我的单 ${spaced} 还没好`
await cust.fill(tid('chat-input'), said)
await cust.click(tid('chat-send'))
await cust.waitForSelector(`${tid('chat-msg')}[data-mine=true][data-state=sent]`)
expect(await cust.locator(tid('msg-order-no')).count() === 0, 'the customer sees the number as words')
await admin.goto(BASE + '/admin/support')
await admin.waitForSelector(tid('admin-support'))
await admin.fill(tid('as-search'), o.order_no)
// the number finds the customer's conversation, and the store's with the
// platform too when the store has one (an earlier script's): open the customer's
await admin.waitForFunction(([sel, no]) => {
  const rows = [...document.querySelectorAll(sel)]
  return rows.length >= 1 && rows.length <= 2 && rows.some(r => r.textContent.includes(no))
}, [tid('as-row'), spaced])
await admin.locator(tid('as-row'), { hasText: spaced }).click()
const link = `${tid('chat-msg')}[data-mine=false] ${tid('msg-order-no')}`
await admin.waitForSelector(link)
expect((await admin.locator(link).innerText()).trim() === spaced, 'the number in the message is a link')
await admin.screenshot({ path: `${SHOTS}/admin-order-support.png` })
await admin.click(link)
await admin.waitForSelector(`${tid('ord-card')}[data-id="${o.id}"]`)
step('support finds the conversation by the number and the number in it opens 订单查询')

// ---- the customer's receipt ends with the number ----
await desk.goto(BASE + '/ticket/' + o.id)
await desk.waitForSelector(tid('ticket-order-no'))
expect((await desk.locator(tid('ticket-order-no')).innerText()).includes(spaced), 'the receipt prints the number')
step("the customer's receipt prints the number at the bottom")

expect(errors.length === 0, 'page errors:\n' + errors.join('\n'))
await browser.close()
console.log('admin order lookup e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
