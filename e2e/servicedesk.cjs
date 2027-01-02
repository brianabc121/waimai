// 预约到店，服务第二批 (docs/SERVICE_DESIGN.md §5.7–§5.8, §9, docs/BOOKING_DESIGN.md §9–§13).
// The seed's foot spa (spa) takes walk-ins in the queue and asks its guests
// the health questions. Its therapists are put on all day today, so the test
// runs at any hour. A customer takes a number for a service by QR (anyone
// free); the owner sees it on the service board with the rotation's
// suggestion, skips that person with a reason (the next one is suggested),
// calls the number (the guest's phone shows it) and starts it: the person is
// serving, and today's record is written on the order. The customer then books
// online, fills in the health card on the order page and finds it under "my
// cards"; the marketplace's "到店服务" lists the spa with its services and
// free times, by kind and by a search, and a time tapped is picked on the
// booking page. The platform asks
// Philippine massage stores for a licence: the spa leaves the marketplace,
// sends its licence number, the platform accepts it and the spa is back.
// Late in the evening a walk-in's service would run past midnight, past
// anyone's hours: with DATABASE_URL the spa moves for the test to a time zone
// where it is day, and back at the end.
// Usage: BASE_URL=http://localhost:8080 [DATABASE_URL=...] node e2e/servicedesk.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')
const { execFileSync } = require('node:child_process')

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
// near the spa in Makati
const HERE = { geolocation: { latitude: 14.5636, longitude: 121.0284 }, permissions: ['geolocation'] }

async function open(viewport, more = {}) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: Number(process.env.DPR || 1), ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1', ...more })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|navigator.vibrate/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
async function login(page, user) {
  await page.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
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
const api = async (page, method, path, body) => {
  const r = await page.evaluate(async ([method, path, body]) => {
    const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json' },
      body: body ? JSON.stringify(body) : undefined })
    return { status: r.status, body: await r.json().catch(() => null) }
  }, [method, path, body])
  if (r.status >= 400) throw new Error(`${method} ${path}: ${r.status} ${JSON.stringify(r.body)}`)
  return r.body
}

const sql = (q) => execFileSync('psql', [process.env.DATABASE_URL, '-Atc', q]).toString().trim()
const hourIn = (tz) => Number(new Intl.DateTimeFormat('en-GB', { timeZone: tz, hour: 'numeric', hourCycle: 'h23' }).format(new Date()))

let admin = null, ruleId = 0, movedFrom = '', movedBranch = 0
try {
  // ---- the spa's therapists are on all day today ----
  const desk = await open({ width: 1440, height: 900 })
  await login(desk, 'owner11')
  const me = await api(desk, 'GET', '/auth/me')
  const bid = (me.roles.find(r => r.slug === 'spa') ?? me.roles[0]).branch_id
  let tz = 'Asia/Manila'
  if (process.env.DATABASE_URL && hourIn(tz) >= 20) {
    tz = ['Europe/London', 'America/New_York', 'America/Los_Angeles', 'Pacific/Auckland'].find(z => hourIn(z) >= 8 && hourIn(z) < 18)
    movedBranch = Number(bid)
    movedFrom = sql(`SELECT timezone FROM branches WHERE id = ${movedBranch}`)
    sql(`UPDATE branches SET timezone = '${tz}' WHERE id = ${movedBranch}`)
    step(`it is ${hourIn('Asia/Manila')}:00 in Manila: the spa runs on ${tz} time for this test`)
  }
  const today = new Date().toLocaleDateString('en-CA', { timeZone: tz })
  const people = (await api(desk, 'GET', `/merchant/branches/${bid}/service-staff`)).staff
  for (const p of people) await api(desk, 'PUT', `/merchant/branches/${bid}/service-staff/${p.id}/days/${today}`, { hours: [[0, 1440]] })
  step(`${people.length} therapists on all day ${today}`)

  // ---- a walk-in takes a number for a service ----
  const cust = await open({ width: 390, height: 844 }, HERE)
  await cust.goto(BASE + '/account/login?store=spa&next=' + encodeURIComponent('/q/spa'))
  await cust.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
  await cust.check(tid('login-agree'))
  await cust.click(tid('login-send'))
  await cust.waitForURL(u => u.pathname === '/q/spa')
  await cust.waitForSelector(tid('qg-svc'))
  // the spa queues for services only: no tables to choose
  expect(!(await cust.locator(tid('qg-mode-table')).count()), 'a store without tables has no table mode')
  // "我到了" is there for those who booked; this customer has nothing today
  await cust.waitForSelector(`${tid('qg-arrive')} .muted`)
  const item = cust.locator(tid('qg-item')).first()
  const service = await item.getAttribute('data-name')
  await item.click()
  await cust.click(tid('qg-anyone'))
  expect(await cust.locator(tid('qg-staff')).count() === people.length, 'each therapist to wait for')
  await cust.waitForSelector(tid('qg-wait'))
  await cust.check(tid('qg-agree'))
  await shot(cust, 'svcdesk-1-take')
  await cust.click(tid('qg-take'))
  await cust.waitForURL('**/q/t/**')
  const number = (await cust.locator(tid('qt-number')).innerText()).trim()
  step(`the guest took ${number} for ${service}, anyone free`)

  // ---- the service board: the rotation suggests, the owner skips, calls and starts ----
  await desk.goto(BASE + '/merchant/service-desk')
  const wait = desk.locator(`${tid('desk-wait')}[data-number="${number}"]`)
  await wait.waitFor()
  await desk.waitForFunction(sel => document.querySelectorAll(sel).length > 0, `${tid('desk-staff')}[data-state=free]`)
  const first = (await wait.locator(`${tid('desk-suggest')} b`).innerText()).trim()
  await shot(desk, 'svcdesk-2-board')
  await wait.locator(tid('desk-skip')).click()
  await desk.waitForSelector(tid('desk-skip-sheet'))
  await desk.click(`${tid('desk-skip-sheet')} .chips button >> nth=1`)
  await desk.click(tid('desk-skip-go'))
  await desk.waitForSelector(tid('desk-skip-sheet'), { state: 'detached' })
  await desk.waitForFunction(([sel, name]) => { const b = document.querySelector(sel); return b && b.textContent.trim() !== name },
    [`${tid('desk-wait')}[data-number="${number}"] ${tid('desk-suggest')} b`, first])
  const second = (await wait.locator(`${tid('desk-suggest')} b`).innerText()).trim()
  await desk.click(tid('desk-skips'))
  await desk.waitForSelector(`${tid('desk-skips-sheet')} .sk`)
  expect((await flat(desk.locator(`${tid('desk-skips-sheet')} .sk`).first())).includes(first), 'the skip is on record')
  await desk.click(`${tid('desk-skips-sheet')} .sheet-head button`)
  step(`the board suggested ${first}; skipped (on record), it suggests ${second}`)

  await wait.locator(tid('desk-call')).click()
  await desk.waitForSelector(`${tid('desk-wait')}[data-number="${number}"][data-status=called]`)
  await cust.waitForSelector(tid('qt-called'))
  step('called: the guest\'s phone shows it')

  await wait.locator(tid('desk-start')).click()
  await desk.waitForSelector(tid('desk-start-sheet'))
  expect(Number(await desk.locator(tid('desk-start-staff')).inputValue()) > 0, 'the suggested therapist is chosen')
  await desk.click(tid('desk-start-go'))
  await desk.waitForSelector(tid('desk-done'))
  await desk.waitForSelector(`${tid('desk-staff')}[data-name="${second}"][data-state=serving]`)
  expect(!(await desk.locator(`${tid('desk-wait')}[data-number="${number}"]`).count()), 'no longer waiting')
  await shot(desk, 'svcdesk-3-started')
  step(`${number} started with ${second}`)

  // today's record on the order
  await desk.click(`${tid('desk-done')} a`)
  await desk.waitForSelector(`${tid('svc-panel')} ${tid('svc-status')}[data-status=in_service]`)
  await desk.waitForSelector(tid('record-editor'))
  await desk.fill(tid('record-note'), '力度中，肩颈重点')
  await desk.click(tid('record-save'))
  await desk.waitForSelector(`${tid('record-editor')} .ok`)
  step('today\'s record is written on the order')

  // ---- the customer books online and fills in the health card ----
  await cust.goto(BASE + '/mall/s/spa')
  await cust.waitForSelector(tid('store-services'))
  await cust.locator('[data-testid^="svc-item-"]').first().click()
  await cust.click(tid('book-go'))
  await cust.waitForSelector(tid('book-line'))
  const times = cust.locator(tid('book-time'))
  await times.first().waitFor()
  await times.first().click()
  await cust.fill(tid('book-name'), 'E2E 李小姐')
  await cust.click(tid('book-confirm'))
  await Promise.race([cust.waitForURL(u => u.pathname.startsWith('/o/')),
    cust.waitForSelector(tid('book-error')).then(async e => { throw new Error('booking: ' + await e.innerText()) })])
  await cust.waitForSelector(tid('order-cards'))
  await cust.click(tid('order-card-fill'))
  await cust.waitForSelector(tid('card-form'))
  expect(await cust.locator(tid('card-name')).inputValue() !== '', 'the name is the booking\'s')
  await cust.locator(tid('card-no')).first().click()
  await cust.click(tid('card-save'))
  await cust.waitForSelector(`${tid('card-form')} .banner.bad`)
  await cust.check(tid('card-consent'))
  await shot(cust, 'svcdesk-4-card')
  await cust.click(tid('card-save'))
  await cust.waitForSelector(tid('order-card-done'))
  step('booked online; the health card needs the consent ticked, then it is filled in')
  await cust.goto(BASE + '/me/cards')
  await cust.waitForSelector(tid('my-card'))
  step('the card is under "my cards"')

  // ---- 到店服务 in the marketplace ----
  const mallHas = async () => {
    await cust.goto(BASE + '/')
    await cust.click(tid('mall-cat-services'))
    await cust.waitForSelector(`${tid('mall-services')} ${tid('mall-service')}, ${tid('mall-services-none')}`)
    return (await cust.locator(`${tid('mall-service')}[data-slug=spa]`).count()) > 0
  }
  expect(await mallHas(), 'the spa is in 到店服务')
  await shot(cust, 'svcdesk-5-mall')
  step('the marketplace lists the spa under 到店服务')

  // its card: the shortest service first, and the times it is free (docs/MALL_LISTS_DESIGN.md)
  const spaCard = cust.locator(`${tid('mall-service')}[data-slug="spa"]`)
  const firstLine = await flat(spaCard.locator(tid('mall-service-line')).first())
  expect(/肩颈放松 30 分钟 ₱300/.test(firstLine), 'the spa\'s first line: ' + firstLine)
  // a place with tables is there too, with nothing to book
  await cust.click('[data-testid="svc-kinds"] [data-industry="venue"]')
  await spaCard.waitFor({ state: 'detached' })   // the list before stays until the answer comes
  await cust.waitForSelector(`${tid('mall-service')}[data-slug="pool"]`)
  expect(/不用约，直接去/.test(await flat(cust.locator(`${tid('mall-service')}[data-slug="pool"] ${tid('mall-service-strip')}`))), 'the billiard hall says: just walk in')
  await cust.goBack()   // the kind is in the address: one page, so back is the mall's home
  await cust.waitForSelector(tid('mall-cat-services'))
  step('到店服务 by kind: the billiard hall is listed, no booking needed')

  // the mall's own search lists it among what it finds (docs/BOOKING_DESIGN.md §13); on 到店服务 itself the service found is marked and first
  await cust.fill(tid('mall-search'), '推拿')
  await cust.press(tid('mall-search'), 'Enter')
  await cust.waitForSelector(`${tid('mall-peek')} ${tid('mall-service')}[data-slug="spa"] mark:has-text("推拿")`)
  await cust.goto(BASE + '/services?q=' + encodeURIComponent('推拿'))
  await cust.waitForSelector(`${tid('mall-service')}[data-slug="spa"] mark:has-text("推拿")`)
  expect(/全身推拿/.test(await flat(spaCard.locator(tid('mall-service-line')).first())), 'the service found is the first line')
  await shot(cust, 'svcdesk-5b-search')
  // a time tapped: the booking page has the service and the time; back, the list as it was
  const slot = spaCard.locator(tid('mall-service-time')).first()
  const at = (await slot.innerText()).trim()
  await slot.click()
  await cust.waitForSelector(tid('book-estimate'))
  // (the steps done are a row each: the time's says from when to when)
  await cust.locator(tid('book-when-done'), { hasText: `${at}–` }).waitFor()
  expect(/全身推拿/.test(await flat(cust.locator(tid('book-line')).first())), 'and the service of the line')
  await cust.goBack()
  await cust.waitForSelector(`${tid('mall-service')}[data-slug="spa"] mark:has-text("推拿")`)
  expect(new URL(cust.url()).pathname === '/services' && await cust.inputValue(tid('mall-search')) === '推拿', 'back on the list with the search: ' + cust.url())
  step('the mall\'s search finds the service; a time on the card opens the booking page with both picked; back keeps the list')

  // ---- licences: the platform asks, the store sends, the platform accepts ----
  admin = await open({ width: 1280, height: 860 })
  await login(admin, 'admin')
  await admin.goto(BASE + '/admin/licences')
  await admin.click(tid('lc-tab-rules'))
  await admin.click(tid('lc-rule-new'))
  await admin.fill(tid('lc-rule-cc'), 'PH')
  await admin.selectOption(tid('lc-rule-industry'), 'massage')
  await admin.fill(tid('lc-rule-name'), 'E2E 按摩店营业执照')
  await admin.click(tid('lc-rule-save'))
  await admin.waitForSelector(`${tid('lc-rule')}:has-text("E2E 按摩店营业执照")`)
  ruleId = (await api(admin, 'GET', '/admin/licence-rules')).rules.find(r => r.name === 'E2E 按摩店营业执照').id
  expect(!(await mallHas()), 'not in the marketplace before its licence is checked')
  step('the platform asks PH massage stores for a licence: the spa leaves the marketplace')

  await desk.goto(BASE + '/merchant/schedule?tab=licences')
  const need = desk.locator(`${tid('licence-need')}[data-rule="${ruleId}"]`)
  await need.waitFor()
  await need.locator(tid('licence-number')).fill('MKT-2026-0042')
  // the rule asks for a photo of it too: any picture will do
  await need.locator(tid('licence-photo')).setInputFiles({ name: 'licence.png', mimeType: 'image/png', buffer: await desk.screenshot() })
  await need.locator(tid('licence-send')).click()
  await desk.waitForFunction(sel => /核对中/.test(document.querySelector(sel)?.textContent ?? ''), `${tid('licence-need')}[data-rule="${ruleId}"] ${tid('licence-status')}`)
  await shot(desk, 'svcdesk-6-licence')
  await admin.click(tid('lc-tab-todo'))
  const row = admin.locator(tid('lc-row')).filter({ hasText: 'MKT-2026-0042' })
  await row.waitFor()
  await row.locator(tid('lc-ok')).click()
  await row.waitFor({ state: 'detached' })
  expect(await mallHas(), 'back in the marketplace once its licence is checked')
  await cust.waitForSelector(`${tid('mall-service')}[data-slug=spa] .lic`)
  step('the spa sent its licence number, the platform accepted it, the spa is back (licensed)')
} catch (e) {
  console.error(e)
  errors.push(String(e && e.message || e))
} finally {
  // the rule would keep other stores out of the marketplace
  if (admin && ruleId) await api(admin, 'DELETE', `/admin/licence-rules/${ruleId}`).catch(e => errors.push(String(e)))
  if (movedFrom) {
    try { sql(`UPDATE branches SET timezone = '${movedFrom.replace(/'/g, "''")}' WHERE id = ${movedBranch}`) } catch (e) { errors.push(String(e)) }
  }
  await browser.close()
}
if (errors.length) { console.error('FAIL\n' + errors.join('\n')); process.exit(1) }
console.log('PASS')
})()
