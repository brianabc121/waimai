// Search engines, AI answers and the message assistant bring guests to a
// store that takes bookings (docs/BOOKING_DESIGN.md §13, docs/SERVICE_DESIGN.md
// §12 第五批): the salon's page says it can be booked online, with its
// services, people and next free time, and points search engines at the
// booking page; its owner finds the booking link for the Google profile; a
// customer asks the salon's assistant "明天下午有空吗" and gets tomorrow
// afternoon's free times with the booking card, whose time opens the booking
// page; a customer asks the yoga studio about tomorrow's class and its card
// opens the timetable on that day.
// Usage: BASE_URL=http://localhost:8080 node e2e/booksearch.cjs
// (needs seed data, OTP_DEV_ECHO=true, EMBED_WORKER=true and the API started
// with CHAT_ENGINE=own or OPENIM_API_URL for the assistant's part; the
// assistant runs on the stand-in model "stub")
const { chromium } = require('playwright')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const conf = await (await fetch(BASE + '/api/v1/config')).json()

const browser = await chromium.launch()
const errors = []
const watch = p => {
  p.on('pageerror', e => errors.push(`pageerror: ${e.stack || e.message}`))
  p.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
}
const opts = { locale: 'zh-CN' }
const tid = id => `[data-testid=${id}]`
const step = s => console.log('✓ ' + s)
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const staffLogin = async (p, user) => {
  await p.goto(BASE + (/^admin/.test(user) ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
// the store's day "tomorrow" (the seed's stores are in Manila)
const tomorrow = new Date(Date.now() + 86400000).toLocaleDateString('sv-SE', { timeZone: 'Asia/Manila' })

// ---- the salon's page as search engines and AI read it ----
// (in Chinese: the page's /zh address)
const html = await (await fetch(BASE + '/zh/mall/s/salon', { headers: { 'User-Agent': 'Mozilla/5.0 (compatible; Googlebot/2.1)' } })).text()
expect(/可在线预约：/.test(html), 'the first screen says the salon can be booked online')
expect(/位发型师可约/.test(html), 'the first screen says how many stylists take bookings')
expect(/最近空档：\d{4}-\d{2}-\d{2} \d{2}:\d{2}/.test(html), 'the first screen gives the next free time')
expect(/<meta property="og:description" content="[^"]*可在线预约/.test(html) && !/content="外卖"/.test(html), 'a shared link says it takes bookings, not delivery')
expect(/"@type":"HairSalon"/.test(html) && /"ReserveAction"/.test(html) && /"makesOffer"/.test(html), 'the structured data: a hair salon with its services and where to book')
step('the salon\'s page says it takes bookings, with its services, stylists and next free time')

// ---- the owner's "搜索和 AI": the booking link for the Google profile ----
const ownerCtx = await browser.newContext({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2, ...opts })
const owner = await ownerCtx.newPage()
watch(owner)
await staffLogin(owner, 'owner10')
await owner.goto(BASE + '/merchant/site-link?tab=seo')
const bookURL = owner.locator(tid('sx-book-url'))
await bookURL.waitFor()
expect(/\/book\?utm_source=google&utm_medium=gbp$/.test(await bookURL.innerText()), 'the booking link for the Google profile')
await owner.locator(tid('sx-gbp')).screenshot({ path: `${SHOTS}/booksearch-gbp.png` })
step('the owner finds the booking link to put on the Google profile')

if (!conf.chat) {
  console.log('chat is not set up on this server (OPENIM_API_URL or CHAT_ENGINE=own): the assistant\'s part is skipped')
} else {
  // ---- the platform turns the assistant on, with the stand-in model ----
  const adminCtx = await browser.newContext({ viewport: { width: 1440, height: 900 }, ...opts })
  const admin = await adminCtx.newPage()
  watch(admin)
  await staffLogin(admin, 'admin')
  const adminApi = (method, path, body) => admin.evaluate(([m, p, b]) => fetch('/api/v1' + p, {
    method: m, credentials: 'include', headers: { 'Content-Type': 'application/json', 'X-Requested-With': 'XMLHttpRequest' },
    body: b ? JSON.stringify(b) : undefined,
  }).then(async r => ({ status: r.status, body: await r.json().catch(() => null) })), [method, path, body])
  const before = (await adminApi('GET', '/admin/assistant')).body
  const modelsBefore = (await adminApi('GET', '/admin/assistant/models')).body
  expect((await adminApi('PUT', '/admin/assistant', { settings: { ASSISTANT_ON: 'true', ASSISTANT_MODEL: 'stub' } })).status === 200, 'the assistant is on')
  const stubModels = JSON.parse(JSON.stringify(modelsBefore.config))
  for (const k of ['route', 'summary', 'learn', 'compress']) stubModels[k].model = 'stub'
  for (const k of ['s', 'm', 'l']) stubModels.reply[k].model = 'stub'
  stubModels.trial.model = ''; stubModels.judge.model = 'stub-judge'
  expect((await adminApi('PUT', '/admin/assistant/models', { models: stubModels, note: 'e2e 替身' })).status === 200, 'the stand-in models are saved')
  try {
    const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, ...opts })
    const page = await ctx.newPage()
    watch(page)
    const local = '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
    await page.goto(BASE + '/chat/salon')
    await page.waitForURL(u => u.pathname === '/account/login')
    await page.fill(tid('login-phone'), local)
    await page.check(tid('login-agree'))
    await page.click(tid('login-send'))
    await page.waitForURL(u => u.pathname === '/chat/salon')
    await page.waitForSelector(tid('chat-pane') + '[data-state=on]')
    await page.fill(tid('chat-input'), '明天下午有空吗？')
    await page.click(tid('chat-send'))
    const card = page.locator(`${tid('card-svc')}[data-state=ok]`).last()
    await card.waitFor({ timeout: 45000 })
    const times = card.locator(tid('card-svc-time'))
    expect(await times.count() > 0, 'the booking card has free times')
    const bot = page.locator(`${tid('chat-msg')}[data-bot]`).last()
    const said = await bot.innerText()
    expect(said.includes(tomorrow) && /可以约/.test(said), `the assistant gives tomorrow's free times: ${said}`)
    const first = await times.first().innerText()
    expect(said.includes(tomorrow + ' ' + first), `the card starts from tomorrow afternoon (${first}): ${said}`)
    await page.screenshot({ path: `${SHOTS}/booksearch-assistant.png` })
    await times.first().click()
    await page.waitForURL(u => /\/book$/.test(u.pathname) && u.searchParams.get('day') === tomorrow && u.searchParams.get('t') === first)
    step('the salon\'s assistant answers with tomorrow afternoon\'s free times, and the card\'s time opens the booking page')

    // ---- the yoga studio: tomorrow's class ----
    await page.goto(BASE + '/chat/yoga')
    await page.waitForSelector(tid('chat-pane') + '[data-state=on]')
    await page.fill(tid('chat-input'), '明天的流瑜伽团课还有位吗')
    await page.click(tid('chat-send'))
    const cls = page.locator(`${tid('card-svc')}[data-state=ok]`).last()
    await cls.waitFor({ timeout: 45000 })
    const slot = cls.locator(tid('card-svc-time')).first()
    expect(await slot.innerText() === '10:30', 'the class card shows tomorrow\'s 10:30 class')
    await page.screenshot({ path: `${SHOTS}/booksearch-class.png` })
    await slot.click()
    await page.waitForURL(u => u.searchParams.get('tab') === 'classes' && u.searchParams.get('day') === tomorrow)
    await page.waitForSelector(`${tid('cl-card')}`, { timeout: 15000 }).catch(() => {})
    expect(!(await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth + 1)), 'nothing scrolls sideways')
    step('the yoga studio\'s assistant offers tomorrow\'s class, and its card opens the timetable on that day')
  } finally {
    const st = await adminApi('PUT', '/admin/assistant', { settings: { ASSISTANT_MODEL: '', ...(before.settings ?? {}) } })
    expect(st.status === 200, 'the assistant settings are put back')
    expect((await adminApi('PUT', '/admin/assistant/models', { models: modelsBefore.config, note: 'e2e 还原' })).status === 200, 'the models are put back')
  }
}

expect(!errors.length, 'no page errors:\n' + errors.join('\n'))
await browser.close()
console.log('booksearch e2e passed')
})().catch(e => { console.error(e); process.exit(1) })
