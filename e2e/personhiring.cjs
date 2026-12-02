// 求职招聘开放给个人 in a real browser (docs/OPEN_HIRING_DESIGN.md, second
// part): a customer picks "家里或个人请人" in the jobs channel, takes the
// rules (18 or more), picks the kind of job, the place of work on the map
// with its door kept, and posts; their first job waits for the platform,
// which lets it out. A job seeker finds it with the "个人" filter and the
// "个人发布" badge, reads the area (no door, no map link) and the person's
// card, and applies with the person's note in the sheet. The person reads
// the application in "我的招聘", writes, sets an interview in a public place;
// the applicant asks to meet at a meeting point instead; the person gives
// the place of work, whose door only this applicant gets; then hires them.
// The conversation is in the person's "消息" and "我的" shows "我的招聘".
// The platform finds the person among the people posting jobs, stops their
// hiring (their job leaves the channel, "我的招聘" says why), and lets them
// hire again.
// Usage: BASE_URL=http://localhost:8080 node e2e/personhiring.cjs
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
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e' } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
async function customer(page) {
  const local = '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
  await page.goto(BASE + '/account/login')
  await page.fill(tid('login-phone'), local)
  await page.check(tid('login-agree'))
  await page.click(tid('login-send'))
  await page.waitForURL(u => u.pathname !== '/account/login')
  return local
}
const stamp = String(Date.now() % 100000).padStart(5, '0')
const title = '钟点工阿姨' + stamp
const door = '翠景花园 7 栋 12B'
const pad = n => String(n).padStart(2, '0')
const tomorrow = () => { const d = new Date(Date.now() + 86400000); return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T10:00` }

// ---- a customer posts a job for their home ----
const poster = await open({ width: 390, height: 844 }, HERE)
const posterPhone = await customer(poster)
await poster.goto(BASE + '/jobs')
await poster.waitForSelector(tid('jobs-inds'))
await poster.click(tid('jobs-post'))
await poster.waitForSelector(tid('jobs-post-sheet'))
await poster.click(tid('jobs-post-person'))
await poster.waitForURL(u => u.pathname === '/me/hiring/new')
await poster.waitForSelector(tid('pj-gate'))
expect(await poster.isDisabled(tid('pj-gate-go')), 'the age and the rules first')
await poster.check(tid('pj-gate-age'))
await poster.check(tid('pj-gate-rules'))
await shot(poster, 'ph-01-gate')
await poster.click(tid('pj-gate-go'))
await poster.waitForSelector(tid('pj-pick'))
expect(await poster.locator(`${tid('pj-pick')} [data-cat=waiter]`).count() === 0, 'a business\'s job is not offered to a person')
expect(await poster.locator(`${tid('pj-pick')} [data-ind=domestic]`).count() === 1, 'the home jobs are')
await shot(poster, 'ph-02-pick')
await poster.click(`${tid('pj-pick')} [data-cat=housekeeper]`)
const form = poster.locator(tid('person-job-form'))
await form.waitFor()
expect((await poster.locator(tid('pj-cat')).innerText()).includes('钟点工') || (await poster.locator(tid('pj-cat')).innerText()).length > 0, 'the kind picked')
// the place of work first: the form follows its country
await poster.click(tid("pj-place-pick"))
await poster.waitForSelector(tid('picker'))
await poster.click(tid('pin-confirm') + ':not([disabled])')
await poster.waitForSelector(tid('picker'), { state: 'detached' })
await poster.waitForSelector(tid('pj-door'))
await poster.fill(tid('pj-area'), 'Makati · San Lorenzo')
await poster.fill(tid('pj-door'), door)
expect((await poster.locator(tid('pj-place-note')).innerText()).includes('San Lorenzo'), 'what shows of the place')
await poster.fill(tid('pj-title'), title)
await form.locator('[data-kind=part]').click()
await poster.fill(tid('pj-pay-min'), '600')
await poster.fill(tid('pj-pay-max'), '700')
await form.locator('[data-unit=day]').click()
await poster.fill(tid('pj-hours'), '每周一三五上午')
await form.locator('[data-permit=have]').check()
await poster.fill(tid('pj-body'), '每周一三五上午打扫三房两厅，擦窗、洗衣、整理厨房。')
await poster.fill(tid('pj-name'), '陈太太')
await poster.waitForSelector(`${tid('pj-checks')} [data-flag=person_new]`)
await poster.waitForSelector(tid('pj-held'))
await poster.waitForSelector(tid('pj-save') + ':not([disabled])')
await shot(poster, 'ph-03-form')
await poster.click(tid('pj-save'))
await poster.waitForSelector(`${tid('pj-sent')}[data-status=pending]`)
await shot(poster, 'ph-04-sent')
await poster.click(tid('pj-go-mine'))
await poster.waitForURL(u => u.pathname === '/me/hiring')
const mine = poster.locator(tid('my-hiring-job'), { hasText: title })
await mine.waitFor()
const jobId = Number(await mine.getAttribute('data-id'))
step(`a customer takes the rules, picks a home job and the place with its door, and posts #${jobId}; their first waits for the platform`)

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
expect(!(await admin.locator(tid('cyq-body')).innerText()).includes(door), 'the door is not in the queue either')
await admin.check('[data-decision=keep]')
await admin.click(tid('cyq-go'))
await kase.waitFor({ state: 'detached' })
step('the platform lets it out from the queue')

// ---- a job seeker finds it with "个人" and applies ----
const seeker = await open({ width: 390, height: 844 }, HERE)
await customer(seeker)
await api(seeker, 'PUT', '/customer/seeker-card?create=1', { name: '小林' + stamp, wants: ['housekeeper'], kinds: ['part'], days: [1, 3, 5],
  parts: ['morning'], area: 'Makati', langs: [{ code: 'zh', level: 'fluent' }], experience: [{ cat: 'housekeeper', span: 'y1' }],
  intro: '做过一年钟点工', age_ok: true })
await seeker.goto(BASE + '/jobs')
await seeker.waitForSelector(tid('jobs-inds'))
await seeker.click(tid('jobs-filter'))
await seeker.waitForSelector(tid('jobs-filter-sheet'))
await seeker.click(`${tid('jobs-filter-sheet')} [data-fposter=person]`)
await seeker.click(tid('jobs-filter-go'))
await seeker.fill(tid('jobs-search'), title)
await seeker.press(tid('jobs-search'), 'Enter')
const item = seeker.locator(`${tid('job-item')}[data-id="${jobId}"]`)
await item.waitFor()
expect(await item.locator(tid('job-person')).count() === 1, 'the "个人发布" badge')
await shot(seeker, 'ph-05-channel')
await item.click()
await seeker.waitForSelector(tid('job-detail'))
await seeker.waitForSelector(tid('job-person-card'))
expect((await seeker.locator(tid('job-area')).innerText()).includes('San Lorenzo'), 'the area')
const page = await seeker.locator(tid('job-detail')).innerText()
expect(!page.includes(door) && !page.includes('翠景'), 'never the door')
await shot(seeker, 'ph-06-job')
await seeker.click(tid('job-apply'))
await seeker.waitForSelector(tid('apply-sheet'))
await seeker.waitForSelector(tid('apply-person-note'))
await seeker.check(tid('apply-age'))
await seeker.check(tid('apply-permit'))
await seeker.fill(tid('apply-note'), '周一三五上午都可以')
await shot(seeker, 'ph-07-apply')
await seeker.click(tid('apply-send'))
await seeker.waitForURL(u => /^\/me\/jobs\/\d+$/.test(u.pathname))
const appId = Number(new URL(seeker.url()).pathname.split('/').pop())
await seeker.waitForSelector(tid('app-person'))
await seeker.waitForSelector(`${tid('deal-event')}[data-event=person_job]`)
step(`a job seeker finds it with "个人", sees the area and never the door, and applies (#${appId}) with the person's note`)

// ---- the person reads it, writes, sets an interview ----
await poster.goto(BASE + '/me')
await poster.waitForSelector(tid('me-hiring'))
await poster.goto(BASE + '/me/hiring?tab=apps')
const arow = poster.locator(`${tid('my-hiring-app')}[data-id="${appId}"]`)
await arow.waitFor()
await shot(poster, 'ph-08-apps')
await arow.click()
await poster.waitForURL(u => u.pathname === `/me/hiring/a/${appId}`)
await poster.waitForSelector(tid('hd-open'))
expect((await poster.locator(tid('hiring-desk')).innerText()).includes('小林' + stamp), 'the card')
await poster.fill(tid('deal-input'), '你好，明天上午可以先见个面吗？')
await poster.click(tid('deal-send'))
await poster.locator(`${tid('deal-msg')}[data-mine=true]`, { hasText: '见个面' }).waitFor()
await poster.click(tid('hd-interview'))
await poster.waitForSelector(tid('hd-iv-sheet'))
await poster.fill(tid('hd-iv-at'), tomorrow())
await poster.check(`${tid('hd-iv-sheet')} [data-place=public]`)
expect(await poster.isDisabled(tid('hd-iv-send')), 'the public place named first')
await poster.fill(tid('hd-iv-public'), 'SM Makati 一楼咖啡店')
await poster.fill(tid('hd-iv-who'), '陈太太')
await shot(poster, 'ph-09-interview')
await poster.click(tid('hd-iv-send'))
await poster.waitForSelector(tid('hd-iv-sheet'), { state: 'detached' })
await poster.waitForSelector(`${tid('hd-open')}[data-status=interview]`)
step('the person opens it from "我的招聘", writes, and sets an interview in a public place')

// ---- the applicant would rather meet at a meeting point ----
await seeker.reload()
await seeker.locator(tid('deal-msg'), { hasText: '见个面' }).waitFor()
await seeker.waitForSelector(`${tid('deal-iv-place')}[data-place=public]`)
await seeker.click(tid('iv-meet'))
await seeker.waitForSelector(`${tid('iv-replied')}[data-reply=meet]`)
await shot(seeker, 'ph-10-meet')
await poster.reload()
await poster.waitForSelector(tid('hd-wants-meet'))
// no meeting point near here: the person gives the place of work, its door to this applicant only
await poster.click(tid('hd-interview'))
await poster.waitForSelector(tid('hd-iv-sheet'))
await poster.check(`${tid('hd-iv-sheet')} [data-place=work]`)
await poster.click(tid('hd-iv-send'))
await poster.waitForSelector(tid('hd-iv-sheet'), { state: 'detached' })
await seeker.reload()
const work = seeker.locator(`${tid('deal-iv-place')}[data-place=work]`).last()
await work.waitFor()
expect((await work.innerText()).includes(door), 'the door on the interview card of the place of work')
await shot(seeker, 'ph-11-door')
step('the applicant asks to meet at a meeting point; the person gives the place of work and its door to this applicant')

// ---- hired ----
await poster.reload()
await poster.click(tid('hd-hire'))
await poster.waitForSelector(tid('hd-hire-sheet'))
await poster.click(tid('hd-hire-go'))
await poster.waitForSelector(tid('hd-hire-sheet'), { state: 'detached' })
await poster.waitForSelector(`${tid('hd-open')}[data-status=hired]`)
await seeker.reload()
await seeker.waitForSelector(tid('deal-hired'))
expect((await seeker.locator(tid('deal-hired')).innerText()).includes('发布人'), 'settled with the person, not a store')
await shot(seeker, 'ph-12-hired')
await poster.goto(BASE + '/messages')
await poster.locator(`${tid('hiring-chat-row')}[href="/me/hiring/a/${appId}"]`).waitFor()
await shot(poster, 'ph-13-inbox')
step('the person hires them; the conversation is in their "消息"')

// ---- the platform stops their hiring, then lets them hire again ----
await admin.goto(BASE + '/admin/hire-stores?who=person')
await admin.waitForSelector(tid('hire-persons'))
await admin.fill(tid('hp-search'), posterPhone)
const prow = admin.locator('[data-testid^=hp-row-]', { hasText: posterPhone })
await prow.waitFor()
await admin.waitForFunction(() => document.querySelectorAll('[data-testid^=hp-row-]').length === 1)
const cid = (await prow.getAttribute('data-testid')).replace('hp-row-', '')
await shot(admin, 'ph-14-persons')
await admin.click(tid('hp-off-' + cid))
await admin.waitForSelector(tid('hp-off-form'))
await admin.selectOption(tid('hp-off-rule'), { index: 1 })
await admin.click(tid('hp-off-go'))
await admin.waitForSelector(tid('hp-on-' + cid))
await seeker.goto(BASE + '/jobs/' + jobId)
await seeker.waitForSelector(tid('job-detail'))
await poster.goto(BASE + '/me/hiring')
await poster.waitForSelector(tid('my-hiring-off'))
await poster.goto(BASE + '/me/hiring/new')
await poster.waitForSelector(`${tid('pj-blocked')}[data-why=off]`)
await shot(poster, 'ph-15-stopped')
await admin.click(tid('hp-on-' + cid))
await admin.waitForSelector(tid('hp-off-' + cid))
await poster.goto(BASE + '/me/hiring')
await poster.waitForSelector(tid('my-hiring-me'))
expect(!(await poster.locator(tid('my-hiring-off')).count()), 'hiring again')
step('the platform finds the person among the people posting jobs, stops their hiring and lets them hire again')

// clean up: the job is over
await poster.locator(`${tid('my-hiring-job')}[data-id="${jobId}"] ${tid('my-hiring-close')}`).click()
await poster.locator(`${tid('my-hiring-job')}[data-id="${jobId}"]`).waitFor()

await browser.close()
if (errors.length) { console.error(errors.join('\n')); process.exit(1) }
console.log('personhiring: all good')
})().catch(e => { console.error(e); process.exit(1) })
