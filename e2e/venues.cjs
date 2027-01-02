// 计时场地，服务第四批 (docs/SERVICE_DESIGN.md §5.10, rule G6, PRICING_CHECK.md S51).
// The seed's billiard hall (pool, owner12) has six tables by the half hour and
// three karaoke rooms by the hour; table 1 has been timed since the seed ran,
// with two colas on it. The owner opens table 2 for a walk-in and undoes it
// (opened by mistake, within the grace); on table 1 pauses, goes on, moves the
// guests to table 3; what the card says the bill would be now is what the
// bill asks once the clock is stopped; paid, both tables are free. The time
// price is shown on the kinds in Schedule → Rooms and beds. A phone width.
// Usage: BASE_URL=http://localhost:8080 node e2e/venues.cjs   (needs seed data)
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
const table = (name) => `${tid('venue-table')}[data-name="${name}"]`
const minor = (s) => Math.round(Number(s.replace(/[^\d.]/g, '')) * 100)

async function open(viewport) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: Number(process.env.DPR || 1), ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|navigator.vibrate/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user) {
  await page.goto(BASE + '/login')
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
const store = async () => (await (await fetch(BASE + '/api/v1/stores/pool/booking')).json()).venues
const state = (page, name) => page.locator(table(name)).getAttribute('data-state')
const waitState = (page, name, s) => page.waitForSelector(`${table(name)}[data-state="${s}"]`)

try {
  // ---- what a guest sees: the tables with their price, and how many are free ----
  const guest = await open({ width: 390, height: 844 })
  await guest.goto(BASE + '/mall/s/pool')
  const card = guest.locator(`${tid('venue-kind')}[data-name="台球桌"]`)
  await card.waitFor()
  expect(/6 张.*每 30 分钟/.test(await card.innerText()), 'six tables by the half hour')
  expect(minor(await card.locator(tid('venue-price')).innerText()) === 9000 && minor(await card.locator(tid('venue-peak')).innerText()) === 12000, '₱90, ₱120 at peak')
  expect(/每天 18:00–02:00/.test(await card.innerText()), 'when the peak is')
  expect((await store()).find(v => v.name === '台球桌').free === 5, 'table 1 is on, five are free')
  expect((await guest.locator(tid('venue-ask')).getAttribute('href')) === '/chat/pool', 'not booked online: the guest asks the store')
  expect(!(await guest.locator(tid('venue-book')).count()), 'nothing to book')
  expect((await guest.locator('.shoptabs .on').innerText()).startsWith('场地'), 'the tab is the tables')
  await shot(guest, 'venues-0-store')
  step('the store page shows the tables, their price and how many are free')

  const desk = await open({ width: 1440, height: 900 })
  await login(desk, 'owner12')
  // under 服务订单 in the menu
  if (!(await desk.locator(tid('nav-venues')).isVisible())) await desk.click(tid('nav-svc-fold'))
  await desk.click(tid('nav-venues'))
  await desk.waitForURL(/\/merchant\/venues/)
  await waitState(desk, '台球桌 1', 'running')
  expect(await desk.locator(tid('venue-table')).count() === 9, 'six tables and three rooms')
  expect(await state(desk, '台球桌 2') === 'free', 'table 2 free')
  await shot(desk, 'venues-1-board')
  step('the tables page: table 1 is being timed, the others are free')

  // ---- a walk-in on table 2, opened by mistake ----
  await desk.click(table('台球桌 2'))
  await desk.waitForSelector(tid('venue-open'))
  await desk.click(tid('venue-open-go'))
  await waitState(desk, '台球桌 2', 'running')
  await desk.click(table('台球桌 2'))
  await desk.waitForSelector(tid('venue-card'))
  expect(minor(await desk.locator(tid('venue-total')).innerText()) === 0, 'nothing to pay yet')
  await desk.click(tid('venue-undo'))
  await waitState(desk, '台球桌 2', 'free')
  step('table 2 opened for a walk-in and undone within the grace')

  // ---- table 1: pause, go on, move to table 3 ----
  await desk.click(table('台球桌 1'))
  await desk.waitForSelector(tid('venue-card'))
  await desk.waitForSelector(`${tid('svc-panel')} ${tid('svc-goods')}`)
  await shot(desk, 'venues-2-clock')
  await desk.click(tid('venue-pause'))
  await waitState(desk, '台球桌 1', 'paused')
  // kept for them: not offered to anyone else
  await desk.click(table('台球桌 1'))
  await desk.waitForSelector(tid('venue-resume'))
  await desk.click(tid('venue-resume'))
  await waitState(desk, '台球桌 1', 'running')
  step('table 1 paused (the stretch goes on the bill) and timed again')
  await desk.click(table('台球桌 1'))
  await desk.click(tid('venue-switch'))
  await desk.locator(tid('venue-switch-to')).selectOption({ label: '台球桌 3' })
  await desk.click(tid('venue-switch-go'))
  await waitState(desk, '台球桌 3', 'running')
  await waitState(desk, '台球桌 1', 'free')
  step('the guests moved to table 3; table 1 is free')

  // ---- the bill: what the card says now is what is asked ----
  await desk.click(table('台球桌 3'))
  await desk.waitForSelector(tid('venue-card'))
  await desk.waitForTimeout(500)
  const now = minor(await desk.locator(tid('venue-total')).innerText())
  expect(now >= 12000, `two colas at least, got ${now}`)
  await shot(desk, 'venues-3-moved')
  await desk.click(tid('svc-pay-open'))
  await desk.waitForSelector(tid('svc-pay'))
  const due = minor(await desk.locator(tid('svc-due')).innerText())
  expect(due === now, `billed ${due}, the card said ${now}`)
  await shot(desk, 'venues-4-pay')
  await desk.click(tid('svc-pay-go'))
  await desk.waitForSelector(`${tid('svc-panel')} ${tid('svc-status')}[data-status=done]`)
  await waitState(desk, '台球桌 3', 'free')
  step(`stopped and paid ${due / 100}: the clock stopped first, the amount the card showed`)

  // ---- the time price on the kinds ----
  await desk.goto(BASE + '/merchant/schedule?tab=rooms')
  await desk.waitForSelector(tid('sch-kind-timed'))
  expect(await desk.locator(tid('sch-kind-timed')).count() === 2, 'two kinds charged by the time')
  await shot(desk, 'venues-5-kinds')
  step('Schedule → Rooms and beds shows each kind\'s time price')

  // ---- the owner lets guests book the tables online ----
  const online = on => desk.evaluate(async on => {
    const h = { 'X-Requested-With': 'e2e', 'X-Session': 'staff', 'Content-Type': 'application/json' }
    const me = await (await fetch('/api/v1/auth/me', { headers: h })).json()
    const bid = JSON.stringify(me).match(/"branch_id":(\d+)/)[1]
    const menu = await (await fetch(`/api/v1/merchant/branches/${bid}/menu`, { headers: h })).json()
    const it = menu.categories.flatMap(c => c.items.map(i => ({ ...i, category_id: c.id }))).find(i => i.name === '台球桌')
    const r = await fetch(`/api/v1/merchant/branches/${bid}/items/${it.id}`, { method: 'PUT', headers: h, body: JSON.stringify({ ...it, service: { ...it.service, online_bookable: on } }) })
    return r.ok ? '' : r.status + ' ' + await r.text()
  }, on)
  let bad = await online(true)
  expect(!bad, 'online booking on: ' + bad)
  await guest.reload()
  await card.locator(tid('venue-book')).click()
  await guest.waitForURL(u => u.pathname === '/mall/s/pool/book')
  await guest.locator(`${tid('book-day')}:not([disabled])`).nth(1).click()
  await guest.locator(tid('book-time')).first().click()
  await guest.waitForSelector(tid('book-total'))
  const booked = minor(await guest.locator(tid('book-total')).innerText())
  // an hour is two blocks, each ₱90 or at peak ₱120
  expect([18000, 21000, 24000].includes(booked), `an hour by the plan told, got ${booked}`)
  await shot(guest, 'venues-5b-book')
  bad = await online(false)
  expect(!bad, 'online booking off again: ' + bad)
  step('with online booking on, 约时间 books an hour at the price told')

  const phone = await open({ width: 390, height: 844 })
  await login(phone, 'owner12')
  await phone.goto(BASE + '/merchant/venues')
  await phone.waitForSelector(tid('venue-table'))
  const wide = await phone.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(wide <= 1, `no sideways scroll on a phone (${wide}px)`)
  await shot(phone, 'venues-6-phone')
  step('the tables page fits a phone')

  if (errors.length) throw new Error(errors.join('\n'))
  console.log('venues e2e passed')
} catch (e) {
  console.error(e)
  console.error(errors.join('\n'))
  process.exitCode = 1
} finally {
  await browser.close()
}

})()
