// 预约到店，服务第一批 (docs/BOOKING_DESIGN.md, docs/ORDER_KIND_DESIGN.md).
// The seed's hair salon (salon) sells only services: Amy (总监) cuts for
// ₱500 instead of ₱300, and asking for her by name adds ₱50 (点钟费).
// First the foot spa's store page on a phone and a computer: lengths on one
// card, an add-on, the first free times, a person's page, the search. On the
// computer the card on the right picks who and when, the next page confirms,
// and what was filled in is still there after signing in.
// A customer signs in, picks 男士剪发 on the store's page, asks for Amy, takes
// the first free time and books (₱550); the service order shows on their
// order page, they move it to another time, and it is in their orders.
// The owner finds it on the service orders, checks the guest in, starts and
// finishes the cut and takes ₱550; the calendar and the schedule open. Amy
// sees her bookings in the work app ("my day"). The foot spa's calendar shows
// its rooms and beds.
// Usage: BASE_URL=http://localhost:8080 node e2e/booking.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const tid = (id) => `[data-testid="${id}"]`
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const flat = async (loc) => (await loc.innerText()).replace(/\s+/g, ' ')
const expectText = async (loc, re, what) => { const s = await flat(loc); if (!re.test(s)) throw new Error(`${what}: "${s}" does not match ${re}`) }
const expect = (ok, what) => { if (!ok) throw new Error(what) }

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: Number(process.env.DPR || 1), ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user, next = '') {
  await page.goto(BASE + '/login' + (next ? '?next=' + next : ''))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}

try {
  // ---- the store page of a foot spa (docs/SERVICE_STORE_STYLE_DESIGN.md), nobody signed in ----
  const look = await open({ width: 390, height: 844 })
  await look.goto(BASE + '/mall/s/spa')
  await look.waitForSelector(tid('service-head'))
  await look.waitForSelector(tid('soon-first'))
  // three lengths on one card: 60 minutes ₱600, 90 ₱900
  const massage = look.locator(tid('svc-card-全身推拿'))
  await expectText(massage, /60 分钟 90 分钟 2 小时.*₱600/, 'the lengths of a massage on its card')
  expect(!(await look.locator(tid('book-bar')).count()), 'nothing picked, no bar')
  await massage.locator(`${tid('svc-len')}[data-min="90"]`).click()
  await expectText(massage, /₱900/, 'the price of 90 minutes')
  await look.click(tid('svc-item-全身推拿'))
  await expectText(look.locator(tid('book-bar')), /已选 1 项 · 90 分钟.*₱900/, 'what was picked')
  // its page: hot stones (₱200, 15 minutes) with it
  await look.click(tid('svc-open-全身推拿'))
  await look.locator(tid('svc-sheet')).getByRole('button', { name: /热石/ }).click()
  await shot(look, 'booking-0-sheet')
  await look.click(tid('sheet-pick'))
  await expectText(look.locator(tid('book-bar')), /1 小时 45 分.*₱1,100/, 'with hot stones')
  await expectText(massage, /60 分钟 90 分钟 2 小时.*₱1,100/, 'the lengths say the lengths, not the add-on')
  const soonDay = look.locator(`${tid('soon-day')}:not([disabled])`).nth(1)
  const on = await soonDay.getAttribute('data-day')
  await soonDay.click()
  await shot(look, 'booking-0-store')
  await look.click(tid('book-go'))
  await look.waitForURL(u => /\/mall\/s\/spa\/book$/.test(u.pathname))
  await look.waitForSelector(`${tid('book-day')}.on[data-day="${on}"]`)
  await look.locator(tid('book-time')).first().click()
  await look.waitForSelector(tid('book-total'))
  // the amount the store page said is the server's
  await expectText(look.locator(tid('book-total')), /1,100/, '90 minutes ₱900 and hot stones ₱200')
  step('the spa\'s page: a length and an add-on picked go to the booking page with the day, ₱1,100 on both')

  // a computer: the card on the right instead of the bar; a person's page first, nothing picked for the guest
  const wide = await open({ width: 1440, height: 900 })
  await wide.goto(BASE + '/mall/s/spa')
  await wide.waitForSelector(tid('book-side'))
  await wide.click(tid('book-go'))
  await expectText(wide.locator(tid('book-side-need')), /还差：选一个项目/, 'the button says what is missing')
  await wide.locator(tid('svc-person-Lily')).click()
  await wide.locator(tid('person-time')).first().waitFor()
  await wide.click(tid('person-go'))
  await wide.waitForSelector(tid('person-pick-first'))
  await wide.click(tid('look-close'))
  await wide.click(tid('svc-item-足底按摩'))
  await expectText(wide.locator(tid('book-side-line')), /足底按摩.*₱400/, 'the service on the right')
  expect(!(await wide.locator(tid('book-bar')).count()), 'no bar at the foot on a computer')
  // the search finds services and people
  await wide.click(tid('search-toggle'))
  await wide.fill(tid('search-box'), '推拿')
  await wide.waitForFunction(() => document.querySelectorAll('[data-testid^="svc-card-"]').length === 1)
  await wide.locator(tid('svc-person-Mark')).waitFor()
  await shot(wide, 'booking-0-wide')
  step('on a computer: what is picked on the right, a person\'s free times, the search')
  // who and when on the right too: the times are Mark's, the total the server's
  const marks = wide.waitForResponse(r => r.url().includes('/booking/slots') && /"staff_id":[1-9]/.test(r.request().postData()))
  await wide.locator(tid('book-side')).locator(tid('book-person-Mark')).click()
  await marks
  await wide.click(tid('book-go'))
  await expectText(wide.locator(tid('book-side-need')), /还差：选一个时间/, 'a time is missing')
  await wide.locator(`${tid('book-day')}:not([disabled])`).nth(1).click()
  const at = (await wide.locator(tid('book-time')).first().innerText()).trim()
  await wide.locator(tid('book-time')).first().click()
  await wide.locator(tid('book-side-need')).waitFor({ state: 'detached' })
  await wide.waitForFunction(x => document.querySelector('[data-testid="book-side"] .tot')?.textContent.includes(x + '–'), at)
  const sum = (await wide.locator(tid('book-side-total')).innerText()).trim()
  await shot(wide, 'booking-0-side')
  await wide.click(tid('book-go'))
  await wide.waitForURL(u => /\/mall\/s\/spa\/book$/.test(u.pathname))
  await expectText(wide.locator(tid('book-who-done')), /Mark/, 'who was asked for')
  await expectText(wide.locator(tid('book-when-done')), new RegExp(at), 'the time picked on the store page')
  await wide.waitForSelector(tid('book-total'))
  expect((await wide.locator(tid('book-total')).innerText()).trim() === sum, 'the same total on both pages')
  expect(!(await wide.locator(tid('me-side')).count()), 'no menu of 我的 beside the booking')
  await wide.fill(tid('book-name'), 'E2E 陈先生')
  await wide.click(tid('book-confirm'))
  await wide.waitForURL(u => u.pathname === '/account/login')
  await wide.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
  await wide.check(tid('login-agree'))
  await wide.click(tid('login-send'))
  await wide.waitForURL(u => /\/mall\/s\/spa\/book$/.test(u.pathname))
  await expectText(wide.locator(tid('book-who-done')), /Mark/, 'who was asked for, after signing in')
  await expectText(wide.locator(tid('book-when-done')), new RegExp(at), 'the time, after signing in')
  expect(await wide.locator(tid('book-name')).inputValue() === 'E2E 陈先生', 'the name, after signing in')
  await shot(wide, 'booking-0-confirm')
  await wide.context().close()
  step(`on a computer: Mark at ${at} for ${sum} picked on the right, confirmed on the next page, kept through signing in`)

  // ---- the customer books ----
  const cust = await open({ width: 390, height: 844 })
  await cust.goto(BASE + '/account/login?store=salon&next=' + encodeURIComponent('/mall/s/salon'))
  await cust.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
  await cust.check(tid('login-agree'))
  await cust.click(tid('login-send'))
  await cust.waitForURL(u => u.pathname === '/mall/s/salon')
  await cust.waitForSelector(tid('store-services'))
  // a store that only sells services shows its services and people, no cart
  expect(!(await cust.locator(tid('store-sides')).count()), 'a store that only sells services has no goods side')
  // the people are read apart from the services, and may come after them
  await cust.locator(tid('svc-person-Amy')).first().waitFor()
  expect(await cust.locator(tid('svc-person-Amy')).count() === 1, 'Amy is on the store page')
  await cust.click(tid('svc-item-男士剪发'))
  await cust.click(tid('book-go'))
  await cust.waitForURL(u => /\/mall\/s\/salon\/book$/.test(u.pathname))
  await cust.waitForSelector(tid('book-line'))
  const amys = cust.waitForResponse(r => r.url().includes('/booking/slots') && /"staff_id":[1-9]/.test(r.request().postData()))
  await cust.click(tid('book-person-Amy'))
  await amys
  await cust.waitForSelector(`${tid('book-day')}.on`)
  // a day after today: a time today may be too near to move (the store's
  // "change up to … before"), whenever the test runs
  const today = new Date().toLocaleDateString('en-CA', { timeZone: 'Asia/Manila' })
  await cust.locator(`${tid('book-day')}:not([disabled]):not([data-day="${today}"])`).first().click()
  await cust.waitForSelector(`${tid('book-day')}.on:not([data-day="${today}"])`)
  const day = await cust.locator(`${tid('book-day')}.on`).getAttribute('data-day')
  const times = cust.locator(tid('book-time'))
  await times.first().waitFor()
  expect(await times.count() >= 2, 'at least two free times on ' + day)
  const first = (await times.first().innerText()).trim()
  await times.first().click()
  await cust.waitForSelector(tid('book-total'))
  await expectText(cust.locator(tid('book-total')), /550/, 'Amy (总监 ₱500) and asking for her (₱50)')
  // the store needs a name to call the guest by: it stays on the device for the next time
  await cust.click(tid('book-confirm'))
  await cust.waitForSelector(tid('book-name-need'))
  expect(/\/book$/.test(new URL(cust.url()).pathname), 'no booking without a name')
  await cust.fill(tid('book-name'), 'E2E 王先生')
  await shot(cust, 'booking-1-book')
  await cust.click(tid('book-confirm'))
  await Promise.race([cust.waitForURL(u => u.pathname.startsWith('/o/')),
    cust.waitForSelector(tid('book-error')).then(async e => { throw new Error('booking: ' + await e.innerText() + ' at ' + cust.url()) })])
  await cust.waitForSelector(`${tid('svc-status')}[data-status=booked]`)
  await expectText(cust.locator(tid('svc-when')), new RegExp(first), 'the time booked')
  // more is added at the store, not from the order page
  expect(!(await cust.locator(tid('act-addon')).count()), 'no add-on for a service order')
  step(`the customer booked 男士剪发 with Amy on ${day} at ${first}: ₱550`)

  // moving it to another free time of the day
  await cust.click(tid('svc-c-move'))
  await cust.waitForSelector(tid('svc-c-picker'))
  const other = cust.locator(tid('svc-c-time')).filter({ hasNotText: first }).first()
  await other.waitFor()
  const moved = (await other.innerText()).trim()
  await other.click()
  await cust.click(tid('svc-c-move-go'))
  await cust.waitForFunction(([sel, t]) => document.querySelector(sel)?.textContent?.includes(t), [tid('svc-when'), moved])
  await shot(cust, 'booking-2-order')
  const orderUrl = cust.url()
  step(`moved to ${moved}`)

  await cust.goto(BASE + '/orders')
  await cust.waitForSelector(tid('card-when'))
  await expectText(cust.locator(tid('card-when')).first(), new RegExp(moved), 'the booking in the orders')
  expect(await cust.locator(tid('card-change')).count() >= 1, 'a booking ahead can be changed from the list')
  step('the booking is in the customer\'s orders')

  // ---- the store: check in, start, finish, take the money ----
  const desk = await open({ width: 1280, height: 860 })
  await login(desk, 'owner10')
  await desk.goto(BASE + '/merchant/service-orders')
  await desk.waitForSelector(tid('svc-orders'))
  await desk.fill(tid('svc-day'), day)
  const row = desk.locator(`${tid('svc-row')}[data-time="${moved}"]`)
  await row.waitFor()
  await row.click()
  await desk.waitForSelector(`${tid('svc-panel')} ${tid('svc-status')}[data-status=booked]`)
  await desk.click(tid('svc-arrive'))
  await desk.waitForSelector(`${tid('svc-status')}[data-status=arrived]`)
  await desk.click(tid('svc-start'))
  await desk.waitForSelector(`${tid('svc-line')}[data-status=in_service]`)
  await desk.click(tid('svc-finish'))
  await desk.waitForSelector(`${tid('svc-status')}[data-status=to_pay]`)
  await desk.click(tid('svc-pay-open'))
  await desk.waitForSelector(tid('svc-pay'))
  await expectText(desk.locator(tid('svc-due')), /550/, 'what the guest pays')
  await shot(desk, 'booking-3-pay')
  await desk.click(tid('svc-pay-go'))
  await desk.waitForSelector(`${tid('svc-panel')} ${tid('svc-status')}[data-status=done]`)
  await expectText(desk.locator(tid('svc-total')), /550/, 'paid')
  step('the store checked the guest in, did the cut and took ₱550')

  await cust.goto(orderUrl)
  await cust.waitForSelector(`${tid('svc-status')}[data-status=done]`)
  step('the customer sees it done')

  await desk.goto(BASE + '/merchant/booking')
  await desk.waitForSelector(tid('cal-grid'))
  // a column for each of the three stylists
  await desk.waitForFunction(sel => document.querySelectorAll(sel).length === 3, tid('cal-col'))
  await shot(desk, 'booking-4-calendar')
  await desk.goto(BASE + '/merchant/schedule')
  await desk.waitForSelector(tid('svc-setup'))
  // the weekly hours of the three stylists
  await desk.waitForFunction(sel => document.querySelectorAll(sel).length >= 3, tid('sch-row'))
  step('the booking calendar and the schedule open')

  // ---- the foot spa: its rooms and beds on the calendar ----
  const spa = await open({ width: 1280, height: 860 })
  await login(spa, 'owner11')
  await spa.goto(BASE + '/merchant/booking?view=rooms')
  await spa.waitForSelector(`${tid('cal-view-rooms')}.on`)
  // three single rooms, a double room and six foot spa chairs, from the industry's examples
  await spa.waitForFunction(sel => document.querySelectorAll(sel).length === 10, `${tid('cal-col')}[data-room]`)
  // the seed's booking tomorrow takes a single room
  await spa.click(tid('cal-next'))
  await spa.waitForSelector(`${tid('cal-col')}[data-room] ${tid('cal-block')}[data-kind=stay]`)
  await shot(spa, 'booking-6-rooms')
  await spa.click(tid('cal-view-staff'))
  await spa.waitForSelector(`${tid('cal-col')}[data-staff]`)
  step('the foot spa sees its rooms and beds on the calendar')

  // ---- Amy's day in the work app ----
  const amy = await open({ width: 390, height: 844 })
  // staff without back-office pages land on the workbench
  await login(amy, 'stylist1', '/work')
  await amy.waitForURL('**/work')
  await amy.waitForSelector(tid('my-service-day'))
  // the seed's booking with Amy is tomorrow at 11:00
  await amy.click(tid('msd-next'))
  await amy.waitForSelector(tid('msd-line'))
  await shot(amy, 'booking-5-myday')
  step('Amy sees her bookings in the work app')
} catch (e) {
  console.error(e)
  errors.push(String(e && e.message || e))
} finally {
  await browser.close()
}
if (errors.length) { console.error('FAIL\n' + errors.join('\n')); process.exit(1) }
console.log('PASS')
})()
