// Who of the team saw it, and 已读未回 (docs/READ_RECEIPT_DESIGN.md §6.1,
// §6.2, §10): a customer asks the store and the platform's support one thing
// each; at the store's desk and at the platform's the line under the question
// says who of them saw it and when, the panel beside says who read and how far
// the customer read; nobody answers, and 3 minutes later (in opening hours)
// both lists say 已读未回 with who saw it, count them and filter them; 不用回
// takes it away. The customer sees only "read", never who.
// Usage: BASE_URL=http://localhost:8080 node e2e/readdesk.cjs
// (needs seed data and OTP_DEV_ECHO=true; waits those 3 minutes)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { deskTab } = require('./lib.cjs')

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
const opts = { locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' }
const tid = id => `[data-testid=${id}]`
const step = s => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const local = '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const tail = local.slice(-4)
const staffLogin = async (p, user) => {
  await p.goto(BASE + (/^admin/.test(user) ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
const mine = `${tid('chat-msg')}[data-mine=true]`
const theirs = `${tid('chat-msg')}[data-mine=false]`
// the line "小林 看过 12:35" stands right under the message with these words
const seenUnder = (p, words) => p.waitForFunction(([sel, words]) => {
  const ms = [...document.querySelectorAll(sel)], m = ms.find(x => x.textContent.includes(words))
  const line = document.querySelector('[data-testid=chat-seen]')
  return !!m && !!line && /看过 \d\d:\d\d$/.test(line.textContent.trim()) && !!(m.compareDocumentPosition(line) & Node.DOCUMENT_POSITION_FOLLOWING)
}, [theirs, words], { timeout: 15000 })

// ---- a customer asks the store, and the platform's support ----
const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, ...opts })
const page = await ctx.newPage()
watch(page)
await page.goto(BASE + '/chat/makati')
await page.waitForURL(u => u.pathname === '/account/login')
await page.fill(tid('login-phone'), local)
await page.check(tid('login-agree'))
await page.click(tid('login-send'))
await page.waitForURL(u => u.pathname === '/chat/makati')
await page.waitForSelector(tid('chat-pane') + '[data-state=on]')
const ask = '几点能到？' + tail
await page.fill(tid('chat-input'), ask)
await page.click(tid('chat-send'))
await page.waitForSelector(`${mine}[data-state=sent]`)
await page.goto(BASE + '/me/support/chat')
await page.waitForSelector(tid('chat-pane') + '[data-state=on]')
const help = '退款什么时候到账？' + tail
await page.fill(tid('chat-input'), help)
await page.click(tid('chat-send'))
await page.waitForSelector(`${mine}[data-state=sent]`)
step('a customer asks the store, and the platform\'s support')

// ---- the store sees it: who of them, when ----
const desk = await (await browser.newContext({ viewport: { width: 1440, height: 860 }, ...opts })).newPage()
watch(desk)
await staffLogin(desk, 'owner1')
await desk.goto(BASE + '/merchant/messages')
const row = desk.locator(tid('chat-row'), { hasText: ask })
await row.waitFor()
const rowSel = `${tid('chat-row')}[data-customer="${await row.getAttribute('data-customer')}"]`
await row.click()
await desk.waitForSelector(`${theirs}:has-text("${ask}")`)
await seenUnder(desk, ask)
const deskSeen = Date.now()
await desk.waitForFunction(words => document.querySelector('[data-testid=desk-read-step]')?.textContent.includes(words), ask, { timeout: 15000 })
expect((await desk.locator(tid('desk-read-peer')).innerText()).includes('还没读过'), 'the store has written nothing the customer could read')
await desk.screenshot({ path: `${SHOTS}/readdesk-store.png` })
step('under the question the store sees who of them saw it and when; the panel says who read and how far the customer read')

// ---- so does the platform ----
const admin = await (await browser.newContext({ viewport: { width: 1440, height: 860 }, ...opts })).newPage()
watch(admin)
await staffLogin(admin, 'admin')
await admin.goto(BASE + '/admin/support')
await admin.waitForSelector(tid('admin-support'))
await admin.fill(tid('as-search'), local)
const arow = admin.locator(tid('as-row'), { hasText: help })
await arow.waitFor()
const party = await arow.getAttribute('data-party')
const arowSel = `${tid('as-row')}[data-party="${party}"]`
await arow.click()
await admin.waitForSelector(`${theirs}:has-text("${help}")`)
await seenUnder(admin, help)
await admin.waitForFunction(words => document.querySelector('[data-testid=desk-read-step]')?.textContent.includes(words), help, { timeout: 15000 })
await admin.screenshot({ path: `${SHOTS}/readdesk-platform.png` })
step('the platform\'s support desk too: which administrator saw it, and the panel')

// the customer sees only that it was read
await page.waitForSelector(`${mine}:has-text("${help}") [data-tick=read]`, { timeout: 15000 })
expect(await page.locator(tid('chat-seen')).count() === 0, 'no "看过" line on the customer\'s side')
step('the customer sees ✓✓, never who')

// ---- nobody answers: 已读未回 three minutes later ----
await desk.goto(BASE + '/merchant/messages')
await desk.waitForSelector(rowSel)
console.log(`  (waiting for 3 minutes to pass since it was seen: ${Math.max(0, Math.round((deskSeen + 180000 - Date.now()) / 1000))} s)`)
await desk.waitForSelector(`${rowSel} ${tid('chat-row-waiting')}`, { timeout: 270000 })
expect(/^已读未回 \d+ 分钟$/.test((await desk.locator(`${rowSel} ${tid('chat-row-waiting')}`).innerText()).trim()), 'the amber tag says how long')
expect((await desk.locator(`${rowSel} ${tid('chat-row-seen-by')}`).innerText()).includes('看过'), 'and who saw it')
await desk.waitForSelector(tid('pill-waiting'))
await deskTab(desk, 'chat-f-waiting')
await desk.waitForSelector(`${rowSel} ${tid('chat-row-waiting')}`)
await desk.screenshot({ path: `${SHOTS}/readdesk-waiting.png` })
await desk.click(`${rowSel} ${tid('chat-row-skip')}`)
await desk.waitForSelector(rowSel, { state: 'detached', timeout: 15000 })
await deskTab(desk, 'chat-f-all')
await desk.waitForSelector(rowSel)
expect(await desk.locator(`${rowSel} ${tid('chat-row-waiting')}`).count() === 0, '不用回 takes the tag away')
step('3 minutes later the store\'s row says 已读未回 and who saw it, the page counts them; 不用回 takes it away')

await admin.goto(BASE + '/admin/support')
await admin.fill(tid('as-search'), local)
await admin.waitForSelector(`${arowSel} ${tid('as-row-waiting')}`, { timeout: 60000 })
await admin.click(tid('as-waiting'))
await admin.waitForSelector(`${arowSel} ${tid('as-row-waiting')}`)
await admin.click(`${arowSel} ${tid('as-row-skip')}`)
await admin.waitForSelector(arowSel, { state: 'detached', timeout: 15000 })
step('and at the platform\'s support desk: 已读未回, its filter, 不用回')

// the customer writes again: it waits again once seen
await page.fill(tid('chat-input'), '麻烦尽快' + tail)
await page.click(tid('chat-send'))
await page.waitForSelector(`${mine}:has-text("麻烦尽快${tail}")[data-state=sent]`)
await admin.click(tid('as-waiting'))
await admin.waitForSelector(arowSel)
await admin.click(arowSel)
await seenUnder(admin, '麻烦尽快' + tail)
step('the customer writes again: the line moves under the new message')

expect(!errors.length, 'browser errors:\n' + errors.join('\n'))
await browser.close()
console.log('read desk e2e passed')
})().catch(async e => { console.error(e); process.exit(1) })
