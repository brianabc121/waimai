// 上门服务，服务第四批（二） (docs/SERVICE_DESIGN.md §5.9, rule G7, PRICING_CHECK.md S52).
// The seed's cleaning service (clean, owner13) only comes to homes: its area
// is drawn on the map at ₱100 for coming, Rosa (cleaner1) and Joy go to homes.
// A customer signs in, adds their address on the booking page, asks for Rosa
// on a day after today and books 日常保洁: ₱800 and the ₱100 fee, paid after.
// Rosa sets off for it in the work app; the customer sees she is on the way,
// can write to her and call for help; "I am here" too far from the address is
// refused, near it checks the visit in. Rosa calls for help too. The owner's
// home visits page has both calls on top and the visit with where Rosa is; the
// owner deals with one, the platform with the other on its home visits page
// (also the massage check and the countries). The marketplace card says the
// store comes to homes; the desk's own booking asks where, and the address.
// Usage: BASE_URL=http://localhost:8080 node e2e/home.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { addAddress } = require('./lib.cjs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
const step = (s) => console.log('✓ ' + s)
const tid = (id) => `[data-testid="${id}"]`
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const minor = (s) => Math.round(Number(s.replace(/[^\d.]/g, '')) * 100)
const GUEST = 'E2E 上门 ' + Date.now().toString(36)

async function open(viewport, more = {}) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: Number(process.env.DPR || 1), ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1', ...more })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|navigator.vibrate/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user, next = '') {
  await page.goto(BASE + (user === 'admin' ? '/admin/login' : '/login' + (next ? '?next=' + next : '')))
  for (let i = 0; ; i++) {
    await page.fill('input[autocomplete=username]', user)
    await page.fill('input[type=password]', 'demo1234')
    const res = page.waitForResponse(r => r.url().endsWith('/auth/login'))
    await page.click('button.primary')
    if ((await res).status() !== 429 || i >= 5) break
    await page.waitForTimeout(7000)
  }
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
}

try {
  // ---- the customer books a cleaning at home ----
  const cust = await open({ width: 390, height: 844 })
  await cust.goto(BASE + '/account/login?store=clean&next=' + encodeURIComponent('/mall/s/clean'))
  await cust.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
  await cust.check(tid('login-agree'))
  await cust.click(tid('login-send'))
  await cust.waitForURL(u => u.pathname === '/mall/s/clean')
  await cust.waitForSelector(tid('store-services'))
  // where it comes, and from how much: said before there is an address
  await cust.waitForSelector(tid('home-area'))
  expect(/₱100/.test(await cust.locator(tid('home-area')).innerText()) && /Makati/.test(await cust.locator(tid('store-area')).innerText()), 'the fee for coming and the city are on the page')
  await cust.click(tid('svc-item-日常保洁'))
  await cust.click(tid('book-go'))
  await cust.waitForURL(u => /\/mall\/s\/clean\/book$/.test(u.pathname))
  await cust.waitForSelector(tid('book-where'))
  expect(!(await cust.locator(tid('book-where-visit')).count()), 'a store that only comes to homes offers no visit')
  // no address yet: the form opens, the pin where the map opens (in the area)
  await cust.click(tid('book-address-pick'))
  await addAddress(cust, { name: 'E2E 王女士', unit: '8F-2' })
  await cust.waitForSelector(tid('book-address'))
  step('the customer added the address on the booking page')
  // asking for Rosa asks for her free times again: wait for them before picking one
  const rosaTimes = cust.waitForResponse(r => r.url().includes('/booking/slots'))
  await cust.click(tid('book-person-Rosa'))
  await rosaTimes
  const today = new Date().toLocaleDateString('en-CA', { timeZone: 'Asia/Manila' })
  await cust.locator(`${tid('book-day')}:not([disabled]):not([data-day="${today}"])`).first().click()
  await cust.waitForSelector(`${tid('book-day')}.on:not([data-day="${today}"])`)
  const day = await cust.locator(`${tid('book-day')}.on`).getAttribute('data-day')
  await cust.locator(tid('book-time')).first().click()
  await cust.waitForSelector(tid('book-home-fee'))
  const fee = minor(await cust.locator(`${tid('book-home-fee')} span:last-child`).innerText())
  const total = minor(await cust.locator(tid('book-total')).innerText())
  expect(fee === 10000, `the area's fee for coming, got ${fee}`)
  expect(total === 90000, `₱800 and ₱100 for coming, got ${total}`)
  expect(await cust.locator(tid('book-home-at')).count() === 1 && await cust.locator(tid('book-trip')).count() === 1, 'where and the way there are said')
  await cust.fill(tid('book-name'), GUEST)
  await shot(cust, 'home-1-book')
  await cust.click(tid('book-confirm'))
  await Promise.race([cust.waitForURL(u => u.pathname.startsWith('/o/')),
    cust.waitForSelector(tid('book-error')).then(async e => { throw new Error('booking: ' + await e.innerText()) })])
  await cust.waitForSelector(`${tid('svc-status')}[data-status=booked]`)
  await cust.waitForSelector(tid('svc-home'))
  const orderUrl = cust.url()
  step(`booked 日常保洁 at home with Rosa on ${day}: ₱900 with the fee`)

  // next time the store's page says at once that it comes to that address, and a computer has the price with the fee
  await cust.setViewportSize({ width: 1440, height: 900 })
  await cust.goto(BASE + '/mall/s/clean')
  await cust.waitForSelector(`${tid('home-at')}[data-ok=true]`)
  expect(/能上门.*₱100/.test(await cust.locator(tid('home-at')).innerText()), 'it comes there, for ₱100')
  await cust.click(tid('svc-item-日常保洁'))
  await cust.locator(`${tid('book-side')} ${tid('book-time')}`).first().click()
  await cust.waitForSelector(tid('book-side-fee'))
  const side = minor(await cust.locator(tid('book-side-total')).innerText())
  expect(side === 90000, `the panel's price holds the fee for coming, got ${side}`)
  await cust.click(tid('book-go'))
  await cust.waitForURL(u => u.pathname.endsWith('/book') && u.searchParams.get('addr') && u.searchParams.get('where') === 'home')
  await cust.waitForSelector(tid('book-home-fee'))
  await shot(cust, 'home-1b-again')
  await cust.setViewportSize({ width: 390, height: 844 })
  await cust.goto(orderUrl)
  step('the store page says it comes to the address kept, with the fee in the price')

  // ---- Rosa sets off, arrives, calls for help ----
  const rosa = await open({ width: 390, height: 844 }, { permissions: ['geolocation'], geolocation: { latitude: 14.6, longitude: 121.1 } })
  await login(rosa, 'cleaner1', '/work')
  await rosa.waitForSelector(tid('my-service-day'))
  const row = rosa.locator(tid('msd-line')).filter({ hasText: GUEST })
  for (let i = 0; i < 14 && !(await row.count()); i++) {
    const loaded = rosa.waitForResponse(r => r.url().includes('/work/service-day'))
    await rosa.click(tid('msd-next'))
    await loaded
    await rosa.waitForTimeout(200)
  }
  await row.locator(tid('msd-home')).waitFor()
  const href = await row.locator(`${tid('msd-home')} a`).getAttribute('href')
  const [lat, lng] = decodeURIComponent(href.split('query=')[1]).split(',').map(Number)
  expect(lat > 14 && lng > 120, 'the visit has a pin: ' + href)
  await row.locator(tid('msd-depart')).click()
  await row.locator(tid('msd-arrive')).waitFor()
  step('Rosa set off in the work app')

  await cust.goto(orderUrl)
  await cust.waitForSelector(tid('svc-trips'))
  await cust.waitForSelector(tid('svc-c-staff-chat'))
  await shot(cust, 'home-2-on-way')
  step('the customer sees her on the way, and can write to her')

  // far from the address: not there yet
  await row.locator(tid('msd-arrive')).click()
  await rosa.waitForSelector('.banner.bad:has-text("米")')
  await rosa.context().setGeolocation({ latitude: lat + 0.0002, longitude: lng })
  await row.locator(tid('msd-arrive')).click()
  await row.locator(tid('msd-arrived')).waitFor()
  await shot(rosa, 'home-3-arrived')
  step('"I am here" far away was refused; near the address the visit is checked in')

  await cust.reload()
  await cust.waitForSelector(tid('svc-c-help'))
  await cust.click(tid('svc-c-help'))
  await cust.waitForSelector(tid('svc-help-sent'))
  await row.locator(tid('msd-help')).click()
  await rosa.waitForSelector(tid('msd-flash'))
  step('the customer and Rosa both called for help')

  // ---- the owner's home visits page ----
  const desk = await open({ width: 1440, height: 900 })
  await login(desk, 'owner13')
  // a store that only sells services opens on its service orders, which then
  // puts the day in the address (router.replace): a menu click before that
  // is undone by it (failed on CI on 2026-12-22, still on service-orders)
  await desk.waitForURL(/\/merchant\/service-orders\?.*day=/)
  if (!(await desk.locator(tid('nav-home-visits')).isVisible())) await desk.click(tid('nav-svc-fold'))
  await desk.click(tid('nav-home-visits'))
  await desk.waitForURL(/\/merchant\/home-visits/)
  await desk.goto(BASE + '/merchant/home-visits?day=' + day)
  await desk.waitForSelector(tid('hv-row'))
  const mine = desk.locator(tid('hv-row')).filter({ hasText: GUEST })
  await mine.waitFor()
  expect(/米/.test(await mine.locator(tid('hv-way')).innerText()), 'where Rosa is: there, so many metres from the address')
  await desk.waitForSelector(`${tid('hv-help')}[data-side=staff]`)
  await desk.waitForSelector(`${tid('hv-help')}[data-side=customer]`)
  const calls = await desk.locator(tid('hv-help')).count()
  await shot(desk, 'home-4-visits')
  await desk.locator(`${tid('hv-help')}[data-side=staff] ${tid('hv-handle')}`).first().click()
  await desk.waitForFunction(([sel, n]) => document.querySelectorAll(sel).length === n - 1, [tid('hv-help'), calls])
  step('the owner sees both calls on top and the visit; dealt with Rosa\'s')

  // the desk's own booking asks where, and the address
  await desk.goto(BASE + '/merchant/service-orders')
  await desk.click(tid('svc-new'))
  await desk.waitForSelector(`${tid('bk-where-home')}.on`)
  await desk.waitForSelector(tid('bk-addr-line'))
  await desk.waitForSelector(tid('bk-addr-pin'))
  step('the desk books at home with an address and its pin')

  // ---- the platform ----
  const admin = await open({ width: 1360, height: 900 })
  await login(admin, 'admin')
  await admin.goto(BASE + '/admin/home-visits')
  await admin.waitForSelector(tid('admin-home-visits'))
  const open1 = admin.locator(`${tid('ahv-help')}.sos`).filter({ hasText: '顾客' })
  await open1.first().waitFor()
  const before = await admin.locator(`${tid('ahv-help')}.sos`).count()
  await open1.first().locator(tid('ahv-handle')).click()
  await admin.waitForFunction(([sel, n]) => document.querySelectorAll(sel).length === n - 1, [`${tid('ahv-help')}.sos`, before])
  await admin.click(tid('ahv-tab-stores'))
  await admin.click(tid('ahv-tab-countries'))
  await admin.fill(tid('ahv-country-code'), 'KH')
  await admin.click(tid('ahv-country-save'))
  const kh = admin.locator(tid('ahv-country')).filter({ hasText: 'KH' })
  await kh.waitFor()
  await kh.locator('button').click()   // on again
  await admin.waitForFunction(sel => [...document.querySelectorAll(sel)].some(r => r.textContent.includes('KH') && r.textContent.includes('开')), tid('ahv-country'))
  await shot(admin, 'home-5-platform')
  step('the platform dealt with the customer\'s call; countries turned off and on')

  // ---- the marketplace card ----
  const stores = await cust.evaluate(async () => (await (await fetch('/api/v1/mall/services?lat=14.556&lng=121.023')).json()).stores)
  const clean = stores.find(s => s.slug === 'clean')
  expect(clean && clean.home && !clean.visit, 'the marketplace says the cleaning service comes to homes')
  step('the marketplace card says it comes to homes')

  const phone = await open({ width: 390, height: 844 })
  await login(phone, 'owner13')
  await phone.goto(BASE + '/merchant/home-visits?day=' + day)
  await phone.waitForSelector(tid('hv-row'))
  const wide = await phone.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(wide <= 1, `no sideways scroll on a phone (${wide}px)`)
  await shot(phone, 'home-6-phone')
  step('the home visits page fits a phone')

  if (errors.length) throw new Error(errors.join('\n'))
  console.log('home e2e passed')
} catch (e) {
  console.error(e)
  console.error(errors.join('\n'))
  process.exitCode = 1
} finally {
  await browser.close()
}

})()
