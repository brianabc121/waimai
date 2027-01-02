// 课程名额，服务第四批（三） (docs/SERVICE_DESIGN.md §5.11, rule G9,
// PRICING_CHECK.md S53, BALANCE_CHECK.md B-S20). The seed's yoga studio (yoga,
// owner14) has flow yoga tomorrow at 10:30 with Ana (yogi1) and pilates at
// 7 pm with Ben, each weekly for four weeks; Grace and Leo have seats in
// tomorrow's flow yoga. A customer signs in and books a seat on the store's
// timetable. The owner sees the roster, adds a member at the desk, turns on
// "a late cancel or a miss takes a use of the card" and puts on a class of one
// seat the day after tomorrow. The customer takes that seat; a second
// customer finds it full and joins the waitlist; the first gives it up early
// and the second gets the seat. Ana checks the first customer in on the work
// app; the service calendar shows the class over Ana's time; the timetable
// fits a phone.
// Usage: BASE_URL=http://localhost:8080 node e2e/classes.cjs   (needs seed data)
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
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const RUN = Date.now().toString(36)
const A = 'E2E 学员 ' + RUN, B = 'E2E 候补 ' + RUN
const dayIn = (n) => new Date(Date.now() + n * 86400000).toLocaleDateString('en-CA', { timeZone: 'Asia/Manila' })
const later = dayIn(2)
// the seed put flow yoga on "tomorrow" by the clock when it ran; a run that
// passes midnight in Manila after the seed finds it today: its day from the store
const manilaDay = (iso) => new Date(iso).toLocaleDateString('en-CA', { timeZone: 'Asia/Manila' })
const manilaTime = (iso) => new Date(iso).toLocaleTimeString('en-GB', { timeZone: 'Asia/Manila', hour: '2-digit', minute: '2-digit' })
const seeded = (await (await fetch(BASE + '/api/v1/stores/yoga/classes?days=7')).json()).sessions
  .find(c => c.name === '流瑜伽团课' && manilaTime(c.starts_at) === '10:30')
if (!seeded) throw new Error('no flow yoga at 10:30 this week: the seed puts one on tomorrow')
const tomorrow = manilaDay(seeded.starts_at)

async function open(viewport, name = '') {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: Number(process.env.DPR || 1), ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|navigator.vibrate/.test(m.text())) errors.push(`console: ${m.text()}`) })
  // the name the store calls a guest is asked once; the rest are confirms
  page.on('dialog', d => d.type() === 'prompt' ? d.accept(name) : d.accept())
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
async function guest(name) {
  const page = await open({ width: 390, height: 844 }, name)
  const next = '/mall/s/yoga?tab=classes'
  await page.goto(BASE + '/account/login?store=yoga&next=' + encodeURIComponent(next))
  await page.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
  await page.check(tid('login-agree'))
  await page.click(tid('login-send'))
  await page.waitForURL(u => u.pathname === '/mall/s/yoga')
  await page.waitForSelector(tid('store-classes'))
  return page
}
// a class on the store's page, by its name and its start
// the timetable shows a day at a time: the one of the strip
const openDay = async (page, day) => { await page.click(`${tid('sc-day')}[data-day="${day}"]`); await page.waitForSelector(`${tid('sc-day')}.on[data-day="${day}"]`) }
const classCard = (page, name, at) => page.locator(`${tid('sc-class')}[data-name="${name}"]`).filter({ hasText: at })

try {
  // ---- a customer books a seat ----
  const a = await guest(A)
  // the first day with a class to take is open; a day with none cannot be
  expect(await a.locator(`${tid('sc-day')}.on`).getAttribute('data-day') === tomorrow, 'tomorrow is the first day with classes')
  expect(await a.locator(tid('sc-day')).count() === 7, 'a week of days')
  expect((await a.locator('.shoptabs .on').innerText()).startsWith('课表'), 'the tab is the timetable')
  const flow = classCard(a, '流瑜伽团课', '10:30').first()
  await flow.waitFor()
  expect(/剩 \d+ 个名额/.test(await flow.innerText()), 'the seats left are shown')
  expect(!(await a.locator(`${tid('svc-item-流瑜伽团课')}`).count()), 'a class is not picked like a service by the time')
  await flow.locator(tid('sc-book')).click()
  await a.waitForSelector(tid('sc-note'))
  await flow.locator(`${tid('sc-mine')}[data-status=booked]`).waitFor()
  await shot(a, 'classes-1-booked')
  step('the customer booked a seat in tomorrow\'s flow yoga')

  // ---- the owner's timetable ----
  const desk = await open({ width: 1440, height: 900 })
  await login(desk, 'owner14')
  if (!(await desk.locator(tid('nav-classes')).isVisible())) await desk.click(tid('nav-svc-fold'))
  await desk.click(tid('nav-classes'))
  await desk.waitForURL(/\/merchant\/classes/)
  await desk.goto(BASE + '/merchant/classes?day=' + tomorrow)
  await desk.locator(`${tid('cl-session')}[data-name="流瑜伽团课"][data-time="10:30"]`).click()
  await desk.waitForSelector(tid('cl-roster'))
  for (const n of ['Grace', 'Leo', A]) await desk.locator(`${tid('cl-seat')}[data-name="${n}"][data-status=booked]`).waitFor()
  // a member added at the desk
  await desk.click(tid('cl-add-open'))
  await desk.fill(tid('cl-add-phone'), '9170000199')
  await desk.fill(tid('cl-add-name'), 'E2E 会员 ' + RUN)
  await desk.click(tid('cl-add-go'))
  await desk.locator(`${tid('cl-seat')}[data-name="E2E 会员 ${RUN}"]`).waitFor()
  expect(/已约 4\/10/.test(await desk.locator(tid('cl-fill')).innerText()), 'four of ten seats taken')
  await shot(desk, 'classes-2-roster')
  step('the owner sees the roster and added a member at the desk')

  // a late cancel or a miss takes a use of the card
  await desk.goto(BASE + '/merchant/schedule?tab=rules')
  await desk.waitForSelector(tid('sch-class-deduct'))
  expect(await desk.inputValue(tid('sch-class-late')) === '240', 'late after 4 hours before, as the industry starts')
  await desk.check(tid('sch-class-deduct'))
  await desk.click(tid('sch-rules-save'))
  await desk.waitForSelector(tid('sch-saved'))
  step('the owner turned on taking a use for a late cancel or a miss')

  // a class of one seat the day after tomorrow
  await desk.goto(BASE + '/merchant/classes?day=' + tomorrow)
  await desk.click(tid('cl-plan'))
  await desk.waitForSelector(tid('cl-form'))
  await desk.selectOption(tid('cl-item'), await desk.locator(`${tid('cl-item')} option`, { hasText: '流瑜伽团课' }).getAttribute('value'))
  await desk.fill(tid('cl-form-day'), later)
  await desk.fill(tid('cl-form-time'), '14:00')
  await desk.selectOption(tid('cl-teacher'), { label: 'Ana' })
  await desk.fill(tid('cl-seats'), '1')
  await desk.fill(tid('cl-online'), '1')
  await desk.click(tid('cl-save'))
  await Promise.race([desk.waitForSelector(tid('cl-panel')),
    desk.waitForSelector(tid('cl-error')).then(async e => { throw new Error('planning: ' + await e.innerText()) })])
  expect(/已约 0\/1/.test(await desk.locator(tid('cl-fill')).innerText()), 'the new class has one seat')
  step('the owner put on a class of one seat the day after tomorrow')

  // ---- full, the waitlist, a seat given up ----
  await a.reload()
  await openDay(a, later)
  const one = classCard(a, '流瑜伽团课', '14:00')
  await one.waitFor()
  // one seat left is said in red
  expect(await one.locator(`${tid('sc-left')}.red`).count() === 1, 'few seats left stand out')
  expect(/扣一次卡/.test(await a.locator(`${tid('store-classes')} .rule`).innerText()), 'the rule says a use is taken')
  await one.locator(tid('sc-book')).click()
  await one.locator(`${tid('sc-mine')}[data-status=booked]`).waitFor()
  const b = await guest(B)
  await openDay(b, later)
  const full = classCard(b, '流瑜伽团课', '14:00')
  await full.locator(tid('sc-wait')).click()
  await full.locator(`${tid('sc-mine')}[data-status=waitlist]`).waitFor()
  expect(/候补第 1 位/.test(await full.innerText()), 'first on the waitlist')
  await shot(b, 'classes-3-waiting')
  step('the second customer found it full and joined the waitlist')

  await one.locator(tid('sc-give-up')).click()
  await a.waitForSelector(`${tid('sc-note')}:has-text("已取消")`)
  await b.reload()
  await openDay(b, later)
  await classCard(b, '流瑜伽团课', '14:00').locator(`${tid('sc-mine')}[data-status=booked]`).waitFor()
  await desk.goto(BASE + '/merchant/classes?day=' + later)
  await desk.locator(`${tid('cl-session')}[data-time="14:00"]`).click()
  await desk.locator(`${tid('cl-seat')}[data-name="${B}"][data-status=booked]`).waitFor()
  await desk.locator(`${tid('cl-gone')}[data-name="${A}"][data-status=cancelled]`).waitFor({ state: 'attached' })
  step('the first gave it up early and the second got the seat')

  // ---- Ana checks the customer in ----
  const ana = await open({ width: 390, height: 844 })
  await login(ana, 'yogi1', '/work')
  await ana.waitForSelector(tid('my-service-day'))
  const cls = ana.locator(`${tid('msd-class')}[data-name="流瑜伽团课"]`)
  for (let i = 0; i < 3 && !(await cls.count()); i++) {
    const loaded = ana.waitForResponse(r => r.url().includes('/work/service-day'))
    await ana.click(tid('msd-next'))
    await loaded
    await ana.waitForTimeout(200)
  }
  const seat = cls.first().locator(`${tid('msd-seat')}[data-name="${A}"]`)
  await seat.locator(tid('msd-seat-arrive')).click()
  await cls.first().locator(`${tid('msd-seat')}[data-name="${A}"][data-status=attended]`).waitFor()
  expect(!(await cls.first().locator(tid('msd-seat-miss')).count()), 'no one is missed before the class starts')
  await shot(ana, 'classes-4-work')
  step('Ana checked the customer in on the work app')

  // ---- the calendar and a phone ----
  await desk.goto(BASE + '/merchant/booking?day=' + tomorrow)
  await desk.locator(`${tid('cal-block')}[data-kind=class]`).first().waitFor()
  step('the calendar shows the class over the teacher\'s time')

  const phone = await open({ width: 390, height: 844 })
  await login(phone, 'owner14')
  await phone.goto(BASE + '/merchant/classes?day=' + tomorrow)
  await phone.waitForSelector(tid('cl-session'))
  const wide = await phone.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(wide <= 1, `no sideways scroll on a phone (${wide}px)`)
  await shot(phone, 'classes-5-phone')
  step('the timetable fits a phone')

  if (errors.length) throw new Error(errors.join('\n'))
  console.log('classes e2e passed')
} catch (e) {
  console.error(e)
  console.error(errors.join('\n'))
  process.exitCode = 1
} finally {
  await browser.close()
}

})()
