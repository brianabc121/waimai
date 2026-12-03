// 预约到店，服务第三批 (docs/BOOKING_DESIGN.md §11–§13, docs/SERVICE_DESIGN.md §5.12).
// The platform opens session cards in the Philippines. The seed's salon sets
// up a card ("3 haircuts") and the commission rates, sells the card at the
// counter (the code texted to the guest, then the money), and a walk-in of
// that guest is paid with the card plus a tip for the stylist: the bill shows
// what the card paid, the commission report has the line. The service is
// refunded: the use goes back to the card. The tip is given back with a
// note, and the card is given back in money. The reconciliation shows the
// cards and the tips apart from the takings; the guest sees the card under
// their store balance, and the stylist their commission on the workbench.
// Usage: BASE_URL=http://localhost:8080 node e2e/servicepacks.cjs   (needs seed data)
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
const expect = (ok, what) => { if (!ok) throw new Error(what) }
// what the next prompt() is answered with; confirm() is accepted
let answer = ''

async function open(viewport, more = {}) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: Number(process.env.DPR || 1), ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1', ...more })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|navigator.vibrate/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept(d.type() === 'prompt' ? answer : undefined))
  return page
}
async function login(page, user, next = '') {
  await page.goto(BASE + (user === 'admin' ? '/admin/login' : '/login') + (next ? '?next=' + next : ''))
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
const api = async (page, method, path, body, headers = {}) => {
  const r = await page.evaluate(async ([method, path, body, headers]) => {
    const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json', ...headers },
      body: body ? JSON.stringify(body) : undefined })
    return { status: r.status, body: await r.json().catch(() => null) }
  }, [method, path, body, headers])
  if (r.status >= 400) throw new Error(`${method} ${path}: ${r.status} ${JSON.stringify(r.body)}`)
  return r.body
}
const minor = (s) => Math.round(Number(s.replace(/[^\d.]/g, '')) * 100)

let admin = null, ph = null
try {
  // ---- the platform opens session cards in the Philippines ----
  admin = await open({ width: 1280, height: 860 })
  await login(admin, 'admin')
  ph = (await api(admin, 'GET', '/admin/stored/countries')).items.find(c => c.country_code === 'PH')
  await admin.goto(BASE + '/admin/stored')
  const row = admin.locator('tr[data-country="PH"]')
  await row.waitFor()
  if (!(await row.locator(tid('sv-packs-on')).isChecked())) await row.locator(tid('sv-packs-on')).check()
  await row.locator(tid('sv-cooling')).fill('7')
  await row.locator(tid('sv-save')).click()
  await admin.waitForSelector('.banner.ok')
  const now = (await api(admin, 'GET', '/admin/stored/countries')).items.find(c => c.country_code === 'PH')
  expect(now.packs_enabled && now.cooling_days === 7 && now.enabled === ph.enabled && now.cap === ph.cap, 'cards on, the rest as it was: ' + JSON.stringify(now))
  step('the platform opened session cards in PH, 7 cooling-off days')

  // ---- the salon: stylists on all day, a card, the commission rates ----
  const desk = await open({ width: 1440, height: 900 })
  await login(desk, 'owner10')
  const me = await api(desk, 'GET', '/auth/me')
  const bid = (me.roles.find(r => r.slug === 'salon') ?? me.roles[0]).branch_id
  const today = new Date().toLocaleDateString('en-CA', { timeZone: 'Asia/Manila' })
  const people = (await api(desk, 'GET', `/merchant/branches/${bid}/service-staff`)).staff
  for (const p of people) await api(desk, 'PUT', `/merchant/branches/${bid}/service-staff/${p.id}/days/${today}`, { hours: [[0, 1440]] })
  const sf = await api(desk, 'GET', '/stores/salon')
  const svc = sf.categories.flatMap(c => c.items).find(i => i.kind === 'service' && !(i.groups ?? []).some(g => g.min_select > 0))
  expect(svc, 'a service with nothing to choose')
  const price = Math.round(svc.price * 3 * 0.8 / 100) // three for 80% of their price, in pesos

  await desk.goto(BASE + '/merchant/packs')
  await desk.waitForSelector(tid('packs-page'))
  await desk.click(tid('pk-new'))
  await desk.fill(tid('pk-name'), 'E2E 剪发 3 次')
  await desk.locator(tid('pk-item')).first().waitFor()
  const items = desk.locator(`${tid('pk-editor')} .items label`)
  const n = await items.count()
  for (let i = 0; i < n; i++) if ((await items.nth(i).innerText()).includes(svc.name)) await items.nth(i).locator('input').check()
  await desk.fill(tid('pk-uses'), '3')
  await desk.fill(tid('pk-price'), String(price))
  await shot(desk, 'svcpacks-1-plan')
  await desk.click(tid('pk-save'))
  const plan = desk.locator(`${tid('pk-plan')}:has-text("E2E 剪发 3 次")`)
  await plan.waitFor()
  // each use costs 80% of the haircut: 20% less than one at a time
  expect((await flat(plan)).includes('20%'), 'the card saves 20%: ' + await flat(plan))
  step(`the salon sells "E2E 剪发 3 次" for ₱${price} (${svc.name} is ₱${svc.price / 100})`)

  await desk.goto(BASE + '/merchant/commission')
  await desk.click(tid('pc-rules'))
  await desk.waitForSelector(tid('pc-rules-panel'))
  const rules = desk.locator(tid('pc-rule'))
  expect(await rules.count() > 0, 'the service categories are listed')
  for (let i = 0; i < await rules.count(); i++) {
    await rules.nth(i).locator('input[type=checkbox]').check()
    await rules.nth(i).locator(tid('pc-chosen')).fill('30')
    await rules.nth(i).locator(tid('pc-any')).fill('20')
  }
  await desk.fill(tid('pc-sales'), '5')
  await desk.click(tid('pc-rules-save'))
  await desk.waitForSelector('.banner.ok')
  step('the owner set the commission: 30% asked for, 20% anyone, 5% on cards sold')

  // ---- the counter sells the card: the code, then the money ----
  const local = '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
  await desk.goto(BASE + '/merchant/order/topup?tab=pack')
  await desk.waitForSelector(tid('pack-desk'))
  await desk.fill(tid('pd-phone'), '+63' + local)
  await desk.click(`${tid('pd-plan')}:has-text("E2E 剪发 3 次")`)
  await desk.click(tid('pd-send'))
  await desk.waitForFunction(sel => (document.querySelector(sel)?.value ?? '').length === 6, tid('pd-otp'))
  await shot(desk, 'svcpacks-2-counter')
  await desk.click(tid('pd-ok'))
  await desk.waitForSelector(tid('pd-done'))
  await desk.waitForSelector(tid('pd-row'))
  step('the counter sold the card: code read out, cash taken, card opened')

  await desk.goto(BASE + '/merchant/packs')
  await desk.fill(tid('pk-phone'), '+63' + local)
  await desk.press(tid('pk-phone'), 'Enter')
  const card = desk.locator(`${tid('pk-card')}[data-phone="+63${local}"]`)
  await desk.waitForSelector(`${tid('pk-card')}[data-phone="+63${local}"][data-status=active]`)
  expect((await flat(card.locator(tid('pk-left')))).includes('3 / 3'), 'three uses left')
  step('the card is on the store\'s list: 3 / 3 left')

  // ---- a walk-in of that guest, paid with the card plus a tip ----
  const booked = await api(desk, 'POST', `/merchant/branches/${bid}/service-orders`, {
    start: new Date().toISOString(), walk_in: true, force: true, customer_name: 'E2E 次卡', member: { phone: '+63' + local, name: 'E2E 次卡', source: 'phone' },
    lines: [{ guest: 1, item_id: svc.id, staff_id: people[0].id }],
  }, { 'Idempotency-Key': 'e2e-pack-' + local })
  await desk.goto(BASE + `/merchant/service-orders?day=${today}&o=${booked.order_id}`)
  await desk.waitForSelector(`${tid('svc-panel')} ${tid('svc-status')}[data-status=arrived]`)
  await desk.click(tid('svc-pay-open'))
  await desk.waitForSelector(tid('svc-pay'))
  const pick = desk.locator(tid('svc-pack')).first()
  await pick.waitFor()
  await pick.selectOption({ index: 1 })
  await desk.waitForSelector(tid('svc-pack-sum'))
  const dueBefore = minor(await desk.locator(tid('svc-due')).innerText())
  await desk.click(tid('svc-tip-add'))
  await desk.fill(tid('svc-tip-amount'), '50')
  await desk.waitForSelector(tid('svc-with-tips'))
  await shot(desk, 'svcpacks-3-pay')
  await desk.click(tid('svc-pay-go'))
  await desk.waitForSelector(tid('svc-pay'), { state: 'detached' })
  await desk.waitForSelector(`${tid('svc-panel')} ${tid('svc-status')}[data-status=done]`)
  await desk.waitForSelector(tid('svc-line-pack'))
  await desk.waitForSelector(tid('svc-pack-paid'))
  expect((await flat(desk.locator(tid('svc-tip')))).includes(people[0].name), 'the tip is the stylist\'s')
  step(`paid: the card paid the haircut (₱${dueBefore / 100} left to pay), ₱50 tip to ${people[0].name}`)

  // the commission report has the line, the tip apart
  await desk.goto(BASE + '/merchant/commission')
  const mine = desk.locator(`${tid('pc-row')}:has-text("${people[0].name}")`)
  await mine.waitFor()
  expect(minor(await mine.locator(tid('pc-amount')).innerText()) > 0, 'a commission on the haircut')
  await mine.click()
  await desk.waitForSelector(tid('pc-line'))
  await shot(desk, 'svcpacks-4-commission')
  step('the commission report has the haircut, the tip shown apart')

  // ---- the haircut is refunded: the use goes back to the card ----
  await desk.goto(BASE + `/merchant/service-orders?day=${today}&o=${booked.order_id}`)
  await desk.waitForSelector(tid('refund-btn'))
  await desk.click(tid('refund-btn'))
  await desk.waitForSelector(tid('refund-sheet'))
  await desk.locator(tid('refund-more')).first().click()
  await desk.locator(tid('refund-reason')).first().click()
  await desk.waitForSelector(tid('refund-pack'))
  await desk.click(tid('refund-ok'))
  await desk.waitForSelector(tid('refund-sheet'), { state: 'detached' })
  await desk.waitForSelector(tid('refund-pack-tag'))
  step('the haircut was refunded: the card gets the use back')

  // the tip given back, with why
  answer = 'E2E 退回小费'
  await desk.click(tid('svc-tip-refund'))
  await desk.waitForSelector(`${tid('svc-tip')}.off`)
  answer = ''
  step('the tip was given back with a note')

  // ---- the card given back in money ----
  await desk.goto(BASE + '/merchant/packs')
  await desk.fill(tid('pk-phone'), '+63' + local)
  await desk.press(tid('pk-phone'), 'Enter')
  await card.waitFor()
  expect((await flat(card.locator(tid('pk-left')))).includes('3 / 3'), 'the use came back: 3 / 3 left')
  await card.locator(tid('pk-log')).click()
  await desk.waitForSelector(tid('pk-use'))
  await card.locator(tid('pk-back')).click()
  await desk.waitForSelector(tid('pk-back-quote'))
  await desk.fill(tid('pk-back-note'), 'E2E 搬家了')
  await shot(desk, 'svcpacks-5-giveback')
  await desk.click(tid('pk-back-ok'))
  await desk.waitForSelector(tid('pk-notice'))
  await desk.waitForSelector(`${tid('pk-card')}[data-phone="+63${local}"][data-status=refunded]`)
  step('the card was given back in money')

  // ---- the reconciliation: cards and tips apart from the takings ----
  await desk.goto(BASE + '/merchant/reconcile')
  await desk.waitForSelector(tid('rc-packs'))
  await desk.waitForSelector(tid('rc-tips'))
  await shot(desk, 'svcpacks-6-reconcile')
  step('the reconciliation shows the cards and the tips on their own')

  // ---- the guest sees the card under their store balance ----
  const cust = await open({ width: 390, height: 844 })
  await cust.goto(BASE + '/account/login?store=salon&next=' + encodeURIComponent(`/me/store-credit/${bid}?tab=packs`))
  await cust.fill(tid('login-phone'), local)
  await cust.check(tid('login-agree'))
  await cust.click(tid('login-send'))
  await cust.waitForURL(u => u.pathname === `/me/store-credit/${bid}`)
  await cust.waitForSelector(tid('my-pack'))
  await shot(cust, 'svcpacks-7-customer')
  step('the guest finds the card under their store balance')

  // ---- the stylist's own on the workbench ----
  const work = await open({ width: 390, height: 844 })
  await login(work, 'stylist1', '/work')
  await work.click(tid('tab-me'))
  await work.waitForSelector(tid('my-commission'))
  await shot(work, 'svcpacks-8-workbench')
  step('the stylist sees their own performance on the workbench')
} catch (e) {
  console.error('✗ ' + e.message)
  process.exitCode = 1
} finally {
  if (admin && ph) await api(admin, 'PUT', '/admin/stored/countries', { country_code: 'PH', enabled: ph.enabled, cap: ph.cap, note: ph.note,
    packs_enabled: ph.packs_enabled, cooling_days: ph.cooling_days }).catch(() => {})
  await browser.close()
}
if (errors.length) { console.error(errors.join('\n')); process.exitCode = 1 }
})()
