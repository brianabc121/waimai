// A message's menu, quoting, reactions and recalling, in a real browser
// (docs/IM_UX_DESIGN.md §6.6–§6.9): the store quotes the customer's message
// from the desk, the customer goes to the quoted message and reacts to the
// answer, takes a message back and gets its words back in the box; the desk
// sees the reaction and "顾客撤回了一条消息", the platform still reads the
// words, marked recalled. On a server with ffmpeg the customer sends two voice
// messages (§6.11): the desk sees them not played yet, plays the first at
// 1.5×, and the second goes on by itself.
// Usage: BASE_URL=http://localhost:8080 node e2e/msgactions.cjs
// (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })

// a microphone that plays a tone, and sound that may start by itself (the next voice message)
const browser = await chromium.launch({ args: ['--use-fake-device-for-media-stream', '--use-fake-ui-for-media-stream', '--autoplay-policy=no-user-gesture-required'] })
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
const msg = (p, text) => p.locator(tid('chat-msg'), { hasText: text })

// ---- the customer writes two messages ----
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
// a store's own account carries the "商家" badge, by the kind of conversation (§12.5)
expect(await page.locator(`${tid('chat-who')} ${tid('merchant-badge')}`).count() === 1, 'the store chat names the store with the merchant badge')
const first = '两碗牛肉面，一碗不要葱 ' + tail, oops = '地址写错了 ' + tail
for (const text of [first, oops]) {
  await page.fill(tid('chat-input'), text)
  await page.click(tid('chat-send'))
  await msg(page, text).and(page.locator('[data-state=sent]')).waitFor()
}

// with the chat server, a message's menu only copies
await msg(page, first).click({ button: 'right' })
await page.waitForSelector(tid('msg-menu'))
if (!(await page.locator(tid('msg-react')).count())) {
  expect(await page.locator(tid('msg-copy')).count() === 1, 'the menu should copy a text')
  console.log('the chat server keeps its own copy: quoting, reactions and recalling are skipped')
  await browser.close()
  return
}
expect(await page.locator(tid('msg-recall')).count() === 1 && await page.locator(tid('msg-reply')).count() === 1, 'one\'s own fresh message can be quoted and recalled')
await page.screenshot({ path: `${SHOTS}/msgactions-menu.png` })
await page.keyboard.press('Escape')
await page.waitForSelector(tid('msg-menu'), { state: 'detached' })
step('a right click (a long press on a phone) opens the menu: reactions, reply, copy, recall')

// ---- the desk quotes the first one ----
const deskCtx = await browser.newContext({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 2, ...opts })
const desk = await deskCtx.newPage()
watch(desk)
await staffLogin(desk, 'owner1')
await desk.goto(BASE + '/merchant/messages')
await desk.locator(tid('chat-row'), { hasText: oops }).click()
await msg(desk, first).hover()
await msg(desk, first).locator(tid('msg-hover-reply')).click()
await desk.waitForSelector(tid('quote-bar'))
expect((await desk.textContent(tid('quote-bar'))).includes(first), 'the bar over the box shows the message quoted')
const answer = '好的，葱不放。要加辣吗？'
await desk.fill(tid('chat-input'), answer)
await desk.press(tid('chat-input'), 'Enter')
await desk.waitForSelector(tid('quote-bar'), { state: 'detached' })
const quoted = msg(desk, answer)
await quoted.and(desk.locator('[data-state=sent]')).waitFor()
expect((await quoted.locator(tid('msg-quote')).innerText()).includes(first), 'the answer carries the quote')
step('the desk replies to one message from the hover "↩": the quote shows over the answer')

// ---- the customer goes to the quoted message and reacts to the answer ----
const got = msg(page, answer)
await got.waitFor()
await got.locator(tid('msg-quote')).click()
await page.waitForSelector(`${tid('chat-msg')}.lit:has-text("${first}")`)
step('the customer taps the quote and lands on the message it quotes')

await got.click({ button: 'right' })
await page.click(`${tid('msg-react')}[data-e="👍"]`)
await page.waitForSelector(tid('msg-menu'), { state: 'detached' })
const pill = page.locator(`${tid('msg-react-pill')}[data-e="👍"]`)
await pill.waitFor()
expect(await pill.getAttribute('aria-pressed') === 'true', 'the customer\'s own reaction is marked')
await desk.locator(`${tid('msg-react-pill')}[data-e="👍"]`).waitFor({ timeout: 8000 })
// another reaction replaces it
await got.click({ button: 'right' })
await page.click(`${tid('msg-react')}[data-e="🙏"]`)
await desk.locator(`${tid('msg-react-pill')}[data-e="🙏"]`).waitFor({ timeout: 8000 })
expect(await desk.locator(`${tid('msg-react-pill')}[data-e="👍"]`).count() === 0, 'one reaction each: the new one replaces the old')
await desk.screenshot({ path: `${SHOTS}/msgactions-desk.png` })
step('the customer reacts to the answer; the desk sees it at once, and a new one replaces it')

// ---- the customer recalls a message and edits it again ----
await msg(page, oops).click({ button: 'right' })
await page.click(tid('msg-recall'))
const line = page.locator(tid('chat-recalled'))
await line.waitFor()
expect((await line.innerText()).includes('你撤回了一条消息'), 'the customer sees "你撤回了一条消息"')
expect(await msg(page, oops).count() === 0, 'the words are gone from the conversation')
await page.click(tid('chat-reedit'))
expect(await page.inputValue(tid('chat-input')) === oops, 'the words come back to the box')
await page.screenshot({ path: `${SHOTS}/msgactions-recalled.png` })
await desk.waitForSelector(`${tid('chat-recalled')}:has-text("顾客撤回了一条消息")`, { timeout: 8000 })
expect(await msg(desk, oops).count() === 0, 'the store does not read a recalled message')
step('the customer recalls a message and gets the words back; the desk sees "顾客撤回了一条消息"')

// the store's answer is the store's: the customer cannot recall it
await got.click({ button: 'right' })
expect(await page.locator(tid('msg-recall')).count() === 0, 'the other side\'s message cannot be recalled')
await page.keyboard.press('Escape')

// ---- the platform still reads it, marked ----
const adminCtx = await browser.newContext({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 2, ...opts })
const admin = await adminCtx.newPage()
watch(admin)
await staffLogin(admin, 'admin')
await admin.goto(BASE + '/admin/chats')
await admin.fill(tid('ax-search'), tail)
await admin.waitForFunction(sel => document.querySelectorAll(sel).length === 1, tid('ax-row'))
await admin.click(tid('ax-row'))
// the platform says why it opens somebody's conversation (docs/SECURITY_DESIGN.md SEC-8)
await admin.click(tid('view-reason-dispute'))
await admin.click(tid('view-reason-open'))
const kept = admin.locator(tid('ax-msg'), { hasText: oops })
await kept.waitFor()
expect(await kept.locator(tid('ax-recalled')).count() === 1, 'the platform reads the recalled words, marked so')
step('the platform still reads the recalled message, marked "已撤回"')

// ---- voice messages (a server with ffmpeg, §6.11) ----
await page.fill(tid('chat-input'), '')
if (await page.locator(tid('chat-mic')).count()) {
  await ctx.grantPermissions(['microphone'])
  const sent = page.locator(`${tid('chat-msg')}[data-state=sent] ${tid('voice')}`)
  for (let n = 0; n < 2; n++) {
    await page.click(tid('chat-mic'))
    await page.locator(tid('chat-recording')).waitFor()
    await page.waitForTimeout(1600)
    await page.click(tid('chat-rec-send'))
    await sent.nth(n).waitFor({ timeout: 30000 })
  }
  expect(await page.locator(tid('voice-new')).count() === 0, 'one\'s own voice messages carry no red dot')
  // 听过没 (docs/READ_RECEIPT_DESIGN.md §8): a grey dot after one's own until the store played it
  expect(await page.locator(tid('voice-unheard')).count() === 2, 'the store has not played them: a grey dot after each')
  await page.screenshot({ path: `${SHOTS}/msgactions-voice-phone.png` })
  const voices = desk.locator(`${tid('chat-msg')}[data-mine=false] ${tid('voice')}`)
  await voices.nth(1).waitFor({ timeout: 15000 })
  expect(await voices.locator(tid('voice-new')).count() === 2, 'the two not played yet carry the red dot')
  expect(/^0:0[1-3]$/.test(await voices.nth(0).locator(tid('voice-time')).innerText()), 'the voice message says how long it is')
  await desk.screenshot({ path: `${SHOTS}/msgactions-voice.png` })
  await voices.nth(0).locator(tid('voice-speed')).click()
  expect((await voices.nth(1).locator(tid('voice-speed')).innerText()).trim() === '1.5×', 'one speed for all of them')
  await voices.nth(0).locator(tid('voice-play')).click()
  await voices.nth(0).and(desk.locator('[data-playing]')).waitFor()
  // when it ends, the next one not played yet goes on by itself
  await voices.nth(1).and(desk.locator('[data-playing]')).waitFor({ timeout: 15000 })
  expect(await voices.locator(tid('voice-new')).count() === 0, 'played ones lose the red dot')
  step('the customer sends two voice messages; the desk plays the first at 1.5× and the second goes on by itself')
  // the customer's grey dots go, and a long press says when the store played it; the store's says who
  await page.waitForFunction(sel => !document.querySelector(sel), tid('voice-unheard'), { timeout: 15000 })
  const heardLine = async (p, bubble) => {
    await bubble.click({ button: 'right' })
    await p.waitForFunction(sel => { const e = document.querySelector(sel); return e && /听过/.test(e.textContent) }, tid('msg-receipt'), { timeout: 10000 })
    const text = (await p.locator(tid('msg-receipt')).innerText()).trim()
    await p.keyboard.press('Escape')
    return text
  }
  const custHeard = await heardLine(page, page.locator(`${tid('chat-msg')}[data-mine=true]`, { has: page.locator(tid('voice')) }).first())
  expect(/对方 今天 \d{2}:\d{2} 听过/.test(custHeard), `the customer's menu says when the store played it: ${custHeard}`)
  const deskHeard = await heardLine(desk, desk.locator(`${tid('chat-msg')}[data-mine=false]`, { has: desk.locator(tid('voice')) }).first())
  expect(/\S+ 今天 \d{2}:\d{2} 听过/.test(deskHeard) && !deskHeard.startsWith('对方'), `the store's menu says who of them played it: ${deskHeard}`)
  await page.screenshot({ path: `${SHOTS}/msgactions-voice-heard.png` })
  step('听过没: the customer\'s grey dots go once the store played them, a long press says when; the store\'s says who')
} else console.log('- this server has no ffmpeg: voice messages are not offered')

// ---- translation (§6.13): the platform turns a translation service on; the desk reads English and asks ----
const setTr = v => admin.request.put(BASE + '/api/v1/admin/settings', { headers: { 'X-Requested-With': 'waimai-web' }, data: { values: { TRANSLATE_PROVIDER: v } } })
expect((await setTr('stub')).ok(), 'turning the stub translation on')
try {
  await desk.evaluate(() => localStorage.setItem('ix-tr-lang', 'en')) // "翻译成" in the message settings
  await desk.reload()
  await desk.locator(tid('chat-row'), { hasText: tail }).first().click()
  await desk.waitForSelector(tid('chat-pane') + '[data-state=on]')
  const ask = '能快点吗 ' + tail
  await page.fill(tid('chat-input'), ask)
  await page.click(tid('chat-send'))
  const asked = msg(desk, ask)
  await asked.waitFor()
  // as in WeChat nothing is translated by itself: the desk long-presses (right-clicks) and picks "翻译"
  await desk.waitForTimeout(4000)
  expect(await asked.locator(tid('chat-tr')).count() === 0, 'nothing is translated without being asked')
  await asked.click({ button: 'right' })
  await desk.click(tid('msg-tr'))
  await asked.locator(tid('chat-tr')).waitFor({ timeout: 20000 })
  expect((await asked.locator(tid('chat-tr')).innerText()).includes('[en] ' + ask), 'the desk reads it in English under the words')
  expect(await msg(page, ask).locator(tid('chat-tr')).count() === 0, 'the writer gets no translation')
  await desk.screenshot({ path: `${SHOTS}/msgactions-translate.png` })
  // the menu puts it away, and it stays away on this device
  await asked.click({ button: 'right' })
  await desk.click(tid('msg-tr_hide'))
  await asked.locator(tid('chat-tr')).waitFor({ state: 'detached' })
  await desk.reload()
  await desk.locator(tid('chat-row'), { hasText: tail }).first().click()
  await msg(desk, ask).waitFor()
  await desk.waitForTimeout(1500)
  expect(await msg(desk, ask).locator(tid('chat-tr')).count() === 0, 'a hidden translation stays hidden after a reload')
  await msg(desk, ask).click({ button: 'right' })
  await desk.click(tid('msg-tr'))
  await msg(desk, ask).locator(tid('chat-tr')).waitFor()
  step('nothing is translated by itself; the desk picks "翻译" in the menu, reads the customer\'s words in English, and puts the translation away')
} finally {
  await setTr('')
}

expect(!errors.length, 'browser errors:\n' + errors.join('\n'))
await browser.close()
console.log('msgactions: all passed')

})().catch(e => { console.error(e); process.exit(1) })
