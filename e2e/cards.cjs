// "Copy card" on the customer's pages and pasting it in Messages, in a real
// browser (docs/CARD_MESSAGE_DESIGN.md §6.6). Runs without the chat server:
// the conversations themselves are in e2e/chat.cjs.
//  - a product: "copy card" writes a line and a link with no price, and the
//    messages list then shows "the card you just copied";
//  - an order: the link is /orders?no=, never the order page, and it finds
//    the order in the customer's own list (and nothing for someone else);
//  - a coupon: someone else's ?c= says so.
// Usage: BASE_URL=http://localhost:8080 node e2e/cards.cjs   (needs seed data and OTP_DEV_ECHO=true)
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

const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
await ctx.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: BASE })
const page = await ctx.newPage()
page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|WebSocket/i.test(m.text())) errors.push(`console: ${m.text()}`) })
const clipboard = () => page.evaluate(() => navigator.clipboard.readText())

// ---- the customer orders a bottle of water for pickup, and so has an account ----
await page.goto(BASE + '/s/makati')
await page.waitForSelector('.item')
await page.click('.item:has-text("瓶装水") .stepper button.fill')
await page.click('.bottombar .btn.primary')
await customerLogin(page, null, { pickup: true })
await page.fill('input[autocomplete=name]', '陈小姐')
await page.click('.bottombar .btn.primary')
await page.waitForURL('**/o/**')
await page.waitForSelector(tid('status'))
// the order number (shown as 20261215 123541 482912) names the order on a card;
// the store's number (Hippo-5) is what the order list marks each card with
const orderId = (await page.locator(tid('order-id')).innerText()).trim()
const orderDigits = orderId.replace(/\s/g, '')
const orderNo = (await page.locator(tid('order-no')).innerText()).trim()
const orderPage = new URL(page.url()).pathname

// ---- the order: "copy card" next to the number ----
await page.click(tid('order-copy-card'))
await page.waitForSelector(tid('clip-toast'))
let text = await clipboard()
expect(/^[0-9]{20}$/.test(orderDigits) && text.includes(`/orders?no=${orderDigits}`), 'the order card links to the order list by the order number: ' + text)
expect(!text.includes(orderPage) && !text.includes('/o/'), 'the order page address must never leave with a copied card: ' + text)
expect(text.includes(orderId), 'the line names the order by its number: ' + text)
step(`the order card copies "${text}"`)

// the link finds the order in the customer's own list
await page.goto(new URL(text.slice(text.indexOf('http'))).href)
await page.waitForSelector('.ol-card, [data-testid=order-card], [data-testid=orders-empty]')
expect(await page.locator(`.ol-card[data-order="${orderNo}"]`).count() > 0, 'the copied link should find the order')
await page.goto(BASE + '/orders?no=NOT-AN-ORDER')
await page.waitForSelector(tid('orders-empty'))
expect((await page.textContent(tid('orders-empty'))).includes('只有下单的人'), 'an order that is not yours says it cannot be shown')
step('/orders?no= finds the order, and says nothing of anyone else\'s')

// ---- a product: "copy card" on its page ----
await page.goto(BASE + '/s/makati')
await page.waitForSelector('.item')
await page.click('.item:has-text("瓶装水") .bold')
await page.waitForSelector(tid('dish-detail'))
await page.screenshot({ path: `${SHOTS}/cards-dish-copy.png` })
await page.click(tid('dish-copy-card'))
await page.waitForSelector(tid('clip-toast'))
text = await clipboard()
expect(/\?item=\d+/.test(text) && text.includes('瓶装水'), 'the product card has its name and link: ' + text)
expect(!/₱|\d+\.\d{2}/.test(text.replace(/https?:\/\/\S+/, '')), 'no price in the copied text: ' + text)
await page.screenshot({ path: `${SHOTS}/cards-copied-toast.png` })
step(`the product card copies "${text}"`)

// the link opens that product, for anyone
const other = await browser.newPage({ locale: 'zh-CN' })
await other.goto(new URL(text.slice(text.indexOf('http'))).href)
await other.waitForSelector(tid('dish-detail'))
expect((await other.textContent(tid('dish-detail'))).includes('瓶装水'), 'the copied link opens the product')
await other.close()
step('the copied link opens the product')

// ---- the messages list: "the card you just copied" ----
await page.keyboard.press('Escape')
await page.goto(BASE + '/messages')
await page.waitForSelector(tid('clip-bar'))
await page.waitForSelector(`${tid('clip-bar')} ${tid('card-item')}:has-text("瓶装水")`)
await page.screenshot({ path: `${SHOTS}/cards-messages-bar.png` })
await page.click(tid('clip-bar-x'))
await page.waitForSelector(tid('clip-bar'), { state: 'detached' })
await page.reload()
await page.waitForSelector(`${tid('inbox')}[data-ready]`)
expect(!(await page.locator(tid('clip-bar')).count()), 'a closed card stays closed')
step('the messages list shows the copied card, and × puts it away')

// ---- coupons: someone else's link says so ----
await page.goto(BASE + '/me/coupons?c=999999999')
await page.waitForSelector(tid('coupon-not-mine'))
step('someone else\'s coupon link says it is someone else\'s')

// a coupon the store gives away, when it has one
await page.goto(BASE + '/s/makati')
await page.waitForSelector('.item')
if (await page.locator(tid('claim-copy-card')).count()) {
  await page.locator(tid('claim-copy-card')).first().click()
  await page.waitForSelector(tid('clip-toast'))
  text = await clipboard()
  expect(/\/offers\?coupon=\d+/.test(text), 'the coupon card links to the offers page: ' + text)
  step(`the coupon card copies "${text}"`)
}

expect(!errors.length, 'page errors:\n' + errors.join('\n'))
await browser.close()
console.log('all card checks passed')
})().catch(e => { console.error(e); process.exit(1) })
