// Stickers and GIFs in conversations, in a real browser against a real
// OpenIM server (docs/STICKER_DESIGN.md §13.7):
//  - a customer opens the panel, sends a hippo sticker, an emoji into the box,
//    a GIF from a category, and one from the row over the box while typing;
//  - the desk of a store with the membership (makati) sees them and answers
//    with a GIF; the label over the conversations says it is a member;
//  - a store without it (bgc) sees the GIFs locked; its owner asks the
//    platform from the lock, which fills the box of the platform support;
//  - the platform sees the ask on its page of memberships and opens it, and
//    its page of stickers lists the demo GIFs.
// Usage: BASE_URL=http://localhost:8080 node e2e/stickers.cjs
// (needs seed data with ffmpeg, OTP_DEV_ECHO=true and the API started with
// OPENIM_API_URL or CHAT_ENGINE=own; without chat set up the test says so and passes)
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
  p.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
}
const opts = { locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' }
const tid = id => `[data-testid=${id}]`
const step = s => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const local = '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const staffLogin = async (p, user) => {
  await p.goto(BASE + (/^admin/.test(user) ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
const sent = sel => `${tid('chat-msg')}[data-mine=true][data-state=sent] ${sel}`

// ---- the customer: a sticker, an emoji, a GIF, a suggestion ----
const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, ...opts })
const page = await ctx.newPage()
watch(page)
await page.goto(BASE + '/chat/makati')
await page.waitForURL(u => u.pathname === '/account/login')
await page.fill(tid('login-phone'), local)
await page.check(tid('login-agree'))
await page.click(tid('login-send'))
await page.waitForURL(u => u.pathname === '/chat/makati')
await page.waitForSelector(tid('chat-pane') + '[data-state=on]')
// the desk finds the customer's row by their account, not by the last four digits another customer may share
const me = await page.evaluate(() => fetch('/api/v1/customer/me').then(r => r.json()).then(m => m.id))
const myRow = `${tid('chat-row')}[data-customer="${me}"]`
const hello = '你好 ' + local.slice(-4)
await page.fill(tid('chat-input'), hello)
await page.click(tid('chat-send'))
await page.waitForSelector(`${tid('chat-msg')}[data-mine=true][data-state=sent]`)

await page.click(tid('chat-stickers'))
await page.waitForSelector(tid('sticker-panel'))
await page.click(tid('sticker-tab-static'))
await page.click(`${tid('sticker-group')} >> nth=0`)
const hippo = page.locator(`${tid('sticker-panel')} ${tid('sticker-cell')}[data-kind=static]`).first()
await hippo.waitFor()
await hippo.click()
await page.waitForSelector(sent(`${tid('chat-sticker')}[data-kind=static] img`))
expect(await page.locator(sent(`${tid('chat-sticker')} img`)).first().evaluate(img => img.complete && img.naturalWidth > 0), 'the sticker shows as a picture')
step('a customer opens the panel and sends a hippo sticker')

await page.click(tid('sticker-tab-emoji'))
const emo = await page.locator(tid('sticker-emoji')).first().innerText()
await page.locator(tid('sticker-emoji')).first().click()
expect((await page.inputValue(tid('chat-input'))).includes(emo), 'an emoji goes into the box, not out as a message')
expect(await page.locator(tid('sticker-panel')).count() === 1, 'the panel stays open for another emoji')
await page.fill(tid('chat-input'), '')   // the box takes the focus: the panel closes, as for the keyboard
await page.waitForSelector(tid('sticker-panel'), { state: 'detached' })
await page.click(tid('chat-stickers'))
step('an emoji goes into the box')

await page.click(tid('sticker-tab-gif'))
await page.waitForSelector(tid('sticker-cat'))
expect(await page.locator(tid('sticker-lock-bar')).count() === 0, 'customers send GIFs for free (Q2)')
await page.click(`${tid('sticker-cat')}:has-text("催单")`)
await page.waitForSelector(tid('sticker-cat-tag'))
await page.screenshot({ path: `${SHOTS}/stickers-panel-phone.png` })
await page.locator(`${tid('sticker-panel')} ${tid('sticker-cell')}[data-kind=gif]`).first().click()
await page.waitForSelector(sent(`${tid('chat-sticker')}[data-kind=gif]`))
step('the customer sends a GIF from the category "催单"')

await page.fill(tid('sticker-search'), '谢谢')
await page.waitForSelector(tid('sticker-found'))
expect(await page.locator(`${tid('sticker-found')} ${tid('sticker-cell')}`).count() > 0, 'a search for 谢谢 finds stickers')
await page.fill(tid('sticker-search'), '')
step('one search finds stickers and GIFs')

// typing a sticker's word: the row over the box; a tap sends it and the words go
await page.click(tid('chat-stickers'))
await page.waitForSelector(tid('sticker-panel'), { state: 'detached' })
const before = await page.locator(sent(tid('chat-sticker'))).count()
await page.fill(tid('chat-input'), '谢谢')
await page.waitForSelector(tid('sticker-suggest-item'))
expect(await page.locator(tid('sticker-suggest-item')).first().getAttribute('title') === '谢谢', 'the sticker named 谢谢 comes first')
await page.locator(tid('sticker-suggest-item')).first().click()
await page.waitForFunction(([sel, n]) => document.querySelectorAll(sel).length > n, [sent(tid('chat-sticker')), before])
expect(await page.inputValue(tid('chat-input')) === '', 'the words are not sent with the suggested sticker')
step('typing "谢谢" offers stickers over the box; a tap sends one instead of the words')

// ---- a member store's desk: sees them, answers with a GIF ----
const deskCtx = await browser.newContext({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 2, ...opts })
const desk = await deskCtx.newPage()
watch(desk)
await staffLogin(desk, 'owner1')
await desk.goto(BASE + '/merchant/messages')
await desk.waitForSelector(tid('messages-page'))
await desk.locator(tid('chat-row')).filter({ hasText: /\[(表情|动图)\]/ }).first().waitFor()
await desk.locator(tid('chat-row')).filter({ hasText: /\[(表情|动图)\]/ }).first().click()
await desk.waitForSelector(`${tid('chat-msg')}[data-mine=false] ${tid('chat-sticker')}[data-kind=gif]`)
await desk.waitForSelector(`${tid('chat-msg')}[data-mine=false] ${tid('chat-sticker')}[data-kind=static] img`)
expect(/商家会员 · 到/.test(await desk.locator(tid('member-tag')).innerText()), 'the label over the conversation says the store is a member')
step('the desk lists the conversation as "[表情]" and sees the stickers and the GIF')

await desk.click(tid('chat-stickers'))
await desk.click(tid('sticker-tab-gif'))
await desk.waitForSelector(tid('sticker-hot'))
expect(await desk.locator(tid('sticker-lock-bar')).count() === 0, 'a member store has no lock')
await desk.screenshot({ path: `${SHOTS}/stickers-panel-desk.png` })
await desk.locator(`${tid('sticker-hot')} ${tid('sticker-cell')}`).first().click()
await desk.waitForSelector(sent(`${tid('chat-sticker')}[data-kind=gif]`))
await page.waitForSelector(`${tid('chat-msg')}[data-mine=false] ${tid('chat-sticker')}[data-kind=gif]`)
await page.screenshot({ path: `${SHOTS}/stickers-chat-phone.png` })
step('the member store answers with a GIF and the customer gets it')

// ---- a store without the membership ----
await page.goto(BASE + '/chat/bgc')
await page.waitForSelector(tid('chat-pane') + '[data-state=on]')
await page.fill(tid('chat-input'), '在吗 ' + local.slice(-4))
await page.click(tid('chat-send'))
await page.waitForSelector(`${tid('chat-msg')}[data-mine=true][data-state=sent]`)
const bgcCtx = await browser.newContext({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 2, ...opts })
const bgc = await bgcCtx.newPage()
watch(bgc)
await staffLogin(bgc, 'owner2')
await bgc.goto(BASE + '/merchant/messages')
await bgc.locator(myRow).click()
expect((await bgc.locator(tid('member-tag')).innerText()).includes('未开通'), 'the label says the store is not a member')
await bgc.click(tid('chat-stickers'))
await bgc.click(tid('sticker-tab-static'))
await bgc.locator(`${tid('sticker-panel')} ${tid('sticker-cell')}[data-kind=static]`).first().click()
await bgc.waitForSelector(sent(`${tid('chat-sticker')}[data-kind=static]`))
expect(await bgc.locator(tid('sticker-panel')).count() === 1, 'the panel stays open after a sticker went')
await bgc.click(tid('sticker-tab-gif'))
await bgc.waitForSelector(tid('sticker-lock-bar'))
await bgc.locator(`${tid('sticker-hot')} ${tid('sticker-cell')}`).first().click()
await bgc.waitForSelector(tid('sticker-lock'))
await bgc.screenshot({ path: `${SHOTS}/stickers-lock.png` })
await bgc.click(tid('sticker-lock-ask'))
await bgc.waitForURL(u => u.pathname === '/merchant/support')
await bgc.waitForFunction(sel => (document.querySelector(sel)?.value || '').includes('商家会员'), tid('chat-input'))
step('a store without the membership sends stickers, finds GIFs locked, and its owner asks the platform')

await bgc.goto(BASE + '/merchant/membership')
await bgc.waitForSelector(tid('membership-page'))
await bgc.waitForSelector(tid('membership-asked'))
step('the owner\'s page of the membership says it was asked for')

// ---- the platform ----
const adCtx = await browser.newContext({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 2, ...opts })
const ad = await adCtx.newPage()
watch(ad)
await staffLogin(ad, 'admin')
await ad.goto(BASE + '/admin/memberships')
await ad.waitForSelector(tid('admin-memberships'))
await ad.click(tid('mbs-n-asked'))
const bgcRow = ad.locator(tid('mbs-row'), { hasText: 'BGC' }).first()
await bgcRow.waitFor()
await bgcRow.locator(tid('mbs-open')).click()
await ad.waitForSelector(tid('mbs-open-form'))
await ad.selectOption(tid('mbs-kind'), 'trial')
await ad.fill(tid('mbs-pay'), 'e2e 试用')
await ad.click(tid('mbs-open-go'))
await ad.waitForSelector(tid('mbs-done'))
await ad.screenshot({ path: `${SHOTS}/stickers-admin-memberships.png` })
step('the platform sees the ask and opens a trial')

await bgc.goto(BASE + '/merchant/messages')
await bgc.locator(myRow).click()
await bgc.waitForFunction(sel => /商家会员/.test(document.querySelector(sel)?.textContent || '') && !/未开通/.test(document.querySelector(sel)?.textContent || ''), tid('member-tag'))
await ad.click(tid('mbs-n-trial'))  // leave bgc as the seed made it
await ad.locator(tid('mbs-row'), { hasText: 'BGC' }).first().locator(tid('mbs-stop')).click()
await ad.waitForSelector(tid('mbs-stop-form'))
await ad.fill(tid('mbs-stop-reason'), 'e2e 结束')
await ad.click(tid('mbs-stop-go'))
await ad.waitForSelector(tid('mbs-stop-form'), { state: 'detached' })
step('the store is a member at once; the test ends it again')

await ad.goto(BASE + '/admin/stickers')
await ad.waitForSelector(tid('admin-stickers'))
await ad.waitForSelector(tid('stk-card'))
expect(await ad.locator(tid('stk-card')).count() >= 20, 'the platform lists the demo GIFs')
await ad.screenshot({ path: `${SHOTS}/stickers-admin.png` })
step('the platform\'s page of stickers lists the GIFs')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('stickers e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
