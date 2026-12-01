// 求职招聘 in a real browser (docs/SECONDHAND_JOBS_DESIGN.md, first batch):
// the owner posts a job (held first while the store is new, let out by the
// platform from the queue); a customer near the store finds it in the mall's
// jobs channel, fills in a job card and applies; the store reads it (the
// applicant hears so), writes, sets an interview the applicant takes, and
// hires them, which adds them on the staff page. The platform's two pages
// for the channels open. On the way (third batch) "帮我写描述" writes the
// description from the form with the tests' stand-in model.
// Usage: BASE_URL=http://localhost:8080 node e2e/jobs.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { toPlaza } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
const browser = await chromium.launch()
const errors = []
// near the Makati demo store
const HERE = { geolocation: { latitude: 14.5547, longitude: 121.0244 }, permissions: ['geolocation'] }
async function open(viewport, more = {}) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', deviceScaleFactor: 2, ...more })
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = (id) => `[data-testid=${id}]`
async function login(p, user) {
  await p.goto(BASE + (user === 'admin' ? '/admin/login' : '/login'))
  await p.fill('input[autocomplete=username]', user)
  await p.fill('input[type=password]', 'demo1234')
  await p.click('button.primary')
  await p.waitForURL(u => !/\/login$/.test(u.pathname))
}
const stamp = String(Date.now() % 100000).padStart(5, '0')
const title = `周末服务员${stamp}`
const name = `林${stamp}`
const username = `lin${stamp}`
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e' } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}

// the writing help with the tests' stand-in model (§7.2)
const admin = await open({ width: 1440, height: 900 })
await login(admin, 'admin')
const community = await api(admin, 'GET', '/admin/community/settings')
await api(admin, 'PUT', '/admin/community/settings', { ...community, ai_write_model: 'stub', ai_write_day: Math.max(community.ai_write_day, 5) })

// ---- the owner posts a job ----
const owner = await open({ width: 1440, height: 900 })
await login(owner, 'owner1')
await owner.goto(BASE + '/merchant/hiring')
await owner.waitForSelector(tid('hiring-page'))
await owner.waitForSelector(tid('nav-hiring'))
await owner.click(tid('job-new'))
const form = owner.locator(tid('job-form'))
await form.waitFor()
await form.locator('[data-cat=waiter]').click()
await owner.fill(tid('job-title'), title)
await form.locator('[data-kind=part]').click()
await owner.fill(tid('job-headcount'), '2')
await owner.fill(tid('job-pay-min'), '600')
await owner.fill(tid('job-pay-max'), '800')
await form.locator('[data-permit=have]').check()
// "帮我写描述": written from the form into the box, for the owner to change
await owner.fill(tid('job-write-hint'), '周末忙')
await owner.click(tid('job-write'))
await owner.waitForFunction(() => (document.querySelector('[data-testid=job-body]')?.value ?? '').includes('周末忙'))
expect((await owner.inputValue(tid('job-body'))).includes(title), 'the description names the job')
await shot(owner, 'jb-00-write')
step('"帮我写描述" writes the description from the form')
await owner.fill(tid('job-body'), '负责点单、上餐、收拾桌面，周末全天。会说普通话或英语。')
await owner.waitForSelector(tid('job-checks'))
await owner.waitForSelector(tid('job-save') + ':not([disabled])')
await shot(owner, 'jb-01-form')
await owner.click(tid('job-save'))
await owner.waitForSelector(tid('hiring-note'))
const row = owner.locator(tid('store-job-row'), { hasText: title })
await row.waitFor()
const jobId = Number(await row.getAttribute('data-id'))
const first = await row.getAttribute('data-status')
expect(first === 'published' || first === 'pending', `posted: ${first}`)
step(`the owner posts job #${jobId} (${first})`)

if (first === 'pending') {
  // a new store: the platform looks first (§7.1)
  await admin.goto(BASE + '/admin/community')
  const kase = admin.locator(tid('cyq-case'), { hasText: title })
  await kase.waitFor()
  await kase.click()
  await admin.waitForSelector(`${tid('cyq-body')}:has-text("${title}")`)
  await admin.waitForSelector(tid('cyq-flags'))
  await shot(admin, 'jb-02-queue')
  await admin.check('[data-decision=keep]')
  await admin.click(tid('cyq-go'))
  await kase.waitFor({ state: 'detached' })
  await owner.reload()
  await row.waitFor()
  expect((await row.getAttribute('data-status')) === 'published', 'let out by the platform')
  step('the platform finds the held job in the queue, with why it was held, and lets it out')
}
await shot(owner, 'jb-03-jobs')

// ---- a customer near the store finds it and applies ----
const cust = await open({ width: 390, height: 844 }, HERE)
await cust.goto(BASE + '/account/login')
await cust.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
await cust.check(tid('login-agree'))
await cust.click(tid('login-send'))
await cust.waitForURL(u => u.pathname !== '/account/login')
await cust.goto(BASE + '/')
await cust.waitForSelector(tid('mall'))
await toPlaza(cust)
await cust.click(tid('plaza-jobs-card'))
await cust.waitForURL(u => u.pathname === '/jobs')
await cust.waitForSelector(tid('jobs-card-tip'))
await cust.fill(tid('jobs-search'), title)
await cust.press(tid('jobs-search'), 'Enter')
const item = cust.locator(`${tid('job-item')}[data-id="${jobId}"]`)
await item.waitFor()
await shot(cust, 'jb-04-channel')
await item.click()
await cust.waitForSelector(tid('job-detail'))
expect((await cust.locator(tid('job-pay')).innerText()).includes('600'), 'the pay range')
expect(await cust.locator(tid('job-promise')).isVisible(), 'the platform promise')
await shot(cust, 'jb-05-job')
step('the plaza\'s jobs card leads to the channel; the job is near, with its pay and the promise')

await cust.click(tid('job-apply'))
await cust.waitForSelector(tid('apply-sheet'))
await cust.fill(tid('seeker-name'), name)
await cust.fill(tid('seeker-area'), 'Makati')
await cust.fill(tid('seeker-intro'), '在奶茶店做过一年，周末都有空')
expect(!(await cust.isEnabled(tid('apply-send'))), 'not before the age and the right to work')
await cust.check(tid('apply-age'))
await cust.check(tid('apply-permit'))
await cust.fill(tid('apply-note'), '周末全天都可以')
await shot(cust, 'jb-06-apply')
await cust.click(tid('apply-send'))
await cust.waitForURL(u => /^\/me\/jobs\/\d+$/.test(u.pathname))
const appId = Number(new URL(cust.url()).pathname.split('/').pop())
await cust.waitForSelector(`${tid('my-application')}[data-status=new]`)
await cust.waitForSelector(`${tid('deal-event')}[data-event=applied]`)
step(`the customer fills in a card and applies (#${appId}); the phone stays theirs`)

// ---- the store reads it, writes, sets an interview ----
await owner.goto(BASE + '/merchant/hiring?tab=apps')
await owner.waitForSelector(tid('apps-desk'))
const arow = owner.locator(`${tid('app-row')}[data-id="${appId}"]`)
await arow.waitFor()
await arow.click()
await owner.waitForSelector(tid('app-open'))
expect((await owner.locator(tid('app-open')).innerText()).includes(name), 'the card')
expect(await owner.locator(tid('app-ask-phone')).isVisible(), 'no phone: the store can ask for it')
await owner.fill(tid('deal-input'), '你好，看到你的投递了，明天下午能来店里聊聊吗？')
await owner.click(tid('deal-send'))
await owner.locator(`${tid('deal-msg')}[data-mine=true]`, { hasText: '明天下午' }).waitFor()
await shot(owner, 'jb-07-desk')

const d = new Date(Date.now() + 86400000), pad = (n) => String(n).padStart(2, '0')
await owner.click(tid('app-interview'))
await owner.waitForSelector(tid('iv-sheet'))
await owner.fill(tid('iv-at'), `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T15:00`)
await owner.fill(tid('iv-who'), '王经理')
await owner.click(tid('iv-send'))
await owner.waitForSelector(tid('iv-sheet'), { state: 'detached' })
await owner.waitForSelector(`${tid('app-open')}[data-status=interview]`)
step('the store opens the application, writes in it and sends an interview card')

await cust.reload()
await cust.waitForSelector(`${tid('deal-event')}[data-event=seen]`)
await cust.locator(tid('deal-msg'), { hasText: '明天下午' }).waitFor()
const card = cust.locator(tid('deal-interview'))
await card.waitFor()
expect((await card.innerText()).includes('王经理'), 'who to ask for')
await shot(cust, 'jb-08-interview')
await card.locator(tid('iv-ok')).click()
await cust.waitForSelector(`${tid('deal-event')}[data-event=interview_ok]`)
await cust.waitForSelector(`${tid('my-application')}[data-status=interview]`)
step('the applicant sees it was read, the message and the interview card, and says they will come')

// ---- hired: a new member of staff ----
await owner.reload()
await owner.waitForSelector(tid('app-open'))
await owner.click(tid('app-hire'))
await owner.waitForSelector(`${tid('hire-sheet')}[data-ready]`)
expect((await owner.inputValue(tid('hire-name'))) === name, 'the name from the card')
await owner.fill(tid('hire-username'), username)
await owner.fill(tid('hire-password'), 'demo12345')
await shot(owner, 'jb-09-hire')
await owner.click(tid('hire-go'))
await owner.waitForSelector(tid('hire-sheet'), { state: 'detached' })
await owner.goto(BASE + '/merchant/staff')
await owner.waitForSelector(`tr[data-staff="${username}"]`)
expect((await owner.locator(`tr[data-staff="${username}"]`).innerText()).includes(name), 'on the staff page')
step('the store hires them: the staff form comes filled in and they are on the staff page')

await cust.reload()
await cust.waitForSelector(tid('deal-hired'))
await cust.waitForSelector(`${tid('my-application')}[data-status=hired]`)
await cust.goto(BASE + '/me/jobs')
await cust.waitForSelector(`${tid('my-app')}[data-status=hired]`)
await shot(cust, 'jb-10-hired')
step('the applicant hears they are hired')

// ---- the platform's pages ----
await admin.goto(BASE + '/admin/hire-stores')
await admin.waitForSelector(tid('hire-stores'))
await admin.locator('[data-testid^=hs-row-]').first().waitFor()
await admin.goto(BASE + '/admin/channels')
await admin.waitForSelector(tid('chs-country-PH'))
await admin.waitForSelector(tid('chs-cat-waiter'))
await shot(admin, 'jb-11-settings')
step('the platform sees the hiring stores and the settings of the channels')

// clean up: the job closes (the application is over already)
await owner.goto(BASE + '/merchant/hiring')
await row.waitFor()
await row.locator(tid('job-close')).click()
await owner.locator(`${tid('store-job-row')}[data-phase=closed]`, { hasText: title }).waitFor()
await api(admin, 'PUT', '/admin/community/settings', community)

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('jobs: all good')
})().catch(e => { console.error(e); process.exit(1) })
