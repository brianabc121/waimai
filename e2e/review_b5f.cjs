// Review 5b80f72, batch 5 (ordering, staff and reports), the pages (PR 下), in
// a real browser, at a merchant of its own:
//  - 营销 · 活动: 保存 pressed twice at once makes one promotion, not two
//    (F03-15: the button was not held while saving);
//  - the 上班 pill when clocking on does not go through: it says so (F03-18:
//    nothing moved and nothing was said, and she thought she was at work);
//  - 后厨报表, 7 days to yesterday stepped on: the period stops at today and
//    keeps its 7 days (F03-20: it went 6 days past today);
//  - 排队记录 on a computer whose clock is far east of the store: the day
//    arrows step one of the store's days at a time (F02-13: a UTC date was
//    made from the browser's clock, so ‹ went two days back and › did not
//    move).
// The platform reconciliation's 删除 asking first (F03-25) is in
// platformrecon.cjs, the reason asked before the approval (F02-29) in
// approve.cjs.
// Usage: BASE_URL=http://localhost:8080 node e2e/review_b5f.cjs   (needs seed data)
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {
const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
// SOFT=1 goes on after a part fails and says which did (to show what the
// pages before the fix get wrong); without it the first failure stops the run
const SOFT = process.env.SOFT === '1'
const failed = []
let parts = 0
const part = async (name, fn) => {
  parts++
  try { await fn() } catch (e) {
    if (!SOFT) throw e
    failed.push(name)
    console.log(`✗ ${name}: ${String(e.message).split('\n')[0]}`)
  }
}

async function open(viewport, timezoneId) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', timezoneId, ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  const page = await ctx.newPage()
  if (SOFT) page.setDefaultTimeout(8000)
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource|ERR_INTERNET_DISCONNECTED|ERR_FAILED|ERR_CONNECTION/.test(m.text())) errors.push(`console: ${m.text()}`) })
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
  await page.waitForURL(u => !/\/login/.test(u.pathname))
}
const api = (page, method, path, body) => page.evaluate(async ([method, path, body]) => {
  const r = await fetch('/api/v1' + path, { method, headers: { 'X-Requested-With': 'e2e', 'Content-Type': 'application/json',
    'Idempotency-Key': 'b5f-' + Date.now() + '-' + Math.random() }, body: body ? JSON.stringify(body) : undefined })
  return { status: r.status, body: await r.json().catch(() => null) }
}, [method, path, body])
const must = (r, what) => { if (r.status >= 300) throw new Error(`${what}: ${r.status} ${JSON.stringify(r.body)}`); return r.body }
const tid = (s) => `[data-testid="${s}"]`
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: want ${want}, got ${got}`) }
const until = async (what, fn, ms = 10000) => {
  const end = Date.now() + ms
  for (;;) {
    const v = await fn()
    if (v) return v
    if (Date.now() > end) throw new Error('waited for ' + what)
    await new Promise(r => setTimeout(r, 250))
  }
}
// a day of the calendar, n days on (YYYY-MM-DD, no time zone in it)
const addDays = (d, n) => new Date(Date.parse(d + 'T00:00:00Z') + n * 86400000).toISOString().slice(0, 10)
const manilaToday = () => new Intl.DateTimeFormat('en-CA', { timeZone: 'Asia/Manila', year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date())

const tag = String(Date.now()).slice(-5)
const OWNER = `e2eb5${tag}`

// ---- a merchant of its own ----
const admin = await open({ width: 1280, height: 800 })
await admin.goto(BASE + '/admin/login')
const first = must(await api(admin, 'POST', '/admin/auth/login', { username: 'admin', password: 'demo1234' }), 'the platform sign-in')
must(await api(admin, 'POST', '/auth/login/code', { ticket: first.ticket, code: first.dev_code }), 'the second step')
const m = must(await api(admin, 'POST', '/admin/merchants', { merchant_name: `E2E 审查五 ${tag}`, branch_name: '总店', slug: `e2eb5-${tag}`,
  timezone: 'Asia/Manila', currency: 'PHP', owner: { username: OWNER, password: 'demo1234', display_name: '老板' } }), 'the merchant')
await admin.context().close()
const bid = m.branch_id
const base = `/merchant/branches/${bid}`

const desk = await open({ width: 1440, height: 900 })
await login(desk, OWNER)

await part('保存 pressed twice makes one promotion', async () => {
  const name = `满100减10 ${tag}`
  await desk.goto(BASE + '/merchant/promos')
  await desk.click(tid('promo-new'))
  const form = desk.locator('form.sheet')
  await form.locator('input[name=promo_name]').fill(name)
  const nums = form.locator('input[type=number]')
  await nums.nth(0).fill('100')
  await nums.nth(1).fill('10')
  // two presses in the same moment, as a double click on a slow line
  await desk.evaluate(() => {
    const b = document.querySelector('[data-testid=promo-save]') ?? document.querySelector('form.sheet button.btn.primary.grow')
    b.click(); b.click()
  })
  await form.waitFor({ state: 'detached' })
  await desk.locator(`tr:has-text("${name}")`).first().waitFor()
  await desk.waitForTimeout(1500) // a second save would have landed by now
  const all = must(await api(desk, 'GET', `${base}/promotions`), 'the promotions').promotions
  expect(all.filter(p => p.name === name).length, 1, 'promotions saved')
  await shot(desk, 'b5f01-one-promo')
  step('保存 pressed twice at once: one promotion')
})

await part('a clock-on that fails says so', async () => {
  await desk.goto(BASE + '/merchant/orders')
  const pill = desk.locator(tid('office-shift'))
  await pill.waitFor()
  const was = await pill.getAttribute('data-on')
  await desk.route('**/api/v1/work/shift', r => r.request().method() === 'POST' ? r.abort() : r.continue())
  await pill.click()
  await desk.locator(tid('shift-err')).waitFor()
  expect(await pill.getAttribute('data-on'), was, 'the pill after a failed clock-on')
  await shot(desk, 'b5f02-shift-failed')
  await desk.unroute('**/api/v1/work/shift')
  await desk.locator(`${tid('shift-err')} button`).click()
  await pill.click()
  await desk.locator(`${tid('office-shift')}[data-on="${was === 'true' ? 'false' : 'true'}"]`).waitFor()
  expect(await desk.locator(tid('shift-err')).count(), 0, 'the note after it went through')
  step('上班 that did not go through is said so; pressed again it goes')
})

await part('a period stepped on stops at today', async () => {
  await desk.goto(BASE + '/merchant/staff/kitchen')
  await desk.locator(tid('kr-title')).waitFor()
  await desk.click('[data-preset=custom]')
  const today = manilaToday()
  await desk.fill('input[name=to]', addDays(today, -1))
  await desk.fill('input[name=from]', addDays(today, -7))
  await until('the 7 days to yesterday', async () => (await desk.locator(tid('kr-title')).innerText()).includes(addDays(today, -1).slice(5)))
  await desk.click('.datepick [data-act=next]')
  const want = `${addDays(today, -6).slice(5)} ~ ${today.slice(5)}`
  await until(`the period ${want}`, async () => (await desk.locator(tid('kr-title')).innerText()).trim() === want)
  await shot(desk, 'b5f03-period')
  step(`7 days to yesterday stepped on: ${want}`)
})

await part('the queue log steps one store day at a time', async () => {
  const set = must(await api(desk, 'GET', `${base}/queue/settings`), 'the queue settings')
  must(await api(desk, 'PUT', `${base}/queue/settings`, { ...set, restaurant: true }), 'the queue on')
  const storeDay = must(await api(desk, 'GET', `${base}/queue/log`), 'the log').date
  // a computer whose clock is 6 hours ahead of the store's
  const far = await open({ width: 1280, height: 800 }, 'Pacific/Kiritimati')
  await login(far, OWNER)
  await far.goto(BASE + '/merchant/queue')
  await far.click(tid('qv-tab-log'))
  const box = far.locator(tid('ql-date'))
  await box.waitFor()
  await far.click('.ox-tools button >> nth=0')
  await until(`‹ to ${addDays(storeDay, -1)}`, async () => (await box.inputValue()) === addDays(storeDay, -1))
  await far.click('.ox-tools button >> nth=1')
  await until(`› back to ${storeDay}`, async () => (await box.inputValue()) === storeDay)
  await far.click('.ox-tools button >> nth=1')
  await until(`› on to ${addDays(storeDay, 1)}`, async () => (await box.inputValue()) === addDays(storeDay, 1))
  await shot(far, 'b5f04-queue-log')
  await far.context().close()
  step(`排队记录 on a clock far east: ‹ ${addDays(storeDay, -1)}, › ${storeDay}, › ${addDays(storeDay, 1)}`)
})

if (SOFT) {
  console.log(`soft run: ${failed.length} of ${parts} parts failed${failed.length ? ': ' + failed.join('; ') : ''}`)
  await browser.close()
  process.exit(failed.length ? 1 : 0)
}
if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
await browser.close()
console.log('review 5b80f72 batch 5 pages e2e passed')
})().catch(async (e) => { console.error(e); process.exit(1) })
