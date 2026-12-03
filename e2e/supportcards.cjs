// The platform's support sends cards, in a real browser
// (docs/CARD_MESSAGE_DESIGN.md §7.4). Needs chat (OPENIM_API_URL or CHAT_ENGINE=own),
// seed data and OTP_DEV_ECHO=true.
//  - a customer writes to platform support;
//  - the platform finds a store in its drawer and sends one of its products;
//  - it gives a platform coupon from a manual batch: the coupon is in the
//    customer's account before the card is sent, and a second time says the
//    customer has it already;
//  - the customer sees "已放入你的账户" and the card leads to the coupon.
// Usage: BASE_URL=http://localhost:5173 node e2e/supportcards.cjs
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const conf = await (await fetch(BASE + '/api/v1/config')).json()
if (!conf.chat) { console.log('chat is not set up on this server (OPENIM_API_URL or CHAT_ENGINE=own): skipped'); return }

const browser = await chromium.launch()
const errors = []
const watch = p => {
  p.on('pageerror', e => errors.push(`pageerror: ${e.stack || e.message}`))
  p.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|WebSocket/i.test(m.text())) errors.push(`console: ${m.text()}`) })
}
const opts = { locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' }
const tid = id => `[data-testid=${id}]`
const step = s => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const phoneNo = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
// the back office's own requests, as its pages make them
const adminApi = (p, method, path, body) => p.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, credentials: 'same-origin',
    headers: { 'X-Requested-With': 'waimai-web', 'X-Session': 'admin', 'Content-Type': 'application/json' }, body: body ? JSON.stringify(body) : undefined })
  return r.json()
}, [method, path, body])

// ---- a customer writes to platform support ----
const cNo = phoneNo()
const c = await (await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, ...opts })).newPage()
watch(c)
await c.goto(BASE + '/me/support/chat')
await c.waitForURL(u => u.pathname === '/account/login')
await c.fill(tid('login-phone'), cNo)
await c.check(tid('login-agree'))
await c.click(tid('login-send'))
await c.waitForURL(u => u.pathname === '/me/support/chat')
await c.waitForSelector(tid('chat-pane') + '[data-state=on]')
await c.fill(tid('chat-input'), '有没有推荐的店 ' + cNo.slice(-4))
await c.click(tid('chat-send'))
await c.waitForSelector(`${tid('chat-msg')}[data-mine=true][data-state=sent]`)
const me = await c.evaluate(() => fetch('/api/v1/customer/me', { credentials: 'same-origin', headers: { 'X-Requested-With': 'waimai-web' } }).then(r => r.json()))
const party = 'c_' + me.id
step('a customer writes to platform support')

// ---- the platform answers with a store's product ----
const adm = await (await browser.newContext({ viewport: { width: 1280, height: 860 }, deviceScaleFactor: 2, ...opts })).newPage()
watch(adm)
await adm.goto(BASE + '/admin/login')
await adm.fill('input[autocomplete=username]', 'admin')
await adm.fill('input[type=password]', 'demo1234')
await adm.click('button.primary')
await adm.waitForURL(u => !/\/login$/.test(u.pathname))
const batch = (await adminApi(adm, 'POST', '/admin/coupons', { name: 'e2e 补偿券', value: 2000, valid_days: 7, source: 'manual', country_code: 'PH' })).id
expect(batch > 0, 'a manual platform batch')
await adm.goto(BASE + '/admin/support?party=' + party)
await adm.waitForSelector(tid('chat-pane') + '[data-state=on]')
await adm.click(tid('chat-plus'))
await adm.click(tid('chat-plus-item'))
await adm.waitForSelector(`${tid('card-tab-store')}.on`)
await adm.fill(tid('card-search'), 'makati')
// the search runs on the server: every store listed is the one asked for
await adm.waitForFunction(() => {
  const rows = [...document.querySelectorAll('[data-testid=card-pick][data-kind=store]')]
  return rows.length > 0 && rows.every(r => r.textContent.includes('马卡蒂'))
})
// 马卡蒂小馆, not the foot spa of the same street: it sells products
await adm.locator(`.cp-pickline:has(${tid('card-pick')}:has-text("马卡蒂小馆")) ${tid('card-pick-items')}`).first().click()
await adm.waitForSelector(tid('card-store-on'))
await adm.waitForSelector(`${tid('card-pick')}[data-kind=item]`)
await adm.screenshot({ path: `${SHOTS}/supportcards-drawer.png` })
await adm.locator(`${tid('card-pick')}[data-kind=item]:not(.dis)`).first().click()
await adm.click(tid('card-send'))
await adm.waitForSelector(`${tid('chat-msg')}[data-mine=true][data-state=sent] ${tid('card-item')}`)
step('the platform finds a store and sends one of its products')

// ---- and gives a platform coupon ----
await adm.click(tid('chat-plus'))
await adm.click(tid('chat-plus-pcoupon'))
await adm.waitForSelector(tid('card-pc-note'))
await adm.click(`${tid('card-pick')}[data-kind=pcoupon][data-id="${batch}"]`)
expect((await adm.textContent(tid('card-send'))).includes('放进账户'), 'the button says the coupon goes into the account')
await adm.click(tid('card-send'))
await adm.waitForSelector(`${tid('chat-msg')}[data-mine=true][data-state=sent] ${tid('card-pcoupon')}`)
expect((await adm.locator(tid('card-pcoupon-in')).last().innerText()).includes('已放入顾客账户'), 'the platform sees it is in their account')
await adm.screenshot({ path: `${SHOTS}/supportcards-admin.png` })
// a second time: the customer has it already, and nothing is sent
await adm.click(tid('chat-plus'))
await adm.click(tid('chat-plus-pcoupon'))
await adm.click(`${tid('card-pick')}[data-kind=pcoupon][data-id="${batch}"]`)
await adm.click(tid('card-send'))
await adm.waitForSelector(`${tid('card-picker')} .banner:has-text("已经有这张券")`)
await adm.click(tid('card-picker-close'))
expect(await adm.locator(`${tid('chat-msg')} ${tid('card-pcoupon')}`).count() === 1, 'one coupon card only')
step('it gives a platform coupon once, and the card says it is in the account')

// ---- the customer sees it in their account ----
await c.waitForSelector(`${tid('chat-msg')}[data-mine=false] ${tid('card-pcoupon')}`)
expect((await c.locator(tid('card-pcoupon-in')).last().innerText()).includes('已放入你的账户'), 'the customer is told it is in their account')
await c.waitForSelector(`${tid('chat-msg')}[data-mine=false] ${tid('card-item')}`)
await c.screenshot({ path: `${SHOTS}/supportcards-customer.png` })
await c.click(tid('card-pcoupon-look'))
await c.waitForURL(u => u.pathname === '/me/coupons' && /^\d+$/.test(u.searchParams.get('c') ?? ''))
await c.waitForSelector(`${tid('my-coupon')}:has-text("e2e 补偿券")`)
step('the customer sees the card and finds the coupon in their account')

await adminApi(adm, 'POST', `/admin/coupons/${batch}/status`, { status: 'ended' })
expect(!errors.length, 'page errors:\n' + errors.join('\n'))
await browser.close()
console.log('all support card checks passed')
})().catch(e => { console.error(e); process.exit(1) })
