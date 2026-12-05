// An address nobody at the store knows, on the order desk (docs/MANUAL_ADDRESS_DESIGN.md,
// first batch): the "new address" card, a whole message pasted with a Google Maps
// link, the location the customer sent the store in its chat, the map on the left
// (the typed words looked up, the areas drawn, the pin cannot stay on the store),
// the check card (how far, which area, who put the pin there, the wrong town),
// and the dropdown saying how far and how often, and who placed each pin.
// Second batch: the location link (the customer's page /l/:token, the desk filled in by
// itself), and "位置待确认" for a pin staff placed (the confirmation carries a link).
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
const run = Date.now().toString(36).slice(-5)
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
const memberA = await newOrder(phoneA)
await addr.click()
await addr.pressSequentially(`Purok ${run} sitio`, { delay: 15 })
await page.waitForSelector(tid('mo-new-addr'))
await page.click(tid('mo-name'))
has(await text(page, tid('mo-new-addr')), '新地址', 'the new address card')
expect(await page.locator(tid('mo-new-map')).isVisible(), true, 'the map button on the card')
expect(await page.locator(tid('mo-check')).count(), 0, 'no check card without a pin')
await shot('ma1-new-card')
step('an address nobody knows gets the "new address" card')

// 2. A whole message pasted: the map link places the pin; the name and unit are read too.
await addr.fill('')
await paste(`王小姐\nhttps://www.google.com/maps/place/Salcedo+Park+${run}/@14.5600,121.0220,17z/data=!3m1!4b1!4m6!3m5!1s0x0:0x0!8m2!3d14.5601!4d121.0222\nUnit 1203, 12F`)
await page.waitForSelector(`${tid('mo-check')}[data-pin=paste]`)
expect(await addr.inputValue(), `Salcedo Park ${run}`, 'the place named by the link')
expect(await page.locator(tid('mo-name')).inputValue(), '王女士', 'the name from the message, with its title')
has(await page.locator(tid('mo-unit')).inputValue(), '1203', 'the unit from the message')
expect(await page.locator(tid('mo-phone')).inputValue(), phoneA, 'the phone typed before stays')
has(await text(page, '.toast'), '地图链接', 'what was read')
has(await text(page, tid('mo-check-tag')), '顾客发的定位', 'the pin is the customer\'s')
has(await text(page, tid('mo-check-meta')), '距店', 'how far from the store')
expect(await page.locator(tid('mo-new-addr')).count(), 0, 'no new address card once placed')
await page.waitForSelector(`${tid('mo-zone')}.bad`) // priced for the area the pin is in
await shot('ma2-pasted')
step('a pasted message with a Google Maps link places the pin and fills the name and unit')

// opened on the map and confirmed where it was: still the customer's
await page.click(tid('mo-check-move'))
await page.waitForSelector(tid('pin-confirm') + ':not([disabled])')
await page.click(tid('pin-confirm'))
await page.waitForSelector(tid('picker'), { state: 'detached' })
expect(await page.locator(tid('mo-check')).getAttribute('data-pin'), 'paste', 'a pin confirmed unmoved keeps who placed it')

await page.click(tid('mo-place'))
await page.waitForSelector(tid('mo-done'))
await page.keyboard.press('Enter')
await page.waitForSelector(tid('mo-done'), { state: 'detached' })

// 3. The same customer again: the saved address keeps who placed its pin; the
// dropdown says how far, which area, how often.
await page.fill(tid('mo-member'), String(Number(memberA)))
await page.click(tid('mo-find'))
await page.waitForSelector(tid('mo-found'))
await page.waitForSelector(`${tid('mo-check')}[data-pin=paste]`)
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
has(await text(page, tid('mo-use-chat')), '聊天里的定位', 'the chat location button')
await shot('ma5-chat')
await page.click(tid('mo-use-chat'))
await page.waitForSelector(`${tid('mo-check')}[data-pin=chat]`)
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
await page.waitForSelector(`${tid('mo-check')}[data-pin=staff]`)
expect(await addr.inputValue(), `Zamora ${run}`, 'the typed words stay')
has(await text(page, tid('mo-check-tag')), '店员选的', 'a pin staff placed is to be checked')
expect(await page.locator(`${tid('mo-unsure')} input`).isChecked(), true, '"位置待确认" ticked for a pin staff placed')
step('a pin staff place on the map is marked for checking, and "not confirmed"')

// 7. Coordinates far away: the wrong town is seen before the order goes.
await addr.fill('')
await paste('10.3157, 123.8854')
await page.waitForSelector(tid('mo-check-far'))
expect(await page.locator(tid('mo-check-out')).isVisible(), true, 'outside every area')
await shot('ma7-far')
step('a pin far from the store asks whether it is the right town')

// 8. The location link: the customer puts the pin on their own phone, the desk fills in by itself.
await newOrder(phone('916'))
await addr.click()
await addr.pressSequentially(`Poblacion ${run} corner`, { delay: 15 })
await page.waitForSelector(tid('mo-new-addr'))
await page.click(tid('mo-name'))
await page.click(tid('mo-new-link'))
await page.waitForSelector(tid('mo-link-wait'))
const copied = await page.evaluate(() => navigator.clipboard.readText())
has(copied, '在地图上确认送餐位置', 'the words copied for the customer')
const url = (copied.match(/https?:\/\/\S+\/l\/[\w-]+/) || [])[0]
if (!url) throw new Error('no link in ' + copied)
has(await text(page, tid('mo-link-wait')), '等顾客确认位置', 'the desk waits')
await shot('ma8-waiting')
step('"send a location link" copies the words with the link and waits')

const phoneCtx = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: Number(process.env.DPR || 1), locale: 'zh-CN',
  isMobile: true, hasTouch: true, ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
const cp = await phoneCtx.newPage()
cp.on('pageerror', e => errors.push(`customer pageerror: ${e.message}`))
await cp.goto(url.replace(/^https?:\/\/[^/]+/, BASE))
await cp.waitForSelector(tid('picker'))
has(await cp.locator('.pk-head b').innerText(), '请你确认送餐位置', 'the page asks for the store')
expect(await cp.locator(tid('pin-back')).count(), 0, 'nothing to go back to')
// looked up and picked (a place along the street, not on the store: later tests pick near the store)
await cp.fill(tid('pin-search'), `Sampaguita ${run}`)
await cp.click(`${tid('pin-results')} ${tid('pin-place')}:has-text("Sampaguita ${run} Mall")`)
await cp.waitForSelector(tid('pin-results'), { state: 'detached' })
await cp.waitForSelector(tid('pin-confirm') + ':not([disabled])')
await cp.screenshot({ path: `${SHOTS}/ma9-customer-map.png` })
await cp.click(tid('pin-confirm'))
await cp.waitForSelector(tid('pl-place'))
await cp.fill(tid('pl-unit'), '18F 1803')
await cp.fill(tid('pl-note'), 'blue gate')
await cp.screenshot({ path: `${SHOTS}/ma10-customer-form.png` })
await cp.click(tid('pl-send'))
await cp.waitForSelector(tid('pl-sent'))
await cp.screenshot({ path: `${SHOTS}/ma11-customer-sent.png` })
step('the customer, with no account, puts the pin and the unit on their phone')

await page.waitForSelector(`${tid('mo-check')}[data-pin=link]`, { timeout: 20000 })
has(await text(page, tid('mo-check-tag')), '顾客确认', 'the pin is the customer\'s')
if ((await text(page, tid('mo-check-meta'))).includes('距店 0 ')) throw new Error('the customer\'s pick is on the store')
expect(await page.locator(tid('mo-unit')).inputValue(), '18F 1803', 'the unit the customer wrote')
expect(await page.locator(tid('mo-unsure')).count(), 0, 'nothing to confirm on a pin the customer confirmed')
expect(await page.locator(tid('mo-link-wait')).count(), 0, 'no longer waiting')
await shot('ma12-confirmed')
await page.click(tid('mo-place'))
await page.waitForSelector(tid('mo-done'))
if ((await text(page, tid('mo-done-text'))).includes('/l/')) throw new Error('a confirmed place asks again')
await page.keyboard.press('Enter')
await page.waitForSelector(tid('mo-done'), { state: 'detached' })
step('the desk takes the customer\'s answer within seconds')

// the link still opens, on what was sent, until the rider has the food
await cp.reload()
await cp.waitForSelector(tid('pl-sent'))
await phoneCtx.close()

// 9. Staff could not ask: placed "not confirmed", the confirmation carries a link to confirm.
await newOrder(phone('915'))
await addr.click()
await addr.pressSequentially(`Bel-Air ${run} gate`, { delay: 15 })
await page.waitForSelector(tid('mo-new-addr'))
await page.click(tid('mo-name'))
await page.click(tid('mo-new-map'))
await page.locator(tid('pin-place')).nth(1).click()
await page.waitForSelector(tid('pin-confirm') + ':not([disabled])')
await page.click(tid('pin-confirm'))
await page.waitForSelector(`${tid('mo-check')}[data-pin=staff]`)
expect(await page.locator(`${tid('mo-unsure')} input`).isChecked(), true, '"位置待确认" ticked')
await shot('ma13-unsure')
await page.click(tid('mo-place'))
await page.waitForSelector(tid('mo-done'))
const doneText = await text(page, tid('mo-done-text'))
has(doneText, '请点开链接确认送餐位置', 'the confirmation asks the customer to confirm')
has(doneText, '/l/', 'with the link')
await page.keyboard.press('Enter')
await page.waitForSelector(tid('mo-done'), { state: 'detached' })
await page.goto(BASE + '/merchant/orders')
await page.waitForSelector(tid('unsure-tag'))
step('an order placed "not confirmed" carries a link in its confirmation and a tag in the list')

if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('manual address: all good')
})().catch(e => { console.error(e); process.exit(1) })
