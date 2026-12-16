// The messages in a window on a computer (brian 2026-12-16, web/src/imPop.ts):
// - the top bar's message button opens the inbox and the conversation in a
//   window over the page, which stays where it was; a message is written there;
// - "全屏" opens the messages page at that conversation in a new tab;
// - the window goes with a click on the page, Esc and ✕, and opens again as it was;
// - the store's reply shows on the page's button while the window is hidden,
//   and reading it there takes the number off;
// - a link in the window that leaves the messages opens on the page under it;
// - the mall's message button does the same; an iPad and a phone still go to
//   the messages page, and nobody signed in to signing in.
// Usage: BASE_URL=http://localhost:8080 node e2e/impop.cjs
// (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })

const browser = await chromium.launch()
const errors = []
const watch = p => {
  p.on('pageerror', e => errors.push(`pageerror: ${e.stack || e.message}`))
  p.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
}
// in Makati, so the mall shows its stores rather than asking where one is
const opts = { locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1', geolocation: { latitude: 14.5547, longitude: 121.0244 }, permissions: ['geolocation'] }
const tid = id => `[data-testid=${id}]`
const step = s => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const local = '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const tail = local.slice(-4)
const msg = (p, text) => p.locator(tid('chat-msg'), { hasText: text })
const path = p => new URL(p.url()).pathname
const staffLogin = async (p, user) => {
  await p.goto(BASE + '/login')
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}

// ---- a customer on a computer writes to the store ----
const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2, ...opts })
const page = await ctx.newPage()
watch(page)
await page.goto(BASE + '/chat/makati')
await page.waitForURL(u => u.pathname === '/account/login')
await page.fill(tid('login-phone'), local)
await page.check(tid('login-agree'))
await page.click(tid('login-send'))
await page.waitForURL(u => u.pathname === '/chat/makati')
await page.waitForSelector(tid('chat-pane') + '[data-state=on]')
const first = '请问今天有牛肉面吗 ' + tail
await page.fill(tid('chat-input'), first)
await page.click(tid('chat-send'))
await msg(page, first).and(page.locator('[data-state=sent]')).waitFor()

// ---- the top bar's button opens the window over the orders ----
await page.goto(BASE + '/orders')
const pop = page.locator(tid('im-pop'))
const frame = page.frameLocator(tid('im-pop-frame'))
await page.click(tid('nav-messages'))
await pop.waitFor()
expect(path(page) === '/orders', `the page stays on the orders: ${page.url()}`)
expect(await page.getAttribute(tid('nav-messages'), 'aria-expanded') === 'true', 'the button says the window is open')
await frame.locator(tid('messages-two')).waitFor()
await frame.locator(tid('inbox') + '[data-ready=true]').waitFor()
expect(await frame.locator(tid('customer-nav')).count() === 0, 'the window has no red bar of its own')
const box = await pop.boundingBox(), btn = await page.locator(tid('nav-messages')).boundingBox()
expect(box && btn && box.y >= btn.y + btn.height && box.y < btn.y + btn.height + 20 && Math.abs(box.x + box.width - (btn.x + btn.width)) < 20,
  `the window hangs under the button: ${JSON.stringify({ box, btn })}`)
step('the message button opens the inbox in a window under it; the orders stay under the window')

await frame.locator(tid('chat-row'), { hasText: tail }).click()
await frame.locator(tid('chat-pane') + '[data-state=on]').waitFor()
await msg(frame, first).waitFor()
const second = '要两碗，一碗不要葱 ' + tail
await frame.locator(tid('chat-input')).fill(second)
await frame.locator(tid('chat-send')).click()
await msg(frame, second).and(frame.locator('[data-state=sent]')).waitFor()
expect(path(page) === '/orders', 'opening the conversation leaves the page as it was')
await page.screenshot({ path: `${SHOTS}/impop-window.png` })
step('the conversation opens beside the inbox in the window and a message is written there')

// ---- 全屏: the messages page at that conversation in a new tab ----
const [tab] = await Promise.all([ctx.waitForEvent('page'), page.click(tid('im-pop-full'))])
watch(tab)
await tab.waitForURL(u => u.pathname === '/chat/makati')
await tab.locator(tid('messages-two')).waitFor()
await tab.locator(tid('customer-nav')).waitFor()
await msg(tab, second).waitFor()
await pop.waitFor({ state: 'hidden' })
expect(path(page) === '/orders', 'the page under the window stays')
await tab.close()
step('全屏 opens the messages page at the open conversation in a new tab and puts the window away')

// ---- away and back, as it was ----
await page.click(tid('nav-messages'))
await pop.waitFor()
await msg(frame, second).waitFor()
expect(await frame.locator(tid('messages-two')).getAttribute('data-open') === '/chat/makati', 'the window opens again at the conversation')
await page.mouse.click(200, 700)
await pop.waitFor({ state: 'hidden' })
await page.click(tid('nav-messages'))
await pop.waitFor()
await page.keyboard.press('Escape')
await pop.waitFor({ state: 'hidden' })
await page.click(tid('nav-messages'))
await pop.waitFor()
await page.click(tid('im-pop-close'))
await pop.waitFor({ state: 'hidden' })
await page.click(tid('nav-messages'))
await pop.waitFor()
await page.click(tid('nav-messages'))
await pop.waitFor({ state: 'hidden' })
step('a click on the page, Esc, ✕ and the button again put the window away; it opens again where it was')

// ---- the store answers while the window is hidden ----
const deskCtx = await browser.newContext({ viewport: { width: 1280, height: 800 }, ...opts })
const desk = await deskCtx.newPage()
watch(desk)
await staffLogin(desk, 'owner1')
await desk.goto(BASE + '/merchant/messages')
await desk.locator(tid('chat-row'), { hasText: tail }).click()
await msg(desk, second).waitFor()
const answer = '有的，马上给您做 ' + tail
await desk.fill(tid('chat-input'), answer)
await desk.press(tid('chat-input'), 'Enter')
await msg(desk, answer).and(desk.locator('[data-state=sent]')).waitFor()
await deskCtx.close()
// the conversation in the hidden window was left open: the answer is read there
// when the window shows, so the number goes up on the page's button first
// (moving on inside the site, which keeps the window as it was)
await page.click(tid('nav-me'))
await page.waitForURL(u => u.pathname === '/me')
await page.waitForFunction(() => {
  const i = document.querySelector('[data-testid=nav-messages] i')
  return i && Number(i.textContent) > 0
}, null, { timeout: 20000 })
await page.click(tid('nav-messages'))
await pop.waitFor()
await msg(frame, answer).waitFor()
await page.waitForFunction(() => !document.querySelector('[data-testid=nav-messages] i'), null, { timeout: 20000 })
step('the store\'s answer puts a number on the button; read in the window, the number goes')

// ---- a link in the window that leaves the messages opens on the page ----
await frame.locator(tid('msg-settings')).click()
await page.waitForURL(u => u.pathname === '/me/message-settings')
await pop.waitFor({ state: 'hidden' })
step('the window\'s message settings open on the page under it, and the window goes')

// ---- the mall's button ----
await page.goto(BASE + '/')
await page.click(tid('mall-messages'))
await pop.waitFor()
await frame.locator(tid('messages-two')).waitFor()
expect(path(page) === '/', 'the mall stays under the window')
await page.screenshot({ path: `${SHOTS}/impop-mall.png` })
await page.keyboard.press('Escape')
await pop.waitFor({ state: 'hidden' })
step('the mall\'s message button opens the same window')

// ---- an iPad and a phone go to the messages page ----
await page.setViewportSize({ width: 900, height: 1100 })
await page.goto(BASE + '/orders')
await page.click(tid('nav-messages'))
await page.waitForURL(u => u.pathname === '/messages')
expect(await pop.isVisible() === false, 'no window on an iPad')
await page.setViewportSize({ width: 390, height: 844 })
await page.goto(BASE + '/')
await page.click(tid('mall-messages'))
await page.waitForURL(u => u.pathname === '/messages')
expect(await pop.isVisible() === false, 'no window on a phone')
step('an iPad and a phone still go to the messages page')

// ---- nobody signed in: signing in first ----
const anon = await browser.newContext({ viewport: { width: 1440, height: 900 }, ...opts })
const ap = await anon.newPage()
watch(ap)
await ap.goto(BASE + '/')
await ap.click(tid('mall-messages'))
await ap.waitForURL(u => u.pathname === '/account/login')
expect(await ap.locator(tid('im-pop')).count() === 0, 'no window for nobody')
step('nobody signed in is asked to sign in, as before')

expect(errors.length === 0, 'page errors:\n' + errors.join('\n'))
await browser.close()
console.log('impop: all good')
})().catch(e => { console.error(e); process.exit(1) })
