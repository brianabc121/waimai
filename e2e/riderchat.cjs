// A customer and the rider of their order write to each other, in a real
// browser (docs/RIDER_CHAT_DESIGN.md): the order page offers "contact rider"
// once a rider has the order, both pages get each other's messages without a
// reload, ready-made sentences and pictures go through, and "read" shows.
// Usage: BASE_URL=http://localhost:8080 node e2e/riderchat.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { customerLogin, pickRider, checkTicket, customerOrderNo } = require('./lib.cjs')
const { mkdirSync, readFileSync, mkdtempSync } = require('node:fs')
const { execFileSync } = require('node:child_process')
const { tmpdir } = require('node:os')
const { join } = require('node:path')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
// the rider's microphone is a made-up one that beeps
const browser = await chromium.launch({ args: ['--use-fake-device-for-media-stream', '--use-fake-ui-for-media-stream'] })
const errors = []
const tid = id => `[data-testid=${id}]`
const step = s => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, deviceScaleFactor: 2, locale: 'zh-CN', ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|WebSocket|livekit/i.test(m.text())) errors.push(`console: ${m.text()}`) })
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

// ---- the desk accepts, packs and gives it to a rider (a rider once packed: docs/DISPATCH_DESIGN.md §7.3) ----
const desk = await open({ width: 1280, height: 800 })
await login(desk, 'cashier1')
await desk.click(`.ord:has-text("${orderNo}")`)
await desk.click('.detail button:has-text("接单")')
await desk.waitForSelector(tid('assign-after-pack'), { state: 'attached' })
await desk.evaluate(async no => {
  const h = { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json' }
  const o = (await (await fetch('/api/v1/merchant/branches/1/orders', { headers: h })).json()).orders.find(x => x.public_no === no)
  await fetch(`/api/v1/kitchen/orders/${o.id}/pack`, { method: 'POST', headers: h, body: JSON.stringify({ bags: 1, manifest_version: o.manifest_version }) })
}, orderNo)
await desk.waitForSelector('[data-testid=assign-rider]', { state: 'attached' })
await pickRider(desk, 'rider1')
// the rider's at once, and neither side reaches the other before the ticket's digits (docs/RIDER_VERIFY_DESIGN.md §4)
const rider = await open({ width: 390, height: 844 })
await login(rider, 'rider1')
await rider.waitForURL('**/work')
const task = rider.locator(`[data-delivery="${orderNo}"]`)
await task.and(rider.locator('[data-locked="1"]')).waitFor()
await cust.reload()
await cust.waitForSelector(tid('status'))
expect(!(await cust.locator(tid('act-rider-chat')).count()), 'contact rider is offered before the rider typed the digits')
await task.locator('[data-act=open]').click()
expect(!(await rider.locator(tid('rider-chat-open')).count()), 'the rider can write to the customer before the digits')
await checkTicket(rider, await customerOrderNo(cust))
// the order page learns about it by itself
await cust.locator(tid('act-rider-chat')).waitFor()
step(`order ${orderNo} has a rider; once they typed the digits the customer's order page offers "contact rider"`)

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
await rider.locator(tid('rider-chat-unread')).waitFor()
expect((await rider.locator(tid('rider-chat-unread')).innerText()).trim() === '1', 'the task should show one unread message')
await rider.click(tid('rider-chat-open'))
await rider.waitForURL('**/work/chat/**')
await rider.locator(`${tid('rc-msg')}[data-mine=false]:has-text("${hello}")`).waitFor()
expect((await rider.locator(tid('rc-peer')).innerText()).includes('王小明'), 'the rider sees who the customer is')
// the customer sees that it was read, without reloading
await cust.locator(tid('rc-read')).waitFor()
// "正在输入…" both ways (docs/IM_UX_DESIGN.md §6.14)
await rider.fill(tid('rc-input'), '马上')
await cust.locator(tid('rc-typing')).waitFor({ timeout: 8000 })
await cust.fill(tid('rc-input'), '好')
await rider.locator(tid('rc-typing')).waitFor({ timeout: 8000 })
await rider.fill(tid('rc-input'), '')
await cust.fill(tid('rc-input'), '')
await rider.click(`${tid('rc-quick')} button[data-code=downstairs]`)
await cust.locator(`${tid('rc-msg')}[data-mine=false]:has-text("我在楼下")`).waitFor()
step('the rider read it (the customer sees "read"), both saw the other typing, and the rider answered with a ready-made sentence')

// read receipts (docs/READ_RECEIPT_DESIGN.md §5): on the workbench the ticks say 已读, and a long press says when
await rider.waitForFunction(sel => [...document.querySelectorAll(sel)].some(e => e.textContent.includes('我在楼下') && e.querySelector('[data-testid=msg-read-word]')?.textContent === '已读'),
  `${tid('rc-msg')}[data-mine=true]`, { timeout: 15000 })
await rider.locator(`${tid('rc-msg')}[data-mine=true]`, { hasText: '我在楼下' }).click({ button: 'right' })
await rider.waitForFunction(sel => /^已读 今天 \d\d:\d\d$/.test(document.querySelector(sel)?.textContent?.trim() ?? ''), tid('msg-receipt'))
await rider.keyboard.press('Escape')
await cust.locator(`${tid('rc-msg')}[data-mine=true]`, { hasText: hello }).click({ button: 'right' })
await cust.waitForFunction(sel => /^已读 今天 \d\d:\d\d$/.test(document.querySelector(sel)?.textContent?.trim() ?? ''), tid('msg-receipt'))
await cust.keyboard.press('Escape')
step('the rider\'s ticks say 已读; a long press on either side says when the other read it')

// 在线 both ways (docs/IM_UX_DESIGN.md §6.18): the rider left the task list for
// the chat page and is still online for the customer
await cust.locator(`.ch-ttl ${tid('presence')}[data-online="1"]`).waitFor({ timeout: 15000 })
await rider.locator(`.ch-ttl ${tid('presence')}[data-online="1"]`).waitFor({ timeout: 15000 })
step('both see the other online, the rider on the chat page too')

// a picture
const DOT = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==', 'base64')
await rider.setInputFiles(tid('rc-file'), { name: 'door.png', mimeType: 'image/png', buffer: DOT })
await rider.click(tid('photo-go')) // looked at first (docs/IM_UX_DESIGN.md §6.10)
await cust.locator(`${tid('rc-msg')}[data-mine=false] ${tid('rc-image')} img`).waitFor()
const src = await cust.locator(`${tid('rc-image')} img`).last().getAttribute('src')
expect((await cust.request.get(BASE + src)).ok(), 'the picture should load')
await cust.screenshot({ path: `${SHOTS}/riderchat-customer.png` })
await rider.screenshot({ path: `${SHOTS}/riderchat-rider.png` })
step('the rider sent a picture and the customer got it')

// ---- quote, react, recall (docs/IM_UX_DESIGN.md §6.6–§6.9) ----
await rider.locator(`${tid('rc-msg')}[data-mine=false]:has-text("${hello}")`).click({ button: 'right' })
await rider.click(tid('msg-reply'))
await rider.locator(tid('quote-bar')).waitFor()
await rider.fill(tid('rc-input'), '收到，几号门？')
await rider.click(tid('rc-send'))
const quoted = cust.locator(`${tid('rc-msg')}[data-mine=false]:has-text("几号门")`)
await quoted.waitFor()
expect((await quoted.locator(tid('msg-quote')).innerText()).includes(hello), 'the answer quotes what the customer wrote')
await quoted.click({ button: 'right' })
await cust.click(`${tid('msg-react')}[data-e="👍"]`)
await cust.locator(`${tid('msg-react-pill')}[data-e="👍"][aria-pressed=true]`).waitFor()
await rider.locator(`${tid('msg-react-pill')}[data-e="👍"][aria-pressed=false]`).waitFor()
await cust.fill(tid('rc-input'), '三号门，不对，打错了')
await cust.click(tid('rc-send'))
const typo = cust.locator(`${tid('rc-msg')}[data-mine=true]:has-text("打错了")`)
await typo.waitFor()
await cust.locator(`${tid('rc-msg')}[data-state]`).waitFor({ state: 'detached' })
await typo.click({ button: 'right' })
await cust.click(tid('msg-recall'))
await cust.locator(`${tid('rc-recalled')}[data-mine=true]`).waitFor()
await cust.click(tid('rc-reedit'))
expect((await cust.inputValue(tid('rc-input'))).includes('打错了'), 'the recalled words are back in the box')
await cust.fill(tid('rc-input'), '')
await rider.locator(`${tid('rc-recalled')}[data-mine=false]`).waitFor()
expect(!(await rider.locator(`${tid('rc-msg')}:has-text("打错了")`).count()), 'the rider no longer sees what was recalled')
await cust.screenshot({ path: `${SHOTS}/riderchat-actions.png` })
step('the rider quoted the customer, the customer reacted and took a message back; the rider saw both')

// ---- stickers (docs/STICKER_DESIGN.md §5, Q9): both sides, no GIFs ----
await cust.click(tid('rc-stickers'))
await cust.locator(tid('sticker-panel')).waitFor()
expect(!(await cust.locator(tid('sticker-tab-gif')).count()), 'the customer sees a GIF tab in the rider conversation')
expect(!(await cust.locator(tid('rc-quick')).count()), 'the quick sentences stay while the panel is open')
await cust.click(tid('sticker-tab-static'))
await cust.locator(`${tid('sticker-cell')}[data-kind=static]`).first().click()
await rider.locator(`${tid('rc-msg')}[data-kind=sticker][data-mine=false] ${tid('rc-sticker')} img`).waitFor()
await cust.locator(`${tid('rc-msg')}[data-kind=sticker][data-mine=true] ${tid('rc-sticker')} img`).waitFor()
await cust.screenshot({ path: `${SHOTS}/riderchat-stickers.png` })
await cust.click(tid('rc-stickers'))
// the rider answers with one, from what the box suggests while typing; the words are not sent
await rider.fill(tid('rc-input'), '谢谢')
await rider.locator(tid('sticker-suggest-item')).first().click()
await cust.locator(`${tid('rc-msg')}[data-kind=sticker][data-mine=false] ${tid('rc-sticker')} img`).waitFor()
expect(!(await rider.inputValue(tid('rc-input'))), 'the words stayed after the sticker went')
const missing = await rider.request.post(`${BASE}/api/v1/rider/chat/${new URL(rider.url()).pathname.split('/').pop()}/messages`,
  { data: { kind: 'sticker', sticker: 999999999, client_id: 'e2e-no-sticker' } })
expect(missing.status() >= 400, `a sticker that is not there was sent (${missing.status()})`)
step('the customer sent a sticker from the panel (no GIFs here), the rider answered with a suggested one')

// ---- locations (docs/CARD_MESSAGE_DESIGN.md §9) ----
await rider.context().grantPermissions(['geolocation'])
await rider.context().setGeolocation({ latitude: 14.5560, longitude: 121.0250, accuracy: 15 })
await cust.context().grantPermissions(['geolocation'])
await cust.context().setGeolocation({ latitude: 14.5549, longitude: 121.0246, accuracy: 20 })
// the rider on the move: one tap sends where the phone is
await rider.click(tid('rc-quick-loc'))
const riderLoc = `${tid('rc-msg')}[data-mine=false][data-kind=location] ${tid('loc-card')}`
await cust.locator(riderLoc).waitFor()
expect((await cust.locator(riderLoc).last().innerText()).includes('骑手的位置'), 'the card says whose location it is')
// the customer opens it: the pin, their own position, how far, directions on foot
await cust.locator(riderLoc).last().click()
await cust.locator(tid('loc-view')).waitFor()
await cust.locator(tid('loc-away')).waitFor()
expect(/距你 .+ · 步行约 \d+ 分钟/.test(await cust.locator(tid('loc-away')).innerText()), 'the distance on foot is shown')
expect((await cust.locator(tid('loc-nav')).getAttribute('href')).includes('travelmode=walking'), 'directions are on foot for the customer')
await cust.locator(tid('loc-me-dot')).waitFor()
await cust.screenshot({ path: `${SHOTS}/riderchat-location-view.png` })
await cust.click(tid('loc-view-close'))
// the customer sends a place picked on the map, with a note: told first where it goes
await cust.click(tid('rc-loc'))
await cust.locator(tid('loc-privacy')).waitFor()
await cust.click(tid('loc-privacy-ok'))
await cust.locator(`${tid('loc-row')}[data-kind=me]`).waitFor()
await cust.locator(`${tid('loc-row')}[data-kind=place]`).first().click()
await cust.fill(tid('loc-note'), '我在东门保安亭')
await cust.screenshot({ path: `${SHOTS}/riderchat-location-pick.png` })
await cust.click(tid('loc-send'))
await rider.locator(`${tid('rc-msg')}[data-mine=false][data-kind=location]:has-text("我在东门保安亭")`).waitFor()
await rider.locator(`${tid('rc-msg')}[data-mine=false][data-kind=location] ${tid('loc-card')}`).last().click()
expect((await rider.locator(tid('loc-nav')).getAttribute('href')).includes('travelmode=driving'), 'directions ride for the rider')
await rider.locator(tid('loc-house')).waitFor()
await rider.screenshot({ path: `${SHOTS}/riderchat-location-rider.png` })
await rider.click(tid('loc-view-close'))
// a second time the customer is not told again
await cust.click(tid('rc-loc'))
await cust.locator(`${tid('loc-row')}[data-kind=me]`).waitFor()
expect(!(await cust.locator(tid('loc-privacy')).count()), 'the customer is told only once')
await cust.click(tid('loc-pick-close'))
step('the rider sent where they are in one tap, the customer opened it on the map and sent a place with a note')

// ---- voice message and video (a server with ffmpeg) ----
if (await rider.locator(tid('rc-mic')).count()) {
  await rider.context().grantPermissions(['microphone'])
  await rider.click(tid('rc-mic'))
  await rider.locator(tid('rc-recording')).waitFor()
  await rider.waitForTimeout(2300)
  await rider.click(tid('rc-rec-send'))
  const voice = cust.locator(`${tid('rc-msg')}[data-mine=false] ${tid('rc-voice')}`)
  await voice.waitFor({ timeout: 30000 })
  expect(/^[1-4]″$/.test((await voice.innerText()).trim()), `the voice message says how long it is: ${await voice.innerText()}`)
  // 听过没 (docs/READ_RECEIPT_DESIGN.md §8): red on the customer's side, grey after the rider's own
  expect(await voice.locator(tid('rc-voice-new')).count() === 1, 'the customer has not played it: a red dot')
  const own = rider.locator(`${tid('rc-msg')}[data-mine=true] ${tid('rc-voice')}`)
  await own.locator(tid('rc-voice-unheard')).waitFor()
  await voice.click()
  await cust.locator(`${tid('rc-voice')}.on`).waitFor()
  await voice.locator(tid('rc-voice-new')).waitFor({ state: 'detached' })
  await own.locator(tid('rc-voice-unheard')).waitFor({ state: 'detached', timeout: 15000 })
  step('the rider recorded a voice message and the customer played it; the grey dot after the rider\'s goes too')

  const dir = mkdtempSync(join(tmpdir(), 'riderchat-'))
  execFileSync('ffmpeg', ['-v', 'error', '-f', 'lavfi', '-i', 'testsrc=size=320x240:rate=15', '-f', 'lavfi', '-i', 'sine=frequency=440',
    '-t', '2', '-c:v', 'libx264', '-pix_fmt', 'yuv420p', '-c:a', 'aac', join(dir, 'door.mp4')])
  // a video is looked at before it goes, made here and sent in pieces
  // through the server, which puts it in the chat (docs/CHAT_VIDEO_DESIGN.md)
  await cust.setInputFiles(tid('rc-video-file'), { name: 'door.mp4', mimeType: 'video/mp4', buffer: readFileSync(join(dir, 'door.mp4')) })
  await cust.locator(tid('cv-pick')).waitFor()
  await cust.locator(`${tid('cv-send')}:not([disabled])`).waitFor({ timeout: 30000 })
  await cust.click(tid('cv-send'))
  await cust.locator(tid('cv-pick')).waitFor({ state: 'detached' })
  const video = rider.locator(`${tid('rc-msg')}[data-mine=false] ${tid('rc-video')}`)
  await video.waitFor({ timeout: 90000 })
  await cust.locator(tid('rc-video-going')).waitFor({ state: 'detached', timeout: 30000 })
  await cust.locator(`${tid('rc-msg')}[data-mine=true] ${tid('rc-video')}`).waitFor()
  expect((await rider.request.get(BASE + await video.locator('img').getAttribute('src'))).ok(), 'the video has a still picture')
  await video.click()
  const played = rider.locator(`${tid('cv-view')} ${tid('player-video')}`)
  await played.waitFor()
  const part = await rider.request.get(BASE + await played.getAttribute('src'), { headers: { Range: 'bytes=0-99' } })
  expect(part.status() === 206, `the video answers range requests: ${part.status()}`)
  await rider.waitForFunction(() => document.querySelector('[data-testid=cv-view] video')?.readyState >= 1, null, { timeout: 20000 })
  await rider.screenshot({ path: `${SHOTS}/riderchat-media.png` })
  await rider.click(tid('cv-view-close'))
  step('the customer sent a video and the rider got it')
} else console.log('- this server has no ffmpeg: voice messages and videos are not offered')

// ---- voice call (a server with LiveKit set up) ----
// Signalling is this system's own; where no LiveKit answers at the address
// (CI), everything but the sound itself is exercised.
if (await cust.locator(tid('rc-call')).count()) {
  const chatURL = rider.url()
  await rider.goto(BASE + '/work') // the rider is somewhere else: on the task list
  await rider.waitForSelector('[data-delivery]')
  await cust.click(tid('rc-call'))
  await cust.locator(`${tid('call-full')}[data-state=ringing]`).waitFor()
  expect((await cust.locator(tid('call-status')).innerText()).includes('正在呼叫'), 'the caller sees that it rings')
  await rider.locator(tid('call-accept')).waitFor({ timeout: 20000 })
  expect((await rider.locator(tid('call-peer')).innerText()).includes('王小明'), 'the rider sees who calls')
  await rider.screenshot({ path: `${SHOTS}/ridercall-incoming.png` })
  await rider.click(tid('call-accept'))
  await rider.locator(`${tid('call-full')}[data-state=active]`).waitFor()
  await cust.locator(`${tid('call-full')}[data-state=active]`).waitFor()
  step('the customer called, the rider (on another page) answered')

  // shrunk to a button, the call goes on while the customer looks at the order
  await cust.screenshot({ path: `${SHOTS}/ridercall-full.png` })
  await cust.click(tid('call-min'))
  await cust.locator(tid('call-bubble')).waitFor()
  await cust.click(tid('rc-back'))
  await cust.waitForURL('**/o/**')
  await cust.waitForTimeout(1500)
  expect(/^\d+:\d\d$/.test((await cust.locator(tid('call-bubble')).innerText()).trim()), `the button counts the time: ${await cust.locator(tid('call-bubble')).innerText()}`)
  await cust.screenshot({ path: `${SHOTS}/ridercall-small.png` })
  await cust.click(tid('call-bubble'))
  await cust.click(tid('call-hangup'))
  await cust.locator(tid('call-full')).waitFor({ state: 'detached' })
  await rider.locator(tid('call-full')).waitFor({ state: 'detached' })
  await cust.click(tid('act-rider-chat'))
  await cust.locator(`${tid('rc-callrec')}[data-result=ok]`).waitFor()
  step('the call went on as a floating button on the order page; hanging up left a line in the conversation')

  // the rider calls back and the customer declines
  await rider.goto(chatURL)
  await rider.click(tid('rc-call'))
  await cust.locator(tid('call-decline')).waitFor({ timeout: 20000 })
  await cust.click(tid('call-decline'))
  await rider.locator(`${tid('rc-callrec')}[data-result=declined]`).waitFor()
  await rider.locator(tid('call-full')).waitFor({ state: 'detached' })
  await cust.locator(tid('call-full')).waitFor({ state: 'detached' })
  step('the rider called back and the customer declined')
} else console.log('- this server has no LiveKit: no voice calls')

// ---- block and report ----
await rider.click(tid('rc-more'))
await rider.click(tid('rc-block'))
await rider.locator(tid('rc-blocked')).waitFor()
await cust.fill(tid('rc-input'), '在吗')
await cust.click(tid('rc-send'))
await cust.locator(tid('rc-failed')).waitFor()
expect((await cust.locator(tid('rc-failed')).innerText()).includes('消息没有送达'), 'the blocked customer is only told that it did not arrive')
await rider.click(tid('rc-more'))
await rider.click(tid('rc-unblock'))
await rider.locator(tid('rc-input')).waitFor()
await cust.click(tid('rc-failed'))
await rider.locator(`${tid('rc-msg')}[data-mine=false]:has-text("在吗")`).waitFor()
await cust.click(tid('rc-more'))
await cust.click(tid('rc-report'))
await cust.check(tid('chat-report-harassment'))
await cust.click(tid('chat-report-send'))
await cust.locator(tid('rc-notice')).waitFor()
step('the rider blocked and unblocked the customer; the customer filed a report')

// ---- the message list ----
await cust.goto(BASE + '/messages')
const row = cust.locator(tid('rider-chat-row')).first()
await row.waitFor()
expect((await row.innerText()).includes(orderNo.replace(/^#/, '')), 'the message list names the order')
// pinned, archived and taken back from the long press, a right click here (docs/IM_UX_DESIGN.md §5.3, §5.7)
await row.click({ button: 'right' })
await cust.click(tid('sheet-pin'))
await cust.locator(`${tid('rider-chat-row')}[data-pinned=true]`).waitFor()
await row.click({ button: 'right' })
await cust.click(tid('sheet-archive'))
await cust.click(tid('inbox-archived'))
const arow = cust.locator(`${tid('rider-chat-row')}[data-archived=true]`).first()
await arow.waitFor()
expect((await arow.getAttribute('data-pinned')) === 'false', 'an archived conversation is not pinned')
await arow.click({ button: 'right' })
await cust.click(tid('sheet-archive'))
await cust.waitForSelector(tid('chats-empty'))
await cust.click(tid('inbox-back'))
await row.waitFor()
await row.click()
await cust.waitForURL('**/chat/rider/**')
await cust.locator(`${tid('rc-msg')}[data-mine=true]:has-text("${hello}")`).waitFor()
step('the conversation is on the customer\'s message list; it is pinned, archived and taken back')

// ---- the store reads it, and cannot write ----
const chatId = new URL(rider.url()).pathname.split('/').pop()
const orderId = (await (await rider.request.get(`${BASE}/api/v1/rider/chat/${chatId}`)).json()).order_id
expect(!(await desk.locator(tid('nav-rider-chats')).count()), 'an order taker sees "rider chats" without the permission')
const denied = await desk.request.get(`${BASE}/api/v1/merchant/branches/1/rider-chats`)
expect(denied.status() === 403 || denied.status() === 404, `an order taker got ${denied.status()} for the rider chats`)
const boss = await open({ width: 1280, height: 800 })
await login(boss, 'owner1')
await boss.goto(BASE + '/merchant/orders')
await boss.click(`.ord:has-text("${orderNo}")`)
await boss.click(tid('order-rider-chat'))
await boss.waitForURL('**/merchant/rider-chats?order=*')
await boss.locator(`${tid('rcd-msg')}[data-sender=customer]:has-text("${hello}")`).waitFor()
await boss.locator(tid('rcd-readonly')).waitFor()
await boss.locator(`${tid('rcd-msg')}[data-kind=location] ${tid('loc-card')}`).first().waitFor()
await boss.locator(`${tid('rcd-msg')}[data-kind=sticker] ${tid('rcd-sticker')} img`).first().waitFor()
expect(!(await boss.locator('[data-testid=rider-chats-page] textarea').count()), 'the store page has a box to write in')
expect(await boss.locator(`${tid('rcd-row')}[data-order="${orderNo.replace(/^#/, '')}"]`).count() === 1, 'the list has the order')
expect(/•/.test(await boss.locator(tid('rcd-customer-phone')).innerText()), 'the customer\'s phone is shown masked')
expect((await boss.locator(tid('rcd-strip')).innerText()).includes(orderNo.replace(/^#/, '')), 'the order is pinned under the title')
expect(await boss.locator(`${tid('rcd-stats')} b`).count() === 4, 'the right side counts messages and calls')
await boss.screenshot({ path: `${SHOTS}/rider-chats-store.png` })
// nothing open: three numbers on the empty side
await boss.goto(BASE + '/merchant/rider-chats')
await boss.locator(tid('rcd-welcome')).waitFor()
await boss.locator(tid('rcd-tile-active')).waitFor() // the numbers are read after the page shows
expect(await boss.locator(`${tid('rcd-welcome')} .dk-tile`).count() === 3, 'the empty side has three numbers')
step('the owner opened the conversation from the order and read it; there is nowhere to write, and an order taker has no access')
// a message while the page is open: the list says it at once, with one read of the
// list; the order page of the same store reads nothing (docs/MERCHANT_PERF_DESIGN.md SD12)
// the order page opened just now: one that has been open for five minutes reads everything again whatever happens
await desk.goto(BASE + '/merchant/orders')
await desk.waitForSelector('.ord')
await desk.waitForTimeout(1500)
const reads = []
for (const [who, p] of [['boss', boss], ['desk', desk]]) p.on('request', r => {
  const u = new URL(r.url())
  if (/\/(orders|rider-chats)$/.test(u.pathname)) reads.push(`${who} ${u.pathname.split('/').pop()}`)
})
const later = '到路口了 ' + orderNo
await rider.fill(tid('rc-input'), later)
await rider.click(tid('rc-send'))
await boss.locator(`${tid('rcd-row')}[data-order="${orderNo.replace(/^#/, '')}"]:has-text("${later}")`).waitFor({ timeout: 8000 })
expect(reads.length && reads.every(r => r === 'boss rider-chats'), `only the rider chats page reads: ${reads}`)
step('the rider wrote again: the list on the store\'s page says it at once, and the order page read nothing')

// ---- the platform reads it, deals with the report and can stop the rider ----
const plat = await open({ width: 1280, height: 800 })
await plat.goto(BASE + '/admin/login')
await plat.fill('input[autocomplete=username]', 'admin')
await plat.fill('input[type=password]', 'demo1234')
await plat.click('button.primary')
await plat.waitForURL(u => !/\/login$/.test(u.pathname))
await plat.goto(BASE + '/admin/chats')
await plat.click(tid('ax-k-rider'))
await plat.waitForURL('**/admin/rider-chats')
await plat.click(`${tid('axr-row')}[data-order="${orderNo.replace(/^#/, '')}"]`)
// the platform says why it opens somebody's conversation (docs/SECURITY_DESIGN.md SEC-8)
await plat.click(tid('view-reason-dispute'))
await plat.click(tid('view-reason-open'))
await plat.locator(`${tid('rcd-msg')}[data-sender=customer]:has-text("${hello}")`).waitFor()
await plat.locator(tid('axr-report')).first().waitFor()
await plat.click(tid('axr-resolve'))
await plat.locator(tid('axr-resolve')).waitFor({ state: 'detached' })
await plat.click(tid('axr-rider-off'))
await plat.locator(tid('axr-chat-off')).waitFor()
const muted = await rider.request.post(`${BASE}/api/v1/rider/chat/${chatId}/messages`, { data: { kind: 'text', text: 'still here?', client_id: 'e2e-off' } })
expect(muted.status() >= 400, `a stopped rider could still write (${muted.status()})`)
await plat.screenshot({ path: `${SHOTS}/rider-chats-admin.png` })
await plat.click(tid('axr-rider-off'))
await plat.locator(tid('axr-chat-off')).waitFor({ state: 'detached' })
step('the platform read it, dealt with the report, stopped the rider from writing and let them again')

// ---- translation (docs/IM_UX_DESIGN.md §6.13): nothing by itself; the rider reads English and asks, as in WeChat ----
const setTr = v => plat.request.put(BASE + '/api/v1/admin/settings', { headers: { 'X-Requested-With': 'waimai-web' }, data: { values: { TRANSLATE_PROVIDER: v } } })
expect((await setTr('stub')).ok(), 'turning the stub translation on')
try {
  await rider.context().addCookies([{ name: 'lang', value: 'en', url: BASE }])
  await rider.goto(`${BASE}/work/chat/${chatId}`)
  const words = '放在门口就好 ' + (Date.now() % 100000)
  await cust.fill(tid('rc-input'), words)
  await cust.click(tid('rc-send'))
  const got = rider.locator(`${tid('rc-msg')}[data-mine=false]`, { hasText: words })
  await got.waitFor({ timeout: 15000 })
  await rider.waitForTimeout(4000)
  expect(await got.locator(tid('rc-tr')).count() === 0, 'a message was translated without being asked')
  await got.click({ button: 'right' })
  await rider.click(tid('msg-tr'))
  await got.locator(tid('rc-tr')).waitFor({ timeout: 20000 })
  expect((await got.locator(tid('rc-tr')).innerText()).includes('[en] ' + words), 'the rider reads it in English under the words')
  expect(await cust.locator(`${tid('rc-msg')}[data-mine=true]`, { hasText: words }).locator(tid('rc-tr')).count() === 0, 'the writer got a translation')
  await got.click({ button: 'right' })
  await rider.click(tid('msg-tr_hide'))
  await got.locator(tid('rc-tr')).waitFor({ state: 'detached' })
  step('nothing is translated by itself; the rider picks "Translate" in the menu, reads it in English, and puts it away')
} finally {
  await setTr('')
  await rider.context().clearCookies({ name: 'lang' })
}

// ---- nobody else reads it ----
const other = await open({ width: 390, height: 844 })
await login(other, 'rider2')
const res = await other.request.get(`${BASE}/api/v1/rider/chat/${chatId}`)
expect(res.status() === 404, `another rider got ${res.status()} for the conversation`)
step('another rider cannot open it')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('rider chat: all good')

})().catch(e => { console.error(e); process.exit(1) })
