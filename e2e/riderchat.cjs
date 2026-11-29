// A customer and the rider of their order write to each other, in a real
// browser (docs/RIDER_CHAT_DESIGN.md): the order page offers "contact rider"
// once a rider has the order, both pages get each other's messages without a
// reload, ready-made sentences and pictures go through, and "read" shows.
// Usage: BASE_URL=http://localhost:8080 node e2e/riderchat.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const tid = id => `[data-testid=${id}]`
const step = s => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, deviceScaleFactor: 2, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept('e2e reason'))
  return page
}
async function login(page, user) {
  await page.goto(BASE + (/^rider/.test(user) ? '/login?next=/work' : '/login'))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}

// ---- the customer orders a bottle of water (nothing to cook) ----
const cust = await open({ width: 390, height: 844 })
await cust.goto(BASE + '/s/makati')
await cust.waitForSelector('.item')
await cust.click('.item:has-text("瓶装水") .stepper button.fill')
await cust.click('.bottombar .btn.primary')
await customerLogin(cust, null, { name: '王小明' })
await cust.waitForSelector('.totals')
await cust.click('.bottombar .btn.primary')
await cust.waitForURL('**/o/**')
await cust.waitForSelector(tid('status'))
const orderNo = (await cust.locator(tid('order-no')).innerText()).trim()
expect(!(await cust.locator(tid('act-rider-chat')).count()), 'contact rider is offered before a rider has the order')

// ---- the desk accepts and gives it to a rider ----
const desk = await open({ width: 1280, height: 800 })
await login(desk, 'cashier1')
await desk.click(`.ord:has-text("${orderNo}")`)
await desk.click('.detail button:has-text("接单")')
await desk.waitForSelector('.detail select')
await desk.selectOption('.detail select', await desk.locator('.detail select option[data-rider=rider1]').getAttribute('value'))
// the order page learns about it by itself
await cust.locator(tid('act-rider-chat')).waitFor()
step(`order ${orderNo} has a rider, and the customer's order page offers "contact rider"`)

// ---- the customer writes ----
await cust.click(tid('act-rider-chat'))
await cust.waitForURL('**/chat/rider/**')
await cust.waitForSelector(tid('rc-empty'))
await cust.locator(tid('rc-privacy')).waitFor()
await cust.locator(tid('rc-open-note')).waitFor()
const hello = '门口有狗，请放前台 ' + orderNo
await cust.fill(tid('rc-input'), hello)
await cust.click(tid('rc-send'))
await cust.locator(`${tid('rc-msg')}[data-mine=true]:has-text("${hello}")`).waitFor()
await cust.locator(`${tid('rc-msg')}[data-state]`).waitFor({ state: 'detached' })   // sent, not still waiting
step('the customer wrote to the rider')

// ---- the rider sees it on the task and answers ----
const rider = await open({ width: 390, height: 844 })
await login(rider, 'rider1')
await rider.waitForURL('**/work')
const task = rider.locator(`[data-delivery="${orderNo}"]`)
await task.waitFor()
await task.locator('[data-act=open]').click()
await rider.locator(tid('rider-chat-unread')).waitFor()
expect((await rider.locator(tid('rider-chat-unread')).innerText()).trim() === '1', 'the task should show one unread message')
await rider.click(tid('rider-chat-open'))
await rider.waitForURL('**/work/chat/**')
await rider.locator(`${tid('rc-msg')}[data-mine=false]:has-text("${hello}")`).waitFor()
expect((await rider.locator(tid('rc-peer')).innerText()).includes('王小明'), 'the rider sees who the customer is')
// the customer sees that it was read, without reloading
await cust.locator(tid('rc-read')).waitFor()
await rider.click(`${tid('rc-quick')} button[data-code=downstairs]`)
await cust.locator(`${tid('rc-msg')}[data-mine=false]:has-text("我在楼下")`).waitFor()
step('the rider read it (the customer sees "read") and answered with a ready-made sentence')

// a picture
const DOT = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==', 'base64')
await rider.setInputFiles(tid('rc-file'), { name: 'door.png', mimeType: 'image/png', buffer: DOT })
await cust.locator(`${tid('rc-msg')}[data-mine=false] ${tid('rc-image')} img`).waitFor()
const src = await cust.locator(`${tid('rc-image')} img`).last().getAttribute('src')
expect((await cust.request.get(BASE + src)).ok(), 'the picture should load')
await cust.screenshot({ path: `${SHOTS}/riderchat-customer.png` })
await rider.screenshot({ path: `${SHOTS}/riderchat-rider.png` })
step('the rider sent a picture and the customer got it')

// ---- the message list ----
await cust.goto(BASE + '/me/messages?tab=chats')
const row = cust.locator(tid('rider-chat-row')).first()
await row.waitFor()
expect((await row.innerText()).includes(orderNo.replace(/^#/, '')), 'the message list names the order')
await row.click()
await cust.waitForURL('**/chat/rider/**')
await cust.locator(`${tid('rc-msg')}:has-text("${hello}")`).waitFor()
step('the conversation is on the customer\'s message list')

// ---- nobody else reads it ----
const other = await open({ width: 390, height: 844 })
await login(other, 'rider2')
const id = new URL(rider.url()).pathname.split('/').pop()
const res = await other.request.get(`${BASE}/api/v1/rider/chat/${id}`)
expect(res.status() === 404, `another rider got ${res.status()} for the conversation`)
step('another rider cannot open it')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('rider chat: all good')

})().catch(e => { console.error(e); process.exit(1) })
