// An address nobody at the store knows, on the order desk (docs/MANUAL_ADDRESS_DESIGN.md,
// first batch): the "new address" card, a whole message pasted with a Google Maps
// link, the location the customer sent the store in its chat, the map on the left
// (the typed words looked up, the areas drawn, the pin cannot stay on the store),
// one line under the address (only a warning when something is wrong: the wrong
// town, outside every area), and the dropdown saying how far and how often, and
// who placed each pin. Second batch (brian 2026-12-06): no check card; staff open
// "查看" in Google Maps (street view there) and send the customer a screenshot.
// Usage: BASE_URL=http://localhost:8080 node e2e/manualaddress.cjs   (needs seed data, OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`) }
const has = (got, want, what) => { if (!String(got).includes(want)) throw new Error(`${what}: ${JSON.stringify(got)} lacks ${JSON.stringify(want)}`) }
const tid = (id) => `[data-testid=${id}]`
const text = async (page, sel) => (await page.locator(sel).first().innerText()).replace(/\s+/g, ' ').trim()
// letters only: a run like "04852" or "2f5hw" after "Salcedo Park" is read as a unit
// (about 1 run in 100), and the address saved is then not the one pasted again later
const run = Date.now().toString(36).slice(-5).replace(/\d/g, d => 'abcdefghij'[d])
const phone = (lead) => lead + String(Math.floor(Math.random() * 1e7)).padStart(7, '0')

const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: Number(process.env.DPR || 1), locale: 'zh-CN',
  permissions: ['clipboard-read', 'clipboard-write'], ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
const page = await ctx.newPage()
page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
page.on('dialog', d => d.accept(d.type() === 'prompt' ? '' : undefined))
const shot = (name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const addr = page.locator(tid('mo-address'))

await page.goto(BASE + '/login')
await page.fill('input[autocomplete=username]', 'owner1')
await page.fill('input[type=password]', 'demo1234')
await page.click('button.primary')
await page.waitForURL(u => !/\/login$/.test(u.pathname))

// A new order for a new member, with one item so there is a price.
async function newOrder(ph) {
  await page.goto(BASE + '/merchant/order/delivery')
  await page.waitForSelector(tid('manual-order'))
  await page.fill(tid('mo-pick'), 'b1')
  // the catalog loads after the page shows: Enter before it is in picks nothing
  await page.waitForSelector(`${tid('mo-pick-drop')} .it.on:has-text("卤肉饭")`)
  await page.press(tid('mo-pick'), 'Enter')
  await page.waitForSelector(`${tid('mo-line')}:has-text("卤肉饭")`)
  await page.click(tid('mo-new-member'))
  await page.waitForSelector(tid('mo-temp'))
  await page.fill(tid('mo-phone'), ph)
  await page.click(tid('mo-src-wechat'))
  return (await page.locator(tid('mo-member')).inputValue()).trim()
}
async function paste(s) {
  await page.evaluate(t => navigator.clipboard.writeText(t), s)
  await addr.focus()
  await page.keyboard.press('Control+V')
}

// 1. Words none of ours know: the card says so, with the map one press away.
const phoneA = phone('917')
// a number with no customer account: no warning under the phone box
const checkedA = page.waitForResponse(r => r.url().includes('/phone-account?'))
const memberA = await newOrder(phoneA)
expect((await (await checkedA).json()).account, false, 'a new number has no account')
expect(await page.locator(tid('mo-phone-account')).count(), 0, 'no warning for a number with no account')
await addr.click()
await addr.pressSequentially(`Purok ${run} sitio`, { delay: 15 })
await page.waitForSelector(tid('mo-new-addr'))
await page.click(tid('mo-name'))
has(await text(page, tid('mo-new-addr')), '新地址', 'the new address card')
expect(await page.locator(tid('mo-new-map')).isVisible(), true, 'the map button on the card')
expect(await page.locator(`${tid('mo-new-addr')} button`).count(), 1, 'one button: staff find the place themselves')
expect(await page.locator(tid('mo-pinned')).count(), 0, 'no pin line without a pin')
await shot('ma1-new-card')
step('an address nobody knows gets the "new address" card')

// 2. A whole message pasted: the map link places the pin; the name and unit are read too.
await addr.fill('')
await paste(`王小姐\nhttps://www.google.com/maps/place/Salcedo+Park+${run}/@14.5600,121.0220,17z/data=!3m1!4b1!4m6!3m5!1s0x0:0x0!8m2!3d14.5601!4d121.0222\nUnit 1203, 12F`)
await page.waitForSelector(`${tid('mo-pinned')}[data-pin=paste]`)
expect(await addr.inputValue(), `Salcedo Park ${run}`, 'the place named by the link')
expect(await page.locator(tid('mo-name')).inputValue(), '王女士', 'the name from the message, with its title')
has(await page.locator(tid('mo-unit')).inputValue(), '1203', 'the unit from the message')
expect((await page.locator(tid('mo-phone')).inputValue()).replace(/\D/g, ''), phoneA, 'the phone typed before stays')
has(await text(page, '.toast'), '地图链接', 'what was read')
has(await text(page, tid('mo-pinned')), '已在地图上定位', 'one quiet line when nothing is wrong')
expect(await page.locator(tid('mo-new-addr')).count(), 0, 'no new address card once placed')
await page.waitForSelector(`${tid('mo-zone')}:not(:has-text("未知"))`) // priced for the area the pin is in
await shot('ma2-pasted')
step('a pasted message with a Google Maps link places the pin and fills the name and unit')

// opened on the map and confirmed where it was: still the customer's
await page.click(tid('mo-map'))
await page.waitForSelector(tid('pin-confirm') + ':not([disabled])')
await page.click(tid('pin-confirm'))
await page.waitForSelector(tid('picker'), { state: 'detached' })
expect(await page.locator(tid('mo-pinned')).getAttribute('data-pin'), 'paste', 'a pin confirmed unmoved keeps who placed it')

// 确认下单 asks first (brian 2026-12-22): what is about to go; 返回修改 and Esc place nothing
await page.click(tid('mo-place'))
await page.waitForSelector(tid('mo-ask'))
const ask = await text(page, tid('mo-ask'))
has(ask, '确认下单', 'the popup asks')
if (!/订单总价：₱[0-9,.]+/.test(ask)) throw new Error('the total in the popup: ' + ask)
has(ask, '付款：货到付款', 'how it is paid')
has(ask, `Salcedo Park ${run}`, 'where it goes')
has(ask, '1203', 'with the unit')
has(ask, '送达：尽快送达', 'when')
has(ask, '王女士', 'who for')
await shot('ma2-ask')
await page.click(tid('mo-ask-back'))
await page.waitForSelector(tid('mo-ask'), { state: 'detached' })
await page.click(tid('mo-place'))
await page.waitForSelector(tid('mo-ask'))
await page.keyboard.press('Escape')
await page.waitForSelector(tid('mo-ask'), { state: 'detached' })
expect(await page.locator(tid('mo-done')).count(), 0, 'nothing placed without 确认下单 in the popup')
step('确认下单 asks first with the total, payment, address, time and customer; 返回修改 and Esc place nothing')
await page.click(tid('mo-place'))
// 确认下单 by Enter with the key held down: the Enter still repeating once the order is placed does not go on
// from it and clear the page before anyone saw the number (review R11 F02-8)
await page.locator(tid('mo-ask-ok')).focus()
await page.keyboard.down('Enter')
await page.waitForSelector(tid('mo-done') + '[data-enter=on]')
await page.keyboard.down('Enter') // the held key, repeating
await page.waitForTimeout(150)
expect(await page.locator(tid('mo-done')).count(), 1, 'a held Enter does not clear the order just placed')
await page.keyboard.up('Enter')
await page.keyboard.press('Enter')
await page.waitForSelector(tid('mo-done'), { state: 'detached' })

// 3. The same customer again: the saved address keeps who placed its pin; the
// dropdown says how far, which area, how often. Found by the last digits of
// the phone, leaving the box: the member with that phone, never a member
// numbered so (review 4985cb9 E-1)
let n = 6
while (phoneA.slice(-n)[0] === '0') n++
await page.fill(tid('mo-member'), phoneA.slice(-n))
await page.press(tid('mo-member'), 'Tab')
await page.waitForSelector(tid('mo-found'))
expect((await page.locator(tid('mo-member')).inputValue()).trim(), memberA, 'the member whose phone ends ' + phoneA.slice(-n))
expect((await page.locator(tid('mo-phone')).inputValue()).replace(/\D/g, ''), phoneA, 'with their phone')
await page.waitForSelector(`${tid('mo-pinned')}[data-pin=paste]`)
await addr.fill('')
await addr.pressSequentially(`Salcedo Park ${run}`.slice(0, 12), { delay: 15 })
const mine = page.locator(`${tid('mo-hint')}[data-kind=mine]`).first()
await mine.waitFor()
const meta = await mine.locator(tid('mo-hint-meta')).innerText()
has(meta, '距店', 'how far, in the dropdown')
has(meta, '送过 1 次', 'how often, in the dropdown')
has(meta, '顾客发的定位', 'who placed the pin, in the dropdown')
await shot('ma3-dropdown')
step('a used address says how far it is, how often it was delivered to and who placed its pin')

// 4. Staff say none of it is right: the card comes.
await page.click(tid('mo-not-these'))
await page.waitForSelector(tid('mo-new-addr'))
step('"none of these" brings the new address card')

// 4b. A member's number pasted with the address they saved (docs/ADDRESS_PASTE_DESIGN.md §7,
// Q6): read by the server, that address is chosen with its pin, and the line says so.
await page.goto(BASE + '/merchant/order/delivery')
await page.waitForSelector(tid('manual-order'))
await paste(`0${phoneA}\nSalcedo Park ${run}, Unit 1203, 12F`)
await page.waitForSelector(tid('mo-member-saved'))
has(await text(page, tid('mo-member-saved')), `会员 ${memberA}`, 'the member who saved it')
has(await text(page, tid('mo-member-saved')), '存过这个地址', 'the member saved it')
expect(await page.locator(tid('mo-pinned')).getAttribute('data-pin'), 'paste', 'the saved pin, who placed it kept')
expect((await page.locator(tid('mo-phone')).inputValue()).replace(/\D/g, ''), phoneA, 'the number')
expect(await page.locator(tid('mo-name')).inputValue(), '王女士', 'the member\'s name as the member has it')
has(await addr.inputValue(), `Salcedo Park ${run}`, 'the saved address')
has(await page.locator(tid('mo-unit')).inputValue(), '1203', 'the unit')
await shot('ma4-member-saved')
step('a member\'s number pasted with an address they saved chooses it with its pin')

// 5. The location the customer sent the store in its chat is offered by phone.
const phoneB = phone('918')
const cust = await browser.newContext({ ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
const api = (path, data) => cust.request.post(BASE + '/api/v1' + path, { data, headers: { 'X-Requested-With': 'e2e' } }).then(async r => {
  if (!r.ok()) throw new Error(`${path}: ${r.status()} ${await r.text()}`)
  return r.json()
})
const sent = await api('/otp/request', { phone: '+63' + phoneB })
if (!sent.dev_code) throw new Error('no dev_code: the API needs OTP_DEV_ECHO=true')
await api('/otp/verify', { phone: '+63' + phoneB, code: sent.dev_code })
await api('/customer/chat-locations', { slug: 'makati', lat: 14.5590, lng: 121.0230, name: `Greenbelt ${run}`, note: 'at the coffee shop' })
await cust.close()
await newOrder(phoneB)
await page.waitForSelector(tid('mo-use-chat'))
// the number is a customer's account: the order will show in their "My orders"
await page.waitForSelector(tid('mo-phone-account'))
has(await text(page, tid('mo-phone-account')), '已注册平台账号', 'the warning under the phone box')
has(await text(page, tid('mo-use-chat')), '聊天里的定位', 'the chat location button')
await shot('ma5-chat')
await page.click(tid('mo-use-chat'))
await page.waitForSelector(`${tid('mo-pinned')}[data-pin=chat]`)
expect(await addr.inputValue(), `Greenbelt ${run}`, 'the name of the place sent')
step('the location the customer sent in the chat is one press away')

// 6. The map opens on the left, over the items, with the typed words looked up.
await newOrder(phone('919'))
await addr.click()
await addr.pressSequentially(`Zamora ${run}`, { delay: 15 })
await page.waitForSelector(tid('mo-new-addr'))
await page.click(tid('mo-name'))
await page.click(tid('mo-new-map'))
await page.waitForSelector(`${tid('pin-result')}[data-state=in]`)
expect(await page.locator(tid('pin-search')).inputValue(), `Zamora ${run}`, 'the typed words are looked up')
expect(await page.locator(tid('pin-confirm')).isDisabled(), true, 'the pin cannot stay on the store')
await page.waitForSelector('.pp-tip.warn')
if (await page.locator(tid('pin-zone')).count() < 1) throw new Error('the delivery areas are not drawn')
const box = await page.locator(tid('picker')).boundingBox()
if (!box || box.x > 400) throw new Error('the map is not on the left: ' + JSON.stringify(box))
expect(await page.locator(tid('mo-address')).isVisible(), true, 'the address stays in sight beside the map')
await page.locator(tid('pin-place')).nth(1).waitFor()
await shot('ma6-map-left')
await page.keyboard.press('Escape')
await page.waitForSelector(tid('picker'), { state: 'detached' })
step('the map opens on the left with the words looked up and the areas drawn; Esc closes it')

await page.click(tid('mo-map'))
await page.locator(tid('pin-place')).nth(1).click()
await page.waitForSelector(tid('pin-confirm') + ':not([disabled])')
has(await text(page, tid('pin-result')), '距店', 'how far, on the map')
await page.click(tid('pin-confirm'))
await page.waitForSelector(`${tid('mo-pinned')}[data-pin=staff]`)
expect(await addr.inputValue(), `Zamora ${run}`, 'the typed words stay')
expect(await page.locator('.newc, [data-testid=mo-pic], [data-testid=mo-street], [data-testid=mo-unsure]').count(), 0, 'nothing more under the address')
// "查看" opens Google Maps at the pin: staff look at the street view there and screenshot it
const view = await page.locator(tid('mo-view')).getAttribute('href')
has(view, 'google.com/maps', '"查看" opens Google Maps')
await shot('ma6-pinned')
step('a pin staff place on the map leaves one line under the address, and "查看" opens Google Maps')

// 7. Coordinates far away: the wrong town is seen before the order goes.
await addr.fill('')
await paste('10.3157, 123.8854')
await page.waitForSelector(`${tid('mo-pinned')}.red`)
has(await text(page, tid('mo-pinned')), '是不是选错了城市', 'the wrong town')
await shot('ma7-far')
step('a pin far from the store asks whether it is the right town')

// 8. Inside the town but outside every area: the line says the fee is set by hand.
await addr.fill('')
await paste('14.5750, 121.0200')
await page.waitForSelector(`${tid('mo-pinned')}.red`)
has(await text(page, tid('mo-pinned')), '不在配送区', 'outside every area')
step('a pin outside every area says the delivery fee is set by hand')

// 9. The unit typed with the place (docs/ADDRESS_UNIT_DESIGN.md §5): marked where it
// is, put in the unit box too, left out of the lookup; it stays in front of the
// place picked; a click on the mark says it is not a unit.
const phoneC = phone('916')
const memberC = await newOrder(phoneC)
await addr.click()
await addr.pressSequentially(`4001 Salcedo Park ${run}`, { delay: 15 })
expect((await page.locator(tid('unit-mark')).innerText()).trim(), '4001', 'the unit marked in the address box')
expect(await page.locator(tid('mo-unit')).inputValue(), '4001', 'the unit box filled from the address')
await page.waitForSelector(tid('mo-unit-got'))
const book = page.locator(`${tid('mo-hint')}:has-text("Salcedo Park ${run}")`).first()
await book.waitFor() // looked up without the unit: the place the first order went to
await shot('ma9-unit-typed')
await book.click()
await page.waitForSelector(tid('mo-pinned'))
expect(await addr.inputValue(), `4001 Salcedo Park ${run}`, 'the unit stays in front of the place picked')
expect((await page.locator(tid('unit-mark')).innerText()).trim(), '4001', 'still marked')
expect(await page.locator(tid('mo-unit')).inputValue(), '4001', 'still in the unit box')
await shot('ma9-unit-picked')
await page.click(tid('unit-mark'))
await page.waitForSelector(tid('unit-mark'), { state: 'detached' })
expect(await page.locator(tid('mo-unit')).inputValue(), '', 'not a unit: out of the unit box too')
expect(await addr.inputValue(), `4001 Salcedo Park ${run}`, 'the words typed stay')
await addr.fill(`Salcedo Park ${run} 4002`) // 4001 was said not to be one, for this order
expect((await page.locator(tid('unit-mark')).innerText()).trim(), '4002', 'a unit after the place')
expect(await page.locator(tid('mo-unit')).inputValue(), '4002', 'in the unit box')
await page.fill(tid('mo-unit'), '40F 4002')
await page.click(tid('mo-name'))
await page.click(tid('mo-map'))
await page.locator(tid('pin-place')).nth(1).click()
await page.waitForSelector(tid('pin-confirm') + ':not([disabled])')
await page.click(tid('pin-confirm'))
await page.waitForSelector(tid('picker'), { state: 'detached' })
await page.click(tid('mo-place'))
await page.click(tid('mo-ask-ok'))
await page.waitForSelector(tid('mo-done'))
await page.waitForSelector(tid('mo-done') + '[data-enter=on]')
await page.keyboard.press('Enter')
await page.waitForSelector(tid('mo-done'), { state: 'detached' })
await page.fill(tid('mo-member'), String(Number(memberC)))
await page.press(tid('mo-member'), 'Enter')
await page.waitForSelector(tid('mo-found'))
expect(await addr.inputValue(), `Salcedo Park ${run}`, 'kept without the unit')
expect(await page.locator(tid('mo-unit')).inputValue(), '40F 4002', 'the unit kept in its own box')
step('a unit typed with the place is marked, fills the unit box, stays in front of the place picked, and is kept apart')

// 10. A Chinese floor written onto the place (docs/ADDRESS_UNIT_DESIGN.md §14): the
// basement floor is marked whole, not just "3楼"; it stays in front of the place
// picked and is kept apart from it.
const phoneD = phone('917')
const memberD = await newOrder(phoneD)
await addr.click()
await addr.pressSequentially(`Salcedo Park ${run}地下室3楼`, { delay: 15 })
expect((await page.locator(tid('unit-mark')).innerText()).trim(), '地下室3楼', 'the whole basement floor marked')
expect(await page.locator(tid('mo-unit')).inputValue(), '地下室3楼', 'the whole of it in the unit box')
const bookD = page.locator(`${tid('mo-hint')}:has-text("Salcedo Park ${run}")`).first()
await bookD.waitFor() // looked up without it
await bookD.click()
await page.waitForSelector(tid('mo-pinned'))
expect(await addr.inputValue(), `地下室3楼 Salcedo Park ${run}`, 'nothing of it lost with the place picked')
expect((await page.locator(tid('unit-mark')).innerText()).trim(), '地下室3楼', 'still marked')
expect(await page.locator(tid('mo-unit')).inputValue(), '地下室3楼', 'still in the unit box')
await shot('ma10-cn-floor')
await page.click(tid('mo-place'))
await page.click(tid('mo-ask-ok'))
await page.waitForSelector(tid('mo-done'))
await page.waitForSelector(tid('mo-done') + '[data-enter=on]')
await page.keyboard.press('Enter')
await page.waitForSelector(tid('mo-done'), { state: 'detached' })
await page.fill(tid('mo-member'), String(Number(memberD)))
await page.press(tid('mo-member'), 'Enter')
await page.waitForSelector(tid('mo-found'))
expect(await addr.inputValue(), `Salcedo Park ${run}`, 'kept without the floor')
expect(await page.locator(tid('mo-unit')).inputValue(), '地下室3楼', 'the floor kept in its own box')
step('a Chinese basement floor written onto the place is marked whole, stays in front of the place picked, and is kept apart')

// 11. Staff correct it (docs/ADDRESS_UNIT_DESIGN.md §17): the unit written in the unit box
// is marked where the address has it, and the rules' other one goes back into the address;
// the member's address keeps that number, and it is not taken for a unit the next time.
const phoneE = phone('918')
const memberE = await newOrder(phoneE)
await addr.click()
await addr.pressSequentially(`4005 Salcedo Park ${run}, penthouse A`, { delay: 15 })
expect((await page.locator(tid('unit-mark')).innerText()).trim(), '4005', 'the rules take 4005')
expect(await page.locator(tid('mo-unit')).inputValue(), '4005', 'in the unit box')
// like Tab: on a slow machine the suggestions are open over the box by now, and no click gets through
await page.focus(tid('mo-unit'))
await page.keyboard.press('End')
await page.keyboard.type(' penthouse A', { delay: 15 })
await page.click(tid('mo-name'))
await page.waitForFunction(() => document.querySelector('[data-testid=mo-unit]').value === 'penthouse A')
expect((await page.locator(tid('unit-mark')).innerText()).trim(), 'penthouse A', 'what staff wrote is marked in the address')
expect(await addr.inputValue(), `4005 Salcedo Park ${run}, penthouse A`, 'nothing typed moves')
await shot('ma11-unit-written')
await page.click(tid('mo-map'))
await page.locator(tid('pin-place')).nth(1).click()
await page.waitForSelector(tid('pin-confirm') + ':not([disabled])')
await page.click(tid('pin-confirm'))
await page.waitForSelector(tid('picker'), { state: 'detached' })
await page.click(tid('mo-place'))
await page.click(tid('mo-ask-ok'))
await page.waitForSelector(tid('mo-done'))
await page.waitForSelector(tid('mo-done') + '[data-enter=on]')
await page.keyboard.press('Enter')
await page.waitForSelector(tid('mo-done'), { state: 'detached' })
await page.fill(tid('mo-member'), String(Number(memberE)))
await page.press(tid('mo-member'), 'Enter')
await page.waitForSelector(tid('mo-found'))
expect(await addr.inputValue(), `4005 Salcedo Park ${run}`, 'kept with 4005, without the unit')
expect(await page.locator(tid('mo-unit')).inputValue(), 'penthouse A', 'the unit kept in its own box')
expect(await page.locator(tid('unit-mark')).count(), 0, '4005 not taken for a unit again')
step('the unit staff write is marked in the address, the wrong one goes back into it, and stays there next time')

// 12. A unit written in two places (docs/ADDRESS_UNIT_DESIGN.md §18): the room before the
// place and the note after it are both marked, go into the unit box together, stay in front
// of the place picked, and are kept apart from it.
const phoneF = phone('919')
const memberF = await newOrder(phoneF)
await addr.click()
await addr.pressSequentially(`Room 2306 | Salcedo Park ${run} | rear loading bay`, { delay: 10 })
await page.waitForFunction(() => document.querySelectorAll('[data-testid=unit-mark]').length === 2)
expect((await page.locator(tid('unit-mark')).allInnerTexts()).join(' / '), 'Room 2306 / rear loading bay', 'both parts marked')
expect(await page.locator(tid('mo-unit')).inputValue(), 'Room 2306, rear loading bay', 'both in the unit box')
const bookF = page.locator(`${tid('mo-hint')}:has-text("Salcedo Park ${run}")`).first()
await bookF.waitFor() // looked up without either
await shot('ma12-unit-two-places')
await bookF.click()
await page.waitForSelector(tid('mo-pinned'))
expect(await addr.inputValue(), `Room 2306, rear loading bay Salcedo Park ${run}`, 'both stay in front of the place picked')
expect(await page.locator(tid('mo-unit')).inputValue(), 'Room 2306, rear loading bay', 'still in the unit box')
await page.click(tid('mo-place'))
await page.click(tid('mo-ask-ok'))
await page.waitForSelector(tid('mo-done'))
await page.waitForSelector(tid('mo-done') + '[data-enter=on]')
await page.keyboard.press('Enter')
await page.waitForSelector(tid('mo-done'), { state: 'detached' })
await page.fill(tid('mo-member'), String(Number(memberF)))
await page.press(tid('mo-member'), 'Enter')
await page.waitForSelector(tid('mo-found'))
expect(await addr.inputValue(), `Salcedo Park ${run}`, 'kept without either')
expect(await page.locator(tid('mo-unit')).inputValue(), 'Room 2306, rear loading bay', 'kept in its own box')
step('a room and a note written apart are both marked, kept together in the unit box, and apart from the place')

// 13. A building is the address's, not the unit's (docs/ADDRESS_UNIT_DESIGN.md §20, brian
// 2026-12-07): in "…111號5棟，1525室" only the room is marked and goes to the unit box;
// the compound picked keeps the building after it, its pin only borrowed for the building,
// and the building is an address of its own the next time.
const cn = [...run].map(c => '甲乙丙丁戊己庚辛壬癸子丑寅卯辰巳午未申酉戌亥金木水火土日月山川'[parseInt(c, 36) % 30]).join('')
const compound = `${cn}路111號`
await newOrder(phone('915'))
await paste(`https://www.google.com/maps/place/${encodeURIComponent(compound)}/@14.5600,121.0220,17z/data=!3m1!4b1!4m6!3m5!1s0x0:0x0!8m2!3d14.5601!4d121.0222`)
await page.waitForSelector(`${tid('mo-pinned')}[data-pin=paste]`)
expect(await addr.inputValue(), compound, 'the compound named by the link')
await page.click(tid('mo-place'))
await page.click(tid('mo-ask-ok'))
await page.waitForSelector(tid('mo-done'))
await page.waitForSelector(tid('mo-done') + '[data-enter=on]')
await page.keyboard.press('Enter')
await page.waitForSelector(tid('mo-done'), { state: 'detached' })
const phoneG = phone('914')
const memberG = await newOrder(phoneG)
await addr.click()
await addr.pressSequentially(`${compound}5棟，1525室`, { delay: 15 })
expect((await page.locator(tid('unit-mark')).allInnerTexts()).join(' / '), '1525室', 'only the room marked, not the building')
expect(await page.locator(tid('mo-unit')).inputValue(), '1525室', 'only the room in the unit box')
const bookG = page.locator(`${tid('mo-hint')}:has-text("${compound}")`).first()
await bookG.waitFor() // the compound, looked up without the building
await shot('ma13-building-typed')
await bookG.click()
await page.waitForSelector(tid('mo-pinned'))
expect(await addr.inputValue(), `1525室 ${compound}5棟`, 'the building stays after the compound picked')
expect(await page.locator(tid('mo-unit')).inputValue(), '1525室', 'still only the room in the unit box')
has(await text(page, tid('mo-pinned')), '已定位到小区', 'the pin is the compound’s, for now')
await shot('ma13-building-picked')
await page.click(tid('mo-place'))
await page.click(tid('mo-ask-ok'))
await page.waitForSelector(tid('mo-done'))
await page.waitForSelector(tid('mo-done') + '[data-enter=on]')
await page.keyboard.press('Enter')
await page.waitForSelector(tid('mo-done'), { state: 'detached' })
await page.fill(tid('mo-member'), String(Number(memberG)))
await page.press(tid('mo-member'), 'Enter')
await page.waitForSelector(tid('mo-found'))
expect(await addr.inputValue(), `${compound}5棟`, 'kept with the building, without the room')
expect(await page.locator(tid('mo-unit')).inputValue(), '1525室', 'the room kept in its own box')
await newOrder(phone('913'))
await addr.click()
await addr.pressSequentially(`${compound}五栋`, { delay: 15 })
const first = page.locator(`${tid('mo-hint')}[data-kind=book]`).first()
await first.waitFor()
// the list is looked up 250 ms after the last key; until it comes, one looked up while typing (the
// compound alone) can still be showing: wait for the list of all that was typed, then read its order
await page.waitForFunction(want => (document.querySelector('[data-testid=mo-hint][data-kind=book]')?.innerText ?? '').replace(/\s+/g, '').includes(want),
  `${compound}5棟`, { timeout: 10000 }).catch(() => {})
has((await first.innerText()).replace(/\s+/g, ''), `${compound}5棟`, 'the building’s own entry first') // the compound's name, then the building
has(await first.locator(tid('mo-hint-meta')).innerText(), '小区位置', 'its pin still the compound’s')
await shot('ma13-building-book')
step('a building stays in the address, only the room is the unit, and the building is an address of its own')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('manual address: all good')
})().catch(e => { console.error(e); process.exit(1) })
