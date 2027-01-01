// Sending cards to customers, in a real browser (docs/CARD_MESSAGE_DESIGN.md
// §7, §8). Needs seed data and
// OTP_DEV_ECHO=true.
//  - "发给顾客" on an offer: a customer who just wrote gets it as an answer;
//  - "发给顾客" on a product to a customer who only ordered: it is one of the
//    store's offers, marked so, with "不再接收" under it;
//  - "不再接收", then "我的 → 消息设置" lists the store and takes it back;
//  - the store's "发送记录" and, by conditions, the dry run with who is left out;
//  - the platform's "营销发送" pauses the store, which the store then sees.
// Usage: BASE_URL=http://localhost:8080 node e2e/cardsends.cjs
const { chromium } = require('playwright')
const { customerLogin } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })

const browser = await chromium.launch()
const errors = []
const watch = p => {
  p.on('pageerror', e => errors.push(`pageerror: ${e.stack || e.message}`))
  p.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|WebSocket/i.test(m.text())) errors.push(`console: ${m.text()}`) })
  p.on('dialog', d => d.accept())
}
const opts = { locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' }
const tid = id => `[data-testid=${id}]`
const step = s => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const phoneNo = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const staffLogin = async (p, user) => {
  await p.goto(BASE + (/^admin/.test(user) ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
const phone = () => browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, ...opts })

// ---- customer A writes to the store ----
const aNo = phoneNo()
const a = await (await phone()).newPage()
watch(a)
await a.goto(BASE + '/chat/makati')
await a.waitForURL(u => u.pathname === '/account/login')
await a.fill(tid('login-phone'), aNo)
await a.check(tid('login-agree'))
await a.click(tid('login-send'))
await a.waitForURL(u => u.pathname === '/chat/makati')
await a.waitForSelector(tid('chat-pane') + '[data-state=on]')
// the desk finds A's row by her account, not by the last four digits another customer may share
const aId = await a.evaluate(() => fetch('/api/v1/customer/me').then(r => r.json()).then(m => m.id))
await a.fill(tid('chat-input'), '今天有什么优惠吗 ' + aNo.slice(-4))
await a.click(tid('chat-send'))
await a.waitForSelector(`${tid('chat-msg')}[data-mine=true][data-state=sent]`)
step('customer A writes to the store')

// ---- A sends "my location" (docs/CARD_MESSAGE_DESIGN.md §9.1), told once where it goes ----
await a.context().grantPermissions(['geolocation'])
await a.context().setGeolocation({ latitude: 14.5549, longitude: 121.0246, accuracy: 25 })
await a.click(tid('chat-plus'))
await a.click(tid('chat-plus-loc'))
await a.waitForSelector(tid('loc-privacy'))
expect((await a.innerText(tid('loc-privacy'))).includes('只发给这家店'), 'the customer is told the store alone gets it')
await a.click(tid('loc-privacy-ok'))
await a.waitForSelector(`${tid('loc-row')}[data-kind=me].on`)
await a.fill(tid('loc-note'), '能送到这里吗')
await a.click(tid('loc-send'))
await a.waitForSelector(`${tid('chat-msg')}[data-mine=true][data-state=sent] ${tid('card-loc')}[data-state=ok]`)
expect((await a.locator(tid('card-loc')).last().innerText()).includes('能送到这里吗'), 'the card has the note')
await a.screenshot({ path: `${SHOTS}/cardsends-location.png` })
step('customer A sends "my location" to the store as a card')

// ---- the last message a card whose code is slow: opened, all of it is on the screen (review 1184f67 F06…-4) ----
const slow = await (await browser.newContext({ viewport: { width: 390, height: 400 }, ...opts, serviceWorkers: 'block', storageState: await a.context().storageState() })).newPage()
watch(slow)
let held = 0
await slow.route(/\/assets\/CardMessage-[^/]*\.js/, async r => { held++; await new Promise(f => setTimeout(f, 1200)); await r.continue() })
await slow.goto(BASE + '/chat/makati')
await slow.waitForSelector(tid('chat-msg'))
expect(!(await slow.locator(tid('card-loc')).count()) && held, 'the card is not drawn yet')
await slow.waitForSelector(tid('card-loc'))
await slow.waitForFunction(() => { const l = document.querySelector('[data-testid=chat-list]'); return l.scrollHeight > l.clientHeight + 100 && l.scrollHeight - l.scrollTop - l.clientHeight < 3 }, null, { timeout: 5000 })
  .catch(async () => { throw new Error('below the screen: ' + await slow.evaluate(() => { const l = document.querySelector('[data-testid=chat-list]'); return [l.scrollHeight, l.scrollTop, l.clientHeight].join(' ') })) })
await slow.context().close()
step('opened with the card\'s code still on its way, the whole of it is on the screen')

// ---- customer B only orders, for pickup ----
const bNo = phoneNo()
const b = await (await phone()).newPage()
watch(b)
await b.goto(BASE + '/s/makati')
await b.waitForSelector('.item')
await b.click('.item:has-text("瓶装水") .stepper button.fill')
await b.click('.bottombar .btn.primary')
await customerLogin(b, bNo, { pickup: true })
await b.fill('input[autocomplete=name]', '卡片乙')
await b.click('.bottombar .btn.primary')
await b.waitForURL('**/o/**')
const bOrder = (await b.locator(tid('order-no')).innerText()).trim()
step(`customer B orders ${bOrder} without writing`)

// ---- the owner sends an offer to A: an answer, she just wrote ----
const desk = await (await browser.newContext({ viewport: { width: 1280, height: 860 }, deviceScaleFactor: 2, ...opts })).newPage()
watch(desk)
await staffLogin(desk, 'owner1')
// the store sees A's location and opens it on the map
await desk.goto(BASE + '/merchant/messages')
await desk.locator(`${tid('chat-row')}[data-customer="${aId}"]`).click()
await desk.waitForSelector(`${tid('chat-msg')}[data-mine=false] ${tid('card-loc')}[data-state=ok]`)
await desk.locator(`${tid('card-loc')} ${tid('loc-card')}`).last().click()
await desk.waitForSelector(tid('loc-view'))
expect((await desk.innerText(tid('loc-view-name'))).length > 0, 'the map page names the place')
await desk.screenshot({ path: `${SHOTS}/cardsends-location-desk.png` })
await desk.click(tid('loc-view-close'))
step('the store opens the customer\'s location on the map')
await desk.goto(BASE + '/merchant/promos')
await desk.locator(tid('promo-send')).first().click()
await desk.waitForSelector(tid('send-to'))
const aRow = desk.locator(tid('send-to-row'), { hasText: aNo.slice(-4) })
await aRow.waitFor()
expect(await aRow.getAttribute('data-would') === '', 'A just wrote: the card is an answer, not an offer')
await aRow.locator('input[type=checkbox]').check()
await desk.fill(tid('send-to-note'), '这个活动今天有效')
await desk.screenshot({ path: `${SHOTS}/cardsends-pick.png` })
await desk.click(tid('send-to-send'))
await desk.waitForSelector(tid('send-to-result'))
expect((await desk.innerText(tid('send-to-result'))).includes('已发给 1 位'), 'sent to A: ' + await desk.innerText(tid('send-to-result')))
await desk.click(tid('send-to-x'))
await a.waitForSelector(`${tid('chat-msg')}[data-mine=false] ${tid('card-promo')}`)
await a.waitForSelector(`${tid('chat-msg')}[data-mine=false]:has-text("这个活动今天有效")`)
expect(!(await a.locator(tid('card-promo-line')).count()), 'an answer is not marked as an offer')
await a.screenshot({ path: `${SHOTS}/cardsends-answer.png` })
step('"发给顾客" on an offer reaches A as an answer, with the sentence after it')

// ---- the owner sends a product to B: one of the store's offers ----
await desk.goto(BASE + '/merchant/menu')
const item = desk.locator('.mx-row', { hasText: '瓶装水' }).first()
await item.scrollIntoViewIfNeeded()   // scrolling closes the "more" menu, so first
await desk.waitForTimeout(300)
await item.locator('.op.dots').click()
await desk.click(tid('item-send'))
await desk.waitForSelector(tid('send-to'))
await desk.click(tid('send-to-search'))
await desk.fill(tid('send-to-q'), bOrder)
const bRow = desk.locator(tid('send-to-row'), { hasText: '卡片乙' })
await bRow.waitFor()
expect(await bRow.getAttribute('data-would') === 'promo', 'B never wrote: the card is one of the store\'s offers')
await bRow.locator('input[type=checkbox]').check()
await desk.screenshot({ path: `${SHOTS}/cardsends-search.png` })
await desk.click(tid('send-to-send'))
await desk.waitForSelector(tid('send-to-result'))
await desk.click(tid('send-to-x'))
step('"发给顾客" on a product finds B by the order number and counts as an offer')

// ---- B: the chat row says so, the card has "不再接收" ----
await b.goto(BASE + '/messages')
const bChat = b.locator(tid('chat-row'), { has: b.locator(tid('chat-row-promo')) }).first()
await bChat.waitFor()
await b.screenshot({ path: `${SHOTS}/cardsends-list.png` })
await bChat.click()
await b.waitForSelector(`${tid('chat-msg')}[data-mine=false] ${tid('card-item')}:has-text("瓶装水")`)
await b.waitForSelector(tid('card-promo-line'))
await b.screenshot({ path: `${SHOTS}/cardsends-offer.png` })
await b.click(tid('card-no-more'))
await b.waitForSelector('text=可以在“我的 → 消息设置”里恢复')
step('B sees the offer marked as such, and says "不再接收"')

await b.goto(BASE + '/me/message-settings')
const opt = b.locator(tid('mst-optout')).first()
await opt.waitFor()
expect(await b.locator(tid('mst-promo-on')).isChecked(), 'offers from other stores stay on')
await b.screenshot({ path: `${SHOTS}/cardsends-settings.png` })
await opt.locator(tid('mst-restore')).click()
await b.waitForSelector(tid('mst-optouts-none'))
step('"消息设置" lists the store, and "恢复接收" takes it back')

// ---- the store's "发送记录" ----
const listed = desk.waitForResponse(r => /\/merchant\/branches\/\d+\/card-sends$/.test(new URL(r.url()).pathname))
await desk.goto(BASE + '/merchant/card-sends')
const bid = new URL((await listed).url()).pathname.match(/branches\/(\d+)/)[1]
await desk.waitForSelector(tid('cs-row'))
expect(await desk.locator(tid('cs-row')).count() >= 2, 'both sendings are listed')
await desk.locator(tid('cs-detail')).first().click()
await desk.waitForSelector(`${tid('cs-target')}:has-text("卡片乙")`)
await desk.screenshot({ path: `${SHOTS}/cardsends-records.png` })
step('"发送记录" lists both, with who got the latest')

// ---- by conditions: the dry run says who is left out and why ----
await desk.goto(BASE + '/merchant/promos')
await desk.locator(tid('promo-send')).first().click()
await desk.click(tid('send-to-target'))
await desk.waitForSelector(tid('send-to-count'))
await desk.selectOption(tid('send-to-f-order'), '7')
await desk.waitForSelector(`${tid('send-to-count')}:has-text("符合条件")`)
await desk.screenshot({ path: `${SHOTS}/cardsends-target.png` })
expect(await desk.locator(tid('send-to-quota')).count() === 1, 'today\'s number is shown')
await desk.click(tid('send-to-x'))
step('by conditions, the dry run counts who would get it and who is left out')

// ---- the platform pauses the store; the store sees it ----
const adm = await (await browser.newContext({ viewport: { width: 1280, height: 860 }, deviceScaleFactor: 2, ...opts })).newPage()
watch(adm)
await staffLogin(adm, 'admin')
await adm.goto(BASE + '/admin/card-sends')
await adm.waitForSelector(tid('acs-settings'))
const row = `${tid('acs-store')}[data-branch="${bid}"]`   // the owner's store
await adm.waitForSelector(row)
if (await adm.locator(`${row} ${tid('acs-lift')}`).count()) {   // paused already (the brake, an earlier run)
  await adm.click(`${row} ${tid('acs-lift')}`)
  await adm.waitForSelector(`${row} ${tid('acs-pause')}`)
}
await adm.click(`${row} ${tid('acs-pause')}`)
await adm.fill(tid('acs-pause-days'), '1')
await adm.fill(tid('acs-pause-note'), 'e2e 暂停')
await adm.click(tid('acs-pause-ok'))
await adm.waitForSelector(`${row} ${tid('acs-paused')}`)
await adm.screenshot({ path: `${SHOTS}/cardsends-admin.png` })
step('the platform pauses a store\'s sending')

await desk.goto(BASE + '/merchant/card-sends')
await desk.waitForSelector(`${tid('cs-paused')}:has-text("e2e 暂停")`)
await desk.screenshot({ path: `${SHOTS}/cardsends-paused.png` })
await adm.click(`${row} ${tid('acs-lift')}`)
await adm.waitForSelector(`${row} ${tid('acs-pause')}`)
step('the store sees the pause and why, and the platform lifts it')

expect(!errors.length, 'page errors:\n' + errors.join('\n'))
await browser.close()
console.log('all card sending checks passed')
})().catch(e => { console.error(e); process.exit(1) })
