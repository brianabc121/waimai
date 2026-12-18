// 招聘开放给各行业 in a real browser (docs/OPEN_HIRING_DESIGN.md, first
// part): the jobs channel picks an industry and its jobs, and "发招聘" leads a
// company that sells nothing here to the sign-up; it signs up "only to hire"
// in the beauty industry with no licence, lands on its hiring guide in a slim
// back office (other pages lead back to it), posts a one-off hairdresser job
// paid by the job, which the platform looks at first and lets out; a
// customer finds it under its industry with the "商家" badge, opens the
// merchant's page (what the platform knows, its jobs, no licence looked at)
// and the job with its days. The platform sees the merchant among the hiring
// stores and the new stores, and edits the industries; then the merchant
// starts selling and gets the opening guide of a store getting ready.
// Usage: BASE_URL=http://localhost:8080 node e2e/openhiring.cjs
//   (needs seed data, OTP_DEV_ECHO=true and GOOGLE_MAPS_API_KEY=stub)
const { chromium } = require('playwright')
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
const step = s => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (ok, what) => { if (!ok) throw new Error(what) }
const tid = id => `[data-testid=${id}]`
const local = '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const store = '小林美发 ' + local.slice(-4)
const title = '周六剪发师傅' + local.slice(-4)

// ---- the channel: industries, their jobs, and "发招聘" ----
const cust = await open({ width: 390, height: 844 }, HERE)
await cust.goto(BASE + '/jobs')
await cust.waitForSelector(tid('jobs-inds'))
// the row has the industries with jobs here (none may have any yet); the
// one picked from "全部行业" stays in it
await cust.click(tid('jobs-all-inds'))
await cust.waitForSelector(tid('jobs-inds-sheet'))
expect(await cust.locator(`${tid('jobs-inds-sheet')} [data-ind]`).count() >= 14, 'every industry is in the sheet')
await shot(cust, 'oh-01-industries')
await cust.click(`${tid('jobs-inds-sheet')} [data-ind=food]`)
await cust.waitForSelector(tid('jobs-inds-sheet'), { state: 'detached' })
await cust.waitForSelector(`${tid('jobs-inds')} [data-ind=food].on`)
await cust.click(tid('jobs-all-inds'))
await cust.waitForSelector(tid('jobs-inds-sheet'))
await cust.click(`${tid('jobs-inds-sheet')} [data-ind=beauty]`)
await cust.waitForSelector(tid('jobs-inds-sheet'), { state: 'detached' })
await cust.waitForSelector(`${tid('jobs-inds')} [data-ind=beauty].on`)
await cust.click(tid('jobs-post'))
await cust.waitForSelector(tid('jobs-post-sheet'))
await shot(cust, 'oh-02-post')
await cust.click(tid('jobs-post-company'))
await cust.waitForURL(u => u.pathname === '/signup' && u.searchParams.get('from') === 'jobs')
step('the channel picks an industry from its row and from "全部行业"; "发招聘" leads a company to the sign-up')

// ---- signing up only to hire, with no licence ----
await cust.waitForSelector(tid('signup') + '[data-step="1"]')
await cust.fill(tid('su-phone'), '+63' + local)
await cust.locator(tid('su-phone')).blur()
await cust.click(tid('su-send'))
await cust.waitForSelector(tid('su-sent'))
await cust.fill(tid('su-password'), 'password1')
await cust.fill(tid('su-name'), '小林')
await cust.check(tid('su-agree'))
await cust.click(tid('su-next'))
await cust.waitForSelector(tid('signup') + '[data-step="2"]')
await cust.waitForSelector(tid('su-no-licence'))
await cust.fill(tid('su-store'), store)
expect(await cust.locator(tid('su-mode-hire') + '[aria-checked=true]').count() === 1, 'from the jobs channel "只招人" is ticked')
expect(await cust.locator(tid('su-mode-delivery') + '[aria-checked=true]').count() === 0, 'and nothing sold')
await cust.click(tid('su-next'))
await cust.locator(tid('su-error'), { hasText: '业态' }).waitFor()
await cust.click(tid('su-ind-beauty'))
await shot(cust, 'oh-03-signup')
await cust.click(tid('su-next'))
await cust.waitForSelector(tid('signup') + '[data-step="3"]')
await cust.waitForSelector(tid('su-ho-public'))
await cust.click(tid('su-place'))
await cust.waitForSelector(tid('picker'))
await cust.click(tid('pin-confirm') + ':not([disabled])')
await cust.waitForSelector(tid('picker'), { state: 'detached' })
// a sign-up sent within 3 seconds of opening the page is a robot's
await cust.waitForTimeout(3000)
await cust.click(tid('su-create'))
await cust.waitForURL(u => u.pathname === '/merchant/start')
step('signing up from the channel: no licence, an industry, "只招人", and the address shown on the jobs')

// ---- the slim back office and its hiring guide ----
const owner = cust
await owner.waitForSelector(tid('hire-only-bar'))
await owner.locator(tid('start-progress'), { hasText: '2/4' }).waitFor()
expect((await owner.locator('h1').first().innerText()).includes('招聘引导'), 'the hiring guide')
expect(await owner.locator(tid('start-step') + '.open').getAttribute('data-step') === 'job', 'the first job is next')
expect(!(await owner.locator(tid('start-more')).count()), 'nothing more to do than hiring')
const bid = await owner.evaluate(() => Number(localStorage.getItem('branch_id') || 0))
const slug = await owner.evaluate(async b => {
  const r = await fetch(`/api/v1/merchant/branches/${b}/onboarding`, { headers: { 'X-Requested-With': 'e2e', 'X-Session': 'staff' } })
  return (await r.json()).prep.slug
}, bid)
expect(!!slug, 'the store has its page')
await shot(owner, 'oh-04-guide')
await owner.goto(BASE + '/merchant/menu')
await owner.waitForURL(u => u.pathname === '/merchant/start')
expect(!(await owner.locator('a[href="/merchant/menu"]').count()), 'no goods in the menu')
step('the hiring guide is at 2/4 with the first job next; the back office has no selling pages')

// ---- the first job: a one-off, paid by the job ----
await owner.click(tid('start-go-job'))
await owner.waitForURL(u => u.pathname === '/merchant/hiring')
await owner.waitForSelector(tid('hiring-page'))
await owner.click(tid('job-new'))
const form = owner.locator(tid('job-form'))
await form.waitFor()
await owner.waitForSelector(`${tid('job-inds')} [data-ind=beauty].on`)
await form.locator('[data-cat=hairdresser]').click()
await owner.fill(tid('job-title'), title)
await form.locator('[data-kind=gig]').click()
await owner.waitForSelector(tid('job-gig'))
expect(await form.locator(`${tid('job-gig')} .shift`).count() === 1, 'a one-off job starts with a day')
await form.locator('[data-unit=job]').click()
await owner.fill(tid('job-pay-min'), '800')
await owner.fill(tid('job-pay-max'), '1000')
await owner.fill(tid('job-gig-hours'), '4')
await form.locator('[data-permit=have]').check()
await owner.fill(tid('job-body'), '周六给客人剪发，自带工具更好。')
await owner.waitForSelector(tid('job-checks'))
await owner.waitForSelector(tid('job-save') + ':not([disabled])')
await shot(owner, 'oh-05-form')
await owner.click(tid('job-save'))
const row = owner.locator(tid('store-job-row'), { hasText: title })
await row.waitFor()
expect((await row.getAttribute('data-status')) === 'pending', 'a new merchant that only hires waits for the platform')
step('the merchant posts a one-off hairdresser job paid by the job; the platform looks first')

const admin = await open({ width: 1440, height: 900 })
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
await admin.goto(BASE + '/admin/community')
const kase = admin.locator(tid('cyq-case'), { hasText: title })
await kase.waitFor()
await kase.click()
await admin.waitForSelector(`${tid('cyq-body')}:has-text("${title}")`)
await admin.check('[data-decision=keep]')
await admin.click(tid('cyq-go'))
await kase.waitFor({ state: 'detached' })
await owner.reload()
await row.waitFor()
expect((await row.getAttribute('data-status')) === 'published', 'let out by the platform')
step('the platform lets it out from the queue')

// ---- a customer finds it, the merchant's page and the job ----
const seeker = await open({ width: 390, height: 844 }, HERE)
await seeker.goto(BASE + '/jobs?ind=beauty')
await seeker.waitForSelector(tid('jobs-inds'))
await seeker.fill(tid('jobs-search'), title)
await seeker.press(tid('jobs-search'), 'Enter')
const item = seeker.locator(tid('job-item'), { hasText: title })
await item.waitFor()
expect(await item.locator(tid('job-biz')).count() === 1, 'the job of a merchant that only hires has the "商家" badge')
await shot(seeker, 'oh-06-channel')
await seeker.goto(BASE + '/s/' + slug)
await seeker.waitForSelector(tid('hire-only-store'))
expect((await seeker.locator(tid('hire-only-store')).innerText()).includes(store), 'the merchant\'s card')
await seeker.waitForSelector(tid('hire-only-note'))
const onPage = seeker.locator(`${tid('hire-only-store')} ${tid('job-item')}`, { hasText: title })
await onPage.waitFor()
await shot(seeker, 'oh-07-merchant')
await onPage.click()
await seeker.waitForSelector(tid('job-detail'))
await seeker.waitForSelector(tid('job-ho-note'))
expect((await seeker.locator(tid('job-pay')).innerText()).includes('800'), 'the pay')
await shot(seeker, 'oh-08-job')
step('a customer finds it under beauty with the badge, the merchant\'s page with its jobs, and the job saying no licence was looked at')

// ---- the platform's pages ----
await admin.goto(BASE + '/admin/hire-stores')
await admin.waitForSelector(tid('hire-stores'))
await admin.click(tid('hs-f-hire_only'))
await admin.locator('[data-testid^=hs-row-]', { hasText: store }).locator(tid('hs-hire-only')).waitFor()
await admin.goto(BASE + '/admin/merchants?tab=new')
await admin.fill(tid('ns-search'), store)
await admin.locator(`${tid('ns-row')}[data-store="${store}"] ${tid('ns-hire-only')}`).waitFor()
await admin.goto(BASE + '/admin/channels')
await admin.waitForSelector(tid('chs-tree'))
await admin.click(tid('chs-ind-pick-beauty'))
await admin.waitForSelector(tid('chs-cat-hairdresser'))
// a new kind of job in beauty, saved, then switched off again
const code = 'lash_' + local.slice(-4).replace(/\d/g, d => 'abcdefghij'[d])
await admin.fill(tid('chs-cat-code'), code)
await admin.fill(tid('chs-cat-zh'), '美睫师')
await admin.click(tid('chs-cat-add'))
await admin.click(tid('chs-tree-save'))
await admin.waitForSelector(tid('chs-tree-saved'))
await admin.waitForSelector(tid('chs-cat-' + code))
await shot(admin, 'oh-09-tree')
await admin.uncheck(tid('chs-cat-on-' + code))
await admin.click(tid('chs-tree-save'))
await admin.waitForSelector(tid('chs-tree-saved'))
await admin.waitForSelector(tid('chs-wage-block-PH'))
step('the platform finds it among the hiring stores and the new stores, and adds a kind of job to an industry')

// ---- starting to sell ----
await owner.goto(BASE + '/merchant/start')
await owner.click(tid('open-ordering'))
await owner.waitForSelector(tid('open-ordering-sheet'))
await owner.click(tid('open-ordering-go'))
await owner.waitForSelector(tid('open-ordering-sheet'), { state: 'detached' })
await owner.waitForSelector(tid('hire-only-bar'), { state: 'detached' })
await owner.waitForFunction(() => document.querySelector('h1')?.textContent?.includes('开店引导'))
await owner.goto(BASE + '/merchant/menu')
await owner.waitForURL(u => u.pathname === '/merchant/menu')
// the whole menu now: 招聘 sits under 员工, which starts folded
await owner.waitForSelector(tid('nav-staff-fold'), { state: 'attached' })
expect(!(await owner.locator(tid('nav-hiring')).count()), '招聘 is folded under 员工')
await shot(owner, 'oh-10-selling')
await seeker.goto(BASE + '/s/' + slug)
await seeker.waitForSelector(tid('store-soon'))
expect(!(await seeker.locator(tid('hire-only-store')).count()), 'the store page is a store\'s now')
step('"开通点单" makes it a store getting ready, with the opening guide and every page, hiring kept')

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('openhiring: all good')
})().catch(e => { console.error(e); process.exit(1) })
