// Read receipts (docs/READ_RECEIPT_DESIGN.md, first batch): a customer who
// opens 18 new messages has read only the ones on screen, the rest when they
// scroll down; the store's ticks say 已读 / 未读; a long press says when it was
// read, and only "已读" once the customer hides when they are online; the
// store marks a conversation unread for everyone and reads all; the customer's
// second page loses its red number when the first reads; 全部标为已读 in the
// inbox; the platform's 所有会话 says when each side read.
// Usage: BASE_URL=http://localhost:8080 node e2e/readreceipt.cjs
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
const mine = `${tid('chat-msg')}[data-mine=true]`
const theirs = `${tid('chat-msg')}[data-mine=false]`
// the grey line on top of a message's menu, once it has come
async function receiptOf(p, bubble) {
  await bubble.click({ button: 'right' })
  const line = p.locator(tid('msg-receipt'))
  await p.waitForFunction(sel => { const e = document.querySelector(sel); return e && !/正在查看/.test(e.textContent) }, tid('msg-receipt'))
  const text = (await line.innerText()).trim()
  await p.keyboard.press('Escape')
  await p.locator(tid('msg-menu')).waitFor({ state: 'detached' })
  return text
}

// ---- a customer writes, then leaves the chat ----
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
const hello = '已读测试 ' + local.slice(-4)
await page.fill(tid('chat-input'), hello)
await page.click(tid('chat-send'))
await page.waitForSelector(`${mine}[data-state=sent]`)
await page.goto(BASE + '/me')

// ---- the store answers with 30 messages: 未读 after each ----
const deskCtx = await browser.newContext({ viewport: { width: 1280, height: 800 }, ...opts })
const desk = await deskCtx.newPage()
watch(desk)
await staffLogin(desk, 'owner1')
await desk.goto(BASE + '/merchant/messages')
const row = desk.locator(tid('chat-row'), { hasText: hello })
await row.waitFor()
const rowSel = `${tid('chat-row')}[data-customer="${await row.getAttribute('data-customer')}"]`
await row.click()
await desk.waitForSelector(`${theirs}:has-text("${hello}")`)
const N = 18 // a side may send 20 a minute (chatRate): two more come below
for (let i = 1; i <= N; i++) {
  await desk.fill(tid('chat-input'), `第 ${i} 条：今天的特价商品 ${local.slice(-4)}`)
  await desk.press(tid('chat-input'), 'Enter')
  await desk.waitForFunction(([sel, n]) => document.querySelectorAll(sel).length >= n, [`${mine}[data-state=sent]`, i])
}
const words = await desk.locator(`${mine} ${tid('msg-read-word')}`).allInnerTexts()
expect(words.length === N && words.every(w => w === '未读'), `the desk's ticks say 未读: ${words.join(',')}`)
expect(await desk.locator(`${rowSel} ${tid('row-tick')}[data-tick=sent]`).count() === 1, 'the row says ✓: the customer has not read the last one')
step('the store sends 18 messages; each says ✓ 未读 after its ticks, the row ✓')

// ---- the customer opens the chat at the first new one: only those on screen are read ----
await page.goto(BASE + '/chat/makati')
await page.waitForSelector(tid('chat-new-line'))
await desk.waitForFunction(sel => document.querySelectorAll(sel).length > 0, `${mine} [data-tick=read]`, { timeout: 15000 })
await page.waitForTimeout(2500) // a second report, if there were one to come
const some = await desk.locator(`${mine} [data-tick=read]`).count()
expect(some > 0 && some < N, `only what the customer saw is read: ${some} of ${N}`)
const readWords = await desk.locator(`${mine} ${tid('msg-read-word')}`).allInnerTexts()
expect(readWords.filter(w => w === '已读').length === some && readWords.filter(w => w === '未读').length === N - some, `已读 and 未读 by the ticks: ${readWords.join(',')}`)
await desk.screenshot({ path: `${SHOTS}/readreceipt-half.png` })
step(`opening at the first new message reads what is on screen: ${some} of ${N} say 已读 at the store`)

await page.locator(tid('chat-list')).evaluate(el => { el.scrollTop = el.scrollHeight })
await desk.waitForFunction(([sel, n]) => document.querySelectorAll(sel).length === n, [`${mine} [data-tick=read]`, N], { timeout: 15000 })
await desk.waitForSelector(`${rowSel} ${tid('row-tick')}[data-tick=read]`)
step('scrolled to the bottom, all 18 are 已读 and the row ✓✓')

// ---- the ❤ button (§9): the customer reacts to the store's first message, out of the desk's sight ----
await desk.setViewportSize({ width: 1280, height: 560 })
await desk.locator(tid('chat-list')).evaluate(el => { el.scrollTop = el.scrollHeight })
const firstOut = desk.locator(mine, { hasText: '第 1 条：' })
expect(!(await firstOut.evaluate(el => { const r = el.getBoundingClientRect(), b = el.closest('[data-testid=chat-list]').getBoundingClientRect(); return r.bottom > b.top && r.top < b.bottom })),
  'the store\'s first message is out of sight at the bottom')
await page.locator(theirs, { hasText: '第 1 条：' }).click({ button: 'right' })
await page.click(`${tid('msg-react')}[data-e="👍"]`)
const heart = desk.locator(tid('jump-reacts'))
await heart.waitFor({ timeout: 15000 })
expect(await heart.getAttribute('data-n') === '1', 'one message with a reaction not seen')
expect(!(await desk.locator(`${rowSel} ${tid('chat-row-unread')}`).count()), 'a reaction is not unread')
await desk.screenshot({ path: `${SHOTS}/readreceipt-heart.png` })
await heart.click()
await heart.waitFor({ state: 'detached', timeout: 10000 })
// another reaction to the bubble the desk is still looking at is seen as it
// comes: the button showed 1 until the pointer left and came back (review
// 21f1e0c F10a-8)
await desk.waitForSelector(`${tid('msg-react-pill')}[data-e="👍"]`) // the pills sit under the bubble, not in it
await firstOut.hover() // the desk's pointer on the bubble: looked at, whichever window the test last used
await desk.waitForTimeout(1200) // past the moment the pointer coming in is itself a look at what is on screen
await page.locator(theirs, { hasText: '第 1 条：' }).click({ button: 'right' })
await page.click(`${tid('msg-react')}[data-e="❤️"]`)
await desk.waitForSelector(`${tid('msg-react-pill')}[data-e="❤️"]`, { timeout: 15000 })
await desk.waitForTimeout(2500)
expect(await desk.locator(tid('jump-reacts')).count() === 0, 'a second reaction to the bubble on screen is seen too')
await desk.waitForTimeout(1500) // told the server a moment later
await desk.reload()
await desk.waitForSelector(`${mine}[data-state=sent]`)
await desk.locator(tid('chat-list')).evaluate(el => { el.scrollTop = el.scrollHeight })
await desk.waitForTimeout(1500)
expect(await desk.locator(tid('jump-reacts')).count() === 0, 'seen once, it stays seen after a reload')
await desk.setViewportSize({ width: 1280, height: 800 })
step('the customer reacts to the store\'s first message out of the desk\'s sight: a ❤ 1 button over ↓ goes to it, seen, gone, also after a reload')

// ---- when: a long press ----
const deskLine = await receiptOf(desk, desk.locator(mine).last())
expect(/^已读 今天 \d{2}:\d{2}$/.test(deskLine), `the store's menu says when the customer read it: ${deskLine}`)
const seenLine = await receiptOf(desk, desk.locator(theirs, { hasText: hello }))
expect(/看过 今天 \d{2}:\d{2}$/.test(seenLine), `the store's menu says who at the store read the customer's message: ${seenLine}`)
const custLine = await receiptOf(page, page.locator(mine, { hasText: hello }))
expect(/^已读 今天 \d{2}:\d{2}$/.test(custLine), `the customer's menu says when the store read it, never who: ${custLine}`)
await desk.locator(mine).last().click({ button: 'right' })
await desk.waitForFunction(sel => { const e = document.querySelector(sel); return e && /^已读 /.test(e.textContent) }, tid('msg-receipt'))
await desk.screenshot({ path: `${SHOTS}/readreceipt-menu.png` })
await desk.keyboard.press('Escape')
step('a long press says 已读 今天 hh:mm; the store also sees who of them read; the customer never sees who')

// ---- the customer hides when they are online: the store sees only 已读 ----
const sets = await ctx.newPage()
watch(sets)
await sets.goto(BASE + '/me/message-settings')
await sets.waitForSelector(`${tid('mst-online')}:checked`)
expect((await sets.textContent('body')).includes('显示我的在线状态和已读时间'), 'the switch says it is about the read time too')
let put = sets.waitForResponse(r => r.url().endsWith('/customer/message-settings') && r.request().method() === 'PUT')
await sets.uncheck(tid('mst-online'))
await put
const hiddenLine = await receiptOf(desk, desk.locator(mine).last())
expect(hiddenLine === '已读', `a customer who hides it: only 已读: ${hiddenLine}`)
put = sets.waitForResponse(r => r.url().endsWith('/customer/message-settings') && r.request().method() === 'PUT')
await sets.check(tid('mst-online'))
await put
await sets.close()
step('the customer turns off 显示我的在线状态和已读时间: the store reads only 已读')

// ---- 标为未读 for the whole store, gone when someone opens it ----
await desk.click(rowSel, { button: 'right' })
await desk.click(tid('chat-row-mark'))
await desk.waitForSelector(`${rowSel}[data-marked] ${tid('chat-row-marked')}`)
expect(!(await desk.url()).includes('c='), 'marked from the list, the conversation is left')
await desk.waitForSelector(tid('pill-unread'))
await desk.screenshot({ path: `${SHOTS}/readreceipt-marked.png` })
await desk.click(rowSel)
await desk.waitForSelector(`${rowSel}[data-marked]`, { state: 'detached', timeout: 15000 })
step('标为未读 puts a red dot on the row; opening the conversation takes it away')

// ---- 全部标为已读 (the owner may) ----
await desk.click(tid('chat-back')).catch(() => null)
await desk.goto(BASE + '/merchant/messages')
await desk.waitForSelector(rowSel)
const more = '还有一件事 ' + local.slice(-4)
await page.fill(tid('chat-input'), more)
await page.click(tid('chat-send'))
await desk.waitForSelector(`${rowSel} ${tid('chat-row-unread')}`)
desk.once('dialog', d => d.accept())
await desk.click(tid('chat-read-all'))
await desk.waitForSelector(`${rowSel} ${tid('chat-row-unread')}`, { state: 'detached' })
await desk.waitForSelector(tid('chat-read-all-done'))
await page.waitForSelector(`${mine}:has-text("${more}") ${tid('chat-read')}`, { timeout: 15000 })
step('全部标为已读 reads every conversation; the customer sees ✓✓ on what they wrote')

// ---- the customer's second page: read on one, gone on the other ----
await page.goto(BASE + '/me')
const inbox = await ctx.newPage()
watch(inbox)
await inbox.goto(BASE + '/messages')
await inbox.waitForSelector(tid('inbox') + '[data-ready=true]')
await desk.click(rowSel)
await desk.waitForSelector(`${theirs}:has-text("${more}")`)
await desk.fill(tid('chat-input'), '好的，记下了')
await desk.press(tid('chat-input'), 'Enter')
const storeRow = `${tid('chat-row')}[data-slug=makati]`
await inbox.waitForSelector(`${storeRow} ${tid('chat-row-unread')}`, { timeout: 15000 })
await page.goto(BASE + '/chat/makati')
await page.waitForSelector(`${theirs}:has-text("好的，记下了")`)
// heard on the stream at once, not by the list's read every 30 seconds
await inbox.waitForSelector(`${storeRow} ${tid('chat-row-unread')}`, { state: 'detached', timeout: 8000 })
step('read on one page, the other page\'s red number goes at once')

// ---- 全部标为已读 in the customer's inbox ----
await page.goto(BASE + '/me')
await desk.fill(tid('chat-input'), '明天见')
await desk.press(tid('chat-input'), 'Enter')
await inbox.waitForSelector(`${storeRow} ${tid('chat-row-unread')}`, { timeout: 15000 })
await inbox.click(`${tid('inbox-filter')}[data-filter=unread]`)
let asked = ''
inbox.once('dialog', d => { asked = d.message(); void d.accept() })
await inbox.click(tid('inbox-read-all'))
if (!/\u4e00|[\u4e00-\u9fff]{4}/.test(asked) || /rcp\./.test(asked)) throw new Error('it asks in words first: ' + asked)
await inbox.waitForSelector(`${storeRow} ${tid('chat-row-unread')}`, { state: 'detached' })
await desk.waitForFunction(sel => { const ms = document.querySelectorAll(sel); const m = ms[ms.length - 1]; return m && m.querySelector('[data-tick=read]') }, mine, { timeout: 15000 })
await inbox.screenshot({ path: `${SHOTS}/readreceipt-inbox.png` })
step('全部标为已读 in the inbox: the number goes and the store sees 已读')

// ---- the platform's 所有会话: both sides' reading ----
const adminCtx = await browser.newContext({ viewport: { width: 1280, height: 800 }, ...opts })
const admin = await adminCtx.newPage()
watch(admin)
await staffLogin(admin, 'admin')
await admin.goto(BASE + '/admin/chats')
await admin.waitForSelector(tid('admin-chats'))
await admin.fill(tid('ax-search'), local)
await admin.waitForFunction(sel => document.querySelectorAll(sel).length === 1, tid('ax-row'))
await admin.click(tid('ax-row'))
await admin.waitForSelector(tid('view-reason'))
await admin.click(tid('view-reason-report'))
await admin.click(tid('view-reason-open'))
await admin.waitForSelector(`${tid('ax-msg')}:has-text("${hello}")`)
const custRead = await admin.locator(`${tid('ax-msg')}[data-sender=customer]`, { hasText: hello }).locator(tid('ax-read')).innerText()
expect(/^门店 .+ 看过 /.test(custRead), `the platform sees who at the store read the customer's message: ${custRead}`)
const storeRead = await admin.locator(`${tid('ax-msg')}[data-sender=store]`).last().locator(tid('ax-read')).innerText()
expect(/^顾客 已读 /.test(storeRead), `the platform sees when the customer read: ${storeRead}`)
await admin.screenshot({ path: `${SHOTS}/readreceipt-admin.png` })
step('the platform\'s 所有会话 says under each message when the other side read it, and at the store who')

expect(!errors.length, 'browser errors:\n' + errors.join('\n'))
await browser.close()
console.log('read receipts e2e passed')
})().catch(async e => { console.error(e); process.exit(1) })
