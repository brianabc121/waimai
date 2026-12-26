// 招聘的广告 第三批上② (docs/LISTING_ADS_DESIGN.md §20.7, §20.8): the platform
// turns the jobs channel's ads on in the Philippines on 竞价推广 (₱1.00 a
// click, ₱50.00 a day at least). 马卡蒂小馆 puts up a full-time waiter's job
// that says the pay, the shifts and six days, the duties, the meals, with
// the store's district and cover: 85 complete, only 投递 48 小时内看过 to
// add; on 市场营销 → 竞价推广 → 招聘 the owner promotes only that job at
// ₱3.00 a click. Five jobs of 卤味一家 are nearer to a customer standing by
// it; by 附近 in Makati the waiter's job is second, marked 广告 ⓘ after its
// title, whose why names the store and says how jobs rank; opened, it is
// charged the floor (nobody next). By 最新 there are no ads. A person posts
// a nanny's job; 我的招聘 has 推一推 on it, whose page shows the job as
// people see it under 招聘, 75 complete with what would add points, and
// starting it says there is no credit to promote with. At the end the plan
// stops, the channel is off again and the jobs are gone.
// Usage: BASE_URL=http://localhost:8080 DATABASE_URL=... node e2e/tg_jobs.cjs   (needs seed data, OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { execFileSync } = require('node:child_process')
const { mkdirSync } = require('node:fs')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
if (!process.env.DATABASE_URL) throw new Error('tg_jobs.cjs lays the other jobs and reads the click: it needs DATABASE_URL')
const sql = (q) => execFileSync('psql', [process.env.DATABASE_URL, '-Atc', q]).toString().trim()
const browser = await chromium.launch()
const errors = []
// by 卤味一家 (seed): 马卡蒂小馆 0.9 km off
const LUWEI = { latitude: 14.5600, longitude: 121.0180 }
async function open(viewport, init) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', timezoneId: 'Asia/Manila', geolocation: LUWEI, permissions: ['geolocation'],
    ignoreHTTPSErrors: process.env.E2E_INSECURE_TLS === '1' })
  if (init) await ctx.addInitScript(init.fn, init.arg)
  const page = await ctx.newPage()
  page.on('pageerror', e => errors.push(`pageerror: ${e.message}`))
  page.on('console', m => { if (m.type() === 'error' && !/favicon|Failed to load resource/.test(m.text())) errors.push(`console: ${m.text()}`) })
  page.on('dialog', d => d.accept())
  return page
}
const step = (s) => console.log('✓ ' + s)
const shot = (page, name) => page.screenshot({ path: `${SHOTS}/${name}.png` })
const expect = (got, want, what) => { if (got !== want) throw new Error(`${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`) }
const tid = (id) => `[data-testid=${id}]`
const text = async (page, sel) => (await page.locator(sel).first().innerText()).replace(/\s+/g, ' ').trim()
const apiOf = (page) => async (method, path, data, headers = {}) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e', ...headers } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
async function signIn(page, user) {
  await page.goto(BASE + (/^admin/.test(user) ? '/admin/login' : '/login'))
  await page.fill('input[autocomplete=username]', user)
  await page.fill('input[type=password]', 'demo1234')
  await page.click('button.primary')
  await page.waitForURL(u => !/\/login$/.test(u.pathname))
  return apiOf(page)
}
const stamp = String(Date.now() % 100000).padStart(5, '0')
const title = `全职服务员${stamp}`
const nanny = `育儿阿姨${stamp}`
// a new poster's first job waits for the platform: let it out
const letOut = async (adminApi, id) => {
  const kase = sql(`SELECT id FROM moderation_cases WHERE target_kind = 'job' AND target_id = ${id} AND status = 'open'`)
  if (kase) await adminApi('POST', `/admin/community/cases/${kase}/decide`, { decision: 'keep' })
  expect(sql(`SELECT status || ' ' || held FROM hire_posts WHERE id = ${id}`), 'published false', `job #${id} is out`)
}

let undo = []
try {
  const admin = await open({ width: 1440, height: 900 })
  const adminApi = await signIn(admin, 'admin')
  const owner = await open({ width: 1440, height: 900 })
  const ownerApi = await signIn(owner, 'owner1')
  const makati = (await adminApi('GET', '/admin/community/plazas')).plazas.find(p => p.country === 'PH' && p.name === 'Makati')
  expect(!!makati, true, 'Makati is a city of the plaza')
  if (makati.open !== 'on') await adminApi('PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on', slug: makati.slug })

  // ---- the platform: the ads on in the Philippines, and the jobs channel's ----
  const setup = await adminApi('GET', '/admin/tg/setup')
  if (!setup.enabled) { await adminApi('PUT', '/admin/tg/setup', { enabled: true }); undo.push(() => adminApi('PUT', '/admin/tg/setup', { enabled: false })) }
  await admin.goto(BASE + '/admin/tg-ads')
  await admin.waitForSelector(tid('atga-countries'))
  const ph = `${tid('atga-country')}[data-cc=PH]`
  if (!(await admin.locator(`${ph}[data-on="1"]`).count())) {
    await admin.click(`${ph} ${tid('atga-country-flip')}`)
    undo.push(() => adminApi('PUT', '/admin/tg/countries/PH', { enabled: false }))
  }
  await admin.waitForSelector(`${ph}[data-on="1"]`)
  expect(await admin.locator(`${ph} ${tid('atga-ch-jobs')}[data-on="1"]`).count(), 0, 'the jobs channel is not open before')
  expect(/底价 ₱1(\.00)? · 每天最少 ₱50/.test(await text(admin, `${ph} ${tid('atga-ch-jobs')}`)), true, 'the jobs channel\'s floor in the Philippines')
  expect(await admin.locator(`${ph} ${tid('atga-ch-market')}`).count(), 1, 'second-hand has its switch too')
  await admin.click(`${ph} ${tid('atga-ch-flip-jobs')}`)
  await admin.waitForSelector(`${ph} ${tid('atga-ch-jobs')}[data-on="1"]`)
  undo.push(() => adminApi('PUT', '/admin/tg/countries/PH/channels/jobs', { enabled: false }))
  await shot(admin, 'tg-jobs-01-countries')
  step('the platform turns the jobs channel\'s ads on in the Philippines: ₱1.00 a click, ₱50.00 a day at least')

  // ---- 马卡蒂小馆's waiter: the pay, the shifts, six days, the duties, meals ----
  const bid = (await ownerApi('GET', '/stores/makati')).branch.id
  const job = await ownerApi('POST', `/merchant/branches/${bid}/hire/posts`, {
    category: 'waiter', title, kind: 'full', headcount: 2, pay_min: 1800000, pay_max: 2200000, pay_unit: 'month',
    shifts: [{ name: '午班', start: '10:00', end: '14:00' }, { name: '晚班', start: '17:00', end: '21:00' }], days_week: 6,
    perks: ['meals'], langs: [{ code: 'zh', level: 'speak' }], experience: 'any', permit: 'have',
    body: '中午和晚上招待客人、点单、上菜、收台，熟悉菜单后可以学收银，月休四天，包一餐。' }, { 'Idempotency-Key': `tg-jobs-${stamp}` })
  await letOut(adminApi, job.id)
  undo.push(() => ownerApi('DELETE', `/merchant/branches/${bid}/hire/posts/${job.id}`).catch(() => {}))
  // five jobs of 卤味一家, by the customer: the waiter's is sixth by 附近
  const luwei = sql(`SELECT b.id || ' ' || (SELECT r.id FROM brands r WHERE r.branch_id = b.id ORDER BY r.is_main DESC, r.id LIMIT 1) FROM branches b WHERE b.slug = 'luwei'`).split(' ')
  sql(`INSERT INTO hire_posts (branch_id, brand_id, category, title, kind, headcount, pay_min, pay_max, pay_unit, currency, shifts, days_week, perks, langs,
      experience, permit, body, lang, status, held, phase, expires_at, published_at, created_at, poster, country_code, city)
    SELECT ${luwei[0]}, ${luwei[1]}, category, '卤味一家帮厨 ${stamp}-' || g, kind, 1, pay_min, pay_max, pay_unit, currency, shifts, days_week, perks, langs,
      experience, permit, body, lang, 'published', false, 'open', expires_at, now() - interval '1 hour', now() - interval '1 hour', 'store', country_code, city
    FROM hire_posts, generate_series(1, 5) g WHERE id = ${job.id}`)
  undo.push(async () => sql(`UPDATE hire_posts SET phase = 'closed', closed_at = now() WHERE title LIKE '卤味一家帮厨 ${stamp}-%'`))
  const merchant = sql(`SELECT merchant_id FROM branches WHERE id = ${bid}`)
  await adminApi('POST', `/admin/tg/merchants/${merchant}/receipt`, { currency: 'PHP', amount: 10000, method: '现金', note: '业务员当面收' },
    { 'Idempotency-Key': 'e2e-tg-jobs-' + Date.now() })

  // ---- the owner's plan in 招聘: only the waiter's job ----
  await owner.goto(BASE + '/merchant/tg?tab=plan&ch=jobs')
  await owner.waitForSelector(`${tid('tg-channel')}[data-channel=jobs]`)
  expect(await owner.locator(`${tid('tg-ch-jobs')}.on`).count(), 1, 'the jobs chip is chosen')
  const item = `${tid('tg-channel-item')}[data-code="${job.id}"]`
  await owner.waitForSelector(item)
  expect(await owner.getAttribute(item, 'data-can'), '1', `the waiter's job may be promoted (${await owner.getAttribute(item, 'data-why')})`)
  // pay 25, shifts and days 15, the district 10, duties 15, meals 10, the store's cover 10; no applications yet (TG84)
  expect(Number(await text(owner, `${item} ${tid('tg-channel-item-score')}`)), 85, 'how complete')
  expect((await text(owner, item)).includes('一半以上的投递 48 小时内看过 +15'), true, 'what would add points')
  await owner.fill(tid('tg-channel-bid-jobs'), '3.00')
  await owner.fill(tid('tg-channel-budget'), '50.00')
  await owner.click(tid('tg-channel-picked'))
  await owner.check(`${item} input[type=checkbox]`)
  if (!(await owner.isChecked(tid('tg-channel-active')))) await owner.check(tid('tg-channel-active'))
  await owner.click(tid('tg-channel-save'))
  await owner.waitForSelector(`${tid('tg-channel-notice')}:has-text("保存了")`)
  expect((await text(owner, 'aside')).includes('招聘共用这一本推广金'), true, 'the wallet\'s words name the jobs')
  const brand = (await ownerApi('GET', `/merchant/branches/${bid}/tg/channels/jobs`)).brands.find(b => b.plan)
  expect(!!brand && brand.plan.active && brand.plan.items_mode === 'picked', true, 'the plan is saved and on, the waiter\'s job picked')
  undo.push(() => ownerApi('POST', `/merchant/branches/${bid}/tg/channels/jobs/brands/${brand.brand_id}/stop`).catch(() => {}))
  await shot(owner, 'tg-jobs-02-plan')
  step(`马卡蒂小馆's waiter #${job.id} is 85 complete; promoted alone in 招聘 at ₱3.00 a click, ₱50.00 a day`)

  // ---- a customer by 卤味一家, 附近 in Makati ----
  const customer = await open({ width: 390, height: 844 }, {
    fn: ([city, at]) => { try { localStorage.setItem('plaza_city', String(city)); localStorage.setItem('mall_loc', JSON.stringify(at)) } catch {} },
    arg: [makati.id, { source: 'place', lat: LUWEI.latitude, lng: LUWEI.longitude, name: '卤味一家旁边', manual: true }],
  })
  const listed = customer.waitForResponse(r => r.url().includes('/api/v1/jobs?') && r.url().includes('ads=1'))
  await customer.goto(BASE + '/jobs')
  const got = (await (await listed).json()).jobs
  expect(got.map(j => j.id).indexOf(job.id), 1, `the ad is second (${got.map(j => j.id + (j.ad ? '*' : '')).join(' ')})`)
  expect(got.filter(j => j.ad).length, 1, 'one ad on the page')
  const ad = `${tid('job-item')}[data-id="${job.id}"]`
  await customer.waitForSelector(`${ad}[data-ad="1"]`)
  expect(await customer.locator(ad).count(), 1, 'the job once on the page')
  const ids = await customer.locator(tid('job-item')).evaluateAll(els => els.map(e => Number(e.getAttribute('data-id'))))
  expect(ids.indexOf(job.id), 1, 'second on the page too')
  expect((await text(customer, `${ad} ${tid('listing-ad')}`)).replace(/\s/g, ''), '广告i', 'the card says 广告 ⓘ')
  await shot(customer, 'tg-jobs-03-list')
  await customer.click(`${ad} ${tid('listing-ad')}`)
  await customer.waitForSelector(`${tid('mall-ad-why')}:has-text("付费推广")`)
  const why = await text(customer, tid('mall-ad-why'))
  expect(why.includes('马卡蒂小馆') && why.includes('投递有没有及时看'), true, `why: the store and how jobs rank (${why})`)
  expect(new URL(customer.url()).pathname, '/jobs', 'the ⓘ does not open the job')
  await shot(customer, 'tg-jobs-04-why')
  await customer.click(tid('mall-ad-why-ok'))
  await customer.waitForSelector(tid('mall-ad-why'), { state: 'detached' })
  await customer.waitForTimeout(1300) // seen: half on the screen for a second
  const click = customer.waitForResponse(r => r.url().endsWith('/api/v1/mall/tg/click'))
  await customer.click(`${ad} .ttl`)
  expect((await click).status(), 200, 'the open is booked')
  await customer.waitForURL(u => u.pathname === `/jobs/${job.id}`)
  const booked = sql(`SELECT count(*) || ' ' || coalesce(max(price), 0) || ' ' || bool_or(charged) FROM tg_clicks WHERE channel = 'jobs' AND target_kind = 'job' AND target_id = ${job.id}`)
  expect(booked, '1 100 true', 'one click, charged the floor: nobody next')
  step('a customer by 卤味一家 sees the waiter second by 附近, 广告 ⓘ after its title with why; the open is charged ₱1.00')

  // by 最新: no ads
  await customer.goto(BASE + '/jobs')
  await customer.waitForSelector(tid('job-item'))
  const newest = customer.waitForResponse(r => r.url().includes('/api/v1/jobs?') && r.url().includes('sort=new'))
  await customer.click('[data-sort=new]')
  const plain = (await (await newest).json()).jobs
  expect(plain.filter(j => j.ad).length, 0, 'no ads by 最新')
  expect(new URL((await newest).url()).searchParams.get('ads'), null, 'the page does not ask for ads by 最新')
  step('by 最新 no ads')

  // ---- a person's nanny: 我的招聘 → 推一推 ----
  const person = await open({ width: 390, height: 844 })
  await person.goto(BASE + '/account/login')
  await person.fill(tid('login-phone'), '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0'))
  await person.check(tid('login-agree'))
  await person.click(tid('login-send'))
  await person.waitForURL(u => u.pathname !== '/account/login')
  const personApi = apiOf(person)
  await personApi('POST', '/customer/hire/rules', {})
  const mine = await personApi('POST', '/customer/hire/posts', {
    category: 'childcare', title: nanny, kind: 'part', headcount: 1, pay_min: 60000, pay_max: 70000, pay_unit: 'day',
    shifts: [{ name: '白天', start: '08:00', end: '18:00' }], days_week: 6, perks: ['meals'], langs: [{ code: 'zh', level: 'speak' }],
    experience: 'any', permit: 'have', body: '照顾一岁半的宝宝，喂饭、洗澡、哄睡，陪玩讲故事，宝宝睡觉时做点家务。',
    poster_name: '李太太', lat: 14.5585, lng: 121.0200, addr: '翠景花园 3 栋 8A', area: 'Legazpi Village', live_in: false,
  }, { 'Idempotency-Key': `tg-jobs-p-${stamp}` })
  await letOut(adminApi, mine.id)
  undo.push(() => personApi('DELETE', `/customer/hire/posts/${mine.id}`).catch(() => {}))
  // 推一推 asks for an account a week old (TG75)
  sql(`UPDATE customers SET created_at = now() - interval '8 days' WHERE id = (SELECT customer_id FROM hire_posts WHERE id = ${mine.id})`)
  await person.goto(BASE + '/me/hiring')
  const row = `${tid('my-hiring-job')}[data-id="${mine.id}"]`
  await person.waitForSelector(`${row} ${tid('boost-go')}`)
  await person.click(`${row} ${tid('boost-go')}`)
  await person.waitForURL(u => u.pathname === '/me/promote/boost' && u.searchParams.get('kind') === 'job' && u.searchParams.get('ref') === String(mine.id))
  await person.waitForSelector(tid('tb-b-preview'))
  const pv = await text(person, tid('tb-b-preview'))
  expect(pv.includes(nanny) && pv.includes('招聘'), true, `what people see, under 招聘 (${pv})`)
  // pay 25, shifts and days 15, the area 10, duties 15, meals 10; no photo, no applications
  expect(Number(await person.getAttribute(tid('tb-b-complete'), 'data-score')), 75, 'how complete')
  const miss = await text(person, tid('tb-b-complete'))
  expect(miss.includes('工作环境照片 +10') && miss.includes('一半以上的投递 48 小时内看过 +15'), true, `what would add points (${miss})`)
  expect(await person.locator(tid('tb-b-why')).count(), 0, 'it may be promoted')
  await person.click(`${tid('tb-b-daily')}[data-daily="2000"]`)
  await person.click(`${tid('tb-b-days')}[data-days="1"]`)
  await shot(person, 'tg-jobs-05-boost')
  await person.click(tid('tb-b-start'))
  await person.waitForSelector(`${tid('tb-b-note')}:has-text("先充值")`)
  expect(await person.locator(tid('tb-b-on')).count(), 0, 'nothing started')
  step('a person\'s nanny: 我的招聘 → 推一推 shows it under 招聘, 75 complete with what would add points; no credit, so top up first')

  // ---- the plan stops, the channel off ----
  await owner.reload()
  await owner.waitForSelector(tid('tg-channel-stop'))
  await owner.click(tid('tg-channel-stop'))
  await owner.waitForSelector(`${tid('tg-channel-notice')}:has-text("停了")`)
  await admin.goto(BASE + '/admin/tg-ads')
  await admin.waitForSelector(`${ph} ${tid('atga-ch-jobs')}[data-on="1"]`)
  await admin.click(`${ph} ${tid('atga-ch-flip-jobs')}`)
  await admin.waitForSelector(`${ph} ${tid('atga-ch-jobs')}:not([data-on])`)
  step('the plan stops; the jobs channel\'s ads off again')

  if (errors.length) throw new Error('page errors:\n' + errors.join('\n'))
  console.log('tg_jobs: all good')
} catch (e) {
  console.error(e)
  process.exitCode = 1
} finally {
  for (const u of undo.reverse()) await Promise.resolve().then(u).catch(() => {})
  await browser.close()
}
})()
