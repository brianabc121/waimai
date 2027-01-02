// 房屋 第二批② in a real browser (docs/HOMES_DESIGN.md §23.6): a lister puts
// a flat up in Makati and the platform lets it out. A seeker writes a 求租
// (the community's first words once, when it is first sent): Legazpi
// Village, up to ₱30,000, one bedroom. The lister finds it in 求租求购 and
// answers with the flat; the seeker sees one answer, opens the flat and asks
// for a viewing tomorrow at ten; the card is in their conversation, the
// lister confirms it there. After the visit (its time moved back in the
// database) the seeker says 有点不一样 · 比照片旧 on 我的看房, the lister marks
// they came and answers once; a third person sees 看过的人说 on the flat. Two
// more people (in the database) and the third say it is rented: the yellow
// bar is up, the lister says 还在租 with a code texted to their phone and it
// goes. The third keeps the search (1 室) as 有新房源提醒我, finds it in 我的房屋
// → 找房提醒 and opens it with its filters on again, then drops it.
// Times and votes are moved in the database, so it needs DATABASE_URL and psql.
// Usage: BASE_URL=http://localhost:8080 DATABASE_URL=... node e2e/homes-more.cjs   (needs seed data and OTP_DEV_ECHO=true)
const { chromium } = require('playwright')
const { backKept, patientReads } = require('./lib.cjs')
const { mkdirSync } = require('node:fs')
const { execFileSync } = require('node:child_process')

;(async () => {

const BASE = process.env.BASE_URL || 'http://localhost:8080'
const SHOTS = process.env.SHOTS_DIR || 'e2e/shots'
mkdirSync(SHOTS, { recursive: true })
if (!process.env.DATABASE_URL) throw new Error('homes-more.cjs moves a viewing\'s time: it needs DATABASE_URL')
const sql = (q) => execFileSync('psql', [process.env.DATABASE_URL, '-Atc', q]).toString().trim()
const browser = await chromium.launch()
const errors = []
const MAKATI = { latitude: 14.5547, longitude: 121.0244 }
async function open(viewport = { width: 390, height: 844 }) {
  const ctx = await browser.newContext({ viewport, locale: 'zh-CN', timezoneId: 'Asia/Manila', deviceScaleFactor: 2, geolocation: MAKATI, permissions: ['geolocation'] })
  await patientReads(ctx)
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
const stamp = Date.now() % 100000
const tap = async (loc) => { await loc.evaluate(e => e.scrollIntoView({ block: 'center' })); await loc.click() }
const phone = () => '9' + String(Math.floor(Math.random() * 1e9)).padStart(9, '0')
const api = async (page, method, path, data) => {
  const r = await page.request.fetch(BASE + '/api/v1' + path, { method, data, headers: { 'X-Requested-With': 'e2e' } })
  if (!r.ok()) throw new Error(`${method} ${path}: ${r.status()} ${await r.text()}`)
  return r.json()
}
// signs in with a new number; the number as it is kept
async function signIn(page) {
  await page.waitForURL(u => u.pathname === '/account/login')
  const p = phone()
  await page.fill(tid('login-phone'), p)
  await page.check(tid('login-agree'))
  await page.click(tid('login-send'))
  await page.waitForURL(u => u.pathname !== '/account/login')
  return '+63' + p
}
async function gate(page, name) {
  await page.waitForSelector(tid('meetup-gate'))
  await page.fill(tid('gate-nickname'), name)
  await page.check(tid('gate-age'))
  await page.check(tid('gate-rules'))
  await page.click(tid('gate-go'))
  await page.waitForSelector(tid('meetup-gate'), { state: 'detached' })
}
async function picture(page, n, name = 'room.png') {
  const b64 = await page.evaluate(([seed, k]) => {
    const c = document.createElement('canvas'); c.width = 800; c.height = 600
    const g = c.getContext('2d'); g.fillStyle = `hsl(${(seed + k * 97) % 360} 30% 88%)`; g.fillRect(0, 0, 800, 600)
    for (let i = 0; i < 16; i++) { g.fillStyle = `hsl(${(seed * 31 + k * 13 + i * 47) % 360} 60% 50%)`; g.fillRect((seed * 11 + k * 29 + i * 83) % 700, (seed * 5 + k * 17 + i * 61) % 500, 90, 90) }
    return c.toDataURL('image/png').split(',')[1]
  }, [stamp + 7, n])
  return { name, mimeType: 'image/png', buffer: Buffer.from(b64, 'base64') }
}
async function toMakati(page, id) {
  await page.waitForSelector(tid('homes-home'))
  await page.waitForFunction(() => document.querySelector('[data-testid=plaza-cities]') || document.querySelector('[data-testid=homes-list]') || document.querySelector('[data-testid=homes-none]'))
  if (!(await page.locator(tid('plaza-cities')).count())) await page.click(tid('homes-loc'))
  await page.click(`${tid('city')}[data-id="${id}"]`)
  await page.waitForSelector(tid('plaza-cities'), { state: 'detached' })
  await page.waitForSelector(tid('homes-list'), { state: 'attached' })
}
const settled = (page) => page.waitForTimeout(800)

// ---- the platform: Makati's plaza open, homes open in the Philippines ----
const admin = await open({ width: 1440, height: 900 })
await admin.goto(BASE + '/admin/login')
await admin.fill('input[autocomplete=username]', 'admin')
await admin.fill('input[type=password]', 'demo1234')
await admin.click('button.primary')
await admin.waitForURL(u => !/\/login$/.test(u.pathname))
const plazas = await api(admin, 'GET', '/admin/community/plazas')
const makati = plazas.plazas.find(p => p.country === 'PH' && p.name === 'Makati')
expect(makati, 'Makati is a city of the plaza')
if (makati.open !== 'on') await api(admin, 'PUT', `/admin/community/plazas/${makati.id}`, { name: makati.name, names: makati.names ?? {}, open: 'on', slug: makati.slug })
const countries = await api(admin, 'GET', '/admin/community/homes-countries')
const ph = (countries.countries ?? countries).find(c => c.code === 'PH')
expect(ph, 'the Philippines has its row of homes')
if (ph.mode !== 'open') await api(admin, 'PUT', '/admin/community/homes-countries', { ...ph, mode: 'open' })

// ---- a lister puts a flat up (the four steps of the first batch) ----
const lin = await open()
await lin.goto(BASE + '/homes')
await toMakati(lin, makati.id)
await lin.click(tid('homes-new'))
const linPhone = await signIn(lin)
await lin.waitForURL(u => u.pathname === '/homes/new')
await gate(lin, `周房东${stamp}`)
await lin.waitForSelector(tid('home-form-avatar'))
await lin.setInputFiles(tid('home-avatar-file'), await picture(lin, 9, 'me.png'))
await lin.waitForSelector(`${tid('home-form')}[data-step="1"]`)
await lin.click(tid('home-f-rent'))
await lin.check(`${tid('home-f-kind')}[data-kind=whole]`)
await lin.check(`${tid('home-f-role')}[data-role=owner]`)
await lin.click(tid('home-f-next'))
await lin.waitForSelector(`${tid('home-form')}[data-step="2"]`)
await lin.setInputFiles(tid('home-f-photo'), [await picture(lin, 1), await picture(lin, 2), await picture(lin, 3)])
await lin.waitForFunction(() => document.querySelectorAll('[data-testid=home-f-photos] .ph img').length === 3)
await lin.waitForSelector(`${tid('home-f-next')}:not([disabled])`)
await lin.click(tid('home-f-next'))
await lin.waitForSelector(`${tid('home-form')}[data-step="3"]`)
await lin.click(tid('home-f-pick'))
await lin.click(tid('pin-confirm') + ':not([disabled])')
await lin.fill(tid('home-f-building'), `Salcedo Park ${stamp}`)
await lin.fill(tid('home-f-area'), 'Legazpi Village')
await lin.fill(tid('home-f-beds'), '1')
await lin.fill(tid('home-f-baths'), '1')
await lin.fill(tid('home-f-size'), '45')
await lin.click(`${tid('home-f-furnish')}[data-furnish=full]`)
await lin.click(tid('home-f-next'))
await lin.waitForSelector(`${tid('home-form')}[data-step="4"]`)
await lin.fill(tid('home-f-price'), '28000')
await lin.selectOption(tid('home-f-advance'), '1')
await lin.selectOption(tid('home-f-deposit'), '2')
await lin.selectOption(tid('home-f-fee-assoc'), 'in')
const title = `Salcedo 一房 近公园 ${stamp}`
await lin.fill(tid('home-f-title'), title)
await lin.fill(tid('home-f-intro'), '楼下就是公园，周末有市集。')
await lin.fill(tid('home-f-phone'), '+63917' + String(Math.floor(Math.random() * 1e7)).padStart(7, '0'))
await lin.waitForSelector(tid('home-notes'))
await lin.check(tid('home-notes-ok'))
await lin.click(tid('home-f-publish'))
await lin.waitForURL(u => /^\/homes\/[A-Z0-9]{8}$/.test(u.pathname))
const code = new URL(lin.url()).pathname.split('/')[2]
const pending = (await api(admin, 'GET', `/admin/community/homes?status=pending&q=${code}`)).homes.find(h => h.code === code)
expect(pending && pending.case_id, `${code} waits with a case`)
await api(admin, 'POST', `/admin/community/cases/${pending.case_id}/decide`, { decision: 'keep' })
await lin.reload()
await lin.waitForSelector(`${tid('home-mine')}[data-status=published]`)
step(`a lister puts ${code} up in Legazpi Village (₱28,000, one bedroom); the platform lets it out`)

// ---- a seeker writes a 求租 ----
const wang = await open()
await wang.goto(BASE + '/homes')
await toMakati(wang, makati.id)
await tap(wang.locator(`${tid('homes-tab')}[data-tab=want]:visible`))
await wang.waitForURL(u => u.pathname === '/homes/wanted')
await wang.waitForSelector(tid('homes-wanted'))
await shot(wang, 'homes-more-01-wanted')
await wang.click(tid('wants-new'))
await signIn(wang)
await wang.waitForURL(u => u.pathname === '/homes/wanted/new')
await wang.waitForSelector(tid('want-form'))
await wang.click(`${tid('wf-deal')}[data-deal=rent]`)
await wang.click(`${tid('wf-kind')}[data-kind=whole]`)
await wang.fill(tid('wf-place'), 'Legazpi Village')
await wang.fill(tid('wf-budget'), '30000')
await wang.fill(tid('wf-beds'), '1')
await wang.fill(tid('wf-months'), '12')
await wang.fill(tid('wf-people'), '2')
await wang.fill(tid('wf-note'), `两个人上班族，想长租一年 ${stamp}`)
await shot(wang, 'homes-more-02-want-form')
await wang.click(tid('wf-save'))
// the community's first words, once, then it is sent again
await gate(wang, `王租客${stamp}`)
await wang.waitForURL(u => /^\/homes\/wanted\/[A-Za-z0-9]{8}$/.test(u.pathname))
const want = new URL(wang.url()).pathname.split('/')[3]
await wang.waitForSelector(`${tid('want-page')}[data-phase=open]`)
await wang.waitForSelector(tid('want-mine'))
expect((await wang.innerText(tid('want-budget'))).includes('30,000'), 'up to ₱30,000')
await shot(wang, 'homes-more-03-want-page')
step(`a seeker writes ${want}: 求租 · 整租 in Legazpi Village up to ₱30,000, the community's first words once on the way`)

// ---- the lister finds it and answers with the flat ----
await lin.goto(BASE + '/homes/wanted')
await lin.waitForSelector(tid('wants-list'), { state: 'attached' })
const wcard = lin.locator(`${tid('want-card')}[data-code="${want}"]`)
await wcard.first().waitFor()
await tap(wcard.first())
await lin.waitForURL(u => u.pathname === `/homes/wanted/${want}`)
await lin.click(tid('want-answer'))
await lin.click(`${tid('want-pick')}[data-code="${code}"]`)
await lin.fill(tid('want-answer-body'), '我这套在 Legazpi，月租 ₱28,000，可以来看。')
await lin.click(tid('want-answer-send'))
await lin.waitForURL(u => /^\/me\/deals\/\d+$/.test(u.pathname))
const deal = new URL(lin.url()).pathname.split('/')[3]
await lin.waitForSelector(`${tid('ldeal-pin')}[data-kind=house]`)
step(`the lister finds it in 求租求购 and sends ${code}; the conversation is pinned to the flat`)

await wang.reload()
await wang.waitForFunction(() => /1 人/.test(document.querySelector('[data-testid=want-answers]')?.textContent ?? ''))
step('the seeker sees one answer on their 求租')

// ---- the seeker asks for a viewing; the lister confirms it in the conversation ----
await wang.goto(BASE + `/homes/${code}`)
await wang.waitForSelector(`${tid('home-page')}[data-phase=open]`)
await tap(wang.locator(tid('home-viewing')))
await wang.waitForSelector(tid('viewing-sheet'))
await wang.selectOption(tid('viewing-people'), '2')
await wang.fill(tid('viewing-note'), '我们下班后过来')
await shot(wang, 'homes-more-04-viewing-sheet')
await wang.click(tid('viewing-send'))
await wang.waitForURL(u => u.pathname === `/me/deals/${deal}`)
const card = (page) => page.locator(tid('deal-viewing')).last()
await card(wang).waitFor()
expect(await card(wang).getAttribute('data-state') === 'asked', 'the card waits for the lister')
step('the seeker asks for a viewing tomorrow at ten for two; the card is in the same conversation')

await lin.reload()
await card(lin).waitFor()
await tap(card(lin).locator(tid('viewing-confirm')))
await lin.waitForSelector(`${tid('deal-viewing')}[data-state=confirmed]`)
await shot(lin, 'homes-more-05-viewing-confirmed')
await wang.reload()
await wang.waitForSelector(`${tid('deal-viewing')}[data-state=confirmed]`)
const viewing = await card(wang).getAttribute('data-id')
expect(viewing, 'the card has its viewing')
step('the lister confirms it on the card; both see 已约好')

// ---- after the visit: the seeker's word, the lister's came and answer ----
sql(`UPDATE house_viewings SET at = now() - interval '2 hours' WHERE id = ${Number(viewing)}`)
await wang.goto(BASE + `/me/viewings?said=${viewing}`)
const vrow = (page) => page.locator(`${tid('viewing-row')}[data-id="${viewing}"]`)
await vrow(wang).waitFor()
await vrow(wang).locator(`${tid('said-answer')}[data-answer=differs]`).check()
await vrow(wang).locator(`${tid('said-differs')}[data-differs=older]`).click()
await vrow(wang).locator(tid('said-note')).fill('厨房比照片旧一点')
await shot(wang, 'homes-more-06-said')
await vrow(wang).locator(tid('said-send')).click()
await vrow(wang).locator(`${tid('viewing-feedback')}[data-answer=differs]`).waitFor()
step('after the visit the seeker says 有点不一样 · 比照片旧 on 我的看房')

await lin.goto(BASE + '/me/viewings')
await lin.click(`${tid('viewings-tab')}[data-tab=theirs]`)
await vrow(lin).waitFor()
await vrow(lin).locator(tid('viewing-came-yes')).click()
await vrow(lin).locator(tid('viewing-came-said')).waitFor()
await vrow(lin).locator(tid('viewing-reply-text')).fill('厨房上个月刚翻新过柜子')
await vrow(lin).locator(tid('viewing-reply-send')).click()
await lin.waitForFunction((id) => !document.querySelector(`[data-testid=viewing-row][data-id="${id}"] [data-testid=viewing-reply]`), viewing)
step('the lister marks they came and answers what was said, once')

// ---- a third person: 看过的人说, then says it is rented ----
const zhao = await open()
await zhao.goto(BASE + `/homes/${code}`)
await zhao.waitForSelector(tid('home-seen'))
expect((await zhao.innerText(tid('home-seen-sum'))).includes('1'), 'one visit said')
expect((await zhao.innerText(tid('home-seen'))).includes('翻新'), 'the lister\'s answer under it')
await shot(zhao, 'homes-more-07-seen')
step('a third person sees 看过的人说 on the flat, with the lister\'s answer')

const house = sql(`SELECT id FROM house_listings WHERE code='${code}'`)
const others = sql(`SELECT id FROM customers WHERE phone <> '${linPhone}' ORDER BY id LIMIT 2`).split('\n')
for (const c of others) sql(`INSERT INTO house_gone (house_id, customer_id, what) VALUES (${house}, ${c}, 'done') ON CONFLICT DO NOTHING`)
await tap(zhao.locator(tid('home-menu')))
await zhao.click(tid('home-gone'))
await signIn(zhao)
await zhao.waitForURL(u => u.pathname === `/homes/${code}`)
await tap(zhao.locator(tid('home-menu')))
await zhao.click(tid('home-gone'))
await zhao.waitForSelector(tid('home-gone-sheet'))
await zhao.click(tid('home-gone-done'))
await zhao.waitForSelector(tid('home-said-gone'))
await shot(zhao, 'homes-more-08-said-gone')
step('two more (in the database) and the third say it is rented: the yellow bar is up')

// ---- the lister says 还在租 with a code ----
sql(`UPDATE phone_verifications SET created_at = created_at - interval '5 minutes' WHERE phone = '${linPhone}'`)
await lin.goto(BASE + `/homes/${code}`)
await lin.waitForSelector(tid('home-said-gone'))
await lin.click(tid('home-keep'))
await lin.waitForSelector(tid('home-keep-sheet'))
await lin.click(tid('home-keep-send-code'))
await lin.waitForFunction(() => (document.querySelector('[data-testid=home-keep-code]')?.value ?? '').length >= 4)
await lin.click(tid('home-keep-ok'))
await lin.waitForSelector(tid('home-said-gone'), { state: 'detached' })
await zhao.reload()
await zhao.waitForSelector(tid('home-page'))
expect(!(await zhao.locator(tid('home-said-gone')).count()), 'the bar is gone for others too')
step('the lister taps 还在租, the code texted to their phone says it is them; the bar goes')

// ---- 有新房源提醒我: kept, found in 我的房屋, opened with its filters ----
await zhao.goto(BASE + '/homes')
await toMakati(zhao, makati.id)
await zhao.click(tid('homes-filter'))
await zhao.waitForSelector(tid('homes-filter-sheet'))
await zhao.click(`${tid('homes-sf-beds')}[data-beds="1"]`)
await zhao.click(tid('homes-sf-done'))
await settled(zhao)
await zhao.click(tid('homes-keep-search'))
await zhao.waitForFunction(() => /存好了/.test(document.querySelector('[data-testid=homes-note]')?.textContent ?? ''))
await zhao.goto(BASE + '/me/homes?tab=alerts')
const alert = zhao.locator(tid('homes-mine-alert')).first()
await alert.waitFor()
await shot(zhao, 'homes-more-09-alerts')
await alert.locator(tid('homes-alert-open')).click()
await zhao.waitForURL(u => u.pathname === '/homes' && u.searchParams.has('alert'))
await zhao.waitForFunction(() => /找房提醒/.test(document.querySelector('[data-testid=homes-note]')?.textContent ?? ''))
await zhao.waitForSelector(tid('homes-list'), { state: 'attached' })
await zhao.goto(BASE + '/me/homes?tab=alerts')
await zhao.locator(tid('homes-mine-alert')).first().waitFor()
await zhao.locator(tid('homes-alert-drop')).first().click()
await zhao.waitForSelector(tid('homes-alerts-none'))
step('the third keeps the search (1 室) as 有新房源提醒我, opens it from 我的房屋 with its filters on, then drops it')

// ---- on a computer: 求租求购 with 我的求租求购 beside it ----
const pc = await open({ width: 1440, height: 900 })
await pc.goto(BASE + '/homes/wanted')
await pc.waitForSelector(tid('homes-wanted'))
await pc.waitForSelector(tid('wants-side-mine'))
await pc.goto(BASE + `/homes/wanted/${want}`)
await pc.waitForSelector(tid('want-page'))
await shot(pc, 'homes-more-10-pc-want')
step('on a computer 求租求购 has 我的求租求购 beside it')
// 返回 over its page (docs/POST_PAGE_DESIGN.md §10)
await pc.goto(BASE + '/homes/wanted')
await pc.click(`${tid('wants-deal')}[data-deal=rent]`)
await backKept(pc, { card: pc.locator(`${tid('want-card')}[data-code="${want}"]`), over: 'want-page', shot: () => shot(pc, 'homes-more-11-pc-back') })
expect(await pc.locator(`${tid('wants-deal')}[data-deal=rent].on`).count() === 1, '只看求租 is still on')
await backKept(pc, { card: pc.locator(`${tid('want-card')}[data-code="${want}"]`), over: 'want-page', home: '/homes/wanted' })
step('返回 over a 求租 on a computer leads back to the list as it was; opened by a link, to 求租求购')

expect(!errors.length, 'no errors in the pages:\n' + errors.join('\n'))
await browser.close()
console.log('homes-more: all good')
})().catch(e => { console.error(e); process.exit(1) })
