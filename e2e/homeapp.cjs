// The customers' app on the home screen, reminders and no signal, in a real
// browser (docs/IM_UX_DESIGN.md §7, §8):
// - customer pages carry 河马点餐's own "add to home screen" file and colour,
//   a store's own page its own name; the number of unread chats goes on the
//   icon and a new one makes a sound while the page is open;
// - the message settings: what reminders show (kept by the server), a sound,
//   Enter sends or breaks the line, the language chats are translated into,
//   what this device keeps and clearing it;
// - without signal a message waits with ⏱ under a yellow line and goes out
//   by itself when the signal is back; one the server refuses meanwhile shows
//   ❗ and can be deleted;
// - on an iPhone the messages offer the three steps to the home screen, and
//   they come once by themselves after the first message.
// Usage: BASE_URL=http://localhost:8080 node e2e/homeapp.cjs
// (needs seed data, OTP_DEV_ECHO=true and the API started with CHAT_ENGINE=own)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const conf = await (await fetch(BASE + '/api/v1/config')).json()
if (!conf.chat) { console.log('chat is not set up on this server: skipped'); return }

const browser = await chromium.launch()
const errors = []
const watch = p => {
  p.on('pageerror', e => errors.push(`pageerror: ${e.stack || e.message}`))
  p.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|ERR_INTERNET_DISCONNECTED|net::ERR/.test(m.text())) errors.push(`console: ${m.text()}`) })
}
const opts = { locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' }
const tid = id => `[data-testid=${id}]`
const step = s => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const local = '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const tail = local.slice(-4)
const msg = (p, text) => p.locator(tid('chat-msg'), { hasText: text })
const staffLogin = async (p, user) => {
  await p.goto(BASE + (/^admin/.test(user) ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
// the number on the icon, as the page set it (no real icon in a test browser)
const badgeStub = () => {
  window.__badge = null
  navigator.setAppBadge = n => { window.__badge = n; return Promise.resolve() }
  navigator.clearAppBadge = () => { window.__badge = 0; return Promise.resolve() }
}

// ---- a customer signs in on a phone ----
const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, ...opts })
await ctx.addInitScript(badgeStub)
const page = await ctx.newPage()
watch(page)
page.on('dialog', d => d.accept())
await page.goto(BASE + '/chat/makati')
await page.waitForURL(u => u.pathname === '/account/login')
await page.fill(tid('login-phone'), local)
await page.check(tid('login-agree'))
await page.click(tid('login-send'))
await page.waitForURL(u => u.pathname === '/chat/makati')
await page.waitForSelector(tid('chat-pane') + '[data-state=on]')

// ---- the home screen file ----
const head = await page.evaluate(() => ({
  manifest: document.querySelector('link[rel=manifest]')?.getAttribute('href'),
  theme: document.querySelector('meta[name=theme-color]')?.content,
}))
expect(head.manifest === '/api/v1/manifest?lang=zh' && head.theme === '#a02c20', `customer pages: ${JSON.stringify(head)}`)
const mf = await page.evaluate(h => fetch(h).then(r => r.json()), head.manifest)
expect(mf.name === '河马点餐' && mf.start_url === '/' && mf.icons.some(i => i.src === '/icons/hippo-512.png' && i.purpose === 'any') &&
  mf.icons.some(i => i.purpose === 'maskable'), `the mall's file: ${JSON.stringify(mf)}`)
const icon = await page.evaluate(() => fetch('/icons/hippo-192.png').then(r => r.ok && r.headers.get('content-type')))
expect(/png/.test(icon || ''), 'the hippo icon is served')
// a store's own page is that store (<store_no>.localhost on a development machine)
const u = new URL(BASE)
if (/^(localhost|127\.0\.0\.1)$/.test(u.hostname)) {
  const own = await ctx.newPage()
  const r = await own.goto(`${u.protocol}//10001.localhost:${u.port}/api/v1/manifest?lang=en`).catch(() => null)
  const body = r && r.ok() ? JSON.parse(await r.text()) : null
  expect(body && body.name && body.name !== 'Hippo Order', `the store's own file: ${JSON.stringify(body)}`)
  await own.close()
}
// the workbench keeps its own
const work = await ctx.newPage()
await work.goto(BASE + '/login')
expect(await work.evaluate(() => document.querySelector('meta[name=theme-color]')?.content) === '#d9480f', 'staff pages keep the workbench colour')
await work.close()
step('customer pages carry 河马点餐\'s home screen file and colour; a store\'s own page names the store')

// ---- the number on the icon, and a sound for a new message ----
await page.fill(tid('chat-input'), '你好，在吗 ' + tail)
await page.click(tid('chat-send'))
await msg(page, '你好，在吗 ' + tail).and(page.locator('[data-state=sent]')).waitFor()
await page.goto(BASE + '/messages')
await page.waitForSelector(tid('inbox') + '[data-ready=true]')
const deskCtx = await browser.newContext({ viewport: { width: 1280, height: 800 }, ...opts })
const desk = await deskCtx.newPage()
watch(desk)
await staffLogin(desk, 'owner1')
await desk.goto(BASE + '/merchant/messages')
await desk.locator(tid('chat-row'), { hasText: '你好，在吗 ' + tail }).click()
await desk.fill(tid('chat-input'), '在的，请说 ' + tail)
await desk.press(tid('chat-input'), 'Enter')
await msg(desk, '在的，请说 ' + tail).and(desk.locator('[data-state=sent]')).waitFor()
await page.waitForFunction(() => window.__badge >= 1, null, { timeout: 15000 })
expect(await page.evaluate(() => window.__ixDings) >= 1, 'a new message on an open page makes a sound')
step('a store\'s answer puts the number on the home screen icon and makes a sound on the open page')

// ---- the message settings ----
await page.goto(BASE + '/me/message-settings')
await page.waitForSelector(tid('mst-preview'))
for (const id of ['mst-push', 'mst-sound', 'mst-home', 'mst-tr-lang', 'mst-enter', 'mst-promo-on', 'mst-kept']) {
  expect(await page.locator(tid(id)).count() === 1, `the settings have ${id}`)
}
expect(await page.isChecked(tid('mst-preview')), 'reminders show what was written at first')
await page.click(tid('mst-preview'))
await page.waitForFunction(() => !document.querySelector('[data-testid=mst-preview]').disabled)
await page.reload()
await page.waitForSelector(tid('mst-preview'))
expect(!(await page.isChecked(tid('mst-preview'))), 'the server keeps "do not show what was written"')
await page.click(tid('mst-preview'))
await page.selectOption(tid('mst-tr-lang'), 'en')
expect(await page.evaluate(() => localStorage.getItem('ix-tr-lang')) === 'en', 'the language chats are translated into')
await page.selectOption(tid('mst-tr-lang'), '')
await page.click(tid('mst-enter'))
expect(await page.evaluate(() => localStorage.getItem('ix-enter')) === '0', 'Enter breaks the line now')
await page.screenshot({ path: `${SHOTS}/homeapp-settings.png`, fullPage: true })
expect(/本机存了 \d+ 个聊天/.test(await page.innerText(tid('mst-kept'))), 'what this device keeps')

// Enter breaks the line in the chat now; the button sends
await page.goto(BASE + '/chat/makati')
await page.waitForSelector(tid('chat-pane') + '[data-state=on]')
await page.fill(tid('chat-input'), '第一行')
await page.press(tid('chat-input'), 'Enter')
await page.type(tid('chat-input'), '第二行')
expect(await page.inputValue(tid('chat-input')) === '第一行\n第二行', 'Enter broke the line')
await page.click(tid('chat-send'))
await page.locator(tid('chat-msg') + '[data-state=sent]', { hasText: '第二行' }).waitFor()
await page.goto(BASE + '/me/message-settings')
await page.click(tid('mst-enter'))
expect(await page.evaluate(() => localStorage.getItem('ix-enter')) === '1', 'Enter sends again')

// clearing this device
await page.click(tid('mst-clear'))
await page.waitForSelector(tid('mst-cleared'))
expect((await page.innerText(tid('mst-kept'))).includes('本机没有存聊天记录'), 'nothing kept after clearing')
step('message settings: what reminders show, Enter, the translation language, and clearing this device')

// ---- without signal ----
await page.goto(BASE + '/chat/makati')
await page.waitForSelector(tid('chat-pane') + '[data-state=on]')
await ctx.setOffline(true)
await page.waitForSelector(tid('chat-offline'))
const waiting = '没信号时写的 ' + tail
await page.fill(tid('chat-input'), waiting)
await page.press(tid('chat-input'), 'Enter')
const w = msg(page, waiting)
await w.and(page.locator('[data-state=waiting]')).waitFor()
expect(await w.locator('[data-tick=wait]').count() === 1, 'it shows ⏱')
expect((await w.innerText()).split(waiting).length === 2, 'the words show once in the bubble')
await page.screenshot({ path: `${SHOTS}/homeapp-offline.png` })
await ctx.setOffline(false)
await w.and(page.locator('[data-state=sent]')).waitFor({ timeout: 15000 })
await page.waitForSelector(tid('chat-offline'), { state: 'detached' })
await desk.goto(BASE + '/merchant/messages')
await desk.locator(tid('chat-row'), { hasText: waiting }).waitFor({ timeout: 15000 })
expect(await page.locator(tid('chat-msg'), { hasText: waiting }).count() === 1, 'sent once')
step('without signal a message waits with ⏱ under the yellow line and goes out when the signal is back')

// refused meanwhile: the platform stopped the customer from writing
const custId = await page.evaluate(() => fetch('/api/v1/customer/me').then(r => r.json()).then(m => m.id))
const adminCtx = await browser.newContext({ ...opts })
const admin = await adminCtx.newPage()
await staffLogin(admin, 'admin')
const mute = on => admin.evaluate(([id, on]) => fetch(`/api/v1/admin/chat-customers/${id}/mute`, {
  method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'waimai-web', 'X-Session': 'admin' }, body: JSON.stringify({ muted: on }) }).then(r => r.status), [custId, on])
await ctx.setOffline(true)
await page.waitForSelector(tid('chat-offline'))
const refused = '被拒绝的这条 ' + tail
await page.fill(tid('chat-input'), refused)
await page.press(tid('chat-input'), 'Enter')
await msg(page, refused).and(page.locator('[data-state=waiting]')).waitFor()
expect(await mute(true) === 200, 'the platform mutes the customer')
await ctx.setOffline(false)
const bad = msg(page, refused).and(page.locator('[data-state=failed]'))
await bad.waitFor({ timeout: 15000 })
await page.click(tid('chat-failed-drop'))
await msg(page, refused).waitFor({ state: 'detached' })
expect(await page.evaluate(() => Object.keys(localStorage).filter(k => k.startsWith('ix.o:')).every(k => localStorage.getItem(k) === '[]')), 'nothing left waiting on the device')
await mute(false)
step('one the server refuses while it waited shows ❗ and why, and can be deleted')

// opened without signal: the built pages are kept on the device (public/sw.js),
// the chats this device kept show, and words wait (not with the development server)
if (await page.evaluate(() => !!document.querySelector('script[src^="/assets/"]') && !!navigator.serviceWorker.controller)) {
  await page.goto(BASE + '/messages')
  await page.waitForSelector(tid('inbox') + '[data-ready=true]')
  await page.goto(BASE + '/chat/makati') // its heading and messages kept
  await page.waitForSelector(tid('chat-pane') + '[data-state=on]')
  await msg(page, waiting).waitFor()
  await ctx.setOffline(true)
  await page.reload()
  await page.waitForSelector(tid('chat-offline'))
  await msg(page, waiting).waitFor()
  const later = '打开时就没信号 ' + tail
  await page.fill(tid('chat-input'), later)
  await page.press(tid('chat-input'), 'Enter')
  await msg(page, later).and(page.locator('[data-state=waiting]')).waitFor()
  await page.goto(BASE + '/messages')
  await page.waitForSelector(tid('inbox-offline'))
  await page.locator(tid('chat-row'), { hasText: '马卡蒂小馆' }).waitFor()
  await page.screenshot({ path: `${SHOTS}/homeapp-offline-inbox.png` })
  await ctx.setOffline(false)
  await desk.goto(BASE + '/merchant/messages')
  await desk.locator(tid('chat-row'), { hasText: later }).waitFor({ timeout: 20000 })
  step('opened without signal: the inbox and the chat this device kept show, and what is written goes out later')
} else console.log('development server: opening without signal is not tried')

// ---- an iPhone ----
const state = await ctx.storageState()
const ios = await browser.newContext({ ...opts, storageState: state, viewport: { width: 390, height: 844 }, deviceScaleFactor: 3, isMobile: true, hasTouch: true,
  userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1' })
const phone = await ios.newPage()
watch(phone)
await phone.evaluate(() => 0).catch(() => null)
await phone.goto(BASE + '/messages')
await phone.waitForSelector(tid('install-bar'))
expect((await phone.innerText(tid('install-bar'))).includes('添加'), 'the bar offers adding to the home screen')
await phone.click(tid('install-go'))
await phone.waitForSelector(tid('home-guide'))
await phone.screenshot({ path: `${SHOTS}/homeapp-iphone-guide.png` })
await phone.click(tid('home-guide-ok'))
await phone.waitForSelector(tid('home-guide'), { state: 'detached' })
// after the first message it comes by itself, once
await phone.evaluate(() => localStorage.removeItem('ix-home-guide'))
await phone.goto(BASE + '/chat/makati')
await phone.waitForSelector(tid('chat-pane') + '[data-state=on]')
await phone.fill(tid('chat-input'), 'iPhone 发的 ' + tail)
await phone.click(tid('chat-send'))
await phone.waitForSelector(tid('home-guide'))
await phone.click(tid('home-guide-ok'))
await phone.fill(tid('chat-input'), 'iPhone 又发一条 ' + tail)
await phone.click(tid('chat-send'))
await msg(phone, 'iPhone 又发一条 ' + tail).and(phone.locator('[data-state=sent]')).waitFor()
expect(await phone.locator(tid('home-guide')).count() === 0, 'the steps come once')
step('on an iPhone the messages offer the three steps, and they come once after the first message')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('home app ok')
})().catch(e => { console.error(e); process.exit(1) })
